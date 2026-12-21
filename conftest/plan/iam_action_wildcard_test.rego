package plan.iam_action_wildcard_test

import data.plan.fixture
import data.plan.iam_action_wildcard as p

test_violation_star if {
	fixture.has("[PLAN-IAM-01]", p.deny) with input as fixture.plan([fixture.role_policy([fixture.allow("*")])])
}

test_violation_service_star_in_array_uppercase if {
	fixture.has("[PLAN-IAM-01]", p.deny) with input as fixture.plan([fixture.role_policy([fixture.allow(["s3:GetObject", "IAM:*"])])])
}

test_violation_equivalent_wildcards if {
	every a in ["**", "s3:**", "iam:?*", "s3:*?"] {
		fixture.has("[PLAN-IAM-01]", p.deny) with input as fixture.plan([fixture.role_policy([fixture.allow(a)])])
	}
}

test_violation_user_and_group_policy if {
	user := fixture.doc("aws_iam_user_policy", "module.x.aws_iam_user_policy.this", "policy", {"Statement": [fixture.allow("*")]})
	group := fixture.doc("aws_iam_group_policy", "module.x.aws_iam_group_policy.this", "policy", {"Statement": [fixture.allow("*")]})
	count([m | some m in p.deny; startswith(m, "[PLAN-IAM-01]")]) == 2 with input as fixture.plan([user, group])
}

test_violation_not_action if {
	s := {"Effect": "Allow", "NotAction": "iam:*", "Resource": "*"}
	fixture.has("[PLAN-IAM-02]", p.deny) with input as fixture.plan([fixture.role_policy([s])])
}

test_violation_single_statement_object if {
	rc := fixture.doc("aws_iam_policy", "module.x.aws_iam_policy.this", "policy", {"Statement": fixture.allow("kms:*")})
	fixture.has("[PLAN-IAM-01]", p.deny) with input as fixture.plan([rc])
}

test_violation_trust_and_bucket_policy if {
	trust := fixture.doc("aws_iam_role", "module.x.aws_iam_role.this", "assume_role_policy", {"Statement": [fixture.allow("sts:*")]})
	bucket := fixture.doc("aws_s3_bucket_policy", "module.x.aws_s3_bucket_policy.this", "policy", {"Statement": [fixture.allow("s3:*")]})
	count([m | some m in p.deny; startswith(m, "[PLAN-IAM-01]")]) == 2 with input as fixture.plan([trust, bucket])
}

test_violation_no_documents if {
	rc := {"address": "module.x.aws_s3_bucket.this", "type": "aws_s3_bucket", "change": {"actions": ["create"], "after": {}, "after_unknown": {}}}
	fixture.has("[PLAN-IAM-00]", p.deny) with input as fixture.plan([rc])
}

test_pass_specific_actions if {
	count(p.deny) == 0 with input as fixture.plan([fixture.role_policy([fixture.allow(["s3:GetObject", "s3:PutObject"])])]) with data.policy_plan.resource_wildcard_actions as []
}

test_pass_deny_wildcard_and_partial_wildcard if {
	deny_all := {"Effect": "Deny", "Action": ["iam:*", "*"], "Resource": "*"}
	count(p.deny) == 0 with input as fixture.plan([fixture.role_policy([deny_all, fixture.allow(["s3:Get*", "s3:Put*", "s3:?etObject"])])]) with data.policy_plan.resource_wildcard_actions as []
}

test_violation_resource_wildcard_outside_list if {
	s := {"Effect": "Allow", "Action": ["kms:ListAliases", "kms:DescribeKey"], "Resource": "*"}
	msgs := p.deny with input as fixture.plan([fixture.role_policy([s])]) with data.policy_plan.resource_wildcard_actions as ["kms:ListAliases"]
	fixture.has("[PLAN-IAM-03]", msgs)
	count([m | some m in msgs; startswith(m, "[PLAN-IAM-03]")]) == 1
}

test_violation_resource_wildcard_in_array if {
	s := {"Effect": "Allow", "Action": "s3:GetObject", "Resource": ["arn:aws:s3:::b/*", "*"]}
	fixture.has("[PLAN-IAM-03]", p.deny) with input as fixture.plan([fixture.role_policy([s])]) with data.policy_plan.resource_wildcard_actions as ["kms:CreateKey"]
}

test_violation_resource_wildcard_without_declaration if {
	s := {"Effect": "Allow", "Action": "kms:CreateKey", "Resource": "*"}
	fixture.has("[PLAN-IAM-03]", p.deny) with input as fixture.plan([fixture.role_policy([s])]) with data.policy_plan as object.remove(data.policy_plan, ["resource_wildcard_actions"])
}

# 宣言は大文字小文字を区別しない。Deny と resource-based policy の "*" は見ない。
test_pass_resource_wildcard if {
	allow := {"Effect": "Allow", "Action": "KMS:CreateKey", "Resource": "*", "Condition": {"StringEquals": {"kms:KeySpec": "SYMMETRIC_DEFAULT"}}}
	deny := {"Effect": "Deny", "Action": "kms:PutKeyPolicy", "Resource": "*"}
	key_policy := fixture.doc("aws_kms_key_policy", "module.x.aws_kms_key_policy.this", "policy", {"Statement": [{"Effect": "Allow", "Principal": {"AWS": "arn:aws:iam::123456789012:root"}, "Action": "kms:DescribeKey", "Resource": "*"}]})
	bucket := fixture.doc("aws_s3_bucket_policy", "module.x.aws_s3_bucket_policy.this", "policy", {"Statement": [{"Effect": "Allow", "Action": "s3:GetObject", "Resource": "*"}]})
	count(p.deny) == 0 with input as fixture.plan([fixture.role_policy([allow, deny]), key_policy, bucket]) with data.policy_plan.resource_wildcard_actions as ["kms:createkey"]
}

test_violation_kms_crypto_action if {
	every a in ["kms:Decrypt", "KMS:GenerateDataKey", "kms:ReEncryptFrom", "kms:CreateGrant", "kms:Gen*", "kms:?ecrypt", "kms:Get*"] {
		fixture.has("[PLAN-IAM-04]", p.deny) with input as fixture.plan([fixture.role_policy([fixture.allow(a)])])
	}
}

test_violation_kms_crypto_action_in_managed_policy if {
	rc := fixture.doc("aws_iam_policy", "module.x.aws_iam_policy.this", "policy", {"Statement": [fixture.allow("kms:Encrypt")]})
	fixture.has("[PLAN-IAM-04]", p.deny) with input as fixture.plan([rc])
}

boundary_address := "module.deployment_identity.module.github_oidc.aws_iam_policy.boundary[\"ops-notification\"]"

via_sns := {"Effect": "Allow", "Action": ["kms:Decrypt", "kms:GenerateDataKey"], "Resource": "arn:aws:kms:ap-northeast-1:123456789012:key/*", "Condition": {"StringEquals": {"kms:ViaService": "sns.ap-northeast-1.amazonaws.com"}}}

boundary_decl := {"workload": {"boundaries": {"ops-notification": boundary_address}}}

