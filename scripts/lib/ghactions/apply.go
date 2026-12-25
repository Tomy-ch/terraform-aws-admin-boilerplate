package ghactions

import (
	"fmt"
	"net/url"
	"slices"

	"scripts/lib/xerrors"
)

var (
	// ErrNoApply は、sha への push の apply の run が無いこと（まだ起動していないか、push されていない）。
	ErrNoApply = xerrors.New("apply の run がありません")
	// ErrManyApplies は、sha への push の apply の run が2つ以上在り、どれを証拠にするかを決められないこと。
	ErrManyApplies = xerrors.New("apply の run が2つ以上あります")
)

// Apply は、ある sha への push の apply の run の最新の attempt と、その状態。Successful は、Completed で、かつ同じ attempt の
// 求めた job がすべて1つずつ success のとき真。run 全体の conclusion は見ない（通知の job の失敗は apply の失敗ではない）。
type Apply struct {
	RunID      int64
	Attempt    int
	HeadSHA    string
	Completed  bool
	Successful bool
}

type jobsPage struct {
	TotalCount *int      `json:"total_count"`
	Jobs       *[]jobRow `json:"jobs"`
}

type jobRow struct {
	Name       string `json:"name"`
	Status     string `json:"status"`
	Conclusion string `json:"conclusion"`
	RunAttempt int    `json:"run_attempt"`
}

// LatestApply は、workflow の、branch の sha への push で起動した唯一の run の最新の attempt を返します。run が0件なら
// [ErrNoApply]、2件以上なら [ErrManyApplies]。run の記録が問い（sha・event・branch）と合わなければ [ErrAPI]。
func LatestApply(a API, workflow, branch, sha string, jobs []string) (Apply, error) {
	if len(jobs) == 0 {
		return Apply{}, xerrors.Wrapf(ErrAPI, "%s の成功を決める job が指定されていません", workflow)
	}
	r, err := latestRun(a, workflow, branch, sha)
	if err != nil {
		return Apply{}, err
	}
	at := Apply{RunID: r.ID, Attempt: r.RunAttempt, HeadSHA: r.HeadSHA, Completed: r.Status == "completed"}
	if !at.Completed {
		return at, nil
	}
	at.Successful = true
	for _, name := range jobs {
		ok, err := JobSucceeded(a, r.ID, r.RunAttempt, name)
		if err != nil {
			return Apply{}, err
		}
		at.Successful = at.Successful && ok
	}
	return at, nil
}

// latestRun は、workflow の、branch の sha への push で起動した唯一の run を返します。誤りは [LatestApply] と同じ。
func latestRun(a API, workflow, branch, sha string) (Run, error) {
	rs, err := Runs(a, workflow, url.Values{"event": {"push"}, "branch": {branch}, "head_sha": {sha}})
	if err != nil {
		return Run{}, err
	}
	switch {
	case len(rs) == 0:
		return Run{}, xerrors.Wrapf(ErrNoApply, "%s の %s の push の %s", branch, sha, workflow)
	case len(rs) > 1:
		return Run{}, xerrors.Wrapf(ErrManyApplies, "%s の %s の push の %s が %d 件", branch, sha, workflow, len(rs))
	}
	r := rs[0]
	if r.HeadSHA != sha || r.Event != "push" || r.HeadBranch != branch {
		return Run{}, xerrors.Wrapf(ErrAPI, "apply の run %d の記録が問いと合いません", r.ID)
	}
	return r, nil
}

// 同じ attempt の job 1つの結果（[AttemptJobs]）。
const (
	JobSuccess    = "success"     // 一覧にちょうど1件在り、completed で success
	JobNotSuccess = "not-success" // 一覧にちょうど1件在り、success でない（失敗・取り消し・skip・未完了）
	JobAbsent     = "absent"      // 一覧に無い
)

// ApplyJobs は、ある sha への push の apply の run の最新の attempt と、その attempt の job ごとの結果。Jobs は Status が
// completed のときだけ読み、求めた名前ごとに JobSuccess・JobNotSuccess・JobAbsent のどれかを持つ。未完了なら nil。
type ApplyJobs struct {
	RunID   int64
	Attempt int
	HeadSHA string
	Status  string
	Jobs    map[string]string
}

