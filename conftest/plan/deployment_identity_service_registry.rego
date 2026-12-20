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
	not pair_repository_only(r, s)
}

# Resource が、その module の引継ぎの1組の repository の完全な ARN だけの文。
pair_repository_only(r, s) if {
	pair := pair_of(r)
	lib.as_array(object.get(s, "Resource", [])) == [pair.repository]
}

# --- 引き継ぐ既存の資源（deployment-identity/ADR-0003 決定4・5・7） ---
# module ごとの引継ぎの1組（repository・鍵・push の role・共有の push の role 専用の boundary）を、plan の role の inline policy の3つの
# 読み取りの文（Sid で名指す）と、資源の role の名前から決める。ほかの文書の文は、この組から組んだ期待の文の集合と照合し、組の外の
# 完全な ARN と、組の外へ広げた文を落とす。

plan_inline_suffix := `aws_iam_role_policy.service["plan"]`

anchor_sids := {"ReadTransferredRepositories", "ReadTransferredKey", "ReadTransferredPushRoles"}

anchor_statements(r, sid) := [s | some s in lib.statements(r.body); s.Effect == "Allow"; object.get(s, "Sid", "") == sid]

plan_inlines contains [r.document.path, module_of(r.document.address), r] if {
	some r in service_docs
	endswith(r.document.address, plan_inline_suffix)
}

# 資源の role の名前（<name_prefix>-ci-service-resource）から name_prefix を取る。
module_name_prefix(path, m) := trim_suffix(n, "-ci-service-resource") if {
	some c in lib.changes
	c.path == path
	c.rc.address == concat("", [m, `aws_iam_role.service["resource"]`])
	n := c.rc.change.after.name
	is_string(n)
	endswith(n, "-ci-service-resource")
}

transfer_anchored contains [path, m] if {
	some [path, m, r] in plan_inlines
	some sid in anchor_sids
	count(anchor_statements(r, sid)) > 0
}

transfer_pairs[[path, m]] := pair if {
	some [path, m, r] in plan_inlines
	[rs] := anchor_statements(r, "ReadTransferredRepositories")
	[ks] := anchor_statements(r, "ReadTransferredKey")
	[ps] := anchor_statements(r, "ReadTransferredPushRoles")
	[repo] := lib.as_array(rs.Resource)
	[key] := lib.as_array(ks.Resource)
	[role] := lib.as_array(ps.Resource)
	np := module_name_prefix(path, m)
	rm := regex.find_all_string_submatch_n(`^arn:(aws[a-z-]*):ecr:([a-z0-9-]+):([0-9]{12}):repository/([^/]+)/([a-z0-9]+(?:-[a-z0-9]+)*)$`, repo, 1)[0]
	rm[4] == np
	count(rm[5]) <= 20
	km := regex.find_all_string_submatch_n(`^arn:(aws[a-z-]*):kms:([a-z0-9-]+):([0-9]{12}):key/[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`, key, 1)[0]
	[km[1], km[2], km[3]] == [rm[1], rm[2], rm[3]]
	role == sprintf("arn:%s:iam::%s:role/%s-ecr-publish-%s", [rm[1], rm[3], np, rm[5]])
	pair := {
		"repository": repo, "key": key, "role": role, "region": rm[2], "logical": rm[5], "name_prefix": np,
		"boundary": sprintf("arn:%s:iam::%s:policy/%s-ci-boundary-image-registry", [rm[1], rm[3], np]),
	}
}

pair_of(r) := transfer_pairs[[r.document.path, module_of(r.document.address)]]

# 払い出しの契約の parameter の版（deployment-identity/ADR-0003 決定4。版 "3" は引継ぎの権限を払い出した版、"2" は引継ぎの無い版）。
# 4つの文書の文と独立に、その module が引継ぎを要るかを決める。値が plan で決まらなければ決めない（plan の role の3文で決める）。
contract_version(path, m) := v if {
	some c in lib.changes
	c.path == path
	c.rc.address == concat("", [m, "aws_ssm_parameter.service_contract[0]"])
	c.rc.change.actions != ["forget"]
	is_string(c.rc.change.after.value)
	json.is_valid(c.rc.change.after.value)
	v := json.unmarshal(c.rc.change.after.value).contract_version
}

