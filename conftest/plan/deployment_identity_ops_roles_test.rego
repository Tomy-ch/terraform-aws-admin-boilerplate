package plan.deployment_identity_ops_roles_test

import data.plan.deployment_identity_ops_roles as p
import data.plan.fixture

gh := "module.deployment_identity.module.github_oidc."

bucket := "arn:aws:s3:::tabp-log-archive-ops-ledger-222222222222-ap-northeast-1-an"

key := "arn:aws:kms:ap-northeast-1:222222222222:key/1234abcd-12ab-34cd-56ef-1234567890ab"

key_condition(arn) := {
	"StringEquals": {"kms:ViaService": "s3.ap-northeast-1.amazonaws.com"},
	"StringLike": {"kms:EncryptionContext:aws:s3:arn": arn},
}

reads := [
	{"Sid": "ReadTargetKeys", "Effect": "Allow", "Action": "kms:DescribeKey", "Resource": ["arn:aws:kms:ap-northeast-1:111111111111:key/*"]},
	{"Sid": "ReadTargetTopics", "Effect": "Allow", "Action": "sns:GetTopicAttributes", "Resource": ["arn:aws:sns:ap-northeast-1:111111111111:tabp-dev-*"]},
]

list_versions(env) := {"Sid": "ListRecordVersions", "Effect": "Allow", "Action": "s3:ListBucketVersions", "Resource": bucket, "Condition": {"StringLike": {"s3:prefix": sprintf("%s/*", [env])}}}

region_deny(actions) := {"Sid": "DenyOpsOutsideRegions", "Effect": "Deny", "Action": actions, "Resource": "*", "Condition": {"StringNotEquals": {"aws:RequestedRegion": ["ap-northeast-1", "us-east-1"]}}}

plan_statements(env) := array.concat(
	[
		{"Sid": "WriteManifest", "Effect": "Allow", "Action": "s3:PutObject", "Resource": sprintf("%s/%s/${aws:userid}/manifest.json", [bucket, env])},
		{"Sid": "UseLedgerKey", "Effect": "Allow", "Action": "kms:GenerateDataKey", "Resource": key, "Condition": key_condition(sprintf("%s/%s/*/manifest.json", [bucket, env]))},
	],
	array.concat(reads, [region_deny(["kms:DescribeKey", "kms:GenerateDataKey", "s3:PutObject", "sns:GetTopicAttributes"])]),
)

apply_statements(env) := array.concat(
	[
		{"Sid": "WriteRecords", "Effect": "Allow", "Action": "s3:PutObject", "Resource": sprintf("%s/%s/*", [bucket, env])},
		{"Sid": "ReadRecords", "Effect": "Allow", "Action": "s3:GetObjectVersion", "Resource": sprintf("%s/%s/*", [bucket, env])},
		list_versions(env),
		{"Sid": "UseLedgerKey", "Effect": "Allow", "Action": ["kms:Decrypt", "kms:GenerateDataKey"], "Resource": key, "Condition": key_condition(sprintf("%s/%s/*", [bucket, env]))},
	],
	array.concat(reads, [region_deny(["kms:Decrypt", "kms:DescribeKey", "kms:GenerateDataKey", "s3:GetObjectVersion", "s3:ListBucketVersions", "s3:PutObject", "sns:GetTopicAttributes"])]),
)

verify_statements(env) := [
	{"Sid": "ReadRecords", "Effect": "Allow", "Action": "s3:GetObjectVersion", "Resource": sprintf("%s/%s/*", [bucket, env])},
	list_versions(env),
	{"Sid": "DecryptLedger", "Effect": "Allow", "Action": "kms:Decrypt", "Resource": key, "Condition": key_condition(sprintf("%s/%s/*", [bucket, env]))},
	{"Sid": "LookupTrailEvents", "Effect": "Allow", "Action": "cloudtrail:LookupEvents", "Resource": "*"},
	region_deny(["cloudtrail:LookupEvents", "kms:Decrypt", "s3:GetObjectVersion", "s3:ListBucketVersions"]),
]

