package main

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func gateReq() request {
	return request{branch: "admin", owner: testOwner, pr: testPR, head: headSHA, base: baseSHA}
}

func failedWorld() *world {
	w := okWorld()
	w.applies[baseSHA] = []apply{{id: applyRun, attempt: 2, status: "completed", conclusion: "failure", identity: "success", workload: "failure"}}
	return w
}

func Test_gate(t *testing.T) {
	t.Parallel()

	t.Run("base が今の先頭で、apply の最新の attempt が成功し、open な PR が1つなら、評価した組を返す", func(t *testing.T) {
		t.Parallel()
		w := okWorld()
		v, err := gate(w.api(), gateReq())
		require.NoError(t, err)
		assert.Equal(t, normalVerdict(), v)
		assert.Equal(t, 2, w.called("/git/ref/heads/admin"), "L1 と L1′ で2回読む")
	})

	t.Run("L1: 起動の base が今の先頭と違えば受け付けない", func(t *testing.T) {
		t.Parallel()
		w := okWorld()
		w.tips = []string{nextSHA}
		_, err := gate(w.api(), gateReq())
		require.ErrorIs(t, err, errLock)
		assert.Contains(t, err.Error(), "L1:")
		assert.Zero(t, w.called("/pulls"), "L1 で止まり、後を読まない")
	})

	t.Run("L1′: 判定の間に先頭が進めば受け付けない（先の昇格が L3 の前に merge された順序）", func(t *testing.T) {
		t.Parallel()
		w := okWorld()
		w.tips = []string{baseSHA, nextSHA}
		_, err := gate(w.api(), gateReq())
		require.ErrorIs(t, err, errLock)
		assert.Contains(t, err.Error(), "L1′")
	})

	t.Run("L3: ほかに open な PR が在れば受け付けない", func(t *testing.T) {
		t.Parallel()
		w := okWorld()
		w.pulls = append(w.pulls, openPull(13, false))
		_, err := gate(w.api(), gateReq())
		require.ErrorIs(t, err, errLock)
		assert.Contains(t, err.Error(), "L3")
	})

	t.Run("L3: PR の head が起動の後に進んでいれば受け付けない（古い run の再実行）", func(t *testing.T) {
		t.Parallel()
		w := okWorld()
		w.pulls[0].Head.SHA = otherSHA
		_, err := gate(w.api(), gateReq())
		require.ErrorIs(t, err, errLock)
		assert.Contains(t, err.Error(), "L3")
	})

	t.Run("L2: apply が失敗していて承認が無ければ受け付けない", func(t *testing.T) {
		t.Parallel()
		_, err := gate(failedWorld().api(), gateReq())
		require.ErrorIs(t, err, errLock)
		assert.Contains(t, err.Error(), "L2")
	})

	t.Run("L2: 所有者の回復の承認が名指しで在れば recovery で受け付ける", func(t *testing.T) {
		t.Parallel()
		w := failedWorld()
		w.approvals = []approval{{id: 1, title: recoveryTitleOf(baseSHA, applyRun, 2, testPR, headSHA), actor: testOwner}}
		v, err := gate(w.api(), gateReq())
		require.NoError(t, err)
		assert.Equal(t, "recovery", v.Mode)
		assert.Equal(t, 2, v.Attempt)
	})

	t.Run("L4: 先頭が読めなければ errLock でなく読めない誤りにする", func(t *testing.T) {
		t.Parallel()
		w := okWorld()
		w.broken["/git/ref"] = true
		_, err := gate(w.api(), gateReq())
		require.ErrorIs(t, err, errAPI)
		assert.NotErrorIs(t, err, errLock)
	})
}

