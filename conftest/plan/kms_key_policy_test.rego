package plan.kms_key_policy_test

import data.plan.fixture
import data.plan.image_registry_fixture as real
import data.plan.kms_key_policy as p
import data.plan.lib

# modules/kms/tests/policy.tftest.hcl の期待値と同じ文。module の実際の出力が通ることは、state-backend と audit-evidence の reference の plan への適用が見る。
root := {
	"Sid": "AccountKeyAdministration",
	"Effect": "Allow",
	"Principal": {"AWS": "arn:aws:iam::123456789012:root"},
	"Action": [
		"kms:CancelKeyDeletion", "kms:CreateAlias", "kms:DeleteAlias", "kms:DescribeKey", "kms:DisableKey",
		"kms:DisableKeyRotation", "kms:EnableKey", "kms:EnableKeyRotation", "kms:GetKeyPolicy",
		"kms:GetKeyRotationStatus", "kms:ListGrants", "kms:ListKeyPolicies", "kms:ListResourceTags",
		"kms:PutKeyPolicy", "kms:RevokeGrant", "kms:RotateKeyOnDemand", "kms:ScheduleKeyDeletion",
		"kms:TagResource", "kms:UntagResource", "kms:UpdateAlias", "kms:UpdateKeyDescription",
	],
	"Resource": "*",
}

# modules/kms/tests/policy.tftest.hcl の RolesViaS3ReadWrite の期待値と同じ形の文。
via_s3 := {
	"Sid": "RolesViaS3ReadWrite0",
	"Effect": "Allow",
	"Principal": {"AWS": ["arn:aws:iam::123456789012:role/tabp-admin-ci-plan"]},
	"Action": ["kms:Decrypt", "kms:GenerateDataKey"],
	"Resource": "*",
	"Condition": object.union(via_s3_service, via_s3_objects),
}

via_s3_service := {"StringEquals": {"kms:ViaService": "s3.ap-northeast-1.amazonaws.com"}}

plan_output := "arn:aws:s3:::tabp-admin-tfplan-123456789012-ap-northeast-1-an"

via_s3_objects := {"StringLike": {"kms:EncryptionContext:aws:s3:arn": [sprintf("%s/branch/*", [plan_output]), sprintf("%s/pr/*", [plan_output])]}}

s3_write_with(op, values) := with_condition(via_s3, object.union(via_s3_service, {op: {"kms:EncryptionContext:aws:s3:arn": values}}))

logs := {
	"Sid": "LogsService",
	"Effect": "Allow",
	"Principal": {"Service": "logs.ap-northeast-1.amazonaws.com"},
	"Action": ["kms:Decrypt", "kms:Describe*", "kms:Encrypt", "kms:GenerateDataKey*", "kms:ReEncrypt*"],
	"Resource": "*",
	"Condition": {"ArnEquals": {"kms:EncryptionContext:aws:logs:arn": [
		"arn:aws:logs:ap-northeast-1:123456789012:log-group:/tabp/admin/s3-access/plan",
		"arn:aws:logs:ap-northeast-1:123456789012:log-group:/tabp/admin/s3-access/state",
	]}},
}

# modules/kms/tests/policy.tftest.hcl の sns_role の期待値と同じ文。
via_sns := {
	"Sid": "RolesViaSns0",
	"Effect": "Allow",
	"Principal": {"AWS": ["arn:aws:iam::123456789012:role/tabp-dev-heartbeat"]},
	"Action": ["kms:Decrypt", "kms:GenerateDataKey*"],
	"Resource": "*",
	"Condition": {"StringEquals": {
		"kms:ViaService": "sns.ap-northeast-1.amazonaws.com",
		"kms:EncryptionContext:aws:sns:topicArn": ["arn:aws:sns:ap-northeast-1:123456789012:tabp-dev-ops-notification"],
	}},
}

# modules/kms/tests/policy.tftest.hcl の RolesViaS3Read の期待値と同じ形の文。
via_s3_read := {
	"Sid": "RolesViaS3Read0",
	"Effect": "Allow",
	"Principal": {"AWS": ["arn:aws:iam::123456789012:role/tabp-admin-ci-unlock-identity"]},
	"Action": "kms:Decrypt",
	"Resource": "*",
	"Condition": {"StringEquals": {
		"kms:ViaService": "s3.ap-northeast-1.amazonaws.com",
		"kms:EncryptionContext:aws:s3:arn": ["arn:aws:s3:::tabp-admin-tfstate-123456789012-ap-northeast-1-an/identity/terraform.tfstate.tflock"],
	}},
}

own_object := "arn:aws:s3:::tabp-admin-tfstate-123456789012-ap-northeast-1-an/identity/terraform.tfstate.tflock"

s3_read_with(op, values) := with_condition(via_s3_read, object.union(
	{"StringEquals": {"kms:ViaService": "s3.ap-northeast-1.amazonaws.com"}},
	{op: {"kms:EncryptionContext:aws:s3:arn": values}},
))

sns_publisher(sid, svc) := {
	"Sid": sid,
	"Effect": "Allow",
	"Principal": {"Service": svc},
	"Action": ["kms:Decrypt", "kms:GenerateDataKey*"],
	"Resource": "*",
	"Condition": {"StringEquals": {"aws:SourceAccount": "123456789012"}},
}

sns_events := {
	"Sid": "SnsPublisherEvents",
	"Effect": "Allow",
	"Principal": {"Service": "events.amazonaws.com"},
	"Action": ["kms:Decrypt", "kms:GenerateDataKey*"],
	"Resource": "*",
	"Condition": {"StringEquals": {"kms:EncryptionContext:aws:sns:topicArn": ["arn:aws:sns:ap-northeast-1:123456789012:tabp-dev-ops-notification"]}},
}

declared := "module.state_backend.module.kms.aws_kms_key_policy.this"

# ほかの規則を見るケースは、読み手の文（reader）を足す key_policy を使う。読み手を欠く・明示して渡すケースは bare_key_policy を使う。
# 読み手の文の Bucket の接頭辞は、state Bucket の object を名指す CI の role の文（via_s3_read）から決まる。
key_policy(statements) := bare_key_policy(array.concat(statements, [via_s3_read, reader]))

bare_key_policy(statements) := fixture.doc("aws_kms_key_policy", declared, "policy", {"Version": "2012-10-17", "Statement": statements})

ids(statements) := found if {
	found := {substring(m, 0, 13) | some m in p.deny} with input as fixture.plan([key_policy(statements)])
}

bare_ids(statements) := found if {
	found := {substring(m, 0, 13) | some m in p.deny} with input as fixture.plan([bare_key_policy(statements)])
}

cn_reader := json.unmarshal(replace(json.marshal(reader), "arn:aws:", "arn:aws-cn:"))

cn_state_read := json.unmarshal(replace(json.marshal(via_s3_read), "arn:aws:", "arn:aws-cn:"))

with_condition(s, c) := json.patch(s, [{"op": "replace", "path": "/Condition", "value": c}])

without(s, path) := json.patch(s, [{"op": "remove", "path": path}])

test_pass_module_shape if {
	count(p.deny) == 0 with input as fixture.plan([key_policy([root, via_s3, via_s3_read, logs])])
}

test_violation_declared_key_policy_absent if {
	msgs := p.deny with input as fixture.plan([fixture.role_policy([fixture.allow("s3:GetObject")])])
	msgs == {sprintf("[PLAN-KMS-00] 宣言した state の鍵の Key Policy %s が入力にありません", [declared])}
}

test_violation_only_other_key_policy if {
	other := fixture.doc("aws_kms_key_policy", "module.other.aws_kms_key_policy.this", "policy", {"Statement": [root, logs]})
	fixture.has("[PLAN-KMS-00]", p.deny) with input as fixture.plan([other])
}

test_violation_declaration_not_string if {
	every v in [null, 1, ["x"]] {
		fixture.has("[PLAN-KMS-00] 宣言 state_backend.key_policy", p.deny) with input as fixture.plan([key_policy([root, via_s3])])
			with data.policy_plan.state_backend.key_policy as v
	}
}

test_violation_declaration_absent if {
	decl := object.union(object.remove(data.policy_plan, ["state_backend"]), {"state_backend": {}})
	fixture.has("[PLAN-KMS-00] 宣言 state_backend.key_policy", p.deny) with input as fixture.plan([key_policy([root, via_s3])])
		with data.policy_plan as decl
}

test_violation_key_policy_unknown if {
	unknown := {"address": declared, "type": "aws_kms_key_policy", "change": {"actions": ["update"], "after": {}, "after_unknown": {"policy": true}}}
	ids := {substring(m, 0, 13) | some m in p.deny} with input as fixture.plan([unknown])
	ids == {"[PLAN-KMS-09]"}
}

test_violation_key_policy_not_json if {
	every v in ["{", 1] {
		broken := {"address": declared, "type": "aws_kms_key_policy", "change": {"actions": ["update"], "after": {"policy": v}, "after_unknown": {}}}
		ids := {substring(m, 0, 13) | some m in p.deny} with input as fixture.plan([broken])
		ids == {"[PLAN-KMS-09]"}
	}
}

test_violation_other_key_policy_unknown if {
	unknown := {"address": "module.other.aws_kms_key_policy.this", "type": "aws_kms_key_policy", "change": {"actions": ["create"], "after": {}, "after_unknown": {"policy": true}}}
	ids := {substring(m, 0, 13) | some m in p.deny} with input as fixture.plan([key_policy([root, via_s3]), unknown])
	ids == {"[PLAN-KMS-09]"}
}

test_pass_declared_key_policy_unchanged if {
	noop := json.patch(key_policy([root, via_s3, logs]), [{"op": "replace", "path": "/change/actions", "value": ["no-op"]}])
	count(p.deny) == 0 with input as fixture.plan([noop])
}

test_pass_deleted_other_key_policy if {
	gone := {"address": "module.other.aws_kms_key_policy.this", "type": "aws_kms_key_policy", "change": {"actions": ["delete"], "after": null, "after_unknown": {}}}
	count(p.deny) == 0 with input as fixture.plan([key_policy([root, via_s3]), gone])
}

test_pass_two_key_policies if {
	other := fixture.doc("aws_kms_key_policy", "module.other.aws_kms_key_policy.this", "policy", {"Statement": [root, logs]})
	count(p.deny) == 0 with input as fixture.plan([key_policy([root, via_s3]), other])
}

test_pass_condition_case_insensitive if {
	s := with_condition(via_s3, {
		"stringequals": {"KMS:VIASERVICE": "s3.ap-northeast-1.amazonaws.com"},
		"STRINGLIKE": {"KMS:ENCRYPTIONCONTEXT:AWS:S3:ARN": sprintf("%s/pr/*", [plan_output])},
	})
	count(ids([root, s])) == 0
}

test_pass_single_role_string if {
	s := json.patch(via_s3, [{"op": "replace", "path": "/Principal/AWS", "value": "arn:aws:iam::123456789012:role/a"}])
	count(ids([root, s])) == 0
}

test_pass_other_partition if {
	r := json.patch(root, [{"op": "replace", "path": "/Principal/AWS", "value": "arn:aws-cn:iam::123456789012:root"}])
	s := json.patch(s3_write_with("StringLike", ["arn:aws-cn:s3:::x-123456789012-ap-northeast-1-an/pr/*"]), [{"op": "replace", "path": "/Principal/AWS", "value": "arn:aws-cn:iam::123456789012:role/a"}])
	count(bare_ids([r, s, cn_state_read, cn_reader])) == 0
}

test_pass_deny_star_principal if {
	s := {"Effect": "Deny", "Principal": "*", "Action": "kms:*", "Resource": "*", "Condition": {"Bool": {"aws:SecureTransport": "false"}}}
	count(ids([root, s])) == 0
}

test_violation_star_principal if {
	ids([root, {"Effect": "Allow", "Principal": "*", "Action": "kms:Decrypt", "Resource": "*"}]) == {"[PLAN-KMS-01]"}
}

test_violation_star_in_aws_principals if {
	every v in ["*", ["arn:aws:iam::123456789012:role/a", "*"]] {
		ids([root, json.patch(via_s3, [{"op": "replace", "path": "/Principal/AWS", "value": v}])]) == {"[PLAN-KMS-01]"}
	}
}

test_violation_no_account_delegation if {
	every statements in [[via_s3], []] {
		"[PLAN-KMS-02]" in ids(statements)
	}
}

# 委任のアカウントが決まらない文書では、値を委任のアカウントと比べる規則は落とす側（05）か黙る側（03）に倒れる。どちらでも 02 が文書を落とす。
test_violation_account_undefined if {
	other := json.patch(via_s3, [{"op": "replace", "path": "/Principal/AWS", "value": "arn:aws:iam::210987654321:role/a"}])
	# 読み手の文を含めない形で見る。state の鍵が読み手の文を欠くので 15 も出る。
	bare_ids([logs]) == {"[PLAN-KMS-02]", "[PLAN-KMS-05]", "[PLAN-KMS-15]"}
	bare_ids([other]) == {"[PLAN-KMS-02]", "[PLAN-KMS-12]", "[PLAN-KMS-15]"}
}

test_violation_two_account_delegations if {
	"[PLAN-KMS-02]" in ids([root, root, via_s3])
}

test_violation_root_arn_malformed if {
	every a in ["arn:aws:iam::123456789012:rootx", "xarn:aws:iam::123456789012:root", "arn:aws:iam::12345678901:root"] {
		"[PLAN-KMS-02]" in ids([json.patch(root, [{"op": "replace", "path": "/Principal/AWS", "value": a}]), via_s3])
	}
}

test_pass_own_assumed_role if {
	s := json.patch(via_s3, [{"op": "replace", "path": "/Principal/AWS", "value": "arn:aws:sts::123456789012:assumed-role/a/b"}])
	count(ids([root, s])) == 0
}

# AWS は12桁のアカウント ID をそのアカウントへの委任として受ける。ARN でない principal は同じアカウントと読まない。
test_violation_principal_not_in_account if {
	every a in [
		"arn:aws:iam::210987654321:role/a",
		"210987654321",
		"arn:aws:sts::210987654321:assumed-role/a/b",
		"AROAEXAMPLEUNIQUEID",
		"xarn:aws:iam::123456789012:role/a",
	] {
		"[PLAN-KMS-03]" in ids([root, json.patch(via_s3, [{"op": "replace", "path": "/Principal/AWS", "value": a}])])
	}
}

test_violation_role_not_limited_by_via_service if {
	every s in [
		without(via_s3, "/Condition"),
		with_condition(via_s3, {"StringEquals": {"aws:SourceAccount": "123456789012"}}),
		with_condition(via_s3, {"StringNotEquals": {"kms:ViaService": "s3.ap-northeast-1.amazonaws.com"}}),
		with_condition(via_s3, {"StringEqualsIfExists": {"kms:ViaService": "s3.ap-northeast-1.amazonaws.com"}}),
		with_condition(via_s3, {"StringLike": {"kms:ViaService": "*"}}),
		with_condition(via_s3, {"StringLike": {"kms:ViaService": ["s3.ap-northeast-1.amazonaws.com", "*"]}}),
		with_condition(via_s3, {"StringEquals": {"kms:ViaService": "s3.amazonaws.com"}}),
		with_condition(via_s3, {"StringEquals": {"kms:ViaService": 1}}),
	] {
		"[PLAN-KMS-04]" in ids([root, s])
	}
}

test_pass_role_limited_by_via_service if {
	every c in [
		{"StringLike": {"kms:ViaService": "s3.ap-northeast-1.amazonaws.com"}},
		{"StringEquals": {"kms:ViaService": ["s3.ap-northeast-1.amazonaws.com", "sqs.ap-northeast-1.amazonaws.com"]}},
	] {
		count(ids([root, with_condition(via_s3, object.union(c, via_s3_objects))])) == 0
	}
}

test_violation_service_not_limited_by_source if {
	every s in [
		without(logs, "/Condition"),
		with_condition(logs, {"Bool": {"aws:SecureTransport": "true"}}),
		with_condition(logs, {"StringEquals": {"kms:ViaService": "logs.ap-northeast-1.amazonaws.com"}}),
		with_condition(logs, {"StringEquals": {"kms:EncryptionContextKeys": "aws:logs:arn"}}),
		with_condition(logs, {"StringEquals": {"aws:SourceAccount": "210987654321"}}),
		with_condition(logs, {"ArnLike": {"aws:SourceArn": "*"}}),
		with_condition(logs, {"ArnLike": {"aws:SourceArn": "arn:aws:cloudtrail:ap-northeast-1:123456789012:trail/*"}}),
		with_condition(logs, {"ArnLike": {"aws:SourceArn": "arn:aws:cloudtrail:ap-northeast-1:123456789012:trail/?"}}),
		with_condition(logs, {"ArnEquals": {"aws:SourceArn": "foo:bar:baz:qux:123456789012:x"}}),
		with_condition(logs, {"ArnEquals": {"aws:SourceArn": "arn:aws-cn:cloudtrail:cn-north-1:123456789012:trail/x"}}),
		with_condition(logs, {"ArnEquals": {"aws:SourceArn": "arn:aws:s3:::bucket"}}),
		with_condition(logs, {"StringLike": {"kms:EncryptionContext:aws:secretsmanager:secret": "*"}}),
		with_condition(logs, {"StringEquals": {"kms:EncryptionContext:aws:dynamodb:tableName": "x"}}),
		with_condition(logs, {"ArnEquals": {"aws:SourceArn": "arn:aws:cloudtrail:ap-northeast-1:210987654321:trail/x"}}),
		with_condition(logs, {"ArnNotEquals": {"kms:EncryptionContext:aws:logs:arn": "arn:aws:logs:ap-northeast-1:123456789012:log-group:/x"}}),
		with_condition(logs, {"Null": {"kms:EncryptionContext:aws:logs:arn": "true"}}),
		with_condition(logs, {"ArnLike": {"kms:EncryptionContext:aws:logs:arn": "arn:aws:logs:ap-northeast-1:123456789012:log-group:*"}}),
	] {
		"[PLAN-KMS-05]" in ids([root, s])
	}
}

test_violation_service_source_partly_foreign if {
	every c in [
		{"StringEquals": {"aws:SourceAccount": ["123456789012", "210987654321"]}},
		{"ArnEquals": {"aws:SourceArn": ["arn:aws:cloudtrail:ap-northeast-1:123456789012:trail/x", "arn:aws:cloudtrail:ap-northeast-1:210987654321:trail/x"]}},
		{"ArnEquals": {"kms:EncryptionContext:aws:logs:arn": ["arn:aws:logs:ap-northeast-1:123456789012:log-group:/x", "arn:aws:logs:ap-northeast-1:210987654321:log-group:/x"]}},
		{"StringEquals": {"aws:SourceAccount": "123456789012"}, "ArnEquals": {"aws:SourceArn": "arn:aws:sns:ap-northeast-1:210987654321:t"}},
		{"StringEquals": {"aws:SourceAccount": "210987654321", "kms:EncryptionContext:foo": "bar"}},
	] {
		"[PLAN-KMS-05]" in ids([root, with_condition(logs, c)])
	}
}

test_violation_service_array_without_source if {
	s := json.patch(without(logs, "/Condition"), [{"op": "replace", "path": "/Principal/Service", "value": ["logs.ap-northeast-1.amazonaws.com", "cloudtrail.amazonaws.com"]}])
	"[PLAN-KMS-05]" in ids([root, s])
}

test_pass_service_limited_by_source if {
	every c in [
		{"StringEquals": {"aws:SourceAccount": "123456789012"}},
		{"ArnEquals": {"aws:SourceArn": "arn:aws:cloudtrail:ap-northeast-1:123456789012:trail/x"}},
		{"ArnLike": {"aws:SourceArn": "arn:aws:cloudtrail:ap-northeast-1:123456789012:trail/x"}},
		{"StringEquals": {"kms:EncryptionContext:aws:sns:topicArn": "arn:aws:sns:ap-northeast-1:123456789012:t"}},
		{"StringEquals": {"aws:SourceAccount": "123456789012"}, "ArnLike": {"aws:SourceArn": "arn:aws:s3:::bucket"}},
		{"ArnEquals": {"aws:SourceArn": "arn:aws:sns:ap-northeast-1:123456789012:t$x{y}"}},
	] {
		count(ids([root, with_condition(logs, c)])) == 0
	}
}

test_violation_for_all_values_encryption_context if {
	every c in [
		{"ForAllValues:StringEquals": {"kms:EncryptionContext:aws:logs:arn": ["x"]}},
		{"ForAllValues:ArnEquals": {"kms:EncryptionContext:aws:logs:arn": ["x"]}},
		{"forallvalues:arnequals": {"KMS:EncryptionContext:aws:logs:arn": ["x"]}},
		{"ForAllValues:StringEquals": {"kms:EncryptionContextKeys": ["aws:logs:arn"]}},
	] {
		"[PLAN-KMS-06]" in ids([root, with_condition(logs, c)])
	}
}

test_pass_for_all_values_on_deny_and_other_keys if {
	deny_no_context := {"Effect": "Deny", "Principal": "*", "Action": "kms:Decrypt", "Resource": "*", "Condition": {"ForAllValues:StringNotEquals": {"kms:EncryptionContextKeys": ["aws:logs:arn"]}}}
	other_key := json.patch(logs, [{"op": "add", "path": "/Condition/ForAllValues:StringEquals", "value": {"aws:TagKeys": ["x"]}}])
	count(ids([root, logs, deny_no_context])) == 0
	count(ids([root, other_key])) == 0
}

test_violation_unreadable_principal if {
	every s in [
		{"Effect": "Allow", "NotPrincipal": {"AWS": "arn:aws:iam::123456789012:role/a"}, "Action": "kms:Decrypt", "Resource": "*"},
		{"Effect": "Allow", "Principal": {"AWS": "arn:aws:iam::123456789012:role/a"}, "NotPrincipal": {"AWS": "arn:aws:iam::123456789012:role/b"}, "Action": "kms:Decrypt", "Resource": "*"},
		{"Effect": "Allow", "Action": "kms:Decrypt", "Resource": "*"},
		{"Effect": "Allow", "Principal": "arn:aws:iam::123456789012:role/a", "Action": "kms:Decrypt", "Resource": "*"},
		{"Effect": "Allow", "Principal": {"Federated": "arn:aws:iam::210987654321:saml-provider/x"}, "Action": "kms:Decrypt", "Resource": "*"},
		{"Effect": "Allow", "Principal": {"CanonicalUser": "x"}, "Action": "kms:Decrypt", "Resource": "*"},
		{"Effect": "Allow", "Principal": {}, "Action": "kms:Decrypt", "Resource": "*"},
		{"Effect": "Allow", "Principal": {"AWS": []}, "Action": "kms:Decrypt", "Resource": "*"},
		{"Effect": "Allow", "Principal": {"Service": []}, "Action": "kms:Decrypt", "Resource": "*"},
		{"Effect": "Allow", "Principal": {"AWS": {"x": 1}}, "Action": "kms:Decrypt", "Resource": "*"},
	] {
		"[PLAN-KMS-07]" in ids([root, s])
	}
}

