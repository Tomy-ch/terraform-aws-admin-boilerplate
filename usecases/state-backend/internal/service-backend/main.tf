# サービス基盤のリポジトリの state Bucket・plan の出力の Bucket・apply の出力の Bucket と、state の鍵と出力の鍵
# （state-backend/ADR-0002）。

data "aws_region" "current" {}
data "aws_partition" "current" {}

locals {
  # 本リポジトリの Bucket と alias（<project>-<env>-）と交わらない接頭辞（同 決定5）。
  name_prefix = "${var.project}-svc-${var.env}"
  lock_keys   = toset([for k in var.state_keys : "${k}.tflock"])
  alias_names = { state = "alias/${local.name_prefix}-tfstate", output = "alias/${local.name_prefix}-tfoutput" }
  # account-regional の名前空間の Bucket の完全な名前（AWS の決まりの接尾辞）。3つの module も同じ規則で名前を組む。名前は
  # 付与を待たずに返し、名前を先に要る deployment-identity と循環させない。
  bucket_names = { for k, n in { state = "tfstate", plan = "tfplan", apply = "tfapply" } : k => "${local.name_prefix}-${n}-${data.aws_caller_identity.current.account_id}-${data.aws_region.current.region}-an" }
  # modules/s3 は Bucket の作成を待たせる入力を持たないので、Bucket の名前を付与の識別子に依存させて作成を付与の後に置く。
  # 0文字の切り出しなので名前は変わらない。
  after_grant = substr(var.provisioning_grant, 0, 0)
}

module "s3" {
  source = "../../../../modules/s3"

  name                              = "${local.name_prefix}-tfstate${local.after_grant}"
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
