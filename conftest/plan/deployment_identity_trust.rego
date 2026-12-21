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
	some s in lib.statements(r.body)
	object.keys(object.get(s, "Condition", {})) != {"StringEquals"}
	msg := sprintf("[PLAN-TRUST-04] %s: %s の Condition の演算子が StringEquals だけではありません", [r.document.path, r.document.address])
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

# サービス基盤のリポジトリの CI の4つの role（deployment-identity/ADR-0003 決定1・2）。払い出しを持つ instance にだけ在るので、
# 在ることは PLAN-RINV-02 が見て、ここは在るものの形を上と同じ規則で見る。
service_roles := {lib.strip_index(a) |
	some a in object.get(object.get(cfg, "module_roles", {}), "with_service", [])
	regex.match(`\.aws_iam_role\.service\["[a-z]+"\]$`, a)
}

trusts contains r if {
	some r in lib.readable
	r.document.type == "aws_iam_role"
	r.document.attr == "assume_role_policy"
	lib.strip_index(r.document.address) in service_roles
}

# 役割から固定した environment（同 決定2）。backend と resource だけが apply の environment を共有し、plan と lock の解除は
# それぞれ別の environment を信頼する。
service_environment := {"plan": "plan", "backend": "apply", "resource": "apply", "unlock": "unlock"}

service_key(address) := regex.find_all_string_submatch_n(`\.aws_iam_role\.service\["([a-z]+)"\]$`, address, 1)[0][1]

deny contains msg if {
	some r in trusts
	lib.strip_index(r.document.address) in service_roles
	not service_subject_matches(r)
	msg := sprintf("[PLAN-TRUST-09] %s: %s の sub の environment が、role の name の env と役割 %s の <env>-service-%s ではありません", [r.document.path, r.document.address, service_key(r.document.address), object.get(service_environment, service_key(r.document.address), "?")])
}

service_subject_matches(r) if {
	e := service_environment[service_key(r.document.address)]
	env := service_env(r.document)
	some s in lib.statements(r.body)
	subs := lib.github_sub_values(lib.github_string_equals(s)[sprintf("%s:sub", [lib.github_issuer])])
	count(subs) > 0
	every sub in subs {
		endswith(sub, sprintf(":environment:%s-service-%s", [env, e]))
	}
}

# role の name（<project>-<env>-ci-service-<役割>）の env。決まらなければ09で落とす。
service_env(d) := m[1] if {
	name := object.get(object.get(d.change, "after", {}), "name", null)
	is_string(name)
	m := regex.find_all_string_submatch_n(`^[a-z0-9]+-([a-z0-9]+)-ci-service-[a-z]+$`, name, 1)[0]
}

# 本リポジトリの role とサービス基盤の role が、同じリポジトリを信頼しない（取り違えの検出。同 決定2）。同じ入力の中の
# 本リポジトリの role の repository_id と比べる。
deny contains msg if {
	some r in trusts
	lib.strip_index(r.document.address) in service_roles
	some s in lib.statements(r.body)
	id := lib.github_string_equals(s)[sprintf("%s:repository_id", [lib.github_issuer])]
	id in own_repository_ids(r.document.path)
	msg := sprintf("[PLAN-TRUST-10] %s: %s が、本リポジトリの role と同じ repository_id %s を信頼しています", [r.document.path, r.document.address, id])
}

own_repository_ids(path) := {id |
	some r in trusts
	r.document.path == path
	not lib.strip_index(r.document.address) in service_roles
	some s in lib.statements(r.body)
	id := lib.github_string_equals(s)[sprintf("%s:repository_id", [lib.github_issuer])]
}
