package plan.organization_baseline_parent_test

import data.plan.organization_baseline_parent as p

org := "module.organization_baseline.module.organization.aws_organizations_organization.this"

gov := "module.deployment_identity.module.github_oidc.aws_iam_policy.governance_5[0]"

ou_addr := "module.organization_baseline.module.organization.aws_organizations_organizational_unit.workloads[\"Child\"]"

acct_addr := "module.organization_baseline.module.organization.aws_organizations_account.this[\"dev\"]"

decl := {"organization_baseline": {"organization": org, "governance_policy": gov}}

prefix := "arn:aws:organizations::123456789012:"

body := {"Version": "2012-10-17", "Statement": [
	{"Sid": "CreateOrganizationalUnits", "Effect": "Allow", "Action": "organizations:CreateOrganizationalUnit", "Resource": [concat("", [prefix, "root/o-exampleorg1/r-ab12"]), concat("", [prefix, "ou/o-exampleorg1/ou-ab12-00000001"])]},
	{"Sid": "MoveMemberAccountParents", "Effect": "Allow", "Action": "organizations:MoveAccount", "Resource": [concat("", [prefix, "root/o-exampleorg1/r-ab12"]), concat("", [prefix, "ou/o-exampleorg1/ou-ab12-npd00001"])]},
	{"Sid": "MoveMemberAccounts", "Effect": "Allow", "Action": "organizations:MoveAccount", "Resource": [concat("", [prefix, "account/o-exampleorg1/*"])]},
]}

org_values := {"id": "o-exampleorg1", "arn": "arn:aws:organizations::123456789012:organization/o-exampleorg1", "roots": [{"id": "r-ab12", "arn": "arn:aws:organizations::123456789012:root/o-exampleorg1/r-ab12"}]}

prior(policy) := {"values": {"root_module": {"child_modules": [
	{"resources": [{"address": org, "mode": "managed", "type": "aws_organizations_organization", "values": org_values}]},
	{"child_modules": [{"resources": [{"address": gov, "mode": "managed", "type": "aws_iam_policy", "values": {"policy": policy}}]}]},
]}}}

change(address, type, actions, before, after, unknown) := {"address": address, "type": type, "mode": "managed", "change": {"actions": actions, "before": before, "after": after, "after_unknown": unknown}}

file(changes, prior_state) := [{"path": "admin-identity.json", "contents": {"resource_changes": changes, "prior_state": prior_state}}]

ok_prior := prior(json.marshal(body))

new_ou(parent) := change(ou_addr, "aws_organizations_organizational_unit", ["create"], null, {"parent_id": parent}, {})

new_account(parent) := change(acct_addr, "aws_organizations_account", ["create"], null, {"parent_id": parent}, {})

has(msgs, id) if {
	some m in msgs
	startswith(m, id)
}

test_pass_child_ou_under_promoted_parent if {
	count(p.deny) == 0 with input as file([new_ou("ou-ab12-00000001")], ok_prior) with data.policy_plan as decl
}

test_pass_ou_under_root if {
	count(p.deny) == 0 with input as file([new_ou("r-ab12")], ok_prior) with data.policy_plan as decl
}

test_pass_account_into_allowed_ou if {
	count(p.deny) == 0 with input as file([new_account("ou-ab12-npd00001")], ok_prior) with data.policy_plan as decl
}

test_violation_ou_parent_unknown if {
	unknown_parent := change(ou_addr, "aws_organizations_organizational_unit", ["create"], null, {}, {"parent_id": true})
	has(p.deny, "[PLAN-OBP-01]") with input as file([unknown_parent], ok_prior) with data.policy_plan as decl
}

test_violation_account_parent_unknown if {
	unknown_parent := change(acct_addr, "aws_organizations_account", ["create"], null, {}, {"parent_id": true})
	has(p.deny, "[PLAN-OBP-01]") with input as file([unknown_parent], ok_prior) with data.policy_plan as decl
}

test_violation_parent_missing if {
	missing := change(ou_addr, "aws_organizations_organizational_unit", ["create"], null, {}, {})
	has(p.deny, "[PLAN-OBP-01]") with input as file([missing], ok_prior) with data.policy_plan as decl
}

