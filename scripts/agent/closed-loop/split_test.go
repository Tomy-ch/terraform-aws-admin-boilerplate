package main

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func lineWith(typ, content string) transcriptLine {
	l := transcriptLine{Type: typ}
	l.Message.Content = json.RawMessage(content)
	return l
}

func Test_lineContent(t *testing.T) {
	t.Parallel()

	t.Run("文字列の content は文字列として返し、ブロックを返さない", func(t *testing.T) {
		t.Parallel()

		text, blocks, err := lineContent(lineWith("user", `"hello"`))
		require.NoError(t, err)
		assert.Equal(t, "hello", text)
		assert.Nil(t, blocks)
	})

	t.Run("配列の content はブロックとして返す", func(t *testing.T) {
		t.Parallel()

		text, blocks, err := lineContent(lineWith("assistant", `[{"type":"tool_use"},{"type":"text","text":"x"}]`))
		require.NoError(t, err)
		assert.Empty(t, text)
		assert.Equal(t, []contentBlock{{Type: "tool_use"}, {Type: "text", Text: "x"}}, blocks)
	})

	t.Run("content が無いか null なら errTranscript", func(t *testing.T) {
		t.Parallel()

		for _, c := range []string{"", " ", "null"} {
			_, _, err := lineContent(lineWith("user", c))
			require.ErrorIs(t, err, errTranscript, c)
		}
	})

	t.Run("文字列でも配列でもなければ errTranscript", func(t *testing.T) {
		t.Parallel()

		_, _, err := lineContent(lineWith("user", `{"a":1}`))
		require.ErrorIs(t, err, errTranscript)
	})
}

func Test_countUser(t *testing.T) {
	t.Parallel()

	t.Run("文字列の依頼は依頼として数える", func(t *testing.T) {
		t.Parallel()

		var c counts
		countUser(&c, transcriptLine{}, "please", nil)
		assert.Equal(t, counts{prompts: 1}, c)
	})

	t.Run("割り込みの印で始まる文字列は割り込みとして数え、依頼に数えない", func(t *testing.T) {
		t.Parallel()

		var c counts
		countUser(&c, transcriptLine{}, interruptPrefix+"]", nil)
		assert.Equal(t, counts{interrupts: 1}, c)
	})

	t.Run("道具の結果の誤りを数え、text のブロックがあれば依頼として数える", func(t *testing.T) {
		t.Parallel()

		var c counts
		countUser(&c, transcriptLine{}, "", []contentBlock{{Type: "tool_result", IsError: true}, {Type: "tool_result"}, {Type: "text", Text: "next"}})
		assert.Equal(t, counts{toolFailures: 1, prompts: 1}, c)
	})

	t.Run("空の文字列は依頼に数えない", func(t *testing.T) {
		t.Parallel()

		var c counts
		countUser(&c, transcriptLine{}, "", nil)
		assert.Equal(t, counts{}, c)
	})

	t.Run("本文が空の text のブロックは依頼に数えない", func(t *testing.T) {
		t.Parallel()

		var c counts
		countUser(&c, transcriptLine{}, "", []contentBlock{{Type: "text"}})
		assert.Equal(t, counts{}, c)
	})

	t.Run("道具の結果だけの行は依頼に数えない", func(t *testing.T) {
		t.Parallel()

		var c counts
		countUser(&c, transcriptLine{}, "", []contentBlock{{Type: "tool_result"}})
		assert.Equal(t, counts{}, c)
	})
}

func Test_categoryRowFor(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC)
	at := func(daysAgo int) *time.Time {
		v := now.Add(-time.Duration(daysAgo) * 24 * time.Hour)
		return &v
	}

	t.Run("開いている数・測った close・再発・待ちを数える", func(t *testing.T) {
		t.Parallel()

		list := []feedbackIssue{
			{Number: 1, State: "OPEN", CreatedAt: *at(40)},
			// 30日前に閉じ、その14日の間（25日前）に同じ分類の Issue が作られた: 測って再発。
			{Number: 2, State: "CLOSED", CreatedAt: *at(35), ClosedAt: at(30)},
			{Number: 3, State: "CLOSED", CreatedAt: *at(25), ClosedAt: at(24)},
			// 5日前に閉じた: まだ待ち。作られたのは #3 の close の14日の後なので、#3 の再発に数えない。
			{Number: 4, State: "CLOSED", CreatedAt: *at(9), ClosedAt: at(5)},
		}
		r := categoryRowFor("bug", list, now)
		assert.Equal(t, categoryRow{name: "bug", total: 4, open: 1, measured: 2, recurred: 1, waiting: 1}, r)
	})

	t.Run("Issue が無ければ件数はすべて0", func(t *testing.T) {
		t.Parallel()

		assert.Equal(t, categoryRow{name: "none"}, categoryRowFor("none", nil, now))
	})
}

func Test_humanText(t *testing.T) {
	t.Parallel()
	line := func(kind, source string) transcriptLine {
		l := transcriptLine{PromptSource: source}
		l.Origin.Kind = kind
		return l
	}
	for name, c := range map[string]struct {
		l    transcriptLine
		text string
		want bool
	}{
		"origin.kind が human なら、差し込みの目印を含む文でも人の文": {line("human", ""), "<system-reminder> とは何か", true},
		"origin.kind が human でなければ、普通の文でも人の文でない":  {line("task-notification", ""), "done", false},
		"origin.kind は promptSource より先に決める":      {line("task-notification", "typed"), "done", false},
		"typed は人の文":                {line("", "typed"), "x", true},
		"suggestion_accepted は人の文":  {line("", "suggestion_accepted"), "x", true},
		"queued は人の文":               {line("", "queued"), "x", true},
		"知らない promptSource は人の文でない": {line("", "system"), "x", false},
		"圧縮の要約は、出所が human でも人の文でない": {func() transcriptLine {
			l := line("human", "typed")
			l.IsCompactSummary = true
			return l
		}(), "x", false},
		"出所の欄が無く目印も無ければ人の文": {transcriptLine{}, "please", true},
		"文の途中に在る頭の目印では外さない": {transcriptLine{}, "ログの <bash-stdout> を読んで", true},
		"頭の目印の前の空白は無視する":    {transcriptLine{}, "\n <bash-stdout>x", false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, c.want, humanText(c.l, c.text))
		})
	}
	for _, m := range injectedMarkers {
		t.Run("出所の欄が無い行は、途中に在っても外す: "+m, func(t *testing.T) {
			t.Parallel()
			assert.False(t, humanText(transcriptLine{}, "a "+m))
		})
	}
	for _, p := range injectedPrefixes {
		t.Run("出所の欄が無い行は、頭に在れば外す: "+p, func(t *testing.T) {
			t.Parallel()
			assert.False(t, humanText(transcriptLine{}, p+"x"))
		})
	}
}
