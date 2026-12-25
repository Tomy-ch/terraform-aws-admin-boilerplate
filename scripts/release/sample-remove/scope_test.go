package main

import (
	"maps"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"scripts/lib/checksdecl"
	"scripts/lib/releasecheckdecl"
	"scripts/lib/removaltouch"
)

// scopeFixture は、取り除く道具の package（scripts/tool）が scripts/lib/a を、a が scripts/lib/b を import する木と、
// その木の domain を返す。テストのファイルの import は辿らない。
func scopeFixture(t *testing.T) (string, []domain, plan) {
	t.Helper()
	root := t.TempDir()
	writeTree(t, root, map[string]string{
		"scripts/tool/main.go":       "package main\n\nimport (\n\t\"fmt\"\n\n\t\"scripts/lib/a\"\n)\n\nfunc main() { fmt.Println(a.X) }\n",
		"scripts/tool/main_test.go":  "package main\n\nimport _ \"scripts/lib/c\"\n",
		"scripts/lib/a/a.go":         "package a\n\nimport _ \"scripts/lib/b\"\n\nconst X = 1\n",
		"scripts/lib/b/b.go":         "package b\n",
		"docs/guide.md":              "x\n",
		"paid.yaml":                  "x\n",
		".github/settings/README.md": "x\n",
	})
	ds := []domain{
		{name: "paid", class: classLicensed, paths: []string{"paid.yaml"}, checks: []string{"paid-check"}, jsonKeys: []jsonKey{{file: "conf/decl.json", object: []string{"a"}, key: "k"}}},
		{name: "tool", class: classRemover, paths: []string{"scripts/tool", "docs/guide.md"}},
	}
	return root, ds, plan{deletes: []string{"paid.yaml", "scripts/tool", "docs/guide.md"}}
}

func Test_deriveScope(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("消すパス・道具の閉包・書き換える宣言を字の順に並べ、名前空間と名前を返す", func(t *testing.T) {
			t.Parallel()
			root, ds, p := scopeFixture(t)
			got, err := deriveScope(root, ds, p)
			require.NoError(t, err)
			assert.Equal(t, []string{"paid", "remover"}, got.Namespaces)
			assert.Equal(t, []string{"docs/guide.md", "paid", "paid-check", "paid.yaml", "scripts/tool", "tool"}, got.Terms)
			assert.Equal(t, []string{
				pinFile, egressFile, checksdecl.File, releasecheckdecl.File, removaltouch.File,
				"conf/decl.json", "docs/guide.md", "paid.yaml", "scripts/lib/a/**", "scripts/lib/b/**", "scripts/tool/**",
			}, got.Paths)
		})

		t.Run("取り除く道具が取り除き済みなら閉包を辿らない", func(t *testing.T) {
			t.Parallel()
			root, ds, _ := scopeFixture(t)
			got, err := deriveScope(root, ds[:1], plan{deletes: []string{"paid.yaml"}})
			require.NoError(t, err)
			assert.NotContains(t, got.Paths, "scripts/lib/a/**")
			assert.Contains(t, got.Paths, "paid.yaml")
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("消すパスが無ければ errMissingPath", func(t *testing.T) {
			t.Parallel()
			root, ds, p := scopeFixture(t)
			p.deletes = append(p.deletes, "gone.yaml")
			_, err := deriveScope(root, ds, p)
			require.ErrorIs(t, err, errMissingPath)
		})

		t.Run("道具が import する package が無ければ errImports", func(t *testing.T) {
			t.Parallel()
			root, ds, p := scopeFixture(t)
			writeTree(t, root, map[string]string{"scripts/lib/a/a.go": "package a\n\nimport _ \"scripts/lib/none\"\n\nconst X = 1\n"})
			_, err := deriveScope(root, ds, p)
			require.ErrorIs(t, err, errImports)
		})
	})
}

func Test_toolPackages(t *testing.T) {
	t.Parallel()
	root, ds, _ := scopeFixture(t)
	writeTree(t, root, map[string]string{"scripts/notes/a_test.go": "package notes\n"})
	ds[1].paths = append(ds[1].paths, "scripts/notes")

	t.Run("取り除く道具の domain の、Go のファイルを持つ scripts の下のディレクトリだけを返す", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, []string{"scripts/tool"}, toolPackages(root, ds))
	})

	t.Run("取り除く道具の domain が無ければ空", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, toolPackages(root, ds[:1]))
	})
}