role(k, env) := {
	"address": sprintf("%saws_iam_role.this[\"%s\"]", [gh, k]),
	"type": "aws_iam_role",
	"change": {"actions": ["create"], "after": {"name": sprintf("tabp-%s-ci-%s", [env, replace(k, "_", "-")])}, "after_unknown": {}},
}

policy(k, statements) := policy_in(k, "dev", statements)

policy_in(k, env, statements) := json.patch(
	fixture.doc("aws_iam_role_policy", sprintf("%saws_iam_role_policy.this[\"%s\"]", [gh, k]), "policy", {"Version": "2012-10-17", "Statement": statements}),
	[{"op": "add", "path": "/change/after/role", "value": sprintf("tabp-%s-ci-%s", [env, replace(k, "_", "-")])}],
)

exclusive(k, arns) := exclusive_in(k, "dev", arns)

exclusive_in(k, env, arns) := {
	"address": sprintf("%saws_iam_role_policy_attachments_exclusive.this[\"%s\"]", [gh, k]),
	"type": "aws_iam_role_policy_attachments_exclusive",
	"change": {"actions": ["create"], "after": {"role_name": sprintf("tabp-%s-ci-%s", [env, replace(k, "_", "-")]), "policy_arns": arns}, "after_unknown": {}},
}

input_of(env, statements) := fixture.plan([rc |
	some k in ["ops_plan", "ops_apply", "ops_verify"]
	some rc in [role(k, env), policy_in(k, env, statements[k]), exclusive_in(k, env, [])]
])

dev_statements := {"ops_plan": plan_statements("dev"), "ops_apply": apply_statements("dev"), "ops_verify": verify_statements("dev")}

without_crypto(statements) := [s |
	some s in statements
	not s.Sid in {"UseLedgerKey", "DecryptLedger"}
]

log_archive_statements := {k: without_crypto(ss) | some k, ss in {"ops_plan": plan_statements("log-archive"), "ops_apply": apply_statements("log-archive"), "ops_verify": verify_statements("log-archive")}}

with_statement(k, s) := object.union(dev_statements, {k: array.concat(dev_statements[k], [s])})

replace_sid(k, sid, s) := object.union(dev_statements, {k: [x |
	some y in dev_statements[k]
	x := pick(y, sid, s)
]})

pick(y, sid, s) := s if y.Sid == sid

pick(y, sid, _) := y if y.Sid != sid

messages(env, statements) := msgs if {
	msgs := p.deny with input as input_of(env, statements)
}

test_pass_dev_with_ledger_key if {
	count(messages("dev", dev_statements)) == 0
}

test_pass_log_archive_without_key_statements if {
	count(messages("log-archive", log_archive_statements)) == 0
}

test_violation_action_outside_closed_set if {
	every pr in [
		["ops_plan", {"Sid": "X", "Effect": "Allow", "Action": "s3:GetObjectVersion", "Resource": sprintf("%s/dev/*", [bucket])}],
		["ops_apply", {"Sid": "X", "Effect": "Allow", "Action": "kms:ScheduleKeyDeletion", "Resource": "arn:aws:kms:ap-northeast-1:111111111111:key/*"}],
		["ops_apply", {"Sid": "X", "Effect": "Allow", "Action": "sns:SetTopicAttributes", "Resource": "arn:aws:sns:ap-northeast-1:111111111111:tabp-dev-x"}],
		["ops_verify", {"Sid": "X", "Effect": "Allow", "Action": "s3:PutObject", "Resource": sprintf("%s/dev/*", [bucket])}],
		["ops_verify", {"Sid": "X", "Effect": "Allow", "Action": "cloudtrail:StopLogging", "Resource": "*"}],
	] {
		fixture.has("[PLAN-OPS-01]", messages("dev", with_statement(pr[0], pr[1])))
	}
}

test_violation_not_elements if {
	every s in [
		{"Sid": "X", "Effect": "Allow", "NotAction": "iam:*", "Resource": "*"},
		{"Sid": "X", "Effect": "Allow", "Action": "sns:GetTopicAttributes", "NotResource": "x"},
		{"Sid": "X", "Effect": "Allow", "Action": "sns:GetTopicAttributes", "Resource": "arn:aws:sns:ap-northeast-1:111111111111:tabp-dev-x", "NotPrincipal": {"AWS": "x"}},
	] {
		fixture.has("[PLAN-OPS-01]", messages("dev", with_statement("ops_plan", s)))
	}
}

