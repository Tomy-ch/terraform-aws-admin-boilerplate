# deployment-identity の module の中の role と inline policy の集合が、宣言 deployment_identity.module_roles と一致すること。
# env を限る規則（PLAN-INTEG-06・PLAN-CLEAN-06・PLAN-INTCFG-06）は宣言の address だけを引くので、宣言に無い address の role は
# ここが落とす。同じ resource の別の index key も別の address として見る（conftest/plan/README.md）。
package plan.deployment_identity_role_inventory

import data.plan.lib

di_decl := object.get(data.policy_plan, "deployment_identity", {})

raw := object.get(di_decl, "module_roles", null)

role_types := {"aws_iam_role", "aws_iam_role_policy"}

address_pattern := `^module\.[a-z0-9_]+(\.module\.[a-z0-9_]+)*\.(aws_iam_role|aws_iam_role_policy)\.[a-z0-9_]+(\["[a-z0-9_-]+"\])?$`

env_only_raw := object.get(raw, "env_only", null) if is_object(raw)

entries := array.concat(array.concat(raw.always, raw.with_service), [a | some _, list in env_only_raw; some a in list]) if {
	is_array(raw.always)
	is_array(raw.with_service)
	is_object(env_only_raw)
	every _, list in env_only_raw {
		is_array(list)
	}
}

well_formed if {
	is_object(raw)
	object.keys(raw) == {"always", "env_only", "with_service"}
	count(raw.always) > 0
	count(raw.with_service) > 0
	every env, list in env_only_raw {
		regex.match(`^[a-z][a-z0-9-]*$`, env)
		count(list) > 0
	}
	count(entries) == count({a | some a in entries})
	every a in entries {
		is_string(a)
		regex.match(address_pattern, a)
	}
	every a in entries {
		startswith(a, lib.di_module)
	}
	well_formed_service_read
}

# 払い出しの読み取りの policy は、module の下の aws_iam_policy の address。有無は index key を除いて照らす。
service_read := object.get(di_decl, "service_read_policy", null)

well_formed_service_read if {
	is_string(service_read)
	startswith(service_read, lib.di_module)
	regex.match(`^(module\.[a-z0-9_]+\.)+aws_iam_policy\.[a-z0-9_]+(\[[^\]]+\])?$`, service_read)
}

always := {a | some a in raw.always} if well_formed

with_service := {a | some a in raw.with_service} if well_formed

env_only[env] := {a | some a in list} if {
	well_formed
	some env, list in env_only_raw
}

declared := (always | with_service) | {a | some _, xs in env_only; some a in xs}

prefix := lib.di_module if well_formed

# 名前を address_pattern で絞らない。宣言の形を外れた名前も、宣言にないものとして数える。子 module の中も数える。
present contains {"path": c.path, "address": c.rc.address} if {
	well_formed
	some c in lib.changes
	c.rc.type in role_types
	startswith(c.rc.address, prefix)
}

present_addresses := {p.address | some p in present}

# 払い出しの role は、払い出しの読み取りの policy が在る instance にだけ在る（deployment-identity/ADR-0003 決定5・8）。
service_present if {
	some c in lib.changes
	c.rc.type == "aws_iam_policy"
	lib.strip_index(c.rc.address) == lib.strip_index(service_read)
}

instance_label := "正規の instance（管理アカウントの形）" if lib.instance_env == null

else := sprintf("env %s の instance", [lib.instance_env])

deny contains msg if {
	not well_formed
	msg := "[PLAN-RINV-00] data.policy_plan.deployment_identity.module_roles が、キー always（空でない配列）・env_only（小文字の env を key にした空でない配列の object）・with_service（空でない配列）の、aws_iam_role・aws_iam_role_policy の address（index key は1つまで）の重複のない並びを持つ object ではないか、always か with_service が空か、address が deployment_identity.module の下にないか、deployment_identity.service_read_policy が deployment_identity.module の下の aws_iam_policy の address ではありません"
}

deny contains msg if {
	some p in present
	not p.address in declared
	msg := sprintf("[PLAN-RINV-01] %s: %s が deployment_identity.module_roles の宣言にありません。role は local.roles の行として足し、宣言にも足してください", [p.path, p.address])
}

deny contains msg if {
	some a in always
	not a in present_addresses
	msg := sprintf("[PLAN-RINV-01] deployment_identity.module_roles の always の %s が入力にありません。address が変わったなら宣言を直してください", [a])
}

deny contains msg if {
	some env, xs in env_only
	env == lib.instance_env
	some a in xs
	not a in present_addresses
	msg := sprintf("[PLAN-RINV-01] deployment_identity.module_roles の env_only の %s が、env %s の instance の入力にありません", [a, env])
}

deny contains msg if {
	some env, xs in env_only
	env != lib.instance_env
	some p in present
	p.address in xs
	msg := sprintf("[PLAN-RINV-01] %s: %s は env %s に限った role の構成物です（deployment_identity.module_roles の env_only）。%sには置かないでください", [p.path, p.address, env, instance_label])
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
