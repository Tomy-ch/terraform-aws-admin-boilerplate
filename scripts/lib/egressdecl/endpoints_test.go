package egressdecl

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// endpointSSOT は class と job だけを持つ宣言に tail（root と type）を続ける。a.yaml:one の許可リストは b1.test / kms.test / s3.test。
func endpointSSOT(t *testing.T, tail string) *Decl {
	t.Helper()
	return mustParse(t, `[class.base]
hosts = ["b1.test"]

[class.aws]
hosts = ["kms.test", "s3.test"]

[job."a.yaml:one"]
classes = ["aws"]

[job."b.yaml:two"]
classes = []

[job."b.yaml:audited"]
egress_policy = "audit"
`+tail)
}

func endpointRepo(t *testing.T, body string) string {
	t.Helper()
	repo := t.TempDir()
	writeFile(t, repo, "r/main.tf", body)
	return repo
}

func openRoot(t *testing.T, dir string) *os.Root {
	t.Helper()
	r, err := os.OpenRoot(dir)
	require.NoError(t, err)
	t.Cleanup(func() { _ = r.Close() })
	return r
}

func parseBody(t *testing.T, src string) *hclsyntax.Body {
	t.Helper()
	f, diags := hclsyntax.ParseConfig([]byte(src), "t.tf", hcl.InitialPos)
	require.False(t, diags.HasErrors(), diags.Error())
	body, ok := f.Body.(*hclsyntax.Body)
	require.True(t, ok)
	return body.Blocks[0].Body
}

func TestCheckReferenceRegions(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("すべての reference の root で region を解ければ通す", func(t *testing.T) {
			t.Parallel()
			repo := t.TempDir()
			writeFile(t, repo, "usecases/a/reference/main.tf", "provider \"aws\" {\n  region = \"ap-northeast-1\"\n}\nmodule \"u\" {\n  source = \"../\"\n}\n")
			writeFile(t, repo, "usecases/a/main.tf", "locals {\n  by = { aws = toset([\"ap-northeast-1\", \"us-east-1\"]) }\n}\n"+
				"resource \"aws_x\" \"x\" {\n  for_each = local.by[data.aws_partition.current.partition]\n  region   = each.key\n}\n")
			writeFile(t, repo, "usecases/b/reference/main.tf", "resource \"aws_y\" \"y\" {\n  region = \"us-east-1\"\n}\n")
			assert.NoError(t, CheckReferenceRegions(repo))
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("reference の root を持たない usecase があれば、その usecase を添えて弾く", func(t *testing.T) {
			t.Parallel()
			repo := t.TempDir()
			writeFile(t, repo, "usecases/a/reference/main.tf", "resource \"aws_x\" \"x\" {}\n")
			writeFile(t, repo, "usecases/a/main.tf", "resource \"aws_x\" \"x\" {}\n")
			writeFile(t, repo, "usecases/b/main.tf", "resource \"aws_y\" \"y\" {}\n")
			err := CheckReferenceRegions(repo)
			require.ErrorIs(t, err, errReferenceMissing)
			assert.Contains(t, err.Error(), "usecases/b")
		})

		t.Run("reference の root が無ければ弾く", func(t *testing.T) {
			t.Parallel()
			repo := t.TempDir()
			writeFile(t, repo, "usecases/a/main.tf", "resource \"aws_x\" \"x\" {}\n")
			require.ErrorIs(t, CheckReferenceRegions(repo), ErrNoReferenceRoots)
		})

		t.Run("どれかの reference の root で region を解けなければ、その root を添えて弾く", func(t *testing.T) {
			t.Parallel()
			repo := t.TempDir()
			writeFile(t, repo, "usecases/a/reference/main.tf", "resource \"aws_x\" \"x\" {}\n")
			writeFile(t, repo, "usecases/b/reference/main.tf", "resource \"aws_y\" \"y\" {\n  for_each = data.aws_regions.r.names\n  region   = each.key\n}\n")
			err := CheckReferenceRegions(repo)
			require.ErrorIs(t, err, ErrRegionSet)
			assert.Contains(t, err.Error(), "usecases/b/reference")
		})

		t.Run("reference の root に型が無ければ弾く", func(t *testing.T) {
			t.Parallel()
			repo := t.TempDir()
			writeFile(t, repo, "usecases/a/reference/main.tf", "locals {}\n")
			require.ErrorIs(t, CheckReferenceRegions(repo), ErrNoTypes)
		})
	})
}

func Test_fileRegionsIn(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("dir の aws の provider の region を整列して返し、子のディレクトリは読まない", func(t *testing.T) {
			t.Parallel()
			repo := endpointRepo(t, "provider \"aws\" {\n  region = \"us-east-1\"\n}\n")
			writeFile(t, repo, "r/b.tf", "provider \"aws\" {\n  alias  = \"b\"\n  region = \"ap-northeast-1\"\n}\n")
			writeFile(t, repo, "r/m/main.tf", "provider \"aws\" {\n  region = \"eu-west-1\"\n}\n")
			got, err := fileRegionsIn(openRoot(t, repo), "r")
			require.NoError(t, err)
			assert.Equal(t, []string{"ap-northeast-1", "us-east-1"}, got)
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("読めない *.tf を弾く", func(t *testing.T) {
			t.Parallel()
			repo := endpointRepo(t, "provider \"aws\" {\n  region = \"us-east-1\"\n}\n")
			require.NoError(t, os.MkdirAll(filepath.Join(repo, "r", "dir.tf"), 0o750))
			_, err := fileRegionsIn(openRoot(t, repo), "r")
			require.Error(t, err)
			assert.Contains(t, err.Error(), "dir.tf")
		})

		t.Run("aws の provider が無ければ弾く", func(t *testing.T) {
			t.Parallel()
			_, err := fileRegionsIn(openRoot(t, endpointRepo(t, "resource \"aws_x\" \"x\" {}\n")), "r")
			require.ErrorIs(t, err, ErrRegionUnknown)
		})

		t.Run("provider の region がリテラルでなければ弾く", func(t *testing.T) {
			t.Parallel()
			_, err := fileRegionsIn(openRoot(t, endpointRepo(t, "provider \"aws\" {\n  region = var.r\n}\n")), "r")
			require.ErrorIs(t, err, ErrRegionUnknown)
		})
	})
}

func Test_dirRegions(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("dir の provider の region を found へ足し、provider が無ければ何も足さない", func(t *testing.T) {
			t.Parallel()
			repo := endpointRepo(t, "provider \"aws\" {\n  region = \"us-east-1\"\n}\n")
			writeFile(t, repo, "n/main.tf", "resource \"aws_x\" \"x\" {}\n")
			found := map[string]bool{"eu-west-1": true}
			require.NoError(t, dirRegions(openRoot(t, repo), "r", found))
			require.NoError(t, dirRegions(openRoot(t, repo), "n", found))
			assert.Equal(t, map[string]bool{"eu-west-1": true, "us-east-1": true}, found)
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("provider の region を読めなければ、どのファイルかを添えて弾く", func(t *testing.T) {
			t.Parallel()
			repo := endpointRepo(t, "provider \"aws\" {}\n")
			err := dirRegions(openRoot(t, repo), "r", map[string]bool{})
			require.ErrorIs(t, err, ErrRegionUnknown)
			assert.Contains(t, err.Error(), "r/main.tf")
		})
	})
}

