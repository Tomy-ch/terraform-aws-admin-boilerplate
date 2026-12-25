package plan.deployment_identity_plan_role_test

import data.plan.deployment_identity_plan_role as p
import data.plan.fixture
import data.plan.input as gate

# with は decl.json の宣言と合わさるので、read_actions と managed_policies を空にして置き換える。
decl := {"plan_role": {"role": "module.x.aws_iam_role.this[\"plan\"]", "policy": "module.x.aws_iam_role_policy.this[\"plan\"]", "read_actions": [], "managed_policies": []}}

plan_bucket := "arn:aws:s3:::tabp-admin-tfplan-123456789012-ap-northeast-1-an"

# PLAN-ROLE-06 の宣言の和集合。ほかの規則を見るテストは、使う Action を宣言した形を渡す。
# 宣言の service の名前は小文字である（Action の名前の側は大文字小文字を問わない）。
reads_for(actions) := {"roots": ["env-admin-identity"], "policies": {"aws_iam_role_policy.this[\"plan\"]": [{"roots": ["env-admin-identity"], "actions": array.concat([declared(a) | some a in actions; lower(a) != "s3:putobject"], ["s3:PutObject"])}]}}

declared(a) := sprintf("%s:%s", [lower(split(a, ":")[0]), split(a, ":")[1]])

write_output := {"Effect": "Allow", "Action": "s3:PutObject", "Resource": [sprintf("%s/pr/*", [plan_bucket]), sprintf("%s/branch/*", [plan_bucket])]}

# PLAN-ROLE-07 は、結合した入力に払い出した Bucket が無いと 00 で落ちる。
svc_plan(rcs) := fixture.plan(array.concat(rcs, fixture.service_buckets))

rc(type, address, after) := {"address": address, "type": type, "change": {"actions": ["create"], "after": after, "after_unknown": {}}}

role := rc("aws_iam_role", "module.x.aws_iam_role.this[\"plan\"]", {"name": "ci-plan"})

policies_exclusive := rc("aws_iam_role_policies_exclusive", "module.x.aws_iam_role_policies_exclusive.this[\"plan\"]", {"role_name": "ci-plan", "policy_names": ["plan"]})

attachments_exclusive := rc("aws_iam_role_policy_attachments_exclusive", "module.x.aws_iam_role_policy_attachments_exclusive.this[\"plan\"]", {"role_name": "ci-plan", "policy_arns": []})

plan_policy(statements) := object.union(fixture.role_policy(statements), {"change": {"after": object.union(fixture.role_policy(statements).change.after, {"name": "plan", "role": "ci-plan"})}})

with_role(statements, others) := svc_plan(array.concat([role, policies_exclusive, attachments_exclusive, plan_policy(statements)], others))

test_pass_reads_and_plan_output_write if {
	statements := [fixture.allow(["s3:GetObject", "s3:ListBucket", "iam:GetRole", "ec2:DescribeVpcs", "s3:HeadObject"]), write_output]
	count(p.deny) == 0 with input as with_role(statements, []) with data.policy_plan.deployment_identity as decl with p.plan_reads as reads_for(["s3:GetObject", "s3:ListBucket", "iam:GetRole", "ec2:DescribeVpcs", "s3:HeadObject"])
}

test_pass_reads_with_condition_and_wildcard_resource if {
	read_key := {
		"Effect": "Allow",
		"Action": ["kms:DescribeKey", "kms:GetKeyPolicy"],
		"Resource": "arn:aws:kms:ap-northeast-1:123456789012:key/*",
		"Condition": {"ForAnyValue:StringEquals": {"kms:ResourceAliases": "alias/tabp-admin-tfstate"}},
	}
	list_aliases := {"Effect": "Allow", "Action": "kms:ListAliases", "Resource": "*"}
	count(p.deny) == 0 with input as with_role([read_key, list_aliases, write_output], []) with data.policy_plan.deployment_identity as decl
}

test_pass_deny_statement_is_not_checked if {
	deny := {"Effect": "Deny", "Action": "s3:DeleteObject", "Resource": "*"}
	count(p.deny) == 0 with input as with_role([deny, write_output], []) with data.policy_plan.deployment_identity as decl
}

test_pass_other_role_policy_is_not_checked if {
	apply := fixture.doc("aws_iam_role_policy", "module.x.aws_iam_role_policy.this[\"apply\"]", "policy", {"Statement": [fixture.allow("s3:DeleteObject")]})
	apply_on_apply := object.union(apply, {"change": {"after": object.union(apply.change.after, {"role": "ci-apply"})}})
	count(p.deny) == 0 with input as with_role([write_output], [apply_on_apply]) with data.policy_plan.deployment_identity as decl
}

test_violation_plan_role_policy_missing if {
	fixture.has("[PLAN-ROLE-00]", p.deny) with input as svc_plan([role, policies_exclusive, attachments_exclusive]) with data.policy_plan.deployment_identity as decl
}

test_violation_plan_role_missing if {
	fixture.has("[PLAN-ROLE-00]", p.deny) with input as svc_plan([plan_policy([write_output])]) with data.policy_plan.deployment_identity as decl
}

test_violation_declaration_missing if {
	fixture.has("[PLAN-ROLE-00]", p.deny) with input as with_role([write_output], []) with data.policy_plan.deployment_identity as {}
}

test_violation_not_action if {
	s := {"Effect": "Allow", "NotAction": "s3:DeleteObject", "Resource": "*"}
	fixture.has("[PLAN-ROLE-01]", p.deny) with input as with_role([s], []) with data.policy_plan.deployment_identity as decl
}

test_violation_not_resource if {
	s := {"Effect": "Allow", "Action": "s3:PutObject", "NotResource": "arn:aws:s3:::x/*"}
	fixture.has("[PLAN-ROLE-01]", p.deny) with input as with_role([s], []) with data.policy_plan.deployment_identity as decl
}

test_violation_mutating_action if {
	every a in ["s3:DeleteObject", "iam:CreateRole", "S3:PUTBUCKETPOLICY", "*", "s3:*", "s3:Put*", "kms:Encrypt", "kms:Decrypt", "kms:GenerateDataKey", ["s3:GetObject", "s3:DeleteObject"]] {
		fixture.has("[PLAN-ROLE-02]", p.deny) with input as with_role([fixture.allow(a)], []) with data.policy_plan.deployment_identity as decl
	}
}

test_violation_mutating_action_with_condition if {
	s := {
		"Effect": "Allow",
		"Action": "kms:PutKeyPolicy",
		"Resource": "*",
		"Condition": {"StringEquals": {"aws:ResourceAccount": "123456789012"}},
	}
	fixture.has("[PLAN-ROLE-02]", p.deny) with input as with_role([s], []) with data.policy_plan.deployment_identity as decl
}

test_violation_put_object_outside_plan_output_keys if {
	every r in [
		"*",
		"arn:aws:s3:::tabp-admin-tfstate-123456789012-ap-northeast-1-an/identity/terraform.tfstate",
		sprintf("%s/*", [plan_bucket]),
		sprintf("%s/pr/1/x.txt", [plan_bucket]),
		"arn:aws:s3:::*-tfplan-*/pr/*",
		sprintf("%s-*/pr/*", [plan_bucket]),
	] {
		s := {"Effect": "Allow", "Action": "s3:PutObject", "Resource": r}
		fixture.has("[PLAN-ROLE-03]", p.deny) with input as with_role([s], []) with data.policy_plan.deployment_identity as decl
	}
}

