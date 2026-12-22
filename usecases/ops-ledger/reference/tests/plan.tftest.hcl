mock_provider "aws" {
  mock_data "aws_caller_identity" {
    defaults = { account_id = "123456789012" }
  }
  mock_data "aws_region" {
    defaults = { region = "ap-northeast-1" }
  }
  mock_data "aws_partition" {
    defaults = { partition = "aws" }
  }
}

# plan の時点で決まらない ARN を参照するので、テストで固定の値を与える。
override_resource {
  target = module.ops_ledger.module.ledger_key.aws_kms_key.this
  values = { arn = "arn:aws:kms:ap-northeast-1:123456789012:key/1234abcd-12ab-34cd-56ef-1234567890ab" }
}

override_resource {
  target = module.ops_ledger.module.local_ledger_key[0].aws_kms_key.this
  values = { arn = "arn:aws:kms:ap-northeast-1:123456789012:key/9abcabcd-12ab-34cd-56ef-1234567890ab" }
}

override_resource {
  target = module.ops_ledger.module.access_log_key.aws_kms_key.this
  values = { arn = "arn:aws:kms:ap-northeast-1:123456789012:key/5678abcd-12ab-34cd-56ef-1234567890ab" }
}

override_resource {
  target = module.ops_ledger.module.access_log.aws_cloudwatch_log_delivery_destination.this
  values = { arn = "arn:aws:logs:ap-northeast-1:123456789012:delivery-destination:tabp-log-archive-ops-ledger-access-log" }
}

override_resource {
  target = module.ops_ledger.module.access_log.aws_cloudwatch_log_group.this
  values = { arn = "arn:aws:logs:ap-northeast-1:123456789012:log-group:tabp-log-archive-ops-ledger-access-log" }
}

run "reference_plan" {
  command = plan

  assert {
    condition     = output.bucket_name == "tabp-log-archive-ops-ledger-123456789012-ap-northeast-1-an" && output.local_bucket_name == "tabp-log-archive-ops-local-123456789012-ap-northeast-1-an"
    error_message = "reference の CI の記録と手元の経路の記録の Bucket の名前が、公開名の形になっていません。"
  }
}
