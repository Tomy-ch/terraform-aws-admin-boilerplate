package plan.env_ops_ledger_test

import data.plan.env_ops_ledger as p
import data.plan.fixture

d := data.policy_plan.ops_ledger

version := data.policy_plan.plan_format_version

path := "tmp/tf-policy/run/env/inputs/env-log-archive.json"

bucket_of := {
	"ci": "arn:aws:s3:::tabp-log-archive-ops-ledger-123456789012-ap-northeast-1-an",
	"local": "arn:aws:s3:::tabp-log-archive-ops-local-123456789012-ap-northeast-1-an",
}

objects(k) := sprintf("%s/*", [bucket_of[k]])

# plan の address は count の index を持ち、宣言の address は持たない。
indexed(address) := replace(replace(address, "module.local_ledger.", "module.local_ledger[0]."), "module.local_ledger_key.", "module.local_ledger_key[0].")

# 作成の plan では Object Lock の設定の bucket が決まらず、構成の参照で Bucket を指す（internal/ledger-bucket の形）。
lock_config := {"resources": [{"address": "aws_s3_bucket_object_lock_configuration.this", "expressions": {"bucket": {"references": ["aws_s3_bucket.this.id", "aws_s3_bucket.this"]}}}]}

configuration := {"root_module": {"module_calls": {"ops_ledger": {"module": {"module_calls": {"ledger": {"module": lock_config}, "local_ledger": {"module": lock_config}}}}}}}

file(root, rcs) := {"path": sprintf("tmp/tf-policy/run/env/inputs/%s.json", [root]), "contents": {"plan_format_version": version, "resource_changes": rcs, "configuration": configuration}}

module_of := {"ci": "module.ops_ledger.module.ledger", "local": "module.ops_ledger.module.local_ledger[0]"}

bucket_name_of := {k: substring(b, count("arn:aws:s3:::"), -1) | some k, b in bucket_of}

object_lock(k, retention) := {
	"address": indexed(d.sets[k].object_lock),
	"module_address": module_of[k],
	"type": "aws_s3_bucket_object_lock_configuration",
	"change": {"actions": ["create"], "after": {"rule": [{"default_retention": [retention]}]}, "after_unknown": {"bucket": true}},
}

bucket_rc(k, name) := {
	"address": sprintf("%s.aws_s3_bucket.this", [module_of[k]]),
	"module_address": module_of[k],
	"type": "aws_s3_bucket",
	"change": {"actions": ["create"], "after": {"bucket": name}, "after_unknown": {"id": true, "arn": true}},
}

ok_retention := {"mode": "COMPLIANCE", "days": d.retention_days, "years": null}

policy_doc(address, type, statements) := {
	"address": indexed(address),
	"type": type,
	"change": {"actions": ["create"], "after": {"policy": json.marshal({"Version": "2012-10-17", "Statement": statements})}, "after_unknown": {}},
}

role(k, e, kind) := d.sets[k].roles[e][kind]

writer(k, e) := role(k, e, {"ci": "apply", "local": "break_glass"}[k])

readers(k, e) := sort([a | some kind, a in d.sets[k].roles[e]; kind != "plan"])

writers(k) := sort([a | some r in d.sets[k].roles; some kind, a in r; kind != "verify"])

if_none_match(k) := {"Sid": "DenyUnconditionalPut", "Effect": "Deny", "Principal": "*", "Action": "s3:PutObject", "Resource": objects(k), "Condition": {"Null": {"s3:if-none-match": "true"}}}

non_writer(k) := {"Sid": "DenyObjectWriteByNonWriter", "Effect": "Deny", "Principal": "*", "Action": "s3:PutObject", "Resource": objects(k), "Condition": {"ArnNotEquals": {"aws:PrincipalArn": writers(k)}}}

deletion(k) := {"Sid": "DenyObjectDeletion", "Effect": "Deny", "Principal": "*", "Action": ["s3:DeleteObject", "s3:DeleteObjectVersion"], "Resource": objects(k)}

plan_allow(e) := {"Sid": sprintf("AllowPlanWrite%s", [e]), "Effect": "Allow", "Principal": {"AWS": [role("ci", e, "plan")]}, "Action": "s3:PutObject", "Resource": sprintf("%s/%s/${aws:userid}/manifest.json", [bucket_of.ci, e])}

apply_allow(k, e) := {"Sid": sprintf("AllowApplyWrite%s", [e]), "Effect": "Allow", "Principal": {"AWS": [writer(k, e)]}, "Action": "s3:PutObject", "Resource": sprintf("%s/%s/*", [bucket_of[k], e])}

list_allow(k, e) := {"Sid": sprintf("AllowList%s", [e]), "Effect": "Allow", "Principal": {"AWS": readers(k, e)}, "Action": "s3:ListBucketVersions", "Resource": bucket_of[k], "Condition": {"StringLike": {"s3:prefix": [sprintf("%s/*", [e])]}}}

read_allow(k, e) := {"Sid": sprintf("AllowRead%s", [e]), "Effect": "Allow", "Principal": {"AWS": readers(k, e)}, "Action": "s3:GetObjectVersion", "Resource": sprintf("%s/%s/*", [bucket_of[k], e])}

allows_of("ci", e) := [plan_allow(e), apply_allow("ci", e), list_allow("ci", e), read_allow("ci", e)]

allows_of("local", e) := [apply_allow("local", e), list_allow("local", e), read_allow("local", e)]

env_writers(k, e) := sort([a | some kind, a in d.sets[k].roles[e]; kind != "verify"])

