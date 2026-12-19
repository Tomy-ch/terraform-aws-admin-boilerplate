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
	{"Sid": "ServiceBackendViaS3ReadWrite", "Effect": "Allow", "Principal": {"AWS": [role("backend")]}, "Action": ["kms:Decrypt", "kms:GenerateDataKey"], "Resource": "*", "Condition": {"StringEquals": {"kms:ViaService": "s3.ap-northeast-1.amazonaws.com"}, "StringLike": {"kms:EncryptionContext:aws:s3:arn": [state_obj, lock_obj]}}},
	{"Sid": "ServiceUnlockViaS3Read", "Effect": "Allow", "Principal": {"AWS": [role("unlock")]}, "Action": "kms:Decrypt", "Resource": "*", "Condition": {"StringEquals": {"kms:ViaService": "s3.ap-northeast-1.amazonaws.com", "kms:EncryptionContext:aws:s3:arn": [lock_obj]}}},
	{"Sid": "ServicePlanOutputViaS3ReadWrite", "Effect": "Allow", "Principal": {"AWS": [role("plan")]}, "Action": ["kms:Decrypt", "kms:GenerateDataKey"], "Resource": "*", "Condition": {"StringEquals": {"kms:ViaService": "s3.ap-northeast-1.amazonaws.com"}, "StringLike": {"kms:EncryptionContext:aws:s3:arn": [sprintf("%s/branch/*", [arn(plan_name)]), sprintf("%s/pr/*", [arn(plan_name)])]}}},
	{"Sid": "ServiceBackendOutputViaS3ReadWrite", "Effect": "Allow", "Principal": {"AWS": [role("backend")]}, "Action": ["kms:Decrypt", "kms:GenerateDataKey"], "Resource": "*", "Condition": {"StringEquals": {"kms:ViaService": "s3.ap-northeast-1.amazonaws.com"}, "StringLike": {"kms:EncryptionContext:aws:s3:arn": [sprintf("%s/apply/*", [arn(apply_name)])]}}},
]}

write5 := ["s3:DeleteObject", "s3:DeleteObjectVersion", "s3:PutObject", "s3:ReplicateDelete", "s3:ReplicateObject"]

# modules/s3 の Bucket Policy と同じ形の書き込みの文。
state_statements := [
	{"Sid": "DenyObjectWriteByOthers", "Effect": "Deny", "Principal": "*", "Action": write5, "Resource": sprintf("%s/*", [arn(state_name)]), "Condition": {"ArnNotEquals": {"aws:PrincipalArn": [role("backend"), role("unlock")]}}},
	{"Sid": "DenyObjectWriteOutsideKeysServiceBackend", "Effect": "Deny", "Principal": "*", "Action": write5, "NotResource": [state_obj, lock_obj], "Condition": {"ArnEquals": {"aws:PrincipalArn": role("backend")}}},
	{"Sid": "DenyObjectActionsOfServiceBackend", "Effect": "Deny", "Principal": "*", "Action": ["s3:DeleteObjectVersion", "s3:ReplicateDelete", "s3:ReplicateObject"], "Resource": [state_obj, lock_obj], "Condition": {"ArnEquals": {"aws:PrincipalArn": role("backend")}}},
	{"Sid": "DenyObjectWriteOutsideKeysServiceUnlock", "Effect": "Deny", "Principal": "*", "Action": write5, "NotResource": [lock_obj], "Condition": {"ArnEquals": {"aws:PrincipalArn": role("unlock")}}},
	{"Sid": "DenyObjectActionsOfServiceUnlock", "Effect": "Deny", "Principal": "*", "Action": ["s3:DeleteObjectVersion", "s3:PutObject", "s3:ReplicateDelete", "s3:ReplicateObject"], "Resource": [lock_obj], "Condition": {"ArnEquals": {"aws:PrincipalArn": role("unlock")}}},
]

