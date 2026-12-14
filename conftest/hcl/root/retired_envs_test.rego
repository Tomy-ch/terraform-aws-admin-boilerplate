package root

# RT303（外す env の一覧の包含）。fixture は env/mem の workload root を上位、identity root を部分集合とし、どちらも gd_retired を置く。
retired_decl_fixture := object.union(fixture_decl, {"retired_envs": {
	"superset": "env/mem",
	"subset": "env/mem/identity",
	"name": "gd_retired",
	"protected_envs": ["sec"],
	"source": {"type": "aws_ssm_parameter", "name": "account_ids", "attribute": "insecure_value"},
}})

retired_all(name) := denies_with(fx(name), listed_of(fx(name)), counts_of(fx(name)), retired_decl_fixture)

retired_denies(name) := with_id(retired_all(name), "RT303")

retired_shape_msg := "RT001 [宣言の形] data.root_decl.retired_envs が、superset と subset（違う2つの root のディレクトリ）と name（local の名前）と protected_envs（env の名前の配列）と source（共有の一覧の data source の type・name と、その JSON を持つ attribute）だけを持つオブジェクトではありません"

retired_condition_msg := "RT303 [外す env の一覧] env/mem の data.aws_ssm_parameter.account_ids が、ちょうど1つの lifecycle の中のちょうど1つの postcondition で、alltrue([for e in local.gd_retired : contains(keys(jsondecode(self.insecure_value)), e)]) の形の、local.gd_retired と self.insecure_value だけを参照する condition を持ちません"

test_RT303_allow_subset if {
	count(retired_all("RT303_allow_subset")) == 0
}

# workload root だけが外した途中（identity root は空）。
test_RT303_allow_superset_only if {
	count(retired_all("RT303_allow_superset_only")) == 0
}

# 包含は集合として比べ、並びの違う複数の要素の部分集合を通す。
test_RT303_allow_subset_reordered if {
	count(retired_all("RT303_allow_subset_reordered")) == 0
}

test_RT303_deny_missing_superset if {
	retired_denies("RT303_deny_missing_superset") == {"RT303 [外す env の一覧] env/mem の locals に gd_retired がちょうど1つではありません（0 個）（宣言 retired_envs）"}
}

test_RT303_deny_duplicate_definition_superset if {
	retired_denies("RT303_deny_duplicate_definition_superset") == {"RT303 [外す env の一覧] env/mem の locals に gd_retired がちょうど1つではありません（2 個）（宣言 retired_envs）"}
}

test_RT303_allow_empty if {
	count(retired_all("RT303_allow_empty")) == 0
}

# 宣言に retired_envs が無ければ、RT303 は何も見ない（実際の宣言が2つの root を名指すことは env/log-archive/identity のテストが見る）。
test_RT303_allow_without_decl if {
	count(with_id(denies(fx("RT303_deny_not_subset")), "RT303")) == 0
}

test_RT303_deny_not_subset if {
	retired_denies("RT303_deny_not_subset") == {"RT303 [外す env の一覧] env/mem/identity の local.gd_retired の [\"prd\", \"stg\"] が、env/mem の同じ local に無い（部分集合ではない）。上位の root から先に外します"}
}

test_RT303_deny_protected if {
	retired_denies("RT303_deny_protected") == {
		"RT303 [外す env の一覧] env/mem の local.gd_retired が、外せない env sec を含みます（宣言 retired_envs.protected_envs）",
		"RT303 [外す env の一覧] env/mem/identity の local.gd_retired が、外せない env sec を含みます（宣言 retired_envs.protected_envs）",
	}
}

test_RT303_deny_missing if {
	retired_denies("RT303_deny_missing") == {"RT303 [外す env の一覧] env/mem/identity の locals に gd_retired がちょうど1つではありません（0 個）（宣言 retired_envs）"}
}

test_RT303_deny_duplicate_definition if {
	retired_denies("RT303_deny_duplicate_definition") == {"RT303 [外す env の一覧] env/mem/identity の locals に gd_retired がちょうど1つではありません（2 個）（宣言 retired_envs）"}
}

