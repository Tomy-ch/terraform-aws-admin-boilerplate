package plan.image_registry_publisher_test

import data.plan.fixture
import data.plan.image_registry_fixture as real
import data.plan.image_registry_publisher as p

one_module := [data.policy_plan.image_registry.repository_modules[0]]

prefix := "module.image_registry.module.repository[\"api\"]"

repo_arn := "arn:aws:ecr:ap-northeast-1:123456789012:repository/tabp-dev/api"

rc(type, name, after) := {
	"address": sprintf("%s.%s.%s", [prefix, type, name]),
	"type": type,
	"change": {"actions": ["create"], "after": after, "after_unknown": {}},
}

publish := {
	"Effect": "Allow", "Action": [
		"ecr:BatchCheckLayerAvailability", "ecr:BatchGetImage", "ecr:CompleteLayerUpload", "ecr:DescribeImageScanFindings",
		"ecr:DescribeImages", "ecr:InitiateLayerUpload", "ecr:PutImage", "ecr:UploadLayerPart",
	],
	"Resource": repo_arn,
}

login := {"Effect": "Allow", "Action": "ecr:GetAuthorizationToken", "Resource": "*"}

policy(statements) := object.union(
	fixture.doc("aws_iam_role_policy", sprintf("%s.aws_iam_role_policy.publisher", [prefix]), "policy", {"Statement": statements}),
	{"change": {"actions": ["create"], "after": {"name": "publish", "policy": json.marshal({"Statement": statements})}, "after_unknown": {}}},
)

# 鍵を持つ project の repository の role は論理名ごとの boundary を、ほかの project の token の repository の role は払い出し専用の boundary を付ける。
boundary := "arn:aws:iam::123456789012:policy/tabp-dev-ci-boundary-image-registry-api"

shared_boundary := "arn:aws:iam::123456789012:policy/tabp-dev-ci-boundary-image-registry"

publisher(after) := rc("aws_iam_role", "publisher", after)

valid_publisher := {"name": "tabp-dev-ecr-publish-api", "arn": "arn:aws:iam::123456789012:role/tabp-dev-ecr-publish-api", "permissions_boundary": boundary}

key_alias(name) := {
	"address": "module.image_registry.module.kms.aws_kms_alias.this",
	"type": "aws_kms_alias",
	"change": {"actions": ["create"], "after": {"name": name}, "after_unknown": {}},
}

key_policy_at(module) := {
	"address": sprintf("%s.aws_kms_key_policy.this", [module]),
	"type": "aws_kms_key_policy",
	"change": {"actions": ["create"], "after": {"policy": "{}"}, "after_unknown": {}},
}

alias_at(module, name) := object.union(key_alias(name), {"address": sprintf("%s.aws_kms_alias.this", [module])})

kms := "module.image_registry.module.kms"

base := [
	rc("aws_ecr_repository", "this", {"name": "tabp-dev/api"}),
	publisher(valid_publisher),
	rc("aws_iam_role_policies_exclusive", "publisher", {"role_name": "tabp-dev-ecr-publish-api", "policy_names": ["publish"]}),
	rc("aws_iam_role_policy_attachments_exclusive", "publisher", {"role_name": "tabp-dev-ecr-publish-api", "policy_arns": []}),
	key_alias("alias/tabp-dev-ecr"),
	key_policy_at(kms),
]

with_policy(statements) := fixture.plan(array.concat(base, [policy(statements)]))

test_pass_publish_vocabulary if {
	count(p.deny) == 0 with data.policy_plan.image_registry.repository_modules as one_module with input as with_policy([publish, login])
}

test_violation_declared_address_absent if {
	fixture.has("[PLAN-PUB-00]", p.deny) with input as fixture.plan(base)
}

test_violation_extra_action if {
	s := object.union(publish, {"Action": array.concat(publish.Action, ["ecr:BatchDeleteImage"])})
	fixture.has("[PLAN-PUB-01]", p.deny) with input as with_policy([s, login])
}

test_violation_missing_login if {
	fixture.has("[PLAN-PUB-01]", p.deny) with input as with_policy([publish])
}

test_violation_other_repository if {
	s := object.union(publish, {"Resource": "arn:aws:ecr:ap-northeast-1:123456789012:repository/tabp-dev/other"})
	fixture.has("[PLAN-PUB-02]", p.deny) with input as with_policy([s, login])
}

