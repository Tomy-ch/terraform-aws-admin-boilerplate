package plan.env_deployment_identity_plan_reads_test

import data.plan.env_deployment_identity_plan_reads as p

prefix := "module.deployment_identity.module.github_oidc"

pkg := "plan.env_deployment_identity_plan_reads"

roots := ["env-a-identity", "env-b-identity"]

env_roots := {
	"env-a-identity": {"dir": "env/a/identity", "namespaces": ["plan.env_guardduty_wiring", pkg]},
	"env-b-identity": {"dir": "env/b/identity", "namespaces": ["plan.env_guardduty_wiring", pkg]},
}

root_values := {
	"env-a-identity": {"partition": "aws", "region": "ap-northeast-1", "account_id": "111111111111", "management_account": "111111111111", "env": "a"},
	"env-b-identity": {"partition": "aws", "region": "ap-northeast-1", "account_id": "222222222222", "management_account": "111111111111", "env": "b"},
}

inline_address := "aws_iam_role_policy.this[\"plan\"]"

managed_address := "aws_iam_policy.read[0]"

state_resources := ["arn:{partition}:s3:::tabp-{env}-tfstate-{account_id}-{region}-an/identity/terraform.tfstate"]

state_statement := {"address": inline_address, "sid": "ReadState", "roots": roots, "actions": ["s3:GetObject"], "resources": state_resources, "condition": null}

folder_statement := {
	"address": managed_address, "sid": "ReadFolders", "roots": ["env-a-identity"], "actions": ["s3:GetObject", "s3:GetObjectTagging"],
	"resources": ["arn:{partition}:s3:::tabp-{env}-gd-{account_id}/AWSLogs/*/"],
	"condition": {"StringEquals": {"s3:ResourceAccount": "{account_id}"}},
}

reads := {
	"roots": roots,
	"policies": {
		inline_address: [{"roots": roots, "actions": ["s3:GetObject", "s3:PutObject", "iam:GetRole"]}],
		managed_address: [{"roots": ["env-a-identity"], "actions": ["s3:GetObject", "s3:GetObjectTagging", "sns:GetTopicAttributes"]}],
	},
	"data_actions": ["s3:GetObject", "logs:GetLogEvents"],
	"data_statements": [state_statement, folder_statement],
}

decl_of(r) := {
	"plan_format_version": "1.2",
	"env_mock_roots": env_roots,
	"deployment_identity_wildcard_allows": {"root_values": root_values},
	"deployment_identity": {"plan_role": {"role": sprintf("%s.aws_iam_role.this[\"plan\"]", [prefix]), "policy": sprintf("%s.%s", [prefix, inline_address]), "managed_policies": [sprintf("%s.%s", [prefix, managed_address])]}},
	"deployment_identity_plan_reads": r,
}

replacing(key, value) := object.union(object.remove(reads, [key]), {key: value})

doc(statements) := json.marshal({"Version": "2012-10-17", "Statement": statements})

rc(address, type, name, statements) := {"address": sprintf("%s.%s", [prefix, address]), "type": type, "change": {"actions": ["create"], "after": {"name": name, "policy": doc(statements)}, "after_unknown": {}}}

plain(address, type, after) := {"address": sprintf("%s.%s", [prefix, address]), "type": type, "change": {"actions": ["create"], "after": after, "after_unknown": {}}}

# plan の role と、付く policy を残す排他（root ごとの plan の role の名前は ci-plan-<env>）。
role_of(env) := plain("aws_iam_role.this[\"plan\"]", "aws_iam_role", {"name": sprintf("ci-plan-%s", [env])})

inline_exclusive(env, names) := plain("aws_iam_role_policies_exclusive.this[\"plan\"]", "aws_iam_role_policies_exclusive", {"role_name": sprintf("ci-plan-%s", [env]), "policy_names": names})

managed_exclusive(env, arns) := plain("aws_iam_role_policy_attachments_exclusive.this[\"plan\"]", "aws_iam_role_policy_attachments_exclusive", {"role_name": sprintf("ci-plan-%s", [env]), "policy_arns": arns})

read_arn := "arn:aws:iam::111111111111:policy/tabp-a-read"

attachment(env) := attachment_to(env, read_arn)

attachment_to(env, arn) := plain("aws_iam_role_policy_attachment.plan_read[0]", "aws_iam_role_policy_attachment", {"role": sprintf("ci-plan-%s", [env]), "policy_arn": arn})

wiring_a := [role_of("a"), inline_exclusive("a", ["plan"]), managed_exclusive("a", [read_arn]), attachment("a")]

wiring_b := [role_of("b"), inline_exclusive("b", ["plan"]), managed_exclusive("b", [])]

file(root, rcs) := {"path": sprintf("tmp/tf-policy/env/inputs/%s.json", [root]), "contents": {"plan_format_version": "1.2", "resource_changes": rcs}}

state(account, env) := {"Sid": "ReadState", "Effect": "Allow", "Action": "s3:GetObject", "Resource": sprintf("arn:aws:s3:::tabp-%s-tfstate-%s-ap-northeast-1-an/identity/terraform.tfstate", [env, account])}

write_output := {"Sid": "WritePlanOutput", "Effect": "Allow", "Action": "s3:PutObject", "Resource": "arn:aws:s3:::tabp-a-tfplan/pr/*"}

get_role := {"Sid": "ReadRoles", "Effect": "Allow", "Action": ["iam:GetRole"], "Resource": "*"}

