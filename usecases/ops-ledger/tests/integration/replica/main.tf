locals {
  name = "${var.project}-sandbox-ops-ledger"
}

module "ops_ledger" {
  source = "../../.."

  project                   = var.project
  env                       = "sandbox"
  retention_days            = 365
  access_log_retention_days = 365
  writers                   = { sandbox = { apply = [var.integration_role_arn] } }
  readers                   = {}
}

# アクセスログの鍵は usecase の公開 output に無い。alias から引く。
data "aws_kms_alias" "access_log" {
  name = "alias/${local.name}-access-log"

  depends_on = [module.ops_ledger]
}