# internal/plan-output の Bucket Policy と同じ形の書き込みと削除の文。
output_statements(name, writer, prefixes) := [
	{"Sid": "DenyObjectWriteByOthers", "Effect": "Deny", "Principal": "*", "Action": ["s3:PutObject", "s3:ReplicateObject"], "Resource": sprintf("%s/*", [arn(name)]), "Condition": {"ArnNotEquals": {"aws:PrincipalArn": [writer]}}},
	{"Sid": "DenyObjectDeletion", "Effect": "Deny", "Principal": "*", "Action": ["s3:DeleteObject", "s3:DeleteObjectVersion", "s3:ReplicateDelete"], "Resource": sprintf("%s/*", [arn(name)])},
	{"Sid": "DenyObjectWriteOutsidePrefixes0", "Effect": "Deny", "Principal": "*", "Action": ["s3:PutObject", "s3:ReplicateObject"], "NotResource": [sprintf("%s/%s*", [arn(name), x]) | some x in prefixes], "Condition": {"ArnEquals": {"aws:PrincipalArn": writer}}},
]

plan_out := output_statements(plan_name, role("plan"), ["branch/", "pr/"])

apply_out := output_statements(apply_name, role("backend"), ["apply/"])

bucket(mod, name) := {"address": sprintf("%smodule.%s.aws_s3_bucket.this", [pre, mod]), "type": "aws_s3_bucket", "change": {"actions": ["create"], "after": {"bucket": name}, "after_unknown": {"arn": true, "id": true}}}

bucket_policy(mod, statements) := fixture.doc("aws_s3_bucket_policy", sprintf("%smodule.%s.aws_s3_bucket_policy.this", [pre, mod]), "policy", {"Version": "2012-10-17", "Statement": statements})

state_key := fixture.doc("aws_kms_key", sprintf("%saws_kms_key.state", [pre]), "policy", key_policy)

world(state, plan_out, apply_out) := [
	state_key,
	bucket("s3", state_name), bucket("plan_output", plan_name), bucket("apply_output", apply_name),
	bucket_policy("s3", state), bucket_policy("plan_output", plan_out), bucket_policy("apply_output", apply_out),
]

good := world(state_statements, plan_out, apply_out)

owned := {"aws_kms_key": {"policy": {"usecases/state-backend/internal/service-backend": {"reason": "fixture", "addresses": [concat("", [pre_decl, "aws_kms_key.state"])]}}}}

provisioned := {concat("", [pre_decl, "aws_kms_key.state"]): "state"}

messages(rcs) := found if {
	found := p.deny with input as fixture.plan(rcs)
		with data.layer_decl as fixture.layer_decl_owning(owned)
		with data.policy_plan as fixture.policy_plan_provisioning(provisioned)
}

ids(rcs) := {substring(m, 0, 13) | some m in messages(rcs)}

replace_at(xs, i, x) := array.concat(array.concat(array.slice(xs, 0, i), [x]), array.slice(xs, i + 1, count(xs)))

remove_at(xs, i) := array.concat(array.slice(xs, 0, i), array.slice(xs, i + 1, count(xs)))

state_with(i, s) := world(replace_at(state_statements, i, s), plan_out, apply_out)

state_without(i) := world(remove_at(state_statements, i), plan_out, apply_out)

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
	contains(m, "object の書き込みをサービス基盤の backend と unlock の role の外に拒否する文が 0 件")
	some m2 in msgs
	contains(m2, "サービス基盤の role でない arn:aws:iam::111111111111:role/tabp-dev-ci-apply があります")
}

# 資源の role は払い出した state と出力の書き手にならない（state-backend/ADR-0002 決定4・7）。
test_violation_state_writers_include_resource_role if {
	s := json.patch(state_statements[0], [{"op": "add", "path": "/Condition/ArnNotEquals/aws:PrincipalArn/-", "value": role("resource")}])
	msgs := messages(state_with(0, s))
	some m in msgs
	contains(m, "object の書き込みをサービス基盤の backend と unlock の role の外に拒否する文が 0 件")
	some m2 in msgs
	contains(m2, sprintf("サービス基盤の role でない %s があります", [role("resource")]))
}

