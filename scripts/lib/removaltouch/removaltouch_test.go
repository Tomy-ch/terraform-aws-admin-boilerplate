package removaltouch

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"scripts/lib/markers"
)

func testScope() Scope {
	return Scope{
		Namespaces: []string{"sample", "remover"},
		Terms:      []string{"securityhub-standards", "scripts/lib/markers"},
		Paths:      []string{"scripts/release/sample-remove/**", ".github/settings/checks.json"},
	}
}

// numbered は、1行目から n 行の、印も名前も含まない行を返す。
func numbered(n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = "x"
	}
	return out
}

// withMarkAt は、n 行の内容の at 行目（1から）を sample の line の印にする。
func withMarkAt(n, at int) string {
	l := numbered(n)
	l[at-1] = "x # sample:line"
	return strings.Join(l, "\n")
}

func TestParseScope(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()
		s, err := ParseScope([]byte(`{"namespaces": ["sample"], "terms": ["a"], "paths": ["b/**"]}`))
		require.NoError(t, err)
		assert.Equal(t, Scope{Namespaces: []string{"sample"}, Terms: []string{"a"}, Paths: []string{"b/**"}}, s)
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()
		for name, body := range map[string]string{
			"JSON として読めない":   `{`,
			"未知のキー":          `{"namespaces": ["s"], "terms": ["a"], "paths": ["b"], "x": 1}`,
			"namespaces が無い": `{"terms": ["a"], "paths": ["b"]}`,
			"terms が空":       `{"namespaces": ["s"], "terms": [], "paths": ["b"]}`,
			"paths が空":       `{"namespaces": ["s"], "terms": ["a"], "paths": []}`,
			"空の値":            `{"namespaces": [""], "terms": ["a"], "paths": ["b"]}`,
			"前後に空白のある値":      `{"namespaces": ["s"], "terms": ["a "], "paths": ["b"]}`,
			"解釈できない glob":    `{"namespaces": ["s"], "terms": ["a"], "paths": ["!b"]}`,
			"宣言のあとに値がある":     `{"namespaces": ["s"], "terms": ["a"], "paths": ["b"]} {}`,
			"宣言のあとに閉じ括弧がある":  `{"namespaces": ["s"], "terms": ["a"], "paths": ["b"]}]`,
		} {
			t.Run(name+"なら誤りにする", func(t *testing.T) {
				t.Parallel()
				_, err := ParseScope([]byte(body))
				require.ErrorIs(t, err, ErrScope)
			})
		}
	})
}

