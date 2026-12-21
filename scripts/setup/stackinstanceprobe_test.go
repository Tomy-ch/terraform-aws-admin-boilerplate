package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"terraform-aws-boilerplate/scripts/lib/fakeexec"
)

const (
	spAccount   = "111111111111"
	spSSORole   = "AWSReservedSSO_organization_admin_0123"
	spCallerArn = "arn:aws:sts::" + spAccount + ":assumed-role/" + spSSORole + "/owner"
	spPrincipal = "arn:aws:iam::" + spAccount + ":role/aws-reserved/sso.amazonaws.com/ap-northeast-1/" + spSSORole
	spRoot      = "r-ab12"
	typeArnUS   = "arn:aws:cloudformation:us-east-1::type/resource/AWS-IAM-Role"
)

var (
	spName = "g559p" + strconv.FormatInt(testNow.Unix(), 10)
	spOU   = probeOU(spRoot, testNow)
)

func spDenied(resource string) string {
	return "An error occurred (AccessDenied) when calling the UpdateStackInstances operation: User: arn:aws:sts::" + spAccount +
		":assumed-role/x/g559p-probe is not authorized to perform: cloudformation:UpdateStackInstances on resource: " + resource +
		" because no identity-based policy allows the cloudformation:UpdateStackInstances action"
}

const spValidation = "An error occurred (ValidationError) when calling the UpdateStackInstances operation: OU does not exist"

// spRequest は、role（suffix）の資格情報で打つ UpdateStackInstances の引数の列（--output・--region を除く）。
func spRequest(suffix string, regions ...string) string {
	return strings.Join(append([]string{"cloudformation", "update-stack-instances", "--stack-set-name", spName,
		"--deployment-targets", `{"OrganizationalUnitIds":["` + spOU + `"]}`, "--regions"}, regions...), " ") + " --as AK-" + suffix
}

func spRoleArn(suffix string) string {
	return "arn:aws:iam::" + spAccount + ":role/g559p/" + spName + "-" + suffix
}

func spCreds(suffix string) awsResult {
	return ok(`{"Credentials":{"AccessKeyId":"AK-` + suffix + `","SecretAccessKey":"s","SessionToken":"t"}}`)
}

func spAssume(suffix string) string {
	return "sts assume-role --role-arn " + spRoleArn(suffix) + " --role-session-name g559p-probe --duration-seconds 900"
}

func spCreateRole(suffix string) string {
	return "iam create-role --role-name " + spName + "-" + suffix + " --path /g559p/ --assume-role-policy-document " + trustPolicy("aws", spAccount, spPrincipal)
}

func spPutPolicy(suffix, doc string) string {
	return "iam put-role-policy --role-name " + spName + "-" + suffix + " --policy-name g559p-probe --policy-document " + doc
}

var spCreateStackSet = "cloudformation create-stack-set --stack-set-name " + spName + " --template-body " + probeTemplate +
	" --permission-model SERVICE_MANAGED --auto-deployment Enabled=false --capabilities CAPABILITY_IAM"

// spCleanup は、片付けの書き込みの並び。
func spCleanup() []string {
	return []string{
		"cloudformation delete-stack-set --stack-set-name " + spName,
		"iam delete-role --role-name " + spName + "-d0",
		"iam delete-role-policy --role-name " + spName + "-a --policy-name g559p-probe",
		"iam delete-role --role-name " + spName + "-a",
		"iam delete-role-policy --role-name " + spName + "-t --policy-name g559p-probe",
		"iam delete-role --role-name " + spName + "-t",
	}
}

// probeWorld は、期待どおりの実環境（D0 は拒否、A は通過、T は provider の region だけ通過）。
func probeWorld(t *testing.T) *fakeAWS {
	t.Helper()

	r := map[string]awsResult{
		"sts get-caller-identity":                                             ok(`{"Account":"` + spAccount + `","Arn":"` + spCallerArn + `"}`),
		"organizations describe-organization":                                 ok(`{"Organization":{"MasterAccountId":"` + spAccount + `"}}`),
		"iam get-role --role-name " + spSSORole:                               ok(`{"Role":{"Arn":"` + spPrincipal + `"}}`),
		"iam list-roles --path-prefix /g559p/":                                ok(`{"Roles":[]}`),
		"cloudformation list-stack-sets --status ACTIVE":                      ok(`{"Summaries":[{"StackSetName":"tabp-break-glass"}]}`),
		"organizations list-roots":                                            ok(`{"Roots":[{"Id":"` + spRoot + `"}]}`),
		"cloudformation list-stack-set-operations --stack-set-name " + spName: ok(`{"Summaries":[{"Status":"SUCCEEDED"}]}`),
		spCreateStackSet:                                                      ok("{}"),
		spCreateRole("d0"):                                                    ok("{}"), spCreateRole("a"): ok("{}"), spCreateRole("t"): ok("{}"),
		spPutPolicy("a", allowPolicy()):                                      ok(""),
		spPutPolicy("t", targetPolicy("aws", spAccount, testRegion, spName)): ok(""),
		spAssume("d0"): spCreds("d0"), spAssume("a"): spCreds("a"), spAssume("t"): spCreds("t"),
		spRequest("t", testRegion): fail(t, spValidation),
	}
	r["organizations describe-organizational-unit --organizational-unit-id "+spOU] = fail(t, "An error occurred (OrganizationalUnitNotFoundException) when calling the DescribeOrganizationalUnit operation: x")

	for _, rs := range [][]string{{testRegion}, {"us-east-1"}, {testRegion, "us-east-1"}} {
		r[spRequest("d0", rs...)] = fail(t, spDenied(typeArnUS))
		r[spRequest("a", rs...)] = fail(t, spValidation)
	}

	r[spRequest("t", "us-east-1")] = fail(t, spDenied(typeArnUS))
	r[spRequest("t", testRegion, "us-east-1")] = fail(t, spDenied(typeArnUS))

	for _, w := range spCleanup() {
		r[w] = ok("")
	}

	return newFakeAWS(t, r)
}

