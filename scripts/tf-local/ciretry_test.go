package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	retryModule       = "module.deployment_identity.module.github_oidc."
	retryInlineAdr    = retryModule + "aws_iam_role_policy.apply_identity"
	retryAttachAdr    = retryModule + "aws_iam_role_policy_attachment.audit_evidence_read[0]"
	retryPolicyAdr    = retryModule + "aws_iam_policy.audit_evidence_read[0]"
	retryRoleAdr      = retryModule + `aws_iam_role.this["apply"]`
	retryRoleName     = "tabp-log-archive-ci-apply"
	retryProfile      = "tabp-log-archive-ci-apply-identity"
	retryRoleArnValue = "arn:aws:iam::123456789012:role/" + retryRoleName
	retryOldARN       = "arn:aws:iam::123456789012:policy/tabp-log-archive-ci-apply-workload"
	retryNewARN       = "arn:aws:iam::123456789012:policy/tabp-log-archive-ci-apply-audit-evidence-read"
)

// retryDoc は、retryRoleArnValue への iam:AttachRolePolicy を、arns の管理 policy に限って許す inline policy の文書です。
func retryDoc(t *testing.T, arns ...string) string {
	t.Helper()
	raw, err := json.Marshal(map[string]any{
		"Version": "2012-10-17",
		"Statement": []any{
			map[string]any{"Effect": "Allow", "Action": "iam:GetRole", "Resource": "*"},
			map[string]any{"Effect": "Allow", "Action": []string{"iam:AttachRolePolicy", "iam:DetachRolePolicy"}, "Resource": retryRoleArnValue,
				"Condition": map[string]any{"ArnEquals": map[string]any{"iam:PolicyARN": arns}}},
		},
	})
	require.NoError(t, err)
	return string(raw)
}

func retryJSON(t *testing.T, v any) string {
	t.Helper()
	raw, err := json.Marshal(v)
	require.NoError(t, err)
	return string(raw)
}

func retryRC(address, typ string, actions []string, before, after, unknown map[string]any) map[string]any {
	return map[string]any{"address": address, "mode": "managed", "type": typ,
		"change": map[string]any{"actions": actions, "before": before, "after": after, "after_unknown": unknown}}
}

// retryConfig は、初回と2回目の plan の configuration です。terraform show -json は入れ子の block を、nesting mode が list と
// set なら配列、single なら object、map なら label を鍵にした object で表す。state_backend は modules/s3 の lifecycle の
// rule（list の入れ子と、空の filter）を写し、map の形の式を持つ resource を1つ並べる。
var retryConfig = map[string]any{"root_module": map[string]any{"module_calls": map[string]any{
	"state_backend": map[string]any{"module": map[string]any{
		"module_calls": map[string]any{"s3": map[string]any{"module": map[string]any{"resources": []any{
			map[string]any{"address": "aws_s3_bucket_lifecycle_configuration.this", "expressions": map[string]any{
				"bucket": map[string]any{"references": []string{"aws_s3_bucket.this.id", "aws_s3_bucket.this"}},
				"rule": []any{map[string]any{
					"id":                                map[string]any{"constant_value": "expire-noncurrent-versions"},
					"status":                            map[string]any{"constant_value": "Enabled"},
					"filter":                            []any{map[string]any{}},
					"expiration":                        []any{map[string]any{"expired_object_delete_marker": map[string]any{"constant_value": true}}},
					"noncurrent_version_expiration":     []any{map[string]any{"noncurrent_days": map[string]any{"references": []string{"var.noncurrent_version_retention_days"}}}},
					"abort_incomplete_multipart_upload": []any{map[string]any{"days_after_initiation": map[string]any{"constant_value": 1}}},
				}},
			}},
		}}}},
		"resources": []any{
			map[string]any{"address": "aws_example.map_block", "expressions": map[string]any{
				"setting": map[string]any{"a": map[string]any{"value": map[string]any{"constant_value": "x"}}},
			}},
		},
	}},
	"deployment_identity": map[string]any{
		"module": map[string]any{"module_calls": map[string]any{"github_oidc": map[string]any{"module": map[string]any{"resources": []any{
			map[string]any{"address": "aws_iam_role_policy_attachment.audit_evidence_read", "expressions": map[string]any{
				"policy_arn": map[string]any{"references": []string{"aws_iam_policy.audit_evidence_read[0].arn", "aws_iam_policy.audit_evidence_read"}}}},
		}}}}}},
}}}

// retryFirstPlan は、初回の plan です。inline policy を更新して新しい管理 policy の付与を許し、その管理 policy を作って付ける。
func retryFirstPlan(t *testing.T) string {
	t.Helper()
	return retryJSON(t, map[string]any{
		"format_version": "1.2",
		"resource_changes": []any{
			retryRC(retryInlineAdr, inlinePolicyType, []string{"update"}, map[string]any{"policy": retryDoc(t, retryOldARN), "role": retryProfile},
				map[string]any{"policy": retryDoc(t, retryOldARN, retryNewARN), "role": retryProfile}, nil),
			retryRC(retryPolicyAdr, managedPolicyType, []string{"create"}, nil, map[string]any{"name": "x"}, map[string]any{"arn": true}),
			retryRC(retryAttachAdr, attachmentType, []string{"create"}, nil, map[string]any{"role": retryRoleName}, map[string]any{"policy_arn": true}),
		},
		"prior_state": retryPrior([]any{
			map[string]any{"address": retryInlineAdr, "mode": "managed", "type": inlinePolicyType, "values": map[string]any{"policy": retryDoc(t, retryOldARN)}},
			map[string]any{"address": retryRoleAdr, "mode": "managed", "type": "aws_iam_role", "values": map[string]any{"name": retryRoleName, "arn": retryRoleArnValue}},
		}),
		"configuration": retryConfig,
	})
}

// retrySecondPlan は、2回目の plan です。changes が nil なら、初回に拒まれた付与だけが残る。
func retrySecondPlan(t *testing.T, inlineDoc string, changes []any) string {
	t.Helper()
	if changes == nil {
		changes = []any{
			retryRC(retryInlineAdr, inlinePolicyType, []string{"no-op"}, nil, nil, nil),
			retryRC(retryAttachAdr, attachmentType, []string{"create"}, nil, map[string]any{"role": retryRoleName, "policy_arn": retryNewARN}, nil),
		}
	}
	return retryJSON(t, map[string]any{
		"format_version":   "1.2",
		"resource_changes": changes,
		"output_changes":   map[string]any{"o": map[string]any{"actions": []string{"no-op"}}},
		"prior_state": retryPrior([]any{
			map[string]any{"address": retryInlineAdr, "mode": "managed", "type": inlinePolicyType, "values": map[string]any{"policy": inlineDoc}},
			map[string]any{"address": retryPolicyAdr, "mode": "managed", "type": managedPolicyType, "values": map[string]any{"arn": retryNewARN}},
			map[string]any{"address": retryRoleAdr, "mode": "managed", "type": "aws_iam_role", "values": map[string]any{"name": retryRoleName, "arn": retryRoleArnValue}},
		}),
		"configuration": retryConfig,
	})
}

func retryPrior(resources []any) map[string]any {
	return map[string]any{"values": map[string]any{"root_module": map[string]any{"child_modules": []any{
		map[string]any{"address": "module.deployment_identity.module.github_oidc", "resources": resources},
	}}}}
}

const retrySDKDeny = "attaching IAM Policy to IAM Role: operation error IAM: AttachRolePolicy, https response error StatusCode: 403, " +
	"RequestID: r, api error AccessDenied: User: arn:aws:sts::123456789012:assumed-role/x/y is not authorized to perform: " +
	"iam:AttachRolePolicy on resource: role " + retryRoleName + " because no identity-based policy allows the iam:AttachRolePolicy action"

// retryHookID は、id_value を持つ apply_complete の行です。
func retryHookID(address, id string) string {
	return fmt.Sprintf(`{"@level":"info","type":"apply_complete","hook":{"resource":{"addr":%q},"action":"create","id_key":"id","id_value":%q}}`, address, id)
}

func retryHook(typ, address string) string {
	return fmt.Sprintf(`{"@level":"info","type":%q,"hook":{"resource":{"addr":%q},"action":"update"}}`, typ, address)
}

func retryDiag(t *testing.T, address, detail string) string {
	t.Helper()
	return retryJSON(t, map[string]any{"@level": "error", "type": "diagnostic",
		"diagnostic": map[string]any{"severity": "error", "summary": "creating IAM Role Policy Attachment", "detail": detail, "address": address}})
}

// retryStream は、初回の apply の stream です。inline policy と管理 policy の更新が終わった後に、付与が拒まれる。
func retryStream(t *testing.T) string {
	t.Helper()
	return strings.Join([]string{
		retryHook("apply_start", retryInlineAdr),
		retryHook("apply_complete", retryInlineAdr),
		retryHookID(retryPolicyAdr, retryNewARN),
		retryHook("apply_start", retryAttachAdr),
		retryHook("apply_errored", retryAttachAdr),
		retryDiag(t, retryAttachAdr, retrySDKDeny),
	}, "\n") + "\n"
}

// retryRemote は、ls-remote の応答です。
func retryRemote(sha string) string {
	return sha + "\trefs/heads/main\n" + sha + "\trefs/heads/log-archive\n"
}

type retryFlow struct {
	*flow
	slept []time.Duration
}

