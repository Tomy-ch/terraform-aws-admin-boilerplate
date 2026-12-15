package plan.workload_role_boundary_test

import data.plan.fixture
import data.plan.workload_role_boundary as p

boundary := "arn:aws:iam::123456789012:policy/tabp-sandbox-ci-boundary-ops-notification"

role(address, name, b) := {"address": address, "type": "aws_iam_role", "change": {"actions": ["create"], "after": {"name": name, "arn": sprintf("arn:aws:iam::123456789012:role/%s", [name]), "permissions_boundary": b}, "after_unknown": {}}}

heartbeat := "module.ops_notification.module.heartbeat.aws_iam_role.this"

chat := "module.ops_notification.module.chat.aws_iam_role.this"

valid := [role(heartbeat, "tabp-sandbox-ops-heartbeat", boundary), role(chat, "tabp-sandbox-ops-chat", boundary)]

decl := {"modules": {"module.ops_notification.": {"usecase": "ops-notification", "iam_prefix": "ops-", "roots": ["p"]}}}

messages_for(rcs, d) := msgs if {
	msgs := p.deny with input as fixture.plan(rcs) with data.policy_plan as object.union(object.remove(data.policy_plan, ["workload_role_boundary"]), {"workload_role_boundary": d})
}

messages_without_declaration(rcs) := msgs if {
	msgs := p.deny with input as fixture.plan(rcs) with data.policy_plan as object.remove(data.policy_plan, ["workload_role_boundary"])
}

malformed := "[PLAN-WRB-00] data.policy_plan.workload_role_boundary が無いか"

test_pass_valid if {
	count(messages_for(valid, decl)) == 0
}

# 宣言の外の module の role と、宣言した module の role でない resource は見ない。
test_pass_other_resources_ignored if {
	other := role("module.network_foundation.module.vpc.aws_iam_role.flow_logs", "tabp-sandbox-vpc-flow-logs", null)
	policy := {"address": "module.ops_notification.module.chat.aws_iam_policy.read", "type": "aws_iam_policy", "change": {"actions": ["create"], "after": {"name": "tabp-sandbox-ops-chat-read"}, "after_unknown": {}}}
	count(messages_for(array.concat(valid, [other, policy]), decl)) == 0
}

# module の index key を除いた address で宣言と突き合わせる。
test_pass_indexed_module if {
	rcs := [role("module.ops_notification[\"a\"].module.heartbeat.aws_iam_role.this", "tabp-sandbox-ops-heartbeat", boundary)]
	count(messages_for(rcs, decl)) == 0
}

# role の ARN が plan で決まらないときは、アカウントの一致を見ない。
test_pass_unknown_role_arn if {
	rcs := [json.patch(valid[0], [{"op": "remove", "path": "/change/after/arn"}]), valid[1]]
	count(messages_for(rcs, decl)) == 0
}

test_violation_declaration_missing if {
	fixture.has(malformed, messages_without_declaration(valid))
}

