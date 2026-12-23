package layer

# project の token の語（LY601）。fx・denies・with_id・only_with は input_test.rego が持つ。

# internal/ の variable "project" は対象の外で、validation を持たなくても落ちない。
test_LY601_allow_alltrue_over_cloud_words if {
	count(with_id(denies(fx("LY601_allow_alltrue_over_cloud_words")), "LY601")) == 0
}

test_LY601_deny_without_validation if {
	only_with(with_id(denies(fx("LY601_deny_without_validation")), "LY601"), "usecases/u/variables.tf の variable \"project\" が")
}

test_LY601_deny_not_project_token_module if {
	only_with(with_id(denies(fx("LY601_deny_not_project_token_module")), "LY601"), "usecases/u/variables.tf の variable \"project\" が")
}

test_LY601_deny_value_not_unary if {
	only_with(with_id(denies(fx("LY601_deny_value_not_unary")), "LY601"), "usecases/u/variables.tf の variable \"project\" が")
}

test_LY601_deny_without_var_project if {
	only_with(with_id(denies(fx("LY601_deny_without_var_project")), "LY601"), "usecases/u/variables.tf の variable \"project\" が")
}