func Test_Decl_matchType(t *testing.T) {
	t.Parallel()

	s := endpointSSOT(t, "[type.aws_iam_]\nhosts = [\"iam.test\"]\n[type.aws_iam_policy_document]\nhosts = []\n[type.aws_region]\nhosts = []\n")

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("接頭辞が当たる", func(t *testing.T) {
			t.Parallel()
			got, ok := s.matchType("aws_iam_role")
			require.True(t, ok)
			assert.Equal(t, "aws_iam_", got)
		})

		t.Run("より長い宣言が勝つ", func(t *testing.T) {
			t.Parallel()
			got, ok := s.matchType("aws_iam_policy_document")
			require.True(t, ok)
			assert.Equal(t, "aws_iam_policy_document", got)
		})

		t.Run("型そのものの宣言が当たる", func(t *testing.T) {
			t.Parallel()
			got, ok := s.matchType("aws_region")
			require.True(t, ok)
			assert.Equal(t, "aws_region", got)
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("_ で終わらない宣言は接頭辞として当たらない", func(t *testing.T) {
			t.Parallel()
			_, ok := s.matchType("aws_regions")
			assert.False(t, ok)
		})

		t.Run("どれにも当たらない型は無しを返す", func(t *testing.T) {
			t.Parallel()
			_, ok := s.matchType("aws_kms_key")
			assert.False(t, ok)
		})
	})
}

func Test_collectTypes(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("module を辿って型を重複なく整列して返す", func(t *testing.T) {
			t.Parallel()
			repo := t.TempDir()
			writeFile(t, repo, "env/r/main.tf", "module \"a\" {\n  source = \"../../m/a\"\n}\nresource \"aws_z\" \"z\" {}\n")
			writeFile(t, repo, "m/a/main.tf", "module \"b\" {\n  source = \"./internal/b\"\n}\nresource \"aws_y\" \"y\" {}\n")
			writeFile(t, repo, "m/a/internal/b/main.tf", "ephemeral \"aws_x\" \"x\" {}\nresource \"aws_z\" \"z2\" {\n  region = \"us-west-2\"\n}\n")
			got, dirs, err := collectTypes(repo, "env/r")
			require.NoError(t, err)
			assert.Equal(t, typeRegions{"aws_x": {"": true}, "aws_y": {"": true}, "aws_z": {"": true, "us-west-2": true}}, got)
			assert.Equal(t, []string{"env/r", "m/a", "m/a/internal/b"}, dirs)
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("型が 1 件も無ければ弾く", func(t *testing.T) {
			t.Parallel()
			repo := endpointRepo(t, "variable \"a\" {}\n")
			_, _, err := collectTypes(repo, "r")
			require.ErrorIs(t, err, ErrNoTypes)
		})

		t.Run("辿った先の失敗を伝播する", func(t *testing.T) {
			t.Parallel()
			repo := endpointRepo(t, "module \"a\" {\n  source = \"./missing\"\n}\n")
			_, _, err := collectTypes(repo, "r")
			require.ErrorIs(t, err, ErrNoTerraform)
		})

		t.Run("リポジトリを開けなければ弾く", func(t *testing.T) {
			t.Parallel()
			_, _, err := collectTypes(filepath.Join(t.TempDir(), "missing"), "r")
			require.ErrorIs(t, err, os.ErrNotExist)
		})
	})
}

// walkRoot は r を root として辿る。
func walkRoot(t *testing.T, repo string, found typeRegions, visited map[string]bool) error {
	t.Helper()
	w := newWalker(openRoot(t, repo), "r")
	m, err := w.load("r")
	if err != nil {
		return err
	}
	return w.walk(&scope{mod: m}, found, visited, map[string]bool{})
}

func Test_walker_walk(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("同じ module を 2 経路で呼ぶと、呼び出しごとに辿り、ディレクトリは 1 つと数える", func(t *testing.T) {
			t.Parallel()
			repo := t.TempDir()
			writeFile(t, repo, "r/main.tf", "module \"a\" {\n  source = \"./m\"\n}\nmodule \"b\" {\n  source = \"./m\"\n}\n")
			writeFile(t, repo, "r/m/main.tf", "resource \"aws_x\" \"x\" {}\n")
			found, visited := typeRegions{}, map[string]bool{}
			require.NoError(t, walkRoot(t, repo, found, visited))
			assert.Equal(t, typeRegions{"aws_x": {"": true}}, found)
			assert.Equal(t, map[string]bool{"r": true, "r/m": true}, visited)
		})

		t.Run("同じ module を別の集合で呼ぶと、置く region はそれぞれの和になる", func(t *testing.T) {
			t.Parallel()
			repo := t.TempDir()
			writeFile(t, repo, "r/main.tf", "module \"a\" {\n  source = \"./m\"\n  regions = [\"us-east-1\"]\n}\nmodule \"b\" {\n  source = \"./m\"\n  regions = [\"eu-west-1\"]\n}\n")
			writeFile(t, repo, "r/m/main.tf", "resource \"aws_x\" \"x\" {\n  for_each = toset(var.regions)\n  region   = each.key\n}\n")
			found := typeRegions{}
			require.NoError(t, walkRoot(t, repo, found, map[string]bool{}))
			assert.Equal(t, typeRegions{"aws_x": {"us-east-1": true, "eu-west-1": true}}, found)
		})

		t.Run("count を持つ module は、引数が each・count を経なければ 1 つの呼び出しとして辿る", func(t *testing.T) {
			t.Parallel()
			repo := endpointRepo(t, "module \"m\" {\n  source  = \"./m\"\n  count   = 2\n  regions = [\"us-east-1\"]\n}\n")
			writeFile(t, repo, "r/m/main.tf", "resource \"aws_x\" \"x\" {\n  for_each = toset(var.regions)\n  region   = each.key\n}\n")
			found := typeRegions{}
			require.NoError(t, walkRoot(t, repo, found, map[string]bool{}))
			assert.Equal(t, typeRegions{"aws_x": {"us-east-1": true}}, found)
		})

		t.Run("サブディレクトリは module として呼ばれない限り読まない", func(t *testing.T) {
			t.Parallel()
			repo := endpointRepo(t, "resource \"aws_x\" \"x\" {}\n")
			writeFile(t, repo, "r/tests/main.tf", "resource \"aws_unrelated\" \"u\" {}\n")
			found := typeRegions{}
			require.NoError(t, walkRoot(t, repo, found, map[string]bool{}))
			assert.Equal(t, typeRegions{"aws_x": {"": true}}, found)
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("module の呼び出しの循環を弾く", func(t *testing.T) {
			t.Parallel()
			repo := t.TempDir()
			writeFile(t, repo, "r/main.tf", "module \"a\" {\n  source = \"./m\"\n}\n")
			writeFile(t, repo, "r/m/main.tf", "module \"back\" {\n  source = \"../\"\n}\nresource \"aws_x\" \"x\" {}\n")
			require.ErrorIs(t, walkRoot(t, repo, typeRegions{}, map[string]bool{}), errModuleSource)
		})

		t.Run("*.tf の無いディレクトリを弾く", func(t *testing.T) {
			t.Parallel()
			repo := t.TempDir()
			writeFile(t, repo, "r/README.md", "x")
			require.ErrorIs(t, walkRoot(t, repo, typeRegions{}, map[string]bool{}), ErrNoTerraform)
		})

		t.Run("*.tf の無い module のディレクトリを弾く", func(t *testing.T) {
			t.Parallel()
			repo := endpointRepo(t, "module \"a\" {\n  source = \"./missing\"\n}\n")
			require.ErrorIs(t, walkRoot(t, repo, typeRegions{}, map[string]bool{}), ErrNoTerraform)
		})

		t.Run("リポジトリの外を指す module を弾く", func(t *testing.T) {
			t.Parallel()
			repo := endpointRepo(t, "module \"a\" {\n  source = \"../../outside\"\n}\n")
			require.ErrorIs(t, walkRoot(t, repo, typeRegions{}, map[string]bool{}), errModuleSource)
		})

		t.Run("for_each の module の each を経る集合を弾く", func(t *testing.T) {
			t.Parallel()
			repo := endpointRepo(t, "module \"m\" {\n  source   = \"./m\"\n  for_each = { a = [\"us-east-1\"] }\n  regions  = each.value\n}\n")
			writeFile(t, repo, "r/m/main.tf", "resource \"aws_x\" \"x\" {\n  for_each = toset(var.regions)\n  region   = each.key\n}\n")
			err := walkRoot(t, repo, typeRegions{}, map[string]bool{})
			require.ErrorIs(t, err, ErrRegionSet)
			assert.Contains(t, err.Error(), "each の参照は解けません")
		})

		t.Run("呼ばれる module の for_each の失敗を伝播する", func(t *testing.T) {
			t.Parallel()
			repo := endpointRepo(t, "module \"a\" {\n  source = \"./m\"\n}\n")
			writeFile(t, repo, "r/m/main.tf", "resource \"aws_x\" \"x\" {\n  for_each = toset(var.regions)\n  region   = each.key\n}\n")
			require.ErrorIs(t, walkRoot(t, repo, typeRegions{}, map[string]bool{}), ErrRegionSet)
		})
	})
}

