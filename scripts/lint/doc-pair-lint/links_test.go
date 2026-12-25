package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// linkRepo は files を書いた木を作り、root と追跡されたファイルの一覧を返します。
func linkRepo(t *testing.T, files map[string]string) (string, []string) {
	t.Helper()
	root := t.TempDir()
	for f, body := range files {
		write(t, root, f, body)
	}

	return root, keys(files)
}

func Test_newTree(t *testing.T) {
	t.Parallel()

	got := newTree([]string{"a/b/c.md", "d.md"})
	assert.Equal(t, map[string]bool{"a/b/c.md": true, "d.md": true}, got.files)
	assert.Equal(t, map[string]bool{"a": true, "a/b": true}, got.dirs, "ファイルを持つ祖先のディレクトリをすべて持つ。直下（.）は持たない")
}

func Test_checkLinks(t *testing.T) {
	t.Parallel()

	t.Run("問題のある行を、文書と行と字面を添えて挙げ、件数を数える", func(t *testing.T) {
		t.Parallel()
		root, tracked := linkRepo(t, map[string]string{
			"a.md": "# A\n\n[ok](b.md#bee) [bad](b.md#nope) [def]: b.md\n\n[d]: b.md\n\n[self](#a) <https://e.example>\n",
			"b.md": "# Bee\n",
		})
		r, err := checkLinks(root, []string{"a.md"}, tracked)
		require.NoError(t, err)
		assert.Equal(t, []string{`a.md:3: リンク "b.md#nope" のアンカー "#nope" が、"b.md" の見出しにも明示のアンカーにもありません`}, r.findings)
		assert.Empty(t, r.miscounts)
		assert.Equal(t, 4, r.internal, "外のリンクは数えない")
		assert.Equal(t, 2, r.pathLinks, "参照の定義と同じ文書の中のアンカーだけのリンクは、パスを持つ使用に数えない")
	})

	t.Run("抽出が行をまたぐリンクを取りこぼせば、素朴な数えと食い違う", func(t *testing.T) {
		t.Parallel()
		root, tracked := linkRepo(t, map[string]string{"a.md": "# A\n\n[長い\n文字](gone.md) と [bad](missing.md)\n"})
		r, err := checkLinks(root, []string{"a.md"}, tracked)
		require.NoError(t, err)
		assert.Equal(t, []string{"a.md: 抽出したリンクの数 1 が、素朴な数え（`](` と参照の定義の形の行と href・src）2 と食い違います"}, r.miscounts)
		assert.Empty(t, r.findings, "食い違った文書のリンクは照らさない（壊れた missing.md も挙げない）")
		assert.Zero(t, r.internal)
		assert.Zero(t, r.pathLinks)
	})

	t.Run("抽出が素朴な数えより多く拾っても、食い違う", func(t *testing.T) {
		t.Parallel()
		root, tracked := linkRepo(t, map[string]string{"a.md": "# A\n\n```a`b\n[x](a.md)\n"})
		r, err := checkLinks(root, []string{"a.md"}, tracked)
		require.NoError(t, err)
		require.Len(t, r.miscounts, 1)
		assert.Contains(t, r.miscounts[0], "抽出したリンクの数 1 が、素朴な数え（`](` と参照の定義の形の行と href・src）0 と食い違います", "info string にバッククォートを持つ行は、抽出ではフェンスでなく、素朴な数えではフェンスになる")
	})

	t.Run("HTML の href と src は、引用符が無くても指し先とアンカーを照らす", func(t *testing.T) {
		t.Parallel()
		root, tracked := linkRepo(t, map[string]string{
			"a.md": "# A\n\n<a href=gone.md>x</a> <img src='b.md#missing'> <a data-href=\"nope.md\">y</a> <a href=\"a&amp;b.md\">z</a>\n",
			"b.md": "# B\n", "a&b.md": "# AB\n",
		})
		r, err := checkLinks(root, []string{"a.md"}, tracked)
		require.NoError(t, err)
		assert.Empty(t, r.miscounts, "data-href はどちらの数えもリンクにしない")
		assert.Equal(t, []string{
			`a.md:3: リンク "gone.md" の指し先 "gone.md" が、追跡されたファイルにもディレクトリにもありません`,
			`a.md:3: リンク "b.md#missing" のアンカー "#missing" が、"b.md" の見出しにも明示のアンカーにもありません`,
		}, r.findings, "属性の文字の参照は戻して照らす（a&amp;b.md は a&b.md）")
	})

	t.Run("参照の定義の定まらない文書は、照らさずに挙げる", func(t *testing.T) {
		t.Parallel()
		root, tracked := linkRepo(t, map[string]string{"a.md": "[x][<!-- a]\n[y][<!-- a]\n~~~\n-->\n[<!-- a]: a.md\n"})
		r, err := checkLinks(root, []string{"a.md"}, tracked)
		require.NoError(t, err)
		require.Len(t, r.findings, 1)
		assert.Contains(t, r.findings[0], "a.md: 参照の定義が定まらないので、リンクを照らせません")
	})

	t.Run("照らせない文書の後ろの文書も照らす", func(t *testing.T) {
		t.Parallel()
		root, tracked := linkRepo(t, map[string]string{
			"a.md": "# A\n\n[長い\n文字](gone.md)\n",
			"b.md": "[x][<!-- a]\n[y][<!-- a]\n~~~\n-->\n[<!-- a]: a.md\n",
			"c.md": "# C\n\n[x](gone.md)\n",
		})
		r, err := checkLinks(root, []string{"a.md", "b.md", "c.md"}, tracked)
		require.NoError(t, err)
		require.Len(t, r.miscounts, 1)
		require.Len(t, r.findings, 2)
		assert.Contains(t, r.findings[0], "b.md: 参照の定義が定まらない")
		assert.Equal(t, `c.md:3: リンク "gone.md" の指し先 "gone.md" が、追跡されたファイルにもディレクトリにもありません`, r.findings[1])
	})

	t.Run("参照の使用は件数の照合で数えず、指し先は照らす", func(t *testing.T) {
		t.Parallel()
		root, tracked := linkRepo(t, map[string]string{"a.md": "# A\n\n[u][d] [v][d]\n\n[d]: gone.md\n"})
		r, err := checkLinks(root, []string{"a.md"}, tracked)
		require.NoError(t, err)
		assert.Empty(t, r.miscounts, "使用2つと定義1つは、素朴な数えの定義1つと揃う")
		assert.Len(t, r.findings, 3, "定義と2つの使用のそれぞれを照らす")
		assert.Equal(t, 2, r.pathLinks)
	})

	t.Run("front matter のある文書の行はファイルの頭から数える", func(t *testing.T) {
		t.Parallel()
		root, tracked := linkRepo(t, map[string]string{"a.md": "---\nname: x\n---\n# A\n\n[x](gone.md)\n"})
		r, err := checkLinks(root, []string{"a.md"}, tracked)
		require.NoError(t, err)
		require.Len(t, r.findings, 1)
		assert.True(t, strings.HasPrefix(r.findings[0], "a.md:6: "), r.findings[0])
	})

	t.Run("文書を読めなければ errRead", func(t *testing.T) {
		t.Parallel()
		_, err := checkLinks(t.TempDir(), []string{"gone.md"}, []string{"gone.md"})
		require.ErrorIs(t, err, errRead)
	})

	t.Run("アンカーを引く指し先を読めなければ errRead", func(t *testing.T) {
		t.Parallel()
		root, _ := linkRepo(t, map[string]string{"a.md": "[x](b.md#y)\n"})
		_, err := checkLinks(root, []string{"a.md"}, []string{"a.md", "b.md"})
		require.ErrorIs(t, err, errRead)
	})
}

