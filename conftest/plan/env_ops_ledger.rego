# ops-migrate の記録の Bucket（ops-ledger）を、それを呼ぶ workload root（env/log-archive）の mock の plan で照らす
# （repository-wide/ADR-0606 決定12・16、ops-ledger/ADR-0101・0102）。この入力には plan.input を掛けないので、入力の形もここで見る。
package plan.env_ops_ledger

import data.plan.lib

default decl := null

decl := data.policy_plan.ops_ledger

env_roots := object.get(data.policy_plan, "env_mock_roots", {})

want_version := object.get(data.policy_plan, "plan_format_version", null)

decl_keys := {"root", "bucket_policy", "object_lock", "key_policy", "retention_days", "roles"}

well_formed_decl if {
	is_object(decl)
	object.keys(decl) == decl_keys
	every k in ["root", "bucket_policy", "object_lock", "key_policy"] { is_string(decl[k]) }
	is_number(decl.retention_days)
	decl.retention_days >= 1
	is_object(decl.roles)
	count(decl.roles) > 0
	every e, r in decl.roles {
		regex.match(`^[a-z][a-z0-9-]*$`, e)
		is_object(r)
		object.keys(r) == {"plan", "apply", "verify"}
		every _, a in r {
			is_string(a)
			regex.match(`^arn:aws[a-z-]*:iam::[0-9]{12}:role/[A-Za-z0-9+=,.@_/-]+$`, a)
		}
	}
	count({a | some r in decl.roles; some a in r}) == 3 * count(decl.roles)
	is_object(env_roots)
	"plan.env_ops_ledger" in object.get(object.get(env_roots, decl.root, {}), "namespaces", [])
	is_string(want_version)
}

deny contains msg if {
	not well_formed_decl
	msg := "[PLAN-OPL-00] 宣言 ops_ledger・env_mock_roots・plan_format_version の形が違います（ops_ledger は root・bucket_policy・object_lock・key_policy・retention_days（1以上の数）・roles（env から plan・apply・verify の role の重ならない完全な ARN への object）だけを持ち、root が env_mock_roots に在り plan.env_ops_ledger を掛け、plan_format_version が文字列）"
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
	some address in [decl.bucket_policy, decl.object_lock, decl.key_policy]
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
	actions(s) == {"s3:putobject"}
	lib.as_array(s.Resource) == [objects]
	s.Condition == {"Null": {"s3:if-none-match": "true"}}
}

deny contains msg if {
	well_formed_decl
	bucket
	not if_none_match_enforced
	msg := sprintf("[PLAN-OPL-02] %s: %s に、すべての主体の %s への s3:PutObject だけを、s3:if-none-match の無い要求で拒む Deny がありません", [file.path, decl.bucket_policy, objects])
}

# 03: object と版の削除を、主体と条件の例外なく拒む。
deletion_denied if {
	some s in statements
	s.Effect == "Deny"
	everyone(s)
	plain(s)
	actions(s) == {"s3:deleteobject", "s3:deleteobjectversion"}
	lib.as_array(s.Resource) == [objects]
	not "Condition" in object.keys(s)
}

deny contains msg if {
	well_formed_decl
	bucket
	not deletion_denied
	msg := sprintf("[PLAN-OPL-03] %s: %s に、すべての主体の %s の s3:DeleteObject と s3:DeleteObjectVersion だけを条件なしで拒む Deny がありません", [file.path, decl.bucket_policy, objects])
}

# 04: Allow は、宣言の role の完全な ARN を名指す次の形だけ（ops-ledger/ADR-0102 決定3、deployment-identity/ADR-0201 決定27）。
# plan の書き込みは自分の session の manifest（aws:userid は `<role の ID>:<session の名前>`）だけ、apply の書き込みは env の接頭辞の下、
# 一覧と読み取りは apply と verify の role に版の一覧と版 ID を添えた読み取りだけ。Principal が "*" の文も、この形のどれかでなければ落とす。
principals(s) := {a | some a in lib.as_array(s.Principal.AWS)} if {
	is_object(s.Principal)
	object.keys(s.Principal) == {"AWS"}
}

shape_keys(s, keys) if {
	s.Effect == "Allow"
	object.keys(s) - {"Sid"} == keys
}

allow_shape(s, "plan-write", e) if {
	shape_keys(s, {"Effect", "Principal", "Action", "Resource"})
	principals(s) == {decl.roles[e].plan}
	lib.as_array(s.Action) == ["s3:PutObject"]
	s.Resource == sprintf("%s/%s/${aws:userid}/manifest.json", [bucket, e])
}

allow_shape(s, "apply-write", e) if {
	shape_keys(s, {"Effect", "Principal", "Action", "Resource"})
	principals(s) == {decl.roles[e].apply}
	lib.as_array(s.Action) == ["s3:PutObject"]
	s.Resource == sprintf("%s/%s/*", [bucket, e])
}

allow_shape(s, "list", e) if {
	shape_keys(s, {"Effect", "Principal", "Action", "Resource", "Condition"})
	principals(s) == {decl.roles[e].apply, decl.roles[e].verify}
	lib.as_array(s.Action) == ["s3:ListBucketVersions"]
	s.Resource == bucket
	s.Condition == {"StringLike": {"s3:prefix": [sprintf("%s/*", [e])]}}
}

