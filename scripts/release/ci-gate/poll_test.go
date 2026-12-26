package main

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"scripts/lib/branchdecl"
	"scripts/lib/checksdecl"
	"scripts/lib/checktriggers"
	"scripts/lib/xerrors"
)

type fakeClock struct {
	t     time.Time
	slept []time.Duration
}

func (f *fakeClock) clock() clock {
	return clock{
		now: func() time.Time { return f.t },
		sleep: func(_ context.Context, d time.Duration) error {
			f.slept = append(f.slept, d)
			f.t = f.t.Add(d)
			return nil
		},
	}
}

// t0 は、試しの gate の run が作られた時刻で、試しの時計の始まり。
var t0 = time.Unix(1_000_000, 0)

var fromT0 = window{since: t0, start: t0, deadline: t0.Add(pollTimeout)}

func newFakeClock() *fakeClock { return &fakeClock{t: t0} }

const (
	headSHA = "h"
	wfA     = ".github/workflows/a.yaml"
	wfB     = ".github/workflows/b.yaml"
)

var prQuery = runsQuery{headSHA: headSHA, event: "pull_request"}

const prTarget = "release/v0.2.0"

func done(id int64, path, conclusion string) wfRun {
	return wfRun{ID: id, Path: path, Event: "pull_request", HeadSHA: headSHA, HeadRepository: repoRef{ID: 100}, HeadBranch: "feature/x", DisplayTitle: titleOf(7, prTarget), RunAttempt: 1, Status: "completed", Conclusion: conclusion, CreatedAt: t0}
}

func titleOf(number int, base string) string {
	return fmt.Sprintf("pr=%d base=%s action=opened", number, base)
}

func running(id int64, path string) wfRun {
	r := done(id, path, "")
	r.Status = "in_progress"
	return r
}

func createdAt(r wfRun, d time.Duration) wfRun {
	r.CreatedAt = t0.Add(d)
	return r
}

func exp(name, path string, required, should bool) expectation {
	return expectation{name: name, path: path, required: required, should: should}
}

func Test_expectations(t *testing.T) {
	t.Parallel()

	t.Run("宣言の検査ごとに workflow のパスと走るべきかを並べる", func(t *testing.T) {
		t.Parallel()
		yes, no := true, false
		d := checksdecl.Decl{Checks: []checksdecl.Check{{Name: "a", Workflow: "a.yaml", Required: &yes}, {Name: "b", Workflow: "b.yaml", Required: &no}}}
		assert.Equal(t, []expectation{exp("a", wfA, true, false), exp("b", wfB, false, true)}, expectations(d, []string{"b"}))
	})

	t.Run("取り除きで選ぶ検査と plan の検査は、まとめて起動する workflow の run で受け取る", func(t *testing.T) {
		t.Parallel()
		d := checksdecl.Decl{Checks: []checksdecl.Check{
			{Name: "r", Workflow: "r.yaml", Select: checksdecl.SelectRemoval},
			{Name: "p", Workflow: "terraform-plan.yaml", PlanEnv: "dev"},
		}}
		got := expectations(d, []string{"r", "p"})
		require.Len(t, got, 2)
		assert.Equal(t, ".github/workflows/"+checktriggers.RemovalWorkflow, got[0].path)
		assert.Equal(t, ".github/workflows/"+checktriggers.PlanWorkflow, got[1].path)
	})

	yes := true
	plans := checksdecl.Decl{Checks: []checksdecl.Check{
		{Name: "p1", Workflow: "terraform-plan-dev.yaml", PlanEnv: "dev", Required: &yes},
		{Name: "p2", Workflow: "terraform-plan-stg.yaml", PlanEnv: "stg", Required: &yes},
	}}
	planWf := ".github/workflows/" + checktriggers.PlanWorkflow

	t.Run("まとめる workflow の run が1つ失敗すれば、まとめた走るべき検査はどれも失敗になる", func(t *testing.T) {
		t.Parallel()
		plan := done(1, planWf, "failure")
		_, verdict, err := evaluate(expectations(plans, []string{"p1", "p2"}), map[string]wfRun{plan.Path: plan}, t0, t0.Add(time.Minute))
		assert.Equal(t, pollFail, verdict)
		require.ErrorIs(t, err, errFailed)
		assert.ErrorContains(t, err, "p1")
		assert.ErrorContains(t, err, "p2")
	})

	t.Run("まとめる workflow の run が失敗すれば、選ばれていない検査も失敗に数える", func(t *testing.T) {
		t.Parallel()
		plan := done(1, planWf, "failure")
		rows, verdict, err := evaluate(expectations(plans, []string{"p1"}), map[string]wfRun{plan.Path: plan}, t0, t0.Add(time.Minute))
		assert.Equal(t, pollFail, verdict)
		require.ErrorIs(t, err, errFailed)
		assert.ErrorContains(t, err, "p2")
		assert.Equal(t, []bool{true, false}, []bool{rows[0].Should, rows[1].Should})
	})

	t.Run("まとめる workflow の run が成功すれば、選ばれた検査も選ばれていない検査も合格する", func(t *testing.T) {
		t.Parallel()
		plan := done(1, planWf, "success")
		_, verdict, err := evaluate(expectations(plans, []string{"p1"}), map[string]wfRun{plan.Path: plan}, t0, t0.Add(time.Minute))
		require.NoError(t, err)
		assert.Equal(t, pollPass, verdict)
	})

	t.Run("呼ばれる workflow のパスの run が在っても、まとめる workflow の run が来なければ起動していない", func(t *testing.T) {
		t.Parallel()
		child := done(1, ".github/workflows/terraform-plan-dev.yaml", "success")
		_, verdict, err := evaluate(expectations(plans, []string{"p1"}), map[string]wfRun{child.Path: child}, t0, t0.Add(notStarted))
		assert.Equal(t, pollFail, verdict)
		require.ErrorIs(t, err, errNotStarted)
	})
}

func Test_latestRuns(t *testing.T) {
	t.Parallel()

	t.Run("event と head の SHA が同じ run を、workflow のファイルごとに最も新しい1つにする", func(t *testing.T) {
		t.Parallel()
		other := done(9, wfA, "failure")
		other.HeadSHA = "x"
		push := done(8, wfA, "failure")
		push.Event = "push"
		got := latestRuns([]wfRun{done(2, wfA, "failure"), done(5, wfA, "success"), done(3, wfA, "cancelled"), other, push, done(1, wfB, "success")}, prQuery, t0)
		assert.Equal(t, map[string]wfRun{wfA: done(5, wfA, "success"), wfB: done(1, wfB, "success")}, got)
	})

	t.Run("since より前に作られた run は、ID が大きくても数えない", func(t *testing.T) {
		t.Parallel()
		got := latestRuns([]wfRun{done(1, wfA, "failure"), createdAt(done(9, wfA, "success"), -time.Second)}, prQuery, t0)
		assert.Equal(t, map[string]wfRun{wfA: done(1, wfA, "failure")}, got)
	})

	t.Run("since ちょうどに作られた run は数える", func(t *testing.T) {
		t.Parallel()
		assert.Len(t, latestRuns([]wfRun{done(1, wfA, "success")}, prQuery, t0), 1)
	})

	t.Run("branch を指定したら、別のブランチの run を数えない", func(t *testing.T) {
		t.Parallel()
		q := runsQuery{headSHA: headSHA, event: "pull_request", branch: "release/v0.2.0"}
		mine := done(1, wfA, "success")
		mine.HeadBranch = "release/v0.2.0"
		got := latestRuns([]wfRun{mine, done(9, wfA, "success")}, q, t0)
		assert.Equal(t, map[string]wfRun{wfA: mine}, got)
	})

}

func Test_progress_report(t *testing.T) {
	t.Parallel()

	t.Run("書けなかった行は、同じ並びでも次に書き直す", func(t *testing.T) {
		t.Parallel()
		var ok bytes.Buffer
		w := &flakyWriter{fail: 1, w: &ok}
		p := progress{w: w}
		p.report(t0.Add(20*time.Second), t0, []string{"a"})
		p.report(t0.Add(40*time.Second), t0, []string{"a"})
		assert.Equal(t, "⏳ 待っている検査（起動から 40s）: a\n", ok.String())
	})

	t.Run("並びが変わったら書き、同じ並びは progressEvery たつまで書かない", func(t *testing.T) {
		t.Parallel()
		var out bytes.Buffer
		p := progress{w: &out}
		p.report(t0.Add(time.Minute), t0, []string{"a", "b"})
		p.report(t0.Add(2*time.Minute), t0, []string{"a", "b"})
		p.report(t0.Add(2*time.Minute+20*time.Second), t0, []string{"b"})
		p.report(t0.Add(2*time.Minute+20*time.Second+progressEvery-time.Second), t0, []string{"b"})
		p.report(t0.Add(2*time.Minute+20*time.Second+progressEvery), t0, []string{"b"})
		assert.Equal(t, []string{
			"⏳ 待っている検査（起動から 1m0s）: a, b",
			"⏳ 待っている検査（起動から 2m20s）: b",
			"⏳ 待っている検査（起動から 7m20s）: b",
		}, strings.Split(strings.TrimSuffix(out.String(), "\n"), "\n"))
	})
}

