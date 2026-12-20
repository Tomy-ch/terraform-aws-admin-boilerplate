# サービス基盤の CI の文書（github_oidc の plan と資源の role の inline policy と boundary）と、本リポジトリから引き継ぐ1組
# （deployment-identity/ADR-0003 決定4・5・7）。plan.deployment_identity_service_registry と plan.deployment_identity_workload_policy と
# plan.iam_action_wildcard が同じ1組を使う。deny を持たない。
package plan.lib

service_ci_module_pattern := `^(module\.deployment_identity[a-z_]*\.module\.github_oidc\.)`

service_ci_address(a) if regex.match(`^module\.deployment_identity[a-z_]*\.module\.github_oidc\.aws_iam_(role_policy\.service|policy\.service_boundary)\["(plan|resource)"\]$`, a)

service_ci_module_of(a) := regex.find_all_string_submatch_n(service_ci_module_pattern, a, 1)[0][1]

service_ci_docs contains r if {
	some r in readable
	r.document.type in {"aws_iam_role_policy", "aws_iam_policy"}
	service_ci_address(r.document.address)
}

# module ごとの引継ぎの1組（repository・鍵・push の role・共有の push の role 専用の boundary）を、plan の role の inline policy の3つの
# 読み取りの文（Sid で名指す）と、資源の role の名前から決める。
transfer_plan_inline_suffix := `aws_iam_role_policy.service["plan"]`

transfer_anchor_sids := {"ReadTransferredRepositories", "ReadTransferredKey", "ReadTransferredPushRoles"}

transfer_anchor_statements(r, sid) := [s | some s in statements(r.body); s.Effect == "Allow"; object.get(s, "Sid", "") == sid]

transfer_plan_inlines contains [r.document.path, service_ci_module_of(r.document.address), r] if {
	some r in service_ci_docs
	endswith(r.document.address, transfer_plan_inline_suffix)
}

# 資源の role の名前（<name_prefix>-ci-service-resource）から name_prefix を取る。
transfer_module_name_prefix(path, m) := trim_suffix(n, "-ci-service-resource") if {
	some c in changes
	c.path == path
	c.rc.address == concat("", [m, `aws_iam_role.service["resource"]`])
	n := c.rc.change.after.name
	is_string(n)
	endswith(n, "-ci-service-resource")
}

transfer_anchored contains [path, m] if {
	some [path, m, r] in transfer_plan_inlines
	some sid in transfer_anchor_sids
	count(transfer_anchor_statements(r, sid)) > 0
}

transfer_pairs[[path, m]] := pair if {
	some [path, m, r] in transfer_plan_inlines
	[rs] := transfer_anchor_statements(r, "ReadTransferredRepositories")
	[ks] := transfer_anchor_statements(r, "ReadTransferredKey")
	[ps] := transfer_anchor_statements(r, "ReadTransferredPushRoles")
	[repo] := as_array(rs.Resource)
	[key] := as_array(ks.Resource)
	[role] := as_array(ps.Resource)
	np := transfer_module_name_prefix(path, m)
	rm := regex.find_all_string_submatch_n(`^arn:(aws[a-z-]*):ecr:([a-z0-9-]+):([0-9]{12}):repository/([^/]+)/([a-z0-9]+(?:-[a-z0-9]+)*)$`, repo, 1)[0]
	rm[4] == np
	count(rm[5]) <= 20
	km := regex.find_all_string_submatch_n(`^arn:(aws[a-z-]*):kms:([a-z0-9-]+):([0-9]{12}):key/[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`, key, 1)[0]
	[km[1], km[2], km[3]] == [rm[1], rm[2], rm[3]]
	role == sprintf("arn:%s:iam::%s:role/%s-ecr-publish-%s", [rm[1], rm[3], np, rm[5]])
	pair := {
		"repository": repo, "key": key, "role": role, "region": rm[2], "logical": rm[5], "name_prefix": np,
		"boundary": sprintf("arn:%s:iam::%s:policy/%s-ci-boundary-image-registry", [rm[1], rm[3], np]),
	}
}

# 文書 r の module の引継ぎの1組。
transfer_pair_of(r) := transfer_pairs[[r.document.path, service_ci_module_of(r.document.address)]]
