# サービス基盤のリポジトリへ払い出した state Bucket と出力の2つの Bucket の Bucket Policy（state-backend/ADR-0002 決定4、
# repository-wide/ADR-0604 決定16）。払い出しの module は kms_key_policy.provisioned の鍵の address から導き、state-backend の
# instance として数えない（lib/instances.rego）ので、その Bucket Policy はここで見る。
package plan.service_backend

import data.plan.lib

object_write_actions := {"s3:deleteobject", "s3:deleteobjectversion", "s3:putobject", "s3:replicatedelete", "s3:replicateobject"}

prefixes := lib.provisioned_module_prefixes

# 入力に在る払い出しの module（ファイルと、index key を除いた接頭辞）。
modules contains {"path": c.path, "prefix": p} if {
	some c in lib.changes
	some p in prefixes
	startswith(lib.strip_index(c.rc.address), p)
}

change_at(path, address) := c.rc if {
	some c in lib.changes
	c.path == path
	lib.strip_index(c.rc.address) == address
}

doc_at(path, address) := r.body if {
	some r in lib.readable
	r.document.path == path
	lib.strip_index(r.document.address) == address
}

# Bucket の ARN は名前から組む（作成の plan では computed の arn が決まらない）。partition は state の鍵の委任の root から読む。
bucket_arn(m, address) := sprintf("arn:%s:s3:::%s", [partition, name]) if {
	name := change_at(m.path, address).change.after.bucket
	is_string(name)
	partitions := {split(a, ":")[1] |
		some s in lib.statements(doc_at(m.path, state_key(m)))
		some a in lib.as_array(object.get(object.get(s, "Principal", {}), "AWS", []))
		is_string(a)
		regex.match(`^arn:aws[a-z-]*:iam::[0-9]{12}:root$`, a)
	}
	count(partitions) == 1
	some partition in partitions
}

state_bucket(m) := concat("", [m.prefix, "module.s3.aws_s3_bucket.this"])

state_policy(m) := concat("", [m.prefix, "module.s3.aws_s3_bucket_policy.this"])

output_bucket(m, kind) := concat("", [m.prefix, "module.", kind, ".aws_s3_bucket.this"])

output_policy(m, kind) := concat("", [m.prefix, "module.", kind, ".aws_s3_bucket_policy.this"])

state_key(m) := concat("", [m.prefix, "aws_kms_key.state"])

# サービス基盤の role の ARN と契約の object は、state の鍵の Key Policy の文から読む（その形は PLAN-KMS-16 が固定する）。
service_roles(m, role) := {a |
	body := doc_at(m.path, state_key(m))
	some s in lib.statements(body)
	s.Effect == "Allow"
	some a in lib.as_array(object.get(object.get(s, "Principal", {}), "AWS", []))
	is_string(a)
	endswith(a, sprintf("-ci-service-%s", [role]))
}

# ちょうど1つに決まるときだけ定義する（決まらなければ 00 が落とす）。
service_role(m, role) := a if {
	count(service_roles(m, role)) == 1
	some a in service_roles(m, role)
}

key_objects(m, role) := {o |
	body := doc_at(m.path, state_key(m))
	some s in lib.statements(body)
	s.Effect == "Allow"
	some a in lib.as_array(object.get(object.get(s, "Principal", {}), "AWS", []))
	endswith(a, sprintf("-ci-service-%s", [role]))
	some op in ["StringEquals", "StringLike"]
	some o in lib.as_array(object.get(object.get(object.get(s, "Condition", {}), op, {}), "kms:EncryptionContext:aws:s3:arn", []))
}

# 鍵は3つの Bucket が共有するので、Key Policy の object を Bucket で分ける。
bucket_objects(m, role, address) := {o |
	some o in key_objects(m, role)
	is_string(o)
	startswith(o, sprintf("%s/", [bucket_arn(m, address)]))
}

contract_objects(m, role) := bucket_objects(m, role, state_bucket(m))

lock_objects(m) := contract_objects(m, "unlock")

writer_objects(m) := contract_objects(m, "backend")

actions(s) := {lower(a) | some a in lib.as_array(object.get(s, "Action", []))}

principal_condition(s, op) := {a | some a in lib.as_array(s.Condition[op]["aws:PrincipalArn"])}

denies(body) := [s | some s in lib.statements(body); s.Effect == "Deny"; s.Principal == "*"]

# --- 00: 入力 ---

policy_bucket := {"s3": "module.s3", "plan_output": "module.plan_output", "apply_output": "module.apply_output"}

# 払い出しの Bucket を作る plan では、Bucket Policy は Bucket の ARN を持つので plan で決まらない（resource_policy_exclusive の 02
# と同じ扱い）。その plan では、Bucket を作り Bucket Policy が決まらないときだけ、文書を読まずに通す。
creating_policy(m, kind) if {
	pol := change_at(m.path, concat("", [m.prefix, policy_bucket[kind], ".aws_s3_bucket_policy.this"]))
	object.get(object.get(pol.change, "after_unknown", {}), "policy", false) == true
	"create" in change_at(m.path, concat("", [m.prefix, policy_bucket[kind], ".aws_s3_bucket.this"])).change.actions
}