// newRetryFlow は、log-archive の identity root の apply の入口を、初回の apply まで進めます。
func newRetryFlow(t *testing.T, knobs map[string]string) *retryFlow {
	t.Helper()
	defaults := map[string]string{
		stepCIPlanLock + ".1.out": planLog + `{"@level":"info","type":"change_summary","changes":{"add":2,"change":1,"import":0,"remove":0,"operation":"plan"}}` + "\n",
		stepCIShow + ".1.out":     retryFirstPlan(t),
		stepCIShow + ".2.out":     retrySecondPlan(t, retryDoc(t, retryOldARN, retryNewARN), nil),
		stepCIApply + ".1.out":    retryStream(t),
		stepCIApply + ".1.rc":     "1",
		stepCIApply + ".2.out":    `{"@level":"info","type":"log"}` + "\n",
		stepRetryHead + ".out":    commitSHA + "\n",
		stepRetryRemote + ".out":  retryRemote(commitSHA),
	}
	for k, v := range knobs {
		defaults[k] = v
	}
	f := &retryFlow{flow: memberFlowWith(t, "log-archive", "identity", defaults)}
	f.d.environ = append(f.d.environ, "GITHUB_EVENT_NAME=push", "GITHUB_REF_NAME=log-archive", "GITHUB_SHA="+commitSHA)

	clock := time.Unix(1_800_000_000, 0)
	f.d.now = func() time.Time { return clock }
	f.d.sleep = func(d time.Duration) { f.slept = append(f.slept, d); clock = clock.Add(d) }
	require.NoError(t, f.step("ci-prepare", "-mode", ciModeApply, "-project", "tabp", "-env", "log-archive", "-root", "identity",
		"-profile", retryProfile, "-base", f.base, "-header", f.header, "-state", f.state))
	require.NoError(t, f.step("ci-init", "-state", f.state))
	require.NoError(t, f.step("ci-plan", "-state", f.state))
	require.NoError(t, f.step("ci-policy", f.policyArgs()...))
	require.NoError(t, f.step("ci-bootstrap-close", "-state", f.state))
	_ = f.step("ci-apply", "-state", f.state, "-timeout", "5s")
	return f
}

func (f *retryFlow) policyArgs() []string {
	return []string{"-state", f.state, "-work", "tmp/ci-policy", "-policy", f.policy, "-decl", fileWith(f.t, "{}"), "-layer", fileWith(f.t, "{}"), "-namespace", "plan.p"}
}

// retry は、make の CI_APPLY と同じ順でやり直しの段を起動し、落ちた段の error をまとめて返します（make の `-`）。
func (f *retryFlow) retry() error {
	return errors.Join(
		f.step("ci-retry-arm", "-state", f.state),
		f.step("ci-retry-head", "-state", f.state),
		f.step("ci-plan", "-state", f.state, "-retry"),
		f.step("ci-policy", append(f.policyArgs(), "-retry")...),
		f.step("ci-bootstrap-close", "-state", f.state, "-retry"),
		f.step("ci-apply", "-state", f.state, "-timeout", "5s", "-retry"),
	)
}

func (f *retryFlow) finish() error {
	_ = f.step("ci-upload", "-state", f.state)
	return f.step("ci-finish", "-state", f.state)
}

func (f *retryFlow) loaded() ciState {
	f.t.Helper()
	s, err := loadCIState(f.state)
	require.NoError(f.t, err)
	return s
}

func Test_ciRetryArmStep(t *testing.T) {
	t.Parallel()

	t.Run("自分の inline policy の更新で許した付与だけが拒まれれば、7分待って plan し直し、残りの付与を apply して回復する", func(t *testing.T) {
		t.Parallel()
		f := newRetryFlow(t, nil)
		require.NoError(t, f.retry())
		assert.Equal(t, []time.Duration{retryWait}, f.slept)
		assert.Equal(t, 2, strings.Count(f.calls(), stepCIApply+" "))
		// 2回目の Policy は2回目の plan の JSON を、2回目の apply は2回目の plan のファイルを受け取る。
		assert.Equal(t, "tfplan-1\ntfplan-2\n", readKnob(t, f.k, "apply.plans"))
		inputs := strings.Split(strings.TrimSuffix(readKnob(t, f.k, "conftest.inputs"), "\n"), "\n")
		require.Len(t, inputs, 2)
		assert.Equal(t, retryFirstPlan(t), inputs[0])
		assert.Equal(t, retrySecondPlan(t, retryDoc(t, retryOldARN, retryNewARN), nil), inputs[1])
		s := f.loaded()
		assert.Equal(t, retryDone, s.Retry)
		assert.Contains(t, strings.Join(s.Diag, "\n"), "初回の apply の失敗から回復")
		require.NoError(t, f.finish())
		assert.NotContains(t, readKnob(t, filepath.Dir(f.output), "output"), "failure=")
		f.public()
	})

	t.Run("2回目の plan に初回に拒まれた付与の外の変更があれば、apply せず初回の apply の失敗で終わる", func(t *testing.T) {
		t.Parallel()
		extra := []any{
			retryRC(retryAttachAdr, attachmentType, []string{"create"}, nil, map[string]any{"role": retryRoleName, "policy_arn": retryNewARN}, nil),
			retryRC(retryModule+"aws_iam_policy.other", managedPolicyType, []string{"update"}, nil, nil, nil),
		}
		f := newRetryFlow(t, map[string]string{stepCIShow + ".2.out": retrySecondPlan(t, retryDoc(t, retryOldARN, retryNewARN), extra),
			stepCIPlanLock + ".2.out": planLog + `{"@level":"info","type":"change_summary","changes":{"add":1,"change":1,"import":0,"remove":0,"operation":"plan"}}` + "\n"})
		require.ErrorIs(t, f.retry(), errRetryRefused)
		assert.Equal(t, 1, strings.Count(f.calls(), stepCIApply+" "))
		assert.Equal(t, retryRefused, f.loaded().Retry)
		require.Error(t, f.finish())
		assert.Contains(t, readKnob(t, filepath.Dir(f.output), "output"), "failure="+stageApply)
	})

	t.Run("2回目の plan が、拒まれた付与を作成でなく置換にすれば、apply しない", func(t *testing.T) {
		t.Parallel()
		replace := []any{retryRC(retryAttachAdr, attachmentType, []string{"delete", "create"}, map[string]any{"role": retryRoleName, "policy_arn": retryNewARN},
			map[string]any{"role": retryRoleName, "policy_arn": retryNewARN}, nil)}
		f := newRetryFlow(t, map[string]string{stepCIShow + ".2.out": retrySecondPlan(t, retryDoc(t, retryOldARN, retryNewARN), replace),
			stepCIPlanLock + ".2.out": planLog + `{"@level":"info","type":"change_summary","changes":{"add":1,"change":0,"import":0,"remove":1,"operation":"plan"}}` + "\n"})
		require.NoError(t, f.step("ci-retry-arm", "-state", f.state))
		require.NoError(t, f.step("ci-retry-head", "-state", f.state))
		require.NoError(t, f.step("ci-plan", "-state", f.state, "-retry"))
		require.NoError(t, f.step("ci-policy", append(f.policyArgs(), "-retry")...))
		require.NoError(t, f.step("ci-bootstrap-close", "-state", f.state, "-retry"))
		require.ErrorIs(t, f.step("ci-apply", "-state", f.state, "-timeout", "5s", "-retry"), errRetryRefused)
		assert.Equal(t, 1, strings.Count(f.calls(), stepCIApply+" "))
		assert.Contains(t, strings.Join(f.loaded().Diag, "\n"), "2回目の plan の変更が初回に拒まれた付与の残りに限られません")
	})

	t.Run("2回目の plan が Policy を通らなければ、apply せず失敗の種類を apply に保つ", func(t *testing.T) {
		t.Parallel()
		f := newRetryFlow(t, map[string]string{stepCIConftest + ".2.out": `[{"namespace":"plan.p","failures":[{"msg":"[PLAN-X-01] x"}]}]`})
		require.Error(t, f.retry())
		assert.Equal(t, 1, strings.Count(f.calls(), stepCIApply+" "))
		assert.Equal(t, stageApply, f.loaded().Stage)
	})

	t.Run("待った後に起動した commit がブランチの先頭でなくなっていれば、plan し直さない", func(t *testing.T) {
		t.Parallel()
		f := newRetryFlow(t, map[string]string{stepRetryRemote + ".out": retryRemote(strings.Repeat("b", 40))})
		require.ErrorIs(t, f.retry(), errRetryRefused)
		assert.Equal(t, 1, strings.Count(f.calls(), stepCIPlanLock+" "))
		assert.Equal(t, stageApply, f.loaded().Stage)
	})

	t.Run("2回目の apply も落ちれば、やり直さずに失敗で終わる", func(t *testing.T) {
		t.Parallel()
		f := newRetryFlow(t, map[string]string{stepCIApply + ".2.out": retryStream(t), stepCIApply + ".2.rc": "1"})
		require.ErrorIs(t, f.retry(), errApplyFailed)
		assert.Equal(t, 2, strings.Count(f.calls(), stepCIApply+" "))
		assert.Contains(t, strings.Join(f.loaded().Diag, "\n"), "2回目の apply も失敗しました")
		require.Error(t, f.finish())
		assert.Contains(t, readKnob(t, filepath.Dir(f.output), "output"), "failure="+stageApply)
	})

	t.Run("拒否の理由が明示の Deny なら対象外で、待たない", func(t *testing.T) {
		t.Parallel()
		explicit := strings.Replace(retrySDKDeny, "because no identity-based policy allows the", "with an explicit deny in an identity-based policy:", 1)
		stream := strings.Join([]string{retryHook("apply_complete", retryInlineAdr), retryHook("apply_errored", retryAttachAdr), retryDiag(t, retryAttachAdr, explicit)}, "\n")
		f := newRetryFlow(t, map[string]string{stepCIApply + ".1.out": stream})
		require.NoError(t, f.retry())
		assert.Empty(t, f.slept)
		s := f.loaded()
		assert.Equal(t, retrySkipped, s.Retry)
		assert.Equal(t, stageApply, s.Stage)
	})

	t.Run("job の残りの時間が足りなければ対象外で、待たない", func(t *testing.T) {
		t.Parallel()
		f := newRetryFlow(t, nil)
		late := time.Unix(1_800_000_000, 0).Add(20 * time.Minute)
		f.d.now = func() time.Time { return late }
		require.NoError(t, f.retry())
		assert.Empty(t, f.slept)
		assert.Equal(t, retrySkipped, f.loaded().Retry)
	})

	t.Run("初回の apply が通っていれば、やり直しの対象ではない", func(t *testing.T) {
		t.Parallel()
		f := newRetryFlow(t, map[string]string{stepCIApply + ".1.rc": "0"})
		require.NoError(t, f.retry())
		assert.Empty(t, f.slept)
		assert.Equal(t, 1, strings.Count(f.calls(), stepCIApply+" "))
		assert.Empty(t, f.loaded().Retry)
	})

	t.Run("workload root は、やり直しの対象ではない", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		statePath := filepath.Join(dir, "s.json")
		require.NoError(t, ciState{Mode: ciModeApply, Root: "dev-workload", Dir: dir, Out: filepath.Join(dir, "out"), Stage: stageApply, Established: true}.save(statePath))
		got, err := ciRetryArmStep([]string{"-state", statePath}, testDeps(nil), &bytes.Buffer{})
		require.NoError(t, err)
		assert.Equal(t, "やり直しの対象ではありません", got)
	})

	t.Run("やり直しの印が無ければ、-retry の段は何もしない", func(t *testing.T) {
		t.Parallel()
		f := newRetryFlow(t, map[string]string{stepCIApply + ".1.rc": "0"})
		require.NoError(t, f.retry())
		assert.Equal(t, 1, strings.Count(f.calls(), stepCIPlanLock+" "))
		assert.Equal(t, 1, strings.Count(f.calls(), stepCIConftest+" "))
	})

	t.Run("やり直しを開いたまま段が止まれば、finish は初回の apply の失敗で落とす", func(t *testing.T) {
		t.Parallel()
		f := newRetryFlow(t, nil)
		require.NoError(t, f.step("ci-retry-arm", "-state", f.state))
		assert.Equal(t, retryWaited, f.loaded().Retry)
		require.Error(t, f.finish())
		assert.Contains(t, readKnob(t, filepath.Dir(f.output), "output"), "failure="+stageApply)
	})

	t.Run("やり直しの間は、-retry の無い plan・Policy・立ち上げを閉じる順序の段は何もしない", func(t *testing.T) {
		t.Parallel()
		f := newRetryFlow(t, nil)
		require.NoError(t, f.step("ci-retry-arm", "-state", f.state))
		require.NoError(t, f.step("ci-plan", "-state", f.state))
		require.NoError(t, f.step("ci-policy", f.policyArgs()...))
		require.NoError(t, f.step("ci-bootstrap-close", "-state", f.state))
		assert.Equal(t, 1, strings.Count(f.calls(), stepCIPlanLock+" "))
		assert.Equal(t, 1, strings.Count(f.calls(), stepCIConftest+" "))
		assert.Equal(t, []string{stagePrepare, stageInit}, f.loaded().Done)
	})

	t.Run("先頭の照合を通らないまま plan の段が呼ばれても、plan しない", func(t *testing.T) {
		t.Parallel()
		f := newRetryFlow(t, nil)
		require.NoError(t, f.step("ci-retry-arm", "-state", f.state))
		require.NoError(t, f.step("ci-plan", "-state", f.state, "-retry"))
		assert.Equal(t, 1, strings.Count(f.calls(), stepCIPlanLock+" "))
	})

	t.Run("やり直しの state に、-retry の無い apply は当てない", func(t *testing.T) {
		t.Parallel()
		f := newRetryFlow(t, nil)
		require.NoError(t, f.step("ci-retry-arm", "-state", f.state))
		require.NoError(t, f.step("ci-retry-head", "-state", f.state))
		require.NoError(t, f.step("ci-plan", "-state", f.state, "-retry"))
		require.NoError(t, f.step("ci-policy", append(f.policyArgs(), "-retry")...))
		require.NoError(t, f.step("ci-bootstrap-close", "-state", f.state, "-retry"))
		require.ErrorIs(t, f.step("ci-apply", "-state", f.state, "-timeout", "5s"), errRetryRefused)
		assert.Equal(t, 1, strings.Count(f.calls(), stepCIApply+" "))
	})

	t.Run("やり直しの途中で upload も落ちれば、failure は初回の apply のまま", func(t *testing.T) {
		t.Parallel()
		f := newRetryFlow(t, map[string]string{stepCIPutObject + ".rc": "1"})
		require.NoError(t, f.step("ci-retry-arm", "-state", f.state))
		require.ErrorIs(t, f.step("ci-upload", "-state", f.state), errCIUpload)
		err := f.step("ci-finish", "-state", f.state)
		require.ErrorIs(t, err, errCIUnfinish)
		assert.Equal(t, 1, exitCode(err), "判定に届いた失敗として終わる")
		assert.Equal(t, "failure="+stageApply+"\n", readKnob(t, filepath.Dir(f.output), "output"))
	})

	t.Run("回復した job summary に、初回の拒否と2回目の結果が並ぶ", func(t *testing.T) {
		t.Parallel()
		f := newRetryFlow(t, nil)
		require.NoError(t, f.retry())
		diag := strings.Join(f.loaded().Diag, "\n")
		assert.Contains(t, diag, "reason=implicit:identity-based")
		assert.Contains(t, diag, "2回目の plan のもの")
		assert.Contains(t, diag, "初回の apply の失敗から回復")
	})

	t.Run("-state が無ければ errUsage", func(t *testing.T) {
		t.Parallel()
		_, err := ciRetryArmStep(nil, testDeps(nil), &bytes.Buffer{})
		require.ErrorIs(t, err, errUsage)
	})
}