func Test_importClosure(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("起点を含めず、間接の import まで辿る", func(t *testing.T) {
			t.Parallel()
			root, _, _ := scopeFixture(t)
			got, err := importClosure(root, []string{"scripts/tool"})
			require.NoError(t, err)
			assert.Equal(t, []string{"scripts/lib/a", "scripts/lib/b"}, got)
		})

		t.Run("起点が無ければ空", func(t *testing.T) {
			t.Parallel()
			got, err := importClosure(t.TempDir(), nil)
			require.NoError(t, err)
			assert.Empty(t, got)
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		for name, files := range map[string]map[string]string{
			"package のディレクトリが無い":    {"scripts/tool/main.go": "package main\n\nimport _ \"scripts/lib/none\"\n"},
			"package にテストのファイルしか無い": {"scripts/tool/main.go": "package main\n\nimport _ \"scripts/lib/t\"\n", "scripts/lib/t/t_test.go": "package t\n"},
			"Go のファイルを解釈できない":       {"scripts/tool/main.go": "package main\n\nimport (\n"},
		} {
			t.Run(name+"なら errImports", func(t *testing.T) {
				t.Parallel()
				root := t.TempDir()
				writeTree(t, root, files)
				_, err := importClosure(root, []string{"scripts/tool"})
				require.ErrorIs(t, err, errImports)
			})
		}
	})
}

func Test_checkScope(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("書いた宣言は導いたものと一致する", func(t *testing.T) {
			t.Parallel()
			root, ds, p := scopeFixture(t)
			require.NoError(t, writeScope(root, ds, p))
			require.NoError(t, checkScope(root, ds, p))
			b, err := os.ReadFile(filepath.Join(root, removaltouch.File))
			require.NoError(t, err)
			assert.Equal(t, byte('\n'), b[len(b)-1])
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("導いたものと違えば errScopeDrift", func(t *testing.T) {
			t.Parallel()
			root, ds, p := scopeFixture(t)
			require.NoError(t, writeScope(root, ds, p))
			writeTree(t, root, map[string]string{"scripts/lib/b/b.go": "package b\n\nimport _ \"scripts/lib/a2\"\n", "scripts/lib/a2/a.go": "package a2\n"})
			require.ErrorIs(t, checkScope(root, ds, p), errScopeDrift)
		})

		t.Run("宣言が無ければ errRead", func(t *testing.T) {
			t.Parallel()
			root, ds, p := scopeFixture(t)
			require.ErrorIs(t, checkScope(root, ds, p), errRead)
		})

		t.Run("宣言を解釈できなければ errRead", func(t *testing.T) {
			t.Parallel()
			root, ds, p := scopeFixture(t)
			writeTree(t, root, map[string]string{removaltouch.File: `{"namespaces": [], "terms": ["a"], "paths": ["b"]}`})
			err := checkScope(root, ds, p)
			require.ErrorIs(t, err, errRead)
			require.ErrorIs(t, err, removaltouch.ErrScope)
		})

		t.Run("導けなければ書かずに誤りを返す", func(t *testing.T) {
			t.Parallel()
			root, ds, p := scopeFixture(t)
			p.deletes = append(p.deletes, "gone.yaml")
			require.ErrorIs(t, writeScope(root, ds, p), errMissingPath)
			assert.NoFileExists(t, filepath.Join(root, removaltouch.File))
		})
	})
}

func Test_checkSelectChecks(t *testing.T) {
	t.Parallel()
	yes := true
	declOf := func(sel map[string]string) checksdecl.Decl {
		var d checksdecl.Decl
		for _, n := range []string{"repo-lint", "sample-remove-scan", "sample-remove-tree", "removed-tree-verify"} {
			d.Checks = append(d.Checks, checksdecl.Check{Name: n, Scope: checksdecl.ScopeTree, Required: &yes, Select: sel[n]})
		}
		return d
	}
	all := map[string]string{"sample-remove-scan": checksdecl.SelectRemoval, "sample-remove-tree": checksdecl.SelectRemoval, "removed-tree-verify": checksdecl.SelectRemoval}

	t.Run("取り除いた後の木を検査する検査だけが select を持てば通す", func(t *testing.T) {
		t.Parallel()
		require.NoError(t, checkSelectChecks(declOf(all)))
	})

	t.Run("ほかの検査が select を持てば errSelectChecks", func(t *testing.T) {
		t.Parallel()
		sel := maps.Clone(all)
		sel["repo-lint"] = checksdecl.SelectRemoval
		err := checkSelectChecks(declOf(sel))
		require.ErrorIs(t, err, errSelectChecks)
		assert.Contains(t, err.Error(), "repo-lint")
	})

	t.Run("取り除いた後の木を検査する検査が select を持たなければ errSelectChecks", func(t *testing.T) {
		t.Parallel()
		sel := maps.Clone(all)
		delete(sel, "sample-remove-tree")
		require.ErrorIs(t, checkSelectChecks(declOf(sel)), errSelectChecks)
	})
}