scope_deny(k, e) := {"Sid": sprintf("DenyWriteOutsideEnv%s", [e]), "Effect": "Deny", "Principal": "*", "Action": "s3:PutObject", "NotResource": sprintf("%s/%s/*", [bucket_of[k], e]), "Condition": {"ArnEquals": {"aws:PrincipalArn": env_writers(k, e)}}}

ok_statements(k) := array.concat(
	array.concat([if_none_match(k), non_writer(k), deletion(k)], [scope_deny(k, e) | some e, _ in d.sets[k].roles]),
	[s | some e, _ in d.sets[k].roles; some s in allows_of(k, e)],
)

kind_actions := {"plan": ["kms:GenerateDataKey"], "apply": ["kms:Decrypt", "kms:GenerateDataKey"], "break_glass": ["kms:Decrypt", "kms:GenerateDataKey"], "verify": "kms:Decrypt"}

key_condition(k, e) := {"StringEquals": {"kms:ViaService": "s3.ap-northeast-1.amazonaws.com"}, "StringLike": {"kms:EncryptionContext:aws:s3:arn": [sprintf("%s/%s/*", [bucket_of[k], e])]}}

key_statement(k, e, kind, actions) := {
	"Sid": sprintf("K%s%s%s", [k, e, kind]),
	"Effect": "Allow",
	"Principal": {"AWS": [role(k, e, kind)]},
	"Action": actions,
	"Resource": "*",
	"Condition": key_condition(k, e),
}

administration := {"Sid": "AccountKeyAdministration", "Effect": "Allow", "Principal": {"AWS": "arn:aws:iam::123456789012:root"}, "Action": ["kms:CreateAlias", "kms:DescribeKey", "kms:PutKeyPolicy", "kms:ScheduleKeyDeletion"], "Resource": "*"}

describe := {"Sid": "CrossAccountDescribeKey", "Effect": "Allow", "Principal": {"AWS": ["arn:aws:iam::444444444444:root"]}, "Action": "kms:DescribeKey", "Resource": "*", "Condition": {"StringEquals": {"kms:RequestAlias": "alias/tabp-log-archive-ops-ledger"}}}

ok_key("ci") := array.concat([administration, describe], [key_statement("ci", e, kind, kind_actions[kind]) | some e, r in d.sets.ci.roles; some kind, _ in r])

ok_key("local") := array.concat([administration], [key_statement("local", e, kind, kind_actions[kind]) | some e, r in d.sets.local.roles; some kind, _ in r])

rcs(cs, ck, ls, lk) := [
	object_lock("ci", ok_retention),
	object_lock("local", ok_retention),
	bucket_rc("ci", bucket_name_of.ci),
	bucket_rc("local", bucket_name_of.local),
	policy_doc(d.sets.ci.bucket_policy, "aws_s3_bucket_policy", cs),
	policy_doc(d.sets.ci.key_policy, "aws_kms_key_policy", ck),
	policy_doc(d.sets.local.bucket_policy, "aws_s3_bucket_policy", ls),
	policy_doc(d.sets.local.key_policy, "aws_kms_key_policy", lk),
]

inputs(cs, ck, ls, lk) := [file(d.root, rcs(cs, ck, ls, lk))]

ok_rcs := rcs(ok_statements("ci"), ok_key("ci"), ok_statements("local"), ok_key("local"))

ok := [file(d.root, ok_rcs)]

# 片方の組だけを差し替え、もう片方は宣言どおりにする。
with_set("ci", statements, key) := inputs(statements, key, ok_statements("local"), ok_key("local"))

with_set("local", statements, key) := inputs(ok_statements("ci"), ok_key("ci"), statements, key)

replace_sid(k, sid, s) := [x |
	some y in ok_statements(k)
	x := object.get({sid: s}, y.Sid, y)
]

without_sid(k, sid) := [s | some s in ok_statements(k); s.Sid != sid]

replace_key(k, sid, s) := [x |
	some y in ok_key(k)
	x := object.get({sid: s}, y.Sid, y)
]

# object.union は入れ子を混ぜるので、置き換えはこれで行う。
with_key(o, k, v) := object.union(object.remove(o, [k]), {k: v})

with_set_decl(k, v) := with_key(d, "sets", with_key(d.sets, k, v))

bad_statement(k, sid) := sprintf("[PLAN-OPL-04] %s: %s の Deny でない文 %s が", [path, d.sets[k].bucket_policy, sid])

shape_count(k, e, kind, n) := sprintf("[PLAN-OPL-04] %s: %s の env %s の %s の Allow が %d 件", [path, d.sets[k].bucket_policy, e, kind, n])

key_grant(k, e, kind) := sprintf("[PLAN-OPL-05] %s: %s が env %s の %s の role に", [path, d.sets[k].key_policy, e, kind])

key_bad(k, sid) := sprintf("[PLAN-OPL-05] %s: %s の文 %s が", [path, d.sets[k].key_policy, sid])

test_pass_declared_ledger if {
	count(p.deny) == 0 with input as ok
}

test_violation_root_missing if {
	fixture.has(sprintf("[PLAN-OPL-00] 入力に root %s の plan が 0 件", [d.root]), p.deny) with input as fixture.plan([object_lock("ci", ok_retention)])
}

test_violation_root_twice if {
	fixture.has(sprintf("[PLAN-OPL-00] 入力に root %s の plan が 2 件", [d.root]), p.deny) with input as array.concat(ok, ok)
}