func Test_ciRetryHeadStep(t *testing.T) {
	t.Parallel()

	t.Run("印が無ければ git を起動しない", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		statePath := filepath.Join(dir, "s.json")
		require.NoError(t, ciState{Mode: ciModeApply, Root: "dev-identity", Dir: dir, Out: filepath.Join(dir, "out")}.save(statePath))
		tool, k := fakeFlow(t, nil)
		d := testDeps(nil)
		d.tool = tool
		got, err := ciRetryHeadStep([]string{"-state", statePath}, d)
		require.NoError(t, err)
		assert.Equal(t, "やり直しの対象ではありません", got)
		assert.Empty(t, readKnob(t, k, "calls.log"))
	})

	t.Run("先頭の照合を通れば、やり直しの段を開く印を残す", func(t *testing.T) {
		t.Parallel()
		f := newRetryFlow(t, nil)
		require.NoError(t, f.step("ci-retry-arm", "-state", f.state))
		require.NoError(t, f.step("ci-retry-head", "-state", f.state))
		assert.Equal(t, retryArmed, f.loaded().Retry)
	})

	t.Run("先頭が動いていれば、印を外して初回の apply の失敗にする", func(t *testing.T) {
		t.Parallel()
		f := newRetryFlow(t, nil)
		require.NoError(t, os.WriteFile(filepath.Join(f.k, stepRetryRemote+".out"), []byte(retryRemote(strings.Repeat("b", 40))), 0o600))
		require.NoError(t, f.step("ci-retry-arm", "-state", f.state))
		require.ErrorIs(t, f.step("ci-retry-head", "-state", f.state), errRetryRefused)
		s := f.loaded()
		assert.Equal(t, retryRefused, s.Retry)
		assert.Equal(t, stageApply, s.Stage)
		assert.True(t, s.Established)
	})
}

func Test_retryErroredIndex(t *testing.T) {
	t.Parallel()
	ev := applyEvents{Errored: []indexedAddress{{Address: "a", Index: 3}}}
	assert.Equal(t, 3, retryErroredIndex(ev, "a"))
	assert.Equal(t, -1, retryErroredIndex(ev, "b"))
}

func Test_ciState_retryInProgress(t *testing.T) {
	t.Parallel()
	assert.True(t, ciState{Retry: retryWaited}.retryInProgress())
	assert.True(t, ciState{Retry: retryArmed}.retryInProgress())
	for _, r := range []string{"", retrySkipped, retryRefused, retryFailed, retryDone} {
		assert.False(t, ciState{Retry: r}.retryInProgress(), r)
	}
}

func Test_retryLeft(t *testing.T) {
	t.Parallel()
	s := ciState{Started: 1_000}
	assert.Empty(t, retryLeft(s, func() time.Time { return time.Unix(1_000, 0) }, retryStepMinimum))
	t.Run("ちょうど足りれば始める", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, retryLeft(s, func() time.Time { return retryDeadline(s).Add(-retryStepMinimum) }, retryStepMinimum))
	})
	t.Run("1ナノ秒足りなければ理由を返す", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, "job の残りの時間が足りません", retryLeft(s, func() time.Time { return retryDeadline(s).Add(-retryStepMinimum + time.Nanosecond) }, retryStepMinimum))
	})
	assert.NotEmpty(t, retryLeft(s, func() time.Time { return retryDeadline(s).Add(-time.Minute) }, retryStepMinimum))
	assert.NotEmpty(t, retryLeft(s, nil, retryStepMinimum))
}

