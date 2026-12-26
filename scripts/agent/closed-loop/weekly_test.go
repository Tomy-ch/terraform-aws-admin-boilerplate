package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"scripts/lib/closedloop"
)

var weeklyConfig = closedloop.Config{Rules: []closedloop.Rule{
	{Signal: "toolFailures", Min: 1, Label: "feedback/tooling"},
	{Signal: "interrupts", Min: 1, Label: "feedback/ai-misread"},
}}

// issueJSON の created と closed は t0 からの日数。closed が負なら開いていて、そうでなければ完了で閉じている。
func issueJSON(n, created, closed int, labels ...string) map[string]any {
	ls := make([]map[string]string, len(labels))
	for i, l := range labels {
		ls[i] = map[string]string{"name": l}
	}
	m := map[string]any{"number": n, "state": "OPEN", "createdAt": t0.AddDate(0, 0, created).Format(time.RFC3339), "labels": ls, "closedAt": nil, "stateReason": ""}
	if closed >= 0 {
		m["state"] = "CLOSED"
		m["stateReason"] = "COMPLETED"
		m["closedAt"] = t0.AddDate(0, 0, closed).Format(time.RFC3339)
	}
	return m
}

// fortnight は、再発を測る間（決定1）。対象の定数を使うと、それが変わっても気づけない。
const fortnight = 14 * 24 * time.Hour

// until は、at に終わる期間です。初日を t0 の100日前に置くので、どの Issue も期間に作られたものになる。
func until(at time.Time) period { return period{from: t0.AddDate(0, 0, -100), to: at} }

func closedAs(reason string, issue map[string]any) map[string]any {
	issue["stateReason"] = reason
	return issue
}

func listOf(t *testing.T, items ...map[string]any) string {
	t.Helper()
	data, err := json.Marshal(items)
	require.NoError(t, err)
	return string(data)
}

func parseIssues(t *testing.T, items ...map[string]any) []feedbackIssue {
	t.Helper()
	var is []feedbackIssue
	require.NoError(t, json.Unmarshal([]byte(listOf(t, items...)), &is))
	return is
}

