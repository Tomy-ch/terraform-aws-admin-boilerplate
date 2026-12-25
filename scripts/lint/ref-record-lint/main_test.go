package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"scripts/lib/lintreport"
	"scripts/lib/mdscan"
	"scripts/lib/testenv"
	"scripts/lib/xerrors"
)

const validSection = `## Official implementation reference (ADR-0206 決定7・8)

Reference date: 2026-11-19 (一部は 2026-11-20), AWS Provider v6.70.0 の文書

- 参照した一次資料: 文書

Adopted findings:

- 知見 A
` + "  続きの行\n" + `
Findings not adopted and reasons:

- 知見 B: 理由
`

func readmeWith(sectionBody string) string {
	return "# x\n\n## 責務\n\n本文\n\n" + sectionBody + "\n## 公式推奨からの逸脱\n\n無い。\n"
}

// buildTree は、root の下に files を書き、追跡ファイルの一覧（files のキー）を返す。
func buildTree(t *testing.T, files map[string]string) (string, []string) {
	t.Helper()
	root := t.TempDir()
	var tracked []string
	for name, body := range files {
		path := filepath.Join(root, filepath.FromSlash(name))
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o750))
		require.NoError(t, os.WriteFile(path, []byte(body), 0o600))
		tracked = append(tracked, name)
	}
	return root, tracked
}

func validTree() map[string]string {
	return map[string]string{
		"usecases/a/README.md": readmeWith(validSection),
		"usecases/b/README.md": readmeWith(validSection),
		"modules/m/README.md":  readmeWith(validSection),
	}
}

func fixedLister(names []string, err error) listFunc {
	return func(string) ([]string, error) { return names, err }
}

func lineOf(t *testing.T, body, sub string) string {
	t.Helper()
	i := strings.Index(body, sub)
	require.NotEqual(t, -1, i, sub)
	return strconv.Itoa(strings.Count(body[:i], "\n") + 1)
}

func lines(body string) []scanLine {
	return scanReadme([]byte(body)).lines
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
		"root 無し": {errNoRoot, 2},
		"対象 0件":   {errNoTargets, 2},
		"件数の食い違い": {errCountMismatch, 2},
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

	t.Run("すべての対象が記録を持てば成功し、root ごとの件数を出す", func(t *testing.T) {
		t.Parallel()
		root, tracked := buildTree(t, validTree())
		var out bytes.Buffer
		require.NoError(t, run([]string{"-root", root}, &out, fixedLister(tracked, nil)))
		assert.Contains(t, out.String(), "usecases 2 件 / modules 1 件の README")
	})

	t.Run("追従レビューの退化した行は、どれも errViolations にする", func(t *testing.T) {
		t.Parallel()
		for name, line := range map[string]string{
			"空":      "Follow-up review:",
			"数でない件数": strings.Replace(validFollowup, "items 3", "items x", 1),
			"桁あふれ":   strings.Replace(validFollowup, "items 3", "items 99999999999", 1),
			"対象0件":   "Follow-up review: 2026-12-01 (trigger: 年1回; scope: 全項目; versions read: Provider 7.1.0): items 0; no difference 0; deviation declared 0; difference 0; unjudged 0",
			"空の欄":    strings.Replace(validFollowup, "trigger: 年1回", "trigger:  ", 1),
		} {
			files := validTree()
			files["usecases/a/README.md"] = readmeWith(validSection + "\n" + line + "\n")
			root, tracked := buildTree(t, files)
			var out bytes.Buffer
			require.ErrorIs(t, run([]string{"-root", root}, &out, fixedLister(tracked, nil)), errViolations, name)
		}
	})

	t.Run("違反があれば errViolations で、件数とファイルと行をファイルの順に出す", func(t *testing.T) {
		t.Parallel()
		files := validTree()
		files["usecases/b/README.md"] = readmeWith(strings.Replace(validSection, "- 知見 B: 理由", "- 知見 B", 1))
		files["modules/m/README.md"] = readmeWith(strings.Replace(validSection, "Reference date: 2026-11-19", "Reference date: 2026-13-19", 1))
		root, tracked := buildTree(t, files)
		var out bytes.Buffer
		err := run([]string{"-root", root}, &out, fixedLister(tracked, nil))
		require.ErrorIs(t, err, errViolations)
		got := out.String()
		assert.True(t, strings.HasPrefix(got, "❌ ref-record-lint: 2 件の違反\n"), got)
		modules := strings.Index(got, "  modules/m/README.md\n    :"+lineOf(t, files["modules/m/README.md"], "Reference date: ")+"  ")
		usecases := strings.Index(got, "  usecases/b/README.md\n    :"+lineOf(t, files["usecases/b/README.md"], "- 知見 B")+"  ")
		require.NotEqual(t, -1, modules, got)
		require.NotEqual(t, -1, usecases, got)
		assert.Less(t, modules, usecases, "ファイルの名前の順に出す")
	})

	t.Run("README が無い対象は違反になる", func(t *testing.T) {
		t.Parallel()
		files := validTree()
		delete(files, "usecases/b/README.md")
		files["usecases/b/main.tf"] = ""
		root, tracked := buildTree(t, files)
		var out bytes.Buffer
		require.ErrorIs(t, run([]string{"-root", root}, &out, fixedLister(tracked, nil)), errViolations)
		assert.Contains(t, out.String(), "README.md がありません")
	})

	t.Run("片方の root が無ければ errNoRoot", func(t *testing.T) {
		t.Parallel()
		files := validTree()
		delete(files, "modules/m/README.md")
		root, tracked := buildTree(t, files)
		require.ErrorIs(t, run([]string{"-root", root}, &bytes.Buffer{}, fixedLister(tracked, nil)), errNoRoot)
	})

	t.Run("片方の root の対象が0件なら errNoTargets", func(t *testing.T) {
		t.Parallel()
		files := validTree()
		delete(files, "modules/m/README.md")
		root, tracked := buildTree(t, files)
		require.NoError(t, os.Mkdir(filepath.Join(root, "modules"), 0o750))
		require.ErrorIs(t, run([]string{"-root", root}, &bytes.Buffer{}, fixedLister(tracked, nil)), errNoTargets)
	})

	t.Run("追跡ファイルの集合と食い違えば errCountMismatch", func(t *testing.T) {
		t.Parallel()
		root, tracked := buildTree(t, validTree())
		require.NoError(t, os.Mkdir(filepath.Join(root, "usecases", "untracked"), 0o750))
		err := run([]string{"-root", root}, &bytes.Buffer{}, fixedLister(tracked, nil))
		require.ErrorIs(t, err, errCountMismatch)
		assert.Contains(t, err.Error(), "untracked")
	})

	t.Run("追跡にだけ在る対象があれば errCountMismatch で名指す", func(t *testing.T) {
		t.Parallel()
		root, tracked := buildTree(t, validTree())
		err := run([]string{"-root", root}, &bytes.Buffer{}, fixedLister(append(tracked, "usecases/ghost/README.md"), nil))
		require.ErrorIs(t, err, errCountMismatch)
		assert.Contains(t, err.Error(), `追跡にだけ在る ["ghost"]`)
	})

	t.Run("追跡ファイルの一覧を得られなければ errUnreadable", func(t *testing.T) {
		t.Parallel()
		root, _ := buildTree(t, validTree())
		require.ErrorIs(t, run([]string{"-root", root}, &bytes.Buffer{}, fixedLister(nil, errors.New("boom"))), errUnreadable)
	})

	t.Run("追跡ファイルが0件なら、対象が在っても errCountMismatch", func(t *testing.T) {
		t.Parallel()
		root, _ := buildTree(t, validTree())
		require.ErrorIs(t, run([]string{"-root", root}, &bytes.Buffer{}, fixedLister(nil, nil)), errCountMismatch)
	})

	t.Run("README が読めない形なら errUnreadable", func(t *testing.T) {
		t.Parallel()
		files := validTree()
		delete(files, "usecases/b/README.md")
		files["usecases/b/real.md"] = readmeWith(validSection)
		root, tracked := buildTree(t, files)
		require.NoError(t, os.Symlink("real.md", filepath.Join(root, "usecases", "b", "README.md")))
		require.ErrorIs(t, run([]string{"-root", root}, &bytes.Buffer{}, fixedLister(tracked, nil)), errUnreadable)
	})

	for name, args := range map[string][]string{
		"未知のフラグは errUsage": {"-nope"},
		"余分な引数は errUsage":  {"extra"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			require.ErrorIs(t, run(args, &bytes.Buffer{}, fixedLister(nil, nil)), errUsage)
		})
	}
}

func Test_gitFiles(t *testing.T) {
	t.Parallel()

	t.Run("追跡ファイルを、非 ASCII の名前も引用せずに返す", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		git := func(args ...string) {
			t.Helper()
			cmd := exec.CommandContext(t.Context(), "git", args...)
			cmd.Dir = dir
			out, err := cmd.CombinedOutput()
			require.NoError(t, err, string(out))
		}
		git("init", "-q")
		for _, name := range []string{"a.md", "日本語.md", "untracked.md"} {
			require.NoError(t, os.WriteFile(filepath.Join(dir, name), nil, 0o600))
		}
		git("add", "a.md", "日本語.md")
		var asked bool
		got, err := gitFiles(dir, func() ([]string, error) { asked = true; return gitEnv() })
		require.NoError(t, err)
		assert.Equal(t, []string{"a.md", "日本語.md"}, got)
		assert.True(t, asked, "隔離した env を使う")
	})

	t.Run("env を得られなければ、git を起動せずにエラーを返す", func(t *testing.T) {
		t.Parallel()
		boom := errors.New("boom")
		_, err := gitFiles(t.TempDir(), func() ([]string, error) { return nil, boom })
		require.ErrorIs(t, err, boom)
	})

	t.Run("リポジトリでなければ、git の失敗を返す", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		_, err := gitFiles(dir, func() ([]string, error) {
			env, err := gitEnv()
			return append(env, "GIT_CEILING_DIRECTORIES="+filepath.Dir(dir)), err
		})
		var exit *exec.ExitError
		require.ErrorAs(t, err, &exit, "git を起動し、git が失敗した")
	})
}

func Test_splitNUL(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		in   string
		want []string
	}{
		"空":        {"", nil},
		"末尾の NUL":  {"a\x00b c\x00", []string{"a", "b c"}},
		"連続した NUL": {"a\x00\x00b", []string{"a", "b"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, c.want, splitNUL(c.in))
		})
	}
}

func Test_listTargets(t *testing.T) {
	t.Parallel()

	t.Run("直下のディレクトリを昇順で返す", func(t *testing.T) {
		t.Parallel()
		root, _ := buildTree(t, map[string]string{"usecases/b/x": "", "usecases/a/x": ""})
		got, err := listTargets(root, "usecases")
		require.NoError(t, err)
		assert.Equal(t, []string{"a", "b"}, got)
	})

	t.Run("root が無ければ errNoRoot", func(t *testing.T) {
		t.Parallel()
		_, err := listTargets(t.TempDir(), "usecases")
		require.ErrorIs(t, err, errNoRoot)
	})

	t.Run("root が空なら errNoTargets", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		require.NoError(t, os.Mkdir(filepath.Join(root, "usecases"), 0o750))
		_, err := listTargets(root, "usecases")
		require.ErrorIs(t, err, errNoTargets)
	})

	t.Run("root がディレクトリでなければ errUnreadable", func(t *testing.T) {
		t.Parallel()
		root, _ := buildTree(t, map[string]string{"usecases": ""})
		_, err := listTargets(root, "usecases")
		require.ErrorIs(t, err, errUnreadable)
	})

	t.Run("直下の通常のファイルは errUnreadable", func(t *testing.T) {
		t.Parallel()
		root, _ := buildTree(t, map[string]string{"usecases/a/x": "", "usecases/README.md": ""})
		_, err := listTargets(root, "usecases")
		require.ErrorIs(t, err, errUnreadable)
	})

	t.Run("直下の symlink は、ディレクトリを指していても errUnreadable", func(t *testing.T) {
		t.Parallel()
		root, _ := buildTree(t, map[string]string{"usecases/a/x": ""})
		require.NoError(t, os.Symlink("a", filepath.Join(root, "usecases", "link")))
		_, err := listTargets(root, "usecases")
		require.ErrorIs(t, err, errUnreadable)
	})
}