test_pass_crypto_via_service_in_declared_boundary if {
	upper := object.union(object.remove(via_sns, ["Action"]), {"Action": ["KMS:Decrypt"]})
	rc := fixture.doc("aws_iam_policy", boundary_address, "policy", {"Statement": [via_sns, upper]})
	count(p.deny) == 0 with input as fixture.plan([rc]) with data.policy_plan.resource_wildcard_actions as [] with data.policy_plan.deployment_identity as boundary_decl
}

# サービス基盤の CI の役割ごとの boundary（service_boundary_policies）も、S3 を経た暗号操作の上限だけを外す。
service_boundary_address := "module.deployment_identity.module.github_oidc.aws_iam_policy.service_boundary[\"plan\"]"

via_s3_service := {"Effect": "Allow", "Action": ["kms:Decrypt", "kms:GenerateDataKey"], "Resource": "arn:aws:kms:ap-northeast-1:123456789012:key/*", "Condition": {"StringEquals": {"kms:ViaService": "s3.ap-northeast-1.amazonaws.com"}, "StringLike": {"kms:EncryptionContext:aws:s3:arn": ["arn:aws:s3:::svc-tfstate/*"]}}}

test_pass_crypto_via_s3_in_service_boundary if {
	rc := fixture.doc("aws_iam_policy", service_boundary_address, "policy", {"Statement": [via_s3_service]})
	count(p.deny) == 0 with input as fixture.plan([rc]) with data.policy_plan.resource_wildcard_actions as [] with data.policy_plan.deployment_identity as {"service_boundary_policies": [service_boundary_address]}
}

test_violation_crypto_in_service_boundary_without_via_service if {
	rc := fixture.doc("aws_iam_policy", service_boundary_address, "policy", {"Statement": [object.remove(via_s3_service, ["Condition"])]})
	fixture.has("[PLAN-IAM-04]", p.deny) with input as fixture.plan([rc]) with data.policy_plan.resource_wildcard_actions as [] with data.policy_plan.deployment_identity as {"service_boundary_policies": [service_boundary_address]}
}

# 役割の key を持たない address（読み取りの policy など）を宣言に混ぜても、例外にならない。
test_violation_crypto_in_service_boundary_declared_for_other_policy if {
	other := "module.deployment_identity.module.github_oidc.aws_iam_policy.service_read[0]"
	rc := fixture.doc("aws_iam_policy", other, "policy", {"Statement": [via_s3_service]})
	fixture.has("[PLAN-IAM-04]", p.deny) with input as fixture.plan([rc]) with data.policy_plan.resource_wildcard_actions as [] with data.policy_plan.deployment_identity as {"service_boundary_policies": [other]}
}

# S3 のほかのサービスを経た暗号操作と、暗号化コンテキストを欠く文は外さない。
test_violation_crypto_in_service_boundary_other_shapes if {
	every s in [
		json.patch(via_s3_service, [{"op": "replace", "path": "/Condition/StringEquals/kms:ViaService", "value": "sns.ap-northeast-1.amazonaws.com"}]),
		json.patch(via_s3_service, [{"op": "remove", "path": "/Condition/StringLike"}]),
		json.patch(via_s3_service, [{"op": "replace", "path": "/Condition/StringLike/kms:EncryptionContext:aws:s3:arn", "value": ["*"]}]),
		json.patch(via_s3_service, [{"op": "replace", "path": "/Action", "value": ["kms:Decrypt", "kms:Encrypt"]}]),
		json.patch(via_s3_service, [{"op": "replace", "path": "/Resource", "value": "*"}]),
		json.patch(via_s3_service, [{"op": "replace", "path": "/Resource", "value": ["arn:aws:kms:ap-northeast-1:123456789012:key/*"]}]),
		json.patch(via_s3_service, [{"op": "replace", "path": "/Condition/StringEquals/kms:ViaService", "value": ["s3.ap-northeast-1.amazonaws.com"]}]),
		json.patch(via_s3_service, [{"op": "add", "path": "/Condition/StringEquals/kms:CallerAccount", "value": "123456789012"}]),
		json.patch(via_s3_service, [{"op": "add", "path": "/Condition/Bool", "value": {"aws:SecureTransport": "true"}}]),
		json.patch(via_s3_service, [{"op": "replace", "path": "/Condition/StringLike/kms:EncryptionContext:aws:s3:arn", "value": []}]),
		json.patch(via_s3_service, [{"op": "replace", "path": "/Condition/StringLike/kms:EncryptionContext:aws:s3:arn", "value": ["arn:aws:s3:::svc-tfstate/*", "*"]}]),
	] {
		rc := fixture.doc("aws_iam_policy", service_boundary_address, "policy", {"Statement": [s]})
		fixture.has("[PLAN-IAM-04]", p.deny) with input as fixture.plan([rc]) with data.policy_plan.resource_wildcard_actions as [] with data.policy_plan.deployment_identity as {"service_boundary_policies": [service_boundary_address]}
	}
}

test_violation_crypto_in_undeclared_service_boundary if {
	rc := fixture.doc("aws_iam_policy", service_boundary_address, "policy", {"Statement": [via_s3_service]})
	fixture.has("[PLAN-IAM-04]", p.deny) with input as fixture.plan([rc]) with data.policy_plan.resource_wildcard_actions as [] with data.policy_plan.deployment_identity as {"service_boundary_policies": []}
}

test_violation_crypto_in_boundary_without_via_service if {
	every s in [
		object.remove(via_sns, ["Condition"]),
		object.union(object.remove(via_sns, ["Condition"]), {"Condition": {"StringLike": {"kms:ViaService": "*"}}}),
		object.union(object.remove(via_sns, ["Condition"]), {"Condition": {"StringEquals": {"kms:ViaService": []}}}),
		object.union(object.remove(via_sns, ["Condition"]), {"Condition": {"StringEquals": {"kms:ViaService": "ec2.ap-northeast-1.amazonaws.com"}}}),
		object.union(object.remove(via_sns, ["Condition"]), {"Condition": {"StringEquals": {"kms:ViaService": ["sns.ap-northeast-1.amazonaws.com", "s3.ap-northeast-1.amazonaws.com"]}}}),
		object.union(object.remove(via_sns, ["Condition"]), {"Condition": {"StringEquals": {"kms:ViaService": "sns.ap-northeast-1.amazonaws.com.evil"}}}),
		object.union(object.remove(via_sns, ["Action"]), {"Action": ["kms:Decrypt", "kms:GenerateDataKey", "kms:CreateGrant"]}),
		object.union(object.remove(via_sns, ["Action"]), {"Action": ["kms:Encrypt"]}),
		object.union(object.remove(via_sns, ["Action"]), {"Action": ["kms:GenerateDataKey*"]}),
		object.union(object.remove(via_sns, ["Resource"]), {"Resource": "*"}),
		object.union(object.remove(via_sns, ["Resource"]), {"Resource": ["arn:aws:kms:ap-northeast-1:123456789012:key/*", "arn:aws:s3:::b"]}),
		object.union(object.remove(via_sns, ["Resource"]), {"Resource": "arn:aws:kms:ap-northeast-1:*:key/*"}),
		object.union(object.remove(via_sns, ["Resource"]), {"Resource": "arn:aws:kms:*:123456789012:key/*"}),
		object.union(object.remove(via_sns, ["Resource"]), {"Resource": "arn:aws:kms:ap-northeast-1:123456789012:alias/x"}),
		object.union(object.remove(via_sns, ["Resource"]), {"Resource": "xarn:aws:kms:ap-northeast-1:123456789012:key/*"}),
		object.remove(via_sns, ["Resource"]),
		object.union(object.remove(via_sns, ["Condition"]), {"Condition": {"StringEquals": {"kms:ViaService": "x.sns.ap-northeast-1.amazonaws.com"}}}),
		object.union(object.remove(via_sns, ["Condition"]), {"Condition": {"StringEquals": {"kms:ViaService": "sns..amazonaws.com"}}}),
	] {
		rc := fixture.doc("aws_iam_policy", boundary_address, "policy", {"Statement": [s]})
		fixture.has("[PLAN-IAM-04]", p.deny) with input as fixture.plan([rc]) with data.policy_plan.resource_wildcard_actions as [] with data.policy_plan.deployment_identity as boundary_decl
	}
}

