# ops-migrate の記録の Bucket（ops-ledger）を、それを呼ぶ workload root（env/log-archive）の mock の plan で照らす
# （repository-wide/ADR-0606 決定12・16・19、ops-ledger/ADR-0001・0101・0102・0201）。この入力には plan.input を掛けないので、入力の形もここで見る。
# 記録は経路ごとに1組（CI の経路の ci と手元の経路の local）の Bucket と鍵を持ち、各組に同じ規則を当てる。
package plan.env_ops_ledger

import data.plan.lib

default decl := null

decl := data.policy_plan.ops_ledger

env_roots := object.get(data.policy_plan, "env_mock_roots", {})

want_version := object.get(data.policy_plan, "plan_format_version", null)

decl_keys := {"root", "retention_days", "sets"}

set_keys := {"bucket_policy", "object_lock", "key_policy", "roles"}

address_keys := ["bucket_policy", "object_lock", "key_policy"]

# 組ごとの Bucket の名前の中ほどと、role の種類。手元の経路の break-glass の role は、CI の apply の role と同じ書き手の形を持ち、
# plan の書き手と読み手を持たない（ops-ledger/ADR-0001 決定3、ADR-0102 決定7）。
set_names := {"ci": "ops-ledger", "local": "ops-local"}

set_kinds := {"ci": {"plan", "apply", "verify"}, "local": {"break_glass"}}

writer_kinds := {"apply", "break_glass"}

reader_kinds := {"apply", "break_glass", "verify"}

well_formed_set(k, s) if {
	is_object(s)
	object.keys(s) == set_keys
	every x in address_keys { is_string(s[x]) }
	is_object(s.roles)
	count(s.roles) > 0
	every e, r in s.roles {
		regex.match(`^[a-z][a-z0-9-]*$`, e)
		is_object(r)
		object.keys(r) == set_kinds[k]
		every _, a in r {
			is_string(a)
			regex.match(`^arn:aws[a-z-]*:iam::[0-9]{12}:role/[A-Za-z0-9+=,.@_/-]+$`, a)
		}
	}
}

all_roles := [a | some s in decl.sets; some r in s.roles; some a in r]

all_addresses := [s[x] | some s in decl.sets; some x in address_keys]

well_formed_decl if {
	is_object(decl)
	object.keys(decl) == decl_keys
	is_string(decl.root)
	is_number(decl.retention_days)
	decl.retention_days >= 1
	is_object(decl.sets)
	object.keys(decl.sets) == object.keys(set_names)
	every k, s in decl.sets { well_formed_set(k, s) }
	count({a | some a in all_roles}) == count(all_roles)
	count({a | some a in all_addresses}) == count(all_addresses)
	is_object(env_roots)
	"plan.env_ops_ledger" in object.get(object.get(env_roots, decl.root, {}), "namespaces", [])
	is_string(want_version)
}

deny contains msg if {
	not well_formed_decl
	msg := "[PLAN-OPL-00] 宣言 ops_ledger・env_mock_roots・plan_format_version の形が違います（ops_ledger は root・retention_days（1以上の数）・sets だけを持ち、sets は ci と local だけを持ち、各組は bucket_policy・object_lock・key_policy の address と roles（env から、ci は plan・apply・verify の、local は break_glass の role の完全な ARN への object）だけを持ち、6つの address と両方の組のすべての role が重ならず、root が env_mock_roots に在り plan.env_ops_ledger を掛け、plan_format_version が文字列）"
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
	some s in decl.sets
	some x in address_keys
	n := count(changes_of(s[x]))
	n != 1
	msg := sprintf("[PLAN-OPL-00] %s: %s が %d 件です（ちょうど1件を求めます）", [file.path, s[x], n])
}

retention(k) := r if {
	some rc in changes_of(decl.sets[k].object_lock)
	rules := object.get(after(rc), "rule", [])
	count(rules) == 1
	defaults := object.get(rules[0], "default_retention", [])
	count(defaults) == 1
	r := defaults[0]
}

deny contains msg if {
	well_formed_decl
	file
	some k, s in decl.sets
	count(changes_of(s.object_lock)) == 1
	not compliant(retention(k))
	msg := sprintf("[PLAN-OPL-01] %s: %s の既定の保持が、COMPLIANCE の %d 日（years を持たない）ではありません（plan で決まらない値も含みます）", [file.path, s.object_lock, decl.retention_days])
}

