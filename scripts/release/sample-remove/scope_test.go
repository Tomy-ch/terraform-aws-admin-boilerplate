package main

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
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
		checksdecl.File:              selectChecksDecl(selectChecks...),
	})
	ds := []domain{
		{name: "paid", class: classLicensed, paths: []string{"paid.yaml"}, checks: []string{"paid-check"}, jsonKeys: []jsonKey{{file: "conf/decl.json", object: []string{"a"}, key: "k"}}},
		{name: "tool", class: classRemover, paths: []string{"scripts/tool", "docs/guide.md"}},
	}
	return root, ds, plan{deletes: []string{"paid.yaml", "scripts/tool", "docs/guide.md"}}
}

// selectChecksDecl は、repo-lint と、取り除いた後の木を検査する3検査を持ち、names に select を付けた検査の宣言を返す。
func selectChecksDecl(names ...string) string {
	var b strings.Builder
	b.WriteString(`{"checks": [{"name": "repo-lint", "workflow": "repo-lint.yaml", "paths": [], "scope": "tree", "required": true}`)
	for _, n := range selectChecks {
		sel := ""
		if slices.Contains(names, n) {
			sel = `, "select": "removal"`
		}
		b.WriteString(`, {"name": "` + n + `", "workflow": "` + n + `.yaml", "paths": [], "scope": "tree", "required": true` + sel + `}`)
	}
	b.WriteString("]}\n")
	return b.String()
}

// deriveAndWrite は、範囲の宣言を導いて書く。
func deriveAndWrite(t *testing.T, root string, ds []domain, p plan) {
	t.Helper()
	s, err := deriveScope(root, ds, p)
	require.NoError(t, err)
	require.NoError(t, writeScope(root, s))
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
		got, err := toolPackages(root, ds)
		require.NoError(t, err)
		assert.Equal(t, []string{"scripts/tool"}, got)
	})

	t.Run("取り除く道具の domain が無ければ空", func(t *testing.T) {
		t.Parallel()
		got, err := toolPackages(root, ds[:1])
		require.NoError(t, err)
		assert.Empty(t, got)
	})

	// 起点が黙って落ちると、その import の全体が範囲の宣言から消える。
	t.Run("消すパスの起点を読めなければ errImports", func(t *testing.T) {
		t.Parallel()
		bad := []domain{{name: "tool", class: classRemover, paths: []string{"scripts/gone"}}}
		_, err := toolPackages(root, bad)
		require.ErrorIs(t, err, errImports)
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
			deriveAndWrite(t, root, ds, p)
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
			deriveAndWrite(t, root, ds, p)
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

		t.Run("取り除く道具が残る木で select の3検査が違えば errSelectChecks", func(t *testing.T) {
			t.Parallel()
			root, ds, p := scopeFixture(t)
			deriveAndWrite(t, root, ds, p)
			writeTree(t, root, map[string]string{checksdecl.File: selectChecksDecl("sample-remove-scan", "sample-remove-tree")})
			require.ErrorIs(t, checkScope(root, ds, p), errSelectChecks)
		})

		t.Run("取り除く道具が取り除き済みなら select の検査を照らさない", func(t *testing.T) {
			t.Parallel()
			root, ds, _ := scopeFixture(t)
			p := plan{deletes: []string{"paid.yaml"}}
			deriveAndWrite(t, root, ds[:1], p)
			writeTree(t, root, map[string]string{checksdecl.File: selectChecksDecl()})
			require.NoError(t, checkScope(root, ds[:1], p))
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

	// 件数だけを比べると、select を別の検査へ移しても通り、その検査が関わらない変更で省かれる。
	t.Run("同じ3件でも検査の名前が違えば errSelectChecks", func(t *testing.T) {
		t.Parallel()
		sel := maps.Clone(all)
		delete(sel, "sample-remove-tree")
		sel["repo-lint"] = checksdecl.SelectRemoval
		require.ErrorIs(t, checkSelectChecks(declOf(sel)), errSelectChecks)
	})

	t.Run("取り除いた後の木を検査する検査が select を持たなければ errSelectChecks", func(t *testing.T) {
		t.Parallel()
		sel := maps.Clone(all)
		delete(sel, "sample-remove-tree")
		require.ErrorIs(t, checkSelectChecks(declOf(sel)), errSelectChecks)
	})
}

func Test_writeScope(t *testing.T) {
	t.Parallel()

	t.Run("導いた宣言を字面どおりに書く", func(t *testing.T) {
		t.Parallel()
		root, _, _ := scopeFixture(t)
		s := removaltouch.Scope{Namespaces: []string{"sample"}, Terms: []string{"a"}, Paths: []string{"b/**"}}
		require.NoError(t, writeScope(root, s))
		b, err := os.ReadFile(filepath.Join(root, removaltouch.File))
		require.NoError(t, err)
		assert.Equal(t, "{\n  \"namespaces\": [\n    \"sample\"\n  ],\n  \"terms\": [\n    \"a\"\n  ],\n  \"paths\": [\n    \"b/**\"\n  ]\n}\n", string(b))
	})

	t.Run("読めない宣言になるなら書かずに errRead", func(t *testing.T) {
		t.Parallel()
		root, _, _ := scopeFixture(t)
		require.ErrorIs(t, writeScope(root, removaltouch.Scope{Namespaces: []string{"sample"}}), errRead)
		assert.NoFileExists(t, filepath.Join(root, removaltouch.File))
	})
}

func Test_renderScope(t *testing.T) {
	t.Parallel()
	got, err := renderScope(removaltouch.Scope{Namespaces: []string{"s"}, Terms: []string{"t"}, Paths: []string{"p"}})
	require.NoError(t, err)
	assert.Equal(t, "{\n  \"namespaces\": [\n    \"s\"\n  ],\n  \"terms\": [\n    \"t\"\n  ],\n  \"paths\": [\n    \"p\"\n  ]\n}\n", string(got))
}

func Test_hasGoFiles(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	writeTree(t, root, map[string]string{"a/a.go": "package a\n", "t/t_test.go": "package t\n", "f.go": "package f\n"})

	for name, c := range map[string]struct {
		path string
		want bool
	}{
		"テストでない Go のファイルを持つディレクトリは真": {"a", true},
		"テストのファイルしか持たないディレクトリは偽":     {"t", false},
		"ディレクトリでないファイルは偽":            {"f.go", false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got, err := hasGoFiles(filepath.Join(root, c.path))
			require.NoError(t, err)
			assert.Equal(t, c.want, got)
		})
	}

	t.Run("無いパスは誤りを返す", func(t *testing.T) {
		t.Parallel()
		_, err := hasGoFiles(filepath.Join(root, "none"))
		require.Error(t, err)
	})
}

func Test_packageImports(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	writeTree(t, root, map[string]string{
		"scripts/p/a.go":      "package p\n\nimport (\n\t\"fmt\"\n\t\"scripts/lib/x\"\n)\n",
		"scripts/p/a_test.go": "package p\n\nimport _ \"scripts/lib/y\"\n",
	})

	t.Run("テストでないファイルの import を返す", func(t *testing.T) {
		t.Parallel()
		got, err := packageImports(root, "scripts/p")
		require.NoError(t, err)
		assert.Equal(t, []string{"fmt", "scripts/lib/x"}, got)
	})

	t.Run("ディレクトリが無ければ errImports", func(t *testing.T) {
		t.Parallel()
		_, err := packageImports(root, "scripts/none")
		require.ErrorIs(t, err, errImports)
	})
}
