package main

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"scripts/lib/lintreport"
)

const refHeading = "## " + headingText

func Test_scanned_hideHeading(t *testing.T) {
	t.Parallel()

	t.Run("見出しの形の行は理由とともに hidden に足す", func(t *testing.T) {
		t.Parallel()

		var sc scanned
		sc.hideHeading(refHeading, 4, reasonFence)
		assert.Equal(t, []hiddenLine{{Line: 4, Reason: reasonFence}}, sc.hidden)
	})

	t.Run("見出しの形でない行は足さない", func(t *testing.T) {
		t.Parallel()

		var sc scanned
		sc.hideHeading("## 別の見出し", 4, reasonFence)
		assert.Empty(t, sc.hidden)
	})
}

func Test_scanned_flagUnsupported(t *testing.T) {
	t.Parallel()

	t.Run("HTML ブロックの開始行を unsupported に足す", func(t *testing.T) {
		t.Parallel()

		var sc scanned
		sc.flagUnsupported("<div>", 2, false)
		assert.Equal(t, []lintreport.Finding{{Line: 2, Message: msgHTMLBlock}}, sc.unsupported)
	})

	t.Run("段落の直後の setext 見出しの下線を unsupported に足す", func(t *testing.T) {
		t.Parallel()

		var sc scanned
		sc.flagUnsupported("===", 3, true)
		assert.Equal(t, []lintreport.Finding{{Line: 3, Message: msgSetext}}, sc.unsupported)
	})

	t.Run("段落の直後でなければ下線の形の行も足さない", func(t *testing.T) {
		t.Parallel()

		var sc scanned
		sc.flagUnsupported("===", 3, false)
		assert.Empty(t, sc.unsupported)
	})

	t.Run("コメントの開始行は HTML ブロックとして足さない", func(t *testing.T) {
		t.Parallel()

		var sc scanned
		sc.flagUnsupported("<!-- c -->", 1, false)
		assert.Empty(t, sc.unsupported)
	})
}

func Test_scanned_recordHeading(t *testing.T) {
	t.Parallel()

	t.Run("コメントの外の見出しは次に足す lines の添字を headings に足す", func(t *testing.T) {
		t.Parallel()

		sc := scanned{lines: []scanLine{{Number: 1}, {Number: 2}}}
		sc.recordHeading(refHeading, 3, false)
		assert.Equal(t, []int{2}, sc.headings)
		assert.Empty(t, sc.hidden)
	})

	t.Run("コメントの中の見出しは hidden に足す", func(t *testing.T) {
		t.Parallel()

		var sc scanned
		sc.recordHeading(refHeading, 3, true)
		assert.Equal(t, []hiddenLine{{Line: 3, Reason: reasonComment}}, sc.hidden)
		assert.Empty(t, sc.headings)
	})

	t.Run("見出しの形でない行は何も足さない", func(t *testing.T) {
		t.Parallel()

		var sc scanned
		sc.recordHeading("本文", 3, false)
		assert.Empty(t, sc.headings)
		assert.Empty(t, sc.hidden)
	})
}

func Test_nextParagraph(t *testing.T) {
	t.Parallel()

	tests := map[string]struct {
		text                          string
		inComment, paragraph, inline  bool
		wantParagraph, wantInlineComm bool
	}{
		"コメントの外の段落の行は両方を真にする":       {text: "本文", wantParagraph: true, wantInlineComm: true},
		"コメントの外の空行は両方を偽にする":         {text: "", paragraph: true, inline: true},
		"行頭で開いたコメントの中の行は段落を切る":      {text: "本文", inComment: true, paragraph: true},
		"段落の中で開いたコメントの中の行はどちらも変えない": {text: "", inComment: true, paragraph: true, inline: true, wantParagraph: true, wantInlineComm: true},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			p, ic := nextParagraph(tt.text, tt.inComment, tt.paragraph, tt.inline)
			assert.Equal(t, tt.wantParagraph, p)
			assert.Equal(t, tt.wantInlineComm, ic)
		})
	}
}

func Test_labelLines(t *testing.T) {
	t.Parallel()

	t.Run("label の行の添字を昇順で返す", func(t *testing.T) {
		t.Parallel()

		body := []scanLine{{Text: adoptedLabel}, {Text: "- a"}, {Text: adoptedLabel + " "}}
		assert.Equal(t, []int{0, 2}, labelLines(body, adoptedLabel))
	})

	t.Run("label の行が無ければ空を返す", func(t *testing.T) {
		t.Parallel()

		assert.Empty(t, labelLines([]scanLine{{Text: "- a"}}, adoptedLabel))
	})
}

func Test_itemBody(t *testing.T) {
	t.Parallel()

	tests := map[string]struct {
		text   string
		want   string
		isItem bool
	}{
		"`- ` で始まる行は本文を返す":  {text: "- 知見: 理由", want: "知見: 理由", isItem: true},
		"`-` だけの行は本文が空の項目":  {text: "- ", isItem: true},
		"末尾に空白の付いた `-` も項目": {text: "-\t", isItem: true},
		"項目でない行":            {text: "散文"},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			got, ok := itemBody(tt.text)
			assert.Equal(t, tt.isItem, ok)
			assert.Equal(t, tt.want, got)
		})
	}
}

func Test_itemProblem(t *testing.T) {
	t.Parallel()

	tests := map[string]struct {
		item       string
		needReason bool
		say        string
	}{
		"本文が空なら空の違反":       {item: " ", needReason: true, say: "の項目の本文が空です"},
		"理由を求めなければ形を見ない":   {item: "知見だけ"},
		"区切りが無ければ形の違反":     {item: "知見だけ", needReason: true, say: "の形ではありません"},
		"理由が空なら形の違反":       {item: "知見: ", needReason: true, say: "の形ではありません"},
		"知見と理由の両側が在れば違反なし": {item: "知見: 理由", needReason: true},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			got := itemProblem(tt.item, rejectedLabel, tt.needReason)
			if tt.say == "" {
				assert.Empty(t, got)
				return
			}
			require.NotEmpty(t, got)
			assert.Contains(t, got, tt.say)
		})
	}
}
