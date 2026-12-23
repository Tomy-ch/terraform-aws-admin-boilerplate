package main

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"terraform-aws-boilerplate/scripts/lib/closedloop"
)

const testID = "w20261223T100000Z-a1b2c3d4"

func sampleSummary() summary {
	return summary{
		id: testID, agent: "claude", minutes: 60,
		marks:  map[string][]int64{"commitAt": {20, 45}},
		counts: counts{known: true, prompts: 2, toolCalls: 3, toolFailures: 1},
		labels: []string{"feedback", "feedback/tooling"},
	}
}

func Test_render(t *testing.T) {
	t.Parallel()
	cfg := closedloop.Config{Marks: []string{"planApprovedAt", "commitAt"}}
	t.Run("決まった形の題と本文を組む", func(t *testing.T) {
		t.Parallel()
		title, body := render(sampleSummary(), cfg)
		assert.Equal(t, "closed-loop: 窓 "+testID, title)
		for _, want := range []string{
			"<!-- closed-loop window=" + testID + " -->\n",
			"- 長さ（分）: 60\n",
			"- planApprovedAt: 欠測\n",
			"- commitAt: 20 45\n",
			"- ツールの失敗: 1\n",
			"- 中断: 0\n",
			"- feedback/tooling\n",
		} {
			assert.Contains(t, body, want)
		}
		require.NoError(t, validate(title, body))
	})
	t.Run("段の時刻は20個ずつ行に分け、21個目は同じ名前の次の行に続ける", func(t *testing.T) {
		t.Parallel()
		s := sampleSummary()
		s.marks = map[string][]int64{"commitAt": make([]int64, 21)}
		title, body := render(s, cfg)
		assert.Contains(t, body, "- commitAt: "+strings.TrimSpace(strings.Repeat("0 ", 20))+"\n- commitAt: 0\n")
		require.NoError(t, validate(title, body))
	})
	t.Run("件数が欠測なら欠測と書く", func(t *testing.T) {
		t.Parallel()
		s := sampleSummary()
		s.counts = counts{}
		title, body := render(s, cfg)
		assert.Contains(t, body, "- 利用者の発話: 欠測\n")
		require.NoError(t, validate(title, body))
	})
	t.Run("transcript の本文・パス・12桁の数字は本文に出ない", func(t *testing.T) {
		t.Parallel()
		st := newRepo(t)
		closedWindow(t, st, "s1", workTranscript(t))
		ws, err := st.Windows()
		require.NoError(t, err)
		title, body := render(summarize(ws[0], loadConfig(t, st)), loadConfig(t, st))
		require.NoError(t, validate(title, body))
		for _, leak := range []string{"secret", "/home", twelveDigits, ws[0].Transcript, "s1"} {
			assert.NotContains(t, title+body, leak)
		}
	})
}

func Test_validate(t *testing.T) {
	t.Parallel()
	title, body := render(sampleSummary(), closedloop.Config{Marks: []string{"commitAt"}})
	require.NoError(t, validate(title, body))
	for name, bad := range map[string]string{
		"引用":          "> secret prompt text",
		"パス":          "- 窓: `/home/user/project`",
		"12桁の数字":      "- 利用者の発話: " + twelveDigits,
		"7桁の数字":       "- 利用者の発話: 1234567",
		"知らない見出し":     "## 会話",
		"自由な文":        "- メモ: 何でも",
		"feedback の外": "- bug",
		"段の名前の形":      "- commit: 1",
		"段の21個目":      "- commitAt: " + strings.TrimSpace(strings.Repeat("1 ", 21)),
	} {
		t.Run(name+"の行を足した本文は送らない", func(t *testing.T) {
			t.Parallel()
			require.ErrorIs(t, validate(title, body+bad+"\n"), errBody)
		})
	}
	t.Run("題の形の外と、改行で終わらない本文は送らない", func(t *testing.T) {
		t.Parallel()
		require.ErrorIs(t, validate("closed-loop: 窓 "+twelveDigits, body), errBody)
		require.ErrorIs(t, validate(title+" extra", body), errBody)
		require.ErrorIs(t, validate(title, strings.TrimSuffix(body, "\n")), errBody)
	})
}

func Test_matchesAny(t *testing.T) {
	t.Parallel()
	assert.True(t, matchesAny("## 件数"))
	assert.True(t, matchesAny("- commitAt: 1 2 3"))
	assert.False(t, matchesAny("- commitAt: 1,2"))
	assert.False(t, matchesAny("## 件数 "))
}
