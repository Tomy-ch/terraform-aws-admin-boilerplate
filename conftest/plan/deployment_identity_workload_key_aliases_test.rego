package plan.deployment_identity_workload_key_aliases_test

import data.plan.deployment_identity_workload_key_aliases as p
import data.plan.fixture
import data.plan.lib

alias_actions := ["kms:CreateAlias", "kms:DeleteAlias", "kms:UpdateAlias"]

key_conditions := {
	"Bool": {"kms:MultiRegion": "false"},
	"StringEquals": {"kms:KeyOrigin": "AWS_KMS", "kms:KeySpec": "SYMMETRIC_DEFAULT", "kms:KeyUsage": "ENCRYPT_DECRYPT"},
}

module := "module.deployment_identity.module.github_oidc."

address(kind) := sprintf("%saws_iam_policy.%s", [module, kind])

alias_arn(region, name) := sprintf("arn:aws:kms:%s:111111111111:alias/%s", [region, name])

aliases(np, extra) := array.concat([alias_arn("ap-northeast-1", sprintf("%s-ops-notification", [np]))], [alias_arn("ap-northeast-1", sprintf("%s-%s", [np, n])) | some n in extra])

keys := ["arn:aws:kms:ap-northeast-1:111111111111:key/*"]

alias_side(resources) := {"Sid": "ManageWorkloadKeyAliases", "Effect": "Allow", "Action": alias_actions, "Resource": resources}

key_side := {"Sid": "ManageWorkloadKeyAliasTargets", "Effect": "Allow", "Action": alias_actions, "Resource": keys, "Condition": key_conditions}

contact(project) := {"Sid": "ReadSecurityContactParameter", "Effect": "Allow", "Action": "ssm:GetParameter", "Resource": sprintf("arn:aws:ssm:ap-northeast-1:111111111111:parameter/%s/account-baseline/security-contact", [project])}

describe_with(condition) := object.union(
	{"Sid": "DescribeLogArchiveKeys", "Effect": "Allow", "Action": "kms:DescribeKey", "Resource": "arn:aws:kms:ap-northeast-1:222222222222:key/*"},
	{"Condition": condition},
)

describe := describe_with({"StringEquals": {"kms:RequestAlias": ["alias/tabp-log-archive-audit", "alias/tabp-log-archive-ops-ledger"]}})

policy_of(np, kind, statements) := {
	"address": address(kind),
	"type": "aws_iam_policy",
	"change": {"actions": ["create"], "after": {"name": sprintf("%s-ci-apply-%s", [np, replace(kind, "_", "-")]), "policy": json.marshal({"Statement": statements})}, "after_unknown": {}},
}

# 正規の instance の宣言の log_archive_account_id を替えた宣言。メンバーの宣言（固定の ID と null の両方を持つ）はそのまま。
decl_with(v) := object.union(data.policy_plan, {"deployment_identity": object.union(data.policy_plan.deployment_identity, {"log_archive_account_id": v})})

# 所定の log-archive の文（describe）を置く入力は、固定の ID を宣言した instance として評価する。
declared_for(read_2) := "222222222222" if describe in read_2

declared_for(read_2) := null if not describe in read_2

messages_of(np, workload, read_2, others) := msgs if {
	project := split(np, "-")[0]
	msgs := p.deny with data.policy_plan as decl_with(declared_for(read_2)) with input as fixture.plan(array.concat(
		[
			policy_of(np, "workload", workload),
			policy_of(np, "workload_read_2", array.concat([contact(project)], read_2)),
		],
		others,
	))
}

dev := aliases("tabp-dev", ["ecr"])

messages_for(workload, read_2) := messages_of("tabp-dev", workload, read_2, [])

alias_message(kind, sid) := sprintf("[PLAN-WLKEYALIAS-01] p.json: %s の Allow の文（Sid %s）", [address(kind), sid])

describe_message(kind, sid) := sprintf("[PLAN-WLKEYALIAS-03] p.json: %s の Allow の文（Sid %s）", [address(kind), sid])

without(s, key) := object.remove(s, [key])

with_field(s, key, value) := object.union(without(s, key), {key: value})

test_pass_dev if {
	count(messages_for([alias_side(dev), key_side], [describe])) == 0
}

