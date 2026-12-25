package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// runsServer は、workflow runs の API の形で runs を per_page ごとに返す試しの server。handler が nil でなければ、それで
// 応答を差し替える。
func runsServer(t *testing.T, runs []wfRun, handler http.HandlerFunc) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "Bearer tok", r.Header.Get("Authorization"))
		if handler != nil {
			handler(w, r)
			return
		}
		assert.Equal(t, "/repos/o/r/actions/runs", r.URL.Path)
		assert.Equal(t, headSHA, r.URL.Query().Get("head_sha"))
		assert.Equal(t, "pull_request", r.URL.Query().Get("event"))
		page, _ := strconv.Atoi(r.URL.Query().Get("page"))
		per, _ := strconv.Atoi(r.URL.Query().Get("per_page"))
		from, to := min((page-1)*per, len(runs)), min(page*per, len(runs))
		w.Header().Set("X-RateLimit-Remaining", "321")
		w.Header().Set("X-RateLimit-Reset", "2000000")
		writeJSON(t, w, map[string]any{"total_count": len(runs), "workflow_runs": runs[from:to]})
	}))
	t.Cleanup(srv.Close)
	return srv
}

func writeJSON(t *testing.T, w http.ResponseWriter, v any) {
	t.Helper()
	require.NoError(t, json.NewEncoder(w).Encode(v))
}

func manyRuns(n int) []wfRun {
	var all []wfRun
	for i := range n {
		all = append(all, done(int64(i+1), fmt.Sprintf(".github/workflows/w%d.yaml", i), "success"))
	}
	return all
}

func listOf(srv *httptest.Server) runsLister {
	return ghAPI(srv.Client(), srv.URL, srv.URL+"/graphql", "o/r", "tok").list
}

func Test_ghAPI(t *testing.T) {
	t.Parallel()

	t.Run("list・created・jobs は REST の actions/runs の下を、pull は GraphQL の URL を読む", func(t *testing.T) {
		t.Parallel()
		srv := runsServer(t, nil, func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/repos/o/r/actions/runs":
				writeJSON(t, w, map[string]any{"total_count": 1, "workflow_runs": []wfRun{done(1, wfA, "success")}})
			case "/repos/o/r/actions/runs/42":
				writeJSON(t, w, map[string]any{"created_at": t0})
			case "/repos/o/r/actions/runs/42/attempts/1/jobs":
				writeJSON(t, w, map[string]any{"total_count": 1, "jobs": []runJob{{Name: "j"}}})
			case "/graphql":
				writeJSON(t, w, pullResponse("head", prTarget, []any{}))
			default:
				t.Errorf("想定しない path %s", r.URL.Path)
			}
		})
		api := ghAPI(srv.Client(), srv.URL+"/", srv.URL+"/graphql", "o/r", "tok")
		got, _, err := api.list(context.Background(), prQuery)
		require.NoError(t, err)
		assert.Len(t, got, 1)
		created, err := api.created(context.Background(), 42)
		require.NoError(t, err)
		assert.True(t, t0.Equal(created))
		jobs, total, err := api.jobs(context.Background(), 42, 1)
		require.NoError(t, err)
		assert.Equal(t, []runJob{{Name: "j"}}, jobs)
		assert.Equal(t, 1, total)
		pull, err := api.pull(context.Background(), 7)
		require.NoError(t, err)
		assert.Equal(t, pullState{headSHA: "head", base: prTarget, changes: []baseChange{}}, pull)
	})
}