test_violation_s3_outside_env_prefix if {
	every pr in [
		["ops_apply", "WriteRecords", {"Sid": "WriteRecords", "Effect": "Allow", "Action": "s3:PutObject"}],
		["ops_apply", "WriteRecords", {"Sid": "WriteRecords", "Effect": "Allow", "Action": "s3:PutObject", "Resource": []}],
		["ops_apply", "WriteRecords", {"Sid": "WriteRecords", "Effect": "Allow", "Action": "s3:PutObject", "Resource": sprintf("%s/*", [bucket])}],
		["ops_apply", "WriteRecords", {"Sid": "WriteRecords", "Effect": "Allow", "Action": "s3:PutObject", "Resource": sprintf("%s/stg/*", [bucket])}],
		["ops_apply", "WriteRecords", {"Sid": "WriteRecords", "Effect": "Allow", "Action": "s3:PutObject", "Resource": "arn:aws:s3:::tabp-log-archive-audit-222222222222-ap-northeast-1-an/dev/*"}],
		["ops_apply", "WriteRecords", {"Sid": "WriteRecords", "Effect": "Allow", "Action": "s3:PutObject", "Resource": sprintf("%s/dev/*", [bucket]), "Condition": {"StringEquals": {"s3:x-amz-acl": "private"}}}],
		["ops_verify", "ListRecordVersions", object.union(list_versions("dev"), {"Condition": {"StringLike": {"s3:prefix": "*"}}})],
		["ops_verify", "ListRecordVersions", object.remove(list_versions("dev"), ["Condition"])],
		["ops_verify", "ListRecordVersions", object.union(list_versions("dev"), {"Action": ["s3:ListBucketVersions", "s3:ListBucket"]})],
	] {
		fixture.has("[PLAN-OPS-02]", messages("dev", replace_sid(pr[0], pr[1], pr[2])))
	}
}

test_violation_plan_write_outside_own_manifest if {
	every res in [
		sprintf("%s/dev/*/manifest.json", [bucket]),
		sprintf("%s/dev/*", [bucket]),
		sprintf("%s/dev/${aws:username}/manifest.json", [bucket]),
		sprintf("%s/stg/${aws:userid}/manifest.json", [bucket]),
		[sprintf("%s/dev/${aws:userid}/manifest.json", [bucket]), sprintf("%s/dev/x/manifest.json", [bucket])],
	] {
		s := {"Sid": "WriteManifest", "Effect": "Allow", "Action": "s3:PutObject", "Resource": res}
		fixture.has("[PLAN-OPS-02] module.deployment_identity.module.github_oidc.aws_iam_role_policy.this[\"ops_plan\"]: ops-migrate の plan の role の書き込み", messages("dev", replace_sid("ops_plan", "WriteManifest", s)))
	}
}

test_violation_two_ledger_buckets if {
	other := "arn:aws:s3:::tabp-log-archive-ops-ledger-333333333333-ap-northeast-1-an"
	s := {"Sid": "ReadRecords", "Effect": "Allow", "Action": "s3:GetObjectVersion", "Resource": sprintf("%s/dev/*", [other])}
	fixture.has("[PLAN-OPS-02] ops-migrate の3つの role の記録の Bucket が1つに揃いません", messages("dev", replace_sid("ops_verify", "ReadRecords", s)))
}

test_violation_crypto_in_ledger_env if {
	ss := object.union(log_archive_statements, {"ops_verify": verify_statements("log-archive")})
	fixture.has("[PLAN-OPS-03]", messages("log-archive", ss))
}

test_violation_lookup_events_not_alone if {
	every s in [
		{"Sid": "LookupTrailEvents", "Effect": "Allow", "Action": ["cloudtrail:LookupEvents", "kms:Decrypt"], "Resource": "*"},
		{"Sid": "LookupTrailEvents", "Effect": "Allow", "Action": "cloudtrail:LookupEvents", "Resource": "arn:aws:cloudtrail:ap-northeast-1:111111111111:trail/x"},
		{"Sid": "LookupTrailEvents", "Effect": "Allow", "Action": "cloudtrail:LookupEvents", "Resource": "*", "Condition": {"StringEquals": {"aws:RequestedRegion": "ap-northeast-1"}}},
	] {
		fixture.has("[PLAN-OPS-04]", messages("dev", replace_sid("ops_verify", "LookupTrailEvents", s)))
	}
}

