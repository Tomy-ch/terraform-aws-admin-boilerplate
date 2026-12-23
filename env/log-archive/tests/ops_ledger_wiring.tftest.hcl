# ops-migrate の記録の Bucket の配線（repository-wide/ADR-0606 決定12・16）。Bucket Policy の形は Policy Test の
# plan.env_ops_ledger（PLAN-OPL-*）が、この root の mock の plan で見る。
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
  mock_data "aws_organizations_organization" {
    defaults = { id = "o-abcdefghij", master_account_id = "222222222222" }
  }
  mock_data "aws_ssm_parameter" {
    defaults = { insecure_value = "{\"log-archive\":\"123456789012\",\"security\":\"333333333333\",\"dev\":\"444444444444\",\"stg\":\"555555555555\",\"prd\":\"666666666666\"}" }
  }
  mock_data "aws_iam_role" {
    defaults = {
      path = "/aws-service-role/management.chatbot.amazonaws.com/"
      arn  = "arn:aws:iam::123456789012:role/aws-service-role/management.chatbot.amazonaws.com/AWSServiceRoleForAWSChatbot"
    }
  }
}

override_data {
  target = data.aws_ssm_parameter.security_contact
  values = { value = "{}" }
}

override_module {
  target = module.account_baseline
}

# 2つの記録の鍵に、ほかの鍵と違う ARN を plan で与える。公開する鍵の ARN が、それぞれの記録の鍵のものかを見分ける。
override_resource {
  target          = module.ops_ledger.module.ledger_key.aws_kms_key.this
  override_during = plan
  values          = { arn = "arn:aws:kms:ap-northeast-1:123456789012:key/0e0e0e0e-12ab-34cd-56ef-1234567890ab" }
}

override_resource {
  target          = module.ops_ledger.module.local_ledger_key[0].aws_kms_key.this
  override_during = plan
  values          = { arn = "arn:aws:kms:ap-northeast-1:123456789012:key/0f0f0f0f-12ab-34cd-56ef-1234567890ab" }
}

run "ops_roles_follow_the_naming_rule" {
  command = plan

  assert {
    condition = local.ops_role_arns == {
      admin         = { plan = "arn:aws:iam::222222222222:role/tabp-admin-ci-ops-plan", apply = "arn:aws:iam::222222222222:role/tabp-admin-ci-ops-apply", verify = "arn:aws:iam::222222222222:role/tabp-admin-ci-ops-verify" }
      security      = { plan = "arn:aws:iam::333333333333:role/tabp-security-ci-ops-plan", apply = "arn:aws:iam::333333333333:role/tabp-security-ci-ops-apply", verify = "arn:aws:iam::333333333333:role/tabp-security-ci-ops-verify" }
      "log-archive" = { plan = "arn:aws:iam::123456789012:role/tabp-log-archive-ci-ops-plan", apply = "arn:aws:iam::123456789012:role/tabp-log-archive-ci-ops-apply", verify = "arn:aws:iam::123456789012:role/tabp-log-archive-ci-ops-verify" }
      dev           = { plan = "arn:aws:iam::444444444444:role/tabp-dev-ci-ops-plan", apply = "arn:aws:iam::444444444444:role/tabp-dev-ci-ops-apply", verify = "arn:aws:iam::444444444444:role/tabp-dev-ci-ops-verify" }
      stg           = { plan = "arn:aws:iam::555555555555:role/tabp-stg-ci-ops-plan", apply = "arn:aws:iam::555555555555:role/tabp-stg-ci-ops-apply", verify = "arn:aws:iam::555555555555:role/tabp-stg-ci-ops-verify" }
      prd           = { plan = "arn:aws:iam::666666666666:role/tabp-prd-ci-ops-plan", apply = "arn:aws:iam::666666666666:role/tabp-prd-ci-ops-apply", verify = "arn:aws:iam::666666666666:role/tabp-prd-ci-ops-verify" }
    }
    error_message = "ops-migrate の role の ARN が、6つの env の、組織の読み取りの管理アカウントと共有のアカウントの ID の一覧のアカウントの <project>-<env>-ci-ops-<plan|apply|verify> になっていません。"
  }

  assert {
    condition = local.ops_break_glass_arns == {
      admin         = "arn:aws:iam::222222222222:role/break-glass/tabp-break-glass"
      security      = "arn:aws:iam::333333333333:role/break-glass/tabp-break-glass"
      "log-archive" = "arn:aws:iam::123456789012:role/break-glass/tabp-break-glass"
      dev           = "arn:aws:iam::444444444444:role/break-glass/tabp-break-glass"
      stg           = "arn:aws:iam::555555555555:role/break-glass/tabp-break-glass"
      prd           = "arn:aws:iam::666666666666:role/break-glass/tabp-break-glass"
    }
    error_message = "手元の経路の主体が、6つの env のアカウントの break-glass の role（path /break-glass/、名前 tabp-break-glass）になっていません（repository-wide/ADR-0606 決定19）。"
  }

  assert {
    condition     = output.ops_ledger.bucket_name == "tabp-log-archive-ops-ledger-123456789012-ap-northeast-1-an" && output.ops_ledger.bucket_arn == "arn:aws:s3:::tabp-log-archive-ops-ledger-123456789012-ap-northeast-1-an"
    error_message = "記録の Bucket が、このアカウントの tabp-log-archive-ops-ledger の名前になっていません。"
  }

  assert {
    condition     = output.ops_ledger.kms_key_arn == "arn:aws:kms:ap-northeast-1:123456789012:key/0e0e0e0e-12ab-34cd-56ef-1234567890ab"
    error_message = "公開する鍵の ARN が、記録の鍵（module.ops_ledger の ledger_key）の ARN ではありません。"
  }

  assert {
    condition     = output.ops_ledger.local_bucket_name == "tabp-log-archive-ops-local-123456789012-ap-northeast-1-an" && output.ops_ledger.local_bucket_arn == "arn:aws:s3:::tabp-log-archive-ops-local-123456789012-ap-northeast-1-an"
    error_message = "手元の経路の記録の Bucket が、このアカウントの tabp-log-archive-ops-local の名前になっていません（repository-wide/ADR-0606 決定16）。"
  }

  assert {
    condition     = output.ops_ledger.local_kms_key_arn == "arn:aws:kms:ap-northeast-1:123456789012:key/0f0f0f0f-12ab-34cd-56ef-1234567890ab"
    error_message = "公開する手元の経路の鍵の ARN が、手元の経路の記録の鍵（module.ops_ledger の local_ledger_key）の ARN ではありません。"
  }
}