# env ごとの公開名の組。直積ではなく、env の root が呼ぶ usecase の分だけ。
test_pass_each_env if {
	every e in [
		["tabp-admin", []],
		["tabp-security", ["sec-cloudtrail-logs", "sec-guardduty-dlq"]],
		["tabp-log-archive", ["audit", "audit-access-log"]],
		["tabp-stg", ["ecr"]],
		["tabp-prd", ["ecr"]],
	] {
		count(messages_of(e[0], [alias_side(aliases(e[0], e[1])), key_side], [], [])) == 0
	}
}

# log_archive_account_id の無い env は、log-archive の鍵の文を求めない。
test_pass_without_log_archive_input if {
	count(messages_for([alias_side(dev), key_side], [])) == 0
}

# provider の region が us-east-1 でも、alias と鍵は provider の region の通常の名前だけになる。
test_pass_provider_in_us_east_1 if {
	east_aliases := [alias_arn("us-east-1", n) | some n in ["tabp-dev-ops-notification", "tabp-dev-ecr"]]
	east_key := with_field(key_side, "Resource", ["arn:aws:kms:us-east-1:111111111111:key/*"])
	east_contact := with_field(contact("tabp"), "Resource", "arn:aws:ssm:us-east-1:111111111111:parameter/tabp/account-baseline/security-contact")
	east_describe := with_field(describe, "Resource", "arn:aws:kms:us-east-1:222222222222:key/*")
	msgs := p.deny with data.policy_plan as decl_with("222222222222") with input as fixture.plan([
		policy_of("tabp-dev", "workload", [alias_side(east_aliases), east_key]),
		{"address": address("workload_read_2"), "type": "aws_iam_policy", "change": {"actions": ["create"], "after": {"name": "tabp-dev-ci-apply-workload-read-2", "policy": json.marshal({"Statement": [east_contact, east_describe]})}, "after_unknown": {}}},
	])
	count(msgs) == 0
}

# aws 以外の partition には us-east-1 の alias も鍵も無い。
test_pass_other_partition if {
	cn := "arn:aws-cn:kms:cn-north-1:111111111111"
	msgs := p.deny with data.policy_plan as decl_with("222222222222") with input as fixture.plan([
		policy_of("tabp-dev", "workload", [
			alias_side([sprintf("%s:alias/tabp-dev-ops-notification", [cn]), sprintf("%s:alias/tabp-dev-ecr", [cn])]),
			with_field(key_side, "Resource", [sprintf("%s:key/*", [cn])]),
		]),
		policy_of("tabp-dev", "workload_read_2", [
			with_field(contact("tabp"), "Resource", "arn:aws-cn:ssm:cn-north-1:111111111111:parameter/tabp/account-baseline/security-contact"),
			with_field(describe, "Resource", "arn:aws-cn:kms:cn-north-1:222222222222:key/*"),
		]),
	])
	count(msgs) == 0
}

test_violation_alias_side if {
	every r in [
		array.concat(dev, [alias_arn("ap-northeast-1", "tabp-dev-audit")]),
		[alias_arn("ap-northeast-1", "tabp-dev-*"), alias_arn("us-east-1", "tabp-dev-*")],
		[x | some x in dev; not endswith(x, "-ecr")],
		array.concat(dev, keys),
		array.concat(dev, [dev[0]]),
	] {
		fixture.has(alias_message("workload", "ManageWorkloadKeyAliases"), messages_for([alias_side(r), key_side], []))
	}
	fixture.has(alias_message("workload", "ManageWorkloadKeyAliases"), messages_for([object.union(alias_side(dev), {"Condition": key_conditions}), key_side], []))
}

# aws 以外の partition で us-east-1 の alias を足すと、組から外れる。
test_violation_east_alias_outside_aws if {
	cn := "arn:aws-cn:kms:cn-north-1:111111111111"
	msgs := p.deny with input as fixture.plan([
		policy_of("tabp-dev", "workload", [
			alias_side([sprintf("%s:alias/tabp-dev-ops-notification", [cn]), sprintf("%s:alias/tabp-dev-ecr", [cn]), "arn:aws-cn:kms:us-east-1:111111111111:alias/tabp-dev-ops-notification-us-east-1"]),
			with_field(key_side, "Resource", [sprintf("%s:key/*", [cn])]),
		]),
		policy_of("tabp-dev", "workload_read_2", [with_field(contact("tabp"), "Resource", "arn:aws-cn:ssm:cn-north-1:111111111111:parameter/tabp/account-baseline/security-contact")]),
	])
	fixture.has(alias_message("workload", "ManageWorkloadKeyAliases"), msgs)
}