test_violation_region_deny_missing_or_short if {
	without_deny := object.union(dev_statements, {"ops_plan": [s | some s in dev_statements.ops_plan; s.Effect == "Allow"]})
	fixture.has("[PLAN-OPS-05]", messages("dev", without_deny))
	every d in [
		region_deny(["kms:DescribeKey", "kms:GenerateDataKey", "s3:PutObject"]),
		object.union(region_deny(["kms:DescribeKey", "kms:GenerateDataKey", "s3:PutObject", "sns:GetTopicAttributes"]), {"Resource": "arn:aws:s3:::x"}),
		object.union(region_deny(["kms:DescribeKey", "kms:GenerateDataKey", "s3:PutObject", "sns:GetTopicAttributes"]), {"Condition": {"StringNotEquals": {"aws:RequestedRegion": []}}}),
		object.union(region_deny(["kms:DescribeKey", "kms:GenerateDataKey", "s3:PutObject", "sns:GetTopicAttributes"]), {"Condition": {"StringNotEquals": {"aws:RequestedRegion": ["ap-northeast-1"], "aws:PrincipalAccount": "1"}}}),
	] {
		fixture.has("[PLAN-OPS-05]", messages("dev", replace_sid("ops_plan", "DenyOpsOutsideRegions", d)))
	}
}

test_violation_managed_policy if {
	attached := fixture.plan(array.concat(
		[rc |
			some k in ["ops_plan", "ops_apply", "ops_verify"]
			some rc in [role(k, "dev"), policy(k, dev_statements[k])]
		],
		[exclusive("ops_plan", ["arn:aws:iam::111111111111:policy/x"]), exclusive("ops_apply", []), exclusive("ops_verify", [])],
	))
	fixture.has("[PLAN-OPS-06]", p.deny) with input as attached
	attachment := {"address": "module.x.aws_iam_role_policy_attachment.this", "type": "aws_iam_role_policy_attachment", "change": {"actions": ["create"], "after": {"role": "tabp-dev-ci-ops-verify", "policy_arn": "arn:aws:iam::111111111111:policy/x"}, "after_unknown": {}}}
	fixture.has("[PLAN-OPS-06]", p.deny) with input as array.concat(input_of("dev", dev_statements), fixture.plan([attachment]))
}

test_violation_exclusive_missing_or_duplicated if {
	others := [rc |
		some rc in input_of("dev", dev_statements)[0].contents.resource_changes
		rc.address != sprintf("%saws_iam_role_policy_attachments_exclusive.this[\"ops_verify\"]", [gh])
	]
	fixture.has("[PLAN-OPS-06] ops-migrate の role module.deployment_identity.module.github_oidc.aws_iam_role.this[\"ops_verify\"] を名指す aws_iam_role_policy_attachments_exclusive が、ちょうど1つではありません（0 件）", p.deny) with input as fixture.plan(others)

	second := object.union(exclusive("ops_plan", []), {"address": "module.x.aws_iam_role_policy_attachments_exclusive.other"})
	fixture.has("[PLAN-OPS-06] ops-migrate の role module.deployment_identity.module.github_oidc.aws_iam_role.this[\"ops_plan\"] を名指す", p.deny) with input as array.concat(input_of("dev", dev_statements), fixture.plan([second]))

	deleted := object.union(exclusive("ops_apply", []), {"change": {"actions": ["delete"], "after": null, "after_unknown": {}}})
	removed := [rc |
		some rc in input_of("dev", dev_statements)[0].contents.resource_changes
		rc.address != deleted.address
	]
	fixture.has("[PLAN-OPS-06] ops-migrate の role module.deployment_identity.module.github_oidc.aws_iam_role.this[\"ops_apply\"] を名指す", p.deny) with input as fixture.plan(array.concat(removed, [deleted]))
}

