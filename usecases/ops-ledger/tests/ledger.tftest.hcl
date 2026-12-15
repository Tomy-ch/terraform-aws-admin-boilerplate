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

# 鍵・delivery destination・Bucket の ARN の validation を通すため、形のある値にする。
override_resource {
  target = module.ledger_key.aws_kms_key.this
  values = { arn = "arn:aws:kms:ap-northeast-1:123456789012:key/1234abcd-12ab-34cd-56ef-1234567890ab" }
}

override_resource {
  target = module.access_log_key.aws_kms_key.this
  values = { arn = "arn:aws:kms:ap-northeast-1:123456789012:key/5678abcd-12ab-34cd-56ef-1234567890ab" }
}

override_resource {
  target = module.access_log.aws_cloudwatch_log_delivery_destination.this
  values = { arn = "arn:aws:logs:ap-northeast-1:123456789012:delivery-destination:tabp-log-archive-ops-ledger-access-log" }
}

override_resource {
  target = module.access_log.aws_cloudwatch_log_group.this
  values = { arn = "arn:aws:logs:ap-northeast-1:123456789012:log-group:tabp-log-archive-ops-ledger-access-log" }
}

override_resource {
  target = aws_s3_bucket.this
  values = {
    id  = "tabp-log-archive-ops-ledger-123456789012-ap-northeast-1-an"
    arn = "arn:aws:s3:::tabp-log-archive-ops-ledger-123456789012-ap-northeast-1-an"
  }
}

variables {
  project                   = "tabp"
  env                       = "log-archive"
  retention_days            = 365
  access_log_retention_days = 365
  writers = {
    dev           = { plan = ["arn:aws:iam::222222222222:role/tabp-dev-ci-ops-plan"], apply = ["arn:aws:iam::222222222222:role/tabp-dev-ci-ops"] }
    "log-archive" = { apply = ["arn:aws:iam::123456789012:role/tabp-log-archive-ci-ops", "arn:aws:iam::123456789012:role/break-glass/tabp-break-glass"] }
  }
  readers = {
    dev = ["arn:aws:iam::222222222222:role/tabp-dev-ci-ops-verify"]
  }
}

# Bucket の名前・保持・暗号化・lifecycle（ops-ledger/ADR-0001・0101）。log-archive は COMPLIANCE で、入力の日数で掛ける。
run "log_archive_bucket" {
  command = apply

  # 既定の 365 と違う有効な日数で、入力の参照を固定する。
  variables {
    retention_days = 731
  }

  assert {
    condition     = aws_s3_bucket.this.bucket == "tabp-log-archive-ops-ledger-123456789012-ap-northeast-1-an" && aws_s3_bucket.this.bucket_namespace == "account-regional" && aws_s3_bucket.this.object_lock_enabled && !aws_s3_bucket.this.force_destroy
    error_message = "Bucket の名前が `<project>-<env>-ops-ledger-<account>-<region>-an` の account regional namespace でないか、Object Lock が無効か、log-archive で force_destroy が有効です。"
  }

  assert {
    condition     = one(aws_s3_bucket_object_lock_configuration.this.rule[0].default_retention).mode == "COMPLIANCE" && one(aws_s3_bucket_object_lock_configuration.this.rule[0].default_retention).days == 731
    error_message = "log-archive の既定の保持が、COMPLIANCE の入力の日数（731）になっていません。"
  }

  assert {
    condition     = aws_s3_bucket_versioning.this.versioning_configuration[0].status == "Enabled"
    error_message = "版が有効になっていません。"
  }

  assert {
    condition = (
      one(aws_s3_bucket_server_side_encryption_configuration.this.rule).apply_server_side_encryption_by_default[0].sse_algorithm == "aws:kms" &&
      one(aws_s3_bucket_server_side_encryption_configuration.this.rule).apply_server_side_encryption_by_default[0].kms_master_key_id == "arn:aws:kms:ap-northeast-1:123456789012:key/1234abcd-12ab-34cd-56ef-1234567890ab" &&
      one(aws_s3_bucket_server_side_encryption_configuration.this.rule).bucket_key_enabled == false
    )
    error_message = "既定の暗号化が、記録の鍵の SSE-KMS で Bucket Key を使わない形になっていません。"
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
      module.access_log.log_group_name == "tabp-log-archive-ops-ledger-access-log" &&
      aws_cloudwatch_log_delivery_source.access_log.log_type == "S3_SERVER_ACCESS_LOGS" &&
      aws_cloudwatch_log_delivery_source.access_log.resource_arn == "arn:aws:s3:::tabp-log-archive-ops-ledger-123456789012-ap-northeast-1-an" &&
      aws_cloudwatch_log_delivery.access_log.delivery_source_name == aws_cloudwatch_log_delivery_source.access_log.name &&
      aws_cloudwatch_log_delivery.access_log.delivery_destination_arn == "arn:aws:logs:ap-northeast-1:123456789012:delivery-destination:tabp-log-archive-ops-ledger-access-log"
    )
    error_message = "サーバーアクセスログが、CloudWatch Logs の Log Group へ配送されていません（ops-ledger/ADR-0103）。"
  }
}

