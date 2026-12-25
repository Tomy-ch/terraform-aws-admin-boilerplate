package main

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"scripts/lib/closedloop"
)

func Test_skipped(t *testing.T) {
	t.Parallel()
	for _, err := range []error{errNoOrigin, errNoGh, errNoLabel, errLocked} {
		assert.True(t, skipped(err), err.Error())
	}
	for _, err := range []error{errSend, errBody, errUnknown, errIndex} {
		assert.False(t, skipped(err), err.Error())
	}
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

func Test_ghRepo(t *testing.T) {
	t.Parallel()
	assert.Equal(t, "github.com/a/b", ghRepo("a/b"))
}

func Test_pending(t *testing.T) {
	t.Parallel()
	ws := []closedloop.Window{
		{ID: "a", Closed: 0}, {ID: "b", Closed: 1}, {ID: "c", Closed: 1}, {ID: "d", Closed: 1}, {ID: "e", Closed: 1}, {ID: "f", Closed: 1, Resumes: 1},
		{ID: "g", Closed: 1, Resumes: 1}, {ID: "h", Closed: 1, Resumes: 2},
	}
	idx := map[string]indexEntry{
		"c": {State: stateSent}, "d": {State: stateEmpty}, "e": {State: stateSending}, "f": {State: stateEmpty},
		"g": {State: stateEmpty, Resumes: 1}, "h": {State: stateEmpty, Resumes: 1},
	}
	var ids []string
	for _, w := range pending(ws, idx) {
		ids = append(ids, w.ID)
	}
	assert.Equal(t, []string{"b", "e", "f", "h"}, ids, "empty と決めたときと開き直した回数が違う窓は、判定し直す")
}

func Test_decide(t *testing.T) {
	t.Parallel()
	none := map[string][]int64{}
	fresh := time.Hour
	for name, c := range map[string]struct {
		s     summary
		since time.Duration
		want  verdict
	}{
		"打刻があれば送る":                      {summary{agent: "codex", marks: map[string][]int64{"commitAt": {1}}}, fresh, sendIt},
		"発話があれば送る":                      {summary{agent: "claude", marks: none, counts: counts{known: true, prompts: 1}}, fresh, sendIt},
		"ツールの失敗だけでも送る":                  {summary{agent: "claude", marks: none, counts: counts{known: true, toolFailures: 1}}, fresh, sendIt},
		"中断だけでも送る":                      {summary{agent: "claude", marks: none, counts: counts{known: true, interrupts: 1}}, fresh, sendIt},
		"ツールの呼び出しだけでも送る":                {summary{agent: "claude", marks: none, counts: counts{known: true, toolCalls: 1}}, fresh, sendIt},
		"件数が分かってどれも0なら empty":           {summary{agent: "claude", marks: none, counts: counts{known: true}}, fresh, recordEmpty},
		"Claude の transcript を読めなければ待つ": {summary{agent: "claude", marks: none}, fresh, retryLater},
		"閉じてから7日の1ミリ秒前までは待つ":            {summary{agent: "claude", marks: none}, 7*24*time.Hour - time.Millisecond, retryLater},
		"閉じてから7日ちょうどで待たずに empty":        {summary{agent: "claude", marks: none}, 7 * 24 * time.Hour, recordEmpty},
		"打刻の無い Codex の窓は empty":         {summary{agent: "codex", marks: none}, fresh, recordEmpty},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, c.want, decide(c.s, c.since))
		})
	}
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
	ws, err := st.Windows()
	require.NoError(t, err)
	assert.False(t, ws[0].Frozen, "report は窓を凍結しない")
}

