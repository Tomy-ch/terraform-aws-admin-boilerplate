# sample:begin
# このリポジトリの開発に使う組織では、有効化の policy が GuardDuty を止める間は書き出し先を置かない（security-tooling/ADR-0104 の
# 「このリポジトリの運用」）。true にするのは organization-baseline の guardduty_on が true の後で、入力にしない
# （repository-wide/ADR-0204）。make setup-security-tooling-export-check もこの値を literal として読む。
locals {
  guardduty_export_on = false
}

# sample:end
# 書き出すリージョンは、log-archive の writers.guardduty が許す detector の集合と揃える（security-tooling/ADR-0104）。
module "finding_export" {
  source = "./internal/finding-export"
  count  = local.guardduty_export_on ? 1 : 0 # sample:line

  regions     = module.default_regions.used_by_partition[data.aws_partition.current.partition]
  bucket_name = var.finding_export_bucket_name
  kms_key_arn = var.archive.kms_key_arn
}
