package plan.env_deployment_identity_wildcard_allows_test

import data.plan.env_deployment_identity_wildcard_allows as p

prefix := "module.deployment_identity.module.github_oidc"

pkg := "plan.env_deployment_identity_wildcard_allows"

env_roots := {
	"env-a-identity": {"dir": "env/a/identity", "namespaces": ["plan.env_guardduty_wiring", pkg]},
	"env-b-identity": {"dir": "env/b/identity", "namespaces": ["plan.env_guardduty_wiring", pkg]},
}

decl_with(statements, groups) := {
	"plan_format_version": "1.2",
	"env_mock_roots": env_roots,
	"deployment_identity_wildcard_allows": {"roots": ["env-a-identity", "env-b-identity"], "exception_rows": ["R1"], "groups_in_progress": groups, "statements": statements},
}

wildcard := {"Sid": "ReadKeys", "Effect": "Allow", "Action": "kms:DescribeKey", "Resource": "arn:aws:kms:ap-northeast-1:111111111111:key/*"}

doc(statements) := json.marshal({"Version": "2012-10-17", "Statement": statements})

rc(address, type, policy) := {"address": address, "type": type, "change": {"actions": ["create"], "after": {"policy": policy}, "after_unknown": {}}}

inline(key, statements) := rc(sprintf("%s.aws_iam_role_policy.this[%q]", [prefix, key]), "aws_iam_role_policy", doc(statements))

managed(name, statements) := rc(sprintf("%s.aws_iam_policy.%s", [prefix, name]), "aws_iam_policy", doc(statements))

file(root, rcs) := {"path": sprintf("tmp/tf-policy/env/inputs/%s.json", [root]), "contents": {"plan_format_version": "1.2", "resource_changes": rcs}}

row(address, sid, roots, basis) := {"address": address, "sid": sid, "roots": roots, "basis": basis}

r1 := row("aws_iam_role_policy.this[\"cleanup\"]", "ReadKeys", ["env-a-identity"], "R1")

both(rcs_a, rcs_b) := [file("env-a-identity", rcs_a), file("env-b-identity", rcs_b)]

msgs_of(inp, statements, groups) := msgs if {
	msgs := p.deny with input as inp with data.policy_plan as decl_with(statements, groups)
}

has(msgs, code) if {
	some m in msgs
	startswith(m, code)
}

test_pass_declared_statement if {
	count(msgs_of(both([inline("cleanup", [wildcard])], []), [r1], [])) == 0
}

test_pass_statements_out_of_scope if {
	ignored := [
		object.union(wildcard, {"Sid": "Full", "Resource": "arn:aws:kms:ap-northeast-1:111111111111:key/abcd"}),
		object.union(wildcard, {"Sid": "Star", "Resource": "*"}),
		object.union(wildcard, {"Sid": "Region", "Resource": "arn:aws:logs:*:111111111111:log-group:tabp-dev-app"}),
		object.union(wildcard, {"Sid": "Cond", "Condition": {"StringEquals": {"aws:ResourceTag/tabp:usecase": "x"}}}),
		object.union(wildcard, {"Sid": "Deny", "Effect": "Deny"}),
	]
	outside := rc("module.other.aws_iam_policy.x", "aws_iam_policy", doc([object.union(wildcard, {"Sid": "Outside"})]))
	count(msgs_of(both([inline("cleanup", array.concat([wildcard], ignored)), outside], []), [r1], [])) == 0
}

# region の欄がちょうど * でも、ほかの欄に * があるか、region の欄が部分一致の * なら数える。
test_violation_region_boundaries if {
	every r in [
		"arn:aws:logs:*:111111111111:log-group:tabp-*",
		"arn:aws:logs:ap-northeast-*:111111111111:log-group:tabp-app",
		"arn:*:logs:*:111111111111:log-group:tabp-app",
		"arn:aws:logs:*:*:log-group:tabp-app",
		"arn:aws:s3:::tabp-*",
	] {
		s := object.union(wildcard, {"Sid": "Boundary", "Resource": r})
		has(msgs_of(both([inline("cleanup", [wildcard, s])], []), [r1], []), "[PLAN-WCA-01]")
	}
}

