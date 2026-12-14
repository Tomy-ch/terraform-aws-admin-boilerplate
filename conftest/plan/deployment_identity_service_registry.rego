# サービス基盤の CI の plan と資源の role の inline policy と boundary の、新規作成用の repository の権限を、所有の tag の対で
# 限っていることを見る（deployment-identity/ADR-0003 決定4・5・7）。
package plan.deployment_identity_service_registry

import data.plan.lib

service_address(a) if regex.match(`^module\.deployment_identity[a-z_]*\.module\.github_oidc\.aws_iam_(role_policy\.service|policy\.service_boundary)\["(plan|resource)"\]$`, a)

resource_address(a) if endswith(a, `["resource"]`)

service_docs contains r if {
	some r in lib.readable
	r.document.type in {"aws_iam_role_policy", "aws_iam_policy"}
	service_address(r.document.address)
}

repository_arn(x) if {
	is_string(x)
	regex.match(`^arn:aws[a-z-]*:ecr:[^:]*:[^:]*:repository/`, x)
}

on_repository(s) if {
	some x in lib.as_array(object.get(s, "Resource", []))
	repository_arn(x)
}

owner_key(k, kind) if regex.match(sprintf(`^%s/[^/]+:registry-owner$`, [kind]), k)

has_owner(s, kind) if {
	some k, v in object.get(object.get(s, "Condition", {}), "StringEquals", {})
	owner_key(k, kind)
	is_string(v)
	v != ""
}

create_only(s) if lib.lower_all(s.Action) == ["ecr:createrepository"]

# 新規作成用の repository への Allow は、作成なら要求の所有の対を、それ以外は資源の所有の対を持つ。
deny contains msg if {
	some r in service_docs
	some s in lib.statements(r.body)
	s.Effect == "Allow"
	on_repository(s)
	not create_only(s)
	not has_owner(s, "ecr:ResourceTag")
	msg := sprintf("[PLAN-SRG-01] %s: %s の %s が、資源の所有の tag の対（ecr:ResourceTag/<key>:registry-owner）を条件にせずに repository への操作を許します", [r.document.path, r.document.address, object.get(s, "Sid", "")])
}

deny contains msg if {
	some r in service_docs
	some s in lib.statements(r.body)
	s.Effect == "Allow"
	on_repository(s)
	create_only(s)
	not has_owner(s, "aws:RequestTag")
	msg := sprintf("[PLAN-SRG-01] %s: %s の %s が、要求の所有の tag の対（aws:RequestTag/<key>:registry-owner）を条件にせずに repository の作成を許します", [r.document.path, r.document.address, object.get(s, "Sid", "")])
}

# tag 付けは、要求と資源の両方の対を求める（要求の対だけでは、所有の対の無い既存の repository への後付けが通る）。
deny contains msg if {
	some r in service_docs
	some s in lib.statements(r.body)
	s.Effect == "Allow"
	"ecr:tagresource" in lib.lower_all(s.Action)
	not both_owner(s)
	msg := sprintf("[PLAN-SRG-02] %s: %s の %s が、要求と資源の両方の所有の tag の対を条件にせずに ecr:TagResource を許します", [r.document.path, r.document.address, object.get(s, "Sid", "")])
}

both_owner(s) if {
	has_owner(s, "aws:RequestTag")
	has_owner(s, "ecr:ResourceTag")
}

deny contains msg if {
	some r in service_docs
	some s in lib.statements(r.body)
	s.Effect == "Allow"
	"ecr:untagresource" in lib.lower_all(s.Action)
	msg := sprintf("[PLAN-SRG-03] %s: %s の %s が ecr:UntagResource を許します", [r.document.path, r.document.address, object.get(s, "Sid", "")])
}

# 資源の role の inline policy と boundary に、要求の対を条件にした作成と、両方の対を条件にした tag 付けがそろう。
deny contains msg if {
	some r in service_docs
	resource_address(r.document.address)
	some want in ["ecr:createrepository", "ecr:tagresource"]
	not allows_with_owner(r, want)
	msg := sprintf("[PLAN-SRG-04] %s: %s に、所有の tag の対を条件にした %s の Allow がありません", [r.document.path, r.document.address, want])
}

allows_with_owner(r, a) if {
	some s in lib.statements(r.body)
	s.Effect == "Allow"
	on_repository(s)
	a in lib.lower_all(s.Action)
	has_owner(s, "aws:RequestTag")
}
