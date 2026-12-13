package plan.deployment_identity_organization_test

import data.plan.deployment_identity_organization as p

m := "module.deployment_identity.module.github_oidc."

ai_inline := concat("", [m, "aws_iam_role_policy.apply_identity"])

plan_inline := concat("", [m, "aws_iam_role_policy.this[\"plan\"]"])

gov := concat("", [m, "aws_iam_policy.governance[0]"])

gov5 := concat("", [m, "aws_iam_policy.governance_5[0]"])

gov6 := concat("", [m, "aws_iam_policy.governance_6[0]"])

read3 := concat("", [m, "aws_iam_policy.governance_read_3[0]"])

gov2 := concat("", [m, "aws_iam_policy.governance_2[0]"])

structures := concat("", [m, "terraform_data.policy_structures[0]"])

decl := {
	"documents": {"aws_iam_policy": ["policy"], "aws_iam_role_policy": ["policy"]},
	"deployment_identity": {
		"apply_identity_role": {"policy": ai_inline, "managed_policies": [gov, gov2, gov5, gov6, read3]},
		"plan_role": {"policy": plan_inline, "managed_policies": [read3]},
		"organization_policies": {"structure": gov5, "policies": gov6, "delegated_admin": gov2, "policy_types": ["service_control_policy"]},
		"policy_structures": {"structure": structures, "policies": {"governance_5": {"address": gov5}, "governance_6": {"address": gov6}}},
	},
}

pre := "arn:aws:organizations::123456789012:"

stmt(sid, actions, resources) := {"Sid": sid, "Effect": "Allow", "Action": actions, "Resource": resources}

ok_structure := [
	stmt("ManagePolicyTypes", ["organizations:DisablePolicyType", "organizations:EnablePolicyType"], [concat("", [pre, "root/o-exampleorg1/r-ab12"])]),
	stmt("ReadCreatedOrganizationalUnits", ["organizations:DescribeOrganizationalUnit", "organizations:ListAccountsForParent", "organizations:ListParents", "organizations:ListTagsForResource"], [concat("", [pre, "ou/o-exampleorg1/ou-ab12-*"])]),
	stmt("MoveMemberAccounts", "organizations:MoveAccount", [concat("", [pre, "account/o-exampleorg1/*"])]),
	stmt("ReadCreatedMemberAccounts", ["organizations:DescribeAccount", "organizations:ListParents", "organizations:ListTagsForResource"], [concat("", [pre, "account/o-exampleorg1/*"])]),
]

ok_policies := [
	stmt("ReadCreatedOrganizationPolicies", ["organizations:DescribePolicy", "organizations:ListTagsForResource"], [concat("", [pre, "policy/o-exampleorg1/service_control_policy/p-*"])]),
	stmt("ManageOrganizationPolicies", ["organizations:DeletePolicy", "organizations:UpdatePolicy"], [concat("", [pre, "policy/o-exampleorg1/service_control_policy/p-00000001"])]),
]

ok_delegated := [{"Sid": "RegisterDelegatedAdministrators", "Effect": "Allow", "Action": ["organizations:RegisterDelegatedAdministrator"], "Resource": [concat("", [pre, "account/o-*/*"])], "Condition": {"StringEquals": {"organizations:ServicePrincipal": ["config.amazonaws.com"]}}}]

ok_read := [stmt("ReadOrganizationalUnits", ["organizations:DescribeOrganizationalUnit"], [concat("", [pre, "ou/o-exampleorg1/ou-ab12-11111111"])])]

doc(address, type, statements) := {"address": address, "type": type, "mode": "managed", "change": {"actions": ["create"], "after": {"policy": json.marshal({"Version": "2012-10-17", "Statement": statements})}, "after_unknown": {}}}