func Test_trackedTargets(t *testing.T) {
	t.Parallel()

	t.Run("直下のディレクトリの名前を昇順で返し、直下のファイルと接頭辞が一致するだけの root を数えない", func(t *testing.T) {
		t.Parallel()
		got := trackedTargets([]string{
			"usecases/b/README.md",
			"usecases/a/tests/x.tftest.hcl",
			"usecases/a/main.tf",
			"usecases/top.md",
			"modules/m/README.md",
			"usecasesx/c/README.md",
		}, "usecases")
		assert.Equal(t, []string{"a", "b"}, got)
	})

	t.Run("追跡ファイルが無ければ空", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, trackedTargets(nil, "usecases"))
	})
}

func Test_compareSets(t *testing.T) {
	t.Parallel()

	t.Run("一致すれば nil", func(t *testing.T) {
		t.Parallel()
		require.NoError(t, compareSets("usecases", []string{"a", "b"}, []string{"a", "b"}))
	})

	for name, c := range map[string]struct {
		dirs, tracked []string
		want          string
	}{
		"ディレクトリにだけ在る": {[]string{"a", "b"}, []string{"a"}, `ディレクトリにだけ在る ["b"]、追跡にだけ在る []`},
		"追跡にだけ在る":     {[]string{"a"}, []string{"a", "c"}, `ディレクトリにだけ在る []、追跡にだけ在る ["c"]`},
		"追跡が0件":       {[]string{"a"}, nil, `ディレクトリにだけ在る ["a"]、追跡にだけ在る []`},
		"件数が同じで名前が違う": {[]string{"a", "b"}, []string{"a", "c"}, `ディレクトリにだけ在る ["b"]、追跡にだけ在る ["c"]`},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			err := compareSets("usecases", c.dirs, c.tracked)
			require.ErrorIs(t, err, errCountMismatch)
			assert.Contains(t, err.Error(), c.want)
		})
	}
}

func Test_difference(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		a, b []string
		want []string
	}{
		"a にだけ在るものを a の順で返す": {[]string{"a", "b", "c"}, []string{"b"}, []string{"a", "c"}},
		"同じなら nil":   {[]string{"a"}, []string{"a"}, nil},
		"a が空なら nil": {nil, []string{"a"}, nil},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, c.want, difference(c.a, c.b))
		})
	}
}

func Test_checkTarget(t *testing.T) {
	t.Parallel()

	t.Run("通る README は違反なし", func(t *testing.T) {
		t.Parallel()
		root, _ := buildTree(t, map[string]string{"usecases/a/README.md": readmeWith(validSection)})
		got, err := checkTarget(root, "usecases/a/README.md")
		require.NoError(t, err)
		assert.Empty(t, got)
	})

	t.Run("README が無ければ1行目の違反", func(t *testing.T) {
		t.Parallel()
		got, err := checkTarget(t.TempDir(), "usecases/a/README.md")
		require.NoError(t, err)
		require.Len(t, got, 1)
		assert.Equal(t, lintreport.Finding{File: "usecases/a/README.md", Line: 1, Message: "README.md がありません"}, got[0])
	})

	t.Run("README がディレクトリなら errUnreadable", func(t *testing.T) {
		t.Parallel()
		root, _ := buildTree(t, map[string]string{"usecases/a/README.md/x": ""})
		_, err := checkTarget(root, "usecases/a/README.md")
		require.ErrorIs(t, err, errUnreadable)
	})

	t.Run("README を Lstat できなければ errUnreadable", func(t *testing.T) {
		t.Parallel()
		testenv.RequireNonRoot(t, "root はディレクトリの権限を無視する")
		root, _ := buildTree(t, map[string]string{"usecases/a/README.md": readmeWith(validSection)})
		dir := filepath.Join(root, "usecases", "a")
		require.NoError(t, os.Chmod(dir, 0o000))
		t.Cleanup(func() { _ = os.Chmod(dir, 0o750) })
		_, err := checkTarget(root, "usecases/a/README.md")
		require.ErrorIs(t, err, errUnreadable)
	})

	t.Run("README を読めなければ errUnreadable", func(t *testing.T) {
		t.Parallel()
		testenv.RequireNonRoot(t, "root はファイルの権限を無視する")
		root, _ := buildTree(t, map[string]string{"usecases/a/README.md": readmeWith(validSection)})
		require.NoError(t, os.Chmod(filepath.Join(root, "usecases", "a", "README.md"), 0o000))
		_, err := checkTarget(root, "usecases/a/README.md")
		require.ErrorIs(t, err, errUnreadable)
	})

	t.Run("見出しの数が食い違えば errCountMismatch を伝える", func(t *testing.T) {
		t.Parallel()
		root, _ := buildTree(t, map[string]string{"usecases/a/README.md": "```\n" + heading + "\n```\n"})
		_, err := checkTarget(root, "usecases/a/README.md")
		require.ErrorIs(t, err, errCountMismatch)
	})
}

func Test_checkReadme(t *testing.T) {
	t.Parallel()

	t.Run("通る README は違反なし", func(t *testing.T) {
		t.Parallel()
		got, err := checkReadme("R.md", []byte(readmeWith(validSection)))
		require.NoError(t, err)
		assert.Empty(t, got)
	})

	t.Run("見出しが無ければ1行目の違反", func(t *testing.T) {
		t.Parallel()
		got, err := checkReadme("R.md", []byte("# x\n\n本文\n"))
		require.NoError(t, err)
		require.Len(t, got, 1)
		assert.Equal(t, 1, got[0].Line)
		assert.Contains(t, got[0].Message, "見出しがありません")
	})

	t.Run("旧い日本語の札だけの節は、見出しが無い違反", func(t *testing.T) {
		t.Parallel()
		old := "# x\n\n## 公式実装の参照\n\n参照日: 2026-11-19、AWS Provider v6.70.0 の文書\n\n採用した知見:\n\n- 知見 A\n\n採用しなかった知見と理由:\n\n- 知見 B: 理由\n"
		got, err := checkReadme("R.md", []byte(old))
		require.NoError(t, err)
		require.Len(t, got, 1)
		assert.Equal(t, 1, got[0].Line)
		assert.Contains(t, got[0].Message, "見出しがありません")
	})

	t.Run("見出しが2つなら2つ目の行の違反", func(t *testing.T) {
		t.Parallel()
		got, err := checkReadme("R.md", []byte(validSection+"\n"+validSection))
		require.NoError(t, err)
		require.Len(t, got, 1)
		assert.Equal(t, strings.Count(validSection, "\n")+2, got[0].Line)
		assert.Contains(t, got[0].Message, "2 件")
	})

	t.Run("フェンスの中にだけ見出しがあれば errCountMismatch", func(t *testing.T) {
		t.Parallel()
		_, err := checkReadme("R.md", []byte("# x\n\n```md\n"+validSection+"```\n"))
		require.ErrorIs(t, err, errCountMismatch)
	})

	t.Run("フェンスの外の見出しに加えてフェンスの中にもあれば errCountMismatch", func(t *testing.T) {
		t.Parallel()
		_, err := checkReadme("R.md", []byte(readmeWith(validSection)+"\n````\n"+heading+"\n````\n"))
		require.ErrorIs(t, err, errCountMismatch)
	})

	t.Run("コメントの中にだけ節があれば、その行と理由を名指して errCountMismatch", func(t *testing.T) {
		t.Parallel()
		body := readmeWith("<!--\n" + validSection + "-->\n")
		_, err := checkReadme("R.md", []byte(body))
		require.ErrorIs(t, err, errCountMismatch)
		assert.Contains(t, err.Error(), "読まなかった行: "+lineOf(t, body, heading)+" 行目（HTML コメント）")
	})

	t.Run("フェンスの中の見出しは、その行と理由を名指す", func(t *testing.T) {
		t.Parallel()
		_, err := checkReadme("R.md", []byte("# x\n```\n"+heading+"\n```\n"))
		require.ErrorIs(t, err, errCountMismatch)
		assert.Contains(t, err.Error(), "読まなかった行: 3 行目（フェンス）")
	})

	t.Run("フェンスの中の閉じない開きは、後ろの見出しを隠さない", func(t *testing.T) {
		t.Parallel()
		got, err := checkReadme("R.md", []byte("# x\n\n```html\n<!-- 例\n```\n\n"+readmeWith(validSection)))
		require.NoError(t, err)
		assert.Empty(t, got)
	})

	t.Run("コメントの中のフェンスの区切りは、後ろの見出しを隠さない", func(t *testing.T) {
		t.Parallel()
		got, err := checkReadme("R.md", []byte("# x\n\n<!--\n```\n-->\n\n"+readmeWith(validSection)))
		require.NoError(t, err)
		assert.Empty(t, got)
	})

	t.Run("行頭がコメントの行は見出しとして数えない", func(t *testing.T) {
		t.Parallel()
		got, err := checkReadme("R.md", []byte(readmeWith(strings.Replace(validSection, heading, "<!-- -->"+heading, 1))))
		require.NoError(t, err)
		require.Len(t, got, 1)
		assert.Contains(t, got[0].Message, "見出しがありません")
	})

	t.Run("コメントだけの項目は、本文が空の項目", func(t *testing.T) {
		t.Parallel()
		body := readmeWith(strings.Replace(validSection, "- 知見 A\n", "- 知見 A\n- <!-- c -->\n", 1))
		got, err := checkReadme("R.md", []byte(body))
		require.NoError(t, err)
		line, err := strconv.Atoi(lineOf(t, body, "- <!-- c -->"))
		require.NoError(t, err)
		assert.Equal(t, []lintreport.Finding{{File: "R.md", Line: line, Message: `"Adopted findings:" の項目の本文が空です`}}, got)
	})

	t.Run("字下げした見出しも、参照記録の見出しとして読む", func(t *testing.T) {
		t.Parallel()
		got, err := checkReadme("R.md", []byte(readmeWith(strings.Replace(validSection, heading, "  "+heading, 1))))
		require.NoError(t, err)
		assert.Empty(t, got)
	})

	t.Run("HTML ブロックの開きと閉じのタグの行は、それぞれの行の違反", func(t *testing.T) {
		t.Parallel()
		body := readmeWith(validSection) + "\n<pre>\nx\n</pre>\n"
		got, err := checkReadme("R.md", []byte(body))
		require.NoError(t, err)
		line, err := strconv.Atoi(lineOf(t, body, "<pre>"))
		require.NoError(t, err)
		assert.Equal(t, []lintreport.Finding{{File: "R.md", Line: line, Message: msgHTMLBlock}, {File: "R.md", Line: line + 2, Message: msgHTMLBlock}}, got)
	})

	t.Run("div と details の閉じのタグで始まる行は、それぞれの行の違反", func(t *testing.T) {
		t.Parallel()
		body := readmeWith(validSection) + "\n<div>\nx\n\n</details>\n"
		got, err := checkReadme("R.md", []byte(body))
		require.NoError(t, err)
		div, err := strconv.Atoi(lineOf(t, body, "<div>"))
		require.NoError(t, err)
		details, err := strconv.Atoi(lineOf(t, body, "</details>"))
		require.NoError(t, err)
		assert.Equal(t, []lintreport.Finding{
			{File: "R.md", Line: div, Message: msgHTMLBlock},
			{File: "R.md", Line: details, Message: msgHTMLBlock},
		}, got)
	})

	t.Run("段落の途中のタグは違反でない", func(t *testing.T) {
		t.Parallel()
		got, err := checkReadme("R.md", []byte(readmeWith(validSection)+"\na <b>x</b>\n"))
		require.NoError(t, err)
		assert.Empty(t, got)
	})

	t.Run("setext 見出しは、下線の行の違反", func(t *testing.T) {
		t.Parallel()
		body := readmeWith(validSection) + "\n本文\n---\n"
		got, err := checkReadme("R.md", []byte(body))
		require.NoError(t, err)
		assert.Equal(t, []lintreport.Finding{{File: "R.md", Line: strings.Count(body, "\n"), Message: msgSetext}}, got)
	})

	t.Run("見出しより前の閉じないコメントは、見出しの行をコメントの理由で名指す errCountMismatch", func(t *testing.T) {
		t.Parallel()
		body := "<!-- 閉じない\n\n" + readmeWith(validSection)
		_, err := checkReadme("R.md", []byte(body))
		require.ErrorIs(t, err, errCountMismatch)
		assert.Contains(t, err.Error(), "読まなかった行: "+lineOf(t, body, heading)+" 行目（HTML コメント）")
	})

	t.Run("閉じないフェンスが節の見出しを飲み込めば、その行をフェンスの理由で名指す errCountMismatch", func(t *testing.T) {
		t.Parallel()
		body := "# x\n\n```\n\n" + validSection
		_, err := checkReadme("R.md", []byte(body))
		require.ErrorIs(t, err, errCountMismatch)
		assert.Contains(t, err.Error(), "読まなかった行: "+lineOf(t, body, heading)+" 行目（フェンス）")
	})

	t.Run("コメントの中の参照日と AWS Provider の version は数えない", func(t *testing.T) {
		t.Parallel()
		date := "Reference date: 2026-11-19 (一部は 2026-11-20), AWS Provider v6.70.0 の文書"
		body := readmeWith(strings.Replace(validSection, date, "<!-- "+date+" -->", 1))
		got, err := checkReadme("R.md", []byte(body))
		require.NoError(t, err)
		msgs := make([]string, 0, len(got))
		for _, f := range got {
			msgs = append(msgs, f.Message)
		}
		assert.ElementsMatch(t, []string{
			`節に "Reference date: YYYY-MM-DD" の行がありません`,
			"節に AWS Provider の version（`AWS Provider v6.70.0` の形）がありません",
		}, msgs)
	})

	t.Run("空のコメントは閉じないコメントではない", func(t *testing.T) {
		t.Parallel()
		got, err := checkReadme("R.md", []byte("<!--> a <!--->\n"+readmeWith(validSection)))
		require.NoError(t, err)
		assert.Empty(t, got)
	})

	t.Run("1行のコメントの中の見出しは数えない", func(t *testing.T) {
		t.Parallel()
		got, err := checkReadme("R.md", []byte("<!-- "+heading+" -->\n"+readmeWith(validSection)))
		require.NoError(t, err)
		assert.Empty(t, got)
	})

	t.Run("コメントの中のラベルと項目は数えない", func(t *testing.T) {
		t.Parallel()
		section := strings.Replace(validSection, "Adopted findings:\n\n- 知見 A\n", "<!--\nAdopted findings:\n\n- 知見 A\n-->\n", 1)
		got, err := checkReadme("R.md", []byte(readmeWith(section)))
		require.NoError(t, err)
		require.Len(t, got, 1)
		assert.Contains(t, got[0].Message, `"Adopted findings:" の行がありません`)
	})

	t.Run("閉じないコメントは、開いた行の違反", func(t *testing.T) {
		t.Parallel()
		body := readmeWith(validSection) + "\n<!-- 閉じない\n"
		got, err := checkReadme("R.md", []byte(body))
		require.NoError(t, err)
		require.Len(t, got, 1)
		assert.Equal(t, strings.Count(body, "\n"), got[0].Line)
		assert.Contains(t, got[0].Message, "HTML コメントが閉じていません")
	})

	t.Run("見出しの語が長ければ見出しとして数えない", func(t *testing.T) {
		t.Parallel()
		got, err := checkReadme("R.md", []byte(readmeWith(strings.Replace(validSection, heading, heading+"s", 1))))
		require.NoError(t, err)
		require.Len(t, got, 1)
		assert.Contains(t, got[0].Message, "見出しがありません")
	})

	t.Run("見出しの後ろの空白とコメントは許す", func(t *testing.T) {
		t.Parallel()
		got, err := checkReadme("R.md", []byte(readmeWith(strings.Replace(validSection, heading+" (ADR-0206 決定7・8)", heading+" <!-- note -->", 1))))
		require.NoError(t, err)
		assert.Empty(t, got)
	})

	t.Run("CRLF の README も、中身が揃えば違反なし", func(t *testing.T) {
		t.Parallel()
		got, err := checkReadme("R.md", []byte(strings.ReplaceAll(readmeWith(validSection), "\n", "\r\n")))
		require.NoError(t, err)
		assert.Empty(t, got)
	})

	t.Run("節は次の2段目の見出しで終わり、その後の項目を数えない", func(t *testing.T) {
		t.Parallel()
		body := "## Official implementation reference\n\nReference date: 2026-11-19, AWS Provider v6.70.0\n\n## 別\n\n" +
			"Adopted findings:\n\n- A\n\nFindings not adopted and reasons:\n\n- B: 理由\n"
		got, err := checkReadme("R.md", []byte(body))
		require.NoError(t, err)
		require.Len(t, got, 2)
		for _, f := range got {
			assert.Equal(t, 1, f.Line)
			assert.Contains(t, f.Message, "の行がありません")
		}
	})
}