func Test_ghRuns(t *testing.T) {
	t.Parallel()

	t.Run("全頁を読み、rate limit の残りを返す", func(t *testing.T) {
		t.Parallel()
		all := manyRuns(runsPerPage + 5)
		got, rate, err := listOf(runsServer(t, all, nil))(context.Background(), prQuery)
		require.NoError(t, err)
		assert.Len(t, got, len(all))
		assert.Equal(t, all[len(all)-1].ID, got[len(got)-1].ID)
		assert.Equal(t, rateInfo{remaining: 321, reset: time.Unix(2000000, 0)}, rate)
	})

	t.Run("run が0件なら空を返す", func(t *testing.T) {
		t.Parallel()
		got, _, err := listOf(runsServer(t, []wfRun{}, nil))(context.Background(), prQuery)
		require.NoError(t, err)
		assert.Empty(t, got)
	})

	t.Run("branch を指定すれば問い合わせに載せる", func(t *testing.T) {
		t.Parallel()
		srv := runsServer(t, nil, func(w http.ResponseWriter, r *http.Request) {
			assert.Equal(t, "release/v0.2.0", r.URL.Query().Get("branch"))
			writeJSON(t, w, map[string]any{"total_count": 0, "workflow_runs": []wfRun{}})
		})
		_, _, err := listOf(srv)(context.Background(), runsQuery{headSHA: headSHA, event: "push", branch: "release/v0.2.0"})
		require.NoError(t, err)
	})

	t.Run("総数より少なく読んで終われば errRunsChanged", func(t *testing.T) {
		t.Parallel()
		srv := runsServer(t, nil, func(w http.ResponseWriter, _ *http.Request) {
			writeJSON(t, w, map[string]any{"total_count": 2, "workflow_runs": []wfRun{done(1, wfA, "success")}})
		})
		_, _, err := listOf(srv)(context.Background(), prQuery)
		require.ErrorIs(t, err, errRunsChanged)
	})

	t.Run("総数より多く読めば errRunsChanged", func(t *testing.T) {
		t.Parallel()
		srv := runsServer(t, nil, func(w http.ResponseWriter, _ *http.Request) {
			writeJSON(t, w, map[string]any{"total_count": 1, "workflow_runs": []wfRun{done(1, wfA, "success"), done(2, wfB, "success")}})
		})
		_, _, err := listOf(srv)(context.Background(), prQuery)
		require.ErrorIs(t, err, errRunsChanged)
	})

	t.Run("頁の間で総数が変われば errRunsChanged", func(t *testing.T) {
		t.Parallel()
		all := manyRuns(runsPerPage + 1)
		srv := runsServer(t, nil, func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Query().Get("page") == "1" {
				writeJSON(t, w, map[string]any{"total_count": len(all), "workflow_runs": all[:runsPerPage]})
				return
			}
			writeJSON(t, w, map[string]any{"total_count": len(all) + 1, "workflow_runs": all[runsPerPage:]})
		})
		_, _, err := listOf(srv)(context.Background(), prQuery)
		require.ErrorIs(t, err, errRunsChanged)
	})

	t.Run("同じ run が2つの頁に現れれば errRunsChanged", func(t *testing.T) {
		t.Parallel()
		all := manyRuns(runsPerPage + 1)
		srv := runsServer(t, nil, func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Query().Get("page") == "1" {
				writeJSON(t, w, map[string]any{"total_count": len(all), "workflow_runs": all[:runsPerPage]})
				return
			}
			writeJSON(t, w, map[string]any{"total_count": len(all), "workflow_runs": all[:1]})
		})
		_, _, err := listOf(srv)(context.Background(), prQuery)
		require.ErrorIs(t, err, errRunsChanged)
	})

	t.Run("続きの頁があるのに残りが閾値を切れば、reset まで待つ rateLimitedError", func(t *testing.T) {
		t.Parallel()
		all := manyRuns(runsPerPage + 1)
		srv := runsServer(t, nil, func(w http.ResponseWriter, r *http.Request) {
			assert.Equal(t, "1", r.URL.Query().Get("page"))
			w.Header().Set("X-RateLimit-Remaining", strconv.Itoa(rateFloor-1))
			w.Header().Set("X-RateLimit-Reset", "3000000")
			writeJSON(t, w, map[string]any{"total_count": len(all), "workflow_runs": all[:runsPerPage]})
		})
		_, _, err := listOf(srv)(context.Background(), prQuery)
		var limited rateLimitedError
		require.ErrorAs(t, err, &limited)
		assert.Equal(t, time.Unix(3000000, 0), limited.reset)
	})

	t.Run("最後の頁で残りが閾値を切っても、読み終えた一覧を返す", func(t *testing.T) {
		t.Parallel()
		srv := runsServer(t, nil, func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("X-RateLimit-Remaining", "1")
			w.Header().Set("X-RateLimit-Reset", "3000000")
			writeJSON(t, w, map[string]any{"total_count": 1, "workflow_runs": []wfRun{done(1, wfA, "success")}})
		})
		got, rate, err := listOf(srv)(context.Background(), prQuery)
		require.NoError(t, err)
		assert.Len(t, got, 1)
		assert.Equal(t, 1, rate.remaining)
	})

	t.Run("届かなければ errRunsAPI", func(t *testing.T) {
		t.Parallel()
		srv := runsServer(t, nil, nil)
		srv.Close()
		_, _, err := listOf(srv)(context.Background(), prQuery)
		require.ErrorIs(t, err, errRunsAPI)
	})
}