test_violation_output_writer_resource_role if {
	every v in [[role("resource")], [role("backend"), role("resource")]] {
		w := json.patch(apply_out[0], [{"op": "replace", "path": "/Condition/ArnNotEquals/aws:PrincipalArn", "value": v}])
		msgs := messages(world(state_statements, plan_out, [w, apply_out[1], apply_out[2]]))
		some m in msgs
		contains(m, sprintf("%smodule.apply_output.aws_s3_bucket_policy.this に、object の書き込みをサービス基盤の backend の role の外に拒否する文が 0 件", [pre_decl]))
	}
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
	# 書き手の例外の主体だけを変える（接頭辞の閉じ込めの文は変えない）。
	w := json.patch(plan_out[0], [{"op": "replace", "path": "/Condition/ArnNotEquals/aws:PrincipalArn", "value": [sprintf("arn:aws:iam::%s:role/tabp-dev-ci-plan", [acct])]}])
	msgs := messages(world(state_statements, [w, plan_out[1], plan_out[2]], apply_out))
	msgs == {
		sprintf("[PLAN-SVB-01] p.json: 払い出しの Bucket Policy %smodule.plan_output.aws_s3_bucket_policy.this の書き込みの拒否の例外に、サービス基盤の role でない arn:aws:iam::111111111111:role/tabp-dev-ci-plan があります", [pre_decl]),
		sprintf("[PLAN-SVB-04] p.json: 払い出しの出力の Bucket の Bucket Policy %smodule.plan_output.aws_s3_bucket_policy.this に、object の書き込みをサービス基盤の plan の role の外に拒否する文が 0 件です（1件を期待）", [pre_decl]),
	}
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
	o := [plan_out[0], plan_out[2]]
	msgs := messages(world(state_statements, o, apply_out))
	sprintf("[PLAN-SVB-04] p.json: 払い出しの出力の Bucket の Bucket Policy %smodule.plan_output.aws_s3_bucket_policy.this が、すべての主体の object の削除（s3:DeleteObject・s3:DeleteObjectVersion・s3:ReplicateDelete）を条件なしで拒否していません", [pre_decl]) in msgs
}

test_violation_output_deletion_with_condition if {
	d := json.patch(apply_out[1], [{"op": "add", "path": "/Condition", "value": {"ArnNotEquals": {"aws:PrincipalArn": [role("backend")]}}}])
	o := [apply_out[0], d, apply_out[2]]
	msgs := messages(world(state_statements, plan_out, o))
	some m in msgs
	contains(m, "apply_output.aws_s3_bucket_policy.this が、すべての主体の object の削除")
}

test_violation_output_writer_other_service_role if {
	w := json.patch(apply_out[0], [{"op": "replace", "path": "/Condition/ArnNotEquals/aws:PrincipalArn", "value": [role("plan")]}])
	msgs := messages(world(state_statements, plan_out, [w, apply_out[1], apply_out[2]]))
	msgs == {sprintf("[PLAN-SVB-04] p.json: 払い出しの出力の Bucket の Bucket Policy %smodule.apply_output.aws_s3_bucket_policy.this に、object の書き込みをサービス基盤の backend の role の外に拒否する文が 0 件です（1件を期待）", [pre_decl])}
}

test_violation_bucket_policy_with_allow if {
	allow := {"Sid": "AllowRead", "Effect": "Allow", "Principal": {"AWS": sprintf("arn:aws:iam::%s:role/tabp-dev-ci-plan", [acct])}, "Action": "s3:GetObject", "Resource": sprintf("%s/*", [arn(state_name)])}
	msgs := messages(world(array.concat(state_statements, [allow]), plan_out, apply_out))
	sprintf("[PLAN-SVB-01] p.json: 払い出しの Bucket Policy %smodule.s3.aws_s3_bucket_policy.this が Deny でない文 AllowRead を持ちます", [pre_decl]) in msgs
}

test_violation_output_writer_condition_extra_key if {
	w := json.patch(plan_out[0], [{"op": "add", "path": "/Condition/ArnNotEquals/aws:SourceVpce", "value": "vpce-1"}])
	msgs := messages(world(state_statements, [w, plan_out[1], plan_out[2]], apply_out))
	msgs == {sprintf("[PLAN-SVB-04] p.json: 払い出しの出力の Bucket の Bucket Policy %smodule.plan_output.aws_s3_bucket_policy.this に、object の書き込みをサービス基盤の plan の role の外に拒否する文が 0 件です（1件を期待）", [pre_decl])}
}

