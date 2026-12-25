package main

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// openedAt は、試しの Pull Request が作られた時刻。
var openedAt = t0.Add(-time.Hour).UTC()

// eventOf は、リポジトリ repo（所有者 owner）のブランチ ref の head から出した Pull Request の、イベントの payload。
func eventOf(number int, head, ref string, repo int64, owner string) map[string]any {
	return map[string]any{"pull_request": map[string]any{"number": number, "created_at": openedAt, "head": map[string]any{
		"sha": head, "ref": ref, "repo": map[string]any{"id": repo, "owner": map[string]any{"login": owner}},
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

func pullOf(number int, head string, repo int64, base string) listedPull {
	var p listedPull
	p.Number, p.Head.SHA, p.Head.Repo.ID, p.Base.Ref = number, head, repo, base
	return p
}

func closedAt(p listedPull, at time.Time) listedPull {
	p.ClosedAt = at
	return p
}

var self = ownPull{number: 7, headSHA: headSHA, headRef: "feature/x", headRepo: 100, headOwner: "own", base: prTarget, created: openedAt}

// loose は、リポジトリ repo のブランチ branch の、どの Pull Request にも結び付かない run。
func loose(id, repo int64, branch string) wfRun {
	r := done(id, wfA, "success")
	r.PullRequests, r.HeadRepository.ID, r.HeadBranch = pullsTo(), repo, branch
	return r
}

func Test_readOwnPull(t *testing.T) {
	t.Parallel()

	t.Run("payload の Pull Request を読む", func(t *testing.T) {
		t.Parallel()
		got, err := readOwnPull(eventFile(t, eventOf(7, headSHA, "feature/x", 100, "own")), headSHA, prTarget)
		require.NoError(t, err)
		assert.Equal(t, self, got)
	})

	t.Run("head のリポジトリが消えていても読む", func(t *testing.T) {
		t.Parallel()
		event := map[string]any{"pull_request": map[string]any{"number": 7, "created_at": openedAt, "head": map[string]any{"sha": headSHA, "ref": "feature/x", "repo": nil}}}
		got, err := readOwnPull(eventFile(t, event), headSHA, prTarget)
		require.NoError(t, err)
		assert.Zero(t, got.headRepo)
	})

	for name, event := range map[string]any{
		"head が違う":              eventOf(7, "other", "feature/x", 100, "own"),
		"番号が無い":                 eventOf(0, headSHA, "feature/x", 100, "own"),
		"ブランチ名が無い":              eventOf(7, headSHA, "", 100, "own"),
		"Pull Request のイベントでない": map[string]any{"ref": "refs/heads/x"},
		"作成時刻が無い":               map[string]any{"pull_request": map[string]any{"number": 7, "head": map[string]any{"sha": headSHA, "ref": "feature/x"}}},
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
		path := eventFile(t, eventOf(7, headSHA, "feature/x", 100, "own"))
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

func Test_ghPulls(t *testing.T) {
	t.Parallel()

	t.Run("閉じたものも含めて、head で絞った先頭の頁を読む", func(t *testing.T) {
		t.Parallel()
		srv := runsServer(t, nil, func(w http.ResponseWriter, r *http.Request) {
			q := r.URL.Query()
			assert.Equal(t, []string{"all", "own:feature/a&b", "100"}, []string{q.Get("state"), q.Get("head"), q.Get("per_page")})
			_, _ = w.Write([]byte(`[{"number": 7, "state": "closed", "closed_at": "2026-01-02T03:04:05Z", "head": {"sha": "h", "repo": {"id": 100}}, "base": {"ref": "release/v0.2.0"}},
				{"number": 8, "closed_at": null, "head": {"sha": "h", "repo": null}, "base": {"ref": "x"}}]`))
		})
		got, err := ghPulls(context.Background(), srv.Client(), srv.URL, "tok", "own", "feature/a&b")
		require.NoError(t, err)
		assert.Equal(t, []listedPull{closedAt(pullOf(7, headSHA, 100, prTarget), time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)), pullOf(8, headSHA, 0, "x")}, got)
	})

	for name, h := range map[string]http.HandlerFunc{
		"権限が無い":    func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusForbidden) },
		"本文が null": func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(`null`)) },
		"番号の無い行が在る": func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(`[{"head": {"sha": "h"}, "base": {"ref": "x"}}]`))
		},
		"head の commit の無い行が在る": func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(`[{"number": 8, "head": {}, "base": {"ref": "x"}}]`))
		},
		"base の無い行が在る": func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(`[{"number": 8, "head": {"sha": "h"}}]`))
		},
		"本文が一覧の形でない": func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(`{}`)) },
	} {
		t.Run(name+"なら errRunsAPI", func(t *testing.T) {
			t.Parallel()
			srv := runsServer(t, nil, h)
			_, err := ghPulls(context.Background(), srv.Client(), srv.URL, "tok", "own", "x")
			require.ErrorIs(t, err, errRunsAPI)
		})
	}
}

