package main

import (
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
	"scripts/lib/ghactions"
	"scripts/lib/xerrors"
)

const (
	testRepo = "o/r"
	testRoot = "https://api.test"
	testBase = testRoot + "/repos/" + testRepo
	headSHA  = "1111111111111111111111111111111111111111"
	treeSHA  = "2222222222222222222222222222222222222222"
	devTip   = "3333333333333333333333333333333333333333"
	stgTip   = "4444444444444444444444444444444444444444"
	oldSHA   = "5555555555555555555555555555555555555555"
	otherSHA = "6666666666666666666666666666666666666666"
	testPR   = 21
)

// editorconfig-checker-disable -- raw string の fixture は埋め込んだ JSON の字下げを持つ。撤回: fixture を外部ファイルへ移したとき

const branchesJSON = `{
  "deploy": [
    { "branch": "admin", "env": "admin", "from": ["release/"] },
    { "branch": "production", "env": "prd", "from": ["release/"], "release_base": true, "after": ["develop", "staging"] },
    { "branch": "staging", "env": "stg", "from": ["release/"] },
    { "branch": "develop", "env": "dev", "from": ["release/"] }
  ],
  "lines": { "release": "release/", "hotfix": "hotfix/" },
  "line_version": "v<major>.<minor>.<patch>",
  "revert": "revert/"
}
`

// editorconfig-checker-enable

// writeDecl は、宣言と、先行の apply の workflow のファイルを置いた作業ディレクトリを返します。
func writeDecl(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(dir, ".github", "settings"), 0o750))
	require.NoError(t, os.MkdirAll(filepath.Join(dir, ".github", "workflows"), 0o750))
	require.NoError(t, os.WriteFile(filepath.Join(dir, branchdecl.File), []byte(branchesJSON), 0o600))
	for _, env := range []string{"dev", "stg"} {
		require.NoError(t, os.WriteFile(filepath.Join(dir, ".github", "workflows", "terraform-apply-"+env+".yaml"), []byte("name: x\n"), 0o600))
	}
	return dir
}

func readDecl(t *testing.T, dir string) branchdecl.Branches {
	t.Helper()
	b, err := branchdecl.Read(filepath.Join(dir, branchdecl.File))
	require.NoError(t, err)
	return b
}

// run1 は、偽の世界の apply の run の1つ（最新の attempt）。identity と workload は、その attempt の job の conclusion（空なら
// job が無い）。
type run1 struct {
	id       int64
	attempt  int
	status   string
	identity string
	workload string
}

// world は、偽の GitHub の状態。tips は先頭を読むたびに先頭から1つずつ返す（最後の値は繰り返す）。
type world struct {
	tips    map[string][]string
	reads   map[string]int
	commits map[string]ghactions.Commit
	applies map[string][]run1 // "<branch>/<sha>" → run
	onRead  map[string]func(w *world)
	// runReads は apply の run の一覧を読んだ回数、onRuns はそのたびに（数えた後で）呼ぶ。
	runReads int
	onRuns   func(w *world)
	// jobReads は job の一覧を読んだ回数、onJobs はそのたびに（応答を作った後で）呼ぶ。
	jobReads int
	onJobs   func(w *world)
	// rowHead は、n 回目の run の一覧の行の head_sha を差し替える（問いと合わない応答を作る）。
	rowHead map[int]string
	// history は、一覧から外れた過去の attempt（"<branch>/<sha>" → run）。その attempt の job は読める。
	history map[string][]run1
	pull    map[string]any
	broken  map[string]bool // path の頭 → 読めない
	calls   []string
}

// okWorld は、develop が head を merge して apply を成功させ、staging はまだ head を運んでいない世界。
func okWorld() *world {
	return &world{
		tips:  map[string][]string{"develop": {devTip}, "staging": {stgTip}},
		reads: map[string]int{},
		commits: map[string]ghactions.Commit{
			headSHA: {Tree: treeSHA, Parents: []string{oldSHA}},
			devTip:  {Tree: treeSHA, Parents: []string{oldSHA, headSHA}},
			stgTip:  {Tree: otherSHA, Parents: []string{oldSHA}},
		},
		applies: map[string][]run1{"develop/" + devTip: {{id: 500, attempt: 1, status: "completed", identity: "success", workload: "success"}}},
		onRead:  map[string]func(w *world){},
		pull:    map[string]any{"state": "open", "head": map[string]any{"sha": headSHA}, "base": map[string]any{"ref": "production"}},
		broken:  map[string]bool{},
		history: map[string][]run1{},
	}
}

// rerun は、branch の sha の apply を、新しい attempt（status）へ進めます。前の attempt は history に残り、その job は読める。
func (w *world) rerun(branch, sha string, attempt int, status string) {
	key := branch + "/" + sha
	w.history[key] = append(w.history[key], w.applies[key]...)
	w.applies[key] = []run1{{id: w.applies[key][0].id, attempt: attempt, status: status}}
}

// withStaging は、staging も head を merge して、その apply を status と conclusion で持つ世界にします。
func (w *world) withStaging(status, identity, workload string) *world {
	w.commits[stgTip] = ghactions.Commit{Tree: treeSHA, Parents: []string{oldSHA, headSHA}}
	w.applies["staging/"+stgTip] = []run1{{id: 600, attempt: 1, status: status, identity: identity, workload: workload}}
	return w
}

func (w *world) api() ghactions.API { return ghactions.API{G: w, Base: testBase} }

