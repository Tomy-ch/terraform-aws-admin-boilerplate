package main

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"terraform-aws-boilerplate/scripts/lib/lintreport"
	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

const ref = "docs/" + planDir + "/README.md"

// buildTree は、files を一時ディレクトリへ書き、root と、追跡ファイルの一覧（昇順）を返します。
func buildTree(t *testing.T, files map[string]string) (string, []string) {
	t.Helper()
	root := t.TempDir()
	names := make([]string, 0, len(files))
	for name, body := range files {
		path := filepath.Join(root, filepath.FromSlash(name))
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o750))
		require.NoError(t, os.WriteFile(path, []byte(body), 0o600))
		names = append(names, name)
	}
	sort.Strings(names)
	return root, names
}

// sameDir は、渡された dir をそのまま作業ツリーの最上位として返します。
func sameDir(dir string) (string, error) { return filepath.Abs(dir) }

func fixedSources(tracked, grepped []string) sources {
	return sources{
		toplevel: sameDir,
		tracked:  func(string) ([]string, error) { return tracked, nil },
		grep:     func(string) ([]string, error) { return grepped, nil },
	}
}

// realSources は、main と同じく実物の git で3つの経路を得ます。
func realSources(root string) sources {
	return sources{
		toplevel: func(dir string) (string, error) { return gitTopLevel(dir, isolatedOutside(root)) },
		tracked:  func(dir string) ([]string, error) { return gitFiles(dir, isolatedOutside(root)) },
		grep:     func(dir string) ([]string, error) { return gitGrep(dir, isolatedOutside(root)) },
	}
}

// gitRepo は、files を書いて追跡した git のリポジトリを一時ディレクトリに建てます。
func gitRepo(t *testing.T, files map[string]string) string {
	t.Helper()
	root, names := buildTree(t, files)
	git := func(args ...string) {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), "git", args...)
		cmd.Dir = root
		out, err := cmd.CombinedOutput()
		require.NoError(t, err, string(out))
	}
	git("init", "-q")
	git(append([]string{"add", "--"}, names...)...)
	return root
}

func isolatedOutside(dir string) func() ([]string, error) {
	return func() ([]string, error) {
		env, err := gitEnv()
		return append(env, "GIT_CEILING_DIRECTORIES="+filepath.Dir(dir)), err
	}
}

func Test_gitEnv(t *testing.T) {
	t.Run("このプロセスの env から GIT_DIR を外し、PATH を残す", func(t *testing.T) {
		t.Setenv("GIT_DIR", "/x")
		env, err := gitEnv()
		require.NoError(t, err)
		for _, kv := range env {
			assert.False(t, strings.HasPrefix(kv, "GIT_DIR="), kv)
		}
		assert.Contains(t, env, "PATH="+os.Getenv("PATH"))
	})
}

func Test_exitCode(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		err  error
		want int
	}{
		"エラーなし":   {nil, 0},
		"違反":      {xerrors.Wrapf(errViolations, "1 件"), 1},
		"引数":      {errUsage, 2},
		"読めない":    {errUnreadable, 2},
		"対象 0件":   {errNoTargets, 2},
		"位置の食い違い": {errCountMismatch, 2},
		"未知のエラー":  {errors.New("boom"), 2},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, c.want, exitCode(c.err))
		})
	}
}

