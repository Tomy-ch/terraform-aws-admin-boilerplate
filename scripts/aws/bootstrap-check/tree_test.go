package main

import (
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/zclconf/go-cty/cty"
)

const (
	cleanMain = `module "organization_baseline" {
	source = "../../../usecases/organization-baseline"

	bootstrapping = []
}
`
	cleanProviders = `provider "aws" {
	region = "ap-northeast-1"
}
`
	// memberProvider は、立ち上げの間の providers.tf の形（member-bootstrap.md の 1）。
	memberProvider = `provider "aws" {
	alias  = "security"
	region = "ap-northeast-1"

	assume_role {
		role_arn = "arn:aws:iam::${module.organization_baseline.bootstrapping_account_ids["security"]}:role/OrganizationAccountAccessRole"
	}
}
`
)

// fakeTree は、path から内容への map を、ディレクトリの直下の名前を返す listDir と readFile にする。
func fakeTree(files map[string]string) (func(string) ([]string, error), func(string) ([]byte, error)) {
	list := func(dir string) ([]string, error) {
		var out []string

		for name := range files {
			if rest, ok := strings.CutPrefix(name, dir+"/"); ok && !strings.Contains(rest, "/") {
				out = append(out, rest)
			}
		}

		sort.Strings(out)

		return out, nil
	}

	read := func(name string) ([]byte, error) {
		s, ok := files[name]
		if !ok {
			return nil, os.ErrNotExist
		}

		return []byte(s), nil
	}

	return list, read
}

func tree(main, providers string) map[string]string {
	return map[string]string{
		identityDir + "/main.tf":      main,
		identityDir + "/providers.tf": providers,
	}
}

func Test_treeCheck(t *testing.T) {
	t.Parallel()

	t.Run("desc は段2-4 の前提を名指し、aws を起動せずに木の判定を返す", func(t *testing.T) {
		t.Parallel()

		list, read := fakeTree(tree(cleanMain, memberProvider))
		c := treeCheck(".", list, read)

		assert.Equal(t, "段2-4 の前提 env/admin/identity が立ち上げの中のメンバーアカウントを持たない", c.desc)

		v, err := c.eval(newQuery(func(args ...string) awsResult {
			t.Errorf("aws を起動した: %v", args)

			return awsResult{}
		}, testRegion))

		require.NoError(t, err)
		assert.False(t, v.ok)
		assert.Contains(t, v.reason, "provider aws.security")
	})
}

