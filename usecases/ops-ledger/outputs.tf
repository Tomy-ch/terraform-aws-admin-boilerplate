output "bucket_name" {
  description = "記録の Bucket の名前（`<project>-<env>-ops-ledger-<account_id>-<region>-an`）。ops-migrate が記録を書く先。"
  # 名前は plan で決まり、Bucket Policy の適用の後に返る（書き手が適用前に書き始めない）。
  value = module.ledger.bucket_name
}

output "bucket_arn" {
  description = "記録の Bucket の ARN。書き手と読み手の IAM policy の Resource に使う。"
  value       = module.ledger.bucket_arn
}

output "kms_key_arn" {
  description = "記録を暗号化する鍵の ARN。書き手の IAM policy の、データ鍵の生成の Resource に使う（別のアカウントの主体は、Key Policy と主体の IAM の両方で許す）。"
  value       = module.ledger_key.key_arn
}

output "local_bucket_name" {
  description = "手元の経路の記録の Bucket の名前（`<project>-<env>-ops-local-<account_id>-<region>-an`）。手元の経路の ops-migrate が記録を書く先で、local_kms_key_arn と一組で使う。local_writers が空なら null。"
  value       = one(module.local_ledger[*].bucket_name)
}

output "local_bucket_arn" {
  description = "手元の経路の記録の Bucket の ARN。local_writers が空なら null。"
  value       = one(module.local_ledger[*].bucket_arn)
}

output "local_kms_key_arn" {
  description = "手元の経路の記録を暗号化する鍵の ARN。local_writers が空なら null。"
  value       = one(module.local_ledger_key[*].key_arn)
}
