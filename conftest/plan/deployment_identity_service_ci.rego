# サービス基盤のリポジトリの CI の4つの role の inline policy と boundary の付与（deployment-identity/ADR-0003 決定3・5）。
# 払い出しを持つ instance にだけ在る。在ることは PLAN-RINV-02 が、信頼条件は PLAN-TRUST が見る。
package plan.deployment_identity_service_ci

import data.plan.lib

role_policy_pattern := `\.module\.github_oidc\.aws_iam_role_policy\.service\["([a-z]+)"\]$`

role_pattern := `\.module\.github_oidc\.aws_iam_role\.service\["([a-z]+)"\]$`

key_of(pattern, address) := regex.find_all_string_submatch_n(pattern, address, 1)[0][1]

policies contains {"key": key_of(role_policy_pattern, r.document.address), "r": r} if {
	some r in lib.readable
	r.document.type == "aws_iam_role_policy"
	regex.match(role_policy_pattern, r.document.address)
}

allows(r) := [s | some s in lib.statements(r.body); s.Effect == "Allow"]

actions(s) := {lower(a) | some a in lib.as_array(object.get(s, "Action", []))}

# 払い出しの Bucket の名前（<project>-svc-<env>-<種別>-...。state-backend/ADR-0002 決定5）。
svc_bucket(kind) := sprintf(`^arn:aws[a-z-]*:s3:::[a-z0-9]+-svc-[a-z0-9]+-%s-[a-z0-9-]+`, [kind])

# --- SCI-01: plan の role の変更系は、払い出した plan の出力の Bucket の中の object への s3:PutObject だけ（決定3） ---

# 読み取りの語彙。これと s3:putobject のほかの Action を plan の role に置かない。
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
	some res in plan_output_violations(s)
	msg := sprintf("[PLAN-SCI-01] %s: %s の s3:PutObject の Resource %v が、払い出した plan の出力の Bucket の中の object ではありません", [p.r.document.path, p.r.document.address, res])
}

plan_output_violations(s) := ({res |
	some res in lib.as_array(object.get(s, "Resource", []))
	not regex.match(sprintf(`%s/[^*]+/\*$`, [svc_bucket("tfplan")]), res)
} | {"NotResource" | s.NotResource}) | {"(Resource が無い)" | count(lib.as_array(object.get(s, "Resource", []))) == 0}

# --- SCI-02: lock の解除の role（決定3、state-backend/ADR-0002 決定4） ---

unlock_shape(s) := "list" if {
	actions(s) == {"s3:listbucket"}
	res := lib.as_array(object.get(s, "Resource", []))
	count(res) == 1
	regex.match(sprintf(`%s$`, [svc_bucket("tfstate")]), res[0])
	object.keys(s.Condition) == {"StringEquals"}
	object.keys(s.Condition.StringEquals) == {"s3:prefix"}
	prefixes := lib.as_array(s.Condition.StringEquals["s3:prefix"])
	count(prefixes) > 0
	every x in prefixes {
		lock_key(x)
	}
}

unlock_shape(s) := "object" if {
	actions(s) == {"s3:deleteobject", "s3:getobject"}
	not s.Condition
	res := lib.as_array(object.get(s, "Resource", []))
	count(res) > 0
	every x in res {
		regex.match(sprintf(`%s/[^*?]+\.tflock$`, [svc_bucket("tfstate")]), x)
	}
}

lock_key(x) if {
	is_string(x)
	regex.match(`^[^*?]+\.tflock$`, x)
}

deny contains msg if {
	some p in policies
	p.key == "unlock"
	some s in lib.statements(p.r.body)
	not unlock_shape(s)
	msg := sprintf("[PLAN-SCI-02] %s: %s の文 %v が、lock の object の prefix に限った s3:ListBucket と、lock の object への s3:GetObject・s3:DeleteObject のどちらの形でもありません", [p.r.document.path, p.r.document.address, object.get(s, "Sid", "")])
}

