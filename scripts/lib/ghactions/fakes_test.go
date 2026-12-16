package ghactions

import (
	"encoding/json"
	"fmt"
	"net/url"
	"testing"

	"github.com/stretchr/testify/require"

	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

const (
	testRepo = "o/r"
	testRoot = "https://api.test"
	testBase = testRoot + "/repos/" + testRepo
	// testWorkflow は、問いに使う apply の workflow の名前の例。
	testWorkflow = "terraform-apply.yaml"
	shaA         = "1111111111111111111111111111111111111111"
	shaB         = "2222222222222222222222222222222222222222"
	shaC         = "3333333333333333333333333333333333333333"
)

// firstPage と nextPage は、apply の run の一覧の1頁目と2頁目の URL。
const firstPage = testBase + "/actions/workflows/" + testWorkflow + "/runs?per_page=100"

const nextPage = testBase + "/actions/workflows/" + testWorkflow + "/runs?page=2&per_page=100"

// idNextPage は、GitHub が次の頁を /repositories/<id>/ の形で返したときの、同じ一覧の2頁目。
const idNextPage = testRoot + "/repositories/42/actions/workflows/" + testWorkflow + "/runs?page=2&per_page=100"

// repoBody は、testBase の資源の応答（id 42）。
const repoBody = `{"id": 42, "full_name": "` + testRepo + `"}`

// paged は、URL ごとの頁を返す getter。links に在る URL の頁は、その値を次の頁として返す。
type paged struct {
	pages map[string]string
	links map[string]string
	fail  map[string]error // URL → その URL を読んだときに返す失敗
	calls []string
}

func (p *paged) Get(u string) ([]byte, string, error) {
	p.calls = append(p.calls, u)
	if err := p.fail[u]; err != nil {
		return nil, "", err
	}
	body, ok := p.pages[u]
	if !ok {
		return nil, "", xerrors.Wrapf(ErrAPI, "想定外の URL %s", u)
	}
	return []byte(body), p.links[u], nil
}

func countOf(xs []string, x string) int {
	n := 0
	for _, v := range xs {
		if v == x {
			n++
		}
	}
	return n
}

func runRow(id int) string {
	return fmt.Sprintf(`{"id": %d, "run_attempt": 1, "status": "completed", "path": ".github/workflows/%s"}`, id, testWorkflow)
}

// fixed は、どの URL にも同じ本体を返す getter。
type fixed struct {
	body string
	next string
}

func (f *fixed) Get(string) ([]byte, string, error) { return []byte(f.body), f.next, nil }

// applyURL は、branch の sha への push の apply の run の一覧の URL。
func applyURL(branch, sha string) string {
	q := url.Values{"event": {"push"}, "branch": {branch}, "head_sha": {sha}, "per_page": {"100"}}
	return testBase + "/actions/workflows/" + testWorkflow + "/runs?" + q.Encode()
}

// jobsURL は、run の attempt の job の一覧の URL。
func jobsURL(run int64, attempt int) string {
	return fmt.Sprintf("%s/actions/runs/%d/attempts/%d/jobs?per_page=100", testBase, run, attempt)
}

// applyRunJSON は、push の apply の run の一覧の1頁（行は1つ）。
func applyRunJSON(t *testing.T, id int64, attempt int, branch, sha, status string) string {
	t.Helper()
	return applyRunEventJSON(t, id, attempt, branch, sha, "push", status)
}

// applyRunEventJSON は、event を指定した run の一覧の1頁（行は1つ）。
func applyRunEventJSON(t *testing.T, id int64, attempt int, branch, sha, event, status string) string {
	t.Helper()
	row := map[string]any{"id": id, "run_attempt": attempt, "head_sha": sha, "head_branch": branch, "event": event,
		"path": ".github/workflows/" + testWorkflow, "status": status}
	b, err := json.Marshal(map[string]any{"total_count": 1, "workflow_runs": []any{row}})
	require.NoError(t, err)
	return string(b)
}

// jobsJSON は、job の一覧の1頁。jobs は名前 → conclusion（status は completed）。
func jobsJSON(t *testing.T, attempt int, jobs map[string]string) string {
	t.Helper()
	list := []any{}
	for name, c := range jobs {
		list = append(list, map[string]any{"name": name, "status": "completed", "conclusion": c, "run_attempt": attempt})
	}
	b, err := json.Marshal(map[string]any{"total_count": len(list), "jobs": list})
	require.NoError(t, err)
	return string(b)
}