func Test_section(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		body string
		want []string
	}{
		"3段目の見出しでは終わらず、次の2段目の見出しで終わる": {"## Official implementation reference\na\n### 小見出し\nb\n## 次\nc\n", []string{"a", "### 小見出し", "b"}},
		"1段目の見出しで終わる":                 {"## Official implementation reference\na\n# 1段目\n", []string{"a"}},
		"字下げした2段目の見出しで終わる":            {"## Official implementation reference\na\n   ## 次\n", []string{"a"}},
		"見出しが続かなければ末尾まで":              {"## Official implementation reference\na\nb", []string{"a", "b"}},
		"行頭がコメントの行と、コメントの中の行では終わらない":  {"## Official implementation reference\na\n<!-- -->## 別\nb\n<!--\n## 中\n-->\nc", []string{"a", "## 別", "b", "", "", "", "c"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got := section(lines(c.body), 0)
			texts := make([]string, 0, len(got))
			for _, l := range got {
				texts = append(texts, l.Text)
			}
			assert.Equal(t, c.want, texts)
		})
	}
}

func Test_headingLevel(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		text string
		want int
	}{
		"1段目":       {"# a", 1},
		"6段目":       {"###### a", 6},
		"# だけの行":    {"##", 2},
		"7段は見出しでない": {"####### a", 0},
		"空白の無い # は見出しでない": {"#hash", 0},
		"行頭がコメント":         {"<!-- -->## a", 0},
		"1つの字下げ":          {" ## a", 2},
		"3つの字下げ":          {"   ## a", 2},
		"4つの字下げは見出しでない":   {"    ## a", 0},
		"タブで区切る":          {"##\ta", 2},
		"本文":              {"a", 0},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, c.want, headingLevel(c.text))
		})
	}
}

func Test_frontMatterEnd(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		texts []string
		want  int
	}{
		"閉じの行の添字を返す":        {[]string{"---", "a: b", "---", "---"}, 2},
		"閉じが無ければ 0":         {[]string{"---", "a: b"}, 0},
		"1行目が --- でなければ 0":  {[]string{"a", "---", "---"}, 0},
		"字下げした --- は区切りでない": {[]string{"---", " ---"}, 0},
		"空": {nil, 0},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, c.want, frontMatterEnd(c.texts))
		})
	}
}

func Test_isHTMLBlockStart(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		text string
		want bool
	}{
		"pre":             {"<pre>", true},
		"属性が続く script":    {"<script src=x>", true},
		"大文字の STYLE":      {"<STYLE>", true},
		"行末で終わる textarea": {"<textarea", true},
		"div":             {"<div>", true},
		"閉じのタグ details":   {"</details>", true},
		"任意のタグ名":          {"<prefix>", true},
		"3つまでの字下げ":        {"   <pre>", true},
		"4つの字下げ":          {"    <pre>", false},
		"行頭でない":           {"a <b>x</b>", false},
		"< の後が英字でない":      {"< a", true},
		"< の後が数字":         {"<1>", true},
		"コメントは HTML ブロックとして扱わない": {"<!-- x -->", false},
		"</ の後が英字でない":            {"</ a>", true},
		"処理命令":                   {"<?php", true},
		"宣言":                     {"<!X", true},
		"CDATA":                  {"<![CDATA[", true},
		"autolink":               {"<https://x>", true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, c.want, isHTMLBlockStart(c.text))
		})
	}
}

func Test_isSetextUnderline(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		text string
		want bool
	}{
		"= の並び":    {"===", true},
		"- が1つ":    {"-", true},
		"後ろの空白を許す": {"---  ", true},
		"3つまでの字下げ": {"   ==", true},
		"4つの字下げ":   {"    ==", false},
		"混ざる":      {"=-", false},
		"間に空白":     {"- -", false},
		"本文が続く":    {"- A", false},
		"空":        {"", false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, c.want, isSetextUnderline(c.text))
		})
	}
}

func Test_isParagraphLine(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		text string
		want bool
	}{
		"本文":          {"本文", true},
		"label":       {adoptedLabel, true},
		"= の並び":       {"===", true},
		"空白だけ":        {"  ", false},
		"見出し":         {"## a", false},
		"- の項目":       {"- A", false},
		"- だけの項目":     {"-", false},
		"番号の項目":       {"1. A", false},
		"区切り線":        {"* * *", false},
		"HTML ブロック":   {"<pre>", false},
		"行頭がコメント":     {"<!-- x -->", false},
		"引用":          {"> quote", false},
		"字下げした引用":     {"   > quote", false},
		"4つの字下げ":      {"    code", false},
		"タブの字下げ":      {"\tcode", false},
		"3つまでの字下げの本文": {"   本文", true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, c.want, isParagraphLine(c.text))
		})
	}
}

func Test_rawLines(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		content string
		want    []mdscan.Line
	}{
		"フェンスも区別せず、全行を1始まりの番号で返す": {"a\n```\n", []mdscan.Line{{Number: 1, Text: "a"}, {Number: 2, Text: "```"}, {Number: 3, Text: ""}}},
		"コメントも区別しない":              {"<!--\nb", []mdscan.Line{{Number: 1, Text: "<!--"}, {Number: 2, Text: "b"}}},
		"空の入力は1行の空文字":             {"", []mdscan.Line{{Number: 1, Text: ""}}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, c.want, rawLines([]byte(c.content)))
		})
	}
}

func Test_isHeading(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		text string
		want bool
	}{
		"見出しだけ":      {heading, true},
		"空白が続く":      {heading + " <!-- x -->", true},
		"括弧書きが続く":    {heading + "(ADR-0206 決定7・8)", true},
		"語が続く":       {heading + "s", false},
		"3段目":        {"#" + heading, false},
		"3つまでの字下げ":   {"   " + heading, true},
		"4つの字下げ":     {"    " + heading, false},
		"タブで区切る":     {"##\tOfficial implementation reference", true},
		"空白が2つ":      {"##  Official implementation reference", true},
		"別の見出し":      {"## Official implementation", false},
		"全角の括弧書きが続く": {heading + "（ADR-0206 決定7・8）", false},
		"旧い日本語の見出し":  {"## 公式実装の参照", false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, c.want, isHeading(c.text))
		})
	}
}

