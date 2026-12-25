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
	t.Run("参照の定義", extractDefinitions)
	t.Run("定義の読み直し", extractRereads)
	t.Run("定義の読み直しの連鎖", extractRereadChain)
	t.Run("定義の振動", extractOscillation)
	t.Run("参照の定義は段落を切る", extractDefinitionEndsParagraph)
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
		"*.ja.md は読み替えず、# を除く":             {in: "[a](../b/README.ja.md#x) [c](d.ja.md?q=1)\n", want: []string{"../b/README.ja.md", "d.ja.md?q=1"}},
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
		"a.ja.md":              "a.ja.md",
		"a.ja.md#h":            "a.ja.md",
		"#h":                   "#",
		"":                     "#",
		"https://e.example/#x": "https://e.example/",
		"x.ja.md?y=1#z":        "x.ja.md?y=1",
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

func extractDefinitions(t *testing.T) {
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

func extractRereads(t *testing.T) {
	t.Parallel()

	t.Run("参照でないラベルが開いたコメントの中の定義は、最初の定義にしない", func(t *testing.T) {
		t.Parallel()
		got := extract("[x][<!--]\n\n[r]: hidden.md\n-->\n\n[r]: visible.md\n\n[a][r]\n", 0).links
		assert.Equal(t, []string{"visible.md", "visible.md"}, got)
	})
}

func extractRereadChain(t *testing.T) {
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

func extractOscillation(t *testing.T) {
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
		assert.Equal(t, []string{"<!-- sample\x3areplace-begin -->", "<!-- sample\x3areplace-with -->", restoreText, restoreText, "<!-- sample\x3areplace-end -->"}, markersOf(in))
	})
	t.Run("replace-with と replace-end の間でない replace-begin の後ろの = は印でない", func(t *testing.T) {
		t.Parallel()
		in := "<!-- sample\x3areplace-begin -->\n<!-- = a -->\n"
		assert.Equal(t, []string{"<!-- sample\x3areplace-begin -->"}, markersOf(in))
	})
}

func Test_extractor_fenceLine(t *testing.T) {
	t.Parallel()

	t.Run("閉じない行は中身に積む", func(t *testing.T) {
		t.Parallel()
		x := extractor{inFence: true, fenceChar: '`', fenceLen: 3, fenceInfo: "sh"}
		x.fenceLine("``")
		assert.True(t, x.inFence)
		assert.Equal(t, []string{"``"}, x.fenceBody)
		assert.Empty(t, x.s.fences)
	})

	t.Run("閉じの行でフェンスを並べ、段落の続きを切る", func(t *testing.T) {
		t.Parallel()
		x := extractor{inFence: true, fenceChar: '`', fenceLen: 3, fenceInfo: "sh", fenceBody: []string{"a", "b"}, prevPara: true}
		x.fenceLine("````")
		assert.False(t, x.inFence)
		assert.Nil(t, x.fenceBody)
		assert.False(t, x.prevPara)
		assert.Equal(t, []fence{{info: "sh", body: "a\nb"}}, x.s.fences)
	})
}

