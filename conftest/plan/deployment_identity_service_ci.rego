# サービス基盤のリポジトリの CI の4つの role の inline policy と boundary の付与（deployment-identity/ADR-0003 決定3・5）。
# 払い出しを持つ instance にだけ在る。在ることは PLAN-RINV-02 が、信頼条件は PLAN-TRUST が見る。
# 照らす値は、文書の name（<project>-<env>-ci-service-<役割>）から組み、同じ instance の払い出しの名前と完全一致させる。
package plan.deployment_identity_service_ci

import data.plan.lib

role_policy_pattern := `\.module\.github_oidc\.aws_iam_role_policy\.service\["([a-z]+)"\]$`

role_pattern := `\.module\.github_oidc\.aws_iam_role\.service\["([a-z]+)"\]$`

boundary_pattern := `\.module\.github_oidc\.aws_iam_policy\.service_boundary\["([a-z]+)"\]$`

key_of(pattern, address) := regex.find_all_string_submatch_n(pattern, address, 1)[0][1]

# name から project と env を取る。取れなければ SCI-00 で落とす。
name_parts(name) := {"project": m[1], "env": m[2]} if {
	is_string(name)
	m := regex.find_all_string_submatch_n(`^([a-z0-9]+)-([a-z0-9]+)-ci-service-[a-z]+(-boundary)?$`, name, 1)[0]
}

parts_of(d) := name_parts(object.get(object.get(d.change, "after", {}), "name", null))

policies contains {"key": key_of(role_policy_pattern, r.document.address), "r": r, "n": parts_of(r.document)} if {
	some r in lib.readable
	r.document.type == "aws_iam_role_policy"
	regex.match(role_policy_pattern, r.document.address)
}

boundaries contains {"key": key_of(boundary_pattern, r.document.address), "r": r, "n": parts_of(r.document)} if {
	some r in lib.readable
	r.document.type == "aws_iam_policy"
	regex.match(boundary_pattern, r.document.address)
}

# --- SCI-00: 文書の name から project と env が決まる ---

deny contains msg if {
	some r in lib.readable
	r.document.type in {"aws_iam_role_policy", "aws_iam_policy"}
	some pattern in [role_policy_pattern, boundary_pattern]
	regex.match(pattern, r.document.address)
	not parts_of(r.document)
	msg := sprintf("[PLAN-SCI-00] %s: %s の name が <project>-<env>-ci-service-<役割> の形でなく、照らす払い出しの名前を組めません", [r.document.path, r.document.address])
}

allows(r) := [s | some s in lib.statements(r.body); s.Effect == "Allow"]

actions(s) := {lower(a) | some a in lib.as_array(object.get(s, "Action", []))}

resources(s) := lib.as_array(object.get(s, "Resource", []))

re_escape(x) := regex.replace(x, `[.+()\[\]{}|^$\\*?]`, `\${0}`)

# 文書が名指す払い出しの Bucket（<project>-svc-<env>-<種別>-<account>-<region>-an。state-backend/ADR-0002 決定5）の account と
# region。1つに決まらなければ SCI-09 で落とす。
svc_homes(p) := {[m[1], m[2]] |
	some s in lib.statements(p.r.body)
	some x in resources(s)
	m := regex.find_all_string_submatch_n(sprintf(`^arn:aws[a-z-]*:s3:::%s-svc-%s-(?:tfstate|tfplan|tfapply)-([0-9]{12})-([a-z0-9-]+)-an(?:/|$)`, [re_escape(p.n.project), re_escape(p.n.env)]), x, 1)[0]
}

home(p) := {"account": h[0], "region": h[1]} if {
	hs := svc_homes(p)
	count(hs) == 1
	some h in hs
}

# 同じ instance の払い出しの Bucket の ARN（完全な名前）。
svc_bucket(p, kind) := sprintf(`^arn:aws[a-z-]*:s3:::%s-svc-%s-%s-%s-%s-an`, [re_escape(p.n.project), re_escape(p.n.env), kind, h.account, re_escape(h.region)]) if h := home(p)