test_violation_put_object_without_resource if {
	s := {"Effect": "Allow", "Action": "s3:PutObject"}
	fixture.has("[PLAN-ROLE-03]", p.deny) with input as with_role([s], []) with data.policy_plan.deployment_identity as decl
}

test_violation_extra_policy_on_plan_role if {
	extra := rc("aws_iam_role_policy", "module.x.aws_iam_role_policy.extra", {"role": "ci-plan", "policy": "{}"})
	fixture.has(sprintf("[PLAN-ROLE-04] p.json: %s が plan の role に権限を足しています", [extra.address]), p.deny) with input as with_role([write_output], [extra]) with data.policy_plan.deployment_identity as decl
	attachment := rc("aws_iam_role_policy_attachment", "module.x.aws_iam_role_policy_attachment.admin", {"role": "ci-plan", "policy_arn": "arn:aws:iam::aws:policy/AdministratorAccess"})
	fixture.has(sprintf("[PLAN-ROLE-04] p.json: %s が plan の role に付ける policy が [] のどれでもありません", [attachment.address]), p.deny) with input as with_role([write_output], [attachment]) with data.policy_plan.deployment_identity as decl
}

test_violation_unknown_role_of_policy if {
	extra := {"address": "module.x.aws_iam_role_policy.extra", "type": "aws_iam_role_policy", "change": {"actions": ["create"], "after": {"policy": "{}"}, "after_unknown": {"role": true}}}
	fixture.has(sprintf("[PLAN-ROLE-04] p.json: %s がどの role に付くかを plan で読めません", [extra.address]), p.deny) with input as with_role([write_output], [extra]) with data.policy_plan.deployment_identity as decl
}

test_violation_unknown_role_of_attachment_and_exclusive if {
	every extra in [
		{"address": "module.x.aws_iam_role_policy_attachment.later", "type": "aws_iam_role_policy_attachment", "change": {"actions": ["create"], "after": {}, "after_unknown": {"role": true}}},
		{"address": "module.x.aws_iam_role_policies_exclusive.later", "type": "aws_iam_role_policies_exclusive", "change": {"actions": ["create"], "after": {}, "after_unknown": {"role_name": true}}},
		{"address": "module.x.aws_iam_role_policy_attachments_exclusive.later", "type": "aws_iam_role_policy_attachments_exclusive", "change": {"actions": ["create"], "after": {}, "after_unknown": {"role_name": true}}},
	] {
		fixture.has(sprintf("[PLAN-ROLE-04] p.json: %s がどの role に付くかを plan で読めません", [extra.address]), p.deny) with input as with_role([write_output], [extra]) with data.policy_plan.deployment_identity as decl
	}
}

test_violation_exclusive_count if {
	every e in [policies_exclusive, attachments_exclusive] {
		without := [r | some r in [role, policies_exclusive, attachments_exclusive, plan_policy([write_output])]; r.address != e.address]
		fixture.has(sprintf("[PLAN-ROLE-04] plan の role ci-plan の %s が 0 件です", [e.type]), p.deny) with input as svc_plan(without) with data.policy_plan.deployment_identity as decl
		twice := json.patch(e, [{"op": "replace", "path": "/address", "value": sprintf("%s.again", [e.address])}])
		fixture.has(sprintf("[PLAN-ROLE-04] plan の role ci-plan の %s が 2 件です", [e.type]), p.deny) with input as with_role([write_output], [twice]) with data.policy_plan.deployment_identity as decl
	}
}

test_violation_exclusive_allows_more if {
	names := rc("aws_iam_role_policies_exclusive", "module.x.aws_iam_role_policies_exclusive.this[\"plan\"]", {"role_name": "ci-plan", "policy_names": ["plan", "extra"]})
	arns := rc("aws_iam_role_policy_attachments_exclusive", "module.x.aws_iam_role_policy_attachments_exclusive.this[\"plan\"]", {"role_name": "ci-plan", "policy_arns": ["arn:aws:iam::aws:policy/AdministratorAccess"]})
	fixture.has(sprintf("[PLAN-ROLE-04] p.json: %s の policy_names が", [names.address]), p.deny) with input as svc_plan([role, names, attachments_exclusive, plan_policy([write_output])]) with data.policy_plan.deployment_identity as decl
	fixture.has(sprintf("[PLAN-ROLE-04] p.json: %s の policy_arns が [] ではありません", [arns.address]), p.deny) with input as svc_plan([role, policies_exclusive, arns, plan_policy([write_output])]) with data.policy_plan.deployment_identity as decl
}

test_violation_exclusive_contents_absent if {
	every c in [
		{"e": policies_exclusive, "attr": "policy_names", "says": "が"},
		{"e": attachments_exclusive, "attr": "policy_arns", "says": "が [] ではありません"},
	] {
		absent := json.patch(c.e, [{"op": "remove", "path": sprintf("/change/after/%s", [c.attr])}])
		others := [r | some r in [role, policies_exclusive, attachments_exclusive, plan_policy([write_output])]; r.address != c.e.address]
		fixture.has(sprintf("[PLAN-ROLE-04] p.json: %s の %s %s", [c.e.address, c.attr, c.says]), p.deny) with input as svc_plan(array.concat(others, [absent])) with data.policy_plan.deployment_identity as decl
	}
}

# 実際の plan には apply の role の排他と attachment も並ぶ。
test_pass_other_role_exclusive_and_attachment_are_not_checked if {
	others := [
		rc("aws_iam_role_policies_exclusive", "module.x.aws_iam_role_policies_exclusive.this[\"apply\"]", {"role_name": "ci-apply", "policy_names": ["apply"]}),
		rc("aws_iam_role_policy_attachments_exclusive", "module.x.aws_iam_role_policy_attachments_exclusive.this[\"apply\"]", {"role_name": "ci-apply", "policy_arns": ["arn:aws:iam::aws:policy/ReadOnlyAccess"]}),
		rc("aws_iam_role_policy_attachment", "module.x.aws_iam_role_policy_attachment.apply", {"role": "ci-apply", "policy_arn": "arn:aws:iam::aws:policy/ReadOnlyAccess"}),
	]
	count(p.deny) == 0 with input as with_role([write_output], others) with data.policy_plan.deployment_identity as decl
}

test_violation_policy_name_unknown if {
	unnamed := json.patch(plan_policy([write_output]), [{"op": "remove", "path": "/change/after/name"}, {"op": "add", "path": "/change/after_unknown/name", "value": true}])
	plan := svc_plan([role, policies_exclusive, attachments_exclusive, unnamed])
	fixture.has(sprintf("[PLAN-ROLE-04] p.json: %s の policy_names が [null] ではありません", [policies_exclusive.address]), p.deny) with input as plan with data.policy_plan.deployment_identity as decl
}

test_pass_service_name_with_hyphen if {
	count(p.deny) == 0 with input as with_role([fixture.allow(["resource-groups:GetGroup", "s3:GetObject", "S3:GetBucketPolicy"]), write_output], []) with data.policy_plan.deployment_identity as decl with p.plan_reads as reads_for(["resource-groups:GetGroup", "s3:GetObject", "s3:GetBucketPolicy"])
}

test_violation_service_name_wildcard if {
	every a in ["*:GetSecretValue", "*:Get*", "log?:GetLogEvents", "l*:GetLogEvents", "?ogs:GetLogEvents", "LOG?:GetLogEvents", "log?:StartQuery", "?3:GetObject", ":GetLogEvents", "logs"] {
		msgs := p.deny with input as with_role([fixture.allow(a), write_output], []) with data.policy_plan.deployment_identity as decl
		some m in msgs
		startswith(m, "[PLAN-ROLE-05]")
		contains(m, sprintf(" %s ", [lower(a)]))
	}
}

