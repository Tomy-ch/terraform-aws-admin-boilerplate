package plan.deployment_identity_role_inventory_test

import data.plan.deployment_identity_role_inventory as p
import data.plan.fixture

g := "module.deployment_identity.module.github_oidc."

role(name) := fixture.doc("aws_iam_role", sprintf("%saws_iam_role.%s", [g, name]), "assume_role_policy", {"Statement": []})

inline(name) := fixture.doc("aws_iam_role_policy", sprintf("%saws_iam_role_policy.%s", [g, name]), "policy", {"Statement": []})

service_read := fixture.doc("aws_iam_policy", sprintf("%saws_iam_policy.service_read[0]", [g]), "policy", {"Statement": []})

pairs(keys) := [x | some k in keys; some x in [role(k), inline(k)]]

valid := pairs(["apply_identity", "this[\"apply\"]", "this[\"plan\"]", "this[\"unlock\"]", "this[\"unlock_identity\"]", "this[\"ops_plan\"]", "this[\"ops_apply\"]", "this[\"ops_verify\"]"])

sandbox_roles := pairs(["this[\"cleanup\"]", "this[\"integration\"]", "this[\"integration_config\"]"])

service_pair := pairs(["service[\"backend\"]", "service[\"plan\"]", "service[\"resource\"]", "service[\"unlock\"]"])

di := data.policy_plan.deployment_identity

# 宣言は丸ごと差し替える（理由は lib/fixture.rego の inline_declaration）。
with_di(d) := object.union(object.remove(data.policy_plan, ["deployment_identity"]), {"deployment_identity": d})

messages(rcs) := msgs if {
	msgs := p.deny with input as fixture.plan(rcs)
}

messages_for(rcs, d) := msgs if {
	msgs := p.deny with input as fixture.plan(rcs) with data.policy_plan as with_di(object.union(object.remove(di, ["module_roles"]), {"module_roles": d}))
}

messages_without(rcs, keys) := msgs if {
	msgs := p.deny with input as fixture.plan(rcs) with data.policy_plan as with_di(object.remove(di, keys))
}

test_pass_declared_roles_match if {
	count(messages(valid)) == 0
}

test_pass_service_roles_with_service_read_policy if {
	count(messages(array.concat(array.concat(valid, service_pair), [service_read]))) == 0
}

test_pass_role_outside_declared_module if {
	other := fixture.doc("aws_iam_role", "module.ops_notification.aws_iam_role.this", "assume_role_policy", {"Statement": []})
	count(messages(array.concat(valid, [other]))) == 0
}

test_pass_deleted_role_not_counted if {
	deleted := object.union(role("old"), {"change": {"actions": ["delete"]}})
	count(messages(array.concat(valid, [deleted]))) == 0
}

test_pass_other_types_not_counted if {
	attachment := fixture.doc("aws_iam_role_policy_attachment", sprintf("%saws_iam_role_policy_attachment.manage", [g]), "policy_arn", {})
	count(messages(array.concat(valid, [attachment]))) == 0
}

# #1091 の負例: Config の検証の role を、名前と中身を変えずに宣言に無い address へ移した形。env に依らず落ちる。
test_violation_config_check_role_at_undeclared_address if {
	moved := [role("config_check"), inline("config_check")]
	msgs := messages(array.concat(valid, moved))
	fixture.has("[PLAN-RINV-01] p.json: module.deployment_identity.module.github_oidc.aws_iam_role.config_check が deployment_identity.module_roles の宣言にありません", msgs)
	fixture.has("[PLAN-RINV-01] p.json: module.deployment_identity.module.github_oidc.aws_iam_role_policy.config_check が deployment_identity.module_roles の宣言にありません", msgs)
	count(msgs) == 2
}

test_violation_undeclared_role_in_log_archive_instance if {
	msgs := p.deny with input as fixture.plan(array.concat(valid, [role("config_check")])) with data.plan.lib.instance_env as "log-archive"
	fixture.has("[PLAN-RINV-01] p.json: module.deployment_identity.module.github_oidc.aws_iam_role.config_check が", msgs)
}

