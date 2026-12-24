package main

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	oslListPlan    = "secret list --repo " + testRepo + " --env dev-ops-plan --json name,updatedAt"
	oslListVerify  = "secret list --repo " + testRepo + " --env dev-ops-verify --json name,updatedAt"
	oslSetPlan     = "secret set OPS_LEDGER_BUCKET --repo " + testRepo + " --env dev-ops-plan"
	oslSetVerify   = "secret set OPS_LEDGER_BUCKET --repo " + testRepo + " --env dev-ops-verify"
	oslSetVerifyKy = "secret set OPS_LEDGER_KEY_ARN --repo " + testRepo + " --env dev-ops-verify"
	oslBucketOld   = `[{"name":"OPS_LEDGER_BUCKET","updatedAt":"2026-01-01T00:00:00Z"}]`
	oslBucketNew   = `[{"name":"OPS_LEDGER_BUCKET","updatedAt":"2026-11-26T00:00:00Z"}]`
	oslBothNew     = `[{"name":"OPS_LEDGER_BUCKET","updatedAt":"2026-11-26T00:00:00Z"},{"name":"OPS_LEDGER_KEY_ARN","updatedAt":"2026-11-26T00:00:00Z"}]`
	oslEnvironment = `[{"name":"dev-ops-plan"},{"name":"dev-ops-verify"},{"name":"dev-ops-approve"},{"name":"dev-plan"}]`
)

func oslOptions(envs string) options {
	o := testOptions()
	o.environments = envs
	o.repo = testRepo
	o.getenv = func(string) string { return "" }
	o.readFile = readFiles(map[string]string{environmentsFile: oslEnvironment})

	return o
}

func oslAWS(t *testing.T, describe awsResult) *fakeAWS {
	t.Helper()

	return newFakeAWS(t, map[string]awsResult{callerIdentity: callerOf(auditLA), oplDescribe: describe})
}

func oslEnabled() awsResult {
	return ok(`{"KeyMetadata":{"Arn":"` + oplKeyARN + `","KeyState":"Enabled"}}`)
}

func Test_opsLedgerSecrets(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("Bucket はすべての ops の environment に、鍵の ARN は照合の environment にだけ置く", func(t *testing.T) {
			t.Parallel()
			got, err := opsLedgerSecrets([]string{"dev-ops-plan", "dev-ops-apply", "log-archive-ops-verify"}, "b", "k")
			require.NoError(t, err)
			assert.Equal(t, []opsSecret{
				{env: "dev-ops-plan", name: opsLedgerBucketVar, value: "b"},
				{env: "dev-ops-apply", name: opsLedgerBucketVar, value: "b"},
				{env: "log-archive-ops-verify", name: opsLedgerBucketVar, value: "b"},
				{env: "log-archive-ops-verify", name: opsLedgerKeyVar, value: "k"},
			}, got)
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("ops の role でない environment は errNotOpsEnvironment", func(t *testing.T) {
			t.Parallel()
			for _, e := range []string{"dev-plan", "dev-ops-approve", "x"} {
				_, err := opsLedgerSecrets([]string{"dev-ops-plan", e}, "b", "k")
				require.ErrorIs(t, err, errNotOpsEnvironment, e)
				assert.Contains(t, err.Error(), e)
			}
		})
	})
}

func Test_readOpsLedgerKey(t *testing.T) {
	t.Parallel()

	names := opsLedgerNamesOf(testProject, testRegion, auditCaller{account: auditLA, partition: "aws"})

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("alias が指す、資格情報のアカウントの Enabled の鍵の ARN を返す", func(t *testing.T) {
			t.Parallel()
			got, err := readOpsLedgerKey(testClient(oslAWS(t, oslEnabled())), names)
			require.NoError(t, err)
			assert.Equal(t, oplKeyARN, got)
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("alias が無ければ errPrecondition", func(t *testing.T) {
			t.Parallel()
			_, err := readOpsLedgerKey(testClient(oslAWS(t, fail(t, "An error occurred (NotFoundException) when calling the DescribeKey operation"))), names)
			require.ErrorIs(t, err, errPrecondition)
			assert.Contains(t, err.Error(), "PROFILE が log-archive のものか")
		})

		t.Run("別のアカウントの鍵か、ARN の無い応答は errAWSResponse", func(t *testing.T) {
			t.Parallel()
			for _, body := range []string{
				`{"KeyMetadata":{"Arn":"arn:aws:kms:` + testRegion + `:999999999999:key/1","KeyState":"Enabled"}}`,
				`{"KeyMetadata":{"Arn":"` + names.keyARNPrefix + `","KeyState":"Enabled"}}`,
				`{}`,
			} {
				_, err := readOpsLedgerKey(testClient(oslAWS(t, ok(body))), names)
				require.ErrorIs(t, err, errAWSResponse, body)
			}
		})

		t.Run("Enabled でない鍵は errPrecondition", func(t *testing.T) {
			t.Parallel()
			_, err := readOpsLedgerKey(testClient(oslAWS(t, ok(`{"KeyMetadata":{"Arn":"`+oplKeyARN+`","KeyState":"PendingDeletion"}}`))), names)
			require.ErrorIs(t, err, errPrecondition)
			assert.Contains(t, err.Error(), "PendingDeletion")
		})

		t.Run("読み取りの失敗は操作の名前だけを出す", func(t *testing.T) {
			t.Parallel()
			_, err := readOpsLedgerKey(testClient(oslAWS(t, fail(t, "An error occurred (AccessDeniedException) when calling the DescribeKey operation: arn:aws:iam::"+auditLA+":role/x"))), names)
			require.ErrorIs(t, err, errAWSFailed)
			assert.NotContains(t, err.Error(), auditLA)
		})
	})
}

