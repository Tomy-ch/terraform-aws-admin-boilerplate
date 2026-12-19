package plan.deployment_identity_policy_inventory_test

import data.plan.deployment_identity_policy_inventory as p
import data.plan.fixture

g := "module.deployment_identity.module.github_oidc."

policy(name) := fixture.doc("aws_iam_policy", sprintf("%saws_iam_policy.%s", [g, name]), "policy", {"Statement": []})

declared := [sprintf("%saws_iam_policy.%s", [g, n]) | some n in ["boundary", "governance", "manage"]]

# 宣言は丸ごと差し替える（理由は lib/fixture.rego の inline_declaration）。
messages_for(rcs, d) := msgs if {
	msgs := p.deny with input as fixture.plan(rcs) with data.policy_plan as object.union(object.remove(data.policy_plan, ["deployment_identity"]), {"deployment_identity": {"customer_managed_policies": d}})
}

messages_without_declaration(rcs) := msgs if {
	msgs := p.deny with input as fixture.plan(rcs) with data.policy_plan as object.union(object.remove(data.policy_plan, ["deployment_identity"]), {"deployment_identity": object.remove(data.policy_plan.deployment_identity, ["customer_managed_policies"])})
}

with_actions(rc, actions) := object.union(rc, {"change": {"actions": actions}})

valid := [policy("boundary[\"ops-notification\"]"), policy("governance[0]"), policy("manage")]

test_pass_declared_policies_match if {
	count(messages_for(valid, declared)) == 0
}

test_pass_policy_outside_declared_module if {
	count(messages_for(array.concat(valid, [fixture.doc("aws_iam_policy", "module.ops_notification.aws_iam_policy.this", "policy", {"Statement": []})]), declared)) == 0
}

test_pass_non_policy_resource_in_declared_module if {
	others := [
		fixture.doc("aws_iam_role", sprintf("%saws_iam_role.this[\"plan\"]", [g]), "assume_role_policy", {"Statement": []}),
		fixture.doc("aws_iam_role_policy_attachment", sprintf("%saws_iam_role_policy_attachment.manage", [g]), "policy_arn", {}),
	]
	count(messages_for(array.concat(valid, others), declared)) == 0
}

test_pass_sibling_module_sharing_prefix_not_counted if {
	sibling := fixture.doc("aws_iam_policy", "module.deployment_identity.module.github_oidc_x.aws_iam_policy.y", "policy", {"Statement": []})
	count(messages_for(array.concat(valid, [sibling]), declared)) == 0
}

test_pass_replaced_policy_counted if {
	replaced := [policy("boundary[\"ops-notification\"]"), policy("governance[0]"), with_actions(policy("manage"), ["delete", "create"])]
	count(messages_for(replaced, declared)) == 0
}

test_pass_deleted_policy_not_counted if {
	deleted := object.union(policy("old"), {"change": {"actions": ["delete"]}})
	count(messages_for(array.concat(valid, [deleted]), declared)) == 0
}

test_violation_undeclared_policy if {
	fixture.has("[PLAN-CMP-01] p.json: module.deployment_identity.module.github_oidc.aws_iam_policy.extra が deployment_identity.customer_managed_policies の宣言にありません", messages_for(array.concat(valid, [policy("extra[0]")]), declared))
}

test_violation_declared_policy_missing if {
	fixture.has("[PLAN-CMP-01] deployment_identity.customer_managed_policies の module.deployment_identity.module.github_oidc.aws_iam_policy.manage が、aws_iam_policy として入力にありません", messages_for([policy("boundary[\"ops-notification\"]"), policy("governance[0]")], declared))
}

test_violation_policy_name_outside_pattern if {
	every n in ["extra-name", "Extra"] {
		fixture.has(sprintf("[PLAN-CMP-01] p.json: %saws_iam_policy.%s が deployment_identity.customer_managed_policies の宣言にありません", [g, n]), messages_for(array.concat(valid, [policy(n)]), declared))
	}
}

test_violation_empty_plan_reports_each_declared if {
	msgs := messages_for([], declared)
	every a in declared {
		fixture.has(sprintf("[PLAN-CMP-01] deployment_identity.customer_managed_policies の %s が、aws_iam_policy として入力にありません", [a]), msgs)
	}
}

