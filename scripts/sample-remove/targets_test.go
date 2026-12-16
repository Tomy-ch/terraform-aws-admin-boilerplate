package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func Test_scope(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("印のある Terraform を単位へ、Rego をテストの package へまとめ、辞書順で重複を除く", func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			writeTree(t, root, map[string]string{
				"conftest/plan/b.rego":      "# c\npackage plan.b\n",
				"conftest/plan/a_test.rego": "package plan.a_test\n",
				"conftest/plan/a.rego":      "package plan.a\n",
			})
			p := plan{markedFiles: []string{
				"usecases/x/internal/m/main.tf",
				"usecases/x/internal/m/tests/m.tftest.hcl",
				"modules/kms/main.tf",
				"env/admin/identity/main.tf",
				"conftest/plan/b.rego",
				"conftest/plan/a_test.rego",
				"conftest/plan/a.rego",
				"README.md",
				".github/egress.toml",
				"scripts/x/main.go",
			}}
			got, err := scope(root, p)
			require.NoError(t, err)
			assert.Equal(t, []string{"env/admin", "modules/kms", "usecases/x"}, got.tfDirs)
			assert.Equal(t, []string{"plan.a_test", "plan.b_test"}, got.regoPackages)
		})

		t.Run("Terraform と Rego の印が無ければ、どちらも空", func(t *testing.T) {
			t.Parallel()
			got, err := scope(t.TempDir(), plan{markedFiles: []string{"README.md", ".tflint.yaml"}})
			require.NoError(t, err)
			assert.Empty(t, got.tfDirs)
			assert.Empty(t, got.regoPackages)
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		for _, f := range []string{"main.tf", "fixtures/x/main.tf", "conftest/hcl/layer/layer.rego", "x.rego"} {
			t.Run(f+" は検査を選べない置き場なので落とす", func(t *testing.T) {
				t.Parallel()
				_, err := scope(t.TempDir(), plan{markedFiles: []string{f}})
				require.ErrorIs(t, err, errUnsupportedTarget)
			})
		}

		t.Run("Rego のファイルを読めなければ落とす", func(t *testing.T) {
			t.Parallel()
			_, err := scope(t.TempDir(), plan{markedFiles: []string{"conftest/plan/missing.rego"}})
			require.ErrorIs(t, err, errRead)
		})
	})
}

func Test_tfUnit(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()
		for f, want := range map[string]string{
			"usecases/a/main.tf":                  "usecases/a",
			"usecases/a/internal/b/c/d.tf":        "usecases/a",
			"modules/s3/tests/s3.tftest.hcl":      "modules/s3",
			"env/dev/identity/tests/x.tftest.hcl": "env/dev",
		} {
			t.Run(f+" は "+want, func(t *testing.T) {
				t.Parallel()
				got, err := tfUnit(f)
				require.NoError(t, err)
				assert.Equal(t, want, got)
			})
		}
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()
		for _, f := range []string{"main.tf", "usecases/main.tf", "docs/x/main.tf"} {
			t.Run(f+" は単位を持たないので落とす", func(t *testing.T) {
				t.Parallel()
				_, err := tfUnit(f)
				require.ErrorIs(t, err, errUnsupportedTarget)
			})
		}
	})
}

func Test_packageOf(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("コメントの後の最初の package の行を読む", func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			writeTree(t, root, map[string]string{"p.rego": "# sample:line\n  package plan.p\npackage plan.q\n"})
			got, err := packageOf(root, "p.rego")
			require.NoError(t, err)
			assert.Equal(t, "plan.p", got)
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("package の行が無ければ落とす", func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			writeTree(t, root, map[string]string{"p.rego": "# package plan.p\n"})
			_, err := packageOf(root, "p.rego")
			require.ErrorIs(t, err, errNoPackage)
		})

		t.Run("読めなければ落とす", func(t *testing.T) {
			t.Parallel()
			_, err := packageOf(t.TempDir(), "missing.rego")
			require.ErrorIs(t, err, errRead)
		})
	})
}

func Test_writeTargets(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("step の出力の形で追記し、件数を出す", func(t *testing.T) {
			t.Parallel()
			out := filepath.Join(t.TempDir(), "out")
			require.NoError(t, os.WriteFile(out, []byte("prev=1\n"), 0o600))
			var w bytes.Buffer
			require.NoError(t, writeTargets(&w, out, targets{tfDirs: []string{"usecases/a", "usecases/b"}, regoPackages: []string{"plan.a_test", "plan.b_test"}}))
			b, err := os.ReadFile(out)
			require.NoError(t, err)
			assert.Equal(t, "prev=1\ntf_dirs=usecases/a usecases/b\nrego_packages=plan.a_test,plan.b_test\n", string(b))
			assert.Equal(t, "✅ sample-remove targets: Terraform の単位 2 件 [usecases/a usecases/b]、Rego の package 2 件 [plan.a_test plan.b_test]\n", w.String())
		})

		t.Run("0件でも空の値を書く", func(t *testing.T) {
			t.Parallel()
			out := filepath.Join(t.TempDir(), "out")
			require.NoError(t, writeTargets(&bytes.Buffer{}, out, targets{}))
			b, err := os.ReadFile(out)
			require.NoError(t, err)
			assert.Equal(t, "tf_dirs=\nrego_packages=\n", string(b))
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("出す先を開けなければ落とす", func(t *testing.T) {
			t.Parallel()
			err := writeTargets(&bytes.Buffer{}, filepath.Join(t.TempDir(), "missing", "out"), targets{})
			require.ErrorIs(t, err, errWrite)
		})
	})
}