func Test_judgeRun(t *testing.T) {
	t.Parallel()

	should, shouldNot := exp("a", wfA, true, true), exp("a", wfA, true, false)
	for name, c := range map[string]struct {
		e    expectation
		r    wfRun
		ok   bool
		now  time.Duration
		want runState
		res  string
	}{
		"走るべき検査が success なら合格":             {should, done(1, wfA, "success"), true, time.Minute, stateOK, "success（試行 1）"},
		"走るべき検査が完了していなければ待つ":               {should, running(1, wfA), true, time.Hour, statePending, "in_progress（試行 1）"},
		"走るべき検査の結論が skipped なら失敗":          {should, done(1, wfA, "skipped"), true, time.Minute, stateFailed, "skipped（試行 1）"},
		"run が無くても4分59秒なら未着":               {should, wfRun{}, false, notStarted - time.Second, statePending, "未着"},
		"run が5分作られなければ起動していない":            {should, wfRun{}, false, notStarted, stateNotMade, "起動していない"},
		"gate の起動からちょうど5分で作られた run は数える":   {should, createdAt(done(1, wfA, "success"), notStarted), true, time.Hour, stateOK, "success（試行 1）"},
		"gate の起動から5分より後に作られた run は起動が遅れた": {should, createdAt(done(1, wfA, "success"), notStarted+time.Second), true, time.Hour, stateNotMade, "起動が遅れた（success（試行 1））"},
		"走るべきでない検査の run が無ければ合格":           {shouldNot, wfRun{}, false, time.Hour, stateOK, "run なし"},
		"走るべきでない検査が完了していなければ待つ":            {shouldNot, running(1, wfA), true, time.Minute, statePending, "in_progress（試行 1）"},
		"走るべきでない検査の failure は失敗":           {shouldNot, done(1, wfA, "failure"), true, time.Minute, stateFailed, "failure（試行 1）"},
		"走るべきでない検査の success は合格":           {shouldNot, done(1, wfA, "success"), true, time.Minute, stateOK, "success（試行 1）"},
		"走るべきでない検査の cancelled は失敗":         {shouldNot, done(1, wfA, "cancelled"), true, time.Minute, stateFailed, "cancelled（試行 1）"},
		"走るべきでない検査の neutral は失敗":           {shouldNot, done(1, wfA, "neutral"), true, time.Minute, stateFailed, "neutral（試行 1）"},
		"走るべきでない検査の timed_out は失敗":         {shouldNot, done(1, wfA, "timed_out"), true, time.Minute, stateFailed, "timed_out（試行 1）"},
		"走るべきでない検査の知らない結論は失敗":              {shouldNot, done(1, wfA, "new_value"), true, time.Minute, stateFailed, "new_value（試行 1）"},
		"走るべきでない検査の skipped は失敗":           {shouldNot, done(1, wfA, "skipped"), true, time.Minute, stateFailed, "skipped（試行 1）"},
		"走るべきでない検査は、5分より後に作られても結論で決める":     {shouldNot, createdAt(done(1, wfA, "success"), notStarted+time.Second), true, time.Hour, stateOK, "success（試行 1）"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			st, res := judgeRun(c.e, c.r, c.ok, t0, t0.Add(c.now))
			assert.Equal(t, c.want, st)
			assert.Equal(t, c.res, res)
		})
	}
}

func Test_evaluate(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		exps []expectation
		runs []wfRun
		now  time.Duration
		want pollVerdict
		err  error
	}{
		"走るべき検査がすべて success なら合格":         {[]expectation{exp("a", wfA, true, true)}, []wfRun{done(1, wfA, "success")}, time.Minute, pollPass, nil},
		"走るべき検査が完了していなければ待つ":              {[]expectation{exp("a", wfA, true, true)}, []wfRun{running(1, wfA)}, time.Hour, pollPending, nil},
		"run が5分作られなければ起動していない":           {[]expectation{exp("a", wfA, true, true)}, nil, notStarted, pollFail, errNotStarted},
		"走るべき検査の結論が failure なら失敗":         {[]expectation{exp("a", wfA, true, true)}, []wfRun{done(1, wfA, "failure")}, time.Minute, pollFail, errFailed},
		"走るべきでない検査の failure は失敗":          {[]expectation{exp("a", wfA, true, true), exp("b", wfB, true, false)}, []wfRun{done(1, wfA, "success"), done(2, wfB, "failure")}, time.Minute, pollFail, errFailed},
		"走るべきでない検査が走っている間は合格にしない":         {[]expectation{exp("a", wfA, true, true), exp("b", wfB, true, false)}, []wfRun{done(1, wfA, "success"), running(2, wfB)}, time.Minute, pollPending, nil},
		"走るべきでない検査の run が無くても合格":          {[]expectation{exp("a", wfA, true, true), exp("b", wfB, true, false)}, []wfRun{done(1, wfA, "success")}, time.Hour, pollPass, nil},
		"合否に数えない検査は失敗しても待たずに合格":           {[]expectation{exp("a", wfA, true, true), exp("b", wfB, false, true)}, []wfRun{done(1, wfA, "success"), done(2, wfB, "failure")}, time.Minute, pollPass, nil},
		"合否に数えない検査の run が無くても起動していないとしない": {[]expectation{exp("a", wfA, true, true), exp("b", wfB, false, true)}, []wfRun{done(1, wfA, "success")}, time.Hour, pollPass, nil},
		"合否に数える検査が無ければ ErrNoChecks":       {[]expectation{exp("b", wfB, false, true)}, nil, time.Minute, pollFail, checksdecl.ErrNoChecks},
		"検査が1つも無ければ ErrNoChecks":          {nil, nil, time.Minute, pollFail, checksdecl.ErrNoChecks},
		"失敗と起動していないが両方あれば起動していないを先に返す":    {[]expectation{exp("a", wfA, true, true), exp("b", wfB, true, true)}, []wfRun{done(1, wfA, "failure")}, notStarted, pollFail, errNotStarted},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, got, err := evaluate(c.exps, latestRuns(c.runs, prQuery, t0), t0, t0.Add(c.now))
			assert.Equal(t, c.want, got)
			if c.err == nil {
				require.NoError(t, err)
				return
			}
			require.ErrorIs(t, err, c.err)
		})
	}

	t.Run("起動していない検査と失敗した検査を名指す", func(t *testing.T) {
		t.Parallel()
		_, _, err := evaluate([]expectation{exp("lost", wfA, true, true)}, nil, t0, t0.Add(notStarted))
		require.ErrorIs(t, err, errNotStarted)
		assert.Contains(t, err.Error(), "lost")
		_, _, err = evaluate([]expectation{exp("bad", wfA, true, true)}, latestRuns([]wfRun{done(1, wfA, "failure")}, prQuery, t0), t0, t0.Add(time.Minute))
		require.ErrorIs(t, err, errFailed)
		assert.Contains(t, err.Error(), "bad")
	})

	t.Run("最も新しい run が期限の後に作られたら、期限内の古い run があっても起動が遅れた", func(t *testing.T) {
		t.Parallel()
		rs := []wfRun{createdAt(done(1, wfA, "success"), -time.Second), createdAt(done(2, wfA, "success"), notStarted+time.Minute)}
		_, got, err := evaluate([]expectation{exp("a", wfA, true, true)}, latestRuns(rs, prQuery, t0.Add(-staleMargin)), t0, t0.Add(time.Hour))
		require.ErrorIs(t, err, errNotStarted)
		assert.Equal(t, pollFail, got)
	})

	t.Run("表の行に結果と試行を書く", func(t *testing.T) {
		t.Parallel()
		retried := done(1, wfA, "success")
		retried.RunAttempt = 2
		rows, _, err := evaluate([]expectation{exp("a", wfA, true, true), exp("b", wfB, true, true)}, latestRuns([]wfRun{retried}, prQuery, t0), t0, t0.Add(time.Minute))
		require.NoError(t, err)
		assert.Equal(t, []row{
			{Name: "a", Required: true, Should: true, Result: "success（試行 2）", State: stateOK, RunID: 1, Attempt: 2},
			{Name: "b", Required: true, Should: true, Result: "未着", State: statePending},
		}, rows)
	})
}

func Test_runResult(t *testing.T) {
	t.Parallel()

	t.Run("run が無い・完了していない・完了したを書き分ける", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, "run なし", runResult(wfRun{}, false))
		assert.Equal(t, "in_progress（試行 1）", runResult(running(1, wfA), true))
		assert.Equal(t, "failure（試行 1）", runResult(done(1, wfA, "failure"), true))
	})
}

func listSeq(t *testing.T, want runsQuery, resp ...func() ([]wfRun, rateInfo, error)) (runsLister, *int) {
	t.Helper()
	n := 0
	return func(_ context.Context, q runsQuery) ([]wfRun, rateInfo, error) {
		assert.Equal(t, want, q)
		i := min(n, len(resp)-1)
		n++
		return resp[i]()
	}, &n
}

func runs(rs ...wfRun) func() ([]wfRun, rateInfo, error) {
	return func() ([]wfRun, rateInfo, error) { return rs, rateInfo{remaining: 900}, nil }
}

func fails(err error) func() ([]wfRun, rateInfo, error) {
	return func() ([]wfRun, rateInfo, error) { return nil, rateInfo{}, err }
}

