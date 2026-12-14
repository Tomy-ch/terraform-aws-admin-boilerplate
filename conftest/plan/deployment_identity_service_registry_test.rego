package plan.deployment_identity_service_registry_test

import data.plan.deployment_identity_service_registry as p
import data.plan.fixture

m := "module.deployment_identity_dev.module.github_oidc."

repo := "arn:aws:ecr:ap-northeast-1:111111111111:repository/acmesvc-dev/*"

req := {"aws:RequestTag/tabp:registry-owner": "acmesvc"}

res := {"ecr:ResourceTag/tabp:registry-owner": "acmesvc"}

read := {"Sid": "ReadServiceRepositories", "Effect": "Allow", "Action": ["ecr:DescribeRepositories", "ecr:ListTagsForResource"], "Resource": repo, "Condition": {"StringEquals": res}}

create := {"Sid": "CreateServiceRepositories", "Effect": "Allow", "Action": "ecr:CreateRepository", "Resource": repo, "Condition": {"StringEquals": req}}

tag := {"Sid": "TagServiceRepositories", "Effect": "Allow", "Action": "ecr:TagResource", "Resource": repo, "Condition": {"StringEquals": object.union(req, res)}}

manage := {"Sid": "ManageServiceRepositories", "Effect": "Allow", "Action": ["ecr:PutLifecyclePolicy", "ecr:SetRepositoryPolicy"], "Resource": repo, "Condition": {"StringEquals": res}}

resource_role := sprintf(`%saws_iam_role_policy.service["resource"]`, [m])

resource_boundary := sprintf(`%saws_iam_policy.service_boundary["resource"]`, [m])

plan_role := sprintf(`%saws_iam_role_policy.service["plan"]`, [m])

plan_boundary := sprintf(`%saws_iam_policy.service_boundary["plan"]`, [m])

doc(address, statements) := fixture.doc(
	{true: "aws_iam_policy", false: "aws_iam_role_policy"}[contains(address, "aws_iam_policy.")],
	address, "policy", {"Statement": statements},
)

role := {"address": sprintf(`%saws_iam_role.service["resource"]`, [m]), "type": "aws_iam_role", "change": {"actions": ["create"], "after": {"name": "tabp-dev-ci-service-resource"}, "after_unknown": {}}}

base := [role]

good_docs := [doc(resource_role, [read, create, tag, manage]), doc(resource_boundary, [read, create, tag, manage]), doc(plan_role, [read]), doc(plan_boundary, [read])]

# docs を、good_docs の同じ address の文書と入れ替える。
with_docs(docs) := array.concat(array.concat(base, docs), [d | some d in good_docs; not d.address in {x.address | some x in docs}])

msgs(rcs) := result if {
	result := p.deny with input as fixture.plan(rcs)
}

ids(ms, id) := {x | some x in ms; startswith(x, id)}

test_pass_owned_statements if {
	count(msgs(array.concat(base, good_docs))) == 0
}

# 本リポジトリの role と、サービス基盤のほかの role（backend・unlock）は見ない。
test_pass_other_addresses if {
	other := doc(sprintf(`%saws_iam_role_policy.this["apply"]`, [m]), [object.remove(read, ["Condition"])])
	backend := doc(sprintf(`%saws_iam_role_policy.service["backend"]`, [m]), [object.remove(read, ["Condition"])])
	count(msgs(array.concat(array.concat(base, good_docs), [other, backend]))) == 0
}

# 払い出しの role を作らない入力（provision_service が false）では、何も求めない。
test_pass_not_provisioned if {
	count(msgs([fixture.role_policy([fixture.allow("s3:GetObject")])])) == 0
}

# 4つの文書の所有の対が1つに決まらないか、値が空なら、どの文書も照らせない。
test_violation_owner_pair_undecided if {
	other_value := json.patch(read, [{"op": "replace", "path": "/Condition/StringEquals", "value": {"ecr:ResourceTag/tabp:registry-owner": "other"}}])
	other_key := json.patch(read, [{"op": "replace", "path": "/Condition/StringEquals", "value": {"ecr:ResourceTag/acme:registry-owner": "acmesvc"}}])
	empty := {"aws:RequestTag/tabp:registry-owner": "", "ecr:ResourceTag/tabp:registry-owner": ""}
	every rcs in [
		with_docs([doc(plan_role, [other_value])]),
		with_docs([doc(plan_boundary, [other_key])]),
		array.concat(base, [doc(a, [object.remove(read, ["Condition"])]) | some a in [resource_role, resource_boundary, plan_role, plan_boundary]]),
		array.concat(base, [doc(a, [json.patch(tag, [{"op": "replace", "path": "/Condition/StringEquals", "value": empty}])]) | some a in [resource_role, resource_boundary, plan_role, plan_boundary]]),
	] {
		count(ids(msgs(rcs), "[PLAN-SRG-00]")) == 4
	}
}

