mock_provider "aws" {
  # attachment の policy_arn は ARN の形を検証するので、mock の policy の ARN を ARN の形にする。
  mock_resource "aws_iam_policy" {
    defaults = { arn = "arn:aws:iam::123456789012:policy/mock" }
  }
  mock_data "aws_caller_identity" {
    defaults = { account_id = "123456789012" }
  }
  mock_data "aws_region" {
    defaults = { region = "ap-northeast-1" }
  }
  mock_data "aws_partition" {
    defaults = { partition = "aws" }
  }
}

variables {
  replica_prefixes        = { state-backend = "itsb", audit-evidence = "itae", account-baseline = "itab", private-aws-access = "itpa", image-registry = "itir", ops-notification = "iton", security-tooling = "itst" }
  name_prefix             = "tabp-admin"
  env                     = "admin"
  bootstrap_read_role     = { name = "tabp-bootstrap-read", path = "/bootstrap/" }
  github                  = { owner = "octo-org", owner_id = "123456", repository = "octo-repo", repository_id = "456789" }
  state_bucket_arn        = "arn:aws:s3:::tabp-admin-tfstate-123456789012-ap-northeast-1-an"
  state_key_arn           = "arn:aws:kms:ap-northeast-1:123456789012:key/1234abcd-12ab-34cd-56ef-1234567890ab"
  output_key_arn          = "arn:aws:kms:ap-northeast-1:123456789012:key/5678abcd-12ab-34cd-56ef-1234567890ab"
  plan_output_bucket_arn  = "arn:aws:s3:::tabp-admin-tfplan-123456789012-ap-northeast-1-an"
  apply_output_bucket_arn = "arn:aws:s3:::tabp-admin-tfapply-123456789012-ap-northeast-1-an"
  break_glass_arns        = ["arn:aws:iam::123456789012:user/break-glass/break-glass-1", "arn:aws:iam::123456789012:user/break-glass/break-glass-2", "arn:aws:iam::123456789012:group/break-glass/break-glass", "arn:aws:iam::123456789012:role/break-glass/tabp-break-glass"]
  provision_service       = false
}

