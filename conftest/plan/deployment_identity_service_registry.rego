# サービス基盤の CI の plan と資源の role の inline policy と boundary の、新規作成用の repository の権限を、払い出した所有の
# tag の対と専用の接頭辞で限っていることを見る（deployment-identity/ADR-0003 決定4・5・7）。
package plan.deployment_identity_service_registry

import data.plan.lib

module_pattern := `^(module\.deployment_identity[a-z_]*\.module\.github_oidc\.)`

service_address(a) if regex.match(`^module\.deployment_identity[a-z_]*\.module\.github_oidc\.aws_iam_(role_policy\.service|policy\.service_boundary)\["(plan|resource)"\]$`, a)

resource_address(a) if endswith(a, `["resource"]`)

module_of(a) := regex.find_all_string_submatch_n(module_pattern, a, 1)[0][1]

service_docs contains r if {
	some r in lib.readable
	r.document.type in {"aws_iam_role_policy", "aws_iam_policy"}
	service_address(r.document.address)
}

# 所有の tag の対は、同じ module の4つの文書の条件に現れる <project>:registry-owner の対がただ1つであることから決める。契約の
# parameter の値は role の ARN を含み、plan で決まらないので照らせない。値が払い出した token であることは、専用の接頭辞の照合
# （PLAN-SRG-05）が repository の ARN の token と突き合わせる。
owner_pairs(path, m) := {{"key": mm[2], "value": v} |
	some r in service_docs
	r.document.path == path
	module_of(r.document.address) == m
	some s in lib.statements(r.body)
	some k, v in object.get(object.get(s, "Condition", {}), "StringEquals", {})
	mm := regex.find_all_string_submatch_n(`^(aws:RequestTag|ecr:ResourceTag)/([^/]+:registry-owner)$`, k, 1)[0]
}

owner_pair(path, m) := pair if {
	pairs := owner_pairs(path, m)
	count(pairs) == 1
	some pair in pairs
	is_string(pair.value)
	pair.value != ""
}

# 払い出しの role を作る module（資源の role が在る module）。
service_modules contains [c.path, module_of(c.rc.address)] if {
	some c in lib.changes
	regex.match(`^module\.deployment_identity[a-z_]*\.module\.github_oidc\.aws_iam_role\.service\["resource"\]$`, c.rc.address)
	c.rc.change.actions != ["forget"]
}

# 払い出しの state の module（kms_key_policy.provisioned の鍵から導く）を持つファイル。そこには資源の role も在るはずで、address が
# 変わって資源の role と4つの文書がそろって照合から外れても、ここで落とす。
provisioning_files contains c.path if {
	some c in lib.changes
	some prefix in lib.provisioned_module_prefixes
	startswith(lib.strip_index(c.rc.address), prefix)
}

expected_documents := [
	`aws_iam_role_policy.service["plan"]`,
	`aws_iam_role_policy.service["resource"]`,
	`aws_iam_policy.service_boundary["plan"]`,
	`aws_iam_policy.service_boundary["resource"]`,
]

repository_arn(x) if {
	is_string(x)
	regex.match(`^arn:aws[a-z-]*:ecr:[^:]*:[^:]*:repository/`, x)
}

on_repository(s) if {
	some x in lib.as_array(object.get(s, "Resource", []))
	repository_arn(x)
}

# 専用の範囲は <registry_project>-<env>/ の下（ADR-0003 決定7）。registry_project は所有の対の値と同じ。
dedicated_arn(x, pair) if regex.match(sprintf(`^arn:aws[a-z-]*:ecr:[a-z0-9-]+:[0-9]{12}:repository/%s-(dev|stg|prd|sandbox)/\*$`, [pair.value]), x)

has_owner(s, kind, pair) if {
	object.get(object.get(object.get(s, "Condition", {}), "StringEquals", {}), sprintf("%s/%s", [kind, pair.key]), null) == pair.value
}

create_only(s) if lib.lower_all(s.Action) == ["ecr:createrepository"]

read_actions := {"ecr:describerepositories", "ecr:getlifecyclepolicy", "ecr:getrepositorypolicy", "ecr:listtagsforresource"}

manage_actions := {
	"ecr:createrepository", "ecr:tagresource",
	"ecr:deletelifecyclepolicy", "ecr:deleterepositorypolicy", "ecr:putimagescanningconfiguration",
	"ecr:putimagetagmutability", "ecr:putlifecyclepolicy", "ecr:setrepositorypolicy",
}

allowed_actions(address) := read_actions | manage_actions if resource_address(address)

allowed_actions(address) := read_actions if not resource_address(address)

repository_allows contains [r, s, pair] if {
	some r in service_docs
	some s in lib.statements(r.body)
	s.Effect == "Allow"
	on_repository(s)
	pair := owner_pair(r.document.path, module_of(r.document.address))
}

