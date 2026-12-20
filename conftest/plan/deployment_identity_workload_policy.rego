# deployment-identity の apply の role の workload の policy と、apply の role が作る role の permissions boundary の形
# （deployment-identity/ADR-0201 決定5・13-17）。IAM の書き込みは小文字の usecase の接頭辞に限り、ある usecase の接頭辞の
# role の書き込みはその usecase の boundary を条件に持ち、PassRole はその usecase の渡し先に限り、boundary の Deny は
# apply の role の Deny と同じ文であることを見る。env を限った policy と boundary（lib.env_excluded）は、評価している
# instance の env でなければ求めず、その usecase の接頭辞への書き込みも許さない。
package plan.deployment_identity_workload_policy

import data.plan.deployment_identity_service_registry as srg
import data.plan.lib

di := object.get(data.policy_plan, "deployment_identity", {})

wl := object.get(di, "workload", null)

apply_policy := object.get(object.get(di, "apply_role", {}), "policy", "")

nonempty_string(x) if {
	is_string(x)
	x != ""
}

nonempty_strings(xs) if {
	is_array(xs)
	every x in xs {
		nonempty_string(x)
	}
}

# 接頭辞は小文字で "-" で終わり、CI の構成物（<name_prefix>-ci-）と重ならないよう ci- で始まらない。
well_formed_prefix(x) if {
	is_string(x)
	regex.match(`^[a-z0-9][a-z0-9-]*-$`, x)
	not startswith(x, "ci-")
}

# apply の role に付ける policy の key と、名前の <name_prefix> の後ろ。<name_prefix> は policy の名前から導く。
policy_suffixes := {
	"policy": "-ci-apply-workload",
	"read_policy": "-ci-apply-workload-read",
	"read_policy_2": "-ci-apply-workload-read-2",
	"policy_2": "-ci-apply-workload-2",
	"policy_3": "-ci-apply-workload-3",
	"security_tooling": "-ci-apply-security-tooling",
	"security_tooling_read": "-ci-apply-security-tooling-read",
	"audit_evidence": "-ci-apply-audit-evidence",
	"audit_evidence_read": "-ci-apply-audit-evidence-read",
	"audit_evidence_2": "-ci-apply-audit-evidence-2",
	"audit_evidence_read_2": "-ci-apply-audit-evidence-read-2",
	"image_registry": "-ci-apply-image-registry",
	"image_registry_read": "-ci-apply-image-registry-read",
}

# usecase ごとの組: IAM の名前の接頭辞と、その role を渡してよいサービス。boundary は boundaries の同じ key が持つ。1つの usecase が
# 2つ以上の boundary を持つとき（audit-evidence の Config 用と GuardDuty 用。deployment-identity/ADR-0201 決定15）は、追加の boundary の
# key から usecase の名前への対応を boundary_usecases（省ける）が持つ。shared_deny（省ける。書くなら false だけ）は、その boundary が
# apply の role と共有の Deny を持たないこと（audit-evidence の2つ。決定15）を宣言し、PLAN-AWP-05 はその boundary に Deny が無いことを見る。

# 値は、その boundary を付ける role の組（usecase と、usecase の接頭辞の後ろの role の名前）。組の role の書き込みは、その組の boundary
# と、宣言に在れば usecase の名前の boundary にだけ許す（PLAN-AWP-02）。
default boundary_usecases := {}

boundary_usecases := wl.boundary_usecases if "boundary_usecases" in object.keys(wl)

well_formed_boundary_pair(k, u) if {
	k in object.keys(wl.boundaries)
	not k in object.keys(wl.usecases)
	is_object(u)
	object.keys(u) in {{"usecase", "roles"}, {"usecase", "roles", "shared_deny"}}
	well_formed_shared_deny(k, u)
	u.usecase in object.keys(wl.usecases)
	nonempty_strings(u.roles)
	count(u.roles) > 0
	count({r | some r in u.roles}) == count(u.roles)
	every r in u.roles {
		regex.match(`^[a-z0-9][a-z0-9-]*$`, r)
	}
}

# usecase は、名前の key か、組の key のどちらかで boundary を持つ。
usecase_has_boundary(k) if k in object.keys(wl.boundaries)

usecase_has_boundary(k) if {
	some _, u in boundary_usecases
	u.usecase == k
}

boundary_usecase(b) := boundary_usecases[b].usecase if b in object.keys(boundary_usecases)

boundary_usecase(b) := u if {
	not b in object.keys(boundary_usecases)
	some u, _ in pattern_boundary_names(b)
}

boundary_usecase(b) := b if {
	not b in object.keys(boundary_usecases)
	count(pattern_boundary_names(b)) == 0
}

# shared_deny は、決定15 が共有の Deny を持たないと定めた audit-evidence の2つの boundary にだけ書ける。key と address と usecase を
# 結び付け、宣言の書き換えでほかの boundary の Deny を外せないようにする。
shared_deny_keys := {"audit-evidence-config", "audit-evidence-guardduty"}

well_formed_shared_deny(_, u) if not "shared_deny" in object.keys(u)

well_formed_shared_deny(k, u) if {
	u.shared_deny == false
	k in shared_deny_keys
	u.usecase == "audit-evidence"
	endswith(wl.boundaries[k], sprintf("aws_iam_policy.boundary[\"%s\"]", [k]))
}

# 論理名ごとの boundary（deployment-identity/ADR-0201 決定14・15）。boundary_patterns（省ける）は usecase を key にし、key_prefix で
# 始まる boundary の instance を plan から見つける。key の残りが論理名で、その boundary は usecase の接頭辞の後ろが
# role_prefix と論理名の role の組になる。組の role の書き込みは、その論理名の boundary にだけ許す（PLAN-AWP-02）。宣言は見つけるだけで、
# 可否は論理名の一致で決める。
default boundary_patterns := {}

boundary_patterns := wl.boundary_patterns if "boundary_patterns" in object.keys(wl)

well_formed_boundary_pattern(u, p) if {
	u in object.keys(wl.usecases)
	u in object.keys(wl.boundaries)
	is_object(p)
	object.keys(p) == {"key_prefix", "role_prefix"}
	regex.match(`^[a-z0-9][a-z0-9-]*-$`, p.key_prefix)
	regex.match(`^[a-z0-9][a-z0-9-]*-$`, p.role_prefix)
	not p.key_prefix in object.keys(wl.boundaries)
}

# boundary の key b を pattern で読んだときの、usecase から論理名への対応（当たらなければ空）。
pattern_boundary_names(b) := {u: name |
	some u, p in boundary_patterns
	is_object(p)
	is_string(object.get(p, "key_prefix", null))
	startswith(b, p.key_prefix)
	name := substring(b, count(p.key_prefix), -1)
	regex.match(`^[a-z0-9]+(-[a-z0-9]+)*$`, name)
}

index_key(address) := parts[0][1] if {
	parts := regex.find_all_string_submatch_n(`\["([^"]+)"\]$`, address, 1)
	count(parts) == 1
}

# push の role の書き込みの、論理名ごとの対の文の頁（image_registry_roles。省ける）。宣言した address のうち入力に在るものを、apply の
# role の policy として見る（deployment-identity/ADR-0201 決定14・17）。名前は <name_prefix>-ci-apply-image-registry-<index key>。
default roles_pages := []

roles_pages := wl.image_registry_roles if "image_registry_roles" in object.keys(wl)

well_formed_roles_pages if {
	is_array(roles_pages)
	count(roles_pages) == count({a | some a in roles_pages})
	every a in roles_pages {
		is_string(a)
		regex.match(`\.aws_iam_policy\.[a-z0-9_]+\["roles(-[0-9]+)?"\]$`, a)
		lib.strip_index(a) == lib.strip_index(roles_pages[0])
	}
}

# どのサービスにも role を渡さない usecase は passed_to_services を空にする。その接頭辞の role の PassRole は、渡し先が
# その usecase の一覧に無いので PLAN-AWP-03 が落とす。passed_roles（省ける）は、渡し先のサービスごとに、渡してよい role を
# 接頭辞の後ろの名前で名指す。名指したサービスへは、その role だけを、wildcard の無い ARN で渡せる。
well_formed_usecase(u) if {
	is_object(u)
	object.keys(u) - {"passed_roles"} == {"prefix", "passed_to_services"}
	well_formed_prefix(u.prefix)
	nonempty_strings(u.passed_to_services)
	well_formed_passed_roles(u)
}

well_formed_passed_roles(u) if not "passed_roles" in object.keys(u)

well_formed_passed_roles(u) if {
	is_object(u.passed_roles)
	count(u.passed_roles) > 0
	every svc, names in u.passed_roles {
		svc in u.passed_to_services
		is_array(names)
		count(names) > 0
		every n in names {
			is_string(n)
			regex.match(`^[a-z0-9][a-z0-9-]*$`, n)
		}
	}
}

# 接頭辞が重なると、名前から usecase を1つに決められない。
overlapping_prefixes if {
	some k1, u1 in wl.usecases
	some k2, u2 in wl.usecases
	k1 != k2
	startswith(u1.prefix, u2.prefix)
}

