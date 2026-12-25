package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"scripts/lib/closedloop"
)

func Test_phasesOf(t *testing.T) {
	t.Parallel()
	names := []string{"planApprovedAt", "commitAt", "mergedAt"}
	ms := func(sec int64) int64 { return t0.UnixMilli() + sec*1000 }
	t.Run("段は設定の並びで、最初の打刻を使い、無い段と設定に無い段を飛ばす", func(t *testing.T) {
		t.Parallel()
		w := closedloop.Window{Opened: ms(0), Closed: ms(100), Marks: map[string][]int64{
			"mergedAt": {ms(90)}, "planApprovedAt": {ms(30), ms(10)}, "otherAt": {ms(5)},
		}}
		assert.Equal(t, []phase{{"openedAt", "planApprovedAt", 10}, {"planApprovedAt", "mergedAt", 80}, {"mergedAt", "closedAt", 10}}, phasesOf(w, names))
	})
	t.Run("前後した打刻は並べ直さず、負の秒数にする", func(t *testing.T) {
		t.Parallel()
		w := closedloop.Window{Opened: ms(0), Closed: ms(100), Marks: map[string][]int64{"planApprovedAt": {ms(50)}, "commitAt": {ms(20)}}}
		assert.Equal(t, []phase{{"openedAt", "planApprovedAt", 50}, {"planApprovedAt", "commitAt", -30}, {"commitAt", "closedAt", 80}}, phasesOf(w, names))
	})
	t.Run("開いた窓は閉じた時刻へつながず、打刻が無ければ空", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, []phase{{"openedAt", "commitAt", 20}}, phasesOf(closedloop.Window{Opened: ms(0), Marks: map[string][]int64{"commitAt": {ms(20)}}}, names))
		assert.Empty(t, phasesOf(closedloop.Window{Opened: ms(0)}, names))
	})
}

func Test_epochSec(t *testing.T) {
	t.Parallel()
	assert.Equal(t, int64(1), epochSec(1999), "1秒に満たない分は捨てる")
}

func Test_summarize(t *testing.T) {
	t.Parallel()
	t.Run("Claude の窓は時刻と段の間と件数と分類を持つ", func(t *testing.T) {
		t.Parallel()
		st := newRepo(t)
		closedWindow(t, st, "s1", workTranscript(t))
		ws, err := st.Windows()
		require.NoError(t, err)
		s := summarize(ws[0], loadConfig(t, st))
		assert.Equal(t, t0.Unix(), s.opened)
		assert.Equal(t, t0.Add(time.Hour).Unix(), s.closed)
		assert.True(t, s.marked)
		assert.Equal(t, []phase{{"openedAt", "commitAt", 1200}, {"commitAt", "closedAt", 2400}}, s.phases)
		assert.Equal(t, counts{known: true, prompts: 2, toolCalls: 2, toolFailures: 1, interrupts: 1}, s.counts)
		assert.Equal(t, []string{"feedback", "feedback/tooling", "feedback/ai-misread"}, s.labels)
	})
	t.Run("Codex の窓は件数を欠測にし、transcript を読まない", func(t *testing.T) {
		t.Parallel()
		readable := workTranscript(t)
		w := closedloop.Window{ID: "w20261223T100000Z-a1b2c3d4", Agent: "codex", SessionID: testSession, Transcript: readable, Opened: t0.UnixMilli(), Closed: t0.Add(time.Hour).UnixMilli()}
		s := summarize(w, closedloop.Config{Marks: []string{"commitAt"}})
		assert.False(t, s.counts.known)
		assert.False(t, s.marked)
		assert.Equal(t, []phase{{"openedAt", "closedAt", 3600}}, s.phases)
		assert.Equal(t, []string{"feedback"}, s.labels)
	})
	t.Run("transcript が読めなければ件数は欠測", func(t *testing.T) {
		t.Parallel()
		w := closedloop.Window{ID: "w20261223T100000Z-a1b2c3d4", Agent: "claude", SessionID: testSession, Transcript: filepath.Join(t.TempDir(), testSession+".jsonl"), Opened: 0, Closed: 600_000}
		assert.False(t, summarize(w, closedloop.Config{}).counts.known)
	})
}