# provider の ARN は plan では決まらないので、mock の apply で確かめる。
run "trust_per_role" {
  command = apply

  assert {
    condition = jsondecode(aws_iam_role.this["plan"].assume_role_policy) == {
      Version = "2012-10-17"
      Statement = [
        {
          Effect    = "Allow"
          Principal = { Federated = aws_iam_openid_connect_provider.github.arn }
          Action    = "sts:AssumeRoleWithWebIdentity"
          Condition = {
            StringEquals = {
              "token.actions.githubusercontent.com:aud"                 = "sts.amazonaws.com"
              "token.actions.githubusercontent.com:sub"                 = "repo:octo-org@123456/octo-repo@456789:environment:admin-plan"
              "token.actions.githubusercontent.com:repository_id"       = "456789"
              "token.actions.githubusercontent.com:repository_owner_id" = "123456"
            }
          }
        },
      ]
    }
    error_message = "plan の role の信頼条件が、environment admin-plan と、リポジトリと所有者の ID に完全一致で限られた1文になっていません。"
  }

  assert {
    condition = jsondecode(aws_iam_role.this["apply"].assume_role_policy) == {
      Version = "2012-10-17"
      Statement = [
        {
          Effect    = "Allow"
          Principal = { Federated = aws_iam_openid_connect_provider.github.arn }
          Action    = "sts:AssumeRoleWithWebIdentity"
          Condition = {
            StringEquals = {
              "token.actions.githubusercontent.com:aud"                 = "sts.amazonaws.com"
              "token.actions.githubusercontent.com:sub"                 = "repo:octo-org@123456/octo-repo@456789:environment:admin-apply"
              "token.actions.githubusercontent.com:repository_id"       = "456789"
              "token.actions.githubusercontent.com:repository_owner_id" = "123456"
            }
          }
        },
      ]
    }
    error_message = "apply の role の信頼条件が、environment admin-apply と、リポジトリと所有者の ID に完全一致で限られた1文になっていません。"
  }

  assert {
    condition = jsondecode(aws_iam_role.apply_identity.assume_role_policy) == {
      Version = "2012-10-17"
      Statement = [
        {
          Effect    = "Allow"
          Principal = { Federated = aws_iam_openid_connect_provider.github.arn }
          Action    = "sts:AssumeRoleWithWebIdentity"
          Condition = {
            StringEquals = {
              "token.actions.githubusercontent.com:aud"                 = "sts.amazonaws.com"
              "token.actions.githubusercontent.com:sub"                 = "repo:octo-org@123456/octo-repo@456789:environment:admin-apply-identity"
              "token.actions.githubusercontent.com:repository_id"       = "456789"
              "token.actions.githubusercontent.com:repository_owner_id" = "123456"
            }
          }
        },
      ]
    }
    error_message = "apply_identity の role の信頼条件が、environment admin-apply-identity と、リポジトリと所有者の ID に完全一致で限られた1文になっていません。"
  }

  assert {
    condition = jsondecode(aws_iam_role.this["unlock_identity"].assume_role_policy) == {
      Version = "2012-10-17"
      Statement = [
        {
          Effect    = "Allow"
          Principal = { Federated = aws_iam_openid_connect_provider.github.arn }
          Action    = "sts:AssumeRoleWithWebIdentity"
          Condition = {
            StringEquals = {
              "token.actions.githubusercontent.com:aud"                 = "sts.amazonaws.com"
              "token.actions.githubusercontent.com:sub"                 = "repo:octo-org@123456/octo-repo@456789:environment:admin-unlock-identity"
              "token.actions.githubusercontent.com:repository_id"       = "456789"
              "token.actions.githubusercontent.com:repository_owner_id" = "123456"
            }
          }
        },
      ]
    }
    error_message = "unlock_identity の role の信頼条件が、environment admin-unlock-identity と、リポジトリと所有者の ID に完全一致で限られた1文になっていません。"
  }

  assert {
    condition = jsondecode(aws_iam_role.this["unlock"].assume_role_policy) == {
      Version = "2012-10-17"
      Statement = [
        {
          Effect    = "Allow"
          Principal = { Federated = aws_iam_openid_connect_provider.github.arn }
          Action    = "sts:AssumeRoleWithWebIdentity"
          Condition = {
            StringEquals = {
              "token.actions.githubusercontent.com:aud"                 = "sts.amazonaws.com"
              "token.actions.githubusercontent.com:sub"                 = "repo:octo-org@123456/octo-repo@456789:environment:admin-unlock"
              "token.actions.githubusercontent.com:repository_id"       = "456789"
              "token.actions.githubusercontent.com:repository_owner_id" = "123456"
            }
          }
        },
      ]
    }
    error_message = "unlock の role の信頼条件が、environment admin-unlock と、リポジトリと所有者の ID に完全一致で限られた1文になっていません。"
  }
}

run "role_names" {
  command = plan

  assert {
    condition = [aws_iam_role.this["plan"].name, aws_iam_role.this["apply"].name, aws_iam_role.apply_identity.name, aws_iam_role.this["unlock_identity"].name, aws_iam_role.this["unlock"].name] == [
      "tabp-admin-ci-plan",
      "tabp-admin-ci-apply",
      "tabp-admin-ci-apply-identity",
      "tabp-admin-ci-unlock-identity",
      "tabp-admin-ci-unlock",
    ]
    error_message = "role の名前が <name_prefix>-ci-<役割> になっていません。"
  }

  assert {
    condition     = [aws_iam_role.this["plan"].max_session_duration, aws_iam_role.this["apply"].max_session_duration, aws_iam_role.apply_identity.max_session_duration, aws_iam_role.this["unlock_identity"].max_session_duration, aws_iam_role.this["unlock"].max_session_duration] == [3600, 3600, 3600, 3600, 3600]
    error_message = "role のセッションの上限が1時間になっていません。"
  }
}

