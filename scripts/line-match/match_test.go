package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"terraform-aws-boilerplate/scripts/lib/checksdecl"
	"terraform-aws-boilerplate/scripts/lib/ghactions"
)

const lineBranch = "release/v1"

var (
	shaM, shaP, shaH, shaC, shaCP = sha("a"), sha("b"), sha("c"), sha("d"), sha("e")
	treeM, treeP                  = sha("1"), sha("2")
)

func pullsURL() string { return base + "/commits/" + shaM + "/pulls?per_page=100" }
func runsURL() string {
	return base + "/actions/workflows/pr-gate.yaml/runs?event=pull_request&head_sha=" + shaH + "&per_page=100"
}
func artifactsURL(attempt string) string {
	return base + "/actions/runs/7/artifacts?per_page=100&name=gate-evidence-" + attempt
}
func jobsURL() string    { return base + "/actions/runs/7/attempts/1/jobs?per_page=100" }
func compareURL() string { return base + "/compare/" + shaP + "..." + shaM }

func filesJSON(t *testing.T, files ...map[string]any) string {
	t.Helper()
	list := make([]any, 0, len(files))
	for _, f := range files {
		list = append(list, f)
	}
	return mustJSON(t, map[string]any{"files": list})
}

func goodEvidence() Evidence {
	return Evidence{Version: 1, Repository: repoName, RunID: 7, RunAttempt: 1, PR: 5, BaseRef: lineBranch, BaseSHA: shaCP,
		HeadSHA: shaH, CheckedSHA: shaC, CheckedTree: treeM, Parent: shaCP, ParentTree: treeP}
}

func runJSON(id int, attempt int, created, conclusion string) map[string]any {
	return map[string]any{"id": id, "run_attempt": attempt, "head_sha": shaH, "event": "pull_request", "path": gateWorkflow,
		"status": "completed", "conclusion": conclusion, "created_at": created,
		"pull_requests": []any{map[string]any{"number": 5, "base": map[string]any{"ref": lineBranch, "sha": shaCP}}}}
}

func jobJSON(name, conclusion string) map[string]any {
	return map[string]any{"name": name, "status": "completed", "conclusion": conclusion, "run_attempt": 1}
}

// scenario は、照合が成り立つ一式の応答を返します。各テストが一部を壊す。
func scenario(t *testing.T) *fakeGetter {
	t.Helper()
	f := &fakeGetter{bodies: map[string]string{
		pullsURL(): mustJSON(t, []any{map[string]any{"number": 5, "merged_at": "2026-12-20T00:10:00Z", "merge_commit_sha": shaM,
			"base": map[string]any{"ref": lineBranch}, "head": map[string]any{"sha": shaH}}}),
		runsURL():                         mustJSON(t, map[string]any{"total_count": 1, "workflow_runs": []any{runJSON(7, 1, "2026-12-20T00:00:00Z", "success")}}),
		artifactsURL("1"):                 mustJSON(t, map[string]any{"total_count": 1, "artifacts": []any{map[string]any{"id": 9, "name": "gate-evidence-1", "expired": false, "size_in_bytes": 512}}}),
		base + "/actions/artifacts/9/zip": zipOf(t, map[string]string{evidenceFile: mustJSON(t, goodEvidence())}),
		base + "/git/commits/" + shaC: mustJSON(t, map[string]any{"sha": shaC, "tree": map[string]any{"sha": treeM},
			"parents": []any{map[string]any{"sha": shaCP}, map[string]any{"sha": shaH}}}),
		base + "/git/commits/" + shaCP: mustJSON(t, map[string]any{"sha": shaCP, "tree": map[string]any{"sha": treeP}, "parents": []any{}}),
		jobsURL(): mustJSON(t, map[string]any{"total_count": 3, "jobs": []any{
			jobJSON("call-a / x", "success"), jobJSON("call-a / y", "success"), jobJSON("call-b / z", "success")}}),
		base + "/git/commits/" + shaM: commitJSON(t, shaM, treeM, shaP, shaH),
		base + "/git/commits/" + shaP: commitJSON(t, shaP, treeP),
		compareURL():                  filesJSON(t, map[string]any{"filename": "usecases/x/main.tf"}),
	}}
	return f
}

func commitJSON(t *testing.T, s, tree string, parents ...string) string {
	t.Helper()
	ps := make([]any, 0, len(parents))
	for _, p := range parents {
		ps = append(ps, map[string]any{"sha": p})
	}
	return mustJSON(t, map[string]any{"sha": s, "tree": map[string]any{"sha": tree}, "parents": ps})
}

// workflows は、検査の workflow の定義です（a は2つの job、b は1つ）。
var workflows = map[string]string{
	"a.yaml": "jobs:\n  x:\n    runs-on: u\n  y:\n    runs-on: u\n",
	"b.yaml": "jobs:\n  z:\n    runs-on: u\n",
}

