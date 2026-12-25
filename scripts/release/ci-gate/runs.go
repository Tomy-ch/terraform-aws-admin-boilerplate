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
	// errRateLimited は、API が rate limit で拒んだか、残りが閾値を切ったことを表す。
	errRateLimited = xerrors.New("workflow runs の API の rate limit で待ちます")
	// errRunsChanged は、頁を読む間に一覧が変わり、総数と読んだ run が合わないことを表す。問い合わせ直す。
	errRunsChanged = xerrors.New("workflow runs の一覧が読む間に変わりました")
	// errTransient は、届かない・途中で切れた・サーバの側の誤りで、問い合わせ直せば直りうることを表す。
	errTransient = xerrors.New("GitHub の API の一時的な失敗です")
)

// wfRun は、workflow の run 1つのうち、gate が読む値。ID は、同じ workflow のファイルの run のうち最も新しいものを選ぶのにだけ使う。
type wfRun struct {
	ID         int64     `json:"id"`
	Path       string    `json:"path"`
	Event      string    `json:"event"`
	HeadSHA    string    `json:"head_sha"`
	HeadBranch string    `json:"head_branch"`
	RunAttempt int       `json:"run_attempt"`
	Status     string    `json:"status"`
	Conclusion string    `json:"conclusion"`
	CreatedAt  time.Time `json:"created_at"`
	HTMLURL    string    `json:"html_url"`
	// HeadRepository は、head のブランチを持つリポジトリ。fork の Pull Request では fork の側。
	HeadRepository repoRef `json:"head_repository"`
	// PullRequests は、run に結び付いた Pull Request。同じ head を別の宛先へ出した Pull Request の run を分けるのに使う。
	PullRequests *[]runPull `json:"pull_requests"`
	// ambiguous は、宛先で照らした run が、別の宛先の Pull Request にも結び付くか、どの Pull Request にも結び付かないこと。
	// latestRuns が付ける。
	ambiguous bool
}

// pulls は、r に結び付いた Pull Request の並びを返す。
func (r wfRun) pulls() []runPull {
	if r.PullRequests == nil {
		return nil
	}
	return *r.PullRequests
}

// repoRef は、API の応答のリポジトリのうち、gate が読む値。消えたリポジトリでは零。
type repoRef struct {
	ID int64 `json:"id"`
}

// runPull は、run に結び付いた Pull Request のうち、gate が読む値。
type runPull struct {
	Base struct {
		Ref string `json:"ref"`
	} `json:"base"`
}

// runsQuery は、問い合わせる run の条件。branch が空なら、ブランチで絞らない。base が空でなければ、宛先が base の
// Pull Request に結び付いた run と、どの Pull Request にも結び付かない run を候補にし、別の宛先の Pull Request だけに
// 結び付いた run は数えない。
type runsQuery struct {
	headSHA string
	event   string
	branch  string
	base    string
}

// rateInfo は、応答の rate limit の残り。remaining が負なら、応答が値を持たなかった。
type rateInfo struct {
	remaining int
	reset     time.Time
}

// rateLimitedError は、rate limit で待つべき応答。reset が零でなければその時刻まで、零なら retryAfter だけ待つ。
type rateLimitedError struct {
	retryAfter time.Duration
	reset      time.Time
}

func (e rateLimitedError) Error() string {
	if !e.reset.IsZero() {
		return fmt.Sprintf("%v（%s まで）", errRateLimited, e.reset.UTC().Format(time.RFC3339))
	}
	return fmt.Sprintf("%v（%s）", errRateLimited, e.retryAfter)
}

func (e rateLimitedError) Unwrap() error { return errRateLimited }

// runsLister は、q に当たる workflow runs を全頁返す。
type runsLister func(ctx context.Context, q runsQuery) ([]wfRun, rateInfo, error)

// runCreated は、ID の workflow run が作られた時刻を返す。
type runCreated func(ctx context.Context, id int64) (time.Time, error)