# 4つの文書のどれかが欠けると、その文書への検査が黙る。
test_violation_document_absent if {
	every gone in [resource_role, resource_boundary, plan_role, plan_boundary] {
		ids(msgs(array.concat(base, [d | some d in good_docs; d.address != gone])), "[PLAN-SRG-00]") == {sprintf("[PLAN-SRG-00] p.json: %s が入力に無いか、読めません", [gone])}
	}
}

test_violation_unconditioned_read_and_manage if {
	every s in [object.remove(read, ["Condition"]), object.remove(manage, ["Condition"])] {
		count(ids(msgs(with_docs([doc(resource_role, [s, create, tag])])), "[PLAN-SRG-01]")) == 1
	}
	count(ids(msgs(with_docs([doc(plan_role, [object.remove(read, ["Condition"])])])), "[PLAN-SRG-01]")) == 1
}

# 条件は、所有の対の key と value に完全に一致する。
test_violation_wrong_condition_keys if {
	every s in [
		json.patch(read, [{"op": "replace", "path": "/Condition/StringEquals", "value": req}]),
		json.patch(read, [{"op": "replace", "path": "/Condition/StringEquals", "value": {"ecr:ResourceTag/tabp:usecase": "acmesvc"}}]),
		json.patch(read, [{"op": "replace", "path": "/Condition", "value": {"StringLike": res}}]),
	] {
		count(ids(msgs(with_docs([doc(resource_role, [s, create, tag])])), "[PLAN-SRG-01]")) == 1
	}
}

test_violation_create_without_request_pair if {
	every s in [
		object.remove(create, ["Condition"]),
		json.patch(create, [{"op": "replace", "path": "/Condition/StringEquals", "value": res}]),
	] {
		count(ids(msgs(with_docs([doc(resource_role, [s, tag])])), "[PLAN-SRG-01]")) == 1
	}
}

# 要求の対だけの tag 付けは、所有の対の無い既存の repository への後付けを通す。
test_violation_tag_without_both_pairs if {
	every s in [
		json.patch(tag, [{"op": "replace", "path": "/Condition/StringEquals", "value": req}]),
		json.patch(tag, [{"op": "replace", "path": "/Condition/StringEquals", "value": res}]),
	] {
		count(ids(msgs(with_docs([doc(resource_role, [create, s])])), "[PLAN-SRG-02]")) == 1
	}
}

test_violation_untag if {
	s := object.union(manage, {"Action": ["ecr:PutLifecyclePolicy", "ecr:UntagResource"]})
	count(ids(msgs(with_docs([doc(resource_role, [create, tag, s])])), "[PLAN-SRG-03]")) == 1
}

test_violation_missing_create_or_tag if {
	ms := msgs(with_docs([doc(resource_role, [read, manage])]))
	ids(ms, "[PLAN-SRG-04]") == {
		sprintf("[PLAN-SRG-04] p.json: %s に、所有の tag の対を条件にした ecr:createrepository の Allow がありません", [resource_role]),
		sprintf("[PLAN-SRG-04] p.json: %s に、所有の tag の対を条件にした ecr:tagresource の Allow がありません", [resource_role]),
	}
}

# plan の role は読み取りだけ。資源の role も、決めた Action の外（wildcard を含む）を許さない。
test_violation_action_outside_role if {
	every c in [
		[plan_role, create],
		[plan_boundary, object.union(manage, {"Action": "ecr:PutLifecyclePolicy"})],
		[resource_role, object.union(manage, {"Action": "ecr:*"})],
		[resource_role, object.union(manage, {"Action": ["ecr:PutLifecyclePolicy", "ecr:DeleteRepository"]})],
	] {
		[address, s] := c
		statements := {true: [create, tag, s], false: [read, s]}[address == resource_role]
		count(ids(msgs(with_docs([doc(address, statements)])), "[PLAN-SRG-05]")) == 1
	}
}

test_violation_resource_outside_prefix if {
	every arn in [
		"arn:aws:ecr:ap-northeast-1:111111111111:repository/*",
		"arn:aws:ecr:ap-northeast-1:111111111111:repository/acmesvc-*",
		"arn:aws:ecr:ap-northeast-1:111111111111:repository/other-dev/*",
		"arn:aws:ecr:ap-northeast-1:111111111111:repository/acmesvc-dev/app",
	] {
		count(ids(msgs(with_docs([doc(resource_role, [read, create, tag, object.union(manage, {"Resource": arn})])])), "[PLAN-SRG-05]")) == 1
	}
}
