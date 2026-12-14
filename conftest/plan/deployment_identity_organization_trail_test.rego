package plan.deployment_identity_organization_trail_test

import data.plan.deployment_identity_organization_trail as p
import data.plan.fixture

g := "module.deployment_identity.module.github_oidc."

iam := "arn:aws:iam::111111111111"

management := "444444444444"

owner := "arn:aws:cloudtrail:ap-northeast-1:444444444444:trail/tabp-organization"

create := owner

keys := ["policy", "read_policy", "read_policy_2", "policy_2", "policy_3", "security_tooling", "security_tooling_read", "audit_evidence", "audit_evidence_read", "audit_evidence_2", "audit_evidence_read_2", "image_registry", "image_registry_read"]

address(k) := sprintf("%saws_iam_policy.%s[0]", [g, k])

apply_address := sprintf("%saws_iam_role_policy.this[\"apply\"]", [g])

plan_address := sprintf("%saws_iam_role_policy.this[\"plan\"]", [g])

plan_managed_address := sprintf("%saws_iam_policy.governance_read[0]", [g])

trail_address := "module.security_tooling.module.organization_trail.aws_cloudtrail.this"

decl := {
	"apply_role": {"policy": apply_address},
	"plan_role": {"policy": plan_address, "managed_policies": [address("security_tooling_read"), plan_managed_address]},
	"workload": {k: address(k) | some k in keys},
	"organization_trail": {"region": "ap-northeast-1", "name": "tabp-organization"},
}

res(type, addr, after) := {"address": addr, "type": type, "change": {"actions": ["create"], "after": after, "after_unknown": {}}}

policy_rc(k, statements) := res("aws_iam_policy", address(k), {"name": sprintf("tabp-security-%s", [k]), "arn": sprintf("%s:policy/tabp-security-%s", [iam, k]), "policy": json.marshal({"Statement": statements})})

inline_rc(addr, statements) := res("aws_iam_role_policy", addr, {"name": "inline", "role": "tabp-security-ci", "policy": json.marshal({"Statement": statements})})

# Log Group の ARN による region の補完を検査できるよう、trail の region は reference の mock の plan と同じく未確定にする。
trail_rc(addr, after) := {"address": addr, "type": "aws_cloudtrail", "change": {"actions": ["create"], "after": after, "after_unknown": {"region": true, "arn": true}}} if not "region" in object.keys(after)

trail_rc(addr, after) := {"address": addr, "type": "aws_cloudtrail", "change": {"actions": ["create"], "after": after, "after_unknown": {"arn": true}}} if "region" in object.keys(after)

valid_trail := {"name": "tabp-organization", "is_organization_trail": true, "cloud_watch_logs_group_arn": "arn:aws:logs:ap-northeast-1:111111111111:log-group:tabp-security-sec-cloudtrail-logs:*"}

create_statement := {"Sid": "CreateOrganizationTrail", "Effect": "Allow", "Action": "cloudtrail:CreateTrail", "Resource": create}

manage_statement := {"Sid": "ManageOrganizationTrail", "Effect": "Allow", "Action": ["cloudtrail:StartLogging", "cloudtrail:UpdateTrail"], "Resource": owner}

read_statement := {"Sid": "ReadOrganizationTrail", "Effect": "Allow", "Action": ["cloudtrail:GetTrailStatus", "cloudtrail:ListTags"], "Resource": owner}

describe_statement := {"Sid": "CloudtrailDescribeTrails", "Effect": "Allow", "Action": "cloudtrail:DescribeTrails", "Resource": "*"}

other := {"Effect": "Allow", "Action": "sns:Publish", "Resource": "arn:aws:sns:ap-northeast-1:111111111111:tabp-security-ops-*"}

apply_deny_statements := [{"Sid": "DenyBoundaryRemoval", "Effect": "Deny", "Action": "iam:DeleteRolePermissionsBoundary", "Resource": "*"}]

valid := {
	"security_tooling": [create_statement, manage_statement],
	"security_tooling_read": [read_statement, describe_statement],
}

world_with(policies, trails) := array.concat(
	array.concat(
		[policy_rc(k, object.get(policies, k, [other])) | some k in keys],
		[
			inline_rc(apply_address, object.get(policies, "apply_inline", apply_deny_statements)),
			inline_rc(plan_address, object.get(policies, "plan_inline", [other])),
			res("aws_iam_policy", plan_managed_address, {"name": "governance-read", "arn": sprintf("%s:policy/governance-read", [iam]), "policy": json.marshal({"Statement": object.get(policies, "plan_managed", [other])})}),
		],
	),
	[trail_rc(sprintf("%s%d", [trail_address, i]), t) | some i, t in trails],
)