func Test_hasTail(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		rest string
		want bool
	}{
		"空":         {"", true},
		"どれかで始まる":   {"(x)", true},
		"2つ目で始まる":   {" x", true},
		"どれでも始まらない": {"x", false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, c.want, hasTail(c.rest, []string{"(", " "}))
		})
	}
}

func Test_scanReadme(t *testing.T) {
	t.Parallel()

	type line = scanLine
	for name, c := range map[string]struct {
		content string
		want    scanned
	}{
		"フェンスもコメントも無ければ全行を返し、見出しの添字を持つ": {
			"a\n" + heading + "\nb",
			scanned{lines: []line{{Number: 1, Text: "a"}, {Number: 2, Text: heading, Level: 2}, {Number: 3, Text: "b"}}, headings: []int{1}},
		},
		"フェンスの行を返さず、中の見出しをフェンスの理由で報告する": {
			"a\n```\n" + heading + "\n```\nb",
			scanned{lines: []line{{Number: 1, Text: "a"}, {Number: 5, Text: "b"}}, hidden: []hiddenLine{{Line: 3, Reason: reasonFence}}},
		},
		"コメントの中の見出しを、空の行にしてコメントの理由で報告する": {
			"<!--\n" + heading + "\n-->",
			scanned{lines: []line{{Number: 1}, {Number: 2}, {Number: 3}}, hidden: []hiddenLine{{Line: 2, Reason: reasonComment}}},
		},
		"フェンスの中の閉じない開きはコメントを開かない": {
			"```\n<!--\n```\n" + heading,
			scanned{lines: []line{{Number: 4, Text: heading, Level: 2}}, headings: []int{0}},
		},
		"コメントの中のフェンスの区切りはフェンスを開かない": {
			"<!--\n```\n-->\n" + heading,
			scanned{lines: []line{{Number: 1}, {Number: 2}, {Number: 3}, {Number: 4, Text: heading, Level: 2}}, headings: []int{3}},
		},
		"行頭がコメントの行は、残りが見出しの形でも見出しではない": {
			"<!-- -->" + heading + "\n<!-- -->### 小",
			scanned{lines: []line{{Number: 1, Text: heading}, {Number: 2, Text: "### 小"}}},
		},
		"見出しの段を元の行から読み、コメントの中で始まる行は見出しにしない": {
			"# 一\n### 三\n<!--\n## 中 -->\n####### 七",
			scanned{lines: []line{{Number: 1, Text: "# 一", Level: 1}, {Number: 2, Text: "### 三", Level: 3}, {Number: 3}, {Number: 4}, {Number: 5, Text: "####### 七"}}},
		},
		"閉じなければ開いた行を返す": {
			"a\n<!-- b\nc",
			scanned{lines: []line{{Number: 1, Text: "a"}, {Number: 2}, {Number: 3}}, openedAt: 2},
		},
		"コメントの中で閉じて開き直せば、開き直した行を返す": {
			"<!-- a\nb --> c <!-- d\ne",
			scanned{lines: []line{{Number: 1}, {Number: 2, Text: " c "}, {Number: 3}}, openedAt: 2},
		},
		"字下げした見出しも見出しとして数える": {
			"   " + heading,
			scanned{lines: []line{{Number: 1, Text: "   " + heading, Level: 2}}, headings: []int{0}},
		},
		"HTML ブロックの開始行を、読まない形として報告する": {
			"a\n\n<PRE>\n</pre>",
			scanned{lines: []line{{Number: 1, Text: "a"}, {Number: 2}, {Number: 3, Text: "<PRE>"}, {Number: 4, Text: "</pre>"}},
				unsupported: []lintreport.Finding{{Line: 3, Message: msgHTMLBlock}, {Line: 4, Message: msgHTMLBlock}}},
		},
		"段落の直後の = か - だけの行を、setext 見出しとして報告する": {
			"a\n===\n\nb\n-",
			scanned{lines: []line{{Number: 1, Text: "a"}, {Number: 2, Text: "==="}, {Number: 3}, {Number: 4, Text: "b"}, {Number: 5, Text: "-"}},
				unsupported: []lintreport.Finding{{Line: 2, Message: msgSetext}, {Line: 5, Message: msgSetext}}},
		},
		"フェンスと、行頭で開いたコメントの直後の --- は setext ではない": {
			"a\n```\n```\n---\n<!--\n-->\n---",
			scanned{lines: []line{{Number: 1, Text: "a"}, {Number: 4, Text: "---"}, {Number: 5}, {Number: 6}, {Number: 7, Text: "---"}}},
		},
		"引用と字下げしたコードの直後の --- は setext ではない": {
			"> quote\n---\n\n    code\n---",
			scanned{lines: []line{{Number: 1, Text: "> quote"}, {Number: 2, Text: "---"}, {Number: 3}, {Number: 4, Text: "    code"}, {Number: 5, Text: "---"}}},
		},
		"1行目からの front matter の閉じの --- は setext ではない": {
			"---\ntitle: x\n---\n本文",
			scanned{lines: []line{{Number: 1, Text: "---"}, {Number: 2, Text: "title: x"}, {Number: 3, Text: "---"}, {Number: 4, Text: "本文"}}},
		},
		"front matter の中の < は HTML ブロックではなく、閉じた後は読む": {
			"---\nx: <y>\n<z>\n---\n<div>",
			scanned{lines: []line{{Number: 1, Text: "---"}, {Number: 2, Text: "x: <y>"}, {Number: 3, Text: "<z>"}, {Number: 4, Text: "---"}, {Number: 5, Text: "<div>"}},
				unsupported: []lintreport.Finding{{Line: 5, Message: msgHTMLBlock}}},
		},
		"front matter の中の見出しを front matter の理由で報告する": {
			"---\n" + heading + "\n---",
			scanned{lines: []line{{Number: 1, Text: "---"}, {Number: 2, Text: heading}, {Number: 3, Text: "---"}},
				hidden: []hiddenLine{{Line: 2, Reason: reasonFrontMatter}}},
		},
		"閉じない 1行目の --- は front matter ではない": {
			"---\n<x>",
			scanned{lines: []line{{Number: 1, Text: "---"}, {Number: 2, Text: "<x>"}},
				unsupported: []lintreport.Finding{{Line: 2, Message: msgHTMLBlock}}},
		},
		"2行目からの --- の組は front matter ではない": {
			"a\n---\nb\n---",
			scanned{lines: []line{{Number: 1, Text: "a"}, {Number: 2, Text: "---"}, {Number: 3, Text: "b"}, {Number: 4, Text: "---"}},
				unsupported: []lintreport.Finding{{Line: 2, Message: msgSetext}, {Line: 4, Message: msgSetext}}},
		},
		"段落の中で開いたコメントの後ろは段落が続き、--- は setext": {
			"b <!--\n-->\n---",
			scanned{lines: []line{{Number: 1, Text: "b "}, {Number: 2}, {Number: 3, Text: "---"}},
				unsupported: []lintreport.Finding{{Line: 3, Message: msgSetext}}},
		},
		"空行の後の --- と、項目の後の - と、フェンスとコメントの中は報告しない": {
			"a\n\n---\n- A\n-\n```\n<pre>\n```\n<!--\n<pre>\n-->",
			scanned{lines: []line{{Number: 1, Text: "a"}, {Number: 2}, {Number: 3, Text: "---"}, {Number: 4, Text: "- A"}, {Number: 5, Text: "-"},
				{Number: 9}, {Number: 10}, {Number: 11}}},
		},
		"閉じないフェンスは後ろの行を返さず、中の見出しをフェンスの理由で報告する": {
			"a\n```\nb\n" + heading + "\nc",
			scanned{lines: []line{{Number: 1, Text: "a"}}, hidden: []hiddenLine{{Line: 4, Reason: reasonFence}}},
		},
		"閉じれば開いた行を忘れる": {
			"<!-- a\nb -->",
			scanned{lines: []line{{Number: 1}, {Number: 2}}},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, c.want, scanReadme([]byte(c.content)))
		})
	}
}

func Test_checkSection(t *testing.T) {
	t.Parallel()

	t.Run("すべて揃えば違反なし", func(t *testing.T) {
		t.Parallel()
		got, err := checkSection("R.md", 1, lines(validSection)[1:], strings.Split(validSection, "\n"), len(strings.Split(validSection, "\n")))
		require.NoError(t, err)
		assert.Empty(t, got)
	})

	t.Run("項目が無い違反は見出しの行に付く", func(t *testing.T) {
		t.Parallel()
		got, err := checkSection("R.md", 7, lines("本文だけ\n"), []string{"本文だけ", ""}, 2)
		require.NoError(t, err)
		require.Len(t, got, 4)
		msgs := make([]string, 0, len(got))
		for _, f := range got {
			assert.Equal(t, 7, f.Line)
			assert.Equal(t, "R.md", f.File)
			msgs = append(msgs, f.Message)
		}
		joined := strings.Join(msgs, "\n")
		for _, want := range []string{"Reference date", "AWS Provider", adoptedLabel, rejectedLabel} {
			assert.Contains(t, joined, want)
		}
	})

	t.Run("項目の行に付く違反は、その行を保つ", func(t *testing.T) {
		t.Parallel()
		text := "x\nReference date: 2026-02-30\nAWS Provider 6.70.0\nAdopted findings:\n- A\nFindings not adopted and reasons:\n- B\n"
		got, err := checkSection("R.md", 1, lines(text), strings.Split(text, "\n"), len(strings.Split(text, "\n")))
		require.NoError(t, err)
		require.Len(t, got, 2)
		assert.Equal(t, 2, got[0].Line)
		assert.Equal(t, 7, got[1].Line)
	})

	t.Run("参照日の検査が通らなければ、追従レビューの日付を参照日と比べない", func(t *testing.T) {
		t.Parallel()
		sec := strings.Replace(validSection, "の文書\n", "の文書\nReference date: 2026-12-10\n", 1)
		require.NotEqual(t, validSection, sec)
		text := sec + "\n" + strings.Replace(validFollowup, "2026-12-01 (", "2026-11-18 (", 1) + "\n"
		got, err := checkSection("R.md", 1, lines(text)[1:], strings.Split(text, "\n"), len(strings.Split(text, "\n")))
		require.NoError(t, err)
		assert.Equal(t, []lintreport.Finding{{File: "R.md", Line: 4, Message: `"Reference date:" の行が 2 件あります`}}, got)
	})

	t.Run("追従レビューの行は版と一覧の検査から外れる", func(t *testing.T) {
		t.Parallel()
		text := validSection + "\n" + validFollowup + "\n"
		got, err := checkSection("R.md", 1, lines(text)[1:], strings.Split(text, "\n"), len(strings.Split(text, "\n")))
		require.NoError(t, err)
		assert.Empty(t, got)
	})
}

// validFollowup は、参照日（2026-11-19）より後の、通る追従レビューの行。
const validFollowup = "Follow-up review: 2026-12-01 (trigger: 年1回; scope: 全項目; versions read: Provider 7.1.0, 各文書は 2026-12-01 の取得): items 3; no difference 1; deviation declared 1; difference 1 (知見 A); unjudged 0"

// followupFindings は、validSection の後ろに tail を置いた README の違反の文を返す。
func followupFindings(t *testing.T, section, tail string) []string {
	t.Helper()
	got, err := checkReadme("R.md", []byte(readmeWith(section+tail)))
	require.NoError(t, err)
	msgs := make([]string, 0, len(got))
	for _, f := range got {
		msgs = append(msgs, f.Message)
	}
	return msgs
}

