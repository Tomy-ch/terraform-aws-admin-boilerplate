package agentrules

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"terraform-aws-boilerplate/scripts/lib/branchdecl"
	"terraform-aws-boilerplate/scripts/lib/makedecl"
)

func Test_splitPushWords(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()
		p, positional := splitPushWords([]string{"--repo", "r", "-uo", "x", "--delete", "origin", "--", "-a", "b"})
		assert.Equal(t, []string{"-u", "--delete"}, p.flags)
		assert.True(t, p.delete)
		assert.Equal(t, []string{"origin", "-a", "b"}, positional)
		p, positional = splitPushWords([]string{"-d", "origin", "x"})
		assert.Equal(t, []string{"-d"}, p.flags)
		assert.True(t, p.delete, "-d も削除")
		assert.Equal(t, []string{"origin", "x"}, positional)
	})
}

func Test_pushShortFlag(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()
		cases := []struct {
			word, flag string
			next       bool
		}{
			{word: "-fu", flag: "-fu"},
			{word: "-uo", flag: "-u", next: true},
			{word: "-uox", flag: "-u"},
			{word: "-o", flag: "", next: true},
		}
		for _, tc := range cases {
			flag, next := pushShortFlag(tc.word)
			assert.Equal(t, tc.flag, flag, tc.word)
			assert.Equal(t, tc.next, next, tc.word)
		}
	})
}

func Test_pushForceHit(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()
		assert.True(t, pushForceHit(gitPush{flags: []string{"--force-with-lease=x"}}))
		assert.True(t, pushForceHit(gitPush{flags: []string{"-uf"}}))
		assert.True(t, pushForceHit(gitPush{refspecs: []string{"+main"}}))
		assert.False(t, pushForceHit(gitPush{flags: []string{"--follow-tags"}, refspecs: []string{"main"}}))
	})
}

func Test_pushProtectedHit(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()
		hit, known := pushProtectedHit(gitPush{refspecs: []string{"x", "HEAD:production"}}, testCtx)
		assert.True(t, hit)
		assert.True(t, known)
		hit, known = pushProtectedHit(gitPush{refspecs: []string{"feature/x"}}, testCtx)
		assert.False(t, hit)
		assert.True(t, known)
		_, known = pushProtectedHit(gitPush{refspecs: []string{"x"}}, MatchContext{BranchesUnknown: true})
		assert.False(t, known)
	})
}

func Test_pushTagHit(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()
		assert.True(t, pushTagHit(gitPush{flags: []string{"--tags"}}))
		assert.True(t, pushTagHit(gitPush{refspecs: []string{"tag", "v1"}}))
		assert.True(t, pushTagHit(gitPush{refspecs: []string{"v1.2.3"}}))
		assert.False(t, pushTagHit(gitPush{refspecs: []string{"tag"}}), "tag の後ろに名前が無い")
		assert.False(t, pushTagHit(gitPush{refspecs: []string{"feature/x"}}))
	})
}

func Test_tagRefspec(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()
		assert.True(t, tagRefspec("refs/tags/x"))
		assert.True(t, tagRefspec("+HEAD:v1.0.0"))
		assert.False(t, tagRefspec("HEAD:main"))
	})
}

func Test_commitShortTakesNext(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()
		assert.True(t, commitShortTakesNext("-am"))
		assert.False(t, commitShortTakesNext("-mx"), "値が同じ語に付く")
		assert.False(t, commitShortTakesNext("-av"), "値を取る文字が無い")
	})
}

func Test_switchTail(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()
		sub, tail, decided, ok := switchTail(args("switch -c x"))
		assert.Equal(t, "switch", sub)
		assert.Len(t, tail, 2)
		assert.False(t, decided)
		assert.True(t, ok)
		sub, tail, decided, _ = switchTail(args("worktree add ../w main"))
		assert.Equal(t, "worktree", sub)
		assert.Len(t, tail, 2)
		assert.False(t, decided)
		_, _, decided, ok = switchTail(args("worktree list"))
		assert.True(t, decided)
		assert.True(t, ok)
		_, _, decided, ok = switchTail(args("$SUB x"))
		assert.True(t, decided)
		assert.False(t, ok)
	})

	t.Run("worktree の下位コマンドが無ければ既知の不一致、字面で決まらなければ不明", func(t *testing.T) {
		t.Parallel()
		for src, ok := range map[string]bool{"worktree": true, `worktree "$SUB"`: false, "worktree $SUB main": false} {
			sub, tail, decided, gotOK := switchTail(args(src))
			assert.Equal(t, "worktree", sub, src)
			assert.Nil(t, tail, src)
			assert.True(t, decided, src)
			assert.Equal(t, ok, gotOK, src)
		}
	})
}