func Test_bootstrapFreeTree(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		files map[string]string
		want  verdict
	}{
		"bootstrapping が空で、provider が module を参照しなければ ok": {
			files: tree(cleanMain, cleanProviders),
			want:  verdict{ok: true},
		},
		"bootstrapping を省いた形（既定の []）も ok": {
			files: tree("module \"organization_baseline\" {\n  source = \"../../../usecases/organization-baseline\"\n}\n", cleanProviders),
			want:  verdict{ok: true},
		},
		"bootstrapping にアカウントが在れば NG": {
			files: tree("module \"organization_baseline\" {\n  source        = \"../../../usecases/organization-baseline\"\n  bootstrapping = [\"security\", \"log-archive\"]\n}\n", cleanProviders),
			want:  verdict{reason: "env/admin/identity/main.tf: bootstrapping に立ち上げの中のアカウントが 2 個在る"},
		},
		"bootstrapping が直書きでなければ、読めないものとして NG": {
			files: tree("module \"organization_baseline\" {\n  source        = \"../../../usecases/organization-baseline\"\n  bootstrapping = local.waves\n}\n", cleanProviders),
			want:  verdict{reason: "env/admin/identity/main.tf: bootstrapping が、リストの直書きではない"},
		},
		"bootstrapping が空でも、provider が module の出力を参照すれば NG": {
			files: tree(cleanMain, cleanProviders+memberProvider),
			want:  verdict{reason: "env/admin/identity/providers.tf: provider aws.security が module の出力（module.organization_baseline）を参照する"},
		},
		"両方が崩れていれば、両方の理由を出す": {
			files: tree("module \"organization_baseline\" {\n  source        = \"../../../usecases/organization-baseline\"\n  bootstrapping = [\"dev\"]\n}\n", memberProvider),
			want:  verdict{reason: "env/admin/identity/main.tf: bootstrapping に立ち上げの中のアカウントが 1 個在る。env/admin/identity/providers.tf: provider aws.security が module の出力（module.organization_baseline）を参照する"},
		},
		"organization-baseline の module が無ければ、検査の対象を失ったものとして NG": {
			files: tree("module \"other\" {\n  source = \"../../../usecases/state-backend\"\n}\n", cleanProviders),
			want:  verdict{reason: "source が usecases/organization-baseline を指す module が1つではない（0 個: 無い）"},
		},
		"identity root から2段の source は organization-baseline を指さないので、数えずに NG": {
			files: tree("module \"organization_baseline\" {\n  source = \"../../usecases/organization-baseline\"\n}\n", cleanProviders),
			want:  verdict{reason: "source が usecases/organization-baseline を指す module が1つではない（0 個: 無い）"},
		},
		"別の書き方の source で同じ module を足しても数え、その bootstrapping を見る": {
			files: map[string]string{
				identityDir + "/main.tf":  cleanMain,
				identityDir + "/extra.tf": "module \"ob2\" {\n  source        = \"../../../usecases/./organization-baseline\"\n  bootstrapping = [\"dev\"]\n}\n",
			},
			want: verdict{reason: "source が usecases/organization-baseline を指す module が1つではない（2 個: env/admin/identity/extra.tf の module ob2・env/admin/identity/main.tf の module organization_baseline）。env/admin/identity/extra.tf: bootstrapping に立ち上げの中のアカウントが 1 個在る"},
		},
		"provider が local を経由して module の出力を読んでも NG": {
			files: tree(cleanMain, "locals {\n\troles = { dev = local.ids[\"dev\"] }\n\tids   = module.organization_baseline.account_ids\n}\n\nprovider \"aws\" {\n\talias = \"dev\"\n\n\tassume_role {\n\t\trole_arn = local.roles.dev\n\t}\n}\n"),
			want:  verdict{reason: "env/admin/identity/providers.tf: provider aws.dev が module の出力（module.organization_baseline）を参照する"},
		},
		"別のファイルの local を経由して、別の名前の module を読む provider も NG": {
			files: map[string]string{
				identityDir + "/main.tf":      cleanMain + "\nlocals {\n\tmember_ids = module.members.ids\n}\n",
				identityDir + "/providers.tf": "provider \"google\" {\n\talias   = \"m\"\n\tproject = local.member_ids[0]\n}\n",
			},
			want: verdict{reason: "env/admin/identity/providers.tf: provider google.m が module の出力（module.members）を参照する"},
		},
		"同じ名前の local が2つのファイルに在れば、どちらかを捨てずに NG": {
			files: map[string]string{
				identityDir + "/a.tf":         cleanMain + "\nlocals {\n\tr = module.organization_baseline.account_ids\n}\n",
				identityDir + "/z.tf":         "locals {\n\tr = \"ap-northeast-1\"\n}\n",
				identityDir + "/providers.tf": "provider \"aws\" {\n\tregion = local.r\n}\n",
			},
			want: verdict{reason: "env/admin/identity/z.tf: local r が2か所で定義されている"},
		},
		"木の外を経る source の module が在れば、数えずに NG": {
			files: map[string]string{
				identityDir + "/main.tf":  cleanMain,
				identityDir + "/extra.tf": "module \"ob2\" {\n\tsource = \"../../../../checkout/usecases/organization-baseline\"\n}\n",
			},
			want: verdict{reason: "env/admin/identity/extra.tf: module ob2 の source が木の外を経る（../../../../checkout/usecases/organization-baseline）"},
		},
		"木の外を経る source は、organization-baseline でない module でも NG": {
			files: map[string]string{
				identityDir + "/main.tf":  cleanMain,
				identityDir + "/other.tf": "module \"x\" {\n\tsource = \"../../../../vendor/usecases/state-backend\"\n}\n",
			},
			want: verdict{reason: "env/admin/identity/other.tf: module x の source が木の外を経る（../../../../vendor/usecases/state-backend）"},
		},
		"local が互いを参照しても、たどり終えて判定する": {
			files: tree(cleanMain, "locals {\n\ta = local.b\n\tb = local.a\n}\n\nprovider \"aws\" {\n\tregion = local.a\n}\n"),
			want:  verdict{ok: true},
		},
		".tf.json が在れば、読まない形として NG": {
			files: map[string]string{
				identityDir + "/main.tf":           cleanMain,
				identityDir + "/providers.tf.json": "{}",
			},
			want: verdict{reason: "この確認が読まない形のファイルが在る（env/admin/identity/providers.tf.json）"},
		},
		"override のファイルが在れば、読まない形として NG": {
			files: map[string]string{
				identityDir + "/main.tf":          cleanMain,
				identityDir + "/main_override.tf": "module \"organization_baseline\" {\n\tbootstrapping = [\"dev\"]\n}\n",
				identityDir + "/override.tf":      "",
			},
			want: verdict{reason: "この確認が読まない形のファイルが在る（env/admin/identity/main_override.tf・env/admin/identity/override.tf）"},
		},
		"organization-baseline の module が2つなら NG": {
			files: map[string]string{
				identityDir + "/main.tf":  cleanMain,
				identityDir + "/extra.tf": "module \"organization_baseline_2\" {\n  source = \"../../../usecases/organization-baseline\"\n}\n",
			},
			want: verdict{reason: "source が usecases/organization-baseline を指す module が1つではない（2 個: env/admin/identity/extra.tf の module organization_baseline_2・env/admin/identity/main.tf の module organization_baseline）"},
		},
		".tf が1つも無ければ NG": {
			files: map[string]string{},
			want:  verdict{reason: "env/admin/identity に .tf が無い"},
		},
		".tf でないファイルだけが在っても .tf が無いとして NG": {
			files: map[string]string{identityDir + "/README.md": "x", identityDir + "/main.tftest.hcl": "run \"x\" {}\n"},
			want:  verdict{reason: "env/admin/identity に .tf が無い"},
		},
		"HCL として読めなければ NG": {
			files: tree(cleanMain, "provider \"aws\" {\n"),
			want:  verdict{reason: "env/admin/identity/providers.tf を HCL として読めない: "},
		},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			list, read := fakeTree(tc.files)
			got := bootstrapFreeTree(".", list, read)

			assert.Equal(t, tc.want.ok, got.ok)

			if name == "HCL として読めなければ NG" {
				assert.True(t, strings.HasPrefix(got.reason, tc.want.reason), got.reason)
				assert.Greater(t, len(got.reason), len(tc.want.reason), "HCL の診断の本文を添える")

				return
			}

			assert.Equal(t, tc.want.reason, got.reason)
		})
	}

	t.Run("列挙が失敗すれば NG に理由を添える", func(t *testing.T) {
		t.Parallel()

		got := bootstrapFreeTree(".", func(string) ([]string, error) { return nil, errors.New("boom") }, nil)

		assert.Equal(t, verdict{reason: "env/admin/identity を列挙できない: boom"}, got)
	})

	t.Run("列挙の順に依らず、読まない形のファイルを名前の順に出す", func(t *testing.T) {
		t.Parallel()

		files := map[string]string{
			identityDir + "/z.tf":          "",
			identityDir + "/main.tf":       cleanMain,
			identityDir + "/b_override.tf": "",
			identityDir + "/c_override.tf": "",
			identityDir + "/a.tf.json":     "{}",
		}
		list, read := fakeTree(files)
		reversed := func(dir string) ([]string, error) {
			out, err := list(dir)
			sort.Sort(sort.Reverse(sort.StringSlice(out)))

			return out, err
		}

		assert.Equal(t, verdict{reason: "この確認が読まない形のファイルが在る（env/admin/identity/a.tf.json・env/admin/identity/b_override.tf・env/admin/identity/c_override.tf）"}, bootstrapFreeTree(".", reversed, read))
	})

	t.Run("-tf-base の下の木を読み、理由もその path で出す", func(t *testing.T) {
		t.Parallel()

		list, read := fakeTree(map[string]string{
			"base/" + identityDir + "/main.tf":      cleanMain,
			"base/" + identityDir + "/providers.tf": memberProvider,
			identityDir + "/main.tf":                cleanMain,
		})

		assert.Equal(t, verdict{reason: "base/env/admin/identity/providers.tf: provider aws.security が module の出力（module.organization_baseline）を参照する"}, bootstrapFreeTree("base", list, read))
		assert.Equal(t, verdict{ok: true}, bootstrapFreeTree(".", list, read), "base でない木は ok なので、読んだのは base の木である")
	})

	t.Run("列挙したファイルが読めなければ NG に理由を添える", func(t *testing.T) {
		t.Parallel()

		list := func(string) ([]string, error) { return []string{"main.tf"}, nil }
		got := bootstrapFreeTree(".", list, func(string) ([]byte, error) { return nil, errors.New("denied") })

		assert.Equal(t, verdict{reason: "env/admin/identity/main.tf を読めない: denied"}, got)
	})
}

