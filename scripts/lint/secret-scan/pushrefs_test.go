package main

import (
	"bytes"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"scripts/lib/gitenv"
)

var zeroOID = strings.Repeat("0", 40)

// pushFixture は、origin/main が base を指し、HEAD の branch（here）と別の branch（other）がそれぞれ1件進んだリポジトリです。
func pushFixture(t *testing.T) (f *fixture, base, here, other string) {
	t.Helper()
	f = newFixture(t)
	base = f.head()
	f.git("update-ref", "refs/remotes/origin/main", base)
	f.git("switch", "-q", "-c", "other")
	f.write("other", "o\n")
	f.commit("other")
	other = f.head()
	f.git("switch", "-q", "-c", "here", base)
	f.write("here", "h\n")
	f.commit("here")

	return f, base, f.head(), other
}

func pushRunner(f *fixture, in string) runner {
	return runner{git: command, environ: os.Environ(), root: f.dir, stdin: strings.NewReader(in)}
}

func pushLine(name, oid string) string {
	return updateLine(name, oid, zeroOID)
}

// updateLine は、remote の ref を remoteOID から oid へ動かす push の1行です。
func updateLine(name, oid, remoteOID string) string {
	return name + " " + oid + " refs/heads/x " + remoteOID + "\n"
}

func Test_runPushRefs(t *testing.T) {
	t.Parallel()

	f, base, here, other := pushFixture(t)
	f.git("tag", "-a", "-m", "x", "tag-here", here)
	f.git("tag", "-a", "-m", "x", "tag-other", other)
	blob := f.git("rev-parse", "HEAD:here")
	tree := f.git("rev-parse", "HEAD^{tree}")
	f.git("update-ref", "refs/remotes/fork/other", other)

	for name, c := range map[string]struct{ in, want string }{
		"HEAD":              {pushLine("refs/heads/here", here), "ref 1 件（ほかに削除 0 件）"},
		"HEAD の祖先":          {pushLine("refs/heads/old", base), "ref 1 件"},
		"HEAD を指す注釈つきの tag": {pushLine("refs/tags/tag-here", f.git("rev-parse", "tag-here")), "ref 1 件"},
		"在る ref の更新":        {updateLine("refs/heads/here", here, base), "ref 1 件"},
		"ref の削除":           {updateLine("(delete)", zeroOID, base), "確かめる commit はありません（push する ref 0 件、削除 1 件）"},
		"空の stdin":          {"", "確かめる commit はありません（push する ref 0 件、削除 0 件）"},
	} {
		t.Run(name+"の push は通し、件数を出す", func(t *testing.T) {
			t.Parallel()
			var log bytes.Buffer
			require.NoError(t, runPushRefs(nil, &log, pushRunner(f, c.in)))
			assert.Contains(t, log.String(), c.want)
		})
	}

	const heads, tags = "refs/heads/other（1 commit）", "refs/tags/tag-other（1 commit）"
	otherTag := f.git("rev-parse", "tag-other")
	for name, c := range map[string]struct{ in, want string }{
		"別の branch": {pushLine("refs/heads/other", other), heads},
		"別の branch による在る ref の更新": {updateLine("refs/heads/other", other, base), heads},
		"別の branch を指す注釈つきの tag":  {pushLine("refs/tags/tag-other", otherTag), tags},
		"複数の ref の最後だけが別の branch": {pushLine("refs/heads/here", here) + pushLine("refs/heads/other", other) + pushLine("(delete)", zeroOID), heads},
		"複数の ref の先頭だけが別の branch": {pushLine("refs/heads/other", other) + pushLine("refs/heads/here", here), heads},
		"複数の ref のどれもが別の branch":  {pushLine("refs/heads/other", other) + pushLine("refs/tags/tag-other", otherTag), heads + ", " + tags},
	} {
		t.Run(name+"なら、その ref を名指して errUnscanned（別の remote の追跡 ref は公開済みに数えない）", func(t *testing.T) {
			t.Parallel()
			var log bytes.Buffer
			err := runPushRefs(nil, &log, pushRunner(f, c.in))
			require.ErrorIs(t, err, errUnscanned)
			assert.Contains(t, err.Error(), c.want+"。")
			assert.NotContains(t, err.Error(), "here")
			assert.Empty(t, log.String())
			assert.Equal(t, 1, exitCode(err))
		})
	}

	t.Run("HEAD の祖先は、公開済みでなくても通す", func(t *testing.T) {
		t.Parallel()
		p, _, ancestor, _ := pushFixture(t)
		p.write("next", "n\n")
		p.commit("next")
		require.NoError(t, runPushRefs(nil, &bytes.Buffer{}, pushRunner(p, pushLine("refs/heads/old", ancestor))))
	})

	t.Run("正しい行の後で入力が途切れれば errInput で、件数を出さない", func(t *testing.T) {
		t.Parallel()
		r := pushRunner(f, "")
		r.stdin = io.MultiReader(strings.NewReader(pushLine("refs/heads/here", here)), iotest.ErrReader(errors.New("boom")))
		var log bytes.Buffer
		require.ErrorIs(t, runPushRefs(nil, &log, r), errInput)
		assert.Empty(t, log.String())
	})

	t.Run("origin へ公開済みの別の branch は通す", func(t *testing.T) {
		t.Parallel()
		p, _, _, published := pushFixture(t)
		p.git("update-ref", "refs/remotes/origin/other", published)
		require.NoError(t, runPushRefs(nil, &bytes.Buffer{}, pushRunner(p, pushLine("refs/heads/other", published))))
	})

	for name, oid := range map[string]string{"blob": blob, "tree": tree, "在らない object": strings.Repeat("a", 40)} {
		t.Run(name+"を指す ref は errPushRef（0件として通さない）", func(t *testing.T) {
			t.Parallel()
			err := runPushRefs(nil, &bytes.Buffer{}, pushRunner(f, pushLine("refs/tags/x", oid)))
			require.ErrorIs(t, err, errPushRef)
			assert.Equal(t, 2, exitCode(err))
		})
	}

	t.Run("git の env を作れなければ（壊れた .gitconfig）gitenv.ErrNames で、ref を照会しない", func(t *testing.T) {
		t.Parallel()
		home := t.TempDir()
		require.NoError(t, os.WriteFile(filepath.Join(home, ".gitconfig"), []byte("[broken\n"), 0o600))
		r := pushRunner(f, pushLine("refs/heads/other", other))
		r.environ = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + home, "XDG_CONFIG_HOME=" + home}
		r.git = func(string, []string, string, string) *exec.Cmd {
			t.Error("git を起動した")

			return exec.CommandContext(t.Context(), "false")
		}
		require.ErrorIs(t, runPushRefs(nil, &bytes.Buffer{}, r), gitenv.ErrNames)
	})

	t.Run("引数は errUsage", func(t *testing.T) {
		t.Parallel()
		require.ErrorIs(t, runPushRefs([]string{"x"}, &bytes.Buffer{}, runner{}), errUsage)
	})

	t.Run("git を起動できなければ errTool", func(t *testing.T) {
		t.Parallel()
		r := pushRunner(f, pushLine("refs/heads/here", here))
		r.git = func(d string, env []string, _, _ string) *exec.Cmd {
			c := exec.CommandContext(t.Context(), "/nonexistent/git")
			c.Dir, c.Env = d, env

			return c
		}
		require.ErrorIs(t, runPushRefs(nil, &bytes.Buffer{}, r), errTool)
	})
}