func Test_pollRuns(t *testing.T) {
	t.Parallel()
	exps := []expectation{exp("a", wfA, true, true)}

	t.Run("20秒ごとに問い合わせ、全部 success になったら合格を返す", func(t *testing.T) {
		t.Parallel()
		fc := newFakeClock()
		list, n := listSeq(t, prQuery, runs(running(1, wfA)), runs(done(1, wfA, "success")))
		rows, err := pollRuns(context.Background(), list, fc.clock(), exps, prQuery, fromT0, io.Discard)
		require.NoError(t, err)
		assert.Equal(t, 2, *n)
		assert.Equal(t, []time.Duration{pollInterval, pollInterval}, fc.slept)
		assert.Equal(t, stateOK, rows[0].State)
	})

	t.Run("判定が決まらなかった問い合わせの後に、待っている検査を書き、並びが変わらなければ書き直さない", func(t *testing.T) {
		t.Parallel()
		fc := newFakeClock()
		list, _ := listSeq(t, prQuery, runs(running(1, wfA)), runs(running(1, wfA)), runs(done(1, wfA, "success")))
		var out bytes.Buffer
		_, err := pollRuns(context.Background(), list, fc.clock(), exps, prQuery, fromT0, &out)
		require.NoError(t, err)
		assert.Equal(t, "⏳ 待っている検査（起動から 20s）: a\n", out.String())
	})

	t.Run("待っている検査の並びが変われば書き直し、同じ並びは5分たつまで書かない", func(t *testing.T) {
		t.Parallel()
		fc := newFakeClock()
		two := []expectation{exp("a", wfA, true, true), exp("b", wfB, true, true)}
		seq := []func() ([]wfRun, rateInfo, error){runs(running(1, wfA), running(2, wfB)), runs(done(1, wfA, "success"), running(2, wfB))}
		for i := 0; i < int(progressEvery/pollInterval); i++ {
			seq = append(seq, runs(done(1, wfA, "success"), running(2, wfB)))
		}
		seq = append(seq, runs(done(1, wfA, "success"), done(2, wfB, "success")))
		list, _ := listSeq(t, prQuery, seq...)
		var out bytes.Buffer
		_, err := pollRuns(context.Background(), list, fc.clock(), two, prQuery, fromT0, &out)
		require.NoError(t, err)
		assert.Equal(t, []string{
			"⏳ 待っている検査（起動から 20s）: a, b",
			"⏳ 待っている検査（起動から 40s）: b",
			"⏳ 待っている検査（起動から 5m40s）: b",
		}, strings.Split(strings.TrimSuffix(out.String(), "\n"), "\n"))
	})

	t.Run("rate limit で待つ前にも、待っている検査を書く", func(t *testing.T) {
		t.Parallel()
		fc := newFakeClock()
		list, _ := listSeq(t, prQuery, fails(rateLimitedError{retryAfter: 3 * time.Minute}), runs(done(1, wfA, "success")))
		var out bytes.Buffer
		_, err := pollRuns(context.Background(), list, fc.clock(), exps, prQuery, fromT0, &out)
		require.NoError(t, err)
		assert.Equal(t, "⏳ 待っている検査（起動から 20s）: a\n", out.String())
	})

	t.Run("since より前に作られた run は数えず、新しい run を待つ", func(t *testing.T) {
		t.Parallel()
		fc := newFakeClock()
		stale := createdAt(done(1, wfA, "success"), -time.Second)
		list, n := listSeq(t, prQuery, runs(stale), runs(stale, done(2, wfA, "failure")))
		_, err := pollRuns(context.Background(), list, fc.clock(), exps, prQuery, fromT0, io.Discard)
		require.ErrorIs(t, err, errFailed)
		assert.Equal(t, 2, *n)
	})

	t.Run("60分で決まらなければ、待っている検査を名指して errTimeout", func(t *testing.T) {
		t.Parallel()
		fc := newFakeClock()
		list, n := listSeq(t, prQuery, runs(running(1, wfA)))
		_, err := pollRuns(context.Background(), list, fc.clock(), exps, prQuery, fromT0, io.Discard)
		require.ErrorIs(t, err, errTimeout)
		assert.Contains(t, err.Error(), "a")
		assert.Equal(t, int(pollTimeout/pollInterval)-1, *n)
	})

	t.Run("rate limit の残りが閾値を切ったら reset まで待つ", func(t *testing.T) {
		t.Parallel()
		fc := newFakeClock()
		reset := fc.t.Add(pollInterval + 10*time.Minute)
		low := func() ([]wfRun, rateInfo, error) {
			return []wfRun{running(1, wfA)}, rateInfo{remaining: rateFloor - 1, reset: reset}, nil
		}
		list, _ := listSeq(t, prQuery, low, runs(done(1, wfA, "success")))
		_, err := pollRuns(context.Background(), list, fc.clock(), exps, prQuery, fromT0, io.Discard)
		require.NoError(t, err)
		assert.Equal(t, []time.Duration{pollInterval, 10 * time.Minute, pollInterval}, fc.slept)
	})

	t.Run("残りがちょうど閾値なら待たない", func(t *testing.T) {
		t.Parallel()
		fc := newFakeClock()
		edge := func() ([]wfRun, rateInfo, error) {
			return []wfRun{running(1, wfA)}, rateInfo{remaining: rateFloor, reset: fc.t.Add(time.Hour)}, nil
		}
		list, _ := listSeq(t, prQuery, edge, runs(done(1, wfA, "success")))
		_, err := pollRuns(context.Background(), list, fc.clock(), exps, prQuery, fromT0, io.Discard)
		require.NoError(t, err)
		assert.Equal(t, []time.Duration{pollInterval, pollInterval}, fc.slept)
	})

	t.Run("rate limit で拒まれたら Retry-After だけ待って問い合わせ直す", func(t *testing.T) {
		t.Parallel()
		fc := newFakeClock()
		list, n := listSeq(t, prQuery, fails(rateLimitedError{retryAfter: 3 * time.Minute}), runs(done(1, wfA, "success")))
		_, err := pollRuns(context.Background(), list, fc.clock(), exps, prQuery, fromT0, io.Discard)
		require.NoError(t, err)
		assert.Equal(t, 2, *n)
		assert.Equal(t, []time.Duration{pollInterval, 3 * time.Minute, pollInterval}, fc.slept)
	})

	t.Run("頁の途中で残りが閾値を切ったら reset まで待って問い合わせ直す", func(t *testing.T) {
		t.Parallel()
		fc := newFakeClock()
		list, _ := listSeq(t, prQuery, fails(rateLimitedError{reset: fc.t.Add(pollInterval + 7*time.Minute)}), runs(done(1, wfA, "success")))
		_, err := pollRuns(context.Background(), list, fc.clock(), exps, prQuery, fromT0, io.Discard)
		require.NoError(t, err)
		assert.Equal(t, []time.Duration{pollInterval, 7 * time.Minute, pollInterval}, fc.slept)
	})

	t.Run("一覧が読む間に変わったら、待たずに次の間隔で問い合わせ直す", func(t *testing.T) {
		t.Parallel()
		fc := newFakeClock()
		list, n := listSeq(t, prQuery, fails(errRunsChanged), runs(done(1, wfA, "success")))
		_, err := pollRuns(context.Background(), list, fc.clock(), exps, prQuery, fromT0, io.Discard)
		require.NoError(t, err)
		assert.Equal(t, 2, *n)
		assert.Equal(t, []time.Duration{pollInterval, pollInterval}, fc.slept)
	})

	t.Run("rate limit の待ちが時間切れを越えたら、次の応答が成功でも errTimeout", func(t *testing.T) {
		t.Parallel()
		fc := newFakeClock()
		list, n := listSeq(t, prQuery, fails(rateLimitedError{retryAfter: 2 * pollTimeout}), runs(done(1, wfA, "success")))
		_, err := pollRuns(context.Background(), list, fc.clock(), exps, prQuery, fromT0, io.Discard)
		require.ErrorIs(t, err, errTimeout)
		assert.Equal(t, 1, *n)
		assert.Equal(t, pollTimeout-pollInterval, fc.slept[1])
		assert.Contains(t, err.Error(), "a")
	})

	for name, c := range map[string]struct {
		at   time.Duration
		want error
	}{
		"問い合わせが締切の直前に返れば合格":                {pollTimeout - time.Nanosecond, nil},
		"問い合わせが締切ちょうどに返れば、成功でも errTimeout": {pollTimeout, errTimeout},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			fc := newFakeClock()
			slow := func(_ context.Context, _ runsQuery) ([]wfRun, rateInfo, error) {
				fc.t = t0.Add(c.at)
				return []wfRun{done(1, wfA, "success")}, rateInfo{remaining: 900}, nil
			}
			_, err := pollRuns(context.Background(), slow, fc.clock(), exps, prQuery, fromT0, io.Discard)
			if c.want == nil {
				require.NoError(t, err)
				return
			}
			require.ErrorIs(t, err, c.want)
		})
	}

	t.Run("拒まれ続けても時間切れで終わる", func(t *testing.T) {
		t.Parallel()
		fc := newFakeClock()
		list, _ := listSeq(t, prQuery, fails(rateLimitedError{retryAfter: time.Second}))
		_, err := pollRuns(context.Background(), list, fc.clock(), exps, prQuery, fromT0, io.Discard)
		require.ErrorIs(t, err, errTimeout)
	})

	t.Run("API の誤りはそのまま返す", func(t *testing.T) {
		t.Parallel()
		fc := newFakeClock()
		list, _ := listSeq(t, prQuery, fails(errRunsAPI))
		_, err := pollRuns(context.Background(), list, fc.clock(), exps, prQuery, fromT0, io.Discard)
		require.ErrorIs(t, err, errRunsAPI)
	})

	flaky := fails(transient(errRunsAPI))
	t.Run("API の一時的な失敗が2回続いても、20秒おきに問い合わせ直して合格し、失敗のたびに1行書く", func(t *testing.T) {
		t.Parallel()
		fc := newFakeClock()
		list, n := listSeq(t, prQuery, flaky, flaky, runs(done(1, wfA, "success")))
		var out bytes.Buffer
		_, err := pollRuns(context.Background(), list, fc.clock(), exps, prQuery, fromT0, &out)
		require.NoError(t, err)
		assert.Equal(t, 3, *n)
		assert.Equal(t, []time.Duration{pollInterval, pollInterval, pollInterval}, fc.slept)
		assert.Equal(t, 2, strings.Count(out.String(), "API の一時的な失敗"))
	})

	t.Run("API の一時的な失敗が3回続いたら、その誤りを返す", func(t *testing.T) {
		t.Parallel()
		list, n := listSeq(t, prQuery, flaky)
		_, err := pollRuns(context.Background(), list, newFakeClock().clock(), exps, prQuery, fromT0, io.Discard)
		require.ErrorIs(t, err, errTransient)
		require.ErrorIs(t, err, errRunsAPI)
		assert.Equal(t, 3, *n)
	})

	t.Run("API の一時的な失敗は、間に成功すれば数え直す", func(t *testing.T) {
		t.Parallel()
		list, _ := listSeq(t, prQuery, flaky, flaky, runs(running(1, wfA)), flaky, flaky, runs(done(1, wfA, "success")))
		_, err := pollRuns(context.Background(), list, newFakeClock().clock(), exps, prQuery, fromT0, io.Discard)
		require.NoError(t, err)
	})

	t.Run("API の一時的な失敗は、間に一覧の変化か rate limit の応答を挟めば数え直す", func(t *testing.T) {
		t.Parallel()
		list, n := listSeq(t, prQuery, flaky, flaky, fails(errRunsChanged), flaky, flaky, fails(rateLimitedError{retryAfter: time.Second}), flaky, flaky, runs(done(1, wfA, "success")))
		_, err := pollRuns(context.Background(), list, newFakeClock().clock(), exps, prQuery, fromT0, io.Discard)
		require.NoError(t, err)
		assert.Equal(t, 9, *n)
	})

	t.Run("API の一時的な失敗の間に締切が来たら errTimeout", func(t *testing.T) {
		t.Parallel()
		list, n := listSeq(t, prQuery, flaky)
		w := window{since: t0, start: t0, deadline: t0.Add(2 * pollInterval)}
		_, err := pollRuns(context.Background(), list, newFakeClock().clock(), exps, prQuery, w, io.Discard)
		require.ErrorIs(t, err, errTimeout)
		assert.Equal(t, 1, *n)
	})

	settling := window{start: t0, settled: t0.Add(settleTime), deadline: t0.Add(pollTimeout)}
	for name, c := range map[string]struct {
		conclusion string
		want       error
	}{"success": {"success", nil}, "failure": {"failure", errFailed}} {
		t.Run("settled までは結論が "+name+" でも決めず、settled ちょうどの問い合わせで決める", func(t *testing.T) {
			t.Parallel()
			list, n := listSeq(t, prQuery, runs(done(1, wfA, c.conclusion)))
			var out bytes.Buffer
			_, err := pollRuns(context.Background(), list, newFakeClock().clock(), exps, prQuery, settling, &out)
			assert.Equal(t, int(settleTime/pollInterval), *n)
			assert.Contains(t, out.String(), "起動から 2m0s までは決めません")
			if c.want == nil {
				require.NoError(t, err)
				return
			}
			require.ErrorIs(t, err, c.want)
		})
	}

	t.Run("settled までに現れた新しい run の結論で決める", func(t *testing.T) {
		t.Parallel()
		list, _ := listSeq(t, prQuery, runs(done(1, wfA, "success")), runs(done(1, wfA, "success"), done(2, wfA, "failure")))
		_, err := pollRuns(context.Background(), list, newFakeClock().clock(), exps, prQuery, settling, io.Discard)
		require.ErrorIs(t, err, errFailed)
	})

	t.Run("settled までに取り消された run の後の run が成功すれば合格する", func(t *testing.T) {
		t.Parallel()
		list, _ := listSeq(t, prQuery, runs(done(1, wfA, "cancelled")), runs(done(1, wfA, "cancelled"), done(2, wfA, "success")))
		_, err := pollRuns(context.Background(), list, newFakeClock().clock(), exps, prQuery, settling, io.Discard)
		require.NoError(t, err)
	})

	t.Run("合否に数える検査が無ければ settled を待たずに ErrNoChecks", func(t *testing.T) {
		t.Parallel()
		list, n := listSeq(t, prQuery, runs())
		_, err := pollRuns(context.Background(), list, newFakeClock().clock(), nil, prQuery, settling, io.Discard)
		require.ErrorIs(t, err, checksdecl.ErrNoChecks)
		assert.Equal(t, 1, *n)
	})

	t.Run("待ちが取り消されたら誤りを返す", func(t *testing.T) {
		t.Parallel()
		c := clock{now: func() time.Time { return t0 }, sleep: func(context.Context, time.Duration) error { return context.Canceled }}
		list, n := listSeq(t, prQuery, runs())
		_, err := pollRuns(context.Background(), list, c, exps, prQuery, fromT0, io.Discard)
		require.ErrorIs(t, err, context.Canceled)
		assert.Equal(t, 0, *n)
	})
}

