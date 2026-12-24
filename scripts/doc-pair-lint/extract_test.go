package main

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

func Test_extract(t *testing.T) {
	t.Parallel()

	t.Run("見出し", extractHeadings)
	t.Run("コードフェンス", extractFences)
	t.Run("リンク", extractLinks)
	t.Run("印", extractMarkers)
	t.Run("生成区間", extractRegions)
}

// extractHeadings は Test_extract の部分。
func extractHeadings(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		in   string
		want []string
	}{
		"ATX の階層を並べる":                {in: "# a\n\n## b\n\n###### c\n", want: []string{"#", "##", "######"}},
		"# の後ろに空白の無い行は見出しでない":        {in: "#a\n#\n", want: []string{"#"}},
		"字下げ4つの # は見出しでない":           {in: "    # a\n   # b\n", want: []string{"#"}},
		"7つの # は見出しでない":              {in: "####### a\n", want: nil},
		"フェンスの中の # は見出しでない":          {in: "```sh\n# comment\n```\n## b\n", want: []string{"##"}},
		"~~~ のフェンスの中の # も見出しでない":     {in: "~~~\n# x\n~~~\n", want: nil},
		"一覧の中のフェンスの中の # も見出しでない":     {in: "- item\n\n  ```sh\n  # x\n  ```\n", want: nil},
		"短い閉じはフェンスを閉じない":             {in: "````\n```\n# x\n````\n# y\n", want: []string{"#"}},
		"違う文字はフェンスを閉じない":             {in: "```\n~~~\n# x\n```\n", want: nil},
		"閉じないフェンスは末尾まで":              {in: "```\n# x\n", want: nil},
		"setext の = は1、- は2":         {in: "Title\n=====\n\nSub\n---\n", want: []string{"#", "##"}},
		"空行の後ろの --- は区切り線で見出しでない":    {in: "a\n\n---\n", want: nil},
		"一覧の項目の後ろの --- は見出しでない":      {in: "- a\n---\n", want: nil},
		"HTML コメントの中の # は見出しでない":     {in: "<!--\n# x\n-->\n# y\n", want: []string{"#"}},
		"見出しの後ろの --- は setext にならない": {in: "# a\n---\n", want: []string{"#"}},
		"引用の後ろの --- は見出しでない":         {in: "> a\n---\n", want: nil},
		"番号付きの一覧の後ろの --- は見出しでない":    {in: "1. a\n---\n2) b\n---\n", want: nil},
		"HTML の行の後ろの --- は見出しでない":    {in: "<div>\n---\n", want: nil},
		"区切り線の後ろの --- は見出しでない":       {in: "***\n---\n___\n---\n", want: nil},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.want, extract(tc.in, 0).headings)
		})
	}

	t.Run("skip の行は読まない", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, []string{"##"}, extract("---\ntitle: x\n---\n## a\n", 3).headings)
	})
}

// extractFences は Test_extract の部分。
func extractFences(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		in   string
		want []fence
	}{
		"info string と中身を取る":      {in: "```go\nx := 1\n```\n", want: []fence{{info: "go", body: "x := 1"}}},
		"~~~ と前後の空白の info string": {in: "~~~  text  \na\n\nb\n~~~\n", want: []fence{{info: "text", body: "a\n\nb"}}},
		"一覧の中は字下げごと中身にする":         {in: "1. x\n\n   ```sh\n   make a\n   ```\n", want: []fence{{info: "sh", body: "   make a"}}},
		"長い開きの中の短い並びは中身":          {in: "````md\n```\nx\n```\n````\n", want: []fence{{info: "md", body: "```\nx\n```"}}},
		"info にバッククォートを含む行は開きでない": {in: "``` a`b\n", want: nil},
		"inline の ``` は開きでない":     {in: "text ```x``` text\n", want: nil},
		"閉じないフェンスは末尾までを中身にする":     {in: "```\na\n", want: []fence{{body: "a\n"}}},
		"閉じの後ろに文字があれば閉じでない":       {in: "```\n``` x\n```\n", want: []fence{{body: "``` x"}}},
		"空のフェンス":                  {in: "```\n```\n", want: []fence{{body: ""}}},
		"HTML コメントの中の ``` は開きでない": {in: "<!--\n```\n-->\n", want: nil},
		"CRLF の行末は中身から外す":         {in: "```\r\na\r\n```\r\n", want: []fence{{body: "a"}}},
		"2本目の中身に1本目の中身を混ぜない":      {in: "```\na\n```\n```sh\nb\n```\n", want: []fence{{body: "a"}, {info: "sh", body: "b"}}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.want, extract(tc.in, 0).fences)
		})
	}
}