func Test_ghRunsPage(t *testing.T) {
	t.Parallel()

	t.Run("頁の run と総数を返す", func(t *testing.T) {
		t.Parallel()
		srv := runsServer(t, []wfRun{done(1, wfA, "success")}, nil)
		got, total, _, err := ghRunsPage(context.Background(), srv.Client(), srv.URL+"/repos/o/r/actions/runs", "tok", prQuery, 1)
		require.NoError(t, err)
		assert.Equal(t, 1, total)
		require.Len(t, got, 1)
		want := done(1, wfA, "success")
		assert.True(t, want.CreatedAt.Equal(got[0].CreatedAt))
		want.CreatedAt, got[0].CreatedAt = time.Time{}, time.Time{}
		assert.Equal(t, want, got[0])
	})

	t.Run("応答の字面から、head のリポジトリ・URL・題を読む", func(t *testing.T) {
		t.Parallel()
		body := `{"total_count": 1, "workflow_runs": [{"id": 1, "path": "p", "event": "pull_request", "head_sha": "h", "head_branch": "feature/x", "run_attempt": 1,
			"status": "completed", "conclusion": "success", "created_at": "2026-01-01T00:00:00Z", "html_url": "https://example.com/runs/1",
			"head_repository": {"id": 100}, "display_title": "pr=7 base=release/v0.2.0 action=opened"}]}`
		srv := runsServer(t, nil, func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(body)) })
		got, _, _, err := ghRunsPage(context.Background(), srv.Client(), srv.URL, "tok", prQuery, 1)
		require.NoError(t, err)
		require.Len(t, got, 1)
		assert.Equal(t, int64(100), got[0].HeadRepository.ID)
		assert.Equal(t, "feature/x", got[0].HeadBranch)
		assert.Equal(t, "https://example.com/runs/1", got[0].HTMLURL)
		assert.Equal(t, titleOf(7, prTarget), got[0].DisplayTitle)
	})

	for name, body := range map[string]string{
		"本文が JSON でなければ errRunsAPI":      `{`,
		"workflow_runs が無ければ errRunsAPI": `{"total_count": 0}`,
		"total_count が無ければ errRunsAPI":   `{"workflow_runs": []}`,
		"run が head_sha を欠けば errRunsAPI": `{"total_count": 1, "workflow_runs": [{"id": 1, "path": "p", "event": "pull_request", "run_attempt": 1, "status": "completed", "conclusion": "failure", "created_at": "2026-01-01T00:00:00Z"}]}`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			srv := runsServer(t, nil, func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(body)) })
			_, _, _, err := ghRunsPage(context.Background(), srv.Client(), srv.URL, "tok", prQuery, 1)
			require.ErrorIs(t, err, errRunsAPI)
		})
	}
}

