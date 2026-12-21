package root

# uncalled_usecases を us に、global_metric_alarms の usecases を gus にした宣言。
uncalled_decl(us, gus) := object.union(fixture_decl, {
	"uncalled_usecases": us,
	"global_metric_alarms": {"notifier": "w", "input": "notify", "usecases": gus},
})

denies_uncalled(name, us, gus) := with_id(denies_with(fx(name), listed_of(fx(name)), counts_of(fx(name)), uncalled_decl(us, gus)), "RT108")

# --- RT108（呼び出し） ---

test_RT108_deny_workload_root_calls_uncalled_usecase if {
	denies_uncalled("RT107_allow_true_with_alarm_usecase", ["g"], ["g"]) == {"RT108 [呼ばない usecase] env/mem/main.tf の module.g が g を呼びます（宣言 uncalled_usecases）"}
}

# module の名前ではなく source の解決先で数え、一覧の先頭のほかの要素も見る。
test_RT108_deny_renamed_call_of_later_element if {
	denies_uncalled("RT106_allow_renamed_call", ["g", "w"], ["g"]) == {"RT108 [呼ばない usecase] env/mem/main.tf の module.renamed が w を呼びます（宣言 uncalled_usecases）"}
}

test_RT108_allow_not_called if {
	count(denies_uncalled("RT107_allow_true_with_alarm_usecase", ["x"], ["x"])) == 0
}

# Terraform が構成として読まないファイルの呼び出しは数えない。
test_RT108_allow_call_in_ignored_file if {
	count(denies_uncalled("RT107_allow_false_with_alarm_usecase_in_ignored_file", ["g"], ["g"])) == 0
}

# identity root の呼び出しは見ない（b は env/mem/identity だけが呼ぶ）。
test_RT108_allow_identity_root_call if {
	count(denies_uncalled("RT107_allow_true_with_alarm_usecase", ["b", "x"], ["x"])) == 0
}

# --- RT108（宣言の抜け） ---

test_RT108_deny_alarm_usecase_missing_from_declaration if {
	want := "RT108 [呼ばない usecase] 宣言 global_metric_alarms の usecases の g が、uncalled_usecases にありません"
	every us in [[], ["x"], ["gg"]] {
		want in denies_uncalled("ok_tree", us, ["g"])
	}
}

test_RT108_allow_alarm_usecases_covered if {
	count(denies_uncalled("ok_tree", ["x", "g"], ["g", "x"])) == 0
}

# 宣言の usecases の先頭のほかの要素の抜けも落とす。
test_RT108_deny_later_alarm_usecase_missing if {
	denies_uncalled("ok_tree", ["g"], ["g", "x"]) == {"RT108 [呼ばない usecase] 宣言 global_metric_alarms の usecases の x が、uncalled_usecases にありません"}
}

# --- RT001（uncalled_usecases） ---

test_RT001_allow_uncalled_usecases if {
	count(with_id(denies_decl(uncalled_decl(["g", "x-1"], ["g"])), "RT001")) == 0
}

test_RT001_deny_uncalled_usecases_shapes if {
	want := "RT001 [宣言の形] data.root_decl.uncalled_usecases が、重複の無い usecase の名前（英小文字・数字・ハイフン）の配列ではありません"
	every us in [null, {}, "g", ["g", "g"], ["G"], ["usecases/g"], [1]] {
		want in with_id(denies_decl(uncalled_decl(us, ["g"])), "RT001")
	}
}

test_RT001_deny_uncalled_usecases_missing if {
	"RT001 [宣言の形] data.root_decl.uncalled_usecases が、重複の無い usecase の名前（英小文字・数字・ハイフン）の配列ではありません" in with_id(denies_decl(object.remove(fixture_decl, ["uncalled_usecases"])), "RT001")
}
