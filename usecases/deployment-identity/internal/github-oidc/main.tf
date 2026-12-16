# kics-scan disable=e592a0c5-5bdb-414c-9066-5dba7cdea370,e38a8e0a-b88b-4902-b3fe-b0fcb17d5c10
# e592a0c5（IAM Access Analyzer）: KICS はファイルごとに analyzer の宣言を求める。analyzer はアカウント単位の統制で account-baseline が持つ（docs/v1.0-plan/scope.md 第7節）。撤回: KICS がファイルの外の宣言を数えるようになったとき。
# e38a8e0a（tag）: tag は共通の単一入力でだけ付ける（ADR-0204 決定5）。この module はその入力を持たず、tag の書き込みの権限も持たない（deployment-identity/ADR-0201）。撤回: 共通の tag 入力を配線したとき。

data "aws_caller_identity" "current" {}
data "aws_region" "current" {}
data "aws_partition" "current" {}

# thumbprint_list は書かない（deployment-identity/ADR-0101 決定4）。
resource "aws_iam_openid_connect_provider" "github" {
  url            = "https://token.actions.githubusercontent.com"
  client_id_list = ["sts.amazonaws.com"]
}

locals {
  issuer = "token.actions.githubusercontent.com"

  # immutable 形式の sub（deployment-identity/ADR-0101 決定2・7）。改名の前の名前は、同じ ID の2つ目の値として並べる（同 決定8）。
  sub_prefixes = [for r in compact([var.github.repository, var.github.previous_repository]) : "repo:${var.github.owner}@${var.github.owner_id}/${r}@${var.github.repository_id}"]
  # 値が1つなら文字列、2つなら配列にする。条件式は型の違う2つの値を返せないので、tuple の添字で選ぶ。
  subs = { for k, r in local.roles : k => [for p in local.sub_prefixes : "${p}:environment:${r.environment}"] }

  roles = {
    plan            = { name = "${var.name_prefix}-ci-plan", environment = "${var.env}-plan" }
    apply           = { name = "${var.name_prefix}-ci-apply", environment = "${var.env}-apply" }
    apply_identity  = { name = "${var.name_prefix}-ci-apply-identity", environment = "${var.env}-apply-identity" }
    unlock_identity = { name = "${var.name_prefix}-ci-unlock-identity", environment = "${var.env}-unlock-identity" }
    unlock          = { name = "${var.name_prefix}-ci-unlock", environment = "${var.env}-unlock" }
    integration     = { name = "${var.name_prefix}-ci-integration", environment = "${var.env}-integration", envs = ["sandbox"] }
    cleanup         = { name = "${var.name_prefix}-ci-cleanup", environment = "${var.env}-cleanup", envs = ["sandbox"] }
    # Config の検証の role（deployment-identity/ADR-0201 決定25）。
    integration_config = { name = "${var.name_prefix}-ci-integration-config", environment = "${var.env}-integration-config", envs = ["sandbox"] }
    ops_plan           = { name = "${var.name_prefix}-ci-ops-plan", environment = "${var.env}-ops-plan" }
    ops_apply          = { name = "${var.name_prefix}-ci-ops-apply", environment = "${var.env}-ops-apply" }
    ops_verify         = { name = "${var.name_prefix}-ci-ops-verify", environment = "${var.env}-ops-verify" }
  }

  # envs を持つ役割は、その env でだけ作る（deployment-identity/ADR-0001 決定1、ADR-0201 決定23-25）。
  env_roles   = { for k, r in local.roles : k => r if contains(try(r.envs, [var.env]), var.env) }
  integration = contains(keys(local.env_roles), "integration")

  # apply-identity は他の role を管理する権限を持つので、resource を分けて先に書き込む（deployment-identity/ADR-0201 決定4）。
  ci_roles = { for k, r in local.env_roles : k => r if k != "apply_identity" }

  # role の作成を待たずに決まる ARN。apply-identity の policy が、まだ無い role を管理する権限を先に持てる。
  role_arns = { for k, r in local.env_roles : k => "arn:${data.aws_partition.current.partition}:iam::${data.aws_caller_identity.current.account_id}:role/${r.name}" }

  trust_policies = { for k, r in local.env_roles : k => jsonencode({
    Version = "2012-10-17"
    Statement = [
      {
        Effect    = "Allow"
        Principal = { Federated = aws_iam_openid_connect_provider.github.arn }
        Action    = "sts:AssumeRoleWithWebIdentity"
        Condition = merge({
          StringEquals = {
            "${local.issuer}:aud"                 = "sts.amazonaws.com"
            "${local.issuer}:sub"                 = [local.subs[k][0], local.subs[k]][length(local.subs[k]) - 1]
            "${local.issuer}:repository_id"       = var.github.repository_id
            "${local.issuer}:repository_owner_id" = var.github.owner_id
          }
        }, try(local.session_name_conditions[k], {}))
      },
    ]
  }) }

  # ops-plan の session の名前（aws:userid の後半で、manifest の key に入る）を、ops-migrate の実行 ID の形（英小文字・数字・
  # ハイフン。ハイフンで始まらない）に限る（deployment-identity/ADR-0201 決定27）。StringLike は文字の集合を書けないので、
  # STS が session の名前に許す文字のうち、実行 ID に無い文字を含む名前と、ハイフンで始まる名前を StringNotLike で拒む。
  session_name_conditions = {
    ops_plan = { StringNotLike = { "sts:RoleSessionName" = concat(["-*"], [for c in concat([for i in range(26) : substr("ABCDEFGHIJKLMNOPQRSTUVWXYZ", i, 1)], ["+", "=", ",", ".", "@", "_"]) : "*${c}*"]) } }
  }

  all_roles    = merge(aws_iam_role.this, { apply_identity = aws_iam_role.apply_identity })
  all_policies = merge(aws_iam_role_policy.this, { apply_identity = aws_iam_role_policy.apply_identity })
}