func (w *world) Get(u string) ([]byte, string, error) {
	w.calls = append(w.calls, u)
	if !strings.HasPrefix(u, testBase) {
		return nil, "", xerrors.Wrapf(ghactions.ErrAPI, "想定外の URL %s", u)
	}
	p, err := url.Parse(strings.TrimPrefix(u, testBase))
	if err != nil {
		return nil, "", err
	}
	for prefix := range w.broken {
		if strings.HasPrefix(p.Path, prefix) {
			return nil, "", xerrors.Wrapf(ghactions.ErrAPI, "読めない %s", p.Path)
		}
	}
	body, err := w.route(p.Path, p.Query())
	if err != nil {
		return nil, "", err
	}
	data, err := json.Marshal(body)
	return data, "", err
}

func (w *world) route(path string, q url.Values) (any, error) {
	switch {
	case strings.HasPrefix(path, "/git/ref/heads/"):
		return w.tipOf(strings.TrimPrefix(path, "/git/ref/heads/"))
	case strings.HasPrefix(path, "/git/commits/"):
		return w.commitOf(strings.TrimPrefix(path, "/git/commits/"))
	case strings.HasPrefix(path, "/actions/workflows/") && strings.HasSuffix(path, "/runs"):
		return w.runsOf(strings.TrimSuffix(strings.TrimPrefix(path, "/actions/workflows/"), "/runs"), q)
	case strings.HasPrefix(path, "/actions/runs/") && strings.HasSuffix(path, "/jobs"):
		w.jobReads++
		body, err := w.jobsOf(path)
		if w.onJobs != nil {
			w.onJobs(w)
		}
		return body, err
	case path == "/pulls/"+strconv.Itoa(testPR):
		return w.pull, nil
	}
	return nil, xerrors.Wrapf(ghactions.ErrAPI, "想定外の path %s", path)
}

// tipOf は、ブランチ b の先頭を、読むたびに tips から1つずつ返します。
func (w *world) tipOf(b string) (any, error) {
	ts, ok := w.tips[b]
	if !ok {
		return nil, xerrors.Wrapf(ghactions.ErrAPI, "ブランチ %s が無い", b)
	}
	i := min(w.reads[b], len(ts)-1)
	w.reads[b]++
	if f := w.onRead[b]; f != nil {
		f(w)
	}
	return map[string]any{"object": map[string]any{"sha": ts[i], "type": "commit"}}, nil
}

// commitOf は、commit sha の木と親を返します。
func (w *world) commitOf(sha string) (any, error) {
	c, ok := w.commits[sha]
	if !ok {
		return nil, xerrors.Wrapf(ghactions.ErrAPI, "commit %s が無い", sha)
	}
	ps := []any{}
	for _, p := range c.Parents {
		ps = append(ps, map[string]any{"sha": p})
	}
	return map[string]any{"sha": sha, "tree": map[string]any{"sha": c.Tree}, "parents": ps}, nil
}

// runsOf は、apply の workflow wf の run の一覧の問い q に答えます。
func (w *world) runsOf(wf string, q url.Values) (any, error) {
	branch, sha := q.Get("branch"), q.Get("head_sha")
	if q.Get("event") != "push" || q.Get("per_page") != "100" || len(q) != 4 || wf != applyWorkflowOf(branch) {
		return nil, xerrors.Wrapf(ghactions.ErrAPI, "想定外の問い %s %s", wf, q.Encode())
	}
	rows := []any{}
	w.runReads++
	defer func() {
		if w.onRuns != nil {
			w.onRuns(w)
		}
	}()
	rowSHA := sha
	if h, ok := w.rowHead[w.runReads]; ok {
		rowSHA = h
	}
	for _, r := range w.applies[branch+"/"+sha] {
		rows = append(rows, map[string]any{"id": r.id, "run_attempt": r.attempt, "head_sha": rowSHA, "head_branch": branch, "event": "push", "path": ".github/workflows/" + wf, "status": r.status})
	}
	return map[string]any{"total_count": len(rows), "workflow_runs": rows}, nil
}

func applyWorkflowOf(branch string) string {
	return map[string]string{"develop": "terraform-apply-dev.yaml", "staging": "terraform-apply-stg.yaml"}[branch]
}

func (w *world) jobsOf(path string) (any, error) {
	parts := strings.Split(path, "/") // ["", actions, runs, <id>, attempts, <n>, jobs]
	if len(parts) != 7 || parts[4] != "attempts" {
		return nil, xerrors.Wrapf(ghactions.ErrAPI, "想定外の path %s", path)
	}
	id, _ := strconv.ParseInt(parts[3], 10, 64)
	attempt, _ := strconv.Atoi(parts[5])
	js := []any{}
	for key, rs := range w.allRuns() {
		env := map[string]string{"develop": "dev", "staging": "stg"}[strings.SplitN(key, "/", 2)[0]]
		for _, r := range rs {
			if r.id == id && r.attempt == attempt {
				js = append(js, rootJobs(env, r, attempt)...)
			}
		}
	}
	return map[string]any{"total_count": len(js), "jobs": js}, nil
}

// allRuns は、applies と history の run を、ブランチと SHA の鍵ごとに合わせて返します。
func (w *world) allRuns() map[string][]run1 {
	all := map[string][]run1{}
	for key, rs := range w.applies {
		all[key] = append(all[key], rs...)
	}
	for key, rs := range w.history {
		all[key] = append(all[key], rs...)
	}
	return all
}

// rootJobs は、env の run r の attempt の、結論を持つ root の apply の job の行を返します。
func rootJobs(env string, r run1, attempt int) []any {
	var js []any
	for root, c := range map[string]string{"identity": r.identity, "workload": r.workload} {
		if c != "" {
			js = append(js, map[string]any{"name": fmt.Sprintf("apply-%s-%s", env, root), "status": "completed", "conclusion": c, "run_attempt": attempt})
		}
	}
	return js
}