test_violation_undeclared_role_in_child_module if {
	child := fixture.doc("aws_iam_role", "module.deployment_identity.module.service_linked_roles.aws_iam_role.x", "assume_role_policy", {"Statement": []})
	fixture.has("[PLAN-RINV-01] p.json: module.deployment_identity.module.service_linked_roles.aws_iam_role.x が", messages(array.concat(valid, [child])))
}

test_violation_undeclared_role_in_module_root if {
	top := fixture.doc("aws_iam_role", "module.deployment_identity.aws_iam_role.x", "assume_role_policy", {"Statement": []})
	fixture.has("[PLAN-RINV-01] p.json: module.deployment_identity.aws_iam_role.x が", messages(array.concat(valid, [top])))
}

test_violation_declared_always_missing if {
	msgs := messages([x | some x in valid; x != inline("apply_identity")])
	fixture.has("[PLAN-RINV-01] deployment_identity.module_roles の always の module.deployment_identity.module.github_oidc.aws_iam_role_policy.apply_identity が入力にありません", msgs)
	count(msgs) == 1
}

# 同じ resource の、宣言に無い index key の role も落ちる（env を限る規則は宣言の index key だけを引く）。
test_violation_undeclared_index_key if {
	shadow := [role("this[\"integration_shadow\"]"), inline("this[\"integration_shadow\"]")]
	msgs := p.deny with input as fixture.plan(array.concat(valid, shadow)) with data.plan.lib.instance_env as "dev"
	fixture.has("[PLAN-RINV-01] p.json: module.deployment_identity.module.github_oidc.aws_iam_role.this[\"integration_shadow\"] が deployment_identity.module_roles の宣言にありません", msgs)
	fixture.has("[PLAN-RINV-01] p.json: module.deployment_identity.module.github_oidc.aws_iam_role_policy.this[\"integration_shadow\"] が", msgs)
	count(msgs) == 2
}

test_pass_sandbox_roles_in_sandbox if {
	count(p.deny) == 0 with input as fixture.plan(array.concat(valid, sandbox_roles)) with data.plan.lib.instance_env as "sandbox"
}

test_violation_sandbox_roles_outside_sandbox if {
	every env in [null, "dev", "log-archive"] {
		msgs := p.deny with input as fixture.plan(array.concat(valid, [role("this[\"integration_config\"]")])) with data.plan.lib.instance_env as env
		fixture.has("[PLAN-RINV-01] p.json: module.deployment_identity.module.github_oidc.aws_iam_role.this[\"integration_config\"] は env sandbox に限った role の構成物です", msgs)
		count(msgs) == 1
	}
}

test_violation_sandbox_role_missing_in_sandbox if {
	msgs := p.deny with input as fixture.plan(array.concat(valid, [x | some x in sandbox_roles; x != inline("this[\"cleanup\"]")])) with data.plan.lib.instance_env as "sandbox"
	fixture.has("[PLAN-RINV-01] deployment_identity.module_roles の env_only の module.deployment_identity.module.github_oidc.aws_iam_role_policy.this[\"cleanup\"] が、env sandbox の instance の入力にありません", msgs)
	count(msgs) == 1
}

test_violation_service_roles_missing_with_service_read_policy if {
	msgs := messages(array.concat(array.concat(valid, [service_read]), [x | some x in service_pair; x != inline("service[\"plan\"]")]))
	fixture.has("[PLAN-RINV-02] 払い出しの読み取りの policy module.deployment_identity.module.github_oidc.aws_iam_policy.service_read[0] が在る instance に、deployment_identity.module_roles の with_service の module.deployment_identity.module.github_oidc.aws_iam_role_policy.service[\"plan\"] がありません", msgs)
	count(msgs) == 1
}