with_decl(d) := object.union(object.remove(data.policy_plan, ["deployment_identity"]), {"deployment_identity": d})

eval(env, rcs, d, m) := msgs if {
	msgs := p.deny with input as fixture.plan(rcs) with data.policy_plan as with_decl(d) with data.plan.lib.instance_env as env with data.plan.lib.instance_management_account as m
}

messages_as(env, policies) := eval(env, world_with(policies, [valid_trail]), decl, management)

security_messages(policies) := messages_as("security", policies)

with_statements(k, statements) := object.union(valid, {k: statements})

has(msgs, id) if {
	some m in msgs
	startswith(m, id)
}

test_pass_security if {
	count(security_messages(valid)) == 0
}

test_pass_security_aws_cn if {
	cn_owner := "arn:aws-cn:cloudtrail:cn-north-1:444444444444:trail/tabp-organization"
	cn_create := cn_owner
	statements := {
		"security_tooling": [object.union(create_statement, {"Resource": cn_create}), object.union(manage_statement, {"Resource": cn_owner})],
		"security_tooling_read": [object.union(read_statement, {"Resource": cn_owner}), describe_statement],
	}
	rcs := [cn(rc) | some rc in world_with(statements, [object.union(valid_trail, {"cloud_watch_logs_group_arn": "arn:aws-cn:logs:cn-north-1:111111111111:log-group:tabp-security-sec-cloudtrail-logs:*"})])]
	d := object.union(object.remove(decl, ["organization_trail"]), {"organization_trail": {"region": "cn-north-1", "name": "tabp-organization"}})
	count(eval("security", rcs, d, management)) == 0
}

cn(rc) := object.union(rc, {"change": object.union(rc.change, {"after": object.union(rc.change.after, {"arn": replace(rc.change.after.arn, "arn:aws:", "arn:aws-cn:")})})}) if rc.type == "aws_iam_policy"

cn(rc) := rc if rc.type != "aws_iam_policy"

test_pass_other_env_without_trail_actions if {
	count(messages_as("dev", {"security_tooling": [other], "security_tooling_read": [other]})) == 0
}

test_violation_decl_shape if {
	d := object.union(object.remove(decl, ["organization_trail"]), {"organization_trail": {"region": "ap-northeast-1"}})
	has(eval("security", world_with(valid, [valid_trail]), d, management), "[PLAN-DIOT-00]")
}

test_violation_decl_name_not_organization if {
	d := object.union(object.remove(decl, ["organization_trail"]), {"organization_trail": {"region": "ap-northeast-1", "name": "tabp-trail"}})
	has(eval("security", world_with(valid, [valid_trail]), d, management), "[PLAN-DIOT-00]")
}

# 宣言と IAM の一致だけを検査すると、実際の trail と異なる名前を見逃す。
test_violation_decl_differs_from_trail if {
	other_owner := "arn:aws:cloudtrail:ap-northeast-1:444444444444:trail/other-organization"
	other_create := other_owner
	statements := {
		"security_tooling": [object.union(create_statement, {"Resource": other_create}), object.union(manage_statement, {"Resource": other_owner})],
		"security_tooling_read": [object.union(read_statement, {"Resource": other_owner}), describe_statement],
	}
	d := object.union(object.remove(decl, ["organization_trail"]), {"organization_trail": {"region": "ap-northeast-1", "name": "other-organization"}})
	msgs := eval("security", world_with(statements, [valid_trail]), d, management)
	has(msgs, "[PLAN-DIOT-00]")
	not has(msgs, "[PLAN-DIOT-01]")
}

test_pass_trail_region_known if {
	count(eval("security", world_with(valid, [object.union(valid_trail, {"region": "ap-northeast-1", "cloud_watch_logs_group_arn": "arn:aws:logs:us-east-1:111111111111:log-group:x:*"})]), decl, management)) == 0
}

test_violation_trail_region_differs if {
	has(eval("security", world_with(valid, [object.union(valid_trail, {"region": "us-east-1"})]), decl, management), "[PLAN-DIOT-00]")
}

