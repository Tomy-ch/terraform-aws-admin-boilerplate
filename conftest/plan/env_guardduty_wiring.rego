# GuardDuty の finding の書き出しの、送り手（env/security）と受け手（env/log-archive）の workload root の配線を、2つの
# mock の plan で宣言の期待値と照らす（security-tooling/ADR-0104）。この入力には plan.input を掛けないので、入力の形もここで見る。
package plan.env_guardduty_wiring

import data.plan.lib

default decl := null

decl := data.policy_plan.guardduty_wiring

env_roots := object.get(data.policy_plan, "env_mock_roots", {})

want_version := object.get(data.policy_plan, "plan_format_version", null)

strings_array(xs) if {
	is_array(xs)
	count(xs) > 0
	every x in xs { is_string(x) }
	count({x | some x in xs}) == count(xs)
}

well_formed_decl if {
	is_object(decl)
	object.keys(decl) == {"security_root", "destination", "regions", "destination_arn", "log_archive_root", "bucket_policy", "statement", "source_account", "source_arns"}
	every k in ["security_root", "destination", "destination_arn", "log_archive_root", "bucket_policy", "statement", "source_account"] { is_string(decl[k]) }
	strings_array(decl.regions)
	strings_array(decl.source_arns)
	lib.address_type(decl.destination)
	decl.security_root != decl.log_archive_root
	is_object(env_roots)
	every r in [decl.security_root, decl.log_archive_root] { "plan.env_guardduty_wiring" in object.get(object.get(env_roots, r, {}), "namespaces", []) }
	is_string(want_version)
}

files_of(root) := [f | some f in input; lib.root_name(f.path) == root]

well_formed_file(f) if {
	f.contents.plan_format_version == want_version
	is_array(f.contents.resource_changes)
}

file_of(root) := fs[0] if {
	fs := files_of(root)
	count(fs) == 1
	well_formed_file(fs[0])
}

change_of(rc) := c if {
	c := object.get(rc, "change", null)
	is_object(c)
} else := {}

after(rc) := a if {
	a := object.get(change_of(rc), "after", null)
	is_object(a)
} else := {}

changes_in(f) := [rc |
	some rc in f.contents.resource_changes
	is_object(rc)
	object.get(rc, "mode", "managed") == "managed"
	object.get(change_of(rc), "actions", null) != ["delete"]
]

deny contains msg if {
	not well_formed_decl
	msg := "[PLAN-GDW-00] 宣言 guardduty_wiring・env_mock_roots・plan_format_version の形が違います（guardduty_wiring は security_root・destination・regions・destination_arn・log_archive_root・bucket_policy・statement・source_account・source_arns だけを持ち、2つの root が env_mock_roots に在り plan.env_guardduty_wiring を掛け、plan_format_version が文字列）"
}

deny contains msg if {
	well_formed_decl
	some root in [decl.security_root, decl.log_archive_root]
	n := count(files_of(root))
	n != 1
	msg := sprintf("[PLAN-GDW-00] 入力に root %s の plan が %d 件です（ちょうど1件を求めます）", [root, n])
}

deny contains msg if {
	well_formed_decl
	some root in [decl.security_root, decl.log_archive_root]
	some f in files_of(root)
	not f.contents.plan_format_version == want_version
	msg := sprintf("[PLAN-GDW-00] %s: plan_format_version が %s ではありません（入力の形が変わった可能性があります）", [f.path, want_version])
}

deny contains msg if {
	well_formed_decl
	some root in [decl.security_root, decl.log_archive_root]
	some f in files_of(root)
	not is_array(f.contents.resource_changes)
	msg := sprintf("[PLAN-GDW-00] %s: resource_changes が配列ではありません", [f.path])
}

# 同じリージョンに別の address の書き出し先が増えても数える。
destinations := [rc |
	some rc in changes_in(file_of(decl.security_root))
	object.get(rc, "type", null) == lib.address_type(decl.destination)
]

# sample:replace-begin
# このリポジトリの開発に使う組織では、有効化の policy が GuardDuty を止める間は書き出し先を置かない（security-tooling/ADR-0104 の
# 「このリポジトリの運用」）。送り手の plan に書き出し先が1つも無い形を受け、1つでも在れば宣言のリージョンのすべてにちょうど1件を
# 求める。
deny contains msg if {
	well_formed_decl
	count(destinations) > 0
	some r in decl.regions
	n := count([rc | some rc in destinations; object.get(after(rc), "region", null) == r])
	n != 1
	msg := sprintf("[PLAN-GDW-01] %s: リージョン %s の書き出し先（%s）が %d 件です（ちょうど1件を求めます）", [file_of(decl.security_root).path, r, decl.destination, n])
}

# sample:replace-with
# = deny contains msg if {
# = 	well_formed_decl
# = 	some r in decl.regions
# = 	n := count([rc | some rc in destinations; object.get(after(rc), "region", null) == r])
# = 	n != 1
# = 	msg := sprintf("[PLAN-GDW-01] %s: リージョン %s の書き出し先（%s）が %d 件です（ちょうど1件を求めます）", [file_of(decl.security_root).path, r, decl.destination, n])
# = }
# sample:replace-end

