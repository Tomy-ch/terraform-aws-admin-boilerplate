# github-oidc が生成する policy の、Condition の無い接頭辞の ARN の Allow を、宣言した文と両方向に照らす
# （repository-wide/ADR-0301 決定11、deployment-identity/ADR-0201 決定13）。identity root ごとの mock の plan を読む。
# この入力には plan.input を掛けないので、入力の形もここで見る。
package plan.env_deployment_identity_wildcard_allows

import data.plan.lib

default decl := null

decl := data.policy_plan.deployment_identity_wildcard_allows

env_roots := object.get(data.policy_plan, "env_mock_roots", {})

want_version := object.get(data.policy_plan, "plan_format_version", null)

this_package := "plan.env_deployment_identity_wildcard_allows"

policy_types := {"aws_iam_policy", "aws_iam_role_policy"}

# S3 の object の但し書き（repository-wide/ADR-0301 決定11）。例外表の確定した行は宣言 exception_rows が持つ。
s3_object_basis := "S3 object"

in_progress_pattern := `^直す途中（群([0-9]+)）$`

strings_set(xs) if {
	is_array(xs)
	count(xs) > 0
	every x in xs { is_string(x) }
	count({x | some x in xs}) == count(xs)
}

well_formed_statement(s) if {
	is_object(s)
	object.keys(s) == {"address", "sid", "roots", "basis"}
	is_string(s.address)
	is_string(s.sid)
	strings_set(s.roots)
	every r in s.roots { r in decl.roots }
	is_string(s.basis)
}

well_formed_decl if {
	is_object(decl)
	object.keys(decl) == {"roots", "exception_rows", "groups_in_progress", "statements"}
	strings_set(decl.roots)
	every r in decl.roots { this_package in object.get(object.get(env_roots, r, {}), "namespaces", []) }
	strings_set(decl.exception_rows)
	every e in decl.exception_rows { regex.match(`^[A-Z]+[0-9]+$`, e) }
	is_array(decl.groups_in_progress)
	every g in decl.groups_in_progress { is_string(g); regex.match(`^[0-9]+$`, g)}
	count({g | some g in decl.groups_in_progress}) == count(decl.groups_in_progress)
	is_array(decl.statements)
	every s in decl.statements { well_formed_statement(s) }
	is_string(want_version)
}

deny contains "[PLAN-WCA-00] 宣言 data.policy_plan.deployment_identity_wildcard_allows が無いか、roots・exception_rows・groups_in_progress・statements の形が違います。roots の各 root は env_mock_roots に在り、この package を namespaces に持つこと" if {
	not well_formed_decl
}

files_of(root) := [f | some f in input; lib.root_name(f.path) == root]

deny contains msg if {
	well_formed_decl
	some root in decl.roots
	n := count(files_of(root))
	n != 1
	msg := sprintf("[PLAN-WCA-00] identity root %s の入力が %d 件です（1件を期待）", [root, n])
}

deny contains msg if {
	well_formed_decl
	some root in decl.roots
	some f in files_of(root)
	not f.contents.plan_format_version == want_version
	msg := sprintf("[PLAN-WCA-00] %s: plan_format_version が宣言の %v ではありません", [f.path, want_version])
}

# github-oidc の module の下の address を、その module からの相対の形にする。
relative(address) := m[1] if {
	m := regex.find_all_string_submatch_n(`^(?:.*\.)?module\.github_oidc\.(aws_iam_(?:role_)?policy\..+)$`, address, 1)[0]
}

documents contains {"root": root, "path": f.path, "address": relative(rc.address), "after": rc.change.after} if {
	well_formed_decl
	some root in decl.roots
	some f in files_of(root)
	some rc in f.contents.resource_changes
	rc.type in policy_types
	relative(rc.address)
	is_object(rc.change.after)
}

parsed(d) := body if {
	is_string(d.after.policy)
	body := json.unmarshal(d.after.policy)
	is_object(body)
}

# 削除と管理から外す変更は after を持たないので、documents に入らない。
deny contains msg if {
	some d in documents
	not parsed(d)
	msg := sprintf("[PLAN-WCA-00] %s: %s の policy が plan で決まらないか、JSON の文書として読めません", [d.path, d.address])
}

