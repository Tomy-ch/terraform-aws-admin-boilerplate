package plan.deployment_identity_account_ids_share_test

import data.plan.deployment_identity_account_ids_share as p
import data.plan.fixture

share := "arn:aws:ram:ap-northeast-1:111111111111:resource-share/*"

create := {"Sid": "CreateAccountIdsShare", "Effect": "Allow", "Action": "ram:CreateResourceShare", "Resource": [share], "Condition": {"Bool": {"ram:RequestedAllowsExternalPrincipals": "false"}}}

manage := {
	"Sid": "ManageAccountIdsShare",
	"Effect": "Allow",
	"Action": ["ram:AssociateResourceShare", "ram:DeleteResourceShare", "ram:DisassociateResourceShare", "ram:TagResource", "ram:UntagResource", "ram:UpdateResourceShare"],
	"Resource": [share],
	"Condition": {"StringEquals": {"ram:ResourceShareName": "tabp-account-ids"}},
}

read := {"Sid": "ReadAccountIdsShare", "Effect": "Allow", "Action": "ram:ListResourceSharePermissions", "Resource": [share], "Condition": {"StringEquals": {"ram:ResourceShareName": "tabp-account-ids"}}}

policy(name, statements) := {
	"address": sprintf("module.deployment_identity.module.github_oidc.aws_iam_policy.%s[0]", [name]),
	"type": "aws_iam_policy",
	"change": {"actions": ["create"], "after": {"name": sprintf("tabp-admin-ci-%s", [name]), "policy": json.marshal({"Statement": statements})}, "after_unknown": {}},
}

messages_for(manage_statements, read_statements) := msgs if {
	msgs := p.deny with input as fixture.plan([policy("governance", manage_statements), policy("governance-read", read_statements)])
}

test_pass_three_shapes if {
	count(messages_for([create, manage], [read])) == 0
}

test_pass_no_share_statements if {
	count(messages_for([fixture.allow("s3:GetObject")], [])) == 0
}

test_violation_create_condition if {
	every c in [
		object.remove(create, ["Condition"]),
		object.union(object.remove(create, ["Condition"]), {"Condition": {"BoolIfExists": {"ram:RequestedAllowsExternalPrincipals": "false"}}}),
		object.union(object.remove(create, ["Condition"]), {"Condition": {"Bool": {"ram:RequestedAllowsExternalPrincipals": "true"}}}),
		object.union(object.remove(create, ["Resource"]), {"Resource": "*"}),
	] {
		fixture.has("[PLAN-RAMSHARE-01] p.json: module.deployment_identity.module.github_oidc.aws_iam_policy.governance[0] の Allow の文（Sid CreateAccountIdsShare）", messages_for([c, manage], [read]))
	}
}

test_violation_name_condition if {
	every c in [
		object.remove(manage, ["Condition"]),
		object.union(object.remove(manage, ["Condition"]), {"Condition": {"StringEquals": {"ram:ResourceShareName": "other-account-ids"}}}),
		object.union(object.remove(manage, ["Condition"]), {"Condition": {"StringLike": {"ram:ResourceShareName": "tabp-*"}}}),
		object.union(object.remove(manage, ["Resource"]), {"Resource": "arn:aws:ram:*:111111111111:resource-share/*"}),
		object.union(object.remove(manage, ["Action"]), {"Action": array.concat(manage.Action, ["ram:CreateResourceShare"])}),
	] {
		fixture.has("[PLAN-RAMSHARE-01] p.json: module.deployment_identity.module.github_oidc.aws_iam_policy.governance[0] の Allow の文（Sid ManageAccountIdsShare）", messages_for([create, c], [read]))
	}
	fixture.has("[PLAN-RAMSHARE-01] p.json: module.deployment_identity.module.github_oidc.aws_iam_policy.governance-read[0] の Allow の文（Sid ReadAccountIdsShare）", messages_for([create, manage], [object.remove(read, ["Condition"])]))
}

# 正しい3文を残したまま、同じ Action を条件なしで許す別の文を足す。wildcard の Action も同じ。
test_violation_unconditioned_extra_statement if {
	every x in [
		{"Sid": "Extra", "Effect": "Allow", "Action": "ram:UpdateResourceShare", "Resource": share},
		{"Sid": "Extra", "Effect": "Allow", "Action": "ram:*ResourceShare", "Resource": share},
		{"Sid": "Extra", "Effect": "Allow", "Action": "ram:CreateResourceShare", "Resource": "*"},
	] {
		fixture.has("[PLAN-RAMSHARE-01] p.json: module.deployment_identity.module.github_oidc.aws_iam_policy.governance[0] の Allow の文（Sid Extra）", messages_for([create, manage, x], [read]))
	}
}

test_violation_shape_missing if {
	fixture.has("[PLAN-RAMSHARE-02] p.json: 共有の文に、create の形の文がありません", messages_for([manage], [read]))
	fixture.has("[PLAN-RAMSHARE-02] p.json: 共有の文に、read の形の文がありません", messages_for([create, manage], []))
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

# Deny の文は見ない。
test_pass_deny_not_counted if {
	count(messages_for([create, manage, {"Effect": "Deny", "Action": "ram:*", "Resource": "*"}], [read])) == 0
}