deny contains msg if {
	some m in modules
	some kind, mod in policy_bucket
	a := concat("", [m.prefix, mod, ".aws_s3_bucket_policy.this"])
	not doc_at(m.path, a)
	not creating_policy(m, kind)
	msg := sprintf("[PLAN-SVB-00] %s: 払い出しの %s が入力に無いか、文書として読めません", [m.path, a])
}

deny contains msg if {
	some m in modules
	not doc_at(m.path, state_key(m))
	msg := sprintf("[PLAN-SVB-00] %s: 払い出しの %s が入力に無いか、文書として読めません", [m.path, state_key(m)])
}

# 鍵が state Bucket の下の object を1つも許さなければ、書き手を閉じ込める 02・03 の照合の対象が空になって黙って通る。
deny contains msg if {
	some m in modules
	doc_at(m.path, state_key(m))
	bucket_arn(m, state_bucket(m))
	some role in ["backend", "unlock"]
	count(contract_objects(m, role)) == 0
	msg := sprintf("[PLAN-SVB-00] %s: 払い出しの state の鍵 %s が、サービス基盤の %s の role に state Bucket %s の下の object を許していません", [m.path, state_key(m), role, bucket_arn(m, state_bucket(m))])
}

# 同じ アカウントの主体には Bucket Policy の Allow だけで権限が付く。払い出しの Bucket Policy は Deny だけを持つ。
deny contains msg if {
	some m in modules
	some _, mod in policy_bucket
	a := concat("", [m.prefix, mod, ".aws_s3_bucket_policy.this"])
	body := doc_at(m.path, a)
	some s in lib.statements(body)
	s.Effect != "Deny"
	msg := sprintf("[PLAN-SVB-01] %s: 払い出しの Bucket Policy %s が Deny でない文 %v を持ちます", [m.path, a, object.get(s, "Sid", "(Sid なし)")])
}

deny contains msg if {
	some m in modules
	some role in ["plan", "backend", "unlock"]
	count(service_roles(m, role)) != 1
	msg := sprintf("[PLAN-SVB-00] %s: 払い出しの state の鍵 %s から、サービス基盤の %s の role がちょうど1つに決まりません", [m.path, state_key(m), role])
}

deny contains msg if {
	some m in modules
	some a in [state_bucket(m), output_bucket(m, "plan_output"), output_bucket(m, "apply_output")]
	not bucket_arn(m, a)
	msg := sprintf("[PLAN-SVB-00] %s: 払い出しの Bucket %s の名前か partition を入力から読めません", [m.path, a])
}

# --- 01: state Bucket の書き手 ---

deny contains msg if {
	some m in modules
	body := doc_at(m.path, state_policy(m))
	arn := bucket_arn(m, state_bucket(m))
	want := {service_role(m, "backend"), service_role(m, "unlock")}
	n := count([s |
		some s in denies(body)
		actions(s) == object_write_actions
		s.Resource == sprintf("%s/*", [arn])
		object.keys(s.Condition) == {"ArnNotEquals"}
		object.keys(s.Condition.ArnNotEquals) == {"aws:PrincipalArn"}
		principal_condition(s, "ArnNotEquals") == want
	])
	n != 1
	msg := sprintf("[PLAN-SVB-01] %s: 払い出しの state Bucket の Bucket Policy %s に、object の書き込みをサービス基盤の backend と unlock の role の外に拒否する文が %d 件です（1件を期待）", [m.path, state_policy(m), n])
}

# 書き込みの拒否の例外（ArnNotEquals）に、サービス基盤の role の外の主体を置かない。本リポジトリの CI の role に払い出した
# Bucket の object の書き込みを許さない（repository-wide/ADR-0604 決定16）。
deny contains msg if {
	some m in modules
	some a in [state_policy(m), output_policy(m, "plan_output"), output_policy(m, "apply_output")]
	body := doc_at(m.path, a)
	some s in denies(body)
	"ArnNotEquals" in object.keys(object.get(s, "Condition", {}))
	some p in principal_condition(s, "ArnNotEquals")
	not p in {service_role(m, "plan"), service_role(m, "backend"), service_role(m, "unlock")}
	msg := sprintf("[PLAN-SVB-01] %s: 払い出しの Bucket Policy %s の書き込みの拒否の例外に、サービス基盤の role でない %s があります", [m.path, a, p])
}

# --- 02: lock の解除の role は lock の object を消すだけ ---

confined(body, principal, objects, forbidden) if {
	some s in denies(body)
	s.Condition == {"ArnEquals": {"aws:PrincipalArn": principal}}
	actions(s) == object_write_actions
	{o | some o in lib.as_array(s.NotResource)} == objects
	some t in denies(body)
	t.Condition == {"ArnEquals": {"aws:PrincipalArn": principal}}
	actions(t) == forbidden
	{o | some o in lib.as_array(t.Resource)} == objects
}

