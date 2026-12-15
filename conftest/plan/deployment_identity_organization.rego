# 管理アカウントの apply-identity と plan の role に付くすべての policy の、Organizations の Allow が、決定4 の完全な
# ARN と例外表の行（G1〜G4）の組に収まり、Organizations policy の作成を決定4 の1つの組（宣言した型と tag の無い要求に
# 限る文）だけで許すこと（deployment-identity/ADR-0201 決定4・13）。
# 文の Sid では見ない。
package plan.deployment_identity_organization

import data.plan.lib

di := object.get(data.policy_plan, "deployment_identity", {})

org_decl := object.get(di, "organization_policies", {})

structure_policy := object.get(org_decl, "structure", "")

policies_policy := object.get(org_decl, "policies", "")

delegated_admin_policy := object.get(org_decl, "delegated_admin", "")

role_docs(role) := {a |
	cfg := object.get(di, role, {})
	some a in array.concat([object.get(cfg, "policy", "")], object.get(cfg, "managed_policies", []))
	is_string(a)
	a != ""
}

roles := {"apply_identity_role", "plan_role"}

# 宣言した policy の API の型名（作成の条件の上限）。G4 の型の欄は、その小文字。
policy_types := {t | some t in object.get(org_decl, "policy_types", []); is_string(t)}

# 構造（terraform_data）の key と、その本文の policy の address（CI の権限の確かめと同じ宣言）。
structure_decl := object.get(di, "policy_structures", {})

structure_address := object.get(structure_decl, "structure", "")

# reference の plan は結合して読むので、組織・構造・付与は検査する文書と同じ plan のファイルの中で引く。
rc_in(path, address) := c.rc if {
	some c in lib.changes
	c.path == path
	c.rc.address == address
}

structure_input(path) := rc_in(path, structure_address).change.after.input if is_object(rc_in(path, structure_address).change.after.input)

structure_unknown(path) := object.get(object.get(rc_in(path, structure_address).change, "after_unknown", {}), "input", {})

# 本文が plan で決まらない policy は、構造の確定した部分を読む。決まらない Resource の要素は null で、照合から落ちる。
bodies contains {"path": r.document.path, "address": r.document.address, "body": r.body, "key": null} if some r in lib.readable

bodies contains {"path": d.path, "address": address, "body": structure_input(d.path)[k], "key": k} if {
	some k, cfg in object.get(structure_decl, "policies", {})
	address := object.get(cfg, "address", "")
	some d in lib.documents
	d.address == address
	lib.unknown(d)
	is_object(structure_input(d.path)[k])
}

# 構造の中で plan で決まらないのは、文の Resource の配列の要素だけを許す。それ以外の位置（Statement 全体、文、Action、
# Effect、Resource の配列そのもの）が決まらなければ、その部分を検査できないので落とす。
deferrable(path) if {
	count(path) == 4
	path[0] == "Statement"
	is_number(path[1])
	path[2] == "Resource"
	is_number(path[3])
}

structure_unknown_paths(file, k) := {path |
	u := object.get(structure_unknown(file), k, false)
	walk(u, [path, v])
	v == true
}

# 管理アカウントの plan では、組織の resource の Root の ARN を基準にする（organization-baseline の宣言の address）。
org_address := object.get(object.get(data.policy_plan, "organization_baseline", {}), "organization", "")

valid_root_arns(values) := {r.arn |
	some r in object.get(values, "roots", [])
	is_object(r)
	is_string(r.arn)
	regex.match(root_arn_pattern, r.arn)
}

root_arn_pattern := `^(arn:[a-z-]+:organizations::[0-9]{12}:)root/(o-[a-z0-9]{10,32})/r-([0-9a-z]{4,32})$`

# after で Root の ARN が1つに決まればそれを、決まらなければ変更前の Root を使う。
org_root_arns(path) := valid_root_arns(rc_in(path, org_address).change.after) if count(valid_root_arns(rc_in(path, org_address).change.after)) == 1

org_root_arns(path) := valid_root_arns(object.get(rc_in(path, org_address).change, "before", {})) if {
	count(valid_root_arns(rc_in(path, org_address).change.after)) != 1
	is_object(rc_in(path, org_address).change.before)
}

