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

# 宣言した policy の型（G4 の型の欄）。
policy_types := {t | some t in object.get(org_decl, "policy_types", []); is_string(t)}

# 構造（terraform_data）の key と、その本文の policy の address（CI の権限の確かめと同じ宣言）。
structure_decl := object.get(di, "policy_structures", {})

structure_address := object.get(structure_decl, "structure", "")

structure_input := c.rc.change.after.input if {
	some c in lib.changes
	c.rc.address == structure_address
	is_object(c.rc.change.after.input)
}

# 本文が plan で決まらない policy は、構造の確定した部分を読む。決まらない Resource の要素は null で、照合から落ちる。
bodies contains {"address": r.document.address, "body": r.body} if some r in lib.readable

bodies contains {"address": address, "body": structure_input[k]} if {
	some k, cfg in object.get(structure_decl, "policies", {})
	address := object.get(cfg, "address", "")
	some d in lib.documents
	d.address == address
	lib.unknown(d)
	is_object(structure_input[k])
}

rc_of(address) := c.rc if {
	some c in lib.changes
	c.rc.address == address
}

role_name(role) := rc_of(object.get(object.get(di, role, {}), "role", "")).change.after.name

# 宣言とは独立に、plan の付与から role を引く。managed policy は排他の attachment の ARN の末尾の名前で、inline policy は
# role の名前で照らす。宣言を更新せずに別の role へ付けた policy も、その role の文書として見る。
attached(address, role) if {
	rc := rc_of(address)
	rc.type == "aws_iam_policy"
	name := rc.change.after.name
	is_string(name)
	some c in lib.changes
	c.rc.type == "aws_iam_role_policy_attachments_exclusive"
	c.rc.change.after.role_name == role_name(role)
	some a in object.get(c.rc.change.after, "policy_arns", [])
	is_string(a)
	endswith(a, concat("", [":policy/", name]))
}

attached(address, role) if {
	rc := rc_of(address)
	rc.type == "aws_iam_role_policy"
	rc.change.after.role == role_name(role)
}

doc_roles(address) := {role | some role in roles; address in role_docs(role)} | {role | some role in roles; attached(address, role)}

# role ごとの、読める文書（本文か構造）の Allow。
allows contains {"role": role, "address": b.address, "statement": s} if {
	some b in bodies
	some role in doc_roles(b.address)
	some s in lib.statements(b.body)
	s.Effect == "Allow"
}

# 例外の pattern の基準。組織の構成の policy の、型の有効化と無効化の文の Root の完全な ARN から、partition・管理
# アカウント・組織 ID・Root ID を取る。
root_anchors contains m if {
	some b in bodies
	b.address == structure_policy
	some s in lib.statements(b.body)
	s.Effect == "Allow"
	org_actions(s) == {"organizations:disablepolicytype", "organizations:enablepolicytype"}
	some r in lib.as_array(object.get(s, "Resource", []))
	is_string(r)
	m := regex.find_all_string_submatch_n(`^(arn:[a-z-]+:organizations::[0-9]{12}:)root/(o-[a-z0-9]{10,32})/r-([0-9a-z]{4,32})$`, r, 1)[0]
}

anchor := a if {
	count(root_anchors) == 1
	some a in root_anchors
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

# pattern の Resource が許される組。ARN は基準の partition・管理アカウント・組織 ID・Root ID と、宣言した型で完全に
# 決まり、可変は作った直後の ID だけ。
allowed_pattern(a, r) if {
	r == concat("", [anchor[1], "ou/", anchor[2], "/ou-", anchor[3], "-*"])
	a.role == "apply_identity_role"
	a.address == structure_policy
	org_actions(a.statement) == g1_actions
}

allowed_pattern(a, r) if {
	r == concat("", [anchor[1], "account/", anchor[2], "/*"])
	a.role == "apply_identity_role"
	a.address == structure_policy
	org_actions(a.statement) in {{"organizations:moveaccount"}, g3_actions}
}

allowed_pattern(a, r) if {
	some t in policy_types
	r == concat("", [anchor[1], "policy/", anchor[2], "/", t, "/p-*"])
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

# 例外の pattern を使うのに、その基準（Root の完全な ARN）が1つに決まらない。
deny contains msg if {
	some a in allows
	count(org_actions(a.statement)) > 0
	some r in org_resources(a.statement)
	regex.match(`[*?]`, r)
	a.address != delegated_admin_policy
	not anchor
	msg := sprintf("[PLAN-DIORG-00] %s（%s）: 例外の pattern %q の基準になる、%s の型の有効化と無効化の文の Root の完全な ARN が1つに決まりません", [a.address, a.role, r, structure_policy])
}

deny contains msg if {
	count(policy_types) == 0
	msg := "[PLAN-DIORG-00] data.policy_plan.deployment_identity.organization_policies.policy_types（G4 の型の欄）が宣言されていません"
}

# 本文が plan で決まらない組織の policy は、構造の確定した部分を読む。構造も読めなければ、検査を飛ばさずに落とす。
deny contains msg if {
	some address in [structure_policy, policies_policy]
	some d in lib.documents
	d.address == address
	lib.unknown(d)
	not address in {b.address | some b in bodies}
	msg := sprintf("[PLAN-DIORG-00] %s の本文が plan で決まらず、構造（%s）の対応する key も読めません", [address, structure_address])
}

deny contains msg if {
	structure_policy != ""
	structure_policy == policies_policy
	msg := "[PLAN-DIORG-00] organization_policies の structure と policies が同じ policy です"
}