func Test_extractor_block(t *testing.T) {
	t.Parallel()

	t.Run("フェンスの開きを読む", func(t *testing.T) {
		t.Parallel()
		x := extractor{prevPara: true}
		assert.True(t, x.block("  ~~~~ go ", 0))
		assert.True(t, x.inFence)
		assert.Equal(t, byte('~'), x.fenceChar)
		assert.Equal(t, 4, x.fenceLen)
		assert.Equal(t, "go", x.fenceInfo)
		assert.False(t, x.prevPara)
	})

	t.Run("info string にバッククォートを含む ``` はフェンスでない", func(t *testing.T) {
		t.Parallel()
		var x extractor
		assert.False(t, x.block("``` a`b", 0))
		assert.False(t, x.inFence)
	})

	t.Run("ATX 見出しは階層を並べ、行の中のリンクも読む", func(t *testing.T) {
		t.Parallel()
		var x extractor
		assert.True(t, x.block("## [a](b.md)", 0))
		assert.Equal(t, []string{"##"}, x.s.headings)
		assert.Equal(t, []string{"b.md"}, x.s.links)
	})

	t.Run("setext の下線は段落の次でだけ読む", func(t *testing.T) {
		t.Parallel()
		var x extractor
		assert.False(t, x.block("---", 0))
		assert.Empty(t, x.s.headings)
		x.prevPara = true
		assert.True(t, x.block("---", 0))
		assert.Equal(t, []string{"##"}, x.s.headings)
		assert.False(t, x.prevPara)
	})

	t.Run("参照の定義は < > を外して指し先を並べる", func(t *testing.T) {
		t.Parallel()
		var x extractor
		assert.True(t, x.block("[A]: <c.md#x>", 0))
		assert.Equal(t, []string{"c.md"}, x.s.links)
		assert.Equal(t, []ref{{raw: "c.md#x", kind: kindDef}}, x.s.refs)
		assert.Equal(t, map[string]string{"a": "c.md#x"}, x.defs, "定義は正規化する前の指し先を持ち、使用の側で正規化する")
	})

	t.Run("段落の行は読まずに偽", func(t *testing.T) {
		t.Parallel()
		var x extractor
		assert.False(t, x.block("para [a](b)", 0))
		assert.Empty(t, x.s.links)
		assert.Empty(t, x.s.headings)
	})
}

func Test_extractor_define(t *testing.T) {
	t.Parallel()

	var x extractor
	x.define("Foo  Bar", "a.md")
	x.define("foo bar", "b.md")
	assert.Equal(t, []string{"a.md", "b.md"}, x.s.links)
	assert.Equal(t, map[string]string{"foo bar": "a.md"}, x.defs, "同じラベルは最初の定義")
}

func Test_extractor_commentEnd(t *testing.T) {
	t.Parallel()

	t.Run("閉じなければ行の残りを中身に足し、行の長さを返す", func(t *testing.T) {
		t.Parallel()
		x := extractor{inComment: true}
		assert.Equal(t, 9, x.commentEnd("ab BEGIN_", 2, 0))
		assert.True(t, x.inComment)
		assert.Equal(t, " BEGIN_\n", x.commentBuf.String())
	})

	t.Run("閉じた印は文書の中の位置で並べ、閉じの後ろを返す", func(t *testing.T) {
		t.Parallel()
		x := extractor{inComment: true, commentAt: 3}
		assert.Equal(t, 9, x.commentEnd("END_X -->z", 0, 4))
		assert.False(t, x.inComment)
		assert.Equal(t, []marker{{start: 3, end: 13}}, x.s.markers)
	})

	t.Run("印でないコメントは並べない", func(t *testing.T) {
		t.Parallel()
		x := extractor{inComment: true}
		assert.Equal(t, 8, x.commentEnd("note -->", 0, 0))
		assert.False(t, x.inComment)
		assert.Empty(t, x.s.markers)
	})
}

func Test_extractor_autolink(t *testing.T) {
	t.Parallel()

	t.Run("autolink は指し先を並べ、閉じの後ろを返す", func(t *testing.T) {
		t.Parallel()
		var x extractor
		assert.Equal(t, 21, x.autolink("a <https://e.example> b", 2))
		assert.Equal(t, []string{"https://e.example"}, x.s.links)
	})

	t.Run("autolink でない < は次の位置を返す", func(t *testing.T) {
		t.Parallel()
		var x extractor
		assert.Equal(t, 3, x.autolink("a <b> c", 2))
		assert.Empty(t, x.s.links)
	})
}

