package ghactions

import (
	"fmt"
	"net/url"
	"strings"

	"terraform-aws-boilerplate/scripts/lib/xerrors"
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
	q := url.Values{"filter": {"all"}, "per_page": {"100"}}
	rel := "/commits/" + sha + "/check-runs?"
	path := rel + q.Encode()
	prefix := a.Base + rel
	idPrefix := ""
	first := q.Encode()
	var all []CheckRun
	seen, visited := map[int64]bool{}, map[string]bool{}
	total := -1
	for u := a.Base + path; u != ""; {
		if idPrefix == "" && a.Root != "" && strings.HasPrefix(u, a.Root+"/repositories/") {
			b, err := a.IDBase()
			if err != nil {
				return nil, err
			}
			idPrefix = b + rel
		}
		same := samePagedQuery(u, prefix, first) || (idPrefix != "" && samePagedQuery(u, idPrefix, first))
		if visited[u] || !same {
			return nil, xerrors.Wrapf(ErrAPI, "%s の次の頁の URL を使えません: %s", path, u)
		}
		visited[u] = true
		var p checkRunsPage
		next, err := a.Page(u, &p)
		if err != nil {
			return nil, err
		}
		if p.TotalCount == nil || p.CheckRuns == nil || (total >= 0 && *p.TotalCount != total) {
			return nil, xerrors.Wrapf(ErrAPI, "%s の check run の一覧の形が違います", path)
		}
		total = *p.TotalCount
		for _, r := range *p.CheckRuns {
			if r.ID < 1 || r.Name == "" || r.App == nil || r.App.ID < 1 || r.CheckSuite == nil || r.CheckSuite.ID < 1 || seen[r.ID] {
				return nil, xerrors.Wrapf(ErrAPI, "%s の check run %d の記録が欠けているか重なっています", path, r.ID)
			}
			seen[r.ID] = true
			all = append(all, CheckRun{ID: r.ID, Name: r.Name, AppID: r.App.ID, SuiteID: r.CheckSuite.ID})
		}
		if next != "" && (len(*p.CheckRuns) == 0 || len(all) >= total) {
			return nil, xerrors.Wrapf(ErrAPI, "%s が、読み切った後か行の無い頁で次の頁を示します", path)
		}
		u = next
	}
	if total != len(all) {
		return nil, xerrors.Wrapf(ErrAPI, "%s の check run の一覧を読み切れません（%d 件のうち %d 件）", path, total, len(all))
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