func Test_setOpsLedgerSecrets(t *testing.T) {
	t.Parallel()

	world := func(t *testing.T) *fakeGH {
		t.Helper()

		return &fakeGH{t: t,
			responses: map[string]awsResult{oslListPlan: ok(oslBucketOld), oslListVerify: ok(`[]`), oslSetVerify: ok(""), oslSetVerifyKy: ok(""), oslSetPlan: ok("")},
			after: map[string]map[string]awsResult{
				oslSetVerify:   {oslListVerify: ok(oslBucketNew)},
				oslSetVerifyKy: {oslListVerify: ok(oslBothNew)},
				oslSetPlan:     {oslListPlan: ok(oslBucketNew)},
			},
		}
	}

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("無い secret だけを、値を標準入力で渡して置き、値を出力にも引数にも出さない", func(t *testing.T) {
			t.Parallel()
			g := world(t)
			term, out := tty("tabp\n")
			require.NoError(t, setOpsLedgerSecrets(oslOptions("dev-ops-plan,dev-ops-verify"), testClient(oslAWS(t, oslEnabled())), term, g.fn()))
			assert.Equal(t, []string{oslListPlan, oslListVerify, oslListVerify, oslSetVerify, oslListVerify, oslSetVerifyKy, oslListVerify}, g.calls)
			assert.Equal(t, oplBucket, g.stdins[3])
			assert.Equal(t, oplKeyARN, g.stdins[5])
			assert.NotContains(t, strings.Join(g.calls, " "), auditLA)
			assert.NotContains(t, out.String(), auditLA)
			assert.Contains(t, out.String(), "dev-ops-plan: OPS_LEDGER_BUCKET 在る（更新 2026-01-01 00:00:00。値は読めないので確かめていない）。書かない（置き直すなら REPLACE=1）")
			assert.Contains(t, out.String(), "置くもの: リポジトリ acme/infra の dev-ops-verify に OPS_LEDGER_KEY_ARN")
			assert.Contains(t, out.String(), "✅ dev-ops-verify に OPS_LEDGER_BUCKET を置きました")
		})

		t.Run("-replace なら在るものも置き直す", func(t *testing.T) {
			t.Parallel()
			g := world(t)
			o := oslOptions("dev-ops-plan")
			o.replace = true
			term, out := tty("tabp\n")
			require.NoError(t, setOpsLedgerSecrets(o, testClient(oslAWS(t, oslEnabled())), term, g.fn()))
			assert.Equal(t, []string{oslListPlan, oslSetPlan, oslListPlan}, g.calls)
			assert.Contains(t, out.String(), "置き直す")
		})

		t.Run("すべて在れば、確認を求めず書かない", func(t *testing.T) {
			t.Parallel()
			g := world(t)
			term, out := tty("")
			require.NoError(t, setOpsLedgerSecrets(oslOptions("dev-ops-plan"), testClient(oslAWS(t, oslEnabled())), term, g.fn()))
			assert.Equal(t, []string{oslListPlan}, g.calls)
			assert.Contains(t, out.String(), "書き込みません")
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("ops でない environment は、AWS と gh を呼ばずに errNotOpsEnvironment", func(t *testing.T) {
			t.Parallel()
			g := &fakeGH{t: t}
			f := oslAWS(t, oslEnabled())
			term, _ := tty("tabp\n")
			require.ErrorIs(t, setOpsLedgerSecrets(oslOptions("dev-ops-approve"), testClient(f), term, g.fn()), errNotOpsEnvironment)
			assert.Empty(t, g.calls)
			assert.Empty(t, f.ops())
		})

		t.Run("宛先を変える環境変数が在れば書かない", func(t *testing.T) {
			t.Parallel()
			o := oslOptions("dev-ops-plan")
			o.getenv = func(k string) string { return map[string]string{"GH_REPO": "x/y"}[k] }
			term, _ := tty("tabp\n")
			require.ErrorIs(t, setOpsLedgerSecrets(o, testClient(oslAWS(t, oslEnabled())), term, (&fakeGH{t: t}).fn()), errPrecondition)
		})

		t.Run("鍵を読めなければ gh を呼ばない", func(t *testing.T) {
			t.Parallel()
			g := &fakeGH{t: t}
			term, _ := tty("tabp\n")
			err := setOpsLedgerSecrets(oslOptions("dev-ops-plan"), testClient(oslAWS(t, ok(`{"KeyMetadata":{"Arn":"`+oplKeyARN+`","KeyState":"Disabled"}}`))), term, g.fn())
			require.ErrorIs(t, err, errPrecondition)
			assert.Empty(t, g.calls)
		})

		t.Run("確認で project の名前を打たなければ書かない", func(t *testing.T) {
			t.Parallel()
			g := world(t)
			term, _ := tty("no\n")
			require.ErrorIs(t, setOpsLedgerSecrets(oslOptions("dev-ops-verify"), testClient(oslAWS(t, oslEnabled())), term, g.fn()), errNotConfirmed)
			assert.NotContains(t, strings.Join(g.calls, "\n"), "secret set")
		})

		t.Run("端末でなければ errNotTerminal で書かない", func(t *testing.T) {
			t.Parallel()
			g := world(t)
			require.ErrorIs(t, setOpsLedgerSecrets(oslOptions("dev-ops-verify"), testClient(oslAWS(t, oslEnabled())), newTerminal(strings.NewReader("tabp\n"), &bytes.Buffer{}, false), g.fn()), errNotTerminal)
			assert.NotContains(t, strings.Join(g.calls, "\n"), "secret set")
		})

		t.Run("置いた後に更新日時が新しくならなければ失敗する", func(t *testing.T) {
			t.Parallel()
			g := world(t)
			delete(g.after, oslSetPlan)
			o := oslOptions("dev-ops-plan")
			o.replace = true
			o.sleep = func(time.Duration) {}
			term, _ := tty("tabp\n")
			err := setOpsLedgerSecrets(o, testClient(oslAWS(t, oslEnabled())), term, g.fn())
			require.ErrorIs(t, err, errAWSResponse)
			assert.Contains(t, err.Error(), "置いた後に dev-ops-plan の OPS_LEDGER_BUCKET の更新を読めません")
		})
	})
}

