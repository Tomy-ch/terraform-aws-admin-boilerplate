# 証跡を保管する Bucket の不変条件（audit-evidence/ADR-0101・0102）。保持の設定と Bucket Policy の形は
# 本リポジトリの設計で、Security の道具の既定のルールは持たない（ADR-0402 決定2・3）。
package plan.audit_evidence

import data.plan.lib

decl := object.get(data.policy_plan, "audit_evidence", {})

base_keys := ["bucket", "bucket_policy", "object_lock_configuration", "lifecycle_configuration", "key_policy", "metric_alarm"]

# Config の配信元が無い instance は受けの Bucket と複製を置かない（audit-evidence/ADR-0106 決定1）。
landing_keys := ["landing_bucket", "landing_bucket_policy", "replication_configuration"]

# GuardDuty の書き手が無い instance は、GuardDuty の受けの Bucket と複製を置かない（audit-evidence/ADR-0106 決定1）。
guardduty_landing_keys := ["guardduty_landing_bucket", "guardduty_landing_bucket_policy", "guardduty_replication_configuration", "guardduty_lifecycle_configuration", "guardduty_replication_role_policy"]

declared_keys := array.concat(array.concat(base_keys, landing_keys), guardduty_landing_keys)

address(key) := decl[key] if {
	is_string(object.get(decl, key, null))
	decl[key] != ""
}

deny contains msg if {
	some key in declared_keys
	not address(key)
	msg := sprintf("[PLAN-AUDIT-00] 宣言 audit_evidence.%s が無いか、空でない文字列ではありません", [key])
}

after(key) := c.rc.change.after if {
	some c in lib.changes
	c.rc.address == address(key)
	is_object(c.rc.change.after)
}

deny contains msg if {
	some key in base_keys
	address(key)
	not after(key)
	msg := sprintf("[PLAN-AUDIT-00] 宣言した %s が入力にありません", [address(key)])
}

landing_present if {
	some key in landing_keys
	after(key)
}

deny contains msg if {
	landing_present
	some key in landing_keys
	address(key)
	not after(key)
	msg := sprintf("[PLAN-AUDIT-00] 宣言した %s が入力にありません（受けの Bucket のほかの構成物は在ります）", [address(key)])
}

guardduty_landing_present if {
	some key in guardduty_landing_keys
	after(key)
}

deny contains msg if {
	guardduty_landing_present
	some key in guardduty_landing_keys
	address(key)
	not after(key)
	msg := sprintf("[PLAN-AUDIT-00] 宣言した %s が入力にありません（GuardDuty の受けの Bucket のほかの構成物は在ります）", [address(key)])
}

# 既定の保持が無いと、保持を指定しない書き手（CloudTrail・Config）の object は保護されない。
retention := r if {
	rule := object.get(after("object_lock_configuration"), "rule", [])
	count(rule) == 1
	dr := object.get(rule[0], "default_retention", [])
	count(dr) == 1
	r := dr[0]
	r.mode in {"COMPLIANCE", "GOVERNANCE"}
	is_number(r.days)
	r.days >= 1
}

deny contains msg if {
	after("object_lock_configuration")
	not retention
	msg := sprintf("[PLAN-AUDIT-01] %s が、mode（COMPLIANCE か GOVERNANCE）と日数を持つ既定の保持を1つ持ちません", [address("object_lock_configuration")])
}

expiration_days contains e.days if {
	some rule in object.get(after("lifecycle_configuration"), "rule", [])
	rule.status == "Enabled"
	some e in object.get(rule, "expiration", [])
	is_number(object.get(e, "days", null))
	e.days > 0
}

# 一部の prefix や tag にだけ掛かる失効は、Bucket の残りを保持の後も残す。
whole_bucket(rule) if {
	filters := object.get(rule, "filter", [])
	count(filters) == 1
	every _, v in filters[0] { empty_value(v) }
}

empty_value(v) if v == null

empty_value(v) if v == []

empty_value(v) if v == ""

deny contains msg if {
	retention
	some rule in object.get(after("lifecycle_configuration"), "rule", [])
	rule.status == "Enabled"
	some e in object.get(rule, "expiration", [])
	is_number(object.get(e, "days", null))
	e.days > 0
	not whole_bucket(rule)
	msg := sprintf("[PLAN-AUDIT-01] %s の規則 %v の失効が、Bucket 全体に掛かりません（filter が無いか、空でない）", [address("lifecycle_configuration"), object.get(rule, "id", "")])
}

# 失効が保持より早いと、保持の終わる前に現行版が delete marker で隠れる。遅いと保管の費用が際限なく残る。
deny contains msg if {
	retention
	expiration_days != {retention.days}
	msg := sprintf("[PLAN-AUDIT-01] %s の現行版の失効の日数 %v が、既定の保持の日数 %d と一致しません", [address("lifecycle_configuration"), expiration_days, retention.days])
}

deny contains msg if {
	after("bucket")
	object.get(after("bucket"), "object_lock_enabled", false) != true
	msg := sprintf("[PLAN-AUDIT-04] %s が Object Lock を有効にしていません", [address("bucket")])
}

bucket_policy := json.unmarshal(after("bucket_policy").policy) if {
	is_string(object.get(after("bucket_policy"), "policy", null))
	json.is_valid(after("bucket_policy").policy)
}

key_policy := json.unmarshal(after("key_policy").policy) if {
	is_string(object.get(after("key_policy"), "policy", null))
	json.is_valid(after("key_policy").policy)
}

deny contains msg if {
	after("bucket_policy")
	not bucket_policy
	msg := sprintf("[PLAN-AUDIT-03] %s の policy が plan で決まらないか、JSON として読めません", [address("bucket_policy")])
}

deny contains msg if {
	after("key_policy")
	not key_policy
	msg := sprintf("[PLAN-AUDIT-05] %s の policy が plan で決まらないか、JSON として読めません", [address("key_policy")])
}

statements := lib.statements(bucket_policy)

source_values(s) := [v |
	some k in ["aws:sourcearn", "aws:sourceaccount"]
	some v in lib.limiting_values(s, k)
]

service_only(s) if {
	not s.NotPrincipal
	is_object(s.Principal)
	object.keys(s.Principal) == {"Service"}
}

source_limited(s) if {
	count(source_values(s)) > 0
	every v in source_values(s) { lib.fixed_value(v) }
}

# 書き手はサービスだけで、各 Allow は要求元を wildcard と policy 変数の無い値で限る（confused deputy。ADR-0301 決定18）。
# サービスのほかの Allow は、security の調査用の role の読み取りの2文だけ（audit-evidence/ADR-0102 決定2）。
deny contains msg if {
	some s in statements
	s.Effect == "Allow"
	not service_only(s)
	not reader_statement(s)
	msg := sprintf("[PLAN-AUDIT-02] %s の Allow %v が、サービス principal だけを名指す文でも、調査用の role の読み取りの文でもありません", [address("bucket_policy"), object.get(s, "Sid", "")])
}

deny contains msg if {
	some s in statements
	s.Effect == "Allow"
	not reader_statement(s)
	not source_limited(s)
	msg := sprintf("[PLAN-AUDIT-02] %s の Allow %v が、aws:SourceArn か aws:SourceAccount で要求元を wildcard と policy 変数の無い値に限っていません", [address("bucket_policy"), object.get(s, "Sid", "")])
}

# 調査用の role の読み取りの文。Principal は、Bucket のアカウントの外の、<project>-security-sec-audit-reader の role 1つ。
# Condition と Not* を持たず、一覧の文は Bucket に、読み取りの文は AWSLogs/ の下に限る。
reader_shapes := {
	"AuditReaderListBucket": {"actions": {"s3:listbucket", "s3:listbucketversions"}, "resource": bucket_arn},
	"AuditReaderGetObjects": {"actions": {"s3:getobject", "s3:getobjectversion"}, "resource": sprintf("%s/AWSLogs/*", [bucket_arn])},
}

bucket_account := m[1] if {
	some m in regex.find_all_string_submatch_n(`-([0-9]{12})-[a-z0-9-]+-an$`, bucket_arn, 1)
}

reader_role(s) := a if {
	is_object(s.Principal)
	object.keys(s.Principal) == {"AWS"}
	xs := lib.as_array(s.Principal.AWS)
	count(xs) == 1
	a := xs[0]
	is_string(a)
	m := regex.find_all_string_submatch_n(`^arn:aws[a-z-]*:iam::([0-9]{12}):role/[a-z0-9]{1,35}-security-sec-audit-reader$`, a, 1)
	count(m) == 1
	m[0][1] != bucket_account
}