# 01: 各組の Object Lock の設定は、その組の記録の Bucket に付く。作成の plan で bucket が決まらなければ、構成の bucket の
# 参照が同じ module の Bucket 1つだけを指すときに限り、その Bucket の名前で照らす。
lock_change(k) := rcs[0] if {
	rcs := changes_of(decl.sets[k].object_lock)
	count(rcs) == 1
}

bucket_name(k) := regex.replace(bucket(k), `^arn:aws[a-z-]*:s3:::`, "")

lock_bucket(k) := b if {
	b := object.get(after(lock_change(k)), "bucket", null)
	is_string(b)
}

lock_bucket(k) := referenced_bucket(lock_change(k)) if not is_string(object.get(after(lock_change(k)), "bucket", null))

# Bucket が決まらなければ照らせないので、拒む側に倒す。
lock_on_own_bucket(k) if lock_bucket(k) == bucket_name(k)

module_address(rc) := object.get(rc, "module_address", "")

config_module(maddr) := object.get(file.contents, array.concat(["configuration", "root_module"], [x | some i, n in split(lib.strip_index(maddr), "."); i % 2 == 1; some x in ["module_calls", n, "module"]]), null)

referenced_bucket(rc) := b if {
	maddr := module_address(rc)
	maddr != ""
	local := trim_prefix(lib.strip_index(rc.address), concat("", [lib.strip_index(maddr), "."]))
	rs := [r | some r in object.get(config_module(maddr), "resources", []); r.address == local]
	count(rs) == 1
	refs := object.get(rs[0], ["expressions", "bucket", "references"], null)
	is_array(refs)
	names := {m[1] | some x in refs; some m in regex.find_all_string_submatch_n(`^aws_s3_bucket\.([A-Za-z0-9_-]+)(\.(id|bucket))?$`, x, 1)}
	count(names) == 1
	some g in names
	every x in refs { x in {concat("", ["aws_s3_bucket.", g]), concat("", ["aws_s3_bucket.", g, ".id"]), concat("", ["aws_s3_bucket.", g, ".bucket"])} }
	target := concat("", [maddr, ".aws_s3_bucket.", g])
	bs := [x | some x in file.contents.resource_changes; is_object(x); object.get(x, "address", "") == target]
	count(bs) == 1
	b := object.get(after(bs[0]), "bucket", null)
	is_string(b)
}

deny contains msg if {
	well_formed_decl
	some k, s in decl.sets
	bucket(k)
	lock_change(k)
	not lock_on_own_bucket(k)
	msg := sprintf("[PLAN-OPL-01] %s: %s が、その組の記録の Bucket %s に付いていません（plan の bucket か、構成の bucket の参照が同じ module の Bucket 1つを指す形で照らします）", [file.path, s.object_lock, bucket_name(k)])
}

compliant(r) if {
	r.mode == "COMPLIANCE"
	r.days == decl.retention_days
	object.get(r, "years", null) == null
}

policy_document(address) := d if {
	some rc in changes_of(address)
	p := object.get(after(rc), "policy", null)
	is_string(p)
	d := json.unmarshal(p)
	is_object(d)
}

# 組ごとの値は部分の object の規則に置き、評価を1回にする。
statements_of[k] := lib.as_array(object.get(policy_document(s.bucket_policy), "Statement", [])) if some k, s in decl.sets

statements(k) := statements_of[k]

deny contains msg if {
	well_formed_decl
	file
	some s in decl.sets
	some x in ["bucket_policy", "key_policy"]
	count(changes_of(s[x])) == 1
	not policy_document(s[x])
	msg := sprintf("[PLAN-OPL-00] %s: %s の文書が plan で決まらないか、JSON の object として読めません", [file.path, s[x]])
}

bucket_pattern(k) := sprintf(`^arn:aws[a-z-]*:s3:::[a-z0-9]+-log-archive-%s-[0-9]{12}-[a-z0-9-]+-an$`, [set_names[k]])

buckets_of[k] := {b |
	some s in statements_of[k]
	some res in lib.as_array(object.get(s, "Resource", []))
	is_string(res)
	b := split(res, "/")[0]
	regex.match(bucket_pattern(k), b)
} if some k, _ in decl.sets

buckets(k) := buckets_of[k]

bucket_one[k] := b if {
	some k, bs in buckets_of
	count(bs) == 1
	some b in bs
}

bucket(k) := bucket_one[k]

deny contains msg if {
	well_formed_decl
	some k, s in decl.sets
	policy_document(s.bucket_policy)
	count(buckets(k)) != 1
	msg := sprintf("[PLAN-OPL-00] %s: %s の Resource の記録の Bucket（%s）が1つに決まりません: %v", [file.path, s.bucket_policy, set_names[k], sort(buckets(k))])
}

