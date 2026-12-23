package plan.state_backend_bucket_test

import data.plan.fixture
import data.plan.state_backend_bucket as p

sb := "module.state_backend."

svc := "module.state_backend.module.service_backend[0]."

name := "tabp-admin-tfstate-111111111111-ap-northeast-1-an"

svc_name := "tabp-svc-dev-tfstate-111111111111-ap-northeast-1-an"

bucket_after := {"bucket": name, "object_lock_enabled": false, "force_destroy": false}

bucket_at(prefix, after, unknown) := {
	"address": sprintf("%smodule.s3.aws_s3_bucket.this", [prefix]), "type": "aws_s3_bucket",
	"change": {"actions": ["create"], "after": after, "after_unknown": object.union({"arn": true, "id": true}, unknown)},
}

bucket(after, unknown) := bucket_at(sb, after, unknown)

# 作成の plan では versioning の bucket は Bucket の id の参照で決まらず、mfa_delete は computed で決まらない。
versioning_after := {"mfa": null, "expected_bucket_owner": null, "versioning_configuration": [{"status": "Enabled"}]}

versioning_unknown := {"bucket": true, "id": true, "versioning_configuration": [{"mfa_delete": true}]}

versioning_at(prefix, after, unknown) := {
	"address": sprintf("%smodule.s3.aws_s3_bucket_versioning.this", [prefix]), "type": "aws_s3_bucket_versioning",
	"change": {"actions": ["create"], "after": after, "after_unknown": unknown},
}

versioning(after, unknown) := versioning_at(sb, after, unknown)

lock(address, after, unknown, actions) := {
	"address": address, "type": "aws_s3_bucket_object_lock_configuration",
	"change": {"actions": actions, "after": after, "after_unknown": unknown},
}

other_lock(after, unknown) := lock("module.audit_evidence.module.archive.aws_s3_bucket_object_lock_configuration.this", after, unknown, ["create"])

good := [bucket(bucket_after, {}), versioning(versioning_after, versioning_unknown)]

svc_good := [
	bucket_at(svc, object.union(bucket_after, {"bucket": svc_name}), {}),
	versioning_at(svc, versioning_after, versioning_unknown),
	{"address": sprintf("%saws_kms_key.state", [svc]), "type": "aws_kms_key", "change": {"actions": ["create"], "after": {}, "after_unknown": {}}},
]

messages(rcs) := found if {
	found := p.deny with input as fixture.plan(rcs)
}

files_messages(files) := found if {
	found := p.deny with input as files
}

said(rcs, id) if {
	some m in messages(rcs)
	startswith(m, id)
}

replace(rcs, rc) := array.concat([r | some r in rcs; r.address != rc.address], [rc])

test_pass_created_state_bucket if {
	count(messages(good)) == 0
}

test_pass_updated_state_bucket if {
	count(messages([
		object.union(bucket(bucket_after, {}), {"change": {"actions": ["no-op"]}}),
		versioning(object.union(versioning_after, {"bucket": name, "versioning_configuration": [{"status": "Enabled", "mfa_delete": "Disabled"}]}), {}),
	])) == 0
}

test_pass_provisioned_state_bucket if {
	count(messages(array.concat(good, svc_good))) == 0
}

test_pass_object_lock_of_other_bucket if {
	every rcs in [
		array.concat(good, [other_lock({"bucket": "tabp-log-archive-audit-111111111111-ap-northeast-1-an"}, {})]),
		array.concat(good, [lock(sprintf("%smodule.s3.aws_s3_bucket_object_lock_configuration.this", [sb]), {"bucket": name}, {}, ["delete"])]),
	] {
		count(messages(rcs)) == 0
	}
}

# 結合した入力では、別の root のファイルに正当な Object Lock の設定（決まらない bucket を含む）が在る。
test_pass_object_lock_in_other_file if {
	files := array.concat(fixture.plan(good), [{"path": "audit.json", "contents": {"plan_format_version": "1.2", "resource_changes": [other_lock({}, {"bucket": true})]}}])
	count(files_messages(files)) == 0
}

