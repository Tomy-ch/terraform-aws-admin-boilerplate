package main

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func Test_parseDecl(t *testing.T) {
	t.Parallel()

	t.Run("免除と猶予の表を、見出しの行の番号とともに読む", func(t *testing.T) {
		t.Parallel()
		in := "# 注釈\n[[exempt]]\npath = \"CLAUDE.md\" # 行末の注釈\nreason = \"参照 # だけ\"\n\n" +
			"[[pending]]\npaths = [\n  \"docs/**\",\n  \"a/[b]*.md\", # 文字クラス\n]\nexpires = \"2027-01-31\"\nreason = \"未訳\"\n" +
			"[[pending]]\npaths = [\"x.md\", \"y.md\"]\nexpires = \"2027-02-01\"\nreason = \"r\"\n"
		got, err := parseDecl([]byte(in))
		require.NoError(t, err)
		assert.Equal(t, decl{
			exempt: []exemptEntry{{line: 2, path: "CLAUDE.md", reason: "参照 # だけ"}},
			pending: []pendingEntry{
				{line: 6, paths: []string{"docs/**", "a/[b]*.md"}, expires: "2027-01-31", reason: "未訳"},
				{line: 13, paths: []string{"x.md", "y.md"}, expires: "2027-02-01", reason: "r"},
			},
		}, got)
	})

	t.Run("空の中身は表の無い宣言", func(t *testing.T) {
		t.Parallel()
		got, err := parseDecl([]byte("# だけ\n\n"))
		require.NoError(t, err)
		assert.Equal(t, decl{}, got)
	})

	t.Run("値の欠けた表も読み、問うのは checkDecl", func(t *testing.T) {
		t.Parallel()
		got, err := parseDecl([]byte("[[exempt]]\n[[pending]]\npaths = []\n"))
		require.NoError(t, err)
		assert.Equal(t, decl{exempt: []exemptEntry{{line: 1}}, pending: []pendingEntry{{line: 2}}}, got)
	})

	for name, in := range map[string]string{
		"知らない表":           "[[other]]\n",
		"単一の表":            "[exempt]\n",
		"表の前のキー":          "path = \"a\"\n",
		"表が持たないキー":        "[[exempt]]\nexpires = \"2027-01-31\"\n",
		"同じ表に同じキーが2度":     "[[exempt]]\npath = \"a\"\npath = \"b\"\n",
		"スカラーのキーに配列":      "[[exempt]]\npath = [\"a\"]\n",
		"配列のキーにスカラー":      "[[pending]]\npaths = \"a\"\n",
		"引用符の無い値":         "[[exempt]]\npath = a\n",
		"バックスラッシュを含む値":    "[[exempt]]\npath = \"a\\\\b\"\n",
		"閉じない配列":          "[[pending]]\npaths = [\n\"a\",\n",
		"引用符の無い配列の要素":     "[[pending]]\npaths = [a]\n",
		"区切りの無い配列の要素":     "[[pending]]\npaths = [\"a\" \"b\"]\n",
		"配列の閉じの後ろの文字":     "[[pending]]\npaths = [\"a\"] x\n",
		"複数行の配列の閉じの後ろの文字": "[[pending]]\npaths = [\n\"a\"\n] x\n",
		"複数行の配列の読めない要素":   "[[pending]]\npaths = [\n a\n]\n",
		"キーの形をしていない行":     "[[exempt]]\nこれは何\n",
	} {
		t.Run(name+"は errDecl", func(t *testing.T) {
			t.Parallel()
			_, err := parseDecl([]byte(in))
			require.ErrorIs(t, err, errDecl)
		})
	}

	t.Run("複数行の配列", func(t *testing.T) {
		t.Parallel()

		content := "[[pending]]\npaths = [\"a\",\n]\nexpires = \"2027-01-31\"\nreason = \"r\"\n\n" +
			"[[pending]]\npaths = [\"b\",\n]\nexpires = \"2027-01-31\"\nreason = \"r\"\n"
		d, err := parseDecl([]byte(content))
		require.NoError(t, err)
		require.Len(t, d.pending, 2)
		assert.Equal(t, []string{"a"}, d.pending[0].paths)
		assert.Equal(t, []string{"b"}, d.pending[1].paths, "前の配列の要素を混ぜない")
	})
}