# sandbox は、このユースケースの検証のためだけに置き、GOVERNANCE の1日で掛け、消せる（ops-ledger/ADR-0101）。
run "sandbox_bucket" {
  command = apply

  variables {
    env = "sandbox"
  }

  override_resource {
    target = aws_s3_bucket.this
    values = {
      id  = "tabp-sandbox-ops-ledger-123456789012-ap-northeast-1-an"
      arn = "arn:aws:s3:::tabp-sandbox-ops-ledger-123456789012-ap-northeast-1-an"
    }
  }

  assert {
    condition     = one(aws_s3_bucket_object_lock_configuration.this.rule[0].default_retention).mode == "GOVERNANCE" && one(aws_s3_bucket_object_lock_configuration.this.rule[0].default_retention).days == 1 && aws_s3_bucket.this.force_destroy
    error_message = "sandbox の保持が GOVERNANCE の1日でないか、force_destroy が無効です。"
  }
}

# Bucket Policy（ops-ledger/ADR-0102）。拒否と、env ごとの書き手と読み手の文を、決まった並びで持つ。
run "bucket_policy" {
  command = apply

  assert {
    condition = jsondecode(aws_s3_bucket_policy.this.policy).Statement == [
      { Sid = "DenyInsecureTransport", Effect = "Deny", Principal = "*", Action = "s3:*", Resource = ["arn:aws:s3:::tabp-log-archive-ops-ledger-123456789012-ap-northeast-1-an", "arn:aws:s3:::tabp-log-archive-ops-ledger-123456789012-ap-northeast-1-an/*"], Condition = { Bool = { "aws:SecureTransport" = "false" } } },
      { Sid = "DenyUnconditionalPut", Effect = "Deny", Principal = "*", Action = "s3:PutObject", Resource = "arn:aws:s3:::tabp-log-archive-ops-ledger-123456789012-ap-northeast-1-an/*", Condition = { Null = { "s3:if-none-match" = "true" } } },
      { Sid = "DenyObjectWriteByNonWriter", Effect = "Deny", Principal = "*", Action = "s3:PutObject", Resource = "arn:aws:s3:::tabp-log-archive-ops-ledger-123456789012-ap-northeast-1-an/*", Condition = { ArnNotEquals = { "aws:PrincipalArn" = ["arn:aws:iam::123456789012:role/break-glass/tabp-break-glass", "arn:aws:iam::123456789012:role/tabp-log-archive-ci-ops", "arn:aws:iam::222222222222:role/tabp-dev-ci-ops", "arn:aws:iam::222222222222:role/tabp-dev-ci-ops-plan"] } } },
      { Sid = "DenyObjectDeletion", Effect = "Deny", Principal = "*", Action = ["s3:DeleteObject", "s3:DeleteObjectVersion"], Resource = "arn:aws:s3:::tabp-log-archive-ops-ledger-123456789012-ap-northeast-1-an/*" },
      { Sid = "DenyRetentionAndHold", Effect = "Deny", Principal = "*", Action = ["s3:PutObjectRetention", "s3:PutObjectLegalHold", "s3:BypassGovernanceRetention"], Resource = "arn:aws:s3:::tabp-log-archive-ops-ledger-123456789012-ap-northeast-1-an/*" },
      { Sid = "DenyRetentionOnWrite", Effect = "Deny", Principal = "*", Action = "s3:PutObject", Resource = "arn:aws:s3:::tabp-log-archive-ops-ledger-123456789012-ap-northeast-1-an/*", Condition = { Null = { "s3:object-lock-mode" = "false" } } },
      { Sid = "DenyLegalHoldOnWrite", Effect = "Deny", Principal = "*", Action = "s3:PutObject", Resource = "arn:aws:s3:::tabp-log-archive-ops-ledger-123456789012-ap-northeast-1-an/*", Condition = { Null = { "s3:object-lock-legal-hold" = "false" } } },
      { Sid = "DenyObjectEncryptionOtherThanKms", Effect = "Deny", Principal = "*", Action = "s3:PutObject", Resource = "arn:aws:s3:::tabp-log-archive-ops-ledger-123456789012-ap-northeast-1-an/*", Condition = { Null = { "s3:x-amz-server-side-encryption" = "false" }, StringNotEquals = { "s3:x-amz-server-side-encryption" = "aws:kms" } } },
      { Sid = "DenyObjectEncryptionWithOtherKey", Effect = "Deny", Principal = "*", Action = "s3:PutObject", Resource = "arn:aws:s3:::tabp-log-archive-ops-ledger-123456789012-ap-northeast-1-an/*", Condition = { Null = { "s3:x-amz-server-side-encryption-aws-kms-key-id" = "false" }, StringNotEquals = { "s3:x-amz-server-side-encryption-aws-kms-key-id" = "arn:aws:kms:ap-northeast-1:123456789012:key/1234abcd-12ab-34cd-56ef-1234567890ab" } } },
      { Sid = "DenyObjectEncryptionWithManagedKey", Effect = "Deny", Principal = "*", Action = "s3:PutObject", Resource = "arn:aws:s3:::tabp-log-archive-ops-ledger-123456789012-ap-northeast-1-an/*", Condition = { StringEquals = { "s3:x-amz-server-side-encryption" = "aws:kms" }, Null = { "s3:x-amz-server-side-encryption-aws-kms-key-id" = "true" } } },
      { Sid = "DenyReplication", Effect = "Deny", Principal = "*", Action = ["s3:ReplicateDelete", "s3:ReplicateObject", "s3:ReplicateTags"], Resource = "arn:aws:s3:::tabp-log-archive-ops-ledger-123456789012-ap-northeast-1-an/*" },
      { Sid = "DenyWriteOutsideEnvDev", Effect = "Deny", Principal = "*", Action = "s3:PutObject", NotResource = "arn:aws:s3:::tabp-log-archive-ops-ledger-123456789012-ap-northeast-1-an/dev/*", Condition = { ArnEquals = { "aws:PrincipalArn" = ["arn:aws:iam::222222222222:role/tabp-dev-ci-ops", "arn:aws:iam::222222222222:role/tabp-dev-ci-ops-plan"] } } },
      { Sid = "DenyPlanWriteOutsideManifestDev", Effect = "Deny", Principal = "*", Action = "s3:PutObject", NotResource = "arn:aws:s3:::tabp-log-archive-ops-ledger-123456789012-ap-northeast-1-an/dev/*/manifest.json", Condition = { ArnEquals = { "aws:PrincipalArn" = ["arn:aws:iam::222222222222:role/tabp-dev-ci-ops-plan"] } } },
      { Sid = "DenyWriteOutsideEnvLogArchive", Effect = "Deny", Principal = "*", Action = "s3:PutObject", NotResource = "arn:aws:s3:::tabp-log-archive-ops-ledger-123456789012-ap-northeast-1-an/log-archive/*", Condition = { ArnEquals = { "aws:PrincipalArn" = ["arn:aws:iam::123456789012:role/break-glass/tabp-break-glass", "arn:aws:iam::123456789012:role/tabp-log-archive-ci-ops"] } } },
      { Sid = "AllowPlanWriteDev", Effect = "Allow", Principal = { AWS = ["arn:aws:iam::222222222222:role/tabp-dev-ci-ops-plan"] }, Action = "s3:PutObject", Resource = "arn:aws:s3:::tabp-log-archive-ops-ledger-123456789012-ap-northeast-1-an/dev/*/manifest.json" },
      { Sid = "AllowApplyWriteDev", Effect = "Allow", Principal = { AWS = ["arn:aws:iam::222222222222:role/tabp-dev-ci-ops"] }, Action = "s3:PutObject", Resource = "arn:aws:s3:::tabp-log-archive-ops-ledger-123456789012-ap-northeast-1-an/dev/*" },
      { Sid = "AllowApplyWriteLogArchive", Effect = "Allow", Principal = { AWS = ["arn:aws:iam::123456789012:role/break-glass/tabp-break-glass", "arn:aws:iam::123456789012:role/tabp-log-archive-ci-ops"] }, Action = "s3:PutObject", Resource = "arn:aws:s3:::tabp-log-archive-ops-ledger-123456789012-ap-northeast-1-an/log-archive/*" },
      { Sid = "AllowListDev", Effect = "Allow", Principal = { AWS = ["arn:aws:iam::222222222222:role/tabp-dev-ci-ops-verify"] }, Action = ["s3:ListBucket", "s3:ListBucketVersions"], Resource = "arn:aws:s3:::tabp-log-archive-ops-ledger-123456789012-ap-northeast-1-an", Condition = { StringLike = { "s3:prefix" = ["dev/*"] } } },
      { Sid = "AllowReadDev", Effect = "Allow", Principal = { AWS = ["arn:aws:iam::222222222222:role/tabp-dev-ci-ops-verify"] }, Action = ["s3:GetObject", "s3:GetObjectVersion"], Resource = "arn:aws:s3:::tabp-log-archive-ops-ledger-123456789012-ap-northeast-1-an/dev/*" },
    ]
    error_message = "Bucket Policy が、拒否の11文と、env ごとの書き込みの範囲の拒否（plan は manifest だけ）と書き手と読み手の文の並びになっていません。"
  }
}

