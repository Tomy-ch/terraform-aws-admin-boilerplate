output "bucket_names" {
  description = "3つの Bucket の完全な名前。入力と、アカウントと region だけから決まり、鍵と role と付与より前に参照できる。"
  value       = local.bucket_names
}

output "key_alias_names" {
  description = "state の鍵と出力の鍵の alias の名前。入力だけから決まる。"
  value       = local.alias_names
}

output "state_key_arn" {
  description = "state の鍵の ARN。"
  value       = aws_kms_key.state.arn
}

output "output_key_arn" {
  description = "出力の鍵の ARN。"
  value       = aws_kms_key.output.arn
}

output "state_key_policy" {
  description = "state の鍵の Key Policy（JSON の文字列）。テストが文を確かめるための出力。"
  value       = aws_kms_key.state.policy
}

output "output_key_policy" {
  description = "出力の鍵の Key Policy（JSON の文字列）。テストが文を確かめるための出力。"
  value       = aws_kms_key.output.policy
}

output "state_object_writers" {
  description = "state Bucket の Bucket Policy が書き込みを許す主体（modules/s3 の object_writers）。テストが書き手の組を確かめるための出力。"
  value       = module.s3.object_writers
}
