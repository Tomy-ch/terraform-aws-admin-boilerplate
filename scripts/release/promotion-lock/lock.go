package main

import (
	"net/url"
	"regexp"
	"strconv"

	"scripts/lib/ghactions"
	"scripts/lib/xerrors"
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
	// artifactNameExpr は、gate の workflow が artifact を上げるときの名前の式。check の readArtifact は、その式が
	// 評価された値（artifactPrefix と attempt）を探す。
	artifactNameExpr = artifactPrefix + "${{ github.run_attempt }}"
	// recoveryRunName は、承認の workflow の run-name の式。recoveryTitle は、その式が評価された値を読む。
	recoveryRunName = "admin-recovery base=${{ inputs.base }} run=${{ inputs.run }} attempt=${{ inputs.attempt }} pr=${{ inputs.pr }} head=${{ inputs.head }}"
	// lockFile は、artifact の中の判定の組のファイル。
	lockFile = "promotion-lock.json"
	lockEnv  = "admin"
)

// applyJobs は、apply の run が成功とみなされるのに、最新の attempt で success であるべき job。
var applyJobs = []string{"apply-admin-identity", "apply-admin-workload"}

// api・getter・workflowRun は、GitHub の REST の読み手（scripts/lib/ghactions）。
type (
	api         = ghactions.API
	getter      = ghactions.Getter
	workflowRun = ghactions.Run
)

var (
	errAPI  = ghactions.ErrAPI
	fullSHA = ghactions.FullSHA
	errLock = xerrors.New("admin への昇格を受け付けません")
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

// latestApply は、branch の sha に対応する唯一の push の apply の run の、最新の attempt を返します。run が0件か2件以上なら
// 受け付けない。
func latestApply(a api, branch, sha string) (applyAttempt, error) {
	at, err := ghactions.LatestApply(a, applyWorkflow, branch, sha, applyJobs)
	switch {
	case xerrors.Is(err, ghactions.ErrNoApply), xerrors.Is(err, ghactions.ErrManyApplies):
		return applyAttempt{}, xerrors.Wrapf(errLock, "%s の %s の push の apply の run が1件ではありません: %v", branch, sha, err)
	case err != nil:
		return applyAttempt{}, err
	}
	return applyAttempt{attemptRef: attemptRef{RunID: at.RunID, Attempt: at.Attempt, HeadSHA: at.HeadSHA}, Completed: at.Completed, Successful: at.Successful}, nil
}

// openPulls は、branch を宛先にする open な Pull Request を読みます。
func openPulls(a api, branch string) ([]pull, error) {
	var ps []pull
	if err := a.One("/pulls?"+url.Values{"state": {"open"}, "base": {branch}, "per_page": {"100"}}.Encode(), &ps); err != nil {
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
	rs, err := ghactions.Runs(a, recoveryWorkflow, url.Values{"event": {"workflow_dispatch"}, "status": {"success"}})
	if err != nil {
		return false, err
	}
	n := 0
	for _, r := range rs {
		ok, err := ownerApproval(r, owner, failed, base, pr, head)
		if err != nil {
			return false, err
		}
		if ok {
			n++
		}
	}
	if n > 1 {
		return false, xerrors.Wrapf(errLock, "回復の承認が %d 件あります（1件であるべき）", n)
	}
	return n == 1, nil
}

// ownerApproval は、承認の run r が、base・run・attempt・Pull Request・head の一致する、所有者 owner の起動した成功した
// 承認であるときだけ真を返します。照らすのに要る欄を読めなければ errAPI です。
func ownerApproval(r ghactions.Run, owner string, failed applyAttempt, base string, pr int, head string) (bool, error) {
	if r.DisplayTitle == "" {
		return false, xerrors.Wrapf(errAPI, "回復の承認の run %d の run-name を読めません", r.ID)
	}
	m := recoveryTitle.FindStringSubmatch(r.DisplayTitle)
	if m == nil || m[1] != base || m[2] != strconv.FormatInt(failed.RunID, 10) || m[3] != strconv.Itoa(failed.Attempt) ||
		m[4] != strconv.Itoa(pr) || m[5] != head {
		return false, nil
	}
	if r.Event == "" || r.Conclusion == "" {
		return false, xerrors.Wrapf(errAPI, "回復の承認の run %d の event か結論を読めません", r.ID)
	}
	if r.Event != "workflow_dispatch" || r.Status != "completed" || r.Conclusion != "success" {
		return false, nil
	}
	if r.Actor == nil || r.Actor.Login == "" {
		return false, xerrors.Wrapf(errAPI, "回復の承認の run %d の起動した人を読めません", r.ID)
	}
	return r.Actor.Login == owner, nil
}

// noActiveApply は、apply の workflow に、完了していない run が無いことを確かめます（M4）。since 以降に作られた run を状態で
// 絞らずに1つの一覧として読み、各行の status を見る（状態ごとに分けて問うと、問いの間に状態を移った run を見落とす）。
// それより前に作られた run は、状態ごとの問いで、run が進む向きの順に拾う。
func noActiveApply(a api, since string) error {
	rs, err := ghactions.Runs(a, applyWorkflow, url.Values{"created": {">=" + since}})
	if err != nil {
		return err
	}
	for _, r := range rs {
		if r.Status != "completed" {
			return xerrors.Wrapf(errLock, "apply の run %d が %s です。終わってから受け付けます", r.ID, r.Status)
		}
	}
	for _, s := range activeStatuses {
		rs, err := ghactions.Runs(a, applyWorkflow, url.Values{"status": {s}})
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
