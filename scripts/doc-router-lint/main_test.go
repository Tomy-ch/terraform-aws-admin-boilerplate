package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"terraform-aws-boilerplate/scripts/lib/docrouter"
	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

// repo は表と files を書いた木を作り、root を返します。
func repo(t *testing.T, table string, files ...string) string {
	t.Helper()
	root := t.TempDir()
	write := func(rel, body string) {
		p := filepath.Join(root, filepath.FromSlash(rel))
		require.NoError(t, os.MkdirAll(filepath.Dir(p), 0o700))
		require.NoError(t, os.WriteFile(p, []byte(body), 0o600))
	}
	write(docrouter.File, table)
	for _, f := range files {
		write(f, "x\n")
	}

	return root
}

func fixed(files ...string) lister {
	return func(string) ([]string, error) { return files, nil }
}

func Test_run(t *testing.T) {
	t.Parallel()

	const good = "# 見出し\nmise.toml = docs/adr/a.md # 版\nenv/*/identity/main.tf = docs/adr/a.md, docs/adr/b.md # 例外\n"
	tracked := []string{"mise.toml", "env/dev/identity/main.tf", "docs/adr/a.md", "docs/adr/b.md", "other.txt"}

	t.Run("どの行も壊れていなければ、行と指し先と追跡の数を出す", func(t *testing.T) {
		t.Parallel()
		root := repo(t, good, tracked...)
		var out bytes.Buffer
		require.NoError(t, run([]string{"-root", root}, &out, fixed(tracked...)))
		assert.Contains(t, out.String(), "2 行（指し先 3 件）")
		assert.Contains(t, out.String(), "追跡されたファイル 5 件")
	})

	for name, tc := range map[string]struct {
		table   string
		tracked []string
		files   []string
		want    string
	}{
		"glob がどの追跡ファイルにも当たらない": {table: "nothing/* = docs/adr/a.md # x\n", tracked: tracked, files: tracked, want: "glob nothing/*"},
		"右辺の2件目の文書が無い":          {table: "mise.toml = docs/adr/a.md, docs/adr/gone.md # x\n", tracked: tracked, files: tracked, want: "docs/adr/gone.md は追跡されていません"},
		"手元にだけ在る未追跡の文書":         {table: "mise.toml = docs/adr/local.md # x\n", tracked: tracked, files: append([]string{"docs/adr/local.md"}, tracked...), want: "docs/adr/local.md は追跡されていません"},
		"未追跡のファイルだけに当たる glob":   {table: "tmp/* = docs/adr/a.md # x\n", tracked: tracked, files: append([]string{"tmp/x"}, tracked...), want: "glob tmp/*"},
	} {
		t.Run(name+"なら行を名指して errBroken（終了コード 1）", func(t *testing.T) {
			t.Parallel()
			root := repo(t, tc.table, tc.files...)
			err := run([]string{"-root", root}, &bytes.Buffer{}, fixed(tc.tracked...))
			require.ErrorIs(t, err, errBroken)
			assert.Equal(t, 1, exitCode(err))
			assert.Contains(t, err.Error(), "1 行目")
			assert.Contains(t, err.Error(), tc.want)
		})
	}

	t.Run("文書がディレクトリなら errBroken", func(t *testing.T) {
		t.Parallel()
		root := repo(t, "mise.toml = docs/adr # x\n", "mise.toml")
		require.NoError(t, os.MkdirAll(filepath.Join(root, "docs", "adr"), 0o700))
		err := run([]string{"-root", root}, &bytes.Buffer{}, fixed("mise.toml", "docs/adr"))
		require.ErrorIs(t, err, errBroken)
		assert.Contains(t, err.Error(), "通常のファイルではありません")
	})

	t.Run("表が空なら docrouter.ErrEmpty（終了コード 2）", func(t *testing.T) {
		t.Parallel()
		err := run([]string{"-root", repo(t, "# だけ\n")}, &bytes.Buffer{}, fixed(tracked...))
		require.ErrorIs(t, err, docrouter.ErrEmpty)
		assert.Equal(t, 2, exitCode(err))
	})

	t.Run("読めない行があれば docrouter.ErrLine", func(t *testing.T) {
		t.Parallel()
		err := run([]string{"-root", repo(t, good+"broken\n")}, &bytes.Buffer{}, fixed(tracked...))
		require.ErrorIs(t, err, docrouter.ErrLine)
	})

	t.Run("表が無ければ読めないエラー", func(t *testing.T) {
		t.Parallel()
		err := run([]string{"-root", t.TempDir()}, &bytes.Buffer{}, fixed(tracked...))
		require.ErrorIs(t, err, os.ErrNotExist)
	})

	t.Run("追跡されたファイルが0件なら errNoTracked", func(t *testing.T) {
		t.Parallel()
		err := run([]string{"-root", repo(t, good)}, &bytes.Buffer{}, fixed())
		require.ErrorIs(t, err, errNoTracked)
	})

	t.Run("追跡の列挙が失敗すればそのエラー", func(t *testing.T) {
		t.Parallel()
		boom := xerrors.New("git の失敗")
		err := run([]string{"-root", repo(t, good)}, &bytes.Buffer{}, func(string) ([]string, error) { return nil, boom })
		require.ErrorIs(t, err, boom)
	})

	t.Run("知らない引数は errUsage", func(t *testing.T) {
		t.Parallel()
		require.ErrorIs(t, run([]string{"-x"}, &bytes.Buffer{}, fixed()), errUsage)
		require.ErrorIs(t, run([]string{"extra"}, &bytes.Buffer{}, fixed()), errUsage)
	})
}

func Test_exitCode(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		err  error
		want int
	}{
		"nil は 0": {err: nil, want: 0},
		"壊れた行は 1": {err: xerrors.Wrapf(errBroken, "x"), want: 1},
		"それ以外は 2": {err: errNoTracked, want: 2},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.want, exitCode(tc.err))
		})
	}
}

func Test_dataLines(t *testing.T) {
	t.Parallel()

	t.Run("空行と # で始まる行のほかを数える", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, 2, dataLines("# a\n\n x = y # z\n  \nbroken\n"))
	})
}

func Test_check(t *testing.T) {
	t.Parallel()

	t.Run("当たらない glob と無い文書を両方挙げ、指し先を数える", func(t *testing.T) {
		t.Parallel()
		root := repo(t, "", "a.md")
		broken, refs := check(root, []docrouter.Route{{Line: 3, Glob: "none/*", Docs: []string{"a.md", "b.md"}}}, []string{"a.md"})
		assert.Equal(t, 2, refs)
		assert.Equal(t, []string{"3 行目: glob none/* はどの追跡ファイルにも当たりません", "3 行目: 文書 b.md は追跡されていません"}, broken)
	})
}

func Test_gitLsFiles(t *testing.T) {
	t.Parallel()

	t.Run("追跡されたファイルだけを返す", func(t *testing.T) {
		t.Parallel()
		root := repo(t, "x = y # z\n", "a.txt", "b.txt")
		git := func(args ...string) {
			cmd := exec.CommandContext(t.Context(), "git", append([]string{"-c", "core.hooksPath=/dev/null"}, args...)...)
			cmd.Dir = root
			out, err := cmd.CombinedOutput()
			require.NoError(t, err, string(out))
		}
		git("init", "-q")
		git("add", "a.txt")
		got, err := gitLsFiles(root)
		require.NoError(t, err)
		assert.Equal(t, []string{"a.txt"}, got)
	})

	t.Run("git のリポジトリでなければエラー", func(t *testing.T) {
		t.Parallel()
		_, err := gitLsFiles(t.TempDir())
		require.Error(t, err)
	})
}
