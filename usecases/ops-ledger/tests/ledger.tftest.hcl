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
  target = module.ledger.aws_s3_bucket.this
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
    "log-archive" = { plan = ["arn:aws:iam::123456789012:role/tabp-log-archive-ci-ops-plan"], apply = ["arn:aws:iam::123456789012:role/tabp-log-archive-ci-ops", "arn:aws:iam::123456789012:role/break-glass/tabp-break-glass"] }
  }
  readers = {
    dev           = ["arn:aws:iam::222222222222:role/tabp-dev-ci-ops-verify"]
    "log-archive" = ["arn:aws:iam::123456789012:role/tabp-log-archive-ci-ops-verify"]
  }
}

run "log_archive_bucket" {
  command = apply

  # 既定の 365 と違う有効な日数で、入力の参照を固定する。
  variables {
    retention_days = 731
  }

  assert {
    condition     = output.bucket_name == "tabp-log-archive-ops-ledger-123456789012-ap-northeast-1-an" && output.bucket_arn == "arn:aws:s3:::tabp-log-archive-ops-ledger-123456789012-ap-northeast-1-an"
    error_message = "Bucket の名前が `<project>-<env>-ops-ledger-<account>-<region>-an` でないか、ARN がその名前から組まれていません。"
  }

  assert {
    condition     = module.ledger.retention == { mode = "COMPLIANCE", days = 731 } && module.ledger.force_destroy == false
    error_message = "log-archive の既定の保持が COMPLIANCE の入力の日数（731）でないか、force_destroy が有効です。"
  }

  assert {
    condition     = module.ledger.kms_key_arn == "arn:aws:kms:ap-northeast-1:123456789012:key/1234abcd-12ab-34cd-56ef-1234567890ab" && output.kms_key_arn == module.ledger.kms_key_arn
    error_message = "既定の暗号化が、記録の鍵を使っていません。"
  }

  assert {
    condition = (
      module.access_log.log_group_name == "tabp-log-archive-ops-ledger-access-log" &&
      module.ledger.access_log_delivery == {
        source_name     = "tabp-log-archive-ops-ledger-access-log"
        destination_arn = "arn:aws:logs:ap-northeast-1:123456789012:delivery-destination:tabp-log-archive-ops-ledger-access-log"
      }
    )
    error_message = "サーバーアクセスログが、CloudWatch Logs の Log Group へ配送されていません（ops-ledger/ADR-0103）。"
  }
}

# sandbox の Bucket は、このユースケースの検証のためだけに置く（ops-ledger/ADR-0101）。
run "sandbox_bucket" {
  command = apply

  variables {
    env = "sandbox"
  }

  override_resource {
    target = module.ledger.aws_s3_bucket.this
    values = {
      id  = "tabp-sandbox-ops-ledger-123456789012-ap-northeast-1-an"
      arn = "arn:aws:s3:::tabp-sandbox-ops-ledger-123456789012-ap-northeast-1-an"
    }
  }

  assert {
    condition     = module.ledger.retention == { mode = "GOVERNANCE", days = 1 } && module.ledger.force_destroy == true
    error_message = "sandbox の保持が GOVERNANCE の1日でないか、force_destroy が無効です。"
  }
}

# plan の role は manifest だけ、apply の role は `<env>/` の下を書ける（ops-ledger/ADR-0102）。文の完全一致は internal/ledger-bucket/tests/policy.tftest.hcl が持つ。
run "writer_wiring" {
  command = apply

  assert {
    condition = {
      for s in jsondecode(module.ledger.bucket_policy).Statement : s.Sid => [s.Principal.AWS, s.Resource]
      if contains(["AllowPlanWriteDev", "AllowApplyWriteDev", "AllowApplyWriteLogArchive"], s.Sid)
      } == {
      AllowPlanWriteDev         = [["arn:aws:iam::222222222222:role/tabp-dev-ci-ops-plan"], "arn:aws:s3:::tabp-log-archive-ops-ledger-123456789012-ap-northeast-1-an/dev/$${aws:userid}/manifest.json"]
      AllowApplyWriteDev        = [["arn:aws:iam::222222222222:role/tabp-dev-ci-ops"], "arn:aws:s3:::tabp-log-archive-ops-ledger-123456789012-ap-northeast-1-an/dev/*"]
      AllowApplyWriteLogArchive = [["arn:aws:iam::123456789012:role/break-glass/tabp-break-glass", "arn:aws:iam::123456789012:role/tabp-log-archive-ci-ops"], "arn:aws:s3:::tabp-log-archive-ops-ledger-123456789012-ap-northeast-1-an/log-archive/*"]
    }
    error_message = "入力 writers の plan の role に自分の session の manifest だけの書き込みが、apply の role に env の接頭辞の下の書き込みが許されていません。"
  }

  assert {
    condition = {
      for s in jsondecode(module.ledger.bucket_policy).Statement : s.Sid => [s.Condition.ArnEquals["aws:PrincipalArn"], s.NotResource]
      if s.Sid == "DenyPlanWriteOutsideManifestDev"
      } == {
      DenyPlanWriteOutsideManifestDev = [["arn:aws:iam::222222222222:role/tabp-dev-ci-ops-plan"], "arn:aws:s3:::tabp-log-archive-ops-ledger-123456789012-ap-northeast-1-an/dev/*/manifest.json"]
    }
    error_message = "入力 writers の plan の role だけが、manifest の外への書き込みを拒まれていません。"
  }
}

