mock_provider "aws" {
  # attachment の policy_arn は ARN の形を検証するので、mock の policy の ARN を ARN の形にする。
  mock_resource "aws_iam_policy" {
    defaults = { arn = "arn:aws:iam::123456789012:policy/mock" }
  }
  mock_data "aws_caller_identity" {
    defaults = { account_id = "123456789012" }
  }
  mock_data "aws_region" {
    defaults = { region = "ap-northeast-1" }
  }
  mock_data "aws_partition" {
    defaults = { partition = "aws" }
  }
}

variables {
  replica_prefixes             = { state-backend = "itsb", audit-evidence = "itae", account-baseline = "itab", private-aws-access = "itpa", image-registry = "itir", ops-notification = "iton", ops-ledger = "itol", security-tooling = "itst" }
  name_prefix                  = "tabp-admin"
  env                          = "admin"
  github                       = { owner = "octo-org", owner_id = "123456", repository = "octo-repo", repository_id = "456789" }
  state_bucket_arn             = "arn:aws:s3:::tabp-admin-tfstate-123456789012-ap-northeast-1-an"
  state_key_arn                = "arn:aws:kms:ap-northeast-1:123456789012:key/1234abcd-12ab-34cd-56ef-1234567890ab"
  output_key_arn               = "arn:aws:kms:ap-northeast-1:123456789012:key/5678abcd-12ab-34cd-56ef-1234567890ab"
  plan_output_bucket_arn       = "arn:aws:s3:::tabp-admin-tfplan-123456789012-ap-northeast-1-an"
  apply_output_bucket_arn      = "arn:aws:s3:::tabp-admin-tfapply-123456789012-ap-northeast-1-an"
  break_glass_arns             = ["arn:aws:iam::123456789012:user/break-glass/break-glass-1", "arn:aws:iam::123456789012:user/break-glass/break-glass-2", "arn:aws:iam::123456789012:group/break-glass/break-glass", "arn:aws:iam::123456789012:role/break-glass/tabp-break-glass"]
  bootstrap_read_role          = { name = "tabp-bootstrap-read", path = "/bootstrap/" }
  bootstrap_member_account_ids = { dev = "111111111111" }
  # 組織の構成物の ARN（organization-baseline の出力）。policy の長さを実際の件数で測るため、OU・アカウント・policy をそろえる。
  organization = {
    id                     = "o-exampleorg"
    root_arn               = "arn:aws:organizations::123456789012:root/o-exampleorg/r-ab12"
    management_account_arn = "arn:aws:organizations::123456789012:account/o-exampleorg/123456789012"
    member_account_arns = {
      "security"    = "arn:aws:organizations::123456789012:account/o-exampleorg/111111111111"
      "log-archive" = "arn:aws:organizations::123456789012:account/o-exampleorg/222222222222"
      "dev"         = "arn:aws:organizations::123456789012:account/o-exampleorg/333333333333"
      "stg"         = "arn:aws:organizations::123456789012:account/o-exampleorg/444444444444"
      "prd"         = "arn:aws:organizations::123456789012:account/o-exampleorg/555555555555"
      "sandbox"     = "arn:aws:organizations::123456789012:account/o-exampleorg/666666666666"
    }
    organizational_unit_arns = {
      "Security"      = "arn:aws:organizations::123456789012:ou/o-exampleorg/ou-ab12-sec00001"
      "Workloads"     = "arn:aws:organizations::123456789012:ou/o-exampleorg/ou-ab12-wrk00001"
      "Sandbox"       = "arn:aws:organizations::123456789012:ou/o-exampleorg/ou-ab12-sbx00001"
      "PolicyStaging" = "arn:aws:organizations::123456789012:ou/o-exampleorg/ou-ab12-stg00001"
      "Prod"          = "arn:aws:organizations::123456789012:ou/o-exampleorg/ou-ab12-prd00001"
      "NonProd"       = "arn:aws:organizations::123456789012:ou/o-exampleorg/ou-ab12-npd00001"
    }
    policy_arns = {
      "data-perimeter-org-principals"  = "arn:aws:organizations::123456789012:policy/o-exampleorg/service_control_policy/p-00000001"
      "data-perimeter-prod-principals" = "arn:aws:organizations::123456789012:policy/o-exampleorg/service_control_policy/p-00000002"
      "data-perimeter-prod-resources"  = "arn:aws:organizations::123456789012:policy/o-exampleorg/resource_control_policy/p-00000003"
      "deny-baseline-stop"             = "arn:aws:organizations::123456789012:policy/o-exampleorg/service_control_policy/p-00000004"
      "deny-bootstrap-role"            = "arn:aws:organizations::123456789012:policy/o-exampleorg/service_control_policy/p-00000005"
      "deny-detection-stop"            = "arn:aws:organizations::123456789012:policy/o-exampleorg/service_control_policy/p-00000006"
      "deny-enable-region"             = "arn:aws:organizations::123456789012:policy/o-exampleorg/service_control_policy/p-00000007"
      "deny-guardduty-stop"            = "arn:aws:organizations::123456789012:policy/o-exampleorg/service_control_policy/p-00000008"
      "deny-iam-user"                  = "arn:aws:organizations::123456789012:policy/o-exampleorg/service_control_policy/p-00000009"
      "deny-leave-and-close"           = "arn:aws:organizations::123456789012:policy/o-exampleorg/service_control_policy/p-00000010"
      "deny-root-user"                 = "arn:aws:organizations::123456789012:policy/o-exampleorg/service_control_policy/p-00000011"
      "deny-state-write"               = "arn:aws:organizations::123456789012:policy/o-exampleorg/service_control_policy/p-00000012"
      "ec2-defaults"                   = "arn:aws:organizations::123456789012:policy/o-exampleorg/declarative_policy_ec2/p-00000013"
      "guardduty-enablement"           = "arn:aws:organizations::123456789012:policy/o-exampleorg/guardduty_policy/p-00000014"
      "inspector-scans"                = "arn:aws:organizations::123456789012:policy/o-exampleorg/inspector_policy/p-00000015"
      "protect-governance-roles"       = "arn:aws:organizations::123456789012:policy/o-exampleorg/service_control_policy/p-00000016"
      "protect-log-vault"              = "arn:aws:organizations::123456789012:policy/o-exampleorg/resource_control_policy/p-00000017"
    }
    policy_types = ["DECLARATIVE_POLICY_EC2", "GUARDDUTY_POLICY", "INSPECTOR_POLICY", "RESOURCE_CONTROL_POLICY", "SERVICE_CONTROL_POLICY"]
  }
  # 決定5 の共有の Deny の期待値のうち、state の鍵と出力の鍵の管理の Action と、管理アカウントの外の統制の Deny の Action の写し。
  expected_state_key_admin_actions = [
    "kms:CancelKeyDeletion",
    "kms:CreateAlias",
    "kms:DeleteAlias",
    "kms:DescribeKey",
    "kms:DisableKey",
    "kms:DisableKeyRotation",
    "kms:EnableKey",
    "kms:EnableKeyRotation",
    "kms:GetKeyPolicy",
    "kms:GetKeyRotationStatus",
    "kms:ListGrants",
    "kms:ListKeyPolicies",
    "kms:ListResourceTags",
    "kms:PutKeyPolicy",
    "kms:RevokeGrant",
    "kms:RotateKeyOnDemand",
    "kms:ScheduleKeyDeletion",
    "kms:TagResource",
    "kms:UntagResource",
    "kms:UpdateAlias",
    "kms:UpdateKeyDescription",
  ]
  expected_member_governance_actions = [
    "organizations:Accept*",
    "organizations:Attach*",
    "organizations:Cancel*",
    "organizations:Close*",
    "organizations:Create*",
    "organizations:Decline*",
    "organizations:Delete*",
    "organizations:Deregister*",
    "organizations:Detach*",
    "organizations:Disable*",
    "organizations:Enable*",
    "organizations:Invite*",
    "organizations:Leave*",
    "organizations:Move*",
    "organizations:Put*",
    "organizations:Register*",
    "organizations:Remove*",
    "organizations:Tag*",
    "organizations:Terminate*",
    "organizations:Untag*",
    "organizations:Update*",
    "account:CloseAccount",
    "iam:DeleteAccountPasswordPolicy",
    "iam:DisableOrganizationsRoot*",
    "iam:EnableOrganizationsRoot*",
    "sso:*AccountAssignment",
    "sso:*FromPermissionSet",
    "sso:*ToPermissionSet",
    "sso:CreatePermissionSet",
    "sso:DeletePermissionSet",
    "sso:ProvisionPermissionSet",
    "sso:PutPermissionsPolicy",
    "sso:UpdatePermissionSet",
    "cloudformation:ActivateOrganizationsAccess",
    "cloudformation:CreateStackInstances",
    "cloudformation:CreateStackSet",
    "cloudformation:DeactivateOrganizationsAccess",
    "cloudformation:DeleteStackInstances",
    "cloudformation:DeleteStackSet",
    "cloudformation:ImportStacksToStackSet",
    "cloudformation:StopStackSetOperation",
    "cloudformation:UpdateStackInstances",
    "cloudformation:UpdateStackSet",
    "sts:AssumeRoot",
  ]
  provision_service = false
}

run "image_registry_in_dev" {
  command = apply

  variables {
    name_prefix                  = "tabp-dev"
    env                          = "dev"
    image_registry_repositories  = ["app"]
    provision_service            = true
    service                      = { github = { owner = "acme", owner_id = "182787471", repository = "service", repository_id = "1494671082" }, bucket_names = { state = "tabp-svc-dev-tfstate-123456789012-ap-northeast-1-an", plan = "tabp-svc-dev-tfplan-123456789012-ap-northeast-1-an", apply = "tabp-svc-dev-tfapply-123456789012-ap-northeast-1-an" }, key_alias_names = { state = "alias/tabp-svc-dev-tfstate", output = "alias/tabp-svc-dev-tfoutput" }, contract_version = "1", state_keys = ["service/terraform.tfstate"], registry_project = "acmesvc" }
    service_state_key_arn        = "arn:aws:kms:ap-northeast-1:123456789012:key/1234abcd-12ab-34cd-56ef-1234567890ab"
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
    break_glass_arns             = ["arn:aws:iam::123456789012:role/break-glass/tabp-break-glass"]
    log_archive_account_id       = "333333333333"
  }

  assert {
    condition = jsondecode(aws_iam_policy.image_registry[0].policy).Statement == [
      {
        Sid    = "ManageRepositories"
        Effect = "Allow"
        Action = [
          "ecr:CreateRepository",
          "ecr:DeleteLifecyclePolicy",
          "ecr:DeleteRepositoryPolicy",
          "ecr:PutImageScanningConfiguration",
          "ecr:PutImageTagMutability",
          "ecr:PutLifecyclePolicy",
          "ecr:SetRepositoryPolicy",
        ]
        Resource = ["arn:aws:ecr:ap-northeast-1:123456789012:repository/tabp-dev/app"]
      },
    ] && aws_iam_policy.image_registry[0].name == "tabp-dev-ci-apply-image-registry"
    error_message = "image-registry の管理の policy が、入力の論理名の repository（provider の region）の作成と設定・lifecycle policy と repository policy の書き込みと削除だけになっていないか、push の role の書き込みが残っています。"
  }

  assert {
    condition = jsondecode(aws_iam_policy.image_registry_read[0].policy).Statement == [
      {
        Sid      = "ReadRepositories"
        Effect   = "Allow"
        Action   = ["ecr:DescribeRepositories", "ecr:GetLifecyclePolicy", "ecr:GetRepositoryPolicy", "ecr:ListTagsForResource"]
        Resource = ["arn:aws:ecr:ap-northeast-1:123456789012:repository/tabp-dev/app"]
      },
    ] && aws_iam_policy.image_registry_read[0].name == "tabp-dev-ci-apply-image-registry-read"
    error_message = "image-registry の読み取りの policy が、入力の論理名の repository（provider の region）・lifecycle policy・repository policy・tag の読み取りだけになっていません。"
  }

  # push の role の instance profile の一覧は workload-3 に、読み取りは workload-read-2 に置く（決定17）。
  assert {
    condition = (
      [for st in jsondecode(aws_iam_policy.workload_3.policy).Statement : st if try(st.Sid, "") == "ListImageRegistryRoleInstanceProfiles"] == [
        { Sid = "ListImageRegistryRoleInstanceProfiles", Effect = "Allow", Action = "iam:ListInstanceProfilesForRole", Resource = ["arn:aws:iam::123456789012:role/tabp-dev-ecr-publish-app"] },
      ] &&
      [for st in jsondecode(aws_iam_policy.workload_read_2.policy).Statement : st if try(st.Sid, "") == "ReadImageRegistryRoles"] == [
        { Sid = "ReadImageRegistryRoles", Effect = "Allow", Action = ["iam:GetRole", "iam:GetRolePolicy", "iam:ListAttachedRolePolicies", "iam:ListRolePolicies"], Resource = ["arn:aws:iam::123456789012:role/tabp-dev-ecr-publish-app"] },
      ]
    )
    error_message = "push の role の instance profile の一覧が workload-3 の、読み取りが workload-read-2 の、論理名の push の role の完全な ARN の1文になっていません。"
  }

  # 決定21 で文を同じ role の policy へ移しても、移す元と移す先を合わせた文の集合は変えない。
  assert {
    condition = (
      sort(concat([for st in jsondecode(aws_iam_policy.image_registry[0].policy).Statement : try(st.Sid, "-")], [for st in jsondecode(aws_iam_policy.workload_3.policy).Statement : try(st.Sid, "-")])) == tolist(["DeleteLogResourcePolicies", "DeleteWorkloadGroupSchedules", "ListImageRegistryRoleInstanceProfiles", "ManageRepositories", "PutLogResourcePolicies"]) &&
      sort(concat([for st in jsondecode(aws_iam_policy.image_registry_read[0].policy).Statement : try(st.Sid, "-")], [for st in jsondecode(aws_iam_policy.workload_read_2.policy).Statement : try(st.Sid, "-")])) == tolist(["DescribeLogArchiveKeys", "DescribeLogGroups", "DescribeLogResourcePolicies", "DescribeOrganization", "ReadAnomalyDetection", "ReadImageRegistryRoles", "ReadRepositories", "ReadSecurityContactParameter", "ReadWorkloadBudgets", "ReadWorkloadRoles"])
    )
    error_message = "image-registry と workload-3、image-registry-read と workload-read-2 を合わせた文の Sid が、決めた集合（重複なし）になっていません。"
  }

  # 期待する語彙は字面で書く。image-registry の側の列挙を参照すると、同じ誤りを両側が持っても通る。
  assert {
    condition = (
      { for k, p in aws_iam_policy.boundary : k => p.name } == { "image-registry" = "tabp-dev-ci-boundary-image-registry", "image-registry-app" = "tabp-dev-ci-boundary-image-registry-app", "ops-notification" = "tabp-dev-ci-boundary-ops-notification" } &&
      jsondecode(aws_iam_policy.boundary["image-registry"].policy).Statement == concat(
        [
          {
            Sid    = "PublishServiceRegistry"
            Effect = "Allow"
            Action = [
              "ecr:BatchCheckLayerAvailability",
              "ecr:BatchGetImage",
              "ecr:CompleteLayerUpload",
              "ecr:DescribeImageScanFindings",
              "ecr:DescribeImages",
              "ecr:InitiateLayerUpload",
              "ecr:PutImage",
              "ecr:UploadLayerPart",
            ]
            Resource  = "arn:aws:ecr:ap-northeast-1:123456789012:repository/acmesvc-dev/*"
            Condition = { ArnLike = { "aws:PrincipalArn" = "arn:aws:iam::123456789012:role/acmesvc-dev-ecr-publish-*" } }
          },
          { Sid = "RegistryLogin", Effect = "Allow", Action = "ecr:GetAuthorizationToken", Resource = "*" },
        ],
        [for st in jsondecode(aws_iam_policy.boundary["ops-notification"].policy).Statement : st if st.Effect == "Deny"],
      ) &&
      length([for st in jsondecode(aws_iam_policy.boundary["ops-notification"].policy).Statement : st if st.Effect == "Deny"]) > 0 &&
      output.permissions_boundary_arns == { "image-registry" = "arn:aws:iam::123456789012:policy/tabp-dev-ci-boundary-image-registry", "image-registry-app" = "arn:aws:iam::123456789012:policy/tabp-dev-ci-boundary-image-registry-app", "ops-notification" = "arn:aws:iam::123456789012:policy/tabp-dev-ci-boundary-ops-notification" }
    )
    error_message = "dev の image-registry の boundary が、払い出しの token の範囲の push の語彙の8つ（払い出しの push の role に限り、本リポジトリの repository を含めない）と registry へのログインと、ops-notification と同じ Deny になっていないか、出力に3つの boundary がありません。"
  }

  # 論理名ごとの boundary は、push の語彙をその論理名の repository の完全な ARN だけに置く（決定15）。
  assert {
    condition = jsondecode(aws_iam_policy.boundary["image-registry-app"].policy).Statement == concat(
      [
        {
          Sid    = "Publish"
          Effect = "Allow"
          Action = [
            "ecr:BatchCheckLayerAvailability",
            "ecr:BatchGetImage",
            "ecr:CompleteLayerUpload",
            "ecr:DescribeImageScanFindings",
            "ecr:DescribeImages",
            "ecr:InitiateLayerUpload",
            "ecr:PutImage",
            "ecr:UploadLayerPart",
          ]
          Resource = "arn:aws:ecr:ap-northeast-1:123456789012:repository/tabp-dev/app"
        },
        { Sid = "RegistryLogin", Effect = "Allow", Action = "ecr:GetAuthorizationToken", Resource = "*" },
      ],
      [for st in jsondecode(aws_iam_policy.boundary["ops-notification"].policy).Statement : st if st.Effect == "Deny"],
    )
    error_message = "dev の論理名 app の boundary が、push の語彙の8つを app の repository の完全な ARN だけに置いた文と registry へのログインと、ops-notification と同じ Deny になっていません。"
  }

  # push の role の書き込みは、論理名ごとに role の完全な ARN とその論理名の boundary を対にした文にする（決定14・15）。
  assert {
    condition = (
      keys(aws_iam_policy.image_registry_roles) == ["roles"] &&
      jsondecode(aws_iam_policy.image_registry_roles["roles"].policy).Statement == [{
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
        Resource  = "arn:aws:iam::123456789012:role/tabp-dev-ecr-publish-app"
        Condition = { StringEquals = { "iam:PermissionsBoundary" = "arn:aws:iam::123456789012:policy/tabp-dev-ci-boundary-image-registry-app" } }
      }] &&
      [aws_iam_role_policy_attachment.image_registry_roles["roles"].role, aws_iam_role_policy_attachment.image_registry_roles["roles"].policy_arn] == [aws_iam_role.this["apply"].name, aws_iam_policy.image_registry_roles["roles"].arn]
    )
    error_message = "dev の対の文の頁が、app の push の role の完全な ARN と、app の boundary だけの条件の1文になっていないか、apply の role に付いていません。"
  }

  # 論理名ごとの boundary の書き込みと、頁と boundary-read の付与は manage-2、読み取りは boundary-read が持つ（決定21）。
  assert {
    condition = [
      jsondecode(aws_iam_policy.manage_2[0].policy).Statement,
      jsondecode(aws_iam_policy.boundary_read[0].policy).Statement,
      [aws_iam_policy.manage_2[0].name, aws_iam_policy.boundary_read[0].name],
      [aws_iam_role_policy_attachment.manage_2[0].role, aws_iam_role_policy_attachment.manage_2[0].policy_arn],
      [aws_iam_role_policy_attachment.boundary_read[0].role, aws_iam_role_policy_attachment.boundary_read[0].policy_arn],
      [aws_iam_role_policy_attachment.plan_boundary_read[0].role, aws_iam_role_policy_attachment.plan_boundary_read[0].policy_arn],
      ] == [
      [
        { Sid = "ManageImageRegistryBoundaries", Effect = "Allow", Action = ["iam:CreatePolicy", "iam:CreatePolicyVersion", "iam:DeletePolicy", "iam:DeletePolicyVersion", "iam:SetDefaultPolicyVersion"], Resource = ["arn:aws:iam::123456789012:policy/tabp-dev-ci-boundary-image-registry-app"] },
        { Sid = "AttachApplyImageRegistryRolesPolicies", Effect = "Allow", Action = "iam:AttachRolePolicy", Resource = "arn:aws:iam::123456789012:role/tabp-dev-ci-apply", Condition = { ArnEquals = { "iam:PolicyARN" = ["arn:aws:iam::123456789012:policy/tabp-dev-ci-apply-image-registry-roles"] } } },
        { Sid = "AttachPlanBoundaryReadPolicy", Effect = "Allow", Action = "iam:AttachRolePolicy", Resource = "arn:aws:iam::123456789012:role/tabp-dev-ci-plan", Condition = { ArnEquals = { "iam:PolicyARN" = ["arn:aws:iam::123456789012:policy/tabp-dev-ci-apply-identity-boundary-read"] } } },
      ],
      [{ Sid = "ReadImageRegistryBoundaries", Effect = "Allow", Action = ["iam:GetPolicy", "iam:GetPolicyVersion", "iam:ListPolicyTags", "iam:ListPolicyVersions"], Resource = ["arn:aws:iam::123456789012:policy/tabp-dev-ci-boundary-image-registry-app"] }],
      ["tabp-dev-ci-apply-identity-manage-2", "tabp-dev-ci-apply-identity-boundary-read"],
      [aws_iam_role.apply_identity.name, aws_iam_policy.manage_2[0].arn],
      [aws_iam_role.apply_identity.name, aws_iam_policy.boundary_read[0].arn],
      [aws_iam_role.this["plan"].name, aws_iam_policy.boundary_read[0].arn],
    ]
    error_message = "dev の manage-2 が論理名の boundary の書き込みと頁と boundary-read の付与だけでないか、boundary-read が論理名の boundary の読み取りだけでないか、付与先が apply-identity（両方）と plan（boundary-read）になっていません。"
  }

  # 核は論理名ごとの boundary を名指さず、頁の3枚の名前を常に名指す（決定21）。
  assert {
    condition = (
      !strcontains(aws_iam_role_policy.apply_identity.policy, "ci-boundary-image-registry-app") &&
      !strcontains(aws_iam_role_policy.this["plan"].policy, "ci-boundary-image-registry-app") &&
      length(setsubtract([for n in ["", "-2", "-3"] : "arn:aws:iam::123456789012:policy/tabp-dev-ci-apply-image-registry-roles${n}"], one([for s in jsondecode(aws_iam_role_policy.apply_identity.policy).Statement : s.Resource if s.Sid == "ManageCiPolicies"]))) == 0
    )
    error_message = "dev の核か plan の role の inline policy が論理名ごとの boundary を名指しているか、核が頁の3枚の名前を持っていません。"
  }

  assert {
    condition = [
      one([for s in jsondecode(aws_iam_policy.manage.policy).Statement : s.Condition if s.Sid == "AttachApplyWorkloadPolicy"]),
      one([for s in jsondecode(aws_iam_policy.manage.policy).Statement : s.Condition if s.Sid == "AttachPlanReadPolicy"]),
      ] == [
      { ArnEquals = { "iam:PolicyARN" = [for n in ["workload", "workload-read", "workload-2", "workload-read-2", "workload-3", "image-registry", "image-registry-read"] : "arn:aws:iam::123456789012:policy/tabp-dev-ci-apply-${n}"] } },
      { ArnEquals = { "iam:PolicyARN" = concat([for n in ["workload-read", "workload-read-2", "image-registry-read"] : "arn:aws:iam::123456789012:policy/tabp-dev-ci-apply-${n}"], ["arn:aws:iam::123456789012:policy/tabp-dev-ci-service-read"]) } },
    ]
    error_message = "dev で apply-identity が付けてよい policy に、image-registry の管理（apply だけ）と読み取り（apply と plan）が足されていないか、ほかの policy が変わっています。"
  }

  assert {
    condition = [
      [aws_iam_role_policy_attachment.image_registry[0].role, aws_iam_role_policy_attachment.image_registry[0].policy_arn],
      [aws_iam_role_policy_attachment.image_registry_read[0].role, aws_iam_role_policy_attachment.image_registry_read[0].policy_arn],
      [aws_iam_role_policy_attachment.plan_image_registry_read[0].role, aws_iam_role_policy_attachment.plan_image_registry_read[0].policy_arn],
      ] == [
      [aws_iam_role.this["apply"].name, aws_iam_policy.image_registry[0].arn],
      [aws_iam_role.this["apply"].name, aws_iam_policy.image_registry_read[0].arn],
      [aws_iam_role.this["plan"].name, aws_iam_policy.image_registry_read[0].arn],
    ]
    error_message = "image-registry の管理の policy が apply の role に、読み取りの policy が apply と plan の role に付いていません。"
  }

  assert {
    condition = [for r in ["apply_identity", "apply", "plan"] : jsonencode(sort(tolist(aws_iam_role_policy_attachments_exclusive.this[r].policy_arns)))] == [
      jsonencode(["arn:aws:iam::123456789012:policy/tabp-dev-ci-apply-identity-boundary-read", "arn:aws:iam::123456789012:policy/tabp-dev-ci-apply-identity-manage", "arn:aws:iam::123456789012:policy/tabp-dev-ci-apply-identity-manage-2", "arn:aws:iam::123456789012:policy/tabp-dev-ci-apply-identity-service", "arn:aws:iam::123456789012:policy/tabp-dev-ci-service-read"]),
      jsonencode([for n in ["image-registry", "image-registry-read", "image-registry-roles", "workload", "workload-2", "workload-3", "workload-read", "workload-read-2"] : "arn:aws:iam::123456789012:policy/tabp-dev-ci-apply-${n}"]),
      jsonencode(concat(["arn:aws:iam::123456789012:policy/tabp-dev-ci-apply-identity-boundary-read"], [for n in ["image-registry-read", "workload-read", "workload-read-2"] : "arn:aws:iam::123456789012:policy/tabp-dev-ci-apply-${n}"], ["arn:aws:iam::123456789012:policy/tabp-dev-ci-service-read"])),
    ]
    error_message = "dev の role の managed policy の排他の一覧に、image-registry の管理と対の文の頁（apply）と読み取り（apply と plan）と、manage-2（apply-identity）と boundary-read（apply-identity と plan）が入っていないか、ほかの一覧に混ざっています。"
  }

  # workload の鍵の alias 操作は、alias 側を env の usecase の公開名の完全な ARN に、鍵側を4条件に限る（deployment-identity/ADR-0201 決定13）。
  assert {
    condition = jsonencode([for s in jsondecode(aws_iam_policy.workload.policy).Statement : s if contains(["ManageWorkloadKeyAliases", "ManageWorkloadKeyAliasTargets"], s.Sid)]) == jsonencode([
      { Sid = "ManageWorkloadKeyAliases", Effect = "Allow", Action = ["kms:CreateAlias", "kms:DeleteAlias", "kms:UpdateAlias"], Resource = ["arn:aws:kms:ap-northeast-1:123456789012:alias/tabp-dev-ops-notification", "arn:aws:kms:ap-northeast-1:123456789012:alias/tabp-dev-ecr", "arn:aws:kms:us-east-1:123456789012:alias/tabp-dev-ops-notification-us-east-1"] },
      { Sid = "ManageWorkloadKeyAliasTargets", Effect = "Allow", Action = ["kms:CreateAlias", "kms:DeleteAlias", "kms:UpdateAlias"], Resource = ["arn:aws:kms:ap-northeast-1:123456789012:key/*", "arn:aws:kms:us-east-1:123456789012:key/*"], Condition = { Bool = { "kms:MultiRegion" = "false" }, StringEquals = { "kms:KeyOrigin" = "AWS_KMS", "kms:KeySpec" = "SYMMETRIC_DEFAULT", "kms:KeyUsage" = "ENCRYPT_DECRYPT" } } },
    ])
    error_message = "dev の workload の鍵の alias 操作の2文が、alias 側の公開名の列挙と鍵側の4条件になっていません。"
  }

  assert {
    condition     = jsonencode([for s in jsondecode(aws_iam_policy.workload_read_2.policy).Statement : s if s.Sid == "DescribeLogArchiveKeys"]) == jsonencode([{ Sid = "DescribeLogArchiveKeys", Effect = "Allow", Action = "kms:DescribeKey", Resource = "arn:aws:kms:ap-northeast-1:333333333333:key/*", Condition = { StringEquals = { "kms:RequestAlias" = ["alias/tabp-log-archive-audit", "alias/tabp-log-archive-ops-ledger"] } } }])
    error_message = "dev の log-archive の鍵の DescribeKey が、入力のアカウントと provider の region の key/* と、audit-evidence と記録の鍵の公開名の kms:RequestAlias になっていません。"
  }
}


