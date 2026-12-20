# GuardDuty の finding の書き出しのリージョン（security-tooling/ADR-0104）。宛先と鍵の値は internal/finding-export の Unit Test が見る。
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

variables {
  project                    = "t4bp"
  archive                    = { bucket_name = "t4bp-log-archive-audit-222222222222-ap-northeast-1-an", kms_key_arn = "arn:aws:kms:ap-northeast-1:222222222222:key/abcdef01-2345-6789-abcd-ef0123456789" }
  finding_export_bucket_name = "t4bp-log-archive-audit-gd-222222222222-ap-northeast-1-an"
  permissions_boundary_arn   = "arn:aws:iam::123456789012:policy/t4bp-security-ci-boundary-security-tooling"
  log_retention_days         = 400
  notify_topic_arn           = "arn:aws:sns:ap-northeast-1:123456789012:t4bp-security-ops-notification"
}

# sample:replace-begin
# 置く値と止める値のどちらでも通る: 止める値（このリポジトリの開発に使う組織の既定。security-tooling/ADR-0104 の
# 「このリポジトリの運用」）では module を置かず、置く値では module を1つ置く。値はテストから読めないので、ファイルの代入の行の
# 字面から読む（読み方は export_switch_follows_enablement_switch と同じ）。数の比較を先に置き、0件のときに残りの条件が黙って
# 真になる形を落とす。
run "used_regions" {
  command = plan

  assert {
    condition     = length(module.finding_export) == (can(regex("(?m)^\\s*guardduty_export_on\\s*=\\s*true[ \\t]*(#.*|//.*|/\\*.*\\*/[ \\t]*)?$", replace(file("export.tf"), "/(?ms)^\\s*/\\*.*?\\*//", ""))) ? 1 : 0) && alltrue([for m in module.finding_export : m.regions == toset(["ap-northeast-1", "us-east-1"])])
    error_message = "書き出し先の module の数が guardduty_export_on の値（true なら1、false なら0）と違うか、置く値で、書き出し先のリージョンが使うリージョン（provider の region と us-east-1）になっていません。"
  }

  assert {
    condition = length(module.finding_export) == (can(regex("(?m)^\\s*guardduty_export_on\\s*=\\s*true[ \\t]*(#.*|//.*|/\\*.*\\*/[ \\t]*)?$", replace(file("export.tf"), "/(?ms)^\\s*/\\*.*?\\*//", ""))) ? 1 : 0) && alltrue([for m in module.finding_export : m.destinations == {
      "ap-northeast-1" = { destination_arn = "arn:aws:s3:::t4bp-log-archive-audit-gd-222222222222-ap-northeast-1-an", kms_key_arn = "arn:aws:kms:ap-northeast-1:222222222222:key/abcdef01-2345-6789-abcd-ef0123456789" }
      "us-east-1"      = { destination_arn = "arn:aws:s3:::t4bp-log-archive-audit-gd-222222222222-ap-northeast-1-an", kms_key_arn = "arn:aws:kms:ap-northeast-1:222222222222:key/abcdef01-2345-6789-abcd-ef0123456789" }
    }])
    error_message = "書き出し先の module の数が guardduty_export_on の値と違うか、置く値で、書き出し先の宛先と鍵が入力 finding_export_bucket_name の Bucket と archive の鍵になっていません。"
  }
}
# sample:replace-with
# = run "used_regions" {
# =   command = plan
# =
# =   assert {
# =     condition     = module.finding_export.regions == toset(["ap-northeast-1", "us-east-1"])
# =     error_message = "書き出し先のリージョンが、使うリージョン（provider の region と us-east-1）になっていません。"
# =   }
# =
# =   assert {
# =     condition = module.finding_export.destinations == {
# =       "ap-northeast-1" = { destination_arn = "arn:aws:s3:::t4bp-log-archive-audit-gd-222222222222-ap-northeast-1-an", kms_key_arn = "arn:aws:kms:ap-northeast-1:222222222222:key/abcdef01-2345-6789-abcd-ef0123456789" }
# =       "us-east-1"      = { destination_arn = "arn:aws:s3:::t4bp-log-archive-audit-gd-222222222222-ap-northeast-1-an", kms_key_arn = "arn:aws:kms:ap-northeast-1:222222222222:key/abcdef01-2345-6789-abcd-ef0123456789" }
# =     }
# =     error_message = "書き出し先の宛先と鍵が、入力 finding_export_bucket_name の Bucket と archive の鍵になっていません。"
# =   }
# = }
# sample:replace-end

# sample:begin
# 戻すときの順（security-tooling/ADR-0104 の「このリポジトリの運用」）: guardduty_export_on が true なら、organization-baseline の
# guardduty_on も true である。どちらも代入の行（コメントの行を除く）がちょうど1つで、値が bool の literal であることと、module の
# 数がその値に従うことも見る。字面は、行頭から始まる /* */ を除いてから代入の行を行頭から読み、値の後ろには行末までのコメント
# だけを許す（true && true などの式を literal と読まない）。
run "export_switch_follows_enablement_switch" {
  command = plan

  assert {
    condition = alltrue([for src in [{
      export = replace(file("export.tf"), "/(?ms)^\\s*/\\*.*?\\*//", "")
      on     = replace(file("../organization-baseline/internal/organization/policies.tf"), "/(?ms)^\\s*/\\*.*?\\*//", "")
      }] : length(regexall("(?m)^\\s*guardduty_export_on\\s*=", src.export)) == 1 && length(regexall("(?m)^\\s*guardduty_export_on\\s*=\\s*(true|false)[ \\t]*(#.*|//.*|/\\*.*\\*/[ \\t]*)?$", src.export)) == 1 &&
      length(regexall("(?m)^\\s*guardduty_on\\s*=", src.on)) == 1 && length(regexall("(?m)^\\s*guardduty_on\\s*=\\s*(true|false)[ \\t]*(#.*|//.*|/\\*.*\\*/[ \\t]*)?$", src.on)) == 1 &&
      length(module.finding_export) == length(regexall("(?m)^\\s*guardduty_export_on\\s*=\\s*true[ \\t]*(#.*|//.*|/\\*.*\\*/[ \\t]*)?$", src.export)) &&
      (length(module.finding_export) == 0 || length(regexall("(?m)^\\s*guardduty_on\\s*=\\s*true[ \\t]*(#.*|//.*|/\\*.*\\*/[ \\t]*)?$", src.on)) == 1)
    ])
    error_message = "guardduty_export_on か organization-baseline の guardduty_on の代入の行がちょうど1つの bool の literal ではないか、書き出し先の module の数が guardduty_export_on の値と違うか、書き出し先を置くのに guardduty_on が true ではありません（書き出し先は、有効化の policy が GuardDuty を有効にした後に置く）。"
  }
}

# sample:end
run "unsupported_partition" {
  command = plan

  override_data {
    target = data.aws_partition.current
    values = { partition = "aws-cn" }
  }

  expect_failures = [data.aws_partition.current]
}
