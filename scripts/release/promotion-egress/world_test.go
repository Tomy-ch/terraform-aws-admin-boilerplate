package main

import (
	"encoding/json"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"scripts/lib/ghactions"
	"scripts/lib/xerrors"
)

const (
	testRepo = "o/r"
	testRoot = "https://api.test"
	testBase = testRoot + "/repos/" + testRepo
	testPR   = 21
)

// runRow は、偽の世界の run 1つの記録。一覧は、workflow・branch・head_sha の問いに当たる記録だけを返す。
type runRow struct {
	workflow string // 空なら world の workflow
	branch   string // 空なら world の branch
	id       int64
	attempt  int
	status   string
	sha      string
	// forced は、head_sha の問いに依らず一覧に載せる（問いと合わない記録を返す応答）。
	forced bool
	// jobs は、この run の attempt の job の名前 → conclusion。nil なら world の jobs。
	jobs map[string]string
}

// world は、偽の GitHub の状態。宛先のデプロイブランチ branch の先頭、その apply の workflow の run の一覧、run の attempt の
// job の一覧、Pull Request だけを持ち、ほかの URL は想定外として失敗にする。
type world struct {
	branch   string
	workflow string
	// tips は先頭を読むたびに先頭から1つずつ返す（最後の値は繰り返す）。otherTips は、ほかのブランチの先頭。
	tips      []string
	otherTips map[string]string
	tipReads  int
	runs      []runRow
	// jobs は job の名前 → conclusion（"in_progress" なら status が in_progress で conclusion が無い）。
	jobs map[string]string
	// jobsBody が空でなければ、job の一覧の本体としてそのまま返す。
	jobsBody string
	// onRuns は run の一覧を読んだ後に、onJobs は job の一覧を読んだ後に、読んだ回数を渡して呼ぶ。
	runReads int
	onRuns   func(w *world, n int)
	jobReads int
	onJobs   func(w *world, n int)
	// pulls は、宛先の open な Pull Request の一覧の応答。nil なら testPR（head は prHead）の1件。pullsNext が空でなければ
	// 一覧の応答に次頁を付ける。
	pulls     []map[string]any
	prHead    string
	pullsNext string
	broken    map[string]bool // path の頭 → 読めない
	calls     []string
}

// okWorld は、env の宛先のデプロイブランチ branch の先頭 tip への push の apply が、両 root とも成功した世界。
func okWorld(env, branch, tip string) *world {
	n := namesOf(env)
	return &world{
		branch: branch, workflow: n.applyWF, tips: []string{tip},
		runs: []runRow{{id: 500, attempt: 1, status: "completed", sha: tip}},
		jobs: map[string]string{"apply-" + env + "-identity": "success", "apply-" + env + "-workload": "success", "notify": "failure"},
	}
}

func (w *world) api() ghactions.API { return ghactions.API{G: w, Base: testBase} }

// withHead は、既定の open な Pull Request の一覧で、testPR の head を head にします。
func (w *world) withHead(head string) *world {
	w.prHead = head
	return w
}

func openPull(n int, head, branch string, draft bool) map[string]any {
	return map[string]any{"number": n, "state": "open", "draft": draft, "head": map[string]any{"sha": head}, "base": map[string]any{"ref": branch}}
}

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
	body, raw, err := w.route(p.Path, p.Query())
	if err != nil {
		return nil, "", err
	}
	next := ""
	if p.Path == "/pulls" {
		next = w.pullsNext
	}
	if raw != "" {
		return []byte(raw), next, nil
	}
	data, err := json.Marshal(body)
	return data, next, err
}

func (w *world) route(path string, q url.Values) (any, string, error) {
	switch {
	case path == "/git/ref/heads/"+w.branch:
		i := min(w.tipReads, len(w.tips)-1)
		w.tipReads++
		return map[string]any{"object": map[string]any{"sha": w.tips[i], "type": "commit"}}, "", nil
	case strings.HasPrefix(path, "/git/ref/heads/") && w.otherTips[strings.TrimPrefix(path, "/git/ref/heads/")] != "":
		return map[string]any{"object": map[string]any{"sha": w.otherTips[strings.TrimPrefix(path, "/git/ref/heads/")], "type": "commit"}}, "", nil
	case strings.HasPrefix(path, "/actions/workflows/") && strings.HasSuffix(path, "/runs"):
		return w.runsRoute(strings.TrimSuffix(strings.TrimPrefix(path, "/actions/workflows/"), "/runs"), q)
	case strings.HasPrefix(path, "/actions/runs/") && strings.HasSuffix(path, "/jobs"):
		return w.jobsRoute(path)
	case path == "/pulls":
		return w.pullsRoute(q)
	}
	return nil, "", xerrors.Wrapf(ghactions.ErrAPI, "想定外の path %s", path)
}

