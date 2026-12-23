package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"terraform-aws-boilerplate/scripts/lib/checksdecl"
)

// treeFixture は、treeSources の各検査が自分の workflow と共有の paths を持ち、treeCheck がそれらと treeExtras と自身の
// workflow をすべて持つ宣言を返します。
func treeFixture() checksdecl.Decl {
	yes := true
	srcPaths := map[string][]string{
		"terraform-gates": {".github/workflows/terraform-gates.yaml", "usecases/**", "conftest/plan/**"},
		"checkov":         {".github/workflows/checkov.yaml", "usecases/**", ".makefiles/security/checkov.mk"},
		"kics":            {".github/workflows/kics.yaml", "usecases/**"},
		"semgrep":         {".github/workflows/semgrep.yaml", "usecases/**"},
		"trivy-config":    {".github/workflows/trivy-config.yaml", ".trivyignore.yaml"},
	}
	var d checksdecl.Decl
	tree := []string{".github/workflows/sample-remove-tree.yaml"}
	for _, name := range treeSources {
		d.Checks = append(d.Checks, checksdecl.Check{Name: name, Workflow: name + ".yaml", Paths: srcPaths[name], Scope: checksdecl.ScopeTree, Required: &yes})
		for _, p := range srcPaths[name] {
			if !slices.Contains(tree, p) {
				tree = append(tree, p)
			}
		}
	}
	tree = append(tree, treeExtras...)
	d.Checks = append(d.Checks, checksdecl.Check{Name: treeCheck, Workflow: "sample-remove-tree.yaml", Paths: tree, Scope: checksdecl.ScopeTree, Required: &yes})
	return d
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

		missing := map[string]string{
			"terraform-gates の path": "conftest/plan/**",
			"Security の道具の path":     ".makefiles/security/checkov.mk",
			"trivy-config の path":    ".trivyignore.yaml",
			"取り除く道具":                 "scripts/sample-remove/**",
			"取り除く道具が import するパッケージ": "scripts/lib/**",
			"job の封じ込めの宣言":           ".github/egress.toml",
			"自身の workflow":           ".github/workflows/sample-remove-tree.yaml",
		}
		for name, p := range missing {
			t.Run(name+"を欠けば落とす", func(t *testing.T) {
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
			d.Checks = slices.DeleteFunc(d.Checks, func(c checksdecl.Check) bool { return c.Name == "kics" })
			err := treeCoverage(d)
			require.ErrorIs(t, err, errMissingCheck)
			assert.Contains(t, err.Error(), "kics")
		})

		t.Run("元の検査が常に走るのに paths で絞っていれば落とす", func(t *testing.T) {
			t.Parallel()
			d := withTree(treeFixture(), "semgrep", func([]string) []string { return []string{} })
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