reader_statement(s) if {
	shape := reader_shapes[object.get(s, "Sid", "")]
	object.keys(s) == {"Sid", "Effect", "Principal", "Action", "Resource"}
	s.Effect == "Allow"
	reader_role(s)
	{a | some a in lib.lower_all(s.Action)} == shape.actions
	count(lib.as_array(s.Action)) == count(shape.actions)
	lib.as_array(s.Resource) == [shape.resource]
}

bucket_readers := {reader_role(s) | some s in statements; reader_statement(s)}

reader_sids := {s.Sid | some s in statements; reader_statement(s)}

# 読み手の2文は揃って在り、同じ role を名指し、証跡の鍵の Key Policy の読み手の文と同じ role である（audit-evidence/ADR-0201
# 決定6）。Key Policy の読み手の文は Sid でなく形で拾う: Bucket のアカウントの外の role を名指す Allow（Codex の推奨。#925）。
key_reader_statements := [s |
	some s in lib.statements(key_policy)
	s.Effect == "Allow"
	some a in lib.as_array(object.get(object.get(s, "Principal", {}), "AWS", []))
	foreign_role(a)
]

foreign_role(a) if {
	is_string(a)
	m := regex.find_all_string_submatch_n(`^arn:aws[a-z-]*:iam::([0-9]{12}):role/`, a, 1)
	count(m) == 1
	m[0][1] != bucket_account
}

key_readers := {a |
	some s in key_reader_statements
	some a in lib.as_array(s.Principal.AWS)
}

# 期待の読み手は、保管庫の Bucket の名前（<project>-<env>-audit-<account>-<region>-an）から project と region を、Key Policy の
# DescribeKey の文から組織のアカウントを取って組む（audit-evidence/ADR-0201 決定5・6）。
bucket_parts := m[0] if {
	m := regex.find_all_string_submatch_n(`^arn:(aws[a-z-]*):s3:::([a-z0-9]+)-[a-z-]+-audit-[0-9]{12}-([a-z0-9-]+)-an$`, bucket_arn, 1)
	count(m) == 1
}

expected_reader_name := sprintf("%s-security-sec-audit-reader", [bucket_parts[2]])

expected_key_reader(arn) := {
	"Effect": "Allow",
	"Principal": {"AWS": [arn]},
	"Action": "kms:Decrypt",
	"Resource": "*",
	"Condition": {
		"StringEquals": {"kms:ViaService": sprintf("s3.%s.amazonaws.com", [bucket_parts[3]])},
		"StringLike": {"kms:EncryptionContext:aws:s3:arn": [sprintf("%s/AWSLogs/*", [bucket_arn])]},
	},
}

key_reader_ok(s) if {
	ps := lib.as_array(s.Principal.AWS)
	count(ps) == 1
	ps[0] == expected_reader_arn
	normalized := object.union(object.remove(s, ["Sid", "Principal", "Action", "Condition"]), {
		"Principal": {"AWS": ps},
		"Action": one_action(s),
		"Condition": object.union(s.Condition, {
			"StringEquals": {"kms:ViaService": one_value(s.Condition.StringEquals["kms:ViaService"])},
			"StringLike": {"kms:EncryptionContext:aws:s3:arn": lib.as_array(s.Condition.StringLike["kms:EncryptionContext:aws:s3:arn"])},
		}),
	})
	normalized == expected_key_reader(ps[0])
}

one_action(s) := xs[0] if {
	xs := lib.as_array(s.Action)
	count(xs) == 1
}

one_value(v) := xs[0] if {
	xs := lib.as_array(v)
	count(xs) == 1
}

deny contains msg if {
	some s in key_reader_statements
	not key_reader_ok(s)
	msg := sprintf("[PLAN-AUDIT-05] %s の別のアカウントの role の文 %v が、DescribeKey を許す組織のアカウントの、Bucket の名前の project の <project>-security-sec-audit-reader の1つに、Bucket の region の S3 を経た保管庫の AWSLogs/* の kms:Decrypt だけを許す形ではありません", [address("key_policy"), object.get(s, "Sid", "")])
}

deny contains msg if {
	count(key_reader_statements) > 1
	msg := sprintf("[PLAN-AUDIT-05] %s の別のアカウントの role の文が %d 件です（1件まで）", [address("key_policy"), count(key_reader_statements)])
}

deny contains msg if {
	some s in statements
	reader_statement(s)
	not reader_role(s) == expected_reader_arn
	msg := sprintf("[PLAN-AUDIT-02] %s の調査用の role の読み取りの文 %v の role が、期待の読み手の role ではありません", [address("bucket_policy"), s.Sid])
}

# 期待の読み手のアカウントは、照らす policy と独立した値から取る（Codex の推奨。#925）。root ごとの固定の宣言
# （audit_evidence_reader.fixed。reference の root）か、同じ root の plan が読んだ共有のアカウントの一覧の data source の値
# （audit_evidence_reader.shared。env の root）。どちらも読めなければ、読み手の文を受けない。
reader_decl := object.get(data.policy_plan, "audit_evidence_reader", null)

reader_decl_ok if {
	is_object(reader_decl)
	object.keys(reader_decl) == {"fixed", "shared", "optional_roots"}
	is_object(reader_decl.fixed)
	every _, v in reader_decl.fixed {
		is_string(v)
		regex.match(`^[0-9]{12}$`, v)
	}
	is_object(reader_decl.shared)
	object.keys(reader_decl.shared) == {"address", "key", "roots"}
	is_string(reader_decl.shared.address)
	is_string(reader_decl.shared.key)
	is_array(reader_decl.shared.roots)
	every r in reader_decl.shared.roots { is_string(r) }
	is_array(reader_decl.optional_roots)
	every r in reader_decl.optional_roots { is_string(r) }
}

# 宣言が無いことも形の誤りとして落とす。保管庫を持つ root は、既定で読み手を必ず置く（宣言を縮めると検査が強まる向き）。
deny contains msg if {
	after("bucket_policy")
	not reader_decl_ok
	msg := "[PLAN-AUDIT-02] 宣言 audit_evidence_reader が無いか、root の名前から 12 桁のアカウントの ID への fixed と、address・key・roots を持つ shared と、root の名前の配列の optional_roots だけを持つ object ではありません"
}

# 照らす Bucket Policy の入力のファイル（パスそのもの）と、その root の名前。
policy_path := c.path if {
	some c in lib.changes
	c.rc.address == address("bucket_policy")
}

policy_root := lib.root_name(policy_path)

expected_reader_account := v if {
	reader_decl_ok
	v := reader_decl.fixed[policy_root]
}

# 共有のアカウントの一覧は、宣言した root の、照らす policy と同じ plan のファイルの prior_state の data だけから、ちょうど1件を読む
# （ADR-0402 決定11 の保管庫の読み手の例外）。ほかの plan の値へは寄らない。
shared_records := [r |
	some f in input
	f.path == policy_path
	some r in object.get(object.get(object.get(object.get(f.contents, "prior_state", {}), "values", {}), "root_module", {}), "resources", [])
	r.address == reader_decl.shared.address
	object.get(r, "mode", "") == "data"
]

expected_reader_account := v if {
	reader_decl_ok
	not reader_decl.fixed[policy_root]
	policy_root in reader_decl.shared.roots
	count(shared_records) == 1
	r := shared_records[0]
	is_string(object.get(object.get(r, "values", {}), "insecure_value", null))
	json.is_valid(r.values.insecure_value)
	v := json.unmarshal(r.values.insecure_value)[reader_decl.shared.key]
	is_string(v)
	regex.match(`^[0-9]{12}$`, v)
}

expected_reader_arn := sprintf("arn:%s:iam::%s:role/%s", [bucket_parts[1], expected_reader_account, expected_reader_name]) if {
	expected_reader_account != bucket_account
}

# 保管庫を持つ root は、宣言 audit_evidence_reader.optional_roots に名指さない限り、読み手を必ず置く。読み手を外す退行を落とす。
deny contains msg if {
	reader_decl_ok
	not policy_root in reader_decl.optional_roots
	count([s | some s in statements; reader_statement(s)]) + count(key_reader_statements) == 0
	msg := sprintf("[PLAN-AUDIT-02] root %s は optional_roots に無い、読み手を必ず置く root ですが、%s と %s に読み手の文がありません", [policy_root, address("bucket_policy"), address("key_policy")])
}

