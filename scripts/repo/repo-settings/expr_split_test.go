package main

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func Test_lexString(t *testing.T) {
	t.Parallel()

	t.Run("引用符を外し、重ねた引用符を1つに戻し、閉じる引用符の次を end に持つ", func(t *testing.T) {
		t.Parallel()
		tok, err := lexString("x 'it''s' y", 2)
		require.NoError(t, err)
		assert.Equal(t, exprToken{kind: tokString, text: "it's", start: 2, end: 9}, tok)
	})

	t.Run("空の文字列リテラルを読む", func(t *testing.T) {
		t.Parallel()
		tok, err := lexString("''", 0)
		require.NoError(t, err)
		assert.Equal(t, exprToken{kind: tokString, text: "", start: 0, end: 2}, tok)
	})

	for name, src := range map[string]string{
		"閉じない文字列リテラル":       "'abc",
		"重ねた引用符で終わる文字列リテラル": "'a''",
	} {
		t.Run(name+"は errExpression で失敗する", func(t *testing.T) {
			t.Parallel()
			_, err := lexString(src, 0)
			require.ErrorIs(t, err, errExpression)
		})
	}
}

func Test_exprParser_parseCall(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		src  string
		want string
	}{
		"引数の無い呼び出し":        {"success()", "success()"},
		"関数名の大文字小文字を区別しない": {"StartsWith(a, 'b')", "startswith(a, 'b')"},
		"上限の無い関数の引数":       {"format('{0}{1}', a, b)", "format('{0}{1}', a, b)"},
	} {
		t.Run(name+"を読む", func(t *testing.T) {
			t.Parallel()
			p := newParser(t, tc.src)
			t0 := p.toks[0]
			p.pos++
			n, err := p.parseCall(t0)
			require.NoError(t, err)
			assert.Equal(t, nodeCall, n.kind)
			assert.Equal(t, tc.want, sexpr(n))
			assert.Equal(t, len(p.toks), p.pos)
		})
	}

	for name, src := range map[string]string{
		"未知の関数":        "upper('a')",
		"上限を超える引数":     "toJSON(a, b)",
		"偶数個の引数の case": "case(a, 'b')",
		"閉じない呼び出し":     "join(a",
		"読めない引数":       "join(,)",
	} {
		t.Run(name+"は errExpression で失敗する", func(t *testing.T) {
			t.Parallel()
			p := newParser(t, src)
			t0 := p.toks[0]
			p.pos++
			_, err := p.parseCall(t0)
			require.ErrorIs(t, err, errExpression)
		})
	}
}

func Test_exprParser_parseArgs(t *testing.T) {
	t.Parallel()

	t.Run("閉じる括弧の手前までの引数を読み、括弧は読まない", func(t *testing.T) {
		t.Parallel()
		p := newParser(t, "a, 'b')")
		args, err := p.parseArgs()
		require.NoError(t, err)
		require.Len(t, args, 2)
		assert.Equal(t, "a", sexpr(args[0]))
		assert.Equal(t, "'b'", sexpr(args[1]))
		assert.True(t, p.peek(")"))
	})

	t.Run("すぐに閉じる括弧なら引数は無い", func(t *testing.T) {
		t.Parallel()
		p := newParser(t, ")")
		args, err := p.parseArgs()
		require.NoError(t, err)
		assert.Empty(t, args)
		assert.Equal(t, 0, p.pos)
	})

	t.Run("引数を読めなければ errExpression で失敗する", func(t *testing.T) {
		t.Parallel()
		_, err := newParser(t, "a, ]").parseArgs()
		require.ErrorIs(t, err, errExpression)
	})
}

func Test_pathSegment(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		src  string
		want string
	}{
		"名前の区間は名前":   {"a.b", "b"},
		"`.*` は空文字列": {"a.*", ""},
		"文字列の添字はその値": {"a['k']", "k"},
		"数の添字は空文字列":  {"a[0]", ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			seg, ok := pathSegment(mustParse(t, tc.src))
			require.True(t, ok)
			assert.Equal(t, tc.want, seg)
		})
	}

	for name, src := range map[string]string{
		"リテラルでない添字": "a[b]",
		"予約語の添字":    "a[true]",
		"名前の節":      "a",
		"呼び出しの節":    "success()",
	} {
		t.Run(name+"は区間にならない", func(t *testing.T) {
			t.Parallel()
			_, ok := pathSegment(mustParse(t, src))
			assert.False(t, ok)
		})
	}
}

func Test_literalIndex(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		src  string
		want bool
	}{
		"文字列リテラル": {"'a'", true},
		"数のリテラル":  {"1", true},
		"予約語":     {"null", false},
		"名前":      {"a", false},
		"呼び出し":    {"format('a')", false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.want, literalIndex(mustParse(t, tc.src)))
		})
	}
}

