package main

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"terraform-aws-boilerplate/scripts/lib/cientry"
	"terraform-aws-boilerplate/scripts/lib/ghactions"
)

func roots(id, wl string) map[cientry.Root]string {
	return map[cientry.Root]string{cientry.RootIdentity: id, cientry.RootWorkload: wl}
}

func Test_readEvidence(t *testing.T) {
	t.Parallel()

	t.Run("完了した attempt の job の一覧を1回読み、root ごとの成否を返す", func(t *testing.T) {
		t.Parallel()
		w := okWorld(env, "develop", tipSHA)
		w.jobs["apply-dev-workload"] = "failure"
		ev, err := readEvidence(w.api(), "develop", tipSHA, factsOf(t, s1(env), env, true))
		require.NoError(t, err)
		assert.Equal(t, evidence{tip: tipSHA, run: 500, attempt: 1, status: "completed", roots: roots(stateSuccess, stateNotSuccess)}, ev)
		assert.Equal(t, 1, w.jobsCalls())
	})

	for conclusion, want := range map[string]string{"failure": stateNotSuccess, "cancelled": stateNotSuccess, "skipped": stateNotSuccess, "timed_out": stateNotSuccess, "action_required": stateNotSuccess, "success": stateSuccess} {
		t.Run("完了した attempt の workload の job が "+conclusion+" なら "+want, func(t *testing.T) {
			t.Parallel()
			w := okWorld(env, "develop", tipSHA)
			w.jobs["apply-dev-workload"] = conclusion
			ev, err := readEvidence(w.api(), "develop", tipSHA, factsOf(t, s1(env), env, true))
			require.NoError(t, err)
			assert.Equal(t, want, ev.roots[cientry.RootWorkload])
		})
	}

	for _, conclusion := range []string{"in_progress", "neutral"} {
		t.Run("完了した attempt の workload の job が "+conclusion+" なら読めない誤り", func(t *testing.T) {
			t.Parallel()
			w := okWorld(env, "develop", tipSHA)
			w.jobs["apply-dev-workload"] = conclusion
			_, err := readEvidence(w.api(), "develop", tipSHA, factsOf(t, s1(env), env, true))
			require.ErrorIs(t, err, ghactions.ErrAPI)
		})
	}

	t.Run("完了した attempt の job の一覧が空なら両 root が absent", func(t *testing.T) {
		t.Parallel()
		w := okWorld(env, "develop", tipSHA)
		w.jobs = map[string]string{}
		ev, err := readEvidence(w.api(), "develop", tipSHA, factsOf(t, s1(env), env, true))
		require.NoError(t, err)
		assert.Equal(t, roots(stateAbsent, stateAbsent), ev.roots)
	})

	t.Run("ほかの job だけが在れば absent", func(t *testing.T) {
		t.Parallel()
		w := okWorld(env, "develop", tipSHA)
		w.jobs = map[string]string{"apply-root-check": "failure", "apply-dev-identity": "success"}
		ev, err := readEvidence(w.api(), "develop", tipSHA, factsOf(t, s1(env), env, true))
		require.NoError(t, err)
		assert.Equal(t, roots(stateSuccess, stateAbsent), ev.roots)
	})

	for _, status := range []string{"in_progress", "queued", "requested", "waiting", "pending"} {
		t.Run("status が "+status+" なら両 root を running とし、job の一覧を読まない", func(t *testing.T) {
			t.Parallel()
			w := okWorld(env, "develop", tipSHA)
			w.runs[0].status = status
			ev, err := readEvidence(w.api(), "develop", tipSHA, factsOf(t, s1(env), env, true))
			require.NoError(t, err)
			assert.Equal(t, roots(stateRunning, stateRunning), ev.roots)
			assert.Equal(t, status, ev.status)
			assert.Zero(t, w.jobsCalls())
		})
	}

	t.Run("知らない status は失敗", func(t *testing.T) {
		t.Parallel()
		w := okWorld(env, "develop", tipSHA)
		w.runs[0].status = "action_required"
		_, err := readEvidence(w.api(), "develop", tipSHA, factsOf(t, s1(env), env, true))
		require.ErrorIs(t, err, errStatus)
		assert.Zero(t, w.jobsCalls())
	})

	t.Run("run が0件なら ErrNoApply", func(t *testing.T) {
		t.Parallel()
		w := okWorld(env, "develop", tipSHA)
		w.runs = nil
		_, err := readEvidence(w.api(), "develop", tipSHA, factsOf(t, s1(env), env, true))
		require.ErrorIs(t, err, ghactions.ErrNoApply)
	})

	t.Run("問う先頭の SHA が run の記録と違えば、その run を証拠にしない", func(t *testing.T) {
		t.Parallel()
		w := okWorld(env, "develop", tipSHA)
		_, err := readEvidence(w.api(), "develop", otherTip, factsOf(t, s1(env), env, true))
		require.ErrorIs(t, err, ghactions.ErrNoApply)
		assert.Zero(t, w.jobsCalls())
	})

	t.Run("run が2件なら ErrManyApplies", func(t *testing.T) {
		t.Parallel()
		w := okWorld(env, "develop", tipSHA)
		w.runs = append(w.runs, runRow{id: 501, attempt: 1, status: "completed", sha: tipSHA})
		_, err := readEvidence(w.api(), "develop", tipSHA, factsOf(t, s1(env), env, true))
		require.ErrorIs(t, err, ghactions.ErrManyApplies)
	})

	type broken struct{ mutate func(w *world) }
	for name, c := range map[string]broken{
		"REST が読めない":      {mutate: func(w *world) { w.broken = map[string]bool{"/actions/workflows/": true} }},
		"job の一覧の件数が合わない": {mutate: func(w *world) { w.jobsBody = `{"total_count": 3, "jobs": []}` }},
		"同名の apply の job が2件": {mutate: func(w *world) {
			w.jobsBody = `{"total_count": 2, "jobs": [{"name": "apply-dev-workload", "status": "completed", "conclusion": "success", "run_attempt": 1}, {"name": "apply-dev-workload", "status": "completed", "conclusion": "success", "run_attempt": 1}]}`
		}},
		"run の記録が問いと違う": {mutate: func(w *world) { w.runs[0].sha, w.runs[0].forced = otherTip, true }},
	} {
		t.Run(""+name+"なら読めない誤り", func(t *testing.T) {
			t.Parallel()
			w := okWorld(env, "develop", tipSHA)
			c.mutate(w)
			_, err := readEvidence(w.api(), "develop", tipSHA, factsOf(t, s1(env), env, true))
			require.ErrorIs(t, err, ghactions.ErrAPI)
		})
	}

	t.Run("admin と dev は、宣言から解いた workflow と job の名前で問う", func(t *testing.T) {
		t.Parallel()
		for e, branch := range map[string]string{"admin": "admin", "dev": "develop"} {
			w := okWorld(e, branch, tipSHA)
			ev, err := readEvidence(w.api(), branch, tipSHA, factsOf(t, s1(e), e, true))
			require.NoError(t, err)
			assert.Equal(t, roots(stateSuccess, stateSuccess), ev.roots)
			assert.Contains(t, w.calls[0], "/actions/workflows/"+namesOf(e).applyWF+"/runs?")
		}
	})

	t.Run("prd の先行（develop）の成功は production の root の成功に代わらない", func(t *testing.T) {
		t.Parallel()
		w := okWorld("prd", "production", tipSHA)
		w.jobs["apply-prd-workload"] = "failure"
		base := factsOf(t, s1("prd"), "prd", true)
		ev, err := readEvidence(w.api(), "production", tipSHA, base)
		require.NoError(t, err)
		_, err = judge(base, factsOf(t, s1("prd").workloadJobs("prd", "classes = [\"wl\"]"), "prd", false), ev)
		require.ErrorIs(t, err, errAllowB)
		for _, c := range w.calls {
			assert.NotContains(t, c, "develop")
			assert.NotContains(t, c, "staging")
		}
	})

	t.Run("admin の回復の承認は admin の root の成功に代わらない", func(t *testing.T) {
		t.Parallel()
		w := okWorld("admin", "admin", tipSHA)
		w.jobs["apply-admin-workload"] = "failure"
		base := factsOf(t, s1("admin"), "admin", true)
		ev, err := readEvidence(w.api(), "admin", tipSHA, base)
		require.NoError(t, err)
		_, err = judge(base, factsOf(t, s1("admin").workloadJobs("admin", "classes = [\"wl\"]"), "admin", false), ev)
		require.ErrorIs(t, err, errAllowB, "許可を外す候補")
		_, err = judge(base, factsOf(t, s1("admin"), "admin", false), ev)
		require.NoError(t, err, "許可を残す候補")
		for _, c := range w.calls {
			assert.NotContains(t, c, "admin-recovery-approve")
		}
	})
}