func Test_ghRunsPage_headBranch(t *testing.T) {
	t.Parallel()
	noBranch := `{"total_count": 1, "workflow_runs": [{"id": 1, "path": "p", "event": "pull_request", "head_sha": "h", "run_attempt": 1, "status": "completed", "conclusion": "success", "created_at": "2026-01-01T00:00:00Z"}]}`

	t.Run("Pull Request の問い合わせでは head_branch が無くても読む", func(t *testing.T) {
		t.Parallel()
		srv := runsServer(t, nil, func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(noBranch)) })
		got, _, _, err := ghRunsPage(context.Background(), srv.Client(), srv.URL, "tok", prQuery, 1)
		require.NoError(t, err)
		assert.Len(t, got, 1)
	})

	t.Run("題を読む", func(t *testing.T) {
		t.Parallel()
		body := `{"total_count": 1, "workflow_runs": [{"id": 1, "path": "p", "event": "pull_request", "head_sha": "h", "run_attempt": 1, "status": "completed", "conclusion": "success", "created_at": "2026-01-01T00:00:00Z", "display_title": "pr=7 base=release/v0.2.0 action=opened"}]}`
		srv := runsServer(t, nil, func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(body)) })
		got, _, _, err := ghRunsPage(context.Background(), srv.Client(), srv.URL, "tok", prQuery, 1)
		require.NoError(t, err)
		require.Len(t, got, 1)
		assert.Equal(t, titleOf(7, prTarget), got[0].DisplayTitle)
	})

	t.Run("ブランチで照らす問い合わせでは head_branch が無ければ errRunsAPI", func(t *testing.T) {
		t.Parallel()
		srv := runsServer(t, nil, func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(noBranch)) })
		_, _, _, err := ghRunsPage(context.Background(), srv.Client(), srv.URL, "tok", runsQuery{headSHA: "h", event: "push", branch: "release/v0.2.0"}, 1)
		require.ErrorIs(t, err, errRunsAPI)
	})
}

func Test_checkRun(t *testing.T) {
	t.Parallel()

	t.Run("値がそろった run は通す。完了していない run は結論が無くてよい", func(t *testing.T) {
		t.Parallel()
		require.NoError(t, checkRun(done(1, wfA, "success"), true))
		require.NoError(t, checkRun(running(1, wfA), true))
	})

	t.Run("ブランチで照らさなければ head_branch は無くてよい", func(t *testing.T) {
		t.Parallel()
		r := done(1, wfA, "success")
		r.HeadBranch = ""
		require.NoError(t, checkRun(r, false))
	})

	for name, broke := range map[string]func(*wfRun){
		"id":          func(r *wfRun) { r.ID = 0 },
		"path":        func(r *wfRun) { r.Path = "" },
		"event":       func(r *wfRun) { r.Event = "" },
		"head_sha":    func(r *wfRun) { r.HeadSHA = "" },
		"head_branch": func(r *wfRun) { r.HeadBranch = "" },
		"run_attempt": func(r *wfRun) { r.RunAttempt = 0 },
		"status":      func(r *wfRun) { r.Status = "" },
		"created_at":  func(r *wfRun) { r.CreatedAt = time.Time{} },
		"conclusion":  func(r *wfRun) { r.Conclusion = "" },
	} {
		t.Run(name+" を欠けば errRunsAPI で名指す", func(t *testing.T) {
			t.Parallel()
			r := done(1, wfA, "success")
			broke(&r)
			err := checkRun(r, true)
			require.ErrorIs(t, err, errRunsAPI)
			assert.Contains(t, err.Error(), name)
		})
	}
}

func Test_ghRunCreated(t *testing.T) {
	t.Parallel()

	t.Run("created_at を返す", func(t *testing.T) {
		t.Parallel()
		srv := runsServer(t, nil, func(w http.ResponseWriter, r *http.Request) {
			assert.Equal(t, "/runs/7", r.URL.Path)
			writeJSON(t, w, map[string]any{"created_at": t0})
		})
		got, err := ghRunCreated(context.Background(), srv.Client(), srv.URL+"/runs", "tok", 7)
		require.NoError(t, err)
		assert.True(t, t0.Equal(got))
	})

	for name, c := range map[string]struct {
		status int
		body   string
	}{
		"created_at が無ければ errRunsAPI": {http.StatusOK, `{}`},
		"本文が JSON でなければ errRunsAPI":   {http.StatusOK, `{`},
		"404 は errRunsAPI":            {http.StatusNotFound, `{}`},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			srv := runsServer(t, nil, func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(c.status)
				_, _ = w.Write([]byte(c.body))
			})
			_, err := ghRunCreated(context.Background(), srv.Client(), srv.URL, "tok", 7)
			require.ErrorIs(t, err, errRunsAPI)
		})
	}
}