objects(k) := sprintf("%s/*", [bucket(k)])

actions(s) := {a | some a in lib.lower_all(object.get(s, "Action", []))}

everyone(s) if s.Principal == "*"

everyone(s) if s.Principal == {"AWS": "*"}

plain(s) if {
	every k in ["NotAction", "NotResource", "NotPrincipal"] { not k in object.keys(s) }
}

# 02: key が在れば失敗する条件付きの書き込み（If-None-Match）だけを受ける（repository-wide/ADR-0606 決定16）。
if_none_match_enforced(k) if {
	some s in statements(k)
	s.Effect == "Deny"
	everyone(s)
	plain(s)
	actions(s) == {"s3:putobject"}
	lib.as_array(s.Resource) == [objects(k)]
	s.Condition == {"Null": {"s3:if-none-match": "true"}}
}

deny contains msg if {
	well_formed_decl
	some k, s in decl.sets
	bucket(k)
	not if_none_match_enforced(k)
	msg := sprintf("[PLAN-OPL-02] %s: %s に、すべての主体の %s への s3:PutObject だけを、s3:if-none-match の無い要求で拒む Deny がありません", [file.path, s.bucket_policy, objects(k)])
}

# 02: 書き手でない主体の書き込みを、その組の書き手の role の集合で拒む（ops-ledger/ADR-0102 決定1・7）。
writers_of(k) := {a | some r in decl.sets[k].roles; some kind, a in r; kind != "verify"}

non_writer_denied(k) if {
	some s in statements(k)
	s.Effect == "Deny"
	everyone(s)
	plain(s)
	actions(s) == {"s3:putobject"}
	lib.as_array(s.Resource) == [objects(k)]
	object.keys(s.Condition) == {"ArnNotEquals"}
	object.keys(s.Condition.ArnNotEquals) == {"aws:PrincipalArn"}
	named := lib.as_array(s.Condition.ArnNotEquals["aws:PrincipalArn"])
	count(named) == count({a | some a in named})
	{a | some a in named} == writers_of(k)
}

deny contains msg if {
	well_formed_decl
	some k, s in decl.sets
	bucket(k)
	not non_writer_denied(k)
	msg := sprintf("[PLAN-OPL-02] %s: %s に、%s への s3:PutObject を、その組の書き手の role（%v）の外のすべての主体に拒む Deny がありません", [file.path, s.bucket_policy, objects(k), sort(writers_of(k))])
}

# 02: 各 env の書き手を、その env の接頭辞の下に閉じ込める（ops-ledger/ADR-0102 決定2・7）。同じアカウントの break-glass の
# role は AdministratorAccess を持つので、この Deny が書ける範囲を強制する。
env_writers(k, e) := {a | some kind, a in decl.sets[k].roles[e]; kind != "verify"}

scope_denied(k, e) if {
	some s in statements(k)
	s.Effect == "Deny"
	everyone(s)
	object.keys(s) - {"Sid"} == {"Effect", "Principal", "Action", "NotResource", "Condition"}
	actions(s) == {"s3:putobject"}
	lib.as_array(s.NotResource) == [sprintf("%s/%s/*", [bucket(k), e])]
	object.keys(s.Condition) == {"ArnEquals"}
	object.keys(s.Condition.ArnEquals) == {"aws:PrincipalArn"}
	named := lib.as_array(s.Condition.ArnEquals["aws:PrincipalArn"])
	count(named) == count({a | some a in named})
	{a | some a in named} == env_writers(k, e)
}

deny contains msg if {
	well_formed_decl
	some k, s in decl.sets
	bucket(k)
	some e, _ in s.roles
	not scope_denied(k, e)
	msg := sprintf("[PLAN-OPL-02] %s: %s に、env %s の書き手の role（%v）の %s/%s/* の外への s3:PutObject を拒む Deny がありません", [file.path, s.bucket_policy, e, sort(env_writers(k, e)), bucket(k), e])
}

deletion_denied(k) if {
	some s in statements(k)
	s.Effect == "Deny"
	everyone(s)
	plain(s)
	actions(s) == {"s3:deleteobject", "s3:deleteobjectversion"}
	lib.as_array(s.Resource) == [objects(k)]
	not "Condition" in object.keys(s)
}