func Test_confirm(t *testing.T) {
	t.Parallel()

	read := func(t *testing.T, w *world) (evidence, treeFacts) {
		t.Helper()
		base := factsOf(t, s1(env), env, true)
		ev, err := readEvidence(w.api(), "develop", tipSHA, base)
		require.NoError(t, err)
		return ev, base
	}

	t.Run("証拠と先頭が変わらなければ受け付ける。証拠を読んだ後に先頭を読む", func(t *testing.T) {
		t.Parallel()
		w := okWorld(env, "develop", tipSHA)
		ev, base := read(t, w)
		w.calls = nil
		require.NoError(t, confirm(w.api(), "develop", ev, base))
		require.Len(t, w.calls, 3)
		assert.Contains(t, w.calls[0], "/runs?")
		assert.Contains(t, w.calls[1], "/jobs?")
		assert.Contains(t, w.calls[2], "/git/ref/heads/develop")
	})

	for name, mutate := range map[string]func(w *world){
		"判定の間に先頭が進む":                func(w *world) { w.tips = []string{otherTip} },
		"attempt が増える":              func(w *world) { w.runs[0].attempt = 2 },
		"job の結果が変わる":               func(w *world) { w.jobs["apply-dev-workload"] = "failure" },
		"run の id だけが変わる":           func(w *world) { w.runs[0].id = 501 },
		"読み直しで未完了から完了へ変わる（job を読む）": nil,
	} {
		t.Run(name+"なら拒む", func(t *testing.T) {
			t.Parallel()
			w := okWorld(env, "develop", tipSHA)
			if mutate == nil {
				w.runs[0].status = "in_progress"
			}
			ev, base := read(t, w)
			if mutate == nil {
				w.runs[0].status = "completed"
			} else {
				mutate(w)
			}
			require.ErrorIs(t, confirm(w.api(), "develop", ev, base), errMoved)
		})
	}

	t.Run("両 root が running のまま status だけ queued から in_progress へ変われば拒む", func(t *testing.T) {
		t.Parallel()
		w := okWorld(env, "develop", tipSHA)
		w.runs[0].status = "queued"
		ev, base := read(t, w)
		w.runs[0].status = "in_progress"
		require.ErrorIs(t, confirm(w.api(), "develop", ev, base), errMoved)
	})

	t.Run("読み直しで run が無くなれば、その誤りを返す", func(t *testing.T) {
		t.Parallel()
		w := okWorld(env, "develop", tipSHA)
		ev, base := read(t, w)
		w.runs = nil
		err := confirm(w.api(), "develop", ev, base)
		require.ErrorIs(t, err, ghactions.ErrNoApply)
		assert.True(t, strings.Contains(err.Error(), "読み直し"))
	})
}