# 鍵（ops-ledger/ADR-0201）。同じアカウントの書き手は users.roles、別のアカウントの書き手と読み手は cross_account の入力に分ける。
run "key_users" {
  command = apply

  assert {
    condition = [for s in jsondecode(module.ledger_key.key_policy).Statement : { sid = s.Sid, principal = s.Principal.AWS, action = s.Action, condition = s.Condition } if s.Sid != "AccountKeyAdministration"] == [
      { sid = "RolesViaS3Write0", principal = ["arn:aws:iam::123456789012:role/break-glass/tabp-break-glass"], action = ["kms:GenerateDataKey"], condition = { StringEquals = { "kms:ViaService" = "s3.ap-northeast-1.amazonaws.com" }, StringLike = { "kms:EncryptionContext:aws:s3:arn" = ["arn:aws:s3:::tabp-log-archive-ops-ledger-123456789012-ap-northeast-1-an/log-archive/*"] } } },
      { sid = "RolesViaS3Write1", principal = ["arn:aws:iam::123456789012:role/tabp-log-archive-ci-ops"], action = ["kms:GenerateDataKey"], condition = { StringEquals = { "kms:ViaService" = "s3.ap-northeast-1.amazonaws.com" }, StringLike = { "kms:EncryptionContext:aws:s3:arn" = ["arn:aws:s3:::tabp-log-archive-ops-ledger-123456789012-ap-northeast-1-an/log-archive/*"] } } },
      { sid = "CrossAccountRolesViaS3Read0", principal = ["arn:aws:iam::222222222222:role/tabp-dev-ci-ops-verify"], action = "kms:Decrypt", condition = { StringEquals = { "kms:ViaService" = "s3.ap-northeast-1.amazonaws.com" }, StringLike = { "kms:EncryptionContext:aws:s3:arn" = ["arn:aws:s3:::tabp-log-archive-ops-ledger-123456789012-ap-northeast-1-an/dev/*"] } } },
      { sid = "CrossAccountRolesViaS3Write0", principal = ["arn:aws:iam::222222222222:role/tabp-dev-ci-ops"], action = ["kms:GenerateDataKey"], condition = { StringEquals = { "kms:ViaService" = "s3.ap-northeast-1.amazonaws.com" }, StringLike = { "kms:EncryptionContext:aws:s3:arn" = ["arn:aws:s3:::tabp-log-archive-ops-ledger-123456789012-ap-northeast-1-an/dev/*"] } } },
      { sid = "CrossAccountRolesViaS3Write1", principal = ["arn:aws:iam::222222222222:role/tabp-dev-ci-ops-plan"], action = ["kms:GenerateDataKey"], condition = { StringEquals = { "kms:ViaService" = "s3.ap-northeast-1.amazonaws.com" }, StringLike = { "kms:EncryptionContext:aws:s3:arn" = ["arn:aws:s3:::tabp-log-archive-ops-ledger-123456789012-ap-northeast-1-an/dev/*"] } } },
    ]
    error_message = "鍵の利用者が、書き手（同じアカウントも別のアカウントもデータ鍵の生成だけ）と、別のアカウントの読み手（復号だけ）に分かれていないか、各文の object が自分の env の接頭辞の下に限られていません。"
  }
}