func Test_callRefDerived(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		src        string
		serialized bool
		want       bool
	}{
		"format の引数に ref がある":                      {"format('{0}', github.ref)", false, true},
		"join の引数に ref が無い":                        {"join(matrix.a, ',')", false, false},
		"toJSON の引数の下のパスは ref を含みうる":               {"toJSON(github.sha)", false, true},
		"serialized なら format の引数の下のパスは ref を含みうる": {"format('{0}', inputs.x)", true, true},
		"case の結果の引数に ref がある":                     {"case(a, github.ref, 'x')", false, true},
		"case の述語だけに ref がある":                      {"case(github.ref, 'a', 'b')", false, false},
		"述語の呼び出しは由来しない":                            {"contains(github.ref, 'a')", false, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.want, callRefDerived(mustParse(t, tc.src), tc.serialized))
		})
	}
}

func Test_exprWalker_visit(t *testing.T) {
	t.Parallel()

	t.Run("節を親から子へ左から順に辿り、件数と項を集める。論理の演算子は比較に数えない", func(t *testing.T) {
		t.Parallel()
		src := "github.ref == 'a' || inputs.base_ref == 'b'"
		w := &exprWalker{src: src}
		require.NoError(t, w.visit(mustParse(t, src)))
		assert.Equal(t, []string{"github.ref == 'a'", "inputs.base_ref == 'b'"}, w.found)
		assert.Equal(t, exprCounts{roots: 2, members: 2, compares: 2}, w.counts)
	})

	t.Run("子の添字が読めなければ errExpression で失敗する", func(t *testing.T) {
		t.Parallel()
		src := "!(inputs[x])"
		w := &exprWalker{src: src}
		require.ErrorIs(t, w.visit(mustParse(t, src)), errExpression)
	})
}

func Test_exprWalker_count(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		src   string
		want  exprCounts
		found []string
	}{
		"github の名前は根に数える":   {"github", exprCounts{roots: 1}, nil},
		"ほかの名前は数えない":         {"matrix", exprCounts{}, nil},
		"区間は区間に数え、子は辿らない":    {"github.ref", exprCounts{members: 1}, nil},
		"述語の呼び出しは述語に数え、項を見る": {"startsWith(github.ref, 'r')", exprCounts{predicates: 1}, []string{"startsWith(github.ref, 'r')"}},
		"ほかの呼び出しは数えない":       {"format('a')", exprCounts{}, nil},
		"比較は比較に数え、項を見る":      {"github.ref == 'a'", exprCounts{compares: 1}, []string{"github.ref == 'a'"}},
		"論理の演算子は比較に数えない":     {"a && b", exprCounts{}, nil},
		"添字は添字に数える":          {"matrix['a']", exprCounts{indexes: 1}, nil},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w := &exprWalker{src: tc.src}
			require.NoError(t, w.count(mustParse(t, tc.src)))
			assert.Equal(t, tc.want, w.counts)
			assert.Equal(t, tc.found, w.found)
		})
	}
}

func Test_exprWalker_index(t *testing.T) {
	t.Parallel()

	t.Run("定数の表を ref の添字で引く項を返す", func(t *testing.T) {
		t.Parallel()
		src := `fromJSON('{"a":1}')[github.ref]`
		w := &exprWalker{src: src}
		require.NoError(t, w.index(mustParse(t, src)))
		assert.Equal(t, []string{src}, w.found)
		assert.Equal(t, exprCounts{indexes: 1}, w.counts)
	})

	t.Run("ref でない添字の引きは返さない", func(t *testing.T) {
		t.Parallel()
		src := `fromJSON('{"a":1}')[matrix.k]`
		w := &exprWalker{src: src}
		require.NoError(t, w.index(mustParse(t, src)))
		assert.Empty(t, w.found)
	})

	t.Run("github の下のリテラルでない添字は errExpression で失敗する", func(t *testing.T) {
		t.Parallel()
		src := "github.event[x]"
		w := &exprWalker{src: src}
		require.ErrorIs(t, w.index(mustParse(t, src)), errExpression)
	})

	t.Run("ほかの根のリテラルでない添字は読む", func(t *testing.T) {
		t.Parallel()
		src := "matrix.a[x]"
		w := &exprWalker{src: src}
		require.NoError(t, w.index(mustParse(t, src)))
	})
}

func Test_exprWalker_pair(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		src  string
		want []string
	}{
		"左が ref で右が定数": {"github.ref == 'a'", []string{"github.ref == 'a'"}},
		"左が定数で右が ref":  {"'a' != inputs.base_ref", []string{"'a' != inputs.base_ref"}},
		"両側が ref でない":  {"matrix.a == 'a'", nil},
		"右が定数でない":      {"github.ref == matrix.a", nil},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w := &exprWalker{src: tc.src}
			w.pair(mustParse(t, tc.src))
			assert.Equal(t, tc.want, w.found)
		})
	}
}
