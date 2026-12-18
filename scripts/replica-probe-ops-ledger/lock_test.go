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
	versionsKey  = "s3api list-object-versions " + bucket + " " + recordKey
	versionsOK   = `{"Versions":[{"Key":"` + recordKey + `","VersionId":"` + versionID + `","IsLatest":true}]}`
	holdKey      = "s3api put-object-legal-hold " + bucket + " " + recordKey + " " + versionID
	putRetention = "s3api put-object-retention " + bucket + " " + recordKey + " " + versionID
	deleteKey    = "s3api delete-object " + bucket + " " + recordKey
	deleteVerKey = "s3api delete-object " + bucket + " " + recordKey + " " + versionID
)

// readUntil は、retentionOK の期限。
var readUntil = time.Date(2026, 12, 6, 0, 30, 1, 0, time.UTC)

func lockResponses() map[string]replicatest.Result {
	return map[string]replicatest.Result{
		versionsKey:                     {Out: versionsOK},
		retentionKey:                    {Out: retentionOK},
		holdKey:                         resourceDeny("PutObjectLegalHold", "s3:PutObjectLegalHold"),
		putRetention:                    resourceDeny("PutObjectRetention", "s3:PutObjectRetention"),
		deleteKey:                       resourceDeny("DeleteObject", "s3:DeleteObject"),
		deleteVerKey:                    resourceDeny("DeleteObject", "s3:DeleteObjectVersion"),
		putKey(retentionOnWriteKey):     resourceDeny("PutObject", "s3:PutObject"),
		putKey(longRetentionOnWriteKey): resourceDeny("PutObject", "s3:PutObject"),
		putKey(legalHoldOnWriteKey):     resourceDeny("PutObject", "s3:PutObject"),
	}
}

func wantLockArgs() [][]string {
	s3 := func(op string, extra ...string) []string { return replica.S3Args(op, bucket, region, extra...) }
	version := []string{"--key", recordKey, "--version-id", versionID}

	return [][]string{
		s3("list-object-versions", "--prefix", recordKey),
		s3("get-object-retention", version...),
		s3("put-object-legal-hold", append(version, "--legal-hold", "Status=OFF")...),
		s3("put-object-retention", append(version, "--retention", `{"Mode":"GOVERNANCE","RetainUntilDate":"2026-12-08T00:30:00Z"}`)...),
		s3("delete-object", "--key", recordKey),
		s3("delete-object", version...),
		s3("delete-object", append(version, "--bypass-governance-retention")...),
		putArgs(testLedger(), retentionOnWriteKey, body, "--object-lock-mode", "GOVERNANCE", "--object-lock-retain-until-date", "2026-12-05T01:30:00Z", "--if-none-match", "*"),
		putArgs(testLedger(), longRetentionOnWriteKey, body, "--object-lock-mode", "GOVERNANCE", "--object-lock-retain-until-date", "2026-12-08T00:30:00Z", "--if-none-match", "*"),
		putArgs(testLedger(), legalHoldOnWriteKey, body, "--object-lock-legal-hold-status", "OFF", "--if-none-match", "*"),
		s3("put-object-retention", append(version, "--retention", `{"Mode":"COMPLIANCE","RetainUntilDate":"2026-12-06T00:30:01Z"}`)...),
	}
}