func Test_ciState_refuseRetry(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	statePath := filepath.Join(dir, "s.json")
	s := ciState{Mode: ciModeApply, Dir: dir, Out: filepath.Join(dir, "out"), Stage: stagePlan, Retry: retryArmed}
	err := s.refuseRetry(statePath, "理由", errPlanFailed)
	require.ErrorIs(t, err, errRetryRefused)
	require.ErrorIs(t, err, errPlanFailed)
	after, lerr := loadCIState(statePath)
	require.NoError(t, lerr)
	assert.Equal(t, stageApply, after.Stage)
	assert.Equal(t, retryRefused, after.Retry)
	assert.True(t, after.Established)
	assert.Contains(t, after.Diag[len(after.Diag)-1], "理由")
}

func Test_ciState_firstJSON(t *testing.T) {
	t.Parallel()
	assert.Equal(t, "/x/plan.json.first", ciState{JSON: "/x/plan.json"}.firstJSON())
}

func Test_retryApplyGate(t *testing.T) {
	t.Parallel()
	setup := func(t *testing.T, second string) ciState {
		t.Helper()
		dir := t.TempDir()
		s := ciState{JSON: filepath.Join(dir, "plan.json"), Started: 1_000,
			RetryTargets: []retryTarget{{Address: retryAttachAdr, Role: retryRoleName, PolicyARN: retryNewARN, PolicyRef: retryPolicyAdr}}}
		require.NoError(t, os.WriteFile(s.firstJSON(), []byte(retryFirstPlan(t)), 0o600))
		require.NoError(t, os.WriteFile(s.JSON, []byte(second), 0o600))
		return s
	}
	good := func(t *testing.T) string { return retrySecondPlan(t, retryDoc(t, retryOldARN, retryNewARN), nil) }

	t.Run("部分集合を通れば、job の残りと与えた打ち切りの短い方を返す", func(t *testing.T) {
		t.Parallel()
		s := setup(t, good(t))
		got, reason := retryApplyGate(s, func() time.Time { return time.Unix(1_000, 0).Add(10 * time.Minute) }, 20*time.Minute)
		require.Empty(t, reason)
		assert.Equal(t, applyJobTimeout-retrySetupAllowance-retryFinishReserve-10*time.Minute, got)
	})

	t.Run("job の残りが1分に満たなければ理由を返す", func(t *testing.T) {
		t.Parallel()
		s := setup(t, good(t))
		_, reason := retryApplyGate(s, func() time.Time { return time.Unix(1_000, 0).Add(applyJobTimeout) }, time.Minute)
		assert.NotEmpty(t, reason)
	})

	t.Run("部分集合を外れれば理由を返す", func(t *testing.T) {
		t.Parallel()
		s := setup(t, retrySecondPlan(t, retryDoc(t, retryOldARN), nil))
		_, reason := retryApplyGate(s, func() time.Time { return time.Unix(1_000, 0) }, time.Minute)
		assert.NotEmpty(t, reason)
	})

	t.Run("初回の plan が残っていなければ理由を返す", func(t *testing.T) {
		t.Parallel()
		s := setup(t, good(t))
		require.NoError(t, os.Remove(s.firstJSON()))
		_, reason := retryApplyGate(s, func() time.Time { return time.Unix(1_000, 0) }, time.Minute)
		assert.NotEmpty(t, reason)
	})
}

func retryState() ciState {
	return ciState{Mode: ciModeApply, Root: "log-archive-identity", Profile: retryProfile, Stage: stageApply, Established: true}
}

func Test_retryEligible(t *testing.T) {
	t.Parallel()
	first := []byte(retryFirstPlan(t))

	t.Run("付与の拒否が inline policy の更新の後にだけあれば、付与先の role と、参照から決めた管理 policy を返す", func(t *testing.T) {
		t.Parallel()
		got, reason := retryEligible(retryState(), first, []byte(retryStream(t)))
		require.Empty(t, reason)
		assert.Equal(t, []retryTarget{{Address: retryAttachAdr, Role: retryRoleName, PolicyARN: retryNewARN, PolicyRef: retryPolicyAdr}}, got)
	})

	t.Run("after_unknown 全体が true の変更が初回の plan に混じっても読む", func(t *testing.T) {
		t.Parallel()
		var plan map[string]any
		require.NoError(t, json.Unmarshal(first, &plan))
		plan["resource_changes"] = append(plan["resource_changes"].([]any), map[string]any{"address": "data.aws_iam_policy_document.x", "mode": "data",
			"type": "aws_iam_policy_document", "change": map[string]any{"actions": []string{"read"}, "before": nil, "after": nil, "after_unknown": true}})
		got, reason := retryEligible(retryState(), []byte(retryJSON(t, plan)), []byte(retryStream(t)))
		require.Empty(t, reason)
		assert.Len(t, got, 1)
	})

	good := retryStream(t)
	lines := strings.Split(strings.TrimSuffix(good, "\n"), "\n")
	// lines: 0 inline start, 1 inline complete, 2 policy complete, 3 attach start, 4 attach errored, 5 deny
	join := func(idx ...int) string {
		var out []string
		for _, i := range idx {
			out = append(out, lines[i])
		}
		return strings.Join(out, "\n") + "\n"
	}
	order := "拒否の対象か順を確かめられません"
	for name, c := range map[string]struct{ stream, want string }{
		"拒否の理由が明示の Deny なら対象外": {strings.Replace(good, "because no identity-based policy allows the", "with an explicit deny in an identity-based policy:", 1),
			"付与の identity-based の拒否でない error があります"},
		"付ける管理 policy の作成の記録が無ければ対象外":         {join(0, 1, 3, 4, 5), "付ける管理 policy の作成が終わっていません"},
		"付ける管理 policy の作成の記録に ARN が無ければ対象外":   {join(0, 1, 3, 4, 5) + retryHook("apply_complete", retryPolicyAdr) + "\n", "付ける管理 policy の作成が終わっていません"},
		"診断に数えない error の行があれば対象外":             {good + `{"@level":"error","type":"log"}` + "\n", "初回の apply の error を全部は読めません"},
		"error でない読めない行があれば対象外":               {good + `{"broken` + "\n", "初回の apply の error を全部は読めません"},
		"error が無ければ対象外":                      {join(0, 1, 2), "初回の apply の error を全部は読めません"},
		"付与の拒否でない error が混じれば対象外":             {good + retryHook("apply_errored", retryModule+"aws_iam_policy.x") + "\n" + retryDiag(t, retryModule+"aws_iam_policy.x", "boom") + "\n", "付与の identity-based の拒否でない error があります"},
		"inline policy の更新が終わっていなければ対象外":      {join(0, 2, 3, 4, 5), "自分の inline policy の更新が終わっていません"},
		"拒否と失敗した resource の数が合わなければ対象外":       {join(0, 1, 2, 3, 5), "拒否と失敗した resource の数が合いません"},
		"付与の開始が inline policy の更新の完了より前なら対象外": {join(0, 3, 1, 2, 4, 5), order},
		"拒否の診断が付与の開始より前なら対象外":                 {join(0, 1, 2, 5, 3, 4), order},
		"付与の失敗が付与の開始より前なら対象外":                 {join(0, 1, 2, 4, 3, 5), order},
		"拒否の診断が inline policy の更新の完了より前なら対象外": {join(0, 5, 1, 2, 3, 4), order},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got, reason := retryEligible(retryState(), first, []byte(c.stream))
			assert.Equal(t, c.want, reason)
			assert.Nil(t, got)
		})
	}

	t.Run("更新した inline policy が apply を行う role のものでなければ対象外", func(t *testing.T) {
		t.Parallel()
		s := retryState()
		s.Profile = "tabp-log-archive-ci-apply"
		_, reason := retryEligible(s, first, []byte(retryStream(t)))
		assert.NotEmpty(t, reason)
	})

	t.Run("初回の失敗が判定に届いていなければ対象外", func(t *testing.T) {
		t.Parallel()
		s := retryState()
		s.Established = false
		_, reason := retryEligible(s, first, []byte(retryStream(t)))
		assert.NotEmpty(t, reason)
	})

	t.Run("初回の plan を読めなければ対象外", func(t *testing.T) {
		t.Parallel()
		_, reason := retryEligible(retryState(), []byte("{"), []byte(retryStream(t)))
		assert.NotEmpty(t, reason)
	})
}

func Test_retryDenyMatches(t *testing.T) {
	t.Parallel()
	ok := map[string]string{"kind": "iam-deny", "service": "IAM", "operation": "AttachRolePolicy", "code": "AccessDenied",
		"action": "iam:AttachRolePolicy", "reason": "implicit:identity-based"}

	t.Run("付与の identity-based の Allow の欠けだけを受ける", func(t *testing.T) {
		t.Parallel()
		assert.True(t, retryDenyMatches(ok))
	})

	for name, change := range map[string][2]string{
		"permissions boundary の拒否は受けない": {"reason", "implicit:permissions-boundary"},
		"明示の Deny は受けない":                {"reason", "explicit:identity-based"},
		"ほかの operation は受けない":           {"operation", "PutRolePolicy"},
		"AccessDenied でない code は受けない":   {"code", "NoSuchEntity"},
		"理由が欠ければ受けない":                   {"reason", ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			fields := map[string]string{}
			for k, v := range ok {
				fields[k] = v
			}
			fields[change[0]] = change[1]
			assert.False(t, retryDenyMatches(fields))
		})
	}
}