folders := {"Sid": "ReadFolders", "Effect": "Allow", "Action": ["s3:GetObjectTagging", "s3:GetObject"], "Resource": ["arn:aws:s3:::tabp-a-gd-111111111111/AWSLogs/*/"], "Condition": {"StringEquals": {"s3:ResourceAccount": ["111111111111"]}}}

topics := {"Sid": "ReadTopics", "Effect": "Allow", "Action": "sns:GetTopicAttributes", "Resource": "*"}

log_denial := {"Sid": "DenyAll", "Effect": "Deny", "Action": "logs:GetLogEvents", "Resource": "*"}

a_inline(statements) := rc(inline_address, "aws_iam_role_policy", "plan", statements)

a_managed(statements) := rc(managed_address, "aws_iam_policy", "tabp-a-read", statements)

valid_a := [a_inline([state("111111111111", "a"), write_output, get_role, log_denial]), a_managed([folders, topics])]

valid_b := [a_inline([state("222222222222", "b"), write_output, get_role])]

# inline の文書は、その root の plan の role に付ける。
on_role(r, env) := object.union(r, {"change": {"after": {"role": sprintf("ci-plan-%s", [env])}}}) if r.type == "aws_iam_role_policy"

else := r

file_a(rcs) := file("env-a-identity", array.concat(wiring_a, [on_role(r, "a") | some r in rcs]))

file_b(rcs) := file("env-b-identity", array.concat(wiring_b, [on_role(r, "b") | some r in rcs]))

valid := [file_a(valid_a), file_b(valid_b)]

with_a(rcs) := [file_a(rcs), file_b(valid_b)]

msgs_under(inp, r) := msgs if {
	msgs := p.deny with input as inp with data.policy_plan as decl_of(r) with p.management_root as "env-a-identity"
}

has(msgs, code) if {
	some m in msgs
	startswith(m, code)
}

# 宣言どおりなら落ちない。単要素の配列と文字列、Action の並びと大文字小文字、Deny の文は問わない。
test_pass_declared if {
	count(msgs_under(valid, reads)) == 0
	counted(valid)
}

# 空振りでないこと: 文書3件、Allow の文8件（Deny の1件を除く）、data の文3件を数える。
counted(inp) if {
	count(p.documents) == 3 with input as inp with data.policy_plan as decl_of(reads) with p.management_root as "env-a-identity"
	count(p.allow_statements) == 8 with input as inp with data.policy_plan as decl_of(reads) with p.management_root as "env-a-identity"
	count([a | some a in p.allow_statements; p.data_statement(a)]) == 3 with input as inp with data.policy_plan as decl_of(reads) with p.management_root as "env-a-identity"
}

# 退化した入力: 対象が数えられていることを、文と data の文の件数で確かめる。
test_counts_documents_and_data_statements if {
	count(p.documents) == 3 with input as valid with data.policy_plan as decl_of(reads)
	count([a | some a in p.allow_statements; p.data_statement(a)]) == 3 with input as valid with data.policy_plan as decl_of(reads)
}

test_violation_decl_shape if {
	every r in [
		null,
		object.remove(reads, ["data_actions"]),
		object.union(reads, {"extra": 1}),
		replacing("roots", []),
		replacing("roots", ["env-c-identity"]),
		replacing("policies", object.remove(reads.policies, [managed_address])),
		replacing("policies", object.union(reads.policies, {"aws_iam_policy.other": [{"roots": roots, "actions": ["s3:ListBucket"]}]})),
		replacing("policies", object.union(reads.policies, {inline_address: [{"roots": roots, "actions": ["s3:Get*"]}]})),
		replacing("policies", object.union(reads.policies, {inline_address: [{"roots": roots, "actions": ["s3:GetObject", "S3:GETOBJECT"]}]})),
		replacing("policies", object.union(reads.policies, {inline_address: [{"roots": roots, "actions": ["s3:GetObject"]}, {"roots": ["env-a-identity"], "actions": ["s3:PutObject"]}]})),
		replacing("policies", object.union(reads.policies, {inline_address: []})),
		replacing("data_actions", ["s3:GetObject", "s3:getobject"]),
		replacing("data_statements", [object.union(state_statement, {"actions": ["iam:GetRole"]})]),
		replacing("data_statements", [object.union(state_statement, {"address": "aws_iam_policy.other"})]),
		replacing("data_statements", [object.union(state_statement, {"sid": ""})]),
		replacing("data_statements", [object.union(state_statement, {"condition": {}})]),
		replacing("data_statements", [object.union(state_statement, {"condition": {"StringEquals": {"k": 1}}})]),
		replacing("data_statements", [object.remove(state_statement, ["condition"])]),
	] {
		has(msgs_under(valid, r), "[PLAN-PREAD-00]")
	}
}

# env_mock_roots への配線と root_values が無い root は宣言できない。
test_violation_root_not_wired if {
	d := object.union(object.remove(decl_of(reads), ["env_mock_roots"]), {"env_mock_roots": {"env-a-identity": env_roots["env-a-identity"], "env-b-identity": {"dir": "env/b/identity", "namespaces": ["plan.env_guardduty_wiring"]}}})
	has(p.deny, "[PLAN-PREAD-00]") with input as valid with data.policy_plan as d
	e := object.union(object.remove(decl_of(reads), ["deployment_identity_wildcard_allows"]), {"deployment_identity_wildcard_allows": {"root_values": {"env-a-identity": root_values["env-a-identity"]}}})
	has(p.deny, "[PLAN-PREAD-00]") with input as valid with data.policy_plan as e
}

