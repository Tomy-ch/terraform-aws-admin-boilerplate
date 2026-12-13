package main

import (
	"net/url"
	"regexp"
	"strconv"

	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

// admin の昇格の受付の形（ADR-0603 の admin の受付の決定、ADR-0601 決定19）。workflow の形は oidc-job-lint が見る。
const (
	// applyWorkflow は、admin への push で apply を走らせる workflow。
	applyWorkflow = "terraform-apply.yaml"
	// gateWorkflow は、admin 宛の Pull Request の出所の検査と plan の workflow。
	gateWorkflow = "deploy-gate-admin.yaml"
	// gateJob は、この道具の gate を走らせる required の job。
	gateJob = "deploy-source-check-admin"
	// recoveryWorkflow は、apply の失敗の後の回復の昇格を、所有者が1回だけ承認する workflow。
	recoveryWorkflow = "admin-recovery-approve.yaml"
	// artifactPrefix は、gate の run が上げる、判定の組の artifact の名前の頭。後ろに run の attempt を付ける。
	artifactPrefix = "promotion-lock-"
	// lockFile は、artifact の中の判定の組のファイル。
	lockFile = "promotion-lock.json"
	// lockEnv は、受付を直列にする env。
	lockEnv = "admin"
)

// applyJobs は、apply の run が成功とみなされるのに、最新の attempt で success であるべき job。
var applyJobs = []string{"apply-admin-identity", "apply-admin-workload"}

var (
	errLock = xerrors.New("admin への昇格を受け付けません")
	fullSHA = regexp.MustCompile(`^[0-9a-f]{40}$`)
	// recoveryTitle は、承認の workflow の run-name（.github/workflows/admin-recovery-approve.yaml）。
	recoveryTitle = regexp.MustCompile(`^admin-recovery base=([0-9a-f]{40}) run=([1-9][0-9]*) attempt=([1-9][0-9]*) pr=([1-9][0-9]*) head=([0-9a-f]{40})$`)
)

// attemptRef は、apply の run の1つの attempt の名指し（run・attempt・sha の一組）。
type attemptRef struct {
	RunID   int64  `json:"apply_run_id"`
	Attempt int    `json:"apply_run_attempt"`
	HeadSHA string `json:"apply_head_sha"`
}

// applyAttempt は、ある admin の sha の apply の run の最新の attempt と、その状態。
type applyAttempt struct {
	attemptRef
	Completed  bool
	Successful bool
}

// verdict は、受付で評価した組。gate が artifact と GITHUB_OUTPUT へ書き、merge-check が読む。
type verdict struct {
	PR      int    `json:"pr"`
	HeadSHA string `json:"head_sha"`
	BaseSHA string `json:"base_sha"`
	attemptRef
	Mode string `json:"mode"` // normal か recovery
}

type workflowRun struct {
	ID           int64  `json:"id"`
	RunAttempt   int    `json:"run_attempt"`
	RunNumber    int    `json:"run_number"`
	HeadSHA      string `json:"head_sha"`
	HeadBranch   string `json:"head_branch"`
	Event        string `json:"event"`
	Path         string `json:"path"`
	Status       string `json:"status"`
	Conclusion   string `json:"conclusion"`
	DisplayTitle string `json:"display_title"`
	Actor        *struct {
		Login string `json:"login"`
	} `json:"triggering_actor"`
}

type runsPage struct {
	TotalCount *int          `json:"total_count"`
	Runs       []workflowRun `json:"workflow_runs"`
}

type jobsPage struct {
	TotalCount *int `json:"total_count"`
	Jobs       []struct {
		Name       string `json:"name"`
		Status     string `json:"status"`
		Conclusion string `json:"conclusion"`
		RunAttempt int    `json:"run_attempt"`
	} `json:"jobs"`
}

type pull struct {
	Number int    `json:"number"`
	State  string `json:"state"`
	Draft  *bool  `json:"draft"`
	Head   struct {
		SHA string `json:"sha"`
	} `json:"head"`
	Base struct {
		Ref string `json:"ref"`
	} `json:"base"`
}

// tip は、deploy branch の今の先頭の sha を読みます。
func tip(a api, branch string) (string, error) {
	var ref struct {
		Object struct {
			SHA  string `json:"sha"`
			Type string `json:"type"`
		} `json:"object"`
	}
	if err := a.one("/git/ref/heads/"+url.PathEscape(branch), &ref); err != nil {
		return "", err
	}
	if ref.Object.Type != "commit" || !fullSHA.MatchString(ref.Object.SHA) {
		return "", xerrors.Wrapf(errAPI, "%s の先頭を読めません（type %q、sha %q）", branch, ref.Object.Type, ref.Object.SHA)
	}
	return ref.Object.SHA, nil
}

// runs は、1頁で読み切れる workflow の run の一覧を読みます。total_count と件数が合わなければ失敗にする。
func runs(a api, workflow string, q url.Values) ([]workflowRun, error) {
	q.Set("per_page", "100")
	var p runsPage
	path := "/actions/workflows/" + workflow + "/runs?" + q.Encode()
	if err := a.one(path, &p); err != nil {
		return nil, err
	}
	if p.TotalCount == nil || *p.TotalCount != len(p.Runs) {
		return nil, xerrors.Wrapf(errAPI, "%s の run の一覧を読み切れません", path)
	}
	return p.Runs, nil
}

// latestApply は、branch の sha の push の apply の run の最新の attempt を返します。run がちょうど1つでなければ失敗にする
// （過去の成功を選び直さない。0件は「apply が無い」で、受付を止める）。
func latestApply(a api, branch, sha string) (applyAttempt, error) {
	rs, err := runs(a, applyWorkflow, url.Values{"event": {"push"}, "branch": {branch}, "head_sha": {sha}})
	if err != nil {
		return applyAttempt{}, err
	}
	if len(rs) != 1 {
		return applyAttempt{}, xerrors.Wrapf(errLock, "%s の %s の push の apply の run が %d 件です（1件であるべき）", branch, sha, len(rs))
	}
	r := rs[0]
	if r.HeadSHA != sha || r.Event != "push" || r.HeadBranch != branch || r.RunAttempt < 1 || r.Path != ".github/workflows/"+applyWorkflow {
		return applyAttempt{}, xerrors.Wrapf(errAPI, "apply の run %d の記録が問いと合いません", r.ID)
	}
	at := applyAttempt{attemptRef: attemptRef{RunID: r.ID, Attempt: r.RunAttempt, HeadSHA: r.HeadSHA}, Completed: r.Status == "completed"}
	if !at.Completed {
		return at, nil
	}
	at.Successful = r.Conclusion == "success"
	for _, name := range applyJobs {
		ok, err := jobSucceeded(a, r.ID, r.RunAttempt, name)
		if err != nil {
			return applyAttempt{}, err
		}
		at.Successful = at.Successful && ok
	}
	return at, nil
}

// openPulls は、branch を宛先にする open な Pull Request を読みます。
func openPulls(a api, branch string) ([]pull, error) {
	var ps []pull
	if err := a.one("/pulls?"+url.Values{"state": {"open"}, "base": {branch}, "per_page": {"100"}}.Encode(), &ps); err != nil {
		return nil, err
	}
	for _, p := range ps {
		if p.Number < 1 || p.State != "open" || p.Draft == nil || p.Base.Ref != branch {
			return nil, xerrors.Wrapf(errAPI, "open な Pull Request の記録が問いと合いません（#%d）", p.Number)
		}
	}
	return ps, nil
}

// soleOpen は、branch を宛先にする open で draft でない Pull Request が pr ただ1つかを確かめます（L3・M5）。
func soleOpen(a api, branch string, pr int) error {
	ps, err := openPulls(a, branch)
	if err != nil {
		return err
	}
	var others []int
	self := false
	for _, p := range ps {
		switch {
		case p.Number == pr && !*p.Draft:
			self = true
		case p.Number == pr:
			return xerrors.Wrapf(errLock, "#%d は draft です", pr)
		default:
			others = append(others, p.Number)
		}
	}
	if !self {
		return xerrors.Wrapf(errLock, "#%d は %s を宛先にする open な Pull Request の一覧にありません", pr, branch)
	}
	if len(others) > 0 {
		return xerrors.Wrapf(errLock, "%s を宛先にする open な Pull Request が #%d のほかに在ります（%v）。1件ずつ受け付けます", branch, pr, others)
	}
	return nil
}

// recoveryApproved は、所有者が承認の workflow で、失敗した base と試行、回復の Pull Request とその head を名指して承認したかを
// 返します。名指しの5つがちょうど合い、成功し、起動した人が所有者である run が、ちょうど1つ在るときだけ真。
func recoveryApproved(a api, owner string, failed applyAttempt, base string, pr int, head string) (bool, error) {
	rs, err := runs(a, recoveryWorkflow, url.Values{"event": {"workflow_dispatch"}, "status": {"success"}})
	if err != nil {
		return false, err
	}
	n := 0
	for _, r := range rs {
		m := recoveryTitle.FindStringSubmatch(r.DisplayTitle)
		if m == nil || m[1] != base || m[2] != strconv.FormatInt(failed.RunID, 10) || m[3] != strconv.Itoa(failed.Attempt) ||
			m[4] != strconv.Itoa(pr) || m[5] != head {
			continue
		}
		if r.Event != "workflow_dispatch" || r.Status != "completed" || r.Conclusion != "success" || r.Path != ".github/workflows/"+recoveryWorkflow {
			continue
		}
		if r.Actor == nil || r.Actor.Login != owner {
			return false, xerrors.Wrapf(errLock, "回復の承認の run %d を起動したのが所有者（%s）ではありません", r.ID, owner)
		}
		n++
	}
	if n > 1 {
		return false, xerrors.Wrapf(errLock, "回復の承認が %d 件あります（1件であるべき）", n)
	}
	return n == 1, nil
}

// noActiveApply は、apply の workflow に、待機中・実行中の run が無いことを確かめます（M4）。
func noActiveApply(a api) error {
	for _, s := range []string{"queued", "in_progress", "waiting", "requested", "pending"} {
		rs, err := runs(a, applyWorkflow, url.Values{"status": {s}})
		if err != nil {
			return err
		}
		if len(rs) > 0 {
			return xerrors.Wrapf(errLock, "apply の run %d が %s です。終わってから受け付けます", rs[0].ID, s)
		}
	}
	return nil
}
