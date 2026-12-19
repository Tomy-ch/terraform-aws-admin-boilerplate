# このリポジトリの開発に使う組織の、security のアカウントの Security Hub CSPM の標準の購読（security-tooling/ADR-0404 の
# 「このリポジトリの運用（公式推奨からの逸脱）」）。値の形は internal/securityhub-standards の Unit Test が見る。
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

# 置く値と外す値のどちらでも通る: 外す値（既定）では module を置かず、置く値では module を1つ置き、使うリージョンの各リージョンに
# 2つの標準を購読する。点検の PR は securityhub_standards_on だけを変える。
run "subscriptions_follow_switch" {
  command = plan

  assert {
    condition = length(module.securityhub_standards) <= 1 && alltrue([for m in module.securityhub_standards : jsonencode(m.subscriptions) == jsonencode({
      "ap-northeast-1" = ["arn:aws:securityhub:::ruleset/cis-aws-foundations-benchmark/v/1.2.0", "arn:aws:securityhub:ap-northeast-1::standards/aws-foundational-security-best-practices/v/1.0.0"]
      "us-east-1"      = ["arn:aws:securityhub:::ruleset/cis-aws-foundations-benchmark/v/1.2.0", "arn:aws:securityhub:us-east-1::standards/aws-foundational-security-best-practices/v/1.0.0"]
    })])
    error_message = "Security Hub CSPM の標準の購読の module が2つ以上あるか、置く値で、使うリージョンの各リージョンに2つの標準を購読していません。"
  }
}
