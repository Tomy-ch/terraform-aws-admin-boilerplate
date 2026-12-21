# state Bucket に Object Lock と MFA delete を掛けず、版管理を Enabled に保つこと（state-backend/ADR-0102 決定1-3）。
# 対象は state-backend の instance ごとの state Bucket と、払い出しの module の state Bucket（state-backend/ADR-0002）。
# Bucket と versioning は宣言の bucket の address から同じ module の中に導き、同じファイルの中で突き合わせる。
package plan.state_backend_bucket

import data.plan.lib

cfg := object.get(data.policy_plan, "state_backend", {})

bucket_suffix := "aws_s3_bucket.this"

versioning_suffix := "aws_s3_bucket_versioning.this"

# 宣言の bucket の、state-backend の module の接頭辞より後（module.s3.aws_s3_bucket.this）。払い出しの module にも同じく付ける。
relative := substring(cfg.bucket, count(lib.sb_module), -1) if {
	is_string(cfg.bucket)
	is_string(lib.sb_module)
	startswith(cfg.bucket, lib.sb_module)
	endswith(cfg.bucket, bucket_suffix)
}

deny contains msg if {
	not relative
	msg := "[PLAN-SBB-00] 宣言 state_backend.bucket が、state_backend.module の下の aws_s3_bucket.this の address ではありません"
}

# 期待する Bucket の address（index key を除いた形）と、それを探すファイルの条件。
expected contains {"address": lib.rebase(cfg.bucket, i), "instance": i, "label": lib.instance_tag(i)} if {
	relative
	some i in lib.instances
}

# 書く変更の Bucket。削除だけの変更と、管理からの除外（after が object でない）は見ない。
targets contains {"path": c.path, "rc": c.rc, "label": e.label} if {
	some e in expected
	some c in lib.changes
	c.rc.type == "aws_s3_bucket"
	lib.strip_index(c.rc.address) == e.address
	lib.in_root(c.path, e.instance)
	is_object(c.rc.change.after)
}

# 払い出しの module の Bucket。module の instance（index key を含む接頭辞）ごとに引く。
targets contains {"path": m.path, "rc": c.rc, "label": sprintf("払い出しの module %s の ", [m.prefix])} if {
	some m in provisioned_modules
	some c in lib.changes
	c.path == m.path
	under(c.rc.address, m.prefix)
	c.rc.type == "aws_s3_bucket"
	is_object(c.rc.change.after)
}

# instance の Bucket が、その instance の root のファイルに無い（正規の instance は結合した入力のどこにも無い）。削除と管理からの除外も在ると読む。
deny contains msg if {
	some e in expected
	not present_indexed(e)
	msg := sprintf("[PLAN-SBB-00] %sstate Bucket %s が入力に在りません", [e.label, e.address])
}

present_indexed(e) if {
	some f in input
	lib.in_root(f.path, e.instance)
	some rc in f.contents.resource_changes
	lib.strip_index(rc.address) == e.address
}

deny contains msg if {
	some u in lib.undeclared_instances
	u.kind == "state_backend"
	msg := sprintf("[PLAN-SBB-00] %s: state-backend の instance（prefix %q）が宣言にありません。data.policy_plan.state_backend.instances に足してください", [u.path, u.prefix])
}

# 払い出しの module の宣言の接頭辞（index key を除いた形）を、各 module の名前の後に index key を許す正規表現にする。
provisioned_pattern(p) := concat("", ["^", regex.replace(regex.replace(p, `\.`, `\.`), `(module\\\.[a-z0-9_]+)`, `$1(\[[^\]]*\])?`)])

# 入力に在る払い出しの module の instance（ファイルと、index key を含む接頭辞）。削除と管理からの除外を含めて数える。
provisioned_modules contains {"path": f.path, "prefix": prefix} if {
	relative
	some p in lib.provisioned_module_prefixes
	some f in input
	some rc in f.contents.resource_changes
	is_string(rc.address)
	startswith(lib.strip_index(rc.address), p)
	prefix := regex.find_n(provisioned_pattern(p), rc.address, 1)[0]
}

# 払い出しの module の instance を持つファイルに、その state Bucket が無い。
deny contains msg if {
	some m in provisioned_modules
	not bucket_under(m.path, m.prefix)
	msg := sprintf("[PLAN-SBB-00] %s: 払い出しの module %s の state Bucket %s%s が同じファイルに在りません", [m.path, m.prefix, m.prefix, relative])
}

bucket_under(path, prefix) if {
	some f in input
	f.path == path
	some rc in f.contents.resource_changes
	under(rc.address, prefix)
}

