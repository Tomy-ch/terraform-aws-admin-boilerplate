package ghactions

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// checkRunsFirst と checkRunsNext は、shaA の check run の一覧の1頁目と2頁目の URL。
const (
	checkRunsFirst = testBase + "/commits/" + shaA + "/check-runs?filter=all&per_page=100"
	checkRunsNext  = testBase + "/commits/" + shaA + "/check-runs?filter=all&page=2&per_page=100"
)

func checkRow(id int) string {
	return fmt.Sprintf(`{"id": %d, "name": "c%d", "app": {"id": 15368}, "check_suite": {"id": %d}}`, id, id, id*10)
}

func TestCheckRuns(t *testing.T) {
	t.Parallel()

	t.Run("すべての頁の check run を、名前・app・check suite とともに返す", func(t *testing.T) {
		t.Parallel()
		g := &paged{
			pages: map[string]string{
				checkRunsFirst: `{"total_count": 2, "check_runs": [` + checkRow(1) + `]}`,
				checkRunsNext:  `{"total_count": 2, "check_runs": [` + checkRow(2) + `]}`,
			},
			links: map[string]string{checkRunsFirst: checkRunsNext},
		}
		got, err := CheckRuns(API{G: g, Base: testBase}, shaA)
		require.NoError(t, err)
		assert.Equal(t, []CheckRun{{ID: 1, Name: "c1", AppID: 15368, SuiteID: 10}, {ID: 2, Name: "c2", AppID: 15368, SuiteID: 20}}, got)
	})
	t.Run("0件の一覧は0件として返す", func(t *testing.T) {
		t.Parallel()
		got, err := CheckRuns(API{G: &fixed{body: `{"total_count": 0, "check_runs": []}`}, Base: testBase}, shaA)
		require.NoError(t, err)
		assert.Empty(t, got)
	})
	t.Run("GitHub が次の頁を /repositories/<id>/ の形で返しても、同じリポジトリなら読む", func(t *testing.T) {
		t.Parallel()
		idNext := testRoot + "/repositories/42/commits/" + shaA + "/check-runs?filter=all&page=2&per_page=100"
		g := &paged{
			pages: map[string]string{
				checkRunsFirst: `{"total_count": 2, "check_runs": [` + checkRow(1) + `]}`,
				testBase:       repoBody,
				idNext:         `{"total_count": 2, "check_runs": [` + checkRow(2) + `]}`,
			},
			links: map[string]string{checkRunsFirst: idNext},
		}
		got, err := CheckRuns(API{G: g, Base: testBase, Root: testRoot}, shaA)
		require.NoError(t, err)
		assert.Len(t, got, 2)
	})

	unreadable := map[string]*paged{
		"件数が total_count に届かない": {pages: map[string]string{checkRunsFirst: `{"total_count": 2, "check_runs": [` + checkRow(1) + `]}`}},
		"check_runs が無い":        {pages: map[string]string{checkRunsFirst: `{"total_count": 0}`}},
		"total_count が無い":       {pages: map[string]string{checkRunsFirst: `{"check_runs": []}`}},
		"頁の間で total_count が変わる": {
			pages: map[string]string{
				checkRunsFirst: `{"total_count": 3, "check_runs": [` + checkRow(1) + `]}`,
				checkRunsNext:  `{"total_count": 2, "check_runs": [` + checkRow(2) + `]}`,
			},
			links: map[string]string{checkRunsFirst: checkRunsNext},
		},
		"同じ check run が2回現れる": {
			pages: map[string]string{
				checkRunsFirst: `{"total_count": 2, "check_runs": [` + checkRow(1) + `]}`,
				checkRunsNext:  `{"total_count": 2, "check_runs": [` + checkRow(1) + `]}`,
			},
			links: map[string]string{checkRunsFirst: checkRunsNext},
		},
		"読み切った後に次の頁を示す": {
			pages: map[string]string{checkRunsFirst: `{"total_count": 1, "check_runs": [` + checkRow(1) + `]}`},
			links: map[string]string{checkRunsFirst: checkRunsNext},
		},
		"次の頁が別の問い": {
			pages: map[string]string{
				checkRunsFirst: `{"total_count": 2, "check_runs": [` + checkRow(1) + `]}`,
				testBase + "/commits/" + shaB + "/check-runs?filter=all&page=2&per_page=100": `{"total_count": 2, "check_runs": [` + checkRow(2) + `]}`,
			},
			links: map[string]string{checkRunsFirst: testBase + "/commits/" + shaB + "/check-runs?filter=all&page=2&per_page=100"},
		},
		"name が無い":        {pages: map[string]string{checkRunsFirst: `{"total_count": 1, "check_runs": [{"id": 1, "app": {"id": 1}, "check_suite": {"id": 1}}]}`}},
		"app が無い":         {pages: map[string]string{checkRunsFirst: `{"total_count": 1, "check_runs": [{"id": 1, "name": "x", "check_suite": {"id": 1}}]}`}},
		"check_suite が無い": {pages: map[string]string{checkRunsFirst: `{"total_count": 1, "check_runs": [{"id": 1, "name": "x", "app": {"id": 1}}]}`}},
		"id が無い":          {pages: map[string]string{checkRunsFirst: `{"total_count": 1, "check_runs": [{"name": "x", "app": {"id": 1}, "check_suite": {"id": 1}}]}`}},
	}
	for name, g := range unreadable {
		t.Run(name+"なら読めない", func(t *testing.T) {
			t.Parallel()
			_, err := CheckRuns(API{G: g, Base: testBase}, shaA)
			require.ErrorIs(t, err, ErrAPI)
		})
	}

	t.Run("完全な sha でなければ問い合わせずに読めない", func(t *testing.T) {
		t.Parallel()
		g := &paged{}
		_, err := CheckRuns(API{G: g, Base: testBase}, "main")
		require.ErrorIs(t, err, ErrAPI)
		assert.Empty(t, g.calls)
	})
}

