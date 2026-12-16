package main

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"terraform-aws-boilerplate/scripts/lib/ghactions"
)

func testAPI(t *testing.T, w *world) ghactions.API {
	t.Helper()

	api, err := githubAPI(w.deps(), testRepo)
	require.NoError(t, err)

	return api
}

func Test_runApprover(t *testing.T) {
	t.Parallel()

	const path = "/repos/o/r/actions/runs/7/approvals"
	for name, c := range map[string]struct {
		body string
		want string
	}{
		"environment の承認者":        {`[{"state":"approved","environments":[{"name":"sandbox-ops-apply"}],"user":{"login":"owner"}}]`, "owner"},
		"2人の承認者は、重ねずに名前の順につなぐ":    {`[{"state":"approved","environments":[{"name":"sandbox-ops-apply"}],"user":{"login":"b"}},{"state":"approved","environments":[{"name":"sandbox-ops-apply"}],"user":{"login":"a"}},{"state":"approved","environments":[{"name":"sandbox-ops-apply"}],"user":{"login":"b"}}]`, "a,b"},
		"ほかの environment の拒否は見ない": {`[{"state":"rejected","environments":[{"name":"dev-ops-apply"}],"user":{"login":"x"}},{"state":"approved","environments":[{"name":"sandbox-ops-apply"}],"user":{"login":"owner"}}]`, "owner"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			w := newWorld(t)
			w.github[path] = c.body
			got, err := runApprover(testAPI(t, w), "7", "sandbox-ops-apply")
			require.NoError(t, err)
			assert.Equal(t, c.want, got)
		})
	}

	for name, body := range map[string]string{
		"承認が無い":                 `[]`,
		"ほかの environment の承認だけ": `[{"state":"approved","environments":[{"name":"sandbox-ops-approve"}],"user":{"login":"owner"}}]`,
		"拒否が在る":                 `[{"state":"approved","environments":[{"name":"sandbox-ops-apply"}],"user":{"login":"a"}},{"state":"rejected","environments":[{"name":"sandbox-ops-apply"}],"user":{"login":"b"}}]`,
		"承認者が無い":                `[{"state":"approved","environments":[{"name":"sandbox-ops-apply"}],"user":{}}]`,
	} {
		t.Run(name+"なら errNotApproved", func(t *testing.T) {
			t.Parallel()

			w := newWorld(t)
			w.github[path] = body
			_, err := runApprover(testAPI(t, w), "7", "sandbox-ops-apply")
			require.ErrorIs(t, err, errNotApproved)
		})
	}

	t.Run("読めなければ errGitHub", func(t *testing.T) {
		t.Parallel()

		_, err := runApprover(testAPI(t, newWorld(t)), "8", "sandbox-ops-apply")
		require.ErrorIs(t, err, errGitHub)
	})

	t.Run("数字でない run の ID は、読まずに errUsage", func(t *testing.T) {
		t.Parallel()

		_, err := runApprover(testAPI(t, newWorld(t)), "../x", "sandbox-ops-apply")
		require.ErrorIs(t, err, errUsage)
	})
}

func Test_readRun(t *testing.T) {
	t.Parallel()

	t.Run("同じ repository の run を読む", func(t *testing.T) {
		t.Parallel()

		w := newWorld(t)
		w.setRun("7", "ops-apply abc", "in_progress", "")
		got, err := readRun(testAPI(t, w), "7", testRepo)
		require.NoError(t, err)
		assert.Equal(t, "ops-apply abc", got.DisplayTitle)
		assert.Equal(t, "in_progress", got.Status)
	})

	t.Run("ほかの repository の run は errNotApproved", func(t *testing.T) {
		t.Parallel()

		w := newWorld(t)
		w.setRun("7", "t", "completed", "success")
		_, err := readRun(testAPI(t, w), "7", "o/other")
		require.ErrorIs(t, err, errNotApproved)
	})

	t.Run("読めなければ errGitHub", func(t *testing.T) {
		t.Parallel()

		_, err := readRun(testAPI(t, newWorld(t)), "7", testRepo)
		require.ErrorIs(t, err, errGitHub)
	})

	t.Run("数字でない run の ID は errUsage", func(t *testing.T) {
		t.Parallel()

		_, err := readRun(testAPI(t, newWorld(t)), "x", testRepo)
		require.ErrorIs(t, err, errUsage)
	})
}