func Test_applyState(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		applies   []apply
		approvals []approval
		mode      string
		lock      bool
		apiErr    bool
	}{
		"最新の attempt が完了し両方の job が success なら normal": {
			applies: []apply{{id: applyRun, attempt: 1, status: "completed", conclusion: "success", identity: "success", workload: "success"}}, mode: "normal",
		},
		"最新の attempt が実行中なら受け付けない（過去の成功を選び直さない）": {
			applies: []apply{{id: applyRun, attempt: 3, status: "in_progress"}}, lock: true,
		},
		"identity だけが成功し workload が失敗なら、承認が無ければ受け付けない": {
			applies: []apply{{id: applyRun, attempt: 1, status: "completed", conclusion: "failure", identity: "success", workload: "failure"}}, lock: true,
		},
		"run の結論が success でも workload の job が無ければ成功とみなさない": {
			applies: []apply{{id: applyRun, attempt: 1, status: "completed", conclusion: "success", identity: "success"}}, lock: true,
		},
		"apply の run が無ければ受け付けない（0件を成功にしない）": {
			applies: nil, lock: true,
		},
		"同じ sha の push の apply の run が2つなら受け付けない": {
			applies: []apply{
				{id: applyRun, attempt: 1, status: "completed", conclusion: "success", identity: "success", workload: "success"},
				{id: applyRun + 1, attempt: 1, status: "completed", conclusion: "success", identity: "success", workload: "success"},
			}, lock: true,
		},
		"失敗の後に承認が在れば recovery": {
			applies:   []apply{{id: applyRun, attempt: 2, status: "completed", conclusion: "failure", identity: "failure"}},
			approvals: []approval{{id: 1, title: recoveryTitleOf(baseSHA, applyRun, 2, testPR, headSHA), actor: testOwner}},
			mode:      "recovery",
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w := okWorld()
			w.applies = map[string][]apply{baseSHA: tc.applies}
			w.approvals = tc.approvals
			mode, _, err := applyState(w.api(), gateReq(), baseSHA)
			if tc.lock {
				require.ErrorIs(t, err, errLock)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tc.mode, mode)
		})
	}
}

func Test_mergeCheck(t *testing.T) {
	t.Parallel()

	req := request{branch: "admin", owner: testOwner, pr: testPR, head: headSHA, since: "2026-12-12T00:00:00Z"}

	t.Run("受付の組が今も成り立てば、その組を返す", func(t *testing.T) {
		t.Parallel()
		w := okWorld().withArtifact(t, normalVerdict())
		v, err := mergeCheck(w.api(), req)
		require.NoError(t, err)
		assert.Equal(t, normalVerdict(), v)
	})

	cases := map[string]struct {
		mutate func(t *testing.T, w *world)
		want   string
	}{
		"M1: PR の head が進んでいれば merge しない": {
			mutate: func(_ *testing.T, w *world) { w.pulls[0].Head.SHA = otherSHA },
			want:   "M1:",
		},
		"M1: 受付の job が成功していなければ merge しない": {
			mutate: func(_ *testing.T, w *world) { w.gateJobOK = false },
			want:   "M1:",
		},
		"M1: artifact が無ければ merge しない": {
			mutate: func(_ *testing.T, w *world) { w.artifacts = nil },
			want:   "M1:",
		},
		"M1: artifact の組が別の PR のものなら merge しない": {
			mutate: func(t *testing.T, w *world) {
				v := normalVerdict()
				v.PR = 99
				w.withArtifact(t, v)
			},
			want: "M1:",
		},
		"M2: 受付の後に admin が進んでいれば merge しない": {
			mutate: func(_ *testing.T, w *world) { w.tips = []string{nextSHA} },
			want:   "M2:",
		},
		"M3: 受付の後に同じ sha の apply が再試行され、別の attempt が最新なら merge しない": {
			mutate: func(_ *testing.T, w *world) {
				w.applies[baseSHA] = []apply{{id: applyRun, attempt: 2, status: "completed", conclusion: "success", identity: "success", workload: "success"}}
			},
			want: "M3:",
		},
		"M3: 取消・失敗の後の古い緑（評価した attempt が失敗に変わった）なら merge しない": {
			mutate: func(_ *testing.T, w *world) {
				w.applies[baseSHA] = []apply{{id: applyRun, attempt: 1, status: "completed", conclusion: "cancelled", identity: "success", workload: "cancelled"}}
			},
			want: "M3:",
		},
		"M4: apply が待機中なら merge しない": {
			mutate: func(_ *testing.T, w *world) { w.active["queued"] = 1 },
			want:   "M4",
		},
		"M4: apply が実行中なら merge しない": {
			mutate: func(_ *testing.T, w *world) { w.active["in_progress"] = 1 },
			want:   "M4",
		},
		"M4: 窓の中の run が完了していなければ merge しない": {
			mutate: func(_ *testing.T, w *world) {
				w.windowed = []workflowRun{{ID: 801, RunAttempt: 1, Path: ".github/workflows/" + applyWorkflow, Status: "waiting"}}
			},
			want: "M4",
		},
		"M5: ほかに open な PR が在れば merge しない": {
			mutate: func(_ *testing.T, w *world) { w.pulls = append(w.pulls, openPull(13, false)) },
			want:   "M5",
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w := okWorld().withArtifact(t, normalVerdict())
			tc.mutate(t, w)
			_, err := mergeCheck(w.api(), req)
			require.ErrorIs(t, err, errLock)
			assert.Contains(t, err.Error(), tc.want)
		})
	}
}