// spAsAWS は、引き受けた資格情報の AccessKeyId を「--as <id>」として引数に足し、f に渡す（--output・--region の前に置く）。
func spAsAWS(f *fakeAWS) func(env []string) awsFunc {
	return func(env []string) awsFunc {
		var key string

		for _, kv := range env {
			if v, found := strings.CutPrefix(kv, "AWS_ACCESS_KEY_ID="); found {
				key = v
			}
		}

		return func(args ...string) awsResult {
			n := len(args) - 4
			a := append(append(append([]string{}, args[:n]...), "--as", key), args[n:]...)

			return f.fn()(a...)
		}
	}
}

func spOptions(f *fakeAWS, region string) options {
	return options{project: testProject, region: region, now: func() time.Time { return testNow }, sleep: func(time.Duration) {}, awsAs: spAsAWS(f)}
}

func spRun(t *testing.T, f *fakeAWS, input string, tty bool) (string, error) {
	t.Helper()

	var out bytes.Buffer

	term := newTerminal(strings.NewReader(input), &out, tty)
	term.notify = func(chan<- os.Signal) func() { return func() {} }
	err := probeStackInstanceRegions(spOptions(f, testRegion), testClient(f, stackInstanceProbeWrites...), term)

	return out.String(), err
}

// spUpdates は、起動した UpdateStackInstances の引数の列。
func spUpdates(f *fakeAWS) []string {
	var out []string

	for _, j := range f.joined() {
		if strings.HasPrefix(j, "cloudformation update-stack-instances") {
			out = append(out, j)
		}
	}

	return out
}