func Test_readPushRefs(t *testing.T) {
	t.Parallel()

	sha := strings.Repeat("a", 40)

	t.Run("空白を含む local ref は、欄を末尾から数えて読む", func(t *testing.T) {
		t.Parallel()
		refs, deleted, err := readPushRefs(strings.NewReader(pushLine("HEAD@{1 day ago}", sha)))
		require.NoError(t, err)
		assert.Equal(t, []pushRef{{name: "HEAD@{1 day ago}", oid: sha}}, refs)
		assert.Zero(t, deleted)
	})

	t.Run("全角の空白を含む remote ref を、欄の区切りにしない", func(t *testing.T) {
		t.Parallel()
		refs, _, err := readPushRefs(strings.NewReader("refs/heads/x " + sha + " refs/heads/a\u3000b " + zeroOID + "\n"))
		require.NoError(t, err)
		assert.Equal(t, []pushRef{{name: "refs/heads/x", oid: sha}}, refs)
	})

	t.Run("nil の stdin は0件", func(t *testing.T) {
		t.Parallel()
		refs, deleted, err := readPushRefs(nil)
		require.NoError(t, err)
		assert.Empty(t, refs)
		assert.Zero(t, deleted)
	})

	for name, in := range map[string]io.Reader{
		"欄が足りない": strings.NewReader("refs/heads/x " + sha + " refs/heads/x\n"),
		"削除の行が remote oid の手前で切れている": strings.NewReader("(delete) " + zeroOID + " refs/heads/x "),
		"空行":                strings.NewReader("\n"),
		"oid が object 名でない": strings.NewReader("refs/heads/x HEAD refs/heads/x " + zeroOID + "\n"),
		"途中で読めなくなる":         iotest.ErrReader(errors.New("boom")),
	} {
		t.Run(name+"なら errInput", func(t *testing.T) {
			t.Parallel()
			_, _, err := readPushRefs(in)
			require.ErrorIs(t, err, errInput)
		})
	}
}

