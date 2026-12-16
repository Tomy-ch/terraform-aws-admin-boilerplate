package cientry

import (
	"io/fs"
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
	const wiring = "module \"deployment_identity\" {\n  ops_ledger_key_lookup = local.ops_ledger_key_lookup\n}\n"
	const off = "locals {\n  ops_ledger_key_lookup = false\n}\n" + wiring
	const ledger = "locals {}\nmodule \"deployment_identity\" {}\n"

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("記録を置く env のほかの env の段を読む", func(t *testing.T) {
			t.Parallel()
			got, err := OpsStageRepo(write(t, map[string]string{"dev": off, "prd": "locals {\n  ops_ledger_key_lookup = true\n}\n" + wiring, LedgerEnv: ledger}))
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
			_, err := OpsStageRepo(write(t, map[string]string{"dev": off, LedgerEnv: "locals {\n  ops_ledger_key_lookup = false\n}\nmodule \"deployment_identity\" {}\n"}))
			require.ErrorIs(t, err, ErrStageParse)
			assert.Contains(t, err.Error(), "記録を置く env の identity root は ops_ledger_key_lookup を持ちません")
		})

		t.Run("ほかの env の root が段を持たなければ弾く", func(t *testing.T) {
			t.Parallel()
			_, err := OpsStageRepo(write(t, map[string]string{"dev": off, "prd": "locals {}\n" + wiring}))
			require.ErrorIs(t, err, ErrStageParse)
			assert.Contains(t, err.Error(), "env/prd/identity/main.tf")
		})

		t.Run("記録を置く env のほかに root が無ければ弾く", func(t *testing.T) {
			t.Parallel()
			_, err := OpsStageRepo(write(t, map[string]string{LedgerEnv: ledger}))
			require.ErrorIs(t, err, ErrStageParse)
			assert.Contains(t, err.Error(), "のほかの env の identity root がありません")
		})

		t.Run("identity root が1つも無ければ弾く", func(t *testing.T) {
			t.Parallel()
			_, err := OpsStageRepo(t.TempDir())
			require.ErrorIs(t, err, ErrStageParse)
			assert.Contains(t, err.Error(), "のほかの env の identity root がありません")
		})

		t.Run("読める root と読めない main.tf が混ざれば、読めた分を返さず弾く", func(t *testing.T) {
			t.Parallel()
			dir := write(t, map[string]string{"dev": off, LedgerEnv: ledger})
			require.NoError(t, os.MkdirAll(filepath.Join(dir, "env", "prd", "identity", "main.tf"), 0o750))
			got, err := OpsStageRepo(dir)
			require.Error(t, err)
			assert.NotErrorIs(t, err, ErrStageParse)
			assert.Contains(t, err.Error(), "read env/prd/identity/main.tf")
			assert.Nil(t, got)
		})

		t.Run("段2 の local が module に届かなければ弾く", func(t *testing.T) {
			t.Parallel()
			_, err := OpsStageRepo(write(t, map[string]string{"dev": "locals {\n  ops_ledger_key_lookup = true\n}\nmodule \"deployment_identity\" {}\n"}))
			require.ErrorIs(t, err, ErrStageParse)
			assert.Contains(t, err.Error(), "env/dev/identity/main.tf")
		})

		t.Run("記録を置く env の module が段を受け取れば弾く", func(t *testing.T) {
			t.Parallel()
			_, err := OpsStageRepo(write(t, map[string]string{"dev": off, LedgerEnv: "module \"deployment_identity\" {\n  ops_ledger_key_lookup = false\n}\n"}))
			require.ErrorIs(t, err, ErrStageParse)
		})

		t.Run("管理アカウントの root が段を SCP の入力に渡さなければ弾く", func(t *testing.T) {
			t.Parallel()
			_, err := OpsStageRepo(write(t, map[string]string{"admin": off + "module \"organization_baseline\" {}\n", LedgerEnv: ledger}))
			require.ErrorIs(t, err, ErrStageParse)
			assert.Contains(t, err.Error(), "protect_ops_ledger")
		})

		t.Run("段を読めなければ弾く", func(t *testing.T) {
			t.Parallel()
			_, err := OpsStageRepo(write(t, map[string]string{"dev": "locals {\n  ops_ledger_key_lookup = 1\n}\n" + wiring}))
			require.ErrorIs(t, err, ErrStageParse)
			assert.Contains(t, err.Error(), "true か false のリテラルではありません")
		})

		t.Run("repo を開けなければ弾く", func(t *testing.T) {
			t.Parallel()
			_, err := OpsStageRepo(filepath.Join(t.TempDir(), "none"))
			require.ErrorIs(t, err, fs.ErrNotExist)
		})
	})
}

