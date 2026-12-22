package layer

# Terraform 本体の下限（LY501〜LY504）。fixture_pin は input_test.rego が持つ。

# bound_in と calls_in は、doc を入力にしたときの bound_of と calls。HCL の入力の形の検査が通るよう、denies と同じ data を渡す。
bound_in(doc, d) := b if {
	b := bound_of(d) with input as doc
		with data.layer_files as listed_of(doc)
		with data.hcl_parsed_files as parsed_of(doc)
		with data.hcl_block_counts as counts_of(doc)
}

calls_in(doc) := cs if {
	cs := calls with input as doc
		with data.layer_files as listed_of(doc)
		with data.hcl_parsed_files as parsed_of(doc)
		with data.hcl_block_counts as counts_of(doc)
}

# 正常例は全 deny が空であることを見る。読めずに LY502 になって比較に届かない退行も落とす。
test_LY501_allow_equal if {
	count(denies(fx("LY501_allow_equal"))) == 0
	bound_in(fx("LY501_allow_equal"), "usecases/u") == "1.11.0"
	bound_in(fx("LY501_allow_equal"), "usecases/u/internal/i") == "1.11.0"
	count(calls_in(fx("LY501_allow_equal"))) == 1
}

test_LY501_allow_higher if {
	count(denies(fx("LY501_allow_higher"))) == 0
	bound_in(fx("LY501_allow_higher"), "usecases/u") == "1.15.0"
	bound_in(fx("LY501_allow_higher"), "usecases/u/internal/i") == "1.11.0"
}

test_LY501_allow_test_run_module if {
	msgs := denies(fx("LY501_allow_test_run_module"))
	count(with_id(msgs, "LY501")) == 0
	count(with_id(msgs, "LY502")) == 0
}

test_LY501_deny_lower_without_upper if {
	msgs := denies(fx("LY501_deny_lower_without_upper"))
	only_with(with_id(msgs, "LY501"), "下限 1.9.0 が、呼ぶ module.i（usecases/u/internal/i）の下限 1.11.0 を下回ります")
	count(with_id(msgs, "LY502")) == 0
}

test_LY501_deny_lower if {
	only_with(with_id(denies(fx("LY501_deny_lower")), "LY501"), "usecases/u の required_version の下限 1.9.0 が、呼ぶ module.i（usecases/u/internal/i）の下限 1.11.0 を下回ります")
}

test_LY502_allow_declared if {
	count(with_id(denies(fx("LY501_allow_equal")), "LY502")) == 0
}

test_LY502_deny_missing if {
	msgs := with_id(denies(fx("LY502_deny_missing")), "LY502")
	only_with(msgs, "usecases/u は module の呼び出し（usecases/u の module.i）に関わりますが、required_version を宣言していません")
	count(with_id(denies(fx("LY502_deny_missing")), "LY501")) == 0
}

test_LY502_deny_unreadable if {
	only_with(with_id(denies(fx("LY502_deny_unreadable")), "LY502"), "usecases/u/internal/i の required_version を `>= x.y.z` か `>= x.y.z, < a.b.c` の文字列として読めません")
	count(with_id(denies(fx("LY502_deny_unreadable")), "LY501")) == 0
}

test_LY502_deny_duplicate if {
	only_with(with_id(denies(fx("LY502_deny_duplicate")), "LY502"), "modules/a が required_version を2つ以上宣言しています")
}

test_LY502_deny_both_missing if {
	msgs := with_id(denies(fx("LY502_deny_both_missing")), "LY502")
	count(msgs) == 2
	some caller in msgs
	contains(caller, "usecases/u は module の呼び出し（usecases/u の module.i）")
	some callee in msgs
	contains(callee, "usecases/u/internal/i は module の呼び出し（usecases/u の module.i）")
	count(with_id(denies(fx("LY502_deny_both_missing")), "LY501")) == 0
}

test_LY502_allow_callee_dir_absent if {
	msgs := denies(fx("LY502_allow_callee_dir_absent"))
	count(with_id(msgs, "LY502")) == 0
	count(with_id(msgs, "LY204")) == 1
}

test_LY502_deny_upper_leading_zero if {
	only_with(with_id(denies(fx("LY502_deny_upper_leading_zero")), "LY502"), "modules/a の required_version を")
}

test_LY502_deny_not_string if {
	only_with(with_id(denies(fx("LY502_deny_not_string")), "LY502"), "modules/a の required_version を")
}