# 払い出しの module の instance の下の state Bucket（Bucket 自体の index key を許す）。
under(address, prefix) if {
	startswith(address, prefix)
	lib.strip_index(substring(address, count(prefix), -1)) == relative
}

name(t) := t.rc.change.after.bucket

# 別の resource が Bucket を指す値。名前のほか、plan で決まった id（mock の plan では名前と違う値が入る）も同じ Bucket と読む。
idents(t) := {name(t)} | {i |
	i := object.get(t.rc.change.after, "id", null)
	is_string(i)
	not lib.unknown_value(object.get(after_unknown(t.rc), "id", false))
}

# 呼び出しは not の外へ持ち上がるので、名前の有無は規則で引く。
named(t) if {
	is_string(name(t))
	not lib.unknown_value(object.get(after_unknown(t.rc), "bucket", false))
}

deny contains msg if {
	some t in targets
	not named(t)
	msg := sprintf("[PLAN-SBB-00] %s: %sstate Bucket %s の名前が plan で決まりません（Object Lock の設定と versioning を突き合わせられません）", [t.path, t.label, t.rc.address])
}

after_unknown(rc) := object.get(rc.change, "after_unknown", {})

deny contains msg if {
	some t in targets
	not object_lock_disabled(t.rc)
	msg := sprintf("[PLAN-SBB-01] %s: %sstate Bucket %s の object_lock_enabled が plan で false に決まりません（state-backend/ADR-0102 決定2）", [t.path, t.label, t.rc.address])
}

object_lock_disabled(rc) if {
	object.get(rc.change.after, "object_lock_enabled", null) == false
	not lib.unknown_value(object.get(after_unknown(rc), "object_lock_enabled", false))
}

# 同じファイルの Object Lock の設定のうち、state Bucket を指すか、指す先を読めないもの。削除だけと管理からの除外は見ない。
deny contains msg if {
	some t in targets
	named(t)
	some c in lib.changes
	c.path == t.path
	c.rc.type == "aws_s3_bucket_object_lock_configuration"
	is_object(c.rc.change.after)
	not other_bucket(c.rc, idents(t))
	msg := sprintf("[PLAN-SBB-02] %s: %s が state Bucket %s を指すか、指す先が plan で決まりません（state-backend/ADR-0102 決定2）", [t.path, c.rc.address, name(t)])
}

other_bucket(rc, ids) if {
	b := object.get(rc.change.after, "bucket", null)
	is_string(b)
	not b in ids
	not lib.unknown_value(object.get(after_unknown(rc), "bucket", false))
}

# Bucket の address の末尾（index key を含む）を、同じ module の versioning に替える。
versioning_address(t) := regex.replace(t.rc.address, `aws_s3_bucket\.this(\[[^\]]*\])?$`, "aws_s3_bucket_versioning.this$1")

module_prefix(t) := regex.replace(t.rc.address, `aws_s3_bucket\.this(\[[^\]]*\])?$`, "")

# 同じ module の versioning の .this のほかのものと、同じファイルで state Bucket を名指す versioning のほかのもの。
# 2つ目の versioning は、.this が Enabled のままでも Bucket の版管理を書き換える。
deny contains msg if {
	some t in targets
	some c in lib.changes
	c.path == t.path
	c.rc.type == "aws_s3_bucket_versioning"
	is_object(c.rc.change.after)
	c.rc.address != versioning_address(t)
	extra_versioning(c.rc, t)
	msg := sprintf("[PLAN-SBB-03] %s: %s が state Bucket %s の versioning（%s）のほかに版管理を書きます（state-backend/ADR-0102 決定3）", [t.path, c.rc.address, t.rc.address, versioning_address(t)])
}

# 同じ module の versioning でも、指す先が別の Bucket に決まっていれば（index key の違う Bucket の versioning）数えない。
extra_versioning(rc, t) if {
	startswith(rc.address, module_prefix(t))
	not other_bucket(rc, idents(t))
}

extra_versioning(rc, t) if {
	named(t)
	object.get(rc.change.after, "bucket", null) in idents(t)
}

versionings(t) := [c.rc |
	some c in lib.changes
	c.path == t.path
	c.rc.address == versioning_address(t)
	c.rc.type == "aws_s3_bucket_versioning"
	is_object(c.rc.change.after)
]

deny contains msg if {
	some t in targets
	count(versionings(t)) != 1
	msg := sprintf("[PLAN-SBB-03] %s: %sstate Bucket の versioning %s が、書く変更としてちょうど1つありません（%d 件）", [t.path, t.label, versioning_address(t), count(versionings(t))])
}