test_violation_declaration_malformed if {
	every d in [
		{},
		{"modules": {}},
		{"modules": {"module.ops_notification.": "ops-notification"}},
		{"modules": {"module.ops_notification.": {"usecase": "", "iam_prefix": "ops-", "roots": ["p"]}}},
		{"modules": {"module.ops_notification.": {"usecase": "ops-notification", "iam_prefix": "ops", "roots": ["p"]}}},
		{"modules": {"module.ops_notification.": {"usecase": "ops-notification", "iam_prefix": "ci-", "roots": ["p"]}}},
		{"modules": {"module.ops_notification.": {"usecase": "ops-notification", "roots": ["p"]}}},
		{"modules": {"": {"usecase": "ops-notification", "iam_prefix": "ops-", "roots": ["p"]}}},
		{"modules": {"module.ops_notification": {"usecase": "ops-notification", "iam_prefix": "ops-", "roots": ["p"]}}},
		{"modules": {"module.ops": {"usecase": "ops-notification", "iam_prefix": "ops-", "roots": ["p"]}}},
		{"modules": {"ops_notification.": {"usecase": "ops-notification", "iam_prefix": "ops-", "roots": ["p"]}}},
		{"modules": {"module.ops_notification.": {"usecase": "a.*", "iam_prefix": "ops-", "roots": ["p"]}}},
		{"modules": {"module.ops_notification.": {"usecase": "ops notification", "iam_prefix": "ops-", "roots": ["p"]}}},
		{"modules": {"module.ops_notification.": {"usecase": "Ops", "iam_prefix": "ops-", "roots": ["p"]}}},
		{"modules": {"module.ops_notification.": {"usecase": "ops-notification\n", "iam_prefix": "ops-", "roots": ["p"]}}},
		{"modules": {"module.ops_notification.": {"usecase": "ops-notification", "iam_prefix": "ops-X", "roots": ["p"]}}},
		{"modules": {"module.ops_notification.": {"usecase": "ops-notification", "iam_prefix": "-", "roots": ["p"]}}},
		{"modules": {"module.ops_notification.": {"usecase": "ops-notification", "iam_prefix": "ops-", "roots": ["p"], "x": 1}}},
		{"modules": {"module.ops_notification.": {"usecase": "ops-notification", "iam_prefix": "ops-", "roots": ["p"]}}, "x": 1},
		{"modules": {"module.ops_notification.": {"usecase": "ops-notification", "iam_prefix": "ops-"}}},
		{"modules": {"module.ops_notification.": {"usecase": "ops-notification", "iam_prefix": "ops-", "roots": []}}},
		{"modules": {"module.ops_notification.": {"usecase": "ops-notification", "iam_prefix": "ops-", "roots": "p"}}},
		{"modules": {"module.ops_notification.": {"usecase": "ops-notification", "iam_prefix": "ops-", "roots": ["p", "p"]}}},
		{"modules": {"module.ops_notification.": {"usecase": "ops-notification", "iam_prefix": "ops-", "roots": [1]}}},
		{"modules": {"module.ops_notification.": {"usecase": "ops-notification", "iam_prefix": "ops-", "roots": [""]}}},
		{"modules": {"module.ops_notification.": {"usecase": "ops-notification", "iam_prefix": "ops-", "roots": ["p.json"]}}},
		{"modules": {"module.ops_notification.": {"usecase": "ops-notification", "iam_prefix": "ops-", "roots": ["Dev-workload"]}}},
		{"modules": {"module.ops_notification.": {"usecase": "ops-notification", "iam_prefix": "ops-", "roots": ["-p"]}}},
	] {
		msgs := messages_for(valid, d)
		fixture.has(malformed, msgs)
		count(msgs) == 1
	}
}

test_violation_no_role_in_declared_module if {
	fixture.has("[PLAN-WRB-00] p.json: 宣言した module module.ops_notification. の下に aws_iam_role がありません", messages_for([], decl))
}

test_violation_role_without_declared_boundary if {
	every b in [
		null,
		"",
		"arn:aws:iam::123456789012:policy/tabp-sandbox-workload-boundary",
		"arn:aws:iam::123456789012:policy/tabp-sandbox-ci-boundary-other",
		"arn:aws:iam::123456789012:policy/tabp-sandbox-ci-boundary-ops-notification-x",
		"x-arn:aws:iam::123456789012:policy/tabp-sandbox-ci-boundary-ops-notification",
		"arn:aws:iam::210987654321:policy/tabp-sandbox-ci-boundary-ops-notification",
		"arn:aws:iam::123456789012:policy/tabp-dev-ci-boundary-ops-notification",
		"arn:aws:iam::aws:policy/AdministratorAccess",
	] {
		rcs := [role(heartbeat, "tabp-sandbox-ops-heartbeat", b), valid[1]]
		fixture.has(sprintf("[PLAN-WRB-01] p.json: %s の permissions_boundary", [heartbeat]), messages_for(rcs, decl))
	}
}

# role の名前は <name_prefix>- に、宣言した usecase の IAM の接頭辞を続けて始まる。
test_violation_role_name_outside_usecase_prefix if {
	every name in ["tabp-sandbox-heartbeat", "tabp-sandbox-ci-heartbeat", "tabp-sandbox-OPS-heartbeat", "x-tabp-sandbox-ops-heartbeat"] {
		rcs := [role(heartbeat, name, boundary), valid[1]]
		fixture.has(sprintf("[PLAN-WRB-01] p.json: %s の permissions_boundary", [heartbeat]), messages_for(rcs, decl))
	}
}