deny contains msg if {
	well_formed_decl
	some k, s in decl.sets
	bucket(k)
	not deletion_denied(k)
	msg := sprintf("[PLAN-OPL-03] %s: %s に、すべての主体の %s の s3:DeleteObject と s3:DeleteObjectVersion だけを条件なしで拒む Deny がありません", [file.path, s.bucket_policy, objects(k)])
}

# assumed-role セッションの `${aws:userid}` は `<role の ID>:<session の名前>` に展開される。
principals(s) := {a | some a in lib.as_array(s.Principal.AWS)} if {
	is_object(s.Principal)
	object.keys(s.Principal) == {"AWS"}
}

roles_of(k, e, kinds) := {a | some kind, a in decl.sets[k].roles[e]; kind in kinds}

shapes(k) := {"apply-write", "list", "read"} | {"plan-write" | "plan" in set_kinds[k]}

# 文を Sid を除いた正規の形にして、組ごとの宣言から作った期待の形と比べる。Principal が AWS の object でない文は、
# principals が null になり、どの形にも合わない。
principals_or_null(s) := principals(s)

principals_or_null(s) := null if not principals(s)

canonical(s) := {
	"Effect": object.get(s, "Effect", null),
	"keys": object.keys(s) - {"Sid"},
	"principals": principals_or_null(s),
	"Action": lib.as_array(object.get(s, "Action", [])),
	"Resource": object.get(s, "Resource", null),
	"Condition": object.get(s, "Condition", null),
}

write_keys := {"Effect", "Principal", "Action", "Resource"}

shape(k, "plan-write", e) := {"Effect": "Allow", "keys": write_keys, "principals": roles_of(k, e, {"plan"}), "Action": ["s3:PutObject"], "Resource": sprintf("%s/%s/${aws:userid}/manifest.json", [bucket(k), e]), "Condition": null}

shape(k, "apply-write", e) := {"Effect": "Allow", "keys": write_keys, "principals": roles_of(k, e, writer_kinds), "Action": ["s3:PutObject"], "Resource": sprintf("%s/%s/*", [bucket(k), e]), "Condition": null}

shape(k, "list", e) := {"Effect": "Allow", "keys": (write_keys | {"Condition"}), "principals": roles_of(k, e, reader_kinds), "Action": ["s3:ListBucketVersions"], "Resource": bucket(k), "Condition": {"StringLike": {"s3:prefix": [sprintf("%s/*", [e])]}}}

shape(k, "read", e) := {"Effect": "Allow", "keys": write_keys, "principals": roles_of(k, e, reader_kinds), "Action": ["s3:GetObjectVersion"], "Resource": sprintf("%s/%s/*", [bucket(k), e]), "Condition": null}

expected_shapes[k] := [[kind, e, shape(k, kind, e)] | some e, _ in decl.sets[k].roles; some kind in shapes(k)] if bucket_one[k]

allows_of[k] := [s | some s in statements_of[k]; s.Effect != "Deny"] if some k, _ in decl.sets

# allow の文ごとに、合う [種類, env] の集合。
matched[k] := [{[x[0], x[1]] | some x in expected_shapes[k]; x[2] == c} | some s in allows_of[k]; c := canonical(s)] if expected_shapes[k]

deny contains msg if {
	well_formed_decl
	some k, d in decl.sets
	some i, s in allows_of[k]
	count(matched[k][i]) == 0
	msg := sprintf("[PLAN-OPL-04] %s: %s の Deny でない文 %v が、その組の宣言の env の role の、plan の manifest の書き込み・apply（手元の経路は break-glass）の書き込み・その書き手と verify の版の一覧と版 ID の読み取りのどの形でもありません", [file.path, d.bucket_policy, object.get(s, "Sid", "(Sid なし)")])
}

deny contains msg if {
	well_formed_decl
	some k, d in decl.sets
	some x in expected_shapes[k]
	n := count([m | some m in matched[k]; [x[0], x[1]] in m])
	n != 1
	msg := sprintf("[PLAN-OPL-04] %s: %s の env %s の %s の Allow が %d 件です（ちょうど1件を求めます）", [file.path, d.bucket_policy, x[1], x[0], n])
}

key_statements_of[k] := lib.as_array(object.get(policy_document(s.key_policy), "Statement", [])) if some k, s in decl.sets

key_statements(k) := key_statements_of[k]

role_index[k] := {a: [e, kind] | some e, r in s.roles; some kind, a in r} if some k, s in decl.sets

role_of(k, a) := role_index[k][a]

