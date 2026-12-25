package main

import (
	"bytes"
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func Test_ghJobs(t *testing.T) {
	t.Parallel()

	t.Run("求めた試行の job と総数を読む", func(t *testing.T) {
		t.Parallel()
		srv := runsServer(t, nil, func(w http.ResponseWriter, r *http.Request) {
			assert.Equal(t, "/5/attempts/2/jobs", r.URL.Path)
			_, _ = w.Write([]byte(`{"total_count": 3, "jobs": [{"name": "j", "conclusion": "failure", "steps": [{"name": "s", "conclusion": null}]}]}`))
		})
		jobs, total, err := ghJobs(context.Background(), srv.Client(), srv.URL, "tok", 5, 2)
		require.NoError(t, err)
		assert.Equal(t, 3, total)
		assert.Equal(t, []runJob{{Name: "j", Conclusion: "failure", Steps: []jobStep{{Name: "s"}}}}, jobs)
	})

	for name, h := range map[string]http.HandlerFunc{
		"404":             func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNotFound) },
		"total_count が無い": func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(`{"jobs": []}`)) },
		"jobs が無い":        func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(`{"total_count": 0}`)) },
		"総数が件数より少ない": func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(`{"total_count": 0, "jobs": [{"name": "j"}]}`))
		},
		"本文が JSON でない": func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(`{`)) },
	} {
		t.Run(name+"なら errRunsAPI", func(t *testing.T) {
			t.Parallel()
			srv := runsServer(t, nil, h)
			_, _, err := ghJobs(context.Background(), srv.Client(), srv.URL, "tok", 5, 2)
			require.ErrorIs(t, err, errRunsAPI)
		})
	}
}

func Test_addFailedJobs(t *testing.T) {
	t.Parallel()

	t.Run("合否に数える、run が失敗した行だけを、run ごとに1度読む", func(t *testing.T) {
		t.Parallel()
		var ids [][2]int64
		list := func(_ context.Context, id int64, attempt int) ([]runJob, int, error) {
			ids = append(ids, [2]int64{id, int64(attempt)})
			return []runJob{{Name: "j", Conclusion: "failure"}}, 1, nil
		}
		rows := []row{
			{Required: true, State: stateFailed, RunID: 1, Attempt: 3},
			{Required: true, State: stateFailed, RunID: 1, Attempt: 3},
			{Required: true, State: stateOK, RunID: 2},
			{State: stateFailed, RunID: 3},
			{Required: true, State: stateFailed},
			{Required: true, State: stateAmbiguous, RunID: 4},
		}
		addFailedJobs(context.Background(), list, rows, &bytes.Buffer{})
		assert.Equal(t, [][2]int64{{1, 3}}, ids)
		for i, r := range rows {
			if i < 2 {
				assert.Equal(t, []string{"j（failure）"}, r.Failed)
				continue
			}
			assert.Empty(t, r.Failed)
		}
	})

	t.Run("読めなければ、その旨を行に書いて状態を変えず、残りを読まない", func(t *testing.T) {
		t.Parallel()
		n := 0
		list := func(context.Context, int64, int) ([]runJob, int, error) {
			n++
			return nil, 0, errRunsAPI
		}
		rows := []row{{Required: true, State: stateFailed, RunID: 1}, {Required: true, State: stateFailed, RunID: 2}}
		var out bytes.Buffer
		addFailedJobs(context.Background(), list, rows, &out)
		assert.Equal(t, 1, n)
		assert.Equal(t, stateFailed, rows[0].State)
		assert.Contains(t, rows[0].Failed[0], "読めませんでした")
		assert.Contains(t, out.String(), errRunsAPI.Error())
	})
}

func Test_failedJobs(t *testing.T) {
	t.Parallel()

	t.Run("失敗した job と step だけを並べる", func(t *testing.T) {
		t.Parallel()
		got := failedJobs([]runJob{
			{Name: "ok", Conclusion: "success", Steps: []jobStep{{Name: "x", Conclusion: "failure"}}},
			{Name: "bad", Conclusion: "failure", Steps: []jobStep{{Name: "a", Conclusion: "success"}, {Name: "b", Conclusion: "failure"}, {Name: "c", Conclusion: "cancelled"}, {Name: "d", Conclusion: "skipped"}}},
			{Name: "slow", Conclusion: "timed_out"},
		}, 3)
		assert.Equal(t, []string{"bad（failure）: b（failure）、c（cancelled）", `slow（timed\_out）`}, got)
	})

	t.Run("読んでいない job が在れば件数を添える", func(t *testing.T) {
		t.Parallel()
		got := failedJobs([]runJob{{Name: "ok", Conclusion: "success"}}, 3)
		require.Len(t, got, 1)
		assert.Contains(t, got[0], "2 件")
	})
}

func Test_unsuccessful(t *testing.T) {
	t.Parallel()

	t.Run("成功・skip・neutral・完了していない、のほかは失敗", func(t *testing.T) {
		t.Parallel()
		for _, c := range []string{"", "success", "skipped", "neutral"} {
			assert.False(t, unsuccessful(c), c)
		}
		for _, c := range []string{"failure", "cancelled", "timed_out", "action_required", "startup_failure", "unknown"} {
			assert.True(t, unsuccessful(c), c)
		}
	})
}

func Test_plainText(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct{ in, want string }{
		"日本語と英数字はそのまま":    {"検査 go1", "検査 go1"},
		"改行を空白にする":        {"a\n## b\r", `a \#\# b `},
		"リンクと表の区切りを崩す":    {"[x](y)|", `\[x\]\(y\)\|`},
		"HTML と強調と逆斜線を崩す": {"<b>`*_\\", "\\<b\\>\\`\\*\\_\\\\"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, c.want, plainText(c.in))
		})
	}
}

func Test_writeFailedJobs(t *testing.T) {
	t.Parallel()

	t.Run("同じ run の検査を1つの項目にまとめ、一覧の無い行を書かない", func(t *testing.T) {
		t.Parallel()
		var b strings.Builder
		writeFailedJobs(&b, []row{
			{Name: "a", RunID: 1, Failed: []string{"x", "y"}},
			{Name: "ok", RunID: 2},
			{Name: "b", RunID: 1, Failed: []string{"x", "y"}},
			{Name: "c", RunID: 3, Failed: []string{"z"}},
		})
		assert.Equal(t, "\n- a, b\n  - x\n  - y\n\n- c\n  - z\n", b.String())
	})
}