test_violation_object_lock_enabled if {
	every rc in [
		bucket(object.union(bucket_after, {"object_lock_enabled": true}), {}),
		bucket(object.remove(bucket_after, ["object_lock_enabled"]), {"object_lock_enabled": true}),
		bucket(object.remove(bucket_after, ["object_lock_enabled"]), {}),
		bucket(object.union(bucket_after, {"object_lock_enabled": null}), {}),
	] {
		said(replace(good, rc), "[PLAN-SBB-01]")
	}
	said(replace(array.concat(good, svc_good), bucket_at(svc, object.union(bucket_after, {"bucket": svc_name, "object_lock_enabled": true}), {})), "[PLAN-SBB-01]")
}

test_violation_object_lock_configuration if {
	addr := sprintf("%smodule.s3.aws_s3_bucket_object_lock_configuration.this", [sb])
	every rc in [
		lock(addr, {"bucket": name}, {}, ["create"]),
		lock(addr, {"bucket": name}, {}, ["delete", "create"]),
		other_lock({"bucket": name}, {}),
		other_lock({}, {"bucket": true}),
		other_lock({"bucket": null}, {}),
		lock(addr, {"bucket": name}, {}, ["update"]),
	] {
		said(array.concat(good, [rc]), "[PLAN-SBB-02]")
	}
}

test_violation_versioning if {
	every rc in [
		versioning(object.union(versioning_after, {"mfa": "arn:aws:iam::111111111111:mfa/root-account-mfa-device 123456"}), versioning_unknown),
		versioning(object.remove(versioning_after, ["mfa"]), object.union(versioning_unknown, {"mfa": true})),
		versioning(object.union(versioning_after, {"versioning_configuration": [{"status": "Enabled", "mfa_delete": "Enabled"}]}), object.remove(versioning_unknown, ["versioning_configuration"])),
		versioning(object.union(versioning_after, {"versioning_configuration": [{"status": "Suspended"}]}), versioning_unknown),
		versioning(object.union(versioning_after, {"versioning_configuration": [{}]}), {"bucket": true, "versioning_configuration": [{"status": true, "mfa_delete": true}]}),
		versioning(object.union(versioning_after, {"versioning_configuration": []}), {"bucket": true}),
		versioning(object.union(versioning_after, {"versioning_configuration": [{"status": "Enabled"}, {"status": "Enabled"}]}), {"bucket": true}),
		versioning(object.union(versioning_after, {"bucket": "tabp-admin-tfplan-111111111111-ap-northeast-1-an"}), {"versioning_configuration": [{"mfa_delete": true}]}),
	] {
		said(replace(good, rc), "[PLAN-SBB-03]")
	}
}

test_violation_versioning_missing if {
	said([bucket(bucket_after, {})], "[PLAN-SBB-03]")
	said([bucket(bucket_after, {}), versioning_at("module.state_backend.module.plan_output.", versioning_after, versioning_unknown)], "[PLAN-SBB-03]")
	said([bucket(bucket_after, {}), object.union(versioning(versioning_after, versioning_unknown), {"change": {"actions": ["delete"], "after": null}})], "[PLAN-SBB-03]")
}

test_violation_state_bucket_missing if {
	said([versioning(versioning_after, versioning_unknown)], "[PLAN-SBB-00]")
	said(array.concat(good, [svc_good[2]]), "[PLAN-SBB-00]")
	said(replace(good, bucket(object.remove(bucket_after, ["bucket"]), {"bucket": true})), "[PLAN-SBB-00]")
}

test_violation_declaration if {
	every bad in ["module.other.module.s3.aws_s3_bucket.this", "module.state_backend.module.s3.aws_s3_bucket_policy.this", 1] {
		some m in p.deny with input as fixture.plan(good)
			with data.policy_plan.state_backend.bucket as bad
		startswith(m, "[PLAN-SBB-00]")
	}
}