well_formed if {
	is_object(wl)
	object.keys(wl) - {"boundary_usecases", "boundary_patterns", "image_registry_roles"} == object.keys(policy_suffixes) | {"boundaries", "usecases", "service_linked_roles", "account_iam_writes", "apply_only_denies", "env_only_apply_denies", "regional_denies", "ungranted_actions"}
	every k, _ in policy_suffixes {
		nonempty_string(wl[k])
	}
	count({wl[k] | some k, _ in policy_suffixes}) == count(policy_suffixes)
	is_object(wl.boundaries)
	count(wl.boundaries) > 0
	every _, a in wl.boundaries {
		nonempty_string(a)
	}
	is_object(wl.usecases)
	is_object(boundary_usecases)
	count((object.keys(wl.boundaries) - object.keys(boundary_usecases)) - object.keys(wl.usecases)) == 0
	every k, u in boundary_usecases {
		well_formed_boundary_pair(k, u)
	}
	is_object(boundary_patterns)
	every u, p in boundary_patterns {
		well_formed_boundary_pattern(u, p)
	}
	well_formed_roles_pages
	every k, _ in wl.usecases {
		usecase_has_boundary(k)
	}
	every _, u in wl.usecases {
		well_formed_usecase(u)
	}
	not overlapping_prefixes
	nonempty_strings(wl.service_linked_roles)
	count(wl.service_linked_roles) > 0
	nonempty_strings(wl.apply_only_denies)
	is_object(wl.env_only_apply_denies)
	every env, sids in wl.env_only_apply_denies {
		nonempty_string(env)
		nonempty_strings(sids)
		count(sids) > 0
		every sid in sids {
			not sid in wl.apply_only_denies
		}
	}
	nonempty_strings(wl.regional_denies)
	every sid in wl.regional_denies {
		sid in ({x | some x in wl.apply_only_denies} | {x | some _, sids in wl.env_only_apply_denies; some x in sids})
	}
	is_array(wl.account_iam_writes)
	every x in wl.account_iam_writes {
		is_string(x)
		regex.match(`^iam:(Create|Delete|Update)AccountPasswordPolicy$`, x)
	}
	well_formed_ungranted
	nonempty_string(apply_policy)
}

# 不付与の Action は、サービスと名前を wildcard なしで書く（deployment-identity/ADR-0201 決定18）。
well_formed_ungranted if {
	is_array(wl.ungranted_actions)
	count(wl.ungranted_actions) > 0
	count(wl.ungranted_actions) == count({lower(x) | some x in wl.ungranted_actions; is_string(x)})
	every x in wl.ungranted_actions {
		is_string(x)
		regex.match(`^[a-z0-9-]+:[A-Za-z0-9]+$`, x)
	}
}

after(address) := c.rc.change.after if {
	some c in lib.changes
	c.rc.address == address
}

doc(address) := r if {
	some r in lib.readable
	r.document.address == address
}

# 評価している instance に在るべき policy と boundary（env を限ったもののうち、ほかの env の分を除く）。
expected_policies[k] := wl[k] if {
	well_formed
	some k, _ in policy_suffixes
	not wl[k] in lib.env_excluded
}

declared_boundaries[k] := a if {
	well_formed
	some k, a in wl.boundaries
	not a in lib.env_excluded
}

# 入力に在る、pattern の key の boundary の instance（usecase の名前の boundary がこの instance に在る usecase だけ）。
pattern_boundaries[k] := c.rc.address if {
	well_formed
	some u, _ in boundary_patterns
	declared_boundaries[u]
	some c in lib.changes
	c.rc.type == "aws_iam_policy"
	lib.strip_index(c.rc.address) == lib.strip_index(wl.boundaries[u])
	k := index_key(c.rc.address)
	pattern_boundary_names(k)[u]
}

expected_boundaries := object.union(declared_boundaries, pattern_boundaries)

present_roles_pages := [a | some a in roles_pages; doc(a)] if well_formed

else := []

name_prefix := trim_suffix(after(wl.policy).name, policy_suffixes.policy) if {
	well_formed
	endswith(after(wl.policy).name, policy_suffixes.policy)
}

account := parts[0][1] if {
	well_formed
	parts := regex.find_all_string_submatch_n(`^arn:aws[a-z-]*:iam::([0-9]{12}):policy/`, object.get(after(wl.policy), "arn", ""), 1)
	count(parts) == 1
}

partition := parts[0][1] if {
	well_formed
	parts := regex.find_all_string_submatch_n(`^arn:(aws[a-z-]*):iam::[0-9]{12}:policy/`, object.get(after(wl.policy), "arn", ""), 1)
	count(parts) == 1
}

# boundary が在るべき usecase だけが、IAM の書き込みの接頭辞を持つ。
usecases[k] := {"prefix": sprintf("%s-%s", [name_prefix, u.prefix]), "boundaries": usecase_boundary_arns(k), "passed_to_services": u.passed_to_services, "passed_roles": object.get(u, "passed_roles", {})} if {
	some k, u in wl.usecases
	count(usecase_boundary_arns(k)) > 0
}

# usecase k の、この instance に在る boundary の ARN（usecase の名前の key と、boundary_usecases で k に対応する key）。
usecase_boundary_arns(k) := {after(a).arn | some b, a in expected_boundaries; boundary_usecase(b) == k}

# この instance に在る組: 組の role の完全な ARN と、許す boundary の ARN（組の boundary と、在れば usecase の名前の boundary）。
boundary_pairs[b] := {
	"usecase": u.usecase,
	"roles": {sprintf("arn:%s:iam::%s:role/%s%s", [partition, account, usecases[u.usecase].prefix, r]) | some r in u.roles},
	"allowed": ({after(expected_boundaries[b]).arn} | {after(expected_boundaries[u.usecase]).arn | expected_boundaries[u.usecase]}),
} if {
	some b, u in boundary_usecases
	expected_boundaries[b]
	usecases[u.usecase]
}

boundary_pairs[b] := {
	"usecase": u,
	"roles": {sprintf("arn:%s:iam::%s:role/%s%s%s", [partition, account, usecases[u].prefix, boundary_patterns[u].role_prefix, name])},
	"allowed": {after(a).arn},
} if {
	some b, a in pattern_boundaries
	some u, name in pattern_boundary_names(b)
	usecases[u]
}

# pattern を宣言した usecase は、論理名ごとの boundary が入力に1つも無くても組を持つ usecase として扱う。論理名が空なら、その接頭辞の
# role の書き込みは要らず、boundary が欠けた入力で接頭辞の書き込みが通らないようにする。
paired_usecases := {p.usecase | some _, p in boundary_pairs} | {u |
	some u, _ in boundary_patterns
	declared_boundaries[u]
	usecases[u]
}

usecase_prefixes := {u.prefix | some _, u in usecases}

boundary_arns := {b | some _, u in usecases; some b in u.boundaries}

passed_to_services := {s | some _, u in usecases; some s in u.passed_to_services}

boundary_instances := {c.rc.address |
	some c in lib.changes
	c.rc.type == "aws_iam_policy"
	some _, a in wl.boundaries
	lib.strip_index(c.rc.address) == lib.strip_index(a)
}

# --- PLAN-AWP-00 ---

deny contains msg if {
	not well_formed
	msg := "[PLAN-AWP-00] data.policy_plan.deployment_identity.workload が無いか、互いに異なる policy・read_policy・read_policy_2・policy_2・policy_3・security_tooling・security_tooling_read・audit_evidence・audit_evidence_read・audit_evidence_2・audit_evidence_read_2・image_registry・image_registry_read・boundaries（usecase を key にした address の空でない object）・boundary_usecases（省ける。組の boundary の key から、usecase と、英小文字か数字で始まる英小文字・数字・ハイフンの重複の無い role の名前の空でない配列 roles への object）・usecases（usecase を key にし、usecase の名前の boundary か boundary_usecases の組の boundary のどちらかを持つ、prefix（小文字で - で終わり、ci- で始まらず、互いに重ならない接頭辞）と passed_to_services（空でない文字列の配列。role を渡さない usecase は空）と、省ける passed_roles（passed_to_services のサービスを key にした、接頭辞の後ろの role の名前の空でない配列の、空でない object）だけを持つ object）・service_linked_roles（空でない）・account_iam_writes（アカウントの password policy の作成・更新・削除の iam: の Action の配列）・apply_only_denies（空でない文字列の配列）・env_only_apply_denies（env を key にした、apply_only_denies と重ならない空でない文字列の空でない配列の object）・regional_denies（apply_only_denies か env_only_apply_denies に在る Sid の配列）だけを持つ形を満たしていないか、deployment_identity.apply_role.policy がありません"
}

deny contains msg if {
	well_formed
	some address in array.concat(array.concat([a | some _, a in expected_policies], [apply_policy]), [a | some _, a in expected_boundaries])
	not doc(address)
	msg := sprintf("[PLAN-AWP-00] %s が入力にありません。address が変わったなら data.policy_plan.deployment_identity を直してください", [address])
}

deny contains msg if {
	well_formed
	doc(wl.policy)
	not name_prefix
	msg := sprintf("[PLAN-AWP-00] %s の名前 %v が <name_prefix>%s の形ではありません", [wl.policy, object.get(after(wl.policy), "name", null), policy_suffixes.policy])
}

deny contains msg if {
	some k, address in expected_policies
	k != "policy"
	doc(address)
	name_prefix
	want := concat("", [name_prefix, policy_suffixes[k]])
	object.get(after(address), "name", null) != want
	msg := sprintf("[PLAN-AWP-00] %s の名前 %v が %s ではありません", [address, object.get(after(address), "name", null), want])
}

deny contains msg if {
	some k, address in pattern_boundaries
	name_prefix
	want := sprintf("%s-ci-boundary-%s", [name_prefix, k])
	object.get(after(address), "name", null) != want
	msg := sprintf("[PLAN-AWP-00] %s の名前 %v が %s ではありません", [address, object.get(after(address), "name", null), want])
}

deny contains msg if {
	some address in present_roles_pages
	name_prefix
	want := sprintf("%s-ci-apply-image-registry-%s", [name_prefix, index_key(address)])
	object.get(after(address), "name", null) != want
	msg := sprintf("[PLAN-AWP-00] %s の名前 %v が %s ではありません", [address, object.get(after(address), "name", null), want])
}