resource "aws_iam_role" "apply_identity" {
  name                 = local.roles.apply_identity.name
  max_session_duration = 3600
  assume_role_policy   = local.trust_policies.apply_identity
}

resource "aws_iam_role" "this" {
  for_each = local.ci_roles

  name                 = each.value.name
  max_session_duration = 3600
  assume_role_policy   = local.trust_policies[each.key]

  # 同じ apply で role を足すとき、apply-identity が CreateRole の権限を得てから作る。
  depends_on = [aws_iam_role_policy.apply_identity]
}

moved {
  from = aws_iam_role.this["apply_identity"]
  to   = aws_iam_role.apply_identity
}

resource "aws_iam_role_policies_exclusive" "this" {
  for_each = local.env_roles

  role_name    = local.all_roles[each.key].name
  policy_names = [local.all_policies[each.key].name]
}

# apply-identity の role に env によらず付ける（deployment-identity/ADR-0201 決定21）。
resource "aws_iam_policy" "manage" {
  name = local.manage_policy_name
  policy = jsonencode({
    Version   = "2012-10-17"
    Statement = local.manage_statements
  })
}

# 管理アカウントの apply-identity の role にだけ付ける（deployment-identity/ADR-0201 決定7）。
resource "aws_iam_policy" "governance" {
  count = local.management ? 1 : 0

  name = local.governance_policy_name
  policy = jsonencode({
    Version   = "2012-10-17"
    Statement = local.governance_manage_statements
  })

  # 同じ apply で、apply-identity が CreatePolicy の権限を得てから作る（決定4 と同じ順序）。
  depends_on = [aws_iam_role_policy.apply_identity]
}

# 組織の型・OU・アカウントの構成（deployment-identity/ADR-0201 決定4・7）。管理アカウントの apply-identity の role にだけ付ける。
resource "aws_iam_policy" "governance_5" {
  count = local.management ? 1 : 0

  name   = local.governance_5_policy_name
  policy = jsonencode(local.governance_5_document)

  depends_on = [aws_iam_role_policy.apply_identity]

  lifecycle {
    # 作った直後の pattern は、組織 ID と Root ID を入力から組む。別の組織の ARN が混ざると、その組織の資源にも届く。
    precondition {
      condition = var.organization == null || alltrue([
        for a in concat(
          [var.organization.root_arn, var.organization.management_account_arn],
          values(var.organization.member_account_arns), values(var.organization.organizational_unit_arns), values(var.organization.policy_arns),
        ) : startswith(a, "${local.org_arn_prefix}:") && strcontains(a, "/${var.organization.id}/")
      ])
      error_message = "organization の ARN が、この role と同じ partition の管理アカウントの、organization.id の組織のものではありません。organization-baseline の organization を渡してください。"
    }

    # customer managed policy の上限（空白を除いて 6,144 文字）。
    precondition {
      condition     = length(jsonencode(local.governance_5_document)) <= 6144
      error_message = "governance-5 の本文が 6,144 文字を超えます。organization の ARN が多すぎます。"
    }
  }
}

# Organizations policy の更新・削除・付け外し（deployment-identity/ADR-0201 決定4・7）。管理アカウントの apply-identity の role にだけ付ける。
resource "aws_iam_policy" "governance_6" {
  count = local.management ? 1 : 0

  name   = local.governance_6_policy_name
  policy = jsonencode(local.governance_6_document)

  depends_on = [aws_iam_role_policy.apply_identity]

  lifecycle {
    precondition {
      condition     = length(jsonencode(local.governance_6_document)) <= 6144
      error_message = "governance-6 の本文が 6,144 文字を超えます。organization の ARN が多すぎます。"
    }
  }
}

# 委任管理者の指定と解除（deployment-identity/ADR-0201 決定7・21）。
resource "aws_iam_policy" "governance_2" {
  count = local.management ? 1 : 0

  name = local.governance_2_policy_name
  policy = jsonencode({
    Version   = "2012-10-17"
    Statement = concat(local.delegated_admin_manage_statements, local.delegated_admin_region_deny.apply)
  })

  depends_on = [aws_iam_role_policy.apply_identity]
}

