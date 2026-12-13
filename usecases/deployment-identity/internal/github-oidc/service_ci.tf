# kics-scan disable=e592a0c5-5bdb-414c-9066-5dba7cdea370,e38a8e0a-b88b-4902-b3fe-b0fcb17d5c10
# e592a0c5（IAM Access Analyzer）: KICS はファイルごとに analyzer の宣言を求める。analyzer はアカウント単位の統制で account-baseline が持つ（docs/v1.0-plan/scope.md 第7節）。撤回: KICS がファイルの外の宣言を数えるようになったとき。
# e38a8e0a（tag）: tag は共通の単一入力でだけ付ける（ADR-0204 決定5）。この module はその入力を持たず、tag の書き込みの権限も持たない（deployment-identity/ADR-0201）。撤回: 共通の tag 入力を配線したとき。

# サービス基盤のリポジトリの CI の3つの role と boundary と、払い出しの契約の parameter（deployment-identity/ADR-0003 決定1-6）。
# 置くかは provision_service だけで決める（同 決定8）。

locals {
  service_ci_roles = local.service_provisioned ? {
    for r in ["plan", "apply", "unlock"] : r => { name = "${var.name_prefix}-ci-service-${r}", environment = "${var.env}-service-${r}" }
  } : {}

  # immutable 形式の sub（deployment-identity/ADR-0101 決定2）。environment は役割から固定で組み、入力にしない（ADR-0003 決定2）。
  service_sub_prefix = local.service_provisioned ? "repo:${var.service.github.owner}@${var.service.github.owner_id}/${var.service.github.repository}@${var.service.github.repository_id}" : ""

  service_trust_policies = { for k, r in local.service_ci_roles : k => jsonencode({
    Version = "2012-10-17"
    Statement = [{
      Effect    = "Allow"
      Principal = { Federated = aws_iam_openid_connect_provider.github.arn }
      Action    = "sts:AssumeRoleWithWebIdentity"
      Condition = {
        StringEquals = {
          "${local.issuer}:aud"                 = "sts.amazonaws.com"
          "${local.issuer}:sub"                 = "${local.service_sub_prefix}:environment:${r.environment}"
          "${local.issuer}:repository_id"       = var.service.github.repository_id
          "${local.issuer}:repository_owner_id" = var.service.github.owner_id
        }
      }
    }]
  }) }

  # 払い出さない root では使わない（下の文の map は provision_service で絞る）ので、空の文字列にする。
  service_state_bucket_arn = local.service_provisioned ? "arn:${data.aws_partition.current.partition}:s3:::${var.service.bucket_names.state}" : ""
  service_plan_bucket_arn  = local.service_provisioned ? "arn:${data.aws_partition.current.partition}:s3:::${var.service.bucket_names.plan}" : ""
  service_apply_bucket_arn = local.service_provisioned ? "arn:${data.aws_partition.current.partition}:s3:::${var.service.bucket_names.apply}" : ""
  service_state_objects    = local.service_provisioned ? sort([for k in var.service.state_keys : "${local.service_state_bucket_arn}/${k}"]) : []
  service_lock_keys        = local.service_provisioned ? sort([for k in var.service.state_keys : "${k}.tflock"]) : []
  service_lock_objects     = [for k in local.service_lock_keys : "${local.service_state_bucket_arn}/${k}"]

  service_contract_read = { Sid = "ReadServiceContractParameter", Effect = "Allow", Action = "ssm:GetParameter", Resource = local.service_contract_parameter_arn }

  # 役割ごとの inline policy（deployment-identity/ADR-0003 決定3）。サービス資源（決定4 の image-registry）の権限は、新規の名前の範囲と
  # 同じ契約の版で足す。暗号操作は IAM で与えず、払い出した鍵の Key Policy が
  # 契約の object に限って許す（state-backend/ADR-0002 決定7）。
  service_ci_statements = { for k, v in {
    plan = concat([
      { Sid = "ListServiceState", Effect = "Allow", Action = "s3:ListBucket", Resource = local.service_state_bucket_arn },
      { Sid = "ReadServiceState", Effect = "Allow", Action = "s3:GetObject", Resource = local.service_state_objects },
      { Sid = "WriteServicePlanOutput", Effect = "Allow", Action = "s3:PutObject", Resource = ["${local.service_plan_bucket_arn}/branch/*", "${local.service_plan_bucket_arn}/pr/*"] },
      local.service_contract_read,
    ])
    apply = concat([
      { Sid = "ListServiceState", Effect = "Allow", Action = "s3:ListBucket", Resource = local.service_state_bucket_arn },
      { Sid = "WriteServiceState", Effect = "Allow", Action = ["s3:GetObject", "s3:PutObject"], Resource = sort(concat(local.service_state_objects, local.service_lock_objects)) },
      { Sid = "DeleteServiceLock", Effect = "Allow", Action = "s3:DeleteObject", Resource = local.service_lock_objects },
      { Sid = "WriteServiceApplyOutput", Effect = "Allow", Action = "s3:PutObject", Resource = "${local.service_apply_bucket_arn}/apply/*" },
      local.service_contract_read,
    ])
    unlock = [
      {
        Sid       = "ListServiceLock"
        Effect    = "Allow"
        Action    = "s3:ListBucket"
        Resource  = local.service_state_bucket_arn
        Condition = { StringEquals = { "s3:prefix" = local.service_lock_keys } }
      },
      { Sid = "UnlockServiceState", Effect = "Allow", Action = ["s3:DeleteObject", "s3:GetObject"], Resource = local.service_lock_objects },
    ]
  } : k => v if local.service_provisioned }

  # 役割ごとの boundary の Allow は、その role の inline の Allow（deployment-identity/ADR-0003 決定5）。Sid を外し、Effect・Resource・
  # Condition が同じ文だけを Action の和で1文にまとめる（上限は変わらない。文書サイズの基準は deployment-identity/ADR-0201 決定21）。
  service_boundary_groups = { for r, sts in local.service_ci_statements : r => {
    for st in sts : jsonencode({ Effect = st.Effect, Resource = st.Resource, Condition = lookup(st, "Condition", null) }) => flatten([st.Action])...
  } }
  service_boundary_allow = { for r, g in local.service_boundary_groups : r => [for k, actions in g : merge(
    { for kk, v in jsondecode(k) : kk => v if v != null },
    { Action = sort(distinct(flatten(actions))) },
  )] }
  # Key Policy が role の ARN を名指す許可も boundary の暗黙の拒否に掛かるので、その role が使う Bucket の object の S3 経由の暗号操作を
  # boundary にだけ置く（object ごとの限定は鍵の Key Policy が持つ）。鍵の ARN を名指すと boundary が鍵の作成を待ち、鍵の Key Policy が
  # 名指す role と循環するので key/* にする。本リポジトリの鍵は下の Deny が拒む。
  # 役割ごとの暗号操作の上限は、鍵の Key Policy の役割ごとの許可と同じ object に限る（state-backend/ADR-0002 決定7）。
  service_crypto_scope = local.service_provisioned ? {
    plan = [
      { actions = ["kms:Decrypt"], objects = local.service_state_objects },
      { actions = ["kms:Decrypt", "kms:GenerateDataKey"], objects = ["${local.service_plan_bucket_arn}/branch/*", "${local.service_plan_bucket_arn}/pr/*"] },
    ]
    apply = [
      { actions = ["kms:Decrypt", "kms:GenerateDataKey"], objects = sort(concat(local.service_state_objects, local.service_lock_objects, ["${local.service_apply_bucket_arn}/apply/*"])) },
    ]
    unlock = [
      { actions = ["kms:Decrypt"], objects = local.service_lock_objects },
    ]
  } : {}
  service_boundary_crypto = { for r, cs in local.service_crypto_scope : r => [for c in cs : {
    Effect   = "Allow"
    Action   = c.actions
    Resource = "arn:${data.aws_partition.current.partition}:kms:${local.regional_arn_suffix}:key/*"
    Condition = {
      StringEquals = { "kms:ViaService" = "s3.${data.aws_region.current.region}.amazonaws.com" }
      StringLike   = { "kms:EncryptionContext:aws:s3:arn" = c.objects }
    }
  }] }
  service_boundary_deny = [
    {
      Effect = "Deny"
      Action = "*"
      Resource = concat(
        [var.state_bucket_arn, "${var.state_bucket_arn}/*", var.plan_output_bucket_arn, "${var.plan_output_bucket_arn}/*", var.apply_output_bucket_arn, "${var.apply_output_bucket_arn}/*"],
        [var.state_key_arn, var.output_key_arn],
        local.ci_arn_patterns, [aws_iam_openid_connect_provider.github.arn],
        [for p in local.break_glass_arn_prefixes : "${p}*"],
      )
    },
    { Effect = "Deny", Action = local.governance_change_actions, Resource = "*" },
    { Effect = "Deny", Action = "iam:DeleteRolePermissionsBoundary", Resource = "*" },
  ]
}