func Test_readDirNames(t *testing.T) {
	t.Parallel()

	t.Run("glob の記号を含む名前のディレクトリでも、直下の名前を返す", func(t *testing.T) {
		t.Parallel()

		dir := filepath.Join(t.TempDir(), "x[1]")
		require.NoError(t, os.MkdirAll(filepath.Join(dir, "sub"), 0o700))
		require.NoError(t, os.WriteFile(filepath.Join(dir, "main.tf"), nil, 0o600))

		got, err := readDirNames(dir)

		require.NoError(t, err)
		assert.Equal(t, []string{"main.tf", "sub"}, got)
	})

	t.Run("無いディレクトリはエラーを返す", func(t *testing.T) {
		t.Parallel()

		_, err := readDirNames(filepath.Join(t.TempDir(), "none"))
		require.ErrorIs(t, err, os.ErrNotExist)
	})

	t.Run("木の確認が、glob の記号を含む根の下の木を、その名前のまま読む", func(t *testing.T) {
		t.Parallel()

		base := filepath.Join(t.TempDir(), "checkout[1]")
		dir := filepath.Join(base, filepath.FromSlash(identityDir))
		require.NoError(t, os.MkdirAll(dir, 0o700))
		require.NoError(t, os.WriteFile(filepath.Join(dir, "main.tf"), []byte(cleanMain), 0o600))
		require.NoError(t, os.WriteFile(filepath.Join(dir, "providers.tf"), []byte(memberProvider), 0o600))

		got := bootstrapFreeTree(filepath.ToSlash(base), readDirNames, os.ReadFile)

		assert.False(t, got.ok)
		assert.Contains(t, got.reason, "provider aws.security が module の出力（module.organization_baseline）を参照する")
	})
}