func Test_countTables(t *testing.T) {
	t.Parallel()

	content := "[[exempt]]\n  [[pending]] # 注釈\n# [[exempt]]\npath = \"[[exempt]]\"\n"
	t.Run("行頭の見出しだけを数え、読んだ表と同じ数なら nil", func(t *testing.T) {
		t.Parallel()
		require.NoError(t, countTables(content, decl{exempt: make([]exemptEntry, 1), pending: make([]pendingEntry, 1)}))
	})

	t.Run("CRLF の行でも見出しを数える", func(t *testing.T) {
		t.Parallel()
		crlf := strings.ReplaceAll(content, "\n", "\r\n")
		require.NoError(t, countTables(crlf, decl{exempt: make([]exemptEntry, 1), pending: make([]pendingEntry, 1)}))
	})

	for name, d := range map[string]decl{
		"免除を1つ落とした":  {pending: make([]pendingEntry, 1)},
		"猶予を1つ落とした":  {exempt: make([]exemptEntry, 1)},
		"免除を1つ多く読んだ": {exempt: make([]exemptEntry, 2), pending: make([]pendingEntry, 1)},
		"猶予を1つ多く読んだ": {exempt: make([]exemptEntry, 1), pending: make([]pendingEntry, 2)},
	} {
		t.Run(name+"なら errCount", func(t *testing.T) {
			t.Parallel()
			require.ErrorIs(t, countTables(content, d), errCount)
		})
	}
}

func Test_checkDecl(t *testing.T) {
	t.Parallel()

	now := time.Date(2027, 1, 31, 23, 0, 0, 0, time.UTC)
	good := pendingEntry{line: 9, paths: []string{"docs/**"}, expires: "2027-01-31", reason: "r"}

	t.Run("理由と期限が揃い、期限の当日なら問題なし", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, checkDecl(decl{exempt: []exemptEntry{{line: 1, path: "CLAUDE.md", reason: "r"}}, pending: []pendingEntry{good}}, now))
	})

	for name, tc := range map[string]struct {
		d    decl
		want string
	}{
		"免除の理由が空白だけ":  {d: decl{exempt: []exemptEntry{{line: 1, path: "a.md", reason: "  "}}}, want: "1 行目: 免除に reason がありません"},
		"免除の path が空": {d: decl{exempt: []exemptEntry{{line: 1, reason: "r"}}}, want: "1 行目: 免除の path が空です"},
		"免除の path が glob の形でない": {
			d: decl{exempt: []exemptEntry{{line: 1, path: "a/**b", reason: "r"}}}, want: "1 行目: 免除の path を読めません",
		},
		"猶予の理由が無い":      {d: decl{pending: []pendingEntry{{line: 2, paths: []string{"a"}, expires: "2027-02-01"}}}, want: "2 行目: 未訳の猶予に reason がありません"},
		"猶予の paths が無い": {d: decl{pending: []pendingEntry{{line: 2, expires: "2027-02-01", reason: "r"}}}, want: "2 行目: 未訳の猶予に paths がありません"},
		"猶予の期限が無い":      {d: decl{pending: []pendingEntry{{line: 2, paths: []string{"a"}, reason: "r"}}}, want: "2 行目: 未訳の猶予に expires がありません"},
		"猶予の期限が日付でない":   {d: decl{pending: []pendingEntry{{line: 2, paths: []string{"a"}, expires: "2027/01/31", reason: "r"}}}, want: "expires \"2027/01/31\" を YYYY-MM-DD"},
		"猶予の期限の月が1桁":    {d: decl{pending: []pendingEntry{{line: 2, paths: []string{"a"}, expires: "2027-1-31", reason: "r"}}}, want: "を YYYY-MM-DD"},
		"猶予の期限が無い日":     {d: decl{pending: []pendingEntry{{line: 2, paths: []string{"a"}, expires: "2027-02-30", reason: "r"}}}, want: "を YYYY-MM-DD"},
		"猶予の期限を1日過ぎた":   {d: decl{pending: []pendingEntry{{line: 2, paths: []string{"a"}, expires: "2027-01-30", reason: "r"}}}, want: "期限 2027-01-30 を過ぎています（今日 2027-01-31）"},
		"同じ path を免除で2度": {
			d:    decl{exempt: []exemptEntry{{line: 1, path: "a.md", reason: "r"}, {line: 4, path: "a.md", reason: "r"}}},
			want: "4 行目: path \"a.md\" は 1 行目の表でも宣言されています",
		},
		"同じ path を免除と猶予で": {
			d:    decl{exempt: []exemptEntry{{line: 1, path: "docs/**", reason: "r"}}, pending: []pendingEntry{good}},
			want: "9 行目: path \"docs/**\" は 1 行目の表でも宣言されています",
		},
		"同じ path を1つの猶予の中で2度": {
			d:    decl{pending: []pendingEntry{{line: 3, paths: []string{"a", "a"}, expires: "2027-02-01", reason: "r"}}},
			want: "3 行目: path \"a\" は 3 行目の表でも宣言されています",
		},
	} {
		t.Run(name+"なら挙げる", func(t *testing.T) {
			t.Parallel()
			got := checkDecl(tc.d, now)
			require.Len(t, got, 1)
			assert.Contains(t, got[0], tc.want)
		})
	}

	t.Run("期限は UTC の日付で比べる", func(t *testing.T) {
		t.Parallel()
		jst := time.FixedZone("JST", 9*60*60)
		// JST の 2027-02-01 08:00 は UTC の 2027-01-31。
		assert.Empty(t, checkDecl(decl{pending: []pendingEntry{good}}, time.Date(2027, 2, 1, 8, 0, 0, 0, jst)))
		assert.Len(t, checkDecl(decl{pending: []pendingEntry{good}}, time.Date(2027, 2, 1, 9, 0, 0, 0, jst)), 1)
	})
}

