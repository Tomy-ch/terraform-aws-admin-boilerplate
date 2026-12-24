package shcall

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

func Test_Parse(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("起動ごとに語・字面か・代入・行・語の位置を返す", func(t *testing.T) {
			t.Parallel()
			src := "true\nA=1 B=\"$x\" git push \"$R\" > out && echo $(make y)"
			calls, err := Parse(src, syntax.LangBash)
			require.NoError(t, err)
			require.Len(t, calls, 4)
			c := calls[1]
			assert.Equal(t, []string{"git", "push", ""}, c.Words)
			assert.Equal(t, []bool{true, true, false}, c.Literal)
			assert.Equal(t, map[string]string{"A": "1", "B": DynamicValue}, c.Assigns)
			assert.Equal(t, 2, c.Line)
			assert.Equal(t, `git push "$R"`, src[c.Start:c.End])
			assert.Len(t, c.Nodes, 3)
			assert.Equal(t, "make", calls[3].Words[0])
		})

		t.Run("zsh として読める書き方", func(t *testing.T) {
			t.Parallel()
			calls, err := Parse("for f in a; do make $f; done", syntax.LangZsh)
			require.NoError(t, err)
			assert.Equal(t, "make", calls[0].Words[0])
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()
		_, err := Parse("case x in", syntax.LangBash)
		require.ErrorIs(t, err, ErrShell)
	})
}

func Test_WordLiteral(t *testing.T) {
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
			got, lit := WordLiteral(firstWord(t, tc.src, 1))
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

func Test_WordPrefix(t *testing.T) {
	t.Parallel()
	assert.Equal(t, "VAR=", WordPrefix(firstWord(t, `x VAR="$y"`, 1)))
	assert.Equal(t, "/r/tmp/bin:", WordPrefix(firstWord(t, `x "/r/tmp/bin:$PATH"`, 1)))
	assert.Equal(t, "ab", WordPrefix(firstWord(t, `x a'b'`, 1)))
	assert.Empty(t, WordPrefix(firstWord(t, `x $y/z`, 1)), "先頭が字面で決まらなければ空")
}

func Test_WordParam(t *testing.T) {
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
			assert.Equal(t, want, WordParam(firstWord(t, src, 1)))
		})
	}
}

func Test_ExpandPWD(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		cases := map[string]struct {
			want string
			lit  bool
		}{
			`x "$PWD/a"`: {"/w/a", true},
			`x $PWD`:     {"/w", true},
			`x '$PWD'`:   {"$PWD", true},
			`x "${PWD}"`: {"/w", true},
			`x "$HOME"`:  {"", false},
			`x plain`:    {"plain", true},
		}
		for src, tc := range cases {
			t.Run(src, func(t *testing.T) {
				t.Parallel()
				got, lit := ExpandPWD(firstWord(t, src, 1), "/w")
				assert.Equal(t, tc.lit, lit)
				assert.Equal(t, tc.want, got)
			})
		}
	})
}

func Test_SingleField(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		cases := map[string]bool{
			`x plain`:       true,
			`x 'a $b'`:      true,
			`x "-c=$X"`:     true,
			`x -c="$X"`:     true,
			`x -c=$X`:       false,
			`x "$(y)"z`:     true,
			`x $(y)`:        false,
			`x a$((1+2))`:   false,
			`x "a"$B"c"`:    false,
			`x -c="$@"`:     false,
			`x "${arr[@]}"`: false,
			`x "${arr[*]}"`: false,
			`x "$*"`:        false,
			`x "${a[0]}"`:   true,
		}
		for src, want := range cases {
			t.Run(src, func(t *testing.T) {
				t.Parallel()
				assert.Equal(t, want, SingleField(firstWord(t, src, 1)))
			})
		}
	})
}

func Test_allElements(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		cases := map[string]bool{
			`x "$@"`:      true,
			`x "$*"`:      true,
			`x "${a[@]}"`: true,
			`x "${a[*]}"`: true,
			`x "${!p@}"`:  true,
			`x "${a[0]}"`: false,
			`x "$X"`:      false,
			`x "${X:-y}"`: false,
		}
		for src, want := range cases {
			t.Run(src, func(t *testing.T) {
				t.Parallel()
				w := firstWord(t, src, 1)
				pe := w.Parts[0].(*syntax.DblQuoted).Parts[0].(*syntax.ParamExp)
				assert.Equal(t, want, allElements(pe))
			})
		}
	})
}