func Test_run(t *testing.T) {
	t.Parallel()

	t.Run("参照が無ければ成功し、読んだファイルの数を出す", func(t *testing.T) {
		t.Parallel()
		root, tracked := buildTree(t, map[string]string{"a.md": "a\n", "b/c.tf": "c\n"})
		var out bytes.Buffer
		require.NoError(t, run([]string{"-root", root}, &out, fixedSources(tracked, nil)))
		assert.Contains(t, out.String(), "2 ファイルが計画文書を参照しません")
	})

	t.Run("参照があれば errViolations で、件数とファイルと行をファイルの順に出す", func(t *testing.T) {
		t.Parallel()
		root, tracked := buildTree(t, map[string]string{
			"z.md":     "x\n" + ref + "\n",
			"a/b.rego": "# " + ref + "\n",
		})
		var out bytes.Buffer
		err := run([]string{"-root", root}, &out, fixedSources(tracked, []string{"z.md:2", "a/b.rego:1"}))
		require.ErrorIs(t, err, errViolations)
		got := out.String()
		assert.True(t, strings.HasPrefix(got, "❌ plan-ref-lint: 2 件の違反\n"), got)
		a := strings.Index(got, "  a/b.rego\n    :1  ")
		z := strings.Index(got, "  z.md\n    :2  ")
		require.NotEqual(t, -1, a, got)
		require.NotEqual(t, -1, z, got)
		assert.Less(t, a, z, "ファイルの名前の順に出す")
	})

	t.Run("リリースノートの外の .github/release/ の参照は違反になる", func(t *testing.T) {
		t.Parallel()
		root, tracked := buildTree(t, map[string]string{
			".github/release/README.md": ref + "\n",
			".github/release/v0.1.0.md": ref + "\n",
		})
		var out bytes.Buffer
		err := run([]string{"-root", root}, &out, fixedSources(tracked, []string{".github/release/README.md:1"}))
		require.ErrorIs(t, err, errViolations)
		assert.Contains(t, out.String(), "  .github/release/README.md\n    :1  ")
	})

	t.Run("計画文書とリリースノートの参照は見ない", func(t *testing.T) {
		t.Parallel()
		root, tracked := buildTree(t, map[string]string{
			"docs/" + planDir + "/x.md": ref + "\n",
			".github/release/v0.1.0.md": ref + "\n",
			"a.md":                      "a\n",
		})
		var out bytes.Buffer
		require.NoError(t, run([]string{"-root", root}, &out, fixedSources(tracked, nil)))
		assert.Contains(t, out.String(), "1 ファイル")
	})

	t.Run("作業ツリーから消えた追跡ファイルは外す", func(t *testing.T) {
		t.Parallel()
		root, tracked := buildTree(t, map[string]string{"a.md": "a\n"})
		var out bytes.Buffer
		require.NoError(t, run([]string{"-root", root}, &out, fixedSources(append(tracked, "gone.md"), nil)))
		assert.Contains(t, out.String(), "1 ファイル")
	})

	t.Run("読んだファイルが0件なら errNoTargets", func(t *testing.T) {
		t.Parallel()
		root, tracked := buildTree(t, map[string]string{"docs/" + planDir + "/x.md": "x\n"})
		err := run([]string{"-root", root}, &bytes.Buffer{}, fixedSources(append(tracked, "gone.md"), nil))
		require.ErrorIs(t, err, errNoTargets)
	})

	t.Run("追跡ファイルが0件なら errNoTargets", func(t *testing.T) {
		t.Parallel()
		require.ErrorIs(t, run([]string{"-root", t.TempDir()}, &bytes.Buffer{}, fixedSources(nil, nil)), errNoTargets)
	})

	t.Run("読めないファイルがあれば errUnreadable", func(t *testing.T) {
		t.Parallel()
		root, tracked := buildTree(t, map[string]string{"real.md": ref + "\n"})
		require.NoError(t, os.Symlink("real.md", filepath.Join(root, "link.md")))
		err := run([]string{"-root", root}, &bytes.Buffer{}, fixedSources(append(tracked, "link.md"), []string{"real.md:1"}))
		require.ErrorIs(t, err, errUnreadable)
		assert.Contains(t, err.Error(), "link.md")
	})

	t.Run("追跡ファイルの一覧を得られなければ errUnreadable", func(t *testing.T) {
		t.Parallel()
		src := sources{
			toplevel: sameDir,
			tracked:  func(string) ([]string, error) { return nil, errors.New("boom") },
			grep:     func(string) ([]string, error) { return nil, nil },
		}
		require.ErrorIs(t, run(nil, &bytes.Buffer{}, src), errUnreadable)
	})

	t.Run("git grep の位置を得られなければ errUnreadable", func(t *testing.T) {
		t.Parallel()
		root, tracked := buildTree(t, map[string]string{"a.md": "a\n"})
		src := sources{
			toplevel: sameDir,
			tracked:  func(string) ([]string, error) { return tracked, nil },
			grep:     func(string) ([]string, error) { return nil, errors.New("boom") },
		}
		require.ErrorIs(t, run([]string{"-root", root}, &bytes.Buffer{}, src), errUnreadable)
	})

	t.Run("git grep の位置と食い違えば、違反があっても errCountMismatch で名指す", func(t *testing.T) {
		t.Parallel()
		root, tracked := buildTree(t, map[string]string{"a.md": ref + "\n"})
		err := run([]string{"-root", root}, &bytes.Buffer{}, fixedSources(tracked, []string{"a.md:1", "b.md:3"}))
		require.ErrorIs(t, err, errCountMismatch)
		assert.Contains(t, err.Error(), `git grep にだけ在る ["b.md:3"]`)
	})

	t.Run("実物の git の2つの経路は、CRLF・末尾の改行なし・NUL を含む行とリリースノートの除外で一致する", func(t *testing.T) {
		t.Parallel()
		root := gitRepo(t, map[string]string{
			"a.md":                      "a\r\n" + ref + "\r\n",
			"b.bin":                     "\x00x\n" + ref,
			"日本語.md":                    "x\n",
			"docs/" + planDir + "/x.md": ref + "\n",
			".github/release/v0.1.0.md": ref + "\n",
			".github/release/README.md": ref + "\n",
			".github/release/x/v1.md":   ref + "\n",
		})
		var out bytes.Buffer
		require.ErrorIs(t, run([]string{"-root", root}, &out, realSources(root)), errViolations)
		got := out.String()
		assert.True(t, strings.HasPrefix(got, "❌ plan-ref-lint: 4 件の違反\n"), got)
		assert.Contains(t, got, "  .github/release/README.md\n")
		assert.Contains(t, got, "  .github/release/x/v1.md\n")
		assert.NotContains(t, got, "v0.1.0.md")
	})

	t.Run("-root にサブディレクトリを渡せば、参照が在っても errNotTopLevel", func(t *testing.T) {
		t.Parallel()
		root := gitRepo(t, map[string]string{"a.md": ref + "\n", "sub/b.md": "b\n"})
		err := run([]string{"-root", filepath.Join(root, "sub")}, &bytes.Buffer{}, realSources(root))
		require.ErrorIs(t, err, errNotTopLevel)
	})

	t.Run("作業ツリーの最上位を得られなければ errUnreadable", func(t *testing.T) {
		t.Parallel()
		root, tracked := buildTree(t, map[string]string{"a.md": "a\n"})
		src := fixedSources(tracked, nil)
		src.toplevel = func(string) (string, error) { return "", errors.New("boom") }
		require.ErrorIs(t, run([]string{"-root", root}, &bytes.Buffer{}, src), errUnreadable)
	})

	for name, args := range map[string][]string{
		"未知のフラグは errUsage": {"-nope"},
		"余分な引数は errUsage":  {"extra"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			require.ErrorIs(t, run(args, &bytes.Buffer{}, fixedSources(nil, nil)), errUsage)
		})
	}
}