contract_arn(p) := sprintf(`^arn:aws[a-z-]*:ssm:%s:%s:parameter/%s/deployment-identity/service-contract$`, [re_escape(h.region), h.account, re_escape(p.n.project)]) if h := home(p)

# --- SCI-09: plan・backend・lock の解除の role の文書が名指す払い出しの Bucket の account と region が1つに決まる ---

deny contains msg if {
	some p in policies
	p.key in {"plan", "backend", "unlock"}
	not home(p)
	msg := sprintf("[PLAN-SCI-09] %s: %s が名指す払い出しの Bucket の account と region が1つに決まりません（%v）", [p.r.document.path, p.r.document.address, svc_homes(p)])
}

# --- SCI-08: 4つの role の Allow は Action を列挙し、NotAction・NotResource を使わない ---

deny contains msg if {
	some p in policies
	some s in allows(p.r)
	some k in ["NotAction", "NotResource"]
	object.get(s, k, null) != null
	msg := sprintf("[PLAN-SCI-08] %s: %s の Allow が %s を使っています。Action と Resource を列挙します", [p.r.document.path, p.r.document.address, k])
}

deny contains msg if {
	some p in policies
	some s in allows(p.r)
	count(actions(s)) == 0
	msg := sprintf("[PLAN-SCI-08] %s: %s の Allow が Action を持ちません", [p.r.document.path, p.r.document.address])
}

# --- SCI-01: plan の role の変更系は、同じ instance の plan の出力の Bucket の branch/・pr/ への s3:PutObject だけ（決定3） ---

read_action(a) if regex.match(`^[a-z0-9-]+:(get|list|describe)[a-z0-9]*$`, a)

deny contains msg if {
	some p in policies
	p.key == "plan"
	some s in allows(p.r)
	some a in actions(s)
	not read_action(a)
	a != "s3:putobject"
	msg := sprintf("[PLAN-SCI-01] %s: %s の Allow に、読み取りと s3:PutObject のほかの Action %s があります", [p.r.document.path, p.r.document.address, a])
}

deny contains msg if {
	some p in policies
	p.key == "plan"
	some s in allows(p.r)
	"s3:putobject" in actions(s)
	some res in plan_output_violations(p, s)
	msg := sprintf("[PLAN-SCI-01] %s: %s の s3:PutObject の Resource %v が、同じ instance の plan の出力の Bucket の branch/・pr/ の object ではありません", [p.r.document.path, p.r.document.address, res])
}

plan_output_violations(p, s) := {res |
	some res in resources(s)
	not regex.match(sprintf(`%s/(branch|pr)/\*$`, [svc_bucket(p, "tfplan")]), res)
} | {"(Resource が無い)" | count(resources(s)) == 0}

# --- SCI-02: lock の解除の role（決定3、state-backend/ADR-0002 決定4） ---

unlock_list(p, s) := prefixes if {
	s.Effect == "Allow"
	actions(s) == {"s3:listbucket"}
	res := resources(s)
	count(res) == 1
	regex.match(sprintf(`%s$`, [svc_bucket(p, "tfstate")]), res[0])
	object.keys(s.Condition) == {"StringEquals"}
	object.keys(s.Condition.StringEquals) == {"s3:prefix"}
	prefixes := {x | some x in lib.as_array(s.Condition.StringEquals["s3:prefix"])}
	count(prefixes) > 0
	every x in prefixes {
		lock_key(x)
	}
}

unlock_objects(p, s) := keys if {
	s.Effect == "Allow"
	actions(s) == {"s3:deleteobject", "s3:getobject"}
	not s.Condition
	res := resources(s)
	count(res) > 0
	keys := {k |
		some x in res
		m := regex.find_all_string_submatch_n(sprintf(`%s/(.+)$`, [svc_bucket(p, "tfstate")]), x, 1)[0]
		k := m[1]
	}
	count(keys) == count(res)
	every k in keys {
		lock_key(k)
	}
}

lock_key(x) if {
	is_string(x)
	regex.match(`^[^*?]+\.tflock$`, x)
}

