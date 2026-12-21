package main

import (
	"bytes"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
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
func artifactsURL(attempt string) string { return artifactsURLFor(7, attempt) }
func artifactsURLFor(run int, attempt string) string {
	return fmt.Sprintf("%s/actions/runs/%d/artifacts?name=gate-evidence-%s&per_page=100", base, run, attempt)
}

// addEvidence は、run の attempt 1 の証拠の artifact（id は run の値に 100 を足したもの）を、mod で変えた形で置きます。
func addEvidence(t *testing.T, f *fakeGetter, run int, mod func(e *Evidence)) {
	t.Helper()
	e := goodEvidence()
	e.RunID = int64(run)
	if mod != nil {
		mod(&e)
	}
	id := run + 100
	f.bodies[artifactsURLFor(run, "1")] = mustJSON(t, map[string]any{"total_count": 1, "artifacts": []any{map[string]any{"id": id, "name": "gate-evidence-1", "expired": false, "size_in_bytes": 512}}})
	f.bodies[fmt.Sprintf("%s/actions/artifacts/%d/zip", base, id)] = zipOf(t, map[string]string{evidenceFile: mustJSON(t, e)})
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

// runJSON は、gate の run の一覧の1行です。pull_requests は空にする: Pull Request の head のブランチが merge で消えると、
// GitHub はその run の pull_requests を空にする（#2088・#2098 の merge の後の run で確かめた）。照合が読むのは merge の後。
func runJSON(id int, attempt int, created, conclusion string) map[string]any {
	return map[string]any{"id": id, "run_attempt": attempt, "head_sha": shaH, "event": "pull_request", "path": gateWorkflow,
		"status": "completed", "conclusion": conclusion, "created_at": created, "pull_requests": []any{}}
}

// jobSeq は、job の行の id を重ならないように振ります。
var jobSeq atomic.Int64

func jobJSON(name, conclusion string) map[string]any {
	return map[string]any{"id": jobSeq.Add(1), "name": name, "status": "completed", "conclusion": conclusion, "run_attempt": 1}
}

// scenario は、照合が成り立つ一式の応答を返します。各テストが一部を壊す。
func scenario(t *testing.T) *fakeGetter {
	t.Helper()
	f := &fakeGetter{bodies: map[string]string{
		pullsURL(): mustJSON(t, []any{map[string]any{"number": 5, "merged_at": "2026-12-20T00:10:00Z", "merge_commit_sha": shaM,
			"base": map[string]any{"ref": lineBranch, "sha": shaCP}, "head": map[string]any{"sha": shaH}}}),
		runsURL():                         mustJSON(t, map[string]any{"total_count": 1, "workflow_runs": []any{runJSON(7, 1, "2026-12-20T00:00:00Z", "success")}}),
		artifactsURL("1"):                 mustJSON(t, map[string]any{"total_count": 1, "artifacts": []any{map[string]any{"id": 9, "name": "gate-evidence-1", "expired": false, "size_in_bytes": 512}}}),
		base + "/actions/artifacts/9/zip": zipOf(t, map[string]string{evidenceFile: mustJSON(t, goodEvidence())}),
		base + "/git/commits/" + shaC: mustJSON(t, map[string]any{"sha": shaC, "tree": map[string]any{"sha": treeM},
			"parents": []any{map[string]any{"sha": shaCP}, map[string]any{"sha": shaH}}}),
		base + "/git/commits/" + shaCP: mustJSON(t, map[string]any{"sha": shaCP, "tree": map[string]any{"sha": treeP}, "parents": []any{}}),
		jobsURL(): mustJSON(t, map[string]any{"total_count": 4, "jobs": []any{
			jobJSON("call-a / x", "success"), jobJSON("call-a / y", "success"), jobJSON("call-b / z (1/2)", "success"), jobJSON("call-b / z (2/2)", "success")}}),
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

// workflows は、検査の workflow の定義です（a は2つの job、b は terraform-gates と同じ形の、式の名前を持つ 2 shard の matrix）。
var workflows = map[string]string{
	"a.yaml":     "jobs:\n  x:\n    runs-on: u\n  y:\n    runs-on: u\n",
	lineWorkflow: "jobs:\n  call-a:\n    uses: ./a.yaml\n  call-b:\n    uses: ./b.yaml\n  line-gate:\n    runs-on: u\n",
	"b.yaml":     "jobs:\n  z:\n    name: z (${{ matrix.shard }}/${{ strategy.job-total }})\n    strategy:\n      matrix:\n        shard: [1, 2]\n    runs-on: u\n",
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
		assert.Equal(t, shaCP, r.PRBaseSHA)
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
				addEvidence(t, f, 7, func(e *Evidence) { e.PR = 6 })
			}, catNoRun},
			"base を付け替えた run だけ": {func(t *testing.T, f *fakeGetter, _ *matchInput) {
				addEvidence(t, f, 7, func(e *Evidence) { e.BaseRef = "release/v0" })
			}, catEvidenceBroken},
			"別のリポジトリの証拠の run だけ": {func(t *testing.T, f *fakeGetter, _ *matchInput) {
				addEvidence(t, f, 7, func(e *Evidence) { e.Repository = "x/y" })
			}, catEvidenceBroken},
			"最後の run が同じ時刻に2つ": {func(t *testing.T, f *fakeGetter, _ *matchInput) {
				f.bodies[runsURL()] = mustJSON(t, map[string]any{"total_count": 2, "workflow_runs": []any{
					runJSON(7, 1, "2026-12-20T00:00:00Z", "success"), runJSON(8, 1, "2026-12-20T00:00:00Z", "success")}})
				addEvidence(t, f, 8, nil)
			}, catRunAmbiguous},
			"最後の run の attempt が失敗": {func(t *testing.T, f *fakeGetter, _ *matchInput) {
				f.bodies[runsURL()] = mustJSON(t, map[string]any{"total_count": 2, "workflow_runs": []any{
					runJSON(6, 1, "2026-12-19T00:00:00Z", "success"), runJSON(7, 1, "2026-12-20T00:00:00Z", "failure")}})
				addEvidence(t, f, 6, nil)
			}, catRunNotSuccess},
			"同じ head に別の Pull Request のより新しい run があっても、証拠で自分の run を選ぶ": {func(t *testing.T, f *fakeGetter, _ *matchInput) {
				f.bodies[runsURL()] = mustJSON(t, map[string]any{"total_count": 2, "workflow_runs": []any{
					runJSON(7, 1, "2026-12-20T00:00:00Z", "success"), runJSON(8, 1, "2026-12-21T00:00:00Z", "success")}})
				addEvidence(t, f, 8, func(e *Evidence) { e.PR = 6 })
			}, catMatch},
			"最後の run が証拠を持たず、同じ head に別の Pull Request の run がある": {func(t *testing.T, f *fakeGetter, _ *matchInput) {
				f.bodies[runsURL()] = mustJSON(t, map[string]any{"total_count": 3, "workflow_runs": []any{
					runJSON(7, 1, "2026-12-20T00:00:00Z", "success"), runJSON(8, 1, "2026-12-21T00:00:00Z", "failure"),
					runJSON(9, 1, "2026-12-19T00:00:00Z", "success")}})
				addEvidence(t, f, 9, func(e *Evidence) { e.PR = 6 })
			}, catRunAmbiguous},
			"最後の success の run の証拠が無く、同じ head に別の Pull Request の run がある": {func(t *testing.T, f *fakeGetter, _ *matchInput) {
				f.bodies[runsURL()] = mustJSON(t, map[string]any{"total_count": 2, "workflow_runs": []any{
					runJSON(7, 1, "2026-12-20T00:00:00Z", "success"), runJSON(9, 1, "2026-12-19T00:00:00Z", "success")}})
				f.bodies[artifactsURL("1")] = mustJSON(t, map[string]any{"total_count": 0, "artifacts": []any{}})
				addEvidence(t, f, 9, func(e *Evidence) { e.PR = 6 })
			}, catRunAmbiguous},
			"最新の success の証拠の帰属が決まらず、古い success がある": {func(t *testing.T, f *fakeGetter, _ *matchInput) {
				f.bodies[runsURL()] = mustJSON(t, map[string]any{"total_count": 2, "workflow_runs": []any{
					runJSON(7, 1, "2026-12-20T00:00:00Z", "success"), runJSON(8, 1, "2026-12-21T00:00:00Z", "success")}})
				addEvidence(t, f, 8, func(e *Evidence) { e.PR = 0 })
			}, catEvidenceBroken},
			"最新の success の証拠が別の run を名指し、古い success がある": {func(t *testing.T, f *fakeGetter, _ *matchInput) {
				f.bodies[runsURL()] = mustJSON(t, map[string]any{"total_count": 2, "workflow_runs": []any{
					runJSON(7, 1, "2026-12-20T00:00:00Z", "success"), runJSON(8, 1, "2026-12-21T00:00:00Z", "success")}})
				addEvidence(t, f, 8, func(e *Evidence) { e.RunID, e.PR = 7, 6 })
			}, catEvidenceBroken},
			"最新の success の証拠の帰属が決まらず、同じ head に別の Pull Request の run がある": {func(t *testing.T, f *fakeGetter, _ *matchInput) {
				f.bodies[runsURL()] = mustJSON(t, map[string]any{"total_count": 3, "workflow_runs": []any{
					runJSON(7, 1, "2026-12-20T00:00:00Z", "success"), runJSON(8, 1, "2026-12-21T00:00:00Z", "success"),
					runJSON(9, 1, "2026-12-19T00:00:00Z", "success")}})
				addEvidence(t, f, 8, func(e *Evidence) { e.PR = 0 })
				addEvidence(t, f, 9, func(e *Evidence) { e.PR = 6 })
			}, catRunAmbiguous},
			"最新の success の証拠の線が不正な値で、古い success がある": {func(t *testing.T, f *fakeGetter, _ *matchInput) {
				f.bodies[runsURL()] = mustJSON(t, map[string]any{"total_count": 2, "workflow_runs": []any{
					runJSON(7, 1, "2026-12-20T00:00:00Z", "success"), runJSON(8, 1, "2026-12-21T00:00:00Z", "success")}})
				addEvidence(t, f, 8, func(e *Evidence) { e.BaseRef = " " })
			}, catEvidenceBroken},
			"照合の最後に選び直すと、同じ時刻の run が加わって1つに絞れない": {func(t *testing.T, f *fakeGetter, _ *matchInput) {
				first := f.bodies[runsURL()]
				second := mustJSON(t, map[string]any{"total_count": 2, "workflow_runs": []any{
					runJSON(7, 1, "2026-12-20T00:00:00Z", "success"), runJSON(8, 1, "2026-12-20T00:00:00Z", "success")}})
				f.after = map[string][]string{runsURL(): {first, second}}
				addEvidence(t, f, 8, nil)
			}, catRunAmbiguous},
			"最新の success の証拠の線が - で始まり、古い success がある": {func(t *testing.T, f *fakeGetter, _ *matchInput) {
				f.bodies[runsURL()] = mustJSON(t, map[string]any{"total_count": 2, "workflow_runs": []any{
					runJSON(7, 1, "2026-12-20T00:00:00Z", "success"), runJSON(8, 1, "2026-12-21T00:00:00Z", "success")}})
				addEvidence(t, f, 8, func(e *Evidence) { e.BaseRef = "-release" })
			}, catEvidenceBroken},
			"最新の success の証拠が別の線を名指し、古い success がある": {func(t *testing.T, f *fakeGetter, _ *matchInput) {
				f.bodies[runsURL()] = mustJSON(t, map[string]any{"total_count": 2, "workflow_runs": []any{
					runJSON(7, 1, "2026-12-20T00:00:00Z", "success"), runJSON(8, 1, "2026-12-21T00:00:00Z", "success")}})
				addEvidence(t, f, 8, func(e *Evidence) { e.BaseRef = "release/v0" })
			}, catEvidenceBroken},
			"最新の success の証拠の線が .lock で終わり、古い success がある": {func(t *testing.T, f *fakeGetter, _ *matchInput) {
				f.bodies[runsURL()] = mustJSON(t, map[string]any{"total_count": 2, "workflow_runs": []any{
					runJSON(7, 1, "2026-12-20T00:00:00Z", "success"), runJSON(8, 1, "2026-12-21T00:00:00Z", "success")}})
				addEvidence(t, f, 8, func(e *Evidence) { e.BaseRef = "release/v1.lock" })
			}, catEvidenceBroken},
			"待つ間に、同じ head に別の Pull Request の run が見えて1つに絞れなくなる": {func(t *testing.T, f *fakeGetter, _ *matchInput) {
				running := runJSON(8, 1, "2026-12-21T00:00:00Z", "")
				running["status"] = "in_progress"
				f.after = map[string][]string{runsURL(): {
					mustJSON(t, map[string]any{"total_count": 1, "workflow_runs": []any{running}}),
					mustJSON(t, map[string]any{"total_count": 2, "workflow_runs": []any{running, runJSON(9, 1, "2026-12-19T00:00:00Z", "success")}}),
				}}
				addEvidence(t, f, 9, func(e *Evidence) { e.PR = 6 })
			}, catRunAmbiguous},
			"開いている間の run（pull_requests を持つ）も同じに照らす": {func(t *testing.T, f *fakeGetter, _ *matchInput) {
				r := runJSON(7, 1, "2026-12-20T00:00:00Z", "success")
				r["pull_requests"] = []any{map[string]any{"number": 5, "base": map[string]any{"ref": lineBranch, "sha": shaCP}}}
				f.bodies[runsURL()] = mustJSON(t, map[string]any{"total_count": 1, "workflow_runs": []any{r}})
			}, catMatch},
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
				f.bodies[jobsURL()] = mustJSON(t, map[string]any{"total_count": 4, "jobs": []any{jobJSON("call-a / x", "failure"), jobJSON("call-a / y", "success"), jobJSON("call-b / z (1/2)", "success"), jobJSON("call-b / z (2/2)", "success")}})
			}, catChecksMissing},
			"再利用する検査が skipped": {func(t *testing.T, f *fakeGetter, _ *matchInput) {
				f.bodies[jobsURL()] = mustJSON(t, map[string]any{"total_count": 4, "jobs": []any{jobJSON("call-a / x", "skipped"), jobJSON("call-a / y", "success"), jobJSON("call-b / z (1/2)", "success"), jobJSON("call-b / z (2/2)", "success")}})
			}, catChecksMissing},
			"再利用する検査の job が無い": {func(t *testing.T, f *fakeGetter, _ *matchInput) {
				f.bodies[jobsURL()] = mustJSON(t, map[string]any{"total_count": 2, "jobs": []any{jobJSON("call-b / z (1/2)", "success"), jobJSON("call-b / z (2/2)", "success")}})
			}, catChecksMissing},
			"job の一覧を読み切れない": {func(t *testing.T, f *fakeGetter, _ *matchInput) {
				f.bodies[jobsURL()] = mustJSON(t, map[string]any{"total_count": 5, "jobs": []any{jobJSON("call-a / x", "success"), jobJSON("call-b / z (1/2)", "success"), jobJSON("call-b / z (2/2)", "success")}})
			}, catAPIError},
			"照合の間に最新の run が変わった": {func(t *testing.T, f *fakeGetter, _ *matchInput) {
				first := f.bodies[runsURL()]
				second := mustJSON(t, map[string]any{"total_count": 2, "workflow_runs": []any{
					runJSON(7, 1, "2026-12-20T00:00:00Z", "success"), runJSON(8, 1, "2026-12-20T00:05:00Z", "success")}})
				f.after = map[string][]string{runsURL(): {first, second}}
				addEvidence(t, f, 8, nil)
			}, catRunChanged},
			"子 job の1つだけが欠ける（兄弟は成功）": {func(t *testing.T, f *fakeGetter, _ *matchInput) {
				f.bodies[jobsURL()] = mustJSON(t, map[string]any{"total_count": 3, "jobs": []any{jobJSON("call-a / x", "success"), jobJSON("call-b / z (1/2)", "success"), jobJSON("call-b / z (2/2)", "success")}})
			}, catChecksMissing},
			"期待に無い子 job がある": {func(t *testing.T, f *fakeGetter, _ *matchInput) {
				f.bodies[jobsURL()] = mustJSON(t, map[string]any{"total_count": 5, "jobs": []any{jobJSON("call-a / x", "success"), jobJSON("call-a / y", "success"),
					jobJSON("call-a / extra", "success"), jobJSON("call-b / z (1/2)", "success"), jobJSON("call-b / z (2/2)", "success")}})
			}, catChecksMissing},
			"Pull Request の base の sha だけが証拠と違う": {func(t *testing.T, f *fakeGetter, _ *matchInput) {
				f.bodies[pullsURL()] = mustJSON(t, []any{map[string]any{"number": 5, "merged_at": "x", "merge_commit_sha": shaM,
					"base": map[string]any{"ref": lineBranch, "sha": sha("9")}, "head": map[string]any{"sha": shaH}}})
			}, catBaseMismatch},
			"Pull Request の base の sha を読めない": {func(t *testing.T, f *fakeGetter, _ *matchInput) {
				f.bodies[pullsURL()] = mustJSON(t, []any{map[string]any{"number": 5, "merged_at": "x", "merge_commit_sha": shaM,
					"base": map[string]any{"ref": lineBranch}, "head": map[string]any{"sha": shaH}}})
			}, catAPIError},
			"matrix の shard の1つだけが欠ける": {func(t *testing.T, f *fakeGetter, _ *matchInput) {
				f.bodies[jobsURL()] = mustJSON(t, map[string]any{"total_count": 3, "jobs": []any{jobJSON("call-a / x", "success"), jobJSON("call-a / y", "success"),
					jobJSON("call-b / z (1/2)", "success")}})
			}, catChecksMissing},
			"matrix の shard が重なる": {func(t *testing.T, f *fakeGetter, _ *matchInput) {
				f.bodies[jobsURL()] = mustJSON(t, map[string]any{"total_count": 4, "jobs": []any{jobJSON("call-a / x", "success"), jobJSON("call-a / y", "success"),
					jobJSON("call-b / z (1/2)", "success"), jobJSON("call-b / z (1/2)", "success")}})
			}, catChecksMissing},
			"artifact の一覧が件数に届かない": {func(t *testing.T, f *fakeGetter, _ *matchInput) {
				f.bodies[artifactsURL("1")] = mustJSON(t, map[string]any{"total_count": 2, "artifacts": []any{map[string]any{"id": 9, "name": "gate-evidence-1", "expired": false, "size_in_bytes": 512}}})
			}, catAPIError},
			"次の頁が同じリポジトリの別の一覧": {func(_ *testing.T, f *fakeGetter, _ *matchInput) {
				f.next = map[string]string{artifactsURL("1"): base + "/actions/runs/8/artifacts?name=gate-evidence-1&per_page=100&page=2"}
			}, catAPIError},
			"次の頁が読んだ頁に戻る": {func(_ *testing.T, f *fakeGetter, _ *matchInput) {
				f.next = map[string]string{pullsURL(): pullsURL()}
			}, catAPIError},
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
				f.next = map[string]string{pullsURL(): pullsURL() + "&page=2"}
				f.bodies[pullsURL()+"&page=2"] = mustJSON(t, []any{map[string]any{"number": 6, "merged_at": "x", "merge_commit_sha": shaM,
					"base": map[string]any{"ref": lineBranch}, "head": map[string]any{"sha": shaH}}})
			}, catAPIError},
			"artifact の別の頁に重複": {func(t *testing.T, f *fakeGetter, _ *matchInput) {
				f.next = map[string]string{artifactsURL("1"): artifactsURL("1") + "&page=2"}
				f.bodies[artifactsURL("1")] = mustJSON(t, map[string]any{"total_count": 2, "artifacts": []any{map[string]any{"id": 9, "name": "gate-evidence-1", "expired": false, "size_in_bytes": 512}}})
				f.bodies[artifactsURL("1")+"&page=2"] = mustJSON(t, map[string]any{"total_count": 2, "artifacts": []any{map[string]any{"id": 10, "name": "gate-evidence-1", "expired": false, "size_in_bytes": 512}}})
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
				f.bodies[artifactsURL("2")] = mustJSON(t, map[string]any{"total_count": 0, "artifacts": []any{}})
			}, catRunChanged},
			"照合の最後の読み直しが失敗": {func(_ *testing.T, f *fakeGetter, _ *matchInput) {
				first := f.bodies[runsURL()]
				f.after = map[string][]string{runsURL(): {first, "not json"}}
			}, catRunReread},
			"push の commit を読めない": {func(_ *testing.T, f *fakeGetter, _ *matchInput) { delete(f.bodies, base+"/git/commits/"+shaM) }, catAPIError},
			"差分を読めない":             {func(_ *testing.T, f *fakeGetter, _ *matchInput) { delete(f.bodies, compareURL()) }, catAPIError},
		}
		// 古い正常な run 7 と、最新の success の run 8 を並べ、run 8 の証拠の1欄だけを壊す。どの欄でも run 8 を外して
		// run 7 へ戻らず、不整合として止まる。
		staleMods := map[string]func(e *Evidence){
			"PR が負":                  func(e *Evidence) { e.PR = -1 },
			"PR が 0":                 func(e *Evidence) { e.PR = 0 },
			"リポジトリだけが違う":             func(e *Evidence) { e.Repository = "x/y" },
			"線だけが違う":                 func(e *Evidence) { e.BaseRef = "release/v0" },
			"別の PR を名指し、版が違う":        func(e *Evidence) { e.PR, e.Version = 6, 2 },
			"別の PR を名指し、attempt が違う": func(e *Evidence) { e.PR, e.RunAttempt = 6, 2 },
			"別の PR を名指し、head が違う":    func(e *Evidence) { e.PR, e.HeadSHA = 6, shaM },
			"別の PR を名指し、run が違う":     func(e *Evidence) { e.PR, e.RunID = 6, 7 },
		}
		for name, mod := range staleMods {
			cases["最新の success の証拠が壊れ、古い success がある: "+name] = struct {
				mod  func(t *testing.T, f *fakeGetter, i *matchInput)
				want string
			}{func(t *testing.T, f *fakeGetter, _ *matchInput) {
				f.bodies[runsURL()] = mustJSON(t, map[string]any{"total_count": 2, "workflow_runs": []any{
					runJSON(7, 1, "2026-12-20T00:00:00Z", "success"), runJSON(8, 1, "2026-12-21T00:00:00Z", "success")}})
				addEvidence(t, f, 8, mod)
			}, catEvidenceBroken}
		}
		evidenceMods := map[string]func(e *Evidence){
			"版":         func(e *Evidence) { e.Version = 2 },
			"run":       func(e *Evidence) { e.RunID = 8 },
			"head":      func(e *Evidence) { e.HeadSHA = shaM },
			"木の OID の形": func(e *Evidence) { e.CheckedTree = "short" },
			"第1親の木":     func(e *Evidence) { e.ParentTree = sha("9") },
			"base と第1親": func(e *Evidence) { e.Parent = sha("9") },
		}
		for name, mod := range evidenceMods {
			cases["証拠の欄が違う: "+name] = struct {
				mod  func(t *testing.T, f *fakeGetter, i *matchInput)
				want string
			}{func(t *testing.T, f *fakeGetter, _ *matchInput) {
				e := goodEvidence()
				mod(&e)
				f.bodies[base+"/actions/artifacts/9/zip"] = zipOf(t, map[string]string{evidenceFile: mustJSON(t, e)})
			}, catEvidenceBroken}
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

func Test_rereadRun(t *testing.T) {
	t.Parallel()
	f := scenario(t)
	r, ok, err := rereadRun(api(f), shaH, 5, evidenceCache{})
	require.NoError(t, err)
	assert.True(t, ok)
	assert.Equal(t, int64(7), r.run.ID)

	delete(f.bodies, runsURL())
	_, ok, err = rereadRun(api(f), shaH, 5, evidenceCache{})
	require.NoError(t, err)
	assert.False(t, ok, "読めなければ ok が false")

	f = scenario(t)
	f.bodies[runsURL()] = mustJSON(t, map[string]any{"total_count": 2, "workflow_runs": []any{
		runJSON(7, 1, "2026-12-20T00:00:00Z", "success"), runJSON(8, 1, "2026-12-20T00:00:00Z", "success")}})
	addEvidence(t, f, 8, nil)
	_, _, err = rereadRun(api(f), shaH, 5, evidenceCache{})
	require.ErrorIs(t, err, errAmbiguous, "1つに絞れなくなったことは誤りとして返す")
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
	n, head, baseSHA, err := mergedPR(api(f), shaM, lineBranch)
	require.NoError(t, err)
	assert.Equal(t, 5, n)
	assert.Equal(t, shaH, head)
	assert.Equal(t, shaCP, baseSHA)

	f.bodies[pullsURL()] = mustJSON(t, []any{
		map[string]any{"number": 5, "merged_at": "x", "merge_commit_sha": shaM, "base": map[string]any{"ref": lineBranch, "sha": shaCP}, "head": map[string]any{"sha": shaH}},
		map[string]any{"number": 6, "merged_at": "x", "merge_commit_sha": shaM, "base": map[string]any{"ref": lineBranch}, "head": map[string]any{"sha": shaH}}})
	_, _, _, err = mergedPR(api(f), shaM, lineBranch)
	require.ErrorIs(t, err, ghactions.ErrAPI, "2件は API の応答の誤り")

	f.bodies[pullsURL()] = mustJSON(t, []any{map[string]any{"number": 5, "merged_at": "x", "merge_commit_sha": shaM, "base": map[string]any{"ref": lineBranch, "sha": shaCP}, "head": map[string]any{"sha": "short"}}})
	_, _, _, err = mergedPR(api(f), shaM, lineBranch)
	require.ErrorIs(t, err, ghactions.ErrAPI, "head を読めない")
}

func Test_pickGateRun(t *testing.T) {
	t.Parallel()

	t.Run("全頁を読み、ほかの workflow を除いて、証拠の合う run のうち作られた時刻の最後を選ぶ", func(t *testing.T) {
		t.Parallel()
		f := scenario(t)
		f.bodies[runsURL()] = mustJSON(t, map[string]any{"total_count": 3, "workflow_runs": []any{
			runJSON(6, 1, "2026-12-19T00:00:00Z", "success"),
			runJSON(8, 1, "2026-12-20T01:00:00Z", "success"),
		}})
		addEvidence(t, f, 6, nil)
		addEvidence(t, f, 8, nil)
		other := runJSON(9, 1, "2026-12-21T00:00:00Z", "success")
		other["path"] = ".github/workflows/other.yaml"
		f.next = map[string]string{runsURL(): runsURL() + "&page=2"}
		f.bodies[runsURL()+"&page=2"] = mustJSON(t, map[string]any{"total_count": 3, "workflow_runs": []any{other}})
		p, err := pickGateRun(api(f), shaH, 5, evidenceCache{})
		require.NoError(t, err)
		assert.Equal(t, int64(8), p.run.ID)
		require.NotNil(t, p.ev)
		assert.Equal(t, int64(8), p.ev.RunID)
	})

	t.Run("証拠を読む途中の API の誤りは、そのまま返す", func(t *testing.T) {
		t.Parallel()
		f := scenario(t)
		delete(f.bodies, base+"/actions/artifacts/9/zip")
		_, err := pickGateRun(api(f), shaH, 5, evidenceCache{})
		require.ErrorIs(t, err, ghactions.ErrAPI)
	})

	t.Run("total_count の無い一覧", func(t *testing.T) {
		t.Parallel()
		f := scenario(t)
		f.bodies[runsURL()] = `{"workflow_runs": []}`
		_, err := pickGateRun(api(f), shaH, 5, evidenceCache{})
		require.ErrorIs(t, err, ghactions.ErrAPI)
	})

	t.Run("別の Pull Request の run だけなら errNotFound", func(t *testing.T) {
		t.Parallel()
		f := scenario(t)
		addEvidence(t, f, 7, func(e *Evidence) { e.PR = 6 })
		_, err := pickGateRun(api(f), shaH, 5, evidenceCache{})
		require.ErrorIs(t, err, errNotFound)
	})

	t.Run("証拠の無い最後の run を、別の Pull Request の run と区別できなければ errAmbiguous", func(t *testing.T) {
		t.Parallel()
		f := scenario(t)
		f.bodies[runsURL()] = mustJSON(t, map[string]any{"total_count": 2, "workflow_runs": []any{
			runJSON(8, 1, "2026-12-21T00:00:00Z", "failure"), runJSON(9, 1, "2026-12-19T00:00:00Z", "success")}})
		addEvidence(t, f, 9, func(e *Evidence) { e.PR = 6 })
		_, err := pickGateRun(api(f), shaH, 5, evidenceCache{})
		require.ErrorIs(t, err, errAmbiguous)
	})

	t.Run("証拠の無い最後の run は、同じ head に別の Pull Request が無ければ選ぶ", func(t *testing.T) {
		t.Parallel()
		f := scenario(t)
		f.bodies[runsURL()] = mustJSON(t, map[string]any{"total_count": 1, "workflow_runs": []any{runJSON(8, 1, "2026-12-21T00:00:00Z", "failure")}})
		p, err := pickGateRun(api(f), shaH, 5, evidenceCache{})
		require.NoError(t, err)
		assert.Equal(t, int64(8), p.run.ID)
		assert.Nil(t, p.ev)
		require.ErrorIs(t, p.evErr, errNotFound)
	})
}

func Test_attributable(t *testing.T) {
	t.Parallel()
	r := gateRun{ID: 7, RunAttempt: 1}
	assert.True(t, attributable(goodEvidence(), r, shaH))
	e := goodEvidence()
	e.BaseRef, e.Repository = "-release", "x"
	assert.True(t, attributable(e, r, shaH), "線とリポジトリは帰属に使わない（候補に残して照合で不整合にする）")
	for name, mod := range map[string]func(e *Evidence){
		"版":       func(e *Evidence) { e.Version = 2 },
		"run":     func(e *Evidence) { e.RunID = 8 },
		"attempt": func(e *Evidence) { e.RunAttempt = 2 },
		"head":    func(e *Evidence) { e.HeadSHA = shaM },
		"PR":      func(e *Evidence) { e.PR = 0 },
		"PR が負":   func(e *Evidence) { e.PR = -1 },
	} {
		e := goodEvidence()
		mod(&e)
		assert.False(t, attributable(e, r, shaH), name)
	}
}

func Test_evidenceCache_read(t *testing.T) {
	t.Parallel()
	f := scenario(t)
	c := evidenceCache{}
	r := gateRun{ID: 7, RunAttempt: 1}
	for range 3 {
		e, err := c.read(api(f), r)
		require.NoError(t, err)
		assert.Equal(t, int64(7), e.RunID)
	}
	assert.Equal(t, 1, f.reads[base+"/actions/artifacts/9/zip"], "読めた証拠は読み直さない")

	f.bodies[artifactsURLFor(8, "1")] = mustJSON(t, map[string]any{"total_count": 0, "artifacts": []any{}})
	for range 2 {
		_, err := c.read(api(f), gateRun{ID: 8, RunAttempt: 1})
		require.ErrorIs(t, err, errNotFound)
	}
	assert.Equal(t, 2, f.reads[artifactsURLFor(8, "1")], "無かった証拠は読み直す（待つ間に置かれることがある）")

	f.bodies[artifactsURL("2")] = mustJSON(t, map[string]any{"total_count": 0, "artifacts": []any{}})
	_, err := c.read(api(f), gateRun{ID: 7, RunAttempt: 2})
	require.ErrorIs(t, err, errNotFound, "同じ run の別の attempt は、持っている証拠を使わない")

	for range 2 {
		_, err := c.read(api(f), gateRun{ID: 9, RunAttempt: 1})
		require.ErrorIs(t, err, ghactions.ErrAPI)
	}
	assert.Equal(t, 2, f.reads[artifactsURLFor(9, "1")], "API の誤りは持たない")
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
	f.next = map[string]string{jobsURL(): jobsURL() + "&page=2"}
	f.bodies[jobsURL()] = mustJSON(t, map[string]any{"total_count": 2, "jobs": []any{jobJSON("call-a / x", "success")}})
	f.bodies[jobsURL()+"&page=2"] = mustJSON(t, map[string]any{"total_count": 2, "jobs": []any{jobJSON("call-a / y", "success")}})
	jobs, err := runJobs(api(f), 7, 1)
	require.NoError(t, err)
	assert.Len(t, jobs, 2, "全頁を読む")
	f.bodies[jobsURL()+"&page=2"] = mustJSON(t, map[string]any{"total_count": 3, "jobs": []any{jobJSON("call-a / y", "success")}})
	_, err = runJobs(api(f), 7, 1)
	require.ErrorIs(t, err, ghactions.ErrAPI, "頁の間で件数が変わる")
}

func Test_listAll(t *testing.T) {
	t.Parallel()
	type row struct {
		ID int64 `json:"id"`
	}
	id := func(r row) int64 { return r.ID }
	first := base + "/things?per_page=100"
	page := func(total int, ids ...int) string {
		rows := make([]any, 0, len(ids))
		for _, i := range ids {
			rows = append(rows, map[string]any{"id": i})
		}
		return mustJSON(t, map[string]any{"total_count": total, "items": rows})
	}

	t.Run("同じ一覧の次の頁を、/repositories/<id> の形も含めて辿る", func(t *testing.T) {
		t.Parallel()
		second := apiRoot + "/repositories/42/things?per_page=100&page=2"
		f := &fakeGetter{bodies: map[string]string{first: page(2, 1), second: page(2, 2), base: `{"id": 42, "full_name": "o/r"}`},
			next: map[string]string{first: second}}
		got, err := listAll(api(f), "/things", url.Values{}, "items", id)
		require.NoError(t, err)
		assert.Equal(t, []row{{1}, {2}}, got)
	})

	// 各ケースは、総数2・1頁目に1件から始める。正しい次の頁なら2件目が読める状態で、次の頁を壊す。
	second := first + "&page=2"
	shape := map[string]func(f *fakeGetter){
		"件数に届かない":     func(f *fakeGetter) { delete(f.next, first) },
		"id が重なる":     func(f *fakeGetter) { f.bodies[second] = page(2, 1) },
		"id が無い":      func(f *fakeGetter) { f.bodies[second] = page(2, 0) },
		"頁の間で件数が変わる":  func(f *fakeGetter) { f.bodies[second] = page(3, 2) },
		"件数に達した後に次の頁": func(f *fakeGetter) { f.next[second] = first + "&page=3"; f.bodies[first+"&page=3"] = page(2, 3) },
		"total_count が負": func(f *fakeGetter) {
			f.bodies[first] = page(-1, 1)
			delete(f.next, first)
		},
		"total_count が無い": func(f *fakeGetter) { f.bodies[first] = `{"items": [{"id": 1}]}` },
		"total_count が null": func(f *fakeGetter) {
			f.bodies[first] = `{"total_count": null, "items": []}`
			delete(f.next, first)
		},
		"行の欄が null": func(f *fakeGetter) {
			f.bodies[first] = `{"total_count": 0, "items": null}`
			delete(f.next, first)
		},
		"一覧を読めない": func(f *fakeGetter) { delete(f.bodies, first) },
	}
	for name, mod := range shape {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := &fakeGetter{bodies: map[string]string{first: page(2, 1), second: page(2, 2)}, next: map[string]string{first: second}}
			mod(f)
			_, err := listAll(api(f), "/things", url.Values{}, "items", id)
			require.ErrorIs(t, err, ghactions.ErrAPI)
		})
	}

	// 不正な次の頁の URL にも有効な2件目を置き、URL で拒んだこと（その URL を読まないこと）を確かめる。
	badNext := map[string]string{
		"頁を飛ばす":       first + "&page=3",
		"頁の番号が2つ":     first + "&page=2&page=2",
		"別の path":     base + "/other?per_page=100&page=2",
		"問いが違う":       first + "&page=2&name=x",
		"別のホスト":       "https://evil.example/things?per_page=100&page=2",
		"別のリポジトリの id": apiRoot + "/repositories/43/things?per_page=100&page=2",
		"読んだ頁に戻る":     first,
	}
	for name, next := range badNext {
		t.Run("次の頁の URL を拒む: "+name, func(t *testing.T) {
			t.Parallel()
			f := &fakeGetter{bodies: map[string]string{first: page(2, 1), base: `{"id": 42, "full_name": "o/r"}`}, next: map[string]string{first: next}}
			if next != first {
				f.bodies[next] = page(2, 2)
			}
			_, err := listAll(api(f), "/things", url.Values{}, "items", id)
			require.ErrorIs(t, err, ghactions.ErrAPI)
			if next != first {
				assert.Zero(t, f.reads[next], "拒んだ URL を読まない")
			} else {
				assert.Equal(t, 1, f.reads[first], "読んだ頁を読み直さない")
			}
		})
	}

	t.Run("配列の頁でも頁の飛ばしを拒む", func(t *testing.T) {
		t.Parallel()
		f := &fakeGetter{bodies: map[string]string{first: `[{"id": 1}]`, first + "&page=3": `[{"id": 3}]`}, next: map[string]string{first: first + "&page=3"}}
		_, err := listAll(api(f), "/things", url.Values{}, "", id)
		require.ErrorIs(t, err, ghactions.ErrAPI)
		assert.Zero(t, f.reads[first+"&page=3"])
	})

	t.Run("配列の頁は total_count を持たない", func(t *testing.T) {
		t.Parallel()
		f := &fakeGetter{bodies: map[string]string{first: `[{"id": 1}, {"id": 2}]`}}
		got, err := listAll(api(f), "/things", url.Values{}, "", id)
		require.NoError(t, err)
		assert.Len(t, got, 2)
	})
}