world(structure, policies, delegated, read, plan) := [{"path": "deployment-identity.json", "contents": {"resource_changes": [
	doc(ai_inline, "aws_iam_role_policy", [stmt("Core", "iam:GetRole", ["arn:aws:iam::123456789012:role/x"])]),
	doc(gov, "aws_iam_policy", [stmt("Core", "iam:GetRole", ["arn:aws:iam::123456789012:role/x"])]),
	doc(gov2, "aws_iam_policy", delegated),
	doc(gov5, "aws_iam_policy", structure),
	doc(gov6, "aws_iam_policy", policies),
	doc(read3, "aws_iam_policy", read),
	doc(plan_inline, "aws_iam_role_policy", plan),
]}}]

ok_world := world(ok_structure, ok_policies, ok_delegated, ok_read, [stmt("Core", "iam:GetRole", ["arn:aws:iam::123456789012:role/x"])])

has(msgs, id) if {
	some msg in msgs
	startswith(msg, id)
}

test_pass_allowed_pairs if {
	count(p.deny) == 0 with input as ok_world with data.policy_plan as decl
}

# 作った直後の pattern を、別の policy（-governance）に足す。
test_violation_pattern_in_other_policy if {
	moved := world(ok_structure, ok_policies, array.concat(ok_delegated, [stmt("X", "organizations:MoveAccount", [concat("", [pre, "account/o-exampleorg1/*"])])]), ok_read, [])
	has(p.deny, "[PLAN-DIORG-03]") with input as moved with data.policy_plan as decl
}

# 作った直後の pattern を、plan と共有の読み取りの policy に足す（plan への誤付与）。
test_violation_pattern_in_shared_read if {
	shared := world(ok_structure, ok_policies, ok_delegated, array.concat(ok_read, [stmt("X", ["organizations:DescribeAccount", "organizations:ListParents", "organizations:ListTagsForResource"], [concat("", [pre, "account/o-exampleorg1/*"])])]), [])
	has(p.deny, "[PLAN-DIORG-04]") with input as shared with data.policy_plan as decl
}

test_violation_pattern_in_plan_inline if {
	inline := world(ok_structure, ok_policies, ok_delegated, ok_read, [stmt("X", "organizations:DescribePolicy", [concat("", [pre, "policy/o-exampleorg1/service_control_policy/p-*"])])])
	has(p.deny, "[PLAN-DIORG-04]") with input as inline with data.policy_plan as decl
}

# 組織 ID の wildcard は、正しい policy と Action でも通さない。
test_violation_any_organization if {
	wide := world([stmt("MoveMemberAccounts", "organizations:MoveAccount", [concat("", [pre, "account/o-*/*"])])], ok_policies, ok_delegated, ok_read, [])
	has(p.deny, "[PLAN-DIORG-03]") with input as wide with data.policy_plan as decl
}

test_violation_extra_action_on_pattern if {
	extra := world([stmt("ReadCreatedMemberAccounts", ["organizations:DescribeAccount", "organizations:ListParents", "organizations:ListTagsForResource", "organizations:MoveAccount"], [concat("", [pre, "account/o-exampleorg1/*"])])], ok_policies, ok_delegated, ok_read, [])
	has(p.deny, "[PLAN-DIORG-03]") with input as extra with data.policy_plan as decl
}

test_violation_wide_action if {
	wide := world(ok_structure, array.concat(ok_policies, [stmt("X", "organizations:Update*", [concat("", [pre, "policy/o-exampleorg1/service_control_policy/p-00000001"])])]), ok_delegated, ok_read, [])
	has(p.deny, "[PLAN-DIORG-01]") with input as wide with data.policy_plan as decl
}

test_violation_all_organizations if {
	wide := world(ok_structure, ok_policies, array.concat(ok_delegated, [stmt("X", "organizations:*", "*")]), ok_read, [])
	has(p.deny, "[PLAN-DIORG-01]") with input as wide with data.policy_plan as decl
}

test_violation_forbidden_action if {
	forbidden := world(ok_structure, array.concat(ok_policies, [stmt("X", "organizations:TagResource", [concat("", [pre, "policy/o-exampleorg1/service_control_policy/p-00000001"])])]), ok_delegated, ok_read, [])
	has(p.deny, "[PLAN-DIORG-02]") with input as forbidden with data.policy_plan as decl
}

