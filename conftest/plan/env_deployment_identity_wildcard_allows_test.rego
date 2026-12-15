package plan.env_deployment_identity_wildcard_allows_test

import data.plan.env_deployment_identity_wildcard_allows as p

prefix := "module.deployment_identity.module.github_oidc"

pkg := "plan.env_deployment_identity_wildcard_allows"

env_roots := {
	"env-a-identity": {"dir": "env/a/identity", "namespaces": ["plan.env_guardduty_wiring", pkg]},
	"env-b-identity": {"dir": "env/b/identity", "namespaces": ["plan.env_guardduty_wiring", pkg]},
}

root_values := {
	"env-a-identity": {"partition": "aws", "region": "ap-northeast-1", "account_id": "111111111111"},
	"env-b-identity": {"partition": "aws", "region": "ap-northeast-1", "account_id": "222222222222"},
}

combo(address, sid, actions, resources) := {"address": address, "sid": sid, "actions": actions, "resources": resources, "condition": null}

r1_combo := combo("aws_iam_role_policy.this[\"cleanup\"]", "ReadKeys", ["kms:DescribeKey"], ["arn:{partition}:kms:{region}:{account_id}:key/*"])

decl_full(statements, groups, rows, s3) := {
	"plan_format_version": "1.2",
	"env_mock_roots": env_roots,
	"deployment_identity_wildcard_allows": {
		"roots": ["env-a-identity", "env-b-identity"],
		"root_values": root_values,
		"exception_rows": rows,
		"exception_rows_without_combos": {},
		"s3_object_statements": s3,
		"groups_in_progress": groups,
		"statements": statements,
	},
}

decl_with(statements, groups) := decl_full(statements, groups, {"R1": [r1_combo]}, [])

decl_replacing(key, value) := object.union(object.remove(decl_with([r1], []), ["deployment_identity_wildcard_allows"]), {"deployment_identity_wildcard_allows": object.union(object.remove(decl_with([r1], []).deployment_identity_wildcard_allows, [key]), {key: value})})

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

msgs_under(inp, d) := msgs if {
	msgs := p.deny with input as inp with data.policy_plan as d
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
	every rows in [
		null,
		["R1"],
		{"R1": []},
		{"R1": r1_combo},
		{"r1": [r1_combo]},
		{"R1": [object.remove(r1_combo, ["condition"])]},
		{"R1": [object.union(r1_combo, {"extra": 1})]},
		{"R1": [object.union(r1_combo, {"actions": []})]},
		{"R1": [object.union(r1_combo, {"actions": ["kms:DescribeKey", "kms:DescribeKey"]})]},
		{"R1": [object.union(r1_combo, {"resources": "arn:aws:kms:*"})]},
		{"R1": [object.union(r1_combo, {"condition": []})]},
		{"R1": [object.union(r1_combo, {"condition": {}})]},
		{"R1": [object.union(r1_combo, {"condition": {"StringEquals": {"aws:ResourceAccount": "111111111111"}}})]},
	] {
		has(msgs_under(inp, decl_replacing("exception_rows", rows)), "[PLAN-WCA-00]")
	}
	every s3 in [null, {}, [object.remove(r1_combo, ["sid"])]] {
		has(msgs_under(inp, decl_replacing("s3_object_statements", s3)), "[PLAN-WCA-00]")
	}
}

test_exception_rows_without_combos if {
	inp := both([inline("cleanup", [wildcard])], [])
	every without in [{}, {"S2": "R1"}, {"S3": null}, {"S2": "R1", "S3": null}] {
		count(msgs_under(inp, decl_replacing("exception_rows_without_combos", without))) == 0
	}

	# 組を持たない行を受けても、組を持つ行の照合は続く。
	other := both([inline("cleanup", [object.union(wildcard, {"Action": "kms:ListResourceTags"})])], [])
	has(msgs_under(other, decl_replacing("exception_rows_without_combos", {"S2": "R1", "S3": null})), "[PLAN-WCA-04]")
	every without in [
		null,
		[],
		["S2"],
		{"s2": null},
		{"S2": 1},
		{"R1": null},
		{"S2": "X9"},
		{"S2": "S3", "S3": null},
	] {
		has(msgs_under(inp, decl_replacing("exception_rows_without_combos", without)), "[PLAN-WCA-00]")
	}
	missing := object.union(object.remove(decl_with([r1], []), ["deployment_identity_wildcard_allows"]), {"deployment_identity_wildcard_allows": object.remove(decl_with([r1], []).deployment_identity_wildcard_allows, ["exception_rows_without_combos"])})
	has(msgs_under(inp, missing), "[PLAN-WCA-00]")
}