func Test_linkChecker_check(t *testing.T) {
	t.Parallel()

	root, tracked := linkRepo(t, map[string]string{
		"a/a.md":          "# A\n\n## Dup\n\n## Dup\n\n## Dup-1\n\n<a id=\"pin\"></a> <a name='nm'></a>\n",
		"a/b.md":          "# Bee\n",
		"a/sub/README.md": "# Sub\n\n## Supported\n",
		"a/x.go":          "package x\n",
		"c d.md":          "# Space\n",
		"a/nore/x.txt":    "x\n",
	})
	for name, tc := range map[string]struct {
		raw  string
		want string
	}{
		"外のリンクは照らさない":              {raw: "https://e.example/#x"},
		"// で始まるリンクは照らさない":         {raw: "//e.example/a"},
		"同じディレクトリのファイル":            {raw: "b.md"},
		"見出しのアンカー":                 {raw: "b.md#bee"},
		"アンカーは大文字でもよい":             {raw: "b.md#BEE"},
		"同じアンカーの2つ目は -1":           {raw: "#dup-1"},
		"続けた名前が在れば番号を進める":          {raw: "#dup-1-1"},
		"二重引用符の id":                {raw: "#pin"},
		"一重引用符の name":              {raw: "#nm"},
		"ディレクトリ":                   {raw: "sub"},
		"末尾が / のディレクトリ":            {raw: "sub/"},
		"ディレクトリの README.md のアンカー":  {raw: "sub/#supported"},
		"/ で始まればリポジトリ直下から":         {raw: "/a/b.md"},
		"%xx を戻す":                  {raw: "../c%20d.md#space"},
		"? の後ろは見ない":                {raw: "b.md?plain=1#bee"},
		"バックスラッシュの逃がしを外す":          {raw: `b\.md`},
		".md でないファイルの # の後ろは照らさない": {raw: "x.go#L1"},
		"直下":           {raw: "/"},
		"空のアンカーは照らさない": {raw: "b.md#"},
		"README の無いディレクトリのアンカーは照らさない": {raw: "nore/#x"},
		"クエリだけの同じ文書のアンカー":             {raw: "?view=1#dup-1"},
		"無い見出しのアンカー":                  {raw: "b.md#nope", want: `のアンカー "#nope" が、"a/b.md" の見出しにも明示のアンカーにもありません`},
		"ディレクトリの README.md の無いアンカー":   {raw: "sub#nope", want: `のアンカー "#nope" が、"a/sub/README.md" の見出しにも明示のアンカーにもありません`},
		"無いファイル":           {raw: "gone.md", want: `の指し先 "a/gone.md" が、追跡されたファイルにもディレクトリにもありません`},
		"末尾が / のファイル":      {raw: "b.md/", want: `の指し先 "a/b.md" は末尾が / ですが、追跡されたファイルを持つディレクトリではありません`},
		"外へ出る":             {raw: "../../x.md", want: "の指し先がリポジトリの外へ出ます"},
		"/ で始まって外へ出る":      {raw: "/../b.md", want: "の指し先がリポジトリの外へ出ます"},
		"ちょうど直下の上":         {raw: "../..", want: "の指し先がリポジトリの外へ出ます"},
		"%2F で区切る":         {raw: "x%2F..%2F..%2Fb.md", want: "の指し先の段が %2F（/）を含みます。区切りは / で書きます"},
		"%xx を戻せない指し先":     {raw: "%zz.md", want: "の指し先の %xx を戻せません"},
		"%xx を戻せないアンカー":    {raw: "b.md#%zz", want: "のアンカーの %xx を戻せません"},
		"改行を含むアンカーは引用して出す": {raw: "b.md#%0A::warning::x", want: `のアンカー "#\n::warning::x" が`},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			c := linkChecker{root: root, tree: newTree(tracked), anchors: map[string]anchorSet{}}
			got, err := c.check("a/a.md", ref{raw: tc.raw, kind: kindInline})
			require.NoError(t, err)
			if tc.want == "" {
				assert.Empty(t, got)

				return
			}
			assert.Contains(t, got, tc.want)
		})
	}

	t.Run("パスを持つ使用だけを pathLinks に数える", func(t *testing.T) {
		t.Parallel()
		c := linkChecker{root: root, tree: newTree(tracked), anchors: map[string]anchorSet{}}
		for _, r := range []ref{{raw: "b.md", kind: kindDef}, {raw: "#a", kind: kindInline}, {raw: "b.md", kind: kindUse}, {raw: "https://e.example", kind: kindInline}} {
			_, err := c.check("a/a.md", r)
			require.NoError(t, err)
		}
		assert.Equal(t, 3, c.internal)
		assert.Equal(t, 1, c.pathLinks)
	})
}

