provider "aws" {
  region = "ap-northeast-1"
}

module "ops_ledger" {
  source = "../"

  project                   = "tabp"
  env                       = "log-archive"
  retention_days            = 365
  access_log_retention_days = 365
  writers = {
    dev           = { plan = ["arn:aws:iam::222222222222:role/tabp-dev-ci-ops-plan"], apply = ["arn:aws:iam::222222222222:role/tabp-dev-ci-ops-apply"] }
    "log-archive" = { plan = ["arn:aws:iam::123456789012:role/tabp-log-archive-ci-ops-plan"], apply = ["arn:aws:iam::123456789012:role/tabp-log-archive-ci-ops-apply"] }
  }
  readers = {
    dev           = ["arn:aws:iam::222222222222:role/tabp-dev-ci-ops-verify"]
    "log-archive" = ["arn:aws:iam::123456789012:role/tabp-log-archive-ci-ops-verify"]
  }
  local_writers = {
    dev           = ["arn:aws:iam::222222222222:role/break-glass/tabp-break-glass"]
    "log-archive" = ["arn:aws:iam::123456789012:role/break-glass/tabp-break-glass"]
  }
}

output "bucket_name" {
  description = "reference の記録の Bucket の名前。plan の test が公開名の形を見る。"
  value       = module.ops_ledger.bucket_name
}

output "local_bucket_name" {
  description = "reference の手元の経路の記録の Bucket の名前。plan の test が公開名の形を見る。"
  value       = module.ops_ledger.local_bucket_name
}