test_pass_readable_principal_shapes if {
	both := json.patch(via_s3, [{"op": "add", "path": "/Principal/Service", "value": ["logs.ap-northeast-1.amazonaws.com"]}, {"op": "add", "path": "/Condition/ArnEquals", "value": logs.Condition.ArnEquals}])
	not "[PLAN-KMS-07]" in ids([root, both])
	not "[PLAN-KMS-07]" in ids([root, {"Effect": "Allow", "Principal": "*", "Action": "kms:Decrypt", "Resource": "*"}])
}

test_violation_delegation_with_crypto_or_grant if {
	every a in [
		"kms:CreateGrant", "kms:Decapsulate", "kms:Decrypt", "kms:DeriveSharedSecret", "kms:Encapsulate", "kms:Encrypt",
		"kms:GenerateDataKey", "kms:GenerateDataKeyPair", "kms:GenerateDataKeyPairWithoutPlaintext",
		"kms:GenerateDataKeyWithoutPlaintext", "kms:GenerateMac", "kms:GetPublicKey", "kms:ReEncryptFrom", "kms:ReEncryptTo",
		"kms:Sign", "kms:Verify", "kms:VerifyMac",
		"KMS:CreateGrant", "kms:GenerateDataKey*", "kms:Create*", "kms:*", "kms:Decrypt?",
	] {
		"[PLAN-KMS-08]" in ids([json.patch(root, [{"op": "replace", "path": "/Action", "value": array.concat(root.Action, [a])}]), via_s3])
	}
}

test_pass_delegation_single_action if {
	count(ids([json.patch(root, [{"op": "replace", "path": "/Action", "value": "kms:DescribeKey"}]), via_s3])) == 0
}

test_violation_delegation_with_not_action if {
	r := json.patch(without(root, "/Action"), [{"op": "add", "path": "/NotAction", "value": "kms:Decrypt"}])
	"[PLAN-KMS-08]" in ids([r, via_s3])
}

test_violation_declared_key_policy_deleted if {
	gone := {"address": declared, "type": "aws_kms_key_policy", "change": {"actions": ["delete"], "after": null, "after_unknown": {}}}
	msgs := p.deny with input as fixture.plan([gone])
	msgs == {sprintf("[PLAN-KMS-00] 宣言した state の鍵の Key Policy %s が入力にありません", [declared])}
}

test_pass_declared_key_policy_replaced if {
	replaced := json.patch(key_policy([root, via_s3, logs]), [{"op": "replace", "path": "/change/actions", "value": ["delete", "create"]}])
	count(p.deny) == 0 with input as fixture.plan([replaced])
}

test_violation_declared_address_other_type if {
	other := fixture.doc("aws_iam_role_policy", declared, "policy", {"Statement": [fixture.allow("s3:GetObject")]})
	fixture.has("[PLAN-KMS-00] 宣言した state の鍵の Key Policy", p.deny) with input as fixture.plan([other])
}

# JSON として読めれば 09 は出ない。文書の形でないものは委任が0件として 02 が落とす。
test_violation_key_policy_json_not_document if {
	every v in ["{}", "[]", "\"x\""] {
		odd := {"address": declared, "type": "aws_kms_key_policy", "change": {"actions": ["update"], "after": {"policy": v}, "after_unknown": {}}}
		ids := {substring(m, 0, 13) | some m in p.deny} with input as fixture.plan([odd])
		"[PLAN-KMS-02]" in ids
		not "[PLAN-KMS-09]" in ids
	}
}

# 管理から外す変更は変更後の文書を持たない。その理由は plan.stateful_protection が持つ。
test_pass_forgotten_other_key_policy if {
	forgotten := {"address": "module.other.aws_kms_key_policy.this", "type": "aws_kms_key_policy", "change": {"actions": ["forget"], "after": null, "after_unknown": {}}}
	count(p.deny) == 0 with input as fixture.plan([key_policy([root, via_s3]), forgotten])
}

role_change(name, actions) := {"address": sprintf("module.x.aws_iam_role.this[%q]", [name]), "type": "aws_iam_role", "change": {"actions": actions, "after": {"name": name}, "after_unknown": {}}}

kms10(name) := sprintf("[PLAN-KMS-10] p.json: role module.x.aws_iam_role.this[%q] を作るのに、それを名指す %s を書き直しません。KMS は作る前の role を名指し続けます", [name, declared])

unchanged(doc) := json.patch(doc, [
	{"op": "replace", "path": "/change/actions", "value": ["no-op"]},
	{"op": "add", "path": "/change/before", "value": doc.change.after},
])

noop_key_policy := unchanged(key_policy([root, via_s3, logs]))

test_violation_named_role_replaced_key_policy_unchanged if {
	every actions in [["delete", "create"], ["create", "delete"]] {
		msgs := p.deny with input as fixture.plan([noop_key_policy, role_change("tabp-admin-ci-plan", actions)])
		msgs == {kms10("tabp-admin-ci-plan")}
	}
}

test_pass_named_role_replaced_key_policy_rewritten if {
	updated := json.patch(key_policy([root, via_s3, logs]), [{"op": "replace", "path": "/change/actions", "value": ["update"]}])
	count(p.deny) == 0 with input as fixture.plan([updated, role_change("tabp-admin-ci-plan", ["delete", "create"])])
}

test_pass_unnamed_role_replaced if {
	count(p.deny) == 0 with input as fixture.plan([noop_key_policy, role_change("tabp-admin-ci-other", ["delete", "create"])])
}

test_pass_named_role_updated_in_place if {
	count(p.deny) == 0 with input as fixture.plan([noop_key_policy, role_change("tabp-admin-ci-plan", ["update"])])
}

test_pass_role_name_suffix_only if {
	count(p.deny) == 0 with input as fixture.plan([noop_key_policy, role_change("ci-plan", ["delete", "create"])])
}

test_violation_declared_key_policy_forgotten if {
	forgotten := {"address": declared, "type": "aws_kms_key_policy", "change": {"actions": ["forget"], "after": null, "after_unknown": {}}}
	msgs := p.deny with input as fixture.plan([forgotten])
	msgs == {sprintf("[PLAN-KMS-00] 宣言した state の鍵の Key Policy %s が入力にありません", [declared])}
}

test_violation_named_role_moved_without_moved_block if {
	gone := {"address": "module.x.aws_iam_role.old", "type": "aws_iam_role", "change": {"actions": ["delete"], "after": null, "after_unknown": {}}}
	msgs := p.deny with input as fixture.plan([noop_key_policy, gone, role_change("tabp-admin-ci-plan", ["create"])])
	msgs == {kms10("tabp-admin-ci-plan")}
}

test_violation_key_policy_updated_without_policy_change if {
	same := json.patch(noop_key_policy, [{"op": "replace", "path": "/change/actions", "value": ["update"]}])
	kms10("tabp-admin-ci-plan") in p.deny with input as fixture.plan([same, role_change("tabp-admin-ci-plan", ["delete", "create"])])
}

test_pass_key_policy_replaced if {
	replaced := json.patch(key_policy([root, via_s3, logs]), [{"op": "replace", "path": "/change/actions", "value": ["delete", "create"]}])
	count(p.deny) == 0 with input as fixture.plan([replaced, role_change("tabp-admin-ci-plan", ["delete", "create"])])
}

test_pass_other_key_policy_unchanged if {
	other := unchanged(fixture.doc("aws_kms_key_policy", "module.other.aws_kms_key_policy.this", "policy", {"Statement": [root, via_s3]}))
	updated := json.patch(key_policy([root, via_s3, logs]), [{"op": "replace", "path": "/change/actions", "value": ["update"]}])
	count(p.deny) == 0 with input as fixture.plan([updated, other, role_change("tabp-admin-ci-plan", ["delete", "create"])])
}

test_violation_created_role_name_unknown if {
	unknown := {"address": "module.x.aws_iam_role.this[\"x\"]", "type": "aws_iam_role", "change": {"actions": ["create"], "after": {}, "after_unknown": {"name": true}}}
	fixture.has("[PLAN-KMS-10] p.json: 作る role", p.deny) with input as fixture.plan([noop_key_policy, unknown])
}

test_role_path_is_part_of_the_arn if {
	pathed := json.patch(role_change("tabp-admin-ci-plan", ["delete", "create"]), [{"op": "add", "path": "/change/after/path", "value": "/ci/"}])
	count(p.deny) == 0 with input as fixture.plan([noop_key_policy, pathed])
	s := json.patch(via_s3, [{"op": "replace", "path": "/Principal/AWS", "value": "arn:aws:iam::123456789012:role/ci/tabp-admin-ci-plan"}])
	kms10("tabp-admin-ci-plan") in p.deny with input as fixture.plan([unchanged(key_policy([root, s])), pathed])
}

test_pass_sns_shape if {
	count(ids([
		root, via_sns,
		sns_publisher("SnsPublisherBudgets", "budgets.amazonaws.com"),
		sns_publisher("SnsPublisherCloudWatch", "cloudwatch.amazonaws.com"),
		sns_publisher("SnsPublisherCostAlerts", "costalerts.amazonaws.com"),
		sns_events,
	])) == 0
}

test_violation_sns_role_without_via_service if {
	"[PLAN-KMS-04]" in ids([root, with_condition(via_sns, {"StringEquals": {"kms:EncryptionContext:aws:sns:topicArn": ["arn:aws:sns:ap-northeast-1:123456789012:tabp-dev-ops-notification"]}})])
}

test_violation_sns_publisher_without_source if {
	every s in [
		without(sns_events, "/Condition"),
		without(sns_publisher("SnsPublisherCloudWatch", "cloudwatch.amazonaws.com"), "/Condition"),
		without(sns_publisher("SnsPublisherBudgets", "budgets.amazonaws.com"), "/Condition"),
		without(sns_publisher("SnsPublisherCostAlerts", "costalerts.amazonaws.com"), "/Condition"),
		with_condition(sns_publisher("SnsPublisherBudgets", "budgets.amazonaws.com"), {"StringEquals": {"aws:SourceAccount": "210987654321"}}),
		with_condition(sns_events, {"StringEquals": {"kms:EncryptionContext:aws:sns:topicArn": ["arn:aws:sns:ap-northeast-1:210987654321:tabp-dev-ops-notification"]}}),
		with_condition(sns_events, {"StringEquals": {"kms:EncryptionContext:aws:sns:topicArn": ["arn:aws:sns:*:123456789012:*"]}}),
		with_condition(sns_events, {"StringEquals": {"kms:EncryptionContext:aws:sns:topicArn": ["arn:aws-cn:sns:ap-northeast-1:123456789012:tabp-dev-ops-notification"]}}),
		with_condition(sns_events, {"StringEquals": {"kms:ViaService": "sns.ap-northeast-1.amazonaws.com"}}),
	] {
		ids([root, s]) == {"[PLAN-KMS-05]"}
	}
}

test_pass_sns_parts if {
	every statements in [[root, via_sns], [root, sns_events]] {
		count(ids(statements)) == 0
	}
}

test_violation_sns_role_without_topic if {
	every s in [
		with_condition(via_sns, {"StringEquals": {"kms:ViaService": "sns.ap-northeast-1.amazonaws.com"}}),
		with_condition(via_sns, {"StringEquals": {
			"kms:ViaService": "sns.ap-northeast-1.amazonaws.com",
			"kms:EncryptionContext:aws:sns:topicArn": ["arn:aws:sns:ap-northeast-1:210987654321:tabp-dev-ops-notification"],
		}}),
		with_condition(via_sns, {"StringEquals": {
			"kms:ViaService": "sns.ap-northeast-1.amazonaws.com",
			"kms:EncryptionContext:aws:sns:topicArn": ["arn:aws:sns:ap-northeast-1:123456789012:*"],
		}}),
		with_condition(via_sns, {"StringEquals": {
			"kms:ViaService": "sns.ap-northeast-1.amazonaws.com",
			"kms:EncryptionContext:aws:sns:topicArn": ["arn:aws:logs:ap-northeast-1:123456789012:log-group:x"],
		}}),
		with_condition(via_sns, {"StringEquals": {
			"kms:ViaService": "sns.ap-northeast-1.amazonaws.com",
			"kms:EncryptionContext:aws:sns:topicArn": ["arn:aws:sns:ap-northeast-1:123456789012:"],
		}}),
	] {
		ids([root, s]) == {"[PLAN-KMS-11]"}
	}
}

# modules/kms/tests/policy.tftest.hcl の logs_role の期待値と同じ形の文。
via_logs := {
	"Sid": "RolesViaLogs0",
	"Effect": "Allow",
	"Principal": {"AWS": ["arn:aws:iam::123456789012:role/tabp-security-sec-cloudtrail-logs"]},
	"Action": [
		"kms:Decrypt", "kms:DescribeKey", "kms:Encrypt", "kms:GenerateDataKey", "kms:GenerateDataKeyPair",
		"kms:GenerateDataKeyPairWithoutPlaintext", "kms:GenerateDataKeyWithoutPlaintext", "kms:ReEncryptFrom", "kms:ReEncryptTo",
	],
	"Resource": "*",
	"Condition": {
		"StringEquals": {"kms:ViaService": "logs.ap-northeast-1.amazonaws.com"},
		"ArnEquals": {"kms:EncryptionContext:aws:logs:arn": ["arn:aws:logs:ap-northeast-1:123456789012:log-group:tabp-security-sec-cloudtrail-logs"]},
	},
}

logs_role_with(arns) := with_condition(via_logs, {
	"StringEquals": {"kms:ViaService": "logs.ap-northeast-1.amazonaws.com"},
	"ArnEquals": {"kms:EncryptionContext:aws:logs:arn": arns},
})

test_pass_logs_role_shape if {
	count(ids([root, logs, via_logs])) == 0
	count(ids([root, logs_role_with(["arn:aws:logs:ap-northeast-1:123456789012:log-group:a", "arn:aws:logs:ap-northeast-1:123456789012:log-group:/b/c"])])) == 0
}

test_violation_logs_role_without_via_service if {
	"[PLAN-KMS-04]" in ids([root, with_condition(via_logs, {"ArnEquals": {"kms:EncryptionContext:aws:logs:arn": ["arn:aws:logs:ap-northeast-1:123456789012:log-group:x"]}})])
}

test_violation_logs_role_without_log_group if {
	every s in [
		with_condition(via_logs, {"StringEquals": {"kms:ViaService": "logs.ap-northeast-1.amazonaws.com"}}),
		logs_role_with(["arn:aws:logs:ap-northeast-1:210987654321:log-group:x"]),
		logs_role_with(["arn:aws:logs:ap-northeast-1:123456789012:log-group:*"]),
		logs_role_with(["arn:aws:logs:us-east-1:123456789012:log-group:x"]),
		logs_role_with(["arn:aws-cn:logs:ap-northeast-1:123456789012:log-group:x"]),
		logs_role_with(["arn:aws:logs:ap-northeast-1:123456789012:log-group:"]),
		logs_role_with(["arn:aws:logs:ap-northeast-1:123456789012:log-group:x:log-stream:y"]),
		logs_role_with(["arn:aws:sns:ap-northeast-1:123456789012:x"]),
		logs_role_with(["arn:aws:logs:ap-northeast-1:123456789012:log-group:x", "arn:aws:logs:ap-northeast-1:210987654321:log-group:y"]),
		logs_role_with(["arn:aws:logs:ap-northeast-1:123456789012:log-group:${aws:PrincipalTag/t}"]),
	] {
		ids([root, s]) == {"[PLAN-KMS-14]"}
	}
}

test_pass_logs_service_is_not_logs_role if {
	count({i | some i in ids([root, logs]); i == "[PLAN-KMS-14]"}) == 0
	count({i | some i in ids([root, via_sns]); i == "[PLAN-KMS-14]"}) == 0
}

test_pass_s3_role_is_not_sns if {
	count(ids([root, via_s3])) == 0
}

test_pass_s3_read_shapes if {
	every s in [
		s3_read_with("StringEquals", [own_object, "arn:aws:s3:::tabp-admin-tfstate-123456789012-ap-northeast-1-an/workload/terraform.tfstate.tflock"]),
		s3_read_with("ArnEquals", [own_object]),
		s3_read_with("StringLike", [own_object]),
		s3_read_with("ArnLike", own_object),
		with_condition(via_s3_read, {"STRINGEQUALS": {
			"KMS:VIASERVICE": "s3.ap-northeast-1.amazonaws.com",
			"KMS:ENCRYPTIONCONTEXT:AWS:S3:ARN": own_object,
		}}),
		json.patch(via_s3_read, [{"op": "replace", "path": "/Action", "value": ["kms:Decrypt", "kms:DescribeKey"]}]),
		s3_read_with("StringEquals", ["arn:aws:s3:::tabp-admin-tfstate-123456789012-ap-northeast-1-an/a/b:c"]),
		with_condition(via_s3_read, {"StringEquals": {
			"kms:ViaService": ["s3.ap-northeast-1.amazonaws.com", "s3.us-east-1.amazonaws.com"],
			"kms:EncryptionContext:aws:s3:arn": ["arn:aws:s3:::a.b-c-123456789012-us-east-1-an/k"],
		}}),
	] {
		count(ids([root, s])) == 0
	}
}

# ViaService と region は実在の形ではない。見るのは partition（aws-cn）の置換だけ。
test_pass_s3_read_other_partition if {
	cn_root := json.patch(root, [{"op": "replace", "path": "/Principal/AWS", "value": "arn:aws-cn:iam::123456789012:root"}])
	s := json.patch(
		with_condition(via_s3_read, {"StringEquals": {
			"kms:ViaService": "s3.cn-north-1.amazonaws.com",
			"kms:EncryptionContext:aws:s3:arn": ["arn:aws-cn:s3:::x-123456789012-cn-north-1-an/k"],
		}}),
		[{"op": "replace", "path": "/Principal/AWS", "value": ["arn:aws-cn:iam::123456789012:role/r"]}],
	)
	count(bare_ids([cn_root, s, cn_state_read, cn_reader])) == 0
}

# 書く文も object の限定を求める。限らない形は Action の書き方によらず落とす。
test_violation_s3_read_write_without_object if {
	every s in [
		json.patch(with_condition(via_s3, via_s3_service), [{"op": "replace", "path": "/Action", "value": "kms:*"}]),
		with_condition(via_s3, via_s3_service),
		json.patch(with_condition(via_s3, via_s3_service), [{"op": "replace", "path": "/Action", "value": ["kms:Decrypt", "kms:GenerateDataKey*"]}]),
		json.patch(with_condition(via_s3, via_s3_service), [{"op": "replace", "path": "/Action", "value": "kms:GenerateDataKey"}]),
		json.patch(with_condition(via_s3, via_s3_service), [{"op": "remove", "path": "/Action"}, {"op": "add", "path": "/NotAction", "value": ["kms:Encrypt"]}]),
		s3_write_with("StringEquals", []),
		s3_write_with("StringNotLike", [sprintf("%s/pr/*", [plan_output])]),
		s3_write_with("StringLikeIfExists", [sprintf("%s/pr/*", [plan_output])]),
	] {
		ids([root, s]) == {"[PLAN-KMS-12]"}
	}
}

# 鍵の生成を許す文は、固定の object と、Bucket を固定し末尾の * だけを持つ接頭辞の pattern（StringLike・ArnLike の下）を受ける。
test_pass_s3_read_write_shapes if {
	every s in [
		via_s3,
		s3_write_with("StringLike", [own_object, sprintf("%s/apply/*", [plan_output])]),
		s3_write_with("StringLike", ["arn:aws:s3:::tabp-admin-tfapply-123456789012-ap-northeast-1-an/*"]),
		s3_write_with("StringLike", sprintf("%s/a/b.c/*", [plan_output])),
		s3_write_with("ArnLike", [sprintf("%s/pr/*", [plan_output])]),
		s3_write_with("StringEquals", [own_object]),
		s3_write_with("STRINGLIKE", [sprintf("%s/pr/*", [plan_output])]),
		json.patch(via_s3, [{"op": "replace", "path": "/Action", "value": ["kms:Decrypt", "kms:GenerateDataKey*"]}]),
		json.patch(via_s3, [{"op": "replace", "path": "/Action", "value": "kms:GenerateDataKey"}]),
		json.patch(via_s3, [{"op": "remove", "path": "/Action"}, {"op": "add", "path": "/NotAction", "value": ["kms:Encrypt"]}]),
	] {
		count(ids([root, s])) == 0
	}
}

test_violation_s3_read_write_bad_pattern if {
	every v in [
		sprintf("%s/pr/*/x", [plan_output]),
		sprintf("%s/pr/?", [plan_output]),
		sprintf("%s/pr/x?", [plan_output]),
		sprintf("%s/${aws:username}/*", [plan_output]),
		sprintf("%s/pr/${aws:username}*", [plan_output]),
		sprintf("%s/pr*", [plan_output]),
		sprintf("%s/pr//*", [plan_output]),
		sprintf("%s//*", [plan_output]),
		sprintf("%s/**", [plan_output]),
		sprintf("%s/pr/**", [plan_output]),
		"arn:aws:s3:::tabp-*-an/pr/*",
		"arn:aws:s3:::*/pr/*",
		"arn:aws:s3:::tabp-admin-tfplan-111111111111-ap-northeast-1-an/pr/*",
		"arn:aws:s3:::tabp-admin-tfplan-123456789012-us-east-1-an/pr/*",
		"arn:aws:s3:::tabp-admin-tfplan/pr/*",
		"arn:aws-cn:s3:::tabp-admin-tfplan-123456789012-ap-northeast-1-an/pr/*",
		"arn:aws:s3:::tabp-admin-tfplan-123456789012-ap-northeast-1-an*",
		"*",
	] {
		ids([root, s3_write_with("StringLike", [v])]) == {"[PLAN-KMS-12]"}
	}
}

