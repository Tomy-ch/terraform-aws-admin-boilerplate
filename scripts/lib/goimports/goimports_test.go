package goimports

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func writeTree(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for rel, body := range files {
		p := filepath.Join(root, rel)
		require.NoError(t, os.MkdirAll(filepath.Dir(p), 0o750))
		require.NoError(t, os.WriteFile(p, []byte(body), 0o600))
	}
}

// closureFixture は、scripts/tool が scripts/lib/a を、a が scripts/lib/b を import する木を返す。テストのファイルの import は
// 辿らない。
func closureFixture(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	writeTree(t, root, map[string]string{
		"scripts/tool/main.go":      "package main\n\nimport (\n\t\"fmt\"\n\n\t\"scripts/lib/a\"\n)\n\nfunc main() { fmt.Println(a.X) }\n",
		"scripts/tool/main_test.go": "package main\n\nimport _ \"scripts/lib/c\"\n",
		"scripts/lib/a/a.go":        "package a\n\nimport _ \"scripts/lib/b\"\n\nconst X = 1\n",
		"scripts/lib/b/b.go":        "package b\n",
	})
	return root
}

func TestClosure(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("起点を含めず、間接の import まで辿る", func(t *testing.T) {
			t.Parallel()
			root := closureFixture(t)
			got, err := Closure(root, []string{"scripts/tool"})
			require.NoError(t, err)
			assert.Equal(t, []string{"scripts/lib/a", "scripts/lib/b"}, got)
		})

		t.Run("起点が無ければ空", func(t *testing.T) {
			t.Parallel()
			got, err := Closure(t.TempDir(), nil)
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
			t.Run(name+"なら ErrImports", func(t *testing.T) {
				t.Parallel()
				root := t.TempDir()
				writeTree(t, root, files)
				_, err := Closure(root, []string{"scripts/tool"})
				require.ErrorIs(t, err, ErrImports)
			})
		}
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

	t.Run("ディレクトリが無ければ ErrImports", func(t *testing.T) {
		t.Parallel()
		_, err := packageImports(root, "scripts/none")
		require.ErrorIs(t, err, ErrImports)
	})
}
