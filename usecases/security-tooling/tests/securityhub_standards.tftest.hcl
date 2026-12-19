# このリポジトリの開発に使う組織の、security のアカウントの Security Hub CSPM の標準の購読（security-tooling/ADR-0404 の
# 「このリポジトリの運用（公式推奨からの逸脱）」）。点検の間のほかは購読を1つも置かない。置く形は internal/securityhub-standards の
# Unit Test が見る。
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
  project                    = "t4bp"
  archive                    = { bucket_name = "t4bp-log-archive-audit-222222222222-ap-northeast-1-an", kms_key_arn = "arn:aws:kms:ap-northeast-1:222222222222:key/abcdef01-2345-6789-abcd-ef0123456789" }
  permissions_boundary_arn   = "arn:aws:iam::123456789012:policy/t4bp-security-ci-boundary-security-tooling"
  log_retention_days         = 400
  notify_topic_arn           = "arn:aws:sns:ap-northeast-1:123456789012:t4bp-security-ops-notification"
  finding_export_bucket_name = "t4bp-log-archive-audit-gd-222222222222-ap-northeast-1-an"
}

run "no_subscription_outside_check" {
  command = plan

  assert {
    condition     = length(module.securityhub_standards) == 0
    error_message = "点検の間のほか（securityhub_standards_on が false）に、Security Hub CSPM の標準の購読の module が置かれています。"
  }
}