# 論理名が空の dev では、repository と push の role への Allow を持つ管理と読み取りの policy を作らない（決定13）。boundary は env で
# 決まり、残る。
run "image_registry_without_repositories_in_dev" {
  command = apply

  variables {
    name_prefix                  = "tabp-dev"
    env                          = "dev"
    image_registry_repositories  = []
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
    break_glass_arns             = ["arn:aws:iam::123456789012:role/break-glass/tabp-break-glass"]
    log_archive_account_id       = "333333333333"
  }

  assert {
    condition = (
      length(aws_iam_policy.image_registry) + length(aws_iam_policy.image_registry_read) == 0 &&
      length(aws_iam_role_policy_attachment.image_registry) + length(aws_iam_role_policy_attachment.image_registry_read) + length(aws_iam_role_policy_attachment.plan_image_registry_read) == 0 &&
      keys(aws_iam_policy.boundary) == ["ops-notification"]
    )
    error_message = "論理名が空で払い出しの無い dev に、image-registry の管理か読み取りの policy か付与か、image-registry の boundary があるか、ops-notification の boundary がありません。"
  }

  assert {
    condition = alltrue([
      for d in concat(
        [aws_iam_policy.workload.policy, aws_iam_policy.workload_2.policy, aws_iam_policy.workload_3.policy, aws_iam_policy.workload_read.policy, aws_iam_policy.workload_read_2.policy],
        [for r in values(aws_iam_role_policy.this) : r.policy], [aws_iam_role_policy.apply_identity.policy],
      ) : !strcontains(d, ":repository/tabp-dev/") && !strcontains(d, "role/tabp-dev-ecr-publish-")
    ])
    error_message = "論理名が空の dev の policy に、image-registry の repository か push の role の ARN があります。"
  }

  assert {
    condition = length(flatten([
      for d in concat(
        [aws_iam_policy.workload.policy, aws_iam_policy.workload_2.policy, aws_iam_policy.workload_3.policy, aws_iam_policy.workload_read.policy, aws_iam_policy.workload_read_2.policy],
        [for r in values(aws_iam_role_policy.this) : r.policy], [aws_iam_role_policy.apply_identity.policy],
        ) : [
        for st in jsondecode(d).Statement : st if st.Effect == "Allow" && (length(flatten([try(st.Resource, [])])) == 0 || length(setintersection(toset(flatten([try(st.Action, [])])), ["ecr:CreateRepository", "ecr:DeleteLifecyclePolicy", "ecr:DeleteRepositoryPolicy", "ecr:PutImageScanningConfiguration", "ecr:PutImageTagMutability", "ecr:PutLifecyclePolicy", "ecr:SetRepositoryPolicy", "ecr:GetLifecyclePolicy", "ecr:GetRepositoryPolicy", "ecr:DescribeRepositories", "ecr:ListTagsForResource"])) > 0)
      ]
    ])) == 0
    error_message = "論理名が空の dev の policy に、Resource が空の Allow か、repository の管理と読み取りの Action を許す Allow があります。"
  }
}

# 対の文の頁は8件ずつで3枚まで。24件は3枚で、apply の role の managed policy が10枚に収まる（決定17・21）。
run "image_registry_roles_pages_in_dev" {
  command = plan

  variables {
    name_prefix                  = "tabp-dev"
    env                          = "dev"
    image_registry_repositories  = [for i in range(24) : format("r%02d", i)]
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
    break_glass_arns             = ["arn:aws:iam::123456789012:role/break-glass/tabp-break-glass"]
    log_archive_account_id       = "333333333333"
  }

  assert {
    condition = (
      { for n, p in aws_iam_policy.image_registry_roles : p.name => [for st in jsondecode(p.policy).Statement : st.Resource] } == { for i, n in ["", "-2", "-3"] : "tabp-dev-ci-apply-image-registry-roles${n}" => [for j in range(8) : format("arn:aws:iam::123456789012:role/tabp-dev-ecr-publish-r%02d", i * 8 + j)] } &&
      alltrue([for p in values(aws_iam_policy.image_registry_roles) : alltrue([for st in jsondecode(p.policy).Statement : st.Condition.StringEquals["iam:PermissionsBoundary"] == "arn:aws:iam::123456789012:policy/tabp-dev-ci-boundary-image-registry-${trimprefix(st.Resource, "arn:aws:iam::123456789012:role/tabp-dev-ecr-publish-")}"])]) &&
      length(aws_iam_role_policy_attachments_exclusive.this["apply"].policy_arns) == 10 &&
      [for p in concat(aws_iam_policy.manage_2, aws_iam_policy.boundary_read) : jsondecode(p.policy).Statement[0].Resource] == [for i in range(2) : [for j in range(24) : format("arn:aws:iam::123456789012:policy/tabp-dev-ci-boundary-image-registry-r%02d", j)]] &&
      [for st in jsondecode(aws_iam_policy.manage_2[0].policy).Statement : st if st.Sid == "AttachApplyImageRegistryRolesPolicies"] == [{ Sid = "AttachApplyImageRegistryRolesPolicies", Effect = "Allow", Action = "iam:AttachRolePolicy", Resource = "arn:aws:iam::123456789012:role/tabp-dev-ci-apply", Condition = { ArnEquals = { "iam:PolicyARN" = [for n in ["", "-2", "-3"] : "arn:aws:iam::123456789012:policy/tabp-dev-ci-apply-image-registry-roles${n}"] } } }]
    )
    error_message = "24件の論理名が、整列した順に8件ずつ3枚の頁に、各 role とその論理名の boundary の対で入っていないか、apply の role の managed policy が10枚でないか、manage-2 と boundary-read の Resource が24件の論理名の boundary の完全な ARN のちょうどの並びでないか、manage-2 が3枚の頁の付与を許していません。"
  }
}

# 25件は4枚目の頁が要り、apply の role の managed policy の上限を超えるので、plan で止める。
run "image_registry_roles_too_many_in_dev" {
  command = plan

  variables {
    name_prefix                  = "tabp-dev"
    env                          = "dev"
    image_registry_repositories  = [for i in range(25) : format("r%02d", i)]
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
    break_glass_arns             = ["arn:aws:iam::123456789012:role/break-glass/tabp-break-glass"]
    log_archive_account_id       = "333333333333"
  }

  expect_failures = [aws_iam_policy.image_registry_roles]
}