// parseBlock は、src の最初の block を返す。
func parseBlock(t *testing.T, src string) *hclsyntax.Block {
	t.Helper()

	f, diags := hclsyntax.ParseConfig([]byte(src), "x.tf", hcl.InitialPos)
	require.False(t, diags.HasErrors(), diags.Error())

	body, ok := f.Body.(*hclsyntax.Body)
	require.True(t, ok)
	require.NotEmpty(t, body.Blocks)

	return body.Blocks[0]
}

func Test_moduleSource(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		src  string
		want string
	}{
		"直書きの source を返す": {"module \"a\" {\n  source = \"../../usecases/x\"\n}\n", "../../usecases/x"},
		"source が無ければ空":   {"module \"a\" {\n}\n", ""},
		"直書きでなければ空":       {"module \"a\" {\n  source = local.s\n}\n", ""},
		"null なら空":        {"module \"a\" {\n  source = null\n}\n", ""},
		"文字列でなければ空":       {"module \"a\" {\n  source = 1\n}\n", ""},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tc.want, moduleSource(parseBlock(t, tc.src)))
		})
	}
}

func Test_bootstrappingProblem(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		src  string
		want string
	}{
		"空のリストなら理由は無い":   {"module \"a\" {\n  bootstrapping = []\n}\n", ""},
		"省けば理由は無い":       {"module \"a\" {\n}\n", ""},
		"要素が在れば数を出す":     {"module \"a\" {\n  bootstrapping = [\"dev\"]\n}\n", "bootstrapping に立ち上げの中のアカウントが 1 個在る"},
		"リストの直書きでなければ理由": {"module \"a\" {\n  bootstrapping = var.b\n}\n", "bootstrapping が、リストの直書きではない"},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tc.want, bootstrappingProblem(parseBlock(t, tc.src)))
		})
	}
}