prefix_msg(kind, role, want) := sprintf("[PLAN-SVB-04] p.json: 払い出しの出力の Bucket の Bucket Policy %smodule.%s.aws_s3_bucket_policy.this に、サービス基盤の %s の role の %v の外への書き込みを拒否する文が 0 件です（1件を期待）", [pre_decl, kind, role, want])

test_violation_output_prefix_confinement_absent if {
	msgs := messages(world(state_statements, [plan_out[0], plan_out[1]], apply_out))
	msgs == {prefix_msg("plan_output", "plan", sort([sprintf("%s/branch/*", [arn(plan_name)]), sprintf("%s/pr/*", [arn(plan_name)])]))}
}

test_violation_output_prefix_confinement_wide if {
	wide := json.patch(apply_out[2], [{"op": "replace", "path": "/NotResource", "value": [sprintf("%s/*", [arn(apply_name)])]}])
	msgs := messages(world(state_statements, plan_out, [apply_out[0], apply_out[1], wide]))
	msgs == {prefix_msg("apply_output", "backend", [sprintf("%s/apply/*", [arn(apply_name)])])}
}

test_violation_output_deletion_without_replicate_delete if {
	d := json.patch(plan_out[1], [{"op": "replace", "path": "/Action", "value": ["s3:DeleteObject", "s3:DeleteObjectVersion"]}])
	messages(world(state_statements, [plan_out[0], d, plan_out[2]], apply_out)) == {sprintf("[PLAN-SVB-04] p.json: 払い出しの出力の Bucket の Bucket Policy %smodule.plan_output.aws_s3_bucket_policy.this が、すべての主体の object の削除（s3:DeleteObject・s3:DeleteObjectVersion・s3:ReplicateDelete）を条件なしで拒否していません", [pre_decl])}
}

creating(rcs) := [rc |
	some x in rcs
	rc := creating_one(x)
]

creating_one(x) := json.patch(x, [{"op": "replace", "path": "/change/after/policy", "value": null}, {"op": "replace", "path": "/change/after_unknown", "value": {"policy": true}}]) if x.type == "aws_s3_bucket_policy"

creating_one(x) := x if x.type != "aws_s3_bucket_policy"

test_pass_policies_unknown_while_creating_buckets if {
	not fixture.has("[PLAN-SVB-00]", messages(creating(good)))
}

bucket_updating(rcs, mod) := [y | some x in rcs; y := bucket_updating_one(x, mod)]

bucket_updating_one(x, mod) := json.patch(x, [{"op": "replace", "path": "/change/actions", "value": ["update"]}]) if x.address == sprintf("%smodule.%s.aws_s3_bucket.this", [pre, mod])

bucket_updating_one(x, mod) := x if x.address != sprintf("%smodule.%s.aws_s3_bucket.this", [pre, mod])

test_violation_policy_unknown_without_creating_its_bucket if {
	# 1つの Bucket だけを作らない plan では、その Bucket の Bucket Policy の文書が決まらないことだけが落ちる。
	every mod in ["s3", "plan_output", "apply_output"] {
		messages(bucket_updating(creating(good), mod)) == {sprintf("[PLAN-SVB-00] p.json: 払い出しの %smodule.%s.aws_s3_bucket_policy.this が入力に無いか、文書として読めません", [pre_decl, mod])}
	}
}

test_violation_policy_broken_json if {
	rcs := [y | some x in good; y := broken_one(x)]
	sprintf("[PLAN-SVB-00] p.json: 払い出しの %smodule.s3.aws_s3_bucket_policy.this が入力に無いか、文書として読めません", [pre_decl]) in messages(rcs)
}

broken_one(x) := json.patch(x, [{"op": "replace", "path": "/change/after/policy", "value": "{"}]) if x.address == sprintf("%smodule.s3.aws_s3_bucket_policy.this", [pre])

broken_one(x) := x if x.address != sprintf("%smodule.s3.aws_s3_bucket_policy.this", [pre])

test_violation_bucket_name_unknown_only if {
	rcs := [y | some x in good; y := nameless_one(x)]
	sprintf("[PLAN-SVB-00] p.json: 払い出しの Bucket %smodule.apply_output.aws_s3_bucket.this の名前か partition を入力から読めません", [pre_decl]) in messages(rcs)
}