# 論理名ごとに repository と push の role の完全な ARN を組み、順は論理名の昇順にする。repository と push の role の Action を許す
# すべての Allow（boundary を除く）の Resource の和が、その完全な ARN に限られることを見る。
run "image_registry_full_arns_in_dev" {
  command = apply

  variables {
    name_prefix                  = "tabp-dev"
    env                          = "dev"
    image_registry_repositories  = ["web", "app"]
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
    break_glass_arns             = ["arn:aws:iam::123456789012:role/break-glass/tabp-break-glass"]
    log_archive_account_id       = "333333333333"
  }

  assert {
    condition = toset(flatten([
      for d in concat(aws_iam_policy.image_registry[*].policy, aws_iam_policy.image_registry_read[*].policy, [for p in values(aws_iam_policy.image_registry_roles) : p.policy], aws_iam_policy.manage_2[*].policy, aws_iam_policy.boundary_read[*].policy, [aws_iam_policy.workload.policy, aws_iam_policy.workload_2.policy, aws_iam_policy.workload_3.policy, aws_iam_policy.workload_read.policy, aws_iam_policy.workload_read_2.policy], [for r in values(aws_iam_role_policy.this) : r.policy]) : [
        for st in jsondecode(d).Statement : flatten([st.Resource]) if st.Effect == "Allow" && length(setintersection(toset(flatten([try(st.Action, [])])), ["ecr:CreateRepository", "ecr:DeleteLifecyclePolicy", "ecr:DeleteRepositoryPolicy", "ecr:PutImageScanningConfiguration", "ecr:PutImageTagMutability", "ecr:PutLifecyclePolicy", "ecr:SetRepositoryPolicy", "ecr:GetLifecyclePolicy", "ecr:GetRepositoryPolicy", "ecr:ListTagsForResource"])) > 0
      ]
    ])) == toset(["arn:aws:ecr:ap-northeast-1:123456789012:repository/tabp-dev/app", "arn:aws:ecr:ap-northeast-1:123456789012:repository/tabp-dev/web"])
    error_message = "repository の作成・設定・読み取りを許す Allow の Resource の和が、dev の2つの論理名の repository の完全な ARN になっていません。"
  }

  assert {
    condition = [
      jsondecode(aws_iam_policy.image_registry[0].policy).Statement[0].Resource,
      one([for st in jsondecode(aws_iam_policy.workload_3.policy).Statement : st.Resource if try(st.Sid, "") == "ListImageRegistryRoleInstanceProfiles"]),
      one([for st in jsondecode(aws_iam_policy.workload_read_2.policy).Statement : st.Resource if try(st.Sid, "") == "ReadImageRegistryRoles"]),
      one([for st in jsondecode(aws_iam_policy.image_registry_read[0].policy).Statement : st.Resource if st.Sid == "ReadRepositories"]),
      ] == [
      ["arn:aws:ecr:ap-northeast-1:123456789012:repository/tabp-dev/app", "arn:aws:ecr:ap-northeast-1:123456789012:repository/tabp-dev/web"],
      ["arn:aws:iam::123456789012:role/tabp-dev-ecr-publish-app", "arn:aws:iam::123456789012:role/tabp-dev-ecr-publish-web"],
      ["arn:aws:iam::123456789012:role/tabp-dev-ecr-publish-app", "arn:aws:iam::123456789012:role/tabp-dev-ecr-publish-web"],
      ["arn:aws:ecr:ap-northeast-1:123456789012:repository/tabp-dev/app", "arn:aws:ecr:ap-northeast-1:123456789012:repository/tabp-dev/web"],
    ]
    error_message = "repository と push の role の完全な ARN が、論理名の昇順で組まれていません。"
  }
}
run "image_registry_in_stg" {
  command = apply

  # apply-identity が自分の role に付けてよい policy に、image-registry の論理名ごとの boundary の書き込みと読み取りの置き場の
  # 2つを先に許す（決定21）。付与先は apply-identity の role だけ。
  assert {
    condition = [for st in jsondecode(aws_iam_role_policy.apply_identity.policy).Statement : [st.Resource, st.Condition] if st.Sid == "AttachApplyIdentityPolicies"] == [[
      "arn:aws:iam::123456789012:role/${var.name_prefix}-ci-apply-identity",
      { ArnEquals = { "iam:PolicyARN" = [for n in concat(["apply-identity-manage"], var.provision_service ? ["apply-identity-service"] : [], var.env == "sandbox" ? ["apply-identity-manage-3"] : [], var.provision_service ? ["service-read"] : [], ["apply-identity-manage-2", "apply-identity-boundary-read"]) : "arn:aws:iam::123456789012:policy/${var.name_prefix}-ci-${n}"] } },
    ]]
    error_message = "apply-identity が自分の role に付けてよい policy が、manage と払い出しの policy と、検証の role への付与の置き場（manage-3）と、image-registry の論理名ごとの boundary の書き込みと読み取りの置き場に限られていません。"
  }

  # 共有の Deny を、決定5 から定めた期待値と照合する。apply の role と各 boundary の双方に過不足なくあること。
  assert {
    condition = alltrue([
      for got in concat(
        # apply の role は、宣言（conftest/plan/decl.json）の apply の role だけの Deny を除く。
        [concat(
          [for st in jsondecode(aws_iam_role_policy.this["apply"].policy).Statement : jsonencode(st) if st.Effect == "Deny" && !contains(keys(st), "Sid")],
          [
            for st in [for x in jsondecode(aws_iam_role_policy.this["apply"].policy).Statement : x if contains(keys(x), "Sid")] : jsonencode(st)
            if st.Effect == "Deny" && !contains(concat(jsondecode(file("../../../../conftest/plan/decl.json")).policy_plan.deployment_identity.workload.apply_only_denies, lookup(jsondecode(file("../../../../conftest/plan/decl.json")).policy_plan.deployment_identity.workload.env_only_apply_denies, var.env, [])), st.Sid)
          ],
        )],
        # boundary は、すべての Deny。
        [for b in values(aws_iam_policy.boundary) : [for st in jsondecode(b.policy).Statement : jsonencode(st) if st.Effect == "Deny"]],
        ) : sort(got) == sort([for st in [
          {
            Effect = "Deny"
            Action = "*"
            Resource = [
              "arn:aws:iam::123456789012:role/${var.name_prefix}-ci-*",
              "arn:aws:iam::123456789012:policy/${var.name_prefix}-ci-*",
              aws_iam_openid_connect_provider.github.arn,
              "${var.state_bucket_arn}/identity/terraform.tfstate",
              "${var.state_bucket_arn}/identity/terraform.tfstate.tflock",
              var.plan_output_bucket_arn,
              "${var.plan_output_bucket_arn}/*",
              var.apply_output_bucket_arn,
              "arn:aws:iam::123456789012:group/break-glass/*",
              "arn:aws:iam::123456789012:role/break-glass/*",
              "arn:aws:iam::123456789012:user/break-glass/*",
            ]
          },
          { Effect = "Deny", NotAction = ["s3:GetEncryptionConfiguration", "s3:ListBucket"], Resource = var.state_bucket_arn },
          { Effect = "Deny", Action = "s3:DeleteObjectVersion", Resource = "${var.state_bucket_arn}/*" },
          { Effect = "Deny", NotAction = ["s3:PutObject"], Resource = "${var.apply_output_bucket_arn}/*" },
          { Effect = "Deny", Action = var.expected_state_key_admin_actions, Resource = [var.state_key_arn, var.output_key_arn] },
          { Effect = "Deny", Action = var.expected_member_governance_actions, Resource = "*" },
          # 払い出した3つの Bucket とその object（払い出す env だけ）。
          { Effect = "Deny", Action = "*", Resource = concat(flatten([for k in ["tfstate", "tfplan", "tfapply"] : ["arn:aws:s3:::tabp-svc-${var.env}-${k}-123456789012-ap-northeast-1-an", "arn:aws:s3:::tabp-svc-${var.env}-${k}-123456789012-ap-northeast-1-an/*"]]), ["arn:aws:ssm:ap-northeast-1:123456789012:parameter/tabp/deployment-identity/service-contract"]) },
      ] : jsonencode(st)])
    ])
    error_message = "stg の apply の role か boundary の共有の Deny が、決定5 から定めた期待値（7文、Sid なし、重複なし）と一致しません。"
  }

  # 共有の Deny の照合で除く apply の role だけの Deny は、Sid が重複せず、boundary の削除と lockout の迂回の文が期待値どおりである。
  assert {
    condition = (
      length([for st in [for x in jsondecode(aws_iam_role_policy.this["apply"].policy).Statement : x if contains(keys(x), "Sid")] : st.Sid]) == length(distinct([for st in [for x in jsondecode(aws_iam_role_policy.this["apply"].policy).Statement : x if contains(keys(x), "Sid")] : st.Sid])) &&
      [for st in [for x in jsondecode(aws_iam_role_policy.this["apply"].policy).Statement : x if contains(keys(x), "Sid")] : st if contains(["DenyBoundaryRemoval", "DenyLockoutSafetyBypass"], st.Sid)] == [
        { Sid = "DenyBoundaryRemoval", Effect = "Deny", Action = "iam:DeleteRolePermissionsBoundary", Resource = "*" },
        { Sid = "DenyLockoutSafetyBypass", Effect = "Deny", Action = ["kms:CreateKey", "kms:PutKeyPolicy"], Resource = "*", Condition = { Bool = { "kms:BypassPolicyLockoutSafetyCheck" = "true" } } },
      ]
    )
    error_message = "stg の apply の role の Sid が重複しているか、boundary の削除か lockout の迂回の Deny が期待値と違います。"
  }

  # access-analyzer の Action（wildcard を含む）を許す Allow の文の全体を、どの policy に在るかを数えて比べる。
  assert {
    condition = sort(flatten([for d in concat(
      [for p in [aws_iam_policy.manage, aws_iam_policy.workload, aws_iam_policy.workload_2, aws_iam_policy.workload_3, aws_iam_policy.workload_read, aws_iam_policy.workload_read_2] : p.policy],
      aws_iam_policy.governance[*].policy, aws_iam_policy.governance_2[*].policy, aws_iam_policy.governance_3[*].policy, aws_iam_policy.governance_4[*].policy,
      aws_iam_policy.governance_read[*].policy, aws_iam_policy.governance_read_2[*].policy, aws_iam_policy.governance_read_3[*].policy, aws_iam_policy.members[*].policy,
      aws_iam_policy.audit_evidence[*].policy, aws_iam_policy.audit_evidence_read[*].policy, aws_iam_policy.audit_evidence_2[*].policy, aws_iam_policy.audit_evidence_read_2[*].policy, aws_iam_policy.image_registry[*].policy, aws_iam_policy.image_registry_read[*].policy, [for p in values(aws_iam_policy.image_registry_roles) : p.policy], aws_iam_policy.manage_2[*].policy, aws_iam_policy.boundary_read[*].policy, aws_iam_policy.integration_boundary[*].policy,
      aws_iam_policy.security_tooling[*].policy, aws_iam_policy.security_tooling_read[*].policy,
      [for p in values(aws_iam_policy.replica) : p.policy], [for p in values(aws_iam_policy.boundary) : p.policy],
      [for r in values(aws_iam_role_policy.this) : r.policy], [aws_iam_role_policy.apply_identity.policy],
      ) : [for st in jsondecode(d).Statement : jsonencode(st) if st.Effect == "Allow" && anytrue([for a in flatten([try(st.Action, []), try(st.NotAction, [])]) : can(regex("^(\\*|access-analyzer.*)$", lower(a)))])]])) == sort([for st in [
      { Sid = "CreateAnalyzers", Effect = "Allow", Action = "access-analyzer:CreateAnalyzer", Resource = "arn:aws:access-analyzer:*:123456789012:analyzer/tabp-stg-external" },
      { Sid = "ReadAnalyzers", Effect = "Allow", Action = "access-analyzer:GetAnalyzer", Resource = "arn:aws:access-analyzer:*:123456789012:analyzer/tabp-stg-external" },
    ] : jsonencode(st)])
    error_message = "access-analyzer の Action を許す Allow の文が、期待の組（account-baseline の analyzer と、security の組織の analyzer の分）と違います。"
  }

  variables {
    name_prefix                  = "tabp-stg"
    env                          = "stg"
    image_registry_repositories  = ["app"]
    provision_service            = true
    service                      = { github = { owner = "acme", owner_id = "182787471", repository = "service", repository_id = "1494671082" }, bucket_names = { state = "tabp-svc-stg-tfstate-123456789012-ap-northeast-1-an", plan = "tabp-svc-stg-tfplan-123456789012-ap-northeast-1-an", apply = "tabp-svc-stg-tfapply-123456789012-ap-northeast-1-an" }, key_alias_names = { state = "alias/tabp-svc-stg-tfstate", output = "alias/tabp-svc-stg-tfoutput" }, contract_version = "1", state_keys = ["service/terraform.tfstate"], registry_project = "acmesvc" }
    service_state_key_arn        = "arn:aws:kms:ap-northeast-1:123456789012:key/1234abcd-12ab-34cd-56ef-1234567890ab"
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
    break_glass_arns             = ["arn:aws:iam::123456789012:role/break-glass/tabp-break-glass"]
    log_archive_account_id       = "333333333333"
  }

  assert {
    condition = alltrue([
      for d in concat(
        [for p in [aws_iam_policy.manage, aws_iam_policy.workload, aws_iam_policy.workload_2, aws_iam_policy.workload_3, aws_iam_policy.workload_read, aws_iam_policy.workload_read_2] : p.policy],
        aws_iam_policy.governance[*].policy, aws_iam_policy.governance_2[*].policy, aws_iam_policy.governance_3[*].policy, aws_iam_policy.governance_4[*].policy,
        aws_iam_policy.governance_read[*].policy, aws_iam_policy.governance_read_2[*].policy, aws_iam_policy.governance_read_3[*].policy, aws_iam_policy.members[*].policy,
        aws_iam_policy.audit_evidence[*].policy, aws_iam_policy.audit_evidence_read[*].policy, aws_iam_policy.audit_evidence_2[*].policy, aws_iam_policy.audit_evidence_read_2[*].policy, aws_iam_policy.image_registry[*].policy, aws_iam_policy.image_registry_read[*].policy, [for p in values(aws_iam_policy.image_registry_roles) : p.policy], aws_iam_policy.manage_2[*].policy, aws_iam_policy.boundary_read[*].policy, aws_iam_policy.integration_boundary[*].policy,
        [for p in values(aws_iam_policy.replica) : p.policy], [for p in values(aws_iam_policy.boundary) : p.policy],
        [for r in values(aws_iam_role_policy.this) : r.policy], [aws_iam_role_policy.apply_identity.policy],
      ) : alltrue([for st in jsondecode(d).Statement : alltrue([for a in flatten([try(st.Action, []), try(st.NotAction, [])]) : !startswith(lower(a), "events:") && !startswith(lower(a), "sqs:")]) && alltrue([for a in flatten([try(st.Action, []), try(st.NotAction, [])]) : !strcontains(lower(a), "aggregat")]) && alltrue([for r in flatten([try(st.Resource, []), try(st.NotResource, [])]) : !strcontains(lower(r), ":config-aggregator/") && !strcontains(lower(r), "-sec-config-org")])])
    ]) && length(aws_iam_policy.security_tooling) + length(aws_iam_policy.security_tooling_read) == 0
    error_message = "security でない env で、security-tooling の policy が在るか、events か sqs の Action か、aggregator か Config が引き受ける role を指す文が、どれかの policy に在ります（finding の通知と aggregator の権限は security にだけ置く）。"
  }

  # 組織の analyzer の権限は security にだけ置く。
  assert {
    condition = alltrue([
      for d in concat(
        [for p in [aws_iam_policy.manage, aws_iam_policy.workload, aws_iam_policy.workload_2, aws_iam_policy.workload_3, aws_iam_policy.workload_read, aws_iam_policy.workload_read_2] : p.policy],
        aws_iam_policy.governance[*].policy, aws_iam_policy.governance_2[*].policy, aws_iam_policy.governance_3[*].policy, aws_iam_policy.governance_4[*].policy,
        aws_iam_policy.governance_read[*].policy, aws_iam_policy.governance_read_2[*].policy, aws_iam_policy.governance_read_3[*].policy, aws_iam_policy.members[*].policy,
        aws_iam_policy.audit_evidence[*].policy, aws_iam_policy.audit_evidence_read[*].policy, aws_iam_policy.audit_evidence_2[*].policy, aws_iam_policy.audit_evidence_read_2[*].policy, aws_iam_policy.image_registry[*].policy, aws_iam_policy.image_registry_read[*].policy, [for p in values(aws_iam_policy.image_registry_roles) : p.policy], aws_iam_policy.manage_2[*].policy, aws_iam_policy.boundary_read[*].policy, aws_iam_policy.integration_boundary[*].policy,
        [for p in values(aws_iam_policy.replica) : p.policy], [for p in values(aws_iam_policy.boundary) : p.policy],
        [for r in values(aws_iam_role_policy.this) : r.policy], [aws_iam_role_policy.apply_identity.policy],
      ) : !strcontains(d, "organization-external")
    ])
    error_message = "security でない env の policy に、組織の analyzer の ARN があります（組織の analyzer の権限は security にだけ置く）。"
  }

  assert {
    condition = [
      aws_iam_policy.image_registry[*].name,
      aws_iam_policy.image_registry_read[*].name,
      keys(aws_iam_policy.boundary),
      length(aws_iam_role_policy_attachment.image_registry) + length(aws_iam_role_policy_attachment.image_registry_read) + length(aws_iam_role_policy_attachment.plan_image_registry_read),
      [for st in concat(jsondecode(aws_iam_policy.image_registry[0].policy).Statement, [for x in jsondecode(aws_iam_policy.workload_3.policy).Statement : x if try(x.Sid, "") == "ListImageRegistryRoleInstanceProfiles"]) : st.Resource],
      [for st in concat(jsondecode(aws_iam_policy.image_registry_read[0].policy).Statement, [for x in jsondecode(aws_iam_policy.workload_read_2.policy).Statement : x if try(x.Sid, "") == "ReadImageRegistryRoles"]) : st.Resource],
      [for st in jsondecode(aws_iam_policy.boundary["image-registry"].policy).Statement : jsonencode(st) if(st.Effect == "Allow" && contains(flatten([try(st.Action, [])]), "ecr:PutImage"))],
    ] == [["tabp-stg-ci-apply-image-registry"], ["tabp-stg-ci-apply-image-registry-read"], ["image-registry", "image-registry-app", "ops-notification"], 3, [["arn:aws:ecr:ap-northeast-1:123456789012:repository/tabp-stg/app"], ["arn:aws:iam::123456789012:role/tabp-stg-ecr-publish-app"]], [["arn:aws:ecr:ap-northeast-1:123456789012:repository/tabp-stg/app"], ["arn:aws:iam::123456789012:role/tabp-stg-ecr-publish-app"]], [jsonencode({ Sid = "PublishServiceRegistry", Effect = "Allow", Action = ["ecr:BatchCheckLayerAvailability", "ecr:BatchGetImage", "ecr:CompleteLayerUpload", "ecr:DescribeImageScanFindings", "ecr:DescribeImages", "ecr:InitiateLayerUpload", "ecr:PutImage", "ecr:UploadLayerPart"], Resource = "arn:aws:ecr:ap-northeast-1:123456789012:repository/acmesvc-stg/*", Condition = { ArnLike = { "aws:PrincipalArn" = "arn:aws:iam::123456789012:role/acmesvc-stg-ecr-publish-*" } } })]]
    error_message = "stg に、image-registry の2つの policy と、払い出し専用の boundary と論理名 app の boundary と、3つの付与が無いか、管理・読み取りの policy の Resource が stg の論理名の repository と push の role になっていないか、払い出し専用の boundary の push の語彙が、払い出しの repository を払い出しの push の role に限った文だけになっていません。"
  }

  # role に実際に付く managed policy のすべてを、走査する customer managed policy の集合が名前で覆う（漏れた policy は下の数えに入らない）。
  assert {
    condition = alltrue([
      for r, a in aws_iam_role_policy_attachments_exclusive.this :
      toset([for arn in a.policy_arns : regex("[^/]+$", arn)]) == toset([for p in flatten([
        aws_iam_policy.governance, aws_iam_policy.governance_2, aws_iam_policy.governance_5, aws_iam_policy.governance_6, aws_iam_policy.governance_read, aws_iam_policy.governance_read_2, aws_iam_policy.governance_read_3,
        aws_iam_policy.governance_3, aws_iam_policy.governance_4, aws_iam_policy.members, [aws_iam_policy.manage], [aws_iam_policy.workload], [aws_iam_policy.workload_read],
        [aws_iam_policy.workload_2], [aws_iam_policy.workload_read_2], [aws_iam_policy.workload_3], aws_iam_policy.security_tooling, aws_iam_policy.security_tooling_read,
        aws_iam_policy.audit_evidence, aws_iam_policy.audit_evidence_read, aws_iam_policy.audit_evidence_2, aws_iam_policy.audit_evidence_read_2, aws_iam_policy.image_registry, aws_iam_policy.image_registry_read, values(aws_iam_policy.image_registry_roles), aws_iam_policy.manage_2, aws_iam_policy.boundary_read, values(aws_iam_policy.boundary), aws_iam_policy.integration_boundary,
        values(aws_iam_policy.replica), aws_iam_policy.service_read, aws_iam_policy.service_manage, aws_iam_policy.manage_3,
      ]) : p.name if contains([for arn in a.policy_arns : regex("[^/]+$", arn)], p.name)])
    ])
    error_message = "image_registry_in_stg: role に付く managed policy のどれかが、GuardDuty の SLR の文を数える policy の集合に無く、走査から漏れます。"
  }

  # GuardDuty の SLR を名指す文を、role ごとに inline policy と実際に付く managed policy のすべてから数える（deployment-identity/ADR-0201 決定3）。
  assert {
    condition = jsonencode({
      for r, a in aws_iam_role_policy_attachments_exclusive.this : r => sort(flatten([
        for d in concat([r == "apply_identity" ? aws_iam_role_policy.apply_identity.policy : aws_iam_role_policy.this[r].policy], [for p in flatten([
          aws_iam_policy.governance, aws_iam_policy.governance_2, aws_iam_policy.governance_5, aws_iam_policy.governance_6, aws_iam_policy.governance_read, aws_iam_policy.governance_read_2, aws_iam_policy.governance_read_3,
          aws_iam_policy.governance_3, aws_iam_policy.governance_4, aws_iam_policy.members, [aws_iam_policy.manage], [aws_iam_policy.workload], [aws_iam_policy.workload_read],
          [aws_iam_policy.workload_2], [aws_iam_policy.workload_read_2], [aws_iam_policy.workload_3], aws_iam_policy.security_tooling, aws_iam_policy.security_tooling_read,
          aws_iam_policy.audit_evidence, aws_iam_policy.audit_evidence_read, aws_iam_policy.audit_evidence_2, aws_iam_policy.audit_evidence_read_2, aws_iam_policy.image_registry, aws_iam_policy.image_registry_read, values(aws_iam_policy.image_registry_roles), aws_iam_policy.manage_2, aws_iam_policy.boundary_read, values(aws_iam_policy.boundary), aws_iam_policy.integration_boundary,
          values(aws_iam_policy.replica), aws_iam_policy.service_read, aws_iam_policy.service_manage,
          ]) : p.policy if contains([for arn in a.policy_arns : regex("[^/]+$", arn)], p.name)]) : [
          for st in jsondecode(d).Statement : "${try(st.Sid, "")}=${join(",", flatten([try(st.Action, [])]))}"
          if anytrue([for x in flatten([try(st.Resource, [])]) : strcontains(x, "AWSServiceRoleForAmazonGuardDuty")])
        ]
      ]))
    }) == jsonencode({ for r in keys(aws_iam_role_policy_attachments_exclusive.this) : r => lookup(tomap({}), r, []) })
    error_message = "image_registry_in_stg: GuardDuty の SLR を名指す文が、role ごとの期待と違います。"
  }

  # workload の鍵の alias 操作は、alias 側を env の usecase の公開名の完全な ARN に、鍵側を4条件に限る（deployment-identity/ADR-0201 決定13）。
  assert {
    condition = jsonencode([for s in jsondecode(aws_iam_policy.workload.policy).Statement : s if contains(["ManageWorkloadKeyAliases", "ManageWorkloadKeyAliasTargets"], s.Sid)]) == jsonencode([
      { Sid = "ManageWorkloadKeyAliases", Effect = "Allow", Action = ["kms:CreateAlias", "kms:DeleteAlias", "kms:UpdateAlias"], Resource = ["arn:aws:kms:ap-northeast-1:123456789012:alias/tabp-stg-ops-notification", "arn:aws:kms:ap-northeast-1:123456789012:alias/tabp-stg-ecr", "arn:aws:kms:us-east-1:123456789012:alias/tabp-stg-ops-notification-us-east-1"] },
      { Sid = "ManageWorkloadKeyAliasTargets", Effect = "Allow", Action = ["kms:CreateAlias", "kms:DeleteAlias", "kms:UpdateAlias"], Resource = ["arn:aws:kms:ap-northeast-1:123456789012:key/*", "arn:aws:kms:us-east-1:123456789012:key/*"], Condition = { Bool = { "kms:MultiRegion" = "false" }, StringEquals = { "kms:KeyOrigin" = "AWS_KMS", "kms:KeySpec" = "SYMMETRIC_DEFAULT", "kms:KeyUsage" = "ENCRYPT_DECRYPT" } } },
    ])
    error_message = "stg の workload の鍵の alias 操作の2文が、alias 側の公開名の列挙と鍵側の4条件になっていません。"
  }

  assert {
    condition     = jsonencode([for s in jsondecode(aws_iam_policy.workload_read_2.policy).Statement : s if s.Sid == "DescribeLogArchiveKeys"]) == jsonencode([{ Sid = "DescribeLogArchiveKeys", Effect = "Allow", Action = "kms:DescribeKey", Resource = "arn:aws:kms:ap-northeast-1:333333333333:key/*", Condition = { StringEquals = { "kms:RequestAlias" = ["alias/tabp-log-archive-audit", "alias/tabp-log-archive-ops-ledger"] } } }])
    error_message = "stg の log-archive の鍵の DescribeKey が、入力のアカウントと provider の region の key/* と、audit-evidence と記録の鍵の公開名の kms:RequestAlias になっていません。"
  }

  # Logs・alarm の構成物を作らない env には、Resource "*" の Logs の共通の文のほかに Logs・alarm の Allow を置かない（決定13）。
  assert {
    condition = length(flatten([for d in [aws_iam_policy.workload_3.policy, aws_iam_policy.workload_read_2.policy] : [
      for st in jsondecode(d).Statement : st if st.Effect == "Allow" && st.Resource != "*" && anytrue([for a in flatten([try(st.Action, [])]) : startswith(lower(a), "logs:") || startswith(lower(a), "cloudwatch:")])
    ]])) == 0
    error_message = "Logs・alarm の構成物を作らない env の workload-3 か workload-read-2 に、Logs・alarm の Allow があります。"
  }

  # CI の policy の読み取りと管理は、その env の CI の policy の完全な ARN の一覧に限る（決定7）。
  assert {
    condition = [
      one([for s in jsondecode(aws_iam_role_policy.this["plan"].policy).Statement : s.Resource if s.Sid == "ReadCiPolicies"]),
      one([for s in jsondecode(aws_iam_role_policy.apply_identity.policy).Statement : s.Resource if s.Sid == "ManageCiPolicies"]),
    ] == [for i in [1, 2] : [for n in ["apply-identity-boundary-read", "apply-identity-manage", "apply-identity-manage-2", "apply-identity-service", "apply-image-registry", "apply-image-registry-read", "apply-image-registry-roles", "apply-image-registry-roles-2", "apply-image-registry-roles-3", "apply-workload", "apply-workload-2", "apply-workload-3", "apply-workload-read", "apply-workload-read-2", "boundary-image-registry", "boundary-ops-notification", "service-backend-boundary", "service-plan-boundary", "service-read", "service-resource-boundary", "service-unlock-boundary"] : "arn:aws:iam::123456789012:policy/tabp-stg-ci-${n}"]]
    error_message = "stg の plan の role の CI の policy の読み取りと apply-identity の role の管理が、その env の CI の policy の完全な ARN の一覧になっていません。"
  }
}