func Test_extractor_link(t *testing.T) {
	t.Parallel()

	t.Run("画像を包むリンクは外、内の順に並べる", func(t *testing.T) {
		t.Parallel()
		var x extractor
		assert.Equal(t, 14, x.link("[![i](a)](b#c)", 0, 0))
		assert.Equal(t, []string{"b", "a"}, x.s.links)
	})

	t.Run("画像の ! は飛ばして読む", func(t *testing.T) {
		t.Parallel()
		var x extractor
		assert.Equal(t, 8, x.link("x![i](a)", 1, 0))
		assert.Equal(t, []string{"a"}, x.s.links)
	})

	t.Run("inline でなければ参照の使用として読む", func(t *testing.T) {
		t.Parallel()
		x := extractor{known: map[string]string{"r": "c.md"}}
		assert.Equal(t, 6, x.link("[t][r]", 0, 0))
		assert.Equal(t, []string{"c.md"}, x.s.links)
	})
}

func Test_extractor_refUse(t *testing.T) {
	t.Parallel()

	t.Run("定義の在るラベルは指し先を並べ、リンクの文字の中も読む", func(t *testing.T) {
		t.Parallel()
		x := extractor{known: map[string]string{"r": "c.md"}}
		assert.Equal(t, 16, x.refUse("[<https://a>][R]", 0, 0))
		assert.Equal(t, []string{"c.md", "https://a"}, x.s.links)
	})

	t.Run("定義の無いラベルは参照でなく、[ の次を返す", func(t *testing.T) {
		t.Parallel()
		x := extractor{known: map[string]string{}}
		assert.Equal(t, 4, x.refUse("map[string][]byte", 3, 0))
		assert.Empty(t, x.s.links)
	})

	t.Run("定義を集める読みでは、定義の無いラベルも使用として読み飛ばす", func(t *testing.T) {
		t.Parallel()
		x := extractor{collecting: true}
		assert.Equal(t, 6, x.refUse("[t][x] [a](b)", 0, 0))
		assert.Empty(t, x.s.links)
	})

	t.Run("参照の使用の形でなければ [ の次を返す", func(t *testing.T) {
		t.Parallel()
		x := extractor{collecting: true}
		assert.Equal(t, 1, x.refUse("[t] x", 0, 0))
	})
}

func Test_parseDest(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		in   string
		at   int
		dest string
		next int
		ok   bool
	}{
		"< > で囲んだ指し先は空白を含んでよい": {in: "(<a b>)", at: 1, dest: "a b", next: 6, ok: true},
		"閉じない <": {in: "(<a b)", at: 1, ok: false},
		"囲まない指し先は空白で止まる":         {in: "(a \"t\")", at: 1, dest: "a", next: 2, ok: true},
		"囲まない指し先は対応の無い ) で止まる":   {in: "(a(b)c)", at: 1, dest: "a(b)c", next: 6, ok: true},
		"行末の位置は空の指し先":            {in: "(", at: 1, dest: "", next: 1, ok: true},
		"行末の \\ は指し先に含み、行を越えた位置": {in: `(a\`, at: 1, dest: `a\`, next: 4, ok: true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dest, next, ok := parseDest(tc.in, tc.at)
			assert.Equal(t, tc.ok, ok)
			if tc.ok {
				assert.Equal(t, tc.dest, dest)
				assert.Equal(t, tc.next, next)
			}
		})
	}
}

func Test_bareDestEnd(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		in   string
		want int
	}{
		"空白で止まる":         {in: "ab c", want: 2},
		"タブで止まる":         {in: "ab\tc", want: 2},
		"対応の無い ) で止まる":   {in: "a(b))", want: 4},
		"逃がした ) では止まらない": {in: `a\)b)`, want: 4},
		"止まらなければ行末":      {in: "abc", want: 3},
		"行末の \\ は行を越える":  {in: `ab\`, want: 4},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.want, bareDestEnd(tc.in, 0))
		})
	}
}

func Test_skipTitle(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		in   string
		want int
		ok   bool
	}{
		"\"\" の title と後ろの空白を飛ばす": {in: `"t"  )`, want: 5, ok: true},
		"'' の title":      {in: `'t')`, want: 3, ok: true},
		"() の title":      {in: `(t))`, want: 3, ok: true},
		"title が無ければ動かない": {in: `)`, want: 0, ok: true},
		"行末なら動かない":        {in: ``, want: 0, ok: true},
		"閉じない title":      {in: `"t)`, ok: false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got, ok := skipTitle(tc.in, 0)
			assert.Equal(t, tc.ok, ok)
			if tc.ok {
				assert.Equal(t, tc.want, got)
			}
		})
	}
}