func Test_moduleRefs(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		src  string
		want []string
	}{
		"1つの式の中の参照も名前の順に出す": {"provider \"aws\" {\n\tregion = [module.b.x, module.a.y]\n}\n", []string{"module.a", "module.b"}},
		"module を参照しなければ空":  {cleanProviders, nil},
		"入れ子の block の参照も拾う": {memberProvider, []string{"module.organization_baseline"}},
		"同じ module は1回、別の module は別に出す": {
			"provider \"aws\" {\n  region = module.a.r\n  x      = module.a.y\n  y      = module.b.z\n}\n",
			[]string{"module.a", "module.b"},
		},
		"module 以外の参照は拾わない": {"provider \"aws\" {\n  region = var.region\n  x      = local.y\n}\n", nil},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tc.want, moduleRefs(parseBlock(t, tc.src).Body, nil))
		})
	}

	t.Run("local をたどり、その先の module を数える。循環してもたどり終える", func(t *testing.T) {
		t.Parallel()

		f, diags := hclsyntax.ParseConfig([]byte("locals {\n\ta = local.b\n\tb = [local.a, module.m.x]\n\tc = local.missing\n}\n"), "x.tf", hcl.InitialPos)
		require.False(t, diags.HasErrors(), diags.Error())

		body, ok := f.Body.(*hclsyntax.Body)
		require.True(t, ok)

		locals := map[string]hclsyntax.Expression{}
		for name, attr := range body.Blocks[0].Body.Attributes {
			locals[name] = attr.Expr
		}

		assert.Equal(t, []string{"module.m"}, moduleRefs(parseBlock(t, "provider \"aws\" {\n\tregion = local.a\n}\n").Body, locals))
		assert.Empty(t, moduleRefs(parseBlock(t, "provider \"aws\" {\n\tregion = local.c\n}\n").Body, locals), "定義の無い local は module に届かない")
	})
}

func Test_moduleTarget(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		source  string
		target  string
		outside bool
	}{
		"identity root から3段の相対は usecases の下を指す": {"../../../usecases/organization-baseline", "usecases/organization-baseline", false},
		"途中に ./ を挟んだ別の書き方も同じ先に解く":               {"../../../usecases/./organization-baseline", "usecases/organization-baseline", false},
		"./ で始まる書き方も解く":                         {"./../../../usecases/organization-baseline", "usecases/organization-baseline", false},
		"2段の相対は env の下を指す":                      {"../../usecases/organization-baseline", "env/usecases/organization-baseline", false},
		"木の外へ出る書き方は outside":                    {"../../../../checkout/usecases/organization-baseline", "", true},
		"木の根のちょうど1つ上も outside":                  {"../../../..", "", true},
		"相対でない source（registry の形）は空":           {"usecases/organization-baseline", "", false},
		"空は空": {"", "", false},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			target, outside := moduleTarget(tc.source)

			assert.Equal(t, tc.target, target)
			assert.Equal(t, tc.outside, outside)
		})
	}
}

func Test_providerName(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		src  string
		want string
	}{
		"alias が無ければ名前だけ":         {cleanProviders, "aws"},
		"alias の直書きを足す":           {memberProvider, "aws.security"},
		"aws でない provider の名前も出す": {"provider \"google\" {\n  alias = \"g\"\n}\n", "google.g"},
		"alias が数なら名前だけ":          {"provider \"aws\" {\n  alias = 1\n}\n", "aws"},
		"alias が直書きでなければ名前だけ":     {"provider \"aws\" {\n  alias = local.a\n}\n", "aws"},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tc.want, providerName(parseBlock(t, tc.src)))
		})
	}
}

// parseBody は、src を HCL として読んだ body。
func parseBody(t *testing.T, src string) *hclsyntax.Body {
	t.Helper()

	f, diags := hclsyntax.ParseConfig([]byte(src), "x.tf", hcl.InitialPos)
	require.False(t, diags.HasErrors(), diags.Error())

	body, ok := f.Body.(*hclsyntax.Body)
	require.True(t, ok)

	return body
}

