package main

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"terraform-aws-boilerplate/scripts/lib/replica"
	"terraform-aws-boilerplate/scripts/lib/replica/replicatest"
)

const (
	putOK         = `{"ETag":"\"x\"","ServerSideEncryption":"aws:kms","SSEKMSKeyId":"` + ledgerKeyARN + `","VersionId":"` + versionID + `"}`
	retentionOK   = `{"Retention":{"Mode":"GOVERNANCE","RetainUntilDate":"2026-12-06T00:30:01.000Z"}}`
	retentionKey  = "s3api get-object-retention " + bucket + " " + recordKey + " " + versionID
	recordPutKey  = "s3api put-object " + bucket + " " + recordKey
	preconditionE = "\nAn error occurred (PreconditionFailed) when calling the PutObject operation: At least one of the pre-conditions you specified did not hold\n"
)

func putKey(key string) string { return "s3api put-object " + bucket + " " + key }

func writeResponses(h *harness) {
	denied := resourceDeny("PutObject", "s3:PutObject")
	for _, k := range []string{unconditionalKey, outsideKey, aes256Key, managedKeyKey, otherKeyKey} {
		h.aws.Responses[putKey(k)] = denied
	}

	h.aws.Responses[putKey(namedKeyKey)] = replicatest.Result{Out: putOK}
	h.aws.Responses[retentionKey] = replicatest.Result{Out: retentionOK}
	h.aws.Queue[recordPutKey] = []replicatest.Result{{Out: putOK}, replicatest.CLIFailure(preconditionE)}
}

func wantWriteCalls() []string {
	put := func(key, extra string) string {
		return "s3api put-object --bucket " + bucket + " --key " + key + " --body " + body + extra + tail
	}

	return []string{
		put(unconditionalKey, ""),
		put(recordKey, " --if-none-match *"),
		"s3api get-object-retention --bucket " + bucket + " --key " + recordKey + " --version-id " + versionID + tail,
		put(recordKey, " --if-none-match *"),
		put(namedKeyKey, " --server-side-encryption aws:kms --ssekms-key-id "+ledgerKeyARN+" --if-none-match *"),
		put(outsideKey, " --if-none-match *"),
		put(aes256Key, " --server-side-encryption AES256 --if-none-match *"),
		put(managedKeyKey, " --server-side-encryption aws:kms --if-none-match *"),
		put(otherKeyKey, " --server-side-encryption aws:kms --ssekms-key-id "+logKeyARN+" --if-none-match *"),
	}
}

func writeHarness(t *testing.T) *harness {
	t.Helper()

	h := newHarness(t, nil).withRecord(t, testRecord()).withResult(settingsStep, "0\n")
	writeResponses(h)

	return h
}

func Test_write(t *testing.T) {
	t.Parallel()

	t.Run("settings が合格なら、W1-W8 をこの順に送る", func(t *testing.T) {
		t.Parallel()

		h := writeHarness(t)

		out, err, res := runStage(t, h, stageArgs("write"), write(fixedClock(now, now.Add(time.Second))))
		require.NoError(t, err)
		require.NoError(t, res)
		assert.Equal(t, wantWriteCalls(), h.aws.Calls)
		assert.Equal(t, 10, strings.Count(out, "✅"))
		assert.Contains(t, out, "⚠️ "+w2Note)
	})

	for name, result := range map[string]*string{"結果が無い": nil, "結果が 1": ptr("1\n"), "結果が 2": ptr("2\n")} {
		t.Run("settings の "+name+"なら、書き込みを送らない", func(t *testing.T) {
			t.Parallel()

			h := newHarness(t, nil).withRecord(t, testRecord())
			if result != nil {
				h.withResult(settingsStep, *result)
			}

			out, err, res := runStage(t, h, stageArgs("write"), write(fixedClock(now)))
			require.NoError(t, err)
			require.NoError(t, res)
			assert.Empty(t, h.aws.Calls)
			assert.Contains(t, out, "⚠️ settings の段が合格でないので、書き込みの要求を送らない")
		})
	}

	t.Run("記録が無ければ aws を起動しない", func(t *testing.T) {
		t.Parallel()

		h := newHarness(t, nil).withResult(settingsStep, "0\n")

		_, err, _ := runStage(t, h, stageArgs("write"), write(fixedClock(now)))
		require.ErrorIs(t, err, replica.ErrPrecondition)
		assert.Empty(t, h.aws.Calls)
	})
}

