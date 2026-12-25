package main

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func Test_diffChangedRule(t *testing.T) {
	t.Parallel()

	pr := func(count float64, extra bool) map[string]any {
		return map[string]any{"type": "pull_request", "parameters": map[string]any{approvalCountKey: count, "x": extra}}
	}

	t.Run("pull_request でないルールは、ほかの差分だけを返す", func(t *testing.T) {
		t.Parallel()
		findings, exceptions := diffChangedRule("deletion", map[string]any{"a": 1.0}, map[string]any{"a": 2.0})
		assert.Equal(t, []string{"ルール deletion が宣言と異なります"}, findings)
		assert.Nil(t, exceptions)
	})

	t.Run("pull_request の承認者数だけが少なければ、例外だけを返す", func(t *testing.T) {
		t.Parallel()
		findings, exceptions := diffChangedRule("pull_request", pr(1, true), pr(0, true))
		assert.Nil(t, findings)
		assert.Equal(t, []string{"ルール pull_request の required_approving_review_count が宣言と異なります"}, exceptions)
	})

	t.Run("pull_request の承認者数とほかの欄が違えば、両方を返す", func(t *testing.T) {
		t.Parallel()
		findings, exceptions := diffChangedRule("pull_request", pr(1, true), pr(0, false))
		assert.Equal(t, []string{"ルール pull_request が宣言と異なります"}, findings)
		assert.Len(t, exceptions, 1)
	})

	t.Run("pull_request の承認者数が多ければ、ほかの差分に数える", func(t *testing.T) {
		t.Parallel()
		findings, exceptions := diffChangedRule("pull_request", pr(1, true), pr(2, true))
		assert.Equal(t, []string{"ルール pull_request が宣言と異なります"}, findings)
		assert.Nil(t, exceptions)
	})
}

func Test_diffPatterns(t *testing.T) {
	t.Parallel()

	t.Run("足りないものを宣言の順に、余分なものを名前の昇順に足す", func(t *testing.T) {
		t.Parallel()
		var ed envDiff
		diffPatterns(&ed, []string{"z", "main", "a"}, map[string]int64{"main": 1, "y": 3, "b": 2})
		assert.Equal(t, []string{"z", "a"}, ed.AddPatterns)
		assert.Equal(t, []int64{2, 3}, ed.RemovePatterns)
		assert.Equal(t, []string{"パターン z がありません", "パターン a がありません", "宣言に無いパターン b があります", "宣言に無いパターン y があります"}, ed.Findings)
	})

	t.Run("過不足が無ければ何も足さない", func(t *testing.T) {
		t.Parallel()
		var ed envDiff
		diffPatterns(&ed, []string{"main"}, map[string]int64{"main": 1})
		assert.Equal(t, envDiff{}, ed)
	})
}

func Test_rulesetRequests(t *testing.T) {
	t.Parallel()

	want := desired{Rulesets: []desiredRuleset{{Name: "a", Body: map[string]any{"name": "a"}}, {Name: "b", Body: map[string]any{"name": "b"}}, {Name: "c"}}}

	t.Run("無いものは POST、ずれたものは PUT、差分の無いものは組まない", func(t *testing.T) {
		t.Parallel()
		d := diff{Rulesets: []rulesetDiff{{Name: "a", Missing: true}, {Name: "b", ID: 9, Exceptions: []string{"x"}}, {Name: "c", ID: 3}}}
		assert.Equal(t, []request{
			{Method: "POST", Path: "/repos/o/r/rulesets", Body: map[string]any{"name": "a"}},
			{Method: "PUT", Path: "/repos/o/r/rulesets/9", Body: map[string]any{"name": "b"}},
		}, rulesetRequests(d, want, "/repos/o/r"))
	})

	t.Run("差分が無ければ空", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, rulesetRequests(diff{}, want, "/repos/o/r"))
	})
}

func Test_envRequests(t *testing.T) {
	t.Parallel()

	t.Run("environment ごとに PUT、DELETE、POST の順で組む", func(t *testing.T) {
		t.Parallel()
		want := desired{Envs: []desiredEnv{{Name: "a b", Patterns: []string{"main"}}}}
		d := diff{Envs: []envDiff{{Name: "a b", Put: true, RemovePatterns: []int64{4}, AddPatterns: []string{"main"}}}}
		got := envRequests(d, want, "/repos/o/r")
		require.Len(t, got, 3)
		assert.Equal(t, envPutRequest("/repos/o/r/environments/a%20b", true, false, 0), got[0])
		assert.Equal(t, request{Method: "DELETE", Path: "/repos/o/r/environments/a%20b/deployment-branch-policies/4"}, got[1])
		assert.Equal(t, request{Method: "POST", Path: "/repos/o/r/environments/a%20b/deployment-branch-policies", Body: map[string]any{"name": "main", "type": "branch"}}, got[2])
	})

	t.Run("Put でなければ本体は書き換えない", func(t *testing.T) {
		t.Parallel()
		d := diff{Envs: []envDiff{{Name: "a", AddPatterns: []string{"main"}}}}
		got := envRequests(d, desired{}, "/repos/o/r")
		require.Len(t, got, 1)
		assert.Equal(t, "POST", got[0].Method)
	})
}

func Test_envPutRequest(t *testing.T) {
	t.Parallel()

	t.Run("custom で承認者を持つなら、policy と所有者の承認者を送る", func(t *testing.T) {
		t.Parallel()
		r := envPutRequest("/e", true, true, 42)
		assert.Equal(t, "PUT", r.Method)
		assert.Equal(t, "/e", r.Path)
		body, ok := r.Body.(map[string]any)
		require.True(t, ok)
		assert.Equal(t, &customOnly, body["deployment_branch_policy"])
		assert.Equal(t, []map[string]any{{"type": reviewerTypeUser, "id": int64(42)}}, body["reviewers"])
		assert.Equal(t, false, body["can_admins_bypass"])
		assert.Equal(t, 0, body["wait_timer"])
		assert.Equal(t, false, body["prevent_self_review"])
	})

	t.Run("policy も承認者も持たないなら、どちらも null で送る", func(t *testing.T) {
		t.Parallel()
		body, ok := envPutRequest("/e", false, false, 42).Body.(map[string]any)
		require.True(t, ok)
		assert.Nil(t, body["deployment_branch_policy"])
		assert.Nil(t, body["reviewers"])
		assert.Contains(t, body, "reviewers")
	})
}