func Test_unescape(t *testing.T) {
	t.Parallel()

	t.Run("%xx を戻す", func(t *testing.T) {
		t.Parallel()
		got, ok := unescape("a%20b")
		require.True(t, ok)
		assert.Equal(t, "a b", got)
	})
	t.Run("戻せなければ偽", func(t *testing.T) {
		t.Parallel()
		_, ok := unescape("%zz")
		assert.False(t, ok)
	})
}

func Test_unescapePath(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct{ in, want, problem string }{
		"段ごとに戻す":          {in: "a%20b/c", want: "a b/c"},
		"戻した段が / を含めば挙げる": {in: "a%2Fb", problem: "の指し先の段が %2F（/）を含みます。区切りは / で書きます"},
		"戻せなければ挙げる":       {in: "a/%zz", problem: "の指し先の %xx を戻せません"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got, problem := unescapePath(tc.in)
			assert.Equal(t, tc.want, got)
			assert.Equal(t, tc.problem, problem)
		})
	}
}

func Test_resolve(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		from, p string
		want    string
		ok      bool
	}{
		"空なら参照元自身":         {"a/b.md", "", "a/b.md", true},
		"参照元のディレクトリからの相対":  {"a/b.md", "../c/d.md", "c/d.md", true},
		"/ で始まればリポジトリ直下から": {"a/b.md", "/c/d.md", "c/d.md", true},
		"直下のディレクトリは空":      {"a/b.md", "..", "", true},
		"末尾の / は落とす":       {"a/b.md", "../c/", "c", true},
		"外へ出れば偽":           {"a/b.md", "../../x.md", "", false},
		"/ で始まっても外へ出れば偽":   {"a/b.md", "/../x.md", "", false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got, ok := resolve(tc.from, tc.p)
			assert.Equal(t, tc.ok, ok)
			assert.Equal(t, tc.want, got)
		})
	}
}