# sample:begin
# 止める形の0件は、書き出し先の型の変更が無いことで読む。型を欠くか違う取り出しが0件に見えないよう、address の resource の型の
# 位置（resource の名前と添字の直前）が書き出し先の型を名指す変更には、その型を求める（security-tooling/ADR-0104 の「このリポジトリの運用」）。
names_destination_type(addr) if regex.match(sprintf(`(^|\.)%s\.[A-Za-z0-9_-]+(\[[^\]]*\])?$`, [lib.address_type(decl.destination)]), addr)

deny contains msg if {
	well_formed_decl
	some rc in changes_in(file_of(decl.security_root))
	names_destination_type(object.get(rc, "address", ""))
	not object.get(rc, "type", null) == lib.address_type(decl.destination)
	msg := sprintf("[PLAN-GDW-01] %s: %v の type が %s ではありません（%v）", [file_of(decl.security_root).path, object.get(rc, "address", null), lib.address_type(decl.destination), object.get(rc, "type", null)])
}

# sample:end
deny contains msg if {
	well_formed_decl
	some rc in destinations
	not lib.strip_index(object.get(rc, "address", "")) == decl.destination
	msg := sprintf("[PLAN-GDW-01] %s: %v は、宣言の書き出し先の address（%s）ではありません", [file_of(decl.security_root).path, object.get(rc, "address", null), decl.destination])
}

deny contains msg if {
	well_formed_decl
	some rc in destinations
	region := object.get(after(rc), "region", null)
	not region in decl.regions
	msg := sprintf("[PLAN-GDW-01] %s: %s のリージョン %v は、宣言のリージョンにありません（plan で決まらない値と、変更の形の誤りも含みます）", [file_of(decl.security_root).path, rc.address, region])
}

deny contains msg if {
	well_formed_decl
	some rc in destinations
	not object.get(after(rc), "destination_arn", null) == decl.destination_arn
	msg := sprintf("[PLAN-GDW-01] %s: %s の destination_arn が %s ではありません（plan で決まらない値と、変更の形の誤りも含みます）", [file_of(decl.security_root).path, rc.address, decl.destination_arn])
}

policies := [rc |
	some rc in changes_in(file_of(decl.log_archive_root))
	object.get(rc, "address", "") == decl.bucket_policy
]

policy_body(rc) := json.unmarshal(after(rc).policy) if {
	is_string(after(rc).policy)
	json.is_valid(after(rc).policy)
}

write_statements(rc) := [s |
	some s in lib.statements(policy_body(rc))
	is_object(s)
	object.get(s, "Sid", null) == decl.statement
]

string_equals(s) := c if {
	c := object.get(object.get(s, "Condition", {}), "StringEquals", null)
	is_object(c)
} else := {}

deny contains msg if {
	well_formed_decl
	file_of(decl.log_archive_root)
	count(policies) != 1
	msg := sprintf("[PLAN-GDW-02] %s: %s が %d 件です（ちょうど1件を求めます）", [file_of(decl.log_archive_root).path, decl.bucket_policy, count(policies)])
}

deny contains msg if {
	well_formed_decl
	some rc in policies
	not policy_body(rc)
	msg := sprintf("[PLAN-GDW-02] %s: %s の policy を読めません（plan で決まらない値と、変更の形の誤りも含みます）", [file_of(decl.log_archive_root).path, rc.address])
}

deny contains msg if {
	well_formed_decl
	some rc in policies
	policy_body(rc)
	count(write_statements(rc)) != 1
	msg := sprintf("[PLAN-GDW-02] %s: %s の Sid %s の文が %d 件です（ちょうど1件を求めます）", [file_of(decl.log_archive_root).path, rc.address, decl.statement, count(write_statements(rc))])
}

deny contains msg if {
	well_formed_decl
	some rc in policies
	[s] := write_statements(rc)
	not object.get(string_equals(s), "aws:SourceAccount", null) == decl.source_account
	msg := sprintf("[PLAN-GDW-02] %s: %s の %s の StringEquals の aws:SourceAccount が %s ではありません", [file_of(decl.log_archive_root).path, rc.address, decl.statement, decl.source_account])
}

source_arns(s) := {a | some a in lib.as_array(object.get(string_equals(s), "aws:SourceArn", []))}

deny contains msg if {
	well_formed_decl
	some rc in policies
	[s] := write_statements(rc)
	got := source_arns(s)
	got != {a | some a in decl.source_arns}
	msg := sprintf("[PLAN-GDW-02] %s: %s の %s の StringEquals の aws:SourceArn の集合 %v が、宣言の detector の ARN の集合ではありません", [file_of(decl.log_archive_root).path, rc.address, decl.statement, sort([a | some a in got])])
}
