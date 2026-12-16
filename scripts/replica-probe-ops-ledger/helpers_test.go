package main

import (
	"bytes"
	"encoding/json"
	"io"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"terraform-aws-boilerplate/scripts/lib/replica"
	"terraform-aws-boilerplate/scripts/lib/replica/replicatest"
)

// 合成の値。アカウント ID は 111111111111 だけを使う。
const (
	work    = "/work"
	region  = "ap-northeast-1"
	thisRun = "itol1a2b3c4d5"
	account = "111111111111"
	suffix  = "-" + account + "-" + region + "-an"
	tail    = " --region " + region + " --output json"

	ledgerKeyID    = "11111111-1111-4111-8111-111111111111"
	accessLogKeyID = "22222222-2222-4222-8222-222222222222"
	ledgerKeyARN   = "arn:aws:kms:" + region + ":" + account + ":key/" + ledgerKeyID
	logKeyARN      = "arn:aws:kms:" + region + ":" + account + ":key/" + accessLogKeyID

	name      = thisRun + "-sandbox-ops-ledger"
	bucket    = name + suffix
	accessLog = name + "-access-log"
	versionID = "v1.aBcDeF"
)

var (
	now  = time.Date(2026, 12, 5, 0, 30, 0, 0, time.UTC)
	body = filepath.Join(work, probeFile)
)

const declJSON = `{"usecase":"ops-ledger","name_prefix":"itol","project_max_length":13,"fixture_vars":["integration_role_arn"],
"kinds":{
"s3-bucket":{"names":[{"name":"sandbox-ops-ledger","output":"bucket_name"}],"delete":"none"},
"kms-key":{"keys":[{"arn_output":"kms_key_arn","id_output":"kms_key_id"},{"arn_output":"access_log_kms_key_arn","id_output":"access_log_kms_key_id"}],"delete":"none"},
"kms-alias":{"names":[{"name":"sandbox-ops-ledger","output":"kms_alias_name"},{"name":"sandbox-ops-ledger-access-log","output":"access_log_kms_alias_name"}],"delete":"none"},
"log-group":{"names":[{"name":"sandbox-ops-ledger-access-log","output":"log_group_name"}],"delete":"none"},
"log-delivery-source":{"names":[{"name":"sandbox-ops-ledger-access-log","output":"delivery_source_name"}],"delete":"none"},
"log-delivery-destination":{"names":[{"name":"sandbox-ops-ledger-access-log","output":"delivery_destination_name"}],"delete":"none"}},
"residue":[{"kind":"kms-key","state":"PendingDeletion","deletion_after_days":30,"tolerance_hours":24}],
"probes":["settings","write","lock"],
"destroy":["clean"]}`

func toJSON(t *testing.T, v any) string {
	t.Helper()

	raw, err := json.Marshal(v)
	require.NoError(t, err)

	return string(raw)
}

// forbidden は、公開の面に出てはならない合成の値。
var forbidden = []string{account, ledgerKeyID, accessLogKeyID, thisRun, "itol", "sandbox", "alias/", "arn:", "/work", "replica-probe/", versionID}

func assertPublic(t *testing.T, out string) {
	t.Helper()

	replicatest.AssertPublic(t, out, forbidden...)
}

// testRecord は、宣言の names と keys の順の記録。
func testRecord() replica.Record {
	return replica.Record{
		Project: thisRun, Region: region,
		Resources: map[string][]string{
			"s3-bucket": {bucket}, "kms-key": {ledgerKeyARN, logKeyARN}, "kms-alias": {"alias/" + name, "alias/" + accessLog},
			"log-group": {accessLog}, "log-delivery-source": {accessLog}, "log-delivery-destination": {accessLog},
		},
		Outputs: map[string]string{
			"bucket_name": bucket, "kms_key_arn": ledgerKeyARN, "kms_key_id": ledgerKeyID, "access_log_kms_key_arn": logKeyARN, "access_log_kms_key_id": accessLogKeyID,
			"kms_alias_name": "alias/" + name, "access_log_kms_alias_name": "alias/" + accessLog, "log_group_name": accessLog,
			"delivery_source_name": accessLog, "delivery_destination_name": accessLog,
		},
	}
}

func testLedger() ledger {
	return ledger{bucket: bucket, region: region, keyARN: ledgerKeyARN, accessLogKeyARN: logKeyARN}
}

// harness は、偽の aws・file を持つ replica.Env。宣言は decl.json に置く。
type harness struct {
	env replica.Env
	aws *replicatest.FakeAWS
	fs  *replicatest.FakeFS
}

func newHarness(t *testing.T, responses map[string]replicatest.Result) *harness {
	t.Helper()

	h := &harness{aws: replicatest.NewFakeAWS(t, responses), fs: replicatest.NewFakeFS(map[string][]byte{"decl.json": []byte(declJSON)})}
	h.env = replica.Env{
		AWS: h.aws.Run, Terraform: replicatest.NewFakeTF(t).Run, ReadFile: h.fs.ReadFile, WriteFile: h.fs.WriteFile, MkdirAll: h.fs.MkdirAll, Stdout: io.Discard,
	}

	return h
}

func (h *harness) withRecord(t *testing.T, rec replica.Record) *harness {
	t.Helper()

	h.fs.Files[filepath.Join(work, replica.RecordFile)] = []byte(toJSON(t, rec))

	return h
}

// withResult は、同じ run の段 step の結果を置く。
func (h *harness) withResult(step, result string) *harness {
	h.fs.Files[filepath.Join(work, replica.ResultsDir, step)] = []byte(result)

	return h
}

func stageArgs(step string) replica.Args {
	return replica.Args{Step: step, Decl: "decl.json", Region: region, Run: thisRun, Work: work}
}

// fixedClock は、呼ばれるたびに at の次の値を返す clock。値が尽きたら最後の値を返し続ける。
func fixedClock(at ...time.Time) clock {
	i := 0

	return clock{now: func() time.Time {
		t := at[min(i, len(at)-1)]
		i++

		return t
	}}
}

// newStage は、段の中の関数を直に呼ぶための Stage と、その出力を返す。
func newStage(t *testing.T, h *harness, args replica.Args) (*replica.Stage, *bytes.Buffer) {
	t.Helper()

	var out bytes.Buffer

	decl, err := replica.ReadDeclaration(h.fs.ReadFile, "decl.json")
	require.NoError(t, err)

	return &replica.Stage{Args: args, Decl: decl, Env: h.env, Report: replica.NewReport(&out)}, &out
}

// runStage は、段の中身を1回呼び、出力と、段の error と、Report の結果を返す。
func runStage(t *testing.T, h *harness, args replica.Args, step func(*replica.Stage) error) (string, error, error) {
	t.Helper()

	s, out := newStage(t, h, args)
	err := step(s)
	assertPublic(t, out.String())

	return out.String(), err, s.Report.Result()
}

func resourceDeny(operation, action string) replicatest.Result {
	return replicatest.CLIFailure(replicatest.ExplicitDenyStderr("AccessDenied", operation, action, "resource-based"))
}

func identityDeny(operation, action string) replicatest.Result {
	return replicatest.CLIFailure(replicatest.ExplicitDenyStderr("AccessDenied", operation, action, "identity-based"))
}

func cliError(code, operation string) replicatest.Result {
	return replicatest.CLIFailure("\nAn error occurred (" + code + ") when calling the " + operation + " operation: x\n")
}