deny contains msg if {
	count(bucket_readers) + count(key_reader_statements) > 0
	not expected_reader_arn
	msg := sprintf("[PLAN-AUDIT-02] %s と %s が読み手を名指しますが、期待の読み手のアカウント（宣言 audit_evidence_reader の、その root の固定値か、共有のアカウントの一覧の値）を読めないか、保管庫のアカウントと同じです", [address("bucket_policy"), address("key_policy")])
}

deny contains msg if {
	some sid, _ in reader_shapes
	n := count([s | some s in statements; reader_statement(s); s.Sid == sid])
	n > 1
	msg := sprintf("[PLAN-AUDIT-02] %s の調査用の role の読み取りの文 %s が %d 件です（1件まで）", [address("bucket_policy"), sid, n])
}

deny contains msg if {
	count(reader_sids) > 0
	reader_sids != {sid | some sid, _ in reader_shapes}
	msg := sprintf("[PLAN-AUDIT-02] %s の調査用の role の読み取りの文が %v だけで、一覧と読み取りの2文が揃っていません", [address("bucket_policy"), sort(reader_sids)])
}

deny contains msg if {
	count(bucket_readers) > 1
	msg := sprintf("[PLAN-AUDIT-02] %s の調査用の role の読み取りの文が、別々の role %v を名指しています", [address("bucket_policy"), sort(bucket_readers)])
}

deny contains msg if {
	bucket_policy
	key_policy
	bucket_readers != key_readers
	msg := sprintf("[PLAN-AUDIT-05] %s が読み取りを許す調査用の role %v と、%s が復号を許す別のアカウントの role %v が一致しません", [address("bucket_policy"), sort(bucket_readers), address("key_policy"), sort(key_readers)])
}

# Deny は principal の例外を持たない。9文の形は Bucket の ARN と既定の保持から決まる（audit-evidence/ADR-0102 決定1）。
bucket_arn := after("bucket").arn if is_string(object.get(after("bucket"), "arn", null))

# 作成の plan では Bucket の ARN は決まらないが、名前は決まる。ARN を名前と、鍵の Key Policy のアカウントへの委任の
# partition から組む（plan.state_backend_write_deny と同じ）。
bucket_arn := sprintf("arn:%s:s3:::%s", [partition, after("bucket").bucket]) if {
	bucket_arn_unknown
	is_string(object.get(after("bucket"), "bucket", null))
	partition
}

bucket_arn_unknown if {
	some c in lib.changes
	c.rc.address == address("bucket")
	lib.unknown_value(object.get(object.get(c.rc.change, "after_unknown", {}), "arn", false))
}

key_roots contains {"arn": a, "describe_only": describe_only(s)} if {
	some s in lib.statements(key_policy)
	s.Effect == "Allow"
	is_object(s.Principal)
	some a in lib.as_array(object.get(s.Principal, "AWS", []))
	is_string(a)
	regex.match(`^arn:aws[a-z-]*:iam::[0-9]{12}:root$`, a)
}

describe_only(s) := {x | some x in lib.lower_all(object.get(s, "Action", []))} == {"kms:describekey"}

partition := p if {
	ps := {split(r.arn, ":")[1] | some r in key_roots; not r.describe_only}
	count(ps) == 1
	some p in ps
}

objects := sprintf("%s/*", [bucket_arn])

expected_denies := {
	"DenyInsecureTransport": {"actions": {"s3:*"}, "resources": {bucket_arn, objects}, "condition": {"Bool": {"aws:SecureTransport": "false"}}},
	"DenyObjectWriteByNonService": {"actions": {"s3:PutObject"}, "resources": {objects}, "condition": {"Bool": {"aws:PrincipalIsAWSService": "false"}}},
	"DenyObjectDeletion": {"actions": {"s3:DeleteObject", "s3:DeleteObjectVersion"}, "resources": {objects}, "condition": {}},
	"DenyRetentionBeyondDefault": {"actions": {"s3:PutObject", "s3:PutObjectRetention"}, "resources": {objects}, "condition": {"NumericGreaterThan": {"s3:object-lock-remaining-retention-days": sprintf("%d", [retention.days])}}},
	"DenyOtherLockMode": {"actions": {"s3:PutObject", "s3:PutObjectRetention"}, "resources": {objects}, "condition": {"Null": {"s3:object-lock-mode": "false"}, "StringNotEquals": {"s3:object-lock-mode": retention.mode}}},
	"DenyLegalHold": {"actions": {"s3:PutObjectLegalHold"}, "resources": {objects}, "condition": {}},
	"DenyLegalHoldOnWrite": {"actions": {"s3:PutObject"}, "resources": {objects}, "condition": {"Null": {"s3:object-lock-legal-hold": "false"}}},
	"DenyEventHold": {"actions": {"s3:PutObject", "s3:PutObjectRetention", "s3:ReplicateObject"}, "resources": {objects}, "condition": {"Null": {"s3:object-lock-event-hold": "false"}}},
}

required_denies := {"DenyInsecureTransport", "DenyObjectWriteByNonService", "DenyObjectDeletion", "DenyRetentionBeyondDefault", "DenyOtherLockMode", "DenyLegalHold", "DenyLegalHoldOnWrite", "DenyEventHold"}

as_set(x) := {v | some v in lib.as_array(x)}

matches_expected(sid) if {
	e := expected_denies[sid]
	some s in statements
	s.Sid == sid
	s.Effect == "Deny"
	s.Principal == "*"
	not s.NotPrincipal
	not s.NotAction
	not s.NotResource
	as_set(s.Action) == e.actions
	as_set(s.Resource) == e.resources
	object.get(s, "Condition", {}) == e.condition
}

deny contains msg if {
	bucket_policy
	not bucket_arn
	msg := sprintf("[PLAN-AUDIT-03] %s の ARN が plan で決まらないので、Deny の Resource を確かめられません", [address("bucket")])
}

deny contains msg if {
	bucket_policy
	bucket_arn
	retention
	some sid in required_denies
	not matches_expected(sid)
	msg := sprintf("[PLAN-AUDIT-03] %s の Deny %s が、Principal \"*\" と期待の Action・Resource・Condition を持ちません", [address("bucket_policy"), sid])
}

deny contains msg if {
	bucket_policy
	some s in statements
	s.Effect == "Deny"
	some _, kv in object.get(s, "Condition", {})
	some k, _ in kv
	lower(k) in {"aws:principalarn", "aws:userid", "aws:principalaccount", "aws:principalorgid"}
	msg := sprintf("[PLAN-AUDIT-03] %s の Deny %v が、主体による例外（%s）を持ちます", [address("bucket_policy"), object.get(s, "Sid", ""), k])
}

# 書き込みを許す要求元と、暗号化を許す要求元が食い違うと、配信が落ちるか、別の書き手に鍵を開く。文は principal のサービスで拾う。
service_sources(body, service, key) := {v |
	some s in lib.statements(body)
	s.Effect == "Allow"
	is_object(s.Principal)
	service in lib.as_array(object.get(s.Principal, "Service", []))
	some v in lib.limiting_values(s, key)
}

bucket_trails := service_sources(bucket_policy, "cloudtrail.amazonaws.com", "aws:sourcearn")

key_trails := service_sources(key_policy, "cloudtrail.amazonaws.com", "aws:sourcearn")

deny contains msg if {
	bucket_policy
	key_policy
	count(bucket_trails) == 0
	msg := sprintf("[PLAN-AUDIT-05] %s が、組織の trail に書き込みを許していません", [address("bucket_policy")])
}

deny contains msg if {
	bucket_policy
	key_policy
	bucket_trails != key_trails
	msg := sprintf("[PLAN-AUDIT-05] %s が書き込みを許す trail %v と、%s が暗号化を許す trail %v が一致しません", [address("bucket_policy"), bucket_trails, address("key_policy"), key_trails])
}

deny contains msg if {
	bucket_policy
	key_policy
	key_config := service_sources(key_policy, "config.amazonaws.com", "aws:sourceaccount")
	landing_config != key_config
	msg := sprintf("[PLAN-AUDIT-05] %s が書き込みを許す Config のアカウント %v と、%s が暗号化を許すアカウント %v が一致しません", [address("landing_bucket_policy"), landing_config, address("key_policy"), key_config])
}

