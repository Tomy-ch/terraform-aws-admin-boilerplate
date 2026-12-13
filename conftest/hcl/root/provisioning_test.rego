package root

svc_decl := {
	"management_env": "mgmt",
	"usecases": {"sb": "bootstrap", "di": "bootstrap", "c": "control"},
	"workload_bound": {"w": "mem"},
	"shared_locals": {"dirs": ["env/mem", "env/mem/identity"], "names": {"config_source_envs": "env_list"}},
	"service_provisioning": {"envs": ["mem"], "backend": "sb", "identity": "di"},
}

svc_tree := fx("svc_tree")

svc_denies(doc) := denies_with(doc, listed_of(doc), counts_of(doc), svc_decl)

svc_denies_decl(d) := denies_with(svc_tree, listed_of(svc_tree), counts_of(svc_tree), d)

with_provisioning(p) := object.union(object.remove(svc_decl, ["service_provisioning"]), {"service_provisioning": p})

# --- RT001（service_provisioning） ---

test_RT001_allow_service_provisioning if {
	count(with_id(svc_denies(svc_tree), "RT001")) == 0
}

test_RT001_deny_service_provisioning_shapes if {
	every c in [
		[with_provisioning([]), "service_provisioning がオブジェクトではありません"],
		[with_provisioning({"envs": ["mem"], "backend": "sb"}), "鍵が envs・backend・identity ではありません"],
		[with_provisioning({"envs": ["mem"], "backend": "sb", "identity": "di", "x": 1}), "鍵が envs・backend・identity ではありません"],
		[with_provisioning({"envs": [], "backend": "sb", "identity": "di"}), "service_provisioning.envs が"],
		[with_provisioning({"envs": ["mem", "mem"], "backend": "sb", "identity": "di"}), "service_provisioning.envs が"],
		[with_provisioning({"envs": ["Mem"], "backend": "sb", "identity": "di"}), "service_provisioning.envs が"],
		[with_provisioning({"envs": "mem", "backend": "sb", "identity": "di"}), "service_provisioning.envs が"],
		[with_provisioning({"envs": ["mem"], "backend": "c", "identity": "di"}), "service_provisioning.backend が usecases の bootstrap の usecase ではありません"],
		[with_provisioning({"envs": ["mem"], "backend": "sb", "identity": "nope"}), "service_provisioning.identity が usecases の bootstrap の usecase ではありません"],
		[with_provisioning({"envs": ["mem"], "backend": "sb", "identity": "sb"}), "backend と identity が同じ usecase です"],
	] {
		some m in with_id(svc_denies_decl(c[0]), "RT001")
		contains(m, c[1])
	}
}

# --- RT004（service_provisioning.envs） ---

test_RT004_allow_provisioning_env_has_identity_root if {
	count(with_id(svc_denies(svc_tree), "RT004")) == 0
}

test_RT004_deny_provisioning_env_without_identity_root if {
	msgs := with_id(svc_denies_decl(with_provisioning({"envs": ["mem", "nope"], "backend": "sb", "identity": "di"})), "RT004")
	msgs == {"RT004 [宣言が実体を指さない] service_provisioning.envs の nope の identity root（env/nope/identity）に .tf がありません"}
}

# --- RT401 ---

test_RT401_allow_literal_per_env if {
	count(with_id(svc_denies(svc_tree), "RT401")) == 0
}

# 宣言の無い木（fixture_decl）では、払い出しの検査は何も見ない。
test_RT401_allow_without_declaration if {
	count(with_id(denies(svc_tree), "RT401")) == 0
	count(with_id(denies(svc_tree), "RT402")) == 0
}

test_RT401_deny_provision_values if {
	msgs := with_id(svc_denies(fx("RT401_deny_provision_values")), "RT401")
	msgs == {
		"RT401 [払い出しの真偽値] env/mem/identity/main.tf の module.state_backend の provision_service が真偽値のリテラル true ではありません（宣言 service_provisioning.envs）",
		"RT401 [払い出しの真偽値] env/mem/identity/main.tf の module.deployment_identity の provision_service が真偽値のリテラル true ではありません（宣言 service_provisioning.envs）",
		"RT401 [払い出しの真偽値] env/mgmt/identity/main.tf の module.state_backend の provision_service が真偽値のリテラル false ではありません（宣言 service_provisioning.envs）",
		"RT401 [払い出しの真偽値] env/mgmt/identity/main.tf の module.deployment_identity の provision_service が真偽値のリテラル false ではありません（宣言 service_provisioning.envs）",
	}
}

# 宣言の env を入れ替えると、同じ木の4つの呼び出しがすべて落ちる。
test_RT401_deny_when_envs_swapped if {
	msgs := with_id(svc_denies_decl(with_provisioning({"envs": ["mgmt"], "backend": "sb", "identity": "di"})), "RT401")
	count(msgs) == 4
}

# --- RT402 ---

test_RT402_allow_names_from_backend if {
	count(with_id(svc_denies(svc_tree), "RT402")) == 0
}

test_RT402_deny_names_not_from_backend if {
	msgs := with_id(svc_denies(fx("RT402_deny_names_not_from_backend")), "RT402")
	msgs == {
		"RT402 [払い出しの名前の出所] env/mem/identity/main.tf の module.deployment_identity の service.bucket_names が、同じ root の sb の出力 service_bucket_names の参照ではありません",
		"RT402 [払い出しの名前の出所] env/mem/identity/main.tf の module.deployment_identity の service.key_alias_names が、同じ root の sb の出力 service_key_alias_names の参照ではありません",
	}
}

test_RT402_deny_two_backends if {
	msgs := with_id(svc_denies(fx("RT402_deny_two_backends")), "RT402")
	msgs == {"RT402 [払い出しの名前の出所] env/mem/identity が sb を 2 回呼びます（1回を期待）"}
}

test_RT402_deny_no_service if {
	msgs := with_id(svc_denies(fx("RT402_deny_no_service")), "RT402")
	count(msgs) == 2
}

# 払い出さない env の identity root は、service を持たなくても RT402 にならない。
test_RT402_allow_non_provisioning_root_without_service if {
	every m in with_id(svc_denies(svc_tree), "RT402") {
		not contains(m, "env/mgmt/")
	}
}