# StringEquals は * を文字として読むので、pattern の形でも何にも当たらない。read の文の pattern も受けない。
test_violation_s3_pattern_outside_like_or_write if {
	every s in [
		s3_write_with("StringEquals", [sprintf("%s/pr/*", [plan_output])]),
		s3_write_with("ArnEquals", [sprintf("%s/pr/*", [plan_output])]),
		s3_read_with("StringLike", [sprintf("%s/pr/*", [plan_output])]),
		s3_read_with("ArnLike", [sprintf("%s/pr/*", [plan_output])]),
		json.patch(s3_write_with("StringLike", [sprintf("%s/pr/*", [plan_output])]), [{"op": "replace", "path": "/Action", "value": [1]}]),
	] {
		ids([root, s]) == {"[PLAN-KMS-12]"}
	}
}

# 同じ値を StringEquals と StringLike の両方に置いても、StringEquals の下の pattern は落とす。
test_violation_s3_pattern_under_both_operators if {
	v := sprintf("%s/pr/*", [plan_output])
	s := with_condition(via_s3, object.union(via_s3_service, {
		"StringLike": {"kms:EncryptionContext:aws:s3:arn": [v]},
		"StringEquals": {"kms:ViaService": "s3.ap-northeast-1.amazonaws.com", "kms:EncryptionContext:aws:s3:arn": [v]},
	}))
	ids([root, s]) == {"[PLAN-KMS-12]"}
}

test_violation_s3_read_without_object if {
	every s in [
		with_condition(via_s3_read, {"StringEquals": {"kms:ViaService": "s3.ap-northeast-1.amazonaws.com"}}),
		s3_read_with("StringEqualsIfExists", [own_object]),
		s3_read_with("StringEqualsIgnoreCase", [own_object]),
		s3_read_with("ForAnyValue:StringEquals", [own_object]),
		s3_read_with("StringNotEquals", [own_object]),
		with_condition(via_s3_read, {"StringEquals": {
			"kms:ViaService": "s3.ap-northeast-1.amazonaws.com",
			"kms:EncryptionContext:aws:s3:bucket": "tabp-admin-tfstate-123456789012-ap-northeast-1-an",
		}}),
		json.patch(with_condition(via_s3_read, {"StringEquals": {"kms:ViaService": "s3.ap-northeast-1.amazonaws.com"}}), [{"op": "remove", "path": "/Action"}, {"op": "add", "path": "/NotAction", "value": ["kms:GenerateDataKey*", "kms:Encrypt"]}]),
		json.patch(with_condition(via_s3_read, {"StringEquals": {"kms:ViaService": "s3.ap-northeast-1.amazonaws.com"}}), [{"op": "replace", "path": "/Action", "value": [1]}]),
		json.patch(with_condition(via_s3_read, {"StringEquals": {"kms:ViaService": "s3.ap-northeast-1.amazonaws.com"}}), [{"op": "remove", "path": "/Action"}]),
		json.patch(with_condition(via_s3_read, {"StringEquals": {"kms:ViaService": "s3.ap-northeast-1.amazonaws.com"}}), [{"op": "replace", "path": "/Action", "value": []}]),
		json.patch(with_condition(via_s3_read, {"StringEquals": {"kms:ViaService": "s3.ap-northeast-1.amazonaws.com"}}), [{"op": "remove", "path": "/Action"}, {"op": "add", "path": "/NotAction", "value": [1]}]),
		json.patch(with_condition(via_s3_read, {"StringEquals": {"kms:ViaService": "s3.ap-northeast-1.amazonaws.com"}}), [{"op": "replace", "path": "/Action", "value": "kms:Dec*"}]),
		s3_read_with("StringEquals", []),
	] {
		ids([root, s]) == {"[PLAN-KMS-12]"}
	}
}

test_violation_s3_read_foreign_object if {
	every s in [
		s3_read_with("StringEquals", ["arn:aws:s3:::tabp-admin-tfstate-210987654321-ap-northeast-1-an/k"]),
		s3_read_with("StringEquals", ["arn:aws:s3:::bkt/k"]),
		s3_read_with("StringEquals", ["arn:aws:s3:::tabp-admin-tfstate-123456789012-us-east-1-an/k"]),
		s3_read_with("StringEquals", ["arn:aws-cn:s3:::tabp-admin-tfstate-123456789012-ap-northeast-1-an/k"]),
		s3_read_with("StringLike", ["arn:aws:s3:::tabp-admin-tfstate-123456789012-ap-northeast-1-an/identity/*"]),
		s3_read_with("StringEquals", ["arn:aws:s3:::tabp-admin-tfstate-123456789012-ap-northeast-1-an/${aws:PrincipalTag/k}"]),
		s3_read_with("StringEquals", ["arn:aws:s3:::tabp123456789012-ap-northeast-1-an/k"]),
		s3_read_with("StringEquals", ["*"]),
		s3_read_with("StringEquals", ["arn:aws:s3:::tabp-admin-tfstate-123456789012-ap-northeast-1-an/k?"]),
		s3_read_with("StringEquals", ["arn:aws:s3:::tabp-admin-tfstate-123456789012-ap-northeast-1-an/"]),
		s3_read_with("StringEquals", ["arn:aws:sns:ap-northeast-1:123456789012:t"]),
		s3_read_with("StringEquals", [1]),
		s3_read_with("StringEquals", [own_object, "arn:aws:s3:::bkt/k"]),
		with_condition(via_s3, {"StringEquals": {
			"kms:ViaService": "s3.ap-northeast-1.amazonaws.com",
			"kms:EncryptionContext:aws:s3:arn": ["arn:aws:s3:::bkt/k"],
		}}),
	] {
		# 読み手の文を含めない形で見る。state の鍵が読み手の文を欠くので 15 も出る。
		bare_ids([root, s]) == {"[PLAN-KMS-12]", "[PLAN-KMS-15]"}
	}
}

test_violation_s3_read_bucket_arn if {
	msgs := p.deny with input as fixture.plan([key_policy([root, s3_read_with("StringEquals", ["arn:aws:s3:::tabp-admin-tfstate-123456789012-ap-northeast-1-an"])])])
	fixture.has("[PLAN-KMS-12] p.json: module.state_backend.module.kms.aws_kms_key_policy.this が S3 経由の role の文の object に Bucket の ARN", msgs)
	count({m | some m in msgs; contains(m, "account regional namespace の Bucket の object の ARN でない")}) == 0
}

test_violation_s3_read_account_undefined if {
	r2 := json.patch(root, [{"op": "replace", "path": "/Sid", "value": "Root2"}])
	every statements in [[via_s3_read], [root, r2, via_s3_read]] {
		some m in p.deny with input as fixture.plan([key_policy(statements)])
		contains(m, "account regional namespace の Bucket の object の ARN でない")
	}
}

# 規則ごとの文言で、限定の欠落と object の誤りを取り違えないことを見る。
test_violation_s3_read_rule_messages if {
	missing := p.deny with input as fixture.plan([key_policy([root, with_condition(via_s3_read, {"StringEquals": {"kms:ViaService": "s3.ap-northeast-1.amazonaws.com"}})])])
	some m1 in missing
	contains(m1, "暗号操作を object の ARN（kms:EncryptionContext:aws:s3:arn）で限らずに許可しています")
	foreign := p.deny with input as fixture.plan([key_policy([root, s3_read_with("StringEquals", ["arn:aws:s3:::bkt/k"])])])
	some m2 in foreign
	contains(m2, "account regional namespace の Bucket の object の ARN でない")
	count({m | some m in foreign; contains(m, "で限らずに許可しています")}) == 0
}

test_violation_s3_read_region_unreadable if {
	every v in ["s3.amazonaws.com", "s3.ap-northeast-1.amazonaws.com.evil"] {
		s := with_condition(via_s3_read, {"StringEquals": {"kms:ViaService": v, "kms:EncryptionContext:aws:s3:arn": own_object}})
		some m in p.deny with input as fixture.plan([key_policy([root, s])])
		contains(m, "account regional namespace の Bucket の object の ARN でない")
	}
}

test_pass_s3_read_out_of_scope if {
	every s in [
		json.patch(with_condition(via_s3_read, {"StringEquals": {"kms:ViaService": "s3.ap-northeast-1.amazonaws.com"}}), [{"op": "replace", "path": "/Principal/AWS", "value": "arn:aws:iam::123456789012:root"}]),
		json.patch(with_condition(via_s3_read, {"StringEquals": {"kms:ViaService": "s3.ap-northeast-1.amazonaws.com"}}), [{"op": "replace", "path": "/Action", "value": ["kms:DescribeKey"]}]),
		json.patch(with_condition(via_s3_read, {"StringEquals": {"kms:ViaService": "s3.ap-northeast-1.amazonaws.com", "kms:EncryptionContext:aws:s3:arn": ["arn:aws:s3:::bkt/k"]}}), [{"op": "replace", "path": "/Principal/AWS", "value": "arn:aws:iam::123456789012:root"}, {"op": "replace", "path": "/Action", "value": ["kms:DescribeKey"]}]),
		json.patch(via_sns, [{"op": "replace", "path": "/Action", "value": [1]}]),
		with_condition(via_sns, {"StringEquals": {
			"kms:ViaService": "sns.ap-northeast-1.amazonaws.com",
			"kms:EncryptionContext:aws:sns:topicArn": ["arn:aws:sns:ap-northeast-1:123456789012:t"],
			"kms:EncryptionContext:aws:s3:arn": ["arn:aws:s3:::bkt/k"],
		}}),
	] {
		count({i | some i in bare_ids([root, s]); i == "[PLAN-KMS-12]"}) == 0
	}
}

test_violation_s3_read_mixed_via_service if {
	s := with_condition(via_s3_read, {"StringEquals": {"kms:ViaService": ["sns.ap-northeast-1.amazonaws.com", "s3.ap-northeast-1.amazonaws.com"]}})
	{"[PLAN-KMS-11]", "[PLAN-KMS-12]"} == {i | some i in ids([root, s]); i in {"[PLAN-KMS-11]", "[PLAN-KMS-12]"}}
}

trail_encrypt := {
	"Sid": "CloudTrailEncrypt",
	"Effect": "Allow",
	"Principal": {"Service": "cloudtrail.amazonaws.com"},
	"Action": "kms:GenerateDataKey*",
	"Resource": "*",
	"Condition": {"StringEquals": {
		"aws:SourceArn": ["arn:aws:cloudtrail:ap-northeast-1:111111111111:trail/tabp-org"],
		"kms:EncryptionContext:aws:cloudtrail:arn": ["arn:aws:cloudtrail:ap-northeast-1:111111111111:trail/tabp-org"],
	}},
}

config_service := {
	"Sid": "ConfigService",
	"Effect": "Allow",
	"Principal": {"Service": "config.amazonaws.com"},
	"Action": ["kms:Decrypt", "kms:GenerateDataKey"],
	"Resource": "*",
	"Condition": {"StringEquals": {"aws:SourceAccount": ["111111111111", "222222222222"]}},
}

cross := {"cross_account_sources": {declared: ["cloudtrail.amazonaws.com", "config.amazonaws.com"]}}

cross_ids(statements, decl) := found if {
	found := {substring(m, 0, 13) | some m in p.deny} with input as fixture.plan([key_policy(statements)])
		with data.policy_plan as object.union(object.remove(data.policy_plan, ["kms_key_policy"]), {"kms_key_policy": decl})
}

test_pass_declared_cross_account_sources if {
	count(cross_ids([root, trail_encrypt, config_service], cross)) == 0
}

test_violation_cross_account_sources_not_declared if {
	every decl in [
		{},
		{"cross_account_sources": {}},
		{"cross_account_sources": {"module.other.aws_kms_key_policy.this": ["cloudtrail.amazonaws.com", "config.amazonaws.com"]}},
		{"cross_account_sources": {declared: ["config.amazonaws.com"]}},
		{"cross_account_sources": {declared: "cloudtrail.amazonaws.com"}},
		{"cross_account_sources": []},
	] {
		"[PLAN-KMS-05]" in cross_ids([root, trail_encrypt], decl)
	}
}

test_violation_declared_cross_account_sources_not_typed if {
	every c in [
		{"StringEquals": {"aws:SourceArn": "arn:aws:cloudtrail:ap-northeast-1:*:trail/tabp-org"}},
		{"StringLike": {"aws:SourceArn": "arn:aws:cloudtrail:ap-northeast-1:111111111111:trail/*"}},
		{"StringEquals": {"aws:SourceArn": "arn:aws-cn:cloudtrail:cn-north-1:111111111111:trail/tabp-org"}},
		{"StringEquals": {"aws:SourceArn": "arn:aws:s3:::bucket"}},
		{"StringEquals": {"aws:SourceAccount": "*"}},
		{"StringEquals": {"aws:SourceAccount": "1111"}},
	] {
		"[PLAN-KMS-05]" in cross_ids([root, with_condition(trail_encrypt, c)], cross)
	}
}

# 宣言したサービスと宣言の外のサービスを1つの文に並べても、外のアカウントは受けない。
test_violation_declared_cross_account_mixed_principal if {
	s := json.patch(trail_encrypt, [{"op": "replace", "path": "/Principal/Service", "value": ["cloudtrail.amazonaws.com", "logs.ap-northeast-1.amazonaws.com"]}])
	"[PLAN-KMS-05]" in cross_ids([root, s], cross)
}

# 宣言した文でも、許す値と外の値が混ざれば外の値の規則だけが落とす。
test_violation_declared_cross_account_mixed_values if {
	every v in ["arn:aws:s3:::bucket", "arn:aws:cloudtrail:ap-northeast-1::trail/x", "1111"] {
		c := {"StringEquals": {
			"aws:SourceArn": ["arn:aws:cloudtrail:ap-northeast-1:111111111111:trail/tabp-org", v],
			"kms:EncryptionContext:aws:cloudtrail:arn": ["arn:aws:cloudtrail:ap-northeast-1:111111111111:trail/tabp-org"],
		}}
		found := p.deny with input as fixture.plan([key_policy([root, with_condition(trail_encrypt, c)])])
			with data.policy_plan as object.union(object.remove(data.policy_plan, ["kms_key_policy"]), {"kms_key_policy": cross})
		some m in found
		contains(m, "委任のアカウントの外の値")
	}
}

test_violation_cross_account_sources_empty_service_list if {
	"[PLAN-KMS-05]" in cross_ids([root, trail_encrypt], {"cross_account_sources": {declared: []}})
}

# エスケープと閉じない ${ も、policy 変数と同じく落とす側に倒す。
test_violation_source_policy_variable if {
	every c in [
		{"ArnEquals": {"kms:EncryptionContext:aws:logs:arn": ["arn:aws:logs:ap-northeast-1:123456789012:log-group:${aws:PrincipalTag/t}"]}},
		{"ArnEquals": {"kms:EncryptionContext:aws:logs:arn": [
			"arn:aws:logs:ap-northeast-1:123456789012:log-group:/tabp/admin/s3-access/plan",
			"arn:aws:logs:ap-northeast-1:123456789012:log-group:${aws:PrincipalTag/t}",
		]}},
		{"ArnEquals": {"aws:SourceArn": ["arn:aws:sns:ap-northeast-1:123456789012:${aws:PrincipalTag/t}"]}},
		{"ArnEquals": {"aws:SourceArn": ["arn:aws:sns:ap-northeast-1:123456789012:${aws:PrincipalTag/t, 'x'}"]}},
		{"ArnEquals": {"aws:SourceArn": ["arn:aws:sns:ap-northeast-1:123456789012:t${$}"]}},
		{"ArnEquals": {"aws:SourceArn": ["arn:aws:sns:ap-northeast-1:123456789012:t${"]}},
		{"StringEquals": {"aws:SourceArn": ["arn:aws:s3:::${aws:PrincipalTag/b}"], "aws:SourceAccount": "123456789012"}},
	] {
		ids([root, with_condition(logs, c)]) == {"[PLAN-KMS-05]"}
		some m in p.deny with input as fixture.plan([key_policy([root, with_condition(logs, c)])])
		contains(m, "wildcard か policy 変数を含む値")
	}
}

test_violation_source_not_string if {
	"[PLAN-KMS-05]" in ids([root, with_condition(logs, {"StringEquals": {"aws:SourceAccount": [123456789012]}})])
}

test_violation_cross_account_source_policy_variable if {
	c := {"StringEquals": {
		"aws:SourceArn": ["arn:aws:cloudtrail:ap-northeast-1:111111111111:trail/${aws:PrincipalTag/t}"],
		"kms:EncryptionContext:aws:cloudtrail:arn": ["arn:aws:cloudtrail:ap-northeast-1:111111111111:trail/tabp-org"],
	}}
	cross_ids([root, with_condition(trail_encrypt, c)], cross) == {"[PLAN-KMS-05]"}
}

# 名前に : を含む変数は ARN の区切りの数で落ち、: を含まない形は変数の判定で落ちる。
test_violation_topic_policy_variable if {
	every t in ["${aws:PrincipalTag/t}", "t${$}", "${x}"] {
		c := {"StringEquals": {"kms:ViaService": "sns.ap-northeast-1.amazonaws.com", "kms:EncryptionContext:aws:sns:topicArn": [concat("", ["arn:aws:sns:ap-northeast-1:123456789012:", t])]}}
		ids([root, with_condition(via_sns, c)]) == {"[PLAN-KMS-11]"}
	}
}

# IAM は同じ条件キーの2つの演算子を AND で読むので、固定の object と pattern を分けた文はどちらの要求も通さない。
test_violation_s3_arn_under_two_operators if {
	every c in [
		{
			"StringEquals": {"kms:ViaService": "s3.ap-northeast-1.amazonaws.com", "kms:EncryptionContext:aws:s3:arn": [own_object]},
			"StringLike": {"kms:EncryptionContext:aws:s3:arn": [sprintf("%s/pr/*", [plan_output])]},
		},
		{
			"StringEquals": {"kms:ViaService": "s3.ap-northeast-1.amazonaws.com"},
			"StringLike": {"kms:EncryptionContext:aws:s3:arn": [sprintf("%s/pr/*", [plan_output])]},
			"ArnLike": {"kms:EncryptionContext:aws:s3:arn": [sprintf("%s/branch/*", [plan_output])]},
		},
		{
			"StringEquals": {"kms:ViaService": "s3.ap-northeast-1.amazonaws.com"},
			"StringLike": {
				"kms:EncryptionContext:aws:s3:arn": [sprintf("%s/pr/*", [plan_output])],
				"KMS:ENCRYPTIONCONTEXT:AWS:S3:ARN": [sprintf("%s/branch/*", [plan_output])],
			},
		},
	] {
		msgs := p.deny with input as fixture.plan([key_policy([root, with_condition(via_s3, c)])])
		fixture.has("[PLAN-KMS-12] p.json: module.state_backend.module.kms.aws_kms_key_policy.this の S3 経由の文が kms:EncryptionContext:aws:s3:arn を2つ以上の演算子", msgs)
	}
}

test_pass_read_statement_single_operator if {
	count({i | some i in ids([root, via_s3_read]); i == "[PLAN-KMS-12]"}) == 0
}

# メンバーの instance の宣言。decl.json は admin-identity の宣言を持たないので、テストが持つ。
member_instances := {"admin-identity": [
	{"name": "security", "env": "security", "state_backend": "module.state_backend_security.", "deployment_identity": "module.deployment_identity_security."},
	{"name": "log-archive", "env": "log-archive", "state_backend": "module.state_backend_log_archive.", "deployment_identity": "module.deployment_identity_log_archive."},
]}

# plan 一式のアカウントと env を置換して、メンバーアカウントの instance の形にする。
member_of(x, account, env) := json.unmarshal(strings.replace_n({"123456789012": account, "tabp-admin-": sprintf("tabp-%s-", [env])}, json.marshal(x)))

security_key_policy_address := "module.state_backend_security.module.kms.aws_kms_key_policy.this"

log_archive_key_policy_address := "module.state_backend_log_archive.module.kms.aws_kms_key_policy.this"

member_key_policy(address, account, env) := fixture.doc("aws_kms_key_policy", address, "policy", {"Version": "2012-10-17", "Statement": member_of([root, via_s3, via_s3_read, reader], account, env)})

security_key_policy := member_key_policy(security_key_policy_address, "111111111111", "security")

log_archive_key_policy := member_key_policy(log_archive_key_policy_address, "222222222222", "log-archive")

admin_identity(rcs) := [{"path": "input/admin-identity.json", "contents": {"plan_format_version": "1.2", "resource_changes": rcs}}]

test_declared_instances_are_well_formed if {
	count(lib.instance_shape_errors) == 0 with input as []
}

test_pass_member_key_policies_created if {
	roles := [
		{"address": "module.deployment_identity_security.module.github_oidc.aws_iam_role.this[\"plan\"]", "type": "aws_iam_role", "change": {"actions": ["create"], "after": {"name": "tabp-security-ci-plan", "path": "/"}, "after_unknown": {"arn": true}}},
		{"address": "module.deployment_identity_log_archive.module.github_oidc.aws_iam_role.this[\"plan\"]", "type": "aws_iam_role", "change": {"actions": ["create"], "after": {"name": "tabp-log-archive-ci-plan", "path": "/"}, "after_unknown": {"arn": true}}},
	]
	count(p.deny) == 0 with data.policy_plan.state_backend.instances as member_instances with input as admin_identity(array.concat([noop_key_policy, security_key_policy, log_archive_key_policy], roles))
}

# メンバーの state の鍵の読み手の例外は、その instance の root の文書にだけ当たる。別の root の同じ address の読み手は 01 で落ちる。
test_violation_member_reader_in_other_root if {
	other := {"path": "input/other.json", "contents": {"plan_format_version": "1.2", "resource_changes": [security_key_policy]}}
	inp := array.concat(admin_identity([noop_key_policy, security_key_policy, log_archive_key_policy]), [other])
	msgs := p.deny with data.policy_plan.state_backend.instances as member_instances with input as inp
	fixture.has(sprintf("[PLAN-KMS-01] input/other.json: %s が Principal \"*\" に許可しています", [security_key_policy_address]), msgs)
	not fixture.has(sprintf("[PLAN-KMS-01] input/admin-identity.json: %s", [security_key_policy_address]), msgs)
}

