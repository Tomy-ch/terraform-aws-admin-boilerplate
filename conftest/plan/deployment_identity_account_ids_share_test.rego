package plan.deployment_identity_account_ids_share_test

import data.plan.deployment_identity_account_ids_share as p
import data.plan.fixture

share := "arn:aws:ram:ap-northeast-1:111111111111:resource-share/*"

parameter(project) := sprintf("arn:aws:ssm:ap-northeast-1:111111111111:parameter/%s/organization-baseline/account-ids", [project])

manage_parameter(project) := {"Sid": "ManageAccountIdsParameter", "Effect": "Allow", "Action": ["ssm:PutParameter"], "Resource": parameter(project)}

read_parameter(project) := {"Sid": "ReadAccountIdsParameter", "Effect": "Allow", "Action": ["ssm:GetParameter"], "Resource": parameter(project)}

create := {"Sid": "CreateAccountIdsShare", "Effect": "Allow", "Action": "ram:CreateResourceShare", "Resource": [share], "Condition": {"Bool": {"ram:RequestedAllowsExternalPrincipals": "false"}}}

manage_with(name) := {
	"Sid": "ManageAccountIdsShare",
	"Effect": "Allow",
	"Action": ["ram:AssociateResourceShare", "ram:DeleteResourceShare", "ram:DisassociateResourceShare", "ram:TagResource", "ram:UntagResource", "ram:UpdateResourceShare"],
	"Resource": [share],
	"Condition": {"StringEquals": {"ram:ResourceShareName": name}},
}

read_with(name) := {"Sid": "ReadAccountIdsShare", "Effect": "Allow", "Action": "ram:ListResourceSharePermissions", "Resource": [share], "Condition": {"StringEquals": {"ram:ResourceShareName": name}}}

manage := manage_with("tabp-account-ids")

read := read_with("tabp-account-ids")

address(kind) := sprintf("module.deployment_identity.module.github_oidc.aws_iam_policy.%s[0]", [kind])

policy_of(project, kind, statements) := {
	"address": address(kind),
	"type": "aws_iam_policy",
	"change": {"actions": ["create"], "after": {"name": sprintf("%s-admin-ci-%s", [project, replace(kind, "_", "-")]), "policy": json.marshal({"Statement": statements})}, "after_unknown": {}},
}

# 統制の policy と読み取りの policy。基準の parameter の文は両方に置く（policies.tf と同じ）。
messages_of(project, governance, governance_read) := msgs if {
	msgs := p.deny with input as fixture.plan([
		policy_of(project, "governance", array.concat([manage_parameter(project)], governance)),
		policy_of(project, "governance_read", array.concat([read_parameter(project)], governance_read)),
	])
}

messages_for(governance, governance_read) := messages_of("tabp", governance, governance_read)

governance_message(sid) := sprintf("[PLAN-RAMSHARE-01] p.json: %s の Allow の文（Sid %s）", [address("governance"), sid])

read_message(sid) := sprintf("[PLAN-RAMSHARE-01] p.json: %s の Allow の文（Sid %s）", [address("governance_read"), sid])

without(s, key) := object.remove(s, [key])

with_field(s, key, value) := object.union(without(s, key), {key: value})

test_pass_three_shapes if {
	count(messages_for([create, manage], [read])) == 0
}

# 名前の project は policy の名前から読む。別の project でも同じ形で通る。
test_pass_other_project if {
	count(messages_of("t4bp", [create, manage_with("t4bp-account-ids")], [read_with("t4bp-account-ids")])) == 0
}

# 統制の policy が無い入力（メンバーの env）は、共有の文を求めない。
test_pass_member_without_governance if {
	msgs := p.deny with input as fixture.plan([policy_of("tabp", "workload", [fixture.allow("s3:GetObject")])])
	count(msgs) == 0
}

test_violation_create_condition if {
	every c in [
		without(create, "Condition"),
		with_field(create, "Condition", {"BoolIfExists": {"ram:RequestedAllowsExternalPrincipals": "false"}}),
		with_field(create, "Condition", {"Bool": {"ram:RequestedAllowsExternalPrincipals": "true"}}),
		with_field(create, "Resource", "*"),
	] {
		fixture.has(governance_message("CreateAccountIdsShare"), messages_for([c, manage], [read]))
	}
}

test_violation_name_condition if {
	every c in [
		without(manage, "Condition"),
		manage_with("other-account-ids"),
		with_field(manage, "Condition", {"StringLike": {"ram:ResourceShareName": "tabp-account-ids"}}),
		with_field(manage, "Action", array.concat(manage.Action, ["ram:CreateResourceShare"])),
	] {
		fixture.has(governance_message("ManageAccountIdsShare"), messages_for([create, c], [read]))
	}
	every c in [without(read, "Condition"), read_with("other-account-ids")] {
		fixture.has(read_message("ReadAccountIdsShare"), messages_for([create, manage], [c]))
	}
}

