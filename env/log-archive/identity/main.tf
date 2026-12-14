# module の project と env は repo-settings がリテラルとして読むので、ここに同じ値を書いて import の ID に使う。
locals {
  project = "tabp"
  env     = "log-archive"
}

module "state_backend" {
  source = "../../../usecases/state-backend"

  # 払い出しは置かない（state-backend/ADR-0002 決定10）。
  provision_service = false

  project                                 = "tabp"
  env                                     = "log-archive"
  state_noncurrent_version_retention_days = 90
  output_reader_permission_set_name       = "tabp-terraform-plan"
  ci_role_arns = {
    plan            = module.deployment_identity.plan_role_arn
    apply           = module.deployment_identity.apply_role_arn
    apply_identity  = module.deployment_identity.apply_identity_role_arn
    unlock_identity = module.deployment_identity.unlock_identity_role_arn
    unlock          = module.deployment_identity.unlock_role_arn
  }
  # v1.0.0 で削除: #141
  break_glass_role_arn = local.break_glass_arn
}

module "deployment_identity" {
  source = "../../../usecases/deployment-identity"

  provision_service = false

  project = "tabp"
  env     = "log-archive"
  github = {
    owner         = "Tomy-ch"
    owner_id      = "182787471"
    repository    = "terraform-aws-boilerplate"
    repository_id = "1370808564"
  }
  state_bucket_arn        = module.state_backend.bucket_arn
  state_key_arn           = module.state_backend.state_key_arn
  output_key_arn          = module.state_backend.output_key_arn
  plan_output_bucket_arn  = module.state_backend.plan_output_bucket_arn
  apply_output_bucket_arn = module.state_backend.apply_output_bucket_arn
  break_glass_arns        = [local.break_glass_arn]
  management_account_id   = data.aws_organizations_organization.this.master_account_id
  # audit-evidence の Config 用と GuardDuty 用の boundary の送信元（deployment-identity/ADR-0201 決定15）。
  audit_evidence_sources = local.audit_evidence_sources

  retiring_guardduty_finding_account_ids = local.retiring_guardduty_finding_account_ids
}

# 送信元の ID は、管理アカウントが RAM で組織へ共有するアカウントの ID の一覧から、完全な ARN で読む（repository-wide/ADR-0605 決定2）。
data "aws_ssm_parameter" "account_ids" {
  name = "arn:${data.aws_partition.current.partition}:ssm:${data.aws_region.current.region}:${data.aws_organizations_organization.this.master_account_id}:parameter/${local.project}/organization-baseline/account-ids"
}

locals {
  account_ids = merge(jsondecode(data.aws_ssm_parameter.account_ids.insecure_value), { admin = data.aws_organizations_organization.this.master_account_id })
  # workload root（env/log-archive/main.tf）の同じ local と同じ字面にする。conftest/hcl/root の検査が一致を見る。
  config_source_envs = ["admin", "security", "log-archive", "dev", "stg", "prd"]
  # GuardDuty の finding の所属アカウント（共有の一覧の全部と管理アカウント）。workload root が audit-evidence の
  # writers.guardduty.finding_account_ids に渡す集合と同じ式にする。
  guardduty_finding_account_ids = toset(values(local.account_ids))
  # GuardDuty の finding の所属アカウントから外す途中の ID。外す前にここへ足し、workload root が旧い alarm を消した後に外す
  # （deployment-identity/ADR-0201 決定13）。
  retiring_guardduty_finding_account_ids = []
  # deployment-identity へそのまま渡す。tests/imports.tftest.hcl がこの値の全体を見る。
  audit_evidence_sources = {
    config_account_ids            = toset([for e in local.config_source_envs : local.account_ids[e]])
    guardduty_finding_account_ids = local.guardduty_finding_account_ids
  }
}

# repository-wide/ADR-0605 決定1。
data "aws_organizations_organization" "this" {
  return_organization_only = true
}

# organization-baseline の member_break_glass_role（name と path）と同じ形。メンバーの root は organization-baseline を呼べない。
locals {
  break_glass_arn = "arn:${data.aws_partition.current.partition}:iam::${data.aws_caller_identity.current.account_id}:role/break-glass/${local.project}-break-glass"
}