run "names_follow_inputs" {
  command = apply

  variables {
    name_prefix                  = "t4bp-dev"
    env                          = "dev"
    image_registry_repositories  = ["app"]
    provision_service            = true
    service                      = { github = { owner = "acme", owner_id = "182787471", repository = "service", repository_id = "1494671082" }, bucket_names = { state = "tabp-svc-dev-tfstate-123456789012-ap-northeast-1-an", plan = "tabp-svc-dev-tfplan-123456789012-ap-northeast-1-an", apply = "tabp-svc-dev-tfapply-123456789012-ap-northeast-1-an" }, key_alias_names = { state = "alias/tabp-svc-dev-tfstate", output = "alias/tabp-svc-dev-tfoutput" }, contract_version = "1", state_keys = ["service/terraform.tfstate"], registry_project = "acmesvc" }
    service_state_key_arn        = "arn:aws:kms:ap-northeast-1:123456789012:key/1234abcd-12ab-34cd-56ef-1234567890ab"
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
  }

  assert {
    condition     = [aws_iam_role.this["plan"].name, aws_iam_role.this["apply"].name, aws_iam_role.apply_identity.name, aws_iam_role.this["unlock_identity"].name, aws_iam_role.this["unlock"].name] == ["t4bp-dev-ci-plan", "t4bp-dev-ci-apply", "t4bp-dev-ci-apply-identity", "t4bp-dev-ci-unlock-identity", "t4bp-dev-ci-unlock"]
    error_message = "role の名前が name_prefix から組まれていません。"
  }

  assert {
    condition     = jsondecode(aws_iam_role.apply_identity.assume_role_policy).Statement[0].Condition.StringEquals["token.actions.githubusercontent.com:sub"] == "repo:octo-org@123456/octo-repo@456789:environment:dev-apply-identity"
    error_message = "信頼条件の environment が env から組まれていません。"
  }
}

# 改名の間は、同じ ID の新旧2つの名前の sub を並べ、ほかの条件は変えない（deployment-identity/ADR-0101 決定8）。
run "trust_with_previous_repository" {
  command = apply

  variables {
    github = { owner = "octo-org", owner_id = "123456", repository = "octo-repo", repository_id = "456789", previous_repository = "old-repo" }
  }

  # ops-plan の session の名前の限定（StringNotLike）は tests/ops.tftest.hcl が値まで見る。ここでは StringEquals だけを比べる。
  assert {
    condition     = { for k, r in merge(aws_iam_role.this, { apply_identity = aws_iam_role.apply_identity }) : k => keys(one(jsondecode(r.assume_role_policy).Statement).Condition) if k != "ops_plan" } == { for k in ["plan", "apply", "apply_identity", "unlock_identity", "unlock", "ops_apply", "ops_verify"] : k => ["StringEquals"] }
    error_message = "ops-plan のほかの role の信頼条件が、StringEquals だけの条件になっていません。"
  }

  assert {
    condition = { for k, r in merge(aws_iam_role.this, { apply_identity = aws_iam_role.apply_identity }) : k => merge(jsondecode(r.assume_role_policy), { Statement = [for s in jsondecode(r.assume_role_policy).Statement : merge(s, { Condition = { StringEquals = s.Condition.StringEquals } })] }) } == { for k, e in { plan = "plan", apply = "apply", apply_identity = "apply-identity", unlock_identity = "unlock-identity", unlock = "unlock", ops_plan = "ops-plan", ops_apply = "ops-apply", ops_verify = "ops-verify" } : k => {
      Version = "2012-10-17"
      Statement = [
        {
          Effect    = "Allow"
          Principal = { Federated = aws_iam_openid_connect_provider.github.arn }
          Action    = "sts:AssumeRoleWithWebIdentity"
          Condition = {
            StringEquals = {
              "token.actions.githubusercontent.com:aud"                 = "sts.amazonaws.com"
              "token.actions.githubusercontent.com:sub"                 = ["repo:octo-org@123456/octo-repo@456789:environment:admin-${e}", "repo:octo-org@123456/old-repo@456789:environment:admin-${e}"]
              "token.actions.githubusercontent.com:repository_id"       = "456789"
              "token.actions.githubusercontent.com:repository_owner_id" = "123456"
            }
          }
        },
      ]
    } }
    error_message = "previous_repository を渡したとき、各 role の信頼条件が、sub だけを新旧2つの名前の値の配列にした1文になっていません。"
  }
}

