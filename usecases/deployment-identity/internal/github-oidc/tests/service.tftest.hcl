# サービス基盤のリポジトリへの払い出しの権限（deployment-identity/ADR-0003、state-backend/ADR-0002、deployment-identity/ADR-0201 決定3）。
mock_provider "aws" {
  mock_resource "aws_iam_policy" {
    defaults = { arn = "arn:aws:iam::111111111111:policy/mock" }
  }
  mock_data "aws_caller_identity" {
    defaults = { account_id = "111111111111" }
  }
  mock_data "aws_region" {
    defaults = { region = "ap-northeast-1" }
  }
  mock_data "aws_partition" {
    defaults = { partition = "aws" }
  }
}

variables {
  replica_prefixes             = { state-backend = "itsb", audit-evidence = "itae", account-baseline = "itab", private-aws-access = "itpa", image-registry = "itir", ops-notification = "iton", security-tooling = "itst" }
  name_prefix                  = "tabp-dev"
  env                          = "dev"
  github                       = { owner = "octo-org", owner_id = "123456", repository = "octo-repo", repository_id = "456789" }
  state_bucket_arn             = "arn:aws:s3:::tabp-dev-tfstate-111111111111-ap-northeast-1-an"
  state_key_arn                = "arn:aws:kms:ap-northeast-1:111111111111:key/1234abcd-12ab-34cd-56ef-1234567890ab"
  output_key_arn               = "arn:aws:kms:ap-northeast-1:111111111111:key/5678abcd-12ab-34cd-56ef-1234567890ab"
  plan_output_bucket_arn       = "arn:aws:s3:::tabp-dev-tfplan-111111111111-ap-northeast-1-an"
  apply_output_bucket_arn      = "arn:aws:s3:::tabp-dev-tfapply-111111111111-ap-northeast-1-an"
  bootstrap_read_role          = null
  bootstrap_member_account_ids = {}
  break_glass_arns             = ["arn:aws:iam::111111111111:role/break-glass/tabp-break-glass"]
  management_account_id        = "222222222222"
  log_archive_account_id       = "333333333333"

  # dev の期待する文。env と region と partition を変える run は、同じ形を自分の値で組み直す。
  service_key_conditions = {
    StringEquals = { "kms:KeySpec" = "SYMMETRIC_DEFAULT", "kms:KeyUsage" = "ENCRYPT_DECRYPT", "kms:KeyOrigin" = "AWS_KMS" }
    Bool         = { "kms:MultiRegion" = "false" }
  }
}

