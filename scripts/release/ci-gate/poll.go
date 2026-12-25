package main

import (
	"context"
	"fmt"
	"slices"
	"time"

	"scripts/lib/checksdecl"
	"scripts/lib/xerrors"
)

// 問い合わせの間隔と、起動しない検査と時間切れの閾値（ADR-0603 決定18）。rateFloor は、rate limit の残りがこれを切ったら
// reset まで待つ閾値で、ほかの job の API と 1,000 回/時を分け合うための余白。
const (
	pollInterval = 20 * time.Second
	notStarted   = 5 * time.Minute
	pollTimeout  = 60 * time.Minute
	rateFloor    = 100
)

var (
	// errNotStarted は、走るべき検査の run が、起動から notStarted たっても作られないことを表す。
	errNotStarted = xerrors.New("走るべき検査の workflow が起動していません")
	// errTimeout は、走るべき検査の run が、起動から pollTimeout たってもすべて完了しないことを表す。
	errTimeout = xerrors.New("走るべき検査が時間内に完了しません")
)

// expectation は、gate が run を待つ検査1つ。path は workflow のファイルのリポジトリ直下からのパス、should は走るべきか、
// required は合否に数えるか。
type expectation struct {
	name     string
	path     string
	required bool
	should   bool
}

// expectations は、判定する検査 d のうち走るべき検査 should から、gate が待つ検査の並びを返す。
func expectations(d checksdecl.Decl, should []string) []expectation {
	out := make([]expectation, 0, len(d.Checks))
	for _, c := range d.Checks {
		out = append(out, expectation{name: c.Name, path: ".github/workflows/" + c.Workflow, required: c.IsRequired(), should: slices.Contains(should, c.Name)})
	}
	return out
}

// latestRuns は、runs のうち event と headSHA の run を、workflow のファイルごとに最も新しい（ID の大きい）1つにして返す。
// API が返す run は、その run の最新の試行の値を持つ。
func latestRuns(runs []wfRun, event, headSHA string) map[string]wfRun {
	out := map[string]wfRun{}
	for _, r := range runs {
		if r.Event != event || r.HeadSHA != headSHA {
			continue
		}
		if prev, ok := out[r.Path]; !ok || r.ID > prev.ID {
			out[r.Path] = r
		}
	}
	return out
}

// pollVerdict は、問い合わせ1回の判定。
type pollVerdict int

const (
	pollPending pollVerdict = iota
	pollPass
	pollFail
)

// evaluate は、待つ検査 exps を、workflow のファイルごとの run latest と、起動からの経過 elapsed で判定し、表の行と判定を
// 返す。合否に数える検査で失敗が1つでもあれば pollFail、合否に数える走るべき検査がすべて success なら pollPass、
// ほかは pollPending。合否に数えない検査は待たず、いまの状態を表に載せる。
//
//   - 走るべき検査: run が無ければ、elapsed が notStarted 以上なら失敗（起動しない）、未満なら待つ。完了していなければ待つ。
//     完了して結論が success でなければ失敗
//   - 走るべきでない検査: 完了した run の結論が failure なら失敗。ほかは合格
func evaluate(exps []expectation, latest map[string]wfRun, elapsed time.Duration) ([]row, pollVerdict, error) {
	var (
		rows             []row
		failed           []string
		pending, notMade []string
		counted          int
	)
	for _, e := range exps {
		r, ok := latest[e.path]
		rw := row{Name: e.name, Required: e.required, Should: e.should, Result: runResult(r, ok)}
		switch {
		case !e.should:
			rw.OK = !ok || r.Status != "completed" || r.Conclusion != "failure"
		case !ok:
			if elapsed >= notStarted {
				rw.Result = "起動していない"
			} else {
				rw.Result = "未着"
			}
		case r.Status == "completed":
			rw.OK = r.Conclusion == "success"
		}
		rows = append(rows, rw)
		if !e.required {
			continue
		}
		counted++
		switch {
		case rw.OK:
		case e.should && !ok && elapsed >= notStarted:
			notMade = append(notMade, e.name)
		case e.should && (!ok || r.Status != "completed"):
			pending = append(pending, e.name)
		default:
			failed = append(failed, e.name)
		}
	}
	if counted == 0 {
		return rows, pollFail, checksdecl.ErrNoChecks
	}
	switch {
	case len(notMade) > 0:
		return rows, pollFail, xerrors.Wrapf(errNotStarted, "%s（起動から %s）", checksdecl.JoinNames(notMade), notStarted)
	case len(failed) > 0:
		return rows, pollFail, xerrors.Wrapf(errFailed, "%s", checksdecl.JoinNames(failed))
	case len(pending) > 0:
		return rows, pollPending, nil
	}
	return rows, pollPass, nil
}

