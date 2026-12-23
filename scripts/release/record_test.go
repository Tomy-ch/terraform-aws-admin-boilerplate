package main

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"encoding/json"
	"io/fs"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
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
	verifyDispatch = "gh workflow run scheduled-verify.yaml --repo o/r --ref production"
	driftDispatch  = "gh workflow run terraform-drift.yaml --repo o/r --ref " + defBranch
	apiBase        = "https://api.test/repos/o/r"
	treeSHA        = "3333333333333333333333333333333333333333"
	otherTree      = "4444444444444444444444444444444444444444"
	defBranch      = "release/v1.0.0"
	verifyID       = 11
	driftID        = 22
	checksJSON     = `{"common_checks":["terraform-gates"],"other_checks":{},"common_packages":[],` +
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

func runJSON(id int64, workflow, branch, sha, status string) string {
	b, _ := json.Marshal(map[string]any{
		"id": id, "run_attempt": 1, "head_sha": sha, "head_branch": branch, "event": "workflow_dispatch",
		"path": ".github/workflows/" + workflow, "status": status, "conclusion": "success",
	})

	return string(b)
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
	fsys  fstest.MapFS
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
		verifyDispatch: "✓ Created workflow_dispatch event\n\nhttps://github.com/o/r/actions/runs/11\n",
		driftDispatch:  "https://github.com/O/R/actions/runs/22\n",
	}}
	a := fx.api
	a.set("", `{"permissions":{"push":true,"admin":true},"default_branch":"`+defBranch+`"}`)
	a.set("/actions/runs/11", runJSON(verifyID, verifyWorkflow, "production", fakeSHA, "completed"))
	a.set("/actions/runs/22", runJSON(driftID, driftWorkflow, defBranch, strings.Repeat("5", 40), "completed"))
	a.set("/actions/runs/11/attempts/1/jobs?per_page=100",
		`{"total_count":1,"jobs":[{"name":"call-terraform-gates / tf-lint","status":"completed","conclusion":"success","run_attempt":1,"run_id":11}]}`)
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

	fx.fsys = fstest.MapFS{
		".github/settings/release-checks.json":    {Data: []byte(checksJSON)},
		".github/workflows/scheduled-verify.yaml": {Data: []byte("jobs:\n  call-terraform-gates:\n    uses: ./.github/workflows/terraform-gates.yaml\n")},
		".github/workflows/terraform-gates.yaml":  {Data: []byte("jobs:\n  tf-lint:\n    runs-on: x\n")},
		".github/release/v1.0.0.md":               {Data: []byte("# v1.0.0\n\n")},
		"usecases/finops/main.tf":                 {Data: []byte("")},
		"usecases/finops/tests/unit.tftest.hcl":   {Data: []byte("")},
		"env/admin/main.tf":                       {Data: []byte(`module "finops" { source = "../../usecases/finops" }`)},
	}
	fx.c = recorder{
		api: ghactions.NewAPI(a, "https://api.test", "o/r"), run: fx.git.run, out: fx.git.output,
		now: func() time.Time { return fx.now }, sleep: func(d time.Duration) { fx.slept++; fx.now = fx.now.Add(d) },
		tree: func(sha, _ string) (fs.FS, error) {
			if sha != fakeSHA {
				return nil, errTree
			}
			return fx.fsys, nil
		},
		repo: "o/r", dir: filepath.Join(t.TempDir(), "v1.0.0"), poll: time.Minute, find: 5 * time.Minute, wait: 30 * time.Minute,
	}

	return fx
}

var recordDecl = branchdecl.Branches{
	Deploy: []branchdecl.DeployBranch{{Branch: "production", Env: "prd", ReleaseBase: true}, {Branch: "develop", Env: "dev"}},
}