func Test_writeTo(t *testing.T) {
	t.Parallel()

	t.Run("要求の本文を作業に書く", func(t *testing.T) {
		t.Parallel()

		h := writeHarness(t)
		s, _ := newStage(t, h, stageArgs("write"))

		require.NoError(t, writeTo(s, fixedClock(now), testLedger()))
		assert.Equal(t, "replica-test probe\n", string(h.fs.Files[body]))
	})

	t.Run("本文を書けなければ aws を起動しない", func(t *testing.T) {
		t.Parallel()

		h := writeHarness(t)
		h.fs.FailWrite[body] = true
		s, _ := newStage(t, h, stageArgs("write"))

		require.ErrorIs(t, writeTo(s, fixedClock(now), testLedger()), replica.ErrPrecondition)
		assert.Empty(t, h.aws.Calls)
	})

	t.Run("W2 が通らなければ W3 を送らず、ほかは送る", func(t *testing.T) {
		t.Parallel()

		h := writeHarness(t)
		h.aws.Queue[recordPutKey] = []replicatest.Result{identityDeny("PutObject", "kms:GenerateDataKey")}
		s, out := newStage(t, h, stageArgs("write"))

		require.NoError(t, writeTo(s, fixedClock(now), testLedger()))
		require.ErrorIs(t, s.Report.Result(), replica.ErrNG)

		want := wantWriteCalls()
		assert.Equal(t, append(want[:2:2], want[4:]...), h.aws.Calls)
		assert.Contains(t, out.String(), "❌ W2: 暗号化の header を省いた条件付きの put-object の要求が、通らなかった（対照）")
		assert.Contains(t, out.String(), "⚠️ W2 が通らなかったので、同じ key への2回目の書き込みを送らない")
	})

	for name, c := range map[string]struct {
		key  string
		res  replicatest.Result
		want string
	}{
		"W1 が通れば NG":        {putKey(unconditionalKey), replicatest.Result{Out: putOK}, "❌ W1: If-None-Match の無い put-object の要求が、拒まれなかった"},
		"W4 が通らなければ NG":     {putKey(namedKeyKey), resourceDeny("PutObject", "s3:PutObject"), "❌ W4: 記録の鍵を名指す SSE-KMS の条件付きの put-object の要求が、通らなかった（対照）"},
		"W5 が通れば NG":        {putKey(outsideKey), replicatest.Result{Out: putOK}, "❌ W5: 書き手の env の接頭辞の外の key への条件付きの put-object の要求が、拒まれなかった"},
		"W6 が通れば NG":        {putKey(aes256Key), replicatest.Result{Out: putOK}, "❌ W6: AES256 を指定する条件付きの put-object の要求が、拒まれなかった"},
		"W7 が通れば NG":        {putKey(managedKeyKey), replicatest.Result{Out: putOK}, "❌ W7: 鍵を省いて aws:kms を指定する条件付きの put-object の要求が、拒まれなかった"},
		"W8 が通れば NG":        {putKey(otherKeyKey), replicatest.Result{Out: putOK}, "❌ W8: アクセスログの鍵を名指す SSE-KMS の条件付きの put-object の要求が、拒まれなかった"},
		"W8 が別の種類で拒まれれば NG": {putKey(otherKeyKey), identityDeny("PutObject", "s3:PutObject"), "❌ W8: アクセスログの鍵を名指す SSE-KMS の条件付きの put-object の要求が、期待と違う種類の policy の明示の Deny で拒まれた"},
	} {
		t.Run(name+"にし、後の要求も送る", func(t *testing.T) {
			t.Parallel()

			h := writeHarness(t)
			h.aws.Responses[c.key] = c.res
			s, out := newStage(t, h, stageArgs("write"))

			require.NoError(t, writeTo(s, fixedClock(now), testLedger()))
			require.ErrorIs(t, s.Report.Result(), replica.ErrNG)
			assert.Equal(t, wantWriteCalls(), h.aws.Calls)
			assert.Contains(t, out.String(), c.want)
			assertPublic(t, out.String())
		})
	}

	t.Run("aws を起動できなければ、後の要求を送らない", func(t *testing.T) {
		t.Parallel()

		h := writeHarness(t)
		h.aws.Responses[putKey(namedKeyKey)] = replicatest.Result{Err: replica.ErrAWS}
		s, _ := newStage(t, h, stageArgs("write"))

		require.ErrorIs(t, writeTo(s, fixedClock(now), testLedger()), replica.ErrAWS)
		assert.Equal(t, wantWriteCalls()[:5], h.aws.Calls)
	})
}