// extractLinks は Test_extract の部分。
func extractLinks(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		in   string
		want []string
	}{
		"inline のリンクと title": {in: `[a](x.md "t") [b](<y z.md>)` + "\n", want: []string{"x.md", "y z.md"}},
		"画像":                 {in: "![alt](img.png)\n", want: []string{"img.png"}},
		"リンクの文字の中の画像は外、内の順":                {in: "[![b](badge.svg)](https://e.example/x)\n", want: []string{"https://e.example/x", "badge.svg"}},
		"入れ子の角括弧":                          {in: "[a [b] c](d.md)\n", want: []string{"d.md"}},
		"指し先の中の対の丸括弧":                      {in: "[a](f(x).md)\n", want: []string{"f(x).md"}},
		"inline code の中は読まない":              {in: "`[a](x.md)` [b](y.md)\n", want: []string{"y.md"}},
		"二重のバッククォートの中も読まない":                {in: "``a ` [b](x.md)`` c\n", want: nil},
		"閉じないバッククォートはただの文字":                {in: "` [a](x.md)\n", want: []string{"x.md"}},
		"逃がした角括弧はリンクでない":                   {in: `\[a](x.md)` + "\n", want: nil},
		"参照の定義":                            {in: "[ref]: ../a.md#h\n[r2]: <b.md> \"t\"\n", want: []string{"../a.md", "b.md"}},
		"参照の使用は定義の指し先に解決する":                {in: "[a][Ref] [b][]\n\n[ref]: x.md\n[b]: y.md\n", want: []string{"x.md", "y.md", "x.md", "y.md"}},
		"定義の無いラベルは参照でなく、続く inline のリンクを読む": {in: "Use map[string][]byte. [注][ref](a.md)\n", want: []string{"a.md"}},
		"同じラベルの2つ目の定義は使わない":                {in: "[a][r]\n\n[r]: x.md\n[r]: y.md\n", want: []string{"x.md", "x.md", "y.md"}},
		"参照の使用の文字の中の画像は外、内の順":              {in: "[![b](badge.svg)][r]\n\n[r]: x.md\n", want: []string{"x.md", "badge.svg", "x.md"}},
		"ラベルの空白の並びの違いは問わない":                {in: "[a][Foo  Bar]\n\n[foo bar]: x.md\n", want: []string{"x.md", "x.md"}},
		"ラベルの閉じない参照の使用はリンクでない":             {in: "[a][b\n", want: nil},
		"短縮の参照は読まない":                       {in: "[a] と [b]\n\n[a]: x.md\n", want: []string{"x.md"}},
		"autolink":                         {in: "<https://e.example/a#b> <mailto:a@e.example>\n", want: []string{"https://e.example/a", "mailto:a@e.example"}},
		"HTML のタグは autolink でない":           {in: "<br> <div class=x>\n", want: nil},
		"空白を含む autolink は autolink でない":    {in: "<https://e.example/a b>\n", want: nil},
		"ページの中のアンカーは # として残す":              {in: "[a](#sec)\n", want: []string{"#"}},
		"*.ja.md は *.md と読み、# を除く":         {in: "[a](../b/README.ja.md#x) [c](d.ja.md?q=1)\n", want: []string{"../b/README.md", "d.md?q=1"}},
		"フェンスの中は読まない":                      {in: "```\n[a](x.md)\n<https://e.example>\n```\n", want: nil},
		"HTML コメントの中は読まない":                 {in: "<!-- [a](x.md) -->\n<!--\n[b](y.md)\n-->\n[c](z.md)\n", want: []string{"z.md"}},
		"閉じない丸括弧はリンクでない":                   {in: "[a](x.md\n", want: nil},
		"見出しの中のリンク":                        {in: "## [a](x.md)\n", want: []string{"x.md"}},
		"字下げ4つの参照の定義は読まない":                 {in: "    [r]: x.md\n", want: nil},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.want, extract(tc.in, 0).links)
		})
	}
}

