# ADR-0301 決定8（Allow の Action の "*" と "<service>:*" の禁止）を、同じ効果を持つ NotAction の Allow へ広げる。
# あわせて決定9（Allow の Resource "*" を resource-level 権限を持たない Action に限る）と決定12（KMS の暗号操作を
# IAM で与えない）を見る。
# Security の道具はこのリポジトリの書き方の文書を検査しないので、Policy が持つ（ADR-0402 決定4）。
package plan.iam_action_wildcard

import data.plan.deployment_identity_service_registry as srg
import data.plan.lib

deny contains msg if {
	count(lib.documents) == 0
	msg := "[PLAN-IAM-00] policy の文書が0件です。data.policy_plan.documents の表と入力を確かめてください"
}

deny contains msg if {
	some r in lib.readable
	some s in lib.statements(r.body)
	s.Effect == "Allow"
	some a in lib.lower_all(s.Action)
	wildcard(a)
	msg := sprintf("[PLAN-IAM-01] %s: %s の %s が Action %q を許可しています", [r.document.path, r.document.address, r.document.attr, a])
}

deny contains msg if {
	some r in lib.readable
	some s in lib.statements(r.body)
	s.Effect == "Allow"
	s.NotAction
	msg := sprintf("[PLAN-IAM-02] %s: %s の %s が NotAction で許可しています", [r.document.path, r.document.address, r.document.attr])
}

# resource-based policy（Bucket Policy、Key Policy）の "*" はその resource 自身を指すので見ない（ADR-0301 決定9）。
identity_policy_types := {"aws_iam_role_policy", "aws_iam_user_policy", "aws_iam_group_policy", "aws_iam_policy"}

resource_wildcard_actions := {lower(a) | some a in object.get(data.policy_plan, "resource_wildcard_actions", [])}

deny contains msg if {
	some r in lib.readable
	r.document.type in identity_policy_types
	some s in lib.statements(r.body)
	s.Effect == "Allow"
	"*" in lib.as_array(object.get(s, "Resource", []))
	some a in lib.lower_all(s.Action)
	not a in resource_wildcard_actions
	msg := sprintf("[PLAN-IAM-03] %s: %s の %s が Resource \"*\" で %s を許可しています。resource-level 権限を持たない Action は data.policy_plan.resource_wildcard_actions に宣言してください", [r.document.path, r.document.address, r.document.attr, a])
}

# NotResource の Allow は、除いた resource の外のすべてを許すので、Resource "*" と同じく扱う。
deny contains msg if {
	some r in lib.readable
	r.document.type in identity_policy_types
	some s in lib.statements(r.body)
	s.Effect == "Allow"
	s.NotResource
	msg := sprintf("[PLAN-IAM-05] %s: %s の %s が NotResource で許可しています", [r.document.path, r.document.address, r.document.attr])
}

# 宣言のうち、結合した入力のどの Resource "*" の Allow にも現れないものは、黙って許可を残すので落とす。
wildcard_resource_actions_in_use contains a if {
	some r in lib.readable
	r.document.type in identity_policy_types
	some s in lib.statements(r.body)
	s.Effect == "Allow"
	"*" in lib.as_array(object.get(s, "Resource", []))
	some a in lib.lower_all(s.Action)
}

deny contains msg if {
	some a in resource_wildcard_actions
	not a in wildcard_resource_actions_in_use
	msg := sprintf("[PLAN-IAM-06] data.policy_plan.resource_wildcard_actions の %s は、入力のどの Resource \"*\" の Allow にも使われていません。使わなくなったなら宣言から外してください", [a])
}

