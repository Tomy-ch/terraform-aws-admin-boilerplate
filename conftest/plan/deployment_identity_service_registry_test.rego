package plan.deployment_identity_service_registry_test

import data.plan.deployment_identity_service_registry as p
import data.plan.fixture

repo := "arn:aws:ecr:ap-northeast-1:111111111111:repository/acmesvc-dev/*"

req := {"aws:RequestTag/tabp:registry-owner": "acmesvc"}

res := {"ecr:ResourceTag/tabp:registry-owner": "acmesvc"}

read := {"Sid": "ReadServiceRepositories", "Effect": "Allow", "Action": ["ecr:DescribeRepositories", "ecr:ListTagsForResource"], "Resource": repo, "Condition": {"StringEquals": res}}

create := {"Sid": "CreateServiceRepositories", "Effect": "Allow", "Action": "ecr:CreateRepository", "Resource": repo, "Condition": {"StringEquals": req}}

tag := {"Sid": "TagServiceRepositories", "Effect": "Allow", "Action": "ecr:TagResource", "Resource": repo, "Condition": {"StringEquals": object.union(req, res)}}

manage := {"Sid": "ManageServiceRepositories", "Effect": "Allow", "Action": ["ecr:PutLifecyclePolicy", "ecr:SetRepositoryPolicy"], "Resource": repo, "Condition": {"StringEquals": res}}

resource_role := "module.deployment_identity_dev.module.github_oidc.aws_iam_role_policy.service[\"resource\"]"

resource_boundary := "module.deployment_identity_dev.module.github_oidc.aws_iam_policy.service_boundary[\"resource\"]"

plan_role := "module.deployment_identity_dev.module.github_oidc.aws_iam_role_policy.service[\"plan\"]"

doc(address, statements) := fixture.doc(
	{true: "aws_iam_policy", false: "aws_iam_role_policy"}[contains(address, "aws_iam_policy.")],
	address, "policy", {"Statement": statements},
)

good := [doc(resource_role, [read, create, tag, manage]), doc(resource_boundary, [read, create, tag, manage]), doc(plan_role, [read])]

msgs(docs) := result if {
	result := p.deny with input as fixture.plan(docs)
}

ids(ms, id) := {m | some m in ms; startswith(m, id)}

test_pass_owned_statements if {
	count(msgs(good)) == 0
}

# 本リポジトリの role と、サービス基盤のほかの role（backend・unlock）は見ない。
test_pass_other_addresses if {
	other := doc("module.deployment_identity_dev.module.github_oidc.aws_iam_role_policy.this[\"apply\"]", [object.remove(read, ["Condition"])])
	backend := doc("module.deployment_identity_dev.module.github_oidc.aws_iam_role_policy.service[\"backend\"]", [object.remove(read, ["Condition"])])
	count(msgs(array.concat(good, [other, backend]))) == 0
}

test_violation_unconditioned_read_and_manage if {
	every s in [object.remove(read, ["Condition"]), object.remove(manage, ["Condition"])] {
		count(ids(msgs([doc(resource_role, [s, create, tag]), doc(plan_role, [read])]), "[PLAN-SRG-01]")) == 1
	}
	count(ids(msgs([doc(resource_role, [create, tag]), doc(plan_role, [object.remove(read, ["Condition"])])]), "[PLAN-SRG-01]")) == 1
}

test_violation_wrong_condition_keys if {
	every s in [
		json.patch(read, [{"op": "replace", "path": "/Condition/StringEquals", "value": req}]),
		json.patch(read, [{"op": "replace", "path": "/Condition/StringEquals", "value": {"ecr:ResourceTag/tabp:usecase": "acmesvc"}}]),
		json.patch(read, [{"op": "replace", "path": "/Condition/StringEquals", "value": {"ecr:ResourceTag/tabp:registry-owner": ""}}]),
		json.patch(read, [{"op": "replace", "path": "/Condition", "value": {"StringLike": res}}]),
	] {
		count(ids(msgs([doc(resource_role, [s, create, tag])]), "[PLAN-SRG-01]")) == 1
	}
}

test_violation_create_without_request_pair if {
	every s in [object.remove(create, ["Condition"]), json.patch(create, [{"op": "replace", "path": "/Condition/StringEquals", "value": res}])] {
		count(ids(msgs([doc(resource_role, [s, tag])]), "[PLAN-SRG-01]")) == 1
	}
}

# 要求の対だけの tag 付けは、所有の対の無い既存の repository への後付けを通す。
test_violation_tag_without_both_pairs if {
	every s in [
		json.patch(tag, [{"op": "replace", "path": "/Condition/StringEquals", "value": req}]),
		json.patch(tag, [{"op": "replace", "path": "/Condition/StringEquals", "value": res}]),
	] {
		count(ids(msgs([doc(resource_role, [create, s])]), "[PLAN-SRG-02]")) == 1
	}
}

test_violation_untag if {
	s := object.union(manage, {"Action": ["ecr:PutLifecyclePolicy", "ecr:UntagResource"]})
	count(ids(msgs([doc(resource_role, [create, tag, s])]), "[PLAN-SRG-03]")) == 1
}

test_violation_missing_create_or_tag if {
	ms := msgs([doc(resource_role, [read, manage]), doc(resource_boundary, [read, create, tag, manage])])
	ids(ms, "[PLAN-SRG-04]") == {
		sprintf("[PLAN-SRG-04] p.json: %s に、所有の tag の対を条件にした ecr:createrepository の Allow がありません", [resource_role]),
		sprintf("[PLAN-SRG-04] p.json: %s に、所有の tag の対を条件にした ecr:tagresource の Allow がありません", [resource_role]),
	}
}
