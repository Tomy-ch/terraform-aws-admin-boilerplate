package plan.service_backend_test

import data.plan.fixture
import data.plan.service_backend as p

pre := "module.state_backend.module.service_backend[0]."

pre_decl := "module.state_backend.module.service_backend."

acct := "111111111111"

role(r) := sprintf("arn:aws:iam::%s:role/tabp-dev-ci-service-%s", [acct, r])

state_name := "tabp-svc-dev-tfstate-111111111111-ap-northeast-1-an"

plan_name := "tabp-svc-dev-tfplan-111111111111-ap-northeast-1-an"

apply_name := "tabp-svc-dev-tfapply-111111111111-ap-northeast-1-an"

arn(name) := sprintf("arn:aws:s3:::%s", [name])

state_obj := sprintf("%s/service/terraform.tfstate", [arn(state_name)])

lock_obj := sprintf("%s/service/terraform.tfstate.tflock", [arn(state_name)])

key_policy := {"Version": "2012-10-17", "Statement": [
	{
		"Sid": "BreakGlassKeyRecovery", "Effect": "Allow", "Principal": {"AWS": sprintf("arn:aws:iam::%s:root", [acct])},
		"Action": ["kms:DescribeKey", "kms:GetKeyPolicy", "kms:PutKeyPolicy"], "Resource": "*",
		"Condition": {"ArnEquals": {"aws:PrincipalArn": sprintf("arn:aws:iam::%s:role/break-glass/tabp-break-glass", [acct])}},
	},
	{"Sid": "ServicePlanViaS3Read", "Effect": "Allow", "Principal": {"AWS": [role("plan")]}, "Action": "kms:Decrypt", "Resource": "*", "Condition": {"StringEquals": {"kms:ViaService": "s3.ap-northeast-1.amazonaws.com", "kms:EncryptionContext:aws:s3:arn": [state_obj]}}},
	{"Sid": "ServiceApplyViaS3ReadWrite", "Effect": "Allow", "Principal": {"AWS": [role("apply")]}, "Action": ["kms:Decrypt", "kms:GenerateDataKey"], "Resource": "*", "Condition": {"StringEquals": {"kms:ViaService": "s3.ap-northeast-1.amazonaws.com"}, "StringLike": {"kms:EncryptionContext:aws:s3:arn": [state_obj, lock_obj]}}},
	{"Sid": "ServiceUnlockViaS3Read", "Effect": "Allow", "Principal": {"AWS": [role("unlock")]}, "Action": "kms:Decrypt", "Resource": "*", "Condition": {"StringEquals": {"kms:ViaService": "s3.ap-northeast-1.amazonaws.com", "kms:EncryptionContext:aws:s3:arn": [lock_obj]}}},
]}

write5 := ["s3:DeleteObject", "s3:DeleteObjectVersion", "s3:PutObject", "s3:ReplicateDelete", "s3:ReplicateObject"]

# modules/s3 の Bucket Policy と同じ形の書き込みの文。
state_statements := [
	{"Sid": "DenyObjectWriteByOthers", "Effect": "Deny", "Principal": "*", "Action": write5, "Resource": sprintf("%s/*", [arn(state_name)]), "Condition": {"ArnNotEquals": {"aws:PrincipalArn": [role("apply"), role("unlock")]}}},
	{"Sid": "DenyObjectWriteOutsideKeysServiceApply", "Effect": "Deny", "Principal": "*", "Action": write5, "NotResource": [state_obj, lock_obj], "Condition": {"ArnEquals": {"aws:PrincipalArn": role("apply")}}},
	{"Sid": "DenyObjectActionsOfServiceApply", "Effect": "Deny", "Principal": "*", "Action": ["s3:DeleteObjectVersion", "s3:ReplicateDelete", "s3:ReplicateObject"], "Resource": [state_obj, lock_obj], "Condition": {"ArnEquals": {"aws:PrincipalArn": role("apply")}}},
	{"Sid": "DenyObjectWriteOutsideKeysServiceUnlock", "Effect": "Deny", "Principal": "*", "Action": write5, "NotResource": [lock_obj], "Condition": {"ArnEquals": {"aws:PrincipalArn": role("unlock")}}},
	{"Sid": "DenyObjectActionsOfServiceUnlock", "Effect": "Deny", "Principal": "*", "Action": ["s3:DeleteObjectVersion", "s3:PutObject", "s3:ReplicateDelete", "s3:ReplicateObject"], "Resource": [lock_obj], "Condition": {"ArnEquals": {"aws:PrincipalArn": role("unlock")}}},
]

