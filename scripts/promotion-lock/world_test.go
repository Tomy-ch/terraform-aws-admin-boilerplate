package main

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"terraform-aws-boilerplate/scripts/lib/branchdecl"
	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

const (
	testRepo  = "o/r"
	testRoot  = "https://api.test"
	testBase  = testRoot + "/repos/" + testRepo
	testOwner = "owner-a"
	baseSHA   = "1111111111111111111111111111111111111111"
	nextSHA   = "2222222222222222222222222222222222222222"
	headSHA   = "3333333333333333333333333333333333333333"
	otherSHA  = "4444444444444444444444444444444444444444"
	applyRun  = int64(500)
	gateRun   = int64(700)
	testPR    = 12
)

// editorconfig-checker-disable -- raw string の fixture は埋め込んだ JSON の字下げを持つ。撤回: fixture を外部ファイルへ移したとき

const branchesJSON = `{
  "deploy": [
    { "branch": "admin", "env": "admin", "from": ["release/"] },
    { "branch": "production", "release_base": true }
  ],
  "lines": { "release": "release/", "hotfix": "hotfix/" },
  "line_version": "v<major>.<minor>.<patch>",
  "revert": "revert/",
  "validation": { "env": "sandbox" }
}
`

// editorconfig-checker-enable

// writeDecl は、branches.json と CODEOWNERS を dir に置きます。
func writeDecl(t *testing.T, codeowners string) string {
	t.Helper()
	dir := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(dir, ".github", "settings"), 0o750))
	require.NoError(t, os.WriteFile(filepath.Join(dir, branchdecl.File), []byte(branchesJSON), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, codeownersRel), []byte(codeowners), 0o600))
	return dir
}

// apply は、偽の世界の1つの apply の run（最新の attempt）。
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

// world は、偽の GitHub の状態。tips は admin の先頭を読むたびに先頭から1つずつ返す（最後の値は繰り返す）。
type world struct {
	tips      []string
	tipReads  int
	applies   map[string][]apply // admin の sha → push の apply の run
	pulls     []pull
	approvals []approval
	active    map[string]int // status → apply の run の件数
	gateRuns  []workflowRun
	gateJobOK bool
	windowed  []workflowRun // created で絞る問いだけが返す apply の run
	artifacts []map[string]any
	zip       []byte
	broken    map[string]bool // path の頭 → 読めない
	calls     []string
}

func okWorld() *world {
	return &world{
		tips:      []string{baseSHA},
		applies:   map[string][]apply{baseSHA: {{id: applyRun, attempt: 1, status: "completed", conclusion: "success", identity: "success", workload: "success"}}},
		pulls:     []pull{openPull(testPR, false)},
		active:    map[string]int{},
		gateRuns:  []workflowRun{{ID: gateRun, RunAttempt: 1, RunNumber: 3, HeadSHA: headSHA, Event: "pull_request", Path: ".github/workflows/" + gateWorkflow, Status: "completed", Conclusion: "success"}},
		gateJobOK: true,
		broken:    map[string]bool{},
	}
}

func openPull(n int, draft bool) pull {
	p := pull{Number: n, State: "open", Draft: &draft}
	p.Head.SHA = headSHA
	p.Base.Ref = "admin"
	return p
}

