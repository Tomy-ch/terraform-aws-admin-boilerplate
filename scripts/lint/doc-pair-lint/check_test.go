package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	pairDoc = "---\nname: x\ndescription: d\n---\n# Title\n\nSee [b](../b/README.md#usage) and <https://e.example/a>.\n\n" +
		"## Use\n\n```sh\nmake a\n```\n\n<!-- sample\x3aline -->\n<!-- BEGIN_GEN -->\n| a |\n<!-- END_GEN -->\n\n[r]: c.md\n"
	pairJa = "> このファイルは `SKILL.md`（正本・英語）の日本語の訳です。\n> 食い違ったら正本が勝ちます。\n\n# 題\n\n" +
		"[b](../b/README.md#usage) と <https://e.example/a> を見る。\n\n## 使い方\n\n```sh\nmake a\n```\n\n" +
		"<!-- sample\x3aline -->\n<!-- BEGIN_GEN -->\n| a |\n<!-- END_GEN -->\n\n[r]: c.md\n"
)

var skillPair = pair{doc: "s/SKILL.md", ja: "s/SKILL.ja.md"}

func Test_comparePair(t *testing.T) {
	t.Parallel()

	t.Run("文の違う対は、構造が同じなら問題なし", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, comparePair(skillPair, pairDoc, pairJa))
	})

	t.Run("同じ文書の中のアンカーだけのリンクは、字面が違っても同じ見出しを指せば通る", func(t *testing.T) {
		t.Parallel()
		doc := strings.Replace(pairDoc, "## Use\n", "## Use\n\nSee [use](#use).\n", 1)
		ja := strings.Replace(pairJa, "## 使い方\n", "## 使い方\n\n[使い方](#使い方) を見る。\n", 1)
		assert.Empty(t, comparePair(skillPair, doc, ja))
	})

	t.Run("同じ文書の中のアンカーだけのリンクが、正本と違う見出しを指せば挙げる", func(t *testing.T) {
		t.Parallel()
		doc := strings.Replace(pairDoc, "## Use\n", "## Use\n\nSee [use](#use).\n", 1)
		ja := strings.Replace(pairJa, "## 使い方\n", "## 使い方\n\n[題](#題) を見る。\n", 1)
		got := comparePair(skillPair, doc, ja)
		require.Len(t, got, 1)
		assert.Contains(t, got[0], "リンクのアンカーの並びが食い違います（正本 4 件・訳 4 件、3 番目: 正本 \"同じ文書の h1\" / 訳 \"同じ文書の h0\"）")
	})

	t.Run("訳が正本の X.md でなく X.ja.md を指せば、指し先の食い違いとして挙げる", func(t *testing.T) {
		t.Parallel()
		ja := strings.Replace(pairJa, "(../b/README.md#usage)", "(../b/README.ja.md#usage)", 1)
		got := comparePair(skillPair, pairDoc, ja)
		require.Len(t, got, 1)
		assert.Contains(t, got[0], "リンクの指し先の並びが食い違います（正本 3 件・訳 3 件、1 番目: 正本 \"../b/README.md\" / 訳 \"../b/README.ja.md\"）")
	})

	t.Run("注記の中のリンクと見出しの形は照らさない", func(t *testing.T) {
		t.Parallel()
		ja := strings.Replace(pairJa, "> 食い違ったら", "> [正本](SKILL.md) と食い違ったら", 1)
		assert.Empty(t, comparePair(skillPair, pairDoc, ja))
	})

	for name, tc := range map[string]struct {
		from, to string
		want     string
	}{
		"見出しの階層":          {from: "## 使い方", to: "### 使い方", want: "見出しの階層の並びが食い違います（正本 2 件・訳 2 件、2 番目: 正本 \"##\" / 訳 \"###\"）"},
		"見出しの欠け":          {from: "## 使い方\n", to: "使い方\n", want: "見出しの階層の並びが食い違います（正本 2 件・訳 1 件、2 番目: 正本 \"##\" / 訳 （無し））"},
		"フェンスの info":      {from: "```sh\nmake a", to: "```bash\nmake a", want: "コードフェンスの info string の並びが食い違います"},
		"フェンスの中身":         {from: "make a\n```", to: "make b\n```", want: "1 番目のコードフェンスの中身が食い違います（1 行目: 正本 \"make a\" / 訳 \"make b\"）"},
		"フェンスの欠け":         {from: "```sh\nmake a\n```\n", to: "", want: "コードフェンスの info string の並びが食い違います（正本 1 件・訳 0 件"},
		"リンクの指し先":         {from: "(../b/README.md#usage)", to: "(../c/README.md#usage)", want: "リンクの指し先の並びが食い違います（正本 3 件・訳 3 件、1 番目: 正本 \"../b/README.md\" / 訳 \"../c/README.md\"）"},
		"ほかのファイルのアンカー":    {from: "(../b/README.md#usage)", to: "(../b/README.md#使い方)", want: "リンクのアンカーの並びが食い違います（正本 3 件・訳 3 件、1 番目: 正本 \"#usage\" / 訳 \"#使い方\"）"},
		"ほかのファイルのアンカーの欠け": {from: "(../b/README.md#usage)", to: "(../b/README.md)", want: "リンクのアンカーの並びが食い違います（正本 3 件・訳 3 件、1 番目: 正本 \"#usage\" / 訳 \"\"）"},
		"参照の定義の欠け":        {from: "[r]: c.md\n", to: "", want: "リンクの指し先の並びが食い違います（正本 3 件・訳 2 件、3 番目"},
		"autolink の欠け":    {from: "<https://e.example/a>", to: "https://e.example/a", want: "リンクの指し先の並びが食い違います"},
		"印の字面":            {from: "<!-- sample\x3aline -->", to: "<!-- sample\x3alines -->", want: "印の HTML コメントの並びが食い違います"},
		"生成区間の中身":         {from: "| a |", to: "| あ |", want: "生成区間 GEN の中身が食い違います（2 行目: 正本 \"| a |\" / 訳 \"| あ |\"）"},
	} {
		t.Run(name+"が食い違えば挙げる", func(t *testing.T) {
			t.Parallel()
			ja := strings.Replace(pairJa, tc.from, tc.to, 1)
			require.NotEqual(t, pairJa, ja, "置き換えが当たっていない")
			got := comparePair(skillPair, pairDoc, ja)
			require.NotEmpty(t, got)
			require.Len(t, got, 1, "1つの食い違いは1件だけ挙げる")
			assert.Contains(t, got[0], tc.want)
			assert.True(t, strings.HasPrefix(got[0], "s/SKILL.ja.md: "), got[0])
		})
	}

	t.Run("戻る行の本文の URL の // は、文書に無い名前空間なら印と読まない", func(t *testing.T) {
		t.Parallel()
		doc := "# T\n\n<!-- sample\x3areplace-begin -->\nx\n<!-- sample\x3areplace-with -->\n<!-- = See https://e.example/a//status\x3aready -->\n<!-- sample\x3areplace-end -->\n"
		ja := "> このファイルは `SKILL.md`（正本・英語）の日本語の訳です。\n\n# 題\n\n<!-- sample\x3areplace-begin -->\nx\n<!-- sample\x3areplace-with -->\n<!-- = https://e.example/a//status\x3aready を参照 -->\n<!-- sample\x3areplace-end -->\n"
		assert.Empty(t, comparePair(skillPair, doc, ja))
	})

	t.Run("replace の区間の戻る行は、本文が英語と日本語で違っても通る", func(t *testing.T) {
		t.Parallel()
		doc := "# T\n\n<!-- sample\x3areplace-begin -->\nx\n<!-- sample\x3areplace-with -->\n<!-- = Contact: replace this -->\n<!-- sample\x3areplace-end -->\n"
		ja := "> このファイルは `SKILL.md`（正本・英語）の日本語の訳です。\n\n# 題\n\n<!-- sample\x3areplace-begin -->\nx\n<!-- sample\x3areplace-with -->\n<!-- = 連絡先: 差し替える -->\n<!-- sample\x3areplace-end -->\n"
		assert.Empty(t, comparePair(skillPair, doc, ja))
	})

	for name, edit := range map[string]func(string) string{
		"戻る行の本文の中の解釈できない印": func(s string) string {
			return strings.Replace(s, "<!-- = 連絡先: 差し替える -->", "<!-- = # sample\x3a1 -->", 1)
		},
		"戻る行の本文の中の印": func(s string) string {
			return strings.Replace(s, "<!-- = 連絡先: 差し替える -->", "<!-- = # sample\x3aline -->", 1)
		},
		"戻る行の欠け": func(s string) string { return strings.Replace(s, "<!-- = 連絡先: 差し替える -->\n", "", 1) },
		"戻る行の本文の空": func(s string) string {
			return strings.Replace(s, "<!-- = 連絡先: 差し替える -->", "<!-- = -->", 1)
		},
		"印の名前空間の違い": func(s string) string { return strings.ReplaceAll(s, "sample\x3areplace", "other-tool\x3areplace") },
		"印の種類の違い":   func(s string) string { return strings.Replace(s, "sample\x3areplace-with", "sample\x3aline", 1) },
		"戻る行と印の並びの違い": func(s string) string {
			return strings.Replace(s, "<!-- sample\x3areplace-with -->\n<!-- = 連絡先: 差し替える -->", "<!-- = 連絡先: 差し替える -->\n<!-- sample\x3areplace-with -->", 1)
		},
	} {
		t.Run("replace の区間の"+name+"は挙げる", func(t *testing.T) {
			t.Parallel()
			doc := "# T\n\n<!-- sample\x3areplace-begin -->\nx\n<!-- sample\x3areplace-with -->\n<!-- = Contact: replace this -->\n<!-- sample\x3areplace-end -->\n"
			ja := "> このファイルは `SKILL.md`（正本・英語）の日本語の訳です。\n\n# 題\n\n<!-- sample\x3areplace-begin -->\nx\n<!-- sample\x3areplace-with -->\n<!-- = 連絡先: 差し替える -->\n<!-- sample\x3areplace-end -->\n"
			edited := edit(ja)
			require.NotEqual(t, ja, edited, "置き換えが当たっていない")
			got := strings.Join(comparePair(skillPair, doc, edited), "\n")
			assert.Contains(t, got, "印の HTML コメントの並びが食い違います")
		})
	}

	t.Run("参照の定義が定まらない側を挙げる", func(t *testing.T) {
		t.Parallel()
		doc := "# T\n\n[x][<!-- a]\n[y][<!-- a]\n~~~\n-->\n[<!-- a]: a.md\n"
		ja := "> このファイルは `SKILL.md`（正本・英語）の日本語の訳です。\n\n# 題\n\n[x][<!-- a]\n[y][<!-- a]\n~~~\n-->\n[<!-- a]: a.md\n"
		got := comparePair(skillPair, doc, ja+"\n")
		require.Len(t, got, 2, "定まらないことだけを挙げ、構造は比べない")
		assert.Contains(t, got[0], "正本の参照の定義が定まりません")
		assert.Contains(t, got[1], "訳の参照の定義が定まりません")
	})

	t.Run("定義の無い角括弧の地の文は、訳で言い換えてもリンクの食い違いにしない", func(t *testing.T) {
		t.Parallel()
		doc := "# T\n\nUse map[string][]byte.\n"
		ja := "> このファイルは `SKILL.md`（正本・英語）の日本語の訳です。\n\n# 題\n\n文字列をキーにしたバイト列のマップを使う。\n"
		assert.Empty(t, comparePair(skillPair, doc, ja))
	})

	t.Run("定義の無いラベルの後ろの inline のリンクの指し先が違えば挙げる", func(t *testing.T) {
		t.Parallel()
		doc := "# T\n\n[Note][ref](a.md)\n"
		ja := "> このファイルは `SKILL.md`（正本・英語）の日本語の訳です。\n\n# 題\n\n[注][ref](b.md)\n"
		got := comparePair(skillPair, doc, ja)
		require.Len(t, got, 1)
		assert.Contains(t, got[0], "1 番目: 正本 \"a.md\" / 訳 \"b.md\"")
	})

	t.Run("参照の使用が別の定義を指せば、定義の並びが同じでも挙げる", func(t *testing.T) {
		t.Parallel()
		doc := "# T\n\nSee [Guide][a].\n\n[a]: a.md\n[b]: b.md\n"
		ja := "> このファイルは `SKILL.md`（正本・英語）の日本語の訳です。\n\n# 題\n\n[手順][b] を見る。\n\n[a]: a.md\n[b]: b.md\n"
		got := strings.Join(comparePair(skillPair, doc, ja), "\n")
		assert.Contains(t, got, "リンクの指し先の並びが食い違います（正本 3 件・訳 3 件、1 番目: 正本 \"a.md\" / 訳 \"b.md\"）")
	})

	t.Run("生成区間の名前が食い違えば、中身は照らさずに名前を挙げる", func(t *testing.T) {
		t.Parallel()
		ja := strings.Replace(strings.ReplaceAll(pairJa, "_GEN", "_OTHER"), "| a |", "| あ |", 1)
		got := strings.Join(comparePair(skillPair, pairDoc, ja), "\n")
		assert.Contains(t, got, "生成区間の名前の並びが食い違います")
		assert.NotContains(t, got, "の中身が食い違います")
	})

	t.Run("2本目以降のコードフェンスと生成区間の中身も照らす", func(t *testing.T) {
		t.Parallel()
		doc := "# T\n\n```\na\n```\n\n```\nb\n```\n\n<!-- BEGIN_A -->x<!-- END_A -->\n<!-- BEGIN_B -->y<!-- END_B -->\n"
		ja := "> `SKILL.md` の訳\n\n# 題\n\n```\na\n```\n\n```\nc\n```\n\n<!-- BEGIN_A -->x<!-- END_A -->\n<!-- BEGIN_B -->z<!-- END_B -->\n"
		assert.Equal(t, []string{
			"s/SKILL.ja.md: 2 番目のコードフェンスの中身が食い違います（1 行目: 正本 \"b\" / 訳 \"c\"）",
			"s/SKILL.ja.md: 生成区間 B の中身が食い違います（1 行目: 正本 \"y\" / 訳 \"z\"）",
		}, comparePair(skillPair, doc, ja))
	})

	t.Run("訳が front matter を持てば挙げる", func(t *testing.T) {
		t.Parallel()
		got := comparePair(skillPair, pairDoc, "---\nname: x\n---\n"+pairJa)
		assert.Contains(t, strings.Join(got, "\n"), "訳が front matter（頭の --- の行）を持ちます")
	})

	t.Run("BOM の後ろの front matter も挙げる", func(t *testing.T) {
		t.Parallel()
		got := comparePair(skillPair, pairDoc, "\xef\xbb\xbf---\n"+pairJa)
		assert.Contains(t, strings.Join(got, "\n"), "front matter")
	})

	t.Run("注記が無ければ挙げる", func(t *testing.T) {
		t.Parallel()
		ja := strings.SplitN(pairJa, "\n\n", 2)[1]
		got := comparePair(skillPair, pairDoc, ja)
		assert.Equal(t, []string{"s/SKILL.ja.md: 訳の最初の空でない行が、正本 SKILL.md を名指す引用（> で始まる注記）ではありません"}, got)
	})

	t.Run("注記が正本の名前を名指さなければ挙げる", func(t *testing.T) {
		t.Parallel()
		ja := strings.Replace(pairJa, "`SKILL.md`", "`README.md`", 1)
		got := comparePair(skillPair, pairDoc, ja)
		require.NotEmpty(t, got)
		assert.Equal(t, "s/SKILL.ja.md: 訳の頭の注記が正本の名前 SKILL.md を名指しません", got[0])
	})
}

