package plan.deployment_identity_workload_policy_test

import data.plan.deployment_identity_workload_policy as p
import data.plan.fixture

g := "module.deployment_identity.module.github_oidc."

iam := "arn:aws:iam::123456789012"

boundary_arn := sprintf("%s:policy/tabp-admin-ci-boundary-ops-notification", [iam])

ops_roles := sprintf("%s:role/tabp-admin-ops-*", [iam])

ops_policies := sprintf("%s:policy/tabp-admin-ops-*", [iam])

workload_address := sprintf("%saws_iam_policy.workload", [g])

read_address := sprintf("%saws_iam_policy.workload_read", [g])

policy_2_address := sprintf("%saws_iam_policy.workload_2", [g])

read_2_address := sprintf("%saws_iam_policy.workload_read_2", [g])

policy_3_address := sprintf("%saws_iam_policy.workload_3", [g])

boundary_address := sprintf("%saws_iam_policy.boundary[\"ops-notification\"]", [g])

security_tooling_address := sprintf("%saws_iam_policy.security_tooling[0]", [g])

security_tooling_read_address := sprintf("%saws_iam_policy.security_tooling_read[0]", [g])

sec_boundary_address := sprintf("%saws_iam_policy.boundary[\"security-tooling\"]", [g])

audit_evidence_address := sprintf("%saws_iam_policy.audit_evidence[0]", [g])

audit_evidence_read_address := sprintf("%saws_iam_policy.audit_evidence_read[0]", [g])

audit_evidence_2_address := sprintf("%saws_iam_policy.audit_evidence_2[0]", [g])

audit_evidence_read_2_address := sprintf("%saws_iam_policy.audit_evidence_read_2[0]", [g])

audit_boundary_address := sprintf("%saws_iam_policy.boundary[\"audit-evidence\"]", [g])

image_registry_address := sprintf("%saws_iam_policy.image_registry[0]", [g])

image_registry_read_address := sprintf("%saws_iam_policy.image_registry_read[0]", [g])

ecr_boundary_address := sprintf("%saws_iam_policy.boundary[\"image-registry\"]", [g])

apply_address := sprintf("%saws_iam_role_policy.this[\"apply\"]", [g])

pb := {"StringEquals": {"iam:PermissionsBoundary": [boundary_arn]}}

slr := sprintf("%s:role/aws-service-role/management.chatbot.amazonaws.com/AWSServiceRoleForAWSChatbot", [iam])

slr_condition := {"StringEquals": {"iam:AWSServiceName": "management.chatbot.amazonaws.com"}}

valid_workload := [
	{"Effect": "Allow", "Action": ["iam:GetRole", "iam:ListRolePolicies"], "Resource": [sprintf("%s:role/tabp-admin-ops-chat", [iam]), sprintf("%s:role/tabp-admin-ops-heartbeat", [iam])]},
	{"Effect": "Allow", "Action": ["iam:CreateRole", "iam:PutRolePolicy", "iam:DeleteRole"], "Resource": [ops_roles], "Condition": pb},
	{"Effect": "Allow", "Action": "iam:AttachRolePolicy", "Resource": [ops_roles], "Condition": object.union(pb, {"ArnLike": {"iam:PolicyARN": [ops_policies]}})},
	{"Effect": "Allow", "Action": ["iam:CreatePolicy", "iam:ListPolicyVersions"], "Resource": [sprintf("%s:policy/tabp-admin-ops-chat-read", [iam])]},
	{"Effect": "Allow", "Action": "iam:PassRole", "Resource": [ops_roles], "Condition": {"StringEquals": {"iam:PassedToService": ["scheduler.amazonaws.com"]}}},
	{"Effect": "Allow", "Action": "iam:CreateServiceLinkedRole", "Resource": slr, "Condition": slr_condition},
	{"Effect": "Allow", "Action": "sns:CreateTopic", "Resource": "arn:aws:sns:ap-northeast-1:123456789012:tabp-admin-ops-notification"},
]

config_slr := sprintf("%s:role/aws-service-role/config.amazonaws.com/AWSServiceRoleForConfig", [iam])

valid_policy_2 := [
	{"Effect": "Allow", "Action": "iam:CreateServiceLinkedRole", "Resource": config_slr, "Condition": {"StringEquals": {"iam:AWSServiceName": "config.amazonaws.com"}}},
	{"Effect": "Allow", "Action": "iam:PassRole", "Resource": config_slr, "Condition": {"StringEquals": {"iam:PassedToService": "config.amazonaws.com"}}},
	{"Effect": "Allow", "Action": "iam:UpdateAccountPasswordPolicy", "Resource": "*"},
	{"Effect": "Allow", "Action": "config:PutDeliveryChannel", "Resource": "*"},
]

valid_policy_3 := [
	{"Effect": "Allow", "Action": "logs:CreateLogGroup", "Resource": "arn:aws:logs:ap-northeast-1:123456789012:log-group:tabp-admin-*"},
	{"Effect": "Allow", "Action": "logs:PutResourcePolicy", "Resource": "*"},
]

valid_read_2 := [{"Effect": "Allow", "Action": "ssm:GetParameter", "Resource": "arn:aws:ssm:ap-northeast-1:123456789012:parameter/tabp/account-baseline/security-contact"}]

valid_read := [{"Effect": "Allow", "Action": ["sns:GetTopicAttributes"], "Resource": ["arn:aws:sns:ap-northeast-1:123456789012:tabp-admin-ops-notification", "arn:aws:sns:us-east-1:123456789012:tabp-admin-ops-notification-us-east-1"]}]

bootstrap_denies := [
	{"Effect": "Deny", "Action": "*", "Resource": [sprintf("%s:role/tabp-admin-ci-*", [iam]), sprintf("%s:role/break-glass/b", [iam])]},
	{"Effect": "Deny", "NotAction": ["s3:PutObject"], "Resource": "arn:aws:s3:::tabp-admin-tfapply-123456789012-ap-northeast-1-an/*"},
]

apply_only := [{"Sid": "DenyBoundaryRemoval", "Effect": "Deny", "Action": "iam:DeleteRolePermissionsBoundary", "Resource": "*"}]

boundary_allow := [{"Effect": "Allow", "Action": "sns:Publish", "Resource": "arn:aws:sns:ap-northeast-1:123456789012:tabp-admin-ops-*"}]

res(type, address, after) := {"address": address, "type": type, "change": {"actions": ["create"], "after": after, "after_unknown": {}}}

workload_rc(workload) := res("aws_iam_policy", workload_address, {"name": "tabp-admin-ci-apply-workload", "arn": sprintf("%s:policy/tabp-admin-ci-apply-workload", [iam]), "policy": json.marshal({"Statement": workload})})

read_rc(read) := res("aws_iam_policy", read_address, {"name": "tabp-admin-ci-apply-workload-read", "arn": sprintf("%s:policy/tabp-admin-ci-apply-workload-read", [iam]), "policy": json.marshal({"Statement": read})})

read_2_rc(read) := res("aws_iam_policy", read_2_address, {"name": "tabp-admin-ci-apply-workload-read-2", "arn": sprintf("%s:policy/tabp-admin-ci-apply-workload-read-2", [iam]), "policy": json.marshal({"Statement": read})})

policy_2_rc(statements) := res("aws_iam_policy", policy_2_address, {"name": "tabp-admin-ci-apply-workload-2", "arn": sprintf("%s:policy/tabp-admin-ci-apply-workload-2", [iam]), "policy": json.marshal({"Statement": statements})})

policy_3_rc(statements) := res("aws_iam_policy", policy_3_address, {"name": "tabp-admin-ci-apply-workload-3", "arn": sprintf("%s:policy/tabp-admin-ci-apply-workload-3", [iam]), "policy": json.marshal({"Statement": statements})})

boundary_rc(boundary) := res("aws_iam_policy", boundary_address, {"name": "tabp-admin-ci-boundary-ops-notification", "arn": boundary_arn, "policy": json.marshal({"Statement": boundary})})

apply_rc(apply) := res("aws_iam_role_policy", apply_address, {"name": "apply", "role": "tabp-admin-ci-apply", "policy": json.marshal({"Statement": apply})})

world(workload, boundary, apply) := [workload_rc(workload), read_rc(valid_read), read_2_rc(valid_read_2), policy_2_rc(valid_policy_2), policy_3_rc(valid_policy_3), boundary_rc(boundary), apply_rc(apply)]

valid_boundary := array.concat(boundary_allow, bootstrap_denies)

# provider の region は、apply の role の inline policy が名指す state の鍵の ARN から取る（PLAN-AWP-06）。
state_key_read := [{"Sid": "ReadStateKey", "Effect": "Allow", "Action": "kms:DescribeKey", "Resource": "arn:aws:kms:ap-northeast-1:123456789012:key/state"}]

valid_apply := array.concat(array.concat(bootstrap_denies, apply_only), state_key_read)

valid_world := world(valid_workload, valid_boundary, valid_apply)

# env security の instance だけに在る security-tooling の policy と boundary（decl の env_only_policies）。
sec_boundary_arn := sprintf("%s:policy/tabp-admin-ci-boundary-security-tooling", [iam])

sec_pb := {"StringEquals": {"iam:PermissionsBoundary": [sec_boundary_arn]}}

sec_roles := sprintf("%s:role/tabp-admin-sec-*", [iam])

sec_policies := sprintf("%s:policy/tabp-admin-sec-*", [iam])

to_cloudtrail := {"StringEquals": {"iam:PassedToService": ["cloudtrail.amazonaws.com"]}}

to_config := {"StringEquals": {"iam:PassedToService": ["config.amazonaws.com"]}}

config_role := sprintf("%s:role/tabp-admin-sec-config-org", [iam])

valid_security_tooling := [
	{"Effect": "Allow", "Action": ["cloudtrail:CreateTrail", "cloudtrail:UpdateTrail"], "Resource": "arn:aws:cloudtrail:ap-northeast-1:*:trail/tabp-organization"},
	{"Effect": "Allow", "Action": ["iam:CreateRole", "iam:PutRolePolicy", "iam:DeleteRole"], "Resource": [sec_roles], "Condition": sec_pb},
	{"Effect": "Allow", "Action": "iam:PassRole", "Resource": [sec_roles], "Condition": to_cloudtrail},
	{"Effect": "Allow", "Action": "iam:PassRole", "Resource": config_role, "Condition": to_config},
]

valid_security_tooling_read := [{"Effect": "Allow", "Action": "cloudtrail:DescribeTrails", "Resource": "*"}]

sec_boundary_allow := [{"Effect": "Allow", "Action": ["logs:CreateLogStream", "logs:PutLogEvents"], "Resource": "arn:aws:logs:ap-northeast-1:123456789012:log-group:tabp-admin-sec-*:log-stream:*"}]

security_tooling_rc(statements) := res("aws_iam_policy", security_tooling_address, {"name": "tabp-admin-ci-apply-security-tooling", "arn": sprintf("%s:policy/tabp-admin-ci-apply-security-tooling", [iam]), "policy": json.marshal({"Statement": statements})})

security_tooling_read_rc(statements) := res("aws_iam_policy", security_tooling_read_address, {"name": "tabp-admin-ci-apply-security-tooling-read", "arn": sprintf("%s:policy/tabp-admin-ci-apply-security-tooling-read", [iam]), "policy": json.marshal({"Statement": statements})})

sec_boundary_rc(boundary) := res("aws_iam_policy", sec_boundary_address, {"name": "tabp-admin-ci-boundary-security-tooling", "arn": sec_boundary_arn, "policy": json.marshal({"Statement": boundary})})

security_world(security_tooling) := array.concat(valid_world, [security_tooling_rc(security_tooling), security_tooling_read_rc(valid_security_tooling_read), sec_boundary_rc(array.concat(sec_boundary_allow, bootstrap_denies))])

valid_security_world := security_world(valid_security_tooling)

# env log-archive の instance だけに在る audit-evidence の policy と boundary（decl の env_only_policies）。
audit_boundary_arn := sprintf("%s:policy/tabp-admin-ci-boundary-audit-evidence", [iam])

audit_pb := {"StringEquals": {"iam:PermissionsBoundary": [audit_boundary_arn]}}

audit_roles := sprintf("%s:role/tabp-admin-audit-*", [iam])

replication_role := sprintf("%s:role/tabp-admin-audit-cfg-replication", [iam])

to_s3 := {"StringEquals": {"iam:PassedToService": ["s3.amazonaws.com"]}}

valid_audit_evidence := [
	{"Effect": "Allow", "Action": "s3:PutReplicationConfiguration", "Resource": ["arn:aws:s3:::tabp-admin-audit-cfg-123456789012-ap-northeast-1-an", "arn:aws:s3:::tabp-admin-audit-gd-123456789012-ap-northeast-1-an"]},
	{"Effect": "Allow", "Action": "s3:PutBucketObjectLockConfiguration", "Resource": "arn:aws:s3:::tabp-admin-audit-123456789012-ap-northeast-1-an"},
	{"Effect": "Allow", "Action": "s3:CreateBucket", "Resource": "arn:aws:s3:::tabp-admin-audit-123456789012-ap-northeast-1-an", "Condition": {"StringEquals": {"s3:x-amz-bucket-namespace": "account-regional"}}},
	{"Effect": "Allow", "Action": "iam:ListInstanceProfilesForRole", "Resource": [sprintf("%s:role/tabp-admin-audit-cfg-replication", [iam])]},
	{"Effect": "Allow", "Action": ["iam:CreateRole", "iam:PutRolePolicy", "iam:DeleteRole"], "Resource": [audit_roles], "Condition": audit_pb},
	{"Effect": "Allow", "Action": "iam:PassRole", "Resource": [replication_role], "Condition": to_s3},
]

audit_boundary_allow := [{"Effect": "Allow", "Action": ["s3:ReplicateObject", "s3:ReplicateTags"], "Resource": "arn:aws:s3:::tabp-admin-audit-123456789012-*/AWSLogs/*/Config/*"}]

audit_evidence_rc(statements) := res("aws_iam_policy", audit_evidence_address, {"name": "tabp-admin-ci-apply-audit-evidence", "arn": sprintf("%s:policy/tabp-admin-ci-apply-audit-evidence", [iam]), "policy": json.marshal({"Statement": statements})})

audit_boundary_rc(boundary) := res("aws_iam_policy", audit_boundary_address, {"name": "tabp-admin-ci-boundary-audit-evidence", "arn": audit_boundary_arn, "policy": json.marshal({"Statement": boundary})})

audit_evidence_read_rc(statements) := res("aws_iam_policy", audit_evidence_read_address, {"name": "tabp-admin-ci-apply-audit-evidence-read", "arn": sprintf("%s:policy/tabp-admin-ci-apply-audit-evidence-read", [iam]), "policy": json.marshal({"Statement": statements})})

guardduty_folder := "arn:aws:s3:::tabp-admin-audit-gd-123456789012-ap-northeast-1-an/AWSLogs/*/GuardDuty/*/"

own_account := {"StringEquals": {"s3:ResourceAccount": "123456789012"}}

valid_audit_evidence_read := [
	{"Effect": "Allow", "Action": ["s3:GetBucketPolicy", "s3:ListBucket"], "Resource": "arn:aws:s3:::tabp-admin-audit-123456789012-ap-northeast-1-an"},
	{"Effect": "Allow", "Action": ["s3:GetObject", "s3:GetObjectTagging"], "Resource": guardduty_folder, "Condition": own_account},
]

audit_evidence_2_rc := res("aws_iam_policy", audit_evidence_2_address, {"name": "tabp-admin-ci-apply-audit-evidence-2", "arn": sprintf("%s:policy/tabp-admin-ci-apply-audit-evidence-2", [iam]), "policy": json.marshal({"Statement": []})})

audit_evidence_read_2_rc := res("aws_iam_policy", audit_evidence_read_2_address, {"name": "tabp-admin-ci-apply-audit-evidence-read-2", "arn": sprintf("%s:policy/tabp-admin-ci-apply-audit-evidence-read-2", [iam]), "policy": json.marshal({"Statement": []})})

audit_world(audit_evidence) := array.concat(valid_world, [audit_evidence_rc(audit_evidence), audit_evidence_read_rc(valid_audit_evidence_read), audit_evidence_2_rc, audit_evidence_read_2_rc, audit_boundary_rc(array.concat(audit_boundary_allow, bootstrap_denies))])

valid_audit_world := audit_world(valid_audit_evidence)

# env dev・stg・prd の instance だけに在る image-registry の policy と boundary（decl の env_only_policies）。role を
# どのサービスにも渡さない。
ecr_boundary_arn := sprintf("%s:policy/tabp-admin-ci-boundary-image-registry", [iam])

ecr_pb := {"StringEquals": {"iam:PermissionsBoundary": [ecr_boundary_arn]}}

ecr_roles := sprintf("%s:role/tabp-admin-ecr-*", [iam])

ecr_repositories := "arn:aws:ecr:ap-northeast-1:123456789012:repository/tabp-admin/*"

valid_image_registry := [
	{"Effect": "Allow", "Action": ["ecr:CreateRepository", "ecr:PutLifecyclePolicy"], "Resource": ecr_repositories},
	{"Effect": "Allow", "Action": ["iam:CreateRole", "iam:PutRolePolicy", "iam:DeleteRole"], "Resource": [ecr_roles], "Condition": ecr_pb},
]

valid_image_registry_read := [{"Effect": "Allow", "Action": ["ecr:DescribeRepositories", "ecr:GetLifecyclePolicy"], "Resource": ecr_repositories}]

ecr_boundary_allow := [{"Effect": "Allow", "Action": ["ecr:PutImage", "ecr:UploadLayerPart"], "Resource": ecr_repositories}]

image_registry_rc(statements) := res("aws_iam_policy", image_registry_address, {"name": "tabp-admin-ci-apply-image-registry", "arn": sprintf("%s:policy/tabp-admin-ci-apply-image-registry", [iam]), "policy": json.marshal({"Statement": statements})})

image_registry_read_rc(statements) := res("aws_iam_policy", image_registry_read_address, {"name": "tabp-admin-ci-apply-image-registry-read", "arn": sprintf("%s:policy/tabp-admin-ci-apply-image-registry-read", [iam]), "policy": json.marshal({"Statement": statements})})

ecr_boundary_rc(boundary) := res("aws_iam_policy", ecr_boundary_address, {"name": "tabp-admin-ci-boundary-image-registry", "arn": ecr_boundary_arn, "policy": json.marshal({"Statement": boundary})})

image_world(image_registry) := array.concat(valid_world, [image_registry_rc(image_registry), image_registry_read_rc(valid_image_registry_read), ecr_boundary_rc(array.concat(ecr_boundary_allow, bootstrap_denies))])

valid_image_world := image_world(valid_image_registry)

image_registry_envs := ["dev", "stg", "prd"]

decl := {
	"apply_role": {"policy": apply_address},
	"workload": {
		"policy": workload_address,
		"read_policy": read_address,
		"read_policy_2": read_2_address,
		"policy_2": policy_2_address,
		"policy_3": policy_3_address,
		"security_tooling": security_tooling_address,
		"security_tooling_read": security_tooling_read_address,
		"audit_evidence": audit_evidence_address,
		"audit_evidence_read": audit_evidence_read_address,
		"audit_evidence_2": audit_evidence_2_address,
		"audit_evidence_read_2": audit_evidence_read_2_address,
		"image_registry": image_registry_address,
		"image_registry_read": image_registry_read_address,
		"boundaries": {"ops-notification": boundary_address, "security-tooling": sec_boundary_address, "audit-evidence": audit_boundary_address, "image-registry": ecr_boundary_address},
		"usecases": {
			"ops-notification": {"prefix": "ops-", "passed_to_services": ["chatbot.amazonaws.com", "scheduler.amazonaws.com"]},
			"security-tooling": {"prefix": "sec-", "passed_to_services": ["cloudtrail.amazonaws.com", "config.amazonaws.com"], "passed_roles": {"config.amazonaws.com": ["config-org"]}},
			"audit-evidence": {"prefix": "audit-", "passed_to_services": ["s3.amazonaws.com"]},
			"image-registry": {"prefix": "ecr-", "passed_to_services": []},
		},
		"service_linked_roles": ["config.amazonaws.com", "management.chatbot.amazonaws.com"],
		"account_iam_writes": ["iam:UpdateAccountPasswordPolicy"],
		"apply_only_denies": ["DenyBoundaryRemoval"],
		"env_only_apply_denies": {},
		"regional_denies": [],
		"ungranted_actions": ["kms:ScheduleKeyDeletion", "sns:DeleteTopic", "s3:DeleteBucket", "s3:BypassGovernanceRetention"],
	},
	"env_only_policies": {
		"security": [sec_boundary_address, security_tooling_address, security_tooling_read_address],
		"log-archive": [audit_boundary_address, audit_evidence_address, audit_evidence_read_address, audit_evidence_2_address, audit_evidence_read_2_address],
		"dev": [ecr_boundary_address, image_registry_address, image_registry_read_address],
		"stg": [ecr_boundary_address, image_registry_address, image_registry_read_address],
		"prd": [ecr_boundary_address, image_registry_address, image_registry_read_address],
	},
}

messages_for(rcs, d) := msgs if {
	msgs := p.deny with input as fixture.plan(rcs) with data.policy_plan as object.union(object.remove(data.policy_plan, ["deployment_identity"]), {"deployment_identity": d})
}

messages(workload) := messages_for(world(workload, valid_boundary, valid_apply), decl)

# env security の instance の評価（plan.deployment_identity_instances が lib.instance_env を与える）。
# sample:replace-begin
# security の instance の一般の評価。sample の Deny（sample_env_only_apply_denies）は、それを主題にするテストが見る。
security_messages_for(rcs, d) := msgs if {
	msgs := messages_for(rcs, d) with data.plan.lib.instance_env as "security" with p.sample_env_only_apply_denies as {}
}

# sample:replace-with
# = security_messages_for(rcs, d) := msgs if {
# = 	msgs := messages_for(rcs, d) with data.plan.lib.instance_env as "security"
# = }
# sample:replace-end

security_messages(security_tooling) := security_messages_for(security_world(security_tooling), decl)

# env log-archive の instance の評価。
audit_messages_for(rcs, d) := msgs if {
	msgs := messages_for(rcs, d) with data.plan.lib.instance_env as "log-archive"
}

audit_messages(audit_evidence) := audit_messages_for(audit_world(audit_evidence), decl)

image_messages_for(rcs, d) := msgs if {
	msgs := messages_for(rcs, d) with data.plan.lib.instance_env as "dev"
}

image_messages(image_registry) := image_messages_for(image_world(image_registry), decl)

replace(xs, i, x) := array.concat(array.concat(array.slice(xs, 0, i), [x]), array.slice(xs, i + 1, count(xs)))

without(rcs, address) := [x | some x in rcs; x.address != address]

malformed := "[PLAN-AWP-00] data.policy_plan.deployment_identity.workload が無いか"

# --- 通る入力 ---

test_pass_valid if {
	count(messages_for(valid_world, decl)) == 0
}

# --- PLAN-AWP-00 ---

test_violation_declaration_missing if {
	fixture.has(malformed, messages_for(valid_world, {"apply_role": {"policy": apply_address}}))
}