# 読めない文書の Allow はこの package からは見えない。落とすのは plan.input の PLAN-INPUT-04 である。
test_violation_unknown_plan_policy_is_left_to_input if {
	unknown := {"address": "module.x.aws_iam_role_policy.this[\"plan\"]", "type": "aws_iam_role_policy", "change": {"actions": ["create"], "after": {"name": "plan", "role": "ci-plan"}, "after_unknown": {"policy": true}}}
	plan := svc_plan([role, policies_exclusive, attachments_exclusive, unknown])
	fixture.has("[PLAN-INPUT-04]", gate.deny) with input as plan with data.policy_plan.deployment_identity as decl
}

# "*" と policy 変数の Resource は払い出した Bucket の object にも当たりうるので、PLAN-ROLE-07 も報告しうる。
test_violation_put_object_policy_variable if {
	every r in ["arn:aws:s3:::${aws:username}-tfplan-x/pr/*", "arn:aws:s3:::tabp-admin-tfplan-${aws:PrincipalAccount}-ap-northeast-1-an/pr/*"] {
		s := {"Effect": "Allow", "Action": "s3:PutObject", "Resource": r}
		msgs := p.deny with input as with_role([s], []) with data.policy_plan.deployment_identity as decl
		{substring(m, 0, 14) | some m in msgs} - {"[PLAN-ROLE-07]"} == {"[PLAN-ROLE-03]"}
		some m in msgs
		contains(m, "policy 変数を含みます")
	}
	var := "arn:aws:s3:::${aws:username}-tfplan-x/pr/*"
	role_07_set(role_07_messages([{"Effect": "Allow", "Action": "s3:PutObject", "Resource": var}])) == role_07_expected(var, fixture.all_service_buckets, "s3:putobject")
	role_07_set(role_07_messages([{"Effect": "Allow", "Action": "s3:PutObject", "Resource": "arn:aws:s3:::tabp-admin-tfplan-${aws:PrincipalAccount}-ap-northeast-1-an/pr/*"}])) == set()
}

# Resource の配列は、正しい key が混ざっていても要素ごとに見る。
test_violation_put_object_resource_array if {
	valid := sprintf("%s/pr/*", [plan_bucket])
	every resources in [
		[valid, "arn:aws:s3:::${aws:username}-tfplan-x/pr/*"],
		[valid, "*"],
		[valid, 5],
		["*", valid],
	] {
		s := {"Effect": "Allow", "Action": "s3:PutObject", "Resource": resources}
		msgs := p.deny with input as with_role([s], []) with data.policy_plan.deployment_identity as decl
		{substring(m, 0, 14) | some m in msgs} - {"[PLAN-ROLE-07]"} == {"[PLAN-ROLE-03]"}
	}
	every c in [
		{"resources": [valid, "*"], "reaching": "*"},
		{"resources": ["*", valid], "reaching": "*"},
		{"resources": [valid, "arn:aws:s3:::${aws:username}-tfplan-x/pr/*"], "reaching": "arn:aws:s3:::${aws:username}-tfplan-x/pr/*"},
		{"resources": ["arn:aws:s3:::${aws:username}-tfplan-x/pr/*", valid], "reaching": "arn:aws:s3:::${aws:username}-tfplan-x/pr/*"},
	] {
		role_07_set(role_07_messages([{"Effect": "Allow", "Action": "s3:PutObject", "Resource": c.resources}])) == role_07_expected(c.reaching, fixture.all_service_buckets, "s3:putobject")
	}
	every resources in [[valid, 5], [5, valid], [valid, sprintf("%s/branch/*", [plan_bucket])]] {
		role_07_set(role_07_messages([{"Effect": "Allow", "Action": "s3:PutObject", "Resource": resources}])) == set()
	}
}

read_decl(actions) := {"plan_role": object.union(decl.plan_role, {"read_actions": actions})}

test_pass_declared_read_action if {
	every allowed in ["budgets:ViewBudget", "BUDGETS:VIEWBUDGET", ["budgets:ViewBudget", "budgets:ListTagsForResource"]] {
		count(p.deny) == 0 with input as with_role([fixture.allow(allowed), write_output], []) with data.policy_plan.deployment_identity as read_decl(["budgets:ViewBudget"])
	}
}

test_violation_undeclared_read_action if {
	every d in [decl, read_decl([]), read_decl(["budgets:ViewBudget"])] {
		msgs := p.deny with input as with_role([fixture.allow(["budgets:ViewBudget", "budgets:ViewBudgetAction"]), write_output], []) with data.policy_plan.deployment_identity as d
		some m in msgs
		startswith(m, "[PLAN-ROLE-02]")
		contains(m, "budgets:viewbudgetaction")
	}
}

test_violation_read_actions_not_array if {
	every actions in ["budgets:ViewBudget", {"a": "budgets:ViewBudget"}, null] {
		msgs := p.deny with input as with_role([fixture.allow("budgets:ViewBudget"), write_output], []) with data.policy_plan.deployment_identity as read_decl(actions)
		fixture.has("[PLAN-ROLE-00] data.policy_plan.deployment_identity.plan_role.read_actions が配列ではありません", msgs)
		fixture.has("[PLAN-ROLE-02]", msgs)
	}
}

test_violation_read_actions_malformed if {
	every x in [5, "", "budgets", "budgets:", ":ViewBudget", "budgets:View*", "*:ViewBudget", "budgets:View?udget", "budgets:ViewBudget:x", "budgets: ViewBudget"] {
		msgs := p.deny with input as with_role([fixture.allow("budgets:ViewBudget"), write_output], []) with data.policy_plan.deployment_identity as read_decl(["budgets:ViewBudget", x])
		fixture.has(sprintf("[PLAN-ROLE-00] data.policy_plan.deployment_identity.plan_role.read_actions の %v が、wildcard を含まない", [x]), msgs)
	}
}

test_violation_read_actions_verb_not_allowed if {
	every x in ["iam:AttachRolePolicy", "kms:Decrypt", "budgets:ModifyBudget", "budgets:ExecuteBudgetAction", "ce:CreateAnomalyMonitor", "ce:TagResource", "s3:GetObject", "BUDGETS:MODIFYBUDGET", "budgets:XView", "iam:XSimulate"] {
		msgs := p.deny with input as with_role([fixture.allow(x), write_output], []) with data.policy_plan.deployment_identity as read_decl([x])
		fixture.has(sprintf("[PLAN-ROLE-00] data.policy_plan.deployment_identity.plan_role.read_actions の %s の動詞が", [x]), msgs)
		not lower(x) in p.declared_reads with data.policy_plan.deployment_identity as read_decl([x])
	}
	every x in ["iam:AttachRolePolicy", "kms:Decrypt", "budgets:ModifyBudget"] {
		msgs := p.deny with input as with_role([fixture.allow(x), write_output], []) with data.policy_plan.deployment_identity as read_decl([x])
		fixture.has(sprintf("[PLAN-ROLE-02] p.json: plan の role の Allow に変更系の Action %s があります", [lower(x)]), msgs)
	}
}