# 拒否の判定は子の precondition が持つ（internal/ledger-bucket/tests/policy.tftest.hcl）。親は入力を変えずに子へ渡す。
run "principals_passed_unchanged" {
  command = plan

  variables {
    readers = {
      dev = ["arn:aws:iam::222222222222:role/tabp-dev-ci-ops-verify", "arn:aws:iam::222222222222:role/tabp-dev-reader"]
      stg = ["arn:aws:iam::333333333333:role/tabp-stg-ci-ops-verify"]
    }
  }

  assert {
    condition = module.ledger.principals == {
      writers = [
        { env = "dev", arn = "arn:aws:iam::222222222222:role/tabp-dev-ci-ops", role = "apply" },
        { env = "dev", arn = "arn:aws:iam::222222222222:role/tabp-dev-ci-ops-plan", role = "plan" },
        { env = "log-archive", arn = "arn:aws:iam::123456789012:role/break-glass/tabp-break-glass", role = "apply" },
        { env = "log-archive", arn = "arn:aws:iam::123456789012:role/tabp-log-archive-ci-ops", role = "apply" },
        { env = "log-archive", arn = "arn:aws:iam::123456789012:role/tabp-log-archive-ci-ops-plan", role = "plan" },
      ]
      readers = [
        { env = "dev", arn = "arn:aws:iam::222222222222:role/tabp-dev-ci-ops-verify" },
        { env = "dev", arn = "arn:aws:iam::222222222222:role/tabp-dev-reader" },
        { env = "stg", arn = "arn:aws:iam::333333333333:role/tabp-stg-ci-ops-verify" },
      ]
    }
    error_message = "入力の writers と readers が、env と role の ARN を変えずに記録の Bucket の module へ渡っていません。"
  }
}