func Test_retries_again(t *testing.T) {
	t.Parallel()

	t.Run("一時的な失敗でなければ、数えずに false を返す", func(t *testing.T) {
		t.Parallel()
		var out bytes.Buffer
		r := retries{w: &out}
		assert.False(t, r.again(errRunsAPI))
		assert.Equal(t, 0, r.n)
		assert.Empty(t, out.String())
	})

	t.Run("続けて3回目で false を返し、成功で数え直す", func(t *testing.T) {
		t.Parallel()
		r := retries{w: io.Discard}
		var got []bool
		for _, err := range []error{errTransient, errTransient, errTransient, nil, errTransient, errRunsChanged, errTransient, errTransient} {
			got = append(got, r.again(err))
		}
		assert.Equal(t, []bool{true, true, false, false, true, false, true, true}, got)
	})
}

func Test_waitUntil(t *testing.T) {
	t.Parallel()

	t.Run("時刻まで待ち、deadline を越えない", func(t *testing.T) {
		t.Parallel()
		fc := newFakeClock()
		require.NoError(t, waitUntil(context.Background(), fc.clock(), fc.t.Add(time.Minute), fc.t.Add(time.Hour)))
		require.NoError(t, waitUntil(context.Background(), fc.clock(), fc.t.Add(2*time.Hour), fc.t.Add(time.Second)))
		require.NoError(t, waitUntil(context.Background(), fc.clock(), fc.t.Add(-time.Second), fc.t.Add(time.Hour)))
		assert.Equal(t, []time.Duration{time.Minute, time.Second}, fc.slept)
	})
}

func Test_waiting(t *testing.T) {
	t.Parallel()

	t.Run("合否に数える検査で、合格していないものだけを返す", func(t *testing.T) {
		t.Parallel()
		got := waiting(nil, []row{{Name: "a", Required: true, Should: true}, {Name: "b", Required: true, Should: true, State: stateOK}, {Name: "c", Should: true}, {Name: "d", Required: true}})
		assert.Equal(t, []string{"a", "d"}, got)
	})

	t.Run("一度も判定していなければ、合否に数える走るべき検査を返す", func(t *testing.T) {
		t.Parallel()
		got := waiting([]expectation{exp("a", wfA, true, true), exp("b", wfB, true, false), exp("c", wfA, false, true)}, nil)
		assert.Equal(t, []string{"a"}, got)
	})
}

func Test_realClock(t *testing.T) {
	t.Parallel()

	t.Run("取り消された文脈では待たずに誤りを返す", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		require.ErrorIs(t, realClock().sleep(ctx, time.Hour), context.Canceled)
	})

	t.Run("短い待ちは待ってから返す", func(t *testing.T) {
		t.Parallel()
		require.NoError(t, realClock().sleep(context.Background(), time.Millisecond))
	})
}

// fakeAPI は、list と、run の作成を t0、job を0件、Pull Request のいまの head と base を問い合わせのものと prTarget として返す
// runsAPI。created に渡された ID を覚える。
func fakeAPI(list runsLister) (runsAPI, *int64) {
	var got int64
	var head string
	asked := func(ctx context.Context, q runsQuery) ([]wfRun, rateInfo, error) {
		head = q.headSHA
		return list(ctx, q)
	}
	return runsAPI{
		list: asked,
		created: func(_ context.Context, id int64) (time.Time, error) {
			got = id
			return t0, nil
		},
		jobs: func(context.Context, int64, int) ([]runJob, int, error) { return nil, 0, nil },
		pull: func(context.Context, int) (pullState, error) { return pullState{headSHA: head, base: prTarget}, nil },
	}, &got
}

var ciEnv = envOf(map[string]string{"GITHUB_RUN_ID": "42"})

func prEnv(t *testing.T, head string) func(string) string {
	t.Helper()
	return envOf(map[string]string{"GITHUB_RUN_ID": "42", "GITHUB_EVENT_PATH": eventFile(t, eventOf(7, head, "feature/x", 100))})
}