func Test_recorder_record(t *testing.T) {
	t.Parallel()

	// 管理者でなければデフォルトブランチを切り替えられないので、約20〜30分の起動と待ちの前に止まる。
	t.Run("push はできても管理者でなければ、workflow を1つも起動せずに errPermission", func(t *testing.T) {
		t.Parallel()
		fx := newFixture(t)
		fx.api.set("", `{"permissions":{"push":true,"admin":false},"default_branch":"`+defBranch+`"}`)
		_, err := fx.c.record(recordDecl, "production", "v1.0.0")
		require.ErrorIs(t, err, errPermission)
		for _, c := range fx.git.calls {
			assert.False(t, strings.HasPrefix(c, "gh workflow run"), c)
		}
	})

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
		assert.Contains(t, fx.git.calls, "gh workflow run scheduled-verify.yaml --repo o/r --ref production")
		assert.Contains(t, fx.git.calls, "gh workflow run terraform-drift.yaml --repo o/r --ref "+defBranch)
		assert.Equal(t, "o/r", out.Repo)
		body, err := os.ReadFile(out.Record)
		require.NoError(t, err)
		assert.Equal(t, string(body), string(out.Body))
		notes, err := os.ReadFile(out.Notes)
		require.NoError(t, err)
		assert.True(t, strings.HasPrefix(string(notes), "# v1.0.0\n\n## Release の記録（達成）"))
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
		delete(fx.fsys, ".github/settings/release-checks.json")
		_, err := fx.c.record(recordDecl, "production", "v1.0.0")
		require.ErrorIs(t, err, fs.ErrNotExist)
		assert.NotContains(t, strings.Join(fx.git.calls, "\n"), "gh workflow run")
	})

	t.Run("起動した run が別の ref のものなら errRunAmbig", func(t *testing.T) {
		t.Parallel()
		fx := newFixture(t)
		fx.api.set("/actions/runs/11", runJSON(verifyID, verifyWorkflow, "develop", fakeSHA, "completed"))
		_, err := fx.c.record(recordDecl, "production", "v1.0.0")
		require.ErrorIs(t, err, errRunAmbig)
	})

	t.Run("記録を書くディレクトリがリンクなら、起動する前に止まる", func(t *testing.T) {
		t.Parallel()
		fx := newFixture(t)
		target := t.TempDir()
		require.NoError(t, os.Symlink(target, fx.c.dir))
		_, err := fx.c.record(recordDecl, "production", "v1.0.0")
		require.ErrorIs(t, err, errArtifact)
		assert.NotContains(t, strings.Join(fx.git.calls, "\n"), "gh workflow run")
	})

	t.Run("固定した commit の木を取り出せなければ、起動する前に止まる", func(t *testing.T) {
		t.Parallel()
		fx := newFixture(t)
		fx.git.outputs["git rev-parse --verify HEAD"] = strings.Repeat("6", 40) + "\n"
		fx.git.outputs["git rev-parse --verify origin/production"] = strings.Repeat("6", 40) + "\n"
		_, err := fx.c.record(recordDecl, "production", "v1.0.0")
		require.ErrorIs(t, err, errTree)
		assert.NotContains(t, strings.Join(fx.git.calls, "\n"), "gh workflow run")
	})

	t.Run("固定した commit にノートが無ければ、起動する前に止まる", func(t *testing.T) {
		t.Parallel()
		fx := newFixture(t)
		delete(fx.fsys, ".github/release/v1.0.0.md")
		_, err := fx.c.record(recordDecl, "production", "v1.0.0")
		require.ErrorIs(t, err, fs.ErrNotExist)
		assert.NotContains(t, strings.Join(fx.git.calls, "\n"), "gh workflow run")
	})

	t.Run("起動に失敗すれば止まる", func(t *testing.T) {
		t.Parallel()
		fx := newFixture(t)
		fx.git.failOn = driftDispatch
		_, err := fx.c.record(recordDecl, "production", "v1.0.0")
		require.ErrorIs(t, err, errFakeCommand)
	})
}

