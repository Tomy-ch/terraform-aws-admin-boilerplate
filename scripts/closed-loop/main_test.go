package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"terraform-aws-boilerplate/scripts/lib/closedloop"
	"terraform-aws-boilerplate/scripts/lib/testenv"
)

func TestMain(m *testing.M) {
	os.Exit(testenv.RunGitIsolated(m))
}

func Test_run(t *testing.T) {
	t.Parallel()
	t.Run("使い方の誤りは 2", func(t *testing.T) {
		t.Parallel()
		for _, args := range [][]string{nil, {"other"}, {"send", "x"}, {"weekly", "x"}, {"mark"}} {
			var out bytes.Buffer
			assert.Equal(t, 2, run(args, newRepo(t), newFake().run, &out), args)
		}
	})
	t.Run("設定が読めなければ 1", func(t *testing.T) {
		t.Parallel()
		st := newRepo(t)
		require.NoError(t, os.Remove(filepath.Join(st.Repo, closedloop.ConfigFile)))
		assert.Equal(t, 1, run([]string{"send"}, st, newFake().run, &bytes.Buffer{}))
	})
	t.Run("send は標準出力に何も出さず、結果を send.log に足す", func(t *testing.T) {
		t.Parallel()
		st := newRepo(t)
		closedWindow(t, st, "s1", workTranscript(t))
		var out bytes.Buffer
		assert.Equal(t, 0, run([]string{"send"}, st, newFake().run, &out))
		assert.Empty(t, out.String())
		data, err := os.ReadFile(filepath.Join(st.Root, logFile))
		require.NoError(t, err)
		assert.Contains(t, string(data), "#101")
	})
	t.Run("送らずに終える理由は 0", func(t *testing.T) {
		t.Parallel()
		st := newRepo(t)
		closedWindow(t, st, "s1", workTranscript(t))
		f := newFake()
		f.labels = nil
		assert.Equal(t, 0, run([]string{"send"}, st, f.run, &bytes.Buffer{}))
		data, err := os.ReadFile(filepath.Join(st.Root, logFile))
		require.NoError(t, err)
		assert.Contains(t, string(data), "送らずに終えました")
	})
	t.Run("送れなかった窓があれば 1", func(t *testing.T) {
		t.Parallel()
		st := newRepo(t)
		closedWindow(t, st, "s1", workTranscript(t))
		f := newFake()
		f.createErr = true
		assert.Equal(t, 1, run([]string{"send"}, st, f.run, &bytes.Buffer{}))
	})
	t.Run("weekly は表を出して 0、読めなければ 1", func(t *testing.T) {
		t.Parallel()
		f := newFake()
		f.list = "[]"
		var out bytes.Buffer
		assert.Equal(t, 0, run([]string{"weekly"}, newRepo(t), f.run, &out))
		assert.Contains(t, out.String(), "週次の集計")
		f.listFail = true
		assert.Equal(t, 1, run([]string{"weekly"}, newRepo(t), f.run, &bytes.Buffer{}))
	})
	t.Run("report は本文を出し、gh を起動しない", func(t *testing.T) {
		t.Parallel()
		st := newRepo(t)
		closedWindow(t, st, "s1", workTranscript(t))
		f := newFake()
		var out bytes.Buffer
		assert.Equal(t, 0, run([]string{"report"}, st, f.run, &out))
		assert.Contains(t, out.String(), "## 件数")
		assert.Empty(t, f.calls)
	})
}

func Test_mark(t *testing.T) {
	t.Parallel()
	t.Run("いまの窓に打刻して 0", func(t *testing.T) {
		t.Parallel()
		st := newRepo(t)
		ev := closedloop.Event{Kind: closedloop.EventSessionStart, Agent: "claude", SessionID: "s1", Source: "startup"}
		require.NoError(t, st.OnEvent(ev, false))
		assert.Equal(t, 0, run([]string{"mark", "prOpenedAt"}, st, newFake().run, &bytes.Buffer{}))
		ws, err := st.Windows()
		require.NoError(t, err)
		assert.Len(t, ws[0].Marks["prOpenedAt"], 1)
	})
	t.Run("窓が無ければ何もせずに 0", func(t *testing.T) {
		t.Parallel()
		var out bytes.Buffer
		assert.Equal(t, 0, mark(newRepo(t), "commitAt", &out))
		assert.Empty(t, out.String())
	})
	t.Run("一覧の外の段は 2", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, 2, mark(newRepo(t), "nopeAt", &bytes.Buffer{}))
	})
	t.Run("設定が読めなければ 1", func(t *testing.T) {
		t.Parallel()
		st := newRepo(t)
		require.NoError(t, os.Remove(filepath.Join(st.Repo, closedloop.ConfigFile)))
		assert.Equal(t, 1, mark(st, "commitAt", &bytes.Buffer{}))
	})
}

func Test_openLog(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "a")
	w, closeLog := openLog(dir)
	_, err := w.Write([]byte("x\n"))
	require.NoError(t, err)
	closeLog()
	assert.FileExists(t, filepath.Join(dir, logFile))
	file := filepath.Join(t.TempDir(), "f")
	require.NoError(t, os.WriteFile(file, nil, 0o600))
	w, closeLog = openLog(filepath.Join(file, "sub"))
	defer closeLog()
	_, err = w.Write([]byte("x"))
	require.NoError(t, err, "開けなければ捨て先に書く")
}

func Test_execRun(t *testing.T) {
	t.Parallel()
	out, err := execRun("git", "--version")
	require.NoError(t, err)
	assert.Contains(t, string(out), "git version")
	_, err = execRun("git", "no-such-subcommand-x")
	require.Error(t, err)
}