deny contains msg if {
	some address in present_roles_pages
	not is_string(object.get(after(address), "arn", null))
	msg := sprintf("[PLAN-AWP-00] %s の ARN が plan で決まっていません。tests/policy-input.tftest.hcl の override_resource で与えてください", [address])
}

# 宣言に無い index key の頁は、apply の role の policy として見られないまま付く。
deny contains msg if {
	well_formed
	count(roles_pages) > 0
	some c in lib.changes
	c.rc.type == "aws_iam_policy"
	lib.strip_index(c.rc.address) == lib.strip_index(roles_pages[0])
	not c.rc.address in roles_pages
	msg := sprintf("[PLAN-AWP-00] %s: %s は、deployment_identity.workload.image_registry_roles の宣言に無い頁です", [c.path, c.rc.address])
}

deny contains msg if {
	some k, address in expected_policies
	k != "policy"
	doc(address)
	not is_string(object.get(after(address), "arn", null))
	msg := sprintf("[PLAN-AWP-00] %s の ARN が plan で決まっていません。tests/policy-input.tftest.hcl の override_resource で与えてください", [address])
}

deny contains msg if {
	well_formed
	doc(wl.policy)
	not account
	msg := sprintf("[PLAN-AWP-00] %s の ARN が plan で決まっていないか、IAM の policy の ARN ではありません。tests/policy-input.tftest.hcl の override_resource で与えてください", [wl.policy])
}

deny contains msg if {
	some _, a in expected_boundaries
	doc(a)
	not is_string(object.get(after(a), "arn", null))
	msg := sprintf("[PLAN-AWP-00] %s の ARN が plan で決まっていません。tests/policy-input.tftest.hcl の override_resource で与えてください", [a])
}

deny contains msg if {
	well_formed
	count(boundary_instances) != count(expected_boundaries)
	msg := sprintf("[PLAN-AWP-00] plan の boundary の instance %v の数が、宣言した boundaries のうちこの instance に在るべき数 %d と一致しません", [sort(boundary_instances), count(expected_boundaries)])
}

# --- 文 ---

workload_allows contains {"path": r.document.path, "address": address, "s": s} if {
	well_formed
	some k, _ in policy_suffixes
	address := wl[k]
	r := doc(address)
	some s in lib.statements(r.body)
	s.Effect == "Allow"
}

workload_allows contains {"path": r.document.path, "address": address, "s": s} if {
	some address in present_roles_pages
	r := doc(address)
	some s in lib.statements(r.body)
	s.Effect == "Allow"
}

actions(s) := lib.lower_all(object.get(s, "Action", []))

resources(s) := lib.as_array(object.get(s, "Resource", []))

iam_write(a) if {
	startswith(a, "iam:")
	not regex.match(`^iam:(get|list|generate|simulate)[a-z0-9]*$`, a)
}

iam_write(a) if {
	service := split(a, ":")[0]
	regex.match(`[*?]`, service)
	glob.match(service, null, "iam")
}

matches(a, name) if glob.match(a, null, name)

# iam:PermissionsBoundary を受ける role の書き込み（Service Authorization Reference。deployment-identity/ADR-0201 決定14）。
role_writes := {
	"iam:attachrolepolicy", "iam:createrole", "iam:deleterole", "iam:deleterolepolicy", "iam:detachrolepolicy",
	"iam:putrolepermissionsboundary", "iam:putrolepolicy", "iam:updateassumerolepolicy", "iam:updaterole",
	"iam:updateroledescription",
}

# 同じアカウントの、ある usecase の接頭辞で始まる role か policy の ARN の、その usecase の key。
usecase_of(r) := k if {
	is_string(r)
	r == lower(r)
	parts := regex.find_all_string_submatch_n(`^arn:aws[a-z-]*:iam::([0-9]{12}):(role|policy)/(.+)$`, r, 1)
	count(parts) == 1
	parts[0][1] == account
	name := parts[0][3]
	some k, u in usecases
	startswith(name, u.prefix)
	rest := substring(name, count(u.prefix), -1)
	rest != ""
	not contains(rest, "/")
}

usecase_iam_arn(r) if usecase_of(r)

# service-linked role の名前は AWS が決めるので、宣言したサービスの SLR を、そのサービスの名前の条件つきで作ることと、
# そのサービスだけへ渡すことを許す。
slr_condition_keys := {"iam:createservicelinkedrole": "iam:AWSServiceName", "iam:passrole": "iam:PassedToService"}

service_linked(s, a, r) if {
	key := slr_condition_keys[a]
	parts := regex.find_all_string_submatch_n(`^arn:aws[a-z-]*:iam::([0-9]{12}):role/aws-service-role/([^/*?]+)/[^/*?]+$`, r, 1)
	count(parts) == 1
	parts[0][1] == account
	service := parts[0][2]
	service in wl.service_linked_roles
	lib.as_array(object.get(object.get(object.get(s, "Condition", {}), "StringEquals", {}), key, [])) == [service]
}

# resource-level 権限を持たない、アカウントに1つの IAM の設定（password policy）の書き込み（deployment-identity/ADR-0201 決定5・13）。
account_iam_write(a, r) if {
	r == "*"
	a in {lower(x) | some x in wl.account_iam_writes}
}

condition_values(s, op, key) := lib.as_array(object.get(object.get(object.get(s, "Condition", {}), op, {}), key, []))

# --- PLAN-AWP-01: IAM の書き込みの Resource ---

deny contains msg if {
	some x in workload_allows
	some a in actions(x.s)
	iam_write(a)
	some r in resources(x.s)
	not usecase_iam_arn(r)
	not service_linked(x.s, a, r)
	not account_iam_write(a, r)
	msg := sprintf("[PLAN-AWP-01] %s: %s の Allow が %s を %s に許しています。IAM の書き込みは、同じアカウントの、小文字の宣言した usecase の接頭辞（%v）の role と policy に限ってください（deployment-identity/ADR-0201 決定13）", [x.path, x.address, a, r, sort(usecase_prefixes)])
}

# --- PLAN-AWP-02: role の書き込みの boundary の条件 ---

role_write(a) if {
	some w in role_writes
	matches(a, w)
}

deny contains msg if {
	some x in workload_allows
	some a in actions(x.s)
	role_write(a)
	not boundary_bound(x.s)
	msg := sprintf("[PLAN-AWP-02] %s: %s の Allow が %s を、条件 StringEquals の iam:PermissionsBoundary を宣言した boundary %v に限らずに許しています（deployment-identity/ADR-0201 決定14）", [x.path, x.address, a, sort(boundary_arns)])
}

boundary_bound(s) if {
	values := condition_values(s, "StringEquals", "iam:PermissionsBoundary")
	count(values) > 0
	every v in values {
		v in boundary_arns
	}
}

deny contains msg if {
	some x in workload_allows
	some a in actions(x.s)
	role_write(a)
	some r in resources(x.s)
	k := usecase_of(r)
	some v in condition_values(x.s, "StringEquals", "iam:PermissionsBoundary")
	not v in usecases[k].boundaries
	msg := sprintf("[PLAN-AWP-02] %s: %s の Allow が usecase %s の role %s への %s を、その usecase の boundary %v でない %v を条件に許しています（deployment-identity/ADR-0201 決定14）", [x.path, x.address, k, r, a, sort(usecases[k].boundaries), v])
}

# 組を持つ usecase の role の書き込みは、組の role の完全な ARN にだけ、その組の boundary（と、宣言に在れば usecase の名前の boundary）
# を条件に許す（deployment-identity/ADR-0201 決定14）。接頭辞の pattern や、別の組の boundary を通さない。
deny contains msg if {
	some x in workload_allows
	some a in actions(x.s)
	role_write(a)
	some r in resources(x.s)
	k := usecase_of(r)
	k in paired_usecases
	not paired_role(r)
	msg := sprintf("[PLAN-AWP-02] %s: %s の Allow が usecase %s の role への %s を、組の role の完全な ARN でない %s に許しています（deployment-identity/ADR-0201 決定14）", [x.path, x.address, k, a, r])
}

deny contains msg if {
	some x in workload_allows
	some a in actions(x.s)
	role_write(a)
	some r in resources(x.s)
	some b, p in boundary_pairs
	r in p.roles
	some v in condition_values(x.s, "StringEquals", "iam:PermissionsBoundary")
	not v in p.allowed
	not transfer_boundary_swap(x.s, r, v)
	msg := sprintf("[PLAN-AWP-02] %s: %s の Allow が組 %s の role %s への %s を、その組の boundary %v でない %v を条件に許しています（deployment-identity/ADR-0201 決定14）", [x.path, x.address, b, r, a, sort(p.allowed), v])
}

# 組の各 role の管理（作成・boundary の差し替え・更新・削除・inline policy）は、組の許す boundary のすべてを条件に許す（boundary_usecases
# の組で usecase の名前の boundary を宣言していれば、それと組の boundary の2つ）。欠けると、その boundary を持つ role の差し替えか管理が
# 止まる。数える文は、条件が
# iam:PermissionsBoundary の StringEquals だけのものに限る（ほかの条件が加わった文は、その条件を満たさない要求を許さない）。
pair_role_manage := role_writes - {"iam:attachrolepolicy"}

boundary_only_condition(s) if {
	object.keys(object.get(s, "Condition", {})) == {"StringEquals"}
	object.keys(s.Condition.StringEquals) == {"iam:PermissionsBoundary"}
}

granted_boundaries(r, a) := {v |
	some x in workload_allows
	boundary_only_condition(x.s)
	some a2 in actions(x.s)
	matches(a2, a)
	some r2 in resources(x.s)
	r2 == r
	some v in condition_values(x.s, "StringEquals", "iam:PermissionsBoundary")
}