func Test_probeStackInstanceRegions(t *testing.T) {
	t.Parallel()

	t.Run("期待どおりなら、9通りを判定し、作ったものを消して残り0で成功する", func(t *testing.T) {
		t.Parallel()

		f := probeWorld(t)
		f.seq = map[string][]awsResult{
			spRequest("t", "us-east-1"):             {fail(t, spDenied(typeArnUS)), fail(t, spDenied(typeArnUS))},
			spRequest("t", testRegion, "us-east-1"): {fail(t, spDenied(typeArnUS)), fail(t, spDenied(typeArnUS))},
		}

		out, err := spRun(t, f, testProject+"\n", true)
		require.NoError(t, err)

		writes := f.writes()
		assert.Equal(t, []string{spCreateStackSet, spCreateRole("d0"), spCreateRole("a"), spPutPolicy("a", allowPolicy()), spCreateRole("t"),
			spPutPolicy("t", targetPolicy("aws", spAccount, testRegion, spName))}, writes[:6])
		assert.Equal(t, spCleanup(), writes[len(writes)-6:])
		assert.Len(t, spUpdates(f), 11)
		assert.Equal(t, 9, strings.Count(out, "✅"))
		assert.NotContains(t, out, "❌")
		assert.Contains(t, out, "T（本番の文の写し）・us-east-1 だけ: 拒否（AccessDenied）、resource の型 type（"+typeArnUS+"）。期待は拒否")
		assert.Contains(t, out, "残り 0\n")
	})

	t.Run("T の us-east-1 だけが通れば NG で、片付けはする", func(t *testing.T) {
		t.Parallel()

		f := probeWorld(t)
		f.responses[spRequest("t", "us-east-1")] = fail(t, spValidation)
		f.seq = map[string][]awsResult{
			spRequest("t", testRegion, "us-east-1"): {fail(t, spDenied(typeArnUS)), fail(t, spDenied(typeArnUS))},
		}

		out, err := spRun(t, f, testProject+"\n", true)
		require.ErrorIs(t, err, errNG)
		assert.Equal(t, 1, exitCode(err))
		assert.Contains(t, out, "❌ T（本番の文の写し）・us-east-1 だけ: 通過（ValidationError）。期待は拒否")
		assert.Equal(t, spCleanup(), f.writes()[len(f.writes())-6:])
	})

	t.Run("D0 が拒否を受けなければ、T を判定しない", func(t *testing.T) {
		t.Parallel()

		f := probeWorld(t)
		f.responses[spRequest("d0", testRegion)] = fail(t, spValidation)
		f.seq = map[string][]awsResult{
			spRequest("t", "us-east-1"):             {fail(t, spDenied(typeArnUS)), fail(t, spDenied(typeArnUS))},
			spRequest("t", testRegion, "us-east-1"): {fail(t, spDenied(typeArnUS)), fail(t, spDenied(typeArnUS))},
		}

		out, err := spRun(t, f, testProject+"\n", true)
		require.ErrorIs(t, err, errNG)
		assert.Contains(t, out, "❌ 対照（D0・A）が期待と違うので、T を判定しません")
		assert.NotContains(t, out, "✅ T（")
		assert.Contains(t, out, "情報: T（本番の文の写し）・provider の region だけ: 通過")
	})

	t.Run("A の拒否は、IAM の反映を待って打ち直す", func(t *testing.T) {
		t.Parallel()

		f := probeWorld(t)
		f.seq = map[string][]awsResult{
			spRequest("a", testRegion):              {fail(t, spDenied(typeArnUS)), fail(t, spDenied(typeArnUS)), fail(t, spValidation)},
			spRequest("t", "us-east-1"):             {fail(t, spDenied(typeArnUS)), fail(t, spDenied(typeArnUS))},
			spRequest("t", testRegion, "us-east-1"): {fail(t, spDenied(typeArnUS)), fail(t, spDenied(typeArnUS))},
		}

		_, err := spRun(t, f, testProject+"\n", true)
		require.NoError(t, err)
	})

	t.Run("A が待っても拒否のままなら、対照が崩れたとして NG", func(t *testing.T) {
		t.Parallel()

		f := probeWorld(t)
		f.responses[spRequest("a", "us-east-1")] = fail(t, spDenied(typeArnUS))
		f.seq = map[string][]awsResult{
			spRequest("t", "us-east-1"):             {fail(t, spDenied(typeArnUS)), fail(t, spDenied(typeArnUS))},
			spRequest("t", testRegion, "us-east-1"): {fail(t, spDenied(typeArnUS)), fail(t, spDenied(typeArnUS))},
		}

		out, err := spRun(t, f, testProject+"\n", true)
		require.ErrorIs(t, err, errNG)
		assert.Equal(t, allowTries, strings.Count(strings.Join(spUpdates(f), "\n"), spRequest("a", "us-east-1")))
		assert.Contains(t, out, "T を判定しません")
	})

	t.Run("T の拒否が打ち直しで通れば、判定不能として NG", func(t *testing.T) {
		t.Parallel()

		f := probeWorld(t)
		f.seq = map[string][]awsResult{
			spRequest("t", "us-east-1"):             {fail(t, spDenied(typeArnUS)), fail(t, spValidation)},
			spRequest("t", testRegion, "us-east-1"): {fail(t, spDenied(typeArnUS)), fail(t, spDenied(typeArnUS))},
		}

		out, err := spRun(t, f, testProject+"\n", true)
		require.ErrorIs(t, err, errNG)
		assert.Contains(t, out, "❌ T（本番の文の写し）・us-east-1 だけ: 判定不能（打ち直しで 通過 に変わりました（IAM の反映の遅れの疑い））")
	})

	t.Run("受理された操作は、終わるまで待ってから次を打つ", func(t *testing.T) {
		t.Parallel()

		f := probeWorld(t)
		f.responses[spRequest("a", testRegion)] = ok(`{"OperationId":"op-1"}`)
		desc := "cloudformation describe-stack-set-operation --stack-set-name " + spName + " --operation-id op-1"
		f.seq = map[string][]awsResult{
			desc:                                    {ok(`{"StackSetOperation":{"Status":"RUNNING"}}`), ok(`{"StackSetOperation":{"Status":"FAILED"}}`)},
			spRequest("t", "us-east-1"):             {fail(t, spDenied(typeArnUS)), fail(t, spDenied(typeArnUS))},
			spRequest("t", testRegion, "us-east-1"): {fail(t, spDenied(typeArnUS)), fail(t, spDenied(typeArnUS))},
		}

		out, err := spRun(t, f, testProject+"\n", true)
		require.NoError(t, err)
		assert.Contains(t, out, "A（条件なしで許す）・provider の region だけ: 通過（受理）")

		j := f.joined()
		first := slices.Index(j, spRequest("a", testRegion))
		require.GreaterOrEqual(t, first, 0)
		assert.Equal(t, []string{desc, desc, spRequest("a", "us-east-1")}, j[first+1:first+4])
	})

	t.Run("受理の応答に OperationId が無ければ判定不能", func(t *testing.T) {
		t.Parallel()

		f := probeWorld(t)
		f.responses[spRequest("a", testRegion)] = ok(`{}`)
		f.seq = map[string][]awsResult{
			spRequest("t", "us-east-1"):             {fail(t, spDenied(typeArnUS)), fail(t, spDenied(typeArnUS))},
			spRequest("t", testRegion, "us-east-1"): {fail(t, spDenied(typeArnUS)), fail(t, spDenied(typeArnUS))},
		}

		out, err := spRun(t, f, testProject+"\n", true)
		require.ErrorIs(t, err, errNG)
		assert.Contains(t, out, "❌ A（条件なしで許す）・provider の region だけ: 判定不能（受理の応答に OperationId がありません）")
	})

	t.Run("引き受けの拒否は、IAM の反映を待って打ち直す", func(t *testing.T) {
		t.Parallel()

		f := probeWorld(t)
		f.seq = map[string][]awsResult{
			spAssume("d0"):                          {fail(t, "An error occurred (AccessDenied) when calling the AssumeRole operation: not authorized"), spCreds("d0")},
			spRequest("t", "us-east-1"):             {fail(t, spDenied(typeArnUS)), fail(t, spDenied(typeArnUS))},
			spRequest("t", testRegion, "us-east-1"): {fail(t, spDenied(typeArnUS)), fail(t, spDenied(typeArnUS))},
		}

		_, err := spRun(t, f, testProject+"\n", true)
		require.NoError(t, err)
	})

	t.Run("引き受けの応答に資格情報が欠ければ、打たずに片付ける", func(t *testing.T) {
		t.Parallel()

		f := probeWorld(t)
		f.responses[spAssume("d0")] = ok(`{"Credentials":{"AccessKeyId":"AK-d0"}}`)

		_, err := spRun(t, f, testProject+"\n", true)
		require.ErrorIs(t, err, errAWSResponse)
		assert.Empty(t, spUpdates(f))
		assert.Equal(t, spCleanup(), f.writes()[len(f.writes())-6:])
	})

	t.Run("作る途中で失敗しても、作ったものだけを消す", func(t *testing.T) {
		t.Parallel()

		f := probeWorld(t)
		f.responses[spPutPolicy("a", allowPolicy())] = fail(t, "An error occurred (MalformedPolicyDocument) when calling the PutRolePolicy operation: x")

		out, err := spRun(t, f, testProject+"\n", true)
		require.ErrorIs(t, err, errAWSFailed)
		assert.Equal(t, []string{
			spCreateStackSet, spCreateRole("d0"), spCreateRole("a"), spPutPolicy("a", allowPolicy()),
			"cloudformation delete-stack-set --stack-set-name " + spName,
			"iam delete-role --role-name " + spName + "-d0",
			"iam delete-role --role-name " + spName + "-a",
		}, f.writes())
		assert.Contains(t, out, "残り 0\n")
	})

	t.Run("中断のシグナルを受けたら、打たずに片付ける", func(t *testing.T) {
		t.Parallel()

		f := probeWorld(t)

		var out bytes.Buffer

		term := newTerminal(strings.NewReader(testProject+"\n"), &out, true)
		term.notify = func(c chan<- os.Signal) func() {
			c <- syscall.SIGINT

			return func() {}
		}

		err := probeStackInstanceRegions(spOptions(f, testRegion), testClient(f, stackInstanceProbeWrites...), term)
		require.ErrorIs(t, err, errInterrupted)
		assert.Equal(t, []string{spCreateStackSet, "cloudformation delete-stack-set --stack-set-name " + spName}, f.writes())
	})

	t.Run("消し残りがあれば errProbeCleanup で、終了コードは2", func(t *testing.T) {
		t.Parallel()

		f := probeWorld(t)
		f.seq = map[string][]awsResult{
			spRequest("t", "us-east-1"):             {fail(t, spDenied(typeArnUS)), fail(t, spDenied(typeArnUS))},
			spRequest("t", testRegion, "us-east-1"): {fail(t, spDenied(typeArnUS)), fail(t, spDenied(typeArnUS))},
			"iam list-roles --path-prefix /g559p/":  {ok(`{"Roles":[]}`), ok(`{"Roles":[{"RoleName":"` + spName + `-t"}]}`)},
		}
		f.responses["iam delete-role --role-name "+spName+"-t"] = fail(t, "An error occurred (DeleteConflict) when calling the DeleteRole operation: x")

		out, err := spRun(t, f, testProject+"\n", true)
		require.ErrorIs(t, err, errProbeCleanup)
		assert.Equal(t, 2, exitCode(err))
		assert.Contains(t, out, "残り 1: role "+spName+"-t\n")
	})

	t.Run("片付けの後に残りを読めなければ errProbeCleanup", func(t *testing.T) {
		t.Parallel()

		f := probeWorld(t)
		f.seq = map[string][]awsResult{
			spRequest("t", "us-east-1"):             {fail(t, spDenied(typeArnUS)), fail(t, spDenied(typeArnUS))},
			spRequest("t", testRegion, "us-east-1"): {fail(t, spDenied(typeArnUS)), fail(t, spDenied(typeArnUS))},
			"iam list-roles --path-prefix /g559p/":  {ok(`{"Roles":[]}`), ok(`null`)},
		}

		out, err := spRun(t, f, testProject+"\n", true)
		require.ErrorIs(t, err, errProbeCleanup)
		assert.Contains(t, out, "❌ 残りを読み直せません")
	})

	preconditions := map[string]struct {
		change func(t *testing.T, f *fakeAWS)
		region string
		want   error
		msg    string
	}{
		"前の起動の role が残っていれば、作らない": {func(_ *testing.T, f *fakeAWS) {
			f.responses["iam list-roles --path-prefix /g559p/"] = ok(`{"Roles":[{"RoleName":"g559p1-t"}]}`)
		}, testRegion, errPrecondition, "role g559p1-t"},
		"前の起動の StackSet が残っていれば、作らない": {func(_ *testing.T, f *fakeAWS) {
			f.responses["cloudformation list-stack-sets --status ACTIVE"] = ok(`{"Summaries":[{"StackSetName":"g559p1"}]}`)
		}, testRegion, errPrecondition, "StackSet g559p1"},
		"要求に使う OU が在れば、打たない": {func(_ *testing.T, f *fakeAWS) {
			f.responses["organizations describe-organizational-unit --organizational-unit-id "+spOU] = ok(`{"OrganizationalUnit":{}}`)
		}, testRegion, errPrecondition, "OU の ID が在ります"},
		"OU の読み取りがほかの理由で失敗すれば、打たない": {func(t *testing.T, f *fakeAWS) {
			f.responses["organizations describe-organizational-unit --organizational-unit-id "+spOU] = fail(t, "An error occurred (AccessDeniedException) when calling x")
		}, testRegion, errAWSFailed, ""},
		"Root がちょうど1つでなければ、作らない": {func(_ *testing.T, f *fakeAWS) {
			f.responses["organizations list-roots"] = ok(`{"Roots":[]}`)
		}, testRegion, errAWSResponse, "Root"},
		"root の資格情報なら止まる": {func(_ *testing.T, f *fakeAWS) {
			f.responses["sts get-caller-identity"] = ok(`{"Account":"` + spAccount + `","Arn":"arn:aws:iam::` + spAccount + `:root"}`)
		}, testRegion, errPrecondition, "root"},
		"role のセッションでも IAM user でもなければ止まる": {func(_ *testing.T, f *fakeAWS) {
			f.responses["sts get-caller-identity"] = ok(`{"Account":"` + spAccount + `","Arn":"arn:aws:sts::` + spAccount + `:federated-user/x"}`)
		}, testRegion, errPrecondition, "IAM user"},
		"呼び出し元の ARN を読めなければ止まる": {func(_ *testing.T, f *fakeAWS) {
			f.responses["sts get-caller-identity"] = ok(`{"Account":"` + spAccount + `"}`)
		}, testRegion, errAWSResponse, "ARN"},
		"呼び出し元の role の ARN が空なら止まる": {func(_ *testing.T, f *fakeAWS) {
			f.responses["iam get-role --role-name "+spSSORole] = ok(`{"Role":{}}`)
		}, testRegion, errAWSResponse, "role の ARN"},
		"aws の partition でなければ止まる": {func(_ *testing.T, f *fakeAWS) {
			f.responses["sts get-caller-identity"] = ok(`{"Account":"` + spAccount + `","Arn":"arn:aws-us-gov:sts::` + spAccount + `:assumed-role/r/s"}`)
		}, testRegion, errPrecondition, "partition"},
		"provider の region が us-east-1 なら止まる": {nil, "us-east-1", errPrecondition, "us-east-1"},
	}

	for name, tc := range preconditions {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			f := probeWorld(t)
			if tc.change != nil {
				tc.change(t, f)
			}

			var out bytes.Buffer

			err := probeStackInstanceRegions(spOptions(f, tc.region), testClient(f, stackInstanceProbeWrites...), newTerminal(strings.NewReader(testProject+"\n"), &out, true))
			require.ErrorIs(t, err, tc.want)
			assert.Contains(t, err.Error(), tc.msg)
			assert.Empty(t, f.writes())
		})
	}

	t.Run("IAM user の資格情報なら、その ARN を信頼に名指す", func(t *testing.T) {
		t.Parallel()

		f := probeWorld(t)
		f.responses["sts get-caller-identity"] = ok(`{"Account":"` + spAccount + `","Arn":"arn:aws:iam::` + spAccount + `:user/break-glass/bg"}`)
		f.responses["iam list-roles --path-prefix /g559p/"] = ok(`{"Roles":[{"RoleName":"x"}]}`)

		p := &probe{o: spOptions(f, testRegion), c: testClient(f, stackInstanceProbeWrites...), name: spName}
		_, err := p.preconditions()
		require.ErrorIs(t, err, errPrecondition)

		principal, err := p.principal("user/break-glass/bg")
		require.NoError(t, err)
		assert.Equal(t, "arn:aws:iam::"+spAccount+":user/break-glass/bg", principal)
	})

	t.Run("標準入力が端末でなければ、何も作らない", func(t *testing.T) {
		t.Parallel()

		f := probeWorld(t)
		_, err := spRun(t, f, testProject+"\n", false)
		require.ErrorIs(t, err, errNotTerminal)
		assert.Empty(t, f.writes())
	})

	t.Run("確認の入力が project の名前でなければ、何も作らない", func(t *testing.T) {
		t.Parallel()

		f := probeWorld(t)
		out, err := spRun(t, f, "no\n", true)
		require.ErrorIs(t, err, errNotConfirmed)
		assert.Empty(t, f.writes())
		assert.Contains(t, out, "# 作るもの: StackSet "+spName)
	})
}