func Test_scanSwitchWords(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()
		w, hit, known := scanSwitchWords("switch", []string{"-c", "feature/x", "main"}, testCtx)
		assert.True(t, w.created)
		assert.False(t, hit)
		assert.True(t, known)
		assert.Equal(t, []string{"main"}, w.positional)
		_, hit, _ = scanSwitchWords("switch", []string{"--create=production"}, testCtx)
		assert.True(t, hit)
		w, _, _ = scanSwitchWords("checkout", []string{"main", "--", "f"}, testCtx)
		assert.True(t, w.dashdash)
		w, _, _ = scanSwitchWords("worktree", []string{"--reason", "r", "../w"}, testCtx)
		assert.Equal(t, []string{"../w"}, w.positional)
	})
}

func Test_switchDestination(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()
		hit, _ := switchDestination("switch", switchWords{positional: []string{"production"}}, testCtx)
		assert.True(t, hit)
		hit, _ = switchDestination("checkout", switchWords{positional: []string{"production"}, dashdash: true}, testCtx)
		assert.False(t, hit, "-- が在れば path の復元")
		hit, _ = switchDestination("worktree", switchWords{positional: []string{"../w", "develop"}}, testCtx)
		assert.True(t, hit)
		hit, known := switchDestination("switch", switchWords{}, testCtx)
		assert.False(t, hit)
		assert.True(t, known)
	})
}

func Test_ghOption(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()
		name, value, has := ghOption("--method=PUT")
		assert.Equal(t, []any{"--method", "PUT", true}, []any{name, value, has})
		name, value, has = ghOption("-XPOST")
		assert.Equal(t, []any{"-X", "POST", true}, []any{name, value, has})
		name, value, has = ghOption("repos/o/r")
		assert.Equal(t, []any{"repos/o/r", "", false}, []any{name, value, has})
	})
}

func Test_ghAPI_apply(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()
		p := ghAPI{fields: map[string]string{}}
		assert.False(t, p.apply("-X", "put"))
		assert.Equal(t, "PUT", p.method)
		assert.True(t, p.apply(rawFieldFlag, "a=@x"))
		assert.False(t, p.opaque, "raw の field の @ は字面のまま")
		assert.True(t, p.apply("-F", "b=@f"))
		assert.True(t, p.opaque)
		assert.Equal(t, map[string]string{"a": "@x", "b": "@f"}, p.fields)
		q := ghAPI{fields: map[string]string{}}
		assert.True(t, q.apply("--input", "f.json"))
		assert.True(t, q.opaque)
		assert.False(t, q.apply("--jq", "."))
	})
}

func Test_ghAPI_setEndpoint(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()
		var p ghAPI
		p.setEndpoint("--paginate")
		assert.Empty(t, p.endpoint)
		p.setEndpoint("repos/o/r")
		p.setEndpoint("second")
		assert.Equal(t, "repos/o/r", p.endpoint)
	})
}

func Test_defaultMethod(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, "POST", defaultMethod(true))
		assert.Equal(t, "GET", defaultMethod(false))
	})
}

func Test_segAt(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, "b", segAt([]string{"a", "b"}, 1))
		assert.Empty(t, segAt([]string{"a"}, 3))
	})
}

func Test_actionsWrite(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()
		assert.True(t, actionsWrite([]string{"actions", "secrets", "X"}))
		assert.True(t, actionsWrite([]string{"actions", "workflows", "1", "dispatches"}))
		assert.False(t, actionsWrite([]string{"actions", "workflows", "1", "runs"}))
		assert.False(t, actionsWrite([]string{"actions", "runs"}))
	})
}