func Test_retryInline(t *testing.T) {
	t.Parallel()

	t.Run("module の中の apply_identity の inline policy の更新を1つに決める", func(t *testing.T) {
		t.Parallel()
		var p retryPlan
		require.NoError(t, json.Unmarshal([]byte(retryFirstPlan(t)), &p))
		got, reason := retryInline(p)
		require.Empty(t, reason)
		assert.Equal(t, retryInlineAdr, got.Address)
	})

	t.Run("inline policy が変わらなければ対象外", func(t *testing.T) {
		t.Parallel()
		p := retryPlan{ResourceChanges: []retryChange{{Address: retryInlineAdr, Mode: "managed", Type: inlinePolicyType}}}
		p.ResourceChanges[0].Change.Actions = []string{"no-op"}
		_, reason := retryInline(p)
		assert.NotEmpty(t, reason)
	})

	t.Run("inline policy が無ければ対象外", func(t *testing.T) {
		t.Parallel()
		_, reason := retryInline(retryPlan{})
		assert.NotEmpty(t, reason)
	})
}

func Test_isInlineAddress(t *testing.T) {
	t.Parallel()
	assert.True(t, isInlineAddress(retryInlineAdr))
	assert.True(t, isInlineAddress("aws_iam_role_policy.apply_identity"))
	assert.False(t, isInlineAddress(retryModule+`aws_iam_role_policy.this["apply"]`))
	assert.False(t, isInlineAddress(retryModule+"aws_iam_role_policy.xapply_identity"))
}

func Test_retryTargetOf(t *testing.T) {
	t.Parallel()
	var p retryPlan
	require.NoError(t, json.Unmarshal([]byte(retryFirstPlan(t)), &p))

	t.Run("policy_arn が初回の plan で決まらなければ、参照した管理 policy の instance を残す", func(t *testing.T) {
		t.Parallel()
		got, reason := retryTargetOf(p, retryAttachAdr)
		require.Empty(t, reason)
		assert.Equal(t, retryTarget{Address: retryAttachAdr, Role: retryRoleName, PolicyRef: retryPolicyAdr}, got)
	})

	t.Run("policy_arn が決まっていれば、その値を残す", func(t *testing.T) {
		t.Parallel()
		q := retryPlan{ResourceChanges: []retryChange{{Address: "a", Mode: "managed", Type: attachmentType}}}
		q.ResourceChanges[0].Change.Actions = []string{"create"}
		q.ResourceChanges[0].Change.After = map[string]any{"role": "r", "policy_arn": retryNewARN}
		got, reason := retryTargetOf(q, "a")
		require.Empty(t, reason)
		assert.Equal(t, retryTarget{Address: "a", Role: "r", PolicyARN: retryNewARN}, got)
	})

	t.Run("付与の作成でなければ対象外", func(t *testing.T) {
		t.Parallel()
		_, reason := retryTargetOf(p, retryPolicyAdr)
		assert.NotEmpty(t, reason)
	})

	t.Run("import の付与は対象外", func(t *testing.T) {
		t.Parallel()
		q := retryPlan{ResourceChanges: []retryChange{{Address: "a", Mode: "managed", Type: attachmentType}}}
		q.ResourceChanges[0].Change.Actions = []string{"create"}
		q.ResourceChanges[0].Change.After = map[string]any{"role": "r", "policy_arn": retryNewARN}
		q.ResourceChanges[0].Change.Importing = json.RawMessage(`{"id":"x"}`)
		_, reason := retryTargetOf(q, "a")
		assert.NotEmpty(t, reason)
	})

	t.Run("plan に無い address は対象外", func(t *testing.T) {
		t.Parallel()
		_, reason := retryTargetOf(p, "x")
		assert.NotEmpty(t, reason)
	})
}

func Test_rawNull(t *testing.T) {
	t.Parallel()
	assert.True(t, rawNull(nil))
	assert.True(t, rawNull(json.RawMessage(" null ")))
	assert.False(t, rawNull(json.RawMessage(`{}`)))
}

func Test_retryPolicyRef(t *testing.T) {
	t.Parallel()
	var p retryPlan
	require.NoError(t, json.Unmarshal([]byte(retryFirstPlan(t)), &p))

	t.Run("index の付いた参照を、付与と同じ module の instance の address にする", func(t *testing.T) {
		t.Parallel()
		got, ok := retryPolicyRef(p, retryAttachAdr)
		require.True(t, ok)
		assert.Equal(t, retryPolicyAdr, got)
	})

	t.Run("構成に無い module の付与は決められない", func(t *testing.T) {
		t.Parallel()
		_, ok := retryPolicyRef(p, "module.x.aws_iam_role_policy_attachment.audit_evidence_read[0]")
		assert.False(t, ok)
	})

	for name, expr := range map[string]string{
		"policy_arn の式が配列なら決められない":                    `"policy_arn":[{"references":["aws_iam_policy.a"]}]`,
		"policy_arn の参照に読めない要素が混じれば、読めた参照があっても決められない": `"policy_arn":{"references":["aws_iam_policy.a.arn",123]}`,
		"policy_arn の式が null なら、別の引数の参照があっても決められない":   `"policy_arn":null,"role":{"references":["aws_iam_policy.a"]}`,
		"policy_arn の式が無ければ、別の引数の参照があっても決められない":       `"role":{"references":["aws_iam_policy.a"]}`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var q retryPlan
			require.NoError(t, json.Unmarshal([]byte(`{"configuration":{"root_module":{"resources":[{"address":"aws_iam_role_policy_attachment.r",`+
				`"expressions":{`+expr+`}}]}}}`), &q))
			got, ok := retryPolicyRef(q, "aws_iam_role_policy_attachment.r")
			assert.False(t, ok)
			assert.Empty(t, got)
		})
	}

	t.Run("each.key で引く参照は instance を1つに決められない", func(t *testing.T) {
		t.Parallel()
		var q retryPlan
		require.NoError(t, json.Unmarshal([]byte(`{"configuration":{"root_module":{"resources":[{"address":"aws_iam_role_policy_attachment.r",`+
			`"expressions":{"policy_arn":{"references":["aws_iam_policy.a","aws_iam_policy.b","each.key"]}}}]}}}`), &q))
		_, ok := retryPolicyRef(q, `aws_iam_role_policy_attachment.r["k"]`)
		assert.False(t, ok)
	})

	for _, extra := range []string{"each.value", "count.index", "var.x", "local.y"} {
		t.Run("1つの管理 policy の参照に "+extra+" が混じれば決められない", func(t *testing.T) {
			t.Parallel()
			var q retryPlan
			require.NoError(t, json.Unmarshal([]byte(`{"configuration":{"root_module":{"resources":[{"address":"aws_iam_role_policy_attachment.r",`+
				`"expressions":{"policy_arn":{"references":["aws_iam_policy.a","`+extra+`"]}}}]}}}`), &q))
			_, ok := retryPolicyRef(q, "aws_iam_role_policy_attachment.r")
			assert.False(t, ok)
		})
	}

	t.Run("同じ resource の別の index を参照していれば決められない", func(t *testing.T) {
		t.Parallel()
		var q retryPlan
		require.NoError(t, json.Unmarshal([]byte(`{"configuration":{"root_module":{"resources":[{"address":"aws_iam_role_policy_attachment.r",`+
			`"expressions":{"policy_arn":{"references":["aws_iam_policy.a[0].arn","aws_iam_policy.a[1].arn","aws_iam_policy.a"]}}}]}}}`), &q))
		_, ok := retryPolicyRef(q, "aws_iam_role_policy_attachment.r")
		assert.False(t, ok)
	})

	t.Run("別の管理 policy の resource を参照していれば決められない", func(t *testing.T) {
		t.Parallel()
		var q retryPlan
		require.NoError(t, json.Unmarshal([]byte(`{"configuration":{"root_module":{"resources":[{"address":"aws_iam_role_policy_attachment.r",`+
			`"expressions":{"policy_arn":{"references":["aws_iam_policy.a[0].arn","aws_iam_policy.a","aws_iam_policy.b"]}}}]}}}`), &q))
		_, ok := retryPolicyRef(q, "aws_iam_role_policy_attachment.r[0]")
		assert.False(t, ok)
	})

	t.Run("index の無い参照が1つなら、その resource の address にする", func(t *testing.T) {
		t.Parallel()
		var q retryPlan
		require.NoError(t, json.Unmarshal([]byte(`{"configuration":{"root_module":{"resources":[{"address":"aws_iam_role_policy_attachment.m",`+
			`"expressions":{"policy_arn":{"references":["aws_iam_policy.manage.arn","aws_iam_policy.manage"]}}}]}}}`), &q))
		got, ok := retryPolicyRef(q, "aws_iam_role_policy_attachment.m")
		require.True(t, ok)
		assert.Equal(t, "aws_iam_policy.manage", got)
	})
}

func Test_splitAddress(t *testing.T) {
	t.Parallel()
	mods, res := splitAddress(`module.a["x.y"].module.b.aws_iam_role.this["apply"]`)
	assert.Equal(t, []string{`module.a["x.y"]`, "module.b"}, mods)
	assert.Equal(t, `aws_iam_role.this["apply"]`, res)
	mods, res = splitAddress("aws_iam_role.r")
	assert.Empty(t, mods)
	assert.Equal(t, "aws_iam_role.r", res)
}

func Test_addressSegmentEnd(t *testing.T) {
	t.Parallel()
	assert.Equal(t, 8, addressSegmentEnd(`a["x.y"].b`))
	assert.Equal(t, 1, addressSegmentEnd("a"))
	assert.Equal(t, -1, addressSegmentEnd(`a["x`))
}

func Test_stripKey(t *testing.T) {
	t.Parallel()
	assert.Equal(t, "a", stripKey(`module.a["k"]`))
	assert.Equal(t, "aws_iam_policy.p", stripKey("aws_iam_policy.p[0]"))
	assert.Equal(t, "b", stripKey("b"))
}

