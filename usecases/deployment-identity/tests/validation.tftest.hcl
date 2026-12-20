mock_provider "aws" {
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
  project                      = "tabp"
  env                          = "admin"
  github                       = { owner = "octo-org", owner_id = "123456", repository = "octo-repo", repository_id = "456789" }
  state_bucket_arn             = "arn:aws:s3:::tabp-admin-tfstate-123456789012-ap-northeast-1-an"
  state_key_arn                = "arn:aws:kms:ap-northeast-1:123456789012:key/1234abcd-12ab-34cd-56ef-1234567890ab"
  output_key_arn               = "arn:aws:kms:ap-northeast-1:123456789012:key/5678abcd-12ab-34cd-56ef-1234567890ab"
  plan_output_bucket_arn       = "arn:aws:s3:::tabp-admin-tfplan-123456789012-ap-northeast-1-an"
  apply_output_bucket_arn      = "arn:aws:s3:::tabp-admin-tfapply-123456789012-ap-northeast-1-an"
  break_glass_arns             = ["arn:aws:iam::123456789012:user/break-glass/break-glass-1", "arn:aws:iam::123456789012:user/break-glass/break-glass-2", "arn:aws:iam::123456789012:group/break-glass/break-glass", "arn:aws:iam::123456789012:role/break-glass/tabp-break-glass"]
  bootstrap_read_role          = { name = "tabp-bootstrap-read", path = "/bootstrap/" }
  bootstrap_member_account_ids = { dev = "111111111111" }
  provision_service            = false
  organization = {
    id                       = "o-exampleorg"
    root_arn                 = "arn:aws:organizations::123456789012:root/o-exampleorg/r-ab12"
    management_account_arn   = "arn:aws:organizations::123456789012:account/o-exampleorg/123456789012"
    member_account_arns      = { dev = "arn:aws:organizations::123456789012:account/o-exampleorg/111111111111" }
    organizational_unit_arns = { NonProd = "arn:aws:organizations::123456789012:ou/o-exampleorg/ou-ab12-11111111" }
    policy_arns              = { deny-leave-and-close = "arn:aws:organizations::123456789012:policy/o-exampleorg/service_control_policy/p-11111111" }
    policy_types             = ["SERVICE_CONTROL_POLICY"]
  }
}

run "accepts_boundary_inputs" {
  command = plan

  variables {
    project                      = "abcdefghijklmnopqrstuvwxyz0123456"
    env                          = "log-archive"
    audit_evidence_sources       = { config_account_ids = ["111111111111", "123456789012", "222222222222", "333333333333", "444444444444", "555555555555"], guardduty_finding_account_ids = ["222222222222", "111111111111", "123456789012", "333333333333", "444444444444", "555555555555", "666666666666"] }
    organization                 = null
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
    github                       = { owner = "abbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbc", owner_id = "1", repository = "rrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrr", repository_id = "1" }
    state_bucket_arn             = "arn:aws-cn:s3:::tabp-log-archive-tfstate-123456789012-cn-north-1-an"
    plan_output_bucket_arn       = "arn:aws-cn:s3:::tabp-log-archive-tfplan-123456789012-cn-north-1-an"
    apply_output_bucket_arn      = "arn:aws-cn:s3:::tabp-log-archive-tfapply-123456789012-cn-north-1-an"
  }

  assert {
    condition     = module.github_oidc.roles.unlock_identity.name == "abcdefghijklmnopqrstuvwxyz0123456-log-archive-ci-unlock-identity"
    error_message = "project が33文字・env が log-archive・owner が39文字・repository が100文字の入力で、64文字の role 名が組まれていません。"
  }
}

# 入力 organization は、決定21 の境界（ID の形、policy の型、OU とメンバーの key、policy の件数）の中だけを受ける（deployment-identity/ADR-0201 決定21）。
# 実の組織の形（SCP の ID は8文字、ほかの型は10文字、自前の policy は16件）と、境界の最長（10文字の ID の RCP を24件）を受ける。
run "accepts_organization_real_shape" {
  command = plan

  variables {
    organization = {
      id                       = "o-exampleorg"
      root_arn                 = "arn:aws:organizations::123456789012:root/o-exampleorg/r-ab12"
      management_account_arn   = "arn:aws:organizations::123456789012:account/o-exampleorg/123456789012"
      member_account_arns      = { "dev" = "arn:aws:organizations::123456789012:account/o-exampleorg/000000000011", "stg" = "arn:aws:organizations::123456789012:account/o-exampleorg/000000000012", "prd" = "arn:aws:organizations::123456789012:account/o-exampleorg/000000000013", "security" = "arn:aws:organizations::123456789012:account/o-exampleorg/000000000015", "log-archive" = "arn:aws:organizations::123456789012:account/o-exampleorg/000000000016" }
      organizational_unit_arns = { Security = "arn:aws:organizations::123456789012:ou/o-exampleorg/ou-ab12-00000001", Workloads = "arn:aws:organizations::123456789012:ou/o-exampleorg/ou-ab12-00000002", Prod = "arn:aws:organizations::123456789012:ou/o-exampleorg/ou-ab12-00000005", NonProd = "arn:aws:organizations::123456789012:ou/o-exampleorg/ou-ab12-00000006" }
      policy_arns = merge(
        { for i in range(11) : format("scp%02d", i) => format("arn:aws:organizations::123456789012:policy/o-exampleorg/service_control_policy/p-%08d", i + 1) },
        { for i in range(2) : format("rcp%02d", i) => format("arn:aws:organizations::123456789012:policy/o-exampleorg/resource_control_policy/p-%010d", i + 1) },
        { ec2-defaults = "arn:aws:organizations::123456789012:policy/o-exampleorg/declarative_policy_ec2/p-0000000003", guardduty-enablement = "arn:aws:organizations::123456789012:policy/o-exampleorg/guardduty_policy/p-0000000004", inspector-scans = "arn:aws:organizations::123456789012:policy/o-exampleorg/inspector_policy/p-0000000005" },
      )
      policy_types = ["DECLARATIVE_POLICY_EC2", "GUARDDUTY_POLICY", "INSPECTOR_POLICY", "RESOURCE_CONTROL_POLICY", "SERVICE_CONTROL_POLICY"]
    }
  }
}

run "accepts_organization_boundary_shape" {
  command = plan

  variables {
    organization = {
      id                       = "o-exampleorg"
      root_arn                 = "arn:aws:organizations::123456789012:root/o-exampleorg/r-ab12"
      management_account_arn   = "arn:aws:organizations::123456789012:account/o-exampleorg/123456789012"
      member_account_arns      = { "dev" = "arn:aws:organizations::123456789012:account/o-exampleorg/000000000011", "stg" = "arn:aws:organizations::123456789012:account/o-exampleorg/000000000012", "prd" = "arn:aws:organizations::123456789012:account/o-exampleorg/000000000013", "security" = "arn:aws:organizations::123456789012:account/o-exampleorg/000000000015", "log-archive" = "arn:aws:organizations::123456789012:account/o-exampleorg/000000000016" }
      organizational_unit_arns = { Security = "arn:aws:organizations::123456789012:ou/o-exampleorg/ou-ab12-00000001", Workloads = "arn:aws:organizations::123456789012:ou/o-exampleorg/ou-ab12-00000002", Prod = "arn:aws:organizations::123456789012:ou/o-exampleorg/ou-ab12-00000005", NonProd = "arn:aws:organizations::123456789012:ou/o-exampleorg/ou-ab12-00000006" }
      policy_arns              = { for i in range(24) : format("p%02d", i) => format("arn:aws:organizations::123456789012:policy/o-exampleorg/resource_control_policy/p-%010d", i + 1) }
      policy_types             = ["DECLARATIVE_POLICY_EC2", "GUARDDUTY_POLICY", "INSPECTOR_POLICY", "RESOURCE_CONTROL_POLICY", "SERVICE_CONTROL_POLICY"]
    }
  }
}

run "rejects_organization_id_over_10_chars" {
  command = plan

  variables {
    organization = {
      id                       = "o-exampleorg0"
      root_arn                 = "arn:aws:organizations::123456789012:root/o-exampleorg0/r-ab12"
      management_account_arn   = "arn:aws:organizations::123456789012:account/o-exampleorg0/123456789012"
      member_account_arns      = { "dev" = "arn:aws:organizations::123456789012:account/o-exampleorg0/000000000011", "stg" = "arn:aws:organizations::123456789012:account/o-exampleorg0/000000000012", "prd" = "arn:aws:organizations::123456789012:account/o-exampleorg0/000000000013", "security" = "arn:aws:organizations::123456789012:account/o-exampleorg0/000000000015", "log-archive" = "arn:aws:organizations::123456789012:account/o-exampleorg0/000000000016" }
      organizational_unit_arns = { Security = "arn:aws:organizations::123456789012:ou/o-exampleorg0/ou-ab12-00000001", Workloads = "arn:aws:organizations::123456789012:ou/o-exampleorg0/ou-ab12-00000002", Prod = "arn:aws:organizations::123456789012:ou/o-exampleorg0/ou-ab12-00000005", NonProd = "arn:aws:organizations::123456789012:ou/o-exampleorg0/ou-ab12-00000006" }
      policy_arns              = { for i in range(24) : format("p%02d", i) => format("arn:aws:organizations::123456789012:policy/o-exampleorg0/resource_control_policy/p-%010d", i + 1) }
      policy_types             = ["DECLARATIVE_POLICY_EC2", "GUARDDUTY_POLICY", "INSPECTOR_POLICY", "RESOURCE_CONTROL_POLICY", "SERVICE_CONTROL_POLICY"]
    }
  }

  expect_failures = [var.organization]
}

run "rejects_organization_root_id_over_4_chars" {
  command = plan

  variables {
    organization = {
      id                       = "o-exampleorg"
      root_arn                 = "arn:aws:organizations::123456789012:root/o-exampleorg/r-ab123"
      management_account_arn   = "arn:aws:organizations::123456789012:account/o-exampleorg/123456789012"
      member_account_arns      = { "dev" = "arn:aws:organizations::123456789012:account/o-exampleorg/000000000011", "stg" = "arn:aws:organizations::123456789012:account/o-exampleorg/000000000012", "prd" = "arn:aws:organizations::123456789012:account/o-exampleorg/000000000013", "security" = "arn:aws:organizations::123456789012:account/o-exampleorg/000000000015", "log-archive" = "arn:aws:organizations::123456789012:account/o-exampleorg/000000000016" }
      organizational_unit_arns = { Security = "arn:aws:organizations::123456789012:ou/o-exampleorg/ou-ab12-00000001", Workloads = "arn:aws:organizations::123456789012:ou/o-exampleorg/ou-ab12-00000002", Prod = "arn:aws:organizations::123456789012:ou/o-exampleorg/ou-ab12-00000005", NonProd = "arn:aws:organizations::123456789012:ou/o-exampleorg/ou-ab12-00000006" }
      policy_arns              = { for i in range(24) : format("p%02d", i) => format("arn:aws:organizations::123456789012:policy/o-exampleorg/resource_control_policy/p-%010d", i + 1) }
      policy_types             = ["DECLARATIVE_POLICY_EC2", "GUARDDUTY_POLICY", "INSPECTOR_POLICY", "RESOURCE_CONTROL_POLICY", "SERVICE_CONTROL_POLICY"]
    }
  }

  expect_failures = [var.organization]
}

run "rejects_organization_ou_id_second_part_over_8_chars" {
  command = plan

  variables {
    organization = {
      id                       = "o-exampleorg"
      root_arn                 = "arn:aws:organizations::123456789012:root/o-exampleorg/r-ab12"
      management_account_arn   = "arn:aws:organizations::123456789012:account/o-exampleorg/123456789012"
      member_account_arns      = { "dev" = "arn:aws:organizations::123456789012:account/o-exampleorg/000000000011", "stg" = "arn:aws:organizations::123456789012:account/o-exampleorg/000000000012", "prd" = "arn:aws:organizations::123456789012:account/o-exampleorg/000000000013", "security" = "arn:aws:organizations::123456789012:account/o-exampleorg/000000000015", "log-archive" = "arn:aws:organizations::123456789012:account/o-exampleorg/000000000016" }
      organizational_unit_arns = { Security = "arn:aws:organizations::123456789012:ou/o-exampleorg/ou-ab12-00000001", Workloads = "arn:aws:organizations::123456789012:ou/o-exampleorg/ou-ab12-00000002", Prod = "arn:aws:organizations::123456789012:ou/o-exampleorg/ou-ab12-00000005", NonProd = "arn:aws:organizations::123456789012:ou/o-exampleorg/ou-ab12-000000009" }
      policy_arns              = { for i in range(24) : format("p%02d", i) => format("arn:aws:organizations::123456789012:policy/o-exampleorg/resource_control_policy/p-%010d", i + 1) }
      policy_types             = ["DECLARATIVE_POLICY_EC2", "GUARDDUTY_POLICY", "INSPECTOR_POLICY", "RESOURCE_CONTROL_POLICY", "SERVICE_CONTROL_POLICY"]
    }
  }

  expect_failures = [var.organization]
}

run "rejects_organization_ou_id_first_part_over_4_chars" {
  command = plan

  variables {
    organization = {
      id                       = "o-exampleorg"
      root_arn                 = "arn:aws:organizations::123456789012:root/o-exampleorg/r-ab12"
      management_account_arn   = "arn:aws:organizations::123456789012:account/o-exampleorg/123456789012"
      member_account_arns      = { "dev" = "arn:aws:organizations::123456789012:account/o-exampleorg/000000000011", "stg" = "arn:aws:organizations::123456789012:account/o-exampleorg/000000000012", "prd" = "arn:aws:organizations::123456789012:account/o-exampleorg/000000000013", "security" = "arn:aws:organizations::123456789012:account/o-exampleorg/000000000015", "log-archive" = "arn:aws:organizations::123456789012:account/o-exampleorg/000000000016" }
      organizational_unit_arns = { Security = "arn:aws:organizations::123456789012:ou/o-exampleorg/ou-ab12-00000001", Workloads = "arn:aws:organizations::123456789012:ou/o-exampleorg/ou-ab12-00000002", Prod = "arn:aws:organizations::123456789012:ou/o-exampleorg/ou-ab12-00000005", NonProd = "arn:aws:organizations::123456789012:ou/o-exampleorg/ou-ab123-00000006" }
      policy_arns              = { for i in range(24) : format("p%02d", i) => format("arn:aws:organizations::123456789012:policy/o-exampleorg/resource_control_policy/p-%010d", i + 1) }
      policy_types             = ["DECLARATIVE_POLICY_EC2", "GUARDDUTY_POLICY", "INSPECTOR_POLICY", "RESOURCE_CONTROL_POLICY", "SERVICE_CONTROL_POLICY"]
    }
  }

  expect_failures = [var.organization]
}

