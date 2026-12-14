package root

# RT302（root の module の引数への local の受け渡し）。fixture は env/mem/identity の module "b" の引数 repositories に local を渡す。
arg_decl := object.union(fixture_decl, {"local_arguments": [{
	"dirs": ["env/mem/identity"],
	"module": "b",
	"argument": "repositories",
	"local": "config_source_envs",
}]})

arg_denies(name) := with_id(denies_with(fx(name), listed_of(fx(name)), counts_of(fx(name)), arg_decl), "RT302")

arg_msg := "RT302 [module の引数の local] env/mem/identity の module \"b\" の引数 repositories が、local.config_source_envs をそのまま渡す式ではありません（宣言 local_arguments）"

test_RT302_allow_local_argument if {
	count(arg_denies("RT302_allow_local_argument")) == 0
}

test_RT302_deny_missing_argument if {
	arg_msg in arg_denies("RT302_deny_missing_argument")
}

# 関数を通すと、要素を変える・除く式と区別できないので落とす。
test_RT302_deny_transformed_argument if {
	arg_msg in arg_denies("RT302_deny_transformed_argument")
}

test_RT302_deny_literal_argument if {
	arg_msg in arg_denies("RT302_deny_literal_argument")
}

test_RT302_deny_other_local if {
	arg_msg in arg_denies("RT302_deny_other_local")
}

# 宣言の module が root に無ければ、引数を比べずに通さず、module の数を名指して落とす。
test_RT302_deny_module_absent if {
	d := object.union(fixture_decl, {"local_arguments": [{"dirs": ["env/mem/identity"], "module": "zz", "argument": "repositories", "local": "config_source_envs"}]})
	some m in with_id(denies_with(fx("RT302_allow_local_argument"), listed_of(fx("RT302_allow_local_argument")), counts_of(fx("RT302_allow_local_argument")), d), "RT302")
	contains(m, "env/mem/identity に module \"zz\" がちょうど1つではありません（0 個）")
}

# local_arguments は任意。在れば空でない配列で、組の形が崩れていれば RT001 で落とす。
test_RT001_allow_local_arguments_absent if {
	count(with_id(denies_decl(fixture_decl), "RT001")) == 0
}

test_RT001_deny_local_arguments_empty if {
	d := object.union(fixture_decl, {"local_arguments": []})
	some m in with_id(denies_decl(d), "RT001")
	contains(m, "local_arguments")
}

test_RT001_deny_local_arguments_bad_group if {
	every g in [
		{"dirs": [], "module": "b", "argument": "a", "local": "l"},
		{"dirs": ["usecases/w"], "module": "b", "argument": "a", "local": "l"},
		{"dirs": ["env/mem/identity"], "module": "b", "argument": "a"},
		{"dirs": ["env/mem/identity"], "module": "B", "argument": "a", "local": "l"},
		{"dirs": ["env/mem/identity", "env/mem/identity"], "module": "b", "argument": "a", "local": "l"},
	] {
		d := object.union(fixture_decl, {"local_arguments": [g]})
		some m in with_id(denies_decl(d), "RT001")
		contains(m, "local_arguments")
	}
}

# 組の先頭の root が正しくても、後の root の違反を名指して落ちる（先頭だけを調べる退化を落とす）。env/mgmt/identity の module "b" は
# 引数を持たない。
test_RT302_deny_later_dir if {
	d := object.union(fixture_decl, {"local_arguments": [{"dirs": ["env/mem/identity", "env/mgmt/identity"], "module": "b", "argument": "repositories", "local": "config_source_envs"}]})
	msgs := with_id(denies_with(fx("RT302_allow_local_argument"), listed_of(fx("RT302_allow_local_argument")), counts_of(fx("RT302_allow_local_argument")), d), "RT302")
	msgs == {"RT302 [module の引数の local] env/mgmt/identity の module \"b\" の引数 repositories が、local.config_source_envs をそのまま渡す式ではありません（宣言 local_arguments）"}
}