// runsRoute は、workflow wf の run の一覧の問い q に答えます。
func (w *world) runsRoute(wf string, q url.Values) (any, string, error) {
	if q.Get("event") != "push" || q.Get("per_page") != "100" || len(q) != 4 {
		return nil, "", xerrors.Wrapf(ghactions.ErrAPI, "想定外の問い %s", q.Encode())
	}
	rows := []any{}
	for _, r := range w.runs {
		if w.workflowOf(r) != wf || w.branchOf(r) != q.Get("branch") || (r.sha != q.Get("head_sha") && !r.forced) {
			continue
		}
		rows = append(rows, map[string]any{"id": r.id, "run_attempt": r.attempt, "head_sha": r.sha, "head_branch": w.branchOf(r), "event": "push", "path": ".github/workflows/" + wf, "status": r.status})
	}
	w.runReads++
	if w.onRuns != nil {
		defer w.onRuns(w, w.runReads)
	}
	return map[string]any{"total_count": len(rows), "workflow_runs": rows}, "", nil
}

// jobsRoute は、run の attempt の job の一覧の path に答えます。
func (w *world) jobsRoute(path string) (any, string, error) {
	parts := strings.Split(path, "/") // ["", actions, runs, <id>, attempts, <n>, jobs]
	if len(parts) != 7 || parts[4] != "attempts" {
		return nil, "", xerrors.Wrapf(ghactions.ErrAPI, "想定外の path %s", path)
	}
	id, _ := strconv.ParseInt(parts[3], 10, 64)
	attempt, _ := strconv.Atoi(parts[5])
	i := slices.IndexFunc(w.runs, func(r runRow) bool { return r.id == id && r.attempt == attempt })
	if i < 0 {
		return nil, "", xerrors.Wrapf(ghactions.ErrAPI, "run %d・attempt %d が無い", id, attempt)
	}
	w.jobReads++
	if w.onJobs != nil {
		defer w.onJobs(w, w.jobReads)
	}
	if w.jobsBody != "" {
		return nil, w.jobsBody, nil
	}
	jobs := w.runs[i].jobs
	if jobs == nil {
		jobs = w.jobs
	}
	js := jobRows(w.runs[i].attempt, jobs)
	return map[string]any{"total_count": len(js), "jobs": js}, "", nil
}

// jobRows は、job の名前 → conclusion の jobs を、attempt の job の一覧の行にします。
func jobRows(attempt int, jobs map[string]string) []any {
	js := []any{}
	for name, c := range jobs {
		j := map[string]any{"name": name, "status": "completed", "conclusion": c, "run_attempt": attempt}
		if c == "in_progress" {
			j = map[string]any{"name": name, "status": "in_progress", "run_attempt": attempt}
		}
		js = append(js, j)
	}
	return js
}

// pullsRoute は、宛先の open な Pull Request の一覧の問い q に答えます。
func (w *world) pullsRoute(q url.Values) (any, string, error) {
	if q.Get("state") != "open" || q.Get("base") != w.branch || q.Get("per_page") != "100" || len(q) != 3 {
		return nil, "", xerrors.Wrapf(ghactions.ErrAPI, "想定外の問い %s", q.Encode())
	}
	if w.pulls != nil {
		return w.pulls, "", nil
	}
	return []map[string]any{openPull(testPR, w.prHead, w.branch, false)}, "", nil
}

// jobsCalls は、読んだ URL のうち job の一覧の数。
func (w *world) jobsCalls() int {
	n := 0
	for _, c := range w.calls {
		if strings.Contains(c, "/jobs") {
			n++
		}
	}
	return n
}

func (w *world) workflowOf(r runRow) string {
	if r.workflow != "" {
		return r.workflow
	}
	return w.workflow
}

func (w *world) branchOf(r runRow) string {
	if r.branch != "" {
		return r.branch
	}
	return w.branch
}