# 部分 wildcard（kms:Gen*）も、IAM の照合と同じく暗号操作に当たれば落とす。区切りを持たない照合にするため null を渡す（ADR-0301 決定12）。
deny contains msg if {
	some r in lib.readable
	r.document.type in identity_policy_types
	some s in lib.statements(r.body)
	s.Effect == "Allow"
	some a in lib.lower_all(s.Action)
	some c in lib.crypto_actions
	glob.match(a, null, c)
	not boundary_via_service(r, s)
	not service_boundary_via_s3(r, s)
	not service_boundary_via_ecr(r, s)
	not service_boundary_via_ecr_transfer(r, s)
	not cross_account_key_reader(r, s)
	not ops_ledger_key_user(r, s)
	msg := sprintf("[PLAN-IAM-04] %s: %s の %s が KMS の暗号操作 %s を IAM で許可しています。鍵の Key Policy で principal を名指してください", [r.document.path, r.document.address, r.document.attr, c])
}

# 宣言した permissions boundary の文書で、SNS か CloudWatch Logs か S3 を経た暗号操作だけを上限に置く文は外す。boundary は上限を
# 置くだけで権限を与えず、暗号操作は Key Policy が名指す主体に限られる（deployment-identity/ADR-0201 決定16）。条件
# StringEquals の kms:ViaService はすべて同じ1つのサービスの <service>.<region>.amazonaws.com、Action はそのサービスの組だけ、
# Resource は鍵の ARN だけ。SNS の組は SNS Developer Guide の例、logs の組は CloudWatch Logs User Guide の例、s3 の組は
# Amazon S3 User Guide「Troubleshooting replication」の複製の role の組（audit-evidence/ADR-0201 決定1）を列挙したもの。
# instance ごとの boundary は、宣言の address を instance の接頭辞へ付け替えて読む（lib/instances.rego）。
boundary_addresses := {lib.rebase(a, i) | some _, a in object.get(object.get(object.get(data.policy_plan, "deployment_identity", {}), "workload", {}), "boundaries", {}); some i in lib.instances}

# サービス基盤のリポジトリの CI の役割ごとの boundary（deployment_identity.service_boundary_policies。deployment-identity/ADR-0003
# 決定5）。Key Policy が role の ARN を名指す復号も boundary に掛かるので、S3 を経た暗号操作の上限だけを外す。宣言は役割の key を
# 持つ3つの boundary の address に限り、文は S3 の1つの kms:ViaService と、object の暗号化コンテキストの StringLike を必ず持つ。
service_boundary_addresses := {lib.rebase(a, i) |
	some a in object.get(object.get(data.policy_plan, "deployment_identity", {}), "service_boundary_policies", [])
	is_string(a)
	regex.match(`^module\.deployment_identity\.module\.github_oidc\.aws_iam_policy\.service_boundary\["(plan|backend|resource|unlock)"\]$`, a)
	some i in lib.instances
}

service_boundary_via_s3(r, s) if {
	r.document.type == "aws_iam_policy"
	r.document.address in service_boundary_addresses
	not endswith(r.document.address, `service_boundary["resource"]`)
	object.keys(s) == {"Effect", "Action", "Resource", "Condition"}
	object.keys(s.Condition) == {"StringEquals", "StringLike"}
	object.keys(s.Condition.StringEquals) == {"kms:ViaService"}
	is_string(s.Condition.StringEquals["kms:ViaService"])
	regex.match(`^s3\.[a-z0-9-]+\.amazonaws\.com$`, s.Condition.StringEquals["kms:ViaService"])
	object.keys(s.Condition.StringLike) == {"kms:EncryptionContext:aws:s3:arn"}
	contexts := lib.as_array(s.Condition.StringLike["kms:EncryptionContext:aws:s3:arn"])
	count(contexts) > 0
	every c in contexts {
		is_string(c)
		regex.match(`^arn:aws[a-z-]*:s3:::[a-z0-9][a-z0-9.-]+/.+$`, c)
	}
	every a in lib.lower_all(s.Action) {
		a in {"kms:decrypt", "kms:generatedatakey"}
	}
	is_string(s.Resource)
	regex.match(`^arn:aws[a-z-]*:kms:[a-z0-9-]+:[0-9]{12}:key/`, s.Resource)
}