func Test_classify(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		r    awsResult
		want result
	}{
		"AccessDenied は拒否で、resource の ID を伏せる": {fail(t, spDenied("arn:aws:cloudformation::111111111111:stackset-target/g559p1:abc/r-ab12")),
			result{outcome: denied, detail: "AccessDenied", resource: "arn:aws:cloudformation::111111111111:stackset-target/g559p1:abc/<root>"}},
		"AccessDeniedException も拒否": {fail(t, "An error occurred (AccessDeniedException) when calling x: no resource"), result{outcome: denied, detail: "AccessDeniedException"}},
		"ValidationError は通過":       {fail(t, spValidation), result{outcome: passed, detail: "ValidationError"}},
		"StackInstanceNotFoundException は通過": {fail(t, "An error occurred (StackInstanceNotFoundException) when calling x: y"),
			result{outcome: passed, detail: "StackInstanceNotFoundException"}},
		"知らない error code は判定不能":   {fail(t, "An error occurred (Throttling) when calling x: y"), result{outcome: undetermined, detail: "Throttling"}},
		"error code の無い失敗は判定不能":   {fail(t, "Could not connect to the endpoint URL"), result{outcome: undetermined, detail: "error code を読めません"}},
		"受理は通過で、OperationId を控える": {ok(`{"OperationId":"op-1"}`), result{outcome: passed, detail: "受理", opID: "op-1"}},
		"受理の応答が JSON でなければ判定不能":   {ok(`x`), result{outcome: undetermined, detail: "受理の応答に OperationId がありません"}},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			got, err := classify(tc.r)
			require.NoError(t, err)
			assert.Equal(t, tc.want, got)
		})
	}

	t.Run("aws を起動できなければエラー", func(t *testing.T) {
		t.Parallel()

		_, err := classify(awsResult{err: os.ErrNotExist})
		require.ErrorIs(t, err, errAWSStart)
	})
}