// LatestApplyJobs は、[LatestApply] と同じ唯一の run の最新の attempt を読み、完了していれば、その attempt の job の一覧を
// 1回だけ読んで、jobs の名前ごとの結果を返します。
// 誤りは [LatestApply] と [AttemptJobs] と同じ。
func LatestApplyJobs(a API, workflow, branch, sha string, jobs []string) (ApplyJobs, error) {
	if len(jobs) == 0 {
		return ApplyJobs{}, xerrors.Wrapf(ErrAPI, "%s の成否を読む job が指定されていません", workflow)
	}
	r, err := latestRun(a, workflow, branch, sha)
	if err != nil {
		return ApplyJobs{}, err
	}
	out := ApplyJobs{RunID: r.ID, Attempt: r.RunAttempt, HeadSHA: r.HeadSHA, Status: r.Status}
	if r.Status != "completed" {
		return out, nil
	}
	if out.Jobs, err = AttemptJobs(a, r.ID, r.RunAttempt, jobs); err != nil {
		return ApplyJobs{}, err
	}
	return out, nil
}

// JobSucceeded は、run の attempt で、name の job が success であるかを返します。name の job が2つ以上在るか、その attempt
// が問いと違えば、どれが対象かを決められないので読めない誤りにする（承認で置き換えられる不成功と区別する）。
func JobSucceeded(a API, runID int64, attempt int, name string) (bool, error) {
	rs, err := attemptJobs(a, runID, attempt, []string{name}, false)
	if err != nil {
		return false, err
	}
	return rs[name] == JobSuccess, nil
}

// notSuccessConclusions は、完了した job の conclusion のうち、読めた不成功として数えるもの。
var notSuccessConclusions = []string{"failure", "cancelled", "skipped", "timed_out", "action_required"}

// AttemptJobs は、完了した run の attempt の job の一覧を1回読み、names の job ごとに JobSuccess・JobNotSuccess・JobAbsent を
// 返します。求めた job は completed で、conclusion が success なら JobSuccess、notSuccessConclusions のどれかなら
// JobNotSuccess で、それ以外（completed でない status、知らない conclusion）は [ErrAPI]。一覧を読み切れない、どれかの job の
// 記録が欠けている、求めた名前の job が2つ以上在るかその attempt が問いと違う、も [ErrAPI]。
func AttemptJobs(a API, runID int64, attempt int, names []string) (map[string]string, error) {
	return attemptJobs(a, runID, attempt, names, true)
}

// attemptJobs は、AttemptJobs と JobSucceeded の読み手。strict でなければ、求めた job の success でない status と
// conclusion をすべて JobNotSuccess に数える（JobSucceeded の真偽の契約）。
func attemptJobs(a API, runID int64, attempt int, names []string, strict bool) (map[string]string, error) {
	var p jobsPage
	path := fmt.Sprintf("/actions/runs/%d/attempts/%d/jobs?per_page=100", runID, attempt)
	if err := a.One(path, &p); err != nil {
		return nil, err
	}
	if p.TotalCount == nil || p.Jobs == nil || *p.TotalCount != len(*p.Jobs) {
		return nil, xerrors.Wrapf(ErrAPI, "%s の job を読み切れません", path)
	}
	out := make(map[string]string, len(names))
	count := map[string]int{}
	for _, name := range names {
		out[name] = JobAbsent
	}
	for _, j := range *p.Jobs {
		if !jobRecorded(j) {
			return nil, xerrors.Wrapf(ErrAPI, "%s の job の記録が欠けています", path)
		}
		if _, ok := out[j.Name]; !ok {
			continue
		}
		state, err := jobState(path, j, attempt, strict)
		if err != nil {
			return nil, err
		}
		count[j.Name]++
		out[j.Name] = state
	}
	for _, name := range names {
		if count[name] > 1 {
			return nil, xerrors.Wrapf(ErrAPI, "%s に %s が %d 件あります", path, name, count[name])
		}
	}
	return out, nil
}

// jobRecorded は、j が名前・attempt・status を持ち、completed なら conclusion も持つかを返します。
func jobRecorded(j jobRow) bool {
	return j.Name != "" && j.RunAttempt >= 1 && j.Status != "" && (j.Status != "completed" || j.Conclusion != "")
}

// jobState は、求めた job j の状態を JobSuccess か JobNotSuccess で返します。attempt が問いと違うか、strict で読めない
// status・conclusion なら [ErrAPI]。path は誤りの文に出す問い。
func jobState(path string, j jobRow, attempt int, strict bool) (string, error) {
	if j.RunAttempt != attempt {
		return "", xerrors.Wrapf(ErrAPI, "%s の %s の attempt が %d です", path, j.Name, j.RunAttempt)
	}
	switch {
	case j.Status == "completed" && j.Conclusion == "success":
		return JobSuccess, nil
	case !strict || j.Status == "completed" && slices.Contains(notSuccessConclusions, j.Conclusion):
		return JobNotSuccess, nil
	default:
		return "", xerrors.Wrapf(ErrAPI, "%s の %s の status %q・conclusion %q を読めません", path, j.Name, j.Status, j.Conclusion)
	}
}