func Test_weekly(t *testing.T) {
	t.Parallel()
	t.Run("origin の feedback の Issue を読むだけで、書き換えない", func(t *testing.T) {
		t.Parallel()
		f := newFake()
		f.list = listOf(t, issueJSON(1, 0, 1, "feedback", "feedback/tooling"), issueJSON(2, 5, -1, "feedback", "feedback/tooling"))
		var out bytes.Buffer
		require.NoError(t, weekly(f.run, weeklyConfig, until(t0.AddDate(0, 0, 30)), &out))
		assert.Contains(t, out.String(), "| feedback/tooling | 2 | 1 | 2 | 1 | 1 | 0 | 0 | 0 |")
		for _, c := range f.calls {
			if c[0] == "gh" {
				assert.Equal(t, []string{"issue", "list"}, c[1:3], "gh は issue list だけ")
				assert.Equal(t, "github.com/someone/downstream", flagValue(c, "--repo"))
				assert.ElementsMatch(t, []string{"number", "state", "stateReason", "createdAt", "closedAt", "labels"}, strings.Split(flagValue(c, "--json"), ","))
			}
		}
	})
	t.Run("期間の終わりより後の作成と close を、表に入れない", func(t *testing.T) {
		t.Parallel()
		f := newFake()
		f.list = listOf(t, issueJSON(1, 0, 9, "feedback", "feedback/tooling"), issueJSON(2, 8, -1, "feedback", "feedback/tooling"))
		var out bytes.Buffer
		require.NoError(t, weekly(f.run, weeklyConfig, until(t0.AddDate(0, 0, 7)), &out))
		assert.Contains(t, out.String(), "| feedback/tooling | 1 | 1 | 1 | 0 | 0 | 0 | 0 | 0 |")
	})
	t.Run("0件なら0件と書く", func(t *testing.T) {
		t.Parallel()
		f := newFake()
		f.list = "[]"
		var out bytes.Buffer
		require.NoError(t, weekly(f.run, weeklyConfig, until(t0), &out))
		assert.Contains(t, out.String(), "0件")
	})
	t.Run("読めない・解釈できない・上限に達した一覧は errWeekly", func(t *testing.T) {
		t.Parallel()
		f := newFake()
		f.listFail = true
		require.ErrorIs(t, weekly(f.run, weeklyConfig, until(t0), &bytes.Buffer{}), errWeekly)
		f = newFake()
		f.list = "{"
		require.ErrorIs(t, weekly(f.run, weeklyConfig, until(t0), &bytes.Buffer{}), errWeekly)
		f = newFake()
		f.list = "null"
		require.ErrorIs(t, weekly(f.run, weeklyConfig, until(t0), &bytes.Buffer{}), errWeekly, "null は0件と区別する")
	})
	t.Run("閉じた理由ごとに、測る列と対応せずに閉じた列へ分ける", func(t *testing.T) {
		t.Parallel()
		f := newFake()
		f.list = listOf(t,
			issueJSON(1, 0, 1, "feedback", "feedback/tooling"),
			closedAs("NOT_PLANNED", issueJSON(2, 0, 1, "feedback", "feedback/tooling")),
			closedAs("DUPLICATE", issueJSON(3, 0, 1, "feedback", "feedback/tooling")),
		)
		var out bytes.Buffer
		require.NoError(t, weekly(f.run, weeklyConfig, until(t0.AddDate(0, 0, 30)), &out))
		assert.Contains(t, out.String(), "| feedback/tooling | 3 | 0 | 3 | 1 | 0 | 0 | 0 | 2 |\n")
	})
	t.Run("閉じた理由が知らない値か空の Issue があれば、何も出さずに errWeekly", func(t *testing.T) {
		t.Parallel()
		for _, reason := range []string{"", "completed", "SOMETHING_NEW"} {
			f := newFake()
			f.list = listOf(t, issueJSON(1, 0, -1, "feedback"), issueJSON(2, 0, 1, "feedback"), closedAs(reason, issueJSON(3, 0, 1, "feedback")))
			var out bytes.Buffer
			require.ErrorIs(t, weekly(f.run, weeklyConfig, until(t0.AddDate(0, 0, 5)), &out), errWeekly, reason)
			assert.Empty(t, out.String(), reason)
		}
	})
	t.Run("期間より後に閉じたか作られた Issue の理由が分からなくても、集計する", func(t *testing.T) {
		t.Parallel()
		f := newFake()
		f.list = listOf(t, closedAs("", issueJSON(1, 0, 9, "feedback")), closedAs("", issueJSON(2, 8, 9, "feedback")))
		var out bytes.Buffer
		require.NoError(t, weekly(f.run, weeklyConfig, until(t0.AddDate(0, 0, 7)), &out))
		assert.Contains(t, out.String(), "| "+uncategorized+" | 1 | 1 | 1 |")
	})
	t.Run("閉じた時刻の無い Issue は errWeekly", func(t *testing.T) {
		t.Parallel()
		f := newFake()
		broken := issueJSON(1, 0, 1, "feedback")
		broken["closedAt"] = nil
		f.list = listOf(t, broken)
		require.ErrorIs(t, weekly(f.run, weeklyConfig, until(t0), &bytes.Buffer{}), errWeekly)
	})
	t.Run("上限の1つ手前は集計し、上限に達したら何も出さずに errWeekly", func(t *testing.T) {
		t.Parallel()
		items := make([]map[string]any, issueLimit)
		for i := range items {
			items[i] = issueJSON(i+1, 0, -1, "feedback")
		}
		f := newFake()
		f.list = listOf(t, items[:issueLimit-1]...)
		var out bytes.Buffer
		require.NoError(t, weekly(f.run, weeklyConfig, until(t0), &out))
		assert.Contains(t, out.String(), "| "+uncategorized+" | 999 | 999 | 999 |")
		assert.Equal(t, "1000", flagValue(f.calls[len(f.calls)-1], "--limit"))
		f = newFake()
		f.list = listOf(t, items...)
		out.Reset()
		require.ErrorIs(t, weekly(f.run, weeklyConfig, until(t0), &out), errWeekly)
		assert.Empty(t, out.String())
	})
	t.Run("origin が無ければ errNoOrigin", func(t *testing.T) {
		t.Parallel()
		f := newFake()
		f.origin = ""
		require.ErrorIs(t, weekly(f.run, weeklyConfig, until(t0), &bytes.Buffer{}), errNoOrigin)
	})
}