func Test_gitRefsWrite(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()
		post := func(fields map[string]string) ghAPI { return ghAPI{method: "POST", fields: fields} }
		hit, known := gitRefsWrite([]string{"git", "refs"}, post(map[string]string{"ref": "refs/tags/v1"}), testCtx)
		assert.True(t, hit)
		assert.True(t, known)
		_, known = gitRefsWrite([]string{"git", "refs"}, post(map[string]string{}), testCtx)
		assert.False(t, known, "作る ref が字面で決まらない")
		hit, _ = gitRefsWrite([]string{"git", "refs", "heads", "production"}, ghAPI{method: "DELETE"}, testCtx)
		assert.True(t, hit)
		hit, _ = gitRefsWrite([]string{"git", "refs", "heads", "feature", "x"}, ghAPI{method: "PATCH", fields: map[string]string{"force": "true"}}, testCtx)
		assert.True(t, hit)
		hit, known = gitRefsWrite([]string{"git", "blobs"}, ghAPI{method: "POST"}, testCtx)
		assert.False(t, hit)
		assert.True(t, known)
	})
}

func Test_graphqlSkip(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()
		end, closed := graphqlSkip("# c\nx", 0)
		assert.Equal(t, 3, end)
		assert.True(t, closed)
		end, closed = graphqlSkip(`"a\"b" x`, 0)
		assert.Equal(t, 5, end)
		assert.True(t, closed)
		end, closed = graphqlSkip(`"""a""" x`, 0)
		assert.Equal(t, 6, end)
		assert.True(t, closed)
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()
		_, closed := graphqlSkip(`"abc`, 0)
		assert.False(t, closed)
		_, closed = graphqlSkip(`"""abc`, 0)
		assert.False(t, closed)
	})
}

func Test_graphqlNameEnd(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, 10, graphqlNameEnd("mutation_1 {", 0))
		assert.Equal(t, 5, graphqlNameEnd("x a1b", 2))
	})
}

func Test_graphqlBracket(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()
		depth, start := graphqlBracket('{', 0, true)
		assert.Equal(t, []any{1, false}, []any{depth, start})
		depth, start = graphqlBracket('}', 1, false)
		assert.Equal(t, []any{0, true}, []any{depth, start}, "最も外の段へ戻る } は次の定義の始まり")
		depth, start = graphqlBracket(')', 1, false)
		assert.Equal(t, []any{0, false}, []any{depth, start})
	})
}

func Test_codexParser_peek(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()
		cp := &codexParser{src: "  # c\n\tx"}
		assert.Equal(t, byte('x'), cp.peek())
		assert.Equal(t, 7, cp.pos)
		assert.Equal(t, byte(0), (&codexParser{src: " # only"}).peek())
	})
}

func Test_codexParser_ident(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()
		cp := &codexParser{src: " prefix_rule2("}
		assert.Equal(t, "prefix_rule2", cp.ident())
		assert.Equal(t, byte('('), cp.peek())
	})
}

func Test_isIdentByte(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()
		for _, c := range []byte("a_Z9") {
			assert.True(t, isIdentByte(c), string(c))
		}
		assert.False(t, isIdentByte('('))
	})
}

func Test_codexParser_expect(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()
		cp := &codexParser{src: " ="}
		require.NoError(t, cp.expect('='))
		assert.Equal(t, 2, cp.pos)
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()
		require.ErrorIs(t, (&codexParser{src: "x"}).expect('='), ErrCodexRules)
	})
}

func Test_codexParser_str(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()
		cp := &codexParser{src: `"a\"b", x`}
		got, err := cp.str()
		require.NoError(t, err)
		assert.Equal(t, `a"b`, got)
		assert.Equal(t, 6, cp.pos)
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()
		_, err := (&codexParser{src: "\"a\nb\""}).str()
		require.ErrorIs(t, err, ErrCodexRules)
	})
}

func Test_codexParser_value(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()
		got, err := (&codexParser{src: ` ["a", ["b"]]`}).value()
		require.NoError(t, err)
		assert.Equal(t, []any{"a", []any{"b"}}, got)
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()
		_, err := (&codexParser{src: "x"}).value()
		require.ErrorIs(t, err, ErrCodexRules)
	})
}

func Test_codexParser_list(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()
		cp := &codexParser{src: `["a", "b",] x`}
		got, err := cp.list()
		require.NoError(t, err)
		assert.Equal(t, []any{"a", "b"}, got)
		assert.Equal(t, byte('x'), cp.peek())
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()
		_, err := (&codexParser{src: `["a"`}).list()
		require.ErrorIs(t, err, ErrCodexRules)
	})
}