test_violation_service_roles_without_service_read_policy if {
	msgs := messages(array.concat(valid, [role("service[\"plan\"]"), inline("service[\"plan\"]")]))
	fixture.has("[PLAN-RINV-02] p.json: module.deployment_identity.module.github_oidc.aws_iam_role.service[\"plan\"] は払い出しの role の構成物です", msgs)
	fixture.has("[PLAN-RINV-02] p.json: module.deployment_identity.module.github_oidc.aws_iam_role_policy.service[\"plan\"] は払い出しの role の構成物です", msgs)
	count(msgs) == 2
}

shape_error := "[PLAN-RINV-00] data.policy_plan.deployment_identity.module_roles が"

# 形が崩れたら、在る role を数えずに 00 だけを返す。
only_shape_error(msgs) if {
	fixture.has(shape_error, msgs)
	count(msgs) == 1
}

test_violation_declaration_missing if {
	only_shape_error(messages_without(valid, ["module_roles"]))
}

test_violation_service_read_policy_missing if {
	only_shape_error(messages_without(valid, ["service_read_policy"]))
}

test_violation_declaration_shapes if {
	a := sprintf("%saws_iam_role.this[\"plan\"]", [g])
	b := sprintf("%saws_iam_role.apply_identity", [g])
	e := {}
	w := [sprintf("%saws_iam_role.service[\"plan\"]", [g])]
	bad := [
		"x",
		[a],
		{"always": [a], "with_service": w},
		{"always": [], "env_only": e, "with_service": w},
		{"always": [a], "env_only": e, "with_service": [a]},
		{"always": [a, a], "env_only": e, "with_service": w},
		{"always": [a], "env_only": e, "with_service": w, "extra": []},
		{"always": [a], "env_only": {"sandbox": []}, "with_service": w},
		{"always": [a], "env_only": {"Sandbox": [b]}, "with_service": w},
		{"always": [a], "env_only": {"sandbox": [a]}, "with_service": w},
		{"always": [a], "env_only": {"sandbox": b}, "with_service": w},
		{"always": [a], "env_only": [], "with_service": w},
		{"always": [concat("", [b, "[0][1]"])], "env_only": e, "with_service": w},
		{"always": [sprintf("%saws_iam_role.this[plan]", [g])], "env_only": e, "with_service": w},
		{"always": [sprintf("%saws_iam_policy.x", [g])], "env_only": e, "with_service": w},
		{"always": [a, "module.other.aws_iam_role.x"], "env_only": e, "with_service": w},
		{"always": a, "env_only": e, "with_service": w},
		{"always": [a, 1], "env_only": e, "with_service": w},
		{"always": [b], "env_only": e, "with_service": "x"},
		{"always": [a], "env_only": e, "with_service": []},
		{"always": ["module.ops_notification.aws_iam_role.this"], "env_only": e, "with_service": ["module.ops_notification.aws_iam_role_policy.this"]},
		{"always": [a, "module.ops_notification.aws_iam_role.this"], "env_only": e, "with_service": [b]},
	]
	every d in bad {
		only_shape_error(messages_for(valid, d))
	}
}

# 払い出しの読み取りの policy の宣言が address でなければ、払い出しの有無を決めずに 00 で落とす。
test_violation_service_read_policy_malformed if {
	every v in ["", "service_read", "module.ops_notification.aws_iam_policy.service_read[0]", sprintf("%saws_iam_role.service_read", [g]), "module.deployment_identity.github_oidc.aws_iam_policy.service_read[0]", 5] {
		d := object.union(object.remove(di, ["service_read_policy"]), {"service_read_policy": v})
		only_shape_error(p.deny) with input as fixture.plan(valid) with data.policy_plan as with_di(d)
	}
}

# 宣言の index key が違っても、払い出しの読み取りの policy の有無は index key を除いて照らす。
test_violation_service_roles_missing_with_unindexed_declaration if {
	d := object.union(object.remove(di, ["service_read_policy"]), {"service_read_policy": sprintf("%saws_iam_policy.service_read", [g])})
	msgs := p.deny with input as fixture.plan(array.concat(valid, [service_read])) with data.policy_plan as with_di(d)
	fixture.has("[PLAN-RINV-02] 払い出しの読み取りの policy", msgs)
}
