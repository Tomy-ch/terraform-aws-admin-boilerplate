package main

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"scripts/lib/branchdecl"
	"scripts/lib/xerrors"
)

const (
	testRepo = "o/r"
	testRoot = "https://api.test"
	testBase = testRoot + "/repos/" + testRepo
	// testRepoID は、testRepo の REST の資源の id。testIDBase は、GitHub が次の頁に使う同じリポジトリの別の形。
	testRepoID = "42"
	testIDBase = testRoot + "/repositories/" + testRepoID
	testOwner  = "owner-a"
	baseSHA    = "1111111111111111111111111111111111111111"
	nextSHA    = "2222222222222222222222222222222222222222"
	headSHA    = "3333333333333333333333333333333333333333"
	otherSHA   = "4444444444444444444444444444444444444444"
	applyRun   = int64(500)
	gateRun    = int64(700)
	testPR     = 12
	// testSince は、M4 の窓の下限として merge-check が送る値の例。
	testSince = "2026-12-12T00:00:00Z"
)

// editorconfig-checker-disable -- raw string の fixture は埋め込んだ JSON の字下げを持つ。撤回: fixture を外部ファイルへ移したとき

const branchesJSON = `{
  "deploy": [
    { "branch": "admin", "env": "admin", "from": ["release/"] },
    { "branch": "production", "release_base": true }
  ],
  "lines": { "release": "release/", "hotfix": "hotfix/" },
  "line_version": "v<major>.<minor>.<patch>",
  "revert": "revert/"
}
`

// editorconfig-checker-enable

func writeDecl(t *testing.T, codeowners string) string {
	t.Helper()
	dir := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(dir, ".github", "settings"), 0o750))
	require.NoError(t, os.WriteFile(filepath.Join(dir, branchdecl.File), []byte(branchesJSON), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, codeownersRel), []byte(codeowners), 0o600))
	return dir
}

// job は、偽の世界の1つの job。
type job struct {
	Name       string `json:"name"`
	Status     string `json:"status"`
	Conclusion string `json:"conclusion"`
	RunAttempt int    `json:"run_attempt"`
}

// apply は、偽の世界の1つの apply の run（最新の attempt の状態）。
type apply struct {
	id         int64
	attempt    int
	status     string
	conclusion string
	identity   string // 最新の attempt の apply-admin-identity の conclusion（空なら job が無い）
	workload   string
}

// approval は、回復の承認の workflow の1つの run。
type approval struct {
	id    int64
	title string
	actor string
}

// artifact は、偽の世界の1つの artifact。
type artifact struct {
	id      int64
	run     int64
	name    string
	expired bool
	zip     []byte
}

// world は、偽の GitHub の状態。問いの形（path と query）が実の REST の使い方と違えば、読めない誤りを返す。
type world struct {
	tips      []string // admin の先頭を読むたびに先頭から1つずつ返す（最後の値は繰り返す）
	tipReads  int
	applies   map[string][]apply // admin の sha → push の apply の run
	jobs      map[string][]job   // "<run>/<attempt>" → job。無ければ applies の最新の attempt から作る
	pulls     []pull
	onPulls   func(w *world) // PR の一覧を読んだ直後に状態を変える（割り込みの順序）
	approvals []approval
	active    map[string]int // status → その状態の apply の run（窓の外の古いもの）
	windowed  []workflowRun  // created で絞る問いだけが返す apply の run
	// idPaged は、created で絞る問いの1頁目が1行だけを返し、次の頁を /repositories/<testRepoID>/ の形で示すようにする。
	idPaged   bool
	gateRuns  []workflowRun
	artifacts []artifact
	broken    map[string]bool // path の頭 → 読めない
	calls     []string
}

func okWorld() *world {
	return &world{
		tips:     []string{baseSHA},
		applies:  map[string][]apply{baseSHA: {{id: applyRun, attempt: 1, status: "completed", conclusion: "success", identity: "success", workload: "success"}}},
		jobs:     map[string][]job{key(gateRun, 1): {{Name: gateJob, Status: "completed", Conclusion: "success", RunAttempt: 1}}},
		pulls:    []pull{openPull(testPR, false)},
		active:   map[string]int{},
		gateRuns: []workflowRun{gateRunOf(gateRun, 3, 1)},
		broken:   map[string]bool{},
	}
}

