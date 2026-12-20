package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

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
	return Evidence{Version: 1, Repository: repoName, RunID: 7, RunAttempt: 1, PR: 5, BaseRef: lineBranch, BaseSHA: shaP,
		HeadSHA: shaH, CheckedSHA: shaC, CheckedTree: treeM, Parent: shaCP, ParentTree: treeP}
}

func runJSON(id int, attempt int, created, conclusion string) map[string]any {
	return map[string]any{"id": id, "run_attempt": attempt, "head_sha": shaH, "event": "pull_request", "path": gateWorkflow,
		"status": "completed", "conclusion": conclusion, "created_at": created,
		"pull_requests": []any{map[string]any{"number": 5, "base": map[string]any{"ref": lineBranch, "sha": shaP}}}}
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
		artifactsURL("1"):                 mustJSON(t, map[string]any{"total_count": 1, "artifacts": []any{map[string]any{"id": 9, "name": "gate-evidence-1", "expired": false}}}),
		base + "/actions/artifacts/9/zip": zipOf(t, map[string]string{evidenceFile: mustJSON(t, goodEvidence())}),
		base + "/git/commits/" + shaC: mustJSON(t, map[string]any{"sha": shaC, "tree": map[string]any{"sha": treeM},
			"parents": []any{map[string]any{"sha": shaCP}, map[string]any{"sha": shaH}}}),
		base + "/git/commits/" + shaCP: mustJSON(t, map[string]any{"sha": shaCP, "tree": map[string]any{"sha": treeP}, "parents": []any{}}),
		jobsURL(): mustJSON(t, map[string]any{"total_count": 3, "jobs": []any{
			jobJSON("call-a / x", "success"), jobJSON("call-a / y", "success"), jobJSON("call-b", "success")}}),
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

func in() matchInput { return matchInput{sha: shaM, branch: lineBranch, reuse: []string{"a", "b"}} }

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
			}, catDefinition},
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
				f.bodies[jobsURL()] = mustJSON(t, map[string]any{"total_count": 2, "jobs": []any{jobJSON("call-a / x", "failure"), jobJSON("call-b", "success")}})
			}, catChecksMissing},
			"再利用する検査が skipped": {func(t *testing.T, f *fakeGetter, _ *matchInput) {
				f.bodies[jobsURL()] = mustJSON(t, map[string]any{"total_count": 2, "jobs": []any{jobJSON("call-a", "skipped"), jobJSON("call-b", "success")}})
			}, catChecksMissing},
			"再利用する検査の job が無い": {func(t *testing.T, f *fakeGetter, _ *matchInput) {
				f.bodies[jobsURL()] = mustJSON(t, map[string]any{"total_count": 1, "jobs": []any{jobJSON("call-b", "success")}})
			}, catChecksMissing},
			"job の一覧を読み切れない": {func(t *testing.T, f *fakeGetter, _ *matchInput) {
				f.bodies[jobsURL()] = mustJSON(t, map[string]any{"total_count": 5, "jobs": []any{jobJSON("call-a", "success"), jobJSON("call-b", "success")}})
			}, catAPIError},
			"照合の間に最新の run が変わった": {func(t *testing.T, f *fakeGetter, _ *matchInput) {
				first := f.bodies[runsURL()]
				second := mustJSON(t, map[string]any{"total_count": 2, "workflow_runs": []any{
					runJSON(7, 1, "2026-12-20T00:00:00Z", "success"), runJSON(8, 1, "2026-12-20T00:05:00Z", "success")}})
				f.after = map[string][]string{runsURL(): {first, second}}
			}, catRunChanged},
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
				assert.NotEmpty(t, r.Detail)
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
	require.Error(t, err, "attempt の名前の artifact を読む（無い URL）")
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
		"版":       func(e *Evidence) { e.Version = 2 },
		"リポジトリ":   func(e *Evidence) { e.Repository = "x/y" },
		"run":     func(e *Evidence) { e.RunID = 8 },
		"PR":      func(e *Evidence) { e.PR = 6 },
		"head":    func(e *Evidence) { e.HeadSHA = shaM },
		"base":    func(e *Evidence) { e.BaseRef = "release/v0" },
		"OID の形":  func(e *Evidence) { e.CheckedTree = "short" },
		"base の形": func(e *Evidence) { e.BaseSHA = "" },
	}
	for name, mod := range mods {
		e := goodEvidence()
		mod(&e)
		assert.NotEmpty(t, evidenceMismatch(e, repoName, run, 5, shaH, lineBranch), name)
	}
}

func Test_checkResults(t *testing.T) {
	t.Parallel()
	f := scenario(t)
	f.bodies[jobsURL()] = mustJSON(t, map[string]any{"total_count": 4, "jobs": []any{
		jobJSON("call-a / x", "success"),
		map[string]any{"name": "call-b / y", "status": "in_progress", "conclusion": "", "run_attempt": 1},
		map[string]any{"name": "call-c", "status": "completed", "conclusion": "success", "run_attempt": 2},
		jobJSON("call-ab", "success"),
	}})
	got, err := checkResults(api(f), gateRun{ID: 7, RunAttempt: 1}, []string{"a", "b", "c", "d"})
	require.NoError(t, err)
	assert.Equal(t, map[string]string{"a": "success", "b": "in_progress", "c": "other-attempt", "d": "missing"}, got,
		"call-ab は call-a の子 job ではない")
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
	assert.Equal(t, []string{"go-test"}, reusable(d), "push で範囲が変わる検査を除く")
}

func Test_runMatch(t *testing.T) {
	// 作業ディレクトリの .github/settings/checks.json を読むので、Chdir を使う（t.Parallel と両立しない）。
	dir := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(dir, ".github", "settings"), 0o750))
	require.NoError(t, os.WriteFile(filepath.Join(dir, checksFile),
		[]byte(`{"checks":[{"name":"a","workflow":"a.yaml","paths":["**"],"scope":"tree","required":true}]}`), 0o600))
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