func Test_checkFollowups(t *testing.T) {
	t.Parallel()

	accepted := map[string]string{
		"追従レビューの行が無い":     "",
		"1行":              "\n" + validFollowup + "\n",
		"空行を挟んだ2行":        "\n" + validFollowup + "\n\n" + strings.Replace(validFollowup, "2026-12-01 (", "2026-12-20 (", 1) + "\n",
		"参照日と同じ日":         "\n" + strings.Replace(validFollowup, "2026-12-01 (", "2026-11-19 (", 1) + "\n",
		"書式の正しい未来の日付":     "\n" + strings.Replace(validFollowup, "2026-12-01 (", "2099-01-01 (", 1) + "\n",
		"対象1":             "\nFollow-up review: 2026-12-01 (trigger: advisory; scope: 採用した知見の2; versions read: Provider 7.1.0): items 1; no difference 1; deviation declared 0; difference 0; unjudged 0\n",
		"全件が未判定":          "\nFollow-up review: 2026-12-01 (trigger: 年1回; scope: 全項目; versions read: Provider 7.1.0): items 2; no difference 0; deviation declared 0; difference 0; unjudged 2\n",
		"範囲に読点と括弧":        "\nFollow-up review: 2026-12-01 (trigger: 特定の usecase; scope: 採用した知見の2 (Budgets); 4; versions read: Provider 7.1.0): items 2; no difference 2; deviation declared 0; difference 0; unjudged 0\n",
		"フェンスの中の例は対象外":    "\n```text\nFollow-up review: 例\n```\n",
		"範囲の括弧の中の欄の名前":    "\nFollow-up review: 2026-12-01 (trigger: 年1回; scope: 知見 A (注記; versions read: メモ); versions read: Provider 7.1.0): items 1; no difference 1; deviation declared 0; difference 0; unjudged 0\n",
		"読んだ版の後ろに区切りが続く":  "\nFollow-up review: 2026-12-01 (trigger: 年1回; scope: 全項目; versions read: Provider 7.1.0; 各文書は同日の取得): items 1; no difference 1; deviation declared 0; difference 0; unjudged 0\n",
		"読んだ版の後ろに括弧書きが続く": "\nFollow-up review: 2026-12-01 (trigger: 年1回; scope: 全項目; versions read: Provider 7.1.0 (各文書は同日の取得)): items 1; no difference 1; deviation declared 0; difference 0; unjudged 0\n",
		"件数が32ビットの上限":     "\nFollow-up review: 2026-12-01 (trigger: 年1回; scope: 全項目; versions read: Provider 7.1.0): items 2147483647; no difference 2147483647; deviation declared 0; difference 0; unjudged 0\n",
		"コメントの中の例は対象外":    "\n<!-- Follow-up review: 例 -->\n",
	}
	for name, tail := range accepted {
		t.Run("受理: "+name, func(t *testing.T) {
			t.Parallel()
			assert.Empty(t, followupFindings(t, validSection, tail))
		})
	}

	t.Run("違反は崩れた形・各行の検査・置き場の順に並ぶ", func(t *testing.T) {
		t.Parallel()
		orig := []string{"本文", "Follow-up review: 崩れ", "", "  Follow-up review: x"}
		body := []scanLine{{Number: 1, Text: orig[0]}, {Number: 2, Text: orig[1]}, {Number: 3, Text: orig[2]}, {Number: 4, Text: orig[3]}}
		res, err := checkFollowups(body, orig, 4, nil)
		require.NoError(t, err)
		assert.Equal(t, []lintreport.Finding{
			{Line: 4, Message: "字下げした行・一覧の項目・前にコメントを置いた行の `Follow-up review:` は読みません。行頭から書きます"},
			{Line: 2, Message: "追従レビューの行が `Follow-up review: YYYY-MM-DD (trigger: …; scope: …; versions read: Provider <版>…): items <n>; no difference <n>; deviation declared <n>; difference <n>; unjudged <n>` の形ではありません"},
			{Line: 2, Message: "追従レビューの行の前に空行がありません"},
		}, res.findings)
	})

	t.Run("受理: 次の H2 の同じ形の行は対象外", func(t *testing.T) {
		t.Parallel()
		got, err := checkReadme("R.md", []byte(readmeWith(validSection)+"\nFollow-up review: 崩れた行\n"))
		require.NoError(t, err)
		assert.Empty(t, got)
	})

	rejected := []struct {
		name, tail, want string
		count            int
	}{
		{"後ろの行が空", "\nFollow-up review:\n", "の形ではありません", 1},
		{"括弧が全角", "\n" + strings.ReplaceAll(strings.ReplaceAll(validFollowup, " (trigger", "（trigger"), "取得)", "取得）") + "\n", "の形ではありません", 1},
		{"未判定の欄が無い", "\n" + strings.Replace(validFollowup, "; unjudged 0", "", 1) + "\n", "の形ではありません", 1},
		{"末尾に余計な字", "\n" + validFollowup + " 余計\n", "unjudged の件数", 1},
		{"範囲が空白だけ", "\n" + strings.Replace(validFollowup, "scope: 全項目", "scope:  ", 1) + "\n", "scope が空です", 1},
		{"差異ありの注記の前に空白が無い", "\n" + strings.Replace(validFollowup, "difference 1 (", "difference 1(", 1) + "\n", "difference の件数", 1},
		{"欄の区切りが全角の読点", "\n" + strings.Replace(validFollowup, "; scope: ", "、scope: ", 1) + "\n", "の形ではありません", 1},
		{"契機が空白だけ", "\n" + strings.Replace(validFollowup, "trigger: 年1回", "trigger:  ", 1) + "\n", "trigger が空です", 1},
		{"読んだ版が不明", "\n" + strings.Replace(validFollowup, "Provider 7.1.0, 各文書は 2026-12-01 の取得", "不明", 1) + "\n", "`Provider <版>` で始まりません", 1},
		{"読んだ版が Provider だけ", "\n" + strings.Replace(validFollowup, "Provider 7.1.0, 各文書は 2026-12-01 の取得", "Provider", 1) + "\n", "`Provider <版>` で始まりません", 1},
		{"件数が数でない", "\n" + strings.Replace(validFollowup, "items 3", "items x", 1) + "\n", "items の件数", 1},
		{"件数が負", "\n" + strings.Replace(validFollowup, "unjudged 0", "unjudged -1", 1) + "\n", "unjudged の件数", 1},
		{"件数が桁あふれ", "\n" + strings.Replace(validFollowup, "items 3", "items 99999999999", 1) + "\n", "items の件数", 1},
		{"対象が0件", "\nFollow-up review: 2026-12-01 (trigger: 年1回; scope: 全項目; versions read: Provider 7.1.0): items 0; no difference 0; deviation declared 0; difference 0; unjudged 0\n", "items が0件", 1},
		{"合計が対象と食い違う", "\n" + strings.Replace(validFollowup, "items 3", "items 4", 1) + "\n", "と一致しません", 1},
		{"日付が読めない", "\n" + strings.Replace(validFollowup, "2026-12-01 (", "2026-02-30 (", 1) + "\n", "日付（YYYY-MM-DD）として読めません", 1},
		{"参照日より前", "\n" + strings.Replace(validFollowup, "2026-12-01 (", "2026-11-18 (", 1) + "\n", "参照日 2026-11-19 より前", 1},
		{"追従の行に AWS Provider v の版", "\n" + strings.Replace(validFollowup, "Provider 7.1.0", "Provider 7.1.0, AWS Provider v7.1.0", 1) + "\n", "`AWS Provider` の版の字面", 1},
		{"追従の行に AWS Provider の版（v なし）", "\n" + strings.Replace(validFollowup, "Provider 7.1.0", "Provider 7.1.0, AWS Provider 7.1.0", 1) + "\n", "`AWS Provider` の版の字面", 1},
		{"前に空行が無い", "\n" + validFollowup + "\n" + validFollowup + "\n", "前に空行がありません", 1},
		{"後ろに一覧の項目", "\n" + validFollowup + "\n\n- 知見 C: 理由\n", "追従レビューの行と空行のほかの行", 1},
		{"後ろに散文", "\n" + validFollowup + "\n\n補足\n", "追従レビューの行と空行のほかの行", 1},
		{"後ろに表", "\n" + validFollowup + "\n\n| a |\n", "追従レビューの行と空行のほかの行", 1},
		{"後ろに下の段の見出し", "\n" + validFollowup + "\n\n### 補足\n", "追従レビューの行と空行のほかの行", 1},
		{"件数が32ビットの上限を1超える", "\nFollow-up review: 2026-12-01 (trigger: 年1回; scope: 全項目; versions read: Provider 7.1.0): items 2147483648; no difference 2147483648; deviation declared 0; difference 0; unjudged 0\n", "items の件数", 1},
		{"範囲の欄が重なる", "\nFollow-up review: 2026-12-01 (trigger: ; scope: 全項目; scope: 予備; versions read: Provider 7.1.0): items 1; no difference 1; deviation declared 0; difference 0; unjudged 0\n", "の形ではありません", 1},
		{"未判定の欄が括弧の中にも在る", "\n" + strings.Replace(validFollowup, "difference 1 (知見 A); unjudged 0", "difference 1 (知見 A); unjudged 99 (補記); unjudged 0", 1) + "\n", "の形ではありません", 1},
		{"読んだ版の後ろに続く字", "\n" + strings.Replace(validFollowup, "Provider 7.1.0, ", "Provider 7.1.0oops, ", 1) + "\n", "`Provider <版>` で始まりません", 1},
		{"前にコメントを置いた行", "\n<!--注記-->" + validFollowup + "\n", "行頭から書きます", 1},
		{"後ろにフェンス", "\n" + validFollowup + "\n\n```text\nx\n```\n", "追従レビューの行と空行のほかの行", 3},
	}
	for _, c := range rejected {
		t.Run("違反: "+c.name, func(t *testing.T) {
			t.Parallel()
			msgs := followupFindings(t, validSection, c.tail)
			require.Len(t, msgs, c.count, strings.Join(msgs, "\n"))
			for _, m := range msgs {
				assert.Contains(t, m, c.want)
			}
		})
	}

	t.Run("違反: 最初の参照の版が無く、追従の行は正しい", func(t *testing.T) {
		t.Parallel()
		sec := strings.Replace(validSection, ", AWS Provider v6.70.0 の文書", "", 1)
		msgs := followupFindings(t, sec, "\n"+validFollowup+"\n")
		require.Len(t, msgs, 1)
		assert.Contains(t, msgs[0], "節に AWS Provider の version")
	})

	t.Run("違反: 最初の参照の版が無く、追従の行に AWS Provider の版", func(t *testing.T) {
		t.Parallel()
		sec := strings.Replace(validSection, ", AWS Provider v6.70.0 の文書", "", 1)
		msgs := followupFindings(t, sec, "\n"+strings.Replace(validFollowup, "Provider 7.1.0", "Provider 7.1.0, AWS Provider v7.1.0", 1)+"\n")
		require.Len(t, msgs, 2)
		joined := strings.Join(msgs, "\n")
		assert.Contains(t, joined, "節に AWS Provider の version")
		assert.Contains(t, joined, "`AWS Provider` の版の字面")
	})

	for name, line := range map[string]string{
		"字下げ":    "  " + validFollowup,
		"タブの字下げ": "\t" + validFollowup,
		"- の項目":  "- " + validFollowup,
		"* の項目":  "* " + validFollowup,
		"+ の項目":  "+ " + validFollowup,
		"1. の項目": "1. " + validFollowup,
	} {
		t.Run("違反: 崩れた形 "+name, func(t *testing.T) {
			t.Parallel()
			got, err := checkReadme("R.md", []byte(readmeWith(validSection+"\n"+line+"\n")))
			require.NoError(t, err)
			require.Len(t, got, 1)
			assert.Equal(t, 22, got[0].Line)
			assert.Contains(t, got[0].Message, "行頭から書きます")
		})
	}

	t.Run("違反: 入れ子の一覧の追従の行が、最初の参照の版と知見の項目を兼ねない", func(t *testing.T) {
		t.Parallel()
		sec := strings.Replace(validSection, ", AWS Provider v6.70.0 の文書", "", 1)
		sec = strings.Replace(sec, "- 知見 B: 理由\n", "- - "+followupLabel+": AWS Provider v7.1.0\n", 1)
		joined := strings.Join(followupFindings(t, sec, ""), "\n")
		assert.Contains(t, joined, "行頭から書きます")
		assert.Contains(t, joined, "の後に項目がありません")
		assert.Contains(t, joined, "節に AWS Provider の version")
	})

	t.Run("違反: 次の見出しに接するフェンスも、節の末尾の検査に入る", func(t *testing.T) {
		t.Parallel()
		content := "# x\n\n" + validSection + "\n" + validFollowup + "\n\n```text\nx\n```\n## 次\n"
		got, err := checkReadme("R.md", []byte(content))
		require.NoError(t, err)
		require.Len(t, got, 3)
		for _, f := range got {
			assert.Contains(t, f.Message, "追従レビューの行と空行のほかの行")
		}
	})

	t.Run("違反: 偽の項目しか無ければ、本物の項目が0件の違反も残る", func(t *testing.T) {
		t.Parallel()
		sec := strings.Replace(validSection, "- 知見 B: 理由\n", "- "+validFollowup+"\n", 1)
		msgs := followupFindings(t, sec, "")
		require.Len(t, msgs, 2)
		joined := strings.Join(msgs, "\n")
		assert.Contains(t, joined, "行頭から書きます")
		assert.Contains(t, joined, "の後に項目がありません")
	})

	t.Run("番兵: 形の経路が拾えない候補（10桁の番号の項目）で止める", func(t *testing.T) {
		t.Parallel()
		_, err := checkReadme("R.md", []byte(readmeWith(validSection+"\n1234567890. "+validFollowup+"\n")))
		require.ErrorIs(t, err, errCountMismatch)
		assert.Contains(t, err.Error(), "候補にだけ在る行")
	})

	for name, line := range map[string]string{
		"大文字が混じる":       strings.Replace(validFollowup, "Follow-up review", "Follow-up Review", 1),
		"ハイフンが無い":       strings.Replace(validFollowup, "Follow-up review", "Followup review", 1),
		"ハイフンが U+2011":  strings.Replace(validFollowup, "Follow-up review", "Follow\u2011up review", 1),
		"空白が NBSP":      strings.Replace(validFollowup, "Follow-up review", "Follow-up\u00a0review", 1),
		"太字で囲む":         strings.Replace(validFollowup, "Follow-up review:", "**Follow-up review:**", 1),
		"code span で囲む": strings.Replace(validFollowup, "Follow-up review", "`Follow-up review`", 1),
		"訳の札":           "追従レビュー: 2026-12-01（契機: 年1回、範囲: 全項目、読んだ版: Provider 7.1.0）: 対象 1・差異なし 0・逸脱宣言あり 0・差異あり 0・未判定 2",
	} {
		t.Run("番兵: 札が"+name+"行は、散文として通さず止める", func(t *testing.T) {
			t.Parallel()
			content := readmeWith(validSection + "\n" + line + "\n")
			before, _, found := strings.Cut(content, line)
			require.True(t, found)
			_, err := checkReadme("R.md", []byte(content))
			require.ErrorIs(t, err, errCountMismatch)
			assert.Contains(t, err.Error(), fmt.Sprintf("候補にだけ在る行: [%d]", strings.Count(before, "\n")+1))
		})
	}

	t.Run("番兵: run でも件数の食い違いで止め、候補の行を名指す", func(t *testing.T) {
		t.Parallel()
		files := validTree()
		files["usecases/a/README.md"] = readmeWith(validSection + "\n1234567890. " + validFollowup + "\n")
		root, tracked := buildTree(t, files)
		var out bytes.Buffer
		err := run([]string{"-root", root}, &out, fixedLister(tracked, nil))
		require.ErrorIs(t, err, errCountMismatch)
		assert.Contains(t, err.Error(), "候補にだけ在る行: [22]")
	})

	t.Run("違反: 節がファイルの末尾で終わるとき、末尾のフェンスも置き場の検査に入る", func(t *testing.T) {
		t.Parallel()
		content := "# x\n\n" + validSection + "\n" + validFollowup + "\n\n```text\nx\n```"
		got, err := checkReadme("R.md", []byte(content))
		require.NoError(t, err)
		require.Len(t, got, 3)
		open, _ := strconv.Atoi(lineOf(t, content, "```text"))
		for i, f := range got {
			assert.Equal(t, open+i, f.Line)
			assert.Contains(t, f.Message, "追従レビューの行と空行のほかの行")
		}
	})

	t.Run("番兵: 正しい行と並んでも、拾い損ねた候補で止める", func(t *testing.T) {
		t.Parallel()
		_, err := checkReadme("R.md", []byte(readmeWith(validSection+"\n1234567890. "+validFollowup+"\n\n"+validFollowup+"\n")))
		require.ErrorIs(t, err, errCountMismatch)
	})
}

