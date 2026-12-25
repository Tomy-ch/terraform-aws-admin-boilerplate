package main

import (
	"fmt"
	"io/fs"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"scripts/lib/ghactions"
)

// mergedPR は、merge 済みで merge commit が merge の、base が base の Pull Request。
func mergedPR(merge, base string) promotionPR {
	merged := true
	pr := promotionPR{State: "closed", Merged: &merged, MergeCommitSHA: &merge}
	pr.Base = &struct {
		Ref string `json:"ref"`
	}{Ref: base}
	return pr
}

// promotionAPI は、routes を返す GitHub の代役に向いた ghactions.API と、その代役を返します。
func promotionAPI(t *testing.T, routes map[string]fakeResponse) (ghactions.API, *fakeGitHub) {
	t.Helper()
	f, c := newFakeGitHub(t, routes)
	a, err := newPromotionAPI(c, repo)
	require.NoError(t, err)
	return a, f
}

func Test_mergeFirstParent(t *testing.T) {
	t.Parallel()

	merge, base, head := strings.Repeat("1", 40), strings.Repeat("2", 40), strings.Repeat("3", 40)
	commit := func(parents ...string) fakeResponse {
		rows := make([]string, 0, len(parents))
		for _, p := range parents {
			rows = append(rows, fmt.Sprintf(`{"sha": %q}`, p))
		}
		return ok(fmt.Sprintf(`{"sha": %q, "tree": {"sha": %q}, "parents": [%s]}`, merge, strings.Repeat("a", 40), strings.Join(rows, ", ")))
	}
	commitTarget := "GET /repos/o/r/git/commits/" + merge

	t.Run("第2親が head の merge なら第1親を返す", func(t *testing.T) {
		t.Parallel()
		a, _ := promotionAPI(t, map[string]fakeResponse{commitTarget: commit(base, head)})
		got, err := mergeFirstParent(a, mergedPR(merge, "admin"), "7", head)
		require.NoError(t, err)
		assert.Equal(t, base, got)
	})

	t.Run("merge されていなければ、commit を読まずに errPromotionPR", func(t *testing.T) {
		t.Parallel()
		a, f := promotionAPI(t, map[string]fakeResponse{})
		pr := mergedPR(merge, "admin")
		*pr.Merged = false
		_, err := mergeFirstParent(a, pr, "7", head)
		require.ErrorIs(t, err, errPromotionPR)
		assert.Zero(t, requestCount(f))
	})

	t.Run("merge commit が完全な SHA でなければ errPromotionPR", func(t *testing.T) {
		t.Parallel()
		a, _ := promotionAPI(t, map[string]fakeResponse{})
		_, err := mergeFirstParent(a, mergedPR("abc", "admin"), "7", head)
		require.ErrorIs(t, err, errPromotionPR)
	})

	for name, parents := range map[string][]string{
		"親が1つ":          {head},
		"第2親が head でない": {head, base},
	} {
		t.Run(name+"なら errPromotionPR", func(t *testing.T) {
			t.Parallel()
			a, _ := promotionAPI(t, map[string]fakeResponse{commitTarget: commit(parents...)})
			_, err := mergeFirstParent(a, mergedPR(merge, "admin"), "7", head)
			require.ErrorIs(t, err, errPromotionPR)
		})
	}

	t.Run("merge commit を読めなければ ghactions.ErrAPI", func(t *testing.T) {
		t.Parallel()
		a, _ := promotionAPI(t, map[string]fakeResponse{commitTarget: {status: http.StatusInternalServerError, body: "{}"}})
		_, err := mergeFirstParent(a, mergedPR(merge, "admin"), "7", head)
		require.ErrorIs(t, err, ghactions.ErrAPI)
	})
}

func Test_trustedExpectation(t *testing.T) {
	t.Parallel()

	t.Run("宛先のデプロイブランチと、required の context と、それを報告する workflow を導く", func(t *testing.T) {
		t.Parallel()
		base, contexts, expected, err := trustedExpectation(reporterRoot(t), mergedPR("", "admin"), "7")
		require.NoError(t, err)
		assert.Equal(t, "admin", base)
		assert.ElementsMatch(t, []string{"deploy-source-check-admin", "plan-admin-identity", "line-gate"}, contexts)
		assert.Equal(t, map[string]string{
			"deploy-source-check-admin": workflowsDir + "/deploy-gate-admin.yaml",
			"plan-admin-identity":       workflowsDir + "/deploy-gate-admin.yaml",
			"line-gate":                 workflowsDir + "/line-verify.yaml",
		}, expected)
	})

	t.Run("宛先がデプロイブランチでなければ errPromotionPR", func(t *testing.T) {
		t.Parallel()
		_, _, _, err := trustedExpectation(reporterRoot(t), mergedPR("", "release/v1"), "7")
		require.ErrorIs(t, err, errPromotionPR)
	})

	t.Run("宣言が無ければ、宣言の読み取りの誤りで失敗する", func(t *testing.T) {
		t.Parallel()
		_, _, _, err := trustedExpectation(t.TempDir(), mergedPR("", "admin"), "7")
		require.ErrorIs(t, err, fs.ErrNotExist)
		assert.Contains(t, err.Error(), branchesFile)
	})

	t.Run("報告する workflow を1つに決められなければ errNoReporter", func(t *testing.T) {
		t.Parallel()
		root := reporterRoot(t)
		writeFile(t, root, workflowsDir+"/pr-gate.yaml", prGateFixture+"  line-gate:\n    runs-on: x\n")
		_, _, _, err := trustedExpectation(root, mergedPR("", "admin"), "7")
		require.ErrorIs(t, err, errNoReporter)
	})
}

