package plan.env_ops_ledger_test

import data.plan.env_ops_ledger as p
import data.plan.fixture

d := data.policy_plan.ops_ledger

version := data.policy_plan.plan_format_version

bucket := "arn:aws:s3:::tabp-log-archive-ops-ledger-123456789012-ap-northeast-1-an"

objects := sprintf("%s/*", [bucket])

file(root, rcs) := {"path": sprintf("tmp/tf-policy/run/env/inputs/%s.json", [root]), "contents": {"plan_format_version": version, "resource_changes": rcs}}

object_lock(retention) := {
	"address": d.object_lock,
	"type": "aws_s3_bucket_object_lock_configuration",
	"change": {"actions": ["create"], "after": {"rule": [{"default_retention": [retention]}]}, "after_unknown": {}},
}

ok_lock := object_lock({"mode": "COMPLIANCE", "days": d.retention_days, "years": null})

policy_doc(address, type, statements) := {
	"address": address,
	"type": type,
	"change": {"actions": ["create"], "after": {"policy": json.marshal({"Version": "2012-10-17", "Statement": statements})}, "after_unknown": {}},
}

if_none_match := {"Sid": "DenyUnconditionalPut", "Effect": "Deny", "Principal": "*", "Action": "s3:PutObject", "Resource": objects, "Condition": {"Null": {"s3:if-none-match": "true"}}}

deletion := {"Sid": "DenyObjectDeletion", "Effect": "Deny", "Principal": "*", "Action": ["s3:DeleteObject", "s3:DeleteObjectVersion"], "Resource": objects}

role(e, kind) := d.roles[e][kind]

plan_allow(e) := {"Sid": sprintf("AllowPlanWrite%s", [e]), "Effect": "Allow", "Principal": {"AWS": [role(e, "plan")]}, "Action": "s3:PutObject", "Resource": sprintf("%s/%s/${aws:userid}/manifest.json", [bucket, e])}

apply_allow(e) := {"Sid": sprintf("AllowApplyWrite%s", [e]), "Effect": "Allow", "Principal": {"AWS": sort([role(e, "apply"), role(e, "break_glass")])}, "Action": "s3:PutObject", "Resource": sprintf("%s/%s/*", [bucket, e])}

list_allow(e) := {"Sid": sprintf("AllowList%s", [e]), "Effect": "Allow", "Principal": {"AWS": sort([role(e, "apply"), role(e, "break_glass"), role(e, "verify")])}, "Action": "s3:ListBucketVersions", "Resource": bucket, "Condition": {"StringLike": {"s3:prefix": [sprintf("%s/*", [e])]}}}

read_allow(e) := {"Sid": sprintf("AllowRead%s", [e]), "Effect": "Allow", "Principal": {"AWS": sort([role(e, "apply"), role(e, "break_glass"), role(e, "verify")])}, "Action": "s3:GetObjectVersion", "Resource": sprintf("%s/%s/*", [bucket, e])}

ok_statements := array.concat([if_none_match, deletion], [s | some e, _ in d.roles; some s in [plan_allow(e), apply_allow(e), list_allow(e), read_allow(e)]])

key_statement(e, kind, actions) := {
	"Sid": sprintf("K%s%s", [e, kind]),
	"Effect": "Allow",
	"Principal": {"AWS": [role(e, kind)]},
	"Action": actions,
	"Resource": "*",
	"Condition": {"StringEquals": {"kms:ViaService": "s3.ap-northeast-1.amazonaws.com"}, "StringLike": {"kms:EncryptionContext:aws:s3:arn": [sprintf("%s/%s/*", [bucket, e])]}},
}

ok_key := [s | some e, _ in d.roles; some s in [
	key_statement(e, "plan", ["kms:GenerateDataKey"]),
	key_statement(e, "apply", ["kms:Decrypt", "kms:GenerateDataKey"]),
	key_statement(e, "break_glass", ["kms:Decrypt", "kms:GenerateDataKey"]),
	key_statement(e, "verify", "kms:Decrypt"),
]]

inputs(statements, key) := [file(d.root, [ok_lock, policy_doc(d.bucket_policy, "aws_s3_bucket_policy", statements), policy_doc(d.key_policy, "aws_kms_key_policy", key)])]

ok := inputs(ok_statements, ok_key)

replace_sid(sid, s) := [x |
	some y in ok_statements
	x := object.get({sid: s}, y.Sid, y)
]

without_sid(sid) := [s | some s in ok_statements; s.Sid != sid]