func Test_asOf(t *testing.T) {
	t.Parallel()
	at := t0.AddDate(0, 0, 5)
	late := at.Add(time.Second).Format(time.RFC3339)
	closedLate, createdLate := issueJSON(2, 0, 5, "feedback"), issueJSON(4, 5, -1, "feedback")
	closedLate["closedAt"], createdLate["createdAt"] = late, late
	got := asOf(parseIssues(t, issueJSON(1, 0, 5, "feedback"), closedLate, issueJSON(3, 5, -1, "feedback"), createdLate), at)
	require.Len(t, got, 3, "1秒後に作られた #4 を外す")
	assert.Equal(t, "CLOSED", got[0].State, "ちょうどの時刻の close は残す")
	assert.Equal(t, feedbackIssue{Number: 2, State: "OPEN", CreatedAt: got[1].CreatedAt, Labels: got[1].Labels}, got[1], "1秒後の close は開いているものとする")
	assert.Equal(t, 3, got[2].Number)
}

func Test_aggregate(t *testing.T) {
	t.Parallel()
	t.Run("再発は close ごとに、閉じてから14日の間に作られた同じ分類の Issue で測る", func(t *testing.T) {
		t.Parallel()
		// A を0日に閉じ、B が1日に再発して3日に閉じる。後の close で基準を上書きしないので、A の再発も数える。
		issues := parseIssues(t,
			issueJSON(1, -5, 0, "feedback", "feedback/tooling"),
			issueJSON(2, 1, 3, "feedback", "feedback/tooling"),
		)
		rows := aggregate(issues, until(t0.AddDate(0, 0, 30)))
		require.Len(t, rows, 1)
		assert.Equal(t, categoryRow{name: "feedback/tooling", created: 2, total: 2, measured: 2, recurred: 1}, rows[0])
	})
	for _, reason := range []string{"NOT_PLANNED", "DUPLICATE"} {
		t.Run("完了でない理由で閉じた Issue は、測った close・再発・待ちに入れない: "+reason, func(t *testing.T) {
			t.Parallel()
			rows := aggregate(parseIssues(t,
				closedAs(reason, issueJSON(1, -5, 0, "feedback", "feedback/tooling")),
				closedAs(reason, issueJSON(2, 1, 29, "feedback", "feedback/tooling")),
			), until(t0.AddDate(0, 0, 30)))
			assert.Equal(t, []categoryRow{{name: "feedback/tooling", created: 2, total: 2, dropped: 2}}, rows)
		})
		t.Run("完了で閉じた後に作られた Issue は、完了でない理由で閉じられていても再発に数える: "+reason, func(t *testing.T) {
			t.Parallel()
			rows := aggregate(parseIssues(t,
				issueJSON(1, -5, 0, "feedback", "feedback/tooling"),
				closedAs(reason, issueJSON(2, 1, 2, "feedback", "feedback/tooling")),
			), until(t0.AddDate(0, 0, 30)))
			assert.Equal(t, []categoryRow{{name: "feedback/tooling", created: 2, total: 2, measured: 1, recurred: 1, dropped: 1}}, rows)
		})
	}
	for name, c := range map[string]struct {
		created         time.Time
		recurred, later int
	}{
		"閉じたのと同じ時刻に作られた Issue は再発でない":  {t0, 0, 0},
		"閉じた1秒後に作られた Issue は14日以内の再発":  {t0.Add(time.Second), 1, 0},
		"14日ちょうどに作られた Issue は14日以内の再発": {t0.Add(fortnight), 1, 0},
		"14日の1秒後に作られた Issue は後の再発":     {t0.Add(fortnight + time.Second), 0, 1},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			second := issueJSON(2, 0, -1, "feedback", "feedback/ci")
			second["createdAt"] = c.created.Format(time.RFC3339)
			rows := aggregate(parseIssues(t, issueJSON(1, -1, 0, "feedback", "feedback/ci"), second), until(t0.AddDate(0, 0, 20)))
			assert.Equal(t, []categoryRow{{name: "feedback/ci", created: 2, open: 1, total: 2, measured: 1, recurred: c.recurred, later: c.later}}, rows)
		})
	}
	t.Run("後の再発は、同じ分類の Issue がいくつ作られても、close ごとに1回だけ数える", func(t *testing.T) {
		t.Parallel()
		rows := aggregate(parseIssues(t,
			issueJSON(1, -1, 0, "feedback", "feedback/ci"),
			issueJSON(2, 15, -1, "feedback", "feedback/ci"),
			issueJSON(3, 16, -1, "feedback", "feedback/ci"),
		), until(t0.AddDate(0, 0, 20)))
		assert.Equal(t, 1, rows[0].later)
	})
	t.Run("期間に作成の列は、期間の両端を含み、前に作られた Issue を数えない", func(t *testing.T) {
		t.Parallel()
		issues := parseIssues(t, issueJSON(1, -1, -1, "feedback"), issueJSON(2, 0, -1, "feedback"), issueJSON(3, 7, -1, "feedback"))
		rows := aggregate(issues, period{from: t0, to: t0.AddDate(0, 0, 7)})
		assert.Equal(t, []categoryRow{{name: uncategorized, created: 2, open: 3, total: 3}}, rows)
	})
	t.Run("閉じてから14日の手前の close は測り直し待ちで、14日ちょうどから測る", func(t *testing.T) {
		t.Parallel()
		issues := parseIssues(t, issueJSON(1, -1, 0, "feedback", "feedback/tooling"))
		before := aggregate(issues, until(t0.Add(fortnight-time.Second)))
		assert.Equal(t, categoryRow{name: "feedback/tooling", created: 1, total: 1, waiting: 1}, before[0])
		at := aggregate(issues, until(t0.Add(fortnight)))
		assert.Equal(t, categoryRow{name: "feedback/tooling", created: 1, total: 1, measured: 1}, at[0])
	})
	t.Run("未解決の多い順に並べる", func(t *testing.T) {
		t.Parallel()
		rows := aggregate(parseIssues(t,
			issueJSON(1, 0, 1, "feedback", "feedback/tooling"),
			issueJSON(2, 0, -1, "feedback"),
		), until(t0))
		require.Len(t, rows, 2)
		assert.Equal(t, uncategorized, rows[0].name)
	})
}

