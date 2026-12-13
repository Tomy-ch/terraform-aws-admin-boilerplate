package main

import (
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"terraform-aws-boilerplate/scripts/lib/xerrors"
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
		rs, err := runs(okWorld().api(), applyWorkflow, url.Values{"event": {"push"}, "head_sha": {baseSHA}, "branch": {"admin"}})
		require.NoError(t, err)
		require.Len(t, rs, 1)
		assert.Equal(t, applyRun, rs[0].ID)
	})

	t.Run("行が完全でも、total_count と件数が合わなければ読み切れない", func(t *testing.T) {
		t.Parallel()
		g := &fixed{body: `{"total_count": 2, "workflow_runs": [` + runRow(1) + `]}`}
		_, err := runs(api{g: g, base: testBase}, applyWorkflow, url.Values{})
		require.ErrorIs(t, err, errAPI)
	})

	t.Run("2頁目で total_count が変われば読み切れない", func(t *testing.T) {
		t.Parallel()
		g := &paged{pages: map[string]string{
			firstPage: `{"total_count": 3, "workflow_runs": [` + runRow(1) + `]}`,
			nextPage:  `{"total_count": 2, "workflow_runs": [` + runRow(2) + `]}`,
		}, links: map[string]string{firstPage: nextPage}}
		_, err := runs(api{g: g, base: testBase}, applyWorkflow, url.Values{})
		require.ErrorIs(t, err, errAPI)
	})

	t.Run("total_count が無ければ読み切れない", func(t *testing.T) {
		t.Parallel()
		g := &fixed{body: `{"workflow_runs": []}`}
		_, err := runs(api{g: g, base: testBase}, applyWorkflow, url.Values{})
		require.ErrorIs(t, err, errAPI)
	})

	t.Run("workflow_runs が無ければ、total_count が 0 でも読み切れない", func(t *testing.T) {
		t.Parallel()
		_, err := runs(api{g: &fixed{body: `{"total_count": 0}`}, base: testBase}, applyWorkflow, url.Values{})
		require.ErrorIs(t, err, errAPI)
	})

	t.Run("id か path の欠けた行があれば読み切れない", func(t *testing.T) {
		t.Parallel()
		g := &fixed{body: `{"total_count": 1, "workflow_runs": [{"id": 1, "run_attempt": 1, "status": "completed"}]}`}
		_, err := runs(api{g: g, base: testBase}, applyWorkflow, url.Values{})
		require.ErrorIs(t, err, errAPI)
	})

	t.Run("Link が指す次の頁をたどって全件を読む", func(t *testing.T) {
		t.Parallel()
		g := &paged{pages: map[string]string{
			firstPage: `{"total_count": 2, "workflow_runs": [` + runRow(1) + `]}`,
			nextPage:  `{"total_count": 2, "workflow_runs": [` + runRow(2) + `]}`,
		}, links: map[string]string{firstPage: nextPage}}
		rs, err := runs(api{g: g, base: testBase}, applyWorkflow, url.Values{})
		require.NoError(t, err)
		assert.Equal(t, []int64{1, 2}, []int64{rs[0].ID, rs[1].ID})
		assert.Equal(t, []string{firstPage, nextPage}, g.calls)
	})

	t.Run("次の頁が同じリポジトリの /repositories/<id>/ の形なら、同じ一覧として全件を読む", func(t *testing.T) {
		t.Parallel()
		g := &paged{pages: map[string]string{
			firstPage:  `{"total_count": 2, "workflow_runs": [` + runRow(1) + `]}`,
			testBase:   repoBody,
			idNextPage: `{"total_count": 2, "workflow_runs": [` + runRow(2) + `]}`,
		}, links: map[string]string{firstPage: idNextPage}}
		rs, err := runs(api{g: g, base: testBase, root: testRoot}, applyWorkflow, url.Values{})
		require.NoError(t, err)
		assert.Equal(t, []int64{1, 2}, []int64{rs[0].ID, rs[1].ID})
		assert.Equal(t, []string{firstPage, testBase, idNextPage}, g.calls)
	})

	for name, c := range map[string]struct{ repo, next string }{
		"id が違う":                  {repo: repoBody, next: testRoot + "/repositories/43/actions/workflows/" + applyWorkflow + "/runs?page=2&per_page=100"},
		"id の後ろに桁が続く":             {repo: repoBody, next: testRoot + "/repositories/421/actions/workflows/" + applyWorkflow + "/runs?page=2&per_page=100"},
		"path が別の一覧":              {repo: repoBody, next: testRoot + "/repositories/42/actions/workflows/other.yaml/runs?page=2&per_page=100"},
		"query が違う":               {repo: repoBody, next: testRoot + "/repositories/42/actions/workflows/" + applyWorkflow + "/runs?page=2&per_page=100&status=completed"},
		"リポジトリの応答の full_name が違う": {repo: `{"id": 42, "full_name": "other/repo"}`, next: idNextPage},
		"リポジトリの応答に id が無い":        {repo: `{"full_name": "` + testRepo + `"}`, next: idNextPage},
		"host だけが違う":              {repo: repoBody, next: "https://evil.test/repositories/42/actions/workflows/" + applyWorkflow + "/runs?page=2&per_page=100"},
	} {
		t.Run("次の頁が /repositories/<id>/ の形で、"+name+"なら読み切れない", func(t *testing.T) {
			t.Parallel()
			g := &paged{pages: map[string]string{
				firstPage: `{"total_count": 2, "workflow_runs": [` + runRow(1) + `]}`,
				testBase:  c.repo,
				c.next:    `{"total_count": 2, "workflow_runs": [` + runRow(2) + `]}`,
			}, links: map[string]string{firstPage: c.next}}
			_, err := runs(api{g: g, base: testBase, root: testRoot}, applyWorkflow, url.Values{})
			require.ErrorIs(t, err, errAPI)
			assert.NotContains(t, g.calls, c.next, "別の問いへ token を送らない")
		})
	}

	t.Run("REST の根を持たない読み手は、/repositories/<id>/ の形の次の頁を拒む", func(t *testing.T) {
		t.Parallel()
		g := &paged{pages: map[string]string{
			firstPage:  `{"total_count": 2, "workflow_runs": [` + runRow(1) + `]}`,
			idNextPage: `{"total_count": 2, "workflow_runs": [` + runRow(2) + `]}`,
		}, links: map[string]string{firstPage: idNextPage}}
		_, err := runs(api{g: g, base: testBase}, applyWorkflow, url.Values{})
		require.ErrorIs(t, err, errAPI)
		assert.Equal(t, []string{firstPage}, g.calls)
	})

	t.Run("リポジトリの応答を読めなければ、その失敗のまま読み切れない", func(t *testing.T) {
		t.Parallel()
		errRepo := xerrors.Wrap(errAPI, "リポジトリの資源を読めない")
		g := &paged{pages: map[string]string{
			firstPage: `{"total_count": 2, "workflow_runs": [` + runRow(1) + `]}`,
		}, links: map[string]string{firstPage: idNextPage}, fail: map[string]error{testBase: errRepo}}
		_, err := runs(api{g: g, base: testBase, root: testRoot}, applyWorkflow, url.Values{})
		require.ErrorIs(t, err, errRepo)
		assert.NotContains(t, g.calls, idNextPage)
	})

	for name, g := range map[string]*paged{
		"次の頁が別の一覧の URL": {pages: map[string]string{firstPage: `{"total_count": 2, "workflow_runs": [` + runRow(1) + `]}`}, links: map[string]string{firstPage: "https://evil.test/x"}},
		"次の頁が既に読んだ URL": {pages: map[string]string{firstPage: `{"total_count": 2, "workflow_runs": [` + runRow(1) + `]}`}, links: map[string]string{firstPage: firstPage}},
		"行の無い頁が次の頁を示す":  {pages: map[string]string{firstPage: `{"total_count": 1, "workflow_runs": []}`, nextPage: `{"total_count": 1, "workflow_runs": [` + runRow(1) + `]}`}, links: map[string]string{firstPage: nextPage}},
		"頁をまたいで同じ run が重なる": {pages: map[string]string{
			firstPage: `{"total_count": 2, "workflow_runs": [` + runRow(1) + `]}`,
			nextPage:  `{"total_count": 2, "workflow_runs": [` + runRow(1) + `]}`,
		}, links: map[string]string{firstPage: nextPage}},
	} {
		t.Run(name+"なら読み切れない", func(t *testing.T) {
			t.Parallel()
			_, err := runs(api{g: g, base: testBase}, applyWorkflow, url.Values{})
			require.ErrorIs(t, err, errAPI)
			assert.NotContains(t, g.calls, "https://evil.test/x", "別の URL へ token を送らない")
			assert.Equal(t, 1, countOf(g.calls, firstPage), "同じ URL を2回読まない")
		})
	}
}

