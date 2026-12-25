package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"scripts/lib/ghactions"
)

func devPred() predecessor {
	return predecessor{branch: "develop", env: "dev", workflow: "terraform-apply-dev.yaml", jobs: []string{"apply-dev-identity", "apply-dev-workload"}}
}

func stgPred() predecessor {
	return predecessor{branch: "staging", env: "stg", workflow: "terraform-apply-stg.yaml", jobs: []string{"apply-stg-identity", "apply-stg-workload"}}
}

func Test_predecessors(t *testing.T) {
	t.Parallel()

	t.Run("宛先の after の順に、先行の env・apply の workflow・両 root の job を返す", func(t *testing.T) {
		t.Parallel()
		dir := writeDecl(t)
		ps, err := predecessors(readDecl(t, dir), "production", dir)
		require.NoError(t, err)
		assert.Equal(t, []predecessor{devPred(), stgPred()}, ps)
	})

	for name, base := range map[string]string{
		"after を持たない宛先":  "staging",
		"宣言に無いブランチ":      "qa",
		"admin（受付が違う宛先）": "admin",
	} {
		t.Run(name+"は入力の誤り", func(t *testing.T) {
			t.Parallel()
			dir := writeDecl(t)
			_, err := predecessors(readDecl(t, dir), base, dir)
			require.ErrorIs(t, err, errUsage)
		})
	}

	t.Run("先行の apply の workflow が木に無ければ入力の誤り", func(t *testing.T) {
		t.Parallel()
		dir := writeDecl(t)
		require.NoError(t, os.Remove(filepath.Join(dir, ".github", "workflows", "terraform-apply-stg.yaml")))
		_, err := predecessors(readDecl(t, dir), "production", dir)
		require.ErrorIs(t, err, errUsage)
	})
}

func Test_judge(t *testing.T) {
	t.Parallel()

	t.Run("先頭が head を第2親に持つ同じ木の merge commit で、apply の最新の attempt の両 root が成功なら ok", func(t *testing.T) {
		t.Parallel()
		r := judge(okWorld().api(), devPred(), headSHA, treeSHA)
		assert.Equal(t, stateOK, r.state)
		assert.Equal(t, devTip, r.tip)
		assert.Equal(t, int64(500), r.run)
		assert.Equal(t, 1, r.attempt)
	})

	t.Run("先頭が head を運んでいなければ absent", func(t *testing.T) {
		t.Parallel()
		r := judge(okWorld().api(), stgPred(), headSHA, treeSHA)
		assert.Equal(t, stateAbsent, r.state)
	})

	for name, c := range map[string]ghactions.Commit{
		"木は同じだが head が第1親（第2親でない）": {Tree: treeSHA, Parents: []string{headSHA, oldSHA}},
		"head を第2親に持つが木が違う":        {Tree: otherSHA, Parents: []string{oldSHA, headSHA}},
		"親が1つ（merge commit でない）":   {Tree: treeSHA, Parents: []string{headSHA}},
		"親が3つ":                     {Tree: treeSHA, Parents: []string{oldSHA, headSHA, otherSHA}},
	} {
		t.Run(name+"なら absent で、apply を読まない", func(t *testing.T) {
			t.Parallel()
			w := okWorld()
			w.commits[devTip] = c
			r := judge(w.api(), devPred(), headSHA, treeSHA)
			assert.Equal(t, stateAbsent, r.state)
			for _, u := range w.calls {
				assert.NotContains(t, u, "/actions/")
			}
		})
	}

	t.Run("先頭が head を運ぶが apply の run がまだ無ければ running", func(t *testing.T) {
		t.Parallel()
		w := okWorld()
		delete(w.applies, "develop/"+devTip)
		assert.Equal(t, stateRunning, judge(w.api(), devPred(), headSHA, treeSHA).state)
	})

	t.Run("apply の最新の attempt が未完了なら running", func(t *testing.T) {
		t.Parallel()
		w := okWorld()
		w.applies["develop/"+devTip] = []run1{{id: 500, attempt: 2, status: "in_progress"}}
		r := judge(w.api(), devPred(), headSHA, treeSHA)
		assert.Equal(t, stateRunning, r.state)
		assert.Equal(t, 2, r.attempt)
	})

	for name, a := range map[string]run1{
		"workload の job が失敗":               {id: 500, attempt: 1, status: "completed", identity: "success", workload: "failure"},
		"identity の job が失敗":               {id: 500, attempt: 1, status: "completed", identity: "failure", workload: "skipped"},
		"workload の job が無い":               {id: 500, attempt: 1, status: "completed", identity: "success"},
		"再実行の最新の attempt で workload が取り消し": {id: 500, attempt: 3, status: "completed", identity: "success", workload: "cancelled"},
	} {
		t.Run(name+"なら failed", func(t *testing.T) {
			t.Parallel()
			w := okWorld()
			w.applies["develop/"+devTip] = []run1{a}
			assert.Equal(t, stateFailed, judge(w.api(), devPred(), headSHA, treeSHA).state)
		})
	}

	t.Run("apply の run が2つあれば unknown（証拠を決められない）", func(t *testing.T) {
		t.Parallel()
		w := okWorld()
		w.applies["develop/"+devTip] = append(w.applies["develop/"+devTip], run1{id: 501, attempt: 1, status: "completed", identity: "success", workload: "success"})
		assert.Equal(t, stateUnknown, judge(w.api(), devPred(), headSHA, treeSHA).state)
	})

	for name, prefix := range map[string]string{
		"先頭":          "/git/ref/heads/develop",
		"先頭の commit":  "/git/commits/" + devTip,
		"apply の run": "/actions/workflows/",
		"job":         "/actions/runs/",
	} {
		t.Run(name+"を読めなければ unknown", func(t *testing.T) {
			t.Parallel()
			w := okWorld()
			w.broken[prefix] = true
			assert.Equal(t, stateUnknown, judge(w.api(), devPred(), headSHA, treeSHA).state)
		})
	}
}