func Test_parseApplyEvents(t *testing.T) {
	t.Parallel()
	ev := parseApplyEvents([]byte(retryStream(t) + "not json\n"))
	assert.Equal(t, map[string]int{retryInlineAdr: 1, retryAttachAdr: 4}, ev.Started)
	assert.Equal(t, map[string]int{retryInlineAdr: 2, retryPolicyAdr: 3}, ev.Completed)
	assert.Equal(t, retryNewARN, ev.CompletedID[retryPolicyAdr])

	replaced := parseApplyEvents([]byte(strings.Join([]string{
		`{"@level":"info","type":"apply_complete","hook":{"resource":{"addr":"p"},"action":"delete","id_value":"arn:old"}}`,
		`{"@level":"info","type":"apply_complete","hook":{"resource":{"addr":"p"},"action":"create","id_value":"arn:new"}}`,
	}, "\n")))
	assert.Equal(t, "arn:new", replaced.CompletedID["p"], "置換では create の側の id を取る")
	twice := parseApplyEvents([]byte(strings.Repeat(`{"@level":"info","type":"apply_complete","hook":{"resource":{"addr":"p"},"action":"create","id_value":"arn:x"}}`+"\n", 2)))
	assert.Empty(t, twice.CompletedID["p"], "同じ address の create が2つあれば決めない")
	assert.Equal(t, []indexedAddress{{Address: retryAttachAdr, Index: 5}}, ev.Errored)
	require.Len(t, ev.Denies, 1)
	assert.Equal(t, retryAttachAdr, ev.Denies[0].Address)
	assert.Equal(t, "implicit:identity-based", ev.Denies[0].Fields["reason"])
	assert.Equal(t, 6, ev.Denies[0].Index)
	assert.Equal(t, 1, ev.ErrorLines)
	assert.Equal(t, 1, ev.Unparsed)
}

func Test_unixNow(t *testing.T) {
	t.Parallel()
	assert.Zero(t, unixNow(deps{}))
	assert.Equal(t, int64(7), unixNow(deps{now: func() time.Time { return time.Unix(7, 0) }}))
}

func Test_retryBudget(t *testing.T) {
	t.Parallel()
	start := time.Unix(1_000, 0)
	s := ciState{Started: start.Unix(), ApplyEnded: start.Add(2 * time.Minute).Unix()}

	t.Run("待ってからやり直す時間が残っていれば空", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, retryBudget(s, start.Add(2*time.Minute)))
	})

	t.Run("待った後の時間が足りなければ理由を返す", func(t *testing.T) {
		t.Parallel()
		late := ciState{Started: start.Unix(), ApplyEnded: start.Add(11 * time.Minute).Unix()}
		assert.NotEmpty(t, retryBudget(late, start.Add(11*time.Minute)))
	})

	t.Run("時刻の記録のどちらかが無ければ理由を返す", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, "時刻の記録がありません", retryBudget(ciState{ApplyEnded: s.ApplyEnded}, start))
		assert.Equal(t, "時刻の記録がありません", retryBudget(ciState{Started: s.Started}, start))
	})

	t.Run("待った後にちょうど足りれば空、1秒足りなければ理由を返す", func(t *testing.T) {
		t.Parallel()
		ended := retryDeadline(s).Add(-retryMinimum - retryWait)
		assert.Empty(t, retryBudget(ciState{Started: s.Started, ApplyEnded: ended.Unix()}, ended))
		assert.NotEmpty(t, retryBudget(ciState{Started: s.Started, ApplyEnded: ended.Unix() + 1}, ended))
	})

	t.Run("待ちを過ぎた時刻では、いまから残りがちょうど足りれば空、1秒足りなければ理由を返す", func(t *testing.T) {
		t.Parallel()
		now := retryDeadline(s).Add(-retryMinimum)
		assert.Empty(t, retryBudget(s, now))
		assert.Equal(t, "job の残りの時間が足りません", retryBudget(s, now.Add(time.Second)))
	})
}

func Test_retryDeadline(t *testing.T) {
	t.Parallel()
	got := retryDeadline(ciState{Started: 1_000})
	assert.Equal(t, time.Unix(1_000, 0).Add(applyJobTimeout-retrySetupAllowance-retryFinishReserve), got)
	assert.Less(t, retryWait+retryMinimum, applyJobTimeout-retrySetupAllowance-retryFinishReserve)
}

func retryHeadDeps(t *testing.T, environ []string, head, remote string) (ciState, deps) {
	t.Helper()
	tool, _ := fakeFlow(t, map[string]string{stepRetryHead + ".out": head + "\n", stepRetryRemote + ".out": remote, stepRetryRemote + ".stderr": "remote: secret-ish text\n"})
	out := fileWith(t, "")
	return ciState{Out: out}, deps{environ: append([]string{"PATH=" + os.Getenv("PATH")}, environ...), readFile: os.ReadFile, tool: tool, root: t.TempDir()}
}

func Test_retryHeadCurrent(t *testing.T) {
	t.Parallel()
	push := []string{"GITHUB_EVENT_NAME=push", "GITHUB_REF_NAME=log-archive", "GITHUB_SHA=" + commitSHA}

	t.Run("push の契機で、checkout の commit が起動した commit で、ブランチの先頭なら空", func(t *testing.T) {
		t.Parallel()
		s, d := retryHeadDeps(t, push, commitSHA, retryRemote(commitSHA))
		assert.Empty(t, retryHeadCurrent(s, d))
	})

	t.Run("Pull Request の契機は、merge の commit ではなく event の head の commit と head のブランチを比べる", func(t *testing.T) {
		t.Parallel()
		event := fileWith(t, `{"pull_request":{"head":{"sha":"`+commitSHA+`"}}}`)
		pr := []string{"GITHUB_EVENT_NAME=pull_request", "GITHUB_HEAD_REF=log-archive", "GITHUB_REF_NAME=12/merge",
			"GITHUB_SHA=" + strings.Repeat("e", 40), "GITHUB_EVENT_PATH=" + event}
		s, d := retryHeadDeps(t, pr, commitSHA, retryRemote(commitSHA))
		assert.Empty(t, retryHeadCurrent(s, d))
		s, d = retryHeadDeps(t, pr, commitSHA, retryRemote(strings.Repeat("b", 40)))
		assert.NotEmpty(t, retryHeadCurrent(s, d))
	})

	t.Run("Pull Request の event を読めなければ理由を返す", func(t *testing.T) {
		t.Parallel()
		pr := []string{"GITHUB_EVENT_NAME=pull_request", "GITHUB_HEAD_REF=log-archive", "GITHUB_EVENT_PATH=/nonexistent"}
		s, d := retryHeadDeps(t, pr, commitSHA, retryRemote(commitSHA))
		assert.NotEmpty(t, retryHeadCurrent(s, d))
	})

	for name, c := range map[string]struct{ step, want string }{
		"rev-parse が落ちれば、stdout が正しくても理由を返し、ls-remote を起動しない": {stepRetryHead, "checkout した commit が起動した commit と違います"},
		"ls-remote が落ちれば、stdout が正しくても理由を返す":                  {stepRetryRemote, "ブランチの先頭を読めません"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s, d := retryHeadDeps(t, push, commitSHA, retryRemote(commitSHA))
			tool, k := fakeFlow(t, map[string]string{stepRetryHead + ".out": commitSHA + "\n", stepRetryRemote + ".out": retryRemote(commitSHA), c.step + ".rc": "1"})
			d.tool = tool
			assert.Equal(t, c.want, retryHeadCurrent(s, d))
			if c.step == stepRetryHead {
				assert.NotContains(t, readKnob(t, k, "calls.log"), stepRetryRemote)
			}
		})
	}

	for name, c := range map[string]struct {
		environ      []string
		head, remote string
	}{
		"ブランチの先頭が動いていれば理由を返す":         {push, commitSHA, retryRemote(strings.Repeat("b", 40))},
		"checkout の commit が違えば理由を返す": {push, strings.Repeat("c", 40), retryRemote(commitSHA)},
		"ブランチが無ければ理由を返す":              {push, commitSHA, commitSHA + "\trefs/heads/main\n"},
		"起動した commit が分からなければ理由を返す":   {nil, commitSHA, retryRemote(commitSHA)},
		"対象のブランチの行が2つあれば理由を返す":        {push, commitSHA, retryRemote(commitSHA) + commitSHA + "\trefs/heads/log-archive\n"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s, d := retryHeadDeps(t, c.environ, c.head, c.remote)
			assert.NotEmpty(t, retryHeadCurrent(s, d))
		})
	}
}

func Test_retryGitStep(t *testing.T) {
	t.Parallel()

	t.Run("stdout を返し、stderr は公開のログに出さず全文に足す", func(t *testing.T) {
		t.Parallel()
		s, d := retryHeadDeps(t, nil, commitSHA, retryRemote(commitSHA))
		var stderr bytes.Buffer
		d.stderr = &stderr
		got, err := retryGitStep(s, d, d.environ, stepRetryRemote)
		require.NoError(t, err)
		assert.Equal(t, retryRemote(commitSHA), got)
		assert.Empty(t, stderr.String())
		body, rerr := os.ReadFile(s.Out)
		require.NoError(t, rerr)
		assert.Contains(t, string(body), "secret-ish text")
	})

	t.Run("0 以外で終われば error", func(t *testing.T) {
		t.Parallel()
		tool, _ := fakeFlow(t, map[string]string{stepRetryRemote + ".rc": "128"})
		_, err := retryGitStep(ciState{Out: fileWith(t, "")}, deps{environ: []string{"PATH=" + os.Getenv("PATH")}, tool: tool, root: t.TempDir()}, nil, stepRetryRemote)
		require.Error(t, err)
	})
}