func Test_walker_load(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("ディレクトリの *.tf を解析し、2 回目は同じ結果を返す", func(t *testing.T) {
			t.Parallel()
			repo := endpointRepo(t, "locals {\n  a = 1\n}\nresource \"aws_x\" \"x\" {}\n")
			writeFile(t, repo, "r/b.tf", "output \"o\" {\n  value = 1\n}\n")
			w := newWalker(openRoot(t, repo), "r")
			m, err := w.load("r")
			require.NoError(t, err)
			assert.Equal(t, []string{"a"}, sortedKeys(m.locals))
			assert.Equal(t, []string{"o"}, sortedKeys(m.outputs))
			assert.Len(t, w.files["r"], 2)
			again, err := w.load("r")
			require.NoError(t, err)
			assert.Same(t, m, again)
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("読めない *.tf を弾く", func(t *testing.T) {
			t.Parallel()
			repo := endpointRepo(t, "resource \"aws_x\" \"x\" {}\n")
			require.NoError(t, os.MkdirAll(filepath.Join(repo, "r", "dir.tf"), 0o750))
			_, err := newWalker(openRoot(t, repo), "r").load("r")
			require.Error(t, err)
			assert.Contains(t, err.Error(), "dir.tf: read")
		})

		t.Run("*.tf.json を持つディレクトリを弾く", func(t *testing.T) {
			t.Parallel()
			repo := endpointRepo(t, "resource \"aws_x\" \"x\" {}\n")
			writeFile(t, repo, "r/extra.tf.json", `{"resource": {"aws_hidden": {"h": {}}}}`)
			_, err := newWalker(openRoot(t, repo), "r").load("r")
			require.ErrorIs(t, err, errTerraformSyntax)
		})

		t.Run("解釈できない構文を弾く", func(t *testing.T) {
			t.Parallel()
			repo := endpointRepo(t, "resource \"aws_x\" {\n")
			_, err := newWalker(openRoot(t, repo), "r").load("r")
			require.ErrorIs(t, err, errTerraformSyntax)
		})

		t.Run("module の source の失敗を伝播する", func(t *testing.T) {
			t.Parallel()
			repo := endpointRepo(t, "module \"m\" {\n  source = \"hashicorp/consul/aws\"\n}\n")
			_, err := newWalker(openRoot(t, repo), "r").load("r")
			require.ErrorIs(t, err, errModuleSource)
		})

		t.Run("リポジトリの外のディレクトリを弾く", func(t *testing.T) {
			t.Parallel()
			_, err := newWalker(openRoot(t, t.TempDir()), "r").load("../x")
			require.ErrorIs(t, err, errModuleSource)
		})

		t.Run("symlink の *.tf を弾く", func(t *testing.T) {
			t.Parallel()
			repo := endpointRepo(t, "resource \"aws_x\" \"x\" {}\n")
			outside := t.TempDir()
			writeFile(t, outside, "o.tf", "resource \"aws_hidden\" \"h\" {}\n")
			require.NoError(t, os.Symlink(filepath.Join(outside, "o.tf"), filepath.Join(repo, "r", "link.tf")))
			_, err := newWalker(openRoot(t, repo), "r").load("r")
			require.ErrorIs(t, err, errSymlink)
		})

		t.Run("symlink の module ディレクトリを弾く", func(t *testing.T) {
			t.Parallel()
			repo := endpointRepo(t, "module \"m\" {\n  source = \"./m\"\n}\n")
			outside := t.TempDir()
			writeFile(t, outside, "main.tf", "resource \"aws_hidden\" \"h\" {}\n")
			require.NoError(t, os.Symlink(outside, filepath.Join(repo, "r", "m")))
			_, err := newWalker(openRoot(t, repo), "r").load("r/m")
			require.ErrorIs(t, err, errSymlink)
		})
	})
}

func Test_newWalker(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("root の provider の region を 1 度だけ読む", func(t *testing.T) {
			t.Parallel()
			repo := endpointRepo(t, "provider \"aws\" {\n  region = \"eu-west-1\"\n}\n")
			w := newWalker(openRoot(t, repo), "r")
			r, err := w.region.rootRegion()
			require.NoError(t, err)
			assert.Equal(t, "eu-west-1", r)
			require.NoError(t, os.Remove(filepath.Join(repo, "r", "main.tf")))
			again, err := w.region.rootRegion()
			require.NoError(t, err)
			assert.Equal(t, "eu-west-1", again)
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("root の provider の region が 2 つなら弾く", func(t *testing.T) {
			t.Parallel()
			repo := endpointRepo(t, "provider \"aws\" {\n  region = \"eu-west-1\"\n}\nprovider \"aws\" {\n  alias  = \"b\"\n  region = \"us-east-1\"\n}\n")
			_, err := newWalker(openRoot(t, repo), "r").region.rootRegion()
			require.ErrorIs(t, err, ErrRegionNotOne)
		})

		t.Run("root に aws の provider が無ければ弾く", func(t *testing.T) {
			t.Parallel()
			repo := endpointRepo(t, "resource \"aws_x\" \"x\" {}\n")
			_, err := newWalker(openRoot(t, repo), "r").region.rootRegion()
			require.ErrorIs(t, err, ErrRegionUnknown)
		})
	})
}

func Test_rejectSymlink(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("通常のファイルとディレクトリを受ける", func(t *testing.T) {
			t.Parallel()
			root := openRoot(t, endpointRepo(t, "x"))
			assert.NoError(t, rejectSymlink(root, "r"))
			assert.NoError(t, rejectSymlink(root, "r/main.tf"))
		})

		t.Run("存在しないパスは後続の検査へ委ねる", func(t *testing.T) {
			t.Parallel()
			assert.NoError(t, rejectSymlink(openRoot(t, t.TempDir()), "missing"))
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("symlink を弾く", func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			require.NoError(t, os.Symlink(t.TempDir(), filepath.Join(dir, "link")))
			require.ErrorIs(t, rejectSymlink(openRoot(t, dir), "link"), errSymlink)
		})

		t.Run("repo の中を指す途中の要素の symlink を弾く", func(t *testing.T) {
			t.Parallel()
			repo := endpointRepo(t, "resource \"aws_x\" \"x\" {}\n")
			require.NoError(t, os.Symlink("r", filepath.Join(repo, "env")))
			err := rejectSymlink(openRoot(t, repo), "env/main.tf")
			require.ErrorIs(t, err, errSymlink)
			assert.Contains(t, err.Error(), "env")
		})
	})
}

func TestCovers(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		for name, tc := range map[string]struct{ allowed, host string }{
			"字面の一致": {"kms.test", "kms.test"},
			"wildcard が 1 段のサブドメインに当たる":  {"*.test", "kms.test"},
			"wildcard が深いサブドメインに当たる":     {"*.amazonaws.com", "kms.ap-northeast-1.amazonaws.com"},
			"wildcard が wildcard の宛先を覆う": {"*.amazonaws.com", "*.s3.ap-northeast-1.amazonaws.com"},
		} {
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				assert.True(t, Covers([]string{"other.test", tc.allowed}, tc.host))
			})
		}
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		for name, tc := range map[string]struct{ allowed, host string }{
			"wildcard は apex に当たらない": {"*.amazonaws.com", "amazonaws.com"},
			"別のドメイン":                 {"*.example.com", "kms.test"},
			"許可リストが空":                {"", "kms.test"},
		} {
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				assert.False(t, Covers([]string{tc.allowed}, tc.host))
			})
		}
	})
}

