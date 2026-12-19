mock_provider "aws" {
  # attachment の policy_arn は ARN の形を検証するので、mock の policy の ARN を ARN の形にする。
  mock_resource "aws_iam_policy" {
    defaults = { arn = "arn:aws:iam::123456789012:policy/mock" }
  }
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
  project                   = "tabp"
  env                       = "dev"
  github                    = { owner = "octo-org", owner_id = "123456", repository = "octo-repo", repository_id = "456789" }
  state_bucket_arn          = "arn:aws:s3:::tabp-dev-tfstate-123456789012-ap-northeast-1-an"
  state_key_arn             = "arn:aws:kms:ap-northeast-1:123456789012:key/abcdef01-2345-6789-abcd-ef0123456789"
  output_key_arn            = "arn:aws:kms:ap-northeast-1:123456789012:key/5678abcd-2345-6789-abcd-ef0123456789"
  plan_output_bucket_arn    = "arn:aws:s3:::tabp-dev-tfplan-123456789012-ap-northeast-1-an"
  apply_output_bucket_arn   = "arn:aws:s3:::tabp-dev-tfapply-123456789012-ap-northeast-1-an"
  break_glass_arns          = ["arn:aws:iam::123456789012:role/break-glass/tabp-break-glass"]
  provision_service         = false
  log_archive_account_id    = "333333333333"
  ops_ledger_key_lookup     = true
  ops_ledger_key_account_id = "333333333333"

  ledger_key = "arn:aws:kms:ap-northeast-1:333333333333:key/9999abcd-12ab-34cd-56ef-1234567890ab"
}

run "stage_2_names_the_ledger_key" {
  command = plan

  override_data {
    target = data.aws_kms_key.ops_ledger
    values = { arn = "arn:aws:kms:ap-northeast-1:333333333333:key/9999abcd-12ab-34cd-56ef-1234567890ab", aws_account_id = "333333333333", enabled = true, key_state = "Enabled" }
  }

  assert {
    condition     = length(data.aws_kms_key.ops_ledger) == 1 && data.aws_kms_key.ops_ledger[0].key_id == "arn:aws:kms:ap-northeast-1:333333333333:alias/tabp-log-archive-ops-ledger"
    error_message = "段2 で、記録の鍵を log-archive のアカウントの記録の鍵の alias の ARN から引いていません。"
  }

  assert {
    condition = [for k in ["ops_plan", "ops_apply", "ops_verify"] : [for s in jsondecode(module.github_oidc.role_policies[k]).Statement : s.Resource if contains(["UseLedgerKey", "DecryptLedger"], try(s.Sid, ""))]] == [
      [var.ledger_key], [var.ledger_key], [var.ledger_key],
    ]
    error_message = "段2 の ops-migrate の3つの role の鍵の文が、引いた記録の鍵の完全な ARN を1つずつ名指していません。"
  }
}

run "stage_2_rejects_key_of_other_account" {
  command = plan

  override_data {
    target = data.aws_kms_key.ops_ledger
    values = { arn = "arn:aws:kms:ap-northeast-1:444444444444:key/9999abcd-12ab-34cd-56ef-1234567890ab", aws_account_id = "444444444444", enabled = true, key_state = "Enabled" }
  }

  expect_failures = [data.aws_kms_key.ops_ledger]
}

run "stage_2_rejects_disabled_key" {
  command = plan

  override_data {
    target = data.aws_kms_key.ops_ledger
    values = { arn = "arn:aws:kms:ap-northeast-1:333333333333:key/9999abcd-12ab-34cd-56ef-1234567890ab", aws_account_id = "333333333333", enabled = false, key_state = "Disabled" }
  }

  expect_failures = [data.aws_kms_key.ops_ledger]
}

run "stage_2_rejects_key_pending_deletion" {
  command = plan

  override_data {
    target = data.aws_kms_key.ops_ledger
    values = { arn = "arn:aws:kms:ap-northeast-1:333333333333:key/9999abcd-12ab-34cd-56ef-1234567890ab", aws_account_id = "333333333333", enabled = false, key_state = "PendingDeletion" }
  }

  expect_failures = [data.aws_kms_key.ops_ledger]
}

