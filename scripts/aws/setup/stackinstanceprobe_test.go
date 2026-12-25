package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"scripts/lib/fakeexec"
	"scripts/lib/xerrors"
)

const (
	spAccount   = "111111111111"
	spSSORole   = "AWSReservedSSO_tabp-organization-admin_0123"
	spUserID    = "AROAEXAMPLE:owner"
	spCallerArn = "arn:aws:sts::" + spAccount + ":assumed-role/" + spSSORole + "/owner"
	spPrincipal = "arn:aws:iam::" + spAccount + ":role/aws-reserved/sso.amazonaws.com/ap-northeast-1/" + spSSORole
	spRoot      = "r-ab12"
	typeArnUS   = "arn:aws:cloudformation:us-east-1::type/resource/AWS-IAM-Role"
	spOUKey     = "organizations describe-organizational-unit --organizational-unit-id "
	spNonce     = "a1b2c3"
)

var (
	spName  = probeName(testNow, spNonce)
	spOU    = probeOU(spRoot, testNow)
	spRoles = []string{"d0", "a", "c", "t"}
)

func spDenied(resource string) string {
	return "An error occurred (AccessDenied) when calling the UpdateStackInstances operation: User: arn:aws:sts::" + spAccount +
		":assumed-role/x/g559p-probe is not authorized to perform: cloudformation:UpdateStackInstances on resource: " + resource +
		" because no identity-based policy allows the cloudformation:UpdateStackInstances action"
}

const spValidation = "An error occurred (ValidationError) when calling the UpdateStackInstances operation: OU does not exist"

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
	return "iam create-role --role-name " + spName + "-" + suffix + " --path /g559p/ --assume-role-policy-document " + trustPolicy("aws", spAccount, spPrincipal, spUserID)
}

func spPolicy(suffix string) string {
	switch suffix {
	case "a":
		return allowPolicy("aws", spAccount, testRegion, spName)
	case "c":
		return targetPolicy("aws", spAccount, testRegion, "*", spName)
	case "t":
		return targetPolicy("aws", spAccount, testRegion, testRegion, spName)
	default:
		return ""
	}
}

func spPutPolicy(suffix string) string {
	return "iam put-role-policy --role-name " + spName + "-" + suffix + " --policy-name g559p-probe --policy-document " + spPolicy(suffix)
}

var spCreateStackSet = "cloudformation create-stack-set --stack-set-name " + spName + " --template-body " + probeTemplate +
	" --permission-model SERVICE_MANAGED --auto-deployment Enabled=false --capabilities CAPABILITY_IAM"

func spCreates() []string {
	out := []string{spCreateStackSet}

	for _, r := range spRoles {
		out = append(out, spCreateRole(r))
		if spPolicy(r) != "" {
			out = append(out, spPutPolicy(r))
		}
	}

	return out
}

func spCleanup() []string {
	out := []string{"cloudformation delete-stack-set --stack-set-name " + spName}

	for _, r := range spRoles {
		out = append(out, "iam delete-role-policy --role-name "+spName+"-"+r+" --policy-name g559p-probe", "iam delete-role --role-name "+spName+"-"+r)
	}

	return out
}

// probeWorld は、期待どおりの実環境。D0 は拒否、A は通過、C と T は provider の region だけ通過し、ほかは type で拒否する。
// C と T の拒否は打ち直しでも同じに返す。
func probeWorld(t *testing.T) *fakeAWS {
	t.Helper()

	r := map[string]awsResult{
		"sts get-caller-identity":                                             ok(`{"Account":"` + spAccount + `","Arn":"` + spCallerArn + `","UserId":"` + spUserID + `"}`),
		"organizations describe-organization":                                 ok(`{"Organization":{"MasterAccountId":"` + spAccount + `"}}`),
		"iam get-role --role-name " + spSSORole:                               ok(`{"Role":{"Arn":"` + spPrincipal + `"}}`),
		"iam list-roles":                                                      ok(`{"Roles":[{"RoleName":"tabp-admin-ci-plan"}]}`),
		"cloudformation list-stack-sets --status ACTIVE":                      ok(`{"Summaries":[{"StackSetName":"tabp-break-glass"}]}`),
		"organizations list-roots":                                            ok(`{"Roots":[{"Id":"` + spRoot + `"}]}`),
		"cloudformation list-stack-set-operations --stack-set-name " + spName: ok(`{"Summaries":[{"Status":"SUCCEEDED"}]}`),
		spOUKey + spOU:                                                        fail(t, "An error occurred (OrganizationalUnitNotFoundException) when calling the DescribeOrganizationalUnit operation: x"),
	}

	for _, w := range append(spCreates(), spCleanup()...) {
		r[w] = ok("{}")
	}

	for _, role := range spRoles {
		r[spAssume(role)] = spCreds(role)
	}

	for _, rs := range [][]string{{testRegion}, {"us-east-1"}, {testRegion, "us-east-1"}} {
		r[spRequest("d0", rs...)] = fail(t, spDenied(typeArnUS))
		r[spRequest("a", rs...)] = fail(t, spValidation)
	}

	for _, role := range []string{"c", "t"} {
		r[spRequest(role, testRegion)] = fail(t, spValidation)
		r[spRequest(role, "us-east-1")] = fail(t, spDenied(typeArnUS))
		r[spRequest(role, testRegion, "us-east-1")] = fail(t, spDenied(typeArnUS))
	}

	return newFakeAWS(t, r)
}

// spAsAWS は、client.call が末尾に付ける --output・--region の前に、引き受けた資格情報を表す「--as <AccessKeyId>」を差し込む。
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
	return options{
		project: testProject, region: region, usecase: testUsecase, now: func() time.Time { return testNow }, sleep: func(time.Duration) {},
		awsAs: spAsAWS(f), nonce: func() string { return spNonce }, readFile: readFiles(map[string]string{path.Join(testUsecase, accessFile): orAccessTF}),
	}
}

func spRun(t *testing.T, f *fakeAWS, input string, tty bool) (string, error) {
	t.Helper()

	return spRunWith(t, f, spOptions(f, testRegion), input, tty, nil)
}

func spRunWith(t *testing.T, f *fakeAWS, o options, input string, tty bool, n notifier) (string, error) {
	t.Helper()

	var out bytes.Buffer

	term := newTerminal(strings.NewReader(input), &out, tty)
	term.notify = n

	if n == nil {
		term.notify = func(chan<- os.Signal) func() { return func() {} }
	}

	err := probeStackInstanceRegions(o, testClient(f, stackInstanceProbeWrites...), term)

	return out.String(), err
}

func spUpdates(f *fakeAWS) []string {
	var out []string

	for _, j := range f.joined() {
		if strings.HasPrefix(j, "cloudformation update-stack-instances") {
			out = append(out, j)
		}
	}

	return out
}

func spTail(f *fakeAWS, n int) []string {
	w := f.writes()

	return w[len(w)-n:]
}

