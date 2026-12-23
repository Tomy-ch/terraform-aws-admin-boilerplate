package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"terraform-aws-boilerplate/scripts/lib/checksdecl"
)

// wantTreeExtras は、元の検査の paths の外で treeCheck の paths が持たなければならない path です。本体の treeExtras から
// 写さずに書く —— 本体から1つ消えれば、ここに残った path の欠けで落ちる。
var wantTreeExtras = []string{
	"scripts/sample-remove/**", "scripts/lib/**", ".makefiles/**", "Makefile", ".github/egress.toml",
	".github/workflows/sample-remove-tree.yaml",
}

// tgPaths は、fixture の terraform-gates の paths です。wantTreeExtras と重ならない。
var tgPaths = []string{".github/workflows/terraform-gates.yaml", "usecases/**", "conftest/plan/**", "docs/setup/scripts/check-plan*"}

// treeFixture は、terraform-gates と Security の道具の検査と、terraform-gates の paths と wantTreeExtras をすべて持つ
// treeCheck の宣言を返します。Security の道具の paths は treeCheck が持たなくてよい。
func treeFixture() checksdecl.Decl {
	yes := true
	return checksdecl.Decl{Checks: []checksdecl.Check{
		{Name: "terraform-gates", Workflow: "terraform-gates.yaml", Paths: slices.Clone(tgPaths), Scope: checksdecl.ScopeTree, Required: &yes},
		{Name: "trivy-config", Workflow: "trivy-config.yaml", Paths: []string{}, Scope: checksdecl.ScopeTree, Required: &yes},
		{Name: "checkov", Workflow: "checkov.yaml", Paths: []string{".makefiles/security/checkov.mk", "usecases/**"}, Scope: checksdecl.ScopeTree, Required: &yes},
		{Name: treeCheck, Workflow: "sample-remove-tree.yaml", Paths: slices.Concat(tgPaths, wantTreeExtras), Scope: checksdecl.ScopeTree, Required: &yes},
	}}
}

// withTree は、d の検査 name の paths を f で書き換えた写しを返します。
func withTree(d checksdecl.Decl, name string, f func([]string) []string) checksdecl.Decl {
	out := checksdecl.Decl{Checks: slices.Clone(d.Checks)}
	for i := range out.Checks {
		if out.Checks[i].Name == name {
			out.Checks[i].Paths = f(slices.Clone(out.Checks[i].Paths))
		}
	}
	return out
}

func without(p string) func([]string) []string {
	return func(ps []string) []string { return slices.DeleteFunc(ps, func(x string) bool { return x == p }) }
}

// writeChecks は、root に検査の宣言 d を書きます。
func writeChecks(t *testing.T, root string, d checksdecl.Decl) {
	t.Helper()
	b, err := json.Marshal(d)
	require.NoError(t, err)
	writeTree(t, root, map[string]string{checksdecl.File: string(b)})
}

