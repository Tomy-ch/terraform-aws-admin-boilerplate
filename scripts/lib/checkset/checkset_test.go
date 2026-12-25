package checkset

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestTargets(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		for name, want := range map[string][]string{
			"tf-static-check":  {"tf-lint", "resource-order-check", "layer-check", "root-check", "moved-verify", "ops-migrate-check"},
			"tf-validate-test": {"tf-validate", "tf-test", "check-plan-expected"},
			"iac-scan":         {"checkov", "kics", "semgrep", "trivy-config"},
		} {
			t.Run(name+" の検査を宣言の順で返す", func(t *testing.T) {
				t.Parallel()
				got, err := Targets(name)
				require.NoError(t, err)
				assert.Equal(t, want, got)
			})
		}

		t.Run("どの組も、組の入口（自分とほかの組の名前）を検査に含まない", func(t *testing.T) {
			t.Parallel()
			assertNoSetEntry(t)
		})

		t.Run("返した一覧を書き換えても宣言は変わらない", func(t *testing.T) {
			t.Parallel()
			got, err := Targets("iac-scan")
			require.NoError(t, err)
			got[0] = "x"
			again, err := Targets("iac-scan")
			require.NoError(t, err)
			assert.Equal(t, "checkov", again[0])
		})

		t.Run("宣言のどの組も空でなく、検査の名前に重なりが無い", func(t *testing.T) {
			t.Parallel()
			for name, targets := range sets {
				assertNonEmptyUnique(t, name, targets)
			}
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		for _, name := range []string{"", "tf-static", "TF-STATIC-CHECK"} {
			t.Run(name+" は組が無いので落とす", func(t *testing.T) {
				t.Parallel()
				_, err := Targets(name)
				require.ErrorIs(t, err, ErrUnknown)
			})
		}
	})
}

func TestChildArgs(t *testing.T) {
	t.Parallel()
	assert.Equal(t, []string{"--no-print-directory", "-k", "CHECK_SET_DIR=/d", "check-set-passed/a", "check-set-passed/b"},
		ChildArgs("/d", []string{"a", "b"}), "組の検査を1回の子の make のゴールに並べる")
	assert.Equal(t, []string{"--no-print-directory", "-k", "CHECK_SET_DIR=/d"}, ChildArgs("/d", nil))
}

// assertNoSetEntry は、どの組も組の入口（自分とほかの組の名前）を検査に含まないことを確かめます。
func assertNoSetEntry(t *testing.T) {
	t.Helper()
	for name, targets := range sets {
		for entry := range sets {
			assert.NotContains(t, targets, entry, name)
		}
	}
}

// assertNonEmptyUnique は、組 name の検査の一覧が空でなく、空の名前も重なりも持たないことを確かめます。
func assertNonEmptyUnique(t *testing.T, name string, targets []string) {
	t.Helper()
	assert.NotEmpty(t, targets, name)
	seen := map[string]bool{}
	for _, x := range targets {
		assert.NotEmpty(t, x, name)
		assert.False(t, seen[x], "%s: %s が2回", name, x)
		seen[x] = true
	}
}
