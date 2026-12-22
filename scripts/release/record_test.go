package main

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"terraform-aws-boilerplate/scripts/lib/branchdecl"
	"terraform-aws-boilerplate/scripts/lib/driftrecord"
	"terraform-aws-boilerplate/scripts/lib/fakeexec"
	"terraform-aws-boilerplate/scripts/lib/ghactions"
	"terraform-aws-boilerplate/scripts/lib/releaserecord"
	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

const (
	apiBase    = "https://api.test/repos/o/r"
	treeSHA    = "3333333333333333333333333333333333333333"
	otherTree  = "4444444444444444444444444444444444444444"
	defBranch  = "release/v1.0.0"
	verifyID   = 11
	driftID    = 22
	checksJSON = `{"common_checks":["terraform-gates"],"other_checks":{},"common_packages":[],` +
		`"usecases":{"finops":{"packages":["plan.finops"]}},"excluded_usecases":{},"excluded_packages":{}}`
)

// fakeAPI は、URL ごとに応答の列を返す偽の REST。列の最後の応答は繰り返す。登録の無い URL は ErrAPI。
type fakeAPI struct {
	mu     sync.Mutex
	bodies map[string][]string
	next   map[string]string
	hits   map[string]int
}

func newFakeAPI() *fakeAPI {
	return &fakeAPI{bodies: map[string][]string{}, next: map[string]string{}, hits: map[string]int{}}
}

func (f *fakeAPI) set(path string, bodies ...string) { f.bodies[apiBase+path] = bodies }

func (f *fakeAPI) Get(u string) ([]byte, string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	seq, ok := f.bodies[u]
	if !ok {
		return nil, "", xerrors.Wrapf(ghactions.ErrAPI, "%s: HTTP 404", u)
	}
	i := min(f.hits[u], len(seq)-1)
	f.hits[u]++

	return []byte(seq[i]), f.next[u], nil
}

// runsPath は、ghactions.Runs が組む run の一覧の問いのパス。
func runsPath(workflow, branch string, since time.Time) string {
	q := url.Values{}
	q.Set("event", "workflow_dispatch")
	q.Set("branch", branch)
	q.Set("created", ">="+since.UTC().Format(time.RFC3339))
	q.Set("per_page", "100")

	return "/actions/workflows/" + workflow + "/runs?" + q.Encode()
}

func runJSON(id int64, workflow, branch, sha, status string) string {
	b, _ := json.Marshal(map[string]any{
		"id": id, "run_attempt": 1, "head_sha": sha, "head_branch": branch, "event": "workflow_dispatch",
		"path": ".github/workflows/" + workflow, "status": status, "conclusion": "success",
	})

	return string(b)
}

func runsJSON(runs ...string) string {
	return `{"total_count":` + itoa(len(runs)) + `,"workflow_runs":[` + strings.Join(runs, ",") + `]}`
}

func itoa(n int) string { b, _ := json.Marshal(n); return string(b) }

func zipOf(t *testing.T, files map[string]string) string {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, body := range files {
		w, err := zw.Create(name)
		require.NoError(t, err)
		_, err = w.Write([]byte(body))
		require.NoError(t, err)
	}
	require.NoError(t, zw.Close())

	return buf.String()
}

func unitsJSON(stage string, units map[string]string) string {
	type u struct {
		Stage  string `json:"stage"`
		Unit   string `json:"unit"`
		Status string `json:"status"`
	}
	var list []u
	for name, status := range units {
		list = append(list, u{stage, name, status})
	}
	b, _ := json.Marshal(map[string]any{"version": 1, "units": list})

	return string(b)
}

func driftJSON(state, tree, result string) string {
	b, _ := json.Marshal(driftrecord.Record{Version: 1, State: state, SHA: fakeSHA, Tree: tree, Result: driftrecord.Result(result)})

	return string(b)
}

// setArtifact は、run の artifact を1つ登録する。
func setArtifact(t *testing.T, f *fakeAPI, run int64, id int64, name string, files map[string]string) {
	t.Helper()
	body := zipOf(t, files)
	f.set("/actions/runs/"+itoa(int(run))+"/artifacts?per_page=100&name="+url.QueryEscape(name),
		`{"total_count":1,"artifacts":[{"id":`+itoa(int(id))+`,"name":"`+name+`","size_in_bytes":`+itoa(len(body))+`,"expired":false}]}`)
	f.set("/actions/artifacts/"+itoa(int(id))+"/zip", body)
}