unlock_shaped(p, s) if unlock_list(p, s)

unlock_shaped(p, s) if unlock_objects(p, s)

deny contains msg if {
	some p in policies
	p.key == "unlock"
	some s in lib.statements(p.r.body)
	not unlock_shaped(p, s)
	msg := sprintf("[PLAN-SCI-02] %s: %s の文 %v が、lock の object の prefix に限った s3:ListBucket と、lock の object への s3:GetObject・s3:DeleteObject のどちらの形でもありません", [p.r.document.path, p.r.document.address, object.get(s, "Sid", "")])
}

deny contains msg if {
	some p in policies
	p.key == "unlock"
	lists := [x | some s in lib.statements(p.r.body); x := unlock_list(p, s)]
	objects := [x | some s in lib.statements(p.r.body); x := unlock_objects(p, s)]
	not unlock_pair(lists, objects)
	msg := sprintf("[PLAN-SCI-02] %s: %s に、同じ lock の key の集合を持つ s3:ListBucket の文と object の操作の文が1つずつありません", [p.r.document.path, p.r.document.address])
}

unlock_pair(lists, objects) if {
	count(lists) == 1
	count(objects) == 1
	lists[0] == objects[0]
}

# --- SCI-03: IAM の role の作成・変更は資源の role だけが、同じ instance の用途ごとの boundary を条件に持つ（決定5） ---

role_write_actions := {
	"iam:createrole", "iam:deleterole", "iam:deleterolepolicy", "iam:detachrolepolicy", "iam:putrolepermissionsboundary",
	"iam:putrolepolicy", "iam:updateassumerolepolicy", "iam:updaterole", "iam:updateroledescription", "iam:attachrolepolicy",
	"iam:deleterolepermissionsboundary", "iam:createpolicy", "iam:createpolicyversion", "iam:setdefaultpolicyversion",
	"iam:deletepolicy", "iam:deletepolicyversion", "iam:passrole", "iam:tagrole", "iam:untagrole",
	"iam:updaterolepolicy", "iam:tagpolicy", "iam:untagpolicy",
}

# boundary の条件を持てば作成・変更を許す Action。boundary の解除と policy の変更は、どの role にも与えない。
boundary_gated := {
	"iam:createrole", "iam:deleterole", "iam:deleterolepolicy", "iam:detachrolepolicy", "iam:putrolepermissionsboundary",
	"iam:putrolepolicy", "iam:updateassumerolepolicy", "iam:updaterole", "iam:updateroledescription",
}

touched(s) := {t | some a in actions(s); some t in role_write_actions; regex.match(sprintf("^%s$", [lib.iam_regex(a)]), t)}

deny contains msg if {
	some p in policies
	some s in allows(p.r)
	some t in touched(s)
	not gated_ok(p, s, t)
	msg := sprintf("[PLAN-SCI-03] %s: %s が %s を許しています。IAM の role の作成・変更は資源の role だけが、同じ instance の用途ごとの boundary を iam:PermissionsBoundary の StringEquals に持って許します", [p.r.document.path, p.r.document.address, t])
}

gated_ok(p, s, t) if {
	p.key == "resource"
	t in boundary_gated
	not lib.iam_wildcard(concat(",", actions(s)))
	object.keys(s.Condition) == {"StringEquals"}
	object.keys(s.Condition.StringEquals) == {"iam:PermissionsBoundary"}
	b := s.Condition.StringEquals["iam:PermissionsBoundary"]
	is_string(b)
	regex.match(sprintf(`^arn:aws[a-z-]*:iam::[0-9]{12}:policy/%s-%s-ci-boundary-image-registry$`, [re_escape(p.n.project), re_escape(p.n.env)]), b)
}

# --- SCI-04: 4つの role それぞれに、同じ instance の同じ役割の boundary が付く（決定5） ---

roles contains {"key": key_of(role_pattern, c.rc.address), "c": c, "n": name_parts(object.get(c.rc.change.after, "name", null))} if {
	some c in lib.changes
	c.rc.type == "aws_iam_role"
	regex.match(role_pattern, c.rc.address)
	not c.rc.change.actions in [["delete"], ["forget"]]
}