test_violation_decl_shape if {
	ci := d.sets.ci
	lo := d.sets.local
	every decl in [
		object.remove(d, ["sets"]),
		with_key(d, "sets", {"ci": ci}),
		with_key(d, "sets", {"ci": ci, "local": lo, "other": lo}),
		with_set_decl("ci", object.remove(ci, ["roles"])),
		with_set_decl("ci", with_key(ci, "roles", {})),
		with_set_decl("ci", with_key(ci, "roles", {"dev": {"plan": role("ci", "dev", "plan"), "apply": role("ci", "dev", "apply")}})),
		with_set_decl("ci", with_key(ci, "roles", {"dev": {"plan": "x", "apply": role("ci", "dev", "apply"), "verify": role("ci", "dev", "verify")}})),
		with_set_decl("ci", with_key(ci, "roles", {"dev": {"plan": role("ci", "dev", "plan"), "apply": role("ci", "dev", "plan"), "verify": role("ci", "dev", "verify")}})),
		with_set_decl("ci", with_key(ci, "roles", {"dev": object.union(ci.roles.dev, {"break_glass": role("local", "dev", "break_glass")})})),
		with_set_decl("local", with_key(lo, "roles", {"dev": {"apply": role("local", "dev", "break_glass")}})),
		with_set_decl("local", with_key(lo, "roles", {"dev": {"break_glass": role("local", "dev", "break_glass"), "verify": role("ci", "dev", "verify")}})),
		with_set_decl("local", with_key(lo, "roles", {"dev": {"break_glass": "arn:aws:iam::444444444444:user/break-glass"}})),
		with_set_decl("local", with_key(lo, "roles", {"dev": {"break_glass": role("ci", "dev", "apply")}})),
		with_set_decl("local", with_key(lo, "bucket_policy", ci.bucket_policy)),
		with_set_decl("local", with_key(lo, "key_policy", lo.object_lock)),
		with_set_decl("local", object.union(lo, {"extra": 1})),
		object.union(d, {"retention_days": "365"}),
		object.union(d, {"root": "env-security-identity-x"}),
		object.union(d, {"extra": 1}),
	] {
		fixture.has("[PLAN-OPL-00] 宣言 ops_ledger", p.deny) with input as ok with data.policy_plan.ops_ledger as decl
	}
}

test_violation_resources_missing if {
	every k in ["ci", "local"] {
		every x in ["bucket_policy", "object_lock", "key_policy"] {
			address := d.sets[k][x]
			fixture.has(sprintf("[PLAN-OPL-00] %s: %s が 0 件", [path, address]), p.deny) with input as [file(d.root, [rc | some rc in ok_rcs; rc.address != indexed(address)])]
		}
	}
}

test_violation_resource_twice if {
	twice := array.concat(ok_rcs, [policy_doc(d.sets.local.bucket_policy, "aws_s3_bucket_policy", ok_statements("local"))])
	fixture.has(sprintf("[PLAN-OPL-00] %s: %s が 2 件", [path, d.sets.local.bucket_policy]), p.deny) with input as [file(d.root, twice)]
}

# 宣言の2つの組の address を入れ替えると、Bucket の名前と鍵の暗号化コンテキストが組の名前に合わない。
test_violation_sets_swapped if {
	swapped := with_key(d, "sets", {
		"ci": object.union(d.sets.ci, {"bucket_policy": d.sets.local.bucket_policy, "key_policy": d.sets.local.key_policy}),
		"local": object.union(d.sets.local, {"bucket_policy": d.sets.ci.bucket_policy, "key_policy": d.sets.ci.key_policy}),
	})
	msgs := p.deny with input as ok with data.policy_plan.ops_ledger as swapped
	fixture.has(sprintf("[PLAN-OPL-00] %s: %s の Resource の記録の Bucket（ops-ledger）が1つに決まりません", [path, d.sets.local.bucket_policy]), msgs)
	fixture.has(sprintf("[PLAN-OPL-00] %s: %s の Resource の記録の Bucket（ops-local）が1つに決まりません", [path, d.sets.ci.bucket_policy]), msgs)
}

test_violation_key_policies_swapped if {
	msgs := p.deny with input as inputs(ok_statements("ci"), ok_key("local"), ok_statements("local"), ok_key("ci"))
	fixture.has(key_grant("ci", "dev", "apply"), msgs)
	fixture.has(key_grant("local", "dev", "break_glass"), msgs)
	fixture.has(key_bad("ci", "Klocaldevbreak_glass"), msgs)
	fixture.has(key_bad("local", "Kcidevapply"), msgs)
}

test_violation_plan_format_version if {
	f := file(d.root, ok_rcs)
	fixture.has(sprintf("[PLAN-OPL-00] %s: plan_format_version が", [path]), p.deny) with input as [with_key(f, "contents", with_key(f.contents, "plan_format_version", "0.1"))]
}

test_violation_resource_changes_not_array if {
	f := file(d.root, ok_rcs)
	fixture.has(sprintf("[PLAN-OPL-00] %s: resource_changes が配列ではありません", [path]), p.deny) with input as [with_key(f, "contents", with_key(f.contents, "resource_changes", {}))]
}

test_violation_key_policy_not_json if {
	broken := {"address": indexed(d.sets.local.key_policy), "type": "aws_kms_key_policy", "change": {"actions": ["create"], "after": {"policy": "{"}, "after_unknown": {}}}
	others := [rc | some rc in ok_rcs; rc.address != indexed(d.sets.local.key_policy)]
	fixture.has(sprintf("[PLAN-OPL-00] %s: %s の文書が plan で決まらないか", [path, d.sets.local.key_policy]), p.deny) with input as [file(d.root, array.concat(others, [broken]))]
}