via_service_actions := {
	"sns": {"kms:decrypt", "kms:generatedatakey"},
	"logs": {
		"kms:decrypt", "kms:describekey", "kms:encrypt", "kms:generatedatakey", "kms:generatedatakeypair",
		"kms:generatedatakeypairwithoutplaintext", "kms:generatedatakeywithoutplaintext", "kms:reencryptfrom", "kms:reencryptto",
	},
	"s3": {"kms:decrypt", "kms:encrypt", "kms:generatedatakey"},
}

boundary_via_service(r, s) if {
	r.document.type == "aws_iam_policy"
	r.document.address in boundary_addresses
	values := lib.as_array(object.get(object.get(object.get(s, "Condition", {}), "StringEquals", {}), "kms:ViaService", []))
	count(values) > 0
	some service, allowed in via_service_actions
	every v in values {
		regex.match(sprintf(`^%s\.[a-z0-9-]+\.amazonaws\.com$`, [service]), v)
	}
	every a in lib.lower_all(s.Action) {
		a in allowed
	}
	resources := lib.as_array(object.get(s, "Resource", []))
	count(resources) > 0
	every x in resources {
		regex.match(`^arn:aws[a-z-]*:kms:[a-z0-9-]+:[0-9]{12}:key/`, x)
	}
}

# 別のアカウントの鍵の Key Policy に名指された role の、名指しの写しの文は外す（ADR-0301 決定12 の但し書き）。KMS は別のアカウントの
# 主体に、Key Policy と IAM policy の両方の許可を求める。宣言（cross_account_key_readers）の address と Sid に一致し、Action は
# kms:Decrypt だけ、Resource は wildcard の無い鍵の ARN 1つ、Condition は StringEquals の kms:ViaService（s3 の1つ）と、StringLike の
# kms:EncryptionContext:aws:s3:arn（末尾の * のほかに wildcard の無い S3 の object の ARN 1つ）だけ、Not* 無し。
cross_account_key_readers := {[d.address, d.sid] |
	v := object.get(data.policy_plan, "cross_account_key_readers", [])
	is_array(v)
	some d in v
	well_formed_key_reader(d)
	is_string(d.address)
	is_string(d.sid)
}

cross_account_key_reader(r, s) if {
	r.document.type == "aws_iam_role_policy"
	[r.document.address, object.get(s, "Sid", "")] in cross_account_key_readers
	object.keys(s) == {"Sid", "Effect", "Action", "Resource", "Condition"}
	{a | some a in lib.lower_all(s.Action)} == {"kms:decrypt"}
	is_string(s.Resource)
	regex.match(`^arn:aws[a-z-]*:kms:[a-z0-9-]+:[0-9]{12}:key/[0-9a-f-]+$`, s.Resource)
	object.keys(s.Condition) == {"StringEquals", "StringLike"}
	object.keys(s.Condition.StringEquals) == {"kms:ViaService"}
	is_string(s.Condition.StringEquals["kms:ViaService"])
	regex.match(`^s3\.[a-z0-9-]+\.amazonaws\.com$`, s.Condition.StringEquals["kms:ViaService"])
	object.keys(s.Condition.StringLike) == {"kms:EncryptionContext:aws:s3:arn"}
	is_string(s.Condition.StringLike["kms:EncryptionContext:aws:s3:arn"])
	regex.match(`^arn:aws[a-z-]*:s3:::[a-z0-9][a-z0-9.-]*[a-z0-9]/[^*?$\{\}]+/\*$`, s.Condition.StringLike["kms:EncryptionContext:aws:s3:arn"])
}