via_logs := {
	"Effect": "Allow",
	"Action": ["kms:Decrypt", "kms:DescribeKey", "kms:Encrypt", "kms:GenerateDataKey", "kms:GenerateDataKeyPair", "kms:GenerateDataKeyPairWithoutPlaintext", "kms:GenerateDataKeyWithoutPlaintext", "kms:ReEncryptFrom", "kms:ReEncryptTo"],
	"Resource": "arn:aws:kms:ap-northeast-1:123456789012:key/*",
	"Condition": {"StringEquals": {"kms:ViaService": "logs.ap-northeast-1.amazonaws.com"}},
}

test_pass_crypto_via_logs_in_declared_boundary if {
	rc := fixture.doc("aws_iam_policy", boundary_address, "policy", {"Statement": [via_logs]})
	count(p.deny) == 0 with input as fixture.plan([rc]) with data.policy_plan.resource_wildcard_actions as [] with data.policy_plan.deployment_identity as boundary_decl
}

test_violation_crypto_via_logs_outside_its_actions if {
	every s in [
		object.union(object.remove(via_logs, ["Action"]), {"Action": array.concat(via_logs.Action, ["kms:CreateGrant"])}),
		object.union(object.remove(via_logs, ["Action"]), {"Action": ["kms:GenerateDataKey*"]}),
		object.union(object.remove(via_logs, ["Action"]), {"Action": ["kms:Sign"]}),
		object.union(object.remove(via_logs, ["Condition"]), {"Condition": {"StringEquals": {"kms:ViaService": ["logs.ap-northeast-1.amazonaws.com", "sns.ap-northeast-1.amazonaws.com"]}}}),
		object.union(object.remove(via_logs, ["Condition"]), {"Condition": {"StringEquals": {"kms:ViaService": "logs.ap-northeast-1.amazonaws.com.evil"}}}),
		object.union(object.remove(via_logs, ["Resource"]), {"Resource": "*"}),
	] {
		rc := fixture.doc("aws_iam_policy", boundary_address, "policy", {"Statement": [s]})
		fixture.has("[PLAN-IAM-04]", p.deny) with input as fixture.plan([rc]) with data.policy_plan.resource_wildcard_actions as [] with data.policy_plan.deployment_identity as boundary_decl
	}
}

via_s3 := {
	"Effect": "Allow",
	"Action": ["kms:Decrypt", "kms:Encrypt", "kms:GenerateDataKey"],
	"Resource": ["arn:aws:kms:ap-northeast-1:123456789012:key/*", "arn:aws:kms:us-east-1:123456789012:key/*"],
	"Condition": {"StringEquals": {"kms:ViaService": ["s3.ap-northeast-1.amazonaws.com", "s3.us-east-1.amazonaws.com"]}},
}

test_pass_crypto_via_s3_in_declared_boundary if {
	rc := fixture.doc("aws_iam_policy", boundary_address, "policy", {"Statement": [via_s3]})
	count(p.deny) == 0 with input as fixture.plan([rc]) with data.policy_plan.resource_wildcard_actions as [] with data.policy_plan.deployment_identity as boundary_decl
}

test_violation_crypto_via_s3_outside_its_actions if {
	every s in [
		object.union(object.remove(via_s3, ["Action"]), {"Action": array.concat(via_s3.Action, ["kms:ReEncryptFrom"])}),
		object.union(object.remove(via_s3, ["Action"]), {"Action": ["kms:GenerateDataKey*"]}),
		object.union(object.remove(via_s3, ["Condition"]), {"Condition": {"StringEquals": {"kms:ViaService": ["s3.ap-northeast-1.amazonaws.com", "sns.ap-northeast-1.amazonaws.com"]}}}),
		object.union(object.remove(via_s3, ["Condition"]), {"Condition": {"StringEquals": {"kms:ViaService": "s3-control.ap-northeast-1.amazonaws.com"}}}),
		object.union(object.remove(via_s3, ["Resource"]), {"Resource": "arn:aws:s3:::b"}),
	] {
		rc := fixture.doc("aws_iam_policy", boundary_address, "policy", {"Statement": [s]})
		fixture.has("[PLAN-IAM-04]", p.deny) with input as fixture.plan([rc]) with data.policy_plan.resource_wildcard_actions as [] with data.policy_plan.deployment_identity as boundary_decl
	}
}

test_violation_crypto_via_service_outside_declared_boundary if {
	every rc in [
		fixture.doc("aws_iam_policy", "module.x.aws_iam_policy.other", "policy", {"Statement": [via_sns]}),
		fixture.doc("aws_iam_role_policy", boundary_address, "policy", {"Statement": [via_sns]}),
	] {
		fixture.has("[PLAN-IAM-04]", p.deny) with input as fixture.plan([rc]) with data.policy_plan.resource_wildcard_actions as [] with data.policy_plan.deployment_identity as boundary_decl
	}
}

# 鍵の管理の Action、Deny の暗号操作、Key Policy の暗号操作は見ない。
test_pass_kms_without_crypto_in_identity_policy if {
	manage := fixture.allow(["kms:DescribeKey", "kms:PutKeyPolicy", "kms:GetKeyPolicy", "kms:List*"])
	deny := {"Effect": "Deny", "Action": "kms:Decrypt", "Resource": "*"}
	key_policy := fixture.doc("aws_kms_key_policy", "module.x.aws_kms_key_policy.this", "policy", {"Statement": [{"Effect": "Allow", "Principal": {"AWS": "arn:aws:iam::123456789012:role/r"}, "Action": "kms:Decrypt", "Resource": "*"}]})
	count(p.deny) == 0 with input as fixture.plan([fixture.role_policy([manage, deny]), key_policy]) with data.policy_plan.resource_wildcard_actions as []
}