run "key_users" {
  command = apply

  assert {
    condition = [for s in jsondecode(module.ledger_key.key_policy).Statement : { sid = s.Sid, principal = s.Principal.AWS, action = s.Action, condition = s.Condition } if s.Sid != "AccountKeyAdministration"] == [
      { sid = "RolesViaS3ReadWrite0", principal = ["arn:aws:iam::123456789012:role/break-glass/tabp-break-glass"], action = ["kms:Decrypt", "kms:GenerateDataKey"], condition = { StringEquals = { "kms:ViaService" = "s3.ap-northeast-1.amazonaws.com" }, StringLike = { "kms:EncryptionContext:aws:s3:arn" = ["arn:aws:s3:::tabp-log-archive-ops-ledger-123456789012-ap-northeast-1-an/log-archive/*"] } } },
      { sid = "RolesViaS3ReadWrite1", principal = ["arn:aws:iam::123456789012:role/tabp-log-archive-ci-ops"], action = ["kms:Decrypt", "kms:GenerateDataKey"], condition = { StringEquals = { "kms:ViaService" = "s3.ap-northeast-1.amazonaws.com" }, StringLike = { "kms:EncryptionContext:aws:s3:arn" = ["arn:aws:s3:::tabp-log-archive-ops-ledger-123456789012-ap-northeast-1-an/log-archive/*"] } } },
      { sid = "RolesViaS3Write0", principal = ["arn:aws:iam::123456789012:role/tabp-log-archive-ci-ops-plan"], action = ["kms:GenerateDataKey"], condition = { StringEquals = { "kms:ViaService" = "s3.ap-northeast-1.amazonaws.com" }, StringLike = { "kms:EncryptionContext:aws:s3:arn" = ["arn:aws:s3:::tabp-log-archive-ops-ledger-123456789012-ap-northeast-1-an/log-archive/*"] } } },
      { sid = "RolesViaS3ReadPrefix0", principal = ["arn:aws:iam::123456789012:role/tabp-log-archive-ci-ops-verify"], action = "kms:Decrypt", condition = { StringEquals = { "kms:ViaService" = "s3.ap-northeast-1.amazonaws.com" }, StringLike = { "kms:EncryptionContext:aws:s3:arn" = ["arn:aws:s3:::tabp-log-archive-ops-ledger-123456789012-ap-northeast-1-an/log-archive/*"] } } },
      { sid = "CrossAccountRolesViaS3Read0", principal = ["arn:aws:iam::222222222222:role/tabp-dev-ci-ops"], action = "kms:Decrypt", condition = { StringEquals = { "kms:ViaService" = "s3.ap-northeast-1.amazonaws.com" }, StringLike = { "kms:EncryptionContext:aws:s3:arn" = ["arn:aws:s3:::tabp-log-archive-ops-ledger-123456789012-ap-northeast-1-an/dev/*"] } } },
      { sid = "CrossAccountRolesViaS3Read1", principal = ["arn:aws:iam::222222222222:role/tabp-dev-ci-ops-verify"], action = "kms:Decrypt", condition = { StringEquals = { "kms:ViaService" = "s3.ap-northeast-1.amazonaws.com" }, StringLike = { "kms:EncryptionContext:aws:s3:arn" = ["arn:aws:s3:::tabp-log-archive-ops-ledger-123456789012-ap-northeast-1-an/dev/*"] } } },
      { sid = "CrossAccountRolesViaS3Write0", principal = ["arn:aws:iam::222222222222:role/tabp-dev-ci-ops"], action = ["kms:GenerateDataKey"], condition = { StringEquals = { "kms:ViaService" = "s3.ap-northeast-1.amazonaws.com" }, StringLike = { "kms:EncryptionContext:aws:s3:arn" = ["arn:aws:s3:::tabp-log-archive-ops-ledger-123456789012-ap-northeast-1-an/dev/*"] } } },
      { sid = "CrossAccountRolesViaS3Write1", principal = ["arn:aws:iam::222222222222:role/tabp-dev-ci-ops-plan"], action = ["kms:GenerateDataKey"], condition = { StringEquals = { "kms:ViaService" = "s3.ap-northeast-1.amazonaws.com" }, StringLike = { "kms:EncryptionContext:aws:s3:arn" = ["arn:aws:s3:::tabp-log-archive-ops-ledger-123456789012-ap-northeast-1-an/dev/*"] } } },
      { sid = "CrossAccountDescribeKey", principal = ["arn:aws:iam::222222222222:root"], action = "kms:DescribeKey", condition = { StringEquals = { "kms:RequestAlias" = "alias/tabp-log-archive-ops-ledger" } } },
    ]
    error_message = "鍵の利用者が、plan の書き手（データ鍵の生成だけ）、apply の書き手（生成と復号）、読み手（復号だけ）と、別のアカウントの書き手と読み手のアカウントの root への alias 越しの DescribeKey に分かれていないか、各文の object が自分の env の接頭辞の下に限られていません。"
  }
}

# 7つの env の書き手と読み手を、9字の project と長い region の名前で渡し、Bucket Policy の上限（20 KB。Amazon S3 User Guide
# 「Bucket policies for Amazon S3」）と Key Policy の上限（32 KB。AWS KMS Developer Guide「Quotas」）の内に収まるかを測る。
run "policy_lengths_with_seven_envs" {
  command = apply

  variables {
    project = "abcdefghi"
    writers = { for i, e in ["admin", "security", "log-archive", "dev", "stg", "prd", "sandbox"] : e => {
      plan  = ["arn:aws:iam::${e == "log-archive" ? "123456789012" : format("2%011d", i)}:role/abcdefghi-${e}-ci-ops-plan"]
      apply = ["arn:aws:iam::${e == "log-archive" ? "123456789012" : format("2%011d", i)}:role/abcdefghi-${e}-ci-ops-apply"]
    } }
    readers = { for i, e in ["admin", "security", "log-archive", "dev", "stg", "prd", "sandbox"] : e => ["arn:aws:iam::${e == "log-archive" ? "123456789012" : format("2%011d", i)}:role/abcdefghi-${e}-ci-ops-verify"] }
  }

  override_data {
    target = module.ledger.data.aws_region.current
    values = { region = "ap-southeast-5" }
  }

  override_data {
    target = module.ledger_key.data.aws_region.current
    values = { region = "ap-southeast-5" }
  }

  override_resource {
    target = module.ledger.aws_s3_bucket.this
    values = { id = "abcdefghi-log-archive-ops-ledger-123456789012-ap-southeast-5-an" }
  }

  assert {
    condition     = length(module.ledger.bucket_policy) <= 20480 && length(module.ledger_key.key_policy) <= 32768
    error_message = "7つの env で、Bucket Policy が 20,480 文字か、Key Policy が 32,768 文字を超えます: Bucket Policy ${length(module.ledger.bucket_policy)}、Key Policy ${length(module.ledger_key.key_policy)}"
  }
}