test_violation_empty_condition if {
	s := object.union(wildcard, {"Sid": "EmptyCondition", "Condition": {}})
	has(msgs_of(both([inline("cleanup", [wildcard, s])], []), [r1], []), "[PLAN-WCA-01]")
}

test_violation_not_resource if {
	s := object.remove(object.union(wildcard, {"Sid": "Complement", "NotResource": "arn:aws:kms:ap-northeast-1:111111111111:key/abcd"}), ["Resource"])
	has(msgs_of(both([inline("cleanup", [wildcard, s])], []), [r1], []), "[PLAN-WCA-01] tmp/tf-policy/env/inputs/env-a-identity.json: aws_iam_role_policy.this[\"cleanup\"] の Complement は NotResource")
}

# 別の親の下の github_oidc は数えない。index key に ] を含んでも数える。
test_address_scope if {
	other_parent := rc("module.other.module.github_oidc.aws_iam_policy.x", "aws_iam_policy", doc([object.union(wildcard, {"Sid": "OtherParent"})]))
	count(msgs_of(both([inline("cleanup", [wildcard]), other_parent], []), [r1], [])) == 0
	odd_key := rc(sprintf("%s.aws_iam_policy.x[\"a]b\"]", [prefix]), "aws_iam_policy", doc([object.union(wildcard, {"Sid": "OddKey"})]))
	has(msgs_of(both([inline("cleanup", [wildcard]), odd_key], []), [r1], []), "[PLAN-WCA-01]")
}

test_violation_nested_module if {
	nested := rc(sprintf("%s.module.child.aws_iam_policy.x", [prefix]), "aws_iam_policy", doc([object.union(wildcard, {"Sid": "Nested"})]))
	has(msgs_of(both([inline("cleanup", [wildcard]), nested], []), [r1], []), "[PLAN-WCA-01]")
}

# ファイルが在っても、文書や文の形が読めなければ、その文は数えられないので落とす。
test_violation_unwalkable_contents if {
	no_after := {"address": sprintf("%s.aws_iam_policy.n", [prefix]), "type": "aws_iam_policy", "change": {"actions": ["create"]}}
	no_statement := managed("e", [])
	every x in [
		no_after,
		no_statement,
		rc(sprintf("%s.aws_iam_policy.s", [prefix]), "aws_iam_policy", json.marshal({"Version": "2012-10-17"})),
		managed("z", [null]),
		managed("o", [object.union(wildcard, {"Sid": "Obj", "Resource": {"a": 1}})]),
		managed("c", [object.union(wildcard, {"Sid": "Cond", "Condition": []})]),
		managed("cn", [object.union(wildcard, {"Sid": "CondNull", "Condition": null})]),
		managed("ef", [object.union(wildcard, {"Sid": "Upper", "Effect": "ALLOW"})]),
		managed("rn", [object.union(wildcard, {"Sid": "Both", "NotResource": null})]),
		managed("rr", [object.union(wildcard, {"Sid": "NullResource", "Resource": null})]),
		{"address": sprintf("%s.aws_iam_policy.cnull", [prefix]), "type": "aws_iam_policy", "change": null},
		{"address": sprintf("%s.aws_iam_policy.dd", [prefix]), "type": "aws_iam_policy", "change": {"actions": ["delete", "create"]}},
		{"address": sprintf("%s.aws_iam_policy.d2", [prefix]), "type": "aws_iam_policy", "change": {"actions": ["delete", "delete"]}},
		{"address": sprintf("%s.aws_iam_policy.df", [prefix]), "type": "aws_iam_policy", "change": {"actions": ["delete", "forget"]}},
		rc(sprintf("%s.aws_iam_policy.x[bad]", [prefix]), "aws_iam_policy", "not json"),
	] {
		has(msgs_of(both([inline("cleanup", [wildcard]), x], []), [r1], []), "[PLAN-WCA-00]")
	}
	f := file("env-b-identity", [])
	not_array := object.union(f, {"contents": object.union(f.contents, {"resource_changes": {}})})
	has(msgs_of([file("env-a-identity", [inline("cleanup", [wildcard])]), not_array], [r1], []), "[PLAN-WCA-00]")
}

