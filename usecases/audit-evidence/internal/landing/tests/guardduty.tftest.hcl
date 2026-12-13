# GuardDuty の受けの Bucket（audit-evidence/ADR-0106 決定1・4-6・9）。Config の受けの Bucket は landing.tftest.hcl が見る。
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
    id  = "tabp-log-archive-audit-gd-123456789012-ap-northeast-1-an"
    arn = "arn:aws:s3:::tabp-log-archive-audit-gd-123456789012-ap-northeast-1-an"
  }
}

override_resource {
  target = aws_iam_role.replication
  values = { arn = "arn:aws:iam::123456789012:role/tabp-log-archive-audit-gd-replication" }
}

variables {
  name              = "tabp-log-archive-audit-gd"
  kms_key_arn       = "arn:aws:kms:ap-northeast-1:123456789012:key/1234abcd-12ab-34cd-56ef-1234567890ab"
  vault_bucket_name = "tabp-log-archive-audit-123456789012-ap-northeast-1-an"
  guardduty = {
    account_id             = "444444444444"
    detectors              = { "us-east-1" = "bbbb", "ap-northeast-1" = "aaaa" }
    finding_account_ids    = ["666666666666", "444444444444"]
    folder_writer_role_arn = "arn:aws:iam::123456789012:role/tabp-log-archive-ci-apply"
  }
  force_destroy              = false
  permissions_boundary_arn   = "arn:aws:iam::123456789012:policy/tabp-log-archive-ci-boundary-audit-evidence-guardduty"
  access_log_source_name     = "tabp-log-archive-audit-gd-access-log"
  access_log_destination_arn = "arn:aws:logs:ap-northeast-1:123456789012:delivery-destination:tabp-log-archive-audit-access-log"
  notify_topic_arn           = "arn:aws:sns:ap-northeast-1:123456789012:tabp-log-archive-ops-notification"

  landing   = "arn:aws:s3:::tabp-log-archive-audit-gd-123456789012-ap-northeast-1-an"
  vault     = "arn:aws:s3:::tabp-log-archive-audit-123456789012-ap-northeast-1-an"
  writer    = "arn:aws:iam::123456789012:role/tabp-log-archive-ci-apply"
  detectors = ["arn:aws:guardduty:ap-northeast-1:444444444444:detector/aaaa", "arn:aws:guardduty:us-east-1:444444444444:detector/bbbb"]
}

run "bucket" {
  command = apply

  assert {
    condition     = aws_s3_bucket.this.bucket == "tabp-log-archive-audit-gd-123456789012-ap-northeast-1-an" && aws_s3_bucket.this.object_lock_enabled == false
    error_message = "GuardDuty の受けの Bucket が、`<name>-<account>-<region>-an` の Object Lock を持たない Bucket になっていません。"
  }

  assert {
    condition     = output.bucket_name == "tabp-log-archive-audit-gd-123456789012-ap-northeast-1-an"
    error_message = "出力 bucket_name が GuardDuty の受けの Bucket の名前ではありません。"
  }
}

run "folders" {
  command = apply

  assert {
    condition = jsonencode({ for r, o in aws_s3_object.folder : r => [o.bucket, o.key, o.content, o.content_base64, o.source] }) == jsonencode({
      "ap-northeast-1" = ["tabp-log-archive-audit-gd-123456789012-ap-northeast-1-an", "AWSLogs/444444444444/GuardDuty/ap-northeast-1/", null, null, null]
      "us-east-1"      = ["tabp-log-archive-audit-gd-123456789012-ap-northeast-1-an", "AWSLogs/444444444444/GuardDuty/us-east-1/", null, null, null]
    })
    error_message = "folder が、detector のリージョンごとに `AWSLogs/<account>/GuardDuty/<Region>/` の空の object になっていません（audit-evidence/ADR-0106 決定9）。"
  }
}