func Test_retryPlanCheck(t *testing.T) {
	t.Parallel()
	first := []byte(retryFirstPlan(t))
	target := func() []retryTarget {
		return []retryTarget{{Address: retryAttachAdr, Role: retryRoleName, PolicyARN: retryNewARN, PolicyRef: retryPolicyAdr}}
	}
	newDoc := retryDoc(t, retryOldARN, retryNewARN)

	t.Run("残りが初回に拒まれた付与だけで、inline policy がその付与への Allow を足していれば空", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, retryPlanCheck(first, []byte(retrySecondPlan(t, newDoc, nil)), target()))
	})

	t.Run("変更が無くなっていても空", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, retryPlanCheck(first, []byte(retrySecondPlan(t, newDoc, []any{})), target()))
	})

	attach := func(role, arn string) any {
		return retryRC(retryAttachAdr, attachmentType, []string{"create"}, nil, map[string]any{"role": role, "policy_arn": arn}, nil)
	}
	cases := map[string]string{
		"付ける policy が違えば理由を返す":            retrySecondPlan(t, newDoc, []any{attach(retryRoleName, retryOldARN)}),
		"付与先の role が違えば理由を返す":             retrySecondPlan(t, newDoc, []any{attach("other", retryNewARN)}),
		"拒まれていない付与があれば理由を返す":              retrySecondPlan(t, newDoc, []any{retryRC(retryModule+"aws_iam_role_policy_attachment.x", attachmentType, []string{"create"}, nil, nil, nil)}),
		"更新があれば理由を返す":                     retrySecondPlan(t, newDoc, []any{retryRC(retryInlineAdr, inlinePolicyType, []string{"update"}, nil, nil, nil)}),
		"inline policy が付与を許していなければ理由を返す": retrySecondPlan(t, retryDoc(t, retryOldARN), nil),
	}
	for name, second := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.NotEmpty(t, retryPlanCheck(first, []byte(second), target()))
		})
	}

	t.Run("no-op の import か移動があれば理由を返す", func(t *testing.T) {
		t.Parallel()
		moved := retryRC(retryModule+"aws_iam_policy.moved", managedPolicyType, []string{"no-op"}, nil, nil, nil)
		moved["previous_address"] = retryModule + "aws_iam_policy.old"
		imported := retryRC(retryModule+"aws_iam_policy.imported", managedPolicyType, []string{"no-op"}, nil, nil, nil)
		imported["change"].(map[string]any)["importing"] = map[string]any{"id": "x"}
		for _, rc := range []any{moved, imported} {
			assert.NotEmpty(t, retryPlanCheck(first, []byte(retrySecondPlan(t, newDoc, []any{rc, attach(retryRoleName, retryNewARN)})), target()))
		}
	})

	t.Run("provider の action を起動する plan は理由を返す", func(t *testing.T) {
		t.Parallel()
		var p map[string]any
		require.NoError(t, json.Unmarshal([]byte(retrySecondPlan(t, newDoc, nil)), &p))
		p["action_invocations"] = []any{map[string]any{"address": "action.x.y"}}
		assert.NotEmpty(t, retryPlanCheck(first, []byte(retryJSON(t, p)), target()))
	})

	t.Run("state の管理 policy の ARN が初回の apply の記録と違えば、その理由を返す", func(t *testing.T) {
		t.Parallel()
		second := strings.Replace(retrySecondPlan(t, newDoc, nil), `"values":{"arn":"`+retryNewARN+`"}`, `"values":{"arn":"`+retryOldARN+`"}`, 1)
		require.NotEqual(t, retrySecondPlan(t, newDoc, nil), second)
		assert.Equal(t, "付ける管理 policy の ARN が state と初回の apply の記録で違います", retryPlanCheck(first, []byte(second), target()))
	})

	limited := "2回目の plan の変更が初回に拒まれた付与の残りに限られません"
	for name, rc := range map[string]any{
		"拒まれた付与の更新は理由を返す":         retryRC(retryAttachAdr, attachmentType, []string{"update"}, nil, map[string]any{"role": retryRoleName, "policy_arn": retryNewARN}, nil),
		"拒まれた付与の置換は理由を返す":         retryRC(retryAttachAdr, attachmentType, []string{"delete", "create"}, nil, map[string]any{"role": retryRoleName, "policy_arn": retryNewARN}, nil),
		"拒まれた付与の作成が先の置換も理由を返す":    retryRC(retryAttachAdr, attachmentType, []string{"create", "delete"}, nil, map[string]any{"role": retryRoleName, "policy_arn": retryNewARN}, nil),
		"拒まれた address の別の型は理由を返す": retryRC(retryAttachAdr, managedPolicyType, []string{"create"}, nil, map[string]any{"role": retryRoleName, "policy_arn": retryNewARN}, nil),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, limited, retryPlanCheck(first, []byte(retrySecondPlan(t, newDoc, []any{rc})), target()))
		})
	}

	t.Run("付与先か policy が欠ければ理由を返す", func(t *testing.T) {
		t.Parallel()
		rc := retryRC(retryAttachAdr, attachmentType, []string{"create"}, nil, map[string]any{"role": retryRoleName}, nil)
		assert.Equal(t, "2回目の plan の付与先か付ける policy が初回と違います", retryPlanCheck(first, []byte(retrySecondPlan(t, newDoc, []any{rc})), target()))
	})

	t.Run("drift があれば理由を返す", func(t *testing.T) {
		t.Parallel()
		var p map[string]any
		require.NoError(t, json.Unmarshal([]byte(retrySecondPlan(t, newDoc, nil)), &p))
		p["resource_drift"] = []any{retryRC("a", "t", []string{"update"}, nil, nil, nil)}
		assert.NotEmpty(t, retryPlanCheck(first, []byte(retryJSON(t, p)), target()))
	})

	t.Run("output が変われば理由を返す", func(t *testing.T) {
		t.Parallel()
		var p map[string]any
		require.NoError(t, json.Unmarshal([]byte(retrySecondPlan(t, newDoc, nil)), &p))
		p["output_changes"] = map[string]any{"o": map[string]any{"actions": []string{"update"}}}
		assert.NotEmpty(t, retryPlanCheck(first, []byte(retryJSON(t, p)), target()))
	})

	t.Run("data の read は変更に数えず、after_unknown 全体が true でも読む", func(t *testing.T) {
		t.Parallel()
		read := map[string]any{"address": "data.aws_iam_policy_document.x", "mode": "data", "type": "aws_iam_policy_document",
			"change": map[string]any{"actions": []string{"read"}, "after_unknown": true}}
		assert.Empty(t, retryPlanCheck(first, []byte(retrySecondPlan(t, newDoc, []any{read, attach(retryRoleName, retryNewARN)})), target()))
	})

	t.Run("比べられない JSON なら理由を返す", func(t *testing.T) {
		t.Parallel()
		assert.NotEmpty(t, retryPlanCheck(first, []byte("{}"), target()))
	})
}

func Test_retryAllowAdded(t *testing.T) {
	t.Parallel()
	var first retryPlan
	require.NoError(t, json.Unmarshal([]byte(retryFirstPlan(t)), &first))
	state := func(doc string) map[string]retryStateResource {
		return map[string]retryStateResource{
			retryInlineAdr: {Address: retryInlineAdr, Mode: "managed", Type: inlinePolicyType, Values: map[string]any{"policy": doc}},
			retryRoleAdr:   {Address: retryRoleAdr, Mode: "managed", Type: "aws_iam_role", Values: map[string]any{"name": retryRoleName, "arn": retryRoleArnValue}},
		}
	}
	targets := []retryTarget{{Address: retryAttachAdr, Role: retryRoleName, PolicyARN: retryNewARN}}

	t.Run("更新前は許さず、いまは許すなら空", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, retryAllowAdded(first, state(retryDoc(t, retryOldARN, retryNewARN)), targets))
	})

	t.Run("更新前から許していれば理由を返す（反映の遅れでは説明できない）", func(t *testing.T) {
		t.Parallel()
		assert.NotEmpty(t, retryAllowAdded(first, state(retryDoc(t, retryOldARN, retryNewARN)),
			[]retryTarget{{Address: retryAttachAdr, Role: retryRoleName, PolicyARN: retryOldARN}}))
	})

	t.Run("2回目の plan に残っていない拒否も含め、拒まれた付与のすべてを評価する", func(t *testing.T) {
		t.Parallel()
		both := append(slices.Clone(targets), retryTarget{Address: "b", Role: retryRoleName, PolicyARN: "arn:aws:iam::123456789012:policy/unrelated"})
		assert.NotEmpty(t, retryAllowAdded(first, state(retryDoc(t, retryOldARN, retryNewARN)), both))
	})

	t.Run("state の文書が初回の plan の更新後の文書と違えば理由を返す", func(t *testing.T) {
		t.Parallel()
		assert.NotEmpty(t, retryAllowAdded(first, state(retryDoc(t, retryNewARN)), targets))
	})

	t.Run("拒まれた付与が無ければ理由を返す", func(t *testing.T) {
		t.Parallel()
		assert.NotEmpty(t, retryAllowAdded(first, state(retryDoc(t, retryOldARN, retryNewARN)), nil))
	})

	t.Run("state に inline policy が無ければ理由を返す", func(t *testing.T) {
		t.Parallel()
		assert.NotEmpty(t, retryAllowAdded(first, map[string]retryStateResource{}, targets))
	})
}