run "image_registry_in_prd" {
  command = apply

  # apply-identity が自分の role に付けてよい policy に、image-registry の論理名ごとの boundary の書き込みと読み取りの置き場の
  # 2つを先に許す（決定21）。付与先は apply-identity の role だけ。
  assert {
    condition = [for st in jsondecode(aws_iam_role_policy.apply_identity.policy).Statement : [st.Resource, st.Condition] if st.Sid == "AttachApplyIdentityPolicies"] == [[
      "arn:aws:iam::123456789012:role/${var.name_prefix}-ci-apply-identity",
      { ArnEquals = { "iam:PolicyARN" = [for n in concat(["apply-identity-manage"], var.provision_service ? ["apply-identity-service"] : [], var.env == "sandbox" ? ["apply-identity-manage-3"] : [], var.provision_service ? ["service-read"] : [], ["apply-identity-manage-2", "apply-identity-boundary-read"]) : "arn:aws:iam::123456789012:policy/${var.name_prefix}-ci-${n}"] } },
    ]]
    error_message = "apply-identity が自分の role に付けてよい policy が、manage と払い出しの policy と、検証の role への付与の置き場（manage-3）と、image-registry の論理名ごとの boundary の書き込みと読み取りの置き場に限られていません。"
  }

  # 共有の Deny を、決定5 から定めた期待値と照合する。apply の role と各 boundary の双方に過不足なくあること。
  assert {
    condition = alltrue([
      for got in concat(
        # apply の role は、宣言（conftest/plan/decl.json）の apply の role だけの Deny を除く。
        [concat(
          [for st in jsondecode(aws_iam_role_policy.this["apply"].policy).Statement : jsonencode(st) if st.Effect == "Deny" && !contains(keys(st), "Sid")],
          [
            for st in [for x in jsondecode(aws_iam_role_policy.this["apply"].policy).Statement : x if contains(keys(x), "Sid")] : jsonencode(st)
            if st.Effect == "Deny" && !contains(concat(jsondecode(file("../../../../conftest/plan/decl.json")).policy_plan.deployment_identity.workload.apply_only_denies, lookup(jsondecode(file("../../../../conftest/plan/decl.json")).policy_plan.deployment_identity.workload.env_only_apply_denies, var.env, [])), st.Sid)
          ],
        )],
        # boundary は、すべての Deny。
        [for b in values(aws_iam_policy.boundary) : [for st in jsondecode(b.policy).Statement : jsonencode(st) if st.Effect == "Deny"]],
        ) : sort(got) == sort([for st in [
          {
            Effect = "Deny"
            Action = "*"
            Resource = [
              "arn:aws:iam::123456789012:role/${var.name_prefix}-ci-*",
              "arn:aws:iam::123456789012:policy/${var.name_prefix}-ci-*",
              aws_iam_openid_connect_provider.github.arn,
              "${var.state_bucket_arn}/identity/terraform.tfstate",
              "${var.state_bucket_arn}/identity/terraform.tfstate.tflock",
              var.plan_output_bucket_arn,
              "${var.plan_output_bucket_arn}/*",
              var.apply_output_bucket_arn,
              "arn:aws:iam::123456789012:group/break-glass/*",
              "arn:aws:iam::123456789012:role/break-glass/*",
              "arn:aws:iam::123456789012:user/break-glass/*",
            ]
          },
          { Effect = "Deny", NotAction = ["s3:GetEncryptionConfiguration", "s3:ListBucket"], Resource = var.state_bucket_arn },
          { Effect = "Deny", Action = "s3:DeleteObjectVersion", Resource = "${var.state_bucket_arn}/*" },
          { Effect = "Deny", NotAction = ["s3:PutObject"], Resource = "${var.apply_output_bucket_arn}/*" },
          { Effect = "Deny", Action = var.expected_state_key_admin_actions, Resource = [var.state_key_arn, var.output_key_arn] },
          { Effect = "Deny", Action = var.expected_member_governance_actions, Resource = "*" },
          # 払い出した3つの Bucket とその object（払い出す env だけ）。
          { Effect = "Deny", Action = "*", Resource = concat(flatten([for k in ["tfstate", "tfplan", "tfapply"] : ["arn:aws:s3:::tabp-svc-${var.env}-${k}-123456789012-ap-northeast-1-an", "arn:aws:s3:::tabp-svc-${var.env}-${k}-123456789012-ap-northeast-1-an/*"]]), ["arn:aws:ssm:ap-northeast-1:123456789012:parameter/tabp/deployment-identity/service-contract"]) },
      ] : jsonencode(st)])
    ])
    error_message = "prd の apply の role か boundary の共有の Deny が、決定5 から定めた期待値（7文、Sid なし、重複なし）と一致しません。"
  }

  # 共有の Deny の照合で除く apply の role だけの Deny は、Sid が重複せず、boundary の削除と lockout の迂回の文が期待値どおりである。
  assert {
    condition = (
      length([for st in [for x in jsondecode(aws_iam_role_policy.this["apply"].policy).Statement : x if contains(keys(x), "Sid")] : st.Sid]) == length(distinct([for st in [for x in jsondecode(aws_iam_role_policy.this["apply"].policy).Statement : x if contains(keys(x), "Sid")] : st.Sid])) &&
      [for st in [for x in jsondecode(aws_iam_role_policy.this["apply"].policy).Statement : x if contains(keys(x), "Sid")] : st if contains(["DenyBoundaryRemoval", "DenyLockoutSafetyBypass"], st.Sid)] == [
        { Sid = "DenyBoundaryRemoval", Effect = "Deny", Action = "iam:DeleteRolePermissionsBoundary", Resource = "*" },
        { Sid = "DenyLockoutSafetyBypass", Effect = "Deny", Action = ["kms:CreateKey", "kms:PutKeyPolicy"], Resource = "*", Condition = { Bool = { "kms:BypassPolicyLockoutSafetyCheck" = "true" } } },
      ]
    )
    error_message = "prd の apply の role の Sid が重複しているか、boundary の削除か lockout の迂回の Deny が期待値と違います。"
  }

  variables {
    name_prefix                  = "tabp-prd"
    env                          = "prd"
    image_registry_repositories  = ["app"]
    provision_service            = true
    service                      = { github = { owner = "acme", owner_id = "182787471", repository = "service", repository_id = "1494671082" }, bucket_names = { state = "tabp-svc-prd-tfstate-123456789012-ap-northeast-1-an", plan = "tabp-svc-prd-tfplan-123456789012-ap-northeast-1-an", apply = "tabp-svc-prd-tfapply-123456789012-ap-northeast-1-an" }, key_alias_names = { state = "alias/tabp-svc-prd-tfstate", output = "alias/tabp-svc-prd-tfoutput" }, contract_version = "1", state_keys = ["service/terraform.tfstate"], registry_project = "acmesvc" }
    service_state_key_arn        = "arn:aws:kms:ap-northeast-1:123456789012:key/1234abcd-12ab-34cd-56ef-1234567890ab"
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
    break_glass_arns             = ["arn:aws:iam::123456789012:role/break-glass/tabp-break-glass"]
    log_archive_account_id       = "333333333333"
  }

  assert {
    condition = alltrue([
      for d in concat(
        [for p in [aws_iam_policy.manage, aws_iam_policy.workload, aws_iam_policy.workload_2, aws_iam_policy.workload_3, aws_iam_policy.workload_read, aws_iam_policy.workload_read_2] : p.policy],
        aws_iam_policy.governance[*].policy, aws_iam_policy.governance_2[*].policy, aws_iam_policy.governance_3[*].policy, aws_iam_policy.governance_4[*].policy,
        aws_iam_policy.governance_read[*].policy, aws_iam_policy.governance_read_2[*].policy, aws_iam_policy.governance_read_3[*].policy, aws_iam_policy.members[*].policy,
        aws_iam_policy.audit_evidence[*].policy, aws_iam_policy.audit_evidence_read[*].policy, aws_iam_policy.audit_evidence_2[*].policy, aws_iam_policy.audit_evidence_read_2[*].policy, aws_iam_policy.image_registry[*].policy, aws_iam_policy.image_registry_read[*].policy, [for p in values(aws_iam_policy.image_registry_roles) : p.policy], aws_iam_policy.manage_2[*].policy, aws_iam_policy.boundary_read[*].policy, aws_iam_policy.integration_boundary[*].policy,
        [for p in values(aws_iam_policy.replica) : p.policy], [for p in values(aws_iam_policy.boundary) : p.policy],
        [for r in values(aws_iam_role_policy.this) : r.policy], [aws_iam_role_policy.apply_identity.policy],
      ) : alltrue([for st in jsondecode(d).Statement : alltrue([for a in flatten([try(st.Action, []), try(st.NotAction, [])]) : !startswith(lower(a), "events:") && !startswith(lower(a), "sqs:")]) && alltrue([for a in flatten([try(st.Action, []), try(st.NotAction, [])]) : !strcontains(lower(a), "aggregat")]) && alltrue([for r in flatten([try(st.Resource, []), try(st.NotResource, [])]) : !strcontains(lower(r), ":config-aggregator/") && !strcontains(lower(r), "-sec-config-org")])])
    ]) && length(aws_iam_policy.security_tooling) + length(aws_iam_policy.security_tooling_read) == 0
    error_message = "security でない env で、security-tooling の policy が在るか、events か sqs の Action か、aggregator か Config が引き受ける role を指す文が、どれかの policy に在ります（finding の通知と aggregator の権限は security にだけ置く）。"
  }

  # 組織の analyzer の権限は security にだけ置く。
  assert {
    condition = alltrue([
      for d in concat(
        [for p in [aws_iam_policy.manage, aws_iam_policy.workload, aws_iam_policy.workload_2, aws_iam_policy.workload_3, aws_iam_policy.workload_read, aws_iam_policy.workload_read_2] : p.policy],
        aws_iam_policy.governance[*].policy, aws_iam_policy.governance_2[*].policy, aws_iam_policy.governance_3[*].policy, aws_iam_policy.governance_4[*].policy,
        aws_iam_policy.governance_read[*].policy, aws_iam_policy.governance_read_2[*].policy, aws_iam_policy.governance_read_3[*].policy, aws_iam_policy.members[*].policy,
        aws_iam_policy.audit_evidence[*].policy, aws_iam_policy.audit_evidence_read[*].policy, aws_iam_policy.audit_evidence_2[*].policy, aws_iam_policy.audit_evidence_read_2[*].policy, aws_iam_policy.image_registry[*].policy, aws_iam_policy.image_registry_read[*].policy, [for p in values(aws_iam_policy.image_registry_roles) : p.policy], aws_iam_policy.manage_2[*].policy, aws_iam_policy.boundary_read[*].policy, aws_iam_policy.integration_boundary[*].policy,
        [for p in values(aws_iam_policy.replica) : p.policy], [for p in values(aws_iam_policy.boundary) : p.policy],
        [for r in values(aws_iam_role_policy.this) : r.policy], [aws_iam_role_policy.apply_identity.policy],
      ) : !strcontains(d, "organization-external")
    ])
    error_message = "security でない env の policy に、組織の analyzer の ARN があります（組織の analyzer の権限は security にだけ置く）。"
  }

  assert {
    condition = [
      aws_iam_policy.image_registry[*].name,
      aws_iam_policy.image_registry_read[*].name,
      keys(aws_iam_policy.boundary),
      length(aws_iam_role_policy_attachment.image_registry) + length(aws_iam_role_policy_attachment.image_registry_read) + length(aws_iam_role_policy_attachment.plan_image_registry_read),
      [for st in concat(jsondecode(aws_iam_policy.image_registry[0].policy).Statement, [for x in jsondecode(aws_iam_policy.workload_3.policy).Statement : x if try(x.Sid, "") == "ListImageRegistryRoleInstanceProfiles"]) : st.Resource],
      [for st in concat(jsondecode(aws_iam_policy.image_registry_read[0].policy).Statement, [for x in jsondecode(aws_iam_policy.workload_read_2.policy).Statement : x if try(x.Sid, "") == "ReadImageRegistryRoles"]) : st.Resource],
      [for st in jsondecode(aws_iam_policy.boundary["image-registry"].policy).Statement : jsonencode(st) if(st.Effect == "Allow" && contains(flatten([try(st.Action, [])]), "ecr:PutImage"))],
    ] == [["tabp-prd-ci-apply-image-registry"], ["tabp-prd-ci-apply-image-registry-read"], ["image-registry", "image-registry-app", "ops-notification"], 3, [["arn:aws:ecr:ap-northeast-1:123456789012:repository/tabp-prd/app"], ["arn:aws:iam::123456789012:role/tabp-prd-ecr-publish-app"]], [["arn:aws:ecr:ap-northeast-1:123456789012:repository/tabp-prd/app"], ["arn:aws:iam::123456789012:role/tabp-prd-ecr-publish-app"]], [jsonencode({ Sid = "PublishServiceRegistry", Effect = "Allow", Action = ["ecr:BatchCheckLayerAvailability", "ecr:BatchGetImage", "ecr:CompleteLayerUpload", "ecr:DescribeImageScanFindings", "ecr:DescribeImages", "ecr:InitiateLayerUpload", "ecr:PutImage", "ecr:UploadLayerPart"], Resource = "arn:aws:ecr:ap-northeast-1:123456789012:repository/acmesvc-prd/*", Condition = { ArnLike = { "aws:PrincipalArn" = "arn:aws:iam::123456789012:role/acmesvc-prd-ecr-publish-*" } } })]]
    error_message = "prd に、image-registry の2つの policy と、払い出し専用の boundary と論理名 app の boundary と、3つの付与が無いか、管理・読み取りの policy の Resource が prd の論理名の repository と push の role になっていないか、払い出し専用の boundary の push の語彙が、払い出しの repository を払い出しの push の role に限った文だけになっていません。"
  }

  # role に実際に付く managed policy のすべてを、走査する customer managed policy の集合が名前で覆う（漏れた policy は下の数えに入らない）。
  assert {
    condition = alltrue([
      for r, a in aws_iam_role_policy_attachments_exclusive.this :
      toset([for arn in a.policy_arns : regex("[^/]+$", arn)]) == toset([for p in flatten([
        aws_iam_policy.governance, aws_iam_policy.governance_2, aws_iam_policy.governance_5, aws_iam_policy.governance_6, aws_iam_policy.governance_read, aws_iam_policy.governance_read_2, aws_iam_policy.governance_read_3,
        aws_iam_policy.governance_3, aws_iam_policy.governance_4, aws_iam_policy.members, [aws_iam_policy.manage], [aws_iam_policy.workload], [aws_iam_policy.workload_read],
        [aws_iam_policy.workload_2], [aws_iam_policy.workload_read_2], [aws_iam_policy.workload_3], aws_iam_policy.security_tooling, aws_iam_policy.security_tooling_read,
        aws_iam_policy.audit_evidence, aws_iam_policy.audit_evidence_read, aws_iam_policy.audit_evidence_2, aws_iam_policy.audit_evidence_read_2, aws_iam_policy.image_registry, aws_iam_policy.image_registry_read, values(aws_iam_policy.image_registry_roles), aws_iam_policy.manage_2, aws_iam_policy.boundary_read, values(aws_iam_policy.boundary), aws_iam_policy.integration_boundary,
        values(aws_iam_policy.replica), aws_iam_policy.service_read, aws_iam_policy.service_manage, aws_iam_policy.manage_3,
      ]) : p.name if contains([for arn in a.policy_arns : regex("[^/]+$", arn)], p.name)])
    ])
    error_message = "image_registry_in_prd: role に付く managed policy のどれかが、GuardDuty の SLR の文を数える policy の集合に無く、走査から漏れます。"
  }

  # GuardDuty の SLR を名指す文を、role ごとに inline policy と実際に付く managed policy のすべてから数える（deployment-identity/ADR-0201 決定3）。
  assert {
    condition = jsonencode({
      for r, a in aws_iam_role_policy_attachments_exclusive.this : r => sort(flatten([
        for d in concat([r == "apply_identity" ? aws_iam_role_policy.apply_identity.policy : aws_iam_role_policy.this[r].policy], [for p in flatten([
          aws_iam_policy.governance, aws_iam_policy.governance_2, aws_iam_policy.governance_5, aws_iam_policy.governance_6, aws_iam_policy.governance_read, aws_iam_policy.governance_read_2, aws_iam_policy.governance_read_3,
          aws_iam_policy.governance_3, aws_iam_policy.governance_4, aws_iam_policy.members, [aws_iam_policy.manage], [aws_iam_policy.workload], [aws_iam_policy.workload_read],
          [aws_iam_policy.workload_2], [aws_iam_policy.workload_read_2], [aws_iam_policy.workload_3], aws_iam_policy.security_tooling, aws_iam_policy.security_tooling_read,
          aws_iam_policy.audit_evidence, aws_iam_policy.audit_evidence_read, aws_iam_policy.audit_evidence_2, aws_iam_policy.audit_evidence_read_2, aws_iam_policy.image_registry, aws_iam_policy.image_registry_read, values(aws_iam_policy.image_registry_roles), aws_iam_policy.manage_2, aws_iam_policy.boundary_read, values(aws_iam_policy.boundary), aws_iam_policy.integration_boundary,
          values(aws_iam_policy.replica), aws_iam_policy.service_read, aws_iam_policy.service_manage,
          ]) : p.policy if contains([for arn in a.policy_arns : regex("[^/]+$", arn)], p.name)]) : [
          for st in jsondecode(d).Statement : "${try(st.Sid, "")}=${join(",", flatten([try(st.Action, [])]))}"
          if anytrue([for x in flatten([try(st.Resource, [])]) : strcontains(x, "AWSServiceRoleForAmazonGuardDuty")])
        ]
      ]))
    }) == jsonencode({ for r in keys(aws_iam_role_policy_attachments_exclusive.this) : r => lookup(tomap({}), r, []) })
    error_message = "image_registry_in_prd: GuardDuty の SLR を名指す文が、role ごとの期待と違います。"
  }

  # workload の鍵の alias 操作は、alias 側を env の usecase の公開名の完全な ARN に、鍵側を4条件に限る（deployment-identity/ADR-0201 決定13）。
  assert {
    condition = jsonencode([for s in jsondecode(aws_iam_policy.workload.policy).Statement : s if contains(["ManageWorkloadKeyAliases", "ManageWorkloadKeyAliasTargets"], s.Sid)]) == jsonencode([
      { Sid = "ManageWorkloadKeyAliases", Effect = "Allow", Action = ["kms:CreateAlias", "kms:DeleteAlias", "kms:UpdateAlias"], Resource = ["arn:aws:kms:ap-northeast-1:123456789012:alias/tabp-prd-ops-notification", "arn:aws:kms:ap-northeast-1:123456789012:alias/tabp-prd-ecr", "arn:aws:kms:us-east-1:123456789012:alias/tabp-prd-ops-notification-us-east-1"] },
      { Sid = "ManageWorkloadKeyAliasTargets", Effect = "Allow", Action = ["kms:CreateAlias", "kms:DeleteAlias", "kms:UpdateAlias"], Resource = ["arn:aws:kms:ap-northeast-1:123456789012:key/*", "arn:aws:kms:us-east-1:123456789012:key/*"], Condition = { Bool = { "kms:MultiRegion" = "false" }, StringEquals = { "kms:KeyOrigin" = "AWS_KMS", "kms:KeySpec" = "SYMMETRIC_DEFAULT", "kms:KeyUsage" = "ENCRYPT_DECRYPT" } } },
    ])
    error_message = "prd の workload の鍵の alias 操作の2文が、alias 側の公開名の列挙と鍵側の4条件になっていません。"
  }

  assert {
    condition     = jsonencode([for s in jsondecode(aws_iam_policy.workload_read_2.policy).Statement : s if s.Sid == "DescribeLogArchiveKeys"]) == jsonencode([{ Sid = "DescribeLogArchiveKeys", Effect = "Allow", Action = "kms:DescribeKey", Resource = "arn:aws:kms:ap-northeast-1:333333333333:key/*", Condition = { StringEquals = { "kms:RequestAlias" = ["alias/tabp-log-archive-audit", "alias/tabp-log-archive-ops-ledger"] } } }])
    error_message = "prd の log-archive の鍵の DescribeKey が、入力のアカウントと provider の region の key/* と、audit-evidence と記録の鍵の公開名の kms:RequestAlias になっていません。"
  }

  # CI の policy の読み取りと管理は、その env の CI の policy の完全な ARN の一覧に限る（決定7）。
  assert {
    condition = [
      one([for s in jsondecode(aws_iam_role_policy.this["plan"].policy).Statement : s.Resource if s.Sid == "ReadCiPolicies"]),
      one([for s in jsondecode(aws_iam_role_policy.apply_identity.policy).Statement : s.Resource if s.Sid == "ManageCiPolicies"]),
    ] == [for i in [1, 2] : [for n in ["apply-identity-boundary-read", "apply-identity-manage", "apply-identity-manage-2", "apply-identity-service", "apply-image-registry", "apply-image-registry-read", "apply-image-registry-roles", "apply-image-registry-roles-2", "apply-image-registry-roles-3", "apply-workload", "apply-workload-2", "apply-workload-3", "apply-workload-read", "apply-workload-read-2", "boundary-image-registry", "boundary-ops-notification", "service-backend-boundary", "service-plan-boundary", "service-read", "service-resource-boundary", "service-unlock-boundary"] : "arn:aws:iam::123456789012:policy/tabp-prd-ci-${n}"]]
    error_message = "prd の plan の role の CI の policy の読み取りと apply-identity の role の管理が、その env の CI の policy の完全な ARN の一覧になっていません。"
  }
}

