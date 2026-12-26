package main

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func Test_rulesetShapeProblems(t *testing.T) {
	t.Parallel()

	t.Run("要求を満たせば所見は無い", func(t *testing.T) {
		t.Parallel()
		decl := rulesetPolicyDecl{Name: "release", Target: "branch", Enforcement: "active", BypassActors: &[]any{}}
		decl.Conditions.RefName.Exclude = &[]string{}
		assert.Empty(t, rulesetShapeProblems(decl, "release"))
	})

	t.Run("満たさない欄を name・target・enforcement・exclude・bypass_actors の順に返す", func(t *testing.T) {
		t.Parallel()
		decl := rulesetPolicyDecl{Name: "x", Target: "tag", Enforcement: "evaluate"}
		decl.Conditions.RefName.Exclude = &[]string{"a"}
		assert.Equal(t, []string{
			`name が "release" ではありません`,
			`target が "branch" ではありません`,
			`enforcement が "active" ではありません`,
			"conditions.ref_name.exclude が空の配列ではありません",
			"bypass_actors が空の配列ではありません",
		}, rulesetShapeProblems(decl, "release"))
	})

	t.Run("bypass_actors が空でなければ所見を返す", func(t *testing.T) {
		t.Parallel()
		decl := rulesetPolicyDecl{Name: "release", Target: "branch", Enforcement: "active", BypassActors: &[]any{"x"}}
		decl.Conditions.RefName.Exclude = &[]string{}
		assert.Equal(t, []string{"bypass_actors が空の配列ではありません"}, rulesetShapeProblems(decl, "release"))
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

	const (
		create = "do_not_enforce_on_create"
		strict = "strict_required_status_checks_policy"
	)
	for name, c := range map[string]struct {
		role string
		rsc  map[string]any
		want []string
	}{
		"線が作成時に課さなければ所見は無い":         {roleLine, map[string]any{create: true, strict: false}, nil},
		"線の strict は見ない":            {roleLine, map[string]any{create: true, strict: true}, nil},
		"線が作成時も課せば所見を返す":            {roleLine, map[string]any{create: false}, []string{"required_status_checks の do_not_enforce_on_create が true ではありません"}},
		"線が作成時の扱いを省けば所見を返す":         {roleLine, map[string]any{}, []string{"required_status_checks の do_not_enforce_on_create が true ではありません"}},
		"デプロイブランチが作成時も課せば所見は無い":     {roleDeploy, map[string]any{create: false, strict: false}, nil},
		"デプロイブランチが作成時に課さなければ所見を返す":  {roleDeploy, map[string]any{create: true, strict: false}, []string{"required_status_checks の do_not_enforce_on_create が false ではありません"}},
		"デプロイブランチが strict なら所見を返す":  {roleDeploy, map[string]any{create: false, strict: true}, []string{"required_status_checks の strict_required_status_checks_policy が false ではありません"}},
		"デプロイブランチが2つとも省けば、2つの所見を返す": {roleDeploy, nil, []string{"required_status_checks の do_not_enforce_on_create が false ではありません", "required_status_checks の strict_required_status_checks_policy が false ではありません"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, c.want, statusCheckProblems(c.rsc, c.role))
		})
	}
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
