# kics-scan disable=e592a0c5-5bdb-414c-9066-5dba7cdea370,e38a8e0a-b88b-4902-b3fe-b0fcb17d5c10
# e592a0c5（IAM Access Analyzer）: KICS はファイルごとに analyzer の宣言を求める。analyzer はアカウント単位の統制で account-baseline が持つ（usecases/account-baseline/README.md）。撤回: KICS がファイルの外の宣言を数えるようになったとき。
# e38a8e0a（tag）: tag は共通の単一入力でだけ付ける（ADR-0204 決定5）。この module はその入力を持たない。撤回: 共通の tag 入力を配線したとき。

# 2本の鍵は、最初の CreateKey から最終の Key Policy を持つ。同じ鍵を指す aws_kms_key_policy は置かない（state-backend/ADR-0002
# 決定7。層の宣言の inline_owned_modules）。文書は conftest/plan の plan.kms_key_policy が見る（kms_key_policy.provisioned）。

data "aws_caller_identity" "current" {}

locals {
  account   = data.aws_caller_identity.current.account_id
  region    = data.aws_region.current.region
  partition = data.aws_partition.current.partition
  via_s3    = { "kms:ViaService" = "s3.${local.region}.amazonaws.com" }

  state_bucket_arn = "arn:${local.partition}:s3:::${module.s3.bucket_name}"
  state_objects    = sort([for k in var.state_keys : "${local.state_bucket_arn}/${k}"])
  lock_objects     = sort([for k in local.lock_keys : "${local.state_bucket_arn}/${k}"])

  # 本リポジトリの plan と apply-identity の role の鍵の読み取りと、apply-identity の鍵の設定（同 決定7）。
  administration = [
    {
      Sid       = "ApplyIdentityKeyAdministration"
      Effect    = "Allow"
      Principal = { AWS = [var.ci_role_arns.apply_identity] }
      Action    = ["kms:CreateAlias", "kms:DescribeKey", "kms:EnableKeyRotation", "kms:GetKeyPolicy", "kms:GetKeyRotationStatus", "kms:ListResourceTags", "kms:PutKeyPolicy"]
      Resource  = "*"
    },
    {
      Sid       = "PlanRoleRead"
      Effect    = "Allow"
      Principal = { AWS = [var.ci_role_arns.plan] }
      Action    = ["kms:DescribeKey", "kms:GetKeyPolicy", "kms:GetKeyRotationStatus", "kms:ListResourceTags"]
      Resource  = "*"
    },
    # 鍵のアカウントへの委任は回復のこの1文だけ。break-glass の role 1つに限り、暗号操作を含めない。
    {
      Sid       = "BreakGlassKeyRecovery"
      Effect    = "Allow"
      Principal = { AWS = "arn:${local.partition}:iam::${local.account}:root" }
      Action    = ["kms:DescribeKey", "kms:GetKeyPolicy", "kms:PutKeyPolicy"]
      Resource  = "*"
      Condition = { ArnEquals = { "aws:PrincipalArn" = var.break_glass_role_arn } }
    },
  ]

  state_key_policy = jsonencode({
    Version = "2012-10-17"
    Statement = concat(local.administration, [
      {
        Sid       = "ServicePlanViaS3Read"
        Effect    = "Allow"
        Principal = { AWS = [var.service_role_arns.plan] }
        Action    = "kms:Decrypt"
        Resource  = "*"
        Condition = { StringEquals = merge(local.via_s3, { "kms:EncryptionContext:aws:s3:arn" = local.state_objects }) }
      },
      {
        Sid       = "ServiceBackendViaS3ReadWrite"
        Effect    = "Allow"
        Principal = { AWS = [var.service_role_arns.backend] }
        Action    = ["kms:Decrypt", "kms:GenerateDataKey"]
        Resource  = "*"
        Condition = {
          StringEquals = local.via_s3
          StringLike   = { "kms:EncryptionContext:aws:s3:arn" = sort(concat(local.state_objects, local.lock_objects)) }
        }
      },
      {
        Sid       = "ServiceUnlockViaS3Read"
        Effect    = "Allow"
        Principal = { AWS = [var.service_role_arns.unlock] }
        Action    = "kms:Decrypt"
        Resource  = "*"
        Condition = { StringEquals = merge(local.via_s3, { "kms:EncryptionContext:aws:s3:arn" = local.lock_objects }) }
      },
    ])
  })

  output_key_policy = jsonencode({
    Version = "2012-10-17"
    Statement = concat(local.administration, [
      {
        Sid       = "ServicePlanViaS3ReadWrite"
        Effect    = "Allow"
        Principal = { AWS = [var.service_role_arns.plan] }
        Action    = ["kms:Decrypt", "kms:GenerateDataKey"]
        Resource  = "*"
        Condition = {
          StringEquals = local.via_s3
          StringLike   = { "kms:EncryptionContext:aws:s3:arn" = [for p in module.plan_output.writer_object_prefixes[var.service_role_arns.plan] : "${p}*"] }
        }
      },
      {
        Sid       = "ServiceBackendViaS3ReadWrite"
        Effect    = "Allow"
        Principal = { AWS = [var.service_role_arns.backend] }
        Action    = ["kms:Decrypt", "kms:GenerateDataKey"]
        Resource  = "*"
        Condition = {
          StringEquals = local.via_s3
          StringLike   = { "kms:EncryptionContext:aws:s3:arn" = [for p in module.apply_output.writer_object_prefixes[var.service_role_arns.backend] : "${p}*"] }
        }
      },
      # 人の読み手は permission set の role に限り、両方の出力の Bucket の object の復号だけ（state-backend/ADR-0201 決定10）。
      # permission set の role の ARN の接尾辞は割当の作り直しで変わるので、名前の pattern で名指す。identity source が
      # us-east-1 のとき path に region の段は無い（IAM Identity Center User Guide「Referencing permission sets in resource policies」）。
      {
        Sid       = "PermissionSetsViaS3Read0"
        Effect    = "Allow"
        Principal = { AWS = "*" }
        Action    = "kms:Decrypt"
        Resource  = "*"
        Condition = {
          StringEquals = merge(local.via_s3, { "kms:CallerAccount" = local.account })
          ArnLike      = { "aws:PrincipalArn" = "arn:${local.partition}:iam::${local.account}:role/aws-reserved/sso.amazonaws.com/${local.region == "us-east-1" ? "" : "${local.region}/"}AWSReservedSSO_${var.output_reader_permission_set_name}_*" }
          StringLike   = { "kms:EncryptionContext:aws:s3:arn" = [for b in [module.plan_output.bucket_name, module.apply_output.bucket_name] : "arn:${local.partition}:s3:::${b}/*"] }
        }
      },
    ])
  })
}