func Test_targetPolicy(t *testing.T) {
	t.Parallel()

	t.Run("本番の2つの文を、StackSet の名前だけ替えて写す", func(t *testing.T) {
		t.Parallel()

		want := `{"Statement":[` +
			`{"Action":["cloudformation:CreateStackInstances","cloudformation:UpdateStackInstances"],"Effect":"Allow",` +
			`"Resource":["arn:aws:cloudformation:ap-northeast-1:111111111111:stackset/g559p1:*","arn:aws:cloudformation::111111111111:stackset-target/g559p1:*"],` +
			`"Sid":"ManageMemberRoleStackInstances"},` +
			`{"Action":["cloudformation:CreateStackInstances","cloudformation:UpdateStackInstances"],` +
			`"Condition":{"ForAllValues:StringEquals":{"cloudformation:TargetRegion":"ap-northeast-1"},"Null":{"cloudformation:TargetRegion":"false"}},` +
			`"Effect":"Allow","Resource":["arn:aws:cloudformation:ap-northeast-1::type/resource/AWS-IAM-Role"],"Sid":"LimitMemberRoleStackInstanceRegions"}` +
			`],"Version":"2012-10-17"}`
		assert.JSONEq(t, want, targetPolicy("aws", spAccount, testRegion, "g559p1"))
	})
}

func Test_allowPolicy(t *testing.T) {
	t.Parallel()

	t.Run("同じ Action を条件なしで許す", func(t *testing.T) {
		t.Parallel()

		assert.JSONEq(t, `{"Version":"2012-10-17","Statement":[{"Sid":"AllowControl","Effect":"Allow",`+
			`"Action":["cloudformation:CreateStackInstances","cloudformation:UpdateStackInstances"],"Resource":"*"}]}`, allowPolicy())
	})
}

func Test_trustPolicy(t *testing.T) {
	t.Parallel()

	t.Run("アカウントの root を principal に、呼び出し元の主体だけに限る", func(t *testing.T) {
		t.Parallel()

		var doc map[string]any
		require.NoError(t, json.Unmarshal([]byte(trustPolicy("aws", spAccount, spPrincipal)), &doc))
		assert.Equal(t, map[string]any{"Version": "2012-10-17", "Statement": []any{map[string]any{
			"Effect": "Allow", "Principal": map[string]any{"AWS": "arn:aws:iam::" + spAccount + ":root"}, "Action": "sts:AssumeRole",
			"Condition": map[string]any{"ArnEquals": map[string]any{"aws:PrincipalArn": spPrincipal}},
		}}}, doc)
	})
}

func Test_mustJSON(t *testing.T) {
	t.Parallel()

	t.Run("JSON にできない値は panic", func(t *testing.T) {
		t.Parallel()

		assert.Panics(t, func() { mustJSON(func() {}) })
	})
}

