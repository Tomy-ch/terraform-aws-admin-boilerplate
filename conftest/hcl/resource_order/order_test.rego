package resource_order

rule := {
	"module": "m",
	"resource": "aws_iam_role.this",
	"after": "aws_iam_role_policy.first",
	"adr": "docs/adr/x.md",
}

# fixture は conftest/hcl/resource_order/fixtures の txtar を hcl-input fixtures が JSON にしたもの（data.fixtures）。
fx(name) := data.fixtures[name]

empty_doc := {"files": [], "blocks": []}

parsed_of(doc) := [f.path | some f in doc.files; f.parsed]

counts_of(doc) := {p: count([b | some b in doc.blocks; b.file == p]) | some p in parsed_of(doc)}

denies(doc, listed, rules) := result if {
	result := deny with input as doc
		with data.resource_order_decl as {"rules": rules}
		with data.resource_order_files as listed
		with data.hcl_parsed_files as parsed_of(doc)
		with data.hcl_block_counts as counts_of(doc)
}

with_id(msgs, id) := {m | some m in msgs; startswith(m, concat("", [id, " "]))}

test_RO001_allow_declared_rule if {
	count(denies(fx("ok"), ["m/main.tf"], [rule])) == 0
}

test_RO001_deny_no_rules if {
	count(with_id(denies(fx("ok"), ["m/main.tf"], []), "RO001")) == 1
}

test_RO001_deny_rule_without_adr if {
	msgs := denies(fx("ok"), ["m/main.tf"], [object.remove(rule, ["adr"])])
	count(with_id(msgs, "RO001")) == 1
}

test_RO001_deny_address_with_module_prefix if {
	msgs := denies(fx("ok"), ["m/main.tf"], [object.union(rule, {"after": "module.x.aws_iam_role_policy.first"})])
	count(with_id(msgs, "RO001")) == 1
}

test_RO002_allow_tftest_not_listed if {
	count(denies(fx("RO002_allow_tftest_not_listed"), ["m/main.tf"], [rule])) == 0
}

test_RO002_deny_zero_files if {
	msgs := denies(empty_doc, [], [rule])
	some m in with_id(msgs, "RO002")
	contains(m, "1件もありません")
}

test_RO002_deny_listed_but_not_read if {
	msgs := denies(fx("ok"), ["m/main.tf", "m/extra.tf"], [rule])
	some m in with_id(msgs, "RO002")
	contains(m, "m/extra.tf を入力（hcl-input）が読んでいません")
}

test_RO002_deny_read_but_not_listed if {
	msgs := denies(fx("RO002_deny_read_but_not_listed"), ["m/main.tf"], [rule])
	some m in with_id(msgs, "RO002")
	contains(m, "n/main.tf は独立の走査の一覧にありません")
}

test_RO003_allow_module_in_nested_dir if {
	r := object.union(rule, {"module": "a/b/m"})
	count(denies(fx("RO003_allow_module_in_nested_dir"), ["a/b/m/main.tf"], [r])) == 0
}

test_RO003_deny_module_missing if {
	msgs := denies(fx("RO003_deny_module_missing"), ["other/main.tf"], [rule])
	count(with_id(msgs, "RO003")) == 1
	count(with_id(msgs, "RO004")) == 0
}

test_RO004_allow_resources_in_separate_files if {
	count(denies(fx("RO004_allow_resources_in_separate_files"), ["m/main.tf", "m/policy.tf"], [rule])) == 0
}

test_RO004_deny_resource_missing if {
	msgs := denies(fx("RO004_deny_resource_missing"), ["m/main.tf"], [rule])
	some m in with_id(msgs, "RO004")
	contains(m, "aws_iam_role.this が 0 件")
}

test_RO004_deny_after_missing if {
	msgs := denies(fx("RO004_deny_after_missing"), ["m/main.tf"], [rule])
	some m in with_id(msgs, "RO004")
	contains(m, "aws_iam_role_policy.first が 0 件")
}

test_RO004_deny_resource_in_other_module if {
	msgs := denies(fx("RO004_deny_resource_in_other_module"), ["m/main.tf", "n/main.tf"], [rule])
	count(with_id(msgs, "RO004")) == 1
}

test_RO005_allow_among_other_dependencies if {
	count(denies(fx("RO005_allow_among_other_dependencies"), ["m/main.tf"], [rule])) == 0
}

