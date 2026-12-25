package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// eventOf は、リポジトリ repo のブランチ ref の head から出した Pull Request の、イベントの payload。
func eventOf(number int, head, ref string, repo int64) map[string]any {
	return map[string]any{"pull_request": map[string]any{"number": number, "head": map[string]any{
		"sha": head, "ref": ref, "repo": map[string]any{"id": repo},
	}}}
}

func eventFile(t *testing.T, event any) string {
	t.Helper()
	raw, err := json.Marshal(event)
	require.NoError(t, err)
	path := filepath.Join(t.TempDir(), "event.json")
	require.NoError(t, os.WriteFile(path, raw, 0o600))
	return path
}

var self = ownPull{number: 7, headSHA: headSHA, headRef: "feature/x", headRepo: 100, base: prTarget}

func Test_readOwnPull(t *testing.T) {
	t.Parallel()

	t.Run("payload の Pull Request を読む", func(t *testing.T) {
		t.Parallel()
		got, err := readOwnPull(eventFile(t, eventOf(7, headSHA, "feature/x", 100)), headSHA, prTarget)
		require.NoError(t, err)
		assert.Equal(t, self, got)
	})

	t.Run("head のリポジトリが消えていても読む", func(t *testing.T) {
		t.Parallel()
		event := map[string]any{"pull_request": map[string]any{"number": 7, "head": map[string]any{"sha": headSHA, "ref": "feature/x", "repo": nil}}}
		got, err := readOwnPull(eventFile(t, event), headSHA, prTarget)
		require.NoError(t, err)
		assert.Zero(t, got.headRepo)
	})

	for name, event := range map[string]any{
		"head が違う":              eventOf(7, "other", "feature/x", 100),
		"番号が無い":                 eventOf(0, headSHA, "feature/x", 100),
		"ブランチ名が無い":              eventOf(7, headSHA, "", 100),
		"Pull Request のイベントでない": map[string]any{"ref": "refs/heads/x"},
		"形が違う":                  []string{"x"},
	} {
		t.Run(name+"なら使い方の誤り", func(t *testing.T) {
			t.Parallel()
			_, err := readOwnPull(eventFile(t, event), headSHA, prTarget)
			require.ErrorIs(t, err, errUsage)
		})
	}

	t.Run("正しい object の後に余分な字があれば使い方の誤り", func(t *testing.T) {
		t.Parallel()
		path := eventFile(t, eventOf(7, headSHA, "feature/x", 100))
		raw, err := os.ReadFile(path) //nolint:gosec // t.TempDir の下
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(path, append(raw, '{'), 0o600))
		_, err = readOwnPull(path, headSHA, prTarget)
		require.ErrorIs(t, err, errUsage)
	})

	t.Run("パスが空か、ファイルが無ければ使い方の誤り", func(t *testing.T) {
		t.Parallel()
		_, err := readOwnPull("", headSHA, prTarget)
		require.ErrorIs(t, err, errUsage)
		_, err = readOwnPull(filepath.Join(t.TempDir(), "none"), headSHA, prTarget)
		require.ErrorIs(t, err, errUsage)
	})
}

func Test_ghPull(t *testing.T) {
	t.Parallel()

	read := func(t *testing.T, status int, body string) (pullState, error) {
		t.Helper()
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			assert.Equal(t, "/repos/o/r/pulls/7", r.URL.Path)
			assert.Equal(t, "Bearer tok", r.Header.Get("Authorization"))
			w.WriteHeader(status)
			_, _ = w.Write([]byte(body))
		}))
		t.Cleanup(srv.Close)
		return ghAPI(srv.Client(), srv.URL, "o/r", "tok").pull(context.Background(), 7)
	}

	t.Run("head の commit と base を読む", func(t *testing.T) {
		t.Parallel()
		got, err := read(t, http.StatusOK, `{"number": 7, "head": {"sha": "h"}, "base": {"ref": "release/v0.2.0"}}`)
		require.NoError(t, err)
		assert.Equal(t, pullState{headSHA: "h", base: prTarget}, got)
	})

	for name, c := range map[string]struct {
		status int
		body   string
	}{
		"head.sha が無い": {http.StatusOK, `{"base": {"ref": "x"}}`},
		"base.ref が無い": {http.StatusOK, `{"head": {"sha": "h"}}`},
		"null":         {http.StatusOK, `null`},
		"JSON でない":     {http.StatusOK, `{`},
		"404":          {http.StatusNotFound, `{}`},
	} {
		t.Run(name+"なら errRunsAPI", func(t *testing.T) {
			t.Parallel()
			_, err := read(t, c.status, c.body)
			require.ErrorIs(t, err, errRunsAPI)
		})
	}
}

func Test_ownPull_unchanged(t *testing.T) {
	t.Parallel()
	require.NoError(t, self.unchanged(pullState{headSHA: headSHA, base: prTarget}))
	require.ErrorIs(t, self.unchanged(pullState{headSHA: "x", base: prTarget}), errPullMoved)
	require.ErrorIs(t, self.unchanged(pullState{headSHA: headSHA, base: "x"}), errPullMoved)
}

func Test_ownPull_started(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		change func(*wfRun)
		want   bool
	}{
		"番号と base が同じなら数える":       {func(*wfRun) {}, true},
		"番号が違えば数えない":              {func(r *wfRun) { r.DisplayTitle = titleOf(77, prTarget) }, false},
		"base が違えば数えない":           {func(r *wfRun) { r.DisplayTitle = titleOf(7, prTarget+"1") }, false},
		"題がその形でなければ数えない":          {func(r *wfRun) { r.DisplayTitle = "x " + titleOf(7, prTarget) }, false},
		"題が空なら数えない":               {func(r *wfRun) { r.DisplayTitle = "" }, false},
		"head のリポジトリが違えば数えない":     {func(r *wfRun) { r.HeadRepository.ID = 200 }, false},
		"head のブランチが違えば数えない":      {func(r *wfRun) { r.HeadBranch = "feature/y" }, false},
		"head のリポジトリが消えていれば題で数える": {func(r *wfRun) { r.HeadRepository.ID = 0 }, true},
		"head のブランチが無ければ題で数える":    {func(r *wfRun) { r.HeadBranch = "" }, true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := done(1, wfA, "success")
			c.change(&r)
			assert.Equal(t, c.want, self.started(r))
		})
	}

	t.Run("自分の head のリポジトリが消えていれば題で数える", func(t *testing.T) {
		t.Parallel()
		own := self
		own.headRepo = 0
		assert.True(t, own.started(done(1, wfA, "success")))
	})
}

func Test_ownRuns(t *testing.T) {
	t.Parallel()

	t.Run("自分の run だけを、rate と合わせて返す", func(t *testing.T) {
		t.Parallel()
		other := done(2, wfB, "failure")
		other.DisplayTitle = titleOf(8, prTarget)
		list, _ := listSeq(t, prQuery, runs(done(1, wfA, "success"), other))
		got, rate, err := ownRuns(list, self)(context.Background(), prQuery)
		require.NoError(t, err)
		assert.Equal(t, []wfRun{done(1, wfA, "success")}, got)
		assert.Equal(t, 900, rate.remaining)
	})

	t.Run("一覧の誤りはそのまま返す", func(t *testing.T) {
		t.Parallel()
		list, _ := listSeq(t, prQuery, fails(errRunsChanged))
		_, _, err := ownRuns(list, self)(context.Background(), prQuery)
		require.ErrorIs(t, err, errRunsChanged)
	})
}