run "rejects_organization_policy_id_over_10_chars" {
  command = plan

  variables {
    organization = {
      id                       = "o-exampleorg"
      root_arn                 = "arn:aws:organizations::123456789012:root/o-exampleorg/r-ab12"
      management_account_arn   = "arn:aws:organizations::123456789012:account/o-exampleorg/123456789012"
      member_account_arns      = { "dev" = "arn:aws:organizations::123456789012:account/o-exampleorg/000000000011", "stg" = "arn:aws:organizations::123456789012:account/o-exampleorg/000000000012", "prd" = "arn:aws:organizations::123456789012:account/o-exampleorg/000000000013", "security" = "arn:aws:organizations::123456789012:account/o-exampleorg/000000000015", "log-archive" = "arn:aws:organizations::123456789012:account/o-exampleorg/000000000016" }
      organizational_unit_arns = { Security = "arn:aws:organizations::123456789012:ou/o-exampleorg/ou-ab12-00000001", Workloads = "arn:aws:organizations::123456789012:ou/o-exampleorg/ou-ab12-00000002", Prod = "arn:aws:organizations::123456789012:ou/o-exampleorg/ou-ab12-00000005", NonProd = "arn:aws:organizations::123456789012:ou/o-exampleorg/ou-ab12-00000006" }
      policy_arns              = merge({ for i in range(23) : format("p%02d", i) => format("arn:aws:organizations::123456789012:policy/o-exampleorg/resource_control_policy/p-%010d", i + 1) }, { bad = "arn:aws:organizations::123456789012:policy/o-exampleorg/service_control_policy/p-00000000001" })
      policy_types             = ["DECLARATIVE_POLICY_EC2", "GUARDDUTY_POLICY", "INSPECTOR_POLICY", "RESOURCE_CONTROL_POLICY", "SERVICE_CONTROL_POLICY"]
    }
  }

  expect_failures = [var.organization]
}

run "rejects_organization_policy_id_under_8_chars" {
  command = plan

  variables {
    organization = {
      id                       = "o-exampleorg"
      root_arn                 = "arn:aws:organizations::123456789012:root/o-exampleorg/r-ab12"
      management_account_arn   = "arn:aws:organizations::123456789012:account/o-exampleorg/123456789012"
      member_account_arns      = { "dev" = "arn:aws:organizations::123456789012:account/o-exampleorg/000000000011", "stg" = "arn:aws:organizations::123456789012:account/o-exampleorg/000000000012", "prd" = "arn:aws:organizations::123456789012:account/o-exampleorg/000000000013", "security" = "arn:aws:organizations::123456789012:account/o-exampleorg/000000000015", "log-archive" = "arn:aws:organizations::123456789012:account/o-exampleorg/000000000016" }
      organizational_unit_arns = { Security = "arn:aws:organizations::123456789012:ou/o-exampleorg/ou-ab12-00000001", Workloads = "arn:aws:organizations::123456789012:ou/o-exampleorg/ou-ab12-00000002", Prod = "arn:aws:organizations::123456789012:ou/o-exampleorg/ou-ab12-00000005", NonProd = "arn:aws:organizations::123456789012:ou/o-exampleorg/ou-ab12-00000006" }
      policy_arns              = merge({ for i in range(23) : format("p%02d", i) => format("arn:aws:organizations::123456789012:policy/o-exampleorg/resource_control_policy/p-%010d", i + 1) }, { bad = "arn:aws:organizations::123456789012:policy/o-exampleorg/service_control_policy/p-0000001" })
      policy_types             = ["DECLARATIVE_POLICY_EC2", "GUARDDUTY_POLICY", "INSPECTOR_POLICY", "RESOURCE_CONTROL_POLICY", "SERVICE_CONTROL_POLICY"]
    }
  }

  expect_failures = [var.organization]
}

run "rejects_organization_policy_of_other_type" {
  command = plan

  variables {
    organization = {
      id                       = "o-exampleorg"
      root_arn                 = "arn:aws:organizations::123456789012:root/o-exampleorg/r-ab12"
      management_account_arn   = "arn:aws:organizations::123456789012:account/o-exampleorg/123456789012"
      member_account_arns      = { "dev" = "arn:aws:organizations::123456789012:account/o-exampleorg/000000000011", "stg" = "arn:aws:organizations::123456789012:account/o-exampleorg/000000000012", "prd" = "arn:aws:organizations::123456789012:account/o-exampleorg/000000000013", "security" = "arn:aws:organizations::123456789012:account/o-exampleorg/000000000015", "log-archive" = "arn:aws:organizations::123456789012:account/o-exampleorg/000000000016" }
      organizational_unit_arns = { Security = "arn:aws:organizations::123456789012:ou/o-exampleorg/ou-ab12-00000001", Workloads = "arn:aws:organizations::123456789012:ou/o-exampleorg/ou-ab12-00000002", Prod = "arn:aws:organizations::123456789012:ou/o-exampleorg/ou-ab12-00000005", NonProd = "arn:aws:organizations::123456789012:ou/o-exampleorg/ou-ab12-00000006" }
      policy_arns              = merge({ for i in range(23) : format("p%02d", i) => format("arn:aws:organizations::123456789012:policy/o-exampleorg/resource_control_policy/p-%010d", i + 1) }, { bad = "arn:aws:organizations::123456789012:policy/o-exampleorg/tag_policy/p-00000001" })
      policy_types             = ["DECLARATIVE_POLICY_EC2", "GUARDDUTY_POLICY", "INSPECTOR_POLICY", "RESOURCE_CONTROL_POLICY", "SERVICE_CONTROL_POLICY"]
    }
  }

  expect_failures = [var.organization]
}

run "rejects_organization_policy_types_of_other_type" {
  command = plan

  variables {
    organization = {
      id                       = "o-exampleorg"
      root_arn                 = "arn:aws:organizations::123456789012:root/o-exampleorg/r-ab12"
      management_account_arn   = "arn:aws:organizations::123456789012:account/o-exampleorg/123456789012"
      member_account_arns      = { "dev" = "arn:aws:organizations::123456789012:account/o-exampleorg/000000000011", "stg" = "arn:aws:organizations::123456789012:account/o-exampleorg/000000000012", "prd" = "arn:aws:organizations::123456789012:account/o-exampleorg/000000000013", "security" = "arn:aws:organizations::123456789012:account/o-exampleorg/000000000015", "log-archive" = "arn:aws:organizations::123456789012:account/o-exampleorg/000000000016" }
      organizational_unit_arns = { Security = "arn:aws:organizations::123456789012:ou/o-exampleorg/ou-ab12-00000001", Workloads = "arn:aws:organizations::123456789012:ou/o-exampleorg/ou-ab12-00000002", Prod = "arn:aws:organizations::123456789012:ou/o-exampleorg/ou-ab12-00000005", NonProd = "arn:aws:organizations::123456789012:ou/o-exampleorg/ou-ab12-00000006" }
      policy_arns              = { for i in range(24) : format("p%02d", i) => format("arn:aws:organizations::123456789012:policy/o-exampleorg/resource_control_policy/p-%010d", i + 1) }
      policy_types             = ["SERVICE_CONTROL_POLICY", "TAG_POLICY"]
    }
  }

  expect_failures = [var.organization]
}

run "rejects_organization_fifth_ou" {
  command = plan

  variables {
    organization = {
      id                       = "o-exampleorg"
      root_arn                 = "arn:aws:organizations::123456789012:root/o-exampleorg/r-ab12"
      management_account_arn   = "arn:aws:organizations::123456789012:account/o-exampleorg/123456789012"
      member_account_arns      = { "dev" = "arn:aws:organizations::123456789012:account/o-exampleorg/000000000011", "stg" = "arn:aws:organizations::123456789012:account/o-exampleorg/000000000012", "prd" = "arn:aws:organizations::123456789012:account/o-exampleorg/000000000013", "security" = "arn:aws:organizations::123456789012:account/o-exampleorg/000000000015", "log-archive" = "arn:aws:organizations::123456789012:account/o-exampleorg/000000000016" }
      organizational_unit_arns = { Security = "arn:aws:organizations::123456789012:ou/o-exampleorg/ou-ab12-00000001", Workloads = "arn:aws:organizations::123456789012:ou/o-exampleorg/ou-ab12-00000002", Prod = "arn:aws:organizations::123456789012:ou/o-exampleorg/ou-ab12-00000005", NonProd = "arn:aws:organizations::123456789012:ou/o-exampleorg/ou-ab12-00000006", Extra = "arn:aws:organizations::123456789012:ou/o-exampleorg/ou-ab12-00000007" }
      policy_arns              = { for i in range(24) : format("p%02d", i) => format("arn:aws:organizations::123456789012:policy/o-exampleorg/resource_control_policy/p-%010d", i + 1) }
      policy_types             = ["DECLARATIVE_POLICY_EC2", "GUARDDUTY_POLICY", "INSPECTOR_POLICY", "RESOURCE_CONTROL_POLICY", "SERVICE_CONTROL_POLICY"]
    }
  }

  expect_failures = [var.organization]
}

run "rejects_organization_ou_of_other_name" {
  command = plan

  variables {
    organization = {
      id                       = "o-exampleorg"
      root_arn                 = "arn:aws:organizations::123456789012:root/o-exampleorg/r-ab12"
      management_account_arn   = "arn:aws:organizations::123456789012:account/o-exampleorg/123456789012"
      member_account_arns      = { "dev" = "arn:aws:organizations::123456789012:account/o-exampleorg/000000000011", "stg" = "arn:aws:organizations::123456789012:account/o-exampleorg/000000000012", "prd" = "arn:aws:organizations::123456789012:account/o-exampleorg/000000000013", "security" = "arn:aws:organizations::123456789012:account/o-exampleorg/000000000015", "log-archive" = "arn:aws:organizations::123456789012:account/o-exampleorg/000000000016" }
      organizational_unit_arns = { Security = "arn:aws:organizations::123456789012:ou/o-exampleorg/ou-ab12-00000001", Workloads = "arn:aws:organizations::123456789012:ou/o-exampleorg/ou-ab12-00000002", Prod = "arn:aws:organizations::123456789012:ou/o-exampleorg/ou-ab12-00000005", Extra = "arn:aws:organizations::123456789012:ou/o-exampleorg/ou-ab12-00000006" }
      policy_arns              = { for i in range(24) : format("p%02d", i) => format("arn:aws:organizations::123456789012:policy/o-exampleorg/resource_control_policy/p-%010d", i + 1) }
      policy_types             = ["DECLARATIVE_POLICY_EC2", "GUARDDUTY_POLICY", "INSPECTOR_POLICY", "RESOURCE_CONTROL_POLICY", "SERVICE_CONTROL_POLICY"]
    }
  }

  expect_failures = [var.organization]
}

run "rejects_organization_member_of_other_env" {
  command = plan

  variables {
    organization = {
      id                       = "o-exampleorg"
      root_arn                 = "arn:aws:organizations::123456789012:root/o-exampleorg/r-ab12"
      management_account_arn   = "arn:aws:organizations::123456789012:account/o-exampleorg/123456789012"
      member_account_arns      = { "dev" = "arn:aws:organizations::123456789012:account/o-exampleorg/000000000011", "stg" = "arn:aws:organizations::123456789012:account/o-exampleorg/000000000012", "prd" = "arn:aws:organizations::123456789012:account/o-exampleorg/000000000013", "security" = "arn:aws:organizations::123456789012:account/o-exampleorg/000000000015", "other" = "arn:aws:organizations::123456789012:account/o-exampleorg/000000000016" }
      organizational_unit_arns = { Security = "arn:aws:organizations::123456789012:ou/o-exampleorg/ou-ab12-00000001", Workloads = "arn:aws:organizations::123456789012:ou/o-exampleorg/ou-ab12-00000002", Prod = "arn:aws:organizations::123456789012:ou/o-exampleorg/ou-ab12-00000005", NonProd = "arn:aws:organizations::123456789012:ou/o-exampleorg/ou-ab12-00000006" }
      policy_arns              = { for i in range(24) : format("p%02d", i) => format("arn:aws:organizations::123456789012:policy/o-exampleorg/resource_control_policy/p-%010d", i + 1) }
      policy_types             = ["DECLARATIVE_POLICY_EC2", "GUARDDUTY_POLICY", "INSPECTOR_POLICY", "RESOURCE_CONTROL_POLICY", "SERVICE_CONTROL_POLICY"]
    }
  }

  expect_failures = [var.organization]
}

# 外した sandbox のアカウントを、メンバーとして受けない。
run "rejects_organization_retired_sandbox_member" {
  command = plan

  variables {
    organization = {
      id                       = "o-exampleorg"
      root_arn                 = "arn:aws:organizations::123456789012:root/o-exampleorg/r-ab12"
      management_account_arn   = "arn:aws:organizations::123456789012:account/o-exampleorg/123456789012"
      member_account_arns      = { "dev" = "arn:aws:organizations::123456789012:account/o-exampleorg/000000000011", "stg" = "arn:aws:organizations::123456789012:account/o-exampleorg/000000000012", "prd" = "arn:aws:organizations::123456789012:account/o-exampleorg/000000000013", "security" = "arn:aws:organizations::123456789012:account/o-exampleorg/000000000015", "log-archive" = "arn:aws:organizations::123456789012:account/o-exampleorg/000000000016", "sandbox" = "arn:aws:organizations::123456789012:account/o-exampleorg/000000000014" }
      organizational_unit_arns = { Security = "arn:aws:organizations::123456789012:ou/o-exampleorg/ou-ab12-00000001", Workloads = "arn:aws:organizations::123456789012:ou/o-exampleorg/ou-ab12-00000002", Prod = "arn:aws:organizations::123456789012:ou/o-exampleorg/ou-ab12-00000005", NonProd = "arn:aws:organizations::123456789012:ou/o-exampleorg/ou-ab12-00000006" }
      policy_arns              = { for i in range(24) : format("p%02d", i) => format("arn:aws:organizations::123456789012:policy/o-exampleorg/resource_control_policy/p-%010d", i + 1) }
      policy_types             = ["DECLARATIVE_POLICY_EC2", "GUARDDUTY_POLICY", "INSPECTOR_POLICY", "RESOURCE_CONTROL_POLICY", "SERVICE_CONTROL_POLICY"]
    }
  }

  expect_failures = [var.organization]
}

