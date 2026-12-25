package ghactions

import (
	"fmt"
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

func Test_latestRun(t *testing.T) {
	t.Parallel()

	t.Run("唯一の run を返す", func(t *testing.T) {
		t.Parallel()
		g := &paged{pages: map[string]string{applyURL("develop", shaA): applyRunJSON(t, 500, 3, "develop", shaA, "queued")}}
		r, err := latestRun(API{G: g, Base: testBase}, testWorkflow, "develop", shaA)
		require.NoError(t, err)
		assert.Equal(t, int64(500), r.ID)
		assert.Equal(t, 3, r.RunAttempt)
		assert.Equal(t, "queued", r.Status)
	})

	t.Run("0件は ErrNoApply、2件は ErrManyApplies、問いと合わない記録は ErrAPI", func(t *testing.T) {
		t.Parallel()
		zero := &paged{pages: map[string]string{applyURL("develop", shaA): `{"total_count": 0, "workflow_runs": []}`}}
		_, err := latestRun(API{G: zero, Base: testBase}, testWorkflow, "develop", shaA)
		require.ErrorIs(t, err, ErrNoApply)

		row := func(id int) string {
			return fmt.Sprintf(`{"id": %d, "run_attempt": 1, "head_sha": "%s", "head_branch": "develop", "event": "push", "path": ".github/workflows/%s", "status": "completed"}`, id, shaA, testWorkflow)
		}
		two := &paged{pages: map[string]string{applyURL("develop", shaA): `{"total_count": 2, "workflow_runs": [` + row(1) + `,` + row(2) + `]}`}}
		_, err = latestRun(API{G: two, Base: testBase}, testWorkflow, "develop", shaA)
		require.ErrorIs(t, err, ErrManyApplies)

		other := &paged{pages: map[string]string{applyURL("develop", shaA): applyRunJSON(t, 500, 1, "develop", shaB, "completed")}}
		_, err = latestRun(API{G: other, Base: testBase}, testWorkflow, "develop", shaA)
		require.ErrorIs(t, err, ErrAPI)
	})
}

func TestLatestApplyJobs(t *testing.T) {
	t.Parallel()

	t.Run("完了した attempt の job の一覧を1回だけ読み、名前ごとの結果を返す", func(t *testing.T) {
		t.Parallel()
		g := &paged{pages: map[string]string{
			applyURL("develop", shaA): applyRunJSON(t, 500, 2, "develop", shaA, "completed"),
			jobsURL(500, 2):           jobsJSON(t, 2, map[string]string{"apply-x-identity": "success", "apply-x-workload": "failure"}),
		}}
		got, err := LatestApplyJobs(API{G: g, Base: testBase}, testWorkflow, "develop", shaA, testJobs)
		require.NoError(t, err)
		assert.Equal(t, ApplyJobs{RunID: 500, Attempt: 2, HeadSHA: shaA, Status: "completed",
			Jobs: map[string]string{"apply-x-identity": JobSuccess, "apply-x-workload": JobNotSuccess}}, got)
		assert.Equal(t, 1, countOf(g.calls, jobsURL(500, 2)))
	})

	t.Run("未完了なら job を読まず、status を返す", func(t *testing.T) {
		t.Parallel()
		g := &paged{pages: map[string]string{applyURL("develop", shaA): applyRunJSON(t, 500, 2, "develop", shaA, "in_progress")}}
		got, err := LatestApplyJobs(API{G: g, Base: testBase}, testWorkflow, "develop", shaA, testJobs)
		require.NoError(t, err)
		assert.Equal(t, "in_progress", got.Status)
		assert.Nil(t, got.Jobs)
		assert.Zero(t, countOf(g.calls, jobsURL(500, 2)))
	})

	t.Run("求めた job が一覧に無ければ absent", func(t *testing.T) {
		t.Parallel()
		g := &paged{pages: map[string]string{
			applyURL("develop", shaA): applyRunJSON(t, 500, 1, "develop", shaA, "completed"),
			jobsURL(500, 1):           jobsJSON(t, 1, map[string]string{"other": "success"}),
		}}
		got, err := LatestApplyJobs(API{G: g, Base: testBase}, testWorkflow, "develop", shaA, testJobs)
		require.NoError(t, err)
		assert.Equal(t, map[string]string{"apply-x-identity": JobAbsent, "apply-x-workload": JobAbsent}, got.Jobs)
	})

	t.Run("run が0件・2件なら、それぞれの誤り", func(t *testing.T) {
		t.Parallel()
		g := &paged{pages: map[string]string{applyURL("develop", shaA): `{"total_count": 0, "workflow_runs": []}`}}
		_, err := LatestApplyJobs(API{G: g, Base: testBase}, testWorkflow, "develop", shaA, testJobs)
		require.ErrorIs(t, err, ErrNoApply)
	})

	t.Run("job の一覧を読めなければ読めない誤り", func(t *testing.T) {
		t.Parallel()
		g := &paged{pages: map[string]string{
			applyURL("develop", shaA): applyRunJSON(t, 500, 1, "develop", shaA, "completed"),
			jobsURL(500, 1):           `{"total_count": 1, "jobs": []}`,
		}}
		_, err := LatestApplyJobs(API{G: g, Base: testBase}, testWorkflow, "develop", shaA, testJobs)
		require.ErrorIs(t, err, ErrAPI)
	})

	t.Run("求める job が空なら読めない", func(t *testing.T) {
		t.Parallel()
		g := &paged{}
		_, err := LatestApplyJobs(API{G: g, Base: testBase}, testWorkflow, "develop", shaA, nil)
		require.ErrorIs(t, err, ErrAPI)
		assert.Empty(t, g.calls, "REST を読まない")
	})
}

func TestAttemptJobs(t *testing.T) {
	t.Parallel()

	t.Run("success・読めた不成功・不在を名前ごとに分ける", func(t *testing.T) {
		t.Parallel()
		body := `{"total_count": 6, "jobs": [` +
			`{"name": "s", "status": "completed", "conclusion": "success", "run_attempt": 1},` +
			`{"name": "f", "status": "completed", "conclusion": "failure", "run_attempt": 1},` +
			`{"name": "c", "status": "completed", "conclusion": "cancelled", "run_attempt": 1},` +
			`{"name": "k", "status": "completed", "conclusion": "skipped", "run_attempt": 1},` +
			`{"name": "t", "status": "completed", "conclusion": "timed_out", "run_attempt": 1},` +
			`{"name": "r", "status": "completed", "conclusion": "action_required", "run_attempt": 1}]}`
		got, err := AttemptJobs(API{G: &fixed{body: body}, Base: testBase}, 500, 1, []string{"s", "f", "c", "k", "t", "r", "a"})
		require.NoError(t, err)
		assert.Equal(t, map[string]string{"s": JobSuccess, "f": JobNotSuccess, "c": JobNotSuccess, "k": JobNotSuccess, "t": JobNotSuccess, "r": JobNotSuccess, "a": JobAbsent}, got)
	})

	for name, job := range map[string]string{
		"完了していない job":              `{"name": "x", "status": "in_progress", "run_attempt": 1}`,
		"知らない conclusion":          `{"name": "x", "status": "completed", "conclusion": "neutral", "run_attempt": 1}`,
		"未完了なのに conclusion を持つ":    `{"name": "x", "status": "queued", "conclusion": "success", "run_attempt": 1}`,
		"未完了なのに失敗の conclusion を持つ": `{"name": "x", "status": "queued", "conclusion": "failure", "run_attempt": 1}`,
	} {
		t.Run("求めた job が"+name+"なら読めない誤り", func(t *testing.T) {
			t.Parallel()
			_, err := AttemptJobs(API{G: &fixed{body: `{"total_count": 1, "jobs": [` + job + `]}`}, Base: testBase}, 500, 1, []string{"x"})
			require.ErrorIs(t, err, ErrAPI)
		})
	}

	t.Run("求めない job の status と conclusion は問わない", func(t *testing.T) {
		t.Parallel()
		body := `{"total_count": 2, "jobs": [{"name": "x", "status": "completed", "conclusion": "success", "run_attempt": 1}, {"name": "y", "status": "in_progress", "run_attempt": 1}]}`
		got, err := AttemptJobs(API{G: &fixed{body: body}, Base: testBase}, 500, 1, []string{"x"})
		require.NoError(t, err)
		assert.Equal(t, map[string]string{"x": JobSuccess}, got)
	})

	t.Run("求めない名前の重複は見ない", func(t *testing.T) {
		t.Parallel()
		body := `{"total_count": 3, "jobs": [{"name": "x", "status": "completed", "conclusion": "success", "run_attempt": 1}, {"name": "y", "status": "completed", "conclusion": "success", "run_attempt": 1}, {"name": "y", "status": "completed", "conclusion": "success", "run_attempt": 1}]}`
		got, err := AttemptJobs(API{G: &fixed{body: body}, Base: testBase}, 500, 1, []string{"x"})
		require.NoError(t, err)
		assert.Equal(t, map[string]string{"x": JobSuccess}, got)
	})

	for name, body := range map[string]string{
		"件数が total_count と違う":      `{"total_count": 2, "jobs": [{"name": "x", "status": "completed", "conclusion": "success", "run_attempt": 1}]}`,
		"どれかの job の記録が欠けている":       `{"total_count": 1, "jobs": [{"name": "z", "status": "completed", "run_attempt": 1}]}`,
		"求めた名前の job が2つ":           `{"total_count": 2, "jobs": [{"name": "x", "status": "completed", "conclusion": "success", "run_attempt": 1}, {"name": "x", "status": "completed", "conclusion": "success", "run_attempt": 1}]}`,
		"求めた名前の job の attempt が違う": `{"total_count": 1, "jobs": [{"name": "x", "status": "completed", "conclusion": "success", "run_attempt": 2}]}`,
	} {
		t.Run(name+"なら読めない誤り", func(t *testing.T) {
			t.Parallel()
			_, err := AttemptJobs(API{G: &fixed{body: body}, Base: testBase}, 500, 1, []string{"x"})
			require.ErrorIs(t, err, ErrAPI)
		})
	}
}

func Test_attemptJobs(t *testing.T) {
	t.Parallel()

	body := `{"total_count": 1, "jobs": [{"name": "x", "status": "in_progress", "run_attempt": 1}]}`
	got, err := attemptJobs(API{G: &fixed{body: body}, Base: testBase}, 500, 1, []string{"x"}, false)
	require.NoError(t, err, "strict でなければ、success でないものを不成功に数える")
	assert.Equal(t, map[string]string{"x": JobNotSuccess}, got)
	_, err = attemptJobs(API{G: &fixed{body: body}, Base: testBase}, 500, 1, []string{"x"}, true)
	require.ErrorIs(t, err, ErrAPI)
}

func Test_jobRecorded(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		j    jobRow
		want bool
	}{
		"completed で conclusion を持てば真":      {jobRow{Name: "x", Status: "completed", Conclusion: "success", RunAttempt: 1}, true},
		"completed でなければ conclusion が無くても真": {jobRow{Name: "x", Status: "in_progress", RunAttempt: 1}, true},
		"名前が無ければ偽":                          {jobRow{Status: "in_progress", RunAttempt: 1}, false},
		"attempt が 0 なら偽":                   {jobRow{Name: "x", Status: "in_progress"}, false},
		"status が無ければ偽":                     {jobRow{Name: "x", RunAttempt: 1}, false},
		"completed で conclusion が無ければ偽":     {jobRow{Name: "x", Status: "completed", RunAttempt: 1}, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, c.want, jobRecorded(c.j))
		})
	}
}

