package layer

# project の token の語（LY601）。fx・denies・with_id・only_with は input_test.rego が持つ。

# module の呼び出しの名前は問わず、source で決まる。ほかの validation と並んでよく、internal/ の variable "project" は対象の外。
test_LY601_allow_contains_false_over_cloud_words if {
	count(with_id(denies(fx("LY601_allow_contains_false_over_cloud_words")), "LY601")) == 0
}

# 反復の変数の名前と、使わない添字の束縛は問わない。
test_LY601_allow_named_iterator_and_index if {
	count(with_id(denies(fx("LY601_allow_named_iterator_and_index")), "LY601")) == 0
}

test_LY601_deny_without_validation if {
	only_with(with_id(denies(fx("LY601_deny_without_validation")), "LY601"), "usecases/u/variables.tf の variable \"project\" が")
}

test_LY601_deny_only_unrelated_validation if {
	only_with(with_id(denies(fx("LY601_deny_only_unrelated_validation")), "LY601"), "usecases/u/variables.tf の variable \"project\" が")
}

test_LY601_deny_wrong_source_under_canonical_name if {
	only_with(with_id(denies(fx("LY601_deny_wrong_source_under_canonical_name")), "LY601"), "usecases/u/variables.tf の variable \"project\" が")
}

test_LY601_deny_other_module_beside_canonical if {
	only_with(with_id(denies(fx("LY601_deny_other_module_beside_canonical")), "LY601"), "usecases/u/variables.tf の variable \"project\" が")
}

test_LY601_deny_other_output if {
	only_with(with_id(denies(fx("LY601_deny_other_output")), "LY601"), "usecases/u/variables.tf の variable \"project\" が")
}

test_LY601_deny_unary_negation if {
	only_with(with_id(denies(fx("LY601_deny_unary_negation")), "LY601"), "usecases/u/variables.tf の variable \"project\" が")
}

test_LY601_deny_constant_word if {
	only_with(with_id(denies(fx("LY601_deny_constant_word")), "LY601"), "usecases/u/variables.tf の variable \"project\" が")
}

test_LY601_deny_reversed_arguments if {
	only_with(with_id(denies(fx("LY601_deny_reversed_arguments")), "LY601"), "usecases/u/variables.tf の variable \"project\" が")
}

test_LY601_deny_list_with_true if {
	only_with(with_id(denies(fx("LY601_deny_list_with_true")), "LY601"), "usecases/u/variables.tf の variable \"project\" が")
}

test_LY601_deny_anytrue if {
	only_with(with_id(denies(fx("LY601_deny_anytrue")), "LY601"), "usecases/u/variables.tf の variable \"project\" が")
}

test_LY601_deny_for_with_if if {
	only_with(with_id(denies(fx("LY601_deny_for_with_if")), "LY601"), "usecases/u/variables.tf の variable \"project\" が")
}

test_LY601_deny_other_variable if {
	only_with(with_id(denies(fx("LY601_deny_other_variable")), "LY601"), "usecases/u/variables.tf の variable \"project\" が")
}

test_LY601_deny_same_name_in_other_usecase if {
	only_with(with_id(denies(fx("LY601_deny_same_name_in_other_usecase")), "LY601"), "usecases/v/variables.tf の variable \"project\" が")
}
