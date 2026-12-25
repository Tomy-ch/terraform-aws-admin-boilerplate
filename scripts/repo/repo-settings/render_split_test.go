package main

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func Test_rulesetShapeProblems(t *testing.T) {
	t.Parallel()

	t.Run("要求を満たせば所見は無い", func(t *testing.T) {
		t.Parallel()
		decl := rulesetPolicyDecl{Name: "common", Target: "branch", Enforcement: "active", BypassActors: &[]any{}}
		assert.Empty(t, rulesetShapeProblems(decl, "common"))
	})

	t.Run("満たさない欄を name・target・enforcement・exclude・bypass_actors の順に返す", func(t *testing.T) {
		t.Parallel()
		decl := rulesetPolicyDecl{Name: "x", Target: "tag", Enforcement: "evaluate"}
		decl.Conditions.RefName.Exclude = []string{"a"}
		assert.Equal(t, []string{
			`name が "common" ではありません`,
			`target が "branch" ではありません`,
			`enforcement が "active" ではありません`,
			"conditions.ref_name.exclude が空ではありません",
			"bypass_actors が空の配列ではありません",
		}, rulesetShapeProblems(decl, "common"))
	})

	t.Run("bypass_actors が空でなければ所見を返す", func(t *testing.T) {
		t.Parallel()
		decl := rulesetPolicyDecl{Name: "common", Target: "branch", Enforcement: "active", BypassActors: &[]any{"x"}}
		assert.Equal(t, []string{"bypass_actors が空の配列ではありません"}, rulesetShapeProblems(decl, "common"))
	})
}

func Test_rulesetRulesByType(t *testing.T) {
	t.Parallel()

	t.Run("type から後の parameters を引き、重なった type の所見を返す", func(t *testing.T) {
		t.Parallel()
		rules, problems := rulesetRulesByType([]rulesetRule{
			{Type: "deletion"},
			{Type: "pull_request", Parameters: map[string]any{"a": 1.0}},
			{Type: "pull_request", Parameters: map[string]any{"a": 2.0}},
		})
		assert.Equal(t, map[string]map[string]any{"deletion": nil, "pull_request": {"a": 2.0}}, rules)
		assert.Equal(t, []string{"ルール pull_request が2件以上あります"}, problems)
	})

	t.Run("重なりが無ければ所見は無い", func(t *testing.T) {
		t.Parallel()
		_, problems := rulesetRulesByType([]rulesetRule{{Type: "deletion"}})
		assert.Empty(t, problems)
	})
}

func Test_statusCheckProblems(t *testing.T) {
	t.Parallel()

	t.Run("required_status_checks のルールが無ければ所見は無い", func(t *testing.T) {
		t.Parallel()
		assert.Nil(t, statusCheckProblems(map[string]map[string]any{"deletion": nil}))
	})

	t.Run("context が1件も無ければ所見を返す", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, []string{"required_status_checks の context が1件もありません"}, statusCheckProblems(map[string]map[string]any{"required_status_checks": {}}))
	})

	t.Run("報告元を GitHub Actions に限らない context を返す", func(t *testing.T) {
		t.Parallel()
		rules := map[string]map[string]any{"required_status_checks": {"required_status_checks": []any{
			map[string]any{"context": "a", "integration_id": float64(githubActionsAppID)},
			map[string]any{"context": "b"},
		}}}
		assert.Equal(t, []string{"required の context b の integration_id が GitHub Actions（15368）ではありません"}, statusCheckProblems(rules))
	})
}

func Test_pullRequestProblems(t *testing.T) {
	t.Parallel()

	t.Run("要求を満たせば所見は無い", func(t *testing.T) {
		t.Parallel()
		pr := map[string]any{
			"required_review_thread_resolution": true,
			"require_code_owner_review":         true,
			"allowed_merge_methods":             []any{"merge"},
			"required_approving_review_count":   1.0,
		}
		assert.Empty(t, pullRequestProblems(pr))
	})

	t.Run("満たさない欄をすべて返す", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, []string{
			"pull_request の required_review_thread_resolution が true ではありません",
			"pull_request の require_code_owner_review が true ではありません",
			`pull_request の allowed_merge_methods が ["merge"] ではありません`,
			"pull_request の required_approving_review_count が1以上の整数ではありません",
		}, pullRequestProblems(map[string]any{}))
	})

	for name, n := range map[string]any{"0": 0.0, "小数": 1.5, "数でない": "1"} {
		t.Run("承認者数が"+name+"なら所見を返す", func(t *testing.T) {
			t.Parallel()
			pr := map[string]any{
				"required_review_thread_resolution": true,
				"require_code_owner_review":         true,
				"allowed_merge_methods":             []any{"merge"},
				"required_approving_review_count":   n,
			}
			assert.Equal(t, []string{"pull_request の required_approving_review_count が1以上の整数ではありません"}, pullRequestProblems(pr))
		})
	}
}
