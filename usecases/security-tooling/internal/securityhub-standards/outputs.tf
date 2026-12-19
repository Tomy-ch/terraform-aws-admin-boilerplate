output "subscriptions" {
  description = "リージョンから、購読した標準の ARN の一覧への対応。usecase の Unit Test が見る。"
  value       = { for r in var.regions : r => sort([aws_securityhub_standards_subscription.foundational[r].standards_arn, aws_securityhub_standards_subscription.cis[r].standards_arn]) }
}
