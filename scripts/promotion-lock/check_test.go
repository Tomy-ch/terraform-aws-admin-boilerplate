package main

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func gateReq() request {
	return request{branch: "admin", owner: testOwner, pr: testPR, head: headSHA, base: baseSHA}
}

func mergeReq() request {
	return request{branch: "admin", owner: testOwner, pr: testPR, head: headSHA, since: testSince}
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

	t.Run("L1′: PR の一覧を読んだ直後に先の昇格が merge されて先頭が進めば受け付けない", func(t *testing.T) {
		t.Parallel()
		w := okWorld()
		w.onPulls = func(w *world) { w.tips = []string{nextSHA} }
		_, err := gate(w.api(), gateReq())
		require.ErrorIs(t, err, errLock)
		assert.Contains(t, err.Error(), "L1′")
		var order []string
		for _, c := range w.calls {
			switch {
			case strings.Contains(c, "/git/ref/heads/admin"):
				order = append(order, "tip")
			case strings.Contains(c, "/pulls?"):
				order = append(order, "pulls")
			}
		}
		assert.Equal(t, []string{"tip", "pulls", "tip"}, order, "先頭 → 一覧 → 先頭の順に読む")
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
		jobs      map[string][]job
		approvals []approval
		mode      string
		lock      bool
	}{
		"最新の attempt が完了し両方の job が success なら normal": {
			applies: []apply{{id: applyRun, attempt: 1, status: "completed", conclusion: "success", identity: "success", workload: "success"}}, mode: "normal",
		},
		"最新の attempt が実行中なら受け付けない（過去の成功を選び直さない）": {
			applies: []apply{{id: applyRun, attempt: 3, status: "in_progress"}}, lock: true,
		},
		"旧い attempt が成功でも、最新の attempt が取消なら受け付けない": {
			applies: []apply{{id: applyRun, attempt: 2, status: "completed", conclusion: "cancelled", identity: "success", workload: "cancelled"}},
			jobs:    map[string][]job{key(applyRun, 1): {{Name: "apply-admin-identity", Status: "completed", Conclusion: "success", RunAttempt: 1}, {Name: "apply-admin-workload", Status: "completed", Conclusion: "success", RunAttempt: 1}}},
			lock:    true,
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
			for k, v := range tc.jobs {
				w.jobs[k] = v
			}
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

	t.Run("受付の組が今も成り立てば、その組を返す", func(t *testing.T) {
		t.Parallel()
		w := okWorld().withArtifact(t, normalVerdict())
		v, err := mergeCheck(w.api(), mergeReq())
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
			mutate: func(_ *testing.T, w *world) { w.jobs[key(gateRun, 1)][0].Conclusion = "failure" },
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
		"M4: 窓の外の apply が待機中なら merge しない": {
			mutate: func(_ *testing.T, w *world) { w.active["waiting"] = 1 },
			want:   "M4",
		},
		"M4: 窓の中の run が完了していなければ merge しない": {
			mutate: func(_ *testing.T, w *world) {
				w.windowed = []workflowRun{{ID: 801, RunAttempt: 1, Path: ".github/workflows/" + applyWorkflow, Status: "in_progress"}}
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
			_, err := mergeCheck(w.api(), mergeReq())
			require.ErrorIs(t, err, errLock)
			assert.Contains(t, err.Error(), tc.want)
		})
	}
}

func Test_sameAttempt(t *testing.T) {
	t.Parallel()

	recovery := verdict{PR: testPR, HeadSHA: headSHA, BaseSHA: baseSHA, attemptRef: attemptRef{RunID: applyRun, Attempt: 2, HeadSHA: baseSHA}, Mode: "recovery"}

	t.Run("normal の組で最新の attempt が同じ成功なら通す", func(t *testing.T) {
		t.Parallel()
		require.NoError(t, sameAttempt(okWorld().api(), mergeReq(), normalVerdict()))
	})

	t.Run("recovery の組で、失敗のままで承認が残っていれば通す", func(t *testing.T) {
		t.Parallel()
		w := failedWorld()
		w.approvals = []approval{{id: 1, title: recoveryTitleOf(baseSHA, applyRun, 2, testPR, headSHA), actor: testOwner}}
		require.NoError(t, sameAttempt(w.api(), mergeReq(), recovery))
	})

	t.Run("recovery の組で承認が消えていれば通さない", func(t *testing.T) {
		t.Parallel()
		require.ErrorIs(t, sameAttempt(failedWorld().api(), mergeReq(), recovery), errLock)
	})

	t.Run("recovery の組で apply が成功に変わっていれば通さない（新しい検査で normal から始め直す）", func(t *testing.T) {
		t.Parallel()
		w := okWorld()
		w.applies[baseSHA] = []apply{{id: applyRun, attempt: 2, status: "completed", conclusion: "success", identity: "success", workload: "success"}}
		require.ErrorIs(t, sameAttempt(w.api(), mergeReq(), recovery), errLock)
	})

	t.Run("mode を読めなければ通さない", func(t *testing.T) {
		t.Parallel()
		v := normalVerdict()
		v.Mode = "other"
		require.ErrorIs(t, sameAttempt(okWorld().api(), mergeReq(), v), errLock)
	})
}

func Test_gateVerdict(t *testing.T) {
	t.Parallel()

	t.Run("run_number の最も大きい run の、最新の attempt の artifact を読む（応答の順に依らない）", func(t *testing.T) {
		t.Parallel()
		for _, order := range [][]int{{0, 1}, {1, 0}} {
			w := okWorld()
			rs := []workflowRun{gateRunOf(1, 1, 1), gateRunOf(gateRun, 3, 2)}
			w.gateRuns = []workflowRun{rs[order[0]], rs[order[1]]}
			w.jobs[key(1, 1)] = []job{{Name: gateJob, Status: "completed", Conclusion: "success", RunAttempt: 1}}
			w.jobs[key(gateRun, 2)] = []job{{Name: gateJob, Status: "completed", Conclusion: "success", RunAttempt: 2}}
			old := normalVerdict()
			old.HeadSHA = otherSHA
			w.artifacts = []artifact{artifactOf(t, 901, 1, 1, old), artifactOf(t, 902, gateRun, 1, old), artifactOf(t, 903, gateRun, 2, normalVerdict())}
			v, err := gateVerdict(w.api(), mergeReq())
			require.NoError(t, err)
			assert.Equal(t, normalVerdict(), v)
			assert.Equal(t, 1, w.called("/actions/artifacts/903/zip"))
			assert.Zero(t, w.called("/actions/artifacts/901/zip"))
			assert.Zero(t, w.called("/actions/artifacts/902/zip"))
		}
	})

	t.Run("新しい run の受付が取り消されていれば、古い成功の run へ戻らない", func(t *testing.T) {
		t.Parallel()
		w := okWorld().withArtifact(t, normalVerdict())
		w.gateRuns = []workflowRun{gateRunOf(gateRun+1, 9, 1), gateRunOf(gateRun, 3, 1)}
		w.jobs[key(gateRun+1, 1)] = []job{{Name: gateJob, Status: "completed", Conclusion: "cancelled", RunAttempt: 1}}
		_, err := gateVerdict(w.api(), mergeReq())
		require.ErrorIs(t, err, errLock)
		assert.Zero(t, w.called("/zip"))
	})

	t.Run("同じ run の最新の attempt の受付が取り消されていれば、旧い attempt の成功へ戻らない", func(t *testing.T) {
		t.Parallel()
		w := okWorld().withArtifact(t, normalVerdict())
		w.gateRuns = []workflowRun{gateRunOf(gateRun, 3, 2)}
		w.jobs[key(gateRun, 2)] = []job{{Name: gateJob, Status: "completed", Conclusion: "cancelled", RunAttempt: 2}}
		_, err := gateVerdict(w.api(), mergeReq())
		require.ErrorIs(t, err, errLock)
		assert.Equal(t, 1, w.called("/actions/runs/700/attempts/2/jobs"))
		assert.Zero(t, w.called("/actions/runs/700/attempts/1/jobs"))
		assert.Zero(t, w.called("/actions/runs/700/artifacts"), "取り消された job を見た時点で、artifact の一覧へ進まない")
		assert.Zero(t, w.called("/zip"))
	})

	t.Run("同じ head の run に event の違う記録が混ざれば、古い run へ進まず読めない誤り", func(t *testing.T) {
		t.Parallel()
		w := okWorld().withArtifact(t, normalVerdict())
		bad := gateRunOf(9, 9, 1)
		bad.Event = "push"
		w.gateRuns = append(w.gateRuns, bad)
		_, err := gateVerdict(w.api(), mergeReq())
		require.ErrorIs(t, err, errAPI)
	})

	t.Run("受付の job の一覧を読めなければ、拒否でなく読めない誤り", func(t *testing.T) {
		t.Parallel()
		w := okWorld().withArtifact(t, normalVerdict())
		w.broken["/actions/runs/700/attempts"] = true
		_, err := gateVerdict(w.api(), mergeReq())
		require.ErrorIs(t, err, errAPI)
		assert.NotErrorIs(t, err, errLock)
	})

	t.Run("gate の run が無ければ受け付けない", func(t *testing.T) {
		t.Parallel()
		w := okWorld()
		w.gateRuns = nil
		_, err := gateVerdict(w.api(), mergeReq())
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

	t.Run("正当な空の一覧なら偽", func(t *testing.T) {
		t.Parallel()
		ok, err := jobSucceeded(api{g: &fixed{body: `{"total_count": 0, "jobs": []}`}, base: testBase}, applyRun, 1, "apply-admin-workload")
		require.NoError(t, err)
		assert.False(t, ok)
	})

	t.Run("名前の job が無ければ偽", func(t *testing.T) {
		t.Parallel()
		ok, err := jobSucceeded(okWorld().api(), applyRun, 1, "other")
		require.NoError(t, err)
		assert.False(t, ok)
	})

	for name, body := range map[string]string{
		"jobs が null":               `{"total_count": 0, "jobs": null}`,
		"jobs が無い":                  `{"total_count": 0}`,
		"total_count が無い":           `{"jobs": []}`,
		"件数が total_count と違う":       `{"total_count": 2, "jobs": [{"name": "x", "status": "completed", "conclusion": "success", "run_attempt": 1}]}`,
		"完了した job の conclusion が無い": `{"total_count": 1, "jobs": [{"name": "x", "status": "completed", "run_attempt": 1}]}`,
		"job の run_attempt が無い":     `{"total_count": 1, "jobs": [{"name": "x", "status": "completed", "conclusion": "success"}]}`,
		"job の name が無い":            `{"total_count": 1, "jobs": [{"status": "completed", "conclusion": "success", "run_attempt": 1}]}`,
		"job の status が無い":          `{"total_count": 1, "jobs": [{"name": "x", "conclusion": "success", "run_attempt": 1}]}`,
		"同じ名前の job が2つ":             `{"total_count": 2, "jobs": [{"name": "x", "status": "completed", "conclusion": "success", "run_attempt": 1}, {"name": "x", "status": "completed", "conclusion": "failure", "run_attempt": 1}]}`,
		"対象の job の attempt が問いと違う":  `{"total_count": 1, "jobs": [{"name": "x", "status": "completed", "conclusion": "success", "run_attempt": 2}]}`,
	} {
		t.Run(name+"なら読めない誤り", func(t *testing.T) {
			t.Parallel()
			_, err := jobSucceeded(api{g: &fixed{body: body}, base: testBase}, applyRun, 1, "x")
			require.ErrorIs(t, err, errAPI)
		})
	}

	t.Run("次の頁があれば読めない誤り", func(t *testing.T) {
		t.Parallel()
		_, err := jobSucceeded(api{g: &fixed{body: `{"total_count": 0, "jobs": []}`, next: "https://x/2"}, base: testBase}, applyRun, 1, "x")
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

	t.Run("期限切れの artifact は zip を読まずに使わない", func(t *testing.T) {
		t.Parallel()
		w := okWorld().withArtifact(t, normalVerdict())
		w.artifacts[0].expired = true
		_, err := readArtifact(w.api(), gateRun, 1)
		require.ErrorIs(t, err, errLock)
		assert.Zero(t, w.called("/zip"))
	})

	t.Run("artifact の id が無ければ、zip を読まずに読めない誤り", func(t *testing.T) {
		t.Parallel()
		w := okWorld().withArtifact(t, normalVerdict())
		w.artifacts[0].id = 0
		_, err := readArtifact(w.api(), gateRun, 1)
		require.ErrorIs(t, err, errAPI)
		assert.Zero(t, w.called("/zip"))
	})

	t.Run("artifact が2つなら使わない", func(t *testing.T) {
		t.Parallel()
		w := okWorld().withArtifact(t, normalVerdict())
		second := w.artifacts[0]
		second.id = 901
		w.artifacts = append(w.artifacts, second)
		_, err := readArtifact(w.api(), gateRun, 1)
		require.ErrorIs(t, err, errLock)
	})

	t.Run("別の run の artifact は使わない", func(t *testing.T) {
		t.Parallel()
		body := `{"total_count": 1, "artifacts": [{"id": 9, "name": "promotion-lock-1", "expired": false, "workflow_run": {"id": 1}}]}`
		_, err := readArtifact(api{g: &fixed{body: body}, base: testBase}, gateRun, 1)
		require.ErrorIs(t, err, errLock)
	})

	for name, body := range map[string]string{
		"artifacts が null":      `{"total_count": 0, "artifacts": null}`,
		"件数が total_count と違う":   `{"total_count": 2, "artifacts": []}`,
		"expired が無い":           `{"total_count": 1, "artifacts": [{"id": 9, "name": "promotion-lock-1", "workflow_run": {"id": 700}}]}`,
		"expired が null":        `{"total_count": 1, "artifacts": [{"id": 9, "name": "promotion-lock-1", "expired": null, "workflow_run": {"id": 700}}]}`,
		"workflow_run が無い":      `{"total_count": 1, "artifacts": [{"id": 9, "name": "promotion-lock-1", "expired": false}]}`,
		"id が無い":                `{"total_count": 1, "artifacts": [{"name": "promotion-lock-1", "expired": false, "workflow_run": {"id": 700}}]}`,
		"name が無い":              `{"total_count": 1, "artifacts": [{"id": 9, "expired": false, "workflow_run": {"id": 700}}]}`,
		"workflow_run の id が無い": `{"total_count": 1, "artifacts": [{"id": 9, "name": "promotion-lock-1", "expired": false, "workflow_run": {}}]}`,
	} {
		t.Run(name+"なら読めない誤り", func(t *testing.T) {
			t.Parallel()
			_, err := readArtifact(api{g: &fixed{body: body}, base: testBase}, gateRun, 1)
			require.ErrorIs(t, err, errAPI)
		})
	}
}

func Test_decodeArtifact(t *testing.T) {
	t.Parallel()

	good := `{"pr":12,"head_sha":"` + headSHA + `","base_sha":"` + baseSHA + `","apply_run_id":500,"apply_run_attempt":1,"apply_head_sha":"` + baseSHA + `","mode":"normal"}`

	t.Run("lockFile だけを持つ zip から組を読む", func(t *testing.T) {
		t.Parallel()
		v, err := decodeArtifact(zipOf(t, map[string][]byte{lockFile: []byte(good)}))
		require.NoError(t, err)
		assert.Equal(t, normalVerdict(), v)
	})

	t.Run("zip でなければ読めない誤り", func(t *testing.T) {
		t.Parallel()
		_, err := decodeArtifact([]byte("not a zip"))
		require.ErrorIs(t, err, errAPI)
	})

	cases := map[string]func(t *testing.T) []byte{
		"空の zip": func(t *testing.T) []byte { return zipOf(t, map[string][]byte{}) },
		"別のファイルが混ざる": func(t *testing.T) []byte {
			return zipOf(t, map[string][]byte{lockFile: []byte(good), "x": []byte("y")})
		},
		"有効な組に未知の欄が1つだけ在る": func(t *testing.T) []byte {
			return zipOf(t, map[string][]byte{lockFile: []byte(good[:len(good)-1] + `,"extra":true}`)})
		},
		"JSON が null": func(t *testing.T) []byte { return zipOf(t, map[string][]byte{lockFile: []byte(`null`)}) },
		"必須の値が欠ける": func(t *testing.T) []byte {
			return zipOf(t, map[string][]byte{lockFile: []byte(`{"pr":12,"mode":"normal"}`)})
		},
		"apply の sha が base と違う": func(t *testing.T) []byte {
			return zipOf(t, map[string][]byte{lockFile: []byte(strings.Replace(good, `"apply_head_sha":"`+baseSHA, `"apply_head_sha":"`+otherSHA, 1))})
		},
	}
	for name, body := range cases {
		t.Run(name+"なら受け付けない", func(t *testing.T) {
			t.Parallel()
			_, err := decodeArtifact(body(t))
			require.ErrorIs(t, err, errLock)
		})
	}
}