# 論理名ごとの boundary の Allow は、その論理名の repository の完全な ARN（provider の region とこのアカウント）と、Action が
# ecr:GetAuthorizationToken だけの文の Resource "*" に置く（決定15）。別の論理名か別の region・アカウントの repository を許すか、
# push の Action を "*" か NotResource で許すと、その boundary を持つ role がそこへ push できる。
deny contains msg if {
	some b, address in pattern_boundaries
	some u, logical in pattern_boundary_names(b)
	name_prefix
	some s in lib.statements(doc(address).body)
	s.Effect == "Allow"
	some r in resources(s)
	r != "*"
	r != sprintf("arn:%s:ecr:%s:%s:repository/%s/%s", [partition, provider_region, account, name_prefix, logical])
	msg := sprintf("[PLAN-AWP-02] %s: %s（組 %s の boundary）の Allow が、論理名 %s の repository（provider の region とこのアカウント）の外の %s を許しています（deployment-identity/ADR-0201 決定15）", [doc(address).document.path, address, b, logical, r])
}

deny contains msg if {
	some b, address in pattern_boundaries
	some s in lib.statements(doc(address).body)
	s.Effect == "Allow"
	some r in resources(s)
	r == "*"
	not login_only(s)
	msg := sprintf("[PLAN-AWP-02] %s: %s（組 %s の boundary）の Allow が、ecr:GetAuthorizationToken だけでない文で Resource \"*\" を許しています（deployment-identity/ADR-0201 決定15）", [doc(address).document.path, address, b])
}

deny contains msg if {
	some b, address in pattern_boundaries
	some s in lib.statements(doc(address).body)
	s.Effect == "Allow"
	"NotResource" in object.keys(s)
	msg := sprintf("[PLAN-AWP-02] %s: %s（組 %s の boundary）の Allow が NotResource で許しています（deployment-identity/ADR-0201 決定15）", [doc(address).document.path, address, b])
}

# pattern を宣言した usecase の名前の boundary は、サービス基盤のリポジトリが作る push の role 専用（決定15）。Allow は、ログインだけの
# 文と、push の語彙（image-registry/ADR-0102 決定1。plan.image_registry_publisher の publish_actions）のちょうど8つを、ほかの token の repository の範囲
# （repository/<token>-<env>/*）に、条件 ArnLike の aws:PrincipalArn で同じ範囲の push の role（role/<token>-<env>-ecr-publish-*）に
# 限って許す文だけにする。本リポジトリの repository に重なる Resource や条件の無い文を許すと、
# 論理名ごとの boundary を付けない role が push できる。
deny contains msg if {
	some u, _ in boundary_patterns
	address := declared_boundaries[u]
	name_prefix
	some s in lib.statements(doc(address).body)
	s.Effect == "Allow"
	not login_only(s)
	not service_publish(s)
	not pair_publish(s)
	msg := sprintf("[PLAN-AWP-02] %s: %s（usecase %s の名前の boundary）の Allow %v が、ログインだけの文でも、ほかの token の repository の範囲をその範囲の push の role に限った文でもありません（deployment-identity/ADR-0201 決定15）", [doc(address).document.path, address, u, object.get(s, "Sid", "")])
}

service_publish(s) if {
	not "NotAction" in object.keys(s)
	{a | some a in actions(s)} == data.plan.image_registry_publisher.publish_actions
	not "NotResource" in object.keys(s)
	rs := resources(s)
	count(rs) == 1
	parts := regex.find_all_string_submatch_n(`^arn:([^:]+):ecr:([^:]+):([0-9]{12}):repository/(([a-z0-9]+)-([a-z0-9]+))/\*$`, rs[0], 1)
	count(parts) == 1
	[parts[0][1], parts[0][2], parts[0][3]] == [partition, provider_region, account]
	scope := parts[0][4]
	scope != name_prefix
	parts[0][6] == env_segment
	object.keys(object.get(s, "Condition", {})) == {"ArnLike"}
	object.keys(s.Condition.ArnLike) == {"aws:PrincipalArn"}
	lib.as_array(s.Condition.ArnLike["aws:PrincipalArn"]) == [sprintf("arn:%s:iam::%s:role/%s-ecr-publish-*", [partition, account, scope])]
}

# 引き継いだ repository への push（決定15、deployment-identity/ADR-0003 決定7）。push の語彙のちょうど8つを、本リポジトリの token の
# 論理名の repository の完全な ARN（provider の region とこのアカウント）1つに、条件 ArnEquals の aws:PrincipalArn でその論理名の push の
# role の完全な ARN 1つに限って許す文。
transfer_publish(s) if {
	not "NotAction" in object.keys(s)
	{a | some a in actions(s)} == data.plan.image_registry_publisher.publish_actions
	not "NotResource" in object.keys(s)
	rs := resources(s)
	count(rs) == 1
	parts := regex.find_all_string_submatch_n(`^arn:([^:]+):ecr:([^:]+):([0-9]{12}):repository/([^/]+)/([a-z0-9]+(?:-[a-z0-9]+)*)$`, rs[0], 1)
	count(parts) == 1
	[parts[0][1], parts[0][2], parts[0][3], parts[0][4]] == [partition, provider_region, account, name_prefix]
	count(parts[0][5]) <= 20
	object.keys(object.get(s, "Condition", {})) == {"ArnEquals"}
	object.keys(s.Condition.ArnEquals) == {"aws:PrincipalArn"}
	lib.as_array(s.Condition.ArnEquals["aws:PrincipalArn"]) == [sprintf("arn:%s:iam::%s:role/%s-ecr-publish-%s", [partition, account, name_prefix, parts[0][5]])]
}

# usecase の名前の boundary の module の、引継ぎの1組（plan.deployment_identity_service_registry の transfer_pairs。plan の role の
# inline policy から決まり、ここで照らす文書の文に依らない）。
transfer_pair_of(u) := srg.transfer_pairs[[doc(address).document.path, prefix]] if {
	address := declared_boundaries[u]
	prefix := regex.find_all_string_submatch_n(`^(.*\.)aws_iam_policy\.`, address, 1)[0][1]
}

# 引継ぎの1組の repository と push の role の組の文。
pair_publish(s) if {
	transfer_publish(s)
	some u, _ in boundary_patterns
	pair := transfer_pair_of(u)
	lib.as_array(s.Resource) == [pair.repository]
	lib.as_array(s.Condition.ArnEquals["aws:PrincipalArn"]) == [pair.role]
}

transfer_swaps contains [pair.role, pair.boundary] if {
	some u, _ in boundary_patterns
	pair := transfer_pair_of(u)
}

# 引継ぎの1組があれば、usecase の名前の boundary はその組の文をちょうど1つ持つ（決定15）。
deny contains msg if {
	some u, _ in boundary_patterns
	pair := transfer_pair_of(u)
	address := declared_boundaries[u]
	n := count([s | some s in lib.statements(doc(address).body); s.Effect == "Allow"; pair_publish(s)])
	n != 1
	msg := sprintf("[PLAN-AWP-02] %s: %s（usecase %s の名前の boundary）が、引継ぎの1組（repository %s と push の role %s）の文を %d 個持ちます。ちょうど1つにしてください（deployment-identity/ADR-0201 決定15）", [doc(address).document.path, address, u, pair.repository, pair.role, n])
}

# 引き継ぐ論理名が管理側の論理名に残る間（その論理名の boundary が在る間）は、付け替えの文がちょうど1つ在る（決定14）。
deny contains msg if {
	some u, p in boundary_patterns
	pair := transfer_pair_of(u)
	logical := pattern_boundaries[sprintf("%s%s", [p.key_prefix, pair.logical])]
	pages := paired_pages(pair.role, after(logical).arn)
	swaps := [a |
		some a in role_documents.apply
		some st in lib.statements(doc(a).body)
		transfer_boundary_swap(st, pair.role, pair.boundary)
	]
	n := count([a | some a in swaps; a in pages])
	[n, count(swaps)] != [1, 1]
	msg := sprintf("[PLAN-AWP-02] 引き継ぐ論理名 %s の push の role %s を usecase の名前の boundary へ付け替える文が、apply の role の policy 全体に %d 個、対の文の頁に %d 個です。管理側に論理名が残る間は、全体でちょうど1つを対の文と同じ頁に置いてください（deployment-identity/ADR-0201 決定14）", [pair.logical, pair.role, count(swaps), n])
}

# 対の文の頁（その論理名の role に論理名の boundary を条件にした書き込みの文を持つ頁）。付け替えの文は、文書の Statement の並びで数える。
paired_pages(role, logical_arn) := {a |
	some a in present_roles_pages
	some st in lib.statements(doc(a).body)
	st.Effect == "Allow"
	resources(st) == [role]
	boundary_only_condition(st)
	condition_values(st, "StringEquals", "iam:PermissionsBoundary") == [logical_arn]
}

# 付け替えの文は、対の文の頁のほかの apply の role の policy に置かない。
deny contains msg if {
	some u, _ in boundary_patterns
	pair := transfer_pair_of(u)
	some u2, p in boundary_patterns
	u2 == u
	logical := pattern_boundaries[sprintf("%s%s", [p.key_prefix, pair.logical])]
	some a in role_documents.apply
	not a in paired_pages(pair.role, after(logical).arn)
	some st in lib.statements(doc(a).body)
	transfer_boundary_swap(st, pair.role, pair.boundary)
	msg := sprintf("[PLAN-AWP-02] %s: %s が、引き継ぐ論理名 %s の push の role の付け替えの文を持ちます。対の文と同じ頁に置いてください（deployment-identity/ADR-0201 決定14・17）", [doc(a).document.path, a, pair.logical])
}