# 委任管理者の文から条件を外すと、組織の wildcard を通さない。
test_violation_delegated_admin_without_condition if {
	bare := world(ok_structure, ok_policies, [stmt("RegisterDelegatedAdministrators", ["organizations:RegisterDelegatedAdministrator"], [concat("", [pre, "account/o-*/*"])])], ok_read, [])
	has(p.deny, "[PLAN-DIORG-03]") with input as bare with data.policy_plan as decl
}

test_violation_policy_pattern_in_structure if {
	misplaced := world(array.concat(ok_structure, [stmt("X", ["organizations:DescribePolicy", "organizations:ListTagsForResource"], [concat("", [pre, "policy/o-exampleorg1/service_control_policy/p-*"])])]), ok_policies, ok_delegated, ok_read, [])
	has(p.deny, "[PLAN-DIORG-03]") with input as misplaced with data.policy_plan as decl
}

# 作成は、作った直後の pattern でも、完全な ARN でも、"*" でも与えない。
test_violation_create_policy if {
	every r in [
		concat("", [pre, "policy/o-exampleorg1/service_control_policy/p-*"]),
		concat("", [pre, "policy/o-exampleorg1/service_control_policy/p-00000001"]),
		"*",
	] {
		created := world(ok_structure, array.concat(ok_policies, [stmt("CreateOrganizationPolicies", "organizations:CreatePolicy", [r])]), ok_delegated, ok_read, [])
		has(p.deny, "[PLAN-DIORG-05]") with input as created with data.policy_plan as decl
	}
}

# 作った policy の読み戻しの組に作成を足すと、pattern の組からも外れる。
test_violation_create_policy_in_read_pair if {
	paired := world(ok_structure, [stmt("ReadCreatedOrganizationPolicies", ["organizations:CreatePolicy", "organizations:DescribePolicy", "organizations:ListTagsForResource"], [concat("", [pre, "policy/o-exampleorg1/service_control_policy/p-*"])])], ok_delegated, ok_read, [])
	has(p.deny, "[PLAN-DIORG-03]") with input as paired with data.policy_plan as decl
	has(p.deny, "[PLAN-DIORG-05]") with input as paired with data.policy_plan as decl
}

# 基準の Root と違う管理アカウント・Root ID・宣言に無い型の pattern は、末尾の形が合っても通さない。
test_violation_pattern_off_anchor if {
	every c in [
		[[stmt("ManagePolicyTypes", ["organizations:DisablePolicyType", "organizations:EnablePolicyType"], [concat("", [pre, "root/o-exampleorg1/r-ab12"])]), stmt("MoveMemberAccounts", "organizations:MoveAccount", ["arn:aws:organizations::*:account/o-exampleorg1/*"])], ok_policies],
		[[stmt("ManagePolicyTypes", ["organizations:DisablePolicyType", "organizations:EnablePolicyType"], [concat("", [pre, "root/o-exampleorg1/r-ab12"])]), stmt("ReadCreatedOrganizationalUnits", ["organizations:DescribeOrganizationalUnit", "organizations:ListAccountsForParent", "organizations:ListParents", "organizations:ListTagsForResource"], [concat("", [pre, "ou/o-exampleorg1/ou-zz99-*"])])], ok_policies],
		[ok_structure, [stmt("ReadCreatedOrganizationPolicies", ["organizations:DescribePolicy", "organizations:ListTagsForResource"], [concat("", [pre, "policy/o-exampleorg1/backup_policy/p-*"])])]],
	] {
		has(p.deny, "[PLAN-DIORG-03]") with input as world(c[0], c[1], ok_delegated, ok_read, []) with data.policy_plan as decl
	}
}

# 基準の Root の文が無いと、例外の pattern を照らせないので落とす。
test_violation_anchor_missing if {
	bare := world(array.slice(ok_structure, 1, count(ok_structure)), ok_policies, ok_delegated, ok_read, [])
	has(p.deny, "[PLAN-DIORG-00]") with input as bare with data.policy_plan as decl
}