func readWorkflow(name string) ([]byte, error) {
	b, ok := workflows[name]
	if !ok {
		return nil, os.ErrNotExist
	}
	return []byte(b), nil
}

func in() matchInput {
	return matchInput{sha: shaM, branch: lineBranch, workflow: readWorkflow, sleep: func(time.Duration) {}, waitTries: 2,
		reuse: []checksdecl.Check{{Name: "a", Workflow: "a.yaml"}, {Name: "b", Workflow: "b.yaml"}}}
}

func Test_matchPush(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()
		f := scenario(t)
		r := matchPush(api(f), repoName, in())
		require.Equal(t, catMatch, r.Category, r.Detail)
		assert.Equal(t, 5, r.PR)
		assert.Equal(t, int64(7), r.RunID)
		assert.True(t, *r.TreeMatch)
		assert.True(t, *r.ParentMatch)
		assert.Equal(t, map[string]string{"a": "success", "b": "success"}, r.Checks)
		assert.Equal(t, []string{"call-a / x=success", "call-a / y=success"}, r.Children["a"], "子 job の結果を記録する")
		assert.Equal(t, shaCP, r.RunBaseSHA)
		assert.Equal(t, 2, f.reads[runsURL()], "照合の最後に run の一覧を読み直す")
	})

	t.Run("照合が成り立たない分類", func(t *testing.T) {
		t.Parallel()
		cases := map[string]struct {
			mod  func(t *testing.T, f *fakeGetter, i *matchInput)
			want string
		}{
			"線を作った push": {func(_ *testing.T, _ *fakeGetter, i *matchInput) { i.created = true }, catLineCreated},
			"定義を変える変更": {func(t *testing.T, f *fakeGetter, _ *matchInput) {
				f.bodies[compareURL()] = filesJSON(t, map[string]any{"filename": "docs/x.md"}, map[string]any{"filename": ".github/workflows/pr-gate.yaml"})
			}, catDefinition},
			"改名の前の path が定義に当たる": {func(t *testing.T, f *fakeGetter, _ *matchInput) {
				f.bodies[compareURL()] = filesJSON(t, map[string]any{"filename": "docs/moved.go", "previous_filename": "scripts/ci-gate/judge.go"})
			}, catDefinition},
			"差分が上限に届いて読み切れない": {func(t *testing.T, f *fakeGetter, _ *matchInput) {
				files := make([]map[string]any, compareFileLimit)
				for i := range files {
					files[i] = map[string]any{"filename": fmt.Sprintf("docs/%d.md", i)}
				}
				f.bodies[compareURL()] = filesJSON(t, files...)
			}, catDiffTooLarge},
			"push の commit が merge でない": {func(t *testing.T, f *fakeGetter, _ *matchInput) {
				f.bodies[base+"/git/commits/"+shaM] = commitJSON(t, shaM, treeM, shaP)
			}, catNoPR},
			"merge した Pull Request が無い": {func(t *testing.T, f *fakeGetter, _ *matchInput) {
				f.bodies[pullsURL()] = mustJSON(t, []any{map[string]any{"number": 5, "merged_at": nil, "merge_commit_sha": shaM,
					"base": map[string]any{"ref": lineBranch}, "head": map[string]any{"sha": shaH}}})
			}, catNoPR},
			"別の線へ merge した Pull Request": {func(t *testing.T, f *fakeGetter, _ *matchInput) {
				f.bodies[pullsURL()] = mustJSON(t, []any{map[string]any{"number": 5, "merged_at": "x", "merge_commit_sha": shaM,
					"base": map[string]any{"ref": "release/v0"}, "head": map[string]any{"sha": shaH}}})
			}, catNoPR},
			"gate の run が無い": {func(t *testing.T, f *fakeGetter, _ *matchInput) {
				f.bodies[runsURL()] = mustJSON(t, map[string]any{"total_count": 0, "workflow_runs": []any{}})
			}, catNoRun},
			"別の Pull Request の同じ head の run だけ": {func(t *testing.T, f *fakeGetter, _ *matchInput) {
				r := runJSON(7, 1, "2026-12-20T00:00:00Z", "success")
				r["pull_requests"] = []any{map[string]any{"number": 6, "base": map[string]any{"ref": lineBranch, "sha": shaP}}}
				f.bodies[runsURL()] = mustJSON(t, map[string]any{"total_count": 1, "workflow_runs": []any{r}})
			}, catNoRun},
			"base を付け替えた run だけ": {func(t *testing.T, f *fakeGetter, _ *matchInput) {
				r := runJSON(7, 1, "2026-12-20T00:00:00Z", "success")
				r["pull_requests"] = []any{map[string]any{"number": 5, "base": map[string]any{"ref": "release/v0", "sha": shaP}}}
				f.bodies[runsURL()] = mustJSON(t, map[string]any{"total_count": 1, "workflow_runs": []any{r}})
			}, catNoRun},
			"最後の run が同じ時刻に2つ": {func(t *testing.T, f *fakeGetter, _ *matchInput) {
				f.bodies[runsURL()] = mustJSON(t, map[string]any{"total_count": 2, "workflow_runs": []any{
					runJSON(7, 1, "2026-12-20T00:00:00Z", "success"), runJSON(8, 1, "2026-12-20T00:00:00Z", "success")}})
			}, catRunAmbiguous},
			"最後の run の attempt が失敗": {func(t *testing.T, f *fakeGetter, _ *matchInput) {
				f.bodies[runsURL()] = mustJSON(t, map[string]any{"total_count": 2, "workflow_runs": []any{
					runJSON(6, 1, "2026-12-19T00:00:00Z", "success"), runJSON(7, 1, "2026-12-20T00:00:00Z", "failure")}})
			}, catRunNotSuccess},
			"最後の run が取り消された": {func(t *testing.T, f *fakeGetter, _ *matchInput) {
				f.bodies[runsURL()] = mustJSON(t, map[string]any{"total_count": 1, "workflow_runs": []any{runJSON(7, 1, "2026-12-20T00:00:00Z", "cancelled")}})
			}, catRunNotSuccess},
			"証拠の artifact が無い": {func(t *testing.T, f *fakeGetter, _ *matchInput) {
				f.bodies[artifactsURL("1")] = mustJSON(t, map[string]any{"total_count": 0, "artifacts": []any{}})
			}, catNoEvidence},
			"証拠の artifact が期限切れ": {func(t *testing.T, f *fakeGetter, _ *matchInput) {
				f.bodies[artifactsURL("1")] = mustJSON(t, map[string]any{"total_count": 1, "artifacts": []any{map[string]any{"id": 9, "name": "gate-evidence-1", "expired": true}}})
			}, catNoEvidence},
			"証拠の artifact が重複": {func(t *testing.T, f *fakeGetter, _ *matchInput) {
				f.bodies[artifactsURL("1")] = mustJSON(t, map[string]any{"total_count": 2, "artifacts": []any{
					map[string]any{"id": 9, "name": "gate-evidence-1", "expired": false}, map[string]any{"id": 10, "name": "gate-evidence-1", "expired": false}}})
			}, catNoEvidence},
			"証拠の attempt が run と違う": {func(t *testing.T, f *fakeGetter, _ *matchInput) {
				e := goodEvidence()
				e.RunAttempt = 2
				f.bodies[base+"/actions/artifacts/9/zip"] = zipOf(t, map[string]string{evidenceFile: mustJSON(t, e)})
			}, catEvidenceBroken},
			"証拠の申告と、API で読んだ検査の commit の木が違う": {func(t *testing.T, f *fakeGetter, _ *matchInput) {
				f.bodies[base+"/git/commits/"+shaC] = mustJSON(t, map[string]any{"sha": shaC, "tree": map[string]any{"sha": sha("9")},
					"parents": []any{map[string]any{"sha": shaCP}, map[string]any{"sha": shaH}}})
			}, catEvidenceBroken},
			"検査の commit の第2親が head でない": {func(t *testing.T, f *fakeGetter, _ *matchInput) {
				f.bodies[base+"/git/commits/"+shaC] = mustJSON(t, map[string]any{"sha": shaC, "tree": map[string]any{"sha": treeM},
					"parents": []any{map[string]any{"sha": shaCP}, map[string]any{"sha": sha("f")}}})
			}, catEvidenceBroken},
			"検査の commit を読めない": {func(_ *testing.T, f *fakeGetter, _ *matchInput) {
				delete(f.bodies, base+"/git/commits/"+shaC)
			}, catNoEvidence},
			"木が違う": {func(t *testing.T, f *fakeGetter, _ *matchInput) {
				f.bodies[base+"/git/commits/"+shaM] = commitJSON(t, shaM, sha("8"), shaP, shaH)
			}, catTreeMismatch},
			"第1親の木が違う": {func(t *testing.T, f *fakeGetter, _ *matchInput) {
				f.bodies[base+"/git/commits/"+shaP] = commitJSON(t, shaP, sha("7"))
			}, catParentMismatch},
			"再利用する検査の子 job が失敗": {func(t *testing.T, f *fakeGetter, _ *matchInput) {
				f.bodies[jobsURL()] = mustJSON(t, map[string]any{"total_count": 3, "jobs": []any{jobJSON("call-a / x", "failure"), jobJSON("call-a / y", "success"), jobJSON("call-b / z", "success")}})
			}, catChecksMissing},
			"再利用する検査が skipped": {func(t *testing.T, f *fakeGetter, _ *matchInput) {
				f.bodies[jobsURL()] = mustJSON(t, map[string]any{"total_count": 3, "jobs": []any{jobJSON("call-a / x", "skipped"), jobJSON("call-a / y", "success"), jobJSON("call-b / z", "success")}})
			}, catChecksMissing},
			"再利用する検査の job が無い": {func(t *testing.T, f *fakeGetter, _ *matchInput) {
				f.bodies[jobsURL()] = mustJSON(t, map[string]any{"total_count": 1, "jobs": []any{jobJSON("call-b / z", "success")}})
			}, catChecksMissing},
			"job の一覧を読み切れない": {func(t *testing.T, f *fakeGetter, _ *matchInput) {
				f.bodies[jobsURL()] = mustJSON(t, map[string]any{"total_count": 5, "jobs": []any{jobJSON("call-a / x", "success"), jobJSON("call-b / z", "success")}})
			}, catAPIError},
			"照合の間に最新の run が変わった": {func(t *testing.T, f *fakeGetter, _ *matchInput) {
				first := f.bodies[runsURL()]
				second := mustJSON(t, map[string]any{"total_count": 2, "workflow_runs": []any{
					runJSON(7, 1, "2026-12-20T00:00:00Z", "success"), runJSON(8, 1, "2026-12-20T00:05:00Z", "success")}})
				f.after = map[string][]string{runsURL(): {first, second}}
			}, catRunChanged},
			"子 job の1つだけが欠ける（兄弟は成功）": {func(t *testing.T, f *fakeGetter, _ *matchInput) {
				f.bodies[jobsURL()] = mustJSON(t, map[string]any{"total_count": 2, "jobs": []any{jobJSON("call-a / x", "success"), jobJSON("call-b / z", "success")}})
			}, catChecksMissing},
			"期待に無い子 job がある": {func(t *testing.T, f *fakeGetter, _ *matchInput) {
				f.bodies[jobsURL()] = mustJSON(t, map[string]any{"total_count": 4, "jobs": []any{jobJSON("call-a / x", "success"), jobJSON("call-a / y", "success"),
					jobJSON("call-a / extra", "success"), jobJSON("call-b / z", "success")}})
			}, catChecksMissing},
			"run の base の sha だけが違っても記録だけ": {func(t *testing.T, f *fakeGetter, _ *matchInput) {
				r := runJSON(7, 1, "2026-12-20T00:00:00Z", "success")
				r["pull_requests"] = []any{map[string]any{"number": 5, "base": map[string]any{"ref": lineBranch, "sha": sha("9")}}}
				f.bodies[runsURL()] = mustJSON(t, map[string]any{"total_count": 1, "workflow_runs": []any{r}})
			}, catMatch},
			"証拠の base の sha だけが違う": {func(t *testing.T, f *fakeGetter, _ *matchInput) {
				e := goodEvidence()
				e.BaseSHA = sha("9")
				f.bodies[base+"/actions/artifacts/9/zip"] = zipOf(t, map[string]string{evidenceFile: mustJSON(t, e)})
			}, catEvidenceBroken},
			"push の commit の第2親だけが違う": {func(t *testing.T, f *fakeGetter, _ *matchInput) {
				f.bodies[base+"/git/commits/"+shaM] = commitJSON(t, shaM, treeM, shaP, sha("f"))
			}, catHeadMismatch},
			"run の一覧の件数が足りない": {func(t *testing.T, f *fakeGetter, _ *matchInput) {
				f.bodies[runsURL()] = mustJSON(t, map[string]any{"total_count": 2, "workflow_runs": []any{runJSON(7, 1, "2026-12-20T00:00:00Z", "success")}})
			}, catAPIError},
			"run の作られた時刻を読めない": {func(t *testing.T, f *fakeGetter, _ *matchInput) {
				f.bodies[runsURL()] = mustJSON(t, map[string]any{"total_count": 1, "workflow_runs": []any{runJSON(7, 1, "bad", "success")}})
			}, catAPIError},
			"Pull Request の別の頁に重複": {func(t *testing.T, f *fakeGetter, _ *matchInput) {
				f.next = map[string]string{pullsURL(): base + "/pulls-page2"}
				f.bodies[base+"/pulls-page2"] = mustJSON(t, []any{map[string]any{"number": 6, "merged_at": "x", "merge_commit_sha": shaM,
					"base": map[string]any{"ref": lineBranch}, "head": map[string]any{"sha": shaH}}})
			}, catAPIError},
			"artifact の別の頁に重複": {func(t *testing.T, f *fakeGetter, _ *matchInput) {
				f.next = map[string]string{artifactsURL("1"): base + "/artifacts-page2"}
				f.bodies[base+"/artifacts-page2"] = mustJSON(t, map[string]any{"total_count": 2, "artifacts": []any{map[string]any{"id": 10, "name": "gate-evidence-1", "expired": false, "size_in_bytes": 512}}})
			}, catNoEvidence},
			"次の頁が別のホスト": {func(_ *testing.T, f *fakeGetter, _ *matchInput) {
				f.next = map[string]string{pullsURL(): "https://evil.example/next"}
			}, catAPIError},
			"artifact が大きすぎる": {func(t *testing.T, f *fakeGetter, _ *matchInput) {
				f.bodies[artifactsURL("1")] = mustJSON(t, map[string]any{"total_count": 1, "artifacts": []any{map[string]any{"id": 9, "name": "gate-evidence-1", "expired": false, "size_in_bytes": maxArtifactBytes + 1}}})
			}, catNoEvidence},
			"gate の run が待つ上限まで終わらない": {func(t *testing.T, f *fakeGetter, _ *matchInput) {
				r := runJSON(7, 1, "2026-12-20T00:00:00Z", "")
				r["status"] = "in_progress"
				f.bodies[runsURL()] = mustJSON(t, map[string]any{"total_count": 1, "workflow_runs": []any{r}})
			}, catRunInProgress},
			"同じ run のまま、読み直しで attempt だけが変わる": {func(t *testing.T, f *fakeGetter, _ *matchInput) {
				first := f.bodies[runsURL()]
				second := mustJSON(t, map[string]any{"total_count": 1, "workflow_runs": []any{runJSON(7, 2, "2026-12-20T00:00:00Z", "success")}})
				f.after = map[string][]string{runsURL(): {first, second}}
			}, catRunChanged},
			"照合の最後の読み直しが失敗": {func(_ *testing.T, f *fakeGetter, _ *matchInput) {
				first := f.bodies[runsURL()]
				f.after = map[string][]string{runsURL(): {first, "not json"}}
			}, catRunReread},
			"push の commit を読めない": {func(_ *testing.T, f *fakeGetter, _ *matchInput) { delete(f.bodies, base+"/git/commits/"+shaM) }, catAPIError},
			"差分を読めない":             {func(_ *testing.T, f *fakeGetter, _ *matchInput) { delete(f.bodies, compareURL()) }, catAPIError},
		}
		for name, tc := range cases {
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				f := scenario(t)
				i := in()
				tc.mod(t, f, &i)
				r := matchPush(api(f), repoName, i)
				assert.Equal(t, tc.want, r.Category, r.Detail)
				if tc.want != catMatch {
					assert.NotEmpty(t, r.Detail)
				}
			})
		}
	})
}