func Test_walker_addType(t *testing.T) {
	t.Parallel()

	block := func(t *testing.T, src string) *hclsyntax.Block {
		t.Helper()
		f, diags := hclsyntax.ParseConfig([]byte(src), "t.tf", hcl.InitialPos)
		require.False(t, diags.HasErrors(), diags.Error())
		body, ok := f.Body.(*hclsyntax.Body)
		require.True(t, ok)
		return body.Blocks[0]
	}

	addType := func(t *testing.T, b *hclsyntax.Block, found typeRegions) error {
		t.Helper()
		w := newWalker(openRoot(t, t.TempDir()), "r")
		sc := &scope{mod: &moduleInfo{dir: "r", locals: map[string]hclsyntax.Expression{}, outputs: map[string]hclsyntax.Expression{}, calls: map[string]*moduleCall{}}}
		return w.addType(b, sc, found)
	}

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("ラベルの先頭を、region 引数を持たない型として足す", func(t *testing.T) {
			t.Parallel()
			found := typeRegions{}
			require.NoError(t, addType(t, block(t, "data \"aws_a\" \"x\" {}\n"), found))
			assert.Equal(t, typeRegions{"aws_a": {"": true}}, found)
		})

		t.Run("action の config の region 引数を、その型を置く region として足す", func(t *testing.T) {
			t.Parallel()
			found := typeRegions{}
			require.NoError(t, addType(t, block(t, "action \"aws_a\" \"x\" {\n  config {\n    region = \"us-east-1\"\n  }\n}\n"), found))
			assert.Equal(t, typeRegions{"aws_a": {"us-east-1": true}}, found)
		})

		t.Run("region 引数のリテラルを、その型を置く region として足す", func(t *testing.T) {
			t.Parallel()
			found := typeRegions{"aws_a": {"": true}}
			require.NoError(t, addType(t, block(t, "resource \"aws_a\" \"x\" {\n  region = \"us-west-2\"\n}\n"), found))
			assert.Equal(t, typeRegions{"aws_a": {"": true, "us-west-2": true}}, found)
		})

		t.Run("region = each.key は、for_each の集合の各 region として足す", func(t *testing.T) {
			t.Parallel()
			found := typeRegions{}
			require.NoError(t, addType(t, block(t, "resource \"aws_a\" \"x\" {\n  for_each = toset([\"us-east-1\", \"eu-west-1\"])\n  region   = each.key\n}\n"), found))
			assert.Equal(t, typeRegions{"aws_a": {"us-east-1": true, "eu-west-1": true}}, found)
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("ラベルが 2 つでなければ弾く", func(t *testing.T) {
			t.Parallel()
			require.ErrorIs(t, addType(t, block(t, "data \"aws_a\" {}\n"), typeRegions{}), errTerraformSyntax)
		})

		t.Run("region 引数が空文字列なら、region 引数を持たないブロックと取り違えずに弾く", func(t *testing.T) {
			t.Parallel()
			err := addType(t, block(t, "resource \"aws_a\" \"x\" {\n  region = \"\"\n}\n"), typeRegions{})
			require.ErrorIs(t, err, ErrBlockRegion)
		})

		t.Run("action の region を読めない形なら、どのブロックかを添えて弾く", func(t *testing.T) {
			t.Parallel()
			err := addType(t, block(t, "action \"aws_a\" \"x\" {\n  region = \"us-east-1\"\n}\n"), typeRegions{})
			require.ErrorIs(t, err, ErrBlockRegion)
			assert.Contains(t, err.Error(), "aws_a.x")
		})

		t.Run("action の config の region 引数がリテラルでなければ弾く", func(t *testing.T) {
			t.Parallel()
			err := addType(t, block(t, "action \"aws_a\" \"x\" {\n  config {\n    region = var.region\n  }\n}\n"), typeRegions{})
			require.ErrorIs(t, err, ErrBlockRegion)
		})

		t.Run("region = each.key の for_each を解けなければ、どのブロックかを添えて弾く", func(t *testing.T) {
			t.Parallel()
			err := addType(t, block(t, "resource \"aws_a\" \"x\" {\n  for_each = data.aws_regions.x.names\n  region   = each.key\n}\n"), typeRegions{})
			require.ErrorIs(t, err, ErrRegionSet)
			assert.Contains(t, err.Error(), "aws_a.x")
		})

		t.Run("region = each.value は集合として読まずに弾く", func(t *testing.T) {
			t.Parallel()
			err := addType(t, block(t, "resource \"aws_a\" \"x\" {\n  for_each = toset([\"us-east-1\"])\n  region   = each.value\n}\n"), typeRegions{})
			require.ErrorIs(t, err, ErrBlockRegion)
		})

		t.Run("region 引数が region の形のリテラルでなければ弾く", func(t *testing.T) {
			t.Parallel()
			err := addType(t, block(t, "resource \"aws_a\" \"x\" {\n  region = var.region\n}\n"), typeRegions{})
			require.ErrorIs(t, err, ErrBlockRegion)
			assert.Contains(t, err.Error(), "aws_a.x")
		})
	})
}

// scanFirst は r の最初の *.tf を走査する。
func scanFirst(t *testing.T, repo string, found typeRegions) ([]string, error) {
	t.Helper()
	w := newWalker(openRoot(t, repo), "r")
	m, err := w.load("r")
	require.NoError(t, err)
	return w.scanFile(w.files["r"][0], &scope{mod: m}, found)
}

func Test_walker_scanFile(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("resource / data / ephemeral の型と module の呼び出しの名前を返す", func(t *testing.T) {
			t.Parallel()
			repo := endpointRepo(t, "resource \"aws_a\" \"a\" {}\ndata \"aws_b\" \"b\" {}\nephemeral \"aws_c\" \"c\" {}\n"+
				"import {\n  to = aws_a.a\n  id = \"x\"\n}\nmodule \"m\" {\n  source = \"./m\"\n}\n")
			found := typeRegions{}
			calls, err := scanFirst(t, repo, found)
			require.NoError(t, err)
			assert.Equal(t, typeRegions{"aws_a": {"": true}, "aws_b": {"": true}, "aws_c": {"": true}}, found)
			assert.Equal(t, []string{"m"}, calls)
		})

		t.Run("check の中の data と action の型を足す", func(t *testing.T) {
			t.Parallel()
			repo := endpointRepo(t, "check \"c\" {\n  data \"aws_d\" \"d\" {}\n  assert {\n    condition     = true\n    error_message = \"x\"\n  }\n}\n"+
				"action \"aws_e\" \"e\" {}\n")
			found := typeRegions{}
			_, err := scanFirst(t, repo, found)
			require.NoError(t, err)
			assert.Equal(t, typeRegions{"aws_d": {"": true}, "aws_e": {"": true}}, found)
		})

		t.Run("コメントの中のブロックの字面は数えない", func(t *testing.T) {
			t.Parallel()
			repo := endpointRepo(t, "# resource \"aws_z\" \"z\" {}\nresource \"aws_a\" \"a\" {}\n")
			found := typeRegions{}
			_, err := scanFirst(t, repo, found)
			require.NoError(t, err)
			assert.Equal(t, typeRegions{"aws_a": {"": true}}, found)
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("ラベルが 2 つでない resource を弾く", func(t *testing.T) {
			t.Parallel()
			repo := endpointRepo(t, "resource \"aws_a\" {}\n")
			_, err := scanFirst(t, repo, typeRegions{})
			require.ErrorIs(t, err, errTerraformSyntax)
		})

		t.Run("ラベルが 1 つでない module を弾く", func(t *testing.T) {
			t.Parallel()
			repo := endpointRepo(t, "module {\n  source = \"./m\"\n}\n")
			_, err := scanFirst(t, repo, typeRegions{})
			require.ErrorIs(t, err, errModuleSource)
		})

		t.Run("check の中の data のラベルの不正を伝播する", func(t *testing.T) {
			t.Parallel()
			repo := endpointRepo(t, "check \"c\" {\n  data \"aws_d\" {}\n}\n")
			_, err := scanFirst(t, repo, typeRegions{})
			require.ErrorIs(t, err, errTerraformSyntax)
		})

		for name, body := range map[string]string{
			// 走査が読まないブロックの中に型が在ると、解析の件数が字面より少なくなる。
			"知らないブロックの中の resource": "terraform {\n  resource \"aws_z\" \"z\" {}\n}\nresource \"aws_a\" \"a\" {}\n",
			"heredoc の中のブロックの字面":   "locals {\n  t = <<EOT\nresource \"aws_z\" \"z\" {}\nEOT\n}\nresource \"aws_a\" \"a\" {}\n",
		} {
			t.Run(name+"で件数が食い違えば弾く", func(t *testing.T) {
				t.Parallel()
				repo := endpointRepo(t, body)
				_, err := scanFirst(t, repo, typeRegions{})
				require.ErrorIs(t, err, errBlockCount)
			})
		}
	})
}