func Test_listPage(t *testing.T) {
	t.Parallel()
	f := &fakeGetter{bodies: map[string]string{base + "/x": `{"total_count": 1, "items": [1]}`, base + "/y": `{"total_count": "a", "items": []}`}}
	items, n, _, err := listPage[int](api(f), base+"/x", "items")
	require.NoError(t, err)
	assert.Equal(t, []int{1}, items)
	assert.Equal(t, 1, n)
	_, _, _, err = listPage[int](api(f), base+"/y", "items")
	require.ErrorIs(t, err, ghactions.ErrAPI, "total_count を読めない")
	_, _, _, err = listPage[int](api(f), base+"/z", "items")
	require.ErrorIs(t, err, ghactions.ErrAPI, "頁を読めない")
}

func Test_sameList(t *testing.T) {
	t.Parallel()
	prefix := base + "/things?"
	assert.True(t, sameList(prefix+"per_page=100", prefix, "per_page=100", 1))
	assert.True(t, sameList(prefix+"per_page=100&page=3", prefix, "per_page=100", 3))
	assert.False(t, sameList(prefix+"per_page=100&page=3", prefix, "per_page=100", 2), "頁を飛ばす")
	assert.False(t, sameList(prefix+"per_page=100&page=1", prefix, "per_page=100", 1), "1頁目は番号を持たない")
	assert.False(t, sameList(prefix+"per_page=100&page=x", prefix, "per_page=100", 2), "番号でない")
	assert.False(t, sameList(base+"/thingsX?per_page=100", prefix, "per_page=100", 1), "path の続き")
	assert.False(t, sameList(prefix+"per_page=100#x", prefix, "per_page=100", 1), "fragment")
	assert.False(t, sameList(prefix+"per_page=%zz", prefix, "per_page=100", 1), "問いを読めない")
}