test_violation_declaration_malformed if {
	every patch in [
		[{"op": "replace", "path": "/workload/usecases/ops-notification/prefix", "value": "Ops-"}],
		[{"op": "replace", "path": "/workload/usecases/ops-notification/prefix", "value": "ci-"}],
		[{"op": "replace", "path": "/workload/usecases/ops-notification/prefix", "value": "ops"}],
		[{"op": "replace", "path": "/workload/usecases/ops-notification/prefix", "value": "ops-X"}],
		[{"op": "replace", "path": "/workload/usecases/ops-notification/prefix", "value": "ops-/x"}],
		[{"op": "replace", "path": "/workload/usecases/ops-notification/prefix", "value": "-ops-"}],
		[{"op": "replace", "path": "/workload/usecases/ops-notification/prefix", "value": "-"}],
		[{"op": "replace", "path": "/workload/usecases/ops-notification/prefix", "value": "ops-\n"}],
		[{"op": "replace", "path": "/workload/usecases/ops-notification/prefix", "value": ["ops-"]}],
		[{"op": "remove", "path": "/workload/usecases/ops-notification/prefix"}],
		[{"op": "replace", "path": "/workload/usecases/security-tooling/prefix", "value": "ops-"}],
		[{"op": "replace", "path": "/workload/usecases/security-tooling/prefix", "value": "ops-x-"}],
		[{"op": "replace", "path": "/workload/usecases/ops-notification/passed_to_services", "value": "chatbot.amazonaws.com"}],
		[{"op": "replace", "path": "/workload/usecases/ops-notification/passed_to_services", "value": [""]}],
		[{"op": "remove", "path": "/workload/usecases/ops-notification/passed_to_services"}],
		[{"op": "add", "path": "/workload/usecases/ops-notification/boundary", "value": boundary_address}],
		[{"op": "replace", "path": "/workload/usecases/security-tooling/passed_roles", "value": {}}],
		[{"op": "replace", "path": "/workload/usecases/security-tooling/passed_roles", "value": ["config-org"]}],
		[{"op": "replace", "path": "/workload/usecases/security-tooling/passed_roles", "value": null}],
		[{"op": "replace", "path": "/workload/usecases/security-tooling/passed_roles", "value": {"config.amazonaws.com": []}}],
		[{"op": "replace", "path": "/workload/usecases/security-tooling/passed_roles", "value": {"config.amazonaws.com": "config-org"}}],
		[{"op": "replace", "path": "/workload/usecases/security-tooling/passed_roles", "value": {"config.amazonaws.com": {"x": "config-org"}}}],
		[{"op": "replace", "path": "/workload/usecases/security-tooling/passed_roles", "value": {"config.amazonaws.com": ["config-*"]}}],
		[{"op": "replace", "path": "/workload/usecases/security-tooling/passed_roles", "value": {"config.amazonaws.com": [""]}}],
		[{"op": "replace", "path": "/workload/usecases/security-tooling/passed_roles", "value": {"config.amazonaws.com": ["Config-Org"]}}],
		[{"op": "replace", "path": "/workload/usecases/security-tooling/passed_roles", "value": {"config.amazonaws.com": [1]}}],
		[{"op": "replace", "path": "/workload/usecases/security-tooling/passed_roles", "value": {"s3.amazonaws.com": ["config-org"]}}],
		[{"op": "replace", "path": "/workload/usecases/ops-notification", "value": "ops-"}],
		[{"op": "remove", "path": "/workload/usecases/security-tooling"}],
		[{"op": "add", "path": "/workload/usecases/other", "value": {"prefix": "oth-", "passed_to_services": ["x.amazonaws.com"]}}],
		[{"op": "replace", "path": "/workload/usecases", "value": {}}],
		[{"op": "replace", "path": "/workload/usecases", "value": [{"prefix": "ops-", "passed_to_services": ["x.amazonaws.com"]}]}],
		[{"op": "remove", "path": "/workload/usecases"}],
		[{"op": "add", "path": "/workload/usecase_iam_prefixes", "value": ["ops-"]}],
		[{"op": "add", "path": "/workload/passed_to_services", "value": ["chatbot.amazonaws.com"]}],
		[{"op": "replace", "path": "/workload/boundaries", "value": {}}],
		[{"op": "replace", "path": "/workload/boundaries", "value": {"ops-notification": boundary_address, "security-tooling": sec_boundary_address, "other": boundary_address}}],
		[{"op": "remove", "path": "/workload/security_tooling"}],
		[{"op": "replace", "path": "/workload/security_tooling", "value": ""}],
		[{"op": "replace", "path": "/workload/security_tooling", "value": security_tooling_read_address}],
		[{"op": "remove", "path": "/workload/security_tooling_read"}],
		[{"op": "replace", "path": "/workload/security_tooling_read", "value": workload_address}],
		[{"op": "remove", "path": "/workload/audit_evidence"}],
		[{"op": "replace", "path": "/workload/audit_evidence", "value": ""}],
		[{"op": "replace", "path": "/workload/audit_evidence", "value": security_tooling_address}],
		[{"op": "replace", "path": "/workload/usecases/audit-evidence/prefix", "value": "audit"}],
		[{"op": "remove", "path": "/workload/usecases/audit-evidence"}],
		[{"op": "remove", "path": "/workload/image_registry"}],
		[{"op": "replace", "path": "/workload/image_registry", "value": ""}],
		[{"op": "replace", "path": "/workload/image_registry", "value": image_registry_read_address}],
		[{"op": "remove", "path": "/workload/image_registry_read"}],
		[{"op": "replace", "path": "/workload/image_registry_read", "value": read_address}],
		[{"op": "remove", "path": "/workload/usecases/image-registry"}],
		[{"op": "remove", "path": "/workload/usecases/image-registry/passed_to_services"}],
		[{"op": "replace", "path": "/workload/usecases/image-registry/passed_to_services", "value": null}],
		[{"op": "replace", "path": "/workload/usecases/image-registry/passed_to_services", "value": [""]}],
		[{"op": "replace", "path": "/workload/usecases/image-registry/prefix", "value": "ops-ecr-"}],
		[{"op": "remove", "path": "/workload/apply_only_denies"}],
		[{"op": "replace", "path": "/workload/apply_only_denies", "value": [1]}],
		[{"op": "remove", "path": "/workload/env_only_apply_denies"}],
		[{"op": "replace", "path": "/workload/env_only_apply_denies", "value": []}],
		[{"op": "replace", "path": "/workload/env_only_apply_denies", "value": {"security": []}}],
		[{"op": "replace", "path": "/workload/env_only_apply_denies", "value": {"security": [""]}}],
		[{"op": "replace", "path": "/workload/env_only_apply_denies", "value": {"": ["DenyRegion"]}}],
		[{"op": "replace", "path": "/workload/env_only_apply_denies", "value": {"security": ["DenyBoundaryRemoval"]}}],
		[{"op": "remove", "path": "/workload/regional_denies"}],
		[{"op": "replace", "path": "/workload/regional_denies", "value": {}}],
		[{"op": "replace", "path": "/workload/regional_denies", "value": [""]}],
		[{"op": "replace", "path": "/workload/regional_denies", "value": ["DenyUndeclared"]}],
		[{"op": "replace", "path": "/workload/service_linked_roles", "value": "x"}],
		[{"op": "replace", "path": "/workload/service_linked_roles", "value": [""]}],
		[{"op": "replace", "path": "/workload/service_linked_roles", "value": []}],
		[{"op": "add", "path": "/workload/extra", "value": 1}],
		[{"op": "remove", "path": "/workload/policy_2"}],
		[{"op": "replace", "path": "/workload/policy_2", "value": ""}],
		[{"op": "replace", "path": "/workload/policy_2", "value": workload_address}],
		[{"op": "replace", "path": "/workload/policy_2", "value": read_address}],
		[{"op": "remove", "path": "/workload/read_policy_2"}],
		[{"op": "replace", "path": "/workload/read_policy_2", "value": ""}],
		[{"op": "replace", "path": "/workload/read_policy_2", "value": read_address}],
		[{"op": "replace", "path": "/workload/read_policy_2", "value": policy_2_address}],
		[{"op": "remove", "path": "/workload/policy_3"}],
		[{"op": "replace", "path": "/workload/policy_3", "value": ""}],
		[{"op": "replace", "path": "/workload/policy_3", "value": workload_address}],
		[{"op": "replace", "path": "/workload/policy_3", "value": policy_2_address}],
		[{"op": "remove", "path": "/workload/account_iam_writes"}],
		[{"op": "replace", "path": "/workload/account_iam_writes", "value": "iam:UpdateAccountPasswordPolicy"}],
		[{"op": "replace", "path": "/workload/account_iam_writes", "value": ["iam:*"]}],
		[{"op": "replace", "path": "/workload/account_iam_writes", "value": ["iam:Update*"]}],
		[{"op": "replace", "path": "/workload/account_iam_writes", "value": ["s3:PutAccountPublicAccessBlock"]}],
		[{"op": "replace", "path": "/workload/account_iam_writes", "value": ["iam:PutRolePolicy"]}],
		[{"op": "replace", "path": "/workload/account_iam_writes", "value": ["iam:CreateUser"]}],
		[{"op": "replace", "path": "/workload/account_iam_writes", "value": ["iam:GetAccountPasswordPolicy"]}],
		[{"op": "replace", "path": "/workload/account_iam_writes", "value": [1]}],
		[{"op": "replace", "path": "/workload/account_iam_writes", "value": ["iam:CreateAccountAlias"]}],
		[{"op": "remove", "path": "/workload/ungranted_actions"}],
		[{"op": "replace", "path": "/workload/ungranted_actions", "value": []}],
		[{"op": "replace", "path": "/workload/ungranted_actions", "value": "sns:DeleteTopic"}],
		[{"op": "replace", "path": "/workload/ungranted_actions", "value": [1]}],
		[{"op": "replace", "path": "/workload/ungranted_actions", "value": ["sns:Delete*"]}],
		[{"op": "replace", "path": "/workload/ungranted_actions", "value": ["*"]}],
		[{"op": "replace", "path": "/workload/ungranted_actions", "value": ["DeleteTopic"]}],
		[{"op": "replace", "path": "/workload/ungranted_actions", "value": ["sns:DeleteTopic", "sns:deletetopic"]}],
		[{"op": "remove", "path": "/apply_role"}],
	] {
		fixture.has(malformed, messages_for(valid_world, json.patch(decl, patch)))
	}
}

test_violation_input_missing if {
	every address in [workload_address, read_address, read_2_address, policy_2_address, policy_3_address, boundary_address, apply_address] {
		fixture.has(sprintf("[PLAN-AWP-00] %s が入力にありません", [address]), messages_for(without(valid_world, address), decl))
	}
	every address in [workload_address, security_tooling_address, security_tooling_read_address, sec_boundary_address, boundary_address] {
		fixture.has(sprintf("[PLAN-AWP-00] %s が入力にありません", [address]), security_messages_for(without(valid_security_world, address), decl))
	}
	every address in [workload_address, audit_evidence_address, audit_evidence_read_address, audit_evidence_2_address, audit_evidence_read_2_address, audit_boundary_address, boundary_address] {
		fixture.has(sprintf("[PLAN-AWP-00] %s が入力にありません", [address]), audit_messages_for(without(valid_audit_world, address), decl))
	}
	every address in [workload_address, image_registry_address, image_registry_read_address, ecr_boundary_address, boundary_address] {
		fixture.has(sprintf("[PLAN-AWP-00] %s が入力にありません", [address]), image_messages_for(without(valid_image_world, address), decl))
	}
}

test_violation_policy_name if {
	bad := res("aws_iam_policy", workload_address, {"name": "tabp-admin-workload", "arn": sprintf("%s:policy/tabp-admin-workload", [iam]), "policy": json.marshal({"Statement": valid_workload})})
	fixture.has(sprintf("[PLAN-AWP-00] %s の名前", [workload_address]), messages_for(array.concat(without(valid_world, workload_address), [bad]), decl))
}

test_violation_read_policy_name if {
	bad := res("aws_iam_policy", read_address, {"name": "tabp-admin-ci-apply-workload-2", "arn": sprintf("%s:policy/tabp-admin-ci-apply-workload-2", [iam]), "policy": json.marshal({"Statement": valid_read})})
	fixture.has(sprintf("[PLAN-AWP-00] %s の名前", [read_address]), messages_for(array.concat(without(valid_world, read_address), [bad]), decl))
}

test_violation_iam_write_in_read_policy if {
	every c in [
		["PLAN-AWP-01", {"Effect": "Allow", "Action": "iam:CreateRole", "Resource": sprintf("%s:role/tabp-admin-*", [iam]), "Condition": pb}],
		["PLAN-AWP-02", {"Effect": "Allow", "Action": "iam:CreateRole", "Resource": [ops_roles]}],
		["PLAN-AWP-03", {"Effect": "Allow", "Action": "iam:PassRole", "Resource": [ops_roles]}],
		["PLAN-AWP-04", {"Effect": "Allow", "Action": "iam:AttachRolePolicy", "Resource": [ops_roles], "Condition": pb}],
	] {
		bad := read_rc(array.concat(valid_read, [c[1]]))
		fixture.has(sprintf("[%s] p.json: %s の Allow が", [c[0], read_address]), messages_for(array.concat(without(valid_world, read_address), [bad]), decl))
	}
}

test_violation_read_policy_2_name if {
	bad := res("aws_iam_policy", read_2_address, {"name": "tabp-admin-ci-apply-workload-read", "arn": sprintf("%s:policy/tabp-admin-ci-apply-workload-read", [iam]), "policy": json.marshal({"Statement": valid_read_2})})
	fixture.has(sprintf("[PLAN-AWP-00] %s の名前", [read_2_address]), messages_for(array.concat(without(valid_world, read_2_address), [bad]), decl))
}

test_violation_iam_write_in_read_policy_2 if {
	bad := read_2_rc(array.concat(valid_read_2, [{"Effect": "Allow", "Action": "iam:CreateRole", "Resource": sprintf("%s:role/tabp-admin-*", [iam]), "Condition": pb}]))
	fixture.has(sprintf("[PLAN-AWP-01] p.json: %s の Allow が", [read_2_address]), messages_for(array.concat(without(valid_world, read_2_address), [bad]), decl))
}

test_violation_read_policy_2_unknown_arn if {
	bad := json.patch(read_2_rc(valid_read_2), [{"op": "remove", "path": "/change/after/arn"}])
	fixture.has(sprintf("[PLAN-AWP-00] %s の ARN が plan で決まっていません", [read_2_address]), messages_for(array.concat(without(valid_world, read_2_address), [bad]), decl))
}

test_violation_policy_3_name if {
	bad := res("aws_iam_policy", policy_3_address, {"name": "tabp-admin-ci-apply-workload-2", "arn": sprintf("%s:policy/tabp-admin-ci-apply-workload-2", [iam]), "policy": json.marshal({"Statement": valid_policy_3})})
	fixture.has(sprintf("[PLAN-AWP-00] %s の名前", [policy_3_address]), messages_for(array.concat(without(valid_world, policy_3_address), [bad]), decl))
}

test_violation_iam_write_in_policy_3 if {
	bad := policy_3_rc(array.concat(valid_policy_3, [{"Effect": "Allow", "Action": "iam:CreateRole", "Resource": sprintf("%s:role/tabp-admin-*", [iam]), "Condition": pb}]))
	fixture.has(sprintf("[PLAN-AWP-01] p.json: %s の Allow が", [policy_3_address]), messages_for(array.concat(without(valid_world, policy_3_address), [bad]), decl))
}

test_violation_policy_3_unknown_arn if {
	bad := json.patch(policy_3_rc(valid_policy_3), [{"op": "remove", "path": "/change/after/arn"}])
	fixture.has(sprintf("[PLAN-AWP-00] %s の ARN が plan で決まっていません", [policy_3_address]), messages_for(array.concat(without(valid_world, policy_3_address), [bad]), decl))
}

test_violation_read_policy_unknown_arn if {
	bad := json.patch(read_rc(valid_read), [{"op": "remove", "path": "/change/after/arn"}])
	fixture.has(sprintf("[PLAN-AWP-00] %s の ARN が plan で決まっていません", [read_address]), messages_for(array.concat(without(valid_world, read_address), [bad]), decl))
}

test_violation_read_policy_same_as_policy if {
	d := json.patch(decl, [{"op": "replace", "path": "/workload/read_policy", "value": workload_address}])
	fixture.has(malformed, messages_for(valid_world, d))
}

test_violation_read_policy_malformed_declaration if {
	every v in ["", 1, [read_address], null, {}] {
		d := json.patch(decl, [{"op": "replace", "path": "/workload/read_policy", "value": v}])
		fixture.has("[PLAN-AWP-00] data.policy_plan.deployment_identity.workload が無いか", messages_for(valid_world, d))
	}
}

test_violation_read_policy_undeclared if {
	d := json.patch(decl, [{"op": "remove", "path": "/workload/read_policy"}])
	fixture.has("[PLAN-AWP-00] data.policy_plan.deployment_identity.workload が無いか", messages_for(valid_world, d))
}

test_violation_unknown_arns if {
	bad_workload := json.patch(workload_rc(valid_workload), [{"op": "remove", "path": "/change/after/arn"}])
	fixture.has(sprintf("[PLAN-AWP-00] %s の ARN が plan で決まっていないか", [workload_address]), messages_for(array.concat(without(valid_world, workload_address), [bad_workload]), decl))
	bad_boundary := json.patch(boundary_rc(valid_boundary), [{"op": "remove", "path": "/change/after/arn"}])
	fixture.has(sprintf("[PLAN-AWP-00] %s の ARN が plan で決まっていません", [boundary_address]), messages_for(array.concat(without(valid_world, boundary_address), [bad_boundary]), decl))
}

test_violation_boundary_instance_count if {
	extra := res("aws_iam_policy", sprintf("%saws_iam_policy.boundary[\"other\"]", [g]), {"name": "tabp-admin-ci-boundary-other", "arn": sprintf("%s:policy/tabp-admin-ci-boundary-other", [iam]), "policy": json.marshal({"Statement": valid_boundary})})
	fixture.has("[PLAN-AWP-00] plan の boundary の instance", messages_for(array.concat(valid_world, [extra]), decl))
}

# --- PLAN-AWP-01: IAM の書き込みの Resource ---

awp01(r) := sprintf("[PLAN-AWP-01] p.json: %s の Allow が iam:putrolepolicy を %s に許しています", [workload_address, r])

test_violation_iam_write_resource if {
	every r in [
		sprintf("%s:role/tabp-admin-*", [iam]),
		sprintf("%s:role/tabp-admin-ci-*", [iam]),
		sprintf("%s:role/tabp-admin-OPS-*", [iam]),
		sprintf("%s:role/tabp-admin-ops-Foo", [iam]),
		sprintf("%s:role/tabp-admin-ops-", [iam]),
		sprintf("%s:role/", [iam]),
		sprintf("%s:role/tabp-admin-ops-/x", [iam]),
		sprintf("%s:role/tabp-admin-ops-a/*", [iam]),
		"arn:aws:iam::210987654321:role/tabp-admin-ops-*",
		sprintf("%s:user/tabp-admin-ops-x", [iam]),
		sprintf("%s:role/*tabp-admin-ops-x", [iam]),
		sprintf("%s:role/x-tabp-admin-ops-x", [iam]),
		sprintf("%s:policy/*tabp-admin-ops-x", [iam]),
		sprintf("%s:policy/x-tabp-admin-ops-x", [iam]),
		sprintf("x%s", [ops_roles]),
		"*",
	] {
		fixture.has(awp01(r), messages(replace(valid_workload, 1, {"Effect": "Allow", "Action": "iam:PutRolePolicy", "Resource": r, "Condition": pb})))
	}
}

test_violation_iam_write_wildcard_action if {
	every a in ["iam:Create*", "*:CreateRole", "?am:CreateRole", "*:CreatePolicy", "*", "i*:*"] {
		s := {"Effect": "Allow", "Action": a, "Resource": sprintf("%s:role/tabp-admin-*", [iam])}
		fixture.has(sprintf("[PLAN-AWP-01] p.json: %s の Allow が %s を", [workload_address, lower(a)]), messages(array.concat(valid_workload, [s])))
	}
}

test_pass_iam_reads_outside_usecase if {
	s := {"Effect": "Allow", "Action": ["iam:GenerateCredentialReport", "iam:SimulatePrincipalPolicy", "iam:GetRole"], "Resource": sprintf("%s:role/other", [iam])}
	count([m | some m in messages(array.concat(valid_workload, [s])); contains(m, "PLAN-AWP-01")]) == 0
}

# 名前の wildcard は書き込みに当たりうるので、読み取りの動詞で始まっても書き込みとする。
test_violation_iam_read_wildcard_outside_usecase if {
	s := {"Effect": "Allow", "Action": "iam:Get*", "Resource": sprintf("%s:role/other", [iam])}
	fixture.has(sprintf("[PLAN-AWP-01] p.json: %s の Allow が iam:get* を", [workload_address]), messages(array.concat(valid_workload, [s])))
}

test_pass_deny_statements_ignored if {
	s := {"Effect": "Deny", "Action": ["iam:PassRole", "iam:CreateRole", "iam:AttachRolePolicy"], "Resource": "*"}
	count(messages(array.concat(valid_workload, [s]))) == 0
}

test_violation_second_element if {
	other_role := sprintf("%s:role/tabp-admin-*", [iam])
	other_policy := sprintf("%s:policy/tabp-admin-ci-*", [iam])
	fixture.has(sprintf("[PLAN-AWP-01] p.json: %s の Allow が iam:putrolepolicy を %s に", [workload_address, other_role]), messages(replace(valid_workload, 1, {"Effect": "Allow", "Action": ["iam:CreateRole", "iam:PutRolePolicy"], "Resource": [ops_roles, other_role], "Condition": pb})))
	fixture.has(sprintf("[PLAN-AWP-02] p.json: %s の Allow が iam:createrole を", [workload_address]), messages(replace(valid_workload, 1, {"Effect": "Allow", "Action": ["iam:GetRole", "iam:CreateRole"], "Resource": [ops_roles]})))
	fixture.has(sprintf("[PLAN-AWP-03] p.json: %s の Allow が iam:PassRole", [workload_address]), messages(replace(valid_workload, 4, {"Effect": "Allow", "Action": ["iam:GetRole", "iam:PassRole"], "Resource": [ops_roles], "Condition": {"StringEquals": {"iam:PassedToService": ["scheduler.amazonaws.com", "ec2.amazonaws.com"]}}})))
	fixture.has(sprintf("[PLAN-AWP-04] p.json: %s の Allow が iam:AttachRolePolicy", [workload_address]), messages(replace(valid_workload, 2, {"Effect": "Allow", "Action": ["iam:CreateRole", "iam:AttachRolePolicy"], "Resource": [ops_roles], "Condition": object.union(pb, {"ArnLike": {"iam:PolicyARN": [ops_policies, other_policy]}})})))
}

test_pass_other_service_wildcard if {
	count(messages(array.concat(valid_workload, [{"Effect": "Allow", "Action": "s?s:CreateTopic", "Resource": "arn:aws:sns:ap-northeast-1:123456789012:tabp-admin-ops-notification"}]))) == 0
}

test_violation_service_linked_role_outside_declaration if {
	every s in [
		{"Effect": "Allow", "Action": "iam:CreateServiceLinkedRole", "Resource": slr},
		{"Effect": "Allow", "Action": "iam:CreateServiceLinkedRole", "Resource": slr, "Condition": {"StringEquals": {"iam:AWSServiceName": "other.amazonaws.com"}}},
		{"Effect": "Allow", "Action": "iam:CreateServiceLinkedRole", "Resource": sprintf("%s:role/aws-service-role/other.amazonaws.com/X", [iam]), "Condition": {"StringEquals": {"iam:AWSServiceName": "other.amazonaws.com"}}},
		{"Effect": "Allow", "Action": "iam:CreateServiceLinkedRole", "Resource": sprintf("%s/*", [slr]), "Condition": slr_condition},
		{"Effect": "Allow", "Action": "iam:CreateServiceLinkedRole", "Resource": sprintf("%s:role/aws-service-role/management.chatbot.amazonaws.com/*", [iam]), "Condition": slr_condition},
		{"Effect": "Allow", "Action": "iam:CreateServiceLinkedRole", "Resource": "arn:aws:iam::210987654321:role/aws-service-role/management.chatbot.amazonaws.com/AWSServiceRoleForAWSChatbot", "Condition": slr_condition},
		{"Effect": "Allow", "Action": "iam:PutRolePolicy", "Resource": slr, "Condition": slr_condition},
		{"Effect": "Allow", "Action": "iam:CreateServiceLinkedRole", "Resource": slr, "Condition": {"StringEquals": {"iam:AWSServiceName": ["management.chatbot.amazonaws.com", "other.amazonaws.com"]}}},
	] {
		fixture.has("[PLAN-AWP-01] ", messages(replace(valid_workload, 5, s)))
	}
}

# --- PLAN-AWP-02: role の書き込みの boundary の条件 ---

test_role_writes_pinned if {
	count(p.role_writes) == 10
}

test_pass_every_role_write_with_boundary if {
	s := {"Effect": "Allow", "Action": [a | some a in p.role_writes], "Resource": [ops_roles], "Condition": object.union(pb, {"ArnLike": {"iam:PolicyARN": [ops_policies]}})}
	count(messages(replace(valid_workload, 1, s))) == 0
}

test_violation_role_write_without_boundary if {
	every a in array.concat([a | some a in p.role_writes], ["iam:*", "iam:Create*"]) {
		every c in [
			{},
			{"StringEquals": {"iam:PermissionsBoundary": []}},
			{"StringEquals": {"iam:PermissionsBoundary": [sprintf("%s:policy/other", [iam])]}},
			{"StringEquals": {"iam:PermissionsBoundary": [boundary_arn, sprintf("%s:policy/other", [iam])]}},
			{"StringEqualsIfExists": {"iam:PermissionsBoundary": [boundary_arn]}},
			{"StringLike": {"iam:PermissionsBoundary": [boundary_arn]}},
		] {
			s := {"Effect": "Allow", "Action": a, "Resource": [ops_roles], "Condition": c}
			fixture.has(sprintf("[PLAN-AWP-02] p.json: %s の Allow が %s を", [workload_address, lower(a)]), messages(replace(valid_workload, 1, s)))
		}
	}
}

test_pass_boundary_as_string if {
	s := {"Effect": "Allow", "Action": "iam:CreateRole", "Resource": [ops_roles], "Condition": {"StringEquals": {"iam:PermissionsBoundary": boundary_arn}}}
	count(messages(replace(valid_workload, 1, s))) == 0
}

# --- PLAN-AWP-03: PassRole ---

test_violation_pass_role_service if {
	every c in [
		{},
		{"StringEquals": {"iam:PassedToService": []}},
		{"StringLike": {"iam:PassedToService": "*"}},
		{"StringEquals": {"iam:PassedToService": ["ec2.amazonaws.com"]}},
		{"StringEquals": {"iam:PassedToService": ["scheduler.amazonaws.com", "ec2.amazonaws.com"]}},
	] {
		s := {"Effect": "Allow", "Action": "iam:PassRole", "Resource": [ops_roles], "Condition": c}
		fixture.has(sprintf("[PLAN-AWP-03] p.json: %s の Allow が iam:PassRole", [workload_address]), messages(replace(valid_workload, 4, s)))
	}
}

test_violation_pass_role_wildcard_action if {
	every a in ["iam:Pass*", "iam:*", "*:PassRole"] {
		s := {"Effect": "Allow", "Action": a, "Resource": [ops_roles]}
		fixture.has(sprintf("[PLAN-AWP-03] p.json: %s の Allow が iam:PassRole", [workload_address]), messages(replace(valid_workload, 4, s)))
	}
}