func Test_anchorSet_find(t *testing.T) {
	t.Parallel()

	a := anchorSet{"usage": "h1", "Pin": "id:Pin"}
	t.Run("小文字にして引く", func(t *testing.T) {
		t.Parallel()
		at, ok := a.find("Usage")
		require.True(t, ok)
		assert.Equal(t, "h1", at)
	})
	t.Run("明示のアンカーはそのままの字面でも引く", func(t *testing.T) {
		t.Parallel()
		at, ok := a.find("Pin")
		require.True(t, ok)
		assert.Equal(t, "id:Pin", at)
	})
	t.Run("無ければ偽", func(t *testing.T) {
		t.Parallel()
		_, ok := a.find("nope")
		assert.False(t, ok)
	})
}

func Test_linkChecker_anchorsOf(t *testing.T) {
	t.Parallel()

	root, tracked := linkRepo(t, map[string]string{"a.md": "---\ntitle: x\n---\n# A\n\n```\n<a id=\"ghost\"></a>\n# Fenced\n```\n"})
	c := linkChecker{root: root, tree: newTree(tracked), anchors: map[string]anchorSet{}}
	got, err := c.anchorsOf("a.md")
	require.NoError(t, err)
	assert.Equal(t, anchorSet{"a": "h0"}, got, "front matter とフェンスの中の見出し・明示のアンカーは数えない")
	require.NoError(t, os.Remove(filepath.Join(root, "a.md")))
	again, err := c.anchorsOf("a.md")
	require.NoError(t, err, "読んだ文書は写しから返す")
	assert.Equal(t, got, again)
}

func Test_structureAnchors(t *testing.T) {
	t.Parallel()

	got := structureAnchors(structure{anchorTexts: []string{"A", "B"}, anchors: []string{"pin", "a"}})
	assert.Equal(t, anchorSet{"a": "h0", "b": "h1", "pin": "id:pin"}, got, "見出しと同じ名前の明示のアンカーは、見出しを優先する")
}

func Test_headingAnchors(t *testing.T) {
	t.Parallel()

	t.Run("同じアンカーは2つ目から -1・-2 と続き、続けた名前が在れば番号を進める", func(t *testing.T) {
		t.Parallel()
		got := headingAnchors([]string{"A", "A-1", "A", "a"})
		assert.Equal(t, anchorSet{"a": "h0", "a-1": "h1", "a-2": "h2", "a-3": "h3"}, got)
	})

	t.Run("番号付きの名前が後から来れば、その名前にさらに番号を付ける", func(t *testing.T) {
		t.Parallel()
		got := headingAnchors([]string{"Dup", "Dup", "Dup-1"})
		assert.Equal(t, anchorSet{"dup": "h0", "dup-1": "h1", "dup-1-1": "h2"}, got)
	})

	t.Run("見出しの描画される文字からアンカーを作る", func(t *testing.T) {
		t.Parallel()
		got := headingAnchors([]string{"See [the guide](x.md#y)", "A &amp; B", "`code` *x*", "[`API`](guide.md)", "\\![Logo](ok.png)", "`[x](guide.md)`", "`[x](y)` [z](w)"})
		assert.Equal(t, anchorSet{"see-the-guide": "h0", "a--b": "h1", "code-x": "h2", "api": "h3", "logo": "h4", "xguidemd": "h5", "xy-z": "h6"}, got)
	})

	t.Run("見出しが無ければ空", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, headingAnchors(nil))
	})
}