# instance の deployment_identity_root の文書の同じ address の読み手にも、例外は当たらない。
test_violation_member_reader_in_deployment_identity_root if {
	doc := {"path": "deployment-identity.json", "contents": {"plan_format_version": "1.2", "resource_changes": [security_key_policy]}}
	sb := {"path": "state-backend.json", "contents": {"plan_format_version": "1.2", "resource_changes": [security_key_policy]}}
	msgs := p.deny with input as [sb, doc]
	fixture.has(sprintf("[PLAN-KMS-01] deployment-identity.json: %s が Principal \"*\" に許可しています", [security_key_policy_address]), msgs)
	not fixture.has(sprintf("[PLAN-KMS-01] state-backend.json: %s が Principal", [security_key_policy_address]), msgs)
	not fixture.has(sprintf("[PLAN-KMS-15] deployment-identity.json: %s", [security_key_policy_address]), msgs)
}

test_violation_member_key_policy_absent if {
	msgs := p.deny with data.policy_plan.state_backend.instances as member_instances with input as admin_identity([noop_key_policy, security_key_policy])
	msgs == {sprintf("[PLAN-KMS-00] admin-identity の instance log-archive: 宣言した state の鍵の Key Policy %s が入力にありません", [log_archive_key_policy_address])}
}

test_pass_member_key_policy_not_required_outside_its_root if {
	count(p.deny) == 0 with input as fixture.plan([noop_key_policy])
}

test_violation_member_key_policy_only_in_another_file if {
	inp := array.concat(admin_identity([noop_key_policy, security_key_policy]), fixture.plan([log_archive_key_policy]))
	fixture.has(sprintf("[PLAN-KMS-00] admin-identity の instance log-archive: 宣言した state の鍵の Key Policy %s が入力にありません", [log_archive_key_policy_address]), p.deny) with data.policy_plan.state_backend.instances as member_instances with input as inp
}

test_violation_member_role_created_member_key_policy_unchanged if {
	role := {"address": "module.deployment_identity_security.module.github_oidc.aws_iam_role.this[\"plan\"]", "type": "aws_iam_role", "change": {"actions": ["delete", "create"], "after": {"name": "tabp-security-ci-plan"}, "after_unknown": {}}}
	msgs := p.deny with data.policy_plan.state_backend.instances as member_instances with input as admin_identity([noop_key_policy, unchanged(security_key_policy), log_archive_key_policy, role])
	msgs == {sprintf("[PLAN-KMS-10] input/admin-identity.json: role %s を作るのに、それを名指す %s を書き直しません。KMS は作る前の role を名指し続けます", [role.address, security_key_policy_address])}
}

test_violation_instances_malformed if {
	every instances in [
		[],
		{},
		{"admin-identity": []},
		{"admin-identity": [{"name": "security", "env": "security", "state_backend": "module.state_backend_security", "deployment_identity": "module.deployment_identity_security."}]},
	] {
		d := json.patch(data.policy_plan, [{"op": "replace", "path": "/state_backend/instances", "value": instances}])
		msgs := p.deny with input as admin_identity([noop_key_policy, security_key_policy, log_archive_key_policy]) with data.policy_plan as d
		fixture.has("[PLAN-KMS-00] data.policy_plan.state_backend.instances", msgs)
	}
}

test_violation_declared_key_policy_outside_the_module if {
	d := json.patch(data.policy_plan, [{"op": "replace", "path": "/state_backend/key_policy", "value": "module.other.aws_kms_key_policy.this"}])
	fixture.has("[PLAN-KMS-00] 宣言 state_backend.key_policy \"module.other.aws_kms_key_policy.this\" が state_backend.module か deployment_identity.module で始まりません", p.deny) with input as fixture.plan([noop_key_policy]) with data.policy_plan as d
}

security_key_policy_with(statements) := fixture.doc("aws_kms_key_policy", security_key_policy_address, "policy", {"Version": "2012-10-17", "Statement": member_of(array.concat(statements, [via_s3_read, reader]), "111111111111", "security")})

test_pass_member_sns_role if {
	count(p.deny) == 0 with data.policy_plan.state_backend.instances as member_instances with input as admin_identity([noop_key_policy, security_key_policy_with([root, via_sns]), log_archive_key_policy])
}

test_violation_member_sns_role_with_foreign_topic if {
	s := with_condition(via_sns, {"StringEquals": {
		"kms:ViaService": "sns.ap-northeast-1.amazonaws.com",
		"kms:EncryptionContext:aws:sns:topicArn": ["arn:aws:sns:ap-northeast-1:222222222222:tabp-dev-ops-notification"],
	}})
	msgs := p.deny with data.policy_plan.state_backend.instances as member_instances with input as admin_identity([noop_key_policy, security_key_policy_with([root, s]), log_archive_key_policy])
	msgs == {sprintf("[PLAN-KMS-11] input/admin-identity.json: %s が SNS 経由の arn:aws:iam::111111111111:role/tabp-dev-heartbeat に、委任のアカウントの Topic の ARN（kms:EncryptionContext:aws:sns:topicArn）を限らずに許可しています", [security_key_policy_address])}
}

# 宣言を外したメンバーの Key Policy の forget は数えない（lib/instances.rego の instances が持つ前提）。
test_pass_removed_member_key_policies_forgotten if {
	gone := [json.patch(kp, [{"op": "replace", "path": "/change/actions", "value": ["forget"]}, {"op": "replace", "path": "/change/after", "value": null}]) | some kp in [security_key_policy, log_archive_key_policy]]
	d := json.patch(data.policy_plan, [{"op": "remove", "path": "/state_backend/instances"}])
	count(p.deny) == 0 with input as admin_identity(array.concat([noop_key_policy], gone)) with data.policy_plan as d
}

# 宣言に無い instance の Key Policy は、宣言で引く 00 と 10 の対象ではない（宣言に無いことは plan.resource_policy_exclusive と
# plan.state_backend_write_deny の 00 が落とす）。型で見る規則は、宣言に依らず見る。
test_pass_undeclared_member_key_policy_is_not_a_declared_subject if {
	other := "module.state_backend_other.module.kms.aws_kms_key_policy.this"
	role := {"address": "module.deployment_identity_other.module.github_oidc.aws_iam_role.this[\"plan\"]", "type": "aws_iam_role", "change": {"actions": ["delete", "create"], "after": {"name": "tabp-security-ci-plan"}, "after_unknown": {}}}
	msgs := p.deny with data.policy_plan.state_backend.instances as member_instances with input as admin_identity([noop_key_policy, security_key_policy, log_archive_key_policy, unchanged(member_key_policy(other, "111111111111", "security")), role])
	not fixture.has(sprintf("[PLAN-KMS-10] input/admin-identity.json: role %s を作るのに、それを名指す %s", [role.address, other]), msgs)
}

test_violation_undeclared_member_key_policy_typed_rules if {
	other := fixture.doc("aws_kms_key_policy", "module.state_backend_other.module.kms.aws_kms_key_policy.this", "policy", {"Statement": member_of([root, json.patch(via_s3, [{"op": "replace", "path": "/Principal", "value": "*"}])], "111111111111", "security")})
	fixture.has("[PLAN-KMS-01] input/admin-identity.json: module.state_backend_other.module.kms.aws_kms_key_policy.this", p.deny) with data.policy_plan.state_backend.instances as member_instances with input as admin_identity([noop_key_policy, security_key_policy, log_archive_key_policy, other])
}

# 外のアカウントの DescribeKey（kms_key_policy.cross_account_describers）と、workload root（workload_roots）の作成の plan の形。
archive := "module.audit_evidence.module.archive_key.aws_kms_key_policy.this"

own_root := json.patch(root, [{"op": "replace", "path": "/Principal/AWS", "value": "arn:aws:iam::111111111111:root"}])

describer := {
	"Sid": "CrossAccountDescribeKey",
	"Effect": "Allow",
	"Principal": {"AWS": ["arn:aws:iam::222222222222:root"]},
	"Action": "kms:DescribeKey",
	"Resource": "*",
	"Condition": {"StringEquals": {"kms:RequestAlias": "alias/tabp-log-archive-audit"}},
}

config_service := {
	"Sid": "ConfigService",
	"Effect": "Allow",
	"Principal": {"Service": "config.amazonaws.com"},
	"Action": ["kms:Decrypt", "kms:GenerateDataKey"],
	"Resource": "*",
	"Condition": {"StringEquals": {"aws:SourceAccount": ["111111111111", "222222222222"]}},
}

# 鍵と Key Policy を同じ plan で作ると、key_id と鍵の id・key_id・arn が plan で決まらない。
created_key_policy(address, statements) := {
	"address": address,
	"type": "aws_kms_key_policy",
	"change": {"actions": ["create"], "after": {"policy": json.marshal({"Version": "2012-10-17", "Statement": statements})}, "after_unknown": {"key_id": true, "id": true}},
}

created_key(address) := {"address": address, "type": "aws_kms_key", "change": {"actions": ["create"], "after": {}, "after_unknown": {"arn": true, "id": true, "key_id": true}}}

with_archive(statements) := found if {
	found := p.deny with input as fixture.plan([key_policy([root, via_s3]), created_key_policy(archive, statements)])
}

workload_key_policies := [
	"module.ops_notification.module.kms.aws_kms_key_policy.this",
	"module.audit_evidence.module.access_log_key.aws_kms_key_policy.this",
	"module.ops_ledger.module.ledger_key.aws_kms_key_policy.this",
	"module.ops_ledger.module.access_log_key.aws_kms_key_policy.this",
	"module.ops_ledger.module.local_ledger_key[0].aws_kms_key_policy.this",
]

workload_rcs := array.concat(
	[created_key_policy(a, [own_root]) | some a in workload_key_policies],
	[created_key_policy(archive, [own_root, config_service, describer]), created_key("module.audit_evidence.module.archive_key.aws_kms_key.this")],
)

file(path, rcs) := {"path": path, "contents": {"plan_format_version": "1.2", "resource_changes": rcs}}

workload(rcs) := [file("log-archive-workload.json", rcs)]

# with で data.policy_plan の下の object を差し替えると既存の値と合わさるので、宣言を丸ごと組み直す。
workload_roots_decl(d) := object.union(object.remove(data.policy_plan, ["workload_roots"]), {"workload_roots": d})

test_pass_describer_in_declared_key_policy if {
	every s in [
		describer,
		json.patch(describer, [{"op": "replace", "path": "/Principal/AWS", "value": "arn:aws:iam::222222222222:root"}]),
		json.patch(describer, [{"op": "replace", "path": "/Action", "value": ["kms:DescribeKey"]}]),
	] {
		count(with_archive([own_root, s])) == 0
	}
}

# 除いた root を委任に数えないので、委任のアカウントで限るサービスの文（05）は読める。
test_pass_describer_keeps_delegated_account if {
	count(with_archive([own_root, config_service, describer])) == 0
}

test_violation_describer_does_not_widen_service_sources if {
	s := json.patch(config_service, [{"op": "replace", "path": "/Principal/Service", "value": "logs.ap-northeast-1.amazonaws.com"}])
	fixture.has("[PLAN-KMS-05]", with_archive([own_root, s, describer]))
}

test_violation_describer_in_undeclared_key_policy if {
	other := created_key_policy("module.other.aws_kms_key_policy.this", [own_root, describer])
	found := p.deny with input as fixture.plan([key_policy([root, via_s3]), other])
	fixture.has("[PLAN-KMS-13] p.json: module.other.aws_kms_key_policy.this が DescribeKey の文の形", found)
	fixture.has("[PLAN-KMS-02]", found)
}

test_violation_describer_declaration_malformed if {
	every d in ["module.audit_evidence.module.archive_key.aws_kms_key_policy.this", {archive: true}, null] {
		found := with_archive([own_root, describer]) with data.policy_plan.kms_key_policy.cross_account_describers as d
		fixture.has("[PLAN-KMS-13]", found)
		fixture.has("[PLAN-KMS-02]", found)
	}
}

test_violation_describer_shape_altered if {
	every s in [
		json.patch(describer, [{"op": "replace", "path": "/Action", "value": ["kms:DescribeKey", "kms:GetKeyPolicy"]}]),
		json.patch(describer, [{"op": "replace", "path": "/Action", "value": "kms:*"}]),
		json.patch(describer, [{"op": "replace", "path": "/Condition", "value": {"StringLike": {"kms:RequestAlias": "alias/tabp-log-archive-audit"}}}]),
		json.patch(describer, [{"op": "replace", "path": "/Condition", "value": {"StringEquals": {"kms:RequestAlias": "alias/*"}}}]),
		json.patch(describer, [{"op": "replace", "path": "/Condition", "value": {"StringEquals": {"kms:RequestAlias": ["alias/tabp-log-archive-audit"]}}}]),
		json.patch(describer, [{"op": "replace", "path": "/Condition", "value": {"StringEquals": {"kms:RequestAlias": "alias/${aws:PrincipalAccount}"}}}]),
		json.patch(describer, [{"op": "replace", "path": "/Condition", "value": {"StringEquals": {"kms:RequestAlias": "alias/tabp-log-archive-audit", "aws:SourceAccount": "222222222222"}}}]),
		json.patch(describer, [{"op": "add", "path": "/Condition/Bool", "value": {"aws:SecureTransport": "true"}}]),
		json.patch(describer, [{"op": "add", "path": "/NotResource", "value": "arn:aws:kms:ap-northeast-1:222222222222:key/x"}]),
		json.patch(describer, [{"op": "replace", "path": "/Principal/AWS", "value": ["arn:aws:iam::222222222222:root", "arn:aws:iam::222222222222:role/x"]}]),
		json.patch(describer, [{"op": "add", "path": "/Principal/Service", "value": "config.amazonaws.com"}]),
	] {
		fixture.has(sprintf("[PLAN-KMS-13] p.json: %s の文 CrossAccountDescribeKey が", [archive]), with_archive([own_root, s]))
	}
}

# kms:RequestAlias を持たない外のアカウントの文は、委任として数えて 02 が落とす。
test_violation_describer_without_alias_condition if {
	found := with_archive([own_root, without(describer, "/Condition")])
	fixture.has("[PLAN-KMS-02]", found)
	not fixture.has("[PLAN-KMS-03]", found)
}

test_violation_describer_names_own_account_or_other_partition if {
	every a in ["arn:aws:iam::111111111111:root", "arn:aws-cn:iam::222222222222:root"] {
		s := json.patch(describer, [{"op": "replace", "path": "/Principal/AWS", "value": [a]}])
		fixture.has(sprintf("[PLAN-KMS-13] p.json: %s の DescribeKey の文が、委任と同じ partition の外のアカウントの root でない %s", [archive, a]), with_archive([own_root, s]))
	}
}

test_violation_describer_without_delegation if {
	fixture.has(sprintf("[PLAN-KMS-02] p.json: %s のアカウントへの委任の Allow が 0 件です", [archive]), with_archive([describer]))
}

test_pass_workload_root_create_plan if {
	count(p.deny) == 0 with input as workload(workload_rcs)
}

test_violation_workload_root_create_plan_document_unknown if {
	u := json.patch(created_key_policy(archive, []), [{"op": "replace", "path": "/change/after", "value": {}}, {"op": "add", "path": "/change/after_unknown/policy", "value": true}])
	rcs := array.concat([x | some x in workload_rcs; x.address != archive], [u])
	fixture.has(sprintf("[PLAN-KMS-09] log-archive-workload.json: %s の policy が plan で決まらないか", [archive]), p.deny) with input as workload(rcs)
}

# 宣言の鍵の名前や組の address が CI の plan のファイルとずれると、ここが落ちる。
ops_notification_roots := {sprintf("%s-workload", [e]) | some e in ["dev", "stg", "prd"]}

declared_key_policies(r) := [x.policy | some x in data.policy_plan.workload_roots[r].resource_policies; endswith(x.policy, ".aws_kms_key_policy.this")]

test_pass_every_ops_notification_root_create_plan if {
	every r in ops_notification_roots {
		count(declared_key_policies(r)) == 2
		count(p.deny) == 0 with input as [file(sprintf("%s.json", [r]), [created_key_policy(a, [own_root]) | some a in declared_key_policies(r)])]
	}
}

test_violation_every_ops_notification_root_key_policy_absent if {
	every r in ops_notification_roots {
		count(declared_key_policies(r)) == 2
		every a in declared_key_policies(r) {
			rcs := [created_key_policy(x, [own_root]) | some x in declared_key_policies(r); x != a]
			found := p.deny with input as [file(sprintf("%s.json", [r]), rcs)]
			found == {sprintf("[PLAN-KMS-00] %s: 宣言した Key Policy %s が入力にありません", [r, a])}
		}
	}
}

test_violation_workload_root_key_policy_absent if {
	every a in array.concat(workload_key_policies, [archive]) {
		rcs := [x | some x in workload_rcs; x.address != a]
		found := p.deny with input as workload(rcs)
		found == {sprintf("[PLAN-KMS-00] log-archive-workload: 宣言した Key Policy %s が入力にありません", [a])}
	}
}

test_violation_workload_root_key_policy_forgotten if {
	f := json.patch(created_key_policy(archive, [own_root]), [{"op": "replace", "path": "/change/actions", "value": ["forget"]}])
	rcs := array.concat([x | some x in workload_rcs; x.address != archive], [f])
	fixture.has(sprintf("[PLAN-KMS-00] log-archive-workload: 宣言した Key Policy %s が入力にありません", [archive]), p.deny) with input as workload(rcs)
}

# 宣言の名前と CI のファイルの名前がずれれば、宣言の無い root として state の鍵の Key Policy を求める。
test_violation_workload_root_name_mismatch if {
	every path in ["log-archive-identity.json", "tmp/log-archive-workload.json.bak", "p.json"] {
		fixture.has("[PLAN-KMS-00] 宣言した state の鍵の Key Policy", p.deny) with input as [file(path, workload_rcs)]
	}
}

test_pass_workload_root_name_in_a_directory if {
	count(p.deny) == 0 with input as [file("tmp/ci/policy/log-archive-workload.json", workload_rcs)]
}

# workload root と宣言の無い root を合わせた入力は、宣言の無い root の側で state の鍵を求める。
test_violation_workload_root_with_other_root if {
	found := p.deny with input as [file("log-archive-workload.json", workload_rcs), file("admin-identity.json", [])]
	fixture.has("[PLAN-KMS-00] 宣言した state の鍵の Key Policy", found)
}

test_violation_workload_root_without_key_pairs if {
	d := {"log-archive-workload": {"resource_policies": [{"target": "module.a.aws_s3_bucket.this", "policy": "module.a.aws_s3_bucket_policy.this"}]}}
	found := p.deny with input as workload(workload_rcs) with data.policy_plan as workload_roots_decl(d)
	fixture.has("[PLAN-KMS-00] log-archive-workload: 宣言 workload_roots[\"log-archive-workload\"] に Key Policy の組が無く", found)
}

test_violation_workload_roots_malformed if {
	every d in [
		[],
		{"log-archive-workload": []},
		{"log-archive-workload": {"resource_policies": []}},
		{"log-archive-workload": {"resource_policies": [{"target": "module.a.aws_kms_key.this"}]}},
		{"log-archive-workload": {"resource_policies": [{"target": "module.a.aws_s3_bucket.this", "policy": "module.a.aws_kms_key_policy.this"}]}},
		{"log-archive-workload": {"resource_policies": [{"target": "module.a.aws_kms_key.this", "policy": "module.a.aws_iam_policy.this"}]}},
		{"log-archive-workload": {"resource_policies": [{"target": "module.a.aws_kms_key.this", "policy": "module.a.aws_kms_key_policy.this", "extra": 1}]}},
		{"log-archive-workload": {"resource_policies": [{"target": "module.a.aws_kms_key.this", "policy": "module.a.aws_kms_key_policy.this"}], "extra": 1}},
		{"log-archive-workload": {"resource_policies": [
			{"target": "module.a.aws_kms_key.this", "policy": "module.a.aws_kms_key_policy.this"},
			{"target": "module.b.aws_kms_key.this", "policy": "module.a.aws_kms_key_policy.this"},
		]}},
		{"state-backend": {"resource_policies": [{"target": "module.a.aws_kms_key.this", "policy": "module.a.aws_kms_key_policy.this"}]}},
	] {
		found := p.deny with input as workload(workload_rcs) with data.policy_plan as workload_roots_decl(d)
		fixture.has("[PLAN-KMS-00] data.policy_plan.workload_roots", found)
	}
}

test_violation_workload_roots_empty if {
	fixture.has("[PLAN-KMS-00] data.policy_plan.workload_roots が空の object です", p.deny) with input as workload(workload_rcs) with data.policy_plan as workload_roots_decl({})
}

replication_role := "arn:aws:iam::123456789012:role/tabp-log-archive-audit-cfg-replication"

replication_read := {
	"Sid": "RolesViaS3ReplicationRead0",
	"Effect": "Allow",
	"Principal": {"AWS": [replication_role]},
	"Action": "kms:Decrypt",
	"Resource": "*",
	"Condition": object.union(via_s3_service, {"StringLike": {"kms:EncryptionContext:aws:s3:arn": ["arn:aws:s3:::tabp-log-archive-audit-cfg-123456789012-ap-northeast-1-an/AWSLogs/*"]}}),
}

replication_write := {
	"Sid": "RolesViaS3ReplicationWrite0",
	"Effect": "Allow",
	"Principal": {"AWS": [replication_role]},
	"Action": ["kms:Encrypt", "kms:GenerateDataKey"],
	"Resource": "*",
	"Condition": object.union(via_s3_service, {"StringLike": {"kms:EncryptionContext:aws:s3:arn": ["arn:aws:s3:::tabp-log-archive-audit-123456789012-ap-northeast-1-an/AWSLogs/222222222222/Config/*"]}}),
}

test_pass_replication_role if {
	ids([root, replication_read, replication_write]) == set()
}

# 復号だけの文の接頭辞は、同じ role に S3 経由の暗号化を許す文があるときだけ受ける。
test_violation_replication_read_prefix_without_writer if {
	ids([root, replication_read]) == {"[PLAN-KMS-12]"}
}

test_violation_replication_read_prefix_with_writer_for_other_role if {
	other := json.patch(replication_write, [{"op": "replace", "path": "/Principal/AWS", "value": ["arn:aws:iam::123456789012:role/other"]}])
	ids([root, replication_read, other]) == {"[PLAN-KMS-12]"}
}

test_violation_encrypt_without_object_limit if {
	ids([root, without(replication_write, "/Condition/StringLike")]) == {"[PLAN-KMS-12]"}
}

# アカウントへ管理を委任せず、管理と読み取りを role に名指す Key Policy（kms_key_policy.named_administrators）。
# internal/ec2-report/tests/encryption.tftest.hcl の期待値と同じ形の文。
named := "module.organization_baseline.module.ec2_report.aws_kms_key_policy.this"