func Test_noteEnd(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		in      string
		end     int
		problem string
	}{
		"空行の後ろの注記の続く行まで":      {in: "\n> `a.md` の訳\n> 続き\n\n# x", end: 3},
		"字下げ3つの引用も注記":         {in: "   > a.md の訳", end: 1},
		"字下げ4つは引用でない":         {in: "    > a.md の訳", problem: "引用（> で始まる注記）ではありません"},
		"空の文書":                {in: "\n\n", problem: "引用（> で始まる注記）ではありません"},
		"名前を名指さない":            {in: "> 訳です", problem: "名指しません"},
		"注記が2行目でだけ名指すのは名指さない": {in: "> 訳です\n> a.md", problem: "名指しません"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			end, problem := noteEnd(strings.Split(tc.in, "\n"), "a.md")
			assert.Equal(t, tc.end, end)
			if tc.problem == "" {
				assert.Empty(t, problem)
			} else {
				assert.Contains(t, problem, tc.problem)
			}
		})
	}
}

func Test_namesFile(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		line string
		want bool
	}{
		"バッククォートの中":  {line: "> `README.md`（正本）", want: true},
		"文の中":        {line: "> README.md の訳", want: true},
		"行末の句点":      {line: "> see README.md.", want: true},
		"全角の括弧に挟まれる": {line: "> （README.md）", want: true},
		"前に名前の文字":    {line: "> XREADME.md", want: false},
		"後ろに名前の文字":   {line: "> README.mdx", want: false},
		"後ろに拡張子":     {line: "> README.md.bak", want: false},
		"パスの一部":      {line: "> docs/README.md", want: false},
		"2つ目で名指す":    {line: "> XREADME.md と README.md", want: true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.want, namesFile(tc.line, "README.md"))
		})
	}
}