# 入れ子の module の接頭辞も宣言できる。
test_pass_nested_module_prefix if {
	d := {"modules": {"module.workload.module.ops_notification.": {"usecase": "ops-notification", "iam_prefix": "ops-", "roots": ["p"]}}}
	rcs := [role("module.workload.module.ops_notification.module.heartbeat.aws_iam_role.this", "tabp-sandbox-ops-heartbeat", boundary)]
	count(messages_for(rcs, d)) == 0
}

# 入力のファイルごとの plan。名前が root の名前になる。
plan_files(files) := [{"path": sprintf("%s.json", [root]), "contents": {"plan_format_version": "1.2", "resource_changes": rcs}} | some root, rcs in files]

messages_files(files, d) := msgs if {
	msgs := p.deny with input as plan_files(files) with data.policy_plan as object.union(object.remove(data.policy_plan, ["workload_role_boundary"]), {"workload_role_boundary": d})
}

two_roots := {"modules": {"module.ops_notification.": {"usecase": "ops-notification", "iam_prefix": "ops-", "roots": ["a-workload", "b-workload"]}}}

# 宣言した root のファイルに role が在れば通り、宣言していない root のファイルには role を求めない。
test_pass_role_only_required_in_declared_roots if {
	count(messages_files({"a-workload": valid, "b-workload": valid, "c-workload": []}, two_roots)) == 0
}

# ある root のファイルの role の欠けを、ほかのファイルの role で埋めない。
test_violation_role_missing_in_one_declared_root if {
	msgs := messages_files({"a-workload": valid, "b-workload": []}, two_roots)
	fixture.has("[PLAN-WRB-00] b-workload.json: 宣言した module module.ops_notification. の下に aws_iam_role がありません", msgs)
	count(msgs) == 1
}

# 宣言していない root のファイルに在る、宣言した module の role も boundary を見る。
test_violation_role_in_undeclared_root_still_checked if {
	msgs := messages_files({"a-workload": valid, "b-workload": valid, "c-workload": [role(heartbeat, "tabp-sandbox-ops-heartbeat", null)]}, two_roots)
	fixture.has(sprintf("[PLAN-WRB-01] c-workload.json: %s の permissions_boundary", [heartbeat]), msgs)
	count(msgs) == 1
}

audit_config := "module.audit_evidence.module.config_landing[0].aws_iam_role.replication"

audit_guardduty := "module.audit_evidence.module.guardduty_landing[0].aws_iam_role.replication"

audit_boundary(k) := sprintf("arn:aws:iam::123456789012:policy/tabp-log-archive-ci-boundary-audit-evidence-%s", [k])

# audit-evidence の Config 用と GuardDuty 用の boundary を取り違えると落ちる。
test_violation_audit_evidence_boundaries_swapped if {
	rcs := [
		role(audit_config, "tabp-log-archive-audit-cfg-replication", audit_boundary("guardduty")),
		role(audit_guardduty, "tabp-log-archive-audit-gd-replication", audit_boundary("config")),
		real_role("log-archive-workload", "ops"),
	]
	msgs := p.deny with input as plan_files({"log-archive-workload": rcs})
	fixture.has(sprintf("[PLAN-WRB-01] log-archive-workload.json: %s の permissions_boundary", [audit_config]), msgs)
	fixture.has(sprintf("[PLAN-WRB-01] log-archive-workload.json: %s の permissions_boundary", [audit_guardduty]), msgs)
	count(msgs) == 2
}

# 宣言（decl.json）を差し替えずに読む。root ごとに、その root が呼ぶ role を作る usecase の module の role だけを置く。
real_roles := {
	"admin-workload": ["ops"],
	"security-workload": ["ops", "sec"],
	"log-archive-workload": ["ops", "cfg", "gd"],
	"dev-workload": ["ops"],
	"stg-workload": ["ops"],
	"prd-workload": ["ops"],
	"sandbox-workload": ["ops"],
	"ops-notification": ["ops"],
	"security-tooling": ["sec"],
	"audit-evidence": ["cfg", "gd"],
}

