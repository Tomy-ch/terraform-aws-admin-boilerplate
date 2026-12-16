package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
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

	// 以下は、apply を行う role に払い出しの管理 policy を作って付け、その policy が許す role の作成が拒まれる例。
	svcPolicyAdr     = retryModule + "aws_iam_policy.service_manage[0]"
	svcAttachAdr     = retryModule + "aws_iam_role_policy_attachment.service_manage[0]"
	svcBoundaryAdr   = retryModule + `aws_iam_policy.service_boundary["plan"]`
	svcRoleAdr       = retryModule + `aws_iam_role.service["plan"]`
	svcRoleInlineAdr = retryModule + `aws_iam_role_policy.service["plan"]`
	svcProfileAdr    = retryModule + "aws_iam_role.apply_identity"
	svcProfileARN    = "arn:aws:iam::123456789012:role/" + retryProfile
	svcPolicyARN     = "arn:aws:iam::123456789012:policy/tabp-log-archive-ci-apply-identity-service"
	svcBoundaryARN   = "arn:aws:iam::123456789012:policy/tabp-log-archive-ci-service-plan-boundary"
	svcOtherARN      = "arn:aws:iam::123456789012:policy/tabp-log-archive-ci-service-backend-boundary"
	svcRoleName      = "tabp-log-archive-ci-service-plan"
	svcRoleARN       = "arn:aws:iam::123456789012:role/" + svcRoleName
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

// svcDoc は、払い出しの管理 policy の文書です。role の ARN が role のものを、boundary を付けて作ることだけを許し、
// 条件を持つ別の Action の文を並べる。extra は末尾に足す文。
func svcDoc(t *testing.T, role, boundary string, extra ...any) string {
	t.Helper()
	statements := []any{
		map[string]any{"Sid": "CreateServiceKeys", "Effect": "Allow", "Action": "kms:CreateKey", "Resource": "*",
			"Condition": map[string]any{"StringEquals": map[string]any{"kms:KeySpec": "SYMMETRIC_DEFAULT"}}},
		map[string]any{"Sid": "CreateServicePlanRole", "Effect": "Allow", "Action": []string{"iam:CreateRole", "iam:PutRolePermissionsBoundary"}, "Resource": role,
			"Condition": map[string]any{"StringEquals": map[string]any{"iam:PermissionsBoundary": boundary}}},
	}
	return retryJSON(t, map[string]any{"Version": "2012-10-17", "Statement": append(statements, extra...)})
}

