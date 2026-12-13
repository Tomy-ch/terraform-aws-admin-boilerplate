package main

import (
	"net/url"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func Test_tip(t *testing.T) {
	t.Parallel()

	t.Run("deploy branch の先頭の commit の sha を返す", func(t *testing.T) {
		t.Parallel()
		got, err := tip(okWorld().api(), "admin")
		require.NoError(t, err)
		assert.Equal(t, baseSHA, got)
	})

	t.Run("sha の形でなければ読めない", func(t *testing.T) {
		t.Parallel()
		w := okWorld()
		w.tips = []string{"abc"}
		_, err := tip(w.api(), "admin")
		require.ErrorIs(t, err, errAPI)
	})
}

func Test_runs(t *testing.T) {
	t.Parallel()

	t.Run("1頁の run の一覧を返す", func(t *testing.T) {
		t.Parallel()
		rs, err := runs(okWorld().api(), applyWorkflow, url.Values{"head_sha": {baseSHA}, "branch": {"admin"}})
		require.NoError(t, err)
		require.Len(t, rs, 1)
		assert.Equal(t, applyRun, rs[0].ID)
	})

	t.Run("total_count と件数が合わなければ読み切れない", func(t *testing.T) {
		t.Parallel()
		g := &fixed{body: `{"total_count": 2, "workflow_runs": [{"id": 1}]}`}
		_, err := runs(api{g: g, base: testBase}, applyWorkflow, url.Values{})
		require.ErrorIs(t, err, errAPI)
	})

	t.Run("total_count が無ければ読み切れない", func(t *testing.T) {
		t.Parallel()
		g := &fixed{body: `{"workflow_runs": []}`}
		_, err := runs(api{g: g, base: testBase}, applyWorkflow, url.Values{})
		require.ErrorIs(t, err, errAPI)
	})
}

func Test_latestApply(t *testing.T) {
	t.Parallel()

	t.Run("最新の attempt の番号と、完了・成功を返す", func(t *testing.T) {
		t.Parallel()
		at, err := latestApply(okWorld().api(), "admin", baseSHA)
		require.NoError(t, err)
		assert.Equal(t, applyAttempt{attemptRef: attemptRef{RunID: applyRun, Attempt: 1, HeadSHA: baseSHA}, Completed: true, Successful: true}, at)
	})

	t.Run("実行中なら完了でなく、job を読まない", func(t *testing.T) {
		t.Parallel()
		w := okWorld()
		w.applies[baseSHA] = []apply{{id: applyRun, attempt: 2, status: "queued"}}
		at, err := latestApply(w.api(), "admin", baseSHA)
		require.NoError(t, err)
		assert.False(t, at.Completed)
		assert.Equal(t, 2, at.Attempt)
		assert.Zero(t, w.called("/jobs"))
	})

	t.Run("run が0件なら受け付けない", func(t *testing.T) {
		t.Parallel()
		_, err := latestApply(okWorld().api(), "admin", otherSHA)
		require.ErrorIs(t, err, errLock)
	})
}

func Test_openPulls(t *testing.T) {
	t.Parallel()

	t.Run("open な PR の一覧を返す", func(t *testing.T) {
		t.Parallel()
		ps, err := openPulls(okWorld().api(), "admin")
		require.NoError(t, err)
		require.Len(t, ps, 1)
		assert.Equal(t, testPR, ps[0].Number)
	})

	t.Run("draft の欄が無い記録は読めない", func(t *testing.T) {
		t.Parallel()
		w := okWorld()
		w.pulls[0].Draft = nil
		_, err := openPulls(w.api(), "admin")
		require.ErrorIs(t, err, errAPI)
	})

	t.Run("宛先が違う記録は読めない", func(t *testing.T) {
		t.Parallel()
		w := okWorld()
		w.pulls[0].Base.Ref = "security"
		_, err := openPulls(w.api(), "admin")
		require.ErrorIs(t, err, errAPI)
	})
}

func Test_soleOpen(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		pulls []pull
		ok    bool
	}{
		"この PR だけなら通す":          {pulls: []pull{openPull(testPR, false)}, ok: true},
		"ほかの PR が在れば通さない":       {pulls: []pull{openPull(testPR, false), openPull(13, false)}},
		"ほかの PR が draft でも通さない": {pulls: []pull{openPull(testPR, false), openPull(13, true)}},
		"この PR が draft なら通さない":  {pulls: []pull{openPull(testPR, true)}},
		"この PR が一覧に無ければ通さない":    {pulls: []pull{openPull(13, false)}},
		"一覧が空なら通さない（0件を成功にしない）": {pulls: []pull{}},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w := okWorld()
			w.pulls = tc.pulls
			err := soleOpen(w.api(), "admin", testPR)
			if tc.ok {
				require.NoError(t, err)
				return
			}
			require.ErrorIs(t, err, errLock)
		})
	}
}