func Test_unscannedCommits(t *testing.T) {
	t.Parallel()

	f, _, _, other := pushFixture(t)

	t.Run("HEAD からも origin からも届かない commit を数える", func(t *testing.T) {
		t.Parallel()
		n, err := unscannedCommits(pushRunner(f, ""), os.Environ(), pushRef{name: "x", oid: other})
		require.NoError(t, err)
		assert.Equal(t, 1, n)
	})

	t.Run("数の出力を解釈できなければ errTool", func(t *testing.T) {
		t.Parallel()
		r := pushRunner(f, "")
		r.git = garbledGit(stepUnscanned, f.dir)
		_, err := unscannedCommits(r, os.Environ(), pushRef{name: "x", oid: other})
		require.ErrorIs(t, err, errTool)
	})

	t.Run("負の数は errTool（0件以下として通さない）", func(t *testing.T) {
		t.Parallel()
		r := pushRunner(f, "")
		r.git = func(dir string, env []string, step, rev string) *exec.Cmd {
			if step != stepUnscanned {
				return command(dir, env, step, rev)
			}
			c := exec.CommandContext(t.Context(), "echo", "-1")
			c.Dir, c.Env = dir, env

			return c
		}
		_, err := unscannedCommits(r, os.Environ(), pushRef{name: "x", oid: other})
		require.ErrorIs(t, err, errTool)
	})

	t.Run("数える git が落ちれば errInput", func(t *testing.T) {
		t.Parallel()
		r := pushRunner(f, "")
		r.git = failingGit(stepUnscanned, f.dir)
		_, err := unscannedCommits(r, os.Environ(), pushRef{name: "x", oid: other})
		require.ErrorIs(t, err, errInput)
	})
}

func Test_pipedStdin(t *testing.T) {
	t.Parallel()

	t.Run("文字デバイスは nil、パイプはそのまま返す", func(t *testing.T) {
		t.Parallel()
		null, err := os.Open(os.DevNull)
		require.NoError(t, err)
		t.Cleanup(func() { _ = null.Close() })
		assert.Nil(t, pipedStdin(null))

		r, w, err := os.Pipe()
		require.NoError(t, err)
		t.Cleanup(func() { _, _ = r.Close(), w.Close() })
		assert.Equal(t, r, pipedStdin(r))
	})
}