test_violation_user_and_group_policy_resource_wildcard_and_crypto if {
	s := {"Effect": "Allow", "Action": ["kms:Decrypt", "s3:GetObject"], "Resource": "*"}
	user := fixture.doc("aws_iam_user_policy", "module.x.aws_iam_user_policy.this", "policy", {"Statement": [s]})
	group := fixture.doc("aws_iam_group_policy", "module.x.aws_iam_group_policy.this", "policy", {"Statement": [s]})
	msgs := p.deny with input as fixture.plan([user, group]) with data.policy_plan.resource_wildcard_actions as []
	count([m | some m in msgs; startswith(m, "[PLAN-IAM-03]")]) == 4
	count([m | some m in msgs; startswith(m, "[PLAN-IAM-04]")]) == 2
}

test_violation_not_resource if {
	s := {"Effect": "Allow", "Action": "kms:DescribeKey", "NotResource": "arn:aws:kms:ap-northeast-1:123456789012:key/x"}
	fixture.has("[PLAN-IAM-05]", p.deny) with input as fixture.plan([fixture.role_policy([s])]) with data.policy_plan.resource_wildcard_actions as []
}

test_pass_deny_not_resource if {
	s := {"Effect": "Deny", "Action": "s3:DeleteObject", "NotResource": "arn:aws:s3:::b/keep/*"}
	count(p.deny) == 0 with input as fixture.plan([fixture.role_policy([s, fixture.allow("s3:GetObject")])]) with data.policy_plan.resource_wildcard_actions as []
}

test_violation_unused_resource_wildcard_declaration if {
	s := {"Effect": "Allow", "Action": "kms:CreateKey", "Resource": "*"}
	msgs := p.deny with input as fixture.plan([fixture.role_policy([s])]) with data.policy_plan.resource_wildcard_actions as ["kms:CreateKey", "kms:ListAliases"]
	fixture.has("[PLAN-IAM-06] data.policy_plan.resource_wildcard_actions の kms:listaliases ", msgs)
	not fixture.has("[PLAN-IAM-06] data.policy_plan.resource_wildcard_actions の kms:createkey ", msgs)
}

test_violation_star_service_wildcard if {
	fixture.has("[PLAN-IAM-01]", p.deny) with input as fixture.plan([fixture.role_policy([fixture.allow("*:*")])])
}

test_pass_deny_not_action if {
	s := {"Effect": "Deny", "NotAction": "s3:GetObject", "Resource": "*"}
	count(p.deny) == 0 with input as fixture.plan([fixture.role_policy([s])]) with data.policy_plan.resource_wildcard_actions as []
}

test_pass_delete_only_change if {
	gone := {"address": "module.x.aws_iam_role_policy.old", "type": "aws_iam_role_policy", "change": {"actions": ["delete"], "after": null, "before": {"policy": json.marshal({"Statement": [fixture.allow("*")]})}, "after_unknown": {}}}
	count(p.deny) == 0 with input as fixture.plan([fixture.role_policy([fixture.allow("s3:GetObject")]), gone]) with data.policy_plan.resource_wildcard_actions as []
}

member_boundary_decl := {
	"deployment_identity": {
		"module": "module.deployment_identity.",
		"apply_role": {"bootstrap": {"modules": ["module.state_backend.", "module.deployment_identity."]}},
		"workload": {"boundaries": {"ops-notification": boundary_address}},
	},
	"state_backend": {
		"module": "module.state_backend.",
		"instances": {"sb": [{"name": "m", "env": "log-archive", "state_backend": "module.state_backend_m.", "deployment_identity": "module.deployment_identity_m.", "deployment_identity_root": "di"}]},
	},
}

member_boundary(address) := fixture.doc("aws_iam_policy", address, "policy", {"Statement": [via_sns]})

member_files(rcs) := [
	{"path": "sb.json", "contents": {"plan_format_version": "1.2", "resource_changes": []}},
	{"path": "di.json", "contents": {"plan_format_version": "1.2", "resource_changes": rcs}},
]

test_pass_crypto_via_service_in_member_instance_boundary if {
	rc := member_boundary("module.deployment_identity_m.module.github_oidc.aws_iam_policy.boundary[\"ops-notification\"]")
	count(p.deny) == 0 with input as member_files([rc]) with data.policy_plan as object.union(data.policy_plan, member_boundary_decl) with data.policy_plan.resource_wildcard_actions as []
}

test_violation_crypto_via_service_in_undeclared_instance_boundary if {
	rc := member_boundary("module.deployment_identity_x.module.github_oidc.aws_iam_policy.boundary[\"ops-notification\"]")
	fixture.has("[PLAN-IAM-04] di.json: module.deployment_identity_x.module.github_oidc.aws_iam_policy.boundary[\"ops-notification\"] の policy が KMS の暗号操作", p.deny) with input as member_files([rc]) with data.policy_plan as object.union(data.policy_plan, member_boundary_decl) with data.policy_plan.resource_wildcard_actions as []
}

test_violation_crypto_via_service_in_member_boundary_without_its_roots if {
	rc := member_boundary("module.deployment_identity_m.module.github_oidc.aws_iam_policy.boundary[\"ops-notification\"]")
	fixture.has("[PLAN-IAM-04] p.json: module.deployment_identity_m.module.github_oidc.aws_iam_policy.boundary[\"ops-notification\"] の policy が KMS の暗号操作", p.deny) with input as fixture.plan([rc]) with data.policy_plan as object.union(data.policy_plan, member_boundary_decl) with data.policy_plan.resource_wildcard_actions as []
}

test_violation_vpc_endpoint_policy if {
	endpoint := fixture.doc("aws_vpc_endpoint", "module.x.aws_vpc_endpoint.this", "policy", {"Statement": [{"Effect": "Allow", "Principal": "*", "Action": "ecr:*", "Resource": "*"}]})
	fixture.has("[PLAN-IAM-01]", p.deny) with input as fixture.plan([endpoint])
}

reader_address := "module.security_tooling.module.audit_reader[0].aws_iam_role_policy.this"

reader_decl := [{"address": reader_address, "sid": "DecryptArchiveViaS3"}]

key_reader := {
	"Sid": "DecryptArchiveViaS3",
	"Effect": "Allow",
	"Action": "kms:Decrypt",
	"Resource": "arn:aws:kms:ap-northeast-1:222222222222:key/1234abcd-12ab-34cd-56ef-1234567890ab",
	"Condition": {
		"StringEquals": {"kms:ViaService": "s3.ap-northeast-1.amazonaws.com"},
		"StringLike": {"kms:EncryptionContext:aws:s3:arn": "arn:aws:s3:::b-222222222222-ap-northeast-1-an/AWSLogs/*"},
	},
}

test_pass_declared_cross_account_key_reader if {
	rc := fixture.doc("aws_iam_role_policy", reader_address, "policy", {"Statement": [key_reader]})
	count(p.deny) == 0 with input as fixture.plan([rc]) with data.policy_plan.resource_wildcard_actions as [] with data.policy_plan.cross_account_key_readers as reader_decl
}

