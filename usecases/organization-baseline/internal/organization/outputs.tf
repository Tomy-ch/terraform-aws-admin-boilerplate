output "root_id" {
  description = "組織の Root の ID。メンバーの break-glass の role を配る StackSet の展開先。"
  value       = local.root_id
}

output "account_ids" {
  description = "メンバーアカウントの env から ID への map。"
  value       = { for k, a in aws_organizations_account.this : k => a.id }
}

output "bootstrapping_account_ids" {
  description = "立ち上げ中のメンバーアカウントの env から ID への map。"
  value       = { for k, a in aws_organizations_account.this : k => a.id if contains(var.bootstrapping, k) }
}

output "arn" {
  description = "組織の ARN。アカウントの ID の一覧を共有する宛先。"
  value       = aws_organizations_organization.this.arn
}

output "delegated_admin" {
  description = "委任管理者にしたアカウントの ID、指定したサービスの主体、GuardDuty・Inspector・Security Hub・Macie を指定したリージョンの集合と、そのサービスごとの集合。usecase の Contract Test が配線を確かめるのに使う。"
  value = {
    account_id         = aws_cloudtrail_organization_delegated_admin_account.this.account_id
    service_principals = sort(concat(["cloudtrail.amazonaws.com", "guardduty.amazonaws.com", "inspector2.amazonaws.com", "macie.amazonaws.com", "securityhub.amazonaws.com"], keys(aws_organizations_delegated_administrator.this)))
    regions            = toset(keys(aws_guardduty_organization_admin_account.this))
    service_regions = {
      guardduty   = toset(keys(aws_guardduty_organization_admin_account.this))
      inspector2  = toset(keys(aws_inspector2_delegated_admin_account.this))
      securityhub = toset(keys(aws_securityhub_organization_admin_account.this))
      macie       = toset(keys(aws_macie2_organization_admin_account.this))
    }
  }
}

output "management_account_id" {
  description = "組織の管理アカウントの ID。"
  value       = aws_organizations_organization.this.master_account_id
}

output "inspector_regions" {
  description = "Inspector の policy の文書が scan を有効にするリージョン（scan は EC2・ECR・Lambda standard、code は Lambda code）と、Lambda code scanning を引くリージョン。usecase の Contract Test が配線を確かめるのに使う。"
  value = {
    scan             = { for k in local.inspector_scan_types : k => toset(jsondecode(aws_organizations_policy.this["inspector-scans"].content).inspector.enablement[k].enable_in_regions["@@assign"]) }
    code             = toset(jsondecode(aws_organizations_policy.this["inspector-scans"].content).inspector.enablement.lambda_standard_scanning.lambda_code_scanning.enable_in_regions["@@assign"])
    code_unavailable = toset(local.inspector_code_unavailable_regions)
  }
}

# sample:begin
output "inspector_mode" {
  description = "このリポジトリの開発に使う組織の Inspector の切り替え（on は点検の間）と、policy の文書が scan を無効にするリージョン（scan は EC2・ECR・Lambda standard、code は Lambda code）。テストが、切り替えに合う文書かを確かめるのに使う。"
  value = {
    on   = local.inspector_on
    scan = { for k in local.inspector_scan_types : k => toset(jsondecode(aws_organizations_policy.this["inspector-scans"].content).inspector.enablement[k].disable_in_regions["@@assign"]) }
    code = toset(jsondecode(aws_organizations_policy.this["inspector-scans"].content).inspector.enablement.lambda_standard_scanning.lambda_code_scanning.disable_in_regions["@@assign"])
  }
}

# sample:end
# sample:begin
output "guardduty_mode" {
  description = "このリポジトリの開発に使う組織の GuardDuty の切り替え（on は有効）と、policy の文書のすべてのブロックの保護プランと agent の管理の status の集合。テストが、切り替えに合う文書かを確かめるのに使う。"
  value = {
    on = local.guardduty_on
    statuses = toset(flatten([for r, b in jsondecode(aws_organizations_policy.this["guardduty-enablement"].content).guardduty.enablement : concat(
      [for k, v in b : v.status["@@assign"]],
      [for k, v in b.runtime_monitoring.additional_configuration : v.status["@@assign"]],
    )]))
  }
}

# sample:end
output "guardduty_policy" {
  description = "GuardDuty の policy の文書がブロックを持つリージョンと、ブロックが有効にする保護プランと agent の管理。usecase の Contract Test が配線と Policy Test の写しを確かめるのに使う。"
  value = {
    regions        = toset(keys(jsondecode(aws_organizations_policy.this["guardduty-enablement"].content).guardduty.enablement))
    features       = local.guardduty_features
    runtime_agents = local.guardduty_runtime_agents
  }
}

output "governance_arns" {
  description = "組織 ID と、Root・管理アカウント・メンバーアカウント・OU・policy の ARN と、policy の型の集合。"
  value = {
    id                       = aws_organizations_organization.this.id
    root_arn                 = aws_organizations_organization.this.roots[0].arn
    management_account_arn   = aws_organizations_organization.this.master_account_arn
    member_account_arns      = { for k, a in aws_organizations_account.this : k => a.arn }
    organizational_unit_arns = merge({ for k, o in aws_organizations_organizational_unit.top : k => o.arn }, { for k, o in aws_organizations_organizational_unit.workloads : k => o.arn })
    policy_arns              = { for k, p in aws_organizations_policy.this : k => p.arn }
    policy_types             = toset([for p in local.policies : p.type])
  }
}