allow_shape(s, "read", e) if {
	shape_keys(s, {"Effect", "Principal", "Action", "Resource"})
	principals(s) == {decl.roles[e].apply, decl.roles[e].verify}
	lib.as_array(s.Action) == ["s3:GetObjectVersion"]
	s.Resource == sprintf("%s/%s/*", [bucket, e])
}

allows := [s | some s in statements; s.Effect != "Deny"]

deny contains msg if {
	well_formed_decl
	bucket
	some s in allows
	not any_shape(s)
	msg := sprintf("[PLAN-OPL-04] %s: Deny でない文 %v が、宣言の env の role の、plan の manifest の書き込み・apply の書き込み・apply と verify の版の一覧と版 ID の読み取りのどの形でもありません", [file.path, object.get(s, "Sid", "(Sid なし)")])
}

any_shape(s) if {
	some e, _ in decl.roles
	some kind in {"plan-write", "apply-write", "list", "read"}
	allow_shape(s, kind, e)
}

deny contains msg if {
	well_formed_decl
	bucket
	some e, _ in decl.roles
	some kind in {"plan-write", "apply-write", "list", "read"}
	n := count([s | some s in allows; allow_shape(s, kind, e)])
	n != 1
	msg := sprintf("[PLAN-OPL-04] %s: env %s の %s の Allow が %d 件です（ちょうど1件を求めます）", [file.path, e, kind, n])
}

# 05: 記録の鍵の Key Policy の、宣言の role を名指す文は、1つの env の role だけを名指し、S3 を経て、その env の接頭辞の下の object
# の暗号化コンテキストだけで、role の役割の操作（plan は生成、apply は生成と復号、verify は復号）だけを許す（ops-ledger/ADR-0201 決定2）。
key_document := d if {
	some rc in changes_of(decl.key_policy)
	p := object.get(after(rc), "policy", null)
	is_string(p)
	d := json.unmarshal(p)
	is_object(d)
}

deny contains msg if {
	well_formed_decl
	file
	count(changes_of(decl.key_policy)) == 1
	not key_document
	msg := sprintf("[PLAN-OPL-00] %s: %s の文書が plan で決まらないか、JSON の object として読めません", [file.path, decl.key_policy])
}

key_statements := lib.as_array(object.get(key_document, "Statement", []))

role_of(a) := [e, kind] if {
	some e, r in decl.roles
	some kind, x in r
	x == a
}

role_actions := {"plan": {"kms:generatedatakey"}, "apply": {"kms:decrypt", "kms:generatedatakey"}, "verify": {"kms:decrypt"}}

# 条件は S3 を経ること（kms:ViaService）と、その env の接頭辞の下の object（StringLike の暗号化コンテキスト）の2つだけ。
# 否定の演算子（StringNotLike など）や、ほかの条件を持つ文は、許す範囲を限らないので数えない。
env_conditioned(s, e) if {
	object.keys(s.Condition) == {"StringEquals", "StringLike"}
	object.keys(s.Condition.StringEquals) == {"kms:ViaService"}
	is_string(s.Condition.StringEquals["kms:ViaService"])
	regex.match(`^s3\.[a-z0-9-]+\.amazonaws\.com$`, s.Condition.StringEquals["kms:ViaService"])
	object.keys(s.Condition.StringLike) == {"kms:EncryptionContext:aws:s3:arn"}
	lib.as_array(s.Condition.StringLike["kms:EncryptionContext:aws:s3:arn"]) == [sprintf("%s/%s/*", [bucket, e])]
}

key_statement_ok(s) if {
	s.Effect == "Allow"
	object.keys(s) - {"Sid"} == {"Effect", "Principal", "Action", "Resource", "Condition"}
	s.Resource == "*"
	ps := principals(s)
	envs := {role_of(a)[0] | some a in ps}
	count(envs) == 1
	every a in ps { role_of(a) }
	some e in envs
	every a in ps { actions(s) - role_actions[role_of(a)[1]] == set() }
	env_conditioned(s, e)
}

# role ごとに、形の正しい文が許す操作の和が、役割の操作とちょうど同じであること。
granted(a) := {x |
	some s in key_statements
	s.Effect == "Allow"
	a in principals(s)
	key_statement_ok(s)
	some x in actions(s)
}

deny contains msg if {
	well_formed_decl
	bucket
	some e, r in decl.roles
	some kind, a in r
	granted(a) != role_actions[kind]
	msg := sprintf("[PLAN-OPL-05] %s: Key Policy が env %s の %s の role に、形の正しい文で許す暗号操作 %v が、役割の %v と違います", [file.path, e, kind, sort(granted(a)), sort(role_actions[kind])])
}

deny contains msg if {
	well_formed_decl
	bucket
	some s in key_statements
	s.Effect == "Allow"
	some a in principals(s)
	role_of(a)
	not key_statement_ok(s)
	msg := sprintf("[PLAN-OPL-05] %s: Key Policy の文 %v が、1つの env の宣言の role に、S3 を経たその env の接頭辞の下の役割の暗号操作だけを許す形ではありません", [file.path, object.get(s, "Sid", "(Sid なし)")])
}
