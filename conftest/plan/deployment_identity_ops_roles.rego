# deployment-identity の ops-migrate の3つの role（deployment-identity/ADR-0201 決定27、repository-wide/ADR-0606
# 決定12・17）。検査の一覧は `conftest/plan/README.md` の `plan.deployment_identity_ops_roles` を参照。
package plan.deployment_identity_ops_roles

import data.plan.lib

di := object.get(data.policy_plan, "deployment_identity", {})

default decl := null

decl := object.get(di, "ops_roles", null)

role_keys := {"ops_plan", "ops_apply", "ops_verify"}

well_formed_decl if {
	is_object(decl)
	object.keys(decl) == {"ledger_env", "roles"}
	is_string(decl.ledger_env)
	regex.match(`^[a-z0-9]+(-[a-z0-9]+)*$`, decl.ledger_env)
	is_object(decl.roles)
	object.keys(decl.roles) == role_keys
	every _, r in decl.roles {
		well_formed_role(r)
	}
}

well_formed_role(r) if {
	is_object(r)
	object.keys(r) == {"role", "policy", "actions"}
	is_string(r.role)
	startswith(r.role, lib.di_module)
	is_string(r.policy)
	startswith(r.policy, lib.di_module)
	is_array(r.actions)
	count(r.actions) > 0
	count({a | some a in r.actions}) == count(r.actions)
	every a in r.actions {
		is_string(a)
		a == lower(a)
	}
}

deny contains "[PLAN-OPS-00] 宣言 data.policy_plan.deployment_identity.ops_roles が、ledger_env と、ops_plan・ops_apply・ops_verify の role・policy（deployment_identity.module の下の address）・小文字の重複の無い actions を持つ object ではありません" if {
	not well_formed_decl
}

after(address) := c.rc.change.after if {
	some c in lib.changes
	c.rc.address == address
}

documents(k) := [r |
	some r in lib.readable
	r.document.type == "aws_iam_role_policy"
	r.document.attr == "policy"
	r.document.address == decl.roles[k].policy
]

deny contains msg if {
	well_formed_decl
	some k, r in decl.roles
	not after(r.role)
	msg := sprintf("[PLAN-OPS-00] ops-migrate の role %s が入力にありません", [r.role])
}

deny contains msg if {
	well_formed_decl
	some k, r in decl.roles
	count(documents(k)) != 1
	msg := sprintf("[PLAN-OPS-00] ops-migrate の role の inline policy %s を、入力でちょうど1つ読めません（%d 件）", [r.policy, count(documents(k))])
}

# inline policy の付与先は、宣言の同じ key の role。文書が正しくても、別の役割の role に付けば権限が入れ替わる。
deny contains msg if {
	well_formed_decl
	some k, r in decl.roles
	some d in documents(k)
	name := after(r.role).name
	object.get(object.get(d.document.change, "after", {}), "role", null) != name
	msg := sprintf("[PLAN-OPS-00] ops-migrate の role の inline policy %s の付与先が role %s ではありません", [r.policy, name])
}

env_of(k) := m[1] if {
	name := after(decl.roles[k].role).name
	is_string(name)
	m := regex.find_all_string_submatch_n(`^[a-z0-9]+-([a-z0-9]+(?:-[a-z0-9]+)*)-ci-ops-(?:plan|apply|verify)$`, name, 1)[0]
}

deny contains msg if {
	well_formed_decl
	some k, r in decl.roles
	after(r.role)
	not env_of(k)
	msg := sprintf("[PLAN-OPS-00] ops-migrate の role %s の名前から env を読めません（<project>-<env>-ci-ops-<plan|apply|verify> を期待）", [r.role])
}

statements(k) := [s |
	some d in documents(k)
	some s in lib.statements(d.body)
]

allows(k) := [s |
	some s in statements(k)
	s.Effect == "Allow"
]

actions(s) := {a | some a in lib.lower_all(object.get(s, "Action", []))}

