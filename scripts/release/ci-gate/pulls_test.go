package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func eventOf(number int, head, ref string, repo int64) map[string]any {
	return map[string]any{"pull_request": map[string]any{"number": number, "head": map[string]any{
		"sha": head, "ref": ref, "repo": map[string]any{"id": repo},
	}}}
}

func retargetOf(head, from string, at time.Time) map[string]any {
	e := eventOf(7, head, "feature/x", 100)
	e["pull_request"].(map[string]any)["updated_at"] = at //nolint:forcetypeassert // eventOf の作る形
	e["changes"] = map[string]any{"base": map[string]any{"ref": map[string]any{"from": from}}}
	return e
}

func eventFile(t *testing.T, event any) string {
	t.Helper()
	raw, err := json.Marshal(event)
	require.NoError(t, err)
	path := filepath.Join(t.TempDir(), "event.json")
	require.NoError(t, os.WriteFile(path, raw, 0o600))
	return path
}

var self = ownPull{number: 7, headSHA: headSHA, headRef: "feature/x", headRepo: 100, base: prTarget, gateCreated: t0}

func Test_readOwnPull(t *testing.T) {
	t.Parallel()
	want := self
	want.gateCreated = time.Time{}

	t.Run("payload の Pull Request を読む", func(t *testing.T) {
		t.Parallel()
		got, err := readOwnPull(eventFile(t, eventOf(7, headSHA, "feature/x", 100)), headSHA, prTarget)
		require.NoError(t, err)
		assert.Equal(t, want, got)
	})

	t.Run("base の変更で起動していれば、前の base と更新の時刻も読む", func(t *testing.T) {
		t.Parallel()
		got, err := readOwnPull(eventFile(t, retargetOf(headSHA, "x", t0)), headSHA, prTarget)
		require.NoError(t, err)
		assert.Equal(t, "x", got.baseFrom)
		assert.True(t, t0.Equal(got.updatedAt))
	})

	t.Run("題だけの変更なら、前の base は空", func(t *testing.T) {
		t.Parallel()
		event := eventOf(7, headSHA, "feature/x", 100)
		event["changes"] = map[string]any{"title": map[string]any{"from": "x"}}
		got, err := readOwnPull(eventFile(t, event), headSHA, prTarget)
		require.NoError(t, err)
		assert.Equal(t, want, got)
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
		"base の変更に前の base が無い":  retargetOf(headSHA, "", t0),
		"base の変更に更新の時刻が無い":     retargetOf(headSHA, "x", time.Time{}),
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

func pullResponse(head, base string, nodes any) map[string]any {
	return map[string]any{"data": map[string]any{"repository": map[string]any{"pullRequest": map[string]any{
		"headRefOid": head, "baseRefName": base, "timelineItems": map[string]any{"nodes": nodes},
	}}}}
}

func Test_ghPull(t *testing.T) {
	t.Parallel()

	read := func(t *testing.T, status int, body string) (pullState, error) {
		t.Helper()
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			assert.Equal(t, http.MethodPost, r.Method)
			assert.Equal(t, "Bearer tok", r.Header.Get("Authorization"))
			var q struct {
				Query     string         `json:"query"`
				Variables map[string]any `json:"variables"`
			}
			assert.NoError(t, json.NewDecoder(r.Body).Decode(&q))
			assert.Equal(t, map[string]any{"owner": "o", "name": "r", "number": 7.0}, q.Variables)
			for _, want := range []string{
				"repository(owner: $owner, name: $name)", "pullRequest(number: $number)", "headRefOid", "baseRefName",
				"last: 100, itemTypes: [BASE_REF_CHANGED_EVENT, AUTOMATIC_BASE_CHANGE_SUCCEEDED_EVENT]",
				"... on BaseRefChangedEvent { createdAt from: previousRefName to: currentRefName }",
				"... on AutomaticBaseChangeSucceededEvent { createdAt from: oldBase to: newBase }",
			} {
				assert.Contains(t, q.Query, want)
			}
			w.Header().Set("X-RateLimit-Reset", strconv.FormatInt(t0.Unix(), 10))
			w.WriteHeader(status)
			_, _ = w.Write([]byte(body))
		}))
		t.Cleanup(srv.Close)
		return ghPull(context.Background(), srv.Client(), srv.URL, "o/r", "tok", 7)
	}
	pull := func(head, base string, nodes any) string {
		raw, err := json.Marshal(pullResponse(head, base, nodes))
		require.NoError(t, err)
		return string(raw)
	}
	node := func(at any, from, to string) []any {
		return []any{map[string]any{"createdAt": at, "from": from, "to": to}}
	}

	t.Run("head の commit と base と、base の変更を読む", func(t *testing.T) {
		t.Parallel()
		got, err := read(t, http.StatusOK, pull("h", prTarget, node(t0, "x", prTarget)))
		require.NoError(t, err)
		require.Len(t, got.changes, 1)
		assert.True(t, t0.Equal(got.lastChange()))
		assert.Equal(t, []string{"h", prTarget, "x", prTarget}, []string{got.headSHA, got.base, got.changes[0].From, got.changes[0].To})
	})

	for name, c := range map[string]struct {
		status int
		body   string
	}{
		"headRefOid が無い":    {http.StatusOK, pull("", prTarget, []any{})},
		"baseRefName が無い":   {http.StatusOK, pull("h", "", []any{})},
		"timelineItems が無い": {http.StatusOK, pull("h", prTarget, nil)},
		"変更の時刻が無い":          {http.StatusOK, pull("h", prTarget, node(nil, "x", "y"))},
		"変更の前の base が無い":    {http.StatusOK, pull("h", prTarget, node(t0, "", "y"))},
		"変更の後の base が無い":    {http.StatusOK, pull("h", prTarget, node(t0, "x", ""))},
		"Pull Request が無い":  {http.StatusOK, `{"data": {"repository": {"pullRequest": null}}}`},
		"null":              {http.StatusOK, `null`},
		"JSON でない":          {http.StatusOK, `{`},
		"404":               {http.StatusNotFound, `{}`},
	} {
		t.Run(name+"なら errRunsAPI で、読み直さない", func(t *testing.T) {
			t.Parallel()
			_, err := read(t, c.status, c.body)
			require.ErrorIs(t, err, errRunsAPI)
			require.NotErrorIs(t, err, errTransient)
		})
	}

	t.Run("errors を返したら、値が在っても一時的な失敗", func(t *testing.T) {
		t.Parallel()
		_, err := read(t, http.StatusOK, `{"errors": [{"type": "FORBIDDEN", "message": "m"}],`+pull("h", prTarget, []any{})[1:])
		require.ErrorIs(t, err, errRunsAPI)
		require.ErrorIs(t, err, errTransient)
		require.ErrorContains(t, err, "FORBIDDEN m")
	})

	for name, errs := range map[string]string{
		"先頭": `[{"type": "RATE_LIMITED"}, {"type": "INTERNAL"}]`,
		"末尾": `[{"type": "INTERNAL"}, {"type": "RATE_LIMITED"}]`,
	} {
		t.Run("errors の"+name+"が RATE_LIMITED なら reset まで、無ければ1分待つ", func(t *testing.T) {
			t.Parallel()
			_, err := read(t, http.StatusOK, `{"errors": `+errs+`}`)
			var limited rateLimitedError
			require.ErrorAs(t, err, &limited)
			assert.True(t, t0.Equal(limited.reset))
			assert.Equal(t, time.Minute, limited.retryAfter)
		})
	}

	t.Run("複数の変更をすべて読む", func(t *testing.T) {
		t.Parallel()
		got, err := read(t, http.StatusOK, pull("h", prTarget, append(node(t0, prTarget, "x"), node(t0.Add(time.Minute), "x", prTarget)...)))
		require.NoError(t, err)
		require.Len(t, got.changes, 2)
		assert.True(t, t0.Add(time.Minute).Equal(got.lastChange()))
	})

	t.Run("2件目の変更の値が欠けていても errRunsAPI", func(t *testing.T) {
		t.Parallel()
		_, err := read(t, http.StatusOK, pull("h", prTarget, append(node(t0, prTarget, "x"), node(t0, "x", "")...)))
		require.ErrorIs(t, err, errRunsAPI)
	})
}