# internal/plan-output の Bucket Policy と同じ形の書き込みと削除の文。
output_statements(name, writer) := [
	{"Sid": "DenyObjectWriteByOthers", "Effect": "Deny", "Principal": "*", "Action": ["s3:PutObject", "s3:ReplicateObject"], "Resource": sprintf("%s/*", [arn(name)]), "Condition": {"ArnNotEquals": {"aws:PrincipalArn": [writer]}}},
	{"Sid": "DenyObjectDeletion", "Effect": "Deny", "Principal": "*", "Action": ["s3:DeleteObject", "s3:DeleteObjectVersion", "s3:ReplicateDelete"], "Resource": sprintf("%s/*", [arn(name)])},
]

bucket(mod, name) := {"address": sprintf("%smodule.%s.aws_s3_bucket.this", [pre, mod]), "type": "aws_s3_bucket", "change": {"actions": ["create"], "after": {"bucket": name}, "after_unknown": {"arn": true, "id": true}}}

bucket_policy(mod, statements) := fixture.doc("aws_s3_bucket_policy", sprintf("%smodule.%s.aws_s3_bucket_policy.this", [pre, mod]), "policy", {"Version": "2012-10-17", "Statement": statements})

state_key := fixture.doc("aws_kms_key", sprintf("%saws_kms_key.state", [pre]), "policy", key_policy)

world(state, plan_out, apply_out) := [
	state_key,
	bucket("s3", state_name), bucket("plan_output", plan_name), bucket("apply_output", apply_name),
	bucket_policy("s3", state), bucket_policy("plan_output", plan_out), bucket_policy("apply_output", apply_out),
]

good := world(state_statements, output_statements(plan_name, role("plan")), output_statements(apply_name, role("apply")))

owned := {"aws_kms_key": {"policy": {"usecases/state-backend/internal/service-backend": {"reason": "fixture", "addresses": [concat("", [pre_decl, "aws_kms_key.state"]), concat("", [pre_decl, "aws_kms_key.output"])]}}}}

provisioned := {concat("", [pre_decl, "aws_kms_key.state"]): "state", concat("", [pre_decl, "aws_kms_key.output"]): "output"}

messages(rcs) := found if {
	found := p.deny with input as fixture.plan(rcs)
		with data.layer_decl as fixture.layer_decl_owning(owned)
		with data.policy_plan as fixture.policy_plan_provisioning(provisioned)
}

ids(rcs) := {substring(m, 0, 13) | some m in messages(rcs)}

replace_at(xs, i, x) := array.concat(array.concat(array.slice(xs, 0, i), [x]), array.slice(xs, i + 1, count(xs)))

remove_at(xs, i) := array.concat(array.slice(xs, 0, i), array.slice(xs, i + 1, count(xs)))

state_with(i, s) := world(replace_at(state_statements, i, s), output_statements(plan_name, role("plan")), output_statements(apply_name, role("apply")))

state_without(i) := world(remove_at(state_statements, i), output_statements(plan_name, role("plan")), output_statements(apply_name, role("apply")))

test_pass_provisioned_buckets if {
	count(messages(good)) == 0
}

test_pass_no_provisioned_module if {
	count(p.deny) == 0 with input as fixture.plan([fixture.role_policy([fixture.allow("s3:GetObject")])])
		with data.layer_decl as fixture.layer_decl_owning(owned)
		with data.policy_plan as fixture.policy_plan_provisioning(provisioned)
}

# --- 00 ---

test_violation_state_bucket_policy_absent if {
	rcs := [x | some x in good; x.address != sprintf("%smodule.s3.aws_s3_bucket_policy.this", [pre])]
	sprintf("[PLAN-SVB-00] p.json: 払い出しの %smodule.s3.aws_s3_bucket_policy.this が入力に無いか、文書として読めません", [pre_decl]) in messages(rcs)
}

test_violation_state_key_absent if {
	rcs := [x | some x in good; x != state_key]
	some m in messages(rcs)
	startswith(m, "[PLAN-SVB-00]")
	contains(m, "aws_kms_key.state が入力に無いか")
}

test_violation_bucket_name_unknown if {
	rcs := [x | some x in good; x.address != sprintf("%smodule.plan_output.aws_s3_bucket.this", [pre])]
	sprintf("[PLAN-SVB-00] p.json: 払い出しの Bucket %smodule.plan_output.aws_s3_bucket.this の名前か partition を入力から読めません", [pre_decl]) in messages(rcs)
}

test_violation_service_role_ambiguous if {
	k := json.patch(state_key, [{"op": "replace", "path": "/change/after/policy", "value": json.marshal(json.patch(key_policy, [{"op": "add", "path": "/Statement/-", "value": {"Sid": "Extra", "Effect": "Allow", "Principal": {"AWS": [sprintf("arn:aws:iam::%s:role/other-ci-service-plan", [acct])]}, "Action": "kms:Decrypt", "Resource": "*"}}]))}])
	rcs := array.concat([k], [x | some x in good; x != state_key])
	some m in messages(rcs)
	contains(m, "サービス基盤の plan の role がちょうど1つに決まりません")
}

# --- 01 ---