run "lifecycle" {
  command = apply

  assert {
    condition = [for r in aws_s3_bucket_lifecycle_configuration.this.rule : {
      id         = r.id
      status     = r.status
      days       = try(one(r.expiration).days, null)
      marker     = try(one(r.expiration).expired_object_delete_marker, null)
      noncurrent = try(one(r.noncurrent_version_expiration).noncurrent_days, null)
      multipart  = try(one(r.abort_incomplete_multipart_upload).days_after_initiation, null)
      }] == [
      { id = "expire-after-replication", status = "Enabled", days = 1, marker = false, noncurrent = 1, multipart = null },
      { id = "expire-delete-markers", status = "Enabled", days = 0, marker = true, noncurrent = null, multipart = null },
      { id = "abort-incomplete-multipart-upload", status = "Enabled", days = null, marker = null, noncurrent = null, multipart = 1 },
    ]
    error_message = "GuardDuty の受けの Bucket の lifecycle が、Config の受けの Bucket と同じ失効の日数で、中断した upload の中止を失効のルールから分けた有効なルールに置く形になっていません。"
  }
}

run "replication" {
  command = apply

  assert {
    condition = [for r in aws_s3_bucket_replication_configuration.this.rule : [r.id, r.priority, r.status, one(r.filter).prefix, one(r.destination).bucket, one(one(r.destination).encryption_configuration).replica_kms_key_id, one(r.delete_marker_replication).status, one(one(r.source_selection_criteria).sse_kms_encrypted_objects).status, one(one(r.destination).metrics).status]] == [
      ["guardduty-to-vault-444444444444", 0, "Enabled", "AWSLogs/444444444444/GuardDuty/", var.vault, var.kms_key_arn, "Disabled", "Enabled", "Enabled"],
      ["guardduty-to-vault-666666666666", 1, "Enabled", "AWSLogs/666666666666/GuardDuty/", var.vault, var.kms_key_arn, "Disabled", "Enabled", "Enabled"],
    ]
    error_message = "GuardDuty の受けの Bucket の複製のルールが、finding のアカウントごとに AWSLogs/<アカウント>/GuardDuty/ を証跡の鍵で保管庫へ運ぶ1ルールずつになっていません（key AWSLogs/ を運ばない。audit-evidence/ADR-0106 決定3）。"
  }

  assert {
    condition = jsondecode(aws_iam_role_policy.replication.policy).Statement == [
      { Sid = "ReadSourceBucket", Effect = "Allow", Action = ["s3:GetReplicationConfiguration", "s3:ListBucket"], Resource = var.landing },
      { Sid = "ReadSourceObjects", Effect = "Allow", Action = ["s3:GetObjectLegalHold", "s3:GetObjectRetention", "s3:GetObjectVersionAcl", "s3:GetObjectVersionForReplication", "s3:GetObjectVersionTagging"], Resource = "${var.landing}/*" },
      { Sid = "ReplicateGuardDuty", Effect = "Allow", Action = ["s3:ReplicateObject", "s3:ReplicateTags"], Resource = ["${var.vault}/AWSLogs/444444444444/GuardDuty/*", "${var.vault}/AWSLogs/666666666666/GuardDuty/*"] },
    ]
    error_message = "GuardDuty の複製の role の権限が、受けの Bucket の読み取りと、保管庫の finding のアカウントごとの GuardDuty の prefix への複製だけになっていません（audit-evidence/ADR-0106 決定4）。"
  }

  assert {
    condition     = aws_iam_role.replication.name == "tabp-log-archive-audit-gd-replication" && aws_iam_role.batch_replication.name == "tabp-log-archive-audit-gd-batch-replication"
    error_message = "GuardDuty の受けの Bucket の2つの role の名前が、`<name>-replication`・`<name>-batch-replication` になっていません。"
  }

  assert {
    condition     = aws_iam_role.replication.permissions_boundary == "arn:aws:iam::123456789012:policy/tabp-log-archive-ci-boundary-audit-evidence-guardduty" && aws_iam_role.batch_replication.permissions_boundary == "arn:aws:iam::123456789012:policy/tabp-log-archive-ci-boundary-audit-evidence-guardduty"
    error_message = "GuardDuty の受けの Bucket の2つの role が、渡した permissions boundary を持っていません。"
  }
}