// extractMarkers は Test_extract の部分。
func extractMarkers(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		in   string
		want []string
	}{
		"印の頭の4つを取り、ほかのコメントは取らない": {
			in:   "a <!-- sample\x3aline -->\n<!-- markdownlint-disable MD013 -->\n<!-- ただの注釈 -->\n<!--BEGIN_X-->\n<!-- END_X -->\n",
			want: []string{"<!-- sample\x3aline -->", "<!-- markdownlint-disable MD013 -->", "<!--BEGIN_X-->", "<!-- END_X -->"},
		},
		"複数行のコメントは字面ごと":         {in: "<!--\n  sample\x3abegin\n-->\n", want: []string{"<!--\n  sample\x3abegin\n-->"}},
		"inline code の中の印は取らない": {in: "`<!-- sample\x3aline -->`\n", want: []string{}},
		"フェンスの中の印は取らない":         {in: "```\n<!-- BEGIN_X -->\n```\n", want: []string{}},
		"1行に2つ": {in: "<!-- END_A --><!-- BEGIN_B -->\n", want: []string{"<!-- END_A -->", "<!-- BEGIN_B -->"}},
		"閉じないコメントは印にならない":       {in: "<!-- sample\x3ax\n", want: []string{}},
		"途中に印の語を含むだけのコメントは印でない": {in: "<!-- 注釈の途中の BEGIN_X や END_X や markdownlint-disable や sample\x3aline -->\n", want: []string{}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.want, pluck(extract(tc.in, 0).markers, func(m marker) string { return m.text }))
		})
	}
}

// extractRegions は Test_extract の部分。
func extractRegions(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		in   string
		want []region
	}{
		"BEGIN と同じ名前の END の間": {
			in:   "x\n<!-- BEGIN_TF_DOCS -->\n| a |\n<!-- END_TF_DOCS -->\n",
			want: []region{{name: "TF_DOCS", body: "\n| a |\n"}},
		},
		"名前の後ろの語は名前に含めない": {
			in:   "<!-- BEGIN_A 生成 -->b<!-- END_A 生成 -->\n",
			want: []region{{name: "A", body: "b"}},
		},
		"違う名前の END は閉じない": {in: "<!-- BEGIN_A -->x<!-- END_B -->\n", want: nil},
		"END の無い BEGIN":   {in: "<!-- BEGIN_A -->\n", want: nil},
		"入れ子は外と内の両方を取る": {
			in:   "<!-- BEGIN_A -->1<!-- BEGIN_B -->2<!-- END_B -->3<!-- END_A -->\n",
			want: []region{{name: "A", body: "1<!-- BEGIN_B -->2<!-- END_B -->3"}, {name: "B", body: "2"}},
		},
		"同じ名前の区間が続けば、それぞれ最初の END までを取る": {
			in:   "<!-- BEGIN_A -->x<!-- END_A -->y<!-- BEGIN_A -->z<!-- END_A -->\n",
			want: []region{{name: "A", body: "x"}, {name: "A", body: "z"}},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.want, extract(tc.in, 0).regions)
		})
	}
}

func Test_normalizeDest(t *testing.T) {
	t.Parallel()

	for in, want := range map[string]string{
		"a.md":                 "a.md",
		"a.ja.md":              "a.md",
		"a.ja.md#h":            "a.md",
		"#h":                   "#",
		"":                     "#",
		"https://e.example/#x": "https://e.example/",
		"x.ja.md?y=1#z":        "x.md?y=1",
		"a.ja.mdx":             "a.ja.mdx",
	} {
		t.Run(in, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, want, normalizeDest(in))
		})
	}
}

func Test_refLabel(t *testing.T) {
	t.Parallel()

	for in, want := range map[string]string{
		"Foo":          "foo",
		"Foo  Bar":     "foo bar",
		" foo\t\nBAR ": "foo bar",
		"":             "",
	} {
		t.Run(in, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, want, refLabel(in))
		})
	}
}

