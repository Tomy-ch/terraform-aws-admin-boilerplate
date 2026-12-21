package plan.deployment_identity_service_ci_test

import data.plan.deployment_identity_service_ci as p
import data.plan.fixture

state := "arn:aws:s3:::tabp-svc-dev-tfstate-111111111111-ap-northeast-1-an"

plan_bucket := "arn:aws:s3:::tabp-svc-dev-tfplan-111111111111-ap-northeast-1-an"

apply_bucket := "arn:aws:s3:::tabp-svc-dev-tfapply-111111111111-ap-northeast-1-an"

contract := "arn:aws:ssm:ap-northeast-1:111111111111:parameter/tabp/deployment-identity/service-contract"

push_boundary := "arn:aws:iam::111111111111:policy/tabp-dev-ci-boundary-image-registry"

lock := sprintf("%s/service/terraform.tfstate.tflock", [state])

named(d, name) := json.patch(d, [{"op": "add", "path": "/change/after/name", "value": name}])

policy_named(k, name, statements) := named(fixture.doc("aws_iam_role_policy", sprintf("module.deployment_identity.module.github_oidc.aws_iam_role_policy.service[%q]", [k]), "policy", {"Statement": statements}), name)

policy(k, statements) := policy_named(k, sprintf("tabp-dev-ci-service-%s", [k]), statements)

plan_statements := [
	{"Sid": "ListServiceState", "Effect": "Allow", "Action": "s3:ListBucket", "Resource": state},
	{"Sid": "ReadServiceState", "Effect": "Allow", "Action": "s3:GetObject", "Resource": [sprintf("%s/service/terraform.tfstate", [state])]},
	{"Sid": "WriteServicePlanOutput", "Effect": "Allow", "Action": "s3:PutObject", "Resource": [sprintf("%s/branch/*", [plan_bucket]), sprintf("%s/pr/*", [plan_bucket])]},
	{"Sid": "ReadServiceContractParameter", "Effect": "Allow", "Action": "ssm:GetParameter", "Resource": contract},
	{"Sid": "GetServicePushRoles", "Effect": "Allow", "Action": "iam:GetRole", "Resource": "arn:aws:iam::111111111111:role/acmesvc-dev-ecr-publish-*"},
]

backend_statements := [
	{"Sid": "ListServiceState", "Effect": "Allow", "Action": "s3:ListBucket", "Resource": state},
	{"Sid": "WriteServiceState", "Effect": "Allow", "Action": ["s3:GetObject", "s3:PutObject"], "Resource": [sprintf("%s/service/terraform.tfstate", [state]), lock]},
	{"Sid": "DeleteServiceLock", "Effect": "Allow", "Action": "s3:DeleteObject", "Resource": [lock]},
	{"Sid": "WriteServiceApplyOutput", "Effect": "Allow", "Action": "s3:PutObject", "Resource": sprintf("%s/apply/*", [apply_bucket])},
	{"Sid": "ReadServiceContractParameter", "Effect": "Allow", "Action": "ssm:GetParameter", "Resource": contract},
]

unlock_statements := [
	{"Sid": "ListServiceLock", "Effect": "Allow", "Action": "s3:ListBucket", "Resource": state, "Condition": {"StringEquals": {"s3:prefix": ["service/terraform.tfstate.tflock"]}}},
	{"Sid": "UnlockServiceState", "Effect": "Allow", "Action": ["s3:DeleteObject", "s3:GetObject"], "Resource": [lock]},
]

manage_push := {"Sid": "ManageServicePushRoles", "Effect": "Allow", "Action": ["iam:CreateRole", "iam:PutRolePermissionsBoundary", "iam:PutRolePolicy"], "Resource": "arn:aws:iam::111111111111:role/acmesvc-dev-ecr-publish-*", "Condition": {"StringEquals": {"iam:PermissionsBoundary": push_boundary}}}

role(k, after, unknown) := {
	"address": sprintf("module.deployment_identity.module.github_oidc.aws_iam_role.service[%q]", [k]),
	"type": "aws_iam_role",
	"change": {"actions": ["create"], "after": object.union({"name": sprintf("tabp-dev-ci-service-%s", [k])}, after), "after_unknown": unknown},
}

known_role(k) := role(k, {"permissions_boundary": sprintf("arn:aws:iam::111111111111:policy/tabp-dev-ci-service-%s-boundary", [k])}, {})

