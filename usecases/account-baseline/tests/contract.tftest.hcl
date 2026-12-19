mock_provider "aws" {
  mock_data "aws_caller_identity" {
    defaults = { account_id = "123456789012" }
  }
  mock_data "aws_partition" {
    defaults = { partition = "aws" }
  }
  mock_data "aws_region" {
    defaults = { region = "ap-northeast-1" }
  }
  mock_data "aws_regions" {
    defaults = { names = ["ap-northeast-1", "us-east-1"] }
  }
  mock_data "aws_vpcs" {
    defaults = { ids = [] }
  }
  mock_resource "aws_iam_service_linked_role" {
    defaults = { arn = "arn:aws:iam::123456789012:role/aws-service-role/config.amazonaws.com/AWSServiceRoleForConfig" }
  }
}

variables {
  project = "tabp"
  env     = "dev"
  config_delivery = {
    bucket_name = "tabp-log-archive-audit-evidence-210987654321-ap-northeast-1-an"
    kms_key_arn = "arn:aws:kms:ap-northeast-1:210987654321:key/11111111-2222-3333-4444-555555555555"
  }
  config_history_retention_days = 2557
  security_contact = {
    name          = "Security Team"
    title         = "Security"
    email_address = "security@example.com"
    phone_number  = "+81 3 0000 0000"
  }
}

run "workload_account" {
  command = plan

  assert {
    condition     = length(module.regional_controls.regions) == 17 && contains(module.regional_controls.regions, "ap-northeast-1") && !contains(module.regional_controls.regions, "af-south-1")
    error_message = "リージョンごとの設定が、aws の partition の既定で有効な17のリージョンに置かれていません。"
  }

  assert {
    condition     = module.regional_controls.default_vpc_regions == module.regional_controls.regions
    error_message = "既定の VPC を、リージョンごとの設定と同じ17のリージョンのすべてで読んでいません（account-baseline/ADR-0105 決定3）。"
  }

  assert {
    condition     = module.config_recorder.recorders["ap-northeast-1"] && length([for k, v in module.config_recorder.recorders : k if v]) == 1
    error_message = "Config の recorder が置かれていないか、グローバルな resource を記録するのが provider のリージョンだけになっていません。"
  }

  assert {
    condition     = sort(keys(module.config_recorder.recorders)) == tolist(["ap-northeast-1", "us-east-1"])
    error_message = "Config の recorder が、使うリージョン（provider のリージョンと us-east-1）のちょうど2つに置かれていません。"
  }

  assert {
    condition     = module.config_recorder.delivery[0].bucket_name == var.config_delivery.bucket_name && module.config_recorder.delivery[0].kms_key_arn == var.config_delivery.kms_key_arn
    error_message = "config_delivery が Config の配信先に渡っていません。"
  }

  assert {
    condition     = module.account_controls.password_policy_count == 1
    error_message = "管理アカウントの外で、IAM の password policy を置いていません。"
  }

  assert {
    condition     = length(module.registry_scanning) == 1 && sort(keys(module.registry_scanning[0].configurations)) == tolist(["ap-northeast-1", "us-east-1"])
    error_message = "registry のスキャンの設定が、使うリージョン（provider のリージョンと us-east-1）のちょうど2つに置かれていません（account-baseline/ADR-0104 決定2）。"
  }
}

run "management_account_has_no_password_policy" {
  command = plan

  variables {
    env = "admin"
  }

  assert {
    condition     = module.account_controls.password_policy_count == 0
    error_message = "管理アカウントに password policy を置いています（organization-baseline の break-glass が持つ）。"
  }

  assert {
    condition     = length(module.config_recorder.recorders) > 0
    error_message = "管理アカウントに AWS Config を置いていません。"
  }

  assert {
    condition     = length(module.registry_scanning) == 0
    error_message = "管理アカウントに registry のスキャンの設定を置いています（Inspector の範囲の外。account-baseline/ADR-0104 決定2）。"
  }
}

run "unsupported_partition" {
  command = plan

  override_data {
    target = data.aws_partition.current
    values = { partition = "aws-iso" }
  }

  expect_failures = [data.aws_partition.current]
}

run "every_other_env_has_config_and_password_policy" {
  command = plan

  variables {
    env = "security"
  }

  assert {
    condition     = length(module.config_recorder.recorders) > 0 && module.account_controls.password_policy_count == 1
    error_message = "security に AWS Config か password policy を置いていません。"
  }

  assert {
    condition     = length(module.registry_scanning) == 1 && sort(keys(module.registry_scanning[0].configurations)) == tolist(["ap-northeast-1", "us-east-1"])
    error_message = "security の使うリージョン（ap-northeast-1 と us-east-1）に、registry のスキャンの設定が置かれていません。"
  }
}

run "us_gov_partition" {
  command = plan

  override_data {
    target = data.aws_partition.current
    values = { partition = "aws-us-gov" }
  }

  expect_failures = [data.aws_partition.current]
}

# 使うリージョンは provider のリージョンから組む。東京の外の home でも、recorder は home と us-east-1 にだけ置く。
run "recorder_follows_provider_region" {
  command = plan

  override_data {
    target = data.aws_region.current
    values = { region = "eu-west-1" }
  }

  override_data {
    target = module.config_recorder.data.aws_region.home
    values = { region = "eu-west-1" }
  }

  assert {
    condition     = jsonencode(module.config_recorder.recorders) == jsonencode({ "eu-west-1" = true, "us-east-1" = false })
    error_message = "provider のリージョンが eu-west-1 のとき、Config の recorder が eu-west-1 と us-east-1 だけに置かれ、グローバルな記録が eu-west-1 に無ければなりません。"
  }

  assert {
    condition     = sort(keys(module.registry_scanning[0].configurations)) == tolist(["eu-west-1", "us-east-1"])
    error_message = "provider のリージョンが eu-west-1 のとき、registry のスキャンの設定が eu-west-1 と us-east-1 だけに置かれていません。"
  }
}