func Test_opsWorkflowPath(t *testing.T) {
	t.Parallel()

	t.Run("env の ops-migrate の workflow の path を返す", func(t *testing.T) {
		t.Parallel()

		assert.Equal(t, ".github/workflows/ops-migrate-log-archive.yaml", opsWorkflowPath("log-archive"))
	})
}

func Test_fromOpsWorkflow(t *testing.T) {
	t.Parallel()

	ok := ghRun{Event: "workflow_dispatch", RunAttempt: 1, Path: testWorkflowPath}
	t.Run("env の workflow の最初の attempt の workflow_dispatch の run なら真", func(t *testing.T) {
		t.Parallel()

		assert.True(t, fromOpsWorkflow(ok, "sandbox"))
	})

	for name, mutate := range map[string]func(*ghRun){
		"event が push":       func(r *ghRun) { r.Event = "push" },
		"run_attempt が 2":    func(r *ghRun) { r.RunAttempt = 2 },
		"run_attempt が無い":    func(r *ghRun) { r.RunAttempt = 0 },
		"ほかの env の workflow": func(r *ghRun) { r.Path = ".github/workflows/ops-migrate-dev.yaml" },
		"path が無い":           func(r *ghRun) { r.Path = "" },
	} {
		t.Run(name+"なら偽", func(t *testing.T) {
			t.Parallel()

			r := ok
			mutate(&r)
			assert.False(t, fromOpsWorkflow(r, "sandbox"))
		})
	}
}

func Test_titleMatches(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		title string
		lines []string
		want  bool
	}{
		"apply の題にちょうど当たる":                  {"ops-apply sandbox e-1 d v1", nil, true},
		"approve の行の digest の集合が同じ（順は問わない）": {"ops-approve sandbox e-1 d v1 l2 l1", []string{"l1", "l2"}, true},
		"digest と版 ID を2組持つ題":               {"ops-apply sandbox e-1 d v1 d2 v2", nil, false},
		"版 ID が違う":                          {"ops-apply sandbox e-1 d v2", nil, false},
		"実行 ID が違う":                         {"ops-apply sandbox e-2 d v1", nil, false},
		"env が違う":                           {"ops-apply dev e-1 d v1", nil, false},
		"種類が違う":                             {"ops-approve sandbox e-1 d v1", nil, false},
		"行の digest が足りない":                   {"ops-approve sandbox e-1 d v1 l1", []string{"l1", "l2"}, false},
		"余分な行の digest":                      {"ops-approve sandbox e-1 d v1 l1 l2 l3", []string{"l1", "l2"}, false},
		"重複した行の digest":                     {"ops-approve sandbox e-1 d v1 l1 l1", []string{"l1", "l1"}, false},
		"区切りが空白1つでない":                       {"ops-apply  sandbox e-1 d v1", nil, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			kind := strings.Fields(c.title)[0]
			if name == "種類が違う" {
				kind = "ops-apply"
			}
			assert.Equal(t, c.want, titleMatches(c.title, kind, "sandbox", "e-1", "d", "v1", c.lines))
		})
	}
}