# 統制の構成物の読み取り。管理アカウントの plan と apply-identity の role に付ける（deployment-identity/ADR-0201 決定7・21）。
# apply-identity の inline policy から文を受け取るので、inline policy の書き込みに依存させない（決定21）。
resource "aws_iam_policy" "governance_read" {
  count = local.management ? 1 : 0

  name = local.governance_read_policy_name
  policy = jsonencode({
    Version   = "2012-10-17"
    Statement = concat(local.governance_read_statements, local.account_ids_read_statements, local.ec2_report_read_statements)
  })
}

# 委任管理者の指定と、既存の組織の構成物の読み取り。管理アカウントの plan と apply-identity の role に付ける
# （deployment-identity/ADR-0201 決定4・7・21）。
resource "aws_iam_policy" "governance_read_3" {
  count = local.management ? 1 : 0

  name   = local.governance_read_3_policy_name
  policy = jsonencode(local.governance_read_3_document)

  depends_on = [aws_iam_role_policy.apply_identity]

  lifecycle {
    precondition {
      condition     = var.organization == null || startswith(var.organization.management_account_arn, "${local.org_arn_prefix}:")
      error_message = "organization の ARN が、この role と同じ partition の管理アカウントのものではありません。organization-baseline の organization を渡してください。"
    }

    # customer managed policy の上限（空白を除いて 6,144 文字）。
    precondition {
      condition     = length(jsonencode(local.governance_read_3_document)) <= 6144
      error_message = "governance-read-3 の本文が 6,144 文字を超えます。organization の ARN が多すぎます。"
    }
  }
}

# 統制の policy の本文を jsonencode する前の構造。本文は1要素でも plan で決まらないと全体が決まらないが、構造は要素ごとに
# 決まらない位置が plan に残るので、CI の権限の確かめが、決まらないのが Resource の要素だけであることを照らせる。
# 本文はこの構造から作る。
resource "terraform_data" "policy_structures" {
  count = local.management ? 1 : 0

  input = {
    governance_5      = local.governance_5_document
    governance_6      = local.governance_6_document
    governance_read_3 = local.governance_read_3_document
  }
}

# IAM Identity Center の permission set・付与・割当の読み取り。管理アカウントの plan の role に付ける
# （deployment-identity/ADR-0201 決定7・21）。
resource "aws_iam_policy" "governance_read_2" {
  count = local.identity_center ? 1 : 0

  name = local.governance_read_2_policy_name
  policy = jsonencode({
    Version   = "2012-10-17"
    Statement = local.identity_center_read_statements
  })

  depends_on = [aws_iam_role_policy.apply_identity]
}

# IAM Identity Center の permission set・付与・割当の書き込みと読み取り。読みを同じ付与で届け、作成の直後の読み戻しを
# 作成と同じ反映に揃える（deployment-identity/ADR-0201 決定21）。
resource "aws_iam_policy" "governance_3" {
  count = local.identity_center ? 1 : 0

  name = local.governance_3_policy_name
  policy = jsonencode({
    Version   = "2012-10-17"
    Statement = concat(local.identity_center_manage_statements, local.identity_center_read_statements)
  })

  # 文を members へ移すときに権限が途切れないよう、members の更新と付与の後に更新する（決定7）。
  depends_on = [aws_iam_role_policy.apply_identity, aws_iam_policy.members, aws_iam_role_policy_attachment.members]
}

# EC2 の account status report の Bucket と role の作成と設定（deployment-identity/ADR-0201 決定3・7）。
resource "aws_iam_policy" "governance_4" {
  count = local.ec2_report ? 1 : 0

  name = local.governance_4_policy_name
  policy = jsonencode({
    Version   = "2012-10-17"
    Statement = local.ec2_report_manage_statements
  })

  depends_on = [aws_iam_role_policy.apply_identity]
}

resource "aws_iam_policy" "members" {
  count = local.management ? 1 : 0

  name = local.members_policy_name
  policy = jsonencode({
    Version   = "2012-10-17"
    Statement = concat(local.members_manage_statements, [for st in local.identity_center_iam_statements : st if local.identity_center])
  })

  depends_on = [aws_iam_role_policy.apply_identity]
}

# apply の role の workload の権限（deployment-identity/ADR-0201 決定17）。文を workload-2 へ移すときに権限が途切れないよう、
# workload-2 の更新の後に更新する。
resource "aws_iam_policy" "workload" {
  name = local.workload_policy_name
  policy = jsonencode({
    Version   = "2012-10-17"
    Statement = local.workload_manage_statements
  })

  depends_on = [aws_iam_role_policy.apply_identity, aws_iam_policy.workload_2, aws_iam_role_policy_attachment.workload_2]
}

resource "aws_iam_policy" "workload_read" {
  name = local.workload_read_policy_name
  policy = jsonencode({
    Version   = "2012-10-17"
    Statement = local.workload_read_statements
  })

  # 文を workload-read-2 へ移すときに権限が途切れないよう、workload-read-2 の更新と付与の後に更新する（決定17）。
  depends_on = [aws_iam_role_policy.apply_identity, aws_iam_policy.workload_read_2, aws_iam_role_policy_attachment.workload_read_2, aws_iam_role_policy_attachment.plan_workload_read_2]
}