# 公開 output の値は、この map の取り違えをそのまま受け継ぐ。
run "outputs_per_role" {
  command = apply

  assert {
    condition = output.role_arns == {
      plan            = "arn:aws:iam::123456789012:role/tabp-admin-ci-plan"
      apply           = "arn:aws:iam::123456789012:role/tabp-admin-ci-apply"
      apply_identity  = "arn:aws:iam::123456789012:role/tabp-admin-ci-apply-identity"
      unlock_identity = "arn:aws:iam::123456789012:role/tabp-admin-ci-unlock-identity"
      unlock          = "arn:aws:iam::123456789012:role/tabp-admin-ci-unlock"
      ops_plan        = "arn:aws:iam::123456789012:role/tabp-admin-ci-ops-plan"
      ops_apply       = "arn:aws:iam::123456789012:role/tabp-admin-ci-ops-apply"
      ops_verify      = "arn:aws:iam::123456789012:role/tabp-admin-ci-ops-verify"
    }
    error_message = "role_arns が、役割ごとにその役割の role の ARN を返していません。"
  }

  assert {
    condition = output.roles == {
      plan            = { name = "tabp-admin-ci-plan", environment = "admin-plan" }
      apply           = { name = "tabp-admin-ci-apply", environment = "admin-apply" }
      apply_identity  = { name = "tabp-admin-ci-apply-identity", environment = "admin-apply-identity" }
      unlock_identity = { name = "tabp-admin-ci-unlock-identity", environment = "admin-unlock-identity" }
      unlock          = { name = "tabp-admin-ci-unlock", environment = "admin-unlock" }
      ops_plan        = { name = "tabp-admin-ci-ops-plan", environment = "admin-ops-plan" }
      ops_apply       = { name = "tabp-admin-ci-ops-apply", environment = "admin-ops-apply" }
      ops_verify      = { name = "tabp-admin-ci-ops-verify", environment = "admin-ops-verify" }
    }
    error_message = "roles が、役割ごとの role 名と environment 名を返していません。"
  }

  assert {
    condition = output.role_policies == {
      plan            = aws_iam_role_policy.this["plan"].policy
      apply           = aws_iam_role_policy.this["apply"].policy
      apply_identity  = aws_iam_role_policy.apply_identity.policy
      unlock_identity = aws_iam_role_policy.this["unlock_identity"].policy
      unlock          = aws_iam_role_policy.this["unlock"].policy
      ops_plan        = aws_iam_role_policy.this["ops_plan"].policy
      ops_apply       = aws_iam_role_policy.this["ops_apply"].policy
      ops_verify      = aws_iam_role_policy.this["ops_verify"].policy
    }
    error_message = "role_policies が、役割ごとにその役割の inline policy を返していません。"
  }
}

# role_arns は Key Policy の Principal に渡る。role の置換で computed の arn が決まらない plan でも、Key Policy の
# 文書が決まるよう、role の名前から組む（plan.kms_key_policy の PLAN-KMS-09）。
run "role_arns_do_not_read_computed_arn" {
  command = plan

  override_resource {
    target = aws_iam_role.this["plan"]
    values = { arn = "arn:aws:iam::210987654321:role/computed" }
  }

  override_resource {
    target = aws_iam_role.apply_identity
    values = { arn = "arn:aws:iam::210987654321:role/computed" }
  }

  assert {
    condition     = output.role_arns["plan"] == "arn:aws:iam::123456789012:role/tabp-admin-ci-plan" && output.role_arns["apply_identity"] == "arn:aws:iam::123456789012:role/tabp-admin-ci-apply-identity"
    error_message = "role_arns が、role の名前ではなく computed の arn から組まれています。"
  }
}

run "oidc_provider_arn_does_not_read_computed_arn" {
  command = plan

  override_resource {
    target = aws_iam_openid_connect_provider.github
    values = { arn = "arn:aws:iam::210987654321:oidc-provider/computed" }
  }

  assert {
    condition     = output.oidc_provider_arn == "arn:aws:iam::123456789012:oidc-provider/token.actions.githubusercontent.com"
    error_message = "oidc_provider_arn が、issuer の URL ではなく computed の arn から組まれています。"
  }
}
