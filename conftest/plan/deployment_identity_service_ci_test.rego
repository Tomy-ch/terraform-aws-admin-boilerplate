package plan.deployment_identity_service_ci_test

import data.plan.deployment_identity_service_ci as p
import data.plan.fixture

state := "arn:aws:s3:::tabp-svc-dev-tfstate-111111111111-ap-northeast-1-an"

plan_bucket := "arn:aws:s3:::tabp-svc-dev-tfplan-111111111111-ap-northeast-1-an"

push_boundary := "arn:aws:iam::111111111111:policy/tabp-dev-ci-boundary-image-registry"

policy(k, statements) := fixture.doc("aws_iam_role_policy", sprintf("module.deployment_identity.module.github_oidc.aws_iam_role_policy.service[%q]", [k]), "policy", {"Statement": statements})

plan_statements := [
	{"Sid": "ListServiceState", "Effect": "Allow", "Action": "s3:ListBucket", "Resource": state},
	{"Sid": "ReadServiceState", "Effect": "Allow", "Action": "s3:GetObject", "Resource": [sprintf("%s/service/terraform.tfstate", [state])]},
	{"Sid": "WriteServicePlanOutput", "Effect": "Allow", "Action": "s3:PutObject", "Resource": [sprintf("%s/branch/*", [plan_bucket]), sprintf("%s/pr/*", [plan_bucket])]},
	{"Sid": "ReadServiceContractParameter", "Effect": "Allow", "Action": "ssm:GetParameter", "Resource": "arn:aws:ssm:ap-northeast-1:111111111111:parameter/tabp/deployment-identity/service-contract"},
	{"Sid": "GetServicePushRoles", "Effect": "Allow", "Action": "iam:GetRole", "Resource": "arn:aws:iam::111111111111:role/acmesvc-dev-ecr-publish-*"},
]

unlock_statements := [
	{"Sid": "ListServiceLock", "Effect": "Allow", "Action": "s3:ListBucket", "Resource": state, "Condition": {"StringEquals": {"s3:prefix": ["service/terraform.tfstate.tflock"]}}},
	{"Sid": "UnlockServiceState", "Effect": "Allow", "Action": ["s3:DeleteObject", "s3:GetObject"], "Resource": [sprintf("%s/service/terraform.tfstate.tflock", [state])]},
]

manage_push := {"Sid": "ManageServicePushRoles", "Effect": "Allow", "Action": ["iam:CreateRole", "iam:PutRolePermissionsBoundary", "iam:PutRolePolicy"], "Resource": "arn:aws:iam::111111111111:role/acmesvc-dev-ecr-publish-*", "Condition": {"StringEquals": {"iam:PermissionsBoundary": push_boundary}}}

role(k, after, unknown) := {
	"address": sprintf("module.deployment_identity.module.github_oidc.aws_iam_role.service[%q]", [k]),
	"type": "aws_iam_role",
	"change": {"actions": ["create"], "after": after, "after_unknown": unknown},
}

known_role(k) := role(k, {"permissions_boundary": sprintf("arn:aws:iam::111111111111:policy/tabp-dev-ci-service-%s-boundary", [k])}, {})

valid := [policy("plan", plan_statements), policy("unlock", unlock_statements), policy("resource", [manage_push])]

test_pass_valid if {
	count(p.deny) == 0 with input as fixture.plan(array.concat(valid, [known_role(k) | some k in ["plan", "backend", "resource", "unlock"]]))
}

test_pass_nothing_without_provisioning if {
	count(p.deny) == 0 with input as fixture.plan([])
}

# SCI-01
test_violation_plan_role_other_write if {
	every a in ["s3:DeleteObject", "s3:PutObjectAcl", "iam:CreateRole", "s3:*", "kms:Decrypt"] {
		bad := array.concat(plan_statements, [{"Effect": "Allow", "Action": a, "Resource": plan_bucket}])
		fixture.has("[PLAN-SCI-01] p.json:", p.deny) with input as fixture.plan([policy("plan", bad)])
	}
}