test_violation_declared_policy_only_deleted if {
	rcs := [policy("boundary[\"ops-notification\"]"), policy("governance[0]"), with_actions(policy("manage"), ["delete"])]
	fixture.has(sprintf("[PLAN-CMP-01] deployment_identity.customer_managed_policies の %saws_iam_policy.manage が、aws_iam_policy として入力にありません", [g]), messages_for(rcs, declared))
}

test_violation_declaration_missing if {
	fixture.has("[PLAN-CMP-00]", messages_without_declaration(valid))
}

test_violation_declaration_duplicated if {
	fixture.has("[PLAN-CMP-00]", messages_for(valid, array.concat(declared, [declared[0]])))
}

test_violation_declaration_malformed if {
	every d in [null, [], "x", [1], [""], [sprintf("%saws_iam_policy.manage[0]", [g])], [sprintf("%saws_iam_role.manage", [g])], ["aws_iam_policy.manage"]] {
		fixture.has("[PLAN-CMP-00]", messages_for(valid, d))
	}
}

# --- env を限った policy（deployment_identity.env_only_policies）---

env_declared := array.concat(declared, [sprintf("%saws_iam_policy.security_tooling", [g])])

env_only := {"security": [sprintf("%saws_iam_policy.security_tooling[0]", [g]), sprintf("%saws_iam_policy.boundary[\"security-tooling\"]", [g])]}

env_workload := {
	"policy_3": sprintf("%saws_iam_policy.workload_3", [g]),
	"security_tooling": sprintf("%saws_iam_policy.security_tooling[0]", [g]),
	"security_tooling_read": sprintf("%saws_iam_policy.security_tooling_read[0]", [g]),
	"boundaries": {"ops-notification": sprintf("%saws_iam_policy.boundary[\"ops-notification\"]", [g]), "security-tooling": sprintf("%saws_iam_policy.boundary[\"security-tooling\"]", [g])},
}

env_decl(env_only_policies) := {"module": "module.deployment_identity.", "customer_managed_policies": env_declared, "workload": env_workload, "env_only_policies": env_only_policies}

env_messages(rcs, d, env) := msgs if {
	msgs := p.deny with input as fixture.plan(rcs) with data.policy_plan as object.union(object.remove(data.policy_plan, ["deployment_identity"]), {"deployment_identity": d}) with data.plan.lib.instance_env as env
}

security_rcs := array.concat(valid, [policy("security_tooling[0]"), policy("boundary[\"security-tooling\"]")])

test_pass_env_limited_policies_only_in_their_env if {
	count(env_messages(security_rcs, env_decl(env_only), "security")) == 0
	every env in [null, "log-archive"] {
		count(env_messages(valid, env_decl(env_only), env)) == 0
	}
}

test_violation_env_limited_policy_outside_its_env if {
	every env in [null, "log-archive"] {
		msgs := env_messages(security_rcs, env_decl(env_only), env)
		every a in env_only.security {
			fixture.has(sprintf("[PLAN-CMP-02] p.json: %s は env [\"security\"] に限った policy です", [a]), msgs)
		}
	}
}

test_violation_env_limited_policy_missing_in_its_env if {
	msgs := env_messages(valid, env_decl(env_only), "security")
	every a in env_only.security {
		fixture.has(sprintf("[PLAN-CMP-02] env security に限った policy %s（deployment_identity.env_only_policies）が、この instance の入力にありません", [a]), msgs)
	}
	fixture.has(sprintf("[PLAN-CMP-01] deployment_identity.customer_managed_policies の %saws_iam_policy.security_tooling が", [g]), msgs)
}

test_violation_env_only_declaration_malformed if {
	every v in [
		null, {}, [], "x",
		{"security": []},
		{"security": "x"},
		{"Security": env_only.security},
		{"": env_only.security},
		{"security": [1]},
		{"security": [env_only.security[0], env_only.security[0]]},
		{"security": ["module.other.aws_iam_policy.x[0]"]},
		{"security": [sprintf("%saws_iam_role.x", [g])]},
		{"security": [sprintf("%saws_iam_policy.governance[0]", [g])]},
		{"security": [env_workload.policy_3]},
		{"security": array.concat(env_only.security, [env_workload.policy_3])},
		{"security": [sprintf("%saws_iam_policy.security_tooling[1]", [g])]},
	] {
		d := object.union(env_decl(v), {"management_only_policies": [sprintf("%saws_iam_policy.governance[0]", [g])]})
		fixture.has("[PLAN-CMP-00] data.policy_plan.deployment_identity.env_only_policies が", env_messages(security_rcs, d, "security"))
	}
	not fixture.has("[PLAN-CMP-00] data.policy_plan.deployment_identity.env_only_policies", env_messages(valid, object.remove(env_decl(env_only), ["env_only_policies"]), null))
}