test_violation_input_count if {
	has(msgs_under([file_a(valid_a)], reads), "[PLAN-PREAD-00] identity root env-b-identity の入力が 0 件です")
	has(msgs_under(array.concat(valid, [file_b(valid_b)]), reads), "[PLAN-PREAD-00] identity root env-b-identity の入力が 2 件です")
}

managed_with_change(change) := object.union(object.remove(a_managed([]), ["change"]), {"change": change})

with_unreadable(r) := with_a([a_inline([state("111111111111", "a"), write_output, get_role]), r])

test_violation_policy_after_missing if {
	has(msgs_under(with_unreadable(managed_with_change({"actions": ["create"]})), reads), "[PLAN-PREAD-00] tmp/tf-policy/env/inputs/env-a-identity.json: aws_iam_policy.read[0] の変更の after がありません")
}

test_violation_policy_json_unreadable if {
	every policy in [null, "{not json", "[]"] {
		has(msgs_under(with_unreadable(managed_with_change({"actions": ["create"], "after": {"name": "tabp-a-read", "policy": policy}})), reads), "[PLAN-PREAD-00] tmp/tf-policy/env/inputs/env-a-identity.json: aws_iam_policy.read[0] の policy が plan で決まらないか、JSON の文書として読めません")
	}
}

test_violation_statement_empty if {
	every body in [{"Statement": []}, {"Version": "2012-10-17"}] {
		has(msgs_under(with_unreadable(managed_with_change({"actions": ["create"], "after": {"name": "tabp-a-read", "policy": json.marshal(body)}})), reads), "[PLAN-PREAD-00] tmp/tf-policy/env/inputs/env-a-identity.json: aws_iam_policy.read[0] の policy に Statement がありません")
	}
}

# 入力のファイルがちょうど1件でも、形の版が違うか resource_changes が配列でなければ落ちる。
test_violation_plan_input_shape if {
	every contents in [{"plan_format_version": "1.1", "resource_changes": []}, {"plan_format_version": "1.2", "resource_changes": {}}, {"plan_format_version": "1.2"}] {
		bad := {"path": "tmp/tf-policy/env/inputs/env-b-identity.json", "contents": contents}
		has(msgs_under([file_a(valid_a), bad], reads), "[PLAN-PREAD-00] tmp/tf-policy/env/inputs/env-b-identity.json: plan_format_version が宣言の 1.2 でないか、resource_changes が配列ではありません")
	}
}

# 宣言のキーが無ければ、既定の null を通って形の誤りになる。
test_violation_missing_plan_reads_decl if {
	d := object.remove(decl_of(reads), ["deployment_identity_plan_reads"])
	has(p.deny, "[PLAN-PREAD-00] 宣言 data.policy_plan.deployment_identity_plan_reads が無いか") with input as valid with data.policy_plan as d
	e := object.remove(decl_of(reads), ["deployment_identity_wildcard_allows"])
	has(p.deny, "[PLAN-PREAD-00] 宣言 data.policy_plan.deployment_identity_plan_reads が無いか") with input as valid with data.policy_plan as e
}

# 宣言に無い Action は落ちる。宣言済みの Action でも、その root の集合に無ければ落ちる。
test_violation_undeclared_action if {
	extra := object.union(topics, {"Sid": "ReadLogs", "Action": "logs:GetLogEvents"})
	has(msgs_under(with_a([a_inline([state("111111111111", "a"), write_output, get_role]), a_managed([folders, topics, extra])]), reads), "[PLAN-PREAD-01] tmp/tf-policy/env/inputs/env-a-identity.json: aws_iam_policy.read[0] の Action logs:getlogevents")
	b_topics := [file_a(valid_a), file_b(array.concat(valid_b, [a_managed([topics])]))]
	has(msgs_under(b_topics, reads), "[PLAN-PREAD-01] tmp/tf-policy/env/inputs/env-b-identity.json: aws_iam_policy.read[0] の Action sns:gettopicattributes")
}

test_violation_not_action_or_unreadable_action if {
	every s in [
		{"Sid": "X", "Effect": "Allow", "NotAction": "iam:CreateRole", "Resource": "*"},
		{"Sid": "X", "Effect": "Allow", "Action": ["iam:GetRole", 1], "Resource": "*"},
		{"Sid": "X", "Effect": "Allow", "Action": [], "Resource": "*"},
		{"Sid": "X", "Effect": "Allow", "Resource": "*"},
	] {
		has(msgs_under(with_a([a_inline([state("111111111111", "a"), write_output, get_role, s]), a_managed([folders, topics])]), reads), "[PLAN-PREAD-01]")
	}
}

# 宣言にあって使われない Action と、付かなくなった policy は落ちる。
test_violation_unused_declaration if {
	has(msgs_under(with_a([a_inline([state("111111111111", "a"), write_output, get_role]), a_managed([folders])]), reads), "[PLAN-PREAD-02] 宣言の aws_iam_policy.read[0] の Action sns:gettopicattributes が、root env-a-identity")
	has(msgs_under(with_a([a_inline([state("111111111111", "a"), write_output, get_role])]), reads), "[PLAN-PREAD-02] 宣言の aws_iam_policy.read[0] が、root env-a-identity の入力にありません")
}