func Test_plainCode(t *testing.T) {
	t.Parallel()

	assert.Equal(t, "<T> and Init", plainCode("`<T>` and __Init__"), "code の中は字面のまま、外は描画される文字")
}

func Test_hideCodeSpans(t *testing.T) {
	t.Parallel()

	got, spans := hideCodeSpans("a `b` c ` d")
	assert.Equal(t, "a \ue0100\ue011 c ` d", got, "閉じの無いバッククォートは退避しない")
	assert.Equal(t, []string{"`b`"}, spans)
}

func Test_showCodeSpans(t *testing.T) {
	t.Parallel()

	assert.Equal(t, "a `b` `c`", showCodeSpans("a \ue0100\ue011 \ue0101\ue011", []string{"`b`", "`c`"}))
}

func Test_plainHeading(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct{ in, want string }{
		"inline code の中は字面のまま":      {"`<T>` and `__init__`", "<T> and __init__"},
		"inline code の外は描画される文字にする": {"__Init__ `x`", "Init x"},
		"閉じの無いバッククォートはただの文字":        {"a ` b", "a ` b"},
		"逃がしたバッククォートは code を開かない":   {"\\`a\\` b", "`a` b"},
		"2つのバッククォートで囲んだ code":       {"``a ` b``", "a ` b"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.want, plainHeading(tc.in))
		})
	}
}

func Test_plainText(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct{ in, want string }{
		"リンクは文字だけ":        {"See [the guide](x.md#y) now", "See the guide now"},
		"参照の使用は文字だけ":      {"See [docs][d]", "See docs"},
		"画像は alt ごと落とす":   {"![logo](x.png) Title", " Title"},
		"autolink は中身だけ":  {"<https://e.example>", "https://e.example"},
		"HTML のタグを落とす":    {"A <code>b</code> c", "A b c"},
		"タグでない < > は残す":   {"a < b > c", "a < b > c"},
		"HTML コメントを落とす":   {"Title <!-- a > b -->", "Title "},
		"強調の記号を外す":        {"_Foo_ **bar** *baz* __qux__", "Foo bar baz qux"},
		"語の中の _ は残す":      {"snake_case_name", "snake_case_name"},
		"文字の参照を戻す":        {"A &amp; B", "A & B"},
		"バックスラッシュの逃がしを外す": {"a\\_b\\*", "a_b*"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.want, plainText(tc.in))
		})
	}
}

func Test_slug(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct{ in, want string }{
		"小文字にし、空白を - にする":     {"Look up denials in CloudTrail", "look-up-denials-in-cloudtrail"},
		"記号を落とし、数字は残す":        {"2.0b Create the profile for aws login", "20b-create-the-profile-for-aws-login"},
		"- と _ は残し、ほかの記号は落とす": {"a_b-c & d?", "a_b-c--d"},
		"日本語の文字は残し、全角の記号は落とす": {"段2: plan で突合する（再）", "段2-plan-で突合する再"},
		"前後の空白は落とす":           {"  Usage  ", "usage"},
		"空白の続きはそれぞれ - になる":    {"a  b", "a--b"},
		"ドットとスラッシュは落ちる":       {"3.11 docs/setup", "311-docssetup"},
		"結合文字は残す":             {in: "か\u3099き", want: "か\u3099き"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.want, slug(tc.in))
		})
	}
}

func Test_atxText(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct{ in, want string }{
		"前後の空白を落とす":           {"  Title  ", "Title"},
		"空白の後ろの閉じの # を落とす":    {"Title ##", "Title"},
		"空白の無い # は文字の一部として残す": {"C#", "C#"},
		"# だけなら空":             {"###", ""},
		"閉じの # の後ろの空白も落とす":    {"Title #  ", "Title"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.want, atxText(tc.in))
		})
	}
}

func Test_extractedCount(t *testing.T) {
	t.Parallel()

	s := structure{refs: []ref{{kind: kindInline}, {kind: kindDef}, {kind: kindUse}, {kind: kindAuto}, {kind: kindHTML}}}
	assert.Equal(t, 3, extractedCount(s), "参照の使用と autolink は素朴な数えが数えない形なので除く")
}