func Test_stripComment(t *testing.T) {
	t.Parallel()

	for in, want := range map[string]string{
		`a = "b" # c`:   `a = "b" `,
		`a = "b # c"`:   `a = "b # c"`,
		`# c`:           ``,
		`a = "b" "#" #`: `a = "b" "#" `,
	} {
		t.Run(in, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, want, stripComment(in))
		})
	}
}

func Test_closeAt(t *testing.T) {
	t.Parallel()

	for in, want := range map[string]int{
		`"a"]`:    3,
		`"[a]" ]`: 6,
		`"a",`:    -1,
		`]`:       0,
	} {
		t.Run(in, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, want, closeAt(in))
		})
	}
}

func Test_keyValue(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		in      string
		key     string
		value   string
		isArray bool
		err     bool
	}{
		"スカラー":    {in: `path = "a b"`, key: "path", value: "a b"},
		"空のスカラー":  {in: `reason=""`, key: "reason", value: ""},
		"配列の残り":   {in: `paths = ["a",`, key: "paths", value: `"a",`, isArray: true},
		"大文字のキー":  {in: `Path = "a"`, err: true},
		"閉じない引用符": {in: `path = "a`, err: true},
		"値の後ろの語":  {in: `path = "a" b`, err: true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			key, value, isArray, err := keyValue(tc.in)
			if tc.err {
				require.ErrorIs(t, err, errDecl)

				return
			}
			require.NoError(t, err)
			assert.Equal(t, []any{tc.key, tc.value, tc.isArray}, []any{key, value, isArray})
		})
	}
}

func Test_assign(t *testing.T) {
	t.Parallel()

	t.Run("最後の表へ置く", func(t *testing.T) {
		t.Parallel()
		d := decl{exempt: make([]exemptEntry, 2), pending: make([]pendingEntry, 1)}
		require.NoError(t, assign(&d, "exempt", "path", "p", false))
		require.NoError(t, assign(&d, "exempt", "reason", "r", false))
		require.NoError(t, assign(&d, "pending", "expires", "e", false))
		require.NoError(t, assign(&d, "pending", "reason", "q", false))
		require.NoError(t, assign(&d, "pending", "paths", "", true))
		assert.Equal(t, exemptEntry{path: "p", reason: "r"}, d.exempt[1])
		assert.Equal(t, exemptEntry{}, d.exempt[0])
		assert.Equal(t, pendingEntry{expires: "e", reason: "q"}, d.pending[0])
	})

	for name, tc := range map[string]struct {
		table, key string
		isArray    bool
	}{
		"免除の paths":   {table: "exempt", key: "paths", isArray: true},
		"猶予の path":    {table: "pending", key: "path"},
		"配列の reason":  {table: "pending", key: "reason", isArray: true},
		"スカラーの paths": {table: "pending", key: "paths"},
	} {
		t.Run(name+"は errDecl", func(t *testing.T) {
			t.Parallel()
			d := decl{exempt: make([]exemptEntry, 1), pending: make([]pendingEntry, 1)}
			require.ErrorIs(t, assign(&d, tc.table, tc.key, "v", tc.isArray), errDecl)
		})
	}
}

