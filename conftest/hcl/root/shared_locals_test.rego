package root

# RT301（root の間の locals の一致）。fixture は env/mem の workload root と identity root に同じ名前の locals を置く。
shared_decl := object.union(fixture_decl, {"shared_locals": [{
	"dirs": ["env/mem", "env/mem/identity"],
	"names": {"config_source_envs": "env_list", "guardduty_source_env": "env"},
}]})

shared_denies(name) := with_id(denies_with(fx(name), listed_of(fx(name)), counts_of(fx(name)), shared_decl), "RT301")

test_RT301_allow_same_locals if {
	count(denies_with(fx("RT301_allow_same_locals"), listed_of(fx("RT301_allow_same_locals")), counts_of(fx("RT301_allow_same_locals")), shared_decl)) == 0
}

# 宣言から shared_locals を消すと、RT301 が何も比べないまま通らないよう、RT001 で落とす。
test_RT001_deny_missing_shared_locals if {
	d := object.remove(fixture_decl, ["shared_locals"])
	some m in with_id(denies_decl(d), "RT001")
	contains(m, "shared_locals が無いか")
}

test_RT301_deny_order_mismatch if {
	some m in shared_denies("RT301_deny_order_mismatch")
	contains(m, "local.config_source_envs の字面が env/mem")
}

test_RT301_deny_value_mismatch if {
	some m in shared_denies("RT301_deny_value_mismatch")
	contains(m, "local.guardduty_source_env の字面が env/mem")
}

test_RT301_deny_missing if {
	some m in shared_denies("RT301_deny_missing")
	contains(m, "env/mem/identity の locals に guardduty_source_env がちょうど1つではありません（0 個）")
}

test_RT301_deny_duplicate_definition if {
	some m in shared_denies("RT301_deny_duplicate_definition")
	contains(m, "env/mem の locals に guardduty_source_env がちょうど1つではありません（2 個）")
}

test_RT301_deny_not_literal if {
	some m in shared_denies("RT301_deny_not_literal")
	contains(m, "env/mem/identity の local.guardduty_source_env が、env のリテラル")
}

test_RT301_deny_duplicate_env if {
	msgs := shared_denies("RT301_deny_duplicate_env")
	some m in msgs
	contains(m, "env/mem の local.config_source_envs が、env_list のリテラル")
	some m2 in msgs
	contains(m2, "env/mem/identity の local.config_source_envs が、env_list のリテラル")
}

test_RT301_deny_wrong_type if {
	some m in shared_denies("RT301_deny_wrong_type")
	contains(m, "local.guardduty_source_env が、env のリテラル")
}

# 退化した入力: どちらの root にも無い local を名指すと、両方の root を名指して落ちる。
test_RT301_deny_absent_in_every_root if {
	msgs := with_id(denies_with(ok_tree, listed_of(ok_tree), counts_of(ok_tree), shared_decl), "RT301")
	count({m | some m in msgs; contains(m, "guardduty_source_env がちょうど1つではありません（0 個）")}) == 2
}

test_RT001_deny_shared_locals_single_dir if {
	d := object.union(fixture_decl, {"shared_locals": [{"dirs": ["env/mem"], "names": {"x": "env"}}]})
	some m in with_id(denies_decl(d), "RT001")
	contains(m, "shared_locals")
}

test_RT001_deny_shared_locals_unknown_kind if {
	d := object.union(fixture_decl, {"shared_locals": [{"dirs": ["env/mem", "env/mem/identity"], "names": {"x": "string"}}]})
	some m in with_id(denies_decl(d), "RT001")
	contains(m, "shared_locals")
}

test_RT001_deny_shared_locals_not_root if {
	d := object.union(fixture_decl, {"shared_locals": [{"dirs": ["env/mem", "usecases/w"], "names": {"x": "env"}}]})
	some m in with_id(denies_decl(d), "RT001")
	contains(m, "shared_locals")
}

test_RT001_deny_shared_locals_empty_names if {
	d := json.patch(fixture_decl, [{"op": "replace", "path": "/shared_locals/0/names", "value": {}}])
	some m in with_id(denies_decl(d), "RT001")
	contains(m, "shared_locals")
}