test_RO005_deny_without_depends_on if {
	msgs := denies(fx("RO005_deny_without_depends_on"), ["m/main.tf"], [rule])
	some m in with_id(msgs, "RO005")
	contains(m, "m/main.tf の aws_iam_role.this が depends_on に aws_iam_role_policy.first を持ちません")
}

test_RO005_deny_depends_on_other_resource if {
	msgs := denies(fx("RO005_deny_depends_on_other_resource"), ["m/main.tf"], [rule])
	count(with_id(msgs, "RO005")) == 1
}

test_RO001_deny_rules_not_array if {
	msgs := deny with input as fx("ok")
		with data.resource_order_decl as {"rules": rule}
		with data.resource_order_files as ["m/main.tf"]
		with data.hcl_parsed_files as ["m/main.tf"]
		with data.hcl_block_counts as {"m/main.tf": 2}
	count(with_id(msgs, "RO001")) == 1
}

test_RO001_deny_empty_value if {
	msgs := denies(fx("ok"), ["m/main.tf"], [object.union(rule, {"module": ""})])
	count(with_id(msgs, "RO001")) == 1
}

test_RO001_deny_rule_as_string if {
	msgs := denies(fx("ok"), ["m/main.tf"], ["m#aws_iam_role.this"])
	count(with_id(msgs, "RO001")) == 1
}

test_RO001_deny_extra_key if {
	msgs := denies(fx("ok"), ["m/main.tf"], [object.union(rule, {"note": "x"})])
	count(with_id(msgs, "RO001")) == 1
}

test_RO006_allow_hcl_only if {
	count(with_id(denies(fx("ok"), ["m/main.tf"], [rule]), "RO006")) == 0
}

test_RO006_deny_json_config if {
	msgs := denies(fx("RO006_deny_json_config"), ["m/main.tf", "m/override.tf.json"], [rule])
	some m in with_id(msgs, "RO006")
	contains(m, "m/override.tf.json")
	count(with_id(msgs, "RO002")) == 0
}

test_RO007_allow_matching_input if {
	count(with_id(denies(fx("ok"), ["m/main.tf"], [rule]), "RO007")) == 0
}

test_RO007_deny_malformed_input_and_skip_rules_reading_it if {
	msgs := deny with input as {"files": [{"path": "m/main.tf"}], "blocks": []}
		with data.resource_order_decl as {"rules": [rule]}
		with data.resource_order_files as ["m/main.tf"]
		with data.hcl_parsed_files as ["m/main.tf"]
		with data.hcl_block_counts as {"m/main.tf": 0}
	count(with_id(msgs, "RO007")) == 1
	msgs == with_id(msgs, "RO007")
}

test_RO007_deny_count_mismatch if {
	msgs := deny with input as fx("ok")
		with data.resource_order_decl as {"rules": [rule]}
		with data.resource_order_files as ["m/main.tf"]
		with data.hcl_parsed_files as ["m/main.tf"]
		with data.hcl_block_counts as {"m/main.tf": 3}
	with_id(msgs, "RO007") == {"RO007 [入力の形] m/main.tf のトップレベルの block を 2 個読みましたが、行頭の数えは 3 個です → make resource-order-check から起動する。hcl-input の出力と conftest/hcl/lib/hcl_input.rego の読む形を揃える"}
}

# fixture_cases は fixtures の txtar のケース名すべて。ケースが欠けるか空なら、それを使うテストが空振りしないよう、ここで落とす。
fixture_cases := {
	"RO004_allow_var_after",
	"RO004_deny_var_after_missing",
	"RO005_deny_var_after_not_in_depends_on",
	"RO008_allow_call_passes_value",
	"RO008_deny_call_without_input",
	"RO008_deny_call_other_value",
	"RO008_deny_call_missing",
	"RO008_deny_call_other_target",
	"RO008_allow_attribute_value",
	"RO008_deny_other_attribute_value",
	"RO008_allow_module_output_value",
	"RO008_deny_module_output_other",
	"RO008_allow_module_index_value",
	"RO008_deny_module_index_other",
	"RO002_allow_tftest_not_listed",
	"RO002_deny_read_but_not_listed",
	"RO003_allow_module_in_nested_dir",
	"RO003_deny_module_missing",
	"RO003_deny_module_with_shared_prefix",
	"RO004_allow_resources_in_separate_files",
	"RO004_deny_address_only_in_other_module",
	"RO004_deny_after_missing",
	"RO004_deny_duplicate_in_declared_module",
	"RO004_deny_resource_in_other_module",
	"RO004_deny_resource_missing",
	"RO005_allow_among_other_dependencies",
	"RO005_allow_management_attachment_after_slr_and_admin",
	"RO005_deny_depends_on_other_resource",
	"RO005_deny_management_attachment_without_admin",
	"RO005_deny_management_attachment_without_slr",
	"RO005_deny_without_depends_on",
	"RO006_deny_json_config",
	"ok",
}