test_violation_key_side if {
	every c in [
		without(key_side, "Condition"),
		with_field(key_side, "Condition", object.union(key_conditions, {"Bool": {"kms:MultiRegion": "true"}})),
		with_field(key_side, "Condition", {"BoolIfExists": {"kms:MultiRegion": "false"}, "StringEquals": key_conditions.StringEquals}),
		with_field(key_side, "Condition", {"Bool": {"kms:MultiRegion": "false"}, "StringEquals": object.remove(key_conditions.StringEquals, ["kms:KeyOrigin"])}),
		with_field(key_side, "Resource", ["arn:aws:kms:*:111111111111:key/*"]),
		with_field(key_side, "Resource", array.concat(keys, ["arn:aws:kms:ap-northeast-1:222222222222:key/*"])),
		with_field(key_side, "Action", array.concat(alias_actions, ["kms:PutKeyPolicy"])),
	] {
		fixture.has(alias_message("workload", "ManageWorkloadKeyAliasTargets"), messages_for([alias_side(dev), c], []))
	}
}

# aws の partition でも、us-east-1 の ops-notification の alias と us-east-1 の鍵は組から外れる。
test_violation_east_ops_alias_in_aws if {
	fixture.has(alias_message("workload", "ManageWorkloadKeyAliases"), messages_for([alias_side(array.concat(dev, [alias_arn("us-east-1", "tabp-dev-ops-notification-us-east-1")])), key_side], []))
	fixture.has(alias_message("workload", "ManageWorkloadKeyAliasTargets"), messages_for([alias_side(dev), with_field(key_side, "Resource", array.concat(keys, ["arn:aws:kms:us-east-1:111111111111:key/*"]))], []))
}

# alias 側と鍵側を1つの文に戻した形。
test_violation_merged_statement if {
	merged := alias_side(array.concat(dev, keys))
	msgs := messages_for([merged], [])
	fixture.has(alias_message("workload", "ManageWorkloadKeyAliases"), msgs)
	fixture.has(sprintf("[PLAN-WLKEYALIAS-02] p.json: %s に、workload の鍵の alias 操作の key 側の形の文がありません", [address("workload")]), msgs)
}

# 正しい2文を残したまま、別の文や別の policy で同じ Action を足して条件を迂回する。
test_violation_extra_statement if {
	extra_keys := object.union(without(key_side, "Condition"), {"Sid": "Extra"})
	fixture.has(alias_message("workload", "Extra"), messages_for([alias_side(dev), key_side, extra_keys], []))
	wildcard := {"Sid": "Extra", "Effect": "Allow", "Action": "kms:*Alias", "Resource": "*"}
	fixture.has(alias_message("workload", "Extra"), messages_for([alias_side(dev), key_side, wildcard], []))
	moved := messages_of("tabp-dev", [alias_side(dev), key_side], [], [policy_of("tabp-dev", "workload_2", [object.union(key_side, {"Sid": "Extra"})])])
	fixture.has(alias_message("workload_2", "Extra"), moved)
	not_action := {"Sid": "Extra", "Effect": "Allow", "NotAction": "s3:*", "Resource": "*"}
	fixture.has(alias_message("workload_2", "Extra"), messages_of("tabp-dev", [alias_side(dev), key_side], [], [policy_of("tabp-dev", "workload_2", [not_action])]))
}

# 走査の対象は宣言 workload から導くので、宣言に足した GuardDuty の複製の alarm の2つの頁の alias 操作も落ちる。
test_violation_alias_action_in_guardduty_alarm_pages if {
	every kind in ["audit_evidence_2", "audit_evidence_read_2"] {
		extra := {"Sid": "Extra", "Effect": "Allow", "Action": "kms:CreateAlias", "Resource": dev}
		fixture.has(alias_message(kind, "Extra"), messages_of("tabp-dev", [alias_side(dev), key_side], [describe], [policy_of("tabp-dev", kind, [extra])]))
	}
}