test_violation_parent_not_in_prior_policy if {
	has(p.deny, "[PLAN-OBP-02]") with input as file([new_ou("ou-ab12-zzz00001")], ok_prior) with data.policy_plan as decl
}

# MoveAccount の Resource に在る親でも、CreateOrganizationalUnit の Resource に無ければ OU の親にできない。
test_violation_parent_allowed_for_other_action if {
	has(p.deny, "[PLAN-OBP-02]") with input as file([new_ou("ou-ab12-npd00001")], ok_prior) with data.policy_plan as decl
}

test_violation_pattern_resource_not_parent if {
	has(p.deny, "[PLAN-OBP-02]") with input as file([new_account("123456789012")], ok_prior) with data.policy_plan as decl
}

test_violation_conditioned_allow_not_parent if {
	conditioned := {"Version": "2012-10-17", "Statement": [{"Effect": "Allow", "Action": "organizations:CreateOrganizationalUnit", "Resource": concat("", [prefix, "ou/o-exampleorg1/ou-ab12-00000001"]), "Condition": {"Bool": {"aws:SecureTransport": "true"}}}]}
	has(p.deny, "[PLAN-OBP-02]") with input as file([new_ou("ou-ab12-00000001")], prior(json.marshal(conditioned))) with data.policy_plan as decl
}

test_violation_account_moved_to_unallowed_parent if {
	moved := change(acct_addr, "aws_organizations_account", ["update"], {"parent_id": "ou-ab12-npd00001"}, {"parent_id": "ou-ab12-zzz00001"}, {})
	has(p.deny, "[PLAN-OBP-02]") with input as file([moved], ok_prior) with data.policy_plan as decl
}

test_pass_account_update_without_move if {
	renamed := change(acct_addr, "aws_organizations_account", ["update"], {"parent_id": "ou-ab12-zzz00001"}, {"parent_id": "ou-ab12-zzz00001"}, {})
	count(p.deny) == 0 with input as file([renamed], ok_prior) with data.policy_plan as decl
}

test_violation_replace_includes_create if {
	replaced := change(ou_addr, "aws_organizations_organizational_unit", ["delete", "create"], {"parent_id": "ou-ab12-00000001"}, {"parent_id": "ou-ab12-zzz00001"}, {})
	has(p.deny, "[PLAN-OBP-02]") with input as file([replaced], ok_prior) with data.policy_plan as decl
}

test_violation_prior_governance_missing if {
	no_gov := {"values": {"root_module": {"resources": [{"address": org, "mode": "managed", "type": "aws_organizations_organization", "values": org_values}]}}}
	has(p.deny, "[PLAN-OBP-00]") with input as file([new_ou("ou-ab12-00000001")], no_gov) with data.policy_plan as decl
}

test_violation_prior_governance_unreadable if {
	has(p.deny, "[PLAN-OBP-00]") with input as file([new_ou("ou-ab12-00000001")], prior("{")) with data.policy_plan as decl
}

test_violation_governance_not_declared if {
	has(p.deny, "[PLAN-OBP-00]") with input as file([new_ou("ou-ab12-00000001")], ok_prior) with data.policy_plan as {"organization_baseline": {"organization": org}}
}

# 段4 の組織を作る plan と、mock の reference の入力は、変更前の state に組織が無い。
test_pass_no_prior_organization if {
	unknown_parent := change(ou_addr, "aws_organizations_organizational_unit", ["create"], null, {}, {"parent_id": true})
	count(p.deny) == 0 with input as file([unknown_parent], {}) with data.policy_plan as decl
}

# 末尾の ID が同じでも、別の組織の OU の ARN は親を許さない。
test_violation_same_tail_other_organization if {
	other := {"Version": "2012-10-17", "Statement": [{"Effect": "Allow", "Action": "organizations:CreateOrganizationalUnit", "Resource": [concat("", [prefix, "ou/o-otherorg22/ou-ab12-00000001"])]}]}
	has(p.deny, "[PLAN-OBP-02]") with input as file([new_ou("ou-ab12-00000001")], prior(json.marshal(other))) with data.policy_plan as decl
}