# env の root がユースケースへ渡す値と、S3 の Bucket・CloudWatch Logs・metric alarm の読み取り（deployment-identity/ADR-0201 決定17・21）。
resource "aws_iam_policy" "workload_read_2" {
  name = local.workload_read_2_policy_name
  policy = jsonencode({
    Version   = "2012-10-17"
    Statement = concat(local.workload_read_2_statements, local.finops_read_statements, local.image_registry_role_read_statements)
  })

  depends_on = [aws_iam_role_policy.apply_identity]
}

# account-baseline と finops の管理（deployment-identity/ADR-0201 決定17・21）。
resource "aws_iam_policy" "workload_2" {
  name = local.workload_2_policy_name
  policy = jsonencode({
    Version   = "2012-10-17"
    Statement = concat(local.baseline_manage_statements, local.finops_manage_statements)
  })

  depends_on = [aws_iam_role_policy.apply_identity]
}

# S3 の Bucket・CloudWatch Logs・metric alarm の管理（deployment-identity/ADR-0201 決定13・17）。
resource "aws_iam_policy" "workload_3" {
  name = local.workload_3_policy_name
  policy = jsonencode({
    Version   = "2012-10-17"
    Statement = concat(local.storage_manage_statements, [local.workload_group_schedule_statement], local.image_registry_role_list_statements)
  })

  depends_on = [aws_iam_role_policy.apply_identity]
}

# security-tooling の管理と読み取り。security の apply の role と、読み取りは plan の role にも付ける（deployment-identity/ADR-0201 決定13・17）。
resource "aws_iam_policy" "security_tooling" {
  count = local.security ? 1 : 0

  name = local.security_tooling_policy_name
  policy = jsonencode({
    Version   = "2012-10-17"
    Statement = local.security_tooling_manage_statements
  })

  depends_on = [aws_iam_role_policy.apply_identity]
}

resource "aws_iam_policy" "security_tooling_read" {
  count = local.security ? 1 : 0

  name = local.security_tooling_read_policy_name
  policy = jsonencode({
    Version   = "2012-10-17"
    Statement = local.security_tooling_read_statements
  })

  depends_on = [aws_iam_role_policy.apply_identity]
}

# audit-evidence の管理。log-archive の apply の role に付ける（deployment-identity/ADR-0201 決定13・17）。
resource "aws_iam_policy" "audit_evidence" {
  count = local.object_lock_configurable ? 1 : 0

  name = local.audit_evidence_policy_name
  policy = jsonencode({
    Version   = "2012-10-17"
    Statement = local.audit_evidence_manage_statements
  })

  depends_on = [aws_iam_role_policy.apply_identity]
}

# audit-evidence の読み取り。log-archive の plan と apply の role に付ける（deployment-identity/ADR-0201 決定13・17）。
resource "aws_iam_policy" "audit_evidence_read" {
  count = local.object_lock_configurable ? 1 : 0

  name = local.audit_evidence_read_policy_name
  policy = jsonencode({
    Version   = "2012-10-17"
    Statement = local.audit_evidence_read_statements
  })

  depends_on = [aws_iam_role_policy.apply_identity]
}

# GuardDuty の受けの Bucket の複製の alarm の完全な ARN の管理（apply の role）と読み取り（plan と apply の role）（deployment-identity/ADR-0201 決定13・17）。
# 長さは finding の所属アカウントの件数で伸びるので、IAM の上限（6,144 文字）を超える文書を plan で止める（決定21）。
resource "aws_iam_policy" "audit_evidence_2" {
  count = local.guardduty_alarm_policies ? 1 : 0

  name   = local.audit_evidence_2_policy_name
  policy = jsonencode(local.audit_evidence_2_document)

  depends_on = [aws_iam_role_policy.apply_identity]

  lifecycle {
    precondition {
      condition     = length(jsonencode(local.audit_evidence_2_document)) <= 6144
      error_message = "audit-evidence-2 の文書が ${length(jsonencode(local.audit_evidence_2_document))} 文字で、customer managed policy の上限の 6,144 文字を超えます。audit_evidence_sources.guardduty_finding_account_ids が多すぎます。"
    }
  }
}

resource "aws_iam_policy" "audit_evidence_read_2" {
  count = local.guardduty_alarm_policies ? 1 : 0

  name   = local.audit_evidence_read_2_policy_name
  policy = jsonencode(local.audit_evidence_read_2_document)

  depends_on = [aws_iam_role_policy.apply_identity]

  lifecycle {
    precondition {
      condition     = length(jsonencode(local.audit_evidence_read_2_document)) <= 6144
      error_message = "audit-evidence-read-2 の文書が ${length(jsonencode(local.audit_evidence_read_2_document))} 文字で、customer managed policy の上限の 6,144 文字を超えます。audit_evidence_sources.guardduty_finding_account_ids が多すぎます。"
    }
  }
}

