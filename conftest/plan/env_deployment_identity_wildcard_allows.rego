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

# 入力のファイルの名前は宣言のキーから付く。名前と plan するディレクトリが食い違うと、1つの構成を2つの root として数える。
wired_root(r) if {
	m := regex.find_all_string_submatch_n(`^env-([a-z]+(?:-[a-z]+)*)-identity$`, r, 1)[0]
	object.get(object.get(env_roots, r, {}), "dir", null) == sprintf("env/%s/identity", [m[1]])
	this_package in object.get(object.get(env_roots, r, {}), "namespaces", [])
}

well_formed_combo(c) if {
	is_object(c)
	object.keys(c) == {"address", "sid", "actions", "resources", "condition"}
	is_string(c.address)
	is_string(c.sid)
	strings_set(c.actions)
	strings_set(c.resources)
	c.condition == null
}

well_formed_root_values if {
	is_object(decl.root_values)
	object.keys(decl.root_values) == {r | some r in decl.roots}
	every _, v in decl.root_values {
		is_object(v)
		every k, x in v {
			regex.match(`^[a-z_]+$`, k)

			# 値に * があると、置き換えた ARN が接頭辞の ARN になっても一致してしまう。
			is_string(x)
			regex.match(`^[A-Za-z0-9._:-]+$`, x)
		}
	}
}

# 組を持たない例外表の行は、組を持つ行と重ならず、借りる先は組を持つ行か null（組を例外表の第4列に書く行）。
well_formed_without_combos if {
	is_object(decl.exception_rows_without_combos)
	every e, ref in decl.exception_rows_without_combos {
		regex.match(`^[A-Z]+[0-9]+$`, e)
		not decl.exception_rows[e]
		borrowable(ref)
	}
}

borrowable(null)

borrowable(ref) if {
	is_string(ref)
	decl.exception_rows[ref]
}

well_formed_decl if {
	is_object(decl)
	object.keys(decl) == {"roots", "root_values", "exception_rows", "exception_rows_without_combos", "s3_object_statements", "groups_in_progress", "statements"}
	strings_set(decl.roots)
	every r in decl.roots { wired_root(r) }
	well_formed_root_values
	is_object(decl.exception_rows)
	every e, cs in decl.exception_rows {
		regex.match(`^[A-Z]+[0-9]+$`, e)
		is_array(cs)
		count(cs) > 0
		every c in cs { well_formed_combo(c) }
	}
	well_formed_without_combos
	is_array(decl.s3_object_statements)
	every c in decl.s3_object_statements { well_formed_combo(c) }
	is_array(decl.groups_in_progress)
	every g in decl.groups_in_progress { is_string(g); regex.match(`^[0-9]+$`, g)}
	count({g | some g in decl.groups_in_progress}) == count(decl.groups_in_progress)
	is_array(decl.statements)
	every s in decl.statements { well_formed_statement(s) }
	is_string(want_version)
}

deny contains "[PLAN-WCA-00] 宣言 data.policy_plan.deployment_identity_wildcard_allows が無いか、roots・root_values・exception_rows・exception_rows_without_combos・s3_object_statements・groups_in_progress・statements の形が違います。roots の各 root は env-<env>-identity の名前で、env_mock_roots に dir env/<env>/identity とこの package の namespaces を持つこと" if {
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
	not well_formed_file(f)
	msg := sprintf("[PLAN-WCA-00] %s: plan_format_version が宣言の %v でないか、resource_changes が配列ではありません", [f.path, want_version])
}

well_formed_file(f) if {
	f.contents.plan_format_version == want_version
	is_array(f.contents.resource_changes)
}

# identity root の deployment_identity の下の github-oidc の module（その下の子 module を含む）からの相対の address。
# address の形は問わない（形で絞ると、読めない形の address の policy が数えられないまま通る）。
github_oidc_prefix := "module.deployment_identity.module.github_oidc."

relative(address) := trim_prefix(address, github_oidc_prefix) if {
	is_string(address)
	startswith(address, github_oidc_prefix)
}

policy_changes contains {"root": root, "path": f.path, "address": relative(rc.address), "rc": rc} if {
	well_formed_decl
	some root in decl.roots
	some f in files_of(root)
	well_formed_file(f)
	some rc in f.contents.resource_changes
	is_object(rc)
	rc.type in policy_types
	relative(rc.address)
}