// svcKeysDoc は、role の作成を許さない、払い出しの管理 policy の変更前の文書です。
func svcKeysDoc(t *testing.T) string {
	t.Helper()
	return retryJSON(t, map[string]any{"Version": "2012-10-17", "Statement": []any{
		map[string]any{"Effect": "Allow", "Action": "kms:CreateKey", "Resource": "*"},
	}})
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

// retryRes は、prior_state の resource です。
func retryRes(address, typ string, values map[string]any) map[string]any {
	return map[string]any{"address": address, "mode": "managed", "type": typ, "values": values}
}

// retryInlineName は、named の初回の plan の、apply を行う role の inline policy の名前です。
const retryInlineName = "apply-identity"

// retryNamedFirstPlan は、retryFirstPlan の inline policy に名前を持たせたものです（drift の inline_policy の要素と照らす）。
func retryNamedFirstPlan(t *testing.T) string {
	t.Helper()
	var p map[string]any
	require.NoError(t, json.Unmarshal([]byte(retryFirstPlan(t)), &p))
	for _, rc := range p["resource_changes"].([]any) {
		m := rc.(map[string]any)
		if m["address"] != retryInlineAdr {
			continue
		}
		c := m["change"].(map[string]any)
		c["before"].(map[string]any)["name"] = retryInlineName
		c["after"].(map[string]any)["name"] = retryInlineName
	}
	return retryJSON(t, p)
}

// retryRoleDrift は、role の inline_policy と managed_policy_arns が変わった drift です。
func retryRoleDrift(role string, inlineBefore, inlineAfter, arnsBefore, arnsAfter []any) map[string]any {
	before := map[string]any{"name": role, "inline_policy": inlineBefore, "managed_policy_arns": arnsBefore, "max_session_duration": 3600}
	after := map[string]any{"name": role, "inline_policy": inlineAfter, "managed_policy_arns": arnsAfter, "max_session_duration": 3600}
	return retryRC(retryModule+"aws_iam_role.x", roleType, []string{"update"}, before, after, nil)
}

// retryConfig は、初回と2回目の plan の configuration です。terraform show -json は入れ子の block を、nesting mode が list と
// set なら配列、single なら object、map なら label を鍵にした object で表す。state_backend は modules/s3 の lifecycle の
// rule（list の入れ子と、空の filter）を写し、map の形の式を持つ resource を1つ並べる。github_oidc の role の
// permissions_boundary は `aws_iam_policy.service_boundary[each.key].arn` の参照の形。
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
	"deployment_identity": map[string]any{"source": "../../../usecases/deployment-identity",
		"module": map[string]any{"module_calls": map[string]any{"github_oidc": map[string]any{"source": "./internal/github-oidc", "module": map[string]any{"resources": []any{
			map[string]any{"address": "aws_iam_role_policy_attachment.audit_evidence_read", "expressions": map[string]any{
				"policy_arn": map[string]any{"references": []string{"aws_iam_policy.audit_evidence_read[0].arn", "aws_iam_policy.audit_evidence_read"}}}},
			map[string]any{"address": "aws_iam_role_policy_attachment.service_manage", "expressions": map[string]any{
				"role":       map[string]any{"references": []string{"aws_iam_role.apply_identity.name", "aws_iam_role.apply_identity"}},
				"policy_arn": map[string]any{"references": []string{"aws_iam_policy.service_manage[0].arn", "aws_iam_policy.service_manage"}}}},
			map[string]any{"address": "aws_iam_role.service", "expressions": map[string]any{
				"name":                 map[string]any{"references": []string{"each.value.name", "each.value"}},
				"permissions_boundary": map[string]any{"references": []string{"aws_iam_policy.service_boundary", "each.key"}}}},
			map[string]any{"address": "aws_iam_role_policy.service", "expressions": map[string]any{
				"name":   map[string]any{"references": []string{"each.value.name", "each.value"}},
				"role":   map[string]any{"references": []string{"aws_iam_role.service", "each.key"}},
				"policy": map[string]any{"references": []string{"local.service_ci_statements", "each.key"}}}},
			map[string]any{"address": "aws_ssm_parameter.service_contract", "expressions": map[string]any{
				"name":  map[string]any{"constant_value": "/tabp/deployment-identity/service-contract"},
				"value": map[string]any{"references": []string{"aws_kms_key.service"}},
				"tier":  map[string]any{"constant_value": "Standard"},
				"tags":  map[string]any{"constant_value": map[string]any{"k": "v"}},
				"rule":  []any{map[string]any{"days": map[string]any{"constant_value": 1}}}}},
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
			retryRes(retryInlineAdr, inlinePolicyType, map[string]any{"policy": retryDoc(t, retryOldARN), "role": retryProfile}),
			retryRes(retryRoleAdr, roleType, map[string]any{"name": retryRoleName, "arn": retryRoleArnValue}),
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
			retryRes(retryInlineAdr, inlinePolicyType, map[string]any{"policy": inlineDoc, "role": retryProfile}),
			retryRes(retryPolicyAdr, managedPolicyType, map[string]any{"arn": retryNewARN}),
			retryRes(retryRoleAdr, roleType, map[string]any{"name": retryRoleName, "arn": retryRoleArnValue}),
		}),
		"configuration": retryConfig,
	})
}

// retrySourceHCL は、github_oidc の module の HCL のうち、やり直しが式を確かめる resource です。
const retrySourceHCL = `resource "aws_iam_role_policy_attachment" "audit_evidence_read" {
	count      = 1
	role       = aws_iam_role.this["apply"].name
	policy_arn = aws_iam_policy.audit_evidence_read[0].arn
}

resource "aws_iam_role_policy_attachment" "service_manage" {
	count      = 1
	role       = aws_iam_role.apply_identity.name
	policy_arn = aws_iam_policy.service_manage[0].arn
}

resource "aws_iam_role" "service" {
	for_each             = local.service_ci_roles
	name                 = each.value.name
	permissions_boundary = aws_iam_policy.service_boundary[each.key].arn
}
`

// retryWriteSource は、base の下に、identity root（env/log-archive/identity）と、github_oidc の module の HCL（hcl）を
// 置き、root のディレクトリを返します。
func retryWriteSource(t *testing.T, base, hcl string) string {
	t.Helper()
	root := filepath.Join(base, "env", "log-archive", "identity")
	module := filepath.Join(base, "usecases", "deployment-identity", "internal", "github-oidc")
	require.NoError(t, os.MkdirAll(root, 0o700))
	require.NoError(t, os.MkdirAll(module, 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(module, "main.tf"), []byte(hcl), 0o600))
	return root
}

// retrySourceDir は、retrySourceHCL を置いた一時の木の root のディレクトリです。
func retrySourceDir(t *testing.T) string {
	t.Helper()
	return retryWriteSource(t, t.TempDir(), retrySourceHCL)
}

func retryPrior(resources []any) map[string]any {
	return map[string]any{"values": map[string]any{"root_module": map[string]any{"child_modules": []any{
		map[string]any{"address": "module.deployment_identity.module.github_oidc", "resources": resources},
	}}}}
}

// svcRoleRC は、払い出しの role の作成です。boundary が空なら、初回の plan のように未確定にする。
func svcRoleRC(boundary string) map[string]any {
	after := map[string]any{"name": svcRoleName, "path": "/", "max_session_duration": 3600}
	unknown := map[string]any{"arn": true, "id": true, "unique_id": true}
	if boundary == "" {
		unknown["permissions_boundary"] = true
	} else {
		after["permissions_boundary"] = boundary
	}
	return retryRC(svcRoleAdr, roleType, []string{"create"}, nil, after, unknown)
}

// svcRoleInlineRC は、払い出しの role の inline policy の作成です。初回に拒まれた role の作成の後に予定され、着手されない。
func svcRoleInlineRC() map[string]any {
	return retryRC(svcRoleInlineAdr, inlinePolicyType, []string{"create"}, nil,
		map[string]any{"name": svcRoleName, "role": svcRoleName, "policy": `{"Version":"2012-10-17","Statement":[]}`}, map[string]any{"id": true})
}

// svcPriorBase は、払い出しの例の初回の prior_state の、apply を行う role と、その変えない inline policy です。
func svcPriorBase(t *testing.T) []any {
	t.Helper()
	return []any{
		retryRes(svcProfileAdr, roleType, map[string]any{"name": retryProfile, "arn": svcProfileARN}),
		retryRes(retryInlineAdr, inlinePolicyType, map[string]any{"policy": retryDoc(t, retryOldARN), "role": retryProfile}),
	}
}

// svcFirstPlan は、払い出しの初回の plan です。払い出しの管理 policy を作って apply を行う role に付け、boundary を作り、
// その ARN（未確定）を付けて role を作り、role の inline policy を作る。changes を渡せば、その一覧に替える。
func svcFirstPlan(t *testing.T, doc string, changes ...any) string {
	t.Helper()
	if changes == nil {
		changes = []any{
			retryRC(svcPolicyAdr, managedPolicyType, []string{"create"}, nil, map[string]any{"name": "service", "policy": doc}, map[string]any{"arn": true, "id": true}),
			retryRC(svcAttachAdr, attachmentType, []string{"create"}, nil, map[string]any{"role": retryProfile}, map[string]any{"policy_arn": true, "id": true}),
			retryRC(svcBoundaryAdr, managedPolicyType, []string{"create"}, nil, map[string]any{"name": "boundary", "policy": "{}"}, map[string]any{"arn": true, "id": true}),
			svcRoleRC(""),
			svcRoleInlineRC(),
		}
	}
	return retryJSON(t, map[string]any{
		"format_version":   "1.2",
		"resource_changes": changes,
		"prior_state":      retryPrior(svcPriorBase(t)),
		"configuration":    retryConfig,
	})
}

// svcSecondPlan は、払い出しの2回目の plan です。changes が nil なら、拒まれた role の作成と、着手されなかった inline
// policy の作成が残り、boundary の ARN は state から決まる。prior が nil なら、初回の変更が効いた state にする。
func svcSecondPlan(t *testing.T, changes, prior []any) string {
	t.Helper()
	if changes == nil {
		changes = []any{
			retryRC(svcPolicyAdr, managedPolicyType, []string{"no-op"}, nil, nil, nil),
			retryRC(svcAttachAdr, attachmentType, []string{"no-op"}, nil, nil, nil),
			retryRC(svcBoundaryAdr, managedPolicyType, []string{"no-op"}, nil, nil, nil),
			svcRoleRC(svcBoundaryARN),
			svcRoleInlineRC(),
		}
	}
	if prior == nil {
		prior = svcSecondPrior(t, svcDoc(t, svcRoleARN, svcBoundaryARN), svcBoundaryARN)
	}
	return retryJSON(t, map[string]any{
		"format_version":   "1.2",
		"resource_changes": changes,
		"output_changes":   map[string]any{"o": map[string]any{"actions": []string{"no-op"}}},
		"prior_state":      retryPrior(prior),
		"configuration":    retryConfig,
	})
}

// svcSecondPrior は、払い出しの2回目の plan の prior_state です。管理 policy の本文が doc、boundary の ARN が boundary。
func svcSecondPrior(t *testing.T, doc, boundary string) []any {
	t.Helper()
	return append(svcPriorBase(t),
		retryRes(svcPolicyAdr, managedPolicyType, map[string]any{"arn": svcPolicyARN, "policy": doc}),
		retryRes(svcAttachAdr, attachmentType, map[string]any{"role": retryProfile, "policy_arn": svcPolicyARN}),
		retryRes(svcBoundaryAdr, managedPolicyType, map[string]any{"arn": boundary}),
	)
}

const retrySDKDeny = "attaching IAM Policy to IAM Role: operation error IAM: AttachRolePolicy, https response error StatusCode: 403, " +
	"RequestID: r, api error AccessDenied: User: arn:aws:sts::123456789012:assumed-role/x/y is not authorized to perform: " +
	"iam:AttachRolePolicy on resource: role " + retryRoleName + " because no identity-based policy allows the iam:AttachRolePolicy action"

const svcSDKDeny = "creating IAM Role (" + svcRoleName + "): operation error IAM: CreateRole, https response error StatusCode: 403, " +
	"RequestID: r, api error AccessDenied: User: arn:aws:sts::123456789012:assumed-role/x/y is not authorized to perform: " +
	"iam:CreateRole on resource: " + svcRoleARN + " because no identity-based policy allows the iam:CreateRole action"

// retryHookID は、id_value を持つ create の apply_complete の行です。
func retryHookID(address, id string) string {
	return fmt.Sprintf(`{"@level":"info","type":"apply_complete","hook":{"resource":{"addr":%q},"action":"create","id_key":"id","id_value":%q}}`, address, id)
}

func retryHook(typ, address, action string) string {
	return fmt.Sprintf(`{"@level":"info","type":%q,"hook":{"resource":{"addr":%q},"action":%q}}`, typ, address, action)
}

func retryDiag(t *testing.T, address, detail string) string {
	t.Helper()
	return retryJSON(t, map[string]any{"@level": "error", "type": "diagnostic",
		"diagnostic": map[string]any{"severity": "error", "summary": "creating IAM resource", "detail": detail, "address": address}})
}

// retryStream は、初回の apply の stream です。inline policy と管理 policy の更新が終わった後に、付与が拒まれる。
func retryStream(t *testing.T) string {
	t.Helper()
	return strings.Join([]string{
		retryHook("apply_start", retryInlineAdr, "update"),
		retryHook("apply_complete", retryInlineAdr, "update"),
		retryHookID(retryPolicyAdr, retryNewARN),
		retryHook("apply_start", retryAttachAdr, "create"),
		retryHook("apply_errored", retryAttachAdr, "create"),
		retryDiag(t, retryAttachAdr, retrySDKDeny),
	}, "\n") + "\n"
}

// svcStreamLines は、払い出しの初回の apply の stream の行です。管理 policy の作成と付与と boundary の作成が終わった後に、
// role の作成が拒まれる。
func svcStreamLines(t *testing.T) []string {
	t.Helper()
	return []string{
		retryHook("apply_start", svcPolicyAdr, "create"),
		retryHookID(svcPolicyAdr, svcPolicyARN),
		retryHook("apply_start", svcAttachAdr, "create"),
		retryHookID(svcAttachAdr, retryProfile+"-20261214"),
		retryHook("apply_start", svcBoundaryAdr, "create"),
		retryHookID(svcBoundaryAdr, svcBoundaryARN),
		retryHook("apply_start", svcRoleAdr, "create"),
		retryHook("apply_errored", svcRoleAdr, "create"),
		retryDiag(t, svcRoleAdr, svcSDKDeny),
	}
}

// svcStream は、svcStreamLines の idx 番目の行を並べた stream です。idx が無ければ全部。
func svcStream(t *testing.T, idx ...int) string {
	t.Helper()
	lines := svcStreamLines(t)
	if idx == nil {
		return strings.Join(lines, "\n") + "\n"
	}
	out := make([]string, 0, len(idx))
	for _, i := range idx {
		out = append(out, lines[i])
	}
	return strings.Join(out, "\n") + "\n"
}

// svcPolicyUpdatePlan は、apply を行う role に付いている払い出しの管理 policy の本文を before から after へ更新し、既存の
// boundary を付けて role を作る初回の plan です。
func svcPolicyUpdatePlan(t *testing.T, before, after string) string {
	t.Helper()
	return retryJSON(t, map[string]any{
		"format_version": "1.2",
		"resource_changes": []any{
			retryRC(svcPolicyAdr, managedPolicyType, []string{"update"}, map[string]any{"arn": svcPolicyARN, "id": svcPolicyARN, "policy": before},
				map[string]any{"arn": svcPolicyARN, "id": svcPolicyARN, "policy": after}, nil),
			svcRoleRC(svcBoundaryARN),
		},
		"prior_state":   retryPrior(svcSecondPrior(t, before, svcBoundaryARN)),
		"configuration": retryConfig,
	})
}

// svcPolicyUpdateStream は、svcPolicyUpdatePlan の初回の apply の stream です。
func svcPolicyUpdateStream(t *testing.T) string {
	t.Helper()
	return strings.Join([]string{
		retryHook("apply_start", svcPolicyAdr, "update"),
		retryHook("apply_complete", svcPolicyAdr, "update"),
		retryHook("apply_start", svcRoleAdr, "create"),
		retryHook("apply_errored", svcRoleAdr, "create"),
		retryDiag(t, svcRoleAdr, svcSDKDeny),
	}, "\n") + "\n"
}

// 以下は、apply を行う role に付いている管理 policy の本文の更新が許した、管理 policy の作成と別の role への付与が拒まれる例。
const (
	pbBoundaryAdr  = retryModule + `aws_iam_policy.boundary["image-registry"]`
	pbBoundaryName = "tabp-log-archive-ci-boundary-image-registry"
	pbBoundaryARN  = "arn:aws:iam::123456789012:policy/" + pbBoundaryName
	pbAttachAdr    = retryModule + "aws_iam_role_policy_attachment.plan_boundary_read[0]"
	pbReadARN      = "arn:aws:iam::123456789012:policy/tabp-log-archive-ci-plan-boundary-read"
)

const pbSDKDeny = "creating IAM Policy (" + pbBoundaryName + "): operation error IAM: CreatePolicy, https response error StatusCode: 403, " +
	"RequestID: r, api error AccessDenied: User: arn:aws:sts::123456789012:assumed-role/x/y is not authorized to perform: " +
	"iam:CreatePolicy on resource: policy " + pbBoundaryName + " because no identity-based policy allows the iam:CreatePolicy action"

// pbDoc の create が nil なら作成の文の Condition を省き、空の map なら空の Condition を付ける。
func pbDoc(t *testing.T, create map[string]any) string {
	t.Helper()
	createStmt := map[string]any{"Sid": "CreateBoundaries", "Effect": "Allow", "Action": "iam:CreatePolicy", "Resource": pbBoundaryARN}
	if create != nil {
		createStmt["Condition"] = create
	}
	return retryJSON(t, map[string]any{"Version": "2012-10-17", "Statement": []any{
		createStmt,
		map[string]any{"Sid": "AttachBoundaryRead", "Effect": "Allow", "Action": "iam:AttachRolePolicy", "Resource": retryRoleArnValue,
			"Condition": map[string]any{"ArnEquals": map[string]any{"iam:PolicyARN": pbReadARN}}},
	}})
}

func pbBoundaryRC() map[string]any {
	return retryRC(pbBoundaryAdr, managedPolicyType, []string{"create"}, nil, map[string]any{"name": pbBoundaryName, "path": "/", "policy": "{}"},
		map[string]any{"arn": true, "id": true})
}

func pbAttachRC() map[string]any {
	return retryRC(pbAttachAdr, attachmentType, []string{"create"}, nil, map[string]any{"role": retryRoleName, "policy_arn": pbReadARN}, map[string]any{"id": true})
}

func pbConfig(t *testing.T) map[string]any {
	t.Helper()
	var c map[string]any
	require.NoError(t, json.Unmarshal([]byte(retryJSON(t, retryConfig)), &c))
	oidc := c["root_module"].(map[string]any)["module_calls"].(map[string]any)["deployment_identity"].(map[string]any)["module"].(map[string]any)["module_calls"].(map[string]any)["github_oidc"].(map[string]any)["module"].(map[string]any)
	oidc["resources"] = append(oidc["resources"].([]any),
		map[string]any{"address": "aws_iam_policy.boundary", "expressions": map[string]any{
			"name":   map[string]any{"references": []string{"each.value.name", "each.value"}},
			"policy": map[string]any{"references": []string{"each.value.policy", "each.value"}}}},
		map[string]any{"address": "aws_iam_role_policy_attachment.plan_boundary_read", "expressions": map[string]any{
			"role":       map[string]any{"references": []string{`aws_iam_role.this["apply"].name`, `aws_iam_role.this["apply"]`, "aws_iam_role.this"}},
			"policy_arn": map[string]any{"references": []string{"local.plan_boundary_read_arn"}}}},
	)
	return c
}

func pbPrior(t *testing.T, doc string) []any {
	t.Helper()
	return append(svcSecondPrior(t, doc, svcBoundaryARN), retryRes(retryRoleAdr, roleType, map[string]any{"name": retryRoleName, "arn": retryRoleArnValue}))
}

func pbFirstPlan(t *testing.T, after string) string {
	t.Helper()
	return retryJSON(t, map[string]any{
		"format_version": "1.2",
		"resource_changes": []any{
			retryRC(svcPolicyAdr, managedPolicyType, []string{"update"}, map[string]any{"arn": svcPolicyARN, "id": svcPolicyARN, "policy": svcKeysDoc(t)},
				map[string]any{"arn": svcPolicyARN, "id": svcPolicyARN, "policy": after}, nil),
			pbBoundaryRC(),
			pbAttachRC(),
		},
		"prior_state":   retryPrior(pbPrior(t, svcKeysDoc(t))),
		"configuration": pbConfig(t),
	})
}

func pbSecondPlan(t *testing.T) string {
	t.Helper()
	return retryJSON(t, map[string]any{
		"format_version": "1.2",
		"resource_changes": []any{
			retryRC(svcPolicyAdr, managedPolicyType, []string{"no-op"}, nil, nil, nil),
			pbBoundaryRC(),
			pbAttachRC(),
		},
		"output_changes": map[string]any{"o": map[string]any{"actions": []string{"no-op"}}},
		"prior_state":    retryPrior(pbPrior(t, pbDoc(t, nil))),
		"configuration":  pbConfig(t),
	})
}

func pbStream(t *testing.T) string {
	t.Helper()
	return strings.Join([]string{
		retryHook("apply_start", svcPolicyAdr, "update"),
		retryHook("apply_complete", svcPolicyAdr, "update"),
		retryHook("apply_start", pbBoundaryAdr, "create"),
		retryHook("apply_start", pbAttachAdr, "create"),
		retryHook("apply_errored", pbBoundaryAdr, "create"),
		retryDiag(t, pbBoundaryAdr, pbSDKDeny),
		retryHook("apply_errored", pbAttachAdr, "create"),
		retryDiag(t, pbAttachAdr, retrySDKDeny),
	}, "\n") + "\n"
}

func pbFlowKnobs(t *testing.T) map[string]string {
	t.Helper()
	return map[string]string{
		stepCIPlanLock + ".1.out": planLog + summaryLine(2, 1),
		stepCIShow + ".1.out":     pbFirstPlan(t, pbDoc(t, nil)),
		stepCIApply + ".1.out":    pbStream(t),
		stepCIPlanLock + ".2.out": planLog + summaryLine(2, 0),
		stepCIShow + ".2.out":     pbSecondPlan(t),
	}
}

const (
	svcBackendRoleAdr     = retryModule + `aws_iam_role.service["backend"]`
	svcBackendBoundaryAdr = retryModule + `aws_iam_policy.service_boundary["backend"]`
	svcBackendRoleName    = "tabp-log-archive-ci-service-backend"
	svcBackendRoleARN     = "arn:aws:iam::123456789012:role/" + svcBackendRoleName
	svcParamAdr           = retryModule + "aws_ssm_parameter.service_contract[0]"
)

// svcBackendRoleRC は、backend の役割の role の作成です。boundary が空なら、初回の plan のように未確定にする。
func svcBackendRoleRC(boundary string) map[string]any {
	rc := svcRoleRC(boundary)
	rc["address"] = svcBackendRoleAdr
	rc["change"].(map[string]any)["after"].(map[string]any)["name"] = svcBackendRoleName
	return rc
}

// svcParamRC は、払い出しの契約の parameter の変更です。
func svcParamRC(actions []string) map[string]any {
	before := map[string]any{"id": "p", "name": "/x", "value": "a", "tier": "Standard", "tags": map[string]any{"k": "v"}, "rule": []any{map[string]any{"days": 1.0}}}
	after := map[string]any{"id": "p", "name": "/x", "value": "b", "tier": "Standard", "tags": map[string]any{"k": "v"}, "rule": []any{map[string]any{"days": 1.0}}}
	return retryRC(svcParamAdr, "aws_ssm_parameter", actions, before, after, map[string]any{})
}

// svcTwoRoles は、plan と backend の2つの役割の role を、それぞれの boundary を付けて作り、2つとも拒まれる初回の plan と
// apply の stream です。
func svcTwoRoles(t *testing.T) (string, string) {
	t.Helper()
	doc := svcDoc(t, svcRoleARN, svcBoundaryARN, map[string]any{"Sid": "CreateServiceBackendRole", "Effect": "Allow",
		"Action": []string{"iam:CreateRole", "iam:PutRolePermissionsBoundary"}, "Resource": svcBackendRoleARN,
		"Condition": map[string]any{"StringEquals": map[string]any{"iam:PermissionsBoundary": svcOtherARN}}})
	plan := svcFirstPlan(t, "",
		retryRC(svcPolicyAdr, managedPolicyType, []string{"create"}, nil, map[string]any{"name": "service", "policy": doc}, map[string]any{"arn": true, "id": true}),
		retryRC(svcAttachAdr, attachmentType, []string{"create"}, nil, map[string]any{"role": retryProfile}, map[string]any{"policy_arn": true, "id": true}),
		retryRC(svcBoundaryAdr, managedPolicyType, []string{"create"}, nil, map[string]any{"name": "boundary", "policy": "{}"}, map[string]any{"arn": true, "id": true}),
		retryRC(svcBackendBoundaryAdr, managedPolicyType, []string{"create"}, nil, map[string]any{"name": "backend", "policy": "{}"}, map[string]any{"arn": true, "id": true}),
		svcRoleRC(""),
		svcBackendRoleRC(""),
	)
	backendDeny := strings.ReplaceAll(svcSDKDeny, svcRoleName, svcBackendRoleName)
	stream := strings.Join([]string{
		retryHookID(svcPolicyAdr, svcPolicyARN),
		retryHookID(svcAttachAdr, retryProfile+"-20261214"),
		retryHookID(svcBoundaryAdr, svcBoundaryARN),
		retryHookID(svcBackendBoundaryAdr, svcOtherARN),
		retryHook("apply_start", svcRoleAdr, "create"),
		retryHook("apply_start", svcBackendRoleAdr, "create"),
		retryHook("apply_errored", svcRoleAdr, "create"),
		retryHook("apply_errored", svcBackendRoleAdr, "create"),
		retryDiag(t, svcRoleAdr, svcSDKDeny),
		retryDiag(t, svcBackendRoleAdr, backendDeny),
	}, "\n") + "\n"
	return plan, stream
}

// svcTwoRolesPrior は、svcTwoRoles の2回目の plan の prior_state です。backend の boundary の ARN が backend。
func svcTwoRolesPrior(t *testing.T, backend string) []any {
	t.Helper()
	var plan map[string]any
	first, _ := svcTwoRoles(t)
	require.NoError(t, json.Unmarshal([]byte(first), &plan))
	doc := plan["resource_changes"].([]any)[0].(map[string]any)["change"].(map[string]any)["after"].(map[string]any)["policy"].(string)
	return append(svcSecondPrior(t, doc, svcBoundaryARN), retryRes(svcBackendBoundaryAdr, managedPolicyType, map[string]any{"arn": backend}))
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
		stepCIPlanLock + ".1.out": planLog + summaryLine(2, 1),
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
	retryWriteSource(t, f.base, retrySourceHCL)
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

// svcFlowKnobs は、払い出しの例の初回と2回目の plan と apply の knob です。
func svcFlowKnobs(t *testing.T) map[string]string {
	t.Helper()
	return map[string]string{
		stepCIPlanLock + ".1.out": planLog + summaryLine(5, 0),
		stepCIShow + ".1.out":     svcFirstPlan(t, svcDoc(t, svcRoleARN, svcBoundaryARN)),
		stepCIApply + ".1.out":    svcStream(t),
		stepCIPlanLock + ".2.out": planLog + summaryLine(2, 0),
		stepCIShow + ".2.out":     svcSecondPlan(t, nil, nil),
	}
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

	t.Run("自分に作って付けた管理 policy が許す role の作成が拒まれれば、待って plan し直し、role と着手されなかった inline policy を apply して回復する", func(t *testing.T) {
		t.Parallel()
		f := newRetryFlow(t, svcFlowKnobs(t))
		require.NoError(t, f.retry())
		assert.Equal(t, []time.Duration{retryWait}, f.slept)
		assert.Equal(t, 2, strings.Count(f.calls(), stepCIApply+" "))
		assert.Equal(t, "tfplan-1\ntfplan-2\n", readKnob(t, f.k, "apply.plans"))
		s := f.loaded()
		assert.Equal(t, retryDone, s.Retry)
		assert.Equal(t, []string{svcRoleAdr, svcRoleInlineAdr}, s.RetryEvidence.Pending)
		require.Len(t, s.RetryEvidence.Denials, 1)
		assert.Equal(t, svcAttachAdr, s.RetryEvidence.Denials[0].Grant)
		diag := strings.Join(s.Diag, "\n")
		assert.Contains(t, diag, "拒まれた操作 1 件")
		assert.Contains(t, diag, "初回の apply の失敗から回復")
		require.NoError(t, f.finish())
		assert.NotContains(t, readKnob(t, filepath.Dir(f.output), "output"), "failure=")
		f.public()
	})

	t.Run("自分に付いている管理 policy の更新で許した管理 policy の作成と付与が拒まれれば、待って plan し直し、両方を apply して回復する", func(t *testing.T) {
		t.Parallel()
		f := newRetryFlow(t, pbFlowKnobs(t))
		require.NoError(t, f.retry())
		assert.Equal(t, []time.Duration{retryWait}, f.slept)
		assert.Equal(t, 2, strings.Count(f.calls(), stepCIApply+" "))
		s := f.loaded()
		assert.Equal(t, retryDone, s.Retry)
		assert.Equal(t, []string{pbBoundaryAdr, pbAttachAdr}, s.RetryEvidence.Pending)
		require.NoError(t, f.finish())
		assert.NotContains(t, readKnob(t, filepath.Dir(f.output), "output"), "failure=")
	})

	t.Run("管理 policy の作成を許す文の Condition が空でも、評価できないので対象外で、待たない", func(t *testing.T) {
		t.Parallel()
		knobs := pbFlowKnobs(t)
		knobs[stepCIShow+".1.out"] = pbFirstPlan(t, pbDoc(t, map[string]any{}))
		f := newRetryFlow(t, knobs)
		require.NoError(t, f.retry())
		assert.Empty(t, f.slept)
		assert.Equal(t, 1, strings.Count(f.calls(), stepCIApply+" "))
		assert.Equal(t, retrySkipped, f.loaded().Retry)
	})

	t.Run("2回目の plan の state で apply を行う role のアカウントが変われば、管理 policy を作らない", func(t *testing.T) {
		t.Parallel()
		knobs := pbFlowKnobs(t)
		knobs[stepCIShow+".2.out"] = strings.ReplaceAll(pbSecondPlan(t), svcProfileARN, "arn:aws:iam::210987654321:role/"+retryProfile)
		f := newRetryFlow(t, knobs)
		require.ErrorIs(t, f.retry(), errRetryRefused)
		assert.Equal(t, 1, strings.Count(f.calls(), stepCIApply+" "))
		assert.Contains(t, strings.Join(f.loaded().Diag, "\n"), "作る管理 policy の ARN が、state の apply を行う role のアカウントと違います")
	})

	t.Run("管理 policy の作成を許す文が条件を持てば、評価できないので対象外で、待たない", func(t *testing.T) {
		t.Parallel()
		knobs := pbFlowKnobs(t)
		knobs[stepCIShow+".1.out"] = pbFirstPlan(t, pbDoc(t, map[string]any{"StringEquals": map[string]any{"aws:RequestTag/tabp:owner": "ci"}}))
		f := newRetryFlow(t, knobs)
		require.NoError(t, f.retry())
		assert.Empty(t, f.slept)
		assert.Equal(t, 1, strings.Count(f.calls(), stepCIApply+" "))
		s := f.loaded()
		assert.Equal(t, retrySkipped, s.Retry)
		assert.Equal(t, stageApply, s.Stage)
		assert.Contains(t, f.stdout.String(), "変更後の policy の許可を評価できません")
	})

	t.Run("払い出しの2回目の plan で role の boundary が初回に作った boundary と違えば、apply せず初回の apply の失敗で終わる", func(t *testing.T) {
		t.Parallel()
		knobs := svcFlowKnobs(t)
		knobs[stepCIShow+".2.out"] = svcSecondPlan(t, []any{svcRoleRC(svcOtherARN), svcRoleInlineRC()}, nil)
		f := newRetryFlow(t, knobs)
		require.ErrorIs(t, f.retry(), errRetryRefused)
		assert.Equal(t, 1, strings.Count(f.calls(), stepCIApply+" "))
		assert.Contains(t, strings.Join(f.loaded().Diag, "\n"), "初回に決まっていなかった値を、初回の参照と apply の記録に照らせません")
		require.Error(t, f.finish())
		assert.Contains(t, readKnob(t, filepath.Dir(f.output), "output"), "failure="+stageApply)
	})

	t.Run("2回目の plan に初回に拒まれた付与の外の変更があれば、apply せず初回の apply の失敗で終わる", func(t *testing.T) {
		t.Parallel()
		extra := []any{
			retryRC(retryAttachAdr, attachmentType, []string{"create"}, nil, map[string]any{"role": retryRoleName, "policy_arn": retryNewARN}, nil),
			retryRC(retryModule+"aws_iam_policy.other", managedPolicyType, []string{"update"}, nil, nil, nil),
		}
		f := newRetryFlow(t, map[string]string{stepCIShow + ".2.out": retrySecondPlan(t, retryDoc(t, retryOldARN, retryNewARN), extra),
			stepCIPlanLock + ".2.out": planLog + summaryLine(1, 1)})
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
		assert.Contains(t, strings.Join(f.loaded().Diag, "\n"), "2回目の plan の変更が初回に完了していない作成と更新に限られません")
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
		stream := strings.Join([]string{retryHook("apply_complete", retryInlineAdr, "update"), retryHook("apply_errored", retryAttachAdr, "create"), retryDiag(t, retryAttachAdr, explicit)}, "\n")
		f := newRetryFlow(t, map[string]string{stepCIApply + ".1.out": stream})
		require.NoError(t, f.retry())
		assert.Empty(t, f.slept)
		s := f.loaded()
		assert.Equal(t, retrySkipped, s.Retry)
		assert.Equal(t, stageApply, s.Stage)
	})

	t.Run("作った管理 policy を自分に付けていなければ、role の作成の拒否は対象外で、待たない", func(t *testing.T) {
		t.Parallel()
		knobs := svcFlowKnobs(t)
		var plan map[string]any
		require.NoError(t, json.Unmarshal([]byte(knobs[stepCIShow+".1.out"]), &plan))
		changes := plan["resource_changes"].([]any)
		plan["resource_changes"] = append(changes[:1:1], changes[2:]...)
		knobs[stepCIShow+".1.out"] = retryJSON(t, plan)
		knobs[stepCIPlanLock+".1.out"] = planLog + summaryLine(4, 0)
		knobs[stepCIApply+".1.out"] = svcStream(t, 0, 1, 4, 5, 6, 7, 8)
		f := newRetryFlow(t, knobs)
		require.NoError(t, f.retry())
		assert.Empty(t, f.slept)
		s := f.loaded()
		assert.Equal(t, retrySkipped, s.Retry)
		assert.Contains(t, strings.Join(s.Diag, "\n"), "初回の plan が apply を行う role の権限を変えていません")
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
		s := ciState{JSON: filepath.Join(dir, "plan.json"), Dir: retrySourceDir(t), Started: 1_000, RetryEvidence: retryAuditEvidence(t)}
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

func retryState(t *testing.T) ciState {
	t.Helper()
	return ciState{Mode: ciModeApply, Root: "log-archive-identity", Dir: retrySourceDir(t), Profile: retryProfile, Stage: stageApply, Established: true}
}

// retryEvidenceOf は、初回の plan と apply の stream から ci-retry-arm が残す根拠です。
func retryEvidenceOf(t *testing.T, first, stream string) retryEvidence {
	t.Helper()
	ev, reason := retryEligible(retryState(t), []byte(first), []byte(stream))
	require.Empty(t, reason)
	return ev
}

func retryAuditEvidence(t *testing.T) retryEvidence {
	t.Helper()
	return retryEvidenceOf(t, retryFirstPlan(t), retryStream(t))
}

func svcEvidence(t *testing.T) retryEvidence {
	t.Helper()
	return retryEvidenceOf(t, svcFirstPlan(t, svcDoc(t, svcRoleARN, svcBoundaryARN)), svcStream(t))
}

func Test_retryEligible(t *testing.T) {
	t.Parallel()
	first := []byte(retryFirstPlan(t))

	t.Run("付与の拒否が inline policy の更新の後にだけあれば、更新を根拠に、参照から決めた管理 policy の付与の要求を返す", func(t *testing.T) {
		t.Parallel()
		got, reason := retryEligible(retryState(t), first, []byte(retryStream(t)))
		require.Empty(t, reason)
		assert.Equal(t, retryEvidence{
			Grants: []retryGrant{{Kind: grantInline, Address: retryInlineAdr, Role: retryProfile, Before: retryDoc(t, retryOldARN),
				After: retryDoc(t, retryOldARN, retryNewARN), Done: 2}},
			Denials: []retryDenial{{Address: retryAttachAdr, Request: retryRequest{Action: attachAction, Resource: retryRoleArnValue,
				ConditionKey: policyARNKey, ConditionValue: retryNewARN}, TargetRole: retryRoleName, ValueRef: retryPolicyAdr, Grant: retryInlineAdr}},
			Pending:   []string{retryAttachAdr},
			Created:   map[string]string{retryPolicyAdr: retryNewARN},
			Completed: []string{retryInlineAdr, retryPolicyAdr},
		}, got)
	})

	t.Run("自分に作って付けた管理 policy が許す role の作成が拒まれれば、boundary を作成の記録から決めた要求と、未着手の変更を返す", func(t *testing.T) {
		t.Parallel()
		got, reason := retryEligible(retryState(t), []byte(svcFirstPlan(t, svcDoc(t, svcRoleARN, svcBoundaryARN))), []byte(svcStream(t)))
		require.Empty(t, reason)
		assert.Equal(t, []retryGrant{{Kind: grantAttach, Address: svcAttachAdr, Role: retryProfile, Policy: svcPolicyAdr, PolicyARN: svcPolicyARN,
			After: svcDoc(t, svcRoleARN, svcBoundaryARN), Done: 4}}, got.Grants)
		assert.Equal(t, []retryDenial{{Address: svcRoleAdr, Request: retryRequest{Action: createRoleAction, Resource: svcRoleARN,
			ConditionKey: boundaryKey, ConditionValue: svcBoundaryARN}, ValueRef: svcBoundaryAdr, Grant: svcAttachAdr}}, got.Denials)
		assert.Equal(t, []string{svcRoleAdr, svcRoleInlineAdr}, got.Pending)
		assert.Equal(t, svcBoundaryARN, got.Created[svcBoundaryAdr])
	})

	t.Run("自分に付いている管理 policy の本文の更新が許す role の作成が拒まれれば、変更前後の本文を根拠に返す", func(t *testing.T) {
		t.Parallel()
		got, reason := retryEligible(retryState(t), []byte(svcPolicyUpdatePlan(t, svcKeysDoc(t), svcDoc(t, svcRoleARN, svcBoundaryARN))), []byte(svcPolicyUpdateStream(t)))
		require.Empty(t, reason)
		assert.Equal(t, []retryGrant{{Kind: grantPolicy, Address: svcPolicyAdr, Role: retryProfile, Policy: svcPolicyAdr, PolicyARN: svcPolicyARN,
			Before: svcKeysDoc(t), After: svcDoc(t, svcRoleARN, svcBoundaryARN), Done: 2}}, got.Grants)
		require.Len(t, got.Denials, 1)
		assert.Empty(t, got.Denials[0].ValueRef, "boundary の ARN は初回の plan で決まっている")
		assert.Equal(t, svcBoundaryARN, got.Denials[0].Request.ConditionValue)
	})

	t.Run("自分に付いている管理 policy の本文の更新が許す管理 policy の作成と付与が拒まれれば、作る policy の ARN と付与の要求を返す", func(t *testing.T) {
		t.Parallel()
		got, reason := retryEligible(retryState(t), []byte(pbFirstPlan(t, pbDoc(t, nil))), []byte(pbStream(t)))
		require.Empty(t, reason)
		assert.Equal(t, []retryDenial{
			{Address: pbBoundaryAdr, Request: retryRequest{Action: createPolicyAction, Resource: pbBoundaryARN}, Grant: svcPolicyAdr},
			{Address: pbAttachAdr, Request: retryRequest{Action: attachAction, Resource: retryRoleArnValue, ConditionKey: policyARNKey, ConditionValue: pbReadARN},
				TargetRole: retryRoleName, Grant: svcPolicyAdr},
		}, got.Denials)
		assert.Equal(t, []string{pbBoundaryAdr, pbAttachAdr}, got.Pending)
	})

	for _, cond := range []string{`{}`, `null`, `{"StringEquals":{}}`} {
		t.Run("無条件の Allow があっても、要求に当たる文の Condition が "+cond+" なら対象外", func(t *testing.T) {
			t.Parallel()
			var empty any
			require.NoError(t, json.Unmarshal([]byte(cond), &empty))
			doc := retryJSON(t, map[string]any{"Version": "2012-10-17", "Statement": []any{
				map[string]any{"Effect": "Allow", "Action": "iam:CreatePolicy", "Resource": pbBoundaryARN},
				map[string]any{"Effect": "Allow", "Action": "iam:CreatePolicy", "Resource": pbBoundaryARN, "Condition": empty},
				map[string]any{"Effect": "Allow", "Action": "iam:AttachRolePolicy", "Resource": retryRoleArnValue,
					"Condition": map[string]any{"ArnEquals": map[string]any{"iam:PolicyARN": pbReadARN}}},
			}})
			got, reason := retryEligible(retryState(t), []byte(pbFirstPlan(t, doc)), []byte(pbStream(t)))
			assert.Equal(t, "変更後の policy の許可を評価できません", reason)
			assert.Empty(t, got.Denials)
		})
	}

	t.Run("管理 policy の作成が更新の前から許されていれば対象外", func(t *testing.T) {
		t.Parallel()
		createOnly := retryJSON(t, map[string]any{"Version": "2012-10-17", "Statement": []any{
			map[string]any{"Effect": "Allow", "Action": "iam:CreatePolicy", "Resource": pbBoundaryARN},
		}})
		var p map[string]any
		require.NoError(t, json.Unmarshal([]byte(pbFirstPlan(t, pbDoc(t, nil))), &p))
		p["resource_changes"].([]any)[0].(map[string]any)["change"].(map[string]any)["before"].(map[string]any)["policy"] = createOnly
		_, reason := retryEligible(retryState(t), []byte(retryJSON(t, p)), []byte(pbStream(t)))
		assert.Equal(t, "拒まれた操作は、権限の変更の前から許されています", reason)
	})

	t.Run("after_unknown 全体が true の変更が初回の plan に混じっても読む", func(t *testing.T) {
		t.Parallel()
		var plan map[string]any
		require.NoError(t, json.Unmarshal(first, &plan))
		plan["resource_changes"] = append(plan["resource_changes"].([]any), map[string]any{"address": "data.aws_iam_policy_document.x", "mode": "data",
			"type": "aws_iam_policy_document", "change": map[string]any{"actions": []string{"read"}, "before": nil, "after": nil, "after_unknown": true}})
		got, reason := retryEligible(retryState(t), []byte(retryJSON(t, plan)), []byte(retryStream(t)))
		require.Empty(t, reason)
		assert.Len(t, got.Denials, 1)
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
	notDeny := "扱える操作の、identity-based policy の Allow の欠けによる拒否でない error があります"
	notDone := "拒まれた操作の開始より前に、その要求への Allow を足した権限の変更が完了していません"
	value := "条件の値を初回の plan と apply の記録から決められません"
	for name, c := range map[string]struct{ stream, want string }{
		"拒否の理由が明示の Deny なら対象外":                           {strings.Replace(good, "because no identity-based policy allows the", "with an explicit deny in an identity-based policy:", 1), notDeny},
		"拒否の status が 403 でなければ対象外":                      {strings.Replace(good, "StatusCode: 403", "StatusCode: 400", 1), notDeny},
		"付ける管理 policy の作成の記録が無ければ対象外":                    {join(0, 1, 3, 4, 5), value},
		"付ける管理 policy の作成の記録に ARN が無ければ対象外":              {join(0, 1, 3, 4, 5) + retryHook("apply_complete", retryPolicyAdr, "create") + "\n", value},
		"診断に数えない error の行があれば対象外":                        {good + `{"@level":"error","type":"log"}` + "\n", "初回の apply の error を全部は読めません"},
		"error でない読めない行があれば対象外":                          {good + `{"broken` + "\n", "初回の apply の error を全部は読めません"},
		"error が無ければ対象外":                                 {join(0, 1, 2), "初回の apply の error を全部は読めません"},
		"付与の拒否でない error が混じれば対象外":                        {good + retryHook("apply_errored", retryModule+"aws_iam_policy.x", "create") + "\n" + retryDiag(t, retryModule+"aws_iam_policy.x", "boom") + "\n", notDeny},
		"inline policy の更新が終わっていなければ対象外":                 {join(0, 2, 3, 4, 5), notDone},
		"inline policy の更新の完了の記録が2つあれば対象外":               {join(0, 1, 1, 2, 3, 4, 5), notDone},
		"拒否と失敗した resource の数が合わなければ対象外":                  {join(0, 1, 2, 3, 5), "拒否と失敗した resource の数が合いません"},
		"拒否の診断が2つあれば対象外":                                 {join(0, 1, 2, 3, 4, 5, 5), "拒否と失敗した resource の数が合いません"},
		"付与の開始が inline policy の更新の完了より前なら、後から診断が届いても対象外": {join(0, 2, 3, 1, 4, 5), notDone},
		"付与の開始が付ける管理 policy の作成の完了より前なら対象外":              {join(0, 1, 3, 2, 4, 5), value},
		"付与の開始の記録が無ければ対象外":                               {join(0, 1, 2, 4, 5), order},
		"付与の開始の記録が2つあれば対象外":                              {join(0, 1, 2, 3, 3, 4, 5), order},
		"付与の失敗の記録が2つあれば対象外":                              {join(0, 1, 2, 3, 4, 4, 5), order},
		"拒否の診断が付与の開始より前なら対象外":                            {join(0, 1, 2, 5, 3, 4), order},
		"付与の失敗が付与の開始より前なら対象外":                            {join(0, 1, 2, 4, 3, 5), order},
		"拒否の診断が inline policy の更新の完了より前なら対象外":            {join(0, 5, 1, 2, 3, 4), order},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got, reason := retryEligible(retryState(t), first, []byte(c.stream))
			assert.Equal(t, c.want, reason)
			assert.Empty(t, got.Denials)
		})
	}

	svcFirst := func(t *testing.T) string { return svcFirstPlan(t, svcDoc(t, svcRoleARN, svcBoundaryARN)) }
	for name, c := range map[string]struct{ first, stream, want string }{
		"管理 policy の付与先が別の role なら対象外": {strings.Replace(svcFirst(t), `"after":{"role":"`+retryProfile+`"}`, `"after":{"role":"other"}`, 1), svcStream(t),
			"初回の plan が apply を行う role の権限を変えていません"},
		"付けた管理 policy が別の role の作成を許すなら対象外":            {svcFirstPlan(t, svcDoc(t, retryRoleArnValue, svcBoundaryARN)), svcStream(t), notDone},
		"付けた管理 policy が別の boundary の付与を許すなら対象外":        {svcFirstPlan(t, svcDoc(t, svcRoleARN, svcOtherARN)), svcStream(t), notDone},
		"付けた管理 policy の文が評価できない条件を持てば対象外":              {svcFirstPlan(t, strings.Replace(svcDoc(t, svcRoleARN, svcBoundaryARN), `"iam:PermissionsBoundary"`, `"aws:RequestTag/x"`, 1)), svcStream(t), "変更後の policy の許可を評価できません"},
		"付けた管理 policy が role の作成に当たりうる Deny を持てば対象外":   {svcFirstPlan(t, svcDoc(t, svcRoleARN, svcBoundaryARN, map[string]any{"Effect": "Deny", "Action": "iam:*", "Resource": "*"})), svcStream(t), "変更後の policy の許可を評価できません"},
		"role の作成の開始が付与の完了より前なら対象外":                    {svcFirst(t), svcStream(t, 0, 1, 2, 6, 3, 4, 5, 7, 8), value},
		"role の作成の開始が付与の完了より前で、boundary が先に作られていても対象外": {svcFirst(t), svcStream(t, 0, 1, 4, 5, 2, 6, 3, 7, 8), notDone},
		"付与が完了していなければ、付与は根拠にならず対象外":                    {svcFirst(t), svcStream(t, 0, 1, 2, 4, 5, 6, 7, 8), "初回の plan が apply を行う role の権限を変えていません"},
		"boundary の作成の記録が無ければ対象外":                      {svcFirst(t), svcStream(t, 0, 1, 2, 3, 4, 6, 7, 8), value},
		"拒否が別の key の role なら、その key の boundary を結べず対象外": {strings.ReplaceAll(svcFirst(t), `service[\"plan\"]`, `service[\"backend\"]`),
			strings.ReplaceAll(svcStream(t), `service[\"plan\"]`, `service[\"backend\"]`), value},
		"role の作成の拒否が付与の作成の address に付けば対象外": {svcFirst(t), strings.Replace(svcStream(t), `"address":`+retryJSON(t, svcRoleAdr), `"address":`+retryJSON(t, svcAttachAdr), 1), order},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got, reason := retryEligible(retryState(t), []byte(c.first), []byte(c.stream))
			assert.Equal(t, c.want, reason)
			assert.Empty(t, got.Denials)
		})
	}

	t.Run("管理 policy の作成だけで付与が無ければ対象外", func(t *testing.T) {
		t.Parallel()
		changes := []any{
			retryRC(svcPolicyAdr, managedPolicyType, []string{"create"}, nil, map[string]any{"policy": svcDoc(t, svcRoleARN, svcBoundaryARN)}, map[string]any{"arn": true}),
			svcRoleRC(svcBoundaryARN),
		}
		_, reason := retryEligible(retryState(t), []byte(svcFirstPlan(t, "", changes...)), []byte(svcStream(t, 0, 1, 6, 7, 8)))
		assert.Equal(t, "初回の plan が apply を行う role の権限を変えていません", reason)
	})

	t.Run("付いている管理 policy の更新が本文を変えなければ対象外", func(t *testing.T) {
		t.Parallel()
		doc := svcDoc(t, svcRoleARN, svcBoundaryARN)
		_, reason := retryEligible(retryState(t), []byte(svcPolicyUpdatePlan(t, doc, doc)), []byte(svcPolicyUpdateStream(t)))
		assert.Equal(t, "初回の plan が apply を行う role の権限を変えていません", reason)
	})

	t.Run("更新の前から role の作成を許していれば対象外", func(t *testing.T) {
		t.Parallel()
		before := svcDoc(t, svcRoleARN, svcBoundaryARN)
		after := svcDoc(t, svcRoleARN, svcBoundaryARN, map[string]any{"Effect": "Allow", "Action": "iam:GetRole", "Resource": "*"})
		_, reason := retryEligible(retryState(t), []byte(svcPolicyUpdatePlan(t, before, after)), []byte(svcPolicyUpdateStream(t)))
		assert.Equal(t, "拒まれた操作は、権限の変更の前から許されています", reason)
	})

	t.Run("更新した inline policy が apply を行う role のものでなければ対象外", func(t *testing.T) {
		t.Parallel()
		s := retryState(t)
		s.Profile = "tabp-log-archive-ci-apply"
		_, reason := retryEligible(s, first, []byte(retryStream(t)))
		assert.NotEmpty(t, reason)
	})

	t.Run("初回の失敗が判定に届いていなければ対象外", func(t *testing.T) {
		t.Parallel()
		s := retryState(t)
		s.Established = false
		_, reason := retryEligible(s, first, []byte(retryStream(t)))
		assert.NotEmpty(t, reason)
	})

	t.Run("初回の plan を読めなければ対象外", func(t *testing.T) {
		t.Parallel()
		_, reason := retryEligible(retryState(t), []byte("{"), []byte(retryStream(t)))
		assert.NotEmpty(t, reason)
	})

	t.Run("置換の完了の記録が plan に合わない管理 policy の ARN は、作成の記録に残さない", func(t *testing.T) {
		t.Parallel()
		var plan map[string]any
		require.NoError(t, json.Unmarshal(first, &plan))
		plan["resource_changes"] = append(plan["resource_changes"].([]any),
			retryRC(svcBoundaryAdr, managedPolicyType, []string{"delete", "create"}, map[string]any{"arn": svcBoundaryARN}, map[string]any{"name": "boundary"}, map[string]any{"arn": true}))
		stream := retryStream(t) + retryHookID(svcBoundaryAdr, svcBoundaryARN) + "\n"
		got, reason := retryEligible(retryState(t), []byte(retryJSON(t, plan)), []byte(stream))
		require.Empty(t, reason)
		assert.Equal(t, map[string]string{retryPolicyAdr: retryNewARN}, got.Created)
	})

	t.Run("拒まれた作成に完了の記録もあれば、記録の矛盾として対象外", func(t *testing.T) {
		t.Parallel()
		_, reason := retryEligible(retryState(t), first, []byte(retryStream(t)+retryHook("apply_complete", retryAttachAdr, "create")+"\n"))
		assert.Equal(t, "拒否の対象か順を確かめられません", reason)
	})

	t.Run("付ける管理 policy の置換の作成の側が付与の開始より前に完了していれば、その ARN で付与を照らす", func(t *testing.T) {
		t.Parallel()
		replaced := strings.Replace(string(first), `"actions":["create"],"after":{"name":"x"}`, `"actions":["delete","create"],"after":{"name":"x"}`, 1)
		require.NotEqual(t, string(first), replaced)
		stream := strings.Replace(retryStream(t), retryHookID(retryPolicyAdr, retryNewARN),
			retryHook("apply_complete", retryPolicyAdr, "delete")+"\n"+retryHookID(retryPolicyAdr, retryNewARN), 1)
		got, reason := retryEligible(retryState(t), []byte(replaced), []byte(stream))
		require.Empty(t, reason)
		require.Len(t, got.Denials, 1)
		assert.Equal(t, retryNewARN, got.Denials[0].Request.ConditionValue)
	})

	// denyInline は、apply を行う role の inline policy を、role の作成に当たる明示の Deny を足す本文へ更新する変更です。
	denyInline := func(t *testing.T) any {
		t.Helper()
		after := svcDoc(t, svcRoleARN, svcBoundaryARN, map[string]any{"Effect": "Deny", "Action": "iam:CreateRole", "Resource": "*"})
		return retryRC(retryInlineAdr, inlinePolicyType, []string{"update"}, map[string]any{"policy": retryDoc(t, retryOldARN), "role": retryProfile},
			map[string]any{"policy": after, "role": retryProfile}, nil)
	}
	svcChanges := func(t *testing.T, extra ...any) []any {
		t.Helper()
		var plan map[string]any
		require.NoError(t, json.Unmarshal([]byte(svcFirstPlan(t, svcDoc(t, svcRoleARN, svcBoundaryARN))), &plan))
		return append(plan["resource_changes"].([]any), extra...)
	}
	inlineDone := retryHook("apply_start", retryInlineAdr, "update") + "\n" + retryHook("apply_complete", retryInlineAdr, "update") + "\n"

	t.Run("Allow を足した付与の後に、別の変更が同じ role に明示の Deny を足していれば、完了の順によらず対象外", func(t *testing.T) {
		t.Parallel()
		first := svcFirstPlan(t, "", svcChanges(t, denyInline(t))...)
		for name, stream := range map[string]string{
			"Deny が先に完了":        inlineDone + svcStream(t),
			"Deny が付与の後に完了":     svcStream(t, 0, 1, 2, 3) + inlineDone + svcStream(t, 4, 5, 6, 7, 8),
			"Deny が拒まれた操作の後に完了": svcStream(t) + inlineDone,
		} {
			_, reason := retryEligible(retryState(t), []byte(first), []byte(stream))
			assert.Equal(t, "変更後の policy の許可を評価できません", reason, name)
		}
	})

	t.Run("拒まれた自分への付与は根拠にせず、その付与を許した inline policy の更新で照らす", func(t *testing.T) {
		t.Parallel()
		allowSelf := func(arns ...string) string {
			return retryJSON(t, map[string]any{"Version": "2012-10-17", "Statement": []any{
				map[string]any{"Effect": "Allow", "Action": "iam:AttachRolePolicy", "Resource": svcProfileARN,
					"Condition": map[string]any{"ArnEquals": map[string]any{"iam:PolicyARN": arns}}},
			}})
		}
		changes := []any{
			retryRC(retryInlineAdr, inlinePolicyType, []string{"update"}, map[string]any{"policy": allowSelf(retryOldARN), "role": retryProfile},
				map[string]any{"policy": allowSelf(retryOldARN, svcPolicyARN), "role": retryProfile}, nil),
			retryRC(svcPolicyAdr, managedPolicyType, []string{"update"}, map[string]any{"arn": svcPolicyARN, "policy": svcKeysDoc(t)},
				map[string]any{"arn": svcPolicyARN, "policy": svcDoc(t, svcRoleARN, svcBoundaryARN)}, nil),
			retryRC(svcAttachAdr, attachmentType, []string{"create"}, nil, map[string]any{"role": retryProfile, "policy_arn": svcPolicyARN}, map[string]any{"id": true}),
		}
		plan := retryJSON(t, map[string]any{"resource_changes": changes, "configuration": retryConfig, "prior_state": retryPrior(append(svcPriorBase(t),
			retryRes(svcPolicyAdr, managedPolicyType, map[string]any{"arn": svcPolicyARN, "policy": svcKeysDoc(t)})))})
		deny := strings.NewReplacer("role "+retryRoleName, "role "+retryProfile).Replace(retrySDKDeny)
		stream := strings.Join([]string{
			retryHook("apply_start", retryInlineAdr, "update"),
			retryHook("apply_complete", retryInlineAdr, "update"),
			retryHook("apply_start", svcPolicyAdr, "update"),
			retryHook("apply_complete", svcPolicyAdr, "update"),
			retryHook("apply_start", svcAttachAdr, "create"),
			retryHook("apply_errored", svcAttachAdr, "create"),
			retryDiag(t, svcAttachAdr, deny),
		}, "\n") + "\n"
		got, reason := retryEligible(retryState(t), []byte(plan), []byte(stream))
		require.Empty(t, reason)
		require.Len(t, got.Grants, 1)
		assert.Equal(t, retryInlineAdr, got.Grants[0].Address)
		assert.Equal(t, []retryDenial{{Address: svcAttachAdr, Request: retryRequest{Action: attachAction, Resource: svcProfileARN, ConditionKey: policyARNKey,
			ConditionValue: svcPolicyARN}, TargetRole: retryProfile, Grant: retryInlineAdr}}, got.Denials)
	})

	t.Run("同じ ARN に置換した付いている管理 policy の置換前の本文が既に要求を許していれば、対象外", func(t *testing.T) {
		t.Parallel()
		doc := svcDoc(t, svcRoleARN, svcBoundaryARN)
		var plan map[string]any
		require.NoError(t, json.Unmarshal([]byte(svcFirstPlan(t, doc)), &plan))
		plan["resource_changes"].([]any)[0].(map[string]any)["change"].(map[string]any)["actions"] = []string{"delete", "create"}
		plan["prior_state"] = retryPrior(append(svcPriorBase(t),
			retryRes(svcPolicyAdr, managedPolicyType, map[string]any{"arn": svcPolicyARN, "policy": doc}),
			retryRes(retryModule+`aws_iam_role_policy_attachments_exclusive.this["apply-identity"]`, exclusiveType,
				map[string]any{"role_name": retryProfile, "policy_arns": []any{svcPolicyARN}})))
		stream := retryHook("apply_complete", svcPolicyAdr, "delete") + "\n" + svcStream(t)
		_, reason := retryEligible(retryState(t), []byte(retryJSON(t, plan)), []byte(stream))
		assert.Equal(t, "拒まれた操作は、権限の変更の前から許されています", reason)
	})

	t.Run("boundary の式が each.key に関数を掛けていれば、同じ key の instance と結ばず対象外", func(t *testing.T) {
		t.Parallel()
		s := retryState(t)
		s.Dir = retryWriteSource(t, t.TempDir(), strings.Replace(retrySourceHCL, "[each.key]", "[upper(each.key)]", 1))
		_, reason := retryEligible(s, []byte(svcFirstPlan(t, svcDoc(t, svcRoleARN, svcBoundaryARN))), []byte(svcStream(t)))
		assert.Equal(t, "条件の値を初回の plan と apply の記録から決められません", reason)
	})

	t.Run("module の HCL を読めなければ、参照を結ばず対象外", func(t *testing.T) {
		t.Parallel()
		s := retryState(t)
		s.Dir = t.TempDir()
		_, reason := retryEligible(s, first, []byte(retryStream(t)))
		assert.Equal(t, "条件の値を初回の plan と apply の記録から決められません", reason)
	})
}

// retryParsePlan は、plan の JSON を読みます。
func retryParsePlan(t *testing.T, raw string) retryPlan {
	t.Helper()
	var p retryPlan
	require.NoError(t, json.Unmarshal([]byte(raw), &p))
	p.dir = retrySourceDir(t)
	return p
}

func Test_retryChange_actions(t *testing.T) {
	t.Parallel()
	var rc retryChange
	rc.Change.Actions = []string{"delete", "create"}
	assert.Equal(t, "delete,create", rc.actions())
	assert.Empty(t, retryChange{}.actions())
}

func Test_retryChange_moved(t *testing.T) {
	t.Parallel()
	assert.False(t, retryChange{Address: "a"}.moved())
	assert.False(t, retryChange{Address: "a", PreviousAddress: "a"}.moved())
	assert.True(t, retryChange{Address: "a", PreviousAddress: "b"}.moved())
	var imported retryChange
	imported.Change.Importing = json.RawMessage(`{"id":"x"}`)
	assert.True(t, imported.moved())
}

func Test_retryChange_unknownAt(t *testing.T) {
	t.Parallel()
	var rc retryChange
	assert.False(t, rc.unknownAt("a"), "after_unknown が無ければ決まっている")
	rc.Change.AfterUnknown = map[string]any{"a": true, "b": false, "c": map[string]any{"d": true}}
	assert.True(t, rc.unknownAt("a"))
	assert.False(t, rc.unknownAt("b"))
	assert.False(t, rc.unknownAt("c"), "入れ子の未確定は最上位の未確定ではない")
	rc.Change.AfterUnknown = true
	assert.True(t, rc.unknownAt("x"), "object 全体が未確定なら、どの引数も未確定")
}

func Test_retryPlan_change(t *testing.T) {
	t.Parallel()
	p := retryParsePlan(t, retryFirstPlan(t))
	got, ok := p.change(retryAttachAdr)
	require.True(t, ok)
	assert.Equal(t, attachmentType, got.Type)
	_, ok = p.change("x")
	assert.False(t, ok)
}

func Test_retryPlan_state(t *testing.T) {
	t.Parallel()
	state := retryParsePlan(t, retryFirstPlan(t)).state()
	assert.Len(t, state, 2)
	assert.Equal(t, roleType, state[retryRoleAdr].Type)
	assert.Empty(t, retryPlan{}.state(), "prior_state が無ければ空")
}

func Test_hookOnce(t *testing.T) {
	t.Parallel()
	hooks := []applyHook{{Action: "delete", Index: 1}, {Action: "create", ID: "x", Index: 2}}
	got, ok := hookOnce(hooks, "create")
	require.True(t, ok)
	assert.Equal(t, applyHook{Action: "create", ID: "x", Index: 2}, got)
	_, ok = hookOnce(hooks, "update")
	assert.False(t, ok, "無ければ決めない")
	_, ok = hookOnce(append(hooks, applyHook{Action: "create", Index: 3}), "create")
	assert.False(t, ok, "2つあれば決めない")
}

func Test_retryCreated(t *testing.T) {
	t.Parallel()
	rc := func(address, typ string, actions ...string) retryChange {
		var c retryChange
		c.Address, c.Mode, c.Type, c.Change.Actions = address, "managed", typ, actions
		return c
	}
	plan := retryPlan{ResourceChanges: []retryChange{
		rc("p", managedPolicyType, "delete", "create"),
		rc("q", managedPolicyType, "delete", "create"),
		rc("c", managedPolicyType, "create"),
		rc("d", managedPolicyType, "create"),
		rc("n", managedPolicyType, "create"),
		rc("r", roleType, "create"),
	}}
	ev := applyEvents{Completed: map[string][]applyHook{
		"p": {{Action: "delete"}, {Action: "create", ID: "arn:p"}},
		"q": {{Action: "create", ID: "arn:q"}},
		"c": {{Action: "create", ID: "arn:c"}},
		"d": {{Action: "create", ID: "arn:d"}, {Action: "delete"}},
		"n": {{Action: "create", ID: "not-arn"}},
		"r": {{Action: "create", ID: "arn:r"}},
	}}
	assert.Equal(t, map[string]string{"p": "arn:p", "c": "arn:c"}, retryCreated(plan, ev),
		"plan の actions に合う完了の記録を持つ管理 policy の ARN だけを取る")
}

func Test_retryGrants(t *testing.T) {
	t.Parallel()

	t.Run("自分への付与を集め、完了の行の順を付ける", func(t *testing.T) {
		t.Parallel()
		p := retryParsePlan(t, svcFirstPlan(t, svcDoc(t, svcRoleARN, svcBoundaryARN)))
		got, reason := retryGrants(p, p.state(), parseApplyEvents([]byte(svcStream(t))), retryProfile)
		require.Empty(t, reason)
		require.Len(t, got, 1)
		assert.Equal(t, 4, got[0].Done)
	})

	t.Run("付ける管理 policy の作成の記録が無いのに付与が完了していれば、記録の矛盾として理由を返す", func(t *testing.T) {
		t.Parallel()
		p := retryParsePlan(t, svcFirstPlan(t, svcDoc(t, svcRoleARN, svcBoundaryARN)))
		_, reason := retryGrants(p, p.state(), parseApplyEvents([]byte(svcStream(t, 2, 3))), retryProfile)
		assert.Equal(t, "自分への付与の完了の記録が、付ける管理 policy の作成の完了の記録と合いません", reason)
	})

	t.Run("付与の完了が付ける管理 policy の作成の完了より前なら、記録の矛盾として理由を返す", func(t *testing.T) {
		t.Parallel()
		p := retryParsePlan(t, svcFirstPlan(t, svcDoc(t, svcRoleARN, svcBoundaryARN)))
		_, reason := retryGrants(p, p.state(), parseApplyEvents([]byte(svcStream(t, 2, 3, 0, 1))), retryProfile)
		assert.Equal(t, "自分への付与の完了の記録が、付ける管理 policy の作成の完了の記録と合いません", reason)
	})

	t.Run("移動を伴う変更と、apply を行う role が分からないときは集めない", func(t *testing.T) {
		t.Parallel()
		p := retryParsePlan(t, retryFirstPlan(t))
		_, reason := retryGrants(p, p.state(), applyEvents{}, "")
		assert.Equal(t, "初回の plan が apply を行う role の権限を変えていません", reason)
		p.ResourceChanges[0].PreviousAddress = "x"
		_, reason = retryGrants(p, p.state(), applyEvents{}, retryProfile)
		assert.Equal(t, "初回の plan が apply を行う role の権限を変えていません", reason)
	})

	t.Run("自分の権限に触れる変更の本文を読めなければ理由を返す", func(t *testing.T) {
		t.Parallel()
		p := retryParsePlan(t, retryFirstPlan(t))
		p.ResourceChanges[0].Change.After = map[string]any{"role": retryProfile}
		_, reason := retryGrants(p, p.state(), applyEvents{}, retryProfile)
		assert.Equal(t, "apply を行う role の inline policy の文書が初回の plan で決まっていません", reason)
	})
}

func Test_retryInlineGrant(t *testing.T) {
	t.Parallel()
	rc := func(actions []string, role, before, after any) retryChange {
		var c retryChange
		c.Address, c.Change.Actions = retryInlineAdr, actions
		c.Change.Before = map[string]any{"policy": before, "role": role}
		c.Change.After = map[string]any{"policy": after, "role": role}
		return c
	}
	oldDoc, newDoc := retryDoc(t, retryOldARN), retryDoc(t, retryOldARN, retryNewARN)

	t.Run("本文を変える更新は、変更前後の本文を持つ", func(t *testing.T) {
		t.Parallel()
		got, ok, reason := retryInlineGrant(rc([]string{"update"}, retryProfile, oldDoc, newDoc), retryProfile)
		require.True(t, ok)
		require.Empty(t, reason)
		assert.Equal(t, retryGrant{Kind: grantInline, Address: retryInlineAdr, Role: retryProfile, Before: oldDoc, After: newDoc}, got)
	})

	t.Run("作成は変更前の本文を空にする", func(t *testing.T) {
		t.Parallel()
		got, ok, _ := retryInlineGrant(rc([]string{"create"}, retryProfile, nil, newDoc), retryProfile)
		require.True(t, ok)
		assert.Empty(t, got.Before)
	})

	for name, c := range map[string]retryChange{
		"別の role の inline policy は変更にしない": rc([]string{"update"}, "other", oldDoc, newDoc),
		"本文が空白と鍵の順だけ違う更新は変更にしない":          rc([]string{"update"}, retryProfile, oldDoc, " "+oldDoc),
		"置換は変更にしない":                       rc([]string{"delete", "create"}, retryProfile, oldDoc, newDoc),
		"削除は変更にしない":                       rc([]string{"delete"}, retryProfile, oldDoc, nil),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, ok, reason := retryInlineGrant(c, retryProfile)
			assert.False(t, ok)
			assert.Empty(t, reason)
		})
	}

	t.Run("変更後の本文が決まっていなければ理由を返す", func(t *testing.T) {
		t.Parallel()
		_, ok, reason := retryInlineGrant(rc([]string{"update"}, retryProfile, oldDoc, nil), retryProfile)
		assert.False(t, ok)
		assert.NotEmpty(t, reason)
	})
}

// svcAttachDone は、払い出しの管理 policy の作成と、その付与の完了の記録です。
func svcAttachDone(t *testing.T) applyEvents {
	t.Helper()
	return parseApplyEvents([]byte(svcStream(t, 1, 3)))
}

func Test_retryAttachGrant(t *testing.T) {
	t.Parallel()
	doc := svcDoc(t, svcRoleARN, svcBoundaryARN)

	t.Run("完了していない付与は、拒まれていても変更にしない", func(t *testing.T) {
		t.Parallel()
		p := retryParsePlan(t, svcFirstPlan(t, doc))
		rc, _ := p.change(svcAttachAdr)
		_, ok, reason := retryAttachGrant(p, p.state(), parseApplyEvents([]byte(svcStream(t, 0, 1, 2))), rc, retryProfile)
		assert.False(t, ok)
		assert.Empty(t, reason)
	})

	t.Run("付与の完了の記録が2つあれば理由を返す", func(t *testing.T) {
		t.Parallel()
		p := retryParsePlan(t, svcFirstPlan(t, doc))
		rc, _ := p.change(svcAttachAdr)
		_, ok, reason := retryAttachGrant(p, p.state(), parseApplyEvents([]byte(svcStream(t, 1, 3, 3))), rc, retryProfile)
		assert.False(t, ok)
		assert.Equal(t, "自分への付与の完了の記録が矛盾します", reason)
	})

	t.Run("付ける管理 policy の置換の作成の側の完了の記録から ARN を取る", func(t *testing.T) {
		t.Parallel()
		p := retryParsePlan(t, svcFirstPlan(t, doc))
		p.ResourceChanges[0].Change.Actions = []string{"create", "delete"}
		rc, _ := p.change(svcAttachAdr)
		got, ok, reason := retryAttachGrant(p, p.state(), svcAttachDone(t), rc, retryProfile)
		require.True(t, ok)
		require.Empty(t, reason)
		assert.Equal(t, svcPolicyARN, got.PolicyARN)
	})

	t.Run("ARN が未確定なら、参照から結んだ作成する管理 policy の本文と、作成の記録の ARN を持つ", func(t *testing.T) {
		t.Parallel()
		p := retryParsePlan(t, svcFirstPlan(t, doc))
		rc, _ := p.change(svcAttachAdr)
		got, ok, reason := retryAttachGrant(p, p.state(), parseApplyEvents([]byte(svcStream(t))), rc, retryProfile)
		require.True(t, ok)
		require.Empty(t, reason)
		assert.Equal(t, retryGrant{Kind: grantAttach, Address: svcAttachAdr, Role: retryProfile, Policy: svcPolicyAdr, PolicyARN: svcPolicyARN, After: doc}, got)
	})

	// known は、ARN が決まった付与と、その ARN の管理 policy を prior_state に持つ plan です。
	known := func(t *testing.T, policyChange string, attached bool) retryPlan {
		t.Helper()
		prior := append(svcPriorBase(t), retryRes(svcPolicyAdr, managedPolicyType, map[string]any{"arn": svcPolicyARN, "policy": doc}))
		if attached {
			prior = append(prior, retryRes(retryModule+"aws_iam_role_policy_attachments_exclusive.this[\"apply-identity\"]", exclusiveType,
				map[string]any{"role_name": retryProfile, "policy_arns": []any{svcPolicyARN}}))
		}
		changes := []any{retryRC(svcAttachAdr, attachmentType, []string{"create"}, nil, map[string]any{"role": retryProfile, "policy_arn": svcPolicyARN}, nil)}
		if policyChange != "" {
			changes = append(changes, retryRC(svcPolicyAdr, managedPolicyType, []string{policyChange}, nil, nil, nil))
		}
		return retryParsePlan(t, retryJSON(t, map[string]any{"resource_changes": changes, "prior_state": retryPrior(prior)}))
	}

	t.Run("ARN が決まっていれば、prior_state のその ARN の管理 policy の本文を持つ", func(t *testing.T) {
		t.Parallel()
		p := known(t, "no-op", false)
		got, ok, reason := retryAttachGrant(p, p.state(), svcAttachDone(t), p.ResourceChanges[0], retryProfile)
		require.True(t, ok)
		require.Empty(t, reason)
		assert.Equal(t, retryGrant{Kind: grantAttach, Address: svcAttachAdr, Role: retryProfile, Policy: svcPolicyAdr, PolicyARN: svcPolicyARN, After: doc}, got)
	})

	t.Run("既に付いている組の付与は、prior_state の本文を変更前の本文にする", func(t *testing.T) {
		t.Parallel()
		p := known(t, "", true)
		got, ok, reason := retryAttachGrant(p, p.state(), svcAttachDone(t), p.ResourceChanges[0], retryProfile)
		require.True(t, ok)
		require.Empty(t, reason)
		assert.Equal(t, doc, got.Before)
		assert.Equal(t, doc, got.After)
	})

	t.Run("同じ ARN に置換した管理 policy が既に付いていれば、置換前の本文を変更前の本文にする", func(t *testing.T) {
		t.Parallel()
		p := retryParsePlan(t, svcFirstPlan(t, doc))
		p.ResourceChanges[0].Change.Actions = []string{"delete", "create"}
		p.PriorState.Values.RootModule.ChildModules[0].Resources = append(p.PriorState.Values.RootModule.ChildModules[0].Resources,
			retryStateResource{Address: svcPolicyAdr, Mode: "managed", Type: managedPolicyType, Values: map[string]any{"arn": svcPolicyARN, "policy": svcKeysDoc(t)}},
			retryStateResource{Address: svcAttachAdr, Mode: "managed", Type: attachmentType, Values: map[string]any{"role": retryProfile, "policy_arn": svcPolicyARN}})
		rc, _ := p.change(svcAttachAdr)
		ev := parseApplyEvents([]byte(retryHook("apply_complete", svcPolicyAdr, "delete") + "\n" + svcStream(t, 1, 3)))
		got, ok, reason := retryAttachGrant(p, p.state(), ev, rc, retryProfile)
		require.True(t, ok)
		require.Empty(t, reason)
		assert.Equal(t, svcKeysDoc(t), got.Before)
	})

	t.Run("作成だけの管理 policy に削除の完了の記録もあれば理由を返す", func(t *testing.T) {
		t.Parallel()
		p := retryParsePlan(t, svcFirstPlan(t, doc))
		rc, _ := p.change(svcAttachAdr)
		ev := parseApplyEvents([]byte(retryHook("apply_complete", svcPolicyAdr, "delete") + "\n" + svcStream(t, 1, 3)))
		_, ok, reason := retryAttachGrant(p, p.state(), ev, rc, retryProfile)
		assert.False(t, ok)
		assert.Equal(t, "自分への付与の完了の記録が、付ける管理 policy の作成の完了の記録と合いません", reason)
	})

	t.Run("付ける管理 policy を初回に変えるなら理由を返す", func(t *testing.T) {
		t.Parallel()
		p := known(t, "update", false)
		_, ok, reason := retryAttachGrant(p, p.state(), svcAttachDone(t), p.ResourceChanges[0], retryProfile)
		assert.False(t, ok)
		assert.NotEmpty(t, reason)
	})

	t.Run("ARN の管理 policy が prior_state に無ければ理由を返す", func(t *testing.T) {
		t.Parallel()
		p := known(t, "", false)
		p.ResourceChanges[0].Change.After["policy_arn"] = "arn:aws:iam::aws:policy/ReadOnlyAccess"
		_, ok, reason := retryAttachGrant(p, p.state(), svcAttachDone(t), p.ResourceChanges[0], retryProfile)
		assert.False(t, ok)
		assert.NotEmpty(t, reason)
	})

	t.Run("別の role への付与は変更にしない", func(t *testing.T) {
		t.Parallel()
		p := retryParsePlan(t, retryFirstPlan(t))
		rc, _ := p.change(retryAttachAdr)
		_, ok, reason := retryAttachGrant(p, p.state(), svcAttachDone(t), rc, retryProfile)
		assert.False(t, ok)
		assert.Empty(t, reason)
	})

	t.Run("参照先が初回に作る管理 policy でなければ理由を返す", func(t *testing.T) {
		t.Parallel()
		p := retryParsePlan(t, svcFirstPlan(t, doc))
		p.ResourceChanges[0].Change.Actions = []string{"update"}
		rc, _ := p.change(svcAttachAdr)
		_, ok, reason := retryAttachGrant(p, p.state(), svcAttachDone(t), rc, retryProfile)
		assert.False(t, ok)
		assert.Equal(t, "自分に付ける管理 policy を初回の plan の参照から決められません", reason)
	})

	t.Run("ARN が null に決まっていれば理由を返す", func(t *testing.T) {
		t.Parallel()
		p := retryParsePlan(t, svcFirstPlan(t, doc))
		rc, _ := p.change(svcAttachAdr)
		rc.Change.AfterUnknown = map[string]any{}
		_, ok, reason := retryAttachGrant(p, p.state(), svcAttachDone(t), rc, retryProfile)
		assert.False(t, ok)
		assert.Equal(t, "自分に付ける管理 policy を初回の plan の参照から決められません", reason)
	})

	t.Run("作成する管理 policy の本文が決まっていなければ理由を返す", func(t *testing.T) {
		t.Parallel()
		p := retryParsePlan(t, svcFirstPlan(t, doc))
		p.ResourceChanges[0].Change.After = map[string]any{"name": "service"}
		rc, _ := p.change(svcAttachAdr)
		_, ok, reason := retryAttachGrant(p, p.state(), svcAttachDone(t), rc, retryProfile)
		assert.False(t, ok)
		assert.Equal(t, "自分に付ける管理 policy の文書が初回の plan で決まっていません", reason)
	})
}

func Test_retryPolicyGrant(t *testing.T) {
	t.Parallel()
	before, after := svcKeysDoc(t), svcDoc(t, svcRoleARN, svcBoundaryARN)

	t.Run("付いている管理 policy の本文の更新は、変更前後の本文を持つ", func(t *testing.T) {
		t.Parallel()
		p := retryParsePlan(t, svcPolicyUpdatePlan(t, before, after))
		got, ok, reason := retryPolicyGrant(p, p.state(), p.ResourceChanges[0], retryProfile)
		require.True(t, ok)
		require.Empty(t, reason)
		assert.Equal(t, retryGrant{Kind: grantPolicy, Address: svcPolicyAdr, Role: retryProfile, Policy: svcPolicyAdr, PolicyARN: svcPolicyARN, Before: before, After: after}, got)
	})

	t.Run("付いていない管理 policy の更新は変更にしない", func(t *testing.T) {
		t.Parallel()
		p := retryParsePlan(t, svcPolicyUpdatePlan(t, before, after))
		_, ok, reason := retryPolicyGrant(p, p.state(), p.ResourceChanges[0], "other")
		assert.False(t, ok)
		assert.Empty(t, reason)
	})

	t.Run("同じ plan で付与を外すなら変更にしない", func(t *testing.T) {
		t.Parallel()
		p := retryParsePlan(t, svcPolicyUpdatePlan(t, before, after))
		var detach retryChange
		detach.Address, detach.Mode, detach.Type, detach.Change.Actions = svcAttachAdr, "managed", attachmentType, []string{"delete"}
		p.ResourceChanges = append(p.ResourceChanges, detach)
		_, ok, reason := retryPolicyGrant(p, p.state(), p.ResourceChanges[0], retryProfile)
		assert.False(t, ok)
		assert.Empty(t, reason)
	})

	t.Run("ARN が変わる更新は変更にしない", func(t *testing.T) {
		t.Parallel()
		p := retryParsePlan(t, svcPolicyUpdatePlan(t, before, after))
		p.ResourceChanges[0].Change.After["arn"] = retryNewARN
		_, ok, _ := retryPolicyGrant(p, p.state(), p.ResourceChanges[0], retryProfile)
		assert.False(t, ok)
	})

	t.Run("変更後の本文が決まっていなければ理由を返す", func(t *testing.T) {
		t.Parallel()
		p := retryParsePlan(t, svcPolicyUpdatePlan(t, before, after))
		delete(p.ResourceChanges[0].Change.After, "policy")
		_, ok, reason := retryPolicyGrant(p, p.state(), p.ResourceChanges[0], retryProfile)
		assert.False(t, ok)
		assert.NotEmpty(t, reason)
	})
}

func Test_retryAttachmentKept(t *testing.T) {
	t.Parallel()
	exclusive := retryModule + `aws_iam_role_policy_attachments_exclusive.this["apply-identity"]`
	state := map[string]retryStateResource{exclusive: {Mode: "managed", Type: exclusiveType,
		Values: map[string]any{"role_name": retryProfile, "policy_arns": []any{svcPolicyARN}}}}
	plan := func(actions []string, after map[string]any) retryPlan {
		var c retryChange
		c.Address, c.Mode, c.Type, c.Change.Actions, c.Change.After = exclusive, "managed", exclusiveType, actions, after
		return retryPlan{ResourceChanges: []retryChange{c}}
	}
	assert.True(t, retryAttachmentKept(retryPlan{}, state, retryProfile, svcPolicyARN), "変更が無ければ保つ")
	assert.True(t, retryAttachmentKept(plan([]string{"no-op"}, nil), state, retryProfile, svcPolicyARN))
	assert.True(t, retryAttachmentKept(plan([]string{"update"}, map[string]any{"role_name": retryProfile, "policy_arns": []any{svcPolicyARN, retryNewARN}}), state, retryProfile, svcPolicyARN))
	assert.False(t, retryAttachmentKept(plan([]string{"update"}, map[string]any{"role_name": retryProfile, "policy_arns": []any{retryNewARN}}), state, retryProfile, svcPolicyARN))
	assert.False(t, retryAttachmentKept(plan([]string{"delete"}, nil), state, retryProfile, svcPolicyARN))
	assert.False(t, retryAttachmentKept(retryPlan{}, state, "other", svcPolicyARN), "付いていなければ false")
}

func Test_roleHasPolicy(t *testing.T) {
	t.Parallel()
	state := map[string]retryStateResource{
		"a": {Mode: "managed", Type: attachmentType, Values: map[string]any{"role": retryProfile, "policy_arn": svcPolicyARN}},
		"e": {Mode: "managed", Type: exclusiveType, Values: map[string]any{"role_name": retryProfile, "policy_arns": []any{svcPolicyARN}}},
		"o": {Mode: "managed", Type: attachmentType, Values: map[string]any{"role": "other", "policy_arn": svcPolicyARN}},
		"d": {Mode: "data", Type: attachmentType, Values: map[string]any{"role": retryProfile, "policy_arn": svcPolicyARN}},
	}
	assert.Equal(t, []string{"a", "e"}, roleHasPolicy(state, retryProfile, svcPolicyARN))
	assert.Empty(t, roleHasPolicy(state, retryProfile, retryNewARN))
	assert.Empty(t, roleHasPolicy(state, "", svcPolicyARN))
}

func Test_retryPoliciesByARN(t *testing.T) {
	t.Parallel()
	state := map[string]retryStateResource{
		"b": {Mode: "managed", Type: managedPolicyType, Values: map[string]any{"arn": svcPolicyARN}},
		"a": {Mode: "managed", Type: managedPolicyType, Values: map[string]any{"arn": svcPolicyARN}},
		"r": {Mode: "managed", Type: roleType, Values: map[string]any{"arn": svcPolicyARN}},
	}
	assert.Equal(t, []string{"a", "b"}, retryPoliciesByARN(state, svcPolicyARN))
	assert.Empty(t, retryPoliciesByARN(state, retryNewARN))
}

func Test_retryDenyMatches(t *testing.T) {
	t.Parallel()
	attach := map[string]string{"kind": "iam-deny", "service": "IAM", "operation": "AttachRolePolicy", "status": "403", "code": "AccessDenied",
		"action": "iam:AttachRolePolicy", "reason": "implicit:identity-based"}
	create := map[string]string{"kind": "iam-deny", "service": "IAM", "operation": "CreateRole", "status": "403", "code": "AccessDenied",
		"action": "iam:CreateRole", "reason": "implicit:identity-based"}
	createPolicy := map[string]string{"kind": "iam-deny", "service": "IAM", "operation": "CreatePolicy", "status": "403", "code": "AccessDenied",
		"action": "iam:CreatePolicy", "reason": "implicit:identity-based"}

	t.Run("付与と role と管理 policy の作成の、identity-based の Allow の欠けによる 403 だけを受ける", func(t *testing.T) {
		t.Parallel()
		assert.True(t, retryDenyMatches(attach))
		assert.True(t, retryDenyMatches(create))
		assert.True(t, retryDenyMatches(createPolicy))
	})

	for name, change := range map[string][2]string{
		"permissions boundary の拒否は受けない": {"reason", "implicit:permissions-boundary"},
		"明示の Deny は受けない":                {"reason", "explicit:identity-based"},
		"Action に対応しない operation は受けない": {"operation", "PutRolePolicy"},
		"扱わない Action は受けない":             {"action", "iam:PutRolePolicy"},
		"AccessDenied でない code は受けない":   {"code", "NoSuchEntity"},
		"403 でない status は受けない":          {"status", "400"},
		"理由が欠ければ受けない":                   {"reason", ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			fields := map[string]string{}
			for k, v := range attach {
				fields[k] = v
			}
			fields[change[0]] = change[1]
			assert.False(t, retryDenyMatches(fields))
		})
	}
}

func Test_rawNull(t *testing.T) {
	t.Parallel()
	assert.True(t, rawNull(nil))
	assert.True(t, rawNull(json.RawMessage(" null ")))
	assert.False(t, rawNull(json.RawMessage(`{}`)))
}

func Test_listHas(t *testing.T) {
	t.Parallel()
	assert.True(t, listHas([]any{"a", "b"}, "b"))
	assert.False(t, listHas([]any{"a"}, "b"))
	assert.False(t, listHas("b", "b"), "配列でなければ持たない")
}

func Test_retryDenialOf(t *testing.T) {
	t.Parallel()
	p := retryParsePlan(t, svcFirstPlan(t, svcDoc(t, svcRoleARN, svcBoundaryARN)))
	ev := parseApplyEvents([]byte(svcStream(t)))
	grants, reason := retryGrants(p, p.state(), ev, retryProfile)
	require.Empty(t, reason)
	deny := ev.Denies[0]

	t.Run("拒否を、開始より前に完了した Allow を足す変更に結ぶ", func(t *testing.T) {
		t.Parallel()
		got, reason := retryDenialOf(p, p.state(), ev, retryProfile, grants, deny)
		require.Empty(t, reason)
		assert.Equal(t, svcAttachAdr, got.Grant)
		assert.Equal(t, svcBoundaryAdr, got.ValueRef)
	})

	t.Run("operation が Action に対応しなければ理由を返す", func(t *testing.T) {
		t.Parallel()
		d := applyDeny{Address: deny.Address, Fields: map[string]string{}, Index: deny.Index}
		for k, v := range deny.Fields {
			d.Fields[k] = v
		}
		d.Fields["operation"] = "AttachRolePolicy"
		_, reason := retryDenialOf(p, p.state(), ev, retryProfile, grants, d)
		assert.Equal(t, "扱える操作の、identity-based policy の Allow の欠けによる拒否でない error があります", reason)
	})

	t.Run("拒まれた resource が Action の型の作成でなければ理由を返す", func(t *testing.T) {
		t.Parallel()
		q := retryParsePlan(t, svcFirstPlan(t, svcDoc(t, svcRoleARN, svcBoundaryARN)))
		q.ResourceChanges[3].Change.Actions = []string{"update"}
		_, reason := retryDenialOf(q, q.state(), ev, retryProfile, grants, deny)
		assert.Equal(t, "拒まれた resource が、拒まれた操作に当たる作成ではありません", reason)
	})

	t.Run("拒まれた作成の resource の型だけが Action に対応しなければ理由を返す", func(t *testing.T) {
		t.Parallel()
		q := retryParsePlan(t, svcFirstPlan(t, svcDoc(t, svcRoleARN, svcBoundaryARN)))
		require.Equal(t, svcRoleAdr, q.ResourceChanges[3].Address)
		q.ResourceChanges[3].Type = attachmentType
		_, reason := retryDenialOf(q, q.state(), ev, retryProfile, grants, deny)
		assert.Equal(t, "拒まれた resource が、拒まれた操作に当たる作成ではありません", reason)
	})

	t.Run("Allow を足す変更が先にあっても、別の変更の前の本文が既に要求を許していれば理由を返す", func(t *testing.T) {
		t.Parallel()
		others := append(slices.Clone(grants), retryGrant{Kind: grantInline, Address: retryInlineAdr, Role: retryProfile, Done: 1,
			Before: svcDoc(t, svcRoleARN, svcBoundaryARN), After: svcDoc(t, svcRoleARN, svcBoundaryARN)})
		_, reason := retryDenialOf(p, p.state(), ev, retryProfile, others, deny)
		assert.Equal(t, "拒まれた操作は、権限の変更の前から許されています", reason)
	})

	t.Run("Allow を足す変更が先にあっても、別の変更の前の本文を評価できなければ理由を返す", func(t *testing.T) {
		t.Parallel()
		others := append(slices.Clone(grants), retryGrant{Kind: grantInline, Address: retryInlineAdr, Role: retryProfile, Done: 1, Before: "{", After: svcKeysDoc(t)})
		_, reason := retryDenialOf(p, p.state(), ev, retryProfile, others, deny)
		assert.Equal(t, "変更前の policy の許可を評価できません", reason)
	})

	t.Run("Allow を足す変更が無ければ理由を返す", func(t *testing.T) {
		t.Parallel()
		_, reason := retryDenialOf(p, p.state(), ev, retryProfile, nil, deny)
		assert.Equal(t, "拒まれた操作の開始より前に、その要求への Allow を足した権限の変更が完了していません", reason)
	})
}

func Test_retryRequestOf(t *testing.T) {
	t.Parallel()

	t.Run("管理 policy の作成は、apply を行う role のアカウントと path と名前の ARN だけを要求にし、条件の値を持たない", func(t *testing.T) {
		t.Parallel()
		q := retryParsePlan(t, pbFirstPlan(t, pbDoc(t, nil)))
		rc, _ := q.change(pbBoundaryAdr)
		rc.Change.After = map[string]any{"name": pbBoundaryName, "path": "/ci/"}
		got, ref, reason := retryRequestOf(q, q.state(), parseApplyEvents([]byte(pbStream(t))), retryProfile, rc, createPolicyAction, 2)
		require.Empty(t, reason)
		assert.Equal(t, retryRequest{Action: createPolicyAction, Resource: "arn:aws:iam::123456789012:policy/ci/" + pbBoundaryName}, got)
		assert.Empty(t, ref)
	})

	t.Run("作る管理 policy の名前が決まっていなければ理由を返す", func(t *testing.T) {
		t.Parallel()
		q := retryParsePlan(t, pbFirstPlan(t, pbDoc(t, nil)))
		rc, _ := q.change(pbBoundaryAdr)
		rc.Change.After = map[string]any{"path": "/"}
		got, ref, reason := retryRequestOf(q, q.state(), parseApplyEvents([]byte(pbStream(t))), retryProfile, rc, createPolicyAction, 2)
		assert.Equal(t, "作る管理 policy の ARN を初回の plan で決められません", reason)
		assert.Equal(t, retryRequest{}, got)
		assert.Empty(t, ref)
	})
	p := retryParsePlan(t, svcFirstPlan(t, svcDoc(t, svcRoleARN, svcBoundaryARN)))
	ev := parseApplyEvents([]byte(svcStream(t)))
	role, _ := p.change(svcRoleAdr)

	t.Run("role の作成は、apply を行う role のアカウントと path と名前の ARN と、作成の記録の boundary を要求にする", func(t *testing.T) {
		t.Parallel()
		got, ref, reason := retryRequestOf(p, p.state(), ev, retryProfile, role, createRoleAction, 7)
		require.Empty(t, reason)
		assert.Equal(t, retryRequest{Action: createRoleAction, Resource: svcRoleARN, ConditionKey: boundaryKey, ConditionValue: svcBoundaryARN}, got)
		assert.Equal(t, svcBoundaryAdr, ref)
	})

	t.Run("path を ARN に入れる", func(t *testing.T) {
		t.Parallel()
		rc := role
		rc.Change.After = map[string]any{"name": svcRoleName, "path": "/ci/", "permissions_boundary": svcBoundaryARN}
		got, ref, reason := retryRequestOf(p, p.state(), ev, retryProfile, rc, createRoleAction, 7)
		require.Empty(t, reason)
		assert.Equal(t, "arn:aws:iam::123456789012:role/ci/"+svcRoleName, got.Resource)
		assert.Empty(t, ref, "boundary が決まっていれば参照を結ばない")
	})

	t.Run("boundary の置換の作成の側の完了の記録を取る", func(t *testing.T) {
		t.Parallel()
		q := retryParsePlan(t, svcFirstPlan(t, svcDoc(t, svcRoleARN, svcBoundaryARN)))
		q.ResourceChanges[2].Change.Actions = []string{"delete", "create"}
		replaced := parseApplyEvents([]byte(strings.Replace(svcStream(t), retryHookID(svcBoundaryAdr, svcBoundaryARN),
			retryHook("apply_complete", svcBoundaryAdr, "delete")+"\n"+retryHookID(svcBoundaryAdr, svcBoundaryARN), 1)))
		got, ref, reason := retryRequestOf(q, q.state(), replaced, retryProfile, role, createRoleAction, 8)
		require.Empty(t, reason)
		assert.Equal(t, svcBoundaryARN, got.ConditionValue)
		assert.Equal(t, svcBoundaryAdr, ref)
	})

	t.Run("削除が先の置換に削除の完了の記録が無ければ理由を返す", func(t *testing.T) {
		t.Parallel()
		q := retryParsePlan(t, svcFirstPlan(t, svcDoc(t, svcRoleARN, svcBoundaryARN)))
		q.ResourceChanges[2].Change.Actions = []string{"delete", "create"}
		_, _, reason := retryRequestOf(q, q.state(), ev, retryProfile, role, createRoleAction, 7)
		assert.Equal(t, "条件の値を初回の plan と apply の記録から決められません", reason)
	})

	t.Run("作成だけの boundary に削除の完了の記録もあれば理由を返す", func(t *testing.T) {
		t.Parallel()
		extra := parseApplyEvents([]byte(strings.Replace(svcStream(t), retryHookID(svcBoundaryAdr, svcBoundaryARN),
			retryHookID(svcBoundaryAdr, svcBoundaryARN)+"\n"+retryHook("apply_complete", svcBoundaryAdr, "delete"), 1)))
		_, _, reason := retryRequestOf(p, p.state(), extra, retryProfile, role, createRoleAction, 8)
		assert.Equal(t, "条件の値を初回の plan と apply の記録から決められません", reason)
	})

	t.Run("boundary の更新は作成の記録を持たないので理由を返す", func(t *testing.T) {
		t.Parallel()
		q := retryParsePlan(t, svcFirstPlan(t, svcDoc(t, svcRoleARN, svcBoundaryARN)))
		q.ResourceChanges[2].Change.Actions = []string{"update"}
		_, _, reason := retryRequestOf(q, q.state(), ev, retryProfile, role, createRoleAction, 7)
		assert.Equal(t, "条件の値を初回の plan と apply の記録から決められません", reason)
	})

	t.Run("boundary の作成の完了が操作の開始より後なら理由を返す", func(t *testing.T) {
		t.Parallel()
		_, _, reason := retryRequestOf(p, p.state(), ev, retryProfile, role, createRoleAction, 5)
		assert.Equal(t, "条件の値を初回の plan と apply の記録から決められません", reason)
	})

	for name, after := range map[string]map[string]any{
		"名前が決まっていなければ理由を返す":      {"path": "/", "permissions_boundary": svcBoundaryARN},
		"path が決まっていなければ理由を返す":   {"name": svcRoleName, "permissions_boundary": svcBoundaryARN},
		"path が / で終わらなければ理由を返す": {"name": svcRoleName, "path": "/ci", "permissions_boundary": svcBoundaryARN},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			rc := role
			rc.Change.After = after
			_, _, reason := retryRequestOf(p, p.state(), ev, retryProfile, rc, createRoleAction, 7)
			assert.Equal(t, "作る role の ARN を初回の plan で決められません", reason)
		})
	}

	t.Run("apply を行う role の ARN が state に無ければ理由を返す", func(t *testing.T) {
		t.Parallel()
		_, _, reason := retryRequestOf(p, map[string]retryStateResource{}, ev, retryProfile, role, createRoleAction, 7)
		assert.NotEmpty(t, reason)
	})

	t.Run("付与は、付与先の role の ARN と付ける policy の ARN を要求にする", func(t *testing.T) {
		t.Parallel()
		q := retryParsePlan(t, retryFirstPlan(t))
		rc, _ := q.change(retryAttachAdr)
		got, ref, reason := retryRequestOf(q, q.state(), parseApplyEvents([]byte(retryStream(t))), retryProfile, rc, attachAction, 4)
		require.Empty(t, reason)
		assert.Equal(t, retryRequest{Action: attachAction, Resource: retryRoleArnValue, ConditionKey: policyARNKey, ConditionValue: retryNewARN}, got)
		assert.Equal(t, retryPolicyAdr, ref)
	})

	t.Run("付与先の role の ARN が state に無ければ理由を返す", func(t *testing.T) {
		t.Parallel()
		q := retryParsePlan(t, retryFirstPlan(t))
		rc, _ := q.change(retryAttachAdr)
		_, _, reason := retryRequestOf(q, map[string]retryStateResource{}, parseApplyEvents([]byte(retryStream(t))), retryProfile, rc, attachAction, 4)
		assert.NotEmpty(t, reason)
	})
}

