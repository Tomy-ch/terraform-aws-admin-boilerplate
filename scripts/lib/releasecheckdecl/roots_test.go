package releasecheckdecl

import (
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func mod(name, source string) string {
	return "module \"" + name + "\" {\n  source = \"" + source + "\"\n}\n"
}

// envTree は、files を t.TempDir() の下に書き、その木を fs.FS で返す。
func envTree(t *testing.T, files map[string]string) fs.FS {
	t.Helper()
	root := t.TempDir()
	for name, body := range files {
		p := filepath.Join(root, filepath.FromSlash(name))
		require.NoError(t, os.MkdirAll(filepath.Dir(p), 0o750))
		require.NoError(t, os.WriteFile(p, []byte(body), 0o600))
	}

	return os.DirFS(root)
}

// unreadable は、名指したファイルの読み取りだけを fs.ErrPermission にする fs.FS。
type unreadable struct {
	fs.FS
	name string
}

func (u unreadable) Open(name string) (fs.File, error) {
	if name == u.name {
		return nil, &fs.PathError{Op: "open", Path: name, Err: fs.ErrPermission}
	}

	return u.FS.Open(name)
}

func TestCallingRoots(t *testing.T) {
	t.Parallel()

	t.Run("usecase ごとに、呼ぶ root を辞書順で、同じ root の重なりを除いて返す", func(t *testing.T) {
		t.Parallel()
		fsys := envTree(t, map[string]string{
			"env/admin/identity/main.tf": mod("state_backend", "../../../usecases/state-backend"),
			"env/dev/identity/main.tf":   mod("a", "../../../usecases/state-backend") + mod("b", "../../../usecases/state-backend"),
			"env/dev/main.tf":            mod("f", "../../usecases/finops") + mod("m", "../../modules/s3"),
		})
		got, err := CallingRoots(fsys)
		require.NoError(t, err)
		assert.Equal(t, map[string][]string{
			"state-backend": {"env/admin/identity", "env/dev/identity"},
			"finops":        {"env/dev"},
		}, got)
	})

	t.Run("1行に書いた module ブロックも数え、コメントの中の source は数えない", func(t *testing.T) {
		t.Parallel()
		fsys := envTree(t, map[string]string{
			"env/log-archive/main.tf": "module \"ops_ledger\" { source = \"../../usecases/ops-ledger\" }\n" +
				"/*\nmodule \"x\" {\n  source = \"../../usecases/dns-zone\"\n}\n*/\n",
		})
		got, err := CallingRoots(fsys)
		require.NoError(t, err)
		assert.Equal(t, map[string][]string{"ops-ledger": {"env/log-archive"}}, got)
	})

	t.Run("tests と .terraform の下、.tf でないファイル、usecase の下の module は数えない", func(t *testing.T) {
		t.Parallel()
		fsys := envTree(t, map[string]string{
			"env/dev/main.tf":                   mod("f", "../../usecases/finops"),
			"env/dev/tests/setup/main.tf":       mod("x", "../../../../usecases/ops-ledger"),
			"env/dev/.terraform/modules/x/a.tf": mod("x", "../../../../../usecases/dns-zone"),
			"env/dev/notes.txt":                 mod("t", "../../usecases/audit-evidence"),
			"env/dev/internal.tf":               mod("i", "../../usecases/finops/internal/x"),
		})
		got, err := CallingRoots(fsys)
		require.NoError(t, err)
		assert.Equal(t, map[string][]string{"finops": {"env/dev"}}, got)
	})

	t.Run("usecase の呼び出しが1つも無ければ ErrNoCalls を返す", func(t *testing.T) {
		t.Parallel()
		_, err := CallingRoots(envTree(t, map[string]string{"env/dev/main.tf": mod("m", "../../modules/s3")}))
		require.ErrorIs(t, err, ErrNoCalls)
	})

	broken := map[string]string{
		"HCL として読めない":          "module \"x\" {\n",
		"module に source が無い":  "module \"x\" {\n  version = \"1\"\n}\n",
		"source が literal でない": "module \"x\" {\n  source = local.path\n}\n",
		"source が文字列になる式":      "module \"x\" {\n  source = true ? \"../../usecases/finops\" : \"../../usecases/dns-zone\"\n}\n",
		"source が補間を持つ":        "module \"x\" {\n  source = \"../../usecases/${var.name}\"\n}\n",
	}
	for name, body := range broken {
		t.Run(name+"なら ErrModuleSource を返す", func(t *testing.T) {
			t.Parallel()
			fsys := envTree(t, map[string]string{"env/dev/main.tf": mod("f", "../../usecases/finops"), "env/dev/broken.tf": body})
			_, err := CallingRoots(fsys)
			require.ErrorIs(t, err, ErrModuleSource)
		})
	}

	t.Run("正しい呼び出しと並ぶ .tf を読めなければ、読み取りのエラーを返す", func(t *testing.T) {
		t.Parallel()
		fsys := envTree(t, map[string]string{"env/dev/main.tf": mod("f", "../../usecases/finops"), "env/dev/other.tf": mod("o", "../../usecases/ops-ledger")})
		_, err := CallingRoots(unreadable{FS: fsys, name: "env/dev/other.tf"})
		require.ErrorIs(t, err, fs.ErrPermission)
	})

	t.Run("env が無ければ ErrNotExist を返す", func(t *testing.T) {
		t.Parallel()
		_, err := CallingRoots(envTree(t, map[string]string{"usecases/x/main.tf": ""}))
		require.ErrorIs(t, err, fs.ErrNotExist)
	})
}

func Test_moduleSources(t *testing.T) {
	t.Parallel()

	t.Run("最上位の module の source だけを返す", func(t *testing.T) {
		t.Parallel()
		fsys := envTree(t, map[string]string{"a.tf": mod("x", "../a") + "resource \"r\" \"n\" {\n  source = \"b\"\n}\n"})
		got, err := moduleSources(fsys, "a.tf")
		require.NoError(t, err)
		assert.Equal(t, []string{"../a"}, got)
	})

	t.Run("ファイルが無ければ ErrNotExist を返す", func(t *testing.T) {
		t.Parallel()
		_, err := moduleSources(envTree(t, nil), "a.tf")
		require.ErrorIs(t, err, fs.ErrNotExist)
	})
}

func Test_usecaseOf(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name, dir, source, want string
		ok                      bool
	}{
		{"相対パスで usecase に当たる", "env/dev", "../../usecases/finops", "finops", true},
		{"./ で始まる相対パス", "env", "./../usecases/finops", "finops", true},
		{"usecase の下", "env/dev", "../../usecases/finops/internal", "", false},
		{"modules の下", "env/dev", "../../modules/s3", "", false},
		{"相対パスでないと、解けば当たる位置でも数えない", ".", "usecases/finops", "", false},
		{"usecases そのもの", "env/dev", "../../usecases", "", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			got, ok := usecaseOf(c.dir, c.source)
			assert.Equal(t, c.ok, ok)
			assert.Equal(t, c.want, got)
		})
	}
}

