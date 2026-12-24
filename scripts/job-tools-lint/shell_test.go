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
			"プロセス置換の中":             {"cat <(make inner)", []string{"cat", "make"}},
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

func Test_wordRaw(t *testing.T) {
	t.Parallel()
	assert.Equal(t, `"$d/x"`, wordRaw(firstWord(t, `x "$d/x"`, 1)), "引用と展開を残す")
	assert.Equal(t, `$d/x`, wordRaw(firstWord(t, `x $d/x`, 1)))
	assert.NotEqual(t, wordRaw(firstWord(t, `x "$d/x"`, 1)), wordRaw(firstWord(t, `x "$d/y"`, 1)), "違う語は違う原文")
	assert.Equal(t, `'a b'`, wordRaw(firstWord(t, `x 'a b'`, 1)))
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

func call0(t *testing.T, src string) shCall {
	t.Helper()
	cs, err := parseCalls(src)
	require.NoError(t, err)
	require.NotEmpty(t, cs)
	return cs[0]
}

func Test_unwrapCall(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()
		cases := map[string]struct {
			src     string
			want    []string
			wrapped []string
		}{
			"exec":             {"exec make a", []string{"make", "a"}, []string{"exec"}},
			"command":          {"command typos -q", []string{"typos", "-q"}, []string{"command"}},
			"command -v は外さない": {"command -v typos", []string{"command", "-v", "typos"}, nil},
			"env の代入と -i":      {"env -i A=1 go test", []string{"go", "test"}, []string{"env"}},
			"env の決まった形のコマンド置換は option": {`env $(env | sed -n 's/^\(AWS_[A-Za-z0-9_]*\)=.*/-u \1/p') B="$c" terraform`, []string{"terraform"}, []string{"env"}},
			"command -p -- の後ろを起動する":    {"command -p -- typos", []string{"typos"}, []string{"command"}},
			"重ねた前置き":                    {"exec env A=1 command opa", []string{"opa"}, []string{"exec", "env", "command"}},
			"前置きの無い起動":                  {"opa test", []string{"opa", "test"}, nil},
		}
		for name, tc := range cases {
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				got, wrapped, err := unwrapCall(call0(t, tc.src))
				require.NoError(t, err)
				assert.Equal(t, tc.want, got.Words)
				assert.Equal(t, tc.wrapped, wrapped)
			})
		}

		t.Run("env だけならコマンドは無い", func(t *testing.T) {
			t.Parallel()
			got, _, err := unwrapCall(call0(t, "env A=1"))
			require.NoError(t, err)
			assert.Empty(t, got.Words)
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()
		for name, src := range map[string]string{
			"env の変数の語は決まらない":      `env "$tool" x`,
			"env の読めない option":     "env -u A x",
			"env のほかのコマンド置換":       "env $(printf make) fmt",
			"command の読めない option": "command -x typos",
		} {
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				_, _, err := unwrapCall(call0(t, src))
				require.ErrorIs(t, err, errShell)
			})
		}
	})
}

func Test_envUnsetSubst(t *testing.T) {
	t.Parallel()
	part := func(src string) syntax.WordPart { return firstWord(t, src, 1).Parts[0] }
	assert.True(t, envUnsetSubst(part(`x $(env | sed -n 's/^\(AWS_[A-Za-z0-9_]*\)=.*/-u \1/p')`)), "gates.mk の AWS_ENV_UNSET の形")
	assert.False(t, envUnsetSubst(part(`x $(printf make)`)), "ほかの置換")
	assert.False(t, envUnsetSubst(part(`x $(env | sed -n 's/x/make/p')`)), "-u の並びに展開しない sed")
	assert.False(t, envUnsetSubst(part(`x $(env | sed -n 's/^\(PATH[A-Za-z0-9_]*\)=.*/-u \1/p')`)), "AWS_ でない名前を消す")
	assert.False(t, envUnsetSubst(part(`x $(env | sed -n "$s")`)), "sed の本文が字面で決まらない")
	assert.False(t, envUnsetSubst(part(`x $y`)), "置換でない")
}

func Test_isCommandQuery(t *testing.T) {
	t.Parallel()
	assert.True(t, isCommandQuery(call0(t, "command -v make")))
	assert.True(t, isCommandQuery(call0(t, "command -V make")))
	assert.False(t, isCommandQuery(call0(t, "command -- make")))
	assert.True(t, isCommandQuery(call0(t, "command -p -v make")))
	assert.False(t, isCommandQuery(call0(t, "command -p make")))
	assert.False(t, isCommandQuery(call0(t, "type make")))
}

func Test_unwrapCallEnv(t *testing.T) {
	t.Parallel()
	_, _, cleared, err := unwrapCallEnv(call0(t, "env -i A=1 make x"))
	require.NoError(t, err)
	assert.True(t, cleared, "env -i は env を空にする")
	got, _, cleared, err := unwrapCallEnv(call0(t, "env A=1 B=\"$c\" make x"))
	require.NoError(t, err)
	assert.False(t, cleared)
	assert.Equal(t, map[string]string{"A": "1", "B": dynamicValue}, got.Assigns, "env の代入を起動の前置きの代入に移す")
	_, _, cleared, err = unwrapCallEnv(call0(t, `env $(env | sed -n 's/^\(AWS_[A-Za-z0-9_]*\)=.*/-u \1/p') make x`))
	require.NoError(t, err)
	assert.True(t, cleared, "変数を消す置換は env を写せない")
	assert.Equal(t, dynamicValue, call0(t, "A+=x make y").Assigns["A"], "追記の代入は外の値に依る")
}

func Test_shCall_from(t *testing.T) {
	t.Parallel()
	c := call0(t, "A=1 exec make a")
	got := c.from(1)
	assert.Equal(t, []string{"make", "a"}, got.Words)
	assert.Equal(t, map[string]string{"A": "1"}, got.Assigns, "前置きの代入は引き継ぐ")
	assert.Len(t, got.Subst, 2)
	short := shCall{Words: []string{"a", "b"}, Literal: []bool{true, true}, Prefix: []string{"a", "b"}, Params: []string{"", ""}}
	assert.Len(t, short.from(1).Subst, 1, "Subst を持たない起動でも長さを揃える")
}

func Test_queryWords(t *testing.T) {
	t.Parallel()
	got, ok := queryWords("mise where github:a/b 2>/dev/null")
	assert.True(t, ok)
	assert.Equal(t, []string{"mise", "where", "github:a/b"}, got)
	for name, src := range map[string]string{
		"パイプ":       "mise where a | tee x",
		"列":         "mise where a; date",
		"ほかのリダイレクト": "mise where a > out",
		"字面で決まらない語": "mise where $x",
		"代入":        "A=1 mise where a",
		"コマンド置換を含む": "mise where $(date)",
		"読めない":      "mise where 'a",
		"2つの文":      "a\nb",
		"背景":        "mise where a &",
	} {
		_, ok := queryWords(src)
		assert.False(t, ok, name)
	}
}
