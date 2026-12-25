package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"scripts/lib/xerrors"
)

// runsPerPage は、workflow runs の API の1頁の件数（上限）。
const runsPerPage = 100

var (
	// errRunsAPI は、workflow runs の API から読めないことを表す。
	errRunsAPI = xerrors.New("workflow runs の API から読めません")
	// errRateLimited は、API が rate limit で拒んだことを表す。retryAfter だけ待って問い合わせ直す。
	errRateLimited = xerrors.New("workflow runs の API が rate limit で拒みました")
)

// wfRun は、workflow の run 1つのうち、gate の判定が読む値。判定は path・event・head_sha・run_attempt・status・conclusion
// だけで行い、ID は同じ workflow のファイルの run のうち最も新しいものを選ぶのにだけ使う。
type wfRun struct {
	ID         int64  `json:"id"`
	Path       string `json:"path"`
	Event      string `json:"event"`
	HeadSHA    string `json:"head_sha"`
	RunAttempt int    `json:"run_attempt"`
	Status     string `json:"status"`
	Conclusion string `json:"conclusion"`
}

// rateInfo は、応答の rate limit の残り。remaining が負なら、応答が値を持たなかった。
type rateInfo struct {
	remaining int
	reset     time.Time
}

// rateLimitedError は、rate limit で拒まれた応答。retryAfter だけ待つ。
type rateLimitedError struct {
	retryAfter time.Duration
}

func (e rateLimitedError) Error() string {
	return fmt.Sprintf("%v（%s 待つ）", errRateLimited, e.retryAfter)
}

func (e rateLimitedError) Unwrap() error { return errRateLimited }

// runsLister は、head の SHA と event の workflow runs を全頁返す。
type runsLister func(ctx context.Context, headSHA, event string) ([]wfRun, rateInfo, error)

// ghRuns は、GitHub の REST API の workflow runs を読む runsLister を返す。base は API の URL（GITHUB_API_URL）、repo は
// owner/name（GITHUB_REPOSITORY）、token は GITHUB_TOKEN。
func ghRuns(client *http.Client, base, repo, token string) runsLister {
	return func(ctx context.Context, headSHA, event string) ([]wfRun, rateInfo, error) {
		var (
			all  []wfRun
			rate = rateInfo{remaining: -1}
		)
		for page := 1; ; page++ {
			runs, total, r, err := ghRunsPage(ctx, client, base, repo, token, headSHA, event, page)
			if err != nil {
				return nil, rate, err
			}
			rate = r
			all = append(all, runs...)
			if len(runs) < runsPerPage || len(all) >= total {
				return all, rate, nil
			}
		}
	}
}

// ghRunsPage は、workflow runs の API の頁 page を読む。403・429 で Retry-After か rate limit の残り0を持つ応答は
// rateLimitedError、ほかの 2xx でない応答と読めない本文は errRunsAPI にする。
func ghRunsPage(ctx context.Context, client *http.Client, base, repo, token, headSHA, event string, page int) ([]wfRun, int, rateInfo, error) {
	q := url.Values{"head_sha": {headSHA}, "event": {event}, "per_page": {strconv.Itoa(runsPerPage)}, "page": {strconv.Itoa(page)}}
	u := strings.TrimSuffix(base, "/") + "/repos/" + repo + "/actions/runs?" + q.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, 0, rateInfo{}, xerrors.Wrapf(errRunsAPI, "%v", err)
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, 0, rateInfo{}, xerrors.Wrapf(errRunsAPI, "%v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	rate := readRate(resp.Header)
	body, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return nil, 0, rate, xerrors.Wrapf(errRunsAPI, "%v", err)
	}
	if resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusTooManyRequests {
		if wait, ok := retryWait(resp.Header, rate); ok {
			return nil, 0, rate, rateLimitedError{retryAfter: wait}
		}
	}
	if resp.StatusCode/100 != 2 {
		return nil, 0, rate, xerrors.Wrapf(errRunsAPI, "HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	var parsed struct {
		TotalCount   *int     `json:"total_count"`
		WorkflowRuns *[]wfRun `json:"workflow_runs"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, 0, rate, xerrors.Wrapf(errRunsAPI, "%v", err)
	}
	if parsed.TotalCount == nil || parsed.WorkflowRuns == nil {
		return nil, 0, rate, xerrors.Wrap(errRunsAPI, "応答に total_count か workflow_runs がありません")
	}
	return *parsed.WorkflowRuns, *parsed.TotalCount, rate, nil
}

// readRate は、応答の x-ratelimit-remaining と x-ratelimit-reset を読む。無いか読めなければ remaining は -1。
func readRate(h http.Header) rateInfo {
	r := rateInfo{remaining: -1}
	if v, err := strconv.Atoi(h.Get("X-RateLimit-Remaining")); err == nil {
		r.remaining = v
	}
	if v, err := strconv.ParseInt(h.Get("X-RateLimit-Reset"), 10, 64); err == nil {
		r.reset = time.Unix(v, 0)
	}
	return r
}

// retryWait は、rate limit で拒まれた応答の待ち時間を返す。Retry-After を優先し、無ければ残りが0のときの reset までを
// 使う（その時刻は呼び手の時計で引けないので、Retry-After が無いときは1分にする）。どちらも無ければ ok は false。
func retryWait(h http.Header, rate rateInfo) (time.Duration, bool) {
	if v, err := strconv.Atoi(h.Get("Retry-After")); err == nil && v >= 0 {
		return time.Duration(v) * time.Second, true
	}
	if rate.remaining == 0 {
		return time.Minute, true
	}
	return 0, false
}