# object.union は入れ子を混ぜるので、置き換えはこれで行う。
with_key(o, k, v) := object.union(object.remove(o, [k]), {k: v})

replace_key(sid, s) := [x |
	some y in ok_key
	x := object.get({sid: s}, y.Sid, y)
]

test_pass_declared_ledger if {
	count(p.deny) == 0 with input as ok
}

test_violation_root_missing if {
	fixture.has(sprintf("[PLAN-OPL-00] 入力に root %s の plan が 0 件", [d.root]), p.deny) with input as fixture.plan([ok_lock])
}

test_violation_root_twice if {
	fixture.has(sprintf("[PLAN-OPL-00] 入力に root %s の plan が 2 件", [d.root]), p.deny) with input as array.concat(ok, ok)
}

test_violation_decl_shape if {
	every decl in [
		object.remove(d, ["roles"]),
		with_key(d, "roles", {}),
		with_key(d, "roles", {"dev": {"plan": role("dev", "plan"), "apply": role("dev", "apply")}}),
		with_key(d, "roles", {"dev": {"plan": "x", "apply": role("dev", "apply"), "verify": role("dev", "verify"), "break_glass": role("dev", "break_glass")}}),
		with_key(d, "roles", {"dev": {"plan": role("dev", "plan"), "apply": role("dev", "plan"), "verify": role("dev", "verify"), "break_glass": role("dev", "break_glass")}}),
		with_key(d, "roles", {"dev": {"plan": role("dev", "plan"), "apply": role("dev", "apply"), "verify": role("dev", "verify"), "break_glass": "arn:aws:iam::444444444444:user/break-glass"}}),
		with_key(d, "roles", {"dev": {"plan": role("dev", "plan"), "apply": role("dev", "apply"), "verify": role("dev", "verify")}}),
		with_key(d, "roles", {"dev": {"plan": role("dev", "plan"), "apply": role("dev", "apply"), "verify": role("dev", "verify"), "break_glass": role("dev", "apply")}}),
		object.union(d, {"retention_days": "365"}),
		object.union(d, {"root": "env-security-identity-x"}),
		object.union(d, {"extra": 1}),
	] {
		fixture.has("[PLAN-OPL-00] 宣言 ops_ledger", p.deny) with input as ok with data.policy_plan.ops_ledger as decl
	}
}

test_violation_resources_missing if {
	msgs := p.deny with input as [file(d.root, [ok_lock])]
	fixture.has(sprintf("[PLAN-OPL-00] tmp/tf-policy/run/env/inputs/%s.json: %s が 0 件", [d.root, d.bucket_policy]), msgs)
	fixture.has(sprintf("[PLAN-OPL-00] tmp/tf-policy/run/env/inputs/%s.json: %s が 0 件", [d.root, d.key_policy]), msgs)
}

lock_policy_key(rcs) := [file(d.root, rcs)]

ok_rcs := [ok_lock, policy_doc(d.bucket_policy, "aws_s3_bucket_policy", ok_statements), policy_doc(d.key_policy, "aws_kms_key_policy", ok_key)]

test_violation_object_lock_missing if {
	fixture.has(sprintf("[PLAN-OPL-00] tmp/tf-policy/run/env/inputs/%s.json: %s が 0 件", [d.root, d.object_lock]), p.deny) with input as lock_policy_key(array.slice(ok_rcs, 1, 3))
}

test_violation_plan_format_version if {
	f := file(d.root, ok_rcs)
	fixture.has(sprintf("[PLAN-OPL-00] tmp/tf-policy/run/env/inputs/%s.json: plan_format_version が", [d.root]), p.deny) with input as [with_key(f, "contents", with_key(f.contents, "plan_format_version", "0.1"))]
}

test_violation_resource_changes_not_array if {
	f := file(d.root, ok_rcs)
	fixture.has(sprintf("[PLAN-OPL-00] tmp/tf-policy/run/env/inputs/%s.json: resource_changes が配列ではありません", [d.root]), p.deny) with input as [with_key(f, "contents", with_key(f.contents, "resource_changes", {}))]
}

test_violation_key_policy_not_json if {
	broken := {"address": d.key_policy, "type": "aws_kms_key_policy", "change": {"actions": ["create"], "after": {"policy": "{"}, "after_unknown": {}}}
	fixture.has(sprintf("[PLAN-OPL-00] tmp/tf-policy/run/env/inputs/%s.json: %s の文書が plan で決まらないか", [d.root, d.key_policy]), p.deny) with input as lock_policy_key([ok_rcs[0], ok_rcs[1], broken])
}

