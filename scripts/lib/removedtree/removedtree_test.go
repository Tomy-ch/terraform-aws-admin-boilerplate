package removedtree

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"terraform-aws-boilerplate/scripts/lib/checksdecl"
)

// withAllExcluded は、除外の名前をすべて線の検証の検査として持ち、その後ろに extra を足した宣言を返す。
func withAllExcluded(extra ...checksdecl.Check) checksdecl.Decl {
	yes := true
	var names []string
	for name := range Excluded {
		names = append(names, name)
	}
	slices.Sort(names)

	var checks []checksdecl.Check
	for _, n := range names {
		checks = append(checks, checksdecl.Check{Name: n, Scope: checksdecl.ScopeTree, Required: &yes})
	}
	return checksdecl.Decl{Checks: append(checks, extra...)}
}

func TestChecks(t *testing.T) {
	t.Parallel()

	yes := true

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("線の検証の検査から除外を引いたものを、宣言の順に返す", func(t *testing.T) {
			t.Parallel()
			b := checksdecl.Check{Name: "b", Workflow: "b.yaml", Scope: checksdecl.ScopeTree, Required: &yes}
			a := checksdecl.Check{Name: "a", Workflow: "a.yaml", Scope: checksdecl.ScopeTree, Required: &yes}
			change := checksdecl.Check{Name: "c", Scope: checksdecl.ScopeChange, Required: &yes}

			got, err := Checks(withAllExcluded(b, change, a))
			require.NoError(t, err)
			assert.Equal(t, []checksdecl.Check{b, a}, got)
		})

		t.Run("除外のほかに線の検証の検査が無ければ空を返す", func(t *testing.T) {
			t.Parallel()
			got, err := Checks(withAllExcluded())
			require.NoError(t, err)
			assert.Empty(t, got)
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("除外の名前が線の検証の検査に無ければ落とす", func(t *testing.T) {
			t.Parallel()
			d := withAllExcluded()
			d.Checks = slices.DeleteFunc(d.Checks, func(c checksdecl.Check) bool { return c.Name == "kics" })

			_, err := Checks(d)
			require.ErrorIs(t, err, ErrStaleExclusion)
			assert.Contains(t, err.Error(), "kics")
		})

		t.Run("除外の名前が required でない検査なら落とす", func(t *testing.T) {
			t.Parallel()
			no := false
			d := withAllExcluded()
			for i := range d.Checks {
				if d.Checks[i].Name == "semgrep" {
					d.Checks[i].Required = &no
				}
			}

			_, err := Checks(d)
			require.ErrorIs(t, err, ErrStaleExclusion)
		})
	})
}