run "service_in_dev" {
  command = apply

  # 読み取りは plan と apply-identity が共有する policy に置く。Bucket・鍵・role・parameter の ARN を名前から組む。
  assert {
    condition = jsondecode(aws_iam_policy.service_read[0].policy).Statement == [
      { Sid = "ReadServiceBuckets", Effect = "Allow", Action = concat(["s3:ListBucket"], [
        "s3:GetAccelerateConfiguration", "s3:GetBucketAcl", "s3:GetBucketCORS", "s3:GetBucketLogging", "s3:GetBucketObjectLockConfiguration",
        "s3:GetBucketOwnershipControls", "s3:GetBucketPolicy", "s3:GetBucketPublicAccessBlock", "s3:GetBucketRequestPayment", "s3:GetBucketTagging",
        "s3:GetBucketVersioning", "s3:GetBucketWebsite", "s3:GetEncryptionConfiguration", "s3:GetLifecycleConfiguration", "s3:GetReplicationConfiguration",
        "s3:ListTagsForResource",
      ]), Resource = [for n in ["tfstate", "tfplan", "tfapply"] : "arn:aws:s3:::tabp-svc-dev-${n}-111111111111-ap-northeast-1-an"] },
      { Sid = "ReadServiceRoles", Effect = "Allow", Action = ["iam:GetRole", "iam:GetRolePolicy", "iam:ListAttachedRolePolicies", "iam:ListRolePolicies", "iam:ListRoleTags"], Resource = [for r in ["plan", "apply", "unlock"] : "arn:aws:iam::111111111111:role/tabp-dev-ci-service-${r}"] },
      { Sid = "ReadServiceContract", Effect = "Allow", Action = ["ssm:GetParameter", "ssm:ListTagsForResource"], Resource = "arn:aws:ssm:ap-northeast-1:111111111111:parameter/tabp/deployment-identity/service-contract" },
      { Sid = "DescribeServiceContract", Effect = "Allow", Action = "ssm:DescribeParameters", Resource = "*", Condition = { StringEquals = { "aws:RequestedRegion" = "ap-northeast-1" } } },
    ]
    error_message = "dev の払い出しの読み取りの policy が、固定した4つの文と一致しません。"
  }

  # 書き込みは apply-identity の manage の policy の末尾に置く。削除と boundary の解除は無い。
  assert {
    condition = [for s in jsondecode(aws_iam_policy.manage.policy).Statement : s if startswith(s.Sid, "CreateService") || strcontains(s.Sid, "Service") && !strcontains(s.Sid, "ServiceLinkedRole")] == [
      { Sid = "CreateServiceBuckets", Effect = "Allow", Action = "s3:CreateBucket", Resource = [for n in ["tfstate", "tfplan", "tfapply"] : "arn:aws:s3:::tabp-svc-dev-${n}-111111111111-ap-northeast-1-an"] },
      {
        Sid    = "ConfigureServiceBuckets"
        Effect = "Allow"
        Action = [
          "s3:DeleteBucketPolicy", "s3:PutBucketOwnershipControls", "s3:PutBucketPolicy", "s3:PutBucketPublicAccessBlock", "s3:PutBucketVersioning",
          "s3:PutEncryptionConfiguration", "s3:PutLifecycleConfiguration",
        ]
        Resource = [for n in ["tfstate", "tfplan", "tfapply"] : "arn:aws:s3:::tabp-svc-dev-${n}-111111111111-ap-northeast-1-an"]
      },
      {
        Sid      = "CreateServiceKeys"
        Effect   = "Allow"
        Action   = "kms:CreateKey"
        Resource = "*"
        Condition = {
          StringEquals         = { "aws:RequestedRegion" = "ap-northeast-1", "kms:KeySpec" = "SYMMETRIC_DEFAULT", "kms:KeyUsage" = "ENCRYPT_DECRYPT" }
          StringEqualsIfExists = { "kms:KeyOrigin" = "AWS_KMS" }
          BoolIfExists         = { "kms:MultiRegion" = "false" }
        }
      },
      { Sid = "CreateServiceKeyAliases", Effect = "Allow", Action = "kms:CreateAlias", Resource = [for n in ["tfstate", "tfoutput"] : "arn:aws:kms:ap-northeast-1:111111111111:alias/tabp-svc-dev-${n}"] },
      {
        Sid       = "CreateServiceRoles"
        Effect    = "Allow"
        Action    = ["iam:CreateRole", "iam:PutRolePermissionsBoundary"]
        Resource  = [for r in ["plan", "apply", "unlock"] : "arn:aws:iam::111111111111:role/tabp-dev-ci-service-${r}"]
        Condition = { StringEquals = { "iam:PermissionsBoundary" = "arn:aws:iam::111111111111:policy/tabp-dev-ci-service-boundary" } }
      },
      {
        Sid      = "ManageServiceRoles"
        Effect   = "Allow"
        Action   = ["iam:DeleteRole", "iam:DeleteRolePolicy", "iam:ListInstanceProfilesForRole", "iam:PutRolePolicy", "iam:UpdateAssumeRolePolicy", "iam:UpdateRole", "iam:UpdateRoleDescription"]
        Resource = [for r in ["plan", "apply", "unlock"] : "arn:aws:iam::111111111111:role/tabp-dev-ci-service-${r}"]
      },
      { Sid = "WriteServiceContract", Effect = "Allow", Action = "ssm:PutParameter", Resource = "arn:aws:ssm:ap-northeast-1:111111111111:parameter/tabp/deployment-identity/service-contract" },
    ]
    error_message = "dev の apply-identity の manage の policy の払い出しの文が、固定した7つの文と一致しません。"
  }

  # 迂回の負例: 各 role の inline policy と、実際に付く managed policy のすべての Allow のうち、払い出しの文の外のものが、
  # 払い出しの Bucket・object・role・parameter・alias の具体的な ARN に、Resource の wildcard として当たらない。Resource が
  # "*" の文は resource-level 権限を持たない Action の文で（repository-wide/ADR-0301 決定9）、別の検査が見る。Action が IAM の
  # Get・List だけの文（workload の role の読み取り。`role/<project>-<env>-*` は本リポジトリの CI の role にも当たる）は除く。
  # 払い出しの role の変更は、決定5 の CI の名前の Deny が拒む。
  assert {
    condition = length(flatten([
      for r, a in aws_iam_role_policy_attachments_exclusive.this : [
        for d in concat(
          [r == "apply_identity" ? aws_iam_role_policy.apply_identity.policy : aws_iam_role_policy.this[r].policy],
          [for p in flatten([
            [aws_iam_policy.manage], [aws_iam_policy.workload], [aws_iam_policy.workload_read], [aws_iam_policy.workload_2], [aws_iam_policy.workload_read_2],
            [aws_iam_policy.workload_3], aws_iam_policy.image_registry, aws_iam_policy.image_registry_read, aws_iam_policy.service_read,
          ]) : p.policy if contains([for arn in a.policy_arns : regex("[^/]+$", arn)], p.name)],
          ) : [
          for st in jsondecode(d).Statement : st.Sid
          if st.Effect == "Allow" && !contains(["CreateServiceBuckets", "ConfigureServiceBuckets", "CreateServiceKeys", "CreateServiceKeyAliases", "CreateServiceRoles", "ManageServiceRoles", "WriteServiceContract", "ReadServiceBuckets", "ReadServiceRoles", "ReadServiceContract", "DescribeServiceContract"], try(st.Sid, "")) && !alltrue([for x in flatten([st.Action]) : can(regex("^iam:(Get|List)", x))]) && anytrue([
            for pat in [for x in flatten([try(st.Resource, [])]) : x if x != "*"] : anytrue([
              for target in concat(
                [for n in ["tfstate", "tfplan", "tfapply"] : "arn:aws:s3:::tabp-svc-dev-${n}-111111111111-ap-northeast-1-an"],
                [for n in ["tfstate", "tfplan", "tfapply"] : "arn:aws:s3:::tabp-svc-dev-${n}-111111111111-ap-northeast-1-an/x/terraform.tfstate"],
                [for x in ["plan", "apply", "unlock"] : "arn:aws:iam::111111111111:role/tabp-dev-ci-service-${x}"],
                ["arn:aws:ssm:ap-northeast-1:111111111111:parameter/tabp/deployment-identity/service-contract"],
                [for n in ["tfstate", "tfoutput"] : "arn:aws:kms:ap-northeast-1:111111111111:alias/tabp-svc-dev-${n}"],
              ) : can(regex(format("^%s$", replace(replace(replace(pat, ".", "\\."), "*", ".*"), "?", ".")), target))
            ])
          ])
        ]
      ]
    ])) == 0 && length(aws_iam_role_policy_attachments_exclusive.this) >= 3
    error_message = "dev で、払い出しの文の外の Allow の Resource が、払い出しの Bucket・object・role・parameter・alias のどれかに当たります。"
  }

  # 本リポジトリの apply の role（workload）は、払い出しの構成物を名指す Allow を持たない（repository-wide/ADR-0604 決定16）。
  # role と boundary の名前は決定5 の Deny の pattern（`<project>-<env>-ci-*`）に入る。
  assert {
    condition     = alltrue([for d in concat([aws_iam_role_policy.this["apply"].policy], [for p in [aws_iam_policy.workload, aws_iam_policy.workload_2, aws_iam_policy.workload_3, aws_iam_policy.workload_read, aws_iam_policy.workload_read_2] : p.policy]) : alltrue([for st in jsondecode(d).Statement : st.Effect != "Allow" || !strcontains(jsonencode(st), "tabp-svc-") && !strcontains(jsonencode(st), "service-contract")])]) && contains(flatten([for s in jsondecode(aws_iam_role_policy.this["apply"].policy).Statement : flatten([s.Resource]) if s.Sid == "DenyIdentityChange"]), "arn:aws:iam::111111111111:role/tabp-dev-ci-*")
    error_message = "dev の apply の role が払い出しの構成物を名指すか、決定5 の Deny が CI の role の pattern を持ちません。"
  }

  # 払い出す鍵の鍵の側の管理と読み取りは、その鍵の Key Policy が role を名指して許す。plan と apply-identity の role に実際に付く
  # policy の Allow のうち、`key/*` の形で既存の鍵（本リポジトリの state・出力・workload の鍵）に届くのは、この変更の前から在る
  # plan の role の workload の鍵の読み取り（ReadWorkloadKeys）だけである。Resource が "*" の文（CreateKey など resource-level
  # 権限を持たない Action）は除く。本リポジトリの state の鍵と出力の鍵を名指す既存の文は完全な ARN なので、別の鍵には当たらない。
  assert {
    condition = flatten([
      for r in ["plan", "apply_identity"] : [
        for d in concat(
          [r == "apply_identity" ? aws_iam_role_policy.apply_identity.policy : aws_iam_role_policy.this[r].policy],
          [for p in flatten([[aws_iam_policy.manage], [aws_iam_policy.workload_read], [aws_iam_policy.workload_read_2], aws_iam_policy.image_registry_read, aws_iam_policy.service_read]) : p.policy if contains([for arn in aws_iam_role_policy_attachments_exclusive.this[r].policy_arns : regex("[^/]+$", arn)], p.name)],
          ) : [
          for st in jsondecode(d).Statement : st.Sid
          if st.Effect == "Allow" && anytrue([for x in flatten([st.Action]) : startswith(lower(x), "kms:")]) && anytrue([
            for pat in [for x in flatten([try(st.Resource, [])]) : x if x != "*"] :
            can(regex(format("^%s$", replace(replace(replace(pat, ".", "\\."), "*", ".*"), "?", ".")), "arn:aws:kms:ap-northeast-1:111111111111:key/0000abcd-12ab-34cd-56ef-1234567890ab"))
          ])
        ]
      ]
    ]) == ["ReadWorkloadKeys"]
    error_message = "dev の plan か apply-identity の role に、`key/*` の形で既存の鍵に届く Allow が、plan の workload の鍵の読み取りのほかにあります（払い出す鍵の管理は Key Policy が許す）。"
  }

  # 本リポジトリの apply の role に、払い出しの鍵のための Deny は置かない（作成の時点の Key Policy が守る）。
  assert {
    condition     = !strcontains(aws_iam_role_policy.this["apply"].policy, "tabp-svc-") && alltrue([for p in values(aws_iam_policy.boundary) : !strcontains(p.policy, "tabp-svc-")])
    error_message = "dev の apply の role か usecase の boundary が、払い出しの構成物を名指しています。"
  }

  assert {
    condition = [
      [aws_iam_role_policy_attachment.service_read[0].role, aws_iam_role_policy_attachment.service_read[0].policy_arn],
      [aws_iam_role_policy_attachment.plan_service_read[0].role, aws_iam_role_policy_attachment.plan_service_read[0].policy_arn],
      contains(tolist(aws_iam_role_policy_attachments_exclusive.this["apply_identity"].policy_arns), "arn:aws:iam::111111111111:policy/tabp-dev-ci-service-read"),
      contains(tolist(aws_iam_role_policy_attachments_exclusive.this["plan"].policy_arns), "arn:aws:iam::111111111111:policy/tabp-dev-ci-service-read"),
      contains(tolist(aws_iam_role_policy_attachments_exclusive.this["apply"].policy_arns), "arn:aws:iam::111111111111:policy/tabp-dev-ci-service-read"),
    ] == [[aws_iam_role.apply_identity.name, aws_iam_policy.service_read[0].arn], [aws_iam_role.this["plan"].name, aws_iam_policy.service_read[0].arn], true, true, false]
    error_message = "払い出しの読み取りの policy が、plan と apply-identity の role だけに付いていません。"
  }
}