// runsAPI は、gate が使う GitHub の API。
type runsAPI struct {
	list    runsLister
	created runCreated
	pulls   pullsLister
	jobs    jobsLister
}

// ghAPI は、GitHub の REST API を読む runsAPI を返す。base は API の URL、repo は owner/name。
func ghAPI(client *http.Client, base, repo, token string) runsAPI {
	repoURL := strings.TrimSuffix(base, "/") + "/repos/" + repo
	root := repoURL + "/actions/runs"
	return runsAPI{
		list: func(ctx context.Context, q runsQuery) ([]wfRun, rateInfo, error) {
			return ghRuns(ctx, client, root, token, q)
		},
		created: func(ctx context.Context, id int64) (time.Time, error) {
			return ghRunCreated(ctx, client, root, token, id)
		},
		pulls: func(ctx context.Context, owner, branch string) ([]listedPull, error) {
			return ghPulls(ctx, client, repoURL, token, owner, branch)
		},
		jobs: func(ctx context.Context, id int64, attempt int) ([]runJob, int, error) {
			return ghJobs(ctx, client, root, token, id, attempt)
		},
	}
}

// ghRuns は、q に当たる run を全頁読む。読む間に総数が変わったか、同じ run が2度現れたか、読んだ数が総数と合わなければ
// errRunsChanged、続きの頁があるのに rate limit の残りが rateFloor を切ったら reset まで待つ rateLimitedError にする。
func ghRuns(ctx context.Context, client *http.Client, root, token string, q runsQuery) ([]wfRun, rateInfo, error) {
	var (
		all   []wfRun
		total = -1
		seen  = map[int64]bool{}
		rate  = rateInfo{remaining: -1}
	)
	for page := 1; ; page++ {
		runs, n, r, err := ghRunsPage(ctx, client, root, token, q, page)
		if err != nil {
			return nil, rate, err
		}
		rate = r
		if total >= 0 && n != total {
			return nil, rate, xerrors.Wrapf(errRunsChanged, "総数 %d → %d", total, n)
		}
		total = n
		if all, err = appendUnseen(all, seen, runs); err != nil {
			return nil, rate, err
		}
		if len(runs) < runsPerPage || len(all) >= total {
			if len(all) != total {
				return nil, rate, xerrors.Wrapf(errRunsChanged, "総数 %d に対して %d 件", total, len(all))
			}
			return all, rate, nil
		}
		if rate.remaining >= 0 && rate.remaining < rateFloor && !rate.reset.IsZero() {
			return nil, rate, rateLimitedError{reset: rate.reset}
		}
	}
}

// appendUnseen は、頁の runs を all へ足す。seen に在る run が現れたら errRunsChanged にする。
func appendUnseen(all []wfRun, seen map[int64]bool, runs []wfRun) ([]wfRun, error) {
	for _, run := range runs {
		if seen[run.ID] {
			return nil, xerrors.Wrapf(errRunsChanged, "run %d が2度現れました", run.ID)
		}
		seen[run.ID] = true
		all = append(all, run)
	}
	return all, nil
}