# apply の role の inline policy の Allow も見る。
test_violation_extra_statement_inline if {
	inline := {
		"address": sprintf(`%saws_iam_role_policy.this["apply"]`, [module]),
		"type": "aws_iam_role_policy",
		"change": {"actions": ["create"], "after": {"name": "tabp-dev-ci-apply", "policy": json.marshal({"Statement": [object.union(alias_side(keys), {"Sid": "Extra"})]})}, "after_unknown": {}},
	}
	msgs := messages_of("tabp-dev", [alias_side(dev), key_side], [], [inline])
	fixture.has(sprintf(`[PLAN-WLKEYALIAS-01] p.json: %saws_iam_role_policy.this["apply"] の Allow の文（Sid Extra）`, [module]), msgs)
}

test_violation_both_shapes_missing if {
	msgs := messages_for([], [])
	every want in ["alias", "key"] {
		fixture.has(sprintf("[PLAN-WLKEYALIAS-02] p.json: %s に、workload の鍵の alias 操作の %s 側の形の文がありません", [address("workload"), want]), msgs)
	}
}

test_violation_describe if {
	every c in [
		without(describe, "Condition"),
		describe_with({"StringEqualsIfExists": {"kms:RequestAlias": "alias/tabp-log-archive-audit"}}),
		describe_with({"StringEquals": {"kms:RequestAlias": "alias/tabp-log-archive-audit-access-log"}}),
		describe_with({"StringEquals": {"kms:RequestAlias": "alias/tabp-log-archive-audit"}}),
		describe_with({"StringEquals": {"kms:RequestAlias": ["alias/tabp-log-archive-ops-ledger", "alias/tabp-log-archive-audit"]}}),
		describe_with({"StringEquals": {"kms:RequestAlias": ["alias/tabp-log-archive-audit", "alias/tabp-log-archive-ops-ledger", "alias/tabp-log-archive-other"]}}),
		describe_with({"StringEquals": {"kms:RequestAlias": "arn:aws:kms:ap-northeast-1:222222222222:alias/tabp-log-archive-audit"}}),
		describe_with({"StringLike": {"kms:RequestAlias": "alias/tabp-*"}}),
		with_field(describe, "Resource", "arn:aws:kms:us-east-1:222222222222:key/*"),
		with_field(describe, "Resource", "arn:aws:kms:ap-northeast-1:*:key/*"),
		with_field(describe, "Resource", ["arn:aws:kms:ap-northeast-1:222222222222:key/*", "arn:aws:kms:ap-northeast-1:111111111111:key/*"]),
		with_field(describe, "Action", ["kms:DescribeKey", "kms:GetKeyPolicy"]),
	] {
		fixture.has(describe_message("workload_read_2", "DescribeLogArchiveKeys"), messages_for([alias_side(dev), key_side], [c]))
	}
}

# 正しい文を残したまま、別の文・別の policy で log-archive の鍵の DescribeKey を足す。
test_violation_extra_describe if {
	extra := object.union(without(describe, "Condition"), {"Sid": "Extra"})
	fixture.has(describe_message("workload_read_2", "Extra"), messages_for([alias_side(dev), key_side], [describe, extra]))
	moved := messages_of("tabp-dev", [alias_side(dev), key_side], [describe], [policy_of("tabp-dev", "workload_read", [object.union(describe, {"Sid": "Extra"})])])
	fixture.has(describe_message("workload_read", "Extra"), moved)
	star := {"Sid": "Extra", "Effect": "Allow", "Action": "kms:Describe*", "Resource": "*"}
	fixture.has(describe_message("workload", "Extra"), messages_for([alias_side(dev), key_side, star], [describe]))
}

# 自アカウントの鍵の読み取り（workload の鍵の DescribeKey）は、この規則の対象ではない。
test_pass_own_account_describe if {
	own := {"Sid": "ReadWorkloadKeys", "Effect": "Allow", "Action": ["kms:DescribeKey", "kms:GetKeyPolicy"], "Resource": keys, "Condition": key_conditions}
	count(messages_for([alias_side(dev), key_side, own], [describe])) == 0
}

# Deny の文は見ない。
test_pass_deny_not_counted if {
	deny_all := {"Effect": "Deny", "Action": "kms:*", "Resource": "*"}
	count(messages_for([alias_side(dev), key_side, deny_all], [describe, deny_all])) == 0
}

# project・env を読めない workload の policy。
test_violation_name_unreadable if {
	unnamed := {
		"address": address("workload"),
		"type": "aws_iam_policy",
		"change": {"actions": ["create"], "after": {"name": "Workload", "policy": json.marshal({"Statement": [key_side]})}, "after_unknown": {}},
	}
	msgs := p.deny with input as fixture.plan([unnamed])
	fixture.has(sprintf("[PLAN-WLKEYALIAS-00] p.json: %s の名前から project と env を読めない", [address("workload")]), msgs)
}

