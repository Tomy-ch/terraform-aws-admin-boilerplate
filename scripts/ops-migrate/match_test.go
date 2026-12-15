package main

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// compiled は、ルールを解釈する。解釈できなければテストを落とす。
func compiled(t *testing.T, rules ...rule) []compiledRule {
	t.Helper()

	out := make([]compiledRule, 0, len(rules))
	for _, r := range rules {
		cr, err := compileRule(r)
		require.NoError(t, err)
		out = append(out, cr)
	}

	return out
}

// elems は、match の要素を解釈する。
func elems(t *testing.T, match ...string) []elem {
	t.Helper()

	return compiled(t, rule{ID: "x", Match: match})[0].elems
}

func Test_compileElem(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		in   string
		kind elemKind
	}{
		"literal は literal として読む": {"describe-key", elemLiteral},
		"* はちょうど1要素":              {"*", elemOne},
		"** は0個以上":                {"**", elemMany},
		"re: は正規表現":               {"re:^a+$", elemRegexp},
		"*** は literal":           {"***", elemLiteral},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			e, err := compileElem(c.in)
			require.NoError(t, err)
			assert.Equal(t, c.kind, e.kind)
			assert.Equal(t, c.in, e.text)
		})
	}

	t.Run("re: は要素の全体に当てる", func(t *testing.T) {
		t.Parallel()

		e, err := compileElem("re:a|b")
		require.NoError(t, err)
		assert.True(t, e.re.MatchString("b"))
		assert.False(t, e.re.MatchString("ab"))
		assert.False(t, e.re.MatchString("bx"))
	})

	t.Run("上限ちょうどの式は通る", func(t *testing.T) {
		t.Parallel()

		_, err := compileElem("re:" + strings.Repeat("a", maxPattern))
		require.NoError(t, err)
	})

	for name, in := range map[string]string{
		"解釈できない式": "re:(",
		"単体では不正で、包むと括弧が相殺する式": "re:a)|(?:b",
		"上限を1バイト超える式":         "re:" + strings.Repeat("a", maxPattern+1),
	} {
		t.Run(name+"は errRegexp", func(t *testing.T) {
			t.Parallel()

			_, err := compileElem(in)
			require.ErrorIs(t, err, errRegexp)
		})
	}
}

func Test_compileRule(t *testing.T) {
	t.Parallel()

	t.Run("match と expires を解釈する", func(t *testing.T) {
		t.Parallel()

		cr, err := compileRule(rule{ID: "a", Match: []string{"kms", "re:describe-.*", "**"}, Expires: "2027-01-01T00:00:00Z"})
		require.NoError(t, err)
		assert.Equal(t, []elemKind{elemLiteral, elemRegexp, elemMany}, []elemKind{cr.elems[0].kind, cr.elems[1].kind, cr.elems[2].kind})
		assert.Equal(t, time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC), cr.expires)
	})

	t.Run("expires を省けば零値", func(t *testing.T) {
		t.Parallel()

		cr, err := compileRule(rule{ID: "a", Match: []string{"kms", "describe-key"}})
		require.NoError(t, err)
		assert.True(t, cr.expires.IsZero())
	})

	t.Run("解釈できない式は errRegexp", func(t *testing.T) {
		t.Parallel()

		_, err := compileRule(rule{ID: "a", Match: []string{"kms", "re:("}})
		require.ErrorIs(t, err, errRegexp)
	})

	t.Run("形の外れた expires は errShape", func(t *testing.T) {
		t.Parallel()

		_, err := compileRule(rule{ID: "a", Match: []string{"kms", "x"}, Expires: "2027-01-01"})
		require.ErrorIs(t, err, errShape)
	})
}