# ARN の region の欄だけが * のものは、決定11 の region の但し書きの対象で、ここでは数えない。
region_only(r) if {
	parts := split(r, ":")
	count(parts) >= 6
	parts[0] == "arn"
	contains(parts[3], "*")
	not contains(concat(":", array.concat(array.slice(parts, 0, 3), [parts[4]])), "*")
	not contains(concat(":", array.slice(parts, 5, count(parts))), "*")
}

prefixed(r) if {
	is_string(r)
	r != "*"
	contains(r, "*")
	not region_only(r)
}

unconditioned(s) if not s.Condition

unconditioned(s) if s.Condition == {}

found contains {"root": d.root, "address": d.address, "sid": object.get(s, "Sid", ""), "path": d.path} if {
	some d in documents
	some s in lib.statements(parsed(d))
	is_object(s)
	s.Effect == "Allow"
	unconditioned(s)
	some r in lib.as_array(object.get(s, "Resource", []))
	prefixed(r)
}

declared contains {"root": r, "address": s.address, "sid": s.sid} if {
	well_formed_decl
	some s in decl.statements
	some r in s.roots
}

deny contains msg if {
	some x in found
	x.sid == ""
	msg := sprintf("[PLAN-WCA-01] %s: %s に、Condition の無い接頭辞の ARN の Allow で Sid の無い文があります。Sid を付けて宣言してください", [x.path, x.address])
}

deny contains msg if {
	some x in found
	x.sid != ""
	not {"root": x.root, "address": x.address, "sid": x.sid} in declared
	msg := sprintf("[PLAN-WCA-01] %s: %s の %s は、Condition の無い接頭辞の ARN の Allow で、data.policy_plan.deployment_identity_wildcard_allows に %s の行がありません。完全な ARN か Condition で限るか、例外表の行か但し書きを根拠に宣言してください", [x.path, x.address, x.sid, x.root])
}

deny contains msg if {
	some y in declared
	not {"root": y.root, "address": y.address, "sid": y.sid} in {{"root": x.root, "address": x.address, "sid": x.sid} | some x in found}
	msg := sprintf("[PLAN-WCA-02] 宣言の %s の %s（%s）が、その root の入力に、Condition の無い接頭辞の ARN の Allow として現れません。直したなら、宣言の行からその root を外してください", [y.address, y.sid, y.root])
}

deny contains msg if {
	well_formed_decl
	some i, s in decl.statements
	some j, t in decl.statements
	i < j
	s.address == t.address
	s.sid == t.sid
	msg := sprintf("[PLAN-WCA-03] 宣言に %s の %s の行が2つあります", [s.address, s.sid])
}

group_of(basis) := m[1] if {
	m := regex.find_all_string_submatch_n(in_progress_pattern, basis, 1)[0]
}

deny contains msg if {
	well_formed_decl
	some s in decl.statements
	not s.basis in decl.exception_rows
	s.basis != s3_object_basis
	not group_of(s.basis)
	msg := sprintf("[PLAN-WCA-03] 宣言の %s の %s の basis %q は、exception_rows の行、S3 object、直す途中（群N）のどれでもありません", [s.address, s.sid, s.basis])
}

deny contains msg if {
	well_formed_decl
	some e in decl.exception_rows
	count([s | some s in decl.statements; s.basis == e]) == 0
	msg := sprintf("[PLAN-WCA-03] exception_rows の %s を根拠にする行がありません。例外表から行を外したなら、一覧からも外してください", [e])
}

deny contains msg if {
	well_formed_decl
	some s in decl.statements
	g := group_of(s.basis)
	not g in decl.groups_in_progress
	msg := sprintf("[PLAN-WCA-03] 宣言の %s の %s は群 %s を名乗りますが、群 %s は groups_in_progress にありません", [s.address, s.sid, g, g])
}

deny contains msg if {
	well_formed_decl
	some g in decl.groups_in_progress
	count([s | some s in decl.statements; group_of(s.basis) == g]) == 0
	msg := sprintf("[PLAN-WCA-03] groups_in_progress の群 %s を名乗る行がありません。群が直し終えたなら、一覧から外してください", [g])
}
