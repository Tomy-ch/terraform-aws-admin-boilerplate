# deployment-identity の CI role の信頼条件の形（ADR-0602 決定14・15、deployment-identity/ADR-0101 決定1-2）。
# 値は入力ごとに変わるので持たない。どの root のどの入力でも成り立つべき形だけを見る。
package plan.deployment_identity_trust

import data.plan.lib

cfg := data.policy_plan.deployment_identity

trusts contains r if {
	some r in lib.readable
	r.document.type == "aws_iam_role"
	r.document.attr == "assume_role_policy"
	lib.strip_index(r.document.address) in cfg.roles
}

deny contains msg if {
	some role in cfg.roles
	count({d | some d in lib.documents; d.type == "aws_iam_role"; lib.strip_index(d.address) == role}) == 0
	msg := sprintf("[PLAN-TRUST-00] 信頼条件の対象 %s が入力にありません。address が変わったなら data.policy_plan.deployment_identity を直してください", [role])
}

deny contains msg if {
	some r in trusts
	count(lib.statements(r.body)) != 1
	msg := sprintf("[PLAN-TRUST-01] %s: %s の信頼条件は statement を1つだけ持ちます", [r.document.path, r.document.address])
}

deny contains msg if {
	some r in trusts
	some s in lib.statements(r.body)
	not lib.github_allow_web_identity(s)
	msg := sprintf("[PLAN-TRUST-02] %s: %s の信頼条件が Allow の sts:AssumeRoleWithWebIdentity だけではありません", [r.document.path, r.document.address])
}

deny contains msg if {
	some r in trusts
	some s in lib.statements(r.body)
	not federated_by_provider(r.document.path, s)
	msg := sprintf("[PLAN-TRUST-03] %s: %s の Principal が同じ module の OIDC provider の Federated ではありません", [r.document.path, r.document.address])
}

deny contains msg if {
	some r in trusts
	not ops_plan_trust(r)
	some s in lib.statements(r.body)
	object.keys(object.get(s, "Condition", {})) != {"StringEquals"}
	msg := sprintf("[PLAN-TRUST-04] %s: %s の Condition の演算子が StringEquals だけではありません", [r.document.path, r.document.address])
}

# ops-plan の role は、session の名前（aws:userid の後半で、manifest の key に入る）を ops-migrate の実行 ID の形（英小文字・
# 数字・ハイフン。ハイフンで始まらない）に限る（deployment-identity/ADR-0201 決定27）。StringLike は文字の集合を書けないので、
# STS が session の名前に許す文字のうち実行 ID に無い文字と、先頭のハイフンを StringNotLike で拒む形を求める。
ops_plan_role := object.get(object.get(object.get(object.get(cfg, "ops_roles", {}), "roles", {}), "ops_plan", {}), "role", null)

ops_plan_trust(r) if r.document.address == ops_plan_role

session_name_rejects := {v |
	some v in array.concat(["-*"], [sprintf("*%s*", [c]) | some c in split("ABCDEFGHIJKLMNOPQRSTUVWXYZ+=,.@_", "")])
}

session_name_limited(s) if {
	object.keys(object.get(s, "Condition", {})) == {"StringEquals", "StringNotLike"}
	object.keys(s.Condition.StringNotLike) == {"sts:RoleSessionName"}
	vs := s.Condition.StringNotLike["sts:RoleSessionName"]
	is_array(vs)
	count(vs) == count(session_name_rejects)
	{v | some v in vs} == session_name_rejects
}

deny contains msg if {
	some r in trusts
	ops_plan_trust(r)
	some s in lib.statements(r.body)
	not session_name_limited(s)
	msg := sprintf("[PLAN-TRUST-09] %s: %s の Condition が、StringEquals と、sts:RoleSessionName を実行 ID の形に限る StringNotLike（%v）だけではありません", [r.document.path, r.document.address, sort(session_name_rejects)])
}

deny contains msg if {
	some r in trusts
	some s in lib.statements(r.body)
	object.keys(lib.github_string_equals(s)) != lib.github_required_keys
	msg := sprintf("[PLAN-TRUST-05] %s: %s の StringEquals のキーが %v と一致しません", [r.document.path, r.document.address, lib.github_required_keys])
}

# sub だけは、改名の間に同じ ID の新旧2つの名前の値を持てる（deployment-identity/ADR-0101 決定8）。
deny contains msg if {
	some r in trusts
	some s in lib.statements(r.body)
	some k, v in lib.github_string_equals(s)
	not trust_value_literal(k, v)
	msg := sprintf("[PLAN-TRUST-06] %s: %s の %s が1つの値（sub は名前だけが違う2つの値でもよい）ではないか、ワイルドカード（* ?）を含みます", [r.document.path, r.document.address, k])
}

trust_value_literal(k, v) if {
	k != sprintf("%s:sub", [lib.github_issuer])
	lib.github_single_literal(v)
}

trust_value_literal(k, v) if {
	k == sprintf("%s:sub", [lib.github_issuer])
	lib.github_sub_literal(v)
}

deny contains msg if {
	some r in trusts
	some s in lib.statements(r.body)
	not lib.github_aud_is_sts(lib.github_string_equals(s))
	msg := sprintf("[PLAN-TRUST-07] %s: %s の aud が sts.amazonaws.com ではありません", [r.document.path, r.document.address])
}

deny contains msg if {
	some r in trusts
	some s in lib.statements(r.body)
	not lib.github_subs_consistent(lib.github_string_equals(s))
	msg := sprintf("[PLAN-TRUST-08] %s: %s の sub が environment の不変形式でないか、repository_id / repository_owner_id と一致しません", [r.document.path, r.document.address])
}

federated_by_provider(path, s) if {
	some c in lib.changes
	c.path == path
	lib.strip_index(c.rc.address) == cfg.oidc_provider
	is_string(c.rc.change.after.arn)
	s.Principal == {"Federated": c.rc.change.after.arn}
}