// fixture は、finops を env/admin が呼ぶ木と、記録がすべて達成になる REST と git の偽物を組む。
type fixture struct {
	api   *fakeAPI
	git   *fakeRunner
	now   time.Time
	c     recorder
	slept int
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	fx := &fixture{api: newFakeAPI(), now: time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)}
	fx.git = &fakeRunner{outputs: map[string]string{
		"git rev-parse --verify HEAD":                     fakeSHA + "\n",
		"git rev-parse --verify origin/production":        fakeSHA + "\n",
		"git rev-parse --verify HEAD^{tree}":              treeSHA + "\n",
		"git rev-parse --verify origin/production^{tree}": treeSHA + "\n",
		"git rev-parse --verify origin/develop^{tree}":    treeSHA + "\n",
	}}
	since := fx.now.Add(-clockSkew)
	a := fx.api
	a.set("", `{"permissions":{"push":true},"default_branch":"`+defBranch+`"}`)
	a.set(runsPath(verifyWorkflow, "production", since), runsJSON(runJSON(verifyID, verifyWorkflow, "production", fakeSHA, "queued")))
	a.set(runsPath(driftWorkflow, defBranch, since), runsJSON(runJSON(driftID, driftWorkflow, defBranch, strings.Repeat("5", 40), "queued")))
	a.set("/actions/runs/11", runJSON(verifyID, verifyWorkflow, "production", fakeSHA, "completed"))
	a.set("/actions/runs/22", runJSON(driftID, driftWorkflow, defBranch, strings.Repeat("5", 40), "completed"))
	a.set("/actions/runs/11/attempts/1/jobs?per_page=100",
		`{"total_count":1,"jobs":[{"name":"call-terraform-gates / tf-lint","status":"completed","conclusion":"success","run_attempt":1}]}`)
	setArtifact(t, a, verifyID, 1, "units-tf-fmt-check-1", map[string]string{"tf-fmt-check.json": unitsJSON("tf-fmt-check", map[string]string{"usecases": "success", "env": "success"})})
	setArtifact(t, a, verifyID, 2, "units-tf-lint-1", map[string]string{"tf-lint.json": unitsJSON("tf-lint", map[string]string{"usecases/finops": "success", "env/admin": "success"})})
	setArtifact(t, a, verifyID, 3, "units-tf-validate-test-1", map[string]string{
		"tf-validate.json": unitsJSON("tf-validate", map[string]string{"usecases/finops": "success", "env/admin": "success"}),
		"tf-test.json":     unitsJSON("tf-test", map[string]string{"usecases/finops": "success"}),
	})
	setArtifact(t, a, verifyID, 4, "units-tf-policy-plan-1", map[string]string{
		"tf-policy-reference.json": unitsJSON("tf-policy-reference", map[string]string{"plan.finops": "success"}),
		"tf-policy-env.json":       unitsJSON("tf-policy-env", map[string]string{"plan.finops": "not-run"}),
	})
	setArtifact(t, a, driftID, 5, "drift-records-1", map[string]string{"drift-record-admin-workload.json": driftJSON("admin-workload", treeSHA, "clean")})

	fsys := fstest.MapFS{
		".github/settings/release-checks.json":  {Data: []byte(checksJSON)},
		".github/release/v1.0.0.md":             {Data: []byte("# v1.0.0\n\n")},
		"usecases/finops/main.tf":               {Data: []byte("")},
		"usecases/finops/tests/unit.tftest.hcl": {Data: []byte("")},
		"env/admin/main.tf":                     {Data: []byte(`module "finops" { source = "../../usecases/finops" }`)},
	}
	fx.c = recorder{
		api: ghactions.NewAPI(a, "https://api.test", "o/r"), run: fx.git.run, out: fx.git.output,
		now: func() time.Time { return fx.now }, sleep: func(d time.Duration) { fx.slept++; fx.now = fx.now.Add(d) },
		fsys: fsys, dir: filepath.Join(t.TempDir(), "v1.0.0"), poll: time.Minute, find: 5 * time.Minute, wait: 30 * time.Minute,
	}

	return fx
}