func Test_moduleSource(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		for _, src := range []string{"./internal/a", "../../modules/kms"} {
			t.Run(src+" を返す", func(t *testing.T) {
				t.Parallel()
				got, err := moduleSource(parseBody(t, "module \"m\" {\n  source = \""+src+"\"\n}\n"))
				require.NoError(t, err)
				assert.Equal(t, src, got)
			})
		}
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		for name, body := range map[string]string{
			"source が無い":   "module \"m\" {}\n",
			"変数を使う":        "module \"m\" {\n  source = var.src\n}\n",
			"文字列でない":       "module \"m\" {\n  source = 1\n}\n",
			"null":         "module \"m\" {\n  source = null\n}\n",
			"registry を指す": "module \"m\" {\n  source = \"hashicorp/consul/aws\"\n}\n",
			"VCS を指す":      "module \"m\" {\n  source = \"git::https://example.com/m.git\"\n}\n",
			"絶対パス":         "module \"m\" {\n  source = \"/abs/m\"\n}\n",
			"接頭辞の無い相対パス":   "module \"m\" {\n  source = \"modules/kms\"\n}\n",
		} {
			t.Run(name+"なら弾く", func(t *testing.T) {
				t.Parallel()
				_, err := moduleSource(parseBody(t, body))
				require.ErrorIs(t, err, errModuleSource)
			})
		}
	})
}

func Test_sortedKeys(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("鍵を整列して返す", func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, []string{"a", "b"}, sortedKeys(map[string]bool{"b": true, "a": true}))
		})
	})
}