# 空の配列は env_list のリテラルではない。両方の root を名指して落ち、入力は崩れていない（RT005 が無い）。
test_RT301_deny_empty_list if {
	msgs := denies(fx("RT301_deny_empty_list"))
	{m | some m in with_id(msgs, "RT301"); contains(m, "local.config_source_envs が、env_list のリテラル")} == {
		"RT301 [root の間の locals] env/mem の local.config_source_envs が、env_list のリテラル（env は env の名前の文字列、env_list は重複の無い env の名前の空でない配列、name_list は重複の無い20文字以内の論理名の配列）ではありません",
		"RT301 [root の間の locals] env/mem/identity の local.config_source_envs が、env_list のリテラル（env は env の名前の文字列、env_list は重複の無い env の名前の空でない配列、name_list は重複の無い20文字以内の論理名の配列）ではありません",
	}
	count(with_id(msgs, "RT005")) == 0
}

# 宣言の組の配列。配列でない（以前の1組のオブジェクトの形）、空の配列、組の1つが崩れていれば RT001 で落とす。
test_RT001_deny_shared_locals_not_array if {
	d := object.union(fixture_decl, {"shared_locals": {"dirs": ["env/mem", "env/mem/identity"], "names": {"x": "env"}}})
	some m in with_id(denies_decl(d), "RT001")
	contains(m, "shared_locals")
}

test_RT001_deny_shared_locals_empty_array if {
	d := object.union(fixture_decl, {"shared_locals": []})
	some m in with_id(denies_decl(d), "RT001")
	contains(m, "shared_locals")
}

test_RT001_deny_shared_locals_one_broken_group if {
	d := object.union(fixture_decl, {"shared_locals": [fixture_decl.shared_locals[0], {"dirs": ["env/mem"], "names": {"x": "env"}}]})
	some m in with_id(denies_decl(d), "RT001")
	contains(m, "shared_locals")
}

# 2つ目の組も比べる。1つ目の組が通っても、2つ目の組の欠けを名指して落ちる。
test_RT301_deny_second_group_missing if {
	d := object.union(fixture_decl, {"shared_locals": [fixture_decl.shared_locals[0], {"dirs": ["env/mem", "env/mgmt/identity"], "names": {"image_registry_repositories": "name_list"}}]})
	msgs := with_id(denies_with(ok_tree, listed_of(ok_tree), counts_of(ok_tree), d), "RT301")
	some m in msgs
	contains(m, "env/mgmt/identity の locals に image_registry_repositories がちょうど1つではありません（0 個）")
}

name_decl := object.union(fixture_decl, {"shared_locals": [
	fixture_decl.shared_locals[0],
	{"dirs": ["env/mem", "env/mem/identity"], "names": {"image_registry_repositories": "name_list"}},
]})

name_denies(name) := with_id(denies_with(fx(name), listed_of(fx(name)), counts_of(fx(name)), name_decl), "RT301")

test_RT301_allow_name_list if {
	count(name_denies("RT301_allow_name_list")) == 0
}

# name_list は空でよい（repository を持たない env）。
test_RT301_allow_empty_name_list if {
	count(name_denies("RT301_allow_empty_name_list")) == 0
}

test_RT301_deny_name_list_mismatch if {
	some m in name_denies("RT301_deny_name_list_mismatch")
	contains(m, "local.image_registry_repositories の字面が env/mem")
}

test_RT301_deny_name_list_invalid if {
	msgs := name_denies("RT301_deny_name_list_invalid")
	{m | some m in msgs; contains(m, "local.image_registry_repositories が、name_list のリテラル")} == {
		"RT301 [root の間の locals] env/mem の local.image_registry_repositories が、name_list のリテラル（env は env の名前の文字列、env_list は重複の無い env の名前の空でない配列、name_list は重複の無い20文字以内の論理名の配列）ではありません",
		"RT301 [root の間の locals] env/mem/identity の local.image_registry_repositories が、name_list のリテラル（env は env の名前の文字列、env_list は重複の無い env の名前の空でない配列、name_list は重複の無い20文字以内の論理名の配列）ではありません",
	}
}
