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

run "statements" {
  command = apply

  assert {
    condition = jsondecode(aws_s3_bucket_policy.this.policy).Statement == [
      { Sid = "DenyInsecureTransport", Effect = "Deny", Principal = "*", Action = "s3:*", Resource = ["arn:aws:s3:::tabp-log-archive-ops-ledger-123456789012-ap-northeast-1-an", "arn:aws:s3:::tabp-log-archive-ops-ledger-123456789012-ap-northeast-1-an/*"], Condition = { Bool = { "aws:SecureTransport" = "false" } } },
      { Sid = "DenyUnconditionalPut", Effect = "Deny", Principal = "*", Action = "s3:PutObject", Resource = "arn:aws:s3:::tabp-log-archive-ops-ledger-123456789012-ap-northeast-1-an/*", Condition = { Null = { "s3:if-none-match" = "true" } } },
      { Sid = "DenyObjectWriteByNonWriter", Effect = "Deny", Principal = "*", Action = "s3:PutObject", Resource = "arn:aws:s3:::tabp-log-archive-ops-ledger-123456789012-ap-northeast-1-an/*", Condition = { ArnNotEquals = { "aws:PrincipalArn" = ["arn:aws:iam::123456789012:role/break-glass/tabp-break-glass", "arn:aws:iam::123456789012:role/tabp-log-archive-ci-ops", "arn:aws:iam::222222222222:role/tabp-dev-ci-ops", "arn:aws:iam::222222222222:role/tabp-dev-ci-ops-plan"] } } },
      { Sid = "DenyObjectDeletion", Effect = "Deny", Principal = "*", Action = ["s3:DeleteObject", "s3:DeleteObjectVersion"], Resource = "arn:aws:s3:::tabp-log-archive-ops-ledger-123456789012-ap-northeast-1-an/*" },
      { Sid = "DenyRetentionAndHold", Effect = "Deny", Principal = "*", Action = ["s3:PutObjectRetention", "s3:PutObjectLegalHold", "s3:BypassGovernanceRetention"], Resource = "arn:aws:s3:::tabp-log-archive-ops-ledger-123456789012-ap-northeast-1-an/*" },
      { Sid = "DenyOtherLockModeOnWrite", Effect = "Deny", Principal = "*", Action = "s3:PutObject", Resource = "arn:aws:s3:::tabp-log-archive-ops-ledger-123456789012-ap-northeast-1-an/*", Condition = { Null = { "s3:object-lock-mode" = "false" }, StringNotEquals = { "s3:object-lock-mode" = "COMPLIANCE" } } },
      { Sid = "DenyShortRetentionOnWrite", Effect = "Deny", Principal = "*", Action = "s3:PutObject", Resource = "arn:aws:s3:::tabp-log-archive-ops-ledger-123456789012-ap-northeast-1-an/*", Condition = { NumericLessThan = { "s3:object-lock-remaining-retention-days" = "731" } } },
      { Sid = "DenyLongRetentionOnWrite", Effect = "Deny", Principal = "*", Action = "s3:PutObject", Resource = "arn:aws:s3:::tabp-log-archive-ops-ledger-123456789012-ap-northeast-1-an/*", Condition = { NumericGreaterThan = { "s3:object-lock-remaining-retention-days" = "731" } } },
      { Sid = "DenyLegalHoldOnWrite", Effect = "Deny", Principal = "*", Action = "s3:PutObject", Resource = "arn:aws:s3:::tabp-log-archive-ops-ledger-123456789012-ap-northeast-1-an/*", Condition = { Null = { "s3:object-lock-legal-hold" = "false" } } },
      { Sid = "DenyObjectEncryptionOtherThanKms", Effect = "Deny", Principal = "*", Action = "s3:PutObject", Resource = "arn:aws:s3:::tabp-log-archive-ops-ledger-123456789012-ap-northeast-1-an/*", Condition = { Null = { "s3:x-amz-server-side-encryption" = "false" }, StringNotEquals = { "s3:x-amz-server-side-encryption" = "aws:kms" } } },
      { Sid = "DenyObjectEncryptionWithOtherKey", Effect = "Deny", Principal = "*", Action = "s3:PutObject", Resource = "arn:aws:s3:::tabp-log-archive-ops-ledger-123456789012-ap-northeast-1-an/*", Condition = { Null = { "s3:x-amz-server-side-encryption-aws-kms-key-id" = "false" }, StringNotEquals = { "s3:x-amz-server-side-encryption-aws-kms-key-id" = "arn:aws:kms:ap-northeast-1:123456789012:key/1234abcd-12ab-34cd-56ef-1234567890ab" } } },
      { Sid = "DenyObjectEncryptionWithManagedKey", Effect = "Deny", Principal = "*", Action = "s3:PutObject", Resource = "arn:aws:s3:::tabp-log-archive-ops-ledger-123456789012-ap-northeast-1-an/*", Condition = { StringEquals = { "s3:x-amz-server-side-encryption" = "aws:kms" }, Null = { "s3:x-amz-server-side-encryption-aws-kms-key-id" = "true" } } },
      { Sid = "DenyReplication", Effect = "Deny", Principal = "*", Action = ["s3:ReplicateDelete", "s3:ReplicateObject", "s3:ReplicateTags"], Resource = "arn:aws:s3:::tabp-log-archive-ops-ledger-123456789012-ap-northeast-1-an/*" },
      { Sid = "DenyWriteOutsideEnvDev", Effect = "Deny", Principal = "*", Action = "s3:PutObject", NotResource = "arn:aws:s3:::tabp-log-archive-ops-ledger-123456789012-ap-northeast-1-an/dev/*", Condition = { ArnEquals = { "aws:PrincipalArn" = ["arn:aws:iam::222222222222:role/tabp-dev-ci-ops", "arn:aws:iam::222222222222:role/tabp-dev-ci-ops-plan"] } } },
      { Sid = "DenyPlanWriteOutsideManifestDev", Effect = "Deny", Principal = "*", Action = "s3:PutObject", NotResource = "arn:aws:s3:::tabp-log-archive-ops-ledger-123456789012-ap-northeast-1-an/dev/*/manifest.json", Condition = { ArnEquals = { "aws:PrincipalArn" = ["arn:aws:iam::222222222222:role/tabp-dev-ci-ops-plan"] } } },
      { Sid = "DenyWriteOutsideEnvLogArchive", Effect = "Deny", Principal = "*", Action = "s3:PutObject", NotResource = "arn:aws:s3:::tabp-log-archive-ops-ledger-123456789012-ap-northeast-1-an/log-archive/*", Condition = { ArnEquals = { "aws:PrincipalArn" = ["arn:aws:iam::123456789012:role/break-glass/tabp-break-glass", "arn:aws:iam::123456789012:role/tabp-log-archive-ci-ops"] } } },
      { Sid = "AllowPlanWriteDev", Effect = "Allow", Principal = { AWS = ["arn:aws:iam::222222222222:role/tabp-dev-ci-ops-plan"] }, Action = "s3:PutObject", Resource = "arn:aws:s3:::tabp-log-archive-ops-ledger-123456789012-ap-northeast-1-an/dev/$${aws:userid}/manifest.json" },
      { Sid = "AllowApplyWriteDev", Effect = "Allow", Principal = { AWS = ["arn:aws:iam::222222222222:role/tabp-dev-ci-ops"] }, Action = "s3:PutObject", Resource = "arn:aws:s3:::tabp-log-archive-ops-ledger-123456789012-ap-northeast-1-an/dev/*" },
      { Sid = "AllowApplyWriteLogArchive", Effect = "Allow", Principal = { AWS = ["arn:aws:iam::123456789012:role/break-glass/tabp-break-glass", "arn:aws:iam::123456789012:role/tabp-log-archive-ci-ops"] }, Action = "s3:PutObject", Resource = "arn:aws:s3:::tabp-log-archive-ops-ledger-123456789012-ap-northeast-1-an/log-archive/*" },
      { Sid = "AllowListDev", Effect = "Allow", Principal = { AWS = ["arn:aws:iam::222222222222:role/tabp-dev-ci-ops", "arn:aws:iam::222222222222:role/tabp-dev-ci-ops-verify"] }, Action = "s3:ListBucketVersions", Resource = "arn:aws:s3:::tabp-log-archive-ops-ledger-123456789012-ap-northeast-1-an", Condition = { StringLike = { "s3:prefix" = ["dev/*"] } } },
      { Sid = "AllowReadDev", Effect = "Allow", Principal = { AWS = ["arn:aws:iam::222222222222:role/tabp-dev-ci-ops", "arn:aws:iam::222222222222:role/tabp-dev-ci-ops-verify"] }, Action = "s3:GetObjectVersion", Resource = "arn:aws:s3:::tabp-log-archive-ops-ledger-123456789012-ap-northeast-1-an/dev/*" },
      { Sid = "AllowListLogArchive", Effect = "Allow", Principal = { AWS = ["arn:aws:iam::123456789012:role/break-glass/tabp-break-glass", "arn:aws:iam::123456789012:role/tabp-log-archive-ci-ops"] }, Action = "s3:ListBucketVersions", Resource = "arn:aws:s3:::tabp-log-archive-ops-ledger-123456789012-ap-northeast-1-an", Condition = { StringLike = { "s3:prefix" = ["log-archive/*"] } } },
      { Sid = "AllowReadLogArchive", Effect = "Allow", Principal = { AWS = ["arn:aws:iam::123456789012:role/break-glass/tabp-break-glass", "arn:aws:iam::123456789012:role/tabp-log-archive-ci-ops"] }, Action = "s3:GetObjectVersion", Resource = "arn:aws:s3:::tabp-log-archive-ops-ledger-123456789012-ap-northeast-1-an/log-archive/*" },
    ]
    error_message = "Bucket Policy が、拒否の13文と、env ごとの書き込みの範囲の拒否（plan は manifest だけ）と、書き手の文（plan は自分の session の manifest だけ）と、読み手と apply の書き手の版の一覧と版 ID の読み取り（s3:ListBucketVersions・s3:GetObjectVersion だけ）の文の並びになっていません。"
  }

  assert {
    condition     = aws_s3_bucket_policy.this.bucket == "tabp-log-archive-ops-ledger-123456789012-ap-northeast-1-an"
    error_message = "Bucket Policy が、この module の Bucket に付いていません。"
  }
}