test_violation_plan_output_outside_bucket if {
	every res in [sprintf("%s/*", [state]), sprintf("%s/branch/*", [state]), "*", plan_bucket, sprintf("%s/*", [plan_bucket]), "arn:aws:s3:::tabp-dev-tfplan-111111111111-ap-northeast-1-an/pr/*"] {
		bad := [{"Effect": "Allow", "Action": "s3:PutObject", "Resource": res}]
		fixture.has("[PLAN-SCI-01] p.json: module.deployment_identity.module.github_oidc.aws_iam_role_policy.service[\"plan\"] の s3:PutObject の Resource", p.deny) with input as fixture.plan([policy("plan", bad)])
	}
}

test_violation_plan_output_not_resource if {
	bad := [{"Effect": "Allow", "Action": "s3:PutObject", "NotResource": sprintf("%s/x", [state])}]
	fixture.has("[PLAN-SCI-01]", p.deny) with input as fixture.plan([policy("plan", bad)])
}

# SCI-02
test_violation_unlock_shapes if {
	every bad in [
		[unlock_statements[0], object.union(unlock_statements[1], {"Action": ["s3:DeleteObject", "s3:GetObject", "s3:PutObject"]})],
		[unlock_statements[0], object.union(unlock_statements[1], {"Resource": [sprintf("%s/service/terraform.tfstate", [state])]})],
		[unlock_statements[0], object.union(unlock_statements[1], {"Resource": [sprintf("%s/*.tflock", [state])]})],
		[object.remove(unlock_statements[0], ["Condition"]), unlock_statements[1]],
		[object.union(unlock_statements[0], {"Condition": {"StringLike": {"s3:prefix": ["*"]}}}), unlock_statements[1]],
		[object.union(unlock_statements[0], {"Resource": plan_bucket}), unlock_statements[1]],
		[object.union(unlock_statements[0], {"Condition": {"StringEquals": {"s3:prefix": []}}}), unlock_statements[1]],
	] {
		fixture.has("[PLAN-SCI-02]", p.deny) with input as fixture.plan([policy("unlock", bad)])
	}
}

test_violation_unlock_missing_or_doubled_shape if {
	every bad in [[unlock_statements[0]], [unlock_statements[1]], array.concat(unlock_statements, [unlock_statements[1]])] {
		fixture.has("[PLAN-SCI-02] p.json: module.deployment_identity.module.github_oidc.aws_iam_role_policy.service[\"unlock\"] に", p.deny) with input as fixture.plan([policy("unlock", bad)])
	}
}

# SCI-03（用途ごとの boundary の強制の形）
test_violation_role_write_without_boundary_condition if {
	fixture.has("[PLAN-SCI-03]", p.deny) with input as fixture.plan([policy("resource", [object.remove(manage_push, ["Condition"])])])
}

test_violation_role_write_other_boundary if {
	every b in ["arn:aws:iam::111111111111:policy/tabp-dev-ci-service-resource-boundary", "arn:aws:iam::111111111111:policy/tabp-dev-ci-boundary-image-registry-api", "arn:aws:iam::111111111111:policy/*", [push_boundary]] {
		bad := object.union(manage_push, {"Condition": {"StringEquals": {"iam:PermissionsBoundary": b}}})
		fixture.has("[PLAN-SCI-03]", p.deny) with input as fixture.plan([policy("resource", [bad])])
	}
}

test_violation_boundary_removal_or_policy_change if {
	every a in ["iam:DeleteRolePermissionsBoundary", "iam:CreatePolicyVersion", "iam:SetDefaultPolicyVersion", "iam:AttachRolePolicy", "iam:PassRole", "iam:*"] {
		bad := object.union(manage_push, {"Action": [a]})
		fixture.has("[PLAN-SCI-03] p.json: module.deployment_identity.module.github_oidc.aws_iam_role_policy.service[\"resource\"] が", p.deny) with input as fixture.plan([policy("resource", [bad])])
	}
}