deny contains msg if {
	some p in policies
	p.key == "unlock"
	some shape in {"list", "object"}
	count([s | some s in lib.statements(p.r.body); unlock_shape(s) == shape]) != 1
	msg := sprintf("[PLAN-SCI-02] %s: %s に %s の形の文がちょうど1つありません", [p.r.document.path, p.r.document.address, shape])
}

# --- SCI-03: IAM の role の作成・変更は資源の role だけが、用途ごとの boundary を条件に持つ（決定5） ---

role_write_actions := {
	"iam:createrole", "iam:deleterole", "iam:deleterolepolicy", "iam:detachrolepolicy", "iam:putrolepermissionsboundary",
	"iam:putrolepolicy", "iam:updateassumerolepolicy", "iam:updaterole", "iam:updateroledescription", "iam:attachrolepolicy",
	"iam:deleterolepermissionsboundary", "iam:createpolicy", "iam:createpolicyversion", "iam:setdefaultpolicyversion",
	"iam:deletepolicy", "iam:deletepolicyversion", "iam:passrole",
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
	not gated_ok(p.key, s, t)
	msg := sprintf("[PLAN-SCI-03] %s: %s が %s を許しています。IAM の role の作成・変更は資源の role だけが、用途ごとの boundary を iam:PermissionsBoundary の StringEquals に持って許します", [p.r.document.path, p.r.document.address, t])
}

gated_ok(key, s, t) if {
	key == "resource"
	t in boundary_gated
	not lib.iam_wildcard(concat(",", actions(s)))
	object.keys(s.Condition) == {"StringEquals"}
	object.keys(s.Condition.StringEquals) == {"iam:PermissionsBoundary"}
	b := s.Condition.StringEquals["iam:PermissionsBoundary"]
	is_string(b)
	regex.match(`^arn:aws[a-z-]*:iam::[0-9]{12}:policy/[a-z0-9]+-[a-z0-9]+-ci-boundary-image-registry$`, b)
}

# --- SCI-04: 4つの role それぞれに、同じ役割の boundary が付く（決定5） ---

roles contains {"key": key_of(role_pattern, c.rc.address), "c": c} if {
	some c in lib.changes
	c.rc.type == "aws_iam_role"
	regex.match(role_pattern, c.rc.address)
	c.rc.change.actions != ["delete"]
	c.rc.change.actions != ["forget"]
}

boundary_name(key) := sprintf("-ci-service-%s-boundary", [key])

deny contains msg if {
	some x in roles
	not boundary_attached(x)
	msg := sprintf("[PLAN-SCI-04] %s: %s の permissions_boundary が、同じ役割の boundary（*%s）ではありません", [x.c.path, x.c.rc.address, boundary_name(x.key)])
}

boundary_attached(x) if {
	b := x.c.rc.change.after.permissions_boundary
	is_string(b)
	regex.match(sprintf(`^arn:aws[a-z-]*:iam::[0-9]{12}:policy/[a-z0-9]+-[a-z0-9]+%s$`, [boundary_name(x.key)]), b)
}

# 作成の plan では boundary の ARN が決まらない。同じ入力で同じ役割の boundary の policy を作るときだけ認める。
boundary_attached(x) if {
	object.get(x.c.rc.change.after_unknown, "permissions_boundary", false) == true
	some c in lib.changes
	c.path == x.c.path
	c.rc.type == "aws_iam_policy"
	endswith(c.rc.address, sprintf(`.aws_iam_policy.service_boundary[%q]`, [x.key]))
	"create" in c.rc.change.actions
}

# --- SCI-05: 払い出しの契約の parameter を RAM で共有しない（repository-wide/ADR-0605 決定8） ---

