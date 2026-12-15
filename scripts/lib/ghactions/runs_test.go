package ghactions

import (
	"net/url"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"terraform-aws-boilerplate/scripts/lib/xerrors"
)

func TestTip(t *testing.T) {
	t.Parallel()

	t.Run("deploy branch の先頭の commit の sha を返す", func(t *testing.T) {
		t.Parallel()
		g := &paged{pages: map[string]string{testBase + "/git/ref/heads/admin": `{"object": {"sha": "` + shaA + `", "type": "commit"}}`}}
		got, err := Tip(API{G: g, Base: testBase}, "admin")
		require.NoError(t, err)
		assert.Equal(t, shaA, got)
	})

	for name, body := range map[string]string{
		"sha の形でない":         `{"object": {"sha": "abc", "type": "commit"}}`,
		"type が commit でない": `{"object": {"sha": "` + shaA + `", "type": "tag"}}`,
	} {
		t.Run(name+"なら読めない", func(t *testing.T) {
			t.Parallel()
			_, err := Tip(API{G: &fixed{body: body}, Base: testBase}, "admin")
			require.ErrorIs(t, err, ErrAPI)
		})
	}
}

func TestCommitOf(t *testing.T) {
	t.Parallel()

	t.Run("木と親の sha を返す", func(t *testing.T) {
		t.Parallel()
		body := `{"sha": "` + shaA + `", "tree": {"sha": "` + shaB + `"}, "parents": [{"sha": "` + shaC + `"}, {"sha": "` + shaB + `"}]}`
		g := &paged{pages: map[string]string{testBase + "/git/commits/" + shaA: body}}
		got, err := CommitOf(API{G: g, Base: testBase}, shaA)
		require.NoError(t, err)
		assert.Equal(t, Commit{Tree: shaB, Parents: []string{shaC, shaB}}, got)
	})

	t.Run("親の無い commit は空の親を返す", func(t *testing.T) {
		t.Parallel()
		body := `{"sha": "` + shaA + `", "tree": {"sha": "` + shaB + `"}, "parents": []}`
		got, err := CommitOf(API{G: &fixed{body: body}, Base: testBase}, shaA)
		require.NoError(t, err)
		assert.Empty(t, got.Parents)
	})

	for name, body := range map[string]string{
		"応答の sha が問いと違う":   `{"sha": "` + shaC + `", "tree": {"sha": "` + shaB + `"}, "parents": []}`,
		"tree が無い":         `{"sha": "` + shaA + `", "parents": []}`,
		"tree の sha の形でない": `{"sha": "` + shaA + `", "tree": {"sha": "x"}, "parents": []}`,
		"parents が無い":      `{"sha": "` + shaA + `", "tree": {"sha": "` + shaB + `"}}`,
		"親の sha の形でない":     `{"sha": "` + shaA + `", "tree": {"sha": "` + shaB + `"}, "parents": [{"sha": ""}]}`,
	} {
		t.Run(name+"なら読めない", func(t *testing.T) {
			t.Parallel()
			_, err := CommitOf(API{G: &fixed{body: body}, Base: testBase}, shaA)
			require.ErrorIs(t, err, ErrAPI)
		})
	}
}

