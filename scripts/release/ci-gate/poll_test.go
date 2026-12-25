package main

import (
	"bytes"
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"scripts/lib/branchdecl"
	"scripts/lib/checksdecl"
	"scripts/lib/xerrors"
)

// fakeClock は、sleep で now を進め、待った長さを覚える時計。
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

func newFakeClock() *fakeClock { return &fakeClock{t: time.Unix(1_000_000, 0)} }

const (
	headSHA = "h"
	wfA     = ".github/workflows/a.yaml"
	wfB     = ".github/workflows/b.yaml"
)

func done(id int64, path, conclusion string) wfRun {
	return wfRun{ID: id, Path: path, Event: "pull_request", HeadSHA: headSHA, RunAttempt: 1, Status: "completed", Conclusion: conclusion}
}

func running(id int64, path string) wfRun {
	return wfRun{ID: id, Path: path, Event: "pull_request", HeadSHA: headSHA, RunAttempt: 1, Status: "in_progress"}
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
}

func Test_latestRuns(t *testing.T) {
	t.Parallel()

	t.Run("event と head の SHA が同じ run を、workflow のファイルごとに最も新しい1つにする", func(t *testing.T) {
		t.Parallel()
		other := done(9, wfA, "failure")
		other.HeadSHA = "x"
		push := done(8, wfA, "failure")
		push.Event = "push"
		got := latestRuns([]wfRun{done(2, wfA, "failure"), done(5, wfA, "success"), done(3, wfA, "cancelled"), other, push, done(1, wfB, "success")}, "pull_request", headSHA)
		assert.Equal(t, map[string]wfRun{wfA: done(5, wfA, "success"), wfB: done(1, wfB, "success")}, got)
	})
}