func Test_codexParser_skipComma(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()
		cp := &codexParser{src: " , x"}
		cp.skipComma()
		assert.Equal(t, byte('x'), cp.peek())
		cp = &codexParser{src: "x"}
		cp.skipComma()
		assert.Equal(t, 0, cp.pos)
	})
}

func Test_codexParser_rule(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()
		r, err := (&codexParser{src: `prefix_rule(pattern = ["rm"], decision = "forbidden",)`}).rule()
		require.NoError(t, err)
		assert.Equal(t, CodexRule{Pattern: [][]string{{"rm"}}, Decision: "forbidden"}, r)
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()
		for name, src := range map[string]string{
			"prefix_rule でない": `other(pattern = ["rm"])`,
			"閉じていない":          `prefix_rule(pattern = ["rm"]`,
			"decision が無い":    `prefix_rule(pattern = ["rm"])`,
			"( が無い":           `prefix_rule pattern`,
		} {
			_, err := (&codexParser{src: src}).rule()
			require.ErrorIs(t, err, ErrCodexRules, name)
		}
	})
}

func Test_codexParser_ruleArg(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()
		var r CodexRule
		require.NoError(t, (&codexParser{src: `justification = "j"`}).ruleArg(&r))
		assert.Equal(t, "j", r.Justification)
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()
		var r CodexRule
		require.ErrorIs(t, (&codexParser{src: `justification "j"`}).ruleArg(&r), ErrCodexRules)
		require.ErrorIs(t, (&codexParser{src: `unknown = "j"`}).ruleArg(&r), ErrCodexRules)
	})
}

func Test_anyRuleMatches(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()
		assert.True(t, anyRuleMatches([]string{"Bash(ls)", "Bash(git *)"}, "Bash", "git status"))
		assert.False(t, anyRuleMatches([]string{"Bash(ls)"}, "Bash", "git status"))
		assert.False(t, anyRuleMatches(nil, "Bash", "ls"))
	})
}

func Test_checkQuietOverride(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()
		require.NoError(t, checkQuietOverride(makedecl.Statements("a.mk", "override AI_QUIET_PREFIX := ai-\nX := 1\n")))
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()
		require.ErrorIs(t, checkQuietOverride(makedecl.Statements("a.mk", "AI_QUIET_PREFIX := ai-\n")), ErrNoQuiet)
	})
}

func Test_quietNameConflict(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()
		assert.False(t, quietNameConflict("ai-%", "ai-"))
		assert.True(t, quietNameConflict("ai-lint", "ai-"))
		assert.True(t, quietNameConflict("%-lint", "ai-"))
		assert.True(t, quietNameConflict("a%", "ai-"))
		assert.False(t, quietNameConflict("lint", "ai-"))
		assert.False(t, quietNameConflict("check-%", "ai-"))
	})
}

func Test_ruleLineNames(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()
		st := func(text string) makedecl.Statement { return makedecl.Statement{Text: text} }
		names, ok := ruleLineNames(st("./a b: c # x"), nil)
		assert.True(t, ok)
		assert.Equal(t, []string{"a", "b"}, names)
		for _, text := range []string{"X := 1", "ifeq (a,b)", "# c", "a: X = 1", ".PHONY: a"} {
			_, ok := ruleLineNames(st(text), nil)
			assert.False(t, ok, text)
		}
	})
}

func Test_patternSeeds(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()
		got := patternSeeds(2, []target{{name: "a"}}, map[string][]string{"b": {"c"}})
		names := make([]string, 0, len(got))
		for _, it := range got {
			names = append(names, it.name)
			assert.Equal(t, []bool{false, false}, it.used)
		}
		assert.Equal(t, []string{"a", "b", "c"}, names)
	})
}

