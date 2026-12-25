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
	other := strings.Replace(testID, "a1b2c3d4", "ffffffff", 1)
	mark := "<!-- closed-loop window=" + testID + " -->\n"
	for name, c := range map[string][2]string{
		"client が一覧の外": {"client: claude", "client: other"},
		"client に行を足す": {"client: claude", "client: claude\nclient: codex"},
		"窓がパス":         {"window_id: " + testID, "window_id: /home/user/project"},
		"件数が12桁":       {"prompts: 2", "prompts: " + twelveDigits},
		"件数が7桁":        {"prompts: 2", "prompts: 1234567"},
		"件数の行が欠ける":     {"tool_calls: 3\n", ""},
		"時刻が11桁":       {"opened_at: 1798106400", "opened_at: 12345678901"},
		"知らないキー":       {"phases:\n", "branch: feature/x\nphases:\n"},
		"キーの並びが違う":     {"prompts: 2\ntool_calls: 3\n", "tool_calls: 3\nprompts: 2\n"},
		"段の名前の形":       {"to: commitAt", "to: commit"},
		"段の余分な欄":       {"sec: 1200", "sec: 1200, note: x"},
		"段の秒が10桁":      {"sec: 1200", "sec: 1234567890"},
		"段が無い":         {body[strings.Index(body, "phases:\n")+len("phases:\n"):], "```\n"},
		"囲みの印が違う":      {"yaml closed-loop", "yaml"},
		"囲みの後の自由な文":    {"2400}\n```\n", "2400}\n```\nメモ\n"},
		"囲みの前の自由な文":    {mark, mark + "メモ\n"},
		"識別行が2つ":       {mark, mark + mark},
		"囲みが2つ":        {"2400}\n```\n", "2400}\n```\n" + strings.TrimPrefix(body, mark)},
		"識別行の窓が違う":     {mark, strings.Replace(mark, testID, other, 1)},
		"囲みの窓が違う":      {"window_id: " + testID, "window_id: " + other},
		"改行で終わらない":     {"2400}\n```\n", "2400}\n```"},
	} {
		t.Run(name+"本文は送らない", func(t *testing.T) {
			t.Parallel()
			require.Equal(t, 1, strings.Count(body, c[0]), "置き換える所は1つ")
			require.ErrorIs(t, validate(title, strings.Replace(body, c[0], c[1], 1)), errBody)
		})
	}
	for _, bad := range []string{"[feedback] " + twelveDigits, title + " extra", "[feedback] " + other, "closed-loop: 窓 " + testID} {
		require.ErrorIs(t, validate(bad, body), errBody, bad)
	}
}