func Test_expectedChildren(t *testing.T) {
	t.Parallel()
	read := func(string) ([]byte, error) {
		return []byte("jobs:\n  plain:\n    runs-on: u\n  named:\n    name: Nice name\n    runs-on: u\n" +
			"  shard:\n    name: s (${{ matrix.n }}/${{ strategy.job-total }})\n    strategy:\n      matrix:\n        n: [1, 2]\n    runs-on: u\n"), nil
	}
	got, err := expectedChildren(read, checksdecl.Check{Name: "c", Workflow: "c.yaml"})
	require.NoError(t, err)
	assert.Equal(t, []string{"Nice name", "plain", "s (1/2)", "s (2/2)"}, got)

	for name, body := range map[string]string{
		"名前の式を読めない":                "jobs:\n  a:\n    name: ${{ inputs.x }}\n",
		"入れ子の再利用の呼び出し":             "jobs:\n  a:\n    uses: ./.github/workflows/x.yaml\n",
		"job が0件":                  "name: x\n",
		"YAML でない":                 "jobs: [",
		"2つの job の名前が重なる":          "jobs:\n  a:\n    name: same\n  b:\n    name: same\n",
		"matrix の名前が shard で変わらない": "jobs:\n  a:\n    name: t (${{ strategy.job-total }})\n    strategy:\n      matrix:\n        n: [1, 2]\n",
	} {
		_, err := expectedChildren(func(string) ([]byte, error) { return []byte(body), nil }, checksdecl.Check{Name: "c", Workflow: "c.yaml"})
		require.ErrorIs(t, err, errUsage, name)
	}
	_, err = expectedChildren(func(string) ([]byte, error) { return nil, os.ErrNotExist }, checksdecl.Check{Name: "c", Workflow: "c.yaml"})
	require.ErrorIs(t, err, errUsage, "workflow を読めない")
}

