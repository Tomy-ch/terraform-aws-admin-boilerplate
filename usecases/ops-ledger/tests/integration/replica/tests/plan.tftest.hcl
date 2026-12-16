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
  mock_resource "aws_kms_key" {
    defaults = { arn = "arn:aws:kms:ap-northeast-1:123456789012:key/1234abcd-12ab-34cd-56ef-1234567890ab" }
  }
  mock_data "aws_kms_alias" {
    defaults = {
      name           = "alias/itolab-sandbox-ops-ledger-access-log"
      target_key_arn = "arn:aws:kms:ap-northeast-1:123456789012:key/2234abcd-12ab-34cd-56ef-1234567890ab"
      target_key_id  = "2234abcd-12ab-34cd-56ef-1234567890ab"
    }
  }
}

# 2つの鍵の ARN を違う値にして、output の取り違えを見分ける。
override_resource {
  target = module.ops_ledger.module.ledger_key.aws_kms_key.this
  values = { arn = "arn:aws:kms:ap-northeast-1:123456789012:key/1111abcd-12ab-34cd-56ef-1234567890ab" }
}

override_resource {
  target = module.ops_ledger.module.access_log.aws_cloudwatch_log_delivery_destination.this
  values = { arn = "arn:aws:logs:ap-northeast-1:123456789012:delivery-destination:itolab-sandbox-ops-ledger-access-log" }
}

override_resource {
  target = module.ops_ledger.module.access_log.aws_cloudwatch_log_group.this
  values = { arn = "arn:aws:logs:ap-northeast-1:123456789012:log-group:itolab-sandbox-ops-ledger-access-log" }
}

override_resource {
  target = module.ops_ledger.module.ledger.aws_s3_bucket.this
  values = {
    id  = "itolab-sandbox-ops-ledger-123456789012-ap-northeast-1-an"
    arn = "arn:aws:s3:::itolab-sandbox-ops-ledger-123456789012-ap-northeast-1-an"
  }
}

variables {
  project              = "itolab"
  integration_role_arn = "arn:aws:iam::123456789012:role/tabp-sandbox-ci-integration"
}

run "names_follow_the_replica_project" {
  command = plan

  assert {
    condition = [output.bucket_name, output.kms_alias_name, output.log_group_name, output.delivery_source_name, output.delivery_destination_name] == [
      "itolab-sandbox-ops-ledger-123456789012-ap-northeast-1-an", "alias/itolab-sandbox-ops-ledger",
      "itolab-sandbox-ops-ledger-access-log", "itolab-sandbox-ops-ledger-access-log", "itolab-sandbox-ops-ledger-access-log",
    ]
    error_message = "Bucket・鍵の alias・Log Group・配送の両端の名前の output が、usecase の付ける名前（<project>-sandbox-ops-ledger…）と違います。"
  }

  assert {
    condition     = data.aws_kms_alias.access_log.name == "alias/itolab-sandbox-ops-ledger-access-log"
    error_message = "アクセスログの鍵を引く alias の名前が、usecase の付ける名前と違います。"
  }
}

# 写しと正本のずれの検査なので、実物の期待残存の宣言を読む（ADR-0702 決定17 の但し書き）。宣言の名前が、名前を返す output に
# 結び付いていること。鍵の data source は module の作成を待つので、mock の apply で値を決める。
run "outputs_match_the_declaration" {
  command = apply

  variables {
    declaration = jsondecode(file("../../../../../scripts/replica-test/expected/ops-ledger.json")).kinds
  }

  assert {
    condition = { for kind in ["kms-alias", "log-group", "log-delivery-source", "log-delivery-destination"] : kind => { for n in var.declaration[kind].names : n.output => "${kind == "kms-alias" ? "alias/" : ""}itolab-${n.name}" } } == {
      kms-alias                = { kms_alias_name = output.kms_alias_name, access_log_kms_alias_name = output.access_log_kms_alias_name }
      log-group                = { log_group_name = output.log_group_name }
      log-delivery-source      = { delivery_source_name = output.delivery_source_name }
      log-delivery-destination = { delivery_destination_name = output.delivery_destination_name }
    }
    error_message = "期待残存の宣言の alias・Log Group・配送の両端の名前が、種類ごとに、同じ名前を返す output に結び付いていません。"
  }

  assert {
    condition     = [for n in var.declaration["s3-bucket"].names : [n.output, "itolab-${n.name}-123456789012-ap-northeast-1-an"]] == [["bucket_name", output.bucket_name]]
    error_message = "期待残存の宣言の Bucket の名前が、Bucket の名前の output（bucket_name）の値に結び付いていません。"
  }

  assert {
    condition     = [for k in var.declaration["kms-key"].keys : [k.arn_output, k.id_output]] == [["kms_key_arn", "kms_key_id"], ["access_log_kms_key_arn", "access_log_kms_key_id"]]
    error_message = "期待残存の宣言の鍵の output の名前が、fixture の鍵の output と違います。"
  }

  assert {
    condition = [output.kms_key_arn, output.kms_key_id, output.access_log_kms_key_arn, output.access_log_kms_key_id] == [
      "arn:aws:kms:ap-northeast-1:123456789012:key/1111abcd-12ab-34cd-56ef-1234567890ab", "1111abcd-12ab-34cd-56ef-1234567890ab",
      "arn:aws:kms:ap-northeast-1:123456789012:key/2234abcd-12ab-34cd-56ef-1234567890ab", "2234abcd-12ab-34cd-56ef-1234567890ab",
    ]
    error_message = "記録の鍵とアクセスログの鍵の ARN と ID の output が、それぞれの鍵の値でありません（取り違えか、ARN と ID の食い違い）。"
  }
}

run "rejects_a_project_without_the_replica_prefix" {
  command = plan

  variables {
    project = "itaeab"
  }

  expect_failures = [var.project]
}

run "rejects_a_project_longer_than_the_bucket_name_allows" {
  command = plan

  variables {
    project = "itol1234567890"
  }

  expect_failures = [var.project]
}

run "rejects_a_role_other_than_the_integration_role" {
  command = plan

  variables {
    integration_role_arn = "arn:aws:iam::123456789012:role/tabp-sandbox-ci-apply"
  }

  expect_failures = [var.integration_role_arn]
}