# 外した Sandbox・PolicyStaging の OU を受けない。
run "rejects_organization_retired_ou" {
  command = plan

  variables {
    organization = {
      id                       = "o-exampleorg"
      root_arn                 = "arn:aws:organizations::123456789012:root/o-exampleorg/r-ab12"
      management_account_arn   = "arn:aws:organizations::123456789012:account/o-exampleorg/123456789012"
      member_account_arns      = { "dev" = "arn:aws:organizations::123456789012:account/o-exampleorg/000000000011", "stg" = "arn:aws:organizations::123456789012:account/o-exampleorg/000000000012", "prd" = "arn:aws:organizations::123456789012:account/o-exampleorg/000000000013", "security" = "arn:aws:organizations::123456789012:account/o-exampleorg/000000000015", "log-archive" = "arn:aws:organizations::123456789012:account/o-exampleorg/000000000016" }
      organizational_unit_arns = { Security = "arn:aws:organizations::123456789012:ou/o-exampleorg/ou-ab12-00000001", Workloads = "arn:aws:organizations::123456789012:ou/o-exampleorg/ou-ab12-00000002", Prod = "arn:aws:organizations::123456789012:ou/o-exampleorg/ou-ab12-00000005", NonProd = "arn:aws:organizations::123456789012:ou/o-exampleorg/ou-ab12-00000006", Sandbox = "arn:aws:organizations::123456789012:ou/o-exampleorg/ou-ab12-00000003" }
      policy_arns              = { for i in range(24) : format("p%02d", i) => format("arn:aws:organizations::123456789012:policy/o-exampleorg/resource_control_policy/p-%010d", i + 1) }
      policy_types             = ["DECLARATIVE_POLICY_EC2", "GUARDDUTY_POLICY", "INSPECTOR_POLICY", "RESOURCE_CONTROL_POLICY", "SERVICE_CONTROL_POLICY"]
    }
  }

  expect_failures = [var.organization]
}

run "rejects_organization_retired_policy_staging_ou" {
  command = plan

  variables {
    organization = {
      id                       = "o-exampleorg"
      root_arn                 = "arn:aws:organizations::123456789012:root/o-exampleorg/r-ab12"
      management_account_arn   = "arn:aws:organizations::123456789012:account/o-exampleorg/123456789012"
      member_account_arns      = { "dev" = "arn:aws:organizations::123456789012:account/o-exampleorg/000000000011", "stg" = "arn:aws:organizations::123456789012:account/o-exampleorg/000000000012", "prd" = "arn:aws:organizations::123456789012:account/o-exampleorg/000000000013", "security" = "arn:aws:organizations::123456789012:account/o-exampleorg/000000000015", "log-archive" = "arn:aws:organizations::123456789012:account/o-exampleorg/000000000016" }
      organizational_unit_arns = { Security = "arn:aws:organizations::123456789012:ou/o-exampleorg/ou-ab12-00000001", Workloads = "arn:aws:organizations::123456789012:ou/o-exampleorg/ou-ab12-00000002", Prod = "arn:aws:organizations::123456789012:ou/o-exampleorg/ou-ab12-00000005", NonProd = "arn:aws:organizations::123456789012:ou/o-exampleorg/ou-ab12-00000006", PolicyStaging = "arn:aws:organizations::123456789012:ou/o-exampleorg/ou-ab12-00000003" }
      policy_arns              = { for i in range(24) : format("p%02d", i) => format("arn:aws:organizations::123456789012:policy/o-exampleorg/resource_control_policy/p-%010d", i + 1) }
      policy_types             = ["DECLARATIVE_POLICY_EC2", "GUARDDUTY_POLICY", "INSPECTOR_POLICY", "RESOURCE_CONTROL_POLICY", "SERVICE_CONTROL_POLICY"]
    }
  }

  expect_failures = [var.organization]
}

run "rejects_organization_25_policies" {
  command = plan

  variables {
    organization = {
      id                       = "o-exampleorg"
      root_arn                 = "arn:aws:organizations::123456789012:root/o-exampleorg/r-ab12"
      management_account_arn   = "arn:aws:organizations::123456789012:account/o-exampleorg/123456789012"
      member_account_arns      = { "dev" = "arn:aws:organizations::123456789012:account/o-exampleorg/000000000011", "stg" = "arn:aws:organizations::123456789012:account/o-exampleorg/000000000012", "prd" = "arn:aws:organizations::123456789012:account/o-exampleorg/000000000013", "security" = "arn:aws:organizations::123456789012:account/o-exampleorg/000000000015", "log-archive" = "arn:aws:organizations::123456789012:account/o-exampleorg/000000000016" }
      organizational_unit_arns = { Security = "arn:aws:organizations::123456789012:ou/o-exampleorg/ou-ab12-00000001", Workloads = "arn:aws:organizations::123456789012:ou/o-exampleorg/ou-ab12-00000002", Prod = "arn:aws:organizations::123456789012:ou/o-exampleorg/ou-ab12-00000005", NonProd = "arn:aws:organizations::123456789012:ou/o-exampleorg/ou-ab12-00000006" }
      policy_arns              = { for i in range(25) : format("p%02d", i) => format("arn:aws:organizations::123456789012:policy/o-exampleorg/resource_control_policy/p-%010d", i + 1) }
      policy_types             = ["DECLARATIVE_POLICY_EC2", "GUARDDUTY_POLICY", "INSPECTOR_POLICY", "RESOURCE_CONTROL_POLICY", "SERVICE_CONTROL_POLICY"]
    }
  }

  expect_failures = [var.organization]
}

run "rejects_organization_outside_admin" {
  command = plan

  variables {
    env                          = "dev"
    image_registry_repositories  = ["app"]
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
  }

  expect_failures = [var.organization]
}

run "rejects_missing_organization_in_admin" {
  command = plan

  variables {
    organization = null
  }

  expect_failures = [var.organization]
}

# OU の ARN だけ別の管理アカウント。
run "rejects_organization_other_management_account" {
  command = plan

  variables {
    organization = {
      id                       = "o-exampleorg"
      root_arn                 = "arn:aws:organizations::123456789012:root/o-exampleorg/r-ab12"
      management_account_arn   = "arn:aws:organizations::123456789012:account/o-exampleorg/123456789012"
      member_account_arns      = { dev = "arn:aws:organizations::123456789012:account/o-exampleorg/111111111111" }
      organizational_unit_arns = { NonProd = "arn:aws:organizations::999999999999:ou/o-exampleorg/ou-ab12-11111111" }
      policy_arns              = { deny-leave-and-close = "arn:aws:organizations::123456789012:policy/o-exampleorg/service_control_policy/p-11111111" }
      policy_types             = ["SERVICE_CONTROL_POLICY"]
    }
  }

  expect_failures = [var.organization]
}

# メンバーの ARN だけ別の partition。
run "rejects_organization_other_partition" {
  command = plan

  variables {
    organization = {
      id                       = "o-exampleorg"
      root_arn                 = "arn:aws:organizations::123456789012:root/o-exampleorg/r-ab12"
      management_account_arn   = "arn:aws:organizations::123456789012:account/o-exampleorg/123456789012"
      member_account_arns      = { dev = "arn:aws-cn:organizations::123456789012:account/o-exampleorg/111111111111" }
      organizational_unit_arns = { NonProd = "arn:aws:organizations::123456789012:ou/o-exampleorg/ou-ab12-11111111" }
      policy_arns              = { deny-leave-and-close = "arn:aws:organizations::123456789012:policy/o-exampleorg/service_control_policy/p-11111111" }
      policy_types             = ["SERVICE_CONTROL_POLICY"]
    }
  }

  expect_failures = [var.organization]
}

# policy の ARN だけ別の組織 ID。
run "rejects_organization_other_organization" {
  command = plan

  variables {
    organization = {
      id                       = "o-exampleorg"
      root_arn                 = "arn:aws:organizations::123456789012:root/o-exampleorg/r-ab12"
      management_account_arn   = "arn:aws:organizations::123456789012:account/o-exampleorg/123456789012"
      member_account_arns      = { dev = "arn:aws:organizations::123456789012:account/o-exampleorg/111111111111" }
      organizational_unit_arns = { NonProd = "arn:aws:organizations::123456789012:ou/o-exampleorg/ou-ab12-11111111" }
      policy_arns              = { deny-leave-and-close = "arn:aws:organizations::123456789012:policy/o-otherorg22/service_control_policy/p-11111111" }
      policy_types             = ["SERVICE_CONTROL_POLICY"]
    }
  }

  expect_failures = [var.organization]
}

# 管理アカウントの ARN の末尾が、アカウントの欄と違う。
run "rejects_management_account_arn_other_target" {
  command = plan

  variables {
    organization = {
      id                       = "o-exampleorg"
      root_arn                 = "arn:aws:organizations::123456789012:root/o-exampleorg/r-ab12"
      management_account_arn   = "arn:aws:organizations::123456789012:account/o-exampleorg/111111111111"
      member_account_arns      = { dev = "arn:aws:organizations::123456789012:account/o-exampleorg/111111111111" }
      organizational_unit_arns = { NonProd = "arn:aws:organizations::123456789012:ou/o-exampleorg/ou-ab12-11111111" }
      policy_arns              = { deny-leave-and-close = "arn:aws:organizations::123456789012:policy/o-exampleorg/service_control_policy/p-11111111" }
      policy_types             = ["SERVICE_CONTROL_POLICY"]
    }
  }

  expect_failures = [var.organization]
}

# OU の欄に Root の ARN。
run "rejects_organization_root_as_ou" {
  command = plan

  variables {
    organization = {
      id                       = "o-exampleorg"
      root_arn                 = "arn:aws:organizations::123456789012:root/o-exampleorg/r-ab12"
      management_account_arn   = "arn:aws:organizations::123456789012:account/o-exampleorg/123456789012"
      member_account_arns      = { dev = "arn:aws:organizations::123456789012:account/o-exampleorg/111111111111" }
      organizational_unit_arns = { NonProd = "arn:aws:organizations::123456789012:root/o-exampleorg/r-ab12" }
      policy_arns              = { deny-leave-and-close = "arn:aws:organizations::123456789012:policy/o-exampleorg/service_control_policy/p-11111111" }
      policy_types             = ["SERVICE_CONTROL_POLICY"]
    }
  }

  expect_failures = [var.organization]
}

run "accepts_dev" {
  command = plan

  variables {
    env                          = "dev"
    image_registry_repositories  = ["app"]
    organization                 = null
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
  }
}

run "accepts_stg" {
  command = plan

  variables {
    env                          = "stg"
    image_registry_repositories  = ["app"]
    organization                 = null
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
  }
}

run "accepts_prd" {
  command = plan

  variables {
    env                          = "prd"
    image_registry_repositories  = ["app"]
    organization                 = null
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
  }
}

# image_registry_repositories は公開入力の上限の24件・20文字まで受け、25件を拒む（deployment-identity/ADR-0201 決定17）。
run "accepts_24_image_registry_repositories_of_20_chars" {
  command = plan

  variables {
    env                          = "dev"
    image_registry_repositories  = [for i in range(24) : format("repository-name-%04d", i)]
    organization                 = null
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
  }
}

run "rejects_25_image_registry_repositories" {
  command = plan

  variables {
    env                          = "dev"
    image_registry_repositories  = [for i in range(25) : format("repository-name-%04d", i)]
    organization                 = null
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
  }

  expect_failures = [var.image_registry_repositories]
}

# ops_topic_deletions は自分の env の接頭辞の Topic の名前だけを受け、ops-apply の role に渡す（deployment-identity/ADR-0201 決定24）。
run "accepts_ops_topic_deletions" {
  command = plan

  variables {
    env                          = "dev"
    organization                 = null
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
    ops_topic_deletions          = ["tabp-dev-ops-accept"]
  }

  assert {
    condition     = one([for s in jsondecode(module.github_oidc.role_policies["ops_apply"]).Statement : s.Resource if s.Sid == "DeleteMigrationTopics"]) == ["arn:aws:sns:ap-northeast-1:123456789012:tabp-dev-ops-accept"]
    error_message = "ops_topic_deletions が、ops-apply の role の Topic の削除の文に渡りません。"
  }
}

run "rejects_ops_topic_deletions_of_other_env" {
  command = plan

  variables {
    env                          = "dev"
    organization                 = null
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
    ops_topic_deletions          = ["tabp-stg-ops-accept"]
  }

  expect_failures = [var.ops_topic_deletions]
}

run "rejects_ops_topic_deletions_with_wildcard" {
  command = plan

  variables {
    env                          = "dev"
    organization                 = null
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
    ops_topic_deletions          = ["tabp-dev-*"]
  }

  expect_failures = [var.ops_topic_deletions]
}

run "accepts_10_ops_topic_deletions_of_256_chars" {
  command = plan

  variables {
    env                          = "dev"
    organization                 = null
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
    ops_topic_deletions          = [for i in range(10) : format("tabp-dev-%0247d", i)]
  }
}

run "rejects_11_ops_topic_deletions" {
  command = plan

  variables {
    env                          = "dev"
    organization                 = null
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
    ops_topic_deletions          = [for i in range(11) : "tabp-dev-ops-${i}"]
  }

  expect_failures = [var.ops_topic_deletions]
}

run "rejects_257_char_ops_topic_deletion" {
  command = plan

  variables {
    env                          = "dev"
    organization                 = null
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
    ops_topic_deletions          = [format("tabp-dev-%0248d", 0)]
  }

  expect_failures = [var.ops_topic_deletions]
}

run "rejects_duplicate_ops_topic_deletions" {
  command = plan

  variables {
    env                          = "dev"
    organization                 = null
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
    ops_topic_deletions          = ["tabp-dev-ops-accept", "tabp-dev-ops-accept"]
  }

  expect_failures = [var.ops_topic_deletions]
}

run "rejects_ops_topic_deletions_without_suffix" {
  command = plan

  variables {
    env                          = "dev"
    organization                 = null
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
    ops_topic_deletions          = ["tabp-dev-"]
  }

  expect_failures = [var.ops_topic_deletions]
}

run "rejects_ops_topic_deletions_under_managed_topic" {
  command = plan

  variables {
    env                          = "dev"
    organization                 = null
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
    ops_topic_deletions          = ["tabp-dev-ops-notification"]
  }

  expect_failures = [var.ops_topic_deletions]
}

