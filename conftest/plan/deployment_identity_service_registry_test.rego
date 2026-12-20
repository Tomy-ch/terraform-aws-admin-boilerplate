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

with_docs(docs) := array.concat(array.concat(base, docs), [d | some d in good_docs; not d.address in {x.address | some x in docs}])

msgs(rcs) := result if {
	result := p.deny with input as fixture.plan(rcs)
}

ids(ms, id) := {x | some x in ms; startswith(x, id)}

test_pass_owned_statements if {
	count(msgs(array.concat(base, good_docs))) == 0
}

test_pass_other_addresses if {
	other := doc(sprintf(`%saws_iam_role_policy.this["apply"]`, [m]), [object.remove(read, ["Condition"])])
	backend := doc(sprintf(`%saws_iam_role_policy.service["backend"]`, [m]), [object.remove(read, ["Condition"])])
	count(msgs(array.concat(array.concat(base, good_docs), [other, backend]))) == 0
}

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

# 所有の値を正規表現に埋め込むと、特殊文字を含む値が別の token に一致しうる。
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

test_violation_ecr_statement_without_resource if {
	every bare in [object.remove(create, ["Resource"]), object.union(create, {"Resource": []})] {
		ids(msgs(with_docs([doc(resource_role, [read, tag, manage, bare])])), "[PLAN-SRG-05]") == {sprintf("[PLAN-SRG-05] p.json: %s の CreateServiceRepositories が、Resource を持たずに ECR の操作を許します", [resource_role])}
	}
}

test_forget_provisioned_with_role if {
	forgotten_key := object.union(provisioned_key, {"change": {"actions": ["forget"]}})
	forgotten_role := object.union(role, {"change": {"actions": ["forget"]}})
	both := ids(p.deny, "[PLAN-SRG-00]") with input as [sb_file([forgotten_key]), di_file([forgotten_role])]
	not role_absent in both
	only_role := ids(p.deny, "[PLAN-SRG-00]") with input as [sb_file([provisioned_key]), di_file([forgotten_role])]
	role_absent in only_role
}

test_violation_provisioned_in_other_root if {
	ms := ids(p.deny, "[PLAN-SRG-00]") with input as [sb_file([]), di_file(array.concat([provisioned_key], array.concat(base, good_docs)))]
	ms == {`[PLAN-SRG-00] deployment-identity.json: 払い出しの state の module が、state_backend.instances が宣言する root（{"state-backend"}）と違うファイルに在ります`}
}

canonical_key := object.union(provisioned_key, {"address": "module.state_backend.module.service_backend.aws_kms_key.state"})

canonical_role := `module.deployment_identity.module.github_oidc.aws_iam_role.service["resource"]`

test_canonical_instance_needs_service_role if {
	ms := ids(p.deny, "[PLAN-SRG-00]") with input as fixture.plan([canonical_key])
	ms == {sprintf("[PLAN-SRG-00] 払い出しの state の module があるのに、同じ instance のサービス基盤の資源の role %s が入力にありません。address が変わったならこの Policy を直してください", [canonical_role])}
	canonical := [object.union(d, {"address": replace(d.address, "module.deployment_identity_dev.", "module.deployment_identity.")}) | some d in array.concat(base, good_docs)]
	ok := p.deny with input as [{"path": "dev.json", "contents": {"plan_format_version": "1.2", "resource_changes": [canonical_key]}}, {"path": "other.json", "contents": {"plan_format_version": "1.2", "resource_changes": canonical}}]
	count(ok) == 0
}

# --- 引き継ぐ既存の資源（deployment-identity/ADR-0003 決定4・7） ---

tr_repo := "arn:aws:ecr:ap-northeast-1:111111111111:repository/tabp-dev/app"

tr_key := "arn:aws:kms:ap-northeast-1:111111111111:key/1234abcd-12ab-34cd-56ef-1234567890ab"

tr_role := "arn:aws:iam::111111111111:role/tabp-dev-ecr-publish-app"

shared_boundary := "arn:aws:iam::111111111111:policy/tabp-dev-ci-boundary-image-registry"

tr_read_repo := {"Sid": "ReadTransferredRepositories", "Effect": "Allow", "Action": ["ecr:DescribeRepositories", "ecr:GetLifecyclePolicy", "ecr:GetRepositoryPolicy", "ecr:ListTagsForResource"], "Resource": [tr_repo]}