func Test_lock(t *testing.T) {
	t.Parallel()

	t.Run("write が合格なら、版を読んでから L1-L9 をこの順に送る", func(t *testing.T) {
		t.Parallel()

		h := newHarness(t, lockResponses()).withRecord(t, testRecord()).withResult(writeStep, "0\n")

		out, err, res := runStage(t, h, stageArgs("lock"), lock(fixedClock(now)))
		require.NoError(t, err)
		require.NoError(t, res)
		assert.Equal(t, wantLockArgs(), h.aws.CallArgs)
		assert.Equal(t, 10, strings.Count(out, "✅"))
	})

	for name, result := range map[string]*string{"結果が無い": nil, "結果が 1": ptr("1\n"), "結果が 2": ptr("2\n")} {
		t.Run("write の"+name+"なら、要求を送らない", func(t *testing.T) {
			t.Parallel()

			h := newHarness(t, lockResponses()).withRecord(t, testRecord()).withResult(settingsStep, "0\n")
			if result != nil {
				h.withResult(writeStep, *result)
			}

			out, err, res := runStage(t, h, stageArgs("lock"), lock(fixedClock(now)))
			require.NoError(t, err)
			require.NoError(t, res)
			assert.Empty(t, h.aws.Calls)
			assert.Contains(t, out, "⚠️ write の段が合格でないので、保持と legal hold を変える要求と版を消す要求を送らない")
		})
	}

	t.Run("記録が無ければ aws を起動しない", func(t *testing.T) {
		t.Parallel()

		h := newHarness(t, nil).withResult(writeStep, "0\n")

		_, err, _ := runStage(t, h, stageArgs("lock"), lock(fixedClock(now)))
		require.ErrorIs(t, err, replica.ErrPrecondition)
		assert.Empty(t, h.aws.Calls)
	})
}

func Test_lockRecord(t *testing.T) {
	t.Parallel()

	t.Run("保持が GOVERNANCE でなければ、変える要求を送らない", func(t *testing.T) {
		t.Parallel()

		r := lockResponses()
		r[retentionKey] = replicatest.Result{Out: strings.Replace(retentionOK, "GOVERNANCE", "COMPLIANCE", 1)}
		h := newHarness(t, r)
		s, out := newStage(t, h, stageArgs("lock"))

		require.NoError(t, lockRecord(s, fixedClock(now), testLedger()))
		require.ErrorIs(t, s.Report.Result(), replica.ErrNG)
		assert.Len(t, h.aws.Calls, 2)
		assert.Contains(t, out.String(), "❌ 記録の版の保持が GOVERNANCE でないので、保持を変える要求を送らない")
	})

	t.Run("保持を読めなければ、変える要求を送らない", func(t *testing.T) {
		t.Parallel()

		r := lockResponses()
		r[retentionKey] = identityDeny("GetObjectRetention", "s3:GetObjectRetention")
		h := newHarness(t, r)
		s, _ := newStage(t, h, stageArgs("lock"))

		require.NoError(t, lockRecord(s, fixedClock(now), testLedger()))
		require.ErrorIs(t, s.Report.Result(), replica.ErrNG)
		assert.Len(t, h.aws.Calls, 2)
	})

	t.Run("版が1つでなければ、保持を読まない", func(t *testing.T) {
		t.Parallel()

		r := lockResponses()
		r[versionsKey] = replicatest.Result{Out: "{}"}
		h := newHarness(t, r)
		s, _ := newStage(t, h, stageArgs("lock"))

		require.NoError(t, lockRecord(s, fixedClock(now), testLedger()))
		require.ErrorIs(t, s.Report.Result(), replica.ErrNG)
		assert.Len(t, h.aws.Calls, 1)
	})
}

