package main

import (
	"fmt"
	"regexp"
	"strconv"
	"time"

	"terraform-aws-boilerplate/scripts/lib/branchdecl"
	"terraform-aws-boilerplate/scripts/lib/requiredchecks"
	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

// sandbox の apply の workflow の形（.github/workflows/README.md の「sandbox の apply の job」）。形は oidc-job-lint と
// required-check-lint が workflow の側で見る。
const (
	workflowPath = ".github/workflows/terraform-apply-sandbox.yaml"
	// actionsApp は、Actions が作る deployment と job の記録の主体。
	actionsApp = "github-actions"
	dependabot = "dependabot[bot]"
	// runnerWindow は、job が作られてから終わるまでの上限。GitHub は24時間を超えて待つ job を取り消し、1つの job の実行を
	// 6時間までに限る。
	runnerWindow = 30 * time.Hour
)

// root は、sandbox の1つの root の apply。job は workflow の job の id、step は apply の step の名前の頭、role は
// environment の名前の接尾辞（<env>-<role>）。
type root struct {
	job  string
	step string
	role string
}

var (
	identity = root{job: "apply-sandbox-identity", step: "Apply the identity root", role: "apply-identity"}
	workload = root{job: "apply-sandbox-workload", step: "Apply the workload root", role: "apply"}
	// refusalSteps は、apply の job が資格情報の前に持つ拒否の step の名前（.github/workflows/terraform-apply-sandbox.yaml）。
	refusalSteps = []string{"Refuse untrusted Pull Requests", "Refuse stale commits"}
	gateJobs     = requiredchecks.SandboxGateJobs
)

var (
	errRecord = xerrors.New("apply の記録を一意に読めません")
	// stepRecord は、apply の step の名前が持つ Pull Request の記録。値は GitHub が event から入れる。
	stepRecord = regexp.MustCompile(`^(Apply the (?:identity|workload) root) for pull request ([1-9][0-9]*) from (\S+) to (\S+) at ([0-9a-f]{40})$`)
	jobURL     = regexp.MustCompile(`^https://github\.com/([A-Za-z0-9-]+/[A-Za-z0-9._-]+)/actions/runs/([0-9]+)/job/([0-9]+)$`)
	fullSHA    = regexp.MustCompile(`^[0-9a-f]{40}$`)
)

// input は、照合の入力。
type input struct {
	repo     string // owner/repo
	repoID   int64
	headSHA  string
	branches branchdecl.Branches
}

// source は、照合で特定した成功元。
type source struct {
	pr       int
	base     string
	head     string
	sha      string
	runID    int64
	attempt  int
	identity int64
	workload int64
}

// outcome は照合の結果。found が偽なら、有効な成功は無い（reason がその理由）。
type outcome struct {
	found  bool
	reason string
	src    source
}

type deployment struct {
	ID          int64     `json:"id"`
	SHA         string    `json:"sha"`
	Ref         string    `json:"ref"`
	Environment string    `json:"environment"`
	CreatedAt   time.Time `json:"created_at"`
	App         *struct {
		Slug string `json:"slug"`
	} `json:"performed_via_github_app"`
}

type deploymentStatus struct {
	LogURL string `json:"log_url"`
}

type step struct {
	Name        string     `json:"name"`
	Conclusion  *string    `json:"conclusion"`
	StartedAt   *time.Time `json:"started_at"`
	CompletedAt *time.Time `json:"completed_at"`
}

type job struct {
	ID          int64      `json:"id"`
	RunID       int64      `json:"run_id"`
	RunAttempt  int        `json:"run_attempt"`
	HeadSHA     string     `json:"head_sha"`
	Name        string     `json:"name"`
	Status      string     `json:"status"`
	Conclusion  *string    `json:"conclusion"`
	StartedAt   *time.Time `json:"started_at"`
	CompletedAt *time.Time `json:"completed_at"`
	Steps       []step     `json:"steps"`
}

type repoRef struct {
	ID int64 `json:"id"`
}

type attemptRun struct {
	ID             int64    `json:"id"`
	RunAttempt     int      `json:"run_attempt"`
	Path           string   `json:"path"`
	Event          string   `json:"event"`
	HeadSHA        string   `json:"head_sha"`
	HeadBranch     string   `json:"head_branch"`
	Repository     *repoRef `json:"repository"`
	HeadRepository *repoRef `json:"head_repository"`
	Actor          *struct {
		Login string `json:"login"`
	} `json:"actor"`
	TriggeringActor *struct {
		Login string `json:"login"`
	} `json:"triggering_actor"`
}

type pull struct {
	Number int `json:"number"`
	Base   struct {
		Ref string `json:"ref"`
	} `json:"base"`
	Head struct {
		Ref  string   `json:"ref"`
		Repo *repoRef `json:"repo"`
	} `json:"head"`
	User *struct {
		Login string `json:"login"`
	} `json:"user"`
}

// started は、job の記録で、apply の step が開始されたか（開始時刻があり skipped でない）と、その step を返します。
// apply の step は、名前が r.step か、Pull Request の記録を持つ r.step の形のものだけである。step の記録が無く取り消された
// job は、job の終わりの時刻に始めたとみなす。ほかに apply の step を持たない記録は、開始の有無を決められないので
// errRecord を返す。
func started(j job, r root) (step, bool, error) {
	if len(j.Steps) == 0 {
		// 取り消された job の step の記録が無いときは、apply を始めたかを決められない。古い成功を使わない側へ倒し、
		// job の終わりの時刻（始めえた最も遅い時刻）に apply を始めたとみなす（成功元にはならない）。
		if j.Status == "completed" && j.Conclusion != nil && *j.Conclusion == "cancelled" && j.CompletedAt != nil {
			return step{Name: r.step, Conclusion: j.Conclusion, StartedAt: j.CompletedAt, CompletedAt: j.CompletedAt}, true, nil
		}
		return step{}, false, xerrors.Wrapf(errRecord, "job %d に step の記録がありません", j.ID)
	}
	var found []step
	for _, s := range j.Steps {
		if s.Name == r.step {
			found = append(found, s)
			continue
		}
		if m := stepRecord.FindStringSubmatch(s.Name); m != nil && m[1] == r.step {
			found = append(found, s)
		}
	}
	if len(found) != 1 {
		return step{}, false, xerrors.Wrapf(errRecord, "job %d の apply の step が %d 個です", j.ID, len(found))
	}
	s := found[0]
	if s.Conclusion != nil && *s.Conclusion == "skipped" {
		return s, false, nil
	}
	if s.StartedAt == nil {
		if s.Conclusion == nil && j.Status != "completed" {
			return s, false, nil // まだ始まっていない
		}
		return step{}, false, xerrors.Wrapf(errRecord, "job %d の apply の step に開始時刻がありません", j.ID)
	}
	return s, true, nil
}

// latestStarted は、environment の deployment を新しい順にたどり、apply の step の開始の時刻が最も新しい job を返します。
// 開始した job が1つも無ければ ok が偽。deployment は job の開始の前に Actions が作るので、作成の時刻が job の開始より
// 後の deployment（API で後から作ったもの）は記録として読まない。job は作られてから runnerWindow のうちに終わるので、
// 最新の開始より runnerWindow 以上前に作られた deployment の job は、それより後に apply を始めておらず、その時刻まで
// 走ってもいない。そこで走査を止める。concurrency の group による直列は前提にしない。最新の開始の時刻が2つあれば順を
// 決められないので errRecord。最新より前に始まった apply が最新の開始の時刻まで走っていれば（同じ時刻も、終わりの時刻が
// 無いときも）、overlap に、その job を返す。
func latestStarted(a api, in input, environment string, r root) (latest job, ok bool, overlap *job, err error) {
	type run struct {
		j  job
		st step
	}
	seen := map[int64]bool{}
	u := a.deploymentsURL(environment)
	var runs []run
	var latestAt time.Time
	found := -1
	for u != "" {
		var page []deployment
		next, err := a.getJSON(u, &page)
		if err != nil {
			return job{}, false, nil, err
		}
		for _, d := range page {
			if found >= 0 && d.CreatedAt.Before(latestAt.Add(-runnerWindow)) {
				next = ""
				break
			}
			j, err := deploymentJob(a, in, d, environment, r)
			if err != nil {
				return job{}, false, nil, err
			}
			if seen[j.ID] {
				return job{}, false, nil, xerrors.Wrapf(errRecord, "job %d を指す deployment が2つあります", j.ID)
			}
			seen[j.ID] = true
			st, started, err := started(j, r)
			if err != nil {
				return job{}, false, nil, err
			}
			if !started {
				continue
			}
			runs = append(runs, run{j, st})
			if found < 0 || st.StartedAt.After(latestAt) {
				found, latestAt = len(runs)-1, *st.StartedAt
			}
		}
		u = next
	}
	if found < 0 {
		return job{}, false, nil, nil
	}
	for i, x := range runs {
		if i == found {
			continue
		}
		if x.st.StartedAt.Equal(latestAt) {
			return job{}, false, nil, xerrors.Wrapf(errRecord, "%s で、最新の apply の開始の時刻が2つあります", environment)
		}
		if x.st.CompletedAt == nil || !x.st.CompletedAt.Before(latestAt) {
			o := x.j
			overlap = &o
		}
	}
	return runs[found].j, true, overlap, nil
}

// deploymentJob は、deployment の status が指す job の記録を読み、deployment と job の記録が同じ apply を指すことを
// 確かめます。
func deploymentJob(a api, in input, d deployment, environment string, r root) (job, error) {
	if d.App == nil || d.App.Slug != actionsApp {
		return job{}, xerrors.Wrapf(errRecord, "deployment %d は Actions が作ったものではありません", d.ID)
	}
	if d.Environment != environment {
		return job{}, xerrors.Wrapf(errRecord, "deployment %d の environment が %q です", d.ID, d.Environment)
	}
	var statuses []deploymentStatus
	if err := a.one(fmt.Sprintf("/deployments/%d/statuses?per_page=100", d.ID), &statuses); err != nil {
		return job{}, err
	}
	logURL := ""
	for _, s := range statuses {
		switch {
		case s.LogURL == "":
		case logURL == "":
			logURL = s.LogURL
		case logURL != s.LogURL:
			return job{}, xerrors.Wrapf(errRecord, "deployment %d の status が別々の job を指します", d.ID)
		}
	}
	m := jobURL.FindStringSubmatch(logURL)
	if m == nil {
		return job{}, xerrors.Wrapf(errRecord, "deployment %d の status の log_url を job として読めません（%q）", d.ID, logURL)
	}
	same, err := a.sameRepo(in, m[1])
	if err != nil {
		return job{}, err
	}
	if !same {
		return job{}, xerrors.Wrapf(errRecord, "deployment %d の status の log_url が別のリポジトリ %q を指します", d.ID, m[1])
	}
	jobID, err1 := strconv.ParseInt(m[3], 10, 64)
	runID, err2 := strconv.ParseInt(m[2], 10, 64)
	if err1 != nil || err2 != nil {
		return job{}, xerrors.Wrapf(errRecord, "deployment %d の log_url の id を読めません", d.ID)
	}
	var j job
	if err := a.one(fmt.Sprintf("/actions/jobs/%d", jobID), &j); err != nil {
		return job{}, err
	}
	switch {
	case j.ID != jobID || j.RunID != runID:
		return job{}, xerrors.Wrapf(errRecord, "job %d の記録が log_url と合いません", jobID)
	case j.Name != r.job:
		return job{}, xerrors.Wrapf(errRecord, "%s の deployment %d が job %q を指します", environment, d.ID, j.Name)
	case j.HeadSHA != d.SHA:
		return job{}, xerrors.Wrapf(errRecord, "deployment %d と job %d の commit が違います", d.ID, jobID)
	case j.StartedAt == nil:
		return job{}, xerrors.Wrapf(errRecord, "job %d に開始時刻がありません", jobID)
	case d.CreatedAt.After(*j.StartedAt):
		return job{}, xerrors.Wrapf(errRecord, "deployment %d が job %d の開始より後に作られています", d.ID, jobID)
	case j.CompletedAt != nil && j.CompletedAt.Before(*j.StartedAt):
		return job{}, xerrors.Wrapf(errRecord, "job %d の終わりの時刻が開始より前です", jobID)
	}
	return j, nil
}

// verify は、照合する run の head の commit について、ADR-0601 決定4 の信頼できる成功を探します。記録を読み切れない
// ときは error を返し、読み切って成功が無いときは found が偽の outcome を返す。
func verify(a api, in input) (outcome, error) {
	env := in.branches.ValidationEnv()
	if env == "" {
		return outcome{}, xerrors.Wrap(errRecord, "branches.json に検証の器の env がありません")
	}
	id, idOK, idOverlap, err := latestStarted(a, in, env+"-"+identity.role, identity)
	if err != nil {
		return outcome{}, err
	}
	wl, wlOK, wlOverlap, err := latestStarted(a, in, env+"-"+workload.role, workload)
	if err != nil {
		return outcome{}, err
	}
	if !idOK || !wlOK {
		return outcome{reason: "apply を開始した記録がありません"}, nil
	}
	for _, o := range []*job{idOverlap, wlOverlap} {
		if o != nil {
			return outcome{reason: fmt.Sprintf("job %d（%s）の apply が、最後の apply の開始の時刻まで走っています", o.ID, o.Name)}, nil
		}
	}
	if id.RunID != wl.RunID || id.RunAttempt != wl.RunAttempt {
		return outcome{reason: fmt.Sprintf("最後の identity root の apply（run %d・attempt %d）と workload root の apply（run %d・attempt %d）が別の run です", id.RunID, id.RunAttempt, wl.RunID, wl.RunAttempt)}, nil
	}
	if reason := sourceJobs(id, wl, in.headSHA); reason != "" {
		return outcome{reason: reason}, nil
	}
	rec, reason := records(id, wl)
	if reason != "" {
		return outcome{reason: reason}, nil
	}
	if reason, err := attemptChecks(a, in, id.RunID, id.RunAttempt, rec); err != nil || reason != "" {
		return outcome{reason: reason}, err
	}
	if reason, err := pullChecks(a, in, rec); err != nil || reason != "" {
		return outcome{reason: reason}, err
	}
	rec.runID, rec.attempt, rec.identity, rec.workload = id.RunID, id.RunAttempt, id.ID, wl.ID
	return outcome{found: true, src: rec}, nil
}

// sourceJobs は、最後の2つの apply が、どちらも成功し、照合する commit を当て、拒否の step を通り、identity の apply が
// 終わった後に workload の apply を始めたかを見ます。満たさなければ理由を返す。
func sourceJobs(id, wl job, headSHA string) string {
	for _, x := range []struct {
		j job
		r root
	}{{id, identity}, {wl, workload}} {
		j := x.j
		if j.Status != "completed" || j.Conclusion == nil || *j.Conclusion != "success" {
			return fmt.Sprintf("最後の apply の job %d（%s）が成功していません", j.ID, j.Name)
		}
		if j.HeadSHA != headSHA {
			return fmt.Sprintf("最後の apply の job %d の commit %s は、照合する commit ではありません", j.ID, j.HeadSHA)
		}
		applied, _, _ := started(j, x.r)
		for _, name := range refusalSteps {
			if !refused(j, name, applied) {
				return fmt.Sprintf("最後の apply の job %d の %s が、apply の前に成功していません", j.ID, name)
			}
		}
	}
	idStep, _, _ := started(id, identity)
	wlStep, _, _ := started(wl, workload)
	if idStep.Conclusion == nil || *idStep.Conclusion != "success" || wlStep.Conclusion == nil || *wlStep.Conclusion != "success" {
		return "最後の apply の step が成功していません"
	}
	if idStep.CompletedAt == nil || idStep.CompletedAt.Before(*idStep.StartedAt) || wlStep.StartedAt.Before(*idStep.CompletedAt) {
		return "workload root の apply が identity root の apply の終わった後に始まっていません"
	}
	if wlStep.CompletedAt == nil || wlStep.CompletedAt.Before(*wlStep.StartedAt) {
		return "workload root の apply の終わりの時刻を確かめられません"
	}
	return ""
}

// refused は、job の記録に、名前が name の step がちょうど1つあり、成功して、apply の step が始まる前に終わったかを返します。
func refused(j job, name string, applied step) bool {
	var found []step
	for _, s := range j.Steps {
		if s.Name == name {
			found = append(found, s)
		}
	}
	if len(found) != 1 {
		return false
	}
	s := found[0]
	return s.Conclusion != nil && *s.Conclusion == "success" && s.StartedAt != nil && s.CompletedAt != nil && applied.StartedAt != nil &&
		!s.CompletedAt.Before(*s.StartedAt) && !s.CompletedAt.After(*applied.StartedAt)
}

// records は、2つの apply の step の名前が持つ Pull Request の記録を読み、同じであることを確かめます。
func records(id, wl job) (source, string) {
	var got []source
	for _, x := range []struct {
		j job
		r root
	}{{id, identity}, {wl, workload}} {
		s, _, _ := started(x.j, x.r)
		m := stepRecord.FindStringSubmatch(s.Name)
		if m == nil {
			return source{}, fmt.Sprintf("job %d の apply の step が Pull Request の記録を持ちません", x.j.ID)
		}
		n, err := strconv.Atoi(m[2])
		if err != nil {
			return source{}, fmt.Sprintf("job %d の Pull Request の番号を読めません", x.j.ID)
		}
		if m[5] != x.j.HeadSHA {
			return source{}, fmt.Sprintf("job %d の記録の commit が job の commit と違います", x.j.ID)
		}
		got = append(got, source{pr: n, head: m[3], base: m[4], sha: m[5]})
	}
	if got[0] != got[1] {
		return source{}, "2つの apply の step の Pull Request の記録が違います"
	}
	return got[0], ""
}

// attemptChecks は、成功元の attempt が、この workflow を同じリポジトリの Pull Request が起動したもので、前提の job が
// すべて成功したことを確かめます。
func attemptChecks(a api, in input, runID int64, attempt int, rec source) (string, error) {
	var r attemptRun
	if err := a.one(fmt.Sprintf("/actions/runs/%d/attempts/%d", runID, attempt), &r); err != nil {
		return "", err
	}
	switch {
	case r.ID != runID || r.RunAttempt != attempt:
		return "", xerrors.Wrapf(errRecord, "run %d・attempt %d の記録が合いません", runID, attempt)
	case r.Path != workflowPath:
		return fmt.Sprintf("成功元の run の workflow が %q です", r.Path), nil
	case r.Event != "pull_request":
		return fmt.Sprintf("成功元の run の起動が %q です", r.Event), nil
	case r.HeadSHA != in.headSHA:
		return "成功元の run の commit が照合する commit ではありません", nil
	case r.Repository == nil || r.Repository.ID != in.repoID || r.HeadRepository == nil || r.HeadRepository.ID != in.repoID:
		return "成功元の run は同じリポジトリの Pull Request のものではありません", nil
	case r.Actor == nil || r.Actor.Login == dependabot || r.TriggeringActor == nil || r.TriggeringActor.Login == dependabot:
		return "成功元の run の起動者を確かめられないか、Dependabot です", nil
	case !in.branches.IsLine(r.HeadBranch):
		return fmt.Sprintf("成功元の run の head の branch %q は線ではありません", r.HeadBranch), nil
	case r.HeadBranch != rec.head:
		return fmt.Sprintf("成功元の run の head の branch %q が、apply の step の記録の head %q と違います", r.HeadBranch, rec.head), nil
	}
	var page struct {
		TotalCount int   `json:"total_count"`
		Jobs       []job `json:"jobs"`
	}
	if err := a.one(fmt.Sprintf("/actions/runs/%d/attempts/%d/jobs?per_page=100", runID, attempt), &page); err != nil {
		return "", err
	}
	if page.TotalCount != len(page.Jobs) {
		return "", xerrors.Wrapf(errRecord, "run %d・attempt %d の job を読み切れません（%d 件のうち %d 件）", runID, attempt, page.TotalCount, len(page.Jobs))
	}
	for _, name := range gateJobs {
		n := 0
		for _, j := range page.Jobs {
			if j.Name != name {
				continue
			}
			n++
			if j.Conclusion == nil || *j.Conclusion != "success" {
				return fmt.Sprintf("成功元の attempt の %s が成功していません", name), nil
			}
		}
		if n != 1 {
			return fmt.Sprintf("成功元の attempt の %s が %d 件です", name, n), nil
		}
	}
	return "", nil
}

// pullChecks は、記録の Pull Request が、宣言の線から env を持つデプロイブランチへの、同じリポジトリの、Dependabot が
// 作成したものでない Pull Request であることを確かめます。
func pullChecks(a api, in input, rec source) (string, error) {
	var p pull
	if err := a.one(fmt.Sprintf("/pulls/%d", rec.pr), &p); err != nil {
		return "", err
	}
	if p.Number != rec.pr {
		return "", xerrors.Wrapf(errRecord, "Pull Request #%d の記録が合いません", rec.pr)
	}
	if _, ok := in.branches.DeployForBranch(p.Base.Ref); !ok || p.Base.Ref != rec.base {
		return fmt.Sprintf("Pull Request #%d の base %q は、記録の base か env を持つデプロイブランチではありません", rec.pr, p.Base.Ref), nil
	}
	if p.Head.Ref != rec.head || !in.branches.IsLine(p.Head.Ref) {
		return fmt.Sprintf("Pull Request #%d の head %q は、記録の head か線ではありません", rec.pr, p.Head.Ref), nil
	}
	if p.Head.Repo == nil || p.Head.Repo.ID != in.repoID {
		return fmt.Sprintf("Pull Request #%d は fork のものです", rec.pr), nil
	}
	if p.User == nil || p.User.Login == dependabot {
		return fmt.Sprintf("Pull Request #%d の作成者を確かめられないか、Dependabot です", rec.pr), nil
	}
	if !fullSHA.MatchString(rec.sha) {
		return "", xerrors.Wrapf(errRecord, "記録の commit %q は完全な SHA ではありません", rec.sha)
	}
	return "", nil
}