func Test_recorder_checkPermission(t *testing.T) {
	t.Parallel()

	for name, body := range map[string]string{
		"push が偽":         `{"permissions":{"push":false,"admin":true}}`,
		"admin が偽":        `{"permissions":{"push":true,"admin":false}}`,
		"admin が無い":       `{"permissions":{"push":true}}`,
		"permissions が無い": `{"default_branch":"x"}`,
	} {
		t.Run(name+"なら errPermission", func(t *testing.T) {
			t.Parallel()
			fx := newFixture(t)
			fx.api.set("", body)
			require.ErrorIs(t, fx.c.checkPermission(), errPermission)
		})
	}

	t.Run("push と admin がともに真なら通す", func(t *testing.T) {
		t.Parallel()
		fx := newFixture(t)
		require.NoError(t, fx.c.checkPermission())
	})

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

func Test_recorder_dispatch(t *testing.T) {
	t.Parallel()

	t.Run("gh が返した run の URL から id を読む", func(t *testing.T) {
		t.Parallel()
		fx := newFixture(t)
		id, err := fx.c.dispatch(verifyWorkflow, "production")
		require.NoError(t, err)
		assert.Equal(t, int64(verifyID), id)
	})

	for name, out := range map[string]string{
		"run の URL が無い":      "✓ Created workflow_dispatch event\n",
		"run の URL が2つある":    "https://github.com/o/r/actions/runs/1 https://github.com/o/r/actions/runs/2",
		"別のリポジトリの run の URL": "https://github.com/fork/r/actions/runs/11",
		"run の URL の後ろに字がある": "https://github.com/o/r/actions/runs/11x",
		"run の URL の前に字がある":  "xhttps://github.com/o/r/actions/runs/11",
	} {
		t.Run(name+"なら errRunNotFound", func(t *testing.T) {
			t.Parallel()
			fx := newFixture(t)
			fx.git.outputs[verifyDispatch] = out
			_, err := fx.c.dispatch(verifyWorkflow, "production")
			require.ErrorIs(t, err, errRunNotFound)
		})
	}

	t.Run("起動に失敗すればその誤り", func(t *testing.T) {
		t.Parallel()
		fx := newFixture(t)
		fx.git.failOn = verifyDispatch
		_, err := fx.c.dispatch(verifyWorkflow, "production")
		require.ErrorIs(t, err, errFakeCommand)
	})
}

func Test_recorder_findRun(t *testing.T) {
	t.Parallel()

	t.Run("run が読めるようになるまで待つ", func(t *testing.T) {
		t.Parallel()
		fx := newFixture(t)
		delete(fx.api.bodies, apiBase+"/actions/runs/11")
		fx.c.sleep = func(d time.Duration) {
			fx.slept++
			fx.now = fx.now.Add(d)
			fx.api.set("/actions/runs/11", runJSON(verifyID, verifyWorkflow, "production", fakeSHA, "queued"))
		}
		r, err := fx.c.findRun(verifyWorkflow, verifyID, "production", fakeSHA)
		require.NoError(t, err)
		assert.Equal(t, int64(verifyID), r.ID)
		assert.Equal(t, 1, fx.slept)
	})

	t.Run("上限まで読めなければ errRunNotFound", func(t *testing.T) {
		t.Parallel()
		fx := newFixture(t)
		delete(fx.api.bodies, apiBase+"/actions/runs/11")
		_, err := fx.c.findRun(verifyWorkflow, verifyID, "production", fakeSHA)
		require.ErrorIs(t, err, errRunNotFound)
		assert.Equal(t, 5, fx.slept)
	})

	mismatch := map[string]string{
		"workflow が違う": runJSON(verifyID, driftWorkflow, "production", fakeSHA, "queued"),
		"ref が違う":      runJSON(verifyID, verifyWorkflow, "develop", fakeSHA, "queued"),
		"commit が違う":   runJSON(verifyID, verifyWorkflow, "production", otherTree, "queued"),
		"id が違う":       runJSON(12, verifyWorkflow, "production", fakeSHA, "queued"),
	}
	for name, body := range mismatch {
		t.Run(name+"なら errRunAmbig", func(t *testing.T) {
			t.Parallel()
			fx := newFixture(t)
			fx.api.set("/actions/runs/11", body)
			_, err := fx.c.findRun(verifyWorkflow, verifyID, "production", fakeSHA)
			require.ErrorIs(t, err, errRunAmbig)
		})
	}

	t.Run("定期の起動の run なら errRunAmbig", func(t *testing.T) {
		t.Parallel()
		fx := newFixture(t)
		fx.api.set("/actions/runs/11", strings.Replace(runJSON(verifyID, verifyWorkflow, "production", fakeSHA, "queued"), "workflow_dispatch", "schedule", 1))
		_, err := fx.c.findRun(verifyWorkflow, verifyID, "production", fakeSHA)
		require.ErrorIs(t, err, errRunAmbig)
	})

	t.Run("sha が空なら commit を照らさない", func(t *testing.T) {
		t.Parallel()
		fx := newFixture(t)
		_, err := fx.c.findRun(driftWorkflow, driftID, defBranch, "")
		require.NoError(t, err)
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
		fx.api.set(path, `{"total_count":2,"jobs":[{"name":"a","status":"completed","conclusion":"success","run_attempt":1,"run_id":11}]}`)
		fx.api.next[apiBase+path] = apiBase + "/actions/runs/11/attempts/1/jobs?per_page=100&page=2"
		fx.api.set(path+"&page=2", `{"total_count":2,"jobs":[{"name":"b","status":"in_progress","conclusion":"success","run_attempt":1,"run_id":11}]}`)
		got, err := fx.c.jobs(run)
		require.NoError(t, err)
		assert.Equal(t, []releaserecord.Job{{Name: "a", Conclusion: "success"}, {Name: "b"}}, got)
	})

	for name, body := range map[string]string{
		"件数が total_count と合わない": `{"total_count":2,"jobs":[{"name":"a","status":"completed","conclusion":"success","run_attempt":1,"run_id":11}]}`,
		"run が違う":               `{"total_count":1,"jobs":[{"name":"a","status":"completed","conclusion":"success","run_attempt":1,"run_id":12}]}`,
		"attempt が違う":           `{"total_count":1,"jobs":[{"name":"a","status":"completed","conclusion":"success","run_attempt":2,"run_id":11}]}`,
		"名前が欠けている":              `{"total_count":1,"jobs":[{"name":"","status":"completed","conclusion":"success","run_attempt":1,"run_id":11}]}`,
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

	t.Run("頁の間で total_count が変われば ErrAPI", func(t *testing.T) {
		t.Parallel()
		fx := newFixture(t)
		fx.api.set(path, `{"total_count":1,"jobs":[{"name":"a","status":"completed","conclusion":"success","run_attempt":1,"run_id":11}]}`)
		fx.api.next[apiBase+path] = apiBase + path + "&page=2"
		fx.api.set(path+"&page=2", `{"total_count":2,"jobs":[{"name":"b","status":"completed","conclusion":"success","run_attempt":1,"run_id":11}]}`)
		_, err := fx.c.jobs(run)
		require.ErrorIs(t, err, ghactions.ErrAPI)
	})

	t.Run("次の頁を読めなければ、読めた頁で済ませずに ErrAPI", func(t *testing.T) {
		t.Parallel()
		fx := newFixture(t)
		fx.api.set(path, `{"total_count":2,"jobs":[{"name":"a","status":"completed","conclusion":"success","run_attempt":1,"run_id":11}]}`)
		fx.api.next[apiBase+path] = apiBase + path + "&page=2"
		_, err := fx.c.jobs(run)
		require.ErrorIs(t, err, ghactions.ErrAPI)
	})

	t.Run("次の頁が別の資源を指せば ErrAPI", func(t *testing.T) {
		t.Parallel()
		fx := newFixture(t)
		fx.api.set(path, `{"total_count":2,"jobs":[{"name":"a","status":"completed","conclusion":"success","run_attempt":1,"run_id":11}]}`)
		fx.api.next[apiBase+path] = "https://evil.test/jobs"
		fx.api.bodies["https://evil.test/jobs"] = []string{`{"total_count":2,"jobs":[{"name":"b","status":"completed","conclusion":"success","run_attempt":1,"run_id":11}]}`}
		_, err := fx.c.jobs(run)
		require.ErrorIs(t, err, ghactions.ErrAPI)
		assert.Zero(t, fx.api.hits["https://evil.test/jobs"], "使えない次の頁を読まない")
	})

	t.Run("次の頁が同じリポジトリの別の run を指せば ErrAPI", func(t *testing.T) {
		t.Parallel()
		fx := newFixture(t)
		fx.api.set(path, `{"total_count":2,"jobs":[{"name":"a","status":"completed","conclusion":"success","run_attempt":1,"run_id":11}]}`)
		other := apiBase + "/actions/runs/12/attempts/1/jobs?per_page=100&page=2"
		fx.api.next[apiBase+path] = other
		fx.api.bodies[other] = []string{`{"total_count":2,"jobs":[{"name":"b","status":"completed","conclusion":"success","run_attempt":1,"run_id":11}]}`}
		_, err := fx.c.jobs(run)
		require.ErrorIs(t, err, ghactions.ErrAPI)
		assert.Zero(t, fx.api.hits[other], "使えない次の頁を読まない")
	})
}

func Test_recorder_artifact(t *testing.T) {
	t.Parallel()

	run := ghactions.Run{ID: verifyID, RunAttempt: 1}
	list := "/actions/runs/11/artifacts?per_page=100&name=units-tf-lint-1"

	reasons := map[string]struct{ body, reason string }{
		"無い":    {`{"total_count":0,"artifacts":[]}`, "artifact units-tf-lint-1 がありません"},
		"2件ある":  {`{"total_count":2,"artifacts":[{"id":1,"name":"units-tf-lint-1","size_in_bytes":1},{"id":2,"name":"units-tf-lint-1","size_in_bytes":1}]}`, "artifact units-tf-lint-1 が 2 件あります"},
		"期限切れ":  {`{"total_count":1,"artifacts":[{"id":1,"name":"units-tf-lint-1","size_in_bytes":1,"expired":true}]}`, "artifact units-tf-lint-1 は期限切れです"},
		"名前が違う": {`{"total_count":1,"artifacts":[{"id":1,"name":"units-tf-lint-2","size_in_bytes":1}]}`, "artifact units-tf-lint-1 がありません"},
	}
	for name, c := range reasons {
		t.Run(name+"なら、誤りでなく未達の理由を返す", func(t *testing.T) {
			t.Parallel()
			fx := newFixture(t)
			fx.api.set(list, c.body)
			paths, reason, err := fx.c.artifact(run, "units-tf-lint", t.TempDir())
			require.NoError(t, err)
			assert.Empty(t, paths)
			assert.Equal(t, c.reason, reason)
		})
	}

	for name, body := range map[string]string{
		"上限を超える":                `{"total_count":1,"artifacts":[{"id":1,"name":"units-tf-lint-1","size_in_bytes":99999999}]}`,
		"空":                     `{"total_count":1,"artifacts":[{"id":1,"name":"units-tf-lint-1","size_in_bytes":0}]}`,
		"一覧の形が違う":               `{"artifacts":[]}`,
		"件数が total_count と合わない": `{"total_count":2,"artifacts":[{"id":1,"name":"units-tf-lint-1","size_in_bytes":10}]}`,
	} {
		t.Run(name+"なら errArtifact", func(t *testing.T) {
			t.Parallel()
			fx := newFixture(t)
			fx.api.set(list, body)
			_, _, err := fx.c.artifact(run, "units-tf-lint", t.TempDir())
			require.ErrorIs(t, err, errArtifact)
		})
	}

	t.Run("取り出したファイルのパスを返す", func(t *testing.T) {
		t.Parallel()
		fx := newFixture(t)
		work := t.TempDir()
		paths, reason, err := fx.c.artifact(run, "units-tf-lint", work)
		require.NoError(t, err)
		assert.Empty(t, reason)
		assert.Equal(t, []string{filepath.Join(work, "units-tf-lint-1", "tf-lint.json")}, paths)
	})
}

func Test_extract(t *testing.T) {
	t.Parallel()

	t.Run("直下のファイルを書き、辞書順のパスを返す", func(t *testing.T) {
		t.Parallel()
		dir := filepath.Join(t.TempDir(), "out")
		var buf bytes.Buffer
		zw := zip.NewWriter(&buf)
		for _, name := range []string{"b.json", "a.json"} {
			w, err := zw.Create(name)
			require.NoError(t, err)
			_, err = w.Write([]byte(strings.TrimSuffix(name, ".json")))
			require.NoError(t, err)
		}
		require.NoError(t, zw.Close())
		got, err := extract(buf.Bytes(), dir)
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

	t.Run("同じ名前のファイルが2つあれば errArtifact", func(t *testing.T) {
		t.Parallel()
		var buf bytes.Buffer
		zw := zip.NewWriter(&buf)
		for _, body := range []string{"failure", "success"} {
			w, err := zw.Create("a.json")
			require.NoError(t, err)
			_, err = w.Write([]byte(body))
			require.NoError(t, err)
		}
		require.NoError(t, zw.Close())
		_, err := extract(buf.Bytes(), filepath.Join(t.TempDir(), "out"))
		require.ErrorIs(t, err, errArtifact)
	})

	t.Run("開ける zip の中に読めないファイルがあれば errArtifact", func(t *testing.T) {
		t.Parallel()
		var buf bytes.Buffer
		zw := zip.NewWriter(&buf)
		for _, name := range []string{"good.json", "bad.json"} {
			w, err := zw.Create(name)
			require.NoError(t, err)
			_, err = w.Write([]byte("content-" + name))
			require.NoError(t, err)
		}
		require.NoError(t, zw.Close())
		raw := buf.Bytes()
		// bad.json の中身の1バイトを変え、CRC を合わなくする。zip は開けるが、そのファイルは読めない。
		i := bytes.Index(raw, []byte("content-bad.json"))
		require.Positive(t, i)
		raw[i] ^= 0xff
		_, err := extract(raw, filepath.Join(t.TempDir(), "out"))
		require.ErrorIs(t, err, errArtifact)
	})

	t.Run("書く先のディレクトリが既に在れば errArtifact", func(t *testing.T) {
		t.Parallel()
		_, err := extract([]byte(zipOf(t, map[string]string{"a.json": "a"})), t.TempDir())
		require.ErrorIs(t, err, errArtifact)
	})

	t.Run("zip でなければ errArtifact", func(t *testing.T) {
		t.Parallel()
		_, err := extract([]byte("not a zip"), filepath.Join(t.TempDir(), "out"))
		require.ErrorIs(t, err, errArtifact)
	})

	t.Run("ファイルが上限を超えれば errArtifact", func(t *testing.T) {
		t.Parallel()
		files := map[string]string{}
		for i := range entryCount + 1 {
			files[itoa(i)+".json"] = ""
		}
		_, err := extract([]byte(zipOf(t, files)), filepath.Join(t.TempDir(), "out"))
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
		got, err := fx.c.unitFiles(run, "units-tf-lint", t.TempDir())
		require.NoError(t, err)
		require.Len(t, got, 1)
		assert.Contains(t, got[0].Err, "ファイルがありません")
	})

	t.Run("読めない結果は理由を持つ", func(t *testing.T) {
		t.Parallel()
		fx := newFixture(t)
		setArtifact(t, fx.api, verifyID, 2, "units-tf-lint-1", map[string]string{"tf-lint.json": `{"version":2,"units":[]}`})
		got, err := fx.c.unitFiles(run, "units-tf-lint", t.TempDir())
		require.NoError(t, err)
		require.Len(t, got, 1)
		assert.Equal(t, "units-tf-lint/tf-lint.json", got[0].Source)
		assert.Contains(t, got[0].Err, "版 2 を読めません")
	})
}

func Test_recorder_driftFiles(t *testing.T) {
	t.Parallel()

	run := ghactions.Run{ID: driftID, RunAttempt: 1}

	t.Run("artifact が無ければ理由を持つ1件を返す", func(t *testing.T) {
		t.Parallel()
		fx := newFixture(t)
		fx.api.set("/actions/runs/22/artifacts?per_page=100&name=drift-records-1", `{"total_count":0,"artifacts":[]}`)
		got, err := fx.c.driftFiles(run, t.TempDir())
		require.NoError(t, err)
		require.Len(t, got, 1)
		assert.Contains(t, got[0].Err, "drift-records-1 がありません")
	})

	t.Run("読めない記録は理由を持つ", func(t *testing.T) {
		t.Parallel()
		fx := newFixture(t)
		setArtifact(t, fx.api, driftID, 5, "drift-records-1", map[string]string{"d.json": `{"version":1}`})
		got, err := fx.c.driftFiles(run, t.TempDir())
		require.NoError(t, err)
		require.Len(t, got, 1)
		assert.Equal(t, "drift-records/d.json", got[0].Source)
		assert.Contains(t, got[0].Err, "state")
	})
}

func Test_recorder_write(t *testing.T) {
	t.Parallel()

	t.Run("達成なら記録と表と Release の本文を書き、記録の JSON を返す", func(t *testing.T) {
		t.Parallel()
		c := recorder{dir: t.TempDir()}
		rec := releaserecord.Record{Met: true, SHA: fakeSHA, Release: "v1.0.0", Usecases: []releaserecord.Usecase{{
			Name: "finops", Met: true,
			Rows: []releaserecord.Row{{Check: "tf-lint", Unit: "u", Status: releaserecord.Met}, {Check: "drift", Unit: "env/prd", Status: releaserecord.Met}},
		}}}
		out, err := c.write(rec, "note\n")
		require.NoError(t, err)
		assert.Equal(t, fakeSHA, out.SHA)
		want, err := rec.Marshal()
		require.NoError(t, err)
		assert.Equal(t, want, out.Body)
		assert.FileExists(t, out.Record)
		table, err := os.ReadFile(filepath.Join(c.dir, tableFile))
		require.NoError(t, err)
		assert.Equal(t, rec.Table(), string(table))
		notes, err := os.ReadFile(out.Notes)
		require.NoError(t, err)
		assert.Equal(t, "note\n\n"+rec.Table(), string(notes))
		assert.Contains(t, string(notes), "| finops | tf-lint | 1/1 | 達成 |")
		assert.Contains(t, string(notes), "| finops | drift | 1/1 | 達成 |")
	})

	t.Run("未達なら記録と表を書いたうえで errUnmet で、本文を書かない", func(t *testing.T) {
		t.Parallel()
		c := recorder{dir: t.TempDir()}
		_, err := c.write(releaserecord.Record{Met: false}, "note\n")
		require.ErrorIs(t, err, errUnmet)
		assert.FileExists(t, filepath.Join(c.dir, recordAsset))
		assert.FileExists(t, filepath.Join(c.dir, tableFile))
		assert.NoFileExists(t, filepath.Join(c.dir, "notes.md"))
	})
}

func Test_writeNotes(t *testing.T) {
	t.Parallel()

	t.Run("ノートの末尾の改行を1つに揃え、空行を1つ置いて表を連ねる", func(t *testing.T) {
		t.Parallel()
		p, err := writeNotes(t.TempDir(), "note\n\n\n", fakeTable)
		require.NoError(t, err)
		body, err := os.ReadFile(p)
		require.NoError(t, err)
		assert.Equal(t, "note\n\n"+fakeTable, string(body))
	})

	t.Run("書けなければその誤り", func(t *testing.T) {
		t.Parallel()
		_, err := writeNotes(filepath.Join(t.TempDir(), "none"), "note", fakeTable)
		require.ErrorIs(t, err, os.ErrNotExist)
	})
}

func Test_writeNew(t *testing.T) {
	t.Parallel()

	open := func(t *testing.T, dir string) *os.Root {
		t.Helper()
		root, err := os.OpenRoot(dir)
		require.NoError(t, err)
		t.Cleanup(func() { _ = root.Close() })
		return root
	}

	t.Run("新しいファイルに書く", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		require.NoError(t, writeNew(open(t, dir), "a", []byte("x")))
		body, err := os.ReadFile(filepath.Join(dir, "a"))
		require.NoError(t, err)
		assert.Equal(t, "x", string(body))
	})

	t.Run("既に在るリンクを辿って書かない", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		target := filepath.Join(dir, "target")
		require.NoError(t, os.WriteFile(target, []byte("keep"), 0o600))
		require.NoError(t, os.Symlink(target, filepath.Join(dir, "link")))
		require.ErrorIs(t, writeNew(open(t, dir), "link", []byte("x")), errArtifact)
		body, err := os.ReadFile(target)
		require.NoError(t, err)
		assert.Equal(t, "keep", string(body))
	})
}

func Test_lock(t *testing.T) {
	t.Parallel()

	t.Run("同じ版の2つ目は errLocked で、解けば取り直せる", func(t *testing.T) {
		t.Parallel()
		dir := filepath.Join(t.TempDir(), "v1.0.0")
		unlock, err := lock(dir)
		require.NoError(t, err)
		_, err = lock(dir)
		require.ErrorIs(t, err, errLocked)
		unlock()
		unlock2, err := lock(dir)
		require.NoError(t, err)
		unlock2()
	})

	t.Run("親がリンクなら、リンクの先に版のディレクトリを作らずに errArtifact", func(t *testing.T) {
		t.Parallel()
		target := t.TempDir()
		parent := filepath.Join(t.TempDir(), "release")
		require.NoError(t, os.Symlink(target, parent))
		_, err := lock(filepath.Join(parent, "v1.0.0"))
		require.ErrorIs(t, err, errArtifact)
		assert.NoDirExists(t, filepath.Join(target, "v1.0.0"))
	})

	t.Run("版のディレクトリがリンクなら errArtifact で、ロックを作らない", func(t *testing.T) {
		t.Parallel()
		dir := filepath.Join(t.TempDir(), "v1.0.0")
		require.NoError(t, os.Symlink(t.TempDir(), dir))
		_, err := lock(dir)
		require.ErrorIs(t, err, errArtifact)
		assert.NoFileExists(t, dir+".lock")
	})
}

func Test_samePage(t *testing.T) {
	t.Parallel()

	cases := map[string]bool{
		"https://x/a?b=1&page=2":        true,
		"https://x/a?page=3&b=1":        true,
		"https://x/a?b=1&page=":         false,
		"https://x/a?b=1&page=1":        false,
		"https://x/a?b=1&page=2&page=3": false,
		"https://x/a?b=1&page=2&z=1":    false,
		"https://x/a?b=2&page=2":        false,
		"https://y/a?b=1&page=2":        false,
		"https://x/other?b=1&page=2":    false,
		"https://x/a?b=1&page=2&z=%ZZ":  false,
	}
	for u, want := range cases {
		t.Run(u+" を見る", func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, want, samePage(u, "https://x/a?b=1"))
		})
	}
}