test_pass_pass_role_declared_services if {
	s := {"Effect": "Allow", "Action": "iam:PassRole", "Resource": [ops_roles], "Condition": {"StringEquals": {"iam:PassedToService": ["chatbot.amazonaws.com", "scheduler.amazonaws.com"]}}}
	count(messages(replace(valid_workload, 4, s))) == 0
}

# --- PLAN-AWP-04: AttachRolePolicy の iam:PolicyARN ---

test_violation_attach_policy_arn if {
	every c in [
		pb,
		object.union(pb, {"ArnLike": {"iam:PolicyARN": []}}),
		object.union(pb, {"ArnLike": {"iam:PolicyARN": ["arn:aws:iam::aws:policy/*"]}}),
		object.union(pb, {"ArnLike": {"iam:PolicyARN": [sprintf("%s:policy/tabp-admin-ci-*", [iam])]}}),
		object.union(pb, {"ArnLike": {"iam:PolicyARN": [ops_roles]}}),
		object.union(pb, {"ArnEquals": {"iam:PolicyARN": [sprintf("%s:policy/tabp-admin-ci-apply-workload", [iam])]}}),
		object.union(pb, {"ArnNotLike": {"iam:PolicyARN": [sprintf("%s:policy/tabp-admin-ci-*", [iam])]}}),
	] {
		s := {"Effect": "Allow", "Action": "iam:AttachRolePolicy", "Resource": [ops_roles], "Condition": c}
		fixture.has(sprintf("[PLAN-AWP-04] p.json: %s の Allow が iam:AttachRolePolicy", [workload_address]), messages(replace(valid_workload, 2, s)))
	}
}

test_violation_attach_wildcard_action if {
	every a in ["iam:Attach*", "iam:*", "*:AttachRolePolicy"] {
		s := {"Effect": "Allow", "Action": a, "Resource": [ops_roles], "Condition": pb}
		fixture.has(sprintf("[PLAN-AWP-04] p.json: %s の Allow が iam:AttachRolePolicy", [workload_address]), messages(replace(valid_workload, 2, s)))
	}
}

test_pass_attach_policy_arn_equals if {
	s := {"Effect": "Allow", "Action": "iam:AttachRolePolicy", "Resource": [ops_roles], "Condition": object.union(pb, {"ArnEquals": {"iam:PolicyARN": [sprintf("%s:policy/tabp-admin-ops-chat-read", [iam])]}})}
	count(messages(replace(valid_workload, 2, s))) == 0
}

# --- PLAN-AWP-05: boundary の Deny と apply の role の Deny ---

awp05 := sprintf("[PLAN-AWP-05] p.json: %s の Deny が、apply の role %s の Deny", [boundary_address, apply_address])

test_violation_boundary_deny_missing if {
	fixture.has(awp05, messages_for(world(valid_workload, array.concat(boundary_allow, [bootstrap_denies[0]]), valid_apply), decl))
}

test_violation_boundary_deny_extra if {
	extra := {"Sid": "DenyOther", "Effect": "Deny", "Action": "*", "Resource": "arn:aws:s3:::x"}
	fixture.has(awp05, messages_for(world(valid_workload, array.concat(valid_boundary, [extra]), valid_apply), decl))
}

test_violation_boundary_deny_differs if {
	changed := json.patch(bootstrap_denies[1], [{"op": "replace", "path": "/Resource", "value": ["arn:aws:iam::123456789012:role/other"]}])
	fixture.has(awp05, messages_for(world(valid_workload, array.concat(boundary_allow, [bootstrap_denies[0], changed]), valid_apply), decl))
}

test_violation_apply_only_deny_in_boundary if {
	fixture.has(awp05, messages_for(world(valid_workload, array.concat(valid_boundary, apply_only), valid_apply), decl))
}

# boundary と apply の role の両方に Deny が無ければ一致してしまうので、apply の role の共有の Deny が無いことを落とす。
test_violation_no_shared_deny if {
	msgs := messages_for(world(valid_workload, boundary_allow, apply_only), decl)
	fixture.has(sprintf("[PLAN-AWP-05] apply の role の %s に、boundary と共有する Deny", [apply_address]), msgs)
}

test_violation_apply_only_deny_missing if {
	msgs := messages_for(world(valid_workload, valid_boundary, bootstrap_denies), decl)
	fixture.has(sprintf("[PLAN-AWP-05] apply の role の %s に、宣言した apply の role だけの Deny DenyBoundaryRemoval がありません", [apply_address]), msgs)
	fixture.has(sprintf("[PLAN-AWP-05] apply の role の %s が、iam:DeleteRolePermissionsBoundary を", [apply_address]), msgs)
}

# env を限った apply の role だけの Deny（env_only_apply_denies）。env security に限って宣言する。
env_deny := {"Sid": "DenyRegion", "Effect": "Deny", "Action": "guardduty:ListDetectors", "Resource": "*", "Condition": {"StringNotEquals": {"aws:RequestedRegion": ["ap-northeast-1"]}}}

env_decl := json.patch(decl, [{"op": "replace", "path": "/workload/env_only_apply_denies", "value": {"security": ["DenyRegion"]}}])

env_deny_missing := sprintf("[PLAN-AWP-05] apply の role の %s に、宣言した apply の role だけの Deny DenyRegion がありません", [apply_address])

env_deny_present := sprintf("[PLAN-AWP-05] apply の role の %s に、env [\"security\"] に限った Deny DenyRegion が在ります", [apply_address])

with_env_deny(rcs) := array.concat(without(rcs, apply_address), [apply_rc(array.concat(valid_apply, [env_deny]))])

# security の instance では在ることを求め、boundary と比べる集合から除く（boundary に無くても AWP-05 の一致の違反にならない）。
test_pass_env_apply_deny_in_its_env if {
	# sample:replace-begin
	msgs := messages_for(with_env_deny(valid_security_world), env_decl) with data.plan.lib.instance_env as "security" with p.sample_env_only_apply_denies as {}

	# sample:replace-with
	# = msgs := messages_for(with_env_deny(valid_security_world), env_decl) with data.plan.lib.instance_env as "security"
	# sample:replace-end
	count([m | some m in msgs; contains(m, "PLAN-AWP-05")]) == 0
}

test_violation_env_apply_deny_missing_in_its_env if {
	msgs := messages_for(valid_security_world, env_decl) with data.plan.lib.instance_env as "security"
	fixture.has(env_deny_missing, msgs)
}

# ほかの env の instance では、在れば落とし、無ければ求めない。
test_violation_env_apply_deny_in_other_env if {
	msgs := messages_for(with_env_deny(valid_image_world), env_decl) with data.plan.lib.instance_env as "dev"
	fixture.has(env_deny_present, msgs)
}

test_pass_env_apply_deny_absent_in_other_env if {
	msgs := messages_for(valid_image_world, env_decl) with data.plan.lib.instance_env as "dev"
	count([m | some m in msgs; contains(m, "PLAN-AWP-05")]) == 0
}

# env を持たない正規の instance（reference の管理アカウントの形）では、どの env の分もほかの env の分として読む
# （lib.env_excluded と同じ）。在ることを求めず、在れば落とす。
test_violation_env_apply_deny_in_canonical if {
	msgs := messages_for(with_env_deny(valid_world), env_decl)
	fixture.has(env_deny_present, msgs)
	not fixture.has(env_deny_missing, msgs)
}

test_pass_env_apply_deny_absent_in_canonical if {
	msgs := messages_for(valid_world, env_decl)
	count([m | some m in msgs; contains(m, "PLAN-AWP-05")]) == 0
}

# リージョンを限る Deny（regional_denies）は、apply の role の partition がリージョンの集合を持つときだけ求める。
regional_decl := json.patch(env_decl, [{"op": "replace", "path": "/workload/regional_denies", "value": ["DenyRegion"]}])

# apply の role の inline policy の ARN だけを替える。ほかの文書は aws のまま。
in_partition(statements, partition) := [json.unmarshal(strings.replace_n({"arn:aws:": sprintf("arn:%s:", [partition])}, json.marshal(st))) | some st in statements]

apply_world(statements) := array.concat(without(valid_security_world, apply_address), [apply_rc(statements)])

security_msgs(statements, d) := msgs if {
	msgs := messages_for(apply_world(statements), d) with data.plan.lib.instance_env as "security"
}

# 宣言 default_regions を差し替えて評価する。
security_msgs_regions(statements, d, regions) := msgs if {
	msgs := p.deny with input as fixture.plan(apply_world(statements)) with data.policy_plan as object.union(object.remove(data.policy_plan, ["deployment_identity", "default_regions"]), {"deployment_identity": d, "default_regions": regions}) with data.plan.lib.instance_env as "security"
}

test_violation_regional_deny_missing_in_region_set_partition if {
	fixture.has(env_deny_missing, security_msgs(valid_apply, regional_decl))
}

test_pass_regional_deny_absent_without_region_set if {
	every partition in ["aws-us-gov", "aws-cn"] {
		not fixture.has(env_deny_missing, security_msgs(in_partition(valid_apply, partition), regional_decl))
	}
}

# 宣言 regional_denies に無い Deny は、集合を持たない partition でも求める。
test_violation_env_deny_missing_without_region_set if {
	fixture.has(env_deny_missing, security_msgs(in_partition(valid_apply, "aws-us-gov"), env_decl))
}

# partition を1つに決められなければ（ARN の partition が混ざる、ARN が無い）、求める。
test_violation_regional_deny_missing_when_partition_undecided if {
	mixed := array.concat(in_partition([bootstrap_denies[0]], "aws-us-gov"), array.concat([bootstrap_denies[1]], apply_only))
	fixture.has(env_deny_missing, security_msgs(mixed, regional_decl))
	fixture.has(env_deny_missing, security_msgs(apply_only, regional_decl))
}

# 宣言 default_regions に key が在れば、集合が空でも、その partition は集合を持つものとして求める（repository-wide/ADR-0209
# 決定4 は key の無い partition を外す）。
test_violation_regional_deny_missing_when_partition_key_empty if {
	regions := object.union(data.policy_plan.default_regions, {"aws-us-gov": []})
	fixture.has(env_deny_missing, security_msgs_regions(in_partition(valid_apply, "aws-us-gov"), regional_decl, regions))
}

# NotResource にだけ在る ARN の partition でも決める。
test_pass_regional_deny_absent_with_not_resource_partition if {
	not_resource := [{"Sid": "DenyOthers", "Effect": "Deny", "Action": "iam:PassRole", "NotResource": "arn:aws-us-gov:iam::123456789012:role/x"}]
	not fixture.has(env_deny_missing, security_msgs(array.concat(apply_only, not_resource), regional_decl))
}

# 実の宣言の regional_denies の4つ（apply_only_denies の2つと、env security の2つ）。
real_regional := data.policy_plan.deployment_identity.workload.regional_denies

real_regional_decl := json.patch(decl, [
	{"op": "replace", "path": "/workload/apply_only_denies", "value": ["DenyBoundaryRemoval", "DenyBaselineOutsideRegions", "DenyBaselineOutsideUsedRegions"]},
	{"op": "replace", "path": "/workload/env_only_apply_denies", "value": {"security": ["DenyFindingExportOutsideUsedRegions", "DenyMacieOutsideUsedRegions"]}},
	{"op": "replace", "path": "/workload/regional_denies", "value": real_regional},
])

regional_deny_statement(sid) := {"Sid": sid, "Effect": "Deny", "Action": "macie2:GetMember", "Resource": "*", "Condition": {"StringNotEquals": {"aws:RequestedRegion": ["ap-northeast-1"]}}}

# sample:replace-begin
regional_statements := [regional_deny_statement(sid) | some sid in array.concat(real_regional, ["DenySecurityHubOutsideUsedRegions"])]

# sample:replace-with
# = regional_statements := [regional_deny_statement(sid) | some sid in real_regional]
# sample:replace-end

missing_msg(sid) := sprintf("[PLAN-AWP-05] apply の role の %s に、宣言した apply の role だけの Deny %s がありません", [apply_address, sid])

test_real_regional_denies_declared if {
	sort(real_regional) == ["DenyBaselineOutsideRegions", "DenyBaselineOutsideUsedRegions", "DenyFindingExportOutsideUsedRegions", "DenyMacieOutsideUsedRegions"]
}

test_pass_real_regional_denies_present if {
	count(security_msgs(array.concat(valid_apply, regional_statements), real_regional_decl)) == 0
}

test_violation_real_regional_deny_missing if {
	every sid in real_regional {
		msgs := security_msgs(array.concat(valid_apply, [st | some st in regional_statements; st.Sid != sid]), real_regional_decl)
		fixture.has(missing_msg(sid), msgs)
	}
}

# 集合を持たない partition では4つだけを外し、宣言のほかの apply の role だけの Deny は求める。
test_real_regional_denies_exempt_without_region_set if {
	msgs := security_msgs(in_partition(bootstrap_denies, "aws-cn"), real_regional_decl)
	every sid in real_regional {
		not fixture.has(missing_msg(sid), msgs)
	}
	fixture.has(missing_msg("DenyBoundaryRemoval"), msgs)
}

# sample:begin
# このリポジトリの開発に使う組織の、security の Security Hub CSPM の標準の購読の Deny（sample_env_only_apply_denies）。
real_without_securityhub := [st | some st in regional_statements; st.Sid != "DenySecurityHubOutsideUsedRegions"]

test_violation_sample_securityhub_deny_missing_in_security if {
	fixture.has(missing_msg("DenySecurityHubOutsideUsedRegions"), security_msgs(array.concat(valid_apply, real_without_securityhub), real_regional_decl))
}

test_pass_sample_securityhub_deny_present_in_security if {
	not fixture.has(missing_msg("DenySecurityHubOutsideUsedRegions"), security_msgs(array.concat(valid_apply, regional_statements), real_regional_decl))
}

test_pass_sample_securityhub_deny_exempt_without_region_set if {
	not fixture.has(missing_msg("DenySecurityHubOutsideUsedRegions"), security_msgs(in_partition(bootstrap_denies, "aws-cn"), real_regional_decl))
}

# 宣言（JSON）が env を限った Deny を1つも持たなくても、security では sample の Deny を求める。
no_env_decl := json.patch(decl, [
	{"op": "replace", "path": "/workload/env_only_apply_denies", "value": {}},
	{"op": "replace", "path": "/workload/regional_denies", "value": []},
])

# 宣言 default_regions は aws の集合を持つ fixture に固定する（実物の宣言から key が消えても、このケースの条件は変わらない）。
aws_region_sets := {"aws": ["ap-northeast-1", "us-east-1"]}

test_violation_sample_securityhub_deny_missing_without_declared_env if {
	fixture.has(missing_msg("DenySecurityHubOutsideUsedRegions"), security_msgs_regions(valid_apply, no_env_decl, aws_region_sets))
}

test_violation_sample_securityhub_deny_outside_security_without_declared_env if {
	msgs := p.deny with input as fixture.plan(apply_world(array.concat(valid_apply, [regional_deny_statement("DenySecurityHubOutsideUsedRegions")]))) with data.policy_plan as object.union(object.remove(data.policy_plan, ["deployment_identity", "default_regions"]), {"deployment_identity": no_env_decl, "default_regions": aws_region_sets}) with data.plan.lib.instance_env as "dev"
	fixture.has(sprintf("[PLAN-AWP-05] apply の role の %s に、env [\"security\"] に限った Deny DenySecurityHubOutsideUsedRegions が在ります", [apply_address]), msgs)
}

# 宣言（JSON）と sample の宣言が同じ Sid を別の env に宣言すると、違反の文は両方の env を示す。
test_violation_sample_securityhub_deny_envs_listed_from_both_declarations if {
	stg_decl := json.patch(no_env_decl, [{"op": "replace", "path": "/workload/env_only_apply_denies", "value": {"stg": ["DenySecurityHubOutsideUsedRegions"], "prd": ["DenyOtherRegion"]}}])
	msgs := p.deny with input as fixture.plan(apply_world(array.concat(valid_apply, [regional_deny_statement("DenySecurityHubOutsideUsedRegions")]))) with data.policy_plan as object.union(object.remove(data.policy_plan, ["deployment_identity", "default_regions"]), {"deployment_identity": stg_decl, "default_regions": aws_region_sets}) with data.plan.lib.instance_env as "dev"
	fixture.has(sprintf("[PLAN-AWP-05] apply の role の %s に、env [\"security\", \"stg\"] に限った Deny DenySecurityHubOutsideUsedRegions が在ります", [apply_address]), msgs)
}

test_violation_sample_securityhub_deny_outside_security if {
	msgs := messages_for(apply_world(array.concat(valid_apply, [regional_deny_statement("DenySecurityHubOutsideUsedRegions")])), real_regional_decl) with data.plan.lib.instance_env as "dev"
	fixture.has(sprintf("[PLAN-AWP-05] apply の role の %s に、env [\"security\"] に限った Deny DenySecurityHubOutsideUsedRegions が在ります", [apply_address]), msgs)
}

# sample:end
test_violation_boundary_removal_deny_shape if {
	every s in [
		{"Sid": "DenyBoundaryRemoval", "Effect": "Deny", "Action": "iam:DeleteRolePermissionsBoundary", "Resource": ops_roles},
		{"Sid": "DenyBoundaryRemoval", "Effect": "Deny", "Action": "iam:DeleteRolePolicy", "Resource": "*"},
		{"Sid": "DenyBoundaryRemoval", "Effect": "Deny", "Action": "iam:DeleteRolePermissionsBoundary", "Resource": "*", "Condition": {"Bool": {"aws:SecureTransport": "true"}}},
		{"Sid": "DenyBoundaryRemoval", "Effect": "Deny", "Action": "iam:DeleteRolePermissionsBoundary", "NotResource": "arn:aws:iam::123456789012:role/x"},
	] {
		msgs := messages_for(world(valid_workload, valid_boundary, array.concat(bootstrap_denies, [s])), decl)
		fixture.has(sprintf("[PLAN-AWP-05] apply の role の %s が、iam:DeleteRolePermissionsBoundary を", [apply_address]), msgs)
	}
}

test_pass_boundary_removal_deny_forms if {
	s := {"Sid": "DenyBoundaryRemoval", "Effect": "Deny", "Action": ["IAM:DeleteRolePermissionsBoundary"], "Resource": ["*"]}
	count(messages_for(world(valid_workload, valid_boundary, array.concat(array.concat(bootstrap_denies, [s]), state_key_read)), decl)) == 0
}

# --- 3つ目の policy（account-baseline の管理。deployment-identity/ADR-0201 決定17・21）---

messages_2(statements) := messages_for(array.concat(without(valid_world, policy_2_address), [policy_2_rc(statements)]), decl)

test_violation_policy_2_name if {
	bad := res("aws_iam_policy", policy_2_address, {"name": "tabp-admin-ci-apply-workload-3", "arn": sprintf("%s:policy/tabp-admin-ci-apply-workload-3", [iam]), "policy": json.marshal({"Statement": valid_policy_2})})
	fixture.has(sprintf("[PLAN-AWP-00] %s の名前", [policy_2_address]), messages_for(array.concat(without(valid_world, policy_2_address), [bad]), decl))
}

test_violation_policy_2_unknown_arn if {
	bad := json.patch(policy_2_rc(valid_policy_2), [{"op": "remove", "path": "/change/after/arn"}])
	fixture.has(sprintf("[PLAN-AWP-00] %s の ARN が plan で決まっていません", [policy_2_address]), messages_for(array.concat(without(valid_world, policy_2_address), [bad]), decl))
}

# 3つ目の policy の文が workload_allows に入らないと、IAM の書き込みの検査は付いた policy を見ずに緑になる。
test_violation_iam_write_in_policy_2 if {
	s := {"Effect": "Allow", "Action": "iam:PutRolePolicy", "Resource": sprintf("%s:role/tabp-admin-ci-apply", [iam])}
	fixture.has(sprintf("[PLAN-AWP-01] p.json: %s の Allow が iam:putrolepolicy", [policy_2_address]), messages_2(array.concat(valid_policy_2, [s])))
}

test_violation_account_iam_write_outside_declaration if {
	every s in [
		{"Effect": "Allow", "Action": "iam:DeleteAccountPasswordPolicy", "Resource": "*"},
		{"Effect": "Allow", "Action": "iam:EnableOrganizationsRootSessions", "Resource": "*"},
		{"Effect": "Allow", "Action": "iam:UpdateAccountPasswordPolicy", "Resource": sprintf("%s:role/tabp-admin-ci-apply", [iam])},
	] {
		fixture.has(sprintf("[PLAN-AWP-01] p.json: %s の Allow が", [policy_2_address]), messages_2(array.concat(valid_policy_2, [s])))
	}
	d := json.patch(decl, [{"op": "replace", "path": "/workload/account_iam_writes", "value": []}])
	fixture.has(sprintf("[PLAN-AWP-01] p.json: %s の Allow が iam:updateaccountpasswordpolicy を * に許しています", [policy_2_address]), messages_for(valid_world, d))
}

test_violation_pass_service_linked_role_outside_declaration if {
	every s in [
		{"Effect": "Allow", "Action": "iam:PassRole", "Resource": config_slr},
		{"Effect": "Allow", "Action": "iam:PassRole", "Resource": config_slr, "Condition": {"StringEquals": {"iam:PassedToService": "scheduler.amazonaws.com"}}},
		{"Effect": "Allow", "Action": "iam:PassRole", "Resource": config_slr, "Condition": {"StringEquals": {"iam:AWSServiceName": "config.amazonaws.com"}}},
		{"Effect": "Allow", "Action": "iam:PassRole", "Resource": sprintf("%s:role/aws-service-role/config.amazonaws.com/*", [iam]), "Condition": {"StringEquals": {"iam:PassedToService": "config.amazonaws.com"}}},
	] {
		fixture.has(sprintf("[PLAN-AWP-01] p.json: %s の Allow が iam:passrole", [policy_2_address]), messages_2(replace(valid_policy_2, 1, s)))
	}
	d := json.patch(decl, [{"op": "replace", "path": "/workload/service_linked_roles", "value": ["management.chatbot.amazonaws.com"]}])
	fixture.has(sprintf("[PLAN-AWP-01] p.json: %s の Allow が iam:passrole", [policy_2_address]), messages_for(valid_world, d))
}

# service-linked role を渡す文の免除が、usecase の role を同じサービスへ渡す文に及ばないこと。
test_violation_pass_usecase_role_to_slr_service if {
	every s in [
		{"Effect": "Allow", "Action": "iam:PassRole", "Resource": [ops_roles], "Condition": {"StringEquals": {"iam:PassedToService": "config.amazonaws.com"}}},
		{"Effect": "Allow", "Action": "iam:PassRole", "Resource": [config_slr, ops_roles], "Condition": {"StringEquals": {"iam:PassedToService": "config.amazonaws.com"}}},
	] {
		fixture.has(sprintf("[PLAN-AWP-03] p.json: %s の Allow が iam:PassRole", [policy_2_address]), messages_2(array.concat(valid_policy_2, [s])))
	}
}

# Resource の無い文は免除の every を空で満たす。免除が count で外れることを固定する。
test_violation_pass_role_without_resource_not_exempt if {
	s := {"Effect": "Allow", "Action": "iam:PassRole", "Resource": [], "Condition": {"StringEquals": {"iam:PassedToService": "config.amazonaws.com"}}}
	fixture.has(sprintf("[PLAN-AWP-03] p.json: %s の Allow が iam:PassRole", [policy_2_address]), messages_2(array.concat(valid_policy_2, [s])))
}

# --- usecase ごとの組と env を限った policy（deployment-identity/ADR-0201 決定13・14・17）---

test_pass_security_instance if {
	count(security_messages(valid_security_tooling)) == 0
}

# 正規の instance（管理アカウントの形）と env の違う instance には、env security に限った boundary が無い。
test_violation_security_boundary_outside_security if {
	msgs := messages_for(valid_security_world, decl)
	fixture.has("[PLAN-AWP-00] plan の boundary の instance", msgs)
	fixture.has(sprintf("[PLAN-AWP-01] p.json: %s の Allow が iam:createrole を %s に許しています", [security_tooling_address, sec_roles]), msgs)
}

# env security でなければ、security-tooling の接頭辞は宣言した usecase の接頭辞に入らない。
test_violation_security_prefix_write_outside_security if {
	s := {"Effect": "Allow", "Action": "iam:PutRolePolicy", "Resource": [sec_roles], "Condition": sec_pb}
	fixture.has(sprintf("[PLAN-AWP-01] p.json: %s の Allow が iam:putrolepolicy を %s に許しています", [workload_address, sec_roles]), messages(array.concat(valid_workload, [s])))
}

test_violation_security_policy_name if {
	bad := res("aws_iam_policy", security_tooling_address, {"name": "tabp-admin-ci-apply-workload-4", "arn": sprintf("%s:policy/tabp-admin-ci-apply-workload-4", [iam]), "policy": json.marshal({"Statement": valid_security_tooling})})
	fixture.has(sprintf("[PLAN-AWP-00] %s の名前", [security_tooling_address]), security_messages_for(array.concat(without(valid_security_world, security_tooling_address), [bad]), decl))
}

test_violation_security_policy_unknown_arn if {
	bad := json.patch(security_tooling_read_rc(valid_security_tooling_read), [{"op": "remove", "path": "/change/after/arn"}])
	fixture.has(sprintf("[PLAN-AWP-00] %s の ARN が plan で決まっていません", [security_tooling_read_address]), security_messages_for(array.concat(without(valid_security_world, security_tooling_read_address), [bad]), decl))
}