func key(run int64, attempt int) string { return fmt.Sprintf("%d/%d", run, attempt) }

func gateRunOf(id int64, number, attempt int) workflowRun {
	return workflowRun{ID: id, RunAttempt: attempt, RunNumber: number, HeadSHA: headSHA, Event: "pull_request", Path: ".github/workflows/" + gateWorkflow, Status: "completed", Conclusion: "success"}
}

func openPull(n int, draft bool) pull {
	p := pull{Number: n, State: "open", Draft: &draft}
	p.Head.SHA = headSHA
	p.Base.Ref = "admin"
	return p
}

func (w *world) withArtifact(t *testing.T, v verdict) *world {
	t.Helper()
	w.artifacts = []artifact{artifactOf(t, 900, gateRun, 1, v)}
	return w
}

func artifactOf(t *testing.T, id, run int64, attempt int, v verdict) artifact {
	t.Helper()
	data, err := json.Marshal(v)
	require.NoError(t, err)
	return artifact{id: id, run: run, name: artifactPrefix + strconv.Itoa(attempt), zip: zipOf(t, map[string][]byte{lockFile: data})}
}

func zipOf(t *testing.T, files map[string][]byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, data := range files {
		f, err := zw.Create(name)
		require.NoError(t, err)
		_, err = f.Write(data)
		require.NoError(t, err)
	}
	require.NoError(t, zw.Close())
	return buf.Bytes()
}

func normalVerdict() verdict {
	return verdict{PR: testPR, HeadSHA: headSHA, BaseSHA: baseSHA, attemptRef: attemptRef{RunID: applyRun, Attempt: 1, HeadSHA: baseSHA}, Mode: "normal"}
}

func recoveryTitleOf(base string, run int64, attempt, pr int, head string) string {
	return fmt.Sprintf("admin-recovery base=%s run=%d attempt=%d pr=%d head=%s", base, run, attempt, pr, head)
}

func (w *world) api() api { return api{G: w, Base: testBase} }

func (w *world) Get(u string) ([]byte, string, error) {
	w.calls = append(w.calls, u)
	var rel string
	switch {
	case strings.HasPrefix(u, testBase):
		rel = strings.TrimPrefix(u, testBase)
	case w.idPaged && strings.HasPrefix(u, testIDBase+"/"):
		rel = strings.TrimPrefix(u, testIDBase)
	default:
		return nil, "", xerrors.Wrapf(errAPI, "想定外の URL %s", u)
	}
	p, err := url.Parse(rel)
	if err != nil {
		return nil, "", err
	}
	if p.Path == "" {
		return []byte(`{"id": ` + testRepoID + `, "full_name": "` + testRepo + `"}`), "", nil
	}
	if w.idPaged && p.Path == "/actions/workflows/"+applyWorkflow+"/runs" && p.Query().Has("created") {
		return w.idPage(p.Query())
	}
	for prefix := range w.broken {
		if strings.HasPrefix(p.Path, prefix) {
			return nil, "", xerrors.Wrapf(errAPI, "読めない %s", p.Path)
		}
	}
	body, err := w.route(p.Path, p.Query())
	if err != nil {
		return nil, "", err
	}
	if b, ok := body.([]byte); ok {
		return b, "", nil
	}
	data, err := json.Marshal(body)
	return data, "", err
}

// idPage は、created で絞る問いを2頁に分けて返します。1頁目は1行と、/repositories/<testRepoID>/ の形の次の頁。
func (w *world) idPage(q url.Values) ([]byte, string, error) {
	n := q.Get("page")
	q.Del("page")
	if err := want(q, "created", ">="+testSince); err != nil || len(w.windowed) < 2 {
		return nil, "", xerrors.Wrapf(errAPI, "想定外の問い %s", q.Encode())
	}
	rows, next := w.windowed[:1], ""
	switch n {
	case "":
		q.Set("page", "2")
		next = testIDBase + "/actions/workflows/" + applyWorkflow + "/runs?" + q.Encode()
	case "2":
		rows = w.windowed[1:]
	default:
		return nil, "", xerrors.Wrapf(errAPI, "想定外の頁 %s", n)
	}
	data, err := json.Marshal(map[string]any{"total_count": len(w.windowed), "workflow_runs": rows})
	return data, next, err
}

