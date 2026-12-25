package main

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"scripts/lib/workflow"
)

func Test_jobApplyEnvs(t *testing.T) {
	t.Parallel()

	job := func(t *testing.T, src string) workflow.Job {
		t.Helper()
		jobs := workflow.SplitJobs(src).Jobs
		require.Len(t, jobs, 1)
		return jobs[0]
	}

	for name, tc := range map[string]struct {
		src  string
		want []string
	}{
		"apply の environment の env を行の順に、重複を除かずに返す": {"jobs:\n  a:\n    environment: x-apply\n    environment: y-apply-identity\n    environment: x-apply\n", []string{"x", "y", "x"}},
		"plan の environment は返さない":                  {"jobs:\n  a:\n    environment: x-plan\n", nil},
		"step の入力の environment: は読まない":              {"jobs:\n  a:\n    steps:\n      - uses: a/b@v1\n        with:\n          environment: prod\n", nil},
		"lock を残す job の environment は数えない":          {"jobs:\n  hold:\n    environment: x-apply-identity\n    steps:\n      - run: make ci-hold-x-identity RUNNER_MODE=host\n", nil},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got, err := jobApplyEnvs(job(t, tc.src))
			require.NoError(t, err)
			assert.Equal(t, tc.want, got)
		})
	}

	for name, src := range map[string]string{
		"読めない environment: の行":      "jobs:\n  a:\n    environment:\n      name: x-apply\n",
		"lock を残す入口とほかの入口を併せ持つ job": "jobs:\n  a:\n    steps:\n      - run: make ci-hold-x-identity\n      - run: make ci-apply-x-identity\n",
	} {
		t.Run(name+"は errTrigger で失敗する", func(t *testing.T) {
			t.Parallel()
			_, err := jobApplyEnvs(job(t, src))
			require.ErrorIs(t, err, errTrigger)
		})
	}
}