test_fixtures_present if {
	every name in fixture_cases {
		count(fx(name).files) > 0
	}
	{k | some k, _ in data.fixtures; not startswith(k, "lib_")} == fixture_cases
}

test_RO004_deny_duplicate_in_declared_module if {
	msgs := denies(fx("RO004_deny_duplicate_in_declared_module"), ["m/dup.tf", "m/main.tf"], [rule])
	some m in with_id(msgs, "RO004")
	contains(m, "aws_iam_role.this が 2 件です")
}

test_RO004_deny_address_only_in_other_module if {
	msgs := denies(fx("RO004_deny_address_only_in_other_module"), ["m/main.tf", "n/main.tf"], [rule])
	some m in with_id(msgs, "RO004")
	contains(m, "m の resource aws_iam_role.this が 0 件です")
}

test_RO001_deny_address_with_three_parts_and_non_string_after if {
	count(with_id(denies(fx("ok"), ["m/main.tf"], [object.union(rule, {"resource": "a.b.c"})]), "RO001")) == 1
	count(with_id(denies(fx("ok"), ["m/main.tf"], [object.union(rule, {"after": 1})]), "RO001")) == 1
}

test_RO002_deny_files_list_absent_or_not_array if {
	doc := fx("ok")
	msgs := deny with input as doc
		with data.resource_order_decl as {"rules": [rule]}
		with data.hcl_parsed_files as parsed_of(doc)
		with data.hcl_block_counts as counts_of(doc)
	some m in with_id(msgs, "RO002")
	contains(m, "1件もありません")
	msgs2 := denies(doc, {"x": 1}, [rule])
	some m2 in with_id(msgs2, "RO002")
	contains(m2, "1件もありません")
}

# module は前方一致ではなくディレクトリの一致で選ぶ。
test_RO003_deny_module_with_shared_prefix if {
	msgs := denies(fx("RO003_deny_module_with_shared_prefix"), ["modules/ab/main.tf"], [object.union(rule, {"module": "modules/a"})])
	some m in with_id(msgs, "RO003")
	contains(m, "modules/a に構成ファイルがありません")
}

# 管理アカウントへの GuardDuty の policy の付けの2つの依存（organization-baseline/ADR-0101 決定14）。実の宣言に2つが在ることは
# usecases/organization-baseline の Contract Test が見る。
management_rules := [{
	"module": "m",
	"resource": "aws_organizations_policy_attachment.management",
	"after": after,
	"adr": "docs/adr/x.md",
} |
	some after in ["aws_iam_service_linked_role.guardduty", "aws_guardduty_organization_admin_account.this"]
]

test_RO005_allow_management_attachment_after_slr_and_admin if {
	count(denies(fx("RO005_allow_management_attachment_after_slr_and_admin"), ["m/main.tf"], management_rules)) == 0
}

test_RO005_deny_management_attachment_without_slr if {
	msgs := with_id(denies(fx("RO005_deny_management_attachment_without_slr"), ["m/main.tf"], management_rules), "RO005")
	count(msgs) == 1
	some m in msgs
	contains(m, "aws_organizations_policy_attachment.management が depends_on に aws_iam_service_linked_role.guardduty を持ちません")
}

test_RO005_deny_management_attachment_without_admin if {
	msgs := with_id(denies(fx("RO005_deny_management_attachment_without_admin"), ["m/main.tf"], management_rules), "RO005")
	count(msgs) == 1
	some m in msgs
	contains(m, "aws_organizations_policy_attachment.management が depends_on に aws_guardduty_organization_admin_account.this を持ちません")
}