# data の Action を持つ文は、宣言の組とちょうど一致しなければ落ちる。
test_violation_data_statement_widened if {
	every s in [
		object.union(state("111111111111", "a"), {"Resource": ["arn:aws:s3:::tabp-a-tfstate-111111111111-ap-northeast-1-an/identity/terraform.tfstate", "arn:aws:s3:::tabp-b-tfstate-222222222222-ap-northeast-1-an/identity/terraform.tfstate"]}),
		object.union(state("111111111111", "a"), {"Resource": "arn:aws:s3:::tabp-a-tfstate-111111111111-ap-northeast-1-an/*"}),
		object.union(state("111111111111", "a"), {"Action": ["s3:GetObject", "iam:GetRole"]}),
		object.union(state("111111111111", "a"), {"Condition": {"StringEquals": {"s3:ResourceAccount": "111111111111"}}}),
		object.union(state("111111111111", "a"), {"Resource": []}),
		object.remove(state("111111111111", "a"), ["Resource"]),
		object.union(object.remove(state("111111111111", "a"), ["Resource"]), {"NotResource": "arn:aws:s3:::x/*"}),
	] {
		has(msgs_under(with_a([a_inline([s, write_output, get_role]), a_managed([folders, topics])]), reads), "[PLAN-PREAD-03] tmp/tf-policy/env/inputs/env-a-identity.json: aws_iam_role_policy.this[\"plan\"] の ReadState（root env-a-identity）")
	}
}

# Condition を外す・値を変える・演算子を変える・キーを足すと落ちる。
test_violation_data_statement_condition if {
	every c in [
		null,
		{"StringEquals": {"s3:ResourceAccount": "222222222222"}},
		{"StringLike": {"s3:ResourceAccount": "111111111111"}},
		{"StringEquals": {"s3:ResourceAccount": ["111111111111", "222222222222"]}},
		{"StringEquals": {"s3:ResourceAccount": "111111111111", "aws:PrincipalAccount": "111111111111"}},
	] {
		f := object.union(object.remove(folders, ["Condition"]), {k: v | some k, v in {"Condition": c}; v != null})
		has(msgs_under(with_a([a_inline([state("111111111111", "a"), write_output, get_role]), a_managed([f, topics])]), reads), "[PLAN-PREAD-03] tmp/tf-policy/env/inputs/env-a-identity.json: aws_iam_policy.read[0] の ReadFolders（root env-a-identity）")
	}
}

# folder を object 全体に広げると落ちる。
test_violation_data_statement_folder_widened if {
	f := object.union(folders, {"Resource": "arn:aws:s3:::tabp-a-gd-111111111111/*"})
	has(msgs_under(with_a([a_inline([state("111111111111", "a"), write_output, get_role]), a_managed([f, topics])]), reads), "[PLAN-PREAD-03] tmp/tf-policy/env/inputs/env-a-identity.json: aws_iam_policy.read[0] の ReadFolders（root env-a-identity）")
}

# data の Action を、宣言の無い別の文や Sid の無い文で足すと落ちる。
test_violation_undeclared_data_statement if {
	other := object.union(state("111111111111", "a"), {"Sid": "ReadMore"})
	has(msgs_under(with_a([a_inline([state("111111111111", "a"), other, write_output, get_role]), a_managed([folders, topics])]), reads), "[PLAN-PREAD-03] tmp/tf-policy/env/inputs/env-a-identity.json: aws_iam_role_policy.this[\"plan\"] の ReadMore は data を返す Action を持ちますが")
	no_sid := object.remove(state("111111111111", "a"), ["Sid"])
	has(msgs_under(with_a([a_inline([state("111111111111", "a"), no_sid, write_output, get_role]), a_managed([folders, topics])]), reads), "[PLAN-PREAD-03] tmp/tf-policy/env/inputs/env-a-identity.json: aws_iam_role_policy.this[\"plan\"] に、data を返す Action を持つ Sid の無い文があります")
}

# data_actions に挙げた Action は、いま使われていなくても、足された時点で文の宣言を求める。
test_violation_new_data_action_requires_statement if {
	logs := {"Sid": "ReadLogs", "Effect": "Allow", "Action": "logs:GetLogEvents", "Resource": "*"}
	r := replacing("policies", object.union(reads.policies, {managed_address: [{"roots": ["env-a-identity"], "actions": ["s3:GetObject", "s3:GetObjectTagging", "sns:GetTopicAttributes", "logs:GetLogEvents"]}]}))
	msgs := msgs_under(with_a([a_inline([state("111111111111", "a"), write_output, get_role]), a_managed([folders, topics, logs])]), r)
	has(msgs, "[PLAN-PREAD-03] tmp/tf-policy/env/inputs/env-a-identity.json: aws_iam_policy.read[0] の ReadLogs は data を返す Action を持ちますが")
	not has(msgs, "[PLAN-PREAD-01]")
}

# 宣言の data の文が入力に無いか、2つあれば落ちる。宣言の行の重なりも落ちる。
test_violation_declared_data_statement_missing if {
	has(msgs_under(with_a([a_inline([write_output, get_role]), a_managed([folders, topics])]), reads), "[PLAN-PREAD-04] data_statements の aws_iam_role_policy.this[\"plan\"] の ReadState が、root env-a-identity")
	twice := [file_a(valid_a), file_b([a_inline([state("222222222222", "b"), state("222222222222", "b"), write_output, get_role])])]
	has(msgs_under(twice, reads), "[PLAN-PREAD-04] data_statements の aws_iam_role_policy.this[\"plan\"] の ReadState が、root env-b-identity")
	dup := replacing("data_statements", [state_statement, folder_statement, object.union(state_statement, {"roots": ["env-a-identity"]})])
	has(msgs_under(valid, dup), "[PLAN-PREAD-04] data_statements に aws_iam_role_policy.this[\"plan\"] の ReadState の行が2つあります")
}