deny contains msg if {
	some t in targets
	named(t)
	some v in versionings(t)
	some problem in versioning_problems(v, idents(t))
	msg := sprintf("[PLAN-SBB-03] %s: %s の%s（state-backend/ADR-0102 決定1・3）", [t.path, v.address, problem])
}

versioning_problems(v, state) := {problem |
	some check in versioning_checks
	problem := check_failed(check, v, state)
}

versioning_checks := ["mfa", "bucket", "configuration", "status", "mfa_delete"]

configuration(v) := object.get(v.change.after, "versioning_configuration", null)

configuration_unknown(v) := object.get(after_unknown(v), "versioning_configuration", [])

# mfa は MFA の装置と値で、MFA delete を有効にする要求に要る。plan で null に決まれば、この plan で有効にはできない。
check_failed("mfa", v, _) := "mfa が plan で null に決まりません" if {
	not mfa_absent(v)
}

mfa_absent(v) if {
	object.get(v.change.after, "mfa", null) == null
	not lib.unknown_value(object.get(after_unknown(v), "mfa", false))
}

check_failed("bucket", v, ids) := sprintf("bucket が state Bucket（%v）ではありません", [sort(ids)]) if {
	not lib.unknown_value(object.get(after_unknown(v), "bucket", false))
	not object.get(v.change.after, "bucket", null) in ids
}

check_failed("configuration", v, _) := "versioning_configuration がちょうど1つではありません" if {
	not one_configuration(v)
}

one_configuration(v) if {
	is_array(configuration(v))
	count(configuration(v)) == 1
}

check_failed("status", v, _) := "status が plan で Enabled に決まりません" if {
	one_configuration(v)
	not status_enabled(v)
}

status_enabled(v) if {
	object.get(configuration(v)[0], "status", null) == "Enabled"
	not status_unknown(v)
}

status_unknown(v) if configuration_unknown(v) == true

status_unknown(v) if {
	cu := configuration_unknown(v)
	is_array(cu)
	count(cu) > 0
	is_object(cu[0])
	lib.unknown_value(object.get(cu[0], "status", false))
}

# mfa_delete は computed で、書かなければ作成の plan で決まらない。決まらない値は、mfa が null なら Enabled にはならない。
check_failed("mfa_delete", v, _) := "mfa_delete が Enabled です" if {
	one_configuration(v)
	object.get(configuration(v)[0], "mfa_delete", null) == "Enabled"
}

extra_versioning(rc, t) if {
	startswith(rc.address, module_prefix(t))
	not named(t)
}

# 宣言（state_backend.module・deployment_identity.module）が崩れて instance を組めなければ、検査の対象が無い。
deny contains msg if {
	relative
	count(lib.instances) == 0
	msg := "[PLAN-SBB-00] 宣言 state_backend.module・deployment_identity.module から state-backend の instance を組めません（検査する state Bucket がありません）"
}

# 期待した address の Bucket を作るか更新するのに、変更の後を object で持たない（属性の検査が走らない）。
deny contains msg if {
	some f in input
	some rc in f.contents.resource_changes
	rc.type == "aws_s3_bucket"
	state_bucket_address(f.path, rc.address)
	some a in object.get(object.get(rc, "change", {}), "actions", [])
	a in {"create", "update"}
	not is_object(object.get(rc.change, "after", null))
	msg := sprintf("[PLAN-SBB-00] %s: state Bucket %s の作成か更新が、変更の後を object で持ちません", [f.path, rc.address])
}

state_bucket_address(path, address) if {
	some e in expected
	lib.in_root(path, e.instance)
	lib.strip_index(address) == e.address
}

state_bucket_address(path, address) if {
	some m in provisioned_modules
	m.path == path
	under(address, m.prefix)
}

# state Bucket と同じ形の address（…module.s3.aws_s3_bucket.this）なのに、instance にも払い出しの宣言にも当たらない。
# 払い出しの宣言（kms_key_policy.provisioned）がずれると、その Bucket は検査から外れるので落とす。
deny contains msg if {
	relative
	some f in input
	some rc in f.contents.resource_changes
	rc.type == "aws_s3_bucket"
	is_string(rc.address)
	stripped := lib.strip_index(rc.address)
	state_shaped(stripped)
	not state_bucket_address(f.path, rc.address)
	msg := sprintf("[PLAN-SBB-00] %s: %s は state Bucket の形の address なのに、宣言の instance にも払い出しの module（kms_key_policy.provisioned）にも当たりません", [f.path, rc.address])
}

state_shaped(stripped) if stripped == relative

state_shaped(stripped) if endswith(stripped, concat("", [".", relative]))