func Test_probeStackInstanceRegions(t *testing.T) {
	t.Parallel()

	t.Run("期待どおりなら、12通りを判定し、作ったものを消して残り0で成功する", func(t *testing.T) {
		t.Parallel()

		f := probeWorld(t)

		out, err := spRun(t, f, testProject+"\n", true)
		require.NoError(t, err)

		assert.Equal(t, spCreates(), f.writes()[:len(spCreates())])
		assert.Equal(t, spCleanup(), spTail(f, len(spCleanup())))
		assert.Len(t, spUpdates(f), 16)
		assert.Equal(t, 12, strings.Count(out, "✅"))
		assert.NotContains(t, out, "❌")
		assert.Contains(t, out, "✅ T（本番の文の写し）・us-east-1 だけ: 拒否（AccessDenied）、resource の型 type（"+typeArnUS+"）。期待は拒否（resource の型 type）")
		assert.True(t, strings.HasSuffix(out, "# 片付け: 残り 0\n"), out)
	})

	t.Run("T の us-east-1 だけが通れば NG で、片付けはする", func(t *testing.T) {
		t.Parallel()

		f := probeWorld(t)
		f.responses[spRequest("t", "us-east-1")] = fail(t, spValidation)

		out, err := spRun(t, f, testProject+"\n", true)
		require.ErrorIs(t, err, errNG)
		assert.Equal(t, 1, exitCode(err))
		assert.Contains(t, out, "❌ T（本番の文の写し）・us-east-1 だけ: 通過（ValidationError: OU does not exist）。期待は拒否（resource の型 type）")
		assert.Equal(t, spCleanup(), spTail(f, len(spCleanup())))
	})

	t.Run("C と T の拒否の resource が type でなければ NG", func(t *testing.T) {
		t.Parallel()

		f := probeWorld(t)
		target := "arn:aws:cloudformation::" + spAccount + ":stackset-target/" + spName + ":abc/" + spRoot
		f.responses[spRequest("c", "us-east-1")] = fail(t, spDenied(target))

		out, err := spRun(t, f, testProject+"\n", true)
		require.ErrorIs(t, err, errNG)
		assert.Contains(t, out, "❌ C（type の region を問わず、条件だけで限る）・us-east-1 だけ: 拒否（AccessDenied）、resource の型 stackset-target（")
		assert.Contains(t, out, ":abc/<root>）")
		assert.NotContains(t, out, spRoot)
	})

	t.Run("D0 が拒否を受けなければ、A・C・T を打たない", func(t *testing.T) {
		t.Parallel()

		f := probeWorld(t)
		f.responses[spRequest("d0", testRegion)] = fail(t, spValidation)

		out, err := spRun(t, f, testProject+"\n", true)
		require.ErrorIs(t, err, errNG)
		assert.Len(t, spUpdates(f), 3)
		assert.Contains(t, out, "❌ 対照（D0・A）が期待と違うので、A（条件なしで許す） は打っていません")
		assert.Contains(t, out, "❌ 対照（D0・A）が期待と違うので、T（本番の文の写し） は打っていません")
		assert.NotContains(t, f.joined(), spAssume("a"))
	})

	t.Run("A の拒否は、IAM の反映を待って打ち直す", func(t *testing.T) {
		t.Parallel()

		f := probeWorld(t)
		f.seq = map[string][]awsResult{
			spRequest("a", testRegion): {fail(t, spDenied(typeArnUS)), fail(t, spDenied(typeArnUS)), fail(t, spValidation)},
		}

		_, err := spRun(t, f, testProject+"\n", true)
		require.NoError(t, err)
	})

	t.Run("A が待っても拒否のままなら、C と T を打たずに NG", func(t *testing.T) {
		t.Parallel()

		f := probeWorld(t)
		f.responses[spRequest("a", "us-east-1")] = fail(t, spDenied(typeArnUS))

		out, err := spRun(t, f, testProject+"\n", true)
		require.ErrorIs(t, err, errNG)
		assert.Equal(t, allowTries, strings.Count(strings.Join(spUpdates(f), "\n"), spRequest("a", "us-east-1")))
		assert.Contains(t, out, "C（type の region を問わず、条件だけで限る） は打っていません")
		assert.NotContains(t, f.joined(), spAssume("c"))
	})

	t.Run("T の拒否が打ち直しで通れば、判定不能として NG", func(t *testing.T) {
		t.Parallel()

		f := probeWorld(t)
		f.seq = map[string][]awsResult{spRequest("t", "us-east-1"): {fail(t, spDenied(typeArnUS)), fail(t, spValidation)}}

		out, err := spRun(t, f, testProject+"\n", true)
		require.ErrorIs(t, err, errNG)
		assert.Contains(t, out, "❌ T（本番の文の写し）・us-east-1 だけ: 判定不能（打ち直しで 通過（ValidationError: OU does not exist） に変わりました（IAM の反映の遅れの疑い））")
	})

	t.Run("T の拒否の resource が打ち直しで変われば、判定不能として NG", func(t *testing.T) {
		t.Parallel()

		f := probeWorld(t)
		other := "arn:aws:cloudformation:" + testRegion + ":" + spAccount + ":stackset/" + spName + ":x"
		f.seq = map[string][]awsResult{spRequest("t", "us-east-1"): {fail(t, spDenied(typeArnUS)), fail(t, spDenied(other))}}

		out, err := spRun(t, f, testProject+"\n", true)
		require.ErrorIs(t, err, errNG)
		assert.Contains(t, out, "❌ T（本番の文の写し）・us-east-1 だけ: 判定不能（打ち直しで 拒否（AccessDenied）、resource の型 stackset（")
	})

	t.Run("受理された操作は、終わるまで待ってから次を打ち、終わりの状態を出す", func(t *testing.T) {
		t.Parallel()

		f := probeWorld(t)
		f.responses[spRequest("a", testRegion)] = ok(`{"OperationId":"op-1"}`)
		desc := "cloudformation describe-stack-set-operation --stack-set-name " + spName + " --operation-id op-1"
		f.seq = map[string][]awsResult{desc: {ok(`{"StackSetOperation":{"Status":"RUNNING"}}`), ok(`{"StackSetOperation":{"Status":"FAILED"}}`)}}

		out, err := spRun(t, f, testProject+"\n", true)
		require.NoError(t, err)
		assert.Contains(t, out, "A（条件なしで許す）・provider の region だけ: 通過（受理、操作は FAILED）")

		j := f.joined()
		first := slices.Index(j, spRequest("a", testRegion))
		require.GreaterOrEqual(t, first, 0)
		assert.Equal(t, []string{desc, desc, spRequest("a", "us-east-1")}, j[first+1:first+4])
	})

	t.Run("受理した操作の状態が読めなければ判定不能", func(t *testing.T) {
		t.Parallel()

		f := probeWorld(t)
		f.responses[spRequest("a", testRegion)] = ok(`{"OperationId":"op-1"}`)
		f.responses["cloudformation describe-stack-set-operation --stack-set-name "+spName+" --operation-id op-1"] = ok(`{"StackSetOperation":{}}`)

		out, err := spRun(t, f, testProject+"\n", true)
		require.ErrorIs(t, err, errNG)
		assert.Contains(t, out, "❌ A（条件なしで許す）・provider の region だけ: 判定不能（受理した操作の状態を読めません）")
	})

	t.Run("引き受けの拒否は、IAM の反映を待って打ち直す", func(t *testing.T) {
		t.Parallel()

		f := probeWorld(t)
		f.seq = map[string][]awsResult{
			spAssume("d0"): {fail(t, "An error occurred (AccessDenied) when calling the AssumeRole operation: not authorized"), spCreds("d0")},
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
		assert.Equal(t, spCleanup(), spTail(f, len(spCleanup())))
	})

	t.Run("作成の応答を受け取れなくても、その資源を消しに行き、既に無いものは消えたとみなす", func(t *testing.T) {
		t.Parallel()

		f := probeWorld(t)
		f.responses[spPutPolicy("a")] = fail(t, "Connection was closed before we received a valid response")
		f.responses["iam delete-role-policy --role-name "+spName+"-a --policy-name g559p-probe"] =
			fail(t, "An error occurred (NoSuchEntity) when calling the DeleteRolePolicy operation: x")

		out, err := spRun(t, f, testProject+"\n", true)
		require.ErrorIs(t, err, errAWSFailed)
		require.NotErrorIs(t, err, errProbeCleanup)
		assert.Equal(t, []string{
			spCreateStackSet, spCreateRole("d0"), spCreateRole("a"), spPutPolicy("a"),
			"cloudformation delete-stack-set --stack-set-name " + spName,
			"iam delete-role-policy --role-name " + spName + "-d0 --policy-name g559p-probe",
			"iam delete-role --role-name " + spName + "-d0",
			"iam delete-role-policy --role-name " + spName + "-a --policy-name g559p-probe",
			"iam delete-role --role-name " + spName + "-a",
		}, f.writes())
		assert.Contains(t, out, "# 片付け: 残り 0\n")
	})

	t.Run("role の作成の応答を受け取れず、読み直しの間に見えなければ errProbeCleanup で名前を出す", func(t *testing.T) {
		t.Parallel()

		f := probeWorld(t)
		f.responses[spCreateRole("a")] = fail(t, "Read timeout on endpoint URL")

		out, err := spRun(t, f, testProject+"\n", true)
		require.ErrorIs(t, err, errProbeCleanup)
		assert.Equal(t, 2, exitCode(err))
		assert.Contains(t, out, "# 片付け: ❌ 残り 0。作られたかを確かめられていない資源: role "+spName+"-a（")
		assert.Equal(t, cleanupTries+1, strings.Count(strings.Join(f.joined(), "\n"), "iam list-roles"))
	})

	t.Run("role の作成の応答を受け取れなくても、読み直しで見えて消せれば片付けは済む", func(t *testing.T) {
		t.Parallel()

		f := probeWorld(t)
		f.responses[spCreateRole("a")] = fail(t, "Read timeout on endpoint URL")
		f.seq = map[string][]awsResult{"iam list-roles": {ok(`{"Roles":[]}`), ok(`{"Roles":[]}`), ok(`{"Roles":[{"RoleName":"` + spName + `-a"}]}`), ok(`{"Roles":[]}`)}}

		out, err := spRun(t, f, testProject+"\n", true)
		require.ErrorIs(t, err, errAWSFailed)
		require.NotErrorIs(t, err, errProbeCleanup)
		assert.Contains(t, out, "# 片付け: 残り 0\n")
		assert.Equal(t, 2, strings.Count(strings.Join(f.writes(), "\n"), "iam delete-role --role-name "+spName+"-a"))
	})

	t.Run("ほかの片付けの失敗と重なっても、作られたかが分からない資源の名前を出す", func(t *testing.T) {
		t.Parallel()

		f := probeWorld(t)
		f.responses[spCreateRole("a")] = fail(t, "Read timeout on endpoint URL")
		f.responses["cloudformation delete-stack-set --stack-set-name "+spName] =
			fail(t, "An error occurred (OperationInProgressException) when calling the DeleteStackSet operation: x")

		out, err := spRun(t, f, testProject+"\n", true)
		require.ErrorIs(t, err, errProbeCleanup)
		assert.Contains(t, out, "# 片付け: ❌ 削除に失敗した操作があります（残りは 0 と読めました）。作られたかを確かめられていない資源: role "+spName+"-a（")
	})

	t.Run("AWS が role の作成を拒めば、同じ名前の role が一覧に在っても消さない", func(t *testing.T) {
		t.Parallel()

		f := probeWorld(t)
		f.responses[spCreateRole("a")] = fail(t, "An error occurred (EntityAlreadyExists) when calling the CreateRole operation: x")
		f.responses["iam list-roles"] = ok(`{"Roles":[{"RoleName":"` + spName + `-a"}]}`)
		f.seq = map[string][]awsResult{"iam list-roles": {ok(`{"Roles":[]}`)}}

		_, err := spRun(t, f, testProject+"\n", true)
		require.ErrorIs(t, err, errAWSFailed)
		require.NotErrorIs(t, err, errProbeCleanup)
		assert.NotContains(t, f.writes(), "iam delete-role --role-name "+spName+"-a")
	})

	t.Run("途中の aws の失敗は、判定の表を出したうえで終了コード2", func(t *testing.T) {
		t.Parallel()

		f := probeWorld(t)
		f.responses[spRequest("a", testRegion)] = ok(`{"OperationId":"op-1"}`)
		f.responses["cloudformation describe-stack-set-operation --stack-set-name "+spName+" --operation-id op-1"] =
			fail(t, "An error occurred (Throttling) when calling the DescribeStackSetOperation operation: x")

		out, err := spRun(t, f, testProject+"\n", true)
		require.ErrorIs(t, err, errAWSFailed)
		require.NotErrorIs(t, err, errNG)
		assert.Equal(t, 2, exitCode(err))
		assert.Contains(t, out, "❌ A（条件なしで許す） は途中で止まりました")
	})

	runProbeUnreadableCases(t)
	runProbeRequestShapeCases(t)
	runProbeInterruptAndPreconditionCases(t)
}

// runProbeUnreadableCases は、probeStackInstanceRegions の、応答を解釈できない場合と片付けの読み直しの場合を確かめる。
func runProbeUnreadableCases(t *testing.T) {
	t.Helper()

	t.Run("A の応答を解釈できなければ判定不能で、C と T を打たずに片付ける", func(t *testing.T) {
		t.Parallel()

		for name, resp := range map[string]awsResult{
			"JSON でない受理":            ok(`x`),
			"null の受理":              ok(`null`),
			"OperationId の無い受理":     ok(`{}`),
			"error code の無い失敗":      fail(t, "Could not connect to the endpoint URL"),
			"別の操作の ValidationError": fail(t, "An error occurred (ValidationError) when calling the AssumeRole operation: x"),
		} {
			t.Run(name, func(t *testing.T) {
				t.Parallel()

				f := probeWorld(t)
				f.responses[spRequest("a", testRegion)] = resp

				out, err := spRun(t, f, testProject+"\n", true)
				require.ErrorIs(t, err, errNG)
				assert.Contains(t, out, "❌ A（条件なしで許す）・provider の region だけ: 判定不能（")
				assert.NotContains(t, f.joined(), spAssume("c"))
				assert.NotContains(t, f.joined(), spAssume("t"))
				assert.Equal(t, spCleanup(), spTail(f, len(spCleanup())))
			})
		}
	})

	t.Run("T の拒否の resource が type でなければ NG", func(t *testing.T) {
		t.Parallel()

		f := probeWorld(t)
		other := "arn:aws:cloudformation:" + testRegion + ":" + spAccount + ":stackset/" + spName + ":x"
		f.responses[spRequest("t", "us-east-1")] = fail(t, spDenied(other))

		out, err := spRun(t, f, testProject+"\n", true)
		require.ErrorIs(t, err, errNG)
		assert.Contains(t, out, "❌ T（本番の文の写し）・us-east-1 だけ: 拒否（AccessDenied）、resource の型 stackset（")
		assert.Contains(t, out, "✅ C（type の region を問わず、条件だけで限る）・us-east-1 だけ: 拒否")
	})

	t.Run("拒否の type の ARN が打ち直しで変われば、型が同じでも判定不能", func(t *testing.T) {
		t.Parallel()

		f := probeWorld(t)
		typeArnHere := "arn:aws:cloudformation:" + testRegion + "::type/resource/AWS-IAM-Role"
		f.seq = map[string][]awsResult{spRequest("c", "us-east-1"): {fail(t, spDenied(typeArnUS)), fail(t, spDenied(typeArnHere))}}

		out, err := spRun(t, f, testProject+"\n", true)
		require.ErrorIs(t, err, errNG)
		assert.Contains(t, out, "❌ C（type の region を問わず、条件だけで限る）・us-east-1 だけ: 判定不能（打ち直しで 拒否（AccessDenied）、resource の型 type（"+typeArnHere+"）")
	})

	t.Run("D0 が崩れたら、引き受けと要求は D0 の分だけ", func(t *testing.T) {
		t.Parallel()

		f := probeWorld(t)
		f.responses[spRequest("d0", "us-east-1")] = fail(t, spValidation)

		out, err := spRun(t, f, testProject+"\n", true)
		require.ErrorIs(t, err, errNG)

		var assumes []string

		for _, j := range f.joined() {
			if strings.HasPrefix(j, "sts assume-role") {
				assumes = append(assumes, j)
			}
		}

		assert.Equal(t, []string{spAssume("d0")}, assumes)
		assert.Equal(t, []string{spRequest("d0", testRegion), spRequest("d0", "us-east-1"), spRequest("d0", testRegion, "us-east-1")}, spUpdates(f))

		for _, label := range []string{"A（条件なしで許す）", "C（type の region を問わず、条件だけで限る）", "T（本番の文の写し）"} {
			assert.Contains(t, out, "❌ 対照（D0・A）が期待と違うので、"+label+" は打っていません")
		}
	})

	t.Run("消し直しは、見えた自分の資源へ inline policy と role の削除を打ってから読み直す", func(t *testing.T) {
		t.Parallel()

		f := probeWorld(t)
		f.seq = map[string][]awsResult{"iam list-roles": {
			ok(`{"Roles":[]}`), ok(`{"Roles":[{"RoleName":"` + spName + `-t"},{"RoleName":"g559pother-t"}]}`), ok(`{"Roles":[{"RoleName":"g559pother-t"}]}`),
		}}

		_, err := spRun(t, f, testProject+"\n", true)
		require.NoError(t, err)

		j := f.joined()
		n := len(j)
		assert.Equal(t, []string{
			"iam list-roles", "cloudformation list-stack-sets --status ACTIVE",
			"iam delete-role-policy --role-name " + spName + "-t --policy-name g559p-probe", "iam delete-role --role-name " + spName + "-t",
			"iam list-roles", "cloudformation list-stack-sets --status ACTIVE",
		}, j[n-6:])
		assert.NotContains(t, f.writes(), "iam delete-role --role-name g559pother-t")
	})

	t.Run("判定が NG で片付けも失敗すれば、終了コードは2", func(t *testing.T) {
		t.Parallel()

		f := probeWorld(t)
		f.responses[spRequest("t", "us-east-1")] = fail(t, spValidation)
		f.responses["iam delete-role --role-name "+spName+"-t"] = fail(t, "An error occurred (DeleteConflict) when calling the DeleteRole operation: x")

		_, err := spRun(t, f, testProject+"\n", true)
		require.ErrorIs(t, err, errNG)
		require.ErrorIs(t, err, errProbeCleanup)
		assert.Equal(t, 2, exitCode(err))
	})

	t.Run("StackSet の操作の一覧を読めなければ StackSet を消さず、role は消す", func(t *testing.T) {
		t.Parallel()

		for name, resp := range map[string]awsResult{
			"欄が無い":   ok(`{}`),
			"状態が無い":  ok(`{"Summaries":[{}]}`),
			"知らない状態": ok(`{"Summaries":[{"Status":"PAUSED"}]}`),
		} {
			t.Run(name, func(t *testing.T) {
				t.Parallel()

				f := probeWorld(t)
				f.responses["cloudformation list-stack-set-operations --stack-set-name "+spName] = resp

				out, err := spRun(t, f, testProject+"\n", true)
				require.ErrorIs(t, err, errProbeCleanup)
				assert.NotContains(t, f.writes(), "cloudformation delete-stack-set --stack-set-name "+spName)
				assert.Contains(t, f.writes(), "iam delete-role --role-name "+spName+"-t")
				assert.Contains(t, out, "# 片付け: ❌ 削除に失敗した操作があります")
			})
		}
	})

	t.Run("片付けの後の一覧が欠けていれば、残りなしと読まない", func(t *testing.T) {
		t.Parallel()

		for name, resp := range map[string]awsResult{
			"欄が無い":    ok(`{}`),
			"欄が null": ok(`{"Roles":null}`),
			"名前の無い項目": ok(`{"Roles":[{}]}`),
		} {
			t.Run(name, func(t *testing.T) {
				t.Parallel()

				f := probeWorld(t)
				f.seq = map[string][]awsResult{"iam list-roles": {ok(`{"Roles":[]}`), resp}}

				out, err := spRun(t, f, testProject+"\n", true)
				require.ErrorIs(t, err, errProbeCleanup)
				require.ErrorIs(t, err, errAWSResponse)
				assert.Contains(t, out, "# 片付け: ❌ 残りを読み直せません")
			})
		}
	})
}

// runProbeRequestShapeCases は、probeStackInstanceRegions の、要求に渡す資格情報・template・前提の読み方の場合を確かめる。
func runProbeRequestShapeCases(t *testing.T) {
	t.Helper()

	t.Run("引き受けた3つの資格情報を、そのまま要求の環境に渡す", func(t *testing.T) {
		t.Parallel()

		f := probeWorld(t)
		f.responses[spAssume("d0")] = ok(`{"Credentials":{"AccessKeyId":"AK-d0","SecretAccessKey":"SK-d0","SessionToken":"TK-d0"}}`)

		var envs [][]string

		o := spOptions(f, testRegion)
		as := o.awsAs
		o.awsAs = func(env []string) awsFunc {
			envs = append(envs, env)

			return as(env)
		}

		_, err := spRunWith(t, f, o, testProject+"\n", true, nil)
		require.NoError(t, err)
		require.Len(t, envs, 4)
		assert.Equal(t, []string{"AWS_ACCESS_KEY_ID=AK-d0", "AWS_SECRET_ACCESS_KEY=SK-d0", "AWS_SESSION_TOKEN=TK-d0"}, envs[0])

		for _, c := range f.calls {
			if op(c) == "cloudformation update-stack-instances" {
				assert.Equal(t, []string{"--output", "json", "--region", testRegion}, c[len(c)-4:])
			}
		}
	})

	t.Run("probe の StackSet の template は AWS::IAM::Role だけを持つ", func(t *testing.T) {
		t.Parallel()

		f := probeWorld(t)

		_, err := spRun(t, f, testProject+"\n", true)
		require.NoError(t, err)

		create := f.calls[slices.IndexFunc(f.calls, func(c []string) bool { return op(c) == "cloudformation create-stack-set" })]
		body := create[slices.Index(create, "--template-body")+1]

		var tmpl struct {
			Resources map[string]struct {
				Type string `json:"Type"`
			} `json:"Resources"`
		}

		require.NoError(t, json.Unmarshal([]byte(body), &tmpl))
		require.Len(t, tmpl.Resources, 1)

		for _, r := range tmpl.Resources {
			assert.Equal(t, "AWS::IAM::Role", r.Type)
		}
	})

	t.Run("role と StackSet の一覧が明示の空なら、前提も片付けも通る", func(t *testing.T) {
		t.Parallel()

		f := probeWorld(t)
		f.responses["iam list-roles"] = ok(`{"Roles":[]}`)
		f.responses["cloudformation list-stack-sets --status ACTIVE"] = ok(`{"Summaries":[]}`)

		out, err := spRun(t, f, testProject+"\n", true)
		require.NoError(t, err)
		assert.Contains(t, out, "# 片付け: 残り 0\n")
	})

	t.Run("形の違う Root の ID なら、OU を読まずに止まる", func(t *testing.T) {
		t.Parallel()

		f := probeWorld(t)
		f.responses["organizations list-roots"] = ok(`{"Roots":[{"Id":"root-1"}]}`)

		_, err := spRun(t, f, testProject+"\n", true)
		require.ErrorIs(t, err, errAWSResponse)
		assert.NotContains(t, f.ops(), "organizations describe-organizational-unit")
		assert.Empty(t, f.writes())
	})

	t.Run("permission set の名前は宣言から読む", func(t *testing.T) {
		t.Parallel()

		renamed := strings.Replace(orAccessTF, `"${var.project}-${replace(each.key, "_", "-")}"`, `"${var.project}-x-${replace(each.key, "_", "-")}"`, 1)
		require.NotEqual(t, orAccessTF, renamed)

		for name, tc := range map[string]struct {
			role string
			want error
		}{
			"宣言の名前の role なら通る":    {"AWSReservedSSO_tabp-x-organization-admin_0123", nil},
			"宣言より前の名前の role は止まる": {spSSORole, errPrecondition},
		} {
			t.Run(name, func(t *testing.T) {
				t.Parallel()

				f := probeWorld(t)
				f.responses["sts get-caller-identity"] = ok(`{"Account":"` + spAccount + `","Arn":"arn:aws:sts::` + spAccount + `:assumed-role/` + tc.role + `/owner","UserId":"` + spUserID + `"}`)
				f.responses["iam get-role --role-name "+tc.role] = ok(`{"Role":{"Arn":"` + spPrincipal + `"}}`)

				o := spOptions(f, testRegion)
				o.readFile = readFiles(map[string]string{path.Join(testUsecase, accessFile): renamed})
				p := &probe{o: o, c: testClient(f), name: spName}

				_, _, err := p.preconditions()
				if tc.want == nil {
					require.NoError(t, err)

					return
				}

				require.ErrorIs(t, err, tc.want)
				assert.Contains(t, err.Error(), "tabp-x-organization-admin")
			})
		}
	})
}

// runProbeInterruptAndPreconditionCases は、probeStackInstanceRegions の、中断・片付けの残り・前提の不成立の場合を確かめる。
func runProbeInterruptAndPreconditionCases(t *testing.T) {
	t.Helper()

	t.Run("中断のシグナルを受けたら、打たずに片付けて errInterrupted", func(t *testing.T) {
		t.Parallel()

		f := probeWorld(t)
		n := func(c chan<- os.Signal) func() {
			c <- syscall.SIGINT

			return func() {}
		}

		_, err := spRunWith(t, f, spOptions(f, testRegion), testProject+"\n", true, n)
		require.ErrorIs(t, err, errInterrupted)
		assert.Equal(t, []string{spCreateStackSet, "cloudformation delete-stack-set --stack-set-name " + spName}, f.writes())
	})

	t.Run("最後の要求の後に受けた中断も、終了の結果に出す", func(t *testing.T) {
		t.Parallel()

		f := probeWorld(t)

		var sigs chan<- os.Signal

		n := func(c chan<- os.Signal) func() {
			sigs = c

			return func() {}
		}
		o := spOptions(f, testRegion)
		last := spRequest("t", testRegion, "us-east-1")
		o.sleep = func(d time.Duration) {
			if d == recheckWait && slices.Contains(f.joined(), last) {
				sigs <- syscall.SIGTERM
			}
		}

		_, err := spRunWith(t, f, o, testProject+"\n", true, n)
		require.ErrorIs(t, err, errInterrupted)
		assert.Equal(t, spCleanup(), spTail(f, len(spCleanup())))
	})

	t.Run("消し残りがあれば errProbeCleanup で、終了コードは2", func(t *testing.T) {
		t.Parallel()

		f := probeWorld(t)
		left := ok(`{"Roles":[{"RoleName":"` + spName + `-t"}]}`)
		f.seq = map[string][]awsResult{"iam list-roles": {ok(`{"Roles":[]}`), left, left, left, left, left, left}}
		f.responses["iam delete-role --role-name "+spName+"-t"] = fail(t, "An error occurred (DeleteConflict) when calling the DeleteRole operation: x")

		out, err := spRun(t, f, testProject+"\n", true)
		require.ErrorIs(t, err, errProbeCleanup)
		assert.Equal(t, 2, exitCode(err))
		assert.Contains(t, out, "# 片付け: ❌ 残り 1: role "+spName+"-t\n")
	})

	t.Run("消した後の一覧に残りが見えても、待って読み直して消えていれば成功", func(t *testing.T) {
		t.Parallel()

		f := probeWorld(t)
		f.seq = map[string][]awsResult{"iam list-roles": {ok(`{"Roles":[]}`), ok(`{"Roles":[{"RoleName":"` + spName + `-t"}]}`), ok(`{"Roles":[]}`)}}

		out, err := spRun(t, f, testProject+"\n", true)
		require.NoError(t, err)
		assert.Contains(t, out, "# 片付け: 残り 0\n")
	})

	t.Run("削除が失敗すれば、一覧が空でも errProbeCleanup", func(t *testing.T) {
		t.Parallel()

		f := probeWorld(t)
		f.responses["iam delete-role --role-name "+spName+"-c"] = fail(t, "An error occurred (DeleteConflict) when calling the DeleteRole operation: x")

		out, err := spRun(t, f, testProject+"\n", true)
		require.ErrorIs(t, err, errProbeCleanup)
		assert.Contains(t, out, "# 片付け: ❌ 削除に失敗した操作があります（残りは 0 と読めました）")
	})

	t.Run("片付けの後に残りを読めなければ errProbeCleanup", func(t *testing.T) {
		t.Parallel()

		f := probeWorld(t)
		f.seq = map[string][]awsResult{"iam list-roles": {ok(`{"Roles":[]}`), ok(`null`)}}

		out, err := spRun(t, f, testProject+"\n", true)
		require.ErrorIs(t, err, errProbeCleanup)
		assert.Contains(t, out, "# 片付け: ❌ 残りを読み直せません")
	})

	t.Run("エラーの文の組織・Root・OU の ID を伏せる", func(t *testing.T) {
		t.Parallel()

		f := probeWorld(t)
		f.responses[spOUKey+spOU] = fail(t, "An error occurred (TooManyRequestsException) when calling the DescribeOrganizationalUnit operation: "+spOU)

		_, err := spRun(t, f, testProject+"\n", true)
		require.ErrorIs(t, err, errAWSFailed)
		assert.NotContains(t, err.Error(), spOU)
		assert.Contains(t, err.Error(), "<ou>")
	})

	preconditions := map[string]struct {
		change func(t *testing.T, f *fakeAWS, o *options)
		want   error
		msg    string
	}{
		"前の起動の role が残っていれば、path を問わず作らない": {func(_ *testing.T, f *fakeAWS, _ *options) {
			f.responses["iam list-roles"] = ok(`{"Roles":[{"RoleName":"g559p1-t"}]}`)
		}, errPrecondition, "role g559p1-t"},
		"前の起動の StackSet が残っていれば、作らない": {func(_ *testing.T, f *fakeAWS, _ *options) {
			f.responses["cloudformation list-stack-sets --status ACTIVE"] = ok(`{"Summaries":[{"StackSetName":"g559p1"}]}`)
		}, errPrecondition, "StackSet g559p1"},
		"要求に使う OU が在れば、打たない": {func(_ *testing.T, f *fakeAWS, _ *options) {
			f.responses[spOUKey+spOU] = ok(`{"OrganizationalUnit":{}}`)
		}, errPrecondition, "OU の ID が在ります"},
		"OU の読み取りがほかの理由で失敗すれば、打たない": {func(t *testing.T, f *fakeAWS, _ *options) {
			f.responses[spOUKey+spOU] = fail(t, "An error occurred (AccessDeniedException) when calling the DescribeOrganizationalUnit operation: x")
		}, errAWSFailed, ""},
		"OU の不存在の code が別の操作のものなら、打たない": {func(t *testing.T, f *fakeAWS, _ *options) {
			f.responses[spOUKey+spOU] = fail(t, "An error occurred (OrganizationalUnitNotFoundException) when calling the ListChildren operation: x")
		}, errAWSFailed, ""},
		"Root がちょうど1つでなければ、作らない": {func(_ *testing.T, f *fakeAWS, _ *options) {
			f.responses["organizations list-roots"] = ok(`{"Roots":[]}`)
		}, errAWSResponse, "Root"},
		"Root が2つなら、作らない": {func(_ *testing.T, f *fakeAWS, _ *options) {
			f.responses["organizations list-roots"] = ok(`{"Roots":[{"Id":"r-ab12"},{"Id":"r-cd34"}]}`)
		}, errAWSResponse, "Root"},
		"Root の ID が欠けていれば、作らない": {func(_ *testing.T, f *fakeAWS, _ *options) {
			f.responses["organizations list-roots"] = ok(`{"Roots":[{}]}`)
		}, errAWSResponse, "Root"},
		"role の一覧の欄が無ければ、作らない": {func(_ *testing.T, f *fakeAWS, _ *options) {
			f.responses["iam list-roles"] = ok(`{}`)
		}, errAWSResponse, "一覧の欄"},
		"StackSet の一覧の欄が null なら、作らない": {func(_ *testing.T, f *fakeAWS, _ *options) {
			f.responses["cloudformation list-stack-sets --status ACTIVE"] = ok(`{"Summaries":null}`)
		}, errAWSResponse, "一覧の欄"},
		"名前の無い StackSet が在れば、作らない": {func(_ *testing.T, f *fakeAWS, _ *options) {
			f.responses["cloudformation list-stack-sets --status ACTIVE"] = ok(`{"Summaries":[{}]}`)
		}, errAWSResponse, "名前の無い StackSet"},
		"permission set の role でなければ止まる": {func(_ *testing.T, f *fakeAWS, _ *options) {
			f.responses["sts get-caller-identity"] = ok(`{"Account":"` + spAccount + `","Arn":"arn:aws:iam::` + spAccount + `:user/break-glass/bg","UserId":"AIDA"}`)
		}, errPrecondition, "permission set"},
		"organization_admin でない permission set の role なら止まる": {func(_ *testing.T, f *fakeAWS, _ *options) {
			f.responses["sts get-caller-identity"] = ok(`{"Account":"` + spAccount + `","Arn":"arn:aws:sts::` + spAccount + `:assumed-role/AWSReservedSSO_tabp-read-only_9/owner","UserId":"AROA:owner"}`)
		}, errPrecondition, "tabp-organization-admin"},
		"permission set の一覧を読めなければ止まる": {func(_ *testing.T, _ *fakeAWS, o *options) {
			o.readFile = readFiles(map[string]string{})
		}, os.ErrNotExist, ""},
		"セッションの ID が読めなければ止まる": {func(_ *testing.T, f *fakeAWS, _ *options) {
			f.responses["sts get-caller-identity"] = ok(`{"Account":"` + spAccount + `","Arn":"` + spCallerArn + `"}`)
		}, errAWSResponse, "セッションの ID"},
		"呼び出し元の role の ARN が空なら止まる": {func(_ *testing.T, f *fakeAWS, _ *options) {
			f.responses["iam get-role --role-name "+spSSORole] = ok(`{"Role":{}}`)
		}, errAWSResponse, "role の ARN"},
		"aws の partition でなければ止まる": {func(_ *testing.T, f *fakeAWS, _ *options) {
			f.responses["sts get-caller-identity"] = ok(`{"Account":"` + spAccount + `","Arn":"arn:aws-us-gov:sts::` + spAccount + `:assumed-role/` + spSSORole + `/s","UserId":"x"}`)
		}, errPrecondition, "partition"},
		"provider の region が us-east-1 なら止まる": {func(_ *testing.T, _ *fakeAWS, o *options) {
			o.region = "us-east-1"
		}, errPrecondition, "us-east-1"},
	}

	for name, tc := range preconditions {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			f := probeWorld(t)
			o := spOptions(f, testRegion)
			tc.change(t, f, &o)

			_, err := spRunWith(t, f, o, testProject+"\n", true, nil)
			require.ErrorIs(t, err, tc.want)
			assert.Contains(t, err.Error(), tc.msg)
			assert.Empty(t, f.writes())
		})
	}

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
		"resource の無い拒否は判定不能": {fail(t, "An error occurred (AccessDeniedException) when calling the UpdateStackInstances operation: no"),
			result{outcome: undetermined, detail: "AccessDeniedException。拒否の resource を読めません"}},
		"ValidationError は通過で、理由の文を添える": {fail(t, spValidation), result{outcome: passed, detail: "ValidationError: OU does not exist"}},
		"StackInstanceNotFoundException は通過": {fail(t, "An error occurred (StackInstanceNotFoundException) when calling the UpdateStackInstances operation: y"),
			result{outcome: passed, detail: "StackInstanceNotFoundException: y"}},
		"別の操作の error code は判定不能": {fail(t, "An error occurred (ValidationError) when calling the AssumeRole operation: y"),
			result{outcome: undetermined, detail: "UpdateStackInstances の error code を読めません"}},
		"知らない error code は判定不能":   {fail(t, "An error occurred (Throttling) when calling the UpdateStackInstances operation: y"), result{outcome: undetermined, detail: "Throttling: y"}},
		"error code の無い失敗は判定不能":   {fail(t, "Could not connect to the endpoint URL"), result{outcome: undetermined, detail: "UpdateStackInstances の error code を読めません"}},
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