test_pass_audit_evidence_policy_only_in_its_env if {
	audit_only := object.union(env_only, {"log-archive": [sprintf("%saws_iam_policy.audit_evidence[0]", [g])]})
	d := object.union(env_decl(audit_only), {
		"customer_managed_policies": array.concat(env_declared, [sprintf("%saws_iam_policy.audit_evidence", [g])]),
		"workload": object.union(env_workload, {"audit_evidence": sprintf("%saws_iam_policy.audit_evidence[0]", [g])}),
	})
	count(env_messages(array.concat(valid, [policy("audit_evidence[0]")]), d, "log-archive")) == 0
	fixture.has(sprintf("[PLAN-CMP-02] p.json: %saws_iam_policy.audit_evidence[0] は env [\"log-archive\"] に限った policy です", [g]), env_messages(array.concat(valid, [policy("audit_evidence[0]")]), d, null))
	not fixture.has("[PLAN-CMP-00] data.policy_plan.deployment_identity.env_only_policies", env_messages(valid, d, null))
}

# 型の免除は、その型の env を限った address がすべて外れるときだけ。ops-notification の boundary は env によらず求める。
test_violation_shared_type_still_required_outside_env if {
	without_ops := [r | some r in valid; r.address != sprintf("%saws_iam_policy.boundary[\"ops-notification\"]", [g])]
	every env in [null, "log-archive"] {
		fixture.has(sprintf("[PLAN-CMP-01] deployment_identity.customer_managed_policies の %saws_iam_policy.boundary が、aws_iam_policy として入力にありません", [g]), env_messages(without_ops, env_decl(env_only), env))
	}
}

# 実物の宣言（conftest/plan/decl.json）の env_only_policies が、この規則の形に収まること。宣言に policy を足して、
# env を限ってよい集合に足し忘れると、実物の plan の評価が 00 で落ちる。
test_pass_real_declaration_env_only_well_formed if {
	p.well_formed
	p.well_formed_env_only
}

test_pass_policy_limited_to_two_envs if {
	two := {"security": env_only.security, "dev": [env_only.security[0]]}
	count(env_messages(security_rcs, env_decl(two), "security")) == 0
	count(env_messages(array.concat(valid, [policy("security_tooling[0]")]), env_decl(two), "dev")) == 0
	count(env_messages(valid, env_decl(two), null)) == 0
}

test_violation_policy_limited_to_two_envs if {
	two := {"security": env_only.security, "dev": [env_only.security[0]]}
	fixture.has(sprintf("[PLAN-CMP-02] p.json: %s は env [\"dev\", \"security\"] に限った policy です", [env_only.security[0]]), env_messages(security_rcs, env_decl(two), null))
	fixture.has(sprintf("[PLAN-CMP-02] env dev に限った policy %s（deployment_identity.env_only_policies）が、この instance の入力にありません", [env_only.security[0]]), env_messages(valid, env_decl(two), "dev"))
}

image_registry_envs := ["dev", "stg", "prd"]

image_registry_only := [sprintf("%saws_iam_policy.image_registry[0]", [g]), sprintf("%saws_iam_policy.image_registry_read[0]", [g]), sprintf("%saws_iam_policy.boundary[\"image-registry\"]", [g])]

image_decl := object.union(env_decl(object.union(env_only, {env: image_registry_only | some env in image_registry_envs})), {
	"customer_managed_policies": array.concat(env_declared, [sprintf("%saws_iam_policy.image_registry", [g]), sprintf("%saws_iam_policy.image_registry_read", [g])]),
	"workload": json.patch(env_workload, [
		{"op": "add", "path": "/image_registry", "value": image_registry_only[0]},
		{"op": "add", "path": "/image_registry_read", "value": image_registry_only[1]},
		{"op": "add", "path": "/boundaries/image-registry", "value": image_registry_only[2]},
	]),
})

image_rcs := array.concat(valid, [policy("image_registry[0]"), policy("image_registry_read[0]"), policy("boundary[\"image-registry\"]")])