awp02_usecase(address, k, r) := sprintf("[PLAN-AWP-02] p.json: %s の Allow が usecase %s の role %s への", [address, k, r])

# ほかの usecase の boundary で role を作れない。
test_violation_role_write_with_other_usecase_boundary if {
	every c in [
		[security_tooling_address, "security-tooling", sec_roles, pb],
		[security_tooling_address, "security-tooling", sec_roles, {"StringEquals": {"iam:PermissionsBoundary": [sec_boundary_arn, boundary_arn]}}],
	] {
		s := {"Effect": "Allow", "Action": "iam:CreateRole", "Resource": [c[2]], "Condition": c[3]}
		fixture.has(awp02_usecase(c[0], c[1], c[2]), security_messages(replace(valid_security_tooling, 1, s)))
	}
	s := {"Effect": "Allow", "Action": "iam:CreateRole", "Resource": [ops_roles], "Condition": sec_pb}
	msgs := security_messages_for(array.concat(without(valid_security_world, workload_address), [workload_rc(replace(valid_workload, 1, s))]), decl)
	fixture.has(awp02_usecase(workload_address, "ops-notification", ops_roles), msgs)
}

test_violation_role_write_across_usecases_in_one_statement if {
	s := {"Effect": "Allow", "Action": "iam:PutRolePolicy", "Resource": [ops_roles, sec_roles], "Condition": sec_pb}
	fixture.has(awp02_usecase(security_tooling_address, "ops-notification", ops_roles), security_messages(replace(valid_security_tooling, 1, s)))
}

awp03_usecase(address, k, r) := sprintf("[PLAN-AWP-03] p.json: %s の Allow が usecase %s の role %s を、その usecase の渡し先", [address, k, r])

# usecase の role は、その usecase の渡し先にだけ渡せる。
test_violation_pass_role_to_other_usecase_service if {
	every svc in ["chatbot.amazonaws.com", "scheduler.amazonaws.com"] {
		s := {"Effect": "Allow", "Action": "iam:PassRole", "Resource": [sec_roles], "Condition": {"StringEquals": {"iam:PassedToService": [svc]}}}
		fixture.has(awp03_usecase(security_tooling_address, "security-tooling", sec_roles), security_messages(replace(valid_security_tooling, 2, s)))
	}
	s := {"Effect": "Allow", "Action": "iam:PassRole", "Resource": [ops_roles], "Condition": to_cloudtrail}
	msgs := security_messages_for(array.concat(without(valid_security_world, workload_address), [workload_rc(replace(valid_workload, 4, s))]), decl)
	fixture.has(awp03_usecase(workload_address, "ops-notification", ops_roles), msgs)
}

awp03_named(address, k, r, svc) := sprintf("[PLAN-AWP-03] p.json: %s の Allow が usecase %s の role %s を %s へ渡すことを許しています。", [address, k, r, svc])

# 渡してよい role を名指したサービスへは、その role の wildcard の無い ARN だけを渡せる。
test_violation_pass_other_role_to_named_service if {
	every r in [
		sec_roles,
		sprintf("%s:role/tabp-admin-sec-other", [iam]),
		sprintf("%s:role/tabp-admin-sec-config-org-2", [iam]),
		sprintf("%s:role/tabp-admin-sec-config-*", [iam]),
		sprintf("%s:role/tabp-admin-sec-config-or?", [iam]),
		"arn:aws-us-gov:iam::123456789012:role/tabp-admin-sec-config-org",
	] {
		s := {"Effect": "Allow", "Action": "iam:PassRole", "Resource": [config_role, r], "Condition": to_config}
		fixture.has(awp03_named(security_tooling_address, "security-tooling", r, "config.amazonaws.com"), security_messages(replace(valid_security_tooling, 3, s)))
	}
}

# 正しい文を残したまま足した文も、Resource が文字列でも、Action の大文字と wildcard でも落とす。
test_violation_pass_other_role_to_named_service_in_added_statement if {
	every s in [
		{"Effect": "Allow", "Action": "IAM:PASSROLE", "Resource": sec_roles, "Condition": to_config},
		{"Effect": "Allow", "Action": "iam:Pass*", "Resource": sec_roles, "Condition": to_config},
		{"Effect": "Allow", "Action": ["iam:GetRole", "iam:PassRole"], "Resource": sec_roles, "Condition": to_config},
	] {
		fixture.has(awp03_named(security_tooling_address, "security-tooling", sec_roles, "config.amazonaws.com"), security_messages(array.concat(valid_security_tooling, [s])))
	}
}

# Resource が空か無い PassRole の Allow は、渡す role を見られないので落とす。
test_violation_pass_role_without_resource if {
	every s in [
		{"Effect": "Allow", "Action": "iam:PassRole", "Resource": [], "Condition": to_config},
		{"Effect": "Allow", "Action": "iam:PassRole", "Condition": to_config},
	] {
		fixture.has(sprintf("[PLAN-AWP-03] p.json: %s の iam:PassRole の Allow が Resource を持ちません", [security_tooling_address]), security_messages(array.concat(valid_security_tooling, [s])))
	}
	not fixture.has(sprintf("[PLAN-AWP-03] p.json: %s の iam:PassRole の Allow が Resource を持ちません", [security_tooling_address]), security_messages(valid_security_tooling))
}

# 名指したサービスとほかの渡し先を1つの文に並べると、接頭辞の role が名指したサービスへも渡る。
test_violation_pass_prefix_roles_to_named_and_other_service if {
	s := {"Effect": "Allow", "Action": "iam:PassRole", "Resource": [sec_roles], "Condition": {"StringEquals": {"iam:PassedToService": ["cloudtrail.amazonaws.com", "config.amazonaws.com"]}}}
	fixture.has(awp03_named(security_tooling_address, "security-tooling", sec_roles, "config.amazonaws.com"), security_messages(replace(valid_security_tooling, 2, s)))
}

# 名指した role を、名指していない渡し先へ渡す文は、usecase の渡し先の規則のまま通る。名指しは、ほかのサービスを狭めない。
test_pass_named_role_and_prefix_roles if {
	count(security_messages(valid_security_tooling)) == 0
	s := {"Effect": "Allow", "Action": "iam:PassRole", "Resource": [config_role], "Condition": to_cloudtrail}
	not fixture.has("[PLAN-AWP-03]", security_messages(array.concat(valid_security_tooling, [s])))
}

# 名指しを宣言から外すと、接頭辞のどの role も Config へ渡せる形が通る。名指しが効いていることの対照。
test_pass_prefix_roles_without_named_declaration if {
	d := json.patch(decl, [{"op": "remove", "path": "/workload/usecases/security-tooling/passed_roles"}])
	s := {"Effect": "Allow", "Action": "iam:PassRole", "Resource": [sec_roles], "Condition": to_config}
	count(security_messages_for(security_world(replace(valid_security_tooling, 3, s)), d)) == 0
}

# 名指した role と渡し先の組を使う Allow が無ければ落とす。宣言だけが残って、検査が何も見ない状態を作らない。
test_violation_named_role_unused if {
	unused := sprintf("[PLAN-AWP-03] 宣言 deployment_identity.workload.usecases.security-tooling.passed_roles の %s を config.amazonaws.com へ渡す iam:PassRole の Allow が、入力にありません。", [config_role])
	without_pass := array.slice(valid_security_tooling, 0, 3)
	fixture.has(unused, security_messages(without_pass))
	to_other := {"Effect": "Allow", "Action": "iam:PassRole", "Resource": config_role, "Condition": to_cloudtrail}
	fixture.has(unused, security_messages(replace(valid_security_tooling, 3, to_other)))
	denied := {"Effect": "Deny", "Action": "iam:PassRole", "Resource": config_role, "Condition": to_config}
	fixture.has(unused, security_messages(replace(valid_security_tooling, 3, denied)))
	read_only := {"Effect": "Allow", "Action": "iam:GetRole", "Resource": config_role, "Condition": to_config}
	fixture.has(unused, security_messages(replace(valid_security_tooling, 3, read_only)))
	d := json.patch(decl, [{"op": "add", "path": "/workload/usecases/security-tooling/passed_roles/config.amazonaws.com/1", "value": "unused-role"}])
	fixture.has("[PLAN-AWP-03] 宣言 deployment_identity.workload.usecases.security-tooling.passed_roles の arn:aws:iam::123456789012:role/tabp-admin-sec-unused-role を", security_messages_for(valid_security_world, d))
	not fixture.has("[PLAN-AWP-03] 宣言 deployment_identity.workload.usecases.security-tooling.passed_roles", security_messages(valid_security_tooling))
}

# env security でない instance には security-tooling の boundary が無く、名指しの組も求めない。
test_pass_named_role_not_required_outside_security if {
	not fixture.has("[PLAN-AWP-03] 宣言 deployment_identity.workload.usecases.security-tooling.passed_roles", messages_for(valid_world, decl))
}

# 実の宣言で、Config へ渡してよい role が1つに名指されている。
test_real_declaration_passed_roles if {
	us := data.policy_plan.deployment_identity.workload.usecases
	{k: u.passed_roles | some k, u in us; "passed_roles" in object.keys(u)} == {"security-tooling": {"config.amazonaws.com": ["config-org"]}}
}

# env security でない instance では、security-tooling の渡し先は宣言した渡し先に入らない。
test_violation_pass_role_to_cloudtrail_outside_security if {
	s := {"Effect": "Allow", "Action": "iam:PassRole", "Resource": [ops_roles], "Condition": to_cloudtrail}
	fixture.has(sprintf("[PLAN-AWP-03] p.json: %s の Allow が iam:PassRole を、条件 StringEquals の iam:PassedToService を宣言したサービス [\"chatbot.amazonaws.com\", \"scheduler.amazonaws.com\"] に限らずに", [workload_address]), messages(replace(valid_workload, 4, s)))
}

test_violation_attach_other_usecase_policy if {
	every c in [
		[ops_roles, sec_policies, "ops-notification", pb],
		[sec_roles, ops_policies, "security-tooling", sec_pb],
	] {
		s := {"Effect": "Allow", "Action": "iam:AttachRolePolicy", "Resource": [c[0]], "Condition": object.union(c[3], {"ArnLike": {"iam:PolicyARN": [c[1]]}})}
		msgs := security_messages_for(array.concat(without(valid_security_world, policy_3_address), [policy_3_rc(array.concat(valid_policy_3, [s]))]), decl)
		fixture.has(sprintf("[PLAN-AWP-04] p.json: %s の Allow が usecase %s の role %s に、ほかの usecase の policy %s を", [policy_3_address, c[2], c[0], c[1]]), msgs)
	}
}

# env を限った policy が無い env の instance では、正規の instance と同じに評価する。
test_pass_member_instance_of_other_env if {
	count(messages_for(valid_world, decl)) == 0 with data.plan.lib.instance_env as "other"
	fixture.has("[PLAN-AWP-00] plan の boundary の instance", messages_for(valid_security_world, decl)) with data.plan.lib.instance_env as "other"
}

# env_only_policies が無いか空なら、どの policy と boundary も正規の instance に在ることを求める（fail-closed）。
test_violation_env_only_policies_absent_requires_everything if {
	every d in [object.remove(decl, ["env_only_policies"]), object.union(object.remove(decl, ["env_only_policies"]), {"env_only_policies": {}})] {
		msgs := messages_for(valid_world, d)
		every address in [security_tooling_address, security_tooling_read_address, sec_boundary_address, audit_evidence_address, audit_evidence_read_address, audit_evidence_2_address, audit_evidence_read_2_address, audit_boundary_address] {
			fixture.has(sprintf("[PLAN-AWP-00] %s が入力にありません", [address]), msgs)
		}
	}
}

sec_awp05 := sprintf("[PLAN-AWP-05] p.json: %s の Deny が、apply の role %s の Deny", [sec_boundary_address, apply_address])

security_boundary_messages(boundary) := security_messages_for(array.concat(without(valid_security_world, sec_boundary_address), [sec_boundary_rc(boundary)]), decl)

test_violation_security_boundary_deny_differs if {
	extra := {"Sid": "DenyOther", "Effect": "Deny", "Action": "*", "Resource": "arn:aws:s3:::x"}
	changed := json.patch(bootstrap_denies[1], [{"op": "replace", "path": "/Resource", "value": ["arn:aws:iam::123456789012:role/other"]}])
	every boundary in [
		array.concat(sec_boundary_allow, [bootstrap_denies[0]]),
		array.concat(array.concat(sec_boundary_allow, bootstrap_denies), [extra]),
		array.concat(sec_boundary_allow, [bootstrap_denies[0], changed]),
		array.concat(array.concat(sec_boundary_allow, bootstrap_denies), apply_only),
	] {
		fixture.has(sec_awp05, security_boundary_messages(boundary))
	}
	not fixture.has(sec_awp05, security_boundary_messages(array.concat(sec_boundary_allow, bootstrap_denies)))
}

# --- audit-evidence（log-archive。deployment-identity/ADR-0201 決定13-17）---

test_pass_log_archive_instance if {
	count(audit_messages(valid_audit_evidence)) == 0
}

# 正規の instance と env の違う instance には、env log-archive に限った boundary が無く、audit-evidence の接頭辞へ書けない。
test_violation_audit_evidence_outside_log_archive if {
	msgs := messages_for(valid_audit_world, decl)
	fixture.has("[PLAN-AWP-00] plan の boundary の instance", msgs)
	fixture.has(sprintf("[PLAN-AWP-01] p.json: %s の Allow が iam:createrole を %s に許しています", [audit_evidence_address, audit_roles]), msgs)
	fixture.has(sprintf("[PLAN-AWP-03] p.json: %s の Allow が iam:PassRole を、条件 StringEquals の iam:PassedToService を宣言したサービス", [audit_evidence_address]), security_messages_for(valid_audit_world, decl))
}

test_violation_audit_evidence_policy_name if {
	bad := res("aws_iam_policy", audit_evidence_address, {"name": "tabp-admin-ci-apply-workload-4", "arn": sprintf("%s:policy/tabp-admin-ci-apply-workload-4", [iam]), "policy": json.marshal({"Statement": valid_audit_evidence})})
	fixture.has(sprintf("[PLAN-AWP-00] %s の名前", [audit_evidence_address]), audit_messages_for(array.concat(without(valid_audit_world, audit_evidence_address), [bad]), decl))
}

test_violation_audit_evidence_role_write_with_other_boundary if {
	s := {"Effect": "Allow", "Action": "iam:CreateRole", "Resource": [audit_roles], "Condition": pb}
	fixture.has(awp02_usecase(audit_evidence_address, "audit-evidence", audit_roles), audit_messages(replace(valid_audit_evidence, 1, s)))
}

test_violation_audit_evidence_pass_role_to_other_service if {
	every svc in ["batchoperations.s3.amazonaws.com", "scheduler.amazonaws.com"] {
		s := {"Effect": "Allow", "Action": "iam:PassRole", "Resource": [replication_role], "Condition": {"StringEquals": {"iam:PassedToService": [svc]}}}
		fixture.has(awp03_usecase(audit_evidence_address, "audit-evidence", replication_role), audit_messages(replace(valid_audit_evidence, 2, s)))
	}
}

audit_awp05 := sprintf("[PLAN-AWP-05] p.json: %s の Deny が、apply の role %s の Deny", [audit_boundary_address, apply_address])

test_violation_audit_boundary_deny_differs if {
	msgs := audit_messages_for(array.concat(without(valid_audit_world, audit_boundary_address), [audit_boundary_rc(array.concat(audit_boundary_allow, [bootstrap_denies[0]]))]), decl)
	fixture.has(audit_awp05, msgs)
}

# account alias の書き込みは、どの env の instance にも許さない。
alias_writes := [
	{"Effect": "Allow", "Action": "iam:CreateAccountAlias", "Resource": "*"},
	{"Effect": "Allow", "Action": "iam:DeleteAccountAlias", "Resource": "*"},
]

test_violation_alias_write if {
	every env in [null, "dev", "security", "log-archive"] {
		msgs := messages_2(array.concat(valid_policy_2, alias_writes)) with data.plan.lib.instance_env as env
		fixture.has(sprintf("[PLAN-AWP-01] p.json: %s の Allow が iam:createaccountalias を * に許しています", [policy_2_address]), msgs)
		fixture.has(sprintf("[PLAN-AWP-01] p.json: %s の Allow が iam:deleteaccountalias を * に許しています", [policy_2_address]), msgs)
	}
}

# --- image-registry（env dev・stg・prd の instance。role を渡さない usecase） ---

test_pass_image_registry_instances if {
	every env in image_registry_envs {
		msgs := messages_for(valid_image_world, decl) with data.plan.lib.instance_env as env
		count(msgs) == 0
	}
}

# 正規の instance と env の違う instance には、image-registry の boundary が無く、その接頭辞へ書けない。
test_violation_image_registry_outside_its_envs if {
	fixture.has("[PLAN-AWP-00] plan の boundary の instance", messages_for(valid_image_world, decl))
	every env in [null, "security", "log-archive", "other"] {
		msgs := messages_for(valid_image_world, decl) with data.plan.lib.instance_env as env
		fixture.has(sprintf("[PLAN-AWP-01] p.json: %s の Allow が iam:createrole を %s に許しています", [image_registry_address, ecr_roles]), msgs)
	}
}

test_violation_image_registry_policy_name if {
	bad := res("aws_iam_policy", image_registry_address, {"name": "tabp-admin-ci-apply-workload-4", "arn": sprintf("%s:policy/tabp-admin-ci-apply-workload-4", [iam]), "policy": json.marshal({"Statement": valid_image_registry})})
	fixture.has(sprintf("[PLAN-AWP-00] %s の名前", [image_registry_address]), image_messages_for(array.concat(without(valid_image_world, image_registry_address), [bad]), decl))
	bad_read := res("aws_iam_policy", image_registry_read_address, {"name": "tabp-admin-ci-apply-image-registry", "arn": sprintf("%s:policy/tabp-admin-ci-apply-image-registry", [iam]), "policy": json.marshal({"Statement": valid_image_registry_read})})
	fixture.has(sprintf("[PLAN-AWP-00] %s の名前", [image_registry_read_address]), image_messages_for(array.concat(without(valid_image_world, image_registry_read_address), [bad_read]), decl))
}

test_violation_image_registry_role_write_with_other_boundary if {
	s := {"Effect": "Allow", "Action": "iam:CreateRole", "Resource": [ecr_roles], "Condition": pb}
	fixture.has(awp02_usecase(image_registry_address, "image-registry", ecr_roles), image_messages(replace(valid_image_registry, 1, s)))
}

test_violation_image_registry_role_write_without_boundary if {
	s := {"Effect": "Allow", "Action": "iam:CreateRole", "Resource": [ecr_roles]}
	fixture.has(sprintf("[PLAN-AWP-02] p.json: %s の Allow が iam:createrole を、条件 StringEquals の iam:PermissionsBoundary を宣言した boundary", [image_registry_address]), image_messages(replace(valid_image_registry, 1, s)))
}

# 渡し先が空の usecase の role は、ほかの usecase の渡し先へも、条件なしでも渡せない。
test_violation_image_registry_pass_role if {
	every svc in ["chatbot.amazonaws.com", "scheduler.amazonaws.com", "ecs-tasks.amazonaws.com"] {
		s := {"Effect": "Allow", "Action": "iam:PassRole", "Resource": [ecr_roles], "Condition": {"StringEquals": {"iam:PassedToService": [svc]}}}
		fixture.has(awp03_usecase(image_registry_address, "image-registry", ecr_roles), image_messages(array.concat(valid_image_registry, [s])))
	}
	bare := {"Effect": "Allow", "Action": "iam:PassRole", "Resource": [ecr_roles]}
	fixture.has(sprintf("[PLAN-AWP-03] p.json: %s の Allow が iam:PassRole を、条件 StringEquals の iam:PassedToService を宣言したサービス", [image_registry_address]), image_messages(array.concat(valid_image_registry, [bare])))
	shared := {"Effect": "Allow", "Action": "iam:PassRole", "Resource": [ecr_roles], "Condition": {"StringEquals": {"iam:PassedToService": ["scheduler.amazonaws.com"]}}}
	msgs := image_messages_for(array.concat(without(valid_image_world, workload_address), [workload_rc(array.concat(valid_workload, [shared]))]), decl)
	fixture.has(awp03_usecase(workload_address, "image-registry", ecr_roles), msgs)
}

# 渡し先を空にした usecase は、既に在る PassRole の文が落ちる。空を受けても、渡し先の保証は外れない。
test_violation_emptied_passed_to_services if {
	d := json.patch(decl, [{"op": "replace", "path": "/workload/usecases/ops-notification/passed_to_services", "value": []}])
	fixture.has(awp03_usecase(workload_address, "ops-notification", ops_roles), messages_for(valid_world, d))
}

# 実の宣言で、role を渡す usecase の渡し先が空になっていない。
test_real_declaration_passed_to_services if {
	us := data.policy_plan.deployment_identity.workload.usecases
	{k | some k, u in us; count(u.passed_to_services) == 0} == {"image-registry"}
	object.keys(us) == {"ops-notification", "security-tooling", "audit-evidence", "image-registry"}
}

test_violation_image_registry_attach_policy if {
	attach := {"Effect": "Allow", "Action": "iam:AttachRolePolicy", "Resource": [ecr_roles], "Condition": ecr_pb}
	fixture.has(sprintf("[PLAN-AWP-04] p.json: %s の Allow が iam:AttachRolePolicy を", [image_registry_address]), image_messages(array.concat(valid_image_registry, [attach])))
	other := object.union(attach, {"Condition": object.union(ecr_pb, {"ArnLike": {"iam:PolicyARN": [ops_policies]}})})
	fixture.has(sprintf("[PLAN-AWP-04] p.json: %s の Allow が usecase image-registry の role %s に、ほかの usecase の policy %s を", [image_registry_address, ecr_roles, ops_policies]), image_messages(array.concat(valid_image_registry, [other])))
}

ecr_awp05 := sprintf("[PLAN-AWP-05] p.json: %s の Deny が、apply の role %s の Deny", [ecr_boundary_address, apply_address])

test_violation_image_registry_boundary_deny_differs if {
	msgs := image_messages_for(array.concat(without(valid_image_world, ecr_boundary_address), [ecr_boundary_rc(array.concat(ecr_boundary_allow, [bootstrap_denies[0]]))]), decl)
	fixture.has(ecr_awp05, msgs)
}

# --- 1つの usecase が2つ以上の boundary を持つとき（boundary_usecases。deployment-identity/ADR-0201 決定14・15） ---

audit_cfg_boundary_address := sprintf("%saws_iam_policy.boundary[\"audit-evidence-config\"]", [g])

audit_gd_boundary_address := sprintf("%saws_iam_policy.boundary[\"audit-evidence-guardduty\"]", [g])

audit_cfg_boundary_arn := sprintf("%s:policy/tabp-admin-ci-boundary-audit-evidence-config", [iam])

audit_gd_boundary_arn := sprintf("%s:policy/tabp-admin-ci-boundary-audit-evidence-guardduty", [iam])

cfg_roles := [sprintf("%s:role/tabp-admin-audit-cfg-replication", [iam]), sprintf("%s:role/tabp-admin-audit-cfg-batch-replication", [iam])]

gd_roles := [sprintf("%s:role/tabp-admin-audit-gd-replication", [iam]), sprintf("%s:role/tabp-admin-audit-gd-batch-replication", [iam])]

pairs_patch := [
	{"op": "add", "path": "/workload/boundaries/audit-evidence-config", "value": audit_cfg_boundary_address},
	{"op": "add", "path": "/workload/boundaries/audit-evidence-guardduty", "value": audit_gd_boundary_address},
	{"op": "add", "path": "/workload/boundary_usecases", "value": {
		"audit-evidence-config": {"usecase": "audit-evidence", "roles": ["cfg-replication", "cfg-batch-replication"]},
		"audit-evidence-guardduty": {"usecase": "audit-evidence", "roles": ["gd-replication", "gd-batch-replication"]},
	}},
	{"op": "add", "path": "/env_only_policies/log-archive/-", "value": audit_cfg_boundary_address},
	{"op": "add", "path": "/env_only_policies/log-archive/-", "value": audit_gd_boundary_address},
]

split_decl := json.patch(decl, pairs_patch)

split_boundary_rc(address, name, arn) := res("aws_iam_policy", address, {"name": name, "arn": arn, "policy": json.marshal({"Statement": array.concat(audit_boundary_allow, bootstrap_denies)})})

split_boundaries := [
	split_boundary_rc(audit_cfg_boundary_address, "tabp-admin-ci-boundary-audit-evidence-config", audit_cfg_boundary_arn),
	split_boundary_rc(audit_gd_boundary_address, "tabp-admin-ci-boundary-audit-evidence-guardduty", audit_gd_boundary_arn),
]

pair_manage_actions := ["iam:CreateRole", "iam:DeleteRole", "iam:DeleteRolePolicy", "iam:DetachRolePolicy", "iam:PutRolePermissionsBoundary", "iam:PutRolePolicy", "iam:UpdateAssumeRolePolicy", "iam:UpdateRole", "iam:UpdateRoleDescription"]

pair_write(roles, arns) := {"Effect": "Allow", "Action": pair_manage_actions, "Resource": roles, "Condition": {"StringEquals": {"iam:PermissionsBoundary": arns}}}

