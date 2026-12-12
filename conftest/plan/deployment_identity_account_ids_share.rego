# アカウントの ID の一覧を組織へ共有する RAM の共有への Allow の形（deployment-identity/ADR-0201 決定4、repository-wide/ADR-0301 決定11）。
# 共有の Action に当たる Allow の文は、統制の policy の作成と既存の共有の管理、統制の読み取りの policy の permission の一覧の、
# 3つの形のどれかでなければならない。同じ Action を条件なしで許す別の文や、文を別の policy へ移した形は落ちる。
package plan.deployment_identity_account_ids_share

import data.plan.lib

create_actions := {"ram:createresourceshare"}

manage_actions := {
	"ram:associateresourceshare", "ram:deleteresourceshare", "ram:disassociateresourceshare",
	"ram:tagresource", "ram:untagresource", "ram:updateresourceshare",
}

read_actions := {"ram:listresourcesharepermissions"}

share_actions := (create_actions | manage_actions) | read_actions

# 形ごとの置き場（policy の address の index を除いた末尾）。
placement := {"create": "governance", "manage": "governance", "read": "governance_read"}

# Action の pattern（wildcard を含む）が、共有の Action のどれかに当たる Allow の文。
touches(s) if {
	s.Effect == "Allow"
	some a in lib.as_array(object.get(s, "Action", []))
	some t in share_actions
	regex.match(sprintf("^%s$", [lib.iam_regex(lower(a))]), t)
}

policies contains r if {
	some r in lib.readable
	r.document.type in {"aws_iam_policy", "aws_iam_role_policy"}
}

found contains {"policy": r, "statement": s} if {
	some r in policies
	some s in lib.statements(r.body)
	touches(s)
}

# 共有の名前の project は、policy の名前の最初の - の前（<project>-<env>-ci-...）。
project(d) := split(d.change.after.name, "-")[0] if {
	is_string(d.change.after.name)
	regex.match(`^[a-z0-9]+-`, d.change.after.name)
}

# 宣言（deployment_identity.customer_managed_policies）の customer managed policy の、address の最後の名前（governance・governance_read など）。
declared := {a | some a in object.get(object.get(data.policy_plan, "deployment_identity", {}), "customer_managed_policies", [])}

kind(d) := regex.replace(lib.strip_index(d.address), `^.*\.aws_iam_policy\.`, "") if {
	d.type == "aws_iam_policy"
	lib.strip_index(d.address) in declared
}

# 期待する共有の ARN は、同じ policy の、アカウントの ID の一覧の parameter の ARN（統制の policy と読み取りの policy の両方が
# 持つ）の partition・region・アカウントから組む。共有の文の ARN だけを別の region やアカウントへ変えれば、ここと一致しない。
parameter_arns(r) := {a |
	p := project(r.document)
	some s in lib.statements(r.body)
	some a in lib.as_array(object.get(s, "Resource", []))
	regex.match(sprintf(`^arn:aws[a-z-]*:ssm:[a-z0-9-]+:[0-9]{12}:parameter/%s/organization-baseline/account-ids$`, [p]), a)
}

expected_share(r) := sprintf("arn:%s:ram:%s:%s:resource-share/*", [parts[1], parts[3], parts[4]]) if {
	arns := parameter_arns(r)
	count(arns) == 1
	some a in arns
	parts := split(a, ":")
}

actions(s) := {lower(a) | some a in lib.as_array(s.Action)}

share_resource(s, r) if {
	not s.NotResource
	lib.as_array(s.Resource) == [expected_share(r)]
}

name_condition(p) := {"StringEquals": {"ram:ResourceShareName": sprintf("%s-account-ids", [p])}}

shape(s, r) := "create" if {
	actions(s) == create_actions
	share_resource(s, r)
	object.get(s, "Condition", null) == {"Bool": {"ram:RequestedAllowsExternalPrincipals": "false"}}
}

shape(s, r) := "manage" if {
	actions(s) == manage_actions
	share_resource(s, r)
	object.get(s, "Condition", null) == name_condition(project(r.document))
}

shape(s, r) := "read" if {
	actions(s) == read_actions
	share_resource(s, r)
	object.get(s, "Condition", null) == name_condition(project(r.document))
}

placed(s, r) if placement[shape(s, r)] == kind(r.document)

deny contains msg if {
	some f in found
	not project(f.policy.document)
	msg := sprintf("[PLAN-RAMSHARE-00] %s: %s の名前から project を読めないので、共有の名前の条件を確かめられません", [f.policy.document.path, f.policy.document.address])
}

deny contains msg if {
	some f in found
	project(f.policy.document)
	not expected_share(f.policy)
	msg := sprintf("[PLAN-RAMSHARE-00] %s: %s に、共有の ARN を組む基準のアカウントの ID の一覧の parameter の ARN がちょうど1つありません", [f.policy.document.path, f.policy.document.address])
}

deny contains msg if {
	some f in found
	expected_share(f.policy)
	not placed(f.statement, f.policy)
	msg := sprintf("[PLAN-RAMSHARE-01] %s: %s の Allow の文（Sid %v）が、統制の policy の共有の作成（ram:CreateResourceShare、Bool の ram:RequestedAllowsExternalPrincipals が \"false\"）・既存の共有の管理（%v、StringEquals の ram:ResourceShareName が <project>-account-ids）、統制の読み取りの policy の permission の一覧（ram:ListResourceSharePermissions、同じ名前の条件）のどれの形でもありません。Resource は %v の1つです", [f.policy.document.path, f.policy.document.address, object.get(f.statement, "Sid", ""), sort([a | some a in manage_actions]), expected_share(f.policy)])
}

# 統制の policy は作成と管理の形を、統制の読み取りの policy は一覧の形を、それぞれ持つ（共有の文が0件でも落ちる）。
deny contains msg if {
	some r in policies
	k := kind(r.document)
	some want, where in placement
	where == k
	not has_shape(r, want)
	msg := sprintf("[PLAN-RAMSHARE-02] %s: %s に、共有の %s の形の文がありません", [r.document.path, r.document.address, want])
}

has_shape(r, want) if {
	some s in lib.statements(r.body)
	touches(s)
	shape(s, r) == want
}
