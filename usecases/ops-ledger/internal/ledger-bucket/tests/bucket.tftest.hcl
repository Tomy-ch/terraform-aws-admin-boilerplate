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

override_resource {
  target = aws_s3_bucket.this
  values = {
    id  = "tabp-log-archive-ops-ledger-123456789012-ap-northeast-1-an"
    arn = "arn:aws:s3:::tabp-log-archive-ops-ledger-123456789012-ap-northeast-1-an"
  }
}

variables {
  name          = "tabp-log-archive-ops-ledger"
  kms_key_arn   = "arn:aws:kms:ap-northeast-1:123456789012:key/1234abcd-12ab-34cd-56ef-1234567890ab"
  retention     = { mode = "COMPLIANCE", days = 731 }
  force_destroy = false
  writers = {
    dev           = { plan = ["arn:aws:iam::222222222222:role/tabp-dev-ci-ops-plan"], apply = ["arn:aws:iam::222222222222:role/tabp-dev-ci-ops"] }
    "log-archive" = { apply = ["arn:aws:iam::123456789012:role/tabp-log-archive-ci-ops", "arn:aws:iam::123456789012:role/break-glass/tabp-break-glass"] }
  }
  readers = {
    dev = ["arn:aws:iam::222222222222:role/tabp-dev-ci-ops-verify"]
  }
  access_log_source_name     = "tabp-log-archive-ops-ledger-access-log"
  access_log_destination_arn = "arn:aws:logs:ap-northeast-1:123456789012:delivery-destination:tabp-log-archive-ops-ledger-access-log"
}

run "invariants" {
  command = apply

  assert {
    condition     = aws_s3_bucket.this.bucket == "tabp-log-archive-ops-ledger-123456789012-ap-northeast-1-an" && aws_s3_bucket.this.bucket_namespace == "account-regional" && aws_s3_bucket.this.object_lock_enabled && !aws_s3_bucket.this.force_destroy
    error_message = "Bucket の名前が `<name>-<account>-<region>-an` の account regional namespace でないか、Object Lock が無効か、force_destroy が入力のとおりでありません。"
  }

  assert {
    condition     = one(aws_s3_bucket_object_lock_configuration.this.rule[0].default_retention).mode == "COMPLIANCE" && one(aws_s3_bucket_object_lock_configuration.this.rule[0].default_retention).days == 731
    error_message = "既定の保持が、入力の mode と日数（COMPLIANCE の731日）になっていません。"
  }

  assert {
    condition     = aws_s3_bucket_versioning.this.versioning_configuration[0].status == "Enabled"
    error_message = "版が有効になっていません。"
  }

  assert {
    condition = (
      aws_s3_bucket_public_access_block.this.block_public_acls && aws_s3_bucket_public_access_block.this.block_public_policy &&
      aws_s3_bucket_public_access_block.this.ignore_public_acls && aws_s3_bucket_public_access_block.this.restrict_public_buckets &&
      one(aws_s3_bucket_ownership_controls.this.rule).object_ownership == "BucketOwnerEnforced"
    )
    error_message = "公開の遮断の4つが有効でないか、object の所有が BucketOwnerEnforced でありません。"
  }

  assert {
    condition = (
      one(aws_s3_bucket_server_side_encryption_configuration.this.rule).apply_server_side_encryption_by_default[0].sse_algorithm == "aws:kms" &&
      one(aws_s3_bucket_server_side_encryption_configuration.this.rule).apply_server_side_encryption_by_default[0].kms_master_key_id == "arn:aws:kms:ap-northeast-1:123456789012:key/1234abcd-12ab-34cd-56ef-1234567890ab" &&
      one(aws_s3_bucket_server_side_encryption_configuration.this.rule).bucket_key_enabled == false
    )
    error_message = "既定の暗号化が、入力の鍵の SSE-KMS で Bucket Key を使わない形になっていません。"
  }

  assert {
    condition = (
      [for r in aws_s3_bucket_lifecycle_configuration.this.rule : r.id] == ["expire-noncurrent", "expire-delete-markers"] &&
      length(aws_s3_bucket_lifecycle_configuration.this.rule[0].expiration) == 0 &&
      aws_s3_bucket_lifecycle_configuration.this.rule[0].noncurrent_version_expiration[0].noncurrent_days == 1 &&
      length(aws_s3_bucket_lifecycle_configuration.this.rule[1].expiration) == 1 &&
      aws_s3_bucket_lifecycle_configuration.this.rule[1].expiration[0].expired_object_delete_marker == true &&
      coalesce(aws_s3_bucket_lifecycle_configuration.this.rule[1].expiration[0].days, 0) == 0 &&
      length(aws_s3_bucket_lifecycle_configuration.this.rule[1].noncurrent_version_expiration) == 0
    )
    error_message = "lifecycle が、現在の版を失効させない形（非現在の版と失効した delete marker だけを消す）になっていません。"
  }

  assert {
    condition = (
      aws_cloudwatch_log_delivery_source.access_log.name == "tabp-log-archive-ops-ledger-access-log" &&
      aws_cloudwatch_log_delivery_source.access_log.log_type == "S3_SERVER_ACCESS_LOGS" &&
      aws_cloudwatch_log_delivery_source.access_log.resource_arn == "arn:aws:s3:::tabp-log-archive-ops-ledger-123456789012-ap-northeast-1-an" &&
      aws_cloudwatch_log_delivery.access_log.delivery_source_name == aws_cloudwatch_log_delivery_source.access_log.name &&
      aws_cloudwatch_log_delivery.access_log.delivery_destination_arn == "arn:aws:logs:ap-northeast-1:123456789012:delivery-destination:tabp-log-archive-ops-ledger-access-log"
    )
    error_message = "サーバーアクセスログが、この Bucket の delivery source から入力の宛先へ配送されていません（ops-ledger/ADR-0103）。"
  }

  assert {
    condition     = output.bucket_name == "tabp-log-archive-ops-ledger-123456789012-ap-northeast-1-an" && output.bucket_arn == "arn:aws:s3:::tabp-log-archive-ops-ledger-123456789012-ap-northeast-1-an"
    error_message = "output の Bucket の名前か ARN が、作った Bucket と食い違います。"
  }
}

run "governance_and_force_destroy" {
  command = apply

  variables {
    retention     = { mode = "GOVERNANCE", days = 1 }
    force_destroy = true
  }

  assert {
    condition     = one(aws_s3_bucket_object_lock_configuration.this.rule[0].default_retention).mode == "GOVERNANCE" && one(aws_s3_bucket_object_lock_configuration.this.rule[0].default_retention).days == 1 && aws_s3_bucket.this.force_destroy
    error_message = "既定の保持が入力の GOVERNANCE の1日でないか、force_destroy が入力のとおりに有効でありません。"
  }
}

run "rejects_64_character_name" {
  command = plan

  # 完全な名前は name に `-123456789012-ap-northeast-1-an`（31文字）を足すので、33文字の name で64文字になる。
  variables {
    name = "tabp-log-archive-ops-ledger-abcde"
  }

  expect_failures = [aws_s3_bucket.this]
}

run "accepts_63_character_name" {
  command = plan

  variables {
    name = "tabp-log-archive-ops-ledger-abcd"
  }
}