func TestRuns(t *testing.T) {
	t.Parallel()

	t.Run("1頁の run の一覧を返す", func(t *testing.T) {
		t.Parallel()
		g := &fixed{body: `{"total_count": 1, "workflow_runs": [` + runRow(7) + `]}`}
		rs, err := Runs(API{G: g, Base: testBase}, testWorkflow, url.Values{})
		require.NoError(t, err)
		require.Len(t, rs, 1)
		assert.Equal(t, int64(7), rs[0].ID)
	})

	t.Run("行が完全でも、total_count と件数が合わなければ読み切れない", func(t *testing.T) {
		t.Parallel()
		g := &fixed{body: `{"total_count": 2, "workflow_runs": [` + runRow(1) + `]}`}
		_, err := Runs(API{G: g, Base: testBase}, testWorkflow, url.Values{})
		require.ErrorIs(t, err, ErrAPI)
	})

	t.Run("2頁目で total_count が変われば読み切れない", func(t *testing.T) {
		t.Parallel()
		g := &paged{pages: map[string]string{
			firstPage: `{"total_count": 3, "workflow_runs": [` + runRow(1) + `]}`,
			nextPage:  `{"total_count": 2, "workflow_runs": [` + runRow(2) + `]}`,
		}, links: map[string]string{firstPage: nextPage}}
		_, err := Runs(API{G: g, Base: testBase}, testWorkflow, url.Values{})
		require.ErrorIs(t, err, ErrAPI)
	})

	t.Run("total_count が無ければ読み切れない", func(t *testing.T) {
		t.Parallel()
		g := &fixed{body: `{"workflow_runs": []}`}
		_, err := Runs(API{G: g, Base: testBase}, testWorkflow, url.Values{})
		require.ErrorIs(t, err, ErrAPI)
	})

	t.Run("workflow_runs が無ければ、total_count が 0 でも読み切れない", func(t *testing.T) {
		t.Parallel()
		_, err := Runs(API{G: &fixed{body: `{"total_count": 0}`}, Base: testBase}, testWorkflow, url.Values{})
		require.ErrorIs(t, err, ErrAPI)
	})

	t.Run("id か path の欠けた行があれば読み切れない", func(t *testing.T) {
		t.Parallel()
		g := &fixed{body: `{"total_count": 1, "workflow_runs": [{"id": 1, "run_attempt": 1, "status": "completed"}]}`}
		_, err := Runs(API{G: g, Base: testBase}, testWorkflow, url.Values{})
		require.ErrorIs(t, err, ErrAPI)
	})

	t.Run("Link が指す次の頁をたどって全件を読む", func(t *testing.T) {
		t.Parallel()
		g := &paged{pages: map[string]string{
			firstPage: `{"total_count": 2, "workflow_runs": [` + runRow(1) + `]}`,
			nextPage:  `{"total_count": 2, "workflow_runs": [` + runRow(2) + `]}`,
		}, links: map[string]string{firstPage: nextPage}}
		rs, err := Runs(API{G: g, Base: testBase}, testWorkflow, url.Values{})
		require.NoError(t, err)
		assert.Equal(t, []int64{1, 2}, []int64{rs[0].ID, rs[1].ID})
		assert.Equal(t, []string{firstPage, nextPage}, g.calls)
	})

	t.Run("次の頁が同じリポジトリの /repositories/<id>/ の形なら、同じ一覧として全件を読む", func(t *testing.T) {
		t.Parallel()
		g := &paged{pages: map[string]string{
			firstPage:  `{"total_count": 2, "workflow_runs": [` + runRow(1) + `]}`,
			testBase:   repoBody,
			idNextPage: `{"total_count": 2, "workflow_runs": [` + runRow(2) + `]}`,
		}, links: map[string]string{firstPage: idNextPage}}
		rs, err := Runs(API{G: g, Base: testBase, Root: testRoot}, testWorkflow, url.Values{})
		require.NoError(t, err)
		assert.Equal(t, []int64{1, 2}, []int64{rs[0].ID, rs[1].ID})
		assert.Equal(t, []string{firstPage, testBase, idNextPage}, g.calls)
	})

	for name, c := range map[string]struct{ repo, next string }{
		"id が違う":                  {repo: repoBody, next: testRoot + "/repositories/43/actions/workflows/" + testWorkflow + "/runs?page=2&per_page=100"},
		"id の後ろに桁が続く":             {repo: repoBody, next: testRoot + "/repositories/421/actions/workflows/" + testWorkflow + "/runs?page=2&per_page=100"},
		"path が別の一覧":              {repo: repoBody, next: testRoot + "/repositories/42/actions/workflows/other.yaml/runs?page=2&per_page=100"},
		"query が違う":               {repo: repoBody, next: testRoot + "/repositories/42/actions/workflows/" + testWorkflow + "/runs?page=2&per_page=100&status=completed"},
		"リポジトリの応答の full_name が違う": {repo: `{"id": 42, "full_name": "other/repo"}`, next: idNextPage},
		"リポジトリの応答に id が無い":        {repo: `{"full_name": "` + testRepo + `"}`, next: idNextPage},
		"host だけが違う":              {repo: repoBody, next: "https://evil.test/repositories/42/actions/workflows/" + testWorkflow + "/runs?page=2&per_page=100"},
	} {
		t.Run("次の頁が /repositories/<id>/ の形で、"+name+"なら読み切れない", func(t *testing.T) {
			t.Parallel()
			g := &paged{pages: map[string]string{
				firstPage: `{"total_count": 2, "workflow_runs": [` + runRow(1) + `]}`,
				testBase:  c.repo,
				c.next:    `{"total_count": 2, "workflow_runs": [` + runRow(2) + `]}`,
			}, links: map[string]string{firstPage: c.next}}
			_, err := Runs(API{G: g, Base: testBase, Root: testRoot}, testWorkflow, url.Values{})
			require.ErrorIs(t, err, ErrAPI)
			assert.NotContains(t, g.calls, c.next, "別の問いへ token を送らない")
		})
	}

	t.Run("REST の根を持たない読み手は、/repositories/<id>/ の形の次の頁を拒む", func(t *testing.T) {
		t.Parallel()
		g := &paged{pages: map[string]string{
			firstPage:  `{"total_count": 2, "workflow_runs": [` + runRow(1) + `]}`,
			idNextPage: `{"total_count": 2, "workflow_runs": [` + runRow(2) + `]}`,
		}, links: map[string]string{firstPage: idNextPage}}
		_, err := Runs(API{G: g, Base: testBase}, testWorkflow, url.Values{})
		require.ErrorIs(t, err, ErrAPI)
		assert.Equal(t, []string{firstPage}, g.calls)
	})

	t.Run("リポジトリの応答を読めなければ、その失敗のまま読み切れない", func(t *testing.T) {
		t.Parallel()
		errRepo := xerrors.Wrap(ErrAPI, "リポジトリの資源を読めない")
		g := &paged{pages: map[string]string{
			firstPage: `{"total_count": 2, "workflow_runs": [` + runRow(1) + `]}`,
		}, links: map[string]string{firstPage: idNextPage}, fail: map[string]error{testBase: errRepo}}
		_, err := Runs(API{G: g, Base: testBase, Root: testRoot}, testWorkflow, url.Values{})
		require.ErrorIs(t, err, errRepo)
		assert.NotContains(t, g.calls, idNextPage)
	})

	for name, g := range map[string]*paged{
		"次の頁が別の一覧の URL": {pages: map[string]string{firstPage: `{"total_count": 2, "workflow_runs": [` + runRow(1) + `]}`}, links: map[string]string{firstPage: "https://evil.test/x"}},
		"次の頁が既に読んだ URL": {pages: map[string]string{firstPage: `{"total_count": 2, "workflow_runs": [` + runRow(1) + `]}`}, links: map[string]string{firstPage: firstPage}},
		"行の無い頁が次の頁を示す":  {pages: map[string]string{firstPage: `{"total_count": 1, "workflow_runs": []}`, nextPage: `{"total_count": 1, "workflow_runs": [` + runRow(1) + `]}`}, links: map[string]string{firstPage: nextPage}},
		"頁をまたいで同じ run が重なる": {pages: map[string]string{
			firstPage: `{"total_count": 2, "workflow_runs": [` + runRow(1) + `]}`,
			nextPage:  `{"total_count": 2, "workflow_runs": [` + runRow(1) + `]}`,
		}, links: map[string]string{firstPage: nextPage}},
	} {
		t.Run(name+"なら読み切れない", func(t *testing.T) {
			t.Parallel()
			_, err := Runs(API{G: g, Base: testBase}, testWorkflow, url.Values{})
			require.ErrorIs(t, err, ErrAPI)
			assert.NotContains(t, g.calls, "https://evil.test/x", "別の URL へ token を送らない")
			assert.Equal(t, 1, countOf(g.calls, firstPage), "同じ URL を2回読まない")
		})
	}
}