# --- 順序の識別子の入力（after が var.<名前>） ---

var_rule := {"module": "m", "resource": "aws_s3_bucket.this", "after": "var.wait", "adr": "docs/adr/x.md"}

test_RO004_allow_var_after if {
	count(denies(fx("RO004_allow_var_after"), ["m/main.tf"], [var_rule])) == 0
}

test_RO004_deny_var_after_missing if {
	msgs := with_id(denies(fx("RO004_deny_var_after_missing"), ["m/main.tf"], [var_rule]), "RO004")
	msgs == {"RO004 [variable が無い] m の variable wait が 0 件です（1件を期待）。入力の名前を変えたなら resource_order の宣言を直してください"}
}

test_RO005_deny_var_after_not_in_depends_on if {
	msgs := with_id(denies(fx("RO005_deny_var_after_not_in_depends_on"), ["m/main.tf"], [var_rule]), "RO005")
	msgs == {"RO005 [順序] m/main.tf の aws_s3_bucket.this が depends_on に var.wait を持ちません（docs/adr/x.md）"}
}

# --- 呼び出しの入力（RO008） ---

call_rule_decl := {"module": "m", "call": "s3", "target": "s3", "input": "create_after", "value": "var.grant", "adr": "docs/adr/x.md"}

test_RO001_allow_call_rule if {
	count(with_id(denies(fx("RO008_allow_call_passes_value"), ["m/main.tf"], [call_rule_decl]), "RO001")) == 0
}

test_RO001_deny_call_rule_shapes if {
	every r in [
		object.remove(call_rule_decl, ["adr"]),
		object.remove(call_rule_decl, ["target"]),
		object.union(call_rule_decl, {"value": "local.grant"}),
		object.union(call_rule_decl, {"value": "var"}),
		object.union(call_rule_decl, {"value": "var..grant"}),
		object.union(call_rule_decl, {"call": "module.s3"}),
		object.union(call_rule_decl, {"input": "a.b"}),
		object.union(call_rule_decl, {"value": "var.service[0].grant"}),
		object.union(call_rule_decl, {"value": "var.a b"}),
		object.union(call_rule_decl, {"resource": "aws_s3_bucket.this"}),
	] {
		count(with_id(denies(fx("RO008_allow_call_passes_value"), ["m/main.tf"], [r]), "RO001")) == 1
	}
}

test_RO008_allow_call_passes_value if {
	count(denies(fx("RO008_allow_call_passes_value"), ["m/main.tf"], [call_rule_decl])) == 0
}

test_RO008_deny_call_without_input if {
	msgs := with_id(denies(fx("RO008_deny_call_without_input"), ["m/main.tf"], [call_rule_decl]), "RO008")
	msgs == {"RO008 [呼び出しの入力] m/main.tf の module.s3 が create_after に var.grant をそのまま渡していません（docs/adr/x.md）"}
}

test_RO008_deny_call_other_value if {
	r2 := object.union(call_rule_decl, {"call": "t", "target": "s3"})
	msgs := with_id(denies(fx("RO008_deny_call_other_value"), ["m/main.tf"], [call_rule_decl, r2]), "RO008")
	msgs == {
		"RO008 [呼び出しの入力] m/main.tf の module.s3 が create_after に var.grant をそのまま渡していません（docs/adr/x.md）",
		"RO008 [呼び出しの入力] m/main.tf の module.t が create_after に var.grant をそのまま渡していません（docs/adr/x.md）",
	}
}

test_RO008_deny_call_missing if {
	msgs := with_id(denies(fx("RO008_deny_call_missing"), ["m/main.tf"], [call_rule_decl]), "RO008")
	msgs == {"RO008 [呼び出しの入力] m の module.s3 が 0 件です（1件を期待）（docs/adr/x.md）"}
}

test_RO001_allow_call_rule_value_attribute if {
	count(with_id(denies(fx("RO008_allow_call_passes_value"), ["m/main.tf"], [object.union(call_rule_decl, {"value": "var.grant.id"})]), "RO001")) == 0
}

test_RO008_deny_call_other_target if {
	msgs := with_id(denies(fx("RO008_deny_call_other_target"), ["m/main.tf"], [call_rule_decl]), "RO008")
	msgs == {"RO008 [呼び出しの入力] m/main.tf の module.s3 の source が s3 を指しません（docs/adr/x.md）"}
}