// want は、q がちょうど kv の組と per_page=100 であることを確かめます。
func want(q url.Values, kv ...string) error {
	exp := url.Values{"per_page": {"100"}}
	for i := 0; i+1 < len(kv); i += 2 {
		exp.Set(kv[i], kv[i+1])
	}
	if q.Encode() != exp.Encode() {
		return xerrors.Wrapf(errAPI, "問いが違います: %s（期待 %s）", q.Encode(), exp.Encode())
	}
	return nil
}

func (w *world) route(path string, q url.Values) (any, error) {
	switch {
	case path == "/git/ref/heads/admin":
		i := min(w.tipReads, len(w.tips)-1)
		w.tipReads++
		return map[string]any{"object": map[string]any{"sha": w.tips[i], "type": "commit"}}, nil
	case path == "/actions/workflows/"+applyWorkflow+"/runs":
		return w.applyRuns(q)
	case strings.HasPrefix(path, "/actions/runs/") && strings.HasSuffix(path, "/jobs"):
		return w.jobsOf(path, q)
	case path == "/pulls":
		return w.openPulls(q)
	case strings.HasPrefix(path, "/pulls/"):
		return w.pullOf(path)
	case path == "/actions/workflows/"+recoveryWorkflow+"/runs":
		if err := want(q, "event", "workflow_dispatch", "status", "success"); err != nil {
			return nil, err
		}
		return page(w.approvalRuns()), nil
	case path == "/actions/workflows/"+gateWorkflow+"/runs":
		if err := want(q, "event", "pull_request", "head_sha", headSHA); err != nil {
			return nil, err
		}
		return page(w.gateRuns), nil
	case strings.HasPrefix(path, "/actions/runs/") && strings.HasSuffix(path, "/artifacts"):
		return w.artifactList(path, q)
	case strings.HasPrefix(path, "/actions/artifacts/") && strings.HasSuffix(path, "/zip"):
		return w.artifactZip(path)
	}
	return nil, xerrors.Wrapf(errAPI, "想定外の path %s", path)
}

// openPulls は、admin を宛先にする open な Pull Request の一覧の問い q に答えます。
func (w *world) openPulls(q url.Values) (any, error) {
	if err := want(q, "state", "open", "base", "admin"); err != nil {
		return nil, err
	}
	ps := w.pulls
	if w.onPulls != nil {
		w.onPulls(w)
	}
	return ps, nil
}

// pullOf は、/pulls/<番号> の Pull Request を返します。
func (w *world) pullOf(path string) (any, error) {
	n, _ := strconv.Atoi(strings.TrimPrefix(path, "/pulls/"))
	for _, p := range w.pulls {
		if p.Number == n {
			return p, nil
		}
	}
	return nil, xerrors.Wrapf(errAPI, "#%d が無い", n)
}

// artifactZip は、/actions/artifacts/<id>/zip の artifact の中身を返します。
func (w *world) artifactZip(path string) (any, error) {
	id, _ := strconv.ParseInt(strings.TrimSuffix(strings.TrimPrefix(path, "/actions/artifacts/"), "/zip"), 10, 64)
	for _, a := range w.artifacts {
		if a.id == id {
			return a.zip, nil
		}
	}
	return nil, xerrors.Wrapf(errAPI, "artifact %d が無い", id)
}

func page(rs []workflowRun) map[string]any {
	if rs == nil {
		rs = []workflowRun{}
	}
	return map[string]any{"total_count": len(rs), "workflow_runs": rs}
}