func Test_buildApproval(t *testing.T) {
	t.Parallel()

	setup := func(t *testing.T) (*world, manifest, string, string) {
		t.Helper()
		w := newWorld(t)
		d, v := w.plan(t)

		return w, w.manifest(t), d, v
	}
	build := func(t *testing.T, w *world, m manifest, d, v, approve string) (approvalRecord, error) {
		t.Helper()

		return buildApproval(testAPI(t, w), m, d, v, "sandbox", testRepo, applyRun, approve)
	}

	t.Run("apply の承認と、approve の行の再確認を、manifest と行の digest に結び付けて組む", func(t *testing.T) {
		t.Parallel()

		w, m, d, v := setup(t)
		got, err := build(t, w, m, d, v, approveRun)
		require.NoError(t, err)
		ld, err := lineDigest(m.Lines[1])
		require.NoError(t, err)
		assert.Equal(t, approvalRecord{
			ManifestDigest: d, VersionID: v, Environment: "sandbox-ops-apply", RunID: applyRun, Approver: "owner",
			Reconfirmations: []reconfirmation{{Line: 2, LineDigest: ld, RunID: approveRun, Approver: "owner"}},
		}, got)
	})

	t.Run("approve の行が無ければ再確認の run を読まない", func(t *testing.T) {
		t.Parallel()

		w, m, d, v := setup(t)
		m.Lines = m.Lines[:1]
		got, err := build(t, w, m, d, v, "")
		require.NoError(t, err)
		assert.Empty(t, got.Reconfirmations)
	})

	for name, c := range map[string]struct {
		mutate  func(*testing.T, *world, manifest, string, string)
		approve string
	}{
		"apply の run の題が版 ID を持たない": {func(_ *testing.T, w *world, _ manifest, d, _ string) {
			w.setRun(applyRun, "ops-apply "+d, "in_progress", "")
		}, approveRun},
		"apply の run の題が digest を持たない": {func(_ *testing.T, w *world, _ manifest, _, v string) {
			w.setRun(applyRun, "ops-apply "+v, "in_progress", "")
		}, approveRun},
		"apply の run の題が正しく、status だけが実行中でない": {func(t *testing.T, w *world, _ manifest, _, _ string) {
			apply, _ := w.titles(t)
			w.setRun(applyRun, apply, "completed", "cancelled")
		}, approveRun},
		"apply の承認が無い": {func(_ *testing.T, w *world, _ manifest, _, _ string) {
			w.github["/repos/o/r/actions/runs/"+applyRun+"/approvals"] = `[]`
		}, approveRun},
		"apply の run の event が workflow_dispatch でない": {func(t *testing.T, w *world, _ manifest, _, _ string) {
			w.setRunField(t, applyRun, "event", "push")
		}, approveRun},
		"apply の run の workflow が env の ops-migrate の workflow でない": {func(t *testing.T, w *world, _ manifest, _, _ string) {
			w.setRunField(t, applyRun, "path", ".github/workflows/ops-migrate-dev.yaml")
		}, approveRun},
		"再確認の run の event が workflow_dispatch でない": {func(t *testing.T, w *world, _ manifest, _, _ string) {
			w.setRunField(t, approveRun, "event", "push")
		}, approveRun},
		"再確認の run が再実行の attempt": {func(t *testing.T, w *world, _ manifest, _, _ string) {
			w.setRunField(t, approveRun, "run_attempt", 2)
		}, approveRun},
		"再確認の run の workflow が apply と別": {func(t *testing.T, w *world, _ manifest, _, _ string) {
			w.setRunField(t, approveRun, "path", ".github/workflows/admin-recovery-approve.yaml")
		}, approveRun},
		"apply の run の応答に event が無い": {func(t *testing.T, w *world, _ manifest, _, _ string) {
			w.dropRunField(t, applyRun, "event")
		}, approveRun},
		"apply の run の応答に run_attempt が無い": {func(t *testing.T, w *world, _ manifest, _, _ string) {
			w.dropRunField(t, applyRun, "run_attempt")
		}, approveRun},
		"apply の run の応答に path が無い": {func(t *testing.T, w *world, _ manifest, _, _ string) {
			w.dropRunField(t, applyRun, "path")
		}, approveRun},
		"再確認 の run の応答に event が無い": {func(t *testing.T, w *world, _ manifest, _, _ string) {
			w.dropRunField(t, approveRun, "event")
		}, approveRun},
		"再確認 の run の応答に run_attempt が無い": {func(t *testing.T, w *world, _ manifest, _, _ string) {
			w.dropRunField(t, approveRun, "run_attempt")
		}, approveRun},
		"再確認 の run の応答に path が無い": {func(t *testing.T, w *world, _ manifest, _, _ string) {
			w.dropRunField(t, approveRun, "path")
		}, approveRun},
		"再確認の run が無い":           {func(*testing.T, *world, manifest, string, string) {}, ""},
		"再確認の run が apply の run": {func(*testing.T, *world, manifest, string, string) {}, applyRun},
		"再確認の run の承認が無い": {func(_ *testing.T, w *world, _ manifest, _, _ string) {
			w.github["/repos/o/r/actions/runs/"+approveRun+"/approvals"] = `[]`
		}, approveRun},
		"再確認の run の題の行の digest だけが違う": {func(t *testing.T, w *world, _ manifest, _, _ string) {
			_, approve := w.titles(t)
			words := strings.Fields(approve)
			words[len(words)-1] = strings.Repeat("0", 64)
			w.setRun(approveRun, strings.Join(words, " "), "completed", "success")
		}, approveRun},
		"再確認の run の題の manifest の digest だけが違う（別の manifest の再確認）": {func(t *testing.T, w *world, _ manifest, _, _ string) {
			_, approve := w.titles(t)
			words := strings.Fields(approve)
			words[3] = strings.Repeat("0", 64)
			w.setRun(approveRun, strings.Join(words, " "), "completed", "success")
		}, approveRun},
		"再確認の run の題が正しく、status だけが終わっていない": {func(t *testing.T, w *world, _ manifest, _, _ string) {
			_, approve := w.titles(t)
			w.setRun(approveRun, approve, "in_progress", "success")
		}, approveRun},
		"再確認の run の題が正しく、conclusion だけが失敗": {func(t *testing.T, w *world, _ manifest, _, _ string) {
			_, approve := w.titles(t)
			w.setRun(approveRun, approve, "completed", "failure")
		}, approveRun},
		"再確認の run の題が正しく、repository だけがほかの run": {func(t *testing.T, w *world, _ manifest, _, _ string) {
			_, approve := w.titles(t)
			body, _ := json.Marshal(map[string]any{"display_title": approve, "status": "completed", "conclusion": "success", "repository": map[string]any{"full_name": "o/x"}})
			w.github["/repos/o/r/actions/runs/"+approveRun] = string(body)
		}, approveRun},
	} {
		t.Run(name+"なら errNotApproved", func(t *testing.T) {
			t.Parallel()

			w, m, d, v := setup(t)
			c.mutate(t, w, m, d, v)
			_, err := build(t, w, m, d, v, c.approve)
			require.ErrorIs(t, err, errNotApproved)
		})
	}

	t.Run("再確認の run を読めなければ errGitHub", func(t *testing.T) {
		t.Parallel()

		w, m, d, v := setup(t)
		delete(w.github, "/repos/o/r/actions/runs/"+approveRun)
		_, err := build(t, w, m, d, v, approveRun)
		require.ErrorIs(t, err, errGitHub)
	})
}

