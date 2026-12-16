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

bucket_policy(statements) := {
	"address": d.bucket_policy,
	"type": "aws_s3_bucket_policy",
	"change": {"actions": ["create"], "after": {"policy": json.marshal({"Version": "2012-10-17", "Statement": statements})}, "after_unknown": {}},
}

if_none_match := {"Sid": "DenyUnconditionalPut", "Effect": "Deny", "Principal": "*", "Action": "s3:PutObject", "Resource": objects, "Condition": {"Null": {"s3:if-none-match": "true"}}}

deletion := {"Sid": "DenyObjectDeletion", "Effect": "Deny", "Principal": "*", "Action": ["s3:DeleteObject", "s3:DeleteObjectVersion"], "Resource": objects}

plan_role(e) := sprintf("arn:aws:iam::111111111111:role/tabp-%s-ci-ops-plan", [e])

plan_allow(e) := {
	"Sid": sprintf("AllowPlanWrite%s", [e]),
	"Effect": "Allow",
	"Principal": {"AWS": [plan_role(e)]},
	"Action": "s3:PutObject",
	"Resource": sprintf("%s/%s/${aws:userid}/manifest.json", [bucket, e]),
}

apply_allow(e) := {"Sid": sprintf("AllowApplyWrite%s", [e]), "Effect": "Allow", "Principal": {"AWS": [sprintf("arn:aws:iam::111111111111:role/tabp-%s-ci-ops-apply", [e])]}, "Action": "s3:PutObject", "Resource": sprintf("%s/%s/*", [bucket, e])}

ok_statements := array.concat([if_none_match, deletion], array.concat([plan_allow(e) | some e in d.envs], [apply_allow(e) | some e in d.envs]))

with_statements(statements) := [file(d.root, [ok_lock, bucket_policy(statements)])]

ok := with_statements(ok_statements)

replace_sid(sid, s) := [x |
	some y in ok_statements
	x := object.get({sid: s}, y.Sid, y)
]

without_sid(sid) := [s | some s in ok_statements; s.Sid != sid]

test_pass_declared_ledger if {
	count(p.deny) == 0 with input as ok
}

test_violation_root_missing if {
	msgs := p.deny with input as fixture.plan([ok_lock])
	fixture.has(sprintf("[PLAN-OPL-00] 入力に root %s の plan が 0 件", [d.root]), msgs)
}

test_violation_root_twice if {
	fixture.has(sprintf("[PLAN-OPL-00] 入力に root %s の plan が 2 件", [d.root]), p.deny) with input as array.concat(ok, ok)
}

test_violation_decl_shape if {
	every decl in [
		object.remove(d, ["envs"]),
		object.union(d, {"envs": []}),
		object.union(d, {"envs": ["dev", "dev"]}),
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
}

test_violation_policy_unknown if {
	unknown := {"address": d.bucket_policy, "type": "aws_s3_bucket_policy", "change": {"actions": ["create"], "after": {}, "after_unknown": {"policy": true}}}
	fixture.has("[PLAN-OPL-00]", p.deny) with input as [file(d.root, [ok_lock, unknown])]
}

test_violation_retention_not_compliance if {
	every r in [
		{"mode": "GOVERNANCE", "days": d.retention_days, "years": null},
		{"mode": "COMPLIANCE", "days": 1, "years": null},
		{"mode": "COMPLIANCE", "days": null, "years": 1},
		{"mode": "COMPLIANCE"},
	] {
		fixture.has("[PLAN-OPL-01]", p.deny) with input as [file(d.root, [object_lock(r), bucket_policy(ok_statements)])]
	}
}

test_violation_if_none_match_not_enforced if {
	every statements in [
		without_sid("DenyUnconditionalPut"),
		replace_sid("DenyUnconditionalPut", object.union(if_none_match, {"Condition": {"Null": {"s3:if-match": "true"}}})),
		replace_sid("DenyUnconditionalPut", object.union(if_none_match, {"Principal": {"AWS": plan_role("dev")}})),
		replace_sid("DenyUnconditionalPut", object.union(if_none_match, {"Resource": sprintf("%s/dev/*", [bucket])})),
		replace_sid("DenyUnconditionalPut", object.union(if_none_match, {"Effect": "Allow"})),
	] {
		fixture.has("[PLAN-OPL-02]", p.deny) with input as with_statements(statements)
	}
}

test_violation_deletion_not_denied if {
	every statements in [
		without_sid("DenyObjectDeletion"),
		replace_sid("DenyObjectDeletion", object.union(deletion, {"Action": "s3:DeleteObject"})),
		replace_sid("DenyObjectDeletion", object.union(deletion, {"Condition": {"Bool": {"aws:SecureTransport": "false"}}})),
		replace_sid("DenyObjectDeletion", object.union(deletion, {"Principal": {"AWS": plan_role("dev")}})),
	] {
		fixture.has("[PLAN-OPL-03]", p.deny) with input as with_statements(statements)
	}
}

test_violation_plan_allow_not_own_manifest if {
	every s in [
		object.union(plan_allow("dev"), {"Resource": sprintf("%s/dev/*/manifest.json", [bucket])}),
		object.union(plan_allow("dev"), {"Resource": sprintf("%s/stg/${aws:userid}/manifest.json", [bucket])}),
		object.union(plan_allow("dev"), {"Action": ["s3:PutObject", "s3:GetObject"]}),
		object.union(plan_allow("dev"), {"Principal": {"AWS": [plan_role("dev"), plan_role("stg")]}}),
		object.union(plan_allow("dev"), {"Condition": {"StringEquals": {"s3:x-amz-acl": "private"}}}),
	] {
		fixture.has("[PLAN-OPL-04]", p.deny) with input as with_statements(replace_sid("AllowPlanWritedev", s))
	}
}

test_violation_plan_allow_missing_for_env if {
	fixture.has("[PLAN-OPL-04] tmp/tf-policy/run/env/inputs/env-log-archive.json: env dev の plan の role の manifest の書き込みの Allow が 0 件", p.deny) with input as with_statements(without_sid("AllowPlanWritedev"))
}

# plan の role に別の Allow で書き込みを足すと、manifest の外へ書ける。
test_violation_extra_plan_allow if {
	extra := {"Sid": "X", "Effect": "Allow", "Principal": {"AWS": plan_role("dev")}, "Action": "s3:*", "Resource": objects}
	fixture.has("[PLAN-OPL-04]", p.deny) with input as with_statements(array.concat(ok_statements, [extra]))
}