test_violation_anchor_missing_or_ambiguous if {
	missing := p.deny with input as fixture.plan([policy_of("tabp-dev", "workload", [alias_side(dev), key_side])])
	fixture.has(sprintf("[PLAN-WLKEYALIAS-00] p.json: %s と同じ instance の2つ目の読み取りの policy に", [address("workload")]), missing)
	other := object.union(with_field(contact("tabp"), "Resource", "arn:aws:ssm:ap-northeast-1:222222222222:parameter/tabp/account-baseline/security-contact"), {"Sid": "Other"})
	ambiguous := messages_for([alias_side(dev), key_side], [other])
	fixture.has(sprintf("[PLAN-WLKEYALIAS-00] p.json: %s と同じ instance の2つ目の読み取りの policy に", [address("workload")]), ambiguous)
}

# 宣言に無い module の同じ名前の policy は見ない。
test_pass_undeclared_module_policy if {
	stray := {
		"address": "module.other.module.github_oidc.aws_iam_policy.workload",
		"type": "aws_iam_policy",
		"change": {"actions": ["create"], "after": {"name": "tabp-dev-ci-apply-workload", "policy": json.marshal({"Statement": [fixture.allow("kms:CreateAlias")]})}, "after_unknown": {}},
	}
	msgs := p.deny with input as fixture.plan([stray])
	count(msgs) == 0
}

# 形の合う文を残したまま、形の合う2つ目の文を足す（アカウントだけを変えた文も同じ形で通る）。許可先は1アカウントに限る。
test_violation_describe_second_statement_added if {
	other := object.union(describe, {"Sid": "Other"})
	msgs := messages_for([alias_side(dev), key_side], [describe, other])
	fixture.has(sprintf("[PLAN-WLKEYALIAS-04] p.json: %s と同じ instance の apply の role の policy に、自アカウントの外の鍵に kms:DescribeKey を許す文が 2 個あります", [address("workload")]), msgs)
	not fixture.has("[PLAN-WLKEYALIAS-04]", messages_for([alias_side(dev), key_side], [describe]))
}

# 欄を省いた ARN は、IAM が不足の欄を wildcard として扱うので、自アカウントの外の鍵に届く。
test_violation_describe_short_arn if {
	every r in ["arn:aws:kms", "arn:aws:kms:ap-northeast-1", "arn:aws:*"] {
		extra := {"Sid": "Extra", "Effect": "Allow", "Action": "kms:DescribeKey", "Resource": r}
		fixture.has(describe_message("workload_read_2", "Extra"), messages_for([alias_side(dev), key_side], [describe, extra]))
	}
}

# Sid の無い同じ内容の文が2つ在っても、2つと数える。
test_violation_describe_duplicate_without_sid if {
	twin := without(describe, "Sid")
	msgs := messages_for([alias_side(dev), key_side], [twin, twin])
	fixture.has(sprintf("[PLAN-WLKEYALIAS-04] p.json: %s と同じ instance の apply の role の policy に、自アカウントの外の鍵に kms:DescribeKey を許す文が 2 個あります", [address("workload")]), msgs)
}

# 自アカウントの鍵を NotResource で除いた文は、自アカウントの外の鍵に届く。
test_violation_describe_not_resource if {
	extra := {"Sid": "Extra", "Effect": "Allow", "Action": "kms:DescribeKey", "NotResource": keys}
	fixture.has(describe_message("workload_read_2", "Extra"), messages_for([alias_side(dev), key_side], [describe, extra]))
}

# 宣言の log_archive_account_id と、生成した文の組を照合する。
declared_messages(v, read_2) := msgs if {
	msgs := p.deny with data.policy_plan as decl_with(v) with input as fixture.plan([
		policy_of("tabp-dev", "workload", [alias_side(dev), key_side]),
		policy_of("tabp-dev", "workload_read_2", array.concat([contact("tabp")], read_2)),
	])
}

fixed_message := sprintf("[PLAN-WLKEYALIAS-05] p.json: %s の instance の宣言は log_archive_account_id が 222222222222 なので", [address("workload")])

null_message := sprintf("[PLAN-WLKEYALIAS-05] p.json: %s の instance の宣言は log_archive_account_id が null なので", [address("workload")])