func Test_result_with(t *testing.T) {
	t.Parallel()

	t.Run("状態と理由だけを差し替え、ほかの欄を保つ", func(t *testing.T) {
		t.Parallel()
		r := result{predecessor: devPred(), state: stateOK, tip: devTip, run: 1, attempt: 2}
		got := r.with(stateFailed, "x")
		assert.Equal(t, result{predecessor: devPred(), state: stateFailed, tip: devTip, run: 1, attempt: 2, reason: "x"}, got)
		assert.Equal(t, stateOK, r.state, "元の値は変えない")
	})
}

func Test_failedOrRerun(t *testing.T) {
	t.Parallel()

	failedWorld := func() *world {
		w := okWorld()
		w.applies["develop/"+devTip] = []run1{{id: 500, attempt: 2, status: "completed", identity: "success", workload: "failure"}}
		return w
	}
	at := ghactions.Apply{RunID: 500, Attempt: 2, HeadSHA: devTip, Completed: true}
	base := result{predecessor: devPred(), tip: devTip}

	t.Run("失敗した attempt が今も唯一の run の最新なら failed", func(t *testing.T) {
		t.Parallel()
		got := failedOrRerun(failedWorld().api(), base, at)
		assert.Equal(t, stateFailed, got.state)
		assert.Equal(t, int64(500), got.run)
		assert.Equal(t, 2, got.attempt)
	})

	t.Run("再実行が始まっていれば running", func(t *testing.T) {
		t.Parallel()
		w := failedWorld()
		w.rerun("develop", devTip, 3, "queued")
		assert.Equal(t, stateRunning, failedOrRerun(w.api(), base, at).state)
	})

	t.Run("run が2件なら unknown", func(t *testing.T) {
		t.Parallel()
		w := failedWorld()
		w.applies["develop/"+devTip] = append(w.applies["develop/"+devTip], run1{id: 501, attempt: 1, status: "completed"})
		assert.Equal(t, stateUnknown, failedOrRerun(w.api(), base, at).state)
	})

	t.Run("run が0件なら running（judge・confirm の0件と同じ）", func(t *testing.T) {
		t.Parallel()
		w := failedWorld()
		w.applies["develop/"+devTip] = []run1{}
		assert.Equal(t, stateRunning, failedOrRerun(w.api(), base, at).state)
	})

	t.Run("別の head の run を返せば unknown", func(t *testing.T) {
		t.Parallel()
		w := failedWorld()
		w.rowHead = map[int]string{1: otherSHA}
		assert.Equal(t, stateUnknown, failedOrRerun(w.api(), base, at).state)
	})

	t.Run("run の一覧を読めなければ unknown", func(t *testing.T) {
		t.Parallel()
		w := failedWorld()
		w.broken["/actions/workflows/"] = true
		assert.Equal(t, stateUnknown, failedOrRerun(w.api(), base, at).state)
	})

	t.Run("judge で失敗を読んだ直後に再実行が始まれば running（verdict を stop にしない）", func(t *testing.T) {
		t.Parallel()
		w := failedWorld()
		w.onJobs = func(w *world) {
			if w.jobReads == 2 {
				w.rerun("develop", devTip, 3, "queued")
			}
		}
		assert.Equal(t, stateRunning, judge(w.api(), devPred(), headSHA, treeSHA).state)
	})

	t.Run("confirm で失敗を読んだ直後に再実行が始まれば running", func(t *testing.T) {
		t.Parallel()
		w := okWorld()
		r := judge(w.api(), devPred(), headSHA, treeSHA)
		require.Equal(t, stateOK, r.state)
		w.applies["develop/"+devTip] = []run1{{id: 500, attempt: 2, status: "completed", identity: "success", workload: "failure"}}
		w.onJobs = func(w *world) {
			if w.jobReads == 4 {
				w.rerun("develop", devTip, 3, "queued")
			}
		}
		assert.Equal(t, stateRunning, confirm(w.api(), r).state)
	})
}