change_of(rc) := c if {
	c := object.get(rc, "change", null)
	is_object(c)
} else := {}

removing(rc) if object.get(change_of(rc), "actions", null) in {["delete"], ["forget"]}

documents contains {"root": c.root, "path": c.path, "address": c.address, "after": change_of(c.rc).after} if {
	some c in policy_changes
	not removing(c.rc)
	is_object(object.get(change_of(c.rc), "after", null))
}

parsed(d) := body if {
	is_string(d.after.policy)
	body := json.unmarshal(d.after.policy)
	is_object(body)
}

# 作る・変える policy の文書が無いか読めないと、その policy の文が数えられないまま通る。
deny contains msg if {
	some c in policy_changes
	not removing(c.rc)
	not is_object(object.get(change_of(c.rc), "after", null))
	msg := sprintf("[PLAN-WCA-00] %s: %s の変更の after がありません", [c.path, c.address])
}

deny contains msg if {
	some d in documents
	not parsed(d)
	msg := sprintf("[PLAN-WCA-00] %s: %s の policy が plan で決まらないか、JSON の文書として読めません", [d.path, d.address])
}

# Resource と NotResource は、値ではなくキーの有無で読む（null の値をキーの欠けとして通さない）。
well_formed_statement_doc(s) if {
	is_object(s)
	s.Effect in {"Allow", "Deny"}
	count({k | some k in ["Resource", "NotResource"]; k in object.keys(s)}) == 1
	resource_values(s)
	well_formed_condition(s)
}

resource_values(s) if {
	some k in ["Resource", "NotResource"]
	k in object.keys(s)
	strings_or_string(s[k])
}

strings_or_string(v) if is_string(v)

strings_or_string(v) if {
	is_array(v)
	count(v) > 0
	every x in v { is_string(x) }
}

well_formed_condition(s) if not "Condition" in object.keys(s)

well_formed_condition(s) if is_object(s.Condition)

statements_of(body) := xs if {
	xs := lib.as_array(body.Statement)
	count(xs) > 0
}

deny contains msg if {
	some d in documents
	body := parsed(d)
	not statements_of(body)
	msg := sprintf("[PLAN-WCA-00] %s: %s の policy に Statement がありません", [d.path, d.address])
}

deny contains msg if {
	some d in documents
	some s in statements_of(parsed(d))
	not well_formed_statement_doc(s)
	msg := sprintf("[PLAN-WCA-00] %s: %s の policy に、Effect・Resource（か NotResource）・Condition の形が読めない文があります", [d.path, d.address])
}

# NotResource の Allow は補集合を許すので、どの接頭辞の ARN より広い。
deny contains msg if {
	some d in documents
	some s in statements_of(parsed(d))
	is_object(s)
	s.Effect == "Allow"
	"NotResource" in object.keys(s)
	msg := sprintf("[PLAN-WCA-01] %s: %s の %s は NotResource を持つ Allow です", [d.path, d.address, object.get(s, "Sid", "")])
}

# ARN の region の欄がちょうど * で、ほかの欄に * が無いものは、決定11 の region の但し書きの対象で、ここでは数えない。
region_only(r) if {
	parts := split(r, ":")
	count(parts) >= 6
	parts[0] == "arn"
	parts[3] == "*"
	not contains(concat(":", array.concat(array.slice(parts, 0, 3), [parts[4]])), "*")
	not contains(concat(":", array.slice(parts, 5, count(parts))), "*")
}

prefixed(r) if {
	is_string(r)
	r != "*"
	contains(r, "*")
	not region_only(r)
}

unconditioned(s) if not "Condition" in object.keys(s)

unconditioned(s) if s.Condition == {}

found contains {"root": d.root, "address": d.address, "sid": object.get(s, "Sid", ""), "path": d.path} if {
	some d in documents
	some s in statements_of(parsed(d))
	well_formed_statement_doc(s)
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
	not s.basis in object.keys(decl.exception_rows)
	s.basis != s3_object_basis
	not group_of(s.basis)
	msg := sprintf("[PLAN-WCA-03] 宣言の %s の %s の basis %q は、exception_rows の行、S3 object、直す途中（群N）のどれでもありません", [s.address, s.sid, s.basis])
}

combos_of(basis) := decl.exception_rows[basis]

combos_of(basis) := decl.s3_object_statements if basis == s3_object_basis

