package main

import (
	"bytes"
	"encoding/json"
	"io"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"terraform-aws-boilerplate/scripts/lib/publicdiag"
	"terraform-aws-boilerplate/scripts/lib/replica"
	"terraform-aws-boilerplate/scripts/lib/replica/replicatest"
)

const (
	work    = "/work"
	region  = "ap-northeast-1"
	east    = "us-east-1"
	thisRun = "iton1a2b3c4d1"
	account = "111111111111"

	keyID      = "11111111-1111-4111-8111-111111111111"
	keyARN     = "arn:aws:kms:" + region + ":" + account + ":key/" + keyID
	eastKeyID  = "22222222-2222-4222-8222-222222222222"
	eastKeyARN = "arn:aws:kms:" + east + ":" + account + ":key/" + eastKeyID

	sp            = thisRun + "-sandbox-ops-"
	topic         = sp + "notification"
	eastTopic     = sp + "notification-us-east-1"
	alias         = "alias/" + topic
	eastAlias     = "alias/" + eastTopic
	heartbeatRole = sp + "heartbeat"
	chatRole      = sp + "chat"
	chatPolicy    = sp + "chat-read"
	group         = sp + "heartbeat"
	eastGroup     = sp + "us-east-1"
	schedule      = sp + "heartbeat"
	eastSchedule  = sp + "us-east-1"

	topicARN         = "arn:aws:sns:" + region + ":" + account + ":" + topic
	eastTopicARN     = "arn:aws:sns:" + east + ":" + account + ":" + eastTopic
	heartbeatRoleARN = "arn:aws:iam::" + account + ":role/" + heartbeatRole
	chatPolicyARN    = "arn:aws:iam::" + account + ":policy/" + chatPolicy
)

const declJSON = `{"usecase":"ops-notification","name_prefix":"iton","project_max_length":16,"fixture_vars":["permissions_boundary_arn"],
"kinds":{
"sns-topic":{"names":[{"name":"sandbox-ops-notification","output":"topic_name"},
{"name":"sandbox-ops-notification-us-east-1","output":"east_topic_name","region":"us-east-1"}],"delete":"none"},
"kms-key":{"keys":[{"arn_output":"key_arn","id_output":"key_id"},{"arn_output":"east_key_arn","id_output":"east_key_id","region":"us-east-1"}],"delete":"none"},
"kms-alias":{"names":[{"name":"sandbox-ops-notification","output":"alias_name"},
{"name":"sandbox-ops-notification-us-east-1","output":"east_alias_name","region":"us-east-1"}],"delete":"none"},
"iam-role":{"names":[{"name":"sandbox-ops-heartbeat","output":"heartbeat_role_name"},{"name":"sandbox-ops-chat","output":"chat_role_name"}],"delete":"none"},
"iam-policy":{"names":[{"name":"sandbox-ops-chat-read","output":"chat_policy_name"}],"delete":"none"},
"scheduler-schedule-group":{"names":[{"name":"sandbox-ops-heartbeat","output":"group_name"},
{"name":"sandbox-ops-us-east-1","output":"east_group_name","region":"us-east-1"}],"delete":"none"},
"scheduler-schedule":{"names":[{"name":"sandbox-ops-heartbeat","output":"schedule_name"},
{"name":"sandbox-ops-us-east-1","output":"east_schedule_name","region":"us-east-1"}],"delete":"none"}},
"residue":[{"kind":"kms-key","state":"PendingDeletion","deletion_after_days":30,"tolerance_hours":24}],
"probes":["wiring"],
"destroy":["clean"]}`

var forbidden = []string{account, keyID, eastKeyID, thisRun, "iton", "alias/", "arn:", "https://", "/work"}

func assertPublic(t *testing.T, out string) {
	t.Helper()

	replicatest.AssertPublic(t, out, forbidden...)
}

func toJSON(t *testing.T, v any) string {
	t.Helper()

	raw, err := json.Marshal(v)
	require.NoError(t, err)

	return string(raw)
}

func testRecord() replica.Record {
	return replica.Record{
		Project: thisRun, Region: region,
		Resources: map[string][]string{
			"sns-topic":                {topic, eastTopic},
			"kms-key":                  {keyARN, eastKeyARN},
			"kms-alias":                {alias, eastAlias},
			"iam-role":                 {heartbeatRole, chatRole},
			"iam-policy":               {chatPolicy},
			"scheduler-schedule-group": {group, eastGroup},
			"scheduler-schedule":       {schedule, eastSchedule},
		},
		Outputs: map[string]string{
			"topic_name": topic, "east_topic_name": eastTopic,
			"key_arn": keyARN, "key_id": keyID, "east_key_arn": eastKeyARN, "east_key_id": eastKeyID,
			"alias_name": alias, "east_alias_name": eastAlias,
			"heartbeat_role_name": heartbeatRole, "chat_role_name": chatRole, "chat_policy_name": chatPolicy,
			"group_name": group, "east_group_name": eastGroup, "schedule_name": schedule, "east_schedule_name": eastSchedule,
		},
	}
}