func Test_samePagedQuery(t *testing.T) {
	t.Parallel()

	prefix := testBase + "/actions/workflows/" + applyWorkflow + "/runs?"
	first := "created=%3E%3D2026-12-12T00%3A00%3A00Z&per_page=100"

	t.Run("頁の番号だけが違えば同じ問い", func(t *testing.T) {
		t.Parallel()
		assert.True(t, samePagedQuery(prefix+"created=%3E%3D2026-12-12T00%3A00%3A00Z&page=2&per_page=100", prefix, first))
	})

	for name, u := range map[string]string{
		"絞りの値が変わる":             prefix + "created=%3E%3D2026-01-01T00%3A00%3A00Z&page=2&per_page=100",
		"絞りが足される":              prefix + "created=%3E%3D2026-12-12T00%3A00%3A00Z&page=2&per_page=100&status=completed",
		"別の一覧の URL":            testBase + "/actions/workflows/other.yaml/runs?created=%3E%3D2026-12-12T00%3A00%3A00Z&page=2&per_page=100",
		"別のホスト":                "https://evil.test/actions/workflows/" + applyWorkflow + "/runs?page=2&per_page=100",
		"問いを fragment に置く":     prefix + "page=2#created=%3E%3D2026-12-12T00%3A00%3A00Z&per_page=100",
		"正しい問いに fragment を付ける": prefix + "created=%3E%3D2026-12-12T00%3A00%3A00Z&page=2&per_page=100#x",
		"正しい問いの末尾に # だけを付ける":   prefix + "created=%3E%3D2026-12-12T00%3A00%3A00Z&page=2&per_page=100#",
	} {
		t.Run(name+"なら別の問い", func(t *testing.T) {
			t.Parallel()
			assert.False(t, samePagedQuery(u, prefix, first))
		})
	}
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

	t.Run("2つの apply の job が成功なら、通知の job の失敗で run の結論が failure でも成功とみなす", func(t *testing.T) {
		t.Parallel()
		w := okWorld()
		w.applies[baseSHA] = []apply{{id: applyRun, attempt: 1, status: "completed", conclusion: "failure", identity: "success", workload: "success"}}
		at, err := latestApply(w.api(), "admin", baseSHA)
		require.NoError(t, err)
		assert.True(t, at.Successful)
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
		"この PR の今の head が判定する head と違えば通さない": {pulls: func() []pull {
			p := openPull(testPR, false)
			p.Head.SHA = otherSHA
			return []pull{p}
		}()},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w := okWorld()
			w.pulls = tc.pulls
			err := soleOpen(w.api(), "admin", testPR, headSHA)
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

	t.Run("起動したのが所有者でなければ数えない", func(t *testing.T) {
		t.Parallel()
		w := okWorld()
		w.approvals = []approval{{id: 1, title: good, actor: "someone-else"}}
		ok, err := recoveryApproved(w.api(), testOwner, failed, baseSHA, testPR, headSHA)
		require.NoError(t, err)
		assert.False(t, ok)
	})

	t.Run("所有者でない run が並んでも、所有者の run が1つなら真", func(t *testing.T) {
		t.Parallel()
		w := okWorld()
		w.approvals = []approval{{id: 1, title: good, actor: "someone-else"}, {id: 2, title: good, actor: testOwner}}
		ok, err := recoveryApproved(w.api(), testOwner, failed, baseSHA, testPR, headSHA)
		require.NoError(t, err)
		assert.True(t, ok)
	})

	t.Run("起動した人を読めなければ読めない誤り", func(t *testing.T) {
		t.Parallel()
		w := okWorld()
		w.approvals = []approval{{id: 1, title: good}}
		_, err := recoveryApproved(w.api(), testOwner, failed, baseSHA, testPR, headSHA)
		require.ErrorIs(t, err, errAPI)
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

	t.Run("run-name の合う承認の run の結論を読めなければ、件数を数えずに読めない誤り", func(t *testing.T) {
		t.Parallel()
		body := `{"total_count": 2, "workflow_runs": [` +
			`{"id": 1, "run_attempt": 1, "status": "completed", "path": ".github/workflows/` + recoveryWorkflow + `", "event": "workflow_dispatch", "conclusion": "success", "display_title": "` + good + `", "triggering_actor": {"login": "` + testOwner + `"}},` +
			`{"id": 2, "run_attempt": 1, "status": "completed", "path": ".github/workflows/` + recoveryWorkflow + `", "event": "workflow_dispatch", "display_title": "` + good + `", "triggering_actor": {"login": "` + testOwner + `"}}]}`
		_, err := recoveryApproved(api{g: &fixed{body: body}, base: testBase}, testOwner, failed, baseSHA, testPR, headSHA)
		require.ErrorIs(t, err, errAPI)
	})

	approvalRow := func(id int, event, conclusion string) string {
		row := `{"id": ` + strconv.Itoa(id) + `, "run_attempt": 1, "status": "completed", "path": ".github/workflows/` + recoveryWorkflow + `", "display_title": "` + good + `", "triggering_actor": {"login": "` + testOwner + `"}`
		if event != "" {
			row += `, "event": "` + event + `"`
		}
		if conclusion != "" {
			row += `, "conclusion": "` + conclusion + `"`
		}
		return row + `}`
	}

	t.Run("run-name の合う承認の run の event を読めなければ読めない誤り", func(t *testing.T) {
		t.Parallel()
		body := `{"total_count": 1, "workflow_runs": [` + approvalRow(1, "", "success") + `]}`
		_, err := recoveryApproved(api{g: &fixed{body: body}, base: testBase}, testOwner, failed, baseSHA, testPR, headSHA)
		require.ErrorIs(t, err, errAPI)
	})

	for name, row := range map[string]string{
		"別の event": approvalRow(1, "push", "success"),
		"失敗の結論":    approvalRow(1, "workflow_dispatch", "failure"),
	} {
		t.Run("run-name が合っても"+name+"なら数えない", func(t *testing.T) {
			t.Parallel()
			body := `{"total_count": 1, "workflow_runs": [` + row + `]}`
			ok, err := recoveryApproved(api{g: &fixed{body: body}, base: testBase}, testOwner, failed, baseSHA, testPR, headSHA)
			require.NoError(t, err)
			assert.False(t, ok)
		})
	}

	t.Run("run-name を読めない承認の run が在れば読めない誤り", func(t *testing.T) {
		t.Parallel()
		w := okWorld()
		w.approvals = []approval{{id: 1, title: "", actor: testOwner}}
		_, err := recoveryApproved(w.api(), testOwner, failed, baseSHA, testPR, headSHA)
		require.ErrorIs(t, err, errAPI)
	})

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
		require.NoError(t, noActiveApply(okWorld().api(), testSince))
	})

	t.Run("窓の中に完了していない run が在れば通さない（状態ごとの問いの間に状態を移った run）", func(t *testing.T) {
		t.Parallel()
		w := okWorld()
		w.windowed = []workflowRun{{ID: 801, RunAttempt: 1, Path: ".github/workflows/" + applyWorkflow, Status: "in_progress"}}
		require.ErrorIs(t, noActiveApply(w.api(), testSince), errLock)
	})

	t.Run("窓の外は、状態を run が進む向きの順に問う", func(t *testing.T) {
		t.Parallel()
		w := okWorld()
		require.NoError(t, noActiveApply(w.api(), testSince))
		var order []string
		for _, c := range w.calls {
			if i := strings.Index(c, "status="); i >= 0 {
				order = append(order, strings.SplitN(c[i+len("status="):], "&", 2)[0])
			}
		}
		assert.Equal(t, []string{"requested", "queued", "waiting", "pending", "in_progress"}, order)
	})

	t.Run("窓の外の待機中の run は、状態ごとの問いだけが拾う", func(t *testing.T) {
		t.Parallel()
		w := okWorld()
		w.active["waiting"] = 1
		require.ErrorIs(t, noActiveApply(w.api(), testSince), errLock)
		assert.Equal(t, 1, w.called("status=waiting"))
	})

	t.Run("窓の中の run がすべて完了なら通す", func(t *testing.T) {
		t.Parallel()
		w := okWorld()
		w.windowed = []workflowRun{{ID: 801, RunAttempt: 1, Path: ".github/workflows/" + applyWorkflow, Status: "completed"}}
		require.NoError(t, noActiveApply(w.api(), testSince))
	})

	for _, s := range activeStatuses {
		t.Run(s+" の apply が在れば通さない", func(t *testing.T) {
			t.Parallel()
			w := okWorld()
			w.active[s] = 1
			require.ErrorIs(t, noActiveApply(w.api(), testSince), errLock)
		})
	}
}

// firstPage と nextPage は、apply の run の一覧の1頁目と2頁目の URL。
const firstPage = testBase + "/actions/workflows/" + applyWorkflow + "/runs?per_page=100"

const nextPage = testBase + "/actions/workflows/" + applyWorkflow + "/runs?page=2&per_page=100"

// idNextPage は、GitHub が次の頁を /repositories/<id>/ の形で返したときの、同じ一覧の2頁目。
const idNextPage = testRoot + "/repositories/42/actions/workflows/" + applyWorkflow + "/runs?page=2&per_page=100"

// repoBody は、testBase の資源の応答（id 42）。
const repoBody = `{"id": 42, "full_name": "` + testRepo + `"}`

// paged は、URL ごとの頁を返す getter。links に在る URL の頁は、その値を次の頁として返す。
type paged struct {
	pages map[string]string
	links map[string]string
	fail  map[string]error // URL → その URL を読んだときに返す失敗
	calls []string
}

func (p *paged) get(u string) ([]byte, string, error) {
	p.calls = append(p.calls, u)
	if err := p.fail[u]; err != nil {
		return nil, "", err
	}
	body, ok := p.pages[u]
	if !ok {
		return nil, "", xerrors.Wrapf(errAPI, "想定外の URL %s", u)
	}
	return []byte(body), p.links[u], nil
}

func countOf(xs []string, x string) int {
	n := 0
	for _, v := range xs {
		if v == x {
			n++
		}
	}
	return n
}

func runRow(id int) string {
	return fmt.Sprintf(`{"id": %d, "run_attempt": 1, "status": "completed", "path": ".github/workflows/%s"}`, id, applyWorkflow)
}

// fixed は、どの URL にも同じ本体を返す getter。
type fixed struct {
	body string
	next string
}

func (f *fixed) get(string) ([]byte, string, error) { return []byte(f.body), f.next, nil }