func extractDefinitionEndsParagraph(t *testing.T) {
	t.Parallel()

	got := extract("para\n[A]: <c.md#x>\n---\n", 0)
	assert.Equal(t, []string{"c.md"}, got.links)
	assert.Empty(t, got.headings, "参照の定義の次の --- は setext の下線でない")
}

func Test_markerText(t *testing.T) {
	t.Parallel()

	t.Run("戻る行と、戻る行でない印", func(t *testing.T) {
		t.Parallel()
		content := "<!-- = Contact: replace -->|<!-- =  -->|<!-- sample\x3aline -->"
		parts := strings.Split(content, "|")
		at := func(i int) (int, int) {
			start := 0
			for _, p := range parts[:i] {
				start += len(p) + 1
			}

			return start, start + len(parts[i])
		}
		s0, e0 := at(0)
		s1, e1 := at(1)
		s2, e2 := at(2)
		assert.Equal(t, restoreText, markerText(content, marker{start: s0, end: e0, restore: true}, nil))
		assert.Equal(t, restoreBlank, markerText(content, marker{start: s1, end: e1, restore: true}, nil), "本文の無い戻る行は空行")
		assert.Equal(t, "<!-- sample\x3aline -->", markerText(content, marker{start: s2, end: e2}, nil), "戻る行でない印は字面のまま")
	})

	t.Run("印を含む戻る行", func(t *testing.T) {
		t.Parallel()

		content := "<!-- = # sample\x3aline -->"
		assert.Equal(t, content, markerText(content, marker{start: 0, end: len(content), restore: true}, map[string]bool{"sample": true}), "本文が印の形を含む戻る行は字面のまま")
	})
}

func Test_markerNamespaces(t *testing.T) {
	t.Parallel()

	parts := []string{"<!-- sample\x3areplace-begin -->", "<!-- = # other\x3aline -->", "<!-- remover\x3aline -->", "<!-- note: x -->"}
	content := strings.Join(parts, "")
	var ms []marker
	start := 0
	for i, p := range parts {
		ms = append(ms, marker{start: start, end: start + len(p), restore: i == 1})
		start += len(p)
	}
	assert.Equal(t, map[string]bool{"sample": true, "remover": true}, markerNamespaces(content, ms), "戻る行と印でないコメントの名前空間は数えない")
}

func Test_embedsMarker(t *testing.T) {
	t.Parallel()

	nss := map[string]bool{"sample": true}
	for body, want := range map[string]bool{
		"= # sample\x3aline": true,
		"= # sample\x3a1":    true,
		"= // sample\x3a":    true,
		"= See https://example.com/a//status\x3aready": false,
		"= # owner\x3acontact":                         false,
		"= Contact: replace this":                      false,
	} {
		assert.Equal(t, want, embedsMarker(body, nss), body)
	}
}

func Test_extractor_addLink(t *testing.T) {
	t.Parallel()

	var x extractor
	x.lineNo = 7
	x.addLink("a.ja.md#h", kindUse)
	assert.Equal(t, []string{"a.ja.md"}, x.s.links)
	assert.Equal(t, []ref{{raw: "a.ja.md#h", line: 7, kind: kindUse}}, x.s.refs)
}