test_violation_unresolved_template if {
	r := replacing("data_statements", [object.union(state_statement, {"resources": ["arn:{partition}:s3:::{bucket}/x"]}), folder_statement])
	has(msgs_under(valid, r), "[PLAN-PREAD-04] data_statements の aws_iam_role_policy.this[\"plan\"] の ReadState の arn:{partition}:s3:::{bucket}/x を、root env-a-identity")
	c := replacing("data_statements", [state_statement, object.union(folder_statement, {"condition": {"StringEquals": {"s3:ResourceAccount": "{owner}"}}})])
	has(msgs_under(valid, c), "[PLAN-PREAD-04] data_statements の aws_iam_policy.read[0] の ReadFolders の {owner} を、root env-a-identity")
}

# 宣言の root の外の入力（workload root）は見ない。
test_pass_other_roots_ignored if {
	other := {"path": "tmp/tf-policy/env/inputs/env-security.json", "contents": {"plan_format_version": "1.2", "resource_changes": [a_inline([{"Sid": "X", "Effect": "Allow", "Action": "logs:GetLogEvents", "Resource": "*"}])]}}
	count(msgs_under(array.concat(valid, [other]), reads)) == 0
	counted(array.concat(valid, [other]))
}

# 消す policy の文書は数えない。
test_pass_removed_policy_ignored if {
	removed := object.union(object.remove(a_managed([]), ["change"]), {"change": {"actions": ["delete"], "after": null}})
	b := [file_a(valid_a), file_b(array.concat(valid_b, [removed]))]
	count(msgs_under(b, reads)) == 0
	counted(b)
}

bootstrap_assume := {"Sid": "AssumeBootstrapRead", "Effect": "Allow", "Action": "sts:AssumeRole", "Resource": "arn:aws:iam::333333333333:role/bootstrap/tabp-bootstrap-read"}

# 立ち上げの読み取りの role の引き受けは、宣言の集合の外に置く。ほかの Action と混ぜた文、別の role、文字列でない要素は外さない。
test_bootstrap_read_assume_exempt if {
	count(msgs_under(with_a(array.concat([a_inline([state("111111111111", "a"), write_output, get_role, bootstrap_assume])], [a_managed([folders, topics])])), reads)) == 0
	every s in [
		object.union(bootstrap_assume, {"Action": ["sts:AssumeRole", "iam:GetRole"]}),
		object.union(bootstrap_assume, {"Action": ["sts:AssumeRole", 1]}),
		object.union(bootstrap_assume, {"Resource": "arn:aws:iam::333333333333:role/OrganizationAccountAccessRole"}),
		object.union(bootstrap_assume, {"Resource": "*"}),
	] {
		has(msgs_under(with_a([a_inline([state("111111111111", "a"), write_output, get_role, s]), a_managed([folders, topics])]), reads), "[PLAN-PREAD-01]")
	}
}

# 宣言の data の文が、同じ Sid の data を持たない文に置き換わると落ちる（Action の集合が変わらなくても）。
test_violation_data_statement_replaced_by_same_sid if {
	replaced := {"Sid": "ReadState", "Effect": "Allow", "Action": "iam:GetRole", "Resource": "*"}
	other_state := object.union(state("111111111111", "a"), {"Sid": "ReadStateElsewhere"})
	r := replacing("data_statements", [state_statement, folder_statement, object.union(state_statement, {"sid": "ReadStateElsewhere", "roots": ["env-a-identity"]})])
	msgs := msgs_under(with_a([a_inline([replaced, other_state, write_output, get_role]), a_managed([folders, topics])]), r)
	has(msgs, "[PLAN-PREAD-04] data_statements の aws_iam_role_policy.this[\"plan\"] の ReadState が、root env-a-identity の入力で、宣言の Action・Resource・Condition の組と一致しない")
}

# env_mock_roots に在る identity root を宣言の roots から外すと落ちる。
test_violation_identity_root_left_out if {
	d := object.union(object.remove(decl_of(reads), ["env_mock_roots"]), {"env_mock_roots": object.union(env_roots, {"env-c-identity": {"dir": "env/c/identity", "namespaces": ["plan.env_guardduty_wiring", pkg]}})})
	has(p.deny, "[PLAN-PREAD-00]") with input as valid with data.policy_plan as d
	workload := object.union(object.remove(decl_of(reads), ["env_mock_roots"]), {"env_mock_roots": object.union(env_roots, {"env-c": {"dir": "env/c", "namespaces": ["plan.env_guardduty_wiring", pkg]}})})
	not has(p.deny, "[PLAN-PREAD-00]") with input as valid with data.policy_plan as workload
}

# plan の role に実際に付く policy を照らす。
test_violation_attachments if {
	extra_arn := managed_exclusive("a", [read_arn, "arn:aws:iam::111111111111:policy/tabp-a-other"])
	has(msgs_under([file("env-a-identity", array.concat([role_of("a"), inline_exclusive("a", ["plan"]), extra_arn, attachment("a")], [on_role(r, "a") | some r in valid_a])), file_b(valid_b)], reads), "[PLAN-PREAD-05] root env-a-identity の plan の role の managed policy の排他")
	not_attached := managed_exclusive("a", [])
	has(msgs_under([file("env-a-identity", array.concat([role_of("a"), inline_exclusive("a", ["plan"]), not_attached, attachment("a")], [on_role(r, "a") | some r in valid_a])), file_b(valid_b)], reads), "[PLAN-PREAD-05] root env-a-identity の plan の role の managed policy の排他 [] が")
	unknown := managed_exclusive("a", null)
	has(msgs_under([file("env-a-identity", array.concat([role_of("a"), inline_exclusive("a", ["plan"]), unknown, attachment("a")], [on_role(r, "a") | some r in valid_a])), file_b(valid_b)], reads), "[PLAN-PREAD-05] root env-a-identity の plan の role の managed policy の排他の policy_arns が")
	inline_extra := inline_exclusive("a", ["plan", "extra"])
	has(msgs_under([file("env-a-identity", array.concat([role_of("a"), inline_extra, managed_exclusive("a", [read_arn]), attachment("a")], [on_role(r, "a") | some r in valid_a])), file_b(valid_b)], reads), "[PLAN-PREAD-05] root env-a-identity の plan の role の inline policy の排他")
}