org_root_determined(path) if count(org_root_arns(path)) == 1

role_name(path, role) := rc_in(path, object.get(object.get(di, role, {}), "role", "")).change.after.name

target_role_names(path) := {n | some role in roles; n := role_name(path, role)}

# 宣言とは独立に、plan の付与から role を引く。managed policy は排他の attachment の ARN の、path と名前の完全な末尾で、
# inline policy は role の名前で照らす。宣言を更新せずに別の role へ付けた policy も、その role の文書として見る。
attached(path, address, role) if {
	rc := rc_in(path, address)
	rc.type == "aws_iam_policy"
	name := rc.change.after.name
	is_string(name)
	ppath := object.get(rc.change.after, "path", "/")
	is_string(ppath)
	some c in all_exclusives
	c.path == path
	c.rc.change.after.role_name == role_name(path, role)
	some a in object.get(c.rc.change.after, "policy_arns", [])
	is_string(a)
	endswith(a, concat("", [":policy", ppath, name]))
	same_account(a, object.get(rc.change.after, "arn", null))
	same_account(a, object.get(rc_in(path, object.get(object.get(di, role, {}), "role", "")).change.after, "arn", null))
}

# reference の mock の plan は1つのファイルに複数のアカウントを持つので、名前のほかに ARN のアカウントの欄も照らす。
# 照らす側の ARN が plan で決まらないか、アカウントの欄を読めなければ、名前だけで照らす。
same_account(_, other) if not arn_account(other)

same_account(a, other) if arn_account(a) == arn_account(other)

arn_account(x) := split(x, ":")[4] if {
	is_string(x)
	count(split(x, ":")) >= 6
	regex.match(`^[0-9]{12}$`, split(x, ":")[4])
}

attached(path, address, role) if {
	rc := rc_in(path, address)
	rc.type == "aws_iam_role_policy"
	rc.change.after.role == role_name(path, role)
}

# 付与先が決まっている排他の attachment は、module によらず role の名前で照らす。
all_exclusives contains c if {
	some c in lib.changes
	c.rc.type == "aws_iam_role_policy_attachments_exclusive"
}

# 付与先か一覧が決まらない attachment で落とすのは、deployment-identity の module の中のもの（CI の role の付与）だけに
# する。ほかの usecase の role の付与を対象にしない。
di_module := object.get(di, "module", "")

exclusives contains c if {
	di_module != ""
	some c in lib.changes
	c.rc.type == "aws_iam_role_policy_attachments_exclusive"
	startswith(c.rc.address, di_module)
}

doc_roles(path, address) := {role | some role in roles; address in role_docs(role)} | {role | some role in roles; attached(path, address, role)}

# role ごとの、読める文書（本文か構造）の Allow。
allows contains {"path": b.path, "role": role, "address": b.address, "statement": s} if {
	some b in bodies
	some role in doc_roles(b.path, b.address)
	some s in lib.statements(b.body)
	s.Effect == "Allow"
}

# 例外の pattern の基準。組織の resource が同じ plan に在ればその Root、無ければ（deployment-identity の reference の
# plan）組織の構成の policy の型の有効化と無効化の文の Root の完全な ARN から、partition・管理アカウント・組織 ID・
# Root ID を取る。
root_anchors(path) := {m |
	some b in bodies
	b.path == path
	b.address == structure_policy
	some s in lib.statements(b.body)
	s.Effect == "Allow"
	org_actions(s) == {"organizations:disablepolicytype", "organizations:enablepolicytype"}
	some r in lib.as_array(object.get(s, "Resource", []))
	is_string(r)
	m := regex.find_all_string_submatch_n(root_arn_pattern, r, 1)[0]
}

anchor(path) := regex.find_all_string_submatch_n(root_arn_pattern, r, 1)[0] if {
	arns := org_root_arns(path)
	count(arns) == 1
	some r in arns
}

anchor(path) := a if {
	not rc_in(path, org_address)
	count(root_anchors(path)) == 1
	some a in root_anchors(path)
}

org_action(a) if startswith(a, "organizations:")

org_actions(s) := {a | some a in lib.lower_all(object.get(s, "Action", [])); org_action(a)}