test_violation_cross_account_key_reader_outside_its_shape if {
	every s in [
		object.union(key_reader, {"Sid": "Other"}),
		object.union(key_reader, {"Action": ["kms:Decrypt", "kms:GenerateDataKey"]}),
		object.union(key_reader, {"Action": "kms:Encrypt"}),
		object.union(key_reader, {"Action": "kms:*"}),
		object.union(key_reader, {"Resource": "arn:aws:kms:ap-northeast-1:222222222222:key/*"}),
		object.union(key_reader, {"Resource": "*"}),
		object.union(key_reader, {"Resource": [key_reader.Resource]}),
		object.union(key_reader, {"Resource": "arn:aws:kms:ap-northeast-1:222222222222:alias/x"}),
		object.remove(key_reader, ["Condition"]),
		object.union(object.remove(key_reader, ["Condition"]), {"Condition": {"StringEquals": {"kms:ViaService": "s3.ap-northeast-1.amazonaws.com"}}}),
		object.union(object.remove(key_reader, ["Condition"]), {"Condition": {"StringLike": key_reader.Condition.StringLike}}),
		object.union(key_reader, {"Condition": object.union(key_reader.Condition, {"StringEquals": {"kms:ViaService": "sns.ap-northeast-1.amazonaws.com"}})}),
		object.union(key_reader, {"Condition": object.union(key_reader.Condition, {"StringEquals": {"kms:ViaService": ["s3.ap-northeast-1.amazonaws.com"]}})}),
		object.union(key_reader, {"Condition": object.union(key_reader.Condition, {"StringEquals": {"kms:ViaService": "s3.ap-northeast-1.amazonaws.com", "kms:CallerAccount": "111111111111"}})}),
		object.union(key_reader, {"Condition": object.union(key_reader.Condition, {"StringLike": {"kms:EncryptionContext:aws:s3:arn": "*"}})}),
		object.union(key_reader, {"Condition": object.union(key_reader.Condition, {"StringLike": {"kms:EncryptionContext:aws:s3:arn": "arn:aws:s3:::b/*"}})}),
		object.union(key_reader, {"Condition": object.union(key_reader.Condition, {"StringLike": {"kms:EncryptionContext:aws:s3:arn": "arn:aws:s3:::b/*/AWSLogs/*"}})}),
		object.union(key_reader, {"Condition": object.union(key_reader.Condition, {"StringNotEquals": {"aws:PrincipalAccount": "111111111111"}})}),
		object.union(key_reader, {"NotResource": "x"}),
	] {
		rc := fixture.doc("aws_iam_role_policy", reader_address, "policy", {"Statement": [s]})
		fixture.has("[PLAN-IAM-04]", p.deny) with input as fixture.plan([rc]) with data.policy_plan.resource_wildcard_actions as [] with data.policy_plan.cross_account_key_readers as reader_decl
	}
}

test_violation_cross_account_key_reader_outside_declaration if {
	every rc in [
		fixture.doc("aws_iam_role_policy", "module.x.aws_iam_role_policy.this", "policy", {"Statement": [key_reader]}),
		fixture.doc("aws_iam_policy", reader_address, "policy", {"Statement": [key_reader]}),
	] {
		fixture.has("[PLAN-IAM-04]", p.deny) with input as fixture.plan([rc]) with data.policy_plan.resource_wildcard_actions as [] with data.policy_plan.cross_account_key_readers as reader_decl
	}
	rc := fixture.doc("aws_iam_role_policy", reader_address, "policy", {"Statement": [key_reader]})
	fixture.has("[PLAN-IAM-04]", p.deny) with input as fixture.plan([rc]) with data.policy_plan.resource_wildcard_actions as [] with data.policy_plan.cross_account_key_readers as []
}

test_violation_malformed_cross_account_key_readers if {
	every d in [
		[{"address": reader_address}],
		[{"address": reader_address, "sid": ""}],
		[{"address": "", "sid": "DecryptArchiveViaS3"}],
		[{"address": reader_address, "sid": "DecryptArchiveViaS3", "x": 1}],
		["x"],
	] {
		fixture.has("[PLAN-IAM-04] data.policy_plan.cross_account_key_readers[0]", p.deny) with input as fixture.plan([fixture.role_policy([fixture.allow("s3:GetObject")])]) with data.policy_plan.resource_wildcard_actions as [] with data.policy_plan.cross_account_key_readers as d
	}
}

test_violation_cross_account_key_readers_not_array_or_duplicated if {
	every pr in [
		[{"address": reader_address, "sid": "DecryptArchiveViaS3"}, "[PLAN-IAM-04] data.policy_plan.cross_account_key_readers が配列ではありません"],
		[[reader_decl[0], reader_decl[0]], "[PLAN-IAM-04] data.policy_plan.cross_account_key_readers に同じ組が重なっています"],
	] {
		fixture.has(pr[1], p.deny) with input as fixture.plan([fixture.role_policy([fixture.allow("s3:GetObject")])]) with data.policy_plan.resource_wildcard_actions as [] with data.policy_plan.cross_account_key_readers as pr[0]
	}

	# 配列でない宣言では、宣言と同じ文も外さない。
	rc := fixture.doc("aws_iam_role_policy", reader_address, "policy", {"Statement": [key_reader]})
	msgs := p.deny with input as fixture.plan([rc]) with data.policy_plan.resource_wildcard_actions as [] with data.policy_plan.cross_account_key_readers as reader_decl[0]
	count([m | some m in msgs; contains(m, "KMS の暗号操作 kms:decrypt")]) == 1
}

test_violation_malformed_element_does_not_exempt if {
	rc := fixture.doc("aws_iam_role_policy", reader_address, "policy", {"Statement": [key_reader]})
	msgs := p.deny with input as fixture.plan([rc]) with data.policy_plan.resource_wildcard_actions as [] with data.policy_plan.cross_account_key_readers as [{"address": reader_address, "sid": "DecryptArchiveViaS3", "x": 1}]
	fixture.has("[PLAN-IAM-04] data.policy_plan.cross_account_key_readers[0]", msgs)
	count([m | some m in msgs; contains(m, "KMS の暗号操作 kms:decrypt")]) == 1
}

test_violation_crypto_in_service_boundary_with_other_index if {
	other := "module.deployment_identity.module.github_oidc.aws_iam_policy.service_boundary[\"read\"]"
	rc := fixture.doc("aws_iam_policy", other, "policy", {"Statement": [via_s3_service]})
	fixture.has("[PLAN-IAM-04]", p.deny) with input as fixture.plan([rc]) with data.policy_plan.resource_wildcard_actions as [] with data.policy_plan.deployment_identity as {"service_boundary_policies": [other]}
}

test_violation_crypto_in_service_boundary_outside_github_oidc if {
	other := "module.state_backend.aws_iam_policy.service_boundary[\"plan\"]"
	rc := fixture.doc("aws_iam_policy", other, "policy", {"Statement": [via_s3_service]})
	fixture.has("[PLAN-IAM-04]", p.deny) with input as fixture.plan([rc]) with data.policy_plan.resource_wildcard_actions as [] with data.policy_plan.deployment_identity as {"service_boundary_policies": [other]}
}