func Test_sameAttempt(t *testing.T) {
	t.Parallel()

	req := request{branch: "admin", owner: testOwner, pr: testPR, head: headSHA}
	recovery := verdict{PR: testPR, HeadSHA: headSHA, BaseSHA: baseSHA, attemptRef: attemptRef{RunID: applyRun, Attempt: 2, HeadSHA: baseSHA}, Mode: "recovery"}

	t.Run("normal の組で最新の attempt が同じ成功なら通す", func(t *testing.T) {
		t.Parallel()
		require.NoError(t, sameAttempt(okWorld().api(), req, normalVerdict()))
	})

	t.Run("recovery の組で、失敗のままで承認が残っていれば通す", func(t *testing.T) {
		t.Parallel()
		w := failedWorld()
		w.approvals = []approval{{id: 1, title: recoveryTitleOf(baseSHA, applyRun, 2, testPR, headSHA), actor: testOwner}}
		require.NoError(t, sameAttempt(w.api(), req, recovery))
	})

	t.Run("recovery の組で承認が消えていれば通さない", func(t *testing.T) {
		t.Parallel()
		err := sameAttempt(failedWorld().api(), req, recovery)
		require.ErrorIs(t, err, errLock)
	})

	t.Run("recovery の組で apply が成功に変わっていれば通さない（新しい検査で normal から始め直す）", func(t *testing.T) {
		t.Parallel()
		w := okWorld()
		w.applies[baseSHA] = []apply{{id: applyRun, attempt: 2, status: "completed", conclusion: "success", identity: "success", workload: "success"}}
		err := sameAttempt(w.api(), req, recovery)
		require.ErrorIs(t, err, errLock)
	})

	t.Run("mode を読めなければ通さない", func(t *testing.T) {
		t.Parallel()
		v := normalVerdict()
		v.Mode = "other"
		err := sameAttempt(okWorld().api(), req, v)
		require.ErrorIs(t, err, errLock)
	})
}

func Test_gateVerdict(t *testing.T) {
	t.Parallel()

	req := request{branch: "admin", owner: testOwner, pr: testPR, head: headSHA}

	t.Run("同じ head の gate の run のうち run_number の最も大きいものの artifact を読む", func(t *testing.T) {
		t.Parallel()
		w := okWorld().withArtifact(t, normalVerdict())
		w.gateRuns = append([]workflowRun{{ID: 1, RunAttempt: 1, RunNumber: 1, HeadSHA: headSHA, Event: "pull_request", Path: ".github/workflows/" + gateWorkflow, Status: "completed"}}, w.gateRuns...)
		v, err := gateVerdict(w.api(), req)
		require.NoError(t, err)
		assert.Equal(t, normalVerdict(), v)
		assert.Equal(t, 1, w.called("/actions/runs/700/artifacts"))
		assert.Zero(t, w.called("/actions/runs/1/artifacts"))
	})

	t.Run("同じ head の run に event の違う記録が混ざれば、古い run へ進まず読めない誤り", func(t *testing.T) {
		t.Parallel()
		w := okWorld().withArtifact(t, normalVerdict())
		w.gateRuns = append(w.gateRuns, workflowRun{ID: 9, RunAttempt: 1, RunNumber: 9, HeadSHA: headSHA, Event: "push", Path: ".github/workflows/" + gateWorkflow, Status: "completed"})
		_, err := gateVerdict(w.api(), req)
		require.ErrorIs(t, err, errAPI)
	})

	t.Run("gate の run が無ければ受け付けない", func(t *testing.T) {
		t.Parallel()
		w := okWorld()
		w.gateRuns = nil
		_, err := gateVerdict(w.api(), req)
		require.ErrorIs(t, err, errLock)
	})
}