func Test_definitionHits(t *testing.T) {
	t.Parallel()
	got := definitionHits([]string{"Makefile", ".makefiles/x.mk", "docs/a.md", "scripts/go.sum", ".github/settings/checks.json", "scripts/go.mod.bak"})
	assert.Equal(t, []string{".github/settings/checks.json", ".makefiles/x.mk", "Makefile", "scripts/go.sum"}, got)
	assert.Empty(t, definitionHits(nil))
}

func Test_mergedPR(t *testing.T) {
	t.Parallel()
	f := scenario(t)
	n, head, err := mergedPR(api(f), shaM, lineBranch)
	require.NoError(t, err)
	assert.Equal(t, 5, n)
	assert.Equal(t, shaH, head)

	f.bodies[pullsURL()] = mustJSON(t, []any{
		map[string]any{"number": 5, "merged_at": "x", "merge_commit_sha": shaM, "base": map[string]any{"ref": lineBranch}, "head": map[string]any{"sha": shaH}},
		map[string]any{"number": 6, "merged_at": "x", "merge_commit_sha": shaM, "base": map[string]any{"ref": lineBranch}, "head": map[string]any{"sha": shaH}}})
	_, _, err = mergedPR(api(f), shaM, lineBranch)
	require.ErrorIs(t, err, ghactions.ErrAPI, "2件は API の応答の誤り")

	f.bodies[pullsURL()] = mustJSON(t, []any{map[string]any{"number": 5, "merged_at": "x", "merge_commit_sha": shaM, "base": map[string]any{"ref": lineBranch}, "head": map[string]any{"sha": "short"}}})
	_, _, err = mergedPR(api(f), shaM, lineBranch)
	require.ErrorIs(t, err, ghactions.ErrAPI, "head を読めない")
}