# GuardDuty の書き出しは GuardDuty の受けの Bucket が受け、同じリージョンの複製で保管庫へ運ぶ（audit-evidence/ADR-0106）。
# 保管庫は GuardDuty の Allow を持たない。受けの Bucket が無いときは空の文書として読み、鍵が GuardDuty に開いたままの形を
# 一致の検査で落とす。
guardduty_policy := json.unmarshal(after("guardduty_landing_bucket_policy").policy) if {
	is_string(object.get(after("guardduty_landing_bucket_policy"), "policy", null))
	json.is_valid(after("guardduty_landing_bucket_policy").policy)
}

guardduty_body := guardduty_policy if guardduty_policy

else := {"Statement": []}

deny contains msg if {
	after("guardduty_landing_bucket_policy")
	not guardduty_policy
	msg := sprintf("[PLAN-AUDIT-07] %s の policy が plan で決まらないか、JSON として読めません", [address("guardduty_landing_bucket_policy")])
}

deny contains msg if {
	after("guardduty_landing_bucket")
	object.get(after("guardduty_landing_bucket"), "object_lock_enabled", null) != false
	msg := sprintf("[PLAN-AUDIT-07] %s が Object Lock を無効にしていません", [address("guardduty_landing_bucket")])
}

# 受けの Bucket の ARN は名前と保管庫の partition から組む（作成の plan では arn が決まらない）。
guardduty_arn := sprintf("arn:%s:s3:::%s", [split(bucket_arn, ":")[1], after("guardduty_landing_bucket").bucket]) if {
	bucket_arn
	is_string(object.get(after("guardduty_landing_bucket"), "bucket", null))
}

guardduty_objects := sprintf("%s/*", [guardduty_arn])

deny contains msg if {
	guardduty_landing_present
	bucket_arn
	not guardduty_arn
	msg := sprintf("[PLAN-AUDIT-07] %s の名前が plan で決まらないので、GuardDuty の受けの Bucket Policy を確かめられません", [address("guardduty_landing_bucket")])
}

deny contains msg if {
	some s in statements
	s.Effect == "Allow"
	"guardduty.amazonaws.com" in lib.as_array(object.get(object.get(s, "Principal", {}), "Service", []))
	msg := sprintf("[PLAN-AUDIT-07] %s の Allow %v が GuardDuty に許しています。GuardDuty は GuardDuty の受けの Bucket へ書き出します", [address("bucket_policy"), object.get(s, "Sid", "")])
}

deny contains msg if {
	some s in lib.statements(guardduty_body)
	s.Effect == "Allow"
	not service_only(s)
	msg := sprintf("[PLAN-AUDIT-07] %s の Allow %v が、サービス principal だけを名指していません", [address("guardduty_landing_bucket_policy"), object.get(s, "Sid", "")])
}

deny contains msg if {
	some s in lib.statements(guardduty_body)
	s.Effect == "Allow"
	not source_limited(s)
	msg := sprintf("[PLAN-AUDIT-07] %s の Allow %v が、aws:SourceArn か aws:SourceAccount で要求元を wildcard と policy 変数の無い値に限っていません", [address("guardduty_landing_bucket_policy"), object.get(s, "Sid", "")])
}

deny contains msg if {
	guardduty_policy
	count(guardduty_sources(guardduty_body, "s3:putobject")) == 0
	msg := sprintf("[PLAN-AUDIT-07] %s が、GuardDuty に書き込みを許していません", [address("guardduty_landing_bucket_policy")])
}

# GuardDuty は Bucket の位置の読み取り・書き込み・鍵の生成の3つが揃って書き出せるので、detector を Action ごとに比べる。
guardduty_allows(body) := [s |
	some s in lib.statements(body)
	s.Effect == "Allow"
	is_object(s.Principal)
	"guardduty.amazonaws.com" in lib.as_array(object.get(s.Principal, "Service", []))
]

guardduty_sources(body, action) := {v |
	some s in guardduty_allows(body)
	action in lib.lower_all(lib.as_array(object.get(s, "Action", [])))
	some v in lib.limiting_values(s, "aws:sourcearn")
}

deny contains msg if {
	key_policy
	bucket_write := guardduty_sources(guardduty_body, "s3:putobject")
	key_write := guardduty_sources(key_policy, "kms:generatedatakey")
	bucket_write != key_write
	msg := sprintf("[PLAN-AUDIT-05] %s が書き込みを許す GuardDuty の detector %v と、%s が暗号化を許す detector %v が一致しません", [address("guardduty_landing_bucket_policy"), bucket_write, address("key_policy"), key_write])
}

deny contains msg if {
	guardduty_policy
	location := guardduty_sources(guardduty_policy, "s3:getbucketlocation")
	write := guardduty_sources(guardduty_policy, "s3:putobject")
	location != write
	msg := sprintf("[PLAN-AUDIT-05] %s が Bucket の位置の読み取りを許す GuardDuty の detector %v と、書き込みを許す detector %v が一致しません", [address("guardduty_landing_bucket_policy"), location, write])
}

# 位置の読み取りは受けの Bucket の ARN を、書き込みは受けの Bucket のすべての object を対象にする（audit-evidence/ADR-0102 決定2）。
guardduty_resources := {"s3:getbucketlocation": guardduty_arn, "s3:putobject": guardduty_objects}

deny contains msg if {
	guardduty_arn
	some s in guardduty_allows(guardduty_body)
	some a in lib.lower_all(lib.as_array(object.get(s, "Action", [])))
	want := guardduty_resources[a]
	as_set(object.get(s, "Resource", [])) != {want}
	msg := sprintf("[PLAN-AUDIT-07] %s の GuardDuty の Allow %v の Resource が、%s だけではありません", [address("guardduty_landing_bucket_policy"), object.get(s, "Sid", ""), want])
}

# GuardDuty の Allow の Principal は GuardDuty の service principal だけで、Action ごとにちょうど1文（audit-evidence/ADR-0102 決定2）。
# GuardDuty の受けの Bucket の Allow は GuardDuty の文だけ（audit-evidence/ADR-0106 決定6）。
deny contains msg if {
	some s in lib.statements(guardduty_body)
	s.Effect == "Allow"
	service_only(s)
	as_set(object.get(s.Principal, "Service", [])) != {"guardduty.amazonaws.com"}
	msg := sprintf("[PLAN-AUDIT-07] %s の Allow %v の Principal が、guardduty.amazonaws.com だけではありません", [address("guardduty_landing_bucket_policy"), object.get(s, "Sid", "")])
}

deny contains msg if {
	guardduty_policy
	some action in {"s3:getbucketlocation", "s3:putobject"}
	n := count([s | some s in guardduty_allows(guardduty_policy); action in lib.lower_all(lib.as_array(object.get(s, "Action", [])))])
	n > 1
	msg := sprintf("[PLAN-AUDIT-07] %s の GuardDuty の Allow のうち %s を持つ文が %d 件です（1文にしてください）", [address("guardduty_landing_bucket_policy"), action, n])
}

# wildcard や余分な Action の Allow は、Action ごとの比較から漏れる。
guardduty_actions := {"guardduty_landing_bucket_policy": [{"s3:getbucketlocation"}, {"s3:putobject"}], "key_policy": [{"kms:generatedatakey"}]}

deny contains msg if {
	some key in ["guardduty_landing_bucket_policy", "key_policy"]
	body := {"guardduty_landing_bucket_policy": guardduty_body, "key_policy": key_policy}[key]
	some s in guardduty_allows(body)
	raw := lib.as_array(object.get(s, "Action", []))
	actions := {lower(a) | some a in raw; is_string(a)}
	not guardduty_action_ok(raw, actions, guardduty_actions[key])
	msg := sprintf("[PLAN-AUDIT-05] %s の GuardDuty の Allow %v の Action %v が、%v のどれか1つではありません", [address(key), object.get(s, "Sid", ""), actions, guardduty_actions[key]])
}

guardduty_action_ok(raw, actions, allowed) if {
	every a in raw { is_string(a) }
	actions in allowed
}

deny contains msg if {
	some key in ["guardduty_landing_bucket_policy", "key_policy"]
	body := {"guardduty_landing_bucket_policy": guardduty_body, "key_policy": key_policy}[key]
	some s in guardduty_allows(body)
	count(lib.limiting_values(s, "aws:sourcearn")) == 0
	msg := sprintf("[PLAN-AUDIT-05] %s の GuardDuty の Allow %v が、aws:SourceArn で detector を名指していません", [address(key), object.get(s, "Sid", "")])
}