func Test_parseRefUse(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		in      string
		label   string
		textEnd int
		end     int
		ok      bool
	}{
		"[t][x] はラベル x":       {in: "[a][X  Y]z", label: "x y", textEnd: 2, end: 9, ok: true},
		"[t][] は t をラベルにする":   {in: "[A b][]", label: "a b", textEnd: 4, end: 7, ok: true},
		"空白だけのラベルは t をラベルにする": {in: "[a][ ]", label: "a", textEnd: 2, end: 6, ok: true},
		"] の後ろが [ でない":        {in: "[a](b)", ok: false},
		"] が行末":               {in: "[a]", ok: false},
		"リンクの文字が閉じない":         {in: "[a", ok: false},
		"ラベルが閉じない":            {in: "[a][b", ok: false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			label, textEnd, end, ok := parseRefUse(tc.in, 0)
			assert.Equal(t, tc.ok, ok)
			if tc.ok {
				assert.Equal(t, tc.label, label)
				assert.Equal(t, tc.textEnd, textEnd)
				assert.Equal(t, tc.end, end)
			}
		})
	}
}

func Test_skipCode(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		in   string
		at   int
		want int
	}{
		"同じ長さの閉じの後ろ":    {in: "`a`b", at: 0, want: 3},
		"長さの違う並びは読み飛ばす": {in: "``a`b``c", at: 0, want: 7},
		"閉じが無ければ並びの後ろ":  {in: "``a", at: 0, want: 2},
		"途中から":          {in: "x `y` z", at: 2, want: 5},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.want, skipCode(tc.in, tc.at))
		})
	}
}

func Test_parseLink(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		in      string
		dest    string
		textEnd int
		end     int
		ok      bool
	}{
		"title を '' で": {in: "[a](b 'c')x", dest: "b", textEnd: 2, end: 10, ok: true},
		"title を () で": {in: "[a](b (c))", dest: "b", textEnd: 2, end: 10, ok: true},
		"空の指し先":        {in: "[a]()", dest: "", textEnd: 2, end: 5, ok: true},
		"] の後ろが ( でない": {in: "[a] (b)", ok: false},
		"閉じない <":       {in: "[a](<b)", ok: false},
		"閉じない title":   {in: `[a](b "c)`, ok: false},
		"指し先の後ろの余計な語":  {in: "[a](b c)", ok: false},
		"角括弧が閉じない":     {in: "[a(b)", ok: false},
		"逃がした丸括弧":      {in: `[a](b\)c)`, dest: `b\)c`, textEnd: 2, end: 9, ok: true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dest, textEnd, end, ok := parseLink(tc.in, 0)
			assert.Equal(t, tc.ok, ok)
			if tc.ok {
				assert.Equal(t, tc.dest, dest)
				assert.Equal(t, tc.textEnd, textEnd)
				assert.Equal(t, tc.end, end)
			}
		})
	}
}

func Test_extractor_line(t *testing.T) {
	t.Parallel()

	t.Run("フェンスの中の行は中身に積み、閉じの行で閉じる", func(t *testing.T) {
		t.Parallel()
		var x extractor
		x.line("~~~~ txt", 0)
		x.line("# x", 9)
		x.line("~~~", 13)
		assert.True(t, x.inFence)
		x.line("~~~~~", 17)
		assert.False(t, x.inFence)
		assert.Equal(t, []fence{{info: "txt", body: "# x\n~~~"}}, x.s.fences)
		assert.Empty(t, x.s.headings)
	})

	t.Run("段落の行の次でだけ setext の下線を見出しにする", func(t *testing.T) {
		t.Parallel()
		var x extractor
		x.line("===", 0)
		assert.Empty(t, x.s.headings)
		x.line("para", 4)
		assert.True(t, x.prevPara)
		x.line("===", 9)
		assert.Equal(t, []string{"#"}, x.s.headings)
		assert.False(t, x.prevPara)
	})

	t.Run("コメントの中で始まる行は見出しにもフェンスにもならない", func(t *testing.T) {
		t.Parallel()
		x := extractor{inComment: true}
		x.line("# x", 0)
		x.line("```", 4)
		assert.Empty(t, x.s.headings)
		assert.False(t, x.inFence)
	})
}