# 消す変更と管理から外す変更は、文書を持たなくてよい。
test_pass_removing_policy if {
	removed := {"address": sprintf("%s.aws_iam_policy.old", [prefix]), "type": "aws_iam_policy", "change": {"actions": ["delete"], "after": null}}
	count(msgs_of(both([inline("cleanup", [wildcard]), removed], []), [r1], [])) == 0
}

test_violation_undeclared_statement if {
	msgs := msgs_of(both([inline("cleanup", [wildcard]), managed("boundary[\"x\"]", [object.union(wildcard, {"Sid": "Publish"})])], []), [r1], [])
	some m in msgs
	contains(m, "[PLAN-WCA-01]")
	contains(m, "aws_iam_policy.boundary[\"x\"] の Publish")
}

# Resource に完全な ARN と接頭辞の ARN が混ざっても数える。Resource が文字列でも、Statement が1つの object でも読む。
test_violation_mixed_resource_and_shapes if {
	mixed := object.union(wildcard, {"Sid": "Mixed", "Resource": ["arn:aws:kms:ap-northeast-1:111111111111:key/abcd", "arn:aws:kms:ap-northeast-1:111111111111:alias/tabp-*"]})
	has(msgs_of(both([inline("cleanup", [wildcard, mixed])], []), [r1], []), "[PLAN-WCA-01]")
	single := rc(sprintf("%s.aws_iam_policy.single", [prefix]), "aws_iam_policy", json.marshal({"Statement": object.union(wildcard, {"Sid": "Single"})}))
	has(msgs_of(both([inline("cleanup", [wildcard]), single], []), [r1], []), "[PLAN-WCA-01]")
}

test_violation_inline_index if {
	msgs := msgs_of(both([inline("apply", [wildcard])], []), [r1], [])
	has(msgs, "[PLAN-WCA-01]")
	has(msgs, "[PLAN-WCA-02]")
}

test_violation_root_mismatch if {
	msgs := msgs_of(both([], [inline("cleanup", [wildcard])]), [r1], [])
	has(msgs, "[PLAN-WCA-01]")
	has(msgs, "[PLAN-WCA-02]")
}

test_violation_declared_but_absent if {
	msgs := msgs_of(both([inline("cleanup", [object.union(wildcard, {"Resource": "arn:aws:kms:ap-northeast-1:111111111111:key/abcd"})])], []), [r1], [])
	has(msgs, "[PLAN-WCA-02]")
	not has(msgs, "[PLAN-WCA-01]")
}

test_violation_missing_sid if {
	has(msgs_of(both([inline("cleanup", [wildcard, object.remove(wildcard, ["Sid"])])], []), [r1], []), "[PLAN-WCA-01]")
}

test_violation_input_missing_or_duplicated if {
	has(msgs_of([file("env-a-identity", [inline("cleanup", [wildcard])])], [r1], []), "[PLAN-WCA-00] identity root env-b-identity の入力が 0 件")
	dup := array.concat(both([inline("cleanup", [wildcard])], []), [file("env-b-identity", [])])
	has(msgs_of(dup, [r1], []), "[PLAN-WCA-00] identity root env-b-identity の入力が 2 件")
	has(msgs_of([], [r1], []), "[PLAN-WCA-00]")
}

test_violation_unreadable_document if {
	unknown := {"address": sprintf("%s.aws_iam_policy.u", [prefix]), "type": "aws_iam_policy", "change": {"actions": ["create"], "after": {}, "after_unknown": {"policy": true}}}
	broken := rc(sprintf("%s.aws_iam_policy.b", [prefix]), "aws_iam_policy", "not json")
	every x in [unknown, broken] {
		has(msgs_of(both([inline("cleanup", [wildcard]), x], []), [r1], []), "[PLAN-WCA-00]")
	}
}

test_violation_plan_format_version if {
	f := file("env-b-identity", [])
	old := object.union(f, {"contents": object.union(f.contents, {"plan_format_version": "1.1"})})
	has(msgs_of([file("env-a-identity", [inline("cleanup", [wildcard])]), old], [r1], []), "[PLAN-WCA-00]")
}

test_violation_declaration_absent if {
	inp := both([inline("cleanup", [wildcard])], [])
	no_decl := p.deny with input as inp with data.policy_plan as {"plan_format_version": "1.2", "env_mock_roots": env_roots}
	has(no_decl, "[PLAN-WCA-00]")
}