# 証跡の鍵の SSE-KMS でない GuardDuty の書き込みを拒む2文（GuardDuty User Guide「Exporting generated findings to Amazon S3」の例）。
expected_guardduty_denies := {
	"DenyGuardDutyUnencryptedObjectUploads": {"s3:x-amz-server-side-encryption": "aws:kms"},
	"DenyGuardDutyIncorrectEncryptionHeader": "key",
}

# 鍵は、宣言の Key Policy が付く鍵（key_id）で、保管庫と同じ partition・アカウント・リージョン（保管庫の名前の account
# regional namespace の接尾辞）のものであること。
guardduty_deny_condition(want, cond) if {
	is_string(want)
	want == "key"
	object.keys(cond) == {"StringNotEquals"}
	object.keys(cond.StringNotEquals) == {"s3:x-amz-server-side-encryption-aws-kms-key-id"}
	cond.StringNotEquals["s3:x-amz-server-side-encryption-aws-kms-key-id"] == vault_key_arn
}

vault_key_arn := sprintf("arn:%s:kms:%s:%s:key/%s", [split(bucket_arn, ":")[1], m[2], m[1], key_id]) if {
	m := regex.find_all_string_submatch_n(`-([0-9]{12})-([a-z0-9-]+)-an$`, bucket_arn, 1)[0]
	key_id := object.get(after("key_policy"), "key_id", null)
	is_string(key_id)
	key_id != ""
}

guardduty_deny_condition(want, cond) if {
	is_object(want)
	cond == {"StringNotEquals": want}
}

matches_guardduty_deny(sid) if {
	some s in lib.statements(guardduty_body)
	s.Sid == sid
	s.Effect == "Deny"
	s.Principal == {"Service": "guardduty.amazonaws.com"}
	not s.NotPrincipal
	not s.NotAction
	not s.NotResource
	as_set(s.Action) == {"s3:PutObject"}
	as_set(s.Resource) == {guardduty_objects}
	guardduty_deny_condition(expected_guardduty_denies[sid], object.get(s, "Condition", {}))
}

deny contains msg if {
	guardduty_policy
	guardduty_arn
	count(guardduty_sources(guardduty_policy, "s3:putobject")) > 0
	some sid, _ in expected_guardduty_denies
	not matches_guardduty_deny(sid)
	msg := sprintf("[PLAN-AUDIT-03] %s の Deny %s が、Principal guardduty.amazonaws.com と期待の Action・Resource・Condition を持ちません", [address("guardduty_landing_bucket_policy"), sid])
}

# folder を書く role の例外（audit-evidence/ADR-0106 決定6・9）。例外は、サービスでない主体の書き込みの Deny から1つの role を
# 外す形と、その role の書き込みを folder の key に限る Deny の対だけで、role は受けの Bucket のアカウントの CI の apply の role。
# GuardDuty の Allow の条件は、StringEquals の aws:SourceAccount と aws:SourceArn の2つだけで、aws:SourceArn は detector の
# ARN であること（GuardDuty User Guide「Exporting generated findings to Amazon S3」の例の形）。演算子を分けると、要求元の値が
# どの条件を満たすかを集合の比較で読めない。
guardduty_allow_condition_ok(s) if {
	object.keys(object.get(s, "Condition", {})) == {"StringEquals"}
	object.keys(s.Condition.StringEquals) == {"aws:SourceAccount", "aws:SourceArn"}
	every d in lib.as_array(s.Condition.StringEquals["aws:SourceArn"]) {
		is_string(d)
		regex.match(`^arn:aws[a-z-]*:guardduty:[a-z0-9-]+:[0-9]{12}:detector/[A-Za-z0-9]{1,300}$`, d)
	}
}

deny contains msg if {
	some s in guardduty_allows(guardduty_body)
	not guardduty_allow_condition_ok(s)
	msg := sprintf("[PLAN-AUDIT-07] %s の GuardDuty の Allow %v の条件が、StringEquals の aws:SourceAccount と detector の ARN の aws:SourceArn の2つだけではありません", [address("guardduty_landing_bucket_policy"), object.get(s, "Sid", "")])
}

# GuardDuty の Allow の要求元のアカウントは、その文が名指す detector の ARN のアカウントと同じであること（違えば、
# GuardDuty の要求は2つの条件を同時に満たせない）。
deny contains msg if {
	some s in guardduty_allows(guardduty_body)
	accounts := {v | some v in lib.limiting_values(s, "aws:sourceaccount")}
	detector_accounts := {split(d, ":")[4] | some d in lib.limiting_values(s, "aws:sourcearn")}
	count(detector_accounts) > 0
	accounts != detector_accounts
	msg := sprintf("[PLAN-AUDIT-07] %s の GuardDuty の Allow %v の aws:SourceAccount %v が、aws:SourceArn の detector のアカウント %v と一致しません", [address("guardduty_landing_bucket_policy"), object.get(s, "Sid", ""), accounts, detector_accounts])
}

# folder は書き込みを許す detector の ARN のアカウントとリージョンの組から組む（Allow の要求元のアカウントとリージョンを
# 別々に集めて掛け合わせると、detector の無いアカウントの folder を通してしまう）。
expected_folders := {sprintf("%s/AWSLogs/%s/GuardDuty/%s/", [guardduty_arn, split(d, ":")[4], split(d, ":")[3]]) | some d in guardduty_sources(guardduty_body, "s3:putobject")}

# 受けの Bucket の名前（<project>-<env>-audit-gd-<account>-<region>-an）の前半から、log-archive の CI の apply の role
# （<project>-<env>-ci-apply。deployment-identity の公開契約）を組む。
expected_folder_writer := sprintf("arn:%s:iam::%s:role/%s-ci-apply", [split(guardduty_arn, ":")[1], m[2], m[1]]) if {
	m := regex.find_all_string_submatch_n(`^arn:aws[a-z-]*:s3:::(.+)-audit-gd-([0-9]{12})-[a-z0-9-]+-an$`, guardduty_arn, 1)[0]
}

folder_writer := w if {
	ws := {w |
		some s in lib.statements(guardduty_body)
		s.Sid == "DenyFolderWriterOutsideFolders"
		w := s.Condition.ArnEquals["aws:PrincipalArn"]
	}
	count(ws) == 1
	some w in ws
	w == expected_folder_writer
}

folder_denies_match if {
	writer := folder_writer
	some a in lib.statements(guardduty_body)
	a.Sid == "DenyObjectWriteByNonService"
	a.Effect == "Deny"
	a.Principal == "*"
	not a.NotPrincipal
	not a.NotAction
	not a.NotResource
	as_set(a.Action) == {"s3:PutObject"}
	as_set(a.Resource) == {guardduty_objects}
	a.Condition == {"Bool": {"aws:PrincipalIsAWSService": "false"}, "ArnNotEquals": {"aws:PrincipalArn": writer}}
	some b in lib.statements(guardduty_body)
	b.Sid == "DenyFolderWriterOutsideFolders"
	b.Effect == "Deny"
	b.Principal == "*"
	not b.NotPrincipal
	not b.NotAction
	not b.Resource
	as_set(b.Action) == {"s3:PutObject"}
	as_set(b.NotResource) == expected_folders
	b.Condition == {"ArnEquals": {"aws:PrincipalArn": writer}}
}

# 受けの Bucket の Deny のうち、例外を持たない2文（audit-evidence/ADR-0106 決定6）。サービスでない主体の書き込みの Deny は、
# folder の例外の対で見る。
expected_guardduty_landing_denies := {
	"DenyInsecureTransport": {"actions": {"s3:*"}, "resources": {guardduty_arn, guardduty_objects}, "condition": {"Bool": {"aws:SecureTransport": "false"}}},
	"DenyObjectDeletion": {"actions": {"s3:DeleteObject", "s3:DeleteObjectVersion"}, "resources": {guardduty_objects}, "condition": {}},
}

matches_guardduty_landing_deny(sid) if {
	e := expected_guardduty_landing_denies[sid]
	some s in lib.statements(guardduty_body)
	s.Sid == sid
	s.Effect == "Deny"
	s.Principal == "*"
	not s.NotPrincipal
	not s.NotAction
	not s.NotResource
	as_set(s.Action) == e.actions
	as_set(s.Resource) == e.resources
	object.get(s, "Condition", {}) == e.condition
}

deny contains msg if {
	guardduty_policy
	guardduty_arn
	some sid, _ in expected_guardduty_landing_denies
	not matches_guardduty_landing_deny(sid)
	msg := sprintf("[PLAN-AUDIT-07] %s の Deny %s が、Principal \"*\" と期待の Action・Resource・Condition を持ちません", [address("guardduty_landing_bucket_policy"), sid])
}