run "rejects_ops_topic_deletions_prefixing_managed_topic" {
  command = plan

  variables {
    env                          = "dev"
    organization                 = null
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
    ops_topic_deletions          = ["tabp-dev-ops-noti"]
  }

  expect_failures = [var.ops_topic_deletions]
}

run "rejects_ops_topic_deletions_extending_managed_topic" {
  command = plan

  variables {
    env                          = "dev"
    organization                 = null
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
    ops_topic_deletions          = ["tabp-dev-ops-notification-x"]
  }

  expect_failures = [var.ops_topic_deletions]
}

run "accepts_ops_topic_deletions_near_managed_topic" {
  command = plan

  variables {
    env                          = "dev"
    organization                 = null
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
    ops_topic_deletions          = ["tabp-dev-ops-notif-x"]
  }
}

run "rejects_project_over_33_chars" {
  command = plan

  variables {
    project = "abcdefghijklmnopqrstuvwxyz01234567"
  }

  expect_failures = [var.project]
}

run "rejects_owner_over_39_chars" {
  command = plan

  variables {
    github = { owner = "abbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbcd", owner_id = "123456", repository = "octo-repo", repository_id = "456789" }
  }

  expect_failures = [var.github]
}

run "rejects_repository_over_100_chars" {
  command = plan

  variables {
    github = { owner = "octo-org", owner_id = "123456", repository = "rrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrr", repository_id = "456789" }
  }

  expect_failures = [var.github]
}

run "rejects_wildcard_in_repository" {
  command = plan

  variables {
    github = { owner = "octo-org", owner_id = "123456", repository = "octo-*", repository_id = "456789" }
  }

  expect_failures = [var.github]
}

run "accepts_previous_repository" {
  command = plan

  variables {
    github = { owner = "octo-org", owner_id = "123456", repository = "octo-repo", repository_id = "456789", previous_repository = "old.repo_1" }
  }
}

run "rejects_empty_previous_repository" {
  command = plan

  variables {
    github = { owner = "octo-org", owner_id = "123456", repository = "octo-repo", repository_id = "456789", previous_repository = "" }
  }

  expect_failures = [var.github]
}

run "rejects_previous_repository_same_as_repository" {
  command = plan

  variables {
    github = { owner = "octo-org", owner_id = "123456", repository = "octo-repo", repository_id = "456789", previous_repository = "octo-repo" }
  }

  expect_failures = [var.github]
}

run "rejects_wildcard_in_previous_repository" {
  command = plan

  variables {
    github = { owner = "octo-org", owner_id = "123456", repository = "octo-repo", repository_id = "456789", previous_repository = "octo-*" }
  }

  expect_failures = [var.github]
}

run "rejects_previous_repository_over_100_chars" {
  command = plan

  variables {
    github = { owner = "octo-org", owner_id = "123456", repository = "octo-repo", repository_id = "456789", previous_repository = "rrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrrr" }
  }

  expect_failures = [var.github]
}

run "rejects_colon_in_owner" {
  command = plan

  variables {
    github = { owner = "octo:org", owner_id = "123456", repository = "octo-repo", repository_id = "456789" }
  }

  expect_failures = [var.github]
}

run "rejects_slash_in_repository" {
  command = plan

  variables {
    github = { owner = "octo-org", owner_id = "123456", repository = "octo/repo", repository_id = "456789" }
  }

  expect_failures = [var.github]
}

run "rejects_at_sign_in_owner" {
  command = plan

  variables {
    github = { owner = "octo@org", owner_id = "123456", repository = "octo-repo", repository_id = "456789" }
  }

  expect_failures = [var.github]
}

run "rejects_trailing_hyphen_in_owner" {
  command = plan

  variables {
    github = { owner = "octo-", owner_id = "123456", repository = "octo-repo", repository_id = "456789" }
  }

  expect_failures = [var.github]
}

run "rejects_empty_owner" {
  command = plan

  variables {
    github = { owner = "", owner_id = "123456", repository = "octo-repo", repository_id = "456789" }
  }

  expect_failures = [var.github]
}

run "rejects_leading_zero_repository_id" {
  command = plan

  variables {
    github = { owner = "octo-org", owner_id = "123456", repository = "octo-repo", repository_id = "0456789" }
  }

  expect_failures = [var.github]
}

run "rejects_non_s3_arn" {
  command = plan

  variables {
    state_bucket_arn = "arn:aws:iam::123456789012:role/x"
  }

  expect_failures = [var.state_bucket_arn]
}

run "rejects_trailing_slash_in_bucket_arn" {
  command = plan

  variables {
    state_bucket_arn = "arn:aws:s3:::tabp-admin-tfstate-123456789012-ap-northeast-1-an/"
  }

  expect_failures = [var.state_bucket_arn]
}

run "rejects_non_s3_plan_output_arn" {
  command = plan

  variables {
    plan_output_bucket_arn = "arn:aws:iam::123456789012:role/x"
  }

  expect_failures = [var.plan_output_bucket_arn]
}

run "rejects_object_arn_as_plan_output_bucket" {
  command = plan

  variables {
    plan_output_bucket_arn = "arn:aws:s3:::tabp-admin-tfplan-123456789012-ap-northeast-1-an/pr/*"
  }

  expect_failures = [var.plan_output_bucket_arn]
}

run "rejects_non_s3_apply_output_arn" {
  command = plan

  variables {
    apply_output_bucket_arn = "arn:aws:iam::123456789012:role/x"
  }

  expect_failures = [var.apply_output_bucket_arn]
}

run "rejects_object_arn_as_apply_output_bucket" {
  command = plan

  variables {
    apply_output_bucket_arn = "arn:aws:s3:::tabp-admin-tfapply-123456789012-ap-northeast-1-an/*"
  }

  expect_failures = [var.apply_output_bucket_arn]
}

# 名前を他のアカウントが先に作れる global の namespace の Bucket に、書き込みと作成の権限を与えない。
run "rejects_global_namespace_plan_output_bucket" {
  command = plan

  variables {
    plan_output_bucket_arn = "arn:aws:s3:::tabp-admin-tfplan"
  }

  expect_failures = [var.plan_output_bucket_arn]
}

run "rejects_global_namespace_apply_output_bucket" {
  command = plan

  variables {
    apply_output_bucket_arn = "arn:aws:s3:::tabp-admin-tfapply"
  }

  expect_failures = [var.apply_output_bucket_arn]
}

run "rejects_empty_apply_output_bucket_arn" {
  command = plan

  variables {
    apply_output_bucket_arn = ""
  }

  expect_failures = [var.apply_output_bucket_arn]
}

run "rejects_apply_output_bucket_account_11_digits" {
  command = plan

  variables {
    apply_output_bucket_arn = "arn:aws:s3:::tabp-admin-tfapply-12345678901-ap-northeast-1-an"
  }

  expect_failures = [var.apply_output_bucket_arn]
}

run "rejects_apply_output_bucket_account_13_digits" {
  command = plan

  variables {
    apply_output_bucket_arn = "arn:aws:s3:::tabp-admin-tfapply-1234567890123-ap-northeast-1-an"
  }

  expect_failures = [var.apply_output_bucket_arn]
}

run "rejects_an_suffix_without_account_and_region" {
  command = plan

  variables {
    apply_output_bucket_arn = "arn:aws:s3:::tabp-admin-tfapply-an"
  }

  expect_failures = [var.apply_output_bucket_arn]
}

run "rejects_wildcard_in_owner" {
  command = plan

  variables {
    github = { owner = "octo-*", owner_id = "123456", repository = "octo-repo", repository_id = "456789" }
  }

  expect_failures = [var.github]
}

run "rejects_colon_in_repository" {
  command = plan

  variables {
    github = { owner = "octo-org", owner_id = "123456", repository = "octo:repo", repository_id = "456789" }
  }

  expect_failures = [var.github]
}

run "rejects_question_mark_in_repository" {
  command = plan

  variables {
    github = { owner = "octo-org", owner_id = "123456", repository = "octo?repo", repository_id = "456789" }
  }

  expect_failures = [var.github]
}

run "rejects_non_numeric_owner_id" {
  command = plan

  variables {
    github = { owner = "octo-org", owner_id = "octo-org", repository = "octo-repo", repository_id = "456789" }
  }

  expect_failures = [var.github]
}

run "rejects_empty_repository_id" {
  command = plan

  variables {
    github = { owner = "octo-org", owner_id = "123456", repository = "octo-repo", repository_id = "" }
  }

  expect_failures = [var.github]
}

run "rejects_leading_zero_id" {
  command = plan

  variables {
    github = { owner = "octo-org", owner_id = "0123456", repository = "octo-repo", repository_id = "456789" }
  }

  expect_failures = [var.github]
}

run "rejects_bucket_object_arn" {
  command = plan

  variables {
    state_bucket_arn = "arn:aws:s3:::tabp-admin-tfstate-123456789012-ap-northeast-1-an/*"
  }

  expect_failures = [var.state_bucket_arn]
}

run "accepts_security" {
  command = plan

  variables {
    env                          = "security"
    organization_id              = "o-abcdefghij"
    organization                 = null
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
    management_account_id        = "444444444444"
  }

  assert {
    condition     = module.github_oidc.roles.apply_identity == { name = "tabp-security-ci-apply-identity", environment = "security-apply-identity" }
    error_message = "env が security の role と environment の名前になっていません。"
  }
}

run "accepts_log_archive" {
  command = plan

  variables {
    env                          = "log-archive"
    audit_evidence_sources       = { config_account_ids = ["111111111111", "123456789012", "222222222222", "333333333333", "444444444444", "555555555555"], guardduty_finding_account_ids = ["222222222222", "111111111111", "123456789012", "333333333333", "444444444444", "555555555555", "666666666666"] }
    organization                 = null
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
  }

  assert {
    condition     = module.github_oidc.roles.apply_identity == { name = "tabp-log-archive-ci-apply-identity", environment = "log-archive-apply-identity" }
    error_message = "env が log-archive の role と environment の名前になっていません。"
  }
}

run "accepts_break_glass_names_at_iam_limit" {
  command = plan

  variables {
    break_glass_arns = [
      format("arn:aws:iam::123456789012:user/break-glass/%064d", 1),
      format("arn:aws:iam::123456789012:user/break-glass/%064d", 2),
      format("arn:aws:iam::123456789012:group/break-glass/%0128d", 3),
      format("arn:aws:iam::123456789012:role/break-glass/r%063d", 4),
    ]
  }
}

run "rejects_break_glass_user_name_over_64" {
  command = plan

  variables {
    break_glass_arns = [format("arn:aws:iam::123456789012:user/break-glass/%065d", 1)]
  }

  expect_failures = [var.break_glass_arns]
}

run "rejects_break_glass_role_name_over_64" {
  command = plan

  variables {
    break_glass_arns = [format("arn:aws:iam::123456789012:role/break-glass/%065d", 1)]
  }

  expect_failures = [var.break_glass_arns]
}

run "rejects_break_glass_group_name_over_128" {
  command = plan

  variables {
    break_glass_arns = [format("arn:aws:iam::123456789012:group/break-glass/%0129d", 1)]
  }

  expect_failures = [var.break_glass_arns]
}

run "rejects_five_break_glass_arns" {
  command = plan

  variables {
    break_glass_arns = [
      "arn:aws:iam::123456789012:user/break-glass/break-glass-1",
      "arn:aws:iam::123456789012:user/break-glass/break-glass-2",
      "arn:aws:iam::123456789012:user/break-glass/break-glass-3",
      "arn:aws:iam::123456789012:group/break-glass/break-glass",
      "arn:aws:iam::123456789012:role/break-glass/tabp-break-glass",
    ]
  }

  expect_failures = [var.break_glass_arns]
}

run "rejects_valid_and_invalid_break_glass_arns_mixed" {
  command = plan

  variables {
    break_glass_arns = [
      "arn:aws:iam::123456789012:user/break-glass/break-glass-1",
      "arn:aws:iam::123456789012:group/break-glass/break-glass",
      "arn:aws:iam::123456789012:role/tabp-break-glass",
    ]
  }

  expect_failures = [var.break_glass_arns]
}

run "rejects_iam_policy_arn_as_break_glass" {
  command = plan

  variables {
    break_glass_arns = ["arn:aws:iam::123456789012:policy/break-glass/break-glass"]
  }

  expect_failures = [var.break_glass_arns]
}

run "rejects_empty_break_glass_arns" {
  command = plan

  variables {
    break_glass_arns = []
  }

  expect_failures = [var.break_glass_arns]
}

run "rejects_break_glass_arn_outside_path" {
  command = plan

  variables {
    break_glass_arns = ["arn:aws:iam::123456789012:role/tabp-break-glass"]
  }

  expect_failures = [var.break_glass_arns]
}

run "rejects_non_iam_break_glass_arn" {
  command = plan

  variables {
    break_glass_arns = ["arn:aws:s3:::break-glass/break-glass"]
  }

  expect_failures = [var.break_glass_arns]
}

run "rejects_wildcard_in_break_glass_arn" {
  command = plan

  variables {
    break_glass_arns = ["arn:aws:iam::123456789012:user/break-glass/*"]
  }

  expect_failures = [var.break_glass_arns]
}

run "rejects_unknown_env" {
  command = plan

  variables {
    env          = "production"
    organization = null
  }

  expect_failures = [var.env]
}

run "rejects_sandbox_env" {
  command = plan

  variables {
    env          = "sandbox"
    organization = null
  }

  expect_failures = [var.env]
}

run "rejects_hyphen_in_project" {
  command = plan

  variables {
    project = "tabp-x"
  }

  expect_failures = [var.project]
}

run "accepts_key_arn_in_other_partition" {
  command = plan

  variables {
    organization = {
      id                       = "o-exampleorg"
      root_arn                 = "arn:aws-us-gov:organizations::123456789012:root/o-exampleorg/r-ab12"
      management_account_arn   = "arn:aws-us-gov:organizations::123456789012:account/o-exampleorg/123456789012"
      member_account_arns      = {}
      organizational_unit_arns = {}
      policy_arns              = {}
      policy_types             = []
    }
    break_glass_arns = [
      "arn:aws-us-gov:iam::123456789012:user/break-glass/break-glass-1",
      "arn:aws-us-gov:iam::123456789012:group/break-glass/break-glass",
      "arn:aws-us-gov:iam::123456789012:role/break-glass/tabp-break-glass",
    ]
    state_key_arn  = "arn:aws-us-gov:kms:us-gov-west-1:123456789012:key/1234abcd-12ab-34cd-56ef-1234567890ab"
    output_key_arn = "arn:aws-us-gov:kms:us-gov-west-1:123456789012:key/5678abcd-12ab-34cd-56ef-1234567890ab"
  }

  override_data {
    target = module.github_oidc.data.aws_partition.current
    values = { partition = "aws-us-gov" }
  }
  override_data {
    target = module.github_oidc.data.aws_region.current
    values = { region = "us-gov-west-1" }
  }
}