func Test_decide(t *testing.T) {
	t.Parallel()

	both := []predecessor{devPred(), stgPred()}

	t.Run("develop だけが成立すれば、develop で受け付ける", func(t *testing.T) {
		t.Parallel()
		ok, rs, err := decide(okWorld().api(), both, headSHA)
		require.NoError(t, err)
		assert.Equal(t, "develop", ok.branch)
		assert.Equal(t, []string{stateOK, stateAbsent}, states(rs))
	})

	t.Run("staging だけが成立すれば、staging で受け付ける", func(t *testing.T) {
		t.Parallel()
		w := okWorld().withStaging("completed", "success", "success")
		w.applies["develop/"+devTip] = []run1{{id: 500, attempt: 1, status: "completed", identity: "success", workload: "failure"}}
		ok, rs, err := decide(w.api(), both, headSHA)
		require.NoError(t, err)
		assert.Equal(t, "staging", ok.branch)
		assert.Equal(t, int64(600), ok.run)
		assert.Equal(t, []string{stateFailed, stateOK}, states(rs))
	})

	t.Run("両方が成立すれば、宣言の順の最初で受け付ける", func(t *testing.T) {
		t.Parallel()
		ok, _, err := decide(okWorld().withStaging("completed", "success", "success").api(), both, headSHA)
		require.NoError(t, err)
		assert.Equal(t, "develop", ok.branch)
	})

	t.Run("どちらも成立せず、すべて読めれば受け付けない", func(t *testing.T) {
		t.Parallel()
		w := okWorld().withStaging("in_progress", "", "")
		w.applies["develop/"+devTip] = []run1{{id: 500, attempt: 1, status: "completed", identity: "success", workload: "failure"}}
		_, rs, err := decide(w.api(), both, headSHA)
		require.ErrorIs(t, err, errOrder)
		assert.Equal(t, []string{stateFailed, stateRunning}, states(rs))
	})

	t.Run("片方が読めず、他方が成立すれば受け付ける", func(t *testing.T) {
		t.Parallel()
		w := okWorld()
		w.broken["/git/ref/heads/staging"] = true
		ok, rs, err := decide(w.api(), both, headSHA)
		require.NoError(t, err)
		assert.Equal(t, "develop", ok.branch)
		assert.Equal(t, []string{stateOK, stateUnknown}, states(rs))
	})

	t.Run("片方が読めず、他方が成立しなければ読めない誤り（受け付けない、と言い切らない）", func(t *testing.T) {
		t.Parallel()
		w := okWorld()
		w.broken["/git/ref/heads/develop"] = true
		_, rs, err := decide(w.api(), both, headSHA)
		require.ErrorIs(t, err, ghactions.ErrAPI)
		assert.NotErrorIs(t, err, errOrder)
		assert.Equal(t, []string{stateUnknown, stateAbsent}, states(rs))
	})

	t.Run("両方が読めなければ、両方を調べて unknown にし、読めない誤り", func(t *testing.T) {
		t.Parallel()
		w := okWorld()
		w.broken["/git/ref/heads/"] = true
		_, rs, err := decide(w.api(), both, headSHA)
		require.ErrorIs(t, err, ghactions.ErrAPI)
		assert.Equal(t, []string{stateUnknown, stateUnknown}, states(rs))
	})

	t.Run("develop が読めず staging が成立すれば、staging で受け付ける", func(t *testing.T) {
		t.Parallel()
		w := okWorld().withStaging("completed", "success", "success")
		w.broken["/git/ref/heads/develop"] = true
		ok, rs, err := decide(w.api(), both, headSHA)
		require.NoError(t, err)
		assert.Equal(t, "staging", ok.branch)
		assert.Equal(t, []string{stateUnknown, stateOK}, states(rs))
	})

	t.Run("head の commit を読めなければ読めない誤りで、先行をすべて unknown にして読まない", func(t *testing.T) {
		t.Parallel()
		w := okWorld()
		w.broken["/git/commits/"+headSHA] = true
		_, rs, err := decide(w.api(), both, headSHA)
		require.ErrorIs(t, err, ghactions.ErrAPI)
		assert.Equal(t, []string{stateUnknown, stateUnknown}, states(rs))
		assert.Len(t, w.calls, 1)
	})

	t.Run("読み直しで先頭が別の head へ進んでいれば、成立に数えない", func(t *testing.T) {
		t.Parallel()
		w := okWorld()
		next := "7777777777777777777777777777777777777777"
		w.tips["develop"] = []string{devTip, next}
		w.commits[next] = ghactions.Commit{Tree: otherSHA, Parents: []string{devTip, otherSHA}}
		_, rs, err := decide(w.api(), both, headSHA)
		require.ErrorIs(t, err, errOrder)
		assert.Equal(t, []string{stateAbsent, stateAbsent}, states(rs))
	})

	t.Run("先行のどちらかが成立しても、読み直しで変わればほかの先行へ進む", func(t *testing.T) {
		t.Parallel()
		w := okWorld().withStaging("completed", "success", "success")
		w.onRuns = func(w *world) {
			if w.runReads == 1 {
				w.rerun("develop", devTip, 2, "queued")
			}
		}
		ok, rs, err := decide(w.api(), both, headSHA)
		require.NoError(t, err)
		assert.Equal(t, "staging", ok.branch)
		assert.Equal(t, []string{stateRunning, stateOK}, states(rs))
	})
}