deny contains msg if {
	guardduty_policy
	guardduty_arn
	not folder_denies_match
	msg := sprintf("[PLAN-AUDIT-07] %s が、サービスでない主体の書き込みの Deny から、受けの Bucket のアカウントの CI の apply の role だけを外し、その role の書き込みを folder %v に限る Deny の対を持ちません", [address("guardduty_landing_bucket_policy"), expected_folders])
}

deny contains msg if {
	some s in lib.statements(guardduty_body)
	s.Effect == "Deny"
	not s.Sid in {"DenyObjectWriteByNonService", "DenyFolderWriterOutsideFolders"}
	some _, kv in object.get(s, "Condition", {})
	some k, _ in kv
	lower(k) in {"aws:principalarn", "aws:userid", "aws:principalaccount", "aws:principalorgid"}
	msg := sprintf("[PLAN-AUDIT-07] %s の Deny %v が、主体による例外（%s）を持ちます", [address("guardduty_landing_bucket_policy"), object.get(s, "Sid", ""), k])
}

# folder は 0 byte なので、失効は 0 byte を超える object に限る（audit-evidence/ADR-0106 決定5・9）。mock の plan は設定しない
# filter の大きさにも 0 を入れるので、この規則が意味を持つのは実際の provider の plan である。
guardduty_expiration_keeps_folders(rule) if {
	filters := object.get(rule, "filter", [])
	count(filters) == 1
	filters[0].object_size_greater_than == 0
}

guardduty_expiration_keeps_folders(rule) if {
	filters := object.get(rule, "filter", [])
	count(filters) == 1
	object.get(filters[0], "object_size_greater_than", null) == null
	and_terms := object.get(filters[0], "and", [])
	count(and_terms) == 1
	and_terms[0].object_size_greater_than == 0
}

guardduty_expiration_rules := [rule |
	some rule in object.get(after("guardduty_lifecycle_configuration"), "rule", [])
	rule.status == "Enabled"
	some e in object.get(rule, "expiration", [])
	expires_current(e)
]

# 日数か日付で現行の版を失効させる（期限切れの delete marker だけを消す規則は当たらない）。
expires_current(e) if {
	is_number(object.get(e, "days", null))
	e.days > 0
}

expires_current(e) if {
	is_string(object.get(e, "date", null))
	e.date != ""
}

deny contains msg if {
	after("guardduty_lifecycle_configuration")
	count(guardduty_expiration_rules) == 0
	msg := sprintf("[PLAN-AUDIT-07] %s が、日数か日付で失効させる有効な規則を持ちません", [address("guardduty_lifecycle_configuration")])
}

deny contains msg if {
	some rule in guardduty_expiration_rules
	not guardduty_expiration_keeps_folders(rule)
	msg := sprintf("[PLAN-AUDIT-07] %s の規則 %v の失効が、0 byte を超える object に限られていません（folder が失効します）", [address("guardduty_lifecycle_configuration"), object.get(rule, "id", "")])
}

# S3 は、大きさの filter を持つルールの中断した multipart upload の中止を拒む（apply で InvalidRequest）。失効の規則は
# 大きさの filter を持つので、中止を持てない。
deny contains msg if {
	some rule in guardduty_expiration_rules
	count(object.get(rule, "abort_incomplete_multipart_upload", [])) > 0
	msg := sprintf("[PLAN-AUDIT-07] %s の失効の規則 %v が、中断した multipart upload の中止を持ちます（大きさの filter と併せられません）", [address("guardduty_lifecycle_configuration"), object.get(rule, "id", "")])
}

deny contains msg if {
	some rule in object.get(after("guardduty_lifecycle_configuration"), "rule", [])
	count(object.get(rule, "abort_incomplete_multipart_upload", [])) > 0
	has_size_filter(rule)
	msg := sprintf("[PLAN-AUDIT-07] %s の規則 %v が、中断した multipart upload の中止と大きさの filter を併せて持ちます", [address("guardduty_lifecycle_configuration"), object.get(rule, "id", "")])
}

# provider は、書かない filter の大きさを plan でも読み戻しでも null にする（空の filter は null の list に読み戻す）。and の
# 中の大きさは書かなくても 0 になり得るので、0 を超える値だけを数える。
has_size_filter(rule) if {
	some f in object.get(rule, "filter", [])
	some k in ["object_size_greater_than", "object_size_less_than"]
	is_number(object.get(f, k, null))
}

has_size_filter(rule) if {
	some f in object.get(rule, "filter", [])
	some term in object.get(f, "and", [])
	some k in ["object_size_greater_than", "object_size_less_than"]
	object.get(term, k, 0) > 0
}

# GuardDuty の書き出しの key は finding のアカウントの prefix を持つ。受けの Bucket は、finding のアカウントごとに
# AWSLogs/<アカウント>/GuardDuty/ を1ルールで運び、ほかは運ばない（audit-evidence/ADR-0106 決定3）。委任管理者は、書き込みを
# 許す detector の ARN のアカウントで、1つに決まらなければ複製のルールを確かめずに落とす。
guardduty_writer_accounts := {split(d, ":")[4] | some d in guardduty_sources(guardduty_body, "s3:putobject")}

guardduty_admin := account if {
	count(guardduty_writer_accounts) == 1
	some account in guardduty_writer_accounts
}

deny contains msg if {
	after("guardduty_replication_configuration")
	after("guardduty_landing_bucket")
	guardduty_policy
	count(guardduty_writer_accounts) != 1
	msg := sprintf("[PLAN-AUDIT-07] %s の prefix を確かめる委任管理者のアカウントが、GuardDuty の書き込みを許す detector から1つに決まりません（%v）", [address("guardduty_replication_configuration"), guardduty_writer_accounts])
}

# 期待の finding のアカウントは、照らす policy と独立した値から取る。root ごとの固定の宣言（audit_evidence_guardduty_findings.fixed。
# reference の root）か、同じ root の plan が読んだ共有のアカウントの一覧の data source の、宣言 shared.retired_envs のその root の
# env を除く値と、組織の data source の管理アカウント（audit_evidence_guardduty_findings.shared。env の root）。どちらも読めないか、
# 外す env が共有の一覧に無ければ落とす。
findings_decl := object.get(data.policy_plan, "audit_evidence_guardduty_findings", null)

findings_decl_ok if {
	is_object(findings_decl)
	object.keys(findings_decl) == {"fixed", "shared"}
	is_object(findings_decl.fixed)
	every _, v in findings_decl.fixed {
		is_array(v)
		count(v) > 0
		every a in v {
			is_string(a)
			regex.match(`^[0-9]{12}$`, a)
		}
	}
	is_object(findings_decl.shared)
	object.keys(findings_decl.shared) == {"address", "organization_address", "roots", "retired_envs"}
	is_string(findings_decl.shared.address)
	is_string(findings_decl.shared.organization_address)
	is_array(findings_decl.shared.roots)
	every r in findings_decl.shared.roots { is_string(r) }
	retired_envs_ok(findings_decl.shared.retired_envs, findings_decl.shared.roots)
}

# retired_envs は、shared.roots のすべての root の名前から、外す env の名前の重複の無い配列（空でもよい）へ。
retired_envs_ok(retired, roots) if {
	is_object(retired)
	object.keys(retired) == {r | some r in roots}
	every _, envs in retired {
		is_array(envs)
		count({e | some e in envs}) == count(envs)
		every e in envs {
			is_string(e)
			regex.match(`^[a-z][a-z0-9-]*$`, e)
		}
	}
}

deny contains msg if {
	after("guardduty_replication_configuration")
	not findings_decl_ok
	msg := "[PLAN-AUDIT-07] 宣言 audit_evidence_guardduty_findings が無いか、root の名前から 12 桁のアカウントの ID の空でない配列への fixed と、address・organization_address・roots・retired_envs（roots の各 root から外す env の名前の重複の無い配列へ）を持つ shared だけを持つ object ではありません"
}

prior_data(address) := [r |
	some f in input
	f.path == policy_path
	some r in object.get(object.get(object.get(object.get(f.contents, "prior_state", {}), "values", {}), "root_module", {}), "resources", [])
	r.address == address
	object.get(r, "mode", "") == "data"
]

expected_finding_accounts := {a | some a in fixed} if {
	findings_decl_ok
	fixed := findings_decl.fixed[policy_root]
}

