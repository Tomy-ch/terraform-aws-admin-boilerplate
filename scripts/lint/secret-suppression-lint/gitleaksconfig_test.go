package main

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// atLine は、gitleaksScan の add が受けた所見の行と文言です。
type atLine struct {
	i   int
	msg string
}

// newScan は、lines を読む gitleaksScan と、その add が受けた所見を返します。
func newScan(lines ...string) (*gitleaksScan, *[]atLine) {
	var got []atLine
	return &gitleaksScan{lines: lines, add: func(i int, msg string) { got = append(got, atLine{i, msg}) }}, &got
}

func Test_gitleaksScan_header(t *testing.T) {
	t.Parallel()

	t.Run("[extend] は extend の節にし、allowlist を閉じる", func(t *testing.T) {
		t.Parallel()

		g, got := newScan("[extend]")
		g.cur = &allowlist{}
		g.header(0, "[extend]")
		assert.Equal(t, "extend", g.section)
		assert.Nil(t, g.cur)
		assert.Empty(t, *got)
	})

	t.Run("理由の付いた allowlist の見出しは新しい allowlist を開く", func(t *testing.T) {
		t.Parallel()

		g, got := newScan("# 理由。撤回: 条件", "[[allowlists]]")
		g.header(1, "[[allowlists]]")
		assert.Equal(t, "allowlist", g.section)
		require.Len(t, g.lists, 1)
		assert.Same(t, g.cur, g.lists[0])
		assert.Equal(t, 1, g.cur.line)
		assert.Empty(t, *got)
	})

	t.Run("理由の無い allowlist の見出しは開いたうえで所見にする", func(t *testing.T) {
		t.Parallel()

		g, got := newScan("[allowlist]")
		g.header(0, "[allowlist]")
		require.Len(t, g.lists, 1)
		assert.Equal(t, []atLine{{0, msgNoReason}}, *got)
	})

	t.Run("知らない見出しは節の外にし、所見にする", func(t *testing.T) {
		t.Parallel()

		g, got := newScan("[[rules]]")
		g.section = "extend"
		g.header(0, "[[rules]]")
		assert.Empty(t, g.section)
		assert.Nil(t, g.cur)
		require.Len(t, *got, 1)
		assert.Contains(t, (*got)[0].msg, "`[[rules]]` は受け付けない")
	})
}

func Test_gitleaksScan_keyLine(t *testing.T) {
	t.Parallel()

	t.Run("キーの形でない行は所見にする", func(t *testing.T) {
		t.Parallel()

		g, got := newScan()
		g.keyLine(3, "'x',")
		assert.Equal(t, []atLine{{3, "行として解釈できない（値は1行に収める）"}}, *got)
	})

	t.Run("[extend] の useDefault = true は受け付ける", func(t *testing.T) {
		t.Parallel()

		g, got := newScan()
		g.section = "extend"
		g.keyLine(1, "useDefault = true")
		assert.Empty(t, *got)
	})

	t.Run("[extend] のほかのキーは所見にする", func(t *testing.T) {
		t.Parallel()

		g, got := newScan()
		g.section = "extend"
		g.keyLine(1, "useDefault = false")
		require.Len(t, *got, 1)
		assert.Contains(t, (*got)[0].msg, "[extend] は useDefault = true だけを受け付ける")
	})

	t.Run("allowlist の節のキーはいまの allowlist に入れ、所見はその行に付ける", func(t *testing.T) {
		t.Parallel()

		g, got := newScan()
		g.section, g.cur = "allowlist", &allowlist{}
		g.keyLine(2, `description = "理由"`)
		g.keyLine(4, `regexTarget = "value"`)
		assert.Equal(t, "理由", g.cur.description)
		require.Len(t, *got, 1)
		assert.Equal(t, 4, (*got)[0].i)
	})

	t.Run("テーブルの外のキーは所見にする", func(t *testing.T) {
		t.Parallel()

		g, got := newScan()
		g.keyLine(0, `title = "x"`)
		require.Len(t, *got, 1)
		assert.Contains(t, (*got)[0].msg, "テーブルの外のキー `title`")
	})
}