# after が var.<名前> でも、resource は resource としてちょうど1つ在ることを見る（resource を var と書き誤っても通さない）。
test_RO004_deny_resource_written_as_var if {
	r := {"module": "m", "resource": "var.wait", "after": "var.wait", "adr": "docs/adr/x.md"}
	some m in with_id(denies(fx("RO004_allow_var_after"), ["m/main.tf"], [r]), "RO004")
	contains(m, "resource var.wait が 0 件です")
}

test_RO001_allow_call_rule_unicode_names if {
	r := object.union(call_rule_decl, {"input": "付与", "value": "var.付与"})
	count(with_id(denies(fx("RO008_allow_call_passes_value"), ["m/main.tf"], [r]), "RO001")) == 0
}

# 呼び出しの規則だけでも、呼び出し元の module が無ければ RO003 で落とす（RO008 は対象を失う）。
test_RO003_deny_call_rule_module_missing if {
	msgs := denies(fx("RO003_deny_module_missing"), ["n/main.tf"], [call_rule_decl])
	some m in with_id(msgs, "RO003")
	contains(m, "m に構成ファイルがありません")
	count(with_id(msgs, "RO008")) == 0
}

attr_rule := object.union(call_rule_decl, {"value": "var.service.grant"})

test_RO008_allow_attribute_value if {
	count(denies(fx("RO008_allow_attribute_value"), ["m/main.tf"], [attr_rule])) == 0
}

test_RO008_deny_other_attribute_value if {
	msgs := with_id(denies(fx("RO008_deny_other_attribute_value"), ["m/main.tf"], [attr_rule]), "RO008")
	msgs == {"RO008 [呼び出しの入力] m/main.tf の module.s3 が create_after に var.service.grant をそのまま渡していません（docs/adr/x.md）"}
}

# 呼び出し元の module の別の呼び出しの output（module.<名前>.<output>）を、そのまま渡す。
module_output_rule := {"module": "m", "call": "key", "target": "kms", "input": "create_after", "value": "module.ledger.inputs_id", "adr": "docs/adr/x.md"}

test_RO008_allow_module_output_value if {
	count(denies(fx("RO008_allow_module_output_value"), ["m/main.tf"], [module_output_rule])) == 0
}

test_RO008_deny_module_output_other if {
	rules := [
		module_output_rule,
		object.union(module_output_rule, {"call": "key_null"}),
		object.union(module_output_rule, {"call": "key_missing"}),
	]
	msgs := with_id(denies(fx("RO008_deny_module_output_other"), ["m/main.tf"], rules), "RO008")
	msgs == {
		"RO008 [呼び出しの入力] m/main.tf の module.key が create_after に module.ledger.inputs_id をそのまま渡していません（docs/adr/x.md）",
		"RO008 [呼び出しの入力] m/main.tf の module.key_null が create_after に module.ledger.inputs_id をそのまま渡していません（docs/adr/x.md）",
		"RO008 [呼び出しの入力] m/main.tf の module.key_missing が create_after に module.ledger.inputs_id をそのまま渡していません（docs/adr/x.md）",
	}
}

# module の output は module.<名前>.<output> の3段だけを受け、属性・添字・ほかの接頭辞の参照を受けない。
test_RO001_deny_module_output_shapes if {
	every v in ["module.ledger", "module.ledger.inputs_id.x", "module..inputs_id", "data.ledger.inputs_id", "resource.ledger.inputs_id"] {
		count(with_id(denies(fx("RO008_allow_module_output_value"), ["m/main.tf"], [object.union(module_output_rule, {"value": v})]), "RO001")) == 1
	}
}

# count を持つ呼び出しの固定の instance の output（module.<名前>[<n>].<output>）を、そのまま渡す。
index_rule := {"module": "m", "call": "key", "target": "kms", "input": "create_after", "value": "module.ledger[0].inputs_id", "adr": "docs/adr/x.md"}

test_RO008_allow_module_index_value if {
	rules := [index_rule, object.union(index_rule, {"call": "key_three", "value": "module.台帳[3].入力"})]
	count(denies(fx("RO008_allow_module_index_value"), ["m/main.tf"], rules)) == 0
}