func (w *world) withArtifact(t *testing.T, v verdict) *world {
	t.Helper()
	data, err := json.Marshal(v)
	require.NoError(t, err)
	w.zip = zipOf(t, map[string][]byte{lockFile: data})
	w.artifacts = []map[string]any{{"id": 900, "name": artifactPrefix + "1", "expired": false, "workflow_run": map[string]any{"id": gateRun}}}
	return w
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

func (w *world) api() api { return api{g: w, base: testBase} }

func (w *world) get(u string) ([]byte, string, error) {
	w.calls = append(w.calls, u)
	if !strings.HasPrefix(u, testBase) {
		return nil, "", xerrors.Wrapf(errAPI, "想定外の URL %s", u)
	}
	p, err := url.Parse(strings.TrimPrefix(u, testBase))
	if err != nil {
		return nil, "", err
	}
	for prefix := range w.broken {
		if strings.HasPrefix(p.Path, prefix) {
			return nil, "", xerrors.Wrapf(errAPI, "読めない %s", p.Path)
		}
	}
	q := p.Query()
	body, err := w.route(p.Path, q)
	if err != nil {
		return nil, "", err
	}
	if b, ok := body.([]byte); ok {
		return b, "", nil
	}
	data, err := json.Marshal(body)
	return data, "", err
}

func (w *world) route(path string, q url.Values) (any, error) {
	switch {
	case path == "/git/ref/heads/admin":
		i := min(w.tipReads, len(w.tips)-1)
		w.tipReads++
		return map[string]any{"object": map[string]any{"sha": w.tips[i], "type": "commit"}}, nil
	case path == "/actions/workflows/"+applyWorkflow+"/runs":
		return w.applyRuns(q), nil
	case strings.HasPrefix(path, "/actions/runs/") && strings.HasSuffix(path, "/jobs"):
		return w.jobs(path), nil
	case path == "/pulls":
		return w.pulls, nil
	case strings.HasPrefix(path, "/pulls/"):
		n, _ := strconv.Atoi(strings.TrimPrefix(path, "/pulls/"))
		for _, p := range w.pulls {
			if p.Number == n {
				return p, nil
			}
		}
		return nil, xerrors.Wrapf(errAPI, "#%d が無い", n)
	case path == "/actions/workflows/"+recoveryWorkflow+"/runs":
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
		return page(rs), nil
	case path == "/actions/workflows/"+gateWorkflow+"/runs":
		return page(w.gateRuns), nil
	case strings.HasSuffix(path, "/artifacts"):
		return map[string]any{"total_count": len(w.artifacts), "artifacts": w.artifacts}, nil
	case strings.HasSuffix(path, "/zip"):
		return w.zip, nil
	}
	return nil, xerrors.Wrapf(errAPI, "想定外の path %s", path)
}

func page(rs []workflowRun) map[string]any {
	if rs == nil {
		rs = []workflowRun{}
	}
	return map[string]any{"total_count": len(rs), "workflow_runs": rs}
}

func (w *world) applyRuns(q url.Values) map[string]any {
	active := func(s string) []workflowRun {
		rs := make([]workflowRun, 0, w.active[s])
		for i := 0; i < w.active[s]; i++ {
			rs = append(rs, workflowRun{ID: int64(800 + i), RunAttempt: 1, Path: ".github/workflows/" + applyWorkflow, Status: s})
		}
		return rs
	}
	if s := q.Get("status"); s != "" {
		return page(active(s))
	}
	// created で絞る問いは、状態を問わず、窓の中の run（windowed）と待機中・実行中の run を返す。
	if q.Get("created") != "" {
		rs := slices.Clone(w.windowed)
		for _, s := range activeStatuses {
			rs = append(rs, active(s)...)
		}
		return page(rs)
	}
	sha := q.Get("head_sha")
	var rs []workflowRun
	for _, a := range w.applies[sha] {
		rs = append(rs, workflowRun{ID: a.id, RunAttempt: a.attempt, HeadSHA: sha, HeadBranch: q.Get("branch"), Event: "push", Path: ".github/workflows/" + applyWorkflow, Status: a.status, Conclusion: a.conclusion})
	}
	return page(rs)
}

func (w *world) jobs(path string) map[string]any {
	type job struct {
		Name       string `json:"name"`
		Status     string `json:"status"`
		Conclusion string `json:"conclusion"`
		RunAttempt int    `json:"run_attempt"`
	}
	parts := strings.Split(path, "/") // /actions/runs/<id>/attempts/<n>/jobs
	id, _ := strconv.ParseInt(parts[3], 10, 64)
	attempt, _ := strconv.Atoi(parts[5])
	var js []job
	if id == gateRun {
		c := "failure"
		if w.gateJobOK {
			c = "success"
		}
		js = append(js, job{Name: gateJob, Status: "completed", Conclusion: c, RunAttempt: attempt})
	}
	for _, as := range w.applies {
		for _, a := range as {
			if a.id != id {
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
	if js == nil {
		js = []job{}
	}
	return map[string]any{"total_count": len(js), "jobs": js}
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