func Test_runPoll_pull(t *testing.T) {
	t.Parallel()
	prArgv := []string{"poll", "--decl-rev", "base", "--base", "base", "--head", "head", "--base-ref", "release/v0.2.0"}

	for name, c := range map[string]struct {
		pull pullState
		err  error
		want error
	}{
		"head が変わっていれば errPullMoved": {pullState{headSHA: "newer", base: prTarget}, nil, errPullMoved},
		"base が変わっていれば errPullMoved": {pullState{headSHA: "head", base: "hotfix/x"}, nil, errPullMoved},
		"base を変えて戻していれば errPullMoved": {pullState{headSHA: "head", base: prTarget, changes: []baseChange{
			{At: t0.Add(time.Second), From: prTarget, To: "x"}, {At: t0.Add(time.Minute), From: "x", To: prTarget}}}, nil, errPullMoved},
		"読めなければその誤り": {pullState{}, errRunsAPI, errRunsAPI},
	} {
		t.Run("検査が全部 success でも、Pull Request の"+name, func(t *testing.T) {
			t.Parallel()
			g := repoOf(repoDecl, map[string]string{"docs/a.md": "x\n"})
			list, _ := listSeq(t, runsQuery{headSHA: "head", event: "pull_request"}, runs(headRun(1, "always", "success")))
			api, _ := fakeAPI(list)
			n := 0
			api.pull = func(_ context.Context, number int) (pullState, error) {
				assert.Equal(t, 7, number)
				if n++; n == 1 {
					return pullState{headSHA: "head", base: prTarget}, nil
				}
				return c.pull, c.err
			}
			var out bytes.Buffer
			require.ErrorIs(t, runWith(prArgv, g.reader(), prEnv(t, "head"), &out, api, newFakeClock().clock()), c.want)
			assert.Contains(t, out.String(), "| always | はい | はい | success（試行 1） | ✅ |")
			assert.Contains(t, out.String(), "\n❌ ")
		})
	}

	for name, moved := range map[string]pullState{"head": {headSHA: "newer", base: prTarget}, "base": {headSHA: "head", base: "hotfix/x"}} {
		t.Run("検査を待つ間に Pull Request の "+name+" が変われば errPullMoved", func(t *testing.T) {
			t.Parallel()
			g := repoOf(repoDecl, map[string]string{"docs/a.md": "x\n"})
			now := pullState{headSHA: "head", base: prTarget}
			pending := running(1, ".github/workflows/always.yaml")
			pending.HeadSHA = "head"
			waits := runs(pending)
			last := func() ([]wfRun, rateInfo, error) {
				now = moved
				return runs(headRun(1, "always", "success"))()
			}
			list, _ := listSeq(t, runsQuery{headSHA: "head", event: "pull_request"}, waits, waits, waits, waits, waits, waits, last)
			api, _ := fakeAPI(list)
			api.pull = func(context.Context, int) (pullState, error) { return now, nil }
			require.ErrorIs(t, runWith(prArgv, g.reader(), prEnv(t, "head"), &bytes.Buffer{}, api, newFakeClock().clock()), errPullMoved)
		})
	}

	t.Run("Pull Request の読み直しが rate limit で拒まれたら、待って読み直す", func(t *testing.T) {
		t.Parallel()
		g := repoOf(repoDecl, map[string]string{"docs/a.md": "x\n"})
		list, _ := listSeq(t, runsQuery{headSHA: "head", event: "pull_request"}, runs(headRun(1, "always", "success")))
		api, _ := fakeAPI(list)
		n := 0
		api.pull = func(context.Context, int) (pullState, error) {
			n++
			if n == 2 {
				return pullState{}, rateLimitedError{retryAfter: 30 * time.Second}
			}
			return pullState{headSHA: "head", base: prTarget}, nil
		}
		fc := newFakeClock()
		require.NoError(t, runWith(prArgv, g.reader(), prEnv(t, "head"), &bytes.Buffer{}, api, fc.clock()))
		assert.Equal(t, 3, n)
		assert.Equal(t, 30*time.Second, fc.slept[len(fc.slept)-1])
	})

	t.Run("最初の Pull Request の読み取りに失敗したら、run を問い合わせずにその誤りを返す", func(t *testing.T) {
		t.Parallel()
		g := repoOf(repoDecl, map[string]string{"docs/a.md": "x\n"})
		list, n := listSeq(t, runsQuery{}, runs())
		api, _ := fakeAPI(list)
		api.pull = func(context.Context, int) (pullState, error) { return pullState{}, errRunsAPI }
		require.ErrorIs(t, runWith(prArgv, g.reader(), prEnv(t, "head"), &bytes.Buffer{}, api, newFakeClock().clock()), errRunsAPI)
		assert.Zero(t, *n)
	})

	t.Run("gate の run の作成の後、プログラムの起動の前に base が変わって戻っていれば errPullMoved", func(t *testing.T) {
		t.Parallel()
		g := repoOf(repoDecl, map[string]string{"docs/a.md": "x\n"})
		list, _ := listSeq(t, runsQuery{headSHA: "head", event: "pull_request"}, runs(headRun(1, "always", "success")))
		api, _ := fakeAPI(list)
		api.created = func(context.Context, int64) (time.Time, error) { return t0.Add(-time.Minute), nil }
		api.pull = func(context.Context, int) (pullState, error) {
			return pullState{headSHA: "head", base: prTarget, changes: []baseChange{{At: t0.Add(-time.Second), From: "x", To: prTarget}}}, nil
		}
		require.ErrorIs(t, runWith(prArgv, g.reader(), prEnv(t, "head"), &bytes.Buffer{}, api, newFakeClock().clock()), errPullMoved)
	})

	t.Run("gate の run の作成を読めなければ、run を問い合わせずにその誤りを返す", func(t *testing.T) {
		t.Parallel()
		g := repoOf(repoDecl, map[string]string{"docs/a.md": "x\n"})
		list, n := listSeq(t, runsQuery{}, runs())
		api, _ := fakeAPI(list)
		api.created = func(context.Context, int64) (time.Time, error) { return time.Time{}, errRunsAPI }
		require.ErrorIs(t, runWith(prArgv, g.reader(), prEnv(t, "head"), &bytes.Buffer{}, api, newFakeClock().clock()), errRunsAPI)
		assert.Zero(t, *n)
	})

	t.Run("base の変更で起動した gate は、変更が履歴に出てから、その後の run だけで決める", func(t *testing.T) {
		t.Parallel()
		g := repoOf(repoDecl, map[string]string{"docs/a.md": "x\n"})
		// 時刻で外さなければ、ID の大きい stale が選ばれる。
		stale, fresh := createdAt(headRun(2, "always", "failure"), -time.Hour), createdAt(headRun(1, "always", "success"), time.Minute)
		list, _ := listSeq(t, runsQuery{headSHA: "head", event: "pull_request"}, runs(stale), runs(stale, fresh))
		api, _ := fakeAPI(list)
		n := 0
		api.pull = func(context.Context, int) (pullState, error) {
			s := pullState{headSHA: "head", base: prTarget}
			if n++; n > 2 {
				s.changes = []baseChange{{At: t0.Add(-time.Second), From: "x", To: prTarget}}
			}
			return s, nil
		}
		env := envOf(map[string]string{"GITHUB_RUN_ID": "42", "GITHUB_EVENT_PATH": eventFile(t, retargetOf("head", "x", t0))})
		require.NoError(t, runWith(prArgv, g.reader(), env, &bytes.Buffer{}, api, newFakeClock().clock()))
		assert.Equal(t, 4, n)
	})
}