run "image_registry_in_sandbox" {
  command = apply

  # apply-identity が自分の role に付けてよい policy に、image-registry の論理名ごとの boundary の書き込みと読み取りの置き場の
  # 2つを先に許す（決定21）。付与先は apply-identity の role だけ。
  assert {
    condition = [for st in jsondecode(aws_iam_role_policy.apply_identity.policy).Statement : [st.Resource, st.Condition] if st.Sid == "AttachApplyIdentityPolicies"] == [[
      "arn:aws:iam::123456789012:role/${var.name_prefix}-ci-apply-identity",
      { ArnEquals = { "iam:PolicyARN" = [for n in concat(["apply-identity-manage"], var.provision_service ? ["apply-identity-service"] : [], var.env == "sandbox" ? ["apply-identity-manage-3"] : [], var.provision_service ? ["service-read"] : [], ["apply-identity-manage-2", "apply-identity-boundary-read"]) : "arn:aws:iam::123456789012:policy/${var.name_prefix}-ci-${n}"] } },
    ]]
    error_message = "apply-identity が自分の role に付けてよい policy が、manage と払い出しの policy と、検証の role への付与の置き場（manage-3）と、image-registry の論理名ごとの boundary の書き込みと読み取りの置き場に限られていません。"
  }


  assert {
    condition = [for st in jsondecode(aws_iam_role_policy.apply_identity.policy).Statement : st if contains(["ManageCiRoles", "ReadCiRoles"], st.Sid)] == [{
      Sid      = "ManageCiRoles"
      Effect   = "Allow"
      Action   = ["iam:CreateRole", "iam:DeleteRole", "iam:DeleteRolePolicy", "iam:DetachRolePolicy", "iam:GetRole", "iam:GetRolePolicy", "iam:ListAttachedRolePolicies", "iam:ListInstanceProfilesForRole", "iam:ListRolePolicies", "iam:ListRoleTags", "iam:PutRolePolicy", "iam:UpdateAssumeRolePolicy", "iam:UpdateRole", "iam:UpdateRoleDescription"]
      Resource = [for r in ["apply", "apply-identity", "cleanup", "integration", "integration-config", "ops-apply", "ops-plan", "ops-verify", "plan", "unlock", "unlock-identity"] : "arn:aws:iam::123456789012:role/tabp-sandbox-ci-${r}"]
      }] && [for st in jsondecode(aws_iam_role_policy.this["plan"].policy).Statement : st if st.Sid == "ReadCiRoles"] == [{
      Sid      = "ReadCiRoles"
      Effect   = "Allow"
      Action   = ["iam:GetRole", "iam:GetRolePolicy", "iam:ListAttachedRolePolicies", "iam:ListRolePolicies", "iam:ListRoleTags"]
      Resource = [for r in ["apply", "apply-identity", "cleanup", "integration", "integration-config", "ops-apply", "ops-plan", "ops-verify", "plan", "unlock", "unlock-identity"] : "arn:aws:iam::123456789012:role/tabp-sandbox-ci-${r}"]
    }]
    error_message = "sandbox の apply-identity の role の CI の role の管理が、読み取りと書き込みの Action の和を11の role の完全な ARN に持つ1文になっていないか、plan の role の読み取りの文が変わっています。"
  }
  variables {
    name_prefix                  = "tabp-sandbox"
    env                          = "sandbox"
    image_registry_repositories  = ["app"]
    provision_service            = true
    service                      = { github = { owner = "acme", owner_id = "182787471", repository = "service", repository_id = "1494671082" }, bucket_names = { state = "tabp-svc-sandbox-tfstate-123456789012-ap-northeast-1-an", plan = "tabp-svc-sandbox-tfplan-123456789012-ap-northeast-1-an", apply = "tabp-svc-sandbox-tfapply-123456789012-ap-northeast-1-an" }, key_alias_names = { state = "alias/tabp-svc-sandbox-tfstate", output = "alias/tabp-svc-sandbox-tfoutput" }, contract_version = "1", state_keys = ["service/terraform.tfstate"], registry_project = "acmesvc" }
    service_state_key_arn        = "arn:aws:kms:ap-northeast-1:123456789012:key/1234abcd-12ab-34cd-56ef-1234567890ab"
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
    break_glass_arns             = ["arn:aws:iam::123456789012:role/break-glass/tabp-break-glass"]
    log_archive_account_id       = "333333333333"
  }

  # 共有の Deny を、決定5 から定めた期待値と照合する。apply の role と各 boundary の双方に過不足なくあること。
  assert {
    condition = alltrue([
      for got in concat(
        # apply の role は、宣言（conftest/plan/decl.json）の apply の role だけの Deny を除く。
        [concat(
          [for st in jsondecode(aws_iam_role_policy.this["apply"].policy).Statement : jsonencode(st) if st.Effect == "Deny" && !contains(keys(st), "Sid")],
          [
            for st in [for x in jsondecode(aws_iam_role_policy.this["apply"].policy).Statement : x if contains(keys(x), "Sid")] : jsonencode(st)
            if st.Effect == "Deny" && !contains(concat(jsondecode(file("../../../../conftest/plan/decl.json")).policy_plan.deployment_identity.workload.apply_only_denies, lookup(jsondecode(file("../../../../conftest/plan/decl.json")).policy_plan.deployment_identity.workload.env_only_apply_denies, var.env, [])), st.Sid)
          ],
        )],
        # boundary は、すべての Deny。
        [for b in values(aws_iam_policy.boundary) : [for st in jsondecode(b.policy).Statement : jsonencode(st) if st.Effect == "Deny"]],
        ) : sort(got) == sort([for st in [
          {
            Effect = "Deny"
            Action = "*"
            Resource = [
              "arn:aws:iam::123456789012:role/${var.name_prefix}-ci-*",
              "arn:aws:iam::123456789012:policy/${var.name_prefix}-ci-*",
              aws_iam_openid_connect_provider.github.arn,
              "${var.state_bucket_arn}/identity/terraform.tfstate",
              "${var.state_bucket_arn}/identity/terraform.tfstate.tflock",
              var.plan_output_bucket_arn,
              "${var.plan_output_bucket_arn}/*",
              var.apply_output_bucket_arn,
              "arn:aws:iam::123456789012:group/break-glass/*",
              "arn:aws:iam::123456789012:role/break-glass/*",
              "arn:aws:iam::123456789012:user/break-glass/*",
            ]
          },
          { Effect = "Deny", NotAction = ["s3:GetEncryptionConfiguration", "s3:ListBucket"], Resource = var.state_bucket_arn },
          { Effect = "Deny", Action = "s3:DeleteObjectVersion", Resource = "${var.state_bucket_arn}/*" },
          { Effect = "Deny", NotAction = ["s3:PutObject"], Resource = "${var.apply_output_bucket_arn}/*" },
          { Effect = "Deny", Action = var.expected_state_key_admin_actions, Resource = [var.state_key_arn, var.output_key_arn] },
          { Effect = "Deny", Action = var.expected_member_governance_actions, Resource = "*" },
          # 払い出した3つの Bucket とその object（払い出す env だけ）。
          { Effect = "Deny", Action = "*", Resource = concat(flatten([for k in ["tfstate", "tfplan", "tfapply"] : ["arn:aws:s3:::tabp-svc-${var.env}-${k}-123456789012-ap-northeast-1-an", "arn:aws:s3:::tabp-svc-${var.env}-${k}-123456789012-ap-northeast-1-an/*"]]), ["arn:aws:ssm:ap-northeast-1:123456789012:parameter/tabp/deployment-identity/service-contract"]) },
      ] : jsonencode(st)])
    ])
    error_message = "sandbox の apply の role か boundary の共有の Deny が、決定5 から定めた期待値（7文、Sid なし、重複なし）と一致しません。"
  }

  # 共有の Deny の照合で除く apply の role だけの Deny は、Sid が重複せず、boundary の削除と lockout の迂回の文が期待値どおりである。
  assert {
    condition = (
      length([for st in [for x in jsondecode(aws_iam_role_policy.this["apply"].policy).Statement : x if contains(keys(x), "Sid")] : st.Sid]) == length(distinct([for st in [for x in jsondecode(aws_iam_role_policy.this["apply"].policy).Statement : x if contains(keys(x), "Sid")] : st.Sid])) &&
      [for st in [for x in jsondecode(aws_iam_role_policy.this["apply"].policy).Statement : x if contains(keys(x), "Sid")] : st if contains(["DenyBoundaryRemoval", "DenyLockoutSafetyBypass"], st.Sid)] == [
        { Sid = "DenyBoundaryRemoval", Effect = "Deny", Action = "iam:DeleteRolePermissionsBoundary", Resource = "*" },
        { Sid = "DenyLockoutSafetyBypass", Effect = "Deny", Action = ["kms:CreateKey", "kms:PutKeyPolicy"], Resource = "*", Condition = { Bool = { "kms:BypassPolicyLockoutSafetyCheck" = "true" } } },
      ]
    )
    error_message = "sandbox の apply の role の Sid が重複しているか、boundary の削除か lockout の迂回の Deny が期待値と違います。"
  }

  assert {
    condition = [
      aws_iam_policy.image_registry[*].name,
      aws_iam_policy.image_registry_read[*].name,
      keys(aws_iam_policy.boundary),
      length(aws_iam_role_policy_attachment.image_registry) + length(aws_iam_role_policy_attachment.image_registry_read) + length(aws_iam_role_policy_attachment.plan_image_registry_read),
      [for st in concat(jsondecode(aws_iam_policy.image_registry[0].policy).Statement, [for x in jsondecode(aws_iam_policy.workload_3.policy).Statement : x if try(x.Sid, "") == "ListImageRegistryRoleInstanceProfiles"]) : st.Resource],
      [for st in concat(jsondecode(aws_iam_policy.image_registry_read[0].policy).Statement, [for x in jsondecode(aws_iam_policy.workload_read_2.policy).Statement : x if try(x.Sid, "") == "ReadImageRegistryRoles"]) : st.Resource],
      [for st in jsondecode(aws_iam_policy.boundary["image-registry"].policy).Statement : jsonencode(st) if(st.Effect == "Allow" && contains(flatten([try(st.Action, [])]), "ecr:PutImage"))],
    ] == [["tabp-sandbox-ci-apply-image-registry"], ["tabp-sandbox-ci-apply-image-registry-read"], ["image-registry", "image-registry-app", "ops-notification"], 3, [["arn:aws:ecr:ap-northeast-1:123456789012:repository/tabp-sandbox/app"], ["arn:aws:iam::123456789012:role/tabp-sandbox-ecr-publish-app"]], [["arn:aws:ecr:ap-northeast-1:123456789012:repository/tabp-sandbox/app"], ["arn:aws:iam::123456789012:role/tabp-sandbox-ecr-publish-app"]], [jsonencode({ Sid = "PublishServiceRegistry", Effect = "Allow", Action = ["ecr:BatchCheckLayerAvailability", "ecr:BatchGetImage", "ecr:CompleteLayerUpload", "ecr:DescribeImageScanFindings", "ecr:DescribeImages", "ecr:InitiateLayerUpload", "ecr:PutImage", "ecr:UploadLayerPart"], Resource = "arn:aws:ecr:ap-northeast-1:123456789012:repository/acmesvc-sandbox/*", Condition = { ArnLike = { "aws:PrincipalArn" = "arn:aws:iam::123456789012:role/acmesvc-sandbox-ecr-publish-*" } } })]]
    error_message = "sandbox に、image-registry の2つの policy と、払い出し専用の boundary と論理名 app の boundary と、3つの付与が無いか、管理・読み取りの policy の Resource が sandbox の論理名の repository と push の role になっていないか、払い出し専用の boundary の push の語彙が、払い出しの repository を払い出しの push の role に限った文だけになっていません。"
  }

  # role に実際に付く managed policy のすべてを、走査する customer managed policy の集合が名前で覆う（漏れた policy は下の数えに入らない）。
  assert {
    condition = alltrue([
      for r, a in aws_iam_role_policy_attachments_exclusive.this :
      toset([for arn in a.policy_arns : regex("[^/]+$", arn)]) == toset([for p in flatten([
        aws_iam_policy.governance, aws_iam_policy.governance_2, aws_iam_policy.governance_5, aws_iam_policy.governance_6, aws_iam_policy.governance_read, aws_iam_policy.governance_read_2, aws_iam_policy.governance_read_3,
        aws_iam_policy.governance_3, aws_iam_policy.governance_4, aws_iam_policy.members, [aws_iam_policy.manage], [aws_iam_policy.workload], [aws_iam_policy.workload_read],
        [aws_iam_policy.workload_2], [aws_iam_policy.workload_read_2], [aws_iam_policy.workload_3], aws_iam_policy.security_tooling, aws_iam_policy.security_tooling_read,
        aws_iam_policy.audit_evidence, aws_iam_policy.audit_evidence_read, aws_iam_policy.audit_evidence_2, aws_iam_policy.audit_evidence_read_2, aws_iam_policy.image_registry, aws_iam_policy.image_registry_read, values(aws_iam_policy.image_registry_roles), aws_iam_policy.manage_2, aws_iam_policy.boundary_read, values(aws_iam_policy.boundary), aws_iam_policy.integration_boundary,
        values(aws_iam_policy.replica), aws_iam_policy.service_read, aws_iam_policy.service_manage, aws_iam_policy.manage_3,
      ]) : p.name if contains([for arn in a.policy_arns : regex("[^/]+$", arn)], p.name)])
    ])
    error_message = "image_registry_in_sandbox: role に付く managed policy のどれかが、GuardDuty の SLR の文を数える policy の集合に無く、走査から漏れます。"
  }

  # GuardDuty の SLR を名指す文を、role ごとに inline policy と実際に付く managed policy のすべてから数える（deployment-identity/ADR-0201 決定3）。
  assert {
    condition = jsonencode({
      for r, a in aws_iam_role_policy_attachments_exclusive.this : r => sort(flatten([
        for d in concat([r == "apply_identity" ? aws_iam_role_policy.apply_identity.policy : aws_iam_role_policy.this[r].policy], [for p in flatten([
          aws_iam_policy.governance, aws_iam_policy.governance_2, aws_iam_policy.governance_5, aws_iam_policy.governance_6, aws_iam_policy.governance_read, aws_iam_policy.governance_read_2, aws_iam_policy.governance_read_3,
          aws_iam_policy.governance_3, aws_iam_policy.governance_4, aws_iam_policy.members, [aws_iam_policy.manage], [aws_iam_policy.workload], [aws_iam_policy.workload_read],
          [aws_iam_policy.workload_2], [aws_iam_policy.workload_read_2], [aws_iam_policy.workload_3], aws_iam_policy.security_tooling, aws_iam_policy.security_tooling_read,
          aws_iam_policy.audit_evidence, aws_iam_policy.audit_evidence_read, aws_iam_policy.audit_evidence_2, aws_iam_policy.audit_evidence_read_2, aws_iam_policy.image_registry, aws_iam_policy.image_registry_read, values(aws_iam_policy.image_registry_roles), aws_iam_policy.manage_2, aws_iam_policy.boundary_read, values(aws_iam_policy.boundary), aws_iam_policy.integration_boundary,
          values(aws_iam_policy.replica), aws_iam_policy.service_read, aws_iam_policy.service_manage,
          ]) : p.policy if contains([for arn in a.policy_arns : regex("[^/]+$", arn)], p.name)]) : [
          for st in jsondecode(d).Statement : "${try(st.Sid, "")}=${join(",", flatten([try(st.Action, [])]))}"
          if anytrue([for x in flatten([try(st.Resource, [])]) : strcontains(x, "AWSServiceRoleForAmazonGuardDuty")])
        ]
      ]))
    }) == jsonencode({ for r in keys(aws_iam_role_policy_attachments_exclusive.this) : r => lookup(tomap({}), r, []) })
    error_message = "image_registry_in_sandbox: GuardDuty の SLR を名指す文が、role ごとの期待と違います。"
  }

  # workload の鍵の alias 操作は、alias 側を env の usecase の公開名の完全な ARN に、鍵側を4条件に限る（deployment-identity/ADR-0201 決定13）。
  assert {
    condition = jsonencode([for s in jsondecode(aws_iam_policy.workload.policy).Statement : s if contains(["ManageWorkloadKeyAliases", "ManageWorkloadKeyAliasTargets"], s.Sid)]) == jsonencode([
      { Sid = "ManageWorkloadKeyAliases", Effect = "Allow", Action = ["kms:CreateAlias", "kms:DeleteAlias", "kms:UpdateAlias"], Resource = ["arn:aws:kms:ap-northeast-1:123456789012:alias/tabp-sandbox-ops-notification", "arn:aws:kms:ap-northeast-1:123456789012:alias/tabp-sandbox-ecr", "arn:aws:kms:us-east-1:123456789012:alias/tabp-sandbox-ops-notification-us-east-1"] },
      { Sid = "ManageWorkloadKeyAliasTargets", Effect = "Allow", Action = ["kms:CreateAlias", "kms:DeleteAlias", "kms:UpdateAlias"], Resource = ["arn:aws:kms:ap-northeast-1:123456789012:key/*", "arn:aws:kms:us-east-1:123456789012:key/*"], Condition = { Bool = { "kms:MultiRegion" = "false" }, StringEquals = { "kms:KeyOrigin" = "AWS_KMS", "kms:KeySpec" = "SYMMETRIC_DEFAULT", "kms:KeyUsage" = "ENCRYPT_DECRYPT" } } },
    ])
    error_message = "sandbox の workload の鍵の alias 操作の2文が、alias 側の公開名の列挙と鍵側の4条件になっていません。"
  }

  assert {
    condition     = jsonencode([for s in jsondecode(aws_iam_policy.workload_read_2.policy).Statement : s if s.Sid == "DescribeLogArchiveKeys"]) == jsonencode([{ Sid = "DescribeLogArchiveKeys", Effect = "Allow", Action = "kms:DescribeKey", Resource = "arn:aws:kms:ap-northeast-1:333333333333:key/*", Condition = { StringEquals = { "kms:RequestAlias" = ["alias/tabp-log-archive-audit", "alias/tabp-log-archive-ops-ledger"] } } }])
    error_message = "sandbox の log-archive の鍵の DescribeKey が、入力のアカウントと provider の region の key/* と、audit-evidence と記録の鍵の公開名の kms:RequestAlias になっていません。"
  }
}