# 照らす複製の設定は、期待を読む plan のファイル（照らす Bucket Policy のファイル）に在るものに限る。
guardduty_replication_in_policy_file if {
	some c in lib.changes
	c.rc.address == address("guardduty_replication_configuration")
	c.path == policy_path
	is_object(c.rc.change.after)
	c.rc.change.after == after("guardduty_replication_configuration")
}

expected_finding_accounts := shared | {management} if {
	findings_decl_ok
	not findings_decl.fixed[policy_root]
	policy_root in findings_decl.shared.roots
	guardduty_replication_in_policy_file
	shared_rs := prior_data(findings_decl.shared.address)
	count(shared_rs) == 1
	value := object.get(object.get(shared_rs[0], "values", {}), "insecure_value", null)
	is_string(value)
	json.is_valid(value)
	ids := json.unmarshal(value)
	is_object(ids)
	retired := {e | some e in findings_decl.shared.retired_envs[policy_root]}
	every e in retired { e in object.keys(ids) }
	shared := {v | some k, v in ids; not k in retired}
	every _, v in ids {
		is_string(v)
		regex.match(`^[0-9]{12}$`, v)
	}
	org_rs := prior_data(findings_decl.shared.organization_address)
	count(org_rs) == 1
	management := object.get(object.get(org_rs[0], "values", {}), "master_account_id", null)
	is_string(management)
	regex.match(`^[0-9]{12}$`, management)
}

deny contains msg if {
	after("guardduty_replication_configuration")
	findings_decl_ok
	not expected_finding_accounts
	msg := sprintf("[PLAN-AUDIT-07] root %s の期待の finding のアカウント（宣言 audit_evidence_guardduty_findings の固定値か、共有のアカウントの一覧から宣言の外す env を除いた値と管理アカウントの値。外す env は共有の一覧に在ること）を読めません", [policy_root])
}

deny contains msg if {
	guardduty_admin
	expected_finding_accounts
	not guardduty_admin in expected_finding_accounts
	msg := sprintf("[PLAN-AUDIT-07] 期待の finding のアカウント %v が、委任管理者のアカウント %s を含みません", [sort(expected_finding_accounts), guardduty_admin])
}

guardduty_rules := object.get(after("guardduty_replication_configuration"), "rule", [])

guardduty_rule_ok(i, r, a) if {
	r.id == sprintf("guardduty-to-vault-%s", [a])
	replication_rule_matches(r, sprintf("AWSLogs/%s/GuardDuty/", [a]), rule_unknown("guardduty_replication_configuration", i))
}

deny contains msg if {
	after("guardduty_replication_configuration")
	bucket_arn
	accounts := expected_finding_accounts
	not guardduty_rules_match(accounts)
	msg := sprintf("[PLAN-AUDIT-07] %s が、finding のアカウント %v のそれぞれについて、AWSLogs/<アカウント>/GuardDuty/ の SSE-KMS の object を保管庫 %s へ運び、delete marker を運ばず、metrics を有効にして RTC を使わない、id が guardduty-to-vault-<アカウント> の1ルールずつ（priority は重ならない）ではありません", [address("guardduty_replication_configuration"), sort(accounts), bucket_arn])
}

guardduty_rules_match(accounts) if {
	count(guardduty_rules) == count(accounts)
	every a in accounts {
		count([i | some i, r in guardduty_rules; guardduty_rule_ok(i, r, a)]) == 1
	}
	count({r.priority | some r in guardduty_rules}) == count(guardduty_rules)
}

# 複製の role が保管庫へ書ける範囲は、finding のアカウントの GuardDuty の prefix だけ（audit-evidence/ADR-0106 決定4）。
guardduty_role_statements := lib.statements(json.unmarshal(after("guardduty_replication_role_policy").policy)) if {
	is_string(object.get(after("guardduty_replication_role_policy"), "policy", null))
}

# Action ごとに宛先を集める。一方の Action だけが宛先を持つ形を、もう一方で埋め合わせない。
guardduty_role_replicate_resources(action) := {r |
	some st in guardduty_role_statements
	st.Effect == "Allow"
	some act in lib.as_array(st.Action)
	lower(act) == action
	some r in lib.as_array(st.Resource)
}

deny contains msg if {
	after("guardduty_replication_configuration")
	bucket_arn
	accounts := expected_finding_accounts
	expected := {sprintf("%s/AWSLogs/%s/GuardDuty/*", [bucket_arn, a]) | some a in accounts}
	some action in ["s3:replicateobject", "s3:replicatetags"]
	guardduty_role_replicate_resources(action) != expected
	msg := sprintf("[PLAN-AUDIT-07] %s が %s を許す宛先 %v が、finding のアカウントの保管庫の prefix %v と一致しません", [address("guardduty_replication_role_policy"), action, sort(guardduty_role_replicate_resources(action)), sort(expected)])
}

# 証跡の鍵が複製の role に暗号化を許す宛先も、finding のアカウントの保管庫の prefix だけ（audit-evidence/ADR-0201 決定1）。
# role の ARN は、受けの Bucket の名前（`<name>-<account>-<region>-an`）の name とアカウントから、複製の role の名前の規則
# （`<name>-replication`。audit-evidence/ADR-0106 決定4）で組む。role を作る plan でも、Key Policy を照らせる。
guardduty_replication_role := sprintf("arn:%s:iam::%s:role/%s-replication", [split(bucket_arn, ":")[1], m[2], m[1]]) if {
	m := regex.find_all_string_submatch_n(`^(.+)-([0-9]{12})-[a-z0-9-]+-an$`, object.get(after("guardduty_landing_bucket"), "bucket", ""), 1)[0]
}

# 複製の設定の role が決まるなら、名前の規則から組んだ ARN と一致する。
deny contains msg if {
	role := object.get(after("guardduty_replication_configuration"), "role", null)
	is_string(role)
	guardduty_replication_role
	role != guardduty_replication_role
	msg := sprintf("[PLAN-AUDIT-07] %s の role %s が、受けの Bucket の名前から組んだ複製の role %s ではありません", [address("guardduty_replication_configuration"), role, guardduty_replication_role])
}

# Action ごとに宛先を集める。一方の Action だけが宛先を持つ形を、もう一方で埋め合わせない。
guardduty_key_write_contexts(action) := {c |
	some st in lib.statements(key_policy)
	st.Effect == "Allow"
	guardduty_replication_role in lib.as_array(object.get(object.get(st, "Principal", {}), "AWS", []))
	some act in lib.as_array(st.Action)
	lower(act) == action
	some c in lib.as_array(object.get(object.get(object.get(st, "Condition", {}), "StringLike", {}), "kms:EncryptionContext:aws:s3:arn", []))
}

deny contains msg if {
	after("guardduty_replication_configuration")
	bucket_arn
	key_policy
	guardduty_replication_role
	accounts := expected_finding_accounts
	expected := {sprintf("%s/AWSLogs/%s/GuardDuty/*", [bucket_arn, a]) | some a in accounts}
	some action in ["kms:encrypt", "kms:generatedatakey"]
	guardduty_key_write_contexts(action) != expected
	msg := sprintf("[PLAN-AUDIT-07] %s が複製の role %s に %s を許す宛先 %v が、finding のアカウントの保管庫の prefix %v と一致しません", [address("key_policy"), guardduty_replication_role, action, sort(guardduty_key_write_contexts(action)), sort(expected)])
}

# 外のアカウントが alias から鍵を知る DescribeKey の文（modules/kms の CrossAccountDescribeKey）は、Config が配信する
# アカウントのうち鍵のアカウントの外と、組織の trail を作るアカウントに置く。鍵のアカウントは root への委任が DescribeKey を
# 持つ（audit-evidence/ADR-0201 決定5）。trail を作るアカウントは plan に現れないので、Config の外は1つまでを見る。どの
# アカウントかは Unit Test が入力から固定する。形は plan.kms_key_policy の PLAN-KMS-13 が見る。
describe_key_accounts := {split(r.arn, ":")[4] | some r in key_roots; r.describe_only}

key_accounts := {split(r.arn, ":")[4] | some r in key_roots; not r.describe_only}

deny contains msg if {
	bucket_policy
	key_policy
	bucket_config := landing_config - key_accounts
	missing := bucket_config - describe_key_accounts
	count(missing) > 0
	msg := sprintf("[PLAN-AUDIT-05] %s が書き込みを許す Config のアカウント %v の一部 %v に、%s が kms:DescribeKey を許していません", [address("landing_bucket_policy"), bucket_config, missing, address("key_policy")])
}