org_resources(s) := {r | some r in lib.as_array(object.get(s, "Resource", [])); contains(r, ":organizations::")}

# 与えない Action（決定3）。
forbidden := {
	"organizations:closeaccount", "organizations:removeaccountfromorganization", "organizations:deleteorganization",
	"organizations:leaveorganization", "organizations:tagresource", "organizations:untagresource",
}

g1_actions := {"organizations:describeorganizationalunit", "organizations:listaccountsforparent", "organizations:listparents", "organizations:listtagsforresource"}

g3_actions := {"organizations:describeaccount", "organizations:listparents", "organizations:listtagsforresource"}

g4_read_actions := {"organizations:describepolicy", "organizations:listtagsforresource"}

delegated_admin_actions := {"organizations:registerdelegatedadministrator", "organizations:deregisterdelegatedadministrator"}

# pattern の Resource が許される組。ARN は基準の partition・管理アカウント・組織 ID・Root ID と、宣言した型で完全に
# 決まり、可変は作った直後の ID だけ。
allowed_pattern(a, r) if {
	r == concat("", [anchor(a.path)[1], "ou/", anchor(a.path)[2], "/ou-", anchor(a.path)[3], "-*"])
	a.role == "apply_identity_role"
	a.address == structure_policy
	org_actions(a.statement) == g1_actions
}

allowed_pattern(a, r) if {
	r == concat("", [anchor(a.path)[1], "account/", anchor(a.path)[2], "/*"])
	a.role == "apply_identity_role"
	a.address == structure_policy
	org_actions(a.statement) in {{"organizations:moveaccount"}, g3_actions}
}

allowed_pattern(a, r) if {
	some t in policy_types
	r == concat("", [anchor(a.path)[1], "policy/", anchor(a.path)[2], "/", lower(t), "/p-*"])
	a.role == "apply_identity_role"
	a.address == policies_policy
	org_actions(a.statement) == g4_read_actions
}

allowed_pattern(a, r) if {
	create_policy_allowed(a)
	r == create_policy_resource(a.path)
}

# 作成（決定4）の組。apply-identity の role の -governance-6 の、Action が CreatePolicy だけの文で、Resource は基準の組織の
# policy/<組織 ID>/*/p-* の1つだけ、条件は organizations:PolicyType を宣言した型の空でない部分集合に限る StringEquals と、
# aws:TagKeys が無いことを求める Null の2つだけ。Action はほかのサービスのものも含めて読む。
create_policy_resource(path) := concat("", [anchor(path)[1], "policy/", anchor(path)[2], "/*/p-*"])

create_policy_allowed(a) if {
	a.role == "apply_identity_role"
	a.address == policies_policy
	acts := lib.as_array(object.get(a.statement, "Action", []))
	count(acts) == 1
	is_string(acts[0])
	lower(acts[0]) == "organizations:createpolicy"
	not "NotAction" in object.keys(a.statement)
	lib.as_array(object.get(a.statement, "Resource", [])) == [create_policy_resource(a.path)]
	cond := object.get(a.statement, "Condition", {})
	object.keys(cond) == {"StringEquals", "Null"}
	object.keys(cond.StringEquals) == {"organizations:PolicyType"}
	types := lib.as_array(cond.StringEquals["organizations:PolicyType"])
	count(types) > 0
	every t in types {
		t in policy_types
	}
	cond.Null == {"aws:TagKeys": "true"}
}

# 委任管理者の指定先のアカウント（決定3。群の外）。サービスの主体の条件で限る。
allowed_pattern(a, r) if {
	endswith(r, ":account/o-*/*")
	a.role == "apply_identity_role"
	a.address == delegated_admin_policy
	count(org_actions(a.statement)) > 0
	org_actions(a.statement) - delegated_admin_actions == set()
	principals := lib.as_array(object.get(object.get(a.statement, "Condition", {}), "StringEquals", {})["organizations:ServicePrincipal"])
	count(principals) > 0
	every sp in principals {
		regex.match(`^[a-z0-9.-]+\.amazonaws\.com$`, sp)
	}
}

deny contains msg if {
	count(role_docs("apply_identity_role")) == 0
	msg := "[PLAN-DIORG-00] data.policy_plan.deployment_identity.apply_identity_role（policy と managed_policies）が宣言されていません"
}

