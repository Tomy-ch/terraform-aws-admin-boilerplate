package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"terraform-aws-boilerplate/scripts/lib/closedloop"
)

func Test_skipped(t *testing.T) {
	t.Parallel()
	for _, err := range []error{errNoOrigin, errNoGh, errNoLabel, errLocked} {
		assert.True(t, skipped(err), err.Error())
	}
	assert.False(t, skipped(errSend))
	assert.False(t, skipped(errBody))
}

func Test_originRepo(t *testing.T) {
	t.Parallel()
	for url, want := range map[string]string{
		"git@github.com:someone/downstream.git":      "someone/downstream",
		"https://github.com/someone/downstream":      "someone/downstream",
		"https://github.com/someone/downstream.git/": "someone/downstream",
		"ssh://git@github.com/org/repo.name.git":     "org/repo.name",
	} {
		t.Run(url+" は "+want, func(t *testing.T) {
			t.Parallel()
			f := newFake()
			f.origin = url
			got, err := originRepo(f.run)
			require.NoError(t, err)
			assert.Equal(t, want, got)
		})
	}
	for _, url := range []string{"", "https://gitlab.com/a/b", "https://github.com/a", "https://github.com.evil/a/b", "file:///tmp/x"} {
		t.Run("解けない origin "+url+" は errNoOrigin", func(t *testing.T) {
			t.Parallel()
			f := newFake()
			f.origin = url
			_, err := originRepo(f.run)
			require.ErrorIs(t, err, errNoOrigin)
		})
	}
}

func Test_pending(t *testing.T) {
	t.Parallel()
	ws := []closedloop.Window{
		{ID: "a", Closed: 0}, {ID: "b", Closed: 1}, {ID: "c", Closed: 1}, {ID: "d", Closed: 1}, {ID: "e", Closed: 1},
	}
	idx := map[string]indexEntry{"c": {State: stateSent}, "d": {State: stateEmpty}, "e": {State: stateSending}}
	var ids []string
	for _, w := range pending(ws, idx) {
		ids = append(ids, w.ID)
	}
	assert.Equal(t, []string{"b", "e"}, ids)
}

func Test_empty(t *testing.T) {
	t.Parallel()
	assert.True(t, empty(summary{marks: map[string][]int64{}}))
	assert.False(t, empty(summary{marks: map[string][]int64{"commitAt": {1}}}))
	assert.False(t, empty(summary{marks: map[string][]int64{}, counts: counts{known: true, prompts: 1}}))
}

func Test_report(t *testing.T) {
	t.Parallel()
	st := newRepo(t)
	closedWindow(t, st, "s1", workTranscript(t))
	var out bytes.Buffer
	require.NoError(t, report(st, loadConfig(t, st), &out))
	assert.Contains(t, out.String(), "closed-loop: 窓 w")
	assert.Contains(t, out.String(), "- ツールの失敗: 1")
	assert.NotContains(t, out.String(), "secret prompt")
	assert.NoFileExists(t, filepath.Join(st.Root, indexFile))
}

