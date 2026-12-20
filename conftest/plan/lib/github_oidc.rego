# GitHub Actions の OIDC を信頼する role の信頼条件の共通の形（ADR-0602 決定14 の第1項・決定15・決定19）。
package plan.lib

github_issuer := "token.actions.githubusercontent.com"

github_required_keys := {sprintf("%s:%s", [github_issuer, k]) | some k in ["aud", "sub", "repository_id", "repository_owner_id"]}

# 不変形式の sub: repo:<owner>@<owner_id>/<repo>@<repo_id>:environment:<name>
github_sub_pattern := `^repo:[^/@:*?]+@([0-9]+)/[^/@:*?]+@([0-9]+):environment:[^:*?]+$`

# Condition か StringEquals が無い文書でも、これを使う規則が未定義で黙らないよう空の object を返す。
github_string_equals(s) := object.get(object.get(s, "Condition", {}), "StringEquals", {})

github_aud_is_sts(eq) if eq[sprintf("%s:aud", [github_issuer])] == "sts.amazonaws.com"

github_allow_web_identity(s) if {
	s.Effect == "Allow"
	lower_all(s.Action) == ["sts:assumerolewithwebidentity"]
	not s.NotAction
	not s.NotPrincipal
}

github_single_literal(v) if {
	is_string(v)
	not contains(v, "*")
	not contains(v, "?")
}

github_sub_consistent(eq) if {
	m := regex.find_all_string_submatch_n(github_sub_pattern, eq[sprintf("%s:sub", [github_issuer])], 1)
	m[0][1] == eq[sprintf("%s:repository_owner_id", [github_issuer])]
	m[0][2] == eq[sprintf("%s:repository_id", [github_issuer])]
}

# 改名の間の sub（deployment-identity/ADR-0101 決定8）: 1つの字面か、リポジトリの名前だけが違う2つの字面の配列。
# 名前の部分だけを外した形が2つで一致し、名前が違うことを見る。
github_sub_renamed_pattern := `^(repo:[^/@:*?]+@[0-9]+/)([^/@:*?]+)(@[0-9]+:environment:[^:*?]+)$`

github_sub_values(v) := [v] if is_string(v)

github_sub_values(v) := v if {
	is_array(v)
	count(v) == 2
	every x in v {
		github_single_literal(x)
	}
	a := regex.find_all_string_submatch_n(github_sub_renamed_pattern, v[0], 1)
	b := regex.find_all_string_submatch_n(github_sub_renamed_pattern, v[1], 1)
	a[0][1] == b[0][1]
	a[0][3] == b[0][3]
	a[0][2] != b[0][2]
}

github_sub_literal(v) if {
	values := github_sub_values(v)
	every x in values {
		github_single_literal(x)
	}
}

github_subs_consistent(eq) if {
	values := github_sub_values(eq[sprintf("%s:sub", [github_issuer])])
	every x in values {
		github_sub_consistent(object.union(eq, {sprintf("%s:sub", [github_issuer]): x}))
	}
}

# plan の role が引き受けてよいのは、メンバーの立ち上げの読み取りの role だけである（deployment-identity/ADR-0201 決定22）。
# env の入力にも掛ける package が読むので、deny を持たない共有の package に置く。
bootstrap_read_role_arn := `^arn:aws:iam::([0-9]{12}):role/bootstrap/[a-z0-9]+-bootstrap-read$`

# plan の role の Allow の Action のうち、サンプル（security の Security Hub CSPM の標準の購読。security-tooling/ADR-0404 の
# 「このリポジトリの運用（公式推奨からの逸脱）」）だけが足すもの。宣言（JSON）は印を持てないので、取り除くと空になるここに置く。
# 使う側は、address と root ごとの小文字の集合（sample_plan_read_actions_for）と、小文字の和集合（sample_plan_read_action_set）を
# 走査せずに和で足す。空の object や配列を走査すると型の検査が落ちるので、取り除いた後の形も空の集合にする。
# sample:replace-begin
sample_plan_read_actions := {"aws_iam_policy.security_tooling_read[0]": {"env-security-identity": ["securityhub:GetEnabledStandards"]}}

sample_plan_read_actions_for(address, root) := {lower(x) | some x in object.get(object.get(sample_plan_read_actions, address, {}), root, [])}

sample_plan_read_action_set := {lower(x) | some _, by_root in sample_plan_read_actions; some _, xs in by_root; some x in xs}

# sample:replace-with
# = sample_plan_read_actions_for(_, _) := set()
# =
# = sample_plan_read_action_set := set()
# sample:replace-end