test_violation_exclusive_policy_arns_not_empty if {
	every arns in [["arn:aws:iam::111111111111:policy/x"], null] {
		changed := [rc |
			some rc in input_of("dev", dev_statements)[0].contents.resource_changes
			rc.address != sprintf("%saws_iam_role_policy_attachments_exclusive.this[\"ops_plan\"]", [gh])
		]
		fixture.has("[PLAN-OPS-06] ops-migrate の role module.deployment_identity.module.github_oidc.aws_iam_role.this[\"ops_plan\"] の aws_iam_role_policy_attachments_exclusive の policy_arns が空ではありません", p.deny) with input as fixture.plan(array.concat(changed, [exclusive("ops_plan", arns)]))
	}
}

test_violation_write_in_read_only_role_even_if_declared if {
	roles := data.policy_plan.deployment_identity.ops_roles.roles
	every pr in [
		["ops_verify", "sns:deletetopic", {"Sid": "X", "Effect": "Allow", "Action": "sns:DeleteTopic", "Resource": "arn:aws:sns:ap-northeast-1:111111111111:tabp-dev-x"}],
		["ops_verify", "s3:putobject", {"Sid": "X", "Effect": "Allow", "Action": "s3:PutObject", "Resource": sprintf("%s/dev/*", [bucket])}],
		["ops_plan", "kms:schedulekeydeletion", {"Sid": "X", "Effect": "Allow", "Action": "kms:ScheduleKeyDeletion", "Resource": "arn:aws:kms:ap-northeast-1:111111111111:key/*"}],
		["ops_plan", "kms:decrypt", {"Sid": "X", "Effect": "Allow", "Action": "kms:Decrypt", "Resource": key, "Condition": key_condition(sprintf("%s/dev/*", [bucket]))}],
		["ops_plan", "s3:*", {"Sid": "X", "Effect": "Allow", "Action": "s3:*", "Resource": sprintf("%s/dev/*/manifest.json", [bucket])}],
	] {
		declared := object.union(data.policy_plan.deployment_identity.ops_roles, {"roles": object.union(roles, {pr[0]: object.union(roles[pr[0]], {"actions": array.concat(roles[pr[0]].actions, [pr[1]])})})})
		statements := with_statement(pr[0], pr[2])
		ss := object.union(statements, {pr[0]: [fix_deny(x, pr[2].Action) | some x in statements[pr[0]]]})
		msgs := p.deny with input as input_of("dev", ss) with data.policy_plan as with_ops_roles(declared)
		fixture.has("[PLAN-OPS-07]", msgs)
		not fixture.has("[PLAN-OPS-01]", msgs)
		not fixture.has("[PLAN-OPS-05]", msgs)
	}
}

test_pass_reads_in_read_only_roles if {
	roles := data.policy_plan.deployment_identity.ops_roles.roles
	declared := object.union(data.policy_plan.deployment_identity.ops_roles, {"roles": object.union(roles, {"ops_verify": object.union(roles.ops_verify, {"actions": array.concat(roles.ops_verify.actions, ["sns:gettopicattributes"])})})})
	s := {"Sid": "X", "Effect": "Allow", "Action": "sns:GetTopicAttributes", "Resource": "arn:aws:sns:ap-northeast-1:111111111111:tabp-dev-x"}
	statements := with_statement("ops_verify", s)
	ss := object.union(statements, {"ops_verify": [fix_deny(x, s.Action) | some x in statements.ops_verify]})
	count(p.deny) == 0 with input as input_of("dev", ss) with data.policy_plan as with_ops_roles(declared)
}

fix_deny(x, a) := object.union(x, {"Action": array.concat(x.Action, [a])}) if x.Sid == "DenyOpsOutsideRegions"

fix_deny(x, _) := x if x.Sid != "DenyOpsOutsideRegions"