deny contains msg if {
	some c in lib.changes
	c.rc.type == "aws_iam_role"
	regex.match(role_pattern, c.rc.address)
	not c.rc.change.actions in [["delete"], ["forget"]]
	not name_parts(object.get(c.rc.change.after, "name", null))
	msg := sprintf("[PLAN-SCI-00] %s: %s の name が <project>-<env>-ci-service-<役割> の形でなく、照らす払い出しの名前を組めません", [c.path, c.rc.address])
}

deny contains msg if {
	some x in roles
	not boundary_attached(x)
	msg := sprintf("[PLAN-SCI-04] %s: %s の permissions_boundary が、同じ instance の同じ役割の boundary（%s-%s-ci-service-%s-boundary）ではありません", [x.c.path, x.c.rc.address, x.n.project, x.n.env, x.key])
}

boundary_attached(x) if {
	b := x.c.rc.change.after.permissions_boundary
	is_string(b)
	regex.match(sprintf(`^arn:aws[a-z-]*:iam::[0-9]{12}:policy/%s-%s-ci-service-%s-boundary$`, [re_escape(x.n.project), re_escape(x.n.env), x.key]), b)
}

module_prefix(address) := regex.replace(address, `aws_iam_[a-z_]+\.service(_boundary)?\["[a-z]+"\]$`, "")

# 作成の plan では boundary の ARN が決まらない。同じ module の instance で同じ役割の boundary の policy を作るときだけ認める。
boundary_attached(x) if {
	object.get(x.c.rc.change.after_unknown, "permissions_boundary", false) == true
	some c in lib.changes
	c.path == x.c.path
	c.rc.type == "aws_iam_policy"
	c.rc.address == sprintf(`%saws_iam_policy.service_boundary[%q]`, [module_prefix(x.c.rc.address), x.key])
	"create" in c.rc.change.actions
}

# --- SCI-05: 払い出しの契約の parameter を RAM で共有しない（repository-wide/ADR-0605 決定8） ---

contract_pattern := `:parameter/[^/]+/deployment-identity/service-contract$`

deny contains msg if {
	some c in lib.changes
	c.rc.type == "aws_ram_resource_association"
	arn := c.rc.change.after.resource_arn
	is_string(arn)
	regex.match(contract_pattern, arn)
	msg := sprintf("[PLAN-SCI-05] %s: %s が、払い出しの契約の parameter %s を RAM の共有に付けています", [c.path, c.rc.address, arn])
}

# 契約の parameter を作る入力で、共有の対象が plan で決まらない association は、契約の parameter でないと確かめられない。
deny contains msg if {
	some c in lib.changes
	c.rc.type == "aws_ram_resource_association"
	object.get(c.rc.change.after_unknown, "resource_arn", false) == true
	some p in lib.changes
	p.path == c.path
	p.rc.type == "aws_ssm_parameter"
	endswith(lib.strip_index(p.rc.address), ".aws_ssm_parameter.service_contract")
	msg := sprintf("[PLAN-SCI-05] %s: %s の共有の対象が plan で決まらず、払い出しの契約の parameter でないことを確かめられません", [c.path, c.rc.address])
}

# --- SCI-06: backend の role は同じ instance の払い出しの backend だけ、資源の role は払い出しの state・出力に触れない（決定3・4） ---

backend_actions := {"s3:listbucket", "s3:getobject", "s3:putobject", "s3:deleteobject", "ssm:getparameter"}

deny contains msg if {
	some p in policies
	p.key == "backend"
	some s in allows(p.r)
	some a in actions(s)
	not a in backend_actions
	msg := sprintf("[PLAN-SCI-06] %s: %s の Allow に、払い出しの backend のほかの Action %s があります", [p.r.document.path, p.r.document.address, a])
}

# Action と Resource の組（生成元: deployment-identity の service_ci.tf の backend の文）。
backend_pair(p, "s3:listbucket", x) if regex.match(sprintf(`%s$`, [svc_bucket(p, "tfstate")]), x)