func Test_checkFollowupLine(t *testing.T) {
	t.Parallel()

	ref := time.Date(2026, 11, 19, 0, 0, 0, 0, time.UTC)

	t.Run("通る行は違反なし", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, checkFollowupLine(validFollowup, &ref))
	})

	t.Run("参照日が渡らなければ日付の前後を比べない", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, checkFollowupLine(strings.Replace(validFollowup, "2026-12-01 (", "2000-01-01 (", 1), nil))
	})

	t.Run("数として読めない件数があれば合計を比べない", func(t *testing.T) {
		t.Parallel()
		got := checkFollowupLine(strings.Replace(validFollowup, "no difference 1", "no difference 99999999999", 1), &ref)
		require.Len(t, got, 1)
		assert.Contains(t, got[0], "no difference の件数")
	})
}

func Test_foldLabel(t *testing.T) {
	t.Parallel()

	for in, want := range map[string]string{
		"Follow-up review":           "followupreview",
		"FOLLOW_\tUP- Review":        "followupreview",
		"Follow\u2011up\u00a0review": "followupreview",
		"**`Follow-up review`**":     "followupreview",
		"追従 レビュー":                    "追従レビュー",
		"":                           "",
	} {
		t.Run(strconv.Quote(in), func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, want, foldLabel(in))
		})
	}
}

func Test_isFollowupCandidate(t *testing.T) {
	t.Parallel()

	for text, want := range map[string]bool{
		"Follow-up review: x":          true,
		"  Follow-up review: x":        true,
		"\tFollow-up review: x":        true,
		"- Follow-up review: x":        true,
		"* Follow-up review":           true,
		"+ Follow-up review":           true,
		"12. Follow-up review":         true,
		"3) Follow-up review":          true,
		"-\tFollow-up review":          true,
		"- - Follow-up review":         true,
		"> Follow-up review":           true,
		"-Follow-up review":            false,
		"1234567890. Follow-up review": true,
		"本文のFollow-up review":          false,
		"":                             false,
		"1.":                           false,
		"Follow-up Review: x":          true,
		"follow-up review: x":          true,
		"Followup review: x":           true,
		"Follow up review: x":          true,
		"Follow_up review: x":          true,
		"- Follow-Up Review: x":        true,
		"追従レビュー: x":                    true,
		"  追従レビュー: x":                  true,
		"Follow-up: x":                 false,
		"Followups: x":                 false,
		"Follow\u2010up review: x":     true,
		"Follow\u2011up review: x":     true,
		"Follow-up\u00a0review: x":     true,
		"Follow-up\u3000review: x":     true,
		"Follow-up\treview: x":         true,
		"**Follow-up review:** x":      true,
		"_Follow-up review_: x":        true,
		"`Follow-up review`: x":        true,
		"追従 レビュー: x":                   true,
		"- 追従レビュー: x":                  true,
		"> 追従レビュー: x":                  true,
		"*本文*":                         false,
	} {
		t.Run(strconv.Quote(text), func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, want, isFollowupCandidate(text))
		})
	}
}

func Test_withoutLines(t *testing.T) {
	t.Parallel()

	t.Run("番号が drop に在る行だけを除く", func(t *testing.T) {
		t.Parallel()
		body := []scanLine{{Number: 1, Text: "a"}, {Number: 2, Text: "b"}, {Number: 3, Text: "c"}}
		assert.Equal(t, []scanLine{{Number: 1, Text: "a"}, {Number: 3, Text: "c"}}, withoutLines(body, map[int]bool{2: true}))
	})

	t.Run("drop が空なら同じ行を返す", func(t *testing.T) {
		t.Parallel()
		body := []scanLine{{Number: 1, Text: "a"}}
		assert.Equal(t, body, withoutLines(body, nil))
	})
}

func Test_checkDate(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		body     string
		ok       bool
		line     int
		contains string
	}{
		"日付だけ":        {"x\nReference date: 2026-11-19\n", true, 2, ""},
		"括弧書きが続く":     {"Reference date: 2026-10-25(lifecycle の項は 2026-11-08)\n", true, 1, ""},
		"読点で続く":       {"Reference date: 2026-11-19, AWS Provider v6.70.0\n", true, 1, ""},
		"行が無い":        {"2026-11-19 に確認した。\n", false, 0, "の行がありません"},
		"コロンの後に空白が無い": {"Reference date:2026-11-19\n", false, 0, "の行がありません"},
		"行頭でない":       {"- Reference date: 2026-11-19\n", false, 0, "の行がありません"},
		"2行ある":        {"Reference date: 2026-11-19\nReference date: 2026-11-20\n", false, 2, "2 件"},
		"月が範囲の外":      {"Reference date: 2026-13-01\n", false, 1, "読めません"},
		"日が範囲の外":      {"Reference date: 2026-02-29\n", false, 1, "読めません"},
		"閏日":          {"Reference date: 2028-02-29\n", true, 1, ""},
		"短い":          {"Reference date: 2026-11-1\n", false, 1, "読めません"},
		"空":           {"Reference date: \n", false, 1, "読めません"},
		"日付でない":       {"Reference date: 不明です、確かめる\n", false, 1, "読めません"},
		"空白で続く":       {"Reference date: 2026-11-19 AWS Provider v6.70.0\n", true, 1, ""},
		"日の後ろに数字が続く":  {"Reference date: 2026-11-199\n", false, 1, "読めません"},
		"日の後ろに文字が続く":  {"Reference date: 2026-01-01abc\n", false, 1, "読めません"},
		"全角の括弧が続く":    {"Reference date: 2026-11-19（x）\n", false, 1, "読めません"},
		"全角の読点が続く":    {"Reference date: 2026-11-19、x\n", false, 1, "読めません"},
		"旧い日本語の札":     {"参照日: 2026-11-19\n", false, 0, "の行がありません"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			line, msg, ok := checkDate(lines(c.body))
			assert.Equal(t, c.ok, ok)
			assert.Equal(t, c.line, line)
			if c.ok {
				assert.Empty(t, msg)
			} else {
				assert.Contains(t, msg, c.contains)
			}
		})
	}
}

func Test_hasProviderVersion(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		body string
		want bool
	}{
		"v 付き":        {"AWS Provider v6.70.0 の文書", true},
		"v 無し":        {"- 参照した一次資料: AWS Provider 6.70.0 の `aws_s3_bucket`", true},
		"2行目":         {"x\n参照は AWS Provider v6.73.0", true},
		"AWS が無い":     {"Provider v6.70.0", false},
		"version が無い": {"AWS Provider の文書", false},
		"2桁の version": {"AWS Provider v6.70", false},
		"空":           {"", false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, c.want, hasProviderVersion(lines(c.body)))
		})
	}
}