run "principals" {
  command = plan

  assert {
    condition = output.principals == {
      writers = [
        { env = "dev", arn = "arn:aws:iam::222222222222:role/tabp-dev-ci-ops", role = "apply" },
        { env = "dev", arn = "arn:aws:iam::222222222222:role/tabp-dev-ci-ops-plan", role = "plan" },
        { env = "log-archive", arn = "arn:aws:iam::123456789012:role/break-glass/tabp-break-glass", role = "apply" },
        { env = "log-archive", arn = "arn:aws:iam::123456789012:role/tabp-log-archive-ci-ops", role = "apply" },
      ]
      readers = [
        { env = "dev", arn = "arn:aws:iam::222222222222:role/tabp-dev-ci-ops-verify" },
      ]
    }
    error_message = "principals が、env と role の ARN（書き手は plan か apply か）の組を env と ARN の順に並べた列になっていないか、plan で決まりません。"
  }
}

run "lock_on_write_follows_retention" {
  command = plan
  variables {
    retention     = { mode = "GOVERNANCE", days = 1 }
    force_destroy = true
  }

  assert {
    condition = { for s in jsondecode(aws_s3_bucket_policy.this.policy).Statement : s.Sid => s.Condition if contains(["DenyOtherLockModeOnWrite", "DenyShortRetentionOnWrite", "DenyLongRetentionOnWrite"], s.Sid) } == {
      DenyOtherLockModeOnWrite  = { Null = { "s3:object-lock-mode" = "false" }, StringNotEquals = { "s3:object-lock-mode" = "GOVERNANCE" } }
      DenyShortRetentionOnWrite = { NumericLessThan = { "s3:object-lock-remaining-retention-days" = "1" } }
      DenyLongRetentionOnWrite  = { NumericGreaterThan = { "s3:object-lock-remaining-retention-days" = "1" } }
    }
    error_message = "書き込みの保持の拒否が、入力の既定の mode と日数を比べていません。"
  }
}

