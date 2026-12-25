package main

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"scripts/lib/closedloop"
)

func Test_report(t *testing.T) {
	t.Parallel()
	st := newRepo(t)
	closedWindow(t, st, "s1", workTranscript(t))
	ev := closedloop.Event{Kind: closedloop.EventSessionStart, Agent: "codex", SessionID: "s2", Source: "startup"}
	require.NoError(t, st.OnEvent(ev, false))
	require.NoError(t, writeIndex(st.Root, map[string]indexEntry{}))
	before := snapshot(t, st.Root)
	var out bytes.Buffer
	require.NoError(t, report(st, loadConfig(t, st), &out))
	for _, want := range []string{
		"窓 2件\n", "（claude）2026-12-23 19:00 JST から 2026-12-23 20:00 JST: 未送出\n",
		"  openedAt → commitAt: 1200秒\n  commitAt → closedAt: 2400秒\n", "（codex）", ": 開いている\n  所見: 閉じていない",
	} {
		assert.Contains(t, out.String(), want)
	}
	assert.NotContains(t, out.String(), "secret prompt")
	assert.Equal(t, before, snapshot(t, st.Root), "何も書かない")
}

// snapshot は、root の下のすべてのファイルの中身を、パスごとに返します。
func snapshot(t *testing.T, root string) map[string]string {
	t.Helper()
	out := map[string]string{}
	require.NoError(t, filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := os.ReadFile(path)
		out[path] = string(data)
		return err
	}))
	return out
}

func Test_clock(t *testing.T) {
	t.Parallel()
	assert.Empty(t, clock(0))
	assert.Equal(t, "2026-12-24 00:30 JST", clock(time.Date(2026, 12, 23, 15, 30, 0, 0, time.UTC).UnixMilli()))
}

func Test_stateName(t *testing.T) {
	t.Parallel()
	done := closedloop.Window{Closed: 1}
	assert.Equal(t, "送出済み #7", stateName(done, indexEntry{State: stateSent, Issue: 7}))
	assert.Equal(t, "中身が無いので送らない", stateName(done, indexEntry{State: stateEmpty}))
	assert.Contains(t, stateName(done, indexEntry{State: stateSending}), "送出の途中")
	assert.Equal(t, "未送出", stateName(done, indexEntry{}))
	assert.Equal(t, "開いている", stateName(closedloop.Window{}, indexEntry{}))
}

func Test_findings(t *testing.T) {
	t.Parallel()
	names := []string{"planApprovedAt", "commitAt"}
	assert.Empty(t, findings(closedloop.Window{Opened: 1000, Closed: 9000, Marks: map[string][]int64{"commitAt": {2000}}}, names))
	assert.Equal(t, []string{
		"閉じていない（作業中か、閉じ損ねている）",
		"commitAt が2回打刻されている（段の間には最初の時刻を使う）",
		"planApprovedAt が commitAt より後に打刻されている",
	}, findings(closedloop.Window{Opened: 1000, Marks: map[string][]int64{"planApprovedAt": {8000}, "commitAt": {2000, 3000}}}, names))
}

func Test_sendDry(t *testing.T) {
	t.Parallel()
	t.Run("宛先と label と題と本文を、gh を起動せず、何も書かずに出す", func(t *testing.T) {
		t.Parallel()
		st := newRepo(t)
		closedWindow(t, st, "s1", workTranscript(t))
		repo, err := filepath.EvalSymlinks(st.Repo)
		require.NoError(t, err)
		putStaged(t, st, "planApprovedAt", "-\t-\n\n"+repo+"\n")
		before := []map[string]string{snapshot(t, st.Root), snapshot(t, st.Repo)}
		f := newFake()
		var out bytes.Buffer
		require.NoError(t, sendDry(st, loadConfig(t, st), f.run, &out))
		for _, want := range []string{
			"宛先: github.com/someone/downstream\n", "\n[feedback] w", "\nlabel の候補: feedback, feedback/tooling, feedback/ai-misread\n",
			"\ntool_failures: 1\n", "\n送る予定の窓 1件\n",
		} {
			assert.Contains(t, out.String(), want)
		}
		assertNoLeak(t, out.String(), f.calls, []string{"secret prompt", twelveDigits, st.Repo})
		assert.Equal(t, before, []map[string]string{snapshot(t, st.Root), snapshot(t, st.Repo)}, "何も書かない")
		assert.NotContains(t, out.String(), "planApprovedAt", "一時置きの打刻は含まない")
		assert.NotContains(t, out.String(), "途中で止まった窓")
		for _, c := range f.calls {
			assert.Equal(t, "git", c[0])
		}
	})
	t.Run("origin が解けなければ、宛先なしとして本文は出す", func(t *testing.T) {
		t.Parallel()
		st := newRepo(t)
		closedWindow(t, st, "s1", workTranscript(t))
		var out bytes.Buffer
		run := func([]byte, string, ...string) ([]byte, error) { return nil, errors.New("no origin") }
		require.NoError(t, sendDry(st, loadConfig(t, st), run, &out))
		assert.Contains(t, out.String(), "宛先: なし（")
		assert.Contains(t, out.String(), blockStart)
	})
	t.Run("途中で止まった窓は、Issue が在るかを先に確かめると添える", func(t *testing.T) {
		t.Parallel()
		st := newRepo(t)
		ev := closedloop.Event{Kind: closedloop.EventSessionStart, Agent: "codex", SessionID: "s2", Source: "startup"}
		require.NoError(t, st.OnEvent(ev, false))
		ev.Kind = closedloop.EventSessionEnd
		require.NoError(t, st.OnEvent(ev, false))
		ws, err := st.Windows()
		require.NoError(t, err)
		require.NoError(t, writeIndex(st.Root, map[string]indexEntry{ws[0].ID: {State: stateSending}}))
		var out bytes.Buffer
		require.NoError(t, sendDry(st, loadConfig(t, st), newFake().run, &out))
		assert.Contains(t, out.String(), ws[0].ID+" は前の送出が途中で止まった窓", "本文を組まない窓でも添える")
		assert.Contains(t, out.String(), "送る予定の窓 0件")
	})
	t.Run("送出済みの窓と、中身の無い窓は出さない", func(t *testing.T) {
		t.Parallel()
		st := newRepo(t)
		closedWindow(t, st, "s1", workTranscript(t))
		ws, err := st.Windows()
		require.NoError(t, err)
		sd := sender{st: st, idx: map[string]indexEntry{}}
		require.NoError(t, sd.record(ws[0].ID, indexEntry{State: stateSent, Issue: 1}))
		ev := closedloop.Event{Kind: closedloop.EventSessionStart, Agent: "codex", SessionID: "s2", Source: "startup"}
		require.NoError(t, st.OnEvent(ev, false))
		ev.Kind = closedloop.EventSessionEnd
		require.NoError(t, st.OnEvent(ev, false))
		var out bytes.Buffer
		require.NoError(t, sendDry(st, loadConfig(t, st), newFake().run, &out))
		assert.Contains(t, out.String(), "送る予定の窓 0件")
		assert.NotContains(t, out.String(), blockStart)
	})
}