func Test_runPoll(t *testing.T) {
	t.Parallel()
	prArgv := []string{"poll", "--decl-rev", "base", "--base", "base", "--head", "head", "--base-ref", "release/v0.2.0"}

	t.Run("changes と同じ規則で走るべき検査を決め、head の pull_request の run が success なら合格し、表を書く", func(t *testing.T) {
		t.Parallel()
		g := repoOf(repoDecl, map[string]string{"docs/a.md": "x\n"})
		r := done(1, ".github/workflows/always.yaml", "success")
		r.HeadSHA = "head"
		list, _ := listSeq(t, runsQuery{headSHA: "head", event: "pull_request"}, runs(r))
		api, _ := fakeAPI(list)
		var out bytes.Buffer
		require.NoError(t, runWith(prArgv, g.reader(), prEnv(t, "head"), &out, api, newFakeClock().clock()))
		assert.Contains(t, out.String(), "| always | はい | はい | success（試行 1） | ✅ |")
		assert.Contains(t, out.String(), "| go | はい | いいえ | run なし | ✅ |")
	})

	t.Run("決まらない問い合わせの後に待っている検査を書き、判定の表は最後に1度だけ書く。summary には経過を書かない", func(t *testing.T) {
		t.Parallel()
		g := repoOf(repoDecl, map[string]string{"docs/a.md": "x\n"})
		pending, ok := running(1, ".github/workflows/always.yaml"), done(1, ".github/workflows/always.yaml", "success")
		pending.HeadSHA, ok.HeadSHA = "head", "head"
		list, _ := listSeq(t, runsQuery{headSHA: "head", event: "pull_request"}, runs(pending), runs(ok))
		api, _ := fakeAPI(list)
		summary := filepath.Join(t.TempDir(), "summary")
		var out bytes.Buffer
		require.NoError(t, runWith(append(prArgv, "--summary", summary), g.reader(), prEnv(t, "head"), &out, api, newFakeClock().clock()))
		got := out.String()
		assert.Equal(t, 1, strings.Count(got, "⏳ 待っている検査（起動から 20s）: always\n"))
		assert.Equal(t, 1, strings.Count(got, "## ci-gate"))
		assert.Less(t, strings.Index(got, "⏳"), strings.Index(got, "## ci-gate"))
		sum, err := os.ReadFile(summary) //nolint:gosec // t.TempDir の下
		require.NoError(t, err)
		assert.NotContains(t, string(sum), "⏳")
	})

	for name, c := range map[string]struct {
		made time.Duration
		want error
	}{
		"gate の起動から5分で作られた run は数える":               {15 * time.Minute, nil},
		"gate の起動から5分より後に作られた run は errNotStarted": {15*time.Minute + time.Second, errNotStarted},
		"gate の起動より1時間前に作られた run も数える":             {-50 * time.Minute, nil},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			g := repoOf(repoDecl, map[string]string{"docs/a.md": "x\n"})
			r := createdAt(done(1, ".github/workflows/always.yaml", "success"), c.made)
			r.HeadSHA = "head"
			list, _ := listSeq(t, runsQuery{headSHA: "head", event: "pull_request"}, runs(r))
			api, _ := fakeAPI(list)
			fc := &fakeClock{t: t0.Add(10 * time.Minute)}
			err := runWith(prArgv, g.reader(), prEnv(t, "head"), &bytes.Buffer{}, api, fc.clock())
			if c.want == nil {
				require.NoError(t, err)
				return
			}
			require.ErrorIs(t, err, c.want)
		})
	}

	t.Run("未起動の5分は、宣言を読む時間を含めて数える", func(t *testing.T) {
		t.Parallel()
		g := repoOf(repoDecl, map[string]string{"docs/a.md": "x\n"}).reader()
		fc := newFakeClock()
		show := g.show
		g.show = func(rev, path string) ([]byte, error) {
			fc.t = fc.t.Add(10 * time.Second)
			return show(rev, path)
		}
		r := createdAt(done(1, ".github/workflows/always.yaml", "success"), notStarted+time.Second)
		r.HeadSHA = "head"
		list, _ := listSeq(t, runsQuery{headSHA: "head", event: "pull_request"}, runs(r))
		api, _ := fakeAPI(list)
		require.ErrorIs(t, runWith(prArgv, g, prEnv(t, "head"), &bytes.Buffer{}, api, fc.clock()), errNotStarted)
	})

	for name, title := range map[string]string{
		"別の Pull Request の題": titleOf(8, prTarget),
		"前の base の題":         titleOf(7, "hotfix/x"),
		"題が workflow の名前":    "Always",
		"題が空":                "",
	} {
		for _, conclusion := range []string{"success", "failure"} {
			t.Run("走るべき検査の run が"+name+"の "+conclusion+" だけなら errNotStarted", func(t *testing.T) {
				t.Parallel()
				g := repoOf(repoDecl, map[string]string{"docs/a.md": "x\n"})
				r := headRun(1, "always", conclusion)
				r.DisplayTitle = title
				list, _ := listSeq(t, runsQuery{headSHA: "head", event: "pull_request"}, runs(r))
				api, _ := fakeAPI(list)
				require.ErrorIs(t, runWith(prArgv, g.reader(), prEnv(t, "head"), &bytes.Buffer{}, api, newFakeClock().clock()), errNotStarted)
			})
		}
		t.Run("自分の failure の後に"+name+"の success が在っても errFailed", func(t *testing.T) {
			t.Parallel()
			g := repoOf(repoDecl, map[string]string{"docs/a.md": "x\n"})
			other := headRun(2, "always", "success")
			other.DisplayTitle = title
			list, _ := listSeq(t, runsQuery{headSHA: "head", event: "pull_request"}, runs(headRun(1, "always", "failure"), other))
			api, _ := fakeAPI(list)
			require.ErrorIs(t, runWith(prArgv, g.reader(), prEnv(t, "head"), &bytes.Buffer{}, api, newFakeClock().clock()), errFailed)
		})
	}

	t.Run("起動から2分までに現れた走るべきでない検査の run が、ちょうど2分の問い合わせで初めて見えた失敗なら合格にしない", func(t *testing.T) {
		t.Parallel()
		g := repoOf(repoDecl, map[string]string{"docs/a.md": "x\n"})
		always := headRun(1, "always", "success")
		only := runs(always)
		list, n := listSeq(t, runsQuery{headSHA: "head", event: "pull_request"}, only, only, only, only, only, runs(always, headRun(2, "go", "failure")))
		api, _ := fakeAPI(list)
		require.ErrorIs(t, runWith(prArgv, g.reader(), prEnv(t, "head"), &bytes.Buffer{}, api, newFakeClock().clock()), errFailed)
		assert.Equal(t, 6, *n)
	})

	t.Run("失敗したら、run へのリンク・失敗した job と step・次の一手を summary に書く", func(t *testing.T) {
		t.Parallel()
		g := repoOf(repoDecl, map[string]string{"docs/a.md": "x\n"})
		r := done(5, ".github/workflows/always.yaml", "failure")
		r.HeadSHA, r.HTMLURL = "head", "https://example.com/runs/5"
		list, _ := listSeq(t, runsQuery{headSHA: "head", event: "pull_request"}, runs(r))
		api, _ := fakeAPI(list)
		api.jobs = func(_ context.Context, id int64, _ int) ([]runJob, int, error) {
			assert.Equal(t, int64(5), id)
			return []runJob{{Name: "lint", Conclusion: "failure", Steps: []jobStep{{Name: "Run", Conclusion: "failure"}}}}, 1, nil
		}
		summary := filepath.Join(t.TempDir(), "summary")
		require.ErrorIs(t, runWith(append(slices.Clone(prArgv), "--summary", summary), g.reader(), prEnv(t, "head"), &bytes.Buffer{}, api, newFakeClock().clock()), errFailed)
		got, err := os.ReadFile(summary) //nolint:gosec // t.TempDir の下
		require.NoError(t, err)
		assert.Contains(t, string(got), "| always | はい | はい | [failure（試行 1）](https://example.com/runs/5) | ❌ |")
		assert.Contains(t, string(got), "\n- always\n  - lint（failure）: Run（failure）\n")
		assert.Contains(t, string(got), "この gate も走り直してください")
	})

	t.Run("検査が終わらなければ、gate の起動から60分で errTimeout", func(t *testing.T) {
		t.Parallel()
		g := repoOf(repoDecl, map[string]string{"docs/a.md": "x\n"})
		r := running(1, ".github/workflows/always.yaml")
		r.HeadSHA = "head"
		list, _ := listSeq(t, runsQuery{headSHA: "head", event: "pull_request"}, runs(r))
		api, _ := fakeAPI(list)
		start := t0.Add(10 * time.Minute)
		fc := &fakeClock{t: start}
		require.ErrorIs(t, runWith(prArgv, g.reader(), prEnv(t, "head"), &bytes.Buffer{}, api, fc.clock()), errTimeout)
		assert.Equal(t, start.Add(time.Hour), fc.t)
	})

	t.Run("GITHUB_EVENT_PATH が無ければ問い合わせずに使い方の誤り", func(t *testing.T) {
		t.Parallel()
		g := repoOf(repoDecl, map[string]string{"docs/a.md": "x\n"})
		list, n := listSeq(t, runsQuery{}, runs())
		api, _ := fakeAPI(list)
		require.ErrorIs(t, runWith(prArgv, g.reader(), ciEnv, &bytes.Buffer{}, api, newFakeClock().clock()), errUsage)
		assert.Equal(t, 0, *n)
	})

	t.Run("走るべき検査が起動しなければ errNotStarted", func(t *testing.T) {
		t.Parallel()
		g := repoOf(repoDecl, map[string]string{"docs/a.md": "x\n"})
		list, _ := listSeq(t, runsQuery{headSHA: "head", event: "pull_request"}, runs())
		api, _ := fakeAPI(list)
		err := runWith(prArgv, g.reader(), prEnv(t, "head"), &bytes.Buffer{}, api, newFakeClock().clock())
		require.ErrorIs(t, err, errNotStarted)
	})

	t.Run("集合を決められなければ問い合わせない", func(t *testing.T) {
		t.Parallel()
		g := repoOf(repoDecl, map[string]string{"docs/a.md": "x\n"})
		list, n := listSeq(t, runsQuery{}, runs())
		api, _ := fakeAPI(list)
		err := runWith([]string{"poll", "--decl-rev", "base", "--base", "base", "--head", "head"}, g.reader(), prEnv(t, "head"), &bytes.Buffer{}, api, newFakeClock().clock())
		require.ErrorIs(t, err, errUsage)
		assert.Equal(t, 0, *n)
	})

}

func Test_gateCreated(t *testing.T) {
	t.Parallel()

	for name, v := range map[string]string{"空": "", "数でない": "x", "0": "0", "負": "-1"} {
		t.Run("GITHUB_RUN_ID が"+name+"なら使い方の誤り", func(t *testing.T) {
			t.Parallel()
			api, _ := fakeAPI(nil)
			_, err := gateCreated(context.Background(), api, envOf(map[string]string{"GITHUB_RUN_ID": v}), newFakeClock().clock(), t0.Add(pollTimeout), io.Discard)
			require.ErrorIs(t, err, errUsage)
		})
	}

	t.Run("GITHUB_RUN_ID の run の作成を返す", func(t *testing.T) {
		t.Parallel()
		api, id := fakeAPI(nil)
		got, err := gateCreated(context.Background(), api, ciEnv, newFakeClock().clock(), t0.Add(pollTimeout), io.Discard)
		require.NoError(t, err)
		assert.Equal(t, t0, got)
		assert.Equal(t, int64(42), *id)
	})
}

func Test_readWithRetry(t *testing.T) {
	t.Parallel()

	t.Run("rate limit で拒まれたら待って読み直す", func(t *testing.T) {
		t.Parallel()
		fc := newFakeClock()
		n := 0
		got, err := readWithRetry(context.Background(), fc.clock(), t0.Add(pollTimeout), io.Discard, "run の作成", func(context.Context) (time.Time, error) {
			n++
			if n == 1 {
				return time.Time{}, rateLimitedError{retryAfter: 30 * time.Second}
			}
			return t0, nil
		})
		require.NoError(t, err)
		assert.Equal(t, t0, got)
		assert.Equal(t, []time.Duration{30 * time.Second}, fc.slept)
	})

	for name, c := range map[string]struct {
		fails int
		want  error
	}{
		"一時的な失敗が2回なら、20秒おきに読み直す": {2, nil},
		"一時的な失敗が3回続いたら、その誤りを返す":  {3, errTransient},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			fc := newFakeClock()
			n := 0
			_, err := readWithRetry(context.Background(), fc.clock(), t0.Add(pollTimeout), io.Discard, "run の作成", func(context.Context) (time.Time, error) {
				n++
				if n <= c.fails {
					return time.Time{}, transient(errRunsAPI)
				}
				return t0, nil
			})
			assert.Equal(t, 3, n)
			assert.Equal(t, []time.Duration{pollInterval, pollInterval}, fc.slept)
			if c.want == nil {
				require.NoError(t, err)
				return
			}
			require.ErrorIs(t, err, c.want)
		})
	}

	t.Run("一時的な失敗は、間に rate limit の応答を挟めば数え直す", func(t *testing.T) {
		t.Parallel()
		flaky := transient(errRunsAPI)
		errs := []error{flaky, flaky, rateLimitedError{retryAfter: time.Second}, flaky, flaky, nil}
		n := 0
		_, err := readWithRetry(context.Background(), newFakeClock().clock(), t0.Add(pollTimeout), io.Discard, "run の作成", func(context.Context) (time.Time, error) {
			n++
			return t0, errs[n-1]
		})
		require.NoError(t, err)
		assert.Equal(t, len(errs), n)
	})

	t.Run("ほかの誤りはそのまま返す", func(t *testing.T) {
		t.Parallel()
		_, err := readWithRetry(context.Background(), newFakeClock().clock(), t0.Add(pollTimeout), io.Discard, "run の作成", func(context.Context) (time.Time, error) { return time.Time{}, errRunsAPI })
		require.ErrorIs(t, err, errRunsAPI)
	})

	t.Run("締切を過ぎてから読めても時間切れ", func(t *testing.T) {
		t.Parallel()
		fc := newFakeClock()
		_, err := readWithRetry(context.Background(), fc.clock(), t0.Add(pollTimeout), io.Discard, "run の作成", func(context.Context) (time.Time, error) {
			fc.t = t0.Add(pollTimeout)
			return t0, nil
		})
		require.ErrorIs(t, err, errTimeout)
	})

	t.Run("拒まれ続けたら時間切れ", func(t *testing.T) {
		t.Parallel()
		_, err := readWithRetry(context.Background(), newFakeClock().clock(), t0.Add(pollTimeout), io.Discard, "run の作成", func(context.Context) (time.Time, error) {
			return time.Time{}, rateLimitedError{retryAfter: time.Minute}
		})
		require.ErrorIs(t, err, errTimeout)
	})
}