func Test_errorCode(t *testing.T) {
	t.Parallel()

	const s = "An error occurred (NoSuchEntity) when calling the DeleteRole operation: x"

	for name, tc := range map[string]struct{ op, want string }{
		"操作を問わなければ code を返す": {"", "NoSuchEntity"},
		"操作が合えば code を返す":    {"DeleteRole", "NoSuchEntity"},
		"操作が違えば空":            {"DeleteRolePolicy", ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tc.want, errorCode(s, tc.op))
		})
	}

	t.Run("形の違う文は空", func(t *testing.T) {
		t.Parallel()

		assert.Empty(t, errorCode("unexpected", ""))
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
		assert.JSONEq(t, want, targetPolicy("aws", spAccount, testRegion, testRegion, "g559p1"))
	})

	t.Run("type の region を * にした対照は、type の ARN の region だけが違う", func(t *testing.T) {
		t.Parallel()

		got := targetPolicy("aws", spAccount, testRegion, "*", "g559p1")
		want := strings.Replace(targetPolicy("aws", spAccount, testRegion, testRegion, "g559p1"),
			"cloudformation:ap-northeast-1::type/", "cloudformation:*::type/", 1)
		assert.JSONEq(t, want, got)
	})
}

func Test_stackSetArns(t *testing.T) {
	t.Parallel()

	t.Run("stackset と stackset-target の ARN を組む", func(t *testing.T) {
		t.Parallel()

		assert.Equal(t, []string{
			"arn:aws:cloudformation:ap-northeast-1:111111111111:stackset/g:*", "arn:aws:cloudformation::111111111111:stackset-target/g:*",
		}, stackSetArns("aws", spAccount, testRegion, "g"))
	})
}

