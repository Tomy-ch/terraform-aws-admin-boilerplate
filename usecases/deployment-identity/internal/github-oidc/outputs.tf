output "role_arns" {
  description = "役割（plan / apply / apply_identity / unlock_identity / unlock）ごとの role の ARN。"
  # computed の arn を読まず名前から組む。role の置換でも plan で決まり、Key Policy の文書が unknown にならない。
  # r を読むのは role の作成を待つ依存のためで、KMS は存在しない principal を名指す Key Policy を拒む。
  value = { for k, r in local.all_roles : k => local.role_arns[k] if r.name == local.roles[k].name }
}

output "roles" {
  description = "役割ごとの role の名前と、信頼条件が受け入れる GitHub の environment 名。"
  value       = { for k, r in local.roles : k => { name = local.all_roles[k].name, environment = r.environment } }
}

output "trust_policies" {
  description = "役割ごとの role の信頼条件の文書（JSON）。"
  value       = { for k, r in local.all_roles : k => r.assume_role_policy }
}

output "role_policies" {
  description = "役割ごとの inline policy の文書（JSON）。"
  value       = { for k, p in local.all_policies : k => p.policy }
}

output "governance_read_policy" {
  description = "管理アカウントの plan と apply-identity の role が共有する、統制の読み取りの customer managed policy の文書（JSON）。管理アカウントの外では null。"
  value       = one(aws_iam_policy.governance_read[*].policy)
}

output "governance_read_3_policy" {
  description = "管理アカウントの plan と apply-identity の role が共有する、委任管理者の指定と既存の組織の構成物の読み取りの customer managed policy の文書（JSON）。管理アカウントの外では null。"
  value       = one(aws_iam_policy.governance_read_3[*].policy)
}

output "oidc_provider_arn" {
  description = "GitHub Actions の OIDC provider の ARN。"
  # 作成の plan でも、この出力と workload root が組んだ ARN を照らせること（ADR-0102 決定16）。
  value = "arn:${data.aws_partition.current.partition}:iam::${data.aws_caller_identity.current.account_id}:oidc-provider/${trimprefix(aws_iam_openid_connect_provider.github.url, "https://")}"
}

output "permissions_boundary_arns" {
  description = "IAM の role を作る workload root の usecase ごとの permissions boundary の ARN（key は usecase の名前。audit-evidence は Config 用と GuardDuty 用の audit-evidence-config・audit-evidence-guardduty、image-registry の論理名ごとの boundary は image-registry-<論理名>。image-registry は払い出しのときだけ在る）。"
  value       = { for k, p in aws_iam_policy.boundary : k => local.boundary_policy_arns[k] if p.name == local.boundary_policy_names[k] }
}

output "governance_read_2_policy" {
  description = "管理アカウントの plan の role に付ける、IAM Identity Center の読み取りの customer managed policy の文書（JSON）。apply-identity の role は同じ文を governance-3 で持つ。Identity Center のインスタンスを受けないときは null。"
  value       = one(aws_iam_policy.governance_read_2[*].policy)
}

output "boundary_policies" {
  description = "permissions boundary の文書（JSON）。key は permissions_boundary_arns と同じ。呼び出し側のテストが、入力の配線を読む。"
  value       = { for k, p in aws_iam_policy.boundary : k => p.policy }
}

output "workload_read_2_policy" {
  description = "plan と apply の role に付ける、env の root がユースケースへ渡す値の読み取りの customer managed policy の文書（JSON）。"
  value       = aws_iam_policy.workload_read_2.policy
}

output "workload_3_policy" {
  description = "apply の role に付ける、CloudWatch Logs・metric alarm の管理の customer managed policy の文書（JSON）。"
  value       = aws_iam_policy.workload_3.policy
}

output "audit_evidence_policy" {
  description = "log-archive の apply の role に付ける、audit-evidence の管理（Bucket の作成と設定、Object Lock、複製のルールを含む）の customer managed policy の文書（JSON）。env が log-archive でないときは null。"
  value       = one(aws_iam_policy.audit_evidence[*].policy)
}