resource_boundary_address := "module.deployment_identity.module.github_oidc.aws_iam_policy.service_boundary[\"resource\"]"

test_violation_s3_crypto_in_resource_boundary if {
	rc := fixture.doc("aws_iam_policy", resource_boundary_address, "policy", {"Statement": [via_s3_service]})
	fixture.has("[PLAN-IAM-04]", p.deny) with input as fixture.plan([rc]) with data.policy_plan.resource_wildcard_actions as [] with data.policy_plan.deployment_identity as {"service_boundary_policies": [resource_boundary_address]}
}

via_ecr_grant := {"Effect": "Allow", "Action": "kms:CreateGrant", "Resource": "arn:aws:kms:ap-northeast-1:123456789012:key/*", "Condition": {"StringEquals": {"kms:ViaService": "ecr.ap-northeast-1.amazonaws.com", "aws:ResourceTag/tabp:registry-owner": "acmesvc"}, "Bool": {"kms:GrantIsForAWSResource": "true"}}}

test_pass_ecr_grant_in_resource_boundary if {
	rc := fixture.doc("aws_iam_policy", resource_boundary_address, "policy", {"Statement": [via_ecr_grant]})
	count(p.deny) == 0 with input as fixture.plan([rc]) with data.policy_plan.resource_wildcard_actions as [] with data.policy_plan.deployment_identity as {"service_boundary_policies": [resource_boundary_address]}
}

# 宣言に resource の boundary が無ければ、形の正しい文でも外さない。
test_violation_ecr_grant_without_declaration if {
	other_module := "module.state_backend.module.github_oidc.aws_iam_policy.service_boundary[\"resource\"]"
	every c in [
		[resource_boundary_address, []],
		[resource_boundary_address, [service_boundary_address]],
		[other_module, [other_module]],
	] {
		rc := fixture.doc("aws_iam_policy", c[0], "policy", {"Statement": [via_ecr_grant]})
		msgs := p.deny with input as fixture.plan([rc]) with data.policy_plan.resource_wildcard_actions as [] with data.policy_plan.deployment_identity as {"service_boundary_policies": c[1]}
		count([m | some m in msgs; startswith(m, "[PLAN-IAM-04]"); contains(m, c[0])]) > 0
	}
}

test_violation_ecr_grant_outside_resource_boundary_or_other_shapes if {
	every c in [
		[service_boundary_address, via_ecr_grant],
		[resource_boundary_address, object.remove(via_ecr_grant, ["Condition"])],
		[resource_boundary_address, json.patch(via_ecr_grant, [{"op": "remove", "path": "/Condition/Bool"}])],
		[resource_boundary_address, json.patch(via_ecr_grant, [{"op": "replace", "path": "/Condition/StringEquals/kms:ViaService", "value": "s3.ap-northeast-1.amazonaws.com"}])],
		[resource_boundary_address, json.patch(via_ecr_grant, [{"op": "replace", "path": "/Action", "value": ["kms:CreateGrant", "kms:Decrypt"]}])],
		[resource_boundary_address, json.patch(via_ecr_grant, [{"op": "replace", "path": "/Resource", "value": "*"}])],
		# 所有の tag の対が無いか、別の key か空の値。
		[resource_boundary_address, json.patch(via_ecr_grant, [{"op": "remove", "path": "/Condition/StringEquals/aws:ResourceTag~1tabp:registry-owner"}])],
		[resource_boundary_address, json.patch(via_ecr_grant, [{"op": "remove", "path": "/Condition/StringEquals/aws:ResourceTag~1tabp:registry-owner"}, {"op": "add", "path": "/Condition/StringEquals/aws:ResourceTag~1tabp:usecase", "value": "acmesvc"}])],
		[resource_boundary_address, json.patch(via_ecr_grant, [{"op": "replace", "path": "/Condition/StringEquals/aws:ResourceTag~1tabp:registry-owner", "value": ""}])],
		# ECR の endpoint の region が鍵の region と違う。
		[resource_boundary_address, json.patch(via_ecr_grant, [{"op": "replace", "path": "/Condition/StringEquals/kms:ViaService", "value": "ecr.us-east-1.amazonaws.com"}])],
		# 3つ目の条件の key がある。
		[resource_boundary_address, json.patch(via_ecr_grant, [{"op": "add", "path": "/Condition/StringEquals/kms:CallerAccount", "value": "123456789012"}])],
	] {
		rc := fixture.doc("aws_iam_policy", c[0], "policy", {"Statement": [c[1]]})
		fixture.has("[PLAN-IAM-04]", p.deny) with input as fixture.plan([rc]) with data.policy_plan.resource_wildcard_actions as [] with data.policy_plan.deployment_identity as {"service_boundary_policies": [service_boundary_address, resource_boundary_address]}
	}
}

ops_apply_address := "module.deployment_identity.module.github_oidc.aws_iam_role_policy.this[\"ops_apply\"]"

ops_plan_address := "module.deployment_identity.module.github_oidc.aws_iam_role_policy.this[\"ops_plan\"]"

ops_users := [
	{"address": ops_plan_address, "sid": "UseLedgerKey", "actions": ["kms:generatedatakey"], "context": "*/manifest.json"},
	{"address": ops_apply_address, "sid": "UseLedgerKey", "actions": ["kms:decrypt", "kms:generatedatakey"], "context": "*"},
	{"address": ops_verify_address, "sid": "DecryptLedger", "actions": ["kms:decrypt"], "context": "*"},
]

ops_verify_address := "module.deployment_identity.module.github_oidc.aws_iam_role_policy.this[\"ops_verify\"]"

ops_decl := {"ops_roles": {"ledger_env": "log-archive"}}

ops_bucket := "arn:aws:s3:::tabp-log-archive-ops-ledger-222222222222-ap-northeast-1-an"

ops_key_user := {
	"Sid": "UseLedgerKey",
	"Effect": "Allow",
	"Action": ["kms:Decrypt", "kms:GenerateDataKey"],
	"Resource": "arn:aws:kms:ap-northeast-1:222222222222:key/1234abcd-12ab-34cd-56ef-1234567890ab",
	"Condition": {
		"StringEquals": {"kms:ViaService": "s3.ap-northeast-1.amazonaws.com"},
		"StringLike": {"kms:EncryptionContext:aws:s3:arn": concat("", [ops_bucket, "/dev/*"])},
	},
}

ops_manifest_key_user := object.union(ops_key_user, {
	"Action": "kms:GenerateDataKey",
	"Condition": object.union(ops_key_user.Condition, {"StringLike": {"kms:EncryptionContext:aws:s3:arn": concat("", [ops_bucket, "/dev/*/manifest.json"])}}),
})

ops_doc(address, role, statements) := json.patch(fixture.doc("aws_iam_role_policy", address, "policy", {"Statement": statements}), [{"op": "add", "path": "/change/after/role", "value": role}])