# log-archive の記録鍵の Key Policy が名指す role への同じ鍵の許可を、ADR-0301 決定12の但し書きに従い `PLAN-IAM-04`
# の対象外とする。
ops_ledger_key_users contains [lib.rebase(d.address, i), d.sid, {a | some a in d.actions}, d.context] if {
	v := object.get(data.policy_plan, "ops_ledger_key_users", [])
	is_array(v)
	some d in v
	well_formed_key_user(d)
	some i in lib.instances
}

ops_ledger_env := e if {
	e := object.get(object.get(object.get(data.policy_plan, "deployment_identity", {}), "ops_roles", {}), "ledger_env", null)
	is_string(e)
	regex.match(`^[a-z0-9]+(-[a-z0-9]+)*$`, e)
}

ops_ledger_key_user(r, s) if {
	r.document.type == "aws_iam_role_policy"
	some u in ops_ledger_key_users
	r.document.address == u[0]
	object.get(s, "Sid", "") == u[1]
	object.keys(s) == {"Sid", "Effect", "Action", "Resource", "Condition"}
	{a | some a in lib.lower_all(s.Action)} == u[2]
	is_string(s.Resource)
	key := regex.find_all_string_submatch_n(`^arn:(aws[a-z-]*):kms:([a-z0-9-]+):([0-9]{12}):key/[0-9a-f-]+$`, s.Resource, 1)[0]
	role := object.get(object.get(r.document.change, "after", {}), "role", null)
	is_string(role)
	name := regex.find_all_string_submatch_n(`^([a-z0-9]+)-([a-z0-9]+(?:-[a-z0-9]+)*)-ci-ops-(?:plan|apply|verify)$`, role, 1)[0]
	bucket := sprintf("arn:%s:s3:::%s-%s-ops-ledger-%s-%s-an", [key[1], name[1], ops_ledger_env, key[3], key[2]])
	s.Condition == {
		"StringEquals": {"kms:ViaService": sprintf("s3.%s.amazonaws.com", [key[2]])},
		"StringLike": {"kms:EncryptionContext:aws:s3:arn": sprintf("%s/%s/%s", [bucket, name[2], u[3]])},
	}
}

deny contains msg if {
	v := object.get(data.policy_plan, "ops_ledger_key_users", [])
	not is_array(v)
	msg := "[PLAN-IAM-04] data.policy_plan.ops_ledger_key_users が配列ではありません"
}

deny contains msg if {
	v := object.get(data.policy_plan, "ops_ledger_key_users", [])
	is_array(v)
	some i, d in v
	not well_formed_key_user(d)
	msg := sprintf("[PLAN-IAM-04] data.policy_plan.ops_ledger_key_users[%d] が、空でない文字列の address と sid と、KMS の暗号操作の小文字の重複の無い空でない配列の actions と、`*` で始まる context だけを持つ object ではありません", [i])
}

deny contains msg if {
	v := object.get(data.policy_plan, "ops_ledger_key_users", [])
	is_array(v)
	count({[d.address, d.sid] | some d in v; well_formed_key_user(d)}) != count(v)
	msg := "[PLAN-IAM-04] data.policy_plan.ops_ledger_key_users に同じ address と sid の組が重なっています"
}

well_formed_key_user(d) if {
	is_object(d)
	object.keys(d) == {"address", "sid", "actions", "context"}
	is_string(d.context)
	regex.match(`^\*(/[a-z0-9._-]+)*$`, d.context)
	is_string(d.address)
	d.address != ""
	is_string(d.sid)
	d.sid != ""
	is_array(d.actions)
	count(d.actions) > 0
	count({a | some a in d.actions}) == count(d.actions)
	every a in d.actions {
		is_string(a)
		a in lib.crypto_actions
	}
}

# 形の崩れた宣言は、どの文も外さずに黙るので落とす。宣言した文が入力に在ることは、宣言を持つ usecase の規則（PLAN-SECTOOL-16）が見る。
deny contains msg if {
	v := object.get(data.policy_plan, "cross_account_key_readers", [])
	not is_array(v)
	msg := "[PLAN-IAM-04] data.policy_plan.cross_account_key_readers が配列ではありません"
}