func Test_jobState(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		j      jobRow
		strict bool
		want   string
	}{
		"completed の success は成功":         {jobRow{Name: "x", Status: "completed", Conclusion: "success", RunAttempt: 1}, true, JobSuccess},
		"completed の failure は不成功":        {jobRow{Name: "x", Status: "completed", Conclusion: "failure", RunAttempt: 1}, true, JobNotSuccess},
		"strict でなければ completed でなくても不成功": {jobRow{Name: "x", Status: "in_progress", RunAttempt: 1}, false, JobNotSuccess},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got, err := jobState("/p", c.j, 1, c.strict)
			require.NoError(t, err)
			assert.Equal(t, c.want, got)
		})
	}

	for name, c := range map[string]jobRow{
		"attempt が問いと違う":          {Name: "x", Status: "completed", Conclusion: "success", RunAttempt: 2},
		"strict で completed でない":  {Name: "x", Status: "in_progress", RunAttempt: 1},
		"strict で知らない conclusion": {Name: "x", Status: "completed", Conclusion: "neutral", RunAttempt: 1},
	} {
		t.Run(name+"なら読めない", func(t *testing.T) {
			t.Parallel()
			_, err := jobState("/p", c, 1, true)
			require.ErrorIs(t, err, ErrAPI)
		})
	}
}