run "service_follows_region_and_partition" {
  command = plan

  variables {
    name_prefix             = "acme-stg"
    env                     = "stg"
    state_bucket_arn        = "arn:aws-us-gov:s3:::acme-stg-tfstate-111111111111-us-gov-west-1-an"
    state_key_arn           = "arn:aws-us-gov:kms:us-gov-west-1:111111111111:key/1234abcd-12ab-34cd-56ef-1234567890ab"
    output_key_arn          = "arn:aws-us-gov:kms:us-gov-west-1:111111111111:key/5678abcd-12ab-34cd-56ef-1234567890ab"
    plan_output_bucket_arn  = "arn:aws-us-gov:s3:::acme-stg-tfplan-111111111111-us-gov-west-1-an"
    apply_output_bucket_arn = "arn:aws-us-gov:s3:::acme-stg-tfapply-111111111111-us-gov-west-1-an"
    break_glass_arns        = ["arn:aws-us-gov:iam::111111111111:role/break-glass/acme-break-glass"]
  }

  override_data {
    target = data.aws_region.current
    values = { region = "us-gov-west-1" }
  }
  override_data {
    target = data.aws_partition.current
    values = { partition = "aws-us-gov" }
  }

  assert {
    condition = [
      one([for s in jsondecode(aws_iam_policy.service_read[0].policy).Statement : s.Resource if s.Sid == "ReadServiceBuckets"]),
      one([for s in jsondecode(aws_iam_policy.service_read[0].policy).Statement : s.Resource if s.Sid == "ReadServiceContract"]),
      one([for s in jsondecode(aws_iam_policy.manage.policy).Statement : s.Resource if s.Sid == "CreateServiceKeyAliases"]),
      one([for s in jsondecode(aws_iam_policy.manage.policy).Statement : s.Condition if s.Sid == "CreateServiceRoles"]),
      one([for s in jsondecode(aws_iam_policy.manage.policy).Statement : s.Condition.StringEquals["aws:RequestedRegion"] if s.Sid == "CreateServiceKeys"]),
      one([for s in jsondecode(aws_iam_policy.service_read[0].policy).Statement : s.Condition if s.Sid == "DescribeServiceContract"]),
      ] == [
      [for n in ["tfstate", "tfplan", "tfapply"] : "arn:aws-us-gov:s3:::acme-svc-stg-${n}-111111111111-us-gov-west-1-an"],
      "arn:aws-us-gov:ssm:us-gov-west-1:111111111111:parameter/acme/deployment-identity/service-contract",
      [for n in ["tfstate", "tfoutput"] : "arn:aws-us-gov:kms:us-gov-west-1:111111111111:alias/acme-svc-stg-${n}"],
      { StringEquals = { "iam:PermissionsBoundary" = "arn:aws-us-gov:iam::111111111111:policy/acme-stg-ci-service-boundary" } },
      "us-gov-west-1",
      { StringEquals = { "aws:RequestedRegion" = "us-gov-west-1" } },
    ]
    error_message = "払い出しの ARN が、project・env・region・partition に追随していません。"
  }

  # 払い出しの読み取りの4文と書き込みの7文を、この env・region・partition の値で完全一致で見る。
  assert {
    condition = jsondecode(aws_iam_policy.service_read[0].policy).Statement == [
      { Sid = "ReadServiceBuckets", Effect = "Allow", Action = concat(["s3:ListBucket"], [
        "s3:GetAccelerateConfiguration", "s3:GetBucketAcl", "s3:GetBucketCORS", "s3:GetBucketLogging", "s3:GetBucketObjectLockConfiguration",
        "s3:GetBucketOwnershipControls", "s3:GetBucketPolicy", "s3:GetBucketPublicAccessBlock", "s3:GetBucketRequestPayment", "s3:GetBucketTagging",
        "s3:GetBucketVersioning", "s3:GetBucketWebsite", "s3:GetEncryptionConfiguration", "s3:GetLifecycleConfiguration", "s3:GetReplicationConfiguration",
        "s3:ListTagsForResource",
      ]), Resource = [for n in ["tfstate", "tfplan", "tfapply"] : "arn:aws-us-gov:s3:::acme-svc-stg-${n}-111111111111-us-gov-west-1-an"] },
      { Sid = "ReadServiceRoles", Effect = "Allow", Action = ["iam:GetRole", "iam:GetRolePolicy", "iam:ListAttachedRolePolicies", "iam:ListRolePolicies", "iam:ListRoleTags"], Resource = [for r in ["plan", "apply", "unlock"] : "arn:aws-us-gov:iam::111111111111:role/acme-stg-ci-service-${r}"] },
      { Sid = "ReadServiceContract", Effect = "Allow", Action = ["ssm:GetParameter", "ssm:ListTagsForResource"], Resource = "arn:aws-us-gov:ssm:us-gov-west-1:111111111111:parameter/acme/deployment-identity/service-contract" },
      { Sid = "DescribeServiceContract", Effect = "Allow", Action = "ssm:DescribeParameters", Resource = "*", Condition = { StringEquals = { "aws:RequestedRegion" = "us-gov-west-1" } } },
      ] && [for st in jsondecode(aws_iam_policy.manage.policy).Statement : st if contains(["CreateServiceBuckets", "ConfigureServiceBuckets", "CreateServiceKeys", "CreateServiceKeyAliases", "CreateServiceRoles", "ManageServiceRoles", "WriteServiceContract"], st.Sid)] == [
      { Sid = "CreateServiceBuckets", Effect = "Allow", Action = "s3:CreateBucket", Resource = [for n in ["tfstate", "tfplan", "tfapply"] : "arn:aws-us-gov:s3:::acme-svc-stg-${n}-111111111111-us-gov-west-1-an"] },
      {
        Sid      = "ConfigureServiceBuckets"
        Effect   = "Allow"
        Action   = ["s3:DeleteBucketPolicy", "s3:PutBucketOwnershipControls", "s3:PutBucketPolicy", "s3:PutBucketPublicAccessBlock", "s3:PutBucketVersioning", "s3:PutEncryptionConfiguration", "s3:PutLifecycleConfiguration"]
        Resource = [for n in ["tfstate", "tfplan", "tfapply"] : "arn:aws-us-gov:s3:::acme-svc-stg-${n}-111111111111-us-gov-west-1-an"]
      },
      {
        Sid      = "CreateServiceKeys"
        Effect   = "Allow"
        Action   = "kms:CreateKey"
        Resource = "*"
        Condition = {
          StringEquals         = { "aws:RequestedRegion" = "us-gov-west-1", "kms:KeySpec" = "SYMMETRIC_DEFAULT", "kms:KeyUsage" = "ENCRYPT_DECRYPT" }
          StringEqualsIfExists = { "kms:KeyOrigin" = "AWS_KMS" }
          BoolIfExists         = { "kms:MultiRegion" = "false" }
        }
      },
      { Sid = "CreateServiceKeyAliases", Effect = "Allow", Action = "kms:CreateAlias", Resource = [for n in ["tfstate", "tfoutput"] : "arn:aws-us-gov:kms:us-gov-west-1:111111111111:alias/acme-svc-stg-${n}"] },
      {
        Sid       = "CreateServiceRoles"
        Effect    = "Allow"
        Action    = ["iam:CreateRole", "iam:PutRolePermissionsBoundary"]
        Resource  = [for r in ["plan", "apply", "unlock"] : "arn:aws-us-gov:iam::111111111111:role/acme-stg-ci-service-${r}"]
        Condition = { StringEquals = { "iam:PermissionsBoundary" = "arn:aws-us-gov:iam::111111111111:policy/acme-stg-ci-service-boundary" } }
      },
      {
        Sid      = "ManageServiceRoles"
        Effect   = "Allow"
        Action   = ["iam:DeleteRole", "iam:DeleteRolePolicy", "iam:ListInstanceProfilesForRole", "iam:PutRolePolicy", "iam:UpdateAssumeRolePolicy", "iam:UpdateRole", "iam:UpdateRoleDescription"]
        Resource = [for r in ["plan", "apply", "unlock"] : "arn:aws-us-gov:iam::111111111111:role/acme-stg-ci-service-${r}"]
      },
      { Sid = "WriteServiceContract", Effect = "Allow", Action = "ssm:PutParameter", Resource = "arn:aws-us-gov:ssm:us-gov-west-1:111111111111:parameter/acme/deployment-identity/service-contract" },
    ]
    error_message = "stg の払い出しの読み取りの4文か、manage の policy の払い出しの7文が、固定した文と一致しません。"
  }
}