func Test_retryNotAllowedBefore(t *testing.T) {
	t.Parallel()
	req := retryRequest{Action: createRoleAction, Resource: svcRoleARN, ConditionKey: boundaryKey, ConditionValue: svcBoundaryARN}
	assert.Empty(t, retryNotAllowedBefore([]retryGrant{{Before: ""}, {Before: svcKeysDoc(t)}}, req))
	assert.Equal(t, "拒まれた操作は、権限の変更の前から許されています", retryNotAllowedBefore([]retryGrant{{Before: svcDoc(t, svcRoleARN, svcBoundaryARN)}}, req))
	assert.Equal(t, "変更前の policy の許可を評価できません", retryNotAllowedBefore([]retryGrant{{Before: "{"}}, req))
	assert.Equal(t, "拒まれた操作は、権限の変更の前から許されています", retryNotAllowedBefore([]retryGrant{{Before: ""}, {Before: svcDoc(t, svcRoleARN, svcBoundaryARN)}}, req),
		"先の変更が許さなくても、後の変更の前の本文を評価する")
	assert.Equal(t, "変更前の policy の許可を評価できません", retryNotAllowedBefore([]retryGrant{{Before: ""}, {Before: "{"}}, req))
}

func Test_retryPending(t *testing.T) {
	t.Parallel()
	p := retryParsePlan(t, svcFirstPlan(t, svcDoc(t, svcRoleARN, svcBoundaryARN)))
	var deleted retryChange
	deleted.Address, deleted.Mode, deleted.Change.Actions = "d", "managed", []string{"delete"}
	p.ResourceChanges = append(p.ResourceChanges, deleted)
	got := retryPending(p, parseApplyEvents([]byte(svcStream(t))), map[string]bool{svcRoleAdr: true})
	assert.Equal(t, []string{svcRoleAdr, svcRoleInlineAdr}, got, "着手したものと削除は入れず、拒まれたものと未着手の作成を入れる")
	completed := retryPending(p, parseApplyEvents([]byte(svcStream(t)+retryHookID(svcRoleAdr, svcRoleARN)+"\n")), map[string]bool{svcRoleAdr: true})
	assert.Equal(t, []string{svcRoleInlineAdr}, completed, "完了の記録のある作成は、拒否に数えられていても入れない")
}