func TestJudge(t *testing.T) {
	t.Parallel()
	s := testScope()

	for name, c := range map[string]struct {
		f    FileChange
		rule string
		line int
	}{
		// 当たり方1: 区間の中か、印から3行以内。3行と4行の対で境界を固定する。
		"先の版で印から3行後の行を変えれば関わる": {FileChange{Path: "a.md", Head: withMarkAt(10, 2), HeadLines: []Range{{5, 1}}}, RuleRegion, 5},
		"先の版で印から3行前の行を変えれば関わる": {FileChange{Path: "a.md", Head: withMarkAt(10, 6), HeadLines: []Range{{3, 1}}}, RuleRegion, 3},
		"基点の版で印から3行後の行を消せば関わる": {FileChange{Path: "a.md", Base: withMarkAt(10, 2), BaseLines: []Range{{5, 1}}}, RuleRegion, 5},
		"先の版で区間の中の行を変えれば関わる": {
			FileChange{Path: "a.md", Head: "# sample:begin\n" + strings.Join(numbered(10), "\n") + "\n# sample:end", HeadLines: []Range{{7, 1}}}, RuleRegion, 7,
		},
		"基点の版で区間の中の行を消せば関わる": {
			FileChange{Path: "a.md", Base: "# remover:begin\n" + strings.Join(numbered(10), "\n") + "\n# remover:end", BaseLines: []Range{{7, 1}}}, RuleRegion, 7,
		},
		// 当たり方2: 印の行の増減。
		"印の行を足せば関わる": {FileChange{Path: "a.md", Head: withMarkAt(10, 8), HeadLines: []Range{{8, 1}}}, RuleMarker, 8},
		"印の行を消せば関わる": {FileChange{Path: "a.md", Base: withMarkAt(10, 8), BaseLines: []Range{{8, 1}}}, RuleMarker, 8},
		// 当たり方3: 道具・宣言・消すパス。行は問わない。
		"取り除きの道具を変えれば関わる":      {FileChange{Path: "scripts/release/sample-remove/main.go"}, RulePath, 0},
		"取り除きが書き換える宣言を変えれば関わる": {FileChange{Path: ".github/settings/checks.json"}, RulePath, 0},
		// 当たり方4: 足した行の名前。大文字小文字とハイフン・アンダースコアは問わない。
		"足した行が取り除く対象の名前を含めば関わる": {FileChange{Path: "a.tf", Head: "x\nresource \"aws_securityhub_standards_subscription\" \"a\" {}", HeadLines: []Range{{2, 1}}}, RuleTerm, 2},
		"足した行が名前を大文字で含んでも関わる":   {FileChange{Path: "a.go", Head: "import \"Scripts/Lib/Markers\"", HeadLines: []Range{{1, 1}}}, RuleTerm, 1},
		// 退化: 区間を解釈できないファイル。
		"基点の版の印を解釈できなければ関わる":      {FileChange{Path: "a.md", Base: "# sample:begin\nx", BaseLines: []Range{{2, 1}}}, RuleUnparsed, 0},
		"先の版の印の綴りが揺れていれば関わる":      {FileChange{Path: "a.md", Head: "# Sample:line\nx", HeadLines: []Range{{2, 1}}}, RuleUnparsed, 0},
		"行の差分を取れないファイルは関わる":       {FileChange{Path: "a.png", Binary: true}, RuleUnparsed, 0},
		"モードだけの変更でも印を解釈できなければ関わる": {FileChange{Path: "a.sh", Head: "# sample:begin\nx"}, RuleUnparsed, 0},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got := Judge(s, []FileChange{c.f})
			require.Len(t, got, 1)
			assert.Equal(t, c.rule, got[0].Rule)
			assert.Equal(t, c.f.Path, got[0].File)
			assert.Equal(t, c.line, got[0].Line)
		})
	}

	for name, f := range map[string]FileChange{
		"先の版で印から4行後の行を変えても関わらない":  {Path: "a.md", Head: withMarkAt(10, 2), HeadLines: []Range{{6, 1}}},
		"先の版で印から4行前の行を変えても関わらない":  {Path: "a.md", Head: withMarkAt(10, 6), HeadLines: []Range{{2, 1}}},
		"基点の版で印から4行後の行を消しても関わらない": {Path: "a.md", Base: withMarkAt(10, 2), BaseLines: []Range{{6, 1}}},
		"印の無いファイルの変更は関わらない":       {Path: "a.md", Base: "a\nb", Head: "a\nc", BaseLines: []Range{{2, 1}}, HeadLines: []Range{{2, 1}}},
		"別の名前空間の印は見ない":            {Path: "a.md", Head: "x # other:line\ny", HeadLines: []Range{{2, 1}}},
		"消した行の名前は見ない":             {Path: "a.md", Base: "securityhub-standards", BaseLines: []Range{{1, 1}}},
		"足していない行の名前は見ない":          {Path: "a.md", Head: "securityhub-standards\nx", HeadLines: []Range{{2, 1}}},
		"行を変えないファイルの変更は関わらない":     {Path: "a.sh", Head: "# sample:line"},
		"道具の外のパスは関わらない":           {Path: "scripts/release/other/main.go"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Empty(t, Judge(s, []FileChange{f}))
		})
	}

	t.Run("ファイルごとに最初の理由を1つ返す", func(t *testing.T) {
		t.Parallel()
		got := Judge(s, []FileChange{
			{Path: ".github/settings/checks.json", Head: withMarkAt(3, 1), HeadLines: []Range{{1, 1}}},
			{Path: "b.md"},
			{Path: "scripts/release/sample-remove/a.go"},
		})
		require.Len(t, got, 2)
		assert.Equal(t, []string{".github/settings/checks.json", "scripts/release/sample-remove/a.go"}, []string{got[0].File, got[1].File})
		assert.Equal(t, RulePath, got[0].Rule)
	})

	t.Run("変更が0件なら関わらない", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, Judge(s, nil))
	})
}

func TestReason_String(t *testing.T) {
	t.Parallel()

	t.Run("行のある理由は行番号を添える", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, "印の行の増減: a.md:3（先の版 の sample の印）", Reason{Rule: RuleMarker, File: "a.md", Line: 3, Detail: "先の版 の sample の印"}.String())
	})

	t.Run("行の無い理由はファイルだけを書く", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, "取り除きの道具・宣言・消すパス: a（b/**）", Reason{Rule: RulePath, File: "a", Detail: "b/**"}.String())
	})
}