# 参照を含む値は中身を読まずに落とし、包含は比べない。
test_RT303_deny_not_literal if {
	retired_denies("RT303_deny_not_literal") == {"RT303 [外す env の一覧] env/mem/identity の local.gd_retired が、重複の無い env の名前の配列（空でもよい）のリテラルではありません"}
}

test_RT303_deny_duplicate_env if {
	retired_denies("RT303_deny_duplicate_env") == {"RT303 [外す env の一覧] env/mem の local.gd_retired が、重複の無い env の名前の配列（空でもよい）のリテラルではありません"}
}

test_RT303_deny_wrong_type if {
	retired_denies("RT303_deny_wrong_type") == {
		"RT303 [外す env の一覧] env/mem の local.gd_retired が、重複の無い env の名前の配列（空でもよい）のリテラルではありません",
		"RT303 [外す env の一覧] env/mem/identity の local.gd_retired が、重複の無い env の名前の配列（空でもよい）のリテラルではありません",
	}
}

# 数字だけの値（アカウントの ID）は env の名前でない。両方の root で同じ値でも落とし、値をメッセージに出さない。
test_RT303_deny_account_id if {
	msgs := retired_denies("RT303_deny_account_id")
	msgs == {
		"RT303 [外す env の一覧] env/mem の local.gd_retired が、重複の無い env の名前の配列（空でもよい）のリテラルではありません",
		"RT303 [外す env の一覧] env/mem/identity の local.gd_retired が、重複の無い env の名前の配列（空でもよい）のリテラルではありません",
	}
	every m in retired_all("RT303_deny_account_id") {
		not contains(m, "123456789012")
	}
}

# 鍵が在って値が null なら、省いたことにせず RT001 で落とす。
test_RT001_deny_retired_envs_null if {
	d := object.union(fixture_decl, {"retired_envs": null})
	some m in with_id(denies_decl(d), "RT001")
	contains(m, "retired_envs")
}

test_RT001_deny_retired_envs_unknown_key if {
	d := json.patch(retired_decl_fixture, [{"op": "add", "path": "/retired_envs/extra", "value": 1}])
	some m in with_id(denies_decl(d), "RT001")
	contains(m, "retired_envs")
}

test_RT001_deny_retired_envs_same_root if {
	d := json.patch(retired_decl_fixture, [{"op": "replace", "path": "/retired_envs/subset", "value": "env/mem"}])
	some m in with_id(denies_decl(d), "RT001")
	contains(m, "retired_envs")
}

test_RT001_deny_retired_envs_not_root if {
	d := json.patch(retired_decl_fixture, [{"op": "replace", "path": "/retired_envs/superset", "value": "usecases/w"}])
	some m in with_id(denies_decl(d), "RT001")
	contains(m, "retired_envs")
}

test_RT001_deny_retired_envs_protected_not_env if {
	d := json.patch(retired_decl_fixture, [{"op": "replace", "path": "/retired_envs/protected_envs", "value": ["Sec"]}])
	some m in with_id(denies_decl(d), "RT001")
	contains(m, "retired_envs")
}

# 宣言の形が崩れていれば、RT303 は評価しない（RT001 だけで落ちる）。
test_RT001_deny_retired_envs_not_object if {
	d := object.union(fixture_decl, {"retired_envs": ["env/mem"]})
	msgs := denies_with(fx("RT303_deny_not_subset"), listed_of(fx("RT303_deny_not_subset")), counts_of(fx("RT303_deny_not_subset")), d)
	some m in with_id(msgs, "RT001")
	contains(m, "retired_envs")
	count(with_id(msgs, "RT303")) == 0
}

test_RT303_deny_source_missing if {
	retired_denies("RT303_deny_source_missing") == {"RT303 [外す env の一覧] env/mem に data.aws_ssm_parameter.account_ids がちょうど1つではありません（0 個）（宣言 retired_envs.source）"}
}

test_RT303_deny_source_missing_lifecycle if {
	retired_denies("RT303_deny_source_missing_lifecycle") == {retired_condition_msg}
}

test_RT303_deny_source_wrong_condition if {
	retired_denies("RT303_deny_source_wrong_condition") == {retired_condition_msg}
}

