package main

import (
	"bytes"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"terraform-aws-boilerplate/scripts/lib/docrouter"
	"terraform-aws-boilerplate/scripts/lib/testenv"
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
		require.NoError(t, run([]string{"-root", root}, &out, fixed(tracked...), docrouter.Parse))
		assert.Contains(t, out.String(), "2 行（指し先 3 件）")
		assert.Contains(t, out.String(), "追跡されたファイル 5 件")
	})

	for name, tc := range map[string]struct {
		table   string
		tracked []string
		files   []string
		want    string
	}{
		"glob がどの追跡ファイルにも当たらない":        {table: "nothing/* = docs/adr/a.md # x\n", tracked: tracked, files: tracked, want: "glob nothing/*"},
		"glob が自分の文書にだけ当たる":            {table: "docs/adr/a* = docs/adr/a.md # x\n", tracked: tracked, files: tracked, want: "glob docs/adr/a*"},
		"glob が作業ツリーから消えた追跡ファイルにだけ当たる": {table: "gone/* = docs/adr/a.md # x\n", tracked: append([]string{"gone/x"}, tracked...), files: tracked, want: "glob gone/*"},
		"追跡された文書が作業ツリーに無い":             {table: "mise.toml = docs/adr/a.md # x\n", tracked: tracked, files: []string{"mise.toml"}, want: "docs/adr/a.md は通常のファイルではありません"},
		"右辺の2件目の文書が無い":                 {table: "mise.toml = docs/adr/a.md, docs/adr/gone.md # x\n", tracked: tracked, files: tracked, want: "docs/adr/gone.md は追跡されていません"},
		"手元にだけ在る未追跡の文書":                {table: "mise.toml = docs/adr/local.md # x\n", tracked: tracked, files: append([]string{"docs/adr/local.md"}, tracked...), want: "docs/adr/local.md は追跡されていません"},
		"未追跡のファイルだけに当たる glob":          {table: "tmp/* = docs/adr/a.md # x\n", tracked: tracked, files: append([]string{"tmp/x"}, tracked...), want: "glob tmp/*"},
	} {
		t.Run(name+"なら行を名指して errBroken（終了コード 1）", func(t *testing.T) {
			t.Parallel()
			root := repo(t, tc.table, tc.files...)
			err := run([]string{"-root", root}, &bytes.Buffer{}, fixed(tc.tracked...), docrouter.Parse)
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
		err := run([]string{"-root", root}, &bytes.Buffer{}, fixed("mise.toml", "docs/adr"), docrouter.Parse)
		require.ErrorIs(t, err, errBroken)
		assert.Contains(t, err.Error(), "通常のファイルではありません")
	})

	t.Run("文書が symlink なら errBroken", func(t *testing.T) {
		t.Parallel()
		root := repo(t, "mise.toml = docs/adr/a.md # x\n", "mise.toml", "docs/real.md")
		require.NoError(t, os.MkdirAll(filepath.Join(root, "docs", "adr"), 0o700))
		require.NoError(t, os.Symlink(filepath.Join(root, "docs", "real.md"), filepath.Join(root, "docs", "adr", "a.md")))
		err := run([]string{"-root", root}, &bytes.Buffer{}, fixed("mise.toml", "docs/adr/a.md"), docrouter.Parse)
		require.ErrorIs(t, err, errBroken)
		assert.Contains(t, err.Error(), "通常のファイルではありません")
	})

	t.Run("パーサーが行を読み飛ばせば errCount（終了コード 2）", func(t *testing.T) {
		t.Parallel()
		dropLast := func(b []byte) ([]docrouter.Route, error) {
			rs, err := docrouter.Parse(b)

			return rs[:len(rs)-1], err
		}
		err := run([]string{"-root", repo(t, good, tracked...)}, &bytes.Buffer{}, fixed(tracked...), dropLast)
		require.ErrorIs(t, err, errCount)
		assert.Equal(t, 2, exitCode(err))
		assert.Contains(t, err.Error(), "データ行 2、読んだ行 1")
	})

	t.Run("表が木の外への symlink なら docrouter.ErrNotRegular（終了コード 2）", func(t *testing.T) {
		t.Parallel()
		outside := filepath.Join(t.TempDir(), "routes.conf")
		require.NoError(t, os.WriteFile(outside, []byte(good), 0o600))
		root := repo(t, "", tracked...)
		require.NoError(t, os.Remove(filepath.Join(root, docrouter.File)))
		require.NoError(t, os.Symlink(outside, filepath.Join(root, docrouter.File)))
		err := run([]string{"-root", root}, &bytes.Buffer{}, fixed(tracked...), docrouter.Parse)
		require.ErrorIs(t, err, docrouter.ErrNotRegular)
		assert.Equal(t, 2, exitCode(err))
	})

	for name, tc := range map[string]struct {
		table string
		want  error
	}{
		"同じ glob の2行": {table: "a = docs/adr/a.md # x\na = docs/adr/b.md # y\n", want: docrouter.ErrDuplicate},
		"木の外を指す文書":    {table: "a = ../x.md # x\n", want: docrouter.ErrPath},
	} {
		t.Run(name+"は終了コード 2", func(t *testing.T) {
			t.Parallel()
			err := run([]string{"-root", repo(t, tc.table)}, &bytes.Buffer{}, fixed(tracked...), docrouter.Parse)
			require.ErrorIs(t, err, tc.want)
			assert.Equal(t, 2, exitCode(err))
		})
	}

	t.Run("表が空なら docrouter.ErrEmpty（終了コード 2）", func(t *testing.T) {
		t.Parallel()
		err := run([]string{"-root", repo(t, "# だけ\n")}, &bytes.Buffer{}, fixed(tracked...), docrouter.Parse)
		require.ErrorIs(t, err, docrouter.ErrEmpty)
		assert.Equal(t, 2, exitCode(err))
	})

	t.Run("読めない行があれば docrouter.ErrLine", func(t *testing.T) {
		t.Parallel()
		err := run([]string{"-root", repo(t, good+"broken\n")}, &bytes.Buffer{}, fixed(tracked...), docrouter.Parse)
		require.ErrorIs(t, err, docrouter.ErrLine)
	})

	t.Run("表が無ければ読めないエラー", func(t *testing.T) {
		t.Parallel()
		err := run([]string{"-root", t.TempDir()}, &bytes.Buffer{}, fixed(tracked...), docrouter.Parse)
		require.ErrorIs(t, err, os.ErrNotExist)
	})

	t.Run("追跡されたファイルが0件なら errNoTracked", func(t *testing.T) {
		t.Parallel()
		err := run([]string{"-root", repo(t, good)}, &bytes.Buffer{}, fixed(), docrouter.Parse)
		require.ErrorIs(t, err, errNoTracked)
	})

	t.Run("追跡の列挙が失敗すればそのエラー", func(t *testing.T) {
		t.Parallel()
		boom := xerrors.New("git の失敗")
		err := run([]string{"-root", repo(t, good)}, &bytes.Buffer{}, func(string) ([]string, error) { return nil, boom }, docrouter.Parse)
		require.ErrorIs(t, err, boom)
	})

	t.Run("知らない引数は errUsage", func(t *testing.T) {
		t.Parallel()
		require.ErrorIs(t, run([]string{"-x"}, &bytes.Buffer{}, fixed(), docrouter.Parse), errUsage)
		require.ErrorIs(t, run([]string{"extra"}, &bytes.Buffer{}, fixed(), docrouter.Parse), errUsage)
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
		broken, refs, err := check(root, []docrouter.Route{{Line: 3, Glob: "none/*", Docs: []string{"a.md", "b.md"}}}, []string{"a.md"})
		require.NoError(t, err)
		assert.Equal(t, 2, refs)
		assert.Equal(t, []string{"3 行目: glob none/* は、その行の文書のほかの、作業ツリーに在る追跡ファイルに当たりません", "3 行目: 文書 b.md は追跡されていません"}, broken)
	})
}