func Test_extractor_paragraph(t *testing.T) {
	t.Parallel()

	t.Run("段落の行は連ね、段落でない行で捨てる", func(t *testing.T) {
		t.Parallel()
		got := extract("First\nSecond\n---\n\nalone\n\n- item\n---\n", 0)
		assert.Equal(t, []string{"First Second"}, got.anchorTexts, "setext の見出しは段落の行を空白でつなぐ。一覧の後ろの --- は見出しでない")
	})
	t.Run("ATX の見出し・参照の定義・setext の見出しの後ろの段落は、前の行を連ねない", func(t *testing.T) {
		t.Parallel()
		got := extract("para\n# H\nnext\n---\n\npre\n[r]: x.md\nafter\n===\nlast\n---\n", 0)
		assert.Equal(t, []string{"H", "next", "after", "last"}, got.anchorTexts)
	})
	t.Run("空行で前の段落を捨てる", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, []string{"New"}, extract("Old\n\nNew\n---\n", 0).anchorTexts)
	})
	t.Run("段落の外の字下げのコードは段落を始めない", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, []string{"Title"}, extract("    example\nTitle\n---\n", 0).anchorTexts)
	})
	t.Run("引用と一覧の中の ATX 見出しは、アンカーの文字としてだけ数える", func(t *testing.T) {
		t.Parallel()
		got := extract("# Top\n> ## Quoted\n- ### In list ##\n1. #### Numbered\n> - # Nested\n", 0)
		assert.Equal(t, []string{"#"}, got.headings)
		assert.Equal(t, []string{"Top", "Quoted", "In list", "Numbered", "Nested"}, got.anchorTexts)
	})
	t.Run("コメントの中の引用の見出しは数えない", func(t *testing.T) {
		t.Parallel()
		got := extract("<!--\n> ## Hidden\n-->\n", 0)
		assert.Empty(t, got.anchorTexts)
	})
}

func Test_extractor_htmlOrAutolink(t *testing.T) {
	t.Parallel()

	t.Run("href と src は HTML のリンクとして、# の後ろを保って並べる", func(t *testing.T) {
		t.Parallel()
		got := extract("<a href=\"b.md#x\">t</a> <img src=c.png>\n", 0)
		assert.Equal(t, []ref{{raw: "b.md#x", line: 1, kind: kindHTML}, {raw: "c.png", line: 1, kind: kindHTML}}, got.refs)
	})

	for name, tc := range map[string]struct {
		in      string
		links   []string
		anchors []string
	}{
		"a の href と id":           {in: `<a href="x.md#y" id="p">t</a>`, links: []string{"x.md"}, anchors: []string{"p"}},
		"一重引用符の name":             {in: `<a name='n'></a>`, anchors: []string{"n"}},
		"data-id は id でない":        {in: `<a data-id="d"></a>`},
		"img の src":               {in: `<IMG SRC="i.png" alt="a">`, links: []string{"i.png"}},
		"img の id は明示のアンカーでない":    {in: `<img id="q" src="i.png">`, links: []string{"i.png"}},
		"ほかのタグは読まない":              {in: `<span id="s" href="h"></span>`},
		"autolink は autolink として": {in: `<https://e.example/#x>`, links: []string{"https://e.example/"}},
		"inline code の中は読まない":     {in: "`<a id=\"c\">`"},
		"属性の文字の参照は戻す":             {in: `<a id="a&amp;b"></a>`, anchors: []string{"a&b"}},
		"属性の中の [x](y) はリンクでない":    {in: `<img alt="[x](y)" src="i.png">`, links: []string{"i.png"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got := extract(tc.in+"\n", 0)
			assert.Equal(t, tc.links, got.links)
			assert.Equal(t, tc.anchors, got.anchors)
		})
	}
}

func Test_unescapeAttr(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct{ in, want string }{
		"; で閉じた参照を戻す":     {in: "a&amp;b&#x41;&#66;", want: "a&bAB"},
		"; で閉じない並びは字面のまま": {in: "a&copycat.md", want: "a&copycat.md"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.want, unescapeAttr(tc.in))
		})
	}
}