test_violation_root_dir_mismatch if {
	inp := both([inline("cleanup", [wildcard])], [])
	moved := object.union(object.remove(decl_with([r1], []), ["env_mock_roots"]), {"env_mock_roots": object.union(env_roots, {"env-b-identity": object.union(env_roots["env-b-identity"], {"dir": "env/a/identity"})})})
	msgs := p.deny with input as inp with data.policy_plan as moved
	has(msgs, "[PLAN-WCA-00]")
}

test_violation_exception_rows_shape if {
	inp := both([inline("cleanup", [wildcard])], [])
	base := decl_with([r1], [])
	every rows in [null, "R1", [], ["R1", "R1"], ["R1", 1]] {
		d := object.union(object.remove(base, ["deployment_identity_wildcard_allows"]), {"deployment_identity_wildcard_allows": object.union(object.remove(base.deployment_identity_wildcard_allows, ["exception_rows"]), {"exception_rows": rows})})
		msgs := p.deny with input as inp with data.policy_plan as d
		has(msgs, "[PLAN-WCA-00]")
	}
}

test_violation_root_not_wired if {
	inp := both([inline("cleanup", [wildcard])], [])
	stranger := object.union(object.remove(decl_with([r1], []), ["env_mock_roots"]), {"env_mock_roots": {"env-a-identity": env_roots["env-a-identity"]}})
	not_wired := p.deny with input as inp with data.policy_plan as stranger
	has(not_wired, "[PLAN-WCA-00]")
}

test_violation_malformed_row if {
	inp := both([inline("cleanup", [wildcard])], [])
	every bad in [
		object.remove(r1, ["basis"]),
		object.union(r1, {"roots": []}),
		object.union(r1, {"roots": ["env-c-identity"]}),
		object.union(r1, {"extra": 1}),
	] {
		has(msgs_of(inp, [bad], []), "[PLAN-WCA-00]")
	}
}

test_violation_duplicate_rows if {
	has(msgs_of(both([inline("cleanup", [wildcard])], []), [r1, r1], []), "[PLAN-WCA-03] 宣言に aws_iam_role_policy.this[\"cleanup\"] の ReadKeys の行が2つあります")
}

test_violation_basis if {
	every basis in ["R2 候補", "R9", "直す途中", "直す途中（群x）", ""] {
		msgs := msgs_of(both([inline("cleanup", [wildcard])], []), [object.union(r1, {"basis": basis})], [])
		some m in msgs
		startswith(m, "[PLAN-WCA-03] 宣言の")
		contains(m, "のどれでもありません")
	}
}

# S3 object の根拠は exception_rows に載せずに使える。exception_rows の行を根拠にする行が無ければ、一覧から外させる。
test_exception_rows if {
	inp := both([inline("cleanup", [wildcard])], [])
	s3 := object.union(r1, {"basis": "S3 object"})
	has(msgs_of(inp, [s3], []), "[PLAN-WCA-03] exception_rows の R1")
	not has(msgs_of(inp, [s3], []), "[PLAN-WCA-03] 宣言の")
	bad_ids := object.union(decl_with([r1], []), {"deployment_identity_wildcard_allows": object.union(decl_with([r1], []).deployment_identity_wildcard_allows, {"exception_rows": ["R1", "r2"]})})
	not_ids := p.deny with input as inp with data.policy_plan as bad_ids
	has(not_ids, "[PLAN-WCA-00]")
}

test_violation_groups_in_progress if {
	inp := both([inline("cleanup", [wildcard])], [])
	progress := object.union(r1, {"basis": "直す途中（群9）"})
	ok := msgs_of(inp, [progress], ["9"])
	not has(ok, "[PLAN-WCA-01]")
	not has(ok, "[PLAN-WCA-02]")
	not has(ok, "[PLAN-WCA-03] 宣言の")
	not has(ok, "[PLAN-WCA-03] groups_in_progress")
	has(msgs_of(inp, [progress], []), "[PLAN-WCA-03] 宣言の aws_iam_role_policy.this[\"cleanup\"] の ReadKeys は群 9")
	has(msgs_of(inp, [r1], ["9"]), "[PLAN-WCA-03] groups_in_progress の群 9")
}