deny contains msg if {
	some c in lib.changes
	c.rc.type == "aws_ram_resource_association"
	arn := c.rc.change.after.resource_arn
	is_string(arn)
	regex.match(`:parameter/[^/]+/deployment-identity/service-contract$`, arn)
	msg := sprintf("[PLAN-SCI-05] %s: %s が、払い出しの契約の parameter %s を RAM の共有に付けています", [c.path, c.rc.address, arn])
}

# --- SCI-06: backend の role は払い出しの backend だけ、資源の role は払い出しの state・出力の object に触れない（決定3・4） ---

backend_actions := {"s3:listbucket", "s3:getobject", "s3:putobject", "s3:deleteobject", "ssm:getparameter"}

deny contains msg if {
	some p in policies
	p.key == "backend"
	some s in allows(p.r)
	some a in actions(s)
	not a in backend_actions
	msg := sprintf("[PLAN-SCI-06] %s: %s の Allow に、払い出しの backend のほかの Action %s があります", [p.r.document.path, p.r.document.address, a])
}

deny contains msg if {
	some p in policies
	p.key == "resource"
	some s in allows(p.r)
	some a in actions(s)
	regex.match(`^(s3|kms):(\*|.*(object|decrypt|encrypt|generatedatakey).*)$`, a)
	msg := sprintf("[PLAN-SCI-06] %s: %s の Allow に、object の読み書きか暗号の操作 %s があります。資源の role は払い出しの state と出力を扱いません", [p.r.document.path, p.r.document.address, a])
}

# --- SCI-07: 役割ごとの boundary が、本リポジトリの3つの Bucket と CI の role・policy の操作、boundary の解除と統制の変更を拒む（決定5） ---

boundary_pattern := `\.module\.github_oidc\.aws_iam_policy\.service_boundary\["([a-z]+)"\]$`

boundaries contains r if {
	some r in lib.readable
	r.document.type == "aws_iam_policy"
	regex.match(boundary_pattern, r.document.address)
}

deny_all_resources(r) := {x |
	some s in lib.statements(r.body)
	s.Effect == "Deny"
	actions(s) == {"*"}
	not s.Condition
	some x in lib.as_array(object.get(s, "Resource", []))
}

required_deny := {
	"state": `^arn:aws[a-z-]*:s3:::[a-z0-9]+-[a-z0-9]+-tfstate-[a-z0-9-]+\*$`,
	"plan": `^arn:aws[a-z-]*:s3:::[a-z0-9]+-[a-z0-9]+-tfplan-[a-z0-9-]+\*$`,
	"apply": `^arn:aws[a-z-]*:s3:::[a-z0-9]+-[a-z0-9]+-tfapply-[a-z0-9-]+\*$`,
	"ci-role": `^arn:aws[a-z-]*:iam::[0-9]{12}:role/[a-z0-9]+-[a-z0-9]+-ci-\*$`,
	"ci-policy": `^arn:aws[a-z-]*:iam::[0-9]{12}:policy/[a-z0-9]+-[a-z0-9]+-ci-\*$`,
}

deny contains msg if {
	some r in boundaries
	some k, pattern in required_deny
	count({x | some x in deny_all_resources(r); regex.match(pattern, x); not contains(x, "-svc-")}) == 0
	msg := sprintf("[PLAN-SCI-07] %s: %s に、本リポジトリの %s を拒む条件なしの Deny（Action \"*\"）がありません", [r.document.path, r.document.address, k])
}

required_deny_actions := {"iam:deleterolepermissionsboundary", "organizations:*", "sts:assumeroot"}

deny contains msg if {
	some r in boundaries
	some a in required_deny_actions
	count([s |
		some s in lib.statements(r.body)
		s.Effect == "Deny"
		not s.Condition
		lib.as_array(object.get(s, "Resource", [])) == ["*"]
		a in actions(s)
	]) == 0
	msg := sprintf("[PLAN-SCI-07] %s: %s に、%s を Resource \"*\" で拒む条件なしの Deny がありません", [r.document.path, r.document.address, a])
}