backend_pair(p, a, x) if {
	a in {"s3:getobject", "s3:putobject"}
	regex.match(sprintf(`%s/%s(\.tflock)?$`, [svc_bucket(p, "tfstate"), state_key_pattern]), x)
}

backend_pair(p, "s3:deleteobject", x) if regex.match(sprintf(`%s/%s\.tflock$`, [svc_bucket(p, "tfstate"), state_key_pattern]), x)

# 払い出しの契約の state の key の形（deployment-identity の variables.tf の service.state_keys の validation と同じ）。
state_key_pattern := `([A-Za-z0-9_.-]+/)*[A-Za-z0-9_.-]+\.tfstate`

backend_pair(p, "s3:putobject", x) if regex.match(sprintf(`%s/apply/\*$`, [svc_bucket(p, "tfapply")]), x)

backend_pair(p, "ssm:getparameter", x) if regex.match(contract_arn(p), x)

deny contains msg if {
	some p in policies
	p.key == "backend"
	some s in allows(p.r)
	some a in actions(s)
	a in backend_actions
	some x in resources(s)
	not backend_pair(p, a, x)
	msg := sprintf("[PLAN-SCI-06] %s: %s の %s の Resource %s が、同じ instance の払い出しの state・lock・apply の出力・契約の parameter のうち、その Action に当たるものではありません", [p.r.document.path, p.r.document.address, a, x])
}

deny contains msg if {
	some p in policies
	p.key == "backend"
	some s in allows(p.r)
	count(resources(s)) == 0
	msg := sprintf("[PLAN-SCI-06] %s: %s の Allow が Resource を持ちません", [p.r.document.path, p.r.document.address])
}

deny contains msg if {
	some p in policies
	p.key == "resource"
	some s in allows(p.r)
	some a in actions(s)
	resource_forbidden(a)
	msg := sprintf("[PLAN-SCI-06] %s: %s の Allow に、決めた kms の操作のほかの s3・kms の操作 %s があります。資源の role は払い出しの state と出力を扱いません", [p.r.document.path, p.r.document.address, a])
}

# 資源の role の s3 と kms の操作は、この集合の具体名だけ（deployment-identity/ADR-0003 決定4 の鍵の作成・管理と読み取り）。
# s3 は1つも持たない。ワイルドカードや集合の外の kms の操作は落とす。
resource_kms_actions := {
	"kms:createkey", "kms:tagresource", "kms:createalias", "kms:enablekeyrotation", "kms:putkeypolicy",
	"kms:describekey", "kms:getkeypolicy", "kms:getkeyrotationstatus", "kms:listresourcetags", "kms:listaliases",
}

resource_forbidden(a) if startswith(a, "s3:")

resource_forbidden(a) if {
	startswith(a, "kms:")
	not a in resource_kms_actions
}

resource_forbidden(a) if regex.match(`^([^:]*[*?][^:]*:|\*$)`, a)

# --- SCI-07: 役割ごとの boundary が、同じ instance の本リポジトリの3つの Bucket・2本の鍵と CI の role・policy の操作、
# boundary の解除と統制の変更を拒む（決定5） ---

refused_all_resources(r) := {x |
	some s in lib.statements(r.body)
	s.Effect == "Deny"
	actions(s) == {"*"}
	not s.Condition
	some x in resources(s)
}

# boundary の Deny が名指す本リポジトリの Bucket（<project>-<env>-<種別>-<account>-<region>-an*）の account と region。
own_homes(b) := {[m[1], m[2]] |
	some x in refused_all_resources(b.r)
	m := regex.find_all_string_submatch_n(sprintf(`^arn:aws[a-z-]*:s3:::%s-%s-(?:tfstate|tfplan|tfapply)-([0-9]{12})-([a-z0-9-]+)-an\*$`, [re_escape(b.n.project), re_escape(b.n.env)]), x, 1)[0]
}

own_home(b) := {"account": h[0], "region": h[1]} if {
	hs := own_homes(b)
	count(hs) == 1
	some h in hs
}

