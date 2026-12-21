package releasecheckdecl

import (
	"testing"
	"testing/fstest"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCallingRoots(t *testing.T) {
	t.Parallel()

	t.Run("usecase ごとに、呼ぶ root を辞書順で返す", func(t *testing.T) {
		t.Parallel()
		fsys := fstest.MapFS{
			"env/admin/identity/main.tf": {Data: []byte("module \"state_backend\" {\n  source = \"../../../usecases/state-backend\"\n}\n")},
			"env/dev/identity/main.tf":   {Data: []byte("module \"a\" {\n  source  = \"../../../usecases/state-backend\"\n}\n")},
			"env/dev/main.tf": {Data: []byte("module \"f\" {\n  source = \"../../usecases/finops\"\n}\n" +
				"module \"m\" {\n  source = \"../../modules/s3\"\n}\n")},
		}
		got, err := CallingRoots(fsys)
		require.NoError(t, err)
		assert.Equal(t, map[string][]string{
			"state-backend": {"env/admin/identity", "env/dev/identity"},
			"finops":        {"env/dev"},
		}, got)
	})

	t.Run("tests と .terraform の下と、usecase の下の module は数えない", func(t *testing.T) {
		t.Parallel()
		fsys := fstest.MapFS{
			"env/dev/main.tf":                   {Data: []byte("module \"f\" {\n  source = \"../../usecases/finops\"\n}\n")},
			"env/dev/tests/setup/main.tf":       {Data: []byte("module \"x\" {\n  source = \"../../../../usecases/ops-ledger\"\n}\n")},
			"env/dev/.terraform/modules/x/a.tf": {Data: []byte("module \"x\" {\n  source = \"../../usecases/dns-zone\"\n}\n")},
			"env/dev/internal.tf":               {Data: []byte("module \"i\" {\n  source = \"../../usecases/finops/internal/x\"\n}\n")},
		}
		got, err := CallingRoots(fsys)
		require.NoError(t, err)
		assert.Equal(t, map[string][]string{"finops": {"env/dev"}}, got)
	})

	t.Run("usecase の呼び出しが1つも無ければ ErrNoCalls を返す", func(t *testing.T) {
		t.Parallel()
		fsys := fstest.MapFS{"env/dev/main.tf": {Data: []byte("module \"m\" {\n  source = \"../../modules/s3\"\n}\n")}}
		_, err := CallingRoots(fsys)
		require.ErrorIs(t, err, ErrNoCalls)
	})

	t.Run("env が無ければ読み取りのエラーを返す", func(t *testing.T) {
		t.Parallel()
		_, err := CallingRoots(fstest.MapFS{"usecases/x/main.tf": {}})
		require.Error(t, err)
		require.NotErrorIs(t, err, ErrNoCalls)
	})
}
