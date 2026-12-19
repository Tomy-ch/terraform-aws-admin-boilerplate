# security のアカウントの Security Hub CSPM の標準の購読（security-tooling/ADR-0404 の「このリポジトリの運用（公式推奨からの逸脱）」）。
mock_provider "aws" {
  mock_data "aws_partition" {
    defaults = { partition = "aws" }
  }
}

variables {
  regions = ["ap-northeast-1", "us-east-1"]
}

run "two_standards_per_region" {
  command = plan

  assert {
    condition = jsonencode({ for r, s in aws_securityhub_standards_subscription.foundational : r => [s.region, s.standards_arn] }) == jsonencode({
      "ap-northeast-1" = ["ap-northeast-1", "arn:aws:securityhub:ap-northeast-1::standards/aws-foundational-security-best-practices/v/1.0.0"]
      "us-east-1"      = ["us-east-1", "arn:aws:securityhub:us-east-1::standards/aws-foundational-security-best-practices/v/1.0.0"]
    })
    error_message = "AWS Foundational Security Best Practices v1.0.0 の購読が、regions の各リージョンに1つずつ、そのリージョンの標準の ARN で置かれていません。"
  }

  assert {
    condition = jsonencode({ for r, s in aws_securityhub_standards_subscription.cis : r => [s.region, s.standards_arn] }) == jsonencode({
      "ap-northeast-1" = ["ap-northeast-1", "arn:aws:securityhub:::ruleset/cis-aws-foundations-benchmark/v/1.2.0"]
      "us-east-1"      = ["us-east-1", "arn:aws:securityhub:::ruleset/cis-aws-foundations-benchmark/v/1.2.0"]
    })
    error_message = "CIS AWS Foundations Benchmark v1.2.0 の購読が、regions の各リージョンに1つずつ置かれていません。"
  }
}

run "single_region" {
  command = plan

  variables {
    regions = ["us-east-1"]
  }

  assert {
    condition     = keys(aws_securityhub_standards_subscription.foundational) == ["us-east-1"] && keys(aws_securityhub_standards_subscription.cis) == ["us-east-1"]
    error_message = "regions が us-east-1 だけのとき、2つの標準の購読が us-east-1 にだけ置かれていません。"
  }
}

run "empty_regions_rejected" {
  command = plan

  variables {
    regions = []
  }

  expect_failures = [var.regions]
}

run "non_region_rejected" {
  command = plan

  variables {
    regions = ["global"]
  }

  expect_failures = [var.regions]
}

run "one_non_region_rejected" {
  command = plan

  variables {
    regions = ["us-east-1", "global"]
  }

  expect_failures = [var.regions]
}