func Test_checkList(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		body       string
		label      string
		needReason bool
		want       []lintreport.Finding
	}{
		"項目が続く": {
			"Adopted findings:\n\n- A\n  続き\n\n- B\n", adoptedLabel, false, nil,
		},
		"後ろの空白を許す": {
			"Adopted findings:  \n- A\n", adoptedLabel, false, nil,
		},
		"理由を持つ項目": {
			"Findings not adopted and reasons:\n- A（`https://x`）: 理由\n- B: 理由 2\n", rejectedLabel, true, nil,
		},
		"label の行が無い": {
			"Adopted:\n- A\n", adoptedLabel, false,
			[]lintreport.Finding{{Message: `節に "Adopted findings:" の行がありません`}},
		},
		"label が2つ": {
			"Adopted findings:\n- A\nAdopted findings:\n- B\n", adoptedLabel, false,
			[]lintreport.Finding{{Line: 3, Message: `"Adopted findings:" の行が 2 件あります`}},
		},
		"label の後に項目が無い": {
			"Adopted findings:\n\nFindings not adopted and reasons:\n- B: 理由\n", adoptedLabel, false,
			[]lintreport.Finding{{Line: 1, Message: `"Adopted findings:" の後に項目がありません`}},
		},
		"項目の前の文は、一覧の途中の違反": {
			"Adopted findings:\n本文\n- A\n", adoptedLabel, false,
			[]lintreport.Finding{{Line: 2, Message: `"Adopted findings:" の一覧の途中に項目でない行があります`}},
		},
		"項目の間の文は、一覧の途中の違反": {
			"Adopted findings:\n- A\n\n本文\n本文 2\n\n- B\n", adoptedLabel, false,
			[]lintreport.Finding{
				{Line: 4, Message: `"Adopted findings:" の一覧の途中に項目でない行があります`},
				{Line: 5, Message: `"Adopted findings:" の一覧の途中に項目でない行があります`},
			},
		},
		"項目の後の文は、後ろに項目が無ければ許す": {
			"Adopted findings:\n- A\n\n本文\n", adoptedLabel, false, nil,
		},
		"次の label で一覧が終わる": {
			"Adopted findings:\n- A\nFindings not adopted and reasons:\n本文\n- B: 理由\n", adoptedLabel, false, nil,
		},
		"見出しで一覧が終わる": {
			"Adopted findings:\n- A\n### 小見出し\n本文\n- B\n", adoptedLabel, false, nil,
		},
		"末尾で label が終わる": {
			"Adopted findings:", adoptedLabel, false,
			[]lintreport.Finding{{Line: 1, Message: `"Adopted findings:" の後に項目がありません`}},
		},
		"本文が空の項目": {
			"Adopted findings:\n- A\n-  \n", adoptedLabel, false,
			[]lintreport.Finding{{Line: 3, Message: `"Adopted findings:" の項目の本文が空です`}},
		},
		"ハイフンだけの項目": {
			"Adopted findings:\n- A\n-\n", adoptedLabel, false,
			[]lintreport.Finding{{Line: 3, Message: `"Adopted findings:" の項目の本文が空です`}},
		},
		"ハイフンだけの項目だけなら、項目が無い違反は出さない": {
			"Adopted findings:\n-\t\n", adoptedLabel, false,
			[]lintreport.Finding{{Line: 2, Message: `"Adopted findings:" の項目の本文が空です`}},
		},
		"理由が無い": {
			"Findings not adopted and reasons:\n- A\n", rejectedLabel, true,
			[]lintreport.Finding{{Line: 2, Message: "\"Findings not adopted and reasons:\" の項目が `<知見>: <理由>` の形ではありません"}},
		},
		"理由が空": {
			"Findings not adopted and reasons:\n- A: \n", rejectedLabel, true,
			[]lintreport.Finding{{Line: 2, Message: "\"Findings not adopted and reasons:\" の項目が `<知見>: <理由>` の形ではありません"}},
		},
		"知見が空": {
			"Findings not adopted and reasons:\n- : 理由\n", rejectedLabel, true,
			[]lintreport.Finding{{Line: 2, Message: "\"Findings not adopted and reasons:\" の項目が `<知見>: <理由>` の形ではありません"}},
		},
		"コロンの後に空白が無い": {
			"Findings not adopted and reasons:\n- A:理由\n", rejectedLabel, true,
			[]lintreport.Finding{{Line: 2, Message: "\"Findings not adopted and reasons:\" の項目が `<知見>: <理由>` の形ではありません"}},
		},
		"項目の無い文だけなら、項目が無い違反だけを出す": {
			"Adopted findings:\n本文\n本文 2\n", adoptedLabel, false,
			[]lintreport.Finding{{Line: 1, Message: `"Adopted findings:" の後に項目がありません`}},
		},
		"採用しなかった知見の一覧は、採用した知見の label で終わる": {
			"Findings not adopted and reasons:\n- A: 理由\nAdopted findings:\n- B\n", rejectedLabel, true, nil,
		},
		"7段の # と空白の無い # は見出しでなく、空白の無い - は項目でない": {
			"Adopted findings:\n- A\n#hash\n####### x\n-x\n- B\n", adoptedLabel, false,
			[]lintreport.Finding{
				{Line: 3, Message: `"Adopted findings:" の一覧の途中に項目でない行があります`},
				{Line: 4, Message: `"Adopted findings:" の一覧の途中に項目でない行があります`},
				{Line: 5, Message: `"Adopted findings:" の一覧の途中に項目でない行があります`},
			},
		},
		"行頭がコメントの見出しの形では一覧が終わらない": {
			"Adopted findings:\n- A\n<!-- -->### 小\n- B\n", adoptedLabel, false,
			[]lintreport.Finding{{Line: 3, Message: `"Adopted findings:" の一覧の途中に項目でない行があります`}},
		},
		"採用しなかった知見のハイフンだけの項目は、本文が空の違反だけを出す": {
			"Findings not adopted and reasons:\n- A: 理由\n-\n", rejectedLabel, true,
			[]lintreport.Finding{{Line: 3, Message: `"Findings not adopted and reasons:" の項目の本文が空です`}},
		},
		"理由を求めなければコロンを見ない": {
			"Adopted findings:\n- A\n", adoptedLabel, false, nil,
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, c.want, checkList(lines(c.body), c.label, c.needReason))
		})
	}
}

func Test_isLabel(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		text string
		want bool
	}{
		"label だけ":  {adoptedLabel, true},
		"後ろの空白を許す":  {adoptedLabel + " \t", true},
		"前の空白は許さない": {" " + adoptedLabel, false},
		"語が続く":      {adoptedLabel + "x", false},
		"別の label":  {rejectedLabel, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, c.want, isLabel(c.text, adoptedLabel))
		})
	}
}

func Test_matchCandidates(t *testing.T) {
	t.Parallel()

	t.Run("同じ集合なら nil", func(t *testing.T) {
		t.Parallel()
		require.NoError(t, matchCandidates(map[int]bool{4: true}, map[int]bool{4: true}))
	})

	t.Run("同じ数でも行が違えば、両側の行を名指して止める", func(t *testing.T) {
		t.Parallel()
		err := matchCandidates(map[int]bool{1: true, 2: true}, map[int]bool{1: true, 3: true})
		require.ErrorIs(t, err, errCountMismatch)
		assert.Contains(t, err.Error(), "候補にだけ在る行: [2]、形でだけ拾った行: [3]")
	})
}

func Test_lineDiff(t *testing.T) {
	t.Parallel()

	t.Run("同じ集合なら空", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, lineDiff(map[int]bool{3: true}, map[int]bool{3: true}))
	})

	t.Run("同じ数でも行が違えば両側を名指す", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, "候補にだけ在る行: [2]、形でだけ拾った行: [3]", lineDiff(map[int]bool{1: true, 2: true}, map[int]bool{1: true, 3: true}))
	})

	t.Run("両側の片方にだけ在る行を番号の順に名指す", func(t *testing.T) {
		t.Parallel()
		got := lineDiff(map[int]bool{9: true, 2: true, 5: true}, map[int]bool{5: true, 7: true})
		assert.Equal(t, "候補にだけ在る行: [2 9]、形でだけ拾った行: [7]", got)
	})
}

func Test_parseFollowup(t *testing.T) {
	t.Parallel()

	t.Run("欄に分ける", func(t *testing.T) {
		t.Parallel()
		f, ok := parseFollowup(validFollowup)
		require.True(t, ok)
		assert.Equal(t, "2026-12-01", f.date)
		assert.Equal(t, [3]string{"年1回", "全項目", "Provider 7.1.0, 各文書は 2026-12-01 の取得"}, f.meta)
		assert.Equal(t, [5]string{"3", "1", "1", "1", "0"}, f.counts)
	})

	t.Run("読点の直後でない欄の名前は値の一部にする", func(t *testing.T) {
		t.Parallel()
		f, ok := parseFollowup("Follow-up review: 2026-12-01 (trigger: scope: 再確認; scope: 全項目; versions read: Provider 7.1.0): items 1; no difference 1; deviation declared 0; difference 0; unjudged 0")
		require.True(t, ok)
		assert.Equal(t, [3]string{"scope: 再確認", "全項目", "Provider 7.1.0"}, f.meta)
	})

	t.Run("括弧の中の区切りの字面は欄の中身にする", func(t *testing.T) {
		t.Parallel()
		f, ok := parseFollowup("Follow-up review: 2026-12-01 (trigger: a (b; scope: c); scope: d; e; versions read: Provider 1.2.3): items 1; no difference 1; deviation declared 0; difference 0 (x; unjudged 9); unjudged 0")
		require.True(t, ok)
		assert.Equal(t, [3]string{"a (b; scope: c)", "d; e", "Provider 1.2.3"}, f.meta)
		assert.Equal(t, "0", f.counts[3])
	})

	for name, text := range map[string]string{
		"ラベルが無い":       strings.TrimPrefix(validFollowup, followupLabel+": "),
		"日付が短い":        "Follow-up review: 2026",
		"括弧が開かない":      "Follow-up review: 2026-12-01 trigger: a",
		"括弧が閉じない":      "Follow-up review: 2026-12-01 (trigger: a; scope: b; versions read: c",
		"括弧の後ろの区切りが無い": strings.Replace(validFollowup, "取得): items", "取得)items", 1),
		"契機が重なる":       "Follow-up review: 2026-12-01 (trigger: ; trigger: 年1回; scope: 全項目; versions read: Provider 7.1.0): items 1; no difference 1; deviation declared 0; difference 0; unjudged 0",
		"契機が先頭に無い":     "Follow-up review: 2026-12-01 (scope: b; trigger: a; versions read: c): items 1; no difference 1; deviation declared 0; difference 0; unjudged 0",
		"読んだ版が無い":      "Follow-up review: 2026-12-01 (trigger: a; scope: b): items 1; no difference 1; deviation declared 0; difference 0; unjudged 0",
		"件数の名前の順が違う":   "Follow-up review: 2026-12-01 (trigger: a; scope: b; versions read: c): items 1; deviation declared 0; no difference 1; difference 0; unjudged 0",
		"差異ありの括弧の後ろに字": "Follow-up review: 2026-12-01 (trigger: a; scope: b; versions read: c): items 1; no difference 1; deviation declared 0; difference 0 (x)y; unjudged 0",
	} {
		t.Run("読めない: "+name, func(t *testing.T) {
			t.Parallel()
			_, ok := parseFollowup(text)
			assert.False(t, ok)
		})
	}
}

func Test_closingParen(t *testing.T) {
	t.Parallel()

	for s, want := range map[string]int{
		"a)b":    len("a"),
		"a(b)c)": len("a(b)c"),
		"a(b)":   -1,
		"":       -1,
	} {
		t.Run(strconv.Quote(s), func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, want, closingParen(s))
		})
	}
}

