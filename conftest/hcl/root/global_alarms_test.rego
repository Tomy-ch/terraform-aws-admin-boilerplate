package root

rt107(name) := with_id(denies(fx(name)), "RT107")

with_global(g) := object.union(object.remove(fixture_decl, ["global_metric_alarms"]), {"global_metric_alarms": g})

# --- RT107 ---

test_RT107_allow_false_without_alarm_usecase if {
	count(with_id(denies(ok_tree), "RT107")) == 0
}

# 宣言 g を呼ぶ root は RT108 で落ちる（uncalled_usecases）。ここでは RT107 だけを見る。
test_RT107_allow_true_with_alarm_usecase if {
	count(rt107("RT107_allow_true_with_alarm_usecase")) == 0
}

# Terraform が構成として読まないファイルの呼び出しは、呼ばないものとして数える。
test_RT107_allow_false_with_alarm_usecase_in_ignored_file if {
	count(rt107("RT107_allow_false_with_alarm_usecase_in_ignored_file")) == 0
}

test_RT107_deny_false_with_alarm_usecase if {
	rt107("RT107_deny_false_with_alarm_usecase") == {"RT107 [global の metric の alarm の通知先] env/mem/main.tf の module.w の notify が、参照や関数の呼び出しを含まない true ではありません（env/mem が [\"g\"] のどれかを呼ぶかで決まる。宣言 global_metric_alarms）"}
}

test_RT107_deny_true_without_alarm_usecase if {
	rt107("RT107_deny_true_without_alarm_usecase") == {"RT107 [global の metric の alarm の通知先] env/mem/main.tf の module.w の notify が、参照や関数の呼び出しを含まない false ではありません（env/mem が [\"g\"] のどれかを呼ぶかで決まる。宣言 global_metric_alarms）"}
}

test_RT107_deny_not_literal if {
	count(rt107("RT107_deny_not_literal")) == 1
}

test_RT107_deny_missing_input if {
	count(rt107("RT107_deny_missing_input")) == 1
}

test_RT107_deny_string_value if {
	count(rt107("RT107_deny_string_value")) == 1
}

# 宣言の input の名前が実体とずれると、どの呼び出しも入力を持たないとして落ちる。
test_RT107_deny_renamed_input_in_declaration if {
	msgs := with_id(denies_decl(with_global({"notifier": "w", "input": "other", "usecases": ["g"]})), "RT107")
	count(msgs) == 1
}

# --- RT001（global_metric_alarms） ---

test_RT001_allow_global_metric_alarms if {
	count(with_id(denies(ok_tree), "RT001")) == 0
}

test_RT001_deny_global_metric_alarms_shapes if {
	want := "RT001 [宣言の形] data.root_decl.global_metric_alarms が、notifier（required_callers の usecase）と input（英小文字で始まる英小文字・数字・_ の名前）と usecases（notifier を含まない、重複の無い usecase の名前の空でない配列）だけを持つオブジェクトではありません"
	every g in [
		null,
		[],
		{"notifier": "w", "input": "notify"},
		{"notifier": "w", "input": "notify", "usecases": ["g"], "extra": 1},
		{"notifier": "x", "input": "notify", "usecases": ["g"]},
		{"notifier": "w", "input": "Notify", "usecases": ["g"]},
		{"notifier": "w", "input": "notify", "usecases": []},
		{"notifier": "w", "input": "notify", "usecases": ["g", "g"]},
		{"notifier": "w", "input": "notify", "usecases": ["w"]},
		{"notifier": "w", "input": "notify", "usecases": ["G/x"]},
	] {
		want in with_id(denies_decl(with_global(g)), "RT001")
	}
}

test_RT001_deny_global_metric_alarms_missing if {
	some m in with_id(denies_decl(object.remove(fixture_decl, ["global_metric_alarms"])), "RT001")
	startswith(m, "RT001 [宣言の形] data.root_decl.global_metric_alarms が")
}