func Test_latestGateRun(t *testing.T) {
	t.Parallel()
	f := scenario(t)
	f.bodies[runsURL()] = mustJSON(t, map[string]any{"total_count": 3, "workflow_runs": []any{
		runJSON(6, 1, "2026-12-19T00:00:00Z", "success"),
		runJSON(8, 2, "2026-12-20T01:00:00Z", "success"),
	}})
	other := runJSON(9, 1, "2026-12-21T00:00:00Z", "success")
	other["path"] = ".github/workflows/other.yaml"
	f.next = map[string]string{runsURL(): base + "/page2"}
	f.bodies[base+"/page2"] = mustJSON(t, map[string]any{"total_count": 3, "workflow_runs": []any{other}})
	r, err := latestGateRun(api(f), shaH, 5, lineBranch)
	require.NoError(t, err)
	assert.Equal(t, int64(8), r.ID, "全頁を読み、ほかの workflow を除いて、作られた時刻の最後")
	assert.Equal(t, 2, r.RunAttempt)

	f.bodies[runsURL()] = `{"workflow_runs": []}`
	delete(f.next, runsURL())
	_, err = latestGateRun(api(f), shaH, 5, lineBranch)
	require.ErrorIs(t, err, ghactions.ErrAPI, "total_count の無い応答")
}