resource "aws_kms_key" "state" {
  depends_on = [var.provisioning_grant]

  description                        = "${local.name_prefix}-tfstate"
  key_usage                          = "ENCRYPT_DECRYPT"
  customer_master_key_spec           = "SYMMETRIC_DEFAULT"
  multi_region                       = false
  is_enabled                         = true
  enable_key_rotation                = true
  rotation_period_in_days            = 365
  deletion_window_in_days            = 30
  bypass_policy_lockout_safety_check = false
  policy                             = local.state_key_policy

  lifecycle {
    # 回復の委任は鍵のアカウントの root に置くので、別のアカウントの role では回復の経路が成り立たない（state-backend/ADR-0002 決定7）。
    precondition {
      condition     = startswith(var.break_glass_role_arn, "arn:${local.partition}:iam::${local.account}:role/")
      error_message = "break_glass_role_arn が、鍵と同じ partition とアカウントの role ではありません。"
    }
    # variable の validation は別の入力を参照できない（下限の Terraform 1.7.0）。
    precondition {
      condition     = length(setintersection(toset(values(var.service_role_arns)), var.repository_ci_role_arns)) == 0
      error_message = "service_role_arns に、本リポジトリの CI の role を渡さないでください。"
    }
  }
}

resource "aws_kms_key" "output" {
  depends_on = [var.provisioning_grant]

  description                        = "${local.name_prefix}-tfoutput"
  key_usage                          = "ENCRYPT_DECRYPT"
  customer_master_key_spec           = "SYMMETRIC_DEFAULT"
  multi_region                       = false
  is_enabled                         = true
  enable_key_rotation                = true
  rotation_period_in_days            = 365
  deletion_window_in_days            = 30
  bypass_policy_lockout_safety_check = false
  policy                             = local.output_key_policy
}

resource "aws_kms_alias" "state" {
  name          = local.alias_names.state
  target_key_id = aws_kms_key.state.key_id
}

resource "aws_kms_alias" "output" {
  name          = local.alias_names.output
  target_key_id = aws_kms_key.output.key_id
}