own_refusal := {"Effect": "Deny", "Action": "*", "Resource": [
	"arn:aws:s3:::tabp-dev-tfstate-111111111111-ap-northeast-1-an*",
	"arn:aws:s3:::tabp-dev-tfplan-111111111111-ap-northeast-1-an*",
	"arn:aws:s3:::tabp-dev-tfapply-111111111111-ap-northeast-1-an*",
	"arn:aws:kms:ap-northeast-1:111111111111:key/1111aaaa-12ab-34cd-56ef-1234567890ab",
	"arn:aws:kms:ap-northeast-1:111111111111:key/2222bbbb-12ab-34cd-56ef-1234567890ab",
	"arn:aws:iam::111111111111:role/tabp-dev-ci-*",
	"arn:aws:iam::111111111111:policy/tabp-dev-ci-*",
]}

governance_refusal := {"Effect": "Deny", "Action": ["organizations:*", "sts:AssumeRoot", "iam:DeleteRolePermissionsBoundary"], "Resource": "*"}

boundary_named(k, name, statements) := named(fixture.doc("aws_iam_policy", sprintf("module.deployment_identity.module.github_oidc.aws_iam_policy.service_boundary[%q]", [k]), "policy", {"Statement": statements}), name)

boundary(k, statements) := boundary_named(k, sprintf("tabp-dev-ci-service-%s-boundary", [k]), statements)

valid := array.concat(
	[
		policy("plan", plan_statements), policy("backend", backend_statements), policy("unlock", unlock_statements), policy("resource", [manage_push]),
		boundary("plan", [{"Effect": "Allow", "Action": "s3:GetObject", "Resource": state}, own_refusal, governance_refusal]),
	],
	[known_role(k) | some k in ["plan", "backend", "resource", "unlock"]],
)

test_pass_valid if {
	count(p.deny) == 0 with input as fixture.plan(valid)
}

test_pass_nothing_without_provisioning if {
	count(p.deny) == 0 with input as fixture.plan([])
}

# SCI-00
test_violation_name_unresolved if {
	every name in ["x", "tabp-dev-ci-plan", "tabp-dev-ci-service-plan-extra"] {
		fixture.has("[PLAN-SCI-00]", p.deny) with input as fixture.plan([policy_named("plan", name, plan_statements)])
	}
	fixture.has("[PLAN-SCI-00]", p.deny) with input as fixture.plan([boundary_named("plan", "x", [own_refusal, governance_refusal])])
	fixture.has("[PLAN-SCI-00]", p.deny) with input as fixture.plan([role("plan", {"name": "x", "permissions_boundary": "arn:aws:iam::111111111111:policy/tabp-dev-ci-service-plan-boundary"}, {})])
}

# SCI-01
test_violation_plan_role_other_write if {
	every a in ["s3:DeleteObject", "s3:PutObjectAcl", "s3:*", "s3:Get*", "kms:Decrypt"] {
		bad := array.concat(plan_statements, [{"Effect": "Allow", "Action": a, "Resource": plan_bucket}])
		fixture.has("[PLAN-SCI-01] p.json:", p.deny) with input as fixture.plan([policy("plan", bad)])
	}
}

test_violation_plan_output_outside_contract if {
	every res in [
		sprintf("%s/*", [state]), sprintf("%s/branch/*", [state]), "*", plan_bucket, sprintf("%s/*", [plan_bucket]),
		sprintf("%s/apply/*", [plan_bucket]), "arn:aws:s3:::tabp-dev-tfplan-111111111111-ap-northeast-1-an/pr/*",
		"arn:aws:s3:::tabp-svc-prd-tfplan-111111111111-ap-northeast-1-an/pr/*",
	] {
		bad := array.concat(plan_statements, [{"Effect": "Allow", "Action": "s3:PutObject", "Resource": res}])
		fixture.has("[PLAN-SCI-01] p.json: module.deployment_identity.module.github_oidc.aws_iam_role_policy.service[\"plan\"] の s3:PutObject の Resource", p.deny) with input as fixture.plan([policy("plan", bad)])
	}
}

test_violation_plan_output_no_resource if {
	fixture.has("[PLAN-SCI-01]", p.deny) with input as fixture.plan([policy("plan", [{"Effect": "Allow", "Action": "s3:PutObject"}])])
}