run "service_in_prd" {
  command = plan

  variables {
    name_prefix             = "tabp-prd"
    env                     = "prd"
    state_bucket_arn        = "arn:aws:s3:::tabp-prd-tfstate-111111111111-ap-northeast-1-an"
    plan_output_bucket_arn  = "arn:aws:s3:::tabp-prd-tfplan-111111111111-ap-northeast-1-an"
    apply_output_bucket_arn = "arn:aws:s3:::tabp-prd-tfapply-111111111111-ap-northeast-1-an"
  }

  # 払い出しの読み取りの4文と書き込みの7文を、この env・region・partition の値で完全一致で見る。
  assert {
    condition = jsondecode(aws_iam_policy.service_read[0].policy).Statement == [
      { Sid = "ReadServiceBuckets", Effect = "Allow", Action = concat(["s3:ListBucket"], [
        "s3:GetAccelerateConfiguration", "s3:GetBucketAcl", "s3:GetBucketCORS", "s3:GetBucketLogging", "s3:GetBucketObjectLockConfiguration",
        "s3:GetBucketOwnershipControls", "s3:GetBucketPolicy", "s3:GetBucketPublicAccessBlock", "s3:GetBucketRequestPayment", "s3:GetBucketTagging",
        "s3:GetBucketVersioning", "s3:GetBucketWebsite", "s3:GetEncryptionConfiguration", "s3:GetLifecycleConfiguration", "s3:GetReplicationConfiguration",
        "s3:ListTagsForResource",
      ]), Resource = [for n in ["tfstate", "tfplan", "tfapply"] : "arn:aws:s3:::tabp-svc-prd-${n}-111111111111-ap-northeast-1-an"] },
      { Sid = "ReadServiceRoles", Effect = "Allow", Action = ["iam:GetRole", "iam:GetRolePolicy", "iam:ListAttachedRolePolicies", "iam:ListRolePolicies", "iam:ListRoleTags"], Resource = [for r in ["plan", "apply", "unlock"] : "arn:aws:iam::111111111111:role/tabp-prd-ci-service-${r}"] },
      { Sid = "ReadServiceContract", Effect = "Allow", Action = ["ssm:GetParameter", "ssm:ListTagsForResource"], Resource = "arn:aws:ssm:ap-northeast-1:111111111111:parameter/tabp/deployment-identity/service-contract" },
      { Sid = "DescribeServiceContract", Effect = "Allow", Action = "ssm:DescribeParameters", Resource = "*", Condition = { StringEquals = { "aws:RequestedRegion" = "ap-northeast-1" } } },
      ] && [for st in jsondecode(aws_iam_policy.manage.policy).Statement : st if contains(["CreateServiceBuckets", "ConfigureServiceBuckets", "CreateServiceKeys", "CreateServiceKeyAliases", "CreateServiceRoles", "ManageServiceRoles", "WriteServiceContract"], st.Sid)] == [
      { Sid = "CreateServiceBuckets", Effect = "Allow", Action = "s3:CreateBucket", Resource = [for n in ["tfstate", "tfplan", "tfapply"] : "arn:aws:s3:::tabp-svc-prd-${n}-111111111111-ap-northeast-1-an"] },
      {
        Sid      = "ConfigureServiceBuckets"
        Effect   = "Allow"
        Action   = ["s3:DeleteBucketPolicy", "s3:PutBucketOwnershipControls", "s3:PutBucketPolicy", "s3:PutBucketPublicAccessBlock", "s3:PutBucketVersioning", "s3:PutEncryptionConfiguration", "s3:PutLifecycleConfiguration"]
        Resource = [for n in ["tfstate", "tfplan", "tfapply"] : "arn:aws:s3:::tabp-svc-prd-${n}-111111111111-ap-northeast-1-an"]
      },
      {
        Sid      = "CreateServiceKeys"
        Effect   = "Allow"
        Action   = "kms:CreateKey"
        Resource = "*"
        Condition = {
          StringEquals         = { "aws:RequestedRegion" = "ap-northeast-1", "kms:KeySpec" = "SYMMETRIC_DEFAULT", "kms:KeyUsage" = "ENCRYPT_DECRYPT" }
          StringEqualsIfExists = { "kms:KeyOrigin" = "AWS_KMS" }
          BoolIfExists         = { "kms:MultiRegion" = "false" }
        }
      },
      { Sid = "CreateServiceKeyAliases", Effect = "Allow", Action = "kms:CreateAlias", Resource = [for n in ["tfstate", "tfoutput"] : "arn:aws:kms:ap-northeast-1:111111111111:alias/tabp-svc-prd-${n}"] },
      {
        Sid       = "CreateServiceRoles"
        Effect    = "Allow"
        Action    = ["iam:CreateRole", "iam:PutRolePermissionsBoundary"]
        Resource  = [for r in ["plan", "apply", "unlock"] : "arn:aws:iam::111111111111:role/tabp-prd-ci-service-${r}"]
        Condition = { StringEquals = { "iam:PermissionsBoundary" = "arn:aws:iam::111111111111:policy/tabp-prd-ci-service-boundary" } }
      },
      {
        Sid      = "ManageServiceRoles"
        Effect   = "Allow"
        Action   = ["iam:DeleteRole", "iam:DeleteRolePolicy", "iam:ListInstanceProfilesForRole", "iam:PutRolePolicy", "iam:UpdateAssumeRolePolicy", "iam:UpdateRole", "iam:UpdateRoleDescription"]
        Resource = [for r in ["plan", "apply", "unlock"] : "arn:aws:iam::111111111111:role/tabp-prd-ci-service-${r}"]
      },
      { Sid = "WriteServiceContract", Effect = "Allow", Action = "ssm:PutParameter", Resource = "arn:aws:ssm:ap-northeast-1:111111111111:parameter/tabp/deployment-identity/service-contract" },
    ]
    error_message = "prd の払い出しの読み取りの4文か、manage の policy の払い出しの7文が、固定した文と一致しません。"
  }
}