# 複製の prefix は finding のアカウントの集合に追従し、folder は委任管理者のアカウントに追従する。
run "replication_follows_finding_accounts" {
  command = apply

  variables {
    guardduty = {
      account_id             = "555555555555"
      detectors              = { "ap-northeast-1" = "cccc" }
      finding_account_ids    = ["555555555555", "777777777777", "111111111111"]
      folder_writer_role_arn = "arn:aws:iam::123456789012:role/tabp-log-archive-ci-apply"
    }
  }

  assert {
    condition     = [for r in aws_s3_bucket_replication_configuration.this.rule : [r.id, r.priority, one(r.filter).prefix]] == [["guardduty-to-vault-111111111111", 0, "AWSLogs/111111111111/GuardDuty/"], ["guardduty-to-vault-555555555555", 1, "AWSLogs/555555555555/GuardDuty/"], ["guardduty-to-vault-777777777777", 2, "AWSLogs/777777777777/GuardDuty/"]]
    error_message = "GuardDuty の受けの Bucket の複製のルールが、finding のアカウントの集合の AWSLogs/<アカウント>/GuardDuty/ に、重ならない priority で追従していません。"
  }

  assert {
    condition     = jsondecode(aws_iam_role_policy.replication.policy).Statement[2].Resource == ["${var.vault}/AWSLogs/111111111111/GuardDuty/*", "${var.vault}/AWSLogs/555555555555/GuardDuty/*", "${var.vault}/AWSLogs/777777777777/GuardDuty/*"]
    error_message = "GuardDuty の複製の role の宛先が、finding のアカウントの集合に追従していません。"
  }

  assert {
    condition     = [for o in aws_s3_object.folder : o.key] == ["AWSLogs/555555555555/GuardDuty/ap-northeast-1/"]
    error_message = "folder が、finding のアカウントに広がらず委任管理者のアカウントだけに置かれていません（audit-evidence/ADR-0106 決定9）。"
  }

  assert {
    condition     = jsonencode(sort(keys(aws_cloudwatch_metric_alarm.replication))) == jsonencode(["111111111111-delayed", "111111111111-failed", "555555555555-delayed", "555555555555-failed", "777777777777-delayed", "777777777777-failed"])
    error_message = "複製の alarm が、finding のアカウントの規則ごとに失敗と滞りの2つずつになっていません。"
  }
}

run "alarms" {
  command = apply

  assert {
    condition = { for k, a in aws_cloudwatch_metric_alarm.replication : k => [a.alarm_name, a.alarm_description, a.metric_name, a.dimensions.RuleId] } == {
      "444444444444-failed"  = ["tabp-log-archive-audit-gd-replication-444444444444-failed", "GuardDuty の受けの Bucket から保管庫への複製に失敗した版があります。", "OperationsFailedReplication", "guardduty-to-vault-444444444444"]
      "444444444444-delayed" = ["tabp-log-archive-audit-gd-replication-444444444444-delayed", "GuardDuty の受けの Bucket から保管庫への複製が1時間を超えて滞っています。", "ReplicationLatency", "guardduty-to-vault-444444444444"]
      "666666666666-failed"  = ["tabp-log-archive-audit-gd-replication-666666666666-failed", "GuardDuty の受けの Bucket から保管庫への複製に失敗した版があります。", "OperationsFailedReplication", "guardduty-to-vault-666666666666"]
      "666666666666-delayed" = ["tabp-log-archive-audit-gd-replication-666666666666-delayed", "GuardDuty の受けの Bucket から保管庫への複製が1時間を超えて滞っています。", "ReplicationLatency", "guardduty-to-vault-666666666666"]
    }
    error_message = "GuardDuty の受けの Bucket の複製の alarm が、finding のアカウントの規則ごとに、その規則を見る失敗と滞りの2つずつになっていません（audit-evidence/ADR-0106 決定7）。"
  }

  assert {
    condition = alltrue([for a in aws_cloudwatch_metric_alarm.replication : a.dimensions.SourceBucket == "tabp-log-archive-audit-gd-123456789012-ap-northeast-1-an" && a.dimensions.DestinationBucket == "tabp-log-archive-audit-123456789012-ap-northeast-1-an" && alltrue([
      for x in [a.alarm_actions, a.ok_actions, a.insufficient_data_actions] : x == toset([var.notify_topic_arn])
    ])])
    error_message = "GuardDuty の受けの Bucket の複製の alarm が、受けの Bucket と保管庫の組を見て、すべての遷移を入力の Topic へ知らせていません。"
  }
}