func Test_retryAllowPrecheck(t *testing.T) {
	t.Parallel()
	var p retryPlan
	require.NoError(t, json.Unmarshal([]byte(retryFirstPlan(t)), &p))
	inline, reason := retryInline(p)
	require.Empty(t, reason)

	t.Run("ARN の決まった付与に、更新が Allow を足していれば空", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, retryAllowPrecheck(p, inline, []retryTarget{{Role: retryRoleName, PolicyARN: retryNewARN}}))
	})

	t.Run("ARN の決まった付与を、更新前から許していれば理由を返す", func(t *testing.T) {
		t.Parallel()
		assert.NotEmpty(t, retryAllowPrecheck(p, inline, []retryTarget{{Role: retryRoleName, PolicyARN: retryOldARN}}))
	})

	t.Run("更新後の文書が初回の plan で決まらなければ理由を返す", func(t *testing.T) {
		t.Parallel()
		unknown := inline
		unknown.Change.After = map[string]any{"role": retryProfile}
		assert.NotEmpty(t, retryAllowPrecheck(p, unknown, []retryTarget{{Role: retryRoleName, PolicyARN: retryNewARN}}))
	})

	t.Run("文書が変わらない更新は理由を返す", func(t *testing.T) {
		t.Parallel()
		same := inline
		same.Change.After = map[string]any{"policy": inline.Change.Before["policy"]}
		assert.NotEmpty(t, retryAllowPrecheck(p, same, nil))
	})
}

func Test_retryAllowDiff(t *testing.T) {
	t.Parallel()
	assert.Empty(t, retryAllowDiff(retryDoc(t, retryOldARN), retryDoc(t, retryNewARN), retryRoleArnValue, retryNewARN))
	assert.NotEmpty(t, retryAllowDiff(retryDoc(t, retryNewARN), retryDoc(t, retryNewARN), retryRoleArnValue, retryNewARN))
	assert.NotEmpty(t, retryAllowDiff(retryDoc(t, retryOldARN), retryDoc(t, retryOldARN), retryRoleArnValue, retryNewARN))
	assert.NotEmpty(t, retryAllowDiff("{", retryDoc(t, retryNewARN), retryRoleArnValue, retryNewARN))
}

func Test_canonicalJSON(t *testing.T) {
	t.Parallel()
	assert.Equal(t, canonicalJSON(`{"b":1,"a":[2]}`), canonicalJSON("{ \"a\": [2],\n \"b\": 1 }"))
	assert.Equal(t, "{", canonicalJSON("{"))
}

func Test_retryRoleARN(t *testing.T) {
	t.Parallel()
	one := map[string]retryStateResource{"r": {Mode: "managed", Type: "aws_iam_role", Values: map[string]any{"name": "n", "arn": retryRoleArnValue}}}
	got, reason := retryRoleARN(one, "n")
	require.Empty(t, reason)
	assert.Equal(t, retryRoleArnValue, got)
	_, reason = retryRoleARN(one, "x")
	assert.NotEmpty(t, reason)
	one["s"] = retryStateResource{Mode: "managed", Type: "aws_iam_role", Values: map[string]any{"name": "n", "arn": "y"}}
	_, reason = retryRoleARN(one, "n")
	assert.NotEmpty(t, reason)
}

func Test_collectState(t *testing.T) {
	t.Parallel()
	into := map[string]retryStateResource{}
	collectState(retryStateModule{Resources: []retryStateResource{{Address: "a"}}, ChildModules: []retryStateModule{{Resources: []retryStateResource{{Address: "module.m.b"}}}}}, into)
	assert.Len(t, into, 2)
	assert.Contains(t, into, "module.m.b")
}

// retryWithDeny は、retryDoc(retryNewARN) に action の Deny の文を足した文書です。
func retryWithDeny(t *testing.T, action string) string {
	t.Helper()
	var doc map[string]any
	require.NoError(t, json.Unmarshal([]byte(retryDoc(t, retryNewARN)), &doc))
	doc["Statement"] = append(doc["Statement"].([]any), map[string]any{"Effect": "Deny", "Action": action, "Resource": "*"})
	return retryJSON(t, doc)
}

func Test_policyAllowsAttach(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		doc, policy string
		allowed, ok bool
	}{
		"条件の ARN に当たれば許す":              {retryDoc(t, retryNewARN), retryNewARN, true, true},
		"条件の ARN に当たらなければ許さない":         {retryDoc(t, retryOldARN), retryNewARN, false, true},
		"空の文書は許さない":                    {"", retryNewARN, false, true},
		"wildcard の条件も照らす":             {strings.Replace(retryDoc(t, retryOldARN), retryOldARN, "arn:aws:iam::123456789012:policy/tabp-*", 1), retryNewARN, true, true},
		"Statement が1つの object でも読む":   {`{"Statement":{"Effect":"Allow","Action":"iam:*","Resource":"*"}}`, retryNewARN, true, true},
		"Action が当たらなければ許さない":          {`{"Statement":[{"Effect":"Allow","Action":"iam:Get*","Resource":"*"}]}`, retryNewARN, false, true},
		"Resource が当たらなければ許さない":        {`{"Statement":[{"Effect":"Allow","Action":"iam:*","Resource":"arn:aws:iam::123456789012:role/x"}]}`, retryNewARN, false, true},
		"対象に当たりうる Deny があれば評価できない":     {retryWithDeny(t, "iam:*"), retryNewARN, false, false},
		"対象に当たらない Deny は許可を妨げない":       {retryWithDeny(t, "s3:*"), retryNewARN, true, true},
		"Resource の policy の変数は評価できない": {`{"Statement":[{"Effect":"Allow","Action":"iam:*","Resource":"arn:aws:iam::${aws:PrincipalAccount}:role/*"}]}`, retryNewARN, false, false},
		"NotAction の Allow は評価できない":    {`{"Statement":[{"Effect":"Allow","NotAction":"s3:*","Resource":"*"}]}`, retryNewARN, false, false},
		"ほかの条件の鍵は評価できない":               {`{"Statement":[{"Effect":"Allow","Action":"iam:*","Resource":"*","Condition":{"StringEquals":{"aws:ResourceTag/x":"y"}}}]}`, retryNewARN, false, false},
		"読めない JSON は評価できない":            {"{", retryNewARN, false, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			allowed, ok := policyAllowsAttach(c.doc, retryRoleArnValue, c.policy)
			assert.Equal(t, c.allowed, allowed)
			assert.Equal(t, c.ok, ok)
		})
	}
}

func Test_conditionAllowsPolicy(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		cond      string
		match, ok bool
	}{
		"条件が無ければ満たす":                    {"", true, true},
		"StringEquals は完全一致":            {`{"StringEquals":{"iam:PolicyARN":"` + retryNewARN + `"}}`, true, true},
		"StringEquals は wildcard を読まない": {`{"StringEquals":{"iam:PolicyARN":"arn:*"}}`, false, true},
		"ArnLike は wildcard を読む":        {`{"ArnLike":{"iam:PolicyARN":["x","arn:aws:iam::*:policy/*"]}}`, true, true},
		"IfExists も同じに読む":               {`{"ArnEqualsIfExists":{"iam:PolicyARN":"` + retryNewARN + `"}}`, true, true},
		"鍵の大小文字は区別しない":                  {`{"ArnEquals":{"IAM:policyarn":"` + retryNewARN + `"}}`, true, true},
		"否定の演算子は評価できない":                 {`{"ArnNotEquals":{"iam:PolicyARN":"x"}}`, false, false},
		"集合の演算子は評価できない":                 {`{"ForAnyValue:ArnLike":{"iam:PolicyARN":"x"}}`, false, false},
		"policy の変数は評価できない":             {`{"ArnLike":{"iam:PolicyARN":"arn:aws:iam::${aws:PrincipalAccount}:policy/*"}}`, false, false},
		"読めない形は評価できない":                  {`[]`, false, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var raw json.RawMessage
			if c.cond != "" {
				raw = json.RawMessage(c.cond)
			}
			match, ok := conditionAllowsPolicy(raw, retryNewARN)
			assert.Equal(t, c.match, match)
			assert.Equal(t, c.ok, ok)
		})
	}
}

func Test_stringOrList(t *testing.T) {
	t.Parallel()
	got, ok := stringOrList(json.RawMessage(`"a"`))
	assert.True(t, ok)
	assert.Equal(t, []string{"a"}, got)
	got, ok = stringOrList(json.RawMessage(`["a","b"]`))
	assert.True(t, ok)
	assert.Equal(t, []string{"a", "b"}, got)
	_, ok = stringOrList(json.RawMessage(`[]`))
	assert.False(t, ok)
	_, ok = stringOrList(nil)
	assert.False(t, ok)
}

func Test_iamGlob(t *testing.T) {
	t.Parallel()
	assert.True(t, iamGlob("iam:*", "iam:attachrolepolicy"))
	assert.True(t, iamGlob("a?c", "abc"))
	assert.True(t, iamGlob("*", ""))
	assert.True(t, iamGlob("arn:*:role/*-ci-*", "arn:aws:iam::1:role/tabp-dev-ci-apply"))
	assert.False(t, iamGlob("a?c", "ac"))
	assert.False(t, iamGlob("arn:aws:iam::*:role/x", "arn:aws:iam::1:role/xy"))
}

// memberFlowWith は、knobs を足した memberFlow です。
func memberFlowWith(t *testing.T, env, root string, knobs map[string]string) *flow {
	t.Helper()
	f := memberFlow(t, env, root)
	for name, body := range knobs {
		require.NoError(t, os.WriteFile(filepath.Join(f.k, name), []byte(body), 0o600))
	}
	return f
}