deny contains msg if {
	v := object.get(data.policy_plan, "cross_account_key_readers", [])
	is_array(v)
	count({x | some x in v}) != count(v)
	msg := "[PLAN-IAM-04] data.policy_plan.cross_account_key_readers に同じ組が重なっています"
}

deny contains msg if {
	v := object.get(data.policy_plan, "cross_account_key_readers", [])
	is_array(v)
	some i, d in v
	not well_formed_key_reader(d)
	msg := sprintf("[PLAN-IAM-04] data.policy_plan.cross_account_key_readers[%d] が、空でない文字列の address と sid だけを持つ object ではありません", [i])
}

well_formed_key_reader(d) if {
	is_object(d)
	object.keys(d) == {"address", "sid"}
	is_string(d.address)
	d.address != ""
	is_string(d.sid)
	d.sid != ""
}

# IAM の照合では * は任意の列、? は任意の1文字である。名前の部分が * と ? だけで * を含めば、
# "*" / "<service>:*" と同じ範囲になる（"**"、"s3:**"、"iam:?*"）。
wildcard(a) if regex.match(`^[*?]*\*[*?]*$`, a)

wildcard(a) if regex.match(`^[^:]*:[*?]*\*[*?]*$`, a)

# 鍵を引き継いだ env の資源の role の boundary の、引き継いだ鍵の ECR 経由の grant の作成の上限（deployment-identity/ADR-0003 決定4）。
# 引継ぎの1組（plan.deployment_identity_service_registry の transfer_pairs）の鍵の完全な ARN ちょうどに、同じ region の ECR の
# kms:ViaService と kms:GrantIsForAWSResource の true だけを条件にする文。引き継いだ鍵は所有の tag を持たない。
service_boundary_via_ecr_transfer(r, s) if {
	r.document.type == "aws_iam_policy"
	r.document.address in service_boundary_addresses
	endswith(r.document.address, `service_boundary["resource"]`)
	pair := srg.pair_of(r)
	object.keys(s) == {"Effect", "Action", "Resource", "Condition"}
	lib.lower_all(s.Action) == ["kms:creategrant"]
	s.Resource == pair.key
	s.Condition == {"StringEquals": {"kms:ViaService": sprintf("ecr.%s.amazonaws.com", [pair.region])}, "Bool": {"kms:GrantIsForAWSResource": "true"}}
}

# 資源の role の boundary の、共有鍵の ECR 経由の grant の作成の上限（deployment-identity/ADR-0003 決定4）。Action は kms:CreateGrant だけ、
# Resource は鍵の ARN 1つ、Condition は鍵と同じ region の ECR の1つの kms:ViaService と、所有の tag の対1つと、
# kms:GrantIsForAWSResource の true だけ。
service_boundary_via_ecr(r, s) if {
	r.document.type == "aws_iam_policy"
	r.document.address in service_boundary_addresses
	endswith(r.document.address, `service_boundary["resource"]`)
	object.keys(s) == {"Effect", "Action", "Resource", "Condition"}
	lib.lower_all(s.Action) == ["kms:creategrant"]
	is_string(s.Resource)
	m := regex.find_all_string_submatch_n(`^arn:aws[a-z-]*:kms:([a-z0-9-]+):[0-9]{12}:key/`, s.Resource, 1)
	count(m) == 1
	object.keys(s.Condition) == {"StringEquals", "Bool"}
	count(object.keys(s.Condition.StringEquals)) == 2
	s.Condition.StringEquals["kms:ViaService"] == sprintf("ecr.%s.amazonaws.com", [m[0][1]])
	some k, v in s.Condition.StringEquals
	regex.match(`^aws:ResourceTag/[A-Za-z0-9_.-]+:registry-owner$`, k)
	is_string(v)
	v != ""
	s.Condition.Bool == {"kms:GrantIsForAWSResource": "true"}
}