func Test_isExcluded(t *testing.T) {
	t.Parallel()

	for path, want := range map[string]bool{
		"docs/" + planDir + "/a.md":   true,
		".github/release/v0.1.0.md":   true,
		".github/release/v.md":        true,
		".github/release/README.md":   false,
		".github/release/v0.1.0.txt":  false,
		".github/release/x/v0.1.0.md": false,
		".github/release.md":          false,
		"docs/" + planDir + ".md":     false,
		"docs/adr/" + planDir + "/x":  false,
		".github/workflows/x.yaml":    false,
		"x/docs/" + planDir + "/a.md": false,
	} {
		t.Run(path, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, want, isExcluded(path))
		})
	}
}

func Test_readTracked(t *testing.T) {
	t.Parallel()

	t.Run("通常のファイルの中身を返す", func(t *testing.T) {
		t.Parallel()
		root, _ := buildTree(t, map[string]string{"a.md": "a\n"})
		got, err := readTracked(filepath.Join(root, "a.md"))
		require.NoError(t, err)
		assert.Equal(t, "a\n", string(got))
	})

	t.Run("無ければ fs.ErrNotExist を返す", func(t *testing.T) {
		t.Parallel()
		_, err := readTracked(filepath.Join(t.TempDir(), "gone.md"))
		require.ErrorIs(t, err, os.ErrNotExist)
	})

	t.Run("symlink は errUnreadable", func(t *testing.T) {
		t.Parallel()
		root, _ := buildTree(t, map[string]string{"a.md": "a\n"})
		require.NoError(t, os.Symlink("a.md", filepath.Join(root, "link.md")))
		_, err := readTracked(filepath.Join(root, "link.md"))
		require.ErrorIs(t, err, errUnreadable)
	})

	t.Run("ディレクトリは errUnreadable", func(t *testing.T) {
		t.Parallel()
		_, err := readTracked(t.TempDir())
		require.ErrorIs(t, err, errUnreadable)
	})
}