func Test_extractor_scan(t *testing.T) {
	t.Parallel()

	t.Run("コメントの位置は文書の中のバイトの位置", func(t *testing.T) {
		t.Parallel()
		var x extractor
		x.scan("ab<!-- END_X -->", 10, true)
		assert.Equal(t, []marker{{start: 12, end: 26}}, x.s.markers)
	})

	t.Run("comments が偽ならコメントを開かない", func(t *testing.T) {
		t.Parallel()
		var x extractor
		x.scan("<!-- sample\x3ax --> [a](b)", 0, false)
		assert.False(t, x.inComment)
		assert.Empty(t, x.s.markers)
		assert.Equal(t, []string{"b"}, x.s.links)
	})

	t.Run("行末で閉じないコメントは次の行へ持ち越す", func(t *testing.T) {
		t.Parallel()
		var x extractor
		x.scan("<!-- BEGIN_A", 0, true)
		assert.True(t, x.inComment)
		x.scan("-->", 13, true)
		assert.False(t, x.inComment)
		assert.Equal(t, []marker{{start: 0, end: 16}}, x.s.markers)
	})

	t.Run("行末のバックスラッシュで止まる", func(t *testing.T) {
		t.Parallel()
		var x extractor
		x.scan(`a\`, 0, true)
		assert.Empty(t, x.s.links)
	})
}

func Test_closesFence(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		line string
		want bool
	}{
		"同じ長さ":  {line: "```", want: true},
		"長い":    {line: "  `````  ", want: true},
		"短い":    {line: "``", want: false},
		"違う文字":  {line: "~~~", want: false},
		"後ろに文字": {line: "``` x", want: false},
		"空行":    {line: "", want: false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.want, closesFence(tc.line, '`', 3))
		})
	}
}

func Test_matchBracket(t *testing.T) {
	t.Parallel()

	for in, want := range map[string]int{
		"[a]":       2,
		"[a [b] c]": 8,
		`[a \] b]`:  7,
		"[a `]` b]": 8,
		"[a [b]":    -1,
	} {
		t.Run(in, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, want, matchBracket(in, 0))
		})
	}
}

func Test_skipSpaces(t *testing.T) {
	t.Parallel()

	assert.Equal(t, 3, skipSpaces("a \tb", 1))
	assert.Equal(t, 1, skipSpaces("ab", 1))
	assert.Equal(t, 2, skipSpaces("a ", 1))
}

func Test_regions(t *testing.T) {
	t.Parallel()

	content := "<!-- BEGIN_A -->x<!-- END_A -->"
	ms := []marker{{text: "<!-- BEGIN_A -->", start: 0, end: 16}, {text: "<!-- END_A -->", start: 17, end: 31}}
	assert.Equal(t, []region{{name: "A", body: "x"}}, regions(content, ms))
	assert.Nil(t, regions(content, ms[:1]))
}

func Test_markerName(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		text, prefix string
		want         string
		ok           bool
	}{
		"名前だけ":     {text: "<!-- BEGIN_A -->", prefix: "BEGIN_", want: "A", ok: true},
		"後ろの語は外す":  {text: "<!--END_A b c-->", prefix: "END_", want: "A", ok: true},
		"接頭辞が違う":   {text: "<!-- END_A -->", prefix: "BEGIN_", ok: false},
		"名前の無い接頭辞": {text: "<!-- BEGIN_ -->", prefix: "BEGIN_", want: "", ok: true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got, ok := markerName(tc.text, tc.prefix)
			assert.Equal(t, tc.ok, ok)
			assert.Equal(t, tc.want, got)
		})
	}
}

func Test_read(t *testing.T) {
	t.Parallel()

	content := "[a][r]\n\n[r]: x.md\n"
	t.Run("定義を知らない読みは、参照の使用をリンクにせず定義を集める", func(t *testing.T) {
		t.Parallel()
		x := read(content, 0, nil)
		assert.Equal(t, []string{"x.md"}, x.s.links)
		assert.Equal(t, map[string]string{"r": "x.md"}, x.defs)
	})
	t.Run("定義を集める読みは、リンクの文字の中の <!-- でコメントを開かず、後ろの定義を集める", func(t *testing.T) {
		t.Parallel()
		x := read("[<!--][r]\n\n[r]: a.md\n\n[x](b.md)\n", 0, nil)
		assert.Equal(t, map[string]string{"r": "a.md"}, x.defs)
	})
	t.Run("知っている定義で参照の使用を解決する", func(t *testing.T) {
		t.Parallel()
		x := read(content, 0, map[string]string{"r": "x.md"})
		assert.Equal(t, []string{"x.md", "x.md"}, x.s.links)
	})
}