func Test_send(t *testing.T) {
	t.Parallel()
	t.Run("閉じた窓を origin のリポジトリにだけ送り、索引に記録する", func(t *testing.T) {
		t.Parallel()
		st := newRepo(t)
		closedWindow(t, st, "s1", workTranscript(t))
		f := newFake()
		var log bytes.Buffer
		require.NoError(t, send(st, loadConfig(t, st), f.run, &log))
		require.Len(t, f.creates(), 1)
		for _, r := range f.repos() {
			assert.Equal(t, "someone/downstream", r)
		}
		c := f.creates()[0]
		assert.Equal(t, "feedback", flagValue(c, "--label"))
		assert.Contains(t, strings.Join(c, " "), "--label feedback/tooling")
		assert.NotContains(t, strings.Join(c, " "), "feedback/ai-misread", "送り先に無い label は付けない")
		for _, e := range indexOf(t, st) {
			assert.Equal(t, indexEntry{State: stateSent, Issue: 101}, e)
		}
		assert.Contains(t, log.String(), "#101")
	})
	t.Run("送出済みの窓は送らない", func(t *testing.T) {
		t.Parallel()
		st := newRepo(t)
		closedWindow(t, st, "s1", workTranscript(t))
		f := newFake()
		require.NoError(t, send(st, loadConfig(t, st), f.run, &bytes.Buffer{}))
		require.NoError(t, send(st, loadConfig(t, st), f.run, &bytes.Buffer{}))
		assert.Len(t, f.creates(), 1)
	})
	t.Run("同時に2つ送っても Issue は1件", func(t *testing.T) {
		t.Parallel()
		st := newRepo(t)
		closedWindow(t, st, "s1", workTranscript(t))
		f := newFake()
		f.delay = 50 * time.Millisecond
		cfg := loadConfig(t, st)
		var wg sync.WaitGroup
		errs := make([]error, 2)
		for i := range 2 {
			wg.Add(1)
			go func() { defer wg.Done(); errs[i] = send(st, cfg, f.run, &bytes.Buffer{}) }()
		}
		wg.Wait()
		assert.Len(t, f.creates(), 1)
		for _, err := range errs {
			if err != nil {
				require.ErrorIs(t, err, errLocked)
			}
		}
	})
	t.Run("失敗した窓は未送出で残り、次の回に送る", func(t *testing.T) {
		t.Parallel()
		st := newRepo(t)
		closedWindow(t, st, "s1", workTranscript(t))
		f := newFake()
		f.createErr = true
		require.ErrorIs(t, send(st, loadConfig(t, st), f.run, &bytes.Buffer{}), errSend)
		for _, e := range indexOf(t, st) {
			assert.Equal(t, stateSending, e.State)
		}
		f.createErr = false
		require.NoError(t, send(st, loadConfig(t, st), f.run, &bytes.Buffer{}))
		assert.Len(t, f.creates(), 2)
		for _, e := range indexOf(t, st) {
			assert.Equal(t, stateSent, e.State)
		}
	})
	t.Run("作った後に落ちた窓は、既存の Issue を見つけて作り直さない", func(t *testing.T) {
		t.Parallel()
		st := newRepo(t)
		closedWindow(t, st, "s1", workTranscript(t))
		ws, err := st.Windows()
		require.NoError(t, err)
		require.NoError(t, writeIndex(st.Root, map[string]indexEntry{ws[0].ID: {State: stateSending}}))
		f := newFake()
		f.existing = 77
		require.NoError(t, send(st, loadConfig(t, st), f.run, &bytes.Buffer{}))
		assert.Empty(t, f.creates())
		assert.Equal(t, indexEntry{State: stateSent, Issue: 77}, indexOf(t, st)[ws[0].ID])
	})
	t.Run("label が無ければ送らずに未送出で残す", func(t *testing.T) {
		t.Parallel()
		st := newRepo(t)
		closedWindow(t, st, "s1", workTranscript(t))
		f := newFake()
		f.labels = []string{"bug", "feedback/tooling"}
		require.ErrorIs(t, send(st, loadConfig(t, st), f.run, &bytes.Buffer{}), errNoLabel)
		assert.Empty(t, f.creates())
		assert.Empty(t, indexOf(t, st))
	})
	t.Run("gh が認証されていなければ送らない", func(t *testing.T) {
		t.Parallel()
		st := newRepo(t)
		closedWindow(t, st, "s1", workTranscript(t))
		f := newFake()
		f.authFail = true
		require.ErrorIs(t, send(st, loadConfig(t, st), f.run, &bytes.Buffer{}), errNoGh)
		assert.Empty(t, f.creates())
	})
	t.Run("origin が無ければ gh を起動しない", func(t *testing.T) {
		t.Parallel()
		st := newRepo(t)
		closedWindow(t, st, "s1", workTranscript(t))
		f := newFake()
		f.origin = ""
		require.ErrorIs(t, send(st, loadConfig(t, st), f.run, &bytes.Buffer{}), errNoOrigin)
		assert.Empty(t, f.repos())
	})
	t.Run("閉じた窓が無ければ何も起動しない", func(t *testing.T) {
		t.Parallel()
		st := newRepo(t)
		ev := closedloop.Event{Kind: closedloop.EventSessionStart, Agent: "claude", SessionID: "s1", Source: "startup"}
		require.NoError(t, st.OnEvent(ev, false))
		f := newFake()
		require.NoError(t, send(st, loadConfig(t, st), f.run, &bytes.Buffer{}))
		assert.Empty(t, f.calls)
	})
	t.Run("持ち主のいるロックがあれば errLocked", func(t *testing.T) {
		t.Parallel()
		st := newRepo(t)
		closedWindow(t, st, "s1", workTranscript(t))
		release, ok, err := closedloop.TryLock(filepath.Join(st.Root, lockFile), st.Now)
		require.NoError(t, err)
		require.True(t, ok)
		defer release()
		require.ErrorIs(t, send(st, loadConfig(t, st), newFake().run, &bytes.Buffer{}), errLocked)
	})
}

