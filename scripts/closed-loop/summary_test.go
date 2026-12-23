package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"terraform-aws-boilerplate/scripts/lib/closedloop"
)

func Test_summarize(t *testing.T) {
	t.Parallel()
	t.Run("Claude の窓は段の分と件数と分類を持つ", func(t *testing.T) {
		t.Parallel()
		st := newRepo(t)
		closedWindow(t, st, "s1", workTranscript(t))
		ws, err := st.Windows()
		require.NoError(t, err)
		s := summarize(ws[0], loadConfig(t, st))
		assert.Equal(t, int64(60), s.minutes)
		assert.Equal(t, map[string][]int64{"commitAt": {20}}, s.marks)
		assert.Equal(t, counts{known: true, prompts: 2, toolCalls: 2, toolFailures: 1, interrupts: 1}, s.counts)
		assert.Equal(t, []string{"feedback", "feedback/tooling", "feedback/ai-misread"}, s.labels)
	})
	t.Run("Codex の窓は件数を欠測にし、transcript を読まない", func(t *testing.T) {
		t.Parallel()
		readable := workTranscript(t)
		w := closedloop.Window{ID: "w20261223T100000Z-a1b2c3d4", Agent: "codex", Transcript: readable, Opened: t0.UnixMilli(), Closed: t0.Add(time.Hour).UnixMilli()}
		s := summarize(w, closedloop.Config{Marks: []string{"commitAt"}})
		assert.False(t, s.counts.known)
		assert.Equal(t, []string{"feedback"}, s.labels)
	})
	t.Run("transcript が読めなければ件数は欠測", func(t *testing.T) {
		t.Parallel()
		w := closedloop.Window{ID: "w20261223T100000Z-a1b2c3d4", Agent: "claude", Transcript: filepath.Join(t.TempDir(), "none.jsonl"), Opened: 0, Closed: 600_000}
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
		c, err := countTranscript(path, from, to)
		require.NoError(t, err)
		assert.Equal(t, counts{known: true, toolCalls: 1}, c)
	})
	t.Run("終了ちょうどの行は数えず、その手前は数える", func(t *testing.T) {
		t.Parallel()
		path := writeTranscript(t, []tline{
			{at: 59, typ: "assistant", content: []map[string]any{{"type": "tool_use"}}},
			{at: 60, typ: "user", content: "at close"},
		})
		c, err := countTranscript(path, from, to)
		require.NoError(t, err)
		assert.Equal(t, counts{known: true, toolCalls: 1}, c)
	})
	t.Run("境界はミリ秒で判定する", func(t *testing.T) {
		t.Parallel()
		at := t0.Add(10*time.Second + 500*time.Millisecond)
		path := filepath.Join(t.TempDir(), "ms.jsonl")
		var lines strings.Builder
		for _, d := range []time.Duration{-time.Millisecond, 0, time.Millisecond} {
			lines.WriteString(`{"type":"assistant","timestamp":"` + at.Add(d).Format(time.RFC3339Nano) + `","message":{"content":[{"type":"tool_use"}]}}` + "\n")
		}
		require.NoError(t, os.WriteFile(path, []byte(lines.String()), 0o600))
		from, err := countTranscript(path, at, at.Add(time.Hour))
		require.NoError(t, err)
		assert.Equal(t, 2, from.toolCalls, "開始の1ミリ秒前は数えない")
		to, err := countTranscript(path, t0, at)
		require.NoError(t, err)
		assert.Equal(t, 1, to.toolCalls, "終了ちょうどと1ミリ秒後は数えない")
	})
	t.Run("subagent の行は数えない", func(t *testing.T) {
		t.Parallel()
		path := writeTranscript(t, []tline{{at: 6, typ: "assistant", content: []map[string]any{{"type": "tool_use"}}, side: true}})
		c, err := countTranscript(path, from, to)
		require.NoError(t, err)
		assert.Equal(t, counts{known: true}, c)
	})
	t.Run("相対の場所・拡張子の違い・読めない・解釈できない行は errTranscript", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		bad := filepath.Join(dir, "bad.jsonl")
		require.NoError(t, os.WriteFile(bad, []byte("{\n"), 0o600))
		badContent := writeTranscript(t, []tline{{at: 1, typ: "user", content: 42}})
		txt := filepath.Join(dir, "x.txt")
		data, err := os.ReadFile(workTranscript(t))
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(txt, data, 0o600))
		for _, p := range []string{"rel.jsonl", txt, filepath.Join(dir, "none.jsonl"), bad, badContent} {
			_, err := countTranscript(p, from, to)
			require.ErrorIs(t, err, errTranscript, p)
		}
	})
}

func Test_countLine(t *testing.T) {
	t.Parallel()
	path := writeTranscript(t, []tline{
		{at: 1, typ: "user", content: []map[string]any{{"type": "tool_result", "is_error": false}}},
		{at: 2, typ: "system", content: "x"},
	})
	c, err := countTranscript(path, t0, t0.Add(time.Hour))
	require.NoError(t, err)
	assert.Equal(t, counts{known: true}, c, "tool_result だけの user の行は発話でなく、system の行は数えない")
	for _, raw := range []string{`{"x":1}`, `null`, ``} {
		var got counts
		require.ErrorIs(t, countLine(&got, transcriptLine{Type: "user", Message: struct {
			Content json.RawMessage `json:"content"`
		}{Content: json.RawMessage(raw)}}), errTranscript, raw)
	}
}