func Test_checkOpsStageWiring(t *testing.T) {
	t.Parallel()

	const local = "local.ops_ledger_key_lookup"
	mod := func(arg string) string {
		if arg == "" {
			return "module \"deployment_identity\" {\n  project = \"x\"\n}\n"
		}
		return "module \"deployment_identity\" {\n  ops_ledger_key_lookup = " + arg + "\n}\n"
	}

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("段を持つ root の module が同名の local を渡す", func(t *testing.T) {
			t.Parallel()
			require.NoError(t, checkOpsStageWiring([]byte("module \"other\" {}\n"+mod(local)), "main.tf", true))
		})

		t.Run("記録を置く env の module が段を受け取らない", func(t *testing.T) {
			t.Parallel()
			require.NoError(t, checkOpsStageWiring([]byte(mod("")), "main.tf", false))
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		for name, c := range map[string]struct {
			src   string
			wired bool
		}{
			"段を持つ root の module に引数が無い": {mod(""), true},
			"リテラルを渡す":                   {mod("true"), true},
			"別の local を渡す":              {mod("local.x"), true},
			"local の属性を辿る":              {mod(local + ".y"), true},
			"var を渡す":                   {mod("var.ops_ledger_key_lookup"), true},
			"条件式で包む":                    {mod(local + " ? true : false"), true},
			"module が無い":                {"locals {}\n", true},
			"module が2つ":                {mod(local) + mod(local), true},
			"記録を置く env の module が引数を持つ": {mod("false"), false},
			"HCL として読めない":               {"module \"deployment_identity\" {\n", true},
		} {
			t.Run(name+"なら弾く", func(t *testing.T) {
				t.Parallel()
				require.ErrorIs(t, checkOpsStageWiring([]byte(c.src), "main.tf", c.wired), ErrStageParse)
			})
		}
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

func Test_checkSCPStageWiring(t *testing.T) {
	t.Parallel()

	mod := func(arg string) string {
		if arg == "" {
			return "module \"organization_baseline\" {\n  project = \"x\"\n}\n"
		}
		return "module \"organization_baseline\" {\n  protect_ops_ledger = " + arg + "\n}\n"
	}

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("module が段の local を渡す", func(t *testing.T) {
			t.Parallel()
			require.NoError(t, checkSCPStageWiring([]byte("module \"other\" {}\n"+mod("local.ops_ledger_key_lookup")), "main.tf"))
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		for name, src := range map[string]string{
			"引数が無い":        mod(""),
			"リテラルを渡す":      mod("true"),
			"別の local を渡す": mod("local.x"),
			"var を渡す":      mod("var.ops_ledger_key_lookup"),
			"module が無い":   "locals {}\n",
			"module が2つ":   mod("local.ops_ledger_key_lookup") + mod("local.ops_ledger_key_lookup"),
			"HCL として読めない":  "module \"organization_baseline\" {\n",
		} {
			t.Run(name+"なら弾く", func(t *testing.T) {
				t.Parallel()
				require.ErrorIs(t, checkSCPStageWiring([]byte(src), "main.tf"), ErrStageParse)
			})
		}
	})
}