func Test_appendPatternDeps(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()
		prereqs := map[string][]string{"a-dev": {"z"}}
		derived := 1
		used := []bool{true}

		next, err := appendPatternDeps(patternRule{prereqs: []string{"x-%", "y-%-%"}}, "dev", "a-dev", used, prereqs, &derived)
		require.NoError(t, err)
		assert.Equal(t, []patternItem{{name: "x-dev", used: used}, {name: "y-dev-%", used: used}}, next)
		assert.Equal(t, map[string][]string{"a-dev": {"z", "x-dev", "y-dev-%"}}, prereqs)
		assert.Equal(t, 3, derived)
	})

	t.Run("prerequisite の無いパターン規則でもキーを作る", func(t *testing.T) {
		t.Parallel()
		prereqs := map[string][]string{}
		derived := 0

		next, err := appendPatternDeps(patternRule{}, "dev", "a-dev", nil, prereqs, &derived)
		require.NoError(t, err)
		assert.Empty(t, next)
		assert.Equal(t, map[string][]string{"a-dev": nil}, prereqs)
		assert.Zero(t, derived)
	})

	t.Run("上限を超えた1つで止めて errShape", func(t *testing.T) {
		t.Parallel()
		prereqs := map[string][]string{}
		derived := maxPatternNames - 1

		next, err := appendPatternDeps(patternRule{prereqs: []string{"a-%", "b-%", "c-%"}}, "dev", "x", nil, prereqs, &derived)
		require.ErrorIs(t, err, errShape)
		assert.Nil(t, next)
		assert.Equal(t, map[string][]string{"x": {"a-dev", "b-dev"}}, prereqs)
		assert.Equal(t, maxPatternNames+1, derived)
	})
}

func Test_MakeInfo_ruleNames(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()
		info, err := ReadMake(stmtsOf([]mf{{name: "a.mk", content: quietDecl + ".PHONY: b ## b\n.PHONY: a ## a\nb: dep\nhidden: ; @true\n"}}))
		require.NoError(t, err)
		got := info.ruleNames()
		assert.Contains(t, got, "a")
		assert.Contains(t, got, "hidden")
		assert.NotContains(t, got, "dep", "prerequisite にだけ現れる名前は含めない")
		assert.True(t, strings.Compare(got[0], got[len(got)-1]) < 0)
		seen := map[string]bool{}
		for _, n := range got {
			assert.False(t, seen[n], n)
			seen[n] = true
		}
	})
}

func Test_indexRules(t *testing.T) {
	t.Parallel()

	info, err := ReadMake(stmtsOf([]mf{{name: "a.mk", content: quietDecl + ".PHONY: setup-a ## a\nsetup-b: ; @true\n"}}))
	require.NoError(t, err)

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()
		got, err := indexRules(info, nil, []MakeRule{{Target: "setup-a", Claude: Ask}, {Target: "setup-b", Claude: Deny}, {Target: "setup-gone", Claude: Ask}}, false)
		require.NoError(t, err)
		assert.Equal(t, map[string]MakeRule{
			"setup-a": {Target: "setup-a", Claude: Ask},
			"setup-b": {Target: "setup-b", Claude: Deny},
		}, got, "規則の無い target は外す")
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()
		_, err := indexRules(info, nil, []MakeRule{{Target: "setup-b", Claude: Ask}}, true)
		require.ErrorIs(t, err, ErrUnknownName, "strict なら宣言を求める")
		_, err = indexRules(info, nil, []MakeRule{{Target: "setup-a", Claude: None, Entry: "x"}}, false)
		require.ErrorIs(t, err, ErrReadRecipe)
	})
}

func Test_directVerdicts(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()
		info, err := ReadMake(stmtsOf([]mf{{name: "a.mk", content: quietDecl + ".PHONY: lint ## x\n.PHONY: tag-x ## x\nci-apply-x: ; @true\n"}}))
		require.NoError(t, err)
		got := directVerdicts(info, nil, map[string]Verdict{"tag-x": Deny})
		assert.Equal(t, None, got["lint"])
		assert.Equal(t, Ask, got["tag-x"])
		assert.Equal(t, Deny, got["ci-apply-x"])
	})
}

func Test_unmaskSeeds(t *testing.T) {
	t.Parallel()

	info, err := ReadMake(stmtsOf([]mf{{name: "a.mk", content: quietDecl + ".PHONY: a ## a\nb: ; @true\n"}}))
	require.NoError(t, err)

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()
		got, err := unmaskSeeds(info, map[string][]string{"a": {"IDS"}, "b": {"RAW"}, "gone": {"RAW"}}, false)
		require.NoError(t, err)
		assert.Equal(t, map[string]map[string]bool{"a": {"IDS": true}, "b": {"RAW": true}}, got)
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()
		_, err := unmaskSeeds(info, map[string][]string{"b": {"RAW"}}, true)
		require.ErrorIs(t, err, ErrUnknownName)
	})
}