test_RT303_deny_source_two_postconditions if {
	retired_denies("RT303_deny_source_two_postconditions") == {retired_condition_msg}
}

# 文字列（heredoc）の中に data source の block を丸ごと写しても block でないので数えず、lifecycle の無い本物を落とす。
test_RT303_deny_source_heredoc_copy if {
	retired_denies("RT303_deny_source_heredoc_copy") == {retired_condition_msg}
	count(with_id(retired_all("RT303_deny_source_heredoc_copy"), "RT005")) == 0
}

test_RT001_deny_retired_envs_source_shape if {
	every v in [null, {}, {"type": "aws_ssm_parameter", "name": "account_ids"}, {"type": "aws_ssm_parameter", "name": "account_ids", "attribute": "Insecure"}] {
		d := json.patch(retired_decl_fixture, [{"op": "replace", "path": "/retired_envs/source", "value": v}])
		some m in with_id(denies_decl(d), "RT001")
		contains(m, "retired_envs")
	}
}

test_RT303_deny_source_missing_subset if {
	retired_denies("RT303_deny_source_missing_subset") == {"RT303 [外す env の一覧] env/mem/identity に data.aws_ssm_parameter.account_ids がちょうど1つではありません（0 個）（宣言 retired_envs.source）"}
}

# 参照する attribute が宣言の source.attribute（insecure_value）でなければ落とす。
test_RT303_deny_source_other_attribute if {
	retired_denies("RT303_deny_source_other_attribute") == {retired_condition_msg}
}

# 正しい postcondition でも2つ在れば落とす。
test_RT303_deny_source_two_correct_postconditions if {
	retired_denies("RT303_deny_source_two_correct_postconditions") == {retired_condition_msg}
}

test_RT303_deny_source_duplicate_block if {
	retired_denies("RT303_deny_source_duplicate_block") == {"RT303 [外す env の一覧] env/mem に data.aws_ssm_parameter.account_ids がちょうど1つではありません（2 個）（宣言 retired_envs.source）"}
}

test_RT001_deny_retired_envs_source_extra_key if {
	d := json.patch(retired_decl_fixture, [{"op": "add", "path": "/retired_envs/source/extra", "value": "x"}])
	with_id(denies_decl(d), "RT001") == {retired_shape_msg}
}

test_RT001_deny_retired_envs_source_removed if {
	d := json.patch(retired_decl_fixture, [{"op": "remove", "path": "/retired_envs/source"}])
	with_id(denies_decl(d), "RT001") == {retired_shape_msg}
}

# condition の for の中身だけを崩した fixture（参照の集合は local.gd_retired と self.insecure_value のまま）。
# 内側の正しい for を、本体が常に真の外側の for で包んだもの。
test_RT303_deny_source_always_true if {
	retired_denies("RT303_deny_source_always_true") == {retired_condition_msg}
}

# 反復対象と本体の一覧を取り違えたもの（共有の一覧の env が外す一覧に在るかを見てしまう）。
test_RT303_deny_source_swapped_collection if {
	retired_denies("RT303_deny_source_swapped_collection") == {retired_condition_msg}
}

# 本体と参照を保ったまま、反復対象だけを常に空の一覧にしたもの（alltrue([]) は真）。
test_RT303_deny_source_empty_collection if {
	retired_denies("RT303_deny_source_empty_collection") == {retired_condition_msg}
}

# 本体が反復変数でなく固定の env を見るもの。
test_RT303_deny_source_literal_member if {
	retired_denies("RT303_deny_source_literal_member") == {retired_condition_msg}
}

# 反復変数の名前は問わず、本体がその反復変数を見ればよい。
test_RT303_allow_renamed_iterator if {
	count(retired_all("RT303_allow_renamed_iterator")) == 0
}

test_RT303_deny_source_wrong_function if {
	retired_denies("RT303_deny_source_wrong_function") == {retired_condition_msg}
}

test_RT303_deny_source_for_cond if {
	retired_denies("RT303_deny_source_for_cond") == {retired_condition_msg}
}

test_RT303_deny_source_for_key_var if {
	retired_denies("RT303_deny_source_for_key_var") == {retired_condition_msg}
}
