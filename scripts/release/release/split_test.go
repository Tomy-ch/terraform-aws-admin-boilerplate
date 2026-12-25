package main

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"scripts/lib/ghactions"
	"scripts/lib/releaserecord"
)

func Test_jobsPage_jobs(t *testing.T) {
	t.Parallel()

	run := ghactions.Run{ID: verifyID, RunAttempt: 1}
	path := "/actions/runs/11/attempts/1/jobs?per_page=100"
	pageOf := func(total int, rows ...jobRow) jobsPage {
		return jobsPage{TotalCount: &total, Jobs: &rows}
	}

	t.Run("行を job にし、完了していない job の結論を空にする", func(t *testing.T) {
		t.Parallel()
		p := pageOf(2, jobRow{Name: "a", Status: "completed", Conclusion: "success", RunAttempt: 1, RunID: verifyID},
			jobRow{Name: "b", Status: "in_progress", Conclusion: "success", RunAttempt: 1, RunID: verifyID})
		got, err := p.jobs(path, run, -1)
		require.NoError(t, err)
		assert.Equal(t, []releaserecord.Job{{Name: "a", Conclusion: "success"}, {Name: "b"}}, got)
	})

	t.Run("形が違うか、total_count が前の頁と違えば ErrAPI を返す", func(t *testing.T) {
		t.Parallel()
		_, err := jobsPage{}.jobs(path, run, -1)
		require.ErrorIs(t, err, ghactions.ErrAPI)
		_, err = pageOf(1).jobs(path, run, 2)
		require.ErrorIs(t, err, ghactions.ErrAPI)
	})

	t.Run("記録の欠けた行か、run か attempt の違う行は ErrAPI を返す", func(t *testing.T) {
		t.Parallel()
		for _, row := range []jobRow{
			{Status: "completed", RunAttempt: 1, RunID: verifyID},
			{Name: "a", RunAttempt: 1, RunID: verifyID},
			{Name: "a", Status: "completed", RunAttempt: 2, RunID: verifyID},
			{Name: "a", Status: "completed", RunAttempt: 1, RunID: verifyID + 1},
		} {
			_, err := pageOf(1, row).jobs(path, run, -1)
			require.ErrorIs(t, err, ghactions.ErrAPI)
		}
	})
}

func Test_recorder_nextJobsPage(t *testing.T) {
	t.Parallel()

	path := "/actions/runs/11/attempts/1/jobs?per_page=100"

	t.Run("次の頁が無ければ idBase をそのまま返す", func(t *testing.T) {
		t.Parallel()
		fx := newFixture(t)
		got, err := fx.c.nextJobsPage(path, "", "https://api.test/repositories/1")
		require.NoError(t, err)
		assert.Equal(t, "https://api.test/repositories/1", got)
	})

	t.Run("最初の頁の URL に頁の番号だけを足した次の頁なら通す", func(t *testing.T) {
		t.Parallel()
		fx := newFixture(t)
		got, err := fx.c.nextJobsPage(path, apiBase+path+"&page=2", "")
		require.NoError(t, err)
		assert.Empty(t, got)

		idBase := "https://api.test/repositories/1"
		got, err = fx.c.nextJobsPage(path, idBase+path+"&page=2", idBase)
		require.NoError(t, err)
		assert.Equal(t, idBase, got)
	})

	t.Run("次の頁が別の資源を指せば ErrAPI を返す", func(t *testing.T) {
		t.Parallel()
		fx := newFixture(t)
		_, err := fx.c.nextJobsPage(path, "https://evil.test/jobs?page=2", "")
		require.ErrorIs(t, err, ghactions.ErrAPI)
	})

	t.Run("idBase を持たずに repository の ID の形の次の頁を受けたら、リポジトリを照合した ID の形を返す", func(t *testing.T) {
		t.Parallel()
		fx := newFixture(t)
		fx.api.set("", `{"id":42,"full_name":"o/r"}`)
		got, err := fx.c.nextJobsPage(path, "https://api.test/repositories/42"+path+"&page=2", "")
		require.NoError(t, err)
		assert.Equal(t, "https://api.test/repositories/42", got)
	})

	t.Run("照合した ID と違う repository の ID の形の次の頁は ErrAPI を返す", func(t *testing.T) {
		t.Parallel()
		fx := newFixture(t)
		fx.api.set("", `{"id":42,"full_name":"o/r"}`)
		_, err := fx.c.nextJobsPage(path, "https://api.test/repositories/7"+path+"&page=2", "")
		require.ErrorIs(t, err, ghactions.ErrAPI)
	})

	t.Run("リポジトリの照合に失敗すれば ErrAPI を返す", func(t *testing.T) {
		t.Parallel()
		fx := newFixture(t)
		fx.api.set("", `{"id":42,"full_name":"other/r"}`)
		_, err := fx.c.nextJobsPage(path, "https://api.test/repositories/42"+path+"&page=2", "")
		require.ErrorIs(t, err, ghactions.ErrAPI)
		assert.ErrorContains(t, err, `full_name "other/r"`)
	})
}