# enabled だけが真で key_state が Enabled でない鍵も拒む（key_state の検査が enabled に畳まれていないこと）。
run "stage_2_rejects_enabled_flag_with_other_state" {
  command = plan

  override_data {
    target = data.aws_kms_key.ops_ledger
    values = { arn = "arn:aws:kms:ap-northeast-1:333333333333:key/9999abcd-12ab-34cd-56ef-1234567890ab", aws_account_id = "333333333333", enabled = true, key_state = "PendingImport" }
  }

  expect_failures = [data.aws_kms_key.ops_ledger]
}

run "stage_1_reads_no_key" {
  command = plan

  variables {
    ops_ledger_key_lookup = false
  }

  assert {
    condition     = length(data.aws_kms_key.ops_ledger) == 0
    error_message = "段1 で記録の鍵を読んでいます。"
  }

  assert {
    condition = alltrue([for k in ["ops_plan", "ops_apply", "ops_verify"] : alltrue([
      for s in jsondecode(module.github_oidc.role_policies[k]).Statement : !anytrue([for a in flatten([s.Action]) : contains(["kms:GenerateDataKey", "kms:Decrypt"], a)])
    ])])
    error_message = "段1 の ops-migrate の role に、記録の鍵の文があります。"
  }
}

# log-archive の role は記録の鍵の Key Policy が名指すので、段2 にしない。記録のアカウントが無ければ alias の ARN を組めない。
run "rejects_stage_2_in_log_archive" {
  command = plan

  variables {
    env                     = "log-archive"
    state_bucket_arn        = "arn:aws:s3:::tabp-log-archive-tfstate-123456789012-ap-northeast-1-an"
    plan_output_bucket_arn  = "arn:aws:s3:::tabp-log-archive-tfplan-123456789012-ap-northeast-1-an"
    apply_output_bucket_arn = "arn:aws:s3:::tabp-log-archive-tfapply-123456789012-ap-northeast-1-an"
    audit_evidence_sources  = { config_account_ids = ["111111111111"], guardduty_finding_account_ids = ["111111111111"] }
  }

  expect_failures = [var.ops_ledger_key_lookup]
}

run "rejects_stage_2_without_key_account" {
  command = plan

  variables {
    ops_ledger_key_account_id = null
  }

  expect_failures = [var.ops_ledger_key_lookup]
}

# 鍵を探す ID は、記録のアカウント（log_archive_account_id）と別に受け、返った鍵のアカウントもその ID と照らす。
run "stage_2_checks_key_against_key_account" {
  command = plan

  variables {
    ops_ledger_key_account_id = "444444444444"
  }

  override_data {
    target = data.aws_kms_key.ops_ledger
    values = { arn = "arn:aws:kms:ap-northeast-1:333333333333:key/9999abcd-12ab-34cd-56ef-1234567890ab", aws_account_id = "333333333333", enabled = true, key_state = "Enabled" }
  }

  expect_failures = [data.aws_kms_key.ops_ledger]
}

run "rejects_malformed_key_account" {
  command = plan

  variables {
    ops_ledger_key_account_id = "33333333333"
  }

  expect_failures = [var.ops_ledger_key_account_id]
}

# key_state だけが Enabled で enabled が偽の鍵も拒む（enabled の検査が key_state に畳まれていないこと）。
run "stage_2_rejects_disabled_flag_with_enabled_state" {
  command = plan

  override_data {
    target = data.aws_kms_key.ops_ledger
    values = { arn = "arn:aws:kms:ap-northeast-1:333333333333:key/9999abcd-12ab-34cd-56ef-1234567890ab", aws_account_id = "333333333333", enabled = false, key_state = "Enabled" }
  }

  expect_failures = [data.aws_kms_key.ops_ledger]
}