func Test_resolveRepo(t *testing.T) {
	t.Parallel()

	out := func(fetch, push, gh string) func(string, ...string) (string, error) {
		return func(name string, args ...string) (string, error) {
			switch {
			case name == "gh":
				return gh, nil
			case slices.Contains(args, "--push"):
				return push, nil
			default:
				return fetch, nil
			}
		}
	}

	for _, remote := range []string{"git@github.com:o/r.git\n", "https://github.com/o/r\n", "ssh://git@github.com/O/R.git"} {
		t.Run(strings.TrimSpace(remote)+" と gh の o/r は同じ", func(t *testing.T) {
			t.Parallel()
			got, err := resolveRepo(out(remote, remote, "o/r\n"))
			require.NoError(t, err)
			assert.Equal(t, "o/r", got)
		})
	}

	cases := map[string]func(string, ...string) (string, error){
		"gh の対象が違う":           out("git@github.com:o/r.git", "git@github.com:o/r.git", "fork/r"),
		"push の URL が違う":      out("git@github.com:o/r.git", "git@github.com:fork/r.git", "o/r"),
		"push の URL の1つが違う":   out("git@github.com:o/r.git", "git@github.com:o/r.git\ngit@github.com:fork/r.git", "o/r"),
		"origin が GitHub でない": out("/tmp/repo", "/tmp/repo", "o/r"),
		"push の URL が返らない":    out("git@github.com:o/r.git", "", "o/r"),
	}
	for name, f := range cases {
		t.Run(name+"なら errRepo", func(t *testing.T) {
			t.Parallel()
			_, err := resolveRepo(f)
			require.ErrorIs(t, err, errRepo)
		})
	}

	t.Run("gh を読めなければその誤り", func(t *testing.T) {
		t.Parallel()
		_, err := resolveRepo(func(string, ...string) (string, error) { return "", errFakeCommand })
		require.ErrorIs(t, err, errFakeCommand)
	})
}