func Test_retryAttachedBefore(t *testing.T) {
	t.Parallel()
	doc := svcDoc(t, svcRoleARN, svcBoundaryARN)
	g := retryGrant{Kind: grantAttach, Role: retryProfile, PolicyARN: svcPolicyARN, After: doc}
	attached := map[string]retryStateResource{
		svcAttachAdr: {Mode: "managed", Type: attachmentType, Values: map[string]any{"role": retryProfile, "policy_arn": svcPolicyARN}},
		svcPolicyAdr: {Mode: "managed", Type: managedPolicyType, Values: map[string]any{"arn": svcPolicyARN, "policy": svcKeysDoc(t)}},
	}

	t.Run("組が prior_state に無ければ、変更前の本文を空のままにする", func(t *testing.T) {
		t.Parallel()
		got, ok, reason := retryAttachedBefore(map[string]retryStateResource{}, g)
		require.True(t, ok)
		require.Empty(t, reason)
		assert.Empty(t, got.Before)
	})

	t.Run("組があれば、その ARN の管理 policy の prior_state の本文を変更前の本文にする", func(t *testing.T) {
		t.Parallel()
		got, ok, reason := retryAttachedBefore(attached, g)
		require.True(t, ok)
		require.Empty(t, reason)
		assert.Equal(t, svcKeysDoc(t), got.Before)
	})

	t.Run("組があるのに本文が空白だけなら理由を返す", func(t *testing.T) {
		t.Parallel()
		blank := map[string]retryStateResource{svcAttachAdr: attached[svcAttachAdr],
			svcPolicyAdr: {Mode: "managed", Type: managedPolicyType, Values: map[string]any{"arn": svcPolicyARN, "policy": " \n"}}}
		_, ok, reason := retryAttachedBefore(blank, g)
		assert.False(t, ok)
		assert.Equal(t, "既に付いている管理 policy の変更前の本文を決められません", reason)
	})

	t.Run("組があるのに本文を読めなければ理由を返す", func(t *testing.T) {
		t.Parallel()
		_, ok, reason := retryAttachedBefore(map[string]retryStateResource{svcAttachAdr: attached[svcAttachAdr]}, g)
		assert.False(t, ok)
		assert.Equal(t, "既に付いている管理 policy の変更前の本文を決められません", reason)
	})
}

func Test_retryCreateRecord(t *testing.T) {
	t.Parallel()
	c := func(actions ...string) retryChange {
		var rc retryChange
		rc.Change.Actions = actions
		return rc
	}
	create := applyHook{Action: "create", ID: "arn:x", Index: 2}
	del := applyHook{Action: "delete", Index: 1}
	for name, tc := range map[string]struct {
		change retryChange
		hooks  []applyHook
		ok     bool
	}{
		"作成は作成の完了1つを取る":            {c("create"), []applyHook{create}, true},
		"作成に削除の完了も並べば取らない":         {c("create"), []applyHook{del, create}, false},
		"作成の完了が2つなら取らない":           {c("create"), []applyHook{create, create}, false},
		"削除が先の置換は削除と作成の順を取る":       {c("delete", "create"), []applyHook{del, create}, true},
		"削除が先の置換で作成が先なら取らない":       {c("delete", "create"), []applyHook{create, del}, false},
		"削除が先の置換で削除の完了が無ければ取らない":   {c("delete", "create"), []applyHook{create}, false},
		"作成が先の置換は削除の完了の前でも取る":      {c("create", "delete"), []applyHook{create}, true},
		"作成が先の置換は作成と削除の順を取る":       {c("create", "delete"), []applyHook{create, del}, true},
		"作成が先の置換で削除が先なら取らない":       {c("create", "delete"), []applyHook{del, create}, false},
		"更新は取らない":                  {c("update"), []applyHook{create}, false},
		"完了の記録が無ければ取らない":           {c("create"), nil, false},
		"action が1つの記録に連ねた形なら取らない": {c("delete", "create"), []applyHook{{Action: "delete,create", Index: 1}}, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got, ok := retryCreateRecord(tc.change, tc.hooks)
			assert.Equal(t, tc.ok, ok)
			if tc.ok {
				assert.Equal(t, create, got)
			}
		})
	}
}

func Test_terraformIgnores(t *testing.T) {
	t.Parallel()
	for _, name := range []string{".saved.tf.json", ".x.tf", "main.tf~", "#main.tf#"} {
		assert.True(t, terraformIgnores(name), name)
	}
	for _, name := range []string{"main.tf", "override.tf.json", "#main.tf", "a.b.tf"} {
		assert.False(t, terraformIgnores(name), name)
	}
}

func Test_retryUnreadableConfig(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	for _, name := range []string{"main.tf", "override.tf", "a_override.tf", "x.tf.json", "note.md", "overrides.tf"} {
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte("{}"), 0o600))
	}
	require.NoError(t, os.Mkdir(filepath.Join(dir, "sub.tf"), 0o700))
	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	got := map[string]bool{}
	for _, e := range entries {
		got[e.Name()] = retryUnreadableConfig(e)
	}
	assert.Equal(t, map[string]bool{"main.tf": false, "override.tf": true, "a_override.tf": true, "x.tf.json": true, "note.md": false,
		"overrides.tf": false, "sub.tf": true}, got)
}

func Test_retryCreatesPolicy(t *testing.T) {
	t.Parallel()
	c := func(typ string, actions ...string) retryChange {
		var rc retryChange
		rc.Mode, rc.Type, rc.Change.Actions = "managed", typ, actions
		return rc
	}
	assert.True(t, retryCreatesPolicy(c(managedPolicyType, "create")))
	assert.True(t, retryCreatesPolicy(c(managedPolicyType, "delete", "create")))
	assert.True(t, retryCreatesPolicy(c(managedPolicyType, "create", "delete")))
	assert.False(t, retryCreatesPolicy(c(managedPolicyType, "update")))
	assert.False(t, retryCreatesPolicy(c(roleType, "create")), "管理 policy でなければ作るものにしない")
}

func Test_retryConfigResource(t *testing.T) {
	t.Parallel()
	p := retryParsePlan(t, retryFirstPlan(t))

	t.Run("module の手元の source を辿った HCL のディレクトリと、構成の式を返す", func(t *testing.T) {
		t.Parallel()
		exprs, dir, ok := retryConfigResource(p, svcRoleAdr)
		require.True(t, ok)
		assert.Contains(t, exprs, "permissions_boundary")
		assert.Equal(t, filepath.Join(p.dir, "../../../usecases/deployment-identity", "./internal/github-oidc"), dir)
	})

	t.Run("手元でない source の module は、構成の式だけを返しディレクトリを空にする", func(t *testing.T) {
		t.Parallel()
		q := retryParsePlan(t, strings.Replace(retryFirstPlan(t), `"source":"./internal/github-oidc"`, `"source":"registry.example/x/y"`, 1))
		exprs, dir, ok := retryConfigResource(q, svcRoleAdr)
		require.True(t, ok)
		assert.NotEmpty(t, exprs)
		assert.Empty(t, dir)
	})

	t.Run("resource の式が null か欠けていれば false", func(t *testing.T) {
		t.Parallel()
		for _, raw := range []string{
			`{"configuration":{"root_module":{"resources":[{"address":"aws_iam_role.r","expressions":null}]}}}`,
			`{"configuration":{"root_module":{"resources":[{"address":"aws_iam_role.r"}]}}}`,
		} {
			var q retryPlan
			require.NoError(t, json.Unmarshal([]byte(raw), &q))
			_, _, ok := retryConfigResource(q, "aws_iam_role.r")
			assert.False(t, ok, raw)
		}
	})

	t.Run("構成に無い resource と module は false", func(t *testing.T) {
		t.Parallel()
		_, _, ok := retryConfigResource(p, retryModule+"aws_iam_role.x")
		assert.False(t, ok)
		_, _, ok = retryConfigResource(p, "module.x.aws_iam_role.service")
		assert.False(t, ok)
	})
}

func Test_retryDirectRef(t *testing.T) {
	t.Parallel()
	write := func(t *testing.T, files map[string]string) string {
		t.Helper()
		dir := t.TempDir()
		for name, text := range files {
			require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600))
		}
		return dir
	}
	role := `resource "aws_iam_role" "service" {
	permissions_boundary = aws_iam_policy.service_boundary[each.key].arn
}
`

	// github-oidc の module の管理 policy の付与は、どれも policy_arn を管理 policy の instance の arn への直接の参照で書く。
	// each.value のように参照を結べない式だと、初回に ARN が決まらない付与の拒否と drift を、やり直しが説明できずに止まる。
	t.Run("github-oidc の module のすべての付与の policy_arn を、管理 policy の instance に結べる", func(t *testing.T) {
		t.Parallel()
		dir := filepath.Join("..", "..", "usecases", "deployment-identity", "internal", "github-oidc")
		entries, err := os.ReadDir(dir)
		require.NoError(t, err)
		found := 0
		replica := false
		for _, e := range entries {
			if terraformIgnores(e.Name()) || !strings.HasSuffix(e.Name(), ".tf") {
				continue
			}
			src, err := os.ReadFile(filepath.Join(dir, e.Name()))
			require.NoError(t, err)
			file, diags := hclsyntax.ParseConfig(src, e.Name(), hcl.InitialPos)
			require.False(t, diags.HasErrors(), diags.Error())
			for _, b := range file.Body.(*hclsyntax.Body).Blocks {
				if b.Type != "resource" || len(b.Labels) != 2 || b.Labels[0] != attachmentType {
					continue
				}
				found++
				key := ""
				switch {
				case b.Body.Attributes["for_each"] != nil:
					key = `["k"]`
				case b.Body.Attributes["count"] != nil:
					key = "[0]"
				}
				got, ok := retryDirectRef(dir, attachmentType+"."+b.Labels[1]+key, "policy_arn", key)
				assert.True(t, ok, b.Labels[1])
				assert.True(t, strings.HasPrefix(got, managedPolicyType+"."), "%s: %s", b.Labels[1], got)
				if b.Labels[1] == "replica" {
					replica = true
					// for_each の付与は、同じ key の管理 policy の instance に結ぶ（固定の key への参照を通さない）。
					for _, k := range []string{`["integration-a"]`, `["integration-b"]`} {
						got, ok := retryDirectRef(dir, attachmentType+".replica"+k, "policy_arn", k)
						assert.True(t, ok)
						assert.Equal(t, managedPolicyType+".replica"+k, got)
					}
				}
			}
		}
		assert.Positive(t, found)
		assert.True(t, replica, "検証の role の付与 replica を見ていません")
	})

	t.Run("each.key の index を instance の key に置き換える", func(t *testing.T) {
		t.Parallel()
		got, ok := retryDirectRef(write(t, map[string]string{"main.tf": role, "other.tf": `resource "aws_iam_role" "x" {}`}), `aws_iam_role.service["plan"]`, "permissions_boundary", `["plan"]`)
		require.True(t, ok)
		assert.Equal(t, `aws_iam_policy.service_boundary["plan"]`, got)
	})

	t.Run(".tf でないファイルは読まない", func(t *testing.T) {
		t.Parallel()
		_, ok := retryDirectRef(write(t, map[string]string{"main.tf": role, "note.txt": "{"}), `aws_iam_role.service["plan"]`, "permissions_boundary", `["plan"]`)
		assert.True(t, ok)
	})

	for name, files := range map[string]map[string]string{
		"block が2つあれば決めない":  {"a.tf": role, "b.tf": role},
		"block が無ければ決めない":   {"a.tf": `resource "aws_iam_role" "other" {}`},
		"引数が無ければ決めない":       {"a.tf": `resource "aws_iam_role" "service" {}`},
		"読めない HCL なら決めない":   {"a.tf": role, "b.tf": "resource {"},
		"関数を掛けた式なら決めない":     {"a.tf": strings.Replace(role, "[each.key]", "[lower(each.key)]", 1)},
		"template の式なら決めない": {"a.tf": strings.Replace(role, "aws_iam_policy.service_boundary[each.key].arn", `"${aws_iam_policy.service_boundary[each.key].arn}"`, 1)},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, ok := retryDirectRef(write(t, files), `aws_iam_role.service["plan"]`, "permissions_boundary", `["plan"]`)
			assert.False(t, ok)
		})
	}

	for name, extra := range map[string]string{
		"JSON の構成があれば決めない":        "override.tf.json",
		"override のファイルがあれば決めない":  "override.tf",
		"_override のファイルがあれば決めない": "x_override.tf",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, ok := retryDirectRef(write(t, map[string]string{"main.tf": role, extra: "{}"}), `aws_iam_role.service["plan"]`, "permissions_boundary", `["plan"]`)
			assert.False(t, ok)
		})
	}

	t.Run("Terraform が読まない名前のファイルは、JSON の構成や読めない HCL でも見ない", func(t *testing.T) {
		t.Parallel()
		got, ok := retryDirectRef(write(t, map[string]string{"main.tf": role, ".saved.tf.json": "{}", ".x.tf": "resource {", "main.tf~": role}),
			`aws_iam_role.service["plan"]`, "permissions_boundary", `["plan"]`)
		require.True(t, ok)
		assert.Equal(t, `aws_iam_policy.service_boundary["plan"]`, got)
	})

	t.Run("symlink の .tf があれば決めない", func(t *testing.T) {
		t.Parallel()
		dir := write(t, map[string]string{"main.tf": role})
		require.NoError(t, os.Symlink(filepath.Join(dir, "main.tf"), filepath.Join(dir, "link.tf")))
		_, ok := retryDirectRef(dir, `aws_iam_role.service["plan"]`, "permissions_boundary", `["plan"]`)
		assert.False(t, ok)
	})

	t.Run("ディレクトリが空か読めなければ決めない", func(t *testing.T) {
		t.Parallel()
		_, ok := retryDirectRef("", `aws_iam_role.service["plan"]`, "permissions_boundary", `["plan"]`)
		assert.False(t, ok)
		_, ok = retryDirectRef(filepath.Join(t.TempDir(), "missing"), `aws_iam_role.service["plan"]`, "permissions_boundary", `["plan"]`)
		assert.False(t, ok)
	})
}