test_violation_role_write_outside_resource_role if {
	every k in ["plan", "backend", "unlock"] {
		fixture.has(sprintf("[PLAN-SCI-03] p.json: module.deployment_identity.module.github_oidc.aws_iam_role_policy.service[%q]", [k]), p.deny) with input as fixture.plan([policy(k, [manage_push])])
	}
}

test_violation_role_write_extra_condition if {
	bad := object.union(manage_push, {"Condition": {"StringEquals": {"iam:PermissionsBoundary": push_boundary}, "StringLike": {"aws:PrincipalTag/x": "*"}}})
	fixture.has("[PLAN-SCI-03]", p.deny) with input as fixture.plan([policy("resource", [bad])])
}

# SCI-04
test_violation_boundary_not_attached if {
	every after in [{}, {"permissions_boundary": null}, {"permissions_boundary": "arn:aws:iam::111111111111:policy/tabp-dev-ci-service-plan-boundary"}, {"permissions_boundary": push_boundary}] {
		fixture.has("[PLAN-SCI-04] p.json: module.deployment_identity.module.github_oidc.aws_iam_role.service[\"unlock\"]", p.deny) with input as fixture.plan([role("unlock", after, {})])
	}
}

test_pass_unknown_boundary_created_together if {
	b := {"address": "module.deployment_identity.module.github_oidc.aws_iam_policy.service_boundary[\"unlock\"]", "type": "aws_iam_policy", "change": {"actions": ["create"], "after": {}, "after_unknown": {"arn": true}}}
	count(p.deny) == 0 with input as fixture.plan([role("unlock", {}, {"permissions_boundary": true}), b])
}

test_violation_unknown_boundary_of_other_role if {
	b := {"address": "module.deployment_identity.module.github_oidc.aws_iam_policy.service_boundary[\"plan\"]", "type": "aws_iam_policy", "change": {"actions": ["create"], "after": {}, "after_unknown": {"arn": true}}}
	fixture.has("[PLAN-SCI-04]", p.deny) with input as fixture.plan([role("unlock", {}, {"permissions_boundary": true}), b])
}

test_violation_role_write_wildcard_action if {
	bad := object.union(manage_push, {"Action": ["iam:Update*"]})
	fixture.has("[PLAN-SCI-03]", p.deny) with input as fixture.plan([policy("resource", [bad])])
}

test_violation_unknown_boundary_not_created if {
	b := {"address": "module.deployment_identity.module.github_oidc.aws_iam_policy.service_boundary[\"unlock\"]", "type": "aws_iam_policy", "change": {"actions": ["update"], "after": {}, "after_unknown": {}}}
	fixture.has("[PLAN-SCI-04]", p.deny) with input as fixture.plan([role("unlock", {}, {"permissions_boundary": true}), b])
}

# SCI-05
ram(arn) := {"address": "module.deployment_identity.aws_ram_resource_association.x", "type": "aws_ram_resource_association", "change": {"actions": ["create"], "after": {"resource_arn": arn}, "after_unknown": {}}}

test_violation_contract_parameter_shared if {
	fixture.has("[PLAN-SCI-05]", p.deny) with input as fixture.plan([ram("arn:aws:ssm:ap-northeast-1:111111111111:parameter/tabp/deployment-identity/service-contract")])
}

test_pass_account_ids_shared if {
	count(p.deny) == 0 with input as fixture.plan([ram("arn:aws:ssm:ap-northeast-1:111111111111:parameter/tabp/organization-baseline/account-ids")])
}