test_violation_policy_attached_to_other_role if {
	swapped := [rc |
		some rc in input_of("dev", dev_statements)[0].contents.resource_changes
		not rc.address in {sprintf("%saws_iam_role_policy.this[\"%s\"]", [gh, k]) | some k in ["ops_apply", "ops_verify"]}
	]
	to_verify := json.patch(policy("ops_apply", dev_statements.ops_apply), [{"op": "replace", "path": "/change/after/role", "value": "tabp-dev-ci-ops-verify"}])
	to_apply := json.patch(policy("ops_verify", dev_statements.ops_verify), [{"op": "replace", "path": "/change/after/role", "value": "tabp-dev-ci-ops-apply"}])
	msgs := p.deny with input as fixture.plan(array.concat(swapped, [to_verify, to_apply]))
	fixture.has("[PLAN-OPS-00] ops-migrate の role の inline policy module.deployment_identity.module.github_oidc.aws_iam_role_policy.this[\"ops_apply\"] の付与先が role tabp-dev-ci-ops-apply ではありません", msgs)
	fixture.has("[PLAN-OPS-00] ops-migrate の role の inline policy module.deployment_identity.module.github_oidc.aws_iam_role_policy.this[\"ops_verify\"] の付与先が role tabp-dev-ci-ops-verify ではありません", msgs)
}

test_violation_all_roles_and_policies_missing if {
	msgs := p.deny with input as fixture.plan([])
	every k in ["ops_plan", "ops_apply", "ops_verify"] {
		fixture.has(sprintf("[PLAN-OPS-00] ops-migrate の role module.deployment_identity.module.github_oidc.aws_iam_role.this[\"%s\"] が入力にありません", [k]), msgs)
		fixture.has(sprintf("[PLAN-OPS-00] ops-migrate の role の inline policy module.deployment_identity.module.github_oidc.aws_iam_role_policy.this[\"%s\"] を、入力でちょうど1つ読めません（0 件）", [k]), msgs)
	}
}

test_violation_empty_actions_declaration if {
	roles := data.policy_plan.deployment_identity.ops_roles.roles
	every k in ["ops_plan", "ops_apply", "ops_verify"] {
		d := object.union(data.policy_plan.deployment_identity.ops_roles, {"roles": object.union(roles, {k: object.union(roles[k], {"actions": []})})})
		fixture.has("[PLAN-OPS-00] 宣言", p.deny) with input as input_of("dev", dev_statements) with data.policy_plan as with_ops_roles(d)
	}
}

test_violation_missing_role_or_policy if {
	no_verify := fixture.plan([rc |
		some k in ["ops_plan", "ops_apply"]
		some rc in [role(k, "dev"), policy(k, dev_statements[k]), exclusive(k, [])]
	])
	msgs := p.deny with input as no_verify
	fixture.has("[PLAN-OPS-00] ops-migrate の role module.deployment_identity.module.github_oidc.aws_iam_role.this[\"ops_verify\"] が入力にありません", msgs)
	fixture.has("[PLAN-OPS-00] ops-migrate の role の inline policy", msgs)
}

test_violation_unreadable_env if {
	odd := array.concat(
		[object.union(role("ops_plan", "dev"), {"change": {"actions": ["create"], "after": {"name": "x"}, "after_unknown": {}}})],
		[rc |
			some rc in input_of("dev", dev_statements)[0].contents.resource_changes
			rc.address != sprintf("%saws_iam_role.this[\"ops_plan\"]", [gh])
		],
	)
	fixture.has("[PLAN-OPS-00]", p.deny) with input as fixture.plan(odd)
}

# with は入れ子の object を併せるので、宣言を丸ごと組み直して置き換える（lib/fixture.rego の inline_declaration）。
with_ops_roles(d) := object.union(object.remove(data.policy_plan, ["deployment_identity"]), {"deployment_identity": object.union(object.remove(data.policy_plan.deployment_identity, ["ops_roles"]), {"ops_roles": d})})