test_violation_attachment_wiring_missing if {
	has(msgs_under([file("env-a-identity", array.concat([inline_exclusive("a", ["plan"]), managed_exclusive("a", [read_arn])], valid_a)), file_b(valid_b)], reads), "[PLAN-PREAD-05] root env-a-identity の入力に、plan の role")
	has(msgs_under([file("env-a-identity", array.concat([role_of("a"), managed_exclusive("a", [read_arn])], valid_a)), file_b(valid_b)], reads), "[PLAN-PREAD-05] root env-a-identity の plan の role の aws_iam_role_policies_exclusive が 0 件です")
	twice := [role_of("a"), inline_exclusive("a", ["plan"]), managed_exclusive("a", [read_arn]), object.union(managed_exclusive("a", [read_arn]), {"address": "x"})]
	has(msgs_under([file("env-a-identity", array.concat(twice, valid_a)), file_b(valid_b)], reads), "[PLAN-PREAD-05] root env-a-identity の plan の role の aws_iam_role_policy_attachments_exclusive が 2 件です")
}

# 立ち上げの読み取りの role の引き受けを外すのは、inline の plan の policy の文だけである。
test_bootstrap_read_assume_only_inline if {
	has(msgs_under(with_a([a_inline([state("111111111111", "a"), write_output, get_role]), a_managed([folders, topics, bootstrap_assume])]), reads), "[PLAN-PREAD-01] tmp/tf-policy/env/inputs/env-a-identity.json: aws_iam_policy.read[0] の Action sts:assumerole")
}

# 排他の ARN は partition・アカウント・名前まで照らす。名前の決まらない文書は落とす。
test_violation_attachment_arn_and_name if {
	every arn in ["arn:aws:iam::222222222222:policy/tabp-a-read", "arn:aws-cn:iam::111111111111:policy/tabp-a-read", "arn:aws:iam::111111111111:policy/x/tabp-a-read", "arn:aws:iam::111111111111:policy/plan"] {
		w := [role_of("a"), inline_exclusive("a", ["plan"]), managed_exclusive("a", [arn]), attachment("a")]
		has(msgs_under([file("env-a-identity", array.concat(w, [on_role(r, "a") | some r in valid_a])), file_b(valid_b)], reads), "[PLAN-PREAD-05] root env-a-identity の plan の role の managed policy の排他")
	}
	nameless := object.union(a_managed([folders, topics]), {"change": {"after": {"name": null}}})
	has(msgs_under(with_a([a_inline([state("111111111111", "a"), write_output, get_role]), nameless]), reads), "[PLAN-PREAD-05] tmp/tf-policy/env/inputs/env-a-identity.json: aws_iam_policy.read[0] の名前が plan で決まらないか空です")
	not has(msgs_under(with_a([a_inline([state("111111111111", "a"), write_output, get_role]), nameless]), reads), "[PLAN-PREAD-05] root env-a-identity の宣言の managed policy の文書")
}

# 付け先: 宣言の inline の文書が別の role に付く、宣言の外の inline の文書が付く、個別の attachment の数が合わない。
test_violation_attachment_targets if {
	elsewhere := object.union(a_inline([state("111111111111", "a"), write_output, get_role]), {"change": {"after": {"role": "ci-other"}}})
	has(msgs_under([file("env-a-identity", array.concat(wiring_a, [elsewhere, a_managed([folders, topics])])), file_b(valid_b)], reads), "[PLAN-PREAD-05] tmp/tf-policy/env/inputs/env-a-identity.json: aws_iam_role_policy.this[\"plan\"] が plan の role（ci-plan-a）に付きません")
	other_inline := plain("aws_iam_role_policy.other", "aws_iam_role_policy", {"role": "ci-plan-a", "name": "other", "policy": doc([topics])})
	has(msgs_under(with_a(array.concat(valid_a, [other_inline])), reads), "[PLAN-PREAD-05] root env-a-identity の plan の role に、宣言の外の inline policy module.deployment_identity.module.github_oidc.aws_iam_role_policy.other が付きます")
	extra_attachment := object.union(attachment("a"), {"address": sprintf("%s.aws_iam_role_policy_attachment.plan_extra", [prefix])})
	has(msgs_under(with_a(array.concat(valid_a, [extra_attachment])), reads), "[PLAN-PREAD-05] root env-a-identity の plan の role への個別の attachment の policy_arn")
	has(msgs_under([file("env-a-identity", array.concat([role_of("a"), inline_exclusive("a", ["plan"]), managed_exclusive("a", [read_arn])], [on_role(r, "a") | some r in valid_a])), file_b(valid_b)], reads), "[PLAN-PREAD-05] root env-a-identity の plan の role への個別の attachment の policy_arn [] が")
}

# 引き受けを外すのは管理アカウントの root だけで、メンバーの root では落とす。
test_bootstrap_read_assume_only_management if {
	has(msgs_under([file_a(valid_a), file_b([a_inline([state("222222222222", "b"), write_output, get_role, bootstrap_assume])])], reads), "[PLAN-PREAD-01] tmp/tf-policy/env/inputs/env-b-identity.json: aws_iam_role_policy.this[\"plan\"] の Action sts:assumerole")
}

