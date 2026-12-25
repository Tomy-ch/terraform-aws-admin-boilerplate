package main

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"scripts/lib/harden"
	"scripts/lib/workflow"
)

func Test_checkWorkflowShape(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		data string
		want error
	}{
		"jobs: が無ければ誤り":                {"name: T\non: push\n", errWorkflowNoJobs},
		"どの job にも属さない行があれば誤り":         {workflowHead + "  bad.job:\n    steps:\n      - run: x\n" + strings.TrimPrefix(staleWorkflow("one"), workflowHead), errJobUnparsed},
		"YAML のエイリアスがあれば誤り":            {strings.Replace(syncedOne(), "      - name: Checkout\n", "      - name: Checkout\n        <<: *m\n", 1), errYAMLAlias},
		"job を持ちエイリアスの無い workflow は通す": {syncedOne(), nil},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			err := checkWorkflowShape("a.yaml", c.data, workflow.SplitJobs(c.data))
			if c.want == nil {
				assert.NoError(t, err)
				return
			}
			require.ErrorIs(t, err, c.want)
		})
	}
}

func Test_scanJob(t *testing.T) {
	t.Parallel()

	firstJob := func(t *testing.T, data string) workflow.Job {
		t.Helper()
		split := workflow.SplitJobs(data)
		require.NotEmpty(t, split.Jobs)
		return split.Jobs[0]
	}

	t.Run("bullfrog の step の範囲に job の鍵を添えて返す", func(t *testing.T) {
		t.Parallel()
		got, ok, err := scanJob("a.yaml:one", firstJob(t, staleWorkflow("one")))
		require.NoError(t, err)
		assert.True(t, ok)
		assert.Equal(t, target{jobKey: "a.yaml:one", start: 5, end: 11, uses: usesLine, mentions: 1}, got)
	})

	t.Run("reusable workflow の呼び出しは対象外として ok が false", func(t *testing.T) {
		t.Parallel()
		_, ok, err := scanJob("a.yaml:one", firstJob(t, workflowHead+"  one:\n    uses: ./.github/workflows/notify.yaml\n"))
		require.NoError(t, err)
		assert.False(t, ok)
	})

	t.Run("steps も uses も無ければ誤り", func(t *testing.T) {
		t.Parallel()
		_, _, err := scanJob("a.yaml:one", firstJob(t, workflowHead+"  one:\n    runs-on: ubuntu-24.04\n"))
		require.ErrorIs(t, err, errJobUnparsed)
	})

	t.Run("字下げの浅い行があれば誤り", func(t *testing.T) {
		t.Parallel()
		job := workflow.Job{ID: "one", Number: 4, Lines: []workflow.Line{{Number: 5, Text: "   steps:"}}}
		_, _, err := scanJob("a.yaml:one", job)
		require.ErrorIs(t, err, errJobUnparsed)
	})

	t.Run("bullfrog の step が無ければ誤り", func(t *testing.T) {
		t.Parallel()
		_, _, err := scanJob("a.yaml:one", firstJob(t, workflowHead+"  one:\n    steps:\n      - run: x\n"))
		require.ErrorIs(t, err, errStepMissing)
	})

	t.Run("正常な job の本文に字下げの浅い行が1行あれば、その行番号と行を添えて誤り", func(t *testing.T) {
		t.Parallel()
		data := strings.Replace(staleWorkflow("one"), "    steps:\n", "    steps:\n   timeout-minutes: 5\n", 1)
		_, _, err := scanJob("a.yaml:one", firstJob(t, data))
		require.ErrorIs(t, err, errJobUnparsed)
		assert.Contains(t, err.Error(), `a.yaml:one 6 行目: "   timeout-minutes: 5"`)
	})
}

func Test_bullfrogSteps(t *testing.T) {
	t.Parallel()

	step := func(text string) workflow.Step {
		return workflow.Step{Lines: []workflow.Line{{Text: text}}}
	}

	t.Run("bullfrog を名指す step の添字を昇順で返す", func(t *testing.T) {
		t.Parallel()
		steps := []workflow.Step{step(usesLine), step("        run: x"), step(usesLine)}
		assert.Equal(t, []int{0, 2}, bullfrogSteps(steps))
	})

	t.Run("コメントの中の名指しは数えない", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, bullfrogSteps([]workflow.Step{step("        # " + bullfrogAction)}))
	})
}

func Test_checkStepPlacement(t *testing.T) {
	t.Parallel()

	step := func(texts ...string) workflow.Step {
		lines := make([]workflow.Line, 0, len(texts))
		for _, text := range texts {
			lines = append(lines, workflow.Line{Text: text})
		}
		return workflow.Step{Number: 10, Lines: lines}
	}
	plain := step("      - run: x")
	recovery := step(harden.Recovery()...)

	for name, c := range map[string]struct {
		steps []workflow.Step
		found []int
		want  error
	}{
		"bullfrog の step が無ければ誤り":             {[]workflow.Step{plain}, nil, errStepMissing},
		"bullfrog の step が3つ以上なら誤り":           {[]workflow.Step{plain, plain, plain}, []int{0, 1, 2}, errStepDuplicate},
		"先頭でない bullfrog の step が3つ以上なら、重複の誤り": {[]workflow.Step{plain, plain, plain, plain}, []int{1, 2, 3}, errStepDuplicate},
		"先頭が bullfrog の step でなければ誤り":         {[]workflow.Step{plain, plain}, []int{1}, errStepNotFirst},
		"本体と再試行の間が回復の step でなければ誤り":           {[]workflow.Step{plain, plain, plain}, []int{0, 2}, errStepMalformed},
		"本体と再試行が離れていれば誤り":                     {[]workflow.Step{plain, plain, plain, plain}, []int{0, 3}, errStepNotFirst},
		"再試行の無い回復の step が続けば誤り":               {[]workflow.Step{plain, recovery}, []int{0}, errStepMalformed},
		"先頭の本体だけなら通す":                         {[]workflow.Step{plain, plain}, []int{0}, nil},
		"回復の step を持たない対は通す":                  {[]workflow.Step{plain, plain}, []int{0, 1}, nil},
		"本体・生成した回復・再試行の並びは通す":                 {[]workflow.Step{plain, recovery, plain}, []int{0, 2}, nil},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			err := checkStepPlacement("a.yaml:one", c.steps, c.found)
			if c.want == nil {
				assert.NoError(t, err)
				return
			}
			require.ErrorIs(t, err, c.want)
		})
	}
}
