package plan.deployment_identity_service_registry_test

import data.plan.deployment_identity_service_registry as p
import data.plan.fixture

m := "module.deployment_identity_dev.module.github_oidc."

repo := "arn:aws:ecr:ap-northeast-1:111111111111:repository/acmesvc-dev/*"

req := {"aws:RequestTag/tabp:registry-owner": "acmesvc"}

res := {"ecr:ResourceTag/tabp:registry-owner": "acmesvc"}

read := {"Sid": "ReadServiceRepositories", "Effect": "Allow", "Action": ["ecr:DescribeRepositories", "ecr:GetLifecyclePolicy", "ecr:GetRepositoryPolicy", "ecr:ListTagsForResource"], "Resource": repo, "Condition": {"StringEquals": res}}

create := {"Sid": "CreateServiceRepositories", "Effect": "Allow", "Action": "ecr:CreateRepository", "Resource": repo, "Condition": {"StringEquals": req}}

tag := {"Sid": "TagServiceRepositories", "Effect": "Allow", "Action": "ecr:TagResource", "Resource": repo, "Condition": {"StringEquals": object.union(req, res)}}

manage := {"Sid": "ManageServiceRepositories", "Effect": "Allow", "Action": ["ecr:DeleteLifecyclePolicy", "ecr:DeleteRepositoryPolicy", "ecr:PutImageScanningConfiguration", "ecr:PutImageTagMutability", "ecr:PutLifecyclePolicy", "ecr:SetRepositoryPolicy"], "Resource": repo, "Condition": {"StringEquals": res}}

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
		sprintf("[PLAN-SRG-04] p.json: %s に、新規作成用の repository への ecr:createrepository の Allow がありません", [resource_role]),
		sprintf("[PLAN-SRG-04] p.json: %s に、新規作成用の repository への ecr:tagresource の Allow がありません", [resource_role]),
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

provisioned_key := {"address": "module.state_backend_dev.module.service_backend.aws_kms_key.state", "type": "aws_kms_key", "change": {"actions": ["create"], "after": {"description": "state"}, "after_unknown": {}}}

# 払い出しの state の module がある instance で、資源の role と4つの文書がそろって照合から外れると、ほかの規則はどれも黙る。
# instance の対応と role を置く root（deployment-identity）は state_backend.instances の宣言から取る。
role_absent := sprintf("[PLAN-SRG-00] 払い出しの state の module があるのに、同じ instance のサービス基盤の資源の role %saws_iam_role.service[\"resource\"] が root deployment-identity の入力にありません。address が変わったならこの Policy を直してください", [m])

sb_file(rcs) := {"path": "state-backend.json", "contents": {"plan_format_version": "1.2", "resource_changes": rcs}}

di_file(rcs) := {"path": "deployment-identity.json", "contents": {"plan_format_version": "1.2", "resource_changes": rcs}}

test_violation_provisioned_without_service_role if {
	renamed := [object.union(d, {"address": replace(d.address, "module.github_oidc.", "module.oidc.")}) | some d in array.concat(base, good_docs)]
	plan_only := [object.union(role, {"address": replace(role.address, `["resource"]`, `["plan"]`)}), doc(plan_role, [read]), doc(plan_boundary, [read])]
	forgotten := [object.union(role, {"change": {"actions": ["forget"]}})]
	every inp in [
		[sb_file([provisioned_key]), di_file([])],
		[sb_file([provisioned_key]), di_file(renamed)],
		[sb_file([provisioned_key]), di_file(plan_only)],
		[sb_file([provisioned_key]), di_file(forgotten)],
		[sb_file([provisioned_key])],
		[sb_file(array.concat([provisioned_key], array.concat(base, good_docs)))],
	] {
		ms := ids(p.deny, "[PLAN-SRG-00]") with input as inp
		role_absent in ms
	}
}

# reference では、払い出しの鍵（state-backend）と資源の role（deployment-identity）が別のファイルに在る。
test_pass_provisioned_key_in_other_file if {
	inp := [
		{"path": "state-backend.json", "contents": {"plan_format_version": "1.2", "resource_changes": [provisioned_key]}},
		{"path": "deployment-identity.json", "contents": {"plan_format_version": "1.2", "resource_changes": array.concat(base, good_docs)}},
	]
	count(p.deny) == 0 with input as inp
}