func Test_ownsHead(t *testing.T) {
	t.Parallel()
	mine := pullOf(7, headSHA, 100, prTarget)
	full := make([]listedPull, pullsPerPage-1, pullsPerPage)
	for i := range full {
		full[i] = pullOf(i+100, "old", 100, prTarget)
	}
	full[0] = mine

	for name, c := range map[string]struct {
		ps   []listedPull
		want bool
	}{
		"自分だけなら決められる":                             {[]listedPull{mine}, true},
		"同じブランチの古い commit の Pull Request は妨げない":   {[]listedPull{mine, pullOf(8, "old", 100, "hotfix/x")}, true},
		"同じ commit を同じ base へ出し直していても決められる":       {[]listedPull{mine, pullOf(6, headSHA, 100, prTarget)}, true},
		"同じ commit を別の base へ出していれば決めない":          {[]listedPull{mine, pullOf(8, headSHA, 100, "hotfix/x")}, false},
		"別の base のものが、数える run の下限より前に閉じていれば決められる": {[]listedPull{mine, closedAt(pullOf(8, headSHA, 100, "hotfix/x"), t0.Add(-time.Second))}, true},
		"別の base のものが、数える run の下限と同時に閉じていれば決めない":  {[]listedPull{mine, closedAt(pullOf(8, headSHA, 100, "hotfix/x"), t0)}, false},
		"別の base のものが先に並んでも決めない":                  {[]listedPull{pullOf(8, headSHA, 100, "hotfix/x"), mine}, false},
		"一覧が空なら決めない":                              {nil, false},
		"自分が一覧に無ければ決めない":                          {[]listedPull{pullOf(8, headSHA, 100, prTarget)}, false},
		"自分の head が進んでいれば決めない":                    {[]listedPull{pullOf(7, "new", 100, prTarget)}, false},
		"自分の base が替わっていれば決めない":                   {[]listedPull{pullOf(7, headSHA, 100, "hotfix/x")}, false},
		"自分の head のリポジトリが違えば決めない":                 {[]listedPull{pullOf(7, headSHA, 200, prTarget)}, false},
		"一覧が99件なら決められる":                           {full, true},
		"一覧が100件なら、続きが在りうるので決めない":                 {append(full, pullOf(1, "old", 100, prTarget)), false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, c.want, ownsHead(c.ps, self, t0))
		})
	}
}

func Test_ownPull_foreign(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		run  wfRun
		want bool
	}{
		"head が同じ": {loose(1, 100, "feature/x"), false},
		"リポジトリが違う": {loose(1, 200, "feature/x"), true},
		"リポジトリが分からなくても、ブランチが違う": {loose(1, 0, "feature/y"), true},
		"ブランチが分からなくても、リポジトリが違う": {loose(1, 200, ""), true},
		"ブランチが違う":           {loose(1, 100, "feature/y"), true},
		"リポジトリが分からなければ言えない": {loose(1, 0, "feature/x"), false},
		"ブランチが分からなければ言えない":  {loose(1, 100, ""), false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, c.want, self.foreign(c.run))
		})
	}
}

func Test_attribute(t *testing.T) {
	t.Parallel()
	bound := loose(1, 100, "feature/x")
	bound.PullRequests = pullsTo(prTarget)
	other := done(2, wfA, "success")
	other.PullRequests = pullsTo("hotfix/x")

	t.Run("自分の head の run を自分の base に結び付ける", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, []wfRun{bound}, attribute([]wfRun{loose(1, 100, "feature/x")}, self, true))
	})

	t.Run("自分のものと決められなければ、結び付いた run も宛先の分からないものにする", func(t *testing.T) {
		t.Parallel()
		for _, r := range attribute([]wfRun{loose(1, 100, "feature/x"), bound}, self, false) {
			assert.Nil(t, r.PullRequests)
		}
	})

	t.Run("head のリポジトリかブランチの分からない run は、宛先の分からないものにする", func(t *testing.T) {
		t.Parallel()
		for _, r := range attribute([]wfRun{loose(1, 0, "feature/x"), loose(2, 100, "")}, self, true) {
			assert.Nil(t, r.PullRequests)
		}
	})

	t.Run("別の base の Pull Request だけに結び付いた run は、決められるかによらず変えない", func(t *testing.T) {
		t.Parallel()
		for _, owns := range []bool{true, false} {
			assert.Equal(t, []wfRun{other}, attribute([]wfRun{other}, self, owns))
		}
	})

	t.Run("自分の base に結び付いた run は、決められれば変えない", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, []wfRun{bound}, attribute([]wfRun{bound}, self, true))
	})
}