func Test_ghGet(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		status int
		header map[string]string
		want   error
	}{
		"403 で Retry-After を持てば errRateLimited": {http.StatusForbidden, map[string]string{"Retry-After": "30"}, errRateLimited},
		"429 で残りが0なら errRateLimited":            {http.StatusTooManyRequests, map[string]string{"X-RateLimit-Remaining": "0"}, errRateLimited},
		"403 で待ちを決められなければ errRunsAPI":           {http.StatusForbidden, nil, errRunsAPI},
		"500 は errRunsAPI":                      {http.StatusInternalServerError, nil, errRunsAPI},
		"500 は一時的な失敗":                           {http.StatusInternalServerError, nil, errTransient},
		"待ちの分からない 429 は一時的な失敗":                  {http.StatusTooManyRequests, nil, errTransient},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			srv := runsServer(t, nil, func(w http.ResponseWriter, _ *http.Request) {
				for k, v := range c.header {
					w.Header().Set(k, v)
				}
				w.WriteHeader(c.status)
				_, _ = w.Write([]byte(`{"message": "x"}`))
			})
			_, _, err := ghGet(context.Background(), srv.Client(), srv.URL, "tok")
			require.ErrorIs(t, err, c.want)
		})
	}

	t.Run("Retry-After の長さを待ちにする", func(t *testing.T) {
		t.Parallel()
		srv := runsServer(t, nil, func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Retry-After", "45")
			w.WriteHeader(http.StatusForbidden)
		})
		_, _, err := ghGet(context.Background(), srv.Client(), srv.URL, "tok")
		var limited rateLimitedError
		require.ErrorAs(t, err, &limited)
		assert.Equal(t, 45*time.Second, limited.retryAfter)
	})

	t.Run("URL を組めなければ errRunsAPI", func(t *testing.T) {
		t.Parallel()
		_, _, err := ghGet(context.Background(), http.DefaultClient, "://bad", "tok")
		require.ErrorIs(t, err, errRunsAPI)
	})
}

func Test_ghGet_transient(t *testing.T) {
	t.Parallel()

	for name, code := range map[string]int{"404": http.StatusNotFound, "待ちの分からない 403": http.StatusForbidden, "422": http.StatusUnprocessableEntity} {
		t.Run(name+" は一時的な失敗にしない", func(t *testing.T) {
			t.Parallel()
			srv := runsServer(t, nil, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(code) })
			_, _, err := ghGet(context.Background(), srv.Client(), srv.URL, "tok")
			require.ErrorIs(t, err, errRunsAPI)
			assert.NotErrorIs(t, err, errTransient)
		})
	}

	t.Run("届かなければ一時的な失敗", func(t *testing.T) {
		t.Parallel()
		srv := httptest.NewServer(http.NotFoundHandler())
		srv.Close()
		_, _, err := ghGet(context.Background(), srv.Client(), srv.URL, "tok")
		require.ErrorIs(t, err, errTransient)
	})

	t.Run("本文が途中で切れれば一時的な失敗", func(t *testing.T) {
		t.Parallel()
		srv := runsServer(t, nil, func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Length", "10")
			_, _ = w.Write([]byte("{"))
		})
		_, _, err := ghGet(context.Background(), srv.Client(), srv.URL, "tok")
		require.ErrorIs(t, err, errTransient)
		require.ErrorIs(t, err, errRunsAPI)
	})
}

func Test_transient(t *testing.T) {
	t.Parallel()

	t.Run("元の誤りの文のまま、元の誤りとしても errTransient としても読める", func(t *testing.T) {
		t.Parallel()
		err := transient(errRunsAPI)
		assert.Equal(t, errRunsAPI.Error(), err.Error())
		require.ErrorIs(t, err, errRunsAPI)
		require.ErrorIs(t, err, errTransient)
	})
}