func TestSuiteWorkflowPath(t *testing.T) {
	t.Parallel()

	const suiteURL = testBase + "/actions/runs?check_suite_id=7&per_page=100"
	t.Run("check suite の唯一の run の workflow のファイルを返す", func(t *testing.T) {
		t.Parallel()
		g := &paged{pages: map[string]string{suiteURL: `{"total_count": 1, "workflow_runs": [{"id": 1, "check_suite_id": 7, "path": ".github/workflows/line-verify.yaml"}]}`}}
		got, err := SuiteWorkflowPath(API{G: g, Base: testBase}, 7)
		require.NoError(t, err)
		assert.Equal(t, ".github/workflows/line-verify.yaml", got)
	})

	for name, body := range map[string]string{
		"run が0件":                 `{"total_count": 0, "workflow_runs": []}`,
		"run が2件":                 `{"total_count": 2, "workflow_runs": [{"id": 1, "check_suite_id": 7, "path": "a"}, {"id": 2, "check_suite_id": 7, "path": "b"}]}`,
		"total_count と件数が合わない":    `{"total_count": 2, "workflow_runs": [{"id": 1, "check_suite_id": 7, "path": "a"}]}`,
		"check suite の id が問いと違う": `{"total_count": 1, "workflow_runs": [{"id": 1, "check_suite_id": 8, "path": "a"}]}`,
		"path が空":                 `{"total_count": 1, "workflow_runs": [{"id": 1, "check_suite_id": 7, "path": ""}]}`,
		"workflow_runs が無い":       `{"total_count": 1}`,
	} {
		t.Run(name+"なら読めない", func(t *testing.T) {
			t.Parallel()
			_, err := SuiteWorkflowPath(API{G: &fixed{body: body}, Base: testBase}, 7)
			require.ErrorIs(t, err, ErrAPI)
		})
	}
}