func Test_frontMatterEnd(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		in   string
		want int
	}{
		"--- で閉じる":    {in: "---\na: b\n---\n# x", want: 3},
		"... で閉じる":    {in: "---\na: b\n...\n", want: 3},
		"閉じなければ無いとする": {in: "---\na: b\n", want: 0},
		"頭が --- でない":  {in: "# x\n---\n", want: 0},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.want, frontMatterEnd(strings.Split(tc.in, "\n")))
		})
	}
}

func Test_diffSeq(t *testing.T) {
	t.Parallel()

	t.Run("同じなら空", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, diffSeq("x", []string{"a"}, []string{"a"}))
		assert.Empty(t, diffSeq("x", nil, nil))
	})

	t.Run("長い値は切って載せる", func(t *testing.T) {
		t.Parallel()
		long := strings.Repeat("あ", maxShown+10)
		got := diffSeq("x", []string{long}, nil)
		assert.Contains(t, got, strings.Repeat("あ", maxShown)+"…")
		assert.NotContains(t, got, strings.Repeat("あ", maxShown+1))
		assert.Contains(t, got, "訳 （無し）")
	})
}

func Test_diffLines(t *testing.T) {
	t.Parallel()

	assert.Empty(t, diffLines("x", "a\nb", "a\nb"))
	assert.Contains(t, diffLines("x", "a\nb", "a"), "2 行目: 正本 \"b\" / 訳 （無し）")
}

