package main

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"mvdan.cc/sh/v3/syntax"
)

// firstWord は、src を読んで、最初の起動の i 番目の語の構文木を返します。
func firstWord(t *testing.T, src string, i int) *syntax.Word {
	t.Helper()
	f, err := syntax.NewParser(syntax.Variant(syntax.LangBash)).Parse(strings.NewReader(src), "")
	require.NoError(t, err)
	var w *syntax.Word
	syntax.Walk(f, func(n syntax.Node) bool {
		if ce, ok := n.(*syntax.CallExpr); ok && w == nil && len(ce.Args) > i {
			w = ce.Args[i]
		}
		return true
	})
	require.NotNil(t, w)
	return w
}

func names(calls []shCall) []string {
	out := make([]string, 0, len(calls))
	for _, c := range calls {
		out = append(out, c.Name())
	}
	return out
}

func Test_parseCalls(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()
		cases := map[string]struct {
			src  string
			want []string
		}{
			"パイプの両辺":               {"make a RUNNER_MODE=host 2>&1 | tee x | make b LOG=-", []string{"make", "tee", "make"}},
			"&& と || と ; の後":       {"a && b || c; d", []string{"a", "b", "c", "d"}},
			"case の枝":              {"case \"$E\" in\n  x) make p ;;\n  *) make q ;;\nesac 2>&1 | tee l", []string{"make", "make", "tee"}},
			"関数の本文":                {"f() { make inner; }\nf", []string{"make", "f"}},
			"コマンド置換の中":             {"x=$(git rev-parse HEAD)", []string{"git"}},
			"echo の引数の make は数えない": {"echo \"run make foo\"", []string{"echo"}},
			"コメントは数えない":            {"# make x\ntrue", []string{"true"}},
		}
		for name, tc := range cases {
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				calls, err := parseCalls(tc.src)
				require.NoError(t, err)
				assert.Equal(t, tc.want, names(calls))
			})
		}

		t.Run("前置きの代入と、字面で決まらない値と、行", func(t *testing.T) {
			t.Parallel()
			calls, err := parseCalls("\nA=1 B=\"$x\" P=\"/r/tmp/bin:$PATH\" make go-x")
			require.NoError(t, err)
			require.Len(t, calls, 1)
			assert.Equal(t, map[string]string{"A": "1", "B": dynamicValue, "P": dynamicValue}, calls[0].Assigns)
			assert.Equal(t, "/r/tmp/bin:", calls[0].AssignPrefix["P"])
			assert.Equal(t, 2, calls[0].Line)
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()
		_, err := parseCalls("case x in")
		require.ErrorIs(t, err, errShell)
	})
}

func Test_shCall_Name(t *testing.T) {
	t.Parallel()
	assert.Equal(t, "make", shCall{Words: []string{"make"}, Literal: []bool{true}}.Name())
	assert.Empty(t, shCall{Words: []string{""}, Literal: []bool{false}}.Name(), "字面で決まらない名前は空")
	assert.Empty(t, shCall{}.Name(), "語が無ければ空")
}

func Test_wordLiteral(t *testing.T) {
	t.Parallel()
	cases := map[string]struct {
		src  string
		want string
		lit  bool
	}{
		"裸の字":            {"x a", "a", true},
		"単引用":            {"x 'a b'", "a b", true},
		"二重引用":           {`x "a b"`, "a b", true},
		"$PWD はそのまま":     {`x "$PWD/tmp/bin/t"`, "$PWD/tmp/bin/t", true},
		"$PWD の展開の操作は不可": {`x "${PWD%/x}"`, "", false},
		"変数は字面で決まらない":    {`x "$y"`, "", false},
		"コマンド置換は決まらない":   {"x $(y)", "", false},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got, lit := wordLiteral(firstWord(t, tc.src, 1))
			assert.Equal(t, tc.lit, lit)
			assert.Equal(t, tc.want, got)
		})
	}
}

func Test_isPWD(t *testing.T) {
	t.Parallel()
	pe := func(src string) *syntax.ParamExp {
		w := firstWord(t, src, 1)
		p, ok := w.Parts[0].(*syntax.ParamExp)
		require.True(t, ok)
		return p
	}
	assert.True(t, isPWD(pe("x $PWD")))
	assert.False(t, isPWD(pe("x $HOME")), "ほかの変数")
	assert.False(t, isPWD(pe("x ${PWD:-/}")), "展開の操作つき")
	assert.False(t, isPWD(pe("x ${#PWD}")), "長さ")
}

func Test_wordPrefix(t *testing.T) {
	t.Parallel()
	assert.Equal(t, "VAR=", wordPrefix(firstWord(t, `x VAR="$y"`, 1)))
	assert.Equal(t, "/r/tmp/bin:", wordPrefix(firstWord(t, `x "/r/tmp/bin:$PATH"`, 1)))
	assert.Equal(t, "ab", wordPrefix(firstWord(t, `x a'b'`, 1)))
	assert.Empty(t, wordPrefix(firstWord(t, `x $y/z`, 1)), "先頭が字面で決まらなければ空")
}

func Test_wordParam(t *testing.T) {
	t.Parallel()
	cases := map[string]string{
		`x "$@"`:   "@",
		`x $0`:     "0",
		`x "$1"`:   "1",
		`x $*`:     "*",
		`x $y`:     "",
		`x "a$@"`:  "",
		`x ${1:-}`: "",
	}
	for src, want := range cases {
		t.Run(src, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, want, wordParam(firstWord(t, src, 1)))
		})
	}
}