func tarOf(t *testing.T, entries []*tar.Header, bodies map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	for _, h := range entries {
		body := bodies[h.Name]
		h.Size = int64(len(body))
		require.NoError(t, tw.WriteHeader(h))
		_, err := tw.Write([]byte(body))
		require.NoError(t, err)
	}
	require.NoError(t, tw.Close())
	return buf.Bytes()
}

func Test_untar(t *testing.T) {
	t.Parallel()

	t.Run("ファイルとディレクトリを書いて blob の名前を返し、リンクを書かない", func(t *testing.T) {
		t.Parallel()
		dir := filepath.Join(t.TempDir(), "tree")
		raw := tarOf(t, []*tar.Header{
			{Name: "a/", Typeflag: tar.TypeDir, Mode: 0o755},
			{Name: "a/b.tf", Typeflag: tar.TypeReg, Mode: 0o644},
			{Name: "l", Typeflag: tar.TypeSymlink, Linkname: "/etc/passwd"},
		}, map[string]string{"a/b.tf": "x"})
		got, err := untar(bytes.NewReader(raw), dir)
		require.NoError(t, err)
		assert.Equal(t, map[string]string{"a/b.tf": blobName([]byte("x"))}, got)
		body, err := os.ReadFile(filepath.Join(dir, "a", "b.tf"))
		require.NoError(t, err)
		assert.Equal(t, "x", string(body))
		_, err = os.Lstat(filepath.Join(dir, "l"))
		assert.ErrorIs(t, err, os.ErrNotExist)
	})

	t.Run("木の外を指す名前は errTree", func(t *testing.T) {
		t.Parallel()
		dir := filepath.Join(t.TempDir(), "tree")
		raw := tarOf(t, []*tar.Header{{Name: "../x", Typeflag: tar.TypeReg, Mode: 0o644}}, map[string]string{"../x": "x"})
		_, err := untar(bytes.NewReader(raw), dir)
		require.ErrorIs(t, err, errTree)
		assert.NoFileExists(t, filepath.Join(filepath.Dir(dir), "x"))
	})

	t.Run("同じ path が2つあれば errTree", func(t *testing.T) {
		t.Parallel()
		raw := tarOf(t, []*tar.Header{{Name: "a", Typeflag: tar.TypeReg, Mode: 0o644}, {Name: "a", Typeflag: tar.TypeReg, Mode: 0o644}}, map[string]string{"a": "x"})
		_, err := untar(bytes.NewReader(raw), filepath.Join(t.TempDir(), "tree"))
		require.ErrorIs(t, err, errTree)
	})

	t.Run("書く先が既に在れば errTree", func(t *testing.T) {
		t.Parallel()
		_, err := untar(bytes.NewReader(tarOf(t, nil, nil)), t.TempDir())
		require.ErrorIs(t, err, errTree)
	})

	t.Run("tar でなければ errTree", func(t *testing.T) {
		t.Parallel()
		_, err := untar(strings.NewReader("not a tar, padded to look like a header block"+strings.Repeat("x", 600)), filepath.Join(t.TempDir(), "tree"))
		require.ErrorIs(t, err, errTree)
	})
}