allowed_actions(k) := {a |
	some s in allows(k)
	some a in actions(s)
}

deny contains msg if {
	well_formed_decl
	some k, r in decl.roles
	some a in allowed_actions(k)
	not a in {x | some x in r.actions}
	msg := sprintf("[PLAN-OPS-01] %s: ops-migrate の role の Allow に、宣言の Action の集合 %v の外の %s があります", [r.policy, sort(r.actions), a])
}

deny contains msg if {
	well_formed_decl
	some k, r in decl.roles
	some s in statements(k)
	some key in ["NotAction", "NotResource", "NotPrincipal"]
	key in object.keys(s)
	msg := sprintf("[PLAN-OPS-01] %s: ops-migrate の role の文が %s を持ちます", [r.policy, key])
}

# 宣言の `actions` を広げても plan と照合の権限の上限が広がらないよう、ここで独立に制限する（repository-wide/ADR-0606
# 決定12・17）。
read_only_ledger_actions := {
	"ops_plan": {"s3:putobject", "kms:generatedatakey"},
	"ops_verify": {"kms:decrypt"},
}

read_action(a) if {
	parts := split(a, ":")
	count(parts) == 2
	some verb in ["get", "describe", "list", "lookup"]
	startswith(parts[1], verb)
}

deny contains msg if {
	well_formed_decl
	some k, ledger in read_only_ledger_actions
	some a in allowed_actions(k)
	not read_action(a)
	not a in ledger
	msg := sprintf("[PLAN-OPS-07] %s: 書き換えない ops-migrate の role の Allow に、読み取りでも記録の操作 %v でもない %s があります", [decl.roles[k].policy, sort(ledger), a])
}

ledger_bucket_pattern := `^arn:aws[a-z-]*:s3:::[a-z0-9]+-log-archive-ops-ledger-[0-9]{12}-[a-z0-9-]+-an$`

s3_allows(k) := [s |
	some s in allows(k)
	some a in actions(s)
	startswith(a, "s3:")
]

object_action(a) if a in {"s3:putobject", "s3:getobjectversion"}

bucket_of(res) := b if {
	is_string(res)
	b := split(res, "/")[0]
	regex.match(ledger_bucket_pattern, b)
}

within_env(res, env) if {
	b := bucket_of(res)
	startswith(res, sprintf("%s/%s/", [b, env]))
}

s3_ok(s, env) if {
	every a in actions(s) {
		object_action(a)
	}

	# 空の Resource で every が成り立つのを、正しい Resource と読まない。
	count(lib.as_array(object.get(s, "Resource", []))) > 0
	every res in lib.as_array(object.get(s, "Resource", [])) {
		within_env(res, env)
	}
	not "Condition" in object.keys(s)
}

s3_ok(s, env) if {
	actions(s) == {"s3:listbucketversions"}
	res := object.get(s, "Resource", null)
	is_string(res)
	regex.match(ledger_bucket_pattern, res)
	object.get(s, "Condition", null) == {"StringLike": {"s3:prefix": sprintf("%s/*", [env])}}
}

deny contains msg if {
	well_formed_decl
	some k, r in decl.roles
	env := env_of(k)
	some s in s3_allows(k)
	not s3_ok(s, env)
	msg := sprintf("[PLAN-OPS-02] %s: ops-migrate の role の S3 の Allow %s が、記録の Bucket の env %s の接頭辞の下の object か、s3:prefix を %s/* に限った Bucket の s3:ListBucketVersions ではありません", [r.policy, object.get(s, "Sid", ""), env, env])
}

# plan の role の書き込みは、自分の session の manifest に限る。aws:userid は `<role の ID>:<session の名前>` で、session の名前は
# 実行 ID（repository-wide/ADR-0606 決定12・16、deployment-identity/ADR-0201 決定27）。
own_manifest(res, env) if {
	b := bucket_of(res)
	res == sprintf("%s/%s/${aws:userid}/manifest.json", [b, env])
}