required_refusals(b) := {
	"state Bucket": sprintf(`^arn:aws[a-z-]*:s3:::%s-%s-tfstate-%s-%s-an\*$`, [re_escape(b.n.project), re_escape(b.n.env), h.account, re_escape(h.region)]),
	"plan の出力の Bucket": sprintf(`^arn:aws[a-z-]*:s3:::%s-%s-tfplan-%s-%s-an\*$`, [re_escape(b.n.project), re_escape(b.n.env), h.account, re_escape(h.region)]),
	"apply の出力の Bucket": sprintf(`^arn:aws[a-z-]*:s3:::%s-%s-tfapply-%s-%s-an\*$`, [re_escape(b.n.project), re_escape(b.n.env), h.account, re_escape(h.region)]),
	"CI の role": sprintf(`^arn:aws[a-z-]*:iam::%s:role/%s-%s-ci-\*$`, [h.account, re_escape(b.n.project), re_escape(b.n.env)]),
	"CI の policy": sprintf(`^arn:aws[a-z-]*:iam::%s:policy/%s-%s-ci-\*$`, [h.account, re_escape(b.n.project), re_escape(b.n.env)]),
} if h := own_home(b)

deny contains msg if {
	some b in boundaries
	not own_home(b)
	msg := sprintf("[PLAN-SCI-07] %s: %s の条件なしの Deny（Action \"*\"）が名指す本リポジトリの Bucket の account と region が1つに決まりません（%v）", [b.r.document.path, b.r.document.address, own_homes(b)])
}

deny contains msg if {
	some b in boundaries
	some k, pattern in required_refusals(b)
	count({x | some x in refused_all_resources(b.r); regex.match(pattern, x)}) == 0
	msg := sprintf("[PLAN-SCI-07] %s: %s に、同じ instance の本リポジトリの %s を拒む条件なしの Deny（Action \"*\"）がありません", [b.r.document.path, b.r.document.address, k])
}

# 本リポジトリの state の鍵と出力の鍵（決定5）。鍵の ARN の値は boundary の文書だけからは区別できないので、同じ account と
# region の鍵の ARN を2本以上求める。
deny contains msg if {
	some b in boundaries
	h := own_home(b)
	count({x | some x in refused_all_resources(b.r); regex.match(sprintf(`^arn:aws[a-z-]*:kms:%s:%s:key/[0-9a-f-]+$`, [re_escape(h.region), h.account]), x)}) < 2
	msg := sprintf("[PLAN-SCI-07] %s: %s の条件なしの Deny（Action \"*\"）に、本リポジトリの state の鍵と出力の鍵の ARN がありません", [b.r.document.path, b.r.document.address])
}

required_refused_actions := {"iam:deleterolepermissionsboundary", "organizations:*", "sts:assumeroot"}

deny contains msg if {
	some b in boundaries
	some a in required_refused_actions
	count([s |
		some s in lib.statements(b.r.body)
		s.Effect == "Deny"
		not s.Condition
		resources(s) == ["*"]
		a in actions(s)
	]) == 0
	msg := sprintf("[PLAN-SCI-07] %s: %s に、%s を Resource \"*\" で拒む条件なしの Deny がありません", [b.r.document.path, b.r.document.address, a])
}

# --- SCI-10: role の inline policy が名指す払い出しの Bucket と、同じ instance の同じ役割の boundary が名指す本リポジトリの
# Bucket が、同じ account と region に在る（2つは別の入力から組まれる。state-backend/ADR-0002 決定1） ---

same_instance_boundary(p) := b if {
	some b in boundaries
	b.key == p.key
	b.r.document.path == p.r.document.path
	module_prefix(b.r.document.address) == module_prefix(p.r.document.address)
}

deny contains msg if {
	some p in policies
	h := home(p)
	b := same_instance_boundary(p)
	o := own_home(b)
	h != o
	msg := sprintf("[PLAN-SCI-10] %s: %s が名指す払い出しの Bucket の account と region %v が、同じ役割の boundary の本リポジトリの Bucket の %v と違います", [p.r.document.path, p.r.document.address, h, o])
}