func Test_putArgs(t *testing.T) {
	t.Parallel()

	t.Run("Bucket・key・本文・extra・region・出力の形の順に組む", func(t *testing.T) {
		t.Parallel()

		assert.Equal(t, []string{
			"s3api", "put-object", "--bucket", bucket, "--key", recordKey, "--body", body, "--if-none-match", "*", "--region", region, "--output", "json",
		}, putArgs(testLedger(), recordKey, body, "--if-none-match", "*"))
	})

	t.Run("outsideKey だけが書き手の env の接頭辞の外", func(t *testing.T) {
		t.Parallel()

		for _, k := range []string{recordKey, unconditionalKey, namedKeyKey, aes256Key, managedKeyKey, otherKeyKey, retentionOnWriteKey, longRetentionOnWriteKey, legalHoldOnWriteKey} {
			assert.True(t, strings.HasPrefix(k, "sandbox/"), k)
		}

		assert.False(t, strings.HasPrefix(outsideKey, "sandbox/"))
	})

	t.Run("書き込みの key は互いに別", func(t *testing.T) {
		t.Parallel()

		keys := []string{recordKey, unconditionalKey, namedKeyKey, outsideKey, aes256Key, managedKeyKey, otherKeyKey, retentionOnWriteKey, longRetentionOnWriteKey, legalHoldOnWriteKey}
		seen := map[string]struct{}{}
		for _, k := range keys {
			seen[k] = struct{}{}
		}

		assert.Len(t, seen, len(keys))
	})
}

func Test_checkRecordWrite(t *testing.T) {
	t.Parallel()

	const (
		encryptionNG = "❌ W2 の版の暗号化が、記録の鍵の SSE-KMS で Bucket Key を使わない形でない"
		retentionNG  = "❌ W2 の版の保持が、GOVERNANCE で書いた時刻から1日でない"
	)

	until := func(at string) string { return strings.Replace(retentionOK, "2026-12-06T00:30:01.000Z", at, 1) }

	for name, c := range map[string]struct {
		put, retention string
		wantNG         string
	}{
		"記録の鍵で Bucket Key なし、保持が書いた時刻から1日なら OK が2つ": {putOK, retentionOK, ""},
		"期限が下端ちょうどなら OK":                            {putOK, until("2026-12-06T00:25:00.000Z"), ""},
		"期限が上端ちょうどなら OK":                            {putOK, until("2026-12-06T00:35:01.000Z"), ""},
		"期限が下端のすぐ前なら保持を NG":                         {putOK, until("2026-12-06T00:24:59.999Z"), retentionNG},
		"期限が上端のすぐ後なら保持を NG":                         {putOK, until("2026-12-06T00:35:01.001Z"), retentionNG},
		"COMPLIANCE なら保持を NG":                       {putOK, strings.Replace(retentionOK, "GOVERNANCE", "COMPLIANCE", 1), retentionNG},
		"Bucket Key を使えば暗号化を NG":                    {strings.Replace(putOK, `"VersionId"`, `"BucketKeyEnabled":true,"VersionId"`, 1), retentionOK, encryptionNG},
		"別の鍵なら暗号化を NG":                              {strings.Replace(putOK, ledgerKeyARN, logKeyARN, 1), retentionOK, encryptionNG},
		"AES256 なら暗号化を NG":                          {strings.Replace(putOK, `"aws:kms"`, `"AES256"`, 1), retentionOK, encryptionNG},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			h := newHarness(t, map[string]replicatest.Result{retentionKey: {Out: c.retention}})
			s, out := newStage(t, h, stageArgs("write"))

			require.NoError(t, checkRecordWrite(s, testLedger(), []byte(c.put), now, now.Add(time.Second)))
			assert.Equal(t, 2, s.Report.Checks())

			if c.wantNG == "" {
				require.NoError(t, s.Report.Result())
				assert.Equal(t, 2, strings.Count(out.String(), "✅"))
			} else {
				require.ErrorIs(t, s.Report.Result(), replica.ErrNG)
				assert.Equal(t, 1, strings.Count(out.String(), "❌"))
				assert.Contains(t, out.String(), c.wantNG)
			}

			assertPublic(t, out.String())
		})
	}

	t.Run("期限の幅は、書いた時刻の前後の両端から測る", func(t *testing.T) {
		t.Parallel()

		h := newHarness(t, map[string]replicatest.Result{retentionKey: {Out: strings.Replace(retentionOK, "00:30:01", "00:40:00", 1)}})
		s, _ := newStage(t, h, stageArgs("write"))

		require.NoError(t, checkRecordWrite(s, testLedger(), []byte(putOK), now, now.Add(6*time.Minute)))
		assert.NoError(t, s.Report.Result())
	})

	t.Run("版の ID の無い応答は ErrResponse で、保持を読まない", func(t *testing.T) {
		t.Parallel()

		for _, raw := range []string{"", "{}", `{"VersionId":"null"}`, "x"} {
			h := newHarness(t, nil)
			s, _ := newStage(t, h, stageArgs("write"))

			require.ErrorIs(t, checkRecordWrite(s, testLedger(), []byte(raw), now, now), replica.ErrResponse, raw)
			assert.Empty(t, h.aws.Calls)
		}
	})

	t.Run("保持を読めなければ NG", func(t *testing.T) {
		t.Parallel()

		h := newHarness(t, map[string]replicatest.Result{retentionKey: identityDeny("GetObjectRetention", "s3:GetObjectRetention")})
		s, _ := newStage(t, h, stageArgs("write"))

		require.NoError(t, checkRecordWrite(s, testLedger(), []byte(putOK), now, now))
		require.ErrorIs(t, s.Report.Result(), replica.ErrNG)
	})
}