test_violation_bucket_policy_without_statement if {
	fixture.has(sprintf("[PLAN-OPL-00] tmp/tf-policy/run/env/inputs/%s.json: %s の Resource の記録の Bucket が1つに決まりません", [d.root, d.bucket_policy]), p.deny) with input as inputs([], ok_key)
}

test_violation_policy_unknown if {
	unknown := {"address": d.bucket_policy, "type": "aws_s3_bucket_policy", "change": {"actions": ["create"], "after": {}, "after_unknown": {"policy": true}}}
	fixture.has("[PLAN-OPL-00]", p.deny) with input as [file(d.root, [ok_lock, unknown, policy_doc(d.key_policy, "aws_kms_key_policy", ok_key)])]
}

test_violation_retention_not_compliance if {
	every r in [
		{"mode": "GOVERNANCE", "days": d.retention_days, "years": null},
		{"mode": "COMPLIANCE", "days": 1, "years": null},
		{"mode": "COMPLIANCE", "days": d.retention_days, "years": 1},
		{"mode": "COMPLIANCE"},
	] {
		fixture.has("[PLAN-OPL-01]", p.deny) with input as [file(d.root, [object_lock(r), policy_doc(d.bucket_policy, "aws_s3_bucket_policy", ok_statements), policy_doc(d.key_policy, "aws_kms_key_policy", ok_key)])]
	}
}

test_violation_if_none_match_not_enforced if {
	every statements in [
		without_sid("DenyUnconditionalPut"),
		replace_sid("DenyUnconditionalPut", object.union(if_none_match, {"Condition": {"Null": {"s3:if-match": "true"}}})),
		replace_sid("DenyUnconditionalPut", object.union(if_none_match, {"Principal": {"AWS": role("dev", "plan")}})),
		replace_sid("DenyUnconditionalPut", object.union(if_none_match, {"Resource": sprintf("%s/dev/*", [bucket])})),
		replace_sid("DenyUnconditionalPut", object.union(if_none_match, {"Action": ["s3:PutObject", "s3:*"]})),
	] {
		fixture.has("[PLAN-OPL-02]", p.deny) with input as inputs(statements, ok_key)
	}
}

test_violation_deletion_not_denied if {
	every statements in [
		without_sid("DenyObjectDeletion"),
		replace_sid("DenyObjectDeletion", object.union(deletion, {"Action": "s3:DeleteObject"})),
		replace_sid("DenyObjectDeletion", object.union(deletion, {"Action": ["s3:DeleteObject", "s3:DeleteObjectVersion", "s3:*"]})),
		replace_sid("DenyObjectDeletion", object.union(deletion, {"Condition": {"Bool": {"aws:SecureTransport": "false"}}})),
		replace_sid("DenyObjectDeletion", object.union(deletion, {"Principal": {"AWS": role("dev", "plan")}})),
	] {
		fixture.has("[PLAN-OPL-03]", p.deny) with input as inputs(statements, ok_key)
	}
}

test_violation_allow_outside_shapes if {
	other_account := "arn:aws:iam::999999999999:role/tabp-dev-ci-ops-plan"
	every s in [
		object.union(plan_allow("dev"), {"Resource": sprintf("%s/dev/*/manifest.json", [bucket])}),
		object.union(plan_allow("dev"), {"Resource": sprintf("%s/stg/${aws:userid}/manifest.json", [bucket])}),
		object.union(plan_allow("dev"), {"Action": ["s3:PutObject", "s3:GetObject"]}),
		object.union(plan_allow("dev"), {"Principal": {"AWS": [role("dev", "plan"), role("stg", "plan")]}}),
		object.union(plan_allow("dev"), {"Principal": {"AWS": [other_account]}}),
		object.union(plan_allow("dev"), {"Condition": {"StringEquals": {"s3:x-amz-acl": "private"}}}),
	] {
		fixture.has(bad_statement("AllowPlanWritedev"), p.deny) with input as inputs(replace_sid("AllowPlanWritedev", s), ok_key)
	}
}

test_violation_extra_allow if {
	every extra in [
		{"Sid": "X", "Effect": "Allow", "Principal": "*", "Action": "s3:PutObject", "Resource": objects, "Condition": {"ArnEquals": {"aws:PrincipalArn": role("dev", "plan")}}},
		{"Sid": "X", "Effect": "Allow", "Principal": {"AWS": role("dev", "plan")}, "Action": "s3:*", "Resource": objects},
		{"Sid": "X", "Effect": "Allow", "Principal": {"AWS": role("dev", "verify")}, "Action": ["s3:GetObject", "s3:ListBucket"], "Resource": objects},
	] {
		fixture.has(bad_statement("X"), p.deny) with input as inputs(array.concat(ok_statements, [extra]), ok_key)
	}
}