run "service_in_sandbox" {
  command = plan

  variables {
    name_prefix             = "tabp-sandbox"
    env                     = "sandbox"
    state_bucket_arn        = "arn:aws:s3:::tabp-sandbox-tfstate-111111111111-ap-northeast-1-an"
    plan_output_bucket_arn  = "arn:aws:s3:::tabp-sandbox-tfplan-111111111111-ap-northeast-1-an"
    apply_output_bucket_arn = "arn:aws:s3:::tabp-sandbox-tfapply-111111111111-ap-northeast-1-an"
  }

  # 払い出しの読み取りの4文と書き込みの7文を、この env・region・partition の値で完全一致で見る。
  assert {
    condition = jsondecode(aws_iam_policy.service_read[0].policy).Statement == [
      { Sid = "ReadServiceBuckets", Effect = "Allow", Action = concat(["s3:ListBucket"], [
        "s3:GetAccelerateConfiguration", "s3:GetBucketAcl", "s3:GetBucketCORS", "s3:GetBucketLogging", "s3:GetBucketObjectLockConfiguration",
        "s3:GetBucketOwnershipControls", "s3:GetBucketPolicy", "s3:GetBucketPublicAccessBlock", "s3:GetBucketRequestPayment", "s3:GetBucketTagging",
        "s3:GetBucketVersioning", "s3:GetBucketWebsite", "s3:GetEncryptionConfiguration", "s3:GetLifecycleConfiguration", "s3:GetReplicationConfiguration",
        "s3:ListTagsForResource",
      ]), Resource = [for n in ["tfstate", "tfplan", "tfapply"] : "arn:aws:s3:::tabp-svc-sandbox-${n}-111111111111-ap-northeast-1-an"] },
      { Sid = "ReadServiceRoles", Effect = "Allow", Action = ["iam:GetRole", "iam:GetRolePolicy", "iam:ListAttachedRolePolicies", "iam:ListRolePolicies", "iam:ListRoleTags"], Resource = [for r in ["plan", "apply", "unlock"] : "arn:aws:iam::111111111111:role/tabp-sandbox-ci-service-${r}"] },
      { Sid = "ReadServiceContract", Effect = "Allow", Action = ["ssm:GetParameter", "ssm:ListTagsForResource"], Resource = "arn:aws:ssm:ap-northeast-1:111111111111:parameter/tabp/deployment-identity/service-contract" },
      { Sid = "DescribeServiceContract", Effect = "Allow", Action = "ssm:DescribeParameters", Resource = "*", Condition = { StringEquals = { "aws:RequestedRegion" = "ap-northeast-1" } } },
      ] && [for st in jsondecode(aws_iam_policy.manage.policy).Statement : st if contains(["CreateServiceBuckets", "ConfigureServiceBuckets", "CreateServiceKeys", "CreateServiceKeyAliases", "CreateServiceRoles", "ManageServiceRoles", "WriteServiceContract"], st.Sid)] == [
      { Sid = "CreateServiceBuckets", Effect = "Allow", Action = "s3:CreateBucket", Resource = [for n in ["tfstate", "tfplan", "tfapply"] : "arn:aws:s3:::tabp-svc-sandbox-${n}-111111111111-ap-northeast-1-an"] },
      {
        Sid      = "ConfigureServiceBuckets"
        Effect   = "Allow"
        Action   = ["s3:DeleteBucketPolicy", "s3:PutBucketOwnershipControls", "s3:PutBucketPolicy", "s3:PutBucketPublicAccessBlock", "s3:PutBucketVersioning", "s3:PutEncryptionConfiguration", "s3:PutLifecycleConfiguration"]
        Resource = [for n in ["tfstate", "tfplan", "tfapply"] : "arn:aws:s3:::tabp-svc-sandbox-${n}-111111111111-ap-northeast-1-an"]
      },
      {
        Sid      = "CreateServiceKeys"
        Effect   = "Allow"
        Action   = "kms:CreateKey"
        Resource = "*"
        Condition = {
          StringEquals         = { "aws:RequestedRegion" = "ap-northeast-1", "kms:KeySpec" = "SYMMETRIC_DEFAULT", "kms:KeyUsage" = "ENCRYPT_DECRYPT" }
          StringEqualsIfExists = { "kms:KeyOrigin" = "AWS_KMS" }
          BoolIfExists         = { "kms:MultiRegion" = "false" }
        }
      },
      { Sid = "CreateServiceKeyAliases", Effect = "Allow", Action = "kms:CreateAlias", Resource = [for n in ["tfstate", "tfoutput"] : "arn:aws:kms:ap-northeast-1:111111111111:alias/tabp-svc-sandbox-${n}"] },
      {
        Sid       = "CreateServiceRoles"
        Effect    = "Allow"
        Action    = ["iam:CreateRole", "iam:PutRolePermissionsBoundary"]
        Resource  = [for r in ["plan", "apply", "unlock"] : "arn:aws:iam::111111111111:role/tabp-sandbox-ci-service-${r}"]
        Condition = { StringEquals = { "iam:PermissionsBoundary" = "arn:aws:iam::111111111111:policy/tabp-sandbox-ci-service-boundary" } }
      },
      {
        Sid      = "ManageServiceRoles"
        Effect   = "Allow"
        Action   = ["iam:DeleteRole", "iam:DeleteRolePolicy", "iam:ListInstanceProfilesForRole", "iam:PutRolePolicy", "iam:UpdateAssumeRolePolicy", "iam:UpdateRole", "iam:UpdateRoleDescription"]
        Resource = [for r in ["plan", "apply", "unlock"] : "arn:aws:iam::111111111111:role/tabp-sandbox-ci-service-${r}"]
      },
      { Sid = "WriteServiceContract", Effect = "Allow", Action = "ssm:PutParameter", Resource = "arn:aws:ssm:ap-northeast-1:111111111111:parameter/tabp/deployment-identity/service-contract" },
    ]
    error_message = "sandbox の払い出しの読み取りの4文か、manage の policy の払い出しの7文が、固定した文と一致しません。"
  }
}