# 宣言と IAM の region の一致だけを検査すると、trail の home の region と異なっていても通る。
test_violation_decl_and_policy_region_differ_from_trail if {
	east_owner := "arn:aws:cloudtrail:us-east-1:444444444444:trail/tabp-organization"
	east_create := east_owner
	statements := {
		"security_tooling": [object.union(create_statement, {"Resource": east_create}), object.union(manage_statement, {"Resource": east_owner})],
		"security_tooling_read": [object.union(read_statement, {"Resource": east_owner}), describe_statement],
	}
	d := object.union(object.remove(decl, ["organization_trail"]), {"organization_trail": {"region": "us-east-1", "name": "tabp-organization"}})
	msgs := eval("security", world_with(statements, [valid_trail]), d, management)
	has(msgs, "[PLAN-DIOT-00]")
	not has(msgs, "[PLAN-DIOT-01]")
}

test_violation_trail_region_unreadable if {
	has(eval("security", world_with(valid, [object.remove(valid_trail, ["cloud_watch_logs_group_arn"])]), decl, management), "[PLAN-DIOT-00]")
}

test_violation_no_organization_trail if {
	has(eval("security", world_with(valid, [object.union(valid_trail, {"is_organization_trail": false})]), decl, management), "[PLAN-DIOT-00]")
}

test_violation_two_organization_trails if {
	has(eval("security", world_with(valid, [valid_trail, valid_trail]), decl, management), "[PLAN-DIOT-00]")
}

test_violation_missing_management_account if {
	msgs := eval("security", world_with(valid, [valid_trail]), decl, null)
	has(msgs, "[PLAN-DIOT-00]")
	has(msgs, "[PLAN-DIOT-01]")
}

test_violation_missing_security_tooling_decl if {
	d := object.union(object.remove(decl, ["workload"]), {"workload": object.remove(decl.workload, ["security_tooling"])})
	has(eval("security", world_with(valid, [valid_trail]), d, management), "[PLAN-DIOT-00]")
}

test_violation_unreadable_policy if {
	broken := res("aws_iam_policy", address("policy_2"), {"name": "tabp-security-policy_2", "arn": sprintf("%s:policy/tabp-security-policy_2", [iam]), "policy": "{"})
	rcs := array.concat([rc | some rc in world_with(valid, [valid_trail]); rc.address != address("policy_2")], [broken])
	has(eval("security", rcs, decl, management), "[PLAN-DIOT-00]")
}

test_violation_account_wildcard if {
	has(security_messages(with_statements("security_tooling", [create_statement, object.union(manage_statement, {"Resource": "arn:aws:cloudtrail:ap-northeast-1:*:trail/tabp-organization"})])), "[PLAN-DIOT-01]")
}

# CreateTrail の認可は管理アカウントの trail の ARN で評価される（2026-12-14 の実測）。アカウントを * にした pattern と、
# 呼び出し元（security）のアカウントの ARN は、どちらも許さない。
test_violation_create_account_wildcard if {
	has(security_messages(with_statements("security_tooling", [object.union(create_statement, {"Resource": "arn:aws:cloudtrail:ap-northeast-1:*:trail/tabp-organization"}), manage_statement])), "[PLAN-DIOT-01]")
}

test_violation_create_caller_account if {
	has(security_messages(with_statements("security_tooling", [object.union(create_statement, {"Resource": "arn:aws:cloudtrail:ap-northeast-1:111111111111:trail/tabp-organization"}), manage_statement])), "[PLAN-DIOT-01]")
}

test_violation_caller_account if {
	has(security_messages(with_statements("security_tooling_read", [object.union(read_statement, {"Resource": "arn:aws:cloudtrail:ap-northeast-1:111111111111:trail/tabp-organization"}), describe_statement])), "[PLAN-DIOT-01]")
}

test_violation_other_region if {
	has(security_messages(with_statements("security_tooling_read", [object.union(read_statement, {"Resource": "arn:aws:cloudtrail:us-east-1:444444444444:trail/tabp-organization"}), describe_statement])), "[PLAN-DIOT-01]")
}

test_violation_name_suffix if {
	has(security_messages(with_statements("security_tooling", [create_statement, object.union(manage_statement, {"Resource": "arn:aws:cloudtrail:ap-northeast-1:444444444444:trail/tabp-organization-x"})])), "[PLAN-DIOT-01]")
}

test_violation_second_resource if {
	has(security_messages(with_statements("security_tooling", [create_statement, object.union(manage_statement, {"Resource": [owner, "arn:aws:cloudtrail:ap-northeast-1:444444444444:trail/*"]})])), "[PLAN-DIOT-01]")
}