# 引き継ぐ論理名の push の role を usecase の名前の boundary へ付け替える文（決定14）。Action は iam:PutRolePermissionsBoundary だけ、
# Resource はその role の完全な ARN 1つ、条件はその boundary の iam:PermissionsBoundary だけ。
transfer_boundary_swap(s, r, v) if {
	[r, v] in transfer_swaps
	actions(s) == ["iam:putrolepermissionsboundary"]
	resources(s) == [r]
	boundary_only_condition(s)
	condition_values(s, "StringEquals", "iam:PermissionsBoundary") == [v]
}

# 付け替えの間は、引き継ぐ論理名の role への iam:PutRolePermissionsBoundary に、組の boundary と usecase の名前の boundary の両方を求める。
allowed_for(r, a, allowed) := allowed | {v | some [r2, v] in transfer_swaps; r2 == r} if {
	a == "iam:putrolepermissionsboundary"
	some [r2, _] in transfer_swaps
	r2 == r
} else := allowed

# name_prefix（<project>-<env>）の env の部分。image-registry の env（dev・stg・prd）はハイフンを含まない。
env_segment := parts[count(parts) - 1] if {
	parts := split(name_prefix, "-")
}

login_only(s) if {
	not "NotAction" in object.keys(s)
	{a | some a in actions(s)} == {"ecr:getauthorizationtoken"}
}

deny contains msg if {
	some b, p in boundary_pairs
	some r in p.roles
	some a in pair_role_manage
	granted_boundaries(r, a) != allowed_for(r, a, p.allowed)
	msg := sprintf("[PLAN-AWP-02] 組 %s の role %s への %s を許す boundary が %v で、組の許す boundary %v と一致しません（deployment-identity/ADR-0201 決定14・15）", [b, r, a, sort(granted_boundaries(r, a)), sort(allowed_for(r, a, p.allowed))])
}

paired_role(r) if {
	some _, p in boundary_pairs
	r in p.roles
}

# --- PLAN-AWP-03: PassRole の渡し先 ---

deny contains msg if {
	some x in workload_allows
	some a in actions(x.s)
	matches(a, "iam:passrole")
	not passed_to_declared(x.s)
	not service_linked_pass_only(x.s, a)
	msg := sprintf("[PLAN-AWP-03] %s: %s の Allow が iam:PassRole を、条件 StringEquals の iam:PassedToService を宣言したサービス %v に限らずに許しています（deployment-identity/ADR-0201 決定14）", [x.path, x.address, sort(passed_to_services)])
}

# service-linked role だけを渡す文は、渡し先を PLAN-AWP-01 の service_linked がその role のサービスに結び付けて見る。
# usecase の role と混ぜた文は免じない。
service_linked_pass_only(s, a) if {
	rs := resources(s)
	count(rs) > 0
	every r in rs {
		service_linked(s, a, r)
	}
}

passed_to_declared(s) if {
	values := condition_values(s, "StringEquals", "iam:PassedToService")
	count(values) > 0
	every v in values {
		v in passed_to_services
	}
}

deny contains msg if {
	some x in workload_allows
	some a in actions(x.s)
	matches(a, "iam:passrole")
	some r in resources(x.s)
	k := usecase_of(r)
	some v in condition_values(x.s, "StringEquals", "iam:PassedToService")
	not v in usecases[k].passed_to_services
	msg := sprintf("[PLAN-AWP-03] %s: %s の Allow が usecase %s の role %s を、その usecase の渡し先 %v でない %v へ渡すことを許しています（deployment-identity/ADR-0201 決定14）", [x.path, x.address, k, r, usecases[k].passed_to_services, v])
}

# Resource を持たない PassRole の Allow は、どの role を渡すのかを見られない。
deny contains msg if {
	some x in workload_allows
	some a in actions(x.s)
	matches(a, "iam:passrole")
	count(resources(x.s)) == 0
	msg := sprintf("[PLAN-AWP-03] %s: %s の iam:PassRole の Allow が Resource を持ちません（deployment-identity/ADR-0201 決定14）", [x.path, x.address])
}

# 渡してよい role を名指したサービスへは、その role の ARN だけを渡せる。
deny contains msg if {
	some x in workload_allows
	some a in actions(x.s)
	matches(a, "iam:passrole")
	some r in resources(x.s)
	k := usecase_of(r)
	some v in condition_values(x.s, "StringEquals", "iam:PassedToService")
	names := usecases[k].passed_roles[v]
	not r in {named_role_arn(k, n) | some n in names}
	msg := sprintf("[PLAN-AWP-03] %s: %s の Allow が usecase %s の role %s を %s へ渡すことを許しています。%s へ渡してよい role は、名指した %v だけです（deployment-identity/ADR-0201 決定14）", [x.path, x.address, k, r, v, v, sort(names)])
}

# 名指した role の ARN。partition とアカウントは workload の policy の ARN から取る。
named_role_arn(k, n) := sprintf("arn:%s:iam::%s:role/%s%s", [partition, account, usecases[k].prefix, n])

# 名指した role と渡し先の組は、どれかの Allow が実際に使っていなければならない。使わなくなった名指しは、宣言から外す。
deny contains msg if {
	some k, u in usecases
	some v, names in u.passed_roles
	some n in names
	not named_pass_used(named_role_arn(k, n), v)
	msg := sprintf("[PLAN-AWP-03] 宣言 deployment_identity.workload.usecases.%s.passed_roles の %s を %s へ渡す iam:PassRole の Allow が、入力にありません。使わなくなったなら宣言から外してください（deployment-identity/ADR-0201 決定14）", [k, named_role_arn(k, n), v])
}

named_pass_used(arn, v) if {
	some x in workload_allows
	some a in actions(x.s)
	a == "iam:passrole"
	arn in resources(x.s)
	v in condition_values(x.s, "StringEquals", "iam:PassedToService")
}

# --- PLAN-AWP-04: 作る role に付ける policy ---

deny contains msg if {
	some x in workload_allows
	some a in actions(x.s)
	matches(a, "iam:attachrolepolicy")
	not policy_arn_bound(x.s)
	msg := sprintf("[PLAN-AWP-04] %s: %s の Allow が iam:AttachRolePolicy を、条件 ArnLike か ArnEquals の iam:PolicyARN を宣言した usecase の接頭辞の policy に限らずに許しています（deployment-identity/ADR-0201 決定14）", [x.path, x.address])
}

policy_arn_values(s) := array.concat(condition_values(s, "ArnLike", "iam:PolicyARN"), condition_values(s, "ArnEquals", "iam:PolicyARN"))

policy_arn_bound(s) if {
	values := policy_arn_values(s)
	count(values) > 0
	every v in values {
		usecase_iam_arn(v)
		contains(v, ":policy/")
	}
}

deny contains msg if {
	some x in workload_allows
	some a in actions(x.s)
	matches(a, "iam:attachrolepolicy")
	some r in resources(x.s)
	k := usecase_of(r)
	some v in policy_arn_values(x.s)
	usecase_of(v) != k
	msg := sprintf("[PLAN-AWP-04] %s: %s の Allow が usecase %s の role %s に、ほかの usecase の policy %s を付けることを許しています（deployment-identity/ADR-0201 決定14）", [x.path, x.address, k, r, v])
}

# --- PLAN-AWP-05: boundary の Deny と apply の role の Deny ---

denies(address) := {s | some s in lib.statements(doc(address).body); s.Effect == "Deny"}

# env を限った apply の role だけの Deny（宣言 env_only_apply_denies。key は instance の env）。env_only_policies と同じく、評価している
# instance の env の分は在ることを、ほかの env の分は無いことを求める。env を持たない正規の instance では、どの env の分も
# ほかの env の分である（lib.env_excluded と同じ読み方）。
# sample:begin
# このリポジトリの開発に使う組織の、security の Security Hub CSPM の標準の購読の Deny（security-tooling/ADR-0404 の「このリポジトリの
# 運用（公式推奨からの逸脱）」）。宣言（JSON）は印を持てないので、取り除くと消えるここに置く。リージョンを限る Deny でもある。
sample_env_only_apply_denies := {"security": {"DenySecurityHubOutsideUsedRegions"}}

sample_regional_denies := {"DenySecurityHubOutsideUsedRegions"}

# env を限った Deny を持つ env は、宣言（JSON）の env と、上の宣言の env の和。宣言（JSON）から env が消えても、上の Deny を求める。
env_only_envs := {env | some env, _ in wl.env_only_apply_denies} | {env | some env, _ in sample_env_only_apply_denies}

# sample:end
# sample:replace-begin
env_apply_denies(env) := {sid | some sid in wl.env_only_apply_denies[env]} | object.get(sample_env_only_apply_denies, env, set())

# sample:replace-with
# = env_apply_denies(env) := {sid | some sid in wl.env_only_apply_denies[env]}
# sample:replace-end

# sample:replace-begin
all_env_apply_denies := {sid | some env in env_only_envs; some sid in env_apply_denies(env)}

# sample:replace-with
# = all_env_apply_denies := {sid | some env, _ in wl.env_only_apply_denies; some sid in env_apply_denies(env)}
# sample:replace-end

# sample:replace-begin
required_env_apply_denies := env_apply_denies(lib.instance_env) if {
	is_string(lib.instance_env)
	lib.instance_env in env_only_envs
} else := set()

# sample:replace-with
# = required_env_apply_denies := env_apply_denies(lib.instance_env) if {
# = 	is_string(lib.instance_env)
# = 	lib.instance_env in object.keys(wl.env_only_apply_denies)
# = } else := set()
# sample:replace-end