var recordDecl = branchdecl.Branches{
	Deploy: []branchdecl.DeployBranch{{Branch: "production", Env: "prd", ReleaseBase: true}, {Branch: "develop", Env: "dev"}},
}

func Test_recorder_record(t *testing.T) {
	t.Parallel()

	t.Run("すべての段が通れば達成の記録と表を書き、固定した commit を返す", func(t *testing.T) {
		t.Parallel()
		fx := newFixture(t)
		out, err := fx.c.record(recordDecl, "production", "v1.0.0")
		require.NoError(t, err)
		assert.Equal(t, fakeSHA, out.SHA)
		rec, err := readRecord(out.Record)
		require.NoError(t, err)
		assert.True(t, rec.Met, "problems=%v", rec.Problems)
		assert.Equal(t, int64(verifyID), rec.Verify.ID)
		assert.Contains(t, fx.git.calls, "gh workflow run scheduled-verify.yaml --ref production")
		assert.Contains(t, fx.git.calls, "gh workflow run terraform-drift.yaml --ref "+defBranch)
	})

	t.Run("drift の判定が clean でなければ、記録を書いて errUnmet", func(t *testing.T) {
		t.Parallel()
		fx := newFixture(t)
		setArtifact(t, fx.api, driftID, 5, "drift-records-1", map[string]string{"d.json": driftJSON("admin-workload", treeSHA, "drift")})
		_, err := fx.c.record(recordDecl, "production", "v1.0.0")
		require.ErrorIs(t, err, errUnmet)
		rec, err := readRecord(filepath.Join(fx.c.dir, recordAsset))
		require.NoError(t, err)
		assert.False(t, rec.Met)
	})

	t.Run("単位の結果の artifact が無ければ errUnmet", func(t *testing.T) {
		t.Parallel()
		fx := newFixture(t)
		fx.api.set("/actions/runs/11/artifacts?per_page=100&name=units-tf-lint-1", `{"total_count":0,"artifacts":[]}`)
		_, err := fx.c.record(recordDecl, "production", "v1.0.0")
		require.ErrorIs(t, err, errUnmet)
	})

	t.Run("デプロイブランチの木が違えば、起動する前に止まる", func(t *testing.T) {
		t.Parallel()
		fx := newFixture(t)
		fx.git.outputs["git rev-parse --verify origin/develop^{tree}"] = otherTree + "\n"
		_, err := fx.c.record(recordDecl, "production", "v1.0.0")
		require.ErrorIs(t, err, errDeployTrees)
		assert.NotContains(t, strings.Join(fx.git.calls, "\n"), "gh workflow run")
	})

	t.Run("宣言を読めなければ、起動する前に止まる", func(t *testing.T) {
		t.Parallel()
		fx := newFixture(t)
		delete(fx.c.fsys.(fstest.MapFS), ".github/settings/release-checks.json")
		_, err := fx.c.record(recordDecl, "production", "v1.0.0")
		require.Error(t, err)
		assert.NotContains(t, strings.Join(fx.git.calls, "\n"), "gh workflow run")
	})

	t.Run("起動に失敗すれば止まる", func(t *testing.T) {
		t.Parallel()
		fx := newFixture(t)
		fx.git.failOn = "gh workflow run terraform-drift.yaml --ref " + defBranch
		_, err := fx.c.record(recordDecl, "production", "v1.0.0")
		require.ErrorIs(t, err, errFakeCommand)
	})
}

func Test_recorder_checkPermission(t *testing.T) {
	t.Parallel()

	for name, body := range map[string]string{
		"push が偽":         `{"permissions":{"push":false}}`,
		"permissions が無い": `{"default_branch":"x"}`,
	} {
		t.Run(name+"なら errPermission", func(t *testing.T) {
			t.Parallel()
			fx := newFixture(t)
			fx.api.set("", body)
			require.ErrorIs(t, fx.c.checkPermission(), errPermission)
		})
	}

	t.Run("リポジトリを読めなければ ErrAPI", func(t *testing.T) {
		t.Parallel()
		fx := newFixture(t)
		delete(fx.api.bodies, apiBase)
		require.ErrorIs(t, fx.c.checkPermission(), ghactions.ErrAPI)
	})
}