func Test_globHits(t *testing.T) {
	t.Parallel()

	rt := docrouter.Route{Glob: "*", Docs: []string{"a.md"}}
	for name, tc := range map[string]struct {
		tracked []string
		want    bool
	}{
		"文書のほかの在る追跡ファイル": {tracked: []string{"a.md", "x/y.tf"}, want: true},
		"文書だけ": {tracked: []string{"a.md"}},
		"作業ツリーから消えた追跡ファイル":         {tracked: []string{"a.md", "gone.tf"}},
		"同じ名前のディレクトリに置き換わった追跡ファイル": {tracked: []string{"a.md", "dir"}},
		"親がファイルの追跡ファイル":            {tracked: []string{"a.md", "x/y.tf/z"}},
	} {
		t.Run(name+"なら "+strconv.FormatBool(tc.want), func(t *testing.T) {
			t.Parallel()
			root := repo(t, "", "a.md", "x/y.tf")
			require.NoError(t, os.MkdirAll(filepath.Join(root, "dir"), 0o700))
			got, err := globHits(root, rt, tc.tracked)
			require.NoError(t, err)
			assert.Equal(t, tc.want, got)
		})
	}

	t.Run("在る候補と調べられない候補の順を入れ替えても、在る候補で真", func(t *testing.T) {
		t.Parallel()
		testenv.RequireNonRoot(t, "root はディレクトリの権限を無視する")
		root := repo(t, "", "a.md", "x/y.tf", "z.tf")
		require.NoError(t, os.Chmod(filepath.Join(root, "x"), 0o000))
		t.Cleanup(func() { _ = os.Chmod(filepath.Join(root, "x"), 0o700) })
		for _, tracked := range [][]string{{"a.md", "x/y.tf", "z.tf"}, {"a.md", "z.tf", "x/y.tf"}} {
			got, err := globHits(root, rt, tracked)
			require.NoError(t, err, tracked)
			assert.True(t, got, tracked)
		}
	})

	t.Run("唯一の候補を調べられなければ、当たらないと言わずにエラー", func(t *testing.T) {
		t.Parallel()
		testenv.RequireNonRoot(t, "root はディレクトリの権限を無視する")
		root := repo(t, "", "a.md", "x/y.tf")
		require.NoError(t, os.Chmod(filepath.Join(root, "x"), 0o000))
		t.Cleanup(func() { _ = os.Chmod(filepath.Join(root, "x"), 0o700) })
		_, err := globHits(root, rt, []string{"a.md", "x/y.tf"})
		require.ErrorIs(t, err, fs.ErrPermission)
		_, _, err = check(root, []docrouter.Route{rt}, []string{"a.md", "x/y.tf"})
		require.ErrorIs(t, err, fs.ErrPermission)
	})
}