func Test_directPolicyARN(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		expr, key, want string
		ok              bool
	}{
		"index の無い参照":            {"aws_iam_policy.manage.arn", "", "aws_iam_policy.manage", true},
		"数の index の参照":           {"aws_iam_policy.manage[0].arn", "", "aws_iam_policy.manage[0]", true},
		"文字列の index の参照":         {`aws_iam_policy.manage["a"].arn`, "", `aws_iam_policy.manage["a"]`, true},
		"each.key の index の参照":   {"aws_iam_policy.b[each.key].arn", `["plan"]`, `aws_iam_policy.b["plan"]`, true},
		"each.key で key が無ければ違う": {"aws_iam_policy.b[each.key].arn", "", "", false},
		"関数を掛けた index は違う":       {"aws_iam_policy.b[upper(each.key)].arn", `["plan"]`, "", false},
		"each.value の index は違う": {"aws_iam_policy.b[each.value].arn", `["plan"]`, "", false},
		"arn でない属性は違う":           {"aws_iam_policy.manage.id", "", "", false},
		"別の型の参照は違う":              {"aws_iam_role.manage.arn", "", "", false},
		"負の index は違う":           {"aws_iam_policy.manage[-1].arn", "", "", false},
		"小数の index は違う":          {"aws_iam_policy.manage[1.5].arn", "", "", false},
		"関数の適用は違う":               {`coalesce(aws_iam_policy.manage.arn, "x")`, "", "", false},
		"属性の後に段があれば違う":           {"aws_iam_policy.b[each.key].arn.x", `["plan"]`, "", false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			expr, diags := hclsyntax.ParseExpression([]byte(c.expr), "x.tf", hcl.InitialPos)
			require.False(t, diags.HasErrors())
			got, ok := directPolicyARN(expr, c.key)
			assert.Equal(t, c.ok, ok)
			assert.Equal(t, c.want, got)
		})
	}
}

func Test_policyTraversal(t *testing.T) {
	t.Parallel()
	parse := func(src string) hcl.Traversal {
		tr, diags := hclsyntax.ParseTraversalAbs([]byte(src), "x.tf", hcl.InitialPos)
		require.False(t, diags.HasErrors())
		return tr
	}
	got, ok := policyTraversal(parse("aws_iam_policy.manage.arn"))
	require.True(t, ok)
	assert.Equal(t, "aws_iam_policy.manage", got)
	_, ok = policyTraversal(parse("aws_iam_role.manage"))
	assert.False(t, ok)
	_, ok = policyTraversal(parse("aws_iam_policy"))
	assert.False(t, ok)
	_, ok = policyTraversal(parse("aws_iam_policy[0]"))
	assert.False(t, ok)
}

func Test_retryPolicyRef(t *testing.T) {
	t.Parallel()
	p := retryParsePlan(t, retryFirstPlan(t))

	t.Run("HCL で直接の参照を確かめられる例でも、構成の参照だけが曖昧なら決められない", func(t *testing.T) {
		t.Parallel()
		_, ok := retryPolicyRef(p, retryAttachAdr, "policy_arn")
		require.True(t, ok, "変える前は決まる")
		_, ok = retryPolicyRef(p, svcRoleAdr, "permissions_boundary")
		require.True(t, ok, "変える前は決まる")
		attach := `"aws_iam_policy.audit_evidence_read[0].arn","aws_iam_policy.audit_evidence_read"`
		boundary := `"aws_iam_policy.service_boundary","each.key"`
		for name, c := range map[string]struct{ old, new, address, attr string }{
			"同じ resource の別の index が並ぶ":  {attach, `"aws_iam_policy.audit_evidence_read[0].arn","aws_iam_policy.audit_evidence_read[1].arn","aws_iam_policy.audit_evidence_read"`, retryAttachAdr, "policy_arn"},
			"別の管理 policy の resource が並ぶ": {attach, attach + `,"aws_iam_policy.other"`, retryAttachAdr, "policy_arn"},
			"var の参照が混じる":                {attach, attach + `,"var.x"`, retryAttachAdr, "policy_arn"},
			"each.key と固定の index が並ぶ":    {boundary, `"aws_iam_policy.service_boundary[\"plan\"]",` + boundary, svcRoleAdr, "permissions_boundary"},
			"each.value が混じる":            {boundary, boundary + `,"each.value"`, svcRoleAdr, "permissions_boundary"},
		} {
			raw := retryFirstPlan(t)
			changed := strings.Replace(raw, c.old, c.new, 1)
			require.NotEqual(t, raw, changed, name)
			_, ok := retryPolicyRef(retryParsePlan(t, changed), c.address, c.attr)
			assert.False(t, ok, name)
		}
	})

	t.Run("HCL の式が each.key に関数を掛けていれば、構成の参照が同じでも決められない", func(t *testing.T) {
		t.Parallel()
		q := retryParsePlan(t, retryFirstPlan(t))
		q.dir = retryWriteSource(t, t.TempDir(), strings.Replace(retrySourceHCL, "[each.key]", "[upper(each.key)]", 1))
		_, ok := retryPolicyRef(q, svcRoleAdr, "permissions_boundary")
		assert.False(t, ok)
	})

	t.Run("HCL の式が構成の参照と別の instance を指せば決められない", func(t *testing.T) {
		t.Parallel()
		q := retryParsePlan(t, retryFirstPlan(t))
		q.dir = retryWriteSource(t, t.TempDir(), strings.Replace(retrySourceHCL, "audit_evidence_read[0].arn", "audit_evidence_read[1].arn", 1))
		_, ok := retryPolicyRef(q, retryAttachAdr, "policy_arn")
		assert.False(t, ok)
	})

	t.Run("plan を取った root が分からなければ決められない", func(t *testing.T) {
		t.Parallel()
		q := retryParsePlan(t, retryFirstPlan(t))
		q.dir = ""
		_, ok := retryPolicyRef(q, retryAttachAdr, "policy_arn")
		assert.False(t, ok)
	})

	t.Run("index の付いた参照を、付与と同じ module の instance の address にする", func(t *testing.T) {
		t.Parallel()
		got, ok := retryPolicyRef(p, retryAttachAdr, "policy_arn")
		require.True(t, ok)
		assert.Equal(t, retryPolicyAdr, got)
	})

	t.Run("each.key と1つの管理 policy の参照は、同じ module の同じ key の instance にする", func(t *testing.T) {
		t.Parallel()
		got, ok := retryPolicyRef(p, svcRoleAdr, "permissions_boundary")
		require.True(t, ok)
		assert.Equal(t, svcBoundaryAdr, got)
	})

	t.Run("each.key の参照は、key の無い instance では決められない", func(t *testing.T) {
		t.Parallel()
		_, ok := retryPolicyRef(p, retryModule+"aws_iam_role.service", "permissions_boundary")
		assert.False(t, ok)
		_, ok = retryPolicyRef(p, retryModule+"aws_iam_role.service[0]", "permissions_boundary")
		assert.False(t, ok)
	})

	t.Run("別の引数の参照は読まない", func(t *testing.T) {
		t.Parallel()
		_, ok := retryPolicyRef(p, svcRoleAdr, "name")
		assert.False(t, ok)
	})

	t.Run("構成に無い module の付与は決められない", func(t *testing.T) {
		t.Parallel()
		_, ok := retryPolicyRef(p, "module.x.aws_iam_role_policy_attachment.audit_evidence_read[0]", "policy_arn")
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
			got, ok := retryPolicyRef(q, "aws_iam_role_policy_attachment.r", "policy_arn")
			assert.False(t, ok)
			assert.Empty(t, got)
		})
	}

	t.Run("each.key と2つの管理 policy の参照は instance を1つに決められない", func(t *testing.T) {
		t.Parallel()
		var q retryPlan
		require.NoError(t, json.Unmarshal([]byte(`{"configuration":{"root_module":{"resources":[{"address":"aws_iam_role_policy_attachment.r",`+
			`"expressions":{"policy_arn":{"references":["aws_iam_policy.a","aws_iam_policy.b","each.key"]}}}]}}}`), &q))
		_, ok := retryPolicyRef(q, `aws_iam_role_policy_attachment.r["k"]`, "policy_arn")
		assert.False(t, ok)
	})

	t.Run("each.key と index の付いた参照が並べば決められない", func(t *testing.T) {
		t.Parallel()
		var q retryPlan
		require.NoError(t, json.Unmarshal([]byte(`{"configuration":{"root_module":{"resources":[{"address":"aws_iam_role_policy_attachment.r",`+
			`"expressions":{"policy_arn":{"references":["aws_iam_policy.a[\"x\"].arn","aws_iam_policy.a","each.key"]}}}]}}}`), &q))
		_, ok := retryPolicyRef(q, `aws_iam_role_policy_attachment.r["k"]`, "policy_arn")
		assert.False(t, ok)
	})

	for _, extra := range []string{"each.value", "count.index", "var.x", "local.y"} {
		t.Run("1つの管理 policy の参照に "+extra+" が混じれば決められない", func(t *testing.T) {
			t.Parallel()
			var q retryPlan
			require.NoError(t, json.Unmarshal([]byte(`{"configuration":{"root_module":{"resources":[{"address":"aws_iam_role_policy_attachment.r",`+
				`"expressions":{"policy_arn":{"references":["aws_iam_policy.a","`+extra+`"]}}}]}}}`), &q))
			_, ok := retryPolicyRef(q, `aws_iam_role_policy_attachment.r["k"]`, "policy_arn")
			assert.False(t, ok)
		})
	}

	t.Run("同じ resource の別の index を参照していれば決められない", func(t *testing.T) {
		t.Parallel()
		var q retryPlan
		require.NoError(t, json.Unmarshal([]byte(`{"configuration":{"root_module":{"resources":[{"address":"aws_iam_role_policy_attachment.r",`+
			`"expressions":{"policy_arn":{"references":["aws_iam_policy.a[0].arn","aws_iam_policy.a[1].arn","aws_iam_policy.a"]}}}]}}}`), &q))
		_, ok := retryPolicyRef(q, "aws_iam_role_policy_attachment.r", "policy_arn")
		assert.False(t, ok)
	})

	t.Run("別の管理 policy の resource を参照していれば決められない", func(t *testing.T) {
		t.Parallel()
		var q retryPlan
		require.NoError(t, json.Unmarshal([]byte(`{"configuration":{"root_module":{"resources":[{"address":"aws_iam_role_policy_attachment.r",`+
			`"expressions":{"policy_arn":{"references":["aws_iam_policy.a[0].arn","aws_iam_policy.a","aws_iam_policy.b"]}}}]}}}`), &q))
		_, ok := retryPolicyRef(q, "aws_iam_role_policy_attachment.r[0]", "policy_arn")
		assert.False(t, ok)
	})

	t.Run("index の無い参照が1つなら、その resource の address にする", func(t *testing.T) {
		t.Parallel()
		var q retryPlan
		require.NoError(t, json.Unmarshal([]byte(`{"configuration":{"root_module":{"resources":[{"address":"aws_iam_role_policy_attachment.m",`+
			`"expressions":{"policy_arn":{"references":["aws_iam_policy.manage.arn","aws_iam_policy.manage"]}}}]}}}`), &q))
		q.dir = t.TempDir()
		require.NoError(t, os.WriteFile(filepath.Join(q.dir, "main.tf"), []byte(`resource "aws_iam_role_policy_attachment" "m" {
	policy_arn = aws_iam_policy.manage.arn
}
`), 0o600))
		got, ok := retryPolicyRef(q, "aws_iam_role_policy_attachment.m", "policy_arn")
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
	assert.Equal(t, map[string][]applyHook{retryInlineAdr: {{Action: "update", Index: 1}}, retryAttachAdr: {{Action: "create", Index: 4}}}, ev.Started)
	assert.Equal(t, map[string][]applyHook{retryInlineAdr: {{Action: "update", Index: 2}}, retryPolicyAdr: {{Action: "create", ID: retryNewARN, Index: 3}}}, ev.Completed)
	assert.Equal(t, map[string][]applyHook{retryAttachAdr: {{Action: "create", Index: 5}}}, ev.Errored)
	require.Len(t, ev.Denies, 1)
	assert.Equal(t, retryAttachAdr, ev.Denies[0].Address)
	assert.Equal(t, "implicit:identity-based", ev.Denies[0].Fields["reason"])
	assert.Equal(t, "403", ev.Denies[0].Fields["status"])
	assert.Equal(t, 6, ev.Denies[0].Index)
	assert.Equal(t, 1, ev.ErrorLines)
	assert.Equal(t, 1, ev.Unparsed)

	twice := parseApplyEvents([]byte(strings.Repeat(retryHook("apply_start", "a", "create")+"\n", 2)))
	assert.Len(t, twice.Started["a"], 2, "同じ address の行は重ねて持つ")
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
	evidence := retryAuditEvidence(t)
	newDoc := retryDoc(t, retryOldARN, retryNewARN)

	t.Run("残りが初回に拒まれた付与だけで、inline policy がその付与への Allow を足していれば空", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, retryPlanCheck(first, []byte(retrySecondPlan(t, newDoc, nil)), evidence, retrySourceDir(t)))
	})

	t.Run("変更が無くなっていても空", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, retryPlanCheck(first, []byte(retrySecondPlan(t, newDoc, []any{})), evidence, retrySourceDir(t)))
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
			assert.NotEmpty(t, retryPlanCheck(first, []byte(second), evidence, retrySourceDir(t)))
		})
	}

	t.Run("no-op の import か移動があれば理由を返す", func(t *testing.T) {
		t.Parallel()
		moved := retryRC(retryModule+"aws_iam_policy.moved", managedPolicyType, []string{"no-op"}, nil, nil, nil)
		moved["previous_address"] = retryModule + "aws_iam_policy.old"
		imported := retryRC(retryModule+"aws_iam_policy.imported", managedPolicyType, []string{"no-op"}, nil, nil, nil)
		imported["change"].(map[string]any)["importing"] = map[string]any{"id": "x"}
		for _, rc := range []any{moved, imported} {
			assert.Equal(t, "2回目の plan に import か移動があります", retryPlanCheck(first, []byte(retrySecondPlan(t, newDoc, []any{rc, attach(retryRoleName, retryNewARN)})), evidence, retrySourceDir(t)))
		}
	})

	t.Run("provider の action を起動する plan は理由を返す", func(t *testing.T) {
		t.Parallel()
		var p map[string]any
		require.NoError(t, json.Unmarshal([]byte(retrySecondPlan(t, newDoc, nil)), &p))
		p["action_invocations"] = []any{map[string]any{"address": "action.x.y"}}
		assert.Equal(t, "2回目の plan が provider の action を起動します", retryPlanCheck(first, []byte(retryJSON(t, p)), evidence, retrySourceDir(t)))
	})

	t.Run("state の管理 policy の ARN が初回の apply の記録と違えば、その理由を返す", func(t *testing.T) {
		t.Parallel()
		second := strings.Replace(retrySecondPlan(t, newDoc, nil), `"values":{"arn":"`+retryNewARN+`"}`, `"values":{"arn":"`+retryOldARN+`"}`, 1)
		require.NotEqual(t, retrySecondPlan(t, newDoc, nil), second)
		assert.Equal(t, "条件の値の管理 policy の ARN が、state と初回の apply の記録で違います", retryPlanCheck(first, []byte(second), evidence, retrySourceDir(t)))
	})

	limited := "2回目の plan の変更が初回に完了していない作成と更新に限られません"
	for name, rc := range map[string]any{
		"拒まれた付与の更新は理由を返す":         retryRC(retryAttachAdr, attachmentType, []string{"update"}, nil, map[string]any{"role": retryRoleName, "policy_arn": retryNewARN}, nil),
		"拒まれた付与の置換は理由を返す":         retryRC(retryAttachAdr, attachmentType, []string{"delete", "create"}, nil, map[string]any{"role": retryRoleName, "policy_arn": retryNewARN}, nil),
		"拒まれた付与の作成が先の置換も理由を返す":    retryRC(retryAttachAdr, attachmentType, []string{"create", "delete"}, nil, map[string]any{"role": retryRoleName, "policy_arn": retryNewARN}, nil),
		"拒まれた address の別の型は理由を返す": retryRC(retryAttachAdr, managedPolicyType, []string{"create"}, nil, map[string]any{"role": retryRoleName, "policy_arn": retryNewARN}, nil),
		"初回に完了した作成の再出現は理由を返す":     retryRC(retryPolicyAdr, managedPolicyType, []string{"create"}, nil, map[string]any{"name": "x"}, map[string]any{"arn": true}),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, limited, retryPlanCheck(first, []byte(retrySecondPlan(t, newDoc, []any{rc})), evidence, retrySourceDir(t)))
		})
	}

	t.Run("付ける policy が欠ければ、初回の参照に照らせないので理由を返す", func(t *testing.T) {
		t.Parallel()
		rc := retryRC(retryAttachAdr, attachmentType, []string{"create"}, nil, map[string]any{"role": retryRoleName}, nil)
		assert.Equal(t, "初回に決まっていなかった値を、初回の参照と apply の記録に照らせません", retryPlanCheck(first, []byte(retrySecondPlan(t, newDoc, []any{rc})), evidence, retrySourceDir(t)))
	})

	t.Run("説明できない drift があれば、address と変わった最上位の属性の名前を、値を出さずに理由へ入れる", func(t *testing.T) {
		t.Parallel()
		var p map[string]any
		require.NoError(t, json.Unmarshal([]byte(retrySecondPlan(t, newDoc, nil)), &p))
		p["resource_drift"] = []any{retryRC("a", "t", []string{"update"}, map[string]any{"x": "secret-old"}, map[string]any{"x": "secret-new"}, nil)}
		got := retryPlanCheck(first, []byte(retryJSON(t, p)), evidence, retrySourceDir(t))
		assert.Equal(t, "2回目の plan に、初回の apply の書き込みで説明できない drift があります: a（x）", got)
		assert.NotContains(t, got, "secret")
	})

	t.Run("初回に完了した自分の inline policy が role の inline_policy に写った drift だけなら、部分集合の照合へ進む", func(t *testing.T) {
		t.Parallel()
		named := retryNamedFirstPlan(t)
		ev := retryEvidenceOf(t, named, retryStream(t))
		var p map[string]any
		require.NoError(t, json.Unmarshal([]byte(retrySecondPlan(t, newDoc, nil)), &p))
		p["resource_drift"] = []any{retryRoleDrift(retryProfile,
			[]any{map[string]any{"name": retryInlineName, "policy": retryDoc(t, retryOldARN)}},
			[]any{map[string]any{"name": retryInlineName, "policy": retryDoc(t, retryOldARN, retryNewARN)}}, nil, nil)}
		assert.Empty(t, retryPlanCheck([]byte(named), []byte(retryJSON(t, p)), ev, retrySourceDir(t)))
		// 部分集合の照合は drift を許した後も走る（拒まれていない付与を足すと落ちる）。
		p["resource_changes"] = append(p["resource_changes"].([]any), retryRC(retryModule+"aws_iam_role_policy_attachment.x", attachmentType, []string{"create"}, nil, nil, nil))
		assert.Equal(t, "2回目の plan の変更が初回に完了していない作成と更新に限られません", retryPlanCheck([]byte(named), []byte(retryJSON(t, p)), ev, retrySourceDir(t)))
	})

	t.Run("別の role の inline policy の更新が drift に写れば、初回の stream にその操作の完了の記録がちょうど1つあるときだけ許す", func(t *testing.T) {
		t.Parallel()
		const otherAdr = retryModule + "aws_iam_role_policy.other"
		const otherRole = "tabp-log-archive-ci-other"
		var fp map[string]any
		require.NoError(t, json.Unmarshal([]byte(retryNamedFirstPlan(t)), &fp))
		fp["resource_changes"] = append(fp["resource_changes"].([]any), retryRC(otherAdr, inlinePolicyType, []string{"update"},
			map[string]any{"role": otherRole, "name": "other", "policy": "{}"}, map[string]any{"role": otherRole, "name": "other", "policy": `{"a":1}`}, nil))
		withOther := retryJSON(t, fp)
		var p map[string]any
		require.NoError(t, json.Unmarshal([]byte(retrySecondPlan(t, newDoc, nil)), &p))
		p["resource_drift"] = []any{retryRoleDrift(otherRole,
			[]any{map[string]any{"name": "other", "policy": "{}"}}, []any{map[string]any{"name": "other", "policy": `{"a":1}`}}, nil, nil)}
		second := retryJSON(t, p)
		check := func(lines ...string) string {
			ev, reason := retryEligible(retryState(t), []byte(withOther), []byte(strings.Join(lines, "\n")+"\n"+retryStream(t)))
			require.Empty(t, reason)
			return retryPlanCheck([]byte(withOther), []byte(second), ev, retrySourceDir(t))
		}
		unexplained := "2回目の plan に、初回の apply の書き込みで説明できない drift があります: " + retryModule + "aws_iam_role.x（inline_policy）"
		start := retryHook("apply_start", otherAdr, "update")
		assert.Equal(t, unexplained, check(start), "開始だけ")
		assert.Empty(t, check(start, retryHook("apply_complete", otherAdr, "update")))
		assert.Equal(t, unexplained, check(start, retryHook("apply_complete", otherAdr, "create")), "別の操作の完了")
	})

	t.Run("output が変われば理由を返す", func(t *testing.T) {
		t.Parallel()
		var p map[string]any
		require.NoError(t, json.Unmarshal([]byte(retrySecondPlan(t, newDoc, nil)), &p))
		p["output_changes"] = map[string]any{"o": map[string]any{"actions": []string{"update"}}}
		assert.Equal(t, "2回目の plan が output を変えます", retryPlanCheck(first, []byte(retryJSON(t, p)), evidence, retrySourceDir(t)))
	})

	t.Run("data の read は変更に数えず、after_unknown 全体が true でも読む", func(t *testing.T) {
		t.Parallel()
		read := map[string]any{"address": "data.aws_iam_policy_document.x", "mode": "data", "type": "aws_iam_policy_document",
			"change": map[string]any{"actions": []string{"read"}, "after_unknown": true}}
		assert.Empty(t, retryPlanCheck(first, []byte(retrySecondPlan(t, newDoc, []any{read, attach(retryRoleName, retryNewARN)})), evidence, retrySourceDir(t)))
	})

	t.Run("比べられない JSON なら理由を返す", func(t *testing.T) {
		t.Parallel()
		assert.NotEmpty(t, retryPlanCheck(first, []byte("{}"), evidence, retrySourceDir(t)))
	})

	t.Run("付与先の role が同じ名前の別の path の role に替わっていれば理由を返す", func(t *testing.T) {
		t.Parallel()
		second := strings.Replace(retrySecondPlan(t, newDoc, nil), `"arn":"`+retryRoleArnValue+`"`, `"arn":"arn:aws:iam::123456789012:role/other/`+retryRoleName+`"`, 1)
		require.NotEqual(t, retrySecondPlan(t, newDoc, nil), second)
		assert.Equal(t, "付与先の role の ARN が、state と初回に許可を確かめたもので違います", retryPlanCheck(first, []byte(second), evidence, retrySourceDir(t)))
	})

	t.Run("根拠に拒否が無ければ理由を返す", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, "初回に拒まれた操作がありません", retryPlanCheck(first, []byte(retrySecondPlan(t, newDoc, nil)), retryEvidence{}, retrySourceDir(t)))
	})
}

func Test_retryPlanCheck_service(t *testing.T) {
	t.Parallel()
	doc := svcDoc(t, svcRoleARN, svcBoundaryARN)
	first := []byte(svcFirstPlan(t, doc))
	evidence := svcEvidence(t)

	t.Run("拒まれた role の作成と着手されなかった inline policy の作成が残り、boundary が初回に作ったものなら空", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, retryPlanCheck(first, []byte(svcSecondPlan(t, nil, nil)), evidence, retrySourceDir(t)))
	})

	t.Run("JSON に書き戻した根拠でも同じに照らす", func(t *testing.T) {
		t.Parallel()
		var back retryEvidence
		require.NoError(t, json.Unmarshal([]byte(retryJSON(t, evidence)), &back))
		assert.Empty(t, retryPlanCheck(first, []byte(svcSecondPlan(t, nil, nil)), back, retrySourceDir(t)))
	})

	t.Run("残りが着手されなかった inline policy の作成だけでも空", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, retryPlanCheck(first, []byte(svcSecondPlan(t, []any{svcRoleInlineRC()}, nil)), evidence, retrySourceDir(t)))
	})

	role := func(mutate func(after, unknown map[string]any)) any {
		rc := svcRoleRC(svcBoundaryARN)
		change := rc["change"].(map[string]any)
		mutate(change["after"].(map[string]any), change["after_unknown"].(map[string]any))
		return rc
	}
	unbound := "初回に決まっていなかった値を、初回の参照と apply の記録に照らせません"
	changed := "初回に決まっていた値が2回目の plan で変わります"
	limited := "2回目の plan の変更が初回に完了していない作成と更新に限られません"
	for name, c := range map[string]struct {
		changes, prior []any
		want           string
	}{
		"role の boundary が初回に作った boundary と違えば理由を返す": {[]any{svcRoleRC(svcOtherARN)}, nil, unbound},
		"state の boundary の ARN が作成の記録と違えば理由を返す": {[]any{svcRoleRC(svcOtherARN)}, svcSecondPrior(t, doc, svcOtherARN),
			"条件の値の管理 policy の ARN が、state と初回の apply の記録で違います"},
		"role の名前が変われば理由を返す":                        {[]any{role(func(a, _ map[string]any) { a["name"] = "other" })}, nil, changed},
		"初回に決まっていた値が未確定に戻れば理由を返す":                   {[]any{role(func(a, u map[string]any) { delete(a, "max_session_duration"); u["max_session_duration"] = true })}, nil, changed},
		"初回に null だった値が決まれば理由を返す":                   {[]any{role(func(a, _ map[string]any) { a["description"] = "x" })}, nil, changed},
		"初回に未確定だった computed の値が決まり、参照に照らせなければ理由を返す": {[]any{role(func(a, u map[string]any) { delete(u, "arn"); a["arn"] = svcRoleARN })}, nil, unbound},
		"inline policy の本文が変われば理由を返す": {[]any{retryRC(svcRoleInlineAdr, inlinePolicyType, []string{"create"}, nil,
			map[string]any{"name": svcRoleName, "role": svcRoleName, "policy": "{}"}, map[string]any{"id": true})}, nil, changed},
		"初回に完了した付与が再び現れれば理由を返す": {[]any{retryRC(svcAttachAdr, attachmentType, []string{"create"}, nil,
			map[string]any{"role": retryProfile, "policy_arn": svcPolicyARN}, nil)}, nil, limited},
		"初回に無い address の作成は理由を返す": {[]any{retryRC(retryModule+`aws_iam_role.service["backend"]`, roleType, []string{"create"}, nil, nil, nil)}, nil, limited},
		"role の作成が更新になれば理由を返す":    {[]any{retryRC(svcRoleAdr, roleType, []string{"update"}, nil, nil, nil)}, nil, limited},
		"role の削除は理由を返す":          {[]any{retryRC(svcRoleAdr, roleType, []string{"delete"}, nil, nil, nil)}, nil, limited},
		"role の置換は理由を返す":          {[]any{retryRC(svcRoleAdr, roleType, []string{"delete", "create"}, nil, nil, nil)}, nil, limited},
		"手放しは理由を返す":               {[]any{retryRC(svcBoundaryAdr, managedPolicyType, []string{"forget"}, nil, nil, nil)}, nil, limited},
		"管理 policy の本文が state で変わっていれば理由を返す": {nil, svcSecondPrior(t, svcKeysDoc(t), svcBoundaryARN),
			"自分に付ける管理 policy が state で初回の plan の変更後の文書と違います"},
		"自分への付与が state に無ければ理由を返す": {nil, append(svcPriorBase(t),
			retryRes(svcPolicyAdr, managedPolicyType, map[string]any{"arn": svcPolicyARN, "policy": doc}),
			retryRes(svcBoundaryAdr, managedPolicyType, map[string]any{"arn": svcBoundaryARN})), "自分への管理 policy の付与が state にありません"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, c.want, retryPlanCheck(first, []byte(svcSecondPlan(t, c.changes, c.prior)), evidence, retrySourceDir(t)))
		})
	}

	t.Run("2つの role の作成が拒まれれば2件とも根拠に残し、2件とも残る2回目の plan を通す", func(t *testing.T) {
		t.Parallel()
		p1, stream := svcTwoRoles(t)
		ev := retryEvidenceOf(t, p1, stream)
		require.Len(t, ev.Denials, 2)
		assert.ElementsMatch(t, []string{svcRoleAdr, svcBackendRoleAdr}, []string{ev.Denials[0].Address, ev.Denials[1].Address})
		second := svcSecondPlan(t, []any{svcRoleRC(svcBoundaryARN), svcBackendRoleRC(svcOtherARN)}, svcTwoRolesPrior(t, svcOtherARN))
		assert.Empty(t, retryPlanCheck([]byte(p1), []byte(second), ev, retrySourceDir(t)))
	})

	t.Run("2件目の拒否の boundary だけが state で違えば、その role を書き込まない2回目の plan でも理由を返す", func(t *testing.T) {
		t.Parallel()
		p1, stream := svcTwoRoles(t)
		ev := retryEvidenceOf(t, p1, stream)
		second := svcSecondPlan(t, []any{svcRoleRC(svcBoundaryARN)}, svcTwoRolesPrior(t, svcBoundaryARN+"-x"))
		assert.Equal(t, "条件の値の管理 policy の ARN が、state と初回の apply の記録で違います", retryPlanCheck([]byte(p1), []byte(second), ev, retrySourceDir(t)))
	})

	t.Run("着手されなかった更新は2回目の plan で書き込め、開始の記録だけがあれば書き込ませない", func(t *testing.T) {
		t.Parallel()
		update := svcParamRC([]string{"update"})
		var plan map[string]any
		require.NoError(t, json.Unmarshal(first, &plan))
		plan["resource_changes"] = append(plan["resource_changes"].([]any), update)
		p1 := retryJSON(t, plan)
		second := svcSecondPlan(t, []any{svcRoleRC(svcBoundaryARN), svcParamRC([]string{"update"})}, nil)

		untouched := retryEvidenceOf(t, p1, svcStream(t))
		assert.Contains(t, untouched.Pending, svcParamAdr)
		assert.Empty(t, retryPlanCheck([]byte(p1), []byte(second), untouched, retrySourceDir(t)))

		started := retryEvidenceOf(t, p1, retryHook("apply_start", svcParamAdr, "update")+"\n"+svcStream(t))
		assert.NotContains(t, started.Pending, svcParamAdr)
		assert.Equal(t, "2回目の plan の変更が初回に完了していない作成と更新に限られません", retryPlanCheck([]byte(p1), []byte(second), started, retrySourceDir(t)))
	})

	t.Run("付いている管理 policy の本文の更新では、更新後の本文が state にあれば空", func(t *testing.T) {
		t.Parallel()
		p1 := svcPolicyUpdatePlan(t, svcKeysDoc(t), doc)
		ev := retryEvidenceOf(t, p1, svcPolicyUpdateStream(t))
		second := svcSecondPlan(t, []any{svcRoleRC(svcBoundaryARN)}, nil)
		assert.Empty(t, retryPlanCheck([]byte(p1), []byte(second), ev, retrySourceDir(t)))
		stale := svcSecondPlan(t, []any{svcRoleRC(svcBoundaryARN)}, svcSecondPrior(t, svcKeysDoc(t), svcBoundaryARN))
		assert.Equal(t, "自分に付ける管理 policy が state で初回の plan の変更後の文書と違います", retryPlanCheck([]byte(p1), []byte(stale), ev, retrySourceDir(t)))
	})
}

