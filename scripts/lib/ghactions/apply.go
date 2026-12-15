package ghactions

import (
	"fmt"
	"net/url"

	"terraform-aws-boilerplate/scripts/lib/xerrors"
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
	TotalCount *int `json:"total_count"`
	Jobs       *[]struct {
		Name       string `json:"name"`
		Status     string `json:"status"`
		Conclusion string `json:"conclusion"`
		RunAttempt int    `json:"run_attempt"`
	} `json:"jobs"`
}

// LatestApply は、workflow の、branch の sha への push で起動した唯一の run の最新の attempt を返します。run が0件なら
// [ErrNoApply]、2件以上なら [ErrManyApplies]。run の記録が問い（sha・event・branch）と合わなければ [ErrAPI]。
func LatestApply(a API, workflow, branch, sha string, jobs []string) (Apply, error) {
	if len(jobs) == 0 {
		return Apply{}, xerrors.Wrapf(ErrAPI, "%s の成功を決める job が指定されていません", workflow)
	}
	rs, err := Runs(a, workflow, url.Values{"event": {"push"}, "branch": {branch}, "head_sha": {sha}})
	if err != nil {
		return Apply{}, err
	}
	switch {
	case len(rs) == 0:
		return Apply{}, xerrors.Wrapf(ErrNoApply, "%s の %s の push の %s", branch, sha, workflow)
	case len(rs) > 1:
		return Apply{}, xerrors.Wrapf(ErrManyApplies, "%s の %s の push の %s が %d 件", branch, sha, workflow, len(rs))
	}
	r := rs[0]
	if r.HeadSHA != sha || r.Event != "push" || r.HeadBranch != branch {
		return Apply{}, xerrors.Wrapf(ErrAPI, "apply の run %d の記録が問いと合いません", r.ID)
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

// JobSucceeded は、run の attempt で、name の job が success であるかを返します。name の job が2つ以上在るか、その attempt
// が問いと違えば、どれが対象かを決められないので読めない誤りにする（承認で置き換えられる不成功と区別する）。
func JobSucceeded(a API, runID int64, attempt int, name string) (bool, error) {
	var p jobsPage
	path := fmt.Sprintf("/actions/runs/%d/attempts/%d/jobs?per_page=100", runID, attempt)
	if err := a.One(path, &p); err != nil {
		return false, err
	}
	if p.TotalCount == nil || p.Jobs == nil || *p.TotalCount != len(*p.Jobs) {
		return false, xerrors.Wrapf(ErrAPI, "%s の job を読み切れません", path)
	}
	n, ok := 0, false
	for _, j := range *p.Jobs {
		if j.Name == "" || j.RunAttempt < 1 || j.Status == "" || (j.Status == "completed" && j.Conclusion == "") {
			return false, xerrors.Wrapf(ErrAPI, "%s の job の記録が欠けています", path)
		}
		if j.Name == name {
			if j.RunAttempt != attempt {
				return false, xerrors.Wrapf(ErrAPI, "%s の %s の attempt が %d です", path, name, j.RunAttempt)
			}
			n++
			ok = j.Status == "completed" && j.Conclusion == "success"
		}
	}
	if n > 1 {
		return false, xerrors.Wrapf(ErrAPI, "%s に %s が %d 件あります", path, name, n)
	}
	return n == 1 && ok, nil
}