func Test_extract_参照の定義(t *testing.T) {
	t.Parallel()

	t.Run("リンクの文字に <!-- を含む参照の使用の後ろのリンクも読む", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, []string{"a.md", "a.md", "b.md"}, extract("[<!--][r]\n\n[r]: a.md\n\n[x](b.md)\n", 0).links)
	})
	t.Run("skip の行の中の定義は、1度目の読みでも集めない", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, extract("[r]: hidden.md\n\n[a][r]\n", 1).links)
	})
}

func Test_extract_定義の読み直し(t *testing.T) {
	t.Parallel()

	t.Run("参照でないラベルが開いたコメントの中の定義は、最初の定義にしない", func(t *testing.T) {
		t.Parallel()
		got := extract("[x][<!--]\n\n[r]: hidden.md\n-->\n\n[r]: visible.md\n\n[a][r]\n", 0).links
		assert.Equal(t, []string{"visible.md", "visible.md"}, got)
	})
}

func Test_extract_定義の読み直しの連鎖(t *testing.T) {
	t.Parallel()

	// 読み直すたびに、先頭から1つずつ定義がコメントの中に隠れる。最後の参照の定義も隠れるので、リンクは無い。
	var b strings.Builder
	for i := range 12 {
		fmt.Fprintf(&b, "[x][<!-- %d]\n[<!-- %d]: %d.md\n-->\n", i, i+1, i+1)
	}
	b.WriteString("[last][<!-- 12]\n")
	got := extract(b.String(), 0)
	assert.Empty(t, got.links)
	assert.False(t, got.unsettled, "何度も読み直して定まった文書は unsettled でない")
}

func Test_extract_定義の振動(t *testing.T) {
	t.Parallel()

	t.Run("定義が振動して定まらなければ unsettled を立てる", func(t *testing.T) {
		t.Parallel()
		assert.True(t, extract("[x][<!-- a]\n[y][<!-- a]\n~~~\n-->\n[<!-- a]: a.md\n", 0).unsettled)
	})
	t.Run("定まれば unsettled を立てない", func(t *testing.T) {
		t.Parallel()
		assert.False(t, extract("[a][r]\n\n[r]: x.md\n", 0).unsettled)
	})
}

func Test_isMarker(t *testing.T) {
	t.Parallel()

	for body, want := range map[string]bool{
		"sample\x3aline":             true,
		"remover\x3abegin":           true,
		"some-tool\x3aline":          true,
		"other-tool-2\x3aend":        true,
		"sample\x3areplace-with":     true,
		"= x":                        false,
		"=":                          false,
		"BEGIN_MAKE_TARGETS .":       true,
		"END_X":                      true,
		"markdownlint-disable MD013": true,
		"ただの注釈":                      false,
		"note: これは印でない":              false,
		"sample\x3alines":            false,
		"Sample\x3aline":             false,
		"==":                         false,
		"x = y":                      false,
	} {
		assert.Equal(t, want, isMarker(body), body)
	}
}

func Test_extractor_marker(t *testing.T) {
	t.Parallel()

	markersOf := func(in string) []string {
		var got []string
		for _, m := range extract(in, 0).markers {
			got = append(got, m.text)
		}

		return got
	}
	t.Run("replace の区間の外の = のコメントは印でない", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, markersOf("<!-- = 連絡先: 差し替えてください -->\n"))
	})
	t.Run("replace-with から replace-end までの = のコメントは、空白の無い形も印", func(t *testing.T) {
		t.Parallel()
		in := "<!-- sample\x3areplace-begin -->\na\n<!-- sample\x3areplace-with -->\n<!-- =b -->\n<!-- = c -->\n<!-- sample\x3areplace-end -->\n<!-- = d -->\n"
		assert.Equal(t, []string{"<!-- sample\x3areplace-begin -->", "<!-- sample\x3areplace-with -->", "<!-- =b -->", "<!-- = c -->", "<!-- sample\x3areplace-end -->"}, markersOf(in))
	})
	t.Run("replace-with と replace-end の間でない replace-begin の後ろの = は印でない", func(t *testing.T) {
		t.Parallel()
		in := "<!-- sample\x3areplace-begin -->\n<!-- = a -->\n"
		assert.Equal(t, []string{"<!-- sample\x3areplace-begin -->"}, markersOf(in))
	})
}