# 段1: 組ごとの文で、[旧, その組の新] を条件にする。
split_audit_evidence := array.concat(
	[valid_audit_evidence[0], pair_write(cfg_roles, [audit_boundary_arn, audit_cfg_boundary_arn]), pair_write(gd_roles, [audit_boundary_arn, audit_gd_boundary_arn])],
	[valid_audit_evidence[2]],
)

split_messages(audit_evidence) := audit_messages_for(array.concat(audit_world(audit_evidence), split_boundaries), split_decl)

test_pass_audit_pairs_with_old_and_new_boundary if {
	count(split_messages(split_audit_evidence)) == 0
}

# Config の role に GuardDuty の boundary を指定すると落ちる。
test_violation_audit_pair_with_other_pair_boundary if {
	s := pair_write(cfg_roles, [audit_boundary_arn, audit_gd_boundary_arn])
	msgs := split_messages(replace(split_audit_evidence, 1, s))
	some m in msgs
	startswith(m, sprintf("[PLAN-AWP-02] p.json: %s の Allow が組 audit-evidence-config の role", [audit_evidence_address]))
}

# 組を持つ usecase の role を、接頭辞の pattern で許すと落ちる。
test_violation_audit_pair_role_pattern if {
	s := pair_write([audit_roles], [audit_boundary_arn])
	msgs := split_messages(replace(split_audit_evidence, 1, s))
	fixture.has(sprintf("[PLAN-AWP-02] p.json: %s の Allow が usecase audit-evidence の role への", [audit_evidence_address]), msgs)
}

# 組の外の audit- の role は、完全な ARN でも落ちる。
test_violation_audit_role_outside_pairs if {
	s := pair_write([sprintf("%s:role/tabp-admin-audit-other", [iam])], [audit_boundary_arn])
	msgs := split_messages(replace(split_audit_evidence, 1, s))
	fixture.has(sprintf("[PLAN-AWP-02] p.json: %s の Allow が usecase audit-evidence の role への", [audit_evidence_address]), msgs)
}

# ほかの usecase の boundary を混ぜても落ちる。
test_violation_audit_pair_with_other_usecase_boundary if {
	s := pair_write(cfg_roles, [audit_cfg_boundary_arn, boundary_arn])
	fixture.has(awp02_usecase(audit_evidence_address, "audit-evidence", cfg_roles[0]), split_messages(replace(split_audit_evidence, 1, s)))
}

# 段3: usecase の名前の boundary を外しても、組の boundary だけで宣言が成り立ち、組の新だけの条件が通る。旧い ARN を残すと落ちる。
stage3_decl := json.patch(split_decl, [
	{"op": "remove", "path": "/workload/boundaries/audit-evidence"},
	{"op": "replace", "path": "/env_only_policies/log-archive", "value": [audit_evidence_address, audit_cfg_boundary_address, audit_gd_boundary_address]},
])

stage3_world(audit_evidence) := array.concat(without(audit_world(audit_evidence), audit_boundary_address), split_boundaries)

stage3_audit_evidence := array.concat(
	[valid_audit_evidence[0], pair_write(cfg_roles, [audit_cfg_boundary_arn]), pair_write(gd_roles, [audit_gd_boundary_arn])],
	[valid_audit_evidence[2]],
)

test_pass_audit_pairs_after_old_boundary_removed if {
	count(audit_messages_for(stage3_world(stage3_audit_evidence), stage3_decl)) == 0
}

# 段3 の実際の plan は旧い boundary の削除を持つ。削除は通り、同じ policy が残れば（no-op）、宣言に無い boundary として落ちる。
old_boundary_with(actions) := object.union(audit_boundary_rc(array.concat(audit_boundary_allow, bootstrap_denies)), {"change": {"actions": actions}})

test_pass_audit_pairs_with_old_boundary_deleted if {
	count(audit_messages_for(array.concat(stage3_world(stage3_audit_evidence), [old_boundary_with(["delete"])]), stage3_decl)) == 0
}

test_violation_audit_pairs_with_old_boundary_kept if {
	msgs := audit_messages_for(array.concat(stage3_world(stage3_audit_evidence), [old_boundary_with(["no-op"])]), stage3_decl)
	some m in msgs
	startswith(m, "[PLAN-AWP-00]")
}

test_violation_audit_pairs_keep_old_boundary_after_removal if {
	msgs := audit_messages_for(stage3_world(split_audit_evidence), stage3_decl)
	some m in msgs
	startswith(m, "[PLAN-AWP-02]")
}

# 共有の Deny を持たない boundary（boundary_usecases の shared_deny。deployment-identity/ADR-0201 決定15）は、Deny が無いことを求める。
unshared_decl := json.patch(split_decl, [
	{"op": "add", "path": "/workload/boundary_usecases/audit-evidence-config/shared_deny", "value": false},
	{"op": "add", "path": "/workload/boundary_usecases/audit-evidence-guardduty/shared_deny", "value": false},
])

unshared_boundaries(cfg_statements, gd_statements) := [
	res("aws_iam_policy", audit_cfg_boundary_address, {"name": "tabp-admin-ci-boundary-audit-evidence-config", "arn": audit_cfg_boundary_arn, "policy": json.marshal({"Statement": cfg_statements})}),
	res("aws_iam_policy", audit_gd_boundary_address, {"name": "tabp-admin-ci-boundary-audit-evidence-guardduty", "arn": audit_gd_boundary_arn, "policy": json.marshal({"Statement": gd_statements})}),
]

unshared_messages(cfg_statements, gd_statements, d) := audit_messages_for(array.concat(audit_world(split_audit_evidence), unshared_boundaries(cfg_statements, gd_statements)), d)

unshared_kept(address) := sprintf("[PLAN-AWP-05] p.json: %s は共有の Deny を持たない boundary", [address])

unshared_lacks(address) := sprintf("[PLAN-AWP-05] p.json: %s の Deny が、apply の role", [address])

test_pass_audit_pairs_without_shared_deny if {
	count(unshared_messages(audit_boundary_allow, audit_boundary_allow, unshared_decl)) == 0
}

# 宣言した boundary は、共有の Deny の全部でも1文でも、共有でない独自の Deny でも、Deny を持てばその boundary だけが落ちる。
own_deny := {"Effect": "Deny", "Action": "s3:DeleteBucket", "Resource": "*"}

test_violation_audit_pair_without_shared_deny_keeps_deny if {
	every extra in [bootstrap_denies, [bootstrap_denies[0]], [own_deny]] {
		cfg := unshared_messages(array.concat(audit_boundary_allow, extra), audit_boundary_allow, unshared_decl)
		fixture.has(unshared_kept(audit_cfg_boundary_address), cfg)
		not fixture.has(unshared_kept(audit_gd_boundary_address), cfg)
		gd := unshared_messages(audit_boundary_allow, array.concat(audit_boundary_allow, extra), unshared_decl)
		fixture.has(unshared_kept(audit_gd_boundary_address), gd)
		not fixture.has(unshared_kept(audit_cfg_boundary_address), gd)
	}
}

# 片方の宣言だけを外すと、その boundary だけが今までどおり共有の Deny を求められて落ちる（片方の宣言で両方を免除しない）。
test_violation_audit_pair_without_declaration_lacks_deny if {
	every c in [
		{"remove": "audit-evidence-config", "fails": audit_cfg_boundary_address, "passes": audit_gd_boundary_address},
		{"remove": "audit-evidence-guardduty", "fails": audit_gd_boundary_address, "passes": audit_cfg_boundary_address},
	] {
		d := json.patch(unshared_decl, [{"op": "remove", "path": sprintf("/workload/boundary_usecases/%s/shared_deny", [c.remove])}])
		msgs := unshared_messages(audit_boundary_allow, audit_boundary_allow, d)
		fixture.has(unshared_lacks(c.fails), msgs)
		not fixture.has(unshared_lacks(c.passes), msgs)
	}
}

# shared_deny は false だけを書ける。
test_violation_boundary_usecases_shared_deny_malformed if {
	every v in [true, "false", null] {
		fixture.has(malformed, messages_for(valid_world, json.patch(split_decl, [{"op": "add", "path": "/workload/boundary_usecases/audit-evidence-config/shared_deny", "value": v}])))
	}
}

# shared_deny は audit-evidence の2つの boundary にだけ書ける。ほかの key、ほかの usecase の組、key と違う address は、それぞれ1つだけ
# 外しても形の誤り。
test_violation_shared_deny_outside_audit_evidence if {
	every patch in [
		# 決定15 の2つの外の key（usecase と address は合っている）。
		[
			{"op": "add", "path": "/workload/boundaries/audit-evidence-other", "value": sprintf("%saws_iam_policy.boundary[\"audit-evidence-other\"]", [g])},
			{"op": "add", "path": "/workload/boundary_usecases/audit-evidence-other", "value": {"usecase": "audit-evidence", "roles": ["other"], "shared_deny": false}},
		],
		# 決定15 の key でも、ほかの usecase の組。
		[{"op": "replace", "path": "/workload/boundary_usecases/audit-evidence-config", "value": {"usecase": "ops-notification", "roles": ["cfg-replication"], "shared_deny": false}}],
		# Config と GuardDuty の address を入れ替える（key に対応する address だけを受ける）。
		[
			{"op": "replace", "path": "/workload/boundaries/audit-evidence-config", "value": audit_gd_boundary_address},
			{"op": "replace", "path": "/workload/boundaries/audit-evidence-guardduty", "value": audit_cfg_boundary_address},
			{"op": "add", "path": "/workload/boundary_usecases/audit-evidence-config/shared_deny", "value": false},
		],
		[
			{"op": "replace", "path": "/workload/boundaries/audit-evidence-config", "value": audit_gd_boundary_address},
			{"op": "replace", "path": "/workload/boundaries/audit-evidence-guardduty", "value": audit_cfg_boundary_address},
			{"op": "add", "path": "/workload/boundary_usecases/audit-evidence-guardduty/shared_deny", "value": false},
		],
		# 決定15 の key でも、address がほかの boundary。
		[
			{"op": "replace", "path": "/workload/boundaries/audit-evidence-config", "value": boundary_address},
			{"op": "add", "path": "/workload/boundary_usecases/audit-evidence-config/shared_deny", "value": false},
		],
	] {
		fixture.has(malformed, messages_for(valid_world, json.patch(split_decl, patch)))
	}
}

test_violation_boundary_usecases_malformed if {
	every patch in [
		[{"op": "add", "path": "/workload/boundary_usecases", "value": []}],
		[{"op": "add", "path": "/workload/boundary_usecases", "value": {"audit-evidence-config": {"usecase": "audit-evidence", "roles": ["cfg-replication"]}}}],
		array.concat([{"op": "add", "path": "/workload/boundaries/audit-evidence-config", "value": audit_cfg_boundary_address}], [{"op": "add", "path": "/workload/boundary_usecases", "value": {"audit-evidence-config": {"usecase": "no-such-usecase", "roles": ["cfg-replication"]}}}]),
		array.concat([{"op": "add", "path": "/workload/boundaries/audit-evidence-config", "value": audit_cfg_boundary_address}], [{"op": "add", "path": "/workload/boundary_usecases", "value": {"audit-evidence-config": "audit-evidence"}}]),
		array.concat([{"op": "add", "path": "/workload/boundaries/audit-evidence-config", "value": audit_cfg_boundary_address}], [{"op": "add", "path": "/workload/boundary_usecases", "value": {"audit-evidence-config": {"usecase": "audit-evidence", "roles": []}}}]),
		array.concat([{"op": "add", "path": "/workload/boundaries/audit-evidence-config", "value": audit_cfg_boundary_address}], [{"op": "add", "path": "/workload/boundary_usecases", "value": {"audit-evidence-config": {"usecase": "audit-evidence", "roles": ["cfg-replication", "cfg-replication"]}}}]),
		[{"op": "add", "path": "/workload/boundary_usecases", "value": {"audit-evidence": {"usecase": "audit-evidence", "roles": ["x"]}}}],
		# usecase の名前の boundary も組の boundary も無い usecase。
		[{"op": "remove", "path": "/workload/boundaries/audit-evidence"}],
		# 組の role の名前に wildcard を書くと、完全な ARN の制約を宣言の側から外せる。
		array.concat([{"op": "add", "path": "/workload/boundaries/audit-evidence-config", "value": audit_cfg_boundary_address}], [{"op": "add", "path": "/workload/boundary_usecases", "value": {"audit-evidence-config": {"usecase": "audit-evidence", "roles": ["cfg-*"]}}}]),
		array.concat([{"op": "add", "path": "/workload/boundaries/audit-evidence-config", "value": audit_cfg_boundary_address}], [{"op": "add", "path": "/workload/boundary_usecases", "value": {"audit-evidence-config": {"usecase": "audit-evidence", "roles": ["Cfg-replication"]}}}]),
	] {
		fixture.has(malformed, messages_for(valid_world, json.patch(decl, patch)))
	}
}

# 段1 で、組の role の条件が旧い boundary だけに退くと、段2 の差し替えに要る許可が欠ける。
test_violation_audit_pair_missing_new_boundary if {
	s := pair_write(cfg_roles, [audit_boundary_arn])
	msgs := split_messages(replace(split_audit_evidence, 1, s))
	some m in msgs
	startswith(m, sprintf("[PLAN-AWP-02] 組 audit-evidence-config の role %s への", [cfg_roles[0]]))
}

# 作成だけを許し、boundary の差し替えを許さないと落ちる。
test_violation_audit_pair_without_put_boundary if {
	s := object.union(pair_write(cfg_roles, [audit_boundary_arn, audit_cfg_boundary_arn]), {"Action": "iam:CreateRole"})
	msgs := split_messages(replace(split_audit_evidence, 1, s))
	some m in msgs
	contains(m, "への iam:putrolepermissionsboundary を許す boundary が []")
}

# 条件に別のキーが加わった文は、その条件を満たさない要求を許さないので、組の boundary の許可に数えない。
test_violation_audit_pair_with_extra_condition if {
	base := pair_write(cfg_roles, [audit_boundary_arn, audit_cfg_boundary_arn])
	s := object.union(base, {"Condition": {"StringEquals": {"iam:PermissionsBoundary": [audit_boundary_arn, audit_cfg_boundary_arn], "aws:PrincipalAccount": "999999999999"}}})
	msgs := split_messages(replace(split_audit_evidence, 1, s))
	some m in msgs
	contains(m, "を許す boundary が []")
}

# 削除を落とすと、旧い boundary の role も新しい boundary の role も消せなくなる。
test_violation_audit_pair_without_delete if {
	s := object.union(pair_write(cfg_roles, [audit_boundary_arn, audit_cfg_boundary_arn]), {"Action": [a | some a in pair_manage_actions; a != "iam:DeleteRole"]})
	msgs := split_messages(replace(split_audit_evidence, 1, s))
	some m in msgs
	contains(m, "への iam:deleterole を許す boundary が []")
}

# 4つの role を1つずつ対象に、ほかの許可を保ったまま iam:PutRolePermissionsBoundary から組の新しい boundary だけを欠かすと、
# その組・role・Action と、実際と期待の boundary の集合を名指して落ちる。
role_pair_cases := [
	{"pair": "audit-evidence-config", "role": cfg_roles[0], "new": audit_cfg_boundary_arn},
	{"pair": "audit-evidence-config", "role": cfg_roles[1], "new": audit_cfg_boundary_arn},
	{"pair": "audit-evidence-guardduty", "role": gd_roles[0], "new": audit_gd_boundary_arn},
	{"pair": "audit-evidence-guardduty", "role": gd_roles[1], "new": audit_gd_boundary_arn},
]

all_roles_new := {r: n | some c in role_pair_cases; r := c.role; n := c.new}

per_role_writes(target) := array.concat(
	[{"Effect": "Allow", "Action": [a | some a in pair_manage_actions; a != "iam:PutRolePermissionsBoundary"], "Resource": [r], "Condition": {"StringEquals": {"iam:PermissionsBoundary": [audit_boundary_arn, n]}}} | some r, n in all_roles_new],
	[{"Effect": "Allow", "Action": "iam:PutRolePermissionsBoundary", "Resource": [r], "Condition": {"StringEquals": {"iam:PermissionsBoundary": put_boundaries(r, n, target)}}} | some r, n in all_roles_new],
)

put_boundaries(r, _, target) := [audit_boundary_arn] if r == target

put_boundaries(r, n, target) := [audit_boundary_arn, n] if r != target

test_pass_audit_per_role_writes if {
	count(split_messages(array.concat(array.concat([valid_audit_evidence[0]], per_role_writes("")), [valid_audit_evidence[2]]))) == 0
}

test_violation_audit_pair_role_missing_new_put_boundary if {
	every c in role_pair_cases {
		msgs := split_messages(array.concat(array.concat([valid_audit_evidence[0]], per_role_writes(c.role)), [valid_audit_evidence[2]]))
		want := sprintf("[PLAN-AWP-02] 組 %s の role %s への iam:putrolepermissionsboundary を許す boundary が %v で、組の許す boundary %v と一致しません（deployment-identity/ADR-0201 決定14・15）", [c.pair, c.role, [audit_boundary_arn], sort([audit_boundary_arn, c.new])])
		want in msgs
		count({m | some m in msgs; startswith(m, "[PLAN-AWP-02]")}) == 1
	}
}

# boundary_usecases だけを外し、新しい boundary の address を残すと、組に属さない key になって宣言が崩れる。
test_violation_split_boundaries_without_pairs if {
	d := json.patch(split_decl, [{"op": "remove", "path": "/workload/boundary_usecases"}])
	fixture.has(malformed, split_messages_for(split_audit_evidence, d))
}

split_messages_for(audit_evidence, d) := audit_messages_for(array.concat(audit_world(audit_evidence), split_boundaries), d)

# 宣言した新しい boundary の片方が plan に無いと、その address を名指して落ちる。
test_violation_split_boundary_missing_in_plan if {
	msgs := audit_messages_for(array.concat(audit_world(split_audit_evidence), [split_boundaries[0]]), split_decl)
	fixture.has(sprintf("[PLAN-AWP-00] %s が入力にありません", [audit_gd_boundary_address]), msgs)
}

# 段1 で、ある role の boundary の差し替えから旧い boundary が欠けると、旧い boundary の role を管理できなくなる。
test_violation_audit_pair_role_missing_old_put_boundary if {
	target := gd_roles[1]
	writes := [w | some w in per_role_writes(""); not old_dropped(w, target)]
	msgs := split_messages(array.concat(array.concat([valid_audit_evidence[0]], array.concat(writes, [{"Effect": "Allow", "Action": "iam:PutRolePermissionsBoundary", "Resource": [target], "Condition": {"StringEquals": {"iam:PermissionsBoundary": [audit_gd_boundary_arn]}}}])), [valid_audit_evidence[2]]))
	want := sprintf("[PLAN-AWP-02] 組 audit-evidence-guardduty の role %s への iam:putrolepermissionsboundary を許す boundary が %v で、組の許す boundary %v と一致しません（deployment-identity/ADR-0201 決定14・15）", [target, [audit_gd_boundary_arn], sort([audit_boundary_arn, audit_gd_boundary_arn])])
	want in msgs
	count({m | some m in msgs; startswith(m, "[PLAN-AWP-02]")}) == 1
}

old_dropped(w, target) if {
	w.Action == "iam:PutRolePermissionsBoundary"
	w.Resource == [target]
}

# --- PLAN-AWP-06 ---

test_violation_named_arn_pattern if {
	workload := array.concat(valid_workload, [{"Effect": "Allow", "Action": "sns:SetTopicAttributes", "Resource": "arn:aws:sns:ap-northeast-1:123456789012:tabp-admin-*"}])
	fixture.has(sprintf("[PLAN-AWP-06] p.json: %s（apply の role）の Allow が sns:settopicattributes を arn:aws:sns:ap-northeast-1:123456789012:tabp-admin-* に許しています", [workload_address]), messages(workload))
}

# 同じ Action を別の頁の Allow で広げる迂回も落とす。
test_violation_named_arn_bypass_in_other_page if {
	rcs := array.concat(without(valid_world, read_2_address), [read_2_rc(array.concat(valid_read_2, [{"Effect": "Allow", "Action": "sns:GetTopicAttributes", "Resource": "arn:aws:sns:ap-northeast-1:123456789012:tabp-admin-ops-*"}]))])
	fixture.has(sprintf("[PLAN-AWP-06] p.json: %s（apply の role）の Allow が sns:gettopicattributes を", [read_2_address]), messages_for(rcs, decl))
}

test_violation_named_arn_region_and_env if {
	every r in [
		"arn:aws:sns:ap-northeast-1:123456789012:tabp-admin-ops-notification-us-east-1",
		"arn:aws:sns:ap-northeast-1:123456789012:tabp-dev-ops-notification",
		"arn:aws:sns:ap-northeast-1:210987654321:tabp-admin-ops-notification",
	] {
		workload := array.concat(valid_workload, [{"Effect": "Allow", "Action": "sns:CreateTopic", "Resource": r}])
		fixture.has(sprintf("[PLAN-AWP-06] p.json: %s（apply の role）の Allow が sns:createtopic を %s に許しています", [workload_address, r]), messages(workload))
	}
	every r in [
		"arn:aws:scheduler:ap-northeast-1:123456789012:schedule-group/tabp-admin-ops-us-east-1",
		"arn:aws:scheduler:us-east-1:123456789012:schedule/tabp-admin-ops-us-east-1/tabp-admin-ops-heartbeat",
		"arn:aws:scheduler:us-east-1:123456789012:schedule/tabp-admin-ops-us-east-1/*",
	] {
		workload := array.concat(valid_workload, [{"Effect": "Allow", "Action": "scheduler:CreateSchedule", "Resource": r}])
		fixture.has(sprintf("[PLAN-AWP-06] p.json: %s（apply の role）の Allow が scheduler:createschedule を %s に許しています", [workload_address, r]), messages(workload))
	}
}

test_pass_named_arns if {
	workload := array.concat(valid_workload, [
		{"Effect": "Allow", "Action": ["scheduler:CreateSchedule", "scheduler:CreateScheduleGroup"], "Resource": [
			"arn:aws:scheduler:ap-northeast-1:123456789012:schedule-group/tabp-admin-ops-heartbeat",
			"arn:aws:scheduler:ap-northeast-1:123456789012:schedule/tabp-admin-ops-heartbeat/tabp-admin-ops-heartbeat",
			"arn:aws:scheduler:us-east-1:123456789012:schedule-group/tabp-admin-ops-us-east-1",
			"arn:aws:scheduler:us-east-1:123456789012:schedule/tabp-admin-ops-us-east-1/tabp-admin-ops-us-east-1",
		]},
		{"Effect": "Allow", "Action": "chatbot:UpdateSlackChannelConfiguration", "Resource": "arn:aws:chatbot::123456789012:chat-configuration/slack-channel/tabp-admin-ops-chat"},
		{"Effect": "Allow", "Action": "budgets:ModifyBudget", "Resource": "arn:aws:budgets::123456789012:budget/tabp-admin-monthly-cost"},
	])
	count(messages(workload)) == 0
}

# schedule group の削除は group の中の schedule の DeleteSchedule でも認可されるので、常駐の group の中のすべての schedule への削除だけを受ける。
test_pass_group_schedules_deletion if {
	workload := array.concat(valid_workload, [{"Effect": "Allow", "Action": "scheduler:DeleteSchedule", "Resource": [
		"arn:aws:scheduler:ap-northeast-1:123456789012:schedule/tabp-admin-ops-heartbeat/*",
		"arn:aws:scheduler:us-east-1:123456789012:schedule/tabp-admin-ops-us-east-1/*",
	]}])
	count(messages(workload)) == 0
}

test_violation_group_schedules_other_than_deletion if {
	r := "arn:aws:scheduler:ap-northeast-1:123456789012:schedule/tabp-admin-ops-heartbeat/*"
	every a in ["scheduler:UpdateSchedule", "scheduler:GetSchedule", "scheduler:*", "scheduler:Delete*Schedule"] {
		workload := array.concat(valid_workload, [{"Effect": "Allow", "Action": a, "Resource": r}])
		fixture.has(sprintf("[PLAN-AWP-06] p.json: %s（apply の role）の Allow が %s を %s に許しています", [workload_address, lower(a), r]), messages(workload))
	}
}

# 許される Action や ARN と同じ文に、許されない Action や ARN を混ぜても、許されないほうが落ちる。
test_violation_group_schedules_mixed if {
	r := "arn:aws:scheduler:ap-northeast-1:123456789012:schedule/tabp-admin-ops-heartbeat/*"
	outside := "arn:aws:scheduler:ap-northeast-1:123456789012:schedule/tabp-dev-ops-heartbeat/*"
	actions := array.concat(valid_workload, [{"Effect": "Allow", "Action": ["scheduler:DeleteSchedule", "scheduler:UpdateSchedule"], "Resource": r}])
	fixture.has(sprintf("[PLAN-AWP-06] p.json: %s（apply の role）の Allow が scheduler:updateschedule を %s に許しています", [workload_address, r]), messages(actions))
	not fixture.has(sprintf("[PLAN-AWP-06] p.json: %s（apply の role）の Allow が scheduler:deleteschedule を %s に許しています", [workload_address, r]), messages(actions))

	arns := array.concat(valid_workload, [{"Effect": "Allow", "Action": "scheduler:DeleteSchedule", "Resource": [r, outside]}])
	fixture.has(sprintf("[PLAN-AWP-06] p.json: %s（apply の role）の Allow が scheduler:deleteschedule を %s に許しています", [workload_address, outside]), messages(arns))
	not fixture.has(sprintf("[PLAN-AWP-06] p.json: %s（apply の role）の Allow が scheduler:deleteschedule を %s に許しています", [workload_address, r]), messages(arns))
}

