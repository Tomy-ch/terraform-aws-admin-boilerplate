output "bucket_name" {
  description = "記録の Bucket の名前（`<project>-<env>-ops-ledger-<account_id>-<region>-an`）。ops-migrate が記録を書く先。"
  value       = local.bucket_name
  # Bucket 名は plan で決まるため、書き手が Bucket Policy の適用前に書き始めないよう、この依存が要る。
  depends_on = [aws_s3_bucket_policy.this]
}

output "bucket_arn" {
  description = "記録の Bucket の ARN。書き手と読み手の IAM policy の Resource に使う。"
  value       = local.bucket_arn
}

output "kms_key_arn" {
  description = "記録を暗号化する鍵の ARN。書き手の IAM policy の、データ鍵の生成の Resource に使う（別のアカウントの主体は、Key Policy と主体の IAM の両方で許す）。"
  value       = module.ledger_key.key_arn
}
