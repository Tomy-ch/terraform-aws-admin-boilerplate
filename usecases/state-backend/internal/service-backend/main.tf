# サービス基盤のリポジトリの state Bucket・plan の出力の Bucket・apply の出力の Bucket と、state の鍵と出力の鍵
# （state-backend/ADR-0002）。

data "aws_region" "current" {}
data "aws_partition" "current" {}

locals {
  # 本リポジトリの Bucket と alias（<project>-<env>-）と交わらない接頭辞（同 決定5）。
  name_prefix = "${var.project}-svc-${var.env}"
  lock_keys   = toset([for k in var.state_keys : "${k}.tflock"])
  alias_names = { state = "alias/${local.name_prefix}-tfstate", output = "alias/${local.name_prefix}-tfoutput" }
}

module "s3" {
  source = "../../../../modules/s3"

  name                              = "${local.name_prefix}-tfstate"
  create_after                      = var.provisioning_grant
  noncurrent_version_retention_days = var.state_noncurrent_version_retention_days
  kms_key_arn                       = aws_kms_key.state.arn

  # lock の解除の role は lock の object を消すだけで、state の本体を書けず、版を消せない（同 決定4）。
  object_writers = {
    serviceBackend = { role_arn = var.service_role_arns.backend, keys = setunion(var.state_keys, local.lock_keys), access = "write" }
    serviceUnlock  = { role_arn = var.service_role_arns.unlock, keys = local.lock_keys, access = "delete" }
  }
}

module "plan_output" {
  source = "../plan-output"

  name           = "${local.name_prefix}-tfplan"
  create_after   = var.provisioning_grant
  retention_days = var.plan_output_retention_days
  kms_key_arn    = aws_kms_key.output.arn
  writers = [
    { role_arn = var.service_role_arns.plan, key_prefix = "pr/" },
    { role_arn = var.service_role_arns.plan, key_prefix = "branch/" },
  ]
}

module "apply_output" {
  source = "../plan-output"

  name           = "${local.name_prefix}-tfapply"
  create_after   = var.provisioning_grant
  retention_days = var.plan_output_retention_days
  kms_key_arn    = aws_kms_key.output.arn
  writers        = [{ role_arn = var.service_role_arns.backend, key_prefix = "apply/" }]
}