func Test_checkRegions(t *testing.T) {
	t.Parallel()

	const provider = "provider \"aws\" {\n  region = \"ap-northeast-1\"\n}\n"
	// atProvider は region 引数を持たないブロックだけの type。
	atProvider := func(hosts ...string) typeUse {
		return typeUse{hosts: hosts, regions: map[string]bool{"": true}}
	}
	regionsErr := func(repo string, dirs []string, uses map[string]typeUse) error {
		_, err := checkRegions(repo, dirs, uses)
		return err
	}

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("宛先の region が provider の region にあれば成功する", func(t *testing.T) {
			t.Parallel()
			repo := endpointRepo(t, provider)
			uses := map[string]typeUse{"aws_s3_": atProvider("iam.amazonaws.com", "*.s3.ap-northeast-1.amazonaws.com")}
			got, err := checkRegions(repo, []string{"r"}, uses)
			require.NoError(t, err)
			assert.Equal(t, map[string][]string{"aws_s3_": {"iam.amazonaws.com", "*.s3.ap-northeast-1.amazonaws.com"}}, got)
		})

		t.Run("region を含む宛先が無ければ provider を読まず、宛先をそのまま返す", func(t *testing.T) {
			t.Parallel()
			got, err := checkRegions(t.TempDir(), []string{"missing"}, map[string]typeUse{"aws_iam_": atProvider("iam.amazonaws.com")})
			require.NoError(t, err)
			assert.Equal(t, map[string][]string{"aws_iam_": {"iam.amazonaws.com"}}, got)
		})

		t.Run("ブロックの region 引数の region と宛先の region が一致すれば、provider を読まずに成功する", func(t *testing.T) {
			t.Parallel()
			uses := map[string]typeUse{"aws_chatbot_": {hosts: []string{"chatbot.us-west-2.amazonaws.com"}, regions: map[string]bool{"us-west-2": true}}}
			assert.NoError(t, regionsErr(t.TempDir(), []string{"missing"}, uses))
		})

		t.Run("provider の region と region 引数の region の両方に置く type は、両方の宛先を持てば成功する", func(t *testing.T) {
			t.Parallel()
			repo := endpointRepo(t, provider)
			uses := map[string]typeUse{"aws_kms_": {
				hosts:   []string{"kms.ap-northeast-1.amazonaws.com", "kms.us-west-2.amazonaws.com"},
				regions: map[string]bool{"": true, "us-west-2": true},
			}}
			got, err := checkRegions(repo, []string{"r"}, uses)
			require.NoError(t, err)
			assert.Equal(t, map[string][]string{"aws_kms_": {"kms.ap-northeast-1.amazonaws.com", "kms.us-west-2.amazonaws.com"}}, got)
		})

		t.Run("AWS が region を固定した global の宛先は provider の region と突き合わせない", func(t *testing.T) {
			t.Parallel()
			repo := endpointRepo(t, provider)
			uses := map[string]typeUse{"aws_organizations_": atProvider("organizations.us-east-1.amazonaws.com", "kms.ap-northeast-1.amazonaws.com")}
			assert.NoError(t, regionsErr(repo, []string{"r"}, uses))
		})

		t.Run("Account Management の us-east-1 の宛先は provider の region と突き合わせない", func(t *testing.T) {
			t.Parallel()
			repo := endpointRepo(t, provider)
			uses := map[string]typeUse{"aws_account_": atProvider("account.us-east-1.amazonaws.com")}
			got, err := checkRegions(repo, []string{"r"}, uses)
			require.NoError(t, err)
			assert.Equal(t, map[string][]string{"aws_account_": {"account.us-east-1.amazonaws.com"}}, got)
		})

		t.Run("type を置かない region の宛先は、その root で呼ぶ宛先から外す", func(t *testing.T) {
			t.Parallel()
			repo := endpointRepo(t, provider)
			got, err := checkRegions(repo, []string{"r"}, map[string]typeUse{"aws_kms_": atProvider("kms.ap-northeast-1.amazonaws.com", "kms.us-east-1.amazonaws.com")})
			require.NoError(t, err)
			assert.Equal(t, map[string][]string{"aws_kms_": {"kms.ap-northeast-1.amazonaws.com"}}, got)
		})

		t.Run("type を置かない region の宛先を外しても、region を持たない宛先と global の宛先は返す", func(t *testing.T) {
			t.Parallel()
			repo := endpointRepo(t, provider)
			uses := map[string]typeUse{"aws_organizations_": atProvider("iam.amazonaws.com", "organizations.us-east-1.amazonaws.com", "kms.ap-northeast-1.amazonaws.com", "kms.us-west-2.amazonaws.com")}
			got, err := checkRegions(repo, []string{"r"}, uses)
			require.NoError(t, err)
			assert.Equal(t, map[string][]string{"aws_organizations_": {"iam.amazonaws.com", "organizations.us-east-1.amazonaws.com", "kms.ap-northeast-1.amazonaws.com"}}, got)
		})

		t.Run("global の宛先だけなら provider を読まない", func(t *testing.T) {
			t.Parallel()
			uses := map[string]typeUse{"aws_organizations_": atProvider("organizations.us-east-1.amazonaws.com")}
			assert.NoError(t, regionsErr(t.TempDir(), []string{"missing"}, uses))
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("宛先の region が provider の region に無ければ弾く", func(t *testing.T) {
			t.Parallel()
			repo := endpointRepo(t, provider)
			err := regionsErr(repo, []string{"r"}, map[string]typeUse{"aws_kms_": atProvider("kms.us-east-1.amazonaws.com")})
			require.ErrorIs(t, err, ErrRegionMismatch)
			assert.Contains(t, err.Error(), "aws_kms_: ap-northeast-1 の宛先がありません（宛先の region: us-east-1）")
		})

		t.Run("region を含む宛先を持たない type の後の type も突き合わせる", func(t *testing.T) {
			t.Parallel()
			repo := endpointRepo(t, provider)
			uses := map[string]typeUse{
				"aws_iam_": atProvider("iam.amazonaws.com"),
				"aws_kms_": atProvider("kms.us-east-1.amazonaws.com"),
			}
			err := regionsErr(repo, []string{"r"}, uses)
			require.ErrorIs(t, err, ErrRegionMismatch)
			assert.Contains(t, err.Error(), "aws_kms_: ap-northeast-1 の宛先がありません")
		})

		t.Run("type を置く region のうち宛先の無いものがあれば弾く", func(t *testing.T) {
			t.Parallel()
			repo := endpointRepo(t, provider)
			uses := map[string]typeUse{"aws_kms_": {hosts: []string{"kms.ap-northeast-1.amazonaws.com"}, regions: map[string]bool{"": true, "us-west-2": true}}}
			err := regionsErr(repo, []string{"r"}, uses)
			require.ErrorIs(t, err, ErrRegionMismatch)
			assert.Contains(t, err.Error(), "aws_kms_: us-west-2")
		})

		t.Run("region 引数の region に宛先が無ければ、provider の region の宛先があっても弾く", func(t *testing.T) {
			t.Parallel()
			repo := endpointRepo(t, provider)
			uses := map[string]typeUse{"aws_chatbot_": {hosts: []string{"chatbot.ap-northeast-1.amazonaws.com"}, regions: map[string]bool{"us-west-2": true}}}
			err := regionsErr(repo, []string{"r"}, uses)
			require.ErrorIs(t, err, ErrRegionMismatch)
			assert.Contains(t, err.Error(), "aws_chatbot_: us-west-2 の宛先がありません（宛先の region: ap-northeast-1）")
		})

		t.Run("provider の region が 2 つ以上なら、宛先の region が片方に当たっても弾く", func(t *testing.T) {
			t.Parallel()
			repo := endpointRepo(t, provider+"provider \"aws\" {\n  alias  = \"us\"\n  region = \"us-east-1\"\n}\n")
			err := regionsErr(repo, []string{"r"}, map[string]typeUse{"aws_kms_": atProvider("kms.ap-northeast-1.amazonaws.com")})
			require.ErrorIs(t, err, ErrRegionNotOne)
			assert.Contains(t, err.Error(), "ap-northeast-1, us-east-1")
		})

		t.Run("provider を読めなければ弾く", func(t *testing.T) {
			t.Parallel()
			repo := endpointRepo(t, "resource \"aws_x\" \"x\" {}\n")
			err := regionsErr(repo, []string{"r"}, map[string]typeUse{"aws_kms_": atProvider("kms.ap-northeast-1.amazonaws.com")})
			require.ErrorIs(t, err, ErrRegionUnknown)
		})

		t.Run("wildcard の付いた global の宛先は突き合わせから外さない", func(t *testing.T) {
			t.Parallel()
			repo := endpointRepo(t, provider)
			err := regionsErr(repo, []string{"r"}, map[string]typeUse{"aws_organizations_": atProvider("*.organizations.us-east-1.amazonaws.com")})
			require.ErrorIs(t, err, ErrRegionMismatch)
		})

		t.Run("global の宛先が混ざっていても、provider を読めなければ弾く", func(t *testing.T) {
			t.Parallel()
			uses := map[string]typeUse{"aws_organizations_": atProvider("organizations.us-east-1.amazonaws.com", "kms.ap-northeast-1.amazonaws.com")}
			require.ErrorIs(t, regionsErr(t.TempDir(), []string{"missing"}, uses), ErrRegionUnknown)
		})

		t.Run("global の宛先と同じサービスでも、別の region の宛先は弾く", func(t *testing.T) {
			t.Parallel()
			repo := endpointRepo(t, provider)
			err := regionsErr(repo, []string{"r"}, map[string]typeUse{"aws_organizations_": atProvider("organizations.us-west-2.amazonaws.com")})
			require.ErrorIs(t, err, ErrRegionMismatch)
			assert.Contains(t, err.Error(), "aws_organizations_: ap-northeast-1 の宛先がありません（宛先の region: us-west-2）")
		})
	})
}

func Test_hostRegion(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		for host, want := range map[string]string{
			"kms.ap-northeast-1.amazonaws.com":         "ap-northeast-1",
			"*.s3-control.us-gov-west-1.amazonaws.com": "us-gov-west-1",
			"s3-us-west-2.amazonaws.com":               "us-west-2",
			"iam.amazonaws.com":                        "",
			"s3-control.amazonaws.com":                 "",
			"s3-external-1.amazonaws.com":              "",
		} {
			t.Run(host+" の region は「"+want+"」", func(t *testing.T) {
				t.Parallel()
				assert.Equal(t, want, hostRegion(host))
			})
		}
	})
}

func Test_providerRegions(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("辿ったディレクトリの aws の provider の region を重複なく整列して返す", func(t *testing.T) {
			t.Parallel()
			repo := endpointRepo(t, "provider \"aws\" {\n  region = \"us-east-1\"\n}\nprovider \"aws\" {\n  alias  = \"a\"\n  region = \"ap-northeast-1\"\n}\n")
			writeFile(t, repo, "m/main.tf", "provider \"aws\" {\n  region = \"us-east-1\"\n}\nprovider \"other\" {}\n")
			got, err := providerRegions(repo, []string{"r", "m"})
			require.NoError(t, err)
			assert.Equal(t, []string{"ap-northeast-1", "us-east-1"}, got)
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("aws の provider が無ければ弾く", func(t *testing.T) {
			t.Parallel()
			repo := endpointRepo(t, "provider \"other\" {}\n")
			_, err := providerRegions(repo, []string{"r"})
			require.ErrorIs(t, err, ErrRegionUnknown)
		})

		t.Run("ファイルの失敗を伝播する", func(t *testing.T) {
			t.Parallel()
			repo := endpointRepo(t, "provider \"aws\" {\n")
			_, err := providerRegions(repo, []string{"r"})
			require.ErrorIs(t, err, errTerraformSyntax)
		})

		t.Run("リポジトリを開けなければ弾く", func(t *testing.T) {
			t.Parallel()
			_, err := providerRegions(filepath.Join(t.TempDir(), "missing"), []string{"r"})
			require.ErrorIs(t, err, os.ErrNotExist)
		})
	})
}