test_pass_provisioned_bucket_deleted_or_forgotten if {
	every actions in [["delete"], ["forget"]] {
		rc := object.union(svc_good[0], {"change": {"actions": actions, "after": null}})
		count(messages(array.concat(good, [rc, svc_good[2]]))) == 0
	}
}

test_pass_indexed_state_bucket if {
	count(messages([
		object.union(bucket(bucket_after, {}), {"address": sprintf("%smodule.s3.aws_s3_bucket.this[0]", [sb])}),
		object.union(versioning(versioning_after, versioning_unknown), {"address": sprintf("%smodule.s3.aws_s3_bucket_versioning.this[0]", [sb])}),
	])) == 0
}

test_violation_extra_versioning if {
	every rc in [
		object.union(versioning_at(sb, object.union(versioning_after, {"versioning_configuration": [{"status": "Suspended"}]}), {"bucket": true}), {"address": "module.state_backend.module.s3.aws_s3_bucket_versioning.other"}),
		object.union(versioning_at("module.extra.", object.union(versioning_after, {"bucket": name, "versioning_configuration": [{"status": "Suspended"}]}), {}), {}),
	] {
		said(array.concat(good, [rc]), "[PLAN-SBB-03]")
	}
}

test_violation_provisioned_instance_without_bucket if {
	other_key := {"address": "module.state_backend.module.service_backend[1].aws_kms_key.state", "type": "aws_kms_key", "change": {"actions": ["create"], "after": {}, "after_unknown": {}}}
	said(array.concat(array.concat(good, svc_good), [other_key]), "[PLAN-SBB-00]")
}

test_violation_empty_or_undeclared_input if {
	said([], "[PLAN-SBB-00]")
	undeclared := object.union(bucket_at("module.state_backend_extra.", bucket_after, {}), {})
	marker := {"address": "module.state_backend_extra.module.plan_output.aws_s3_bucket.this", "type": "aws_s3_bucket", "change": {"actions": ["create"], "after": {"bucket": "x"}, "after_unknown": {}}}
	said(array.concat(good, [undeclared, marker]), "[PLAN-SBB-00]")
}

# 同じ module に index key の違う Bucket と versioning の組が2つあっても、互いを余分な versioning と読まない。
pair(i, n) := [
	object.union(bucket(object.union(bucket_after, {"bucket": n}), {}), {"address": sprintf("%smodule.s3.aws_s3_bucket.this[%d]", [sb, i])}),
	object.union(versioning(object.union(versioning_after, {"bucket": n}), {"versioning_configuration": [{"mfa_delete": true}]}), {"address": sprintf("%smodule.s3.aws_s3_bucket_versioning.this[%d]", [sb, i])}),
]

test_pass_indexed_pairs_in_module if {
	count(messages(array.concat(pair(0, name), pair(1, "tabp-admin-tfstate-2")))) == 0
}

test_pass_provisioned_indexed_bucket if {
	rcs := [
		object.union(svc_good[0], {"address": sprintf("%smodule.s3.aws_s3_bucket.this[0]", [svc])}),
		object.union(svc_good[1], {"address": sprintf("%smodule.s3.aws_s3_bucket_versioning.this[0]", [svc])}),
		svc_good[2],
	]
	count(messages(array.concat(good, rcs))) == 0
}

said_with(rcs, id, text) if {
	some m in messages(rcs)
	startswith(m, id)
	contains(m, text)
}

test_violation_instances_not_built if {
	some m in p.deny with input as fixture.plan(good)
		with data.policy_plan.deployment_identity.module as "not-a-module"
	startswith(m, "[PLAN-SBB-00]")
	contains(m, "instance を組めません")
}

test_violation_bucket_change_without_after if {
	every actions in [["create"], ["update"], ["delete", "create"]] {
		rc := object.union(bucket(bucket_after, {}), {"change": {"actions": actions, "after": null}})
		said_with(replace(good, rc), "[PLAN-SBB-00]", "変更の後を object で持ちません")
	}
}