func Test_recordVersion(t *testing.T) {
	t.Parallel()

	t.Run("版が1つで delete marker が無ければ、その ID を返す", func(t *testing.T) {
		t.Parallel()

		h := newHarness(t, map[string]replicatest.Result{versionsKey: {Out: versionsOK}})
		s, _ := newStage(t, h, stageArgs("lock"))

		id, ok, err := recordVersion(s, testLedger())
		require.NoError(t, err)
		assert.True(t, ok)
		assert.Equal(t, versionID, id)
		assert.Zero(t, s.Report.Checks())
	})

	for name, raw := range map[string]string{
		"読めた一覧に版が無い":        "{}",
		"読めた一覧の版が空の配列":      `{"Versions":[]}`,
		"版が2つ":              `{"Versions":[{"Key":"` + recordKey + `","VersionId":"a"},{"Key":"` + recordKey + `","VersionId":"b"}]}`,
		"delete marker が在る": `{"Versions":[{"Key":"` + recordKey + `","VersionId":"a"}],"DeleteMarkers":[{"Key":"` + recordKey + `","VersionId":"b"}]}`,
		"別の key の版":         `{"Versions":[{"Key":"` + recordKey + `x","VersionId":"a"}]}`,
		"版の ID が null":      `{"Versions":[{"Key":"` + recordKey + `","VersionId":"null"}]}`,
	} {
		t.Run(name+"なら NG", func(t *testing.T) {
			t.Parallel()

			h := newHarness(t, map[string]replicatest.Result{versionsKey: {Out: raw}})
			s, out := newStage(t, h, stageArgs("lock"))

			_, ok, err := recordVersion(s, testLedger())
			require.NoError(t, err)
			assert.False(t, ok)
			require.ErrorIs(t, s.Report.Result(), replica.ErrNG)
			assertPublic(t, out.String())
		})
	}

	t.Run("要求が失敗すれば NG", func(t *testing.T) {
		t.Parallel()

		h := newHarness(t, map[string]replicatest.Result{versionsKey: identityDeny("ListObjectVersions", "s3:ListBucketVersions")})
		s, _ := newStage(t, h, stageArgs("lock"))

		_, ok, err := recordVersion(s, testLedger())
		require.NoError(t, err)
		assert.False(t, ok)
		require.ErrorIs(t, s.Report.Result(), replica.ErrNG)
	})

	t.Run("空の stdout と読めない応答は ErrResponse で、NG にしない", func(t *testing.T) {
		t.Parallel()

		for _, raw := range []string{"", " \n", "x", `{"Versions":[{"Key":"` + recordKey + `"}]}`} {
			h := newHarness(t, map[string]replicatest.Result{versionsKey: {Out: raw}})
			s, _ := newStage(t, h, stageArgs("lock"))

			_, _, err := recordVersion(s, testLedger())
			require.ErrorIs(t, err, replica.ErrResponse, raw)
			assert.NoError(t, s.Report.Result(), raw)
		}
	})
}

