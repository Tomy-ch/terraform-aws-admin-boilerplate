package main

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"terraform-aws-boilerplate/scripts/lib/replica"
	"terraform-aws-boilerplate/scripts/lib/replica/replicatest"
)

const (
	httpEndpoint = "http://s3." + region + ".amazonaws.com"
	lockOK       = `{"ObjectLockConfiguration":{"ObjectLockEnabled":"Enabled","Rule":{"DefaultRetention":{"Mode":"GOVERNANCE","Days":1}}}}`
	encryptionOK = `{"ServerSideEncryptionConfiguration":{"Rules":[{"ApplyServerSideEncryptionByDefault":{"SSEAlgorithm":"aws:kms","KMSMasterKeyID":"` +
		ledgerKeyARN + `"},"BucketKeyEnabled":false}]}}`

	lockKey       = "s3api get-object-lock-configuration " + bucket
	encryptionKey = "s3api get-bucket-encryption " + bucket
	httpListKey   = "s3api list-objects-v2 " + bucket + " " + httpEndpoint
	httpsListKey  = "s3api list-objects-v2 " + bucket
)

// settingsResponses は、設定と拒否が期待どおりの応答。
func settingsResponses() map[string]replicatest.Result {
	return map[string]replicatest.Result{
		lockKey:       {Out: lockOK},
		encryptionKey: {Out: encryptionOK},
		httpListKey:   resourceDeny("ListObjectsV2", "s3:ListBucket"),
		httpsListKey:  {Out: "{}"},
	}
}

func wantSettingsCalls() []string {
	return []string{
		"s3api get-object-lock-configuration --bucket " + bucket + tail,
		"s3api get-bucket-encryption --bucket " + bucket + tail,
		"s3api list-objects-v2 --bucket " + bucket + " --max-keys 1 --endpoint-url " + httpEndpoint + tail,
		"s3api list-objects-v2 --bucket " + bucket + " --max-keys 1" + tail,
	}
}

func Test_settings(t *testing.T) {
	t.Parallel()

	t.Run("Object Lock・既定の暗号化・TLS の拒否と対照を、この順に確かめる", func(t *testing.T) {
		t.Parallel()

		h := newHarness(t, settingsResponses()).withRecord(t, testRecord())

		out, err, res := runStage(t, h, stageArgs("settings"), settings)
		require.NoError(t, err)
		require.NoError(t, res)
		assert.Equal(t, 4, strings.Count(out, "✅"))
		assert.Equal(t, wantSettingsCalls(), h.aws.Calls)
	})

	t.Run("http の要求が拒まれなければ NG", func(t *testing.T) {
		t.Parallel()

		r := settingsResponses()
		r[httpListKey] = replicatest.Result{Out: "{}"}
		h := newHarness(t, r).withRecord(t, testRecord())

		out, err, res := runStage(t, h, stageArgs("settings"), settings)
		require.NoError(t, err)
		require.ErrorIs(t, res, replica.ErrNG)
		assert.Contains(t, out, "❌ TLS でない（http の endpoint の）list-objects-v2 の要求が、拒まれなかった")
	})

	t.Run("http の要求が identity-based policy で拒まれても NG", func(t *testing.T) {
		t.Parallel()

		r := settingsResponses()
		r[httpListKey] = identityDeny("ListObjectsV2", "s3:ListBucket")
		h := newHarness(t, r).withRecord(t, testRecord())

		_, err, res := runStage(t, h, stageArgs("settings"), settings)
		require.NoError(t, err)
		require.ErrorIs(t, res, replica.ErrNG)
	})

	t.Run("https の対照が通らなければ NG", func(t *testing.T) {
		t.Parallel()

		r := settingsResponses()
		r[httpsListKey] = identityDeny("ListObjectsV2", "s3:ListBucket")
		h := newHarness(t, r).withRecord(t, testRecord())

		_, err, res := runStage(t, h, stageArgs("settings"), settings)
		require.NoError(t, err)
		require.ErrorIs(t, res, replica.ErrNG)
	})

	t.Run("記録が無ければ aws を起動しない", func(t *testing.T) {
		t.Parallel()

		h := newHarness(t, nil)

		_, err, _ := runStage(t, h, stageArgs("settings"), settings)
		require.ErrorIs(t, err, replica.ErrPrecondition)
		assert.Empty(t, h.aws.Calls)
	})

	t.Run("鍵の ARN を読めない記録なら aws を起動しない", func(t *testing.T) {
		t.Parallel()

		rec := testRecord()
		rec.Outputs["access_log_kms_key_arn"] = "x"
		h := newHarness(t, nil).withRecord(t, rec)

		_, err, _ := runStage(t, h, stageArgs("settings"), settings)
		require.ErrorIs(t, err, replica.ErrRecord)
		assert.Empty(t, h.aws.Calls)
	})

	t.Run("aws を起動できなければ、後の要求を送らない", func(t *testing.T) {
		t.Parallel()

		r := settingsResponses()
		r[encryptionKey] = replicatest.Result{Err: replica.ErrAWS}
		h := newHarness(t, r).withRecord(t, testRecord())

		_, err, _ := runStage(t, h, stageArgs("settings"), settings)
		require.ErrorIs(t, err, replica.ErrAWS)
		assert.Equal(t, wantSettingsCalls()[:2], h.aws.Calls)
	})
}

