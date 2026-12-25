package main

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const testID = "w20261223T100000Z-a1b2c3d4"

func sampleSummary() summary {
	return summary{
		id: testID, agent: "claude", opened: 1798106400, closed: 1798110000, marked: true,
		phases: []phase{{from: "openedAt", to: "commitAt", sec: 1200}, {from: "commitAt", to: "closedAt", sec: 2400}},
		counts: counts{known: true, prompts: 2, toolCalls: 3, toolFailures: 1},
		labels: []string{"feedback", "feedback/tooling"},
	}
}

func Test_render(t *testing.T) {
	t.Parallel()
	head := "<!-- closed-loop window=" + testID + " -->\n```yaml closed-loop\nwindow_id: " + testID +
		"\nclient: claude\nopened_at: 1798106400\nclosed_at: 1798110000\n"
	tail := "phases:\n  - {from: openedAt, to: commitAt, sec: 1200}\n  - {from: commitAt, to: closedAt, sec: 2400}\n```\n"
	t.Run("決まった形の題と本文を組む", func(t *testing.T) {
		t.Parallel()
		title, body := render(sampleSummary())
		assert.Equal(t, "[feedback] "+testID, title)
		assert.Equal(t, head+"prompts: 2\ntool_calls: 3\ntool_failures: 1\ninterrupts: 0\n"+tail, body)
		require.NoError(t, validate(title, body))
	})
	t.Run("件数が欠測なら、0 と書かずに行を省く", func(t *testing.T) {
		t.Parallel()
		s := sampleSummary()
		s.counts = counts{}
		title, body := render(s)
		assert.Equal(t, head+tail, body)
		require.NoError(t, validate(title, body))
	})
	t.Run("前後した打刻の負の秒数も送れる形", func(t *testing.T) {
		t.Parallel()
		s := sampleSummary()
		s.phases[0].sec = -5
		title, body := render(s)
		assert.Contains(t, body, "sec: -5}")
		require.NoError(t, validate(title, body))
	})
	t.Run("transcript の本文・パス・12桁の数字は本文に出ない", func(t *testing.T) {
		t.Parallel()
		st := newRepo(t)
		closedWindow(t, st, "s1", workTranscript(t))
		ws, err := st.Windows()
		require.NoError(t, err)
		title, body := render(summarize(ws[0], loadConfig(t, st)))
		require.NoError(t, validate(title, body))
		for _, leak := range []string{"secret", "/home", twelveDigits, ws[0].Transcript, "s1"} {
			assert.NotContains(t, title+body, leak)
		}
	})
}

func Test_validate(t *testing.T) {
	t.Parallel()
	title, body := render(sampleSummary())
	require.NoError(t, validate(title, body))
	for name, bad := range map[string]string{
		"引用":          "> secret prompt text",
		"パス":          "window_id: /home/user/project",
		"12桁の数字":      "prompts: " + twelveDigits,
		"7桁の件数":       "prompts: 1234567",
		"11桁の時刻":      "opened_at: 12345678901",
		"知らないキー":      "branch: feature/x",
		"見出し":         "## 会話",
		"自由な文":        "メモ: 何でも",
		"知らない client": "client: other",
		"段の名前の形":      "  - {from: commit, to: closedAt, sec: 1}",
		"段の余分な欄":      "  - {from: commitAt, to: closedAt, sec: 1, note: x}",
		"別の囲み":        "```sh",
		"空行":          "",
	} {
		t.Run(name+"の行を足した本文は送らない", func(t *testing.T) {
			t.Parallel()
			require.ErrorIs(t, validate(title, body+bad+"\n"), errBody)
		})
	}
	t.Run("題の形の外と、改行で終わらない本文は送らない", func(t *testing.T) {
		t.Parallel()
		require.ErrorIs(t, validate("[feedback] "+twelveDigits, body), errBody)
		require.ErrorIs(t, validate(title+" extra", body), errBody)
		require.ErrorIs(t, validate(title, strings.TrimSuffix(body, "\n")), errBody)
	})
}

func Test_matchesAny(t *testing.T) {
	t.Parallel()
	assert.True(t, matchesAny("phases:"))
	assert.True(t, matchesAny("  - {from: openedAt, to: closedAt, sec: 1}"))
	assert.False(t, matchesAny("- {from: openedAt, to: closedAt, sec: 1}"))
	assert.False(t, matchesAny("phases: "))
}