# 払い出しの宣言から外れた state Bucket の形の address は、印（plan の出力の Bucket）が無くても落とす。
test_violation_state_shaped_bucket_outside_declaration if {
	stray := bucket_at("module.state_backend.module.other_backend[0].", object.union(bucket_after, {"bucket": svc_name, "object_lock_enabled": true}), {})
	said_with(array.concat(good, [stray]), "[PLAN-SBB-00]", "当たりません")
}

test_violation_declaration_message if {
	some m in p.deny with input as fixture.plan(good)
		with data.policy_plan.state_backend.bucket as "module.state_backend.module.s3.aws_s3_bucket_policy.this"
	contains(m, "宣言 state_backend.bucket が")
}

test_pass_unknown_versioning_in_other_module if {
	other := versioning_at("module.state_backend.module.plan_output.", versioning_after, versioning_unknown)
	count(messages(array.concat(good, [other]))) == 0
}

test_violation_no_op_bucket_with_object_lock if {
	rc := object.union(bucket(object.union(bucket_after, {"object_lock_enabled": true}), {}), {"change": {"actions": ["no-op"]}})
	said_with(replace(good, rc), "[PLAN-SBB-01]", "object_lock_enabled")
}

test_violation_status_unknown if {
	every unknown in [
		{"bucket": true, "versioning_configuration": true},
		{"bucket": true, "versioning_configuration": [{"status": true}]},
	] {
		said_with(replace(good, versioning(versioning_after, unknown)), "[PLAN-SBB-03]", "status が plan で Enabled に決まりません")
	}
}

test_violation_versioning_forgotten_or_doubled if {
	forgotten := object.union(versioning(versioning_after, versioning_unknown), {"change": {"actions": ["forget"], "after": null}})
	said_with(replace(good, forgotten), "[PLAN-SBB-03]", "ちょうど1つありません")
	second := versioning(object.union(versioning_after, {"versioning_configuration": [{"status": "Enabled", "mfa_delete": "Disabled"}]}), {"bucket": true})
	said_with(array.concat(good, [second]), "[PLAN-SBB-03]", "ちょうど1つありません")
}

test_pass_object_lock_forgotten if {
	addr := sprintf("%smodule.s3.aws_s3_bucket_object_lock_configuration.this", [sb])
	count(messages(array.concat(good, [lock(addr, null, {}, ["forget"])]))) == 0
}

# 宣言したメンバーの instance は、その root のファイルに Bucket を求め、属性も見る。
member_files(member_bucket) := [
	{"path": "inputs/state-backend.json", "contents": {"plan_format_version": "1.2", "resource_changes": array.concat(good, [
		member_bucket,
		versioning_at("module.state_backend_dev.", versioning_after, versioning_unknown),
	])}},
	{"path": "inputs/deployment-identity.json", "contents": {"plan_format_version": "1.2", "resource_changes": []}},
]

test_violation_member_instance if {
	member := bucket_at("module.state_backend_dev.", object.union(bucket_after, {"bucket": "tabp-dev-tfstate", "object_lock_enabled": true}), {})
	some m in files_messages(member_files(member))
	startswith(m, "[PLAN-SBB-01]")
	contains(m, "module.state_backend_dev.")
}

# mock の plan では Bucket の id に名前と違う値が入り、versioning の bucket はその id を指す。
test_pass_versioning_points_to_bucket_id if {
	rcs := [
		bucket(object.union(bucket_after, {"id": "mock-id"}), {"id": false}),
		versioning(object.union(versioning_after, {"bucket": "mock-id"}), {"versioning_configuration": [{"mfa_delete": true}]}),
	]
	count(messages(rcs)) == 0
	said(array.concat(rcs, [lock("module.x.aws_s3_bucket_object_lock_configuration.this", {"bucket": "mock-id"}, {}, ["create"])]), "[PLAN-SBB-02]")
}