func Test_jobSucceeded(t *testing.T) {
	t.Parallel()

	t.Run("名前の job がちょうど1つ success なら真", func(t *testing.T) {
		t.Parallel()
		ok, err := jobSucceeded(okWorld().api(), applyRun, 1, "apply-admin-workload")
		require.NoError(t, err)
		assert.True(t, ok)
	})

	t.Run("名前の job が無ければ偽", func(t *testing.T) {
		t.Parallel()
		ok, err := jobSucceeded(okWorld().api(), applyRun, 1, "other")
		require.NoError(t, err)
		assert.False(t, ok)
	})

	t.Run("job の一覧を読めなければ誤り", func(t *testing.T) {
		t.Parallel()
		w := okWorld()
		w.broken["/actions/runs/"] = true
		_, err := jobSucceeded(w.api(), applyRun, 1, "apply-admin-workload")
		require.ErrorIs(t, err, errAPI)
	})
}

func Test_readArtifact(t *testing.T) {
	t.Parallel()

	t.Run("attempt の名前の artifact を1つ読み、組を返す", func(t *testing.T) {
		t.Parallel()
		v, err := readArtifact(okWorld().withArtifact(t, normalVerdict()).api(), gateRun, 1)
		require.NoError(t, err)
		assert.Equal(t, normalVerdict(), v)
	})

	t.Run("期限切れの artifact は使わない", func(t *testing.T) {
		t.Parallel()
		w := okWorld().withArtifact(t, normalVerdict())
		w.artifacts[0]["expired"] = true
		_, err := readArtifact(w.api(), gateRun, 1)
		require.ErrorIs(t, err, errLock)
	})

	t.Run("別の run の artifact は使わない", func(t *testing.T) {
		t.Parallel()
		w := okWorld().withArtifact(t, normalVerdict())
		w.artifacts[0]["workflow_run"] = map[string]any{"id": 1}
		_, err := readArtifact(w.api(), gateRun, 1)
		require.ErrorIs(t, err, errLock)
	})

	t.Run("artifact が2つなら使わない", func(t *testing.T) {
		t.Parallel()
		w := okWorld().withArtifact(t, normalVerdict())
		w.artifacts = append(w.artifacts, w.artifacts[0])
		_, err := readArtifact(w.api(), gateRun, 1)
		require.ErrorIs(t, err, errLock)
	})
}

func Test_decodeArtifact(t *testing.T) {
	t.Parallel()

	t.Run("lockFile だけを持つ zip から組を読む", func(t *testing.T) {
		t.Parallel()
		w := okWorld().withArtifact(t, normalVerdict())
		v, err := decodeArtifact(w.zip)
		require.NoError(t, err)
		assert.Equal(t, normalVerdict(), v)
	})

	cases := map[string]func(t *testing.T) []byte{
		"zip でなければ読めない": func(_ *testing.T) []byte { return []byte("not a zip") },
		"別のファイルが混ざれば使わない": func(t *testing.T) []byte {
			return zipOf(t, map[string][]byte{lockFile: []byte(`{}`), "x": []byte("y")})
		},
		"未知の欄があれば使わない": func(t *testing.T) []byte {
			return zipOf(t, map[string][]byte{lockFile: []byte(`{"pr":1,"extra":true}`)})
		},
		"apply の sha が base と違えば使わない": func(t *testing.T) []byte {
			return zipOf(t, map[string][]byte{lockFile: []byte(`{"pr":12,"head_sha":"` + headSHA + `","base_sha":"` + baseSHA + `","apply_run_id":5,"apply_run_attempt":1,"apply_head_sha":"` + otherSHA + `","mode":"normal"}`)})
		},
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, err := decodeArtifact(body(t))
			require.Error(t, err)
		})
	}
}
