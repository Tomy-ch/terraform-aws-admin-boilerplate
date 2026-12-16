# ops-migrate の記録の Bucket（ops-ledger）を、それを呼ぶ workload root（env/log-archive）の mock の plan で照らす
# （repository-wide/ADR-0606 決定12・16、ops-ledger/ADR-0101・0102）。この入力には plan.input を掛けないので、入力の形もここで見る。
package plan.env_ops_ledger

import data.plan.lib

default decl := null

decl := data.policy_plan.ops_ledger

env_roots := object.get(data.policy_plan, "env_mock_roots", {})

want_version := object.get(data.policy_plan, "plan_format_version", null)

decl_keys := {"root", "bucket_policy", "object_lock", "retention_days", "envs"}

well_formed_decl if {
	is_object(decl)
	object.keys(decl) == decl_keys
	every k in ["root", "bucket_policy", "object_lock"] { is_string(decl[k]) }
	is_number(decl.retention_days)
	decl.retention_days >= 1
	is_array(decl.envs)
	count(decl.envs) > 0
	every e in decl.envs {
		is_string(e)
		regex.match(`^[a-z][a-z0-9-]*$`, e)
	}
	count({e | some e in decl.envs}) == count(decl.envs)
	is_object(env_roots)
	"plan.env_ops_ledger" in object.get(object.get(env_roots, decl.root, {}), "namespaces", [])
	is_string(want_version)
}

deny contains msg if {
	not well_formed_decl
	msg := "[PLAN-OPL-00] 宣言 ops_ledger・env_mock_roots・plan_format_version の形が違います（ops_ledger は root・bucket_policy・object_lock・retention_days（1以上の数）・envs（重ならない env の名前の空でない並び）だけを持ち、root が env_mock_roots に在り plan.env_ops_ledger を掛け、plan_format_version が文字列）"
}

files := [f | some f in input; lib.root_name(f.path) == decl.root]

deny contains msg if {
	well_formed_decl
	count(files) != 1
	msg := sprintf("[PLAN-OPL-00] 入力に root %s の plan が %d 件です（ちょうど1件を求めます）", [decl.root, count(files)])
}

file := files[0] if {
	count(files) == 1
	files[0].contents.plan_format_version == want_version
	is_array(files[0].contents.resource_changes)
}

deny contains msg if {
	well_formed_decl
	some f in files
	not f.contents.plan_format_version == want_version
	msg := sprintf("[PLAN-OPL-00] %s: plan_format_version が %s ではありません（入力の形が変わった可能性があります）", [f.path, want_version])
}

deny contains msg if {
	well_formed_decl
	some f in files
	not is_array(f.contents.resource_changes)
	msg := sprintf("[PLAN-OPL-00] %s: resource_changes が配列ではありません", [f.path])
}

changes_of(address) := [rc |
	some rc in file.contents.resource_changes
	is_object(rc)
	object.get(rc, "mode", "managed") == "managed"
	lib.strip_index(object.get(rc, "address", "")) == address
]

after(rc) := a if {
	a := object.get(object.get(rc, "change", {}), "after", null)
	is_object(a)
} else := {}

deny contains msg if {
	well_formed_decl
	file
	some address in [decl.bucket_policy, decl.object_lock]
	n := count(changes_of(address))
	n != 1
	msg := sprintf("[PLAN-OPL-00] %s: %s が %d 件です（ちょうど1件を求めます）", [file.path, address, n])
}

# 01: 記録の各版を COMPLIANCE の宣言の日数でロックする（ops-ledger/ADR-0101、repository-wide/ADR-0606 決定16）。
retention := r if {
	some rc in changes_of(decl.object_lock)
	rules := object.get(after(rc), "rule", [])
	count(rules) == 1
	defaults := object.get(rules[0], "default_retention", [])
	count(defaults) == 1
	r := defaults[0]
}

deny contains msg if {
	well_formed_decl
	file
	count(changes_of(decl.object_lock)) == 1
	not compliant(retention)
	msg := sprintf("[PLAN-OPL-01] %s: %s の既定の保持が、COMPLIANCE の %d 日（years を持たない）ではありません（plan で決まらない値も含みます）", [file.path, decl.object_lock, decl.retention_days])
}

compliant(r) if {
	r.mode == "COMPLIANCE"
	r.days == decl.retention_days
	object.get(r, "years", null) == null
}

# Bucket Policy の文書。
document := d if {
	some rc in changes_of(decl.bucket_policy)
	p := object.get(after(rc), "policy", null)
	is_string(p)
	d := json.unmarshal(p)
	is_object(d)
}

statements := lib.as_array(object.get(document, "Statement", []))

deny contains msg if {
	well_formed_decl
	file
	count(changes_of(decl.bucket_policy)) == 1
	not document
	msg := sprintf("[PLAN-OPL-00] %s: %s の文書が plan で決まらないか、JSON の object として読めません", [file.path, decl.bucket_policy])
}

