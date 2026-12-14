# サービス基盤のリポジトリへの払い出し（deployment-identity/ADR-0003、state-backend/ADR-0002、deployment-identity/ADR-0201 決定3）。
# 払い出しは provision_service が true の identity root（dev・stg・prd・sandbox）だけが持ち、その apply-identity の role が作り
# 設定する。CI の4つの role は `<project>-<env>-ci-service-` で始め、決定5 の Deny（`role/<project>-<env>-ci-*`）に入れる。
locals {
  # Bucket と alias の名前は state-backend の出力を使う（deployment-identity/ADR-0003 決定9）。
  service_provisioned = var.provision_service

  service_bucket_arns = local.service_provisioned ? [for k in ["state", "plan", "apply"] : "arn:${data.aws_partition.current.partition}:s3:::${var.service.bucket_names[k]}"] : []
  service_alias_arns  = local.service_provisioned ? [for k in ["state", "output"] : "arn:${data.aws_partition.current.partition}:kms:${local.regional_arn_suffix}:${var.service.key_alias_names[k]}"] : []
  service_role_arns   = [for r in ["plan", "backend", "resource", "unlock"] : "${local.iam_arn_prefix}:role/${var.name_prefix}-ci-service-${r}"]
  # CI の4つの role に1つずつ付ける boundary（deployment-identity/ADR-0003 決定5）。作成と版の更新は ManageCiPolicies が持つ。
  service_boundary_arns = { for r in ["plan", "backend", "resource", "unlock"] : r => "${local.iam_arn_prefix}:policy/${var.name_prefix}-ci-service-${r}-boundary" }
  # 受け側が名前で引く、払い出しの契約（repository-wide/ADR-0605 決定8）。
  service_contract_parameter_arn = "arn:${data.aws_partition.current.partition}:ssm:${local.regional_arn_suffix}:parameter/${local.project}/deployment-identity/service-contract"

  # identity root の plan と apply-identity の refresh が読む。apply-identity の inline policy（決定21 の核）は入力の境界で
  # 上限を超えるので、plan と apply-identity が共有する policy に置く（管理アカウントの governance-read と同じ形）。
  service_read_policy_name = "${var.name_prefix}-ci-service-read"
  service_read_policy_arns = [for a in ["${local.iam_arn_prefix}:policy/${local.service_read_policy_name}"] : a if local.service_provisioned]
  # 払い出しの作成・設定・削除は、払い出す env の apply-identity の role にだけ付ける policy に置く（deployment-identity/ADR-0201 決定7・21）。
  service_manage_policy_name = "${var.name_prefix}-ci-apply-identity-service"
  service_manage_policy_arns = [for a in ["${local.iam_arn_prefix}:policy/${local.service_manage_policy_name}"] : a if local.service_provisioned]
  service_read_statements = [for s in [
    { Sid = "ReadServiceBuckets", Effect = "Allow", Action = concat(["s3:ListBucket"], local.bucket_read_actions), Resource = local.service_bucket_arns },
    {
      Sid      = "ReadServiceRoles"
      Effect   = "Allow"
      Action   = ["iam:GetRole", "iam:GetRolePolicy", "iam:ListAttachedRolePolicies", "iam:ListRolePolicies", "iam:ListRoleTags"]
      Resource = local.service_role_arns
    },
    { Sid = "ReadServiceContract", Effect = "Allow", Action = ["ssm:GetParameter", "ssm:ListTagsForResource"], Resource = local.service_contract_parameter_arn },
    # DescribeParameters は resource-level 権限を持たない（Service Authorization Reference）。
    { Sid = "DescribeServiceContract", Effect = "Allow", Action = "ssm:DescribeParameters", Resource = "*", Condition = { StringEquals = { "aws:RequestedRegion" = data.aws_region.current.region } } },
  ] : s if local.service_provisioned]

  service_manage_statements = [for s in [
    { Sid = "CreateServiceBuckets", Effect = "Allow", Action = "s3:CreateBucket", Resource = local.service_bucket_arns },
    { Sid = "ConfigureServiceBuckets", Effect = "Allow", Action = concat(local.bucket_configure_actions, ["s3:PutLifecycleConfiguration"]), Resource = local.service_bucket_arns },
    {
      Sid      = "CreateServiceKeys"
      Effect   = "Allow"
      Action   = "kms:CreateKey"
      Resource = "*"
      Condition = {
        StringEquals         = { "aws:RequestedRegion" = data.aws_region.current.region, "kms:KeySpec" = "SYMMETRIC_DEFAULT", "kms:KeyUsage" = "ENCRYPT_DECRYPT" }
        StringEqualsIfExists = { "kms:KeyOrigin" = "AWS_KMS" }
        BoolIfExists         = { "kms:MultiRegion" = "false" }
      }
    },
    # 鍵は最終の Key Policy を CreateKey の要求に載せて作り、鍵の側の管理（alias の付与・回転・Key Policy の更新）と読み取りは
    # その Key Policy が role を名指して許す。IAM では既存の鍵に届く `key/*` の文を置かず、alias の側だけを2本の ARN に限る。
    { Sid = "CreateServiceKeyAliases", Effect = "Allow", Action = "kms:CreateAlias", Resource = local.service_alias_arns },
    # 4つの role は役割の boundary を付けて作り、付け替えを許さない（deployment-identity/ADR-0003 決定5）。
    # role ごとに、その役割の boundary だけを付けられる。
    {
      Sid       = "CreateServicePlanRole"
      Effect    = "Allow"
      Action    = ["iam:CreateRole", "iam:PutRolePermissionsBoundary"]
      Resource  = "${local.iam_arn_prefix}:role/${var.name_prefix}-ci-service-plan"
      Condition = { StringEquals = { "iam:PermissionsBoundary" = local.service_boundary_arns["plan"] } }
    },
    {
      Sid       = "CreateServiceBackendRole"
      Effect    = "Allow"
      Action    = ["iam:CreateRole", "iam:PutRolePermissionsBoundary"]
      Resource  = "${local.iam_arn_prefix}:role/${var.name_prefix}-ci-service-backend"
      Condition = { StringEquals = { "iam:PermissionsBoundary" = local.service_boundary_arns["backend"] } }
    },
    {
      Sid       = "CreateServiceResourceRole"
      Effect    = "Allow"
      Action    = ["iam:CreateRole", "iam:PutRolePermissionsBoundary"]
      Resource  = "${local.iam_arn_prefix}:role/${var.name_prefix}-ci-service-resource"
      Condition = { StringEquals = { "iam:PermissionsBoundary" = local.service_boundary_arns["resource"] } }
    },
    {
      Sid       = "CreateServiceUnlockRole"
      Effect    = "Allow"
      Action    = ["iam:CreateRole", "iam:PutRolePermissionsBoundary"]
      Resource  = "${local.iam_arn_prefix}:role/${var.name_prefix}-ci-service-unlock"
      Condition = { StringEquals = { "iam:PermissionsBoundary" = local.service_boundary_arns["unlock"] } }
    },
    {
      Sid    = "ManageServiceRoles"
      Effect = "Allow"
      Action = [
        "iam:DeleteRole",
        "iam:DeleteRolePolicy",
        "iam:ListInstanceProfilesForRole",
        "iam:PutRolePolicy",
        "iam:UpdateAssumeRolePolicy",
        "iam:UpdateRole",
        "iam:UpdateRoleDescription",
      ]
      Resource = local.service_role_arns
    },
    { Sid = "WriteServiceContract", Effect = "Allow", Action = "ssm:PutParameter", Resource = local.service_contract_parameter_arn },
  ] : s if local.service_provisioned]
}