# 個別の attachment は、宣言の managed policy の文書と1つずつ対になる。数が同じでも別の policy を指せば落ちる。
test_violation_attachment_points_elsewhere if {
	every arn in ["arn:aws:iam::111111111111:policy/tabp-a-apply", null, "arn:aws:iam::111111111111:policy/plan"] {
		w := [role_of("a"), inline_exclusive("a", ["plan"]), managed_exclusive("a", [read_arn]), attachment_to("a", arn)]
		has(msgs_under([file("env-a-identity", array.concat(w, [on_role(r, "a") | some r in valid_a])), file_b(valid_b)], reads), "[PLAN-PREAD-05] root env-a-identity の plan の role への個別の attachment の policy_arn")
	}
}

# module の外の inline policy が plan の role に付いても落ちる。
test_violation_inline_outside_module if {
	outside := {"address": "module.other.aws_iam_role_policy.extra", "type": "aws_iam_role_policy", "change": {"actions": ["create"], "after": {"role": "ci-plan-a", "name": "extra", "policy": doc([topics])}, "after_unknown": {}}}
	has(msgs_under(with_a(array.concat(valid_a, [outside])), reads), "[PLAN-PREAD-05] root env-a-identity の plan の role に、宣言の外の inline policy module.other.aws_iam_role_policy.extra が付きます")
}

# 管理アカウントの root は env-admin-identity の名前で決まる（mock の ID の一致では決めない）。
test_management_root_by_name if {
	p.management_root_name("env-admin-identity")
	not p.management_root_name("env-dev-identity")
	has(p.deny, "[PLAN-PREAD-01]") with input as with_a([a_inline([state("111111111111", "a"), write_output, get_role, bootstrap_assume]), a_managed([folders, topics])]) with data.policy_plan as decl_of(reads)
}

# 2つの managed policy の文書が同じ名前なら、ARN が重なって対を数えられないので落とす。
test_violation_duplicate_managed_name if {
	r := replacing("policies", object.union(reads.policies, {"aws_iam_policy.read_2[0]": [{"roots": ["env-a-identity"], "actions": ["sns:GetTopicAttributes"]}]}))
	d := object.union(decl_of(r), {"deployment_identity": {"plan_role": {"managed_policies": [sprintf("%s.%s", [prefix, managed_address]), sprintf("%s.aws_iam_policy.read_2[0]", [prefix])]}}})
	twin := rc("aws_iam_policy.read_2[0]", "aws_iam_policy", "tabp-a-read", [topics])
	msgs := p.deny with input as with_a(array.concat(valid_a, [twin])) with data.policy_plan as d with p.management_root as "env-a-identity"
	has(msgs, "[PLAN-PREAD-05] root env-a-identity の宣言の managed policy の文書 2 件から、重ならない ARN が 1 件しか組めません")
}

# 正常な Action・Resource を残したまま NotAction・NotResource を足しても落ちる。
test_violation_action_and_notaction if {
	s := object.union(get_role, {"NotAction": "iam:CreateRole"})
	has(msgs_under(with_a([a_inline([state("111111111111", "a"), write_output, s]), a_managed([folders, topics])]), reads), "[PLAN-PREAD-01] tmp/tf-policy/env/inputs/env-a-identity.json: aws_iam_role_policy.this[\"plan\"] の Allow \"ReadRoles\" の Action が、文字列か文字列の配列でないか、NotAction を持ちます")
}

test_violation_resource_and_notresource if {
	s := object.union(state("111111111111", "a"), {"NotResource": "arn:aws:s3:::x/*"})
	has(msgs_under(with_a([a_inline([s, write_output, get_role]), a_managed([folders, topics])]), reads), "[PLAN-PREAD-03] tmp/tf-policy/env/inputs/env-a-identity.json: aws_iam_role_policy.this[\"plan\"] の ReadState（root env-a-identity）")
}

# data の文の宣言の件数（0件・2件）は 03 の件数の診断で、入力の文の件数は 04 の診断で区別する。
test_violation_data_statement_declaration_count if {
	other := object.union(state("111111111111", "a"), {"Sid": "ReadMore"})
	has(msgs_under(with_a([a_inline([state("111111111111", "a"), other, write_output, get_role]), a_managed([folders, topics])]), reads), "[PLAN-PREAD-03] tmp/tf-policy/env/inputs/env-a-identity.json: aws_iam_role_policy.this[\"plan\"] の ReadMore は data を返す Action を持ちますが、data_statements に root env-a-identity の行がちょうど1つありません（0 件）")
	dup := replacing("data_statements", [state_statement, folder_statement, object.union(state_statement, {"roots": ["env-a-identity"]})])
	has(msgs_under(valid, dup), "[PLAN-PREAD-03] tmp/tf-policy/env/inputs/env-a-identity.json: aws_iam_role_policy.this[\"plan\"] の ReadState は data を返す Action を持ちますが、data_statements に root env-a-identity の行がちょうど1つありません（2 件）")
	has(msgs_under(with_a([a_inline([write_output, get_role]), a_managed([folders, topics])]), reads), "[PLAN-PREAD-04] data_statements の aws_iam_role_policy.this[\"plan\"] の ReadState が、root env-a-identity の入力に Allow の文としてちょうど1つありません")
}

