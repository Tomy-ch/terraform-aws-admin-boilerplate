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

	for name, c := range map[string]struct {
		texts []string
		want  counts
	}{
		"人の文の後に差し込まれた文があっても、依頼として数える": {[]string{"please", "<system-reminder>x"}, counts{prompts: 1}},
		"人の文が2つあっても、1行の依頼は1件":         {[]string{"a", "b"}, counts{prompts: 1}},
		"最後の文が割り込みの印なら、割り込みだけを数える":    {[]string{"a", interruptPrefix + "]"}, counts{interrupts: 1}},
		"割り込みの印が最後でなければ、割り込みに数えない":    {[]string{interruptPrefix + "]", "a"}, counts{prompts: 1}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			blocks := make([]contentBlock, 0, len(c.texts))
			for _, s := range c.texts {
				blocks = append(blocks, contentBlock{Type: "text", Text: s})
			}
			var got counts
			countUser(&got, transcriptLine{}, "", blocks)
			assert.Equal(t, c.want, got)
		})
	}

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
			{Number: 2, State: "CLOSED", StateReason: reasonCompleted, CreatedAt: *at(35), ClosedAt: at(30)},
			{Number: 3, State: "CLOSED", StateReason: reasonCompleted, CreatedAt: *at(25), ClosedAt: at(24)},
			// 5日前に閉じた: まだ待ち。作られたのは #2 と #3 の close の14日より後なので、どちらも後の再発に数える。
			{Number: 4, State: "CLOSED", StateReason: reasonCompleted, CreatedAt: *at(9), ClosedAt: at(5)},
		}
		r := categoryRowFor("bug", list, period{from: *at(10), to: now})
		assert.Equal(t, categoryRow{name: "bug", created: 1, total: 4, open: 1, measured: 2, recurred: 1, later: 2, waiting: 1}, r)
	})

	t.Run("Issue が無ければ件数はすべて0", func(t *testing.T) {
		t.Parallel()

		assert.Equal(t, categoryRow{name: "none"}, categoryRowFor("none", nil, period{to: now}))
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
		"origin.kind が human でなければ、普通の文でも人の文でない": {line("task-notification", ""), "done", false},
		"origin.kind は promptSource より先に決める":     {line("task-notification", "typed"), "done", false},
		"typed は人の文":                {line("", "typed"), "x", true},
		"suggestion_accepted は人の文":  {line("", "suggestion_accepted"), "x", true},
		"queued は人の文":               {line("", "queued"), "x", true},
		"知らない promptSource は人の文でない": {line("", "system"), "x", false},
		"圧縮の要約は、出所が human でも人の文でない": {func() transcriptLine {
			l := line("human", "typed")
			l.IsCompactSummary = true
			return l
		}(), "x", false},
		"出所の欄が無く目印も無ければ人の文":                {transcriptLine{}, "please", true},
		"文の途中に在る頭の目印では外さない":                {transcriptLine{}, "ログの <bash-stdout> を読んで", true},
		"文の途中に在る <command-message> では外さない": {transcriptLine{}, "ログの <command-message> を読んで", true},
		"頭の目印の前の空白は無視する":                   {transcriptLine{}, "\n <bash-stdout>x", false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, c.want, humanText(c.l, c.text))
		})
	}
	for _, m := range []string{
		"<task-notification>", "<local-command-caveat>", "<command-name>", "<system-reminder>",
		"This session is being continued from a previous conversation",
		"<command-message>", "<bash-input>", "<bash-stdout>", "<bash-stderr>", "<local-command-stdout>", "<local-command-stderr>",
		"[Subagent hand-back]", "Another Claude session sent a message:",
	} {
		t.Run("出所が人の行でも、頭に在れば外し、途中なら外さない: "+m, func(t *testing.T) {
			t.Parallel()
			for _, l := range []transcriptLine{line("human", ""), line("", "typed"), line("human", "typed")} {
				assert.False(t, humanText(l, "\n"+m+"x"), "%+v", l)
				assert.False(t, humanText(l, m), "%+v", l)
				assert.True(t, humanText(l, "ログの "+m+" を読んで"), "%+v", l)
			}
		})
	}
	for _, m := range []string{
		"<task-notification>", "<local-command-caveat>", "<command-name>", "<system-reminder>",
		"This session is being continued from a previous conversation",
	} {
		t.Run("出所の欄が無い行は、途中に在っても外す: "+m, func(t *testing.T) {
			t.Parallel()
			assert.False(t, humanText(transcriptLine{}, "a "+m))
		})
	}
	for _, p := range []string{
		"<command-message>", "<bash-input>", "<bash-stdout>", "<bash-stderr>", "<local-command-stdout>", "<local-command-stderr>",
		"[Subagent hand-back]", "Another Claude session sent a message:",
	} {
		t.Run("出所の欄が無い行は、頭に在れば外す: "+p, func(t *testing.T) {
			t.Parallel()
			assert.False(t, humanText(transcriptLine{}, p+"x"))
		})
	}
}