# SCI-08
test_violation_not_action_or_not_resource if {
	every s in [
		{"Effect": "Allow", "NotAction": "s3:GetObject", "Resource": state},
		{"Effect": "Allow", "Action": "s3:PutObject", "NotResource": sprintf("%s/x", [state])},
		{"Effect": "Allow", "Resource": state},
	] {
		every k in ["plan", "backend", "resource", "unlock"] {
			fixture.has("[PLAN-SCI-08]", p.deny) with input as fixture.plan([policy(k, [s])])
		}
	}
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
		[object.union(unlock_statements[0], {"Resource": "arn:aws:s3:::tabp-svc-prd-tfstate-111111111111-ap-northeast-1-an"}), unlock_statements[1]],
		[object.union(unlock_statements[0], {"Condition": {"StringEquals": {"s3:prefix": []}}}), unlock_statements[1]],
		[unlock_statements[0], object.union(unlock_statements[1], {"Effect": "Deny"})],
	] {
		fixture.has("[PLAN-SCI-02]", p.deny) with input as fixture.plan([policy("unlock", bad)])
	}
}

test_violation_unlock_keys_disagree if {
	other := object.union(unlock_statements[1], {"Resource": [sprintf("%s/other/terraform.tfstate.tflock", [state])]})
	fixture.has("[PLAN-SCI-02] p.json: module.deployment_identity.module.github_oidc.aws_iam_role_policy.service[\"unlock\"] に、同じ lock の key", p.deny) with input as fixture.plan([policy("unlock", [unlock_statements[0], other])])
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
	every b in [
		"arn:aws:iam::111111111111:policy/tabp-dev-ci-service-resource-boundary",
		"arn:aws:iam::111111111111:policy/tabp-dev-ci-boundary-image-registry-api",
		"arn:aws:iam::111111111111:policy/tabp-prd-ci-boundary-image-registry",
		"arn:aws:iam::111111111111:policy/*",
		[push_boundary],
	] {
		bad := object.union(manage_push, {"Condition": {"StringEquals": {"iam:PermissionsBoundary": b}}})
		fixture.has("[PLAN-SCI-03]", p.deny) with input as fixture.plan([policy("resource", [bad])])
	}
}

