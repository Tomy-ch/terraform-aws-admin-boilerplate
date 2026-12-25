package ghactions

import (
	"net/url"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func Test_newPageCursor(t *testing.T) {
	t.Parallel()

	t.Run("最初の頁の相対の URL と、同じ一覧と読む接頭辞と問いを持つ", func(t *testing.T) {
		t.Parallel()
		c := newPageCursor(API{Base: testBase}, "/x?", url.Values{"per_page": {"100"}})
		assert.Equal(t, "/x?per_page=100", c.path)
		assert.Equal(t, testBase+"/x?", c.prefix)
		assert.Equal(t, "per_page=100", c.first)
		assert.Empty(t, c.idPrefix)
		assert.Empty(t, c.visited)
	})
}

func Test_pageCursor_admit(t *testing.T) {
	t.Parallel()

	q := url.Values{"per_page": {"100"}}
	rel := "/actions/workflows/" + testWorkflow + "/runs?"

	t.Run("同じ一覧の未読の頁を受け付け、2回目は拒む", func(t *testing.T) {
		t.Parallel()
		c := newPageCursor(API{Base: testBase}, rel, q)
		require.NoError(t, c.admit(firstPage))
		require.NoError(t, c.admit(nextPage))
		require.ErrorIs(t, c.admit(firstPage), ErrAPI)
	})

	t.Run("問いの違う URL は拒む", func(t *testing.T) {
		t.Parallel()
		c := newPageCursor(API{Base: testBase}, rel, q)
		require.ErrorIs(t, c.admit(testBase+rel+"per_page=50"), ErrAPI)
	})

	t.Run("同じリポジトリの /repositories/<id>/ の形の頁を受け付ける", func(t *testing.T) {
		t.Parallel()
		c := newPageCursor(API{G: &fixed{body: repoBody}, Base: testBase, Root: testRoot}, rel, q)
		require.NoError(t, c.admit(idNextPage))
		assert.Equal(t, testRoot+"/repositories/42"+rel, c.idPrefix)
	})

	t.Run("リポジトリの id を読めなければ、その誤りを返す", func(t *testing.T) {
		t.Parallel()
		c := newPageCursor(API{G: &fixed{body: `null`}, Base: testBase, Root: testRoot}, rel, q)
		require.ErrorIs(t, c.admit(idNextPage), ErrAPI)
		assert.Empty(t, c.visited)
	})
}

func Test_pageTotal(t *testing.T) {
	t.Parallel()

	two, three := 2, 3

	t.Run("初めの頁の total_count を返す", func(t *testing.T) {
		t.Parallel()
		got, err := pageTotal("/p", runKind, &two, true, -1)
		require.NoError(t, err)
		assert.Equal(t, 2, got)
	})

	for name, c := range map[string]struct {
		count   *int
		hasRows bool
		total   int
	}{
		"total_count が無い":      {nil, true, -1},
		"行の一覧が無い":              {&two, false, -1},
		"前の頁と total_count が違う": {&three, true, 2},
	} {
		t.Run(name+"なら形が違うとして落とす", func(t *testing.T) {
			t.Parallel()
			_, err := pageTotal("/p", checkRunKind, c.count, c.hasRows, c.total)
			require.ErrorIs(t, err, ErrAPI)
			assert.ErrorContains(t, err, "/p の check run の一覧の形が違います")
		})
	}
}

func Test_checkNext(t *testing.T) {
	t.Parallel()

	t.Run("次の頁が無ければ通る", func(t *testing.T) {
		t.Parallel()
		require.NoError(t, checkNext("/p", "", 0, 2, 2))
	})

	t.Run("行が在り読み切っていなければ次の頁を受け付ける", func(t *testing.T) {
		t.Parallel()
		require.NoError(t, checkNext("/p", "n", 1, 1, 2))
	})

	t.Run("行の無い頁で次の頁を示せば落とす", func(t *testing.T) {
		t.Parallel()
		require.ErrorIs(t, checkNext("/p", "n", 0, 1, 2), ErrAPI)
	})

	t.Run("読み切った後に次の頁を示せば落とす", func(t *testing.T) {
		t.Parallel()
		require.ErrorIs(t, checkNext("/p", "n", 1, 2, 2), ErrAPI)
	})
}

func Test_appendRuns(t *testing.T) {
	t.Parallel()

	ok := Run{ID: 1, RunAttempt: 1, Path: ".github/workflows/" + testWorkflow, Status: "completed"}

	t.Run("行を足し、seen に id を記す", func(t *testing.T) {
		t.Parallel()
		seen := map[int64]bool{}
		got, err := appendRuns(nil, []Run{ok}, "/p", testWorkflow, seen)
		require.NoError(t, err)
		assert.Equal(t, []Run{ok}, got)
		assert.Equal(t, map[int64]bool{1: true}, seen)
	})

	t.Run("既に読んだ run は落とす", func(t *testing.T) {
		t.Parallel()
		_, err := appendRuns(nil, []Run{ok}, "/p", testWorkflow, map[int64]bool{1: true})
		require.ErrorIs(t, err, ErrAPI)
	})

	t.Run("別の workflow の run は落とす", func(t *testing.T) {
		t.Parallel()
		other := ok
		other.Path = ".github/workflows/other.yaml"
		_, err := appendRuns(nil, []Run{other}, "/p", testWorkflow, map[int64]bool{})
		require.ErrorIs(t, err, ErrAPI)
	})
}

func Test_appendCheckRuns(t *testing.T) {
	t.Parallel()

	row := func(id, app, suite int64) checkRunRow {
		r := checkRunRow{ID: id, Name: "c"}
		r.App = &struct {
			ID int64 `json:"id"`
		}{ID: app}
		r.CheckSuite = &struct {
			ID int64 `json:"id"`
		}{ID: suite}
		return r
	}

	t.Run("行を CheckRun にして足し、seen に id を記す", func(t *testing.T) {
		t.Parallel()
		seen := map[int64]bool{}
		got, err := appendCheckRuns(nil, []checkRunRow{row(1, 15368, 10)}, "/p", seen)
		require.NoError(t, err)
		assert.Equal(t, []CheckRun{{ID: 1, Name: "c", AppID: 15368, SuiteID: 10}}, got)
		assert.Equal(t, map[int64]bool{1: true}, seen)
	})

	t.Run("check suite の id が欠けた行は落とす", func(t *testing.T) {
		t.Parallel()
		_, err := appendCheckRuns(nil, []checkRunRow{row(1, 15368, 0)}, "/p", map[int64]bool{})
		require.ErrorIs(t, err, ErrAPI)
	})

	t.Run("既に読んだ check run は落とす", func(t *testing.T) {
		t.Parallel()
		_, err := appendCheckRuns(nil, []checkRunRow{row(1, 15368, 10)}, "/p", map[int64]bool{1: true})
		require.ErrorIs(t, err, ErrAPI)
	})
}