func Test_waitLimited(t *testing.T) {
	t.Parallel()

	t.Run("reset があればその時刻まで、無ければ retryAfter だけ待つ", func(t *testing.T) {
		t.Parallel()
		fc := newFakeClock()
		require.NoError(t, waitLimited(context.Background(), fc.clock(), rateLimitedError{reset: t0.Add(time.Minute)}, t0.Add(time.Hour)))
		require.NoError(t, waitLimited(context.Background(), fc.clock(), rateLimitedError{retryAfter: time.Second}, t0.Add(time.Hour)))
		assert.Equal(t, []time.Duration{time.Minute, time.Second}, fc.slept)
	})
}

func Test_runLinePoll(t *testing.T) {
	t.Parallel()
	g := repoOf(repoDecl, nil)
	lineQuery := runsQuery{headSHA: "head", event: "push", branch: "release/v0.2.0"}

	t.Run("線への push で、その線の木の検査の push の run が success なら合格する", func(t *testing.T) {
		t.Parallel()
		r := done(1, ".github/workflows/go.yaml", "success")
		r.Event, r.HeadSHA, r.HeadBranch = "push", "head", "release/v0.2.0"
		list, _ := listSeq(t, lineQuery, runs(r))
		api, _ := fakeAPI(list)
		var out bytes.Buffer
		err := runWith([]string{"line-poll", "--decl-rev", "head", "--event", "push", "--ref", "refs/heads/release/v0.2.0"}, g.reader(), ciEnv, &out, api, newFakeClock().clock())
		require.NoError(t, err)
		assert.Contains(t, out.String(), "## line-gate")
		assert.NotContains(t, out.String(), "| always |")
	})

	t.Run("決まらない問い合わせの後に待っている検査を書き、失敗なら判定の誤りを返す", func(t *testing.T) {
		t.Parallel()
		pending, failed := done(1, ".github/workflows/go.yaml", ""), done(1, ".github/workflows/go.yaml", "failure")
		pending.Status = "in_progress"
		for _, r := range []*wfRun{&pending, &failed} {
			r.Event, r.HeadSHA, r.HeadBranch = "push", "head", "release/v0.2.0"
		}
		list, _ := listSeq(t, lineQuery, runs(pending), runs(failed))
		api, _ := fakeAPI(list)
		var out bytes.Buffer
		err := runWith([]string{"line-poll", "--decl-rev", "head", "--event", "push", "--ref", "refs/heads/release/v0.2.0"}, g.reader(), ciEnv, &out, api, newFakeClock().clock())
		require.ErrorIs(t, err, errFailed)
		assert.Contains(t, out.String(), "⏳ 待っている検査（起動から 20s）: go\n")
		assert.Equal(t, 1, strings.Count(out.String(), "## line-gate"))
	})

	t.Run("run の作成から遅れて起動しても、未起動の5分と締切の60分を起動から数える", func(t *testing.T) {
		t.Parallel()
		start := t0.Add(10 * time.Minute)
		r := createdAt(done(1, ".github/workflows/go.yaml", ""), 10*time.Minute+notStarted)
		r.Status, r.Event, r.HeadSHA, r.HeadBranch = "in_progress", "push", "head", "release/v0.2.0"
		list, _ := listSeq(t, lineQuery, runs(r))
		api, _ := fakeAPI(list)
		fc := &fakeClock{t: start}
		err := runWith([]string{"line-poll", "--decl-rev", "head", "--event", "push", "--ref", "refs/heads/release/v0.2.0"}, g.reader(), ciEnv, &bytes.Buffer{}, api, fc.clock())
		require.ErrorIs(t, err, errTimeout)
		assert.Equal(t, start.Add(time.Hour), fc.t)
	})

	t.Run("未起動の5分は、宣言を読む時間を含めて数える", func(t *testing.T) {
		t.Parallel()
		fc := newFakeClock()
		slow := g.reader()
		show := slow.show
		slow.show = func(rev, path string) ([]byte, error) {
			fc.t = fc.t.Add(10 * time.Second)
			return show(rev, path)
		}
		r := createdAt(done(1, ".github/workflows/go.yaml", "success"), 5*time.Minute+time.Second)
		r.Event, r.HeadSHA, r.HeadBranch = "push", "head", "release/v0.2.0"
		list, _ := listSeq(t, lineQuery, runs(r))
		api, _ := fakeAPI(list)
		err := runWith([]string{"line-poll", "--decl-rev", "head", "--event", "push", "--ref", "refs/heads/release/v0.2.0"}, slow, ciEnv, &bytes.Buffer{}, api, fc.clock())
		require.ErrorIs(t, err, errNotStarted)
	})

	// 線の検証を走り直すと、run の作成は最初の試行の時刻のままで、起動だけが新しくなる。
	for name, c := range map[string]struct {
		made time.Duration
		want error
	}{
		"線の検証の run の作成から1分前までに作られた run は数える":            {-time.Minute, nil},
		"線の検証の run の作成から1分より前に作られた run は errNotStarted": {-time.Minute - time.Second, errNotStarted},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := createdAt(done(1, ".github/workflows/go.yaml", "success"), c.made)
			r.Event, r.HeadSHA, r.HeadBranch = "push", "head", "release/v0.2.0"
			list, _ := listSeq(t, lineQuery, runs(r))
			api, _ := fakeAPI(list)
			fc := &fakeClock{t: t0.Add(10 * time.Minute)}
			err := runWith([]string{"line-poll", "--decl-rev", "head", "--event", "push", "--ref", "refs/heads/release/v0.2.0"}, g.reader(), ciEnv, &bytes.Buffer{}, api, fc.clock())
			if c.want == nil {
				require.NoError(t, err)
				assert.Equal(t, []time.Duration{pollInterval}, fc.slept, "線の検証は、結論が出れば待たずに決める")
				return
			}
			require.ErrorIs(t, err, c.want)
		})
	}

	t.Run("GITHUB_RUN_ID の run の作成を読めなければ、問い合わせずにその誤りを返す", func(t *testing.T) {
		t.Parallel()
		list, n := listSeq(t, lineQuery, runs())
		api, id := fakeAPI(list)
		api.created = func(_ context.Context, got int64) (time.Time, error) { *id = got; return time.Time{}, errRunsAPI }
		err := runWith([]string{"line-poll", "--decl-rev", "head", "--event", "push", "--ref", "refs/heads/release/v0.2.0"}, g.reader(), ciEnv, &bytes.Buffer{}, api, newFakeClock().clock())
		require.ErrorIs(t, err, errRunsAPI)
		assert.Equal(t, int64(42), *id)
		assert.Equal(t, 0, *n)
	})

	t.Run("別の線への push の run だけなら、その線では起動していない", func(t *testing.T) {
		t.Parallel()
		r := done(1, ".github/workflows/go.yaml", "success")
		r.Event, r.HeadSHA, r.HeadBranch = "push", "head", "release/v0.3.0"
		list, _ := listSeq(t, lineQuery, runs(r))
		api, _ := fakeAPI(list)
		err := runWith([]string{"line-poll", "--decl-rev", "head", "--event", "push", "--ref", "refs/heads/release/v0.2.0"}, g.reader(), ciEnv, &bytes.Buffer{}, api, newFakeClock().clock())
		require.ErrorIs(t, err, errNotStarted)
	})

	t.Run("plan_env を持つ検査は線の検証で待たない", func(t *testing.T) {
		t.Parallel()
		withPlan := repoOf(`{"checks": [
	{"name": "go", "workflow": "go.yaml", "paths": ["**/*.go"], "scope": "tree", "required": true},
	{"name": "plan", "workflow": "plan.yaml", "paths": [], "scope": "tree", "required": true, "plan_env": "admin", "contexts": ["plan-admin-identity"]}
]}`, nil)
		r := done(1, ".github/workflows/go.yaml", "success")
		r.Event, r.HeadSHA, r.HeadBranch = "push", "head", "release/v0.2.0"
		list, _ := listSeq(t, lineQuery, runs(r))
		api, _ := fakeAPI(list)
		var out bytes.Buffer
		err := runWith([]string{"line-poll", "--decl-rev", "head", "--event", "push", "--ref", "refs/heads/release/v0.2.0"}, withPlan.reader(), ciEnv, &out, api, newFakeClock().clock())
		require.NoError(t, err)
		assert.NotContains(t, out.String(), "| plan |")
	})

	withRemoval := repoOf(`{"checks": [
	{"name": "go", "workflow": "go.yaml", "paths": ["**/*.go"], "scope": "tree", "required": true},
	{"name": "removed", "workflow": "removed.yaml", "paths": [], "scope": "tree", "required": true, "select": "removal"},
	{"name": "scan", "workflow": "scan.yaml", "paths": [], "scope": "tree", "required": true, "select": "removal"}
]}`, nil)
	linePush := func(id int64, path, conclusion string) wfRun {
		r := done(id, path, conclusion)
		r.Event, r.HeadSHA, r.HeadBranch = "push", "head", "release/v0.2.0"
		return r
	}
	removalWf := ".github/workflows/" + checktriggers.RemovalWorkflow
	lineArgs := []string{"line-poll", "--decl-rev", "head", "--event", "push", "--ref", "refs/heads/release/v0.2.0"}

	t.Run("取り除きで選ぶ検査は、同じ push のまとめる workflow の run が success なら合格する", func(t *testing.T) {
		t.Parallel()
		list, _ := listSeq(t, lineQuery, runs(linePush(1, ".github/workflows/go.yaml", "success"), linePush(2, removalWf, "success")))
		api, _ := fakeAPI(list)
		var out bytes.Buffer
		require.NoError(t, runWith(lineArgs, withRemoval.reader(), ciEnv, &out, api, newFakeClock().clock()))
		assert.Contains(t, out.String(), "| removed | はい | はい | success（試行 1） | ✅ |")
		assert.Contains(t, out.String(), "| scan | はい | はい | success（試行 1） | ✅ |")
	})

	for _, conclusion := range []string{"cancelled", "skipped", "failure"} {
		t.Run("取り除きで選ぶ検査は、まとめる workflow の run が "+conclusion+" なら errFailed", func(t *testing.T) {
			t.Parallel()
			list, _ := listSeq(t, lineQuery, runs(linePush(1, ".github/workflows/go.yaml", "success"), linePush(2, removalWf, conclusion)))
			api, _ := fakeAPI(list)
			var out bytes.Buffer
			err := runWith(lineArgs, withRemoval.reader(), ciEnv, &out, api, newFakeClock().clock())
			require.ErrorIs(t, err, errFailed)
			assert.ErrorContains(t, err, "removed")
			assert.ErrorContains(t, err, "scan")
			assert.Contains(t, out.String(), "| removed | はい | はい | "+conclusion+"（試行 1） | ❌ |")
			assert.Contains(t, out.String(), "| scan | はい | はい | "+conclusion+"（試行 1） | ❌ |")
		})
	}

	t.Run("取り除きで選ぶ検査は、呼ばれる workflow の run が success でも、まとめる workflow の run が来なければ errNotStarted", func(t *testing.T) {
		t.Parallel()
		list, _ := listSeq(t, lineQuery, runs(linePush(1, ".github/workflows/go.yaml", "success"), linePush(2, ".github/workflows/removed.yaml", "success")))
		api, _ := fakeAPI(list)
		err := runWith(lineArgs, withRemoval.reader(), ciEnv, &bytes.Buffer{}, api, newFakeClock().clock())
		require.ErrorIs(t, err, errNotStarted)
	})

	t.Run("失敗したら、run へのリンク・失敗した job と step・次の一手を summary に書く", func(t *testing.T) {
		t.Parallel()
		r := linePush(5, ".github/workflows/go.yaml", "failure")
		r.HTMLURL = "https://example.com/runs/5"
		list, _ := listSeq(t, lineQuery, runs(r, linePush(2, removalWf, "success")))
		api, _ := fakeAPI(list)
		api.jobs = func(context.Context, int64, int) ([]runJob, int, error) {
			return []runJob{{Name: "lint", Conclusion: "failure", Steps: []jobStep{{Name: "Run", Conclusion: "failure"}}}}, 1, nil
		}
		summary := filepath.Join(t.TempDir(), "summary")
		require.ErrorIs(t, runWith(append(slices.Clone(lineArgs), "--summary", summary), withRemoval.reader(), ciEnv, &bytes.Buffer{}, api, newFakeClock().clock()), errFailed)
		got, err := os.ReadFile(summary) //nolint:gosec // t.TempDir の下
		require.NoError(t, err)
		assert.Contains(t, string(got), "| go | はい | はい | [failure（試行 1）](https://example.com/runs/5) | ❌ |")
		assert.Contains(t, string(got), "\n- go\n  - lint（failure）: Run（failure）\n")
		assert.Contains(t, string(got), "この gate も走り直してください")
	})

	t.Run("宣言に木の検査が1つも無ければ ErrNoChecks", func(t *testing.T) {
		t.Parallel()
		changeOnly := repoOf(`{"checks": [{"name": "always", "workflow": "always.yaml", "paths": [], "scope": "change", "required": true}]}`, nil)
		list, _ := listSeq(t, lineQuery, runs())
		api, _ := fakeAPI(list)
		err := runWith([]string{"line-poll", "--decl-rev", "head", "--event", "push", "--ref", "refs/heads/release/v0.2.0"}, changeOnly.reader(), ciEnv, &bytes.Buffer{}, api, newFakeClock().clock())
		require.ErrorIs(t, err, checksdecl.ErrNoChecks)
	})

	for name, args := range map[string][]string{
		"push でない":   {"line-poll", "--decl-rev", "head", "--event", "pull_request", "--ref", "refs/heads/release/v0.2.0"},
		"線の ref でない": {"line-poll", "--decl-rev", "head", "--event", "push", "--ref", "refs/heads/feature/x"},
		"ref がタグ":    {"line-poll", "--decl-rev", "head", "--event", "push", "--ref", "refs/tags/release/v0.2.0"},
	} {
		t.Run(name+"なら errEvent", func(t *testing.T) {
			t.Parallel()
			list, _ := listSeq(t, runsQuery{}, runs())
			api, _ := fakeAPI(list)
			err := runWith(args, g.reader(), ciEnv, &bytes.Buffer{}, api, newFakeClock().clock())
			require.ErrorIs(t, err, errEvent)
		})
	}
}