service_contract_modules contains [path, m] if {
	some [path, m, _] in plan_inlines
	contract_version(path, m)
}

deny contains msg if {
	some [path, m] in service_contract_modules
	contract_version(path, m) == "3"
	not transfer_pairs[[path, m]]
	msg := sprintf("[PLAN-SRG-00] %s: %s の払い出しの契約の版が 3（引継ぎの権限を払い出した版）なのに、plan の role の inline policy から引継ぎの1組が決まりません。引継ぎの文が消えています", [path, m])
}

deny contains msg if {
	some [path, m] in service_contract_modules
	contract_version(path, m) != "3"
	transfer_anchored[[path, m]]
	msg := sprintf("[PLAN-SRG-00] %s: %s の払い出しの契約の版が %s なのに、plan の role の inline policy に引継ぎの文があります（引継ぎの権限は版 3 で払い出す）", [path, m, contract_version(path, m)])
}

# 組の資源に当たる、組の ARN でない pattern の Resource（Resource "*" を除く）。引き継ぐ資源には完全な ARN の文だけを置く。plan の role と
# その boundary の、所有の tag の対を条件にした鍵の pattern の読み取り（ReadServiceRegistryKey）だけは、所有の tag を持たない引き継いだ
# 鍵に当たらないので除く。
pattern_hits contains [r, s, x, id] if {
	some r in service_docs
	pair := pair_of(r)
	some s in lib.statements(r.body)
	s.Effect == "Allow"
	some x in lib.as_array(object.get(s, "Resource", []))
	is_string(x)
	x != "*"
	regex.match(`[*?]`, x)
	some [element, id] in [[pair.repository, "[PLAN-SRG-06]"], [pair.key, "[PLAN-SRG-07]"], [pair.role, "[PLAN-SRG-09]"]]
	regex.match(sprintf("^%s$", [lib.iam_regex(x)]), element)
	not owned_key_read(r, s)
	not s3_crypto_upper_bound(r, s, pair)
}

# plan の role の boundary の、S3 を経た暗号操作の上限（deployment-identity/ADR-0003 決定5、state-backend/ADR-0002 決定7）。Action は
# kms:Decrypt と kms:GenerateDataKey の内、条件は同じ region の S3 の kms:ViaService と、S3 の object の ARN（wildcard の Bucket を持たない）の
# 暗号化コンテキストの StringLike だけ。暗号操作は払い出した鍵の Key Policy が名指す object に限られ、引き継いだ鍵の設定に届かない。
s3_crypto_upper_bound(r, s, pair) if {
	boundary_address(r.document.address)
	not resource_address(r.document.address)
	every a in lib.lower_all(s.Action) {
		a in {"kms:decrypt", "kms:generatedatakey"}
	}
	object.keys(s.Condition) == {"StringEquals", "StringLike"}
	s.Condition.StringEquals == {"kms:ViaService": sprintf("s3.%s.amazonaws.com", [pair.region])}
	object.keys(s.Condition.StringLike) == {"kms:EncryptionContext:aws:s3:arn"}
	objects := lib.as_array(s.Condition.StringLike["kms:EncryptionContext:aws:s3:arn"])
	count(objects) > 0
	every o in objects {
		is_string(o)
		regex.match(`^arn:aws[a-z-]*:s3:::[a-z0-9][a-z0-9.-]*[a-z0-9]/.+$`, o)
	}
}

owned_key_read(r, s) if {
	not resource_address(r.document.address)
	some k, _ in object.get(object.get(s, "Condition", {}), "StringEquals", {})
	regex.match(`^aws:ResourceTag/[A-Za-z0-9_.-]+:registry-owner$`, k)
	every a in lib.lower_all(s.Action) {
		a in transfer_key_reads
	}
}

deny contains msg if {
	some [r, s, x, id] in pattern_hits
	id == "[PLAN-SRG-06]"
	msg := sprintf("[PLAN-SRG-06] %s: %s の %s が、引き継ぐ資源に当たる pattern %s に許します。引き継ぐ資源は完全な ARN の期待の文だけで許してください", [r.document.path, r.document.address, object.get(s, "Sid", ""), x])
}

