package main

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"scripts/lib/cientry"
	"scripts/lib/lintreport"
	"scripts/lib/workflow"
)

func Test_opsStepFindings(t *testing.T) {
	t.Parallel()

	job := jobOf(t, opsWorkflow, "plan")
	entry := kindEntries(job, cientry.OpsPlan)[0]
	steps := workflow.SplitSteps(job)

	t.Run("入口の step と run: の無い step は違反0件", func(t *testing.T) {
		t.Parallel()
		for _, step := range steps {
			assert.Empty(t, opsStepFindings(step, cientry.OpsPlan, entry, map[int]bool{}, formatted))
		}
	})

	extra := stepsOf(t, "    steps:\n      - run: echo x\n")[0]

	t.Run("入口のほかの run: を違反にする", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, []lintreport.Finding{formatted(6, "ops の job の run: は make ci-%s-<env> だけにしてください。ほかの run: は後続の step の PATH と環境を替えるか、資格情報を読みます", cientry.OpsPlan)},
			opsStepFindings(extra, cientry.OpsPlan, entry, map[int]bool{}, formatted))
	})

	t.Run("generated の run: は見逃す", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, opsStepFindings(extra, cientry.OpsPlan, entry, map[int]bool{6: true}, formatted))
	})

	t.Run("入口の step の if: を違反にする", func(t *testing.T) {
		t.Parallel()
		src := replaced(t, opsWorkflow, "        run: make ci-opsplan-stg RUNNER_MODE=host\n", "        run: make ci-opsplan-stg RUNNER_MODE=host\n        if: always()\n")
		j := jobOf(t, src, "plan")
		e := kindEntries(j, cientry.OpsPlan)[0]
		var got []lintreport.Finding
		for _, step := range workflow.SplitSteps(j) {
			got = append(got, opsStepFindings(step, cientry.OpsPlan, e, map[int]bool{}, formatted)...)
		}
		assert.Contains(t, messages(got), "ops の入口の step に if:")
	})
}

func Test_collectOps(t *testing.T) {
	t.Parallel()

	t.Run("ops の入口と再確認の env と役割の数を集める", func(t *testing.T) {
		t.Parallel()
		envs, roles, ops := collectOps(workflow.SplitJobs(opsWorkflow).Jobs)
		assert.True(t, ops)
		assert.Equal(t, map[string]int{cientry.OpsPlan: 1, cientry.OpsApply: 1, cientry.OpsVerify: 1, opsApproveSuffix: 1}, roles)
		assert.Equal(t, []string{"stg"}, mapKeys(envs))
	})

	t.Run("ops の job が無ければ何も集めない", func(t *testing.T) {
		t.Parallel()
		envs, roles, ops := collectOps(workflow.SplitJobs(planWorkflow).Jobs)
		assert.False(t, ops)
		assert.Empty(t, roles)
		assert.Empty(t, envs)
	})
}

// mapKeys は、m のキーを並べて返します。
func mapKeys(m map[string]int) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	return keys
}

func Test_opsEnvironmentJob(t *testing.T) {
	t.Parallel()

	t.Run("再確認の environment の job は env と役割の数を足して真", func(t *testing.T) {
		t.Parallel()
		job := jobOf(t, opsWorkflow, "approve")
		envs, roles := map[string]int{}, map[string]int{}
		assert.True(t, opsEnvironmentJob(job, envs, roles))
		assert.Equal(t, map[string]int{"stg": job.Number}, envs)
		assert.Equal(t, map[string]int{opsApproveSuffix: 1}, roles)
	})

	t.Run("ops の role の environment の job は何も足さずに真", func(t *testing.T) {
		t.Parallel()
		envs, roles := map[string]int{}, map[string]int{}
		assert.True(t, opsEnvironmentJob(jobOf(t, opsWorkflow, "plan"), envs, roles))
		assert.Empty(t, envs)
		assert.Empty(t, roles)
	})

	for name, body := range map[string]string{
		"ops でない environment": "    environment: admin-plan\n",
		"environment が無い":     "    runs-on: x\n",
	} {
		t.Run(name+"の job は偽", func(t *testing.T) {
			t.Parallel()
			assert.False(t, opsEnvironmentJob(bodyJob(t, body), map[string]int{}, map[string]int{}))
		})
	}
}

func Test_otherEntryFindings(t *testing.T) {
	t.Parallel()

	t.Run("ops の種別でない CI の入口の行を違反にする", func(t *testing.T) {
		t.Parallel()
		job := bodyJob(t, "    steps:\n      - run: make ci-opsplan-stg RUNNER_MODE=host\n      - run: make ci-plan-admin-identity RUNNER_MODE=host\n")
		assert.Equal(t, []lintreport.Finding{{File: "o.yaml", Line: 7, Message: "job x: ops の job を持つ workflow に、ほかの種別の CI の入口を置かないでください"}}, otherEntryFindings("o.yaml", []workflow.Job{job}))
	})

	t.Run("ops の入口だけなら空", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, otherEntryFindings("o.yaml", workflow.SplitJobs(opsWorkflow).Jobs))
	})
}

func Test_otherEnvFindings(t *testing.T) {
	t.Parallel()

	t.Run("ファイルの名前の env と違う env を名前の順に違反にする", func(t *testing.T) {
		t.Parallel()
		got := otherEnvFindings("w/ops-migrate-stg.yaml", "stg", map[string]int{"stg": 1, "prd": 2, "dev": 3})
		assert.Equal(t, []lintreport.Finding{{File: "w/ops-migrate-stg.yaml", Line: 1, Message: "ops-migrate-stg.yaml は env stg の入口と再確認だけを持ってください（dev, prd）"}}, got)
	})

	for name, c := range map[string]struct {
		fileEnv string
		envs    map[string]int
	}{
		"ファイルの名前の env が無い":   {"", map[string]int{"dev": 1}},
		"ファイルの名前の env だけを持つ": {"stg", map[string]int{"stg": 1}},
	} {
		t.Run(name+"なら空", func(t *testing.T) {
			t.Parallel()
			require.Empty(t, otherEnvFindings("o.yaml", c.fileEnv, c.envs))
		})
	}
}

func Test_mixedEnvFindings(t *testing.T) {
	t.Parallel()

	t.Run("2つ以上の env を名前の順に違反にする", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, []lintreport.Finding{{File: "o.yaml", Line: 1, Message: "ops の job を持つ workflow は1つの env の入口と再確認だけを持ってください（dev, stg）"}}, mixedEnvFindings("o.yaml", map[string]int{"stg": 1, "dev": 2}))
	})

	t.Run("1つ以下なら空", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, mixedEnvFindings("o.yaml", map[string]int{"stg": 1}))
		assert.Empty(t, mixedEnvFindings("o.yaml", map[string]int{}))
	})
}
