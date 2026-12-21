package releasecheckdecl

import (
	"testing"
	"testing/fstest"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func mod(name, source string) string {
	return "module \"" + name + "\" {\n  source = \"" + source + "\"\n}\n"
}

func TestCallingRoots(t *testing.T) {
	t.Parallel()

	t.Run("usecase ごとに、呼ぶ root を辞書順で返す", func(t *testing.T) {
		t.Parallel()
		fsys := fstest.MapFS{
			"env/admin/identity/main.tf": {Data: []byte(mod("state_backend", "../../../usecases/state-backend"))},
			"env/dev/identity/main.tf":   {Data: []byte(mod("a", "../../../usecases/state-backend"))},
			"env/dev/main.tf":            {Data: []byte(mod("f", "../../usecases/finops") + mod("m", "../../modules/s3"))},
		}
		got, err := CallingRoots(fsys)
		require.NoError(t, err)
		assert.Equal(t, map[string][]string{
			"state-backend": {"env/admin/identity", "env/dev/identity"},
			"finops":        {"env/dev"},
		}, got)
	})

	t.Run("1行に書いた module ブロックも数え、コメントの中の source は数えない", func(t *testing.T) {
		t.Parallel()
		fsys := fstest.MapFS{
			"env/log-archive/main.tf": {Data: []byte("module \"ops_ledger\" { source = \"../../usecases/ops-ledger\" }\n" +
				"/*\nmodule \"x\" {\n  source = \"../../usecases/dns-zone\"\n}\n*/\n")},
		}
		got, err := CallingRoots(fsys)
		require.NoError(t, err)
		assert.Equal(t, map[string][]string{"ops-ledger": {"env/log-archive"}}, got)
	})

	t.Run("tests と .terraform の下、usecase の下の module、相対パスでない source は数えない", func(t *testing.T) {
		t.Parallel()
		fsys := fstest.MapFS{
			"env/dev/main.tf":                   {Data: []byte(mod("f", "../../usecases/finops"))},
			"env/dev/tests/setup/main.tf":       {Data: []byte(mod("x", "../../../../usecases/ops-ledger"))},
			"env/dev/.terraform/modules/x/a.tf": {Data: []byte(mod("x", "../../usecases/dns-zone"))},
			"env/dev/internal.tf":               {Data: []byte(mod("i", "../../usecases/finops/internal/x"))},
			"env/dev/registry.tf":               {Data: []byte(mod("r", "usecases/audit-evidence"))},
		}
		got, err := CallingRoots(fsys)
		require.NoError(t, err)
		assert.Equal(t, map[string][]string{"finops": {"env/dev"}}, got)
	})

	t.Run("usecase の呼び出しが1つも無ければ ErrNoCalls を返す", func(t *testing.T) {
		t.Parallel()
		fsys := fstest.MapFS{"env/dev/main.tf": {Data: []byte(mod("m", "../../modules/s3"))}}
		_, err := CallingRoots(fsys)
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
			fsys := fstest.MapFS{
				"env/dev/main.tf":   {Data: []byte(mod("f", "../../usecases/finops"))},
				"env/dev/broken.tf": {Data: []byte(body)},
			}
			_, err := CallingRoots(fsys)
			require.ErrorIs(t, err, ErrModuleSource)
		})
	}

	t.Run("env が無ければ読み取りのエラーを返す", func(t *testing.T) {
		t.Parallel()
		_, err := CallingRoots(fstest.MapFS{"usecases/x/main.tf": {}})
		require.Error(t, err)
		require.NotErrorIs(t, err, ErrNoCalls)
	})
}

func Test_moduleSources(t *testing.T) {
	t.Parallel()

	t.Run("最上位の module の source だけを返す", func(t *testing.T) {
		t.Parallel()
		fsys := fstest.MapFS{"a.tf": {Data: []byte(mod("x", "../a") + "resource \"r\" \"n\" {\n  source = \"b\"\n}\n")}}
		got, err := moduleSources(fsys, "a.tf")
		require.NoError(t, err)
		assert.Equal(t, []string{"../a"}, got)
	})

	t.Run("ファイルが無ければ読み取りのエラーを返す", func(t *testing.T) {
		t.Parallel()
		_, err := moduleSources(fstest.MapFS{}, "a.tf")
		require.Error(t, err)
		require.NotErrorIs(t, err, ErrModuleSource)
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
		{"modules", "env/dev", "../../modules/s3", "", false},
		{"相対パスでない", "env/dev", "usecases/finops", "", false},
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