# リージョンの集合（repository-wide/ADR-0209。宣言 default_regions）を持たない partition では、Terraform はリージョンを限る
# Deny（宣言 regional_denies）を、それが覆う Allow ごと置かない。partition は apply の role の policy の ARN から1つに決める。
# 決まらなければ、置くものとして求める。
apply_partitions := {split(r, ":")[1] |
	some s in lib.statements(doc(apply_policy).body)
	some k in ["Resource", "NotResource"]
	some r in lib.as_array(object.get(s, k, []))
	is_string(r)
	startswith(r, "arn:")
}

without_region_set if {
	count(apply_partitions) == 1
	some partition in apply_partitions
	region_sets := object.get(data.policy_plan, "default_regions", null)
	is_object(region_sets)
	not partition in object.keys(region_sets)
}

# sample:replace-begin
omitted_regional_denies := {sid | some sid in wl.regional_denies} | sample_regional_denies if without_region_set

# sample:replace-with
# = omitted_regional_denies := {sid | some sid in wl.regional_denies} if without_region_set
# sample:replace-end

else := set()

# boundary と比べる集合からは、どの env の分も除く。
apply_only_sids := {sid | some sid in wl.apply_only_denies} | all_env_apply_denies

apply_bootstrap_denies := {s | some s in denies(apply_policy); not object.get(s, "Sid", "") in apply_only_sids}

# 共有の Deny を持たない boundary の key（宣言 boundary_usecases の shared_deny）。
without_shared_deny := {k | some k, u in boundary_usecases; is_object(u); "shared_deny" in object.keys(u)}

shared_deny_boundaries := {a | some k, a in wl.boundaries; not k in without_shared_deny} | {a | some _, a in pattern_boundaries}

deny contains msg if {
	well_formed
	doc(apply_policy)
	count(apply_bootstrap_denies) == 0
	msg := sprintf("[PLAN-AWP-05] apply の role の %s に、boundary と共有する Deny（%v を除く Deny）がありません（deployment-identity/ADR-0201 決定5・15）", [apply_policy, sort(apply_only_sids)])
}

deny contains msg if {
	well_formed
	doc(apply_policy)
	some b in shared_deny_boundaries
	doc(b)
	denies(b) != apply_bootstrap_denies
	msg := sprintf("[PLAN-AWP-05] %s: %s の Deny が、apply の role %s の Deny（%v を除く）と同じ文ではありません（deployment-identity/ADR-0201 決定5・15）", [doc(b).document.path, b, apply_policy, sort(apply_only_sids)])
}

deny contains msg if {
	well_formed
	some k in without_shared_deny
	b := wl.boundaries[k]
	doc(b)
	count(denies(b)) > 0
	msg := sprintf("[PLAN-AWP-05] %s: %s は共有の Deny を持たない boundary（boundary_usecases の shared_deny）ですが、Deny を持ちます（deployment-identity/ADR-0201 決定15）", [doc(b).document.path, b])
}

deny contains msg if {
	well_formed
	doc(apply_policy)
	some sid in (({x | some x in wl.apply_only_denies} | required_env_apply_denies) - omitted_regional_denies)
	count({s | some s in denies(apply_policy); object.get(s, "Sid", "") == sid}) == 0
	msg := sprintf("[PLAN-AWP-05] apply の role の %s に、宣言した apply の role だけの Deny %s がありません（deployment-identity/ADR-0201 決定5）", [apply_policy, sid])
}

# sample:replace-begin
deny contains msg if {
	well_formed
	doc(apply_policy)
	some sid in (all_env_apply_denies - required_env_apply_denies)
	count({s | some s in denies(apply_policy); object.get(s, "Sid", "") == sid}) > 0
	msg := sprintf("[PLAN-AWP-05] apply の role の %s に、env %v に限った Deny %s が在ります（deployment_identity.workload.env_only_apply_denies）", [apply_policy, sort([env | some env in env_only_envs; sid in env_apply_denies(env)]), sid])
}

# sample:replace-with
# = deny contains msg if {
# = 	well_formed
# = 	doc(apply_policy)
# = 	some sid in (all_env_apply_denies - required_env_apply_denies)
# = 	count({s | some s in denies(apply_policy); object.get(s, "Sid", "") == sid}) > 0
# = 	msg := sprintf("[PLAN-AWP-05] apply の role の %s に、env %v に限った Deny %s が在ります（deployment_identity.workload.env_only_apply_denies）", [apply_policy, sort([env | some env, _ in wl.env_only_apply_denies; sid in env_apply_denies(env)]), sid])
# = }
# sample:replace-end

boundary_removal_denied if {
	some s in denies(apply_policy)
	count(object.get(s, "Condition", {})) == 0
	not "NotResource" in object.keys(s)
	not "NotAction" in object.keys(s)
	lib.lower_all(s.Action) == ["iam:deleterolepermissionsboundary"]
	lib.as_array(object.get(s, "Resource", [])) == ["*"]
}

deny contains msg if {
	well_formed
	doc(apply_policy)
	not boundary_removal_denied
	msg := sprintf("[PLAN-AWP-05] apply の role の %s が、iam:DeleteRolePermissionsBoundary を Resource \"*\" の条件なしの Deny で拒んでいません（deployment-identity/ADR-0201 決定14）", [apply_policy])
}

# --- PLAN-AWP-06: 公開名から組んだ完全な ARN の文（deployment-identity/ADR-0201 決定13・14・17） ---
# apply と plan の role に付く文書（inline と managed policy）の、同じ Action を許すすべての Allow を見る。別の Sid・別の頁・inline に
# 足した Allow で、公開名の外を許す迂回も落とす。provider の region に置く名前の region の一致は terraform test が見る。

plan_policy := object.get(object.get(di, "plan_role", {}), "policy", "")

role_documents := {"apply": array.concat(array.concat([apply_policy], [a | some _, a in expected_policies]), present_roles_pages), "plan": array.concat([plan_policy], [a | some a in lib.as_array(object.get(object.get(di, "plan_role", {}), "managed_policies", [])); not a in lib.env_excluded])}

role_allows contains {"role": role, "path": r.document.path, "address": address, "s": s} if {
	well_formed
	some role, addresses in role_documents
	some address in addresses
	r := doc(address)
	some s in lib.statements(r.body)
	s.Effect == "Allow"
}

named_families := {
	"sns": {"sns:createtopic", "sns:settopicattributes", "sns:gettopicattributes", "sns:listtagsforresource"},
	"scheduler": {"scheduler:createschedule", "scheduler:updateschedule", "scheduler:deleteschedule", "scheduler:getschedule", "scheduler:createschedulegroup", "scheduler:deleteschedulegroup", "scheduler:getschedulegroup", "scheduler:listtagsforresource"},
	"chatbot": {"chatbot:updateslackchannelconfiguration", "chatbot:deleteslackchannelconfiguration"},
	"budgets": {"budgets:modifybudget", "budgets:viewbudget", "budgets:listtagsforresource"},
	"bucket": {"s3:createbucket", "s3:allowvendedlogdeliveryforresource", "s3:deletebucketpolicy", "s3:putbucketownershipcontrols", "s3:putbucketpolicy", "s3:putbucketpublicaccessblock", "s3:putbucketversioning", "s3:putencryptionconfiguration", "s3:putlifecycleconfiguration", "s3:putmetricsconfiguration"},
	"object_lock": {"s3:putbucketobjectlockconfiguration"},
	"replication": {"s3:putreplicationconfiguration"},
}

# 読み取りと IAM の族は、同じ Action を別の用途にも与えるので、主体・Action・Resource の組で見る（pair_allowed）。
pair_families := {
	"role_read": {"iam:getrole", "iam:getrolepolicy", "iam:listattachedrolepolicies", "iam:listrolepolicies"},
	"instance_profiles": {"iam:listinstanceprofilesforrole"},
	"policy_read": {"iam:getpolicy", "iam:getpolicyversion", "iam:listpolicytags", "iam:listpolicyversions"},
	"policy_write": {"iam:createpolicy", "iam:createpolicyversion", "iam:deletepolicy", "iam:deletepolicyversion", "iam:setdefaultpolicyversion"},
	"bucket_read": {
		"s3:getaccelerateconfiguration", "s3:getbucketacl", "s3:getbucketcors", "s3:getbucketlogging", "s3:getbucketobjectlockconfiguration",
		"s3:getbucketownershipcontrols", "s3:getbucketpolicy", "s3:getbucketpublicaccessblock", "s3:getbucketrequestpayment", "s3:getbuckettagging",
		"s3:getbucketversioning", "s3:getbucketwebsite", "s3:getencryptionconfiguration", "s3:getlifecycleconfiguration", "s3:getmetricsconfiguration",
		"s3:getreplicationconfiguration", "s3:listbucket", "s3:listtagsforresource",
	},
}

named_arn("sns", r) if {
	parts := regex.find_all_string_submatch_n(sprintf(`^arn:%s:sns:([a-z0-9-]+):%s:%s-ops-notification(-us-east-1)?$`, [partition, account, name_prefix]), r, 1)
	count(parts) == 1
	us_east_1_named(parts[0][1], parts[0][2] != "")
}

named_arn("scheduler", r) if {
	parts := regex.find_all_string_submatch_n(sprintf(`^arn:%s:scheduler:([a-z0-9-]+):%s:schedule(-group/%s-ops-(heartbeat|us-east-1)|/%s-ops-(heartbeat|us-east-1)/%s-ops-(heartbeat|us-east-1))$`, [partition, account, name_prefix, name_prefix, name_prefix]), r, 1)
	count(parts) == 1
	names := {n | some i in [3, 4, 5]; n := parts[0][i]; n != ""}
	count(names) == 1
	us_east_1_named(parts[0][1], names == {"us-east-1"})
}