func Test_opsSecretTargets(t *testing.T) {
	t.Parallel()

	t.Run("正常系", func(t *testing.T) {
		t.Parallel()

		t.Run("無いものと、-replace のときの在るものを、書く前の更新日時とともに返す", func(t *testing.T) {
			t.Parallel()
			g := &fakeGH{t: t, responses: map[string]awsResult{oslListPlan: ok(oslBucketOld), oslListVerify: ok(`[]`)}}
			secrets := []opsSecret{{env: "dev-ops-plan", name: opsLedgerBucketVar}, {env: "dev-ops-verify", name: opsLedgerBucketVar}}
			term, _ := tty("")
			got, before, err := opsSecretTargets(oslOptions(""), term, g.fn(), secrets)
			require.NoError(t, err)
			assert.Equal(t, secrets[1:], got)
			assert.Equal(t, []*time.Time{nil}, before)

			o := oslOptions("")
			o.replace = true
			got, before, err = opsSecretTargets(o, term, g.fn(), secrets)
			require.NoError(t, err)
			assert.Equal(t, secrets, got)
			require.Len(t, before, 2)
			require.NotNil(t, before[0])
			assert.Equal(t, 2026, before[0].Year())
		})
	})

	t.Run("異常系", func(t *testing.T) {
		t.Parallel()

		t.Run("一覧を読めなければ失敗する", func(t *testing.T) {
			t.Parallel()
			g := &fakeGH{t: t, responses: map[string]awsResult{oslListPlan: ok(`{}`)}}
			term, _ := tty("")
			_, _, err := opsSecretTargets(oslOptions(""), term, g.fn(), []opsSecret{{env: "dev-ops-plan", name: opsLedgerBucketVar}})
			require.ErrorIs(t, err, errGHResponse)
		})
	})
}