named_admin := json.patch(root, [
	{"op": "replace", "path": "/Sid", "value": "ApplyIdentityKeyAdministration"},
	{"op": "replace", "path": "/Principal/AWS", "value": ["arn:aws:iam::111111111111:role/tabp-admin-ci-apply-identity"]},
	{"op": "remove", "path": "/Action/16"},
])

named_deleter := json.patch(root, [
	{"op": "replace", "path": "/Sid", "value": "BreakGlassKeyAdministration"},
	{"op": "replace", "path": "/Principal/AWS", "value": ["arn:aws:iam::111111111111:role/break-glass/tabp-break-glass"]},
])

named_read := {
	"Sid": "PlanRoleRead",
	"Effect": "Allow",
	"Principal": {"AWS": ["arn:aws:iam::111111111111:role/tabp-admin-ci-plan"]},
	"Action": ["kms:DescribeKey", "kms:GetKeyPolicy", "kms:GetKeyRotationStatus", "kms:ListResourceTags"],
	"Resource": "*",
}

named_crypto := {
	"Sid": "ReportRoleViaS3",
	"Effect": "Allow",
	"Principal": {"AWS": ["arn:aws:iam::111111111111:role/ec2-report/tabp-ec2-report"]},
	"Action": ["kms:Decrypt", "kms:GenerateDataKey"],
	"Resource": "*",
	"Condition": object.union(via_s3_service, {"StringLike": {"kms:EncryptionContext:aws:s3:arn": ["arn:aws:s3:::tabp-ec2-report-111111111111-ap-northeast-1-an/*"]}}),
}

with_named(address, statements) := found if {
	found := p.deny with input as fixture.plan([key_policy([root, via_s3]), created_key_policy(address, statements)])
}

named_ids(statements) := {substring(m, 0, 13) | some m in with_named(named, statements)}

good_named := [named_admin, named_deleter, named_read, named_crypto]

# good_named の i 番目を patch した文の並び。
patched(i, ops) := [s | some j, x in good_named; s := patched_at(j, i, x, ops)]

patched_at(j, i, x, ops) := json.patch(x, ops) if j == i

patched_at(j, i, x, _) := x if j != i

test_pass_named_administrators if {
	count(with_named(named, good_named)) == 0
}

test_violation_named_policy_delegates_to_account if {
	fixture.has(sprintf("[PLAN-KMS-02] p.json: %s は kms_key_policy.named_administrators に宣言した Key Policy ですが、アカウントへの委任の Allow を 1 件持ちます", [named]), with_named(named, array.concat([own_root], good_named)))
}

test_violation_named_admin_statements_absent if {
	named_ids([named_crypto]) == {"[PLAN-KMS-02]", "[PLAN-KMS-12]"}
}

test_violation_named_admins_denied if {
	denied := [json.patch(x, [{"op": "replace", "path": "/Effect", "value": "Deny"}]) | some x in [named_admin, named_deleter, named_read]]
	named_ids(array.concat(denied, [named_crypto])) == {"[PLAN-KMS-02]", "[PLAN-KMS-12]"}
}

test_violation_named_read_role_in_other_account if {
	s := patched(2, [{"op": "replace", "path": "/Principal/AWS", "value": ["arn:aws:iam::222222222222:role/tabp-admin-ci-plan"]}])
	fixture.has(sprintf("[PLAN-KMS-02] p.json: %s の名指しの管理の文の role から、1つのアカウントと partition が決まりません", [named]), with_named(named, s))
}

test_violation_named_admin_role_in_other_account if {
	s := patched(0, [{"op": "replace", "path": "/Principal/AWS", "value": ["arn:aws:iam::222222222222:role/tabp-admin-ci-apply-identity"]}])
	named_ids(s) == {"[PLAN-KMS-02]", "[PLAN-KMS-12]"}
}

test_violation_named_admin_role_in_other_partition if {
	s := patched(0, [{"op": "replace", "path": "/Principal/AWS", "value": ["arn:aws-us-gov:iam::111111111111:role/tabp-admin-ci-apply-identity"]}])
	named_ids(s) == {"[PLAN-KMS-02]", "[PLAN-KMS-12]"}
}

test_violation_named_admin_with_crypto_action if {
	named_ids(patched(0, [{"op": "add", "path": "/Action/-", "value": "kms:Decrypt"}])) == {"[PLAN-KMS-04]"}
}

test_violation_named_admin_with_wildcard_action if {
	named_ids(patched(1, [{"op": "add", "path": "/Action/-", "value": "kms:*"}])) == {"[PLAN-KMS-04]"}
}

test_violation_named_admin_with_empty_action if {
	named_ids(patched(0, [{"op": "replace", "path": "/Action", "value": []}])) == {"[PLAN-KMS-04]"}
}

test_violation_named_admin_with_not_action if {
	named_ids(patched(0, [{"op": "add", "path": "/NotAction", "value": ["kms:Decrypt"]}])) == {"[PLAN-KMS-04]"}
}

test_violation_named_admin_with_not_resource if {
	named_ids(patched(0, [{"op": "add", "path": "/NotResource", "value": "x"}])) == {"[PLAN-KMS-04]"}
}

test_violation_named_admin_with_not_principal if {
	named_ids(patched(0, [{"op": "add", "path": "/NotPrincipal", "value": {"AWS": "arn:aws:iam::111111111111:role/x"}}])) == {"[PLAN-KMS-04]", "[PLAN-KMS-07]"}
}

test_violation_named_admin_with_wildcard_principal if {
	named_ids(patched(0, [{"op": "replace", "path": "/Principal/AWS", "value": ["arn:aws:iam::111111111111:role/*"]}])) == {"[PLAN-KMS-04]"}
}

# 段4 の実行者（path の無い IAM user）は名指しの管理の文に入れる（organization-baseline/ADR-0102 決定3）。
test_pass_named_admin_with_bootstrap_user if {
	bootstrap := json.patch(named_deleter, [{"op": "replace", "path": "/Sid", "value": "BootstrapExecutorKeyAdministration"}, {"op": "replace", "path": "/Principal/AWS", "value": ["arn:aws:iam::111111111111:user/tabp-bootstrap"]}])
	count(with_named(named, array.concat(good_named, [bootstrap]))) == 0
}

# 宣言した Sid の外の文の IAM user は、名指しの管理の文に入れない。
test_violation_named_admin_with_user_principal_outside_declared_sid if {
	named_ids(patched(0, [{"op": "replace", "path": "/Principal/AWS", "value": ["arn:aws:iam::111111111111:user/tabp-bootstrap"]}])) == {"[PLAN-KMS-04]"}
}

test_violation_named_bootstrap_user_name_shapes if {
	every u in ["arn:aws:iam::111111111111:user/", "arn:aws:iam::111111111111:user/a b", "arn:aws:iam::111111111111:user/a*"] {
		bootstrap := json.patch(named_deleter, [{"op": "replace", "path": "/Sid", "value": "BootstrapExecutorKeyAdministration"}, {"op": "replace", "path": "/Principal/AWS", "value": [u]}])
		ids := {substring(m, 0, 13) | some m in with_named(named, array.concat(good_named, [bootstrap]))}
		ids == {"[PLAN-KMS-04]"}
	}
}

test_violation_named_admin_with_user_principal_with_path if {
	bootstrap := json.patch(named_deleter, [{"op": "replace", "path": "/Sid", "value": "BootstrapExecutorKeyAdministration"}, {"op": "replace", "path": "/Principal/AWS", "value": ["arn:aws:iam::111111111111:user/bootstrap/x"]}])
	ids := {substring(m, 0, 13) | some m in with_named(named, array.concat(good_named, [bootstrap]))}
	ids == {"[PLAN-KMS-04]"}
}

test_violation_named_admin_with_root_principal if {
	named_ids(patched(1, [{"op": "replace", "path": "/Principal/AWS", "value": ["arn:aws:iam::111111111111:root"]}])) == {"[PLAN-KMS-02]", "[PLAN-KMS-12]"}
}

test_violation_named_admin_with_condition if {
	named_ids(patched(0, [{"op": "add", "path": "/Condition", "value": {"StringEquals": {"aws:PrincipalTag/x": "y"}}}])) == {"[PLAN-KMS-04]"}
}

test_violation_named_read_with_condition if {
	named_ids(patched(2, [{"op": "add", "path": "/Condition", "value": {"StringEquals": {"aws:PrincipalTag/x": "y"}}}])) == {"[PLAN-KMS-04]"}
}

test_violation_named_crypto_outside_account if {
	named_ids(patched(3, [{"op": "replace", "path": "/Condition/StringLike/kms:EncryptionContext:aws:s3:arn", "value": ["arn:aws:s3:::tabp-ec2-report-222222222222-ap-northeast-1-an/*"]}])) == {"[PLAN-KMS-12]"}
}

test_violation_undeclared_policy_names_administrators if {
	found := with_named("module.other.aws_kms_key_policy.this", good_named)
	fixture.has("[PLAN-KMS-02] p.json: module.other.aws_kms_key_policy.this のアカウントへの委任の Allow が 0 件です", found)
	fixture.has("[PLAN-KMS-04]", found)
}

test_violation_named_declaration_malformed if {
	every d in [named, {named: true}, null, []] {
		found := with_named(named, good_named) with data.policy_plan.kms_key_policy.named_administrators as d
		fixture.has("[PLAN-KMS-02]", found)
	}
}

# 名指しの Key Policy も、名指した role の作り直しで書き直す（PLAN-KMS-10）。
named_noop := unchanged(created_key_policy(named, good_named))

test_violation_named_key_policy_role_replaced_unchanged if {
	role := {"address": "module.organization_baseline.module.ec2_report.aws_iam_role.this", "type": "aws_iam_role", "change": {"actions": ["delete", "create"], "after": {"name": "tabp-ec2-report", "path": "/ec2-report/"}, "after_unknown": {}}}
	msgs := p.deny with input as fixture.plan([key_policy([root, via_s3]), named_noop, role])
	msgs == {sprintf("[PLAN-KMS-10] p.json: role %s を作るのに、それを名指す %s を書き直しません。KMS は作る前の role を名指し続けます", [role.address, named])}
}

test_pass_named_key_policy_unnamed_role_replaced if {
	role := {"address": "module.x.aws_iam_role.this", "type": "aws_iam_role", "change": {"actions": ["delete", "create"], "after": {"name": "other", "path": "/"}, "after_unknown": {}}}
	count(p.deny) == 0 with input as fixture.plan([key_policy([root, via_s3]), named_noop, role])
}

# 宣言した名指しの Key Policy と同じ文書を、宣言の外の address に置いても、委任の無い Key Policy として落とす（PLAN-KMS-02）。
test_violation_named_body_at_undeclared_address if {
	found := p.deny with input as fixture.plan([key_policy([root, via_s3]), created_key_policy(named, good_named), created_key_policy("module.other.aws_kms_key_policy.this", good_named)])
	fixture.has("[PLAN-KMS-02] p.json: module.other.aws_kms_key_policy.this のアカウントへの委任の Allow が 0 件です", found)
}

test_violation_named_admin_with_non_string_action if {
	named_ids(patched(0, [{"op": "replace", "path": "/Action", "value": [123]}])) == {"[PLAN-KMS-04]"}
}

# 名指しの IAM user の Sid の宣言が無いか形が違えば、宣言の Sid の文の user も受けない。
test_violation_named_user_sid_declaration_malformed if {
	bootstrap := json.patch(named_deleter, [{"op": "replace", "path": "/Sid", "value": "BootstrapExecutorKeyAdministration"}, {"op": "replace", "path": "/Principal/AWS", "value": ["arn:aws:iam::111111111111:user/tabp-bootstrap"]}])
	every patch in [
		[{"op": "remove", "path": "/kms_key_policy/named_user_statement_sids"}],
		[{"op": "replace", "path": "/kms_key_policy/named_user_statement_sids", "value": []}],
		[{"op": "replace", "path": "/kms_key_policy/named_user_statement_sids", "value": "BootstrapExecutorKeyAdministration"}],
		[{"op": "replace", "path": "/kms_key_policy/named_user_statement_sids", "value": {"sid": "BootstrapExecutorKeyAdministration"}}],
		[{"op": "replace", "path": "/kms_key_policy/named_user_statement_sids", "value": 1}],
		[{"op": "replace", "path": "/kms_key_policy/named_user_statement_sids", "value": null}],
	] {
		found := {substring(m, 0, 13) | some m in p.deny with input as fixture.plan([key_policy([root, via_s3]), created_key_policy(named, array.concat(good_named, [bootstrap]))]) with data.policy_plan as json.patch(data.policy_plan, patch)}
		found == {"[PLAN-KMS-04]"}
	}
}

# modules/kms/tests/policy.tftest.hcl の permission_set_reader の期待値と同じ文（state-backend/ADR-0201 決定10）。
reader := {
	"Sid": "PermissionSetsViaS3Read0",
	"Effect": "Allow",
	"Principal": {"AWS": "*"},
	"Action": "kms:Decrypt",
	"Resource": "*",
	"Condition": {
		"StringEquals": {"kms:CallerAccount": "123456789012", "kms:ViaService": "s3.ap-northeast-1.amazonaws.com"},
		"ArnLike": {"aws:PrincipalArn": "arn:aws:iam::123456789012:role/aws-reserved/sso.amazonaws.com/ap-northeast-1/AWSReservedSSO_tabp-terraform-plan_*"},
		"StringLike": {"kms:EncryptionContext:aws:s3:arn": [
			"arn:aws:s3:::tabp-admin-tfapply-123456789012-ap-northeast-1-an/*",
			"arn:aws:s3:::tabp-admin-tfplan-123456789012-ap-northeast-1-an/*",
		]},
	},
}

output_declared := "module.state_backend.module.output_kms.aws_kms_key_policy.this"

output_policy(statements) := fixture.doc("aws_kms_key_policy", output_declared, "policy", {"Version": "2012-10-17", "Statement": statements})

with_output(statements) := fixture.plan([key_policy([root, via_s3]), output_policy(statements)])

reader_patched(ops) := json.patch(reader, ops)

test_pass_output_key_reader if {
	count(p.deny) == 0 with input as with_output([root, via_s3, reader])
}

test_pass_output_key_reader_us_east_1 if {
	r := reader_patched([{"op": "replace", "path": "/Condition/ArnLike/aws:PrincipalArn", "value": "arn:aws:iam::123456789012:role/aws-reserved/sso.amazonaws.com/AWSReservedSSO_tabp-terraform-plan_*"}])
	count(p.deny) == 0 with input as with_output([root, via_s3, r])
}

test_violation_output_key_without_reader if {
	fixture.has(sprintf("[PLAN-KMS-15] p.json: %s が permission set の読み手の文を 0 件持ちます", [output_declared]), p.deny) with input as with_output([root, via_s3])
}

test_violation_output_key_two_readers if {
	second := reader_patched([{"op": "replace", "path": "/Sid", "value": "PermissionSetsViaS3Read1"}])
	fixture.has(sprintf("[PLAN-KMS-15] p.json: %s が permission set の読み手の文を 2 件持ちます", [output_declared]), p.deny) with input as with_output([root, via_s3, reader, second])
}

# 宣言の名前の . は regex の任意の1文字でなく、その文字として比べる。
dotted_reader(name) := reader_patched([{"op": "replace", "path": "/Condition/ArnLike/aws:PrincipalArn", "value": sprintf("arn:aws:iam::123456789012:role/aws-reserved/sso.amazonaws.com/ap-northeast-1/AWSReservedSSO_%s_*", [name])}])

test_pass_reader_name_with_dot if {
	r := dotted_reader("tabp.plan")
	count(p.deny) == 0 with data.policy_plan.state_backend.output_reader_permission_set as "tabp.plan" with input as fixture.plan([bare_key_policy([root, via_s3, via_s3_read, r]), output_policy([root, via_s3, r])])
}

test_violation_reader_name_dot_is_literal if {
	msgs := p.deny with data.policy_plan.state_backend.output_reader_permission_set as "tabp.plan" with input as fixture.plan([bare_key_policy([root, via_s3, via_s3_read, dotted_reader("tabp.plan")]), output_policy([root, via_s3, dotted_reader("tabpXplan")])])
	fixture.has(sprintf("[PLAN-KMS-01] p.json: %s が", [output_declared]), msgs)
	not fixture.has(sprintf("[PLAN-KMS-01] p.json: %s が", [declared]), msgs)
}

test_violation_output_reader_undeclared if {
	fixture.has("[PLAN-KMS-15] 宣言 state_backend.output_reader_permission_set", p.deny) with data.policy_plan.state_backend.output_reader_permission_set as "tabp-*" with input as with_output([root, via_s3, reader])
}

test_violation_output_key_policy_undeclared if {
	fixture.has("[PLAN-KMS-15] 宣言 state_backend.output_key_policy", p.deny) with data.policy_plan.state_backend.output_key_policy as null with input as with_output([root, via_s3, reader])
}

# 宣言した出力の鍵の外の Key Policy の読み手の形の文は、01 の例外に入らない。
state_bucket_objects := [
	"arn:aws:s3:::tabp-admin-tfstate-123456789012-ap-northeast-1-an/*",
	"arn:aws:s3:::tabp-admin-tfstate-123456789012-ap-northeast-1-an/identity/terraform.tfstate",
	"arn:aws:s3:::tabp-admin-tfstate-123456789012-ap-northeast-1-an/workload/terraform.tfstate.tflock",
]

# 負例と同じ fixture（読み手の Bucket の接頭辞の出どころ via_s3_read を含む）で、正しい読み手は通る。
reader_on(r) := fixture.plan([bare_key_policy([root, via_s3, via_s3_read, r])])

reader_objects(objects) := reader_patched([{"op": "replace", "path": "/Condition/StringLike/kms:EncryptionContext:aws:s3:arn", "value": objects}])

test_pass_state_key_reader if {
	count(p.deny) == 0 with input as reader_on(reader)
}

test_violation_state_key_reader_on_state_bucket if {
	every objects in [
		["arn:aws:s3:::tabp-admin-tfapply-123456789012-ap-northeast-1-an/*", state_bucket_objects[0]],
		["arn:aws:s3:::tabp-admin-tfplan-123456789012-ap-northeast-1-an/*", state_bucket_objects[1]],
		["arn:aws:s3:::tabp-admin-tfplan-123456789012-ap-northeast-1-an/*", state_bucket_objects[2]],
		array.concat(reader.Condition.StringLike["kms:EncryptionContext:aws:s3:arn"], [state_bucket_objects[0]]),
		["arn:aws:s3:::tabp-admin-*-123456789012-ap-northeast-1-an/*"],
		["arn:aws:s3:::tabp-admin-tfplan-123456789012-ap-northeast-1-an/*"],
		["arn:aws:s3:::tabp-admin-tfapply-123456789012-ap-northeast-1-an/*", "arn:aws:s3:::tabp-dev-tfplan-123456789012-ap-northeast-1-an/*"],
		["arn:aws:s3:::tabp-admin-tfplan-123456789012-ap-northeast-1-an/*", "arn:aws:s3:::tabp-admin-tfplan-123456789012-ap-northeast-1-an/*"],
		["arn:aws:s3:::tabp-admin-tfapply-123456789012-ap-northeast-1-an/apply/*", "arn:aws:s3:::tabp-admin-tfplan-123456789012-ap-northeast-1-an/*"],
		["arn:aws:s3:::tabp-svc-admin-tfapply-123456789012-ap-northeast-1-an/*", "arn:aws:s3:::tabp-svc-admin-tfplan-123456789012-ap-northeast-1-an/*"],
		["arn:aws:s3:::tabp-dev-tfapply-123456789012-ap-northeast-1-an/*", "arn:aws:s3:::tabp-dev-tfplan-123456789012-ap-northeast-1-an/*"],
	] {
		msgs := p.deny with input as reader_on(reader_objects(objects))
		fixture.has(sprintf("[PLAN-KMS-01] p.json: %s が Principal \"*\" に許可しています", [declared]), msgs)
		fixture.has(sprintf("[PLAN-KMS-15] p.json: %s が permission set の読み手の文を 0 件持ちます", [declared]), msgs)
	}
}

# 読み手の ViaService と2つの ARN のリージョンを揃えて、state Bucket と別のリージョンにしても通らない。
test_violation_state_key_reader_in_other_region if {
	r := json.unmarshal(replace(json.marshal(reader), "ap-northeast-1", "us-west-2"))
	msgs := p.deny with input as reader_on(r)
	fixture.has(sprintf("[PLAN-KMS-01] p.json: %s が Principal \"*\" に許可しています", [declared]), msgs)
}

test_violation_output_key_reader_on_state_bucket if {
	r := reader_objects(["arn:aws:s3:::tabp-admin-tfapply-123456789012-ap-northeast-1-an/*", state_bucket_objects[0]])
	fixture.has(sprintf("[PLAN-KMS-01] p.json: %s が Principal \"*\" に許可しています", [output_declared]), p.deny) with input as with_output([root, via_s3, r])
}

test_violation_state_key_without_reader if {
	fixture.has(sprintf("[PLAN-KMS-15] p.json: %s が permission set の読み手の文を 0 件持ちます", [declared]), p.deny) with input as fixture.plan([bare_key_policy([root, via_s3])])
}

test_violation_state_key_two_readers if {
	second := reader_patched([{"op": "replace", "path": "/Sid", "value": "PermissionSetsViaS3Read1"}])
	fixture.has(sprintf("[PLAN-KMS-15] p.json: %s が permission set の読み手の文を 2 件持ちます", [declared]), p.deny) with input as fixture.plan([key_policy([root, via_s3, second])])
}