func Test_elements(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		in   string
		want []string
		err  bool
	}{
		"空":        {in: "", want: nil},
		"末尾のカンマ":   {in: `"a", "b",`, want: []string{"a", "b"}},
		"複数行":      {in: "\n  \"a\",\n  \"b\"\n", want: []string{"a", "b"}},
		"文字クラス":    {in: `"a/[bc]*.md"`, want: []string{"a/[bc]*.md"}},
		"区切りの無い要素": {in: `"a" "b"`, err: true},
		"引用符の無い要素": {in: `a`, err: true},
		"カンマだけ":    {in: `,`, err: true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got, err := elements(tc.in)
			if tc.err {
				require.ErrorIs(t, err, errDecl)

				return
			}
			require.NoError(t, err)
			assert.Equal(t, tc.want, got)
		})
	}
}

func Test_declParser_line(t *testing.T) {
	t.Parallel()

	t.Run("表の見出しで表を足し、読んだキーを忘れる", func(t *testing.T) {
		t.Parallel()
		var p declParser
		require.NoError(t, p.line(1, "[[exempt]]"))
		require.NoError(t, p.line(2, `path = "a"`))
		require.NoError(t, p.line(3, "[[exempt]]"))
		require.NoError(t, p.line(4, `path = "b"`))
		require.NoError(t, p.line(5, "[[pending]]"))
		assert.Equal(t, decl{
			exempt:  []exemptEntry{{line: 1, path: "a"}, {line: 3, path: "b"}},
			pending: []pendingEntry{{line: 5}},
		}, p.d)
		assert.Equal(t, "pending", p.table)
		assert.Empty(t, p.seen)
	})

	t.Run("空の行は読み飛ばす", func(t *testing.T) {
		t.Parallel()
		var p declParser
		require.NoError(t, p.line(1, ""))
		assert.Equal(t, decl{}, p.d)
	})

	t.Run("開いた配列の中の行は、見出しの形でも配列の続き", func(t *testing.T) {
		t.Parallel()
		p := declParser{d: decl{pending: []pendingEntry{{line: 1}}}, table: "pending", arrayKey: "paths", arrayLine: 2}
		err := p.line(3, "[[exempt]]")
		require.ErrorIs(t, err, errDecl)
		assert.Empty(t, p.d.exempt)
	})

	t.Run("キーの形でない行は errDecl", func(t *testing.T) {
		t.Parallel()
		p := declParser{table: "exempt", d: decl{exempt: []exemptEntry{{line: 1}}}, seen: map[string]bool{}}
		err := p.line(2, "何か")
		require.ErrorIs(t, err, errDecl)
		assert.Contains(t, err.Error(), "2 行目")
	})
}

func Test_declParser_continueArray(t *testing.T) {
	t.Parallel()

	open := func() *declParser {
		p := &declParser{d: decl{pending: []pendingEntry{{line: 1}}}, table: "pending", arrayKey: "paths", arrayLine: 2}
		p.arrayBody.WriteString("\"a\",\n")

		return p
	}

	t.Run("閉じない行は本文に積む", func(t *testing.T) {
		t.Parallel()
		p := open()
		require.NoError(t, p.continueArray(3, `"b",`))
		assert.Equal(t, "paths", p.arrayKey)
		assert.Equal(t, "\"a\",\n\"b\",\n", p.arrayBody.String())
		assert.Nil(t, p.d.pending[0].paths)
	})

	t.Run("閉じの行で要素を今の猶予に置き、配列を閉じる", func(t *testing.T) {
		t.Parallel()
		p := open()
		require.NoError(t, p.continueArray(3, `"b"]`))
		assert.Empty(t, p.arrayKey)
		assert.Equal(t, []string{"a", "b"}, p.d.pending[0].paths)
	})

	t.Run("閉じの後ろの文字はその行の errDecl", func(t *testing.T) {
		t.Parallel()
		err := open().continueArray(3, `] x`)
		require.ErrorIs(t, err, errDecl)
		assert.Contains(t, err.Error(), "3 行目: 配列の閉じの後ろに \"x\" があります")
	})

	t.Run("読めない要素は開いた行の errDecl", func(t *testing.T) {
		t.Parallel()
		err := open().continueArray(3, `b]`)
		require.ErrorIs(t, err, errDecl)
		assert.Contains(t, err.Error(), "2 行目で開いた配列")
	})
}