output "identity_center_manage_role_arn" {
  description = "IAM Identity Center の permission set・付与・割当を書き込む role（apply-identity）の ARN。その書き込みと読み取りの policy を role に付けた後に決まる。Identity Center のインスタンスを受けないときは null。"
  value       = local.identity_center ? local.role_arns["apply_identity"] : null

  # 受け手の permission set の作成を付与の後に置く（organization-baseline/ADR-0204 決定11）。割当の読み取り（plan の role の
  # governance-read-2）にも依存させ、割当を消す apply では、消し終えてから読み取りの文を縮める。
  depends_on = [aws_iam_role_policy_attachment.governance_3, aws_iam_policy.members, aws_iam_role_policy_attachment.members, aws_iam_policy.governance_read_2, aws_iam_role_policy_attachment.plan_governance_read_2]
}

output "ec2_report_manage_role_arn" {
  description = "EC2 の account status report の Bucket と role を作る role（apply-identity）の ARN。その作成と読み取りの policy を role に付けた後に決まる。ec2_report を受けないときは null。"
  value       = local.ec2_report ? local.role_arns["apply_identity"] : null

  # 受け手の Bucket と role の作成を付与の後に置く（organization-baseline/ADR-0102 決定5）。
  depends_on = [aws_iam_role_policy_attachment.governance_4, aws_iam_role_policy_attachment.governance_read]
}

output "workload_policies" {
  description = "env によらず apply と plan の role に付ける workload の customer managed policy と、ops-notification の boundary の文書（JSON。policy の名前の `<name_prefix>-ci-` の後を key にした map）。"
  value = {
    "apply-workload"            = aws_iam_policy.workload.policy
    "apply-workload-read"       = aws_iam_policy.workload_read.policy
    "apply-workload-2"          = aws_iam_policy.workload_2.policy
    "apply-workload-read-2"     = aws_iam_policy.workload_read_2.policy
    "apply-workload-3"          = aws_iam_policy.workload_3.policy
    "boundary-ops-notification" = aws_iam_policy.boundary["ops-notification"].policy
  }
}

output "service_handoff" {
  description = "払い出しの引き渡しの値（repository-wide/ADR-0605 決定7。契約の parameter と共通の5項目）。role の ARN は名前から組み、role の作成を待つ依存を持つ。provision_service が false なら null。"
  value = local.service_provisioned ? {
    account_id       = data.aws_caller_identity.current.account_id
    role_arns        = local.service_handoff_role_arns
    state_bucket     = var.service.bucket_names.state
    state_key_arn    = var.service_state_key_arn
    contract_version = var.service.contract_version
  } : null
}

output "service_provisioning_grant" {
  description = "払い出しの管理の policy を apply-identity の role に付けた付与の識別子。払い出しの鍵と Bucket の作成をその付与の後に置くために、state-backend の service.provisioning_grant に渡す（state-backend/ADR-0002 決定6）。provision_service が false なら null。"
  value       = local.service_provisioned ? aws_iam_role_policy_attachment.service_manage[0].id : null
}

output "service_role_arns" {
  description = "サービス基盤のリポジトリの CI の4つの role の ARN（plan・backend・resource・unlock）。role の resource だけに依存し、払い出す鍵の Key Policy の主体に渡せる。provision_service が false なら null。"
  value       = local.service_provisioned ? local.service_handoff_role_arns : null
}

output "organization_policy_attach_role_arn" {
  description = "組織の policy を付け外す role（apply-identity）の ARN。その権限を持つ統制の policy の本文の更新と role への付与の後に決まる。organization を受けないときは null。"
  value       = var.organization == null ? null : local.role_arns["apply_identity"]

  # 受け手の policy の付けを、統制の policy の本文の更新と付与の後に置く（deployment-identity/ADR-0201 決定4）。付けの読み取り
  # （governance-read-3）にも依存させ、付けを消す apply では、消し終えてから読み取りの文を縮める。
  depends_on = [aws_iam_policy.governance_6, aws_iam_role_policy_attachment.governance_6, aws_iam_policy.governance_read_3, aws_iam_role_policy_attachment.governance_read_3, aws_iam_role_policy_attachment.plan_governance_read_3]
}

output "identity_center_owner_tag" {
  description = "IAM Identity Center の permission set の所有の tag（key から値への1件の map）。管理アカウントの CI は、この tag を持つ permission set だけを管理できる。"
  value       = { (local.identity_center_owner_tag.key) = local.identity_center_owner_tag.value }
}