ledger_bucket_pattern := `^arn:aws[a-z-]*:s3:::[a-z0-9]+-log-archive-ops-ledger-[0-9]{12}-[a-z0-9-]+-an$`

buckets contains b if {
	some s in statements
	some res in lib.as_array(object.get(s, "Resource", []))
	is_string(res)
	b := split(res, "/")[0]
	regex.match(ledger_bucket_pattern, b)
}

bucket := b if {
	count(buckets) == 1
	some b in buckets
}

deny contains msg if {
	well_formed_decl
	document
	count(buckets) != 1
	msg := sprintf("[PLAN-OPL-00] %s: %s の Resource の記録の Bucket が1つに決まりません: %v", [file.path, decl.bucket_policy, sort(buckets)])
}

objects := sprintf("%s/*", [bucket])

actions(s) := {a | some a in lib.lower_all(object.get(s, "Action", []))}

everyone(s) if s.Principal == "*"

everyone(s) if s.Principal == {"AWS": "*"}

plain(s) if {
	every k in ["NotAction", "NotResource", "NotPrincipal"] { not k in object.keys(s) }
}

# 02: key が在れば失敗する条件付きの書き込み（If-None-Match）だけを受ける（repository-wide/ADR-0606 決定16）。
if_none_match_enforced if {
	some s in statements
	s.Effect == "Deny"
	everyone(s)
	plain(s)
	"s3:putobject" in actions(s)
	lib.as_array(s.Resource) == [objects]
	s.Condition == {"Null": {"s3:if-none-match": "true"}}
}

deny contains msg if {
	well_formed_decl
	bucket
	not if_none_match_enforced
	msg := sprintf("[PLAN-OPL-02] %s: %s に、すべての主体の %s への s3:PutObject を s3:if-none-match の無い要求で拒む Deny がありません", [file.path, decl.bucket_policy, objects])
}

# 03: object と版の削除を、主体と条件の例外なく拒む。
deletion_denied if {
	some s in statements
	s.Effect == "Deny"
	everyone(s)
	plain(s)
	{"s3:deleteobject", "s3:deleteobjectversion"} - actions(s) == set()
	lib.as_array(s.Resource) == [objects]
	not "Condition" in object.keys(s)
}

deny contains msg if {
	well_formed_decl
	bucket
	not deletion_denied
	msg := sprintf("[PLAN-OPL-03] %s: %s に、すべての主体の %s の s3:DeleteObject と s3:DeleteObjectVersion を条件なしで拒む Deny がありません", [file.path, decl.bucket_policy, objects])
}

# 04: plan の role の書き込みの Allow は、その env の plan の role だけを名指し、自分の session の manifest（aws:userid は
# `<role の ID>:<session の名前>`、session の名前は実行 ID）だけを許す（ops-ledger/ADR-0102 決定3、deployment-identity/ADR-0201 決定27）。
plan_role_env(a) := m[1] if {
	is_string(a)
	m := regex.find_all_string_submatch_n(`^arn:aws[a-z-]*:iam::[0-9]{12}:role/[a-z0-9]+-([a-z][a-z0-9-]*)-ci-ops-plan$`, a, 1)[0]
}

principals(s) := [a | some a in lib.as_array(object.get(object.get(s, "Principal", {}), "AWS", []))] if is_object(s.Principal)

principals(s) := [s.Principal] if not is_object(s.Principal)

plan_allows := [s |
	some s in statements
	s.Effect == "Allow"
	some a in principals(s)
	plan_role_env(a)
]

own_manifest_allow(s, e) if {
	plain(s)
	object.keys(s) - {"Sid"} == {"Effect", "Principal", "Action", "Resource"}
	every a in principals(s) { plan_role_env(a) == e }
	lib.as_array(s.Action) == ["s3:PutObject"]
	s.Resource == sprintf("%s/%s/${aws:userid}/manifest.json", [bucket, e])
}

deny contains msg if {
	well_formed_decl
	bucket
	some s in plan_allows
	not plan_allow_ok(s)
	msg := sprintf("[PLAN-OPL-04] %s: plan の role を名指す Allow %v が、1つの env の plan の role だけに、記録の Bucket の <env>/${aws:userid}/manifest.json への s3:PutObject だけを許す文ではありません", [file.path, object.get(s, "Sid", "(Sid なし)")])
}

plan_allow_ok(s) if {
	some e in decl.envs
	own_manifest_allow(s, e)
}

deny contains msg if {
	well_formed_decl
	bucket
	some e in decl.envs
	n := count([s | some s in plan_allows; own_manifest_allow(s, e)])
	n != 1
	msg := sprintf("[PLAN-OPL-04] %s: env %s の plan の role の manifest の書き込みの Allow が %d 件です（ちょうど1件を求めます）", [file.path, e, n])
}