reader_variants := {
	"kms:CallerAccount が無い": [{"op": "remove", "path": "/Condition/StringEquals/kms:CallerAccount"}],
	"kms:CallerAccount が別のアカウント": [{"op": "replace", "path": "/Condition/StringEquals/kms:CallerAccount", "value": "210987654321"}],
	"kms:ViaService が無い": [{"op": "remove", "path": "/Condition/StringEquals/kms:ViaService"}],
	"kms:GenerateDataKey も許す": [{"op": "replace", "path": "/Action", "value": ["kms:Decrypt", "kms:GenerateDataKey"]}],
	"Principal が配列の *": [{"op": "replace", "path": "/Principal", "value": {"AWS": ["*"]}}],
	"宣言の外の permission set": [{"op": "replace", "path": "/Condition/ArnLike/aws:PrincipalArn", "value": "arn:aws:iam::123456789012:role/aws-reserved/sso.amazonaws.com/ap-northeast-1/AWSReservedSSO_tabp-organization-admin_*"}],
	"名前の前に wildcard": [{"op": "replace", "path": "/Condition/ArnLike/aws:PrincipalArn", "value": "arn:aws:iam::123456789012:role/aws-reserved/sso.amazonaws.com/*/AWSReservedSSO_tabp-terraform-plan_*"}],
	"別のアカウントの role": [{"op": "replace", "path": "/Condition/ArnLike/aws:PrincipalArn", "value": "arn:aws:iam::210987654321:role/aws-reserved/sso.amazonaws.com/ap-northeast-1/AWSReservedSSO_tabp-terraform-plan_*"}],
	"aws-reserved の外の path": [{"op": "replace", "path": "/Condition/ArnLike/aws:PrincipalArn", "value": "arn:aws:iam::123456789012:role/AWSReservedSSO_tabp-terraform-plan_*"}],
	"ArnLike が無い": [{"op": "remove", "path": "/Condition/ArnLike"}],
	"別のアカウントの Bucket": [{"op": "replace", "path": "/Condition/StringLike/kms:EncryptionContext:aws:s3:arn", "value": ["arn:aws:s3:::tabp-admin-tfplan-210987654321-ap-northeast-1-an/*"]}],
	"Bucket の全体でなく接頭辞": [{"op": "replace", "path": "/Condition/StringLike/kms:EncryptionContext:aws:s3:arn", "value": ["arn:aws:s3:::tabp-admin-tfplan-123456789012-ap-northeast-1-an/pr/*"]}],
	"条件の演算子が増える": [{"op": "add", "path": "/Condition/Bool", "value": {"aws:SecureTransport": "true"}}],
	"NotResource を持つ": [{"op": "add", "path": "/NotResource", "value": "arn:aws:kms:*"}],
	"kms:ViaService が別のサービス": [{"op": "replace", "path": "/Condition/StringEquals/kms:ViaService", "value": "ec2.ap-northeast-1.amazonaws.com"}],
	"kms:ViaService の region が Bucket と違う": [{"op": "replace", "path": "/Condition/StringEquals/kms:ViaService", "value": "s3.us-east-1.amazonaws.com"}],
	"Resource が * でない": [{"op": "replace", "path": "/Resource", "value": "arn:aws:kms:ap-northeast-1:123456789012:key/x"}],
	"Principal が文字列の *": [{"op": "replace", "path": "/Principal", "value": "*"}],
	"StringEquals に余分なキー": [{"op": "add", "path": "/Condition/StringEquals/aws:PrincipalAccount", "value": "123456789012"}],
	"ArnLike に余分なキー": [{"op": "add", "path": "/Condition/ArnLike/aws:SourceArn", "value": "arn:aws:s3:::x"}],
	"StringLike が空": [{"op": "replace", "path": "/Condition/StringLike/kms:EncryptionContext:aws:s3:arn", "value": []}],
	"object の1つが別のアカウントの Bucket": [{"op": "replace", "path": "/Condition/StringLike/kms:EncryptionContext:aws:s3:arn/1", "value": "arn:aws:s3:::tabp-admin-tfplan-210987654321-ap-northeast-1-an/*"}],
	"Action が kms:*": [{"op": "replace", "path": "/Action", "value": "kms:*"}],
	"NotAction を持つ": [{"op": "add", "path": "/NotAction", "value": "kms:Encrypt"}],
	"演算子が IfExists": [{"op": "remove", "path": "/Condition/StringEquals"}, {"op": "add", "path": "/Condition/StringEqualsIfExists", "value": {"kms:CallerAccount": "123456789012", "kms:ViaService": "s3.ap-northeast-1.amazonaws.com"}}],
	"partition が違う role": [{"op": "replace", "path": "/Condition/ArnLike/aws:PrincipalArn", "value": "arn:aws-cn:iam::123456789012:role/aws-reserved/sso.amazonaws.com/ap-northeast-1/AWSReservedSSO_tabp-terraform-plan_*"}],
}

test_violation_reader_variants if {
	every _, ops in reader_variants {
		fixture.has("[PLAN-KMS-01]", p.deny) with input as with_output([root, via_s3, reader_patched(ops)])
	}
}

# 出力の鍵の Key Policy も CI の role を名指すので、同じ名前の role の作り直しで書き直しを求める。
test_violation_named_role_replaced_output_key_policy_unchanged if {
	updated := json.patch(key_policy([root, via_s3, logs]), [{"op": "replace", "path": "/change/actions", "value": ["update"]}])
	msgs := p.deny with input as fixture.plan([updated, unchanged(output_policy([root, via_s3, reader])), role_change("tabp-admin-ci-plan", ["delete", "create"])])
	msgs == {sprintf("[PLAN-KMS-10] p.json: role module.x.aws_iam_role.this[%q] を作るのに、それを名指す %s を書き直しません。KMS は作る前の role を名指し続けます", ["tabp-admin-ci-plan", output_declared])}
}

test_pass_named_role_replaced_both_key_policies_rewritten if {
	updated := json.patch(key_policy([root, via_s3, logs]), [{"op": "replace", "path": "/change/actions", "value": ["update"]}])
	output_updated := json.patch(output_policy([root, via_s3, reader]), [{"op": "replace", "path": "/change/actions", "value": ["update"]}])
	count(p.deny) == 0 with input as fixture.plan([updated, output_updated, role_change("tabp-admin-ci-plan", ["delete", "create"])])
}

test_violation_created_role_name_unknown_output_key_policy if {
	updated := json.patch(key_policy([root, via_s3, logs]), [{"op": "replace", "path": "/change/actions", "value": ["update"]}])
	unknown := {"address": "module.x.aws_iam_role.this[\"x\"]", "type": "aws_iam_role", "change": {"actions": ["create"], "after": {}, "after_unknown": {"name": true}}}
	fixture.has(sprintf("[PLAN-KMS-10] p.json: 作る role module.x.aws_iam_role.this[\"x\"] の名前が plan で決まらないので、%s が名指すかを確かめられません", [output_declared]), p.deny) with input as fixture.plan([updated, unchanged(output_policy([root, via_s3, reader])), unknown])
}

# メンバーの instance の出力の鍵の Key Policy も、読み手の文をちょうど1つ持つ。
security_output_key_policy_address := "module.state_backend_security.module.output_kms.aws_kms_key_policy.this"

security_output_key_policy(statements) := fixture.doc("aws_kms_key_policy", security_output_key_policy_address, "policy", {"Version": "2012-10-17", "Statement": member_of(statements, "111111111111", "security")})

member_output_input(statements) := admin_identity([noop_key_policy, security_key_policy, log_archive_key_policy, output_policy([root, via_s3, reader]), security_output_key_policy(statements)])

test_pass_member_output_key_reader if {
	count(p.deny) == 0 with data.policy_plan.state_backend.instances as member_instances with input as member_output_input([root, via_s3, reader])
}

test_violation_member_output_key_without_reader if {
	msgs := p.deny with data.policy_plan.state_backend.instances as member_instances with input as member_output_input([root, via_s3])
	msgs == {sprintf("[PLAN-KMS-15] input/admin-identity.json: %s が permission set の読み手の文を 0 件持ちます（1件を期待）", [security_output_key_policy_address])}
}

# modules/kms/tests/policy.tftest.hcl の permission_set_sqs_reader の期待値と同じ文。
sqs_reader := {
	"Sid": "PermissionSetsViaSqsRead0",
	"Effect": "Allow",
	"Principal": {"AWS": "*"},
	"Action": "kms:Decrypt",
	"Resource": "*",
	"Condition": {
		"StringEquals": {"kms:CallerAccount": "123456789012", "kms:ViaService": "sqs.ap-northeast-1.amazonaws.com"},
		"ArnLike": {"aws:PrincipalArn": "arn:aws:iam::123456789012:role/aws-reserved/sso.amazonaws.com/ap-northeast-1/AWSReservedSSO_tabp-terraform-plan_*"},
	},
}

sqs_sender := {
	"Sid": "SqsSenderEvents",
	"Effect": "Allow",
	"Principal": {"Service": "events.amazonaws.com"},
	"Action": ["kms:Decrypt", "kms:GenerateDataKey"],
	"Resource": "*",
	"Condition": {"StringEquals": {"aws:SourceAccount": "123456789012"}},
}

dlq_declared := "module.security_tooling.module.notification_key.aws_kms_key_policy.this"

dlq_policy(address, statements) := fixture.doc("aws_kms_key_policy", address, "policy", {"Version": "2012-10-17", "Statement": statements})

with_dlq(address, statements) := fixture.plan([key_policy([root, via_s3]), output_policy([root, via_s3, reader]), dlq_policy(address, statements)])

# fixture.plan の入力の root の名前は p。
dlq_declaration := {"dlq_key_policy": dlq_declared, "dlq_key_root": "p", "dlq_reader_permission_set": "tabp-terraform-plan"}

dlq_keys := ["dlq_key_policy", "dlq_key_root", "dlq_reader_permission_set"]

# 下位の object への with は元の値と合わさるので、宣言を消す・替えるときは data.policy_plan の全体を差し替える。
plan_declaring(decl) := object.union(
	object.remove(data.policy_plan, ["security_tooling"]),
	{"security_tooling": object.union(object.remove(object.get(data.policy_plan, "security_tooling", {}), dlq_keys), decl)},
)

dlq_messages_declaring(address, statements, decl) := msgs if {
	msgs := p.deny with input as with_dlq(address, statements)
		with data.policy_plan as plan_declaring(decl)
}

dlq_messages(address, statements) := dlq_messages_declaring(address, statements, dlq_declaration)

sqs_reader_patched(ops) := json.patch(sqs_reader, ops)

dlq_wildcard := sprintf("[PLAN-KMS-01] p.json: %s が Principal \"*\" に許可しています", [dlq_declared])

test_pass_dlq_key_reader if {
	count(dlq_messages(dlq_declared, [root, sqs_sender, sqs_reader])) == 0
}

test_pass_dlq_key_reader_us_east_1 if {
	r := sqs_reader_patched([{"op": "replace", "path": "/Condition/ArnLike/aws:PrincipalArn", "value": "arn:aws:iam::123456789012:role/aws-reserved/sso.amazonaws.com/AWSReservedSSO_tabp-terraform-plan_*"}])
	count(dlq_messages(dlq_declared, [root, sqs_sender, r])) == 0
}

sso_role := "arn:aws:iam::123456789012:role/aws-reserved/sso.amazonaws.com/ap-northeast-1/AWSReservedSSO_tabp-terraform-plan_*"

sqs_reader_variants := {
	"kms:GenerateDataKey も許す": [{"op": "replace", "path": "/Action", "value": ["kms:Decrypt", "kms:GenerateDataKey"]}],
	"Action が kms:*": [{"op": "replace", "path": "/Action", "value": "kms:*"}],
	"Action の大文字と小文字が違う": [{"op": "replace", "path": "/Action", "value": "KMS:Decrypt"}],
	"NotAction を持つ": [{"op": "add", "path": "/NotAction", "value": "kms:Encrypt"}],
	"NotResource を持つ": [{"op": "add", "path": "/NotResource", "value": "arn:aws:kms:*"}],
	"NotPrincipal を持つ": [{"op": "add", "path": "/NotPrincipal", "value": {"AWS": "arn:aws:iam::123456789012:root"}}],
	"Resource が * でない": [{"op": "replace", "path": "/Resource", "value": "arn:aws:kms:ap-northeast-1:123456789012:key/x"}],
	"Resource が配列の *": [{"op": "replace", "path": "/Resource", "value": ["*"]}],
	"Principal が文字列の *": [{"op": "replace", "path": "/Principal", "value": "*"}],
	"Principal が配列の *": [{"op": "replace", "path": "/Principal", "value": {"AWS": ["*"]}}],
	"Principal に Service が増える": [{"op": "add", "path": "/Principal/Service", "value": "sqs.amazonaws.com"}],
	"kms:CallerAccount が無い": [{"op": "remove", "path": "/Condition/StringEquals/kms:CallerAccount"}],
	"kms:CallerAccount が別のアカウント": [{"op": "replace", "path": "/Condition/StringEquals/kms:CallerAccount", "value": "210987654321"}],
	"kms:CallerAccount が配列": [{"op": "replace", "path": "/Condition/StringEquals/kms:CallerAccount", "value": ["123456789012"]}],
	"kms:ViaService が無い": [{"op": "remove", "path": "/Condition/StringEquals/kms:ViaService"}],
	"kms:ViaService が S3": [{"op": "replace", "path": "/Condition/StringEquals/kms:ViaService", "value": "s3.ap-northeast-1.amazonaws.com"}],
	"kms:ViaService が2つ": [{"op": "replace", "path": "/Condition/StringEquals/kms:ViaService", "value": ["sqs.ap-northeast-1.amazonaws.com", "s3.ap-northeast-1.amazonaws.com"]}],
	"kms:ViaService が要素1つの配列": [{"op": "replace", "path": "/Condition/StringEquals/kms:ViaService", "value": ["sqs.ap-northeast-1.amazonaws.com"]}],
	"kms:ViaService の region が region の形でない": [{"op": "replace", "path": "/Condition/StringEquals/kms:ViaService", "value": "sqs.-.amazonaws.com"}],
	"kms:ViaService の region の末尾が2桁": [{"op": "replace", "path": "/Condition/StringEquals/kms:ViaService", "value": "sqs.ap-northeast-12.amazonaws.com"}],
	"role の path の region が region の形でない": [{"op": "replace", "path": "/Condition/ArnLike/aws:PrincipalArn", "value": "arn:aws:iam::123456789012:role/aws-reserved/sso.amazonaws.com/ap-1/AWSReservedSSO_tabp-terraform-plan_*"}],
	"kms:ViaService の region が wildcard": [{"op": "replace", "path": "/Condition/StringEquals/kms:ViaService", "value": "sqs.*.amazonaws.com"}],
	"kms:ViaService の後ろに続きが在る": [{"op": "replace", "path": "/Condition/StringEquals/kms:ViaService", "value": "sqs.ap-northeast-1.amazonaws.com.example.com"}],
	"StringEquals に余分なキー": [{"op": "add", "path": "/Condition/StringEquals/aws:PrincipalAccount", "value": "123456789012"}],
	"演算子が IfExists": [{"op": "remove", "path": "/Condition/StringEquals"}, {"op": "add", "path": "/Condition/StringEqualsIfExists", "value": {"kms:CallerAccount": "123456789012", "kms:ViaService": "sqs.ap-northeast-1.amazonaws.com"}}],
	"演算子が StringLike": [{"op": "remove", "path": "/Condition/StringEquals"}, {"op": "add", "path": "/Condition/StringLike", "value": {"kms:CallerAccount": "123456789012", "kms:ViaService": "sqs.ap-northeast-1.amazonaws.com"}}],
	"条件の演算子が増える": [{"op": "add", "path": "/Condition/Bool", "value": {"aws:SecureTransport": "true"}}],
	"ArnLike が無い": [{"op": "remove", "path": "/Condition/ArnLike"}],
	"ArnLike に余分なキー": [{"op": "add", "path": "/Condition/ArnLike/aws:SourceArn", "value": "arn:aws:sqs:ap-northeast-1:123456789012:x"}],
	"aws:PrincipalArn が要素1つの配列": [{"op": "replace", "path": "/Condition/ArnLike/aws:PrincipalArn", "value": [sso_role]}],
	"aws:PrincipalArn が *": [{"op": "replace", "path": "/Condition/ArnLike/aws:PrincipalArn", "value": "*"}],
	"宣言の外の permission set": [{"op": "replace", "path": "/Condition/ArnLike/aws:PrincipalArn", "value": "arn:aws:iam::123456789012:role/aws-reserved/sso.amazonaws.com/ap-northeast-1/AWSReservedSSO_tabp-read-only_*"}],
	"名前の前に wildcard": [{"op": "replace", "path": "/Condition/ArnLike/aws:PrincipalArn", "value": "arn:aws:iam::123456789012:role/aws-reserved/sso.amazonaws.com/*/AWSReservedSSO_tabp-terraform-plan_*"}],
	"名前の後ろの _ が無い": [{"op": "replace", "path": "/Condition/ArnLike/aws:PrincipalArn", "value": "arn:aws:iam::123456789012:role/aws-reserved/sso.amazonaws.com/ap-northeast-1/AWSReservedSSO_tabp-terraform-plan*"}],
	"別のアカウントの role": [{"op": "replace", "path": "/Condition/ArnLike/aws:PrincipalArn", "value": "arn:aws:iam::210987654321:role/aws-reserved/sso.amazonaws.com/ap-northeast-1/AWSReservedSSO_tabp-terraform-plan_*"}],
	"partition が違う role": [{"op": "replace", "path": "/Condition/ArnLike/aws:PrincipalArn", "value": "arn:aws-cn:iam::123456789012:role/aws-reserved/sso.amazonaws.com/ap-northeast-1/AWSReservedSSO_tabp-terraform-plan_*"}],
	"aws-reserved の外の path": [{"op": "replace", "path": "/Condition/ArnLike/aws:PrincipalArn", "value": "arn:aws:iam::123456789012:role/AWSReservedSSO_tabp-terraform-plan_*"}],
	"S3 の暗号化コンテキストの条件を持つ": [{"op": "add", "path": "/Condition/StringLike", "value": {"kms:EncryptionContext:aws:s3:arn": ["arn:aws:s3:::tabp-admin-tfplan-123456789012-ap-northeast-1-an/*"]}}],
}

test_violation_dlq_reader_variants if {
	every _, ops in sqs_reader_variants {
		fixture.has(dlq_wildcard, dlq_messages(dlq_declared, [root, sqs_sender, sqs_reader_patched(ops)]))
	}
}

test_pass_dlq_key_reader_without_sid if {
	count(dlq_messages(dlq_declared, [root, sqs_sender, object.remove(sqs_reader, ["Sid"])])) == 0
}

test_pass_dlq_key_sender_by_source if {
	by_source := {
		"Sid": "SqsSenderEventsBySource",
		"Effect": "Allow",
		"Principal": {"Service": "events.amazonaws.com"},
		"Action": ["kms:Decrypt", "kms:GenerateDataKey"],
		"Resource": "*",
		"Condition": {"ArnEquals": {"aws:SourceArn": [
			"arn:aws:events:ap-northeast-1:123456789012:rule/tabp-security-sec-guardduty",
			"arn:aws:sqs:ap-northeast-1:123456789012:tabp-security-sec-guardduty-dlq",
		]}},
	}
	count(dlq_messages(dlq_declared, [root, sqs_sender, by_source, sqs_reader])) == 0
}

test_violation_dlq_reader_on_undeclared_key if {
	other := "module.security_tooling.module.log_key.aws_kms_key_policy.this"
	fixture.has(sprintf("[PLAN-KMS-01] p.json: %s が Principal \"*\" に許可しています", [other]), dlq_messages(other, [root, sqs_sender, sqs_reader]))
}

test_pass_dlq_key_reader_in_other_region if {
	r := sqs_reader_patched([{"op": "replace", "path": "/Condition/StringEquals/kms:ViaService", "value": "sqs.us-gov-west-1.amazonaws.com"}])
	count(dlq_messages(dlq_declared, [root, sqs_sender, r])) == 0
}

dlq_full := [root, sqs_sender, sqs_reader]

test_violation_dlq_reader_without_declaration if {
	fixture.has(dlq_wildcard, dlq_messages_declaring(dlq_declared, dlq_full, {}))
}

test_violation_dlq_reader_without_declared_key if {
	fixture.has(dlq_wildcard, dlq_messages_declaring(dlq_declared, dlq_full, object.remove(dlq_declaration, ["dlq_key_policy"])))
}

test_violation_dlq_reader_without_declared_root if {
	fixture.has(dlq_wildcard, dlq_messages_declaring(dlq_declared, dlq_full, object.remove(dlq_declaration, ["dlq_key_root"])))
}

test_violation_dlq_reader_without_declared_reader if {
	fixture.has(dlq_wildcard, dlq_messages_declaring(dlq_declared, dlq_full, object.remove(dlq_declaration, ["dlq_reader_permission_set"])))
}

test_violation_dlq_reader_with_empty_declared_root if {
	msgs := p.deny with input as [{"path": ".json", "contents": {"plan_format_version": "1.2", "resource_changes": [key_policy([root, via_s3]), output_policy([root, via_s3, reader]), dlq_policy(dlq_declared, dlq_full)]}}]
		with data.policy_plan as plan_declaring(object.union(dlq_declaration, {"dlq_key_root": ""}))
	fixture.has(sprintf("[PLAN-KMS-01] .json: %s が Principal \"*\" に許可しています", [dlq_declared]), msgs)
}

# 宣言した root が入力に在っても、同じ address を持つ別の root の鍵には当たらない。
test_violation_dlq_reader_in_second_root if {
	files := array.concat(
		with_dlq(dlq_declared, dlq_full),
		[{"path": "q.json", "contents": {"plan_format_version": "1.2", "resource_changes": [dlq_policy(dlq_declared, dlq_full)]}}],
	)
	msgs := p.deny with input as files with data.policy_plan as plan_declaring(dlq_declaration)
	fixture.has(sprintf("[PLAN-KMS-01] q.json: %s が Principal \"*\" に許可しています", [dlq_declared]), msgs)
	not fixture.has(dlq_wildcard, msgs)
}

test_violation_dlq_reader_in_other_root if {
	fixture.has(dlq_wildcard, dlq_messages_declaring(dlq_declared, dlq_full, object.union(dlq_declaration, {"dlq_key_root": "security-workload"})))
}

# 宣言の名前に wildcard の文字が在ると、名前の形の検査が無ければ regex として文の pattern に当たる。
test_violation_dlq_reader_with_invalid_declared_name if {
	fixture.has(dlq_wildcard, dlq_messages_declaring(dlq_declared, dlq_full, object.union(dlq_declaration, {"dlq_reader_permission_set": "tabp-terraform-plan_*"})))
}

test_pass_dlq_reader_differs_from_output_reader if {
	r := sqs_reader_patched([{"op": "replace", "path": "/Condition/ArnLike/aws:PrincipalArn", "value": "arn:aws:iam::123456789012:role/aws-reserved/sso.amazonaws.com/ap-northeast-1/AWSReservedSSO_tabp-read-only_*"}])
	count(dlq_messages_declaring(dlq_declared, [root, sqs_sender, r], object.union(dlq_declaration, {"dlq_reader_permission_set": "tabp-read-only"}))) == 0
}