test_violation_state_writers_include_other_role if {
	s := json.patch(state_statements[0], [{"op": "add", "path": "/Condition/ArnNotEquals/aws:PrincipalArn/-", "value": sprintf("arn:aws:iam::%s:role/tabp-dev-ci-apply", [acct])}])
	msgs := messages(state_with(0, s))
	some m in msgs
	contains(m, "object の書き込みをサービス基盤の apply と unlock の role の外に拒否する文が 0 件")
	some m2 in msgs
	contains(m2, "サービス基盤の role でない arn:aws:iam::111111111111:role/tabp-dev-ci-apply があります")
}

test_violation_state_writers_absent if {
	some m in messages(state_without(0))
	contains(m, "[PLAN-SVB-01]")
	contains(m, "拒否する文が 0 件")
}

test_violation_state_writers_missing_action if {
	s := json.patch(state_statements[0], [{"op": "replace", "path": "/Action", "value": ["s3:PutObject"]}])
	"[PLAN-SVB-01]" in ids(state_with(0, s))
}

test_violation_output_writer_exception_other_role if {
	o := output_statements(plan_name, sprintf("arn:aws:iam::%s:role/tabp-dev-ci-plan", [acct]))
	msgs := messages(world(state_statements, o, output_statements(apply_name, role("apply"))))
	some m in msgs
	contains(m, "サービス基盤の role でない arn:aws:iam::111111111111:role/tabp-dev-ci-plan があります")
}

# --- 02 ---

test_violation_unlock_may_write_state if {
	s := json.patch(state_statements[4], [{"op": "replace", "path": "/Action", "value": ["s3:DeleteObjectVersion", "s3:ReplicateDelete", "s3:ReplicateObject"]}])
	ids(state_with(4, s)) == {"[PLAN-SVB-02]"}
}

test_violation_unlock_outside_lock if {
	s := json.patch(state_statements[3], [{"op": "replace", "path": "/NotResource", "value": [state_obj, lock_obj]}])
	ids(state_with(3, s)) == {"[PLAN-SVB-02]"}
}

test_violation_unlock_confinement_absent if {
	ids(state_without(4)) == {"[PLAN-SVB-02]"}
}

# --- 03 ---

test_violation_apply_may_delete_versions if {
	s := json.patch(state_statements[2], [{"op": "replace", "path": "/Action", "value": ["s3:ReplicateDelete", "s3:ReplicateObject"]}])
	ids(state_with(2, s)) == {"[PLAN-SVB-03]"}
}

test_violation_apply_outside_contract if {
	s := json.patch(state_statements[1], [{"op": "replace", "path": "/NotResource", "value": [sprintf("%s/*", [arn(state_name)])]}])
	ids(state_with(1, s)) == {"[PLAN-SVB-03]"}
}

# --- 04 ---

test_violation_output_deletion_not_denied if {
	o := [output_statements(plan_name, role("plan"))[0]]
	msgs := messages(world(state_statements, o, output_statements(apply_name, role("apply"))))
	sprintf("[PLAN-SVB-04] p.json: 払い出しの出力の Bucket の Bucket Policy %smodule.plan_output.aws_s3_bucket_policy.this が、すべての主体の object の削除（s3:DeleteObject・s3:DeleteObjectVersion）を条件なしで拒否していません", [pre_decl]) in msgs
}

test_violation_output_deletion_with_condition if {
	d := json.patch(output_statements(apply_name, role("apply"))[1], [{"op": "add", "path": "/Condition", "value": {"ArnNotEquals": {"aws:PrincipalArn": [role("apply")]}}}])
	o := [output_statements(apply_name, role("apply"))[0], d]
	msgs := messages(world(state_statements, output_statements(plan_name, role("plan")), o))
	some m in msgs
	contains(m, "apply_output.aws_s3_bucket_policy.this が、すべての主体の object の削除")
}

test_violation_output_writer_other_service_role if {
	o := output_statements(apply_name, role("plan"))
	msgs := messages(world(state_statements, output_statements(plan_name, role("plan")), o))
	some m in msgs
	contains(m, "サービス基盤の apply の role の外に拒否する文が 0 件")
}

# --- 05 ---

stray_policy(name) := {"address": "module.x.aws_s3_bucket_policy.stray", "type": "aws_s3_bucket_policy", "change": {"actions": ["create"], "after": {"bucket": name, "policy": json.marshal({"Version": "2012-10-17", "Statement": []})}, "after_unknown": {}}}

test_violation_stray_policy_on_provisioned_bucket if {
	"[PLAN-SVB-05] p.json: module.x.aws_s3_bucket_policy.stray が、払い出しの Bucket を指しています。払い出しの Bucket の Bucket Policy は、その Bucket を作る module のものだけにします" in messages(array.concat(good, [stray_policy(apply_name)]))
}

test_pass_stray_policy_on_other_bucket if {
	not fixture.has("[PLAN-SVB-05]", messages(array.concat(good, [stray_policy("other-bucket")])))
}