tr_read_key := {"Sid": "ReadTransferredKey", "Effect": "Allow", "Action": ["kms:DescribeKey", "kms:GetKeyPolicy", "kms:GetKeyRotationStatus", "kms:ListResourceTags"], "Resource": tr_key}

tr_read_role := {"Sid": "ReadTransferredPushRoles", "Effect": "Allow", "Action": ["iam:GetRole", "iam:GetRolePolicy", "iam:ListAttachedRolePolicies", "iam:ListRolePolicies"], "Resource": [tr_role]}

tr_manage_repo := {"Sid": "ManageTransferredRepositories", "Effect": "Allow", "Action": ["ecr:DeleteLifecyclePolicy", "ecr:DeleteRepositoryPolicy", "ecr:PutImageScanningConfiguration", "ecr:PutImageTagMutability", "ecr:PutLifecyclePolicy", "ecr:SetRepositoryPolicy"], "Resource": [tr_repo]}

tr_manage_key := {"Sid": "ManageTransferredKey", "Effect": "Allow", "Action": ["kms:EnableKeyRotation", "kms:PutKeyPolicy"], "Resource": tr_key}

tr_manage_role := {"Sid": "ManageTransferredPushRoles", "Effect": "Allow", "Action": ["iam:DeleteRolePolicy", "iam:PutRolePermissionsBoundary", "iam:PutRolePolicy", "iam:UpdateAssumeRolePolicy", "iam:UpdateRole", "iam:UpdateRoleDescription"], "Resource": [tr_role], "Condition": {"StringEquals": {"iam:PermissionsBoundary": shared_boundary}}}

via_describe := {"Effect": "Allow", "Action": "kms:DescribeKey", "Resource": tr_key, "Condition": {"StringEquals": {"kms:ViaService": "ecr.ap-northeast-1.amazonaws.com"}}}

via_grant := {"Effect": "Allow", "Action": "kms:CreateGrant", "Resource": tr_key, "Condition": {"StringEquals": {"kms:ViaService": "ecr.ap-northeast-1.amazonaws.com"}, "Bool": {"kms:GrantIsForAWSResource": "true"}}}

tr_reads := [tr_read_repo, tr_read_key, tr_read_role]

tr_resource := array.concat([read, create, tag, manage], array.concat(tr_reads, [tr_manage_repo, tr_manage_key, tr_manage_role]))

tr_docs := [
	doc(resource_role, tr_resource),
	doc(resource_boundary, array.concat(tr_resource, [via_describe, via_grant])),
	doc(plan_role, array.concat([read], tr_reads)),
	doc(plan_boundary, array.concat([read], tr_reads)),
]

tr_msgs(address, statements) := msgs(array.concat(array.concat(base, [doc(address, statements)]), [d | some d in tr_docs; d.address != address]))

test_pass_transfer_statements if {
	count(msgs(array.concat(base, tr_docs))) == 0
}

plan_tr_statements := array.concat([read], tr_reads)

boundary_tr_statements := array.concat(tr_resource, [via_describe, via_grant])

without_sid(xs, sid) := [x | some x in xs; object.get(x, "Sid", "") != sid]

without_stmt(xs, y) := [x | some x in xs; x != y]

# plan の role の3つの読み取りの文から1組が決まらなければ、どの文書も照らせない。
test_violation_transfer_pair_undecided if {
	every statements in [
		array.concat(plan_tr_statements, [tr_read_repo]),
		array.concat(without_sid(plan_tr_statements, "ReadTransferredRepositories"), [object.union(tr_read_repo, {"Resource": [tr_repo, "arn:aws:ecr:ap-northeast-1:111111111111:repository/tabp-dev/web"]})]),
		array.concat(without_sid(plan_tr_statements, "ReadTransferredRepositories"), [object.union(tr_read_repo, {"Resource": ["arn:aws:ecr:ap-northeast-1:111111111111:repository/tabp-stg/app"]})]),
		array.concat(without_sid(plan_tr_statements, "ReadTransferredKey"), [object.union(tr_read_key, {"Resource": "arn:aws:kms:eu-west-1:111111111111:key/1234abcd-12ab-34cd-56ef-1234567890ab"})]),
		array.concat(without_sid(plan_tr_statements, "ReadTransferredPushRoles"), [object.union(tr_read_role, {"Resource": ["arn:aws:iam::111111111111:role/tabp-dev-ecr-publish-web"]})]),
		without_sid(plan_tr_statements, "ReadTransferredKey"),
	] {
		count(ids(tr_msgs(plan_role, statements), "[PLAN-SRG-00]")) == 1
	}
}