# 観測側の Action の大文字小文字は問わない。綴りを1文字ずらせば宣言に無い Action になる。宣言側は小文字にして重ねられない。
test_case_variant_actions if {
	upper := object.union(get_role, {"Action": ["IAM:GETROLE"]})
	count(msgs_under(with_a([a_inline([state("111111111111", "a"), write_output, upper]), a_managed([folders, topics])]), reads)) == 0
	typo := object.union(get_role, {"Action": ["iam:GetRoles"]})
	has(msgs_under(with_a([a_inline([state("111111111111", "a"), write_output, typo]), a_managed([folders, topics])]), reads), "[PLAN-PREAD-01] tmp/tf-policy/env/inputs/env-a-identity.json: aws_iam_role_policy.this[\"plan\"] の Action iam:getroles")
	r := replacing("policies", object.union(reads.policies, {inline_address: [{"roots": roots, "actions": ["s3:GetObject", "s3:GETOBJECT", "s3:PutObject", "iam:GetRole"]}]}))
	has(msgs_under(valid, r), "[PLAN-PREAD-00]")
}

# 1つの address で root ごとに違う集合を宣言できる。片方の root の Action を入れ替えると、その root だけで 01 と 02 が落ちる。
test_plan_actions_follow_root_variant if {
	r := replacing("policies", object.union(reads.policies, {inline_address: [
		{"roots": ["env-a-identity"], "actions": ["s3:GetObject", "s3:PutObject", "iam:GetRole"]},
		{"roots": ["env-b-identity"], "actions": ["s3:GetObject", "s3:PutObject", "iam:ListRoles"]},
	]}))
	list_roles := object.union(get_role, {"Action": "iam:ListRoles"})
	b := [file_a(valid_a), file_b([a_inline([state("222222222222", "b"), write_output, list_roles])])]
	count(msgs_under(b, r)) == 0
	msgs := msgs_under(valid, r)
	has(msgs, "[PLAN-PREAD-01] tmp/tf-policy/env/inputs/env-b-identity.json: aws_iam_role_policy.this[\"plan\"] の Action iam:getrole")
	has(msgs, "[PLAN-PREAD-02] 宣言の aws_iam_role_policy.this[\"plan\"] の Action iam:listroles が、root env-b-identity")
	not has(msgs, "[PLAN-PREAD-01] tmp/tf-policy/env/inputs/env-a-identity.json")
}

# 排他の件数は型ごとに見る。plan の role の名前が決まらなければ落ちる。
test_violation_exclusive_counts_by_type if {
	no_managed := [role_of("a"), inline_exclusive("a", ["plan"]), attachment("a")]
	has(msgs_under([file("env-a-identity", array.concat(no_managed, [on_role(r, "a") | some r in valid_a])), file_b(valid_b)], reads), "[PLAN-PREAD-05] root env-a-identity の plan の role の aws_iam_role_policy_attachments_exclusive が 0 件です")
	two_inline := [role_of("a"), inline_exclusive("a", ["plan"]), object.union(inline_exclusive("a", ["plan"]), {"address": "y"}), managed_exclusive("a", [read_arn]), attachment("a")]
	has(msgs_under([file("env-a-identity", array.concat(two_inline, [on_role(r, "a") | some r in valid_a])), file_b(valid_b)], reads), "[PLAN-PREAD-05] root env-a-identity の plan の role の aws_iam_role_policies_exclusive が 2 件です")
	nameless_role := object.union(plain("aws_iam_role.this[\"plan\"]", "aws_iam_role", {}), {"change": {"after_unknown": {"name": true}}})
	has(msgs_under([file("env-a-identity", array.concat([nameless_role, inline_exclusive("a", ["plan"]), managed_exclusive("a", [read_arn]), attachment("a")], [on_role(r, "a") | some r in valid_a])), file_b(valid_b)], reads), "[PLAN-PREAD-05] root env-a-identity の入力に、plan の role")
}

# sample:begin
# サンプルだけが足す Action は、その address と root の宣言に加わる。足した Action が使われなければ 02 で落ちる。
test_sample_actions_join_declaration if {
	queues := {"Sid": "ReadQueues", "Effect": "Allow", "Action": "sqs:GetQueueAttributes", "Resource": "*"}
	inp := with_a([a_inline([state("111111111111", "a"), write_output, get_role]), a_managed([folders, topics, queues])])
	count(p.deny) == 0 with input as inp with data.policy_plan as decl_of(reads) with p.management_root as "env-a-identity" with data.plan.lib.sample_plan_read_actions_for as sample_for
	has(p.deny, "[PLAN-PREAD-02] 宣言の aws_iam_policy.read[0] の Action sqs:getqueueattributes が、root env-a-identity") with input as valid with data.policy_plan as decl_of(reads) with p.management_root as "env-a-identity" with data.plan.lib.sample_plan_read_actions_for as sample_for
}

sample_for(address, root) := {"sqs:getqueueattributes"} if {
	address == managed_address
	root == "env-a-identity"
} else := set()

# サンプルの宣言と宣言（JSON）の同じ address と root に同じ Action を書くと落ちる（大文字小文字を問わない）。
test_violation_sample_action_also_declared if {
	r := replacing("policies", object.union(reads.policies, {managed_address: [{"roots": ["env-a-identity"], "actions": ["s3:GetObject", "s3:GetObjectTagging", "sns:GetTopicAttributes", "sqs:GETQUEUEATTRIBUTES"]}]}))
	has(p.deny, "[PLAN-PREAD-00] 宣言の aws_iam_policy.read[0] の sqs:GETQUEUEATTRIBUTES（root env-a-identity）は、サンプルの宣言") with input as valid with data.policy_plan as decl_of(r) with p.management_root as "env-a-identity" with data.plan.lib.sample_plan_read_actions_for as sample_for
}
# sample:end
