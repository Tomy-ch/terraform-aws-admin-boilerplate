package main

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func Test_ownerApproval(t *testing.T) {
	t.Parallel()

	failed := applyAttempt{attemptRef: attemptRef{RunID: applyRun, Attempt: 2, HeadSHA: baseSHA}}
	good := recoveryTitleOf(baseSHA, applyRun, 2, testPR, headSHA)
	runOf := func(title, event, status, conclusion, actor string) workflowRun {
		r := workflowRun{ID: 1, DisplayTitle: title, Event: event, Status: status, Conclusion: conclusion}
		if actor != "" {
			r.Actor = &struct {
				Login string `json:"login"`
			}{Login: actor}
		}
		return r
	}
	approve := func(r workflowRun) (bool, error) {
		return ownerApproval(r, testOwner, failed, baseSHA, testPR, headSHA)
	}

	t.Run("5つが一致し、所有者が起動した成功の run なら真", func(t *testing.T) {
		t.Parallel()
		ok, err := approve(runOf(good, "workflow_dispatch", "completed", "success", testOwner))
		require.NoError(t, err)
		assert.True(t, ok)
	})

	t.Run("名指しが違うか、完了した成功でないか、所有者でなければ偽", func(t *testing.T) {
		t.Parallel()
		for _, r := range []workflowRun{
			runOf(recoveryTitleOf(baseSHA, applyRun, 3, testPR, headSHA), "workflow_dispatch", "completed", "success", testOwner),
			runOf(good, "push", "completed", "success", testOwner),
			runOf(good, "workflow_dispatch", "completed", "failure", testOwner),
			runOf(good, "workflow_dispatch", "in_progress", "success", testOwner),
			runOf(good, "workflow_dispatch", "completed", "success", "someone-else"),
		} {
			ok, err := approve(r)
			require.NoError(t, err)
			assert.False(t, ok)
		}
	})

	t.Run("run-name・event・結論・起動した人を読めなければ errAPI を返す", func(t *testing.T) {
		t.Parallel()
		for _, r := range []workflowRun{
			runOf("", "workflow_dispatch", "completed", "success", testOwner),
			runOf(good, "", "completed", "success", testOwner),
			runOf(good, "workflow_dispatch", "completed", "", testOwner),
			runOf(good, "workflow_dispatch", "completed", "success", ""),
		} {
			_, err := approve(r)
			require.ErrorIs(t, err, errAPI)
		}
	})
}
