package layer

# project の token の語（LY601）。fx・denies・with_id・only_with は input_test.rego が持つ。

# module の呼び出しの名前は問わず、source で決まる。ほかの validation と並んでよく、internal/ の variable "project" は対象の外。
test_LY601_allow_contains_false_over_cloud_words if {
	count(with_id(denies(fx("LY601_allow_contains_false_over_cloud_words")), "LY601")) == 0
}

test_LY601_deny_without_validation if {
	only_with(with_id(denies(fx("LY601_deny_without_validation")), "LY601"), "usecases/u/variables.tf の variable \"project\" が")
}

test_LY601_deny_wrong_source_under_canonical_name if {
	only_with(with_id(denies(fx("LY601_deny_wrong_source_under_canonical_name")), "LY601"), "usecases/u/variables.tf の variable \"project\" が")
}

test_LY601_deny_unary_negation if {
	only_with(with_id(denies(fx("LY601_deny_unary_negation")), "LY601"), "usecases/u/variables.tf の variable \"project\" が")
}

test_LY601_deny_constant_word if {
	only_with(with_id(denies(fx("LY601_deny_constant_word")), "LY601"), "usecases/u/variables.tf の variable \"project\" が")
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