func Test_propagateUnmask(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()
		reach := map[string]map[string]bool{"c": {"IDS": true}}
		propagateUnmask(reach, map[string][]string{"a": {"b"}, "b": {"c"}})
		assert.Equal(t, map[string]map[string]bool{"a": {"IDS": true}, "b": {"IDS": true}, "c": {"IDS": true}}, reach)
	})
}

func Test_addUnmask(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()
		reach := map[string]map[string]bool{}
		assert.True(t, addUnmask(reach, "a", map[string]bool{"IDS": true}))
		assert.False(t, addUnmask(reach, "a", map[string]bool{"IDS": true}), "足すものが無い")
		assert.False(t, addUnmask(reach, "b", nil))
		assert.Equal(t, map[string]map[string]bool{"a": {"IDS": true}}, reach)
	})
}

func Test_verdictTable(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()
		got := verdictTable(map[string]Verdict{"a": Ask, "b": None, "c": None},
			map[string]map[string]bool{"b": {"RAW": true, "IDS": true}})
		assert.Equal(t, map[string]MakeVerdict{"a": {Claude: Ask}, "b": {Claude: None, Unmask: []string{"IDS", "RAW"}}}, got)
	})
}

func Test_validateOpShape(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()
		require.NoError(t, validateOpShape(Op{ID: "x", Pattern: [][]string{{"x"}}, Reason: "r"}, map[string]bool{}))
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()
		ok := Op{ID: "x", Pattern: [][]string{{"x"}}, Reason: "r"}
		require.ErrorIs(t, validateOpShape(ok, map[string]bool{"x": true}), ErrTable)
		require.ErrorIs(t, validateOpShape(Op{ID: "x", Pattern: [][]string{{"x"}, {}}, Reason: "r"}, map[string]bool{}), ErrTable)
		require.ErrorIs(t, validateOpShape(Op{Pattern: ok.Pattern, Reason: "r"}, map[string]bool{}), ErrTable)
	})
}

func Test_validateOpVerdicts(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()
		require.NoError(t, validateOpVerdicts(Op{ID: "x", Claude: Deny, Unknown: Ask}))
		require.NoError(t, validateOpVerdicts(Op{ID: "x", Codex: Forbidden}))
		require.NoError(t, validateOpVerdicts(Op{ID: "x", Claude: Allow}))
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()
		for name, op := range map[string]Op{
			"知らない Codex の判定":  {ID: "x", Codex: Deny},
			"判定が無い":           {ID: "x"},
			"条件を持つ allow":     {ID: "x", Claude: Allow, Match: anyFlag{}},
			"Unknown の無い ask": {ID: "x", Claude: Ask},
			"知らない Claude の判定": {ID: "x", Claude: Forbidden},
		} {
			require.ErrorIs(t, validateOpVerdicts(op), ErrTable, name)
		}
	})
}

func Test_awsCommand(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()
		rest, known := awsCommand(args("--profile p sts --region r get-session-token"))
		assert.True(t, known)
		assert.Equal(t, []string{"sts", "get-session-token"}, argTexts(rest))
		rest, known = awsCommand(args("--profile p"))
		assert.True(t, known)
		assert.Empty(t, rest)
		_, known = awsCommand(args("$SVC x"))
		assert.False(t, known)
	})
}

func Test_awsOpMatches(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()
		named := []awsDenyOp{{svc: "s3api", op: "get-object", word: true}, {svc: "ssm", op: "get-parameter"}}
		assert.True(t, awsOpMatches("ec2", "create-vpc", []string{"create-"}, nil))
		assert.True(t, awsOpMatches("ssm", "get-parameters", nil, named))
		assert.False(t, awsOpMatches("s3api", "get-object-acl", nil, named))
		assert.False(t, awsOpMatches("kms", "get-parameter", nil, named))
	})
}

func Test_s3TakesValue(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()
		assert.True(t, s3TakesValue("--exclude"))
		assert.True(t, s3TakesValue("--cli-binary-format"), "global option の値を取る形")
		assert.False(t, s3TakesValue("--recursive"))
	})
}

