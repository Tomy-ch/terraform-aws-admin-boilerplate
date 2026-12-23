locals {
  name_prefix = "${var.project}-${var.env}"
}

# partition ごとの、既定で有効なリージョン（repository-wide/ADR-0209）。
module "default_regions" {
  source = "../../modules/default-regions"

  home_region = data.aws_region.current.region
}

data "aws_region" "current" {}

data "aws_partition" "current" {
  lifecycle {
    postcondition {
      condition     = contains(keys(module.default_regions.by_partition), self.partition)
      error_message = "partition ${self.partition} は account-baseline の対象の外です（README の unsupported）。"
    }
  }
}

module "account_controls" {
  source = "./internal/account-controls"

  security_contact = var.security_contact
  # 管理アカウントの password policy は organization-baseline の break-glass が持つ。
  manage_password_policy = var.env != "admin"
}

module "regional_controls" {
  source = "./internal/regional-controls"

  name_prefix = local.name_prefix
  regions     = module.default_regions.by_partition[data.aws_partition.current.partition]
}

# 管理アカウントは Inspector の範囲の外なので置かない（account-baseline/ADR-0104 決定2）。
module "registry_scanning" {
  source = "./internal/registry-scanning"
  count  = var.env == "admin" ? 0 : 1

  regions = module.default_regions.used_by_partition[data.aws_partition.current.partition]
}

module "config_recorder" {
  source = "./internal/config-recorder"

  name_prefix    = local.name_prefix
  regions        = module.default_regions.used_by_partition[data.aws_partition.current.partition]
  delivery       = var.config_delivery
  retention_days = var.config_history_retention_days
}

moved {
  from = module.config_recorder[0]
  to   = module.config_recorder
}

# repository-wide/ADR-0210 決定2。
module "project_token" {
  source = "../../modules/project-token"
}