resource "aws_iam_policy" "service_boundary" {
  for_each = local.service_ci_roles

  name = "${var.name_prefix}-ci-service-${each.key}-boundary"
  policy = jsonencode({
    Version   = "2012-10-17"
    Statement = concat(local.service_boundary_allow[each.key], local.service_boundary_crypto[each.key], local.service_boundary_deny)
  })

  depends_on = [aws_iam_role_policy_attachment.manage]
}

resource "aws_iam_role" "service" {
  for_each = local.service_ci_roles

  name                 = each.value.name
  max_session_duration = 3600
  assume_role_policy   = local.service_trust_policies[each.key]
  permissions_boundary = aws_iam_policy.service_boundary[each.key].arn

  # apply-identity に CreateServiceRoles を付与してから role を作る（deployment-identity/ADR-0003 決定8）。
  depends_on = [aws_iam_role_policy_attachment.manage]
}

resource "aws_iam_role_policy" "service" {
  for_each = local.service_ci_roles

  name   = each.value.name
  role   = aws_iam_role.service[each.key].name
  policy = jsonencode({ Version = "2012-10-17", Statement = local.service_ci_statements[each.key] })
}

# 払い出しの契約は同じアカウントに置き、RAM で共有しない（repository-wide/ADR-0605 決定8）。
resource "aws_ssm_parameter" "service_contract" {
  #checkov:skip=CKV2_AWS_34:値は ARN と名前と版で秘密ではない。サービス基盤のリポジトリの CI が読むので、SecureString にすると鍵の復号の付与が要る（repository-wide/ADR-0605 決定8）。撤回: 秘密の値を載せるとき
  count = local.service_provisioned ? 1 : 0

  name = "/${local.project}/deployment-identity/service-contract"
  type = "String"
  tier = "Standard"
  value = jsonencode({
    account_id             = data.aws_caller_identity.current.account_id
    role_arns              = local.service_handoff_role_arns
    state_bucket           = var.service.bucket_names.state
    state_key_arn          = var.service_state_key_arn
    contract_version       = var.service.contract_version
    oidc_provider_arn      = aws_iam_openid_connect_provider.github.arn
    push_role_boundary_arn = local.boundary_policy_arns["image-registry"]
    output_buckets         = { plan = var.service.bucket_names.plan, apply = var.service.bucket_names.apply }
  })

  depends_on = [aws_iam_role_policy_attachment.manage]
}

locals {
  # computed の arn を読まず名前から組み、作成の plan でも契約の値と Key Policy の文書が決まる。r を読むのは role の作成を待つ依存の
  # ためで、KMS は存在しない principal を名指す Key Policy を拒む（state-backend の鍵の入力に渡す）。
  service_handoff_role_arns = { for k, r in aws_iam_role.service : k => "${local.iam_arn_prefix}:role/${local.service_ci_roles[k].name}" if r.name == local.service_ci_roles[k].name }
}