# 文書が在っても読めなければ、その address を名指して落とす（存在だけを見る形に退化させない）。
test_violation_document_unreadable if {
	every gone in [resource_role, resource_boundary, plan_role, plan_boundary] {
		type := {true: "aws_iam_policy", false: "aws_iam_role_policy"}[contains(gone, "aws_iam_policy.")]
		every change in [
			{"actions": ["create"], "after": {}, "after_unknown": {"policy": true}},
			{"actions": ["create"], "after": {"policy": "{not json"}, "after_unknown": {}},
			{"actions": ["create"], "after": {"name": "x"}, "after_unknown": {}},
		] {
			rcs := array.concat(array.concat(base, [x | some x in good_docs; x.address != gone]), [{"address": gone, "type": type, "change": change}])
			ids(msgs(rcs), "[PLAN-SRG-00]") == {sprintf("[PLAN-SRG-00] p.json: %s が入力に無いか、読めません", [gone])}
		}
	}
}

# 各文書から role の Action を1つずつ外すと、その address と Action を名指して落とす。
test_violation_role_action_absent if {
	every c in [
		[plan_role, [object.union(read, {"Action": ["ecr:DescribeRepositories", "ecr:GetLifecyclePolicy", "ecr:GetRepositoryPolicy"]})], "ecr:listtagsforresource"],
		[plan_boundary, [object.union(read, {"Action": ["ecr:GetLifecyclePolicy", "ecr:GetRepositoryPolicy", "ecr:ListTagsForResource"]})], "ecr:describerepositories"],
		[resource_role, [read, create, tag, object.union(manage, {"Action": ["ecr:DeleteLifecyclePolicy", "ecr:DeleteRepositoryPolicy", "ecr:PutImageScanningConfiguration", "ecr:PutImageTagMutability", "ecr:PutLifecyclePolicy"]})], "ecr:setrepositorypolicy"],
		[resource_boundary, [read, tag, manage], "ecr:createrepository"],
	] {
		[address, statements, gone] := c
		ids(msgs(with_docs([doc(address, statements)])), "[PLAN-SRG-04]") == {sprintf("[PLAN-SRG-04] p.json: %s に、新規作成用の repository への %s の Allow がありません", [address, gone])}
	}
}

# 1文だけを崩すと、その文の Sid と崩した値を名指す1件だけが出る。
test_violation_messages_name_the_statement if {
	ms := msgs(with_docs([doc(resource_role, [read, create, tag, object.remove(manage, ["Condition"])])]))
	ids(ms, "[PLAN-SRG-01]") == {sprintf("[PLAN-SRG-01] p.json: %s の ManageServiceRepositories が、資源の所有の tag の対（ecr:ResourceTag/tabp:registry-owner = acmesvc）を条件にせずに repository への操作を許します", [resource_role])}
	wide := "arn:aws:ecr:ap-northeast-1:111111111111:repository/*"
	ws := msgs(with_docs([doc(resource_role, [read, create, tag, object.union(manage, {"Resource": wide})])]))
	ids(ws, "[PLAN-SRG-05]") == {sprintf("[PLAN-SRG-05] p.json: %s の ManageServiceRepositories の Resource %v が、払い出した接頭辞（repository/acmesvc-<env>/*）の範囲ではありません", [resource_role, wide])}
	ps := msgs(with_docs([doc(plan_role, [read, create])]))
	ids(ps, "[PLAN-SRG-05]") == {sprintf("[PLAN-SRG-05] p.json: %s の CreateServiceRepositories が、この role に与えない ecr:createrepository を新規作成用の repository に許します", [plan_role])}
}

# ECR の Action を持つ文は、Resource を repository の ARN の形から外しても対象に残る。
test_violation_ecr_statement_off_repository_arn if {
	s := json.patch(tag, [{"op": "replace", "path": "/Sid", "value": "Wide"}, {"op": "replace", "path": "/Resource", "value": "arn:aws:ecr:ap-northeast-1:111111111111:*"}, {"op": "replace", "path": "/Condition/StringEquals", "value": req}])
	ms := msgs(with_docs([doc(resource_role, [read, create, tag, manage, s])]))
	ids(ms, "[PLAN-SRG-02]") == {sprintf("[PLAN-SRG-02] p.json: %s の Wide が、要求と資源の両方の所有の tag の対を条件にせずに ecr:TagResource を許します", [resource_role])}
	count(ids(ms, "[PLAN-SRG-05]")) == 1
}