nameless_one(x) := json.patch(x, [{"op": "replace", "path": "/change/after/bucket", "value": null}, {"op": "add", "path": "/change/after_unknown/bucket", "value": true}]) if x.address == sprintf("%smodule.apply_output.aws_s3_bucket.this", [pre])

nameless_one(x) := x if x.address != sprintf("%smodule.apply_output.aws_s3_bucket.this", [pre])

updating_bucket(x) := json.patch(x, [{"op": "replace", "path": "/change/actions", "value": ["update"]}]) if x.type == "aws_s3_bucket"

updating_bucket(x) := x if x.type != "aws_s3_bucket"

test_pass_output_prefix_confinement_with_principal_array if {
	arr := json.patch(apply_out[2], [{"op": "replace", "path": "/Condition/ArnEquals/aws:PrincipalArn", "value": [role("backend")]}])
	count(messages(world(state_statements, plan_out, [apply_out[0], apply_out[1], arr]))) == 0
}

test_violation_output_prefix_confinement_extra_condition if {
	extra := json.patch(apply_out[2], [{"op": "add", "path": "/Condition/StringEquals", "value": {"aws:SourceVpce": "vpce-1"}}])
	messages(world(state_statements, plan_out, [apply_out[0], apply_out[1], extra])) == {prefix_msg("apply_output", "backend", [sprintf("%s/apply/*", [arn(apply_name)])])}
}

# --- 鍵1本の Key Policy の object を Bucket で分ける ---

key_with(sid, objects) := json.patch(state_key, [{"op": "replace", "path": "/change/after/policy", "value": json.marshal({"Version": "2012-10-17", "Statement": [st |
	some x in key_policy.Statement
	st := pick_objects(x, sid, objects)
]})}])

pick_objects(x, sid, objects) := json.patch(x, [{"op": "replace", "path": "/Condition/StringLike/kms:EncryptionContext:aws:s3:arn", "value": objects}]) if x.Sid == sid

pick_objects(x, sid, _) := x if x.Sid != sid

# 鍵が backend に apply の出力の object も許していても、state Bucket の書き手の集合は state と lock だけから組む（PLAN-SVB-03）。
test_pass_state_writers_ignore_output_objects_on_the_key if {
	not fixture.has("[PLAN-SVB-03]", messages(good))
}

test_violation_state_writers_include_output_object if {
	s := json.patch(state_statements[1], [{"op": "add", "path": "/NotResource/-", "value": sprintf("%s/apply/*", [arn(apply_name)])}])
	fixture.has("[PLAN-SVB-03]", messages(state_with(1, s)))
}

test_violation_key_output_objects_differ_from_writer_prefixes if {
	rcs := array.concat([key_with("ServiceBackendOutputViaS3ReadWrite", [sprintf("%s/other/*", [arn(apply_name)])])], [x | some x in good; x != state_key])
	some m in messages(rcs)
	startswith(m, "[PLAN-SVB-04]")
	contains(m, "がサービス基盤の backend の role に許す出力の object")
	rcs2 := array.concat([key_with("ServicePlanOutputViaS3ReadWrite", [sprintf("%s/pr/*", [arn(plan_name)])])], [x | some x in good; x != state_key])
	some m2 in messages(rcs2)
	contains(m2, "がサービス基盤の plan の role に許す出力の object")
}

# 鍵の state と lock の object が実の state Bucket と別の Bucket を指すと、02・03 の照合の対象が空になる。空なら落とす。
test_violation_contract_objects_outside_state_bucket if {
	other := json.marshal(key_policy)
	moved := replace(other, state_name, "tabp-svc-dev-tfstate-other")
	k := json.patch(state_key, [{"op": "replace", "path": "/change/after/policy", "value": moved}])
	msgs := messages(array.concat([k], [x | some x in good; x != state_key]))
	some m in msgs
	startswith(m, "[PLAN-SVB-00]")
	contains(m, "サービス基盤の backend の role に state Bucket")
	some m2 in msgs
	contains(m2, "サービス基盤の unlock の role に state Bucket")
}