func Test_transientError_Error(t *testing.T) {
	t.Parallel()

	t.Run("元の誤りの文を返す", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, errRunsAPI.Error(), transientError{err: errRunsAPI}.Error())
	})
}

func Test_transientError_Unwrap(t *testing.T) {
	t.Parallel()

	t.Run("errTransient と元の誤りを返す", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, []error{errTransient, errRunsAPI}, transientError{err: errRunsAPI}.Unwrap())
	})
}

func Test_readRate(t *testing.T) {
	t.Parallel()

	t.Run("値が無ければ残りは -1", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, rateInfo{remaining: -1}, readRate(http.Header{}))
	})

	t.Run("残りと reset を読む", func(t *testing.T) {
		t.Parallel()
		h := http.Header{}
		h.Set("X-RateLimit-Remaining", "5")
		h.Set("X-RateLimit-Reset", "10")
		assert.Equal(t, rateInfo{remaining: 5, reset: time.Unix(10, 0)}, readRate(h))
	})
}

func Test_retryWait(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		h    http.Header
		rate rateInfo
		want time.Duration
		ok   bool
	}{
		"Retry-After を優先する":    {http.Header{"Retry-After": {"7"}}, rateInfo{remaining: 0}, 7 * time.Second, true},
		"残りが0なら1分":             {http.Header{}, rateInfo{remaining: 0}, time.Minute, true},
		"どちらも無ければ待ちを決めない":      {http.Header{}, rateInfo{remaining: -1}, 0, false},
		"負の Retry-After は使わない": {http.Header{"Retry-After": {"-1"}}, rateInfo{remaining: 3}, 0, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got, ok := retryWait(c.h, c.rate)
			assert.Equal(t, c.ok, ok)
			assert.Equal(t, c.want, got)
		})
	}
}

func Test_appendUnseen(t *testing.T) {
	t.Parallel()

	t.Run("初めての run を足して seen に記す", func(t *testing.T) {
		t.Parallel()
		seen := map[int64]bool{1: true}
		got, err := appendUnseen([]wfRun{{ID: 1}}, seen, []wfRun{{ID: 2}, {ID: 3}})
		require.NoError(t, err)
		assert.Equal(t, []wfRun{{ID: 1}, {ID: 2}, {ID: 3}}, got)
		assert.Equal(t, map[int64]bool{1: true, 2: true, 3: true}, seen)
	})

	t.Run("seen に在る run が現れたら errRunsChanged", func(t *testing.T) {
		t.Parallel()
		_, err := appendUnseen(nil, map[int64]bool{2: true}, []wfRun{{ID: 3}, {ID: 2}})
		require.ErrorIs(t, err, errRunsChanged)
	})

	t.Run("同じ頁の中で2度現れても errRunsChanged", func(t *testing.T) {
		t.Parallel()
		_, err := appendUnseen(nil, map[int64]bool{}, []wfRun{{ID: 4}, {ID: 4}})
		require.ErrorIs(t, err, errRunsChanged)
	})
}

func Test_ghSend(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		assert.NoError(t, err)
		assert.Equal(t, "Bearer tok", r.Header.Get("Authorization"))
		w.Header().Set("X-RateLimit-Remaining", "12")
		_, _ = w.Write([]byte(r.Method + " " + string(body)))
	}))
	t.Cleanup(srv.Close)

	t.Run("method と payload を送り、本文と rate limit の残りを返す", func(t *testing.T) {
		t.Parallel()
		got, rate, err := ghSend(context.Background(), srv.Client(), http.MethodPost, srv.URL, "tok", []byte(`{"a":1}`))
		require.NoError(t, err)
		assert.Equal(t, `POST {"a":1}`, string(got))
		assert.Equal(t, 12, rate.remaining)
	})
	t.Run("payload が無ければ本文を送らない", func(t *testing.T) {
		t.Parallel()
		got, _, err := ghSend(context.Background(), srv.Client(), http.MethodGet, srv.URL, "tok", nil)
		require.NoError(t, err)
		assert.Equal(t, "GET ", string(got))
	})
}