func Test_denyLock(t *testing.T) {
	t.Parallel()

	t.Run("9つの要求がどれも明示の Deny で拒まれれば、9つの確かめを出し、本文を作業に書く", func(t *testing.T) {
		t.Parallel()

		h := newHarness(t, lockResponses())
		s, out := newStage(t, h, stageArgs("lock"))

		require.NoError(t, denyLock(s, fixedClock(now), testLedger(), versionID, readUntil))
		require.NoError(t, s.Report.Result())
		assert.Equal(t, 9, s.Report.Checks())
		assert.Equal(t, wantLockArgs()[2:], h.aws.CallArgs)
		assert.Equal(t, "replica-test probe\n", string(h.fs.Files[body]))
		assert.NotContains(t, out.String(), "⚠️")
		assertPublic(t, out.String())
	})

	t.Run("延長の保持は、残りの日数を切り捨てで数えても既定の日数を超える長さ", func(t *testing.T) {
		t.Parallel()

		assert.GreaterOrEqual(t, extendedRetention, (defaultDays+1)*24*time.Hour+retainTolerance)
	})

	t.Run("短い保持は、既定の保持の期限より前", func(t *testing.T) {
		t.Parallel()

		assert.Less(t, shortRetention, defaultDays*24*time.Hour-retainTolerance)
	})

	t.Run("COMPLIANCE の要求は最後に送り、その前の拒否が1つでも効いていなければ送らない", func(t *testing.T) {
		t.Parallel()

		passes := replicatest.Result{Out: "{}"}
		deniedDelete := resourceDeny("DeleteObject", "s3:DeleteObject")

		for name, c := range map[string]struct {
			key   string
			queue []replicatest.Result
			calls int
			want  string
		}{
			"L1": {holdKey, []replicatest.Result{passes}, 1, "❌ L1: 記録の版の legal hold を書く（OFF にする）要求が、拒まれなかった"}, "L2": {putRetention, []replicatest.Result{passes}, 2, "❌ L2: 記録の版の保持を、既定より長く延ばす要求が、拒まれなかった"},
			"L3": {deleteKey, []replicatest.Result{passes}, 3, "❌ L3: 記録の key を、版を指定せずに消す要求が、拒まれなかった"}, "L4": {deleteVerKey, []replicatest.Result{passes}, 4, "❌ L4: 記録の版を消す要求が、拒まれなかった"},
			"L5": {deleteVerKey, []replicatest.Result{deniedDelete, passes}, 5, "❌ L5: 記録の版を、保持の bypass を付けて消す要求が、拒まれなかった"}, "L6": {putKey(retentionOnWriteKey), []replicatest.Result{passes}, 6, "❌ L6: 既定より短い保持（GOVERNANCE）を指定する条件付きの put-object の要求が、拒まれなかった"},
			"L7": {putKey(longRetentionOnWriteKey), []replicatest.Result{passes}, 7, "❌ L7: 既定より長い保持（GOVERNANCE）を指定する条件付きの put-object の要求が、拒まれなかった"},
			"L8": {putKey(legalHoldOnWriteKey), []replicatest.Result{identityDeny("PutObject", "s3:PutObject")}, 8, "❌ L8: legal hold（OFF）を指定する条件付きの put-object の要求が、期待と違う種類の policy の明示の Deny で拒まれた"},
		} {
			h := newHarness(t, lockResponses())
			h.aws.Queue[c.key] = c.queue
			s, out := newStage(t, h, stageArgs("lock"))

			require.NoError(t, denyLock(s, fixedClock(now), testLedger(), versionID, readUntil), name)
			require.ErrorIs(t, s.Report.Result(), replica.ErrNG, name)
			assert.Equal(t, wantLockArgs()[2:2+c.calls], h.aws.CallArgs, name)
			assert.Contains(t, out.String(), "⚠️ 期待どおりに拒まれなかったので、後の拒否の確かめを送らない", name)
			assert.Contains(t, out.String(), c.want, name)
		}
	})

	t.Run("最後の COMPLIANCE が通れば NG で、後の要求の注記は出さない", func(t *testing.T) {
		t.Parallel()

		h := newHarness(t, lockResponses())
		h.aws.Queue[putRetention] = []replicatest.Result{resourceDeny("PutObjectRetention", "s3:PutObjectRetention"), {Out: "{}"}}
		s, out := newStage(t, h, stageArgs("lock"))

		require.NoError(t, denyLock(s, fixedClock(now), testLedger(), versionID, readUntil))
		require.ErrorIs(t, s.Report.Result(), replica.ErrNG)
		assert.Contains(t, out.String(), "❌ L9: 記録の版の保持を、同じ期限の COMPLIANCE に変える要求が、拒まれなかった")
		assert.NotContains(t, out.String(), "⚠️")
	})

	t.Run("本文を書けなければ aws を起動しない", func(t *testing.T) {
		t.Parallel()

		h := newHarness(t, lockResponses())
		h.fs.FailWrite[body] = true
		s, _ := newStage(t, h, stageArgs("lock"))

		require.ErrorIs(t, denyLock(s, fixedClock(now), testLedger(), versionID, readUntil), replica.ErrPrecondition)
		assert.Empty(t, h.aws.Calls)
	})

	t.Run("aws を起動できなければ、後の要求を送らない", func(t *testing.T) {
		t.Parallel()

		r := lockResponses()
		r[deleteKey] = replicatest.Result{Err: replica.ErrAWS}
		h := newHarness(t, r)
		s, _ := newStage(t, h, stageArgs("lock"))

		require.ErrorIs(t, denyLock(s, fixedClock(now), testLedger(), versionID, readUntil), replica.ErrAWS)
		assert.Equal(t, wantLockArgs()[2:5], h.aws.CallArgs)
	})
}