// onRunsAt は、run の一覧を n 回目に読んだ直後にだけ f を呼ぶ onRuns を返します。
func onRunsAt(n int, f func(w *world)) func(w *world) {
	return func(w *world) {
		if w.runReads == n {
			f(w)
		}
	}
}

// onJobsAt は、job の一覧を n 回目に読んだ直後にだけ f を呼ぶ onJobs を返します。
func onJobsAt(n int, f func(w *world)) func(w *world) {
	return func(w *world) {
		if w.jobReads == n {
			f(w)
		}
	}
}

func Test_confirm(t *testing.T) {
	t.Parallel()

	ok := func(w *world) result {
		t.Helper()
		r := judge(w.api(), devPred(), headSHA, treeSHA)
		require.Equal(t, stateOK, r.state)
		return r
	}

	t.Run("何も変わっていなければ成立のまま", func(t *testing.T) {
		t.Parallel()
		w := okWorld()
		assert.Equal(t, stateOK, confirm(w.api(), ok(w)).state)
	})

	t.Run("判定の後に再実行が終わって attempt が変われば成立に数えない", func(t *testing.T) {
		t.Parallel()
		w := okWorld()
		r := ok(w)
		w.applies["develop/"+devTip] = []run1{{id: 500, attempt: 2, status: "completed", identity: "success", workload: "success"}}
		assert.Equal(t, stateRunning, confirm(w.api(), r).state)
	})

	t.Run("読み直しの job を読む間に再実行が始まれば、run の一覧の読み直しで成立に数えない", func(t *testing.T) {
		t.Parallel()
		w := okWorld()
		r := ok(w)
		// confirm の LatestApply が run の一覧を読んだ直後
		w.onRuns = onRunsAt(2, func(w *world) { w.rerun("develop", devTip, 2, "queued") })
		got := confirm(w.api(), r)
		assert.Equal(t, stateRunning, got.state)
		assert.Equal(t, 3, w.runReads, "job を読んだ後に run の一覧を読み直す")
	})

	t.Run("読み直しの最後の job を返した直後に再実行が始まれば、その後に読む run の一覧で成立に数えない", func(t *testing.T) {
		t.Parallel()
		w := okWorld()
		r := ok(w)
		// judge の2つと、confirm の2つ目の job の応答の直後
		w.onJobs = onJobsAt(4, func(w *world) { w.rerun("develop", devTip, 2, "queued") })
		assert.Equal(t, stateRunning, confirm(w.api(), r).state)
	})

	t.Run("読み直しで最新の attempt が完了して失敗していれば failed", func(t *testing.T) {
		t.Parallel()
		w := okWorld()
		r := ok(w)
		w.applies["develop/"+devTip] = []run1{{id: 500, attempt: 1, status: "completed", identity: "success", workload: "failure"}}
		assert.Equal(t, stateFailed, confirm(w.api(), r).state)
	})

	t.Run("最後の run の一覧が別の attempt と別の head を同時に返せば unknown（running にしない）", func(t *testing.T) {
		t.Parallel()
		w := okWorld()
		r := ok(w)
		w.rowHead = map[int]string{3: otherSHA}
		w.onRuns = onRunsAt(2, func(w *world) { w.rerun("develop", devTip, 2, "completed") })
		assert.Equal(t, stateUnknown, confirm(w.api(), r).state)
	})

	t.Run("最後の run の一覧を読んだ直後に先頭が進めば、最後の先頭の読み直しで成立に数えない", func(t *testing.T) {
		t.Parallel()
		w := okWorld()
		r := ok(w)
		// confirm の最後の run の一覧の直後
		w.onRuns = onRunsAt(3, func(w *world) { w.tips["develop"] = []string{devTip, otherSHA} })
		assert.Equal(t, stateAbsent, confirm(w.api(), r).state)
	})

	t.Run("最後の run の一覧だけが別の head の run を返せば、成立に数えない", func(t *testing.T) {
		t.Parallel()
		w := okWorld()
		r := ok(w)
		w.rowHead = map[int]string{3: otherSHA}
		assert.Equal(t, stateUnknown, confirm(w.api(), r).state)
	})

	for name, c := range map[string]struct {
		after []run1
		want  string
	}{
		"0件なら running": {[]run1{}, stateRunning},
		"2件なら unknown": {[]run1{{id: 500, attempt: 1, status: "completed"}, {id: 501, attempt: 1, status: "completed"}}, stateUnknown},
	} {
		t.Run("読み直しの run の一覧を返した直後（job の前）に run が"+name, func(t *testing.T) {
			t.Parallel()
			w := okWorld()
			r := ok(w)
			// confirm の LatestApply の run の一覧の直後（job はまだ読んでいない）
			w.onRuns = onRunsAt(2, func(w *world) {
				key := "develop/" + devTip
				w.history[key] = append(w.history[key], w.applies[key]...)
				w.applies[key] = c.after
			})
			assert.Equal(t, c.want, confirm(w.api(), r).state)
		})
	}

	t.Run("読み直しで run が2つに増えていれば unknown", func(t *testing.T) {
		t.Parallel()
		w := okWorld()
		r := ok(w)
		w.applies["develop/"+devTip] = append(w.applies["develop/"+devTip], run1{id: 501, attempt: 1, status: "completed", identity: "success", workload: "success"})
		assert.Equal(t, stateUnknown, confirm(w.api(), r).state)
	})

	for name, prefix := range map[string]string{
		"apply の run": "/actions/workflows/",
		"先頭":          "/git/ref/heads/",
	} {
		t.Run("読み直しで"+name+"を読めなければ unknown", func(t *testing.T) {
			t.Parallel()
			w := okWorld()
			r := ok(w)
			w.broken[prefix] = true
			assert.Equal(t, stateUnknown, confirm(w.api(), r).state)
		})
	}
}

func states(rs []result) []string {
	out := make([]string, 0, len(rs))
	for _, r := range rs {
		out = append(out, r.state)
	}
	return out
}
