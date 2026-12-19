locals {
  # 実環境テストの複製を作る usecase と、その複製の名前の接頭辞（deployment-identity/ADR-0201 決定23）。
  replica_prefixes = {
    state-backend      = "itsb"
    audit-evidence     = "itae"
    account-baseline   = "itab"
    private-aws-access = "itpa"
    image-registry     = "itir"
    ops-notification   = "iton"
    ops-ledger         = "itol"
    security-tooling   = "itst"
  }
}

module "github_oidc" {
  source = "./internal/github-oidc"

  name_prefix             = "${var.project}-${var.env}"
  env                     = var.env
  github                  = var.github
  state_bucket_arn        = var.state_bucket_arn
  state_key_arn           = var.state_key_arn
  output_key_arn          = var.output_key_arn
  plan_output_bucket_arn  = var.plan_output_bucket_arn
  apply_output_bucket_arn = var.apply_output_bucket_arn
  break_glass_arns        = var.break_glass_arns

  bootstrap_read_role          = var.bootstrap_read_role
  bootstrap_member_account_ids = var.bootstrap_member_account_ids

  identity_center_instance_arn       = var.identity_center_instance_arn
  identity_center_member_account_ids = var.identity_center_member_account_ids

  ec2_report = var.ec2_report

  organization = var.organization

  log_archive_account_id = var.log_archive_account_id
  ops_ledger_key_arn     = one(data.aws_kms_key.ops_ledger[*].arn)
  ops_topic_deletions    = var.ops_topic_deletions
  management_account_id  = var.management_account_id
  organization_id        = var.organization_id
  audit_evidence_sources = var.audit_evidence_sources

  image_registry_repositories = var.image_registry_repositories

  replica_prefixes = local.replica_prefixes

  provision_service     = var.provision_service
  service               = var.service
  service_state_key_arn = var.service_state_key_arn
}

module "service_linked_roles" {
  source = "./internal/service-linked-roles"
}

data "aws_partition" "current" {}
data "aws_region" "current" {}

# 段2の plan には、log-archive の記録鍵 alias が存在し、identity root の role にその alias 経由の `DescribeKey`
# が許可されていることが必要（deployment-identity/ADR-0201 決定27、repository-wide/ADR-0605 決定10）。
data "aws_kms_key" "ops_ledger" {
  count = var.ops_ledger_key_lookup ? 1 : 0

  key_id = "arn:${data.aws_partition.current.partition}:kms:${data.aws_region.current.region}:${var.ops_ledger_key_account_id}:alias/${var.project}-log-archive-ops-ledger"

  lifecycle {
    postcondition {
      condition     = self.aws_account_id == var.ops_ledger_key_account_id && self.enabled && self.key_state == "Enabled"
      error_message = "記録の鍵の alias が、log-archive のアカウントの有効な鍵を指していません（アカウント ${self.aws_account_id}、enabled ${self.enabled}、key_state ${self.key_state}）。"
    }
  }
}