test_pass_image_registry_key_policy_in_workload_root if {
	every shape in real.shapes {
		registry := [rc | some rc in real.resource_changes(shape); rc.type in {"aws_kms_key", "aws_kms_key_policy"}]
		others := [created_key_policy(a, [own_root]) | some a in declared_key_policies("dev-workload"); not startswith(a, "module.image_registry.")]
		count(p.deny) == 0 with input as real.plan_of(array.concat(others, registry))
	}
}

# 別のアカウントの role の S3 を経た読み取り（repository-wide/ADR-0301 決定12 の但し書き）。鍵のアカウントは root の文から取る。
key_account := split(root.Principal.AWS, ":")[4]

reader_statement := {
	"Sid": "CrossAccountRolesViaS3Read0",
	"Effect": "Allow",
	"Principal": {"AWS": ["arn:aws:iam::222222222222:role/tabp-security-sec-audit-reader"]},
	"Action": "kms:Decrypt",
	"Resource": "*",
	"Condition": {
		"StringEquals": {"kms:ViaService": "s3.ap-northeast-1.amazonaws.com"},
		"StringLike": {"kms:EncryptionContext:aws:s3:arn": [sprintf("arn:aws:s3:::tabp-x-%s-ap-northeast-1-an/AWSLogs/*", [key_account])]},
	},
}

readers_decl := {"cross_account_readers": [declared]}

test_pass_declared_cross_account_reader if {
	count(cross_ids([root, reader_statement], readers_decl)) == 0
}

test_violation_cross_account_reader_not_declared if {
	every decl in [{}, {"cross_account_readers": []}, {"cross_account_readers": ["module.other.aws_kms_key_policy.this"]}] {
		"[PLAN-KMS-03]" in cross_ids([root, reader_statement], decl)
	}
}

test_violation_cross_account_readers_not_array if {
	"[PLAN-KMS-03]" in cross_ids([root], {"cross_account_readers": declared})
}

test_violation_declared_cross_account_reader_outside_its_shape if {
	every s in [
		object.union(reader_statement, {"Action": ["kms:Decrypt", "kms:GenerateDataKey"]}),
		object.union(reader_statement, {"Action": "kms:*"}),
		object.union(reader_statement, {"Principal": {"AWS": ["arn:aws:iam::222222222222:role/a", "arn:aws:iam::222222222222:role/b"]}}),
		object.union(reader_statement, {"Principal": {"AWS": "arn:aws:iam::222222222222:role/*"}}),
		object.union(reader_statement, {"Principal": {"AWS": "arn:aws:iam::222222222222:user/u"}}),
		object.union(reader_statement, {"Principal": {"AWS": "arn:aws-cn:iam::222222222222:role/tabp-security-sec-audit-reader"}}),
		object.union(reader_statement, {"Resource": "arn:aws:kms:ap-northeast-1:222222222222:key/x"}),
		object.union(object.remove(reader_statement, ["Condition"]), {"Condition": {"StringLike": reader_statement.Condition.StringLike}}),
		object.union(object.remove(reader_statement, ["Condition"]), {"Condition": {"StringEquals": {"kms:ViaService": "sns.ap-northeast-1.amazonaws.com"}, "StringLike": reader_statement.Condition.StringLike}}),
		object.union(reader_statement, {"Condition": {"StringEquals": {"kms:ViaService": "s3.ap-northeast-1.amazonaws.com", "kms:CallerAccount": "222222222222"}}}),
		object.union(reader_statement, {"NotAction": "kms:Encrypt"}),
	] {
		"[PLAN-KMS-03]" in cross_ids([root, s], readers_decl)
	}

	# 別のアカウントの root は委任として数えられ、02 が落とす。
	"[PLAN-KMS-02]" in cross_ids([root, object.union(reader_statement, {"Principal": {"AWS": "arn:aws:iam::222222222222:root"}})], readers_decl)
}

# 例外は 03 だけで、object の値は 12 が見る。
test_violation_declared_cross_account_reader_foreign_object if {
	s := object.union(reader_statement, {"Condition": {"StringLike": {"kms:EncryptionContext:aws:s3:arn": ["arn:aws:s3:::tabp-x-222222222222-ap-northeast-1-an/AWSLogs/*"]}}})
	"[PLAN-KMS-12]" in cross_ids([root, s], readers_decl)
}

test_violation_declared_cross_account_reader_bucket_wide_prefix if {
	s := object.union(reader_statement, {"Condition": {"StringLike": {"kms:EncryptionContext:aws:s3:arn": [sprintf("arn:aws:s3:::tabp-x-%s-ap-northeast-1-an/*", [key_account])]}}})
	"[PLAN-KMS-12]" in cross_ids([root, s], readers_decl)
}

prefix_reader_statement := object.union(reader_statement, {
	"Sid": "RolesViaS3ReadPrefix0",
	"Principal": {"AWS": [sprintf("arn:aws:iam::%s:role/tabp-log-archive-ci-ops-verify", [key_account])]},
})

prefix_readers_decl := {"prefix_readers": [declared]}

test_pass_declared_prefix_reader if {
	count(cross_ids([root, prefix_reader_statement], prefix_readers_decl)) == 0
}

test_violation_prefix_reader_not_declared if {
	every decl in [{}, {"prefix_readers": []}, {"prefix_readers": ["module.other.aws_kms_key_policy.this"]}, readers_decl] {
		"[PLAN-KMS-12]" in cross_ids([root, prefix_reader_statement], decl)
	}
}

test_violation_prefix_readers_not_array if {
	"[PLAN-KMS-12]" in cross_ids([root], {"prefix_readers": declared})
}

test_violation_declared_prefix_reader_outside_its_shape if {
	every s in [
		object.union(prefix_reader_statement, {"Principal": {"AWS": [sprintf("arn:aws:iam::%s:role/a", [key_account]), sprintf("arn:aws:iam::%s:role/b", [key_account])]}}),
		object.union(prefix_reader_statement, {"Condition": {"StringEquals": {"kms:ViaService": "s3.ap-northeast-1.amazonaws.com", "kms:CallerAccount": key_account}, "StringLike": prefix_reader_statement.Condition.StringLike}}),
		object.union(prefix_reader_statement, {"Condition": {"StringLike": {"kms:EncryptionContext:aws:s3:arn": [sprintf("arn:aws:s3:::tabp-x-%s-ap-northeast-1-an/*", [key_account])]}}}),
		object.union(prefix_reader_statement, {"Condition": {"StringLike": {"kms:EncryptionContext:aws:s3:arn": ["arn:aws:s3:::tabp-x-222222222222-ap-northeast-1-an/AWSLogs/*"]}}}),
	] {
		"[PLAN-KMS-12]" in cross_ids([root, s], prefix_readers_decl)
	}
}

# 別のアカウントの読み手の宣言は、同じアカウントの role の接頭辞の文を受けない。逆も同じ。
test_violation_prefix_reader_declarations_do_not_cross if {
	"[PLAN-KMS-03]" in cross_ids([root, reader_statement], prefix_readers_decl)
}

writer_statement := object.union(reader_statement, {
	"Sid": "CrossAccountRolesViaS3Write0",
	"Principal": {"AWS": ["arn:aws:iam::222222222222:role/tabp-dev-ci-ops"]},
	"Action": ["kms:GenerateDataKey"],
	"Condition": {
		"StringEquals": {"kms:ViaService": "s3.ap-northeast-1.amazonaws.com"},
		"StringLike": {"kms:EncryptionContext:aws:s3:arn": [sprintf("arn:aws:s3:::tabp-x-%s-ap-northeast-1-an/dev/*", [key_account])]},
	},
})

writers_decl := {"cross_account_writers": [declared]}

test_pass_declared_cross_account_writer if {
	count(cross_ids([root, writer_statement], writers_decl)) == 0
}

test_violation_cross_account_writer_not_declared if {
	every decl in [{}, {"cross_account_writers": []}, {"cross_account_writers": ["module.other.aws_kms_key_policy.this"]}, readers_decl] {
		"[PLAN-KMS-03]" in cross_ids([root, writer_statement], decl)
	}
	"[PLAN-KMS-03]" in cross_ids([root, reader_statement], writers_decl)
}

test_violation_cross_account_writers_not_array if {
	"[PLAN-KMS-03]" in cross_ids([root], {"cross_account_writers": declared})
}

test_violation_declared_cross_account_writer_outside_its_shape if {
	every s in [
		object.union(writer_statement, {"Action": ["kms:Decrypt", "kms:Encrypt", "kms:GenerateDataKey"]}),
		object.union(writer_statement, {"Action": ["kms:Encrypt", "kms:GenerateDataKey"]}),
		object.union(writer_statement, {"Action": "kms:*"}),
		object.union(writer_statement, {"Principal": {"AWS": ["arn:aws:iam::222222222222:role/a", "arn:aws:iam::222222222222:role/b"]}}),
		object.union(writer_statement, {"Principal": {"AWS": "arn:aws:iam::222222222222:role/*"}}),
		object.union(writer_statement, {"Principal": {"AWS": "arn:aws:iam::222222222222:user/u"}}),
		object.union(writer_statement, {"Principal": {"AWS": "arn:aws-cn:iam::222222222222:role/tabp-dev-ci-ops"}}),
		object.union(writer_statement, {"Resource": "arn:aws:kms:ap-northeast-1:222222222222:key/x"}),
		object.union(object.remove(writer_statement, ["Condition"]), {"Condition": {"StringLike": writer_statement.Condition.StringLike}}),
		object.union(object.remove(writer_statement, ["Condition"]), {"Condition": {"StringEquals": {"kms:ViaService": "sns.ap-northeast-1.amazonaws.com"}, "StringLike": writer_statement.Condition.StringLike}}),
		object.union(writer_statement, {"NotAction": "kms:Decrypt"}),
		object.union(writer_statement, {"Condition": {"StringEquals": writer_statement.Condition.StringEquals, "StringLike": {"kms:EncryptionContext:aws:s3:arn": [sprintf("arn:aws:s3:::tabp-x-%s-ap-northeast-1-an/*", [key_account])]}}}),
		object.union(writer_statement, {"Action": ["kms:Decrypt", "kms:GenerateDataKey"]}),
		object.union(writer_statement, {"Condition": {"StringEquals": writer_statement.Condition.StringEquals, "StringLike": {"kms:EncryptionContext:aws:s3:arn": [sprintf("arn:aws:s3:::tabp-x-%s-ap-northeast-1-an/dev/*", [key_account]), sprintf("arn:aws:s3:::tabp-x-%s-ap-northeast-1-an/*", [key_account])]}}}),
	] {
		"[PLAN-KMS-03]" in cross_ids([root, s], writers_decl)
	}
}

test_violation_declared_cross_account_writer_foreign_object if {
	s := object.union(writer_statement, {"Condition": {"StringEquals": writer_statement.Condition.StringEquals, "StringLike": {"kms:EncryptionContext:aws:s3:arn": ["arn:aws:s3:::tabp-x-222222222222-ap-northeast-1-an/dev/*"]}}})
	"[PLAN-KMS-12]" in cross_ids([root, s], writers_decl)
}

# 区別のための対: 宣言の外の Key Policy では、同じ文の接頭辞も 12 で落ちる。
test_violation_reader_prefix_outside_declaration if {
	"[PLAN-KMS-12]" in cross_ids([root, reader_statement], {})
}

# --- 払い出す鍵（kms_key_policy.provisioned。state-backend/ADR-0002 決定7） ---
# 作成時から最終の Key Policy を aws_kms_key の policy に持つ。管理は名指しの role、委任は break-glass に限った回復の1文。

prov_state := "module.state_backend.module.service_backend.aws_kms_key.state"

prov_output := "module.state_backend.module.service_backend.aws_kms_key.output"

prov_owned := {"aws_kms_key": {"policy": {"usecases/state-backend/internal/service-backend": {"reason": "fixture", "addresses": [prov_state, prov_output]}}}}

prov_decl := {prov_state: "state", prov_output: "output"}

prov_admin := {
	"Sid": "ApplyIdentityKeyAdministration",
	"Effect": "Allow",
	"Principal": {"AWS": ["arn:aws:iam::111111111111:role/tabp-dev-ci-apply-identity"]},
	"Action": ["kms:CreateAlias", "kms:DescribeKey", "kms:EnableKeyRotation", "kms:GetKeyPolicy", "kms:GetKeyRotationStatus", "kms:ListResourceTags", "kms:PutKeyPolicy"],
	"Resource": "*",
}

prov_read := {
	"Sid": "PlanRoleRead",
	"Effect": "Allow",
	"Principal": {"AWS": ["arn:aws:iam::111111111111:role/tabp-dev-ci-plan"]},
	"Action": ["kms:DescribeKey", "kms:GetKeyPolicy", "kms:GetKeyRotationStatus", "kms:ListResourceTags"],
	"Resource": "*",
}

prov_recovery := {
	"Sid": "BreakGlassKeyRecovery",
	"Effect": "Allow",
	"Principal": {"AWS": "arn:aws:iam::111111111111:root"},
	"Action": ["kms:DescribeKey", "kms:GetKeyPolicy", "kms:PutKeyPolicy"],
	"Resource": "*",
	"Condition": {"ArnEquals": {"aws:PrincipalArn": "arn:aws:iam::111111111111:role/break-glass/tabp-break-glass"}},
}

prov_crypto := {
	"Sid": "ServiceBackendViaS3",
	"Effect": "Allow",
	"Principal": {"AWS": ["arn:aws:iam::111111111111:role/tabp-dev-ci-service-backend"]},
	"Action": ["kms:Decrypt", "kms:GenerateDataKey"],
	"Resource": "*",
	"Condition": object.union(via_s3_service, {"StringLike": {"kms:EncryptionContext:aws:s3:arn": ["arn:aws:s3:::tabp-svc-dev-tfstate-111111111111-ap-northeast-1-an/service/terraform.tfstate", "arn:aws:s3:::tabp-svc-dev-tfstate-111111111111-ap-northeast-1-an/service/terraform.tfstate.tflock"]}}),
}

prov_reader := {
	"Sid": "PermissionSetsViaS3Read0",
	"Effect": "Allow",
	"Principal": {"AWS": "*"},
	"Action": "kms:Decrypt",
	"Resource": "*",
	"Condition": {
		"StringEquals": {"kms:CallerAccount": "111111111111", "kms:ViaService": "s3.ap-northeast-1.amazonaws.com"},
		"ArnLike": {"aws:PrincipalArn": "arn:aws:iam::111111111111:role/aws-reserved/sso.amazonaws.com/ap-northeast-1/AWSReservedSSO_tabp-terraform-plan_*"},
		"StringLike": {"kms:EncryptionContext:aws:s3:arn": [
			"arn:aws:s3:::tabp-svc-dev-tfapply-111111111111-ap-northeast-1-an/*",
			"arn:aws:s3:::tabp-svc-dev-tfplan-111111111111-ap-northeast-1-an/*",
		]},
	},
}

prov_state_bucket := "arn:aws:s3:::tabp-svc-dev-tfstate-111111111111-ap-northeast-1-an"

prov_svc(role, actions, op, objects) := {
	"Sid": sprintf("Service%s", [role]),
	"Effect": "Allow",
	"Principal": {"AWS": [sprintf("arn:aws:iam::111111111111:role/tabp-dev-ci-service-%s", [role])]},
	"Action": actions,
	"Resource": "*",
	"Condition": object.union(via_s3_service, {op: {"kms:EncryptionContext:aws:s3:arn": objects}}),
}

prov_svc_read(role, objects) := {
	"Sid": sprintf("Service%s", [role]),
	"Effect": "Allow",
	"Principal": {"AWS": [sprintf("arn:aws:iam::111111111111:role/tabp-dev-ci-service-%s", [role])]},
	"Action": "kms:Decrypt",
	"Resource": "*",
	"Condition": {"StringEquals": {"kms:ViaService": "s3.ap-northeast-1.amazonaws.com", "kms:EncryptionContext:aws:s3:arn": objects}},
}

prov_svc_plan := prov_svc_read("plan", [sprintf("%s/service/terraform.tfstate", [prov_state_bucket])])

prov_svc_unlock := prov_svc_read("unlock", [sprintf("%s/service/terraform.tfstate.tflock", [prov_state_bucket])])

# 0 管理、1 読み取り、2 回復、3 サービスの apply、4 サービスの plan、5 サービスの unlock。
good_prov := [prov_admin, prov_read, prov_recovery, prov_crypto, prov_svc_plan, prov_svc_unlock]

prov_out_plan := prov_svc("plan", ["kms:Decrypt", "kms:GenerateDataKey"], "StringLike", ["arn:aws:s3:::tabp-svc-dev-tfplan-111111111111-ap-northeast-1-an/branch/*", "arn:aws:s3:::tabp-svc-dev-tfplan-111111111111-ap-northeast-1-an/pr/*"])

prov_out_apply := prov_svc("backend", ["kms:Decrypt", "kms:GenerateDataKey"], "StringLike", ["arn:aws:s3:::tabp-svc-dev-tfapply-111111111111-ap-northeast-1-an/apply/*"])

good_out := [prov_admin, prov_read, prov_recovery, prov_out_plan, prov_out_apply, prov_reader]

prov_key(address, statements) := fixture.doc("aws_kms_key", address, "policy", {"Version": "2012-10-17", "Statement": statements})

prov_indexed(address) := replace(address, ".module.service_backend.", ".module.service_backend[0].")

prov_deny_with(docs, owned, decl) := found if {
	found := p.deny with input as fixture.plan(array.concat([key_policy([root, via_s3])], docs))
		with data.layer_decl as fixture.layer_decl_owning(owned)
		with data.policy_plan as fixture.policy_plan_provisioning(decl)
}

prov_deny(docs) := prov_deny_with(docs, prov_owned, prov_decl)

prov_ids(statements) := {substring(m, 0, 13) | some m in prov_deny([prov_key(prov_indexed(prov_state), statements)])}

test_pass_provisioned_state_key if {
	count(prov_deny([prov_key(prov_indexed(prov_state), good_prov)])) == 0
}

test_pass_provisioned_output_key if {
	count(prov_deny([prov_key(prov_indexed(prov_output), good_out)])) == 0
}

# good_prov の i 番目を s に置き換えた並び。
prov_with(i, s) := [x | some j, y in good_prov; x := pick(j, i, y, s)]

pick(j, i, _, s) := s if j == i

pick(j, i, y, _) := y if j != i

prov_msgs(statements) := prov_deny([prov_key(prov_indexed(prov_state), statements)])

has16_sid(statements, sid) if {
	some m in prov_msgs(statements)
	startswith(m, "[PLAN-KMS-16]")
	contains(m, sprintf("の文 %s が", [sid]))
	contains(m, prov_indexed(prov_state))
}

has16(statements, text) if {
	some m in prov_msgs(statements)
	startswith(m, "[PLAN-KMS-16]")
	contains(m, text)
}

test_violation_provisioned_recovery_variants if {
	every r in [
		without(prov_recovery, "/Condition"),
		with_condition(prov_recovery, {"ArnEquals": {"aws:PrincipalArn": "arn:aws:iam::111111111111:role/break-glass/*"}}),
		with_condition(prov_recovery, {"ArnEquals": {"aws:PrincipalArn": "arn:aws:iam::111111111111:role/break-glass/tabp-break-glas?"}}),
		with_condition(prov_recovery, {"ArnLike": {"aws:PrincipalArn": "arn:aws:iam::111111111111:role/break-glass/tabp-break-glass"}}),
		with_condition(prov_recovery, {"ArnEquals": {"aws:PrincipalArn": "arn:aws:iam::111111111111:role/tabp-dev-ci-apply"}}),
		with_condition(prov_recovery, {"ArnEquals": {"aws:PrincipalArn": "arn:aws:iam::111111111111:role/tabp-break-glass"}}),
		with_condition(prov_recovery, {"ArnEquals": {"aws:PrincipalArn": ["arn:aws:iam::111111111111:role/break-glass/tabp-break-glass"]}}),
		with_condition(prov_recovery, {"ArnEquals": {"aws:PrincipalArn": "arn:aws:iam::111111111111:role/break-glass/tabp-break-glass"}, "Bool": {"aws:SecureTransport": "true"}}),
		json.patch(prov_recovery, [{"op": "remove", "path": "/Action/2"}]),
		json.patch(prov_recovery, [{"op": "add", "path": "/Action/-", "value": "kms:DescribeKey"}]),
		json.patch(prov_recovery, [{"op": "replace", "path": "/Resource", "value": "arn:aws:kms:ap-northeast-1:111111111111:key/x"}]),
	] {
		has16_sid(prov_with(2, r), "BreakGlassKeyRecovery")
	}
}

test_violation_provisioned_recovery_with_decrypt if {
	r := json.patch(prov_recovery, [{"op": "add", "path": "/Action/-", "value": "kms:Decrypt"}])
	ids := {substring(m, 0, 13) | some m in prov_msgs(prov_with(2, r))}
	"[PLAN-KMS-08]" in ids
	"[PLAN-KMS-16]" in ids
}

test_violation_provisioned_recovery_extra_principal if {
	r := json.patch(prov_recovery, [{"op": "replace", "path": "/Principal/AWS", "value": ["arn:aws:iam::111111111111:root", "arn:aws:iam::111111111111:role/x"]}])
	has16_sid(prov_with(2, r), "BreakGlassKeyRecovery")
}

# root と条件の ARN をそろえて別のアカウントへ向けると、鍵の ARN のアカウントと食い違う。
test_violation_provisioned_recovery_consistent_other_account if {
	r := json.patch(prov_recovery, [
		{"op": "replace", "path": "/Principal/AWS", "value": "arn:aws:iam::222222222222:root"},
		{"op": "replace", "path": "/Condition/ArnEquals/aws:PrincipalArn", "value": "arn:aws:iam::222222222222:role/break-glass/tabp-break-glass"},
	])
	k := json.patch(prov_key(prov_indexed(prov_state), prov_with(2, r)), [{"op": "add", "path": "/change/after/arn", "value": "arn:aws:kms:ap-northeast-1:111111111111:key/1234abcd-12ab-34cd-56ef-1234567890ab"}])
	some m in prov_deny([k])
	startswith(m, "[PLAN-KMS-16]")
	contains(m, "の委任のアカウント 222222222222 が、鍵のアカウントと違います")
}