func Test_treeBlobs(t *testing.T) {
	t.Parallel()

	t.Run("通常のファイルだけを数え、リンクと submodule を数えない", func(t *testing.T) {
		t.Parallel()
		listing := "100644 blob aaa\ta.tf\x00100755 blob bbb\tbin/x\x00120000 blob ccc\tlink\x00160000 commit ddd\tsub\x00"
		got, err := treeBlobs(listing)
		require.NoError(t, err)
		assert.Equal(t, map[string]string{"a.tf": "aaa", "bin/x": "bbb"}, got)
	})

	t.Run("読めない行は errTree", func(t *testing.T) {
		t.Parallel()
		_, err := treeBlobs("100644 blob\x00")
		require.ErrorIs(t, err, errTree)
	})

	t.Run("通常のファイルが0件なら errTree", func(t *testing.T) {
		t.Parallel()
		_, err := treeBlobs("")
		require.ErrorIs(t, err, errTree)
	})
}

func Test_sameBlobs(t *testing.T) {
	t.Parallel()

	want := map[string]string{"a": "1", "b": "2"}
	cases := map[string]map[string]string{
		"欠けている": {"a": "1"},
		"中身が違う": {"a": "1", "b": "3"},
		"木に無い":  {"a": "1", "b": "2", "c": "3"},
	}
	for name, got := range cases {
		t.Run(name+"なら errTree", func(t *testing.T) {
			t.Parallel()
			require.ErrorIs(t, sameBlobs(want, got), errTree)
		})
	}

	t.Run("過不足なく同じなら成功", func(t *testing.T) {
		t.Parallel()
		require.NoError(t, sameBlobs(want, map[string]string{"a": "1", "b": "2"}))
	})
}