func Test_checkObjectLock(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		res  replicatest.Result
		want bool
	}{
		"GOVERNANCE・1日なら OK": {replicatest.Result{Out: lockOK}, true},
		"COMPLIANCE なら NG":   {replicatest.Result{Out: strings.Replace(lockOK, "GOVERNANCE", "COMPLIANCE", 1)}, false},
		"2日なら NG":            {replicatest.Result{Out: strings.Replace(lockOK, `"Days":1`, `"Days":2`, 1)}, false},
		"Years で書かれていれば NG":  {replicatest.Result{Out: strings.Replace(lockOK, `"Days":1`, `"Days":1,"Years":1`, 1)}, false},
		"有効でなければ NG":         {replicatest.Result{Out: strings.Replace(lockOK, "Enabled", "Disabled", 1)}, false},
		"既定の保持が無ければ NG":      {replicatest.Result{Out: `{"ObjectLockConfiguration":{"ObjectLockEnabled":"Enabled"}}`}, false},
		"設定を読めなければ NG":       {cliError("ObjectLockConfigurationNotFoundError", "GetObjectLockConfiguration"), false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			h := newHarness(t, map[string]replicatest.Result{lockKey: c.res})
			s, out := newStage(t, h, stageArgs("settings"))

			require.NoError(t, checkObjectLock(s, testLedger()))
			assert.Equal(t, 1, s.Report.Checks())
			if c.want {
				require.NoError(t, s.Report.Result())
			} else {
				require.ErrorIs(t, s.Report.Result(), replica.ErrNG)
			}
			assertPublic(t, out.String())
		})
	}

	t.Run("読めない応答は ErrResponse", func(t *testing.T) {
		t.Parallel()

		for _, raw := range []string{"", "[]", "{}", "x"} {
			h := newHarness(t, map[string]replicatest.Result{lockKey: {Out: raw}})
			s, _ := newStage(t, h, stageArgs("settings"))

			require.ErrorIs(t, checkObjectLock(s, testLedger()), replica.ErrResponse, raw)
		}
	})
}

func Test_checkEncryption(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		res  replicatest.Result
		want bool
	}{
		"記録の鍵の SSE-KMS で Bucket Key なしなら OK": {replicatest.Result{Out: encryptionOK}, true},
		"BucketKeyEnabled の欄が無くても OK":        {replicatest.Result{Out: strings.Replace(encryptionOK, `,"BucketKeyEnabled":false`, "", 1)}, true},
		"Bucket Key を使えば NG":                 {replicatest.Result{Out: strings.Replace(encryptionOK, `"BucketKeyEnabled":false`, `"BucketKeyEnabled":true`, 1)}, false},
		"別の鍵なら NG":                           {replicatest.Result{Out: strings.Replace(encryptionOK, ledgerKeyARN, logKeyARN, 1)}, false},
		"AES256 なら NG":                       {replicatest.Result{Out: strings.Replace(encryptionOK, "aws:kms", "AES256", 1)}, false},
		"ルールが2つなら NG":                        {replicatest.Result{Out: strings.Replace(encryptionOK, `"Rules":[{`, `"Rules":[{"BucketKeyEnabled":false},{`, 1)}, false},
		"ルールが無ければ NG":                        {replicatest.Result{Out: `{"ServerSideEncryptionConfiguration":{"Rules":[]}}`}, false},
		"設定を読めなければ NG":                       {identityDeny("GetBucketEncryption", "s3:GetEncryptionConfiguration"), false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			h := newHarness(t, map[string]replicatest.Result{encryptionKey: c.res})
			s, out := newStage(t, h, stageArgs("settings"))

			require.NoError(t, checkEncryption(s, testLedger()))
			assert.Equal(t, 1, s.Report.Checks())
			if c.want {
				require.NoError(t, s.Report.Result())
			} else {
				require.ErrorIs(t, s.Report.Result(), replica.ErrNG)
			}
			assertPublic(t, out.String())
		})
	}

	t.Run("読めない応答は ErrResponse", func(t *testing.T) {
		t.Parallel()

		for _, raw := range []string{"", "{}", "x"} {
			h := newHarness(t, map[string]replicatest.Result{encryptionKey: {Out: raw}})
			s, _ := newStage(t, h, stageArgs("settings"))

			require.ErrorIs(t, checkEncryption(s, testLedger()), replica.ErrResponse, raw)
		}
	})
}