test_violation_bucket_policy_without_statement if {
	every k in ["ci", "local"] {
		fixture.has(sprintf("[PLAN-OPL-00] %s: %s の Resource の記録の Bucket", [path, d.sets[k].bucket_policy]), p.deny) with input as with_set(k, [], ok_key(k))
	}
}

test_violation_policy_unknown if {
	unknown := {"address": indexed(d.sets.local.bucket_policy), "type": "aws_s3_bucket_policy", "change": {"actions": ["create"], "after": {}, "after_unknown": {"policy": true}}}
	others := [rc | some rc in ok_rcs; rc.address != indexed(d.sets.local.bucket_policy)]
	fixture.has(sprintf("[PLAN-OPL-00] %s: %s の文書が plan で決まらないか", [path, d.sets.local.bucket_policy]), p.deny) with input as [file(d.root, array.concat(others, [unknown]))]
}

test_violation_retention_not_compliance if {
	every k in ["ci", "local"] {
		every r in [
			{"mode": "GOVERNANCE", "days": d.retention_days, "years": null},
			{"mode": "COMPLIANCE", "days": 1, "years": null},
			{"mode": "COMPLIANCE", "days": d.retention_days, "years": 1},
			{"mode": "COMPLIANCE"},
		] {
			degraded := [x | some rc in ok_rcs; x := object.get({indexed(d.sets[k].object_lock): object_lock(k, r)}, rc.address, rc)]
			fixture.has(sprintf("[PLAN-OPL-01] %s: %s の既定の保持", [path, d.sets[k].object_lock]), p.deny) with input as [file(d.root, degraded)]
		}
	}
}

test_violation_retention_degraded_only_on_local if {
	degraded := [x | some rc in ok_rcs; x := object.get({indexed(d.sets.local.object_lock): object_lock("local", {"mode": "GOVERNANCE", "days": d.retention_days, "years": null})}, rc.address, rc)]
	msgs := p.deny with input as [file(d.root, degraded)]
	msgs == {sprintf("[PLAN-OPL-01] %s: %s の既定の保持が、COMPLIANCE の %d 日（years を持たない）ではありません（plan で決まらない値も含みます）", [path, d.sets.local.object_lock, d.retention_days])}
}

test_violation_if_none_match_not_enforced if {
	every k in ["ci", "local"] {
		s := if_none_match(k)
		every statements in [
			without_sid(k, "DenyUnconditionalPut"),
			replace_sid(k, "DenyUnconditionalPut", object.union(s, {"Condition": {"Null": {"s3:if-match": "true"}}})),
			replace_sid(k, "DenyUnconditionalPut", object.union(s, {"Principal": {"AWS": writers(k)[0]}})),
			replace_sid(k, "DenyUnconditionalPut", object.union(s, {"Resource": sprintf("%s/dev/*", [bucket_of[k]])})),
			replace_sid(k, "DenyUnconditionalPut", object.union(s, {"Action": ["s3:PutObject", "s3:*"]})),
		] {
			fixture.has(sprintf("[PLAN-OPL-02] %s: %s に、すべての主体の", [path, d.sets[k].bucket_policy]), p.deny) with input as with_set(k, statements, ok_key(k))
		}
	}
}

test_violation_non_writer_not_denied if {
	every k in ["ci", "local"] {
		s := non_writer(k)
		every statements in [
			without_sid(k, "DenyObjectWriteByNonWriter"),
			replace_sid(k, "DenyObjectWriteByNonWriter", with_key(s, "Condition", {"ArnNotEquals": {"aws:PrincipalArn": array.slice(writers(k), 1, count(writers(k)))}})),
			replace_sid(k, "DenyObjectWriteByNonWriter", with_key(s, "Condition", {"ArnNotEquals": {"aws:PrincipalArn": array.concat(writers(k), [writers(k)[0]])}})),
			replace_sid(k, "DenyObjectWriteByNonWriter", with_key(s, "Condition", {"ArnNotLike": {"aws:PrincipalArn": writers(k)}})),
			replace_sid(k, "DenyObjectWriteByNonWriter", with_key(s, "Condition", {"ArnNotEquals": {"aws:PrincipalArn": writers(k)}, "Bool": {"aws:SecureTransport": "true"}})),
			replace_sid(k, "DenyObjectWriteByNonWriter", object.union(s, {"Resource": sprintf("%s/dev/*", [bucket_of[k]])})),
		] {
			fixture.has(sprintf("[PLAN-OPL-02] %s: %s に、%s への s3:PutObject を、その組の書き手の role", [path, d.sets[k].bucket_policy, objects(k)]), p.deny) with input as with_set(k, statements, ok_key(k))
		}
	}
}

# 相手の組の書き手を、書き手でない主体の拒否から外すと、その role が書ける。
test_violation_non_writer_exempts_other_set if {
	ci_exempt := with_key(non_writer("local"), "Condition", {"ArnNotEquals": {"aws:PrincipalArn": sort(array.concat(writers("local"), [role("ci", "dev", "apply")]))}})
	fixture.has(sprintf("[PLAN-OPL-02] %s: %s に、", [path, d.sets.local.bucket_policy]), p.deny) with input as with_set("local", replace_sid("local", "DenyObjectWriteByNonWriter", ci_exempt), ok_key("local"))
	bg_exempt := with_key(non_writer("ci"), "Condition", {"ArnNotEquals": {"aws:PrincipalArn": sort(array.concat(writers("ci"), [role("local", "dev", "break_glass")]))}})
	fixture.has(sprintf("[PLAN-OPL-02] %s: %s に、", [path, d.sets.ci.bucket_policy]), p.deny) with input as with_set("ci", replace_sid("ci", "DenyObjectWriteByNonWriter", bg_exempt), ok_key("ci"))
}