func Test_declParser_keyLine(t *testing.T) {
	t.Parallel()

	inPending := func() *declParser {
		return &declParser{d: decl{pending: []pendingEntry{{line: 1}}}, table: "pending", seen: map[string]bool{}}
	}

	t.Run("スカラーを置き、キーを覚える", func(t *testing.T) {
		t.Parallel()
		p := inPending()
		require.NoError(t, p.keyLine(2, `reason = "r"`))
		assert.Equal(t, "r", p.d.pending[0].reason)
		assert.True(t, p.seen["reason"])
	})

	t.Run("同じ行で閉じる配列は要素を置く", func(t *testing.T) {
		t.Parallel()
		p := inPending()
		require.NoError(t, p.keyLine(2, `paths = ["a", "b"]`))
		assert.Equal(t, []string{"a", "b"}, p.d.pending[0].paths)
		assert.Empty(t, p.arrayKey)
	})

	t.Run("閉じない配列は続きを読む状態にする", func(t *testing.T) {
		t.Parallel()
		p := inPending()
		require.NoError(t, p.keyLine(2, `paths = ["a",`))
		assert.Equal(t, "paths", p.arrayKey)
		assert.Equal(t, 2, p.arrayLine)
		assert.Equal(t, "\"a\",\n", p.arrayBody.String())
	})

	for name, tc := range map[string]struct {
		p    func() *declParser
		line string
		want string
	}{
		"表の前のキー":      {p: func() *declParser { return &declParser{} }, line: `path = "a"`, want: "2 行目: 表の見出しより前にキー path があります"},
		"同じ表の同じキー":    {p: func() *declParser { p := inPending(); p.seen["reason"] = true; return p }, line: `reason = "r"`, want: "2 行目: キー reason が同じ表に2度あります"},
		"表が持たないキー":    {p: inPending, line: `path = "a"`, want: "2 行目: [[pending]] はキー path を持ちません"},
		"配列の閉じの後ろの文字": {p: inPending, line: `paths = ["a"] x`, want: "2 行目: 配列の閉じの後ろに \"x\" があります"},
		"読めない配列の要素":   {p: inPending, line: `paths = [a]`, want: "2 行目: 配列の要素を読めません"},
	} {
		t.Run(name+"は errDecl", func(t *testing.T) {
			t.Parallel()
			err := tc.p().keyLine(2, tc.line)
			require.ErrorIs(t, err, errDecl)
			assert.Contains(t, err.Error(), tc.want)
		})
	}
}

func Test_arrayEnd(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		in     string
		inner  string
		closed bool
		err    bool
	}{
		"閉じが無ければそのまま":       {in: `"a",`, inner: `"a",`},
		"閉じの前を返す":           {in: `"a", "b"]  `, inner: `"a", "b"`, closed: true},
		"引用符の中の ] は閉じでない":   {in: `"[a]"`, inner: `"[a]"`},
		"引用符の中の ] の後ろの閉じ":   {in: `"[a]"]`, inner: `"[a]"`, closed: true},
		"閉じの後ろの文字は errDecl": {in: `"a"] x`, closed: true, err: true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			inner, closed, err := arrayEnd(tc.in)
			assert.Equal(t, tc.closed, closed)
			if tc.err {
				require.ErrorIs(t, err, errDecl)

				return
			}
			require.NoError(t, err)
			assert.Equal(t, tc.inner, inner)
		})
	}
}

func Test_checkPath(t *testing.T) {
	t.Parallel()

	t.Run("問題の無い path は覚えて何も返さない", func(t *testing.T) {
		t.Parallel()
		declared := map[string]int{}
		assert.Nil(t, checkPath(declared, 3, "免除", "a.md"))
		assert.Equal(t, map[string]int{"a.md": 3}, declared)
	})

	t.Run("空の path は覚えない", func(t *testing.T) {
		t.Parallel()
		declared := map[string]int{}
		assert.Equal(t, []string{declFile + " 3 行目: 免除の path が空です"}, checkPath(declared, 3, "免除", ""))
		assert.Empty(t, declared)
	})

	t.Run("2度目の path は先の行を挙げ、先の行を保つ", func(t *testing.T) {
		t.Parallel()
		declared := map[string]int{"a.md": 1}
		assert.Equal(t, []string{declFile + " 5 行目: path \"a.md\" は 1 行目の表でも宣言されています"}, checkPath(declared, 5, "未訳の猶予", "a.md"))
		assert.Equal(t, map[string]int{"a.md": 1}, declared)
	})

	t.Run("glob の形でない path も覚え、2度目なら両方を挙げる", func(t *testing.T) {
		t.Parallel()
		declared := map[string]int{}
		got := checkPath(declared, 2, "免除", "a/**b")
		require.Len(t, got, 1)
		assert.Contains(t, got[0], declFile+" 2 行目: 免除の path を読めません: ")
		assert.Len(t, checkPath(declared, 4, "免除", "a/**b"), 2)
	})
}