// traversalOf は、式 src のただ1つの参照。
func traversalOf(t *testing.T, src string) hcl.Traversal {
	t.Helper()

	expr, diags := hclsyntax.ParseExpression([]byte(src), "x.tf", hcl.InitialPos)
	require.False(t, diags.HasErrors(), diags.Error())

	vars := expr.Variables()
	require.Len(t, vars, 1)

	return vars[0]
}

func Test_classifyTreeFiles(t *testing.T) {
	t.Parallel()

	files, others := classifyTreeFiles("d", []string{"main.tf", "x.tf.json", "override.tf", "a_override.tf", "README.md", "providers.tf"})

	assert.Equal(t, []string{"d/main.tf", "d/providers.tf"}, files)
	assert.Equal(t, []string{"d/x.tf.json", "d/override.tf", "d/a_override.tf"}, others)

	files, others = classifyTreeFiles("d", nil)
	assert.Empty(t, files)
	assert.Empty(t, others)
}

func Test_parseTreeFiles(t *testing.T) {
	t.Parallel()

	t.Run("ファイルを順に読み、すべての local の式を集める", func(t *testing.T) {
		t.Parallel()

		_, read := fakeTree(map[string]string{"a.tf": "locals {\n  x = 1\n}\n", "b.tf": "locals {\n  y = 2\n}\nmodule \"m\" {}\n"})

		parsed, locals, reason := parseTreeFiles([]string{"b.tf", "a.tf"}, read)

		require.Empty(t, reason)
		require.Len(t, parsed, 2)
		assert.Equal(t, "b.tf", parsed[0].name)
		assert.Equal(t, "a.tf", parsed[1].name)
		assert.Equal(t, map[string]string{"x": cty.NumberIntVal(1).GoString(), "y": cty.NumberIntVal(2).GoString()}, localValues(t, locals))
	})

	for name, tc := range map[string]struct {
		files  map[string]string
		reason string
	}{
		"ファイルを読めない":              {map[string]string{}, "b.tf を読めない: "},
		"HCL として読めない":            {map[string]string{"b.tf": "module {"}, "b.tf を HCL として読めない: "},
		"同じ local が1つのファイルに2つ在る": {map[string]string{"b.tf": "locals {\n  x = 1\n}\nlocals {\n  x = 2\n}\n"}, "b.tf: local x が2か所で定義されている"},
		"前のファイルと同じ local が在る":    {map[string]string{"b.tf": "locals {\n  z = 1\n}\n"}, "b.tf: local z が2か所で定義されている"},
	} {
		t.Run(name+"なら、部分の結果を返さずに理由を返し、後のファイルを読まない", func(t *testing.T) {
			t.Parallel()

			files := map[string]string{"a.tf": "locals {\n  z = 0\n}\n", "c.tf": "locals {\n  w = 3\n}\n"}
			for k, v := range tc.files {
				files[k] = v
			}

			_, read := fakeTree(files)

			var reads []string

			parsed, locals, reason := parseTreeFiles([]string{"a.tf", "b.tf", "c.tf"}, func(name string) ([]byte, error) {
				reads = append(reads, name)

				return read(name)
			})

			assert.Nil(t, parsed)
			assert.Nil(t, locals)
			assert.True(t, strings.HasPrefix(reason, tc.reason), reason)
			assert.Equal(t, []string{"a.tf", "b.tf"}, reads)
		})
	}
}

// localValues は、locals の各 local の式を、変数の無い文脈で評価した値の GoString。
func localValues(t *testing.T, locals map[string]hclsyntax.Expression) map[string]string {
	t.Helper()

	out := map[string]string{}

	for name, expr := range locals {
		v, diags := expr.Value(nil)
		require.False(t, diags.HasErrors(), diags.Error())

		out[name] = v.GoString()
	}

	return out
}

func Test_addLocals(t *testing.T) {
	t.Parallel()

	locals := map[string]hclsyntax.Expression{}

	assert.Empty(t, addLocals(locals, "a.tf", parseBody(t, "locals {\n  x = 1\n}\nmodule \"m\" {\n  y = 2\n}\n")))
	assert.Len(t, locals, 1, "locals の block の外の属性は足さない")
	assert.Contains(t, locals, "x")

	assert.Equal(t, "b.tf: local x が2か所で定義されている", addLocals(locals, "b.tf", parseBody(t, "locals {\n  x = 3\n}\n")))
}