# image-registry の管理と読み取り。dev・stg・prd・sandbox の apply の role と、読み取りは plan の role にも付ける（deployment-identity/ADR-0201 決定13・17）。
resource "aws_iam_policy" "image_registry" {
  count = local.image_registry_policies ? 1 : 0

  name = local.image_registry_policy_name
  policy = jsonencode({
    Version   = "2012-10-17"
    Statement = local.image_registry_manage_statements
  })

  # 文を workload-3 へ移すときに権限が途切れないよう、workload-3 の更新と付与の後に更新する（決定17）。
  depends_on = [aws_iam_role_policy.apply_identity, aws_iam_policy.workload_3, aws_iam_role_policy_attachment.workload_3]

  lifecycle {
    precondition {
      condition     = length(jsonencode({ Version = "2012-10-17", Statement = local.image_registry_manage_statements })) <= 6144
      error_message = "image-registry の本文が 6,144 文字を超えます。image_registry_repositories の論理名が多すぎます。"
    }
  }
}

resource "aws_iam_policy" "image_registry_read" {
  count = local.image_registry_policies ? 1 : 0

  name = local.image_registry_read_policy_name
  policy = jsonencode({
    Version   = "2012-10-17"
    Statement = local.image_registry_read_statements
  })

  # 文を workload-read-2 へ移すときに権限が途切れないよう、workload-read-2 の更新と付与の後に更新する（決定17）。
  depends_on = [aws_iam_role_policy.apply_identity, aws_iam_policy.workload_read_2, aws_iam_role_policy_attachment.workload_read_2, aws_iam_role_policy_attachment.plan_workload_read_2]

  lifecycle {
    precondition {
      condition     = length(jsonencode({ Version = "2012-10-17", Statement = local.image_registry_read_statements })) <= 6144
      error_message = "image-registry-read の本文が 6,144 文字を超えます。image_registry_repositories の論理名が多すぎます。"
    }
  }
}

# push の role の書き込みの、論理名ごとの対の文の頁。apply の role に付ける（deployment-identity/ADR-0201 決定14・17）。
resource "aws_iam_policy" "image_registry_roles" {
  for_each = local.image_registry_roles_page_documents

  name   = "${var.name_prefix}-ci-apply-image-registry-${each.key}"
  policy = jsonencode(each.value)

  depends_on = [aws_iam_role_policy.apply_identity]

  lifecycle {
    precondition {
      condition     = length(var.image_registry_repositories) <= length(local.image_registry_roles_page_suffixes) * local.image_registry_roles_page_size
      error_message = "image_registry_repositories の論理名が ${length(var.image_registry_repositories)} 件で、apply の role に付ける対の文の頁が3枚（${length(local.image_registry_roles_page_suffixes) * local.image_registry_roles_page_size} 件）を超えます。apply の role の managed policy は10枚までです。"
    }
    precondition {
      condition     = length(jsonencode(each.value)) <= 6144
      error_message = "image-registry-${each.key} の文書が ${length(jsonencode(each.value))} 文字で、customer managed policy の上限の 6,144 文字を超えます。"
    }
  }
}

resource "aws_iam_role_policy_attachment" "image_registry_roles" {
  for_each = aws_iam_policy.image_registry_roles

  role       = aws_iam_role.this["apply"].name
  policy_arn = aws_iam_policy.image_registry_roles[each.key].arn

  # 付与の権限は manage-2 が持つ。
  depends_on = [aws_iam_role_policy_attachment.manage_2]
}

# image-registry の論理名ごとの boundary の作成・版の更新・削除（manage-2）と読み取り（boundary-read）。manage-2 は apply-identity の
# role に、boundary-read は apply-identity と plan の role に付ける（deployment-identity/ADR-0201 決定21）。
resource "aws_iam_policy" "manage_2" {
  count = local.image_registry_policies ? 1 : 0

  name   = local.manage_2_policy_name
  policy = jsonencode(local.manage_2_document)

  depends_on = [aws_iam_role_policy.apply_identity]
}

resource "aws_iam_policy" "boundary_read" {
  count = local.image_registry_policies ? 1 : 0

  name   = local.boundary_read_policy_name
  policy = jsonencode(local.boundary_read_document)

  depends_on = [aws_iam_role_policy.apply_identity]
}

resource "aws_iam_role_policy_attachment" "manage_2" {
  count = local.image_registry_policies ? 1 : 0

  role       = aws_iam_role.apply_identity.name
  policy_arn = aws_iam_policy.manage_2[0].arn
}

resource "aws_iam_role_policy_attachment" "boundary_read" {
  count = local.image_registry_policies ? 1 : 0

  role       = aws_iam_role.apply_identity.name
  policy_arn = aws_iam_policy.boundary_read[0].arn
}

resource "aws_iam_role_policy_attachment" "plan_boundary_read" {
  count = local.image_registry_policies ? 1 : 0

  role       = aws_iam_role.this["plan"].name
  policy_arn = aws_iam_policy.boundary_read[0].arn

  depends_on = [aws_iam_role_policy_attachment.manage_2]
}