test_pass_image_registry_policies_only_in_their_envs if {
	every env in image_registry_envs {
		count(env_messages(image_rcs, image_decl, env)) == 0
	}
	every env in [null, "log-archive"] {
		count(env_messages(valid, image_decl, env)) == 0
	}
	count(env_messages(security_rcs, image_decl, "security")) == 0
}

test_violation_image_registry_policy_outside_its_envs if {
	every env in [null, "security", "log-archive"] {
		msgs := env_messages(image_rcs, image_decl, env)
		every a in image_registry_only {
			fixture.has(sprintf("[PLAN-CMP-02] p.json: %s は env [\"dev\", \"prd\", \"stg\"] に限った policy です", [a]), msgs)
		}
	}
}

test_violation_image_registry_policy_missing_in_its_envs if {
	every env in image_registry_envs {
		msgs := env_messages(valid, image_decl, env)
		every a in image_registry_only {
			fixture.has(sprintf("[PLAN-CMP-02] env %s に限った policy %s（deployment_identity.env_only_policies）が、この instance の入力にありません", [env, a]), msgs)
		}
	}
}

# image-registry の key を env を限ってよい address に数えないと、env_only_policies の宣言が形の誤りになる。
test_violation_image_registry_env_only_without_workload_key if {
	d := json.patch(image_decl, [{"op": "remove", "path": "/workload/image_registry_read"}])
	fixture.has("[PLAN-CMP-00] data.policy_plan.deployment_identity.env_only_policies が", env_messages(image_rcs, d, "dev"))
}

# 払い出しの読み取りの policy は、deployment_identity.service_read_policy に宣言したときだけ env に限れる。
service_read := sprintf("%saws_iam_policy.service_read[0]", [g])

env_only_well_formed(di) if {
	p.well_formed_env_only with data.policy_plan as object.union(object.remove(data.policy_plan, ["deployment_identity"]), {"deployment_identity": di})
}

test_pass_service_read_policy_limited_to_env if {
	env_only_well_formed(object.union(data.policy_plan.deployment_identity, {"env_only_policies": {"dev": [service_read]}, "service_read_policy": service_read}))
}

test_violation_service_read_policy_undeclared if {
	not env_only_well_formed(object.union(object.remove(data.policy_plan.deployment_identity, ["service_read_policy"]), {"env_only_policies": {"dev": [service_read]}}))
}

# 払い出しの CI の boundary も、deployment_identity.service_boundary_policies に宣言したときだけ env に限れる。
service_boundary := sprintf("%saws_iam_policy.service_boundary[\"backend\"]", [g])

service_boundaries := [sprintf("%saws_iam_policy.service_boundary[\"%s\"]", [g, r]) | some r in ["plan", "backend", "resource", "unlock"]]

test_pass_service_boundary_policy_limited_to_env if {
	env_only_well_formed(object.union(data.policy_plan.deployment_identity, {"env_only_policies": {"dev": [service_boundary]}, "service_boundary_policies": service_boundaries}))
}

test_violation_service_boundary_policy_undeclared if {
	not env_only_well_formed(object.union(object.remove(data.policy_plan.deployment_identity, ["service_boundary_policies"]), {"env_only_policies": {"dev": [service_boundary]}}))
}

test_violation_service_read_policy_other_address if {
	not env_only_well_formed(object.union(data.policy_plan.deployment_identity, {"env_only_policies": {"dev": [sprintf("%saws_iam_policy.manage", [g])]}, "service_read_policy": service_read}))
}

service_boundary_decl := object.union(env_decl({"dev": service_boundaries}), {
	"customer_managed_policies": array.concat(declared, [sprintf("%saws_iam_policy.service_boundary", [g])]),
	"service_boundary_policies": service_boundaries,
})

service_boundary_rcs := array.concat(valid, [policy(sprintf("service_boundary[\"%s\"]", [r])) | some r in ["plan", "backend", "resource", "unlock"]])

test_pass_service_boundaries_in_their_env if {
	count(env_messages(service_boundary_rcs, service_boundary_decl, "dev")) == 0
}

test_violation_service_boundary_missing_in_its_env if {
	count(service_boundaries) == 4
	every missing in service_boundaries {
		rcs := [x | some x in service_boundary_rcs; x.address != missing]
		fixture.has(sprintf("[PLAN-CMP-02] env dev に限った policy %s（deployment_identity.env_only_policies）が、この instance の入力にありません", [missing]), env_messages(rcs, service_boundary_decl, "dev"))
	}
}