# 作成を管理の文へ移しても、要求の対を求める。
test_violation_create_in_manage_statement if {
	moved := object.union(manage, {"Action": array.concat(manage.Action, ["ecr:CreateRepository"])})
	ids(msgs(with_docs([doc(resource_role, [read, tag, moved])])), "[PLAN-SRG-01]") == {sprintf("[PLAN-SRG-01] p.json: %s の ManageServiceRepositories が、要求の所有の tag の対（aws:RequestTag/tabp:registry-owner = acmesvc）を条件にせずに repository の作成を許します", [resource_role])}
}

# 所有の値は token の形（英小文字と数字の1〜20文字）に限り、ARN の token と文字列で比べる。正規表現の特殊文字を含む値で
# 別の token に当たらない。
test_violation_owner_value_not_token if {
	rq := {"aws:RequestTag/tabp:registry-owner": "acme.svc"}
	rs := {"ecr:ResourceTag/tabp:registry-owner": "acme.svc"}
	arn := "arn:aws:ecr:ap-northeast-1:111111111111:repository/acmexsvc-dev/*"
	statements := [
		object.union(read, {"Resource": arn, "Condition": {"StringEquals": rs}}),
		object.union(create, {"Resource": arn, "Condition": {"StringEquals": rq}}),
		object.union(tag, {"Resource": arn, "Condition": {"StringEquals": object.union(rq, rs)}}),
		object.union(manage, {"Resource": arn, "Condition": {"StringEquals": rs}}),
	]
	docs := [doc(a, statements) | some a in [resource_role, resource_boundary]]
	plan_docs := [doc(a, [statements[0]]) | some a in [plan_role, plan_boundary]]
	count(ids(msgs(array.concat(array.concat(base, docs), plan_docs)), "[PLAN-SRG-00]")) == 4
}

# ECR の Action を持つ Allow は、Resource を持たなければ必須の権限を満たさない。
test_violation_ecr_statement_without_resource if {
	every bare in [object.remove(create, ["Resource"]), object.union(create, {"Resource": []})] {
		ids(msgs(with_docs([doc(resource_role, [read, tag, manage, bare])])), "[PLAN-SRG-05]") == {sprintf("[PLAN-SRG-05] p.json: %s の CreateServiceRepositories が、Resource を持たずに ECR の操作を許します", [resource_role])}
	}
}

# 払い出しの state の module と資源の role をそろって管理から外す入力は求めない。role だけを外せば落とす。
test_forget_provisioned_with_role if {
	forgotten_key := object.union(provisioned_key, {"change": {"actions": ["forget"]}})
	forgotten_role := object.union(role, {"change": {"actions": ["forget"]}})
	both := ids(p.deny, "[PLAN-SRG-00]") with input as [sb_file([forgotten_key]), di_file([forgotten_role])]
	not role_absent in both
	only_role := ids(p.deny, "[PLAN-SRG-00]") with input as [sb_file([provisioned_key]), di_file([forgotten_role])]
	role_absent in only_role
}

# 宣言した instance の払い出しの state の module が、宣言した root と違うファイルに在れば落とす。
test_violation_provisioned_in_other_root if {
	ms := ids(p.deny, "[PLAN-SRG-00]") with input as [sb_file([]), di_file(array.concat([provisioned_key], array.concat(base, good_docs)))]
	ms == {`[PLAN-SRG-00] deployment-identity.json: 払い出しの state の module が、state_backend.instances が宣言する root（{"state-backend"}）と違うファイルに在ります`}
}

# 正規の instance（env の identity root）は、入力のどこかに資源の role を求める。
canonical_key := object.union(provisioned_key, {"address": "module.state_backend.module.service_backend.aws_kms_key.state"})

canonical_role := `module.deployment_identity.module.github_oidc.aws_iam_role.service["resource"]`

test_canonical_instance_needs_service_role if {
	ms := ids(p.deny, "[PLAN-SRG-00]") with input as fixture.plan([canonical_key])
	ms == {sprintf("[PLAN-SRG-00] 払い出しの state の module があるのに、同じ instance のサービス基盤の資源の role %s が入力にありません。address が変わったならこの Policy を直してください", [canonical_role])}
	canonical := [object.union(d, {"address": replace(d.address, "module.deployment_identity_dev.", "module.deployment_identity.")}) | some d in array.concat(base, good_docs)]
	ok := p.deny with input as [{"path": "dev.json", "contents": {"plan_format_version": "1.2", "resource_changes": [canonical_key]}}, {"path": "other.json", "contents": {"plan_format_version": "1.2", "resource_changes": canonical}}]
	count(ok) == 0
}