func Test_probeOU(t *testing.T) {
	t.Parallel()

	t.Run("Root の ID の後ろと時刻から、OU の ID の形を組む", func(t *testing.T) {
		t.Parallel()

		got := probeOU("r-ab12", time.Unix(1_234_567_890_123, 0))
		assert.Equal(t, "ou-ab12-5597890123", got)
		assert.Regexp(t, `^ou-[a-z0-9]{4,32}-[a-z0-9]{8,32}$`, got)
	})
}

func Test_maskProbeIDs(t *testing.T) {
	t.Parallel()

	t.Run("OU・Root・組織の ID を伏せ、ほかの語は残す", func(t *testing.T) {
		t.Parallel()

		assert.Equal(t, "<ou> <root> <org> user-abcd", maskProbeIDs("ou-ab12-5597890123 r-ab12 o-abcdefghij user-abcd"))
	})
}

func Test_resourceKind(t *testing.T) {
	t.Parallel()

	for in, want := range map[string]string{
		typeArnUS: "type",
		"arn:aws:cloudformation::1:stackset-target/g:a/<root>": "stackset-target",
		"arn:aws:cloudformation:r:1:stackset/g:*":              "stackset",
		"arn:aws:iam::1:role/x":                                "ほか",
		"":                                                     "resource なし",
	} {
		t.Run(want+" を返す", func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, want, resourceKind(in))
		})
	}
}

func Test_regionCases(t *testing.T) {
	t.Parallel()

	t.Run("provider の region だけ・us-east-1 だけ・両方の3通り", func(t *testing.T) {
		t.Parallel()

		assert.Equal(t, []regionCase{
			{"provider の region だけ", []string{"eu-west-1"}}, {"us-east-1 だけ", []string{"us-east-1"}}, {"両方", []string{"eu-west-1", "us-east-1"}},
		}, regionCases("eu-west-1"))
	})
}

func Test_outcome_String(t *testing.T) {
	t.Parallel()

	t.Run("3つの分類の名前", func(t *testing.T) {
		t.Parallel()

		assert.Equal(t, []string{"拒否", "通過", "判定不能"}, []string{denied.String(), passed.String(), undetermined.String()})
	})
}

func Test_hostAWSEnv(t *testing.T) {
	t.Parallel()

	t.Run("渡した env で起動する", func(t *testing.T) {
		t.Parallel()

		bin := filepath.Join(t.TempDir(), "aws")
		fakeexec.Write(t, bin, "#!/bin/sh\necho \"$*|${AWS_ACCESS_KEY_ID}\"\n", 0o700)

		r := hostAWSEnv(bin, []string{"AWS_ACCESS_KEY_ID=AK"})("sts", "get-caller-identity")
		require.NoError(t, r.err)
		assert.Equal(t, "sts get-caller-identity|AK\n", string(r.stdout))
	})

	t.Run("起動できなければ err を返す", func(t *testing.T) {
		t.Parallel()

		r := hostAWSEnv(filepath.Join(t.TempDir(), "missing"), nil)("x", "y")
		require.Error(t, r.err)
	})
}

func Test_childEnv(t *testing.T) {
	t.Parallel()

	t.Run("資格情報を選ぶ変数を外し、渡した env を足す。base は変えない", func(t *testing.T) {
		t.Parallel()

		base := []string{"AWS_PROFILE=owner", "AWS_DEFAULT_PROFILE=d", "AWS_ACCESS_KEY_ID=old", "AWS_SECRET_ACCESS_KEY=old", "AWS_SESSION_TOKEN=old", "AWS_REGION=ap-northeast-1", "PATH=/bin"}
		orig := slices.Clone(base)

		got := childEnv(base, []string{"AWS_ACCESS_KEY_ID=AK", "AWS_SECRET_ACCESS_KEY=S", "AWS_SESSION_TOKEN=T"})
		assert.Equal(t, []string{"AWS_REGION=ap-northeast-1", "PATH=/bin", "AWS_ACCESS_KEY_ID=AK", "AWS_SECRET_ACCESS_KEY=S", "AWS_SESSION_TOKEN=T"}, got)
		assert.Equal(t, orig, base)
	})
}

func Test_operationID(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct{ in, want string }{
		"OperationId を返す": {`{"OperationId":"op-1"}`, "op-1"},
		"欠ければ空":           {`{}`, ""},
		"JSON でなければ空":     {`x`, ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tc.want, operationID([]byte(tc.in)))
		})
	}
}

// spProbe は、前提の読み取りを済ませた状態の probe。
func spProbe(f *fakeAWS) (*probe, *bytes.Buffer) {
	var out bytes.Buffer

	p := &probe{o: spOptions(f, testRegion), c: testClient(f, stackInstanceProbeWrites...), w: &out, name: spName,
		partition: "aws", account: spAccount, ou: spOU, sigs: make(chan os.Signal, 1)}
	p.roles = []probeRole{
		{suffix: "d0", label: "D0（権限なし）", want: []outcome{denied, denied, denied}},
		{suffix: "a", label: "A（条件なしで許す）", policy: allowPolicy(), want: []outcome{passed, passed, passed}},
		{suffix: "t", label: "T（本番の文の写し）", policy: targetPolicy("aws", spAccount, testRegion, spName), want: []outcome{passed, denied, denied}},
	}

	return p, &out
}

func Test_probe_roleName(t *testing.T) {
	t.Parallel()

	t.Run("StackSet の名前に role の接尾辞を付ける", func(t *testing.T) {
		t.Parallel()

		p, _ := spProbe(probeWorld(t))
		assert.Equal(t, spName+"-t", p.roleName(probeRole{suffix: "t"}))
	})
}

func Test_probe_roleArn(t *testing.T) {
	t.Parallel()

	t.Run("path を含む role の ARN を組む", func(t *testing.T) {
		t.Parallel()

		p, _ := spProbe(probeWorld(t))
		assert.Equal(t, spRoleArn("a"), p.roleArn(probeRole{suffix: "a"}))
	})
}