# schedule group の削除は、group の中の schedule の scheduler:DeleteSchedule でも認可される（決定13 の表の schedule group の行）。
# group の中のすべての schedule（schedule/<group>/*）は、この Action だけに受ける。
group_schedules_arn(r) if {
	parts := regex.find_all_string_submatch_n(sprintf(`^arn:%s:scheduler:([a-z0-9-]+):%s:schedule/%s-ops-(heartbeat|us-east-1)/\*$`, [partition, account, name_prefix]), r, 1)
	count(parts) == 1
	us_east_1_named(parts[0][1], parts[0][2] == "us-east-1")
}

named_arn("chatbot", r) if r == sprintf("arn:%s:chatbot::%s:chat-configuration/slack-channel/%s-ops-chat", [partition, account, name_prefix])

named_arn("budgets", r) if r == sprintf("arn:%s:budgets::%s:budget/%s-monthly-cost", [partition, account, name_prefix])

named_arn("bucket", r) if audit_bucket(r, `(cfg-|gd-)?`)

named_arn("bucket", r) if ops_ledger_bucket(r)

named_arn("object_lock", r) if audit_bucket(r, "")

named_arn("object_lock", r) if ops_ledger_bucket(r)

named_arn("replication", r) if audit_bucket(r, `(cfg-|gd-)`)

# us-east-1 の名前は us-east-1 にだけ置く。
us_east_1_named(region, true) if {
	region == "us-east-1"
	partition == "aws"
}

us_east_1_named(_, false)

# audit-evidence の Bucket は log-archive の instance にだけ在る。
audit_bucket(r, kind) if {
	sprintf("%v", [lib.instance_env]) == "log-archive"
	regex.match(sprintf(`^arn:%s:s3:::%s-audit-%s%s-%s-an$`, [partition, name_prefix, kind, account, provider_region]), r)
}

ops_ledger_bucket(r) if {
	sprintf("%v", [lib.instance_env]) == "log-archive"
	r == sprintf("arn:%s:s3:::%s-ops-ledger-%s-%s-an", [partition, name_prefix, account, provider_region])
}

# Action の * と ? は対象の Action にも当たる（lib.iam_match）。
covers(a, member) if lib.iam_match(a, member)

deny contains msg if {
	some x in role_allows
	some a in actions(x.s)
	some family, members in named_families
	some m in members
	covers(a, m)
	some r in resources(x.s)
	not named_arn(family, r)
	not group_schedules_deletion(a, r)
	msg := sprintf("[PLAN-AWP-06] %s: %s（%s の role）の Allow が %s を %s に許しています。公開名から組んだ完全な ARN に限ってください（deployment-identity/ADR-0201 決定13）", [x.path, x.address, x.role, a, r])
}

group_schedules_deletion("scheduler:deleteschedule", r) if group_schedules_arn(r)

# instance profile の一覧は apply の role だけに与える。
deny contains msg if {
	some x in role_allows
	x.role == "plan"
	some a in actions(x.s)
	covers(a, "iam:listinstanceprofilesforrole")
	msg := sprintf("[PLAN-AWP-06] %s: %s（plan の role）の Allow が iam:ListInstanceProfilesForRole を許しています。apply の role だけに与えてください（deployment-identity/ADR-0201 決定14・17）", [x.path, x.address])
}

# Bucket の ARN は region とアカウントを持たないので、作成は account regional namespace の条件で限る（決定13）。
deny contains msg if {
	some x in role_allows
	some a in actions(x.s)
	covers(a, "s3:createbucket")
	condition_values(x.s, "StringEquals", "s3:x-amz-bucket-namespace") != ["account-regional"]
	msg := sprintf("[PLAN-AWP-06] %s: %s（%s の role）の Allow が s3:CreateBucket を、条件 StringEquals の s3:x-amz-bucket-namespace を account-regional に限らずに許しています（deployment-identity/ADR-0201 決定13）", [x.path, x.address, x.role])
}

# instance の provider の region。plan に region を持つ resource が無いので、同じ instance の plan と apply の role の inline policy
# が名指す state の鍵の ARN から取る。1つに決まらなければ、region を
# 持つ公開名と Bucket の名前の照合はどれも成り立たず、落ちる側に倒れる。
state_key_regions contains m[1] if {
	some address in [apply_policy, plan_policy]
	r := doc(address)
	some s in lib.statements(r.body)
	object.get(s, "Sid", "") in {"ReadStateKey", "DenyStateAndOutputKeyChange"}
	some x in resources(s)
	is_string(x)
	some m in regex.find_all_string_submatch_n(sprintf(`^arn:%s:kms:([a-z]{2}(?:-[a-z]+)+-[0-9]+):%s:key/[^*?/]+$`, [partition, account]), x, 1)
}

provider_region := r if {
	count(state_key_regions) == 1
	some r in state_key_regions
}

deny contains msg if {
	well_formed
	doc(apply_policy)
	count(state_key_regions) != 1
	msg := sprintf("[PLAN-AWP-06] apply と plan の role の inline policy の state の鍵（ReadStateKey・DenyStateAndOutputKeyChange）から、provider の region が1つに決まりません（候補 %v）。region を持つ公開名と Bucket の名前を照合できません", [sort(state_key_regions)])
}

# 通常の Topic と心拍の schedule は provider の region に置く。audit-evidence の Bucket の名前の region も provider の region で
# ある。Action によらず、どの Allow の Resource でも見る。
deny contains msg if {
	some x in role_allows
	some r in resources(x.s)
	some pattern in [
		sprintf(`^arn:%s:sns:([a-z0-9-]+):%s:%s-ops-notification$`, [partition, account, name_prefix]),
		sprintf(`^arn:%s:scheduler:([a-z0-9-]+):%s:schedule(?:-group)?/%s-ops-heartbeat(?:/(?:%s-ops-heartbeat|\*))?$`, [partition, account, name_prefix, name_prefix]),
		sprintf(`^arn:%s:s3:::[a-z0-9-]+-audit-(?:cfg-|gd-)?[0-9]{12}-([^/]+)-an(?:/.*)?$`, [partition]),
	]
	parts := regex.find_all_string_submatch_n(pattern, r, 1)
	count(parts) == 1
	parts[0][1] != provider_region
	msg := sprintf("[PLAN-AWP-06] %s: %s（%s の role）の Allow が、provider の region（%s）の外の %s を許しています（deployment-identity/ADR-0201 決定13）", [x.path, x.address, x.role, provider_region, r])
}

management := endswith(name_prefix, "-admin")

project := trim_suffix(name_prefix, "-admin") if management

iam_arn(kind, name) := sprintf("arn:%s:iam::%s:%s/%s", [partition, account, kind, name])

# workload の role（README の公開名。usecase の接頭辞の後ろ）。image-registry の push の role は、論理名（identity root の入力）ごとの
# `<name_prefix>-ecr-publish-<論理名>` の完全な ARN だけを認める（決定13）。
workload_role_arn(r) if {
	some n in ["chat", "heartbeat"]
	r == iam_arn("role", sprintf("%s-ops-%s", [name_prefix, n]))
}

workload_role_arn(r) if {
	sprintf("%v", [lib.instance_env]) == "security"
	some n in ["audit-reader", "cloudtrail-logs", "config-org"]
	r == iam_arn("role", sprintf("%s-sec-%s", [name_prefix, n]))
}

workload_role_arn(r) if {
	sprintf("%v", [lib.instance_env]) == "log-archive"
	some n in ["cfg-batch-replication", "cfg-replication", "gd-batch-replication", "gd-replication"]
	r == iam_arn("role", sprintf("%s-audit-%s", [name_prefix, n]))
}

workload_role_arn(r) if {
	sprintf("%v", [lib.instance_env]) in {"dev", "stg", "prd"}
	prefix := iam_arn("role", sprintf("%s-ecr-publish-", [name_prefix]))
	startswith(r, prefix)
	name := substring(r, count(prefix), -1)
	count(name) <= 20
	regex.match(`^[a-z0-9]+(-[a-z0-9]+)*$`, name)
}

# この instance の CI の role（plan の入力に在る、名前が <name_prefix>-ci- で始まる role）。
ci_role_arns contains iam_arn("role", c.rc.change.after.name) if {
	some c in lib.changes
	c.rc.type == "aws_iam_role"
	lib.strip_index(c.rc.address) in lib.as_array(object.get(di, "roles", []))
	n := object.get(c.rc.change.after, "name", "")
	is_string(n)
	startswith(n, sprintf("%s-ci-", [name_prefix]))
}

role_read_actions := pair_families.role_read

bucket_config_reads := pair_families.bucket_read - {"s3:getmetricsconfiguration"}

state_bucket(kind) := sprintf("arn:%s:s3:::%s-%s-%s-%s-an", [partition, name_prefix, kind, account, provider_region])

# 用途ごとの、主体（plan・apply）と Action と Resource の組。
pair_allowed(_, a, r) if {
	a in role_read_actions
	workload_role_arn(r)
}

pair_allowed("plan", a, r) if {
	a in role_read_actions
	r in ci_role_arns
}

# サービス基盤のリポジトリの CI の4つの role の refresh の読み取り（plan と apply-identity が共有する払い出しの読み取りの policy。
# deployment-identity/ADR-0003、ADR-0201 決定7・21）。払い出しを持つ env の plan の role だけに、完全な ARN の4本を許す。
pair_allowed("plan", a, r) if {
	sprintf("%v", [lib.instance_env]) in {"dev", "stg", "prd"}
	a in role_read_actions
	some x in ["plan", "backend", "resource", "unlock"]
	r == iam_arn("role", sprintf("%s-ci-service-%s", [name_prefix, x]))
}