test_violation_fixed_declaration_without_statement if {
	fixture.has(fixed_message, declared_messages("222222222222", []))
}

# 入力の ID と違う region の文は、所定の1文にならない。
test_violation_fixed_declaration_with_other_resource if {
	fixture.has(fixed_message, declared_messages("222222222222", [with_field(describe, "Resource", "arn:aws:kms:us-east-1:222222222222:key/*")]))
}

# Sid を替えても、中身の組が所定の1文なら通る（Sid の改名で検査から外れない）。
test_pass_fixed_declaration_with_renamed_sid if {
	count(declared_messages("222222222222", [object.union(describe, {"Sid": "Renamed"})])) == 0
	fixture.has(fixed_message, declared_messages("222222222222", [object.union(without(describe, "Condition"), {"Sid": "Renamed"})]))
}

test_violation_null_declaration_with_statement if {
	fixture.has(null_message, declared_messages(null, [describe]))
	fixture.has(null_message, declared_messages(null, [object.union(describe, {"Sid": "Renamed"})]))
	count(declared_messages(null, [])) == 0
}

test_violation_declaration_missing_or_malformed if {
	missing := p.deny with data.policy_plan as object.union(object.remove(data.policy_plan, ["deployment_identity"]), {"deployment_identity": object.remove(data.policy_plan.deployment_identity, ["log_archive_account_id"])}) with input as fixture.plan([
		policy_of("tabp-dev", "workload", [alias_side(dev), key_side]),
		policy_of("tabp-dev", "workload_read_2", [contact("tabp")]),
	])
	fixture.has(sprintf("[PLAN-WLKEYALIAS-05] p.json: %s の instance の宣言に log_archive_account_id がありません", [address("workload")]), missing)
	every v in ["12345", "", 222222222222, "22222222222a"] {
		fixture.has(sprintf("[PLAN-WLKEYALIAS-05] p.json: %s の instance の宣言の log_archive_account_id", [address("workload")]), declared_messages(v, []))
	}
}

# 読めない2つ目の読み取りの policy を0文と数えない。
test_violation_read_2_unreadable if {
	unreadable := {"address": address("workload_read_2"), "type": "aws_iam_policy", "change": {"actions": ["create"], "after": {"name": "tabp-dev-ci-apply-workload-read-2"}, "after_unknown": {"policy": true}}}
	msgs := p.deny with data.policy_plan as decl_with(null) with input as fixture.plan([policy_of("tabp-dev", "workload", [alias_side(dev), key_side]), unreadable])
	fixture.has(sprintf("[PLAN-WLKEYALIAS-05] p.json: %s と同じ instance の2つ目の読み取りの policy（-ci-apply-workload-read-2）が plan に無いか、文を読めません", [address("workload")]), msgs)
}

# 宣言に固定の ID と null の両方が無いと、その場合の検査が働かない。数えるのは、評価する instance（正規の instance と、root が
# 入力に在るメンバーの instance）の宣言だけ。
kind_member(v) := {"name": "m", "env": "log-archive", "state_backend": "module.state_backend_m.", "deployment_identity": "module.deployment_identity_m.", "deployment_identity_root": "di", "log_archive_account_id": v}

kind_decl(canonical, instances) := object.union(object.remove(decl_with(canonical), ["state_backend"]), {"state_backend": object.union(object.remove(data.policy_plan.state_backend, ["instances"]), {"instances": instances})})

kind_messages(canonical, instances, read_2) := msgs if {
	msgs := p.deny with data.policy_plan as kind_decl(canonical, instances) with input as [
		{"path": "sb.json", "contents": {"plan_format_version": "1.2", "resource_changes": []}},
		{"path": "di.json", "contents": {"plan_format_version": "1.2", "resource_changes": [
			policy_of("tabp-dev", "workload", [alias_side(dev), key_side]),
			policy_of("tabp-dev", "workload_read_2", array.concat([contact("tabp")], read_2)),
		]}},
	]
}

kind_message(want) := sprintf("[PLAN-WLKEYALIAS-06] di.json: 評価する instance（正規の instance と、root が入力に在る state_backend.instances）の宣言に、log_archive_account_id が %s のものがありません", [want])