func Test_checkPair(t *testing.T) {
	t.Parallel()

	t.Run("木から対を読んで照らす", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		write(t, root, skillPair.doc, pairDoc)
		write(t, root, skillPair.ja, strings.Replace(pairJa, "## 使い方", "### 使い方", 1))
		got, err := checkPair(root, skillPair)
		require.NoError(t, err)
		require.Len(t, got, 1)
		assert.Contains(t, got[0], "見出しの階層の並び")
	})

	for name, missing := range map[string]string{"正本": skillPair.doc, "訳": skillPair.ja} {
		t.Run(name+"が無ければ errRead", func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			write(t, root, skillPair.doc, pairDoc)
			write(t, root, skillPair.ja, pairJa)
			require.NoError(t, os.Remove(filepath.Join(root, filepath.FromSlash(missing))))
			_, err := checkPair(root, skillPair)
			require.ErrorIs(t, err, errRead)
			assert.Contains(t, err.Error(), missing)
		})
	}
}

func Test_isQuote(t *testing.T) {
	t.Parallel()

	for in, want := range map[string]bool{
		"> a":     true,
		">":       true,
		"   > a":  true,
		"    > a": false,
		"a > b":   false,
		"":        false,
	} {
		t.Run(in, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, want, isQuote(in))
		})
	}
}