func Test_evaluate(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		exps    []expectation
		runs    []wfRun
		elapsed time.Duration
		want    pollVerdict
		err     error
	}{
		"走るべき検査がすべて success なら合格":         {[]expectation{exp("a", wfA, true, true)}, []wfRun{done(1, wfA, "success")}, time.Minute, pollPass, nil},
		"走るべき検査が完了していなければ待つ":              {[]expectation{exp("a", wfA, true, true)}, []wfRun{running(1, wfA)}, time.Hour, pollPending, nil},
		"run が無くても4分59秒なら待つ":              {[]expectation{exp("a", wfA, true, true)}, nil, notStarted - time.Second, pollPending, nil},
		"run が5分作られなければ起動していない":           {[]expectation{exp("a", wfA, true, true)}, nil, notStarted, pollFail, errNotStarted},
		"走るべき検査の結論が failure なら失敗":         {[]expectation{exp("a", wfA, true, true)}, []wfRun{done(1, wfA, "failure")}, time.Minute, pollFail, errFailed},
		"走るべき検査の結論が cancelled なら失敗":       {[]expectation{exp("a", wfA, true, true)}, []wfRun{done(1, wfA, "cancelled")}, time.Minute, pollFail, errFailed},
		"走るべき検査の結論が skipped なら失敗":         {[]expectation{exp("a", wfA, true, true)}, []wfRun{done(1, wfA, "skipped")}, time.Minute, pollFail, errFailed},
		"走るべきでない検査の failure は失敗":          {[]expectation{exp("a", wfA, true, true), exp("b", wfB, true, false)}, []wfRun{done(1, wfA, "success"), done(2, wfB, "failure")}, time.Minute, pollFail, errFailed},
		"走るべきでない検査の run が無くても合格":          {[]expectation{exp("a", wfA, true, true), exp("b", wfB, true, false)}, []wfRun{done(1, wfA, "success")}, time.Hour, pollPass, nil},
		"合否に数えない検査は失敗しても待たずに合格":           {[]expectation{exp("a", wfA, true, true), exp("b", wfB, false, true)}, []wfRun{done(1, wfA, "success"), done(2, wfB, "failure")}, time.Minute, pollPass, nil},
		"合否に数えない検査の run が無くても起動していないとしない": {[]expectation{exp("a", wfA, true, true), exp("b", wfB, false, true)}, []wfRun{done(1, wfA, "success")}, time.Hour, pollPass, nil},
		"合否に数える検査が無ければ ErrNoChecks":       {[]expectation{exp("b", wfB, false, true)}, nil, time.Minute, pollFail, checksdecl.ErrNoChecks},
		"失敗と起動していないが両方あれば起動していないを先に返す":    {[]expectation{exp("a", wfA, true, true), exp("b", wfB, true, true)}, []wfRun{done(1, wfA, "failure")}, notStarted, pollFail, errNotStarted},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, got, err := evaluate(c.exps, latestRuns(c.runs, "pull_request", headSHA), c.elapsed)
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
		_, _, err := evaluate([]expectation{exp("lost", wfA, true, true)}, nil, notStarted)
		require.ErrorIs(t, err, errNotStarted)
		assert.Contains(t, err.Error(), "lost")
		_, _, err = evaluate([]expectation{exp("bad", wfA, true, true)}, latestRuns([]wfRun{done(1, wfA, "failure")}, "pull_request", headSHA), time.Minute)
		assert.Contains(t, err.Error(), "bad")
	})

	t.Run("表の行に結果と試行を書く", func(t *testing.T) {
		t.Parallel()
		retried := done(1, wfA, "success")
		retried.RunAttempt = 2
		rows, _, err := evaluate([]expectation{exp("a", wfA, true, true), exp("b", wfB, true, true)}, latestRuns([]wfRun{retried}, "pull_request", headSHA), time.Minute)
		require.NoError(t, err)
		assert.Equal(t, []row{
			{Name: "a", Required: true, Should: true, Result: "success（試行 2）", OK: true},
			{Name: "b", Required: true, Should: true, Result: "未着"},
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

// listSeq は、呼ばれるたびに次の応答を返す runsLister。最後の応答を繰り返す。
func listSeq(t *testing.T, resp ...func() ([]wfRun, rateInfo, error)) (runsLister, *int) {
	t.Helper()
	n := 0
	return func(_ context.Context, sha, event string) ([]wfRun, rateInfo, error) {
		assert.Equal(t, headSHA, sha)
		assert.Equal(t, "pull_request", event)
		i := min(n, len(resp)-1)
		n++
		return resp[i]()
	}, &n
}

func runs(rs ...wfRun) func() ([]wfRun, rateInfo, error) {
	return func() ([]wfRun, rateInfo, error) { return rs, rateInfo{remaining: 900}, nil }
}

func Test_pollRuns(t *testing.T) {
	t.Parallel()
	exps := []expectation{exp("a", wfA, true, true)}

	t.Run("20秒ごとに問い合わせ、全部 success になったら合格を返す", func(t *testing.T) {
		t.Parallel()
		fc := newFakeClock()
		list, n := listSeq(t, runs(running(1, wfA)), runs(done(1, wfA, "success")))
		rows, err := pollRuns(context.Background(), list, fc.clock(), exps, headSHA, "pull_request")
		require.NoError(t, err)
		assert.Equal(t, 2, *n)
		assert.Equal(t, []time.Duration{pollInterval, pollInterval}, fc.slept)
		assert.True(t, rows[0].OK)
	})

	t.Run("60分で決まらなければ、待っている検査を名指して errTimeout", func(t *testing.T) {
		t.Parallel()
		fc := newFakeClock()
		list, n := listSeq(t, runs(running(1, wfA)))
		_, err := pollRuns(context.Background(), list, fc.clock(), exps, headSHA, "pull_request")
		require.ErrorIs(t, err, errTimeout)
		assert.Contains(t, err.Error(), "a")
		assert.Equal(t, int(pollTimeout/pollInterval), *n)
	})

	t.Run("rate limit の残りが閾値を切ったら reset まで待つ", func(t *testing.T) {
		t.Parallel()
		fc := newFakeClock()
		reset := fc.t.Add(pollInterval + 10*time.Minute)
		low := func() ([]wfRun, rateInfo, error) {
			return []wfRun{running(1, wfA)}, rateInfo{remaining: rateFloor - 1, reset: reset}, nil
		}
		list, _ := listSeq(t, low, runs(done(1, wfA, "success")))
		_, err := pollRuns(context.Background(), list, fc.clock(), exps, headSHA, "pull_request")
		require.NoError(t, err)
		assert.Equal(t, []time.Duration{pollInterval, 10 * time.Minute, pollInterval}, fc.slept)
	})

	t.Run("rate limit で拒まれたら Retry-After だけ待って問い合わせ直す", func(t *testing.T) {
		t.Parallel()
		fc := newFakeClock()
		limited := func() ([]wfRun, rateInfo, error) {
			return nil, rateInfo{}, rateLimitedError{retryAfter: 3 * time.Minute}
		}
		list, n := listSeq(t, limited, runs(done(1, wfA, "success")))
		_, err := pollRuns(context.Background(), list, fc.clock(), exps, headSHA, "pull_request")
		require.NoError(t, err)
		assert.Equal(t, 2, *n)
		assert.Equal(t, []time.Duration{pollInterval, 3 * time.Minute, pollInterval}, fc.slept)
	})

	t.Run("rate limit の待ちは時間切れを越えない", func(t *testing.T) {
		t.Parallel()
		fc := newFakeClock()
		limited := func() ([]wfRun, rateInfo, error) {
			return nil, rateInfo{}, rateLimitedError{retryAfter: 2 * pollTimeout}
		}
		list, _ := listSeq(t, limited, runs(running(1, wfA)))
		_, err := pollRuns(context.Background(), list, fc.clock(), exps, headSHA, "pull_request")
		require.ErrorIs(t, err, errTimeout)
		assert.Equal(t, pollTimeout-pollInterval, fc.slept[1])
	})

	t.Run("API の誤りはそのまま返す", func(t *testing.T) {
		t.Parallel()
		fc := newFakeClock()
		list, _ := listSeq(t, func() ([]wfRun, rateInfo, error) { return nil, rateInfo{}, errRunsAPI })
		_, err := pollRuns(context.Background(), list, fc.clock(), exps, headSHA, "pull_request")
		require.ErrorIs(t, err, errRunsAPI)
	})

	t.Run("待ちが取り消されたら誤りを返す", func(t *testing.T) {
		t.Parallel()
		c := clock{now: time.Now, sleep: func(context.Context, time.Duration) error { return context.Canceled }}
		list, n := listSeq(t, runs())
		_, err := pollRuns(context.Background(), list, c, exps, headSHA, "pull_request")
		require.ErrorIs(t, err, context.Canceled)
		assert.Equal(t, 0, *n)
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

	t.Run("合否に数える走るべき検査で、合格していないものだけを返す", func(t *testing.T) {
		t.Parallel()
		got := waiting([]row{{Name: "a", Required: true, Should: true}, {Name: "b", Required: true, Should: true, OK: true}, {Name: "c", Should: true}, {Name: "d", Required: true}})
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

func Test_runPoll(t *testing.T) {
	t.Parallel()

	t.Run("changes と同じ規則で走るべき検査を決め、その run が success なら合格し、表を書く", func(t *testing.T) {
		t.Parallel()
		g := repoOf(repoDecl, map[string]string{"docs/a.md": "x\n"})
		list := func(_ context.Context, sha, event string) ([]wfRun, rateInfo, error) {
			assert.Equal(t, "head", sha)
			r := wfRun{ID: 1, Path: ".github/workflows/always.yaml", Event: event, HeadSHA: sha, RunAttempt: 1, Status: "completed", Conclusion: "success"}
			return []wfRun{r}, rateInfo{remaining: 900}, nil
		}
		var out bytes.Buffer
		err := runWith([]string{"poll", "--decl-rev", "base", "--base", "base", "--head", "head", "--base-ref", "release/v0.2.0"}, g.reader(), envOf(nil), &out, list, newFakeClock().clock())
		require.NoError(t, err)
		assert.Contains(t, out.String(), "| always | はい | はい | success（試行 1） | ✅ |")
		assert.Contains(t, out.String(), "| go | はい | いいえ | run なし | ✅ |")
	})

	t.Run("走るべき検査が起動しなければ errNotStarted", func(t *testing.T) {
		t.Parallel()
		g := repoOf(repoDecl, map[string]string{"docs/a.md": "x\n"})
		list := func(context.Context, string, string) ([]wfRun, rateInfo, error) {
			return nil, rateInfo{remaining: 900}, nil
		}
		err := runWith([]string{"poll", "--decl-rev", "base", "--base", "base", "--head", "head", "--base-ref", "release/v0.2.0"}, g.reader(), envOf(nil), &bytes.Buffer{}, list, newFakeClock().clock())
		require.ErrorIs(t, err, errNotStarted)
	})

	t.Run("集合を決められなければ問い合わせない", func(t *testing.T) {
		t.Parallel()
		g := repoOf(repoDecl, map[string]string{"docs/a.md": "x\n"})
		called := false
		list := func(context.Context, string, string) ([]wfRun, rateInfo, error) {
			called = true
			return nil, rateInfo{}, nil
		}
		err := runWith([]string{"poll", "--decl-rev", "base", "--base", "base", "--head", "head"}, g.reader(), envOf(nil), &bytes.Buffer{}, list, newFakeClock().clock())
		require.ErrorIs(t, err, errUsage)
		assert.False(t, called)
	})
}

func Test_runLinePoll(t *testing.T) {
	t.Parallel()
	g := repoOf(repoDecl, nil)

	t.Run("線への push で、木の検査の push の run が success なら合格する", func(t *testing.T) {
		t.Parallel()
		list := func(_ context.Context, sha, event string) ([]wfRun, rateInfo, error) {
			assert.Equal(t, "head", sha)
			assert.Equal(t, "push", event)
			return []wfRun{{ID: 1, Path: ".github/workflows/go.yaml", Event: "push", HeadSHA: "head", RunAttempt: 1, Status: "completed", Conclusion: "success"}}, rateInfo{remaining: 900}, nil
		}
		var out bytes.Buffer
		err := runWith([]string{"line-poll", "--decl-rev", "head", "--event", "push", "--ref", "refs/heads/release/v0.2.0"}, g.reader(), envOf(nil), &out, list, newFakeClock().clock())
		require.NoError(t, err)
		assert.Contains(t, out.String(), "## line-gate")
		assert.NotContains(t, out.String(), "| always |")
	})

	for name, args := range map[string][]string{
		"push でない":   {"line-poll", "--decl-rev", "head", "--event", "pull_request", "--ref", "refs/heads/release/v0.2.0"},
		"線の ref でない": {"line-poll", "--decl-rev", "head", "--event", "push", "--ref", "refs/heads/feature/x"},
	} {
		t.Run(name+"なら errEvent", func(t *testing.T) {
			t.Parallel()
			list := func(context.Context, string, string) ([]wfRun, rateInfo, error) { return nil, rateInfo{}, nil }
			err := runWith(args, g.reader(), envOf(nil), &bytes.Buffer{}, list, newFakeClock().clock())
			require.ErrorIs(t, err, errEvent)
		})
	}
}

func Test_envRuns(t *testing.T) {
	t.Parallel()

	t.Run("GITHUB_REPOSITORY と GITHUB_TOKEN があれば作る", func(t *testing.T) {
		t.Parallel()
		l, err := envRuns(envOf(map[string]string{"GITHUB_REPOSITORY": "o/r", "GITHUB_TOKEN": "t"}))
		require.NoError(t, err)
		assert.NotNil(t, l)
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
		require.ErrorIs(t, runWith(nil, gitReader{}, envOf(nil), &bytes.Buffer{}, nil, newFakeClock().clock()), errUsage)
	})

	t.Run("--merge は poll でも受け、line-poll では使い方の誤り", func(t *testing.T) {
		t.Parallel()
		list := func(context.Context, string, string) ([]wfRun, rateInfo, error) { return nil, rateInfo{}, nil }
		err := runWith([]string{"line-poll", "--merge", "m", "--event", "push", "--ref", "refs/heads/release/v0.2.0"}, gitReader{}, envOf(nil), &bytes.Buffer{}, list, newFakeClock().clock())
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
		assert.Empty(t, p.removed)
	})

	t.Run("--base・--head・--base-ref が欠ければ使い方の誤り", func(t *testing.T) {
		t.Parallel()
		_, err := planPR(options{base: "base", head: "head"}, gitReader{}, checksdecl.Decl{}, branchdecl.Branches{})
		require.ErrorIs(t, err, errUsage)
	})
}