# 検証の role と掃除の role の、usecase ごとの文（deployment-identity/ADR-0201 決定7・21・23・24）。
resource "aws_iam_policy" "replica" {
  for_each = { for k, p in local.replica_policies : k => p if local.integration }

  name = "${var.name_prefix}-ci-${each.key}"
  policy = jsonencode({
    Version   = "2012-10-17"
    Statement = each.value.statements
  })

  depends_on = [aws_iam_role_policy.apply_identity]
}

# apply の role が作る role の permissions boundary。role を作る usecase ごとに1つ（deployment-identity/ADR-0201 決定15）。
resource "aws_iam_policy" "boundary" {
  for_each = local.boundary_policy_names

  name   = each.value
  policy = local.boundary_documents[each.key]

  # 送信元の集合は入力で増やせるので、IAM の上限（6,144 文字）を超える文書を plan で止める（deployment-identity/ADR-0201 決定21）。
  lifecycle {
    precondition {
      condition     = length(local.boundary_documents[each.key]) <= 6144
      error_message = "boundary ${each.key} の文書が ${length(local.boundary_documents[each.key])} 文字で、customer managed policy の上限の 6,144 文字を超えます。"
    }
    # audit-evidence の2つは共有の Deny を持たないので、その Allow の Bucket が共有の Deny の守る Bucket と同じ名前になる入力を止める（決定15）。
    precondition {
      condition     = !contains(values(local.audit_evidence_boundary_keys), each.key) || length(setintersection(toset(values(local.audit_evidence_bucket_arns)), toset(concat([var.state_bucket_arn, var.plan_output_bucket_arn, var.apply_output_bucket_arn], local.service_bucket_arns)))) == 0
      error_message = "boundary ${each.key} の Allow の Bucket（audit-evidence の受けの Bucket と保管庫）が、state・plan の出力・apply の出力・払い出しの Bucket のどれかと同じです。この boundary は共有の Deny を持たないので、同じ名前の Bucket は受けられません。"
    }
  }

  # 論理名ごとの boundary は、apply-identity の role が manage-2 と boundary-read を持ってから作る。
  depends_on = [aws_iam_role_policy.apply_identity, aws_iam_role_policy_attachment.manage_2, aws_iam_role_policy_attachment.boundary_read]
}

# 検証の role と掃除の role への usecase ごとの policy の付与（deployment-identity/ADR-0201 決定21）。検証の器の env の
# apply-identity の role にだけ付ける。
resource "aws_iam_policy" "manage_3" {
  count = length(local.replica_policy_attach_statements) > 0 ? 1 : 0

  name = local.manage_3_policy_name
  policy = jsonencode({
    Version   = "2012-10-17"
    Statement = local.replica_policy_attach_statements
  })

  depends_on = [aws_iam_role_policy.apply_identity]
}

resource "aws_iam_role_policy_attachment" "manage_3" {
  count = length(aws_iam_policy.manage_3)

  role       = aws_iam_role.apply_identity.name
  policy_arn = aws_iam_policy.manage_3[0].arn
}

# 付け外しは policy ごとの attachment に持たせ、policy_arn で policy を参照する（repository-wide/ADR-0301 決定21、deployment-identity/ADR-0201 決定7）。
resource "aws_iam_role_policy_attachment" "manage" {
  role       = aws_iam_role.apply_identity.name
  policy_arn = aws_iam_policy.manage.arn
}

resource "aws_iam_role_policy_attachment" "governance" {
  count = local.management ? 1 : 0

  role       = aws_iam_role.apply_identity.name
  policy_arn = aws_iam_policy.governance[0].arn
}

resource "aws_iam_role_policy_attachment" "governance_5" {
  count = local.management ? 1 : 0

  role       = aws_iam_role.apply_identity.name
  policy_arn = aws_iam_policy.governance_5[0].arn
}

resource "aws_iam_role_policy_attachment" "governance_6" {
  count = local.management ? 1 : 0

  role       = aws_iam_role.apply_identity.name
  policy_arn = aws_iam_policy.governance_6[0].arn
}

resource "aws_iam_role_policy_attachment" "governance_2" {
  count = local.management ? 1 : 0

  role       = aws_iam_role.apply_identity.name
  policy_arn = aws_iam_policy.governance_2[0].arn
}

resource "aws_iam_role_policy_attachment" "governance_read" {
  count = local.management ? 1 : 0

  role       = aws_iam_role.apply_identity.name
  policy_arn = aws_iam_policy.governance_read[0].arn
}

resource "aws_iam_role_policy_attachment" "governance_read_3" {
  count = local.management ? 1 : 0

  role       = aws_iam_role.apply_identity.name
  policy_arn = aws_iam_policy.governance_read_3[0].arn
}

resource "aws_iam_role_policy_attachment" "governance_3" {
  count = local.identity_center ? 1 : 0

  role       = aws_iam_role.apply_identity.name
  policy_arn = aws_iam_policy.governance_3[0].arn
}

resource "aws_iam_role_policy_attachment" "governance_4" {
  count = local.ec2_report ? 1 : 0

  role       = aws_iam_role.apply_identity.name
  policy_arn = aws_iam_policy.governance_4[0].arn
}