func Test_pullState_lastChange(t *testing.T) {
	t.Parallel()

	t.Run("変わったことが無ければ零", func(t *testing.T) {
		t.Parallel()
		assert.Zero(t, pullState{}.lastChange())
	})
	t.Run("並びによらず最も新しい時刻", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, t0, pullState{changes: []baseChange{{At: t0.Add(-time.Hour)}, {At: t0}, {At: t0.Add(-time.Minute)}}}.lastChange())
	})
}

func Test_ownPull_recorded(t *testing.T) {
	t.Parallel()
	own := self
	own.baseFrom, own.updatedAt = "x", t0

	for name, c := range map[string]struct {
		own     ownPull
		changes []baseChange
		want    bool
	}{
		"base の変更で起動していなければ待たない": {self, nil, true},
		"履歴が空なら待つ":               {own, nil, false},
		"同じ変更が在る":                {own, []baseChange{{At: t0, From: "x", To: prTarget}}, true},
		"更新のちょうど1分前の同じ変更":        {own, []baseChange{{At: t0.Add(-time.Minute), From: "x", To: prTarget}}, true},
		"更新の1分より前の同じ変更は、前の回のもの":  {own, []baseChange{{At: t0.Add(-time.Minute - time.Second), From: "x", To: prTarget}}, false},
		"前の base が違う":            {own, []baseChange{{At: t0, From: "y", To: prTarget}}, false},
		"後の base が違う":            {own, []baseChange{{At: t0, From: "x", To: "y"}}, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, c.want, c.own.recorded(pullState{changes: c.changes}))
		})
	}
}