func Test_recoveryApproved(t *testing.T) {
	t.Parallel()

	failed := applyAttempt{attemptRef: attemptRef{RunID: applyRun, Attempt: 2, HeadSHA: baseSHA}}
	good := recoveryTitleOf(baseSHA, applyRun, 2, testPR, headSHA)

	t.Run("所有者が5つを名指して起動した成功の run が1つなら真", func(t *testing.T) {
		t.Parallel()
		w := okWorld()
		w.approvals = []approval{{id: 1, title: good, actor: testOwner}}
		ok, err := recoveryApproved(w.api(), testOwner, failed, baseSHA, testPR, headSHA)
		require.NoError(t, err)
		assert.True(t, ok)
	})

	t.Run("承認が無ければ偽", func(t *testing.T) {
		t.Parallel()
		ok, err := recoveryApproved(okWorld().api(), testOwner, failed, baseSHA, testPR, headSHA)
		require.NoError(t, err)
		assert.False(t, ok)
	})

	t.Run("起動したのが所有者でなければ受け付けない", func(t *testing.T) {
		t.Parallel()
		w := okWorld()
		w.approvals = []approval{{id: 1, title: good, actor: "someone-else"}}
		_, err := recoveryApproved(w.api(), testOwner, failed, baseSHA, testPR, headSHA)
		require.ErrorIs(t, err, errLock)
	})

	for name, title := range map[string]string{
		"base が違う":    recoveryTitleOf(otherSHA, applyRun, 2, testPR, headSHA),
		"run が違う":     recoveryTitleOf(baseSHA, applyRun+1, 2, testPR, headSHA),
		"attempt が違う": recoveryTitleOf(baseSHA, applyRun, 1, testPR, headSHA),
		"PR が違う（流用）":  recoveryTitleOf(baseSHA, applyRun, 2, 13, headSHA),
		"head が違う":    recoveryTitleOf(baseSHA, applyRun, 2, testPR, otherSHA),
		"base だけを名指す": "admin-recovery base=" + baseSHA,
	} {
		t.Run("run-name の5つが合わなければ偽: "+name, func(t *testing.T) {
			t.Parallel()
			w := okWorld()
			w.approvals = []approval{{id: 1, title: title, actor: testOwner}}
			ok, err := recoveryApproved(w.api(), testOwner, failed, baseSHA, testPR, headSHA)
			require.NoError(t, err)
			assert.False(t, ok)
		})
	}

	t.Run("同じ5つの承認が2つなら受け付けない", func(t *testing.T) {
		t.Parallel()
		w := okWorld()
		w.approvals = []approval{{id: 1, title: good, actor: testOwner}, {id: 2, title: good, actor: testOwner}}
		_, err := recoveryApproved(w.api(), testOwner, failed, baseSHA, testPR, headSHA)
		require.ErrorIs(t, err, errLock)
	})
}

func Test_noActiveApply(t *testing.T) {
	t.Parallel()

	t.Run("待機中・実行中の apply が無ければ通す", func(t *testing.T) {
		t.Parallel()
		require.NoError(t, noActiveApply(okWorld().api()))
	})

	for _, s := range []string{"queued", "in_progress", "waiting", "requested", "pending"} {
		t.Run(s+" の apply が在れば通さない", func(t *testing.T) {
			t.Parallel()
			w := okWorld()
			w.active[s] = 1
			require.ErrorIs(t, noActiveApply(w.api()), errLock)
		})
	}
}

// fixed は、どの URL にも同じ本体を返す getter。
type fixed struct {
	body string
	next string
}

func (f *fixed) get(string) ([]byte, string, error) { return []byte(f.body), f.next, nil }
