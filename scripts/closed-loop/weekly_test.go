package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// issueJSON は、gh issue list の1件を組みます。closed が負なら閉じていない。日は t0 からの日数。
func issueJSON(n, created, closed int, labels ...string) map[string]any {
	ls := make([]map[string]string, len(labels))
	for i, l := range labels {
		ls[i] = map[string]string{"name": l}
	}
	m := map[string]any{"number": n, "state": "OPEN", "createdAt": t0.AddDate(0, 0, created).Format(time.RFC3339), "labels": ls}
	if closed >= 0 {
		m["state"] = "CLOSED"
		m["closedAt"] = t0.AddDate(0, 0, closed).Format(time.RFC3339)
	} else {
		m["closedAt"] = nil
	}
	return m
}

func listOf(t *testing.T, items ...map[string]any) string {
	t.Helper()
	data, err := json.Marshal(items)
	require.NoError(t, err)
	return string(data)
}

func Test_weekly(t *testing.T) {
	t.Parallel()
	t.Run("origin の feedback の Issue を読むだけで、書き換えない", func(t *testing.T) {
		t.Parallel()
		f := newFake()
		f.list = listOf(t, issueJSON(1, 0, 1, "feedback", "feedback/tooling"), issueJSON(2, 20, -1, "feedback", "feedback/tooling"))
		var out bytes.Buffer
		require.NoError(t, weekly(f.run, t0.AddDate(0, 0, 30), &out))
		assert.Contains(t, out.String(), "| feedback/tooling | 1 | 2 | 2026-12-24 | 1 件 |")
		for _, c := range f.calls {
			if c[0] == "gh" {
				assert.Equal(t, []string{"issue", "list"}, c[1:3], "gh は issue list だけ")
				assert.Equal(t, "someone/downstream", flagValue(c, "--repo"))
			}
		}
	})
	t.Run("0件なら0件と書く", func(t *testing.T) {
		t.Parallel()
		f := newFake()
		f.list = "[]"
		var out bytes.Buffer
		require.NoError(t, weekly(f.run, t0, &out))
		assert.Contains(t, out.String(), "0件")
	})
	t.Run("読めない・解釈できない・上限に達した一覧は errWeekly", func(t *testing.T) {
		t.Parallel()
		f := newFake()
		f.listFail = true
		require.ErrorIs(t, weekly(f.run, t0, &bytes.Buffer{}), errWeekly)
		f = newFake()
		f.list = "{"
		require.ErrorIs(t, weekly(f.run, t0, &bytes.Buffer{}), errWeekly)
		f = newFake()
		items := make([]map[string]any, issueLimit)
		for i := range items {
			items[i] = issueJSON(i+1, 0, -1, "feedback")
		}
		f.list = listOf(t, items...)
		require.ErrorIs(t, weekly(f.run, t0, &bytes.Buffer{}), errWeekly)
	})
	t.Run("origin が無ければ errNoOrigin", func(t *testing.T) {
		t.Parallel()
		f := newFake()
		f.origin = ""
		require.ErrorIs(t, weekly(f.run, t0, &bytes.Buffer{}), errNoOrigin)
	})
}

func Test_aggregate(t *testing.T) {
	t.Parallel()
	var issues []feedbackIssue
	require.NoError(t, json.Unmarshal([]byte(listOf(t,
		issueJSON(1, 0, 5, "feedback", "feedback/tooling"),
		issueJSON(2, 1, 3, "feedback", "feedback/tooling", "feedback/ai-misread"),
		issueJSON(3, 6, -1, "feedback", "feedback/tooling"),
		issueJSON(4, 2, -1, "feedback"),
	)), &issues))
	rows := aggregate(issues)
	require.Len(t, rows, 3)
	assert.Equal(t, categoryRow{name: "feedback/tooling", open: 1, total: 3, lastClosed: t0.AddDate(0, 0, 5), recurred: 1}, rows[0])
	assert.Equal(t, uncategorized, rows[1].name, "未解決の多い順")
	assert.Equal(t, categoryRow{name: "feedback/ai-misread", total: 1, lastClosed: t0.AddDate(0, 0, 3)}, rows[2])
}

func Test_categories(t *testing.T) {
	t.Parallel()
	var is feedbackIssue
	require.NoError(t, json.Unmarshal([]byte(`{"labels":[{"name":"feedback"},{"name":"bug"},{"name":"feedback/ci"}]}`), &is))
	assert.Equal(t, []string{"feedback/ci"}, categories(is))
	assert.Equal(t, []string{uncategorized}, categories(feedbackIssue{}))
}

func Test_renderWeekly(t *testing.T) {
	t.Parallel()
	closed := t0
	row := categoryRow{name: "feedback/ci", open: 0, total: 2, lastClosed: closed, recurred: 1}
	t.Run("閉じてから14日の手前は測り直し待ち、14日ちょうどから再発を出す", func(t *testing.T) {
		t.Parallel()
		before := renderWeekly([]categoryRow{row}, closed.Add(remeasureAfter-time.Second))
		assert.Contains(t, before, "測り直し待ち（2027-01-06 から）")
		at := renderWeekly([]categoryRow{row}, closed.Add(remeasureAfter))
		assert.Contains(t, at, "| 1 件 |")
	})
	t.Run("閉じたことの無い分類は横線", func(t *testing.T) {
		t.Parallel()
		out := renderWeekly([]categoryRow{{name: "feedback/x", open: 1, total: 1}}, t0)
		assert.True(t, strings.HasSuffix(out, "| feedback/x | 1 | 1 | - | - |\n"))
	})
	t.Run("12桁以上の数字の連なりを出さない", func(t *testing.T) {
		t.Parallel()
		assert.NotRegexp(t, `[0-9]{12}`, renderWeekly([]categoryRow{row}, t0))
	})
}