deny contains msg if {
	well_formed_decl
	env := env_of("ops_plan")
	some s in s3_allows("ops_plan")
	"s3:putobject" in actions(s)
	some res in lib.as_array(object.get(s, "Resource", []))
	not own_manifest(res, env)
	msg := sprintf("[PLAN-OPS-02] %s: ops-migrate の plan の role の書き込み %s の Resource %v が、記録の Bucket の %s/${aws:userid}/manifest.json ではありません", [decl.roles.ops_plan.policy, object.get(s, "Sid", ""), res, env])
}

ledger_buckets contains b if {
	well_formed_decl
	some k, _ in decl.roles
	some s in s3_allows(k)
	some res in lib.as_array(object.get(s, "Resource", []))
	b := bucket_of(res)
}

deny contains msg if {
	count(ledger_buckets) > 1
	msg := sprintf("[PLAN-OPS-02] ops-migrate の3つの role の記録の Bucket が1つに揃いません: %v", [sort(ledger_buckets)])
}

# 03: 記録を置く env の role は、記録の鍵の Key Policy が名指すので、IAM の暗号操作の文を持たない（repository-wide/ADR-0301 決定12）。
deny contains msg if {
	well_formed_decl
	some k, r in decl.roles
	env_of(k) == decl.ledger_env
	some a in allowed_actions(k)
	a in lib.crypto_actions
	msg := sprintf("[PLAN-OPS-03] %s: 記録を置く env %s の ops-migrate の role が、IAM で暗号操作 %s を許しています", [r.policy, decl.ledger_env, a])
}

# 04: cloudtrail:LookupEvents は resource-level 権限を持たないので、Action をそれだけにした Resource "*" の文に置く。
deny contains msg if {
	well_formed_decl
	some k, r in decl.roles
	some s in allows(k)
	"cloudtrail:lookupevents" in actions(s)
	not lookup_only(s)
	msg := sprintf("[PLAN-OPS-04] %s: cloudtrail:LookupEvents の Allow %s が、Action をそれだけにした Resource \"*\" の条件の無い文ではありません", [r.policy, object.get(s, "Sid", "")])
}

lookup_only(s) if {
	actions(s) == {"cloudtrail:lookupevents"}
	object.get(s, "Resource", null) in {"*", ["*"]}
	not "Condition" in object.keys(s)
}

region_denies(k) := [s |
	some s in statements(k)
	s.Effect == "Deny"
	object.get(s, "Resource", null) in {"*", ["*"]}
	object.keys(object.get(s, "Condition", {})) == {"StringNotEquals"}
	object.keys(s.Condition.StringNotEquals) == {"aws:RequestedRegion"}
	count(lib.as_array(s.Condition.StringNotEquals["aws:RequestedRegion"])) > 0
]

covered(k, a) if {
	some s in region_denies(k)
	a in actions(s)
}

deny contains msg if {
	well_formed_decl
	some k, r in decl.roles
	count(documents(k)) == 1
	some a in allowed_actions(k)
	not covered(k, a)
	msg := sprintf("[PLAN-OPS-05] %s: ops-migrate の role の Allow の %s を、aws:RequestedRegion が集合の外のとき拒む Deny がありません", [r.policy, a])
}

# 空の排他設定で、帯域外で付いた managed policy を剥がす（deployment-identity/ADR-0201 決定21）。
exclusives(k) := [x |
	some c in lib.changes
	c.rc.type == "aws_iam_role_policy_attachments_exclusive"
	x := object.get(c.rc.change, "after", null)
	is_object(x)
	object.get(x, "role_name", null) == after(decl.roles[k].role).name
]

deny contains msg if {
	well_formed_decl
	some k, r in decl.roles
	after(r.role)
	count(exclusives(k)) != 1
	msg := sprintf("[PLAN-OPS-06] ops-migrate の role %s を名指す aws_iam_role_policy_attachments_exclusive が、ちょうど1つではありません（%d 件）", [r.role, count(exclusives(k))])
}