# S3 の Bucket・CloudWatch Logs（metric filter を含む）・metric alarm の権限（deployment-identity/ADR-0201 決定13・17・18）。Object Lock の既定の保持の
# 書き込みは log-archive だけに置く。
run "storage_permissions_in_log_archive" {
  command = plan

  variables {
    organization = {
      id                       = "o-exampleorg"
      root_arn                 = "arn:aws:organizations::111111111111:root/o-exampleorg/r-ab12"
      management_account_arn   = "arn:aws:organizations::111111111111:account/o-exampleorg/111111111111"
      member_account_arns      = {}
      organizational_unit_arns = {}
      policy_arns              = {}
      policy_types             = []
    }
    name_prefix                  = "tabp-log-archive"
    env                          = "log-archive"
    audit_evidence_sources       = { config_account_ids = ["111111111111", "123456789012", "222222222222", "333333333333", "444444444444", "555555555555"], guardduty_finding_account_ids = ["222222222222", "111111111111", "123456789012", "333333333333", "444444444444", "555555555555", "666666666666"] }
    state_bucket_arn             = "arn:aws:s3:::tabp-log-archive-tfstate-111111111111-ap-northeast-1-an"
    state_key_arn                = "arn:aws:kms:ap-northeast-1:111111111111:key/1234abcd-12ab-34cd-56ef-1234567890ab"
    output_key_arn               = "arn:aws:kms:ap-northeast-1:111111111111:key/5678abcd-12ab-34cd-56ef-1234567890ab"
    plan_output_bucket_arn       = "arn:aws:s3:::tabp-log-archive-tfplan-111111111111-ap-northeast-1-an"
    apply_output_bucket_arn      = "arn:aws:s3:::tabp-log-archive-tfapply-111111111111-ap-northeast-1-an"
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
    break_glass_arns             = ["arn:aws:iam::111111111111:role/break-glass/tabp-break-glass"]
  }

  override_data {
    target = data.aws_caller_identity.current
    values = { account_id = "111111111111" }
  }

  # Logs・alarm の Resource は、audit-evidence の公開名と入力から組んだ provider の region の完全な ARN。delivery の ID だけを
  # pattern にする（決定13）。us-east-1 には置かない。
  assert {
    condition = jsondecode(aws_iam_policy.workload_3.policy).Statement == [
      { Sid = "CreateOpsLedgerBucket", Effect = "Allow", Action = "s3:CreateBucket", Resource = "arn:aws:s3:::tabp-log-archive-ops-ledger-111111111111-ap-northeast-1-an", Condition = { StringEquals = { "s3:x-amz-bucket-namespace" = "account-regional" } } },
      { Sid = "ConfigureOpsLedgerBucket", Effect = "Allow", Action = ["s3:AllowVendedLogDeliveryForResource", "s3:DeleteBucketPolicy", "s3:PutBucketObjectLockConfiguration", "s3:PutBucketOwnershipControls", "s3:PutBucketPolicy", "s3:PutBucketPublicAccessBlock", "s3:PutBucketVersioning", "s3:PutEncryptionConfiguration", "s3:PutLifecycleConfiguration"], Resource = "arn:aws:s3:::tabp-log-archive-ops-ledger-111111111111-ap-northeast-1-an" },
      { Sid = "ManageOpsLedgerKeyAliases", Effect = "Allow", Action = ["kms:CreateAlias", "kms:DeleteAlias", "kms:UpdateAlias"], Resource = ["arn:aws:kms:ap-northeast-1:111111111111:alias/tabp-log-archive-ops-ledger", "arn:aws:kms:ap-northeast-1:111111111111:alias/tabp-log-archive-ops-ledger-access-log"] },
      { Sid = "ManageWorkloadLogGroups", Effect = "Allow", Action = ["logs:AssociateKmsKey", "logs:CreateLogGroup", "logs:DeleteLogGroup", "logs:DeleteRetentionPolicy", "logs:DisassociateKmsKey", "logs:PutLogGroupDeletionProtection", "logs:PutRetentionPolicy"], Resource = ["arn:aws:logs:ap-northeast-1:111111111111:log-group:tabp-log-archive-audit-access-log", "arn:aws:logs:ap-northeast-1:111111111111:log-group:tabp-log-archive-ops-ledger-access-log"] },
      { Sid = "ManageWorkloadLogDeliverySources", Effect = "Allow", Action = ["logs:CreateDelivery", "logs:DeleteDeliverySource", "logs:PutDeliverySource", "logs:UpdateDeliveryConfiguration"], Resource = ["arn:aws:logs:ap-northeast-1:111111111111:delivery-source:tabp-log-archive-audit-access-log", "arn:aws:logs:ap-northeast-1:111111111111:delivery-source:tabp-log-archive-audit-cfg-access-log", "arn:aws:logs:ap-northeast-1:111111111111:delivery-source:tabp-log-archive-audit-gd-access-log", "arn:aws:logs:ap-northeast-1:111111111111:delivery-source:tabp-log-archive-ops-ledger-access-log"] },
      { Sid = "ManageWorkloadLogDeliveryDestinations", Effect = "Allow", Action = ["logs:CreateDelivery", "logs:DeleteDeliveryDestination", "logs:DeleteDeliverySource", "logs:PutDeliveryDestination", "logs:UpdateDeliveryConfiguration"], Resource = ["arn:aws:logs:ap-northeast-1:111111111111:delivery-destination:tabp-log-archive-audit-access-log", "arn:aws:logs:ap-northeast-1:111111111111:delivery-destination:tabp-log-archive-ops-ledger-access-log"] },
      { Sid = "ManageWorkloadLogDeliveryIds", Effect = "Allow", Action = ["logs:CreateDelivery", "logs:DeleteDelivery", "logs:UpdateDeliveryConfiguration"], Resource = ["arn:aws:logs:ap-northeast-1:111111111111:delivery:*"] },
      {
        Sid    = "ManageWorkloadAlarms"
        Effect = "Allow"
        Action = ["cloudwatch:DeleteAlarms", "cloudwatch:PutMetricAlarm"]
        Resource = [
          "arn:aws:cloudwatch:ap-northeast-1:111111111111:alarm:tabp-log-archive-audit-111111111111-ap-northeast-1-an-delivery-stalled",
          "arn:aws:cloudwatch:ap-northeast-1:111111111111:alarm:tabp-log-archive-audit-cfg-replication-delayed",
          "arn:aws:cloudwatch:ap-northeast-1:111111111111:alarm:tabp-log-archive-audit-cfg-replication-failed",
        ]
      },
      { Sid = "PutLogResourcePolicies", Effect = "Allow", Action = "logs:PutResourcePolicy", Resource = "*" },
      { Sid = "DeleteLogResourcePolicies", Effect = "Allow", Action = "logs:DeleteResourcePolicy", Resource = "*" },
      { Sid = "DeleteWorkloadGroupSchedules", Effect = "Allow", Action = "scheduler:DeleteSchedule", Resource = ["arn:aws:scheduler:ap-northeast-1:111111111111:schedule/tabp-log-archive-ops-heartbeat/*", "arn:aws:scheduler:us-east-1:111111111111:schedule/tabp-log-archive-ops-us-east-1/*"] },
    ]
    error_message = "log-archive の workload-3 の文が、ops-ledger の記録の Bucket の作成と設定と2本の鍵の alias の管理と、audit-evidence と ops-ledger の Log Group・配送元・配送先・delivery・alarm の完全な ARN（delivery の ID だけ pattern）の管理と、Log の resource policy の書き込みになっていません。metric filter は置かない。"
  }

  # Log Group の文の Resource は、期待の一覧によらず、末尾に `:*` を付けない `log-group:<名前>` だけである（決定13）。
  assert {
    condition     = length([for st in concat(jsondecode(aws_iam_policy.workload_3.policy).Statement, jsondecode(aws_iam_policy.workload_read_2.policy).Statement) : st if contains(["ManageWorkloadLogGroups", "ManageWorkloadMetricFilters", "ReadWorkloadLogGroups", "DescribeWorkloadMetricFilters"], st.Sid)]) == 2 && alltrue(flatten([for st in concat(jsondecode(aws_iam_policy.workload_3.policy).Statement, jsondecode(aws_iam_policy.workload_read_2.policy).Statement) : [for r in st.Resource : can(regex(":log-group:[^:*]+$", r))] if contains(["ManageWorkloadLogGroups", "ManageWorkloadMetricFilters", "ReadWorkloadLogGroups", "DescribeWorkloadMetricFilters"], st.Sid)]))
    error_message = "log-archive の Log Group の文が2つでないか、Resource に末尾の `:*` か `*` を含む要素があります。"
  }

  assert {
    condition = aws_iam_policy.workload_3.name == "tabp-log-archive-ci-apply-workload-3" && [for s in jsondecode(aws_iam_policy.workload_read_2.policy).Statement : s if !contains(["ReadSecurityContactParameter", "DescribeLogArchiveKeys"], s.Sid)] == [
      { Sid = "ReadWorkloadRoles", Effect = "Allow", Action = ["iam:GetRole", "iam:GetRolePolicy", "iam:ListAttachedRolePolicies", "iam:ListRolePolicies"], Resource = ["arn:aws:iam::111111111111:role/tabp-log-archive-ops-chat", "arn:aws:iam::111111111111:role/tabp-log-archive-ops-heartbeat"] },
      { Sid = "DescribeOrganization", Effect = "Allow", Action = "organizations:DescribeOrganization", Resource = "*" },
      { Sid = "ReadWorkloadLogGroups", Effect = "Allow", Action = "logs:ListTagsForResource", Resource = ["arn:aws:logs:ap-northeast-1:111111111111:log-group:tabp-log-archive-audit-access-log", "arn:aws:logs:ap-northeast-1:111111111111:log-group:tabp-log-archive-ops-ledger-access-log"] },
      { Sid = "ReadWorkloadLogDeliveries", Effect = "Allow", Action = ["logs:GetDeliverySource", "logs:ListTagsForResource"], Resource = ["arn:aws:logs:ap-northeast-1:111111111111:delivery-source:tabp-log-archive-audit-access-log", "arn:aws:logs:ap-northeast-1:111111111111:delivery-source:tabp-log-archive-audit-cfg-access-log", "arn:aws:logs:ap-northeast-1:111111111111:delivery-source:tabp-log-archive-audit-gd-access-log", "arn:aws:logs:ap-northeast-1:111111111111:delivery-source:tabp-log-archive-ops-ledger-access-log"] },
      { Sid = "ReadWorkloadLogDeliveryDestinations", Effect = "Allow", Action = ["logs:GetDeliveryDestination", "logs:ListTagsForResource"], Resource = ["arn:aws:logs:ap-northeast-1:111111111111:delivery-destination:tabp-log-archive-audit-access-log", "arn:aws:logs:ap-northeast-1:111111111111:delivery-destination:tabp-log-archive-ops-ledger-access-log"] },
      { Sid = "ReadWorkloadLogDeliveryIds", Effect = "Allow", Action = ["logs:GetDelivery", "logs:ListTagsForResource"], Resource = ["arn:aws:logs:ap-northeast-1:111111111111:delivery:*"] },
      {
        Sid    = "ReadWorkloadAlarms"
        Effect = "Allow"
        Action = ["cloudwatch:DescribeAlarms", "cloudwatch:ListTagsForResource"]
        Resource = [
          "arn:aws:cloudwatch:ap-northeast-1:111111111111:alarm:tabp-log-archive-audit-111111111111-ap-northeast-1-an-delivery-stalled",
          "arn:aws:cloudwatch:ap-northeast-1:111111111111:alarm:tabp-log-archive-audit-cfg-replication-delayed",
          "arn:aws:cloudwatch:ap-northeast-1:111111111111:alarm:tabp-log-archive-audit-cfg-replication-failed",
        ]
      },
      { Sid = "DescribeLogGroups", Effect = "Allow", Action = "logs:DescribeLogGroups", Resource = "*" },
      { Sid = "DescribeLogResourcePolicies", Effect = "Allow", Action = "logs:DescribeResourcePolicies", Resource = "*" },
      { Sid = "ReadOpsLedgerBucket", Effect = "Allow", Action = ["s3:GetAccelerateConfiguration", "s3:GetBucketAcl", "s3:GetBucketCORS", "s3:GetBucketLogging", "s3:GetBucketObjectLockConfiguration", "s3:GetBucketOwnershipControls", "s3:GetBucketPolicy", "s3:GetBucketPublicAccessBlock", "s3:GetBucketRequestPayment", "s3:GetBucketTagging", "s3:GetBucketVersioning", "s3:GetBucketWebsite", "s3:GetEncryptionConfiguration", "s3:GetLifecycleConfiguration", "s3:GetReplicationConfiguration", "s3:ListBucket", "s3:ListTagsForResource"], Resource = "arn:aws:s3:::tabp-log-archive-ops-ledger-111111111111-ap-northeast-1-an" },
      { Sid = "ReadWorkloadBudgets", Effect = "Allow", Action = ["budgets:ListTagsForResource", "budgets:ViewBudget"], Resource = "arn:aws:budgets::111111111111:budget/tabp-log-archive-monthly-cost" },
      { Sid = "ReadAnomalyDetection", Effect = "Allow", Action = ["ce:GetAnomalyMonitors", "ce:GetAnomalySubscriptions", "ce:ListTagsForResource"], Resource = ["arn:aws:ce::111111111111:anomalymonitor/*", "arn:aws:ce::111111111111:anomalysubscription/*"] },
    ]
    error_message = "log-archive の workload-read-2 の、env の root が渡す値の外の文が、ops-notification の role と組織の DescribeOrganization と、audit-evidence の CloudWatch Logs・metric alarm の完全な ARN の読み取り（delivery の ID だけ pattern）になっていません。"
  }

  # Bucket の名前は、override したアカウントと provider の region から組む（決定13）。
  assert {
    condition = [
      for st in concat(jsondecode(aws_iam_policy.audit_evidence[0].policy).Statement, jsondecode(aws_iam_policy.audit_evidence_read[0].policy).Statement) : [st.Sid, st.Resource]
      if contains(["CreateWorkloadBuckets", "ConfigureWorkloadBuckets", "PutWorkloadObjectLock", "PutLandingReplication", "ReadWorkloadBuckets"], st.Sid)
      ] == [
      ["CreateWorkloadBuckets", ["arn:aws:s3:::tabp-log-archive-audit-111111111111-ap-northeast-1-an", "arn:aws:s3:::tabp-log-archive-audit-cfg-111111111111-ap-northeast-1-an", "arn:aws:s3:::tabp-log-archive-audit-gd-111111111111-ap-northeast-1-an"]],
      ["ConfigureWorkloadBuckets", ["arn:aws:s3:::tabp-log-archive-audit-111111111111-ap-northeast-1-an", "arn:aws:s3:::tabp-log-archive-audit-cfg-111111111111-ap-northeast-1-an", "arn:aws:s3:::tabp-log-archive-audit-gd-111111111111-ap-northeast-1-an"]],
      ["PutWorkloadObjectLock", "arn:aws:s3:::tabp-log-archive-audit-111111111111-ap-northeast-1-an"],
      ["PutLandingReplication", ["arn:aws:s3:::tabp-log-archive-audit-cfg-111111111111-ap-northeast-1-an", "arn:aws:s3:::tabp-log-archive-audit-gd-111111111111-ap-northeast-1-an"]],
      ["ReadWorkloadBuckets", ["arn:aws:s3:::tabp-log-archive-audit-111111111111-ap-northeast-1-an", "arn:aws:s3:::tabp-log-archive-audit-cfg-111111111111-ap-northeast-1-an", "arn:aws:s3:::tabp-log-archive-audit-gd-111111111111-ap-northeast-1-an"]],
    ]
    error_message = "log-archive の Bucket の文の Resource が、アカウントと region から組んだ3つの Bucket（Object Lock は保管の Bucket、複製は2つの受けの Bucket）になっていません。"
  }

  # deployment-identity/ADR-0201 決定18。
  assert {
    condition = alltrue(flatten([
      for d in [aws_iam_policy.workload.policy, aws_iam_policy.workload_read.policy, aws_iam_policy.workload_2.policy, aws_iam_policy.workload_read_2.policy, aws_iam_policy.workload_3.policy] : [
        for st in jsondecode(d).Statement : [for a in flatten([try(st.Action, [])]) : !contains(["s3:deletebucket", "s3:bypassgovernanceretention"], lower(a))]
      ]
    ]))
    error_message = "apply の role の workload の policy が、s3:DeleteBucket か s3:BypassGovernanceRetention を許しています。"
  }
}