func Test_stringLiteral(t *testing.T) {
	t.Parallel()

	parse := func(t *testing.T, src string) hclsyntax.Expression {
		t.Helper()
		expr, diags := hclsyntax.ParseExpression([]byte(src), "x.tf", hcl.InitialPos)
		require.False(t, diags.HasErrors())

		return expr
	}

	t.Run("引用の文字列そのものなら値を返す", func(t *testing.T) {
		t.Parallel()
		got, ok := stringLiteral(parse(t, `"../a"`))
		require.True(t, ok)
		assert.Equal(t, "../a", got)
	})

	for name, src := range map[string]string{
		"条件式": `true ? "../a" : "../b"`,
		"補間":  `"../${x}"`,
		"参照":  `local.p`,
		"数":   `1`,
		"関数":  `lower("../A")`,
	} {
		t.Run(name+"なら literal と読まない", func(t *testing.T) {
			t.Parallel()
			_, ok := stringLiteral(parse(t, src))
			assert.False(t, ok)
		})
	}
}

func Test_callScanner_visit(t *testing.T) {
	t.Parallel()

	entry := func(t *testing.T, fsys fs.FS, p string) fs.DirEntry {
		t.Helper()
		info, err := fs.Stat(fsys, p)
		require.NoError(t, err)
		return fs.FileInfoToDirEntry(info)
	}

	t.Run("`.tf` の usecase を呼ぶ source を、その root として控える", func(t *testing.T) {
		t.Parallel()
		fsys := envTree(t, map[string]string{"env/dev/main.tf": mod("f", "../../usecases/finops")})
		s := callScanner{fsys: fsys, found: map[string]map[string]bool{}}
		require.NoError(t, s.visit("env/dev/main.tf", entry(t, fsys, "env/dev/main.tf"), nil))
		assert.Equal(t, map[string]map[string]bool{"finops": {"env/dev": true}}, s.found)
	})

	t.Run("tests と .terraform のディレクトリは飛ばす", func(t *testing.T) {
		t.Parallel()
		fsys := envTree(t, map[string]string{"env/dev/tests/a.tf": "", "env/dev/.terraform/a.tf": "", "env/dev/x/a.tf": ""})
		s := callScanner{fsys: fsys, found: map[string]map[string]bool{}}
		require.ErrorIs(t, s.visit("env/dev/tests", entry(t, fsys, "env/dev/tests"), nil), fs.SkipDir)
		require.ErrorIs(t, s.visit("env/dev/.terraform", entry(t, fsys, "env/dev/.terraform"), nil), fs.SkipDir)
		require.NoError(t, s.visit("env/dev/x", entry(t, fsys, "env/dev/x"), nil))
	})

	t.Run("`.tf` でないファイルは読まない", func(t *testing.T) {
		t.Parallel()
		fsys := envTree(t, map[string]string{"env/dev/README.md": mod("f", "../../usecases/finops")})
		s := callScanner{fsys: fsys, found: map[string]map[string]bool{}}
		require.NoError(t, s.visit("env/dev/README.md", entry(t, fsys, "env/dev/README.md"), nil))
		assert.Empty(t, s.found)
	})

	t.Run("走査の誤りをそのまま返す", func(t *testing.T) {
		t.Parallel()
		s := callScanner{found: map[string]map[string]bool{}}
		require.ErrorIs(t, s.visit("env", nil, fs.ErrPermission), fs.ErrPermission)
	})

	t.Run("source を読めなければ ErrModuleSource", func(t *testing.T) {
		t.Parallel()
		fsys := envTree(t, map[string]string{"env/dev/main.tf": "module \"x\" {\n  source = var.s\n}\n"})
		s := callScanner{fsys: fsys, found: map[string]map[string]bool{}}
		require.ErrorIs(t, s.visit("env/dev/main.tf", entry(t, fsys, "env/dev/main.tf"), nil), ErrModuleSource)
	})
}

func Test_callScanner_add(t *testing.T) {
	t.Parallel()

	t.Run("usecase に当たる source だけを、重なりを除いて控える", func(t *testing.T) {
		t.Parallel()
		s := callScanner{found: map[string]map[string]bool{}}
		s.add("env/dev", []string{"../../usecases/finops", "../../modules/s3", "../../usecases/finops", "registry/x"})
		s.add("env/stg", []string{"../../usecases/finops"})
		assert.Equal(t, map[string]map[string]bool{"finops": {"env/dev": true, "env/stg": true}}, s.found)
	})
}