deny contains msg if {
	some r in service_docs
	not owner_pair(r.document.path, module_of(r.document.address))
	msg := sprintf("[PLAN-SRG-00] %s: %s と同じ module のサービス基盤の文書の条件に、所有の tag の対（<project>:registry-owner と空でない value）がただ1つに決まりません: %v", [r.document.path, r.document.address, owner_pairs(r.document.path, module_of(r.document.address))])
}

deny contains msg if {
	some [path, m] in service_modules
	some suffix in expected_documents
	address := concat("", [m, suffix])
	count({r | some r in service_docs; r.document.path == path; r.document.address == address}) == 0
	msg := sprintf("[PLAN-SRG-00] %s: %s が入力に無いか、読めません", [path, address])
}

deny contains msg if {
	some path in provisioning_files
	count({m | some [path2, m] in service_modules; path2 == path}) == 0
	msg := sprintf("[PLAN-SRG-00] %s: 払い出しの state の module があるのに、サービス基盤の資源の role（module.deployment_identity*.module.github_oidc.aws_iam_role.service[\"resource\"]）がありません。address が変わったならこの Policy を直してください", [path])
}

# 新規作成用の repository への Allow は、作成なら要求の所有の対を、それ以外は資源の所有の対を、払い出した key と value で持つ。
deny contains msg if {
	some [r, s, pair] in repository_allows
	not create_only(s)
	not has_owner(s, "ecr:ResourceTag", pair)
	msg := sprintf("[PLAN-SRG-01] %s: %s の %s が、資源の所有の tag の対（ecr:ResourceTag/%s = %s）を条件にせずに repository への操作を許します", [r.document.path, r.document.address, object.get(s, "Sid", ""), pair.key, pair.value])
}

deny contains msg if {
	some [r, s, pair] in repository_allows
	create_only(s)
	not has_owner(s, "aws:RequestTag", pair)
	msg := sprintf("[PLAN-SRG-01] %s: %s の %s が、要求の所有の tag の対（aws:RequestTag/%s = %s）を条件にせずに repository の作成を許します", [r.document.path, r.document.address, object.get(s, "Sid", ""), pair.key, pair.value])
}

# tag 付けは、要求と資源の両方の対を求める（要求の対だけでは、所有の対の無い既存の repository への後付けが通る）。
deny contains msg if {
	some [r, s, pair] in repository_allows
	"ecr:tagresource" in lib.lower_all(s.Action)
	not both_owner(s, pair)
	msg := sprintf("[PLAN-SRG-02] %s: %s の %s が、要求と資源の両方の所有の tag の対を条件にせずに ecr:TagResource を許します", [r.document.path, r.document.address, object.get(s, "Sid", "")])
}

both_owner(s, pair) if {
	has_owner(s, "aws:RequestTag", pair)
	has_owner(s, "ecr:ResourceTag", pair)
}

deny contains msg if {
	some r in service_docs
	some s in lib.statements(r.body)
	s.Effect == "Allow"
	"ecr:untagresource" in lib.lower_all(s.Action)
	msg := sprintf("[PLAN-SRG-03] %s: %s の %s が ecr:UntagResource を許します", [r.document.path, r.document.address, object.get(s, "Sid", "")])
}

# 各文書に、その role の Action（plan は読み取り、資源は読み取りと管理）がそろう。条件の形は PLAN-SRG-01・02 が見る。
deny contains msg if {
	some r in service_docs
	some want in allowed_actions(r.document.address)
	not allows_action(r, want)
	msg := sprintf("[PLAN-SRG-04] %s: %s に、新規作成用の repository への %s の Allow がありません", [r.document.path, r.document.address, want])
}

allows_action(r, a) if {
	some [r2, s, _] in repository_allows
	r2 == r
	a in lib.lower_all(s.Action)
}

# role ごとに許す Action（plan は読み取りだけ）と、払い出した接頭辞の範囲に限る。
deny contains msg if {
	some [r, s, _] in repository_allows
	some a in lib.lower_all(s.Action)
	not a in allowed_actions(r.document.address)
	msg := sprintf("[PLAN-SRG-05] %s: %s の %s が、この role に与えない %s を新規作成用の repository に許します", [r.document.path, r.document.address, object.get(s, "Sid", ""), a])
}

deny contains msg if {
	some [r, s, pair] in repository_allows
	some x in lib.as_array(s.Resource)
	not dedicated_arn(x, pair)
	msg := sprintf("[PLAN-SRG-05] %s: %s の %s の Resource %v が、払い出した接頭辞（repository/%s-<env>/*）の範囲ではありません", [r.document.path, r.document.address, object.get(s, "Sid", ""), x, pair.value])
}