func Test_nameRune(t *testing.T) {
	t.Parallel()

	for _, r := range "aZ09_-./" {
		assert.True(t, nameRune(r), string(r))
	}
	for _, r := range " `（あ" {
		assert.False(t, nameRune(r), string(r))
	}
}

func Test_pluck(t *testing.T) {
	t.Parallel()

	assert.Equal(t, []string{"a", "b"}, pluck([]fence{{info: "a"}, {info: "b"}}, func(f fence) string { return f.info }))
	assert.Equal(t, []string{}, pluck([]fence(nil), func(f fence) string { return f.info }))
}

func Test_shown(t *testing.T) {
	t.Parallel()

	assert.Equal(t, `"a\tb"`, shown([]string{"a\tb"}, 0))
	assert.Equal(t, "（無し）", shown([]string{"a"}, 1))
	assert.Equal(t, `"`+strings.Repeat("x", maxShown)+`"`, shown([]string{strings.Repeat("x", maxShown)}, 0))
	assert.Equal(t, `"`+strings.Repeat("x", maxShown)+`…"`, shown([]string{strings.Repeat("x", maxShown+1)}, 0))
}

func Test_unsettledSides(t *testing.T) {
	t.Parallel()

	assert.Nil(t, unsettledSides(structure{}, structure{}))
	assert.Equal(t, []string{
		"正本の参照の定義が定まりません（リンクの文字かラベルの中の <!-- がコメントの境界を動かします）",
		"訳の参照の定義が定まりません（リンクの文字かラベルの中の <!-- がコメントの境界を動かします）",
	}, unsettledSides(structure{unsettled: true}, structure{unsettled: true}))
	got := unsettledSides(structure{}, structure{unsettled: true})
	require.Len(t, got, 1)
	assert.True(t, strings.HasPrefix(got[0], "訳の"))
}