func Test_probe_preconditions(t *testing.T) {
	t.Parallel()

	t.Run("呼び出し元の role の ARN を返し、partition・アカウント・OU を控える", func(t *testing.T) {
		t.Parallel()

		f := probeWorld(t)
		p := &probe{o: spOptions(f, testRegion), c: testClient(f), name: spName}

		principal, err := p.preconditions()
		require.NoError(t, err)
		assert.Equal(t, spPrincipal, principal)
		assert.Equal(t, []string{"aws", spAccount, spOU}, []string{p.partition, p.account, p.ou})
	})
}

func Test_probe_principal(t *testing.T) {
	t.Parallel()

	t.Run("role のセッションは、path を含む role の ARN を読む", func(t *testing.T) {
		t.Parallel()

		p, _ := spProbe(probeWorld(t))
		got, err := p.principal("assumed-role/" + spSSORole + "/owner")
		require.NoError(t, err)
		assert.Equal(t, spPrincipal, got)
	})

	t.Run("root は止まる", func(t *testing.T) {
		t.Parallel()

		p, _ := spProbe(probeWorld(t))
		_, err := p.principal("root")
		require.ErrorIs(t, err, errPrecondition)
	})
}

func Test_probe_leftovers(t *testing.T) {
	t.Parallel()

	t.Run("接頭辞の role と、接頭辞の ACTIVE の StackSet だけを数える", func(t *testing.T) {
		t.Parallel()

		f := probeWorld(t)
		f.responses["iam list-roles --path-prefix /g559p/"] = ok(`{"Roles":[{"RoleName":"g559p1-a"}]}`)
		f.responses["cloudformation list-stack-sets --status ACTIVE"] = ok(`{"Summaries":[{"StackSetName":"g559p1"},{"StackSetName":"tabp-break-glass"}]}`)

		p, _ := spProbe(f)
		names, err := p.leftovers()
		require.NoError(t, err)
		assert.Equal(t, []string{"role g559p1-a", "StackSet g559p1"}, names)
	})

	t.Run("StackSet の一覧を読めなければエラー", func(t *testing.T) {
		t.Parallel()

		f := probeWorld(t)
		f.responses["cloudformation list-stack-sets --status ACTIVE"] = fail(t, "An error occurred (AccessDenied) when calling x")

		p, _ := spProbe(f)
		_, err := p.leftovers()
		require.ErrorIs(t, err, errAWSFailed)
	})
}

func Test_probe_noLeftovers(t *testing.T) {
	t.Parallel()

	t.Run("残りが無ければ nil", func(t *testing.T) {
		t.Parallel()

		p, _ := spProbe(probeWorld(t))
		require.NoError(t, p.noLeftovers())
	})
}

func Test_probe_interrupted(t *testing.T) {
	t.Parallel()

	t.Run("シグナルを受けていれば errInterrupted、無ければ nil", func(t *testing.T) {
		t.Parallel()

		p, _ := spProbe(probeWorld(t))
		require.NoError(t, p.interrupted())

		p.sigs <- syscall.SIGTERM
		require.ErrorIs(t, p.interrupted(), errInterrupted)
	})
}

func Test_probe_wait(t *testing.T) {
	t.Parallel()

	t.Run("待つ間に受けたシグナルで errInterrupted", func(t *testing.T) {
		t.Parallel()

		p, _ := spProbe(probeWorld(t))

		var slept []time.Duration

		p.o.sleep = func(d time.Duration) {
			slept = append(slept, d)
			p.sigs <- syscall.SIGINT
		}

		require.ErrorIs(t, p.wait(time.Second), errInterrupted)
		assert.Equal(t, []time.Duration{time.Second}, slept)
	})

	t.Run("待つ前に受けていれば、待たずに errInterrupted", func(t *testing.T) {
		t.Parallel()

		p, _ := spProbe(probeWorld(t))
		p.o.sleep = func(time.Duration) { t.Error("待ってはいけません") }
		p.sigs <- syscall.SIGINT

		require.ErrorIs(t, p.wait(time.Second), errInterrupted)
	})
}

func Test_probe_run(t *testing.T) {
	t.Parallel()

	t.Run("StackSet の作成が失敗すれば、role を作らない", func(t *testing.T) {
		t.Parallel()

		f := probeWorld(t)
		f.responses[spCreateStackSet] = fail(t, "An error occurred (AccessDenied) when calling the CreateStackSet operation: x")

		p, _ := spProbe(f)
		require.ErrorIs(t, p.run(spPrincipal), errAWSFailed)
		assert.False(t, p.stackSet)
		assert.Equal(t, []string{spCreateStackSet}, f.writes())
	})
}

func Test_probe_assume(t *testing.T) {
	t.Parallel()

	t.Run("引き受けの拒否が続けば、回数を使い切ってエラー", func(t *testing.T) {
		t.Parallel()

		f := probeWorld(t)
		f.responses[spAssume("d0")] = fail(t, "An error occurred (AccessDenied) when calling the AssumeRole operation: x")

		p, _ := spProbe(f)
		_, err := p.assume(probeRole{suffix: "d0"})
		require.ErrorIs(t, err, errAWSFailed)
		assert.Equal(t, assumeTries, strings.Count(strings.Join(f.joined(), "\n"), spAssume("d0")))
	})

	t.Run("拒否でない失敗は打ち直さない", func(t *testing.T) {
		t.Parallel()

		f := probeWorld(t)
		f.responses[spAssume("d0")] = fail(t, "An error occurred (RegionDisabledException) when calling the AssumeRole operation: x")

		p, _ := spProbe(f)
		_, err := p.assume(probeRole{suffix: "d0"})
		require.ErrorIs(t, err, errAWSFailed)
		assert.Equal(t, 1, strings.Count(strings.Join(f.joined(), "\n"), spAssume("d0")))
	})

	t.Run("引き受けた client は UpdateStackInstances だけを書ける", func(t *testing.T) {
		t.Parallel()

		p, _ := spProbe(probeWorld(t))
		as, err := p.assume(probeRole{suffix: "d0"})
		require.NoError(t, err)
		assert.Equal(t, []string{"cloudformation update-stack-instances"}, as.writes)
		require.ErrorIs(t, as.write("iam", "delete-role", "--role-name", "x"), errNotAllowed)
	})
}