run "accepts_reader_in_ledger_account" {
  command = plan
  variables {
    readers = { "log-archive" = ["arn:aws:iam::123456789012:role/tabp-log-archive-ci-ops-verify"], stg = ["arn:aws:iam::333333333333:role/tabp-stg-ci-ops-verify"] }
  }

  assert {
    condition = { for s in jsondecode(aws_s3_bucket_policy.this.policy).Statement : s.Sid => s.Principal.AWS if startswith(s.Sid, "AllowRead") } == {
      AllowReadDev        = ["arn:aws:iam::222222222222:role/tabp-dev-ci-ops"]
      AllowReadLogArchive = ["arn:aws:iam::123456789012:role/break-glass/tabp-break-glass", "arn:aws:iam::123456789012:role/tabp-log-archive-ci-ops", "arn:aws:iam::123456789012:role/tabp-log-archive-ci-ops-verify"]
      AllowReadStg        = ["arn:aws:iam::333333333333:role/tabp-stg-ci-ops-verify"]
    }
    error_message = "読み取りの文が、env ごとに、その env の読み手と apply の書き手（同じアカウントの読み手を含む）を名指していません。"
  }
}

run "rejects_plan_writer_who_is_also_reader" {
  command = plan
  variables {
    readers = { dev = ["arn:aws:iam::222222222222:role/tabp-dev-ci-ops-plan"] }
  }
  expect_failures = [terraform_data.inputs]
}

run "rejects_writer_who_is_also_reader" {
  command = plan
  variables {
    readers = { dev = ["arn:aws:iam::222222222222:role/tabp-dev-ci-ops"] }
  }
  expect_failures = [terraform_data.inputs]
}

run "accepts_excluded_principals_outside_writers_and_readers" {
  command = plan
  variables {
    excluded_principals = ["arn:aws:iam::222222222222:role/break-glass/tabp-break-glass"]
  }

  assert {
    condition     = output.excluded_principals == toset(["arn:aws:iam::222222222222:role/break-glass/tabp-break-glass"]) && !strcontains(aws_s3_bucket_policy.this.policy, "222222222222:role/break-glass")
    error_message = "書き手と読み手に置かない role が、そのまま出力に出ないか、Bucket Policy に名指されています。"
  }
}

run "rejects_writer_in_excluded_principals" {
  command = plan
  variables {
    excluded_principals = ["arn:aws:iam::222222222222:role/tabp-dev-ci-ops-plan"]
  }
  expect_failures = [terraform_data.inputs]
}

run "rejects_reader_in_excluded_principals" {
  command = plan
  variables {
    excluded_principals = ["arn:aws:iam::222222222222:role/tabp-dev-ci-ops-verify"]
  }
  expect_failures = [terraform_data.inputs]
}