ops_apply_doc(statements) := ops_doc(ops_apply_address, "tabp-dev-ci-ops-apply", statements)

ops_context(s, arn) := object.union(s, {"Condition": object.union(s.Condition, {"StringLike": {"kms:EncryptionContext:aws:s3:arn": arn}})})

ops_violation(rc) if {
	fixture.has("[PLAN-IAM-04]", p.deny) with input as fixture.plan([rc]) with data.policy_plan.resource_wildcard_actions as [] with data.policy_plan.ops_ledger_key_users as ops_users
}

test_pass_declared_ops_ledger_key_user if {
	apply := ops_apply_doc([ops_key_user])
	plan := ops_doc(ops_plan_address, "tabp-dev-ci-ops-plan", [ops_manifest_key_user])
	verify := ops_doc(ops_verify_address, "tabp-dev-ci-ops-verify", [object.union(ops_key_user, {"Sid": "DecryptLedger", "Action": "kms:Decrypt"})])
	count(p.deny) == 0 with input as fixture.plan([apply, plan, verify]) with data.policy_plan.resource_wildcard_actions as [] with data.policy_plan.ops_ledger_key_users as ops_users
}

test_pass_ops_ledger_key_user_in_other_region_and_partition if {
	s := {
		"Sid": "UseLedgerKey",
		"Effect": "Allow",
		"Action": ["kms:Decrypt", "kms:GenerateDataKey"],
		"Resource": "arn:aws-us-gov:kms:us-gov-west-1:222222222222:key/1234abcd-12ab-34cd-56ef-1234567890ab",
		"Condition": {
			"StringEquals": {"kms:ViaService": "s3.us-gov-west-1.amazonaws.com"},
			"StringLike": {"kms:EncryptionContext:aws:s3:arn": "arn:aws-us-gov:s3:::abc-log-archive-ops-ledger-222222222222-us-gov-west-1-an/dev-x/*"},
		},
	}
	count(p.deny) == 0 with input as fixture.plan([ops_doc(ops_apply_address, "abc-dev-x-ci-ops-apply", [s])]) with data.policy_plan.resource_wildcard_actions as [] with data.policy_plan.ops_ledger_key_users as ops_users
}

test_violation_ops_ledger_key_user_outside_its_shape if {
	every s in [
		object.union(ops_key_user, {"Sid": "Other"}),
		object.union(ops_key_user, {"Action": ["kms:Decrypt", "kms:GenerateDataKey", "kms:Encrypt"]}),
		object.union(ops_key_user, {"Action": "kms:Decrypt"}),
		object.union(ops_key_user, {"Action": "kms:*"}),
		object.union(ops_key_user, {"Resource": "arn:aws:kms:ap-northeast-1:222222222222:key/*"}),
		object.union(ops_key_user, {"Resource": "*"}),
		object.union(ops_key_user, {"Resource": [ops_key_user.Resource]}),
		object.union(ops_key_user, {"Resource": "arn:aws:kms:ap-northeast-1:222222222222:alias/tabp-log-archive-ops-ledger"}),
		object.remove(ops_key_user, ["Condition"]),
		object.union(object.remove(ops_key_user, ["Condition"]), {"Condition": {"StringLike": ops_key_user.Condition.StringLike}}),
		object.union(ops_key_user, {"Condition": object.union(ops_key_user.Condition, {"StringEquals": {"kms:ViaService": "sns.ap-northeast-1.amazonaws.com"}})}),
		object.union(ops_key_user, {"Condition": object.union(ops_key_user.Condition, {"StringNotEquals": {"aws:PrincipalAccount": "111111111111"}})}),
		ops_context(ops_key_user, "*"),
		ops_context(ops_key_user, concat("", [ops_bucket, "/*"])),
		ops_context(ops_key_user, "arn:aws:s3:::tabp-log-archive-audit-222222222222-ap-northeast-1-an/dev/*"),
		ops_context(ops_key_user, concat("", [ops_bucket, "/*/manifest.json"])),
		ops_context(ops_key_user, concat("", [ops_bucket, "/dev/*/manifest.json"])),
		ops_context(ops_key_user, concat("", [ops_bucket, "/stg/*"])),
		ops_context(ops_key_user, concat("", [ops_bucket, "/dev-x/*"])),
		ops_context(ops_key_user, "arn:aws:s3:::other-log-archive-ops-ledger-222222222222-ap-northeast-1-an/dev/*"),
		ops_context(ops_key_user, "arn:aws:s3:::tabp-log-archive-ops-ledger-333333333333-ap-northeast-1-an/dev/*"),
		ops_context(ops_key_user, "arn:aws:s3:::tabp-log-archive-ops-ledger-222222222222-us-east-1-an/dev/*"),
		ops_context(ops_key_user, "arn:aws-us-gov:s3:::tabp-log-archive-ops-ledger-222222222222-ap-northeast-1-an/dev/*"),
		object.union(ops_key_user, {"Condition": object.union(ops_key_user.Condition, {"StringEquals": {"kms:ViaService": "s3.us-east-1.amazonaws.com"}})}),
		object.union(ops_key_user, {"Resource": "arn:aws:kms:us-east-1:222222222222:key/1234abcd-12ab-34cd-56ef-1234567890ab"}),
		object.union(ops_key_user, {"Condition": object.union(ops_key_user.Condition, {"StringEquals": {"kms:ViaService": ["s3.ap-northeast-1.amazonaws.com"]}})}),
	] {
		ops_violation(ops_apply_doc([s]))
	}
}

test_violation_ops_ledger_key_user_without_role_or_ledger_env if {
	every rc in [
		fixture.doc("aws_iam_role_policy", ops_apply_address, "policy", {"Statement": [ops_key_user]}),
		ops_doc(ops_apply_address, "tabp-dev-ci-apply", [ops_key_user]),
		ops_doc(ops_apply_address, "tabp-stg-ci-ops-apply", [ops_key_user]),
	] {
		ops_violation(rc)
	}

	every r in [{"ledger_env": null}, {"ledger_env": "security"}, {"ledger_env": 1}] {
		d := json.patch(data.policy_plan.deployment_identity, [{"op": "replace", "path": "/ops_roles", "value": r}])
		fixture.has("[PLAN-IAM-04]", p.deny) with input as fixture.plan([ops_apply_doc([ops_key_user])]) with data.policy_plan.resource_wildcard_actions as [] with data.policy_plan.ops_ledger_key_users as ops_users with data.policy_plan.deployment_identity as d
	}
}

test_violation_ops_ledger_key_user_outside_declaration if {
	every rc in [
		ops_doc("module.deployment_identity.module.github_oidc.aws_iam_role_policy.this[\"ops_verify\"]", "tabp-dev-ci-ops-verify", [ops_key_user]),
		json.patch(fixture.doc("aws_iam_policy", ops_apply_address, "policy", {"Statement": [ops_key_user]}), [{"op": "add", "path": "/change/after/role", "value": "tabp-dev-ci-ops-apply"}]),
	] {
		ops_violation(rc)
	}

	ops_violation(ops_doc(ops_plan_address, "tabp-dev-ci-ops-plan", [ops_context(ops_manifest_key_user, concat("", [ops_bucket, "/dev/*"]))]))

	ops_violation(ops_doc(ops_plan_address, "tabp-dev-ci-ops-plan", [ops_key_user]))
}

