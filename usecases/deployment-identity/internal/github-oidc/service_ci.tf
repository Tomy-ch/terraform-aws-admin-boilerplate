# kics-scan disable=e592a0c5-5bdb-414c-9066-5dba7cdea370,e38a8e0a-b88b-4902-b3fe-b0fcb17d5c10
# e592a0c5（IAM Access Analyzer）: KICS はファイルごとに analyzer の宣言を求める。analyzer はアカウント単位の統制で account-baseline が持つ（docs/v1.0-plan/scope.md 第7節）。撤回: KICS がファイルの外の宣言を数えるようになったとき。
# e38a8e0a（tag）: tag は共通の単一入力でだけ付ける（ADR-0204 決定5）。この module はその入力を持たず、tag の書き込みの権限も持たない（deployment-identity/ADR-0201）。撤回: 共通の tag 入力を配線したとき。

# サービス基盤のリポジトリの CI の4つの role と役割ごとの boundary と、払い出しの契約の parameter（deployment-identity/ADR-0003 決定1-6）。
# 置くかは provision_service だけで決める（同 決定8）。

locals {
  service_ci_roles = local.service_provisioned ? {
    for r, e in { plan = "plan", backend = "apply", resource = "apply", unlock = "unlock" } : r => { name = "${var.name_prefix}-ci-service-${r}", environment = "${var.env}-service-${e}" }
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

  service_state_bucket_arn = local.service_provisioned ? "arn:${data.aws_partition.current.partition}:s3:::${var.service.bucket_names.state}" : ""
  service_plan_bucket_arn  = local.service_provisioned ? "arn:${data.aws_partition.current.partition}:s3:::${var.service.bucket_names.plan}" : ""
  service_apply_bucket_arn = local.service_provisioned ? "arn:${data.aws_partition.current.partition}:s3:::${var.service.bucket_names.apply}" : ""
  service_state_objects    = local.service_provisioned ? sort([for k in var.service.state_keys : "${local.service_state_bucket_arn}/${k}"]) : []
  service_lock_keys        = local.service_provisioned ? sort([for k in var.service.state_keys : "${k}.tflock"]) : []
  service_lock_objects     = [for k in local.service_lock_keys : "${local.service_state_bucket_arn}/${k}"]

  # 新設の image-registry の専用の名前の範囲（deployment-identity/ADR-0003 決定7）。image-registry の公開契約の導出（<project>-<env>/<名前>、
  # <project>-<env>-ecr-publish-<名前>、alias/<project>-<env>-ecr）を、所有者が割り当てた token で組む。
  service_registry_prefix      = local.service_provisioned ? "${var.service.registry_project}-${var.env}" : ""
  service_registry_repo_arn    = "arn:${data.aws_partition.current.partition}:ecr:${local.regional_arn_suffix}:repository/${local.service_registry_prefix}/*"
  service_registry_push_prefix = "${local.service_registry_prefix}-ecr-publish-"
  service_registry_push_arn    = "${local.iam_arn_prefix}:role/${local.service_registry_push_prefix}*"
  service_registry_alias_name  = "alias/${local.service_registry_prefix}-ecr"
  service_registry_alias_arn   = "arn:${data.aws_partition.current.partition}:kms:${local.regional_arn_suffix}:${local.service_registry_alias_name}"
  # 共有鍵の作成時に付ける所有の tag（deployment-identity/ADR-0003 決定4、repository-wide/ADR-0605 決定8）。権限の条件と契約に同じ対を使う。
  service_registry_owner_tag = { key = "${local.project}:registry-owner", value = local.service_provisioned ? var.service.registry_project : "" }
  service_registry_key_arn   = "arn:${data.aws_partition.current.partition}:kms:${local.regional_arn_suffix}:key/*"
  service_registry_key_spec = {
    "kms:KeySpec"  = "SYMMETRIC_DEFAULT"
    "kms:KeyUsage" = "ENCRYPT_DECRYPT"
  }
  # 作成後の鍵の側の許可は、鍵の4条件と所有の tag の対を持つ鍵に限る。この対の後付けは作成の要求に限る（TagResource は要求と資源の
  # 両方の対を求める）。tag の key の集合は閉じない（受け側の共通の tag と一緒に送れる）。
  service_registry_repo_request = { "aws:RequestTag/${local.service_registry_owner_tag.key}" = local.service_registry_owner_tag.value }
  service_registry_owned_repo   = { "ecr:ResourceTag/${local.service_registry_owner_tag.key}" = local.service_registry_owner_tag.value }

  service_registry_owned_key = {
    StringEquals = merge(local.service_registry_key_spec, { "kms:KeyOrigin" = "AWS_KMS", "aws:ResourceTag/${local.service_registry_owner_tag.key}" = local.service_registry_owner_tag.value })
    Bool         = { "kms:MultiRegion" = "false" }
  }

  # 新規の範囲の repository と push の role の読み取り（plan と apply）と管理（apply）。repository の削除と、push の role の
  # boundary の解除は与えない（deployment-identity/ADR-0003 決定4・5）。push の role は inline policy だけを持つ。
  service_registry_read = [
    { Sid = "ReadServiceRegistryKey", Effect = "Allow", Action = ["kms:DescribeKey", "kms:GetKeyPolicy", "kms:GetKeyRotationStatus", "kms:ListResourceTags"], Resource = local.service_registry_key_arn, Condition = local.service_registry_owned_key },
    { Sid = "ListServiceRegistryAliases", Effect = "Allow", Action = "kms:ListAliases", Resource = "*" },
    { Sid = "ReadServiceRepositories", Effect = "Allow", Action = ["ecr:DescribeRepositories", "ecr:GetLifecyclePolicy", "ecr:GetRepositoryPolicy", "ecr:ListTagsForResource"], Resource = local.service_registry_repo_arn, Condition = { StringEquals = local.service_registry_owned_repo } },
    # iam:GetRole は iam:PermissionsBoundary を受けるので、別の boundary を持つ role を除く。IfExists は、作成の直後でまだ見えない
    # role と消えた role への要求を NoSuchEntity に届かせる（Provider は NoSuchEntity だけを待つ）。残る読み取りは tag の条件しか
    # 受けず、push の role は tag を持てないので、接頭辞だけで限る（deployment-identity/ADR-0201 決定13 の SP1）。
    { Sid = "GetServicePushRoles", Effect = "Allow", Action = "iam:GetRole", Resource = local.service_registry_push_arn, Condition = { StringEqualsIfExists = { "iam:PermissionsBoundary" = lookup(local.boundary_policy_arns, "image-registry", "") } } },
    { Sid = "ReadServicePushRoles", Effect = "Allow", Action = ["iam:GetRolePolicy", "iam:ListAttachedRolePolicies", "iam:ListRolePolicies"], Resource = local.service_registry_push_arn },
  ]
  service_registry_manage = [
    { Sid = "CreateServiceRepositories", Effect = "Allow", Action = "ecr:CreateRepository", Resource = local.service_registry_repo_arn, Condition = { StringEquals = local.service_registry_repo_request } },
    # 既存 repository の tag の更新でも、要求に資源と同じ所有の対を含める。共通の tag だけの更新は拒む（deployment-identity/ADR-0003 決定4）。
    { Sid = "TagServiceRepositories", Effect = "Allow", Action = "ecr:TagResource", Resource = local.service_registry_repo_arn, Condition = { StringEquals = merge(local.service_registry_repo_request, local.service_registry_owned_repo) } },
    {
      Sid    = "ManageServiceRepositories"
      Effect = "Allow"
      Action = [
        "ecr:DeleteLifecyclePolicy",
        "ecr:DeleteRepositoryPolicy",
        "ecr:PutImageScanningConfiguration",
        "ecr:PutImageTagMutability",
        "ecr:PutLifecyclePolicy",
        "ecr:SetRepositoryPolicy",
      ]
      Resource  = local.service_registry_repo_arn
      Condition = { StringEquals = local.service_registry_owned_repo }
    },
    {
      Sid    = "ManageServicePushRoles"
      Effect = "Allow"
      Action = [
        "iam:CreateRole",
        "iam:DeleteRole",
        "iam:DeleteRolePolicy",
        "iam:DetachRolePolicy",
        "iam:PutRolePermissionsBoundary",
        "iam:PutRolePolicy",
        "iam:UpdateAssumeRolePolicy",
        "iam:UpdateRole",
        "iam:UpdateRoleDescription",
      ]
      Resource  = local.service_registry_push_arn
      Condition = { StringEquals = { "iam:PermissionsBoundary" = lookup(local.boundary_policy_arns, "image-registry", "") } }
    },
    { Sid = "ListServicePushRoleInstanceProfiles", Effect = "Allow", Action = "iam:ListInstanceProfilesForRole", Resource = local.service_registry_push_arn },
    {
      Sid      = "CreateServiceRegistryKey"
      Effect   = "Allow"
      Action   = "kms:CreateKey"
      Resource = "*"
      Condition = {
        StringEquals         = merge(local.service_registry_key_spec, { "aws:RequestedRegion" = data.aws_region.current.region, "aws:RequestTag/${local.service_registry_owner_tag.key}" = local.service_registry_owner_tag.value })
        StringEqualsIfExists = { "kms:KeyOrigin" = "AWS_KMS" }
        BoolIfExists         = { "kms:MultiRegion" = "false" }
      }
    },
    {
      Sid      = "TagServiceRegistryKey"
      Effect   = "Allow"
      Action   = "kms:TagResource"
      Resource = local.service_registry_key_arn
      Condition = merge(local.service_registry_owned_key, {
        StringEquals = merge(local.service_registry_owned_key.StringEquals, { "aws:RequestTag/${local.service_registry_owner_tag.key}" = local.service_registry_owner_tag.value })
      })
    },
    { Sid = "ManageServiceRegistryKey", Effect = "Allow", Action = ["kms:CreateAlias", "kms:EnableKeyRotation", "kms:PutKeyPolicy"], Resource = local.service_registry_key_arn, Condition = local.service_registry_owned_key },
    { Sid = "CreateServiceRegistryAlias", Effect = "Allow", Action = "kms:CreateAlias", Resource = local.service_registry_alias_arn },
    { Sid = "DenyServiceRegistryKeyLockoutBypass", Effect = "Deny", Action = ["kms:CreateKey", "kms:PutKeyPolicy"], Resource = "*", Condition = { Bool = { "kms:BypassPolicyLockoutSafetyCheck" = "true" } } },
  ]

  # 本リポジトリから引き継ぐ既存の資源（deployment-identity/ADR-0003 決定4・7）。所有の tag を持たないので、所有の条件を置かず、
  # 入力 transfer から組んだ完全な ARN だけに許す。名前は image-registry の公開契約の導出を本リポジトリの token で組む。
  service_transfer           = local.service_provisioned ? try(var.service.transfer, null) : null
  service_transfer_names     = local.service_transfer == null ? [] : sort(local.service_transfer.repositories)
  service_transfer_repo_arns = [for k in local.service_transfer_names : "arn:${data.aws_partition.current.partition}:ecr:${local.regional_arn_suffix}:repository/${var.name_prefix}/${k}"]
  service_transfer_push_arns = [for k in local.service_transfer_names : "${local.iam_arn_prefix}:role/${var.name_prefix}-ecr-publish-${k}"]
  service_transfer_key_arn   = local.service_transfer == null ? "" : "arn:${data.aws_partition.current.partition}:kms:${local.regional_arn_suffix}:key/${local.service_transfer.key_id}"
  service_transfer_read = [for st in [
    { Sid = "ReadTransferredRepositories", Effect = "Allow", Action = ["ecr:DescribeRepositories", "ecr:GetLifecyclePolicy", "ecr:GetRepositoryPolicy", "ecr:ListTagsForResource"], Resource = local.service_transfer_repo_arns },
    { Sid = "ReadTransferredKey", Effect = "Allow", Action = ["kms:DescribeKey", "kms:GetKeyPolicy", "kms:GetKeyRotationStatus", "kms:ListResourceTags"], Resource = local.service_transfer_key_arn },
    { Sid = "ReadTransferredPushRoles", Effect = "Allow", Action = ["iam:GetRole", "iam:GetRolePolicy", "iam:ListAttachedRolePolicies", "iam:ListRolePolicies"], Resource = local.service_transfer_push_arns },
  ] : st if local.service_transfer != null]
  # repository の作成・削除・tag、鍵の作成・tag・alias、push の role の作成・削除と managed policy の付け外しは与えない（同 決定4）。
  service_transfer_manage = [for st in [
    {
      Sid      = "ManageTransferredRepositories"
      Effect   = "Allow"
      Action   = ["ecr:DeleteLifecyclePolicy", "ecr:DeleteRepositoryPolicy", "ecr:PutImageScanningConfiguration", "ecr:PutImageTagMutability", "ecr:PutLifecyclePolicy", "ecr:SetRepositoryPolicy"]
      Resource = local.service_transfer_repo_arns
    },
    { Sid = "ManageTransferredKey", Effect = "Allow", Action = ["kms:EnableKeyRotation", "kms:PutKeyPolicy"], Resource = local.service_transfer_key_arn },
    {
      Sid       = "ManageTransferredPushRoles"
      Effect    = "Allow"
      Action    = ["iam:DeleteRolePolicy", "iam:PutRolePermissionsBoundary", "iam:PutRolePolicy", "iam:UpdateAssumeRolePolicy", "iam:UpdateRole", "iam:UpdateRoleDescription"]
      Resource  = local.service_transfer_push_arns
      Condition = { StringEquals = { "iam:PermissionsBoundary" = lookup(local.boundary_policy_arns, "image-registry", "") } }
    },
  ] : st if local.service_transfer != null]

  # 引き継いだ env では共有鍵を新設しないので、資源の role から新設用の鍵と alias の文を外す。plan の role の所有の対を持つ鍵の読み取りと、
  # alias の一覧と lockout の検査の迂回を拒む Deny は残す（deployment-identity/ADR-0003 決定4）。
  service_registry_new_key_sids = local.service_transfer == null ? [] : ["ReadServiceRegistryKey", "CreateServiceRegistryKey", "TagServiceRegistryKey", "ManageServiceRegistryKey", "CreateServiceRegistryAlias"]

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
    ], local.service_registry_read, local.service_transfer_read)
    backend = [
      { Sid = "ListServiceState", Effect = "Allow", Action = "s3:ListBucket", Resource = local.service_state_bucket_arn },
      { Sid = "WriteServiceState", Effect = "Allow", Action = ["s3:GetObject", "s3:PutObject"], Resource = sort(concat(local.service_state_objects, local.service_lock_objects)) },
      { Sid = "DeleteServiceLock", Effect = "Allow", Action = "s3:DeleteObject", Resource = local.service_lock_objects },
      { Sid = "WriteServiceApplyOutput", Effect = "Allow", Action = "s3:PutObject", Resource = "${local.service_apply_bucket_arn}/apply/*" },
      local.service_contract_read,
    ]
    resource = concat([for st in concat(local.service_registry_read, local.service_registry_manage) : st if !contains(local.service_registry_new_key_sids, st.Sid)], local.service_transfer_read, local.service_transfer_manage)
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

  # boundary の上限を保ったまま文書サイズを抑える（deployment-identity/ADR-0003 決定5、ADR-0201 決定21）。
  service_boundary_groups = { for r, sts in local.service_ci_statements : r => {
    for st in sts : jsonencode({ Effect = st.Effect, Resource = st.Resource, Condition = lookup(st, "Condition", null) }) => { sid = st.Sid, actions = flatten([st.Action]) }...
  } }
  # Condition が無く、Resource に接頭辞の pattern を持つ組には、まとめた role の文の Sid のうち辞書順で最初のものを Sid に付ける
  # （conftest/plan の deployment_identity_wildcard_allows が名指す）。role の文はちょうど1つの組に入り、Sid は inline policy の中で
  # 一意なので、boundary の中でも一意である。文書の長さを抑えるため、ほかの組には Sid を付けず、1つだけの Action は文字列にする。
  service_boundary_allow = { for r, g in local.service_boundary_groups : r => [for k, sts in g : merge(
    { for kk, v in jsondecode(k) : kk => v if v != null },
    jsondecode(k).Condition == null && anytrue([for res in flatten([jsondecode(k).Resource]) : res != "*" && strcontains(res, "*")]) ? { Sid = sort([for st in sts : st.sid])[0] } : {},
    { Action = jsondecode(length(distinct(flatten([for st in sts : st.actions]))) == 1 ? jsonencode(one(distinct(flatten([for st in sts : st.actions])))) : jsonencode(sort(distinct(flatten([for st in sts : st.actions]))))) },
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
    backend = [
      { actions = ["kms:Decrypt", "kms:GenerateDataKey"], objects = sort(concat(local.service_state_objects, local.service_lock_objects, ["${local.service_apply_bucket_arn}/apply/*"])) },
    ]
    unlock = [
      { actions = ["kms:Decrypt"], objects = local.service_lock_objects },
    ]
  } : {}
  # 新規の範囲の repository の作成で ECR が呼び手の資格で鍵を読み、grant を作る。共有鍵の Key Policy が資源の role を名指して
  # ECR 経由に限って許す（deployment-identity/ADR-0003 決定4）ので、資源の role の boundary にだけ、その経路の上限を置く。
  # ECR 経由の上限も、所有の tag の対を持つ鍵に限る。
  service_registry_ecr_via = {
    "kms:ViaService"                                          = "ecr.${data.aws_region.current.region}.amazonaws.com"
    "aws:ResourceTag/${local.service_registry_owner_tag.key}" = local.service_registry_owner_tag.value
  }
  service_boundary_ecr_key = local.service_provisioned ? [
    {
      Effect    = "Allow"
      Action    = "kms:DescribeKey"
      Resource  = local.service_registry_key_arn
      Condition = { StringEquals = local.service_registry_ecr_via }
    },
    {
      Effect    = "Allow"
      Action    = "kms:CreateGrant"
      Resource  = local.service_registry_key_arn
      Condition = { StringEquals = local.service_registry_ecr_via, Bool = { "kms:GrantIsForAWSResource" = "true" } }
    },
  ] : []
  # 引き継いだ鍵は所有の tag を持たないので、ECR 経由の上限を、その鍵の完全な ARN に所有の条件なしで置く（deployment-identity/ADR-0003 決定4）。
  service_boundary_transfer_key = [for st in [
    {
      Effect    = "Allow"
      Action    = "kms:DescribeKey"
      Resource  = local.service_transfer_key_arn
      Condition = { StringEquals = { "kms:ViaService" = "ecr.${data.aws_region.current.region}.amazonaws.com" } }
    },
    {
      Effect    = "Allow"
      Action    = "kms:CreateGrant"
      Resource  = local.service_transfer_key_arn
      Condition = { StringEquals = { "kms:ViaService" = "ecr.${data.aws_region.current.region}.amazonaws.com" }, Bool = { "kms:GrantIsForAWSResource" = "true" } }
    },
  ] : st if local.service_transfer != null]
  # 資源の role の boundary の ECR 経由の鍵の上限は、引き継がない env では所有の対を持つ鍵に、引き継いだ env では引き継いだ鍵に置く（同 決定4）。
  service_boundary_resource_key = local.service_transfer == null ? local.service_boundary_ecr_key : local.service_boundary_transfer_key
  service_boundary_crypto = { for r, cs in local.service_crypto_scope : r => [for c in cs : {
    Effect   = "Allow"
    Action   = c.actions
    Resource = "arn:${data.aws_partition.current.partition}:kms:${local.regional_arn_suffix}:key/*"
    Condition = {
      StringEquals = { "kms:ViaService" = "s3.${data.aws_region.current.region}.amazonaws.com" }
      StringLike   = { "kms:EncryptionContext:aws:s3:arn" = c.objects }
    }
  }] }
  # 統制の変更の Deny（deployment-identity/ADR-0003 決定5）を、サービスの単位の wildcard でまとめる。サービス基盤の CI の Allow はこれらの
  # サービスの Action を含まないので、拒む範囲を広げても権限を削らない（元の列挙を包むことと Allow に当たらないことは Unit Test が見る）。
  service_governance_deny_actions = [
    "account:CloseAccount", "cloudformation:*OrganizationsAccess", "cloudformation:*StackInstances", "cloudformation:*StackSet*",
    "iam:*AccountPasswordPolicy", "iam:*OrganizationsRoot*", "organizations:*", "sso:*", "sts:AssumeRoot",
  ]
  # identity の3つの Bucket は、名前の後ろに * を付けた1件で Bucket とその object を拒む。拒む範囲が広がるのは、その完全な名前で
  # 始まる Bucket だけである。
  service_boundary_deny = [
    {
      Effect = "Deny"
      Action = "*"
      Resource = concat(
        [for b in [var.state_bucket_arn, var.plan_output_bucket_arn, var.apply_output_bucket_arn] : "${b}*"],
        [var.state_key_arn, var.output_key_arn],
        local.ci_arn_patterns, [aws_iam_openid_connect_provider.github.arn],
        [for p in local.break_glass_arn_prefixes : "${p}*"],
      )
    },
    { Effect = "Deny", Action = concat(local.service_governance_deny_actions, ["iam:DeleteRolePermissionsBoundary"]), Resource = "*" },
  ]
}

resource "aws_iam_policy" "service_boundary" {
  for_each = local.service_ci_roles

  name = "${var.name_prefix}-ci-service-${each.key}-boundary"
  policy = jsonencode({
    Version   = "2012-10-17"
    Statement = concat(local.service_boundary_allow[each.key], lookup(local.service_boundary_crypto, each.key, []), each.key == "resource" ? local.service_boundary_resource_key : [], local.service_boundary_deny)
  })

  # 入力の長さで伸びるので、IAM の上限（6,144 文字）を超える文書を plan で止める（deployment-identity/ADR-0201 決定21）。
  lifecycle {
    precondition {
      condition = length(jsonencode({
        Version   = "2012-10-17"
        Statement = concat(local.service_boundary_allow[each.key], lookup(local.service_boundary_crypto, each.key, []), each.key == "resource" ? local.service_boundary_resource_key : [], local.service_boundary_deny)
      })) <= 6144
      error_message = "サービス基盤の CI の boundary ${each.key} の文書が、customer managed policy の上限の 6,144 文字を超えます。"
    }
  }

  depends_on = [aws_iam_role_policy_attachment.service_manage]
}

resource "aws_iam_role" "service" {
  for_each = local.service_ci_roles

  name                 = each.value.name
  max_session_duration = 3600
  assume_role_policy   = local.service_trust_policies[each.key]
  permissions_boundary = aws_iam_policy.service_boundary[each.key].arn

  # apply-identity に払い出しの管理の policy（role の作成権限）を付けてから作る（deployment-identity/ADR-0003 決定8）。
  depends_on = [aws_iam_role_policy_attachment.service_manage]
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
    image_registry = {
      project           = var.service.registry_project
      repository_prefix = "${local.service_registry_prefix}/"
      push_role_prefix  = local.service_registry_push_prefix
      # 新設を許す共有鍵の alias の完全名。引き継いだ env（版 "3"）では新設を許さないので null（repository-wide/ADR-0605 決定8）。
      key_alias_name = local.service_transfer == null ? local.service_registry_alias_name : null
      owner_tag      = local.service_registry_owner_tag
    }
  })

  lifecycle {
    precondition {
      condition     = var.service.registry_project != local.project
      error_message = "service.registry_project が、本リポジトリの project と同じです。"
    }
  }

  depends_on = [aws_iam_role_policy_attachment.service_manage]
}

locals {
  # computed の arn を読まず名前から組み、作成の plan でも契約の値と Key Policy の文書が決まる。r を読むのは role の作成を待つ依存の
  # ためで、KMS は存在しない principal を名指す Key Policy を拒む（state-backend の鍵の入力に渡す）。
  service_handoff_role_arns = { for k, r in aws_iam_role.service : k => "${local.iam_arn_prefix}:role/${local.service_ci_roles[k].name}" if r.name == local.service_ci_roles[k].name }
}