# root ごとに、呼べば必ず role を作る module。log-archive の GuardDuty の組は、writers.guardduty を鍵を作る apply の後で渡すので
# （audit-evidence/ADR-0102 の影響）、role の無い plan が在り、存在を求めない（在れば PLAN-WRB-01 が boundary を見る）。
real_required := object.union(real_roles, {"log-archive-workload": ["ops", "cfg"]})

# 宣言の roots は、ここに挙げた root の名前だけを使う。綴りを誤った root は、その root の入力に存在を求めないまま通る。
test_real_declaration_roots_known if {
	every _, d in data.policy_plan.workload_role_boundary.modules {
		every r in d.roots {
			r in object.keys(real_roles)
		}
	}
}

# GuardDuty の組を渡す前の log-archive の plan は通る。
test_pass_real_declaration_log_archive_before_guardduty if {
	count(real_messages("log-archive-workload", ["ops", "cfg"])) == 0
}

real_env(root) := trim_suffix(root, "-workload") if endswith(root, "-workload")

real_env(root) := "sandbox" if not endswith(root, "-workload")

real_role(root, "ops") := role("module.ops_notification.module.heartbeat.aws_iam_role.this", sprintf("tabp-%s-ops-heartbeat", [real_env(root)]), sprintf("arn:aws:iam::123456789012:policy/tabp-%s-ci-boundary-ops-notification", [real_env(root)]))

real_role(root, "sec") := role("module.security_tooling.module.cloudtrail_logs.aws_iam_role.this", sprintf("tabp-%s-sec-trail", [real_env(root)]), sprintf("arn:aws:iam::123456789012:policy/tabp-%s-ci-boundary-security-tooling", [real_env(root)]))

real_role(root, "cfg") := role(audit_config, sprintf("tabp-%s-audit-cfg-replication", [real_env(root)]), sprintf("arn:aws:iam::123456789012:policy/tabp-%s-ci-boundary-audit-evidence-config", [real_env(root)]))

real_role(root, "gd") := role(audit_guardduty, sprintf("tabp-%s-audit-gd-replication", [real_env(root)]), sprintf("arn:aws:iam::123456789012:policy/tabp-%s-ci-boundary-audit-evidence-guardduty", [real_env(root)]))

real_messages(root, kinds) := msgs if {
	msgs := p.deny with input as plan_files({root: [real_role(root, k) | some k in kinds]})
}

# どの root も、呼ぶ module の role だけで通る（呼ばない module を宣言に置いても落ちない）。
test_pass_real_declaration_per_root if {
	every root, kinds in real_roles {
		count(real_messages(root, kinds)) == 0
	}
}

# どの root も、呼ぶ module の role が1つ欠ければ落ちる（address が変わったときを含む）。
test_violation_real_declaration_role_missing_per_root if {
	every root, kinds in real_required {
		every k in kinds {
			rest := [x | some x in kinds; x != k]
			msgs := real_messages(root, rest)
			count({m | some m in msgs; startswith(m, sprintf("[PLAN-WRB-00] %s.json:", [root]))}) == 1
		}
	}
}

# 実の宣言の ops-notification の module は、heartbeat のほかの role（chat）も boundary を見る。
test_violation_real_declaration_other_role_in_module if {
	chat_role := role("module.ops_notification.module.chat.aws_iam_role.this", "tabp-sandbox-ops-chat", null)
	msgs := p.deny with input as plan_files({"ops-notification": [real_role("ops-notification", "ops"), chat_role]})
	fixture.has("[PLAN-WRB-01] ops-notification.json: module.ops_notification.module.chat.aws_iam_role.this の permissions_boundary", msgs)
	count(msgs) == 1
}

# 欠けた module を、存在の診断が名指す。
test_violation_real_declaration_names_missing_module if {
	msgs := real_messages("security-workload", ["ops"])
	fixture.has("[PLAN-WRB-00] security-workload.json: 宣言した module module.security_tooling. の下に aws_iam_role がありません", msgs)
	count(msgs) == 1
}
