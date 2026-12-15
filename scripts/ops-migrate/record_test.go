package main

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func Test_recordKey(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		kind          recordKind
		attempt, line int
		want          string
	}{
		"manifest は実行 ID の直下に置く": {recordManifest, 0, 0, "sandbox/e-1/manifest.json"},
		"試行の承認":                  {recordApproval, 1, 0, "sandbox/e-1/attempt-1/approval.json"},
		"試行の開始":                  {recordAttemptStart, 1, 0, "sandbox/e-1/attempt-1/start.json"},
		"行の意図":                   {recordIntent, 2, 3, "sandbox/e-1/attempt-2/line-3/intent.json"},
		"行の結果":                   {recordResult, 2, 3, "sandbox/e-1/attempt-2/line-3/result.json"},
		"試行の終わり":                 {recordAttemptEnd, 10, 0, "sandbox/e-1/attempt-10/end.json"},
		"行の解決":                   {recordResolution, 2, 3, "sandbox/e-1/attempt-2/line-3/resolution.json"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			got, err := recordKey(c.kind, "sandbox", "e-1", c.attempt, c.line)
			require.NoError(t, err)
			assert.Equal(t, c.want, got)
		})
	}

	for name, c := range map[string]struct {
		kind          recordKind
		env, id       string
		attempt, line int
	}{
		"空の env":         {recordManifest, "", "e-1", 0, 0},
		"区切りを含む env":     {recordManifest, "a/b", "e-1", 0, 0},
		"長すぎる env":       {recordManifest, strings.Repeat("a", 33), "e-1", 0, 0},
		"空の実行 ID":        {recordManifest, "dev", "", 0, 0},
		"区切りを含む実行 ID":    {recordManifest, "dev", "../x", 0, 0},
		"長すぎる実行 ID":      {recordManifest, "dev", strings.Repeat("a", 65), 0, 0},
		"manifest に試行":   {recordManifest, "dev", "e-1", 1, 0},
		"試行の開始に試行が無い":    {recordAttemptStart, "dev", "e-1", 0, 0},
		"試行の開始に行":        {recordAttemptStart, "dev", "e-1", 1, 1},
		"意図に行が無い":        {recordIntent, "dev", "e-1", 1, 0},
		"結果に試行が無い":       {recordResult, "dev", "e-1", 0, 1},
		"解決に行が無い":        {recordResolution, "dev", "e-1", 1, 0},
		"承認に試行が無い":       {recordApproval, "dev", "e-1", 0, 0},
		"負の試行":           {recordAttemptEnd, "dev", "e-1", -1, 0},
		"負の行":            {recordIntent, "dev", "e-1", 1, -1},
		"manifest に負の試行": {recordManifest, "dev", "e-1", -1, 0},
		"知らない種類":         {recordKind(99), "dev", "e-1", 0, 0},
	} {
		t.Run(name+"は errRecordKey", func(t *testing.T) {
			t.Parallel()

			_, err := recordKey(c.kind, c.env, c.id, c.attempt, c.line)
			require.ErrorIs(t, err, errRecordKey)
		})
	}

	for name, c := range map[string]struct {
		want string
		v    any
	}{
		"承認の記録": {
			`{"manifest_digest":"d","version_id":"v","environment":"sandbox-ops","run_id":"1","approver":"a","reconfirmations":[{"line":2,"line_digest":"ld","run_id":"2","approver":"a"}]}`,
			approvalRecord{
				ManifestDigest: "d", VersionID: "v", Environment: "sandbox-ops", RunID: "1", Approver: "a",
				Reconfirmations: []reconfirmation{{Line: 2, LineDigest: "ld", RunID: "2", Approver: "a"}},
			},
		},
		"試行の開始の記録": {
			`{"attempt":1,"manifest_digest":"d","run_id":"","approval_digest":"","session_arn":"s","access_key_id":"k","started":"t0","credential_expiry":"t1"}`,
			attemptStartRecord{Attempt: 1, ManifestDigest: "d", SessionARN: "s", AccessKeyID: "k", Started: "t0", CredentialExpiry: "t1"},
		},
		"試行の終わりの記録": {`{"attempt":1,"ended":"t2"}`, attemptEndRecord{Attempt: 1, Ended: "t2"}},
		"行の意図の記録（token を省く）": {
			`{"attempt":1,"line":2,"argv":["sns","delete-topic"],"written":"t3"}`,
			intentRecord{Attempt: 1, Line: 2, Argv: []string{"sns", "delete-topic"}, Written: "t3"},
		},
		"行の結果の記録": {
			`{"attempt":1,"line":2,"requests":3,"request_ids":["r1"],"error_code":"NotFound","written":"t4"}`,
			resultRecord{Attempt: 1, Line: 2, Requests: 3, RequestIDs: []string{"r1"}, ErrorCode: "NotFound", Written: "t4"},
		},
	} {
		t.Run(name+"の鍵の名前と順を固定する", func(t *testing.T) {
			t.Parallel()

			got, err := canonicalJSON(c.v)
			require.NoError(t, err)
			assert.Equal(t, c.want, string(got))
		})
	}

	t.Run("上限ちょうどの env と実行 ID は通る", func(t *testing.T) {
		t.Parallel()

		_, err := recordKey(recordManifest, strings.Repeat("a", 32), strings.Repeat("a", 64), 0, 0)
		require.NoError(t, err)
	})
}

func Test_readKey(t *testing.T) {
	t.Parallel()

	t.Run("行の下の読み取りの番号の key", func(t *testing.T) {
		t.Parallel()

		got, err := readKey("sandbox", "e-1", 2, 3, 1)
		require.NoError(t, err)
		assert.Equal(t, "sandbox/e-1/attempt-2/line-3/read-1.json", got)
	})

	for name, c := range map[string]struct{ attempt, line, index int }{
		"番号が 0": {1, 1, 0},
		"行が無い":  {1, 0, 1},
		"試行が無い": {0, 1, 1},
	} {
		t.Run(name+"は errRecordKey", func(t *testing.T) {
			t.Parallel()

			_, err := readKey("sandbox", "e-1", c.attempt, c.line, c.index)
			require.ErrorIs(t, err, errRecordKey)
		})
	}
}

func Test_readResultKey(t *testing.T) {
	t.Parallel()

	t.Run("読み取りの記録の隣の結果の key", func(t *testing.T) {
		t.Parallel()

		got, err := readResultKey("sandbox", "e-1", 2, 3, 1)
		require.NoError(t, err)
		assert.Equal(t, "sandbox/e-1/attempt-2/line-3/read-1.result.json", got)
	})
}

func Test_readKeyOf(t *testing.T) {
	t.Parallel()

	t.Run("接尾辞で組み、形の誤った env は errRecordKey", func(t *testing.T) {
		t.Parallel()

		got, err := readKeyOf("sandbox", "e-1", 1, 1, 1, ".x")
		require.NoError(t, err)
		assert.Equal(t, "sandbox/e-1/attempt-1/line-1/read-1.x", got)
		_, err = readKeyOf("Sandbox", "e-1", 1, 1, 1, ".json")
		require.ErrorIs(t, err, errRecordKey)
	})
}