func Test_settledPull(t *testing.T) {
	t.Parallel()
	own := self
	own.baseFrom, own.updatedAt = "x", t0
	w := window{start: t0, deadline: t0.Add(pollTimeout)}

	settle := func(visible time.Duration) (pullState, *fakeClock, error) {
		fc := newFakeClock()
		read := func(context.Context, int) (pullState, error) {
			if fc.t.Before(t0.Add(visible)) {
				return pullState{headSHA: headSHA}, nil
			}
			return pullState{headSHA: headSHA, changes: []baseChange{{At: t0, From: "x", To: prTarget}}}, nil
		}
		s, err := settledPull(context.Background(), fc.clock(), read, own, w, io.Discard)
		return s, fc, err
	}

	t.Run("20秒おきに読み、変更が出た履歴を返す", func(t *testing.T) {
		t.Parallel()
		s, fc, err := settle(30 * time.Second)
		require.NoError(t, err)
		assert.Equal(t, t0, s.lastChange())
		assert.Equal(t, []time.Duration{pollInterval, pollInterval}, fc.slept)
	})
	t.Run("起動からちょうど5分で出れば返す", func(t *testing.T) {
		t.Parallel()
		s, _, err := settle(notStarted)
		require.NoError(t, err)
		assert.Equal(t, t0, s.lastChange())
	})
	t.Run("起動から5分で出ていなければ errBaseChange", func(t *testing.T) {
		t.Parallel()
		_, fc, err := settle(notStarted + time.Second)
		require.ErrorIs(t, err, errBaseChange)
		assert.Equal(t, t0.Add(notStarted), fc.t)
	})
	t.Run("読めなければその誤り", func(t *testing.T) {
		t.Parallel()
		_, err := settledPull(context.Background(), newFakeClock().clock(), func(context.Context, int) (pullState, error) { return pullState{}, errRunsAPI }, own, w, io.Discard)
		require.ErrorIs(t, err, errRunsAPI)
	})
	t.Run("待ちが取り消されればその誤り", func(t *testing.T) {
		t.Parallel()
		c := newFakeClock().clock()
		c.sleep = func(context.Context, time.Duration) error { return context.Canceled }
		_, err := settledPull(context.Background(), c, func(context.Context, int) (pullState, error) { return pullState{}, nil }, own, w, io.Discard)
		require.ErrorIs(t, err, context.Canceled)
	})
}

func Test_ownPull_unchanged(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		state pullState
		want  error
	}{
		"head も base も最後の変更も同じ": {pullState{headSHA: headSHA, base: prTarget, changes: []baseChange{{At: t0.Add(-time.Hour)}}}, nil},
		"head が違う": {pullState{headSHA: "x", base: prTarget}, errPullMoved},
		"base が違う": {pullState{headSHA: headSHA, base: "x"}, errPullMoved},
		"base の変更が run を選ぶのに使った変更と同じ":          {pullState{headSHA: headSHA, base: prTarget, changes: []baseChange{{At: t0.Add(-time.Hour)}}}, nil},
		"base の変更が gate の作成より前でも、選ぶのに使った変更より後": {pullState{headSHA: headSHA, base: prTarget, changes: []baseChange{{At: t0.Add(-time.Second)}}}, errPullMoved},
		"base の変更が gate の作成より後（戻した）":           {pullState{headSHA: headSHA, base: prTarget, changes: []baseChange{{At: t0.Add(time.Second)}}}, errPullMoved},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			require.ErrorIs(t, self.unchanged(c.state, t0.Add(-time.Hour)), c.want)
		})
	}

	t.Run("選ぶのに使った変更が履歴から消えていれば errPullMoved", func(t *testing.T) {
		t.Parallel()
		require.ErrorIs(t, self.unchanged(pullState{headSHA: headSHA, base: prTarget}, t0.Add(-time.Second)), errPullMoved)
	})
	t.Run("gate の作成と同じ時刻の変更は、選ぶのに使っていれば起動の契機とみなす", func(t *testing.T) {
		t.Parallel()
		require.NoError(t, self.unchanged(pullState{headSHA: headSHA, base: prTarget, changes: []baseChange{{At: t0}}}, t0))
	})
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
		got, rate, err := ownRuns(list, self, time.Time{})(context.Background(), prQuery)
		require.NoError(t, err)
		assert.Equal(t, []wfRun{done(1, wfA, "success")}, got)
		assert.Equal(t, 900, rate.remaining)
	})

	t.Run("最後の base の変更より後に作られた run だけを返す", func(t *testing.T) {
		t.Parallel()
		after := createdAt(done(3, wfA, "success"), time.Second)
		list, _ := listSeq(t, prQuery, runs(createdAt(done(1, wfA, "success"), -time.Second), done(2, wfA, "success"), after))
		got, _, err := ownRuns(list, self, t0)(context.Background(), prQuery)
		require.NoError(t, err)
		assert.Equal(t, []wfRun{after}, got)
	})

	t.Run("一覧の誤りはそのまま返す", func(t *testing.T) {
		t.Parallel()
		list, _ := listSeq(t, prQuery, fails(errRunsChanged))
		_, _, err := ownRuns(list, self, time.Time{})(context.Background(), prQuery)
		require.ErrorIs(t, err, errRunsChanged)
	})
}

