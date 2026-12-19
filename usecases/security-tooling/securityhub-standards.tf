# このリポジトリの開発に使う組織の、security のアカウントの Security Hub CSPM の標準の購読（security-tooling/ADR-0404 の
# 「このリポジトリの運用（公式推奨からの逸脱）」）。購読を置くのは月に1回の点検の間だけで、置く変更と外す変更は、この値を
# 変える Pull Request である。入力にしない（repository-wide/ADR-0204）。
locals {
  securityhub_standards_on = false
}

module "securityhub_standards" {
  source = "./internal/securityhub-standards"
  count  = local.securityhub_standards_on ? 1 : 0

  regions = module.default_regions.used_by_partition[data.aws_partition.current.partition]
}