# 1組から組んだ期待の文が、どの文書から欠けても落ちる（資源の role の boundary の ECR 経由の2文を含む）。
test_violation_transfer_statement_missing if {
	every c in [
		[resource_boundary, without_stmt(boundary_tr_statements, via_grant), "[PLAN-SRG-07]"],
		[resource_boundary, without_stmt(boundary_tr_statements, via_describe), "[PLAN-SRG-07]"],
		[resource_role, without_sid(tr_resource, "ManageTransferredKey"), "[PLAN-SRG-07]"],
		[resource_role, without_sid(tr_resource, "ManageTransferredRepositories"), "[PLAN-SRG-06]"],
		[resource_role, without_sid(tr_resource, "ManageTransferredPushRoles"), "[PLAN-SRG-09]"],
		[plan_boundary, without_sid(plan_tr_statements, "ReadTransferredPushRoles"), "[PLAN-SRG-09]"],
	] {
		some m in tr_msgs(c[0], c[1])
		startswith(m, sprintf("%s p.json: %s に、引き継ぐ資源への期待の文", [c[2], c[0]]))
	}
}

# 期待の文の Action・条件・Resource を広げるか変えると落ちる。plan の role は読み取りだけ。
test_violation_transfer_statement_widened if {
	every c in [
		[resource_role, json.patch(tr_manage_repo, [{"op": "add", "path": "/Action/-", "value": "ecr:CreateRepository"}]), "[PLAN-SRG-06]"],
		[resource_role, json.patch(tr_manage_repo, [{"op": "add", "path": "/Action/-", "value": "ecr:TagResource"}]), "[PLAN-SRG-06]"],
		[resource_role, object.union(tr_manage_repo, {"Condition": {"StringEquals": res}}), "[PLAN-SRG-06]"],
		[resource_role, object.union(tr_manage_key, {"Action": ["kms:PutKeyPolicy", "kms:ScheduleKeyDeletion"]}), "[PLAN-SRG-07]"],
		[resource_role, via_grant, "[PLAN-SRG-07]"],
		[resource_role, object.remove(tr_manage_role, ["Condition"]), "[PLAN-SRG-09]"],
		[resource_role, object.union(tr_manage_role, {"Condition": {"StringEquals": {"iam:PermissionsBoundary": "arn:aws:iam::111111111111:policy/tabp-dev-ci-boundary-image-registry-app"}}}), "[PLAN-SRG-09]"],
		[resource_role, object.union(tr_manage_role, {"Action": ["iam:CreateRole"]}), "[PLAN-SRG-09]"],
		[resource_role, object.union(tr_manage_role, {"Action": ["iam:DeleteRole"]}), "[PLAN-SRG-09]"],
		[resource_role, object.union(tr_read_role, {"Sid": "X", "Action": ["iam:AttachRolePolicy"]}), "[PLAN-SRG-09]"],
		[plan_role, tr_manage_repo, "[PLAN-SRG-06]"],
		[plan_role, tr_manage_key, "[PLAN-SRG-07]"],
		[plan_role, tr_manage_role, "[PLAN-SRG-09]"],
	] {
		base_statements := {resource_role: tr_resource, plan_role: plan_tr_statements}[c[0]]
		some m in tr_msgs(c[0], array.concat(base_statements, [c[1]]))
		startswith(m, sprintf("%s p.json: %s が、引き継ぐ資源への期待の外の文", [c[2], c[0]]))
	}
	# ECR 経由の上限の条件を変えると、期待の外の文になる。
	every bad in [
		object.remove(via_grant, ["Condition"]),
		json.patch(via_grant, [{"op": "remove", "path": "/Condition/Bool"}]),
		object.union(via_describe, {"Condition": {"StringEquals": {"kms:ViaService": "s3.ap-northeast-1.amazonaws.com"}}}),
		object.union(via_describe, {"Condition": {"StringEquals": {"kms:ViaService": "ecr.eu-west-1.amazonaws.com"}}}),
	] {
		some m in tr_msgs(resource_boundary, array.concat(without_stmt(without_stmt(boundary_tr_statements, via_grant), via_describe), [bad]))
		startswith(m, sprintf("[PLAN-SRG-07] p.json: %s が、引き継ぐ資源への期待の外の文", [resource_boundary]))
	}
}

