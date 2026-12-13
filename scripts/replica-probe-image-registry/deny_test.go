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
	residentRepo         = residentName + "-sandbox/replica-probe"
	residentRole         = residentName + "-sandbox-replica-probe"
	residentDescribeCall = "ecr describe-repositories --repository-names " + residentRepo + tail
)

func denyHarness(t *testing.T, edit map[string]replicatest.Result) *harness {
	t.Helper()

	responses := map[string]replicatest.Result{
		lifecycleCall(residentRepo):    identityDeny("AccessDeniedException", "GetLifecyclePolicy", "ecr:GetLifecyclePolicy"),
		lifecycleCall(apiRepo):         {Out: "{}"},
		"iam get-role " + residentRole: identityDeny("AccessDenied", "GetRole", "iam:GetRole"),
		"iam get-role " + apiRole:      {Out: "{}"},
		residentDescribeCall:           implicitDeny("AccessDeniedException", "DescribeRepositories", "ecr:DescribeRepositories"),
	}

	for k, v := range edit {
		responses[k] = v
	}

	return newHarness(t, responses).withRecord(t, testRecord())
}

func denyArgs() replica.Args {
	a := stageArgs("deny")
	a.Resident = residentName

	return a
}

func Test_deny(t *testing.T) {
	t.Parallel()

	t.Run("常駐の名前の形への要求が明示の Deny で拒まれ、対照が通り、名前を指定した describe が許す文の無いことで拒まれれば OK", func(t *testing.T) {
		t.Parallel()

		h := denyHarness(t, nil)

		out, err, res := runStage(t, h, denyArgs(), deny)
		require.NoError(t, err)
		require.NoError(t, res)
		assert.Equal(t, 5, strings.Count(out, "✅"))
		assert.Equal(t, []string{
			lifecycleCall(residentRepo), lifecycleCall(apiRepo),
			"iam get-role --role-name " + residentRole + " --output json", "iam get-role --role-name " + apiRole + " --output json",
			residentDescribeCall,
		}, h.aws.Calls)
	})

	for name, c := range map[string]struct {
		edit map[string]replicatest.Result
		want string
	}{
		"常駐の名前の形の lifecycle の読み取りが通る": {map[string]replicatest.Result{lifecycleCall(residentRepo): {Out: "{}"}}, "拒まれなかった"},
		"常駐の名前の形の role の読み取りが許す文の無い拒否": {
			map[string]replicatest.Result{"iam get-role " + residentRole: implicitDeny("AccessDenied", "GetRole", "iam:GetRole")}, "許す文が無いことで拒まれた",
		},
		"対照の lifecycle の読み取りが通らない": {
			map[string]replicatest.Result{lifecycleCall(apiRepo): implicitDeny("AccessDeniedException", "GetLifecyclePolicy", "ecr:GetLifecyclePolicy")}, "通らなかった（対照）",
		},
		"対照の push の role の読み取りが通らない": {
			map[string]replicatest.Result{"iam get-role " + apiRole: identityDeny("AccessDenied", "GetRole", "iam:GetRole")}, "通らなかった（対照）",
		},
		"常駐の名前の形の lifecycle の読み取りが、Deny が無く repository が無いことで失敗する": {
			map[string]replicatest.Result{lifecycleCall(residentRepo): cliError("RepositoryNotFoundException", "GetLifecyclePolicy")}, "認可を通った",
		},
		"常駐の名前の形の role の読み取りが、Deny が無く role が無いことで失敗する": {
			map[string]replicatest.Result{"iam get-role " + residentRole: cliError("NoSuchEntity", "GetRole")}, "認可を通った",
		},
		"常駐の名前の形を指定した describe が明示の Deny で拒まれる": {
			map[string]replicatest.Result{residentDescribeCall: identityDeny("AccessDeniedException", "DescribeRepositories", "ecr:DescribeRepositories")}, "許す文が無いことを立証できない",
		},
		"常駐の名前の形を指定した describe が認可を通る": {
			map[string]replicatest.Result{residentDescribeCall: cliError("RepositoryNotFoundException", "DescribeRepositories")}, "認可を通った（拒まれなかった）",
		},
	} {
		t.Run(name+"なら NG", func(t *testing.T) {
			t.Parallel()

			out, err, res := runStage(t, denyHarness(t, c.edit), denyArgs(), deny)
			require.NoError(t, err)
			require.ErrorIs(t, res, replica.ErrNG)
			assert.Contains(t, out, c.want)
		})
	}

	t.Run("常駐の名前の形の要求の拒否の理由を取れなければ、後の要求を打たずに判定できない", func(t *testing.T) {
		t.Parallel()

		h := denyHarness(t, map[string]replicatest.Result{lifecycleCall(residentRepo): cliError("AccessDeniedException", "GetLifecyclePolicy")})

		_, err, _ := runStage(t, h, denyArgs(), deny)
		require.ErrorIs(t, err, replica.ErrResponse)
		assert.Equal(t, []string{lifecycleCall(residentRepo)}, h.aws.Calls)
	})

	t.Run("最後の名前指定 describe で判定できなければ段を成功にしない", func(t *testing.T) {
		t.Parallel()

		for name, res := range map[string]struct {
			res  replicatest.Result
			want error
		}{
			"理由を識別できない応答": {cliError("ThrottlingException", "DescribeRepositories"), replica.ErrResponse},
			"aws の起動の失敗":  {replicatest.Result{Err: replica.ErrAWS}, replica.ErrAWS},
		} {
			h := denyHarness(t, map[string]replicatest.Result{residentDescribeCall: res.res})

			_, err, _ := runStage(t, h, denyArgs(), deny)
			require.ErrorIs(t, err, res.want, name)
		}
	})

	t.Run("記録が無ければ、要求を打たずに前提の欠けにする", func(t *testing.T) {
		t.Parallel()

		h := newHarness(t, nil)

		_, err, _ := runStage(t, h, denyArgs(), deny)
		require.ErrorIs(t, err, replica.ErrPrecondition)
		assert.Empty(t, h.aws.Calls)
	})
}