func Test_compiledRule_applies(t *testing.T) {
	t.Parallel()

	exp := "2026-12-15T00:00:00Z"
	for name, c := range map[string]struct {
		r     rule
		phase string
		env   string
		now   time.Time
		want  bool
	}{
		"phase を省いたルールは plan に効く":    {rule{}, phasePlan, "dev", testNow, true},
		"phase を省いたルールは apply に効かない": {rule{}, phaseApply, "dev", testNow, false},
		"phase: apply は apply に効く":   {rule{Phase: phaseApply}, phaseApply, "dev", testNow, true},
		"phase: apply は plan に効かない":  {rule{Phase: phaseApply}, phasePlan, "dev", testNow, false},
		"env に在る env に効く":            {rule{Env: []string{"dev", "sandbox"}}, phasePlan, "sandbox", testNow, true},
		"env に無い env に効かない":          {rule{Env: []string{"dev"}}, phasePlan, "prd", testNow, false},
		"expires の1ナノ秒前は効く":          {rule{Expires: exp}, phasePlan, "dev", testNow.Add(-time.Nanosecond), true},
		"expires のその瞬間は効かない（含まない）":   {rule{Expires: exp}, phasePlan, "dev", testNow, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			c.r.ID, c.r.Match = "a", []string{"kms", "describe-key"}
			assert.Equal(t, c.want, compiled(t, c.r)[0].applies(c.phase, c.env, c.now))
		})
	}
}

func Test_effectivePhase(t *testing.T) {
	t.Parallel()

	t.Run("省けば plan、書けばその値", func(t *testing.T) {
		t.Parallel()

		assert.Equal(t, phasePlan, effectivePhase(rule{}))
		assert.Equal(t, phaseApply, effectivePhase(rule{Phase: phaseApply}))
		assert.Equal(t, phasePlan, effectivePhase(rule{Phase: phasePlan}))
	})
}

func Test_matchElems(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		pattern []string
		argv    []string
		want    bool
	}{
		"literal の完全一致":              {[]string{"kms", "describe-key"}, []string{"kms", "describe-key"}, true},
		"literal の違い":                {[]string{"kms", "describe-key"}, []string{"kms", "list-aliases"}, false},
		"* はちょうど1要素に当たる":             {[]string{"kms", "describe-key", "--key-id", "*"}, []string{"kms", "describe-key", "--key-id", "k"}, true},
		"* は0要素に当たらない":               {[]string{"kms", "describe-key", "*"}, []string{"kms", "describe-key"}, false},
		"* は2要素に当たらない":               {[]string{"kms", "*"}, []string{"kms", "describe-key", "--key-id"}, false},
		"余剰の要素は当たらない":                {[]string{"kms", "describe-key"}, []string{"kms", "describe-key", "--key-id", "k"}, false},
		"欠落した要素は当たらない":               {[]string{"kms", "describe-key", "--key-id", "*"}, []string{"kms", "describe-key"}, false},
		"** は0要素に当たる":                {[]string{"kms", "describe-key", "**"}, []string{"kms", "describe-key"}, true},
		"** は複数の要素に当たる":              {[]string{"kms", "**"}, []string{"kms", "describe-key", "--key-id", "k"}, true},
		"中の ** は後戻りで後ろの literal を探す": {[]string{"kms", "**", "--key-id", "*"}, []string{"kms", "describe-key", "--key-id", "--key-id", "k"}, true},
		"中の ** の後ろが当たらなければ当たらない":     {[]string{"kms", "**", "--alias-name", "**"}, []string{"kms", "describe-key", "--key-id", "k"}, false},
		"re: は要素の全体に当たる":             {[]string{"kms", "re:describe-.*"}, []string{"kms", "describe-key"}, true},
		"re: は部分の一致では当たらない":          {[]string{"kms", "re:describe"}, []string{"kms", "describe-key"}, false},
		"空の pattern は空の argv だけに当たる": {nil, nil, true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, c.want, matchElems(elems(t, c.pattern...), c.argv))
		})
	}
}