func Test_classify(t *testing.T) {
	t.Parallel()
	rules := []closedloop.Rule{
		{Signal: "toolFailures", Min: 2, Label: "feedback/tooling"},
		{Signal: "interrupts", Min: 1, Label: "feedback/tooling"},
	}
	for name, c := range map[string]struct {
		in   counts
		want []string
	}{
		"件数が欠測なら feedback だけ": {counts{toolFailures: 9}, []string{"feedback"}},
		"min の1つ手前では付けない":     {counts{known: true, toolFailures: 1}, []string{"feedback"}},
		"min ちょうどで付ける":        {counts{known: true, toolFailures: 2}, []string{"feedback", "feedback/tooling"}},
		"2つの規則が同じ label なら1つ": {counts{known: true, toolFailures: 2, interrupts: 1}, []string{"feedback", "feedback/tooling"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, c.want, classify(c.in, rules))
		})
	}
}

func Test_countTranscript(t *testing.T) {
	t.Parallel()
	from, to := t0, t0.Add(time.Hour)
	t.Run("開始ちょうどの行は数え、その手前は数えない", func(t *testing.T) {
		t.Parallel()
		path := writeTranscript(t, []tline{
			{at: -1, typ: "user", content: "before"},
			{at: 0, typ: "assistant", content: []map[string]any{{"type": "tool_use"}}},
		})
		c, err := countTranscript(path, testSession, from, to)
		require.NoError(t, err)
		assert.Equal(t, counts{known: true, toolCalls: 1}, c)
	})
	t.Run("終了ちょうどの行は数えず、その手前は数える", func(t *testing.T) {
		t.Parallel()
		path := writeTranscript(t, []tline{
			{at: 59, typ: "assistant", content: []map[string]any{{"type": "tool_use"}}},
			{at: 60, typ: "user", content: "at close"},
		})
		c, err := countTranscript(path, testSession, from, to)
		require.NoError(t, err)
		assert.Equal(t, counts{known: true, toolCalls: 1}, c)
	})
	t.Run("境界はミリ秒で判定する", func(t *testing.T) {
		t.Parallel()
		at := t0.Add(10*time.Second + 500*time.Millisecond)
		path := filepath.Join(t.TempDir(), testSession+".jsonl")
		var lines strings.Builder
		for _, d := range []time.Duration{-time.Millisecond, 0, time.Millisecond} {
			lines.WriteString(`{"type":"assistant","sessionId":"` + testSession + `","timestamp":"` + at.Add(d).Format(time.RFC3339Nano) + `","message":{"content":[{"type":"tool_use"}]}}` + "\n")
		}
		require.NoError(t, os.WriteFile(path, []byte(lines.String()), 0o600))
		from, err := countTranscript(path, testSession, at, at.Add(time.Hour))
		require.NoError(t, err)
		assert.Equal(t, 2, from.toolCalls, "開始の1ミリ秒前は数えない")
		to, err := countTranscript(path, testSession, t0, at)
		require.NoError(t, err)
		assert.Equal(t, 1, to.toolCalls, "終了ちょうどと1ミリ秒後は数えない")
	})
	t.Run("subagent の行は数えない", func(t *testing.T) {
		t.Parallel()
		path := writeTranscript(t, []tline{{at: 6, typ: "assistant", content: []map[string]any{{"type": "tool_use"}}, side: true}})
		c, err := countTranscript(path, testSession, from, to)
		require.NoError(t, err)
		assert.Equal(t, counts{known: true}, c)
	})
	t.Run("実行環境が差し込んだ文を発話に数えず、人が打った文だけを数える", func(t *testing.T) {
		t.Parallel()
		path := writeTranscript(t, []tline{
			{at: 1, typ: "user", content: "x", extra: map[string]any{"origin": map[string]any{"kind": "task-notification"}, "promptSource": "system"}},
			{at: 2, typ: "user", content: "x", extra: map[string]any{"isCompactSummary": true}},
			{at: 3, typ: "user", content: "<command-name>/x</command-name>"},
			{at: 4, typ: "user", content: "<local-command-stdout>x</local-command-stdout>"},
			{at: 5, typ: "user", content: "x", extra: map[string]any{"origin": map[string]any{"kind": "human"}, "promptSource": "typed"}},
			{at: 6, typ: "user", content: "<command-message>x</command-message>\n<command-name>/x</command-name>", extra: map[string]any{"origin": map[string]any{"kind": "human"}}},
		})
		c, err := countTranscript(path, testSession, from, to)
		require.NoError(t, err)
		assert.Equal(t, counts{known: true, prompts: 1}, c)
	})
	t.Run("出所は origin.kind と promptSource のどちらか片方だけでも読み、食い違えば origin.kind で決める", func(t *testing.T) {
		t.Parallel()
		kind := func(k string) map[string]any { return map[string]any{"kind": k} }
		for name, c := range map[string]struct {
			extra map[string]any
			want  int
		}{
			"origin だけ、人でない":       {map[string]any{"origin": kind("task-notification")}, 0},
			"promptSource だけ、人でない": {map[string]any{"promptSource": "system"}, 0},
			"食い違い、origin は人":       {map[string]any{"origin": kind("human"), "promptSource": "system"}, 1},
			"食い違い、origin は人でない":    {map[string]any{"origin": kind("task-notification"), "promptSource": "typed"}, 0},
		} {
			got, err := countTranscript(writeTranscript(t, []tline{{at: 1, typ: "user", content: "x", extra: c.extra}}), testSession, from, to)
			assert.NoError(t, err, name)
			assert.Equal(t, counts{known: true, prompts: c.want}, got, name)
		}
	})
	t.Run("作業ディレクトリの違う行も、同じ session なら数える", func(t *testing.T) {
		t.Parallel()
		c, err := countTranscript(writeTranscript(t, []tline{
			{at: 1, typ: "user", content: "x", extra: map[string]any{"cwd": "/work/a"}},
			{at: 2, typ: "user", content: "x", extra: map[string]any{"cwd": "/work/b"}},
		}), testSession, from, to)
		require.NoError(t, err)
		assert.Equal(t, counts{known: true, prompts: 2}, c)
	})
	toolUse := []map[string]any{{"type": "tool_use"}}
	other := map[string]any{"sessionId": "other"}
	for name, l := range map[string]tline{
		"別の session の user の行":      {typ: "user", content: "x", extra: other},
		"別の session の assistant の行": {typ: "assistant", content: toolUse, extra: other},
		"sessionId の欄が無い行":          {typ: "assistant", content: toolUse, drop: "sessionId"},
		"sessionId が null の行":       {typ: "assistant", content: toolUse, extra: map[string]any{"sessionId": nil}},
	} {
		t.Run(name+"が窓の中に在れば、ほかの行も数えずに errTranscript", func(t *testing.T) {
			t.Parallel()
			l.at = 2
			c, err := countTranscript(writeTranscript(t, []tline{{at: 1, typ: "user", content: "x"}, l}), testSession, from, to)
			require.ErrorIs(t, err, errTranscript)
			assert.Equal(t, counts{}, c)
		})
	}
	t.Run("最初の行でも、sessionId が null の user の行なら errTranscript", func(t *testing.T) {
		t.Parallel()
		path := writeTranscript(t, []tline{{at: 1, typ: "user", content: "x", extra: map[string]any{"sessionId": nil}}})
		_, err := countTranscript(path, testSession, from, to)
		require.ErrorIs(t, err, errTranscript)
	})
	for name, l := range map[string]tline{
		"窓の外の行":       {at: -1, typ: "user", content: "x", extra: other},
		"system の行":   {at: 1, typ: "system", content: "x", extra: other},
		"subagent の行": {at: 1, typ: "assistant", content: toolUse, side: true, extra: other},
		"isMeta の行":   {at: 1, typ: "user", content: "x", extra: map[string]any{"sessionId": "other", "isMeta": true}},
	} {
		t.Run("数えない行の session は照らさない: "+name, func(t *testing.T) {
			t.Parallel()
			c, err := countTranscript(writeTranscript(t, []tline{l, {at: 2, typ: "user", content: "x"}}), testSession, from, to)
			require.NoError(t, err)
			assert.Equal(t, counts{known: true, prompts: 1}, c)
		})
	}
	t.Run("解釈できない行は errTranscript", func(t *testing.T) {
		t.Parallel()
		bad := filepath.Join(t.TempDir(), testSession+".jsonl")
		require.NoError(t, os.WriteFile(bad, []byte("{\n"), 0o600))
		badContent := writeTranscript(t, []tline{{at: 1, typ: "user", content: 42}})
		for _, p := range []string{bad, badContent} {
			_, err := countTranscript(p, testSession, from, to)
			require.ErrorIs(t, err, errTranscript, p)
		}
	})
}