resource "aws_iam_role_policy_attachment" "members" {
  count = local.management ? 1 : 0

  role       = aws_iam_role.apply_identity.name
  policy_arn = aws_iam_policy.members[0].arn
}

resource "aws_iam_role_policy_attachment" "workload" {
  role       = aws_iam_role.this["apply"].name
  policy_arn = aws_iam_policy.workload.arn
}

resource "aws_iam_role_policy_attachment" "workload_read" {
  role       = aws_iam_role.this["apply"].name
  policy_arn = aws_iam_policy.workload_read.arn
}

resource "aws_iam_role_policy_attachment" "workload_2" {
  role       = aws_iam_role.this["apply"].name
  policy_arn = aws_iam_policy.workload_2.arn
}

resource "aws_iam_role_policy_attachment" "workload_read_2" {
  role       = aws_iam_role.this["apply"].name
  policy_arn = aws_iam_policy.workload_read_2.arn
}

resource "aws_iam_role_policy_attachment" "workload_3" {
  role       = aws_iam_role.this["apply"].name
  policy_arn = aws_iam_policy.workload_3.arn
}

resource "aws_iam_role_policy_attachment" "security_tooling" {
  count = local.security ? 1 : 0

  role       = aws_iam_role.this["apply"].name
  policy_arn = aws_iam_policy.security_tooling[0].arn
}

resource "aws_iam_role_policy_attachment" "security_tooling_read" {
  count = local.security ? 1 : 0

  role       = aws_iam_role.this["apply"].name
  policy_arn = aws_iam_policy.security_tooling_read[0].arn
}

resource "aws_iam_role_policy_attachment" "audit_evidence" {
  count = local.object_lock_configurable ? 1 : 0

  role       = aws_iam_role.this["apply"].name
  policy_arn = aws_iam_policy.audit_evidence[0].arn
}

resource "aws_iam_role_policy_attachment" "audit_evidence_read" {
  count = local.object_lock_configurable ? 1 : 0

  role       = aws_iam_role.this["apply"].name
  policy_arn = aws_iam_policy.audit_evidence_read[0].arn
}

resource "aws_iam_role_policy_attachment" "audit_evidence_2" {
  count = local.guardduty_alarm_policies ? 1 : 0

  role       = aws_iam_role.this["apply"].name
  policy_arn = aws_iam_policy.audit_evidence_2[0].arn
}

resource "aws_iam_role_policy_attachment" "audit_evidence_read_2" {
  count = local.guardduty_alarm_policies ? 1 : 0

  role       = aws_iam_role.this["apply"].name
  policy_arn = aws_iam_policy.audit_evidence_read_2[0].arn
}

resource "aws_iam_role_policy_attachment" "image_registry" {
  count = local.image_registry_policies ? 1 : 0

  role       = aws_iam_role.this["apply"].name
  policy_arn = aws_iam_policy.image_registry[0].arn
}

resource "aws_iam_role_policy_attachment" "image_registry_read" {
  count = local.image_registry_policies ? 1 : 0

  role       = aws_iam_role.this["apply"].name
  policy_arn = aws_iam_policy.image_registry_read[0].arn
}

# plan の role は workload の読み取りを apply の role と同じ policy で受ける（deployment-identity/ADR-0201 決定17）。
resource "aws_iam_role_policy_attachment" "plan_workload_read" {
  role       = aws_iam_role.this["plan"].name
  policy_arn = aws_iam_policy.workload_read.arn
}

resource "aws_iam_role_policy_attachment" "plan_workload_read_2" {
  role       = aws_iam_role.this["plan"].name
  policy_arn = aws_iam_policy.workload_read_2.arn
}

resource "aws_iam_role_policy_attachment" "plan_security_tooling_read" {
  count = local.security ? 1 : 0

  role       = aws_iam_role.this["plan"].name
  policy_arn = aws_iam_policy.security_tooling_read[0].arn
}

resource "aws_iam_role_policy_attachment" "plan_audit_evidence_read" {
  count = local.object_lock_configurable ? 1 : 0

  role       = aws_iam_role.this["plan"].name
  policy_arn = aws_iam_policy.audit_evidence_read[0].arn
}

resource "aws_iam_role_policy_attachment" "plan_audit_evidence_read_2" {
  count = local.guardduty_alarm_policies ? 1 : 0

  role       = aws_iam_role.this["plan"].name
  policy_arn = aws_iam_policy.audit_evidence_read_2[0].arn
}

resource "aws_iam_role_policy_attachment" "plan_image_registry_read" {
  count = local.image_registry_policies ? 1 : 0

  role       = aws_iam_role.this["plan"].name
  policy_arn = aws_iam_policy.image_registry_read[0].arn
}

resource "aws_iam_role_policy_attachment" "plan_governance_read" {
  count = local.management ? 1 : 0

  role       = aws_iam_role.this["plan"].name
  policy_arn = aws_iam_policy.governance_read[0].arn
}

resource "aws_iam_role_policy_attachment" "plan_governance_read_3" {
  count = local.management ? 1 : 0

  role       = aws_iam_role.this["plan"].name
  policy_arn = aws_iam_policy.governance_read_3[0].arn
}

