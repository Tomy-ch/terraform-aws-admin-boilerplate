output "ops_notification_permissions_boundary_arn" {
  description = "ops-notification が作る role に付ける permissions boundary の ARN。deployment-identity の permissions_boundary_arns と同じ名前の規則で組む。"
  value       = local.ops_notification_boundary_arn
}

output "audit_evidence_permissions_boundary_arns" {
  description = "audit-evidence が作る Config の組と GuardDuty の組の role に付ける permissions boundary の ARN（config・guardduty）。deployment-identity の permissions_boundary_arns と同じ名前の規則で組む。"
  value       = local.audit_evidence_boundary_arns
}

output "config_delivery" {
  description = "account-baseline の Config の配信先として渡す Bucket の名前と鍵の ARN。"
  value       = local.config_delivery
}

output "ops_ledger" {
  description = "ops-migrate の記録の Bucket の名前と ARN と、記録の鍵の ARN。ops-migrate の plan・apply・照合の起動に渡す。"
  value = {
    bucket_name = module.ops_ledger.bucket_name
    bucket_arn  = module.ops_ledger.bucket_arn
    kms_key_arn = module.ops_ledger.kms_key_arn
  }
}
