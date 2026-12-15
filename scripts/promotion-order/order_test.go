package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"terraform-aws-boilerplate/scripts/lib/ghactions"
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

	t.Run("両方が読めなければ読めない誤り", func(t *testing.T) {
		t.Parallel()
		w := okWorld()
		w.broken["/git/ref/heads/"] = true
		_, _, err := decide(w.api(), both, headSHA)
		require.ErrorIs(t, err, ghactions.ErrAPI)
	})

	t.Run("head の commit を読めなければ読めない誤りで、先行を判定しない", func(t *testing.T) {
		t.Parallel()
		w := okWorld()
		w.broken["/git/commits/"+headSHA] = true
		_, rs, err := decide(w.api(), both, headSHA)
		require.ErrorIs(t, err, ghactions.ErrAPI)
		assert.Empty(t, rs)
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

	t.Run("読み直しで apply の最新の attempt が変わっていれば、成立に数えない", func(t *testing.T) {
		t.Parallel()
		w := okWorld()
		w.onRead["develop"] = func(w *world) {
			if w.reads["develop"] == 2 {
				w.applies["develop/"+devTip] = []run1{{id: 500, attempt: 2, status: "completed", identity: "success", workload: "success"}}
			}
		}
		_, rs, err := decide(w.api(), both, headSHA)
		require.ErrorIs(t, err, errOrder)
		assert.Equal(t, stateRunning, rs[0].state)
	})

	t.Run("読み直しで再実行が始まっていれば、成立に数えない", func(t *testing.T) {
		t.Parallel()
		w := okWorld()
		w.onRead["develop"] = func(w *world) {
			if w.reads["develop"] == 2 {
				w.applies["develop/"+devTip] = []run1{{id: 500, attempt: 2, status: "queued"}}
			}
		}
		_, rs, err := decide(w.api(), both, headSHA)
		require.ErrorIs(t, err, errOrder)
		assert.Equal(t, stateRunning, rs[0].state)
	})
}

func states(rs []result) []string {
	out := make([]string, 0, len(rs))
	for _, r := range rs {
		out = append(out, r.state)
	}
	return out
}