test_pass_declared_view_verb if {
	every x in ["budgets:ViewBudget", "BUDGETS:VIEWBUDGET", "budgets:viewbudget", "aws-portal:ViewBilling", "budgets:ViewUpdateHistory", "budgets:ViewDeleteMarker"] {
		count(p.deny) == 0 with input as with_role([fixture.allow(x), write_output], []) with data.policy_plan.deployment_identity as read_decl([x]) with p.plan_reads as reads_for([x])
		lower(x) in p.declared_reads with data.policy_plan.deployment_identity as read_decl([x])
	}
}

test_pass_declared_simulate_verb if {
	every x in ["iam:SimulateCustomPolicy", "IAM:SIMULATECUSTOMPOLICY", "iam:simulatecustompolicy"] {
		count(p.deny) == 0 with input as with_role([fixture.allow(x), write_output], []) with data.policy_plan.deployment_identity as read_decl([x]) with p.plan_reads as reads_for([x])
		lower(x) in p.declared_reads with data.policy_plan.deployment_identity as read_decl([x])
	}
}

test_violation_undeclared_simulate_action if {
	msgs := p.deny with input as with_role([fixture.allow("iam:SimulateCustomPolicy"), write_output], []) with data.policy_plan.deployment_identity as read_decl([])
	fixture.has("[PLAN-ROLE-02] p.json: plan の role の Allow に変更系の Action iam:simulatecustompolicy があります", msgs)
}

# with の data は decl.json と合わさってキーを消せないので、cfg を置き換える。
test_violation_read_actions_missing if {
	msgs := p.deny with input as with_role([fixture.allow("budgets:ViewBudget"), write_output], []) with p.cfg as object.remove(decl.plan_role, ["read_actions"])
	fixture.has("[PLAN-ROLE-02] p.json: plan の role の Allow に変更系の Action budgets:viewbudget があります", msgs)
	not fixture.has("[PLAN-ROLE-00] data.policy_plan.deployment_identity.plan_role.read_actions が配列ではありません", msgs)
}

test_violation_read_actions_non_string if {
	every x in [null, true, ["a"], {"a": 1}] {
		msgs := p.deny with input as with_role([fixture.allow("budgets:ViewBudget"), write_output], []) with data.policy_plan.deployment_identity as read_decl(["budgets:ViewBudget", x])
		fixture.has(sprintf("[PLAN-ROLE-00] data.policy_plan.deployment_identity.plan_role.read_actions の %v が、wildcard を含まない", [x]), msgs)
	}
}

test_violation_read_actions_unused if {
	every statements in [[write_output], [fixture.allow("budgets:ListTagsForResource"), write_output], [{"Effect": "Deny", "Action": "budgets:ViewBudget", "Resource": "*"}, write_output]] {
		msgs := p.deny with input as with_role(statements, []) with data.policy_plan.deployment_identity as read_decl(["budgets:ViewBudget"])
		fixture.has("[PLAN-ROLE-00] data.policy_plan.deployment_identity.plan_role.read_actions の budgets:ViewBudget は、plan の role の Allow で使われていません", msgs)
	}
}

# --- plan の role に付けてよい customer managed policy（deployment-identity/ADR-0201 決定17）---

read_policy_address := "module.x.aws_iam_policy.workload_read"

read_policy_arn := "arn:aws:iam::123456789012:policy/ci-apply-workload-read"

managed_decl := {"plan_role": object.union(decl.plan_role, {"managed_policies": [read_policy_address]})}

read_policy(statements) := object.union(doc_of(statements), {"change": {"after": object.union(doc_of(statements).change.after, {"name": "ci-apply-workload-read", "arn": read_policy_arn})}})

doc_of(statements) := fixture.doc("aws_iam_policy", read_policy_address, "policy", {"Statement": statements})

read_attachment := rc("aws_iam_role_policy_attachment", "module.x.aws_iam_role_policy_attachment.plan_workload_read", {"role": "ci-plan", "policy_arn": read_policy_arn})

attached_exclusive := rc("aws_iam_role_policy_attachments_exclusive", attachments_exclusive.address, {"role_name": "ci-plan", "policy_arns": [read_policy_arn]})

with_managed(statements, others) := svc_plan(array.concat([role, policies_exclusive, attached_exclusive, plan_policy([write_output]), read_policy(statements), read_attachment], others))

test_pass_declared_managed_policy if {
	count(p.deny) == 0 with input as with_managed([fixture.allow(["sns:GetTopicAttributes", "config:DescribeDeliveryChannels"])], []) with data.policy_plan.deployment_identity as managed_decl
}

test_violation_write_in_managed_policy if {
	fixture.has("[PLAN-ROLE-02] p.json: plan の role の Allow に変更系の Action config:putdeliverychannel", p.deny) with input as with_managed([fixture.allow("config:PutDeliveryChannel")], []) with data.policy_plan.deployment_identity as managed_decl
}

# 宣言した policy の文が allows に入らないと、PLAN-ROLE-02 は付いた policy を見ずに緑になる。
test_violation_not_action_in_managed_policy if {
	s := {"Effect": "Allow", "NotAction": "s3:GetObject", "Resource": "*"}
	fixture.has("[PLAN-ROLE-01]", p.deny) with input as with_managed([s], []) with data.policy_plan.deployment_identity as managed_decl
}

test_violation_managed_policy_missing if {
	plan := svc_plan([role, policies_exclusive, attached_exclusive, plan_policy([write_output]), read_attachment])
	fixture.has(sprintf("[PLAN-ROLE-00] plan の role に付ける policy %s が入力にないか", [read_policy_address]), p.deny) with input as plan with data.policy_plan.deployment_identity as managed_decl
}

test_violation_managed_policy_arn_unknown if {
	unknown := json.patch(read_policy([fixture.allow("s3:GetObject")]), [{"op": "remove", "path": "/change/after/arn"}, {"op": "add", "path": "/change/after_unknown/arn", "value": true}])
	plan := svc_plan([role, policies_exclusive, attached_exclusive, plan_policy([write_output]), unknown, read_attachment])
	fixture.has(sprintf("[PLAN-ROLE-00] plan の role に付ける policy %s が入力にないか、ARN が plan で決まっていません", [read_policy_address]), p.deny) with input as plan with data.policy_plan.deployment_identity as managed_decl
}

test_violation_managed_policies_malformed if {
	every bad in ["x", [""], [1]] {
		fixture.has("[PLAN-ROLE-00] data.policy_plan.deployment_identity.plan_role.managed_policies が", p.deny) with input as with_role([write_output], []) with data.policy_plan.deployment_identity as {"plan_role": object.union(decl.plan_role, {"managed_policies": bad})}
	}
}

test_violation_attachment_policy_arn_unknown if {
	unknown := json.patch(read_attachment, [{"op": "remove", "path": "/change/after/policy_arn"}, {"op": "add", "path": "/change/after_unknown/policy_arn", "value": true}])
	plan := svc_plan([role, policies_exclusive, attached_exclusive, plan_policy([write_output]), read_policy([fixture.allow("s3:GetObject")]), unknown])
	fixture.has(sprintf("[PLAN-ROLE-04] p.json: %s の policy_arn を plan で読めません", [read_attachment.address]), p.deny) with input as plan with data.policy_plan.deployment_identity as managed_decl
}

test_violation_exclusive_without_managed_policy if {
	fixture.has(sprintf("[PLAN-ROLE-04] p.json: %s の policy_arns が [%q] ではありません", [attachments_exclusive.address, read_policy_arn]), p.deny) with input as svc_plan([role, policies_exclusive, attachments_exclusive, plan_policy([write_output]), read_policy([fixture.allow("s3:GetObject")]), read_attachment]) with data.policy_plan.deployment_identity as managed_decl
}

