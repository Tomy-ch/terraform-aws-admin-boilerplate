package main

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func Test_fetchRepositoryRulesets(t *testing.T) {
	t.Parallel()

	t.Run("すべてのページを読み、source_type が Repository のものだけを一覧の順で返す", func(t *testing.T) {
		t.Parallel()
		var page1 strings.Builder
		page1.WriteString(`[{"id": 1, "name": "a", "source_type": "Organization"}`)
		for i := 0; i < perPage-1; i++ {
			page1.WriteString(`, {"id": 2, "name": "b", "source_type": "Repository"}`)
		}
		page1.WriteString("]")
		_, c := newFakeGitHub(t, map[string]fakeResponse{
			rulesetListPath(1): ok(page1.String()),
			rulesetListPath(2): ok(`[{"id": 3, "name": "c", "source_type": "Repository"}]`),
		})
		refs, err := fetchRepositoryRulesets(context.Background(), c, repo)
		require.NoError(t, err)
		require.Len(t, refs, perPage)
		assert.Equal(t, rulesetRef{ID: 2, Name: "b"}, refs[0])
		assert.Equal(t, rulesetRef{ID: 3, Name: "c"}, refs[perPage-1])
	})

	t.Run("source_type が無い要素があれば errUnexpectedResponse を返す", func(t *testing.T) {
		t.Parallel()
		_, c := newFakeGitHub(t, map[string]fakeResponse{rulesetListPath(1): ok(`[{"id": 1, "name": "a"}]`)})
		_, err := fetchRepositoryRulesets(context.Background(), c, repo)
		require.ErrorIs(t, err, errUnexpectedResponse)
	})

	t.Run("一覧を読めなければ errHTTP を返す", func(t *testing.T) {
		t.Parallel()
		_, c := newFakeGitHub(t, map[string]fakeResponse{})
		_, err := fetchRepositoryRulesets(context.Background(), c, repo)
		require.ErrorIs(t, err, errHTTP)
	})
}

func Test_fetchRulesetBodies(t *testing.T) {
	t.Parallel()

	t.Run("ID を持つ名前の本体だけを読む", func(t *testing.T) {
		t.Parallel()
		_, c := newFakeGitHub(t, map[string]fakeResponse{"GET /repos/o/r/rulesets/5": ok(`{"name": "a"}`)})
		got, err := fetchRulesetBodies(context.Background(), c, repo, []string{"a", "b"}, map[string][]int64{"a": {5}})
		require.NoError(t, err)
		assert.Equal(t, map[string]liveRuleset{"a": {ID: 5, Body: map[string]any{"name": "a"}}}, got)
	})

	t.Run("ID が2件以上ある名前があれば、本体を読まずに errAmbiguousRuleset を返す", func(t *testing.T) {
		t.Parallel()
		f, c := newFakeGitHub(t, map[string]fakeResponse{})
		_, err := fetchRulesetBodies(context.Background(), c, repo, []string{"a", "b"}, map[string][]int64{"a": {5}, "b": {6, 7}})
		require.ErrorIs(t, err, errAmbiguousRuleset)
		assert.Zero(t, requestCount(f))
	})

	t.Run("本体が空なら errUnexpectedResponse を返す", func(t *testing.T) {
		t.Parallel()
		_, c := newFakeGitHub(t, map[string]fakeResponse{"GET /repos/o/r/rulesets/5": ok(`{}`)})
		_, err := fetchRulesetBodies(context.Background(), c, repo, []string{"a"}, map[string][]int64{"a": {5}})
		require.ErrorIs(t, err, errUnexpectedResponse)
	})
}

func Test_toLiveEnv(t *testing.T) {
	t.Parallel()

	t.Run("custom の policy なら、パターンの一覧を読む", func(t *testing.T) {
		t.Parallel()
		_, c := newFakeGitHub(t, map[string]fakeResponse{
			policyPath("a", 1): ok(`{"total_count": 1, "branch_policies": [{"id": 5, "name": "main", "type": "branch"}]}`),
		})
		le, err := toLiveEnv(context.Background(), c, repo, apiEnvironment{Name: "a", Policy: &customOnly, ProtectionRules: &[]apiProtectionRule{}})
		require.NoError(t, err)
		assert.Equal(t, map[string]int64{"main": 5}, le.Patterns)
		assert.False(t, le.RulesMissing)
	})

	t.Run("policy が無ければ一覧を問わず、protection_rules が無いことを持つ", func(t *testing.T) {
		t.Parallel()
		f, c := newFakeGitHub(t, map[string]fakeResponse{})
		le, err := toLiveEnv(context.Background(), c, repo, apiEnvironment{Name: "a"})
		require.NoError(t, err)
		assert.Equal(t, liveEnv{RulesMissing: true}, le)
		assert.Zero(t, requestCount(f))
	})

	t.Run("パターンの一覧を読めなければ誤りを返す", func(t *testing.T) {
		t.Parallel()
		_, c := newFakeGitHub(t, map[string]fakeResponse{})
		_, err := toLiveEnv(context.Background(), c, repo, apiEnvironment{Name: "a", Policy: &customOnly})
		require.ErrorIs(t, err, errHTTP)
	})
}

func Test_applyProtectionRules(t *testing.T) {
	t.Parallel()

	off := boolPtr(false)

	t.Run("承認者と待機時間の規則を写し、ほかの type は読まない", func(t *testing.T) {
		t.Parallel()
		var le liveEnv
		applyProtectionRules(&le, []apiProtectionRule{
			{Type: "required_reviewers", Reviewers: &[]apiReviewer{{Type: reviewerTypeUser}}, PreventSelfReview: off},
			{Type: "wait_timer", WaitTimer: 3},
			{Type: "branch_policy", WaitTimer: 9},
		})
		assert.Equal(t, liveEnv{ReviewerRule: true, Reviewers: []liveReviewer{{Type: reviewerTypeUser}}, PreventSelfReview: off, WaitTimer: 3}, le)
	})

	t.Run("承認者の規則に reviewers が無ければ、承認者を読めないことを持つ", func(t *testing.T) {
		t.Parallel()
		var le liveEnv
		applyProtectionRules(&le, []apiProtectionRule{{Type: "required_reviewers", PreventSelfReview: off}})
		assert.Equal(t, liveEnv{ReviewerRule: true, ReviewersMissing: true, PreventSelfReview: off}, le)
	})
}

func Test_liveReviewers(t *testing.T) {
	t.Parallel()

	t.Run("type と reviewer.id を写し、reviewer が無い要素は ID をゼロ値で持つ", func(t *testing.T) {
		t.Parallel()
		in := []apiReviewer{{Type: reviewerTypeUser}, {Type: "Team"}}
		in[1].Reviewer = &struct {
			ID int64 `json:"id"`
		}{ID: 7}
		assert.Equal(t, []liveReviewer{{Type: reviewerTypeUser}, {Type: "Team", ID: 7}}, liveReviewers(in))
	})

	t.Run("空なら空を返す", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, liveReviewers(nil))
	})
}
