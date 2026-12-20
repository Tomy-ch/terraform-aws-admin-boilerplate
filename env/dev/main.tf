# workload root は identity root の state を読めないので、permissions boundary の ARN を名前の規則から組む
# （ADR-0102 決定16 のただし書き、deployment-identity/ADR-0201 決定15）。
data "aws_caller_identity" "current" {}

data "aws_partition" "current" {}

locals {
  env = "dev"
  # image-registry の repository の論理名。identity root（env/dev/identity/main.tf）の同じ local と同じ字面にする。identity root が
  # この集合から apply の role の権限を組むので、足すときは identity root の apply を先に終える（deployment-identity/ADR-0201 決定13）。
  image_registry_repositories   = ["app"]
  ops_notification_boundary_arn = "arn:${data.aws_partition.current.partition}:iam::${data.aws_caller_identity.current.account_id}:policy/tabp-${local.env}-ci-boundary-ops-notification"
  image_registry_boundary_arn   = "arn:${data.aws_partition.current.partition}:iam::${data.aws_caller_identity.current.account_id}:policy/tabp-${local.env}-ci-boundary-image-registry"
  # サービス基盤のリポジトリへ引き継ぐ論理名。identity root の同じ local（払い出しの transfer）と、Policy Test の宣言
  # （conftest/plan/decl.json の image_registry.transfers の dev-workload）と同じ字面にする（deployment-identity/ADR-0003 決定7）。引き継ぐ論理名の push の role には共有の boundary を付け、鍵の ECR 経由の grant はサービス基盤の資源の role に許す
  # （deployment-identity/ADR-0201 決定15、image-registry/ADR-0201 の検証方法）。
  image_registry_transferred_repositories = ["app"]
  image_registry_boundary_arns = {
    for k in local.image_registry_repositories : k => contains(local.image_registry_transferred_repositories, k) ? local.image_registry_boundary_arn : "arn:${data.aws_partition.current.partition}:iam::${data.aws_caller_identity.current.account_id}:policy/tabp-${local.env}-ci-boundary-image-registry-${k}"
  }
  # 鍵の ECR 経由の grant を許す role と OIDC provider の ARN は、送り側の公開の名前の規則と一致させる（ADR-0102 決定16）。
  registry_manager_role_arn = "arn:${data.aws_partition.current.partition}:iam::${data.aws_caller_identity.current.account_id}:role/tabp-${local.env}-ci-service-resource"
  github_oidc_provider_arn  = "arn:${data.aws_partition.current.partition}:iam::${data.aws_caller_identity.current.account_id}:oidc-provider/token.actions.githubusercontent.com"
}

module "ops_notification" {
  source = "../../usecases/ops-notification"

  project = "tabp"
  env     = local.env
  # us-east-1 にしか出ない metric の alarm を持つ usecase を呼ばない（root-check の RT107）。
  notify_global_metric_alarms = false
  chat = {
    slack = { team_id = "T0BKS4FL4AV", channel_id = "C0CK6PHQZJR" }
  }
  permissions_boundary_arn = local.ops_notification_boundary_arn
}

data "aws_region" "current" {}

# 組織の ID と管理アカウントの ID は、メンバーアカウントでも組織の読み取りで得る（repository-wide/ADR-0605 決定1）。
data "aws_organizations_organization" "this" {
  return_organization_only = true
}

# ほかのメンバーアカウントの ID は、管理アカウントが RAM で組織へ共有するアカウントの ID の一覧から、完全な ARN で読む
# （repository-wide/ADR-0605 決定2・5）。
data "aws_ssm_parameter" "account_ids" {
  name = "arn:${data.aws_partition.current.partition}:ssm:${data.aws_region.current.region}:${data.aws_organizations_organization.this.master_account_id}:parameter/tabp/organization-baseline/account-ids"
}

locals {
  log_archive_account_id = jsondecode(data.aws_ssm_parameter.account_ids.insecure_value)["log-archive"]
}

# audit-evidence の鍵の ARN は作るまで決まらないので、固定の alias の ARN から引く（audit-evidence/ADR-0201 決定5）。
data "aws_kms_key" "archive" {
  key_id = "arn:${data.aws_partition.current.partition}:kms:${data.aws_region.current.region}:${local.log_archive_account_id}:alias/tabp-log-archive-audit"
}

module "finops" {
  source = "../../usecases/finops"

  project                = "tabp"
  env                    = local.env
  notification_topic_arn = module.ops_notification.topic_arn
  monthly_budget_usd     = 30
  anomaly_threshold_usd  = 30
}

# 代替の連絡先は個人の情報なので、人が置く parameter にだけ持つ（docs/setup/account-baseline.md）。
data "aws_ssm_parameter" "security_contact" {
  name = "/tabp/account-baseline/security-contact"
}

locals {
  # Config の受けの Bucket の名前は audit-evidence の README の固定の名前の規則で組む（audit-evidence/ADR-0106）。鍵は保管庫と同じ鍵である。
  config_delivery = {
    bucket_name = "tabp-log-archive-audit-cfg-${local.log_archive_account_id}-${data.aws_region.current.region}-an"
    kms_key_arn = data.aws_kms_key.archive.arn
  }
}

module "account_baseline" {
  source = "../../usecases/account-baseline"

  project                       = "tabp"
  env                           = local.env
  config_delivery               = local.config_delivery
  config_history_retention_days = 2557
  security_contact              = jsondecode(data.aws_ssm_parameter.security_contact.value)
}

module "image_registry" {
  source = "../../usecases/image-registry"
  providers = {
    aws                    = aws
    aws.shared_key         = aws
    aws.repository         = aws
    aws.project_repository = aws
  }

  project                              = "tabp"
  env                                  = local.env
  github_oidc_provider_arn             = local.github_oidc_provider_arn
  registry_manager_role_arn            = local.registry_manager_role_arn
  permissions_boundary_arn             = local.image_registry_boundary_arn
  repository_permissions_boundary_arns = local.image_registry_boundary_arns
  repositories = { for k in local.image_registry_repositories : k => {
    retained_images = 30
    publisher = {
      owner         = "Tomy-ch"
      owner_id      = "182787471"
      repository    = "go-boilerplate"
      repository_id = "1012007660"
      environment   = "${local.env}-publish"
    }
  } }
}