func Test_scan(t *testing.T) {
	t.Parallel()

	t.Run("名前を含む行を、1始まりの行番号で返す", func(t *testing.T) {
		t.Parallel()
		got := scan("a.md", []byte("x\n"+ref+"\ny\n`"+planDir+"`\n"))
		require.Len(t, got, 2)
		assert.Equal(t, []int{2, 4}, []int{got[0].Line, got[1].Line})
		assert.Equal(t, "a.md", got[0].File)
	})

	t.Run("末尾に改行の無い最後の行も見る", func(t *testing.T) {
		t.Parallel()
		got := scan("a.md", []byte("x\n"+planDir))
		require.Len(t, got, 1)
		assert.Equal(t, 2, got[0].Line)
	})

	t.Run("CR は行を区切らない", func(t *testing.T) {
		t.Parallel()
		got := scan("a.md", []byte("x\r"+planDir+"\r\n"))
		require.Len(t, got, 1)
		assert.Equal(t, 1, got[0].Line)
	})

	t.Run("名前の一部だけでは見ない", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, scan("a.md", []byte("v1.0.0 で削除\n-plan\nv1.0 plan\n")))
	})
}

func Test_positions(t *testing.T) {
	t.Parallel()

	t.Run("違反を <パス>:<行> にする", func(t *testing.T) {
		t.Parallel()
		got := positions([]lintreport.Finding{{File: "a.md", Line: 3}, {File: "b/c.tf", Line: 10}})
		assert.Equal(t, []string{"a.md:3", "b/c.tf:10"}, got)
	})
}

func Test_compare(t *testing.T) {
	t.Parallel()

	t.Run("順が違っても同じ集合なら nil", func(t *testing.T) {
		t.Parallel()
		require.NoError(t, compare([]string{"a:1", "b:2"}, []string{"b:2", "a:1"}))
	})

	t.Run("読んだ経路にだけ在れば名指す", func(t *testing.T) {
		t.Parallel()
		err := compare([]string{"a:1", "b:2"}, []string{"a:1"})
		require.ErrorIs(t, err, errCountMismatch)
		assert.Contains(t, err.Error(), `読んだ経路にだけ在る ["b:2"]`)
	})

	t.Run("git grep にだけ在れば名指す", func(t *testing.T) {
		t.Parallel()
		err := compare(nil, []string{"a:1"})
		require.ErrorIs(t, err, errCountMismatch)
		assert.Contains(t, err.Error(), `git grep にだけ在る ["a:1"]`)
	})
}

func Test_difference(t *testing.T) {
	t.Parallel()

	t.Run("a に在って b に無いものを昇順で返す", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, []string{"a", "c"}, difference([]string{"c", "b", "a"}, []string{"b"}))
	})

	t.Run("差が無ければ空", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, difference([]string{"a"}, []string{"a", "b"}))
	})
}

func Test_gitFiles(t *testing.T) {
	t.Parallel()

	t.Run("追跡ファイルを、非 ASCII の名前も引用せずに返す", func(t *testing.T) {
		t.Parallel()
		root := gitRepo(t, map[string]string{"a.md": "", "日本語.md": ""})
		require.NoError(t, os.WriteFile(filepath.Join(root, "untracked.md"), nil, 0o600))
		got, err := gitFiles(root, isolatedOutside(root))
		require.NoError(t, err)
		assert.Equal(t, []string{"a.md", "日本語.md"}, got)
	})

	t.Run("リポジトリでなければ、git の失敗を返す", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		_, err := gitFiles(dir, isolatedOutside(dir))
		var exit *exec.ExitError
		require.ErrorAs(t, err, &exit)
	})
}

func Test_gitGrep(t *testing.T) {
	t.Parallel()

	t.Run("名前を含む行の位置を、除くディレクトリと追跡していないファイルを外して返す", func(t *testing.T) {
		t.Parallel()
		root := gitRepo(t, map[string]string{
			"日本語.md":                      "x\n" + ref + "\n",
			"docs/" + planDir + "/x.md":   ref + "\n",
			".github/release/v0.1.0.md":   ref + "\n",
			".github/release/README.md":   ref + "\n",
			".github/release/x/v1.md":     ref + "\n",
			"docs/adr/" + planDir + ".md": ref + "\n",
		})
		require.NoError(t, os.WriteFile(filepath.Join(root, "untracked.md"), []byte(ref+"\n"), 0o600))
		got, err := gitGrep(root, isolatedOutside(root))
		require.NoError(t, err)
		sort.Strings(got)
		assert.Equal(t, []string{".github/release/README.md:1", ".github/release/x/v1.md:1", "docs/adr/" + planDir + ".md:1", "日本語.md:2"}, got)
	})

	t.Run("一致が無ければ空を返し、エラーにしない", func(t *testing.T) {
		t.Parallel()
		root := gitRepo(t, map[string]string{"a.md": "a\n"})
		got, err := gitGrep(root, isolatedOutside(root))
		require.NoError(t, err)
		assert.Empty(t, got)
	})

	t.Run("リポジトリでなければ、git の失敗を返す", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		_, err := gitGrep(dir, isolatedOutside(dir))
		var exit *exec.ExitError
		require.ErrorAs(t, err, &exit)
		assert.NotEqual(t, 1, exit.ExitCode(), "一致なしと取り違えない")
	})
}

