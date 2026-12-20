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

# 払い出しの parameter は role の ARN を含み plan で値が決まらないため、同じ module の文書から所有の対を導く。PLAN-SRG-05 はその
# 値を repository の ARN の token と照合する。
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
	regex.match(`^[a-z0-9]{1,20}$`, pair.value)
}

service_modules contains [c.path, module_of(c.rc.address)] if {
	some c in lib.changes
	regex.match(`^module\.deployment_identity[a-z_]*\.module\.github_oidc\.aws_iam_role\.service\["resource"\]$`, c.rc.address)
	c.rc.change.actions != ["forget"]
}

# 払い出しの state の module（kms_key_policy.provisioned の鍵から導く）が入力に在る instance には、同じ instance の
# deployment-identity の資源の role が要る。instance の対応と、role を置く root は state_backend.instances の宣言から取る
# （reference では state-backend と deployment-identity が別のファイル）。address が変わって資源の role と4つの文書がそろって
# 照合から外れても、role を置く root のファイルが入力に無くても、ここで落とす。
expected_service_roles contains [m.deployment_identity_root, role] if {
	some c in provisioned_changes
	some m in lib.declared_members
	lib.root_name(c.path) == m.root
	startswith(c.prefix, m.state_backend)
	role := sprintf(`%smodule.github_oidc.aws_iam_role.service["resource"]`, [m.deployment_identity])
}

# 正規の instance（env の identity root）は、同じ入力のどこかに資源の role を求める。
expected_service_roles contains [null, role] if {
	some c in provisioned_changes
	startswith(c.prefix, lib.sb_module)
	role := sprintf(`%smodule.github_oidc.aws_iam_role.service["resource"]`, [lib.di_module])
}

provisioned_changes contains {"path": c.path, "prefix": prefix} if {
	some prefix in lib.provisioned_module_prefixes
	some c in lib.changes
	c.rc.change.actions != ["forget"]
	startswith(lib.strip_index(c.rc.address), prefix)
}

# 宣言した instance の払い出しの state の module が、宣言した root と違うファイルに在ると、対応する role を求められない。
misplaced_provisioned contains [c.path, roots] if {
	some c in provisioned_changes
	roots := {m.root | some m in lib.declared_members; startswith(c.prefix, m.state_backend)}
	count(roots) > 0
	not lib.root_name(c.path) in roots
}

role_present(root, role) if {
	some c in lib.changes
	c.rc.address == role
	c.rc.change.actions != ["forget"]
	root_matches(c.path, root)
}

root_matches(_, null)

