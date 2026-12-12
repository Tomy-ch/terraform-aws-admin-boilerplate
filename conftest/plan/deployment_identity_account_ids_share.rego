# アカウントの ID の一覧を組織へ共有する RAM の共有への Allow の形（deployment-identity/ADR-0201 決定4、repository-wide/ADR-0301 決定11）。
# 共有の Action に当たる Allow の文は、作成・既存の共有の管理・permission の一覧の3つの形のどれかでなければならない。同じ Action を
# 条件なしで許す別の文を足すと、その文がどの形にも当たらないので落ちる。
package plan.deployment_identity_account_ids_share

import data.plan.lib

create_actions := {"ram:createresourceshare"}

manage_actions := {
	"ram:associateresourceshare", "ram:deleteresourceshare", "ram:disassociateresourceshare",
	"ram:tagresource", "ram:untagresource", "ram:updateresourceshare",
}

read_actions := {"ram:listresourcesharepermissions"}

share_actions := (create_actions | manage_actions) | read_actions

# Action の pattern（wildcard を含む）が、共有の Action のどれかに当たる Allow の文。
touches(s) if {
	s.Effect == "Allow"
	some a in lib.as_array(object.get(s, "Action", []))
	some t in share_actions
	regex.match(sprintf("^%s$", [lib.iam_regex(lower(a))]), t)
}

found contains {"document": r.document, "statement": s} if {
	some r in lib.readable
	r.document.type in {"aws_iam_policy", "aws_iam_role_policy"}
	some s in lib.statements(r.body)
	touches(s)
}

# 共有の名前の project は、policy の名前の最初の - の前（<project>-<env>-ci-...）。
project(d) := split(d.change.after.name, "-")[0] if {
	is_string(d.change.after.name)
	regex.match(`^[a-z0-9]+-`, d.change.after.name)
}

actions(s) := {lower(a) | some a in lib.as_array(s.Action)}

# 1つの Resource で、partition・region・アカウントに wildcard を持たない、その region の共有の pattern。
share_resource(s) if {
	not s.NotResource
	rs := lib.as_array(s.Resource)
	count(rs) == 1
	regex.match(`^arn:aws[a-z-]*:ram:[a-z]{2}(-[a-z]+)+-[0-9]+:[0-9]{12}:resource-share/\*$`, rs[0])
}

name_condition(p) := {"StringEquals": {"ram:ResourceShareName": sprintf("%s-account-ids", [p])}}

shape(s, _) := "create" if {
	actions(s) == create_actions
	share_resource(s)
	object.get(s, "Condition", null) == {"Bool": {"ram:RequestedAllowsExternalPrincipals": "false"}}
}

shape(s, p) := "manage" if {
	actions(s) == manage_actions
	share_resource(s)
	object.get(s, "Condition", null) == name_condition(p)
}

shape(s, p) := "read" if {
	actions(s) == read_actions
	share_resource(s)
	object.get(s, "Condition", null) == name_condition(p)
}

deny contains msg if {
	some f in found
	not project(f.document)
	msg := sprintf("[PLAN-RAMSHARE-00] %s: %s の名前から project を読めないので、共有の名前の条件を確かめられません", [f.document.path, f.document.address])
}

deny contains msg if {
	some f in found
	p := project(f.document)
	not shape(f.statement, p)
	msg := sprintf("[PLAN-RAMSHARE-01] %s: %s の Allow の文（Sid %v）が、共有の作成（ram:CreateResourceShare、Bool の ram:RequestedAllowsExternalPrincipals が \"false\"）・既存の共有の管理（%v、StringEquals の ram:ResourceShareName が %s-account-ids）・permission の一覧（ram:ListResourceSharePermissions、同じ名前の条件）のどれの形でもありません。Resource はその region の resource-share/* の1つです", [f.document.path, f.document.address, object.get(f.statement, "Sid", ""), sort([a | some a in manage_actions]), p])
}

# 共有の文を持つ入力は、3つの形をすべて持つ。
deny contains msg if {
	some path in {f.document.path | some f in found}
	present := {shape(f.statement, project(f.document)) | some f in found; f.document.path == path}
	some want in {"create", "manage", "read"}
	not want in present
	msg := sprintf("[PLAN-RAMSHARE-02] %s: 共有の文に、%s の形の文がありません", [path, want])
}