deny contains msg if {
	some [r, s, x, id] in pattern_hits
	id == "[PLAN-SRG-07]"
	msg := sprintf("[PLAN-SRG-07] %s: %s の %s が、引き継ぐ資源に当たる pattern %s に許します。引き継ぐ資源は完全な ARN の期待の文だけで許してください", [r.document.path, r.document.address, object.get(s, "Sid", ""), x])
}

deny contains msg if {
	some [r, s, x, id] in pattern_hits
	id == "[PLAN-SRG-09]"
	msg := sprintf("[PLAN-SRG-09] %s: %s の %s が、引き継ぐ資源に当たる pattern %s に許します。引き継ぐ資源は完全な ARN の期待の文だけで許してください", [r.document.path, r.document.address, object.get(s, "Sid", ""), x])
}

pair_resources(pair) := {pair.repository, pair.key, pair.role}

boundary_address(a) if contains(a, ".aws_iam_policy.service_boundary[")

transfer_repo_reads := {"ecr:describerepositories", "ecr:getlifecyclepolicy", "ecr:getrepositorypolicy", "ecr:listtagsforresource"}

transfer_repo_manage := {"ecr:deletelifecyclepolicy", "ecr:deleterepositorypolicy", "ecr:putimagescanningconfiguration", "ecr:putimagetagmutability", "ecr:putlifecyclepolicy", "ecr:setrepositorypolicy"}

transfer_key_reads := {"kms:describekey", "kms:getkeypolicy", "kms:getkeyrotationstatus", "kms:listresourcetags"}

transfer_key_manage := {"kms:enablekeyrotation", "kms:putkeypolicy"}

transfer_role_reads := {"iam:getrole", "iam:getrolepolicy", "iam:listattachedrolepolicies", "iam:listrolepolicies"}

transfer_role_writes := {"iam:deleterolepolicy", "iam:putrolepermissionsboundary", "iam:putrolepolicy", "iam:updateassumerolepolicy", "iam:updaterole", "iam:updateroledescription"}

# 文書ごとの期待の組。[Resource の整列, Condition（無ければ null）, Action の整列]。
expected_groups(pair, address) := {
	[[pair.repository], null, sort(transfer_repo_reads)],
	[[pair.key], null, sort(transfer_key_reads)],
	[[pair.role], null, sort(transfer_role_reads)],
} if not resource_address(address)

expected_groups(pair, address) := {
	[[pair.repository], null, sort(transfer_repo_reads | transfer_repo_manage)],
	[[pair.key], null, sort(transfer_key_reads | transfer_key_manage)],
	[[pair.role], null, sort(transfer_role_reads)],
	[[pair.role], {"StringEquals": {"iam:PermissionsBoundary": pair.boundary}}, sort(transfer_role_writes)],
} if {
	resource_address(address)
	not boundary_address(address)
}

# 資源の role の boundary は、加えて引き継いだ鍵の ECR 経由の DescribeKey と CreateGrant の上限を持つ。
expected_groups(pair, address) := {
	[[pair.repository], null, sort(transfer_repo_reads | transfer_repo_manage)],
	[[pair.key], null, sort(transfer_key_reads | transfer_key_manage)],
	[[pair.role], null, sort(transfer_role_reads)],
	[[pair.role], {"StringEquals": {"iam:PermissionsBoundary": pair.boundary}}, sort(transfer_role_writes)],
	[[pair.key], {"StringEquals": {"kms:ViaService": sprintf("ecr.%s.amazonaws.com", [pair.region])}}, ["kms:describekey"]],
	[[pair.key], {"Bool": {"kms:GrantIsForAWSResource": "true"}, "StringEquals": {"kms:ViaService": sprintf("ecr.%s.amazonaws.com", [pair.region])}}, ["kms:creategrant"]],
} if {
	resource_address(address)
	boundary_address(address)
}

touches_pair(s, pair) if {
	some x in lib.as_array(object.get(s, "Resource", []))
	x in pair_resources(pair)
}