# 宣言を更新せずに、組織の構成の policy を plan の role の排他の attachment に載せると、plan の role の文書として落とす。
test_violation_attached_to_plan_role if {
	extra := [
		{"address": concat("", [m, "aws_iam_role.this[\"plan\"]"]), "type": "aws_iam_role", "mode": "managed", "change": {"actions": ["create"], "after": {"name": "tabp-admin-ci-plan"}, "after_unknown": {}}},
		{"address": concat("", [m, "aws_iam_role_policy_attachments_exclusive.this[\"plan\"]"]), "type": "aws_iam_role_policy_attachments_exclusive", "mode": "managed", "change": {"actions": ["create"], "after": {"role_name": "tabp-admin-ci-plan", "policy_arns": ["arn:aws:iam::123456789012:policy/tabp-admin-ci-apply-identity-governance-5"]}, "after_unknown": {}}},
	]
	w := world(ok_structure, ok_policies, ok_delegated, ok_read, [])
	named := [named_rc(rc) | some rc in w[0].contents.resource_changes]
	attached := [{"path": w[0].path, "contents": {"resource_changes": array.concat(named, extra)}}]
	d := json.patch(decl, [{"op": "add", "path": "/deployment_identity/plan_role/role", "value": concat("", [m, "aws_iam_role.this[\"plan\"]"])}])
	has(p.deny, "[PLAN-DIORG-04]") with input as attached with data.policy_plan as d
}

named_rc(rc) := json.patch(rc, [{"op": "add", "path": "/change/after/name", "value": "tabp-admin-ci-apply-identity-governance-5"}]) if rc.address == gov5

named_rc(rc) := rc if rc.address != gov5

structure_rc(input5) := {"address": structures, "type": "terraform_data", "mode": "managed", "change": {"actions": ["update"], "after": {"input": {"governance_5": input5}}, "after_unknown": {}}}

# 本文が plan で決まらないと、構造の確定した部分を検査する。構造の逸脱も落とし、構造も読めなければ落とす。
test_unknown_body_reads_structure if {
	unknown5 := {"address": gov5, "type": "aws_iam_policy", "mode": "managed", "change": {"actions": ["update"], "after": {}, "after_unknown": {"policy": true}}}
	bad := array.concat(ok_structure, [stmt("MoveMemberAccounts", "organizations:MoveAccount", [concat("", [pre, "account/o-*/*"])])])
	base := [rc | some rc in world(ok_structure, ok_policies, ok_delegated, ok_read, [])[0].contents.resource_changes; rc.address != gov5]
	ok := [{"path": "deployment-identity.json", "contents": {"resource_changes": array.concat(base, [unknown5, structure_rc({"Version": "2012-10-17", "Statement": array.concat(ok_structure, [stmt("X", "organizations:MoveAccount", [null])])})])}}]
	count(p.deny) == 0 with input as ok with data.policy_plan as decl
	widened := [{"path": "deployment-identity.json", "contents": {"resource_changes": array.concat(base, [unknown5, structure_rc({"Version": "2012-10-17", "Statement": bad})])}}]
	has(p.deny, "[PLAN-DIORG-03]") with input as widened with data.policy_plan as decl
	missing := [{"path": "deployment-identity.json", "contents": {"resource_changes": array.concat(base, [unknown5])}}]
	has(p.deny, "[PLAN-DIORG-00]") with input as missing with data.policy_plan as decl
}

test_violation_policy_types_missing if {
	d := json.patch(decl, [{"op": "remove", "path": "/deployment_identity/organization_policies/policy_types"}])
	has(p.deny, "[PLAN-DIORG-00]") with input as ok_world with data.policy_plan as d
}

org_addr := "module.organization_baseline.module.organization.aws_organizations_organization.this"

org_rc(root) := {"address": org_addr, "type": "aws_organizations_organization", "mode": "managed", "change": {"actions": ["no-op"], "before": {"roots": [{"arn": root}]}, "after": {"roots": [{"arn": root}]}, "after_unknown": {}}}

with_org(w, root) := [{"path": w[0].path, "contents": {"resource_changes": array.concat(w[0].contents.resource_changes, [org_rc(root)])}}]