func Test_recorder_fix(t *testing.T) {
	t.Parallel()

	t.Run("HEAD と origin の基点の先頭が同じなら、その commit と木を返す", func(t *testing.T) {
		t.Parallel()
		fx := newFixture(t)
		sha, tree, err := fx.c.fix("production")
		require.NoError(t, err)
		assert.Equal(t, fakeSHA, sha)
		assert.Equal(t, treeSHA, tree)
	})

	t.Run("HEAD が origin の基点の先頭と違えば errBaseNotTip", func(t *testing.T) {
		t.Parallel()
		fx := newFixture(t)
		fx.git.outputs["git rev-parse --verify origin/production"] = otherTree + "\n"
		_, _, err := fx.c.fix("production")
		require.ErrorIs(t, err, errBaseNotTip)
	})
}

func Test_recorder_rev(t *testing.T) {
	t.Parallel()

	t.Run("完全な形でない出力は errBaseNotTip", func(t *testing.T) {
		t.Parallel()
		fx := newFixture(t)
		fx.git.outputs["git rev-parse --verify HEAD"] = "abc\n"
		_, err := fx.c.rev("HEAD")
		require.ErrorIs(t, err, errBaseNotTip)
	})

	t.Run("git が落ちればその誤り", func(t *testing.T) {
		t.Parallel()
		fx := newFixture(t)
		fx.git.failOn = "git rev-parse --verify HEAD"
		_, err := fx.c.rev("HEAD")
		require.ErrorIs(t, err, errFakeCommand)
	})
}

func Test_recorder_checkDeployTrees(t *testing.T) {
	t.Parallel()

	t.Run("すべてのデプロイブランチを取り直してから木を照らす", func(t *testing.T) {
		t.Parallel()
		fx := newFixture(t)
		require.NoError(t, fx.c.checkDeployTrees(recordDecl, treeSHA))
		assert.Equal(t, "git fetch origin production develop", fx.git.calls[0])
	})

	t.Run("違う木のブランチを名指して errDeployTrees", func(t *testing.T) {
		t.Parallel()
		fx := newFixture(t)
		fx.git.outputs["git rev-parse --verify origin/develop^{tree}"] = otherTree + "\n"
		err := fx.c.checkDeployTrees(recordDecl, treeSHA)
		require.ErrorIs(t, err, errDeployTrees)
		assert.Contains(t, err.Error(), "develop "+otherTree)
	})

	t.Run("取り直せなければ止まる", func(t *testing.T) {
		t.Parallel()
		fx := newFixture(t)
		fx.git.failOn = "git fetch origin production develop"
		require.ErrorIs(t, fx.c.checkDeployTrees(recordDecl, treeSHA), errFakeCommand)
	})
}

func Test_recorder_defaultBranch(t *testing.T) {
	t.Parallel()

	t.Run("既定のブランチが空なら ErrAPI", func(t *testing.T) {
		t.Parallel()
		fx := newFixture(t)
		fx.api.set("", `{"default_branch":""}`)
		_, err := fx.c.defaultBranch()
		require.ErrorIs(t, err, ghactions.ErrAPI)
	})
}