func Test_samePagedQuery(t *testing.T) {
	t.Parallel()

	prefix := testBase + "/actions/workflows/" + testWorkflow + "/runs?"
	first := "created=%3E%3D2026-12-12T00%3A00%3A00Z&per_page=100"

	t.Run("頁の番号だけが違えば同じ問い", func(t *testing.T) {
		t.Parallel()
		assert.True(t, samePagedQuery(prefix+"created=%3E%3D2026-12-12T00%3A00%3A00Z&page=2&per_page=100", prefix, first))
	})

	for name, u := range map[string]string{
		"絞りの値が変わる":             prefix + "created=%3E%3D2026-01-01T00%3A00%3A00Z&page=2&per_page=100",
		"絞りが足される":              prefix + "created=%3E%3D2026-12-12T00%3A00%3A00Z&page=2&per_page=100&status=completed",
		"別の一覧の URL":            testBase + "/actions/workflows/other.yaml/runs?created=%3E%3D2026-12-12T00%3A00%3A00Z&page=2&per_page=100",
		"別のホスト":                "https://evil.test/actions/workflows/" + testWorkflow + "/runs?page=2&per_page=100",
		"問いを fragment に置く":     prefix + "page=2#created=%3E%3D2026-12-12T00%3A00%3A00Z&per_page=100",
		"正しい問いに fragment を付ける": prefix + "created=%3E%3D2026-12-12T00%3A00%3A00Z&page=2&per_page=100#x",
		"正しい問いの末尾に # だけを付ける":   prefix + "created=%3E%3D2026-12-12T00%3A00%3A00Z&page=2&per_page=100#",
	} {
		t.Run(name+"なら別の問い", func(t *testing.T) {
			t.Parallel()
			assert.False(t, samePagedQuery(u, prefix, first))
		})
	}
}
