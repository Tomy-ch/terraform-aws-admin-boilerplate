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
    dev           = ["arn:aws:iam::222222222222:role/tabp-dev-ci-ops-plan", "arn:aws:iam::222222222222:role/tabp-dev-ci-ops"]
    "log-archive" = ["arn:aws:iam::123456789012:role/tabp-log-archive-ci-ops"]
  }
  readers = {
    dev = ["arn:aws:iam::222222222222:role/tabp-dev-ci-ops-verify"]
  }
}

output "bucket_name" {
  description = "reference の記録の Bucket の名前。plan の test が公開名の形を見る。"
  value       = module.ops_ledger.bucket_name
}