# aws の外の partition では、us-east-1 の group の名前を受けない。provider のリージョンの心拍の group は受ける。
test_group_schedules_outside_aws_partition if {
	heartbeat := "arn:aws:scheduler:ap-northeast-1:123456789012:schedule/tabp-admin-ops-heartbeat/*"
	east := "arn:aws:scheduler:us-east-1:123456789012:schedule/tabp-admin-ops-us-east-1/*"
	workload := array.concat(valid_workload, [{"Effect": "Allow", "Action": "scheduler:DeleteSchedule", "Resource": [heartbeat, east]}])
	msgs := messages_for(in_partition(world(workload, valid_boundary, valid_apply), "aws-cn"), decl)
	fixture.has(sprintf("[PLAN-AWP-06] p.json: %s（apply の role）の Allow が scheduler:deleteschedule を %s に許しています", [workload_address, strings.replace_n({"arn:aws:": "arn:aws-cn:"}, east)]), msgs)
	not fixture.has(sprintf("[PLAN-AWP-06] p.json: %s（apply の role）の Allow が scheduler:deleteschedule を %s に許しています", [workload_address, strings.replace_n({"arn:aws:": "arn:aws-cn:"}, heartbeat)]), msgs)
}

test_violation_group_schedules_outside_resident_groups if {
	every r in [
		"arn:aws:scheduler:ap-northeast-1:123456789012:schedule/tabp-admin-ops-us-east-1/*",
		"arn:aws:scheduler:ap-northeast-1:123456789012:schedule/tabp-dev-ops-heartbeat/*",
		"arn:aws:scheduler:ap-northeast-1:210987654321:schedule/tabp-admin-ops-heartbeat/*",
		"arn:aws:scheduler:ap-northeast-1:123456789012:schedule/*/*",
		"arn:aws:scheduler:ap-northeast-1:123456789012:schedule/tabp-admin-ops-heartbeat/*/*",
	] {
		workload := array.concat(valid_workload, [{"Effect": "Allow", "Action": "scheduler:DeleteSchedule", "Resource": r}])
		fixture.has(sprintf("[PLAN-AWP-06] p.json: %s（apply の role）の Allow が scheduler:deleteschedule を %s に許しています", [workload_address, r]), messages(workload))
	}
}

test_violation_group_schedules_outside_provider_region if {
	every r in [
		"arn:aws:scheduler:eu-west-1:123456789012:schedule/tabp-admin-ops-heartbeat/*",
		"arn:aws:scheduler:us-east-1:123456789012:schedule/tabp-admin-ops-heartbeat/*",
	] {
		workload := array.concat(valid_workload, [{"Effect": "Allow", "Action": "scheduler:DeleteSchedule", "Resource": r}])
		fixture.has(sprintf("[PLAN-AWP-06] p.json: %s（apply の role）の Allow が、provider の region（ap-northeast-1）の外の %s を許しています", [workload_address, r]), messages(workload))
	}
}

test_violation_bucket_outside_log_archive if {
	rcs := array.concat(without(valid_world, policy_3_address), [policy_3_rc(array.concat(valid_policy_3, [{"Effect": "Allow", "Action": "s3:PutBucketPolicy", "Resource": "arn:aws:s3:::tabp-admin-audit-123456789012-ap-northeast-1-an"}]))])
	fixture.has(sprintf("[PLAN-AWP-06] p.json: %s（apply の role）の Allow が s3:putbucketpolicy を", [policy_3_address]), messages_for(rcs, decl))
}

# 3つの Bucket の間で Object Lock と複製の対象を入れ替えると落ちる。
test_violation_bucket_roles_swapped if {
	swapped := array.concat(valid_audit_evidence, [
		{"Effect": "Allow", "Action": "s3:PutBucketObjectLockConfiguration", "Resource": "arn:aws:s3:::tabp-admin-audit-cfg-123456789012-ap-northeast-1-an"},
		{"Effect": "Allow", "Action": "s3:PutBucketObjectLockConfiguration", "Resource": "arn:aws:s3:::tabp-admin-audit-gd-123456789012-ap-northeast-1-an"},
		{"Effect": "Allow", "Action": "s3:PutReplicationConfiguration", "Resource": "arn:aws:s3:::tabp-admin-audit-123456789012-ap-northeast-1-an"},
	])
	msgs := audit_messages(swapped)
	fixture.has(sprintf("[PLAN-AWP-06] p.json: %s（apply の role）の Allow が s3:putbucketobjectlockconfiguration を arn:aws:s3:::tabp-admin-audit-cfg-", [audit_evidence_address]), msgs)
	fixture.has(sprintf("[PLAN-AWP-06] p.json: %s（apply の role）の Allow が s3:putreplicationconfiguration を arn:aws:s3:::tabp-admin-audit-123456789012-", [audit_evidence_address]), msgs)
	fixture.has(sprintf("[PLAN-AWP-06] p.json: %s（apply の role）の Allow が s3:putbucketobjectlockconfiguration を arn:aws:s3:::tabp-admin-audit-gd-", [audit_evidence_address]), msgs)
}

# instance profile の一覧を plan の role に付く共有の頁へ移すと落ちる。
test_violation_list_instance_profiles_on_plan if {
	plan_decl := object.union(decl, {"plan_role": {"policy": "module.x.aws_iam_role_policy.this[\"plan\"]", "managed_policies": [read_address, read_2_address]}})
	rcs := array.concat(without(valid_world, read_2_address), [read_2_rc(array.concat(valid_read_2, [{"Effect": "Allow", "Action": "iam:ListInstanceProfilesForRole", "Resource": [sprintf("%s:role/tabp-admin-ops-chat", [iam])]}]))])
	fixture.has(sprintf("[PLAN-AWP-06] p.json: %s（plan の role）の Allow が iam:ListInstanceProfilesForRole を許しています", [read_2_address]), messages_for(rcs, plan_decl))
	count([m | some m in messages_for(valid_world, plan_decl); contains(m, "PLAN-AWP-06")]) == 0
}

# 作成の条件が落ちるか違う値なら落ちる。完全な ARN の Bucket でも同じ。
test_violation_create_bucket_condition if {
	bucket := "arn:aws:s3:::tabp-admin-audit-123456789012-ap-northeast-1-an"
	every c in [{}, {"StringEquals": {"s3:x-amz-bucket-namespace": "global"}}, {"StringLike": {"s3:x-amz-bucket-namespace": "account-regional"}}] {
		msgs := audit_messages(array.concat(valid_audit_evidence, [object.union({"Effect": "Allow", "Action": "s3:CreateBucket", "Resource": bucket}, {"Condition": c})]))
		fixture.has(sprintf("[PLAN-AWP-06] p.json: %s（apply の role）の Allow が s3:CreateBucket を、条件 StringEquals の s3:x-amz-bucket-namespace を account-regional に限らずに", [audit_evidence_address]), msgs)
	}
}

# 対象の Action に当たる * と ? も見る。
test_violation_named_arn_wildcard_action if {
	workload := array.concat(valid_workload, [{"Effect": "Allow", "Action": "sns:*Topic*", "Resource": "arn:aws:sns:ap-northeast-1:123456789012:tabp-admin-*"}])
	fixture.has(sprintf("[PLAN-AWP-06] p.json: %s（apply の role）の Allow が sns:*topic* を arn:aws:sns:ap-northeast-1:123456789012:tabp-admin-* に許しています", [workload_address]), messages(workload))
	plan_decl := object.union(decl, {"plan_role": {"policy": "module.x.aws_iam_role_policy.this[\"plan\"]", "managed_policies": [read_address, read_2_address]}})
	rcs := array.concat(without(valid_world, read_2_address), [read_2_rc(array.concat(valid_read_2, [{"Effect": "Allow", "Action": "iam:ListInstanceProfilesFor*", "Resource": "*"}]))])
	fixture.has(sprintf("[PLAN-AWP-06] p.json: %s（plan の role）の Allow が iam:ListInstanceProfilesForRole を許しています", [read_2_address]), messages_for(rcs, plan_decl))
}

# provider の region に置く名前を、provider の region の外に許すと落ちる。すべてを同じ別の region に置いても落ちる。
test_violation_provider_named_regions if {
	every r in ["arn:aws:sns:eu-west-1:123456789012:tabp-admin-ops-notification", "arn:aws:scheduler:us-east-1:123456789012:schedule-group/tabp-admin-ops-heartbeat"] {
		rcs := array.concat(without(valid_world, read_2_address), [read_2_rc(array.concat(valid_read_2, [{"Effect": "Allow", "Action": ["sns:GetTopicAttributes", "scheduler:GetScheduleGroup"], "Resource": r}]))])
		fixture.has(sprintf("[PLAN-AWP-06] p.json: %s（apply の role）の Allow が、provider の region（ap-northeast-1）の外の %s を許しています", [read_2_address, r]), messages_for(rcs, decl))
	}
	moved := replace(valid_workload, 6, {"Effect": "Allow", "Action": "sns:CreateTopic", "Resource": "arn:aws:sns:us-east-1:123456789012:tabp-admin-ops-notification"})
	fixture.has(sprintf("[PLAN-AWP-06] p.json: %s（apply の role）の Allow が、provider の region（ap-northeast-1）の外の arn:aws:sns:us-east-1:123456789012:tabp-admin-ops-notification を許しています", [workload_address]), messages(moved))
	count([m | some m in messages(valid_workload); contains(m, "provider の region")]) == 0
}

# workload の role・ops の policy・Bucket の読み取りも、公開名と同じ Action の別の用途（CI の role と policy、service-linked
# role、break-glass、state と出力の Bucket）の外を許すと落ちる。
test_violation_named_reads if {
	every c in [
		["iam:GetRole", sprintf("%s:role/other", [iam]), "iam:getrole"],
		["iam:GetRolePolicy", sprintf("%s:role/tabp-admin-*", [iam]), "iam:getrolepolicy"],
		["iam:GetPolicy", sprintf("%s:policy/tabp-admin-*", [iam]), "iam:getpolicy"],
		["iam:CreatePolicy", sprintf("%s:policy/tabp-admin-ci-*", [iam]), "iam:createpolicy"],
		["iam:ListInstanceProfilesForRole", sprintf("%s:role/tabp-admin-ci-apply", [iam]), "iam:listinstanceprofilesforrole"],
		["s3:GetBucketPolicy", "arn:aws:s3:::tabp-admin-other", "s3:getbucketpolicy"],
		["s3:ListBucket", "arn:aws:s3:::tabp-admin-audit-123456789012-ap-northeast-1-an", "s3:listbucket"],
	] {
		rcs := array.concat(without(valid_world, read_2_address), [read_2_rc(array.concat(valid_read_2, [{"Effect": "Allow", "Action": c[0], "Resource": c[1]}]))])
		fixture.has(sprintf("[PLAN-AWP-06] p.json: %s（apply の role）の Allow が %s を %s に許しています。用途ごと", [read_2_address, c[2], c[1]]), messages_for(rcs, decl))
	}
}

plan_inline_address := "module.x.aws_iam_role_policy.this[\"plan\"]"

plan_decl := object.union(decl, {
	"plan_role": {"policy": plan_inline_address, "managed_policies": [read_address, read_2_address]},
	"roles": ["module.x.aws_iam_role.this"],
	"apply_role": {"governance": {"management_policy": "module.x.aws_iam_policy.governance[0]"}},
})

plan_role_rc := res("aws_iam_role", "module.x.aws_iam_role.this[\"plan\"]", {"name": "tabp-admin-ci-plan"})

# 宣言の role の外（別の module）の、CI の role の名前の形の role は、読み取りの組に入らない。
other_role_rc := res("aws_iam_role", "module.y.aws_iam_role.extra", {"name": "tabp-admin-ci-extra"})

break_glass_role := sprintf("%s:role/break-glass/tabp-break-glass", [iam])

governance_rc := res("aws_iam_policy", "module.x.aws_iam_policy.governance[0]", {"name": "tabp-admin-ci-apply-identity-governance", "arn": sprintf("%s:policy/tabp-admin-ci-apply-identity-governance", [iam]), "policy": json.marshal({"Statement": [{"Sid": "ManageBreakGlassRole", "Effect": "Allow", "Action": "iam:UpdateRole", "Resource": [break_glass_role]}]})})

plan_inline_rc(statements) := res("aws_iam_role_policy", plan_inline_address, {"name": "plan", "role": "tabp-admin-ci-plan", "policy": json.marshal({"Statement": statements})})

plan_world(statements) := array.concat(valid_world, [plan_role_rc, other_role_rc, governance_rc, plan_inline_rc(array.concat(state_key_read, statements))])

test_pass_named_reads_other_uses if {
	plan_only := [
		{"Effect": "Allow", "Action": ["iam:GetRole", "iam:ListRolePolicies"], "Resource": [sprintf("%s:role/tabp-admin-ci-plan", [iam]), break_glass_role]},
		{"Effect": "Allow", "Action": "iam:GetRole", "Resource": [sprintf("%s:role/aws-service-role/config.amazonaws.com/AWSServiceRoleForConfig", [iam]), sprintf("%s:role/AWSServiceRoleForAmazonGuardDuty", [iam])]},
		{"Effect": "Allow", "Action": ["iam:GetPolicy", "iam:ListPolicyTags", "iam:ListPolicyVersions"], "Resource": [sprintf("%s:policy/tabp-admin-ci-apply-workload", [iam]), sprintf("%s:policy/tabp-admin-ci-boundary-ops-notification", [iam])]},
		{"Effect": "Allow", "Action": ["s3:ListBucket", "s3:GetBucketPolicy"], "Resource": ["arn:aws:s3:::tabp-admin-tfstate-123456789012-ap-northeast-1-an", "arn:aws:s3:::tabp-admin-tfplan-123456789012-ap-northeast-1-an"]},
	]
	count([m | some m in messages_for(plan_world(plan_only), plan_decl); contains(m, "PLAN-AWP-06")]) == 0
	apply_extra := [{"Effect": "Allow", "Action": ["s3:ListBucket", "s3:GetEncryptionConfiguration"], "Resource": "arn:aws:s3:::tabp-admin-tfstate-123456789012-ap-northeast-1-an"}]
	rcs := array.concat(without(valid_world, apply_address), [apply_rc(array.concat(valid_apply, apply_extra))])
	count([m | some m in messages_for(rcs, decl); contains(m, "PLAN-AWP-06")]) == 0
	audit_read := [
		{"Effect": "Allow", "Action": "s3:ListBucket", "Resource": "arn:aws:s3:::tabp-admin-audit-gd-123456789012-ap-northeast-1-an"},
		{"Effect": "Allow", "Action": "iam:GetRole", "Resource": sprintf("%s:role/tabp-admin-audit-gd-replication", [iam])},
	]
	world := array.concat([r | some r in valid_audit_world; r.address != audit_evidence_read_address], [audit_evidence_read_rc(audit_read)])
	count([m | some m in audit_messages_for(world, decl); contains(m, "PLAN-AWP-06")]) == 0
}

# 別の用途の組は、主体・Action・Resource を組で限る。ほかの用途の Resource に移した Action や、apply に移した plan の読み取りは落ちる。
test_violation_named_reads_cross_use if {
	every c in [
		["iam:GetRole", sprintf("%s:role/tabp-admin-ci-cleanup", [iam]), "iam:getrole"],
		["iam:GetRolePolicy", sprintf("%s:role/aws-service-role/config.amazonaws.com/AWSServiceRoleForConfig", [iam]), "iam:getrolepolicy"],
		["iam:ListPolicyVersions", sprintf("%s:policy/tabp-admin-ops-chat-read", [iam]), "iam:listpolicyversions"],
		["s3:GetMetricsConfiguration", "arn:aws:s3:::tabp-admin-tfstate-123456789012-ap-northeast-1-an", "s3:getmetricsconfiguration"],
		["s3:ListBucket", "arn:aws:s3:::tabp-admin-tfstate-123456789012-eu-west-1-an", "s3:listbucket"],
		["iam:GetRole", sprintf("%s:role/tabp-admin-ci-extra", [iam]), "iam:getrole"],
		["iam:GetRolePolicy", sprintf("%s:role/break-glass/other", [iam]), "iam:getrolepolicy"],
		["iam:GetRole", sprintf("%s:role/aws-service-role/ecs.amazonaws.com/AWSServiceRoleForECS", [iam]), "iam:getrole"],
		["iam:GetRole", sprintf("%s:role/ec2-report/tabp-ec2-report", [iam]), "iam:getrole"],
		["s3:ListBucket", "arn:aws:s3:::tabp-ec2-report-123456789012-ap-northeast-1-an", "s3:listbucket"],
		["iam:GetPolicy", sprintf("%s:policy/tabp-admin-ci-*", [iam]), "iam:getpolicy"],
		["iam:GetPolicy", sprintf("%s:policy/tabp-admin-ci-", [iam]), "iam:getpolicy"],
		["iam:GetPolicyVersion", sprintf("%s:policy/tabp-admin-ci-apply-?", [iam]), "iam:getpolicyversion"],
		["iam:ListPolicyVersions", sprintf("%s:policy/tabp-admin-ci-x/y", [iam]), "iam:listpolicyversions"],
		["iam:GetPolicy", sprintf("%s:policy/tabp-dev-ci-apply-workload", [iam]), "iam:getpolicy"],
		["iam:ListPolicyTags", sprintf("%s:policy/tabp-admin-ci-*", [iam]), "iam:listpolicytags"],
	] {
		fixture.has(sprintf("[PLAN-AWP-06] p.json: %s（plan の role）の Allow が %s を %s に許しています", [plan_inline_address, c[2], c[1]]), messages_for(plan_world([{"Effect": "Allow", "Action": c[0], "Resource": c[1]}]), plan_decl))
	}
	rcs := array.concat(without(valid_world, apply_address), [apply_rc(array.concat(valid_apply, [{"Effect": "Allow", "Action": "iam:GetPolicy", "Resource": sprintf("%s:policy/tabp-admin-ci-*", [iam])}]))])
	fixture.has(sprintf("[PLAN-AWP-06] p.json: %s（apply の role）の Allow が iam:getpolicy を %s:policy/tabp-admin-ci-* に許しています", [apply_address, iam]), messages_for(rcs, decl))

	# plan に許す CI の policy の完全な ARN の読み取りも、apply の role には許さない。
	full := sprintf("%s:policy/tabp-admin-ci-apply-workload", [iam])
	rcs_full := array.concat(without(valid_world, apply_address), [apply_rc(array.concat(valid_apply, [{"Effect": "Allow", "Action": "iam:GetPolicy", "Resource": full}]))])
	fixture.has(sprintf("[PLAN-AWP-06] p.json: %s（apply の role）の Allow が iam:getpolicy を %s に許しています", [apply_address, full]), messages_for(rcs_full, decl))
}

# account status report の読み取りは、apply の role の Action が "*" で条件なしの Deny が名指すとき（ec2_report を受けたとき）だけ通る。
test_pass_ec2_report_reads_with_deny if {
	report_role := sprintf("%s:role/ec2-report/tabp-ec2-report", [iam])
	report_bucket := "arn:aws:s3:::tabp-ec2-report-123456789012-ap-northeast-1-an"
	d := json.patch(plan_decl, [{"op": "add", "path": "/workload/apply_only_denies/-", "value": "DenyEc2ReportChange"}])
	apply := array.concat(valid_apply, [{"Sid": "DenyEc2ReportChange", "Effect": "Deny", "Action": "*", "Resource": [report_role, report_bucket]}])
	rcs := array.concat(
		without(
			plan_world([
				{"Effect": "Allow", "Action": ["iam:GetRole", "iam:GetRolePolicy"], "Resource": report_role},
				{"Effect": "Allow", "Action": ["s3:ListBucket", "s3:GetBucketPolicy"], "Resource": report_bucket},
			]),
			apply_address,
		),
		[apply_rc(apply)],
	)
	count([m | some m in messages_for(rcs, d); contains(m, "PLAN-AWP-06")]) == 0
}

# 共有の Deny は Sid を持たない（deployment-identity/ADR-0201 決定5）。Sid の無い、Action が "*" で条件なしの Deny が
# report の role と Bucket を名指せば、宣言を変えずに読み取りが通る。Sid に依る拾い方に戻ると落ちる。
test_pass_ec2_report_reads_with_sidless_shared_deny if {
	report_role := sprintf("%s:role/ec2-report/tabp-ec2-report", [iam])
	report_bucket := "arn:aws:s3:::tabp-ec2-report-123456789012-ap-northeast-1-an"
	apply := array.concat(valid_apply, [{"Effect": "Deny", "Action": "*", "Resource": [report_role, report_bucket]}])
	rcs := array.concat(
		without(
			plan_world([
				{"Effect": "Allow", "Action": ["iam:GetRole", "iam:GetRolePolicy"], "Resource": report_role},
				{"Effect": "Allow", "Action": ["s3:ListBucket", "s3:GetBucketPolicy"], "Resource": report_bucket},
			]),
			apply_address,
		),
		[apply_rc(apply)],
	)
	count([m | some m in messages_for(rcs, plan_decl); contains(m, "PLAN-AWP-06")]) == 0
}

# report の ARN を名指す Deny が、条件付きか、Action を限ったものなら、根拠にならず読み取りは落ちる。
test_violation_ec2_report_reads_with_ineligible_deny if {
	report_role := sprintf("%s:role/ec2-report/tabp-ec2-report", [iam])
	every s in [
		{"Effect": "Deny", "Action": "*", "Resource": [report_role], "Condition": {"Bool": {"aws:SecureTransport": "false"}}},
		{"Effect": "Deny", "Action": "iam:DeleteRole", "Resource": [report_role]},
	] {
		rcs := array.concat(
			without(plan_world([{"Effect": "Allow", "Action": "iam:GetRole", "Resource": report_role}]), apply_address),
			[apply_rc(array.concat(valid_apply, [s]))],
		)
		fixture.has(sprintf("[PLAN-AWP-06] p.json: %s（plan の role）の Allow が iam:getrole を %s に許しています", [plan_inline_address, report_role]), messages_for(rcs, plan_decl))
	}
}

# security の apply の CloudTrail の SLR の読み取りは通り、dev の apply では落ちる。
test_cloudtrail_slr_read_only_in_security if {
	slr := sprintf("%s:role/aws-service-role/cloudtrail.amazonaws.com/AWSServiceRoleForCloudTrail", [iam])
	rcs := array.concat(without(valid_world, read_2_address), [read_2_rc(array.concat(valid_read_2, [{"Effect": "Allow", "Action": "iam:GetRole", "Resource": slr}]))])
	count([m | some m in messages_for(rcs, decl); contains(m, "PLAN-AWP-06")]) == 0 with data.plan.lib.instance_env as "security"
	fixture.has(sprintf("[PLAN-AWP-06] p.json: %s（apply の role）の Allow が iam:getrole を %s に許しています", [read_2_address, slr]), messages_for(rcs, decl)) with data.plan.lib.instance_env as "dev"
}

# audit-evidence の Bucket の名前の region は、Action によらず provider の region と比べる。
test_violation_audit_bucket_region_any_action if {
	b := "arn:aws:s3:::tabp-admin-audit-123456789012-us-east-1-an"
	msgs := audit_messages(array.concat(valid_audit_evidence, [{"Effect": "Allow", "Action": "s3:GetBucketLocation", "Resource": b}]))
	fixture.has(sprintf("[PLAN-AWP-06] p.json: %s（apply の role）の Allow が、provider の region（ap-northeast-1）の外の %s を許しています", [audit_evidence_address, b]), msgs)
}

# state の鍵から provider の region が決まらなければ落ちる。
test_violation_provider_region_undetermined if {
	rcs := array.concat(without(valid_world, apply_address), [apply_rc(array.concat(bootstrap_denies, apply_only))])
	fixture.has("[PLAN-AWP-06] apply と plan の role の inline policy の state の鍵（ReadStateKey・DenyStateAndOutputKeyChange）から、provider の region が1つに決まりません（候補 []）", messages_for(rcs, decl))
	two := array.concat(valid_apply, [{"Sid": "DenyStateAndOutputKeyChange", "Effect": "Allow", "Action": "kms:DescribeKey", "Resource": "arn:aws:kms:eu-west-1:123456789012:key/output"}])
	fixture.has("[PLAN-AWP-06] apply と plan の role の inline policy の state の鍵（ReadStateKey・DenyStateAndOutputKeyChange）から、provider の region が1つに決まりません（候補 [\"ap-northeast-1\", \"eu-west-1\"]）", messages_for(array.concat(without(valid_world, apply_address), [apply_rc(two)]), decl))
}

# break-glass の ARN は統制の policy からだけ取る。plan の文が ManageBreakGlassRole と名乗っても、根拠にならない。
test_violation_break_glass_self_declared if {
	other := sprintf("%s:role/break-glass/other", [iam])
	fixture.has(sprintf("[PLAN-AWP-06] p.json: %s（plan の role）の Allow が iam:getrolepolicy を %s に許しています", [plan_inline_address, other]), messages_for(plan_world([{"Sid": "ManageBreakGlassRole", "Effect": "Allow", "Action": "iam:GetRolePolicy", "Resource": other}]), plan_decl))
}