test_violation_create_wider_than_pattern if {
	has(security_messages(with_statements("security_tooling", [object.union(create_statement, {"Resource": "arn:aws:cloudtrail:*:*:trail/tabp-organization"}), manage_statement])), "[PLAN-DIOT-01]")
}

# 必須の文の存在だけを検査すると、別の policy の Allow で権限が広がっても通る。
test_violation_bypass_in_other_policy if {
	bypass := {"Effect": "Allow", "Action": "cloudtrail:UpdateTrail", "Resource": "arn:aws:cloudtrail:*:*:trail/*", "Condition": {"StringEquals": {"aws:ResourceTag/x": "y"}}}
	has(security_messages(with_statements("policy_2", [other, bypass])), "[PLAN-DIOT-01]")
}

test_violation_action_wildcard if {
	has(security_messages(with_statements("policy", [{"Effect": "Allow", "Action": "cloudtrail:*", "Resource": "*"}])), "[PLAN-DIOT-01]")
}

test_violation_not_action if {
	has(security_messages(with_statements("policy", [{"Effect": "Allow", "NotAction": "iam:*", "Resource": "*"}])), "[PLAN-DIOT-01]")
}

test_violation_not_resource if {
	has(security_messages(with_statements("security_tooling", [create_statement, {"Effect": "Allow", "Action": ["cloudtrail:StartLogging", "cloudtrail:UpdateTrail"], "NotResource": "arn:aws:cloudtrail:*:*:trail/x"}])), "[PLAN-DIOT-01]")
}

test_violation_denied_action_on_owner if {
	has(security_messages(with_statements("security_tooling", [create_statement, object.union(manage_statement, {"Action": ["cloudtrail:StartLogging", "cloudtrail:StopLogging", "cloudtrail:UpdateTrail"]})])), "[PLAN-DIOT-01]")
}

test_violation_trail_action_outside_security if {
	has(messages_as("dev", {"security_tooling": [create_statement, manage_statement]}), "[PLAN-DIOT-01]")
}

test_violation_trail_action_in_canonical_instance if {
	has(eval(null, world_with({"policy": [manage_statement]}, [valid_trail]), decl, null), "[PLAN-DIOT-01]")
}

test_violation_create_not_separated if {
	has(security_messages(with_statements("security_tooling", [object.union(create_statement, {"Action": ["cloudtrail:CreateTrail", "iam:GetRole"]}), manage_statement])), "[PLAN-DIOT-02]")
}

test_violation_write_in_read_policy if {
	has(security_messages(with_statements("security_tooling_read", [read_statement, describe_statement, manage_statement])), "[PLAN-DIOT-02]")
}

test_violation_update_in_apply_inline_policy if {
	has(security_messages(object.union(valid, {"apply_inline": array.concat(apply_deny_statements, [object.union(manage_statement, {"Action": "cloudtrail:UpdateTrail"})])})), "[PLAN-DIOT-02]")
}

test_violation_read_in_plan_inline_policy if {
	has(security_messages(object.union(valid, {"plan_inline": [read_statement]})), "[PLAN-DIOT-02]")
}

test_violation_read_in_plan_managed_policy if {
	has(security_messages(object.union(valid, {"plan_managed": [read_statement]})), "[PLAN-DIOT-02]")
}

test_violation_describe_not_separate if {
	has(security_messages(with_statements("security_tooling_read", [read_statement, object.union(describe_statement, {"Action": ["cloudtrail:DescribeTrails", "cloudtrail:ListTrails"]})])), "[PLAN-DIOT-02]")
}

test_violation_missing_manage if {
	has(security_messages(with_statements("security_tooling", [create_statement])), "[PLAN-DIOT-03]")
}

test_violation_missing_read if {
	has(security_messages(with_statements("security_tooling_read", [describe_statement])), "[PLAN-DIOT-03]")
}

test_violation_missing_create if {
	has(security_messages(with_statements("security_tooling", [manage_statement])), "[PLAN-DIOT-03]")
}

test_violation_missing_describe if {
	has(security_messages(with_statements("security_tooling_read", [read_statement])), "[PLAN-DIOT-03]")
}

test_violation_required_with_condition if {
	has(security_messages(with_statements("security_tooling", [create_statement, object.union(manage_statement, {"Condition": {"StringEquals": {"aws:ResourceTag/x": "y"}}})])), "[PLAN-DIOT-03]")
}