func Test_created(t *testing.T) {
	t.Parallel()
	assert.Equal(t, 2026, created(gateRun{CreatedAt: "2026-12-20T00:00:00Z"}).Year())
	assert.True(t, created(gateRun{CreatedAt: "bad"}).IsZero())
}

func Test_evidenceOf(t *testing.T) {
	t.Parallel()
	f := scenario(t)
	e, err := evidenceOf(api(f), gateRun{ID: 7, RunAttempt: 1})
	require.NoError(t, err)
	assert.Equal(t, goodEvidence(), e)
	_, err = evidenceOf(api(f), gateRun{ID: 7, RunAttempt: 2})
	require.ErrorIs(t, err, ghactions.ErrAPI, "attempt の名前の artifact を読む（無い URL）")
}

func Test_parseEvidenceZip(t *testing.T) {
	t.Parallel()
	good := mustJSON(t, goodEvidence())
	_, err := parseEvidenceZip([]byte(zipOf(t, map[string]string{evidenceFile: good})))
	require.NoError(t, err)
	for name, raw := range map[string]string{
		"zip でない":    "not a zip",
		"ほかのファイルを持つ": zipOf(t, map[string]string{evidenceFile: good, "x": "y"}),
		"名前が違う":      zipOf(t, map[string]string{"other.json": good}),
		"未知の欄":       zipOf(t, map[string]string{evidenceFile: strings.Replace(good, `"version"`, `"extra":1,"version"`, 1)}),
		"JSON でない":   zipOf(t, map[string]string{evidenceFile: "{"}),
	} {
		_, err := parseEvidenceZip([]byte(raw))
		require.ErrorIs(t, err, errNotFound, name)
	}
}

