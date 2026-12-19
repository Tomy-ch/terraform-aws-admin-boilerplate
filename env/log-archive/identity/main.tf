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
    owner               = "Tomy-ch"
    owner_id            = "182787471"
    repository          = "terraform-aws-admin-boilerplate"
    repository_id       = "1370808564"
    previous_repository = "terraform-aws-boilerplate"
  }
  state_bucket_arn        = module.state_backend.bucket_arn
  state_key_arn           = module.state_backend.state_key_arn
  output_key_arn          = local.retiring_output_key_arn
  plan_output_bucket_arn  = module.state_backend.plan_output_bucket_arn
  apply_output_bucket_arn = module.state_backend.apply_output_bucket_arn
  break_glass_arns        = [local.break_glass_arn]
  management_account_id   = data.aws_organizations_organization.this.master_account_id
  # audit-evidence の Config 用と GuardDuty 用の boundary の送信元（deployment-identity/ADR-0201 決定15）。
  audit_evidence_sources = local.audit_evidence_sources
}

# 送信元の ID は、管理アカウントが RAM で組織へ共有するアカウントの ID の一覧から、完全な ARN で読む（repository-wide/ADR-0605 決定2）。
data "aws_ssm_parameter" "account_ids" {
  name = "arn:${data.aws_partition.current.partition}:ssm:${data.aws_region.current.region}:${data.aws_organizations_organization.this.master_account_id}:parameter/${local.project}/organization-baseline/account-ids"

  lifecycle {
    # 退役の env の ID は、この root の退役が済むまで共有の一覧から引く（docs/setup/audit-evidence.md の 6）。
    postcondition {
      condition     = alltrue([for e in local.guardduty_retired_envs : contains(keys(jsondecode(self.insecure_value)), e)])
      error_message = "local.guardduty_retired_envs の env が、共有のアカウントの ID の一覧にありません。退役の env は、この root の退役が済むまで一覧に残します。"
    }
  }
}

locals {
  account_ids = merge(jsondecode(data.aws_ssm_parameter.account_ids.insecure_value), { admin = data.aws_organizations_organization.this.master_account_id })
  # workload root（env/log-archive/main.tf）の同じ local と同じ字面にする。conftest/hcl/root の検査が一致を見る。
  config_source_envs = ["admin", "security", "log-archive", "dev", "stg", "prd"]
  # GuardDuty の finding の所属アカウントから外す env。workload root（env/log-archive/main.tf）の同じ名前の local の部分集合にし、
  # workload root が外した後の別の昇格で足す（docs/setup/audit-evidence.md の 6）。conftest/hcl/root の
  # RT303 が字面の形と包含を見る。
  guardduty_retired_envs = ["sandbox"]
  # GuardDuty の finding の所属アカウント（共有の一覧と管理アカウントから、退役の env を除く）。workload root と同じ式で引く。
  guardduty_finding_account_ids = toset([for e, id in local.account_ids : id if !contains(local.guardduty_retired_envs, e)])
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

# 退役中の旧の出力の鍵（deployment-identity/ADR-0201 決定4）。alias から引くと、削除の予約の後に鍵を引けず plan が落ちるので、ID で持つ。
locals {
  retiring_output_key_id  = "726fb9d2-4ef9-4223-8004-11a96688cd65"
  retiring_output_key_arn = "${split("key/", module.state_backend.state_key_arn)[0]}key/${local.retiring_output_key_id}"
}
