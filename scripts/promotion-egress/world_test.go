package main

import (
	"encoding/json"
	"net/url"
	"strconv"
	"strings"

	"terraform-aws-boilerplate/scripts/lib/ghactions"
	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

const (
	testRepo = "o/r"
	testRoot = "https://api.test"
	testBase = testRoot + "/repos/" + testRepo
	testPR   = 21
)

// runRow は、偽の世界の apply の run の一覧の1行。
type runRow struct {
	id      int64
	attempt int
	status  string
	sha     string // 空なら問いの head_sha
}

// world は、偽の GitHub の状態。宛先のデプロイブランチ branch の先頭、その apply の workflow の run の一覧、run の attempt の
// job の一覧、Pull Request だけを持ち、ほかの URL は想定外として失敗にする。
type world struct {
	branch   string
	workflow string
	// tips は先頭を読むたびに先頭から1つずつ返す（最後の値は繰り返す）。
	tips     []string
	tipReads int
	runs     []runRow
	// jobs は job の名前 → conclusion（"in_progress" なら status が in_progress で conclusion が無い）。
	jobs map[string]string
	// jobsBody が空でなければ、job の一覧の本体としてそのまま返す。
	jobsBody string
	// onRuns は run の一覧を読んだ後に、onJobs は job の一覧を読んだ後に、読んだ回数を渡して呼ぶ。
	runReads int
	onRuns   func(w *world, n int)
	jobReads int
	onJobs   func(w *world, n int)
	pull     map[string]any
	// pullAfter が nil でなければ、Pull Request の2回目以降の読み取りでこちらを返す。
	pullAfter map[string]any
	pullReads int
	broken    map[string]bool // path の頭 → 読めない
	calls     []string
}

// okWorld は、env の宛先のデプロイブランチ branch の先頭 tip への push の apply が、両 root とも成功した世界。
func okWorld(env, branch, tip string) *world {
	n := namesOf(env)
	return &world{
		branch: branch, workflow: n.applyWF, tips: []string{tip},
		runs: []runRow{{id: 500, attempt: 1, status: "completed"}},
		jobs: map[string]string{"apply-" + env + "-identity": "success", "apply-" + env + "-workload": "success", "notify": "failure"},
		pull: map[string]any{"state": "open", "head": map[string]any{"sha": tip}, "base": map[string]any{"ref": branch}},
	}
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
	body, raw, err := w.route(p.Path, p.Query())
	if err != nil {
		return nil, "", err
	}
	if raw != "" {
		return []byte(raw), "", nil
	}
	data, err := json.Marshal(body)
	return data, "", err
}

func (w *world) route(path string, q url.Values) (any, string, error) {
	switch {
	case path == "/git/ref/heads/"+w.branch:
		i := min(w.tipReads, len(w.tips)-1)
		w.tipReads++
		return map[string]any{"object": map[string]any{"sha": w.tips[i], "type": "commit"}}, "", nil
	case path == "/actions/workflows/"+w.workflow+"/runs":
		if q.Get("event") != "push" || q.Get("branch") != w.branch || q.Get("per_page") != "100" || len(q) != 4 {
			return nil, "", xerrors.Wrapf(ghactions.ErrAPI, "想定外の問い %s", q.Encode())
		}
		rows := []any{}
		for _, r := range w.runs {
			sha := r.sha
			if sha == "" {
				sha = q.Get("head_sha")
			}
			rows = append(rows, map[string]any{"id": r.id, "run_attempt": r.attempt, "head_sha": sha, "head_branch": w.branch, "event": "push", "path": ".github/workflows/" + w.workflow, "status": r.status})
		}
		w.runReads++
		if w.onRuns != nil {
			defer w.onRuns(w, w.runReads)
		}
		return map[string]any{"total_count": len(rows), "workflow_runs": rows}, "", nil
	case strings.HasPrefix(path, "/actions/runs/") && strings.HasSuffix(path, "/jobs"):
		parts := strings.Split(path, "/") // ["", actions, runs, <id>, attempts, <n>, jobs]
		if len(parts) != 7 || parts[4] != "attempts" {
			return nil, "", xerrors.Wrapf(ghactions.ErrAPI, "想定外の path %s", path)
		}
		attempt, _ := strconv.Atoi(parts[5])
		w.jobReads++
		if w.onJobs != nil {
			defer w.onJobs(w, w.jobReads)
		}
		if w.jobsBody != "" {
			return nil, w.jobsBody, nil
		}
		js := []any{}
		for name, c := range w.jobs {
			j := map[string]any{"name": name, "status": "completed", "conclusion": c, "run_attempt": attempt}
			if c == "in_progress" {
				j = map[string]any{"name": name, "status": "in_progress", "run_attempt": attempt}
			}
			js = append(js, j)
		}
		return map[string]any{"total_count": len(js), "jobs": js}, "", nil
	case path == "/pulls/"+strconv.Itoa(testPR):
		w.pullReads++
		if w.pullAfter != nil && w.pullReads > 1 {
			return w.pullAfter, "", nil
		}
		return w.pull, "", nil
	}
	return nil, "", xerrors.Wrapf(ghactions.ErrAPI, "想定外の path %s", path)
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