# account status report の根拠は無条件の Deny * だけ。同じ Sid の Allow は根拠にならない。
test_violation_ec2_report_allow_named_deny if {
	report_bucket := "arn:aws:s3:::tabp-ec2-report-123456789012-ap-northeast-1-an"
	apply := array.concat(valid_apply, [{"Sid": "DenyEc2ReportChange", "Effect": "Allow", "Action": "s3:GetBucketLocation", "Resource": report_bucket}])
	rcs := array.concat(without(plan_world([{"Effect": "Allow", "Action": "s3:ListBucket", "Resource": report_bucket}]), apply_address), [apply_rc(apply)])
	fixture.has(sprintf("[PLAN-AWP-06] p.json: %s（plan の role）の Allow が s3:listbucket を %s に許しています", [plan_inline_address, report_bucket]), messages_for(rcs, plan_decl))
}

# 管理アカウントの plan の CloudTrail の SLR の読み取りは通る。
test_pass_management_cloudtrail_slr_read if {
	slrs := [sprintf("%s:role/aws-service-role/cloudtrail.amazonaws.com/AWSServiceRoleForCloudTrail", [iam]), sprintf("%s:role/aws-service-role/context.cloudtrail.amazonaws.com/AWSServiceRoleForCloudTrailEventContext", [iam])]
	count([m | some m in messages_for(plan_world([{"Effect": "Allow", "Action": "iam:GetRole", "Resource": slrs}]), plan_decl); contains(m, "PLAN-AWP-06")]) == 0
}

# 別のアカウントの監査の Bucket（security が参照する log-archive の Bucket）の region も、provider の region と比べる。
test_violation_foreign_audit_bucket_region if {
	every b in ["arn:aws:s3:::tabp-log-archive-audit-gd-999999999999-us-east-1-an", "arn:aws:s3:::tabp-log-archive-audit-gd-999999999999-*-an/AWSLogs/*"] {
		rcs := array.concat(without(valid_world, read_2_address), [read_2_rc(array.concat(valid_read_2, [{"Effect": "Allow", "Action": "s3:GetBucketLocation", "Resource": b}]))])
		fixture.has(sprintf("[PLAN-AWP-06] p.json: %s（apply の role）の Allow が、provider の region（ap-northeast-1）の外の %s を許しています", [read_2_address, b]), messages_for(rcs, decl))
	}
}

# 新しい読み取りの頁を plan と apply の両方で走査する。正常な組では診断が無く、同じ頁に範囲外の読み取りを足すと、両方の主体で落ちる。
audit_plan_decl := object.union(plan_decl, {"plan_role": {"managed_policies": [read_address, read_2_address, audit_evidence_read_address]}})

audit_plan_world(read) := array.concat(
	[r | some r in valid_audit_world; r.address != audit_evidence_read_address],
	[plan_role_rc, plan_inline_rc(state_key_read), audit_evidence_read_rc(read)],
)

test_audit_evidence_read_scanned_for_both_roles if {
	count([m | some m in audit_messages_for(audit_plan_world(valid_audit_evidence_read), audit_plan_decl); contains(m, "PLAN-AWP-06")]) == 0
	bad := "arn:aws:s3:::tabp-admin-other"
	msgs := audit_messages_for(audit_plan_world(array.concat(valid_audit_evidence_read, [{"Effect": "Allow", "Action": "s3:GetBucketPolicy", "Resource": bad}])), audit_plan_decl)
	every role in ["plan", "apply"] {
		fixture.has(sprintf("[PLAN-AWP-06] p.json: %s（%s の role）の Allow が s3:getbucketpolicy を %s に許しています", [audit_evidence_read_address, role, bad]), msgs)
	}
}

# GuardDuty の受けの Bucket の folder の条件を、別の頁の Allow で外すと落ちる。apply にだけ許す書き込みを plan に置いても落ちる。
test_violation_guardduty_folder_bypass if {
	rcs := array.concat(
		[r | some r in valid_audit_world; r.address != read_2_address],
		[read_2_rc(array.concat(valid_read_2, [{"Effect": "Allow", "Action": "s3:GetObjectTagging", "Resource": guardduty_folder}]))],
	)
	fixture.has(sprintf("[PLAN-AWP-06] p.json: %s（apply の role）の Allow が s3:getobjecttagging を %s に許しています。GuardDuty", [read_2_address, guardduty_folder]), audit_messages_for(rcs, decl))
	put := audit_messages_for(audit_plan_world(array.concat(valid_audit_evidence_read, [{"Effect": "Allow", "Action": "s3:PutObject", "Resource": guardduty_folder, "Condition": own_account}])), audit_plan_decl)
	fixture.has(sprintf("[PLAN-AWP-06] p.json: %s（plan の role）の Allow が s3:putobject を %s に許しています。GuardDuty", [audit_evidence_read_address, guardduty_folder]), put)
}

# 用途ごとの正例（分岐を通る組）と、主体を変えた負例。
test_pass_named_reads_each_use if {
	reads := [
		{"Effect": "Allow", "Action": "iam:GetRole", "Resource": sprintf("%s:role/aws-service-role/management.chatbot.amazonaws.com/AWSServiceRoleForAWSChatbot", [iam])},
		{"Effect": "Allow", "Action": ["iam:GetPolicy", "iam:GetPolicyVersion"], "Resource": sprintf("%s:policy/tabp-admin-ops-chat-read", [iam])},
	]
	rcs := array.concat(without(plan_world([]), read_2_address), [read_2_rc(array.concat(valid_read_2, reads))])
	count([m | some m in messages_for(rcs, plan_decl); contains(m, "PLAN-AWP-06")]) == 0
	sec := array.concat(without(valid_world, read_2_address), [read_2_rc(array.concat(valid_read_2, [{"Effect": "Allow", "Action": "iam:GetRolePolicy", "Resource": sprintf("%s:role/tabp-admin-sec-config-org", [iam])}]))])
	count([m | some m in messages_for(sec, decl); contains(m, "PLAN-AWP-06")]) == 0 with data.plan.lib.instance_env as "security"
	ecr := array.concat(without(valid_world, read_2_address), [read_2_rc(array.concat(valid_read_2, [{"Effect": "Allow", "Action": "iam:GetRole", "Resource": sprintf("%s:role/tabp-admin-ecr-publish-app", [iam])}]))])
	count([m | some m in messages_for(ecr, decl); contains(m, "PLAN-AWP-06")]) == 0 with data.plan.lib.instance_env as "dev"
	fixture.has("[PLAN-AWP-06]", messages_for(ecr, decl)) with data.plan.lib.instance_env as "security"
}

# image-registry の push の role の読み取りは、論理名ごとの完全な ARN だけ（決定13）。接頭辞の pattern、論理名の形に合わない名前、
# push の role でない ecr- の名前は、dev でも落ちる。
test_violation_image_registry_role_read_not_full_arn if {
	every r in [
		sprintf("%s:role/tabp-admin-ecr-*", [iam]),
		sprintf("%s:role/tabp-admin-ecr-publish-*", [iam]),
		sprintf("%s:role/tabp-admin-ecr-publish-App", [iam]),
		sprintf("%s:role/tabp-admin-ecr-publish-abcdefghijklmnopqrstu", [iam]),
		sprintf("%s:role/tabp-admin-ecr-publish-app/x", [iam]),
		sprintf("%s:role/tabp-admin-ecr-other", [iam]),
	] {
		rcs := array.concat(without(valid_world, read_2_address), [read_2_rc(array.concat(valid_read_2, [{"Effect": "Allow", "Action": "iam:GetRole", "Resource": r}]))])
		fixture.has(sprintf("[PLAN-AWP-06] p.json: %s（apply の role）の Allow が iam:getrole を %s に許しています。用途ごと", [read_2_address, r]), messages_for(rcs, decl)) with data.plan.lib.instance_env as "dev"
	}
}

test_violation_plan_reads_moved_to_apply if {
	every c in [
		["iam:GetRole", sprintf("%s:role/tabp-admin-ci-plan", [iam]), "iam:getrole"],
		["iam:GetRolePolicy", break_glass_role, "iam:getrolepolicy"],
		["iam:GetRole", sprintf("%s:role/aws-service-role/guardduty.amazonaws.com/AWSServiceRoleForAmazonGuardDuty", [iam]), "iam:getrole"],
		["iam:GetRole", sprintf("%s:role/aws-service-role/cloudtrail.amazonaws.com/AWSServiceRoleForCloudTrail", [iam]), "iam:getrole"],
	] {
		rcs := array.concat(without(plan_world([]), read_2_address), [read_2_rc(array.concat(valid_read_2, [{"Effect": "Allow", "Action": c[0], "Resource": c[1]}]))])
		msgs := messages_for(array.concat(without(rcs, apply_address), [apply_rc(array.concat(valid_apply, [{"Effect": "Allow", "Action": c[0], "Resource": c[1]}]))]), plan_decl)
		fixture.has(sprintf("[PLAN-AWP-06] p.json: %s（apply の role）の Allow が %s を %s に許しています", [apply_address, c[2], c[1]]), msgs)
	}
}

# Bucket の名前に wildcard を持つ Resource も、folder に届くなら同じ組に限る。
test_violation_guardduty_folder_wildcard_bucket if {
	wide := "arn:aws:s3:::tabp-admin-audit-gd-*/AWSLogs/*"
	msgs := audit_messages_for(audit_plan_world(array.concat(valid_audit_evidence_read, [{"Effect": "Allow", "Action": "s3:GetObjectTagging", "Resource": wide, "Condition": own_account}])), audit_plan_decl)
	every role in ["plan", "apply"] {
		fixture.has(sprintf("[PLAN-AWP-06] p.json: %s（%s の role）の Allow が s3:getobjecttagging を %s に許しています。GuardDuty", [audit_evidence_read_address, role, wide]), msgs)
	}
}

# 正しい folder でも、条件のアカウントが違えば落ちる。apply の書き込みは正しい組なら通る。
test_guardduty_folder_condition_and_apply_write if {
	other := {"StringEquals": {"s3:ResourceAccount": "210987654321"}}
	msgs := audit_messages_for(audit_plan_world(array.concat(valid_audit_evidence_read, [{"Effect": "Allow", "Action": "s3:GetObject", "Resource": guardduty_folder, "Condition": other}])), audit_plan_decl)
	fixture.has(sprintf("[PLAN-AWP-06] p.json: %s（plan の role）の Allow が s3:getobject を %s に許しています。GuardDuty", [audit_evidence_read_address, guardduty_folder]), msgs)
	write := array.concat(valid_audit_evidence, [{"Effect": "Allow", "Action": "s3:PutObject", "Resource": guardduty_folder, "Condition": own_account}])
	count([m | some m in audit_messages(write); contains(m, "PLAN-AWP-06")]) == 0
}

# サービス基盤のリポジトリの CI の4つの role の読み取りは、払い出しを持つ env の plan の role に、完全な ARN の4本だけ通る。
service_role(x) := sprintf("%s:role/tabp-admin-ci-service-%s", [iam, x])

service_role_read := {"Effect": "Allow", "Action": ["iam:GetRole", "iam:GetRolePolicy", "iam:ListAttachedRolePolicies", "iam:ListRolePolicies"], "Resource": [service_role("plan"), service_role("backend"), service_role("resource"), service_role("unlock")]}

test_pass_service_role_read_on_plan_in_provisioned_envs if {
	every env in ["dev", "stg", "prd"] {
		count([m | some m in messages_for(plan_world([service_role_read]), plan_decl); contains(m, "PLAN-AWP-06")]) == 0 with data.plan.lib.instance_env as env
	}
}

test_violation_service_role_read_outside_provisioned_envs if {
	every env in ["admin", "security", "log-archive"] {
		fixture.has(sprintf("[PLAN-AWP-06] p.json: %s（plan の role）の Allow が iam:getrole を %s に許しています", [plan_inline_address, service_role("plan")]), messages_for(plan_world([service_role_read]), plan_decl)) with data.plan.lib.instance_env as env
	}
}

test_violation_service_role_read_other_name if {
	other := sprintf("%s:role/tabp-admin-ci-service-other", [iam])
	fixture.has(sprintf("[PLAN-AWP-06] p.json: %s（plan の role）の Allow が iam:getrole を %s に許しています", [plan_inline_address, other]), messages_for(plan_world([{"Effect": "Allow", "Action": "iam:GetRole", "Resource": other}]), plan_decl)) with data.plan.lib.instance_env as "dev"
}

test_violation_service_role_read_on_apply if {
	every r in ["backend", "resource"] {
		rcs := array.concat(without(valid_world, read_2_address), [read_2_rc(array.concat(valid_read_2, [{"Effect": "Allow", "Action": "iam:GetRole", "Resource": service_role(r)}]))])
		fixture.has(sprintf("[PLAN-AWP-06] p.json: %s（apply の role）の Allow が iam:getrole を %s に許しています", [read_2_address, service_role(r)]), messages_for(rcs, decl)) with data.plan.lib.instance_env as "dev"
	}
}

test_violation_service_resource_role_read_outside_provisioned_envs if {
	every env in ["admin", "security", "log-archive"] {
		fixture.has(sprintf("[PLAN-AWP-06] p.json: %s（plan の role）の Allow が iam:getrole を %s に許しています", [plan_inline_address, service_role("resource")]), messages_for(plan_world([{"Effect": "Allow", "Action": "iam:GetRole", "Resource": service_role("resource")}]), plan_decl)) with data.plan.lib.instance_env as env
	}
}

# 払い出しの3つの Bucket の設定の読み取りは、払い出しを持つ env の plan の role に、完全な ARN の3本だけ通る。
service_bucket(kind) := sprintf("arn:aws:s3:::tabp-svc-admin-%s-123456789012-ap-northeast-1-an", [kind])

service_bucket_read := {"Effect": "Allow", "Action": ["s3:ListBucket", "s3:GetBucketPolicy", "s3:GetEncryptionConfiguration", "s3:ListTagsForResource", "s3:GetReplicationConfiguration"], "Resource": [service_bucket("tfstate"), service_bucket("tfplan"), service_bucket("tfapply")]}

test_pass_service_bucket_read_on_plan_in_provisioned_envs if {
	every env in ["dev", "stg", "prd"] {
		count([m | some m in messages_for(plan_world([service_bucket_read]), plan_decl); contains(m, "PLAN-AWP-06")]) == 0 with data.plan.lib.instance_env as env
	}
}

test_violation_service_bucket_read_outside_provisioned_envs if {
	every env in ["admin", "security", "log-archive"] {
		fixture.has(sprintf("[PLAN-AWP-06] p.json: %s（plan の role）の Allow が s3:listbucket を %s に許しています", [plan_inline_address, service_bucket("tfstate")]), messages_for(plan_world([service_bucket_read]), plan_decl)) with data.plan.lib.instance_env as env
	}
}

test_violation_service_bucket_read_other_name if {
	every b in [
		"arn:aws:s3:::tabp-svc-admin-tfother-123456789012-ap-northeast-1-an",
		"arn:aws:s3:::tabp-svc-dev-tfstate-123456789012-ap-northeast-1-an",
		"arn:aws:s3:::tabp-svc-admin-tfstate-123456789012-eu-west-1-an",
	] {
		fixture.has(sprintf("[PLAN-AWP-06] p.json: %s（plan の role）の Allow が s3:listbucket を %s に許しています", [plan_inline_address, b]), messages_for(plan_world([{"Effect": "Allow", "Action": "s3:ListBucket", "Resource": b}]), plan_decl)) with data.plan.lib.instance_env as "dev"
	}
}

test_violation_service_bucket_read_on_apply if {
	rcs := array.concat(without(valid_world, read_2_address), [read_2_rc(array.concat(valid_read_2, [{"Effect": "Allow", "Action": "s3:ListBucket", "Resource": service_bucket("tfstate")}]))])
	fixture.has(sprintf("[PLAN-AWP-06] p.json: %s（apply の role）の Allow が s3:listbucket を %s に許しています", [read_2_address, service_bucket("tfstate")]), messages_for(rcs, decl)) with data.plan.lib.instance_env as "dev"
}

test_violation_service_bucket_metrics_read if {
	fixture.has(sprintf("[PLAN-AWP-06] p.json: %s（plan の role）の Allow が s3:getmetricsconfiguration を %s に許しています", [plan_inline_address, service_bucket("tfstate")]), messages_for(plan_world([{"Effect": "Allow", "Action": "s3:GetMetricsConfiguration", "Resource": service_bucket("tfstate")}]), plan_decl)) with data.plan.lib.instance_env as "dev"
}

# --- image-registry の論理名ごとの boundary と、push の role の書き込みの対の文の頁（deployment-identity/ADR-0201 決定14・15・17） ---

roles_page_address(key) := sprintf("%saws_iam_policy.image_registry_roles[\"%s\"]", [g, key])

name_boundary_address(name) := sprintf("%saws_iam_policy.boundary[\"image-registry-%s\"]", [g, name])

name_boundary_arn(name) := sprintf("%s:policy/tabp-admin-ci-boundary-image-registry-%s", [iam, name])

publish_role(name) := sprintf("%s:role/tabp-admin-ecr-publish-%s", [iam, name])

name_patch := [
	{"op": "add", "path": "/workload/boundary_patterns", "value": {"image-registry": {"key_prefix": "image-registry-", "role_prefix": "publish-"}}},
	{"op": "add", "path": "/workload/image_registry_roles", "value": [roles_page_address("roles"), roles_page_address("roles-2"), roles_page_address("roles-3")]},
]

name_decl := json.patch(decl, name_patch)

name_boundary_rc(name, allow) := res("aws_iam_policy", name_boundary_address(name), {"name": sprintf("tabp-admin-ci-boundary-image-registry-%s", [name]), "arn": name_boundary_arn(name), "policy": json.marshal({"Statement": array.concat(allow, bootstrap_denies)})})

name_allow(name) := [{"Effect": "Allow", "Action": ["ecr:PutImage", "ecr:UploadLayerPart"], "Resource": sprintf("arn:aws:ecr:ap-northeast-1:123456789012:repository/tabp-admin/%s", [name])}]

roles_page_rc(key, statements) := res("aws_iam_policy", roles_page_address(key), {"name": sprintf("tabp-admin-ci-apply-image-registry-%s", [key]), "arn": sprintf("%s:policy/tabp-admin-ci-apply-image-registry-%s", [iam, key]), "policy": json.marshal({"Statement": statements})})

# 対の文: 論理名の role の完全な ARN に、その論理名の boundary だけを条件にする。
name_pair(name) := pair_write(publish_role(name), name_boundary_arn(name))

# 管理の policy は push の role の書き込みを持たない（対の文の頁へ移る）。
name_image_registry := [valid_image_registry[0]]

# usecase の名前の boundary は、サービス基盤のリポジトリが作る push の role 専用（払い出しの token の範囲と registry へのログイン）。
service_push_allow := [
	service_publish_stmt(service_scope, service_principal),
	{"Effect": "Allow", "Action": "ecr:GetAuthorizationToken", "Resource": "*"},
]

name_world_with(shared, page) := array.concat(without(image_world(name_image_registry), ecr_boundary_address), [
	ecr_boundary_rc(array.concat(shared, bootstrap_denies)),
	name_boundary_rc("app", name_allow("app")),
	name_boundary_rc("web", name_allow("web")),
	roles_page_rc("roles", page),
])

name_world(page) := name_world_with(service_push_allow, page)

valid_name_page := [name_pair("app"), name_pair("web")]

name_messages(rcs) := image_messages_for(rcs, name_decl)

test_pass_image_registry_name_pairs if {
	count(name_messages(name_world(valid_name_page))) == 0
}

# ある論理名の role に、別の論理名の boundary を付けられる文は落ちる。
test_violation_image_registry_pair_with_other_name_boundary if {
	s := pair_write(publish_role("app"), [ecr_boundary_arn, name_boundary_arn("web")])
	msgs := name_messages(name_world([s, name_pair("web")]))
	some m in msgs
	startswith(m, sprintf("[PLAN-AWP-02] p.json: %s の Allow が組 image-registry-app の role %s への", [roles_page_address("roles"), publish_role("app")]))
}

# 論理名ごとの boundary が在る usecase の role を、接頭辞の pattern で書けると落ちる。
test_violation_image_registry_role_pattern_with_name_boundaries if {
	s := pair_write([ecr_roles], [ecr_boundary_arn])
	fixture.has(sprintf("[PLAN-AWP-02] p.json: %s の Allow が usecase image-registry の role への", [roles_page_address("roles")]), name_messages(name_world(array.concat(valid_name_page, [s]))))
}

# 対の文が無いとその論理名の role の管理が止まり、usecase の名前の boundary も条件に許すと、論理名ごとの boundary の無い role を作れる。
test_violation_image_registry_pair_missing_or_with_usecase_boundary if {
	fixture.has(sprintf("[PLAN-AWP-02] 組 image-registry-web の role %s への", [publish_role("web")]), name_messages(name_world([name_pair("app")])))
	with_usecase := pair_write(publish_role("web"), [ecr_boundary_arn, name_boundary_arn("web")])
	fixture.has(sprintf("[PLAN-AWP-02] p.json: %s の Allow が組 image-registry-web の role %s への", [roles_page_address("roles"), publish_role("web")]), name_messages(name_world([name_pair("app"), with_usecase])))
}

# 論理名ごとの boundary の Resource "*" は、Action が ecr:GetAuthorizationToken だけの文に限り、NotResource も落とす。
test_violation_image_registry_name_boundary_wildcard if {
	login := {"Effect": "Allow", "Action": "ecr:GetAuthorizationToken", "Resource": "*"}
	every allow in [
		{"Effect": "Allow", "Action": ["ecr:PutImage"], "Resource": "*"},
		{"Effect": "Allow", "Action": ["ecr:GetAuthorizationToken", "ecr:PutImage"], "Resource": "*"},
		{"Effect": "Allow", "NotAction": ["ecr:DeleteRepository"], "Resource": "*"},
	] {
		rcs := array.concat(without(name_world(valid_name_page), name_boundary_address("web")), [name_boundary_rc("web", array.concat(name_allow("web"), [login, allow]))])
		fixture.has(sprintf("[PLAN-AWP-02] p.json: %s（組 image-registry-web の boundary）の Allow が、ecr:GetAuthorizationToken だけでない文で Resource \"*\" を許しています", [name_boundary_address("web")]), name_messages(rcs))
	}
	not_resource := {"Effect": "Allow", "Action": ["ecr:PutImage"], "NotResource": "arn:aws:ecr:ap-northeast-1:123456789012:repository/tabp-admin/app"}
	rcs := array.concat(without(name_world(valid_name_page), name_boundary_address("web")), [name_boundary_rc("web", array.concat(name_allow("web"), [not_resource]))])
	fixture.has(sprintf("[PLAN-AWP-02] p.json: %s（組 image-registry-web の boundary）の Allow が NotResource で許しています", [name_boundary_address("web")]), name_messages(rcs))
}

# ログインだけの文の Resource "*" は通る。
test_pass_image_registry_name_boundary_login if {
	login := {"Effect": "Allow", "Action": "ecr:GetAuthorizationToken", "Resource": "*"}
	rcs := array.concat(without(name_world(valid_name_page), name_boundary_address("web")), [name_boundary_rc("web", array.concat(name_allow("web"), [login]))])
	count([m | some m in name_messages(rcs); contains(m, "組 image-registry-web の boundary）の Allow")]) == 0
}

# usecase の名前の boundary の Allow は、ログインだけの文と、ほかの token の範囲をその範囲の push の role に限った文だけ。本リポジトリの
# repository に重なる Resource（接頭辞・ワイルドカード・範囲の中の ARN・token の位置のワイルドカード）、NotAction・NotResource、条件の
# 欠落、別の範囲の role の条件、複数の Resource は落ちる。負例は、その性質のほかを正しい形に保つ。
# push の語彙の8つ（image-registry/ADR-0102 決定1）。期待値は字面で書く。
service_push_actions := [
	"ecr:BatchCheckLayerAvailability", "ecr:BatchGetImage", "ecr:CompleteLayerUpload", "ecr:DescribeImageScanFindings",
	"ecr:DescribeImages", "ecr:InitiateLayerUpload", "ecr:PutImage", "ecr:UploadLayerPart",
]

service_publish_stmt(resource, principal) := {"Effect": "Allow", "Action": service_push_actions, "Resource": resource, "Condition": {"ArnLike": {"aws:PrincipalArn": principal}}}

service_principal := sprintf("%s:role/acmesvc-admin-ecr-publish-*", [iam])

service_scope := "arn:aws:ecr:ap-northeast-1:123456789012:repository/acmesvc-admin/*"