run "rejects_alias_arn" {
  command = plan

  variables {
    state_key_arn = "arn:aws:kms:ap-northeast-1:123456789012:alias/tabp-admin-tfstate"
  }

  expect_failures = [var.state_key_arn]
}

run "rejects_key_wildcard" {
  command = plan

  variables {
    state_key_arn = "arn:aws:kms:ap-northeast-1:123456789012:key/*"
  }

  expect_failures = [var.state_key_arn]
}

run "rejects_multi_region_key" {
  command = plan

  variables {
    state_key_arn = "arn:aws:kms:ap-northeast-1:123456789012:key/mrk-1234abcd12ab34cd56ef1234567890ab"
  }

  expect_failures = [var.state_key_arn]
}

run "rejects_bare_key_id" {
  command = plan

  variables {
    state_key_arn = "00000000-0000-0000-0000-000000000000"
  }

  expect_failures = [var.state_key_arn]
}

run "rejects_bucket_arn_as_key" {
  command = plan

  variables {
    state_key_arn = "arn:aws:s3:::tabp-admin-tfstate-123456789012-ap-northeast-1-an"
  }

  expect_failures = [var.state_key_arn]
}

run "rejects_empty_key_arn" {
  command = plan

  variables {
    state_key_arn = ""
  }

  expect_failures = [var.state_key_arn]
}

run "accepts_bootstrap_read_role_at_limits" {
  command = plan

  variables {
    bootstrap_read_role = { name = format("b%063d", 1), path = format("/%064d/", 2) }
  }
}

run "rejects_bootstrap_read_role_name_with_underscore" {
  command = plan

  variables {
    bootstrap_read_role = { name = "tabp_bootstrap_read", path = "/bootstrap/" }
  }

  expect_failures = [var.bootstrap_read_role]
}

run "rejects_bootstrap_read_role_name_over_64_chars" {
  command = plan

  variables {
    bootstrap_read_role = { name = format("b%064d", 1), path = "/bootstrap/" }
  }

  expect_failures = [var.bootstrap_read_role]
}

run "rejects_bootstrap_read_role_nested_path" {
  command = plan

  variables {
    bootstrap_read_role = { name = "tabp-bootstrap-read", path = "/bootstrap/read/" }
  }

  expect_failures = [var.bootstrap_read_role]
}

run "rejects_bootstrap_read_role_root_path" {
  command = plan

  variables {
    bootstrap_read_role = { name = "tabp-bootstrap-read", path = "/" }
  }

  expect_failures = [var.bootstrap_read_role]
}

run "rejects_bootstrap_account_id_11_digits" {
  command = plan

  variables {
    bootstrap_member_account_ids = { dev = "11111111111" }
  }

  expect_failures = [var.bootstrap_member_account_ids]
}

run "rejects_bootstrap_account_for_admin" {
  command = plan

  variables {
    bootstrap_member_account_ids = { admin = "111111111111" }
  }

  expect_failures = [var.bootstrap_member_account_ids]
}

run "rejects_bootstrap_read_role_name_leading_digit" {
  command = plan

  variables {
    bootstrap_read_role = { name = "1tabp-bootstrap-read", path = "/bootstrap/" }
  }

  expect_failures = [var.bootstrap_read_role]
}

run "rejects_bootstrap_read_role_path_over_64_chars" {
  command = plan

  variables {
    bootstrap_read_role = { name = "tabp-bootstrap-read", path = format("/%065d/", 1) }
  }

  expect_failures = [var.bootstrap_read_role]
}

run "rejects_bootstrap_read_role_path_without_trailing_slash" {
  command = plan

  variables {
    bootstrap_read_role = { name = "tabp-bootstrap-read", path = "/bootstrap" }
  }

  expect_failures = [var.bootstrap_read_role]
}

run "rejects_bootstrap_account_id_13_digits" {
  command = plan

  variables {
    bootstrap_member_account_ids = { dev = "1111111111111" }
  }

  expect_failures = [var.bootstrap_member_account_ids]
}

run "rejects_bootstrap_account_id_non_digit" {
  command = plan

  variables {
    bootstrap_member_account_ids = { dev = "11111111111a" }
  }

  expect_failures = [var.bootstrap_member_account_ids]
}

run "rejects_bootstrap_account_unknown_env" {
  command = plan

  variables {
    bootstrap_member_account_ids = { prod = "111111111111" }
  }

  expect_failures = [var.bootstrap_member_account_ids]
}

run "rejects_bootstrap_read_role_path_with_wildcard" {
  command = plan

  variables {
    bootstrap_read_role = { name = "tabp-bootstrap-read", path = "/boot*/" }
  }

  expect_failures = [var.bootstrap_read_role]
}

run "rejects_bootstrap_read_role_path_without_leading_slash" {
  command = plan

  variables {
    bootstrap_read_role = { name = "tabp-bootstrap-read", path = "bootstrap/" }
  }

  expect_failures = [var.bootstrap_read_role]
}

run "rejects_empty_bootstrap_read_role_name" {
  command = plan

  variables {
    bootstrap_read_role = { name = "", path = "/bootstrap/" }
  }

  expect_failures = [var.bootstrap_read_role]
}

run "accepts_identity_center_instance_arn" {
  command = plan

  variables {
    identity_center_instance_arn       = "arn:aws:sso:::instance/ssoins-1234567890abcdef"
    identity_center_member_account_ids = { security = "222222222222", "log-archive" = "333333333333" }
  }
}

run "rejects_identity_center_instance_arn_of_permission_set" {
  command = plan

  variables {
    identity_center_instance_arn = "arn:aws:sso:::permissionSet/ssoins-1234567890abcdef/ps-1234567890abcdef"
  }

  expect_failures = [var.identity_center_instance_arn]
}

run "rejects_identity_center_instance_arn_with_short_id" {
  command = plan

  variables {
    identity_center_instance_arn = "arn:aws:sso:::instance/ssoins-1234567890abcde"
  }

  expect_failures = [var.identity_center_instance_arn]
}

run "rejects_identity_center_instance_arn_with_wildcard" {
  command = plan

  variables {
    identity_center_instance_arn = "arn:aws:sso:::instance/*"
  }

  expect_failures = [var.identity_center_instance_arn]
}

run "rejects_identity_center_account_id_11_digits" {
  command = plan

  variables {
    identity_center_instance_arn       = "arn:aws:sso:::instance/ssoins-1234567890abcdef"
    identity_center_member_account_ids = { security = "22222222222" }
  }

  expect_failures = [var.identity_center_member_account_ids]
}

run "rejects_identity_center_account_unknown_env" {
  command = plan

  variables {
    identity_center_instance_arn       = "arn:aws:sso:::instance/ssoins-1234567890abcdef"
    identity_center_member_account_ids = { admin = "222222222222" }
  }

  expect_failures = [var.identity_center_member_account_ids]
}

run "rejects_identity_center_instance_arn_with_long_id" {
  command = plan

  variables {
    identity_center_instance_arn = "arn:aws:sso:::instance/ssoins-1234567890abcdef0"
  }

  expect_failures = [var.identity_center_instance_arn]
}

run "rejects_identity_center_account_id_13_digits" {
  command = plan

  variables {
    identity_center_instance_arn       = "arn:aws:sso:::instance/ssoins-1234567890abcdef"
    identity_center_member_account_ids = { security = "2222222222222" }
  }

  expect_failures = [var.identity_center_member_account_ids]
}

run "rejects_log_archive_account_id_11_digits" {
  command = plan

  variables {
    log_archive_account_id = "33333333333"
  }

  expect_failures = [var.log_archive_account_id]
}

run "rejects_log_archive_account_id_13_digits" {
  command = plan

  variables {
    log_archive_account_id = "3333333333333"
  }

  expect_failures = [var.log_archive_account_id]
}

run "rejects_management_account_id_11_digits" {
  command = plan

  variables {
    env                          = "log-archive"
    audit_evidence_sources       = { config_account_ids = ["111111111111", "123456789012", "222222222222", "333333333333", "444444444444", "555555555555"], guardduty_finding_account_ids = ["222222222222", "111111111111", "123456789012", "333333333333", "444444444444", "555555555555", "666666666666"] }
    organization                 = null
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
    state_bucket_arn             = "arn:aws:s3:::tabp-log-archive-tfstate-123456789012-ap-northeast-1-an"
    plan_output_bucket_arn       = "arn:aws:s3:::tabp-log-archive-tfplan-123456789012-ap-northeast-1-an"
    apply_output_bucket_arn      = "arn:aws:s3:::tabp-log-archive-tfapply-123456789012-ap-northeast-1-an"
    break_glass_arns             = ["arn:aws:iam::123456789012:role/break-glass/tabp-break-glass"]
    management_account_id        = "44444444444"
  }

  expect_failures = [var.management_account_id]
}

run "rejects_security_without_management_account_id" {
  command = plan

  variables {
    env                          = "security"
    organization_id              = "o-abcdefghij"
    organization                 = null
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
  }

  expect_failures = [var.management_account_id]
}

# organization_id は、env が security のときだけ、必ず渡す（deployment-identity/ADR-0201 決定15）。
run "rejects_security_without_organization_id" {
  command = plan

  variables {
    env                          = "security"
    organization                 = null
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
    management_account_id        = "444444444444"
  }

  expect_failures = [var.organization_id]
}

run "rejects_organization_id_outside_security" {
  command = plan

  variables {
    organization_id = "o-abcdefghij"
  }

  expect_failures = [var.organization_id]
}

run "rejects_malformed_organization_id" {
  command = plan

  variables {
    env                          = "security"
    organization_id              = "abcdefghij"
    organization                 = null
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
    management_account_id        = "444444444444"
  }

  expect_failures = [var.organization_id]
}

# o- を持っても、長さか文字が組織の ID の形でなければ拒む（ARN に埋め込む値の制約）。
run "rejects_organization_id_too_short" {
  command = plan

  variables {
    env                          = "security"
    organization_id              = "o-abcdefghi"
    organization                 = null
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
    management_account_id        = "444444444444"
  }

  expect_failures = [var.organization_id]
}

run "rejects_organization_id_too_long" {
  command = plan

  variables {
    env                          = "security"
    organization_id              = "o-abcdefghijabcdefghijabcdefghijabc"
    organization                 = null
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
    management_account_id        = "444444444444"
  }

  expect_failures = [var.organization_id]
}

run "rejects_organization_id_with_wildcard" {
  command = plan

  variables {
    env                          = "security"
    organization_id              = "o-abcdefghi*"
    organization                 = null
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
    management_account_id        = "444444444444"
  }

  expect_failures = [var.organization_id]
}

run "accepts_organization_id_at_32_characters" {
  command = plan

  variables {
    env                          = "security"
    organization_id              = "o-abcdefghijabcdefghijabcdefghijab"
    organization                 = null
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
    management_account_id        = "444444444444"
  }
}

run "rejects_management_account_id_in_admin" {
  command = plan

  variables {
    management_account_id = "444444444444"
  }

  expect_failures = [var.management_account_id]
}

run "accepts_ec2_report" {
  command = plan

  variables {
    ec2_report = {
      bucket_arn     = "arn:aws:s3:::tabp-ec2-report-123456789012-ap-northeast-1-an"
      role_arn       = "arn:aws:iam::123456789012:role/ec2-report/tabp-ec2-report"
      key_alias_name = "alias/tabp-ec2-report"
    }
  }
}

run "rejects_ec2_report_bucket_object_arn" {
  command = plan

  variables {
    ec2_report = {
      bucket_arn     = "arn:aws:s3:::tabp-ec2-report-123456789012-ap-northeast-1-an/*"
      role_arn       = "arn:aws:iam::123456789012:role/ec2-report/tabp-ec2-report"
      key_alias_name = "alias/tabp-ec2-report"
    }
  }

  expect_failures = [var.ec2_report]
}

run "rejects_ec2_report_role_wildcard" {
  command = plan

  variables {
    ec2_report = {
      bucket_arn     = "arn:aws:s3:::tabp-ec2-report-123456789012-ap-northeast-1-an"
      role_arn       = "arn:aws:iam::123456789012:role/ec2-report/*"
      key_alias_name = "alias/tabp-ec2-report"
    }
  }

  expect_failures = [var.ec2_report]
}

run "rejects_ec2_report_key_alias_without_prefix" {
  command = plan

  variables {
    ec2_report = {
      bucket_arn     = "arn:aws:s3:::tabp-ec2-report-123456789012-ap-northeast-1-an"
      role_arn       = "arn:aws:iam::123456789012:role/ec2-report/tabp-ec2-report"
      key_alias_name = "tabp-ec2-report"
    }
  }

  expect_failures = [var.ec2_report]
}

run "rejects_ec2_report_null_attribute" {
  command = plan

  variables {
    ec2_report = {
      bucket_arn     = null
      role_arn       = "arn:aws:iam::123456789012:role/ec2-report/tabp-ec2-report"
      key_alias_name = "alias/tabp-ec2-report"
    }
  }

  expect_failures = [var.ec2_report]
}

run "rejects_ec2_report_short_bucket" {
  command = plan

  variables {
    ec2_report = {
      bucket_arn     = "arn:aws:s3:::ab"
      role_arn       = "arn:aws:iam::123456789012:role/ec2-report/tabp-ec2-report"
      key_alias_name = "alias/tabp-ec2-report"
    }
  }

  expect_failures = [var.ec2_report]
}

run "accepts_ec2_report_three_character_bucket" {
  command = plan

  variables {
    ec2_report = {
      bucket_arn     = "arn:aws:s3:::abc"
      role_arn       = "arn:aws:iam::123456789012:role/ec2-report/tabp-ec2-report"
      key_alias_name = "alias/tabp-ec2-report"
    }
  }
}

run "accepts_ec2_report_63_character_bucket" {
  command = plan

  variables {
    ec2_report = {
      bucket_arn     = "arn:aws:s3:::aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
      role_arn       = "arn:aws:iam::123456789012:role/ec2-report/tabp-ec2-report"
      key_alias_name = "alias/tabp-ec2-report"
    }
  }
}