test_violation_other_policy_attached_beside_managed if {
	admin := rc("aws_iam_role_policy_attachment", "module.x.aws_iam_role_policy_attachment.admin", {"role": "ci-plan", "policy_arn": "arn:aws:iam::aws:policy/AdministratorAccess"})
	fixture.has(sprintf("[PLAN-ROLE-04] p.json: %s が plan の role に付ける policy が", [admin.address]), p.deny) with input as with_managed([fixture.allow("s3:GetObject")], [admin]) with data.policy_plan.deployment_identity as managed_decl
}

# 宣言した policy の ARN が決まらないとき、policy_arn の無い attachment を一致と数えない。
test_violation_attachment_without_policy_arn_while_managed_arn_unknown if {
	unknown := json.patch(read_policy([fixture.allow("s3:GetObject")]), [{"op": "remove", "path": "/change/after/arn"}, {"op": "add", "path": "/change/after_unknown/arn", "value": true}])
	bare := json.patch(read_attachment, [{"op": "remove", "path": "/change/after/policy_arn"}])
	plan := svc_plan([role, policies_exclusive, attached_exclusive, plan_policy([write_output]), unknown, bare])
	fixture.has(sprintf("[PLAN-ROLE-04] p.json: %s が plan の role に付ける policy が", [read_attachment.address]), p.deny) with input as plan with data.policy_plan.deployment_identity as managed_decl
}

# 変更系の名前の Action のうち、メンバーの立ち上げの読み取りの role の引き受けだけを通す。
test_pass_bootstrap_read_assume if {
	s := {"Effect": "Allow", "Action": "sts:AssumeRole", "Resource": ["arn:aws:iam::111111111111:role/bootstrap/tabp-bootstrap-read"]}
	not fixture.has("[PLAN-ROLE-02]", p.deny) with input as with_role([s], []) with data.policy_plan.deployment_identity as decl
}

test_violation_assume_other_than_bootstrap_read if {
	every resources in [
		["arn:aws:iam::111111111111:role/OrganizationAccountAccessRole"],
		["arn:aws:iam::111111111111:role/bootstrap/tabp-bootstrap-read", "arn:aws:iam::111111111111:role/OrganizationAccountAccessRole"],
		["arn:aws:iam::*:role/bootstrap/tabp-bootstrap-read"],
		"*",
		[],
	] {
		s := {"Effect": "Allow", "Action": "sts:AssumeRole", "Resource": resources}
		fixture.has("[PLAN-ROLE-02] p.json: plan の role の Allow に変更系の Action sts:assumerole があります", p.deny) with input as with_role([s], []) with data.policy_plan.deployment_identity as decl
	}
}

test_violation_bootstrap_read_assume_does_not_exempt_other_actions if {
	s := {"Effect": "Allow", "Action": ["sts:AssumeRole", "iam:PassRole"], "Resource": ["arn:aws:iam::111111111111:role/bootstrap/tabp-bootstrap-read"]}
	msgs := p.deny with input as with_role([s], []) with data.policy_plan.deployment_identity as decl
	fixture.has("[PLAN-ROLE-02] p.json: plan の role の Allow に変更系の Action iam:passrole があります", msgs)
	not fixture.has("[PLAN-ROLE-02] p.json: plan の role の Allow に変更系の Action sts:assumerole があります", msgs)
}

test_violation_bootstrap_read_assume_not_action if {
	s := {"Effect": "Allow", "NotAction": "s3:*", "Resource": ["arn:aws:iam::111111111111:role/bootstrap/tabp-bootstrap-read"]}
	fixture.has("[PLAN-ROLE-01]", p.deny) with input as with_role([s], []) with data.policy_plan.deployment_identity as decl
}

# --- env を限った policy（deployment_identity.env_only_policies。deployment-identity/ADR-0201 決定17）---

security_read_address := "module.x.aws_iam_policy.security_tooling_read[0]"

security_read_arn := "arn:aws:iam::123456789012:policy/ci-apply-security-tooling-read"

security_decl := {
	"plan_role": object.union(decl.plan_role, {"managed_policies": [read_policy_address, security_read_address]}),
	"env_only_policies": {"security": [security_read_address]},
}

security_read := rc("aws_iam_policy", security_read_address, {"name": "ci-apply-security-tooling-read", "arn": security_read_arn, "policy": json.marshal({"Statement": [fixture.allow("cloudtrail:DescribeTrails")]})})

security_read_attachment := rc("aws_iam_role_policy_attachment", "module.x.aws_iam_role_policy_attachment.plan_security_tooling_read[0]", {"role": "ci-plan", "policy_arn": security_read_arn})

with_security(arns, others) := svc_plan(array.concat([role, policies_exclusive, rc("aws_iam_role_policy_attachments_exclusive", attachments_exclusive.address, {"role_name": "ci-plan", "policy_arns": arns}), plan_policy([write_output]), read_policy([fixture.allow("s3:GetObject")]), read_attachment], others))

test_pass_env_limited_policy_only_in_its_env if {
	count(p.deny) == 0 with input as with_security([read_policy_arn, security_read_arn], [security_read, security_read_attachment]) with data.policy_plan.deployment_identity as security_decl with data.plan.lib.instance_env as "security"
	every env in [null, "log-archive"] {
		count(p.deny) == 0 with input as with_security([read_policy_arn], []) with data.policy_plan.deployment_identity as security_decl with data.plan.lib.instance_env as env
	}
}

test_violation_env_limited_policy_missing_in_its_env if {
	msgs := p.deny with input as with_security([read_policy_arn], []) with data.policy_plan.deployment_identity as security_decl with data.plan.lib.instance_env as "security"
	fixture.has(sprintf("[PLAN-ROLE-00] plan の role に付ける policy %s が入力にないか", [security_read_address]), msgs)
}

test_violation_env_limited_policy_attached_outside_its_env if {
	every env in [null, "log-archive"] {
		msgs := p.deny with input as with_security([read_policy_arn, security_read_arn], [security_read, security_read_attachment]) with data.policy_plan.deployment_identity as security_decl with data.plan.lib.instance_env as env
		fixture.has(sprintf("[PLAN-ROLE-04] p.json: %s が plan の role に付ける policy が", [security_read_attachment.address]), msgs)
	}
}

plan_role_06(action) := sprintf("[PLAN-ROLE-06] p.json: plan の role の Allow の Action %s が、data.policy_plan.deployment_identity_plan_reads.policies のどの宣言にもありません", [action])

# 宣言の和集合の外の Action は、読み取りの動詞でも落ちる。宣言の Action は大文字小文字を問わずに当たる。
test_violation_action_outside_plan_reads if {
	msgs := p.deny with input as with_role([fixture.allow(["logs:GetLogEvents", "s3:GetObject"]), write_output], []) with data.policy_plan.deployment_identity as decl with p.plan_reads as reads_for(["S3:GETOBJECT"])
	fixture.has(plan_role_06("logs:getlogevents"), msgs)
	not fixture.has(plan_role_06("s3:getobject"), msgs)
	not fixture.has(plan_role_06("s3:putobject"), msgs)
}

