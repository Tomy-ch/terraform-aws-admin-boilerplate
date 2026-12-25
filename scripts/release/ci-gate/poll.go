package main

import (
	"context"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"scripts/lib/checksdecl"
	"scripts/lib/checktriggers"
	"scripts/lib/xerrors"
)

// 問い合わせの間隔と、起動しない検査と時間切れの閾値。rateFloor は、rate limit の残りがこれを切ったら
// reset まで待つ閾値で、ほかの job の API と 1,000 回/時を分け合うための余白。staleMargin は、gate の run と同じ
// イベントで作られた検査の run が gate の run より先に作られうる幅で、gate の run の作成からこれより前に作られた run は数えない。
const (
	pollInterval = 20 * time.Second
	notStarted   = 5 * time.Minute
	pollTimeout  = 60 * time.Minute
	rateFloor    = 100
	staleMargin  = time.Minute
	// progressEvery は、待っている検査の並びが変わらないときに、途中の経過を書き直す間隔。
	progressEvery = 5 * time.Minute
	// maxTransient は、API の一時的な失敗が続けてこの回数になったら諦める数。間は pollInterval だけ空ける。
	maxTransient = 3
)

var (
	// errNotStarted は、走るべき検査の run が、gate の起動から notStarted のうちに作られないことを表す。
	errNotStarted = xerrors.New("走るべき検査の workflow が起動していません")
	// errTimeout は、待つ検査の run が、起動から pollTimeout たってもすべて完了しないことを表す。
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

// expectations は、判定する検査 d のうち走るべき検査 should から、gate が待つ検査の並びを返す。ほかの検査とまとめて起動する
// 検査（[checktriggers.GroupWorkflow]）は、まとめる workflow の run で受け取る。
func expectations(d checksdecl.Decl, should []string) []expectation {
	out := make([]expectation, 0, len(d.Checks))
	for _, c := range d.Checks {
		wf := c.Workflow
		if g := checktriggers.GroupWorkflow(c); g != "" {
			wf = g
		}
		out = append(out, expectation{name: c.Name, path: ".github/workflows/" + wf, required: c.IsRequired(), should: slices.Contains(should, c.Name)})
	}
	return out
}

// latestRuns は、runs のうち q に当たり、since 以後に作られた run を、workflow のファイルごとに最も新しい（ID の大きい）1つに
// して返す。API が返す run は、その run の最新の試行の値を持つ。宛先で照らすときは、最も新しい候補の宛先が曖昧なら
// ambiguous を付けて返し、古い run へ繰り下がらない。
func latestRuns(runs []wfRun, q runsQuery, since time.Time) map[string]wfRun {
	out := map[string]wfRun{}
	for _, r := range runs {
		if r.Event != q.event || r.HeadSHA != q.headSHA || (q.branch != "" && r.HeadBranch != q.branch) || r.CreatedAt.Before(since) {
			continue
		}
		if q.base != "" {
			candidate, ambiguous := baseMatch(r, q.base)
			if !candidate {
				continue
			}
			r.ambiguous = ambiguous
		}
		if prev, ok := out[r.Path]; !ok || r.ID > prev.ID {
			out[r.Path] = r
		}
	}
	return out
}

// baseMatch は、run r が宛先 base の Pull Request の run の候補か（candidate）と、候補なら宛先が曖昧か（ambiguous）を返す。
// 宛先の分かる Pull Request がすべて別の宛先なら、別の Pull Request の run で候補でない。base.ref の空は宛先の分からない
// ものとして候補に残す。Pull Request に結び付かないか、base でない宛先を1つでも含めば曖昧。
func baseMatch(r wfRun, base string) (candidate, ambiguous bool) {
	ps := r.pulls()
	if len(ps) > 0 && !slices.ContainsFunc(ps, func(p runPull) bool { return p.Base.Ref == base || p.Base.Ref == "" }) {
		return false, false
	}
	return true, len(ps) == 0 || slices.ContainsFunc(ps, func(p runPull) bool { return p.Base.Ref != base })
}

// pollVerdict は、問い合わせ1回の判定。
type pollVerdict int

const (
	pollPending pollVerdict = iota
	pollPass
	pollFail
)

// runState は、検査1つの、問い合わせ1回での状態。零値は失敗で、状態を入れ忘れた行を合格に見せない。
type runState int

const (
	stateFailed runState = iota
	stateAmbiguous
	stateNotMade
	statePending
	stateOK
)

// judgeRun は、検査 e の最も新しい run r（ok は在るか）の状態と表の結果の欄を、gate の起動 start と今 now で決める。
// 同じ head の後のイベントで作られた run は、そのイベントで起動し直した gate が判定する。
//
//   - 走るべき検査: run が無ければ、now が start から notStarted 以上で起動していない。run が start から notStarted より後に
//     作られたなら起動が遅れた。
//     完了していなければ待つ。完了して結論が success でなければ失敗
//   - 走るべきでない検査: run が無ければ合格。完了していなければ待つ。完了した結論が failure なら失敗
func judgeRun(e expectation, r wfRun, ok bool, start, now time.Time) (runState, string) {
	res := runResult(r, ok)
	switch {
	case ok && r.ambiguous:
		return stateAmbiguous, "宛先を決められない（" + res + "）"
	case !e.should && !ok:
		return stateOK, res
	case !e.should && r.Status != "completed":
		return statePending, res
	case !e.should:
		if r.Conclusion == "failure" {
			return stateFailed, res
		}
		return stateOK, res
	case ok && r.CreatedAt.After(start.Add(notStarted)):
		return stateNotMade, "起動が遅れた（" + res + "）"
	case !ok && now.Sub(start) >= notStarted:
		return stateNotMade, "起動していない"
	case !ok:
		return statePending, "未着"
	case r.Status != "completed":
		return statePending, res
	case r.Conclusion == "success":
		return stateOK, res
	}
	return stateFailed, res
}

// evaluate は、待つ検査 exps を、workflow のファイルごとの run latest と、gate の起動 start と今 now で判定し、表の行と
// 判定を返す。合否に数える検査の状態で、起動していないもの・失敗が1つでもあれば pollFail（起動していないを先に返す）、
// 待つものがあれば pollPending、ほかは pollPass。合否に数える検査が無ければ checksdecl.ErrNoChecks の pollFail。
// 合否に数えない検査は待たず、いまの状態を表に載せる。
func evaluate(exps []expectation, latest map[string]wfRun, start, now time.Time) ([]row, pollVerdict, error) {
	var (
		rows                     []row
		failed, pending, notMade []string
		counted                  int
	)
	for _, e := range exps {
		r, ok := latest[e.path]
		st, res := judgeRun(e, r, ok, start, now)
		rows = append(rows, row{Name: e.name, Required: e.required, Should: e.should, Result: res, State: st, RunID: r.ID, URL: r.HTMLURL})
		if !e.required {
			continue
		}
		counted++
		switch st {
		case statePending:
			pending = append(pending, e.name)
		case stateNotMade:
			notMade = append(notMade, e.name)
		case stateFailed, stateAmbiguous:
			failed = append(failed, e.name)
		}
	}
	switch {
	case counted == 0:
		return rows, pollFail, checksdecl.ErrNoChecks
	case len(notMade) > 0:
		return rows, pollFail, xerrors.Wrapf(errNotStarted, "%s（gate の起動から %s）", checksdecl.JoinNames(notMade), notStarted)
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

// pollRuns は、待つ検査 exps の run を q で pollInterval ごとに問い合わせ、判定が決まるまで待つ。w.created より staleMargin 前
// より前に作られた run は数えない。w.deadline までに決まらなければ、待っている検査を名指して errTimeout にする。rate limit で
// 待つべき応答なら待ち、一覧が読む間に変わったら問い合わせ直す。API の一時的な失敗は、maxTransient 回続くまで問い合わせ直す
// （どれも時間切れを数える）。問い合わせが成功しても残りが rateFloor を切ったら reset まで待つ。最後の判定の表の行を返す。
// 判定が決まらなかった問い合わせの後と、rate limit で待つ前は、待っている検査を out へ書く（[progress]）。表は最後にだけ書くので、
// 取り消された run でも進み具合が残る。
func pollRuns(ctx context.Context, list runsLister, c clock, exps []expectation, q runsQuery, w window, out io.Writer) ([]row, error) {
	deadline := w.deadline
	var last []row
	p := progress{w: out}
	tries := retries{w: out}
	for {
		if err := c.sleep(ctx, pollInterval); err != nil {
			return last, err
		}
		if !c.now().Before(deadline) {
			return last, xerrors.Wrapf(errTimeout, "%s（起動から %s）", checksdecl.JoinNames(waiting(exps, last)), pollTimeout)
		}
		runs, rate, err := list(ctx, q)
		var limited rateLimitedError
		switch {
		case xerrors.As(err, &limited):
			p.report(c.now(), w.start, waiting(exps, last))
			if err := waitLimited(ctx, c, limited, deadline); err != nil {
				return last, err
			}
			continue
		case xerrors.Is(err, errRunsChanged):
			continue
		case tries.again(err):
			continue
		case err != nil:
			return last, err
		}
		if !c.now().Before(deadline) {
			return last, xerrors.Wrapf(errTimeout, "%s（起動から %s）", checksdecl.JoinNames(waiting(exps, last)), pollTimeout)
		}
		rows, verdict, err := evaluate(exps, latestRuns(runs, q, w.created.Add(-staleMargin)), w.start, c.now())
		last = rows
		switch verdict {
		case pollPass:
			return rows, nil
		case pollFail:
			return rows, err
		}
		p.report(c.now(), w.start, waiting(exps, rows))
		if rate.remaining >= 0 && rate.remaining < rateFloor && !rate.reset.IsZero() {
			if err := waitUntil(ctx, c, rate.reset, deadline); err != nil {
				return last, err
			}
		}
	}
}

// progress は、問い合わせの途中の経過の書き手。待っている検査の並びが前に書いたものと変わったとき、または前に書いてから
// progressEvery たったときだけ書く（20秒ごとの問い合わせのたびには書かない）。
type progress struct {
	w    io.Writer
	last string
	at   time.Time
}

// report は、gate の起動 start から now までの経過と、待っている検査 names を1行で書く。
func (p *progress) report(now, start time.Time, names []string) {
	line := strings.Join(names, ", ")
	if line == p.last && now.Sub(p.at) < progressEvery {
		return
	}
	// 書けなかった行は、次の問い合わせで書き直す。書き込みの誤りは判定に伝えない。
	if _, err := fmt.Fprintf(p.w, "⏳ 待っている検査（起動から %s）: %s\n", now.Sub(start).Round(time.Second), line); err != nil {
		return
	}
	p.last, p.at = line, now
}

// retries は、API の一時的な失敗の数え手。
type retries struct {
	w io.Writer
	n int
}

// again は、err が一時的な失敗で、続いた数が maxTransient に満たなければ、1行書いて true を返す。成功（nil）で数え直す。
func (r *retries) again(err error) bool {
	if err == nil {
		r.n = 0
		return false
	}
	if !xerrors.Is(err, errTransient) {
		return false
	}
	r.n++
	if r.n >= maxTransient {
		return false
	}
	fmt.Fprintf(r.w, "⚠️ API の一時的な失敗（続けて %d 回目）。%s 後に問い合わせ直します: %v\n", r.n, pollInterval, err)
	return true
}

// window は、問い合わせの時間の枠。created は gate の run の作成で、再実行しても最初の試行の時刻のまま。start は gate の job の
// 起動で、再実行のたびに新しくなる。古い run は created で外し、未起動と時間切れは start から数える（ADR-0603 決定17・18）。
type window struct {
	created, start, deadline time.Time
}

// waitLimited は、rate limit で待つべき応答 limited の分だけ待つ。deadline を越えない。
func waitLimited(ctx context.Context, c clock, limited rateLimitedError, deadline time.Time) error {
	until := limited.reset
	if until.IsZero() {
		until = c.now().Add(limited.retryAfter)
	}
	return waitUntil(ctx, c, until, deadline)
}

// createdWithRetry は、gate の run の作成を読む。rate limit で待つべき応答なら待って、一時的な失敗なら maxTransient 回続くまで
// 読み直し、deadline を越えたら errTimeout にする。
func createdWithRetry(ctx context.Context, c clock, deadline time.Time, out io.Writer, read func(context.Context) (time.Time, error)) (time.Time, error) {
	tries := retries{w: out}
	for {
		t, err := read(ctx)
		var limited rateLimitedError
		var wait error
		switch {
		case xerrors.As(err, &limited):
			wait = waitLimited(ctx, c, limited, deadline)
		case tries.again(err):
			wait = waitUntil(ctx, c, c.now().Add(pollInterval), deadline)
		case err == nil && !c.now().Before(deadline):
			return time.Time{}, xerrors.Wrap(errTimeout, "gate の run の作成を時間内に読めません")
		default:
			return t, err
		}
		if wait != nil {
			return time.Time{}, wait
		}
		if !c.now().Before(deadline) {
			return time.Time{}, xerrors.Wrap(errTimeout, "gate の run の作成を読めません")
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

// waiting は、合否に数える検査のうち、まだ合格していないものの名前を返す。表の行 rows が無ければ（一度も判定していなければ）、
// 合否に数える走るべき検査を返す。
func waiting(exps []expectation, rows []row) []string {
	var out []string
	if rows == nil {
		for _, e := range exps {
			if e.required && e.should {
				out = append(out, e.name)
			}
		}
		return out
	}
	for _, r := range rows {
		if r.Required && r.State != stateOK {
			out = append(out, r.Name)
		}
	}
	return out
}