test_violation_read_in_wrong_policy if {
	has(security_messages({"security_tooling": [create_statement, manage_statement, read_statement], "security_tooling_read": [describe_statement]}), "[PLAN-DIOT-03]")
}

test_violation_required_missing_one_action if {
	has(security_messages(with_statements("security_tooling", [create_statement, object.union(manage_statement, {"Action": "cloudtrail:StartLogging"}), object.union(manage_statement, {"Sid": "U", "Action": "cloudtrail:UpdateTrail"})])), "[PLAN-DIOT-03]")
}

test_violation_required_split_resources if {
	has(security_messages(with_statements("security_tooling_read", [object.union(read_statement, {"Resource": [owner, owner]}), describe_statement])), "[PLAN-DIOT-03]")
}

test_violation_describe_in_plan_inline_policy if {
	has(security_messages(object.union(valid, {"plan_inline": [describe_statement]})), "[PLAN-DIOT-02]")
}

test_violation_describe_outside_security if {
	has(messages_as("dev", {"policy": [describe_statement]}), "[PLAN-DIOT-01]")
}

test_violation_trail_log_group_arn_not_logs if {
	has(eval("security", world_with(valid, [object.union(valid_trail, {"cloud_watch_logs_group_arn": "arn:aws:sns:ap-northeast-1:111111111111:x"})]), decl, management), "[PLAN-DIOT-00]")
}

test_violation_decl_extra_key if {
	d := object.union(object.remove(decl, ["organization_trail"]), {"organization_trail": {"region": "ap-northeast-1", "name": "tabp-organization", "account": "x"}})
	has(eval("security", world_with(valid, [valid_trail]), d, management), "[PLAN-DIOT-00] data.policy_plan.deployment_identity.organization_trail")
}

test_violation_decl_region_format if {
	d := object.union(object.remove(decl, ["organization_trail"]), {"organization_trail": {"region": "Tokyo", "name": "tabp-organization"}})
	has(eval("security", world_with(valid, [valid_trail]), d, management), "[PLAN-DIOT-00] data.policy_plan.deployment_identity.organization_trail")
}

test_violation_policy_document_unknown if {
	unknown := {"address": address("policy_3"), "type": "aws_iam_policy", "change": {"actions": ["create"], "after": {"name": "tabp-security-policy_3"}, "after_unknown": {"policy": true}}}
	rcs := array.concat([rc | some rc in world_with(valid, [valid_trail]); rc.address != address("policy_3")], [unknown])
	has(eval("security", rcs, decl, management), sprintf("[PLAN-DIOT-00] %s の文書", [address("policy_3")]))
}

test_violation_security_tooling_arn_unknown if {
	st := {"address": address("security_tooling"), "type": "aws_iam_policy", "change": {"actions": ["create"], "after": {"name": "tabp-security-security_tooling", "policy": json.marshal({"Statement": valid.security_tooling})}, "after_unknown": {"arn": true}}}
	rcs := array.concat([rc | some rc in world_with(valid, [valid_trail]); rc.address != address("security_tooling")], [st])
	has(eval("security", rcs, decl, management), sprintf("[PLAN-DIOT-00] %s の ARN", [address("security_tooling")]))
}

test_violation_bypass_in_each_policy if {
	bypass := {"Effect": "Allow", "Action": "cloudtrail:UpdateTrail", "Resource": "arn:aws:cloudtrail:*:*:trail/*", "Condition": {"StringEquals": {"aws:ResourceTag/x": "y"}}}
	every k in ["policy", "read_policy", "read_policy_2", "policy_2", "policy_3", "audit_evidence", "image_registry", "image_registry_read", "security_tooling", "security_tooling_read", "apply_inline", "plan_inline", "plan_managed"] {
		msgs := security_messages(object.union(valid, {k: array.concat(object.get(valid, k, []), [bypass])}))
		has(msgs, "[PLAN-DIOT-01]")
	}
}

test_violation_update_in_plan_policies if {
	update := object.union(manage_statement, {"Action": "cloudtrail:UpdateTrail"})
	every k in ["plan_inline", "plan_managed"] {
		has(security_messages(object.union(valid, {k: [update]})), "[PLAN-DIOT-02]")
	}
}

test_violation_resource_with_not_resource if {
	st := object.union(manage_statement, {"NotResource": "arn:aws:cloudtrail:*:*:trail/x"})
	msgs := security_messages(with_statements("security_tooling", [create_statement, st]))
	has(msgs, "[PLAN-DIOT-01]")
	has(msgs, "[PLAN-DIOT-03]")
}