run "log_alarms_without_guardduty_accounts_in_log_archive" {
  command = plan

  variables {
    organization = {
      id                       = "o-exampleorg"
      root_arn                 = "arn:aws:organizations::111111111111:root/o-exampleorg/r-ab12"
      management_account_arn   = "arn:aws:organizations::111111111111:account/o-exampleorg/111111111111"
      member_account_arns      = {}
      organizational_unit_arns = {}
      policy_arns              = {}
      policy_types             = []
    }
    name_prefix                  = "tabp-log-archive"
    env                          = "log-archive"
    audit_evidence_sources       = { config_account_ids = ["111111111111", "123456789012", "222222222222", "333333333333", "444444444444", "555555555555"], guardduty_finding_account_ids = [] }
    state_bucket_arn             = "arn:aws:s3:::tabp-log-archive-tfstate-111111111111-ap-northeast-1-an"
    state_key_arn                = "arn:aws:kms:ap-northeast-1:111111111111:key/1234abcd-12ab-34cd-56ef-1234567890ab"
    output_key_arn               = "arn:aws:kms:ap-northeast-1:111111111111:key/5678abcd-12ab-34cd-56ef-1234567890ab"
    plan_output_bucket_arn       = "arn:aws:s3:::tabp-log-archive-tfplan-111111111111-ap-northeast-1-an"
    apply_output_bucket_arn      = "arn:aws:s3:::tabp-log-archive-tfapply-111111111111-ap-northeast-1-an"
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
    break_glass_arns             = ["arn:aws:iam::111111111111:role/break-glass/tabp-break-glass"]
  }
  override_data {
    target = data.aws_caller_identity.current
    values = { account_id = "111111111111" }
  }
  assert {
    condition     = [for st in concat(jsondecode(aws_iam_policy.workload_3.policy).Statement, jsondecode(aws_iam_policy.workload_read_2.policy).Statement) : st.Resource if contains(["ManageWorkloadAlarms", "ReadWorkloadAlarms"], st.Sid)] == [for _ in range(2) : ["arn:aws:cloudwatch:ap-northeast-1:111111111111:alarm:tabp-log-archive-audit-111111111111-ap-northeast-1-an-delivery-stalled", "arn:aws:cloudwatch:ap-northeast-1:111111111111:alarm:tabp-log-archive-audit-cfg-replication-delayed", "arn:aws:cloudwatch:ap-northeast-1:111111111111:alarm:tabp-log-archive-audit-cfg-replication-failed"]]
    error_message = "GuardDuty の finding の所属アカウントが無い log-archive の alarm の Resource が、保管の途絶と Config の複製の3つの alarm になっていません。"
  }

  # GuardDuty の複製の alarm は、共有の頁に接頭辞の pattern の文を置かない（専用の頁の完全な ARN だけ。決定13・17）。
  assert {
    condition     = length([for st in concat(jsondecode(aws_iam_policy.workload_3.policy).Statement, jsondecode(aws_iam_policy.workload_read_2.policy).Statement) : st if length([for r in flatten([st.Resource]) : r if strcontains(r, "gd-replication")]) > 0]) == 0
    error_message = "log-archive の共有の頁に、GuardDuty の複製の alarm への文があります。専用の頁の完全な ARN だけにします（決定13・17）。"
  }

  # 所属アカウントが無ければ、完全な ARN の専用の頁と付与を作らない。名前は CI の policy の管理の一覧に残し、空になったときの削除を許す（決定13・17）。
  assert {
    condition = (
      length(aws_iam_policy.audit_evidence_2) + length(aws_iam_policy.audit_evidence_read_2) == 0 &&
      length(aws_iam_role_policy_attachment.audit_evidence_2) + length(aws_iam_role_policy_attachment.audit_evidence_read_2) + length(aws_iam_role_policy_attachment.plan_audit_evidence_read_2) == 0 &&
      !anytrue([for r in ["apply", "plan"] : anytrue([for a in aws_iam_role_policy_attachments_exclusive.this[r].policy_arns : endswith(a, "-2") && strcontains(a, "audit-evidence")])]) &&
      alltrue([for sid in ["AttachApplyWorkloadPolicy", "AttachPlanReadPolicy"] : length(setintersection(toset(one([for s in jsondecode(aws_iam_policy.manage.policy).Statement : s.Condition.ArnEquals["iam:PolicyARN"] if s.Sid == sid])), toset(["arn:aws:iam::111111111111:policy/tabp-log-archive-ci-apply-audit-evidence-2", "arn:aws:iam::111111111111:policy/tabp-log-archive-ci-apply-audit-evidence-read-2"]))) == 0]) &&
      length(setintersection(toset(one([for s in jsondecode(aws_iam_role_policy.apply_identity.policy).Statement : s.Resource if s.Sid == "ManageCiPolicies"])), toset(["arn:aws:iam::111111111111:policy/tabp-log-archive-ci-apply-audit-evidence-2", "arn:aws:iam::111111111111:policy/tabp-log-archive-ci-apply-audit-evidence-read-2"]))) == 2
    )
    error_message = "GuardDuty の finding の所属アカウントが無い log-archive に、alarm の専用の頁か付与か付与の許可が在るか、CI の policy の管理の一覧から専用の頁の名前が落ちています。"
  }
}

# 実 root と同じ配線（management_account_id を渡し、名前・region は log-archive の実物の形）で、所属アカウントが16件のときの
# 専用の頁の長さ（決定21）。
run "guardduty_alarm_pages_real_root_wiring" {
  command = plan

  variables {
    name_prefix                  = "tabp-log-archive"
    env                          = "log-archive"
    management_account_id        = "999999999999"
    audit_evidence_sources       = { config_account_ids = [for i in range(16) : format("%012d", 100000000000 + i)], guardduty_finding_account_ids = [for i in range(16) : format("%012d", 100000000000 + i)] }
    state_bucket_arn             = "arn:aws:s3:::tabp-log-archive-tfstate-111111111111-ap-northeast-1-an"
    state_key_arn                = "arn:aws:kms:ap-northeast-1:111111111111:key/1234abcd-12ab-34cd-56ef-1234567890ab"
    output_key_arn               = "arn:aws:kms:ap-northeast-1:111111111111:key/5678abcd-12ab-34cd-56ef-1234567890ab"
    plan_output_bucket_arn       = "arn:aws:s3:::tabp-log-archive-tfplan-111111111111-ap-northeast-1-an"
    apply_output_bucket_arn      = "arn:aws:s3:::tabp-log-archive-tfapply-111111111111-ap-northeast-1-an"
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
    break_glass_arns             = ["arn:aws:iam::111111111111:role/break-glass/tabp-break-glass"]
  }

  override_data {
    target = data.aws_caller_identity.current
    values = { account_id = "111111111111" }
  }

  assert {
    condition     = [for p in [aws_iam_policy.audit_evidence_2[0], aws_iam_policy.audit_evidence_read_2[0]] : length(one(jsondecode(p.policy).Statement).Resource)] == [32, 32] && alltrue([for p in [aws_iam_policy.audit_evidence_2[0], aws_iam_policy.audit_evidence_read_2[0]] : length(p.policy) <= 6144])
    error_message = "実 root の配線で16件のとき、alarm の専用の頁が 32 の ARN を持たないか、6,144 文字を超えます: ${join(", ", [for p in concat(aws_iam_policy.audit_evidence_2, aws_iam_policy.audit_evidence_read_2) : "${p.name}=${length(p.policy)}"])}"
  }

  assert {
    condition     = length(aws_iam_role_policy_attachments_exclusive.this["apply"].policy_arns) <= 10 && length(aws_iam_role_policy_attachments_exclusive.this["plan"].policy_arns) <= 10
    error_message = "実 root の配線の log-archive で、apply か plan の role の managed policy の付与が 10 枚を超えています（決定21）。"
  }
}

# 長い入力（既存の長さの run と同じ最長の名前・partition・region）で、所属アカウントが16件のときと、退役中で identity root 側に
# 旧い ID が1件残る17件のときの、専用の頁の長さ（決定15・21）。
run "guardduty_alarm_pages_long_input" {
  command = plan

  variables {
    name_prefix                  = "abcdefghijklmnopqrstuvwxyz0123456-log-archive"
    env                          = "log-archive"
    management_account_id        = "999999999999"
    audit_evidence_sources       = { config_account_ids = [], guardduty_finding_account_ids = [for i in range(16) : format("%012d", 100000000000 + i)] }
    state_bucket_arn             = format("arn:aws-us-gov:s3:::%063d", 1)
    state_key_arn                = "arn:aws-us-gov:kms:us-isof-south-1:123456789012:key/1234abcd-12ab-34cd-56ef-1234567890ab"
    output_key_arn               = "arn:aws-us-gov:kms:us-isof-south-1:123456789012:key/5678abcd-12ab-34cd-56ef-1234567890ab"
    plan_output_bucket_arn       = format("arn:aws-us-gov:s3:::%063d", 2)
    apply_output_bucket_arn      = format("arn:aws-us-gov:s3:::%063d", 3)
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
    break_glass_arns             = [for i in range(4) : format("arn:aws-us-gov:iam::123456789012:group/break-glass/%0128d", i)]
  }

  # 専用の頁だけを plan し、ほかの policy の長さに左右されずに測る。
  plan_options {
    target = [aws_iam_policy.audit_evidence_2, aws_iam_policy.audit_evidence_read_2]
  }

  override_data {
    target = data.aws_partition.current
    values = { partition = "aws-us-gov" }
  }
  override_data {
    target = data.aws_region.current
    values = { region = "us-isof-south-1" }
  }

  assert {
    condition     = [for p in [aws_iam_policy.audit_evidence_2[0], aws_iam_policy.audit_evidence_read_2[0]] : length(one(jsondecode(p.policy).Statement).Resource)] == [32, 32] && alltrue([for p in [aws_iam_policy.audit_evidence_2[0], aws_iam_policy.audit_evidence_read_2[0]] : length(p.policy) <= 6144])
    error_message = "長い入力で16件のとき、alarm の専用の頁が 32 の ARN を持たないか、6,144 文字を超えます: ${join(", ", [for p in concat(aws_iam_policy.audit_evidence_2, aws_iam_policy.audit_evidence_read_2) : "${p.name}=${length(p.policy)}"])}"
  }
}

run "guardduty_alarm_pages_long_input_retiring" {
  command = plan

  variables {
    name_prefix                  = "abcdefghijklmnopqrstuvwxyz0123456-log-archive"
    env                          = "log-archive"
    management_account_id        = "999999999999"
    audit_evidence_sources       = { config_account_ids = [], guardduty_finding_account_ids = [for i in range(17) : format("%012d", 100000000000 + i)] }
    state_bucket_arn             = format("arn:aws-us-gov:s3:::%063d", 1)
    state_key_arn                = "arn:aws-us-gov:kms:us-isof-south-1:123456789012:key/1234abcd-12ab-34cd-56ef-1234567890ab"
    output_key_arn               = "arn:aws-us-gov:kms:us-isof-south-1:123456789012:key/5678abcd-12ab-34cd-56ef-1234567890ab"
    plan_output_bucket_arn       = format("arn:aws-us-gov:s3:::%063d", 2)
    apply_output_bucket_arn      = format("arn:aws-us-gov:s3:::%063d", 3)
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
    break_glass_arns             = [for i in range(4) : format("arn:aws-us-gov:iam::123456789012:group/break-glass/%0128d", i)]
  }

  # 専用の頁だけを plan し、ほかの policy の長さに左右されずに測る。
  plan_options {
    target = [aws_iam_policy.audit_evidence_2, aws_iam_policy.audit_evidence_read_2]
  }

  override_data {
    target = data.aws_partition.current
    values = { partition = "aws-us-gov" }
  }
  override_data {
    target = data.aws_region.current
    values = { region = "us-isof-south-1" }
  }

  assert {
    condition     = [for p in [aws_iam_policy.audit_evidence_2[0], aws_iam_policy.audit_evidence_read_2[0]] : length(one(jsondecode(p.policy).Statement).Resource)] == [34, 34] && alltrue([for p in [aws_iam_policy.audit_evidence_2[0], aws_iam_policy.audit_evidence_read_2[0]] : length(p.policy) <= 6144])
    error_message = "長い入力で退役中の17件のとき、alarm の専用の頁が 34 の ARN を持たないか、6,144 文字を超えます: ${join(", ", [for p in concat(aws_iam_policy.audit_evidence_2, aws_iam_policy.audit_evidence_read_2) : "${p.name}=${length(p.policy)}"])}"
  }
}

# 所属アカウントの件数が専用の頁の上限を超えると、頁の作成の前の precondition が止める（決定21）。
run "rejects_guardduty_alarm_pages_over_policy_size" {
  command = plan

  variables {
    name_prefix                  = "tabp-log-archive"
    env                          = "log-archive"
    audit_evidence_sources       = { config_account_ids = [], guardduty_finding_account_ids = [for i in range(30) : format("%012d", 100000000000 + i)] }
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
    break_glass_arns             = ["arn:aws:iam::123456789012:role/break-glass/tabp-break-glass"]
  }

  plan_options {
    target = [aws_iam_policy.audit_evidence_2, aws_iam_policy.audit_evidence_read_2]
  }

  expect_failures = [aws_iam_policy.audit_evidence_2, aws_iam_policy.audit_evidence_read_2]
}
run "storage_permissions_in_dev" {
  command = plan

  variables {
    organization = {
      id                       = "o-exampleorg"
      root_arn                 = "arn:aws:organizations::111111111111:root/o-exampleorg/r-ab12"
      management_account_arn   = "arn:aws:organizations::111111111111:account/o-exampleorg/111111111111"
      member_account_arns      = {}
      organizational_unit_arns = {}
      policy_arns              = {}
      policy_types             = []
    }
    name_prefix                  = "tabp-dev"
    env                          = "dev"
    image_registry_repositories  = ["app"]
    provision_service            = true
    service                      = { github = { owner = "acme", owner_id = "182787471", repository = "service", repository_id = "1494671082" }, bucket_names = { state = "tabp-svc-dev-tfstate-123456789012-ap-northeast-1-an", plan = "tabp-svc-dev-tfplan-123456789012-ap-northeast-1-an", apply = "tabp-svc-dev-tfapply-123456789012-ap-northeast-1-an" }, key_alias_names = { state = "alias/tabp-svc-dev-tfstate", output = "alias/tabp-svc-dev-tfoutput" }, contract_version = "1", state_keys = ["service/terraform.tfstate"], registry_project = "acmesvc" }
    service_state_key_arn        = "arn:aws:kms:ap-northeast-1:123456789012:key/1234abcd-12ab-34cd-56ef-1234567890ab"
    state_bucket_arn             = "arn:aws:s3:::tabp-dev-tfstate-111111111111-ap-northeast-1-an"
    state_key_arn                = "arn:aws:kms:ap-northeast-1:111111111111:key/1234abcd-12ab-34cd-56ef-1234567890ab"
    output_key_arn               = "arn:aws:kms:ap-northeast-1:111111111111:key/5678abcd-12ab-34cd-56ef-1234567890ab"
    plan_output_bucket_arn       = "arn:aws:s3:::tabp-dev-tfplan-111111111111-ap-northeast-1-an"
    apply_output_bucket_arn      = "arn:aws:s3:::tabp-dev-tfapply-111111111111-ap-northeast-1-an"
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
    break_glass_arns             = ["arn:aws:iam::111111111111:role/break-glass/tabp-break-glass"]
  }

  override_data {
    target = data.aws_caller_identity.current
    values = { account_id = "111111111111" }
  }

  # S3 の Bucket の権限は log-archive の audit-evidence の policy だけが持つ（決定13・17）。
  assert {
    condition = length(flatten([for d in concat([aws_iam_policy.workload.policy, aws_iam_policy.workload_read.policy, aws_iam_policy.workload_2.policy, aws_iam_policy.workload_read_2.policy, aws_iam_policy.workload_3.policy], aws_iam_policy.image_registry[*].policy, aws_iam_policy.image_registry_read[*].policy, [for p in values(aws_iam_policy.image_registry_roles) : p.policy]) : [
      for st in jsondecode(d).Statement : st if st.Effect == "Allow" && anytrue([for r in flatten([try(st.Resource, [])]) : startswith(r, "arn:aws:s3:::")])
    ]])) == 0 && length(aws_iam_policy.audit_evidence) + length(aws_iam_policy.audit_evidence_read) + length(aws_iam_policy.audit_evidence_2) + length(aws_iam_policy.audit_evidence_read_2) == 0
    error_message = "dev の apply の role に付く policy に、S3 の Bucket の Allow があります。"
  }

  assert {
    condition = length(flatten([for d in concat([aws_iam_policy.workload_read.policy, aws_iam_policy.workload_read_2.policy, aws_iam_role_policy.this["plan"].policy], aws_iam_policy.image_registry_read[*].policy, aws_iam_policy.boundary_read[*].policy) : [
      for st in jsondecode(d).Statement : st if st.Effect == "Allow" && contains([for a in flatten([st.Action]) : lower(a)], "iam:listinstanceprofilesforrole")
    ]])) == 0
    error_message = "dev の plan の role に付く policy が、iam:ListInstanceProfilesForRole を許しています。"
  }

  assert {
    condition     = [for st in jsondecode(aws_iam_policy.workload_3.policy).Statement : st.Sid] == ["PutLogResourcePolicies", "DeleteLogResourcePolicies", "DeleteWorkloadGroupSchedules", "ListImageRegistryRoleInstanceProfiles"] && [for st in jsondecode(aws_iam_policy.workload_read_2.policy).Statement : st.Sid if startswith(st.Sid, "ReadWorkloadLog") || st.Sid == "ReadWorkloadAlarms" || st.Sid == "DescribeWorkloadMetricFilters"] == []
    error_message = "dev の workload-3 の文が、Object Lock の既定の保持の書き込みを除いた S3 の Bucket・CloudWatch Logs・metric alarm の管理と、image-registry の push の role の instance profile の一覧になっていません。"
  }

  assert {
    condition = alltrue(flatten([
      for d in [aws_iam_policy.workload.policy, aws_iam_policy.workload_read.policy, aws_iam_policy.workload_2.policy, aws_iam_policy.workload_read_2.policy, aws_iam_policy.workload_3.policy, aws_iam_role_policy.this["apply"].policy] : [
        for st in jsondecode(d).Statement : [for a in flatten([try(st.Action, [])]) : lower(a) != "s3:putbucketobjectlockconfiguration" if st.Effect == "Allow"]
      ]
    ]))
    error_message = "dev の apply の role が、s3:PutBucketObjectLockConfiguration を許しています。"
  }
  # GuardDuty の受けの Bucket の folder は log-archive にだけ在る。
  assert {
    condition = length(flatten([for d in [aws_iam_policy.workload.policy, aws_iam_policy.workload_read.policy, aws_iam_policy.workload_2.policy, aws_iam_policy.workload_read_2.policy, aws_iam_policy.workload_3.policy] : [
      for st in jsondecode(d).Statement : st if st.Effect == "Allow" && length([for r in flatten([try(st.Resource, [])]) : r if strcontains(r, "/GuardDuty/")]) > 0
    ]])) == 0
    error_message = "dev の読み取りの policy に、GuardDuty の受けの Bucket の folder の読み取りがあります。"
  }
}