test_violation_malformed_ops_ledger_key_users if {
	every d in [
		[{"address": ops_apply_address, "sid": "UseLedgerKey", "context": "*"}],
		[{"address": ops_apply_address, "sid": "", "actions": ["kms:decrypt"], "context": "*"}],
		[{"address": ops_apply_address, "sid": "UseLedgerKey", "actions": [], "context": "*"}],
		[{"address": ops_apply_address, "sid": "UseLedgerKey", "actions": ["kms:Decrypt"], "context": "*"}],
		[{"address": ops_apply_address, "sid": "UseLedgerKey", "actions": ["s3:getobject"], "context": "*"}],
		[{"address": ops_apply_address, "sid": "UseLedgerKey", "actions": ["kms:decrypt", "kms:decrypt"], "context": "*"}],
		[{"address": ops_apply_address, "sid": "UseLedgerKey", "actions": ["kms:decrypt"], "context": "*", "x": 1}],
		[{"address": ops_apply_address, "sid": "UseLedgerKey", "actions": ["kms:decrypt"]}],
		[{"address": ops_apply_address, "sid": "UseLedgerKey", "actions": ["kms:decrypt"], "context": "dev/*"}],
		[{"address": ops_apply_address, "sid": "UseLedgerKey", "actions": ["kms:decrypt"], "context": "*/*"}],
		[{"address": ops_apply_address, "sid": "UseLedgerKey", "actions": ["kms:decrypt"], "context": 1}],
		["x"],
	] {
		fixture.has("[PLAN-IAM-04] data.policy_plan.ops_ledger_key_users[0]", p.deny) with input as fixture.plan([fixture.role_policy([fixture.allow("s3:GetObject")])]) with data.policy_plan.resource_wildcard_actions as [] with data.policy_plan.ops_ledger_key_users as d
	}
}

test_violation_ops_ledger_key_users_not_array_or_duplicated if {
	every pr in [
		[ops_users[0], "[PLAN-IAM-04] data.policy_plan.ops_ledger_key_users が配列ではありません"],
		[[ops_users[0], ops_users[0]], "[PLAN-IAM-04] data.policy_plan.ops_ledger_key_users に同じ address と sid の組が重なっています"],
	] {
		fixture.has(pr[1], p.deny) with input as fixture.plan([fixture.role_policy([fixture.allow("s3:GetObject")])]) with data.policy_plan.resource_wildcard_actions as [] with data.policy_plan.ops_ledger_key_users as pr[0]
	}
}

# 鍵を引き継いだ env の資源の role の boundary の、引き継いだ鍵の ECR 経由の grant の上限（deployment-identity/ADR-0003 決定4）。
# 引継ぎの1組は、plan の role の inline policy の3つの読み取りの文と、資源の role の名前から決まる。
transfer_key := "arn:aws:kms:ap-northeast-1:123456789012:key/7e7e7e7e-12ab-34cd-56ef-1234567890ab"

transfer_grant := {"Effect": "Allow", "Action": "kms:CreateGrant", "Resource": transfer_key, "Condition": {"StringEquals": {"kms:ViaService": "ecr.ap-northeast-1.amazonaws.com"}, "Bool": {"kms:GrantIsForAWSResource": "true"}}}

transfer_anchors := [
	{"address": "module.deployment_identity.module.github_oidc.aws_iam_role.service[\"resource\"]", "type": "aws_iam_role", "change": {"actions": ["create"], "after": {"name": "tabp-dev-ci-service-resource"}, "after_unknown": {}}},
	fixture.doc("aws_iam_role_policy", "module.deployment_identity.module.github_oidc.aws_iam_role_policy.service[\"plan\"]", "policy", {"Statement": [
		{"Sid": "ReadTransferredRepositories", "Effect": "Allow", "Action": ["ecr:DescribeRepositories"], "Resource": ["arn:aws:ecr:ap-northeast-1:123456789012:repository/tabp-dev/app"]},
		{"Sid": "ReadTransferredKey", "Effect": "Allow", "Action": ["kms:DescribeKey"], "Resource": transfer_key},
		{"Sid": "ReadTransferredPushRoles", "Effect": "Allow", "Action": ["iam:GetRole"], "Resource": ["arn:aws:iam::123456789012:role/tabp-dev-ecr-publish-app"]},
	]}),
]

transfer_grant_msgs(address, statement, anchors) := msgs if {
	msgs := p.deny with input as fixture.plan(array.concat(anchors, [fixture.doc("aws_iam_policy", address, "policy", {"Statement": [statement]})])) with data.policy_plan.resource_wildcard_actions as [] with data.policy_plan.deployment_identity as {"service_boundary_policies": [resource_boundary_address, service_boundary_address]}
}

test_pass_transfer_grant_in_resource_boundary if {
	count([m | some m in transfer_grant_msgs(resource_boundary_address, transfer_grant, transfer_anchors); startswith(m, "[PLAN-IAM-04]")]) == 0
}

# 引継ぎの1組が決まらない module、組の外の鍵、別の region の ECR、条件の足し引き、資源の role でない boundary は外さない。
test_violation_transfer_grant_other_shapes if {
	every c in [
		[resource_boundary_address, transfer_grant, []],
		[resource_boundary_address, object.union(transfer_grant, {"Resource": "arn:aws:kms:ap-northeast-1:123456789012:key/9999abcd-12ab-34cd-56ef-1234567890ab"}), transfer_anchors],
		[resource_boundary_address, json.patch(transfer_grant, [{"op": "replace", "path": "/Condition/StringEquals/kms:ViaService", "value": "ecr.eu-west-1.amazonaws.com"}]), transfer_anchors],
		[resource_boundary_address, json.patch(transfer_grant, [{"op": "remove", "path": "/Condition/Bool"}]), transfer_anchors],
		[resource_boundary_address, json.patch(transfer_grant, [{"op": "add", "path": "/Condition/StringEquals/aws:PrincipalAccount", "value": "123456789012"}]), transfer_anchors],
		[service_boundary_address, transfer_grant, transfer_anchors],
	] {
		fixture.has("[PLAN-IAM-04]", transfer_grant_msgs(c[0], c[1], c[2]))
	}
}

# Action を足した文は外さず、暗号操作ごとに対象の boundary を名指して落とす。
test_violation_transfer_grant_with_other_action if {
	msgs := transfer_grant_msgs(resource_boundary_address, object.union(transfer_grant, {"Action": ["kms:CreateGrant", "kms:Decrypt"]}), transfer_anchors)
	every a in ["kms:creategrant", "kms:decrypt"] {
		fixture.has(sprintf("[PLAN-IAM-04] p.json: %s の policy が KMS の暗号操作 %s を IAM で許可しています", [resource_boundary_address, a]), msgs)
	}
}