func Test_recorder_findRun(t *testing.T) {
	t.Parallel()

	since := func(fx *fixture) time.Time { return fx.now.Add(-clockSkew) }

	t.Run("run が現れるまで待つ", func(t *testing.T) {
		t.Parallel()
		fx := newFixture(t)
		fx.api.set(runsPath(verifyWorkflow, "production", since(fx)), runsJSON(), runsJSON(runJSON(verifyID, verifyWorkflow, "production", fakeSHA, "queued")))
		r, err := fx.c.findRun(verifyWorkflow, "production", fakeSHA, since(fx))
		require.NoError(t, err)
		assert.Equal(t, int64(verifyID), r.ID)
		assert.Equal(t, 1, fx.slept)
	})

	t.Run("固定した commit でない run を数えない", func(t *testing.T) {
		t.Parallel()
		fx := newFixture(t)
		fx.api.set(runsPath(verifyWorkflow, "production", since(fx)), runsJSON(runJSON(verifyID, verifyWorkflow, "production", otherTree, "queued")))
		_, err := fx.c.findRun(verifyWorkflow, "production", fakeSHA, since(fx))
		require.ErrorIs(t, err, errRunNotFound)
	})

	t.Run("上限まで現れなければ errRunNotFound", func(t *testing.T) {
		t.Parallel()
		fx := newFixture(t)
		fx.api.set(runsPath(verifyWorkflow, "production", since(fx)), runsJSON())
		_, err := fx.c.findRun(verifyWorkflow, "production", fakeSHA, since(fx))
		require.ErrorIs(t, err, errRunNotFound)
		assert.Equal(t, 5, fx.slept)
	})

	t.Run("2つ以上あれば errRunAmbig", func(t *testing.T) {
		t.Parallel()
		fx := newFixture(t)
		fx.api.set(runsPath(driftWorkflow, defBranch, since(fx)), runsJSON(
			runJSON(driftID, driftWorkflow, defBranch, fakeSHA, "queued"), runJSON(driftID+1, driftWorkflow, defBranch, fakeSHA, "queued")))
		_, err := fx.c.findRun(driftWorkflow, defBranch, "", since(fx))
		require.ErrorIs(t, err, errRunAmbig)
	})
}

func Test_recorder_waitRun(t *testing.T) {
	t.Parallel()

	t.Run("完了するまで待つ", func(t *testing.T) {
		t.Parallel()
		fx := newFixture(t)
		fx.api.set("/actions/runs/11", runJSON(verifyID, verifyWorkflow, "production", fakeSHA, "in_progress"), runJSON(verifyID, verifyWorkflow, "production", fakeSHA, "completed"))
		r, err := fx.c.waitRun(ghactions.Run{ID: verifyID})
		require.NoError(t, err)
		assert.Equal(t, "completed", r.Status)
	})

	t.Run("上限まで完了しなければ errRunTimeout", func(t *testing.T) {
		t.Parallel()
		fx := newFixture(t)
		fx.api.set("/actions/runs/11", runJSON(verifyID, verifyWorkflow, "production", fakeSHA, "in_progress"))
		_, err := fx.c.waitRun(ghactions.Run{ID: verifyID})
		require.ErrorIs(t, err, errRunTimeout)
	})

	t.Run("応答の id が違えば ErrAPI", func(t *testing.T) {
		t.Parallel()
		fx := newFixture(t)
		fx.api.set("/actions/runs/11", runJSON(99, verifyWorkflow, "production", fakeSHA, "completed"))
		_, err := fx.c.waitRun(ghactions.Run{ID: verifyID})
		require.ErrorIs(t, err, ghactions.ErrAPI)
	})
}

func Test_runRef(t *testing.T) {
	t.Parallel()

	t.Run("run の識別子と状態を写す", func(t *testing.T) {
		t.Parallel()
		got := runRef("w.yaml", ghactions.Run{ID: 1, RunAttempt: 2, Event: "e", HeadBranch: "b", HeadSHA: "s", Status: "completed"})
		assert.Equal(t, releaserecord.Run{Workflow: "w.yaml", ID: 1, Attempt: 2, Event: "e", Branch: "b", SHA: "s", Status: "completed"}, got)
	})
}