func Test_evidenceMismatch(t *testing.T) {
	t.Parallel()
	run := gateRun{ID: 7, RunAttempt: 1}
	assert.Empty(t, evidenceMismatch(goodEvidence(), repoName, run, 5, shaH, lineBranch))
	mods := map[string]func(e *Evidence){
		"版":         func(e *Evidence) { e.Version = 2 },
		"リポジトリ":     func(e *Evidence) { e.Repository = "x/y" },
		"run":       func(e *Evidence) { e.RunID = 8 },
		"PR":        func(e *Evidence) { e.PR = 6 },
		"head":      func(e *Evidence) { e.HeadSHA = shaM },
		"base":      func(e *Evidence) { e.BaseRef = "release/v0" },
		"OID の形":    func(e *Evidence) { e.CheckedTree = "short" },
		"base の形":   func(e *Evidence) { e.BaseSHA = "" },
		"base と第1親": func(e *Evidence) { e.BaseSHA = shaP },
	}
	for name, mod := range mods {
		e := goodEvidence()
		mod(&e)
		assert.NotEmpty(t, evidenceMismatch(e, repoName, run, 5, shaH, lineBranch), name)
	}
}

func Test_runJobs(t *testing.T) {
	t.Parallel()
	f := scenario(t)
	f.next = map[string]string{jobsURL(): base + "/jobs-page2"}
	f.bodies[jobsURL()] = mustJSON(t, map[string]any{"total_count": 2, "jobs": []any{jobJSON("call-a / x", "success")}})
	f.bodies[base+"/jobs-page2"] = mustJSON(t, map[string]any{"total_count": 2, "jobs": []any{jobJSON("call-a / y", "success")}})
	jobs, err := runJobs(api(f), gateRun{ID: 7, RunAttempt: 1})
	require.NoError(t, err)
	assert.Len(t, jobs, 2, "全頁を読む")
	f.bodies[base+"/jobs-page2"] = mustJSON(t, map[string]any{"total_count": 3, "jobs": []any{jobJSON("call-a / y", "success")}})
	_, err = runJobs(api(f), gateRun{ID: 7, RunAttempt: 1})
	require.ErrorIs(t, err, ghactions.ErrAPI, "件数が合わない")
}