resource "aws_iam_role_policy_attachment" "plan_governance_read_2" {
  count = local.identity_center ? 1 : 0

  role       = aws_iam_role.this["plan"].name
  policy_arn = aws_iam_policy.governance_read_2[0].arn
}

# Allow の頁を付ける前に、常駐リソースを守る inline Deny を有効にする。
resource "aws_iam_role_policy_attachment" "replica" {
  for_each = aws_iam_policy.replica

  role       = aws_iam_role.this[local.replica_policies[each.key].role].name
  policy_arn = aws_iam_policy.replica[each.key].arn

  depends_on = [aws_iam_role_policy.this, aws_iam_role_policy_attachment.manage_3]
}

# サービス基盤のリポジトリへの払い出しの読み取り（policies_service.tf）。dev・stg・prd・sandbox の plan と apply-identity の role に付ける。
resource "aws_iam_policy" "service_read" {
  count = local.service_provisioned ? 1 : 0

  name = local.service_read_policy_name
  policy = jsonencode({
    Version   = "2012-10-17"
    Statement = local.service_read_statements
  })

  depends_on = [aws_iam_role_policy.apply_identity]
}

resource "aws_iam_role_policy_attachment" "service_read" {
  count = local.service_provisioned ? 1 : 0

  role       = aws_iam_role.apply_identity.name
  policy_arn = aws_iam_policy.service_read[0].arn
}

resource "aws_iam_policy" "service_manage" {
  count = local.service_provisioned ? 1 : 0

  name = local.service_manage_policy_name
  policy = jsonencode({
    Version   = "2012-10-17"
    Statement = local.service_manage_statements
  })

  depends_on = [aws_iam_role_policy.apply_identity]
}

resource "aws_iam_role_policy_attachment" "service_manage" {
  count = local.service_provisioned ? 1 : 0

  role       = aws_iam_role.apply_identity.name
  policy_arn = aws_iam_policy.service_manage[0].arn
}

resource "aws_iam_role_policy_attachment" "plan_service_read" {
  count = local.service_provisioned ? 1 : 0

  role       = aws_iam_role.this["plan"].name
  policy_arn = aws_iam_policy.service_read[0].arn
}

resource "aws_iam_role_policy_attachments_exclusive" "this" {
  for_each = local.env_roles

  role_name   = local.all_roles[each.key].name
  policy_arns = lookup(local.managed_policy_arns, each.key, [])

  depends_on = [
    aws_iam_role_policy_attachment.manage,
    aws_iam_role_policy_attachment.governance,
    aws_iam_role_policy_attachment.governance_2,
    aws_iam_role_policy_attachment.governance_5,
    aws_iam_role_policy_attachment.governance_6,
    aws_iam_role_policy_attachment.governance_read,
    aws_iam_role_policy_attachment.governance_read_3,
    aws_iam_role_policy_attachment.governance_3,
    aws_iam_role_policy_attachment.governance_4,
    aws_iam_role_policy_attachment.members,
    aws_iam_role_policy_attachment.workload,
    aws_iam_role_policy_attachment.workload_read,
    aws_iam_role_policy_attachment.workload_2,
    aws_iam_role_policy_attachment.workload_read_2,
    aws_iam_role_policy_attachment.workload_3,
    aws_iam_role_policy_attachment.security_tooling,
    aws_iam_role_policy_attachment.security_tooling_read,
    aws_iam_role_policy_attachment.audit_evidence,
    aws_iam_role_policy_attachment.audit_evidence_read,
    aws_iam_role_policy_attachment.audit_evidence_2,
    aws_iam_role_policy_attachment.audit_evidence_read_2,
    aws_iam_role_policy_attachment.image_registry,
    aws_iam_role_policy_attachment.image_registry_read,
    aws_iam_role_policy_attachment.image_registry_roles,
    aws_iam_role_policy_attachment.manage_2,
    aws_iam_role_policy_attachment.manage_3,
    aws_iam_role_policy_attachment.boundary_read,
    aws_iam_role_policy_attachment.plan_boundary_read,
    aws_iam_role_policy_attachment.plan_workload_read,
    aws_iam_role_policy_attachment.plan_workload_read_2,
    aws_iam_role_policy_attachment.plan_security_tooling_read,
    aws_iam_role_policy_attachment.plan_audit_evidence_read,
    aws_iam_role_policy_attachment.plan_audit_evidence_read_2,
    aws_iam_role_policy_attachment.plan_image_registry_read,
    aws_iam_role_policy_attachment.plan_governance_read,
    aws_iam_role_policy_attachment.plan_governance_read_3,
    aws_iam_role_policy_attachment.plan_governance_read_2,
    aws_iam_role_policy_attachment.service_read,
    aws_iam_role_policy_attachment.plan_service_read,
    aws_iam_role_policy_attachment.service_manage,
    aws_iam_role_policy_attachment.replica,
  ]
}

module "default_regions" {
  source = "../../../../modules/default-regions"

  home_region = data.aws_region.current.region
}
