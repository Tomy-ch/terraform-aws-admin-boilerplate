# このリポジトリの開発に使う組織の、security のアカウントの Security Hub CSPM の標準の購読（security-tooling/ADR-0404 の
# 「このリポジトリの運用（公式推奨からの逸脱）」）。hub は委任管理者の指定が有効にしたもので、ここでは持たない（同 決定2）。
resource "aws_securityhub_standards_subscription" "foundational" {
  for_each = var.regions

  region        = each.key
  standards_arn = "arn:${data.aws_partition.current.partition}:securityhub:${each.key}::standards/aws-foundational-security-best-practices/v/1.0.0"
}

# CIS の ARN はリージョンを持たない（ruleset）。購読はリージョンごとに在る。
resource "aws_securityhub_standards_subscription" "cis" {
  for_each = var.regions

  region        = each.key
  standards_arn = "arn:${data.aws_partition.current.partition}:securityhub:::ruleset/cis-aws-foundations-benchmark/v/1.2.0"
}

data "aws_partition" "current" {}