// runResult は、表の結果の欄の字面を返す。
func runResult(r wfRun, ok bool) string {
	switch {
	case !ok:
		return "run なし"
	case r.Status != "completed":
		return fmt.Sprintf("%s（試行 %d）", r.Status, r.RunAttempt)
	default:
		return fmt.Sprintf("%s（試行 %d）", r.Conclusion, r.RunAttempt)
	}
}

// clock は、問い合わせの時計。テストで差し替える。
type clock struct {
	now   func() time.Time
	sleep func(ctx context.Context, d time.Duration) error
}

// realClock は、実時間の時計を返す。
func realClock() clock {
	return clock{
		now: time.Now,
		sleep: func(ctx context.Context, d time.Duration) error {
			t := time.NewTimer(d)
			defer t.Stop()
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-t.C:
				return nil
			}
		},
	}
}

// pollRuns は、待つ検査 exps の run を、headSHA と event で pollInterval ごとに問い合わせ、判定が決まるまで待つ。起動から
// pollTimeout たっても決まらなければ、未着と未完の検査を名指して errTimeout にする。rate limit の残りが rateFloor を切ったら
// reset まで、拒まれたら Retry-After だけ待つ（待つ間も時間切れを数える）。最後の判定の表の行を返す。
func pollRuns(ctx context.Context, list runsLister, c clock, exps []expectation, headSHA, event string) ([]row, error) {
	start := c.now()
	deadline := start.Add(pollTimeout)
	var last []row
	for {
		if err := c.sleep(ctx, pollInterval); err != nil {
			return last, err
		}
		runs, rate, err := list(ctx, headSHA, event)
		var limited rateLimitedError
		switch {
		case xerrors.As(err, &limited):
			if err := waitUntil(ctx, c, c.now().Add(limited.retryAfter), deadline); err != nil {
				return last, err
			}
			continue
		case err != nil:
			return last, err
		}
		rows, verdict, err := evaluate(exps, latestRuns(runs, event, headSHA), c.now().Sub(start))
		last = rows
		switch verdict {
		case pollPass:
			return rows, nil
		case pollFail:
			return rows, err
		}
		if !c.now().Before(deadline) {
			return rows, xerrors.Wrapf(errTimeout, "%s（起動から %s）", checksdecl.JoinNames(waiting(rows)), pollTimeout)
		}
		if rate.remaining >= 0 && rate.remaining < rateFloor && !rate.reset.IsZero() {
			if err := waitUntil(ctx, c, rate.reset, deadline); err != nil {
				return last, err
			}
		}
	}
}

// waitUntil は、時刻 t まで待つ。t が deadline より後なら deadline まで待つ。
func waitUntil(ctx context.Context, c clock, t, deadline time.Time) error {
	if t.After(deadline) {
		t = deadline
	}
	if d := t.Sub(c.now()); d > 0 {
		return c.sleep(ctx, d)
	}
	return nil
}

// waiting は、表の行のうち、合否に数える走るべき検査で、まだ合格していないものの名前を返す。
func waiting(rows []row) []string {
	var out []string
	for _, r := range rows {
		if r.Required && r.Should && !r.OK {
			out = append(out, r.Name)
		}
	}
	return out
}
