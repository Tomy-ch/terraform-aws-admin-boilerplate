# kics-scan disable=e592a0c5-5bdb-414c-9066-5dba7cdea370
# e592a0c5（IAM Access Analyzer）: KICS はファイルごとに analyzer の宣言を求める。analyzer はアカウント単位の統制で account-baseline が持つ（usecases/account-baseline/README.md）。撤回: KICS がファイルの外の宣言を数えるようになったとき。

# sample:begin
# このリポジトリの開発に使う組織では、Inspector を止める間、Inspector が書いた BASIC に宣言を合わせる（account-baseline/ADR-0104 の
# 「このリポジトリの運用」）。値は organization-baseline の internal/organization/policies.tf の inspector_on と同じにし、点検の PR は
# 両方を一緒に変える。
locals {
  inspector_on = false
}

# sample:end
# 削除時に Provider は BASIC・規則なしを PUT する（account-baseline/ADR-0104）。削除と置換は PLAN-STATE-* の保護対象。
resource "aws_ecr_registry_scanning_configuration" "this" {
  for_each = var.regions

  # sample:replace-begin
  region    = each.key
  scan_type = local.inspector_on ? "ENHANCED" : "BASIC"
  # sample:replace-with
  # = region    = each.key
  # = scan_type = "ENHANCED"
  # sample:replace-end

  rule {
    scan_frequency = "CONTINUOUS_SCAN"

    repository_filter {
      filter      = "*"
      filter_type = "WILDCARD"
    }
  }
}
