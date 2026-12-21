package root

uncalled_decl(us) := object.union(fixture_decl, {"uncalled_usecases": us})

denies_uncalled(name, us) := with_id(denies_with(fx(name), listed_of(fx(name)), counts_of(fx(name)), uncalled_decl(us)), "RT108")

# --- RT108 ---

test_RT108_deny_workload_root_calls_uncalled_usecase if {
	denies_uncalled("RT107_allow_true_with_alarm_usecase", ["g"]) == {"RT108 [呼ばない usecase] env/mem/main.tf の module.g が g を呼びます（宣言 uncalled_usecases）"}
}

test_RT108_allow_empty_declaration if {
	count(denies_uncalled("RT107_allow_true_with_alarm_usecase", [])) == 0
}

test_RT108_allow_other_usecase_declared if {
	count(denies_uncalled("RT107_allow_true_with_alarm_usecase", ["x"])) == 0
}

# Terraform が構成として読まないファイルの呼び出しは数えない。
test_RT108_allow_call_in_ignored_file if {
	count(denies_uncalled("RT107_allow_false_with_alarm_usecase_in_ignored_file", ["g"])) == 0
}

# identity root の呼び出しは見ない（b は env/mem/identity だけが呼ぶ）。
test_RT108_allow_identity_root_call if {
	count(denies_uncalled("RT107_allow_true_with_alarm_usecase", ["b"])) == 0
}

# --- RT001（uncalled_usecases） ---

test_RT001_allow_uncalled_usecases if {
	count(with_id(denies_decl(uncalled_decl(["g", "x-1"])), "RT001")) == 0
}

test_RT001_deny_uncalled_usecases_shapes if {
	want := "RT001 [宣言の形] data.root_decl.uncalled_usecases が、重複の無い usecase の名前（英小文字・数字・ハイフン）の配列ではありません"
	every us in [null, {}, "g", ["g", "g"], ["G"], ["usecases/g"], [1]] {
		want in with_id(denies_decl(uncalled_decl(us)), "RT001")
	}
}

test_RT001_deny_uncalled_usecases_missing if {
	"RT001 [宣言の形] data.root_decl.uncalled_usecases が、重複の無い usecase の名前（英小文字・数字・ハイフン）の配列ではありません" in with_id(denies_decl(object.remove(fixture_decl, ["uncalled_usecases"])), "RT001")
}