func Test_splitOutside(t *testing.T) {
	t.Parallel()

	t.Run("括弧の外の区切りでだけ分ける", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, []string{"a", "b(c; d)", "e"}, splitOutside("a; b(c; d); e"))
	})

	t.Run("区切りが無ければ1つ", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, []string{"abc"}, splitOutside("abc"))
	})

	t.Run("閉じすぎた括弧は深さを負にしない", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, []string{"a)", "b"}, splitOutside("a); b"))
	})
}

func Test_referenceDate(t *testing.T) {
	t.Parallel()

	valid := []scanLine{{Number: 1, Text: "本文"}, {Number: 2, Text: "Reference date: 2026-11-19"}}

	t.Run("参照日の検査が通っていなければ nil", func(t *testing.T) {
		t.Parallel()
		assert.Nil(t, referenceDate(valid, false))
	})

	t.Run("参照日の行が無ければ nil", func(t *testing.T) {
		t.Parallel()
		assert.Nil(t, referenceDate([]scanLine{{Number: 1, Text: "本文"}}, true))
	})

	t.Run("日付として読めなければ nil", func(t *testing.T) {
		t.Parallel()
		assert.Nil(t, referenceDate([]scanLine{{Number: 1, Text: "Reference date: 2026-13-01"}}, true))
	})

	t.Run("参照日の日付を返す", func(t *testing.T) {
		t.Parallel()
		got := referenceDate(valid, true)
		require.NotNil(t, got)
		assert.Equal(t, time.Date(2026, 11, 19, 0, 0, 0, 0, time.UTC), *got)
	})

	t.Run("日付の後ろの字を読まない", func(t *testing.T) {
		t.Parallel()
		got := referenceDate([]scanLine{{Number: 1, Text: "Reference date: 2026-11-19 (各文書の取得)"}}, true)
		require.NotNil(t, got)
		assert.Equal(t, "2026-11-19", got.Format(dateLayout))
	})
}

func Test_classifyFollowups(t *testing.T) {
	t.Parallel()

	t.Run("空の節では何も拾わない", func(t *testing.T) {
		t.Parallel()
		res, wellFormed, candidates := classifyFollowups(nil, nil)
		assert.Empty(t, res.lines)
		assert.Empty(t, res.findings)
		assert.Empty(t, wellFormed)
		assert.Empty(t, candidates)
	})

	orig := []string{"本文", "Follow-up review: a", "  Follow-up review: b", "<!-- c -->Follow-up review: d", "本文のFollow-up review"}
	body := []scanLine{
		{Number: 1, Text: "本文"},
		{Number: 2, Text: "Follow-up review: a"},
		{Number: 3, Text: "  Follow-up review: b"},
		{Number: 4, Text: "Follow-up review: d"},
		{Number: 5, Text: "本文のFollow-up review"},
	}
	res, wellFormed, candidates := classifyFollowups(body, orig)

	t.Run("行頭から書いた行だけを形の正しい行にする", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, []scanLine{{Number: 2, Text: "Follow-up review: a"}}, wellFormed)
	})

	t.Run("字下げした行と前にコメントを置いた行を崩れた形として名指す", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, []lintreport.Finding{
			{Line: 3, Message: "字下げした行・一覧の項目・前にコメントを置いた行の `Follow-up review:` は読みません。行頭から書きます"},
			{Line: 4, Message: "字下げした行・一覧の項目・前にコメントを置いた行の `Follow-up review:` は読みません。行頭から書きます"},
		}, res.findings)
	})

	t.Run("形で拾った行と候補の行は、本文の中の語を拾わない", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, map[int]bool{2: true, 3: true, 4: true}, res.lines)
		assert.Equal(t, map[int]bool{2: true, 3: true, 4: true}, candidates)
	})
}

func Test_placementFindings(t *testing.T) {
	t.Parallel()

	t.Run("追従レビューの行が無ければ、節の末尾に本文があっても違反にしない", func(t *testing.T) {
		t.Parallel()
		assert.Nil(t, placementFindings(map[int]bool{}, []string{"本文"}, 1))
	})

	t.Run("前が空行で節の末尾に在れば受理する", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, placementFindings(map[int]bool{3: true}, []string{"本文", "", "Follow-up review: a"}, 3))
	})

	t.Run("前の行が空行でなければ違反", func(t *testing.T) {
		t.Parallel()
		got := placementFindings(map[int]bool{2: true}, []string{"本文", "Follow-up review: a"}, 2)
		require.Len(t, got, 1)
		assert.Equal(t, lintreport.Finding{Line: 2, Message: "追従レビューの行の前に空行がありません"}, got[0])
	})

	t.Run("README の1行目なら前の空行が無いので違反", func(t *testing.T) {
		t.Parallel()
		got := placementFindings(map[int]bool{1: true}, []string{"Follow-up review: a"}, 1)
		require.Len(t, got, 1)
		assert.Equal(t, 1, got[0].Line)
	})

	t.Run("後ろに本文があれば、その行を名指す", func(t *testing.T) {
		t.Parallel()
		got := placementFindings(map[int]bool{2: true}, []string{"", "Follow-up review: a", "本文"}, 3)
		assert.Equal(t, []lintreport.Finding{{Line: 3, Message: "追従レビューの行より後ろの節に、追従レビューの行と空行のほかの行があります。追従レビューの行は節の末尾に置きます"}}, got)
	})

	t.Run("節の終わりより後ろの行は見ない", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, placementFindings(map[int]bool{2: true}, []string{"", "Follow-up review: a", "", "## 次の節"}, 3))
	})
}

func Test_parseMeta(t *testing.T) {
	t.Parallel()

	t.Run("3つの欄に分ける", func(t *testing.T) {
		t.Parallel()
		got, ok := parseMeta("trigger: 年1回; scope: 全項目; versions read: Provider 7.1.0")
		require.True(t, ok)
		assert.Equal(t, [3]string{"年1回", "全項目", "Provider 7.1.0"}, got)
	})

	t.Run("欄の名前で始まらない読点の後ろは、前の欄の値に続ける", func(t *testing.T) {
		t.Parallel()
		got, ok := parseMeta("trigger: scope: 再確認; scope: 2; 4; versions read: Provider 7.1.0 (注; x)")
		require.True(t, ok)
		assert.Equal(t, [3]string{"scope: 再確認", "2; 4", "Provider 7.1.0 (注; x)"}, got)
	})

	t.Run("値が空の欄は空の字面で返す", func(t *testing.T) {
		t.Parallel()
		got, ok := parseMeta("trigger: ; scope: b; versions read: c")
		require.True(t, ok)
		assert.Equal(t, [3]string{"", "b", "c"}, got)
		got, ok = parseMeta("trigger: a; scope: ; versions read: ")
		require.True(t, ok)
		assert.Equal(t, [3]string{"a", "", ""}, got)
	})

	for name, text := range map[string]string{
		"空":        "",
		"契機で始まらない": "scope: a; trigger: b; versions read: c",
		"欄が重なる":    "trigger: a; trigger: b; scope: c; versions read: d",
		"順が違う":     "trigger: a; versions read: c; scope: b",
		"読んだ版が無い":  "trigger: a; scope: b",
	} {
		t.Run("読めない: "+name, func(t *testing.T) {
			t.Parallel()
			_, ok := parseMeta(text)
			assert.False(t, ok)
		})
	}
}

func Test_metaLabel(t *testing.T) {
	t.Parallel()

	labels := []string{"trigger: ", "scope: ", "versions read: "}
	for part, want := range map[string]string{
		"scope: 全項目":       "scope: ",
		"versions read: x": "versions read: ",
		"trigger: a":       "trigger: ",
		"scope:全項目":        "",
		"本文 scope: 全項目":    "",
		"":                 "",
	} {
		t.Run(strconv.Quote(part), func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, want, metaLabel(part, labels))
		})
	}

	t.Run("名前の一覧が空なら空", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, metaLabel("scope: 全項目", nil))
	})
}

func Test_parseCounts(t *testing.T) {
	t.Parallel()

	t.Run("件数の字面を順に返し、数かどうかは見ない", func(t *testing.T) {
		t.Parallel()
		got, ok := parseCounts("items 3; no difference x; deviation declared 1; difference 1; unjudged 0")
		require.True(t, ok)
		assert.Equal(t, [5]string{"3", "x", "1", "1", "0"}, got)
	})

	t.Run("差異ありの括弧を外し、その中の区切りで分けない", func(t *testing.T) {
		t.Parallel()
		got, ok := parseCounts("items 1; no difference 0; deviation declared 0; difference 1 (a; unjudged 9); unjudged 0")
		require.True(t, ok)
		assert.Equal(t, [5]string{"1", "0", "0", "1", "0"}, got)
	})

	t.Run("差異ありのほかの括弧は外さない", func(t *testing.T) {
		t.Parallel()
		got, ok := parseCounts("items 1 (a); no difference 1 (b); deviation declared 0 (c); difference 0 (d); unjudged 0 (e)")
		require.True(t, ok)
		assert.Equal(t, [5]string{"1 (a)", "1 (b)", "0 (c)", "0", "0 (e)"}, got)
	})

	t.Run("値が空の項目は空の字面で返す", func(t *testing.T) {
		t.Parallel()
		got, ok := parseCounts("items 1; no difference ; deviation declared 0; difference 0; unjudged 0")
		require.True(t, ok)
		assert.Equal(t, [5]string{"1", "", "0", "0", "0"}, got)
		got, ok = parseCounts("items 1; no difference 1; deviation declared 0; difference ; unjudged 0")
		require.True(t, ok)
		assert.Equal(t, [5]string{"1", "1", "0", "", "0"}, got)
	})

	for name, text := range map[string]string{
		"空":            "",
		"項目が足りない":      "items 1; no difference 1; deviation declared 0; difference 0",
		"名前の順が違う":      "items 1; deviation declared 0; no difference 1; difference 0; unjudged 0",
		"名前の後ろに空白が無い":  "items1; no difference 1; deviation declared 0; difference 0; unjudged 0",
		"差異ありの括弧の後ろに字": "items 1; no difference 1; deviation declared 0; difference 0 (x)y; unjudged 0",
		"閉じない括弧で未判定の欄を分けられない": "items 1; no difference 1; deviation declared 0; difference 0 (x; unjudged 0",
	} {
		t.Run("読めない: "+name, func(t *testing.T) {
			t.Parallel()
			_, ok := parseCounts(text)
			assert.False(t, ok)
		})
	}
}

func Test_stripNote(t *testing.T) {
	t.Parallel()

	accepted := map[string]string{
		"":          "",
		"1":         "1",
		"1 (x)":     "1",
		"1 (a(b)c)": "1",
		" (x)":      "",
	}
	for v, want := range accepted {
		t.Run("外す: "+strconv.Quote(v), func(t *testing.T) {
			t.Parallel()
			got, ok := stripNote(v)
			require.True(t, ok)
			assert.Equal(t, want, got)
		})
	}

	for _, v := range []string{"1 (x", "1 (x)y", "1 (a(b)"} {
		t.Run("読めない: "+strconv.Quote(v), func(t *testing.T) {
			t.Parallel()
			_, ok := stripNote(v)
			assert.False(t, ok)
		})
	}
}

func Test_stripMarkers(t *testing.T) {
	t.Parallel()

	for text, want := range map[string]string{
		"":                     "",
		"Follow-up review":     "Follow-up review",
		"  > Follow-up review": "Follow-up review",
		"- Follow-up review":   " Follow-up review",
		"-\tFollow-up review":  "\tFollow-up review",
		"- - Follow-up review": " - Follow-up review",
		"12. Follow-up review": " Follow-up review",
		"3)\tFollow-up review": "\tFollow-up review",
		"-Follow-up review":    "-Follow-up review",
		"1.":                   "1.",
		"1.Follow-up review":   "1.Follow-up review",
		". Follow-up review":   ". Follow-up review",
		"本文":                   "本文",
	} {
		t.Run(strconv.Quote(text), func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, want, stripMarkers(text))
		})
	}
}
