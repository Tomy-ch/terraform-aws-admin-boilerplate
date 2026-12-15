# deployment-identity の module の中の role と inline policy の集合が、宣言 deployment_identity.module_roles と一致すること。
# env を限る規則（PLAN-INTEG-06・PLAN-CLEAN-06・PLAN-INTCFG-06）は宣言の address だけを引くので、宣言に無い address の role は
# ここが落とす（conftest/plan/README.md）。
package plan.deployment_identity_role_inventory

import data.plan.lib

di_decl := object.get(data.policy_plan, "deployment_identity", {})

raw := object.get(di_decl, "module_roles", null)

role_types := {"aws_iam_role", "aws_iam_role_policy"}

address_pattern := `^module\.[a-z0-9_]+(\.module\.[a-z0-9_]+)*\.(aws_iam_role|aws_iam_role_policy)\.[a-z0-9_]+$`

top_module(a) := regex.find_n(`^module\.[a-z0-9_]+\.`, a, 1)[0]

entries := [a | some k in ["always", "with_service"]; some a in object.get(raw, k, [])] if is_object(raw)

well_formed if {
	is_object(raw)
	object.keys(raw) == {"always", "with_service"}
	is_array(raw.always)
	count(raw.always) > 0
	is_array(raw.with_service)
	count(entries) == count({a | some a in entries})
	every a in entries {
		is_string(a)
		regex.match(address_pattern, a)
	}
	count({top_module(a) | some a in entries}) == 1
	is_string(object.get(di_decl, "service_read_policy", null))
}

always := {a | some a in raw.always} if well_formed

with_service := {a | some a in raw.with_service} if well_formed

declared := always | with_service

prefix := top_module(raw.always[0]) if well_formed

# 名前を address_pattern で絞らない。宣言の形を外れた名前も、宣言にないものとして数える。子 module の中も数える。
present contains {"path": c.path, "address": address} if {
	well_formed
	some c in lib.changes
	c.rc.type in role_types
	startswith(c.rc.address, prefix)
	address := lib.strip_index(c.rc.address)
}

present_addresses := {p.address | some p in present}

# 払い出しの role は、払い出しの読み取りの policy が在る instance にだけ在る（deployment-identity/ADR-0003 決定5・8）。
service_present if {
	some c in lib.changes
	c.rc.type == "aws_iam_policy"
	c.rc.address == di_decl.service_read_policy
}

deny contains msg if {
	not well_formed
	msg := "[PLAN-RINV-00] data.policy_plan.deployment_identity.module_roles が、キー always（空でない）と with_service の、index key を除いた aws_iam_role・aws_iam_role_policy の address の重複のない配列を持つ object ではないか、address の一番外の module が1つではないか、deployment_identity.service_read_policy がありません"
}

deny contains msg if {
	some p in present
	not p.address in declared
	msg := sprintf("[PLAN-RINV-01] %s: %s が deployment_identity.module_roles の宣言にありません。role は local.roles の行として足し、別の address に置かないでください", [p.path, p.address])
}

deny contains msg if {
	some a in always
	not a in present_addresses
	msg := sprintf("[PLAN-RINV-01] deployment_identity.module_roles の always の %s が入力にありません。address が変わったなら宣言を直してください", [a])
}

deny contains msg if {
	service_present
	some a in with_service
	not a in present_addresses
	msg := sprintf("[PLAN-RINV-02] 払い出しの読み取りの policy %s が在る instance に、deployment_identity.module_roles の with_service の %s がありません", [di_decl.service_read_policy, a])
}

deny contains msg if {
	not service_present
	some p in present
	p.address in with_service
	msg := sprintf("[PLAN-RINV-02] %s: %s は払い出しの role の構成物です。払い出しの読み取りの policy %s が無い instance には置かないでください", [p.path, p.address, di_decl.service_read_policy])
}