func homePlace() place {
	return place{region: region, label: "この run の", topic: topic, keyARN: keyARN, group: group, schedule: schedule}
}

func eastPlace() place {
	return place{region: east, label: "この run の us-east-1 の", topic: eastTopic, keyARN: eastKeyARN, group: eastGroup, schedule: eastSchedule}
}

func testReplica() replicaSet {
	return replicaSet{
		partition: "aws", account: account, home: homePlace(), east: eastPlace(),
		heartbeatRole: heartbeatRole, chatRole: chatRole, chatPolicy: chatPolicy,
	}
}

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

func stageArgs() replica.Args {
	return replica.Args{Step: "wiring", Decl: "decl.json", Region: region, Run: thisRun, Work: work}
}

func runCheck(t *testing.T, h *harness, check func(*replica.Stage) error) (string, error, error) {
	t.Helper()

	var out bytes.Buffer

	decl, err := replica.ReadDeclaration(h.fs.ReadFile, "decl.json")
	require.NoError(t, err)

	s := &replica.Stage{Args: stageArgs(), Decl: decl, Env: h.env, Report: replica.NewReport(&out).Guard(thisRun)}
	err = check(s)
	assertPublic(t, out.String())

	return out.String(), err, s.Report.Result()
}

func at(check func(*replica.Stage, replicaSet, place) error, p place) func(*replica.Stage) error {
	return func(s *replica.Stage) error { return check(s, testReplica(), p) }
}

// cliError は、認可の後の失敗（code の API のエラー）の応答。
func cliError(code, operation string) replicatest.Result {
	return replicatest.CLIFailure("\nAn error occurred (" + code + ") when calling the " + operation + " operation: x\n")
}

func cliErrorFields(t *testing.T, code string) []publicdiag.Field {
	t.Helper()

	var ae *replica.AWSError
	require.ErrorAs(t, cliError(code, "Op").Err, &ae)

	return ae.Fields
}

func tail(r string) string { return " --region " + r + " --output json" }

func topicCallIn(r, arn string) string {
	return "sns get-topic-attributes --topic-arn " + arn + tail(r)
}

func scheduleCallIn(r, g, n string) string {
	return "scheduler get-schedule --group-name=" + g + " --name=" + n + tail(r)
}

var (
	homeTopicCall    = topicCallIn(region, topicARN)
	eastTopicCall    = topicCallIn(east, eastTopicARN)
	homeScheduleCall = scheduleCallIn(region, group, schedule)
	eastScheduleCall = scheduleCallIn(east, eastGroup, eastSchedule)
	chatCall         = "iam list-attached-role-policies --role-name=" + chatRole + " --no-paginate --output json"
)

func topicJSON(arn, key string) string {
	return `{"Attributes":{"TopicArn":"` + arn + `","KmsMasterKeyId":"` + key + `","Owner":"` + account + `"}}`
}

func scheduleJSON(g, n, state, target, role string) string {
	return `{"Arn":"arn:aws:scheduler:x:` + account + `:schedule/` + g + `/` + n + `","Name":"` + n + `","GroupName":"` + g + `","State":"` + state +
		`","ScheduleExpression":"cron(0 9 * * ? *)","Target":{"Arn":"` + target + `","RoleArn":"` + role + `","Input":"{}"}}`
}

func attachedJSON(arns ...string) string {
	items := make([]string, 0, len(arns))
	for _, a := range arns {
		items = append(items, `{"PolicyName":"x","PolicyArn":"`+a+`"}`)
	}

	return `{"AttachedPolicies":[` + strings.Join(items, ",") + `],"IsTruncated":false}`
}

func wiringResponses(edit map[string]replicatest.Result) map[string]replicatest.Result {
	responses := map[string]replicatest.Result{
		homeTopicCall:    {Out: topicJSON(topicARN, keyARN)},
		eastTopicCall:    {Out: topicJSON(eastTopicARN, eastKeyARN)},
		homeScheduleCall: {Out: scheduleJSON(group, schedule, "ENABLED", topicARN, heartbeatRoleARN)},
		eastScheduleCall: {Out: scheduleJSON(eastGroup, eastSchedule, "ENABLED", eastTopicARN, heartbeatRoleARN)},
		chatCall:         {Out: attachedJSON(chatPolicyARN)},
	}

	for k, v := range edit {
		responses[k] = v
	}

	return responses
}