test_violation_declaration_kind_absent if {
	fixture.has(kind_message("12桁のアカウント ID"), kind_messages(null, {"sb": [kind_member(null)]}, []))
	fixture.has(kind_message("null"), kind_messages("222222222222", {"sb": [kind_member("222222222222")]}, [describe]))
	not fixture.has("[PLAN-WLKEYALIAS-06]", kind_messages("222222222222", {"sb": [kind_member(null)]}, [describe]))
}

# 入力に無い root の宣言は数えない。固定の ID がそこにしか無ければ、固定の ID の場合の検査は働かないので落ちる。
test_violation_fixed_only_in_absent_root if {
	other := object.union(kind_member("222222222222"), {"name": "o", "deployment_identity": "module.deployment_identity_o.", "state_backend": "module.state_backend_o.", "deployment_identity_root": "absent"})
	fixture.has(kind_message("12桁のアカウント ID"), kind_messages(null, {"sb": [kind_member(null)], "elsewhere": [other]}, []))
}

# メンバーが1つも入力に無いときは数えない（plan.deployment_identity_instances の 00 が落とす）。
test_pass_kind_not_counted_without_members if {
	not fixture.has("[PLAN-WLKEYALIAS-06]", declared_messages(null, []))
}

# 文の形が合っても、Resource のアカウントが宣言の ID と違えば所定の1文にならない（使えるリテラルが2つなので、宣言を
# 111111111111 にし、222222222222 の文を置く）。
test_violation_fixed_declaration_other_account if {
	fixture.has(sprintf("[PLAN-WLKEYALIAS-05] p.json: %s の instance の宣言は log_archive_account_id が 111111111111 なので", [address("workload")]), declared_messages("111111111111", [describe]))
}

# 宣言の項は instance の root と名前の両方で引く。別の root の同じ名前の項と、同じ root の別の名前の項を、値を変えて置く。
entry(name, v) := {"name": name, "env": "dev", "state_backend": "module.s.", "deployment_identity": "module.d.", "log_archive_account_id": v}

test_pass_member_log_archive_by_root_and_name if {
	d := object.union(object.remove(data.policy_plan, ["state_backend"]), {"state_backend": object.union(object.remove(data.policy_plan.state_backend, ["instances"]), {"instances": {
		"a": [entry("x", "222222222222"), entry("y", "111111111111")],
		"b": [entry("x", null)],
	}})})
	lib.member_log_archive({"root": "a", "name": "x", "deployment_identity": "module.d."}) == ["declared", "222222222222"] with data.policy_plan as d
	lib.member_log_archive({"root": "a", "name": "y", "deployment_identity": "module.d."}) == ["declared", "111111111111"] with data.policy_plan as d
	lib.member_log_archive({"root": "b", "name": "x", "deployment_identity": "module.d."}) == ["declared", null] with data.policy_plan as d
}

# kms:RequestAlias を条件に持つ DescribeKey の文は、Resource が自アカウントの鍵でも log-archive の鍵の読み取りとして数える。
test_violation_null_declaration_with_own_account_request_alias if {
	own := object.union(with_field(describe, "Resource", "arn:aws:kms:ap-northeast-1:111111111111:key/*"), {"Sid": "Renamed"})
	fixture.has(null_message, declared_messages(null, [own]))
}

# 自アカウントの ID を宣言した instance（log-archive 自身）の所定の文は、宣言どおりの1文として通る。
test_pass_own_account_declaration_with_its_statement if {
	own := with_field(describe, "Resource", "arn:aws:kms:ap-northeast-1:111111111111:key/*")
	not fixture.has("[PLAN-WLKEYALIAS-05]", declared_messages("111111111111", [own]))
}

# 固定の ID に一致する文が2つあれば、所定の1文にならない。
test_violation_fixed_declaration_with_two_statements if {
	fixture.has(fixed_message, declared_messages("222222222222", [describe, describe]))
}

# JSON として読めても文を持たない policy は、読めたとみなさない。
test_violation_read_2_without_statements if {
	empty := {"address": address("workload_read_2"), "type": "aws_iam_policy", "change": {"actions": ["create"], "after": {"name": "tabp-dev-ci-apply-workload-read-2", "policy": "{}"}, "after_unknown": {}}}
	msgs := p.deny with data.policy_plan as decl_with(null) with input as fixture.plan([policy_of("tabp-dev", "workload", [alias_side(dev), key_side]), empty])
	fixture.has(sprintf("[PLAN-WLKEYALIAS-05] p.json: %s と同じ instance の2つ目の読み取りの policy（-ci-apply-workload-read-2）が plan に無いか、文を読めません", [address("workload")]), msgs)
}

