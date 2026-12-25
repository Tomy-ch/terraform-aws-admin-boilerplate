package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"scripts/lib/closedloop"
	"scripts/lib/testenv"
)

func TestMain(m *testing.M) {
	os.Exit(testenv.RunGitIsolated(m))
}

func Test_run(t *testing.T) {
	t.Parallel()
	t.Run("使い方の誤りは 2", func(t *testing.T) {
		t.Parallel()
		for _, args := range [][]string{nil, {"other"}, {"send", "x"}, {"weekly", "x"}, {"mark", "a", "b"}} {
			var out bytes.Buffer
			assert.Equal(t, 2, run(args, newRepo(t), newFake().run, noEnv, &out), args)
		}
	})
	t.Run("設定が読めなければ 1", func(t *testing.T) {
		t.Parallel()
		st := newRepo(t)
		require.NoError(t, os.Remove(filepath.Join(st.Repo, closedloop.ConfigFile)))
		assert.Equal(t, 1, run([]string{"send"}, st, newFake().run, noEnv, &bytes.Buffer{}))
	})
	t.Run("weekly は設定が誤っていても値を出さない", func(t *testing.T) {
		t.Parallel()
		st := newRepo(t)
		require.NoError(t, os.WriteFile(filepath.Join(st.Repo, closedloop.ConfigFile),
			[]byte(`{"marks":["commitAt"],"rules":[{"signal":"interrupts","min":1,"label":"feedback/x /home/user"}]}`), 0o600))
		var out bytes.Buffer
		assert.Equal(t, 1, run([]string{"weekly"}, st, newFake().run, noEnv, &out))
		assert.Contains(t, out.String(), closedloop.ErrConfig.Error())
		assert.NotContains(t, out.String(), "/home/user")
	})
	t.Run("send は標準出力に何も出さず、結果を send.log に足す", func(t *testing.T) {
		t.Parallel()
		st := newRepo(t)
		closedWindow(t, st, "s1", workTranscript(t))
		var out bytes.Buffer
		assert.Equal(t, 0, run([]string{"send"}, st, newFake().run, noEnv, &out))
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
		assert.Equal(t, 0, run([]string{"send"}, st, f.run, noEnv, &bytes.Buffer{}))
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
		assert.Equal(t, 1, run([]string{"send"}, st, f.run, noEnv, &bytes.Buffer{}))
	})
	t.Run("weekly は、指定が無ければ置き場の時計で既定の週を決めて 0", func(t *testing.T) {
		t.Parallel()
		f := newFake()
		f.list = "[]"
		st := newRepo(t)
		st.Now = func() time.Time { return time.Date(2026, 12, 20, 15, 0, 0, 0, time.UTC) }
		var out bytes.Buffer
		assert.Equal(t, 0, run([]string{"weekly"}, st, f.run, noEnv, &out))
		assert.Contains(t, out.String(), "期間: 2026-12-14 から 2026-12-20 まで（JST）")
	})
	t.Run("weekly は環境変数の期間を集計して 0", func(t *testing.T) {
		t.Parallel()
		f := newFake()
		f.list = "[]"
		env := func(k string) string {
			return map[string]string{"CLOSED_LOOP_FROM": "2026-12-01", "CLOSED_LOOP_TO": "2026-12-10"}[k]
		}
		var out bytes.Buffer
		assert.Equal(t, 0, run([]string{"weekly"}, newRepo(t), f.run, env, &out))
		assert.Contains(t, out.String(), "期間: 2026-12-01 から 2026-12-10 まで（JST）")
	})
	t.Run("weekly は Issue を読めなければ 1", func(t *testing.T) {
		t.Parallel()
		f := newFake()
		f.listFail = true
		assert.Equal(t, 1, run([]string{"weekly"}, newRepo(t), f.run, noEnv, &bytes.Buffer{}))
	})
	t.Run("weekly は期間の指定が誤っていれば、gh を起動せずに 2", func(t *testing.T) {
		t.Parallel()
		f := newFake()
		env := func(k string) string { return map[string]string{"CLOSED_LOOP_TO": "/home/user"}[k] }
		var out bytes.Buffer
		assert.Equal(t, 2, run([]string{"weekly"}, newRepo(t), f.run, env, &out))
		assert.Contains(t, out.String(), errPeriod.Error())
		assert.NotContains(t, out.String(), "/home/user", "指定の値を出さない")
		assert.Empty(t, f.calls)
	})
	t.Run("report は窓の段の間を出し、gh も git も起動しない", func(t *testing.T) {
		t.Parallel()
		st := newRepo(t)
		closedWindow(t, st, "s1", workTranscript(t))
		f := newFake()
		var out bytes.Buffer
		assert.Equal(t, 0, run([]string{"report"}, st, f.run, noEnv, &out))
		assert.Contains(t, out.String(), "openedAt → commitAt: 1200秒")
		assert.Empty(t, f.calls)
	})
	t.Run("report と send-dry は索引が壊れていれば 1", func(t *testing.T) {
		t.Parallel()
		st := newRepo(t)
		require.NoError(t, os.MkdirAll(st.Root, 0o700))
		require.NoError(t, os.WriteFile(filepath.Join(st.Root, indexFile), []byte("{"), 0o600))
		assert.Equal(t, 1, run([]string{"report"}, st, newFake().run, noEnv, &bytes.Buffer{}))
		assert.Equal(t, 1, run([]string{"send-dry"}, st, newFake().run, noEnv, &bytes.Buffer{}))
	})
	t.Run("send-dry は宛先と本文を出し、gh を起動しない", func(t *testing.T) {
		t.Parallel()
		st := newRepo(t)
		closedWindow(t, st, "s1", workTranscript(t))
		f := newFake()
		var out bytes.Buffer
		assert.Equal(t, 0, run([]string{"send-dry"}, st, f.run, noEnv, &out))
		assert.Contains(t, out.String(), blockStart)
		assert.Equal(t, [][]string{{"git", "remote", "get-url", "origin"}}, f.calls)
	})
}