func Test_categories(t *testing.T) {
	t.Parallel()
	var is feedbackIssue
	require.NoError(t, json.Unmarshal([]byte(`{"labels":[{"name":"feedback"},{"name":"bug"},{"name":"feedback/tooling"},{"name":"feedback/other"}]}`), &is))
	assert.Equal(t, []string{"feedback/tooling", "feedback/other"}, categories(is))
	assert.Equal(t, []string{uncategorized}, categories(feedbackIssue{}))
}

func Test_fold(t *testing.T) {
	t.Parallel()
	t.Run("設定に無い分類を1行に足し合わせ、名前を出さない", func(t *testing.T) {
		t.Parallel()
		rows := fold([]categoryRow{
			{name: "feedback/tooling", open: 1, total: 1, dropped: 4},
			{name: "feedback/x /home/user | a", created: 1, total: 2, measured: 1, later: 1, dropped: 1},
			{name: "feedback/other", created: 1, open: 1, total: 1, later: 2, waiting: 1, dropped: 2},
			{name: uncategorized, total: 1},
		}, weeklyConfig)
		assert.Equal(t, []categoryRow{
			{name: unknownCategory, created: 2, open: 1, total: 3, measured: 1, later: 3, waiting: 1, dropped: 3},
			{name: "feedback/tooling", open: 1, total: 1, dropped: 4},
			{name: uncategorized, total: 1},
		}, rows)
	})
	t.Run("同じ未知の分類の再発は、足し合わせた後も数える", func(t *testing.T) {
		t.Parallel()
		issues := parseIssues(t, issueJSON(1, -1, 0, "feedback", "feedback/a"), issueJSON(2, 1, -1, "feedback", "feedback/a"))
		rows := fold(aggregate(issues, until(t0.AddDate(0, 0, 20))), weeklyConfig)
		require.Len(t, rows, 1)
		assert.Equal(t, categoryRow{name: unknownCategory, created: 2, open: 1, total: 2, measured: 1, recurred: 1}, rows[0])
	})
	t.Run("別の未知の分類どうしを再発と数えない", func(t *testing.T) {
		t.Parallel()
		issues := parseIssues(t, issueJSON(1, -1, 0, "feedback", "feedback/a"), issueJSON(2, 1, -1, "feedback", "feedback/b"))
		rows := fold(aggregate(issues, until(t0.AddDate(0, 0, 20))), weeklyConfig)
		require.Len(t, rows, 1)
		assert.Equal(t, categoryRow{name: unknownCategory, created: 2, open: 1, total: 2, measured: 1}, rows[0])
	})
}

