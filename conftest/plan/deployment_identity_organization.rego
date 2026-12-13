# 管理アカウントの apply-identity と plan の role に付くすべての policy の、Organizations の Allow が、決定4 の完全な
# ARN と例外表の行（G1〜G4）の組に収まり、Organizations policy の作成を許さないこと（deployment-identity/ADR-0201 決定4・13）。
# 文の Sid では見ない。
package plan.deployment_identity_organization

import data.plan.lib

di := object.get(data.policy_plan, "deployment_identity", {})

org_decl := object.get(di, "organization_policies", {})

structure_policy := object.get(org_decl, "structure", "")

policies_policy := object.get(org_decl, "policies", "")

delegated_admin_policy := object.get(org_decl, "delegated_admin", "")

role_docs(role) := {a |
	cfg := object.get(di, role, {})
	some a in array.concat([object.get(cfg, "policy", "")], object.get(cfg, "managed_policies", []))
	is_string(a)
	a != ""
}

roles := {"apply_identity_role", "plan_role"}

# role ごとの、読める文書の Allow。
allows contains {"role": role, "address": r.document.address, "statement": s} if {
	some role in roles
	some r in lib.readable
	r.document.address in role_docs(role)
	some s in lib.statements(r.body)
	s.Effect == "Allow"
}

org_action(a) if startswith(a, "organizations:")

org_actions(s) := {a | some a in lib.lower_all(object.get(s, "Action", [])); org_action(a)}

org_resources(s) := {r | some r in lib.as_array(object.get(s, "Resource", [])); contains(r, ":organizations::")}

# 与えない Action（決定3）。
forbidden := {
	"organizations:closeaccount", "organizations:removeaccountfromorganization", "organizations:deleteorganization",
	"organizations:leaveorganization", "organizations:tagresource", "organizations:untagresource",
}

g1_actions := {"organizations:describeorganizationalunit", "organizations:listaccountsforparent", "organizations:listparents", "organizations:listtagsforresource"}

g3_actions := {"organizations:describeaccount", "organizations:listparents", "organizations:listtagsforresource"}

g4_read_actions := {"organizations:describepolicy", "organizations:listtagsforresource"}

delegated_admin_actions := {"organizations:registerdelegatedadministrator", "organizations:deregisterdelegatedadministrator"}

# pattern の Resource が許される組。組織 ID は固定し、可変は作った直後の ID だけ。
allowed_pattern(a, r) if {
	regex.match(`:ou/o-[a-z0-9]{10,32}/ou-[0-9a-z]{4,32}-\*$`, r)
	a.role == "apply_identity_role"
	a.address == structure_policy
	org_actions(a.statement) == g1_actions
}

allowed_pattern(a, r) if {
	regex.match(`:account/o-[a-z0-9]{10,32}/\*$`, r)
	a.role == "apply_identity_role"
	a.address == structure_policy
	org_actions(a.statement) in {{"organizations:moveaccount"}, g3_actions}
}

allowed_pattern(a, r) if {
	regex.match(`:policy/o-[a-z0-9]{10,32}/[a-z0-9_]+/p-\*$`, r)
	a.role == "apply_identity_role"
	a.address == policies_policy
	org_actions(a.statement) == g4_read_actions
}

# 委任管理者の指定先のアカウント（決定3。群の外）。サービスの主体の条件で限る。
allowed_pattern(a, r) if {
	endswith(r, ":account/o-*/*")
	a.role == "apply_identity_role"
	a.address == delegated_admin_policy
	count(org_actions(a.statement)) > 0
	org_actions(a.statement) - delegated_admin_actions == set()
	principals := lib.as_array(object.get(object.get(a.statement, "Condition", {}), "StringEquals", {})["organizations:ServicePrincipal"])
	count(principals) > 0
	every sp in principals {
		regex.match(`^[a-z0-9.-]+\.amazonaws\.com$`, sp)
	}
}

deny contains msg if {
	count(role_docs("apply_identity_role")) == 0
	msg := "[PLAN-DIORG-00] data.policy_plan.deployment_identity.apply_identity_role（policy と managed_policies）が宣言されていません"
}

deny contains msg if {
	some k in ["structure", "policies", "delegated_admin"]
	not object.get(org_decl, k, "") in role_docs("apply_identity_role")
	msg := sprintf("[PLAN-DIORG-00] data.policy_plan.deployment_identity.organization_policies.%s が、apply-identity の role に付く policy として宣言されていません", [k])
}

deny contains msg if {
	some a in allows
	some act in lib.lower_all(object.get(a.statement, "Action", []))
	act in {"*", "organizations:*"}
	msg := sprintf("[PLAN-DIORG-01] %s（%s）: Allow の Action %q が Organizations のすべてを許します", [a.address, a.role, act])
}

deny contains msg if {
	some a in allows
	some act in org_actions(a.statement)
	act != "organizations:*"
	regex.match(`[*?]`, act)
	msg := sprintf("[PLAN-DIORG-01] %s（%s）: Organizations の Action %q に wildcard があります", [a.address, a.role, act])
}

deny contains msg if {
	some a in allows
	some act in org_actions(a.statement)
	act in forbidden
	msg := sprintf("[PLAN-DIORG-02] %s（%s）: 与えない Action %q を許しています", [a.address, a.role, act])
}

deny contains msg if {
	some a in allows
	count(org_actions(a.statement)) > 0
	some r in org_resources(a.statement)
	regex.match(`[*?]`, r)
	not allowed_pattern(a, r)
	msg := sprintf("[PLAN-DIORG-03] %s（%s）: Organizations の Allow の Resource %q は、決定4 の完全な ARN でも、例外表の行の組でもありません", [a.address, a.role, r])
}

deny contains msg if {
	some a in allows
	a.role == "plan_role"
	count(org_actions(a.statement)) > 0
	some r in org_resources(a.statement)
	regex.match(`[*?]`, r)
	msg := sprintf("[PLAN-DIORG-04] %s: plan の role の Organizations の Allow に pattern の Resource %q があります", [a.address, r])
}

# 作成の要求で評価される ARN の型と organizations:PolicyType の載り方が原文で決まらないので、Resource によらず与えない（決定4）。
deny contains msg if {
	some a in allows
	"organizations:createpolicy" in org_actions(a.statement)
	msg := sprintf("[PLAN-DIORG-05] %s（%s）: Organizations policy の作成（organizations:CreatePolicy）を許しています", [a.address, a.role])
}

deny contains msg if {
	structure_policy != ""
	structure_policy == policies_policy
	msg := "[PLAN-DIORG-00] organization_policies の structure と policies が同じ policy です"
}