func Test_blobName(t *testing.T) {
	t.Parallel()

	t.Run("git の blob の名前と同じ", func(t *testing.T) {
		t.Parallel()
		// `printf 'x' | git hash-object --stdin` の値。
		assert.Equal(t, "c1b0730e0133447badcfd47fd144e254807b06e1", blobName([]byte("x")))
		assert.Equal(t, "e69de29bb2d1d6434b8b29ae775ad8c2e48c5391", blobName(nil))
	})
}

func Test_realDir(t *testing.T) {
	t.Parallel()

	t.Run("リンクでないディレクトリなら成功", func(t *testing.T) {
		t.Parallel()
		require.NoError(t, realDir(t.TempDir()))
	})

	t.Run("リンクなら errArtifact", func(t *testing.T) {
		t.Parallel()
		link := filepath.Join(t.TempDir(), "link")
		require.NoError(t, os.Symlink(t.TempDir(), link))
		require.ErrorIs(t, realDir(link), errArtifact)
	})

	t.Run("無ければその誤り", func(t *testing.T) {
		t.Parallel()
		require.ErrorIs(t, realDir(filepath.Join(t.TempDir(), "none")), os.ErrNotExist)
	})
}

func Test_parseRecord(t *testing.T) {
	t.Parallel()

	t.Run("未知のキーは errResumeRecord", func(t *testing.T) {
		t.Parallel()
		_, err := parseRecord("r", []byte(`{"met":true,"extra":1}`))
		require.ErrorIs(t, err, errResumeRecord)
	})

	t.Run("記録を読む", func(t *testing.T) {
		t.Parallel()
		rec, err := parseRecord("r", []byte(`{"met":true,"release":"v1.0.0"}`))
		require.NoError(t, err)
		assert.Equal(t, releaserecord.Record{Met: true, Release: "v1.0.0"}, rec)
	})
}

