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

	"scripts/lib/lintreport"
	"scripts/lib/testenv"
	"scripts/lib/xerrors"
)

// wantPlan は、計画文書のディレクトリの正式な名前。subject の planDir から作らず、ここで独立に書きます。
const wantPlan = "v1.0" + "-plan"

const ref = "docs/" + wantPlan + "/README.md"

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

func Test_runMain(t *testing.T) {
	t.Parallel()

	t.Run("参照が無ければ 0", func(t *testing.T) {
		t.Parallel()
		root, tracked := buildTree(t, map[string]string{"a.md": "a\n"})
		assert.Equal(t, 0, runMain([]string{"-root", root}, &bytes.Buffer{}, fixedSources(tracked, nil)))
	})

	t.Run("違反があれば 1", func(t *testing.T) {
		t.Parallel()
		root, tracked := buildTree(t, map[string]string{"a.md": ref + "\n"})
		assert.Equal(t, 1, runMain([]string{"-root", root}, &bytes.Buffer{}, fixedSources(tracked, []string{"a.md:1"})))
	})

	t.Run("対象が無ければ 2", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, 2, runMain([]string{"-root", t.TempDir()}, &bytes.Buffer{}, fixedSources(nil, nil)))
	})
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
			"docs/" + wantPlan + "/x.md": ref + "\n",
			".github/release/v0.1.0.md":  ref + "\n",
			"a.md":                       "a\n",
		})
		var out bytes.Buffer
		require.NoError(t, run([]string{"-root", root}, &out, fixedSources(tracked, nil)))
		assert.Contains(t, out.String(), "1 ファイル")
	})

	t.Run("doc-pair の宣言の参照は見ず、同じディレクトリのほかのファイルの参照は違反になる", func(t *testing.T) {
		t.Parallel()
		root, tracked := buildTree(t, map[string]string{
			".agents/doc-pair/doc-pair.toml": ref + "\n",
			".agents/doc-pair/other.toml":    ref + "\n",
		})
		var out bytes.Buffer
		err := run([]string{"-root", root}, &out, fixedSources(tracked, []string{".agents/doc-pair/other.toml:1"}))
		require.ErrorIs(t, err, errViolations)
		got := out.String()
		assert.True(t, strings.HasPrefix(got, "❌ plan-ref-lint: 1 件の違反\n"), got)
		assert.Contains(t, got, "  .agents/doc-pair/other.toml\n    :1  ")
		assert.NotContains(t, got, "doc-pair.toml")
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
		root, tracked := buildTree(t, map[string]string{"docs/" + wantPlan + "/x.md": "x\n"})
		err := run([]string{"-root", root}, &bytes.Buffer{}, fixedSources(append(tracked, "gone.md"), nil))
		require.ErrorIs(t, err, errNoTargets)
	})

	t.Run("追跡ファイルが0件なら errNoTargets", func(t *testing.T) {
		t.Parallel()
		require.ErrorIs(t, run([]string{"-root", t.TempDir()}, &bytes.Buffer{}, fixedSources(nil, nil)), errNoTargets)
	})

	t.Run("計画文書の正式な名前への参照を残存ファイルから検出する", func(t *testing.T) {
		t.Parallel()
		root, tracked := buildTree(t, map[string]string{"a.md": "see docs/v1.0" + "-plan/README.md\n"})
		var out bytes.Buffer
		err := run([]string{"-root", root}, &out, fixedSources(tracked, []string{"a.md:1"}))
		require.ErrorIs(t, err, errViolations)
		assert.Contains(t, out.String(), "  a.md\n    :1  ")
	})

	t.Run("追跡の一覧が逆順でも、違反をファイルの名前の順に出す", func(t *testing.T) {
		t.Parallel()
		root, tracked := buildTree(t, map[string]string{"a.md": ref + "\n", "b.md": ref + "\n", "c.md": ref + "\n"})
		reversed := []string{tracked[2], tracked[1], tracked[0]}
		var out bytes.Buffer
		err := run([]string{"-root", root}, &out, fixedSources(reversed, []string{"c.md:1", "b.md:1", "a.md:1"}))
		require.ErrorIs(t, err, errViolations)
		got := out.String()
		a, b, c := strings.Index(got, "  a.md\n"), strings.Index(got, "  b.md\n"), strings.Index(got, "  c.md\n")
		require.NotEqual(t, -1, a, got)
		assert.Less(t, a, b, got)
		assert.Less(t, b, c, got)
	})

	t.Run("通常のファイルを読めなければ、正常なファイルが在っても errUnreadable でそのパスを名指す", func(t *testing.T) {
		t.Parallel()
		testenv.RequireNonRoot(t, "root はファイルの権限を無視する")
		root, tracked := buildTree(t, map[string]string{"ok.md": "a\n", "locked.md": ref + "\n"})
		require.NoError(t, os.Chmod(filepath.Join(root, "locked.md"), 0o000))
		err := run([]string{"-root", root}, &bytes.Buffer{}, fixedSources(tracked, []string{"locked.md:1"}))
		require.ErrorIs(t, err, errUnreadable)
		assert.Contains(t, err.Error(), "locked.md")
	})

	t.Run("親ディレクトリを探索できない追跡ファイルは、正常なファイルが在っても errUnreadable でそのパスを名指す", func(t *testing.T) {
		t.Parallel()
		testenv.RequireNonRoot(t, "root はディレクトリの権限を無視する")
		root, tracked := buildTree(t, map[string]string{"ok.md": "a\n", "closed/x.md": ref + "\n"})
		dir := filepath.Join(root, "closed")
		require.NoError(t, os.Chmod(dir, 0o000))
		t.Cleanup(func() { _ = os.Chmod(dir, 0o750) })
		err := run([]string{"-root", root}, &bytes.Buffer{}, fixedSources(tracked, []string{"closed/x.md:1"}))
		require.ErrorIs(t, err, errUnreadable)
		assert.Contains(t, err.Error(), "closed/x.md")
	})

	t.Run("読んだ経路が0件で git grep にだけ位置が在れば errCountMismatch", func(t *testing.T) {
		t.Parallel()
		root, tracked := buildTree(t, map[string]string{"a.md": "a\n"})
		err := run([]string{"-root", root}, &bytes.Buffer{}, fixedSources(tracked, []string{"a.md:1"}))
		require.ErrorIs(t, err, errCountMismatch)
		assert.Contains(t, err.Error(), `git grep にだけ在る ["a.md:1"]`)
	})

	t.Run("件数が同じで位置が違えば、両側を名指して errCountMismatch", func(t *testing.T) {
		t.Parallel()
		root, tracked := buildTree(t, map[string]string{"a.md": ref + "\n"})
		err := run([]string{"-root", root}, &bytes.Buffer{}, fixedSources(tracked, []string{"a.md:2"}))
		require.ErrorIs(t, err, errCountMismatch)
		assert.Contains(t, err.Error(), `読んだ経路にだけ在る ["a.md:1"]`)
		assert.Contains(t, err.Error(), `git grep にだけ在る ["a.md:2"]`)
	})

	t.Run("symlink の追跡ファイルは errUnreadable", func(t *testing.T) {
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

	t.Run("実物の git の2つの経路は、CRLF・末尾の改行なし・NUL を含む行と、リリースノートと doc-pair の宣言の除外で一致する", func(t *testing.T) {
		t.Parallel()
		root := gitRepo(t, map[string]string{
			"a.md":                           "a\r\n" + ref + "\r\n",
			"b.bin":                          "\x00x\n" + ref,
			"日本語.md":                         "x\n",
			"docs/" + wantPlan + "/x.md":     ref + "\n",
			".github/release/v0.1.0.md":      ref + "\n",
			".github/release/README.md":      ref + "\n",
			".github/release/x/v1.md":        ref + "\n",
			".github/release/v1.txt":         ref + "\n",
			".agents/doc-pair/doc-pair.toml": ref + "\n",
			".agents/doc-pair/other.toml":    ref + "\n",
		})
		var out bytes.Buffer
		require.ErrorIs(t, run([]string{"-root", root}, &out, realSources(root)), errViolations)
		got := out.String()
		assert.True(t, strings.HasPrefix(got, "❌ plan-ref-lint: 6 件の違反\n"), got)
		assert.Contains(t, got, "  .agents/doc-pair/other.toml\n")
		assert.NotContains(t, got, "doc-pair.toml")
		assert.Contains(t, got, "  .github/release/README.md\n")
		assert.Contains(t, got, "  .github/release/v1.txt\n")
		assert.Contains(t, got, "  .github/release/x/v1.md\n")
		assert.NotContains(t, got, "v0.1.0.md")
	})

	t.Run("-root にサブディレクトリを渡せば、参照が在っても errNotTopLevel", func(t *testing.T) {
		t.Parallel()
		root := gitRepo(t, map[string]string{"a.md": ref + "\n", "sub/b.md": "b\n"})
		err := run([]string{"-root", filepath.Join(root, "sub")}, &bytes.Buffer{}, realSources(root))
		require.ErrorIs(t, err, errNotTopLevel)
	})

	t.Run("-root が symlink の後ろの .. でサブディレクトリを指せば、字面が最上位でも errNotTopLevel", func(t *testing.T) {
		t.Parallel()
		root := gitRepo(t, map[string]string{"a.md": ref + "\n", "sub/deep/b.md": "b\n"})
		require.NoError(t, os.Symlink(filepath.Join(root, "sub", "deep"), filepath.Join(root, "link")))
		arg := root + string(filepath.Separator) + "link" + string(filepath.Separator) + ".."
		err := run([]string{"-root", arg}, &bytes.Buffer{}, realSources(root))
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

	for _, c := range []struct {
		name string
		path string
		want bool
	}{
		{"計画文書のディレクトリの下は外す", "docs/" + wantPlan + "/a.md", true},
		{"リリースノートは外す", ".github/release/v0.1.0.md", true},
		{"v と .md の間が空のリリースノートも外す", ".github/release/v.md", true},
		{"リリースの直下でも v で始まらないものは見る", ".github/release/README.md", false},
		{"リリースの直下でも .md で終わらないものは見る", ".github/release/v0.1.0.txt", false},
		{"リリースの下のディレクトリの中は見る", ".github/release/x/v0.1.0.md", false},
		{"リリースのディレクトリと名前が前方で重なるファイルは見る", ".github/release.md", false},
		{"計画文書と名前が前方で重なるファイルは見る", "docs/" + wantPlan + ".md", false},
		{"別のディレクトリの下の同名のディレクトリは見る", "docs/adr/" + wantPlan + "/x", false},
		{"関係の無いパスは見る", ".github/workflows/x.yaml", false},
		{"計画文書のパスを途中に含むだけのものは見る", "x/docs/" + wantPlan + "/a.md", false},
		{"doc-pair の宣言は外す", ".agents/doc-pair/doc-pair.toml", true},
		{"doc-pair の宣言と名前が前方で重なるファイルは見る", ".agents/doc-pair/doc-pair.toml.bak", false},
		{"doc-pair の宣言と同じディレクトリのほかのファイルは見る", ".agents/doc-pair/other.toml", false},
		{"doc-pair の宣言のパスを途中に含むだけのものは見る", "x/.agents/doc-pair/doc-pair.toml", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, c.want, isExcluded(c.path))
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
		got := scan("a.md", []byte("x\n"+ref+"\ny\n`"+wantPlan+"`\n"))
		require.Len(t, got, 2)
		assert.Equal(t, []int{2, 4}, []int{got[0].Line, got[1].Line})
		assert.Equal(t, "a.md", got[0].File)
	})

	t.Run("末尾に改行の無い最後の行も見る", func(t *testing.T) {
		t.Parallel()
		got := scan("a.md", []byte("x\n"+wantPlan))
		require.Len(t, got, 1)
		assert.Equal(t, 2, got[0].Line)
	})

	t.Run("CR は行を区切らない", func(t *testing.T) {
		t.Parallel()
		got := scan("a.md", []byte("x\r"+wantPlan+"\r\n"))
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
			"日本語.md":                       "x\n" + ref + "\n",
			"docs/" + wantPlan + "/x.md":   ref + "\n",
			".github/release/v0.1.0.md":    ref + "\n",
			".github/release/README.md":    ref + "\n",
			".github/release/x/v1.md":      ref + "\n",
			".github/release/v1.txt":       ref + "\n",
			"docs/adr/" + wantPlan + ".md": ref + "\n",
		})
		require.NoError(t, os.WriteFile(filepath.Join(root, "untracked.md"), []byte(ref+"\n"), 0o600))
		got, err := gitGrep(root, isolatedOutside(root))
		require.NoError(t, err)
		sort.Strings(got)
		assert.Equal(t, []string{".github/release/README.md:1", ".github/release/v1.txt:1", ".github/release/x/v1.md:1", "docs/adr/" + wantPlan + ".md:1", "日本語.md:2"}, got)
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

func Test_resolveTopLevel(t *testing.T) {
	t.Parallel()

	t.Run("最上位と同じなら、最上位のパスを返す", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		got, err := resolveTopLevel(dir, sameDir)
		require.NoError(t, err)
		assert.Equal(t, dir, got)
	})

	t.Run("symlink の -root でも同じディレクトリなら、git の返した最上位を返す", func(t *testing.T) {
		t.Parallel()
		target := t.TempDir()
		link := filepath.Join(t.TempDir(), "link")
		require.NoError(t, os.Symlink(target, link))
		got, err := resolveTopLevel(link, func(string) (string, error) { return target, nil })
		require.NoError(t, err)
		assert.Equal(t, target, got)
	})

	t.Run("最上位と食い違えば errNotTopLevel", func(t *testing.T) {
		t.Parallel()
		top := t.TempDir()
		sub := filepath.Join(top, "sub")
		require.NoError(t, os.Mkdir(sub, 0o750))
		_, err := resolveTopLevel(sub, func(string) (string, error) { return top, nil })
		require.ErrorIs(t, err, errNotTopLevel)
	})

	t.Run("symlink の後ろの .. を字面で消さず、指す先の親で照合する", func(t *testing.T) {
		t.Parallel()
		top := t.TempDir()
		deep := filepath.Join(top, "sub", "deep")
		require.NoError(t, os.MkdirAll(deep, 0o750))
		require.NoError(t, os.Symlink(deep, filepath.Join(top, "link")))
		arg := top + string(filepath.Separator) + "link" + string(filepath.Separator) + ".."
		_, err := resolveTopLevel(arg, func(string) (string, error) { return top, nil })
		require.ErrorIs(t, err, errNotTopLevel)
	})

	t.Run("最上位を得られなければ errUnreadable", func(t *testing.T) {
		t.Parallel()
		_, err := resolveTopLevel(t.TempDir(), func(string) (string, error) { return "", errors.New("boom") })
		require.ErrorIs(t, err, errUnreadable)
	})

	t.Run("git の返した最上位が無ければ errUnreadable", func(t *testing.T) {
		t.Parallel()
		gone := filepath.Join(t.TempDir(), "gone")
		_, err := resolveTopLevel(t.TempDir(), func(string) (string, error) { return gone, nil })
		require.ErrorIs(t, err, errUnreadable)
	})

	t.Run("-root が無ければ errUnreadable", func(t *testing.T) {
		t.Parallel()
		top := t.TempDir()
		_, err := resolveTopLevel(filepath.Join(top, "gone"), func(string) (string, error) { return top, nil })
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

// exitWith は、終了コード code で終わったプロセスの *exec.ExitError を返します。
func exitWith(t *testing.T, code string) error {
	t.Helper()
	err := exec.CommandContext(t.Context(), "sh", "-c", "exit "+code).Run()
	var exit *exec.ExitError
	require.ErrorAs(t, err, &exit)
	return err
}

func Test_grepPositions(t *testing.T) {
	t.Parallel()

	t.Run("記録ごとに <パス>:<行> を返し、内容の NUL を区切りと取り違えない", func(t *testing.T) {
		t.Parallel()
		got, err := grepPositions([]byte("a.md\x001\x00x\nb/c.md\x0012\x00y\x00z\n"), nil)
		require.NoError(t, err)
		assert.Equal(t, []string{"a.md:1", "b/c.md:12"}, got)
	})

	t.Run("終了コード 1 で出力が空なら、一致なしとして空を返す", func(t *testing.T) {
		t.Parallel()
		got, err := grepPositions(nil, exitWith(t, "1"))
		require.NoError(t, err)
		assert.Empty(t, got)
	})

	t.Run("終了コード 1 でも出力が在れば、一致なしにせず失敗を返す", func(t *testing.T) {
		t.Parallel()
		_, err := grepPositions([]byte("a.md\x001\x00x\n"), exitWith(t, "1"))
		var exit *exec.ExitError
		require.ErrorAs(t, err, &exit)
	})

	t.Run("終了コード 1 以外の失敗はそのまま返す", func(t *testing.T) {
		t.Parallel()
		_, err := grepPositions(nil, exitWith(t, "128"))
		var exit *exec.ExitError
		require.ErrorAs(t, err, &exit)
		assert.Equal(t, 128, exit.ExitCode())
	})

	t.Run("区切りの欠けた記録は errUnreadable", func(t *testing.T) {
		t.Parallel()
		_, err := grepPositions([]byte("a.md\x001\x00x\nbroken\n"), nil)
		require.ErrorIs(t, err, errUnreadable)
		assert.Contains(t, err.Error(), "broken")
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
