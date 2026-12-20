# image-registry の push の role の権限（image-registry/ADR-0102、ADR-0301 決定7-9）。Action は語彙の集合と完全一致で見る。
# 拒否の一覧で見ると、AWS が足す Action（タグの付け替えや repository の作成）を見逃す。
package plan.image_registry_publisher

import data.plan.image_registry as ir
import data.plan.lib

default cfg := null

cfg := data.policy_plan.image_registry

publish_actions := {
	"ecr:batchchecklayeravailability", "ecr:batchgetimage", "ecr:completelayerupload", "ecr:describeimagescanfindings",
	"ecr:describeimages", "ecr:initiatelayerupload", "ecr:putimage", "ecr:uploadlayerpart",
}

login_actions := {"ecr:getauthorizationtoken"}

# 同じ module の instance（module.image_registry.module.repository["api"]）。
instance(address) := regex.replace(address, `\.[a-z0-9_]+\.[a-z0-9_]+$`, "")

declared_keys := ["role", "policy", "policies_exclusive", "attachments_exclusive"]

declared := [a | some k in declared_keys; a := cfg.publisher[k]]

# 鍵は usecase の instance（module.image_registry）に1つで、repository はその下の module の instance ごとに在る。
usecase_instance(address) := regex.replace(address, `\.module\.[a-z0-9_]+(\[[^\]]*\])?\.[a-z0-9_]+\.[a-z0-9_]+$`, "")

# 鍵の alias（alias/<name_prefix>-ecr）は project から導く（image-registry/ADR-0201 決定5）。同じ usecase の instance の、宣言した
# Key Policy と同じ module の instance（添字を含む）の alias から読み、2つ以上か、形が合わなければ決めない。
key_prefix(path, usecase) := m[1] if {
	names := [object.get(a.rc.change.after, "name", null) |
		some kp in lib.changes
		kp.path == path
		ir.is(kp.rc.address, cfg.key_policy)
		usecase_instance(kp.rc.address) == usecase
		some a in lib.changes
		a.path == path
		a.rc.type == "aws_kms_alias"
		is_object(a.rc.change.after)
		a.rc.address == sprintf("%s.aws_kms_alias.this", [instance(kp.rc.address)])
	]
	count(names) == 1
	is_string(names[0])
	m := regex.find_all_string_submatch_n(`^alias/([a-z0-9-]+-(dev|stg|prd))-ecr$`, names[0], 1)[0]
}

of(path, inst, address) := [c.rc | some c in lib.changes; c.path == path; ir.is(c.rc.address, address); instance(c.rc.address) == inst]

policies contains r if {
	some r in lib.readable
	r.document.type == "aws_iam_role_policy"
	ir.is(r.document.address, cfg.publisher.policy)
}

allows(body) := [s | some s in lib.statements(body); s.Effect == "Allow"]

repository_name(path, inst) := rc.change.after.name if {
	some rc in of(path, inst, cfg.repository)
	is_string(rc.change.after.name)
}

# 宣言が欠けると、それを読む規則が未定義になって黙る。
deny contains msg if {
	some k in declared_keys
	not is_string(object.get(object.get(object.get(data.policy_plan, "image_registry", {}), "publisher", {}), k, null))
	msg := sprintf("[PLAN-PUB-00] 宣言 data.policy_plan.image_registry.publisher.%s が無いか、文字列ではありません", [k])
}

deny contains msg if {
	some d in declared
	some address in ir.present_variants(d)
	count({c | some c in lib.changes; lib.strip_index(c.rc.address) == address}) == 0
	msg := sprintf("[PLAN-PUB-00] push の role の %s が入力にありません。address が変わったなら data.policy_plan.image_registry を直してください", [address])
}

deny contains msg if {
	some r in policies
	got := {a | some s in allows(r.body); some a in lib.lower_all(s.Action)}
	got != publish_actions | login_actions
	msg := sprintf("[PLAN-PUB-01] %s: %s の Allow の Action %v が、push の語彙 %v と一致しません", [r.document.path, r.document.address, got, (publish_actions | login_actions)])
}

deny contains msg if {
	some r in policies
	some s in allows(r.body)
	some a in lib.lower_all(s.Action)
	a in publish_actions
	not targets_own_repository(r.document, s)
	msg := sprintf("[PLAN-PUB-02] %s: %s の %s の Resource が、同じ instance の repository の ARN だけではありません", [r.document.path, r.document.address, a])
}

deny contains msg if {
	some r in policies
	some s in allows(r.body)
	"*" in lib.as_array(s.Resource)
	{a | some a in lib.lower_all(s.Action)} != login_actions
	msg := sprintf("[PLAN-PUB-03] %s: %s の Resource \"*\" の文が ecr:GetAuthorizationToken だけではありません", [r.document.path, r.document.address])
}

deny contains msg if {
	some r in policies
	some s in allows(r.body)
	s.NotAction
	msg := sprintf("[PLAN-PUB-03] %s: %s が NotAction で許可しています", [r.document.path, r.document.address])
}