func Test_wfRun_unattached(t *testing.T) {
	t.Parallel()

	t.Run("Pull Request の並びが空のときだけ true", func(t *testing.T) {
		t.Parallel()
		assert.False(t, wfRun{}.unattached())
		assert.True(t, wfRun{PullRequests: pullsTo()}.unattached())
		assert.False(t, wfRun{PullRequests: pullsTo(prTarget)}.unattached())
	})
}

func Test_wfRun_headKnown(t *testing.T) {
	t.Parallel()

	t.Run("リポジトリとブランチの両方が分かるときだけ true", func(t *testing.T) {
		t.Parallel()
		assert.True(t, loose(1, 100, "feature/x").headKnown())
		assert.False(t, loose(1, 0, "feature/x").headKnown())
		assert.False(t, loose(1, 100, "").headKnown())
	})
}

func Test_attributed(t *testing.T) {
	t.Parallel()
	waits := func([]wfRun) bool { return false }
	passes := func([]wfRun) bool { return true }
	attached := func(id, repo int64, branch string) wfRun {
		r := loose(id, repo, branch)
		r.PullRequests = pullsTo(prTarget)
		return r
	}

	t.Run("run の一覧の後に Pull Request の一覧を読み、自分の run を結び付ける", func(t *testing.T) {
		t.Parallel()
		var calls []string
		list := func(context.Context, runsQuery) ([]wfRun, rateInfo, error) {
			calls = append(calls, "runs")
			return []wfRun{loose(1, 100, "feature/x"), loose(2, 100, "feature/y"), loose(3, 200, "feature/x")}, rateInfo{remaining: 5}, nil
		}
		pulls := func(_ context.Context, owner, branch string) ([]listedPull, error) {
			calls = append(calls, "pulls "+owner+":"+branch)
			return []listedPull{pullOf(7, headSHA, 100, prTarget)}, nil
		}
		got, rate, err := attributed(list, pulls, self, t0, waits)(context.Background(), prQuery)
		require.NoError(t, err)
		assert.Equal(t, []string{"runs", "pulls own:feature/x"}, calls)
		assert.Equal(t, rateInfo{remaining: 5}, rate)
		assert.Equal(t, []wfRun{attached(1, 100, "feature/x")}, got)
	})

	unknown := done(1, wfA, "success")
	unknown.PullRequests, unknown.HeadRepository.ID = nil, 100
	gone := self
	gone.headRepo = 0
	for name, c := range map[string]struct {
		run wfRun
		own ownPull
	}{
		"結び付かない run が since より前のものだけ":    {createdAt(loose(1, 100, "feature/x"), -time.Second), self},
		"pull_requests の欄が無い":            {unknown, self},
		"どの run も Pull Request に結び付いている": {attached(1, 100, "feature/x"), self},
	} {
		t.Run(name+"なら Pull Request の一覧を読まない", func(t *testing.T) {
			t.Parallel()
			list, _ := listSeq(t, prQuery, runs(c.run))
			got, _, err := attributed(list, nil, c.own, t0, waits)(context.Background(), prQuery)
			require.NoError(t, err)
			assert.Equal(t, []wfRun{c.run}, got)
		})
	}

	t.Run("Pull Request の一覧を読まないときも、別の head の run は落とす", func(t *testing.T) {
		t.Parallel()
		list, _ := listSeq(t, prQuery, runs(loose(1, 200, "feature/x"), loose(2, 100, "feature/y")))
		got, _, err := attributed(list, nil, self, t0, waits)(context.Background(), prQuery)
		require.NoError(t, err)
		assert.Empty(t, got)
	})

	t.Run("Pull Request に結び付いていても別の head の run は落とし、自分の head の run は残す", func(t *testing.T) {
		t.Parallel()
		mine := attached(1, 100, "feature/x")
		for _, own := range []ownPull{self, gone} {
			list, _ := listSeq(t, prQuery, runs(mine, attached(2, 100, "feature/y"), attached(3, 0, "feature/y")))
			got, _, err := attributed(list, nil, own, t0, waits)(context.Background(), prQuery)
			require.NoError(t, err)
			assert.Equal(t, []wfRun{mine}, got)
		}
	})

	t.Run("head のリポジトリかブランチの分からない run は、Pull Request に結び付いていても、自分のものと決めない", func(t *testing.T) {
		t.Parallel()
		list, _ := listSeq(t, prQuery, runs(attached(1, 100, ""), attached(2, 0, "feature/x")))
		got, _, err := attributed(list, nil, self, t0, waits)(context.Background(), prQuery)
		require.NoError(t, err)
		require.Len(t, got, 2)
		for _, r := range got {
			assert.Nil(t, r.PullRequests)
		}
	})

	t.Run("合格になる run は、自分に結び付いていても、同じ commit を別の base へ出した Pull Request が在れば自分のものと決めない", func(t *testing.T) {
		t.Parallel()
		mine := attached(1, 100, "feature/x")
		for name, c := range map[string]struct {
			other listedPull
			want  *[]runPull
		}{
			"確かめの間に閉じた": {closedAt(pullOf(8, headSHA, 100, "hotfix/x"), t0.Add(time.Second)), nil},
			"別の commit": {pullOf(8, "old", 100, "hotfix/x"), mine.PullRequests},
		} {
			list, _ := listSeq(t, prQuery, runs(mine))
			pulls := func(context.Context, string, string) ([]listedPull, error) {
				return []listedPull{pullOf(7, headSHA, 100, prTarget), c.other}, nil
			}
			got, _, err := attributed(list, pulls, self, t0, passes)(context.Background(), prQuery)
			require.NoError(t, err)
			require.Len(t, got, 1)
			assert.Equal(t, c.want, got[0].PullRequests, name)
		}
	})

	t.Run("自分の head のリポジトリが分からなければ、合格になる run も自分のものと決めない", func(t *testing.T) {
		t.Parallel()
		list, _ := listSeq(t, prQuery, runs(attached(1, 100, "feature/x")))
		got, _, err := attributed(list, nil, gone, t0, passes)(context.Background(), prQuery)
		require.NoError(t, err)
		require.Len(t, got, 1)
		assert.Nil(t, got[0].PullRequests)
	})

	t.Run("head の分からない run でも、別の base の Pull Request だけに結び付いていれば変えない", func(t *testing.T) {
		t.Parallel()
		other := attached(1, 100, "")
		other.PullRequests = pullsTo("hotfix/x")
		list, _ := listSeq(t, prQuery, runs(other))
		got, _, err := attributed(list, nil, self, t0, waits)(context.Background(), prQuery)
		require.NoError(t, err)
		assert.Equal(t, []wfRun{other}, got)
	})

	t.Run("自分の Pull Request の作成より前の run は、結び付きによらず落とし、作成と同時の run は残す", func(t *testing.T) {
		t.Parallel()
		reopened := self
		reopened.created = t0
		at := loose(3, 100, "feature/x")
		list, _ := listSeq(t, prQuery, runs(createdAt(loose(1, 100, "feature/x"), -time.Second), createdAt(done(2, wfA, "success"), -time.Second), at))
		pulls := func(context.Context, string, string) ([]listedPull, error) {
			return []listedPull{pullOf(7, headSHA, 100, prTarget), pullOf(6, headSHA, 100, prTarget)}, nil
		}
		got, _, err := attributed(list, pulls, reopened, t0.Add(-staleMargin), waits)(context.Background(), prQuery)
		require.NoError(t, err)
		require.Len(t, got, 1)
		assert.Equal(t, int64(3), got[0].ID)
	})

	t.Run("run の一覧を読めなければ、その誤りを返して Pull Request の一覧を読まない", func(t *testing.T) {
		t.Parallel()
		list, _ := listSeq(t, prQuery, fails(errRunsChanged))
		_, _, err := attributed(list, nil, self, t0, waits)(context.Background(), prQuery)
		require.ErrorIs(t, err, errRunsChanged)
	})

	t.Run("Pull Request の一覧を読めなければ、その誤りを返す", func(t *testing.T) {
		t.Parallel()
		list, _ := listSeq(t, prQuery, runs(loose(1, 100, "feature/x")))
		pulls := func(context.Context, string, string) ([]listedPull, error) { return nil, transient(errRunsAPI) }
		_, _, err := attributed(list, pulls, self, t0, waits)(context.Background(), prQuery)
		require.ErrorIs(t, err, errTransient)
	})
}