func Test_envRuns(t *testing.T) {
	t.Parallel()

	t.Run("GITHUB_REPOSITORY と GITHUB_TOKEN があれば作る", func(t *testing.T) {
		t.Parallel()
		a, err := envRuns(envOf(map[string]string{"GITHUB_REPOSITORY": "o/r", "GITHUB_TOKEN": "t"}))
		require.NoError(t, err)
		assert.NotNil(t, a.list)
		assert.NotNil(t, a.created)
		assert.NotNil(t, a.pull)
		assert.NotNil(t, a.jobs)
	})

	t.Run("GITHUB_GRAPHQL_URL が無ければ、GITHUB_API_URL の下の /graphql へ送る", func(t *testing.T) {
		t.Parallel()
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			assert.Equal(t, "/graphql", r.URL.Path)
			writeJSON(t, w, pullResponse("h", prTarget, []any{}))
		}))
		t.Cleanup(srv.Close)
		a, err := envRuns(envOf(map[string]string{"GITHUB_REPOSITORY": "o/r", "GITHUB_TOKEN": "t", "GITHUB_API_URL": srv.URL + "/"}))
		require.NoError(t, err)
		_, err = a.pull(context.Background(), 7)
		require.NoError(t, err)
	})

	t.Run("GITHUB_GRAPHQL_URL の API で Pull Request を読む", func(t *testing.T) {
		t.Parallel()
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			assert.Equal(t, "/g", r.URL.Path)
			writeJSON(t, w, pullResponse("h", prTarget, []any{}))
		}))
		t.Cleanup(srv.Close)
		a, err := envRuns(envOf(map[string]string{"GITHUB_REPOSITORY": "o/r", "GITHUB_TOKEN": "t", "GITHUB_GRAPHQL_URL": srv.URL + "/g"}))
		require.NoError(t, err)
		got, err := a.pull(context.Background(), 7)
		require.NoError(t, err)
		assert.Equal(t, "h", got.headSHA)
	})

	t.Run("どちらかが無ければ使い方の誤り", func(t *testing.T) {
		t.Parallel()
		_, err := envRuns(envOf(map[string]string{"GITHUB_REPOSITORY": "o/r"}))
		require.ErrorIs(t, err, errUsage)
	})

	t.Run("poll は API の値が無ければ問い合わせずに使い方の誤り", func(t *testing.T) {
		t.Parallel()
		g := repoOf(repoDecl, map[string]string{"docs/a.md": "x\n"})
		err := run([]string{"poll", "--decl-rev", "base", "--base", "base", "--head", "head", "--base-ref", "release/v0.2.0"}, g.reader(), envOf(nil), &bytes.Buffer{})
		require.ErrorIs(t, err, errUsage)
	})
}

func Test_rateLimitedError_Error(t *testing.T) {
	t.Parallel()

	t.Run("待つ長さを書く", func(t *testing.T) {
		t.Parallel()
		assert.Contains(t, rateLimitedError{retryAfter: time.Minute}.Error(), "1m0s")
	})

	t.Run("reset があればその時刻を書く", func(t *testing.T) {
		t.Parallel()
		assert.Contains(t, rateLimitedError{reset: time.Unix(0, 0)}.Error(), "1970-01-01T00:00:00Z")
	})
}

func Test_rateLimitedError_Unwrap(t *testing.T) {
	t.Parallel()

	t.Run("errRateLimited として読め、値として取り出せる", func(t *testing.T) {
		t.Parallel()
		err := error(rateLimitedError{retryAfter: time.Minute})
		require.ErrorIs(t, err, errRateLimited)
		var target rateLimitedError
		require.True(t, xerrors.As(err, &target))
		assert.Equal(t, time.Minute, target.retryAfter)
	})
}

func Test_runWith(t *testing.T) {
	t.Parallel()

	t.Run("サブコマンドが無ければ使い方の誤り", func(t *testing.T) {
		t.Parallel()
		require.ErrorIs(t, runWith(nil, gitReader{}, envOf(nil), &bytes.Buffer{}, runsAPI{}, newFakeClock().clock()), errUsage)
	})

	t.Run("--merge は poll でも受け、line-poll では使い方の誤り", func(t *testing.T) {
		t.Parallel()
		api, _ := fakeAPI(func(context.Context, runsQuery) ([]wfRun, rateInfo, error) { return nil, rateInfo{}, nil })
		err := runWith([]string{"line-poll", "--merge", "m", "--event", "push", "--ref", "refs/heads/release/v0.2.0"}, gitReader{}, ciEnv, &bytes.Buffer{}, api, newFakeClock().clock())
		require.ErrorIs(t, err, errUsage)
	})
}

func Test_planPR(t *testing.T) {
	t.Parallel()

	t.Run("判定する検査と走るべき検査を決める", func(t *testing.T) {
		t.Parallel()
		g := repoOf(repoDecl, map[string]string{"a/b.go": "package b\n"})
		o := options{declRev: "base", base: "base", head: "head", baseRef: "release/v0.2.0"}
		d, b, err := readDecls(g.reader(), "base")
		require.NoError(t, err)
		p, err := planPR(o, g.reader(), d, b)
		require.NoError(t, err)
		assert.Equal(t, []string{"always", "go"}, p.should)
		assert.Equal(t, []string{"a/b.go"}, p.files)
		assert.Equal(t, []string{"always", "go"}, p.judged.Names())
	})

	t.Run("--base・--head・--base-ref が欠ければ使い方の誤り", func(t *testing.T) {
		t.Parallel()
		_, err := planPR(options{base: "base", head: "head"}, gitReader{}, checksdecl.Decl{}, branchdecl.Branches{})
		require.ErrorIs(t, err, errUsage)
	})
}

type flakyWriter struct {
	fail int
	w    io.Writer
}

func (f *flakyWriter) Write(b []byte) (int, error) {
	if f.fail > 0 {
		f.fail--
		return 0, io.ErrClosedPipe
	}
	return f.w.Write(b)
}