func Test_treeProblems(t *testing.T) {
	t.Parallel()

	parsed := []treeFile{
		{name: "main.tf", body: parseBody(t, cleanMain)},
		{name: "providers.tf", body: parseBody(t, memberProvider+cleanProviders)},
		{name: "other.tf", body: parseBody(t, "module \"x\" {\n  source = \"../../../../outside\"\n}\n")},
	}

	orgModules, problems := treeProblems(parsed, nil)

	assert.Equal(t, []string{"main.tf の module organization_baseline"}, orgModules)
	assert.Equal(t, []string{
		"providers.tf: provider aws.security が module の出力（module.organization_baseline）を参照する",
		"other.tf: module x の source が木の外を経る（../../../../outside）",
	}, problems)

	orgModules, problems = treeProblems(nil, nil)
	assert.Empty(t, orgModules)
	assert.Empty(t, problems)
}

func Test_blockFinding(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		src     string
		org     string
		problem string
	}{
		"organization-baseline を指す module": {cleanMain, "f.tf の module organization_baseline", ""},
		"bootstrapping が空でない": {"module \"o\" {\n  source = \"../../../usecases/organization-baseline\"\n  bootstrapping = [\"dev\"]\n}\n",
			"f.tf の module o", "f.tf: bootstrapping に立ち上げの中のアカウントが 1 個在る"},
		"ほかを指す module":           {"module \"x\" {\n  source = \"../../../usecases/other\"\n}\n", "", ""},
		"木の外を経る module":          {"module \"x\" {\n  source = \"../../../../outside\"\n}\n", "", "f.tf: module x の source が木の外を経る（../../../../outside）"},
		"module を参照する provider":  {memberProvider, "", "f.tf: provider aws.security が module の出力（module.organization_baseline）を参照する"},
		"module を参照しない provider": {cleanProviders, "", ""},
		"ほかの種類の block":           {"locals {\n  x = module.a.b\n}\n", "", ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			org, problem := blockFinding("f.tf", parseBlock(t, tc.src), nil)

			assert.Equal(t, tc.org, org)
			assert.Equal(t, tc.problem, problem)
		})
	}
}

func Test_moduleRefWalker_walk(t *testing.T) {
	t.Parallel()

	w := &moduleRefWalker{seen: map[string]bool{}}
	w.walk(parseBlock(t, "provider \"aws\" {\n  region = module.b.x\n  assume_role {\n    role_arn = module.a.y\n  }\n}\n").Body)

	assert.ElementsMatch(t, []string{"module.b", "module.a"}, w.refs, "入れ子の block の式もたどる")
}

func Test_moduleRefWalker_add(t *testing.T) {
	t.Parallel()

	t.Run("module の参照を1回だけ足す", func(t *testing.T) {
		t.Parallel()

		w := &moduleRefWalker{seen: map[string]bool{}}
		w.add(traversalOf(t, "module.a.x"))
		w.add(traversalOf(t, "module.a.y"))
		w.add(traversalOf(t, "var.v"))

		assert.Equal(t, []string{"module.a"}, w.refs)
	})

	t.Run("local の参照は、その式を1回だけたどる", func(t *testing.T) {
		t.Parallel()

		locals := map[string]hclsyntax.Expression{}
		for name, attr := range parseBody(t, "locals {\n  l = module.m.x\n}\n").Blocks[0].Body.Attributes {
			locals[name] = attr.Expr
		}

		w := &moduleRefWalker{locals: locals, seen: map[string]bool{}}
		w.add(traversalOf(t, "local.l"))
		w.add(traversalOf(t, "local.missing"))

		assert.Equal(t, []string{"module.m"}, w.refs)
		assert.Equal(t, map[string]bool{"l": true}, w.seen)

		w.refs = nil
		w.add(traversalOf(t, "local.l"))
		assert.Empty(t, w.refs, "たどった local はたどり直さない")
	})
}