test_violation_boundary_removal_or_policy_change if {
	every a in ["iam:DeleteRolePermissionsBoundary", "iam:CreatePolicyVersion", "iam:SetDefaultPolicyVersion", "iam:AttachRolePolicy", "iam:PassRole", "iam:TagRole", "iam:UntagRole", "iam:*"] {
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

test_violation_role_write_wildcard_action if {
	bad := object.union(manage_push, {"Action": ["iam:Update*"]})
	fixture.has("[PLAN-SCI-03]", p.deny) with input as fixture.plan([policy("resource", [bad])])
}

# SCI-04
test_violation_boundary_not_attached if {
	every after in [
		{}, {"permissions_boundary": null},
		{"permissions_boundary": "arn:aws:iam::111111111111:policy/tabp-dev-ci-service-plan-boundary"},
		{"permissions_boundary": "arn:aws:iam::111111111111:policy/tabp-prd-ci-service-unlock-boundary"},
		{"permissions_boundary": push_boundary},
	] {
		fixture.has("[PLAN-SCI-04] p.json: module.deployment_identity.module.github_oidc.aws_iam_role.service[\"unlock\"]", p.deny) with input as fixture.plan([role("unlock", after, {})])
	}
}

created_boundary(address) := {"address": address, "type": "aws_iam_policy", "change": {"actions": ["create"], "after": {}, "after_unknown": {"arn": true}}}

test_pass_unknown_boundary_created_together if {
	b := created_boundary("module.deployment_identity.module.github_oidc.aws_iam_policy.service_boundary[\"unlock\"]")
	count(p.deny) == 0 with input as fixture.plan([role("unlock", {}, {"permissions_boundary": true}), b])
}

test_violation_unknown_boundary_of_other_role_or_instance if {
	every a in [
		"module.deployment_identity.module.github_oidc.aws_iam_policy.service_boundary[\"plan\"]",
		"module.deployment_identity_prd.module.github_oidc.aws_iam_policy.service_boundary[\"unlock\"]",
	] {
		fixture.has("[PLAN-SCI-04]", p.deny) with input as fixture.plan([role("unlock", {}, {"permissions_boundary": true}), created_boundary(a)])
	}
}

test_violation_unknown_boundary_not_created if {
	b := {"address": "module.deployment_identity.module.github_oidc.aws_iam_policy.service_boundary[\"unlock\"]", "type": "aws_iam_policy", "change": {"actions": ["update"], "after": {}, "after_unknown": {}}}
	fixture.has("[PLAN-SCI-04]", p.deny) with input as fixture.plan([role("unlock", {}, {"permissions_boundary": true}), b])
}

# SCI-05
ram(after, unknown) := {"address": "module.deployment_identity.aws_ram_resource_association.x", "type": "aws_ram_resource_association", "change": {"actions": ["create"], "after": after, "after_unknown": unknown}}

contract_parameter := {"address": "module.deployment_identity.module.github_oidc.aws_ssm_parameter.service_contract[0]", "type": "aws_ssm_parameter", "change": {"actions": ["create"], "after": {}, "after_unknown": {}}}

test_violation_contract_parameter_shared if {
	fixture.has("[PLAN-SCI-05]", p.deny) with input as fixture.plan([ram({"resource_arn": contract}, {})])
}

test_violation_unknown_share_beside_contract if {
	fixture.has("[PLAN-SCI-05]", p.deny) with input as fixture.plan([ram({}, {"resource_arn": true}), contract_parameter])
}

test_pass_other_shares if {
	count(p.deny) == 0 with input as fixture.plan([ram({"resource_arn": "arn:aws:ssm:ap-northeast-1:111111111111:parameter/tabp/organization-baseline/account-ids"}, {})])
	count(p.deny) == 0 with input as fixture.plan([ram({}, {"resource_arn": true})])
}

# SCI-06
test_violation_backend_role_other_action if {
	every a in ["ecr:CreateRepository", "iam:GetRole", "s3:PutBucketPolicy", "kms:Decrypt"] {
		fixture.has("[PLAN-SCI-06] p.json: module.deployment_identity.module.github_oidc.aws_iam_role_policy.service[\"backend\"] の Allow", p.deny) with input as fixture.plan([policy("backend", [{"Effect": "Allow", "Action": a, "Resource": state}])])
	}
}

test_violation_backend_role_other_resource if {
	every ar in [
		["s3:GetObject", "*"], ["s3:GetObject", plan_bucket], ["s3:GetObject", sprintf("%s/branch/*", [plan_bucket])],
		["s3:GetObject", sprintf("%s/*", [state])], ["s3:PutObject", sprintf("%s/*", [apply_bucket])],
		["s3:GetObject", "arn:aws:s3:::tabp-svc-prd-tfstate-111111111111-ap-northeast-1-an/service/terraform.tfstate"],
		["s3:GetObject", "arn:aws:s3:::tabp-dev-tfstate-111111111111-ap-northeast-1-an/service/terraform.tfstate"],
		["s3:PutObject", sprintf("%s/service/notes", [state])],
		["s3:DeleteObject", sprintf("%s/service/notes.tflock", [state])],
		["s3:DeleteObject", sprintf("%s/service/terraform.tfstate", [state])],
		["s3:GetObject", sprintf("%s/service//terraform.tfstate", [state])],
		["s3:DeleteObject", sprintf("%s/service//terraform.tfstate.tflock", [state])],
		["ssm:GetParameter", "arn:aws:ssm:ap-northeast-1:111111111111:parameter/other/deployment-identity/service-contract"],
	] {
		bad := array.concat(backend_statements, [{"Effect": "Allow", "Action": ar[0], "Resource": ar[1]}])
		fixture.has(sprintf("[PLAN-SCI-06] p.json: module.deployment_identity.module.github_oidc.aws_iam_role_policy.service[\"backend\"] の %s の Resource", [lower(ar[0])]), p.deny) with input as fixture.plan([policy("backend", bad)])
	}
}

test_violation_resource_role_object_or_crypto if {
	every a in ["s3:GetObject", "s3:PutObject", "s3:*", "s3:Get*", "kms:Decrypt", "kms:Decr?pt", "kms:GenerateDataKey", "kms:ReEncrypt*", "kms:*", "s3:ReplicateObject", "s3:ReplicateObj?ct", "s3:Replicate*", "s3:GetObj?ctVersionAcl", "s3:ListBucket", "kms:Sign", "kms:CreateGrant", "kms:Describe*", "*", "s?:GetObject", "*:Decrypt"] {
		fixture.has("[PLAN-SCI-06] p.json: module.deployment_identity.module.github_oidc.aws_iam_role_policy.service[\"resource\"]", p.deny) with input as fixture.plan([policy("resource", [{"Effect": "Allow", "Action": a, "Resource": "*"}])])
	}
}

# SCI-07
test_violation_boundary_missing_own_deny if {
	every i in numbers.range(0, 6) {
		res := [x | some j, x in own_refusal.Resource; j != i]
		fixture.has("[PLAN-SCI-07] p.json:", p.deny) with input as fixture.plan([boundary("plan", [object.union(own_refusal, {"Resource": res}), governance_refusal])])
	}
}

test_violation_boundary_deny_points_elsewhere if {
	every from_to in [["tabp-dev-", "tabp-svc-dev-"], ["tabp-dev-", "tabp-prd-"]] {
		res := [replace(x, from_to[0], from_to[1]) | some x in own_refusal.Resource]
		fixture.has("[PLAN-SCI-07]", p.deny) with input as fixture.plan([boundary("plan", [object.union(own_refusal, {"Resource": res}), governance_refusal])])
	}
}

test_violation_boundary_deny_conditioned_or_narrowed if {
	every d in [object.union(own_refusal, {"Condition": {"Bool": {"aws:ViaAWSService": "false"}}}), object.union(own_refusal, {"Action": "s3:*"}), object.union(own_refusal, {"Effect": "Allow"})] {
		fixture.has("[PLAN-SCI-07]", p.deny) with input as fixture.plan([boundary("plan", [d, governance_refusal])])
	}
}

test_violation_boundary_missing_governance_deny if {
	every a in ["organizations:*", "sts:AssumeRoot", "iam:DeleteRolePermissionsBoundary"] {
		g := object.union(governance_refusal, {"Action": [x | some x in governance_refusal.Action; x != a]})
		fixture.has("[PLAN-SCI-07]", p.deny) with input as fixture.plan([boundary("unlock", [own_refusal, g])])
	}
}

test_pass_plan_role_describe if {
	count(p.deny) == 0 with input as fixture.plan([policy("plan", array.concat(plan_statements, [{"Effect": "Allow", "Action": "ecr:DescribeRepositories", "Resource": "*"}]))])
}

# SCI-09
test_violation_buckets_in_two_accounts if {
	other := "arn:aws:s3:::tabp-svc-dev-tfplan-222222222222-ap-northeast-1-an/pr/*"
	every k in ["plan", "backend", "unlock"] {
		bad := array.concat(object.get({"plan": plan_statements, "backend": backend_statements, "unlock": unlock_statements}, k, []), [{"Effect": "Allow", "Action": "s3:ListBucket", "Resource": other}])
		fixture.has(sprintf("[PLAN-SCI-09] p.json: module.deployment_identity.module.github_oidc.aws_iam_role_policy.service[%q]", [k]), p.deny) with input as fixture.plan([policy(k, bad)])
	}
}

test_violation_buckets_absent if {
	fixture.has("[PLAN-SCI-09]", p.deny) with input as fixture.plan([policy("backend", [{"Effect": "Allow", "Action": "ssm:GetParameter", "Resource": contract}])])
}

# SCI-06 の Action と Resource の組
test_violation_backend_pairs if {
	every st in [
		{"Effect": "Allow", "Action": "s3:DeleteObject", "Resource": sprintf("%s/apply/*", [apply_bucket])},
		{"Effect": "Allow", "Action": "s3:DeleteObject", "Resource": sprintf("%s/service/terraform.tfstate", [state])},
		{"Effect": "Allow", "Action": "s3:GetObject", "Resource": sprintf("%s/apply/*", [apply_bucket])},
		{"Effect": "Allow", "Action": "s3:ListBucket", "Resource": apply_bucket},
		{"Effect": "Allow", "Action": "ssm:GetParameter", "Resource": "arn:aws:ssm:ap-northeast-1:222222222222:parameter/tabp/deployment-identity/service-contract"},
		{"Effect": "Allow", "Action": "ssm:GetParameter", "Resource": "arn:aws:ssm:us-east-1:111111111111:parameter/tabp/deployment-identity/service-contract"},
	] {
		fixture.has("[PLAN-SCI-06] p.json: module.deployment_identity.module.github_oidc.aws_iam_role_policy.service[\"backend\"] の", p.deny) with input as fixture.plan([policy("backend", array.concat(backend_statements, [st]))])
	}
}

test_violation_backend_no_resource if {
	every st in [{"Effect": "Allow", "Action": "s3:GetObject"}, {"Effect": "Allow", "Action": "s3:GetObject", "Resource": []}] {
		fixture.has("[PLAN-SCI-06] p.json: module.deployment_identity.module.github_oidc.aws_iam_role_policy.service[\"backend\"] の Allow が Resource を持ちません", p.deny) with input as fixture.plan([policy("backend", array.concat(backend_statements, [st]))])
	}
}

# SCI-02 の余分な文
test_violation_unlock_extra_statement if {
	every extra in [
		object.union(unlock_statements[1], {"Sid": "Extra", "Condition": {"Bool": {"aws:SecureTransport": "true"}}}),
		object.union(unlock_statements[0], {"Sid": "Extra", "Condition": {"StringEquals": {"s3:prefix": ["service/terraform.tfstate.tflock"], "s3:delimiter": "/"}}}),
		{"Sid": "Extra", "Effect": "Allow", "Action": "s3:PutObject", "Resource": [lock]},
	] {
		fixture.has("[PLAN-SCI-02] p.json: module.deployment_identity.module.github_oidc.aws_iam_role_policy.service[\"unlock\"] の文 Extra", p.deny) with input as fixture.plan([policy("unlock", array.concat(unlock_statements, [extra]))])
	}
}

# SCI-03 の Action の pattern と条件の余分なキー
test_violation_role_write_pattern_and_condition_key if {
	q := object.union(manage_push, {"Action": ["iam:CreateRol?"]})
	fixture.has("[PLAN-SCI-03] p.json: module.deployment_identity.module.github_oidc.aws_iam_role_policy.service[\"resource\"] が iam:createrole を許しています", p.deny) with input as fixture.plan([policy("resource", [q])])
	k := object.union(manage_push, {"Condition": {"StringEquals": {"iam:PermissionsBoundary": push_boundary, "aws:RequestedRegion": "ap-northeast-1"}}})
	fixture.has("[PLAN-SCI-03]", p.deny) with input as fixture.plan([policy("resource", [k])])
}

# SCI-07 の統制の Deny の形と鍵の account
test_violation_governance_deny_shape if {
	every g in [
		object.union(governance_refusal, {"Condition": {"Bool": {"aws:ViaAWSService": "false"}}}),
		object.union(governance_refusal, {"Resource": "arn:aws:organizations::111111111111:*"}),
		object.remove(governance_refusal, ["Resource"]),
		object.union(governance_refusal, {"Effect": "Allow"}),
	] {
		fixture.has("[PLAN-SCI-07] p.json: module.deployment_identity.module.github_oidc.aws_iam_policy.service_boundary[\"unlock\"] に、", p.deny) with input as fixture.plan([boundary("unlock", [own_refusal, g])])
	}
}

test_violation_boundary_keys_other_account if {
	res := [replace(x, ":111111111111:key/", ":222222222222:key/") | some x in own_refusal.Resource]
	fixture.has("[PLAN-SCI-07] p.json: module.deployment_identity.module.github_oidc.aws_iam_policy.service_boundary[\"plan\"] の条件なしの Deny（Action \"*\"）に、本リポジトリの state の鍵と出力の鍵", p.deny) with input as fixture.plan([boundary("plan", [object.union(own_refusal, {"Resource": res}), governance_refusal])])
}

# 照合の相手は同じ plan のファイルの中に限る
two_files(a, b) := [
	{"path": "a.json", "contents": {"plan_format_version": "1.2", "resource_changes": a}},
	{"path": "b.json", "contents": {"plan_format_version": "1.2", "resource_changes": b}},
]

test_violation_unknown_boundary_in_other_file if {
	b := created_boundary("module.deployment_identity.module.github_oidc.aws_iam_policy.service_boundary[\"unlock\"]")
	fixture.has("[PLAN-SCI-04] a.json:", p.deny) with input as two_files([role("unlock", {}, {"permissions_boundary": true})], [b])
}

test_pass_unknown_share_with_contract_in_other_file if {
	count(p.deny) == 0 with input as two_files([ram({}, {"resource_arn": true})], [contract_parameter])
}

test_violation_region_only_changed if {
	other_region := "arn:aws:s3:::tabp-svc-dev-tfplan-111111111111-us-east-1-an/pr/*"
	fixture.has("[PLAN-SCI-09]", p.deny) with input as fixture.plan([policy("plan", array.concat(plan_statements, [{"Effect": "Allow", "Action": "s3:ListBucket", "Resource": other_region}]))])
	b := [replace(x, "tabp-dev-tfplan-111111111111-ap-northeast-1-an", "tabp-dev-tfplan-111111111111-us-east-1-an") | some x in own_refusal.Resource]
	fixture.has("[PLAN-SCI-07]", p.deny) with input as fixture.plan([boundary("plan", [object.union(own_refusal, {"Resource": b}), governance_refusal])])
	k := [replace(x, "kms:ap-northeast-1:111111111111:key/1111", "kms:us-east-1:111111111111:key/1111") | some x in own_refusal.Resource]
	fixture.has("[PLAN-SCI-07]", p.deny) with input as fixture.plan([boundary("plan", [object.union(own_refusal, {"Resource": k}), governance_refusal])])
}

# SCI-10
test_violation_policy_and_boundary_accounts_differ if {
	moved := [replace(x, "111111111111", "222222222222") | some x in own_refusal.Resource]
	msgs := p.deny with input as fixture.plan([policy("unlock", unlock_statements), boundary("unlock", [object.union(own_refusal, {"Resource": moved}), governance_refusal])])
	fixture.has(`[PLAN-SCI-10] p.json: module.deployment_identity.module.github_oidc.aws_iam_role_policy.service["unlock"]`, msgs)
}

test_pass_policy_and_boundary_same_account if {
	count(p.deny) == 0 with input as fixture.plan([policy("unlock", unlock_statements), boundary("unlock", [own_refusal, governance_refusal])])
}

test_pass_policy_and_boundary_of_other_role_or_file if {
	moved := [replace(x, "111111111111", "222222222222") | some x in own_refusal.Resource]
	bad_boundary := boundary("plan", [object.union(own_refusal, {"Resource": moved}), governance_refusal])
	count([m | some m in p.deny; startswith(m, "[PLAN-SCI-10]")]) == 0 with input as fixture.plan([policy("unlock", unlock_statements), bad_boundary])
	count([m | some m in p.deny; startswith(m, "[PLAN-SCI-10]")]) == 0 with input as two_files([policy("unlock", unlock_statements)], [boundary("unlock", [object.union(own_refusal, {"Resource": moved}), governance_refusal])])
}

test_pass_resource_role_kms_actions if {
	ok := {"Effect": "Allow", "Action": ["kms:CreateKey", "kms:TagResource", "kms:CreateAlias", "kms:EnableKeyRotation", "kms:PutKeyPolicy", "kms:DescribeKey", "kms:GetKeyPolicy", "kms:GetKeyRotationStatus", "kms:ListResourceTags", "kms:ListAliases"], "Resource": "*"}
	count(p.deny) == 0 with input as fixture.plan([policy("resource", [ok])])
}

test_violation_policy_and_boundary_regions_differ if {
	moved := [replace(x, "ap-northeast-1", "us-east-1") | some x in own_refusal.Resource]
	msgs := p.deny with input as fixture.plan([policy("unlock", unlock_statements), boundary("unlock", [object.union(own_refusal, {"Resource": moved}), governance_refusal])])
	fixture.has(`[PLAN-SCI-10] p.json: module.deployment_identity.module.github_oidc.aws_iam_role_policy.service["unlock"]`, msgs)
}

test_pass_policy_and_boundary_of_other_module if {
	moved := [replace(x, "111111111111", "222222222222") | some x in own_refusal.Resource]
	other := json.patch(boundary("unlock", [object.union(own_refusal, {"Resource": moved}), governance_refusal]), [{"op": "replace", "path": "/address", "value": "module.deployment_identity_prd.module.github_oidc.aws_iam_policy.service_boundary[\"unlock\"]"}])
	count([m | some m in p.deny; startswith(m, "[PLAN-SCI-10]")]) == 0 with input as fixture.plan([policy("unlock", unlock_statements), other])
}