test_violation_no_resource if {
	has(security_messages(with_statements("security_tooling", [create_statement, object.remove(manage_statement, ["Resource"])])), "[PLAN-DIOT-01]")
}

test_violation_each_owner_action_on_other_arn if {
	every a in ["cloudtrail:StartLogging", "cloudtrail:UpdateTrail", "cloudtrail:GetTrailStatus", "cloudtrail:ListTags"] {
		k := {"cloudtrail:StartLogging": "security_tooling", "cloudtrail:UpdateTrail": "security_tooling", "cloudtrail:GetTrailStatus": "security_tooling_read", "cloudtrail:ListTags": "security_tooling_read"}[a]
		extra := {"Effect": "Allow", "Action": a, "Resource": "arn:aws:cloudtrail:ap-northeast-1:444444444444:trail/other"}
		msgs := security_messages(object.union(valid, {k: array.concat(valid[k], [extra])}))
		has(msgs, sprintf("[PLAN-DIOT-01] %s の Allow が %s を", [address(k), lower(a)]))
	}
}

test_violation_each_denied_action if {
	every a in ["cloudtrail:StopLogging", "cloudtrail:DeleteTrail", "cloudtrail:PutEventSelectors", "cloudtrail:PutInsightSelectors", "cloudtrail:AddTags", "cloudtrail:RemoveTags"] {
		extra := {"Effect": "Allow", "Action": a, "Resource": owner}
		has(security_messages(object.union(valid, {"security_tooling": array.concat(valid.security_tooling, [extra])})), sprintf("[PLAN-DIOT-01] %s の Allow が %s を", [address("security_tooling"), lower(a)]))
	}
}

# 走査の対象は宣言 workload から導くので、宣言に足した GuardDuty の複製の alarm の2つの頁も見る。
test_violation_denied_action_in_guardduty_alarm_pages if {
	every k in ["audit_evidence_2", "audit_evidence_read_2"] {
		extra := {"Effect": "Allow", "Action": "cloudtrail:StopLogging", "Resource": owner}
		has(security_messages(object.union(valid, {k: [extra]})), sprintf("[PLAN-DIOT-01] %s の Allow が cloudtrail:stoplogging を", [address(k)]))
	}
}

test_pass_denied_actions_in_deny if {
	count(security_messages(object.union(valid, {"apply_inline": array.concat(apply_deny_statements, [{"Effect": "Deny", "Action": ["cloudtrail:DeleteTrail", "cloudtrail:StopLogging"], "Resource": "*"}])}))) == 0
}

test_pass_not_action_excluding_cloudtrail if {
	count(security_messages(with_statements("policy", [{"Effect": "Allow", "NotAction": ["iam:*", "cloudtrail:*"], "Resource": "*"}]))) == 0
}

test_pass_other_instances_without_security_inputs if {
	d := object.union(object.remove(decl, ["workload"]), {"workload": object.remove(decl.workload, ["security_tooling", "security_tooling_read"])})
	rcs := [rc | some rc in world_with({}, [valid_trail]); not rc.address in {address("security_tooling"), address("security_tooling_read")}]
	every env in ["dev", null] {
		count(eval(env, rcs, d, null)) == 0
	}
}

test_violation_trail_absent if {
	has(eval("security", world_with(valid, []), decl, management), "[PLAN-DIOT-00] 入力に、組織の trail")
}

test_violation_organization_flag_on_other_type if {
	rcs := array.concat(world_with(valid, []), [{"address": "module.x.aws_cloudtrail_event_data_store.this", "type": "aws_cloudtrail_event_data_store", "change": {"actions": ["create"], "after": {"name": "tabp-organization", "is_organization_trail": true}, "after_unknown": {}}}])
	has(eval("security", rcs, decl, management), "[PLAN-DIOT-00] 入力に、組織の trail")
}

test_violation_trail_log_group_arn_other_service_only if {
	has(eval("security", world_with(valid, [object.union(valid_trail, {"cloud_watch_logs_group_arn": replace(valid_trail.cloud_watch_logs_group_arn, ":logs:", ":sns:")})]), decl, management), "[PLAN-DIOT-00] 入力の組織の trail")
}

test_violation_not_action_array if {
	has(security_messages(with_statements("policy", [{"Effect": "Allow", "NotAction": ["iam:*", "s3:*"], "Resource": "*"}])), sprintf("[PLAN-DIOT-01] %s の Allow が cloudtrail:", [address("policy")]))
}