confirmed(s) if s.basis in object.keys(decl.exception_rows)

confirmed(s) if s.basis == s3_object_basis

deny contains msg if {
	well_formed_decl
	some s in decl.statements
	confirmed(s)
	n := count([c | some c in combos_of(s.basis); c.address == s.address; c.sid == s.sid])
	n != 1
	msg := sprintf("[PLAN-WCA-03] 宣言の %s の %s（basis %s）の組が、その basis の下に %d 件です（1件を期待）", [s.address, s.sid, s.basis, n])
}

deny contains msg if {
	well_formed_decl
	some basis in array.concat([k | some k, _ in decl.exception_rows], [s3_object_basis])
	some c in combos_of(basis)
	count([s | some s in decl.statements; s.basis == basis; s.address == c.address; s.sid == c.sid]) != 1
	msg := sprintf("[PLAN-WCA-03] %s の組 %s の %s を根拠にする宣言の行が、ちょうど1つありません。行を外したなら、組も外してください", [basis, c.address, c.sid])
}

# 値は照らす policy から取らない（自分自身と一致してしまうため）。
expand(t, root) := strings.replace_n({sprintf("{%s}", [k]): v | some k, v in decl.root_values[root]}, t)

statements_with_sid(root, address, sid) := [st |
	some d in documents
	d.root == root
	d.address == address
	some st in statements_of(parsed(d))
	is_object(st)
	object.get(st, "Sid", null) == sid
]

action_set(st) := {lower(a) | some a in lib.as_array(st.Action)}

resource_set(st) := {r | some r in lib.as_array(st.Resource)}

combo_matches(st, c, root) if {
	st.Effect == "Allow"
	"Action" in object.keys(st)
	not "NotAction" in object.keys(st)
	"Resource" in object.keys(st)
	not "NotResource" in object.keys(st)

	# lower は文字列でない要素を黙って落とすので、集合を作る前に型を見る。
	every a in lib.as_array(st.Action) { is_string(a) }
	action_set(st) == {lower(a) | some a in c.actions}
	resource_set(st) == {expand(r, root) | some r in c.resources}
	condition_matches(st, c.condition)
}

condition_matches(st, null) if not "Condition" in object.keys(st)

deny contains msg if {
	well_formed_decl
	some s in decl.statements
	confirmed(s)
	some c in combos_of(s.basis)
	c.address == s.address
	c.sid == s.sid
	some r in c.resources
	some root in s.roots
	contains(expand(r, root), "{")
	msg := sprintf("[PLAN-WCA-04] %s の %s の組の Resource %s の記号を、root %s の root_values で置き換えられません", [s.address, s.sid, r, root])
}

deny contains msg if {
	well_formed_decl
	some s in decl.statements
	confirmed(s)
	some root in s.roots
	n := count(statements_with_sid(root, s.address, s.sid))
	n != 1
	msg := sprintf("[PLAN-WCA-04] %s: %s の %s の文が %d 件です（1件を期待）", [root, s.address, s.sid, n])
}

deny contains msg if {
	well_formed_decl
	some s in decl.statements
	confirmed(s)
	some c in combos_of(s.basis)
	c.address == s.address
	c.sid == s.sid
	some root in s.roots
	sts := statements_with_sid(root, s.address, s.sid)
	count(sts) == 1
	not combo_matches(sts[0], c, root)
	msg := sprintf("[PLAN-WCA-04] %s: %s の %s が、basis %s の組（Effect が Allow で、Action・Resource の集合と Condition が一致）と違います", [root, s.address, s.sid, s.basis])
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

# 接頭辞の ARN の文は 01 が拾うが、Resource を単独の * に広げた文は数える対象から外れる。確定した行の roots から
# その root を外せば、同じ Sid の文が照らされずに通る。完全な ARN や Condition で絞った文は、外してよい。
deny contains msg if {
	well_formed_decl
	some s in decl.statements
	confirmed(s)
	some root in decl.roots
	not root in s.roots
	some st in statements_with_sid(root, s.address, s.sid)
	st.Effect == "Allow"
	unconditioned(st)
	"*" in lib.as_array(object.get(st, "Resource", []))
	msg := sprintf("[PLAN-WCA-04] %s: %s の %s（basis %s）が Resource の * を持ちますが、宣言の行の roots にその root がありません", [root, s.address, s.sid, s.basis])
}