test_violation_all_repositories if {
	s := object.union(publish, {"Resource": "arn:aws:ecr:ap-northeast-1:123456789012:repository/*"})
	fixture.has("[PLAN-PUB-02]", p.deny) with input as with_policy([s, login])
}

test_violation_publish_on_star if {
	s := object.union(login, {"Action": ["ecr:GetAuthorizationToken", "ecr:PutImage"]})
	fixture.has("[PLAN-PUB-03]", p.deny) with input as with_policy([publish, s])
}

test_violation_not_action if {
	s := {"Effect": "Allow", "NotAction": "iam:*", "Resource": repo_arn}
	fixture.has("[PLAN-PUB-03]", p.deny) with input as with_policy([publish, login, s])
}

test_violation_extra_inline_policy_allowed if {
	rcs := [
		rc("aws_ecr_repository", "this", {"name": "tabp-dev/api"}),
		rc("aws_iam_role", "publisher", {"name": "tabp-dev-ecr-publish-api"}),
		rc("aws_iam_role_policies_exclusive", "publisher", {"role_name": "tabp-dev-ecr-publish-api", "policy_names": ["publish", "extra"]}),
		rc("aws_iam_role_policy_attachments_exclusive", "publisher", {"role_name": "tabp-dev-ecr-publish-api", "policy_arns": []}),
		policy([publish, login]),
	]
	fixture.has("[PLAN-PUB-04]", p.deny) with input as fixture.plan(rcs)
}

test_violation_managed_policy_attached if {
	rcs := [
		rc("aws_ecr_repository", "this", {"name": "tabp-dev/api"}),
		rc("aws_iam_role", "publisher", {"name": "tabp-dev-ecr-publish-api"}),
		rc("aws_iam_role_policies_exclusive", "publisher", {"role_name": "tabp-dev-ecr-publish-api", "policy_names": ["publish"]}),
		rc("aws_iam_role_policy_attachments_exclusive", "publisher", {"role_name": "tabp-dev-ecr-publish-api", "policy_arns": ["arn:aws:iam::aws:policy/AdministratorAccess"]}),
		policy([publish, login]),
	]
	fixture.has("[PLAN-PUB-04]", p.deny) with input as fixture.plan(rcs)
}

test_violation_declaration_key_absent if {
	ir := object.union(object.remove(data.policy_plan.image_registry, ["publisher"]), {"publisher": object.remove(data.policy_plan.image_registry.publisher, ["attachments_exclusive"])})
	d := object.union(object.remove(data.policy_plan, ["image_registry"]), {"image_registry": ir})
	fixture.has("[PLAN-PUB-00]", p.deny) with input as with_policy([publish, login]) with data.policy_plan as d
}

test_violation_role_name_unknown if {
	rcs := array.concat([rc("aws_ecr_repository", "this", {"name": "tabp-dev/api"}), rc("aws_iam_role", "publisher", {})], array.slice(base, 2, 4))
	fixture.has("[PLAN-PUB-04]", p.deny) with input as fixture.plan(array.concat(rcs, [policy([publish, login])]))
}

test_violation_exclusive_names_other_role if {
	rcs := [
		rc("aws_ecr_repository", "this", {"name": "tabp-dev/api"}),
		rc("aws_iam_role", "publisher", {"name": "tabp-dev-ecr-publish-api"}),
		rc("aws_iam_role_policies_exclusive", "publisher", {"role_name": "tabp-dev-ecr-publish-web", "policy_names": ["publish"]}),
		rc("aws_iam_role_policy_attachments_exclusive", "publisher", {"role_name": "tabp-dev-ecr-publish-api", "policy_arns": []}),
		policy([publish, login]),
	]
	fixture.has("[PLAN-PUB-04]", p.deny) with input as fixture.plan(rcs)
}

test_violation_publish_on_two_resources if {
	s := object.union(publish, {"Resource": [repo_arn, "arn:aws:ecr:ap-northeast-1:123456789012:repository/tabp-dev/other"]})
	fixture.has("[PLAN-PUB-02]", p.deny) with input as with_policy([s, login])
}

with_publisher(after) := fixture.plan(array.concat([base[0], publisher(after)], array.concat(array.slice(base, 2, 6), [policy([publish, login])])))

# role の ARN が plan で決まらないときは、partition とアカウントの一致を見ない。
test_pass_boundary_with_unknown_role_arn if {
	count(p.deny) == 0 with data.policy_plan.image_registry.repository_modules as one_module with input as with_publisher(object.remove(valid_publisher, ["arn"]))
}