run "rejects_ec2_report_64_character_bucket" {
  command = plan

  variables {
    ec2_report = {
      bucket_arn     = "arn:aws:s3:::aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
      role_arn       = "arn:aws:iam::123456789012:role/ec2-report/tabp-ec2-report"
      key_alias_name = "alias/tabp-ec2-report"
    }
  }

  expect_failures = [var.ec2_report]
}

run "rejects_alias_arn_as_output_key" {
  command = plan

  variables {
    output_key_arn = "arn:aws:kms:ap-northeast-1:123456789012:alias/tabp-admin-tfoutput"
  }

  expect_failures = [var.output_key_arn]
}

run "rejects_key_wildcard_as_output_key" {
  command = plan

  variables {
    output_key_arn = "arn:aws:kms:ap-northeast-1:123456789012:key/*"
  }

  expect_failures = [var.output_key_arn]
}

run "rejects_multi_region_output_key" {
  command = plan

  variables {
    output_key_arn = "arn:aws:kms:ap-northeast-1:123456789012:key/mrk-1234abcd12ab34cd56ef1234567890ab"
  }

  expect_failures = [var.output_key_arn]
}

# --- provision_service と service の許される組（deployment-identity/ADR-0003 決定8） ---

run "provision_service_in_dev" {
  command = plan

  variables {
    env                          = "dev"
    organization                 = null
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
    provision_service            = true
    service                      = { github = { owner = "acme", owner_id = "182787471", repository = "service", repository_id = "1494671082" }, bucket_names = { state = "tabp-svc-dev-tfstate-123456789012-ap-northeast-1-an", plan = "tabp-svc-dev-tfplan-123456789012-ap-northeast-1-an", apply = "tabp-svc-dev-tfapply-123456789012-ap-northeast-1-an" }, key_alias_names = { state = "alias/tabp-svc-dev-tfstate", output = "alias/tabp-svc-dev-tfoutput" }, contract_version = "2", state_keys = ["service/terraform.tfstate"], registry_project = "acmesvc" }
    service_state_key_arn        = "arn:aws:kms:ap-northeast-1:123456789012:key/aaaa1111-12ab-34cd-56ef-1234567890ab"
  }

  assert {
    condition = output.service_role_arns == { for k in ["plan", "backend", "resource", "unlock"] : k => "arn:aws:iam::123456789012:role/tabp-dev-ci-service-${k}" } && output.service_handoff == {
      account_id       = "123456789012"
      role_arns        = { for k in ["plan", "backend", "resource", "unlock"] : k => "arn:aws:iam::123456789012:role/tabp-dev-ci-service-${k}" }
      state_bucket     = "tabp-svc-dev-tfstate-123456789012-ap-northeast-1-an"
      state_key_arn    = "arn:aws:kms:ap-northeast-1:123456789012:key/aaaa1111-12ab-34cd-56ef-1234567890ab"
      contract_version = "2"
    }
    error_message = "provision_service が true の dev で、サービス基盤の CI の4つの role か引き渡しの値が出力にありません。"
  }
}

# --- service.transfer（deployment-identity/ADR-0003 決定7・8）。省略は provision_service_in_dev が受ける ---

run "service_transfer_one_repository" {
  command = plan

  variables {
    env                          = "dev"
    organization                 = null
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
    provision_service            = true
    service                      = { github = { owner = "acme", owner_id = "182787471", repository = "service", repository_id = "1494671082" }, bucket_names = { state = "tabp-svc-dev-tfstate-123456789012-ap-northeast-1-an", plan = "tabp-svc-dev-tfplan-123456789012-ap-northeast-1-an", apply = "tabp-svc-dev-tfapply-123456789012-ap-northeast-1-an" }, key_alias_names = { state = "alias/tabp-svc-dev-tfstate", output = "alias/tabp-svc-dev-tfoutput" }, state_keys = ["service/terraform.tfstate"], registry_project = "acmesvc", contract_version = "3", transfer = { key_id = "1234abcd-12ab-34cd-56ef-1234567890ab", repositories = ["app"] } }
    service_state_key_arn        = "arn:aws:kms:ap-northeast-1:123456789012:key/aaaa1111-12ab-34cd-56ef-1234567890ab"
  }

  assert {
    condition     = output.service_handoff.contract_version == "3"
    error_message = "service.transfer に鍵の ID と論理名1件を渡した入力を受けていません。"
  }
}

run "service_transfer_no_repository" {
  command = plan

  variables {
    env                          = "dev"
    organization                 = null
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
    provision_service            = true
    service                      = { github = { owner = "acme", owner_id = "182787471", repository = "service", repository_id = "1494671082" }, bucket_names = { state = "tabp-svc-dev-tfstate-123456789012-ap-northeast-1-an", plan = "tabp-svc-dev-tfplan-123456789012-ap-northeast-1-an", apply = "tabp-svc-dev-tfapply-123456789012-ap-northeast-1-an" }, key_alias_names = { state = "alias/tabp-svc-dev-tfstate", output = "alias/tabp-svc-dev-tfoutput" }, state_keys = ["service/terraform.tfstate"], registry_project = "acmesvc", contract_version = "3", transfer = { key_id = "1234abcd-12ab-34cd-56ef-1234567890ab", repositories = [] } }
    service_state_key_arn        = "arn:aws:kms:ap-northeast-1:123456789012:key/aaaa1111-12ab-34cd-56ef-1234567890ab"
  }

  expect_failures = [var.service]
}

run "service_transfer_two_repositories" {
  command = plan

  variables {
    env                          = "dev"
    organization                 = null
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
    provision_service            = true
    service                      = { github = { owner = "acme", owner_id = "182787471", repository = "service", repository_id = "1494671082" }, bucket_names = { state = "tabp-svc-dev-tfstate-123456789012-ap-northeast-1-an", plan = "tabp-svc-dev-tfplan-123456789012-ap-northeast-1-an", apply = "tabp-svc-dev-tfapply-123456789012-ap-northeast-1-an" }, key_alias_names = { state = "alias/tabp-svc-dev-tfstate", output = "alias/tabp-svc-dev-tfoutput" }, state_keys = ["service/terraform.tfstate"], registry_project = "acmesvc", contract_version = "3", transfer = { key_id = "1234abcd-12ab-34cd-56ef-1234567890ab", repositories = ["app", "web"] } }
    service_state_key_arn        = "arn:aws:kms:ap-northeast-1:123456789012:key/aaaa1111-12ab-34cd-56ef-1234567890ab"
  }

  expect_failures = [var.service]
}

run "service_transfer_repository_malformed" {
  command = plan

  variables {
    env                          = "dev"
    organization                 = null
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
    provision_service            = true
    service                      = { github = { owner = "acme", owner_id = "182787471", repository = "service", repository_id = "1494671082" }, bucket_names = { state = "tabp-svc-dev-tfstate-123456789012-ap-northeast-1-an", plan = "tabp-svc-dev-tfplan-123456789012-ap-northeast-1-an", apply = "tabp-svc-dev-tfapply-123456789012-ap-northeast-1-an" }, key_alias_names = { state = "alias/tabp-svc-dev-tfstate", output = "alias/tabp-svc-dev-tfoutput" }, state_keys = ["service/terraform.tfstate"], registry_project = "acmesvc", contract_version = "3", transfer = { key_id = "1234abcd-12ab-34cd-56ef-1234567890ab", repositories = ["App_1"] } }
    service_state_key_arn        = "arn:aws:kms:ap-northeast-1:123456789012:key/aaaa1111-12ab-34cd-56ef-1234567890ab"
  }

  expect_failures = [var.service]
}

run "service_transfer_key_alias" {
  command = plan

  variables {
    env                          = "dev"
    organization                 = null
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
    provision_service            = true
    service                      = { github = { owner = "acme", owner_id = "182787471", repository = "service", repository_id = "1494671082" }, bucket_names = { state = "tabp-svc-dev-tfstate-123456789012-ap-northeast-1-an", plan = "tabp-svc-dev-tfplan-123456789012-ap-northeast-1-an", apply = "tabp-svc-dev-tfapply-123456789012-ap-northeast-1-an" }, key_alias_names = { state = "alias/tabp-svc-dev-tfstate", output = "alias/tabp-svc-dev-tfoutput" }, state_keys = ["service/terraform.tfstate"], registry_project = "acmesvc", contract_version = "3", transfer = { key_id = "alias/tabp-dev-ecr", repositories = ["app"] } }
    service_state_key_arn        = "arn:aws:kms:ap-northeast-1:123456789012:key/aaaa1111-12ab-34cd-56ef-1234567890ab"
  }

  expect_failures = [var.service]
}

run "service_transfer_multi_region_key" {
  command = plan

  variables {
    env                          = "dev"
    organization                 = null
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
    provision_service            = true
    service                      = { github = { owner = "acme", owner_id = "182787471", repository = "service", repository_id = "1494671082" }, bucket_names = { state = "tabp-svc-dev-tfstate-123456789012-ap-northeast-1-an", plan = "tabp-svc-dev-tfplan-123456789012-ap-northeast-1-an", apply = "tabp-svc-dev-tfapply-123456789012-ap-northeast-1-an" }, key_alias_names = { state = "alias/tabp-svc-dev-tfstate", output = "alias/tabp-svc-dev-tfoutput" }, state_keys = ["service/terraform.tfstate"], registry_project = "acmesvc", contract_version = "3", transfer = { key_id = "mrk-1234abcd12ab34cd56ef1234567890ab", repositories = ["app"] } }
    service_state_key_arn        = "arn:aws:kms:ap-northeast-1:123456789012:key/aaaa1111-12ab-34cd-56ef-1234567890ab"
  }

  expect_failures = [var.service]
}

run "service_transfer_key_arn" {
  command = plan

  variables {
    env                          = "dev"
    organization                 = null
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
    provision_service            = true
    service                      = { github = { owner = "acme", owner_id = "182787471", repository = "service", repository_id = "1494671082" }, bucket_names = { state = "tabp-svc-dev-tfstate-123456789012-ap-northeast-1-an", plan = "tabp-svc-dev-tfplan-123456789012-ap-northeast-1-an", apply = "tabp-svc-dev-tfapply-123456789012-ap-northeast-1-an" }, key_alias_names = { state = "alias/tabp-svc-dev-tfstate", output = "alias/tabp-svc-dev-tfoutput" }, state_keys = ["service/terraform.tfstate"], registry_project = "acmesvc", contract_version = "3", transfer = { key_id = "arn:aws:kms:ap-northeast-1:123456789012:key/1234abcd-12ab-34cd-56ef-1234567890ab", repositories = ["app"] } }
    service_state_key_arn        = "arn:aws:kms:ap-northeast-1:123456789012:key/aaaa1111-12ab-34cd-56ef-1234567890ab"
  }

  expect_failures = [var.service]
}

run "service_transfer_key_uppercase" {
  command = plan

  variables {
    env                          = "dev"
    organization                 = null
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
    provision_service            = true
    service                      = { github = { owner = "acme", owner_id = "182787471", repository = "service", repository_id = "1494671082" }, bucket_names = { state = "tabp-svc-dev-tfstate-123456789012-ap-northeast-1-an", plan = "tabp-svc-dev-tfplan-123456789012-ap-northeast-1-an", apply = "tabp-svc-dev-tfapply-123456789012-ap-northeast-1-an" }, key_alias_names = { state = "alias/tabp-svc-dev-tfstate", output = "alias/tabp-svc-dev-tfoutput" }, state_keys = ["service/terraform.tfstate"], registry_project = "acmesvc", contract_version = "3", transfer = { key_id = "1234ABCD-12AB-34CD-56EF-1234567890AB", repositories = ["app"] } }
    service_state_key_arn        = "arn:aws:kms:ap-northeast-1:123456789012:key/aaaa1111-12ab-34cd-56ef-1234567890ab"
  }

  expect_failures = [var.service]
}

run "service_transfer_contract_version_2" {
  command = plan

  variables {
    env                          = "dev"
    organization                 = null
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
    provision_service            = true
    service                      = { github = { owner = "acme", owner_id = "182787471", repository = "service", repository_id = "1494671082" }, bucket_names = { state = "tabp-svc-dev-tfstate-123456789012-ap-northeast-1-an", plan = "tabp-svc-dev-tfplan-123456789012-ap-northeast-1-an", apply = "tabp-svc-dev-tfapply-123456789012-ap-northeast-1-an" }, key_alias_names = { state = "alias/tabp-svc-dev-tfstate", output = "alias/tabp-svc-dev-tfoutput" }, state_keys = ["service/terraform.tfstate"], registry_project = "acmesvc", contract_version = "2", transfer = { key_id = "1234abcd-12ab-34cd-56ef-1234567890ab", repositories = ["app"] } }
    service_state_key_arn        = "arn:aws:kms:ap-northeast-1:123456789012:key/aaaa1111-12ab-34cd-56ef-1234567890ab"
  }

  expect_failures = [var.service]
}

run "service_contract_version_3_without_transfer" {
  command = plan

  variables {
    env                          = "dev"
    organization                 = null
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
    provision_service            = true
    service                      = { github = { owner = "acme", owner_id = "182787471", repository = "service", repository_id = "1494671082" }, bucket_names = { state = "tabp-svc-dev-tfstate-123456789012-ap-northeast-1-an", plan = "tabp-svc-dev-tfplan-123456789012-ap-northeast-1-an", apply = "tabp-svc-dev-tfapply-123456789012-ap-northeast-1-an" }, key_alias_names = { state = "alias/tabp-svc-dev-tfstate", output = "alias/tabp-svc-dev-tfoutput" }, state_keys = ["service/terraform.tfstate"], registry_project = "acmesvc", contract_version = "3" }
    service_state_key_arn        = "arn:aws:kms:ap-northeast-1:123456789012:key/aaaa1111-12ab-34cd-56ef-1234567890ab"
  }

  expect_failures = [var.service]
}

