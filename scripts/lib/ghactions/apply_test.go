package ghactions

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var testJobs = []string{"apply-x-identity", "apply-x-workload"}

func TestLatestApply(t *testing.T) {
	t.Parallel()

	world := func(t *testing.T, status string, jobs map[string]string) *paged {
		t.Helper()
		return &paged{pages: map[string]string{
			applyURL("develop", shaA): applyRunJSON(t, 500, 2, "develop", shaA, status),
			jobsURL(500, 2):           jobsJSON(t, 2, jobs),
		}}
	}

	t.Run("最新の attempt の番号と、完了・成功を返す", func(t *testing.T) {
		t.Parallel()
		at, err := LatestApply(API{G: world(t, "completed", map[string]string{"apply-x-identity": "success", "apply-x-workload": "success"}), Base: testBase}, testWorkflow, "develop", shaA, testJobs)
		require.NoError(t, err)
		assert.Equal(t, Apply{RunID: 500, Attempt: 2, HeadSHA: shaA, Completed: true, Successful: true}, at)
	})

	t.Run("求めた job の片方が success でなければ、完了でも成功でない", func(t *testing.T) {
		t.Parallel()
		at, err := LatestApply(API{G: world(t, "completed", map[string]string{"apply-x-identity": "success", "apply-x-workload": "failure"}), Base: testBase}, testWorkflow, "develop", shaA, testJobs)
		require.NoError(t, err)
		assert.True(t, at.Completed)
		assert.False(t, at.Successful)
	})

	t.Run("求めた job が無ければ成功でない", func(t *testing.T) {
		t.Parallel()
		at, err := LatestApply(API{G: world(t, "completed", map[string]string{"apply-x-identity": "success"}), Base: testBase}, testWorkflow, "develop", shaA, testJobs)
		require.NoError(t, err)
		assert.False(t, at.Successful)
	})

	t.Run("実行中なら完了でなく、job を読まない", func(t *testing.T) {
		t.Parallel()
		g := world(t, "in_progress", nil)
		at, err := LatestApply(API{G: g, Base: testBase}, testWorkflow, "develop", shaA, testJobs)
		require.NoError(t, err)
		assert.False(t, at.Completed)
		assert.Equal(t, 2, at.Attempt)
		assert.Zero(t, countOf(g.calls, jobsURL(500, 2)))
	})

	t.Run("run が0件なら ErrNoApply", func(t *testing.T) {
		t.Parallel()
		g := &paged{pages: map[string]string{applyURL("develop", shaA): `{"total_count": 0, "workflow_runs": []}`}}
		_, err := LatestApply(API{G: g, Base: testBase}, testWorkflow, "develop", shaA, testJobs)
		require.ErrorIs(t, err, ErrNoApply)
	})

	t.Run("run が2件なら ErrManyApplies", func(t *testing.T) {
		t.Parallel()
		body := `{"total_count": 2, "workflow_runs": [` +
			`{"id": 1, "run_attempt": 1, "head_sha": "` + shaA + `", "head_branch": "develop", "event": "push", "path": ".github/workflows/` + testWorkflow + `", "status": "completed"},` +
			`{"id": 2, "run_attempt": 1, "head_sha": "` + shaA + `", "head_branch": "develop", "event": "push", "path": ".github/workflows/` + testWorkflow + `", "status": "completed"}]}`
		g := &paged{pages: map[string]string{applyURL("develop", shaA): body}}
		_, err := LatestApply(API{G: g, Base: testBase}, testWorkflow, "develop", shaA, testJobs)
		require.ErrorIs(t, err, ErrManyApplies)
	})

	for name, c := range map[string]struct{ branch, sha, event string }{
		"別の head の run":    {branch: "develop", sha: shaB, event: "push"},
		"別のブランチの run":      {branch: "staging", sha: shaA, event: "push"},
		"push 以外で起動した run": {branch: "develop", sha: shaA, event: "workflow_dispatch"},
	} {
		t.Run(name+"は、両 job が成功でも読めない誤りにし、job を読まない", func(t *testing.T) {
			t.Parallel()
			g := &paged{pages: map[string]string{
				applyURL("develop", shaA): applyRunEventJSON(t, 500, 1, c.branch, c.sha, c.event, "completed"),
				jobsURL(500, 1):           jobsJSON(t, 1, map[string]string{"apply-x-identity": "success", "apply-x-workload": "success"}),
			}}
			_, err := LatestApply(API{G: g, Base: testBase}, testWorkflow, "develop", shaA, testJobs)
			require.ErrorIs(t, err, ErrAPI)
			assert.Zero(t, countOf(g.calls, jobsURL(500, 1)))
		})
	}

	for name, jobs := range map[string]map[string]string{
		"identity が失敗し workload だけ成功": {"apply-x-identity": "failure", "apply-x-workload": "success"},
		"identity が欠けて workload だけ成功": {"apply-x-workload": "success"},
		"identity が成功し workload が欠ける": {"apply-x-identity": "success"},
	} {
		t.Run(name+"なら成功でない", func(t *testing.T) {
			t.Parallel()
			at, err := LatestApply(API{G: world(t, "completed", jobs), Base: testBase}, testWorkflow, "develop", shaA, testJobs)
			require.NoError(t, err)
			assert.True(t, at.Completed)
			assert.False(t, at.Successful)
		})
	}

	t.Run("指定の push・branch・head で run の一覧を、指定の run と attempt で job を読む", func(t *testing.T) {
		t.Parallel()
		g := world(t, "completed", map[string]string{"apply-x-identity": "success", "apply-x-workload": "success"})
		_, err := LatestApply(API{G: g, Base: testBase}, testWorkflow, "develop", shaA, testJobs)
		require.NoError(t, err)
		assert.Equal(t, []string{applyURL("develop", shaA), jobsURL(500, 2), jobsURL(500, 2)}, g.calls)
	})

	t.Run("求める job が空なら読めない", func(t *testing.T) {
		t.Parallel()
		_, err := LatestApply(API{G: world(t, "completed", nil), Base: testBase}, testWorkflow, "develop", shaA, nil)
		require.ErrorIs(t, err, ErrAPI)
	})
}