# 受けない形（添字の値の違い・添字の有無・splat・変数や式の添字・文字列の添字・整数でない数・段の数と並び・根・
# 関数と条件式）は、どれも宣言の [0] と一致しない。逆向き（宣言は添字なし、式は [0]）も一致しない。
index_other_calls := [
	"key_one", "key_plain", "key_splat", "key_attr_splat", "key_var", "key_count", "key_string", "key_fraction",
	"key_negative", "key_long", "key_short", "key_double", "key_local", "key_local_same_name", "key_try",
	"key_conditional", "key_other_module", "key_other_output", "key_index_last",
]

test_RO008_deny_module_index_other if {
	rules := array.concat(
		[object.union(index_rule, {"call": c}) | some c in index_other_calls],
		[object.union(index_rule, {"call": "key_reverse", "value": "module.ledger.inputs_id"})],
	)
	msgs := with_id(denies(fx("RO008_deny_module_index_other"), ["m/main.tf"], rules), "RO008")
	want := {sprintf("RO008 [呼び出しの入力] m/main.tf の module.%s が create_after に module.ledger[0].inputs_id をそのまま渡していません（docs/adr/x.md）", [c]) | some c in index_other_calls} | {"RO008 [呼び出しの入力] m/main.tf の module.key_reverse が create_after に module.ledger.inputs_id をそのまま渡していません（docs/adr/x.md）"}
	msgs == want
}

test_RO001_allow_call_rule_index_value if {
	every v in ["module.ledger[0].inputs_id", "module.ledger[10].inputs_id", "module.台帳[2].入力"] {
		count(with_id(denies(fx("RO008_allow_call_passes_value"), ["m/main.tf"], [object.union(call_rule_decl, {"value": v})]), "RO001")) == 0
	}
}

test_RO001_deny_call_rule_index_shapes if {
	every v in [
		"module.ledger[00].inputs_id",
		"module.ledger[01].inputs_id",
		"module.ledger[ 0 ].inputs_id",
		"module.ledger[0]inputs_id",
		"module.ledger[-1].inputs_id",
		"module.ledger[a].inputs_id",
		"module.ledger[*].inputs_id",
		"module.ledger[\"0\"].inputs_id",
		"module.ledger[0].inputs_id.value",
		"module.ledger[0]",
		"module.ledger[0][0].inputs_id",
		"module[0].inputs_id",
		"local.ledgers[0].inputs_id",
		"var.ledger[0]",
		"module.0ledger[0].inputs_id",
		"module.ledger[0].0inputs_id",
	] {
		count(with_id(denies(fx("RO008_allow_call_passes_value"), ["m/main.tf"], [object.union(call_rule_decl, {"value": v})]), "RO001")) == 1
	}
}

# call_address の条件を1つずつ外した式。どれも address を返さない（返すと、名前と添字が宣言と同じ字面になりうる）。
index_expr(root, index) := {"kind": "traversal", "root": root, "steps": [{"kind": "attr", "name": "ledger"}, {"kind": "index", "index": index}, {"kind": "attr", "name": "inputs_id"}]}

test_call_address if {
	call_address(index_expr("module", {"form": "literal", "value": 0})) == "module.ledger[0].inputs_id"
	call_address(index_expr("module", {"form": "literal", "value": 12})) == "module.ledger[12].inputs_id"
	not call_address(index_expr("local", {"form": "literal", "value": 0}))
	not call_address(index_expr("module", {"form": "literal", "value": "0"}))
	not call_address(index_expr("module", {"form": "literal", "value": 0.5}))
	not call_address(index_expr("module", {"form": "literal", "value": -1}))
	not call_address(index_expr("module", {"form": "other", "value": 0}))
	not call_address(index_expr("module", {"form": "count_index"}))
	not call_address(object.union(index_expr("module", {"form": "literal", "value": 0}), {"kind": "other"}))
	not call_address({"kind": "traversal", "root": "module", "steps": [{"kind": "attr", "name": "ledger"}, {"kind": "splat"}, {"kind": "attr", "name": "inputs_id"}]})
	not call_address({"kind": "traversal", "root": "module", "steps": [{"kind": "attr", "name": "ledger"}, {"kind": "attr", "name": "x"}, {"kind": "attr", "name": "inputs_id"}]})
}