func Test_expectedChildren(t *testing.T) {
	t.Parallel()
	read := func(string) ([]byte, error) {
		return []byte("jobs:\n  plain:\n    runs-on: u\n  named:\n    name: Nice name\n    runs-on: u\n" +
			"  shard:\n    strategy:\n      matrix:\n        n: [1, 2]\n    runs-on: u\n  cond:\n    if: always()\n    runs-on: u\n" +
			"  nested:\n    uses: ./.github/workflows/x.yaml\n"), nil
	}
	got, err := expectedChildren(read, checksdecl.Check{Name: "c", Workflow: "c.yaml"})
	require.NoError(t, err)
	assert.Equal(t, []childSpec{{Name: "Nice name"}, {Name: "cond", Optional: true}, {Name: "nested", Nested: true}, {Name: "plain"}, {Name: "shard", Matrix: true}}, got)

	expr := func(string) ([]byte, error) { return []byte("jobs:\n  a:\n    name: ${{ matrix.x }}\n"), nil }
	_, err = expectedChildren(expr, checksdecl.Check{Name: "c", Workflow: "c.yaml"})
	require.ErrorIs(t, err, errUsage, "名前が式で決まる")
	_, err = expectedChildren(func(string) ([]byte, error) { return nil, os.ErrNotExist }, checksdecl.Check{Name: "c", Workflow: "c.yaml"})
	require.ErrorIs(t, err, errUsage, "workflow を読めない")
	_, err = expectedChildren(func(string) ([]byte, error) { return []byte("name: x\n"), nil }, checksdecl.Check{Name: "c", Workflow: "c.yaml"})
	require.ErrorIs(t, err, errUsage, "job が0件")
}

func Test_judgeChildren(t *testing.T) {
	t.Parallel()
	want := []childSpec{{Name: "plain"}, {Name: "shard", Matrix: true}, {Name: "cond", Optional: true}, {Name: "nested", Nested: true}}
	ok := []job{
		{Name: "call-c / plain", Status: "completed", Conclusion: "success", RunAttempt: 1},
		{Name: "call-c / shard (1/2)", Status: "completed", Conclusion: "success", RunAttempt: 1},
		{Name: "call-c / shard (2/2)", Status: "completed", Conclusion: "success", RunAttempt: 1},
		{Name: "call-c / cond", Status: "completed", Conclusion: "skipped", RunAttempt: 1},
		{Name: "call-c / nested / inner", Status: "completed", Conclusion: "success", RunAttempt: 1},
		{Name: "call-cc / plain", Status: "completed", Conclusion: "failure", RunAttempt: 1},
	}
	status, seen := judgeChildren("call-c", want, ok, 1)
	assert.Equal(t, "success", status, "if: の job の skipped は許し、別の呼び出しの job は数えない")
	assert.Len(t, seen, 5)

	bad := map[string][]job{
		"shard が0件":             {ok[0], ok[3], ok[4]},
		"plain が2件":             append([]job{ok[0]}, ok...),
		"if: の無い job が skipped": {{Name: "call-c / plain", Status: "completed", Conclusion: "skipped", RunAttempt: 1}, ok[1], ok[3], ok[4]},
		"別の attempt":            {{Name: "call-c / plain", Status: "completed", Conclusion: "success", RunAttempt: 2}, ok[1], ok[3], ok[4]},
		"未完了":                   {{Name: "call-c / plain", Status: "in_progress", RunAttempt: 1}, ok[1], ok[3], ok[4]},
		"期待に無い job":             append(ok[:5:5], job{Name: "call-c / extra", Status: "completed", Conclusion: "success", RunAttempt: 1}),
	}
	for name, jobs := range bad {
		status, _ := judgeChildren("call-c", want, jobs, 1)
		assert.NotEqual(t, "success", status, name)
	}
}

func Test_firstBad(t *testing.T) {
	t.Parallel()
	assert.Equal(t, "x", firstBad("success", "x"))
	assert.Equal(t, "y", firstBad("y", "x"), "最初の理由を保つ")
}

func Test_pages(t *testing.T) {
	t.Parallel()
	f := &fakeGetter{bodies: map[string]string{base + "/p1": "{}", base + "/p2": "{}", apiRoot + "/repositories/1/p3": "{}"},
		next: map[string]string{base + "/p1": base + "/p2", base + "/p2": apiRoot + "/repositories/1/p3"}}
	n := 0
	require.NoError(t, pages(api(f), base+"/p1", func() any { n++; return &map[string]any{} }))
	assert.Equal(t, 3, n, "同じリポジトリの REST の次の頁を辿る")
	f.next[base+"/p1"] = "https://evil.example/x"
	require.ErrorIs(t, pages(api(f), base+"/p1", func() any { return &map[string]any{} }), ghactions.ErrAPI)
}

func Test_gateRun_baseSHA(t *testing.T) {
	t.Parallel()
	var r gateRun
	require.NoError(t, json.Unmarshal([]byte(mustJSON(t, runJSON(7, 1, "2026-12-20T00:00:00Z", "success"))), &r))
	assert.Equal(t, shaCP, r.baseSHA(5))
	assert.Empty(t, r.baseSHA(6))
}