# 1組の外の、本リポジトリの token の完全な ARN は、引継ぎの有無によらず落ちる。
test_violation_transfer_stray_arns if {
	other_repo := object.union(tr_read_repo, {"Sid": "X", "Resource": ["arn:aws:ecr:ap-northeast-1:111111111111:repository/tabp-dev/other"]})
	other_key := object.union(tr_read_key, {"Sid": "X", "Resource": "arn:aws:kms:ap-northeast-1:111111111111:key/9999abcd-12ab-34cd-56ef-1234567890ab"})
	other_role := object.union(tr_read_role, {"Sid": "X", "Resource": ["arn:aws:iam::111111111111:role/tabp-dev-ecr-publish-other"]})
	every c in [[other_repo, "[PLAN-SRG-06]"], [other_key, "[PLAN-SRG-07]"], [other_role, "[PLAN-SRG-09]"]] {
		count(ids(tr_msgs(plan_role, array.concat(plan_tr_statements, [c[0]])), c[1])) >= 1
		# 引継ぎの無い module（plan の role に3つの読み取りの文が無い）でも落ちる。
		count(ids(msgs(with_docs([doc(plan_role, [read, c[0]])])), c[1])) >= 1
	}
}

# 鍵を引き継いだ env の資源の role と boundary に、共有鍵の新設の Allow と key/* への Allow は残らない。plan の role の所有の対を
# 持つ鍵の読み取りは残してよい。
test_violation_transfer_new_key_remains if {
	new_key := {"Sid": "CreateServiceRegistryKey", "Effect": "Allow", "Action": "kms:CreateKey", "Resource": "*"}
	owned_key := {"Sid": "ReadServiceRegistryKey", "Effect": "Allow", "Action": ["kms:DescribeKey"], "Resource": "arn:aws:kms:ap-northeast-1:111111111111:key/*"}
	alias := {"Sid": "CreateServiceRegistryAlias", "Effect": "Allow", "Action": "kms:CreateAlias", "Resource": "arn:aws:kms:ap-northeast-1:111111111111:alias/acmesvc-dev-ecr"}
	every s in [new_key, owned_key, alias] {
		count(ids(tr_msgs(resource_role, array.concat(tr_resource, [s])), "[PLAN-SRG-08]")) >= 1
		count(ids(tr_msgs(resource_boundary, array.concat(boundary_tr_statements, [s])), "[PLAN-SRG-08]")) >= 1
	}
	count(ids(tr_msgs(plan_role, array.concat(plan_tr_statements, [owned_key])), "[PLAN-SRG-08]")) == 0
}

# 払い出しの契約の版は、4つの文書と独立に、その module が引継ぎを要るかを決める（deployment-identity/ADR-0003 決定4）。
contract_rc(version) := {"address": sprintf("%saws_ssm_parameter.service_contract[0]", [m]), "type": "aws_ssm_parameter", "change": {"actions": ["create"], "after": {"value": json.marshal({"contract_version": version})}, "after_unknown": {}}}

# 版 3 で4つの文書から引継ぎの文を一斉に消すと落ち、同じ4つの文書は版 2 なら通る。版 2 で引継ぎの文が在れば落ちる。
test_violation_transfer_all_removed_at_version_3 if {
	ids(msgs(array.concat(array.concat(base, good_docs), [contract_rc("3")])), "[PLAN-SRG-00]") == {sprintf("[PLAN-SRG-00] p.json: %s の払い出しの契約の版が 3（引継ぎの権限を払い出した版）なのに、plan の role の inline policy から引継ぎの1組が決まりません。引継ぎの文が消えています", [m])}
	count(msgs(array.concat(array.concat(base, good_docs), [contract_rc("2")]))) == 0
	count(msgs(array.concat(array.concat(base, tr_docs), [contract_rc("3")]))) == 0
	count(ids(msgs(array.concat(array.concat(base, tr_docs), [contract_rc("2")])), "[PLAN-SRG-00]")) == 1
}

