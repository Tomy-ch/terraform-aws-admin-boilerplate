package main

import (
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

func Test_runTitle(t *testing.T) {
	t.Parallel()

	t.Run("run の表示の題を返す", func(t *testing.T) {
		t.Parallel()

		w := newWorld(t)
		w.github["/repos/o/r/actions/runs/7"] = `{"display_title":"ops-approve abc"}`
		got, err := runTitle(testAPI(t, w), "7")
		require.NoError(t, err)
		assert.Equal(t, "ops-approve abc", got)
	})

	t.Run("読めなければ errGitHub", func(t *testing.T) {
		t.Parallel()

		_, err := runTitle(testAPI(t, newWorld(t)), "7")
		require.ErrorIs(t, err, errGitHub)
	})

	t.Run("数字でない run の ID は errUsage", func(t *testing.T) {
		t.Parallel()

		_, err := runTitle(testAPI(t, newWorld(t)), "x")
		require.ErrorIs(t, err, errUsage)
	})
}

func Test_buildApproval(t *testing.T) {
	t.Parallel()

	setup := func(t *testing.T) (*world, manifest, string, string) {
		t.Helper()
		w := newWorld(t)
		d, v := w.plan(t)

		return w, w.manifest(t), d, v
	}

	t.Run("apply の承認と、approve の行の再確認を、行の digest に結び付けて組む", func(t *testing.T) {
		t.Parallel()

		w, m, d, v := setup(t)
		got, err := buildApproval(testAPI(t, w), m, d, v, "sandbox", applyRun, approveRun)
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
		got, err := buildApproval(testAPI(t, w), m, d, v, "sandbox", applyRun, "")
		require.NoError(t, err)
		assert.Empty(t, got.Reconfirmations)
	})

	for name, c := range map[string]struct {
		mutate     func(*world)
		approveRun string
	}{
		"apply の承認が無い":                {func(w *world) { w.github["/repos/o/r/actions/runs/"+applyRun+"/approvals"] = `[]` }, approveRun},
		"再確認の run が無い":                {func(*world) {}, ""},
		"再確認の run の承認が無い":             {func(w *world) { w.github["/repos/o/r/actions/runs/"+approveRun+"/approvals"] = `[]` }, approveRun},
		"再確認の run の題が行の digest を含まない": {func(w *world) { w.github["/repos/o/r/actions/runs/"+approveRun] = `{"display_title":"x"}` }, approveRun},
		"apply の承認を再確認に使う":            {func(*world) {}, applyRun},
	} {
		t.Run(name+"なら errNotApproved", func(t *testing.T) {
			t.Parallel()

			w, m, d, v := setup(t)
			c.mutate(w)
			_, err := buildApproval(testAPI(t, w), m, d, v, "sandbox", applyRun, c.approveRun)
			require.ErrorIs(t, err, errNotApproved)
		})
	}

	t.Run("再確認の run の題を読めなければ errGitHub", func(t *testing.T) {
		t.Parallel()

		w, m, d, v := setup(t)
		delete(w.github, "/repos/o/r/actions/runs/"+approveRun)
		_, err := buildApproval(testAPI(t, w), m, d, v, "sandbox", applyRun, approveRun)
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
	} {
		t.Run(name+"なら errNotApproved", func(t *testing.T) {
			t.Parallel()

			r := good
			r.Reconfirmations = append([]reconfirmation(nil), good.Reconfirmations...)
			mutate(&r)
			require.ErrorIs(t, checkApproval(r, m, d, v, "sandbox"), errNotApproved)
		})
	}

}