test_violation_image_registry_usecase_boundary_shapes if {
	login := {"Effect": "Allow", "Action": "ecr:GetAuthorizationToken", "Resource": "*"}
	every allow in [
		{"Effect": "Allow", "Action": ["ecr:PutImage"], "Resource": ecr_repositories},
		{"Effect": "Allow", "Action": ["ecr:PutImage"], "Resource": "arn:aws:ecr:ap-northeast-1:123456789012:repository/tabp-admin/app"},
		{"Effect": "Allow", "Action": ["ecr:PutImage"], "Resource": "arn:aws:ecr:*:*:repository/*"},
		{"Effect": "Allow", "Action": ["ecr:PutImage", "ecr:GetAuthorizationToken"], "Resource": "*"},
		{"Effect": "Allow", "NotAction": ["ecr:DeleteRepository"], "Resource": "*"},
		service_publish_stmt("arn:aws:ecr:ap-northeast-1:123456789012:repository/acme*-admin/*", sprintf("%s:role/acme*-admin-ecr-publish-*", [iam])),
		object.union(service_publish_stmt(service_scope, service_principal), {"NotAction": ["ecr:DeleteRepository"]}),
		object.union(service_publish_stmt(service_scope, service_principal), {"NotResource": ecr_repositories}),
		object.union(service_publish_stmt(service_scope, service_principal), {"Action": array.concat(service_push_actions, ["ecr:DeleteRepository"])}),
		object.union(service_publish_stmt(service_scope, service_principal), {"Action": array.slice(service_push_actions, 1, 8)}),
		object.union(service_publish_stmt(service_scope, service_principal), {"Action": array.concat(["ecr:DeleteRepository"], array.slice(service_push_actions, 1, 8))}),
		service_publish_stmt("arn:aws:ecr:ap-northeast-1:123456789012:repository/tabp-admin/*", sprintf("%s:role/tabp-admin-ecr-publish-*", [iam])),
		service_publish_stmt("arn:aws:ecr:ap-northeast-1:123456789012:repository/acmesvc-dev/*", sprintf("%s:role/acmesvc-dev-ecr-publish-*", [iam])),
		service_publish_stmt("arn:aws:ecr:eu-west-1:123456789012:repository/acmesvc-admin/*", service_principal),
		service_publish_stmt(service_scope, sprintf("%s:role/othersvc-admin-ecr-publish-*", [iam])),
		service_publish_stmt(service_scope, sprintf("%s:role/*", [iam])),
		service_publish_stmt([service_scope, ecr_repositories], service_principal),
		object.remove(service_publish_stmt(service_scope, service_principal), ["Condition"]),
		object.union(service_publish_stmt(service_scope, service_principal), {"Condition": {"ArnLike": {"aws:PrincipalArn": service_principal}, "StringEquals": {"aws:PrincipalAccount": "123456789012"}}}),
		object.union(object.remove(service_publish_stmt(service_scope, service_principal), ["Resource"]), {"NotResource": ecr_repositories}),
	] {
		fixture.has(sprintf("[PLAN-AWP-02] p.json: %s（usecase image-registry の名前の boundary）の Allow ", [ecr_boundary_address]), name_messages(name_world_with([service_push_allow[0], login, allow], valid_name_page)))
	}
}

# 別の token の範囲と、Resource "*" の registry へのログインだけなら通る。
test_pass_image_registry_usecase_boundary_service_only if {
	msgs := name_messages(name_world(valid_name_page))
	count([m | some m in msgs; contains(m, "（usecase image-registry の名前の boundary）の Allow")]) == 0
}

# 引き継ぐ論理名（deployment-identity/ADR-0003 決定7）の push の role と repository の組を usecase の名前の boundary が許し、
# 付け替えの間は、対の文の頁がその role への iam:PutRolePermissionsBoundary を usecase の名前の boundary の条件でも許す（決定14・15）。
# 引継ぎの1組は、サービス基盤の plan の role の inline policy の3つの読み取りの文と、資源の role の名前から決まる
# （plan.deployment_identity_service_registry の transfer_pairs）。
transfer_publish_stmt(name) := {"Effect": "Allow", "Action": service_push_actions, "Resource": sprintf("arn:aws:ecr:ap-northeast-1:123456789012:repository/tabp-admin/%s", [name]), "Condition": {"ArnEquals": {"aws:PrincipalArn": publish_role(name)}}}

transfer_swap(name) := {"Effect": "Allow", "Action": "iam:PutRolePermissionsBoundary", "Resource": publish_role(name), "Condition": {"StringEquals": {"iam:PermissionsBoundary": ecr_boundary_arn}}}

transfer_anchor_rcs(name) := [
	res("aws_iam_role", sprintf("%saws_iam_role.service[\"resource\"]", [g]), {"name": "tabp-admin-ci-service-resource"}),
	res("aws_iam_role_policy", sprintf("%saws_iam_role_policy.service[\"plan\"]", [g]), {"name": "tabp-admin-ci-service-plan", "policy": json.marshal({"Statement": [
		{"Sid": "ReadTransferredRepositories", "Effect": "Allow", "Action": ["ecr:DescribeRepositories"], "Resource": [sprintf("arn:aws:ecr:ap-northeast-1:123456789012:repository/tabp-admin/%s", [name])]},
		{"Sid": "ReadTransferredKey", "Effect": "Allow", "Action": ["kms:DescribeKey"], "Resource": "arn:aws:kms:ap-northeast-1:123456789012:key/7e7e7e7e-12ab-34cd-56ef-1234567890ab"},
		{"Sid": "ReadTransferredPushRoles", "Effect": "Allow", "Action": ["iam:GetRole"], "Resource": [publish_role(name)]},
	]})}),
]

transfer_world(shared, page) := array.concat(name_world_with(shared, page), transfer_anchor_rcs("app"))

transfer_shared := array.concat(service_push_allow, [transfer_publish_stmt("app")])

transfer_page := [name_pair("app"), transfer_swap("app"), name_pair("web")]

test_pass_image_registry_transfer_pair if {
	count(name_messages(transfer_world(transfer_shared, transfer_page))) == 0
}

# 引継ぎの1組があるのに付け替えの文が無いと、その role の付け替えが止まる。
test_violation_image_registry_transfer_swap_missing if {
	msgs := name_messages(transfer_world(transfer_shared, valid_name_page))
	fixture.has(sprintf("[PLAN-AWP-02] 組 image-registry-app の role %s への iam:putrolepermissionsboundary を許す boundary が", [publish_role("app")]), msgs)
	fixture.has(sprintf("[PLAN-AWP-02] 引き継ぐ論理名 app の push の role %s を usecase の名前の boundary へ付け替える文が、apply の role の policy 全体に 0 個、対の文の頁に 0 個です", [publish_role("app")]), msgs)
}

# 共有の boundary の組の文と付け替えの文を一緒に消しても、引継ぎの1組は plan の role から決まるので両方の欠落を落とす。
test_violation_image_registry_transfer_both_missing if {
	msgs := name_messages(transfer_world(service_push_allow, valid_name_page))
	fixture.has(sprintf("[PLAN-AWP-02] p.json: %s（usecase image-registry の名前の boundary）が、引継ぎの1組", [ecr_boundary_address]), msgs)
	fixture.has(sprintf("[PLAN-AWP-02] 引き継ぐ論理名 app の push の role %s を usecase の名前の boundary へ付け替える文が、apply の role の policy 全体に 0 個、対の文の頁に 0 個です", [publish_role("app")]), msgs)
}

# 組の文と付け替えの文は、それぞれ文書の Statement の並びでちょうど1つ（同じ文の重複も2つと数える）。
test_violation_image_registry_transfer_duplicates if {
	fixture.has(sprintf("[PLAN-AWP-02] p.json: %s（usecase image-registry の名前の boundary）が、引継ぎの1組", [ecr_boundary_address]), name_messages(transfer_world(array.concat(transfer_shared, [transfer_publish_stmt("app")]), transfer_page)))
	fixture.has(sprintf("[PLAN-AWP-02] 引き継ぐ論理名 app の push の role %s を usecase の名前の boundary へ付け替える文が、apply の role の policy 全体に 2 個、対の文の頁に 2 個です", [publish_role("app")]), name_messages(transfer_world(transfer_shared, array.concat(transfer_page, [transfer_swap("app")]))))
}

# 付け替えの文を対の文の頁から別の apply の role の policy へ移すと、対の文の頁では0個になり、移した先でも落ちる。
test_violation_image_registry_transfer_swap_moved if {
	rcs := array.concat(without(transfer_world(transfer_shared, valid_name_page), image_registry_address), [image_registry_rc(array.concat(name_image_registry, [transfer_swap("app")]))])
	msgs := name_messages(rcs)
	fixture.has(sprintf("[PLAN-AWP-02] 引き継ぐ論理名 app の push の role %s を usecase の名前の boundary へ付け替える文が、apply の role の policy 全体に 1 個、対の文の頁に 0 個です", [publish_role("app")]), msgs)
	fixture.has(sprintf("[PLAN-AWP-02] p.json: %s が、引き継ぐ論理名 app の push の role の付け替えの文を持ちます", [image_registry_address]), msgs)
}

# 付け替えの文を、対の文を持たない別の宣言した頁へ複製すると、全体で2個になり、複製した頁でも落ちる。
test_violation_image_registry_transfer_swap_on_other_page if {
	msgs := name_messages(array.concat(transfer_world(transfer_shared, transfer_page), [roles_page_rc("roles-2", [transfer_swap("app")])]))
	fixture.has(sprintf("[PLAN-AWP-02] 引き継ぐ論理名 app の push の role %s を usecase の名前の boundary へ付け替える文が、apply の role の policy 全体に 2 個、対の文の頁に 1 個です", [publish_role("app")]), msgs)
	fixture.has(sprintf("[PLAN-AWP-02] p.json: %s が、引き継ぐ論理名 app の push の role の付け替えの文を持ちます", [roles_page_address("roles-2")]), msgs)
}

# 付け替えの文は、引継ぎの1組の role に、usecase の名前の boundary の条件で、iam:PutRolePermissionsBoundary だけを許す形に限る。
# 引継ぎの1組が無い instance の付け替えの文も落ちる。
test_violation_image_registry_transfer_swap_shapes if {
	every page in [
		[name_pair("app"), name_pair("web"), transfer_swap("web")],
		[name_pair("app"), object.union(transfer_swap("app"), {"Action": ["iam:PutRolePermissionsBoundary", "iam:PutRolePolicy"]}), name_pair("web")],
		[name_pair("app"), object.union(transfer_swap("app"), {"Resource": [publish_role("app"), publish_role("web")]}), name_pair("web")],
	] {
		some m in name_messages(transfer_world(transfer_shared, page))
		startswith(m, sprintf("[PLAN-AWP-02] p.json: %s の Allow が組 image-registry-", [roles_page_address("roles")]))
	}
	count([m | some m in name_messages(name_world(transfer_page)); startswith(m, sprintf("[PLAN-AWP-02] p.json: %s の Allow が組 image-registry-app", [roles_page_address("roles")]))]) == 1
}

# 組の文は、push の語彙の8つを、引継ぎの1組の repository 1つに、その組の push の role の ArnEquals で限る形だけが通る。
# 引継ぎの1組が無い instance の組の文も落ちる。
test_violation_image_registry_transfer_publish_shapes if {
	ok := transfer_publish_stmt("app")
	every allow in [
		object.remove(ok, ["Condition"]),
		object.union(ok, {"Condition": {"ArnLike": {"aws:PrincipalArn": publish_role("app")}}}),
		object.union(ok, {"Condition": {"ArnEquals": {"aws:PrincipalArn": publish_role("web")}}}),
		object.union(ok, {"Condition": {"ArnEquals": {"aws:PrincipalArn": [publish_role("app"), publish_role("web")]}}}),
		object.union(ok, {"Resource": "arn:aws:ecr:ap-northeast-1:123456789012:repository/tabp-admin/*"}),
		object.union(ok, {"Resource": "arn:aws:ecr:eu-west-1:123456789012:repository/tabp-admin/app"}),
		object.union(ok, {"Resource": "arn:aws:ecr:ap-northeast-1:123456789012:repository/other-admin/app"}),
		object.union(ok, {"Resource": ["arn:aws:ecr:ap-northeast-1:123456789012:repository/tabp-admin/app", "arn:aws:ecr:ap-northeast-1:123456789012:repository/tabp-admin/web"]}),
		object.union(ok, {"Action": array.concat(service_push_actions, ["ecr:DeleteRepository"])}),
		transfer_publish_stmt("web"),
	] {
		fixture.has(sprintf("[PLAN-AWP-02] p.json: %s（usecase image-registry の名前の boundary）の Allow ", [ecr_boundary_address]), name_messages(transfer_world(array.concat(transfer_shared, [allow]), transfer_page)))
	}
	fixture.has(sprintf("[PLAN-AWP-02] p.json: %s（usecase image-registry の名前の boundary）の Allow ", [ecr_boundary_address]), name_messages(name_world_with(transfer_shared, valid_name_page)))
}

# 論理名ごとの boundary の名前と、頁の名前は、name_prefix と key から組む。
test_violation_image_registry_name_boundary_name if {
	bad := object.union(name_boundary_rc("web", name_allow("web")), {"change": {"after": {"name": "tabp-admin-ci-boundary-image-registry-app"}}})
	fixture.has(sprintf("[PLAN-AWP-00] %s の名前", [name_boundary_address("web")]), name_messages(array.concat(without(name_world(valid_name_page), name_boundary_address("web")), [bad])))
}

test_violation_image_registry_roles_page_name if {
	bad := object.union(roles_page_rc("roles", valid_name_page), {"change": {"after": {"name": "tabp-admin-ci-apply-image-registry-roles-2"}}})
	fixture.has(sprintf("[PLAN-AWP-00] %s の名前", [roles_page_address("roles")]), name_messages(array.concat(without(name_world(valid_name_page), roles_page_address("roles")), [bad])))
}

# 宣言に無い index key の頁は、apply の role の policy として見られないので落ちる。
test_violation_image_registry_undeclared_roles_page if {
	extra := roles_page_rc("roles-4", [pair_write([ecr_roles], [ecr_boundary_arn])])
	fixture.has(sprintf("[PLAN-AWP-00] p.json: %s は、deployment_identity.workload.image_registry_roles の宣言に無い頁です", [roles_page_address("roles-4")]), name_messages(array.concat(name_world(valid_name_page), [extra])))
}

# 論理名ごとの boundary の Deny も、apply の role の Deny と同じ文にする。
test_violation_image_registry_name_boundary_deny_differs if {
	bad := res("aws_iam_policy", name_boundary_address("web"), {"name": "tabp-admin-ci-boundary-image-registry-web", "arn": name_boundary_arn("web"), "policy": json.marshal({"Statement": array.concat(name_allow("web"), [bootstrap_denies[0]])})})
	fixture.has(sprintf("[PLAN-AWP-05] p.json: %s の Deny が、apply の role %s の Deny", [name_boundary_address("web"), apply_address]), name_messages(array.concat(without(name_world(valid_name_page), name_boundary_address("web")), [bad])))
}

# key が pattern に当たっても、論理名の形でない instance は宣言に無い boundary として数が合わない。
test_violation_image_registry_name_boundary_bad_key if {
	bad := res("aws_iam_policy", sprintf("%saws_iam_policy.boundary[\"image-registry-App\"]", [g]), {"name": "tabp-admin-ci-boundary-image-registry-App", "arn": name_boundary_arn("App"), "policy": json.marshal({"Statement": array.concat(name_allow("App"), bootstrap_denies)})})
	fixture.has("[PLAN-AWP-00] plan の boundary の instance", name_messages(array.concat(name_world(valid_name_page), [bad])))
}

# boundary_patterns の形の誤りは宣言の誤りとして落ちる。
test_violation_image_registry_boundary_patterns_shape if {
	every patch in [
		[{"op": "replace", "path": "/workload/boundary_patterns/image-registry", "value": {"key_prefix": "image-registry-"}}],
		[{"op": "replace", "path": "/workload/boundary_patterns", "value": {"ops-x": {"key_prefix": "x-", "role_prefix": "publish-"}}}],
		[{"op": "replace", "path": "/workload/image_registry_roles", "value": [roles_page_address("roles"), roles_page_address("pages")]}],
	] {
		fixture.has("[PLAN-AWP-00] data.policy_plan.deployment_identity.workload が無いか", image_messages_for(name_world(valid_name_page), json.patch(name_decl, patch)))
	}
}

# 論理名ごとの boundary が入力に1つも無くても、pattern を宣言した usecase の接頭辞の role の書き込みは通さない。
test_violation_image_registry_role_pattern_without_name_boundaries if {
	world := array.concat(image_world(name_image_registry), [roles_page_rc("roles", [pair_write([ecr_roles], [ecr_boundary_arn])])])
	fixture.has(sprintf("[PLAN-AWP-02] p.json: %s の Allow が usecase image-registry の role への", [roles_page_address("roles")]), name_messages(world))
}

# 論理名ごとの boundary が、別の論理名の repository を許すと落ちる。
test_violation_image_registry_name_boundary_other_repository if {
	bad := name_boundary_rc("app", name_allow("web"))
	msgs := name_messages(array.concat(without(name_world(valid_name_page), name_boundary_address("app")), [bad]))
	fixture.has(sprintf("[PLAN-AWP-02] p.json: %s（組 image-registry-app の boundary）の Allow が、論理名 app の repository（provider の region とこのアカウント）の外の", [name_boundary_address("app")]), msgs)
	every r in ["arn:aws:ecr:us-east-1:123456789012:repository/tabp-admin/app", "arn:aws:ecr:ap-northeast-1:999999999999:repository/tabp-admin/app", "arn:aws-us-gov:ecr:ap-northeast-1:123456789012:repository/tabp-admin/app"] {
		other := name_boundary_rc("app", [{"Effect": "Allow", "Action": ["ecr:PutImage"], "Resource": r}])
		fixture.has(sprintf("[PLAN-AWP-02] p.json: %s（組 image-registry-app の boundary）の Allow が、論理名 app の repository（provider の region とこのアカウント）の外の %s", [name_boundary_address("app"), r]), name_messages(array.concat(without(name_world(valid_name_page), name_boundary_address("app")), [other])))
	}
}

# --- PLAN-AWP-07 ---

# 宣言の不付与の Action は、apply の role のどの policy の Allow にも、wildcard で当たる形でも置かない。
test_violation_ungranted_action_on_apply_role if {
	cases := [
		{"rc": workload_rc(array.concat(valid_workload, [{"Effect": "Allow", "Action": "sns:DeleteTopic", "Resource": "arn:aws:sns:ap-northeast-1:123456789012:tabp-admin-ops-notification"}])), "address": workload_address, "action": "sns:deletetopic", "member": "sns:deletetopic"},
		{"rc": workload_rc(array.concat(valid_workload, [{"Effect": "Allow", "Action": "kms:Schedule*", "Resource": "arn:aws:kms:ap-northeast-1:123456789012:key/x"}])), "address": workload_address, "action": "kms:schedule*", "member": "kms:schedulekeydeletion"},
		{"rc": policy_2_rc(array.concat(valid_policy_2, [{"Effect": "Allow", "Action": ["s3:DeleteBucket"], "Resource": "arn:aws:s3:::tabp-admin-audit-123456789012-ap-northeast-1-an"}])), "address": policy_2_address, "action": "s3:deletebucket", "member": "s3:deletebucket"},
		{"rc": read_rc(array.concat(valid_read, [{"Effect": "Allow", "Action": "S3:Bypass?overnanceRetention", "Resource": "*"}])), "address": read_address, "action": "s3:bypass?overnanceretention", "member": "s3:bypassgovernanceretention"},
		{"rc": apply_rc(array.concat(valid_apply, [{"Effect": "Allow", "Action": "sns:DeleteTopic", "Resource": "*"}])), "address": apply_address, "action": "sns:deletetopic", "member": "sns:deletetopic"},
	]
	every c in cases {
		rcs := array.concat([rc | some rc in valid_world; rc.address != c.rc.address], [c.rc])
		fixture.has(sprintf("[PLAN-AWP-07] p.json: %s（apply の role）の Allow が %s で %s を許しています", [c.address, c.action, c.member]), messages_for(rcs, decl))
	}
}

test_violation_not_action_allow_on_apply_role if {
	rcs := array.concat(without(valid_world, workload_address), [workload_rc(array.concat(valid_workload, [{"Effect": "Allow", "NotAction": ["sns:DeleteTopic", "kms:*"], "Resource": "*"}]))])
	msgs := messages_for(rcs, decl)
	fixture.has(sprintf("[PLAN-AWP-07] p.json: %s（apply の role）の NotAction の Allow が s3:deletebucket を除いていません", [workload_address]), msgs)
	fixture.has(sprintf("[PLAN-AWP-07] p.json: %s（apply の role）の NotAction の Allow が s3:bypassgovernanceretention を除いていません", [workload_address]), msgs)
	not fixture.has(sprintf("[PLAN-AWP-07] p.json: %s（apply の role）の NotAction の Allow が sns:deletetopic", [workload_address]), msgs)
	not fixture.has(sprintf("[PLAN-AWP-07] p.json: %s（apply の role）の NotAction の Allow が kms:schedulekeydeletion", [workload_address]), msgs)
}

# Deny と plan の role の文は対象にしない。
test_pass_ungranted_action_in_deny_or_plan_role if {
	apply := array.concat(valid_apply, [{"Effect": "Deny", "Action": ["sns:DeleteTopic", "kms:ScheduleKeyDeletion"], "Resource": "*"}])
	rcs := array.concat(without(valid_world, apply_address), [apply_rc(apply)])
	count([m | some m in messages_for(rcs, decl); contains(m, "PLAN-AWP-07")]) == 0
	plan_decl := object.union(decl, {"plan_role": {"policy": "module.x.aws_iam_role_policy.this[\"plan\"]", "managed_policies": []}})
	plan_rc := fixture.doc("aws_iam_role_policy", "module.x.aws_iam_role_policy.this[\"plan\"]", "policy", {"Statement": [{"Effect": "Allow", "Action": "sns:DeleteTopic", "Resource": "*"}]})
	count([m | some m in messages_for(array.concat(valid_world, [plan_rc]), plan_decl); contains(m, "PLAN-AWP-07")]) == 0
}

# --- Object Lock の env の限定（PLAN-AWP-06 が持つ。#719） ---

# 保管の Bucket の名前どおりの Object Lock の書き込みでも、log-archive の外の instance では落ちる。
test_violation_object_lock_outside_log_archive if {
	statement := {"Effect": "Allow", "Action": "s3:PutBucketObjectLockConfiguration", "Resource": "arn:aws:s3:::tabp-admin-audit-123456789012-ap-northeast-1-an"}
	rcs := array.concat(without(valid_world, workload_address), [workload_rc(array.concat(valid_workload, [statement]))])
	every env in [null, "security", "dev", "stg"] {
		fixture.has(sprintf("[PLAN-AWP-06] p.json: %s（apply の role）の Allow が s3:putbucketobjectlockconfiguration を arn:aws:s3:::tabp-admin-audit-123456789012-ap-northeast-1-an に許しています", [workload_address]), messages_for(rcs, decl)) with data.plan.lib.instance_env as env
	}
}

# Action と NotAction を併せ持つ Allow も、NotAction が除かない不付与の Action で落ちる。
test_violation_action_and_not_action_allow_on_apply_role if {
	statement := {"Effect": "Allow", "Action": ["sns:GetTopicAttributes"], "NotAction": ["sns:DeleteTopic"], "Resource": "*"}
	rcs := array.concat(without(valid_world, workload_address), [workload_rc(array.concat(valid_workload, [statement]))])
	msgs := messages_for(rcs, decl)
	fixture.has(sprintf("[PLAN-AWP-07] p.json: %s（apply の role）の NotAction の Allow が s3:deletebucket を除いていません", [workload_address]), msgs)
	not fixture.has(sprintf("[PLAN-AWP-07] p.json: %s（apply の role）の NotAction の Allow が sns:deletetopic", [workload_address]), msgs)
}

ops_ledger_bucket := "arn:aws:s3:::tabp-admin-ops-ledger-123456789012-ap-northeast-1-an"

ops_ledger_statements := [
	{"Effect": "Allow", "Action": "s3:CreateBucket", "Resource": ops_ledger_bucket, "Condition": {"StringEquals": {"s3:x-amz-bucket-namespace": "account-regional"}}},
	{"Effect": "Allow", "Action": ["s3:AllowVendedLogDeliveryForResource", "s3:PutBucketObjectLockConfiguration", "s3:PutBucketPolicy", "s3:PutLifecycleConfiguration"], "Resource": ops_ledger_bucket},
]

ops_ledger_read := {"Effect": "Allow", "Action": ["s3:GetBucketObjectLockConfiguration", "s3:GetBucketPolicy", "s3:ListBucket"], "Resource": ops_ledger_bucket}

test_pass_ops_ledger_bucket_in_log_archive if {
	rcs := array.concat(without(without(valid_world, policy_3_address), read_2_address), [policy_3_rc(array.concat(valid_policy_3, ops_ledger_statements)), read_2_rc(array.concat(valid_read_2, [ops_ledger_read]))])
	added := messages_for(rcs, decl) - messages_for(valid_world, decl) with data.plan.lib.instance_env as "log-archive"
	count(added) == 0
}

test_violation_ops_ledger_bucket_outside_log_archive if {
	rcs := array.concat(without(valid_world, policy_3_address), [policy_3_rc(array.concat(valid_policy_3, ops_ledger_statements))])
	every env in [null, "security", "dev", "stg"] {
		fixture.has(sprintf("[PLAN-AWP-06] p.json: %s（apply の role）の Allow が s3:putbucketobjectlockconfiguration を %s に許しています", [policy_3_address, ops_ledger_bucket]), messages_for(rcs, decl)) with data.plan.lib.instance_env as env
	}
}

test_violation_ops_ledger_bucket_with_other_name if {
	other := "arn:aws:s3:::tabp-admin-ops-ledger-123456789012-ap-northeast-1-an-x"
	rcs := array.concat(without(valid_world, policy_3_address), [policy_3_rc(array.concat(valid_policy_3, [{"Effect": "Allow", "Action": "s3:PutBucketPolicy", "Resource": other}]))])
	fixture.has(sprintf("[PLAN-AWP-06] p.json: %s（apply の role）の Allow が s3:putbucketpolicy を %s に許しています", [policy_3_address, other]), messages_for(rcs, decl)) with data.plan.lib.instance_env as "log-archive"
}