func Test_diffStructure(t *testing.T) {
	t.Parallel()

	t.Run("同じ構造は食い違わない", func(t *testing.T) {
		t.Parallel()
		s := structure{headings: []string{"#"}, links: []string{"a"}, fences: []fence{{info: "sh", body: "x"}}}
		assert.Nil(t, diffStructure(s, s))
	})

	t.Run("見出し・フェンス・リンク・印・生成区間の順に挙げる", func(t *testing.T) {
		t.Parallel()
		a := structure{
			headings: []string{"#"}, fences: []fence{{info: "sh"}}, links: []string{"a"},
			markers: []marker{{text: "<!-- END_X -->"}}, regions: []region{{name: "X"}},
		}
		got := diffStructure(a, structure{})
		require.Len(t, got, 5)
		for i, what := range []string{"見出しの階層の並び", "コードフェンスの info string の並び", "リンクの指し先の並び", "印の HTML コメントの並び", "生成区間の名前の並び"} {
			assert.True(t, strings.HasPrefix(got[i], what+"が食い違います"), got[i])
		}
	})
}

func Test_diffFences(t *testing.T) {
	t.Parallel()

	t.Run("info string の並びが食い違えば中身は比べない", func(t *testing.T) {
		t.Parallel()
		got := diffFences([]fence{{info: "sh", body: "a"}}, []fence{{info: "go", body: "b"}})
		assert.True(t, strings.HasPrefix(got, "コードフェンスの info string の並びが食い違います"), got)
	})

	t.Run("中身は最初の食い違いだけを挙げる", func(t *testing.T) {
		t.Parallel()
		got := diffFences([]fence{{body: "a"}, {body: "b"}, {body: "c"}}, []fence{{body: "a"}, {body: "x"}, {body: "y"}})
		assert.Equal(t, "2 番目のコードフェンスの中身が食い違います（1 行目: 正本 \"b\" / 訳 \"x\"）", got)
	})

	t.Run("同じなら空", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, diffFences([]fence{{info: "sh", body: "a"}}, []fence{{info: "sh", body: "a"}}))
	})
}

