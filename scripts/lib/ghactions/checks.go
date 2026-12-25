package ghactions

import (
	"fmt"
	"net/url"

	"scripts/lib/xerrors"
)

// CheckRun は、commit の check run の一覧の1行。AppID は報告した GitHub App、SuiteID はその check run が属する check suite。
type CheckRun struct {
	ID      int64
	Name    string
	AppID   int64
	SuiteID int64
}

type checkRunRow struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	App  *struct {
		ID int64 `json:"id"`
	} `json:"app"`
	CheckSuite *struct {
		ID int64 `json:"id"`
	} `json:"check_suite"`
}

type checkRunsPage struct {
	TotalCount *int           `json:"total_count"`
	CheckRuns  *[]checkRunRow `json:"check_runs"`
}

// CheckRuns は、sha の commit の check run を、最新でないものも含めて（filter=all）すべての頁を読んで返します。読み切れない
// 応答は [Runs] と同じ規則で失敗にする。id・name・app の id・check suite の id の欠けた行も失敗にする。
func CheckRuns(a API, sha string) ([]CheckRun, error) {
	if !FullSHA.MatchString(sha) {
		return nil, xerrors.Wrapf(ErrAPI, "check run を読む commit %q が完全な sha ではありません", sha)
	}
	c := newPageCursor(a, "/commits/"+sha+"/check-runs?", url.Values{"filter": {"all"}, "per_page": {"100"}})
	var all []CheckRun
	seen := map[int64]bool{}
	total := -1
	for u := a.Base + c.path; u != ""; {
		if err := c.admit(u); err != nil {
			return nil, err
		}
		var p checkRunsPage
		next, err := a.Page(u, &p)
		if err != nil {
			return nil, err
		}
		if total, err = pageTotal(c.path, checkRunKind, p.TotalCount, p.CheckRuns != nil, total); err != nil {
			return nil, err
		}
		if all, err = appendCheckRuns(all, *p.CheckRuns, c.path, seen); err != nil {
			return nil, err
		}
		if err := checkNext(c.path, next, len(*p.CheckRuns), len(all), total); err != nil {
			return nil, err
		}
		u = next
	}
	if total != len(all) {
		return nil, xerrors.Wrapf(ErrAPI, "%s の %s の一覧を読み切れません（%d 件のうち %d 件）", c.path, checkRunKind, total, len(all))
	}
	return all, nil
}

// appendCheckRuns は、頁の行 rows を CheckRun にして all に足して返します。id・name・app の id・check suite の id の欠けた行と、
// seen に在る check run は [ErrAPI]。seen には足した check run の id を記す。
func appendCheckRuns(all []CheckRun, rows []checkRunRow, path string, seen map[int64]bool) ([]CheckRun, error) {
	for _, r := range rows {
		if r.ID < 1 || r.Name == "" || r.App == nil || r.App.ID < 1 || r.CheckSuite == nil || r.CheckSuite.ID < 1 || seen[r.ID] {
			return nil, xerrors.Wrapf(ErrAPI, "%s の check run %d の記録が欠けているか重なっています", path, r.ID)
		}
		seen[r.ID] = true
		all = append(all, CheckRun{ID: r.ID, Name: r.Name, AppID: r.App.ID, SuiteID: r.CheckSuite.ID})
	}
	return all, nil
}

// SuiteWorkflowPath は、check suite の id から、それを持つ workflow の run を読み、その workflow のファイル（run の path）を
// 返します。run がちょうど1つでない、run の check suite の id が問いと違う、path が空、は読めない誤り。
func SuiteWorkflowPath(a API, suiteID int64) (string, error) {
	var p struct {
		TotalCount *int `json:"total_count"`
		Runs       *[]struct {
			ID           int64  `json:"id"`
			CheckSuiteID int64  `json:"check_suite_id"`
			Path         string `json:"path"`
		} `json:"workflow_runs"`
	}
	path := fmt.Sprintf("/actions/runs?check_suite_id=%d&per_page=100", suiteID)
	if err := a.One(path, &p); err != nil {
		return "", err
	}
	if p.TotalCount == nil || p.Runs == nil || *p.TotalCount != 1 || len(*p.Runs) != 1 {
		return "", xerrors.Wrapf(ErrAPI, "%s の run がちょうど1つではありません", path)
	}
	r := (*p.Runs)[0]
	if r.ID < 1 || r.CheckSuiteID != suiteID || r.Path == "" {
		return "", xerrors.Wrapf(ErrAPI, "%s の run %d の記録が問いと合いません（check suite %d、path %q）", path, r.ID, r.CheckSuiteID, r.Path)
	}
	return r.Path, nil
}
