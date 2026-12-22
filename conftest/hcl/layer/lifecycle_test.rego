package layer

# LY311・LY312（ADR-0601 決定20）。fixture と一覧の data は input_test.rego の denies が渡す。

owned_denies(doc, owned) := result if {
	result := deny with input as doc
		with data.layer_decl as fixture_decl
		with data.layer_files as listed_of(doc)
		with data.hcl_parsed_files as parsed_of(doc)
		with data.hcl_block_counts as counts_of(doc)
		with data.layer_schema as fixture_schema
		with data.terraform_pin as fixture_pin
		with data.owned_attributes as owned
}

test_LY311_allow_owned_list if {
	count(with_id(denies(fx("LY312_allow_listed")), "LY311")) == 0
}

# 一覧の形が崩れていれば、ignore_changes が1件も無い木でも落とす（一覧の誤りで LY312 が黙って全部を通さない）。
test_LY311_deny_owned_list_broken if {
	every owned in [
		null,
		[],
		{"type": "aws_ecs_service", "attribute": "task_definition"},
		[{"type": "aws_ecs_service"}],
		[{"type": "aws_ecs_service", "attr": "task_definition"}],
		[{"type": "aws_ecs_service", "attribute": "task_definition", "x": 1}],
		[{"type": "", "attribute": "task_definition"}],
		[{"type": "aws_ecs_service", "attribute": ""}],
		[{"type": "aws_ecs_service", "attribute": 1}],
		[{"type": 1, "attribute": "task_definition"}],
		[{"type": "aws_ecs_service", "attribute": "all"}],
		[{"type": "aws_ecs_service", "attribute": "task_definition"}, "x"],
	] {
		only_with(with_id(owned_denies(fx("ok_module"), owned), "LY311"), "LY311 [一覧の形]")
	}
}

test_LY311_deny_owned_list_missing if {
	doc := fx("ok_module")
	msgs := deny with input as doc
		with data.layer_decl as fixture_decl
		with data.layer_files as listed_of(doc)
		with data.hcl_parsed_files as parsed_of(doc)
		with data.hcl_block_counts as counts_of(doc)
		with data.layer_schema as fixture_schema
		with data.terraform_pin as fixture_pin
	only_with(with_id(msgs, "LY311"), "LY311 [一覧の形]")
}

# 一覧の組は通し、data の lifecycle は見ない。
test_LY312_allow_listed if {
	count(with_id(denies(fx("LY312_allow_listed")), "LY312")) == 0
}

# 一覧の形が崩れているときは、LY312 を評価しない（LY311 だけで落とす）。
test_LY312_allow_not_evaluated_without_list if {
	count(with_id(owned_denies(fx("LY312_deny_unlisted"), []), "LY312")) == 0
}

test_LY312_deny_all if {
	only_with(with_id(denies(fx("LY312_deny_all")), "LY312"), "modules/m/main.tf の resource aws_ecs_service.this の lifecycle.ignore_changes が all です")
}

test_LY312_deny_outside_list if {
	every name in ["LY312_deny_unlisted", "LY312_deny_string", "LY312_deny_partial", "LY312_deny_mixed", "LY312_deny_other_type", "LY312_deny_cross_pair"] {
		only_with(with_id(denies(fx(name)), "LY312"), "lifecycle.ignore_changes に、ADR-0601 決定20 の一覧の外のもの")
	}
}

# 一覧から組を外すと、その組を使う resource が落ちる（一覧を data から読んでいること）。
test_LY312_deny_when_pair_removed_from_list if {
	owned := [{"type": "aws_ecs_service", "attribute": "task_definition"}]
	msgs := with_id(owned_denies(fx("LY312_allow_listed"), owned), "LY312")
	only_with(msgs, "resource aws_organizations_organization.this")
}

# 空の list と、空の list に畳まれる式は、一覧の外とは別の文で落とす（決定20 は空の list を禁じないが、区別できない）。
test_LY312_deny_empty_list if {
	every name in ["LY312_deny_empty_literal", "LY312_deny_folded_expression"] {
		only_with(with_id(denies(fx(name)), "LY312"), "lifecycle.ignore_changes が空の list か、空の list に畳まれる式です")
	}
}
