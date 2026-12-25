package main

import (
	"bytes"
	"encoding/json"
	"maps"
	"path"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// 退役の確認の世界。対応表は log-archive・security・dev（444444444444）と、管理アカウントの admin。
const auditDev = "444444444444"

var gdRootPath = path.Join(testUsecase, auditRootFile)

// retireRootTF は、外す env の一覧を retired にした、GuardDuty の書き手を渡す workload root。
func retireRootTF(retired []string) string {
	quoted := make([]string, len(retired))
	for i, e := range retired {
		quoted[i] = `"` + e + `"`
	}

	return strings.Replace(auditGDRootTF, "guardduty_retired_envs = []", "guardduty_retired_envs = ["+strings.Join(quoted, ", ")+"]", 1)
}

func retireIDs(t *testing.T) awsResult {
	t.Helper()

	return accountIDsOf(t, `{"log-archive":"`+auditLA+`","security":"`+auditSecurity+`","dev":"`+auditDev+`"}`)
}

// retireDrainWorld は、log-archive の prefix の2版がどちらも COMPLETED で、保管庫に保持付きの replica が在る世界。
func retireDrainWorld(t *testing.T) map[string]awsResult {
	t.Helper()

	replica := ok(`{"ReplicationStatus":"REPLICA","ObjectLockMode":"COMPLIANCE","ObjectLockRetainUntilDate":"2027-12-13T08:09:01+00:00"}`)

	return map[string]awsResult{
		callerIdentity:                callerOf(auditLA),
		describeOrg:                   orgOf(auditOrgID),
		accountIDsParam:               retireIDs(t),
		gdListVersionsFor(auditLA):    versionsOf(),
		gdHeadFinding:                 ok(`{"ReplicationStatus":"COMPLETED"}`),
		gdHeadFinding0:                ok(`{"ReplicationStatus":"COMPLETED"}`),
		gdHeadReplica:                 replica,
		gdHeadReplica0:                replica,
		gdListVersionsFor(auditDev):   gdNoVersions(),
		gdListVersionsFor(auditAdmin): gdNoVersions(),
	}
}

func runRetireDrain(t *testing.T, root, env string, r map[string]awsResult) (string, *fakeAWS, error) {
	t.Helper()

	var out bytes.Buffer

	o := gdOptionsWith(root)
	o.env = env
	f := newFakeAWS(t, r)
	err := checkGuardDutyRetireDrain(o, namedClient(f, headObjectRead), &out)

	return out.String(), f, err
}

// retireRemaining は、dev を外した後に残す finding のアカウント（admin・log-archive・security）。
var retireRemaining = []string{auditAdmin, auditLA, auditSecurity}

// retireRemovalWorld は、dev を外した昇格の後で、dev の alarm が無く、残すアカウントの複製のルールと alarm がそろい、dev の
// prefix が受けの Bucket に残る世界。
func retireRemovalWorld(t *testing.T) map[string]awsResult {
	t.Helper()

	return map[string]awsResult{
		callerIdentity:          callerOf(auditLA),
		describeOrg:             orgOf(auditOrgID),
		accountIDsParam:         retireIDs(t),
		gdRetry(getReplication): gdRules(t, retireRemaining...),
		gdAlarmSetCall:          gdAlarmSetOf(t, gdAlarmSetBodies(retireRemaining...)...),
		gdListPrefixes:          prefixesOf(auditSecurity, auditDev),
	}
}

// gdAlarmSetCall は、GuardDuty の受けの Bucket の複製の alarm を名前の接頭辞ですべて読む describe-alarms。
var gdAlarmSetCall = "cloudwatch describe-alarms --alarm-name-prefix tabp-log-archive-audit-gd-replication- --alarm-types MetricAlarm CompositeAlarm LogAlarm"

// gdAlarmBody は、account のルールの kind（failed・delayed）の metric を見る、GuardDuty の複製の alarm の describe-alarms の1件。
func gdAlarmBody(account, kind string) map[string]any {
	return map[string]any{
		"AlarmName": "tabp-log-archive-audit-gd-replication-" + account + "-" + kind, "StateValue": "INSUFFICIENT_DATA", "ActionsEnabled": true,
		"AlarmActions": []string{auditTopicARN}, "OKActions": []string{auditTopicARN}, "InsufficientDataActions": []string{auditTopicARN},
		"Namespace": "AWS/S3", "MetricName": map[string]string{"failed": "OperationsFailedReplication", "delayed": "ReplicationLatency"}[kind],
		"Dimensions": []map[string]string{
			{"Name": "SourceBucket", "Value": gdRetry(auditLanding)},
			{"Name": "DestinationBucket", "Value": auditBucket},
			{"Name": "RuleId", "Value": "guardduty-to-vault-" + account},
		},
	}
}

// gdAlarmSetBodies は、accounts のそれぞれの失敗と滞りの alarm。
func gdAlarmSetBodies(accounts ...string) []map[string]any {
	var out []map[string]any
	for _, a := range accounts {
		out = append(out, gdAlarmBody(a, "failed"), gdAlarmBody(a, "delayed"))
	}

	return out
}

func gdAlarmSetOf(t *testing.T, bodies ...map[string]any) awsResult {
	t.Helper()

	if bodies == nil {
		bodies = []map[string]any{}
	}

	return ok(auditJSON(t, map[string]any{"MetricAlarms": bodies}))
}

func runRetireRemoval(t *testing.T, root, env string, r map[string]awsResult) (string, *fakeAWS, error) {
	t.Helper()

	var out bytes.Buffer

	o := gdOptionsWith(root)
	o.env = env
	f := newFakeAWS(t, r)
	err := checkGuardDutyRetireRemoval(o, testClient(f), &out)

	return out.String(), f, err
}

func Test_readRetireTarget(t *testing.T) {
	t.Parallel()

	run := func(t *testing.T, root, env string) (retireTarget, *fakeAWS, error) {
		t.Helper()

		o := gdOptionsWith(root)
		o.env = env
		f := newFakeAWS(t, map[string]awsResult{callerIdentity: callerOf(auditLA), describeOrg: orgOf(auditOrgID), accountIDsParam: retireIDs(t)})
		got, err := readRetireTarget(o, testClient(f))

		return got, f, err
	}

	t.Run("-env を対応表で解き、書き手の env と外す env の一覧と、外す env を除かない対応表を返す", func(t *testing.T) {
		t.Parallel()

		got, _, err := run(t, retireRootTF([]string{"dev"}), "dev")
		require.NoError(t, err)
		assert.Equal(t, retireTarget{
			la: auditCaller{account: auditLA, partition: "aws"}, env: "dev", id: auditDev, writer: "security", retired: []string{"dev"},
			accounts: guardDutyAccounts{
				findings: map[string]string{"admin": auditAdmin, "log-archive": auditLA, "security": auditSecurity},
				all:      map[string]string{"admin": auditAdmin, "log-archive": auditLA, "security": auditSecurity, "dev": auditDev},
			},
		}, got)
	})

	refusals := map[string]struct {
		root, env string
		sentinel  error
		message   string
	}{
		"書き手の env":           {auditGDRootTF, "security", errPrecondition, "委任管理者"},
		"管理アカウントの env":       {auditGDRootTF, "admin", errPrecondition, "管理アカウント"},
		"env の名前の形でない":       {auditGDRootTF, "Dev", errUsage, "-env"},
		"外す env の一覧が無い root": {strings.Replace(auditGDRootTF, "guardduty_retired_envs = []\n", "", 1), "dev", errDeclShape, auditRetiredLocal},
		"書き手の無い root":        {auditModuleTF(`project = "tabp"`, `retention_days = 365`), "dev", errPrecondition, "guardduty"},
	}

	for name, c := range refusals {
		t.Run(name+"なら、アカウントの ID の対応表を読まずに落ちる", func(t *testing.T) {
			t.Parallel()

			_, f, err := run(t, c.root, c.env)
			require.ErrorIs(t, err, c.sentinel)
			assert.Contains(t, err.Error(), c.message)
			assert.NotContains(t, f.ops(), "ssm get-parameter")
		})
	}

	t.Run("対応表に無い env なら errPrecondition", func(t *testing.T) {
		t.Parallel()

		_, _, err := run(t, auditGDRootTF, "prd")
		require.ErrorIs(t, err, errPrecondition)
		assert.Contains(t, err.Error(), "対応表に env prd がありません")
	})

	// -env のほかの外す env も、共有の parameter で確かめる。管理アカウントの env は、管理アカウントを足した後の対応表に在っても受けない。
	for name, c := range map[string]struct {
		retired []string
		message string
	}{
		"管理アカウントの env": {[]string{"admin", "dev"}, "管理アカウントの env admin"},
		"書き手の env":     {[]string{"dev", "security"}, "書き手の env security"},
		"共有の一覧に無い env": {[]string{"dev", "prd"}, "外す env prd"},
	} {
		t.Run("外す env の一覧が"+name+"を含めば errPrecondition", func(t *testing.T) {
			t.Parallel()

			_, _, err := run(t, retireRootTF(c.retired), "dev")
			require.ErrorIs(t, err, errPrecondition)
			assert.Contains(t, err.Error(), c.message)
		})
	}
}

func Test_checkGuardDutyRetireDrain(t *testing.T) {
	t.Parallel()

	const key = "AWSLogs/<log-archive>/GuardDuty/ap-northeast-1/2026/12/13/x.jsonl.gz"

	t.Run("対象の env の prefix だけを読み、どの版も COMPLETED で保管庫に保持付きの replica が在れば通す", func(t *testing.T) {
		t.Parallel()

		out, f, err := runRetireDrain(t, auditGDRootTF, "log-archive", retireDrainWorld(t))
		require.NoError(t, err)
		assert.Contains(t, out, "✅ 版 2 件がどれも COMPLETED で、保管庫に同じ key と version ID の replica が COMPLIANCE の期限内の保持付きで在る（照らせた版 2、PENDING 0、FAILED 0、状態なし 0、ほかの状態 0、COMPLETED で replica を照らせない版 0）")
		assert.Contains(t, f.joined(), gdListVersionsFor(auditLA))
		assert.NotContains(t, f.joined(), gdListVersionsFor(auditDev))
		assert.NotContains(t, f.joined(), gdListVersionsFor(auditSecurity))
		assert.NotContains(t, out, auditLA)
	})

	t.Run("0 byte の版も照らし、複製されていなければ errNG", func(t *testing.T) {
		t.Parallel()

		const empty = "AWSLogs/" + auditLA + "/GuardDuty/ap-northeast-1/"
		list := ok(`{"IsTruncated":false,"Versions":[{"Key":"` + empty + `","VersionId":"e1","Size":0,"IsLatest":true}]}`)
		r := with(retireDrainWorld(t), gdListVersionsFor(auditLA), list)
		r["s3api head-object --bucket "+gdRetry(auditLanding)+" --key "+empty+" --version-id e1"] = ok(`{}`)
		out, _, err := runRetireDrain(t, auditGDRootTF, "log-archive", r)
		require.ErrorIs(t, err, errNG)
		assert.Contains(t, out, "❌ 版 1 件がどれも COMPLETED")
		assert.Contains(t, out, "状態なし 1")
		assert.Contains(t, out, "  AWSLogs/<log-archive>/GuardDuty/ap-northeast-1/（version e1、現行）: 複製の状態 NONE")
	})

	t.Run("同じ key の 0 byte の現行と非現行の版がどちらも COMPLETED で保管庫に保持付きの replica が在れば通す", func(t *testing.T) {
		t.Parallel()

		out, f, err := runRetireDrain(t, auditGDRootTF, "log-archive", with(retireDrainWorld(t), gdListVersionsFor(auditLA), emptyVersionsOf()))
		require.NoError(t, err)
		assert.Contains(t, out, "✅ 版 2 件がどれも COMPLETED で、保管庫に同じ key と version ID の replica が COMPLIANCE の期限内の保持付きで在る（照らせた版 2、PENDING 0、FAILED 0、状態なし 0、ほかの状態 0、COMPLETED で replica を照らせない版 0）")
		assert.Contains(t, f.joined(), gdHeadReplica)
		assert.Contains(t, f.joined(), gdHeadReplica0)
	})

	t.Run("非現行の版だけ replica が無ければ、版ごとの version ID で保管庫を読み、その版を NG にする", func(t *testing.T) {
		t.Parallel()

		r := with(retireDrainWorld(t), gdHeadReplica0, fail(t, "An error occurred (404) when calling the HeadObject operation: Not Found"))
		out, f, err := runRetireDrain(t, auditGDRootTF, "log-archive", r)
		require.ErrorIs(t, err, errNG)
		assert.Contains(t, f.joined(), gdHeadReplica)
		assert.Contains(t, f.joined(), gdHeadReplica0)
		assert.Contains(t, out, "  "+key+"（version v0、非現行）: 保管庫の replica（在る false")
		assert.NotContains(t, out, "（version v1、現行）: 保管庫の replica")
		assert.Contains(t, out, "（照らせた版 1、PENDING 0、FAILED 0、状態なし 0、ほかの状態 0、COMPLETED で replica を照らせない版 1）")
	})

	t.Run("版の一覧の続きのページを読めなければ、読んだ版を捨てて errAWSFailed", func(t *testing.T) {
		t.Parallel()

		page1 := ok(`{"IsTruncated":true,"NextKeyMarker":"` + gdFindingKey + `","NextVersionIdMarker":"v1","Versions":[{"Key":"` + gdFindingKey + `","VersionId":"v1","Size":3,"IsLatest":true}]}`)
		page2 := gdListVersionsFor(auditLA) + " --key-marker " + gdFindingKey + " --version-id-marker v1"
		r := with(retireDrainWorld(t), gdListVersionsFor(auditLA), page1)
		r[page2] = fail(t, "An error occurred (AccessDenied) when calling the ListObjectVersions operation")
		out, f, err := runRetireDrain(t, auditGDRootTF, "log-archive", r)
		require.ErrorIs(t, err, errAWSFailed)
		assert.Contains(t, f.joined(), page2)
		assert.NotContains(t, f.joined(), gdHeadReplica, "一覧を読み切る前に保管庫を読まない")
		assert.NotContains(t, out, "✅")
		assert.NotContains(t, out, "版 1 件")
		assert.NotContains(t, out, "（version v1")
	})

	t.Run("1頁目に FAILED の版が在っても、続きのページを読めなければ版ごとの行を出さずに errAWSFailed", func(t *testing.T) {
		t.Parallel()

		page1 := ok(`{"IsTruncated":true,"NextKeyMarker":"` + gdFindingKey + `","NextVersionIdMarker":"v1","Versions":[{"Key":"` + gdFindingKey + `","VersionId":"v1","Size":3,"IsLatest":true}]}`)
		page2 := gdListVersionsFor(auditLA) + " --key-marker " + gdFindingKey + " --version-id-marker v1"
		r := with(retireDrainWorld(t), gdListVersionsFor(auditLA), page1)
		r[gdHeadFinding] = ok(`{"ReplicationStatus":"FAILED"}`)
		r[page2] = fail(t, "An error occurred (AccessDenied) when calling the ListObjectVersions operation")
		out, f, err := runRetireDrain(t, auditGDRootTF, "log-archive", r)
		require.ErrorIs(t, err, errAWSFailed)
		assert.Contains(t, f.joined(), page2)
		assert.NotContains(t, out, "複製の状態 FAILED")
		assert.NotContains(t, out, "（version v1")
		assert.NotContains(t, out, "❌")
		assert.NotContains(t, out, "✅")
	})

	t.Run("版が0件なら、対象の prefix を1回だけ読み、0件を行に出して通す", func(t *testing.T) {
		t.Parallel()

		out, f, err := runRetireDrain(t, auditGDRootTF, "dev", retireDrainWorld(t))
		require.NoError(t, err)
		assert.Contains(t, out, "✅ 版 0 件がどれも COMPLETED")
		assert.Equal(t, 1, strings.Count(strings.Join(f.joined(), "\n"), gdListVersionsFor(auditDev)))
		assert.NotContains(t, f.ops(), "s3api head-object")
	})

	statuses := map[string]struct {
		status, count string
	}{
		"PENDING": {`{"ReplicationStatus":"PENDING"}`, "PENDING 1、FAILED 0、状態なし 0、ほかの状態 0"},
		"FAILED":  {`{"ReplicationStatus":"FAILED"}`, "PENDING 0、FAILED 1、状態なし 0、ほかの状態 0"},
		"状態なし":    {`{}`, "PENDING 0、FAILED 0、状態なし 1、ほかの状態 0"},
		"ほかの状態の版": {`{"ReplicationStatus":"REPLICA"}`, "PENDING 0、FAILED 0、状態なし 0、ほかの状態 1"},
	}

	for name, c := range statuses {
		t.Run(name+"の版が在れば、その版の行と状態ごとの数を出して errNG", func(t *testing.T) {
			t.Parallel()

			out, f, err := runRetireDrain(t, auditGDRootTF, "log-archive", with(retireDrainWorld(t), gdHeadFinding0, ok(c.status)))
			require.ErrorIs(t, err, errNG)
			assert.Contains(t, out, "❌ 版 2 件がどれも COMPLETED で、保管庫に同じ key と version ID の replica が COMPLIANCE の期限内の保持付きで在る（照らせた版 1、"+c.count+"、COMPLETED で replica を照らせない版 0）")
			assert.Contains(t, out, "  "+key+"（version v0、非現行）: 複製の状態 ")
			assert.NotContains(t, f.joined(), gdHeadReplica0, "COMPLETED でない版の replica は読まない")
		})
	}

	replicas := map[string]awsResult{
		"保管庫に replica が無い":            fail(t, "An error occurred (404) when calling the HeadObject operation: Not Found"),
		"保管庫の版が replica でない":          ok(`{"ObjectLockMode":"COMPLIANCE","ObjectLockRetainUntilDate":"2027-12-13T08:09:01+00:00"}`),
		"replica が保持を持たない":            ok(`{"ReplicationStatus":"REPLICA"}`),
		"replica の期限が無い":              ok(`{"ReplicationStatus":"REPLICA","ObjectLockMode":"COMPLIANCE"}`),
		"replica の mode が GOVERNANCE": ok(`{"ReplicationStatus":"REPLICA","ObjectLockMode":"GOVERNANCE","ObjectLockRetainUntilDate":"2027-12-13T08:09:01+00:00"}`),
		"replica の期限が過ぎた":             ok(`{"ReplicationStatus":"REPLICA","ObjectLockMode":"COMPLIANCE","ObjectLockRetainUntilDate":"2026-11-25T23:59:59+00:00"}`),
		"replica の期限が確かめた時刻と同じ":       ok(`{"ReplicationStatus":"REPLICA","ObjectLockMode":"COMPLIANCE","ObjectLockRetainUntilDate":"2026-11-26T00:00:00+00:00"}`),
		"replica の期限を時刻として読めない":       ok(`{"ReplicationStatus":"REPLICA","ObjectLockMode":"COMPLIANCE","ObjectLockRetainUntilDate":"someday"}`),
	}

	for name, r := range replicas {
		t.Run(name+"なら、その版の行を出して errNG", func(t *testing.T) {
			t.Parallel()

			out, _, err := runRetireDrain(t, auditGDRootTF, "log-archive", with(retireDrainWorld(t), gdHeadReplica, r))
			require.ErrorIs(t, err, errNG)
			assert.Contains(t, out, "（照らせた版 1、PENDING 0、FAILED 0、状態なし 0、ほかの状態 0、COMPLETED で replica を照らせない版 1）")
			assert.Contains(t, out, "  "+key+"（version v1、現行）: 保管庫の replica（在る ")
		})
	}

	t.Run("保管庫を読んでいる間に replica の期限が過ぎれば、最後の読み取りの後の時刻と比べて errNG", func(t *testing.T) {
		t.Parallel()

		// 時計は保管庫の版を1つ読むたびに1日進む。期限は確かめ始めた時刻の36時間後で、2つ目を読んだ後には過ぎている。
		const until = "2026-11-27T12:00:00+00:00"
		replica := ok(`{"ReplicationStatus":"REPLICA","ObjectLockMode":"COMPLIANCE","ObjectLockRetainUntilDate":"` + until + `"}`)
		f := newFakeAWS(t, with(with(retireDrainWorld(t), gdHeadReplica, replica), gdHeadReplica0, replica))
		o := gdOptions()
		o.env = "log-archive"
		o.now = func() time.Time {
			read := 0
			for _, c := range f.joined() {
				if c == gdHeadReplica || c == gdHeadReplica0 {
					read++
				}
			}

			return testNow.Add(time.Duration(read) * 24 * time.Hour)
		}

		var out bytes.Buffer

		err := checkGuardDutyRetireDrain(o, namedClient(f, headObjectRead), &out)
		require.ErrorIs(t, err, errNG)
		assert.Contains(t, out.String(), "（照らせた版 0、PENDING 0、FAILED 0、状態なし 0、ほかの状態 0、COMPLETED で replica を照らせない版 2）")
		assert.Contains(t, out.String(), "  "+key+"（version v1、現行）: 保管庫の replica（在る true、状態 REPLICA、mode COMPLIANCE、期限 "+until+"）")
		assert.Contains(t, out.String(), "  "+key+"（version v0、非現行）: 保管庫の replica（在る true、状態 REPLICA、mode COMPLIANCE、期限 "+until+"）")
	})

	t.Run("保管庫の版を読めなければ errAWSFailed で、Bucket の名前を載せない", func(t *testing.T) {
		t.Parallel()

		_, _, err := runRetireDrain(t, auditGDRootTF, "log-archive", with(retireDrainWorld(t), gdHeadReplica, fail(t, "An error occurred (AccessDenied) when calling the HeadObject operation: denied on "+auditBucket)))
		require.ErrorIs(t, err, errAWSFailed)
		assert.NotContains(t, err.Error(), auditBucket)
	})

	t.Run("版の一覧を読み切れなければ、確認に通さず errAWSResponse", func(t *testing.T) {
		t.Parallel()

		_, _, err := runRetireDrain(t, auditGDRootTF, "log-archive", with(retireDrainWorld(t), gdListVersionsFor(auditLA), ok(`{"IsTruncated":true,"Versions":[]}`)))
		require.ErrorIs(t, err, errAWSResponse)
	})

	t.Run("書き手の env を名指せば、版を読まずに errPrecondition", func(t *testing.T) {
		t.Parallel()

		_, f, err := runRetireDrain(t, auditGDRootTF, "security", retireDrainWorld(t))
		require.ErrorIs(t, err, errPrecondition)
		assert.NotContains(t, f.ops(), "s3api list-object-versions")
	})
}

func Test_checkGuardDutyRetireRemoval(t *testing.T) {
	t.Parallel()

	devRoot := retireRootTF([]string{"dev"})

	t.Run("外した env の alarm が無く、残すアカウントのルールと alarm がそろい、外した env の prefix を数えなければ通す", func(t *testing.T) {
		t.Parallel()

		out, f, err := runRetireRemoval(t, devRoot, "dev", retireRemovalWorld(t))
		require.NoError(t, err)
		assert.NotContains(t, out, "❌")
		assert.Contains(t, out, "✅ GuardDuty の dev の複製の失敗と滞りの alarm（2つの完全な名前）が、どの種類にも無い（0 件）")
		assert.Contains(t, out, "✅ GuardDuty の受けの Bucket の複製のルールが、finding のアカウントごとの 3 件とちょうど一致する（3 件）")
		assert.Contains(t, out, "✅ GuardDuty の受けの Bucket の AWSLogs/ の下のアカウントの prefix が、どれも複製のルールに運ばれる（ルールの無いもの 0 件）")
		assert.Contains(t, out, "  外した env のアカウントの prefix 1 件は数えていません（local.guardduty_retired_envs）")
		assert.Contains(t, out, "✅ GuardDuty の複製の alarm に、残す finding のアカウントの metric alarm のほかの alarm が無い（0 件）")
		assert.Contains(t, out, "✅ GuardDuty の security の複製の滞りの alarm が、そのアカウントのルールの複製の metric（AWS/S3 の RuleId・SourceBucket・DestinationBucket）を見て、通知先が ops-notification の Topic だけ")
		assert.Contains(t, rawCalls(f), []string{
			"cloudwatch", "describe-alarms", "--alarm-name-prefix", "tabp-log-archive-audit-gd-replication-",
			"--alarm-types", "MetricAlarm", "CompositeAlarm", "LogAlarm",
		})
		assert.Equal(t, 1, strings.Count(strings.Join(f.ops(), "\n"), "cloudwatch describe-alarms"), "alarm は3つの種類を1回の describe-alarms で読む")
		assert.NotContains(t, out, auditDev)
	})

	for kind, left := range map[string]string{"失敗": "failed", "滞り": "delayed"} {
		t.Run("外した env の"+kind+"の metric alarm だけが残っても errNG", func(t *testing.T) {
			t.Parallel()

			bodies := append(gdAlarmSetBodies(retireRemaining...), gdAlarmBody(auditDev, left))
			out, _, err := runRetireRemoval(t, devRoot, "dev", with(retireRemovalWorld(t), gdAlarmSetCall, gdAlarmSetOf(t, bodies...)))
			require.ErrorIs(t, err, errNG)
			assert.Contains(t, out, "❌ GuardDuty の dev の複製の失敗と滞りの alarm（2つの完全な名前）が、どの種類にも無い（1 件）")
		})
	}

	for kind, field := range map[string]string{"composite": "CompositeAlarms", "log": "LogAlarms"} {
		t.Run("外した env の名前の "+kind+" alarm が残れば、残りと余分の両方で errNG", func(t *testing.T) {
			t.Parallel()

			body := map[string]any{
				"MetricAlarms": gdAlarmSetBodies(retireRemaining...),
				field:          []map[string]any{{"AlarmName": "tabp-log-archive-audit-gd-replication-" + auditDev + "-failed"}},
			}
			out, _, err := runRetireRemoval(t, devRoot, "dev", with(retireRemovalWorld(t), gdAlarmSetCall, ok(auditJSON(t, body))))
			require.ErrorIs(t, err, errNG)
			assert.Contains(t, out, "❌ GuardDuty の dev の複製の失敗と滞りの alarm（2つの完全な名前）が、どの種類にも無い（1 件）")
			assert.Contains(t, out, "❌ GuardDuty の複製の alarm に、残す finding のアカウントの metric alarm のほかの alarm が無い（1 件）")
		})
	}

	for kind, field := range map[string]string{"composite": "CompositeAlarms", "log": "LogAlarms"} {
		t.Run("外した env の名前でも宣言の名前でもない "+kind+" alarm が接頭辞の下に在れば、残りは 0 件でも余分で errNG", func(t *testing.T) {
			t.Parallel()

			body := map[string]any{
				"MetricAlarms": gdAlarmSetBodies(retireRemaining...),
				field:          []map[string]any{{"AlarmName": "tabp-log-archive-audit-gd-replication-" + auditDev + "-failed-copy"}},
			}
			out, _, err := runRetireRemoval(t, devRoot, "dev", with(retireRemovalWorld(t), gdAlarmSetCall, ok(auditJSON(t, body))))
			require.ErrorIs(t, err, errNG)
			assert.Contains(t, out, "✅ GuardDuty の dev の複製の失敗と滞りの alarm（2つの完全な名前）が、どの種類にも無い（0 件）")
			assert.Contains(t, out, "❌ GuardDuty の複製の alarm に、残す finding のアカウントの metric alarm のほかの alarm が無い（1 件）")
			assert.NotContains(t, out, auditDev)
		})
	}

	t.Run("外した env が2つ在れば、どちらの prefix も数えずに通す", func(t *testing.T) {
		t.Parallel()

		r := with(retireRemovalWorld(t), accountIDsParam, accountIDsOf(t, `{"log-archive":"`+auditLA+`","security":"`+auditSecurity+`","dev":"`+auditDev+`","stg":"555555555555"}`))
		r[gdListPrefixes] = prefixesOf(auditSecurity, auditDev, "555555555555")
		out, _, err := runRetireRemoval(t, retireRootTF([]string{"dev", "stg"}), "dev", r)
		require.NoError(t, err)
		assert.Contains(t, out, "（ルールの無いもの 0 件）")
		assert.Contains(t, out, "  外した env のアカウントの prefix 2 件は数えていません（local.guardduty_retired_envs）")
	})

	t.Run("外した env の複製のルールが残れば errNG", func(t *testing.T) {
		t.Parallel()

		out, _, err := runRetireRemoval(t, devRoot, "dev", with(retireRemovalWorld(t), gdRetry(getReplication), gdRules(t, auditAdmin, auditLA, auditSecurity, auditDev)))
		require.ErrorIs(t, err, errNG)
		assert.Contains(t, out, "❌ GuardDuty の受けの Bucket の複製のルールが、finding のアカウントごとの 3 件とちょうど一致する（4 件）")
	})

	t.Run("残すアカウントの alarm が欠ければ errNG", func(t *testing.T) {
		t.Parallel()

		bodies := gdAlarmSetBodies(retireRemaining...)
		r := with(retireRemovalWorld(t), gdAlarmSetCall, gdAlarmSetOf(t, bodies[:len(bodies)-1]...))
		out, _, err := runRetireRemoval(t, devRoot, "dev", r)
		require.ErrorIs(t, err, errNG)
		assert.Contains(t, out, "❌ GuardDuty の security の複製の滞りの alarm がただ1つ在る（0 件）")
	})

	t.Run("前に外した env の alarm が残れば、件数を出して errNG", func(t *testing.T) {
		t.Parallel()

		bodies := append(gdAlarmSetBodies(retireRemaining...), gdAlarmBody("555555555555", "failed"))
		out, _, err := runRetireRemoval(t, devRoot, "dev", with(retireRemovalWorld(t), gdAlarmSetCall, gdAlarmSetOf(t, bodies...)))
		require.ErrorIs(t, err, errNG)
		assert.Contains(t, out, "❌ GuardDuty の複製の alarm に、残す finding のアカウントの metric alarm のほかの alarm が無い（1 件）")
		assert.NotContains(t, out, "555555555555")
	})

	t.Run("残すアカウントの alarm が別のルールを見れば errNG", func(t *testing.T) {
		t.Parallel()

		bodies := gdAlarmSetBodies(retireRemaining...)
		bodies[0]["Dimensions"] = gdAlarmBody(auditSecurity, "failed")["Dimensions"]
		out, _, err := runRetireRemoval(t, devRoot, "dev", with(retireRemovalWorld(t), gdAlarmSetCall, gdAlarmSetOf(t, bodies...)))
		require.ErrorIs(t, err, errNG)
		assert.Contains(t, out, "❌ GuardDuty の admin の複製の失敗の alarm が、そのアカウントのルールの複製の metric")
	})

	t.Run("外した env でないアカウントの prefix がルールに運ばれなければ、外した env の分を除いて数えて errNG", func(t *testing.T) {
		t.Parallel()

		out, _, err := runRetireRemoval(t, devRoot, "dev", with(retireRemovalWorld(t), gdListPrefixes, prefixesOf(auditSecurity, auditDev, "999999999999")))
		require.ErrorIs(t, err, errNG)
		assert.Contains(t, out, "（ルールの無いもの 1 件）")
		assert.Contains(t, out, "外した env のアカウントの prefix 1 件は数えていません")
	})

	t.Run("-env が外す env の一覧に無ければ、alarm を読まずに errPrecondition", func(t *testing.T) {
		t.Parallel()

		_, f, err := runRetireRemoval(t, auditGDRootTF, "dev", retireRemovalWorld(t))
		require.ErrorIs(t, err, errPrecondition)
		assert.Contains(t, err.Error(), "guardduty_retired_envs に env dev がありません")
		assert.NotContains(t, f.ops(), "cloudwatch describe-alarms")
	})

	t.Run("外す env の一覧の別の env が対応表に無ければ errPrecondition", func(t *testing.T) {
		t.Parallel()

		_, f, err := runRetireRemoval(t, retireRootTF([]string{"dev", "prd"}), "dev", retireRemovalWorld(t))
		require.ErrorIs(t, err, errPrecondition)
		assert.Contains(t, err.Error(), "外す env prd")
		assert.NotContains(t, f.ops(), "cloudwatch describe-alarms")
	})

	t.Run("alarm を読めなければ errAWSFailed", func(t *testing.T) {
		t.Parallel()

		r := maps.Clone(retireRemovalWorld(t))
		r[gdAlarmSetCall] = fail(t, "An error occurred (AccessDenied) when calling the DescribeAlarms operation")
		_, _, err := runRetireRemoval(t, devRoot, "dev", r)
		require.ErrorIs(t, err, errAWSFailed)
	})
}

func Test_findingIDs(t *testing.T) {
	t.Parallel()

	shared := map[string]string{"security": auditSecurity, "dev": auditDev}

	t.Run("外す env を除いて管理アカウントを足し、元の対応表を変えない", func(t *testing.T) {
		t.Parallel()

		got, err := findingIDs(shared, auditAdmin, "security", []string{"dev"})
		require.NoError(t, err)
		assert.Equal(t, map[string]string{"admin": auditAdmin, "security": auditSecurity}, got)
		assert.Len(t, shared, 2)
	})

	t.Run("外す env が無ければ、対応表に管理アカウントを足して返す", func(t *testing.T) {
		t.Parallel()

		got, err := findingIDs(shared, auditAdmin, "security", nil)
		require.NoError(t, err)
		assert.Equal(t, map[string]string{"admin": auditAdmin, "security": auditSecurity, "dev": auditDev}, got)
	})

	for name, c := range map[string]struct {
		retired []string
		message string
	}{
		"共有の一覧に無い env": {[]string{"dev", "prd"}, "外す env prd"},
		"管理アカウントの env": {[]string{"admin", "dev"}, "管理アカウントの env admin"},
		"書き手の env":     {[]string{"security"}, "書き手の env security"},
	} {
		t.Run("外す env が"+name+"なら errPrecondition", func(t *testing.T) {
			t.Parallel()

			_, err := findingIDs(shared, auditAdmin, "security", c.retired)
			require.ErrorIs(t, err, errPrecondition)
			assert.Contains(t, err.Error(), c.message)
		})
	}
}

func Test_readGuardDutyAccounts(t *testing.T) {
	t.Parallel()

	run := func(t *testing.T, retired []string) (guardDutyAccounts, error) {
		t.Helper()

		f := newFakeAWS(t, map[string]awsResult{accountIDsParam: retireIDs(t)})

		return readGuardDutyAccounts(testClient(f), auditCaller{account: auditLA, partition: "aws"}, testProject, orgIdentity{id: auditOrgID, management: auditAdmin}, "security", retired)
	}

	t.Run("finding のアカウントと、外す env を除かない対応表を、どちらも管理アカウントを足して返す", func(t *testing.T) {
		t.Parallel()

		got, err := run(t, []string{"dev"})
		require.NoError(t, err)
		assert.Equal(t, guardDutyAccounts{
			findings: map[string]string{"admin": auditAdmin, "log-archive": auditLA, "security": auditSecurity},
			all:      map[string]string{"admin": auditAdmin, "log-archive": auditLA, "security": auditSecurity, "dev": auditDev},
		}, got)
	})

	t.Run("外す env の一覧が管理アカウントの env を含めば errPrecondition", func(t *testing.T) {
		t.Parallel()

		_, err := run(t, []string{"admin"})
		require.ErrorIs(t, err, errPrecondition)
	})
}

func Test_auditSharedIDs(t *testing.T) {
	t.Parallel()

	run := func(t *testing.T, account string) (map[string]string, error) {
		t.Helper()

		f := newFakeAWS(t, map[string]awsResult{accountIDsParam: retireIDs(t)})

		return auditSharedIDs(testClient(f), auditCaller{account: account, partition: "aws"}, testProject, orgIdentity{id: auditOrgID, management: auditAdmin})
	}

	t.Run("共有の parameter の対応表を、管理アカウントを足さずに返す", func(t *testing.T) {
		t.Parallel()

		got, err := run(t, auditLA)
		require.NoError(t, err)
		assert.Equal(t, map[string]string{"log-archive": auditLA, "security": auditSecurity, "dev": auditDev}, got)
	})

	t.Run("資格情報のアカウントが対応表の log-archive でなければ errPrecondition", func(t *testing.T) {
		t.Parallel()

		_, err := run(t, auditSecurity)
		require.ErrorIs(t, err, errPrecondition)
	})
}

func Test_checkGuardDutyAlarmSet(t *testing.T) {
	t.Parallel()

	v := withFindingAccounts(auditNamesFor(testProject, testRegion, auditCaller{account: auditLA, partition: "aws"}, guarddutyLanding), map[string]string{"admin": auditAdmin, "security": auditSecurity})
	run := func(t *testing.T, r awsResult) (string, error) {
		t.Helper()

		var out bytes.Buffer

		rep := newReport(&out, "x")
		if err := checkGuardDutyAlarmSet(testClient(newFakeAWS(t, map[string]awsResult{gdAlarmSetCall: r})), rep, v, "dev", gdAlarmNamesFor(auditDev)); err != nil {
			return out.String(), err
		}

		return out.String(), rep.result()
	}

	t.Run("接頭辞で読んだ alarm が期待の名前とちょうど一致し、どれもそのルールの metric を見れば通す", func(t *testing.T) {
		t.Parallel()

		out, err := run(t, gdAlarmSetOf(t, gdAlarmSetBodies(auditAdmin, auditSecurity)...))
		require.NoError(t, err)
		assert.Equal(t, 2+4*2, strings.Count(out, "✅"))
	})

	t.Run("alarm が1つも無ければ、期待の名前ごとに NG", func(t *testing.T) {
		t.Parallel()

		out, err := run(t, gdAlarmSetOf(t))
		require.ErrorIs(t, err, errNG)
		assert.Equal(t, 4, strings.Count(out, "の alarm がただ1つ在る（0 件）"))
	})

	t.Run("metric と RuleId が合っても、通知先が ops-notification の Topic だけでなければ NG", func(t *testing.T) {
		t.Parallel()

		bodies := gdAlarmSetBodies(auditAdmin, auditSecurity)
		bodies[1]["OKActions"] = []string{auditTopicARN, "arn:aws:sns:" + testRegion + ":" + auditLA + ":other"}
		out, err := run(t, gdAlarmSetOf(t, bodies...))
		require.ErrorIs(t, err, errNG)
		assert.Contains(t, out, "❌ GuardDuty の admin の複製の滞りの alarm が、そのアカウントのルールの複製の metric")
		assert.Equal(t, 1, strings.Count(out, "❌"))
	})

	t.Run("同じ名前の alarm が2つ在れば NG", func(t *testing.T) {
		t.Parallel()

		bodies := append(gdAlarmSetBodies(auditAdmin, auditSecurity), gdAlarmBody(auditAdmin, "failed"))
		out, err := run(t, gdAlarmSetOf(t, bodies...))
		require.ErrorIs(t, err, errNG)
		assert.Contains(t, out, "❌ GuardDuty の admin の複製の失敗の alarm がただ1つ在る（2 件）")
	})

	t.Run("metric の欄を省き composite の空の欄だけを返す応答は受け、宣言の alarm の欠けを NG にする", func(t *testing.T) {
		t.Parallel()

		out, err := run(t, ok(`{"CompositeAlarms":[]}`))
		require.ErrorIs(t, err, errNG)
		assert.Equal(t, 4, strings.Count(out, "の alarm がただ1つ在る（0 件）"))
	})

	t.Run("種類の欄が1つも無い応答は errAWSResponse", func(t *testing.T) {
		t.Parallel()

		_, err := run(t, ok(`{}`))
		require.ErrorIs(t, err, errAWSResponse)
	})

	t.Run("続きの token が残る応答は、宣言の alarm がそろっていても行を出さずに errAWSResponse", func(t *testing.T) {
		t.Parallel()

		out, err := run(t, ok(auditJSON(t, map[string]any{"MetricAlarms": gdAlarmSetBodies(auditAdmin, auditSecurity), "NextToken": "t2"})))
		require.ErrorIs(t, err, errAWSResponse)
		assert.Contains(t, err.Error(), "続き")
		assert.NotContains(t, out, "✅")
		assert.NotContains(t, out, "❌")
	})

	for name, body := range map[string]map[string]any{
		"metric alarm の名前が無い":   {"MetricAlarms": append(gdAlarmSetBodies(auditAdmin, auditSecurity), map[string]any{"Namespace": "AWS/S3"})},
		"composite alarm の名前が空": {"MetricAlarms": gdAlarmSetBodies(auditAdmin, auditSecurity), "CompositeAlarms": []map[string]any{{"AlarmName": ""}}},
		"log alarm の名前の欄が無い":    {"MetricAlarms": gdAlarmSetBodies(auditAdmin, auditSecurity), "LogAlarms": []map[string]any{{}}},
	} {
		t.Run(name+"なら、外した env の alarm が無いことの根拠にせず、行を出さずに errAWSResponse", func(t *testing.T) {
			t.Parallel()

			out, err := run(t, ok(auditJSON(t, body)))
			require.ErrorIs(t, err, errAWSResponse)
			assert.Contains(t, err.Error(), "名前の欠けた alarm")
			assert.NotContains(t, out, "✅")
			assert.NotContains(t, out, "❌")
		})
	}

	t.Run("読めなければ errAWSFailed", func(t *testing.T) {
		t.Parallel()

		_, err := run(t, fail(t, "An error occurred (AccessDenied) when calling the DescribeAlarms operation"))
		require.ErrorIs(t, err, errAWSFailed)
	})
}

func Test_watchesReplicationRule(t *testing.T) {
	t.Parallel()

	v := auditNamesFor(testProject, testRegion, auditCaller{account: auditLA, partition: "aws"}, guarddutyLanding)
	alarm := func(t *testing.T, edit func(m map[string]any)) metricAlarm {
		t.Helper()

		m := gdAlarmBody(auditSecurity, "delayed")
		if edit != nil {
			edit(m)
		}

		var a metricAlarm
		require.NoError(t, json.Unmarshal([]byte(auditJSON(t, m)), &a))

		return a
	}
	suffix := auditSecurity + "-delayed"

	t.Run("名前のアカウントのルールの、名前の種類の metric を、受けの Bucket から保管庫への複製について見れば真", func(t *testing.T) {
		t.Parallel()

		assert.True(t, watchesReplicationRule(alarm(t, nil), v, suffix))
	})

	for name, edit := range map[string]func(m map[string]any){
		"滞りの alarm が失敗の metric": func(m map[string]any) { m["MetricName"] = "OperationsFailedReplication" },
		"別の namespace":          func(m map[string]any) { m["Namespace"] = "Custom" },
		"別のルール":                 func(m map[string]any) { m["Dimensions"] = gdAlarmBody(auditAdmin, "delayed")["Dimensions"] },
		"dimension が足りない":       func(m map[string]any) { m["Dimensions"] = m["Dimensions"].([]map[string]string)[:2] },
		"余分な dimension": func(m map[string]any) {
			m["Dimensions"] = append(append([]map[string]string{}, m["Dimensions"].([]map[string]string)...), map[string]string{"Name": "StorageType", "Value": "x"})
		},
		"別の送り先": func(m map[string]any) {
			m["Dimensions"] = []map[string]string{{"Name": "SourceBucket", "Value": gdRetry(auditLanding)}, {"Name": "DestinationBucket", "Value": "other"}, {"Name": "RuleId", "Value": "guardduty-to-vault-" + auditSecurity}}
		},
	} {
		t.Run(name+"なら偽", func(t *testing.T) {
			t.Parallel()

			assert.False(t, watchesReplicationRule(alarm(t, edit), v, suffix))
		})
	}

	t.Run("失敗の alarm は OperationsFailedReplication を見るときだけ真で、ReplicationLatency なら偽", func(t *testing.T) {
		t.Parallel()

		failed := gdAlarmBody(auditSecurity, "failed")

		var a metricAlarm
		require.NoError(t, json.Unmarshal([]byte(auditJSON(t, failed)), &a))
		assert.True(t, watchesReplicationRule(a, v, auditSecurity+"-failed"))

		a.MetricName = "ReplicationLatency"
		assert.False(t, watchesReplicationRule(a, v, auditSecurity+"-failed"))
	})

	t.Run("名前の末尾が知らない種類なら偽", func(t *testing.T) {
		t.Parallel()

		assert.False(t, watchesReplicationRule(alarm(t, nil), v, auditSecurity+"-other"))
		assert.False(t, watchesReplicationRule(alarm(t, nil), v, "nodash"))
	})
}

func Test_retiredIDs(t *testing.T) {
	t.Parallel()

	t.Run("外す env の順にアカウントの ID を返す", func(t *testing.T) {
		t.Parallel()

		assert.Equal(t, []string{auditDev, auditSecurity}, retiredIDs(map[string]string{"security": auditSecurity, "dev": auditDev}, []string{"dev", "security"}))
		assert.Empty(t, retiredIDs(map[string]string{"dev": auditDev}, nil))
	})
}

func Test_readGuardDutyRetirement(t *testing.T) {
	t.Parallel()

	t.Run("workload root の GuardDuty の書き手の env と、local.guardduty_retired_envs の字面を読む", func(t *testing.T) {
		t.Parallel()

		writer, got, err := readGuardDutyRetirement(gdOptionsWith(retireRootTF([]string{"dev", "stg"})))
		require.NoError(t, err)
		assert.Equal(t, "security", writer)
		assert.Equal(t, []string{"dev", "stg"}, got)

		_, empty, err := readGuardDutyRetirement(gdOptions())
		require.NoError(t, err)
		assert.Empty(t, empty)
	})

	t.Run("書き手の無い root なら errPrecondition", func(t *testing.T) {
		t.Parallel()

		_, _, err := readGuardDutyRetirement(gdOptionsWith(auditModuleTF(`project = "tabp"`, `retention_days = 365`)))
		require.ErrorIs(t, err, errPrecondition)
	})

	for name, root := range map[string]string{
		"local が無い":    strings.Replace(auditGDRootTF, "guardduty_retired_envs = []\n", "", 1),
		"参照を含む":        strings.Replace(auditGDRootTF, "guardduty_retired_envs = []", "guardduty_retired_envs = local.x", 1),
		"同じ env が2回":   retireRootTF([]string{"dev", "dev"}),
		"env の名前の形でない": retireRootTF([]string{"Dev"}),
		"数字だけの値":       retireRootTF([]string{"123456789012"}),
	} {
		t.Run(name+"なら errDeclShape", func(t *testing.T) {
			t.Parallel()

			_, _, err := readGuardDutyRetirement(gdOptionsWith(root))
			require.ErrorIs(t, err, errDeclShape)
		})
	}
}

func Test_envListLocal(t *testing.T) {
	t.Parallel()

	parse := func(t *testing.T, src string) []string {
		t.Helper()

		body, err := parseFile(readFiles(map[string]string{"m.tf": src}), "m.tf")
		require.NoError(t, err)

		got, err := envListLocal(body, "xs")
		require.NoError(t, err)

		return got
	}

	t.Run("名指した local の env の名前を順に読み、空の list は空にする", func(t *testing.T) {
		t.Parallel()

		assert.Equal(t, []string{"b", "a"}, parse(t, "locals {\nxs = [\"b\", \"a\"]\n}\n"))
		assert.Equal(t, []string{}, parse(t, "locals {\nxs = []\n}\n"))
	})

	t.Run("list でなければ、local の名前を添えて errDeclShape", func(t *testing.T) {
		t.Parallel()

		body, err := parseFile(readFiles(map[string]string{"m.tf": "locals {\nxs = \"a\"\n}\n"}), "m.tf")
		require.NoError(t, err)

		_, err = envListLocal(body, "xs")
		require.ErrorIs(t, err, errDeclShape)
		assert.Contains(t, err.Error(), "xs が list ではありません")
	})
}

func Test_alarmSet_otherNames(t *testing.T) {
	t.Parallel()

	t.Run("composite と log の alarm の名前をその順に返す", func(t *testing.T) {
		t.Parallel()

		var s alarmSet
		require.NoError(t, json.Unmarshal([]byte(`{"CompositeAlarms":[{"AlarmName":"c1"}],"LogAlarms":[{"AlarmName":"l1"},{"AlarmName":"l2"}],"MetricAlarms":[{"AlarmName":"m"}]}`), &s))
		assert.Equal(t, []string{"c1", "l1", "l2"}, s.otherNames())
	})

	t.Run("どちらの欄も無ければ空を返す", func(t *testing.T) {
		t.Parallel()

		assert.Empty(t, alarmSet{}.otherNames())
	})
}

func Test_checkDeclaredReplicationAlarms(t *testing.T) {
	t.Parallel()

	v := withFindingAccounts(auditNamesFor(testProject, testRegion, auditCaller{account: auditLA, partition: "aws"}, guarddutyLanding), map[string]string{"admin": auditAdmin, "security": auditSecurity})
	metrics := func(t *testing.T, bodies ...map[string]any) []metricAlarm {
		t.Helper()

		var s alarmSet
		require.NoError(t, json.Unmarshal(gdAlarmSetOf(t, bodies...).stdout, &s))

		return *s.Metric
	}

	t.Run("宣言の名前ごとに、ただ1つ在りルールの metric を見る alarm を ✅ にする", func(t *testing.T) {
		t.Parallel()

		var out bytes.Buffer

		rep := newReport(&out, "x")
		checkDeclaredReplicationAlarms(rep, v, metrics(t, gdAlarmSetBodies(auditAdmin, auditSecurity)...), v.landingBase+replicationAlarmInfix)
		require.NoError(t, rep.result())
		assert.Equal(t, 4*2, strings.Count(out.String(), "✅"))
	})

	t.Run("宣言の名前の alarm が無ければ、その名前ごとに NG", func(t *testing.T) {
		t.Parallel()

		var out bytes.Buffer

		rep := newReport(&out, "x")
		checkDeclaredReplicationAlarms(rep, v, metrics(t, gdAlarmSetBodies(auditAdmin)...), v.landingBase+replicationAlarmInfix)
		require.ErrorIs(t, rep.result(), errNG)
		assert.Equal(t, 2, strings.Count(out.String(), "の alarm がただ1つ在る（0 件）"))
	})
}