pub05 := sprintf("[PLAN-PUB-05] p.json: %s.aws_iam_role.publisher の permissions_boundary", [prefix])

named(repo, after) := named_with(repo, "alias/tabp-dev-ecr", after)

named_with(repo, alias, after) := fixture.plan([rc("aws_ecr_repository", "this", {"name": repo}), publisher(after), key_alias(alias), key_policy_at(kms)])

pub05_of(rcs) := msgs if {
	deny := p.deny with input as rcs
	msgs := {m | some m in deny; startswith(m, "[PLAN-PUB-05]")}
}

# - を含む name_prefix と、aws でない partition。
test_pass_boundary_with_hyphenated_prefix_in_other_partition if {
	after := {"name": "my-app-dev-ecr-publish-api", "arn": "arn:aws-us-gov:iam::123456789012:role/my-app-dev-ecr-publish-api", "permissions_boundary": "arn:aws-us-gov:iam::123456789012:policy/my-app-dev-ci-boundary-image-registry-api"}
	count(pub05_of(named_with("my-app-dev/api", "alias/my-app-dev-ecr", after))) == 0
}

test_violation_boundary if {
	every b in [
		null,
		"arn:aws:iam::123456789012:policy/tabp-dev-ci-boundary-ops-notification",
		"arn:aws:iam::210987654321:policy/tabp-dev-ci-boundary-image-registry-api",
		"arn:aws-us-gov:iam::123456789012:policy/tabp-dev-ci-boundary-image-registry-api",
		"arn:aws:iam::123456789012:policy/tabp-stg-ci-boundary-image-registry-api",
		"arn:aws:iam::123456789012:policy/path/tabp-dev-ci-boundary-image-registry-api",
		"arn:aws:iam::aws:policy/AdministratorAccess",
	] {
		msgs := p.deny with input as with_publisher(object.union(valid_publisher, {"permissions_boundary": b}))
		fixture.has(pub05, msgs)
	}
}

test_violation_boundary_absent if {
	msgs := p.deny with input as with_publisher(object.remove(valid_publisher, ["permissions_boundary"]))
	fixture.has(pub05, msgs)
}

# 論理名に -ecr- を含む role。boundary の名前から name_prefix を取る判定は、この boundary を通す。
test_violation_boundary_named_after_role_prefix if {
	after := {"name": "tabp-dev-ecr-publish-foo-ecr-bar", "permissions_boundary": "arn:aws:iam::123456789012:policy/tabp-dev-ecr-publish-foo-ci-boundary-image-registry"}
	count(pub05_of(named("tabp-dev/foo-ecr-bar", after))) == 1
	count(pub05_of(named("tabp-dev/foo-ecr-bar", object.union(after, {"permissions_boundary": "arn:aws:iam::123456789012:policy/tabp-dev-ci-boundary-image-registry-foo-ecr-bar"})))) == 0
}

test_violation_boundary_undecided if {
	every after in [
		object.remove(valid_publisher, ["name"]),
		object.union(valid_publisher, {"name": "tabp-stg-ecr-publish-api"}),
		null,
	] {
		count(pub05_of(with_publisher(after))) == 1
	}
}

# repository の名前が plan で決まらないか、<name_prefix>/<論理名> の形でないと、name_prefix を取れない。
test_violation_boundary_without_repository_name if {
	every repo in [null, "tabp-dev", "tabp-dev/api/v2"] {
		count(pub05_of(named(repo, valid_publisher))) == 1
	}
}

# 管理から外す role（forget）は変更後の値を持たない。同じ形でも、作る role は落とす。
test_pass_forgotten_publisher if {
	forgotten := json.patch(publisher(null), [{"op": "replace", "path": "/change/actions", "value": ["forget"]}])
	count(pub05_of(fixture.plan([base[0], forgotten]))) == 0
	count(pub05_of(fixture.plan([base[0], publisher(null)]))) == 1
}

test_pass_real_plan_shapes if {
	every shape in real.shapes {
		count(p.deny) == 0 with input as real.plan(shape)
	}
}

test_violation_real_plan_declared_address_absent if {
	every shape in real.shapes {
		every k in p.declared_keys {
			address := data.policy_plan.image_registry.publisher[k]
			fixture.has(sprintf("[PLAN-PUB-00] push の role の %s が入力にありません", [address]), p.deny) with input as real.without(shape, address)
		}
	}
}