func Test_s3Positionals(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()
		got, ok := s3Positionals(args("--exclude x a --dryrun b -"))
		assert.True(t, ok)
		assert.Equal(t, []string{"a", "b", "-"}, argTexts(got))
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()
		_, ok := s3Positionals(args("--exclude"))
		assert.False(t, ok, "値が無い")
		_, ok = s3Positionals(args("--$OPT a"))
		assert.False(t, ok)
	})
}

func Test_s3Destination(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()
		hit, known := s3Destination(args("s3://b/k")[0])
		assert.True(t, hit)
		assert.True(t, known)
		hit, known = s3Destination(args("./f")[0])
		assert.False(t, hit)
		assert.True(t, known)
		hit, known = s3Destination(args(`s3://"$B`)[0])
		assert.True(t, hit)
		assert.True(t, known)
		_, known = s3Destination(args("$X")[0])
		assert.False(t, known)
	})
}

func Test_permBuilder_list(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()
		b := &permBuilder{}
		assert.Same(t, &b.p.Deny, b.list(Deny, false))
		assert.Same(t, &b.p.Ask, b.list(Ask, true))
		assert.Same(t, &b.p.Allow, b.list(Allow, true))
		assert.Nil(t, b.list(Allow, false), "make の判定に allow は無い")
		assert.Nil(t, b.list(None, true))
	})
}

func Test_permBuilder_add(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()
		b := &permBuilder{seen: map[string]*[]string{}}
		b.add(&b.p.Deny, "Bash(x)")
		b.add(&b.p.Deny, "Bash(x)")
		assert.Equal(t, []string{"Bash(x)"}, b.p.Deny)
		assert.Empty(t, b.conflict)
		b.add(&b.p.Ask, "Bash(x)")
		b.add(&b.p.Ask, "Bash(y)")
		b.add(&b.p.Allow, "Bash(y)")
		assert.Equal(t, "Bash(x)", b.conflict, "最初の食い違いを控える")
		assert.Equal(t, []string{"Bash(y)"}, b.p.Ask)
	})
}

func Test_opSpecs(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()
		op := Op{Pattern: [][]string{{"git"}, {"rebase"}}, StaticFromPattern: true, Static: []string{"git switch {deploy}"}}
		assert.Equal(t, []string{"git rebase", "git rebase *", "git switch production", "git switch develop"}, opSpecs(op, testBranches))
		assert.Empty(t, opSpecs(Op{}, branchdecl.Branches{}))
	})
}

func Test_sortedMakeNames(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, []string{"a", "b"}, sortedMakeNames(map[string]MakeVerdict{"b": {}, "a": {}}))
		assert.Empty(t, sortedMakeNames(nil))
	})
}

func Test_codexBodies(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()
		got := codexBodies()
		assert.Len(t, got, len(codexHeaders))
		for _, h := range codexHeaders {
			body := got[h.path].String()
			assert.True(t, strings.HasPrefix(body, "# "+generatedNotice[0]+"\n"), h.path)
			assert.True(t, strings.HasSuffix(body, "# "+h.header[len(h.header)-1]+"\n\n"), h.path)
		}
	})
}

func Test_writeCodexRule(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()
		var b strings.Builder
		require.NoError(t, writeCodexRule(&b, Op{ID: "x", Pattern: [][]string{{"rm"}}, Reason: "r", CodexMatch: [][]string{{"rm", "a"}}}))
		assert.Equal(t, "prefix_rule(\n    pattern = [\"rm\"],\n    decision = \"forbidden\",\n    justification = \"r\",\n    match = [[\"rm\", \"a\"]],\n)\n", b.String())
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()
		var b strings.Builder
		require.ErrorIs(t, writeCodexRule(&b, Op{ID: "x", Pattern: [][]string{{"rm"}}}), ErrTable, "理由が無い")
		require.ErrorIs(t, writeCodexRule(&b, Op{ID: "x", Pattern: [][]string{{"rm"}}, Reason: "r", CodexMatch: [][]string{{"ls"}}}), ErrTable)
	})
}

// argTexts は、語の並びの字面を返します。
func argTexts(as []Arg) []string {
	out := make([]string, 0, len(as))
	for _, a := range as {
		out = append(out, a.Text)
	}

	return out
}
