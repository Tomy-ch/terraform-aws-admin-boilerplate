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
    defaults = { insecure_value = "{\"log-archive\":\"123456789012\",\"security\":\"333333333333\",\"dev\":\"444444444444\",\"stg\":\"555555555555\",\"prd\":\"666666666666\",\"sandbox\":\"777777777777\"}" }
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
      sandbox       = { plan = "arn:aws:iam::777777777777:role/tabp-sandbox-ci-ops-plan", apply = "arn:aws:iam::777777777777:role/tabp-sandbox-ci-ops-apply", verify = "arn:aws:iam::777777777777:role/tabp-sandbox-ci-ops-verify" }
    }
    error_message = "ops-migrate の role の ARN が、7つの env の、組織の読み取りの管理アカウントと共有のアカウントの ID の一覧のアカウントの <project>-<env>-ci-ops-<plan|apply|verify> になっていません。"
  }

  assert {
    condition     = output.ops_ledger.bucket_name == "tabp-log-archive-ops-ledger-123456789012-ap-northeast-1-an" && output.ops_ledger.bucket_arn == "arn:aws:s3:::tabp-log-archive-ops-ledger-123456789012-ap-northeast-1-an"
    error_message = "記録の Bucket が、このアカウントの tabp-log-archive-ops-ledger の名前になっていません。"
  }
}