test_pass_provisioned_key_arn_same_account if {
	k := json.patch(prov_key(prov_indexed(prov_state), good_prov), [{"op": "add", "path": "/change/after/arn", "value": "arn:aws:kms:ap-northeast-1:111111111111:key/1234abcd-12ab-34cd-56ef-1234567890ab"}])
	count(prov_deny([k])) == 0
}

test_violation_provisioned_admin_variants if {
	every a in [
		json.patch(prov_admin, [{"op": "add", "path": "/Action/-", "value": "kms:ScheduleKeyDeletion"}]),
		json.patch(prov_admin, [{"op": "remove", "path": "/Action/0"}]),
		json.patch(prov_admin, [{"op": "replace", "path": "/Principal/AWS", "value": ["arn:aws:iam::111111111111:role/tabp-dev-ci-apply"]}]),
		json.patch(prov_admin, [{"op": "replace", "path": "/Principal/AWS", "value": ["arn:aws:iam::111111111111:role/tabp-dev-ci-apply-identity", "arn:aws:iam::111111111111:role/tabp-dev-ci-plan"]}]),
		json.patch(prov_admin, [{"op": "add", "path": "/Condition", "value": {"Bool": {"aws:SecureTransport": "true"}}}]),
	] {
		has16_sid(prov_with(0, a), "ApplyIdentityKeyAdministration")
	}
}

test_violation_provisioned_plan_role_with_put_key_policy if {
	r := json.patch(prov_read, [{"op": "add", "path": "/Action/-", "value": "kms:PutKeyPolicy"}])
	has16_sid(prov_with(1, r), "PlanRoleRead")
}

test_violation_provisioned_service_statement_with_admin_action if {
	c := json.patch(prov_crypto, [{"op": "add", "path": "/Action/-", "value": "kms:ScheduleKeyDeletion"}])
	has16_sid(prov_with(3, c), "ServiceBackendViaS3")
}

test_violation_provisioned_service_statement_other_role if {
	c := json.patch(prov_crypto, [{"op": "replace", "path": "/Principal/AWS", "value": ["arn:aws:iam::111111111111:role/tabp-dev-ci-apply"]}])
	has16_sid(prov_with(3, c), "ServiceBackendViaS3")
}

# 資源の role は払い出した鍵の主体にならない（state-backend/ADR-0002 決定7）。backend の文の主体を資源の role に替えても、
# 加えても落ちる。
test_violation_provisioned_service_statement_resource_role if {
	resource := "arn:aws:iam::111111111111:role/tabp-dev-ci-service-resource"
	every v in [[resource], ["arn:aws:iam::111111111111:role/tabp-dev-ci-service-backend", resource]] {
		c := json.patch(prov_crypto, [{"op": "replace", "path": "/Principal/AWS", "value": v}])
		has16_sid(prov_with(3, c), "ServiceBackendViaS3")
	}
}

test_violation_provisioned_missing_admin_and_read if {
	has16([prov_recovery, prov_crypto, prov_svc_plan, prov_svc_unlock], "apply-identity の role の管理の文が 0 件です")
	has16([prov_recovery, prov_crypto, prov_svc_plan, prov_svc_unlock], "plan の role の読み取りの文が 0 件です")
}

test_violation_provisioned_two_admin if {
	has16(array.concat(good_prov, [json.patch(prov_admin, [{"op": "replace", "path": "/Sid", "value": "Second"}])]), "apply-identity の role の管理の文が 2 件です")
}

test_violation_provisioned_missing_admin_only if {
	has16([x | some x in good_prov; x != prov_admin], "apply-identity の role の管理の文が 0 件です")
	not has16([x | some x in good_prov; x != prov_admin], "plan の role の読み取りの文が 0 件です")
}

test_violation_provisioned_missing_read_only if {
	has16([x | some x in good_prov; x != prov_read], "plan の role の読み取りの文が 0 件です")
	not has16([x | some x in good_prov; x != prov_read], "apply-identity の role の管理の文が 0 件です")
}

test_violation_provisioned_two_delegations if {
	# 委任が1件でないとアカウントが決まらず、12 も object を限っていないと読んで落とす。
	"[PLAN-KMS-02]" in {substring(m, 0, 13) | some m in prov_msgs(array.concat(good_prov, [json.patch(prov_recovery, [{"op": "replace", "path": "/Sid", "value": "Second"}])]))}
}

test_violation_provisioned_no_delegation if {
	"[PLAN-KMS-02]" in {substring(m, 0, 13) | some m in prov_msgs([prov_admin, prov_read, prov_crypto, prov_svc_plan, prov_svc_unlock])}
}

test_violation_provisioned_state_key_with_reader if {
	ids := {substring(m, 0, 13) | some m in prov_msgs(array.concat(good_prov, [prov_reader]))}
	"[PLAN-KMS-01]" in ids
	"[PLAN-KMS-16]" in ids
}

test_violation_provisioned_output_key_without_reader if {
	some m in prov_deny([prov_key(prov_indexed(prov_output), [x | some x in good_out; x != prov_reader])])
	startswith(m, "[PLAN-KMS-15]")
	contains(m, "払い出す出力の鍵")
}

# 例外は宣言した文書にだけ当てる。同じ本文を宣言の外の aws_kms_key_policy に置くと、その文書では管理と読み取りの文が 04 で落ちる。
test_violation_same_body_outside_declaration if {
	other := fixture.doc("aws_kms_key_policy", "module.x.module.kms.aws_kms_key_policy.this", "policy", {"Version": "2012-10-17", "Statement": good_prov})
	msgs := prov_deny([prov_key(prov_indexed(prov_state), good_prov), other])
	some m in msgs
	startswith(m, "[PLAN-KMS-04] p.json: module.x.module.kms.aws_kms_key_policy.this")
	count({m2 | some m2 in msgs; contains(m2, "service_backend")}) == 0
}

test_violation_owned_key_not_provisioned if {
	msgs := prov_deny_with([prov_key(prov_indexed(prov_state), good_prov)], prov_owned, {prov_output: "output"})
	some m in msgs
	startswith(m, "[PLAN-KMS-16]")
	contains(m, "kms_key_policy.provisioned に宣言していません")
}

prov_owned_with(extra) := {"aws_kms_key": {"policy": {"usecases/state-backend/internal/service-backend": {"reason": "fixture", "addresses": array.concat([prov_state, prov_output], extra)}}}}

decl_shape_error(owned, decl) if {
	some m in prov_deny_with([], owned, decl)
	startswith(m, "[PLAN-KMS-16] 宣言 kms_key_policy.provisioned が")
}

test_violation_provisioned_decl_shape if {
	decl_shape_error(prov_owned, [])

	# 種類だけが違う。
	decl_shape_error(prov_owned, {prov_state: "other"})

	# address の型だけが違う（所有の宣言には在る）。
	decl_shape_error(prov_owned_with(["module.x.aws_kms_key_policy.this"]), {"module.x.aws_kms_key_policy.this": "state"})

	# 所有の宣言に無いことだけが違う。
	decl_shape_error(prov_owned, {"module.state_backend.module.service_backend.aws_kms_key.extra": "state"})
}

test_pass_provisioned_decl_shape_owned_extra if {
	not decl_shape_error(prov_owned_with(["module.state_backend.module.service_backend.aws_kms_key.extra"]), {"module.state_backend.module.service_backend.aws_kms_key.extra": "state"})
}

test_violation_provisioned_without_break_glass_decl if {
	msgs := prov_deny([prov_key(prov_indexed(prov_state), good_prov)]) with data.policy_plan.state_backend.break_glass.name as null
	some m in msgs
	startswith(m, "[PLAN-KMS-16] 宣言 kms_key_policy.provisioned が")
}

test_violation_provisioned_break_glass_decl_extra_key if {
	msgs := prov_deny([prov_key(prov_indexed(prov_state), good_prov)]) with data.policy_plan.state_backend.break_glass.exception_roots as ["admin-identity"]
	some m in msgs
	startswith(m, "[PLAN-KMS-16] 宣言 kms_key_policy.provisioned が")
}

# 名前と path を分け直すと同じ ARN を組めるので、名前に / を、path に / で囲まない形を受けない。
test_violation_provisioned_break_glass_decl_bad_name_or_path if {
	every bg in [
		{"name": "break-glass/tabp-break-glass", "path": "/"},
		{"name": "tabp-break-glass", "path": "break-glass"},
		{"name": concat("", [x | some _ in numbers.range(1, 65); x := "a"]), "path": "/break-glass/"},
		{"name": "tabp-break-glass", "path": concat("", ["/", concat("", [x | some _ in numbers.range(1, 511); x := "a"]), "/"])},
	] {
		msgs := prov_deny([prov_key(prov_indexed(prov_state), good_prov)]) with data.policy_plan.state_backend.break_glass as bg
		some m in msgs
		startswith(m, "[PLAN-KMS-16] 宣言 kms_key_policy.provisioned が")
	}
}

test_pass_provisioned_decl_empty if {
	not fixture.has("[PLAN-KMS-16]", prov_deny_with([], {}, {}))
}

test_pass_provisioned_decl_empty_without_break_glass if {
	msgs := prov_deny_with([], {}, {}) with data.policy_plan.state_backend.break_glass.name as null
	not fixture.has("[PLAN-KMS-16]", msgs)
}

prov_role(after, after_unknown) := {"address": "module.x.aws_iam_role.this[\"apply\"]", "type": "aws_iam_role", "change": {"actions": ["create"], "after": after, "after_unknown": after_unknown}}

test_violation_provisioned_key_unchanged_for_created_role if {
	key := unchanged(prov_key(prov_indexed(prov_state), good_prov))
	some m in prov_deny([key, prov_role({"name": "tabp-dev-ci-service-backend", "path": "/"}, {"arn": true})])
	startswith(m, "[PLAN-KMS-10]")
	contains(m, prov_indexed(prov_state))
}

test_violation_provisioned_key_unchanged_for_role_with_unknown_name if {
	key := unchanged(prov_key(prov_indexed(prov_state), good_prov))
	some m in prov_deny([key, prov_role({}, {"name": true, "arn": true})])
	startswith(m, "[PLAN-KMS-10]")
	contains(m, "の名前が plan で決まらないので")
	contains(m, prov_indexed(prov_state))
}

test_pass_provisioned_key_rewritten_for_created_role if {
	not fixture.has("[PLAN-KMS-10]", prov_deny([prov_key(prov_indexed(prov_state), good_prov), prov_role({"name": "tabp-dev-ci-service-backend", "path": "/"}, {"arn": true})]))
}

test_violation_provisioned_policy_unknown if {
	k := object.union(prov_key(prov_indexed(prov_state), good_prov), {"change": {"after": {"policy": null}, "after_unknown": {"policy": true}}})
	"[PLAN-KMS-09]" in {substring(m, 0, 13) | some m in prov_deny([k])}
}

test_violation_key_policy_attached_to_owned_key if {
	k := json.patch(prov_key(prov_indexed(prov_state), good_prov), [{"op": "add", "path": "/change/after/key_id", "value": "owned-kid"}])
	other := json.patch(created_key_policy("module.state_backend.module.service_backend[0].aws_kms_key_policy.this", good_prov), [{"op": "add", "path": "/change/after/key_id", "value": "owned-kid"}])
	some m in prov_deny([k, other])
	startswith(m, "[PLAN-KMS-16]")
	contains(m, "Key Policy を鍵の policy で排他に持つ払い出す鍵を指しています")
}

test_pass_key_policy_attached_to_other_key if {
	k := json.patch(prov_key(prov_indexed(prov_state), good_prov), [{"op": "add", "path": "/change/after/key_id", "value": "owned-kid"}])
	not has_attached_to_owned([k, json.patch(key_policy([root, via_s3]), [{"op": "add", "path": "/change/after/key_id", "value": "other-kid"}])])
}

has_attached_to_owned(docs) if {
	some m in prov_deny(docs)
	contains(m, "排他に持つ払い出す鍵を指しています")
}

test_violation_provisioned_admin_other_role_same_suffix if {
	a := json.patch(prov_admin, [{"op": "replace", "path": "/Principal/AWS", "value": ["arn:aws:iam::111111111111:role/other-ci-apply-identity"]}])
	has16_sid(prov_with(0, a), "ApplyIdentityKeyAdministration")
}

test_violation_provisioned_service_variants if {
	every c in [
		# unlock の role に state の本体の生成を許す。
		json.patch(prov_crypto, [{"op": "replace", "path": "/Principal/AWS", "value": ["arn:aws:iam::111111111111:role/tabp-dev-ci-service-unlock"]}]),
		# S3 以外を経由する。
		with_condition(prov_crypto, {"StringEquals": {"kms:ViaService": "sqs.ap-northeast-1.amazonaws.com"}, "StringLike": prov_crypto.Condition.StringLike}),
		# object の限定が無い。
		with_condition(prov_crypto, via_s3_service),
		# 別のリージョンの S3 を経由する。
		json.patch(prov_crypto, [{"op": "replace", "path": "/Condition/StringEquals/kms:ViaService", "value": "s3.us-east-1.amazonaws.com"}]),
		# 余分な条件。
		json.patch(prov_crypto, [{"op": "add", "path": "/Condition/Bool", "value": {"aws:SecureTransport": "true"}}]),
		# 主体が2つ。
		json.patch(prov_crypto, [{"op": "add", "path": "/Principal/AWS/-", "value": "arn:aws:iam::111111111111:role/tabp-dev-ci-service-plan"}]),
		# state の鍵に出力の object。
		json.patch(prov_crypto, [{"op": "replace", "path": "/Condition/StringLike/kms:EncryptionContext:aws:s3:arn", "value": ["arn:aws:s3:::tabp-svc-dev-tfapply-111111111111-ap-northeast-1-an/apply/*"]}]),
	] {
		has16_sid(prov_with(3, c), "ServiceBackendViaS3")
	}
}

test_violation_provisioned_unlock_state_object if {
	u := prov_svc_read("unlock", [sprintf("%s/service/terraform.tfstate", [prov_state_bucket])])
	has16_sid(prov_with(5, u), "Serviceunlock")
}

test_violation_provisioned_plan_generates_state if {
	pl := json.patch(prov_svc_plan, [{"op": "replace", "path": "/Action", "value": ["kms:Decrypt", "kms:GenerateDataKey"]}])
	has16_sid(prov_with(4, pl), "Serviceplan")
}

test_violation_provisioned_state_key_missing_unlock if {
	some m in prov_msgs([x | some x in good_prov; x != prov_svc_unlock])
	contains(m, "サービス基盤の unlock の role の文が 0 件です")
}

has16_output(statements, text) if {
	some m in prov_deny([prov_key(prov_indexed(prov_output), statements)])
	startswith(m, "[PLAN-KMS-16]")
	contains(m, text)
}

test_violation_provisioned_output_key_with_state_object if {
	has16_output(array.concat(good_out, [prov_crypto]), "の文 ServiceBackendViaS3 が")
}

test_violation_provisioned_output_key_with_unlock if {
	u := prov_svc("unlock", "kms:Decrypt", "StringLike", ["arn:aws:s3:::tabp-svc-dev-tfplan-111111111111-ap-northeast-1-an/pr/*"])
	has16_output(array.concat(good_out, [u]), "の文 Serviceunlock が")
}

test_violation_provisioned_output_plan_writes_apply_prefix if {
	pl := json.patch(prov_out_plan, [{"op": "replace", "path": "/Condition/StringLike/kms:EncryptionContext:aws:s3:arn", "value": ["arn:aws:s3:::tabp-svc-dev-tfplan-111111111111-ap-northeast-1-an/apply/*"]}])
	has16_output(array.concat([x | some x in good_out; x != prov_out_plan], [pl]), "の文 Serviceplan が")
}

test_violation_provisioned_two_names if {
	c := json.patch(prov_crypto, [{"op": "replace", "path": "/Condition/StringLike/kms:EncryptionContext:aws:s3:arn", "value": ["arn:aws:s3:::tabp-svc-stg-tfstate-111111111111-ap-northeast-1-an/service/terraform.tfstate"]}])
	has16(prov_with(3, c), "払い出しの <project>-<env> が1つに決まりません")
}

# 名前の決まらない role の作成は、同じ plan の鍵だけを落とす。別のファイルの role は、別のアカウントの root でありうる。
test_pass_provisioned_key_unchanged_role_in_other_file if {
	key := unchanged(prov_key(prov_indexed(prov_state), good_prov))
	msgs := p.deny with input as array.concat(fixture.plan([key_policy([root, via_s3]), key]), [{"path": "q.json", "contents": {"plan_format_version": data.policy_plan.plan_format_version, "resource_changes": [prov_role({}, {"name": true, "arn": true})]}}])
		with data.layer_decl as fixture.layer_decl_owning(prov_owned)
		with data.policy_plan as fixture.policy_plan_provisioning(prov_decl)
	not fixture.has("[PLAN-KMS-10]", msgs)
}

test_violation_provisioned_output_plan_missing_branch if {
	pl := json.patch(prov_out_plan, [{"op": "replace", "path": "/Condition/StringLike/kms:EncryptionContext:aws:s3:arn", "value": ["arn:aws:s3:::tabp-svc-dev-tfplan-111111111111-ap-northeast-1-an/pr/*"]}])
	has16_output(array.concat([x | some x in good_out; x != prov_out_plan], [pl]), "のサービス基盤の plan の role の object")
}

test_violation_provisioned_output_plan_nested_bucket_like_prefix if {
	pl := json.patch(prov_out_plan, [{"op": "replace", "path": "/Condition/StringLike/kms:EncryptionContext:aws:s3:arn", "value": [
		"arn:aws:s3:::tabp-svc-dev-tfplan-111111111111-ap-northeast-1-an/archive-an/pr/*",
		"arn:aws:s3:::tabp-svc-dev-tfplan-111111111111-ap-northeast-1-an/branch/*",
	]}])
	has16_output(array.concat([x | some x in good_out; x != prov_out_plan], [pl]), "の文 Serviceplan が")
}

test_violation_provisioned_unlock_other_lock if {
	u := prov_svc_read("unlock", [sprintf("%s/other/terraform.tfstate.tflock", [prov_state_bucket])])
	has16(prov_with(5, u), "のサービス基盤の unlock の role の object")
}

test_violation_provisioned_apply_missing_lock if {
	c := json.patch(prov_crypto, [{"op": "replace", "path": "/Condition/StringLike/kms:EncryptionContext:aws:s3:arn", "value": [sprintf("%s/service/terraform.tfstate", [prov_state_bucket])]}])
	has16(prov_with(3, c), "のサービス基盤の backend の role の object")
}

test_pass_provisioned_via_service_as_array if {
	c := json.patch(prov_crypto, [{"op": "replace", "path": "/Condition/StringEquals/kms:ViaService", "value": ["s3.ap-northeast-1.amazonaws.com"]}])
	count(prov_msgs(prov_with(3, c))) == 0
}

test_violation_provisioned_via_service_two_values if {
	c := json.patch(prov_crypto, [{"op": "replace", "path": "/Condition/StringEquals/kms:ViaService", "value": ["s3.ap-northeast-1.amazonaws.com", "sqs.ap-northeast-1.amazonaws.com"]}])
	has16_sid(prov_with(3, c), "ServiceBackendViaS3")
}

test_violation_provisioned_policy_broken_json if {
	k := json.patch(prov_key(prov_indexed(prov_state), good_prov), [{"op": "replace", "path": "/change/after/policy", "value": "{"}])
	sprintf("[PLAN-KMS-09] p.json: %s の policy が plan で決まらないか、JSON の文書として読めません", [prov_indexed(prov_state)]) in prov_deny([k])
}

test_violation_provisioned_key_arn_other_account_only if {
	k := json.patch(prov_key(prov_indexed(prov_state), good_prov), [{"op": "add", "path": "/change/after/arn", "value": "arn:aws:kms:ap-northeast-1:222222222222:key/1234abcd-12ab-34cd-56ef-1234567890ab"}])
	some m in prov_deny([k])
	contains(m, "の委任のアカウント 111111111111 が、鍵のアカウントと違います")
}

attach(key_id) := {"address": "module.y.aws_kms_key_policy.attach", "type": "aws_kms_key_policy", "change": {"actions": ["create"], "after": {"key_id": key_id, "policy": json.marshal({"Version": "2012-10-17", "Statement": [root, via_s3]})}, "after_unknown": {}}}

owned_with_kid := json.patch(prov_key(prov_indexed(prov_state), good_prov), [{"op": "add", "path": "/change/after/key_id", "value": "owned-kid"}])

attach_msgs(key_id) := {m | some m in prov_deny([owned_with_kid, attach(key_id)]); contains(m, "module.y.aws_kms_key_policy.attach が、Key Policy を鍵の policy で排他に持つ")}

test_violation_attachment_to_owned_key_known_id if {
	count(attach_msgs("owned-kid")) == 1
}

test_pass_attachment_to_other_key_known_id if {
	count(attach_msgs("other-kid")) == 0
}

test_violation_provisioned_output_reader_extra_action if {
	rd := json.patch(prov_reader, [{"op": "replace", "path": "/Action", "value": ["kms:Decrypt", "kms:Encrypt"]}])
	msgs := prov_deny([prov_key(prov_indexed(prov_output), array.concat([x | some x in good_out; x != prov_reader], [rd]))])
	sprintf("[PLAN-KMS-01] p.json: %s が Principal \"*\" に許可しています", [prov_indexed(prov_output)]) in msgs
	sprintf("[PLAN-KMS-15] p.json: 払い出す出力の鍵 %s が permission set の読み手の文を 0 件持ちます（1件を期待）", [prov_indexed(prov_output)]) in msgs
}

test_violation_provisioned_output_two_readers if {
	second := json.patch(prov_reader, [{"op": "replace", "path": "/Sid", "value": "PermissionSetsViaS3Read1"}])
	msgs := prov_deny([prov_key(prov_indexed(prov_output), array.concat(good_out, [second]))])
	sprintf("[PLAN-KMS-15] p.json: 払い出す出力の鍵 %s が permission set の読み手の文を 2 件持ちます（1件を期待）", [prov_indexed(prov_output)]) in msgs
}

test_pass_provisioned_key_unchanged_unrelated_role if {
	key := unchanged(prov_key(prov_indexed(prov_state), good_prov))
	not fixture.has("[PLAN-KMS-10]", prov_deny([key, prov_role({"name": "tabp-dev-unrelated", "path": "/"}, {"arn": true})]))
}