func Test_openTranscript(t *testing.T) {
	t.Parallel()
	t.Run("session の名前の通常ファイルを開く", func(t *testing.T) {
		t.Parallel()
		f, err := openTranscript(workTranscript(t), testSession)
		require.NoError(t, err)
		require.NoError(t, f.Close())
	})
	t.Run("別の session の名前・拡張子の違い・無いファイルは errTranscript", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		for _, n := range []string{"other.jsonl", testSession + ".txt"} {
			require.NoError(t, os.WriteFile(filepath.Join(dir, n), nil, 0o600))
		}
		for _, p := range []string{
			filepath.Join(dir, "other.jsonl"), filepath.Join(dir, testSession+".txt"), filepath.Join(dir, testSession+".jsonl"),
		} {
			_, err := openTranscript(p, testSession)
			require.ErrorIs(t, err, errTranscript, p)
		}
	})
	t.Run("在るファイルでも、相対の場所なら errTranscript", func(t *testing.T) {
		t.Parallel()
		wd, err := os.Getwd()
		require.NoError(t, err)
		wd, err = filepath.EvalSymlinks(wd)
		require.NoError(t, err)
		rel, err := filepath.Rel(wd, workTranscript(t))
		require.NoError(t, err)
		require.FileExists(t, rel)
		_, err = openTranscript(rel, testSession)
		require.ErrorIs(t, err, errTranscript)
	})
	t.Run("symlink は errTranscript", func(t *testing.T) {
		t.Parallel()
		link := filepath.Join(t.TempDir(), testSession+".jsonl")
		require.NoError(t, os.Symlink(workTranscript(t), link))
		_, err := openTranscript(link, testSession)
		require.ErrorIs(t, err, errTranscript)
	})
	t.Run("ディレクトリは errTranscript", func(t *testing.T) {
		t.Parallel()
		dir := filepath.Join(t.TempDir(), testSession+".jsonl")
		require.NoError(t, os.Mkdir(dir, 0o700))
		_, err := openTranscript(dir, testSession)
		require.ErrorIs(t, err, errTranscript)
	})
	t.Run("書き手のいない名前付きパイプは、待たずに errTranscript", func(t *testing.T) {
		t.Parallel()
		pipe := filepath.Join(t.TempDir(), testSession+".jsonl")
		require.NoError(t, syscall.Mkfifo(pipe, 0o600))
		done := make(chan error, 1)
		go func() {
			_, err := openTranscript(pipe, testSession)
			done <- err
		}()
		select {
		case err := <-done:
			require.ErrorIs(t, err, errTranscript)
		case <-time.After(10 * time.Second):
			t.Fatal("名前付きパイプの書き手を待っています")
		}
	})
}

func Test_countLine(t *testing.T) {
	t.Parallel()
	path := writeTranscript(t, []tline{
		{at: 1, typ: "user", content: []map[string]any{{"type": "tool_result", "is_error": false}}},
		{at: 2, typ: "system", content: "x"},
	})
	c, err := countTranscript(path, testSession, t0, t0.Add(time.Hour))
	require.NoError(t, err)
	assert.Equal(t, counts{known: true}, c, "tool_result だけの user の行は発話でなく、system の行は数えない")
	for _, raw := range []string{`{"x":1}`, `null`, ``} {
		var got counts
		require.ErrorIs(t, countLine(&got, transcriptLine{Type: "user", Message: struct {
			Content json.RawMessage `json:"content"`
		}{Content: json.RawMessage(raw)}}), errTranscript, raw)
	}
}