deny contains msg if {
	well_formed_decl
	some k, r in decl.roles
	some x in exclusives(k)
	object.get(x, "policy_arns", null) != []
	msg := sprintf("[PLAN-OPS-06] ops-migrate の role %s の aws_iam_role_policy_attachments_exclusive の policy_arns が空ではありません", [r.role])
}

deny contains msg if {
	well_formed_decl
	some k, _ in decl.roles
	some c in lib.changes
	c.rc.type == "aws_iam_role_policy_attachment"
	role := object.get(object.get(c.rc.change, "after", {}), "role", null)
	role == after(decl.roles[k].role).name
	msg := sprintf("[PLAN-OPS-06] %s: ops-migrate の role %s に managed policy を付けています", [c.rc.address, role])
}

# 08: 移行の Topic の削除は、Action をそれだけにし、自分の env の名前の Topic の完全な ARN を並べた条件の無い文に置く
# （deployment-identity/ADR-0201 決定27 の書き込みの操作）。ops-plan と ops-verify は PLAN-OPS-07 が止める。
topic_prefix(k) := trim_suffix(after(decl.roles[k].role).name, "-ci-ops-apply")

# 削除できる Topic の partition・region・アカウントは、同じ role の前提の読み取り（ReadTargetTopics）の Topic と同じ段に限る。
read_topic_scopes(k) := {m[1] |
	some s in allows(k)
	object.get(s, "Sid", "") == "ReadTargetTopics"
	some res in lib.as_array(object.get(s, "Resource", []))
	is_string(res)
	m := regex.find_all_string_submatch_n(`^(arn:aws[a-z-]*:sns:[a-z0-9-]+:[0-9]{12}):[A-Za-z0-9_-]+-\*$`, res, 1)[0]
}

# 削除は provider の region に限る（決定27）。記録の Bucket の名前の region は、role と同じ provider の region から組まれる。
provider_regions contains m[1] if {
	some b in ledger_buckets
	m := regex.find_all_string_submatch_n(`-ops-ledger-[0-9]{12}-([a-z0-9-]+)-an$`, b, 1)[0]
}

migration_topic(res, k) if {
	is_string(res)
	m := regex.find_all_string_submatch_n(`^(arn:aws[a-z-]*:sns:[a-z0-9-]+:[0-9]{12}):([A-Za-z0-9_-]+)$`, res, 1)[0]
	m[1] in read_topic_scopes(k)
	count({split(x, ":")[4] | some x in read_topic_scopes(k)}) == 1
	provider_regions == {split(m[1], ":")[3]}
	prefix := sprintf("%s-", [topic_prefix(k)])
	startswith(m[2], prefix)
	count(m[2]) > count(prefix)

	# Terraform が置く ops-notification の Topic（deployment-identity/ADR-0201 決定13）と、どちら向きにも前方一致しない。
	managed := sprintf("%s-ops-notification", [topic_prefix(k)])
	not startswith(m[2], managed)
	not startswith(managed, m[2])
}

topic_delete_ok(s, k) if {
	actions(s) == {"sns:deletetopic"}
	res := object.get(s, "Resource", null)
	is_array(res)
	count(res) > 0
	every x in res {
		migration_topic(x, k)
	}
	not "Condition" in object.keys(s)
}

deny contains msg if {
	well_formed_decl
	some s in allows("ops_apply")
	"sns:deletetopic" in actions(s)
	not topic_delete_ok(s, "ops_apply")
	msg := sprintf("[PLAN-OPS-08] %s: sns:DeleteTopic の Allow %s が、Action をそれだけにし、ReadTargetTopics と同じ partition・region・ただ1つのアカウントで、region が記録の Bucket の region（provider の region）の、名前が %s- で始まり %s-ops-notification とどちら向きにも前方一致しない Topic の完全な ARN を並べた条件の無い文ではありません", [decl.roles.ops_apply.policy, object.get(s, "Sid", ""), topic_prefix("ops_apply"), topic_prefix("ops_apply")])
}