root_matches(path, root) if {
	is_string(root)
	lib.root_name(path) == root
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

ecr_statement(s) if {
	some x in lib.as_array(object.get(s, "Resource", []))
	repository_arn(x)
}

ecr_statement(s) if {
	some a in lib.lower_all(s.Action)
	startswith(a, "ecr:")
}

dedicated_arn(x, pair) if {
	is_string(x)
	m := regex.find_all_string_submatch_n(`^arn:aws[a-z-]*:ecr:[a-z0-9-]+:[0-9]{12}:repository/([a-z0-9]{1,20})-(dev|stg|prd)/\*$`, x, 1)[0]
	m[1] == pair.value
}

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

# 新規作成用の repository への Allow。repository の ARN を Resource に持つか、ECR の Action を持つ文（Resource を広げて
# repository の ARN の形から外れても、ここから外さない）。
repository_allows contains [r, s, pair] if {
	some r in service_docs
	some s in lib.statements(r.body)
	s.Effect == "Allow"
	ecr_statement(s)
	pair := owner_pair(r.document.path, module_of(r.document.address))
	not transfer_ecr(s, pair)
}

# --- 引き継ぐ既存の資源（deployment-identity/ADR-0003 決定4・7） ---
# 本リポジトリの token の、完全な ARN の repository・鍵・push の role。所有の tag を持たないので所有の条件を求めず、Action と条件の組を見る。

transfer_repo_arn(x, pair) if {
	is_string(x)
	m := regex.find_all_string_submatch_n(`^arn:aws[a-z-]*:ecr:[a-z0-9-]+:[0-9]{12}:repository/([a-z0-9]{1,20})-(?:dev|stg|prd)/[a-z0-9]+(?:-[a-z0-9]+)*$`, x, 1)[0]
	m[1] != pair.value
}

# Resource のすべてが引き継ぐ repository の完全な ARN である文。
transfer_ecr(s, pair) if {
	rs := lib.as_array(object.get(s, "Resource", []))
	count(rs) > 0
	every x in rs {
		transfer_repo_arn(x, pair)
	}
}

transfer_key_arn(x) if {
	is_string(x)
	regex.match(`^arn:aws[a-z-]*:kms:[a-z0-9-]+:[0-9]{12}:key/[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`, x)
}

transfer_role_arn(x, pair) if {
	is_string(x)
	m := regex.find_all_string_submatch_n(`^arn:aws[a-z-]*:iam::[0-9]{12}:role/([a-z0-9]{1,20})-(?:dev|stg|prd)-ecr-publish-[a-z0-9]+(?:-[a-z0-9]+)*$`, x, 1)[0]
	m[1] != pair.value
}

boundary_address(a) if contains(a, ".aws_iam_policy.service_boundary[")

transfer_repo_actions(address) := read_actions | (manage_actions - {"ecr:createrepository", "ecr:tagresource"}) if resource_address(address)

transfer_repo_actions(address) := read_actions if not resource_address(address)

transfer_key_reads := {"kms:describekey", "kms:getkeypolicy", "kms:getkeyrotationstatus", "kms:listresourcetags"}

transfer_key_actions(address) := transfer_key_reads | {"kms:enablekeyrotation", "kms:putkeypolicy"} if resource_address(address)

transfer_key_actions(address) := transfer_key_reads if not resource_address(address)

transfer_role_reads := {"iam:getrole", "iam:getrolepolicy", "iam:listattachedrolepolicies", "iam:listrolepolicies"}

transfer_role_writes := {"iam:deleterolepolicy", "iam:putrolepermissionsboundary", "iam:putrolepolicy", "iam:updateassumerolepolicy", "iam:updaterole", "iam:updateroledescription"}

transfer_role_actions(address) := transfer_role_reads | transfer_role_writes if resource_address(address)

transfer_role_actions(address) := transfer_role_reads if not resource_address(address)

service_allows contains [r, s, pair] if {
	some r in service_docs
	some s in lib.statements(r.body)
	s.Effect == "Allow"
	pair := owner_pair(r.document.path, module_of(r.document.address))
}

deny contains msg if {
	some [r, s, pair] in service_allows
	transfer_ecr(s, pair)
	some a in lib.lower_all(s.Action)
	not a in transfer_repo_actions(r.document.address)
	msg := sprintf("[PLAN-SRG-06] %s: %s の %s が、引き継ぐ repository に、この role に与えない %s を許します", [r.document.path, r.document.address, object.get(s, "Sid", ""), a])
}

deny contains msg if {
	some [r, s, pair] in service_allows
	transfer_ecr(s, pair)
	"Condition" in object.keys(s)
	msg := sprintf("[PLAN-SRG-06] %s: %s の %s が、引き継ぐ repository への許可に条件を置いています（引き継ぐ資源は所有の tag を持たず、完全な ARN で限る）", [r.document.path, r.document.address, object.get(s, "Sid", "")])
}

# 引き継ぐ repository の ARN と、ほかの Resource を1つの文に混ぜない。
deny contains msg if {
	some [r, s, pair] in service_allows
	rs := lib.as_array(object.get(s, "Resource", []))
	some x in rs
	transfer_repo_arn(x, pair)
	some y in rs
	not transfer_repo_arn(y, pair)
	msg := sprintf("[PLAN-SRG-06] %s: %s の %s が、引き継ぐ repository の ARN とほかの Resource %v を1つの文に持ちます", [r.document.path, r.document.address, object.get(s, "Sid", ""), y])
}

transfer_key_statement(s) if {
	some x in lib.as_array(object.get(s, "Resource", []))
	transfer_key_arn(x)
}

# 引き継いだ鍵の ECR 経由の上限（資源の role の boundary だけ）。DescribeKey は kms:ViaService だけ、CreateGrant は加えて
# kms:GrantIsForAWSResource を条件にする。
ecr_via(s) if {
	object.keys(s.Condition.StringEquals) == {"kms:ViaService"}
	regex.match(`^ecr\.[a-z0-9-]+\.amazonaws\.com$`, s.Condition.StringEquals["kms:ViaService"])
}

transfer_key_via_ok(address, s) if {
	boundary_address(address)
	resource_address(address)
	lib.lower_all(s.Action) == ["kms:describekey"]
	object.keys(s.Condition) == {"StringEquals"}
	ecr_via(s)
}

transfer_key_via_ok(address, s) if {
	boundary_address(address)
	resource_address(address)
	lib.lower_all(s.Action) == ["kms:creategrant"]
	object.keys(s.Condition) == {"Bool", "StringEquals"}
	ecr_via(s)
	s.Condition.Bool == {"kms:GrantIsForAWSResource": "true"}
}

transfer_key_ok(address, s) if {
	not "Condition" in object.keys(s)
	every a in lib.lower_all(s.Action) {
		a in transfer_key_actions(address)
	}
}

transfer_key_ok(address, s) if transfer_key_via_ok(address, s)

deny contains msg if {
	some [r, s, _] in service_allows
	transfer_key_statement(s)
	not transfer_key_ok(r.document.address, s)
	msg := sprintf("[PLAN-SRG-07] %s: %s の %s が、引き継いだ鍵の完全な ARN に、この role に与える読み取り・Key Policy と回転の設定（資源の role の boundary では ECR 経由の DescribeKey と CreateGrant）の外の Action か条件を許します", [r.document.path, r.document.address, object.get(s, "Sid", "")])
}

deny contains msg if {
	some [r, s, _] in service_allows
	transfer_key_statement(s)
	some x in lib.as_array(s.Resource)
	not transfer_key_arn(x)
	msg := sprintf("[PLAN-SRG-07] %s: %s の %s が、引き継いだ鍵の ARN とほかの Resource %v を1つの文に持ちます", [r.document.path, r.document.address, object.get(s, "Sid", ""), x])
}

# 引き継いだ env の資源の role と boundary は、共有鍵を新設しない（deployment-identity/ADR-0003 決定4）。鍵の作成・tag・alias の作成と、
# 所有の対で限った key/* への Allow を持たない。
transfer_modules contains [r.document.path, module_of(r.document.address)] if {
	some [r, s, _] in service_allows
	resource_address(r.document.address)
	transfer_key_statement(s)
}

new_key_actions := {"kms:createkey", "kms:tagresource", "kms:createalias", "kms:updatealias", "kms:deletealias"}

deny contains msg if {
	some [path, m] in transfer_modules
	some [r, s, _] in service_allows
	r.document.path == path
	module_of(r.document.address) == m
	resource_address(r.document.address)
	some a in lib.lower_all(s.Action)
	a in new_key_actions
	msg := sprintf("[PLAN-SRG-08] %s: 鍵を引き継いだ env の %s の %s が %s を許します。引き継いだ env では共有鍵と alias を新設しません", [r.document.path, r.document.address, object.get(s, "Sid", ""), a])
}

deny contains msg if {
	some [path, m] in transfer_modules
	some [r, s, _] in service_allows
	r.document.path == path
	module_of(r.document.address) == m
	resource_address(r.document.address)
	some x in lib.as_array(object.get(s, "Resource", []))
	is_string(x)
	regex.match(`^arn:aws[a-z-]*:kms:[^:]*:[^:]*:key/\*$`, x)
	msg := sprintf("[PLAN-SRG-08] %s: 鍵を引き継いだ env の %s の %s が、鍵の pattern %s に許します。引き継いだ鍵の完全な ARN に限ってください", [r.document.path, r.document.address, object.get(s, "Sid", ""), x])
}

transfer_role_statement(s, pair) if {
	some x in lib.as_array(object.get(s, "Resource", []))
	transfer_role_arn(x, pair)
}

transfer_role_ok(address, s) if {
	not "Condition" in object.keys(s)
	every a in lib.lower_all(s.Action) {
		a in transfer_role_reads
	}
}

# push の role の書き込みは、共有の push の role 専用の boundary を条件 iam:PermissionsBoundary にする（同 決定5）。
transfer_role_ok(address, s) if {
	resource_address(address)
	every a in lib.lower_all(s.Action) {
		a in transfer_role_writes
	}
	object.keys(s.Condition) == {"StringEquals"}
	object.keys(s.Condition.StringEquals) == {"iam:PermissionsBoundary"}
	regex.match(`^arn:aws[a-z-]*:iam::[0-9]{12}:policy/[a-z0-9]+-(?:dev|stg|prd)-ci-boundary-image-registry$`, s.Condition.StringEquals["iam:PermissionsBoundary"])
}

deny contains msg if {
	some [r, s, pair] in service_allows
	transfer_role_statement(s, pair)
	not transfer_role_ok(r.document.address, s)
	msg := sprintf("[PLAN-SRG-09] %s: %s の %s が、引き継ぐ push の role に、読み取り（条件なし）か、共有の push の role 専用の boundary を条件にした書き込みの外を許します", [r.document.path, r.document.address, object.get(s, "Sid", "")])
}

deny contains msg if {
	some [r, s, pair] in service_allows
	transfer_role_statement(s, pair)
	some x in lib.as_array(s.Resource)
	not transfer_role_arn(x, pair)
	msg := sprintf("[PLAN-SRG-09] %s: %s の %s が、引き継ぐ push の role の ARN とほかの Resource %v を1つの文に持ちます", [r.document.path, r.document.address, object.get(s, "Sid", ""), x])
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
	some [root, role] in expected_service_roles
	not role_present(root, role)
	msg := sprintf("[PLAN-SRG-00] 払い出しの state の module があるのに、同じ instance のサービス基盤の資源の role %s が%s入力にありません。address が変わったならこの Policy を直してください", [role, root_label(root)])
}

deny contains msg if {
	some [path, roots] in misplaced_provisioned
	msg := sprintf("[PLAN-SRG-00] %s: 払い出しの state の module が、state_backend.instances が宣言する root（%v）と違うファイルに在ります", [path, roots])
}

root_label(null) := ""

root_label(root) := sprintf(" root %s の", [root]) if is_string(root)

# 作成と作成後の操作を同じ文に含める場合は、要求と資源の両方の所有条件を求める。
deny contains msg if {
	some [r, s, pair] in repository_allows
	not create_only(s)
	not has_owner(s, "ecr:ResourceTag", pair)
	msg := sprintf("[PLAN-SRG-01] %s: %s の %s が、資源の所有の tag の対（ecr:ResourceTag/%s = %s）を条件にせずに repository への操作を許します", [r.document.path, r.document.address, object.get(s, "Sid", ""), pair.key, pair.value])
}

deny contains msg if {
	some [r, s, pair] in repository_allows
	"ecr:createrepository" in lib.lower_all(s.Action)
	not has_owner(s, "aws:RequestTag", pair)
	msg := sprintf("[PLAN-SRG-01] %s: %s の %s が、要求の所有の tag の対（aws:RequestTag/%s = %s）を条件にせずに repository の作成を許します", [r.document.path, r.document.address, object.get(s, "Sid", ""), pair.key, pair.value])
}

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

# 所有条件の形は PLAN-SRG-01・02 で検査する。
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

deny contains msg if {
	some [r, s, _] in repository_allows
	some a in lib.lower_all(s.Action)
	not a in allowed_actions(r.document.address)
	msg := sprintf("[PLAN-SRG-05] %s: %s の %s が、この role に与えない %s を新規作成用の repository に許します", [r.document.path, r.document.address, object.get(s, "Sid", ""), a])
}

deny contains msg if {
	some [r, s, _] in repository_allows
	count(lib.as_array(object.get(s, "Resource", []))) == 0
	msg := sprintf("[PLAN-SRG-05] %s: %s の %s が、Resource を持たずに ECR の操作を許します", [r.document.path, r.document.address, object.get(s, "Sid", "")])
}

deny contains msg if {
	some [r, s, pair] in repository_allows
	some x in lib.as_array(s.Resource)
	not dedicated_arn(x, pair)
	msg := sprintf("[PLAN-SRG-05] %s: %s の %s の Resource %v が、払い出した接頭辞（repository/%s-<env>/*）の範囲ではありません", [r.document.path, r.document.address, object.get(s, "Sid", ""), x, pair.value])
}