func Test_recorder_jobs(t *testing.T) {
	t.Parallel()

	run := ghactions.Run{ID: verifyID, RunAttempt: 1}
	path := "/actions/runs/11/attempts/1/jobs?per_page=100"

	t.Run("すべての頁を読み、完了していない job の結論を空にする", func(t *testing.T) {
		t.Parallel()
		fx := newFixture(t)
		fx.api.set(path, `{"total_count":2,"jobs":[{"name":"a","status":"completed","conclusion":"success","run_attempt":1}]}`)
		fx.api.next[apiBase+path] = apiBase + "/actions/runs/11/attempts/1/jobs?per_page=100&page=2"
		fx.api.set(path+"&page=2", `{"total_count":2,"jobs":[{"name":"b","status":"in_progress","conclusion":"","run_attempt":1}]}`)
		got, err := fx.c.jobs(run)
		require.NoError(t, err)
		assert.Equal(t, []releaserecord.Job{{Name: "a", Conclusion: "success"}, {Name: "b"}}, got)
	})

	for name, body := range map[string]string{
		"件数が total_count と合わない": `{"total_count":2,"jobs":[{"name":"a","status":"completed","conclusion":"success","run_attempt":1}]}`,
		"attempt が違う":           `{"total_count":1,"jobs":[{"name":"a","status":"completed","conclusion":"success","run_attempt":2}]}`,
		"名前が欠けている":              `{"total_count":1,"jobs":[{"name":"","status":"completed","conclusion":"success","run_attempt":1}]}`,
		"jobs が無い":              `{"total_count":0}`,
	} {
		t.Run(name+"なら ErrAPI", func(t *testing.T) {
			t.Parallel()
			fx := newFixture(t)
			fx.api.set(path, body)
			_, err := fx.c.jobs(run)
			require.ErrorIs(t, err, ghactions.ErrAPI)
		})
	}

	t.Run("次の頁が別の資源を指せば ErrAPI", func(t *testing.T) {
		t.Parallel()
		fx := newFixture(t)
		fx.api.set(path, `{"total_count":2,"jobs":[{"name":"a","status":"completed","conclusion":"success","run_attempt":1}]}`)
		fx.api.next[apiBase+path] = "https://evil.test/jobs"
		_, err := fx.c.jobs(run)
		require.ErrorIs(t, err, ghactions.ErrAPI)
	})
}

func Test_recorder_artifact(t *testing.T) {
	t.Parallel()

	run := ghactions.Run{ID: verifyID, RunAttempt: 1}
	list := "/actions/runs/11/artifacts?per_page=100&name=units-tf-lint-1"

	reasons := map[string]string{
		"無い":    `{"total_count":0,"artifacts":[]}`,
		"2件ある":  `{"total_count":2,"artifacts":[{"id":1,"name":"units-tf-lint-1","size_in_bytes":1},{"id":2,"name":"units-tf-lint-1","size_in_bytes":1}]}`,
		"期限切れ":  `{"total_count":1,"artifacts":[{"id":1,"name":"units-tf-lint-1","size_in_bytes":1,"expired":true}]}`,
		"名前が違う": `{"total_count":1,"artifacts":[{"id":1,"name":"units-tf-lint-2","size_in_bytes":1}]}`,
	}
	for name, body := range reasons {
		t.Run(name+"なら、誤りでなく未達の理由を返す", func(t *testing.T) {
			t.Parallel()
			fx := newFixture(t)
			fx.api.set(list, body)
			paths, reason, err := fx.c.artifact(run, "units-tf-lint")
			require.NoError(t, err)
			assert.Empty(t, paths)
			assert.NotEmpty(t, reason)
		})
	}

	for name, body := range map[string]string{
		"上限を超える":  `{"total_count":1,"artifacts":[{"id":1,"name":"units-tf-lint-1","size_in_bytes":99999999}]}`,
		"空":       `{"total_count":1,"artifacts":[{"id":1,"name":"units-tf-lint-1","size_in_bytes":0}]}`,
		"一覧の形が違う": `{"artifacts":[]}`,
	} {
		t.Run(name+"なら errArtifact", func(t *testing.T) {
			t.Parallel()
			fx := newFixture(t)
			fx.api.set(list, body)
			_, _, err := fx.c.artifact(run, "units-tf-lint")
			require.ErrorIs(t, err, errArtifact)
		})
	}

	t.Run("取り出したファイルのパスを返す", func(t *testing.T) {
		t.Parallel()
		fx := newFixture(t)
		paths, reason, err := fx.c.artifact(run, "units-tf-lint")
		require.NoError(t, err)
		assert.Empty(t, reason)
		assert.Equal(t, []string{filepath.Join(fx.c.dir, "artifacts", "units-tf-lint-1", "tf-lint.json")}, paths)
	})
}