func Test_send(t *testing.T) {
	t.Parallel()
	t.Run("閉じた窓を origin のリポジトリにだけ、本文を標準入力で送り、索引に記録する", func(t *testing.T) {
		t.Parallel()
		st := newRepo(t)
		closedWindow(t, st, "s1", workTranscript(t))
		f := newFake()
		var log bytes.Buffer
		require.NoError(t, send(st, loadConfig(t, st), f.run, &log))
		require.Len(t, f.creates(), 1)
		assertGhTargets(t, f.calls, "someone/downstream")
		c := f.creates()[0]
		assert.Equal(t, "-", flagValue(c, "--body-file"), "本文はファイルのパスでなく標準入力で渡す")
		assert.Contains(t, strings.Join(c, " "), "--label feedback --label feedback/tooling")
		assert.NotContains(t, strings.Join(c, " "), "feedback/ai-misread", "送り先に無い label は付けない")
		require.Len(t, f.bodies, 1)
		assert.True(t, strings.HasPrefix(f.bodies[0], "<!-- closed-loop window=w"))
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
	t.Run("同時に2つ送っても Issue は1件で、後の方はロックで送らずに終える", func(t *testing.T) {
		t.Parallel()
		st := newRepo(t)
		closedWindow(t, st, "s1", workTranscript(t))
		f := newFake()
		f.entered = make(chan struct{}, 1)
		f.gate = make(chan struct{})
		cfg := loadConfig(t, st)
		first := make(chan error, 1)
		go func() { first <- send(st, cfg, f.run, &bytes.Buffer{}) }()
		<-f.entered
		require.ErrorIs(t, send(st, cfg, f.run, &bytes.Buffer{}), errLocked, "先の送出が Issue を作っている間")
		close(f.gate)
		require.NoError(t, <-first)
		assert.Len(t, f.creates(), 1)
	})
	t.Run("失敗した窓は未送出で残り、次の回に送る", func(t *testing.T) {
		t.Parallel()
		st := newRepo(t)
		closedWindow(t, st, "s1", workTranscript(t))
		ws, err := st.Windows()
		require.NoError(t, err)
		id := ws[0].ID
		f := newFake()
		f.createErr = true
		require.ErrorIs(t, send(st, loadConfig(t, st), f.run, &bytes.Buffer{}), errSend)
		assert.Equal(t, map[string]indexEntry{id: {State: stateSending}}, indexOf(t, st))
		f.createErr = false
		before := len(f.calls)
		require.NoError(t, send(st, loadConfig(t, st), f.run, &bytes.Buffer{}))
		assert.Equal(t, map[string]indexEntry{id: {State: stateSent, Issue: 101}}, indexOf(t, st))
		assert.Equal(t, []string{"find", "create"}, issueOrder(f.calls[before:]), "持ち越した窓は、探してから作る")
		assert.Len(t, f.bodies, 1, "作れた Issue は1件")
	})
	t.Run("作った後に落ちた窓は、label が外れていても本文の識別行で見つけて作り直さない", func(t *testing.T) {
		t.Parallel()
		st := newRepo(t)
		closedWindow(t, st, "s1", workTranscript(t))
		ws, err := st.Windows()
		require.NoError(t, err)
		id := ws[0].ID
		require.NoError(t, writeIndex(st.Root, map[string]indexEntry{id: {State: stateSending}}))
		f := newFake()
		f.issues = []map[string]any{
			{"number": 70, "body": "前に " + id + " に触れた別の Issue"},
			{"number": 77, "body": marker(id) + "\n## 窓\n"},
		}
		require.NoError(t, send(st, loadConfig(t, st), f.run, &bytes.Buffer{}))
		assert.Empty(t, f.creates())
		assert.Equal(t, indexEntry{State: stateSent, Issue: 77}, indexOf(t, st)[id])
		for _, c := range paginatedCalls(f.calls) {
			assert.Equal(t, "repos/someone/downstream/issues?state=all&per_page=100", c[5], "閉じた Issue も探す")
		}
	})
	t.Run("Issue の応答が null か番号の無い一致なら、作ったかを確かめられないので作り直さない", func(t *testing.T) {
		t.Parallel()
		for _, recent := range []string{"null\n", `{"number":null,"body":null}` + "\n", `{"body":"<!-- closed-loop window=ID -->"}` + "\n"} {
			st := newRepo(t)
			closedWindow(t, st, "s1", workTranscript(t))
			ws, err := st.Windows()
			require.NoError(t, err)
			id := ws[0].ID
			require.NoError(t, writeIndex(st.Root, map[string]indexEntry{id: {State: stateSending}}))
			f := newFake()
			f.recent = strings.ReplaceAll(recent, "ID", id)
			require.ErrorIs(t, send(st, loadConfig(t, st), f.run, &bytes.Buffer{}), errUnknown, recent)
			assert.Empty(t, f.creates())
			assert.Equal(t, map[string]indexEntry{id: {State: stateSending}}, indexOf(t, st))
		}
	})
	t.Run("決まった形に当たらない本文は送らず、索引にも記録しない", func(t *testing.T) {
		t.Parallel()
		st := newRepo(t)
		long := st
		long.Now = func() time.Time { return t0 }
		ev := closedloop.Event{Kind: closedloop.EventSessionStart, Agent: "codex", SessionID: "s1", Source: "startup"}
		require.NoError(t, long.OnEvent(ev, false))
		require.NoError(t, long.Mark("commitAt"))
		long.Now = func() time.Time { return t0.Add(1_000_000 * time.Minute) }
		ev.Kind = closedloop.EventSessionEnd
		require.NoError(t, long.OnEvent(ev, false))
		f := newFake()
		require.ErrorIs(t, send(st, loadConfig(t, st), f.run, &bytes.Buffer{}), errBody, "長さの7桁は形の外")
		assert.Empty(t, f.creates())
		assert.Empty(t, indexOf(t, st))
		ws, err := st.Windows()
		require.NoError(t, err)
		assert.False(t, ws[0].Frozen, "送らない窓は凍結しない")
	})
	t.Run("transcript の ARN・profile・利用者名は、gh が受け取る本文に出ない", func(t *testing.T) {
		t.Parallel()
		st := newRepo(t)
		secret := writeTranscript(t, []tline{
			{at: 5, typ: "user", content: "arn:aws:iam::" + twelveDigits + ":role/x を profile prod-admin で、利用者 alice が"},
			{at: 6, typ: "assistant", content: []map[string]any{{"type": "tool_use", "text": "/Users/alice/secret"}}},
		})
		closedWindow(t, st, "s1", secret)
		f := newFake()
		require.NoError(t, send(st, loadConfig(t, st), f.run, &bytes.Buffer{}))
		require.Len(t, f.bodies, 1)
		assertNoLeak(t, f.bodies[0], f.calls, []string{"arn:", twelveDigits, "prod-admin", "alice", "/Users", secret})
	})
	t.Run("送り先は origin で、upstream を読まない", func(t *testing.T) {
		t.Parallel()
		st := newRepo(t)
		closedWindow(t, st, "s1", workTranscript(t))
		f := newFake()
		f.origin = "https://github.com/me/fork.git"
		f.upstream = "https://github.com/upstream/original.git"
		f.labels = []string{"feedback"}
		require.NoError(t, send(st, loadConfig(t, st), f.run, &bytes.Buffer{}))
		assertOriginOnly(t, f.calls, "me/fork")
		assert.Len(t, f.creates(), 1)
	})
	t.Run("Issue を読み切れなければ、作ったかを確かめられないので作り直さない", func(t *testing.T) {
		t.Parallel()
		st := newRepo(t)
		closedWindow(t, st, "s1", workTranscript(t))
		ws, err := st.Windows()
		require.NoError(t, err)
		require.NoError(t, writeIndex(st.Root, map[string]indexEntry{ws[0].ID: {State: stateSending}}))
		f := newFake()
		f.recentErr = true
		require.ErrorIs(t, send(st, loadConfig(t, st), f.run, &bytes.Buffer{}), errUnknown)
		assert.Empty(t, f.creates())
	})
	t.Run("feedback の label が無ければ送らずに未送出で残す", func(t *testing.T) {
		t.Parallel()
		st := newRepo(t)
		closedWindow(t, st, "s1", workTranscript(t))
		f := newFake()
		f.labels = []string{"feedback/tooling"}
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
		assert.Empty(t, ghCalls(f.calls), "origin が無ければ gh を起動しない")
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
		release, ok, err := closedloop.TryLock(filepath.Join(st.Root, lockFile))
		require.NoError(t, err)
		require.True(t, ok)
		defer release()
		require.ErrorIs(t, send(st, loadConfig(t, st), newFake().run, &bytes.Buffer{}), errLocked)
	})
	t.Run("次の回まで待つ窓は凍結せず、resume で同じ窓が続く", func(t *testing.T) {
		t.Parallel()
		st := newRepo(t)
		ev := closedloop.Event{Kind: closedloop.EventSessionStart, Agent: "claude", SessionID: "s1", Source: "startup", Transcript: filepath.Join(t.TempDir(), "none.jsonl")}
		require.NoError(t, st.OnEvent(ev, false))
		ev.Kind = closedloop.EventSessionEnd
		require.NoError(t, st.OnEvent(ev, false))
		f := newFake()
		require.NoError(t, send(st, loadConfig(t, st), f.run, &bytes.Buffer{}))
		assert.Empty(t, f.creates())
		ev.Kind, ev.Source = closedloop.EventSessionStart, "resume"
		require.NoError(t, st.OnEvent(ev, false))
		ws, err := st.Windows()
		require.NoError(t, err)
		require.Len(t, ws, 1)
		assert.False(t, ws[0].Frozen)
		assert.Zero(t, ws[0].Closed)
	})
	t.Run("empty と決めた窓も凍結せず、resume で伸びて閉じ直したら判定し直して送る", func(t *testing.T) {
		t.Parallel()
		st := newRepo(t)
		ev := closedloop.Event{Kind: closedloop.EventSessionStart, Agent: "codex", SessionID: "s1", Source: "startup"}
		at := func(m int) closedloop.Store {
			c := st
			c.Now = func() time.Time { return t0.Add(time.Duration(m) * time.Minute) }
			return c
		}
		require.NoError(t, at(0).OnEvent(ev, false))
		ev.Kind = closedloop.EventSessionEnd
		require.NoError(t, at(10).OnEvent(ev, false))
		f := newFake()
		require.NoError(t, send(st, loadConfig(t, st), f.run, &bytes.Buffer{}))
		ws, err := st.Windows()
		require.NoError(t, err)
		require.Len(t, ws, 1)
		id := ws[0].ID
		assert.Equal(t, map[string]indexEntry{id: {State: stateEmpty}}, indexOf(t, st))
		assert.False(t, ws[0].Frozen)
		ev.Kind, ev.Source = closedloop.EventSessionStart, "resume"
		require.NoError(t, at(20).OnEvent(ev, false))
		require.NoError(t, at(30).Mark("commitAt"))
		ev.Kind = closedloop.EventSessionEnd
		require.NoError(t, at(40).OnEvent(ev, false))
		require.NoError(t, send(st, loadConfig(t, st), f.run, &bytes.Buffer{}))
		ws, err = st.Windows()
		require.NoError(t, err)
		require.Len(t, ws, 1, "resume で同じ窓が続く")
		assert.Equal(t, map[string]indexEntry{id: {State: stateSent, Issue: 101}}, indexOf(t, st))
		require.Len(t, f.bodies, 1)
		assert.Contains(t, strings.Split(f.bodies[0], "\n"), "- commitAt: 30", "開き直した後の打刻が本文に入る")
	})
	t.Run("開き直した後も empty の窓は、そのときの回数を索引に持ち、凍結しない", func(t *testing.T) {
		t.Parallel()
		st := newRepo(t)
		ev := closedloop.Event{Kind: closedloop.EventSessionStart, Agent: "codex", SessionID: "s1", Source: "startup"}
		require.NoError(t, st.OnEvent(ev, false))
		ev.Kind = closedloop.EventSessionEnd
		require.NoError(t, st.OnEvent(ev, false))
		ev.Kind, ev.Source = closedloop.EventSessionStart, "resume"
		require.NoError(t, st.OnEvent(ev, false))
		ev.Kind = closedloop.EventSessionEnd
		require.NoError(t, st.OnEvent(ev, false))
		f := newFake()
		require.NoError(t, send(st, loadConfig(t, st), f.run, &bytes.Buffer{}))
		ws, err := st.Windows()
		require.NoError(t, err)
		require.Len(t, ws, 1)
		assert.Equal(t, map[string]indexEntry{ws[0].ID: {State: stateEmpty, Resumes: 1}}, indexOf(t, st))
		assert.False(t, ws[0].Frozen)
		assert.Empty(t, f.creates())
	})
	t.Run("スラッシュコマンドとその出力だけの窓は送らずに empty と記録する", func(t *testing.T) {
		t.Parallel()
		st := newRepo(t)
		transcript := writeTranscript(t, []tline{
			{at: 1, typ: "user", content: "<command-name>/x</command-name>"},
			{at: 2, typ: "user", content: "<local-command-stdout>x</local-command-stdout>"},
		})
		ev := closedloop.Event{Kind: closedloop.EventSessionStart, Agent: "claude", SessionID: testSession, Source: "startup", Transcript: transcript}
		opened := st
		opened.Now = func() time.Time { return t0 }
		require.NoError(t, opened.OnEvent(ev, false))
		ev.Kind = closedloop.EventSessionEnd
		require.NoError(t, st.OnEvent(ev, false))
		f := newFake()
		require.NoError(t, send(st, loadConfig(t, st), f.run, &bytes.Buffer{}))
		ws, err := st.Windows()
		require.NoError(t, err)
		require.Len(t, ws, 1)
		assert.Equal(t, map[string]indexEntry{ws[0].ID: {State: stateEmpty}}, indexOf(t, st))
		assert.Empty(t, f.creates())
	})
	t.Run("送り始めて作れなかった窓は凍結され、resume しても伸びずに新しい窓が開く", func(t *testing.T) {
		t.Parallel()
		st := newRepo(t)
		closedWindow(t, st, "s1", workTranscript(t))
		f := newFake()
		f.createErr = true
		require.ErrorIs(t, send(st, loadConfig(t, st), f.run, &bytes.Buffer{}), errSend)
		ev := closedloop.Event{Kind: closedloop.EventSessionStart, Agent: "claude", SessionID: "s1", Source: "resume"}
		require.NoError(t, st.OnEvent(ev, false))
		ws, err := st.Windows()
		require.NoError(t, err)
		require.Len(t, ws, 2)
		assert.True(t, ws[0].Frozen)
		assert.Equal(t, stateSending, indexOf(t, st)[ws[0].ID].State)
		assert.Zero(t, ws[1].Closed)
	})
	t.Run("送った窓は凍結され、resume しても伸びずに新しい窓が開く", func(t *testing.T) {
		t.Parallel()
		st := newRepo(t)
		closedWindow(t, st, "s1", workTranscript(t))
		require.NoError(t, send(st, loadConfig(t, st), newFake().run, &bytes.Buffer{}))
		ev := closedloop.Event{Kind: closedloop.EventSessionStart, Agent: "claude", SessionID: "s1", Source: "resume"}
		require.NoError(t, st.OnEvent(ev, false))
		ws, err := st.Windows()
		require.NoError(t, err)
		require.Len(t, ws, 2)
		assert.True(t, ws[0].Frozen)
		assert.NotZero(t, ws[0].Closed)
		assert.Zero(t, ws[1].Closed)
	})
}

func Test_sender_one(t *testing.T) {
	t.Parallel()
	newSender := func(t *testing.T, st closedloop.Store, f *fakeGH) sender {
		t.Helper()
		return sender{st: st, cfg: loadConfig(t, st), run: f.run, repo: "someone/downstream", labels: f.labels, idx: map[string]indexEntry{}, log: &bytes.Buffer{}}
	}
	t.Run("数えた後に resume で開き直された窓は、閉じ直していても送らず凍結もせず、次の回に伸びた分ごと1件送る", func(t *testing.T) {
		t.Parallel()
		st := newRepo(t)
		closedWindow(t, st, "s1", workTranscript(t))
		ws, err := st.Windows()
		require.NoError(t, err)
		// 時計を窓が閉じた時刻に止め、閉じ直した時刻を数えた時点と同じにする。
		same := st
		same.Now = func() time.Time { return t0.Add(60 * time.Minute) }
		ev := closedloop.Event{Kind: closedloop.EventSessionStart, Agent: "claude", SessionID: "s1", Source: "resume"}
		require.NoError(t, same.OnEvent(ev, false))
		require.NoError(t, same.Mark("prOpenedAt"))
		ev.Kind = closedloop.EventSessionEnd
		require.NoError(t, same.OnEvent(ev, false))
		now, err := st.Windows()
		require.NoError(t, err)
		require.Equal(t, ws[0].Closed, now[0].Closed)
		f := newFake()
		sd := newSender(t, st, f)
		require.NoError(t, sd.one(ws[0]), "数えた時点の窓")
		assert.Empty(t, f.creates())
		assert.Empty(t, indexOf(t, st))
		now, err = st.Windows()
		require.NoError(t, err)
		require.Len(t, now, 1)
		assert.False(t, now[0].Frozen)
		require.NoError(t, send(st, loadConfig(t, st), f.run, &bytes.Buffer{}))
		require.Len(t, f.bodies, 1)
		assert.Contains(t, strings.Split(f.bodies[0], "\n"), "- prOpenedAt: 60", "開き直した後の打刻が本文に入る")
	})
	t.Run("打刻の無い Codex の窓は送らずに empty と記録する", func(t *testing.T) {
		t.Parallel()
		st := newRepo(t)
		ev := closedloop.Event{Kind: closedloop.EventSessionStart, Agent: "codex", SessionID: "s1", Source: "startup"}
		require.NoError(t, st.OnEvent(ev, false))
		ev.Kind = closedloop.EventSessionEnd
		require.NoError(t, st.OnEvent(ev, false))
		ws, err := st.Windows()
		require.NoError(t, err)
		f := newFake()
		require.NoError(t, newSender(t, st, f).one(ws[0]))
		assert.Empty(t, f.creates())
		assert.Equal(t, stateEmpty, indexOf(t, st)[ws[0].ID].State)
	})
	t.Run("transcript を読めない打刻の無い Claude の窓は、記録せずに次の回まで待つ", func(t *testing.T) {
		t.Parallel()
		st := newRepo(t)
		ev := closedloop.Event{Kind: closedloop.EventSessionStart, Agent: "claude", SessionID: "s1", Source: "startup", Transcript: filepath.Join(t.TempDir(), "none.jsonl")}
		require.NoError(t, st.OnEvent(ev, false))
		ev.Kind = closedloop.EventSessionEnd
		require.NoError(t, st.OnEvent(ev, false))
		ws, err := st.Windows()
		require.NoError(t, err)
		f := newFake()
		require.NoError(t, newSender(t, st, f).one(ws[0]))
		assert.Empty(t, f.creates())
		assert.Empty(t, indexOf(t, st))
	})
	t.Run("sending の窓は、transcript を読めず待つ窓でも、先に作った Issue を探して sent にする", func(t *testing.T) {
		t.Parallel()
		st := newRepo(t)
		ev := closedloop.Event{Kind: closedloop.EventSessionStart, Agent: "claude", SessionID: "s1", Source: "startup", Transcript: filepath.Join(t.TempDir(), "none.jsonl")}
		require.NoError(t, st.OnEvent(ev, false))
		ev.Kind = closedloop.EventSessionEnd
		require.NoError(t, st.OnEvent(ev, false))
		ws, err := st.Windows()
		require.NoError(t, err)
		id := ws[0].ID
		f := newFake()
		f.issues = []map[string]any{{"number": 9, "body": marker(id)}}
		sd := newSender(t, st, f)
		sd.idx[id] = indexEntry{State: stateSending}
		require.NoError(t, sd.one(ws[0]))
		assert.Equal(t, indexEntry{State: stateSent, Issue: 9}, indexOf(t, st)[id])
		assert.Empty(t, f.creates())
	})
	t.Run("作れなかった sending の窓は、7日が過ぎて transcript を読めなくても empty にせず持ち越す", func(t *testing.T) {
		t.Parallel()
		st := newRepo(t)
		ev := closedloop.Event{Kind: closedloop.EventSessionStart, Agent: "claude", SessionID: "s1", Source: "startup", Transcript: filepath.Join(t.TempDir(), "none.jsonl")}
		at := st
		at.Now = func() time.Time { return t0 }
		require.NoError(t, at.OnEvent(ev, false))
		ev.Kind = closedloop.EventSessionEnd
		require.NoError(t, at.OnEvent(ev, false))
		ws, err := st.Windows()
		require.NoError(t, err)
		id := ws[0].ID
		late := st
		late.Now = func() time.Time { return t0.Add(8 * 24 * time.Hour) }
		f := newFake()
		sd := newSender(t, late, f)
		sd.idx[id] = indexEntry{State: stateSending}
		require.NoError(t, sd.one(ws[0]))
		assert.Equal(t, map[string]indexEntry{id: {State: stateSending}}, sd.idx)
		assert.Empty(t, f.creates())
	})
	t.Run("開いている窓は送らない", func(t *testing.T) {
		t.Parallel()
		st := newRepo(t)
		ev := closedloop.Event{Kind: closedloop.EventSessionStart, Agent: "claude", SessionID: "s1", Source: "startup"}
		require.NoError(t, st.OnEvent(ev, false))
		ws, err := st.Windows()
		require.NoError(t, err)
		f := newFake()
		require.NoError(t, newSender(t, st, f).one(ws[0]))
		assert.Empty(t, f.creates())
		assert.Empty(t, indexOf(t, st))
		now, err := st.Windows()
		require.NoError(t, err)
		assert.Zero(t, now[0].Closed)
		assert.False(t, now[0].Frozen)
	})
	t.Run("凍結できない誤りは握り潰さず、Issue も索引も作らない", func(t *testing.T) {
		t.Parallel()
		src := newRepo(t)
		closedWindow(t, src, "s1", workTranscript(t))
		ws, err := src.Windows()
		require.NoError(t, err)
		st := newRepo(t)
		f := newFake()
		require.ErrorIs(t, newSender(t, st, f).one(ws[0]), closedloop.ErrStore, "置き場に無い窓")
		assert.Empty(t, f.creates())
		assert.Empty(t, indexOf(t, st))
	})
	t.Run("作った Issue が送り先の外を指せば誤り", func(t *testing.T) {
		t.Parallel()
		st := newRepo(t)
		closedWindow(t, st, "s1", workTranscript(t))
		ws, err := st.Windows()
		require.NoError(t, err)
		sd := newSender(t, st, newFake())
		sd.run = func([]byte, string, ...string) ([]byte, error) {
			return []byte("https://github.com/upstream/repo/issues/1\n"), nil
		}
		require.ErrorIs(t, sd.one(ws[0]), errSend)
	})
}

func Test_sender_record(t *testing.T) {
	t.Parallel()
	st := newRepo(t)
	sd := sender{st: st, idx: map[string]indexEntry{}}
	require.NoError(t, sd.record("w20261223T101500Z-a1b2c3d4", indexEntry{State: stateEmpty}))
	assert.Equal(t, stateEmpty, indexOf(t, st)["w20261223T101500Z-a1b2c3d4"].State)
}

func Test_existingLabels(t *testing.T) {
	t.Parallel()
	f := newFake()
	cfg := closedloop.Config{Rules: []closedloop.Rule{
		{Signal: "toolFailures", Min: 1, Label: "feedback/tooling"},
		{Signal: "interrupts", Min: 1, Label: "feedback/ai-misread"},
		{Signal: "interrupts", Min: 2, Label: "feedback/tooling"},
	}}
	assert.Equal(t, []string{"feedback", "feedback/tooling"}, existingLabels(f.run, "someone/downstream", cfg))
	var paths []string
	for _, c := range f.calls {
		paths = append(paths, c[4])
	}
	assert.Equal(t, []string{
		"repos/someone/downstream/labels/feedback",
		"repos/someone/downstream/labels/feedback%2Ftooling",
		"repos/someone/downstream/labels/feedback%2Fai-misread",
	}, paths, "名前で1つずつ確かめ、同じ label を2度問わない")
}

func Test_marker(t *testing.T) {
	t.Parallel()
	assert.Equal(t, "<!-- closed-loop window=w1 -->", marker("w1"))
}

func Test_findIssue(t *testing.T) {
	t.Parallel()
	id := "w20261223T101500Z-a1b2c3d4"
	t.Run("Pull Request を除いた Issue を時刻で絞らずに頁の終わりまで読み、識別行がちょうど1行として在るものを見つける", func(t *testing.T) {
		t.Parallel()
		f := newFake()
		f.issues = []map[string]any{
			{"number": 2, "body": nil},
			{"number": 3, "body": "x " + marker(id)},
			{"number": 5, "body": "a\r\n" + marker(id) + "\r\nb"},
		}
		n, err := findIssue(f.run, "a/b", id)
		require.NoError(t, err)
		assert.Equal(t, 5, n, "本文の無い項目は読み飛ばし、CRLF の本文でも一致する")
		assert.Equal(t, []string{
			"gh", "api", "--hostname", "github.com", "--paginate", "repos/a/b/issues?state=all&per_page=100",
			"--jq", ".[] | select(.pull_request == null) | {number, body}",
		}, f.calls[0])
	})
	t.Run("見つからなければ 0", func(t *testing.T) {
		t.Parallel()
		f := newFake()
		f.issues = []map[string]any{{"number": 1, "body": "other"}}
		n, err := findIssue(f.run, "a/b", id)
		require.NoError(t, err)
		assert.Zero(t, n)
	})
	t.Run("読めない・解釈できない・null・番号の無い項目は errUnknown", func(t *testing.T) {
		t.Parallel()
		f := newFake()
		f.recentErr = true
		_, err := findIssue(f.run, "a/b", id)
		require.ErrorIs(t, err, errUnknown)
		for _, body := range []string{"{", "null\n", `{"number":null,"body":null}` + "\n", `{"body":"` + marker(id) + `"}` + "\n"} {
			bad := func([]byte, string, ...string) ([]byte, error) { return []byte(body), nil }
			_, err = findIssue(bad, "a/b", id)
			require.ErrorIs(t, err, errUnknown, body)
		}
	})
}

func Test_issueNumber(t *testing.T) {
	t.Parallel()
	n, err := issueNumber("a/b", "https://github.com/a/b/issues/12")
	require.NoError(t, err)
	assert.Equal(t, 12, n)
	for _, u := range []string{"https://github.com/c/d/issues/12", "https://github.com/a/b/issues/x", "https://github.com/a/b/issues/0", ""} {
		_, err := issueNumber("a/b", u)
		require.ErrorIs(t, err, errSend, u)
	}
}

func Test_readIndex(t *testing.T) {
	t.Parallel()
	idx, err := readIndex(t.TempDir())
	require.NoError(t, err)
	assert.Empty(t, idx)
	for _, body := range []string{"{", "null", "[]", `{"junk":{"state":"sent"}}`, `{"w20261223T101500Z-a1b2c3d4":{"state":"other"}}`} {
		t.Run(body+" は errIndex で、中身を出さない", func(t *testing.T) {
			t.Parallel()
			d := t.TempDir()
			require.NoError(t, os.WriteFile(filepath.Join(d, indexFile), []byte(body), 0o600))
			_, err := readIndex(d)
			require.ErrorIs(t, err, errIndex)
			assert.NotContains(t, err.Error(), "junk")
		})
	}
	t.Run("在るが読めない索引は errIndex で、send は gh を起動しない", func(t *testing.T) {
		t.Parallel()
		st := newRepo(t)
		closedWindow(t, st, "s1", workTranscript(t))
		require.NoError(t, os.MkdirAll(filepath.Join(st.Root, indexFile), 0o700))
		_, err := readIndex(st.Root)
		require.ErrorIs(t, err, errIndex)
		f := newFake()
		require.ErrorIs(t, send(st, loadConfig(t, st), f.run, &bytes.Buffer{}), errIndex)
		assert.Empty(t, f.calls)
	})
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

func Test_sender_prepare(t *testing.T) {
	t.Parallel()
	t.Run("送る窓は sendIt で、本文が形に当たる", func(t *testing.T) {
		t.Parallel()
		st := newRepo(t)
		closedWindow(t, st, "s1", workTranscript(t))
		ws, err := st.Windows()
		require.NoError(t, err)
		sd := sender{st: st, cfg: loadConfig(t, st), idx: map[string]indexEntry{}}
		s, v, err := sd.prepare(ws[0])
		require.NoError(t, err)
		assert.Equal(t, sendIt, v)
		assert.NotEmpty(t, s.marks)
	})
	t.Run("送らない窓は、本文が形に当たらない長さでも確かめずに verdict だけ返す", func(t *testing.T) {
		t.Parallel()
		st := newRepo(t)
		long := st
		long.Now = func() time.Time { return t0 }
		ev := closedloop.Event{Kind: closedloop.EventSessionStart, Agent: "codex", SessionID: "s1", Source: "startup"}
		require.NoError(t, long.OnEvent(ev, false))
		long.Now = func() time.Time { return t0.Add(1_000_000 * time.Minute) }
		ev.Kind = closedloop.EventSessionEnd
		require.NoError(t, long.OnEvent(ev, false))
		ws, err := st.Windows()
		require.NoError(t, err)
		sd := sender{st: st, cfg: loadConfig(t, st), idx: map[string]indexEntry{}}
		_, v, err := sd.prepare(ws[0])
		require.NoError(t, err)
		assert.Equal(t, recordEmpty, v)
	})
	t.Run("送る窓の本文が形に当たらなければ errBody", func(t *testing.T) {
		t.Parallel()
		st := newRepo(t)
		long := st
		long.Now = func() time.Time { return t0 }
		ev := closedloop.Event{Kind: closedloop.EventSessionStart, Agent: "codex", SessionID: "s1", Source: "startup"}
		require.NoError(t, long.OnEvent(ev, false))
		require.NoError(t, long.Mark("commitAt"))
		long.Now = func() time.Time { return t0.Add(1_000_000 * time.Minute) }
		ev.Kind = closedloop.EventSessionEnd
		require.NoError(t, long.OnEvent(ev, false))
		ws, err := st.Windows()
		require.NoError(t, err)
		sd := sender{st: st, cfg: loadConfig(t, st), idx: map[string]indexEntry{}}
		_, _, err = sd.prepare(ws[0])
		require.ErrorIs(t, err, errBody)
	})
}

func assertGhTargets(t *testing.T, calls [][]string, repo string) {
	t.Helper()
	for _, c := range ghCalls(calls) {
		switch c[1] {
		case "api":
			assert.Contains(t, strings.Join(c, " "), "--hostname github.com repos/"+repo+"/labels/")
		case "issue":
			assert.Equal(t, "github.com/"+repo, flagValue(c, "--repo"), "上流へ送る経路が無い")
		}
	}
}

func assertOriginOnly(t *testing.T, calls [][]string, repo string) {
	t.Helper()
	for _, c := range calls {
		assert.NotContains(t, strings.Join(c, " "), "upstream")
		if c[0] == "git" {
			assert.Equal(t, []string{"git", "remote", "get-url", "origin"}, c)
		}
	}
	assertGhTargets(t, calls, repo)
}

func assertNoLeak(t *testing.T, body string, calls [][]string, leaks []string) {
	t.Helper()
	for _, leak := range leaks {
		assert.NotContains(t, body, leak)
		for _, c := range calls {
			assert.NotContains(t, strings.Join(c, " "), leak)
		}
	}
}

func ghCalls(calls [][]string) [][]string {
	var out [][]string
	for _, c := range calls {
		if c[0] == "gh" {
			out = append(out, c)
		}
	}
	return out
}

func paginatedCalls(calls [][]string) [][]string {
	var out [][]string
	for _, c := range ghCalls(calls) {
		if c[1] == "api" && slices.Contains(c, "--paginate") {
			out = append(out, c)
		}
	}
	return out
}

func issueOrder(calls [][]string) []string {
	var order []string
	for _, c := range ghCalls(calls) {
		switch {
		case c[1] == "api" && slices.Contains(c, "--paginate"):
			order = append(order, "find")
		case c[1] == "issue":
			order = append(order, c[2])
		}
	}
	return order
}