# 管理・security・log-archive の identity root は払い出しを持たない（deployment-identity/ADR-0003 決定1、state-backend/ADR-0002 決定1）。
run "no_service_in_security" {
  command = plan

  variables {
    name_prefix             = "tabp-security"
    env                     = "security"
    state_bucket_arn        = "arn:aws:s3:::tabp-security-tfstate-111111111111-ap-northeast-1-an"
    plan_output_bucket_arn  = "arn:aws:s3:::tabp-security-tfplan-111111111111-ap-northeast-1-an"
    apply_output_bucket_arn = "arn:aws:s3:::tabp-security-tfapply-111111111111-ap-northeast-1-an"
  }

  assert {
    condition     = length(aws_iam_policy.service_read) == 0 && length(aws_iam_role_policy_attachment.service_read) == 0 && length(aws_iam_role_policy_attachment.plan_service_read) == 0
    error_message = "security に、払い出しの読み取りの policy か、その付与があります。"
  }

  assert {
    condition = alltrue([
      for d in concat([aws_iam_policy.manage.policy, aws_iam_role_policy.apply_identity.policy], [for r in values(aws_iam_role_policy.this) : r.policy], aws_iam_policy.security_tooling[*].policy, aws_iam_policy.security_tooling_read[*].policy) :
      !strcontains(d, "tabp-svc-") && !strcontains(d, "-ci-service-") && !strcontains(d, "service-contract")
    ])
    error_message = "security の policy に、払い出しの構成物を名指す文があります。"
  }
}

