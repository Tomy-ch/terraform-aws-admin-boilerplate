package plan.deployment_identity_role_inventory_test

import data.plan.deployment_identity_role_inventory as p
import data.plan.fixture

g := "module.deployment_identity.module.github_oidc."

role(name) := fixture.doc("aws_iam_role", sprintf("%saws_iam_role.%s", [g, name]), "assume_role_policy", {"Statement": []})

inline(name) := fixture.doc("aws_iam_role_policy", sprintf("%saws_iam_role_policy.%s", [g, name]), "policy", {"Statement": []})

service_read := fixture.doc("aws_iam_policy", sprintf("%saws_iam_policy.service_read[0]", [g]), "policy", {"Statement": []})

valid := [role("this[\"plan\"]"), role("this[\"apply\"]"), role("apply_identity"), inline("this[\"plan\"]"), inline("this[\"apply\"]"), inline("apply_identity")]

service_pair := [role("service[\"plan\"]"), inline("service[\"plan\"]")]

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
	msgs := messages([role("this[\"plan\"]"), role("apply_identity"), inline("this[\"plan\"]")])
	fixture.has("[PLAN-RINV-01] deployment_identity.module_roles の always の module.deployment_identity.module.github_oidc.aws_iam_role_policy.apply_identity が入力にありません", msgs)
	count(msgs) == 1
}

test_violation_service_roles_missing_with_service_read_policy if {
	msgs := messages(array.concat(valid, [service_read, role("service[\"plan\"]")]))
	fixture.has("[PLAN-RINV-02] 払い出しの読み取りの policy module.deployment_identity.module.github_oidc.aws_iam_policy.service_read[0] が在る instance に、deployment_identity.module_roles の with_service の module.deployment_identity.module.github_oidc.aws_iam_role_policy.service がありません", msgs)
	count(msgs) == 1
}

test_violation_service_roles_without_service_read_policy if {
	msgs := messages(array.concat(valid, service_pair))
	fixture.has("[PLAN-RINV-02] p.json: module.deployment_identity.module.github_oidc.aws_iam_role.service は払い出しの role の構成物です", msgs)
	fixture.has("[PLAN-RINV-02] p.json: module.deployment_identity.module.github_oidc.aws_iam_role_policy.service は払い出しの role の構成物です", msgs)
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
	a := sprintf("%saws_iam_role.this", [g])
	b := sprintf("%saws_iam_role.apply_identity", [g])
	bad := [
		"x",
		[a],
		{"always": [a]},
		{"always": [], "with_service": []},
		{"always": [a], "with_service": [a]},
		{"always": [a, a], "with_service": []},
		{"always": [a], "with_service": [], "extra": []},
		{"always": [concat("", [a, "[\"plan\"]"])], "with_service": []},
		{"always": [sprintf("%saws_iam_policy.x", [g])], "with_service": []},
		{"always": [a, "module.other.aws_iam_role.x"], "with_service": []},
		{"always": a, "with_service": []},
		{"always": [a, 1], "with_service": []},
		{"always": [b], "with_service": "x"},
	]
	every d in bad {
		only_shape_error(messages_for(valid, d))
	}
}
