package cientry

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseOpsStage(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("locals の bool のリテラルを読む", func(t *testing.T) {
			t.Parallel()
			for src, want := range map[string]bool{
				"locals {\n  ops_ledger_key_lookup = false\n}\n":                      false,
				"locals {\n  x = 1\n}\nlocals {\n  ops_ledger_key_lookup = true\n}\n": true,
			} {
				value, found, err := ParseOpsStage([]byte(src), "main.tf")
				require.NoError(t, err)
				assert.True(t, found)
				assert.Equal(t, want, value)
			}
		})

		t.Run("locals に無ければ found を偽にする", func(t *testing.T) {
			t.Parallel()
			value, found, err := ParseOpsStage([]byte("locals {\n  project = \"x\"\n}\nmodule \"m\" {\n  ops_ledger_key_lookup = true\n}\n"), "main.tf")
			require.NoError(t, err)
			assert.False(t, found)
			assert.False(t, value)
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		for name, src := range map[string]string{
			"2つの locals に在る": "locals {\n  ops_ledger_key_lookup = true\n}\nlocals {\n  ops_ledger_key_lookup = true\n}\n",
			"文字列のリテラル":       "locals {\n  ops_ledger_key_lookup = \"true\"\n}\n",
			"式":              "locals {\n  ops_ledger_key_lookup = var.x\n}\n",
			"null":           "locals {\n  ops_ledger_key_lookup = null\n}\n",
			"HCL として読めない":    "locals {\n",
		} {
			t.Run(name+"なら弾く", func(t *testing.T) {
				t.Parallel()
				_, _, err := ParseOpsStage([]byte(src), "main.tf")
				require.ErrorIs(t, err, ErrStageParse)
			})
		}
	})
}

func TestOpsStageRepo(t *testing.T) {
	t.Parallel()

	write := func(t *testing.T, roots map[string]string) string {
		t.Helper()
		dir := t.TempDir()
		for env, src := range roots {
			p := filepath.Join(dir, "env", env, "identity")
			require.NoError(t, os.MkdirAll(p, 0o750))
			require.NoError(t, os.WriteFile(filepath.Join(p, "main.tf"), []byte(src), 0o600))
		}
		return dir
	}
	const off = "locals {\n  ops_ledger_key_lookup = false\n}\n"

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("記録を置く env のほかの env の段を読む", func(t *testing.T) {
			t.Parallel()
			got, err := OpsStageRepo(write(t, map[string]string{"dev": off, "prd": "locals {\n  ops_ledger_key_lookup = true\n}\n", LedgerEnv: "locals {}\n"}))
			require.NoError(t, err)
			assert.Equal(t, map[string]bool{"dev": false, "prd": true}, got)
		})

		t.Run("写しと正本のずれ: 実物の identity root が、記録を置く env のほかで段を持つ", func(t *testing.T) {
			t.Parallel()
			got, err := OpsStageRepo(repoRoot)
			require.NoError(t, err)
			assert.Len(t, got, 6)
			assert.NotContains(t, got, LedgerEnv)
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("記録を置く env の root が段を持てば弾く", func(t *testing.T) {
			t.Parallel()
			_, err := OpsStageRepo(write(t, map[string]string{"dev": off, LedgerEnv: off}))
			require.ErrorIs(t, err, ErrStageParse)
		})

		t.Run("ほかの env の root が段を持たなければ弾く", func(t *testing.T) {
			t.Parallel()
			_, err := OpsStageRepo(write(t, map[string]string{"dev": off, "prd": "locals {}\n"}))
			require.ErrorIs(t, err, ErrStageParse)
			assert.Contains(t, err.Error(), "env/prd/identity/main.tf")
		})

		t.Run("記録を置く env のほかに root が無ければ弾く", func(t *testing.T) {
			t.Parallel()
			_, err := OpsStageRepo(write(t, map[string]string{LedgerEnv: "locals {}\n"}))
			require.ErrorIs(t, err, ErrStageParse)
		})

		t.Run("段を読めなければ弾く", func(t *testing.T) {
			t.Parallel()
			_, err := OpsStageRepo(write(t, map[string]string{"dev": "locals {\n  ops_ledger_key_lookup = 1\n}\n"}))
			require.ErrorIs(t, err, ErrStageParse)
		})

		t.Run("repo を開けなければ弾く", func(t *testing.T) {
			t.Parallel()
			_, err := OpsStageRepo(filepath.Join(t.TempDir(), "none"))
			require.Error(t, err)
		})
	})
}

func TestCheckOpsStage(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("写しと正本のずれ: ops-migrate の種別の拒否を確かめ始める時点が、実物の identity root の段と合う", func(t *testing.T) {
			t.Parallel()
			stages, err := OpsStageRepo(repoRoot)
			require.NoError(t, err)
			assert.NoError(t, CheckOpsStage(stages))
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("段を読んだ root が無ければ弾く", func(t *testing.T) {
			t.Parallel()
			require.ErrorIs(t, CheckOpsStage(nil), ErrStage)
		})
	})
}

func Test_registry_checkOpsStage(t *testing.T) {
	t.Parallel()

	kind := func(name string, from DenyStage) Kind {
		return Kind{Name: name, Lock: LockSkip, Events: []string{EventWorkflowDispatch}, EnvRole: name, AssumeDeniedFrom: from}
	}
	after := registry{kind(OpsPlan, DeniedAfterStage2), kind(OpsApply, DeniedAfterStage2), kind(OpsVerify, DeniedAfterStage2)}
	always := registry{kind(OpsPlan, DeniedAlways), kind(OpsApply, DeniedAlways), kind(OpsVerify, DeniedAlways)}

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("段2 から確かめる種別は、すべての env が段1 なら通す", func(t *testing.T) {
			t.Parallel()
			assert.NoError(t, after.checkOpsStage(map[string]bool{"dev": false, "prd": false}))
		})

		t.Run("常に確かめる種別は、すべての env が段2 なら通す", func(t *testing.T) {
			t.Parallel()
			assert.NoError(t, always.checkOpsStage(map[string]bool{"dev": true, "prd": true}))
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		for name, c := range map[string]struct {
			r      registry
			stages map[string]bool
			reason string
		}{
			"段2 から確かめる種別で、段2 の env が在る": {after, map[string]bool{"dev": false, "prd": true}, "prd"},
			"段2 から確かめる種別で、すべての env が段2": {after, map[string]bool{"dev": true}, "dev"},
			"常に確かめる種別で、段1 の env が在る":    {always, map[string]bool{"dev": true, "prd": false}, "prd"},
			"一部の種別だけが段2 から確かめる":         {registry{kind(OpsPlan, DeniedAlways), kind(OpsApply, DeniedAfterStage2)}, map[string]bool{"dev": true}, OpsApply},
			"ops-migrate の種別が無い":        {registry{{Name: "a", IdentityRole: "a", WorkloadRole: "a"}}, map[string]bool{"dev": false}, "ops-migrate の種別がありません"},
		} {
			t.Run(name+"なら弾く", func(t *testing.T) {
				t.Parallel()
				err := c.r.checkOpsStage(c.stages)
				require.ErrorIs(t, err, ErrStage)
				assert.Contains(t, err.Error(), c.reason)
			})
		}
	})
}
