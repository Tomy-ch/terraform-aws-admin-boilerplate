package main

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"mvdan.cc/sh/v3/syntax"

	"scripts/lib/shcall"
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
			assert.Equal(t, map[string]string{"A": "1", "B": shcall.DynamicValue, "P": shcall.DynamicValue}, calls[0].Assigns)
			assert.Equal(t, "/r/tmp/bin:", calls[0].AssignPrefix["P"])
			assert.Equal(t, 2, calls[0].Line)
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()
		_, err := parseCalls("case x in")
		require.ErrorIs(t, err, shcall.ErrShell)
	})
}

func Test_shCall_Name(t *testing.T) {
	t.Parallel()
	assert.Equal(t, "make", shCall{Words: []string{"make"}, Literal: []bool{true}}.Name())
	assert.Empty(t, shCall{Words: []string{""}, Literal: []bool{false}}.Name(), "字面で決まらない名前は空")
	assert.Empty(t, shCall{}.Name(), "語が無ければ空")
}

func Test_wordRaw(t *testing.T) {
	t.Parallel()
	assert.Equal(t, `"$d/x"`, wordRaw(firstWord(t, `x "$d/x"`, 1)), "引用と展開を残す")
	assert.Equal(t, `$d/x`, wordRaw(firstWord(t, `x $d/x`, 1)))
	assert.NotEqual(t, wordRaw(firstWord(t, `x "$d/x"`, 1)), wordRaw(firstWord(t, `x "$d/y"`, 1)), "違う語は違う原文")
	assert.Equal(t, `'a b'`, wordRaw(firstWord(t, `x 'a b'`, 1)))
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
				require.ErrorIs(t, err, shcall.ErrShell)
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
	assert.Equal(t, map[string]string{"A": "1", "B": shcall.DynamicValue}, got.Assigns, "env の代入を起動の前置きの代入に移す")
	_, _, cleared, err = unwrapCallEnv(call0(t, `env $(env | sed -n 's/^\(AWS_[A-Za-z0-9_]*\)=.*/-u \1/p') make x`))
	require.NoError(t, err)
	assert.True(t, cleared, "変数を消す置換は env を写せない")
	assert.Equal(t, shcall.DynamicValue, call0(t, "A+=x make y").Assigns["A"], "追記の代入は外の値に依る")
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

func Test_onlyStderrToDevNull(t *testing.T) {
	t.Parallel()
	redirs := func(src string) []*syntax.Redirect {
		f, err := syntax.NewParser(syntax.Variant(syntax.LangBash)).Parse(strings.NewReader(src), "")
		require.NoError(t, err)
		require.Len(t, f.Stmts, 1)
		return f.Stmts[0].Redirs
	}
	assert.True(t, onlyStderrToDevNull(redirs("x")), "リダイレクトが無い")
	assert.True(t, onlyStderrToDevNull(redirs("x 2>/dev/null")))
	assert.False(t, onlyStderrToDevNull(redirs("x >/dev/null")), "標準出力")
	assert.False(t, onlyStderrToDevNull(redirs("x 2>out")), "宛先が /dev/null でない")
	assert.False(t, onlyStderrToDevNull(redirs(`x 2>"$f"`)), "宛先が字面で決まらない")
	assert.False(t, onlyStderrToDevNull(redirs("x 2>>/dev/null")), "追記")
}

func Test_unwrapCommand(t *testing.T) {
	t.Parallel()

	for src, want := range map[string][]string{
		"command typos -q":    {"typos", "-q"},
		"command -p -- typos": {"typos"},
	} {
		t.Run(src+" は後ろのコマンドを返す", func(t *testing.T) {
			t.Parallel()
			next, ok, err := unwrapCommand(call0(t, src))
			require.NoError(t, err)
			assert.True(t, ok)
			assert.Equal(t, want, next.Words)
		})
	}

	for _, src := range []string{"command -v typos", "command -p -V typos", "command -p --"} {
		t.Run(src+" は外さない", func(t *testing.T) {
			t.Parallel()
			next, ok, err := unwrapCommand(call0(t, src))
			require.NoError(t, err)
			assert.False(t, ok)
			assert.Equal(t, call0(t, src).Words, next.Words)
		})
	}

	t.Run("読めない option は誤り", func(t *testing.T) {
		t.Parallel()
		_, ok, err := unwrapCommand(call0(t, "command -x typos"))
		require.ErrorIs(t, err, shcall.ErrShell)
		assert.False(t, ok)
	})
}

func Test_unwrapEnv(t *testing.T) {
	t.Parallel()

	t.Run("代入を前置きに足して後ろのコマンドを返す", func(t *testing.T) {
		t.Parallel()
		next, rest, cleared, err := unwrapEnv(call0(t, `A=0 env B=1 C="$x/y" go test`))
		require.NoError(t, err)
		assert.True(t, rest)
		assert.False(t, cleared)
		assert.Equal(t, []string{"go", "test"}, next.Words)
		assert.Equal(t, "0", next.Assigns["A"], "env の前の代入を引き継ぐ")
		assert.Equal(t, "1", next.Assigns["B"])
		assert.Equal(t, shcall.DynamicValue, next.Assigns["C"], "字面で決まらない値")
		assert.Empty(t, next.AssignPrefix["C"], "値の先頭が字面で決まらない")
	})

	t.Run("-i と -u の並びに展開する置換は、写せない形として返す", func(t *testing.T) {
		t.Parallel()
		for _, src := range []string{"env -i go", `env $(env | sed -n 's/^\(AWS_[A-Za-z0-9_]*\)=.*/-u \1/p') go`} {
			next, rest, cleared, err := unwrapEnv(call0(t, src))
			require.NoError(t, err)
			assert.True(t, rest)
			assert.True(t, cleared, src)
			assert.Equal(t, []string{"go"}, next.Words)
		}
	})

	t.Run("後ろにコマンドが無ければ空の起動を返す", func(t *testing.T) {
		t.Parallel()
		next, rest, cleared, err := unwrapEnv(call0(t, "env -i A=1"))
		require.NoError(t, err)
		assert.False(t, rest)
		assert.True(t, cleared, "後ろが無くても -i は写せない形")
		assert.Empty(t, next.Words)
	})

	t.Run("読めない語は誤りで、起動をそのまま返す", func(t *testing.T) {
		t.Parallel()
		c := call0(t, "env -i -u A x")
		next, rest, cleared, err := unwrapEnv(c)
		require.ErrorIs(t, err, shcall.ErrShell)
		assert.False(t, rest)
		assert.True(t, cleared, "誤りより前の -i を返す")
		assert.Equal(t, c.Words, next.Words)
	})
}

func Test_envWord(t *testing.T) {
	t.Parallel()
	c := call0(t, `env A=1 B="$x" -i $(env | sed -n 's/^\(AWS_[A-Za-z0-9_]*\)=.*/-u \1/p') "$y" -u go`)
	assigns, prefixes := map[string]string{}, map[string]string{}
	cases := []struct {
		i             int
		stop, cleared bool
		err           bool
	}{
		{i: 1}, {i: 2}, {i: 3, cleared: true}, {i: 4, cleared: true}, {i: 5, err: true}, {i: 6, err: true}, {i: 7, stop: true},
	}
	for _, tc := range cases {
		stop, cleared, err := envWord(c, tc.i, assigns, prefixes)
		if tc.err {
			require.ErrorIs(t, err, shcall.ErrShell, c.Words[tc.i])
		} else {
			require.NoError(t, err, c.Words[tc.i])
		}
		assert.Equal(t, tc.stop, stop, c.Words[tc.i])
		assert.Equal(t, tc.cleared, cleared, c.Words[tc.i])
	}
	assert.Equal(t, map[string]string{"A": "1", "B": shcall.DynamicValue}, assigns, "代入だけを足す")
	assert.Equal(t, map[string]string{"A": "1", "B": ""}, prefixes)
}