# Resource の region だけ、アカウントだけを変えると、基準の parameter の ARN から組んだ共有の ARN と一致しない。
test_violation_resource_region_or_account if {
	every r in [
		"arn:aws:ram:us-east-1:111111111111:resource-share/*",
		"arn:aws:ram:ap-northeast-1:222222222222:resource-share/*",
		"arn:aws:ram:*:111111111111:resource-share/*",
	] {
		fixture.has(read_message("ReadAccountIdsShare"), messages_for([create, manage], [with_field(read, "Resource", [r])]))
	}
}

# 文を別の policy へ移す。読み取りの policy は plan の role にも付く。
test_violation_statement_moved if {
	moved := messages_for([manage], [read, create])
	fixture.has(read_message("CreateAccountIdsShare"), moved)
	fixture.has(sprintf("[PLAN-RAMSHARE-02] p.json: %s に、共有の create の形の文がありません", [address("governance")]), moved)
	fixture.has(governance_message("ReadAccountIdsShare"), messages_for([create, manage, read], []))
}

# 正しい3文を残したまま、同じ Action を条件なしで許す別の文を足す。Sid と Condition のほかは正しい文と同じ。
test_violation_unconditioned_extra_statement if {
	every x in [
		without(object.union(create, {"Sid": "Extra"}), "Condition"),
		without(object.union(manage, {"Sid": "Extra"}), "Condition"),
		with_field(object.union(create, {"Sid": "Extra"}), "Action", "ram:*ResourceShare"),
	] {
		fixture.has(governance_message("Extra"), messages_for([create, manage, x], [read]))
	}
}

# 共有の文が0件の統制の policy は、3つの形を求めて落ちる。
test_violation_all_shapes_missing if {
	msgs := messages_for([], [])
	every want in [["governance", "create"], ["governance", "manage"], ["governance_read", "read"]] {
		fixture.has(sprintf("[PLAN-RAMSHARE-02] p.json: %s に、共有の %s の形の文がありません", [address(want[0]), want[1]]), msgs)
	}
}

test_violation_project_unreadable if {
	unnamed := {
		"address": "module.x.aws_iam_policy.this",
		"type": "aws_iam_policy",
		"change": {"actions": ["create"], "after": {"name": "Governance", "policy": json.marshal({"Statement": [create]})}, "after_unknown": {}},
	}
	msgs := p.deny with input as fixture.plan([unnamed])
	fixture.has("[PLAN-RAMSHARE-00] p.json: module.x.aws_iam_policy.this の名前から project を読めない", msgs)
}

test_violation_anchor_missing if {
	msgs := p.deny with input as fixture.plan([policy_of("tabp", "governance", [create, manage])])
	fixture.has(sprintf("[PLAN-RAMSHARE-00] p.json: %s に、共有の ARN を組む基準", [address("governance")]), msgs)
}

# Deny の文は見ない。
test_pass_deny_not_counted if {
	count(messages_for([create, manage, {"Effect": "Deny", "Action": "ram:*", "Resource": "*"}], [read])) == 0
}

# partition と region の書式によらず、基準の parameter の ARN から共有の ARN を組む。
test_pass_other_partition_and_region if {
	eusc_parameter := "arn:aws-eusc:ssm:eusc-de-east-1:111111111111:parameter/tabp/organization-baseline/account-ids"
	eusc_share := "arn:aws-eusc:ram:eusc-de-east-1:111111111111:resource-share/*"
	msgs := p.deny with input as fixture.plan([
		policy_of("tabp", "governance", [
			with_field(manage_parameter("tabp"), "Resource", eusc_parameter),
			with_field(create, "Resource", [eusc_share]),
			with_field(manage, "Resource", [eusc_share]),
		]),
		policy_of("tabp", "governance_read", [with_field(read_parameter("tabp"), "Resource", eusc_parameter), with_field(read, "Resource", [eusc_share])]),
	])
	count(msgs) == 0
}

# 基準の parameter の ARN が2つ在るときは、共有の ARN と一致するものを選ばずに落とす。
test_violation_anchor_ambiguous if {
	other := with_field(manage_parameter("tabp"), "Resource", "arn:aws:ssm:ap-northeast-1:222222222222:parameter/tabp/organization-baseline/account-ids")
	msgs := p.deny with input as fixture.plan([
		policy_of("tabp", "governance", [manage_parameter("tabp"), object.union(other, {"Sid": "Other"}), create, manage]),
		policy_of("tabp", "governance_read", [read_parameter("tabp"), read]),
	])
	fixture.has(sprintf("[PLAN-RAMSHARE-00] p.json: %s に、共有の ARN を組む基準", [address("governance")]), msgs)
}

# 宣言に無い module の同じ名前の policy は、置き場の形を求めない。
test_pass_undeclared_module_policy if {
	stray := {
		"address": "module.other.module.github_oidc.aws_iam_policy.governance[0]",
		"type": "aws_iam_policy",
		"change": {"actions": ["create"], "after": {"name": "tabp-admin-ci-governance", "policy": json.marshal({"Statement": [fixture.allow("s3:GetObject")]})}, "after_unknown": {}},
	}
	msgs := p.deny with input as fixture.plan([stray])
	count(msgs) == 0
}