deny contains msg if {
	some m in modules
	body := doc_at(m.path, state_policy(m))
	objects := lock_objects(m)
	count(objects) > 0
	not confined(body, service_role(m, "unlock"), objects, object_write_actions - {"s3:deleteobject"})
	msg := sprintf("[PLAN-SVB-02] %s: 払い出しの state Bucket の Bucket Policy %s が、lock の解除の role を lock の object（%v）の削除だけに閉じ込めていません（state の本体の書き込みと版の削除を拒む）", [m.path, state_policy(m), sort(objects)])
}

# --- 03: backend の role は契約の state と lock だけを書く ---

deny contains msg if {
	some m in modules
	body := doc_at(m.path, state_policy(m))
	objects := writer_objects(m)
	count(objects) > 0
	not confined(body, service_role(m, "backend"), objects, object_write_actions - {"s3:deleteobject", "s3:putobject"})
	msg := sprintf("[PLAN-SVB-03] %s: 払い出しの state Bucket の Bucket Policy %s が、backend の role を契約の state と lock の object（%v）の書き込みに閉じ込めていません（版の削除を拒む）", [m.path, state_policy(m), sort(objects)])
}

# --- 04: 出力の Bucket ---

deny contains msg if {
	some m in modules
	some kind in ["plan_output", "apply_output"]
	body := doc_at(m.path, output_policy(m, kind))
	arn := bucket_arn(m, output_bucket(m, kind))
	count([s |
		some s in denies(body)
		not s.Condition
		{"s3:deleteobject", "s3:deleteobjectversion", "s3:replicatedelete"} - actions(s) == set()
		s.Resource == sprintf("%s/*", [arn])
	]) == 0
	msg := sprintf("[PLAN-SVB-04] %s: 払い出しの出力の Bucket の Bucket Policy %s が、すべての主体の object の削除（s3:DeleteObject・s3:DeleteObjectVersion・s3:ReplicateDelete）を条件なしで拒否していません", [m.path, output_policy(m, kind)])
}

output_writer := {"plan_output": "plan", "apply_output": "backend"}

deny contains msg if {
	some m in modules
	some kind, role in output_writer
	body := doc_at(m.path, output_policy(m, kind))
	arn := bucket_arn(m, output_bucket(m, kind))
	n := count([s |
		some s in denies(body)
		{"s3:putobject", "s3:replicateobject"} - actions(s) == set()
		s.Resource == sprintf("%s/*", [arn])
		object.keys(s.Condition) == {"ArnNotEquals"}
		object.keys(s.Condition.ArnNotEquals) == {"aws:PrincipalArn"}
		principal_condition(s, "ArnNotEquals") == {service_role(m, role)}
	])
	n != 1
	msg := sprintf("[PLAN-SVB-04] %s: 払い出しの出力の Bucket の Bucket Policy %s に、object の書き込みをサービス基盤の %s の role の外に拒否する文が %d 件です（1件を期待）", [m.path, output_policy(m, kind), role, n])
}

# 書き手を自分の接頭辞の外への書き込みで閉じ込める（state-backend/ADR-0201 決定8 の形。plan は pr/・branch/、apply は apply/）。
output_prefixes := {"plan_output": ["pr/", "branch/"], "apply_output": ["apply/"]}

deny contains msg if {
	some m in modules
	some kind, role in output_writer
	body := doc_at(m.path, output_policy(m, kind))
	arn := bucket_arn(m, output_bucket(m, kind))
	want := {sprintf("%s/%s*", [arn, p]) | some p in output_prefixes[kind]}
	n := count([s |
		some s in denies(body)
		object.keys(s.Condition) == {"ArnEquals"}
		object.keys(s.Condition.ArnEquals) == {"aws:PrincipalArn"}
		principal_condition(s, "ArnEquals") == {service_role(m, role)}
		{"s3:putobject", "s3:replicateobject"} - actions(s) == set()
		{o | some o in lib.as_array(s.NotResource)} == want
	])
	n != 1
	msg := sprintf("[PLAN-SVB-04] %s: 払い出しの出力の Bucket の Bucket Policy %s に、サービス基盤の %s の role の %v の外への書き込みを拒否する文が %d 件です（1件を期待）", [m.path, output_policy(m, kind), role, sort(want), n])
}

# 鍵が出力の書き手に許す object は、Bucket Policy が書き手を閉じ込める接頭辞と同じである。
deny contains msg if {
	some m in modules
	some kind, role in output_writer
	arn := bucket_arn(m, output_bucket(m, kind))
	want := {sprintf("%s/%s*", [arn, p]) | some p in output_prefixes[kind]}
	got := bucket_objects(m, role, output_bucket(m, kind))
	got != want
	msg := sprintf("[PLAN-SVB-04] %s: 払い出しの state の鍵 %s がサービス基盤の %s の role に許す出力の object %v が、書き手の接頭辞 %v と一致しません", [m.path, state_key(m), role, sort(got), sort(want)])
}