# 宣言が無いか形が違えば、和集合は空で、どの Action も落ちる。1つの要素の形が違うだけでも、ほかの要素の Action も使わない。
test_violation_plan_reads_missing if {
	every d in [
		{}, "none", {"a": "none"}, {"a": []}, {"a": ["none"]},
		{"a": [{"roots": ["r"], "actions": [1]}]},
		{"a": [{"actions": ["s3:GetObject", "s3:PutObject"]}]},
		{"a": [{"roots": [], "actions": ["s3:GetObject", "s3:PutObject"]}]},
		{"a": [{"roots": ["r"], "actions": "s3:GetObject"}]},
		{"a": [{"roots": ["r"], "actions": ["s3:GetObject", "s3:PutObject"], "extra": 1}]},
		{"a": [{"roots": ["r"], "actions": ["s3:GetObject", "s3:PutObject"]}], "b": [{"roots": ["r"], "actions": [1]}]},
		{"a": [{"roots": ["other"], "actions": ["s3:GetObject", "s3:PutObject"]}]},
		{"a": [{"roots": ["r", "r"], "actions": ["s3:GetObject", "s3:PutObject"]}]},
		{"a": [{"roots": ["r"], "actions": ["s3:GetObject", "s3:PutObject", "s3:GETOBJECT"]}]},
		{"a": [{"roots": ["r"], "actions": ["s3:Get*", "s3:PutObject"]}]},
		{"a": [{"roots": ["r"], "actions": ["s3:GetObject"]}, {"roots": ["r"], "actions": ["s3:PutObject"]}]},
	] {
		msgs := p.deny with input as with_role([fixture.allow("s3:GetObject"), write_output], []) with data.policy_plan.deployment_identity as decl with p.plan_reads as {"roots": ["r"], "policies": d}
		fixture.has(plan_role_06("s3:getobject"), msgs)
		fixture.has(plan_role_06("s3:putobject"), msgs)
	}
}

# 付いた managed policy の Action も、同じ和集合で見る。
test_violation_managed_policy_action_outside_plan_reads if {
	msgs := p.deny with input as with_managed([fixture.allow("secretsmanager:GetSecretValue")], []) with data.policy_plan.deployment_identity as managed_decl with p.plan_reads as reads_for([])
	fixture.has(plan_role_06("secretsmanager:getsecretvalue"), msgs)
}

# 立ち上げの読み取りの role の引き受けは、宣言の和集合の外でも PLAN-ROLE-06 で落とさない（形は PLAN-ASSUME-01 が見る）。別の role は落とす。
test_plan_role_06_bootstrap_read_assume if {
	assume := {"Effect": "Allow", "Action": "sts:AssumeRole", "Resource": "arn:aws:iam::333333333333:role/bootstrap/tabp-bootstrap-read"}
	not fixture.has(plan_role_06("sts:assumerole"), p.deny) with input as with_role([assume, write_output], []) with data.policy_plan.deployment_identity as decl with p.plan_reads as reads_for([])
	other := object.union(assume, {"Resource": "arn:aws:iam::333333333333:role/OrganizationAccountAccessRole"})
	fixture.has(plan_role_06("sts:assumerole"), p.deny) with input as with_role([other, write_output], []) with data.policy_plan.deployment_identity as decl with p.plan_reads as reads_for([])
}

# 宣言のキーが無ければ、実際の取得の経路（data.policy_plan）でも和集合は空になる。
test_plan_role_06_missing_declaration if {
	d := object.remove(data.policy_plan, ["deployment_identity_plan_reads"])
	msgs := p.deny with input as with_role([fixture.allow("s3:GetObject"), write_output], []) with data.policy_plan as object.union(d, {"deployment_identity": decl})
	fixture.has(plan_role_06("s3:getobject"), msgs)
	fixture.has(plan_role_06("s3:putobject"), msgs)
}

# 有効な policies のまま、トップの roots が欠ける・空・重なると、和集合は空になる。
test_plan_role_06_invalid_root_list if {
	good := reads_for(["s3:GetObject"])
	every r in [object.remove(good, ["roots"]), object.union(good, {"roots": []}), object.union(good, {"roots": ["env-admin-identity", "env-admin-identity"]})] {
		p.declared_plan_actions == set() with p.plan_reads as r
		msgs := p.deny with input as with_role([fixture.allow("s3:GetObject"), write_output], []) with data.policy_plan.deployment_identity as decl with p.plan_reads as r
		fixture.has(plan_role_06("s3:getobject"), msgs)
		fixture.has(plan_role_06("s3:putobject"), msgs)
	}
}

# 和集合は、複数の address と root ごとの要素から作る。
test_pass_plan_reads_union_across_policy_addresses_and_roots if {
	r := {"roots": ["a", "b"], "policies": {
		"x": [{"roots": ["a"], "actions": ["s3:GetObject"]}, {"roots": ["b"], "actions": ["iam:GetRole"]}],
		"y": [{"roots": ["a", "b"], "actions": ["s3:PutObject", "SNS:GetTopicAttributes"]}],
	}}
	p.declared_plan_actions == set() with p.plan_reads as r
	s := {"roots": ["a", "b"], "policies": object.union(r.policies, {"y": [{"roots": ["a", "b"], "actions": ["s3:PutObject", "sns:GetTopicAttributes"]}]})}
	# sample:replace-begin
	p.declared_plan_actions == {"s3:getobject", "iam:getrole", "s3:putobject", "sns:gettopicattributes"} with p.plan_reads as s with data.plan.lib.sample_plan_read_action_set as set()
	# sample:replace-with
	# = p.declared_plan_actions == {"s3:getobject", "iam:getrole", "s3:putobject", "sns:gettopicattributes"} with p.plan_reads as s
	# sample:replace-end
}

# 引き受けの例外は、Resource がすべて立ち上げの読み取りの role のときだけ（立ち上げの中のアカウントごとの ARN を1文に並べる）。
# 混在はどちらの順でも、空も落ちる。適合側は Allow が2件で deny 0件。
test_plan_role_06_bootstrap_requires_all_resources if {
	ok := {"Effect": "Allow", "Action": "sts:AssumeRole", "Resource": ["arn:aws:iam::333333333333:role/bootstrap/tabp-bootstrap-read", "arn:aws:iam::444444444444:role/bootstrap/tabp-bootstrap-read"]}
	count(p.allows) == 2 with input as with_role([ok, write_output], []) with data.policy_plan.deployment_identity as decl with p.plan_reads as reads_for([])
	not fixture.has(plan_role_06("sts:assumerole"), p.deny) with input as with_role([ok, write_output], []) with data.policy_plan.deployment_identity as decl with p.plan_reads as reads_for([])
	every r in [
		["arn:aws:iam::333333333333:role/bootstrap/tabp-bootstrap-read", "arn:aws:iam::333333333333:role/other"],
		["arn:aws:iam::333333333333:role/other", "arn:aws:iam::333333333333:role/bootstrap/tabp-bootstrap-read"],
		[],
	] {
		bad := object.union(ok, {"Resource": r})
		fixture.has(plan_role_06("sts:assumerole"), p.deny) with input as with_role([bad, write_output], []) with data.policy_plan.deployment_identity as decl with p.plan_reads as reads_for([])
	}
}

# sample:begin
# サンプルだけが足す Action（lib.sample_plan_read_actions）も和集合に入る。宣言の形が崩れていれば、それも使わない。
test_plan_role_06_sample_actions if {
	sample := {"securityhub:getenabledstandards"}
	"securityhub:getenabledstandards" in p.declared_plan_actions with p.plan_reads as reads_for([]) with data.plan.lib.sample_plan_read_action_set as sample
	p.declared_plan_actions == set() with p.plan_reads as {"roots": [], "policies": {}} with data.plan.lib.sample_plan_read_action_set as sample
}
# sample:end