test_violation_unversioned_reads if {
	every s in [
		object.union(read_allow("dev"), {"Action": ["s3:GetObject", "s3:GetObjectVersion"]}),
		object.union(list_allow("dev"), {"Action": ["s3:ListBucket", "s3:ListBucketVersions"]}),
		object.union(read_allow("dev"), {"Principal": {"AWS": [role("dev", "plan"), role("dev", "verify")]}}),
	] {
		fixture.has(bad_statement(s.Sid), p.deny) with input as inputs(replace_sid(s.Sid, s), ok_key)
	}
}

bad_statement(sid) := sprintf("[PLAN-OPL-04] tmp/tf-policy/run/env/inputs/env-log-archive.json: Deny でない文 %s が", [sid])

test_violation_statement_effect_neither_allow_nor_deny if {
	msgs := p.deny with input as inputs(replace_sid("AllowPlanWritedev", object.union(plan_allow("dev"), {"Effect": "Audit"})), ok_key)
	fixture.has(bad_statement("AllowPlanWritedev"), msgs)
	fixture.has("[PLAN-OPL-04] tmp/tf-policy/run/env/inputs/env-log-archive.json: env dev の plan-write の Allow が 0 件", msgs)
}

test_violation_shape_missing_for_env if {
	fixture.has("[PLAN-OPL-04] tmp/tf-policy/run/env/inputs/env-log-archive.json: env dev の plan-write の Allow が 0 件", p.deny) with input as inputs(without_sid("AllowPlanWritedev"), ok_key)
}

test_violation_key_statement_outside_shape if {
	every s in [
		with_key(key_statement("dev", "plan", ["kms:GenerateDataKey"]), "Condition", {"StringEquals": {"kms:ViaService": "s3.ap-northeast-1.amazonaws.com"}, "StringLike": {"kms:EncryptionContext:aws:s3:arn": [sprintf("%s/stg/*", [bucket])]}}),
		object.union(key_statement("dev", "plan", ["kms:GenerateDataKey"]), {"Action": ["kms:Decrypt", "kms:GenerateDataKey"]}),
		object.union(key_statement("dev", "plan", ["kms:GenerateDataKey"]), {"Principal": {"AWS": [role("dev", "plan"), role("stg", "plan")]}}),
		with_key(key_statement("dev", "plan", ["kms:GenerateDataKey"]), "Condition", {"StringLike": {"kms:EncryptionContext:aws:s3:arn": [sprintf("%s/dev/*", [bucket])]}}),
		with_key(key_statement("dev", "plan", ["kms:GenerateDataKey"]), "Condition", {"StringEquals": {"kms:ViaService": "s3.ap-northeast-1.amazonaws.com"}}),
	] {
		fixture.has("[PLAN-OPL-05]", p.deny) with input as inputs(ok_statements, replace_key("Kdevplan", s))
	}
}

test_violation_key_role_missing if {
	fixture.has("[PLAN-OPL-05] tmp/tf-policy/run/env/inputs/env-log-archive.json: Key Policy が env dev の verify の role に", p.deny) with input as inputs(ok_statements, [s | some s in ok_key; s.Sid != "Kdevverify"])
}

test_violation_key_apply_without_decrypt if {
	msgs := p.deny with input as inputs(ok_statements, replace_key("Kdevapply", key_statement("dev", "apply", ["kms:GenerateDataKey"])))
	fixture.has("[PLAN-OPL-05] tmp/tf-policy/run/env/inputs/env-log-archive.json: Key Policy が env dev の apply の role に", msgs)
}

test_violation_key_apply_decrypt_only if {
	msgs := p.deny with input as inputs(ok_statements, replace_key("Kdevapply", key_statement("dev", "apply", ["kms:Decrypt"])))
	fixture.has("[PLAN-OPL-05] tmp/tf-policy/run/env/inputs/env-log-archive.json: Key Policy が env dev の apply の role に、形の正しい文で許す暗号操作 [\"kms:decrypt\"]", msgs)
}