func Test_probe_request(t *testing.T) {
	t.Parallel()

	t.Run("存在しない OU と regions を名指して打ち、結果を分類する", func(t *testing.T) {
		t.Parallel()

		f := probeWorld(t)
		p, _ := spProbe(f)
		as, err := p.assume(probeRole{suffix: "d0"})
		require.NoError(t, err)

		res, err := p.request(as, regionCase{"両方", []string{testRegion, "us-east-1"}})
		require.NoError(t, err)
		assert.Equal(t, result{outcome: denied, detail: "AccessDenied", resource: typeArnUS}, res)
		assert.Equal(t, []string{spRequest("d0", testRegion, "us-east-1")}, spUpdates(f))
	})

	t.Run("シグナルを受けていれば打たない", func(t *testing.T) {
		t.Parallel()

		f := probeWorld(t)
		p, _ := spProbe(f)
		p.sigs <- syscall.SIGINT

		_, err := p.request(&client{aws: f.fn(), region: testRegion}, regionCase{"x", []string{testRegion}})
		require.ErrorIs(t, err, errInterrupted)
		assert.Empty(t, spUpdates(f))
	})
}

func Test_probe_requests(t *testing.T) {
	t.Parallel()

	t.Run("D0 の拒否は打ち直さない", func(t *testing.T) {
		t.Parallel()

		f := probeWorld(t)
		p, _ := spProbe(f)
		as, err := p.assume(probeRole{suffix: "d0"})
		require.NoError(t, err)

		res, err := p.requests(as, p.roles[0])
		require.NoError(t, err)
		assert.Len(t, res, 3)
		assert.Len(t, spUpdates(f), 3)
	})
}

func Test_probe_waitOperation(t *testing.T) {
	t.Parallel()

	t.Run("終わらなければ回数を使い切ってエラー", func(t *testing.T) {
		t.Parallel()

		f := probeWorld(t)
		f.responses["cloudformation describe-stack-set-operation --stack-set-name "+spName+" --operation-id op-1"] = ok(`{"StackSetOperation":{"Status":"QUEUED"}}`)

		p, _ := spProbe(f)
		require.ErrorIs(t, p.waitOperation("op-1"), errAWSResponse)
	})
}

func Test_probe_verdict(t *testing.T) {
	t.Parallel()

	t.Run("期待どおりなら9行とも通り、拒否の行に resource の型を出す", func(t *testing.T) {
		t.Parallel()

		p, out := spProbe(probeWorld(t))
		d := result{outcome: denied, detail: "AccessDenied", resource: typeArnUS}
		v := result{outcome: passed, detail: "ValidationError"}

		require.NoError(t, p.verdict([][]result{{d, d, d}, {v, v, v}, {v, d, d}}))
		assert.Equal(t, 9, strings.Count(out.String(), "✅"))
		assert.Contains(t, out.String(), "✅ T（本番の文の写し）・両方: 拒否（AccessDenied）、resource の型 type（"+typeArnUS+"）。期待は拒否")
	})

	t.Run("T の判定不能は NG", func(t *testing.T) {
		t.Parallel()

		p, _ := spProbe(probeWorld(t))
		d := result{outcome: denied, detail: "AccessDenied", resource: typeArnUS}
		v := result{outcome: passed, detail: "ValidationError"}

		require.ErrorIs(t, p.verdict([][]result{{d, d, d}, {v, v, v}, {v, {outcome: undetermined, detail: "Throttling"}, d}}), errNG)
	})
}

func Test_deniedResource(t *testing.T) {
	t.Parallel()

	t.Run("拒否にだけ resource の型を添える", func(t *testing.T) {
		t.Parallel()

		assert.Equal(t, "、resource の型 type（"+typeArnUS+"）", deniedResource(result{outcome: denied, resource: typeArnUS}))
		assert.Empty(t, deniedResource(result{outcome: passed}))
	})
}

func Test_probe_cleanup(t *testing.T) {
	t.Parallel()

	t.Run("何も作っていなければ消さずに、残りを読み直す", func(t *testing.T) {
		t.Parallel()

		f := probeWorld(t)
		p, out := spProbe(f)

		require.NoError(t, p.cleanup())
		assert.Empty(t, f.writes())
		assert.Equal(t, "残り 0\n", out.String())
	})

	t.Run("StackSet の操作が終わらなくても、role は消す", func(t *testing.T) {
		t.Parallel()

		f := probeWorld(t)
		f.responses["cloudformation list-stack-set-operations --stack-set-name "+spName] = ok(`{"Summaries":[{"Status":"RUNNING"}]}`)
		f.responses["cloudformation delete-stack-set --stack-set-name "+spName] = fail(t, "An error occurred (OperationInProgressException) when calling x")

		p, _ := spProbe(f)
		p.stackSet = true
		p.created = []probeRole{{suffix: "d0"}}

		err := p.cleanup()
		require.ErrorIs(t, err, errProbeCleanup)
		require.ErrorIs(t, err, errAWSResponse)
		assert.Contains(t, f.writes(), "iam delete-role --role-name "+spName+"-d0")
	})
}

func Test_probe_waitIdle(t *testing.T) {
	t.Parallel()

	t.Run("中断のシグナルを受けていても、終わるまで待つ", func(t *testing.T) {
		t.Parallel()

		f := probeWorld(t)
		ops := "cloudformation list-stack-set-operations --stack-set-name " + spName
		f.seq = map[string][]awsResult{ops: {ok(`{"Summaries":[{"Status":"STOPPING"}]}`), ok(`{"Summaries":[{"Status":"STOPPED"}]}`)}}

		p, _ := spProbe(f)
		p.sigs <- syscall.SIGINT

		require.NoError(t, p.waitIdle())
	})

	t.Run("一覧を読めなければエラー", func(t *testing.T) {
		t.Parallel()

		f := probeWorld(t)
		f.responses["cloudformation list-stack-set-operations --stack-set-name "+spName] = ok(`null`)

		p, _ := spProbe(f)
		require.ErrorIs(t, p.waitIdle(), errAWSResponse)
	})
}