test_violation_deletion_not_denied if {
	every k in ["ci", "local"] {
		s := deletion(k)
		every statements in [
			without_sid(k, "DenyObjectDeletion"),
			replace_sid(k, "DenyObjectDeletion", object.union(s, {"Action": "s3:DeleteObject"})),
			replace_sid(k, "DenyObjectDeletion", object.union(s, {"Action": ["s3:DeleteObject", "s3:DeleteObjectVersion", "s3:*"]})),
			replace_sid(k, "DenyObjectDeletion", object.union(s, {"Condition": {"Bool": {"aws:SecureTransport": "false"}}})),
			replace_sid(k, "DenyObjectDeletion", object.union(s, {"Principal": {"AWS": writers(k)[0]}})),
		] {
			fixture.has(sprintf("[PLAN-OPL-03] %s: %s に", [path, d.sets[k].bucket_policy]), p.deny) with input as with_set(k, statements, ok_key(k))
		}
	}
}

test_violation_allow_outside_shapes if {
	other_account := "arn:aws:iam::999999999999:role/tabp-dev-ci-ops-plan"
	every s in [
		object.union(plan_allow("dev"), {"Resource": sprintf("%s/dev/*/manifest.json", [bucket_of.ci])}),
		object.union(plan_allow("dev"), {"Resource": sprintf("%s/stg/${aws:userid}/manifest.json", [bucket_of.ci])}),
		object.union(plan_allow("dev"), {"Action": ["s3:PutObject", "s3:GetObject"]}),
		object.union(plan_allow("dev"), {"Principal": {"AWS": [role("ci", "dev", "plan"), role("ci", "stg", "plan")]}}),
		object.union(plan_allow("dev"), {"Principal": {"AWS": [other_account]}}),
		object.union(plan_allow("dev"), {"Condition": {"StringEquals": {"s3:x-amz-acl": "private"}}}),
	] {
		fixture.has(bad_statement("ci", "AllowPlanWritedev"), p.deny) with input as with_set("ci", replace_sid("ci", "AllowPlanWritedev", s), ok_key("ci"))
	}
}

test_violation_extra_allow if {
	every k in ["ci", "local"] {
		w := writers(k)[0]
		every extra in [
			{"Sid": "X", "Effect": "Allow", "Principal": "*", "Action": "s3:PutObject", "Resource": objects(k), "Condition": {"ArnEquals": {"aws:PrincipalArn": w}}},
			{"Sid": "X", "Effect": "Allow", "Principal": {"AWS": w}, "Action": "s3:*", "Resource": objects(k)},
			{"Sid": "X", "Effect": "Allow", "Principal": {"AWS": w}, "Action": ["s3:GetObject", "s3:ListBucket"], "Resource": objects(k)},
		] {
			fixture.has(bad_statement(k, "X"), p.deny) with input as with_set(k, array.concat(ok_statements(k), [extra]), ok_key(k))
		}
	}
}

test_violation_unversioned_reads if {
	every k in ["ci", "local"] {
		every s in [
			object.union(read_allow(k, "dev"), {"Action": ["s3:GetObject", "s3:GetObjectVersion"]}),
			object.union(list_allow(k, "dev"), {"Action": ["s3:ListBucket", "s3:ListBucketVersions"]}),
		] {
			fixture.has(bad_statement(k, s.Sid), p.deny) with input as with_set(k, replace_sid(k, s.Sid, s), ok_key(k))
		}
	}
	plan_reader := object.union(read_allow("ci", "dev"), {"Principal": {"AWS": [role("ci", "dev", "plan"), role("ci", "dev", "verify")]}})
	fixture.has(bad_statement("ci", "AllowReaddev"), p.deny) with input as with_set("ci", replace_sid("ci", "AllowReaddev", plan_reader), ok_key("ci"))
}

# CI の記録の Bucket の Allow は break-glass の role を名指さない（ops-ledger/ADR-0102 決定7）。
test_violation_ci_bucket_names_break_glass if {
	every s in [
		object.union(apply_allow("ci", "dev"), {"Principal": {"AWS": sort([role("ci", "dev", "apply"), role("local", "dev", "break_glass")])}}),
		object.union(list_allow("ci", "dev"), {"Principal": {"AWS": sort(array.concat(readers("ci", "dev"), [role("local", "dev", "break_glass")]))}}),
		object.union(read_allow("ci", "dev"), {"Principal": {"AWS": sort(array.concat(readers("ci", "dev"), [role("local", "dev", "break_glass")]))}}),
	] {
		msgs := p.deny with input as with_set("ci", replace_sid("ci", s.Sid, s), ok_key("ci"))
		fixture.has(bad_statement("ci", s.Sid), msgs)
	}
}

# 手元の経路の記録の Bucket の Allow は local_writers の role だけを名指し、plan の書き手と読み手を持たない（ops-ledger/ADR-0102 決定7）。
test_violation_local_bucket_names_ci_role if {
	every s in [
		object.union(apply_allow("local", "dev"), {"Principal": {"AWS": sort([role("local", "dev", "break_glass"), role("ci", "dev", "apply")])}}),
		object.union(list_allow("local", "dev"), {"Principal": {"AWS": sort([role("local", "dev", "break_glass"), role("ci", "dev", "verify")])}}),
		object.union(read_allow("local", "dev"), {"Principal": {"AWS": sort([role("local", "dev", "break_glass"), role("ci", "dev", "verify")])}}),
	] {
		msgs := p.deny with input as with_set("local", replace_sid("local", s.Sid, s), ok_key("local"))
		fixture.has(bad_statement("local", s.Sid), msgs)
	}
}

