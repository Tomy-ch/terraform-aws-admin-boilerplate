package plan.env_state_backend_bucket_test

import data.plan.env_state_backend_bucket as p
import data.plan.state_backend_bucket_test as base

file(root, rcs) := {"path": sprintf("tmp/policy/env/inputs/%s.json", [root]), "contents": {"plan_format_version": "1.2", "resource_changes": rcs}}

decl_roots := {"env-dev-identity": {"dir": "env/dev/identity", "namespaces": ["plan.env_state_backend_bucket"]}, "env-dev": {"dir": "env/dev", "namespaces": ["plan.env_state_backend_bucket"]}}

messages(files) := found if {
	found := p.deny with input as files
		with data.policy_plan as with_roots(decl_roots)
}

said(files, id) if {
	some m in messages(files)
	startswith(m, id)
}

test_pass_identity_root if {
	count(messages([file("env-dev-identity", base.good), file("env-dev", [])])) == 0
}

test_violation_root_without_bucket if {
	said([file("env-dev-identity", []), file("env-dev", base.good)], "[PLAN-ESBB-00]")
	said([file("env-dev", base.good)], "[PLAN-ESBB-00]")
	said([file("env-dev-identity", base.good), file("env-dev-identity", base.good)], "[PLAN-ESBB-00]")
	some m in p.deny with input as [file("env-dev-identity", base.good)]
		with data.policy_plan as with_roots({})
	startswith(m, "[PLAN-ESBB-00]")
}

test_violation_state_bucket if {
	said([file("env-dev-identity", base.replace(base.good, base.bucket(object.union(base.bucket_after, {"object_lock_enabled": true}), {})))], "[PLAN-ESBB-01] [PLAN-SBB-01]")
}

# object.union は object を入れ子で合わせるので、宣言の root を外してから置き換える。
with_roots(roots) := object.union(object.remove(data.policy_plan, ["env_mock_roots"]), {"env_mock_roots": roots})

test_pass_identity_dir_with_trailing_slash if {
	roots := {"env-dev-identity": {"dir": "env/dev/identity/", "namespaces": ["plan.env_state_backend_bucket"]}, "env-dev": {"dir": "env/dev/", "namespaces": ["plan.env_state_backend_bucket"]}}
	selected := p.roots with data.policy_plan as with_roots(roots)
	selected == {"env-dev-identity"}
}