func Test_checkApproval(t *testing.T) {
	t.Parallel()

	w := newWorld(t)
	d, v := w.plan(t)
	m := w.manifest(t)
	ld, err := lineDigest(m.Lines[1])
	require.NoError(t, err)
	good := approvalRecord{
		ManifestDigest: d, VersionID: v, Environment: "sandbox-ops-apply", RunID: applyRun, Approver: "owner",
		Reconfirmations: []reconfirmation{{Line: 2, LineDigest: ld, RunID: approveRun, Approver: "owner"}},
	}

	t.Run("同じ組の apply の承認で、approve の行の再確認をすべて含めば通る", func(t *testing.T) {
		t.Parallel()

		require.NoError(t, checkApproval(good, m, d, v, "sandbox"))
	})

	for name, mutate := range map[string]func(*approvalRecord){
		"違う digest":      func(r *approvalRecord) { r.ManifestDigest = strings.Repeat("1", 64) },
		"違う版 ID":         func(r *approvalRecord) { r.VersionID = "v9" },
		"違う environment": func(r *approvalRecord) { r.Environment = "sandbox-ops-plan" },
		"run が無い":        func(r *approvalRecord) { r.RunID = "" },
		"承認者が無い":         func(r *approvalRecord) { r.Approver = "" },
		"再確認が欠ける":        func(r *approvalRecord) { r.Reconfirmations = nil },
		"再確認の行の digest が違う": func(r *approvalRecord) {
			r.Reconfirmations = []reconfirmation{{Line: 2, LineDigest: "x", RunID: approveRun, Approver: "o"}}
		},
		"approve でない行の再確認": func(r *approvalRecord) {
			r.Reconfirmations = append(r.Reconfirmations, reconfirmation{Line: 1, LineDigest: ld, RunID: approveRun, Approver: "o"})
		},
		"同じ行の再確認が2つ": func(r *approvalRecord) { r.Reconfirmations = append(r.Reconfirmations, r.Reconfirmations[0]) },
		"再確認の承認者が無い": func(r *approvalRecord) {
			r.Reconfirmations = []reconfirmation{{Line: 2, LineDigest: ld, RunID: approveRun}}
		},
		"再確認の run が apply の run": func(r *approvalRecord) { r.Reconfirmations[0].RunID = applyRun },
	} {
		t.Run(name+"なら errNotApproved", func(t *testing.T) {
			t.Parallel()

			r := good
			r.Reconfirmations = append([]reconfirmation(nil), good.Reconfirmations...)
			mutate(&r)
			require.ErrorIs(t, checkApproval(r, m, d, v, "sandbox"), errNotApproved)
		})
	}

	two := m
	two.Lines = slices.Clone(m.Lines)
	two.Lines[0].Action = actionApprove
	ld1, err := lineDigest(two.Lines[0])
	require.NoError(t, err)
	pair := func(runs [2]string, lines [2]int, digests [2]string) approvalRecord {
		r := good
		r.Reconfirmations = []reconfirmation{
			{Line: lines[0], LineDigest: digests[0], RunID: runs[0], Approver: "owner"},
			{Line: lines[1], LineDigest: digests[1], RunID: runs[1], Approver: "owner"},
		}

		return r
	}
	t.Run("2つの approve の行の再確認が1つの run の、行の順の記録なら通る", func(t *testing.T) {
		t.Parallel()

		require.NoError(t, checkApproval(pair([2]string{approveRun, approveRun}, [2]int{1, 2}, [2]string{ld1, ld}), two, d, v, "sandbox"))
	})

	t.Run("2つの approve の行の再確認が別々の run なら errNotApproved", func(t *testing.T) {
		t.Parallel()

		require.ErrorIs(t, checkApproval(pair([2]string{approveRun, "303"}, [2]int{1, 2}, [2]string{ld1, ld}), two, d, v, "sandbox"), errNotApproved)
	})

	t.Run("再確認が行の順に並ばなければ errNotApproved", func(t *testing.T) {
		t.Parallel()

		require.ErrorIs(t, checkApproval(pair([2]string{approveRun, approveRun}, [2]int{2, 1}, [2]string{ld, ld1}), two, d, v, "sandbox"), errNotApproved)
	})
}

