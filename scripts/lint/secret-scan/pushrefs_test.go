package main

import (
	"bytes"
	"errors"
	"io"
	"os"
	"os/exec"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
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
	return name + " " + oid + " refs/heads/x " + zeroOID + "\n"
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
		"ref の削除":           {pushLine("(delete)", zeroOID), "ref 0 件（ほかに削除 1 件）"},
		"空の stdin":          {"", "ref 0 件（ほかに削除 0 件）"},
	} {
		t.Run(name+"の push は通し、件数を出す", func(t *testing.T) {
			t.Parallel()
			var log bytes.Buffer
			require.NoError(t, runPushRefs(nil, &log, pushRunner(f, c.in)))
			assert.Contains(t, log.String(), c.want)
		})
	}

	for name, in := range map[string]string{
		"別の branch": pushLine("refs/heads/other", other),
		"別の branch を指す注釈つきの tag":  pushLine("refs/tags/tag-other", f.git("rev-parse", "tag-other")),
		"複数の ref の1つだけが別の branch": pushLine("refs/heads/here", here) + pushLine("refs/heads/other", other) + pushLine("(delete)", zeroOID),
	} {
		t.Run(name+"なら、その ref を名指して errUnscanned（別の remote の追跡 ref は公開済みに数えない）", func(t *testing.T) {
			t.Parallel()
			var log bytes.Buffer
			err := runPushRefs(nil, &log, pushRunner(f, in))
			require.ErrorIs(t, err, errUnscanned)
			assert.Contains(t, err.Error(), "other（1 commit）")
			assert.NotContains(t, err.Error(), "here")
			assert.Empty(t, log.String())
			assert.Equal(t, 1, exitCode(err))
		})
	}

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

	t.Run("nil の stdin は0件", func(t *testing.T) {
		t.Parallel()
		refs, deleted, err := readPushRefs(nil)
		require.NoError(t, err)
		assert.Empty(t, refs)
		assert.Zero(t, deleted)
	})

	for name, in := range map[string]io.Reader{
		"欄が足りない":            strings.NewReader("refs/heads/x " + sha + " refs/heads/x\n"),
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