test_violation_local_bucket_plan_write if {
	manifest := {"Sid": "AllowPlanWritedev", "Effect": "Allow", "Principal": {"AWS": [role("local", "dev", "break_glass")]}, "Action": "s3:PutObject", "Resource": sprintf("%s/dev/${aws:userid}/manifest.json", [bucket_of.local])}
	fixture.has(bad_statement("local", "AllowPlanWritedev"), p.deny) with input as with_set("local", array.concat(ok_statements("local"), [manifest]), ok_key("local"))
}

test_violation_statement_effect_neither_allow_nor_deny if {
	msgs := p.deny with input as with_set("ci", replace_sid("ci", "AllowPlanWritedev", object.union(plan_allow("dev"), {"Effect": "Audit"})), ok_key("ci"))
	fixture.has(bad_statement("ci", "AllowPlanWritedev"), msgs)
	fixture.has(shape_count("ci", "dev", "plan-write", 0), msgs)
}

test_violation_shape_missing_for_env if {
	fixture.has(shape_count("ci", "dev", "plan-write", 0), p.deny) with input as with_set("ci", without_sid("ci", "AllowPlanWritedev"), ok_key("ci"))
	fixture.has(shape_count("local", "dev", "apply-write", 0), p.deny) with input as with_set("local", without_sid("local", "AllowApplyWritedev"), ok_key("local"))
	fixture.has(shape_count("local", "dev", "read", 2), p.deny) with input as with_set("local", array.concat(ok_statements("local"), [object.union(read_allow("local", "dev"), {"Sid": "Again"})]), ok_key("local"))
}

test_violation_key_statement_outside_shape if {
	every s in [
		with_key(key_statement("ci", "dev", "plan", ["kms:GenerateDataKey"]), "Condition", key_condition("ci", "stg")),
		object.union(key_statement("ci", "dev", "plan", ["kms:GenerateDataKey"]), {"Action": ["kms:Decrypt", "kms:GenerateDataKey"]}),
		object.union(key_statement("ci", "dev", "plan", ["kms:GenerateDataKey"]), {"Principal": {"AWS": [role("ci", "dev", "plan"), role("ci", "stg", "plan")]}}),
		with_key(key_statement("ci", "dev", "plan", ["kms:GenerateDataKey"]), "Condition", {"StringLike": key_condition("ci", "dev").StringLike}),
		with_key(key_statement("ci", "dev", "plan", ["kms:GenerateDataKey"]), "Condition", {"StringEquals": key_condition("ci", "dev").StringEquals}),
	] {
		fixture.has(key_bad("ci", "Kcidevplan"), p.deny) with input as with_set("ci", ok_statements("ci"), replace_key("ci", "Kcidevplan", s))
	}
}

test_violation_key_role_missing if {
	fixture.has(key_grant("ci", "dev", "verify"), p.deny) with input as with_set("ci", ok_statements("ci"), [s | some s in ok_key("ci"); s.Sid != "Kcidevverify"])
	fixture.has(key_grant("local", "dev", "break_glass"), p.deny) with input as with_set("local", ok_statements("local"), [s | some s in ok_key("local"); s.Sid != "Klocaldevbreak_glass"])
}

test_violation_key_apply_without_decrypt if {
	fixture.has(key_grant("ci", "dev", "apply"), p.deny) with input as with_set("ci", ok_statements("ci"), replace_key("ci", "Kcidevapply", key_statement("ci", "dev", "apply", ["kms:GenerateDataKey"])))
}

test_violation_key_writer_decrypt_only if {
	msgs_ci := p.deny with input as with_set("ci", ok_statements("ci"), replace_key("ci", "Kcidevapply", key_statement("ci", "dev", "apply", ["kms:Decrypt"])))
	fixture.has(sprintf("%s、形の正しい文で許す暗号操作 [\"kms:decrypt\"]", [key_grant("ci", "dev", "apply")]), msgs_ci)
	msgs_local := p.deny with input as with_set("local", ok_statements("local"), replace_key("local", "Klocaldevbreak_glass", key_statement("local", "dev", "break_glass", ["kms:Decrypt"])))
	fixture.has(sprintf("%s、形の正しい文で許す暗号操作 [\"kms:decrypt\"]", [key_grant("local", "dev", "break_glass")]), msgs_local)
}

# 演算子を否定に反転した文は、その env の接頭辞に限らないので、形の正しい文に数えない。
test_violation_key_operator_inverted if {
	s := key_statement("ci", "dev", "verify", "kms:Decrypt")
	inverted := with_key(s, "Condition", {"StringEquals": s.Condition.StringEquals, "StringNotLike": s.Condition.StringLike})
	msgs := p.deny with input as with_set("ci", ok_statements("ci"), replace_key("ci", "Kcidevverify", inverted))
	fixture.has(key_bad("ci", "Kcidevverify"), msgs)
	fixture.has(key_grant("ci", "dev", "verify"), msgs)
}

# 別のアカウントの apply の書き手は、生成と復号を別々の文で受ける（modules/kms の CrossAccountRolesViaS3Write と Read）。
split_writer(k, kind) := [
	key_statement(k, "dev", kind, ["kms:GenerateDataKey"]),
	object.union(key_statement(k, "dev", kind, "kms:Decrypt"), {"Sid": sprintf("K%sdev%sread", [k, kind])}),
]