group_key(s) := [sort(lib.as_array(object.get(s, "Resource", []))), object.get(s, "Condition", null)]

actual_groups(r, pair) := {[k[0], k[1], sort({lower(a) |
	some s in lib.statements(r.body)
	s.Effect == "Allow"
	touches_pair(s, pair)
	group_key(s) == k
	some a in lib.as_array(object.get(s, "Action", []))
})] |
	some s in lib.statements(r.body)
	s.Effect == "Allow"
	touches_pair(s, pair)
	k := group_key(s)
}

# 組の規則の ID。Resource の並びと、ほかの種類の ARN との同居によらず、組の Resource が名指す引継ぎの資源ごとに1つ（repository は 06、
# 鍵は 07、push の role は 09）。
group_ids(g, pair) := {id |
	some x in g[0]
	some [element, id] in [[pair.repository, "[PLAN-SRG-06]"], [pair.key, "[PLAN-SRG-07]"], [pair.role, "[PLAN-SRG-09]"]]
	x == element
}

deny contains msg if {
	some [path, m] in transfer_anchored
	not transfer_pairs[[path, m]]
	msg := sprintf("[PLAN-SRG-00] %s: %s の plan の role の引継ぎの読み取りの3つの文から、引き継ぐ repository・鍵・push の role の1組が決まりません（各文がちょうど1つで、Resource が name_prefix の同じ partition・region・アカウントの完全な ARN 1つであること）", [path, m])
}

deny contains msg if {
	some r in service_docs
	pair := pair_of(r)
	some g in (expected_groups(pair, r.document.address) - actual_groups(r, pair))
	some id in group_ids(g, pair)
	id == "[PLAN-SRG-06]"
	msg := sprintf("[PLAN-SRG-06] %s: %s に、引き継ぐ資源への期待の文（Resource %v、条件 %v、Action %v）がありません", [r.document.path, r.document.address, g[0], g[1], g[2]])
}

deny contains msg if {
	some r in service_docs
	pair := pair_of(r)
	some g in (expected_groups(pair, r.document.address) - actual_groups(r, pair))
	some id in group_ids(g, pair)
	id == "[PLAN-SRG-07]"
	msg := sprintf("[PLAN-SRG-07] %s: %s に、引き継ぐ資源への期待の文（Resource %v、条件 %v、Action %v）がありません", [r.document.path, r.document.address, g[0], g[1], g[2]])
}

deny contains msg if {
	some r in service_docs
	pair := pair_of(r)
	some g in (expected_groups(pair, r.document.address) - actual_groups(r, pair))
	some id in group_ids(g, pair)
	id == "[PLAN-SRG-09]"
	msg := sprintf("[PLAN-SRG-09] %s: %s に、引き継ぐ資源への期待の文（Resource %v、条件 %v、Action %v）がありません", [r.document.path, r.document.address, g[0], g[1], g[2]])
}

deny contains msg if {
	some r in service_docs
	pair := pair_of(r)
	some g in (actual_groups(r, pair) - expected_groups(pair, r.document.address))
	some id in group_ids(g, pair)
	id == "[PLAN-SRG-06]"
	msg := sprintf("[PLAN-SRG-06] %s: %s が、引き継ぐ資源への期待の外の文（Resource %v、条件 %v、Action %v）を持ちます", [r.document.path, r.document.address, g[0], g[1], g[2]])
}

deny contains msg if {
	some r in service_docs
	pair := pair_of(r)
	some g in (actual_groups(r, pair) - expected_groups(pair, r.document.address))
	some id in group_ids(g, pair)
	id == "[PLAN-SRG-07]"
	msg := sprintf("[PLAN-SRG-07] %s: %s が、引き継ぐ資源への期待の外の文（Resource %v、条件 %v、Action %v）を持ちます", [r.document.path, r.document.address, g[0], g[1], g[2]])
}