// firstCallExpr は、src の最初の文の起動を返します。
func firstCallExpr(t *testing.T, src string) *syntax.CallExpr {
	t.Helper()
	f, err := syntax.NewParser().Parse(strings.NewReader(src), "")
	require.NoError(t, err)
	ce, ok := f.Stmts[0].Cmd.(*syntax.CallExpr)
	require.True(t, ok)
	return ce
}

func Test_newCall(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()
		ce := firstCallExpr(t, `A=1 B="$x" go build "$1"`)
		c := newCall(ce)
		assert.Equal(t, []string{"go", "build", ""}, c.Words)
		assert.Equal(t, []bool{true, true, false}, c.Literal)
		assert.Equal(t, []string{"", "", "1"}, c.Params)
		require.Len(t, c.Nodes, len(ce.Args))
		for i, n := range c.Nodes {
			assert.Same(t, ce.Args[i], n, i)
		}
		assert.Equal(t, map[string]string{"A": "1", "B": DynamicValue}, c.Assigns)
		assert.Equal(t, map[string]string{"A": "1", "B": ""}, c.AssignPrefix)
		assert.Equal(t, 1, c.Line)
		assert.Equal(t, 11, c.Start, "最初の語の始まり")
		assert.Equal(t, 24, c.End, "最後の語の終わり")
	})

	t.Run("代入の無い起動は代入の map を持たない", func(t *testing.T) {
		t.Parallel()
		c := newCall(firstCallExpr(t, "make lint"))
		assert.Nil(t, c.Assigns)
		assert.Nil(t, c.AssignPrefix)
	})
}

func Test_assignValue(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()
		cases := map[string][2]string{
			"A=1 x":                  {"1", "1"},
			`A="/r/tmp/bin:$PATH" x`: {DynamicValue, "/r/tmp/bin:"},
			"A+=1 x":                 {DynamicValue, ""},
			"A= x":                   {"", ""},
		}
		for src, want := range cases {
			t.Run(src, func(t *testing.T) {
				t.Parallel()
				v, prefix := assignValue(firstCallExpr(t, src).Assigns[0])
				assert.Equal(t, want, [2]string{v, prefix})
			})
		}
	})
}

func Test_expandPart(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()
		w := firstWord(t, `x 'a'"b$PWD"c`, 1)
		var b strings.Builder
		for _, p := range w.Parts {
			require.True(t, expandPart(&b, p, "/w"))
		}
		assert.Equal(t, "ab/wc", b.String())
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()
		for _, src := range []string{`x $y`, `x "$y"`, `x "${PWD%/}"`, "x $(y)", `x "$(y)"`} {
			var b strings.Builder
			assert.False(t, expandPart(&b, firstWord(t, src, 1).Parts[0], "/w"), src)
		}
	})

	t.Run("二重引用の中は字と $PWD の参照だけを受ける", func(t *testing.T) {
		t.Parallel()
		for name, inner := range map[string]syntax.WordPart{
			"一重引用":     &syntax.SglQuoted{Value: "a"},
			"二重引用の入れ子": &syntax.DblQuoted{Parts: []syntax.WordPart{&syntax.Lit{Value: "a"}}},
		} {
			w := &syntax.Word{Parts: []syntax.WordPart{&syntax.DblQuoted{Parts: []syntax.WordPart{inner}}}}
			got, lit := ExpandPWD(w, "/w")
			assert.False(t, lit, name)
			assert.Empty(t, got, name)
		}
	})
}

func Test_expandQuotedPart(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()
		var b strings.Builder
		require.True(t, expandQuotedPart(&b, &syntax.Lit{Value: "a"}, "/w"))
		require.True(t, expandQuotedPart(&b, firstWord(t, `x "$PWD"`, 1).Parts[0].(*syntax.DblQuoted).Parts[0], "/w"))
		assert.Equal(t, "a/w", b.String())
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()
		for _, q := range []syntax.WordPart{&syntax.SglQuoted{Value: "a"}, &syntax.DblQuoted{}, &syntax.CmdSubst{}} {
			var b strings.Builder
			assert.False(t, expandQuotedPart(&b, q, "/w"))
			assert.Empty(t, b.String())
		}
	})
}