test_pass_key_writer_in_separate_statements if {
	count(p.deny) == 0 with input as with_set("ci", ok_statements("ci"), array.concat([s | some s in ok_key("ci"); s.Sid != "Kcidevapply"], split_writer("ci", "apply")))
	count(p.deny) == 0 with input as with_set("local", ok_statements("local"), array.concat([s | some s in ok_key("local"); s.Sid != "Klocaldevbreak_glass"], split_writer("local", "break_glass")))
}

test_violation_key_apply_decrypt_statement_extra_condition if {
	read := split_writer("ci", "apply")[1]
	extra := with_key(read, "Condition", object.union(read.Condition, {"Bool": {"aws:SecureTransport": "true"}}))
	msgs := p.deny with input as with_set("ci", ok_statements("ci"), array.concat([s | some s in ok_key("ci"); s.Sid != "Kcidevapply"], [split_writer("ci", "apply")[0], extra]))
	fixture.has(sprintf("%s、形の正しい文で許す暗号操作 [\"kms:generatedatakey\"]", [key_grant("ci", "dev", "apply")]), msgs)
}

test_violation_break_glass_key_other_env_prefix if {
	other := with_key(key_statement("local", "dev", "break_glass", ["kms:Decrypt", "kms:GenerateDataKey"]), "Condition", key_condition("local", "prd"))
	fixture.has(key_bad("local", "Klocaldevbreak_glass"), p.deny) with input as with_set("local", ok_statements("local"), replace_key("local", "Klocaldevbreak_glass", other))
}

# 鍵の暗号化コンテキストが相手の組の Bucket を名指す文は、その組の形の文に数えない。
test_violation_key_other_bucket_context if {
	every k in ["ci", "local"] {
		other := {"ci": "local", "local": "ci"}[k]
		kind := {"ci": "apply", "local": "break_glass"}[k]
		sid := sprintf("K%sdev%s", [k, kind])
		s := with_key(key_statement(k, "dev", kind, ["kms:Decrypt", "kms:GenerateDataKey"]), "Condition", key_condition(other, "dev"))
		msgs := p.deny with input as with_set(k, ok_statements(k), replace_key(k, sid, s))
		fixture.has(key_bad(k, sid), msgs)
		fixture.has(key_grant(k, "dev", kind), msgs)
	}
}

# 相手の組の role と宣言に無い主体への暗号の Allow（repository-wide/ADR-0606 決定19、ops-ledger/ADR-0201 決定2）。
test_violation_key_extra_crypto_allow if {
	ci_in_local := object.union(key_statement("local", "dev", "break_glass", ["kms:Decrypt", "kms:GenerateDataKey"]), {"Sid": "X", "Principal": {"AWS": [role("ci", "dev", "apply")]}})
	fixture.has(key_bad("local", "X"), p.deny) with input as with_set("local", ok_statements("local"), array.concat(ok_key("local"), [ci_in_local]))
	bg_in_ci := object.union(key_statement("ci", "dev", "apply", ["kms:Decrypt", "kms:GenerateDataKey"]), {"Sid": "X", "Principal": {"AWS": [role("local", "dev", "break_glass")]}})
	fixture.has(key_bad("ci", "X"), p.deny) with input as with_set("ci", ok_statements("ci"), array.concat(ok_key("ci"), [bg_in_ci]))
	every extra in [
		object.union(key_statement("ci", "dev", "verify", "kms:Decrypt"), {"Sid": "X", "Principal": {"AWS": ["arn:aws:iam::999999999999:role/other"]}}),
		object.union(key_statement("ci", "dev", "verify", "kms:Decrypt"), {"Sid": "X", "Principal": "*"}),
		{"Sid": "X", "Effect": "Allow", "Principal": {"AWS": "arn:aws:iam::123456789012:root"}, "Action": ["kms:DescribeKey", "kms:Decrypt"], "Resource": "*"},
		{"Sid": "X", "Effect": "Allow", "Principal": {"AWS": "arn:aws:iam::123456789012:root"}, "Action": "kms:*", "Resource": "*"},
		{"Sid": "X", "Effect": "Allow", "Principal": {"AWS": "arn:aws:iam::123456789012:root"}, "NotAction": "kms:PutKeyPolicy", "Resource": "*"},
	] {
		fixture.has(key_bad("ci", "X"), p.deny) with input as with_set("ci", ok_statements("ci"), array.concat(ok_key("ci"), [extra]))
	}
}

# 2つの組の Object Lock の設定の address を入れ替えると、保持の値が同じでも、それぞれが相手の組の Bucket に付く。
test_violation_object_lock_swapped if {
	swapped := with_key(d, "sets", {
		"ci": object.union(d.sets.ci, {"object_lock": d.sets.local.object_lock}),
		"local": object.union(d.sets.local, {"object_lock": d.sets.ci.object_lock}),
	})
	msgs := p.deny with input as ok with data.policy_plan.ops_ledger as swapped
	fixture.has(sprintf("[PLAN-OPL-01] %s: %s が、その組の記録の Bucket %s に付いていません", [path, d.sets.local.object_lock, bucket_name_of.ci]), msgs)
	fixture.has(sprintf("[PLAN-OPL-01] %s: %s が、その組の記録の Bucket %s に付いていません", [path, d.sets.ci.object_lock, bucket_name_of.local]), msgs)
}

lock_msg(k) := sprintf("[PLAN-OPL-01] %s: %s が、その組の記録の Bucket %s に付いていません", [path, d.sets[k].object_lock, bucket_name_of[k]])

replace_rc(address, x) := [y | some rc in ok_rcs; y := object.get({address: x}, rc.address, rc)]