run "service_transfer_contract_version_4" {
  command = plan

  variables {
    env                          = "dev"
    organization                 = null
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
    provision_service            = true
    service                      = { github = { owner = "acme", owner_id = "182787471", repository = "service", repository_id = "1494671082" }, bucket_names = { state = "tabp-svc-dev-tfstate-123456789012-ap-northeast-1-an", plan = "tabp-svc-dev-tfplan-123456789012-ap-northeast-1-an", apply = "tabp-svc-dev-tfapply-123456789012-ap-northeast-1-an" }, key_alias_names = { state = "alias/tabp-svc-dev-tfstate", output = "alias/tabp-svc-dev-tfoutput" }, state_keys = ["service/terraform.tfstate"], registry_project = "acmesvc", contract_version = "4", transfer = { key_id = "1234abcd-12ab-34cd-56ef-1234567890ab", repositories = ["app"] } }
    service_state_key_arn        = "arn:aws:kms:ap-northeast-1:123456789012:key/aaaa1111-12ab-34cd-56ef-1234567890ab"
  }

  expect_failures = [var.service]
}

run "no_provision_service_outputs" {
  command = plan

  variables {
    env                          = "dev"
    organization                 = null
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
  }

  assert {
    condition     = output.service_role_arns == null && output.service_handoff == null && output.service_provisioning_grant == null
    error_message = "provision_service が false で、サービス基盤の CI の role か引き渡しの値が出力にあります。"
  }
}

run "provision_service_outside_provisioning_envs" {
  command = plan

  variables {
    provision_service     = true
    service               = { github = { owner = "acme", owner_id = "182787471", repository = "service", repository_id = "1494671082" }, bucket_names = { state = "svc-state", plan = "svc-plan", apply = "svc-apply" }, key_alias_names = { state = "alias/a", output = "alias/b" }, contract_version = "2", state_keys = ["service/terraform.tfstate"], registry_project = "acmesvc" }
    service_state_key_arn = "arn:aws:kms:ap-northeast-1:123456789012:key/aaaa1111-12ab-34cd-56ef-1234567890ab"
  }

  expect_failures = [var.provision_service]
}

run "provision_service_without_service" {
  command = plan

  variables {
    env                          = "dev"
    organization                 = null
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
    provision_service            = true
  }

  expect_failures = [var.service, var.service_state_key_arn]
}

run "service_without_provision_service" {
  command = plan

  variables {
    env                          = "stg"
    organization                 = null
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
    service                      = { github = { owner = "acme", owner_id = "182787471", repository = "service", repository_id = "1494671082" }, bucket_names = { state = "svc-state", plan = "svc-plan", apply = "svc-apply" }, key_alias_names = { state = "alias/a", output = "alias/b" }, contract_version = "2", state_keys = ["service/terraform.tfstate"], registry_project = "acmesvc" }
    service_state_key_arn        = "arn:aws:kms:ap-northeast-1:123456789012:key/aaaa1111-12ab-34cd-56ef-1234567890ab"
  }

  expect_failures = [var.service, var.service_state_key_arn]
}

run "service_github_wildcard" {
  command = plan

  variables {
    env                          = "prd"
    organization                 = null
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
    provision_service            = true
    service                      = { github = { owner = "acme", owner_id = "182787471", repository = "serv*", repository_id = "1494671082" }, bucket_names = { state = "svc-state", plan = "svc-plan", apply = "svc-apply" }, key_alias_names = { state = "alias/a", output = "alias/b" }, contract_version = "2", state_keys = ["service/terraform.tfstate"], registry_project = "acmesvc" }
    service_state_key_arn        = "arn:aws:kms:ap-northeast-1:123456789012:key/aaaa1111-12ab-34cd-56ef-1234567890ab"
  }

  expect_failures = [var.service]
}

run "service_contract_version_zero" {
  command = plan

  variables {
    env                          = "prd"
    organization                 = null
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
    provision_service            = true
    service                      = { github = { owner = "acme", owner_id = "182787471", repository = "service", repository_id = "1494671082" }, bucket_names = { state = "svc-state", plan = "svc-plan", apply = "svc-apply" }, key_alias_names = { state = "alias/a", output = "alias/b" }, contract_version = "0", state_keys = ["service/terraform.tfstate"], registry_project = "acmesvc" }
    service_state_key_arn        = "arn:aws:kms:ap-northeast-1:123456789012:key/aaaa1111-12ab-34cd-56ef-1234567890ab"
  }

  expect_failures = [var.service]
}

run "service_registry_project_malformed" {
  command = plan

  variables {
    env                          = "prd"
    organization                 = null
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
    provision_service            = true
    service                      = { github = { owner = "acme", owner_id = "182787471", repository = "service", repository_id = "1494671082" }, bucket_names = { state = "svc-state", plan = "svc-plan", apply = "svc-apply" }, key_alias_names = { state = "alias/a", output = "alias/b" }, contract_version = "2", state_keys = ["service/terraform.tfstate"], registry_project = "Acme_Svc" }
    service_state_key_arn        = "arn:aws:kms:ap-northeast-1:123456789012:key/aaaa1111-12ab-34cd-56ef-1234567890ab"
  }

  expect_failures = [var.service]
}

run "service_registry_project_uppercase" {
  command = plan

  variables {
    env                          = "prd"
    organization                 = null
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
    provision_service            = true
    service                      = { github = { owner = "acme", owner_id = "182787471", repository = "service", repository_id = "1494671082" }, bucket_names = { state = "svc-state", plan = "svc-plan", apply = "svc-apply" }, key_alias_names = { state = "alias/a", output = "alias/b" }, contract_version = "2", state_keys = ["service/terraform.tfstate"], registry_project = "Acmesvc" }
    service_state_key_arn        = "arn:aws:kms:ap-northeast-1:123456789012:key/aaaa1111-12ab-34cd-56ef-1234567890ab"
  }

  expect_failures = [var.service]
}

run "service_registry_project_underscore" {
  command = plan

  variables {
    env                          = "prd"
    organization                 = null
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
    provision_service            = true
    service                      = { github = { owner = "acme", owner_id = "182787471", repository = "service", repository_id = "1494671082" }, bucket_names = { state = "svc-state", plan = "svc-plan", apply = "svc-apply" }, key_alias_names = { state = "alias/a", output = "alias/b" }, contract_version = "2", state_keys = ["service/terraform.tfstate"], registry_project = "acme_svc" }
    service_state_key_arn        = "arn:aws:kms:ap-northeast-1:123456789012:key/aaaa1111-12ab-34cd-56ef-1234567890ab"
  }

  expect_failures = [var.service]
}

run "service_registry_project_empty" {
  command = plan

  variables {
    env                          = "prd"
    organization                 = null
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
    provision_service            = true
    service                      = { github = { owner = "acme", owner_id = "182787471", repository = "service", repository_id = "1494671082" }, bucket_names = { state = "svc-state", plan = "svc-plan", apply = "svc-apply" }, key_alias_names = { state = "alias/a", output = "alias/b" }, contract_version = "2", state_keys = ["service/terraform.tfstate"], registry_project = "" }
    service_state_key_arn        = "arn:aws:kms:ap-northeast-1:123456789012:key/aaaa1111-12ab-34cd-56ef-1234567890ab"
  }

  expect_failures = [var.service]
}

run "service_registry_project_21_chars" {
  command = plan

  variables {
    env                          = "prd"
    organization                 = null
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
    provision_service            = true
    service                      = { github = { owner = "acme", owner_id = "182787471", repository = "service", repository_id = "1494671082" }, bucket_names = { state = "svc-state", plan = "svc-plan", apply = "svc-apply" }, key_alias_names = { state = "alias/a", output = "alias/b" }, contract_version = "2", state_keys = ["service/terraform.tfstate"], registry_project = "aaaaaaaaaaaaaaaaaaaaa" }
    service_state_key_arn        = "arn:aws:kms:ap-northeast-1:123456789012:key/aaaa1111-12ab-34cd-56ef-1234567890ab"
  }

  expect_failures = [var.service]
}

run "service_registry_project_1_char" {
  command = plan

  variables {
    env                          = "dev"
    organization                 = null
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
    provision_service            = true
    service                      = { github = { owner = "acme", owner_id = "182787471", repository = "service", repository_id = "1494671082" }, bucket_names = { state = "tabp-svc-dev-tfstate-123456789012-ap-northeast-1-an", plan = "tabp-svc-dev-tfplan-123456789012-ap-northeast-1-an", apply = "tabp-svc-dev-tfapply-123456789012-ap-northeast-1-an" }, key_alias_names = { state = "alias/tabp-svc-dev-tfstate", output = "alias/tabp-svc-dev-tfoutput" }, contract_version = "2", state_keys = ["service/terraform.tfstate"], registry_project = "a" }
    service_state_key_arn        = "arn:aws:kms:ap-northeast-1:123456789012:key/aaaa1111-12ab-34cd-56ef-1234567890ab"
  }

  assert {
    condition     = length(output.service_role_arns) == 4
    error_message = "形の境界の token で、払い出しの4つの role が計画されていません。"
  }
}

run "service_registry_project_20_chars" {
  command = plan

  variables {
    env                          = "dev"
    organization                 = null
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
    provision_service            = true
    service                      = { github = { owner = "acme", owner_id = "182787471", repository = "service", repository_id = "1494671082" }, bucket_names = { state = "tabp-svc-dev-tfstate-123456789012-ap-northeast-1-an", plan = "tabp-svc-dev-tfplan-123456789012-ap-northeast-1-an", apply = "tabp-svc-dev-tfapply-123456789012-ap-northeast-1-an" }, key_alias_names = { state = "alias/tabp-svc-dev-tfstate", output = "alias/tabp-svc-dev-tfoutput" }, contract_version = "2", state_keys = ["service/terraform.tfstate"], registry_project = "aaaaaaaaaaaaaaaaaaaa" }
    service_state_key_arn        = "arn:aws:kms:ap-northeast-1:123456789012:key/aaaa1111-12ab-34cd-56ef-1234567890ab"
  }

  assert {
    condition     = length(output.service_role_arns) == 4
    error_message = "形の境界の token で、払い出しの4つの role が計画されていません。"
  }
}

run "service_registry_project_same_as_project" {
  command = plan

  variables {
    env                          = "prd"
    organization                 = null
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
    provision_service            = true
    service                      = { github = { owner = "acme", owner_id = "182787471", repository = "service", repository_id = "1494671082" }, bucket_names = { state = "svc-state", plan = "svc-plan", apply = "svc-apply" }, key_alias_names = { state = "alias/a", output = "alias/b" }, contract_version = "2", state_keys = ["service/terraform.tfstate"], registry_project = "tabp" }
    service_state_key_arn        = "arn:aws:kms:ap-northeast-1:123456789012:key/aaaa1111-12ab-34cd-56ef-1234567890ab"
  }

  expect_failures = [var.service]
}

run "service_names_with_wildcard" {
  command = plan

  variables {
    env                          = "dev"
    organization                 = null
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
    provision_service            = true
    service                      = { github = { owner = "acme", owner_id = "182787471", repository = "service", repository_id = "1494671082" }, bucket_names = { state = "tabp-svc-dev-*", plan = "svc-plan", apply = "svc-apply" }, key_alias_names = { state = "alias/a", output = "alias/b" }, contract_version = "2", state_keys = ["service/terraform.tfstate"], registry_project = "acmesvc" }
    service_state_key_arn        = "arn:aws:kms:ap-northeast-1:123456789012:key/aaaa1111-12ab-34cd-56ef-1234567890ab"
  }

  expect_failures = [var.service]
}

run "service_alias_aws_managed" {
  command = plan

  variables {
    env                          = "dev"
    organization                 = null
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
    provision_service            = true
    service                      = { github = { owner = "acme", owner_id = "182787471", repository = "service", repository_id = "1494671082" }, bucket_names = { state = "svc-state", plan = "svc-plan", apply = "svc-apply" }, key_alias_names = { state = "alias/aws/s3", output = "alias/b" }, contract_version = "2", state_keys = ["service/terraform.tfstate"], registry_project = "acmesvc" }
    service_state_key_arn        = "arn:aws:kms:ap-northeast-1:123456789012:key/aaaa1111-12ab-34cd-56ef-1234567890ab"
  }

  expect_failures = [var.service]
}

run "service_alias_wildcard" {
  command = plan

  variables {
    env                          = "dev"
    organization                 = null
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
    provision_service            = true
    service                      = { github = { owner = "acme", owner_id = "182787471", repository = "service", repository_id = "1494671082" }, bucket_names = { state = "svc-state", plan = "svc-plan", apply = "svc-apply" }, key_alias_names = { state = "alias/a", output = "alias/tabp-*" }, contract_version = "2", state_keys = ["service/terraform.tfstate"], registry_project = "acmesvc" }
    service_state_key_arn        = "arn:aws:kms:ap-northeast-1:123456789012:key/aaaa1111-12ab-34cd-56ef-1234567890ab"
  }

  expect_failures = [var.service]
}

run "service_state_keys_wildcard" {
  command = plan

  variables {
    env                          = "dev"
    organization                 = null
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
    provision_service            = true
    service                      = { github = { owner = "acme", owner_id = "182787471", repository = "service", repository_id = "1494671082" }, bucket_names = { state = "svc-state", plan = "svc-plan", apply = "svc-apply" }, key_alias_names = { state = "alias/a", output = "alias/b" }, contract_version = "2", state_keys = ["service/*.tfstate"], registry_project = "acmesvc" }
    service_state_key_arn        = "arn:aws:kms:ap-northeast-1:123456789012:key/aaaa1111-12ab-34cd-56ef-1234567890ab"
  }

  expect_failures = [var.service]
}

run "service_state_keys_empty" {
  command = plan

  variables {
    env                          = "dev"
    organization                 = null
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
    provision_service            = true
    service                      = { github = { owner = "acme", owner_id = "182787471", repository = "service", repository_id = "1494671082" }, bucket_names = { state = "svc-state", plan = "svc-plan", apply = "svc-apply" }, key_alias_names = { state = "alias/a", output = "alias/b" }, contract_version = "2", state_keys = [], registry_project = "acmesvc" }
    service_state_key_arn        = "arn:aws:kms:ap-northeast-1:123456789012:key/aaaa1111-12ab-34cd-56ef-1234567890ab"
  }

  expect_failures = [var.service]
}

run "service_state_keys_leading_slash" {
  command = plan

  variables {
    env                          = "dev"
    organization                 = null
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
    provision_service            = true
    service                      = { github = { owner = "acme", owner_id = "182787471", repository = "service", repository_id = "1494671082" }, bucket_names = { state = "svc-state", plan = "svc-plan", apply = "svc-apply" }, key_alias_names = { state = "alias/a", output = "alias/b" }, contract_version = "2", state_keys = ["/service/terraform.tfstate"], registry_project = "acmesvc" }
    service_state_key_arn        = "arn:aws:kms:ap-northeast-1:123456789012:key/aaaa1111-12ab-34cd-56ef-1234567890ab"
  }

  expect_failures = [var.service]
}

