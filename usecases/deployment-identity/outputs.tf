output "plan_role_arn" {
  description = "plan の role の ARN。GitHub Actions の plan の job が assume する。"
  value       = module.github_oidc.role_arns["plan"]
}

output "apply_role_arn" {
  description = "apply の role の ARN。workload root を apply する job が assume する。"
  value       = module.github_oidc.role_arns["apply"]
}

output "apply_identity_role_arn" {
  description = "apply-identity の role の ARN。identity root を apply する job が assume する。"
  value       = module.github_oidc.role_arns["apply_identity"]
}

output "unlock_identity_role_arn" {
  description = "unlock-identity の role の ARN。identity root の state に残った lock を外す job が assume する。"
  value       = module.github_oidc.role_arns["unlock_identity"]
}

output "unlock_role_arn" {
  description = "unlock の role の ARN。workload root の state に残った lock を外す job が assume する。"
  value       = module.github_oidc.role_arns["unlock"]
}

output "ops_role_arns" {
  description = "ops-migrate の role の ARN（key は plan・apply・verify）。GitHub Actions の environment `<env>-ops-plan`・`<env>-ops-apply`・`<env>-ops-verify` の job が assume する（deployment-identity/ADR-0201 決定24）。log-archive の ops-ledger の書き手と読み手に渡す。"
  value = {
    plan   = module.github_oidc.role_arns["ops_plan"]
    apply  = module.github_oidc.role_arns["ops_apply"]
    verify = module.github_oidc.role_arns["ops_verify"]
  }
}

output "github_oidc_provider_arn" {
  description = "GitHub Actions の OIDC provider の ARN。このアカウントで、本リポジトリの外の CI を信頼する role（ADR-0602 決定19）が信頼条件の Principal に使う。"
  value       = module.github_oidc.oidc_provider_arn
}

output "permissions_boundary_arns" {
  description = "IAM の role を作る workload root の usecase ごとの permissions boundary の ARN（key は usecase の名前。audit-evidence は Config 用と GuardDuty 用の audit-evidence-config・audit-evidence-guardduty）。各 role には対応する ARN を1つ付ける。audit-evidence は Config と GuardDuty の組ごとに、その組の ARN を付ける。image-registry は、image_registry_repositories の論理名ごとの image-registry-<論理名> を、その論理名の push の role に付ける。image-registry の key は、provision_service が true のときだけ在る、サービス基盤のリポジトリが作る push の role 専用の boundary（deployment-identity/ADR-0201 決定15）。"
  value       = module.github_oidc.permissions_boundary_arns
}

output "identity_center_read_policy" {
  description = "管理アカウントの plan の role に付ける、IAM Identity Center の読み取りの customer managed policy（`<project>-admin-ci-governance-read-2`）の文書（JSON）。apply-identity の role は同じ文を `<project>-admin-ci-apply-identity-governance-3` で持つ。`identity_center_instance_arn` が null なら null。"
  value       = module.github_oidc.governance_read_2_policy
}

output "identity_center_manage_role_arn" {
  description = "IAM Identity Center の permission set・付与・割当を書き込む role（apply-identity）の ARN。その書き込みと読み取りの policy を role に付けた後に決まる。`identity_center_instance_arn` が null なら null。`organization-baseline` の `identity_center_manage_role_arn` に渡す。"
  value       = module.github_oidc.identity_center_manage_role_arn
}

output "ec2_report_manage_role_arn" {
  description = "EC2 の account status report の Bucket と role を作る role（apply-identity）の ARN。その作成と読み取りの policy を role に付けた後に決まる。`ec2_report` が null なら null。`organization-baseline` の `ec2_report_manage_role_arn` に渡す。"
  value       = module.github_oidc.ec2_report_manage_role_arn
}

output "service_handoff" {
  description = "払い出しの引き渡しの値（repository-wide/ADR-0605 決定7。契約の parameter と共通の5項目: account_id・role_arns（plan・backend・resource・unlock）・state_bucket・state_key_arn・contract_version）。role の ARN は role の resource に依存する。provision_service が false なら null。"
  value       = module.github_oidc.service_handoff
}

output "service_provisioning_grant" {
  description = "払い出しの管理の policy を apply-identity の role に付けた付与の識別子。同じ identity root の state-backend の service.provisioning_grant に渡し、払い出しの鍵と Bucket の作成をその付与の後に置く（state-backend/ADR-0002 決定6）。provision_service が false なら null。"
  value       = module.github_oidc.service_provisioning_grant
}

output "service_role_arns" {
  description = "サービス基盤のリポジトリの CI の4つの role の ARN（plan・backend・resource・unlock）。plan・backend・unlock を state-backend の service.role_arns に渡し、払い出す鍵の Key Policy が role の作成を待つ依存を残す。provision_service が false なら null。"
  value       = module.github_oidc.service_role_arns
}

output "organization_policy_attach_role_arn" {
  description = "組織の policy を付け外す role（apply-identity）の ARN。その権限を持つ統制の policy の本文の更新と role への付与の後に決まる。`organization` が null なら null。`organization-baseline` の `organization_policy_attach_role_arn` に渡す。"
  value       = module.github_oidc.organization_policy_attach_role_arn
}

output "identity_center_owner_tag" {
  description = "IAM Identity Center の permission set の所有の tag（key から値への1件の map）。管理アカウントの CI は、この tag を持つ permission set だけを管理できる。`organization-baseline` の provider の別名 `aws.permission_set_owner` の既定の tag にそのまま渡す（deployment-identity/ADR-0201 決定3）。"
  value       = module.github_oidc.identity_center_owner_tag
}