func Test_jobNames(t *testing.T) {
	t.Parallel()
	got, err := jobNames("id", "", nil)
	require.NoError(t, err)
	assert.Equal(t, []string{"id"}, got, "名前が無ければ job の id")
	got, err = jobNames("id", "", map[string]any{"v": []any{"a", "b"}})
	require.NoError(t, err)
	assert.Equal(t, []string{"id (a)", "id (b)"}, got, "式の無い名前には値を付ける")
	got, err = jobNames("id", "t ${{matrix.v}} ${{ strategy.job-index }}", map[string]any{"v": []any{1, 2}})
	require.NoError(t, err)
	assert.Equal(t, []string{"t 1 0", "t 2 1"}, got)

	for name, tc := range map[string]struct {
		name   string
		matrix map[string]any
	}{
		"matrix の無い式の名前": {"${{ matrix.v }}", nil},
		"key が2つ":        {"", map[string]any{"a": []any{1}, "b": []any{2}}},
		"値の列でない":         {"", map[string]any{"a": "x"}},
		"空の列":            {"", map[string]any{"a": []any{}}},
		"値が入れ子":          {"", map[string]any{"a": []any{map[string]any{"x": 1}}}},
		"別の key の式":      {"${{ matrix.other }}", map[string]any{"a": []any{1}}},
	} {
		_, err := jobNames("id", tc.name, tc.matrix)
		require.Error(t, err, name)
	}
}

