# 既に在る組織への変更で、作る OU の親と、作るか移すメンバーアカウントの置き先と移動元が plan で決まり、変更前の組織の
# 構成の policy がその完全な ARN への作成・移動を許すこと（deployment-identity/ADR-0201 決定4）。親と、その下の OU やそこへ置くアカウントは、
# 別の昇格で足す。組織を作る変更（段4 の手元の apply）は、変更前の state に組織が無いので見ない。
package plan.organization_baseline_parent

import data.plan.lib

raw_cfg := object.get(data.policy_plan, "organization_baseline", {})

cfg := raw_cfg if is_object(raw_cfg)

cfg := {} if not is_object(raw_cfg)

organization := object.get(cfg, "organization", "")

# 組織の構成の policy（deployment-identity の `-governance-5`）。
governance := object.get(cfg, "governance_policy", "")

# 変更前の state の managed resource（子の module を含む）。
prior_resources(f) := {r |
	walk(object.get(object.get(f.contents, "prior_state", {}), "values", {}), [_, r])
	is_object(r)
	is_string(object.get(r, "address", null))
	object.get(r, "mode", "") == "managed"
}

prior_org(f) := r if {
	some r in prior_resources(f)
	r.address == organization
}

prior_governance(f) := r if {
	some r in prior_resources(f)
	r.address == governance
}

prior_body(f) := json.unmarshal(prior_governance(f).values.policy) if {
	is_string(prior_governance(f).values.policy)
	json.is_valid(prior_governance(f).values.policy)
}

# 変更前の組織の構成の policy の、Action を許す条件の無い Allow の Resource。
allowed(f, action) := {res |
	some s in lib.statements(prior_body(f))
	s.Effect == "Allow"
	not s.Condition
	action in lib.lower_all(object.get(s, "Action", []))
	some res in lib.as_array(s.Resource)
}

# 親の ID から、変更前の state の組織の値で完全な ARN を組む。Root は組織の roots の ARN、OU は組織の ARN と同じ
# partition と管理アカウントの `ou/<組織 ID>/<OU の ID>`。
parent_arn(f, parent) := root.arn if {
	some root in object.get(prior_org(f).values, "roots", [])
	root.id == parent
}

parent_arn(f, parent) := concat("", [split(org_arn, ":organization/")[0], ":ou/", prior_org(f).values.id, "/", parent]) if {
	startswith(parent, "ou-")
	org_arn := prior_org(f).values.arn
	contains(org_arn, ":organization/")
}

# 宣言とは独立に、変更前の state に組織の resource が在る入力。宣言の欠落やずれで対象を失わないために見る。
existing_org_files contains f if {
	some f in input
	some r in prior_resources(f)
	r.type == "aws_organizations_organization"
}

deny contains msg if {
	some f in existing_org_files
	not prior_org(f)
	msg := sprintf("[PLAN-OBP-00] %s: 変更前の state に組織が在りますが、data.policy_plan.organization_baseline.organization（%q）の address と合いません", [f.path, organization])
}

files contains f if {
	some f in input
	prior_org(f)
}

# 組織の変更が変更前の値を持つのに、変更前の state から組織を読めなければ、親の検査の対象を失うので落とす。
deny contains msg if {
	some f in input
	some rc in object.get(f.contents, "resource_changes", [])
	is_object(rc)
	rc.address == organization
	is_object(object.get(rc.change, "before", null))
	not prior_org(f)
	msg := sprintf("[PLAN-OBP-00] %s: 組織 %s は既に在りますが、変更前の state（prior_state.values）から読めません", [f.path, organization])
}

# 変更前の組織が在るのに、変更の一覧を読めなければ、親の検査の対象を列挙できないので落とす。
deny contains msg if {
	some f in files
	not is_array(object.get(f.contents, "resource_changes", null))
	msg := sprintf("[PLAN-OBP-00] %s: 変更前の組織が在りますが、resource_changes が配列ではありません", [f.path])
}

creating(rc) if "create" in rc.change.actions