deny contains msg if {
	some k in ["structure", "policies", "delegated_admin"]
	not object.get(org_decl, k, "") in role_docs("apply_identity_role")
	msg := sprintf("[PLAN-DIORG-00] data.policy_plan.deployment_identity.organization_policies.%s が、apply-identity の role に付く policy として宣言されていません", [k])
}

deny contains msg if {
	some a in allows
	some act in lib.lower_all(object.get(a.statement, "Action", []))
	act in {"*", "organizations:*"}
	msg := sprintf("[PLAN-DIORG-01] %s（%s）: Allow の Action %q が Organizations のすべてを許します", [a.address, a.role, act])
}

deny contains msg if {
	some a in allows
	some act in org_actions(a.statement)
	act != "organizations:*"
	regex.match(`[*?]`, act)
	msg := sprintf("[PLAN-DIORG-01] %s（%s）: Organizations の Action %q に wildcard があります", [a.address, a.role, act])
}

deny contains msg if {
	some a in allows
	some act in org_actions(a.statement)
	act in forbidden
	msg := sprintf("[PLAN-DIORG-02] %s（%s）: 与えない Action %q を許しています", [a.address, a.role, act])
}

deny contains msg if {
	some a in allows
	count(org_actions(a.statement)) > 0
	some r in org_resources(a.statement)
	regex.match(`[*?]`, r)
	not allowed_pattern(a, r)
	msg := sprintf("[PLAN-DIORG-03] %s（%s）: Organizations の Allow の Resource %q は、決定4 の完全な ARN でも、例外表の行の組でもありません", [a.address, a.role, r])
}

deny contains msg if {
	some a in allows
	a.role == "plan_role"
	count(org_actions(a.statement)) > 0
	some r in org_resources(a.statement)
	regex.match(`[*?]`, r)
	msg := sprintf("[PLAN-DIORG-04] %s: plan の role の Organizations の Allow に pattern の Resource %q があります", [a.address, r])
}

# 作成は、決定4 の組（create_policy_allowed）の外では、Resource によらず与えない。
deny contains msg if {
	some a in allows
	"organizations:createpolicy" in org_actions(a.statement)
	not create_policy_allowed(a)
	msg := sprintf("[PLAN-DIORG-05] %s（%s）: Organizations policy の作成（organizations:CreatePolicy）を、決定4 の組（-governance-6 の、組織の policy/*/p-* への、宣言した型と tag の無い要求に限る文）の外で許しています", [a.address, a.role])
}

# NotAction の Allow は、列挙の外の Action として作成を含みうるので、作成を名指して除かない限り落とす。
deny contains msg if {
	some a in allows
	"NotAction" in object.keys(a.statement)
	count({"organizations:createpolicy", "organizations:*"} & {lower(x) | some x in lib.as_array(a.statement.NotAction); is_string(x)}) == 0
	msg := sprintf("[PLAN-DIORG-05] %s（%s）: NotAction の Allow が、Organizations policy の作成（organizations:CreatePolicy）を除いていません", [a.address, a.role])
}

# 例外の pattern を使うのに、その基準（Root の完全な ARN）が1つに決まらない。
deny contains msg if {
	some a in allows
	count(org_actions(a.statement)) > 0
	some r in org_resources(a.statement)
	regex.match(`[*?]`, r)
	a.address != delegated_admin_policy
	not anchor(a.path)
	msg := sprintf("[PLAN-DIORG-00] %s（%s）: 例外の pattern %q の基準になる、%s の型の有効化と無効化の文の Root の完全な ARN が1つに決まりません", [a.address, a.role, r, structure_policy])
}

# 組織の resource の Root と違う Root の ARN を、組織の policy が名指す。
deny contains msg if {
	some a in allows
	count(org_root_arns(a.path)) > 0
	count(org_actions(a.statement)) > 0
	some r in org_resources(a.statement)
	contains(r, ":root/")
	not r in org_root_arns(a.path)
	msg := sprintf("[PLAN-DIORG-03] %s（%s）: Root の ARN %q が、組織（%s）の Root ではありません", [a.address, a.role, r, org_address])
}

