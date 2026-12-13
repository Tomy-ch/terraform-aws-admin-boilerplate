package main

import (
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

// admin の昇格の受付の形（ADR-0603 決定40〜42、ADR-0601 決定19）。
const (
	// applyWorkflow は、admin への push で apply を走らせる workflow。
	applyWorkflow = "terraform-apply.yaml"
	// gateWorkflow は、admin 宛の Pull Request の出所の検査と plan の workflow。
	gateWorkflow = "deploy-gate-admin.yaml"
	// gateJob は、この道具の gate を走らせる required の job。
	gateJob          = "deploy-source-check-admin"
	recoveryWorkflow = "admin-recovery-approve.yaml"
	// artifactPrefix は、gate の run が上げる、判定の組の artifact の名前の頭。後ろに run の attempt を付ける。
	artifactPrefix = "promotion-lock-"
	// lockFile は、artifact の中の判定の組のファイル。
	lockFile = "promotion-lock.json"
	lockEnv  = "admin"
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
	TotalCount *int           `json:"total_count"`
	Runs       *[]workflowRun `json:"workflow_runs"`
}

type jobsPage struct {
	TotalCount *int `json:"total_count"`
	Jobs       *[]struct {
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

// runs は、workflow の run の一覧を、すべての頁を読んで返します。次の読み切れない応答は失敗にする: workflow_runs か
// total_count が無い、頁の間で total_count が変わる、同じ run が2回現れる、件数が total_count と合わない、次の頁の URL が
// 同じ一覧の問いでない・既に読んだ URL である・行の無い頁や件数に達した後に次の頁がある、id・attempt・path・status の
// 欠けた行。GitHub は次の頁を /repositories/<id>/ の形で返すことがあり、id が同じリポジトリのものなら同じ一覧と読む。
func runs(a api, workflow string, q url.Values) ([]workflowRun, error) {
	q.Set("per_page", "100")
	rel := "/actions/workflows/" + workflow + "/runs?"
	path := rel + q.Encode()
	prefix := a.base + rel
	idPrefix := ""
	first := q.Encode()
	var all []workflowRun
	seen, visited := map[int64]bool{}, map[string]bool{}
	total := -1
	for u := a.base + path; u != ""; {
		if idPrefix == "" && a.root != "" && strings.HasPrefix(u, a.root+"/repositories/") {
			b, err := a.idBase()
			if err != nil {
				return nil, err
			}
			idPrefix = b + rel
		}
		same := samePagedQuery(u, prefix, first) || (idPrefix != "" && samePagedQuery(u, idPrefix, first))
		if visited[u] || !same {
			return nil, xerrors.Wrapf(errAPI, "%s の次の頁の URL を使えません: %s", path, u)
		}
		visited[u] = true
		var p runsPage
		next, err := a.page(u, &p)
		if err != nil {
			return nil, err
		}
		if p.TotalCount == nil || p.Runs == nil || (total >= 0 && *p.TotalCount != total) {
			return nil, xerrors.Wrapf(errAPI, "%s の run の一覧の形が違います", path)
		}
		total = *p.TotalCount
		for _, r := range *p.Runs {
			if r.ID < 1 || r.RunAttempt < 1 || r.Path != ".github/workflows/"+workflow || r.Status == "" || seen[r.ID] {
				return nil, xerrors.Wrapf(errAPI, "%s の run %d の記録が欠けているか重なっています", path, r.ID)
			}
			seen[r.ID] = true
			all = append(all, r)
		}
		if next != "" && (len(*p.Runs) == 0 || len(all) >= total) {
			return nil, xerrors.Wrapf(errAPI, "%s が、読み切った後か行の無い頁で次の頁を示します", path)
		}
		u = next
	}
	if total != len(all) {
		return nil, xerrors.Wrapf(errAPI, "%s の run の一覧を読み切れません（%d 件のうち %d 件）", path, total, len(all))
	}
	return all, nil
}

// samePagedQuery は、u が prefix の一覧の URL で、頁の番号（page）を除く問いが first と同じかを返します。
func samePagedQuery(u, prefix, first string) bool {
	if !strings.HasPrefix(u, prefix) {
		return false
	}
	parsed, err := url.Parse(u)
	if err != nil || parsed.Fragment != "" || strings.Contains(u, "#") {
		return false
	}
	q, err := url.ParseQuery(parsed.RawQuery)
	if err != nil {
		return false
	}
	q.Del("page")
	return q.Encode() == first
}

// latestApply は、branch の sha に対応する唯一の push の apply の run の、最新の attempt を返します。
func latestApply(a api, branch, sha string) (applyAttempt, error) {
	rs, err := runs(a, applyWorkflow, url.Values{"event": {"push"}, "branch": {branch}, "head_sha": {sha}})
	if err != nil {
		return applyAttempt{}, err
	}
	if len(rs) != 1 {
		return applyAttempt{}, xerrors.Wrapf(errLock, "%s の %s の push の apply の run が %d 件です（1件であるべき）", branch, sha, len(rs))
	}
	r := rs[0]
	if r.HeadSHA != sha || r.Event != "push" || r.HeadBranch != branch {
		return applyAttempt{}, xerrors.Wrapf(errAPI, "apply の run %d の記録が問いと合いません", r.ID)
	}
	at := applyAttempt{attemptRef: attemptRef{RunID: r.ID, Attempt: r.RunAttempt, HeadSHA: r.HeadSHA}, Completed: r.Status == "completed"}
	if !at.Completed {
		return at, nil
	}
	at.Successful = true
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

// soleOpen は、branch を宛先にする open な Pull Request が pr の1件だけで、その pr が draft でなく、今の head が head で
// あることを確かめます（L3・M5）。
func soleOpen(a api, branch string, pr int, head string) error {
	ps, err := openPulls(a, branch)
	if err != nil {
		return err
	}
	var others []int
	self := false
	for _, p := range ps {
		switch {
		case p.Number == pr && *p.Draft:
			return xerrors.Wrapf(errLock, "#%d は draft です", pr)
		case p.Number == pr && p.Head.SHA != head:
			return xerrors.Wrapf(errLock, "#%d の今の head は %s で、判定する head %s と違います", pr, p.Head.SHA, head)
		case p.Number == pr:
			self = true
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

// recoveryApproved は、base・run・attempt・Pull Request・head が一致する成功した承認の run を、所有者がちょうど1件起動した
// ときだけ真を返します。
func recoveryApproved(a api, owner string, failed applyAttempt, base string, pr int, head string) (bool, error) {
	rs, err := runs(a, recoveryWorkflow, url.Values{"event": {"workflow_dispatch"}, "status": {"success"}})
	if err != nil {
		return false, err
	}
	n := 0
	for _, r := range rs {
		if r.DisplayTitle == "" {
			return false, xerrors.Wrapf(errAPI, "回復の承認の run %d の run-name を読めません", r.ID)
		}
		m := recoveryTitle.FindStringSubmatch(r.DisplayTitle)
		if m == nil || m[1] != base || m[2] != strconv.FormatInt(failed.RunID, 10) || m[3] != strconv.Itoa(failed.Attempt) ||
			m[4] != strconv.Itoa(pr) || m[5] != head {
			continue
		}
		if r.Event == "" || r.Conclusion == "" {
			return false, xerrors.Wrapf(errAPI, "回復の承認の run %d の event か結論を読めません", r.ID)
		}
		if r.Event != "workflow_dispatch" || r.Status != "completed" || r.Conclusion != "success" {
			continue
		}
		if r.Actor == nil || r.Actor.Login == "" {
			return false, xerrors.Wrapf(errAPI, "回復の承認の run %d の起動した人を読めません", r.ID)
		}
		if r.Actor.Login == owner {
			n++
		}
	}
	if n > 1 {
		return false, xerrors.Wrapf(errLock, "回復の承認が %d 件あります（1件であるべき）", n)
	}
	return n == 1, nil
}

// noActiveApply は、apply の workflow に、完了していない run が無いことを確かめます（M4）。since 以降に作られた run を状態で
// 絞らずに1つの一覧として読み、各行の status を見る（状態ごとに分けて問うと、問いの間に状態を移った run を見落とす）。
// それより前に作られた run は、状態ごとの問いで、run が進む向きの順に拾う。
func noActiveApply(a api, since string) error {
	rs, err := runs(a, applyWorkflow, url.Values{"created": {">=" + since}})
	if err != nil {
		return err
	}
	for _, r := range rs {
		if r.Status != "completed" {
			return xerrors.Wrapf(errLock, "apply の run %d が %s です。終わってから受け付けます", r.ID, r.Status)
		}
	}
	for _, s := range activeStatuses {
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

// activeStatuses は、完了していない run の状態（GitHub の REST の status の値）を、run が進む向きの順に並べたもの。前から
// 問えば、問いの間に先の状態へ進んだ run も後の問いで拾える。
var activeStatuses = []string{"requested", "queued", "waiting", "pending", "in_progress"}