org_decl := json.patch(decl, [{"op": "add", "path": "/organization_baseline", "value": {"organization": org_addr}}])

# 組織の resource が在れば、その Root を基準にする。-5 の Root と G1 を揃えて別の Root にしても通さない。
test_pass_org_anchor if {
	count(p.deny) == 0 with input as with_org(ok_world, concat("", [pre, "root/o-exampleorg1/r-ab12"])) with data.policy_plan as org_decl
}

test_violation_self_consistent_other_root if {
	shifted := [
		stmt("ManagePolicyTypes", ["organizations:DisablePolicyType", "organizations:EnablePolicyType"], [concat("", [pre, "root/o-exampleorg1/r-zz99"])]),
		stmt("ReadCreatedOrganizationalUnits", ["organizations:DescribeOrganizationalUnit", "organizations:ListAccountsForParent", "organizations:ListParents", "organizations:ListTagsForResource"], [concat("", [pre, "ou/o-exampleorg1/ou-zz99-*"])]),
	]
	msgs := p.deny with input as with_org(world(shifted, ok_policies, ok_delegated, ok_read, []), concat("", [pre, "root/o-exampleorg1/r-ab12"])) with data.policy_plan as org_decl
	has(msgs, "[PLAN-DIORG-03]")
}

test_violation_org_root_undetermined if {
	unknown_org := [{"path": ok_world[0].path, "contents": {"resource_changes": array.concat(ok_world[0].contents.resource_changes, [{"address": org_addr, "type": "aws_organizations_organization", "mode": "managed", "change": {"actions": ["create"], "before": null, "after": {}, "after_unknown": {"roots": true}}}])}}]
	has(p.deny, "[PLAN-DIORG-00]") with input as unknown_org with data.policy_plan as org_decl
}

unknown6 := {"address": gov6, "type": "aws_iam_policy", "mode": "managed", "change": {"actions": ["update"], "after": {}, "after_unknown": {"policy": true}}}

structure6(input6, unknown) := {"address": structures, "type": "terraform_data", "mode": "managed", "change": {"actions": ["update"], "after": {"input": {"governance_6": input6}}, "after_unknown": {"input": {"governance_6": unknown}}}}

base6 := [rc | some rc in ok_world[0].contents.resource_changes; rc.address != gov6]

world6(input6, unknown) := [{"path": "deployment-identity.json", "contents": {"resource_changes": array.concat(base6, [unknown6, structure6(input6, unknown)])}}]

# 構造で決まらなくてよいのは文の Resource の要素だけで、Statement・文・Action が決まらなければ落とす。
test_structure_unknown_positions if {
	resource_only := {"Statement": [{}, {}, {"Resource": [false, true]}]}
	with_null := {"Version": "2012-10-17", "Statement": array.concat(array.slice(ok_policies, 0, 2), [stmt("ManageOrganizationPolicies", ["organizations:DeletePolicy", "organizations:UpdatePolicy"], [concat("", [pre, "policy/o-exampleorg1/service_control_policy/p-00000001"]), null])])}
	count(p.deny) == 0 with input as world6(with_null, resource_only) with data.policy_plan as decl
	every c in [
		[{"Version": "2012-10-17"}, {"Statement": true}],
		[{"Version": "2012-10-17", "Statement": [{"Effect": "Allow", "Resource": ["*"]}]}, {"Statement": [{"Action": true}]}],
		[{"Version": "2012-10-17", "Statement": [null]}, {"Statement": [true]}],
	] {
		has(p.deny, "[PLAN-DIORG-00]") with input as world6(c[0], c[1]) with data.policy_plan as decl
	}
}

plan_role_rc := {"address": concat("", [m, "aws_iam_role.this[\"plan\"]"]), "type": "aws_iam_role", "mode": "managed", "change": {"actions": ["create"], "after": {"name": "tabp-admin-ci-plan"}, "after_unknown": {}}}

plan_role_decl := json.patch(decl, [{"op": "add", "path": "/deployment_identity/plan_role/role", "value": concat("", [m, "aws_iam_role.this[\"plan\"]"])}])