func Test_allowPolicy(t *testing.T) {
	t.Parallel()

	t.Run("probe の StackSet と region を問わない type だけに、更新だけを許す", func(t *testing.T) {
		t.Parallel()

		assert.JSONEq(t, `{"Version":"2012-10-17","Statement":[{"Sid":"AllowControl","Effect":"Allow","Action":"cloudformation:UpdateStackInstances",`+
			`"Resource":["arn:aws:cloudformation:ap-northeast-1:111111111111:stackset/g559p1:*","arn:aws:cloudformation::111111111111:stackset-target/g559p1:*",`+
			`"arn:aws:cloudformation:*::type/resource/AWS-IAM-Role"]}]}`, allowPolicy("aws", spAccount, testRegion, "g559p1"))
	})
}

func Test_trustPolicy(t *testing.T) {
	t.Parallel()

	t.Run("呼び出し元の role の、呼び出し元のセッションだけに限る", func(t *testing.T) {
		t.Parallel()

		var doc map[string]any
		require.NoError(t, json.Unmarshal([]byte(trustPolicy("aws", spAccount, spPrincipal, spUserID)), &doc))
		assert.Equal(t, map[string]any{"Version": "2012-10-17", "Statement": []any{map[string]any{
			"Effect": "Allow", "Principal": map[string]any{"AWS": "arn:aws:iam::" + spAccount + ":root"}, "Action": "sts:AssumeRole",
			"Condition": map[string]any{
				"ArnEquals":    map[string]any{"aws:PrincipalArn": spPrincipal},
				"StringEquals": map[string]any{"aws:userid": spUserID},
			},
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

func Test_maskedError_Error(t *testing.T) {
	t.Parallel()

	t.Run("文の ID を伏せる", func(t *testing.T) {
		t.Parallel()

		assert.Equal(t, "x <root>", maskedError{xerrors.New("x r-ab12")}.Error())
	})
}

func Test_maskedError_Unwrap(t *testing.T) {
	t.Parallel()

	t.Run("連なりを保つ", func(t *testing.T) {
		t.Parallel()

		require.ErrorIs(t, maskedError{xerrors.Wrap(errPrecondition, "r-ab12")}, errPrecondition)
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

func Test_outcomes(t *testing.T) {
	t.Parallel()

	t.Run("結果の分類の並び", func(t *testing.T) {
		t.Parallel()

		assert.Equal(t, []outcome{denied, passed}, outcomes([]result{{outcome: denied}, {outcome: passed}}))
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

func spProbe(f *fakeAWS) (*probe, *bytes.Buffer) {
	var out bytes.Buffer

	p := &probe{o: spOptions(f, testRegion), c: testClient(f, stackInstanceProbeWrites...), w: &out, name: spName,
		partition: "aws", account: spAccount, ou: spOU, sigs: make(chan os.Signal, 1)}
	limited := []outcome{passed, denied, denied}
	p.roles = []probeRole{
		{suffix: "d0", label: "D0（権限なし）", want: []outcome{denied, denied, denied}, control: true},
		{suffix: "a", label: "A（条件なしで許す）", policy: spPolicy("a"), want: []outcome{passed, passed, passed}, control: true},
		{suffix: "c", label: "C（type の region を問わず、条件だけで限る）", policy: spPolicy("c"), want: limited, typeDenial: true},
		{suffix: "t", label: "T（本番の文の写し）", policy: spPolicy("t"), want: limited, typeDenial: true},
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

	t.Run("呼び出し元の role の ARN とセッションの ID を返し、partition・アカウント・OU を控える", func(t *testing.T) {
		t.Parallel()

		f := probeWorld(t)
		p := &probe{o: spOptions(f, testRegion), c: testClient(f), name: spName}

		principal, userID, err := p.preconditions()
		require.NoError(t, err)
		assert.Equal(t, []string{spPrincipal, spUserID, "aws", spAccount, spOU}, []string{principal, userID, p.partition, p.account, p.ou})
	})
}

func Test_probe_absentOU(t *testing.T) {
	t.Parallel()

	t.Run("OU が無ければ nil で、OU の ID を控える", func(t *testing.T) {
		t.Parallel()

		p, _ := spProbe(probeWorld(t))
		p.ou = ""
		require.NoError(t, p.absentOU())
		assert.Equal(t, spOU, p.ou)
	})
}

func Test_probe_leftovers(t *testing.T) {
	t.Parallel()

	t.Run("名前が接頭辞で始まる role と ACTIVE の StackSet だけを数える", func(t *testing.T) {
		t.Parallel()

		f := probeWorld(t)
		f.responses["iam list-roles"] = ok(`{"Roles":[{"RoleName":"g559p1-a"},{"RoleName":"tabp-x"}]}`)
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

	t.Run("シグナルを受けていれば1回だけ errInterrupted、無ければ nil", func(t *testing.T) {
		t.Parallel()

		p, _ := spProbe(probeWorld(t))
		require.NoError(t, p.interrupted())

		p.sigs <- syscall.SIGTERM
		require.ErrorIs(t, p.interrupted(), errInterrupted)
		require.NoError(t, p.interrupted())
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

	t.Run("AWS が StackSet の作成を拒めば、片付けの対象から外し、role は作らない", func(t *testing.T) {
		t.Parallel()

		f := probeWorld(t)
		f.responses[spCreateStackSet] = fail(t, "An error occurred (NameAlreadyExistsException) when calling the CreateStackSet operation: x")

		p, _ := spProbe(f)
		require.ErrorIs(t, p.run(spPrincipal, spUserID), errAWSFailed)
		assert.False(t, p.stackSet)
		assert.Empty(t, p.uncertain)
		assert.Empty(t, p.created)
		assert.Equal(t, []string{spCreateStackSet}, f.writes())
	})

	t.Run("StackSet の作成の応答を受け取れなければ、片付けの対象に残し、作られたかが分からないとする", func(t *testing.T) {
		t.Parallel()

		f := probeWorld(t)
		f.responses[spCreateStackSet] = fail(t, "Read timeout on endpoint URL")

		p, _ := spProbe(f)
		require.ErrorIs(t, p.run(spPrincipal, spUserID), errAWSFailed)
		assert.True(t, p.stackSet)
		assert.Equal(t, map[string]bool{"StackSet " + spName: true}, p.uncertain)
	})

	t.Run("AWS が role の作成を拒めば、その role を片付けの対象から外す", func(t *testing.T) {
		t.Parallel()

		f := probeWorld(t)
		f.responses[spCreateRole("a")] = fail(t, "An error occurred (EntityAlreadyExists) when calling the CreateRole operation: x")

		p, _ := spProbe(f)
		require.ErrorIs(t, p.run(spPrincipal, spUserID), errAWSFailed)
		assert.Equal(t, []probeRole{{suffix: "d0"}}, p.created)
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
		assert.Equal(t, []outcome{denied, denied, denied}, outcomes(res))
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
		_, err := p.waitOperation("op-1")
		require.ErrorIs(t, err, errAWSResponse)
	})
}

func Test_probe_verdict(t *testing.T) {
	t.Parallel()

	d := result{outcome: denied, detail: "AccessDenied", resource: typeArnUS}
	v := result{outcome: passed, detail: "ValidationError"}

	t.Run("期待どおりなら12行とも通り、拒否の行に resource の型を出す", func(t *testing.T) {
		t.Parallel()

		p, out := spProbe(probeWorld(t))

		require.NoError(t, p.verdict([][]result{{d, d, d}, {v, v, v}, {v, d, d}, {v, d, d}}, nil))
		assert.Equal(t, 12, strings.Count(out.String(), "✅"))
		assert.Contains(t, out.String(), "✅ T（本番の文の写し）・両方: 拒否（AccessDenied）、resource の型 type（"+typeArnUS+"）。期待は拒否（resource の型 type）")
	})

	t.Run("D0 の拒否は resource の型を問わない", func(t *testing.T) {
		t.Parallel()

		p, _ := spProbe(probeWorld(t))
		s := result{outcome: denied, detail: "AccessDenied", resource: "arn:aws:cloudformation:r:1:stackset/g:*"}

		require.NoError(t, p.verdict([][]result{{s, s, s}, {v, v, v}, {v, d, d}, {v, d, d}}, nil))
	})

	t.Run("T の判定不能は NG", func(t *testing.T) {
		t.Parallel()

		p, _ := spProbe(probeWorld(t))

		require.ErrorIs(t, p.verdict([][]result{{d, d, d}, {v, v, v}, {v, d, d}, {v, {outcome: undetermined, detail: "Throttling"}, d}}, nil), errNG)
	})

	t.Run("打たなかった role は、それぞれ NG の行に出す", func(t *testing.T) {
		t.Parallel()

		p, out := spProbe(probeWorld(t))

		require.ErrorIs(t, p.verdict([][]result{{v, d, d}}, nil), errNG)
		assert.Equal(t, 3, strings.Count(out.String(), "対照（D0・A）が期待と違うので、"))
	})

	t.Run("途中で止まれば、止まった role と、後の打たなかった role を NG の行に出す", func(t *testing.T) {
		t.Parallel()

		p, out := spProbe(probeWorld(t))

		require.ErrorIs(t, p.verdict([][]result{{d, d, d}, {v}}, errAWSResponse), errNG)
		assert.Equal(t, 4, strings.Count(out.String(), "✅"))
		assert.Contains(t, out.String(), "❌ A（条件なしで許す） は途中で止まりました")
		assert.Equal(t, 2, strings.Count(out.String(), "途中で止まったので、"))
	})

	t.Run("最初の role で止まれば、その role は途中で止まった行だけを出す", func(t *testing.T) {
		t.Parallel()

		p, out := spProbe(probeWorld(t))

		require.ErrorIs(t, p.verdict([][]result{nil}, errAWSResponse), errNG)
		assert.Contains(t, out.String(), "❌ D0（権限なし） は途中で止まりました")
		assert.Equal(t, 3, strings.Count(out.String(), "途中で止まったので、"))
	})
}

func Test_rowsAt(t *testing.T) {
	t.Parallel()

	t.Run("範囲の内なら結果と true、外なら false", func(t *testing.T) {
		t.Parallel()

		results := [][]result{{{outcome: denied}}}
		rows, ran := rowsAt(results, 0)
		assert.True(t, ran)
		assert.Equal(t, results[0], rows)

		for _, i := range []int{-1, 1} {
			_, ran := rowsAt(results, i)
			assert.False(t, ran, i)
		}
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
		assert.Equal(t, "# 片付け: 残り 0\n", out.String())
	})

	t.Run("StackSet の操作が終わらなくても、role は消す", func(t *testing.T) {
		t.Parallel()

		f := probeWorld(t)
		f.responses["cloudformation list-stack-set-operations --stack-set-name "+spName] = ok(`{"Summaries":[{"Status":"RUNNING"}]}`)
		f.responses["cloudformation delete-stack-set --stack-set-name "+spName] = fail(t, "An error occurred (OperationInProgressException) when calling the DeleteStackSet operation: x")

		p, _ := spProbe(f)
		p.stackSet = true
		p.created = []probeRole{{suffix: "d0"}}

		err := p.cleanup()
		require.ErrorIs(t, err, errProbeCleanup)
		require.ErrorIs(t, err, errAWSResponse)
		assert.Contains(t, f.writes(), "iam delete-role --role-name "+spName+"-d0")
	})

	t.Run("StackSet が無ければ、既に消えたとみなす", func(t *testing.T) {
		t.Parallel()

		f := probeWorld(t)
		f.responses["cloudformation list-stack-set-operations --stack-set-name "+spName] = fail(t, "An error occurred (StackSetNotFoundException) when calling the ListStackSetOperations operation: x")
		f.responses["cloudformation delete-stack-set --stack-set-name "+spName] = fail(t, "An error occurred (StackSetNotFoundException) when calling the DeleteStackSet operation: x")

		p, _ := spProbe(f)
		p.stackSet = true

		require.NoError(t, p.cleanup())
	})
}

func Test_probe_waitIdle(t *testing.T) {
	t.Parallel()

	t.Run("処理中の操作と知らない状態が並べば、待たずにエラー", func(t *testing.T) {
		t.Parallel()

		f := probeWorld(t)
		f.responses["cloudformation list-stack-set-operations --stack-set-name "+spName] = ok(`{"Summaries":[{"Status":"RUNNING"},{"Status":"PAUSED"}]}`)

		p, _ := spProbe(f)
		p.o.sleep = func(time.Duration) { t.Error("待ってはいけません") }

		require.ErrorIs(t, p.waitIdle(), errAWSResponse)
		assert.Equal(t, 1, strings.Count(strings.Join(f.joined(), "\n"), "list-stack-set-operations"))
	})

	t.Run("操作の一覧が明示の空なら、待たずに nil", func(t *testing.T) {
		t.Parallel()

		f := probeWorld(t)
		f.responses["cloudformation list-stack-set-operations --stack-set-name "+spName] = ok(`{"Summaries":[]}`)

		p, _ := spProbe(f)
		require.NoError(t, p.waitIdle())
	})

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

func Test_probeName(t *testing.T) {
	t.Parallel()

	t.Run("ナノ秒の時刻か乱数が違えば別の名前にする", func(t *testing.T) {
		t.Parallel()

		a := probeName(time.Unix(1, 0), "aaaaaa")
		assert.NotEqual(t, a, probeName(time.Unix(1, 1), "aaaaaa"))
		assert.NotEqual(t, a, probeName(time.Unix(1, 0), "bbbbbb"))
		assert.Equal(t, "g559p"+strconv.FormatInt(time.Unix(1, 0).UnixNano(), 36)+"aaaaaa", a)
	})
}

func Test_probeNonce(t *testing.T) {
	t.Parallel()

	t.Run("小文字の16進の6文字で、起動ごとに変わる", func(t *testing.T) {
		t.Parallel()

		a, b := probeNonce(), probeNonce()
		assert.Regexp(t, `^[0-9a-f]{6}$`, a)
		assert.NotEqual(t, a, b)
	})
}

func Test_errorMessage(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct{ in, want string }{
		"操作の名前の後の文を、ID を伏せて返す": {"An error occurred (ValidationError) when calling the X operation: OU ou-ab12-12345678 r-ab12\nmore", "OU <ou> <root>"},
		"形の違う文は空":              {"unexpected", ""},
		"長ければ切る":               {"An error occurred (E) when calling the X operation: " + strings.Repeat("あ", maxMessage+1), strings.Repeat("あ", maxMessage) + "…"},
		"上限ちょうどなら切らない":         {"An error occurred (E) when calling the X operation: " + strings.Repeat("あ", maxMessage), strings.Repeat("あ", maxMessage)},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tc.want, errorMessage(tc.in))
		})
	}
}

func Test_probe_settle(t *testing.T) {
	t.Parallel()

	t.Run("error code の在る応答は作られないとし、無ければ作られたかが分からないとする", func(t *testing.T) {
		t.Parallel()

		p, _ := spProbe(probeWorld(t))
		assert.False(t, p.settle(awsResult{stderr: "An error occurred (EntityAlreadyExists) when calling the CreateRole operation: x"}, "CreateRole", "role x"))
		assert.Empty(t, p.uncertain)

		assert.True(t, p.settle(awsResult{stderr: "Read timeout"}, "CreateRole", "role x"))
		assert.Equal(t, map[string]bool{"role x": true}, p.uncertain)
	})
}

func Test_probe_ownLeftovers(t *testing.T) {
	t.Parallel()

	t.Run("この起動が作った role と StackSet だけを返し、作成を拒まれた名前は返さない", func(t *testing.T) {
		t.Parallel()

		f := probeWorld(t)
		f.responses["iam list-roles"] = ok(`{"Roles":[{"RoleName":"` + spName + `-t"},{"RoleName":"` + spName + `-a"},{"RoleName":"g559pother-t"}]}`)
		f.responses["cloudformation list-stack-sets --status ACTIVE"] = ok(`{"Summaries":[{"StackSetName":"` + spName + `"},{"StackSetName":"g559pother"}]}`)

		p, _ := spProbe(f)
		p.stackSet = true
		p.created = []probeRole{{suffix: "t"}}
		names, err := p.ownLeftovers()
		require.NoError(t, err)
		assert.Equal(t, []string{"role " + spName + "-t", "StackSet " + spName}, names)
	})
}

func Test_probe_deleteRole(t *testing.T) {
	t.Parallel()

	t.Run("inline policy が無くても role を消し、前の失敗の記録を消す", func(t *testing.T) {
		t.Parallel()

		f := probeWorld(t)
		f.responses["iam delete-role-policy --role-name "+spName+"-d0 --policy-name g559p-probe"] =
			fail(t, "An error occurred (NoSuchEntity) when calling the DeleteRolePolicy operation: x")

		p, _ := spProbe(f)
		failed := map[string]error{"role " + spName + "-d0": errAWSFailed}
		p.deleteRole(spName+"-d0", failed)
		assert.Empty(t, failed)
		assert.Contains(t, f.writes(), "iam delete-role --role-name "+spName+"-d0")
	})

	t.Run("inline policy を消せなければ、role を消さずに失敗を残す", func(t *testing.T) {
		t.Parallel()

		f := probeWorld(t)
		f.responses["iam delete-role-policy --role-name "+spName+"-a --policy-name g559p-probe"] =
			fail(t, "An error occurred (AccessDenied) when calling the DeleteRolePolicy operation: x")

		p, _ := spProbe(f)
		failed := map[string]error{}
		p.deleteRole(spName+"-a", failed)
		require.ErrorIs(t, failed["role "+spName+"-a"], errAWSFailed)
		assert.NotContains(t, f.writes(), "iam delete-role --role-name "+spName+"-a")
	})
}

func Test_probe_deleteStackSet(t *testing.T) {
	t.Parallel()

	t.Run("削除が失敗すれば失敗を残す", func(t *testing.T) {
		t.Parallel()

		f := probeWorld(t)
		f.responses["cloudformation delete-stack-set --stack-set-name "+spName] = fail(t, "An error occurred (OperationInProgressException) when calling the DeleteStackSet operation: x")

		p, _ := spProbe(f)
		failed := map[string]error{}
		p.deleteStackSet(failed)
		require.ErrorIs(t, failed["StackSet "+spName], errAWSFailed)
	})
}

func Test_probe_remove(t *testing.T) {
	t.Parallel()

	t.Run("既に無いの code は、その操作のものだけを成功とみなす", func(t *testing.T) {
		t.Parallel()

		f := probeWorld(t)
		key := "iam delete-role --role-name " + spName + "-d0"
		f.seq = map[string][]awsResult{key: {
			fail(t, "An error occurred (NoSuchEntity) when calling the DeleteRole operation: x"),
			fail(t, "An error occurred (NoSuchEntity) when calling the GetRole operation: x"),
		}}

		p, _ := spProbe(f)
		require.NoError(t, p.remove("DeleteRole", "iam", "delete-role", "--role-name", spName+"-d0"))
		require.ErrorIs(t, p.remove("DeleteRole", "iam", "delete-role", "--role-name", spName+"-d0"), errAWSFailed)
	})
}