func Test_retryAllowInEffect(t *testing.T) {
	t.Parallel()
	ev := svcEvidence(t)
	state := retryParsePlan(t, svcSecondPlan(t, nil, nil)).state()

	t.Run("Allow を足した変更が state で効いていれば空", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, retryAllowInEffect(state, ev))
	})

	t.Run("Allow を足した変更の後に並ぶ別の変更の前の本文が既に要求を許していれば理由を返す", func(t *testing.T) {
		t.Parallel()
		e := ev
		e.Grants = append(slices.Clone(ev.Grants), retryGrant{Kind: grantInline, Address: "x", Before: svcDoc(t, svcRoleARN, svcBoundaryARN)})
		e.Pending = append(slices.Clone(ev.Pending), "x")
		assert.Equal(t, "拒まれた操作は、権限の変更の前から許されています", retryAllowInEffect(state, e))
	})

	t.Run("Allow を足した変更の後に並ぶ別の変更の前の本文を評価できなければ理由を返す", func(t *testing.T) {
		t.Parallel()
		e := ev
		e.Grants = append(slices.Clone(ev.Grants), retryGrant{Kind: grantInline, Address: "x", Before: "{"})
		e.Pending = append(slices.Clone(ev.Pending), "x")
		assert.Equal(t, "変更前の policy の許可を評価できません", retryAllowInEffect(state, e))
	})

	for name, created := range map[string]map[string]string{
		"作成の記録に条件の値の管理 policy が無ければ理由を返す":      {svcPolicyAdr: svcPolicyARN},
		"作成の記録の条件の値の管理 policy の ARN が違えば理由を返す": {svcPolicyAdr: svcPolicyARN, svcBoundaryAdr: svcOtherARN},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			e := ev
			e.Created = created
			assert.Equal(t, "条件の値の管理 policy の ARN が、state と初回の apply の記録で違います", retryAllowInEffect(state, e))
		})
	}

	t.Run("拒否が結ぶ変更の記録が無ければ理由を返す", func(t *testing.T) {
		t.Parallel()
		e := ev
		e.Grants = nil
		assert.Equal(t, "拒まれた操作への Allow を足した権限の変更の記録がありません", retryAllowInEffect(state, e))
	})

	t.Run("変更の後の本文が要求を許さなければ理由を返す", func(t *testing.T) {
		t.Parallel()
		e := ev
		e.Denials = []retryDenial{ev.Denials[0]}
		e.Denials[0].Request.ConditionValue = svcOtherARN
		e.Denials[0].ValueRef = ""
		assert.Equal(t, "権限の変更が、拒まれた操作への Allow を足したものではありません", retryAllowInEffect(state, e))
	})

	t.Run("要求が変更の前から許されていれば理由を返す", func(t *testing.T) {
		t.Parallel()
		e := ev
		e.Grants = append([]retryGrant{{Kind: grantInline, Address: "x", Before: svcDoc(t, svcRoleARN, svcBoundaryARN)}}, ev.Grants...)
		e.Pending = append([]string{"x"}, ev.Pending...)
		assert.Equal(t, "拒まれた操作は、権限の変更の前から許されています", retryAllowInEffect(state, e))
	})

	t.Run("拒否が無ければ理由を返す", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, "初回に拒まれた操作がありません", retryAllowInEffect(state, retryEvidence{Grants: ev.Grants}))
	})

	t.Run("2回目に書き込まない別の変更が、state で要求に当たる明示の Deny を持てば理由を返す", func(t *testing.T) {
		t.Parallel()
		denyDoc := svcDoc(t, svcRoleARN, svcBoundaryARN, map[string]any{"Effect": "Deny", "Action": "iam:CreateRole", "Resource": "*"})
		e := ev
		e.Grants = append([]retryGrant{{Kind: grantInline, Address: retryInlineAdr, Role: retryProfile, After: denyDoc}}, ev.Grants...)
		prior := svcSecondPrior(t, svcDoc(t, svcRoleARN, svcBoundaryARN), svcBoundaryARN)
		prior[1] = retryRes(retryInlineAdr, inlinePolicyType, map[string]any{"policy": denyDoc, "role": retryProfile})
		denied := retryParsePlan(t, svcSecondPlan(t, nil, prior)).state()
		assert.Equal(t, "変更後の policy の許可を評価できません", retryAllowInEffect(denied, e))
	})

	t.Run("2回目に書き込まない別の変更が state で効いていなければ理由を返す", func(t *testing.T) {
		t.Parallel()
		e := ev
		e.Grants = append([]retryGrant{{Kind: grantInline, Address: retryInlineAdr, Role: retryProfile, After: "{}"}}, ev.Grants...)
		assert.Equal(t, "自分の inline policy が state で初回の plan の変更後の文書と違います", retryAllowInEffect(state, e))
	})

	t.Run("Allow を足した変更が2回目に書き込む変更なら理由を返す", func(t *testing.T) {
		t.Parallel()
		e := ev
		e.Pending = append([]string{svcAttachAdr}, ev.Pending...)
		assert.Equal(t, "拒まれた操作への Allow を足した権限の変更の記録がありません", retryAllowInEffect(state, e))
	})
}

func Test_retryTargetKept(t *testing.T) {
	t.Parallel()
	state := map[string]retryStateResource{
		retryRoleAdr:  {Mode: "managed", Type: roleType, Values: map[string]any{"name": retryRoleName, "arn": retryRoleArnValue}},
		svcProfileAdr: {Mode: "managed", Type: roleType, Values: map[string]any{"name": retryProfile, "arn": svcProfileARN}},
	}
	g := retryGrant{Role: retryProfile}
	attach := retryDenial{Request: retryRequest{Action: attachAction, Resource: retryRoleArnValue}, TargetRole: retryRoleName}
	create := retryDenial{Request: retryRequest{Action: createRoleAction, Resource: svcRoleARN}}
	createPolicy := retryDenial{Request: retryRequest{Action: createPolicyAction, Resource: pbBoundaryARN}}

	t.Run("付与先の ARN と、作る role のアカウントが state と同じなら空", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, retryTargetKept(state, g, attach))
		assert.Empty(t, retryTargetKept(state, g, create))
		assert.Empty(t, retryTargetKept(state, g, createPolicy))
	})

	t.Run("作る管理 policy の ARN が別のアカウントなら理由を返す", func(t *testing.T) {
		t.Parallel()
		d := createPolicy
		d.Request.Resource = "arn:aws:iam::210987654321:policy/" + pbBoundaryName
		assert.Equal(t, "作る管理 policy の ARN が、state の apply を行う role のアカウントと違います", retryTargetKept(state, g, d))
	})

	t.Run("付与先が同じ名前の別の path の role に替わっていれば理由を返す", func(t *testing.T) {
		t.Parallel()
		moved := map[string]retryStateResource{retryRoleAdr: {Mode: "managed", Type: roleType,
			Values: map[string]any{"name": retryRoleName, "arn": "arn:aws:iam::123456789012:role/other/" + retryRoleName}}}
		assert.Equal(t, "付与先の role の ARN が、state と初回に許可を確かめたもので違います", retryTargetKept(moved, g, attach))
	})

	t.Run("付与先の名前が無ければ理由を返す", func(t *testing.T) {
		t.Parallel()
		d := attach
		d.TargetRole = ""
		assert.Equal(t, "付与先の role の ARN が、state と初回に許可を確かめたもので違います", retryTargetKept(state, g, d))
	})

	t.Run("作る role の ARN が別のアカウントなら理由を返す", func(t *testing.T) {
		t.Parallel()
		d := create
		d.Request.Resource = "arn:aws:iam::210987654321:role/" + svcRoleName
		assert.Equal(t, "作る role の ARN が、state の apply を行う role のアカウントと違います", retryTargetKept(state, g, d))
	})

	t.Run("扱わない Action は理由を返す", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, "拒まれた操作の Action を扱えません", retryTargetKept(state, g, retryDenial{}))
	})
}

func Test_retryGrantInEffect(t *testing.T) {
	t.Parallel()
	doc := retryDoc(t, retryOldARN, retryNewARN)
	inline := retryGrant{Kind: grantInline, Address: retryInlineAdr, Role: retryProfile, After: doc}
	state := map[string]retryStateResource{
		retryInlineAdr: {Type: inlinePolicyType, Values: map[string]any{"role": retryProfile, "policy": " " + doc}},
		svcPolicyAdr:   {Type: managedPolicyType, Values: map[string]any{"arn": svcPolicyARN, "policy": doc}},
		svcAttachAdr:   {Mode: "managed", Type: attachmentType, Values: map[string]any{"role": retryProfile, "policy_arn": svcPolicyARN}},
	}
	attach := retryGrant{Kind: grantAttach, Address: svcAttachAdr, Role: retryProfile, Policy: svcPolicyAdr, PolicyARN: svcPolicyARN, After: doc}
	update := retryGrant{Kind: grantPolicy, Address: svcPolicyAdr, Role: retryProfile, Policy: svcPolicyAdr, PolicyARN: svcPolicyARN, After: doc}

	t.Run("inline policy・付与・付いている管理 policy の更新後の本文と適用が state にあれば空", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, retryGrantInEffect(state, inline))
		assert.Empty(t, retryGrantInEffect(state, attach))
		assert.Empty(t, retryGrantInEffect(state, update))
	})

	for name, c := range map[string]struct {
		g    retryGrant
		want string
	}{
		"inline policy の role が違えば理由を返す": {retryGrant{Kind: grantInline, Address: retryInlineAdr, Role: "other", After: doc}, "自分の inline policy が state で初回の plan の変更後の文書と違います"},
		"inline policy の本文が違えば理由を返す":     {retryGrant{Kind: grantInline, Address: retryInlineAdr, Role: retryProfile, After: "{}"}, "自分の inline policy が state で初回の plan の変更後の文書と違います"},
		"管理 policy の ARN が決まっていなければ理由を返す": {retryGrant{Kind: grantAttach, Address: svcAttachAdr, Role: retryProfile, Policy: svcPolicyAdr, After: doc},
			"自分に付ける管理 policy が state で初回の plan の変更後の文書と違います"},
		"付与先が違えば理由を返す": {retryGrant{Kind: grantAttach, Address: svcAttachAdr, Role: "other", Policy: svcPolicyAdr, PolicyARN: svcPolicyARN, After: doc},
			"自分への管理 policy の付与が state にありません"},
		"付いていない管理 policy の更新は理由を返す": {retryGrant{Kind: grantPolicy, Address: svcPolicyAdr, Role: "other", Policy: svcPolicyAdr, PolicyARN: svcPolicyARN, After: doc},
			"自分への管理 policy の付与が state にありません"},
		"種類が分からなければ理由を返す": {retryGrant{Kind: "x"}, "権限の変更の種類が分かりません"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, c.want, retryGrantInEffect(state, c.g))
		})
	}
}

func Test_retryWritesPending(t *testing.T) {
	t.Parallel()
	p1 := retryParsePlan(t, svcFirstPlan(t, svcDoc(t, svcRoleARN, svcBoundaryARN)))
	ev := svcEvidence(t)
	second := func(changes ...any) retryPlan { return retryParsePlan(t, svcSecondPlan(t, changes, nil)) }

	t.Run("未完了の作成の同じ値の作成と、no-op だけなら空", func(t *testing.T) {
		t.Parallel()
		p2 := second(retryRC(svcPolicyAdr, managedPolicyType, []string{"no-op"}, nil, nil, nil), svcRoleRC(svcBoundaryARN))
		assert.Empty(t, retryWritesPending(p1, p2, ev, p2.state()))
	})

	t.Run("根拠に無い未完了は書き込ませない", func(t *testing.T) {
		t.Parallel()
		p2 := second(svcRoleInlineRC())
		e := ev
		e.Pending = []string{svcRoleAdr}
		assert.Equal(t, "2回目の plan の変更が初回に完了していない作成と更新に限られません", retryWritesPending(p1, p2, e, p2.state()))
	})

	t.Run("data の読み取りでない read は理由を返す", func(t *testing.T) {
		t.Parallel()
		p2 := second(retryRC(svcRoleAdr, roleType, []string{"read"}, nil, nil, nil))
		assert.Equal(t, "2回目の plan の変更が初回に完了していない作成と更新に限られません", retryWritesPending(p1, p2, ev, p2.state()))
	})

	t.Run("値が変われば retryValuesKept の理由を返す", func(t *testing.T) {
		t.Parallel()
		p2 := second(svcRoleRC(svcOtherARN))
		assert.Equal(t, "初回に決まっていなかった値を、初回の参照と apply の記録に照らせません", retryWritesPending(p1, p2, ev, p2.state()))
	})
}

func Test_retryValuesKept(t *testing.T) {
	t.Parallel()
	rc := func(actions []string, before, after map[string]any, unknown any) retryChange {
		var c retryChange
		c.Address, c.Mode, c.Type = retryModule+"aws_ssm_parameter.service_contract[0]", "managed", "aws_ssm_parameter"
		c.Change.Actions, c.Change.Before, c.Change.After, c.Change.AfterUnknown = actions, before, after, unknown
		return c
	}
	before := map[string]any{"id": "p", "value": "a", "tier": "Standard", "tags": map[string]any{"k": "v"}}
	after := map[string]any{"id": "p", "value": "b", "tier": "Standard", "tags": map[string]any{"k": "v"}}
	first := rc([]string{"update"}, before, after, map[string]any{"version": true})
	p1 := retryParsePlan(t, retryFirstPlan(t))
	keep := func(rc2 retryChange) string { return retryValuesKept(p1, retryEvidence{}, nil, first, rc2) }

	t.Run("更新が同じ対象の同じ書き換えなら空", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, keep(rc([]string{"update"}, before, after, map[string]any{"version": true})))
	})

	t.Run("更新が初回に書き換えなかった属性を書き換えれば、after が同じでも理由を返す", func(t *testing.T) {
		t.Parallel()
		drifted := map[string]any{"id": "p", "value": "a", "tier": "Advanced", "tags": map[string]any{"k": "v"}}
		assert.Equal(t, "2回目の plan の更新が、初回に書き換えなかった位置を書き換えます", keep(rc([]string{"update"}, drifted, after, map[string]any{"version": true})))
	})

	t.Run("更新の対象の id が違えば理由を返す", func(t *testing.T) {
		t.Parallel()
		other := map[string]any{"id": "q", "value": "a", "tier": "Standard", "tags": map[string]any{"k": "v"}}
		assert.Equal(t, "2回目の plan の更新の対象が初回と違います", keep(rc([]string{"update"}, other, after, map[string]any{"version": true})))
	})

	t.Run("入れ子の値が変われば理由を返す", func(t *testing.T) {
		t.Parallel()
		changed := map[string]any{"id": "p", "value": "b", "tier": "Standard", "tags": map[string]any{"k": "w"}}
		assert.Equal(t, "初回に決まっていた値が2回目の plan で変わります", keep(rc([]string{"update"}, before, changed, map[string]any{"version": true})))
	})

	t.Run("初回に未確定だった値が、参照の無い値に決まれば理由を返す", func(t *testing.T) {
		t.Parallel()
		known := map[string]any{"id": "p", "value": "b", "tier": "Standard", "tags": map[string]any{"k": "v"}, "version": 2.0}
		assert.Equal(t, "初回に決まっていなかった値を、初回の参照と apply の記録に照らせません", keep(rc([]string{"update"}, before, known, nil)))
	})

	t.Run("未確定の位置を読めなければ理由を返す", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, "未確定の値の位置を読めません", keep(rc([]string{"update"}, before, after, true)))
	})

	t.Run("構成に式を持つ書き込みの値が両方の plan で未確定なら理由を返す", func(t *testing.T) {
		t.Parallel()
		pending := rc([]string{"update"}, before, map[string]any{"id": "p", "tier": "Standard", "tags": map[string]any{"k": "v"}}, map[string]any{"value": true, "version": true})
		assert.Equal(t, "2回目の plan に、構成の書き込みの値で決まらないものがあります", retryValuesKept(p1, retryEvidence{}, nil, pending, pending))
	})

	t.Run("構成に式を持つ書き込みの値の入れ子に未確定が残れば理由を返す", func(t *testing.T) {
		t.Parallel()
		nested := map[string]any{"id": "p", "value": "b", "tier": "Standard", "tags": map[string]any{}}
		c := rc([]string{"update"}, before, nested, map[string]any{"version": true, "tags": map[string]any{"k": true}})
		assert.Equal(t, "2回目の plan に、構成の書き込みの値で決まらないものがあります", retryValuesKept(p1, retryEvidence{}, nil, c, c))
	})

	t.Run("入れ子の別の鍵を書き換える更新は、最上位の after が同じでも理由を返す", func(t *testing.T) {
		t.Parallel()
		b1 := map[string]any{"id": "p", "value": "b", "tier": "Standard", "tags": map[string]any{"A": "1", "B": "2"}}
		a := map[string]any{"id": "p", "value": "b", "tier": "Standard", "tags": map[string]any{"A": "9", "B": "2"}}
		b2 := map[string]any{"id": "p", "value": "b", "tier": "Standard", "tags": map[string]any{"A": "1", "B": "3"}}
		c1 := rc([]string{"update"}, b1, a, map[string]any{"version": true})
		assert.Empty(t, retryValuesKept(p1, retryEvidence{}, nil, c1, rc([]string{"update"}, b1, a, map[string]any{"version": true})))
		assert.Equal(t, "2回目の plan の更新が、初回に書き換えなかった位置を書き換えます",
			retryValuesKept(p1, retryEvidence{}, nil, c1, rc([]string{"update"}, b2, a, map[string]any{"version": true})))
	})

	t.Run("未確定の位置にだけ現れる入れ子の鍵が増えれば理由を返す", func(t *testing.T) {
		t.Parallel()
		withMask := rc([]string{"update"}, before, after, map[string]any{"version": true, "settings": map[string]any{"B": true}})
		assert.Equal(t, "初回に決まっていた値が2回目の plan で変わります", keep(withMask))
	})

	t.Run("構成に resource が無ければ理由を返す", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, "書き込む resource の構成を初回の plan から読めません", retryValuesKept(retryPlan{}, retryEvidence{}, nil, first, first))
	})

	t.Run("初回に未確定だった boundary は、作成の記録だけが欠けるか違っても理由を返す", func(t *testing.T) {
		t.Parallel()
		sp1 := retryParsePlan(t, svcFirstPlan(t, svcDoc(t, svcRoleARN, svcBoundaryARN)))
		sp2 := retryParsePlan(t, svcSecondPlan(t, nil, nil))
		rc1, _ := sp1.change(svcRoleAdr)
		rc2, _ := sp2.change(svcRoleAdr)
		state := sp2.state()
		assert.Empty(t, retryValuesKept(sp1, retryEvidence{Created: map[string]string{svcBoundaryAdr: svcBoundaryARN}}, state, rc1, rc2))
		for _, created := range []map[string]string{{}, {svcBoundaryAdr: svcOtherARN}} {
			assert.Equal(t, "初回に決まっていなかった値を、初回の参照と apply の記録に照らせません",
				retryValuesKept(sp1, retryEvidence{Created: created}, state, rc1, rc2))
		}
	})

	t.Run("構成の resource の式が null なら、未確定を許さず理由を返す", func(t *testing.T) {
		t.Parallel()
		q := retryParsePlan(t, strings.Replace(retryFirstPlan(t), `{"address":"aws_ssm_parameter.service_contract","expressions":{`, `{"address":"aws_ssm_parameter.service_contract","expressions":null,"x":{`, 1))
		assert.Equal(t, "書き込む resource の構成を初回の plan から読めません", retryValuesKept(q, retryEvidence{}, nil, first, first))
	})

	t.Run("長さの増えた配列で、初回に書き換えなかった共通の要素を書き換えれば理由を返す", func(t *testing.T) {
		t.Parallel()
		withItems := func(b, a []any) retryChange {
			return rc([]string{"update"}, map[string]any{"id": "p", "value": "a", "tier": "Standard", "tags": map[string]any{"k": "v"}, "items": b},
				map[string]any{"id": "p", "value": "a", "tier": "Standard", "tags": map[string]any{"k": "v"}, "items": a}, nil)
		}
		c1 := withItems([]any{"A"}, []any{"A", "B"})
		assert.Empty(t, retryValuesKept(p1, retryEvidence{}, nil, c1, withItems([]any{"A"}, []any{"A", "B"})))
		assert.Equal(t, "2回目の plan の更新が、初回に書き換えなかった位置を書き換えます",
			retryValuesKept(p1, retryEvidence{}, nil, c1, withItems([]any{"X", "B"}, []any{"A", "B"})))
	})

	// withRule は、構成で書いた block（rule）の、式を書いた子（days）と provider が決める子（id）を持つ作成です。
	withRule := func(unknown map[string]any) retryChange {
		after := map[string]any{"name": "/x", "value": "a", "tier": "Standard", "tags": map[string]any{"k": "v"}, "rule": []any{map[string]any{"days": 1.0}}}
		return rc([]string{"create"}, nil, after, unknown)
	}

	t.Run("構成で書いた block の、式を書いていない子が両方の plan で未確定なら空", func(t *testing.T) {
		t.Parallel()
		c := withRule(map[string]any{"rule": []any{map[string]any{"id": true}}})
		assert.Empty(t, retryValuesKept(p1, retryEvidence{}, nil, c, c))
	})

	t.Run("構成で書いた block の、式を書いた子が両方の plan で未確定なら理由を返す", func(t *testing.T) {
		t.Parallel()
		c := withRule(map[string]any{"rule": []any{map[string]any{"days": true}}})
		assert.Equal(t, "2回目の plan に、構成の書き込みの値で決まらないものがあります", retryValuesKept(p1, retryEvidence{}, nil, c, c))
	})
}

func Test_retryConfiguredUnknown(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		expr string
		u    any
		want bool
	}{
		"未確定が無ければ当たらない":                            {`{"constant_value":1}`, map[string]any{"a": false}, false},
		"引数の式の下の未確定は当たる":                           {`{"references":["aws_kms_key.x"]}`, true, true},
		"引数の式の入れ子の未確定も当たる":                         {`{"constant_value":{"k":"v"}}`, map[string]any{"k": true}, true},
		"block の式を書いた子の未確定は当たる":                    {`{"days":{"constant_value":1}}`, map[string]any{"days": true}, true},
		"block の式を書いていない子の未確定は当たらない":               {`{"days":{"constant_value":1}}`, map[string]any{"id": true}, false},
		"block の配列は添字で対応させず、どれかの要素が式を書いた子の未確定は当たる": {`[{"days":{"constant_value":1}},{}]`, []any{map[string]any{}, map[string]any{"days": true}}, true},
		"block の配列で、どの要素も式を書いていない子の未確定は当たらない":      {`[{"days":{"constant_value":1}},{}]`, []any{map[string]any{}, map[string]any{"id": true}}, false},
		"配列の要素の中身の無い object は、引数を書いていない block と読む": {`[{}]`, []any{map[string]any{"stamp": true}}, false},
		"中身の無い object の式は、関数だけの引数と区別できないので当たる":     {`{}`, map[string]any{"stamp": true}, true},
		"block の中の中身の無い object の式も当たる":             {`{"input":{}}`, map[string]any{"input": map[string]any{"stamp": true}}, true},
		"block の配列の要素の数が違えば当たる":                    {`[{"days":{"constant_value":1}}]`, []any{map[string]any{}, map[string]any{"id": true}}, true},
		"block 全体の未確定は当たる":                         {`{"days":{"constant_value":1}}`, true, true},
		"読めない式は、未確定が残れば当たる":                        {`null`, true, true},
		"入れ子の block の式を書いた孫の未確定は当たる":               {`{"filter":[{"prefix":{"constant_value":"x"}}]}`, map[string]any{"filter": []any{map[string]any{"prefix": true}}}, true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, c.want, retryConfiguredUnknown(json.RawMessage(c.expr), c.u, false))
		})
	}
}

func Test_retryHasUnknown(t *testing.T) {
	t.Parallel()
	assert.True(t, retryHasUnknown(true))
	assert.False(t, retryHasUnknown(false))
	assert.False(t, retryHasUnknown(nil))
	assert.True(t, retryHasUnknown(map[string]any{"a": false, "b": map[string]any{"c": true}}), "入れ子の object の未確定を見つける")
	assert.True(t, retryHasUnknown([]any{false, true}), "配列の要素の未確定を見つける")
	assert.False(t, retryHasUnknown(map[string]any{"a": false, "b": []any{false}}))
}

func Test_retryChangedPaths(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		before, after, unknown any
		want                   map[string]bool
	}{
		"変わらなければ空": {map[string]any{"a": "x"}, map[string]any{"a": "x"}, nil, map[string]bool{}},
		"入れ子の object の変わった鍵だけを集める": {map[string]any{"tags": map[string]any{"A": "1", "B": "2"}}, map[string]any{"tags": map[string]any{"A": "9", "B": "2"}}, nil,
			map[string]bool{"/tags/A": true}},
		"鍵が増えた位置と消えた位置を集める": {map[string]any{"tags": map[string]any{"A": "1"}}, map[string]any{"tags": map[string]any{"B": "1"}}, nil,
			map[string]bool{"/tags/A": true, "/tags/B": true}},
		"未確定の位置を変更に数える":           {map[string]any{"a": "x"}, map[string]any{}, map[string]any{"a": true}, map[string]bool{"/a": true}},
		"同じ長さの配列は要素ごとに集める":        {map[string]any{"l": []any{"a", "b"}}, map[string]any{"l": []any{"a", "c"}}, nil, map[string]bool{"/l/1": true}},
		"長さが増えた配列は、増えた位置だけを変更にする": {map[string]any{"l": []any{"a"}}, map[string]any{"l": []any{"a", "b"}}, nil, map[string]bool{"/l/1": true}},
		"長さが減った配列は、減った位置と変わった共通の位置を変更にする": {map[string]any{"l": []any{"a", "b", "c"}}, map[string]any{"l": []any{"x"}}, nil,
			map[string]bool{"/l/0": true, "/l/1": true, "/l/2": true}},
		"鍵の / と ~ を逃がす": {map[string]any{"tags": map[string]any{"a/b~": "1"}}, map[string]any{"tags": map[string]any{"a/b~": "2"}}, nil,
			map[string]bool{"/tags/a~1b~0": true}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got := map[string]bool{}
			retryChangedPaths(c.before, c.after, c.unknown, "", got)
			assert.Equal(t, c.want, got)
		})
	}
}

func Test_retryPathCovered(t *testing.T) {
	t.Parallel()
	changed := map[string]bool{"/tags/A": true, "/l": true}
	assert.True(t, retryPathCovered("/tags/A", changed))
	assert.True(t, retryPathCovered("/l/3", changed), "祖先の位置が変わっていれば覆う")
	assert.False(t, retryPathCovered("/tags/B", changed))
	assert.False(t, retryPathCovered("/tags", changed), "子の位置だけの変更は親を覆わない")
}

func Test_retryValueEqual(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		a1, u1, a2, u2 any
		want           bool
	}{
		"同じ文字列は同じ":             {"a", nil, "a", nil, true},
		"違う文字列は違う":             {"a", nil, "b", nil, false},
		"null と値は違う":           {nil, nil, "a", nil, false},
		"両方で未確定なら同じ":           {nil, true, nil, true, true},
		"未確定から決まれば違う":          {nil, true, "a", nil, false},
		"決まっていた値が未確定に戻れば違う":    {"a", nil, nil, true, false},
		"入れ子の object を鍵ごとに比べる": {map[string]any{"a": "x"}, nil, map[string]any{"a": "x"}, nil, true},
		"入れ子の鍵が増えれば違う":         {map[string]any{"a": "x"}, nil, map[string]any{"a": "x", "b": "y"}, nil, false},
		"入れ子の未確定の位置を比べる":       {map[string]any{}, map[string]any{"a": true}, map[string]any{}, map[string]any{"a": true}, true},
		"入れ子の未確定が決まれば違う":       {map[string]any{}, map[string]any{"a": true}, map[string]any{"a": "x"}, map[string]any{}, false},
		"配列を要素ごとに比べる":          {[]any{"a", nil}, []any{false, true}, []any{"a", nil}, []any{false, true}, true},
		"配列の長さが違えば違う":          {[]any{"a"}, nil, []any{"a", "b"}, nil, false},
		"配列と object は違う":       {[]any{}, nil, map[string]any{}, nil, false},
		"object と配列は違う":        {map[string]any{}, nil, []any{}, nil, false},
		"JSON の数は値で比べる":        {3600.0, nil, 3600.0, nil, true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, c.want, retryValueEqual(c.a1, c.u1, c.a2, c.u2))
		})
	}
}