# Statement が配列でない（1つの文の object）policy は、読めたとみなさない。
test_violation_read_2_single_statement_object if {
	single := {"address": address("workload_read_2"), "type": "aws_iam_policy", "change": {"actions": ["create"], "after": {"name": "tabp-dev-ci-apply-workload-read-2", "policy": json.marshal({"Statement": contact("tabp")})}, "after_unknown": {}}}
	msgs := p.deny with data.policy_plan as decl_with(null) with input as fixture.plan([policy_of("tabp-dev", "workload", [alias_side(dev), key_side]), single])
	fixture.has(sprintf("[PLAN-WLKEYALIAS-05] p.json: %s と同じ instance の2つ目の読み取りの policy（-ci-apply-workload-read-2）が plan に無いか、文を読めません", [address("workload")]), msgs)
}

# 同じ address の policy が2つの入力ファイルに在っても、文はファイルごとの instance に数え、互いに混ざらない。
test_pass_same_address_in_two_files_counted_per_file if {
	two := [
		{"path": "a.json", "contents": {"plan_format_version": "1.2", "resource_changes": [policy_of("tabp-dev", "workload", [alias_side(dev), key_side]), policy_of("tabp-dev", "workload_read_2", [contact("tabp"), describe])]}},
		{"path": "b.json", "contents": {"plan_format_version": "1.2", "resource_changes": [policy_of("tabp-dev", "workload", [alias_side(dev), key_side]), policy_of("tabp-dev", "workload_read_2", [contact("tabp")])]}},
	]
	msgs := p.deny with data.policy_plan as decl_with(null) with input as two
	fixture.has(sprintf("[PLAN-WLKEYALIAS-05] a.json: %s の instance の宣言は log_archive_account_id が null なので", [address("workload")]), msgs)
	not fixture.has("[PLAN-WLKEYALIAS-05] b.json:", msgs)
	not fixture.has("[PLAN-WLKEYALIAS-04]", msgs)
}

ops_ledger_aliases := {"Sid": "ManageOpsLedgerKeyAliases", "Effect": "Allow", "Action": alias_actions, "Resource": [alias_arn("ap-northeast-1", "tabp-log-archive-ops-ledger"), alias_arn("ap-northeast-1", "tabp-log-archive-ops-local"), alias_arn("ap-northeast-1", "tabp-log-archive-ops-ledger-access-log")]}

test_pass_ops_ledger_aliases_in_log_archive_workload_3 if {
	la := aliases("tabp-log-archive", ["audit", "audit-access-log"])
	count(messages_of("tabp-log-archive", [alias_side(la), key_side], [], [policy_of("tabp-log-archive", "workload_3", [ops_ledger_aliases])])) == 0
}

test_violation_ops_ledger_aliases_outside_their_place if {
	la := aliases("tabp-log-archive", ["audit", "audit-access-log"])
	every c in [
		["tabp-dev", dev, ops_ledger_aliases],
		["tabp-log-archive", la, with_field(ops_ledger_aliases, "Resource", [alias_arn("ap-northeast-1", "tabp-log-archive-ops-ledger")])],
		["tabp-log-archive", la, with_field(ops_ledger_aliases, "Resource", [alias_arn("ap-northeast-1", "tabp-log-archive-ops-ledger"), alias_arn("ap-northeast-1", "tabp-log-archive-ops-ledger-access-log")])],
		["tabp-log-archive", la, with_field(ops_ledger_aliases, "Resource", array.concat(ops_ledger_aliases.Resource, [alias_arn("ap-northeast-1", "tabp-log-archive-ops-local-x")]))],
		["tabp-log-archive", la, with_field(ops_ledger_aliases, "Resource", array.concat(ops_ledger_aliases.Resource, [alias_arn("ap-northeast-1", "tabp-log-archive-audit")]))],
		["tabp-log-archive", la, with_field(ops_ledger_aliases, "Condition", key_conditions)],
		["tabp-log-archive", la, with_field(ops_ledger_aliases, "Action", ["kms:CreateAlias"])],
	] {
		fixture.has(alias_message("workload_3", "ManageOpsLedgerKeyAliases"), messages_of(c[0], [alias_side(c[1]), key_side], [], [policy_of(c[0], "workload_3", [c[2]])]))
	}
}