func Test_allowlistProblems(t *testing.T) {
	t.Parallel()

	sound := func() *allowlist {
		return &allowlist{description: "理由", paths: []string{`^a/b\.go$`}, hasPaths: true}
	}

	t.Run("description と paths の揃った allowlist は違反なし", func(t *testing.T) {
		t.Parallel()

		assert.Empty(t, allowlistProblems("f", sound(), tracked))
	})

	t.Run("description と paths が無ければ、その順に挙げる", func(t *testing.T) {
		t.Parallel()

		got := allowlistProblems("f", &allowlist{}, tracked)
		assert.Equal(t, []string{"description が無い", "paths が無い。抑止はファイルの単位で置く"}, got)
	})

	t.Run("空の paths は paths が無いと挙げる", func(t *testing.T) {
		t.Parallel()

		l := sound()
		l.paths = []string{}
		assert.Equal(t, []string{"paths が無い。抑止はファイルの単位で置く"}, allowlistProblems("f", l, tracked))
	})

	t.Run("regexes を AND でなく置けば挙げる", func(t *testing.T) {
		t.Parallel()

		l := sound()
		l.hasRegexes = true
		got := allowlistProblems("f", l, tracked)
		require.Len(t, got, 1)
		assert.Contains(t, got[0], `condition = "AND"`)

		l.condition = "AND"
		assert.Empty(t, allowlistProblems("f", l, tracked))
	})

	t.Run("追跡ファイルに無い path を挙げる", func(t *testing.T) {
		t.Parallel()

		l := sound()
		l.paths = []string{`^a/zz\.go$`}
		got := allowlistProblems("f", l, tracked)
		require.Len(t, got, 1)
		assert.Contains(t, got[0], "追跡ファイルに無い")
	})
}

func Test_setAllowlistArray(t *testing.T) {
	t.Parallel()

	collect := func(l *allowlist, key, value string) []string {
		var msgs []string
		setAllowlistArray(l, key, value, func(m string) { msgs = append(msgs, m) })
		return msgs
	}

	t.Run("paths の配列を入れる", func(t *testing.T) {
		t.Parallel()

		var l allowlist
		assert.Empty(t, collect(&l, "paths", `['^a$', '''^b$''']`))
		assert.Equal(t, []string{"^a$", "^b$"}, l.paths)
		assert.True(t, l.hasPaths)
		assert.False(t, l.hasRegexes)
	})

	t.Run("regexes の配列を入れる", func(t *testing.T) {
		t.Parallel()

		var l allowlist
		assert.Empty(t, collect(&l, "regexes", `['k-\d+']`))
		assert.Equal(t, []string{`k-\d+`}, l.regexes)
		assert.True(t, l.hasRegexes)
		assert.False(t, l.hasPaths)
	})

	t.Run("配列として読めなければ所見にし、l を変えない", func(t *testing.T) {
		t.Parallel()

		var l allowlist
		got := collect(&l, "paths", `'^a$'`)
		require.Len(t, got, 1)
		assert.Contains(t, got[0], "paths は1行のリテラル文字列")
		assert.False(t, l.hasPaths)
	})

	t.Run("正規表現として読めない要素は所見にし、配列は入れる", func(t *testing.T) {
		t.Parallel()

		var l allowlist
		got := collect(&l, "regexes", `['(']`)
		assert.Equal(t, []string{"regexes の `(` を正規表現として解釈できない"}, got)
		assert.True(t, l.hasRegexes)
	})

	t.Run("空の配列は所見にし、在ることは記録する", func(t *testing.T) {
		t.Parallel()

		var l allowlist
		assert.Equal(t, []string{"paths が空である"}, collect(&l, "paths", `[]`))
		assert.True(t, l.hasPaths)
	})
}
