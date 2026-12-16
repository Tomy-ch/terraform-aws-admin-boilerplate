output "region" {
  description = "複製を置いた region。"
  value       = data.aws_region.current.region
}

output "bucket_name" {
  description = "複製の記録の Bucket の名前。"
  value       = module.ops_ledger.bucket_name
}

output "kms_key_arn" {
  description = "複製の記録の鍵の ARN。"
  value       = module.ops_ledger.kms_key_arn
}

output "kms_key_id" {
  description = "複製の記録の鍵の ID。destroy の後の残存の照合に渡す。"
  value       = split("/", module.ops_ledger.kms_key_arn)[1]
}

output "kms_alias_name" {
  description = "複製の記録の鍵の alias の名前。"
  value       = "alias/${local.name}"
}

output "access_log_kms_key_arn" {
  description = "複製のアクセスログの鍵の ARN。"
  value       = data.aws_kms_alias.access_log.target_key_arn
}

output "access_log_kms_key_id" {
  description = "複製のアクセスログの鍵の ID。destroy の後の残存の照合に渡す。"
  value       = data.aws_kms_alias.access_log.target_key_id
}

output "access_log_kms_alias_name" {
  description = "複製のアクセスログの鍵の alias の名前。"
  value       = data.aws_kms_alias.access_log.name
}

output "log_group_name" {
  description = "複製のアクセスログの Log Group の名前。"
  value       = "${local.name}-access-log"
}

output "delivery_source_name" {
  description = "複製の記録の Bucket の delivery source の名前。"
  value       = "${local.name}-access-log"
}

output "delivery_destination_name" {
  description = "複製の delivery destination の名前。"
  value       = "${local.name}-access-log"
}