func Test_extract(t *testing.T) {
	t.Parallel()

	t.Run("直下のファイルを書き、辞書順のパスを返す", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		got, err := extract([]byte(zipOf(t, map[string]string{"b.json": "b", "a.json": "a"})), dir)
		require.NoError(t, err)
		assert.Equal(t, []string{filepath.Join(dir, "a.json"), filepath.Join(dir, "b.json")}, got)
		body, err := os.ReadFile(filepath.Join(dir, "a.json"))
		require.NoError(t, err)
		assert.Equal(t, "a", string(body))
	})

	for name, files := range map[string]map[string]string{
		"下の階層のファイル": {"x/a.json": "a"},
		"親を指す名前":    {"../a.json": "a"},
	} {
		t.Run(name+"があれば errArtifact で、外へ書かない", func(t *testing.T) {
			t.Parallel()
			dir := filepath.Join(t.TempDir(), "out")
			_, err := extract([]byte(zipOf(t, files)), dir)
			require.ErrorIs(t, err, errArtifact)
			_, statErr := os.Stat(filepath.Join(filepath.Dir(dir), "a.json"))
			assert.ErrorIs(t, statErr, os.ErrNotExist)
		})
	}

	t.Run("zip でなければ errArtifact", func(t *testing.T) {
		t.Parallel()
		_, err := extract([]byte("not a zip"), t.TempDir())
		require.ErrorIs(t, err, errArtifact)
	})

	t.Run("ファイルが上限を超えれば errArtifact", func(t *testing.T) {
		t.Parallel()
		files := map[string]string{}
		for i := range entryCount + 1 {
			files[itoa(i)+".json"] = ""
		}
		_, err := extract([]byte(zipOf(t, files)), t.TempDir())
		require.ErrorIs(t, err, errArtifact)
	})
}

func Test_recorder_unitFiles(t *testing.T) {
	t.Parallel()

	run := ghactions.Run{ID: verifyID, RunAttempt: 1}

	t.Run("artifact が空なら理由を持つ1件を返す", func(t *testing.T) {
		t.Parallel()
		fx := newFixture(t)
		setArtifact(t, fx.api, verifyID, 2, "units-tf-lint-1", map[string]string{})
		got, err := fx.c.unitFiles(run, "units-tf-lint")
		require.NoError(t, err)
		require.Len(t, got, 1)
		assert.Contains(t, got[0].Err, "ファイルがありません")
	})

	t.Run("読めない結果は理由を持つ", func(t *testing.T) {
		t.Parallel()
		fx := newFixture(t)
		setArtifact(t, fx.api, verifyID, 2, "units-tf-lint-1", map[string]string{"tf-lint.json": `{"version":2,"units":[]}`})
		got, err := fx.c.unitFiles(run, "units-tf-lint")
		require.NoError(t, err)
		require.Len(t, got, 1)
		assert.Equal(t, "units-tf-lint/tf-lint.json", got[0].Source)
		assert.NotEmpty(t, got[0].Err)
	})
}

func Test_recorder_driftFiles(t *testing.T) {
	t.Parallel()

	run := ghactions.Run{ID: driftID, RunAttempt: 1}

	t.Run("artifact が無ければ理由を持つ1件を返す", func(t *testing.T) {
		t.Parallel()
		fx := newFixture(t)
		fx.api.set("/actions/runs/22/artifacts?per_page=100&name=drift-records-1", `{"total_count":0,"artifacts":[]}`)
		got, err := fx.c.driftFiles(run)
		require.NoError(t, err)
		require.Len(t, got, 1)
		assert.Contains(t, got[0].Err, "drift-records-1 がありません")
	})

	t.Run("読めない記録は理由を持つ", func(t *testing.T) {
		t.Parallel()
		fx := newFixture(t)
		setArtifact(t, fx.api, driftID, 5, "drift-records-1", map[string]string{"d.json": `{"version":1}`})
		got, err := fx.c.driftFiles(run)
		require.NoError(t, err)
		require.Len(t, got, 1)
		assert.NotEmpty(t, got[0].Err)
	})
}