// Test_gitLsFiles_外側のgit環境 は、hook が渡す GIT_DIR・GIT_INDEX_FILE を継いでも root の木を列挙することを
// 固定します。t.Setenv を使うので並行にしない。
func Test_gitLsFiles_外側のgit環境(t *testing.T) {
	t.Run("外側の GIT_DIR と GIT_INDEX_FILE があっても、root の追跡ファイルを返す", func(t *testing.T) {
		root := initRepo(t, "a.txt")
		outer := initRepo(t, "outer.txt")
		t.Setenv("GIT_DIR", filepath.Join(outer, ".git"))
		t.Setenv("GIT_INDEX_FILE", filepath.Join(outer, ".git", "index"))
		got, err := gitLsFiles(root)
		require.NoError(t, err)
		assert.Equal(t, []string{"a.txt"}, got)
	})
}

// initRepo は、tracked を追跡した git のリポジトリを作ります。
func initRepo(t *testing.T, tracked ...string) string {
	t.Helper()
	root := repo(t, "x = y # z\n", tracked...)
	for _, args := range [][]string{{"init", "-q"}, append([]string{"add"}, tracked...)} {
		cmd := exec.CommandContext(t.Context(), "git", append([]string{"-c", "core.hooksPath=/dev/null"}, args...)...)
		cmd.Dir = root
		cmd.Env = cleanEnv()
		out, err := cmd.CombinedOutput()
		require.NoError(t, err, string(out))
	}

	return root
}

// cleanEnv は、GIT_ で始まる変数を外した env を返します。
func cleanEnv() []string {
	var env []string
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "GIT_") {
			env = append(env, kv)
		}
	}

	return env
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