func Test_readPull(t *testing.T) {
	t.Parallel()
	w := window{start: t0, deadline: t0.Add(pollTimeout)}

	t.Run("自分の番号で読み、rate limit で拒まれたら待って読み直す", func(t *testing.T) {
		t.Parallel()
		fc := newFakeClock()
		n := 0
		got, err := readPull(context.Background(), fc.clock(), func(_ context.Context, number int) (pullState, error) {
			assert.Equal(t, 7, number)
			if n++; n == 1 {
				return pullState{}, rateLimitedError{retryAfter: 30 * time.Second}
			}
			return pullState{headSHA: headSHA}, nil
		}, self, w, io.Discard)
		require.NoError(t, err)
		assert.Equal(t, headSHA, got.headSHA)
		assert.Equal(t, []time.Duration{30 * time.Second}, fc.slept)
	})

	t.Run("読めなければその誤り", func(t *testing.T) {
		t.Parallel()
		_, err := readPull(context.Background(), newFakeClock().clock(), func(context.Context, int) (pullState, error) { return pullState{}, errRunsAPI }, self, w, io.Discard)
		require.ErrorIs(t, err, errRunsAPI)
	})
}

func Test_pollOwn(t *testing.T) {
	t.Parallel()
	w := window{start: t0, deadline: t0.Add(pollTimeout)}
	exps := []expectation{exp("a", wfA, true, true)}

	poll := func(t *testing.T, first, second []baseChange, rs ...wfRun) ([]row, error) {
		t.Helper()
		list, _ := listSeq(t, prQuery, runs(rs...))
		api, _ := fakeAPI(list)
		n := 0
		api.pull = func(context.Context, int) (pullState, error) {
			if n++; n == 1 {
				return pullState{headSHA: headSHA, base: prTarget, changes: first}, nil
			}
			return pullState{headSHA: headSHA, base: prTarget, changes: second}, nil
		}
		return pollOwn(context.Background(), api, self, newFakeClock().clock(), exps, w, io.Discard)
	}
	before := []baseChange{{At: t0.Add(-time.Minute), From: "x", To: prTarget}}

	t.Run("最後の base の変更より後の run が success なら合格", func(t *testing.T) {
		t.Parallel()
		rows, err := poll(t, before, before, done(1, wfA, "success"))
		require.NoError(t, err)
		assert.Len(t, rows, 1)
	})
	t.Run("最後の base の変更より前の run だけなら、起動していない", func(t *testing.T) {
		t.Parallel()
		_, err := poll(t, before, before, createdAt(done(1, wfA, "success"), -time.Hour))
		require.ErrorIs(t, err, errNotStarted)
	})
	t.Run("gate の作成より前の変更が、合格の直前に初めて履歴に出れば errPullMoved", func(t *testing.T) {
		t.Parallel()
		_, err := poll(t, nil, before, createdAt(done(1, wfA, "success"), -time.Hour))
		require.ErrorIs(t, err, errPullMoved)
	})
	t.Run("gate の作成の後、最初の読み取りの前に base が変わって戻っていれば errPullMoved", func(t *testing.T) {
		t.Parallel()
		list, _ := listSeq(t, prQuery, runs(done(1, wfA, "success")))
		api, _ := fakeAPI(list)
		api.pull = func(context.Context, int) (pullState, error) {
			return pullState{headSHA: headSHA, base: prTarget, changes: []baseChange{{At: t0.Add(-time.Second), From: "x", To: prTarget}}}, nil
		}
		own := self
		own.gateCreated = t0.Add(-time.Minute)
		_, err := pollOwn(context.Background(), api, own, newFakeClock().clock(), exps, w, io.Discard)
		require.ErrorIs(t, err, errPullMoved)
	})
	t.Run("問い合わせの間に base が変わって戻れば、表と errPullMoved を返す", func(t *testing.T) {
		t.Parallel()
		rows, err := poll(t, nil, []baseChange{{At: t0.Add(time.Second), From: "x", To: prTarget}}, done(1, wfA, "success"))
		require.ErrorIs(t, err, errPullMoved)
		assert.Len(t, rows, 1)
	})
}