func TestNormalize(t *testing.T) {
	t.Parallel()

	t.Run("小文字にしてアンダースコアをハイフンにする", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, "aws-securityhub-a", Normalize("AWS_SecurityHub-a"))
	})
}

func Test_judgeFile(t *testing.T) {
	t.Parallel()
	s := testScope()

	// パスに当たるファイルは、中身を読まずに関わるとする（ci-gate は中身を読まない）。
	t.Run("パスの当たりを、行の差分を取れないことより先に返す", func(t *testing.T) {
		t.Parallel()
		r, ok := judgeFile(s, FileChange{Path: ".github/settings/checks.json", Binary: true})
		require.True(t, ok)
		assert.Equal(t, RulePath, r.Rule)
	})

	t.Run("印の当たりを、名前の当たりより先に返す", func(t *testing.T) {
		t.Parallel()
		r, ok := judgeFile(s, FileChange{Path: "a.md", Head: "securityhub-standards # sample:line", HeadLines: []Range{{1, 1}}})
		require.True(t, ok)
		assert.Equal(t, RuleMarker, r.Rule)
	})

	t.Run("どれにも当たらなければ関わらない", func(t *testing.T) {
		t.Parallel()
		_, ok := judgeFile(s, FileChange{Path: "a.md", Head: "x", HeadLines: []Range{{1, 1}}})
		assert.False(t, ok)
	})
}

func Test_judgeSide(t *testing.T) {
	t.Parallel()
	m := markers.New("sample")

	t.Run("変えた行が無ければ中身を見ない", func(t *testing.T) {
		t.Parallel()
		_, ok := judgeSide(m, "sample", "先の版", "a", "# sample:begin", nil)
		assert.False(t, ok)
	})

	t.Run("名前空間の字を含まない版は印を解釈しない", func(t *testing.T) {
		t.Parallel()
		_, ok := judgeSide(m, "sample", "先の版", "a", "x\ny", []Range{{1, 2}})
		assert.False(t, ok)
	})

	t.Run("印の行は区間の中より先に印の増減として返す", func(t *testing.T) {
		t.Parallel()
		r, ok := judgeSide(m, "sample", "先の版", "a", "# sample:begin\nx\n# sample:end", []Range{{1, 1}})
		require.True(t, ok)
		assert.Equal(t, RuleMarker, r.Rule)
		assert.Equal(t, 1, r.Line)
	})
}

func Test_isMark(t *testing.T) {
	t.Parallel()

	t.Run("印の行番号に一致すれば真", func(t *testing.T) {
		t.Parallel()
		assert.True(t, isMark([]int{2, 5}, 5))
	})

	t.Run("一致しなければ偽", func(t *testing.T) {
		t.Parallel()
		assert.False(t, isMark([]int{2, 5}, 4))
	})
}

func Test_nearMark(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		no   int
		want bool
	}{
		"印の3行前は真": {7, true},
		"印の4行前は偽": {6, false},
		"印の3行後は真": {13, true},
		"印の4行後は偽": {14, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, c.want, nearMark([]int{10}, c.no))
		})
	}
}

func Test_judgeTerms(t *testing.T) {
	t.Parallel()

	t.Run("足した行の範囲の外の行番号は読み飛ばす", func(t *testing.T) {
		t.Parallel()
		_, ok := judgeTerms([]string{"x"}, FileChange{Path: "a", Head: "y", HeadLines: []Range{{2, 1}}})
		assert.False(t, ok)
	})

	t.Run("足した行が名前を含めば、その行番号と名前を返す", func(t *testing.T) {
		t.Parallel()
		r, ok := judgeTerms([]string{"x-y"}, FileChange{Path: "a", Head: "a\nX_Y", HeadLines: []Range{{1, 2}}})
		require.True(t, ok)
		assert.Equal(t, Reason{Rule: RuleTerm, File: "a", Line: 2, Detail: "x-y"}, r)
	})
}

func Test_judgeUnranged(t *testing.T) {
	t.Parallel()

	t.Run("先の版の印を解釈できれば関わらない", func(t *testing.T) {
		t.Parallel()
		_, ok := judgeUnranged([]string{"sample"}, FileChange{Path: "a", Head: "# sample:line"})
		assert.False(t, ok)
	})

	t.Run("先の版の印を解釈できなければ関わる", func(t *testing.T) {
		t.Parallel()
		r, ok := judgeUnranged([]string{"sample"}, FileChange{Path: "a", Head: "# sample:end"})
		require.True(t, ok)
		assert.Equal(t, RuleUnparsed, r.Rule)
	})
}
