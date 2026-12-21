output "bucket_name" {
  description = "Bucket の名前。名前から組むので plan で決まる。"
  value       = local.bucket_name
  # 書き手が Bucket Policy の適用前に書き始めないよう、この依存が要る。
  depends_on = [aws_s3_bucket_policy.this]
}

output "bucket_arn" {
  description = "Bucket の ARN。名前から組むので plan で決まる。"
  value       = local.bucket_arn
}

output "principals" {
  description = "書き手と読み手の、env と role の ARN の組の列（writers・readers）。書き手の組は、plan か apply かを role に持つ。鍵の利用者をここから組む。"
  value       = { writers = local.writer_pairs, readers = local.reader_pairs }
}

output "excluded_principals" {
  description = "書き手と読み手に置かない role の ARN。usecase が渡した経路の間の拒否の配線を Unit Test が見る。"
  value       = var.excluded_principals
}

output "inputs_id" {
  description = "入力の precondition を持つ resource の ID。鍵の create_after に渡すと、鍵と Key Policy が precondition の後に作られる。"
  value       = terraform_data.inputs.id
}

output "retention" {
  description = "Object Lock の既定の保持（mode と days）。"
  value = {
    mode = one(one(aws_s3_bucket_object_lock_configuration.this.rule).default_retention).mode
    days = one(one(aws_s3_bucket_object_lock_configuration.this.rule).default_retention).days
  }
}

output "force_destroy" {
  description = "destroy のとき保持中の版を含む object を消すか。"
  value       = aws_s3_bucket.this.force_destroy
}

output "kms_key_arn" {
  description = "既定の暗号化が使う鍵の ARN。usecase が渡した鍵の配線を Unit Test が見る。"
  value       = one(one(aws_s3_bucket_server_side_encryption_configuration.this.rule).apply_server_side_encryption_by_default).kms_master_key_id
}

output "access_log_delivery" {
  description = "サーバーアクセスログの delivery source の名前と、配送の宛先の ARN。usecase が渡した配送の配線を Unit Test が見る。"
  value = {
    source_name     = aws_cloudwatch_log_delivery.access_log.delivery_source_name
    destination_arn = aws_cloudwatch_log_delivery.access_log.delivery_destination_arn
  }
}

output "bucket_policy" {
  description = "Bucket Policy の文書。usecase が渡した書き手と読み手の配線を Unit Test が見る。"
  value       = aws_s3_bucket_policy.this.policy
}