test_violation_service_boundary_outside_its_env if {
	fixture.has(sprintf("[PLAN-CMP-02] p.json: %s は env [\"dev\"] に限った policy です", [service_boundaries[0]]), env_messages(service_boundary_rcs, service_boundary_decl, "security"))
}

test_violation_service_boundary_from_other_module if {
	other := "module.deployment_identity.module.other.aws_iam_policy.service_boundary[\"plan\"]"
	not env_only_well_formed(object.union(data.policy_plan.deployment_identity, {"env_only_policies": {"dev": [other]}, "service_boundary_policies": [other]}))
}

# image-registry の論理名ごとの boundary の書き込みと読み取りの policy と、対の文の頁は、image_registry_boundary_policies と
# workload.image_registry_roles に宣言したときだけ env に限れる（deployment-identity/ADR-0201 決定14・17・21）。
manage_2 := sprintf("%saws_iam_policy.manage_2[0]", [g])

boundary_read := sprintf("%saws_iam_policy.boundary_read[0]", [g])

roles_pages := [sprintf("%saws_iam_policy.image_registry_roles[\"%s\"]", [g, k]) | some k in ["roles", "roles-2", "roles-3"]]

roles_decl := object.union(env_decl({"dev": [manage_2, boundary_read, roles_pages[0]]}), {
	"customer_managed_policies": array.concat(declared, [sprintf("%saws_iam_policy.%s", [g, n]) | some n in ["boundary_read", "image_registry_roles", "manage_2"]]),
	"image_registry_boundary_policies": {"manage": manage_2, "read": boundary_read},
	"workload": object.union(env_workload, {"image_registry_roles": roles_pages}),
})

roles_rcs := array.concat(valid, [policy("manage_2[0]"), policy("boundary_read[0]"), policy("image_registry_roles[\"roles\"]")])

# 2枚目と3枚目の頁は無くてよく、ほかの env では3つの型ごと無くてよい。
test_pass_image_registry_boundary_policies_limited_to_env if {
	count(env_messages(roles_rcs, roles_decl, "dev")) == 0
	count(env_messages(valid, roles_decl, "security")) == 0
}

test_violation_image_registry_boundary_policies_outside_env if {
	msgs := env_messages(roles_rcs, roles_decl, "security")
	every a in [manage_2, boundary_read, roles_pages[0]] {
		fixture.has(sprintf("[PLAN-CMP-02] p.json: %s は env [\"dev\"] に限った policy です", [a]), msgs)
	}
}

test_violation_image_registry_boundary_policies_undeclared if {
	not env_only_well_formed(object.union(object.remove(data.policy_plan.deployment_identity, ["image_registry_boundary_policies"]), {"env_only_policies": {"dev": [manage_2]}}))
}

# 2枚目からの頁は env_only_policies に載らないが、1枚目と同じ env の instance にだけ置ける。
test_violation_image_registry_roles_page_2_outside_env if {
	rcs := array.concat(valid, [policy("image_registry_roles[\"roles-2\"]")])
	fixture.has(sprintf("[PLAN-CMP-02] p.json: %s は、1枚目の頁 %s と同じ env [\"dev\"] に限った頁です", [roles_pages[1], roles_pages[0]]), env_messages(rcs, roles_decl, "security"))
	fixture.has(sprintf("[PLAN-CMP-02] p.json: %s は、1枚目の頁", [roles_pages[2]]), env_messages(array.concat(valid, [policy("image_registry_roles[\"roles-3\"]")]), roles_decl, null))
}

test_pass_image_registry_roles_page_2_in_env if {
	count(env_messages(array.concat(roles_rcs, [policy("image_registry_roles[\"roles-2\"]")]), roles_decl, "dev")) == 0
}

# 実際の宣言と同じく1枚目を3つの env に載せると、どの env でも2枚目と3枚目を置ける。
test_pass_image_registry_roles_pages_in_all_envs if {
	envs := ["dev", "stg", "prd"]
	d := object.union(roles_decl, {"env_only_policies": {e: [manage_2, boundary_read, roles_pages[0]] | some e in envs}})
	every e in envs {
		count(env_messages(array.concat(roles_rcs, [policy("image_registry_roles[\"roles-2\"]"), policy("image_registry_roles[\"roles-3\"]")]), d, e)) == 0
	}
}