func Test_recorder_write(t *testing.T) {
	t.Parallel()

	notes := fstest.MapFS{".github/release/v1.0.0.md": {Data: []byte("note\n")}}

	t.Run("達成なら記録と表と Release の本文を書いてパスを返す", func(t *testing.T) {
		t.Parallel()
		c := recorder{dir: t.TempDir(), fsys: notes}
		out, err := c.write(releaserecord.Record{Met: true, SHA: fakeSHA, Release: "v1.0.0"})
		require.NoError(t, err)
		assert.Equal(t, fakeSHA, out.SHA)
		assert.FileExists(t, out.Record)
		assert.FileExists(t, filepath.Join(c.dir, tableFile))
		assert.Equal(t, filepath.Join(c.dir, "notes.md"), out.Notes)
	})

	t.Run("達成でもノートを読めなければ止まる", func(t *testing.T) {
		t.Parallel()
		c := recorder{dir: t.TempDir(), fsys: fstest.MapFS{}}
		_, err := c.write(releaserecord.Record{Met: true, Release: "v1.0.0"})
		require.ErrorIs(t, err, os.ErrNotExist)
	})

	t.Run("未達なら記録と表を書いたうえで errUnmet", func(t *testing.T) {
		t.Parallel()
		c := recorder{dir: t.TempDir()}
		_, err := c.write(releaserecord.Record{Met: false})
		require.ErrorIs(t, err, errUnmet)
		assert.FileExists(t, filepath.Join(c.dir, recordAsset))
		assert.FileExists(t, filepath.Join(c.dir, tableFile))
		assert.NoFileExists(t, filepath.Join(c.dir, "notes.md"))
	})
}

func Test_recorder_writeNotes(t *testing.T) {
	t.Parallel()

	t.Run("ノートの末尾の改行を1つに揃え、空行を1つ置いて表を連ねる", func(t *testing.T) {
		t.Parallel()
		c := recorder{dir: t.TempDir(), fsys: fstest.MapFS{".github/release/v1.0.0.md": {Data: []byte("note\n\n\n")}}}
		p, err := c.writeNotes("v1.0.0", fakeTable)
		require.NoError(t, err)
		body, err := os.ReadFile(p)
		require.NoError(t, err)
		assert.Equal(t, "note\n\n"+fakeTable, string(body))
	})

	t.Run("ノートが無ければ書かずに止まる", func(t *testing.T) {
		t.Parallel()
		c := recorder{dir: t.TempDir(), fsys: fstest.MapFS{}}
		_, err := c.writeNotes("v1.0.0", fakeTable)
		require.ErrorIs(t, err, os.ErrNotExist)
		assert.NoFileExists(t, filepath.Join(c.dir, "notes.md"))
	})
}

//nolint:paralleltest // PATH を差し替えるため並列化不可
func Test_hostRecord(t *testing.T) {
	t.Run("gh の token を得られなければ REST に触れずに止まる", func(t *testing.T) {
		bin := t.TempDir()
		fakeexec.Write(t, filepath.Join(bin, "gh"), "#!/bin/sh\nexit 1\n", 0o700)
		t.Setenv("PATH", bin)
		_, err := hostRecord(recordDecl, "production", "v1.0.0")
		require.Error(t, err)
		assert.Contains(t, err.Error(), "gh auth token")
	})
}

func Test_readRecord(t *testing.T) {
	t.Parallel()

	t.Run("書いた記録を読み戻す", func(t *testing.T) {
		t.Parallel()
		p := filepath.Join(t.TempDir(), "r.json")
		rec := releaserecord.Record{Version: 1, Release: "v1.0.0", SHA: fakeSHA, Met: true, Problems: []string{}, Usecases: []releaserecord.Usecase{}}
		body, err := rec.Marshal()
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(p, body, 0o600))
		got, err := readRecord(p)
		require.NoError(t, err)
		assert.Equal(t, rec, got)
	})

	for name, body := range map[string]string{
		"未知のキー":    `{"met":true,"extra":1}`,
		"余分な値":     `{"met":true}{}`,
		"JSON でない": `nope`,
	} {
		t.Run(name+"なら errResumeRecord", func(t *testing.T) {
			t.Parallel()
			p := filepath.Join(t.TempDir(), "r.json")
			require.NoError(t, os.WriteFile(p, []byte(body), 0o600))
			_, err := readRecord(p)
			require.ErrorIs(t, err, errResumeRecord)
		})
	}

	t.Run("無ければ errResumeRecord", func(t *testing.T) {
		t.Parallel()
		_, err := readRecord(filepath.Join(t.TempDir(), "none.json"))
		require.ErrorIs(t, err, errResumeRecord)
	})
}