func Test_sendOne(t *testing.T) {
	t.Parallel()
	t.Run("打刻も発話も無い窓は送らずに empty と記録する", func(t *testing.T) {
		t.Parallel()
		st := newRepo(t)
		ev := closedloop.Event{Kind: closedloop.EventSessionStart, Agent: "codex", SessionID: "s1", Source: "startup"}
		require.NoError(t, st.OnEvent(ev, false))
		ev.Kind = closedloop.EventSessionEnd
		require.NoError(t, st.OnEvent(ev, false))
		ws, err := st.Windows()
		require.NoError(t, err)
		f := newFake()
		idx := map[string]indexEntry{}
		require.NoError(t, sendOne(st, loadConfig(t, st), f.run, "someone/downstream", f.labels, idx, ws[0], &bytes.Buffer{}))
		assert.Empty(t, f.creates())
		assert.Equal(t, stateEmpty, indexOf(t, st)[ws[0].ID].State)
	})
	t.Run("本文を送ったら一時の本文のファイルを消す", func(t *testing.T) {
		t.Parallel()
		st := newRepo(t)
		closedWindow(t, st, "s1", workTranscript(t))
		ws, err := st.Windows()
		require.NoError(t, err)
		f := newFake()
		require.NoError(t, sendOne(st, loadConfig(t, st), f.run, "someone/downstream", f.labels, map[string]indexEntry{}, ws[0], &bytes.Buffer{}))
		matches, err := filepath.Glob(filepath.Join(st.Root, "body-*"))
		require.NoError(t, err)
		assert.Empty(t, matches)
	})
	t.Run("作った Issue が送り先の外を指せば誤り", func(t *testing.T) {
		t.Parallel()
		st := newRepo(t)
		closedWindow(t, st, "s1", workTranscript(t))
		ws, err := st.Windows()
		require.NoError(t, err)
		run := func(string, ...string) ([]byte, error) {
			return []byte("https://github.com/upstream/repo/issues/1\n"), nil
		}
		err = sendOne(st, loadConfig(t, st), run, "someone/downstream", []string{"feedback"}, map[string]indexEntry{}, ws[0], &bytes.Buffer{})
		require.ErrorIs(t, err, errSend)
	})
}

func Test_repoLabels(t *testing.T) {
	t.Parallel()
	f := newFake()
	got, err := repoLabels(f.run, "someone/downstream")
	require.NoError(t, err)
	assert.Equal(t, []string{"feedback", "feedback/tooling"}, got)
	bad := func(string, ...string) ([]byte, error) { return []byte("not json"), nil }
	_, err = repoLabels(bad, "a/b")
	require.ErrorIs(t, err, errSend)
}

func Test_findIssue(t *testing.T) {
	t.Parallel()
	f := newFake()
	n, err := findIssue(f.run, "a/b", "w20261223T101500Z-a1b2c3d4")
	require.NoError(t, err)
	assert.Zero(t, n)
	f.existing = 5
	n, err = findIssue(f.run, "a/b", "w20261223T101500Z-a1b2c3d4")
	require.NoError(t, err)
	assert.Equal(t, 5, n)
	assert.Contains(t, f.calls[len(f.calls)-1], "w20261223T101500Z-a1b2c3d4 in:body")
}

func Test_issueNumber(t *testing.T) {
	t.Parallel()
	n, err := issueNumber("a/b", "https://github.com/a/b/issues/12")
	require.NoError(t, err)
	assert.Equal(t, 12, n)
	for _, url := range []string{"https://github.com/c/d/issues/12", "https://github.com/a/b/issues/x", "https://github.com/a/b/issues/0", ""} {
		_, err := issueNumber("a/b", url)
		require.ErrorIs(t, err, errSend, url)
	}
}

func Test_readIndex(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	idx, err := readIndex(dir)
	require.NoError(t, err)
	assert.Empty(t, idx)
	for _, body := range []string{"{", `{"junk":{"state":"sent"}}`, `{"w20261223T101500Z-a1b2c3d4":{"state":"other"}}`} {
		require.NoError(t, os.WriteFile(filepath.Join(dir, indexFile), []byte(body), 0o600))
		_, err := readIndex(dir)
		require.ErrorIs(t, err, errIndex, body)
	}
}

func Test_writeIndex(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	want := map[string]indexEntry{"w20261223T101500Z-a1b2c3d4": {State: stateSent, Issue: 3}}
	require.NoError(t, writeIndex(dir, want))
	got, err := readIndex(dir)
	require.NoError(t, err)
	assert.Equal(t, want, got)
}