run "bucket_policy" {
  command = apply

  assert {
    condition = jsondecode(aws_s3_bucket_policy.this.policy).Version == "2012-10-17" && jsondecode(aws_s3_bucket_policy.this.policy).Statement == [
      { Sid = "DenyInsecureTransport", Effect = "Deny", Principal = "*", Action = "s3:*", Resource = [var.landing, "${var.landing}/*"], Condition = { Bool = { "aws:SecureTransport" = "false" } } },
      { Sid = "DenyObjectWriteByNonService", Effect = "Deny", Principal = "*", Action = "s3:PutObject", Resource = "${var.landing}/*", Condition = { Bool = { "aws:PrincipalIsAWSService" = "false" }, ArnNotEquals = { "aws:PrincipalArn" = var.writer } } },
      { Sid = "DenyObjectDeletion", Effect = "Deny", Principal = "*", Action = ["s3:DeleteObject", "s3:DeleteObjectVersion"], Resource = "${var.landing}/*" },
      { Sid = "DenyFolderWriterOutsideFolders", Effect = "Deny", Principal = "*", Action = "s3:PutObject", NotResource = ["${var.landing}/AWSLogs/444444444444/GuardDuty/ap-northeast-1/", "${var.landing}/AWSLogs/444444444444/GuardDuty/us-east-1/"], Condition = { ArnEquals = { "aws:PrincipalArn" = var.writer } } },
      { Sid = "DenyGuardDutyUnencryptedObjectUploads", Effect = "Deny", Principal = { Service = "guardduty.amazonaws.com" }, Action = "s3:PutObject", Resource = "${var.landing}/*", Condition = { StringNotEquals = { "s3:x-amz-server-side-encryption" = "aws:kms" } } },
      { Sid = "DenyGuardDutyIncorrectEncryptionHeader", Effect = "Deny", Principal = { Service = "guardduty.amazonaws.com" }, Action = "s3:PutObject", Resource = "${var.landing}/*", Condition = { StringNotEquals = { "s3:x-amz-server-side-encryption-aws-kms-key-id" = var.kms_key_arn } } },
      { Sid = "AWSGuardDutyGetBucketLocation", Effect = "Allow", Principal = { Service = "guardduty.amazonaws.com" }, Action = "s3:GetBucketLocation", Resource = var.landing, Condition = { StringEquals = { "aws:SourceAccount" = "444444444444", "aws:SourceArn" = var.detectors } } },
      { Sid = "AWSGuardDutyWrite", Effect = "Allow", Principal = { Service = "guardduty.amazonaws.com" }, Action = "s3:PutObject", Resource = "${var.landing}/*", Condition = { StringEquals = { "aws:SourceAccount" = "444444444444", "aws:SourceArn" = var.detectors } } },
    ]
    error_message = "GuardDuty の受けの Bucket Policy が、folder を書く role を folder の key に限った例外の Deny と、GuardDuty の Deny 2文と Allow 2文になっていません（audit-evidence/ADR-0106 決定6、ADR-0102 決定1・2）。"
  }
}

# 作成の plan で Policy Test が文書を読めるよう、Bucket の ARN は名前から組む。
run "document_known_at_plan" {
  command = plan

  assert {
    condition     = length(jsondecode(aws_s3_bucket_policy.this.policy).Statement) == 8
    error_message = "GuardDuty の受けの Bucket Policy の文書が plan の時点で決まっていません。"
  }
}