run "no_service_in_log_archive" {
  command = plan

  variables {
    name_prefix             = "tabp-log-archive"
    env                     = "log-archive"
    state_bucket_arn        = "arn:aws:s3:::tabp-log-archive-tfstate-111111111111-ap-northeast-1-an"
    plan_output_bucket_arn  = "arn:aws:s3:::tabp-log-archive-tfplan-111111111111-ap-northeast-1-an"
    apply_output_bucket_arn = "arn:aws:s3:::tabp-log-archive-tfapply-111111111111-ap-northeast-1-an"
  }

  assert {
    condition = length(aws_iam_policy.service_read) == 0 && alltrue([
      for d in concat([aws_iam_policy.manage.policy, aws_iam_role_policy.apply_identity.policy], [for r in values(aws_iam_role_policy.this) : r.policy]) :
      !strcontains(d, "tabp-svc-") && !strcontains(d, "-ci-service-") && !strcontains(d, "service-contract")
    ])
    error_message = "log-archive に、払い出しの読み取りの policy か、払い出しの構成物を名指す文があります。"
  }
}

run "no_service_in_admin" {
  command = plan

  variables {
    name_prefix                  = "tabp-admin"
    env                          = "admin"
    state_bucket_arn             = "arn:aws:s3:::tabp-admin-tfstate-111111111111-ap-northeast-1-an"
    plan_output_bucket_arn       = "arn:aws:s3:::tabp-admin-tfplan-111111111111-ap-northeast-1-an"
    apply_output_bucket_arn      = "arn:aws:s3:::tabp-admin-tfapply-111111111111-ap-northeast-1-an"
    break_glass_arns             = ["arn:aws:iam::111111111111:user/break-glass/break-glass-1", "arn:aws:iam::111111111111:group/break-glass/break-glass", "arn:aws:iam::111111111111:role/break-glass/tabp-break-glass"]
    bootstrap_read_role          = { name = "tabp-bootstrap-read", path = "/bootstrap/" }
    bootstrap_member_account_ids = { dev = "444444444444" }
    management_account_id        = null
    log_archive_account_id       = null
  }

  assert {
    condition = length(aws_iam_policy.service_read) == 0 && alltrue([
      for d in concat([aws_iam_policy.manage.policy, aws_iam_role_policy.apply_identity.policy], [for r in values(aws_iam_role_policy.this) : r.policy], aws_iam_policy.governance[*].policy, aws_iam_policy.governance_2[*].policy, aws_iam_policy.governance_read[*].policy, aws_iam_policy.members[*].policy) :
      !strcontains(d, "tabp-svc-") && !strcontains(d, "-ci-service-") && !strcontains(d, "service-contract")
    ])
    error_message = "admin に、払い出しの読み取りの policy か、払い出しの構成物を名指す文があります。"
  }
}