func Test_reporterFindings(t *testing.T) {
	t.Parallel()

	expected := map[string]string{"a": workflowsDir + "/a.yaml", "b": workflowsDir + "/b.yaml"}
	suites := map[string]fakeResponse{
		suiteTarget(100): ok(`{"total_count": 1, "workflow_runs": [{"id": 1, "check_suite_id": 100, "path": ".github/workflows/a.yaml"}]}`),
		suiteTarget(200): ok(`{"total_count": 1, "workflow_runs": [{"id": 2, "check_suite_id": 200, "path": ".github/workflows/x.yaml"}]}`),
	}

	t.Run("期待する workflow が報告していれば所見は無く、expected にない名前は数えない", func(t *testing.T) {
		t.Parallel()
		a, _ := promotionAPI(t, suites)
		runs := []ghactions.CheckRun{{ID: 1, Name: "a", AppID: githubActionsAppID, SuiteID: 100}, {ID: 9, Name: "z", AppID: 1, SuiteID: 900}}
		findings, counted, err := reporterFindings(a, runs, []string{"a"}, expected)
		require.NoError(t, err)
		assert.Empty(t, findings)
		assert.Equal(t, 1, counted)
	})

	t.Run("ほかの app、ほかの workflow、check run の無い context を所見にする", func(t *testing.T) {
		t.Parallel()
		a, _ := promotionAPI(t, suites)
		runs := []ghactions.CheckRun{{ID: 1, Name: "a", AppID: 999, SuiteID: 100}, {ID: 2, Name: "a", AppID: githubActionsAppID, SuiteID: 200}}
		findings, counted, err := reporterFindings(a, runs, []string{"a", "b"}, expected)
		require.NoError(t, err)
		assert.Equal(t, []string{
			"check run 1（a）を app 999 が報告しています",
			"check run 2（a）を .github/workflows/x.yaml が報告しています（期待するのは .github/workflows/a.yaml）",
			"required の context b の check run が head にありません",
		}, findings)
		assert.Equal(t, 2, counted)
	})

	t.Run("check suite の workflow を読めなければ ghactions.ErrAPI", func(t *testing.T) {
		t.Parallel()
		a, _ := promotionAPI(t, map[string]fakeResponse{suiteTarget(100): {status: http.StatusInternalServerError, body: "{}"}})
		_, _, err := reporterFindings(a, []ghactions.CheckRun{{ID: 1, Name: "a", AppID: githubActionsAppID, SuiteID: 100}}, nil, expected)
		require.ErrorIs(t, err, ghactions.ErrAPI)
	})
}

func Test_suitePath(t *testing.T) {
	t.Parallel()

	t.Run("読んだ suite を覚え、同じ suite を二度問わない", func(t *testing.T) {
		t.Parallel()
		a, f := promotionAPI(t, map[string]fakeResponse{
			suiteTarget(100): ok(`{"total_count": 1, "workflow_runs": [{"id": 1, "check_suite_id": 100, "path": ".github/workflows/a.yaml"}]}`),
		})
		paths := map[int64]string{}
		for range 2 {
			got, err := suitePath(a, paths, 100)
			require.NoError(t, err)
			assert.Equal(t, ".github/workflows/a.yaml", got)
		}
		assert.Equal(t, 1, requestCount(f))
		assert.Equal(t, map[int64]string{100: ".github/workflows/a.yaml"}, paths)
	})

	t.Run("覚えた suite は問わずに返す", func(t *testing.T) {
		t.Parallel()
		a, f := promotionAPI(t, map[string]fakeResponse{})
		got, err := suitePath(a, map[int64]string{5: "x"}, 5)
		require.NoError(t, err)
		assert.Equal(t, "x", got)
		assert.Zero(t, requestCount(f))
	})

	t.Run("読めなければ ghactions.ErrAPI で、覚えない", func(t *testing.T) {
		t.Parallel()
		a, _ := promotionAPI(t, map[string]fakeResponse{})
		paths := map[int64]string{}
		_, err := suitePath(a, paths, 100)
		require.ErrorIs(t, err, ghactions.ErrAPI)
		assert.Empty(t, paths)
	})
}
