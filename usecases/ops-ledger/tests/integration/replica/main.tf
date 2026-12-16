locals {
  # usecase の名前の導出（usecases/ops-ledger/main.tf の local.name）と同じ形。
  name = "${var.project}-sandbox-ops-ledger"
}

# 書き手は検証の role だけで、env は sandbox の1つ。読み手は置かない（同じアカウントの読み手は usecase の precondition が拒む）。
module "ops_ledger" {
  source = "../../.."

  project = var.project
  env     = "sandbox"
  # sandbox の保持は GOVERNANCE・1日で固定され、この値は使われない。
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