run "storage_permissions_in_sandbox" {
  command = plan

  variables {
    organization = {
      id                       = "o-exampleorg"
      root_arn                 = "arn:aws:organizations::111111111111:root/o-exampleorg/r-ab12"
      management_account_arn   = "arn:aws:organizations::111111111111:account/o-exampleorg/111111111111"
      member_account_arns      = {}
      organizational_unit_arns = {}
      policy_arns              = {}
      policy_types             = []
    }
    name_prefix                  = "tabp-sandbox"
    env                          = "sandbox"
    image_registry_repositories  = ["app"]
    provision_service            = true
    service                      = { github = { owner = "acme", owner_id = "182787471", repository = "service", repository_id = "1494671082" }, bucket_names = { state = "tabp-svc-sandbox-tfstate-123456789012-ap-northeast-1-an", plan = "tabp-svc-sandbox-tfplan-123456789012-ap-northeast-1-an", apply = "tabp-svc-sandbox-tfapply-123456789012-ap-northeast-1-an" }, key_alias_names = { state = "alias/tabp-svc-sandbox-tfstate", output = "alias/tabp-svc-sandbox-tfoutput" }, contract_version = "1", state_keys = ["service/terraform.tfstate"], registry_project = "acmesvc" }
    service_state_key_arn        = "arn:aws:kms:ap-northeast-1:123456789012:key/1234abcd-12ab-34cd-56ef-1234567890ab"
    state_bucket_arn             = "arn:aws:s3:::tabp-sandbox-tfstate-111111111111-ap-northeast-1-an"
    state_key_arn                = "arn:aws:kms:ap-northeast-1:111111111111:key/1234abcd-12ab-34cd-56ef-1234567890ab"
    output_key_arn               = "arn:aws:kms:ap-northeast-1:111111111111:key/5678abcd-12ab-34cd-56ef-1234567890ab"
    plan_output_bucket_arn       = "arn:aws:s3:::tabp-sandbox-tfplan-111111111111-ap-northeast-1-an"
    apply_output_bucket_arn      = "arn:aws:s3:::tabp-sandbox-tfapply-111111111111-ap-northeast-1-an"
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
    break_glass_arns             = ["arn:aws:iam::111111111111:role/break-glass/tabp-break-glass"]
  }

  override_data {
    target = data.aws_caller_identity.current
    values = { account_id = "111111111111" }
  }

  assert {
    condition = alltrue([
      for d in concat(
        [for p in [aws_iam_policy.manage, aws_iam_policy.workload, aws_iam_policy.workload_2, aws_iam_policy.workload_3, aws_iam_policy.workload_read, aws_iam_policy.workload_read_2] : p.policy],
        aws_iam_policy.governance[*].policy, aws_iam_policy.governance_2[*].policy, aws_iam_policy.governance_3[*].policy, aws_iam_policy.governance_4[*].policy,
        aws_iam_policy.governance_read[*].policy, aws_iam_policy.governance_read_2[*].policy, aws_iam_policy.governance_read_3[*].policy, aws_iam_policy.members[*].policy,
        aws_iam_policy.audit_evidence[*].policy, aws_iam_policy.audit_evidence_read[*].policy, aws_iam_policy.audit_evidence_2[*].policy, aws_iam_policy.audit_evidence_read_2[*].policy, aws_iam_policy.image_registry[*].policy, aws_iam_policy.image_registry_read[*].policy, [for p in values(aws_iam_policy.image_registry_roles) : p.policy], aws_iam_policy.manage_2[*].policy, aws_iam_policy.boundary_read[*].policy, aws_iam_policy.integration_boundary[*].policy,
        [for k, p in aws_iam_policy.replica : p.policy if !contains(["integration-security-tooling", "integration-security-tooling-2"], k)], [for p in values(aws_iam_policy.boundary) : p.policy],
        [for r in values(aws_iam_role_policy.this) : r.policy], [aws_iam_role_policy.apply_identity.policy],
      ) : alltrue([for st in jsondecode(d).Statement : alltrue([for a in flatten([try(st.Action, []), try(st.NotAction, [])]) : !startswith(lower(a), "events:") && !startswith(lower(a), "sqs:")]) && alltrue([for a in flatten([try(st.Action, []), try(st.NotAction, [])]) : !strcontains(lower(a), "aggregat")]) && alltrue([for r in flatten([try(st.Resource, []), try(st.NotResource, [])]) : !strcontains(lower(r), ":config-aggregator/") && !strcontains(lower(r), "-sec-config-org")])])
    ]) && length(aws_iam_policy.security_tooling) + length(aws_iam_policy.security_tooling_read) == 0
    error_message = "security でない env で、security-tooling の policy が在るか、events か sqs の Action（検証の role の security-tooling の複製の頁を除く）か、aggregator か Config が引き受ける role を指す文が、どれかの policy に在ります（finding の通知と aggregator の権限は security にだけ置く）。"
  }

  # 組織の analyzer の権限は security にだけ置く。
  assert {
    condition = alltrue([
      for d in concat(
        [for p in [aws_iam_policy.manage, aws_iam_policy.workload, aws_iam_policy.workload_2, aws_iam_policy.workload_3, aws_iam_policy.workload_read, aws_iam_policy.workload_read_2] : p.policy],
        aws_iam_policy.governance[*].policy, aws_iam_policy.governance_2[*].policy, aws_iam_policy.governance_3[*].policy, aws_iam_policy.governance_4[*].policy,
        aws_iam_policy.governance_read[*].policy, aws_iam_policy.governance_read_2[*].policy, aws_iam_policy.governance_read_3[*].policy, aws_iam_policy.members[*].policy,
        aws_iam_policy.audit_evidence[*].policy, aws_iam_policy.audit_evidence_read[*].policy, aws_iam_policy.audit_evidence_2[*].policy, aws_iam_policy.audit_evidence_read_2[*].policy, aws_iam_policy.image_registry[*].policy, aws_iam_policy.image_registry_read[*].policy, [for p in values(aws_iam_policy.image_registry_roles) : p.policy], aws_iam_policy.manage_2[*].policy, aws_iam_policy.boundary_read[*].policy, aws_iam_policy.integration_boundary[*].policy,
        [for p in values(aws_iam_policy.replica) : p.policy], [for p in values(aws_iam_policy.boundary) : p.policy],
        [for r in values(aws_iam_role_policy.this) : r.policy], [aws_iam_role_policy.apply_identity.policy],
      ) : !strcontains(d, "organization-external")
    ])
    error_message = "security でない env の policy に、組織の analyzer の ARN があります（組織の analyzer の権限は security にだけ置く）。"
  }

  assert {
    condition = (
      [for st in jsondecode(aws_iam_policy.replica["integration-security-tooling"].policy).Statement : st.Sid if length([for a in flatten([st.Action]) : a if startswith(a, "events:") || startswith(a, "sqs:")]) > 0] == ["CreateFindingReplicaRule", "PutFindingReplicaTarget", "CreateFindingReplicaQueue", "EventsListRules", "SqsListQueues", "ManageFindingReplicaResources", "ReadFindingReplicaResources"] &&
      alltrue([for role in ["integration", "cleanup"] : [for st in jsondecode(aws_iam_role_policy.this[role].policy).Statement : [st.Sid, st.Effect, st.Action, st.Resource, try(st.Condition, null)] if contains(["DenyResidentEventRules", "DenyResidentQueues"], st.Sid)] == [
        ["DenyResidentEventRules", "Deny", "*", "arn:aws:events:*:111111111111:rule/tabp-*", null],
        ["DenyResidentQueues", "Deny", "*", "arn:aws:sqs:*:111111111111:tabp-*", null],
      ]])
    )
    error_message = "sandbox の events と sqs の Allow が、検証の role の security-tooling の複製の頁の7つの文に限られていないか、検証の role と掃除の role の常駐の rule と queue を守る Deny が、条件の無い Action \"*\" の2つの文ではありません。"
  }

  assert {
    condition     = [for st in jsondecode(aws_iam_policy.workload_3.policy).Statement : st.Sid] == ["PutLogResourcePolicies", "DeleteLogResourcePolicies", "DeleteWorkloadGroupSchedules", "ListImageRegistryRoleInstanceProfiles"] && [for st in jsondecode(aws_iam_policy.workload_read_2.policy).Statement : st.Sid if startswith(st.Sid, "ReadWorkloadLog") || st.Sid == "ReadWorkloadAlarms" || st.Sid == "DescribeWorkloadMetricFilters"] == []
    error_message = "sandbox の workload-3 の文が、Object Lock の既定の保持の書き込みを含まない S3 の Bucket・CloudWatch Logs・metric alarm の管理と、image-registry の push の role の instance profile の一覧になっていません。"
  }

  # sandbox の workload root は audit-evidence を呼ばないので、これらを持たない（決定13・14・15）。
  assert {
    condition     = length(aws_iam_policy.audit_evidence) + length(aws_iam_policy.audit_evidence_read) + length(aws_iam_policy.audit_evidence_2) + length(aws_iam_policy.audit_evidence_read_2) == 0 && { for k, p in aws_iam_policy.boundary : k => p.name } == { "image-registry" = "tabp-sandbox-ci-boundary-image-registry", "image-registry-app" = "tabp-sandbox-ci-boundary-image-registry-app", "ops-notification" = "tabp-sandbox-ci-boundary-ops-notification" }
    error_message = "sandbox に、audit-evidence の管理の policy か boundary が在るか、boundary が image-registry と ops-notification の2つではありません。"
  }

  assert {
    condition     = length(aws_iam_role_policy_attachment.audit_evidence) == 0 && !contains(aws_iam_role_policy_attachments_exclusive.this["apply"].policy_arns, "arn:aws:iam::111111111111:policy/tabp-sandbox-ci-apply-audit-evidence")
    error_message = "sandbox の apply の role に、audit-evidence の管理の policy が付いています。"
  }

  assert {
    condition = !anytrue(flatten([
      for doc in concat(
        [for p in [aws_iam_policy.workload, aws_iam_policy.workload_2, aws_iam_policy.workload_3, aws_iam_policy.workload_read, aws_iam_policy.workload_read_2] : p.policy],
        [aws_iam_role_policy.this["apply"].policy],
        ) : [
        for st in jsondecode(doc).Statement : anytrue([for a in flatten([st.Action]) : can(regex("^${replace(replace(lower(a), "*", ".*"), "?", ".")}$", "s3:putbucketobjectlockconfiguration"))]) if st.Effect == "Allow"
      ]
    ]))
    error_message = "sandbox の apply の role の inline policy か、付ける customer managed policy のどれかが、s3:PutBucketObjectLockConfiguration を許しています。"
  }

  assert {
    condition = [
      for s in concat([for d in concat([aws_iam_role_policy.apply_identity.policy, aws_iam_policy.manage.policy], aws_iam_policy.service_read[*].policy, aws_iam_policy.service_manage[*].policy) : jsondecode(d).Statement]...) : [s.Sid, lookup(s, "Condition", null)]
      if s.Effect == "Allow" &&
      anytrue([for a in flatten([lookup(s, "Action", [])]) : can(regex("^${replace(replace(lower(a), "*", ".*"), "?", ".")}$", "iam:attachrolepolicy"))]) &&
      anytrue([for r in flatten([lookup(s, "Resource", [])]) : can(regex("^${replace(replace(r, "*", ".*"), "?", ".")}$", "arn:aws:iam::111111111111:role/tabp-sandbox-ci-apply"))])
    ] == [["AttachApplyWorkloadPolicy", { ArnEquals = { "iam:PolicyARN" = [for n in ["workload", "workload-read", "workload-2", "workload-read-2", "workload-3", "image-registry", "image-registry-read"] : "arn:aws:iam::111111111111:policy/tabp-sandbox-ci-apply-${n}"] } }]]
    error_message = "sandbox で apply の role への iam:AttachRolePolicy を許す apply-identity の文（inline と付ける customer managed policy）が、workload の5つと image-registry の2つの policy に限る1文だけになっていません。"
  }

  assert {
    condition = !anytrue([
      for doc in concat(
        [for p in [aws_iam_policy.workload, aws_iam_policy.workload_2, aws_iam_policy.workload_3, aws_iam_policy.workload_read, aws_iam_policy.workload_read_2] : p.policy],
        [aws_iam_role_policy.this["apply"].policy, aws_iam_role_policy.apply_identity.policy, aws_iam_policy.manage.policy],
      ) : strcontains(doc, "tabp-sandbox-audit-")
    ])
    error_message = "sandbox の apply か apply-identity の role の文書が、audit-evidence の role の名前（tabp-sandbox-audit-）を名指しています。"
  }

  assert {
    condition = jsonencode([
      sort([for s in jsondecode(aws_iam_role_policy.apply_identity.policy).Statement : s.Sid if s.Effect == "Allow" && contains(flatten([s.Action]), "iam:AttachRolePolicy")]),
      sort([for s in jsondecode(aws_iam_policy.manage.policy).Statement : s.Sid if s.Effect == "Allow" && contains(flatten([s.Action]), "iam:AttachRolePolicy")]),
      sort([for s in jsondecode(aws_iam_policy.manage_3[0].policy).Statement : s.Sid if s.Effect == "Allow" && contains(flatten([s.Action]), "iam:AttachRolePolicy")]),
    ]) == jsonencode([["AttachApplyIdentityPolicies"], ["AttachApplyWorkloadPolicy", "AttachPlanReadPolicy"], ["AttachIntegrationReplicaPolicies"]])
    error_message = "sandbox の付与の文が、inline の AttachApplyIdentityPolicies と、manage の policy の apply・plan の role への2文と、manage-3 の検証の role への1文に分かれていません。"
  }
}

run "storage_permissions_in_prd" {
  command = plan

  variables {
    organization = {
      id                       = "o-exampleorg"
      root_arn                 = "arn:aws:organizations::111111111111:root/o-exampleorg/r-ab12"
      management_account_arn   = "arn:aws:organizations::111111111111:account/o-exampleorg/111111111111"
      member_account_arns      = {}
      organizational_unit_arns = {}
      policy_arns              = {}
      policy_types             = []
    }
    name_prefix                  = "tabp-prd"
    env                          = "prd"
    image_registry_repositories  = ["app"]
    provision_service            = true
    service                      = { github = { owner = "acme", owner_id = "182787471", repository = "service", repository_id = "1494671082" }, bucket_names = { state = "tabp-svc-prd-tfstate-123456789012-ap-northeast-1-an", plan = "tabp-svc-prd-tfplan-123456789012-ap-northeast-1-an", apply = "tabp-svc-prd-tfapply-123456789012-ap-northeast-1-an" }, key_alias_names = { state = "alias/tabp-svc-prd-tfstate", output = "alias/tabp-svc-prd-tfoutput" }, contract_version = "1", state_keys = ["service/terraform.tfstate"], registry_project = "acmesvc" }
    service_state_key_arn        = "arn:aws:kms:ap-northeast-1:123456789012:key/1234abcd-12ab-34cd-56ef-1234567890ab"
    state_bucket_arn             = "arn:aws:s3:::tabp-prd-tfstate-111111111111-ap-northeast-1-an"
    state_key_arn                = "arn:aws:kms:ap-northeast-1:111111111111:key/1234abcd-12ab-34cd-56ef-1234567890ab"
    output_key_arn               = "arn:aws:kms:ap-northeast-1:111111111111:key/5678abcd-12ab-34cd-56ef-1234567890ab"
    plan_output_bucket_arn       = "arn:aws:s3:::tabp-prd-tfplan-111111111111-ap-northeast-1-an"
    apply_output_bucket_arn      = "arn:aws:s3:::tabp-prd-tfapply-111111111111-ap-northeast-1-an"
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
    break_glass_arns             = ["arn:aws:iam::111111111111:role/break-glass/tabp-break-glass"]
  }

  override_data {
    target = data.aws_caller_identity.current
    values = { account_id = "111111111111" }
  }

  assert {
    condition     = [for st in jsondecode(aws_iam_policy.workload_3.policy).Statement : st.Sid] == ["PutLogResourcePolicies", "DeleteLogResourcePolicies", "DeleteWorkloadGroupSchedules", "ListImageRegistryRoleInstanceProfiles"] && [for st in jsondecode(aws_iam_policy.workload_read_2.policy).Statement : st.Sid if startswith(st.Sid, "ReadWorkloadLog") || st.Sid == "ReadWorkloadAlarms" || st.Sid == "DescribeWorkloadMetricFilters"] == []
    error_message = "prd の workload-3 の文が、Object Lock の既定の保持の書き込みを除いた S3 の Bucket・CloudWatch Logs・metric alarm の管理と、image-registry の push の role の instance profile の一覧になっていません。"
  }

  assert {
    condition = alltrue(flatten([
      for d in [aws_iam_policy.workload.policy, aws_iam_policy.workload_read.policy, aws_iam_policy.workload_2.policy, aws_iam_policy.workload_read_2.policy, aws_iam_policy.workload_3.policy, aws_iam_role_policy.this["apply"].policy] : [
        for st in jsondecode(d).Statement : [for a in flatten([try(st.Action, [])]) : lower(a) != "s3:putbucketobjectlockconfiguration" if st.Effect == "Allow"]
      ]
    ]))
    error_message = "prd の apply の role が、s3:PutBucketObjectLockConfiguration を許しています。"
  }
}