# 手元の経路の break-glass の role は、CI の apply の role と同じ書き手である（ops-ledger/ADR-0201 決定2）。
role_actions := {"plan": {"kms:generatedatakey"}, "apply": {"kms:decrypt", "kms:generatedatakey"}, "break_glass": {"kms:decrypt", "kms:generatedatakey"}, "verify": {"kms:decrypt"}}

# 鍵の管理（modules/kms の AccountKeyAdministration）と alias 越しの DescribeKey の Action。これのほかを許す Allow は、
# その組の role の形の文に限る。
admin_actions := {
	"kms:cancelkeydeletion", "kms:createalias", "kms:deletealias", "kms:describekey", "kms:disablekey",
	"kms:disablekeyrotation", "kms:enablekey", "kms:enablekeyrotation", "kms:getkeypolicy", "kms:getkeyrotationstatus",
	"kms:listgrants", "kms:listkeypolicies", "kms:listresourcetags", "kms:putkeypolicy", "kms:revokegrant",
	"kms:rotatekeyondemand", "kms:schedulekeydeletion", "kms:tagresource", "kms:untagresource", "kms:updatealias",
	"kms:updatekeydescription",
}

# `StringNotLike` は対象の接頭辞の外を許す。追加条件は接頭辞の内側でも許可を狭める。
env_conditioned(k, s, e) if {
	object.keys(s.Condition) == {"StringEquals", "StringLike"}
	object.keys(s.Condition.StringEquals) == {"kms:ViaService"}
	is_string(s.Condition.StringEquals["kms:ViaService"])
	regex.match(`^s3\.[a-z0-9-]+\.amazonaws\.com$`, s.Condition.StringEquals["kms:ViaService"])
	object.keys(s.Condition.StringLike) == {"kms:EncryptionContext:aws:s3:arn"}
	lib.as_array(s.Condition.StringLike["kms:EncryptionContext:aws:s3:arn"]) == [sprintf("%s/%s/*", [bucket(k), e])]
}

key_statement_ok(k, s) if {
	s.Effect == "Allow"
	object.keys(s) - {"Sid"} == {"Effect", "Principal", "Action", "Resource", "Condition"}
	s.Resource == "*"
	ps := principals(s)
	envs := {role_of(k, a)[0] | some a in ps}
	count(envs) == 1
	every a in ps { role_of(k, a) }
	some e in envs
	every a in ps { actions(s) - role_actions[role_of(k, a)[1]] == set() }
	env_conditioned(k, s, e)
}

ok_key_statements[k] := [s | some s in key_statements_of[k]; key_statement_ok(k, s)] if some k, _ in decl.sets

granted(k, a) := {x |
	some s in ok_key_statements[k]
	a in principals(s)
	some x in actions(s)
}

deny contains msg if {
	well_formed_decl
	some k, d in decl.sets
	bucket(k)
	some e, r in d.roles
	some kind, a in r
	granted(k, a) != role_actions[kind]
	msg := sprintf("[PLAN-OPL-05] %s: %s が env %s の %s の role に、形の正しい文で許す暗号操作 %v が、役割の %v と違います", [file.path, d.key_policy, e, kind, sort(granted(k, a)), sort(role_actions[kind])])
}

deny contains msg if {
	well_formed_decl
	some k, d in decl.sets
	bucket(k)
	some s in key_statements(k)
	s.Effect == "Allow"
	some a in principals(s)
	role_of(k, a)
	not key_statement_ok(k, s)
	msg := sprintf("[PLAN-OPL-05] %s: %s の文 %v が、1つの env の宣言の role に、S3 を経たその env の接頭辞の下の役割の暗号操作だけを許す形ではありません", [file.path, d.key_policy, object.get(s, "Sid", "(Sid なし)")])
}

# 相手の組の role と宣言に無い主体は、鍵の管理と DescribeKey のほかを許されない（repository-wide/ADR-0606 決定19、ops-ledger/ADR-0201 決定2）。
deny contains msg if {
	well_formed_decl
	some k, d in decl.sets
	bucket(k)
	some s in key_statements(k)
	s.Effect == "Allow"
	not admin_only(s)
	not key_statement_ok(k, s)
	msg := sprintf("[PLAN-OPL-05] %s: %s の文 %v が、その組の宣言の role の形の文でも、鍵の管理と DescribeKey だけを Action に名指す文でもありません", [file.path, d.key_policy, object.get(s, "Sid", "(Sid なし)")])
}

admin_only(s) if {
	plain(s)
	"Action" in object.keys(s)
	count(actions(s)) > 0
	actions(s) - admin_actions == set()
}