# ほかの project の token の repository の push の role は、鍵を持つ project の boundary を付け、名前は自分の token で始める
# （image-registry/ADR-0201 決定5、deployment-identity/ADR-0003 決定5）。
test_pass_boundary_of_key_owner_for_other_project if {
	after := {"name": "svc-dev-ecr-publish-api", "arn": "arn:aws:iam::123456789012:role/svc-dev-ecr-publish-api", "permissions_boundary": shared_boundary}
	count(pub05_of(named("svc-dev/api", after))) == 0
}

test_violation_boundary_of_other_project_than_key_owner if {
	after := {"name": "svc-dev-ecr-publish-api", "permissions_boundary": "arn:aws:iam::123456789012:policy/svc-dev-ci-boundary-image-registry"}
	count(pub05_of(named("svc-dev/api", after))) == 1
	count(pub05_of(named("svc-dev/api", object.union(after, {"name": "tabp-dev-ecr-publish-api", "permissions_boundary": shared_boundary})))) == 1
}

# 鍵の alias が無いか、2つ以上か、形が合わなければ、boundary の name_prefix を決めない。
test_violation_boundary_key_alias_undecided if {
	repo := rc("aws_ecr_repository", "this", {"name": "tabp-dev/api"})
	count(pub05_of(fixture.plan([repo, publisher(valid_publisher), key_policy_at(kms)]))) == 1
	two := [
		key_policy_at(sprintf("%s[0]", [kms])), alias_at(sprintf("%s[0]", [kms]), "alias/tabp-dev-ecr"),
		key_policy_at(sprintf("%s[1]", [kms])), alias_at(sprintf("%s[1]", [kms]), "alias/tabp-dev-ecr"),
	]
	count(pub05_of(fixture.plan(array.concat([repo, publisher(valid_publisher)], two)))) == 1
	every alias in ["alias/tabp-dev-other", "alias/tabp-admin-ecr", "tabp-dev-ecr"] {
		count(pub05_of(named_with("tabp-dev/api", alias, valid_publisher))) == 1
	}
}

# Key Policy と別の module の instance の alias は、添字だけが違っても読まない。
test_violation_boundary_alias_of_other_kms_instance if {
	repo := rc("aws_ecr_repository", "this", {"name": "tabp-dev/api"})
	split := [key_policy_at(sprintf("%s[0]", [kms])), alias_at(sprintf("%s[1]", [kms]), "alias/tabp-dev-ecr")]
	count(pub05_of(fixture.plan(array.concat([repo, publisher(valid_publisher)], split)))) == 1
	count(pub05_of(fixture.plan([repo, publisher(valid_publisher), key_alias("alias/tabp-dev-ecr")]))) == 1
}

# 対照: 添字付きでも、Key Policy と alias が同じ instance に在れば読む。
test_pass_boundary_alias_of_same_kms_instance if {
	repo := rc("aws_ecr_repository", "this", {"name": "tabp-dev/api"})
	same := [key_policy_at(sprintf("%s[0]", [kms])), alias_at(sprintf("%s[0]", [kms]), "alias/tabp-dev-ecr")]
	count(pub05_of(fixture.plan(array.concat([repo, publisher(valid_publisher)], same)))) == 0
}

# 別の子 module の alias は、鍵の alias の代わりにならない。並んでも鍵の alias だけを読む。
test_violation_boundary_alias_of_other_module if {
	other := object.union(key_alias("alias/tabp-dev-ecr"), {"address": "module.image_registry.module.other.aws_kms_alias.this"})
	count(pub05_of(fixture.plan([rc("aws_ecr_repository", "this", {"name": "tabp-dev/api"}), publisher(valid_publisher), other, key_policy_at(kms)]))) == 1
	wrong := object.union(key_alias("alias/svc-dev-ecr"), {"address": "module.image_registry.module.other.aws_kms_alias.this"})
	count(pub05_of(fixture.plan([rc("aws_ecr_repository", "this", {"name": "tabp-dev/api"}), publisher(valid_publisher), key_alias("alias/tabp-dev-ecr"), wrong, key_policy_at(kms)]))) == 0
}

# ほかの token の repository と role が、鍵と別の env の名前を持てば落とす。
test_violation_other_project_of_other_env if {
	after := {"name": "svc-stg-ecr-publish-api", "permissions_boundary": shared_boundary}
	count(pub05_of(named("svc-stg/api", after))) == 1
}