targets contains {"path": f.path, "rc": rc, "action": "organizations:createorganizationalunit"} if {
	some f in files
	some rc in f.contents.resource_changes
	rc.type == "aws_organizations_organizational_unit"
	creating(rc)
}

targets contains {"path": f.path, "rc": rc, "action": "organizations:moveaccount"} if {
	some f in files
	some rc in f.contents.resource_changes
	rc.type == "aws_organizations_account"
	creating(rc)
}

targets contains {"path": f.path, "rc": rc, "action": "organizations:moveaccount"} if {
	some f in files
	some rc in f.contents.resource_changes
	rc.type == "aws_organizations_account"
	"update" in rc.change.actions
	object.get(object.get(rc.change, "before", {}), "parent_id", null) != object.get(object.get(rc.change, "after", {}), "parent_id", null)
}

file_of(path) := f if {
	some f in files
	f.path == path
}

deny contains msg if {
	count(files) > 0
	governance == ""
	msg := "[PLAN-OBP-00] data.policy_plan.organization_baseline.governance_policy（統制の policy の address）が宣言されていません"
}

deny contains msg if {
	some f in files
	governance != ""
	some t in targets
	t.path == f.path
	not prior_body(f)
	msg := sprintf("[PLAN-OBP-00] %s: 変更前の state に、統制の policy %s の読める本文がありません", [f.path, governance])
}

deny contains msg if {
	some t in targets
	object.get(object.get(t.rc.change, "after_unknown", {}), "parent_id", false) == true
	msg := sprintf("[PLAN-OBP-01] %s: %s の親を plan で確定できません。親を先の昇格で作ってください", [t.path, t.rc.address])
}

deny contains msg if {
	some t in targets
	object.get(object.get(t.rc.change, "after_unknown", {}), "parent_id", false) != true
	not is_string(object.get(object.get(t.rc.change, "after", {}), "parent_id", null))
	msg := sprintf("[PLAN-OBP-01] %s: %s の parent_id がありません", [t.path, t.rc.address])
}

deny contains msg if {
	some t in targets
	parent := object.get(object.get(t.rc.change, "after", {}), "parent_id", null)
	is_string(parent)
	f := file_of(t.path)
	prior_body(f)
	not allowed_parent(f, t.action, parent)
	msg := sprintf("[PLAN-OBP-02] %s: %s の親 %s の完全な ARN は、変更前の組織の構成の policy の %s の Resource にありません。親を先の昇格で作ってください", [t.path, t.rc.address, parent, t.action])
}

allowed_parent(f, action, parent) if parent_arn(f, parent) in allowed(f, action)

# 移動元。既存のアカウントの移動は変更前の親、作ったアカウントは組織の Root から置き先へ移す。-governance-5 は移動元も
# 完全な ARN に限るので、移動元が変更前の policy に無ければ apply が拒まれる。
move_source(t) := object.get(object.get(t.rc.change, "before", {}), "parent_id", null) if {
	t.action == "organizations:moveaccount"
	"update" in t.rc.change.actions
}

move_source(t) := root.id if {
	t.action == "organizations:moveaccount"
	creating(t.rc)
	roots := object.get(prior_org(file_of(t.path)).values, "roots", [])
	count(roots) == 1
	some root in roots
}

has_move_source(t) if is_string(move_source(t))

deny contains msg if {
	some t in targets
	t.action == "organizations:moveaccount"
	f := file_of(t.path)
	prior_body(f)
	not has_move_source(t)
	msg := sprintf("[PLAN-OBP-03] %s: %s の移動元（変更前の親か、組織のただ1つの Root）を決められません", [t.path, t.rc.address])
}

deny contains msg if {
	some t in targets
	src := move_source(t)
	is_string(src)
	f := file_of(t.path)
	prior_body(f)
	not allowed_parent(f, t.action, src)
	msg := sprintf("[PLAN-OBP-03] %s: %s の移動元 %s の完全な ARN は、変更前の組織の構成の policy の %s の Resource にありません", [t.path, t.rc.address, src, t.action])
}