func Test_waitGateRun(t *testing.T) {
	t.Parallel()
	f := scenario(t)
	running := runJSON(7, 1, "2026-12-20T00:00:00Z", "")
	running["status"] = "in_progress"
	f.after = map[string][]string{runsURL(): {
		mustJSON(t, map[string]any{"total_count": 1, "workflow_runs": []any{running}}),
		mustJSON(t, map[string]any{"total_count": 1, "workflow_runs": []any{runJSON(7, 1, "2026-12-20T00:00:00Z", "success")}}),
	}}
	slept := 0
	i := in()
	i.sleep = func(time.Duration) { slept++ }
	r, err := waitGateRun(api(f), shaH, 5, i)
	require.NoError(t, err)
	assert.Equal(t, "completed", r.Status)
	assert.Equal(t, 1, slept, "終わるまで読み直す")
}

func Test_summaryOf(t *testing.T) {
	t.Parallel()
	s := summaryOf(Result{SHA: shaM, Category: catMatch, PR: 5, RunID: 7, RunAttempt: 1, Detail: "d", Checks: map[string]string{"b": "success", "a": "success"}})
	assert.Contains(t, s, "**match**")
	assert.Contains(t, s, "#5")
	assert.Less(t, strings.Index(s, "| a |"), strings.Index(s, "| b |"), "検査の名前の順")
}

func Test_reusable(t *testing.T) {
	t.Parallel()
	req := true
	d := checksdecl.Decl{Checks: []checksdecl.Check{
		{Name: "secret-scan", Scope: checksdecl.ScopeTree, Required: &req},
		{Name: "go-test", Scope: checksdecl.ScopeTree, Required: &req},
	}}
	got := reusable(d)
	require.Len(t, got, 1, "push で範囲が変わる検査を除く")
	assert.Equal(t, "go-test", got[0].Name)
}

func Test_runMatch(t *testing.T) {
	// 作業ディレクトリの .github/settings/checks.json を読むので、Chdir を使う（t.Parallel と両立しない）。
	dir := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(dir, ".github", "settings"), 0o750))
	require.NoError(t, os.WriteFile(filepath.Join(dir, checksFile),
		[]byte(`{"checks":[{"name":"a","workflow":"a.yaml","paths":["**"],"scope":"tree","required":true}]}`), 0o600))
	require.NoError(t, os.MkdirAll(filepath.Join(dir, workflowsDir), 0o750))
	require.NoError(t, os.WriteFile(filepath.Join(dir, workflowsDir, "a.yaml"), []byte(workflows["a.yaml"]), 0o600))
	t.Chdir(dir)
	f := scenario(t)
	env := map[string]string{"GITHUB_API_URL": apiRoot, "GITHUB_REPOSITORY": repoName, "GH_TOKEN": "t"}
	var out bytes.Buffer
	d := deps{getenv: func(k string) string { return env[k] }, stdout: &out,
		api: func(root, repo, _ string) ghactions.API { return ghactions.NewAPI(f, root, repo) }}
	res, sum := filepath.Join(dir, "r.json"), filepath.Join(dir, "s.md")
	require.NoError(t, run([]string{"match", "--sha", shaM, "--ref", "refs/heads/" + lineBranch, "--out", res, "--summary", sum}, d))
	body, err := os.ReadFile(res)
	require.NoError(t, err)
	assert.Contains(t, string(body), `"category": "match"`)
	s, err := os.ReadFile(sum)
	require.NoError(t, err)
	assert.Contains(t, string(s), "影の段")

	require.ErrorIs(t, run([]string{"match", "--sha", "x", "--ref", "refs/heads/a", "--out", res}, d), errUsage)
	require.ErrorIs(t, run([]string{"match", "--sha", shaM, "--ref", "release/v1", "--out", res}, d), errUsage, "refs/heads/ でない ref")
	d.getenv = func(string) string { return "" }
	require.ErrorIs(t, run([]string{"match", "--sha", shaM, "--ref", "refs/heads/a", "--out", res}, d), errUsage, "API の環境が無い")
}

func Test_changedFiles(t *testing.T) {
	t.Parallel()
	f := scenario(t)
	f.bodies[compareURL()] = filesJSON(t, map[string]any{"filename": "b", "previous_filename": "a"}, map[string]any{"filename": "c"})
	got, err := changedFiles(api(f), shaP, shaM)
	require.NoError(t, err)
	assert.Equal(t, []string{"b", "a", "c"}, got, "改名は後と前の両方の path")
	f.bodies[compareURL()] = `{"files": [{"filename": ""}]}`
	_, err = changedFiles(api(f), shaP, shaM)
	require.ErrorIs(t, err, ghactions.ErrAPI, "空の path")
	f.bodies[compareURL()] = `{"commits": []}`
	_, err = changedFiles(api(f), shaP, shaM)
	require.ErrorIs(t, err, ghactions.ErrAPI, "files の無い応答")
}