deny contains msg if {
	bucket_policy
	key_policy
	extra := (describe_key_accounts - landing_config) | (describe_key_accounts & key_accounts)
	not one_trail_creator(extra)
	msg := sprintf("[PLAN-AUDIT-05] %s が kms:DescribeKey を許す、Config の外のアカウント %v が、組織の trail を作る鍵の外の1つのアカウントに限られていません", [address("key_policy"), extra])
}

one_trail_creator(extra) if count(extra) == 0

one_trail_creator(extra) if {
	count(extra) == 1
	count(extra & key_accounts) == 0
}

# Config の配信は受けの Bucket が受け、同じリージョンの複製で保管庫へ運ぶ（audit-evidence/ADR-0106）。保管庫は Config の
# Allow を持たず、複製を Config の prefix の外で拒む。受けの Bucket は Object Lock を持たない（Config は Object Lock の既定の
# 保持を持つ Bucket へ配信できない）。
landing_policy := json.unmarshal(after("landing_bucket_policy").policy) if {
	is_string(object.get(after("landing_bucket_policy"), "policy", null))
	json.is_valid(after("landing_bucket_policy").policy)
}

# 受けの Bucket が無いときは空にして、鍵が Config に開いたままの形を一致の検査で落とす。
landing_config := service_sources(landing_policy, "config.amazonaws.com", "aws:sourceaccount") if landing_policy

else := set()

deny contains msg if {
	after("landing_bucket_policy")
	not landing_policy
	msg := sprintf("[PLAN-AUDIT-06] %s の policy が plan で決まらないか、JSON として読めません", [address("landing_bucket_policy")])
}

deny contains msg if {
	after("landing_bucket")
	object.get(after("landing_bucket"), "object_lock_enabled", null) != false
	msg := sprintf("[PLAN-AUDIT-06] %s が Object Lock を無効にしていません", [address("landing_bucket")])
}

deny contains msg if {
	some s in statements
	s.Effect == "Allow"
	"config.amazonaws.com" in lib.as_array(object.get(object.get(s, "Principal", {}), "Service", []))
	msg := sprintf("[PLAN-AUDIT-06] %s の Allow %v が Config に書き込みを許しています。Config は受けの Bucket へ配信します", [address("bucket_policy"), object.get(s, "Sid", "")])
}

deny contains msg if {
	some s in lib.statements(landing_policy)
	s.Effect == "Allow"
	not service_only(s)
	msg := sprintf("[PLAN-AUDIT-06] %s の Allow %v が、サービス principal だけを名指していません", [address("landing_bucket_policy"), object.get(s, "Sid", "")])
}

deny contains msg if {
	some s in lib.statements(landing_policy)
	s.Effect == "Allow"
	not source_limited(s)
	msg := sprintf("[PLAN-AUDIT-06] %s の Allow %v が、aws:SourceArn か aws:SourceAccount で要求元を wildcard と policy 変数の無い値に限っていません", [address("landing_bucket_policy"), object.get(s, "Sid", "")])
}

deny contains msg if {
	landing_policy
	count(landing_config) == 0
	msg := sprintf("[PLAN-AUDIT-06] %s が、Config に書き込みを許していません", [address("landing_bucket_policy")])
}

expected_replication_notresources := {sprintf("%s/AWSLogs/%s/Config/*", [bucket_arn, a]) | some a in landing_config} | expected_guardduty_notresources

expected_guardduty_notresources := {sprintf("%s/AWSLogs/%s/GuardDuty/*", [bucket_arn, a]) | some a in expected_finding_accounts} if guardduty_landing_present

expected_guardduty_notresources := set() if not guardduty_landing_present

some_landing_present if landing_present

some_landing_present if guardduty_landing_present

replication_deny_matches if {
	some s in statements
	s.Sid == "DenyReplicationOutsideLandings"
	s.Effect == "Deny"
	s.Principal == "*"
	not s.NotPrincipal
	not s.NotAction
	not s.Resource
	not s.Condition
	as_set(s.Action) == {"s3:ReplicateDelete", "s3:ReplicateObject", "s3:ReplicateTags"}
	as_set(s.NotResource) == expected_replication_notresources
}

deny contains msg if {
	bucket_policy
	bucket_arn
	some_landing_present
	not replication_deny_matches
	msg := sprintf("[PLAN-AUDIT-06] %s の Deny DenyReplicationOutsideLandings が、Principal \"*\" で s3:ReplicateDelete・s3:ReplicateObject・s3:ReplicateTags を、受けの Bucket が Config と GuardDuty に許すアカウントの prefix %v の外で拒んでいません", [address("bucket_policy"), expected_replication_notresources])
}

replication_rules := object.get(after("replication_configuration"), "rule", [])

# u は、そのルールと同じ位置の after_unknown（未確定の印）。
replication_rule_matches(r, prefix, u) if {
	r.status == "Enabled"
	[f.prefix | some f in r.filter] == [prefix]
	[m.status | some m in r.delete_marker_replication] == ["Disabled"]
	[k.status | some c in r.source_selection_criteria; some k in c.sse_kms_encrypted_objects] == ["Enabled"]
	count(r.destination) == 1
	some d in r.destination
	d.bucket == bucket_arn
	count(object.get(d, "replication_time", [])) == 0
	[m.status | some m in d.metrics] == ["Enabled"]
	count(d.encryption_configuration) == 1
	replica_key_ok(d.encryption_configuration[0], u)
}

# replica の鍵は、宣言の Key Policy が付く証跡の鍵（audit-evidence/ADR-0106 決定3）。鍵を作る plan では、鍵の ID と
# replica の鍵の ARN のどちらも決まらないので、両方が決まらないときだけ照らさない。
replica_key_ok(e, _) if e.replica_kms_key_id == vault_key_arn

replica_key_ok(e, u) if {
	not is_string(object.get(e, "replica_kms_key_id", null))
	key_id_unknown_on_create
	object.get(object.get(object.get(u, "destination", [{}])[0], "encryption_configuration", [{}])[0], "replica_kms_key_id", false) == true
}

# 宣言の Key Policy を作る変更で、その key_id が after_unknown で未確定と示される。
key_id_unknown_on_create if {
	some c in lib.changes
	c.rc.address == address("key_policy")
	"create" in c.rc.change.actions
	object.get(object.get(c.rc.change, "after_unknown", {}), "key_id", false) == true
}

# 照らす複製の設定の、照らす Bucket Policy と同じ plan のファイルの変更（address はファイルの中で1つ）の、i 番目の
# ルールの after_unknown。無ければ空の object で、鍵の照合を省かない。
rule_unknown(key, i) := u if {
	some c in lib.changes
	c.rc.address == address(key)
	c.path == policy_path
	c.rc.change.after == after(key)
	unknown := object.get(object.get(c.rc.change, "after_unknown", {}), "rule", [])
	is_array(unknown)
	count(unknown) > i
	u := unknown[i]
} else := {}

deny contains msg if {
	after("replication_configuration")
	bucket_arn
	not one_rule(replication_rules, "AWSLogs/")
	msg := sprintf("[PLAN-AUDIT-06] %s が、AWSLogs/ の SSE-KMS の object を保管庫 %s へ運び、delete marker を運ばず、metrics を有効にして RTC を使わない1つのルールではありません", [address("replication_configuration"), bucket_arn])
}

one_rule(rules, prefix) if {
	count(rules) == 1
	some i, r in rules
	replication_rule_matches(r, prefix, rule_unknown("replication_configuration", i))
}

replication_deny_all if {
	some s in statements
	s.Sid == "DenyReplicationOutsideLandings"
	s.Effect == "Deny"
	s.Principal == "*"
	not s.NotPrincipal
	not s.NotAction
	not s.NotResource
	not s.Condition
	as_set(s.Action) == {"s3:ReplicateDelete", "s3:ReplicateObject", "s3:ReplicateTags"}
	as_set(s.Resource) == {objects}
}

deny contains msg if {
	bucket_policy
	bucket_arn
	not some_landing_present
	not replication_deny_all
	msg := sprintf("[PLAN-AUDIT-06] %s の Deny DenyReplicationOutsideLandings が、受けの Bucket が無いのに、Principal \"*\" で s3:ReplicateDelete・s3:ReplicateObject・s3:ReplicateTags をすべての object について拒んでいません", [address("bucket_policy")])
}