func Test_unknownChild(t *testing.T) {
	t.Parallel()
	assert.Equal(t, true, unknownChild(map[string]any{"a": true}, "a"))
	assert.Nil(t, unknownChild(map[string]any{"a": true}, "b"))
	assert.Nil(t, unknownChild(true, "a"))
}

func Test_unknownItem(t *testing.T) {
	t.Parallel()
	assert.Equal(t, true, unknownItem([]any{false, true}, 1))
	assert.Nil(t, unknownItem([]any{false}, 1), "範囲の外は位置を持たない")
	assert.Nil(t, unknownItem(true, 0))
}

func Test_unionKeys(t *testing.T) {
	t.Parallel()
	assert.Equal(t, []string{"a", "b", "c"}, unionKeys(map[string]any{"c": 1, "a": 1}, nil, map[string]any{"b": 1, "a": 2}))
	assert.Empty(t, unionKeys())
}

func Test_canonicalJSON(t *testing.T) {
	t.Parallel()
	assert.Equal(t, canonicalJSON(`{"b":1,"a":[2]}`), canonicalJSON("{ \"a\": [2],\n \"b\": 1 }"))
	assert.Equal(t, "{", canonicalJSON("{"))
	assert.Equal(t, canonicalJSON(`{"n":1,"m":[0.5]}`), canonicalJSON(`{"n":1.0,"m":[5e-1]}`))
	assert.Equal(t, canonicalJSON(`{"n":1}`), canonicalJSON(`{"n":10E-1}`))
	assert.NotEqual(t, canonicalJSON(`{"n":9007199254740992}`), canonicalJSON(`{"n":9007199254740993}`))
	assert.NotEqual(t, canonicalJSON(`{"n":0.1}`), canonicalJSON(`{"n":0.10000000000000001}`))
	for _, doc := range []string{`{"n":1}]`, `{"n":1}}`, `{"n":1}{}`} {
		assert.Equal(t, doc, canonicalJSON(doc), doc)
	}
}

func Test_canonicalNumbers(t *testing.T) {
	t.Parallel()

	t.Run("入れ子の数を、値の同じものが同じ字面になる10進にする", func(t *testing.T) {
		t.Parallel()
		got, ok := canonicalNumbers(map[string]any{"a": []any{json.Number("1.50"), json.Number("2e2")}, "s": "1.0"})
		require.True(t, ok)
		assert.Equal(t, map[string]any{"a": []any{json.Number("1.5"), json.Number("200")}, "s": "1.0"}, got)
	})

	t.Run("読めない数が在れば false", func(t *testing.T) {
		t.Parallel()
		for _, v := range []any{json.Number("x"), []any{json.Number("1e")}, map[string]any{"a": json.Number("")}} {
			_, ok := canonicalNumbers(v)
			assert.False(t, ok, v)
		}
	})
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

func Test_policyAllows(t *testing.T) {
	t.Parallel()
	attach := func(policy string) retryRequest {
		return retryRequest{Action: attachAction, Resource: retryRoleArnValue, ConditionKey: policyARNKey, ConditionValue: policy}
	}
	create := func(role, boundary string) retryRequest {
		return retryRequest{Action: createRoleAction, Resource: role, ConditionKey: boundaryKey, ConditionValue: boundary}
	}
	svc := svcDoc(t, svcRoleARN, svcBoundaryARN)

	for name, c := range map[string]struct {
		doc         string
		req         retryRequest
		allowed, ok bool
	}{
		"条件の ARN に当たれば許す":                     {retryDoc(t, retryNewARN), attach(retryNewARN), true, true},
		"条件の ARN に当たらなければ許さない":                {retryDoc(t, retryOldARN), attach(retryNewARN), false, true},
		"空の文書は許さない":                           {"", attach(retryNewARN), false, true},
		"wildcard の条件も照らす":                    {strings.Replace(retryDoc(t, retryOldARN), retryOldARN, "arn:aws:iam::123456789012:policy/tabp-*", 1), attach(retryNewARN), true, true},
		"Statement が1つの object でも読む":          {`{"Statement":{"Effect":"Allow","Action":"iam:*","Resource":"*"}}`, attach(retryNewARN), true, true},
		"Action が当たらなければ許さない":                 {`{"Statement":[{"Effect":"Allow","Action":"iam:Get*","Resource":"*"}]}`, attach(retryNewARN), false, true},
		"Resource が当たらなければ許さない":               {`{"Statement":[{"Effect":"Allow","Action":"iam:*","Resource":"arn:aws:iam::123456789012:role/x"}]}`, attach(retryNewARN), false, true},
		"対象に当たりうる Deny があれば評価できない":            {retryWithDeny(t, "iam:*"), attach(retryNewARN), false, false},
		"対象に当たらない Deny は許可を妨げない":              {retryWithDeny(t, "s3:*"), attach(retryNewARN), true, true},
		"Resource の policy の変数は評価できない":        {`{"Statement":[{"Effect":"Allow","Action":"iam:*","Resource":"arn:aws:iam::${aws:PrincipalAccount}:role/*"}]}`, attach(retryNewARN), false, false},
		"NotAction の Allow は評価できない":           {`{"Statement":[{"Effect":"Allow","NotAction":"s3:*","Resource":"*"}]}`, attach(retryNewARN), false, false},
		"ほかの条件の鍵は評価できない":                      {`{"Statement":[{"Effect":"Allow","Action":"iam:*","Resource":"*","Condition":{"StringEquals":{"aws:ResourceTag/x":"y"}}}]}`, attach(retryNewARN), false, false},
		"読めない JSON は評価できない":                   {"{", attach(retryNewARN), false, false},
		"Effect が読めなければ評価できない":                {`{"Statement":[{"Effect":"Maybe","Action":"iam:*","Resource":"*"}]}`, attach(retryNewARN), false, false},
		"role の作成を、その role と boundary に限って許す": {svc, create(svcRoleARN, svcBoundaryARN), true, true},
		"別の boundary の role の作成は許さない":         {svc, create(svcRoleARN, svcOtherARN), false, true},
		"別の名前の role の作成は許さない":                 {svc, create(retryRoleArnValue, svcBoundaryARN), false, true},
		"Action の大小文字は区別しない":                  {strings.Replace(svc, "iam:CreateRole", "IAM:createrole", 1), create(svcRoleARN, svcBoundaryARN), true, true},
		"Action の当たらない文の条件は読まない":              {svc, create(svcRoleARN, svcBoundaryARN), true, true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			allowed, ok := policyAllows(c.doc, c.req)
			assert.Equal(t, c.allowed, allowed)
			assert.Equal(t, c.ok, ok)
		})
	}
}

func Test_conditionAllows(t *testing.T) {
	t.Parallel()
	req := retryRequest{Action: attachAction, ConditionKey: policyARNKey, ConditionValue: retryNewARN}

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
		"要求の鍵でない鍵は評価できない":               {`{"StringEquals":{"iam:PermissionsBoundary":"` + retryNewARN + `"}}`, false, false},
		"否定の演算子は評価できない":                 {`{"ArnNotEquals":{"iam:PolicyARN":"x"}}`, false, false},
		"集合の演算子は評価できない":                 {`{"ForAnyValue:ArnLike":{"iam:PolicyARN":"x"}}`, false, false},
		"policy の変数は評価できない":             {`{"ArnLike":{"iam:PolicyARN":"arn:aws:iam::${aws:PrincipalAccount}:policy/*"}}`, false, false},
		"値が空の配列なら評価できない":                {`{"ArnLike":{"iam:PolicyARN":[]}}`, false, false},
		"読めない形は評価できない":                  {`[]`, false, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var raw json.RawMessage
			if c.cond != "" {
				raw = json.RawMessage(c.cond)
			}
			match, ok := conditionAllows(raw, req)
			assert.Equal(t, c.match, match)
			assert.Equal(t, c.ok, ok)
		})
	}

	t.Run("要求が条件の鍵を持たなければ、条件のある文は評価できない", func(t *testing.T) {
		t.Parallel()
		_, ok := conditionAllows(json.RawMessage(`{"StringEquals":{"iam:PolicyARN":"x"}}`), retryRequest{})
		assert.False(t, ok)
	})

	t.Run("条件の鍵を持たない要求は、Condition を省いた文だけを満たし、空の Condition も評価できない", func(t *testing.T) {
		t.Parallel()
		keyless := retryRequest{Action: createPolicyAction, Resource: pbBoundaryARN}
		match, ok := conditionAllows(nil, keyless)
		assert.True(t, match)
		assert.True(t, ok)
		for _, raw := range []string{`{}`, `null`, `{"StringEquals":{}}`, `{"StringEquals":{"aws:RequestTag/x":"y"}}`} {
			match, ok := conditionAllows(json.RawMessage(raw), keyless)
			assert.False(t, match, raw)
			assert.False(t, ok, raw)
		}
	})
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

// driftFirst は、drift の説明の元になる初回の plan です。apply を行う role と別の role の inline policy の更新、付与の作成を
// 持ち、完了は ev（driftDone）が決める。
func driftFirst(t *testing.T) retryPlan {
	t.Helper()
	inline := func(adr, role, name, doc string) retryChange {
		var rc retryChange
		require.NoError(t, json.Unmarshal([]byte(retryJSON(t, retryRC(adr, inlinePolicyType, []string{"update"},
			map[string]any{"role": role, "name": name, "policy": "{}"}, map[string]any{"role": role, "name": name, "policy": doc}, nil))), &rc))
		return rc
	}
	var attach retryChange
	require.NoError(t, json.Unmarshal([]byte(retryJSON(t, retryRC("att", attachmentType, []string{"create"}, nil, map[string]any{"role": "r", "policy_arn": "arn:new"}, nil))), &attach))
	return retryPlan{ResourceChanges: []retryChange{
		inline("own", "r", "own", `{"b":1, "a":2}`),
		inline("other", "o", "apply", `{"c":3}`),
		attach,
	}}
}

// driftDone は、driftFirst の3つの書き込みがどれも完了した記録です。
var driftDone = retryEvidence{Completed: []string{"own", "other", "att"}}

func driftState() map[string]retryStateResource {
	return map[string]retryStateResource{"att": {Address: "att", Mode: "managed", Type: attachmentType, Values: map[string]any{"role": "r", "policy_arn": "arn:new"}}}
}

func driftRC(t *testing.T, role string, before, after map[string]any) retryChange {
	t.Helper()
	b := map[string]any{"name": role}
	a := map[string]any{"name": role}
	for k, v := range before {
		b[k] = v
	}
	for k, v := range after {
		a[k] = v
	}
	var rc retryChange
	require.NoError(t, json.Unmarshal([]byte(retryJSON(t, retryRC("module.x.aws_iam_role."+role, roleType, []string{"update"}, b, a, nil))), &rc))
	return rc
}

func Test_retryDriftExplained(t *testing.T) {
	t.Parallel()
	p1 := driftFirst(t)
	st := driftState()
	ok := driftRC(t, "o", map[string]any{"inline_policy": []any{map[string]any{"name": "apply", "policy": "{}"}}},
		map[string]any{"inline_policy": []any{map[string]any{"name": "apply", "policy": `{"c":3}`}}})

	t.Run("drift が無ければ空", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, retryDriftExplained(p1, nil, driftDone, st))
	})

	t.Run("apply を行う role と別の role でも、初回に完了したその role の inline policy で説明できれば空", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, retryDriftExplained(p1, []retryChange{ok}, driftDone, st))
	})

	t.Run("説明できないものだけを、address と属性の名前で並べる", func(t *testing.T) {
		t.Parallel()
		bad := driftRC(t, "p", map[string]any{"assume_role_policy": "x", "inline_policy": nil}, map[string]any{"assume_role_policy": "y", "inline_policy": nil})
		bad2 := driftRC(t, "q", map[string]any{"inline_policy": nil}, map[string]any{"inline_policy": []any{map[string]any{"name": "z", "policy": "{}"}}})
		assert.Equal(t, "2回目の plan に、初回の apply の書き込みで説明できない drift があります: module.x.aws_iam_role.p（assume_role_policy）、module.x.aws_iam_role.q（inline_policy）",
			retryDriftExplained(p1, []retryChange{ok, bad, bad2}, driftDone, st))
	})

	t.Run("address の key と schema の形でない属性の名前を伏せる", func(t *testing.T) {
		t.Parallel()
		bad := driftRC(t, "p", map[string]any{"Weird Key": 1}, map[string]any{"Weird Key": 2})
		bad.Address = `module.x.aws_iam_role.this["secret-name"]`
		got := retryDriftExplained(p1, []retryChange{bad}, driftDone, st)
		assert.NotContains(t, got, "secret-name")
		assert.NotContains(t, got, "Weird Key")
		assert.Contains(t, got, "<伏せた属性>")
		digits := driftRC(t, "p", map[string]any{"policy_123456789012": 1}, map[string]any{"policy_123456789012": 2})
		digits.Address = "module.x.aws_iam_role.r123456789012"
		got = retryDriftExplained(p1, []retryChange{digits}, driftDone, st)
		assert.NotRegexp(t, `[0-9]{12}`, got)
		assert.Contains(t, got, "<伏せた address>")
	})

	t.Run("初回の付与の完了が別の role を対象にすれば、state と drift の role の同じ ARN でも理由を返す", func(t *testing.T) {
		t.Parallel()
		drift := driftRC(t, "r", map[string]any{"managed_policy_arns": []any{"arn:old"}}, map[string]any{"managed_policy_arns": []any{"arn:old", "arn:new"}})
		require.Empty(t, retryDriftExplained(p1, []retryChange{drift}, driftDone, st))
		q := driftFirst(t)
		q.ResourceChanges[2].Change.After["role"] = "o"
		assert.Equal(t, "2回目の plan に、初回の apply の書き込みで説明できない drift があります: module.x.aws_iam_role.r（managed_policy_arns）",
			retryDriftExplained(q, []retryChange{drift}, driftDone, st))
	})

	t.Run("ARN が初回に決まらない付与は、参照する管理 policy の作成の記録だけで決め、別の policy の作成の記録が同じ ARN でも理由を返す", func(t *testing.T) {
		t.Parallel()
		var p retryPlan
		require.NoError(t, json.Unmarshal([]byte(retryNamedFirstPlan(t)), &p))
		p.dir = retrySourceDir(t)
		state := map[string]retryStateResource{retryAttachAdr: {Address: retryAttachAdr, Mode: "managed", Type: attachmentType,
			Values: map[string]any{"role": retryRoleName, "policy_arn": retryNewARN}}}
		drift := driftRC(t, retryRoleName, map[string]any{"managed_policy_arns": []any{retryOldARN}}, map[string]any{"managed_policy_arns": []any{retryOldARN, retryNewARN}})
		done := []string{retryAttachAdr}
		require.Empty(t, retryDriftExplained(p, []retryChange{drift}, retryEvidence{Completed: done, Created: map[string]string{retryPolicyAdr: retryNewARN}}, state))
		other := retryEvidence{Completed: done, Created: map[string]string{retryModule + "aws_iam_policy.other[0]": retryNewARN}}
		assert.Equal(t, "2回目の plan に、初回の apply の書き込みで説明できない drift があります: module.x.aws_iam_role."+retryRoleName+"（managed_policy_arns）",
			retryDriftExplained(p, []retryChange{drift}, other, state))
	})

	t.Run("説明の元の書き込みに完了の記録が無ければ（開始だけで終わったものを含む）理由を返す", func(t *testing.T) {
		t.Parallel()
		assert.NotEmpty(t, retryDriftExplained(p1, []retryChange{ok}, retryEvidence{Completed: []string{"own", "att"}}, st))
	})
}

func Test_retryChangedAttrs(t *testing.T) {
	t.Parallel()
	assert.Equal(t, []string{"a", "c", "d"}, retryChangedAttrs(map[string]any{"a": 1, "b": []any{"x"}, "c": 1}, map[string]any{"a": 2, "b": []any{"x"}, "d": 1}))
	assert.Empty(t, retryChangedAttrs(map[string]any{"a": nil}, map[string]any{"a": nil}))
	assert.Equal(t, []string{"name"}, retryChangedAttrs(nil, map[string]any{"name": "r"}))
}

func Test_retryOwnRoleDrift(t *testing.T) {
	t.Parallel()
	p1 := driftFirst(t)
	st := driftState()
	inlineOK := map[string]any{"inline_policy": []any{map[string]any{"name": "own", "policy": `{"a":2,"b":1}`}}}
	inlineBefore := map[string]any{"inline_policy": []any{map[string]any{"name": "own", "policy": "{}"}}}
	check := func(rc retryChange) bool {
		return retryOwnRoleDrift(p1, rc, retryChangedAttrs(rc.Change.Before, rc.Change.After), driftDone, st)
	}

	t.Run("inline_policy の変わった要素が初回の変更後の本文と同じ（JSON として）なら真", func(t *testing.T) {
		t.Parallel()
		assert.True(t, check(driftRC(t, "r", inlineBefore, inlineOK)))
	})

	t.Run("managed_policy_arns が初回に完了した付与の ARN だけ増えれば真", func(t *testing.T) {
		t.Parallel()
		assert.True(t, check(driftRC(t, "r", map[string]any{"managed_policy_arns": []any{"arn:old"}}, map[string]any{"managed_policy_arns": []any{"arn:old", "arn:new"}})))
	})

	cases := map[string]retryChange{
		"書き込みの無い role":                                 driftRC(t, "none", inlineBefore, inlineOK),
		"inline_policy・managed_policy_arns のほかの属性が混ざる": driftRC(t, "r", map[string]any{"inline_policy": inlineBefore["inline_policy"], "max_session_duration": 3600}, map[string]any{"inline_policy": inlineOK["inline_policy"], "max_session_duration": 7200}),
		"inline_policy の本文が初回の変更後と違う":                  driftRC(t, "r", inlineBefore, map[string]any{"inline_policy": []any{map[string]any{"name": "own", "policy": `{"a":9}`}}}),
		"managed_policy_arns に完了していない付与の ARN が増える":     driftRC(t, "r", map[string]any{"managed_policy_arns": nil}, map[string]any{"managed_policy_arns": []any{"arn:x"}}),
		"managed_policy_arns が減る":                      driftRC(t, "r", map[string]any{"managed_policy_arns": []any{"arn:old"}}, map[string]any{"managed_policy_arns": []any{}}),
		"inline_policy が配列でない":                         driftRC(t, "r", inlineBefore, map[string]any{"inline_policy": "x"}),
		"inline_policy の要素の本文が文字列でない":                  driftRC(t, "r", inlineBefore, map[string]any{"inline_policy": []any{map[string]any{"name": "own", "policy": 1}}}),
	}
	for name, rc := range cases {
		t.Run(name+"なら偽", func(t *testing.T) {
			t.Parallel()
			assert.False(t, check(rc))
		})
	}

	t.Run("初回に作った role の tags が空の表し方だけ変わり、inline_policy が完了した inline policy の写しなら真", func(t *testing.T) {
		t.Parallel()
		rc := copyDrifts(t)[0]
		assert.True(t, retryOwnRoleDrift(copyFirst(t), rc, retryChangedAttrs(rc.Change.Before, rc.Change.After), copyDone, copyState()))
	})

	t.Run("作っていない role の tags が変わるなら偽", func(t *testing.T) {
		t.Parallel()
		assert.False(t, check(driftRC(t, "r", map[string]any{"tags": nil}, map[string]any{"tags": map[string]any{}})))
	})

	t.Run("role でない型、更新でない操作、名前が変わる、before が無いなら偽", func(t *testing.T) {
		t.Parallel()
		rc := driftRC(t, "r", inlineBefore, inlineOK)
		other := rc
		other.Type = inlinePolicyType
		assert.False(t, check(other))
		replace := rc
		replace.Change.Actions = []string{"delete", "create"}
		assert.False(t, check(replace))
		renamed := driftRC(t, "r", inlineBefore, inlineOK)
		renamed.Change.After = map[string]any{"name": "s", "inline_policy": inlineOK["inline_policy"]}
		assert.False(t, check(renamed))
		nobefore := rc
		nobefore.Change.Before = nil
		assert.False(t, check(nobefore))
	})
}

func Test_retryDoneRoleWrites(t *testing.T) {
	t.Parallel()
	p1 := driftFirst(t)

	t.Run("完了した inline policy の名前と本文、付与の state の ARN を、その role に限って集める", func(t *testing.T) {
		t.Parallel()
		inline, attached, ok := retryDoneRoleWrites(p1, driftDone, driftState(), "r")
		require.True(t, ok)
		assert.Equal(t, map[string]string{"own": `{"a":2,"b":1}`}, inline)
		assert.Equal(t, map[string]bool{"arn:new": true}, attached)
	})

	t.Run("完了の記録の無い書き込みは集めない", func(t *testing.T) {
		t.Parallel()
		inline, attached, ok := retryDoneRoleWrites(p1, retryEvidence{}, driftState(), "r")
		require.True(t, ok)
		assert.Empty(t, inline)
		assert.Empty(t, attached)
	})

	t.Run("付与の ARN が初回の plan と state で違えば（別の role の同じ ARN を含む）偽", func(t *testing.T) {
		t.Parallel()
		for _, st := range []map[string]retryStateResource{
			{"att": {Type: attachmentType, Values: map[string]any{"role": "r", "policy_arn": "arn:other"}}},
			{"att": {Type: attachmentType, Values: map[string]any{"role": "o", "policy_arn": "arn:new"}}},
		} {
			_, _, ok := retryDoneRoleWrites(p1, driftDone, st, "r")
			assert.False(t, ok)
		}
	})

	t.Run("付与の更新は説明の元にしないので偽", func(t *testing.T) {
		t.Parallel()
		q := driftFirst(t)
		q.ResourceChanges[2].Change.Actions = []string{"update"}
		_, _, ok := retryDoneRoleWrites(q, driftDone, driftState(), "r")
		assert.False(t, ok)
	})

	t.Run("完了した付与の ARN を state で読めなければ偽", func(t *testing.T) {
		t.Parallel()
		st := map[string]retryStateResource{"att": {Type: attachmentType, Values: map[string]any{"role": "r"}}}
		_, _, ok := retryDoneRoleWrites(p1, driftDone, st, "r")
		assert.False(t, ok)
	})

	t.Run("完了した inline policy の本文が初回に決まっていなければ偽", func(t *testing.T) {
		t.Parallel()
		q := driftFirst(t)
		q.ResourceChanges[0].Change.After["policy"] = nil
		_, _, ok := retryDoneRoleWrites(q, driftDone, driftState(), "r")
		assert.False(t, ok)
		q.ResourceChanges[0].Change.After["policy"] = "not json"
		_, _, ok = retryDoneRoleWrites(q, driftDone, driftState(), "r")
		assert.False(t, ok)
	})
}

func Test_retryInlineDriftExplained(t *testing.T) {
	t.Parallel()
	el := func(name, doc string) any { return map[string]any{"name": name, "policy": doc} }
	done := map[string]string{"a": `{"x":1}`}
	assert.True(t, retryInlineDriftExplained([]any{el("a", "{}"), el("b", "{}")}, []any{el("a", `{ "x": 1 }`), el("b", "{}")}, done))
	assert.True(t, retryInlineDriftExplained(nil, []any{el("a", `{"x":1}`)}, done))
	assert.False(t, retryInlineDriftExplained([]any{el("a", "{}"), el("b", "{}")}, []any{el("a", `{"x":1}`)}, done), "要素が減る")
	assert.False(t, retryInlineDriftExplained([]any{el("b", "{}")}, []any{el("b", `{"y":1}`)}, done), "完了していない名前の本文が変わる")
	assert.False(t, retryInlineDriftExplained([]any{el("a", "{}")}, []any{el("a", `{"x":2}`)}, done), "本文が違う")
	assert.False(t, retryInlineDriftExplained("x", nil, done))
	assert.False(t, retryInlineDriftExplained(nil, []any{el("new", "")}, done), "完了の無い名前の空の本文")
	assert.False(t, retryInlineDriftExplained([]any{map[string]any{"name": "a", "policy": `{"x":1}`, "extra": 1}}, []any{map[string]any{"name": "a", "policy": `{"x":1}`, "extra": 2}}, done), "未知の鍵だけの変化")
}

func Test_retryInlineEntries(t *testing.T) {
	t.Parallel()
	got, ok := retryInlineEntries([]any{map[string]any{"name": "a", "policy": `{ "x" : 1 }`}})
	require.True(t, ok)
	assert.Equal(t, map[string]string{"a": `{"x":1}`}, got)
	got, ok = retryInlineEntries(nil)
	require.True(t, ok)
	assert.Empty(t, got)
	for name, v := range map[string]any{
		"配列でない":          map[string]any{},
		"要素が object でない": []any{"x"},
		"名前が空":           []any{map[string]any{"name": "", "policy": "{}"}},
		"本文が文字列でない":      []any{map[string]any{"name": "a", "policy": 1}},
		"名前が重なる":         []any{map[string]any{"name": "a", "policy": "{}"}, map[string]any{"name": "a", "policy": "{}"}},
	} {
		_, ok := retryInlineEntries(v)
		assert.False(t, ok, name)
	}
}

func Test_retryAttachDriftExplained(t *testing.T) {
	t.Parallel()
	done := map[string]bool{"n": true}
	assert.True(t, retryAttachDriftExplained([]any{"o"}, []any{"o", "n"}, done))
	assert.True(t, retryAttachDriftExplained(nil, []any{"n"}, done))
	assert.False(t, retryAttachDriftExplained([]any{"o"}, []any{"n"}, done), "減る")
	assert.False(t, retryAttachDriftExplained(nil, []any{"x"}, done), "完了していない付与の ARN")
	assert.False(t, retryAttachDriftExplained("x", nil, done))
}

func Test_retryStringSet(t *testing.T) {
	t.Parallel()
	got, ok := retryStringSet([]any{"a", "b", "a"})
	require.True(t, ok)
	assert.Equal(t, map[string]bool{"a": true, "b": true}, got)
	got, ok = retryStringSet(nil)
	require.True(t, ok)
	assert.Empty(t, got)
	for _, v := range []any{"x", []any{1}, []any{""}} {
		_, ok := retryStringSet(v)
		assert.False(t, ok)
	}
}

func Test_retryCompleted(t *testing.T) {
	t.Parallel()
	rc := func(adr string, actions ...string) retryChange {
		return retryChange{Address: adr, Mode: "managed", Change: struct {
			Actions      []string        `json:"actions"`
			Before       map[string]any  `json:"before"`
			After        map[string]any  `json:"after"`
			AfterUnknown any             `json:"after_unknown"`
			Importing    json.RawMessage `json:"importing"`
		}{Actions: actions}}
	}
	plan := retryPlan{ResourceChanges: []retryChange{rc("done", "update"), rc("started", "update"), rc("twice", "create"), rc("other", "create"), rc("del", "delete")}}
	ev := applyEvents{
		Started:   map[string][]applyHook{"started": {{Action: "update"}}},
		Completed: map[string][]applyHook{"done": {{Action: "update"}}, "twice": {{Action: "create"}, {Action: "create"}}, "other": {{Action: "update"}}, "del": {{Action: "delete"}}},
	}
	assert.Equal(t, []string{"done"}, retryCompleted(plan, ev))
}

func Test_retryPublicAttrs(t *testing.T) {
	t.Parallel()
	assert.Equal(t, []string{"inline_policy", "<伏せた属性>", "<伏せた属性>"}, retryPublicAttrs([]string{"inline_policy", "a b", "policy_123456789012"}))
	assert.Empty(t, retryPublicAttrs(nil))
}

func Test_retryDoneAttachARN(t *testing.T) {
	t.Parallel()
	p1 := driftFirst(t)
	arn, ok := retryDoneAttachARN(p1, driftDone, p1.ResourceChanges[2])
	require.True(t, ok)
	assert.Equal(t, "arn:new", arn)

	t.Run("初回に決まらず、未確定でもないなら偽", func(t *testing.T) {
		t.Parallel()
		q := driftFirst(t)
		delete(q.ResourceChanges[2].Change.After, "policy_arn")
		_, ok := retryDoneAttachARN(q, driftDone, q.ResourceChanges[2])
		assert.False(t, ok)
	})

	t.Run("未確定なら、構成の参照が結ぶ管理 policy の作成の記録で決める", func(t *testing.T) {
		t.Parallel()
		named := retryNamedFirstPlan(t)
		var p retryPlan
		require.NoError(t, json.Unmarshal([]byte(named), &p))
		p.dir = retrySourceDir(t)
		at, found := p.change(retryAttachAdr)
		require.True(t, found)
		got, ok := retryDoneAttachARN(p, retryEvidence{Created: map[string]string{retryPolicyAdr: retryNewARN}}, at)
		require.True(t, ok)
		assert.Equal(t, retryNewARN, got)
		_, ok = retryDoneAttachARN(p, retryEvidence{}, at)
		assert.False(t, ok, "作成の記録が無い")
	})
}

func Test_retryJSONObject(t *testing.T) {
	t.Parallel()
	assert.True(t, retryJSONObject(`{"a":1}`))
	for _, doc := range []string{"", "null", "[1]", "x", `"s"`} {
		assert.False(t, retryJSONObject(doc), doc)
	}
}