func Test_naiveLinkCount(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		in   string
		skip int
		want int
	}{
		"inline のリンクと画像":                  {in: "[a](x) ![b](y) [![c](z)](w)\n", want: 4},
		"参照の定義の形の行":                       {in: "[r]: x.md\n   [s]: y\n", want: 2},
		"字下げ4つの定義の形は数えない":                 {in: "    [r]: x.md\n", want: 0},
		"href と src":                      {in: "<a href=\"x\">a</a> <img src='y'> <a id=\"z\">\n", want: 2},
		"フェンスの中は数えない":                     {in: "```\n[a](x)\n```\n~~~~\n[b](y)\n~~~~\n[c](z)\n", want: 1},
		"閉じの短いフェンスは閉じない":                  {in: "````\n```\n[a](x)\n````\n", want: 0},
		"コメントの中は数えない":                     {in: "<!-- [a](x) -->[b](y)\n<!--\n[c](z)\n-->\n", want: 1},
		"inline code の中の <!-- はコメントを開かない": {in: "`<!--` [a](x)\n[b](y)\n", want: 2},
		"inline code の中は数えない":             {in: "`[a](x)` [b](y)\n", want: 1},
		"行をまたぐリンクの後ろの行の ]( を数える":          {in: "[長い\n文字](x)\n", want: 1},
		"skip の行は数えない":                    {in: "[a](x)\n[b](y)\n", skip: 1, want: 1},
		"リンクが無ければ0":                       {in: "# x\n", want: 0},
		"title の中の ]( は数えない":              {in: "[ok](a.md \"例 ]( です\") [b](c.md 'd ](')\n", want: 2},
		"コメントの中のフェンスは開かない":                {in: "<!--\n```\n-->\n[a](x)\n", want: 1},
		"後ろに文字のあるフェンスは閉じない":               {in: "```\n```go\n[a](x)\n```\n", want: 0},
		"data-href は数えない":                 {in: "<a data-href=\"x\" href=\"y\">\n", want: 1},
		"引用符の無い href":                     {in: "<a href=y>\n", want: 1},
		"地の文の引用符の中のリンクは数える":               {in: "(Guide \"[T](https://e.example/a)\").\n", want: 1},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.want, naiveLinkCount(tc.in, tc.skip))
		})
	}
}

func Test_outsideComments(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		in, want    string
		start, open bool
	}{
		"コメントの無い行":       {in: "a b", want: "a b"},
		"行の中で閉じるコメント":    {in: "a<!-- x -->b", want: "ab"},
		"行の終わりで開いたまま":    {in: "a<!-- x", want: "a", open: true},
		"コメントの中で始まり閉じる":  {in: "x -->b", want: "b", start: true},
		"コメントの中で始まり閉じない": {in: "x", want: "", start: true, open: true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got, open := outsideComments(tc.in, tc.start)
			assert.Equal(t, tc.want, got)
			assert.Equal(t, tc.open, open)
		})
	}
}

func Test_naiveAttrCount(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		in   string
		want int
	}{
		"a の href":  {in: `<a href="x">`, want: 1},
		"img の src": {in: `<IMG SRC=y>`, want: 1},
		"a の src と img の href は数えない": {in: `<a src="x"><img href="y">`, want: 0},
		"data-href は数えない":            {in: `<a data-href="x">`, want: 0},
		"1つのタグの2つの href":             {in: `<a href="x" href="y">`, want: 2},
		"タグが無ければ0":                   {in: "text", want: 0},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.want, naiveAttrCount(tc.in))
		})
	}
}

func Test_inlineLinkOutsideCode(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		in   string
		want bool
	}{
		"inline のリンク":     {in: "[a](b)", want: true},
		"参照の使用":           {in: "[a][b]", want: true},
		"code の中のリンクの形だけ": {in: "`[x](guide.md)`", want: false},
		"逃がした ]( はリンクでない": {in: `a\](b`, want: false},
		"リンクの形が無い":        {in: "Usage", want: false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.want, inlineLinkOutsideCode(tc.in))
		})
	}
}

func Test_escapeReplacers(t *testing.T) {
	t.Parallel()

	esc, sym, back := escapeReplacers("*_")
	t.Run("逃がした記号を私用領域の文字へ写す", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, "ab", esc.Replace(`a\*b\_`))
	})
	t.Run("私用領域の文字を記号へ戻す", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, "a*b_", sym.Replace("ab"))
	})
	t.Run("私用領域の文字を逃がした形へ戻す", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, `a\*b\_`, back.Replace("ab"))
	})
}
