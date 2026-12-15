package main

import (
	"context"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func putRecords(t *testing.T, records map[string]string) ledger {
	t.Helper()

	l := ledger{api: &fakeLedger{}, bucket: testBucket}
	for k, v := range records {
		_, err := l.put(context.Background(), k, []byte(v))
		require.NoError(t, err)
	}

	return l
}

func Test_readHistory(t *testing.T) {
	t.Parallel()

	t.Run("試行の記録を試行の番号の順に読み、ほかの実行 ID の記録を読まない", func(t *testing.T) {
		t.Parallel()

		l := putRecords(t, map[string]string{
			"sandbox/e-1/manifest.json":                `{}`,
			"sandbox/e-1/attempt-1/start.json":         `{"attempt":1,"manifest_digest":"d","run_id":"1","session_arn":"s","access_key_id":"AK1","started":"t","credential_expiry":"x"}`,
			"sandbox/e-1/attempt-1/line-1/intent.json": `{"attempt":1,"line":1,"argv":["a","b"],"written":"t"}`,
			"sandbox/e-1/attempt-2/start.json":         `{"attempt":2,"manifest_digest":"d","run_id":"2","session_arn":"s","access_key_id":"AK2","started":"t","credential_expiry":"x"}`,
			"sandbox/e-1/attempt-2/line-1/intent.json": `{"attempt":2,"line":1,"argv":["a","b"],"written":"t"}`,
			"sandbox/e-1/attempt-2/line-1/result.json": `{"attempt":2,"line":1,"requests":1,"request_ids":["r"],"written":"t"}`,
			"sandbox/e-1/attempt-2/end.json":           `{"attempt":2,"ended":"t"}`,
			"sandbox/e-10/attempt-1/start.json":        `{"attempt":9}`,
		})
		got, err := readHistory(context.Background(), l, "sandbox", "e-1")
		require.NoError(t, err)
		require.Len(t, got, 2)
		assert.Equal(t, "AK1", got[0].Start.AccessKeyID)
		assert.Nil(t, got[0].End)
		assert.Equal(t, []string{"a", "b"}, got[0].Intents[1].Argv)
		assert.Empty(t, got[0].Results)
		assert.Equal(t, &attemptEndRecord{Attempt: 2, Ended: "t"}, got[1].End)
		assert.Equal(t, []string{"r"}, got[1].Results[1].RequestIDs)
	})

	start := func(k int) string { return fmt.Sprintf(`{"attempt":%d}`, k) }
	t.Run("前の試行の意図に結び付いた解決を、送信の結果と分けて読む", func(t *testing.T) {
		t.Parallel()

		l := putRecords(t, map[string]string{
			"sandbox/e-1/attempt-1/start.json":             start(1),
			"sandbox/e-1/attempt-1/line-1/intent.json":     `{"attempt":1,"line":1}`,
			"sandbox/e-1/attempt-2/start.json":             start(2),
			"sandbox/e-1/attempt-2/line-1/resolution.json": `{"attempt":2,"line":1,"intent_attempt":1,"observed":"absent","reads":1,"written":"t"}`,
		})
		got, err := readHistory(context.Background(), l, "sandbox", "e-1")
		require.NoError(t, err)
		assert.Equal(t, resolutionRecord{Attempt: 2, Line: 1, IntentAttempt: 1, Observed: "absent", Reads: 1, Written: "t"}, got[1].Resolutions[1])
		assert.Empty(t, got[1].Results)
	})

	for name, records := range map[string]map[string]string{
		"同じ試行の意図を名指す解決": {
			"sandbox/e-1/attempt-1/start.json": start(1), "sandbox/e-1/attempt-1/line-1/intent.json": `{"attempt":1,"line":1}`,
			"sandbox/e-1/attempt-1/line-1/resolution.json": `{"attempt":1,"line":1,"intent_attempt":1}`,
		},
		"後の試行を名指す解決": {
			"sandbox/e-1/attempt-1/start.json": start(1), "sandbox/e-1/attempt-1/line-1/resolution.json": `{"attempt":1,"line":1,"intent_attempt":2}`,
			"sandbox/e-1/attempt-2/start.json": start(2), "sandbox/e-1/attempt-2/line-1/intent.json": `{"attempt":2,"line":1}`,
		},
		"意図の無い試行を名指す解決": {
			"sandbox/e-1/attempt-1/start.json": start(1),
			"sandbox/e-1/attempt-2/start.json": start(2), "sandbox/e-1/attempt-2/line-1/resolution.json": `{"attempt":2,"line":1,"intent_attempt":1}`,
		},
		"結果の在る意図を名指す解決": {
			"sandbox/e-1/attempt-1/start.json": start(1), "sandbox/e-1/attempt-1/line-1/intent.json": `{"attempt":1,"line":1}`,
			"sandbox/e-1/attempt-1/line-1/result.json":     `{"attempt":1,"line":1}`,
			"sandbox/e-1/attempt-2/start.json":             start(2),
			"sandbox/e-1/attempt-2/line-1/resolution.json": `{"attempt":2,"line":1,"intent_attempt":1}`,
		},
	} {
		t.Run(name+"は errRecord", func(t *testing.T) {
			t.Parallel()

			_, err := readHistory(context.Background(), putRecords(t, records), "sandbox", "e-1")
			require.ErrorIs(t, err, errRecord)
		})
	}

	t.Run("記録が無ければ空", func(t *testing.T) {
		t.Parallel()

		got, err := readHistory(context.Background(), putRecords(t, nil), "sandbox", "e-1")
		require.NoError(t, err)
		assert.Empty(t, got)
	})

	for name, records := range map[string]map[string]string{
		"知らない形の key":     {"sandbox/e-1/attempt-1/other.json": `{}`},
		"開始の記録の無い試行":     {"sandbox/e-1/attempt-1/line-1/intent.json": `{"attempt":1,"line":1}`},
		"飛んだ試行の番号":       {"sandbox/e-1/attempt-2/start.json": `{"attempt":2}`},
		"中身の試行が key と違う": {"sandbox/e-1/attempt-1/start.json": `{"attempt":2}`},
		"中身の行が key と違う":  {"sandbox/e-1/attempt-1/start.json": `{"attempt":1}`, "sandbox/e-1/attempt-1/line-1/intent.json": `{"attempt":1,"line":2}`},
		"意図の無い結果":        {"sandbox/e-1/attempt-1/start.json": `{"attempt":1}`, "sandbox/e-1/attempt-1/line-1/result.json": `{"attempt":1,"line":1}`},
		"未知の鍵を持つ記録":      {"sandbox/e-1/attempt-1/start.json": `{"attempt":1,"x":1}`},
	} {
		t.Run(name+"は errRecord", func(t *testing.T) {
			t.Parallel()

			_, err := readHistory(context.Background(), putRecords(t, records), "sandbox", "e-1")
			require.ErrorIs(t, err, errRecord)
		})
	}

	t.Run("形の誤った env は errRecordKey", func(t *testing.T) {
		t.Parallel()

		_, err := readHistory(context.Background(), putRecords(t, nil), "Sandbox", "e-1")
		require.ErrorIs(t, err, errRecordKey)
	})
}

func Test_attemptLog_add(t *testing.T) {
	t.Parallel()

	fresh := func() *attemptLog {
		return &attemptLog{Intents: map[int]intentRecord{}, Results: map[int]resultRecord{}, Resolutions: map[int]resolutionRecord{}}
	}

	for name, c := range map[string]struct {
		kind    string
		k, line int
		body    string
	}{
		"開始": {"start", 1, 0, `{"attempt":1}`},
		"終了": {"end", 1, 0, `{"attempt":1,"ended":"t"}`},
		"意図": {"intent", 1, 2, `{"attempt":1,"line":2}`},
		"結果": {"result", 1, 2, `{"attempt":1,"line":2}`},
		"解決": {"resolution", 2, 2, `{"attempt":2,"line":2,"intent_attempt":1}`},
	} {
		t.Run(name+"の記録を足す", func(t *testing.T) {
			t.Parallel()

			a := fresh()
			require.NoError(t, a.add(c.kind, c.k, c.line, []byte(c.body)))
		})
	}

	for name, c := range map[string]struct {
		kind    string
		k, line int
		body    string
	}{
		"開始の試行の違い": {"start", 1, 0, `{"attempt":2}`},
		"終了の試行の違い": {"end", 1, 0, `{"attempt":2}`},
		"意図の行の違い":  {"intent", 1, 2, `{"attempt":1,"line":3}`},
		"結果の試行の違い": {"result", 1, 2, `{"attempt":2,"line":2}`},
		"読めない終了":   {"end", 1, 0, `x`},
		"読めない意図":   {"intent", 1, 2, `x`},
		"読めない結果":   {"result", 1, 2, `x`},
		"読めない解決":   {"resolution", 1, 2, `x`},
		"解決の行の違い":  {"resolution", 1, 2, `{"attempt":1,"line":3}`},
	} {
		t.Run(name+"は errRecord", func(t *testing.T) {
			t.Parallel()

			require.ErrorIs(t, fresh().add(c.kind, c.k, c.line, []byte(c.body)), errRecord)
		})
	}
}

func Test_strictJSON(t *testing.T) {
	t.Parallel()

	t.Run("宣言の鍵だけの記録を読む", func(t *testing.T) {
		t.Parallel()

		var e attemptEndRecord
		require.NoError(t, strictJSON([]byte(`{"attempt":1,"ended":"t"}`), &e))
		assert.Equal(t, attemptEndRecord{Attempt: 1, Ended: "t"}, e)
	})

	for name, body := range map[string]string{
		"未知の鍵":      `{"attempt":1,"x":1}`,
		"値の後の余分な内容": `{"attempt":1} {}`,
		"JSON でない":  `x`,
	} {
		t.Run(name+"は errRecord", func(t *testing.T) {
			t.Parallel()

			var e attemptEndRecord
			require.ErrorIs(t, strictJSON([]byte(body), &e), errRecord)
		})
	}
}