func Test_diffRegions(t *testing.T) {
	t.Parallel()

	t.Run("名前の並びが食い違えば中身は比べない", func(t *testing.T) {
		t.Parallel()
		got := diffRegions([]region{{name: "A", body: "x"}}, []region{{name: "B", body: "y"}})
		require.Len(t, got, 1)
		assert.True(t, strings.HasPrefix(got[0], "生成区間の名前の並びが食い違います"), got[0])
	})

	t.Run("中身は食い違う区間ごとに挙げる", func(t *testing.T) {
		t.Parallel()
		got := diffRegions([]region{{name: "A", body: "a"}, {name: "B", body: "b"}, {name: "C", body: "c"}},
			[]region{{name: "A", body: "x"}, {name: "B", body: "b"}, {name: "C", body: "y"}})
		assert.Equal(t, []string{
			"生成区間 A の中身が食い違います（1 行目: 正本 \"a\" / 訳 \"x\"）",
			"生成区間 C の中身が食い違います（1 行目: 正本 \"c\" / 訳 \"y\"）",
		}, got)
	})

	t.Run("同じなら nil", func(t *testing.T) {
		t.Parallel()
		assert.Nil(t, diffRegions([]region{{name: "A", body: "a"}}, []region{{name: "A", body: "a"}}))
	})
}

func Test_diffFragments(t *testing.T) {
	t.Parallel()

	doc := extract("# T\n\n## Use\n\n[a](x.md#use) [b](#use)\n", 0)
	t.Run("ほかのファイルのアンカーが同じで、同じ文書のアンカーが同じ見出しを指せば空", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, diffFragments(doc, extract("# 題\n\n## 使い方\n\n[a](x.md#use) [b](#使い方)\n", 0)))
	})
	t.Run("ほかのファイルのアンカーの字面が違えば挙げる", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, "リンクのアンカーの並びが食い違います（正本 2 件・訳 2 件、1 番目: 正本 \"#use\" / 訳 \"#使い方\"）",
			diffFragments(doc, extract("# 題\n\n## 使い方\n\n[a](x.md#使い方) [b](#使い方)\n", 0)))
	})
	t.Run("指し先の並びが食い違えば、アンカーは挙げない", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, diffFragments(doc, extract("# 題\n\n[a](y.md#zzz)\n", 0)))
	})
}

func Test_fragmentKey(t *testing.T) {
	t.Parallel()

	anchors := anchorSet{"use": "h1", "pin": "id:pin", "": "h2"}
	for name, tc := range map[string]struct{ raw, want string }{
		"# が無ければ空":              {raw: "x.md", want: ""},
		"ほかのファイルは字面":            {raw: "x.md#Use", want: "#Use"},
		"同じ文書の見出しは位置":           {raw: "#use", want: "同じ文書の h1"},
		"同じ文書の明示のアンカー":          {raw: "#pin", want: "同じ文書の id:pin"},
		"同じ文書の当たらないアンカーは ? と字面": {raw: "#nope", want: "同じ文書の ?nope"},
		"同じ文書の %xx は戻して引く":      {raw: "#%75se", want: "同じ文書の h1"},
		"同じ文書の戻せない %xx は ? と字面": {raw: "#%zz", want: "同じ文書の ?%zz"},
		"クエリだけの指し先は同じ文書":        {raw: "?view=1#use", want: "同じ文書の h1"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.want, fragmentKey(ref{raw: tc.raw}, anchors))
		})
	}
}