func Test_decide(t *testing.T) {
	t.Parallel()

	read := rule{ID: "read", Match: []string{"kms", "describe-key", "--key-id", "*"}, Action: actionAllow, Reason: "r"}
	readApply := rule{ID: "read-apply", Match: []string{"kms", "describe-key", "--key-id", "*"}, Action: actionAllow, Reason: "r", Phase: phaseApply}
	argv := []string{"kms", "describe-key", "--key-id", "k"}

	t.Run("最初に当たった終端のルールで決め、前の count を記録する", func(t *testing.T) {
		t.Parallel()

		rules := compiled(t,
			rule{ID: "count-kms", Match: []string{"kms", "**"}, Action: actionCount, Reason: "r"},
			rule{ID: "count-other", Match: []string{"sns", "**"}, Action: actionCount, Reason: "r"},
			read,
			rule{ID: "deny-kms", Match: []string{"kms", "**"}, Action: actionDeny, Reason: "r"},
		)
		assert.Equal(t, decision{Action: actionAllow, Rule: "read", Counts: []string{"count-kms"}, Cause: causeRule}, decide(rules, argv, phasePlan, "dev", testNow))
	})

	t.Run("終端の前の count をすべて順に記録し、終端の後の count は記録しない", func(t *testing.T) {
		t.Parallel()

		rules := compiled(t,
			rule{ID: "count-1", Match: []string{"kms", "**"}, Action: actionCount, Reason: "r"},
			rule{ID: "count-2", Match: []string{"kms", "describe-key", "**"}, Action: actionCount, Reason: "r"},
			read,
			rule{ID: "count-3", Match: []string{"kms", "**"}, Action: actionCount, Reason: "r"},
		)
		assert.Equal(t, []string{"count-1", "count-2"}, decide(rules, argv, phasePlan, "dev", testNow).Counts)
	})

	for name, bad := range wantBuiltinArgv() {
		t.Run("組み込みの拒否（"+name+"）は、その argv に当たる allow より先に効く", func(t *testing.T) {
			t.Parallel()

			rules := compiled(t, rule{ID: "exact", Match: bad, Action: actionAllow, Reason: "r", Phase: phaseApply})
			require.True(t, matchElems(rules[0].elems, bad), "allow がその argv に当たる前提")
			assert.Equal(t, decision{Action: actionDeny, Cause: causeBuiltin}, decide(rules, bad, phaseApply, "dev", testNow))
		})
	}

	t.Run("上の deny が下の allow より先に効く", func(t *testing.T) {
		t.Parallel()

		rules := compiled(t, rule{ID: "deny-kms", Match: []string{"kms", "**"}, Action: actionDeny, Reason: "r"}, read)
		assert.Equal(t, decision{Action: actionDeny, Rule: "deny-kms", Cause: causeRule}, decide(rules, argv, phasePlan, "dev", testNow))
	})

	t.Run("approve は approve で決める", func(t *testing.T) {
		t.Parallel()

		rules := compiled(t, rule{ID: "del", Match: []string{"sns", "delete-topic", "--topic-arn", "*"}, Action: actionApprove, Reason: "r", Phase: phaseApply})
		d := decide(rules, []string{"sns", "delete-topic", "--topic-arn", "t"}, phaseApply, "dev", testNow)
		assert.Equal(t, decision{Action: actionApprove, Rule: "del", Cause: causeRule}, d)
	})

	t.Run("どの終端にも当たらなければ既定の拒否で、通った count は残す", func(t *testing.T) {
		t.Parallel()

		rules := compiled(t, rule{ID: "count-kms", Match: []string{"kms", "**"}, Action: actionCount, Reason: "r"})
		assert.Equal(t, decision{Action: actionDeny, Counts: []string{"count-kms"}, Cause: causeDefault}, decide(rules, argv, phasePlan, "dev", testNow))
	})

	t.Run("ルールが無ければ既定の拒否", func(t *testing.T) {
		t.Parallel()

		assert.Equal(t, decision{Action: actionDeny, Cause: causeDefault}, decide(nil, argv, phasePlan, "dev", testNow))
	})

	t.Run("phase: plan だけで許した読み取りは、plan で許され apply で拒まれる", func(t *testing.T) {
		t.Parallel()

		rules := compiled(t, read)
		assert.Equal(t, actionAllow, decide(rules, argv, phasePlan, "dev", testNow).Action)
		assert.Equal(t, decision{Action: actionDeny, Cause: causeDefault}, decide(rules, argv, phaseApply, "dev", testNow))
	})

	t.Run("phase: apply だけで許した読み取りは、apply で許され plan で拒まれる", func(t *testing.T) {
		t.Parallel()

		rules := compiled(t, readApply)
		assert.Equal(t, actionAllow, decide(rules, argv, phaseApply, "dev", testNow).Action)
		assert.Equal(t, decision{Action: actionDeny, Cause: causeDefault}, decide(rules, argv, phasePlan, "dev", testNow))
	})

	t.Run("plan の段で書き込みの操作を許すルールに当たっても拒む", func(t *testing.T) {
		t.Parallel()

		rules := compiled(t, rule{ID: "del", Match: []string{"sns", "delete-topic", "--topic-arn", "*"}, Action: actionAllow, Reason: "r"})
		d := decide(rules, []string{"sns", "delete-topic", "--topic-arn", "t"}, phasePlan, "dev", testNow)
		assert.Equal(t, decision{Action: actionDeny, Rule: "del", Cause: causePlanWrite}, d)
	})

	t.Run("plan の段で一覧に無い操作を許すルールに当たっても拒む", func(t *testing.T) {
		t.Parallel()

		rules := compiled(t, rule{ID: "get", Match: []string{"ssm", "get-parameter", "--name", "*"}, Action: actionAllow, Reason: "r"})
		d := decide(rules, []string{"ssm", "get-parameter", "--name", "n"}, phasePlan, "dev", testNow)
		assert.Equal(t, causePlanWrite, d.Cause)
		assert.Equal(t, actionDeny, d.Action)
	})

	t.Run("env と expires の外のルールは飛ばす", func(t *testing.T) {
		t.Parallel()

		rules := compiled(t,
			rule{ID: "deny-prd", Match: []string{"kms", "**"}, Action: actionDeny, Reason: "r", Env: []string{"prd"}},
			rule{ID: "deny-old", Match: []string{"kms", "**"}, Action: actionDeny, Reason: "r", Expires: "2026-12-15T00:00:00Z"},
			read,
		)
		assert.Equal(t, "read", decide(rules, argv, phasePlan, "dev", testNow).Rule)
		assert.Equal(t, "deny-prd", decide(rules, argv, phasePlan, "prd", testNow).Rule)
	})

	for name, bad := range map[string][]string{
		"引数の外への道":    {"kms", "describe-key", "--key-id", "k", "--profile", "p"},
		"値の file://": {"kms", "describe-key", "--key-id", "file://k"},
		"任意の実行の操作":   {"ssm", "send-command", "--key-id", "k"},
	} {
		t.Run("組み込みの拒否（"+name+"）は、すべてに当たる allow より先に効く", func(t *testing.T) {
			t.Parallel()

			rules := compiled(t,
				rule{ID: "everything", Match: []string{"*", "*", "*", "*", "*", "*"}, Action: actionAllow, Reason: "r", Phase: phaseApply},
				rule{ID: "everything-4", Match: []string{"*", "*", "*", "*"}, Action: actionAllow, Reason: "r", Phase: phaseApply},
			)
			require.True(t, matchElems(rules[0].elems, bad) || matchElems(rules[1].elems, bad), "allow がその argv に当たる前提")
			assert.Equal(t, decision{Action: actionDeny, Cause: causeBuiltin}, decide(rules, bad, phaseApply, "dev", testNow))
		})
	}
}