test_LY502_deny_duplicate_in_caller if {
	msgs := denies(fx("LY502_deny_duplicate_in_caller"))
	only_with(with_id(msgs, "LY502"), "usecases/u が required_version を2つ以上宣言しています")
	count(with_id(msgs, "LY501")) == 0
}

test_LY502_deny_attribute_outside_terraform_block if {
	only_with(with_id(denies(fx("LY502_deny_attribute_outside_terraform_block")), "LY502"), "usecases/u は module の呼び出し（usecases/u の module.i）に関わりますが、required_version を宣言していません")
}

test_LY502_deny_two_lower_bounds if {
	only_with(with_id(denies(fx("LY502_deny_two_lower_bounds")), "LY502"), "usecases/u/internal/i の required_version を")
	count(with_id(denies(fx("LY502_deny_two_lower_bounds")), "LY501")) == 0
}

test_LY502_deny_leading_zero if {
	only_with(with_id(denies(fx("LY502_deny_leading_zero")), "LY502"), "modules/a の required_version を")
}

test_LY502_deny_duplicate_same_value if {
	only_with(with_id(denies(fx("LY502_deny_duplicate_same_value")), "LY502"), "modules/a が required_version を2つ以上宣言しています")
}

test_LY502_deny_caller_with_unresolved_target if {
	only_with(with_id(denies(fx("LY502_deny_caller_with_unresolved_target")), "LY502"), "modules/a は module の呼び出し（modules/a の module.x）に関わりますが")
}

test_LY503_allow_not_pin if {
	count(with_id(denies(fx("LY503_allow_not_pin")), "LY503")) == 0
}

test_LY503_deny_pin_value if {
	msgs := pin_denies(fx("LY503_allow_not_pin"), "1.7.0")
	only_with(with_id(msgs, "LY503"), "modules/a の required_version の下限 1.7.0 が、mise.toml の Terraform の pin と同じです")
	count(with_id(pin_denies(fx("LY503_allow_not_pin"), "1.7.1"), "LY503")) == 0
}

test_LY503_deny_pin if {
	only_with(with_id(denies(fx("LY503_deny_pin")), "LY503"), "modules/a の required_version の下限 9.9.9 が、mise.toml の Terraform の pin と同じです")
}

pin_denies(doc, pin) := result if {
	result := deny with input as doc
		with data.layer_decl as fixture_decl
		with data.layer_files as listed_of(doc)
		with data.hcl_parsed_files as parsed_of(doc)
		with data.hcl_block_counts as counts_of(doc)
		with data.layer_schema as fixture_schema
		with data.terraform_pin as pin
		with data.owned_attributes as fixture_owned
}

test_LY504_allow_valid_pin if {
	count(with_id(pin_denies(fx("LY503_allow_not_pin"), "1.17.2"), "LY504")) == 0
}

test_LY504_deny_invalid_pin if {
	count(with_id(pin_denies(fx("LY503_allow_not_pin"), "1.17"), "LY504")) == 1
	count(with_id(pin_denies(fx("LY503_allow_not_pin"), 1), "LY504")) == 1
	count(with_id(pin_denies(fx("LY503_allow_not_pin"), "1.17.2-rc.1"), "LY504")) == 1
	count(with_id(pin_denies(fx("LY503_allow_not_pin"), "1.17.2+build"), "LY504")) == 1
	count(with_id(pin_denies(fx("LY503_allow_not_pin"), "1.017.2"), "LY504")) == 1
}

test_LY504_deny_missing_pin if {
	msgs := deny with input as fx("LY503_allow_not_pin")
		with data.layer_decl as fixture_decl
		with data.layer_files as listed_of(fx("LY503_allow_not_pin"))
		with data.hcl_parsed_files as parsed_of(fx("LY503_allow_not_pin"))
		with data.hcl_block_counts as counts_of(fx("LY503_allow_not_pin"))
		with data.layer_schema as fixture_schema
	count(with_id(msgs, "LY504")) == 1
}

test_LY504_deny_missing_pin_without_declarations if {
	msgs := deny with input as fx("ok_module")
		with data.layer_decl as fixture_decl
		with data.layer_files as listed_of(fx("ok_module"))
		with data.hcl_parsed_files as parsed_of(fx("ok_module"))
		with data.hcl_block_counts as counts_of(fx("ok_module"))
		with data.layer_schema as fixture_schema
		with data.owned_attributes as fixture_owned
	count(msgs) == 1
	count(with_id(msgs, "LY504")) == 1
}