# 権限を移す最初の変更は、変更前の state に組織の構成の policy が無くても、OU とアカウントを変えなければ通す。
test_pass_no_prior_governance_without_targets if {
	no_gov := {"values": {"root_module": {"resources": [{"address": org, "mode": "managed", "type": "aws_organizations_organization", "values": org_values}]}}}
	count(p.deny) == 0 with input as file([], no_gov) with data.policy_plan as decl
}

# 組織の宣言が欠けるかずれると、変更前の組織が在る plan を見落とさず落とす。
test_violation_organization_not_declared if {
	has(p.deny, "[PLAN-OBP-00]") with input as file([new_ou("ou-ab12-00000001")], ok_prior) with data.policy_plan as {"organization_baseline": {"governance_policy": gov}}
}

test_violation_organization_address_moved if {
	has(p.deny, "[PLAN-OBP-00]") with input as file([], ok_prior) with data.policy_plan as {"organization_baseline": {"organization": "module.other.aws_organizations_organization.this", "governance_policy": gov}}
}

# 帯域外で許されていない OU へ移されたアカウントを、許されている OU へ戻す。移動元が policy に無いので apply は拒まれる。
test_violation_account_moved_from_unallowed_parent if {
	moved := change(acct_addr, "aws_organizations_account", ["update"], {"parent_id": "ou-ab12-zzz00001"}, {"parent_id": "ou-ab12-npd00001"}, {})
	msgs := p.deny with input as file([moved], ok_prior) with data.policy_plan as decl
	has_reason(msgs, "[PLAN-OBP-03]", "の移動元 ou-ab12-zzz00001 の完全な ARN は")
}

# 作ったアカウントは Root から移すので、Root が移動の親の Resource に無ければ落とす。
test_violation_new_account_root_not_move_parent if {
	no_root := {"Version": "2012-10-17", "Statement": [
		{"Sid": "MoveMemberAccountParents", "Effect": "Allow", "Action": "organizations:MoveAccount", "Resource": [concat("", [prefix, "ou/o-exampleorg1/ou-ab12-npd00001"])]},
		{"Sid": "MoveMemberAccounts", "Effect": "Allow", "Action": "organizations:MoveAccount", "Resource": [concat("", [prefix, "account/o-exampleorg1/*"])]},
	]}
	msgs := p.deny with input as file([new_account("ou-ab12-npd00001")], prior(json.marshal(no_root))) with data.policy_plan as decl
	has_reason(msgs, "[PLAN-OBP-03]", "の移動元 r-ab12 の完全な ARN は")
	not has(msgs, "[PLAN-OBP-02]")
}

# Root が1つに決まらなければ、作ったアカウントの移動元を決められないので落とす。
test_violation_move_source_without_single_root if {
	no_roots := {"values": {"root_module": {"child_modules": [
		{"resources": [{"address": org, "mode": "managed", "type": "aws_organizations_organization", "values": object.union(org_values, {"roots": []})}]},
		{"child_modules": [{"resources": [{"address": gov, "mode": "managed", "type": "aws_iam_policy", "values": {"policy": json.marshal(body)}}]}]},
	]}}}
	msgs := p.deny with input as file([new_account("ou-ab12-npd00001")], no_roots) with data.policy_plan as decl
	has_reason(msgs, "[PLAN-OBP-03]", "の移動元（変更前の親か、組織のただ1つの Root）を決められません")
}

has_reason(msgs, id, reason) if {
	some m in msgs
	startswith(m, id)
	contains(m, reason)
}

# 組織が既に在る（変更が変更前の値を持つ）のに、変更前の state から組織を読めなければ落とす。
test_violation_prior_state_unreadable if {
	existing := change(org, "aws_organizations_organization", ["no-op"], org_values, org_values, {})
	msgs := p.deny with input as file([existing, new_ou("ou-ab12-00000001")], {}) with data.policy_plan as decl
	has_reason(msgs, "[PLAN-OBP-00]", "変更前の state（prior_state.values）から読めません")
}

# 変更前の組織が在るのに、変更の一覧を読めなければ落とす。
test_violation_resource_changes_unreadable if {
	broken := [{"path": "admin-identity.json", "contents": {"resource_changes": {}, "prior_state": ok_prior}}]
	msgs := p.deny with input as broken with data.policy_plan as decl
	has_reason(msgs, "[PLAN-OBP-00]", "resource_changes が配列ではありません")
}