test_violation_malformed_declaration if {
	every d in [
		null,
		{"ledger_env": "log-archive"},
		{"ledger_env": "Log", "roles": data.policy_plan.deployment_identity.ops_roles.roles},
		{"ledger_env": "log-archive", "roles": object.remove(data.policy_plan.deployment_identity.ops_roles.roles, ["ops_verify"])},
		{"ledger_env": "log-archive", "roles": object.union(data.policy_plan.deployment_identity.ops_roles.roles, {"ops_plan": {"role": "x", "policy": "y", "actions": ["s3:putobject"]}})},
		{"ledger_env": "log-archive", "roles": object.union(data.policy_plan.deployment_identity.ops_roles.roles, {"ops_plan": object.union(data.policy_plan.deployment_identity.ops_roles.roles.ops_plan, {"actions": ["S3:PutObject"]})})},
	] {
		fixture.has("[PLAN-OPS-00] 宣言", p.deny) with input as input_of("dev", dev_statements) with data.policy_plan as with_ops_roles(d)
	}
}

# 移行の Topic の削除（deployment-identity/ADR-0201 決定27 の書き込みの操作）。
topic_delete(res) := {"Sid": "DeleteMigrationTopics", "Effect": "Allow", "Action": "sns:DeleteTopic", "Resource": res}

with_topic_delete(s) := object.union(dev_statements, {"ops_apply": array.concat(
	[x | some x in dev_statements.ops_apply; x.Effect == "Allow"],
	[s, region_deny(["kms:Decrypt", "kms:DescribeKey", "kms:GenerateDataKey", "s3:GetObjectVersion", "s3:ListBucketVersions", "s3:PutObject", "sns:DeleteTopic", "sns:GetTopicAttributes"])],
)})

test_pass_topic_delete_of_own_env if {
	count(messages("dev", with_topic_delete(topic_delete(["arn:aws:sns:ap-northeast-1:111111111111:tabp-dev-ops-accept", "arn:aws:sns:ap-northeast-1:111111111111:tabp-dev-ops_b"])))) == 0
}

test_violation_topic_delete_shape if {
	every s in [
		topic_delete("arn:aws:sns:ap-northeast-1:111111111111:tabp-dev-ops-accept"),
		topic_delete([]),
		topic_delete(["arn:aws:sns:ap-northeast-1:111111111111:tabp-dev-*"]),
		topic_delete(["arn:aws:sns:ap-northeast-1:111111111111:tabp-dev-ops-?"]),
		topic_delete(["arn:aws:sns:*:111111111111:tabp-dev-ops-accept"]),
		topic_delete(["arn:aws:sns:ap-northeast-1:*:tabp-dev-ops-accept"]),
		topic_delete(["arn:aws:sns:ap-northeast-1:111111111111:tabp-stg-ops-accept"]),
		topic_delete(["arn:aws:sns:ap-northeast-1:111111111111:tabp-dev-"]),
		topic_delete(["arn:aws:sns:ap-northeast-1:111111111111:tabp-devx-ops"]),
		topic_delete(["*"]),
		topic_delete(["arn:aws:sns:ap-northeast-1:111111111111:tabp-dev-ops-notification"]),
		topic_delete(["arn:aws:sns:ap-northeast-1:111111111111:tabp-dev-ops-notification-x"]),
		topic_delete(["arn:aws:sns:ap-northeast-1:111111111111:tabp-dev-ops"]),
		topic_delete(["arn:aws:sns:ap-northeast-1:999999999999:tabp-dev-ops-accept"]),
		topic_delete(["arn:aws:sns:eu-west-1:111111111111:tabp-dev-ops-accept"]),
		topic_delete(["arn:aws-cn:sns:ap-northeast-1:111111111111:tabp-dev-ops-accept"]),
		topic_delete(["arn:aws:sns:ap-northeast-1:111111111111:tabp-dev-ops-accept", "*"]),
		topic_delete(["arn:aws:sns:ap-northeast-1:111111111111:tabp-dev-ops-accept", "arn:aws:sns:ap-northeast-1:111111111111:tabp-stg-ops-accept"]),
		topic_delete(["arn:aws:sns:ap-northeast-1:111111111111:tabp-dev-ops-accept", "arn:aws:sns:ap-northeast-1:111111111111:tabp-dev-*"]),
		object.union(topic_delete(["arn:aws:sns:ap-northeast-1:111111111111:tabp-dev-ops-accept"]), {"Action": ["sns:DeleteTopic", "sns:GetTopicAttributes"]}),
		object.union(topic_delete(["arn:aws:sns:ap-northeast-1:111111111111:tabp-dev-ops-accept"]), {"Condition": {"StringEquals": {"aws:ResourceTag/x": "y"}}}),
	] {
		fixture.has("[PLAN-OPS-08]", messages("dev", with_topic_delete(s)))
	}
}