# SCI-06
test_violation_backend_role_other_action if {
	every a in ["ecr:CreateRepository", "iam:GetRole", "s3:PutBucketPolicy", "kms:Decrypt"] {
		fixture.has("[PLAN-SCI-06] p.json: module.deployment_identity.module.github_oidc.aws_iam_role_policy.service[\"backend\"]", p.deny) with input as fixture.plan([policy("backend", [{"Effect": "Allow", "Action": a, "Resource": "*"}])])
	}
}

test_pass_backend_role_actions if {
	ok := [{"Effect": "Allow", "Action": ["s3:GetObject", "s3:PutObject", "s3:DeleteObject", "s3:ListBucket", "ssm:GetParameter"], "Resource": state}]
	count(p.deny) == 0 with input as fixture.plan([policy("backend", ok)])
}

test_violation_resource_role_object_or_crypto if {
	every a in ["s3:GetObject", "s3:PutObject", "s3:*", "kms:Decrypt", "kms:GenerateDataKey", "kms:ReEncrypt*"] {
		fixture.has("[PLAN-SCI-06] p.json: module.deployment_identity.module.github_oidc.aws_iam_role_policy.service[\"resource\"]", p.deny) with input as fixture.plan([policy("resource", [{"Effect": "Allow", "Action": a, "Resource": "*"}])])
	}
}

# SCI-07
own_deny := {"Effect": "Deny", "Action": "*", "Resource": [
	"arn:aws:s3:::tabp-dev-tfstate-111111111111-ap-northeast-1-an*",
	"arn:aws:s3:::tabp-dev-tfplan-111111111111-ap-northeast-1-an*",
	"arn:aws:s3:::tabp-dev-tfapply-111111111111-ap-northeast-1-an*",
	"arn:aws:iam::111111111111:role/tabp-dev-ci-*",
	"arn:aws:iam::111111111111:policy/tabp-dev-ci-*",
]}

governance_deny := {"Effect": "Deny", "Action": ["organizations:*", "sts:AssumeRoot", "iam:DeleteRolePermissionsBoundary"], "Resource": "*"}

boundary(k, statements) := fixture.doc("aws_iam_policy", sprintf("module.deployment_identity.module.github_oidc.aws_iam_policy.service_boundary[%q]", [k]), "policy", {"Statement": statements})

test_pass_boundary_denies if {
	count(p.deny) == 0 with input as fixture.plan([boundary("plan", [{"Effect": "Allow", "Action": "s3:GetObject", "Resource": state}, own_deny, governance_deny])])
}

test_violation_boundary_missing_own_bucket_deny if {
	every i in numbers.range(0, 4) {
		res := [x | some j, x in own_deny.Resource; j != i]
		fixture.has("[PLAN-SCI-07] p.json:", p.deny) with input as fixture.plan([boundary("plan", [object.union(own_deny, {"Resource": res}), governance_deny])])
	}
}

test_violation_boundary_deny_points_at_service_buckets if {
	svc := [replace(x, "tabp-dev-", "tabp-svc-dev-") | some x in own_deny.Resource]
	fixture.has("[PLAN-SCI-07]", p.deny) with input as fixture.plan([boundary("plan", [object.union(own_deny, {"Resource": svc}), governance_deny])])
}

test_violation_boundary_deny_conditioned_or_narrowed if {
	every d in [object.union(own_deny, {"Condition": {"Bool": {"aws:ViaAWSService": "false"}}}), object.union(own_deny, {"Action": "s3:*"})] {
		fixture.has("[PLAN-SCI-07]", p.deny) with input as fixture.plan([boundary("plan", [d, governance_deny])])
	}
}

test_violation_boundary_missing_governance_deny if {
	every a in ["organizations:*", "sts:AssumeRoot", "iam:DeleteRolePermissionsBoundary"] {
		g := object.union(governance_deny, {"Action": [x | some x in governance_deny.Action; x != a]})
		fixture.has("[PLAN-SCI-07]", p.deny) with input as fixture.plan([boundary("unlock", [own_deny, g])])
	}
}