# --- 払い出した Bucket の object（state-backend/ADR-0002 決定4）---

role_07 := "[PLAN-ROLE-07] p.json: plan の role の Allow が、払い出した Bucket "

role_07_messages(statements) := msgs if {
	msgs := p.deny with input as with_role(statements, []) with data.policy_plan.deployment_identity as decl
}

role_07_set(msgs) := {m | some m in msgs; startswith(m, "[PLAN-ROLE-07]")}

role_07_expected(resource, buckets, action) := {sprintf("%s%s の object に当たりうる Resource %s に、s3 の object の操作 %s を許しています（state-backend/ADR-0002 決定4）", [role_07, fixture.service_bucket_arn(m), resource, action]) | some m in buckets}

# 欄を補う前の元の Resource を名指し、wildcard が複数の Bucket に当たれば、そのすべてを報告する。
test_violation_object_access_to_provisioned_bucket if {
	every r, buckets in fixture.service_object_reaches {
		role_07_set(role_07_messages([{"Effect": "Allow", "Action": "s3:GetObject", "Resource": r}, write_output])) == role_07_expected(r, buckets, "s3:getobject")
	}
	every a in fixture.service_object_actions {
		role_07_set(role_07_messages([{"Effect": "Allow", "Action": a, "Resource": "arn:aws:s3:::tabp-svc-*"}, write_output])) == role_07_expected("arn:aws:s3:::tabp-svc-*", fixture.all_service_buckets, lower(a))
	}
}

test_violation_object_access_names_bucket_resource_and_action if {
	r := "arn:aws:s3:::tabp-svc-dev-tfstate-123456789012-ap-northeast-1-an/workload/terraform.tfstate"
	msgs := role_07_messages([{"Effect": "Allow", "Action": ["s3:ListBucket", "s3:GetObject"], "Resource": r}, write_output])
	fixture.has(sprintf("%sarn:aws:s3:::tabp-svc-dev-tfstate-123456789012-ap-northeast-1-an の object に当たりうる Resource %s に、s3 の object の操作 s3:getobject を許しています", [role_07, r]), msgs)
	count([m | some m in msgs; startswith(m, role_07)]) == 1
}

test_violation_object_access_in_managed_policy if {
	msgs := p.deny with input as with_managed([{"Effect": "Allow", "Action": "s3:GetObject", "Resource": "arn:aws:s3:::*"}], []) with data.policy_plan.deployment_identity as managed_decl
	fixture.has(role_07, msgs)
}

# NotResource は、払い出した Bucket の object のすべてを除くときだけ当たらない。NotAction は S3 のすべてを除くときだけ当たらない。
test_violation_object_access_through_not_resource_and_not_action if {
	every s in [
		{"Effect": "Allow", "Action": "s3:GetObject", "NotResource": "arn:aws:s3:::tabp-admin-*"},
		{"Effect": "Allow", "Action": "s3:GetObject", "NotResource": "arn:aws:s3:::${aws:PrincipalTag/b}*"},
		{"Effect": "Allow", "NotAction": "iam:*", "Resource": "arn:aws:s3:::*"},
		{"Effect": "Allow", "NotAction": ["s3:Get*", "s3:Put*"], "Resource": "arn:aws:s3:::*"},
	] {
		fixture.has(role_07, role_07_messages([s, write_output]))
	}
	partial := ["arn:aws:s3:::tabp-svc-dev-tfstate-*", "arn:aws:s3:::tabp-svc-dev-tfplan-*"]
	role_07_set(role_07_messages([{"Effect": "Allow", "Action": "s3:GetObject", "NotResource": partial}, write_output])) == role_07_expected(sprintf("NotResource %v", [partial]), ["apply_output"], "s3:getobject")
}

test_pass_object_access_outside_provisioned_buckets if {
	every r in fixture.service_object_unreached_resources {
		msgs := role_07_messages([{"Effect": "Allow", "Action": "s3:GetObject", "Resource": r}, write_output])
		not fixture.has("[PLAN-ROLE-07]", msgs)
		not fixture.has("[PLAN-ROLE-00]", msgs)
	}
	every a in fixture.service_object_unrelated_actions {
		not fixture.has("[PLAN-ROLE-07]", role_07_messages([{"Effect": "Allow", "Action": a, "Resource": "arn:aws:s3:::*"}, write_output]))
	}
	every s in [
		{"Effect": "Deny", "Action": "s3:*", "Resource": "*"},
		{"Effect": "Allow", "Action": "s3:GetObject", "NotResource": "arn:aws:s3:::tabp-svc-*"},
		{"Effect": "Allow", "Action": "s3:GetObject", "NotResource": "*"},
		{"Effect": "Allow", "NotAction": "s3:*", "Resource": "*"},
		{"Effect": "Allow", "NotAction": "*", "Resource": "*"},
	] {
		not fixture.has("[PLAN-ROLE-07]", role_07_messages([s, write_output]))
	}
}

# 払い出しの module の Bucket の ARN は、宣言の正規の接頭辞のほかの払い出しの接頭辞（kms_key_policy.provisioned）からも読む。
test_violation_object_access_to_other_provisioned_prefix if {
	dev := {"address": "module.state_backend_dev.module.service_backend[0].module.s3.aws_s3_bucket.this", "type": "aws_s3_bucket", "change": {"actions": ["create"], "after": {"arn": "arn:aws:s3:::tabp-svc-dev-tfstate-444444444444-ap-northeast-1-an"}, "after_unknown": {}}}
	others := [b | some m, kind in {"plan_output": "tfplan", "apply_output": "tfapply"}; b := object.union(dev, {"address": sprintf("module.state_backend_dev.module.service_backend[0].module.%s.aws_s3_bucket.this", [m]), "change": {"after": {"arn": sprintf("arn:aws:s3:::tabp-svc-dev-%s-444444444444-ap-northeast-1-an", [kind])}}})]
	inp := fixture.plan(array.concat([role, policies_exclusive, attachments_exclusive, plan_policy([{"Effect": "Allow", "Action": "s3:GetObject", "Resource": "arn:aws:s3:::tabp-svc-dev-tfstate-444444444444-ap-northeast-1-an/x"}, write_output])], array.concat([dev], others)))
	msgs := p.deny with input as inp with data.policy_plan.deployment_identity as decl
	fixture.has(sprintf("%sarn:aws:s3:::tabp-svc-dev-tfstate-444444444444-ap-northeast-1-an の object", [role_07]), msgs)
	not fixture.has("[PLAN-ROLE-00]", msgs)
}

# 結合した入力に払い出した Bucket が無ければ、照らす対象が0件のまま緑にしない。メンバーの形の評価では求めない。
test_violation_no_provisioned_bucket_in_input if {
	inp := fixture.plan([role, policies_exclusive, attachments_exclusive, plan_policy([{"Effect": "Allow", "Action": "s3:GetObject", "Resource": "*"}, write_output])])
	msgs := p.deny with input as inp with data.policy_plan.deployment_identity as decl
	fixture.has("[PLAN-ROLE-00] 入力に払い出した Bucket がありません", msgs)
	not fixture.has("[PLAN-ROLE-07]", msgs)
	member := p.deny with input as inp with data.policy_plan.deployment_identity as decl with data.plan.lib.member_form as true
	not fixture.has("[PLAN-ROLE-00] 入力に払い出した Bucket がありません", member)
}