func TestJobSucceeded(t *testing.T) {
	t.Parallel()

	t.Run("名前の job がちょうど1つ success なら真", func(t *testing.T) {
		t.Parallel()
		ok, err := JobSucceeded(API{G: &fixed{body: jobsJSON(t, 1, map[string]string{"x": "success", "y": "failure"})}, Base: testBase}, 500, 1, "x")
		require.NoError(t, err)
		assert.True(t, ok)
	})

	t.Run("正当な空の一覧なら偽", func(t *testing.T) {
		t.Parallel()
		ok, err := JobSucceeded(API{G: &fixed{body: `{"total_count": 0, "jobs": []}`}, Base: testBase}, 500, 1, "x")
		require.NoError(t, err)
		assert.False(t, ok)
	})

	t.Run("名前の job が無ければ偽", func(t *testing.T) {
		t.Parallel()
		ok, err := JobSucceeded(API{G: &fixed{body: jobsJSON(t, 1, map[string]string{"y": "success"})}, Base: testBase}, 500, 1, "x")
		require.NoError(t, err)
		assert.False(t, ok)
	})

	t.Run("名前の job が skipped なら偽", func(t *testing.T) {
		t.Parallel()
		ok, err := JobSucceeded(API{G: &fixed{body: jobsJSON(t, 1, map[string]string{"x": "skipped"})}, Base: testBase}, 500, 1, "x")
		require.NoError(t, err)
		assert.False(t, ok)
	})

	for name, body := range map[string]string{
		"jobs が null":               `{"total_count": 0, "jobs": null}`,
		"jobs が無い":                  `{"total_count": 0}`,
		"total_count が無い":           `{"jobs": []}`,
		"件数が total_count と違う":       `{"total_count": 2, "jobs": [{"name": "x", "status": "completed", "conclusion": "success", "run_attempt": 1}]}`,
		"完了した job の conclusion が無い": `{"total_count": 1, "jobs": [{"name": "x", "status": "completed", "run_attempt": 1}]}`,
		"job の run_attempt が無い":     `{"total_count": 1, "jobs": [{"name": "x", "status": "completed", "conclusion": "success"}]}`,
		"job の name が無い":            `{"total_count": 1, "jobs": [{"status": "completed", "conclusion": "success", "run_attempt": 1}]}`,
		"job の status が無い":          `{"total_count": 1, "jobs": [{"name": "x", "conclusion": "success", "run_attempt": 1}]}`,
		"同じ名前の job が2つ":             `{"total_count": 2, "jobs": [{"name": "x", "status": "completed", "conclusion": "success", "run_attempt": 1}, {"name": "x", "status": "completed", "conclusion": "failure", "run_attempt": 1}]}`,
		"対象の job の attempt が問いと違う":  `{"total_count": 1, "jobs": [{"name": "x", "status": "completed", "conclusion": "success", "run_attempt": 2}]}`,
	} {
		t.Run(name+"なら読めない誤り", func(t *testing.T) {
			t.Parallel()
			_, err := JobSucceeded(API{G: &fixed{body: body}, Base: testBase}, 500, 1, "x")
			require.ErrorIs(t, err, ErrAPI)
		})
	}

	t.Run("次の頁があれば読めない誤り", func(t *testing.T) {
		t.Parallel()
		_, err := JobSucceeded(API{G: &fixed{body: `{"total_count": 0, "jobs": []}`, next: "https://x/2"}, Base: testBase}, 500, 1, "x")
		require.ErrorIs(t, err, ErrAPI)
	})
}