run "service_state_keys_empty_segment" {
  command = plan

  variables {
    env                          = "dev"
    organization                 = null
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
    provision_service            = true
    service                      = { github = { owner = "acme", owner_id = "182787471", repository = "service", repository_id = "1494671082" }, bucket_names = { state = "svc-state", plan = "svc-plan", apply = "svc-apply" }, key_alias_names = { state = "alias/a", output = "alias/b" }, contract_version = "2", state_keys = ["service//terraform.tfstate"], registry_project = "acmesvc" }
    service_state_key_arn        = "arn:aws:kms:ap-northeast-1:123456789012:key/aaaa1111-12ab-34cd-56ef-1234567890ab"
  }

  expect_failures = [var.service]
}

run "service_state_keys_wrong_suffix" {
  command = plan

  variables {
    env                          = "dev"
    organization                 = null
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
    provision_service            = true
    service                      = { github = { owner = "acme", owner_id = "182787471", repository = "service", repository_id = "1494671082" }, bucket_names = { state = "svc-state", plan = "svc-plan", apply = "svc-apply" }, key_alias_names = { state = "alias/a", output = "alias/b" }, contract_version = "2", state_keys = ["service/terraform.json"], registry_project = "acmesvc" }
    service_state_key_arn        = "arn:aws:kms:ap-northeast-1:123456789012:key/aaaa1111-12ab-34cd-56ef-1234567890ab"
  }

  expect_failures = [var.service]
}

run "service_state_keys_policy_variable" {
  command = plan

  variables {
    env                          = "dev"
    organization                 = null
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
    provision_service            = true
    service                      = { github = { owner = "acme", owner_id = "182787471", repository = "service", repository_id = "1494671082" }, bucket_names = { state = "svc-state", plan = "svc-plan", apply = "svc-apply" }, key_alias_names = { state = "alias/a", output = "alias/b" }, contract_version = "2", state_keys = ["$${aws:username}/terraform.tfstate"], registry_project = "acmesvc" }
    service_state_key_arn        = "arn:aws:kms:ap-northeast-1:123456789012:key/aaaa1111-12ab-34cd-56ef-1234567890ab"
  }

  expect_failures = [var.service]
}

run "service_state_key_arn_without_provision" {
  command = plan

  variables {
    service_state_key_arn = "arn:aws:kms:ap-northeast-1:123456789012:key/aaaa1111-12ab-34cd-56ef-1234567890ab"
  }

  expect_failures = [var.service_state_key_arn]
}

run "service_state_key_arn_alias" {
  command = plan

  variables {
    env                          = "dev"
    organization                 = null
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
    provision_service            = true
    service                      = { github = { owner = "acme", owner_id = "182787471", repository = "service", repository_id = "1494671082" }, bucket_names = { state = "svc-state", plan = "svc-plan", apply = "svc-apply" }, key_alias_names = { state = "alias/a", output = "alias/b" }, contract_version = "2", state_keys = ["service/terraform.tfstate"], registry_project = "acmesvc" }
    service_state_key_arn        = "arn:aws:kms:ap-northeast-1:123456789012:alias/a"
  }

  expect_failures = [var.service_state_key_arn]
}

# audit_evidence_sources は、env が log-archive のときだけ渡す（deployment-identity/ADR-0201 決定15）。
run "rejects_log_archive_without_audit_evidence_sources" {
  command = plan

  variables {
    env                          = "log-archive"
    organization                 = null
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
    break_glass_arns             = ["arn:aws:iam::123456789012:role/break-glass/tabp-break-glass"]
  }

  expect_failures = [var.audit_evidence_sources]
}

run "rejects_audit_evidence_sources_outside_log_archive" {
  command = plan

  variables {
    audit_evidence_sources = { config_account_ids = ["111111111111"], guardduty_finding_account_ids = [] }
  }

  expect_failures = [var.audit_evidence_sources]
}

run "rejects_short_config_account_id" {
  command = plan

  variables {
    env                          = "log-archive"
    organization                 = null
    audit_evidence_sources       = { config_account_ids = ["11111111111"], guardduty_finding_account_ids = [] }
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
    break_glass_arns             = ["arn:aws:iam::123456789012:role/break-glass/tabp-break-glass"]
  }

  expect_failures = [var.audit_evidence_sources]
}

run "rejects_null_config_account_ids" {
  command = plan

  variables {
    env                          = "log-archive"
    organization                 = null
    audit_evidence_sources       = { config_account_ids = null, guardduty_finding_account_ids = ["222222222222", "111111111111", "123456789012", "333333333333", "444444444444", "555555555555", "666666666666"] }
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
    break_glass_arns             = ["arn:aws:iam::123456789012:role/break-glass/tabp-break-glass"]
  }

  expect_failures = [var.audit_evidence_sources]
}

run "rejects_short_guardduty_finding_account_id" {
  command = plan

  variables {
    env                          = "log-archive"
    organization                 = null
    audit_evidence_sources       = { config_account_ids = [], guardduty_finding_account_ids = ["22222222222"] }
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
    break_glass_arns             = ["arn:aws:iam::123456789012:role/break-glass/tabp-break-glass"]
  }

  expect_failures = [var.audit_evidence_sources]
}

run "accepts_log_archive_without_any_audit_evidence_source" {
  command = plan

  variables {
    env                          = "log-archive"
    organization                 = null
    audit_evidence_sources       = { config_account_ids = [], guardduty_finding_account_ids = [] }
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
    break_glass_arns             = ["arn:aws:iam::123456789012:role/break-glass/tabp-break-glass"]
  }
}

run "rejects_null_guardduty_finding_account_ids" {
  command = plan

  variables {
    env                          = "log-archive"
    organization                 = null
    audit_evidence_sources       = { config_account_ids = ["111111111111"], guardduty_finding_account_ids = null }
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
    break_glass_arns             = ["arn:aws:iam::123456789012:role/break-glass/tabp-break-glass"]
  }

  expect_failures = [var.audit_evidence_sources]
}

# 2つの集合はそれぞれ独立に16件までで、一方だけが17件でも拒否する（deployment-identity/ADR-0201 決定15）。件数は集合の要素で数え、
# 重ねて渡した ID は1件になる。
run "accepts_both_audit_evidence_sources_at_cap" {
  command = plan

  variables {
    env                          = "log-archive"
    organization                 = null
    audit_evidence_sources       = { config_account_ids = ["100000000001", "100000000002", "100000000003", "100000000004", "100000000005", "100000000006", "100000000007", "100000000008", "111111111111", "123456789012", "222222222222", "333333333333", "444444444444", "555555555555", "666666666666", "777777777777", "111111111111"], guardduty_finding_account_ids = ["100000000001", "100000000002", "100000000003", "100000000004", "100000000005", "100000000006", "100000000007", "100000000008", "222222222222", "111111111111", "123456789012", "333333333333", "444444444444", "555555555555", "666666666666", "888888888888", "222222222222"] }
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
    break_glass_arns             = ["arn:aws:iam::123456789012:role/break-glass/tabp-break-glass"]
  }
}

run "rejects_seventeen_config_account_ids" {
  command = plan

  variables {
    env                          = "log-archive"
    organization                 = null
    audit_evidence_sources       = { config_account_ids = ["100000000001", "100000000002", "100000000003", "100000000004", "100000000005", "100000000006", "100000000007", "100000000008", "111111111111", "123456789012", "222222222222", "333333333333", "444444444444", "555555555555", "666666666666", "777777777777", "999999999999"], guardduty_finding_account_ids = ["100000000001", "100000000002", "100000000003", "100000000004", "100000000005", "100000000006", "100000000007", "100000000008", "222222222222", "111111111111", "123456789012", "333333333333", "444444444444", "555555555555", "666666666666", "888888888888"] }
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
    break_glass_arns             = ["arn:aws:iam::123456789012:role/break-glass/tabp-break-glass"]
  }

  expect_failures = [var.audit_evidence_sources]
}

run "rejects_seventeen_guardduty_finding_account_ids" {
  command = plan

  variables {
    env                          = "log-archive"
    organization                 = null
    audit_evidence_sources       = { config_account_ids = ["100000000001", "100000000002", "100000000003", "100000000004", "100000000005", "100000000006", "100000000007", "100000000008", "111111111111", "123456789012", "222222222222", "333333333333", "444444444444", "555555555555", "666666666666", "777777777777"], guardduty_finding_account_ids = ["100000000001", "100000000002", "100000000003", "100000000004", "100000000005", "100000000006", "100000000007", "100000000008", "222222222222", "111111111111", "123456789012", "333333333333", "444444444444", "555555555555", "666666666666", "888888888888", "999999999999"] }
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
    break_glass_arns             = ["arn:aws:iam::123456789012:role/break-glass/tabp-break-glass"]
  }

  expect_failures = [var.audit_evidence_sources]
}

# もう一方の集合が空でも、17件の集合を拒否する（2つの件数の合計では判定しない）。
run "rejects_seventeen_config_account_ids_without_guardduty" {
  command = plan

  variables {
    env                          = "log-archive"
    organization                 = null
    audit_evidence_sources       = { config_account_ids = ["100000000001", "100000000002", "100000000003", "100000000004", "100000000005", "100000000006", "100000000007", "100000000008", "111111111111", "123456789012", "222222222222", "333333333333", "444444444444", "555555555555", "666666666666", "777777777777", "999999999999"], guardduty_finding_account_ids = [] }
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
    break_glass_arns             = ["arn:aws:iam::123456789012:role/break-glass/tabp-break-glass"]
  }

  expect_failures = [var.audit_evidence_sources]
}

# もう一方の集合が空でも、17件の集合を拒否する（2つの件数の合計では判定しない）。
run "rejects_seventeen_guardduty_finding_account_ids_without_config" {
  command = plan

  variables {
    env                          = "log-archive"
    organization                 = null
    audit_evidence_sources       = { config_account_ids = [], guardduty_finding_account_ids = ["100000000001", "100000000002", "100000000003", "100000000004", "100000000005", "100000000006", "100000000007", "100000000008", "111111111111", "123456789012", "222222222222", "333333333333", "444444444444", "555555555555", "666666666666", "777777777777", "999999999999"] }
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
    break_glass_arns             = ["arn:aws:iam::123456789012:role/break-glass/tabp-break-glass"]
  }

  expect_failures = [var.audit_evidence_sources]
}

# 退役の途中に上限の16件にいる identity root が、workload root が先に外した ID（888888888888）を保持したまま新しい ID を足すと
# 17件になり拒否する（deployment-identity/ADR-0201 決定15、docs/setup/audit-evidence.md の 6）。委任管理者（222222222222）は残す。
run "rejects_guardduty_new_account_while_retiring_at_cap" {
  command = plan

  variables {
    env                          = "log-archive"
    organization                 = null
    audit_evidence_sources       = { config_account_ids = ["111111111111"], guardduty_finding_account_ids = ["100000000001", "100000000002", "100000000003", "100000000004", "100000000005", "100000000006", "100000000007", "100000000008", "111111111111", "123456789012", "222222222222", "333333333333", "444444444444", "555555555555", "777777777777", "888888888888", "999999999999"] }
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
    break_glass_arns             = ["arn:aws:iam::123456789012:role/break-glass/tabp-break-glass"]
  }

  expect_failures = [var.audit_evidence_sources]
}

# 欠けた集合や崩れた ARN で validation の式が失敗しても、拒否として扱う。
run "rejects_organization_with_null_map" {
  command = plan

  variables {
    organization = {
      id                       = "o-exampleorg"
      root_arn                 = "arn:aws:organizations::123456789012:root/o-exampleorg/r-ab12"
      management_account_arn   = "arn:aws:organizations::123456789012:account/o-exampleorg/123456789012"
      member_account_arns      = {}
      organizational_unit_arns = {}
      policy_arns              = null
      policy_types             = []
    }
  }

  expect_failures = [var.organization]
}

run "rejects_organization_with_malformed_root_arn" {
  command = plan

  variables {
    organization = {
      id                       = "o-exampleorg"
      root_arn                 = "arn:aws:organizations::123456789012:root/o-exampleorg/bad"
      management_account_arn   = "arn:aws:organizations::123456789012:account/o-exampleorg/123456789012"
      member_account_arns      = {}
      organizational_unit_arns = {}
      policy_arns              = {}
      policy_types             = []
    }
  }

  expect_failures = [var.organization]
}

# 決定13。image-registry の repository の論理名は、dev・stg・prd だけが渡す（空でよい）。
run "rejects_image_registry_repositories_outside_image_envs" {
  command = plan

  variables {
    image_registry_repositories = ["app"]
  }

  expect_failures = [var.image_registry_repositories]
}

run "accepts_empty_image_registry_repositories_in_dev" {
  command = plan

  variables {
    env                          = "dev"
    organization                 = null
    image_registry_repositories  = []
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
  }

  assert {
    condition     = length(module.github_oidc.permissions_boundary_arns) > 0
    error_message = "論理名が空の dev の plan が通りません。"
  }
}

run "rejects_image_registry_repository_name_with_upper_case" {
  command = plan

  variables {
    env                          = "dev"
    organization                 = null
    image_registry_repositories  = ["App"]
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
  }

  expect_failures = [var.image_registry_repositories]
}

run "rejects_image_registry_repository_name_longer_than_20" {
  command = plan

  variables {
    env                          = "dev"
    organization                 = null
    image_registry_repositories  = ["abcdefghijklmnopqrstu"]
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
  }

  expect_failures = [var.image_registry_repositories]
}

run "rejects_image_registry_repository_name_with_trailing_hyphen" {
  command = plan

  variables {
    env                          = "dev"
    organization                 = null
    image_registry_repositories  = ["app-"]
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
  }

  expect_failures = [var.image_registry_repositories]
}

# 外した sandbox の env を、立ち上げと Identity Center の割当先のメンバーとして受けない。
run "rejects_bootstrap_account_for_retired_sandbox" {
  command = plan

  variables {
    bootstrap_member_account_ids = { sandbox = "111111111111" }
  }

  expect_failures = [var.bootstrap_member_account_ids]
}

run "rejects_identity_center_account_for_retired_sandbox" {
  command = plan

  variables {
    identity_center_instance_arn       = "arn:aws:sso:::instance/ssoins-1234567890abcdef"
    identity_center_member_account_ids = { sandbox = "222222222222" }
  }

  expect_failures = [var.identity_center_member_account_ids]
}