func Test_renderWeekly(t *testing.T) {
	t.Parallel()
	out := renderWeekly(until(t0), []categoryRow{{name: "feedback/ci", created: 6, open: 1, total: 3, measured: 2, recurred: 1, later: 7, waiting: 4, dropped: 5}})
	assert.Contains(t, out, "\n完了で閉じてから14日が経った close について、同じ分類の Issue がその14日の間に作られたかと、その後に作られたかを数えます。14日が経つまでは判定できません。\n\n| 分類 | 期間に作成 | 未解決 | 合計 | 測った close | 14日以内に再発 | 14日より後に再発 | 判定できない | 対応せずに閉じた |\n| --- | --- | --- | --- | --- | --- | --- | --- | --- |\n| feedback/ci | 6 | 1 | 3 | 2 | 1 | 7 | 4 | 5 |\n")
	assert.True(t, strings.HasPrefix(out, "## closed-loop の週次の集計\n\n期間: "), out)
	assert.Contains(t, renderWeekly(until(t0), nil), "0件")
}

func Test_sortRows(t *testing.T) {
	t.Parallel()
	rows := []categoryRow{{name: "b", total: 1}, {name: "a", total: 1}, {name: "c", total: 2}, {name: "d", open: 1}}
	sortRows(rows)
	var names []string
	for _, r := range rows {
		names = append(names, r.name)
	}
	assert.Equal(t, []string{"d", "c", "a", "b"}, names, "未解決・合計の多い順、同じなら名前の順")
}

func Test_checkReasons(t *testing.T) {
	t.Parallel()
	closed := t0
	for name, c := range map[string]struct {
		is feedbackIssue
		ok bool
	}{
		"開いている Issue は理由を見ない": {feedbackIssue{State: "OPEN", StateReason: "REOPENED"}, true},
		"完了":           {feedbackIssue{State: "CLOSED", StateReason: reasonCompleted, ClosedAt: &closed}, true},
		"対応しない":        {feedbackIssue{State: "CLOSED", StateReason: reasonNotPlanned, ClosedAt: &closed}, true},
		"重複":           {feedbackIssue{State: "CLOSED", StateReason: reasonDuplicate, ClosedAt: &closed}, true},
		"知らない理由":       {feedbackIssue{State: "CLOSED", StateReason: "X", ClosedAt: &closed}, false},
		"完了で、閉じた時刻が無い": {feedbackIssue{State: "CLOSED", StateReason: reasonCompleted}, false},
		"対応しないで、閉じた時刻が無い": {feedbackIssue{State: "CLOSED", StateReason: reasonNotPlanned}, false},
		"重複で、閉じた時刻が無い":    {feedbackIssue{State: "CLOSED", StateReason: reasonDuplicate}, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			err := checkReasons([]feedbackIssue{c.is})
			if c.ok {
				require.NoError(t, err)
				return
			}
			require.ErrorIs(t, err, errWeekly)
		})
	}
}