# 演算子を否定に反転した文は、その env の接頭辞に限らないので、形の正しい文に数えない。
test_violation_key_operator_inverted if {
	s := key_statement("dev", "verify", "kms:Decrypt")
	inverted := with_key(s, "Condition", {"StringEquals": s.Condition.StringEquals, "StringNotLike": s.Condition.StringLike})
	msgs := p.deny with input as inputs(ok_statements, replace_key("Kdevverify", inverted))
	fixture.has("[PLAN-OPL-05] tmp/tf-policy/run/env/inputs/env-log-archive.json: Key Policy の文 Kdevverify", msgs)
	fixture.has("[PLAN-OPL-05] tmp/tf-policy/run/env/inputs/env-log-archive.json: Key Policy が env dev の verify の role に", msgs)
}

# 別のアカウントの apply の role は、生成と復号を別々の文で受ける（modules/kms の CrossAccountRolesViaS3Write と Read）。
split_apply := [
	key_statement("dev", "apply", ["kms:GenerateDataKey"]),
	object.union(key_statement("dev", "apply", "kms:Decrypt"), {"Sid": "Kdevapplyread"}),
]

test_pass_key_apply_in_separate_statements if {
	count(p.deny) == 0 with input as inputs(ok_statements, array.concat([s | some s in ok_key; s.Sid != "Kdevapply"], split_apply))
}

test_violation_key_apply_decrypt_statement_extra_condition if {
	read := split_apply[1]
	extra := with_key(read, "Condition", object.union(read.Condition, {"Bool": {"aws:SecureTransport": "true"}}))
	msgs := p.deny with input as inputs(ok_statements, array.concat([s | some s in ok_key; s.Sid != "Kdevapply"], [split_apply[0], extra]))
	fixture.has("[PLAN-OPL-05] tmp/tf-policy/run/env/inputs/env-log-archive.json: Key Policy が env dev の apply の role に、形の正しい文で許す暗号操作 [\"kms:generatedatakey\"]", msgs)
}

test_violation_apply_write_without_break_glass if {
	only_apply := object.union(apply_allow("dev"), {"Principal": {"AWS": [role("dev", "apply")]}})
	msgs := p.deny with input as inputs(replace_sid("AllowApplyWritedev", only_apply), ok_key)
	fixture.has(bad_statement("AllowApplyWritedev"), msgs)
	fixture.has("[PLAN-OPL-04] tmp/tf-policy/run/env/inputs/env-log-archive.json: env dev の apply-write の Allow が 0 件", msgs)
}

test_violation_list_without_break_glass if {
	no_bg := object.union(list_allow("dev"), {"Principal": {"AWS": sort([role("dev", "apply"), role("dev", "verify")])}})
	msgs := p.deny with input as inputs(replace_sid("AllowListdev", no_bg), ok_key)
	fixture.has(bad_statement("AllowListdev"), msgs)
	fixture.has("[PLAN-OPL-04] tmp/tf-policy/run/env/inputs/env-log-archive.json: env dev の list の Allow が 0 件", msgs)
}

test_violation_read_without_break_glass if {
	no_bg := object.union(read_allow("dev"), {"Principal": {"AWS": sort([role("dev", "apply"), role("dev", "verify")])}})
	msgs := p.deny with input as inputs(replace_sid("AllowReaddev", no_bg), ok_key)
	fixture.has(bad_statement("AllowReaddev"), msgs)
	fixture.has("[PLAN-OPL-04] tmp/tf-policy/run/env/inputs/env-log-archive.json: env dev の read の Allow が 0 件", msgs)
}

test_violation_break_glass_key_decrypt_only if {
	msgs := p.deny with input as inputs(ok_statements, replace_key("Kdevbreak_glass", key_statement("dev", "break_glass", ["kms:Decrypt"])))
	fixture.has("[PLAN-OPL-05] tmp/tf-policy/run/env/inputs/env-log-archive.json: Key Policy が env dev の break_glass の role に、形の正しい文で許す暗号操作 [\"kms:decrypt\"]", msgs)
}

test_violation_break_glass_key_other_env_prefix if {
	other := object.union(key_statement("dev", "break_glass", ["kms:Decrypt", "kms:GenerateDataKey"]), {"Condition": {"StringEquals": {"kms:ViaService": "s3.ap-northeast-1.amazonaws.com"}, "StringLike": {"kms:EncryptionContext:aws:s3:arn": [sprintf("%s/prd/*", [bucket])]}}})
	msgs := p.deny with input as inputs(ok_statements, replace_key("Kdevbreak_glass", other))
	fixture.has("[PLAN-OPL-05] tmp/tf-policy/run/env/inputs/env-log-archive.json: Key Policy の文 Kdevbreak_glass", msgs)
}