# 払い出しの宣言が入力の module に当たらなければ、Bucket が入力に在っても0件として落ちる。
test_violation_provisioned_declaration_misses_input if {
	msgs := p.deny with input as with_role([write_output], []) with data.policy_plan as object.union(fixture.policy_plan_provisioning({"module.other.module.service_backend.aws_kms_key.state": "state"}), {"deployment_identity": decl})
	fixture.has("[PLAN-ROLE-00] 入力に払い出した Bucket がありません", msgs)
}

# 払い出しの module が在るのに Bucket が欠けるか ARN を読めなければ、その Bucket を黙って対象から外さない。
test_violation_provisioned_bucket_unreadable if {
	state := fixture.service_bucket("s3", {"bucket": fixture.service_bucket_names.s3})
	unknown := object.union(state, {"change": {"after_unknown": {"arn": true}}})
	not_arn := fixture.service_bucket("s3", {"arn": fixture.service_bucket_names.s3})
	rest := [b | some b in fixture.service_buckets; not endswith(b.address, ".module.s3.aws_s3_bucket.this")]
	every buckets in [array.concat([unknown], rest), array.concat([not_arn], rest), rest] {
		inp := fixture.plan(array.concat([role, policies_exclusive, attachments_exclusive, plan_policy([write_output])], buckets))
		msgs := p.deny with input as inp with data.policy_plan.deployment_identity as decl
		fixture.has("[PLAN-ROLE-00] p.json: 払い出しの module の Bucket module.state_backend.module.service_backend[0].module.s3.aws_s3_bucket.this が同じファイルに無いか、ARN を plan で読めません", msgs)
	}
}

# after を持たない変更（削除だけのほか）も払い出しの module の instance と数え、ARN を読めなければ落とす。
test_violation_provisioned_bucket_without_after if {
	no_op := {"address": "module.state_backend.module.service_backend[0].module.s3.aws_s3_bucket.this", "type": "aws_s3_bucket", "change": {"actions": ["no-op"], "after": null, "after_unknown": {}}}
	every buckets in [[no_op], array.concat([no_op], [b | some b in fixture.service_buckets; not endswith(b.address, ".module.s3.aws_s3_bucket.this")])] {
		inp := fixture.plan(array.concat([role, policies_exclusive, attachments_exclusive, plan_policy([write_output])], buckets))
		msgs := p.deny with input as inp with data.policy_plan.deployment_identity as decl
		fixture.has("[PLAN-ROLE-00] p.json: 払い出しの module の Bucket module.state_backend.module.service_backend[0].module.s3.aws_s3_bucket.this が同じファイルに無いか、ARN を plan で読めません", msgs)
	}
}

# Bucket の module に index key が付いても、同じ Bucket と読む。
test_violation_object_access_to_bucket_module_with_index_key if {
	indexed := [object.union(b, {"address": regex.replace(b.address, `\.aws_s3_bucket\.this$`, `[0].aws_s3_bucket.this`)}) | some b in fixture.service_buckets]
	inp := fixture.plan(array.concat([role, policies_exclusive, attachments_exclusive, plan_policy([{"Effect": "Allow", "Action": "s3:GetObject", "Resource": "arn:aws:s3:::tabp-svc-dev-tfplan-123456789012-ap-northeast-1-an/x"}, write_output])], indexed))
	msgs := p.deny with input as inp with data.policy_plan.deployment_identity as decl
	fixture.has(role_07, msgs)
	not fixture.has("[PLAN-ROLE-00]", msgs)
}

# メンバーの形の評価し直しは、付け替える前の入力から求めた Bucket を lib.instance_service_bucket_arns で渡す。
test_violation_object_access_to_bucket_passed_from_combined_input if {
	s := {"Effect": "Allow", "Action": "s3:GetObject", "Resource": "arn:aws:s3:::tabp-svc-stg-tfstate-555555555555-ap-northeast-1-an/x"}
	inp := fixture.plan([role, policies_exclusive, attachments_exclusive, plan_policy([s, write_output])])
	msgs := p.deny with input as inp with data.policy_plan.deployment_identity as decl with data.plan.lib.member_form as true with data.plan.lib.instance_service_bucket_arns as {"arn:aws:s3:::tabp-svc-stg-tfstate-555555555555-ap-northeast-1-an"}
	fixture.has(sprintf("%sarn:aws:s3:::tabp-svc-stg-tfstate-555555555555-ap-northeast-1-an の object", [role_07]), msgs)
	not fixture.has(role_07, role_07_messages([s, write_output]))
}

# 欠けた Bucket の代わりを、別のファイルの同じ address からも、同じファイルの外側の module の別の index からも取らない。
test_violation_missing_bucket_not_filled_from_other_file_or_index if {
	missing := "module.state_backend.module.service_backend[0].module.s3.aws_s3_bucket.this"
	state := [b | some b in fixture.service_buckets; b.address == missing][0]
	rest := [b | some b in fixture.service_buckets; b.address != missing]
	identity := [role, policies_exclusive, attachments_exclusive, plan_policy([write_output])]
	other_file := [
		{"path": "p.json", "contents": {"plan_format_version": "1.2", "resource_changes": array.concat(identity, rest)}},
		{"path": "q.json", "contents": {"plan_format_version": "1.2", "resource_changes": [state]}},
	]
	other_index := fixture.plan(array.concat(identity, array.concat(rest, [object.union(state, {"address": "module.state_backend.module.service_backend[1].module.s3.aws_s3_bucket.this"})])))
	every inp in [other_file, other_index] {
		msgs := p.deny with input as inp with data.policy_plan.deployment_identity as decl
		fixture.has(sprintf("[PLAN-ROLE-00] p.json: 払い出しの module の Bucket %s が同じファイルに無いか、ARN を plan で読めません", [missing]), msgs)
	}
}

# メンバーの形の評価し直しでも、払い出しの module が在るのに Bucket が欠けるか ARN を読めなければ落とす（0件の 00 だけを外す）。
test_violation_member_form_provisioned_bucket_unreadable if {
	unknown := object.union(fixture.service_bucket("s3", {"bucket": fixture.service_bucket_names.s3}), {"change": {"after_unknown": {"arn": true}}})
	rest := [b | some b in fixture.service_buckets; not endswith(b.address, ".module.s3.aws_s3_bucket.this")]
	every buckets in [array.concat([unknown], rest), rest] {
		inp := fixture.plan(array.concat([role, policies_exclusive, attachments_exclusive, plan_policy([write_output])], buckets))
		msgs := p.deny with input as inp with data.policy_plan.deployment_identity as decl with data.plan.lib.member_form as true
		fixture.has("[PLAN-ROLE-00] p.json: 払い出しの module の Bucket module.state_backend.module.service_backend[0].module.s3.aws_s3_bucket.this が同じファイルに無いか、ARN を plan で読めません", msgs)
	}
}

# 削除だけの変更は払い出しの module の instance を作らない。
test_pass_delete_only_change_is_not_a_provisioned_instance if {
	deleted := {"address": "module.state_backend.module.service_backend[1].module.s3.aws_s3_bucket.this", "type": "aws_s3_bucket", "change": {"actions": ["delete"], "after": null, "after_unknown": {}}}
	msgs := p.deny with input as with_role([write_output], [deleted]) with data.policy_plan.deployment_identity as decl
	not fixture.has("[PLAN-ROLE-00]", msgs)
	not fixture.has("[PLAN-ROLE-07]", msgs)
}