func Test_checkTopLevel(t *testing.T) {
	t.Parallel()

	t.Run("最上位と一致すれば nil", func(t *testing.T) {
		t.Parallel()
		require.NoError(t, checkTopLevel(t.TempDir(), sameDir))
	})

	t.Run("シンボリックリンクを解いて一致すれば nil", func(t *testing.T) {
		t.Parallel()
		target := t.TempDir()
		link := filepath.Join(t.TempDir(), "link")
		require.NoError(t, os.Symlink(target, link))
		require.NoError(t, checkTopLevel(link, func(string) (string, error) { return target, nil }))
	})

	t.Run("最上位と食い違えば errNotTopLevel", func(t *testing.T) {
		t.Parallel()
		top := t.TempDir()
		sub := filepath.Join(top, "sub")
		require.NoError(t, os.Mkdir(sub, 0o750))
		err := checkTopLevel(sub, func(string) (string, error) { return top, nil })
		require.ErrorIs(t, err, errNotTopLevel)
	})

	t.Run("最上位を得られなければ errUnreadable", func(t *testing.T) {
		t.Parallel()
		err := checkTopLevel(t.TempDir(), func(string) (string, error) { return "", errors.New("boom") })
		require.ErrorIs(t, err, errUnreadable)
	})

	t.Run("-root が無ければ errUnreadable", func(t *testing.T) {
		t.Parallel()
		top := t.TempDir()
		err := checkTopLevel(filepath.Join(top, "gone"), func(string) (string, error) { return top, nil })
		require.ErrorIs(t, err, errUnreadable)
	})
}

func Test_gitTopLevel(t *testing.T) {
	t.Parallel()

	t.Run("サブディレクトリから、作業ツリーの最上位を改行なしで返す", func(t *testing.T) {
		t.Parallel()
		root := gitRepo(t, map[string]string{"sub/a.md": ""})
		got, err := gitTopLevel(filepath.Join(root, "sub"), isolatedOutside(root))
		require.NoError(t, err)
		want, err := filepath.EvalSymlinks(root)
		require.NoError(t, err)
		assert.Equal(t, want, got)
	})

	t.Run("リポジトリでなければ、git の失敗を返す", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		_, err := gitTopLevel(dir, isolatedOutside(dir))
		var exit *exec.ExitError
		require.ErrorAs(t, err, &exit)
	})
}

func Test_gitOutput(t *testing.T) {
	t.Parallel()

	t.Run("隔離した env で git を起動し、標準出力を返す", func(t *testing.T) {
		t.Parallel()
		root := gitRepo(t, map[string]string{"a.md": ""})
		var asked bool
		cmd := exec.CommandContext(t.Context(), "git", "ls-files")
		got, err := gitOutput(cmd, root, func() ([]string, error) { asked = true; return isolatedOutside(root)() })
		require.NoError(t, err)
		assert.Equal(t, "a.md\n", string(got))
		assert.True(t, asked, "隔離した env を使う")
	})

	t.Run("env を得られなければ、git を起動せずにエラーを返す", func(t *testing.T) {
		t.Parallel()
		boom := errors.New("boom")
		cmd := exec.CommandContext(t.Context(), "git", "ls-files")
		_, err := gitOutput(cmd, t.TempDir(), func() ([]string, error) { return nil, boom })
		assert.Nil(t, cmd.Process, "git を起動しない")
		require.ErrorIs(t, err, boom)
	})
}

func Test_splitNUL(t *testing.T) {
	t.Parallel()

	t.Run("NUL で分け、空の要素を捨てる", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, []string{"a", "b c"}, splitNUL("a\x00b c\x00\x00"))
	})

	t.Run("空なら nil", func(t *testing.T) {
		t.Parallel()
		assert.Nil(t, splitNUL(""))
	})
}