func Test_retryOwnAccountARN(t *testing.T) {
	t.Parallel()
	state := map[string]retryStateResource{
		svcProfileAdr: {Mode: "managed", Type: roleType, Values: map[string]any{"name": retryProfile, "arn": svcProfileARN}},
	}
	rc := func(after map[string]any) retryChange {
		var c retryChange
		c.Change.After = after
		return c
	}

	t.Run("別のアカウントと partition の apply を行う role からは、そのアカウントと partition の ARN を組む", func(t *testing.T) {
		t.Parallel()
		other := map[string]retryStateResource{svcProfileAdr: {Mode: "managed", Type: roleType,
			Values: map[string]any{"name": retryProfile, "arn": "arn:aws-us-gov:iam::210987654321:role/ci/" + retryProfile}}}
		got, ok := retryOwnAccountARN(other, retryProfile, rc(map[string]any{"name": "x", "path": "/"}), "policy")
		require.True(t, ok)
		assert.Equal(t, "arn:aws-us-gov:iam::210987654321:policy/x", got)
	})

	t.Run("state の role の ARN に role の区切りが無ければ組まない", func(t *testing.T) {
		t.Parallel()
		broken := map[string]retryStateResource{svcProfileAdr: {Mode: "managed", Type: roleType,
			Values: map[string]any{"name": retryProfile, "arn": "arn:aws:iam::123456789012:user/" + retryProfile}}}
		got, ok := retryOwnAccountARN(broken, retryProfile, rc(map[string]any{"name": "x", "path": "/"}), "policy")
		assert.False(t, ok)
		assert.Empty(t, got)
	})

	t.Run("apply を行う role のアカウントに、kind と path と名前をつなぐ", func(t *testing.T) {
		t.Parallel()
		got, ok := retryOwnAccountARN(state, retryProfile, rc(map[string]any{"name": "x", "path": "/ci/"}), "policy")
		require.True(t, ok)
		assert.Equal(t, "arn:aws:iam::123456789012:policy/ci/x", got)
	})

	for name, c := range map[string]struct {
		profile string
		after   map[string]any
	}{
		"名前が無ければ組まない":                      {retryProfile, map[string]any{"path": "/"}},
		"path が / で始まらなければ組まない":            {retryProfile, map[string]any{"name": "x", "path": "ci/"}},
		"path が / で終わらなければ組まない":            {retryProfile, map[string]any{"name": "x", "path": "/ci"}},
		"apply を行う role が state に無ければ組まない": {"other", map[string]any{"name": "x", "path": "/"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got, ok := retryOwnAccountARN(state, c.profile, rc(c.after), "policy")
			assert.False(t, ok)
			assert.Empty(t, got)
		})
	}
}

func Test_retryOwnAccount(t *testing.T) {
	t.Parallel()
	state := map[string]retryStateResource{
		svcProfileAdr: {Mode: "managed", Type: roleType, Values: map[string]any{"name": retryProfile, "arn": svcProfileARN}},
	}
	assert.True(t, retryOwnAccount(state, retryProfile, pbBoundaryARN, "policy"))
	assert.False(t, retryOwnAccount(state, retryProfile, pbBoundaryARN, "role"), "kind が違えば同じアカウントでも外れる")
	assert.False(t, retryOwnAccount(state, retryProfile, "arn:aws:iam::210987654321:policy/x", "policy"))
	assert.False(t, retryOwnAccount(state, "other", pbBoundaryARN, "policy"), "role が state に無ければ外れる")
	broken := map[string]retryStateResource{svcProfileAdr: {Mode: "managed", Type: roleType,
		Values: map[string]any{"name": retryProfile, "arn": "arn:aws:iam::123456789012:user/" + retryProfile}}}
	assert.False(t, retryOwnAccount(broken, retryProfile, pbBoundaryARN, "policy"), "role の ARN に role の区切りが無ければ外れる")
}

// copyRC は、actions の変更 rc を、retryRC の形から読みます。
func copyRC(t *testing.T, address, typ string, actions []string, before, after map[string]any) retryChange {
	t.Helper()
	var rc retryChange
	require.NoError(t, json.Unmarshal([]byte(retryJSON(t, retryRC(address, typ, actions, before, after, nil))), &rc))
	return rc
}

const (
	copyRoleAdr   = "module.x.aws_iam_role.n"
	copyPolicyAdr = "module.x.aws_iam_policy.m"
	copyExclAdr   = "module.x.aws_iam_role_policy_attachments_exclusive.core"
	copyKeyAdr    = "module.s.aws_kms_key.this"
)

// copyFirst は、sandbox の identity root のやり直しの形の初回の plan です。role n と、その inline policy、管理 policy m を
// 作り、m を role core に付け、鍵の Key Policy を更新する。core の一覧を排他的に持つ resource の更新は、付与の後に置かれ、
// 拒否で着手されない。
func copyFirst(t *testing.T) retryPlan {
	t.Helper()
	return retryPlan{ResourceChanges: []retryChange{
		copyRC(t, copyRoleAdr, roleType, []string{"create"}, nil, map[string]any{"name": "n"}),
		copyRC(t, "added", inlinePolicyType, []string{"create"}, nil, map[string]any{"role": "n", "name": "added", "policy": `{"d":4}`}),
		copyRC(t, copyPolicyAdr, managedPolicyType, []string{"create"}, nil, map[string]any{"name": "m"}),
		copyRC(t, "matt", attachmentType, []string{"create"}, nil, map[string]any{"role": "core", "policy_arn": "arn:m"}),
		copyRC(t, "kp", keyPolicyType, []string{"update"}, map[string]any{"key_id": "kid", "policy": `{"k":0}`}, map[string]any{"key_id": "kid", "policy": `{"k":1,"j":[2]}`}),
		copyRC(t, copyExclAdr, exclusiveType, []string{"update"}, map[string]any{"role_name": "core", "policy_arns": []any{"arn:a"}}, map[string]any{"role_name": "core", "policy_arns": []any{"arn:a", "arn:m"}}),
	}}
}

// copyDone は、copyFirst の書き込みのうち、一覧を排他的に持つ resource の更新のほかが完了した記録です。
var copyDone = retryEvidence{Completed: []string{copyRoleAdr, "added", copyPolicyAdr, "matt", "kp"}}

func copyState() map[string]retryStateResource {
	return map[string]retryStateResource{"matt": {Address: "matt", Mode: "managed", Type: attachmentType, Values: map[string]any{"role": "core", "policy_arn": "arn:m"}}}
}

// copyDrifts は、2回目の plan の drift の実の形です（作った role の inline_policy と tags、作った policy の付与の数と tags、
// 着手されなかった一覧の resource の policy_arns、鍵の policy）。
func copyDrifts(t *testing.T) []retryChange {
	t.Helper()
	return []retryChange{
		copyRC(t, copyRoleAdr, roleType, []string{"update"},
			map[string]any{"name": "n", "inline_policy": []any{}, "tags": nil},
			map[string]any{"name": "n", "inline_policy": []any{map[string]any{"name": "added", "policy": `{ "d": 4 }`}}, "tags": map[string]any{}}),
		copyRC(t, copyPolicyAdr, managedPolicyType, []string{"update"},
			map[string]any{"arn": "arn:m", "attachment_count": 0, "tags": nil},
			map[string]any{"arn": "arn:m", "attachment_count": 1, "tags": map[string]any{}}),
		copyRC(t, copyExclAdr, exclusiveType, []string{"update"},
			map[string]any{"role_name": "core", "policy_arns": []any{"arn:a"}},
			map[string]any{"role_name": "core", "policy_arns": []any{"arn:a", "arn:m"}}),
		copyRC(t, copyKeyAdr, keyType, []string{"update"},
			map[string]any{"key_id": "kid", "arn": "arn:key", "policy": `{"k":0}`},
			map[string]any{"key_id": "kid", "arn": "arn:key", "policy": `{"j": [2], "k": 1}`}),
	}
}

func Test_retryCopyDrift(t *testing.T) {
	t.Parallel()
	p1 := copyFirst(t)
	st := copyState()
	check := func(rc retryChange) bool {
		return retryCopyDrift(p1, rc, retryChangedAttrs(rc.Change.Before, rc.Change.After), copyDone, st)
	}

	t.Run("sandbox の identity root のやり直しの drift の形は、どれも初回に完了した書き込みの写しなので真", func(t *testing.T) {
		t.Parallel()
		for _, rc := range copyDrifts(t) {
			assert.True(t, check(rc), rc.Address)
		}
		assert.Empty(t, retryDriftExplained(p1, copyDrifts(t), copyDone, st))
	})

	t.Run("型ごとの照合へ渡し、写しを持たない型は偽", func(t *testing.T) {
		t.Parallel()
		other := copyRC(t, "module.x.aws_sns_topic.t", "aws_sns_topic", []string{"update"}, map[string]any{"policy": "{}"}, map[string]any{"policy": `{"a":1}`})
		assert.False(t, check(other))
	})

	t.Run("管理下でない、更新でない、移動を伴う、変わった属性が無いなら偽", func(t *testing.T) {
		t.Parallel()
		base := copyDrifts(t)[1]
		data := base
		data.Mode = "data"
		assert.False(t, check(data))
		replace := base
		replace.Change.Actions = []string{"delete", "create"}
		assert.False(t, check(replace))
		moved := base
		moved.PreviousAddress = "module.x.aws_iam_policy.old"
		assert.False(t, check(moved))
		assert.False(t, retryCopyDrift(p1, base, nil, copyDone, st))
	})

	t.Run("写しの元の書き込みに完了の記録が無ければ偽", func(t *testing.T) {
		t.Parallel()
		for _, rc := range copyDrifts(t) {
			assert.False(t, retryCopyDrift(p1, rc, retryChangedAttrs(rc.Change.Before, rc.Change.After), retryEvidence{}, st), rc.Address)
		}
	})
}

func Test_retryExclusiveCopyDrift(t *testing.T) {
	t.Parallel()
	p1 := copyFirst(t)
	st := copyState()
	rc := func(before, after []any) retryChange {
		return copyRC(t, copyExclAdr, exclusiveType, []string{"update"},
			map[string]any{"role_name": "core", "policy_arns": before}, map[string]any{"role_name": "core", "policy_arns": after})
	}
	check := func(c retryChange) bool {
		return retryExclusiveCopyDrift(p1, c, retryChangedAttrs(c.Change.Before, c.Change.After), copyDone, st)
	}

	t.Run("初回に完了した同じ role への付与の ARN だけ増えれば真", func(t *testing.T) {
		t.Parallel()
		assert.True(t, check(rc([]any{"arn:a"}, []any{"arn:a", "arn:m"})))
		assert.True(t, check(rc(nil, []any{"arn:m"})))
	})

	t.Run("完了していない付与の ARN が増える、ARN が減る、ARN が増えない（null と空の配列の違い）なら偽", func(t *testing.T) {
		t.Parallel()
		assert.False(t, check(rc([]any{"arn:a"}, []any{"arn:a", "arn:x"})))
		assert.False(t, check(rc([]any{"arn:a", "arn:b"}, []any{"arn:a", "arn:m"})))
		assert.False(t, check(rc(nil, []any{})))
		assert.False(t, check(rc([]any{"arn:a", "arn:m"}, []any{"arn:m", "arn:a", "arn:a"})))
	})

	t.Run("ARN が初回に決まらない付与は、参照する管理 policy の作成の記録で決め、別の instance の記録なら偽", func(t *testing.T) {
		t.Parallel()
		var p retryPlan
		require.NoError(t, json.Unmarshal([]byte(retryNamedFirstPlan(t)), &p))
		p.dir = retrySourceDir(t)
		state := map[string]retryStateResource{retryAttachAdr: {Address: retryAttachAdr, Mode: "managed", Type: attachmentType,
			Values: map[string]any{"role": retryRoleName, "policy_arn": retryNewARN}}}
		drift := copyRC(t, copyExclAdr, exclusiveType, []string{"update"},
			map[string]any{"role_name": retryRoleName, "policy_arns": []any{retryOldARN}}, map[string]any{"role_name": retryRoleName, "policy_arns": []any{retryOldARN, retryNewARN}})
		done := []string{retryPolicyAdr, retryAttachAdr}
		assert.True(t, retryExclusiveCopyDrift(p, drift, []string{"policy_arns"}, retryEvidence{Completed: done, Created: map[string]string{retryPolicyAdr: retryNewARN}}, state))
		other := retryEvidence{Completed: done, Created: map[string]string{retryModule + "aws_iam_policy.audit_evidence_read[1]": retryNewARN}}
		assert.False(t, retryExclusiveCopyDrift(p, drift, []string{"policy_arns"}, other, state))
	})

	t.Run("付与の付け先が別の role なら偽", func(t *testing.T) {
		t.Parallel()
		c := copyRC(t, copyExclAdr, exclusiveType, []string{"update"},
			map[string]any{"role_name": "n", "policy_arns": []any{}}, map[string]any{"role_name": "n", "policy_arns": []any{"arn:m"}})
		assert.False(t, check(c))
	})

	t.Run("role_name が無いか変わる、policy_arns のほかの属性が変わるなら偽", func(t *testing.T) {
		t.Parallel()
		noRole := copyRC(t, copyExclAdr, exclusiveType, []string{"update"}, map[string]any{"policy_arns": []any{}}, map[string]any{"policy_arns": []any{"arn:m"}})
		assert.False(t, check(noRole))
		renamed := copyRC(t, copyExclAdr, exclusiveType, []string{"update"},
			map[string]any{"role_name": "core", "policy_arns": []any{}}, map[string]any{"role_name": "other", "policy_arns": []any{"arn:m"}})
		assert.False(t, check(renamed))
		mixed := copyRC(t, copyExclAdr, exclusiveType, []string{"update"},
			map[string]any{"role_name": "core", "policy_arns": []any{}, "id": "a"}, map[string]any{"role_name": "core", "policy_arns": []any{"arn:m"}, "id": "b"})
		assert.False(t, check(mixed))
	})

	t.Run("完了した付与の ARN を state で確かめられなければ偽", func(t *testing.T) {
		t.Parallel()
		c := rc(nil, []any{"arn:m"})
		assert.False(t, retryExclusiveCopyDrift(p1, c, []string{"policy_arns"}, copyDone, map[string]retryStateResource{}))
	})
}

func Test_retryPolicyCopyDrift(t *testing.T) {
	t.Parallel()
	p1 := copyFirst(t)
	st := copyState()
	rc := func(before, after map[string]any) retryChange {
		b := map[string]any{"arn": "arn:m"}
		a := map[string]any{"arn": "arn:m"}
		maps.Copy(b, before)
		maps.Copy(a, after)
		c := copyRC(t, copyPolicyAdr, managedPolicyType, []string{"update"}, b, a)
		return c
	}
	check := func(c retryChange) bool {
		return retryPolicyCopyDrift(p1, c, retryChangedAttrs(c.Change.Before, c.Change.After), copyDone, st)
	}

	t.Run("作った policy の付与の数が 0 から完了した付与の数になり、tags が空の表し方だけ変わるなら真", func(t *testing.T) {
		t.Parallel()
		assert.True(t, check(rc(map[string]any{"attachment_count": 0, "tags": nil}, map[string]any{"attachment_count": 1, "tags": map[string]any{}})))
	})

	t.Run("付与の数が完了した付与の数と合わない、0 から始まらない（管理外の付与の入れ替わりと見分けられない）なら偽", func(t *testing.T) {
		t.Parallel()
		assert.False(t, check(rc(map[string]any{"attachment_count": 0}, map[string]any{"attachment_count": 2})))
		assert.False(t, check(rc(map[string]any{"attachment_count": 1}, map[string]any{"attachment_count": 0})))
		assert.False(t, check(rc(map[string]any{"attachment_count": 1}, map[string]any{"attachment_count": 2})))
	})

	t.Run("作成していない policy の付与の数が増えるなら偽", func(t *testing.T) {
		t.Parallel()
		c := copyRC(t, "module.x.aws_iam_policy.old", managedPolicyType, []string{"update"}, map[string]any{"arn": "arn:m", "attachment_count": 0}, map[string]any{"arn": "arn:m", "attachment_count": 1})
		assert.False(t, check(c))
	})

	t.Run("ARN が初回に決まらない付与は、参照する管理 policy の作成の記録で決め、別の instance の記録なら偽", func(t *testing.T) {
		t.Parallel()
		var p retryPlan
		require.NoError(t, json.Unmarshal([]byte(retryNamedFirstPlan(t)), &p))
		p.dir = retrySourceDir(t)
		state := map[string]retryStateResource{retryAttachAdr: {Address: retryAttachAdr, Mode: "managed", Type: attachmentType,
			Values: map[string]any{"role": retryRoleName, "policy_arn": retryNewARN}}}
		drift := copyRC(t, retryPolicyAdr, managedPolicyType, []string{"update"}, map[string]any{"arn": retryNewARN, "attachment_count": 0}, map[string]any{"arn": retryNewARN, "attachment_count": 1})
		done := []string{retryPolicyAdr, retryAttachAdr}
		assert.True(t, retryPolicyCopyDrift(p, drift, []string{"attachment_count"}, retryEvidence{Completed: done, Created: map[string]string{retryPolicyAdr: retryNewARN}}, state))
		other := retryEvidence{Completed: done, Created: map[string]string{retryModule + "aws_iam_policy.audit_evidence_read[1]": retryNewARN}}
		assert.False(t, retryPolicyCopyDrift(p, drift, []string{"attachment_count"}, other, state))
	})

	t.Run("完了した付与の無い policy の付与の数が増えるなら偽", func(t *testing.T) {
		t.Parallel()
		c := copyRC(t, copyPolicyAdr, managedPolicyType, []string{"update"}, map[string]any{"arn": "arn:z", "attachment_count": 0}, map[string]any{"arn": "arn:z", "attachment_count": 1})
		assert.False(t, check(c))
	})

	t.Run("tags に値が入る、作っていない policy の tags が変わるなら偽", func(t *testing.T) {
		t.Parallel()
		assert.False(t, check(rc(map[string]any{"tags": nil}, map[string]any{"tags": map[string]any{"k": "v"}})))
		c := copyRC(t, "module.x.aws_iam_policy.old", managedPolicyType, []string{"update"}, map[string]any{"arn": "arn:m", "tags": nil}, map[string]any{"arn": "arn:m", "tags": map[string]any{}})
		assert.False(t, check(c))
	})

	t.Run("arn が無いか変わる、ほかの属性が混ざるなら偽", func(t *testing.T) {
		t.Parallel()
		noARN := copyRC(t, copyPolicyAdr, managedPolicyType, []string{"update"}, map[string]any{"attachment_count": 0}, map[string]any{"attachment_count": 1})
		assert.False(t, check(noARN))
		assert.False(t, check(rc(map[string]any{"attachment_count": 0}, map[string]any{"arn": "arn:other", "attachment_count": 1})))
		assert.False(t, check(rc(map[string]any{"attachment_count": 0, "policy": "{}"}, map[string]any{"attachment_count": 1, "policy": `{"a":1}`})))
	})
}

func Test_retryDoneAttachCount(t *testing.T) {
	t.Parallel()
	p1 := copyFirst(t)

	t.Run("完了した付与の作成のうち、その ARN のものを数える", func(t *testing.T) {
		t.Parallel()
		n, ok := retryDoneAttachCount(p1, copyDone, copyState(), "arn:m")
		require.True(t, ok)
		assert.Equal(t, 1, n)
		n, ok = retryDoneAttachCount(p1, copyDone, copyState(), "arn:z")
		require.True(t, ok)
		assert.Zero(t, n)
	})

	t.Run("同じ role への同じ ARN の付与は1つに数える", func(t *testing.T) {
		t.Parallel()
		q := copyFirst(t)
		q.ResourceChanges = append(q.ResourceChanges, copyRC(t, "matt2", attachmentType, []string{"create"}, nil, map[string]any{"role": "core", "policy_arn": "arn:m"}),
			copyRC(t, "matt3", attachmentType, []string{"create"}, nil, map[string]any{"role": "n", "policy_arn": "arn:m"}))
		st := copyState()
		st["matt2"] = retryStateResource{Type: attachmentType, Values: map[string]any{"role": "core", "policy_arn": "arn:m"}}
		st["matt3"] = retryStateResource{Type: attachmentType, Values: map[string]any{"role": "n", "policy_arn": "arn:m"}}
		n, ok := retryDoneAttachCount(q, retryEvidence{Completed: append(slices.Clone(copyDone.Completed), "matt2", "matt3")}, st, "arn:m")
		require.True(t, ok)
		assert.Equal(t, 2, n)
	})

	t.Run("完了の記録の無い付与は数えない", func(t *testing.T) {
		t.Parallel()
		n, ok := retryDoneAttachCount(p1, retryEvidence{}, copyState(), "arn:m")
		require.True(t, ok)
		assert.Zero(t, n)
	})

	t.Run("state の付与が初回の plan と違う（別の role・別の ARN・欠け）なら偽", func(t *testing.T) {
		t.Parallel()
		for _, st := range []map[string]retryStateResource{
			{"matt": {Type: attachmentType, Values: map[string]any{"role": "other", "policy_arn": "arn:m"}}},
			{"matt": {Type: attachmentType, Values: map[string]any{"role": "core", "policy_arn": "arn:x"}}},
			{},
		} {
			_, ok := retryDoneAttachCount(p1, copyDone, st, "arn:m")
			assert.False(t, ok)
		}
	})

	t.Run("完了した付与の更新が在れば偽", func(t *testing.T) {
		t.Parallel()
		q := copyFirst(t)
		q.ResourceChanges[3].Change.Actions = []string{"update"}
		_, ok := retryDoneAttachCount(q, copyDone, copyState(), "arn:m")
		assert.False(t, ok)
	})
}

func Test_retryCountDriftExplained(t *testing.T) {
	t.Parallel()
	assert.True(t, retryCountDriftExplained(float64(0), float64(1), 1))
	assert.True(t, retryCountDriftExplained(float64(0), float64(2), 2))
	assert.False(t, retryCountDriftExplained(float64(1), float64(2), 1), "0 から始まらない")
	assert.False(t, retryCountDriftExplained(float64(0), float64(2), 1), "完了した数より多く増える")
	assert.False(t, retryCountDriftExplained(float64(0), float64(0), 0), "完了した付与が無い")
	assert.False(t, retryCountDriftExplained(nil, float64(1), 1), "数でない")
	assert.False(t, retryCountDriftExplained(float64(0), "1", 1), "数でない")
}

func Test_retryKeyPolicyCopyDrift(t *testing.T) {
	t.Parallel()
	p1 := copyFirst(t)
	rc := func(before, after map[string]any) retryChange {
		b := map[string]any{"key_id": "kid", "arn": "arn:key", "policy": `{"k":0}`}
		a := map[string]any{"key_id": "kid", "arn": "arn:key"}
		maps.Copy(b, before)
		maps.Copy(a, after)
		return copyRC(t, copyKeyAdr, keyType, []string{"update"}, b, a)
	}
	check := func(c retryChange) bool {
		return retryKeyPolicyCopyDrift(p1, c, retryChangedAttrs(c.Change.Before, c.Change.After), copyDone)
	}

	t.Run("policy が初回に完了した Key Policy の変更後の本文と値として同じなら真", func(t *testing.T) {
		t.Parallel()
		assert.True(t, check(rc(nil, map[string]any{"policy": `{"j": [2], "k": 1}`})))
	})

	t.Run("Key Policy の key_id が鍵の ARN でも真", func(t *testing.T) {
		t.Parallel()
		q := copyFirst(t)
		q.ResourceChanges[4].Change.After["key_id"] = "arn:key"
		c := rc(nil, map[string]any{"policy": `{"k":1,"j":[2]}`})
		assert.True(t, retryKeyPolicyCopyDrift(q, c, []string{"policy"}, copyDone))
	})

	t.Run("本文が違う、本文が JSON でない、ほかの属性が混ざるなら偽", func(t *testing.T) {
		t.Parallel()
		assert.False(t, check(rc(nil, map[string]any{"policy": `{"k":2,"j":[2]}`})))
		assert.False(t, check(rc(nil, map[string]any{"policy": "x"})))
		assert.False(t, check(rc(map[string]any{"description": "a"}, map[string]any{"policy": `{"k":1,"j":[2]}`, "description": "b"})))
	})

	t.Run("key_id か arn が無いか変わるなら偽", func(t *testing.T) {
		t.Parallel()
		q := copyFirst(t)
		q.ResourceChanges[4].Change.After["key_id"] = "arn:key"
		empty := rc(map[string]any{"key_id": ""}, map[string]any{"key_id": "", "policy": `{"k":1,"j":[2]}`})
		assert.False(t, retryKeyPolicyCopyDrift(q, empty, []string{"policy"}, copyDone))
		c := rc(nil, map[string]any{"policy": `{"k":1,"j":[2]}`})
		c.Change.After["arn"] = "arn:other"
		assert.False(t, retryKeyPolicyCopyDrift(p1, c, []string{"arn", "policy"}, copyDone))
	})

	t.Run("別の鍵の Key Policy か、完了していない Key Policy なら偽", func(t *testing.T) {
		t.Parallel()
		other := copyRC(t, copyKeyAdr, keyType, []string{"update"},
			map[string]any{"key_id": "k2", "arn": "arn:k2", "policy": `{"k":0}`}, map[string]any{"key_id": "k2", "arn": "arn:k2", "policy": `{"k":1,"j":[2]}`})
		assert.False(t, check(other))
		c := rc(nil, map[string]any{"policy": `{"k":1,"j":[2]}`})
		assert.False(t, retryKeyPolicyCopyDrift(p1, c, []string{"policy"}, retryEvidence{}))
	})
}

func Test_retryDoneKeyPolicy(t *testing.T) {
	t.Parallel()
	p1 := copyFirst(t)

	t.Run("完了した、鍵の ID か ARN を指す Key Policy の本文を正規化して返す", func(t *testing.T) {
		t.Parallel()
		got, ok := retryDoneKeyPolicy(p1, copyDone, "kid", "arn:key")
		require.True(t, ok)
		assert.Equal(t, `{"j":[2],"k":1}`, got)
	})

	t.Run("当たる Key Policy が無いか2つなら偽", func(t *testing.T) {
		t.Parallel()
		_, ok := retryDoneKeyPolicy(p1, copyDone, "k2", "arn:k2")
		assert.False(t, ok)
		q := copyFirst(t)
		q.ResourceChanges = append(q.ResourceChanges, copyRC(t, "kp2", keyPolicyType, []string{"create"}, nil, map[string]any{"key_id": "arn:key", "policy": `{"k":1}`}))
		_, ok = retryDoneKeyPolicy(q, retryEvidence{Completed: append(slices.Clone(copyDone.Completed), "kp2")}, "kid", "arn:key")
		assert.False(t, ok)
	})

	t.Run("完了の記録が無ければ数えない", func(t *testing.T) {
		t.Parallel()
		_, ok := retryDoneKeyPolicy(p1, retryEvidence{}, "kid", "arn:key")
		assert.False(t, ok)
	})

	t.Run("本文が初回に決まっていないか JSON でなければ偽", func(t *testing.T) {
		t.Parallel()
		for _, doc := range []any{nil, "x"} {
			q := copyFirst(t)
			q.ResourceChanges[4].Change.After["policy"] = doc
			_, ok := retryDoneKeyPolicy(q, copyDone, "kid", "arn:key")
			assert.False(t, ok)
		}
	})
}

func Test_retryCreatedTagsDrift(t *testing.T) {
	t.Parallel()
	p1 := copyFirst(t)
	rc := func(adr string, before, after any) retryChange {
		return copyRC(t, adr, roleType, []string{"update"}, map[string]any{"name": "n", "tags": before}, map[string]any{"name": "n", "tags": after})
	}

	t.Run("初回に作成を完了した resource の、null と空の map の違いなら真", func(t *testing.T) {
		t.Parallel()
		assert.True(t, retryCreatedTagsDrift(p1, rc(copyRoleAdr, nil, map[string]any{}), copyDone))
		assert.True(t, retryCreatedTagsDrift(p1, rc(copyRoleAdr, map[string]any{}, nil), copyDone))
	})

	t.Run("tag の値が入る、作成でない、作成の完了の記録が無いなら偽", func(t *testing.T) {
		t.Parallel()
		assert.False(t, retryCreatedTagsDrift(p1, rc(copyRoleAdr, nil, map[string]any{"k": "v"}), copyDone))
		assert.False(t, retryCreatedTagsDrift(p1, rc(copyRoleAdr, map[string]any{"k": "v"}, nil), copyDone))
		assert.False(t, retryCreatedTagsDrift(p1, rc("module.x.aws_iam_role.r", nil, map[string]any{}), copyDone))
		assert.False(t, retryCreatedTagsDrift(p1, rc(copyRoleAdr, nil, map[string]any{}), retryEvidence{}))
		q := copyFirst(t)
		q.ResourceChanges[0].Change.Actions = []string{"update"}
		assert.False(t, retryCreatedTagsDrift(q, rc(copyRoleAdr, nil, map[string]any{}), copyDone))
	})
}

func Test_retryEmptyTags(t *testing.T) {
	t.Parallel()
	assert.True(t, retryEmptyTags(nil))
	assert.True(t, retryEmptyTags(map[string]any{}))
	assert.False(t, retryEmptyTags(map[string]any{"k": "v"}))
	assert.False(t, retryEmptyTags("x"))
	assert.False(t, retryEmptyTags([]any{}))
}

func Test_retryCreatedHere(t *testing.T) {
	t.Parallel()
	p1 := copyFirst(t)
	assert.True(t, retryCreatedHere(p1, copyDone, copyRoleAdr))
	assert.False(t, retryCreatedHere(p1, retryEvidence{}, copyRoleAdr), "完了の記録が無い")
	assert.False(t, retryCreatedHere(p1, copyDone, "kp"), "作成でなく更新")
	assert.False(t, retryCreatedHere(p1, copyDone, "module.x.aws_iam_role.absent"), "初回の plan に無い")
}