func Test_shown(t *testing.T) {
	t.Parallel()
	var out bytes.Buffer
	assert.Equal(t, 0, shown(nil, &out))
	assert.Empty(t, out.String())
	assert.Equal(t, 1, shown(errIndex, &out))
	assert.Contains(t, out.String(), errIndex.Error())
}

// noEnv は、どの環境変数も空の getenv。
func noEnv(string) string { return "" }

// sessionEnvOf は、Claude Code が session を渡すのと同じ getenv。
func sessionEnvOf(session string) func(string) string {
	return func(k string) string {
		if k == "CLAUDE_CODE_SESSION_ID" {
			return session
		}
		return ""
	}
}

func Test_sessionOf(t *testing.T) {
	t.Parallel()
	env := map[string]string{}
	getenv := func(k string) string { return env[k] }
	assert.Empty(t, sessionOf(getenv))
	// Claude Code が起動した Codex には、両方の変数が渡る。
	for _, k := range []string{"CLAUDE_CODE_SESSION_ID", "CODEX_THREAD_ID", "CODEX_SESSION_ID"} {
		env[k] = k
		assert.Equal(t, k, sessionOf(getenv))
	}
}

func Test_mark(t *testing.T) {
	t.Parallel()
	t.Run("動かしている session の窓に打刻して 0", func(t *testing.T) {
		t.Parallel()
		st := newRepo(t)
		ev := closedloop.Event{Kind: closedloop.EventSessionStart, Agent: "claude", SessionID: "s1", Source: "startup"}
		require.NoError(t, st.OnEvent(ev, false))
		assert.Equal(t, 0, run([]string{"mark", "prOpenedAt"}, st, newFake().run, sessionEnvOf("s1"), &bytes.Buffer{}))
		ws, err := st.Windows()
		require.NoError(t, err)
		assert.Len(t, ws[0].Marks["prOpenedAt"], 1)
	})
	t.Run("引数が無ければ名前を CLOSED_LOOP_MARK から読む", func(t *testing.T) {
		t.Parallel()
		st := newRepo(t)
		ev := closedloop.Event{Kind: closedloop.EventSessionStart, Agent: "claude", SessionID: "s1", Source: "startup"}
		require.NoError(t, st.OnEvent(ev, false))
		getenv := func(k string) string {
			if k == "CLOSED_LOOP_MARK" {
				return "commitAt"
			}
			return sessionEnvOf("s1")(k)
		}
		assert.Equal(t, 0, run([]string{"mark"}, st, newFake().run, getenv, &bytes.Buffer{}))
		ws, err := st.Windows()
		require.NoError(t, err)
		assert.Len(t, ws[0].Marks["commitAt"], 1)
		assert.Equal(t, 2, run([]string{"mark"}, st, newFake().run, noEnv, &bytes.Buffer{}), "名前が空なら一覧の外")
	})
	t.Run("session の分からない所では何もせずに 0", func(t *testing.T) {
		t.Parallel()
		st := newRepo(t)
		ev := closedloop.Event{Kind: closedloop.EventSessionStart, Agent: "claude", SessionID: "s1", Source: "startup"}
		require.NoError(t, st.OnEvent(ev, false))
		var out bytes.Buffer
		assert.Equal(t, 0, run([]string{"mark", "commitAt"}, st, newFake().run, noEnv, &out))
		assert.Empty(t, out.String())
		ws, err := st.Windows()
		require.NoError(t, err)
		assert.Empty(t, ws[0].Marks)
	})
	t.Run("窓が無ければ何もせずに 0", func(t *testing.T) {
		t.Parallel()
		var out bytes.Buffer
		assert.Equal(t, 0, mark(newRepo(t), "s1", "commitAt", &out))
		assert.Empty(t, out.String())
	})
	t.Run("一覧の外の段は 2", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, 2, mark(newRepo(t), "s1", "nopeAt", &bytes.Buffer{}))
	})
	t.Run("設定が読めなければ 1", func(t *testing.T) {
		t.Parallel()
		st := newRepo(t)
		require.NoError(t, os.Remove(filepath.Join(st.Repo, closedloop.ConfigFile)))
		assert.Equal(t, 1, mark(st, "s1", "commitAt", &bytes.Buffer{}))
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
	t.Run("起動して stdout を返し、stdin を渡し、失敗を返す", func(t *testing.T) {
		t.Parallel()
		execRunBasics(t)
	})
	t.Run("gh の宛先を変える GH_HOST と GH_REPO を外し、GH_HOST を固定する", func(t *testing.T) {
		t.Setenv("GH_HOST", "evil.example")
		t.Setenv("GH_REPO", "upstream/original")
		out, err := execRun(nil, "sh", "-c", `printf '%s|%s' "$GH_HOST" "${GH_REPO-unset}"`)
		require.NoError(t, err)
		assert.Equal(t, "github.com|unset", string(out))
	})
}

func execRunBasics(t *testing.T) {
	t.Helper()
	out, err := execRun(nil, "git", "--version")
	require.NoError(t, err)
	assert.Contains(t, string(out), "git version")
	_, err = execRun(nil, "git", "no-such-subcommand-x")
	require.Error(t, err)
	out, err = execRun([]byte("piped"), "cat")
	require.NoError(t, err)
	assert.Equal(t, "piped", string(out), "stdin を渡す")
}