test_violation_topic_delete_outside_apply if {
	every k in ["ops_plan", "ops_verify"] {
		fixture.has("[PLAN-OPS-07]", messages("dev", with_statement(k, topic_delete(["arn:aws:sns:ap-northeast-1:111111111111:tabp-dev-ops-accept"]))))
	}
}

test_pass_topic_delete_near_managed_name if {
	count(messages("dev", with_topic_delete(topic_delete(["arn:aws:sns:ap-northeast-1:111111111111:tabp-dev-ops-notif-x"])))) == 0
}

# 削除の範囲は前提の読み取りの Topic から読むので、それが無いか、アカウントが1つに決まらなければ落とす。
test_violation_topic_delete_without_read_scope if {
	good := topic_delete(["arn:aws:sns:ap-northeast-1:111111111111:tabp-dev-ops-accept"])
	no_read := object.union(with_topic_delete(good), {"ops_apply": [x | some x in with_topic_delete(good).ops_apply; object.get(x, "Sid", "") != "ReadTargetTopics"]})
	two_accounts := object.union(with_topic_delete(good), {"ops_apply": [y |
		some x in with_topic_delete(good).ops_apply
		y := widen_read(x)
	]})
	fixture.has("[PLAN-OPS-08]", messages("dev", no_read))
	fixture.has("[PLAN-OPS-08]", messages("dev", two_accounts))
}

widen_read(x) := object.union(x, {"Resource": array.concat(x.Resource, ["arn:aws:sns:ap-northeast-1:999999999999:tabp-dev-*"])}) if x.Sid == "ReadTargetTopics"

widen_read(x) := x if object.get(x, "Sid", "") != "ReadTargetTopics"

# 前提の読み取りは us-east-1 の Topic も含むが、削除は provider の region（記録の Bucket の region）に限る。
read_with_us_east_1(x) := object.union(x, {"Resource": array.concat(x.Resource, ["arn:aws:sns:us-east-1:111111111111:tabp-dev-*"])}) if x.Sid == "ReadTargetTopics"

read_with_us_east_1(x) := x if object.get(x, "Sid", "") != "ReadTargetTopics"

with_us_east_1_read(stmts) := object.union(stmts, {"ops_apply": [read_with_us_east_1(x) | some x in stmts.ops_apply]})

test_pass_topic_delete_in_provider_region_with_us_east_1_read if {
	count(messages("dev", with_us_east_1_read(with_topic_delete(topic_delete(["arn:aws:sns:ap-northeast-1:111111111111:tabp-dev-ops-accept"]))))) == 0
}

test_violation_topic_delete_outside_provider_region if {
	fixture.has("[PLAN-OPS-08]", messages("dev", with_us_east_1_read(with_topic_delete(topic_delete(["arn:aws:sns:us-east-1:111111111111:tabp-dev-ops-accept"])))))
	fixture.has("[PLAN-OPS-08]", messages("dev", with_us_east_1_read(with_topic_delete(topic_delete([
		"arn:aws:sns:ap-northeast-1:111111111111:tabp-dev-ops-accept",
		"arn:aws:sns:us-east-1:111111111111:tabp-dev-ops-accept",
	])))))
}

# 記録の Bucket が無ければ provider の region を読めないので、削除の文を落とす。
test_violation_topic_delete_without_ledger_bucket if {
	stmts := with_topic_delete(topic_delete(["arn:aws:sns:ap-northeast-1:111111111111:tabp-dev-ops-accept"]))
	no_ledger := {k: [x | some x in v; not startswith(object.get(x, "Sid", ""), "Write"); not startswith(object.get(x, "Sid", ""), "Read"); not startswith(object.get(x, "Sid", ""), "List")] | some k, v in stmts}
	kept := {k: array.concat(v, [x | some x in stmts[k]; object.get(x, "Sid", "") == "ReadTargetTopics"]) | some k, v in no_ledger}
	fixture.has("[PLAN-OPS-08]", messages("dev", kept))
}