deny contains msg if {
	some r in service_docs
	pair := pair_of(r)
	some g in (actual_groups(r, pair) - expected_groups(pair, r.document.address))
	some id in group_ids(g, pair)
	id == "[PLAN-SRG-09]"
	msg := sprintf("[PLAN-SRG-09] %s: %s が、引き継ぐ資源への期待の外の文（Resource %v、条件 %v、Action %v）を持ちます", [r.document.path, r.document.address, g[0], g[1], g[2]])
}

# 引継ぎの1組の外の、本リポジトリの token の完全な ARN（repository・鍵の ID・push の role）。引継ぎの無い module では、すべてが組の外。
stray_repo(x, pair_res) if {
	is_string(x)
	regex.match(`^arn:aws[a-z-]*:ecr:[a-z0-9-]+:[0-9]{12}:repository/[^*?]+/[^*?]+$`, x)
	not x in pair_res
}

stray_key(x, pair_res) if {
	is_string(x)
	regex.match(`^arn:aws[a-z-]*:kms:[a-z0-9-]+:[0-9]{12}:key/[0-9a-f-]+$`, x)
	not x in pair_res
}

stray_role(x, pair_res) if {
	is_string(x)
	regex.match(`^arn:aws[a-z-]*:iam::[0-9]{12}:role/[^*?]+-ecr-publish-[^*?]+$`, x)
	not x in pair_res
}

doc_pair_resources(r) := pair_resources(pair_of(r))

doc_pair_resources(r) := set() if not pair_of(r)

deny contains msg if {
	some [r, s, pair] in repository_allows
	some x in lib.as_array(object.get(s, "Resource", []))
	stray_repo(x, doc_pair_resources(r))
	not dedicated_arn(x, pair)
	msg := sprintf("[PLAN-SRG-06] %s: %s の %s が、引き継ぐ1組の外の repository %s を許します", [r.document.path, r.document.address, object.get(s, "Sid", ""), x])
}

deny contains msg if {
	some r in service_docs
	some s in lib.statements(r.body)
	s.Effect == "Allow"
	some x in lib.as_array(object.get(s, "Resource", []))
	stray_key(x, doc_pair_resources(r))
	msg := sprintf("[PLAN-SRG-07] %s: %s の %s が、引き継ぐ1組の外の鍵 %s を許します", [r.document.path, r.document.address, object.get(s, "Sid", ""), x])
}

deny contains msg if {
	some r in service_docs
	some s in lib.statements(r.body)
	s.Effect == "Allow"
	some x in lib.as_array(object.get(s, "Resource", []))
	stray_role(x, doc_pair_resources(r))
	msg := sprintf("[PLAN-SRG-09] %s: %s の %s が、引き継ぐ1組の外の push の role %s を許します", [r.document.path, r.document.address, object.get(s, "Sid", ""), x])
}

# 引き継いだ env の資源の role と boundary は、共有鍵を新設しない（deployment-identity/ADR-0003 決定4）。鍵の作成・tag・alias の作成と、
# 所有の対で限った key/* への Allow を持たない。
new_key_actions := {"kms:createkey", "kms:tagresource", "kms:createalias", "kms:updatealias", "kms:deletealias"}

deny contains msg if {
	some r in service_docs
	pair_of(r)
	resource_address(r.document.address)
	some s in lib.statements(r.body)
	s.Effect == "Allow"
	some a in lib.lower_all(s.Action)
	a in new_key_actions
	msg := sprintf("[PLAN-SRG-08] %s: 鍵を引き継いだ env の %s の %s が %s を許します。引き継いだ env では共有鍵と alias を新設しません", [r.document.path, r.document.address, object.get(s, "Sid", ""), a])
}

deny contains msg if {
	some r in service_docs
	pair_of(r)
	resource_address(r.document.address)
	some s in lib.statements(r.body)
	s.Effect == "Allow"
	some x in lib.as_array(object.get(s, "Resource", []))
	is_string(x)
	regex.match(`^arn:aws[a-z-]*:kms:[^:]*:[^:]*:key/\*$`, x)
	msg := sprintf("[PLAN-SRG-08] %s: 鍵を引き継いだ env の %s の %s が、鍵の pattern %s に許します。引き継いだ鍵の完全な ARN に限ってください", [r.document.path, r.document.address, object.get(s, "Sid", ""), x])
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