# 鍵を持つ project の repository の role は、払い出し専用の boundary でも、ほかの論理名の boundary でも落とす。
test_violation_logical_name_role_with_shared_or_other_name_boundary if {
	every b in [shared_boundary, "arn:aws:iam::123456789012:policy/tabp-dev-ci-boundary-image-registry-web"] {
		count(pub05_of(with_publisher(object.union(valid_publisher, {"permissions_boundary": b})))) == 1
	}
}

# 論理名は role の名前でなく、同じ instance の repository の名前から取る。
test_violation_logical_name_from_repository_name if {
	web := "arn:aws:iam::123456789012:policy/tabp-dev-ci-boundary-image-registry-web"
	count(pub05_of(named("tabp-dev/web", valid_publisher))) == 1
	count(pub05_of(named("tabp-dev/web", object.union(valid_publisher, {"permissions_boundary": web})))) == 1
	count(pub05_of(named("tabp-dev/web", object.union(valid_publisher, {"name": "tabp-dev-ecr-publish-web", "permissions_boundary": web})))) == 0
}

# ほかの project の token の repository の role は、鍵を持つ project の論理名ごとの boundary を付けても落とす。
test_violation_project_role_with_per_name_boundary if {
	every b in [boundary, "arn:aws:iam::123456789012:policy/svc-dev-ci-boundary-image-registry-api"] {
		count(pub05_of(named("svc-dev/api", {"name": "svc-dev-ecr-publish-api", "permissions_boundary": b}))) == 1
	}
}

# 引継ぎの宣言 transfers の root の引き継ぐ論理名では、鍵を持つ project の repository の push の role にも共有の boundary を求める
# （deployment-identity/ADR-0201 決定15）。宣言の無い root と、宣言に無い論理名では論理名ごとの boundary を求める。

pub05_app := sprintf("[PLAN-PUB-05] dev-workload.json: %s.aws_iam_role.publisher", [real.repository_module])

test_pass_untransferred_real_plan_shapes_without_declaration if {
	every shape in real.shapes {
		count(p.deny) == 0 with input as real.plan_of(real.untransferred_resource_changes(shape)) with data.policy_plan as transfers_as({})
	}
}

test_violation_logical_boundary_on_transfer_root if {
	every shape in real.shapes {
		fixture.has(pub05_app, p.deny) with input as real.plan_of(real.untransferred_resource_changes(shape))
	}
}

test_violation_shared_boundary_without_transfer if {
	every transfers in [{}, {"stg-workload": ["app"]}, {"dev-workload": ["web"]}] {
		every shape in real.shapes {
			fixture.has(pub05_app, p.deny) with input as real.plan(shape) with data.policy_plan as transfers_as(transfers)
		}
	}
}

# with で object を当てると宣言の object と合わさるので、宣言ごと差し替える。
transfers_as(t) := json.patch(data.policy_plan, [{"op": "replace", "path": "/image_registry/transfers", "value": t}])

# 同じ project の宣言した論理名と宣言に無い論理名が共存するとき、宣言した方だけが共有の boundary を付ける。片方ずつ入れ替えると、
# 入れ替えた role の address にだけ PLAN-PUB-05 が出る。
web_module := "module.image_registry.module.repository[\"web\"]"

pub05_web := sprintf("[PLAN-PUB-05] dev-workload.json: %s.aws_iam_role.publisher", [web_module])

with_web(app_boundary, web_boundary) := real.plan_of(array.concat(
	[real.resource_change(r, "no-op") | some r in real.resources("no-op", real.manager, app_boundary)],
	[real.resource_change(r, "no-op") | some r in real.repository_resources(web_module, "tabp-dev/web", "tabp-dev-ecr-publish-web", web_boundary)],
))

web_own := sprintf("arn:aws:iam::%s:policy/tabp-dev-ci-boundary-image-registry-web", [real.account])

test_pass_transferred_and_other_logical_names if {
	count(p.deny) == 0 with input as with_web(real.untransferred_boundary, real.project_boundary) with data.policy_plan as transfers_as({"dev-workload": ["web"]})
}

test_violation_transferred_and_other_logical_names_swapped if {
	t := transfers_as({"dev-workload": ["web"]})
	msgs_app := p.deny with input as with_web(real.project_boundary, real.project_boundary) with data.policy_plan as t
	fixture.has(pub05_app, msgs_app)
	not fixture.has(pub05_web, msgs_app)
	msgs_web := p.deny with input as with_web(real.untransferred_boundary, web_own) with data.policy_plan as t
	fixture.has(pub05_web, msgs_web)
	not fixture.has(pub05_app, msgs_web)
}