func Test_reconfirmRun(t *testing.T) {
	t.Parallel()

	setup := func(t *testing.T) (*world, manifest, string, string, []string) {
		t.Helper()
		w := newWorld(t)
		d, v := w.plan(t)
		m := w.manifest(t)
		ld, err := lineDigest(m.Lines[1])
		require.NoError(t, err)

		return w, m, d, v, []string{ld}
	}

	t.Run("正しい再確認の run の承認者を返す", func(t *testing.T) {
		t.Parallel()

		w, m, d, v, digests := setup(t)
		got, err := reconfirmRun(testAPI(t, w), m, d, v, "sandbox", testRepo, applyRun, approveRun, digests)
		require.NoError(t, err)
		assert.Equal(t, "owner", got)
	})

	for name, run := range map[string]string{"無い": "", "apply の run と同じ": applyRun} {
		t.Run("再確認の run が"+name+"なら、読まずに errNotApproved", func(t *testing.T) {
			t.Parallel()

			w, m, d, v, digests := setup(t)
			_, err := reconfirmRun(testAPI(t, w), m, d, v, "sandbox", testRepo, applyRun, run, digests)
			require.ErrorIs(t, err, errNotApproved)
		})
	}

	t.Run("行の digest の集合が違えば errNotApproved", func(t *testing.T) {
		t.Parallel()

		w, m, d, v, _ := setup(t)
		_, err := reconfirmRun(testAPI(t, w), m, d, v, "sandbox", testRepo, applyRun, approveRun, []string{strings.Repeat("0", 64)})
		require.ErrorIs(t, err, errNotApproved)
	})
}