func Test_regionAttribute(t *testing.T) {
	t.Parallel()

	block := func(t *testing.T, src string) *hclsyntax.Block {
		t.Helper()
		f, diags := hclsyntax.ParseConfig([]byte(src), "t.tf", hcl.InitialPos)
		require.False(t, diags.HasErrors(), diags.Error())
		body, ok := f.Body.(*hclsyntax.Body)
		require.True(t, ok)
		return body.Blocks[0]
	}

	literal := func(t *testing.T, attr *hclsyntax.Attribute) string {
		t.Helper()
		got, ok := regionLiteral(attr)
		require.True(t, ok)
		return got
	}

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("resource の直下の region 引数を返す", func(t *testing.T) {
			t.Parallel()
			attr, ok, err := regionAttribute(block(t, "resource \"aws_a\" \"x\" {\n  region = \"us-west-2\"\n}\n"))
			require.NoError(t, err)
			require.True(t, ok)
			assert.Equal(t, "us-west-2", literal(t, attr))
		})

		t.Run("action の config の中の region 引数を返す", func(t *testing.T) {
			t.Parallel()
			attr, ok, err := regionAttribute(block(t, "action \"aws_a\" \"x\" {\n  config {\n    region = \"us-east-1\"\n  }\n}\n"))
			require.NoError(t, err)
			require.True(t, ok)
			assert.Equal(t, "us-east-1", literal(t, attr))
		})

		for name, src := range map[string]string{
			"region 引数を持たない resource":        "resource \"aws_a\" \"x\" {}\n",
			"config の中の region を持つ resource": "resource \"aws_a\" \"x\" {\n  config {\n    region = \"us-east-1\"\n  }\n}\n",
			"config を持たない action":            "action \"aws_a\" \"x\" {}\n",
			"config に region 引数を持たない action": "action \"aws_a\" \"x\" {\n  config {}\n}\n",
		} {
			t.Run(name+"は region 引数を持たない", func(t *testing.T) {
				t.Parallel()
				_, ok, err := regionAttribute(block(t, src))
				require.NoError(t, err)
				assert.False(t, ok)
			})
		}
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		for name, src := range map[string]string{
			"config の外に region を持つ action":   "action \"aws_a\" \"x\" {\n  region = \"us-east-1\"\n}\n",
			"config の外と中に region を持つ action": "action \"aws_a\" \"x\" {\n  region = \"us-west-2\"\n  config {\n    region = \"us-east-1\"\n  }\n}\n",
			"config が 2 つの action":           "action \"aws_a\" \"x\" {\n  config {}\n  config {\n    region = \"us-east-1\"\n  }\n}\n",
			"dynamic の config を持つ action":    "action \"aws_a\" \"x\" {\n  dynamic \"config\" {\n    for_each = []\n    content {}\n  }\n}\n",
		} {
			t.Run(name+"を弾く", func(t *testing.T) {
				t.Parallel()
				_, _, err := regionAttribute(block(t, src))
				require.ErrorIs(t, err, ErrBlockRegion)
			})
		}
	})
}

func Test_regionLiteral(t *testing.T) {
	t.Parallel()

	attr := func(t *testing.T, value string) *hclsyntax.Attribute {
		t.Helper()
		return parseBody(t, "x {\n  region = "+value+"\n}\n").Attributes["region"]
	}

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("region の形のリテラルを返す", func(t *testing.T) {
			t.Parallel()
			got, ok := regionLiteral(attr(t, "\"us-west-2\""))
			assert.True(t, ok)
			assert.Equal(t, "us-west-2", got)
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		for name, value := range map[string]string{
			"変数":              "var.region",
			"region の形でない文字列": "\"tokyo\"",
			"文字列でない値":         "1",
			"null":            "null",
			"空文字列":            "\"\"",
			"補間を含む文字列":        "\"${var.r}\"",
		} {
			t.Run(name+"なら読めない", func(t *testing.T) {
				t.Parallel()
				_, ok := regionLiteral(attr(t, value))
				assert.False(t, ok)
			})
		}
	})
}

func Test_fileRegions(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("aws の provider の region を足す", func(t *testing.T) {
			t.Parallel()
			repo := endpointRepo(t, "provider \"aws\" {\n  region = \"ap-northeast-1\"\n}\n")
			found := map[string]bool{}
			require.NoError(t, fileRegions(openRoot(t, repo), "r/main.tf", found))
			assert.Equal(t, map[string]bool{"ap-northeast-1": true}, found)
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("読めないファイルを弾く", func(t *testing.T) {
			t.Parallel()
			require.ErrorIs(t, fileRegions(openRoot(t, t.TempDir()), "missing.tf", map[string]bool{}), os.ErrNotExist)
		})

		for name, body := range map[string]string{
			"region が無い":            "provider \"aws\" {}\n",
			"region が変数":            "provider \"aws\" {\n  region = var.region\n}\n",
			"region が region の形でない": "provider \"aws\" {\n  region = \"tokyo\"\n}\n",
			"region が文字列でない":        "provider \"aws\" {\n  region = 1\n}\n",
			"region が null":         "provider \"aws\" {\n  region = null\n}\n",
		} {
			t.Run(name+"なら弾く", func(t *testing.T) {
				t.Parallel()
				repo := endpointRepo(t, body)
				require.ErrorIs(t, fileRegions(openRoot(t, repo), "r/main.tf", map[string]bool{}), ErrRegionUnknown)
			})
		}

		t.Run("解釈できない構文を弾く", func(t *testing.T) {
			t.Parallel()
			repo := endpointRepo(t, "provider \"aws\" {\n")
			require.ErrorIs(t, fileRegions(openRoot(t, repo), "r/main.tf", map[string]bool{}), errTerraformSyntax)
		})
	})
}

func Test_Decl_RootHosts(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("root の型が当たった type ごとに宛先を返し、宛先の無い type も key に含める", func(t *testing.T) {
			t.Parallel()
			s := endpointSSOT(t, "[type.aws_kms_]\nhosts = [\"kms.test\"]\n[type.aws_none]\nhosts = []\n[type.aws_s3_]\nhosts = [\"s3.test\"]\n")
			repo := endpointRepo(t, "resource \"aws_kms_key\" \"k\" {}\nresource \"aws_kms_alias\" \"a\" {}\ndata \"aws_none\" \"n\" {}\n")
			got, err := s.RootHosts(repo, "r")
			require.NoError(t, err)
			assert.Equal(t, map[string][]string{"aws_kms_": {"kms.test"}, "aws_none": nil}, got)
		})

		t.Run("返した宛先を書き換えても、宣言の宛先は変わらない", func(t *testing.T) {
			t.Parallel()
			s := endpointSSOT(t, "[type.aws_kms_]\nhosts = [\"kms.test\"]\n")
			repo := endpointRepo(t, "resource \"aws_kms_key\" \"k\" {}\n")
			got, err := s.RootHosts(repo, "r")
			require.NoError(t, err)
			got["aws_kms_"][0] = "other.test"
			assert.Equal(t, []string{"kms.test"}, s.TypeHosts("aws_kms_"))
		})

		t.Run("module を辿り、root が型を置く region の宛先だけを返す", func(t *testing.T) {
			t.Parallel()
			s := endpointSSOT(t, "[type.aws_kms_]\nhosts = [\"kms.ap-northeast-1.amazonaws.com\", \"kms.us-east-1.amazonaws.com\"]\n")
			repo := endpointRepo(t, "provider \"aws\" {\n  region = \"ap-northeast-1\"\n}\nmodule \"m\" {\n  source = \"./m\"\n}\n")
			writeFile(t, repo, "r/m/main.tf", "resource \"aws_kms_key\" \"k\" {}\n")
			got, err := s.RootHosts(repo, "r")
			require.NoError(t, err)
			assert.Equal(t, map[string][]string{"aws_kms_": {"kms.ap-northeast-1.amazonaws.com"}}, got)
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("type に当たらない型は、root と型を名指して弾く", func(t *testing.T) {
			t.Parallel()
			s := endpointSSOT(t, "[type.aws_kms_]\nhosts = [\"kms.test\"]\n")
			_, err := s.RootHosts(endpointRepo(t, "resource \"aws_s3_bucket\" \"b\" {}\n"), "r")
			require.ErrorIs(t, err, ErrTypeUnmapped)
			assert.Contains(t, err.Error(), "root r: aws_s3_bucket")
		})

		t.Run("型が 1 件も無い root は、root を名指して弾く", func(t *testing.T) {
			t.Parallel()
			s := endpointSSOT(t, "[type.aws_kms_]\nhosts = [\"kms.test\"]\n")
			_, err := s.RootHosts(endpointRepo(t, "locals {}\n"), "r")
			require.ErrorIs(t, err, ErrNoTypes)
			assert.Contains(t, err.Error(), "root r")
		})

		t.Run("型を置く region の宛先が type に無ければ、root を名指して弾く", func(t *testing.T) {
			t.Parallel()
			s := endpointSSOT(t, "[type.aws_kms_]\nhosts = [\"kms.us-east-1.amazonaws.com\"]\n")
			repo := endpointRepo(t, "provider \"aws\" {\n  region = \"ap-northeast-1\"\n}\nresource \"aws_kms_key\" \"k\" {}\n")
			_, err := s.RootHosts(repo, "r")
			require.ErrorIs(t, err, ErrRegionMismatch)
			assert.Contains(t, err.Error(), "root r")
		})
	})
}