deny contains msg if {
	some c in lib.changes
	c.rc.address == org_address
	not org_root_determined(c.path)
	msg := sprintf("[PLAN-DIORG-00] %s: 組織（%s）の Root の ARN が plan から1つに決まりません", [c.path, org_address])
}

deny contains msg if {
	some b in bodies
	is_string(b.key)
	some path in structure_unknown_paths(b.path, b.key)
	not deferrable(path)
	msg := sprintf("[PLAN-DIORG-00] %s の本文の代わりに読む構造の %s の %v が plan で決まりません。決まらなくてよいのは文の Resource の要素だけです", [b.address, b.key, path])
}

deny contains msg if {
	some b in bodies
	is_string(b.key)
	some s in lib.statements(b.body)
	not well_formed_statement(s)
	msg := sprintf("[PLAN-DIORG-00] %s の本文の代わりに読む構造の %s に、Effect と Action を読めない文があります", [b.address, b.key])
}

well_formed_statement(s) if {
	is_object(s)
	is_string(s.Effect)
	is_string(s.Action)
}

well_formed_statement(s) if {
	is_object(s)
	is_string(s.Effect)
	is_array(s.Action)
	every a in s.Action {
		is_string(a)
	}
}

# 排他の attachment の付与先か一覧が plan で決まらなければ、どの role に付くかを照らせないので落とす。
deny contains msg if {
	some c in exclusives
	may_target(c)
	not exclusive_known(c.rc)
	msg := sprintf("[PLAN-DIORG-00] %s の role か policy の ARN の一覧が plan で決まらず、組織の policy の付与先を照らせません", [c.rc.address])
}

# 付与先が検査対象の role か、role の名前が決まらず対象でないと言えない attachment。
may_target(c) if not is_string(c.rc.change.after.role_name)

may_target(c) if c.rc.change.after.role_name in target_role_names(c.path)

exclusive_known(rc) if {
	is_string(rc.change.after.role_name)
	is_array(rc.change.after.policy_arns)
	every a in rc.change.after.policy_arns {
		is_string(a)
	}
}

deny contains msg if {
	count(policy_types) == 0
	msg := "[PLAN-DIORG-00] data.policy_plan.deployment_identity.organization_policies.policy_types（G4 の型の欄）が宣言されていません"
}

# 本文が plan で決まらない組織の policy は、構造の確定した部分を読む。構造も読めなければ、検査を飛ばさずに落とす。
deny contains msg if {
	some _, cfg in object.get(structure_decl, "policies", {})
	address := object.get(cfg, "address", "")
	some d in lib.documents
	d.address == address
	lib.unknown(d)
	not address in {b.address | some b in bodies; b.path == d.path}
	msg := sprintf("[PLAN-DIORG-00] %s: %s の本文が plan で決まらず、構造（%s）の対応する key も読めません", [d.path, address, structure_address])
}

# 管理アカウントの plan（委任管理者の policy が在る plan のファイル）に、組織の構成と Organizations policy の文書が
# 読めなければ、検査する文書が0件のまま通さない。
deny contains msg if {
	some c in lib.changes
	c.rc.address == delegated_admin_policy
	some address in [structure_policy, policies_policy]
	not address in {b.address | some b in bodies; b.path == c.path}
	not unknown_in(c.path, address)
	msg := sprintf("[PLAN-DIORG-00] %s: 管理アカウントの plan に、%s の読める本文がありません", [c.path, address])
}

unknown_in(path, address) if {
	some d in lib.documents
	d.path == path
	d.address == address
	lib.unknown(d)
}

# 本文の代わりに読む構造は、空でない Statement の配列を持つ。
deny contains msg if {
	some b in bodies
	is_string(b.key)
	not nonempty_statements(b.body)
	msg := sprintf("[PLAN-DIORG-00] %s の本文の代わりに読む構造の %s に、空でない Statement の配列がありません", [b.address, b.key])
}

nonempty_statements(body) if {
	is_array(body.Statement)
	count(body.Statement) > 0
}

deny contains msg if {
	structure_policy != ""
	structure_policy == policies_policy
	msg := "[PLAN-DIORG-00] organization_policies の structure と policies が同じ policy です"
}
