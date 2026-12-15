package root

with_required(r) := object.union(object.remove(fixture_decl, ["required_callers"]), {"required_callers": r})

rt106(name) := with_id(denies(fx(name)), "RT106")

# --- RT106 ---

test_RT106_allow_one_unconditional_call if {
	count(with_id(denies(ok_tree), "RT106")) == 0
}

test_RT106_allow_renamed_call if {
	count(denies(fx("RT106_allow_renamed_call"))) == 0
}

test_RT106_allow_equivalent_relative_source if {
	count(denies(fx("RT106_allow_equivalent_relative_source"))) == 0
}

test_RT106_allow_call_in_other_file if {
	count(denies(fx("RT106_allow_call_in_other_file"))) == 0
}

test_RT106_allow_excepted_root if {
	doc := fx("RT106_allow_excepted_root")
	msgs := denies_with(doc, listed_of(doc), counts_of(doc), with_required({"w": {"except": ["other"]}}))
	count(msgs) == 0
}

test_RT106_allow_meta_arguments_on_unrelated_call if {
	count(denies(fx("RT106_allow_meta_arguments_on_unrelated_call"))) == 0
}

test_RT106_allow_one_visible_call_with_hidden_duplicate if {
	count(rt106("RT106_allow_one_visible_call_with_hidden_duplicate")) == 0
}

test_RT106_deny_non_excepted_root_without_call if {
	msgs := rt106("RT106_deny_non_excepted_root_without_call")
	msgs == {"RT106 [求める呼び出し] env/other が usecases/w を 0 回呼びます（ちょうど1回を期待。宣言 required_callers）"}
}

test_RT106_deny_no_call if {
	rt106("RT106_deny_no_call") == {"RT106 [求める呼び出し] env/mem が usecases/w を 0 回呼びます（ちょうど1回を期待。宣言 required_callers）"}
}

test_RT106_deny_call_only_in_hidden_file if {
	rt106("RT106_deny_call_only_in_hidden_file") == {"RT106 [求める呼び出し] env/mem が usecases/w を 0 回呼びます（ちょうど1回を期待。宣言 required_callers）"}
}

test_RT106_deny_two_calls if {
	rt106("RT106_deny_two_calls") == {"RT106 [求める呼び出し] env/mem が usecases/w を 2 回呼びます（ちょうど1回を期待。宣言 required_callers）"}
}

test_RT106_deny_two_calls_across_files if {
	rt106("RT106_deny_two_calls_across_files") == {"RT106 [求める呼び出し] env/mem が usecases/w を 2 回呼びます（ちょうど1回を期待。宣言 required_callers）"}
}

test_RT106_deny_same_name_other_source if {
	rt106("RT106_deny_same_name_other_source") == {"RT106 [求める呼び出し] env/mem が usecases/w を 0 回呼びます（ちょうど1回を期待。宣言 required_callers）"}
}

test_RT106_deny_count_zero if {
	rt106("RT106_deny_count_zero") == {"RT106 [求める呼び出し] env/mem/main.tf の module.w が usecases/w を count つきで呼びます。評価の後に0個になりうるので、無条件に呼ぶ"}
}

test_RT106_deny_for_each_empty if {
	rt106("RT106_deny_for_each_empty") == {"RT106 [求める呼び出し] env/mem/main.tf の module.w が usecases/w を for_each つきで呼びます。評価の後に0個になりうるので、無条件に呼ぶ"}
}

test_RT106_deny_count_one if {
	rt106("RT106_deny_count_one") == {"RT106 [求める呼び出し] env/mem/main.tf の module.w が usecases/w を count つきで呼びます。評価の後に0個になりうるので、無条件に呼ぶ"}
}

test_RT106_deny_nonempty_for_each if {
	rt106("RT106_deny_nonempty_for_each") == {"RT106 [求める呼び出し] env/mem/main.tf の module.w が usecases/w を for_each つきで呼びます。評価の後に0個になりうるので、無条件に呼ぶ"}
}

test_RT106_deny_no_workload_root if {
	rt106("RT106_deny_no_workload_root") == {"RT106 [求める呼び出し] required_callers.w が見る workload root が0件です（except がすべてを外しているか、workload root が無い）"}
}

test_terraform_ignored_hidden_backup_and_lock_names if {
	every n in [".a.tf", "a.tf~", "#a.tf#"] {
		terraform_ignored(n)
	}
	every n in ["a.tf", "a#.tf", "#a.tf"] {
		not terraform_ignored(n)
	}
}

test_RT106_deny_every_root_excepted if {
	msgs := with_id(denies_decl(with_required({"w": {"except": ["mem"]}})), "RT106")
	msgs == {"RT106 [求める呼び出し] required_callers.w が見る workload root が0件です（except がすべてを外しているか、workload root が無い）"}
}

# --- RT001（required_callers） ---

test_RT001_allow_required_callers if {
	count(with_id(denies(ok_tree), "RT001")) == 0
}

test_RT001_deny_required_callers_not_object if {
	every d in [object.remove(fixture_decl, ["required_callers"]), with_required(["w"])] {
		some m in with_id(denies_decl(d), "RT001")
		contains(m, "required_callers がオブジェクトではありません")
	}
}

test_RT001_deny_required_callers_empty if {
	some m in with_id(denies_decl(with_required({})), "RT001")
	contains(m, "required_callers が空です")
}

test_RT001_deny_required_callers_except_shapes if {
	every v in [[], {}, {"except": "mem"}, {"except": ["mem", "mem"]}, {"except": ["Mem/x"]}, {"except": [], "extra": 1}] {
		with_id(denies_decl(with_required({"w": v})), "RT001") == {"RT001 [宣言の形] required_callers.w が、except（重複の無い env の名前の配列）だけを持つオブジェクトではありません"}
	}
}

test_RT001_deny_required_callers_and_usecases if {
	some m in with_id(denies_decl(with_required({"w": {"except": []}, "b": {"except": []}})), "RT001")
	contains(m, "b を usecases と required_callers の両方に宣言しています")
}

test_RT001_deny_required_callers_against_workload_bound if {
	doc := fx("RT106_allow_excepted_root")
	msgs := with_id(denies_with(doc, listed_of(doc), counts_of(doc), fixture_decl), "RT001")
	msgs == {"RT001 [宣言の形] required_callers.w が env/other を求めますが、workload_bound は w を env/mem だけに縛ります（except に足すか、どちらかの宣言を直す）"}
}

test_RT001_allow_required_callers_excepting_other_than_bound if {
	doc := fx("RT106_allow_excepted_root")
	msgs := with_id(denies_with(doc, listed_of(doc), counts_of(doc), with_required({"w": {"except": ["other"]}})), "RT001")
	count(msgs) == 0
}

# --- RT004（required_callers） ---

test_RT004_deny_required_callers_usecase_missing if {
	with_id(denies_decl(with_required({"w": {"except": []}, "typo": {"except": []}})), "RT004") == {"RT004 [宣言が実体を指さない] required_callers.typo を宣言していますが、usecases/typo に .tf がありません"}
}

test_RT004_deny_required_callers_except_root_missing if {
	with_id(denies_decl(with_required({"w": {"except": ["gone"]}})), "RT004") == {"RT004 [宣言が実体を指さない] required_callers.w.except の gone の workload root（env/gone）に .tf がありません"}
}