func Test_relTo(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("root からの相対パスを返す", func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, filepath.Join("usecases", "u"), relTo("/repo", filepath.Join("/repo", "usecases", "u")))
		})

		t.Run("相対化できなければ元のパスを返す", func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, "u", relTo("/repo", "u"))
		})
	})
}

func TestModuleDirs(t *testing.T) {
	t.Parallel()

	t.Run("root と、相対の source で辿った module のディレクトリを返す", func(t *testing.T) {
		t.Parallel()
		repo := t.TempDir()
		writeFile(t, repo, "env/t/main.tf", "module \"m\" {\n  source = \"../../modules/m\"\n}\nresource \"aws_s3_bucket\" \"a\" {}\n")
		writeFile(t, repo, "modules/m/main.tf", "resource \"aws_s3_bucket\" \"b\" {}\n")
		writeFile(t, repo, "modules/other/main.tf", "resource \"aws_s3_bucket\" \"c\" {}\n")
		got, err := ModuleDirs(repo, "env/t")
		require.NoError(t, err)
		assert.Equal(t, []string{"env/t", "modules/m"}, got)
	})

	t.Run("root を辿れなければ誤りを返す", func(t *testing.T) {
		t.Parallel()
		_, err := ModuleDirs(t.TempDir(), "env/none")
		require.Error(t, err)
	})
}

func TestReferenceDirs(t *testing.T) {
	t.Parallel()

	t.Run("reference の root が辿るディレクトリを重複なく返す", func(t *testing.T) {
		t.Parallel()
		repo := t.TempDir()
		ref := "module \"m\" {\n  source = \"../../../modules/m\"\n}\n"
		writeFile(t, repo, "usecases/a/reference/main.tf", ref)
		writeFile(t, repo, "usecases/b/reference/main.tf", ref)
		writeFile(t, repo, "modules/m/main.tf", "resource \"aws_s3_bucket\" \"m\" {}\n")
		got, err := ReferenceDirs(repo)
		require.NoError(t, err)
		assert.Equal(t, []string{"modules/m", "usecases/a/reference", "usecases/b/reference"}, got)
	})

	t.Run("reference の root が無ければ ErrNoReferenceRoots", func(t *testing.T) {
		t.Parallel()
		_, err := ReferenceDirs(t.TempDir())
		require.ErrorIs(t, err, ErrNoReferenceRoots)
	})

	t.Run("辿れない reference は誤りを返す", func(t *testing.T) {
		t.Parallel()
		repo := t.TempDir()
		writeFile(t, repo, "usecases/a/reference/main.tf", "module \"m\" {\n  source = \"../../../modules/none\"\n}\n")
		_, err := ReferenceDirs(repo)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "usecases/a/reference")
	})
}

func Test_soleProvider_get(t *testing.T) {
	t.Parallel()

	t.Run("ただ 1 つの region を返し、覚える", func(t *testing.T) {
		t.Parallel()
		p := &soleProvider{repo: endpointRepo(t, providerTF), dirs: []string{"r"}}
		got, err := p.get()
		require.NoError(t, err)
		assert.Equal(t, "ap-northeast-1", got)
		p.repo = t.TempDir()
		got, err = p.get()
		require.NoError(t, err)
		assert.Equal(t, "ap-northeast-1", got, "2回目は読み直さない")
	})

	t.Run("region が 2 つなら ErrRegionNotOne", func(t *testing.T) {
		t.Parallel()
		repo := endpointRepo(t, providerTF+"provider \"aws\" {\n  alias  = \"use1\"\n  region = \"us-east-1\"\n}\n")
		_, err := (&soleProvider{repo: repo, dirs: []string{"r"}}).get()
		require.ErrorIs(t, err, ErrRegionNotOne)
	})

	t.Run("provider が無ければ ErrRegionUnknown", func(t *testing.T) {
		t.Parallel()
		_, err := (&soleProvider{repo: endpointRepo(t, "locals {}\n"), dirs: []string{"r"}}).get()
		require.ErrorIs(t, err, ErrRegionUnknown)
	})
}

func Test_regionalHosts(t *testing.T) {
	t.Parallel()

	got := regionalHosts([]string{"kms.us-east-1.amazonaws.com", "s3.amazonaws.com", "organizations.us-east-1.amazonaws.com", "s3-us-west-2.amazonaws.com"})
	assert.Equal(t, map[string]string{"kms.us-east-1.amazonaws.com": "us-east-1", "s3-us-west-2.amazonaws.com": "us-west-2"}, got,
		"region を持たない宛先と global の宛先は除く")
}

func Test_placedRegions(t *testing.T) {
	t.Parallel()

	t.Run("空の region を provider の region に置き換える", func(t *testing.T) {
		t.Parallel()
		p := &soleProvider{repo: endpointRepo(t, providerTF), dirs: []string{"r"}}
		got, err := placedRegions(map[string]bool{"": true, "us-east-1": true}, p)
		require.NoError(t, err)
		assert.Equal(t, map[string]bool{"ap-northeast-1": true, "us-east-1": true}, got)
	})

	t.Run("空の region が無ければ provider を読まない", func(t *testing.T) {
		t.Parallel()
		got, err := placedRegions(map[string]bool{"us-east-1": true}, &soleProvider{repo: t.TempDir()})
		require.NoError(t, err)
		assert.Equal(t, map[string]bool{"us-east-1": true}, got)
	})

	t.Run("provider の region を読めなければ落とす", func(t *testing.T) {
		t.Parallel()
		_, err := placedRegions(map[string]bool{"": true}, &soleProvider{repo: endpointRepo(t, "locals {}\n"), dirs: []string{"r"}})
		require.ErrorIs(t, err, ErrRegionUnknown)
	})
}

func Test_hostsInRegions(t *testing.T) {
	t.Parallel()

	hosts := []string{"a.test", "kms.us-east-1.test", "kms.us-west-2.test"}
	regional := map[string]string{"kms.us-east-1.test": "us-east-1", "kms.us-west-2.test": "us-west-2"}

	t.Run("region を持たない宛先と置く region の宛先を hosts の順で返す", func(t *testing.T) {
		t.Parallel()
		got, err := hostsInRegions("aws_kms_", hosts, regional, map[string]bool{"us-west-2": true})
		require.NoError(t, err)
		assert.Equal(t, []string{"a.test", "kms.us-west-2.test"}, got)
	})

	t.Run("置く region の宛先が無ければ ErrRegionMismatch", func(t *testing.T) {
		t.Parallel()
		_, err := hostsInRegions("aws_kms_", hosts, regional, map[string]bool{"eu-west-1": true})
		require.ErrorIs(t, err, ErrRegionMismatch)
		assert.ErrorContains(t, err, "aws_kms_: eu-west-1 の宛先がありません（宛先の region: us-east-1, us-west-2）")
	})
}