# 組の資源に当たる部分 wildcard の Resource は、正しい文がそろっていても落ちる。
test_violation_transfer_partial_wildcards if {
	every c in [
		[resource_role, {"Sid": "X", "Effect": "Allow", "Action": "kms:PutKeyPolicy", "Resource": "arn:aws:kms:ap-northeast-1:111111111111:key/1234*"}, "[PLAN-SRG-07]"],
		[resource_boundary, {"Effect": "Allow", "Action": "kms:PutKeyPolicy", "Resource": "arn:aws:kms:ap-northeast-1:111111111111:key/1234*"}, "[PLAN-SRG-07]"],
		[resource_role, {"Sid": "X", "Effect": "Allow", "Action": "iam:PutRolePolicy", "Resource": "arn:aws:iam::111111111111:role/tabp-dev-ecr-publish-*"}, "[PLAN-SRG-09]"],
		[resource_boundary, {"Effect": "Allow", "Action": "iam:PutRolePolicy", "Resource": "arn:aws:iam::111111111111:role/tabp-dev-ecr-publish-*"}, "[PLAN-SRG-09]"],
		[plan_role, {"Sid": "X", "Effect": "Allow", "Action": "ecr:GetRepositoryPolicy", "Resource": "arn:aws:ecr:ap-northeast-1:111111111111:repository/tabp-dev/a?p"}, "[PLAN-SRG-06]"],
	] {
		base_statements := {resource_role: tr_resource, resource_boundary: boundary_tr_statements, plan_role: plan_tr_statements}[c[0]]
		some msg in tr_msgs(c[0], array.concat(base_statements, [c[1]]))
		startswith(msg, sprintf("%s p.json: %s の ", [c[2], c[0]]))
		contains(msg, "引き継ぐ資源に当たる pattern")
	}
	# Resource "*" と、plan の role の所有の対を条件にした鍵の pattern の読み取りは当たらない。
	count([msg | some msg in msgs(array.concat(base, tr_docs)); contains(msg, "引き継ぐ資源に当たる pattern")]) == 0
}

# 組の資源と、整列で先に来るほかの種類の ARN を同居させた文は、Resource の並びによらず期待の外の文として落ちる。
test_violation_transfer_mixed_resources if {
	user := "arn:aws:iam::111111111111:user/someone"
	every resources in [[tr_key, user], [user, tr_key]] {
		extra := {"Sid": "X", "Effect": "Allow", "Action": "kms:DescribeKey", "Resource": resources}
		some msg in tr_msgs(resource_role, array.concat(tr_resource, [extra]))
		startswith(msg, sprintf("[PLAN-SRG-07] p.json: %s が、引き継ぐ資源への期待の外の文", [resource_role]))
	}
}

# plan の role の boundary の、S3 を経た暗号操作の上限（key/* が引き継いだ鍵の ARN に当たる）は、Action・kms:ViaService・暗号化
# コンテキストが正規の形（条件はその2つだけ）なら部分 wildcard として落とさない。形を外れると落ちる。
s3_upper := {"Effect": "Allow", "Action": ["kms:Decrypt", "kms:GenerateDataKey"], "Resource": "arn:aws:kms:ap-northeast-1:111111111111:key/*", "Condition": {"StringEquals": {"kms:ViaService": "s3.ap-northeast-1.amazonaws.com"}, "StringLike": {"kms:EncryptionContext:aws:s3:arn": ["arn:aws:s3:::tabp-svc-dev-tfplan-111111111111-ap-northeast-1-an/branch/*"]}}}

test_pass_transfer_with_s3_crypto_upper_bound if {
	count(tr_msgs(plan_boundary, array.concat(plan_tr_statements, [s3_upper]))) == 0
}

test_violation_transfer_s3_crypto_upper_bound_widened if {
	every bad in [
		object.remove(s3_upper, ["Condition"]),
		json.patch(s3_upper, [{"op": "remove", "path": "/Condition/StringLike"}]),
		json.patch(s3_upper, [{"op": "replace", "path": "/Condition/StringLike/kms:EncryptionContext:aws:s3:arn", "value": ["*"]}]),
		json.patch(s3_upper, [{"op": "replace", "path": "/Condition/StringEquals/kms:ViaService", "value": "ecr.ap-northeast-1.amazonaws.com"}]),
		object.union(s3_upper, {"Action": ["kms:Decrypt", "kms:PutKeyPolicy"]}),
		json.patch(s3_upper, [{"op": "add", "path": "/Condition/ArnLike", "value": {"aws:PrincipalArn": "*"}}]),
	] {
		some msg in tr_msgs(plan_boundary, array.concat(plan_tr_statements, [bad]))
		startswith(msg, sprintf("[PLAN-SRG-07] p.json: %s の ", [plan_boundary]))
		contains(msg, "引き継ぐ資源に当たる pattern")
	}
}