test_pass_object_lock_with_known_bucket if {
	every k in ["ci", "local"] {
		known := json.patch(object_lock(k, ok_retention), [{"op": "add", "path": "/change/after/bucket", "value": bucket_name_of[k]}, {"op": "replace", "path": "/change/after_unknown", "value": {}}])
		count(p.deny) == 0 with input as [file(d.root, replace_rc(known.address, known))]
	}
}

test_violation_object_lock_on_other_bucket if {
	every k in ["ci", "local"] {
		other := {"ci": "local", "local": "ci"}[k]
		known := json.patch(object_lock(k, ok_retention), [{"op": "add", "path": "/change/after/bucket", "value": bucket_name_of[other]}, {"op": "replace", "path": "/change/after_unknown", "value": {}}])
		fixture.has(lock_msg(k), p.deny) with input as [file(d.root, replace_rc(known.address, known))]

		# 同じ module の Bucket の名前が相手の組のもの。
		b := bucket_rc(k, bucket_name_of[other])
		fixture.has(lock_msg(k), p.deny) with input as [file(d.root, replace_rc(b.address, b))]
	}
}

test_violation_object_lock_reference_unresolved if {
	every conf in [
		{"root_module": {}},
		{"root_module": {"module_calls": {"ops_ledger": {"module": {"module_calls": {"ledger": {"module": {"resources": [{"address": "aws_s3_bucket_object_lock_configuration.this", "expressions": {"bucket": {"references": ["aws_s3_bucket.other.id", "aws_s3_bucket.other"]}}}]}}}}}}}},
		{"root_module": {"module_calls": {"ops_ledger": {"module": {"module_calls": {"ledger": {"module": {"resources": [{"address": "aws_s3_bucket_object_lock_configuration.this", "expressions": {"bucket": {"references": ["aws_s3_bucket.this.id", "var.bucket"]}}}]}}}}}}}},
		{"root_module": {"module_calls": {"ops_ledger": {"module": {"module_calls": {"ledger": {"module": {"resources": [{"address": "aws_s3_bucket_object_lock_configuration.this", "expressions": {}}]}}}}}}}},
	] {
		f := file(d.root, ok_rcs)
		fixture.has(lock_msg("ci"), p.deny) with input as [with_key(f, "contents", with_key(f.contents, "configuration", conf))]
	}
	without_bucket := [rc | some rc in ok_rcs; rc.address != bucket_rc("ci", "").address]
	fixture.has(lock_msg("ci"), p.deny) with input as [file(d.root, without_bucket)]
}

scope_msg(k, e) := sprintf("[PLAN-OPL-02] %s: %s に、env %s の書き手の role", [path, d.sets[k].bucket_policy, e])

test_violation_scope_not_denied if {
	every k in ["ci", "local"] {
		s := scope_deny(k, "dev")
		every statements in [
			without_sid(k, "DenyWriteOutsideEnvdev"),
			replace_sid(k, s.Sid, object.union(s, {"NotResource": sprintf("%s/prd/*", [bucket_of[k]])})),
			replace_sid(k, s.Sid, object.union(s, {"NotResource": sprintf("%s/*", [bucket_of[k]])})),
			replace_sid(k, s.Sid, with_key(s, "Condition", {"ArnEquals": {"aws:PrincipalArn": array.slice(env_writers(k, "dev"), 1, count(env_writers(k, "dev")))}})),
			replace_sid(k, s.Sid, with_key(s, "Condition", {"ArnEquals": {"aws:PrincipalArn": array.concat(env_writers(k, "dev"), [env_writers(k, "prd")[0]])}})),
			replace_sid(k, s.Sid, with_key(s, "Condition", {"ArnLike": {"aws:PrincipalArn": env_writers(k, "dev")}})),
			replace_sid(k, s.Sid, object.union(s, {"Principal": {"AWS": env_writers(k, "dev")}})),
			replace_sid(k, s.Sid, object.union(s, {"Action": ["s3:PutObject", "s3:GetObject"]})),
			replace_sid(k, s.Sid, object.union(object.remove(s, ["NotResource"]), {"Resource": sprintf("%s/*", [bucket_of[k]])})),
		] {
			fixture.has(scope_msg(k, "dev"), p.deny) with input as with_set(k, statements, ok_key(k))
		}
	}
}

# 手元の経路の組では、CI の role を範囲の Deny の主体に混ぜても、break-glass の role を外しても落とす。
test_violation_local_scope_principals if {
	s := scope_deny("local", "dev")
	every arns in [
		[role("ci", "dev", "apply")],
		sort([role("local", "dev", "break_glass"), role("ci", "dev", "apply")]),
	] {
		fixture.has(scope_msg("local", "dev"), p.deny) with input as with_set("local", replace_sid("local", s.Sid, with_key(s, "Condition", {"ArnEquals": {"aws:PrincipalArn": arns}})), ok_key("local"))
	}
}

# env の root の入力の形（ADR-0402 決定11）。configuration を持たず、Bucket の ID を plan で与えるので、両方の Object Lock の
# 設定の bucket が決まっている。
test_pass_env_input_without_configuration if {
	known := [json.patch(object_lock(k, ok_retention), [{"op": "add", "path": "/change/after/bucket", "value": bucket_name_of[k]}, {"op": "replace", "path": "/change/after_unknown", "value": {}}]) | some k in ["ci", "local"]]
	rcs := array.concat(known, [rc | some rc in ok_rcs; rc.type != "aws_s3_bucket_object_lock_configuration"])
	f := file(d.root, rcs)
	count(p.deny) == 0 with input as [with_key(f, "contents", object.remove(f.contents, ["configuration"]))]
}
