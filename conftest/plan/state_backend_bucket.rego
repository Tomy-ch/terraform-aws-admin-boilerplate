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

expected contains {"address": concat("", [p, relative]), "instance": null, "label": sprintf("払い出しの module %s の ", [p])} if {
	relative
	some p in lib.provisioned_module_prefixes
}

# 書く変更の Bucket。削除だけの変更と、管理からの除外（after が object でない）は見ない。
targets contains {"path": c.path, "rc": c.rc, "label": e.label} if {
	some e in expected
	some c in lib.changes
	c.rc.type == "aws_s3_bucket"
	lib.strip_index(c.rc.address) == e.address
	in_scope(c.path, e)
	is_object(c.rc.change.after)
}

in_scope(path, e) if lib.in_root(path, e.instance)

in_scope(_, e) if e.instance == null

# instance の Bucket が、その instance の root のファイルに無い。
deny contains msg if {
	some e in expected
	e.instance != null
	not present_indexed(e)
	msg := sprintf("[PLAN-SBB-00] %sstate Bucket %s が入力に在りません", [e.label, e.address])
}

present_indexed(e) if {
	some f in input
	lib.in_root(f.path, e.instance)
	some rc in f.contents.resource_changes
	lib.strip_index(rc.address) == e.address
}

# 払い出しの module を持つファイルに、その state Bucket が無い。
deny contains msg if {
	some e in expected
	e.instance == null
	some c in lib.changes
	startswith(lib.strip_index(c.rc.address), trim_suffix(e.address, relative))
	not bucket_in_file(c.path, e.address)
	msg := sprintf("[PLAN-SBB-00] %s: %sstate Bucket %s が同じファイルに在りません", [c.path, e.label, e.address])
}

bucket_in_file(path, address) if {
	some c in lib.changes
	c.path == path
	lib.strip_index(c.rc.address) == address
}

name(t) := t.rc.change.after.bucket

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
	not other_bucket(c.rc, name(t))
	msg := sprintf("[PLAN-SBB-02] %s: %s が state Bucket %s を指すか、指す先が plan で決まりません（state-backend/ADR-0102 決定2）", [t.path, c.rc.address, name(t)])
}

other_bucket(rc, state) if {
	b := object.get(rc.change.after, "bucket", null)
	is_string(b)
	b != state
	not lib.unknown_value(object.get(after_unknown(rc), "bucket", false))
}

versioning_address(t) := concat("", [trim_suffix(t.rc.address, bucket_suffix), versioning_suffix])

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
	some problem in versioning_problems(v, name(t))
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

check_failed("bucket", v, state) := sprintf("bucket が state Bucket %s ではありません", [state]) if {
	not lib.unknown_value(object.get(after_unknown(v), "bucket", false))
	object.get(v.change.after, "bucket", null) != state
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