func Test_treeCoverage(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("元の検査の paths と追加の path と自身の workflow をすべて持てば通す", func(t *testing.T) {
			t.Parallel()
			require.NoError(t, treeCoverage(treeFixture()))
		})

		t.Run("Security の道具の paths を持たなくても通す", func(t *testing.T) {
			t.Parallel()
			d := withTree(treeFixture(), treeCheck, without("usecases/**"))
			d = withTree(d, "terraform-gates", without("usecases/**"))
			require.NoError(t, treeCoverage(d))
		})

		t.Run("それより多くの path を持っても通す", func(t *testing.T) {
			t.Parallel()
			d := withTree(treeFixture(), treeCheck, func(ps []string) []string { return append(ps, "docs/**") })
			require.NoError(t, treeCoverage(d))
		})

		t.Run("paths が空なら常に走るので通す", func(t *testing.T) {
			t.Parallel()
			d := withTree(treeFixture(), treeCheck, func([]string) []string { return []string{} })
			require.NoError(t, treeCoverage(d))
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		for _, p := range slices.Concat(tgPaths, wantTreeExtras) {
			t.Run(p+" を欠けば落とす", func(t *testing.T) {
				t.Parallel()
				err := treeCoverage(withTree(treeFixture(), treeCheck, without(p)))
				require.ErrorIs(t, err, errTreePaths)
				assert.Contains(t, err.Error(), p)
			})
		}

		t.Run("宣言に取り除いた後の木の検査が無ければ落とす", func(t *testing.T) {
			t.Parallel()
			d := treeFixture()
			d.Checks = slices.DeleteFunc(d.Checks, func(c checksdecl.Check) bool { return c.Name == treeCheck })
			err := treeCoverage(d)
			require.ErrorIs(t, err, errMissingCheck)
			assert.Contains(t, err.Error(), treeCheck)
		})

		t.Run("宣言に元の検査が無ければ落とす", func(t *testing.T) {
			t.Parallel()
			d := treeFixture()
			d.Checks = slices.DeleteFunc(d.Checks, func(c checksdecl.Check) bool { return c.Name == "terraform-gates" })
			err := treeCoverage(d)
			require.ErrorIs(t, err, errMissingCheck)
			assert.Contains(t, err.Error(), "terraform-gates")
		})

		// 元の検査と treeCheck の両方を同じ形へ狭めると、字面の包含は保たれたまま、tf-validate-test が読む期待値の
		// ファイルを両方が落とす。見本は本体の sourceInputs から写さずに書く。
		for narrowed, missed := range map[string][]string{
			"docs/setup/scripts/check-plan.*": {"docs/setup/scripts/check-plan-identity-center.expected"},
			"docs/setup/scripts/check-plan-*": {"docs/setup/scripts/check-plan.expected"},
			"docs/setup/scripts/check-plan.expected docs/setup/scripts/check-plan-identity-center.expected": nil,
		} {
			t.Run("元の検査と取り除いた後の木の検査の両方を "+narrowed+" に狭めれば落とす", func(t *testing.T) {
				t.Parallel()
				swap := func(ps []string) []string {
					ps = slices.DeleteFunc(ps, func(p string) bool { return p == "docs/setup/scripts/check-plan*" })
					return append(ps, strings.Fields(narrowed)...)
				}
				d := withTree(withTree(treeFixture(), "terraform-gates", swap), treeCheck, swap)
				err := treeCoverage(d)
				require.ErrorIs(t, err, errSourcePaths)
				assert.Contains(t, err.Error(), "terraform-gates")
				for _, f := range missed {
					assert.Contains(t, err.Error(), f)
				}
			})
		}

		t.Run("元の検査が常に走るのに paths で絞っていれば落とす", func(t *testing.T) {
			t.Parallel()
			d := withTree(treeFixture(), "terraform-gates", func([]string) []string { return []string{} })
			require.ErrorIs(t, treeCoverage(d), errTreeAlways)
		})
	})
}

func Test_checkTree(t *testing.T) {
	t.Parallel()

	write := func(t *testing.T, d checksdecl.Decl) string {
		t.Helper()
		root := t.TempDir()
		writeChecks(t, root, d)
		return root
	}

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("宣言を読んで paths を確かめる", func(t *testing.T) {
			t.Parallel()
			require.NoError(t, checkTree(write(t, treeFixture())))
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("宣言の paths が欠けていれば落とす", func(t *testing.T) {
			t.Parallel()
			root := write(t, withTree(treeFixture(), treeCheck, without("usecases/**")))
			require.ErrorIs(t, checkTree(root), errTreePaths)
		})

		t.Run("宣言が無ければ読めないエラーにする", func(t *testing.T) {
			t.Parallel()
			require.ErrorIs(t, checkTree(t.TempDir()), errRead)
		})

		t.Run("宣言を解釈できなければ読めないエラーにする", func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			require.NoError(t, os.MkdirAll(filepath.Join(root, filepath.Dir(checksdecl.File)), 0o755))
			require.NoError(t, os.WriteFile(filepath.Join(root, checksdecl.File), []byte("nope"), 0o644))
			err := checkTree(root)
			require.ErrorIs(t, err, errRead)
			require.ErrorIs(t, err, checksdecl.ErrDecl)
		})
	})
}