//nolint:paralleltest // 子が t.Chdir を使うため並列化不可
func Test_hostTree(t *testing.T) {

	//nolint:paralleltest // t.Chdir を使うため並列化不可
	t.Run("commit の追跡された木だけを取り出し、作業ツリーの変更を読まない", func(t *testing.T) {
		repo := newRepo(t)
		//nolint:gosec // 引数は本ファイル内のリテラルと t.TempDir のパス
		raw, err := exec.CommandContext(t.Context(), "git", "-C", repo, "rev-parse", "HEAD").Output()
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(filepath.Join(repo, "untracked.txt"), []byte("x"), 0o600))
		t.Chdir(repo)
		fsys, err := hostTree(strings.TrimSpace(string(raw)), filepath.Join(t.TempDir(), "tree"))
		require.NoError(t, err)
		_, err = fs.Stat(fsys, "untracked.txt")
		assert.ErrorIs(t, err, fs.ErrNotExist)
	})

	//nolint:paralleltest // 兄弟が t.Chdir を使うため並列化不可
	t.Run("commit が無ければ errTree", func(t *testing.T) {
		t.Chdir(newRepo(t))
		_, err := hostTree(strings.Repeat("0", 40), filepath.Join(t.TempDir(), "tree"))
		require.ErrorIs(t, err, errTree)
	})
}

// fakeGitGh は、origin に remote を答える git と、`repo view` に repo を答え、`auth token` で落ちる gh を PATH に置く。
func fakeGitGh(t *testing.T, remote, repo string) {
	t.Helper()
	bin := t.TempDir()
	fakeexec.Write(t, filepath.Join(bin, "git"), "#!/bin/sh\necho "+remote+"\n", 0o700)
	fakeexec.Write(t, filepath.Join(bin, "gh"), "#!/bin/sh\nif [ \"$1\" = repo ]; then echo "+repo+"; exit 0; fi\nexit 1\n", 0o700)
	t.Setenv("PATH", bin)
}

//nolint:paralleltest // PATH を差し替えるため並列化不可
func Test_hostRecord(t *testing.T) {
	//nolint:paralleltest // PATH を差し替えるため並列化不可
	t.Run("gh の token を得られなければ REST に触れずに止まる", func(t *testing.T) {
		fakeGitGh(t, "git@github.com:o/r.git", "o/r")
		_, err := hostRecord(recordDecl, "production", "v1.0.0")
		require.ErrorIs(t, err, errToken)
	})

	//nolint:paralleltest // PATH を差し替えるため並列化不可
	t.Run("origin と gh の対象が違えば token を読む前に errRepo", func(t *testing.T) {
		fakeGitGh(t, "git@github.com:o/r.git", "fork/r")
		_, err := hostRecord(recordDecl, "production", "v1.0.0")
		require.ErrorIs(t, err, errRepo)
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