func (w *world) approvalRuns() []workflowRun {
	var rs []workflowRun
	for _, a := range w.approvals {
		r := workflowRun{ID: a.id, RunAttempt: 1, Event: "workflow_dispatch", Path: ".github/workflows/" + recoveryWorkflow, Status: "completed", Conclusion: "success", DisplayTitle: a.title}
		if a.actor != "" {
			r.Actor = &struct {
				Login string `json:"login"`
			}{Login: a.actor}
		}
		rs = append(rs, r)
	}
	return rs
}

func (w *world) applyRuns(q url.Values) (any, error) {
	switch {
	case q.Has("status"):
		s := q.Get("status")
		if err := want(q, "status", s); err != nil {
			return nil, err
		}
		rs := make([]workflowRun, 0, w.active[s])
		for i := 0; i < w.active[s]; i++ {
			rs = append(rs, workflowRun{ID: int64(800 + i), RunAttempt: 1, Path: ".github/workflows/" + applyWorkflow, Status: s})
		}
		return page(rs), nil
	case q.Has("created"):
		if err := want(q, "created", ">="+testSince); err != nil {
			return nil, err
		}
		return page(w.windowed), nil
	}
	sha := q.Get("head_sha")
	if err := want(q, "event", "push", "branch", "admin", "head_sha", sha); err != nil {
		return nil, err
	}
	var rs []workflowRun
	for _, a := range w.applies[sha] {
		rs = append(rs, workflowRun{ID: a.id, RunAttempt: a.attempt, HeadSHA: sha, HeadBranch: "admin", Event: "push", Path: ".github/workflows/" + applyWorkflow, Status: a.status, Conclusion: a.conclusion})
	}
	return page(rs), nil
}

// jobsOf は、run と attempt の job を返します。jobs に組が在ればそれを、無ければ applies の最新の attempt から作る。
func (w *world) jobsOf(path string, q url.Values) (any, error) {
	if err := want(q); err != nil {
		return nil, err
	}
	parts := strings.Split(path, "/") // ["", actions, runs, <id>, attempts, <n>, jobs]
	if len(parts) != 7 || parts[4] != "attempts" {
		return nil, xerrors.Wrapf(errAPI, "想定外の path %s", path)
	}
	id, _ := strconv.ParseInt(parts[3], 10, 64)
	attempt, _ := strconv.Atoi(parts[5])
	js, ok := w.jobs[key(id, attempt)]
	if !ok {
		js = w.appliedJobs(id, attempt)
	}
	if js == nil {
		js = []job{}
	}
	return map[string]any{"total_count": len(js), "jobs": js}, nil
}

// appliedJobs は、applies の run id・attempt の記録から、apply の job の一覧を作ります。
func (w *world) appliedJobs(id int64, attempt int) []job {
	var js []job
	for _, as := range w.applies {
		for _, a := range as {
			if a.id != id || a.attempt != attempt {
				continue
			}
			if a.identity != "" {
				js = append(js, job{Name: "apply-admin-identity", Status: "completed", Conclusion: a.identity, RunAttempt: attempt})
			}
			if a.workload != "" {
				js = append(js, job{Name: "apply-admin-workload", Status: "completed", Conclusion: a.workload, RunAttempt: attempt})
			}
		}
	}
	return js
}

func (w *world) artifactList(path string, q url.Values) (any, error) {
	run, _ := strconv.ParseInt(strings.TrimSuffix(strings.TrimPrefix(path, "/actions/runs/"), "/artifacts"), 10, 64)
	name := q.Get("name")
	if err := want(q, "name", name); err != nil {
		return nil, err
	}
	list := []map[string]any{}
	for _, a := range w.artifacts {
		if a.run == run && a.name == name {
			list = append(list, map[string]any{"id": a.id, "name": a.name, "expired": a.expired, "workflow_run": map[string]any{"id": a.run}})
		}
	}
	return map[string]any{"total_count": len(list), "artifacts": list}, nil
}

// called は、path を含む URL が読まれた回数を返します。
func (w *world) called(path string) int {
	n := 0
	for _, c := range w.calls {
		if strings.Contains(c, path) {
			n++
		}
	}
	return n
}