# 払い出しの3つの Bucket の refresh の読み取り（同じ払い出しの読み取りの policy）。名前は `<project>-svc-<env>-<kind>-<account>-<region>-an`。
# project は英小文字と数字だけなので（usecases/deployment-identity の variables.tf）、name_prefix の最初の - の前が project、後ろが env
# である（`project` はこのファイルでは管理アカウントにだけ定まるので使わない）。
service_bucket_prefix := sprintf("%s-svc-%s", [split(name_prefix, "-")[0], substring(name_prefix, count(split(name_prefix, "-")[0]) + 1, -1)])

pair_allowed("plan", a, r) if {
	sprintf("%v", [lib.instance_env]) in {"dev", "stg", "prd"}
	a in bucket_config_reads
	some kind in ["tfstate", "tfplan", "tfapply"]
	r == sprintf("arn:%s:s3:::%s-%s-%s-%s-an", [partition, service_bucket_prefix, kind, account, provider_region])
}

slr_arn(service, name) := iam_arn("role", sprintf("aws-service-role/%s/%s", [service, name]))

# service-linked role への iam:GetRole（Provider は tag を GetRole の応答から読む）。Chatbot と Config の SLR は共有の読み取りの
# policy、CloudTrail の SLR は security の security-tooling の policy と、管理アカウントの plan の統制の読み取り（使うリージョンの
# 集合を持つ partition）が持つ。
pair_allowed(_, "iam:getrole", r) if r == slr_arn("config.amazonaws.com", "AWSServiceRoleForConfig")

# Chatbot の service-linked role は aws の partition だけに在る。
pair_allowed(_, "iam:getrole", r) if {
	partition == "aws"
	r == slr_arn("management.chatbot.amazonaws.com", "AWSServiceRoleForAWSChatbot")
}

pair_allowed("apply", "iam:getrole", r) if {
	sprintf("%v", [lib.instance_env]) == "security"
	r == slr_arn("cloudtrail.amazonaws.com", "AWSServiceRoleForCloudTrail")
}

# 管理アカウントの統制の読み取り（plan の role だけ。決定3・7）。
pair_allowed("plan", "iam:getrole", r) if {
	management
	r in {slr_arn("cloudtrail.amazonaws.com", "AWSServiceRoleForCloudTrail"), slr_arn("context.cloudtrail.amazonaws.com", "AWSServiceRoleForCloudTrailEventContext")}
}

# GuardDuty の委任管理者の指定は、使うリージョンの集合を持つ partition にだけ在る。
pair_allowed("plan", "iam:getrole", r) if {
	management
	not without_region_set
	r in {slr_arn("guardduty.amazonaws.com", "AWSServiceRoleForAmazonGuardDuty"), iam_arn("role", "AWSServiceRoleForAmazonGuardDuty")}
}

# break-glass の role は、統制の policy の ManageBreakGlassRole が名指す完全な ARN だけ。
break_glass_role_arns contains x if {
	governance := object.get(object.get(object.get(di, "apply_role", {}), "governance", {}), "management_policy", "")
	some s in lib.statements(doc(governance).body)
	s.Effect == "Allow"
	object.get(s, "Sid", "") == "ManageBreakGlassRole"
	some x in resources(s)
	regex.match(sprintf(`^arn:%s:iam::%s:role/break-glass/[^*?]+$`, [partition, account]), x)
}

pair_allowed("plan", a, r) if {
	management
	a in role_read_actions
	r in break_glass_role_arns
}

# account status report の role と Bucket は、apply の role の共有の Deny（Action が "*" で条件なしの文）が名指す ARN だけ（ec2_report を受けたときに在る。deployment-identity/ADR-0201 決定5）。
ec2_report_arns contains x if {
	some s in denies(apply_policy)
	lib.as_array(object.get(s, "Action", [])) == ["*"]
	count(object.get(s, "Condition", {})) == 0
	some x in resources(s)
}

pair_allowed("plan", a, r) if {
	management
	a in role_read_actions
	r in ec2_report_arns
	r == iam_arn("role", sprintf("ec2-report/%s-ec2-report", [project]))
}

pair_allowed("plan", a, r) if {
	management
	a in bucket_config_reads
	r in ec2_report_arns
	r == sprintf("arn:%s:s3:::%s-ec2-report-%s-%s-an", [partition, project, account, provider_region])
}

pair_allowed("apply", "iam:listinstanceprofilesforrole", r) if workload_role_arn(r)

pair_allowed(_, a, r) if {
	a in {"iam:getpolicy", "iam:getpolicyversion"}
	r == iam_arn("policy", sprintf("%s-ops-chat-read", [name_prefix]))
}

pair_allowed("apply", a, r) if {
	a in (pair_families.policy_write | {"iam:listpolicyversions"})
	r == iam_arn("policy", sprintf("%s-ops-chat-read", [name_prefix]))
}

# plan の CI の policy の読み取りは、名前を書き切った完全な ARN に限る（deployment-identity/ADR-0201 決定7）。
pair_allowed("plan", a, r) if {
	a in pair_families.policy_read
	prefix := iam_arn("policy", sprintf("%s-ci-", [name_prefix]))
	startswith(r, prefix)
	regex.match(`^[a-z0-9]+(-[a-z0-9]+)*$`, trim_prefix(r, prefix))
}

pair_allowed(_, a, r) if {
	a in pair_families.bucket_read
	audit_bucket(r, `(cfg-|gd-)?`)
}

pair_allowed(_, a, r) if {
	a in bucket_config_reads
	ops_ledger_bucket(r)
}

pair_allowed("plan", a, r) if {
	a in bucket_config_reads
	some kind in ["tfstate", "tfplan", "tfapply"]
	r == state_bucket(kind)
}

pair_allowed("apply", a, r) if {
	a in {"s3:listbucket", "s3:getencryptionconfiguration"}
	r == state_bucket("tfstate")
}

deny contains msg if {
	some x in role_allows
	some a in actions(x.s)
	some _, members in pair_families
	some m in members
	covers(a, m)
	some r in resources(x.s)
	not pair_allowed(x.role, m, r)
	msg := sprintf("[PLAN-AWP-06] %s: %s（%s の role）の Allow が %s を %s に許しています。用途ごとの主体・Action・Resource の組に限ってください（deployment-identity/ADR-0201 決定13・17）", [x.path, x.address, x.role, m, r])
}

# GuardDuty の受けの Bucket の folder の object（audit-evidence/ADR-0106 決定9）は、どの頁の Allow でも、主体ごとの Action と、
# Bucket のアカウントを自分に限る条件 s3:ResourceAccount の組に限る（決定13）。
guardduty_folder(r) := r == sprintf("arn:%s:s3:::%s-audit-gd-%s-%s-an/AWSLogs/*/GuardDuty/*/", [partition, name_prefix, account, provider_region])

folder_actions := {"plan": {"s3:getobject", "s3:getobjecttagging"}, "apply": {"s3:getobject", "s3:getobjecttagging", "s3:putobject"}}

deny contains msg if {
	some x in role_allows
	some r in resources(x.s)

	# 自分の Bucket の folder の object に当たりうる Resource（wildcard を含む）を見る。security が書き出す log-archive の Bucket の
	# folder は、別のアカウントの Bucket である。
	reaches_guardduty_folder(r)
	some a in actions(x.s)
	some m in {"s3:getobject", "s3:getobjecttagging", "s3:putobject", "s3:deleteobject"}
	covers(a, m)
	not folder_allowed(x, m, r)
	msg := sprintf("[PLAN-AWP-06] %s: %s（%s の role）の Allow が %s を %s に許しています。GuardDuty の受けの Bucket の folder は、主体ごとの Action と条件 StringEquals の s3:ResourceAccount（自分のアカウント）の組に限ってください（deployment-identity/ADR-0201 決定13）", [x.path, x.address, x.role, m, r])
}

folder_allowed(x, m, r) if {
	sprintf("%v", [lib.instance_env]) == "log-archive"
	m in folder_actions[x.role]
	guardduty_folder(r)
	condition_values(x.s, "StringEquals", "s3:ResourceAccount") == [account]
}

# folder の object の代表。IAM の pattern がこれに当たれば、folder に届きうる。
guardduty_folder_object := sprintf("arn:%s:s3:::%s-audit-gd-%s-%s-an/AWSLogs/%s/GuardDuty/%s/x", [partition, name_prefix, account, provider_region, account, provider_region])

reaches_guardduty_folder(r) if {
	startswith(r, sprintf("arn:%s:s3:::%s-audit-gd-%s-", [partition, name_prefix, account]))
	contains(r, "-an/")
}

reaches_guardduty_folder(r) if lib.iam_match(r, guardduty_folder_object)

# --- PLAN-AWP-07: apply の role に与えない Action（deployment-identity/ADR-0201 決定18） ---

ungranted := {lower(x) | some x in wl.ungranted_actions} if well_formed

deny contains msg if {
	some x in role_allows
	x.role == "apply"
	some a in actions(x.s)
	some m in ungranted
	covers(a, m)
	msg := sprintf("[PLAN-AWP-07] %s: %s（apply の role）の Allow が %s で %s を許しています。deployment_identity.workload.ungranted_actions の Action は apply の role に与えません（deployment-identity/ADR-0201 決定18）", [x.path, x.address, a, m])
}

# NotAction の Allow は、名指して除いていない Action をすべて許す。
deny contains msg if {
	some x in role_allows
	x.role == "apply"
	"NotAction" in object.keys(x.s)
	some m in ungranted
	not not_action_excludes(x.s, m)
	msg := sprintf("[PLAN-AWP-07] %s: %s（apply の role）の NotAction の Allow が %s を除いていません。deployment_identity.workload.ungranted_actions の Action は apply の role に与えません（deployment-identity/ADR-0201 決定18）", [x.path, x.address, m])
}

not_action_excludes(s, m) if {
	some a in lib.lower_all(s.NotAction)
	covers(a, m)
}