with_exclusive(arns, path) := [{"path": ok_world[0].path, "contents": {"resource_changes": array.concat(
	[pathed_rc(rc, path) | some rc in ok_world[0].contents.resource_changes],
	[plan_role_rc, {"address": concat("", [m, "aws_iam_role_policy_attachments_exclusive.this[\"plan\"]"]), "type": "aws_iam_role_policy_attachments_exclusive", "mode": "managed", "change": {"actions": ["create"], "after": {"role_name": "tabp-admin-ci-plan", "policy_arns": arns}, "after_unknown": {}}}],
)}}]

pathed_rc(rc, path) := json.patch(rc, [{"op": "add", "path": "/change/after/name", "value": "tabp-admin-ci-apply-identity-governance-5"}, {"op": "add", "path": "/change/after/path", "value": path}]) if rc.address == gov5

pathed_rc(rc, _) := rc if rc.address != gov5

# path を持つ policy も、完全な path で plan の role の付与を照らす。付与の一覧が決まらなければ落とす。
test_violation_attached_with_path if {
	has(p.deny, "[PLAN-DIORG-04]") with input as with_exclusive(["arn:aws:iam::123456789012:policy/governance/tabp-admin-ci-apply-identity-governance-5"], "/governance/") with data.policy_plan as plan_role_decl
	not has(p.deny, "[PLAN-DIORG-04]") with input as with_exclusive(["arn:aws:iam::123456789012:policy/tabp-admin-ci-apply-identity-governance-5"], "/governance/") with data.policy_plan as plan_role_decl
}

test_violation_exclusive_unknown if {
	has(p.deny, "[PLAN-DIORG-00]") with input as with_exclusive(["arn:aws:iam::123456789012:policy/tabp-admin-ci-governance-read-3", null], "/") with data.policy_plan as plan_role_decl
}

test_violation_declaration_missing if {
	has(p.deny, "[PLAN-DIORG-00]") with input as ok_world with data.policy_plan as {"documents": decl.documents, "deployment_identity": {"apply_identity_role": decl.deployment_identity.apply_identity_role}}
}

# 委任管理者の文を別の policy に置くと、組織の wildcard を通さない。
test_violation_delegated_admin_in_other_policy if {
	moved := [{"path": "deployment-identity.json", "contents": {"resource_changes": [
		doc(ai_inline, "aws_iam_role_policy", []),
		doc(gov, "aws_iam_policy", ok_delegated),
		doc(gov2, "aws_iam_policy", []),
		doc(gov5, "aws_iam_policy", ok_structure),
		doc(gov6, "aws_iam_policy", ok_policies),
		doc(read3, "aws_iam_policy", ok_read),
		doc(plan_inline, "aws_iam_role_policy", []),
	]}}]
	has(p.deny, "[PLAN-DIORG-03]") with input as moved with data.policy_plan as decl
}

test_violation_delegated_admin_principal_wildcard if {
	wild := [{"Sid": "RegisterDelegatedAdministrators", "Effect": "Allow", "Action": ["organizations:RegisterDelegatedAdministrator"], "Resource": [concat("", [pre, "account/o-*/*"])], "Condition": {"StringEquals": {"organizations:ServicePrincipal": ["*"]}}}]
	has(p.deny, "[PLAN-DIORG-03]") with input as world(ok_structure, ok_policies, wild, ok_read, []) with data.policy_plan as decl
}

test_violation_declared_policy_not_attached if {
	bad := json.patch(decl, [{"op": "replace", "path": "/deployment_identity/organization_policies/structure", "value": concat("", [m, "aws_iam_policy.unattached[0]"])}])
	has(p.deny, "[PLAN-DIORG-00]") with input as ok_world with data.policy_plan as bad
}

test_violation_same_structure_and_policies if {
	bad := json.patch(decl, [{"op": "replace", "path": "/deployment_identity/organization_policies/policies", "value": gov5}])
	has(p.deny, "[PLAN-DIORG-00]") with input as ok_world with data.policy_plan as bad
}