func Test_judgeChildren(t *testing.T) {
	t.Parallel()
	want := []string{"plain", "shard (1/2)", "shard (2/2)"}
	j := func(name, status, conclusion string, attempt int) job {
		return job{Name: name, Status: status, Conclusion: conclusion, RunAttempt: attempt}
	}
	ok := []job{
		j("call-c / plain", "completed", "success", 1),
		j("call-c / shard (1/2)", "completed", "success", 1),
		j("call-c / shard (2/2)", "completed", "success", 1),
		j("call-cc / plain", "completed", "failure", 1),
	}
	status, seen := judgeChildren("call-c", want, ok, 1)
	assert.Equal(t, "success", status, "別の呼び出しの job は数えない")
	assert.Equal(t, []string{"call-c / plain=success", "call-c / shard (1/2)=success", "call-c / shard (2/2)=success"}, seen)

	bad := map[string][]job{
		"shard の1つが欠ける": {ok[0], ok[1]},
		"plain が2件":     {ok[0], ok[0], ok[1], ok[2]},
		"skipped":       {j("call-c / plain", "completed", "skipped", 1), ok[1], ok[2]},
		"別の attempt":    {j("call-c / plain", "completed", "success", 2), ok[1], ok[2]},
		"未完了":           {j("call-c / plain", "in_progress", "", 1), ok[1], ok[2]},
		"期待に無い job":     {ok[0], ok[1], ok[2], j("call-c / extra", "completed", "success", 1)},
	}
	for name, jobs := range bad {
		status, _ := judgeChildren("call-c", want, jobs, 1)
		assert.NotEqual(t, "success", status, name)
	}
}