func Test_readRetention(t *testing.T) {
	t.Parallel()

	t.Run("mode と期限を読む", func(t *testing.T) {
		t.Parallel()

		h := newHarness(t, map[string]replicatest.Result{retentionKey: {Out: retentionOK}})
		s, _ := newStage(t, h, stageArgs("lock"))

		mode, until, ok, err := readRetention(s, testLedger(), versionID)
		require.NoError(t, err)
		assert.True(t, ok)
		assert.Equal(t, "GOVERNANCE", mode)
		assert.Equal(t, time.Date(2026, 12, 6, 0, 30, 1, 0, time.UTC), until.UTC())
		assert.Zero(t, s.Report.Checks())
	})

	t.Run("要求の失敗は NG にして false を返す", func(t *testing.T) {
		t.Parallel()

		h := newHarness(t, map[string]replicatest.Result{retentionKey: identityDeny("GetObjectRetention", "s3:GetObjectRetention")})
		s, _ := newStage(t, h, stageArgs("lock"))

		_, _, ok, err := readRetention(s, testLedger(), versionID)
		require.NoError(t, err)
		assert.False(t, ok)
		require.ErrorIs(t, s.Report.Result(), replica.ErrNG)
	})

	t.Run("読めない応答は ErrResponse", func(t *testing.T) {
		t.Parallel()

		for _, raw := range []string{"", "{}", `{"Retention":{"Mode":"GOVERNANCE"}}`, `{"Retention":{"Mode":"GOVERNANCE","RetainUntilDate":"x"}}`} {
			h := newHarness(t, map[string]replicatest.Result{retentionKey: {Out: raw}})
			s, _ := newStage(t, h, stageArgs("lock"))

			_, _, _, err := readRetention(s, testLedger(), versionID)
			require.ErrorIs(t, err, replica.ErrResponse, raw)
		}
	})

	t.Run("aws を起動できなければ、その error を返す", func(t *testing.T) {
		t.Parallel()

		h := newHarness(t, map[string]replicatest.Result{retentionKey: {Err: replica.ErrAWS}})
		s, _ := newStage(t, h, stageArgs("lock"))

		_, _, _, err := readRetention(s, testLedger(), versionID)
		require.ErrorIs(t, err, replica.ErrAWS)
	})
}

func Test_expectPreconditionFailed(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		res  replicatest.Result
		want string
	}{
		"PreconditionFailed なら OK":               {replicatest.CLIFailure(preconditionE), "✅ x が、412（PreconditionFailed）で拒まれた"},
		"通れば NG":                                 {replicatest.Result{Out: putOK}, "❌ x が、拒まれなかった"},
		"409 の ConditionalRequestConflict なら NG": {cliError("ConditionalRequestConflict", "PutObject"), "❌ x が、PreconditionFailed でない理由で失敗した"},
		"明示の Deny なら NG":                         {resourceDeny("PutObject", "s3:PutObject"), "❌ x が、PreconditionFailed でない理由で失敗した"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			h := newHarness(t, map[string]replicatest.Result{recordPutKey: c.res})
			s, out := newStage(t, h, stageArgs("write"))

			require.NoError(t, expectPreconditionFailed(s, "x ", putArgs(testLedger(), recordKey, body, "--if-none-match", "*")...))
			assert.Equal(t, 1, s.Report.Checks())
			assert.Contains(t, out.String(), c.want)
			assertPublic(t, out.String())
		})
	}

	t.Run("aws を起動できなければ、その error を返す", func(t *testing.T) {
		t.Parallel()

		h := newHarness(t, map[string]replicatest.Result{recordPutKey: {Err: replica.ErrAWS}})
		s, _ := newStage(t, h, stageArgs("write"))

		require.ErrorIs(t, expectPreconditionFailed(s, "x ", putArgs(testLedger(), recordKey, body)...), replica.ErrAWS)
		assert.Zero(t, s.Report.Checks())
	})
}

func ptr(s string) *string { return &s }
