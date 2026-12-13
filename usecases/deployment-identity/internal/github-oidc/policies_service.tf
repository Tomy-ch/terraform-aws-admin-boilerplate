# サービス基盤のリポジトリへの払い出し（deployment-identity/ADR-0003、state-backend/ADR-0002、deployment-identity/ADR-0201 決定3）。
# 払い出しは dev・stg・prd・sandbox の identity root だけが持ち、その apply-identity の role が作り設定する。本リポジトリの
# apply の role の workload の pattern（`<project>-<env>-`）に入らないよう、Bucket と alias の名前は `<project>-svc-<env>-` で
# 始める。CI の3つの role は `<project>-<env>-ci-service-` で始め、決定5 の Deny（`role/<project>-<env>-ci-*`）に入れる。
locals {
  service_provisioned = contains(["dev", "stg", "prd", "sandbox"], var.env)
  service_name_prefix = "${local.project}-svc-${var.env}"

  service_bucket_arns = [for n in ["tfstate", "tfplan", "tfapply"] : "arn:${data.aws_partition.current.partition}:s3:::${local.service_name_prefix}-${n}-${data.aws_caller_identity.current.account_id}-${data.aws_region.current.region}-an"]
  service_alias_arns  = [for n in ["tfstate", "tfoutput"] : "arn:${data.aws_partition.current.partition}:kms:${local.regional_arn_suffix}:alias/${local.service_name_prefix}-${n}"]
  service_role_arns   = [for r in ["plan", "apply", "unlock"] : "${local.iam_arn_prefix}:role/${var.name_prefix}-ci-service-${r}"]
  # CI の3つの role に付ける boundary（deployment-identity/ADR-0003 決定5）。作成と版の更新は ManageCiPolicies が持つ。
  service_boundary_arn = "${local.iam_arn_prefix}:policy/${var.name_prefix}-ci-service-boundary"
  # 受け側が名前で引く、払い出しの契約（repository-wide/ADR-0605 決定8）。
  service_contract_parameter_arn = "arn:${data.aws_partition.current.partition}:ssm:${local.regional_arn_suffix}:parameter/${local.project}/deployment-identity/service-contract"

  # 鍵は作るまで ARN が決まらない。作成から Key Policy を置くまでの読み取りと回転の設定は、鍵の性質の条件で限る
  # （organization-baseline の report の鍵と同じ形）。Key Policy の書き込みは alias を付けた後に行い、alias で限る。
  service_key_arn = "arn:${data.aws_partition.current.partition}:kms:${local.regional_arn_suffix}:key/*"

  # identity root の plan と apply-identity の refresh が読む。apply-identity の inline policy（決定21 の核）は入力の境界で
  # 上限を超えるので、plan と apply-identity が共有する policy に置く（管理アカウントの governance-read と同じ形）。
  service_read_policy_name = "${var.name_prefix}-ci-service-read"
  service_read_policy_arns = [for a in ["${local.iam_arn_prefix}:policy/${local.service_read_policy_name}"] : a if local.service_provisioned]
  service_read_statements = [for s in [
    { Sid = "ReadServiceBuckets", Effect = "Allow", Action = concat(["s3:ListBucket"], local.bucket_read_actions), Resource = local.service_bucket_arns },
    { Sid = "ReadServiceKeys", Effect = "Allow", Action = local.state_key_read_actions, Resource = local.service_key_arn, Condition = local.workload_key_conditions },
    {
      Sid      = "ReadServiceRoles"
      Effect   = "Allow"
      Action   = ["iam:GetRole", "iam:GetRolePolicy", "iam:ListAttachedRolePolicies", "iam:ListRolePolicies", "iam:ListRoleTags"]
      Resource = local.service_role_arns
    },
    { Sid = "ReadServiceContract", Effect = "Allow", Action = ["ssm:GetParameter", "ssm:ListTagsForResource"], Resource = local.service_contract_parameter_arn },
    # DescribeParameters は resource-level 権限を持たない（Service Authorization Reference）。契約を置く provider の region に限る。
    { Sid = "DescribeServiceContract", Effect = "Allow", Action = "ssm:DescribeParameters", Resource = "*", Condition = { StringEquals = { "aws:RequestedRegion" = data.aws_region.current.region } } },
  ] : s if local.service_provisioned]

  # 本リポジトリの apply の role の workload の鍵の文（ManageWorkloadKeys など）は、鍵の性質の条件で `key/*` を許すので、
  # 払い出した鍵にも届く。払い出しの alias を持つ鍵への KMS の操作を、apply の role の inline policy の Deny として拒む
  # （repository-wide/ADR-0604 決定16）。boundary へ写さない。alias を付ける前の鍵には当たらない。
  service_deny_statements = [for s in [{
    Sid       = "DenyServiceKeyUse"
    Effect    = "Deny"
    Action    = "kms:*"
    Resource  = local.service_key_arn
    Condition = { "ForAnyValue:StringEquals" = { "kms:ResourceAliases" = [for a in local.service_alias_arns : regex("alias/.+$", a)] } }
  }] : s if local.service_provisioned]

  # Bucket・鍵・alias の削除と、role の boundary の解除は与えない（deployment-identity/ADR-0201 決定3、ADR-0003 決定5）。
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
    { Sid = "SetUpServiceKeys", Effect = "Allow", Action = ["kms:CreateAlias", "kms:EnableKeyRotation"], Resource = local.service_key_arn, Condition = local.workload_key_conditions },
    { Sid = "CreateServiceKeyAliases", Effect = "Allow", Action = "kms:CreateAlias", Resource = local.service_alias_arns },
    {
      Sid       = "PutServiceKeyPolicies"
      Effect    = "Allow"
      Action    = "kms:PutKeyPolicy"
      Resource  = local.service_key_arn
      Condition = { "ForAnyValue:StringEquals" = { "kms:ResourceAliases" = [for a in local.service_alias_arns : regex("alias/.+$", a)] } }
    },
    # 3つの role は CI の boundary を付けて作り、付け替えを許さない（deployment-identity/ADR-0003 決定5）。
    {
      Sid       = "CreateServiceRoles"
      Effect    = "Allow"
      Action    = ["iam:CreateRole", "iam:PutRolePermissionsBoundary"]
      Resource  = local.service_role_arns
      Condition = { StringEquals = { "iam:PermissionsBoundary" = local.service_boundary_arn } }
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