func Test_workflowJobIDs(t *testing.T) {
	t.Parallel()
	got, err := workflowJobIDs(readWorkflow, lineWorkflow)
	require.NoError(t, err)
	assert.Equal(t, map[string]bool{"call-a": true, "call-b": true, "line-gate": true}, got)
	_, err = workflowJobIDs(readWorkflow, "missing.yaml")
	require.ErrorIs(t, err, errUsage, "読めない")
	_, err = workflowJobIDs(func(string) ([]byte, error) { return []byte("on: push\n"), nil }, lineWorkflow)
	require.ErrorIs(t, err, errUsage, "job が0件")
}

func Test_firstBad(t *testing.T) {
	t.Parallel()
	assert.Equal(t, "x", firstBad("success", "x"))
	assert.Equal(t, "y", firstBad("y", "x"), "最初の理由を保つ")
}

func Test_compareLine(t *testing.T) {
	t.Parallel()
	lineJobs := base + "/actions/runs/11/attempts/1/jobs?per_page=100"
	matched := func(t *testing.T, f *fakeGetter) (Result, matchInput) {
		t.Helper()
		i := in()
		i.lineRun, i.lineTry = 11, 1
		r := matchPush(api(f), repoName, i)
		require.Equal(t, catMatch, r.Category, r.Detail)
		return r, i
	}

	t.Run("線の側で失敗した検査を食い違いとして記録する", func(t *testing.T) {
		t.Parallel()
		f := scenario(t)
		f.bodies[lineJobs] = mustJSON(t, map[string]any{"total_count": 5, "jobs": []any{jobJSON("call-a / x", "success"), jobJSON("call-a / y", "success"),
			jobJSON("call-b / z (1/2)", "success"), jobJSON("call-b / z (2/2)", "failure"), jobJSON("line-match", "success")}})
		r, i := matched(t, f)
		compareLine(api(f), i, &r)
		assert.Equal(t, map[string]string{"a": "success", "b": "failure:call-b / z (2/2)"}, r.LineChecks)
		assert.Equal(t, []string{"b"}, r.Diverge)
		assert.Empty(t, r.LineCompareError)
		assert.Equal(t, catMatch, r.Category, "分類は変えない")
	})

	t.Run("線の検証が呼ぶのに子 job が1つも無い検査は absent で、食い違いに数える", func(t *testing.T) {
		t.Parallel()
		f := scenario(t)
		f.bodies[lineJobs] = mustJSON(t, map[string]any{"total_count": 2, "jobs": []any{jobJSON("call-a / x", "success"), jobJSON("call-a / y", "success")}})
		r, i := matched(t, f)
		compareLine(api(f), i, &r)
		assert.Equal(t, "absent", r.LineChecks["b"])
		assert.Equal(t, []string{"b"}, r.Diverge)
	})

	t.Run("線の検証が呼ばない検査は not-called で、比べない", func(t *testing.T) {
		t.Parallel()
		f := scenario(t)
		f.bodies[lineJobs] = mustJSON(t, map[string]any{"total_count": 2, "jobs": []any{jobJSON("call-a / x", "success"), jobJSON("call-a / y", "success")}})
		r, i := matched(t, f)
		i.workflow = func(name string) ([]byte, error) {
			if name == lineWorkflow {
				return []byte("jobs:\n  call-a:\n    uses: ./a.yaml\n"), nil
			}
			return readWorkflow(name)
		}
		compareLine(api(f), i, &r)
		assert.Equal(t, "not-called", r.LineChecks["b"])
		assert.Empty(t, r.Diverge)
	})

	t.Run("線の検証の workflow を読めなければ理由を残す", func(t *testing.T) {
		t.Parallel()
		f := scenario(t)
		r, i := matched(t, f)
		i.workflow = func(string) ([]byte, error) { return nil, os.ErrNotExist }
		compareLine(api(f), i, &r)
		assert.NotEmpty(t, r.LineCompareError)
		assert.Zero(t, f.reads[lineJobs], "job を読む前に止まる")
	})

	t.Run("線の側の job を読めなければ理由を残す", func(t *testing.T) {
		t.Parallel()
		f := scenario(t)
		r, i := matched(t, f)
		compareLine(api(f), i, &r)
		assert.NotEmpty(t, r.LineCompareError)
		assert.Nil(t, r.LineChecks)
	})

	t.Run("gate の子 job を読めていない照合と、線の run の無い入力では読まない", func(t *testing.T) {
		t.Parallel()
		f := scenario(t)
		i := in()
		i.lineRun, i.lineTry = 11, 1
		r := Result{Category: catNoPR}
		compareLine(api(f), i, &r)
		assert.Zero(t, f.reads[lineJobs])
		r = Result{Category: catMatch, Children: map[string][]string{}}
		compareLine(api(f), in(), &r)
		assert.Zero(t, f.reads[lineJobs])
	})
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
	r, err := waitGateRun(api(f), shaH, 5, i, evidenceCache{})
	require.NoError(t, err)
	assert.Equal(t, "completed", r.run.Status)
	assert.Equal(t, 1, slept, "終わるまで読み直す")

	f = scenario(t)
	f.after = map[string][]string{runsURL(): {mustJSON(t, map[string]any{"total_count": 1, "workflow_runs": []any{running}}), "not json"}}
	r, err = waitGateRun(api(f), shaH, 5, i, evidenceCache{})
	require.NoError(t, err, "待つ間の読み直しに失敗しても、最後に読めた run を返す")
	assert.Equal(t, "in_progress", r.run.Status)

	f = scenario(t)
	f.after = map[string][]string{runsURL(): {
		mustJSON(t, map[string]any{"total_count": 1, "workflow_runs": []any{running}}),
		mustJSON(t, map[string]any{"total_count": 2, "workflow_runs": []any{running, runJSON(9, 1, "2026-12-19T00:00:00Z", "success")}}),
	}}
	addEvidence(t, f, 9, func(e *Evidence) { e.PR = 6 })
	_, err = waitGateRun(api(f), shaH, 5, i, evidenceCache{})
	require.ErrorIs(t, err, errAmbiguous, "待つ間に1つに絞れなくなれば、初回と同じく誤りとして返す")
}

func Test_summaryOf(t *testing.T) {
	t.Parallel()
	s := summaryOf(Result{SHA: shaM, Category: catMatch, PR: 5, RunID: 7, RunAttempt: 1, Detail: "d", Checks: map[string]string{"b": "success", "a": "success"}})
	assert.Contains(t, s, "**match**")
	assert.Contains(t, s, "#5")
	assert.Less(t, strings.Index(s, "| a |"), strings.Index(s, "| b |"), "検査の名前の順")
	s = summaryOf(Result{SHA: shaM, Category: catMatch, Checks: map[string]string{"a": "success"}, LineChecks: map[string]string{"a": "failure:x"},
		Diverge: []string{"a"}, LineCompareError: "e"})
	assert.Contains(t, s, "| a | success | failure:x |")
	assert.Contains(t, s, "食い違う検査: a")
	assert.Contains(t, s, "読めません: e")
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