// ghRunsPage は、workflow runs の API の頁 page を読む。run が判定に要る値を欠いていれば errRunsAPI にする。
func ghRunsPage(ctx context.Context, client *http.Client, root, token string, q runsQuery, page int) ([]wfRun, int, rateInfo, error) {
	v := url.Values{"head_sha": {q.headSHA}, "event": {q.event}, "per_page": {strconv.Itoa(runsPerPage)}, "page": {strconv.Itoa(page)}}
	if q.branch != "" {
		v.Set("branch", q.branch)
	}
	body, rate, err := ghGet(ctx, client, root+"?"+v.Encode(), token)
	if err != nil {
		return nil, 0, rate, err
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
	for _, r := range *parsed.WorkflowRuns {
		if err := checkRun(r, q.branch != ""); err != nil {
			return nil, 0, rate, err
		}
	}
	return *parsed.WorkflowRuns, *parsed.TotalCount, rate, nil
}

// checkRun は、run が判定に要る値をすべて持つかを確かめる。完了した run は結論も、ブランチで照らすとき（byBranch）は
// head_branch も要る。pull_requests の欠落は、鮮度で絞った後に latestRuns が宛先の曖昧として扱う。
func checkRun(r wfRun, byBranch bool) error {
	var missing []string
	for _, f := range []struct {
		name string
		ok   bool
	}{
		{"id", r.ID > 0},
		{"path", r.Path != ""},
		{"event", r.Event != ""},
		{"head_sha", r.HeadSHA != ""},
		{"head_branch", !byBranch || r.HeadBranch != ""},
		{"run_attempt", r.RunAttempt >= 1},
		{"status", r.Status != ""},
		{"created_at", !r.CreatedAt.IsZero()},
		{"conclusion", r.Status != "completed" || r.Conclusion != ""},
	} {
		if !f.ok {
			missing = append(missing, f.name)
		}
	}
	if len(missing) > 0 {
		return xerrors.Wrapf(errRunsAPI, "run %d（%s）に %s がありません", r.ID, r.Path, strings.Join(missing, "・"))
	}
	return nil
}

// ghRunCreated は、ID の run の created_at を読む。
func ghRunCreated(ctx context.Context, client *http.Client, root, token string, id int64) (time.Time, error) {
	body, _, err := ghGet(ctx, client, root+"/"+strconv.FormatInt(id, 10), token)
	if err != nil {
		return time.Time{}, err
	}
	var parsed struct {
		CreatedAt time.Time `json:"created_at"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return time.Time{}, xerrors.Wrapf(errRunsAPI, "%v", err)
	}
	if parsed.CreatedAt.IsZero() {
		return time.Time{}, xerrors.Wrapf(errRunsAPI, "run %d に created_at がありません", id)
	}
	return parsed.CreatedAt, nil
}

// ghGet は、u を GET して本文と rate limit の残りを返す。403・429 で Retry-After か残り0を持つ応答は rateLimitedError、
// ほかの 2xx でない応答は errRunsAPI にする。届かない・本文が切れた・5xx・待ち時間の分からない 429 は [transient] を付ける。
func ghGet(ctx context.Context, client *http.Client, u, token string) ([]byte, rateInfo, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, rateInfo{remaining: -1}, xerrors.Wrapf(errRunsAPI, "%v", err)
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := client.Do(req)
	if err != nil {
		return nil, rateInfo{remaining: -1}, transient(xerrors.Wrapf(errRunsAPI, "%v", err))
	}
	defer func() { _ = resp.Body.Close() }()
	rate := readRate(resp.Header)
	body, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return nil, rate, transient(xerrors.Wrapf(errRunsAPI, "%v", err))
	}
	if resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusTooManyRequests {
		if wait, ok := retryWait(resp.Header, rate); ok {
			return nil, rate, rateLimitedError{retryAfter: wait}
		}
	}
	if resp.StatusCode/100 != 2 {
		err := xerrors.Wrapf(errRunsAPI, "HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
		if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= http.StatusInternalServerError {
			err = transient(err)
		}
		return nil, rate, err
	}
	return body, rate, nil
}

// transientError は、一時的な失敗 err。err としても errTransient としても読める。
type transientError struct{ err error }

func transient(err error) error { return transientError{err: err} }

func (e transientError) Error() string { return e.err.Error() }

func (e transientError) Unwrap() []error { return []error{errTransient, e.err} }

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

// retryWait は、rate limit で拒まれた応答の待ち時間を返す。Retry-After（秒）を優先し、無ければ残りが0のとき1分
// （reset との差は呼び手の時計でしか引けない）。どちらも無ければ ok は false。
func retryWait(h http.Header, rate rateInfo) (time.Duration, bool) {
	if v, err := strconv.Atoi(h.Get("Retry-After")); err == nil && v >= 0 {
		return time.Duration(v) * time.Second, true
	}
	if rate.remaining == 0 {
		return time.Minute, true
	}
	return 0, false
}