deny contains msg if {
	some c in lib.changes
	ir.is(c.rc.address, cfg.publisher.role)
	inst := instance(c.rc.address)
	not exclusive(c.path, inst, object.get(c.rc.change.after, "name", null))
	msg := sprintf("[PLAN-PUB-04] %s: %s の role に、inline の policy を push の policy だけに、管理 policy を空に保つ排他の resource がありません", [c.path, c.rc.address])
}

targets_own_repository(d, s) if {
	name := repository_name(d.path, instance(d.address))
	resources := lib.as_array(s.Resource)
	count(resources) == 1
	regex.match(sprintf(`^arn:aws[a-z-]*:ecr:[a-z0-9-]+:[0-9]{12}:repository/%s$`, [regex.replace(name, `[.+()\[\]{}|^$\\*?]`, `\${0}`)]), resources[0])
}

exclusive(path, inst, role_name) if {
	some p in of(path, inst, cfg.publisher.policy)
	some pe in of(path, inst, cfg.publisher.policies_exclusive)
	pe.change.after.role_name == role_name
	pe.change.after.policy_names == [p.change.after.name]
	some ae in of(path, inst, cfg.publisher.attachments_exclusive)
	ae.change.after.role_name == role_name
	ae.change.after.policy_arns == []
}

deny contains msg if {
	some c in lib.changes
	ir.is(c.rc.address, cfg.publisher.role)
	c.rc.change.actions != ["forget"]
	not bounded(c)
	got := [b | b := c.rc.change.after.permissions_boundary]
	msg := sprintf("[PLAN-PUB-05] %s: %s の permissions_boundary %v が、同じ partition とアカウントの <鍵の name_prefix>-ci-boundary-image-registry-<論理名>（repository の name_prefix が鍵の name_prefix と同じとき。宣言 data.policy_plan.image_registry.transfers の root の引き継ぐ論理名では <鍵の name_prefix>-ci-boundary-image-registry）か <鍵の name_prefix>-ci-boundary-image-registry（ほかの project の token の repository のとき）ではないか、role の名前が <repository の name_prefix>-ecr- で始まらないか、鍵を持つ project の repository の role の名前が <name_prefix>-ecr-publish-<論理名> ではありません（鍵の name_prefix は同じ usecase の instance の鍵の alias（alias/<name_prefix>-ecr）から、repository の name_prefix と論理名は同じ instance の repository の名前の / の前と後から取る。deployment-identity/ADR-0201 決定14・15）", [c.path, c.rc.address, got])
}

# role の名前の name_prefix と論理名は repository の名前（<name_prefix>/<論理名>）から、boundary の name_prefix は鍵の alias から取る。
# boundary の名前や role の名前から取ると、論理名に -ecr- を含む role で、別の名前の boundary が通る。
bounded(c) if {
	after := c.rc.change.after
	name := split(repository_name(c.path, instance(c.rc.address)), "/")
	count(name) == 2
	prefix := name[0]
	owner := key_prefix(c.path, usecase_instance(c.rc.address))

	# token は違っても、env は鍵と同じである（名前は同じ env から導く）。
	endswith(prefix, sprintf("-%s", [regex.replace(owner, `^.*-`, "")]))
	parts := regex.find_all_string_submatch_n(`^arn:(aws[a-z-]*):iam::([0-9]{12}):policy/(.+)$`, after.permissions_boundary, 1)
	count(parts) == 1
	parts[0][3] == boundary_name(c.path, owner, prefix, name[1])
	startswith(after.name, sprintf("%s-ecr-", [prefix]))
	paired_role_name(after.name, owner, prefix, name[1])
	same_owner(after, parts[0][1], parts[0][2])
}

# 鍵を持つ project の push の role は、identity root が論理名 <論理名> の role（<name_prefix>-ecr-publish-<論理名>）にだけ、その
# 論理名の boundary を付けることを許す（deployment-identity/ADR-0201 決定14）。role の名前も同じ instance の repository の論理名に合わせる。
paired_role_name(role, owner, prefix, logical) if {
	prefix == owner
	role == sprintf("%s-ecr-publish-%s", [prefix, logical])
}

paired_role_name(_, owner, prefix, _) if prefix != owner

# 鍵を持つ project の repository の push の role は論理名ごとの boundary を、ほかの project の token の repository の push の role は
# 鍵を持つ project の払い出し専用の boundary を付ける（validation が token に project と同じ値を許さないので、name_prefix で分かれる）。
# 引継ぎを宣言した root の引き継ぐ論理名は、鍵を持つ project の repository でも共有の boundary を付ける（deployment-identity/ADR-0201
# 決定15）。
boundary_name(path, owner, prefix, logical) := sprintf("%s-ci-boundary-image-registry-%s", [owner, logical]) if {
	prefix == owner
	not logical in ir.transferred(path)
}

boundary_name(path, owner, prefix, logical) := sprintf("%s-ci-boundary-image-registry", [owner]) if {
	prefix == owner
	logical in ir.transferred(path)
}

boundary_name(_, owner, prefix, _) := sprintf("%s-ci-boundary-image-registry", [owner]) if prefix != owner

# role の ARN が plan で決まらないときは、partition とアカウントの一致を見ない。
same_owner(after, _, _) if not is_string(object.get(after, "arn", null))

same_owner(after, partition, account) if {
	a := split(after.arn, ":")
	a[1] == partition
	a[4] == account
}