test_violation_root_values_shape if {
	inp := both([inline("cleanup", [wildcard])], [])
	every values in [
		null,
		{"env-a-identity": root_values["env-a-identity"]},
		object.union(root_values, {"env-c-identity": {}}),
		object.union(root_values, {"env-b-identity": {"account_id": 1}}),
		object.union(root_values, {"env-b-identity": {"Account": "x"}}),
		object.union(root_values, {"env-a-identity": object.union(root_values["env-a-identity"], {"account_id": "*"})}),
		object.union(root_values, {"env-a-identity": object.union(root_values["env-a-identity"], {"account_id": "{account_id}"})}),
		object.union(root_values, {"env-a-identity": object.union(root_values["env-a-identity"], {"account_id": ""})}),
	] {
		has(msgs_under(inp, decl_replacing("root_values", values)), "[PLAN-WCA-00]")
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

# 確定した行と組は、basis・address・Sid で両方向にちょうど1つずつ結ぶ。
test_exception_rows if {
	inp := both([inline("cleanup", [wildcard])], [])
	s3_row := object.union(r1, {"basis": "S3 object"})
	count(msgs_under(inp, decl_full([s3_row], [], {}, [r1_combo]))) == 0
	moved := msgs_of(inp, [s3_row], [])
	has(moved, "[PLAN-WCA-03] 宣言の aws_iam_role_policy.this[\"cleanup\"] の ReadKeys（basis S3 object）の組が、その basis の下に 0 件")
	has(moved, "[PLAN-WCA-03] R1 の組 aws_iam_role_policy.this[\"cleanup\"] の ReadKeys を根拠にする宣言の行が、ちょうど1つありません")
	twice := msgs_under(inp, decl_full([r1], [], {"R1": [r1_combo, r1_combo]}, []))
	has(twice, "[PLAN-WCA-03] 宣言の aws_iam_role_policy.this[\"cleanup\"] の ReadKeys（basis R1）の組が、その basis の下に 2 件")
}

# 同じ Resource の2つの行でも、basis を入れ替えれば落ちる。
test_violation_basis_swapped if {
	other := combo("aws_iam_role_policy.this[\"cleanup\"]", "ReadAliases", ["kms:ListAliases"], ["arn:{partition}:kms:{region}:{account_id}:key/*"])
	aliases := object.union(wildcard, {"Sid": "ReadAliases", "Action": "kms:ListAliases"})
	inp := both([inline("cleanup", [wildcard, aliases])], [])
	rows := {"R1": [r1_combo], "G2": [other]}
	g2 := row("aws_iam_role_policy.this[\"cleanup\"]", "ReadAliases", ["env-a-identity"], "G2")
	count(msgs_under(inp, decl_full([r1, g2], [], rows, []))) == 0
	swapped := msgs_under(inp, decl_full([object.union(r1, {"basis": "G2"}), object.union(g2, {"basis": "R1"})], [], rows, []))
	has(swapped, "[PLAN-WCA-03] 宣言の aws_iam_role_policy.this[\"cleanup\"] の ReadKeys（basis G2）の組が、その basis の下に 0 件")
	has(swapped, "[PLAN-WCA-03] R1 の組 aws_iam_role_policy.this[\"cleanup\"] の ReadKeys")
}

# 並べ替え、文字列と1要素の配列、Action の大文字小文字は同じ組として読む。
test_pass_combo_equivalent_shapes if {
	two := combo("aws_iam_role_policy.this[\"cleanup\"]", "ReadKeys", ["kms:DescribeKey", "kms:ListResourceTags"], ["arn:{partition}:kms:{region}:{account_id}:key/*", "arn:{partition}:kms:us-east-1:{account_id}:key/*"])
	st := object.union(wildcard, {"Action": ["KMS:ListResourceTags", "kms:DescribeKey"], "Resource": ["arn:aws:kms:us-east-1:111111111111:key/*", "arn:aws:kms:ap-northeast-1:111111111111:key/*"]})
	count(msgs_under(both([inline("cleanup", [st])], []), decl_full([r1], [], {"R1": [two]}, []))) == 0
	count(msgs_of(both([inline("cleanup", [object.union(wildcard, {"Action": ["kms:DescribeKey"], "Resource": ["arn:aws:kms:ap-northeast-1:111111111111:key/*"]})])], []), [r1], [])) == 0
}

# 同じ Sid のまま中身を広げても、狭めても、形を変えても落ちる。
test_violation_combo_contents if {
	every st in [
		object.union(wildcard, {"Action": ["kms:DescribeKey", "kms:Decrypt"]}),
		object.union(wildcard, {"Action": "kms:ListResourceTags"}),
		object.union(object.remove(wildcard, ["Action"]), {"NotAction": "kms:DescribeKey"}),
		object.union(wildcard, {"NotAction": "kms:Decrypt"}),
		object.union(wildcard, {"NotResource": "arn:aws:kms:ap-northeast-1:111111111111:key/abcd"}),
		object.union(wildcard, {"Action": ["kms:DescribeKey", 1]}),
		object.union(wildcard, {"Resource": ["arn:aws:kms:ap-northeast-1:111111111111:key/*", 1]}),
		object.union(wildcard, {"Resource": ["arn:aws:kms:ap-northeast-1:111111111111:key/*", "arn:aws:kms:ap-northeast-1:111111111111:key/abcd"]}),
		object.union(wildcard, {"Resource": "*"}),
		object.union(wildcard, {"Resource": "arn:aws:kms:ap-northeast-1:222222222222:key/*"}),
		object.union(wildcard, {"Condition": {"StringEquals": {"aws:ResourceTag/x": "y"}}}),
		object.union(wildcard, {"Effect": "Deny"}),
	] {
		has(msgs_of(both([inline("cleanup", [st])], []), [r1], []), "[PLAN-WCA-04] env-a-identity: aws_iam_role_policy.this[\"cleanup\"] の ReadKeys が、basis R1 の組")
	}
	empty := msgs_of(both([inline("cleanup", [object.union(wildcard, {"Condition": {}})])], []), [r1], [])
	has(empty, "[PLAN-WCA-04] env-a-identity")
}

# 記号は root ごとの値で置き換える。ほかの root の値が混ざれば、その root だけが落ちる。
test_combo_expanded_per_root if {
	both_roots := object.union(r1, {"roots": ["env-a-identity", "env-b-identity"]})
	b_own := object.union(wildcard, {"Resource": "arn:aws:kms:ap-northeast-1:222222222222:key/*"})
	count(msgs_of(both([inline("cleanup", [wildcard])], [inline("cleanup", [b_own])]), [both_roots], [])) == 0
	msgs := msgs_of(both([inline("cleanup", [wildcard])], [inline("cleanup", [wildcard])]), [both_roots], [])
	has(msgs, "[PLAN-WCA-04] env-b-identity")
	not has(msgs, "[PLAN-WCA-04] env-a-identity")
}

test_violation_unresolved_symbol if {
	rows := {"R1": [object.union(r1_combo, {"resources": ["arn:{partition}:kms:{region}:{org_id}:key/*"]})]}
	has(msgs_under(both([inline("cleanup", [wildcard])], []), decl_full([r1], [], rows, [])), "[PLAN-WCA-04] aws_iam_role_policy.this[\"cleanup\"] の ReadKeys の組の Resource arn:{partition}:kms:{region}:{org_id}:key/* の記号を、root env-a-identity の root_values で置き換えられません")
}

test_violation_duplicate_sid if {
	dup := both([inline("cleanup", [wildcard, object.union(wildcard, {"Action": "kms:Decrypt"})])], [])
	has(msgs_of(dup, [r1], []), "[PLAN-WCA-04] env-a-identity: aws_iam_role_policy.this[\"cleanup\"] の ReadKeys の文が 2 件です")
	missing := msgs_of(both([inline("cleanup", [])], []), [r1], [])
	has(missing, "[PLAN-WCA-04] env-a-identity: aws_iam_role_policy.this[\"cleanup\"] の ReadKeys の文が 0 件です")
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

	# 直す途中の行は中身を照らさない。組を残したまま群へ戻せば、組の側から落ちる。
	wider := both([inline("cleanup", [object.union(wildcard, {"Action": ["kms:DescribeKey", "kms:Decrypt"]})])], [])
	not has(msgs_under(wider, decl_full([progress], ["9"], {}, [])), "[PLAN-WCA-04]")
	count(msgs_under(wider, decl_full([progress], ["9"], {}, []))) == 0
	has(ok, "[PLAN-WCA-03] R1 の組")
}

test_violation_combo_not_resource_only if {
	st := object.union(object.remove(wildcard, ["Resource"]), {"NotResource": "arn:aws:kms:ap-northeast-1:111111111111:key/abcd"})
	has(msgs_of(both([inline("cleanup", [st])], []), [r1], []), "[PLAN-WCA-04] env-a-identity: aws_iam_role_policy.this[\"cleanup\"] の ReadKeys が、basis R1 の組")
}

# Resource を * に広げた root を行の roots から外しても落ちる。絞った文の root は外してよい。
test_violation_root_dropped_from_row if {
	inp := both([inline("cleanup", [wildcard])], [inline("cleanup", [object.union(wildcard, {"Resource": "*"})])])
	msgs := msgs_of(inp, [r1], [])
	has(msgs, "[PLAN-WCA-04] env-b-identity: aws_iam_role_policy.this[\"cleanup\"] の ReadKeys（basis R1）が Resource の * を持ちますが")
	not has(msgs, "[PLAN-WCA-04] env-a-identity")
	has(msgs_of(both([inline("cleanup", [wildcard])], [inline("cleanup", [object.union(wildcard, {"Resource": ["*", "arn:aws:kms:ap-northeast-1:222222222222:key/abcd"], "Condition": {}})])]), [r1], []), "[PLAN-WCA-04] env-b-identity")
	every narrowed in [
		object.union(wildcard, {"Resource": "arn:aws:kms:ap-northeast-1:222222222222:key/abcd"}),
		object.union(wildcard, {"Resource": "*", "Condition": {"StringEquals": {"aws:ResourceAccount": "222222222222"}}}),
		object.union(wildcard, {"Resource": "*", "Effect": "Deny"}),
	] {
		count(msgs_of(both([inline("cleanup", [wildcard])], [inline("cleanup", [narrowed])]), [r1], [])) == 0
	}
}

# 文にも同じ記号が残っていて集合が一致しても、置き換えられない記号は落とす。
test_violation_unresolved_symbol_on_both_sides if {
	raw := "arn:aws:kms:ap-northeast-1:{org_id}:key/*"
	rows := {"R1": [object.union(r1_combo, {"resources": [raw]})]}
	msgs := msgs_under(both([inline("cleanup", [object.union(wildcard, {"Resource": raw})])], []), decl_full([r1], [], rows, []))
	has(msgs, "[PLAN-WCA-04] aws_iam_role_policy.this[\"cleanup\"] の ReadKeys の組の Resource")
}

single_statement(st) := rc(sprintf("%s.aws_iam_role_policy.this[%q]", [prefix, "cleanup"]), "aws_iam_role_policy", json.marshal({"Statement": st}))

# 文書は読めて、対象の Sid の文だけが無い。Statement が1つの object でも、確定した行の中身を照らす。
test_combo_document_shapes if {
	full := object.union(wildcard, {"Sid": "Other", "Resource": "arn:aws:kms:ap-northeast-1:111111111111:key/abcd"})
	missing := msgs_of(both([inline("cleanup", [full])], []), [r1], [])
	has(missing, "[PLAN-WCA-04] env-a-identity: aws_iam_role_policy.this[\"cleanup\"] の ReadKeys の文が 0 件です")
	not has(missing, "[PLAN-WCA-00]")
	count(msgs_of(both([single_statement(wildcard)], []), [r1], [])) == 0
	has(msgs_of(both([single_statement(object.union(wildcard, {"Action": "kms:Decrypt"}))], []), [r1], []), "[PLAN-WCA-04] env-a-identity")
}