// implicitDenyBy は、phrase（AccessDenied の文の policy の型の語）の policy に許す文が無いことによる拒否の応答。
func implicitDenyBy(phrase, action string) replicatest.Result {
	return replicatest.CLIFailure("\nAn error occurred (AccessDeniedException) when calling the DescribeRepositories operation: User: x is not authorized to perform: " +
		action + " on resource: x because no " + phrase + " policy allows the " + action + " action\n")
}

func Test_expectNamedNotAllowed(t *testing.T) {
	t.Parallel()

	r, err := readReplica(testRecord())
	require.NoError(t, err)

	run := func(t *testing.T, res replicatest.Result) (string, error, error) {
		t.Helper()

		h := newHarness(t, map[string]replicatest.Result{residentDescribeCall: res})
		s, buf := newStage(t, h, denyArgs())
		err := expectNamedNotAllowed(s, r, residentRepo)
		assertPublic(t, buf.String())

		return buf.String(), err, s.Report.Result()
	}

	for name, res := range map[string]replicatest.Result{
		"AccessDeniedException": implicitDeny("AccessDeniedException", "DescribeRepositories", "ecr:DescribeRepositories"),
		"AccessDenied":          implicitDeny("AccessDenied", "DescribeRepositories", "ecr:DescribeRepositories"),
	} {
		t.Run("code が "+name+" で identity-based policy に許す文が無い拒否なら OK", func(t *testing.T) {
			t.Parallel()

			out, err, res := run(t, res)
			require.NoError(t, err)
			require.NoError(t, res)
			assert.Equal(t, 1, strings.Count(out, "✅ 常駐の名前の形を指定した repository の describe-repositories の要求が、identity-based policy に許す文が無いことで拒まれた"))
		})
	}

	for name, c := range map[string]struct {
		res  replicatest.Result
		want string
	}{
		"成功":                          {replicatest.Result{Out: `{"repositories":[]}`}, "拒まれなかった"},
		"RepositoryNotFoundException": {cliError("RepositoryNotFoundException", "DescribeRepositories"), "認可を通った（拒まれなかった）"},
		"identity-based の明示の Deny":    {identityDeny("AccessDeniedException", "DescribeRepositories", "ecr:DescribeRepositories"), "許す文が無いことを立証できない"},
		"resource-based の明示の Deny": {
			replicatest.CLIFailure(replicatest.ExplicitDenyStderr("AccessDeniedException", "DescribeRepositories", "ecr:DescribeRepositories", "resource-based")), "許す文が無いことを立証できない",
		},
	} {
		t.Run(name+"なら NG", func(t *testing.T) {
			t.Parallel()

			out, err, res := run(t, c.res)
			require.NoError(t, err)
			require.ErrorIs(t, res, replica.ErrNG)
			assert.Contains(t, out, c.want)
			assert.NotContains(t, out, "✅")
		})
	}

	for name, res := range map[string]replicatest.Result{
		"理由の無い AccessDenied":              cliError("AccessDenied", "DescribeRepositories"),
		"対象 Action の AccessDenied で理由が無い": replicatest.CLIFailure("\nAn error occurred (AccessDeniedException) when calling the DescribeRepositories operation: User: x is not authorized to perform: ecr:DescribeRepositories on resource: x\n"),
		"対象 Action と暗黙拒否の理由があっても別の code":  implicitDeny("ThrottlingException", "DescribeRepositories", "ecr:DescribeRepositories"),
		"permissions boundary に許す文が無い拒否":  implicitDenyBy("permissions boundary", "ecr:DescribeRepositories"),
		"SCP に許す文が無い拒否":                   implicitDenyBy("service control", "ecr:DescribeRepositories"),
		"別の Action の許す文が無い拒否":             implicitDenyBy("identity-based", "ecr:DescribeImages"),
		"別の Action の明示の Deny":             replicatest.CLIFailure(replicatest.ExplicitDenyStderr("AccessDeniedException", "DescribeRepositories", "ecr:DescribeImages", "identity-based")),
		"ほかの code":                        cliError("ThrottlingException", "DescribeRepositories"),
		"CLI の形でない失敗":                     replicatest.CLIFailure("x"),
	} {
		t.Run(name+"なら、判定できない", func(t *testing.T) {
			t.Parallel()

			out, err, result := run(t, res)
			require.ErrorIs(t, err, replica.ErrResponse)
			require.NoError(t, result)
			assert.NotContains(t, out, "✅")
			assert.NotContains(t, out, "❌")
			assert.Contains(t, out, "常駐の名前の形を指定した repository の describe-repositories の要求の失敗の理由を識別できない")
		})
	}
}
