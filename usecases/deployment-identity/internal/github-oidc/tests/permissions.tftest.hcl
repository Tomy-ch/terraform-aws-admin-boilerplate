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
  replica_prefixes             = { state-backend = "itsb", audit-evidence = "itae", account-baseline = "itab", private-aws-access = "itpa", image-registry = "itir", ops-notification = "iton", security-tooling = "itst" }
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
  # policy_length の境界が選ぶ partition と region の候補。provider が partition を解決する一覧（aws-sdk-go-base の
  # endpoints）の写しである。module は宣言しない。上流とのずれは `make partitions-drift` が報告する。
  aws_partitions = {
    "aws" = [
      "af-south-1", "ap-east-1", "ap-east-2", "ap-northeast-1", "ap-northeast-2", "ap-northeast-3", "ap-south-1",
      "ap-south-2", "ap-southeast-1", "ap-southeast-2", "ap-southeast-3", "ap-southeast-4", "ap-southeast-5",
      "ap-southeast-6", "ap-southeast-7", "ca-central-1", "ca-west-1", "eu-central-1", "eu-central-2", "eu-north-1",
      "eu-south-1", "eu-south-2", "eu-west-1", "eu-west-2", "eu-west-3", "il-central-1", "me-central-1", "me-south-1",
      "mx-central-1", "sa-east-1", "us-east-1", "us-east-2", "us-west-1", "us-west-2",
    ]
    "aws-cn"     = ["cn-north-1", "cn-northwest-1"]
    "aws-eusc"   = ["eusc-de-east-1"]
    "aws-iso"    = ["us-iso-east-1", "us-iso-west-1"]
    "aws-iso-b"  = ["us-isob-east-1", "us-isob-west-1"]
    "aws-iso-e"  = ["eu-isoe-west-1"]
    "aws-iso-f"  = ["us-isof-east-1", "us-isof-south-1"]
    "aws-us-gov" = ["us-gov-east-1", "us-gov-west-1"]
  }
  provision_service = false
}

# provider の ARN は plan では決まらないので、mock の apply で確かめる。
# role の ARN は名前から組むので、mock の role の ARN ではなく literal と比べる。
run "policies" {
  command = apply

  variables {
    # Service Authorization Reference「Actions, resources, and condition keys for AWS IAM Identity Center」で Access level が
    # Read か List の Action の写し。決定5 の sso: の wildcard がどれにも当たらないことを確かめる。
    sso_read_actions = [
      "sso:DescribeAccountAssignmentCreationStatus",
      "sso:DescribeAccountAssignmentDeletionStatus",
      "sso:DescribeApplication",
      "sso:DescribeApplicationAssignment",
      "sso:DescribeApplicationProvider",
      "sso:DescribeInstance",
      "sso:DescribeInstanceAccessControlAttributeConfiguration",
      "sso:DescribePermissionSet",
      "sso:DescribePermissionSetProvisioningStatus",
      "sso:DescribeRegion",
      "sso:DescribeRegisteredRegions",
      "sso:DescribeTrustedTokenIssuer",
      "sso:GetApplicationAccessScope",
      "sso:GetApplicationAssignmentConfiguration",
      "sso:GetApplicationAuthenticationMethod",
      "sso:GetApplicationGrant",
      "sso:GetApplicationInstance",
      "sso:GetApplicationSessionConfiguration",
      "sso:GetApplicationTemplate",
      "sso:GetInlinePolicyForPermissionSet",
      "sso:GetManagedApplicationInstance",
      "sso:GetMfaDeviceManagementForDirectory",
      "sso:GetPermissionSet",
      "sso:GetPermissionsBoundaryForPermissionSet",
      "sso:GetProfile",
      "sso:GetSSOStatus",
      "sso:GetSharedSsoConfiguration",
      "sso:GetSsoConfiguration",
      "sso:GetTrust",
      "sso:ListAccountAssignmentCreationStatus",
      "sso:ListAccountAssignmentDeletionStatus",
      "sso:ListAccountAssignments",
      "sso:ListAccountAssignmentsForPrincipal",
      "sso:ListAccountsForProvisionedPermissionSet",
      "sso:ListApplicationAccessScopes",
      "sso:ListApplicationAssignments",
      "sso:ListApplicationAssignmentsForPrincipal",
      "sso:ListApplicationAuthenticationMethods",
      "sso:ListApplicationGrants",
      "sso:ListApplicationInstanceCertificates",
      "sso:ListApplicationInstances",
      "sso:ListApplicationProviders",
      "sso:ListApplicationTemplates",
      "sso:ListApplications",
      "sso:ListCustomerManagedPolicyReferencesInPermissionSet",
      "sso:ListDirectoryAssociations",
      "sso:ListInstances",
      "sso:ListManagedPoliciesInPermissionSet",
      "sso:ListPermissionSetProvisioningStatus",
      "sso:ListPermissionSets",
      "sso:ListPermissionSetsProvisionedToAccount",
      "sso:ListProfileAssociations",
      "sso:ListProfiles",
      "sso:ListRegions",
      "sso:ListTagsForResource",
      "sso:ListTrustedTokenIssuers",
      "sso:SearchGroups",
      "sso:SearchUsers",
    ]
  }

  override_resource {
    target = aws_iam_policy.workload
    values = { arn = "arn:aws:iam::123456789012:policy/tabp-admin-ci-apply-workload" }
  }
  override_resource {
    target = aws_iam_policy.workload_read
    values = { arn = "arn:aws:iam::123456789012:policy/tabp-admin-ci-apply-workload-read" }
  }
  override_resource {
    target = aws_iam_policy.workload_2
    values = { arn = "arn:aws:iam::123456789012:policy/tabp-admin-ci-apply-workload-2" }
  }
  override_resource {
    target = aws_iam_policy.workload_read_2
    values = { arn = "arn:aws:iam::123456789012:policy/tabp-admin-ci-apply-workload-read-2" }
  }
  override_resource {
    target = aws_iam_policy.workload_3
    values = { arn = "arn:aws:iam::123456789012:policy/tabp-admin-ci-apply-workload-3" }
  }
  override_resource {
    target = aws_iam_policy.governance[0]
    values = { arn = "arn:aws:iam::123456789012:policy/tabp-admin-ci-apply-identity-governance" }
  }
  override_resource {
    target = aws_iam_policy.governance_2[0]
    values = { arn = "arn:aws:iam::123456789012:policy/tabp-admin-ci-apply-identity-governance-2" }
  }
  override_resource {
    target = aws_iam_policy.governance_5[0]
    values = { arn = "arn:aws:iam::123456789012:policy/tabp-admin-ci-apply-identity-governance-5" }
  }
  override_resource {
    target = aws_iam_policy.governance_6[0]
    values = { arn = "arn:aws:iam::123456789012:policy/tabp-admin-ci-apply-identity-governance-6" }
  }
  override_resource {
    target = aws_iam_policy.governance_read[0]
    values = { arn = "arn:aws:iam::123456789012:policy/tabp-admin-ci-governance-read" }
  }
  override_resource {
    target = aws_iam_policy.governance_read_3[0]
    values = { arn = "arn:aws:iam::123456789012:policy/tabp-admin-ci-governance-read-3" }
  }
  override_resource {
    target = aws_iam_policy.members[0]
    values = { arn = "arn:aws:iam::123456789012:policy/tabp-admin-ci-apply-identity-members" }
  }
  override_resource {
    target = aws_iam_policy.manage
    values = { arn = "arn:aws:iam::123456789012:policy/tabp-admin-ci-apply-identity-manage" }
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
    condition = jsondecode(aws_iam_role_policy.this["plan"].policy).Statement == [
      {
        Sid    = "ListBuckets"
        Effect = "Allow"
        Action = "s3:ListBucket"
        Resource = [
          "arn:aws:s3:::tabp-admin-tfstate-123456789012-ap-northeast-1-an",
          "arn:aws:s3:::tabp-admin-tfplan-123456789012-ap-northeast-1-an",
          "arn:aws:s3:::tabp-admin-tfapply-123456789012-ap-northeast-1-an",
        ]
      },
      {
        Sid    = "ReadBucketConfiguration"
        Effect = "Allow"
        Action = [
          "s3:GetAccelerateConfiguration",
          "s3:GetBucketAcl",
          "s3:GetBucketCORS",
          "s3:GetBucketLogging",
          "s3:GetBucketObjectLockConfiguration",
          "s3:GetBucketOwnershipControls",
          "s3:GetBucketPolicy",
          "s3:GetBucketPublicAccessBlock",
          "s3:GetBucketRequestPayment",
          "s3:GetBucketTagging",
          "s3:GetBucketVersioning",
          "s3:GetBucketWebsite",
          "s3:GetEncryptionConfiguration",
          "s3:GetLifecycleConfiguration",
          "s3:GetReplicationConfiguration",
          "s3:ListTagsForResource",
        ]
        Resource = [
          "arn:aws:s3:::tabp-admin-tfstate-123456789012-ap-northeast-1-an",
          "arn:aws:s3:::tabp-admin-tfplan-123456789012-ap-northeast-1-an",
          "arn:aws:s3:::tabp-admin-tfapply-123456789012-ap-northeast-1-an",
        ]
      },
      {
        Sid    = "ReadState"
        Effect = "Allow"
        Action = "s3:GetObject"
        Resource = [
          "arn:aws:s3:::tabp-admin-tfstate-123456789012-ap-northeast-1-an/identity/terraform.tfstate",
          "arn:aws:s3:::tabp-admin-tfstate-123456789012-ap-northeast-1-an/workload/terraform.tfstate",
        ]
      },
      {
        Sid    = "WritePlanOutput"
        Effect = "Allow"
        Action = "s3:PutObject"
        Resource = [
          "arn:aws:s3:::tabp-admin-tfplan-123456789012-ap-northeast-1-an/pr/*",
          "arn:aws:s3:::tabp-admin-tfplan-123456789012-ap-northeast-1-an/branch/*",
        ]
      },
      {
        Sid      = "ReadStateKey"
        Effect   = "Allow"
        Action   = ["kms:DescribeKey", "kms:GetKeyPolicy", "kms:GetKeyRotationStatus", "kms:ListResourceTags"]
        Resource = "arn:aws:kms:ap-northeast-1:123456789012:key/1234abcd-12ab-34cd-56ef-1234567890ab"
      },
      {
        Sid      = "ReadOutputKey"
        Effect   = "Allow"
        Action   = ["kms:DescribeKey", "kms:GetKeyPolicy", "kms:GetKeyRotationStatus", "kms:ListResourceTags"]
        Resource = "arn:aws:kms:ap-northeast-1:123456789012:key/5678abcd-12ab-34cd-56ef-1234567890ab"
      },
      { Sid = "SimulatePolicyDocuments", Effect = "Allow", Action = "iam:SimulateCustomPolicy", Resource = "*" },
      {
        Sid      = "ReadGitHubProvider"
        Effect   = "Allow"
        Action   = ["iam:GetOpenIDConnectProvider", "iam:ListOpenIDConnectProviderTags"]
        Resource = aws_iam_openid_connect_provider.github.arn
      },
      {
        Sid    = "ReadCiRoles"
        Effect = "Allow"
        Action = [
          "iam:GetRole",
          "iam:GetRolePolicy",
          "iam:ListAttachedRolePolicies",
          "iam:ListRolePolicies",
          "iam:ListRoleTags",
        ]
        Resource = [
          "arn:aws:iam::123456789012:role/tabp-admin-ci-apply",
          "arn:aws:iam::123456789012:role/tabp-admin-ci-apply-identity",
          "arn:aws:iam::123456789012:role/tabp-admin-ci-ops-apply",
          "arn:aws:iam::123456789012:role/tabp-admin-ci-ops-plan",
          "arn:aws:iam::123456789012:role/tabp-admin-ci-ops-verify",
          "arn:aws:iam::123456789012:role/tabp-admin-ci-plan",
          "arn:aws:iam::123456789012:role/tabp-admin-ci-unlock",
          "arn:aws:iam::123456789012:role/tabp-admin-ci-unlock-identity",
        ]
      },
      { Sid = "ListKeyAliases", Effect = "Allow", Action = "kms:ListAliases", Resource = "*" },
      {
        Sid    = "ReadCiPolicies"
        Effect = "Allow"
        Action = ["iam:GetPolicy", "iam:GetPolicyVersion", "iam:ListPolicyTags", "iam:ListPolicyVersions"]
        Resource = [
          "arn:aws:iam::123456789012:policy/tabp-admin-ci-apply-identity-governance",
          "arn:aws:iam::123456789012:policy/tabp-admin-ci-apply-identity-governance-2",
          "arn:aws:iam::123456789012:policy/tabp-admin-ci-apply-identity-governance-3",
          "arn:aws:iam::123456789012:policy/tabp-admin-ci-apply-identity-governance-4",
          "arn:aws:iam::123456789012:policy/tabp-admin-ci-apply-identity-governance-5",
          "arn:aws:iam::123456789012:policy/tabp-admin-ci-apply-identity-governance-6",
          "arn:aws:iam::123456789012:policy/tabp-admin-ci-apply-identity-manage",
          "arn:aws:iam::123456789012:policy/tabp-admin-ci-apply-identity-members",
          "arn:aws:iam::123456789012:policy/tabp-admin-ci-apply-workload",
          "arn:aws:iam::123456789012:policy/tabp-admin-ci-apply-workload-2",
          "arn:aws:iam::123456789012:policy/tabp-admin-ci-apply-workload-3",
          "arn:aws:iam::123456789012:policy/tabp-admin-ci-apply-workload-read",
          "arn:aws:iam::123456789012:policy/tabp-admin-ci-apply-workload-read-2",
          "arn:aws:iam::123456789012:policy/tabp-admin-ci-boundary-ops-notification",
          "arn:aws:iam::123456789012:policy/tabp-admin-ci-governance-read",
          "arn:aws:iam::123456789012:policy/tabp-admin-ci-governance-read-2",
          "arn:aws:iam::123456789012:policy/tabp-admin-ci-governance-read-3",
        ]
      },
      {
        Sid      = "AssumeBootstrapReadRoles"
        Effect   = "Allow"
        Action   = "sts:AssumeRole"
        Resource = ["arn:aws:iam::111111111111:role/bootstrap/tabp-bootstrap-read"]
      },
      {
        Sid       = "DenyBaselineOutsideRegions"
        Effect    = "Deny"
        Action    = ["access-analyzer:GetAnalyzer", "ec2:DescribeRegions", "ec2:DescribeVpcBlockPublicAccessOptions", "ec2:DescribeVpcs", "ec2:GetEbsEncryptionByDefault", "elasticmapreduce:GetBlockPublicAccessConfiguration", "ssm:GetServiceSetting"]
        Resource  = "*"
        Condition = { StringNotEquals = { "aws:RequestedRegion" = ["ap-northeast-1", "ap-northeast-2", "ap-northeast-3", "ap-south-1", "ap-southeast-1", "ap-southeast-2", "ca-central-1", "eu-central-1", "eu-north-1", "eu-west-1", "eu-west-2", "eu-west-3", "sa-east-1", "us-east-1", "us-east-2", "us-west-1", "us-west-2"] } }
      },
      {
        Sid       = "DenyBaselineOutsideUsedRegions"
        Effect    = "Deny"
        Action    = ["config:DescribeConfigurationRecorderStatus", "config:DescribeConfigurationRecorders", "config:DescribeDeliveryChannels", "config:DescribeRetentionConfigurations"]
        Resource  = "*"
        Condition = { StringNotEquals = { "aws:RequestedRegion" = ["ap-northeast-1", "us-east-1"] } }
      },
      {
        Sid       = "DenyDelegatedAdminOutsideRegions"
        Effect    = "Deny"
        Action    = ["guardduty:ListOrganizationAdminAccounts", "inspector2:ListDelegatedAdminAccounts", "macie2:ListOrganizationAdminAccounts", "securityhub:ListOrganizationAdminAccounts"]
        Resource  = "*"
        Condition = { StringNotEquals = { "aws:RequestedRegion" = ["ap-northeast-1", "us-east-1"] } }
      },
    ]
    error_message = "plan の role の権限が、state と2つの Bucket の設定と identity root の resource と state の鍵の読み取りと、plan の出力の書き込みだけになっていません。"
  }

  assert {
    condition = jsondecode(aws_iam_role_policy.this["apply"].policy).Statement == [
      {
        Sid      = "ListStateBucket"
        Effect   = "Allow"
        Action   = "s3:ListBucket"
        Resource = "arn:aws:s3:::tabp-admin-tfstate-123456789012-ap-northeast-1-an"
      },
      {
        Sid      = "ReadStateBucketEncryption"
        Effect   = "Allow"
        Action   = "s3:GetEncryptionConfiguration"
        Resource = "arn:aws:s3:::tabp-admin-tfstate-123456789012-ap-northeast-1-an"
      },
      {
        Sid      = "WriteWorkloadState"
        Effect   = "Allow"
        Action   = ["s3:GetObject", "s3:PutObject"]
        Resource = "arn:aws:s3:::tabp-admin-tfstate-123456789012-ap-northeast-1-an/workload/terraform.tfstate"
      },
      {
        Sid      = "LockWorkloadState"
        Effect   = "Allow"
        Action   = ["s3:DeleteObject", "s3:GetObject", "s3:PutObject"]
        Resource = "arn:aws:s3:::tabp-admin-tfstate-123456789012-ap-northeast-1-an/workload/terraform.tfstate.tflock"
      },
      { Sid = "ListKeyAliases", Effect = "Allow", Action = "kms:ListAliases", Resource = "*" },
      {
        Sid      = "WriteWorkloadApplyOutput"
        Effect   = "Allow"
        Action   = "s3:PutObject"
        Resource = "arn:aws:s3:::tabp-admin-tfapply-123456789012-ap-northeast-1-an/apply/*"
      },
      {
        Effect = "Deny"
        Action = "*"
        Resource = [
          "arn:aws:iam::123456789012:role/tabp-admin-ci-*",
          "arn:aws:iam::123456789012:policy/tabp-admin-ci-*",
          aws_iam_openid_connect_provider.github.arn,
          "arn:aws:s3:::tabp-admin-tfstate-123456789012-ap-northeast-1-an/identity/terraform.tfstate",
          "arn:aws:s3:::tabp-admin-tfstate-123456789012-ap-northeast-1-an/identity/terraform.tfstate.tflock",
          "arn:aws:s3:::tabp-admin-tfplan-123456789012-ap-northeast-1-an",
          "arn:aws:s3:::tabp-admin-tfplan-123456789012-ap-northeast-1-an/*",
          "arn:aws:s3:::tabp-admin-tfapply-123456789012-ap-northeast-1-an",
          "arn:aws:iam::123456789012:group/break-glass/*",
          "arn:aws:iam::123456789012:role/break-glass/*",
          "arn:aws:iam::123456789012:user/break-glass/*",
          "arn:aws:ssm:ap-northeast-1:123456789012:parameter/tabp/organization-baseline/identity-center-principals",
          "arn:aws:iam::123456789012:role/aws-reserved/sso.amazonaws.com/*",
          "arn:aws:iam::123456789012:saml-provider/AWSSSO_*",
        ]
      },
      {
        Effect    = "Deny"
        NotAction = ["s3:GetEncryptionConfiguration", "s3:ListBucket"]
        Resource  = "arn:aws:s3:::tabp-admin-tfstate-123456789012-ap-northeast-1-an"
      },
      {
        Effect   = "Deny"
        Action   = "s3:DeleteObjectVersion"
        Resource = "arn:aws:s3:::tabp-admin-tfstate-123456789012-ap-northeast-1-an/*"
      },
      {
        Effect    = "Deny"
        NotAction = ["s3:PutObject"]
        Resource  = "arn:aws:s3:::tabp-admin-tfapply-123456789012-ap-northeast-1-an/*"
      },
      {
        Effect = "Deny"
        Action = [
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
        Resource = ["arn:aws:kms:ap-northeast-1:123456789012:key/1234abcd-12ab-34cd-56ef-1234567890ab", "arn:aws:kms:ap-northeast-1:123456789012:key/5678abcd-12ab-34cd-56ef-1234567890ab"]
      },
      {
        Effect = "Deny"
        Action = [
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
          "iam:UpdateAccountPasswordPolicy",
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
        Resource = "*"
      },
      { Sid = "DenyBoundaryRemoval", Effect = "Deny", Action = "iam:DeleteRolePermissionsBoundary", Resource = "*" },
      {
        Sid       = "DenyLockoutSafetyBypass"
        Effect    = "Deny"
        Action    = ["kms:CreateKey", "kms:PutKeyPolicy"]
        Resource  = "*"
        Condition = { Bool = { "kms:BypassPolicyLockoutSafetyCheck" = "true" } }
      },
      {
        Sid       = "DenyBootstrapAnomalyDetectionChange"
        Effect    = "Deny"
        Action    = ["ce:DeleteAnomalyMonitor", "ce:DeleteAnomalySubscription", "ce:UntagResource", "ce:UpdateAnomalyMonitor", "ce:UpdateAnomalySubscription"]
        Resource  = ["arn:aws:ce::123456789012:anomalymonitor/*", "arn:aws:ce::123456789012:anomalysubscription/*"]
        Condition = { Null = { "aws:ResourceTag/tabp:bootstrap" = "false" } }
      },
      {
        Sid       = "DenyBaselineOutsideRegions"
        Effect    = "Deny"
        Action    = ["access-analyzer:CreateAnalyzer", "access-analyzer:GetAnalyzer", "ec2:DescribeRegions", "ec2:DescribeVpcBlockPublicAccessOptions", "ec2:DescribeVpcs", "ec2:EnableEbsEncryptionByDefault", "ec2:GetEbsEncryptionByDefault", "ec2:ModifyVpcBlockPublicAccessOptions", "elasticmapreduce:GetBlockPublicAccessConfiguration", "elasticmapreduce:PutBlockPublicAccessConfiguration", "ssm:GetServiceSetting", "ssm:UpdateServiceSetting"]
        Resource  = "*"
        Condition = { StringNotEquals = { "aws:RequestedRegion" = ["ap-northeast-1", "ap-northeast-2", "ap-northeast-3", "ap-south-1", "ap-southeast-1", "ap-southeast-2", "ca-central-1", "eu-central-1", "eu-north-1", "eu-west-1", "eu-west-2", "eu-west-3", "sa-east-1", "us-east-1", "us-east-2", "us-west-1", "us-west-2"] } }
      },
      {
        Sid       = "DenyBaselineOutsideUsedRegions"
        Effect    = "Deny"
        Action    = ["config:DescribeConfigurationRecorderStatus", "config:DescribeConfigurationRecorders", "config:DescribeDeliveryChannels", "config:DescribeRetentionConfigurations", "config:PutConfigurationRecorder", "config:PutDeliveryChannel", "config:PutRetentionConfiguration", "config:StartConfigurationRecorder"]
        Resource  = "*"
        Condition = { StringNotEquals = { "aws:RequestedRegion" = ["ap-northeast-1", "us-east-1"] } }
      },
    ]
    error_message = "apply の role の権限が、init の前の暗号化の設定と alias の一覧と、workload の state と lock の読み書きと、apply の出力の書き込みと、bootstrap の構成物・identity の state・3つの Bucket・plan の出力・apply の出力の書き込みのほか・state の鍵の変更と、tag を持つ bootstrap の異常検知の変更の拒否になっていません。"
  }

  assert {
    condition = jsondecode(aws_iam_role_policy.apply_identity.policy).Statement == [
      {
        Sid    = "ReadBucketConfiguration"
        Effect = "Allow"
        Action = [
          "s3:ListBucket",
          "s3:GetAccelerateConfiguration",
          "s3:GetBucketAcl",
          "s3:GetBucketCORS",
          "s3:GetBucketLogging",
          "s3:GetBucketObjectLockConfiguration",
          "s3:GetBucketOwnershipControls",
          "s3:GetBucketPolicy",
          "s3:GetBucketPublicAccessBlock",
          "s3:GetBucketRequestPayment",
          "s3:GetBucketTagging",
          "s3:GetBucketVersioning",
          "s3:GetBucketWebsite",
          "s3:GetEncryptionConfiguration",
          "s3:GetLifecycleConfiguration",
          "s3:GetReplicationConfiguration",
          "s3:ListTagsForResource",
        ]
        Resource = [
          "arn:aws:s3:::tabp-admin-tfstate-123456789012-ap-northeast-1-an",
          "arn:aws:s3:::tabp-admin-tfplan-123456789012-ap-northeast-1-an",
          "arn:aws:s3:::tabp-admin-tfapply-123456789012-ap-northeast-1-an",
        ]
      },
      {
        Sid      = "WriteIdentityState"
        Effect   = "Allow"
        Action   = ["s3:GetObject", "s3:PutObject"]
        Resource = "arn:aws:s3:::tabp-admin-tfstate-123456789012-ap-northeast-1-an/identity/terraform.tfstate"
      },
      {
        Sid      = "LockIdentityState"
        Effect   = "Allow"
        Action   = ["s3:DeleteObject", "s3:GetObject", "s3:PutObject"]
        Resource = "arn:aws:s3:::tabp-admin-tfstate-123456789012-ap-northeast-1-an/identity/terraform.tfstate.tflock"
      },
      {
        Sid    = "ManageCiRoles"
        Effect = "Allow"
        Action = [
          "iam:CreateRole",
          "iam:DeleteRole",
          "iam:DeleteRolePolicy",
          "iam:DetachRolePolicy",
          "iam:GetRole",
          "iam:GetRolePolicy",
          "iam:ListAttachedRolePolicies",
          "iam:ListInstanceProfilesForRole",
          "iam:ListRolePolicies",
          "iam:ListRoleTags",
          "iam:PutRolePolicy",
          "iam:UpdateAssumeRolePolicy",
          "iam:UpdateRole",
          "iam:UpdateRoleDescription",
        ]
        Resource = [
          "arn:aws:iam::123456789012:role/tabp-admin-ci-apply",
          "arn:aws:iam::123456789012:role/tabp-admin-ci-apply-identity",
          "arn:aws:iam::123456789012:role/tabp-admin-ci-ops-apply",
          "arn:aws:iam::123456789012:role/tabp-admin-ci-ops-plan",
          "arn:aws:iam::123456789012:role/tabp-admin-ci-ops-verify",
          "arn:aws:iam::123456789012:role/tabp-admin-ci-plan",
          "arn:aws:iam::123456789012:role/tabp-admin-ci-unlock",
          "arn:aws:iam::123456789012:role/tabp-admin-ci-unlock-identity",
        ]
      },
      {
        Sid      = "ReadStateKey"
        Effect   = "Allow"
        Action   = ["kms:DescribeKey", "kms:GetKeyPolicy", "kms:GetKeyRotationStatus", "kms:ListResourceTags"]
        Resource = "arn:aws:kms:ap-northeast-1:123456789012:key/1234abcd-12ab-34cd-56ef-1234567890ab"
      },
      {
        Sid      = "ReadOutputKey"
        Effect   = "Allow"
        Action   = ["kms:DescribeKey", "kms:GetKeyPolicy", "kms:GetKeyRotationStatus", "kms:ListResourceTags"]
        Resource = "arn:aws:kms:ap-northeast-1:123456789012:key/5678abcd-12ab-34cd-56ef-1234567890ab"
      },
      {
        Sid       = "DenyLockoutSafetyBypass"
        Effect    = "Deny"
        Action    = ["kms:CreateKey", "kms:PutKeyPolicy"]
        Resource  = "*"
        Condition = { Bool = { "kms:BypassPolicyLockoutSafetyCheck" = "true" } }
      },
      {
        Sid      = "ReadGitHubProvider"
        Effect   = "Allow"
        Action   = ["iam:GetOpenIDConnectProvider", "iam:ListOpenIDConnectProviderTags"]
        Resource = aws_iam_openid_connect_provider.github.arn
      },
      { Sid = "ListKeyAliases", Effect = "Allow", Action = "kms:ListAliases", Resource = "*" },
      {
        Sid      = "WriteApplyOutput"
        Effect   = "Allow"
        Action   = "s3:PutObject"
        Resource = "arn:aws:s3:::tabp-admin-tfplan-123456789012-ap-northeast-1-an/apply/*"
      },
      {
        Sid    = "ManageCiPolicies"
        Effect = "Allow"
        Action = [
          "iam:GetPolicy",
          "iam:GetPolicyVersion",
          "iam:ListPolicyTags",
          "iam:ListPolicyVersions",
          "iam:CreatePolicy",
          "iam:CreatePolicyVersion",
          "iam:DeletePolicy",
          "iam:DeletePolicyVersion",
          "iam:SetDefaultPolicyVersion",
        ]
        Resource = [
          "arn:aws:iam::123456789012:policy/tabp-admin-ci-apply-identity-governance",
          "arn:aws:iam::123456789012:policy/tabp-admin-ci-apply-identity-governance-2",
          "arn:aws:iam::123456789012:policy/tabp-admin-ci-apply-identity-governance-3",
          "arn:aws:iam::123456789012:policy/tabp-admin-ci-apply-identity-governance-4",
          "arn:aws:iam::123456789012:policy/tabp-admin-ci-apply-identity-governance-5",
          "arn:aws:iam::123456789012:policy/tabp-admin-ci-apply-identity-governance-6",
          "arn:aws:iam::123456789012:policy/tabp-admin-ci-apply-identity-manage",
          "arn:aws:iam::123456789012:policy/tabp-admin-ci-apply-identity-members",
          "arn:aws:iam::123456789012:policy/tabp-admin-ci-apply-workload",
          "arn:aws:iam::123456789012:policy/tabp-admin-ci-apply-workload-2",
          "arn:aws:iam::123456789012:policy/tabp-admin-ci-apply-workload-3",
          "arn:aws:iam::123456789012:policy/tabp-admin-ci-apply-workload-read",
          "arn:aws:iam::123456789012:policy/tabp-admin-ci-apply-workload-read-2",
          "arn:aws:iam::123456789012:policy/tabp-admin-ci-boundary-ops-notification",
          "arn:aws:iam::123456789012:policy/tabp-admin-ci-governance-read",
          "arn:aws:iam::123456789012:policy/tabp-admin-ci-governance-read-2",
          "arn:aws:iam::123456789012:policy/tabp-admin-ci-governance-read-3",
        ]
      },
      {
        Sid      = "AttachApplyIdentityPolicies"
        Effect   = "Allow"
        Action   = "iam:AttachRolePolicy"
        Resource = "arn:aws:iam::123456789012:role/tabp-admin-ci-apply-identity"
        Condition = {
          ArnEquals = { "iam:PolicyARN" = ["arn:aws:iam::123456789012:policy/tabp-admin-ci-apply-identity-manage", "arn:aws:iam::123456789012:policy/tabp-admin-ci-apply-identity-governance", "arn:aws:iam::123456789012:policy/tabp-admin-ci-apply-identity-governance-2", "arn:aws:iam::123456789012:policy/tabp-admin-ci-apply-identity-governance-5", "arn:aws:iam::123456789012:policy/tabp-admin-ci-apply-identity-governance-6", "arn:aws:iam::123456789012:policy/tabp-admin-ci-apply-identity-members", "arn:aws:iam::123456789012:policy/tabp-admin-ci-governance-read", "arn:aws:iam::123456789012:policy/tabp-admin-ci-governance-read-2", "arn:aws:iam::123456789012:policy/tabp-admin-ci-governance-read-3", "arn:aws:iam::123456789012:policy/tabp-admin-ci-apply-identity-governance-3", "arn:aws:iam::123456789012:policy/tabp-admin-ci-apply-identity-governance-4"] }
        }
      },
      {
        Sid      = "ReadChatbotServiceLinkedRole"
        Effect   = "Allow"
        Action   = "iam:GetRole"
        Resource = "arn:aws:iam::123456789012:role/aws-service-role/management.chatbot.amazonaws.com/AWSServiceRoleForAWSChatbot"
      },
    ]
    error_message = "apply-identity の role の inline policy が、決定21 の核（identity の state と lock の読み書き、CI の role と policy の管理、自分の role への付与、identity root の構成物の読み取り、apply の出力の書き込み）だけになっていません。"
  }

  assert {
    condition     = aws_iam_policy.manage.name == "tabp-admin-ci-apply-identity-manage"
    error_message = "apply-identity の role の manage の policy の名前が <name_prefix>-ci-apply-identity-manage になっていません。"
  }

  # deployment-identity/ADR-0201 決定21。
  assert {
    condition = jsondecode(aws_iam_policy.manage.policy).Statement == [
      {
        Sid    = "ConfigureBuckets"
        Effect = "Allow"
        Action = [
          "s3:DeleteBucketPolicy",
          "s3:PutBucketOwnershipControls",
          "s3:PutBucketPolicy",
          "s3:PutBucketPublicAccessBlock",
          "s3:PutBucketVersioning",
          "s3:PutEncryptionConfiguration",
          "s3:PutLifecycleConfiguration",
        ]
        Resource = [
          "arn:aws:s3:::tabp-admin-tfstate-123456789012-ap-northeast-1-an",
          "arn:aws:s3:::tabp-admin-tfplan-123456789012-ap-northeast-1-an",
          "arn:aws:s3:::tabp-admin-tfapply-123456789012-ap-northeast-1-an",
        ]
      },
      {
        Sid      = "CreateApplyOutputBucket"
        Effect   = "Allow"
        Action   = "s3:CreateBucket"
        Resource = "arn:aws:s3:::tabp-admin-tfapply-123456789012-ap-northeast-1-an"
      },
      {
        Sid    = "ManageGitHubProvider"
        Effect = "Allow"
        Action = [
          "iam:AddClientIDToOpenIDConnectProvider",
          "iam:CreateOpenIDConnectProvider",
          "iam:DeleteOpenIDConnectProvider",
          "iam:RemoveClientIDFromOpenIDConnectProvider",
          "iam:UpdateOpenIDConnectProviderThumbprint",
        ]
        Resource = aws_iam_openid_connect_provider.github.arn
      },
      {
        Sid      = "ManageStateKey"
        Effect   = "Allow"
        Action   = ["kms:EnableKeyRotation", "kms:PutKeyPolicy"]
        Resource = "arn:aws:kms:ap-northeast-1:123456789012:key/1234abcd-12ab-34cd-56ef-1234567890ab"
      },
      {
        Sid      = "ManageOutputKey"
        Effect   = "Allow"
        Action   = ["kms:EnableKeyRotation", "kms:PutKeyPolicy"]
        Resource = "arn:aws:kms:ap-northeast-1:123456789012:key/5678abcd-12ab-34cd-56ef-1234567890ab"
      },
      {
        Sid       = "CreateChatbotServiceLinkedRole"
        Effect    = "Allow"
        Action    = "iam:CreateServiceLinkedRole"
        Resource  = "arn:aws:iam::123456789012:role/aws-service-role/management.chatbot.amazonaws.com/AWSServiceRoleForAWSChatbot"
        Condition = { StringEquals = { "iam:AWSServiceName" = "management.chatbot.amazonaws.com" } }
      },
      {
        Sid      = "UpdateChatbotServiceLinkedRole"
        Effect   = "Allow"
        Action   = "iam:UpdateRole"
        Resource = "arn:aws:iam::123456789012:role/aws-service-role/management.chatbot.amazonaws.com/AWSServiceRoleForAWSChatbot"
      },
      {
        Sid       = "AttachApplyWorkloadPolicy"
        Effect    = "Allow"
        Action    = "iam:AttachRolePolicy"
        Resource  = "arn:aws:iam::123456789012:role/tabp-admin-ci-apply"
        Condition = { ArnEquals = { "iam:PolicyARN" = ["arn:aws:iam::123456789012:policy/tabp-admin-ci-apply-workload", "arn:aws:iam::123456789012:policy/tabp-admin-ci-apply-workload-read", "arn:aws:iam::123456789012:policy/tabp-admin-ci-apply-workload-2", "arn:aws:iam::123456789012:policy/tabp-admin-ci-apply-workload-read-2", "arn:aws:iam::123456789012:policy/tabp-admin-ci-apply-workload-3"] } }
      },
      {
        Sid       = "AttachPlanReadPolicy"
        Effect    = "Allow"
        Action    = "iam:AttachRolePolicy"
        Resource  = "arn:aws:iam::123456789012:role/tabp-admin-ci-plan"
        Condition = { ArnEquals = { "iam:PolicyARN" = ["arn:aws:iam::123456789012:policy/tabp-admin-ci-apply-workload-read", "arn:aws:iam::123456789012:policy/tabp-admin-ci-apply-workload-read-2", "arn:aws:iam::123456789012:policy/tabp-admin-ci-governance-read", "arn:aws:iam::123456789012:policy/tabp-admin-ci-governance-read-2", "arn:aws:iam::123456789012:policy/tabp-admin-ci-governance-read-3"] } }
      },
    ]
    error_message = "apply-identity の role の manage の policy の文書が、3つの Bucket の設定、apply の出力の Bucket の作成、OIDC provider の管理、state の鍵の rotation と Key Policy の設定、出力の鍵と alias の作成、Chatbot の service-linked role の作成と description の更新、apply と plan の role への付与だけになっていません。"
  }

  assert {
    condition = jsondecode(aws_iam_role_policy.this["unlock_identity"].policy).Statement == [
      {
        Sid       = "ListIdentityLock"
        Effect    = "Allow"
        Action    = "s3:ListBucket"
        Resource  = "arn:aws:s3:::tabp-admin-tfstate-123456789012-ap-northeast-1-an"
        Condition = { StringEquals = { "s3:prefix" = "identity/terraform.tfstate.tflock" } }
      },
      { Sid = "RemoveIdentityLock", Effect = "Allow", Action = ["s3:DeleteObject", "s3:GetObject"], Resource = "arn:aws:s3:::tabp-admin-tfstate-123456789012-ap-northeast-1-an/identity/terraform.tfstate.tflock" },
    ]
    error_message = "unlock-identity の role の権限が、identity root の lock file の一覧・読み取り・削除だけになっていません。"
  }

  assert {
    condition = jsondecode(aws_iam_role_policy.this["unlock"].policy).Statement == [
      {
        Sid       = "ListWorkloadLock"
        Effect    = "Allow"
        Action    = "s3:ListBucket"
        Resource  = "arn:aws:s3:::tabp-admin-tfstate-123456789012-ap-northeast-1-an"
        Condition = { StringEquals = { "s3:prefix" = "workload/terraform.tfstate.tflock" } }
      },
      { Sid = "RemoveWorkloadLock", Effect = "Allow", Action = ["s3:DeleteObject", "s3:GetObject"], Resource = "arn:aws:s3:::tabp-admin-tfstate-123456789012-ap-northeast-1-an/workload/terraform.tfstate.tflock" },
    ]
    error_message = "unlock の role の権限が、workload root の lock file の一覧・読み取り・削除だけになっていません。"
  }

  assert {
    condition = [
      [aws_iam_role_policy.this["plan"].name, aws_iam_role_policy.this["plan"].role],
      [aws_iam_role_policy.this["apply"].name, aws_iam_role_policy.this["apply"].role],
      [aws_iam_role_policy.apply_identity.name, aws_iam_role_policy.apply_identity.role],
      [aws_iam_role_policy.this["unlock"].name, aws_iam_role_policy.this["unlock"].role],
      [aws_iam_role_policy.this["unlock_identity"].name, aws_iam_role_policy.this["unlock_identity"].role],
      ] == [
      ["plan", aws_iam_role.this["plan"].name],
      ["apply", aws_iam_role.this["apply"].name],
      ["apply_identity", aws_iam_role.apply_identity.name],
      ["unlock", aws_iam_role.this["unlock"].name],
      ["unlock_identity", aws_iam_role.this["unlock_identity"].name],
    ]
    error_message = "inline policy が、役割の名前で、その役割の role に付いていません。"
  }

  assert {
    condition = [
      [aws_iam_role_policies_exclusive.this["plan"].role_name, aws_iam_role_policies_exclusive.this["plan"].policy_names],
      [aws_iam_role_policies_exclusive.this["apply"].role_name, aws_iam_role_policies_exclusive.this["apply"].policy_names],
      [aws_iam_role_policies_exclusive.this["apply_identity"].role_name, aws_iam_role_policies_exclusive.this["apply_identity"].policy_names],
      [aws_iam_role_policies_exclusive.this["unlock"].role_name, aws_iam_role_policies_exclusive.this["unlock"].policy_names],
      [aws_iam_role_policies_exclusive.this["unlock_identity"].role_name, aws_iam_role_policies_exclusive.this["unlock_identity"].policy_names],
      ] == [
      [aws_iam_role.this["plan"].name, toset(["plan"])],
      [aws_iam_role.this["apply"].name, toset(["apply"])],
      [aws_iam_role.apply_identity.name, toset(["apply_identity"])],
      [aws_iam_role.this["unlock"].name, toset(["unlock"])],
      [aws_iam_role.this["unlock_identity"].name, toset(["unlock_identity"])],
    ]
    error_message = "role の inline policy が、その役割の policy の1つだけに限られていません。"
  }

  assert {
    condition = jsonencode([
      [aws_iam_role_policy_attachments_exclusive.this["plan"].role_name, sort(tolist(aws_iam_role_policy_attachments_exclusive.this["plan"].policy_arns))],
      [aws_iam_role_policy_attachments_exclusive.this["apply"].role_name, sort(tolist(aws_iam_role_policy_attachments_exclusive.this["apply"].policy_arns))],
      [aws_iam_role_policy_attachments_exclusive.this["apply_identity"].role_name, sort(tolist(aws_iam_role_policy_attachments_exclusive.this["apply_identity"].policy_arns))],
      [aws_iam_role_policy_attachments_exclusive.this["unlock"].role_name, sort(tolist(aws_iam_role_policy_attachments_exclusive.this["unlock"].policy_arns))],
      [aws_iam_role_policy_attachments_exclusive.this["unlock_identity"].role_name, sort(tolist(aws_iam_role_policy_attachments_exclusive.this["unlock_identity"].policy_arns))],
      ]) == jsonencode([
      [aws_iam_role.this["plan"].name, ["arn:aws:iam::123456789012:policy/tabp-admin-ci-apply-workload-read", "arn:aws:iam::123456789012:policy/tabp-admin-ci-apply-workload-read-2", "arn:aws:iam::123456789012:policy/tabp-admin-ci-governance-read", "arn:aws:iam::123456789012:policy/tabp-admin-ci-governance-read-3"]],
      [aws_iam_role.this["apply"].name, ["arn:aws:iam::123456789012:policy/tabp-admin-ci-apply-workload", "arn:aws:iam::123456789012:policy/tabp-admin-ci-apply-workload-2", "arn:aws:iam::123456789012:policy/tabp-admin-ci-apply-workload-3", "arn:aws:iam::123456789012:policy/tabp-admin-ci-apply-workload-read", "arn:aws:iam::123456789012:policy/tabp-admin-ci-apply-workload-read-2"]],
      [aws_iam_role.apply_identity.name, ["arn:aws:iam::123456789012:policy/tabp-admin-ci-apply-identity-governance", "arn:aws:iam::123456789012:policy/tabp-admin-ci-apply-identity-governance-2", "arn:aws:iam::123456789012:policy/tabp-admin-ci-apply-identity-governance-5", "arn:aws:iam::123456789012:policy/tabp-admin-ci-apply-identity-governance-6", "arn:aws:iam::123456789012:policy/tabp-admin-ci-apply-identity-manage", "arn:aws:iam::123456789012:policy/tabp-admin-ci-apply-identity-members", "arn:aws:iam::123456789012:policy/tabp-admin-ci-governance-read", "arn:aws:iam::123456789012:policy/tabp-admin-ci-governance-read-3"]],
      [aws_iam_role.this["unlock"].name, []],
      [aws_iam_role.this["unlock_identity"].name, []],
    ])
    error_message = "managed policy が、plan の role の workload の読み取りの policy と、apply の role の workload の policy と、apply-identity の role の manage の policy と、管理アカウントの apply-identity の role の統制の policy と、管理アカウントの plan と apply-identity の role の統制の読み取りの policy と委任管理者の指定の読み取りの policy だけになっていません。"
  }

  assert {
    condition = jsonencode([
      [aws_iam_role_policy_attachment.workload.role, aws_iam_role_policy_attachment.workload.policy_arn],
      [aws_iam_role_policy_attachment.workload_read.role, aws_iam_role_policy_attachment.workload_read.policy_arn],
      [aws_iam_role_policy_attachment.workload_2.role, aws_iam_role_policy_attachment.workload_2.policy_arn],
      [aws_iam_role_policy_attachment.workload_read_2.role, aws_iam_role_policy_attachment.workload_read_2.policy_arn],
      [aws_iam_role_policy_attachment.workload_3.role, aws_iam_role_policy_attachment.workload_3.policy_arn],
      [aws_iam_role_policy_attachment.plan_workload_read.role, aws_iam_role_policy_attachment.plan_workload_read.policy_arn],
      [aws_iam_role_policy_attachment.plan_workload_read_2.role, aws_iam_role_policy_attachment.plan_workload_read_2.policy_arn],
      [aws_iam_role_policy_attachment.manage.role, aws_iam_role_policy_attachment.manage.policy_arn],
      [aws_iam_role_policy_attachment.governance[0].role, aws_iam_role_policy_attachment.governance[0].policy_arn],
      [aws_iam_role_policy_attachment.governance_2[0].role, aws_iam_role_policy_attachment.governance_2[0].policy_arn],
      [aws_iam_role_policy_attachment.governance_5[0].role, aws_iam_role_policy_attachment.governance_5[0].policy_arn],
      [aws_iam_role_policy_attachment.governance_6[0].role, aws_iam_role_policy_attachment.governance_6[0].policy_arn],
      [aws_iam_role_policy_attachment.members[0].role, aws_iam_role_policy_attachment.members[0].policy_arn],
      [aws_iam_role_policy_attachment.governance_read[0].role, aws_iam_role_policy_attachment.governance_read[0].policy_arn],
      [aws_iam_role_policy_attachment.plan_governance_read[0].role, aws_iam_role_policy_attachment.plan_governance_read[0].policy_arn],
      [aws_iam_role_policy_attachment.governance_read_3[0].role, aws_iam_role_policy_attachment.governance_read_3[0].policy_arn],
      [aws_iam_role_policy_attachment.plan_governance_read_3[0].role, aws_iam_role_policy_attachment.plan_governance_read_3[0].policy_arn],
      ]) == jsonencode([
      [aws_iam_role.this["apply"].name, "arn:aws:iam::123456789012:policy/tabp-admin-ci-apply-workload"],
      [aws_iam_role.this["apply"].name, "arn:aws:iam::123456789012:policy/tabp-admin-ci-apply-workload-read"],
      [aws_iam_role.this["apply"].name, "arn:aws:iam::123456789012:policy/tabp-admin-ci-apply-workload-2"],
      [aws_iam_role.this["apply"].name, "arn:aws:iam::123456789012:policy/tabp-admin-ci-apply-workload-read-2"],
      [aws_iam_role.this["apply"].name, "arn:aws:iam::123456789012:policy/tabp-admin-ci-apply-workload-3"],
      [aws_iam_role.this["plan"].name, "arn:aws:iam::123456789012:policy/tabp-admin-ci-apply-workload-read"],
      [aws_iam_role.this["plan"].name, "arn:aws:iam::123456789012:policy/tabp-admin-ci-apply-workload-read-2"],
      [aws_iam_role.apply_identity.name, "arn:aws:iam::123456789012:policy/tabp-admin-ci-apply-identity-manage"],
      [aws_iam_role.apply_identity.name, "arn:aws:iam::123456789012:policy/tabp-admin-ci-apply-identity-governance"],
      [aws_iam_role.apply_identity.name, "arn:aws:iam::123456789012:policy/tabp-admin-ci-apply-identity-governance-2"],
      [aws_iam_role.apply_identity.name, "arn:aws:iam::123456789012:policy/tabp-admin-ci-apply-identity-governance-5"],
      [aws_iam_role.apply_identity.name, "arn:aws:iam::123456789012:policy/tabp-admin-ci-apply-identity-governance-6"],
      [aws_iam_role.apply_identity.name, "arn:aws:iam::123456789012:policy/tabp-admin-ci-apply-identity-members"],
      [aws_iam_role.apply_identity.name, "arn:aws:iam::123456789012:policy/tabp-admin-ci-governance-read"],
      [aws_iam_role.this["plan"].name, "arn:aws:iam::123456789012:policy/tabp-admin-ci-governance-read"],
      [aws_iam_role.apply_identity.name, "arn:aws:iam::123456789012:policy/tabp-admin-ci-governance-read-3"],
      [aws_iam_role.this["plan"].name, "arn:aws:iam::123456789012:policy/tabp-admin-ci-governance-read-3"],
    ])
    error_message = "workload の policy と plan の role の読み取りの policy と manage と統制の policy と統制の読み取りの policy を付けるのが、それぞれの role への attachment になっていません。"
  }

  assert {
    condition = alltrue(concat(
      [for r in concat(values(aws_iam_role.this), [aws_iam_role.apply_identity]) : startswith(r.name, "${var.name_prefix}-ci-")],
      [for a in flatten([for s in concat(jsondecode(aws_iam_policy.manage.policy).Statement, jsondecode(aws_iam_role_policy.apply_identity.policy).Statement) : s.Condition.ArnEquals["iam:PolicyARN"] if contains(["AttachApplyWorkloadPolicy", "AttachPlanReadPolicy", "AttachApplyIdentityPolicies"], try(s.Sid, ""))]) : startswith(a, "arn:aws:iam::123456789012:policy/${var.name_prefix}-ci-")],
      [for p in values(aws_iam_policy.boundary) : startswith(p.name, "${var.name_prefix}-ci-")],
    ))
    error_message = "CI の role か customer managed policy の名前が `<name_prefix>-ci-` で始まらず、apply の role の CI の名前の Deny の pattern に入りません。"
  }

  # deployment-identity/ADR-0201 決定13・14・17。
  assert {
    condition = jsondecode(aws_iam_policy.workload_read.policy).Statement == [
      {
        Sid      = "ReadWorkloadTopics"
        Effect   = "Allow"
        Action   = ["sns:GetTopicAttributes", "sns:ListTagsForResource"]
        Resource = ["arn:aws:sns:ap-northeast-1:123456789012:tabp-admin-ops-notification", "arn:aws:sns:us-east-1:123456789012:tabp-admin-ops-notification-us-east-1"]
      },
      {
        Sid      = "ReadWorkloadKeys"
        Effect   = "Allow"
        Action   = ["kms:DescribeKey", "kms:GetKeyPolicy", "kms:GetKeyRotationStatus", "kms:ListResourceTags"]
        Resource = ["arn:aws:kms:ap-northeast-1:123456789012:key/*", "arn:aws:kms:us-east-1:123456789012:key/*"]
        Condition = {
          Bool         = { "kms:MultiRegion" = "false" }
          StringEquals = { "kms:KeyOrigin" = "AWS_KMS", "kms:KeySpec" = "SYMMETRIC_DEFAULT", "kms:KeyUsage" = "ENCRYPT_DECRYPT" }
        }
      },
      {
        Sid    = "ReadWorkloadSchedules"
        Effect = "Allow"
        Action = ["scheduler:GetSchedule", "scheduler:GetScheduleGroup", "scheduler:ListTagsForResource"]
        Resource = [
          "arn:aws:scheduler:ap-northeast-1:123456789012:schedule-group/tabp-admin-ops-heartbeat",
          "arn:aws:scheduler:ap-northeast-1:123456789012:schedule/tabp-admin-ops-heartbeat/tabp-admin-ops-heartbeat",
          "arn:aws:scheduler:us-east-1:123456789012:schedule-group/tabp-admin-ops-us-east-1",
          "arn:aws:scheduler:us-east-1:123456789012:schedule/tabp-admin-ops-us-east-1/tabp-admin-ops-us-east-1",
        ]
      },
      { Sid = "DescribeChatConfigurations", Effect = "Allow", Action = "chatbot:DescribeSlackChannelConfigurations", Resource = "*" },
      { Sid = "ReadWorkloadPolicies", Effect = "Allow", Action = ["iam:GetPolicy", "iam:GetPolicyVersion"], Resource = ["arn:aws:iam::123456789012:policy/tabp-admin-ops-chat-read"] },
      {
        Sid      = "ReadChatbotServiceLinkedRole"
        Effect   = "Allow"
        Action   = "iam:GetRole"
        Resource = "arn:aws:iam::123456789012:role/aws-service-role/management.chatbot.amazonaws.com/AWSServiceRoleForAWSChatbot"
      },
      { Sid = "ReadAlternateContact", Effect = "Allow", Action = "account:GetAlternateContact", Resource = "arn:aws:account::123456789012:account" },
      { Sid = "ReadConfigServiceLinkedRole", Effect = "Allow", Action = "iam:GetRole", Resource = "arn:aws:iam::123456789012:role/aws-service-role/config.amazonaws.com/AWSServiceRoleForConfig" },
      { Sid = "ReadAccountPublicAccessBlock", Effect = "Allow", Action = "s3:GetAccountPublicAccessBlock", Resource = "*" },
      { Sid = "ReadPasswordPolicy", Effect = "Allow", Action = "iam:GetAccountPasswordPolicy", Resource = "*" },
      {
        Sid      = "ReadConfigRecorders"
        Effect   = "Allow"
        Action   = ["config:DescribeConfigurationRecorderStatus", "config:DescribeConfigurationRecorders"]
        Resource = "arn:aws:config:*:123456789012:configuration-recorder/tabp-admin/*"
      },
      { Sid = "ReadAnalyzers", Effect = "Allow", Action = "access-analyzer:GetAnalyzer", Resource = "arn:aws:access-analyzer:*:123456789012:analyzer/tabp-admin-external" },
      {
        Sid    = "ReadSsmServiceSettings"
        Effect = "Allow"
        Action = "ssm:GetServiceSetting"
        Resource = [
          "arn:aws:ssm:*:123456789012:servicesetting/ssm/documents/console/public-sharing-permission",
          "arn:aws:ssm:*:123456789012:servicesetting/ssm/automation/customer-script-log-destination",
        ]
      },
      { Sid = "ReadDeliveryChannels", Effect = "Allow", Action = "config:DescribeDeliveryChannels", Resource = "*" },
      { Sid = "ReadRetentionConfigurations", Effect = "Allow", Action = "config:DescribeRetentionConfigurations", Resource = "*" },
      { Sid = "ReadEbsEncryptionByDefault", Effect = "Allow", Action = "ec2:GetEbsEncryptionByDefault", Resource = "*", Condition = { StringEquals = { "ec2:Region" = ["ap-northeast-1", "ap-northeast-2", "ap-northeast-3", "ap-south-1", "ap-southeast-1", "ap-southeast-2", "ca-central-1", "eu-central-1", "eu-north-1", "eu-west-1", "eu-west-2", "eu-west-3", "sa-east-1", "us-east-1", "us-east-2", "us-west-1", "us-west-2"] } } },
      { Sid = "DescribeRegions", Effect = "Allow", Action = "ec2:DescribeRegions", Resource = "*", Condition = { StringEquals = { "ec2:Region" = ["ap-northeast-1", "ap-northeast-2", "ap-northeast-3", "ap-south-1", "ap-southeast-1", "ap-southeast-2", "ca-central-1", "eu-central-1", "eu-north-1", "eu-west-1", "eu-west-2", "eu-west-3", "sa-east-1", "us-east-1", "us-east-2", "us-west-1", "us-west-2"] } } },
      { Sid = "ReadVpcBlockPublicAccess", Effect = "Allow", Action = "ec2:DescribeVpcBlockPublicAccessOptions", Resource = "*", Condition = { StringEquals = { "ec2:Region" = ["ap-northeast-1", "ap-northeast-2", "ap-northeast-3", "ap-south-1", "ap-southeast-1", "ap-southeast-2", "ca-central-1", "eu-central-1", "eu-north-1", "eu-west-1", "eu-west-2", "eu-west-3", "sa-east-1", "us-east-1", "us-east-2", "us-west-1", "us-west-2"] } } },
      { Sid = "ReadDefaultVpcs", Effect = "Allow", Action = "ec2:DescribeVpcs", Resource = "*", Condition = { StringEquals = { "ec2:Region" = ["ap-northeast-1", "ap-northeast-2", "ap-northeast-3", "ap-south-1", "ap-southeast-1", "ap-southeast-2", "ca-central-1", "eu-central-1", "eu-north-1", "eu-west-1", "eu-west-2", "eu-west-3", "sa-east-1", "us-east-1", "us-east-2", "us-west-1", "us-west-2"] } } },
      { Sid = "ReadEmrBlockPublicAccess", Effect = "Allow", Action = "elasticmapreduce:GetBlockPublicAccessConfiguration", Resource = "*" },
    ]
    error_message = "workload の読み取りの policy が、workload の usecase と account-baseline の読み取りの文になっていません。"
  }

  assert {
    condition = [for s in jsondecode(aws_iam_policy.workload_read_2.policy).Statement : s if contains(["ReadWorkloadBudgets", "ReadAnomalyDetection"], s.Sid)] == [
      {
        Sid      = "ReadWorkloadBudgets"
        Effect   = "Allow"
        Action   = ["budgets:ListTagsForResource", "budgets:ViewBudget"]
        Resource = "arn:aws:budgets::123456789012:budget/tabp-admin-monthly-cost"
      },
      {
        Sid      = "ReadAnomalyDetection"
        Effect   = "Allow"
        Action   = ["ce:GetAnomalyMonitors", "ce:GetAnomalySubscriptions", "ce:ListTagsForResource"]
        Resource = ["arn:aws:ce::123456789012:anomalymonitor/*", "arn:aws:ce::123456789012:anomalysubscription/*"]
      },
    ]
    error_message = "apply と plan の role の finops の読み取りが、workload-read-2 の決めた Action・Resource の2文になっていません。"
  }

  # 決定21 で文を同じ role の同じ役割の policy へ移しても、workload-read と workload-read-2 を合わせた文の集合は変えない。
  assert {
    condition     = sort(concat([for s in jsondecode(aws_iam_policy.workload_read.policy).Statement : s.Sid], [for s in jsondecode(aws_iam_policy.workload_read_2.policy).Statement : s.Sid])) == tolist(["DescribeChatConfigurations", "DescribeLogGroups", "DescribeLogResourcePolicies", "DescribeRegions", "ReadAccountIdsParameterForWorkload", "ReadAccountPublicAccessBlock", "ReadAlternateContact", "ReadAnalyzers", "ReadAnomalyDetection", "ReadChatbotServiceLinkedRole", "ReadConfigRecorders", "ReadConfigServiceLinkedRole", "ReadDefaultVpcs", "ReadDeliveryChannels", "ReadEbsEncryptionByDefault", "ReadEmrBlockPublicAccess", "ReadPasswordPolicy", "ReadRetentionConfigurations", "ReadSecurityContactParameter", "ReadSsmServiceSettings", "ReadVpcBlockPublicAccess", "ReadWorkloadBudgets", "ReadWorkloadKeys", "ReadWorkloadPolicies", "ReadWorkloadRoles", "ReadWorkloadSchedules", "ReadWorkloadTopics"])
    error_message = "workload-read と workload-read-2 を合わせた文の Sid が、決めた集合（重複なし）になっていません。"
  }

  # 管理アカウントでは account-ids の読みを足し、log-archive の ID を受けなければ鍵の DescribeKey を置かない（deployment-identity/ADR-0201 決定17）。
  assert {
    condition = aws_iam_policy.workload_read_2.name == "tabp-admin-ci-apply-workload-read-2" && [for s in jsondecode(aws_iam_policy.workload_read_2.policy).Statement : s if contains(["ReadSecurityContactParameter", "ReadAccountIdsParameterForWorkload", "DescribeLogArchiveKeys", "DescribeOrganization"], s.Sid)] == [
      { Sid = "ReadSecurityContactParameter", Effect = "Allow", Action = "ssm:GetParameter", Resource = "arn:aws:ssm:ap-northeast-1:123456789012:parameter/tabp/account-baseline/security-contact" },
      { Sid = "ReadAccountIdsParameterForWorkload", Effect = "Allow", Action = "ssm:GetParameter", Resource = "arn:aws:ssm:ap-northeast-1:123456789012:parameter/tabp/organization-baseline/account-ids" },
    ]
    error_message = "管理アカウントの workload の2つ目の読み取りの policy の名前か文が違います。"
  }

  # account-baseline と finops の管理（決定13・17）。admin の password policy は organization-baseline が持つので含めない（決定5）。
  assert {
    condition = jsondecode(aws_iam_policy.workload_2.policy).Statement == [
      {
        Sid      = "PutAlternateContact"
        Effect   = "Allow"
        Action   = "account:PutAlternateContact"
        Resource = "arn:aws:account::123456789012:account"
        Condition = {
          "ForAllValues:StringEquals" = { "account:AlternateContactTypes" = "SECURITY" }
          Null                        = { "account:AlternateContactTypes" = "false" }
        }
      },
      {
        Sid       = "CreateConfigServiceLinkedRole"
        Effect    = "Allow"
        Action    = "iam:CreateServiceLinkedRole"
        Resource  = "arn:aws:iam::123456789012:role/aws-service-role/config.amazonaws.com/AWSServiceRoleForConfig"
        Condition = { StringEquals = { "iam:AWSServiceName" = "config.amazonaws.com" } }
      },
      {
        Sid       = "CreateAnalyzerServiceLinkedRole"
        Effect    = "Allow"
        Action    = "iam:CreateServiceLinkedRole"
        Resource  = "arn:aws:iam::123456789012:role/aws-service-role/access-analyzer.amazonaws.com/AWSServiceRoleForAccessAnalyzer"
        Condition = { StringEquals = { "iam:AWSServiceName" = "access-analyzer.amazonaws.com" } }
      },
      {
        Sid       = "PassConfigServiceLinkedRole"
        Effect    = "Allow"
        Action    = "iam:PassRole"
        Resource  = "arn:aws:iam::123456789012:role/aws-service-role/config.amazonaws.com/AWSServiceRoleForConfig"
        Condition = { StringEquals = { "iam:PassedToService" = "config.amazonaws.com" } }
      },
      { Sid = "PutAccountPublicAccessBlock", Effect = "Allow", Action = "s3:PutAccountPublicAccessBlock", Resource = "*" },
      {
        Sid      = "ManageConfigRecorders"
        Effect   = "Allow"
        Action   = ["config:PutConfigurationRecorder", "config:StartConfigurationRecorder"]
        Resource = "arn:aws:config:*:123456789012:configuration-recorder/tabp-admin/*"
      },
      { Sid = "CreateAnalyzers", Effect = "Allow", Action = "access-analyzer:CreateAnalyzer", Resource = "arn:aws:access-analyzer:*:123456789012:analyzer/tabp-admin-external" },
      {
        Sid    = "UpdateSsmServiceSettings"
        Effect = "Allow"
        Action = "ssm:UpdateServiceSetting"
        Resource = [
          "arn:aws:ssm:*:123456789012:servicesetting/ssm/documents/console/public-sharing-permission",
          "arn:aws:ssm:*:123456789012:servicesetting/ssm/automation/customer-script-log-destination",
        ]
      },
      { Sid = "PutDeliveryChannels", Effect = "Allow", Action = "config:PutDeliveryChannel", Resource = "*" },
      { Sid = "PutRetentionConfigurations", Effect = "Allow", Action = "config:PutRetentionConfiguration", Resource = "*" },
      { Sid = "EnableEbsEncryptionByDefault", Effect = "Allow", Action = "ec2:EnableEbsEncryptionByDefault", Resource = "*", Condition = { StringEquals = { "ec2:Region" = ["ap-northeast-1", "ap-northeast-2", "ap-northeast-3", "ap-south-1", "ap-southeast-1", "ap-southeast-2", "ca-central-1", "eu-central-1", "eu-north-1", "eu-west-1", "eu-west-2", "eu-west-3", "sa-east-1", "us-east-1", "us-east-2", "us-west-1", "us-west-2"] } } },
      { Sid = "ModifyVpcBlockPublicAccess", Effect = "Allow", Action = "ec2:ModifyVpcBlockPublicAccessOptions", Resource = "*", Condition = { StringEquals = { "ec2:Region" = ["ap-northeast-1", "ap-northeast-2", "ap-northeast-3", "ap-south-1", "ap-southeast-1", "ap-southeast-2", "ca-central-1", "eu-central-1", "eu-north-1", "eu-west-1", "eu-west-2", "eu-west-3", "sa-east-1", "us-east-1", "us-east-2", "us-west-1", "us-west-2"] } } },
      { Sid = "PutEmrBlockPublicAccess", Effect = "Allow", Action = "elasticmapreduce:PutBlockPublicAccessConfiguration", Resource = "*" },
      {
        Sid      = "ManageWorkloadBudgets"
        Effect   = "Allow"
        Action   = "budgets:ModifyBudget"
        Resource = "arn:aws:budgets::123456789012:budget/tabp-admin-monthly-cost"
      },
      { Sid = "CreateAnomalyMonitors", Effect = "Allow", Action = "ce:CreateAnomalyMonitor", Resource = "*", Condition = { Null = { "aws:TagKeys" = "true" } } },
      { Sid = "CreateAnomalySubscriptions", Effect = "Allow", Action = "ce:CreateAnomalySubscription", Resource = "*", Condition = { Null = { "aws:TagKeys" = "true" } } },
      {
        Sid      = "ManageAnomalyDetection"
        Effect   = "Allow"
        Action   = ["ce:DeleteAnomalyMonitor", "ce:DeleteAnomalySubscription", "ce:UpdateAnomalyMonitor", "ce:UpdateAnomalySubscription"]
        Resource = ["arn:aws:ce::123456789012:anomalymonitor/*", "arn:aws:ce::123456789012:anomalysubscription/*"]
      },
    ]
    error_message = "apply の role の account-baseline と finops の管理の policy が、決めた Action・Resource・条件の文になっていません。"
  }

  assert {
    condition = jsondecode(aws_iam_policy.workload.policy).Statement == concat(
      [
        {
          Sid      = "CreateWorkloadKeys"
          Effect   = "Allow"
          Action   = "kms:CreateKey"
          Resource = "*"
          Condition = {
            StringEquals         = { "kms:KeySpec" = "SYMMETRIC_DEFAULT", "kms:KeyUsage" = "ENCRYPT_DECRYPT" }
            StringEqualsIfExists = { "kms:KeyOrigin" = "AWS_KMS" }
            BoolIfExists         = { "kms:MultiRegion" = "false" }
          }
        },
        {
          Sid      = "ManageWorkloadKeys"
          Effect   = "Allow"
          Action   = ["kms:EnableKeyRotation", "kms:PutKeyPolicy"]
          Resource = ["arn:aws:kms:ap-northeast-1:123456789012:key/*", "arn:aws:kms:us-east-1:123456789012:key/*"]
          Condition = {
            Bool         = { "kms:MultiRegion" = "false" }
            StringEquals = { "kms:KeyOrigin" = "AWS_KMS", "kms:KeySpec" = "SYMMETRIC_DEFAULT", "kms:KeyUsage" = "ENCRYPT_DECRYPT" }
          }
        },
        {
          Sid      = "ManageWorkloadKeyAliases"
          Effect   = "Allow"
          Action   = ["kms:CreateAlias", "kms:DeleteAlias", "kms:UpdateAlias"]
          Resource = ["arn:aws:kms:ap-northeast-1:123456789012:alias/tabp-admin-ops-notification", "arn:aws:kms:us-east-1:123456789012:alias/tabp-admin-ops-notification-us-east-1"]
        },
        {
          Sid      = "ManageWorkloadKeyAliasTargets"
          Effect   = "Allow"
          Action   = ["kms:CreateAlias", "kms:DeleteAlias", "kms:UpdateAlias"]
          Resource = ["arn:aws:kms:ap-northeast-1:123456789012:key/*", "arn:aws:kms:us-east-1:123456789012:key/*"]
          Condition = {
            Bool         = { "kms:MultiRegion" = "false" }
            StringEquals = { "kms:KeyOrigin" = "AWS_KMS", "kms:KeySpec" = "SYMMETRIC_DEFAULT", "kms:KeyUsage" = "ENCRYPT_DECRYPT" }
          }
        },
        {
          Sid      = "ManageWorkloadTopics"
          Effect   = "Allow"
          Action   = ["sns:CreateTopic", "sns:SetTopicAttributes"]
          Resource = ["arn:aws:sns:ap-northeast-1:123456789012:tabp-admin-ops-notification", "arn:aws:sns:us-east-1:123456789012:tabp-admin-ops-notification-us-east-1"]
        },
        {
          Sid    = "ManageWorkloadSchedules"
          Effect = "Allow"
          Action = ["scheduler:CreateSchedule", "scheduler:CreateScheduleGroup", "scheduler:DeleteSchedule", "scheduler:DeleteScheduleGroup", "scheduler:UpdateSchedule"]
          Resource = [
            "arn:aws:scheduler:ap-northeast-1:123456789012:schedule-group/tabp-admin-ops-heartbeat",
            "arn:aws:scheduler:ap-northeast-1:123456789012:schedule/tabp-admin-ops-heartbeat/tabp-admin-ops-heartbeat",
            "arn:aws:scheduler:us-east-1:123456789012:schedule-group/tabp-admin-ops-us-east-1",
            "arn:aws:scheduler:us-east-1:123456789012:schedule/tabp-admin-ops-us-east-1/tabp-admin-ops-us-east-1",
          ]
        },
        { Sid = "CreateChatConfigurations", Effect = "Allow", Action = "chatbot:CreateSlackChannelConfiguration", Resource = "*" },
        {
          Sid      = "ManageChatConfigurations"
          Effect   = "Allow"
          Action   = ["chatbot:DeleteSlackChannelConfiguration", "chatbot:UpdateSlackChannelConfiguration"]
          Resource = "arn:aws:chatbot::123456789012:chat-configuration/slack-channel/tabp-admin-ops-chat"
        },
        {
          Sid    = "ManageBoundedRoles"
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
          Resource  = ["arn:aws:iam::123456789012:role/tabp-admin-ops-*"]
          Condition = { StringEquals = { "iam:PermissionsBoundary" = ["arn:aws:iam::123456789012:policy/tabp-admin-ci-boundary-ops-notification"] } }
        },
        {
          Sid      = "AttachWorkloadPolicies"
          Effect   = "Allow"
          Action   = "iam:AttachRolePolicy"
          Resource = ["arn:aws:iam::123456789012:role/tabp-admin-ops-*"]
          Condition = {
            StringEquals = { "iam:PermissionsBoundary" = ["arn:aws:iam::123456789012:policy/tabp-admin-ci-boundary-ops-notification"] }
            ArnLike      = { "iam:PolicyARN" = ["arn:aws:iam::123456789012:policy/tabp-admin-ops-*"] }
          }
        },
        {
          Sid      = "ListWorkloadRoleInstanceProfiles"
          Effect   = "Allow"
          Action   = "iam:ListInstanceProfilesForRole"
          Resource = ["arn:aws:iam::123456789012:role/tabp-admin-ops-chat", "arn:aws:iam::123456789012:role/tabp-admin-ops-heartbeat"]
        },
        {
          Sid    = "ManageWorkloadPolicies"
          Effect = "Allow"
          Action = [
            "iam:CreatePolicy",
            "iam:CreatePolicyVersion",
            "iam:DeletePolicy",
            "iam:DeletePolicyVersion",
            "iam:ListPolicyVersions",
            "iam:SetDefaultPolicyVersion",
          ]
          Resource = ["arn:aws:iam::123456789012:policy/tabp-admin-ops-chat-read"]
        },
        {
          Sid       = "PassWorkloadRoles"
          Effect    = "Allow"
          Action    = "iam:PassRole"
          Resource  = ["arn:aws:iam::123456789012:role/tabp-admin-ops-*"]
          Condition = { StringEquals = { "iam:PassedToService" = ["chatbot.amazonaws.com", "scheduler.amazonaws.com"] } }
        },
        {
          Sid       = "CreateChatbotServiceLinkedRole"
          Effect    = "Allow"
          Action    = "iam:CreateServiceLinkedRole"
          Resource  = "arn:aws:iam::123456789012:role/aws-service-role/management.chatbot.amazonaws.com/AWSServiceRoleForAWSChatbot"
          Condition = { StringEquals = { "iam:AWSServiceName" = "management.chatbot.amazonaws.com" } }
        },
      ],
    )
    error_message = "apply の role の workload の policy の文書が、決定13・14・18 の管理になっていません。"
  }

  # 決定21 で文を同じ role の同じ役割の policy へ移しても、workload と workload-2 を合わせた文の集合は変えない。
  assert {
    condition     = sort(concat([for s in jsondecode(aws_iam_policy.workload.policy).Statement : s.Sid], [for s in jsondecode(aws_iam_policy.workload_2.policy).Statement : s.Sid])) == tolist(["AttachWorkloadPolicies", "CreateAnalyzerServiceLinkedRole", "CreateAnalyzers", "CreateAnomalyMonitors", "CreateAnomalySubscriptions", "CreateChatConfigurations", "CreateChatbotServiceLinkedRole", "CreateConfigServiceLinkedRole", "CreateWorkloadKeys", "EnableEbsEncryptionByDefault", "ListWorkloadRoleInstanceProfiles", "ManageAnomalyDetection", "ManageBoundedRoles", "ManageChatConfigurations", "ManageConfigRecorders", "ManageWorkloadBudgets", "ManageWorkloadKeyAliasTargets", "ManageWorkloadKeyAliases", "ManageWorkloadKeys", "ManageWorkloadPolicies", "ManageWorkloadSchedules", "ManageWorkloadTopics", "ModifyVpcBlockPublicAccess", "PassConfigServiceLinkedRole", "PassWorkloadRoles", "PutAccountPublicAccessBlock", "PutAlternateContact", "PutDeliveryChannels", "PutEmrBlockPublicAccess", "PutRetentionConfigurations", "UpdateSsmServiceSettings"])
    error_message = "apply の role の workload と workload-2 を合わせた文の Sid が、決めた集合（重複なし）になっていません。"
  }

  # 常駐の schedule group の中の schedule の削除は、-ci-apply-workload の長さのため -ci-apply-workload-3 に置く（決定17）。
  assert {
    condition = [for s in jsondecode(aws_iam_policy.workload_3.policy).Statement : s if try(s.Sid, "") == "DeleteWorkloadGroupSchedules"] == [
      { Sid = "DeleteWorkloadGroupSchedules", Effect = "Allow", Action = "scheduler:DeleteSchedule", Resource = ["arn:aws:scheduler:ap-northeast-1:123456789012:schedule/tabp-admin-ops-heartbeat/*", "arn:aws:scheduler:us-east-1:123456789012:schedule/tabp-admin-ops-us-east-1/*"] },
    ] && length([for p in [aws_iam_policy.workload.policy, aws_iam_policy.workload_2.policy] : p if strcontains(p, "DeleteWorkloadGroupSchedules")]) == 0
    error_message = "常駐の schedule group の中の schedule の削除の文が、-ci-apply-workload-3 の1文になっていません。"
  }

  assert {
    condition     = aws_iam_policy.workload.name == "tabp-admin-ci-apply-workload" && aws_iam_policy.workload_read.name == "tabp-admin-ci-apply-workload-read" && aws_iam_policy.workload_2.name == "tabp-admin-ci-apply-workload-2" && aws_iam_policy.workload_3.name == "tabp-admin-ci-apply-workload-3" && [for k, p in aws_iam_policy.boundary : [k, p.name]] == [["ops-notification", "tabp-admin-ci-boundary-ops-notification"]]
    error_message = "apply の role の workload の policy と boundary の名前が、<name_prefix>-ci-apply-workload・<name_prefix>-ci-apply-workload-read・<name_prefix>-ci-apply-workload-2・<name_prefix>-ci-apply-workload-3 と <name_prefix>-ci-boundary-<usecase> になっていません。"
  }

  # deployment-identity/ADR-0201 決定5・15・16。
  assert {
    condition = jsondecode(aws_iam_policy.boundary["ops-notification"].policy).Statement == concat(
      [
        { Sid = "PublishTopics", Effect = "Allow", Action = "sns:Publish", Resource = ["arn:aws:sns:ap-northeast-1:123456789012:tabp-admin-ops-notification", "arn:aws:sns:us-east-1:123456789012:tabp-admin-ops-notification-us-east-1"] },
        {
          Sid       = "UseKeysViaSns"
          Effect    = "Allow"
          Action    = ["kms:Decrypt", "kms:GenerateDataKey"]
          Resource  = ["arn:aws:kms:ap-northeast-1:123456789012:key/*", "arn:aws:kms:us-east-1:123456789012:key/*"]
          Condition = { StringEquals = { "kms:ViaService" = ["sns.ap-northeast-1.amazonaws.com", "sns.us-east-1.amazonaws.com"] } }
        },
        {
          Sid      = "ReadAlarms"
          Effect   = "Allow"
          Action   = ["cloudwatch:DescribeAlarmHistory", "cloudwatch:DescribeAlarms", "cloudwatch:ListTagsForResource"]
          Resource = ["arn:aws:cloudwatch:ap-northeast-1:123456789012:alarm:*", "arn:aws:cloudwatch:us-east-1:123456789012:alarm:*"]
        },
        { Sid = "DescribeAlarmsForMetric", Effect = "Allow", Action = "cloudwatch:DescribeAlarmsForMetric", Resource = "*" },
        { Sid = "GetMetricData", Effect = "Allow", Action = "cloudwatch:GetMetricData", Resource = "*" },
        { Sid = "GetMetricStatistics", Effect = "Allow", Action = "cloudwatch:GetMetricStatistics", Resource = "*" },
        { Sid = "GetMetricWidgetImage", Effect = "Allow", Action = "cloudwatch:GetMetricWidgetImage", Resource = "*" },
        { Sid = "ListMetrics", Effect = "Allow", Action = "cloudwatch:ListMetrics", Resource = "*" },
      ],
      [for s in jsondecode(aws_iam_role_policy.this["apply"].policy).Statement : s if s.Effect == "Deny" && !contains(keys(s), "Sid")],
    )
    error_message = "ops-notification の boundary の文書が、心拍と Chatbot の role の要る Allow と、apply の role の bootstrap の Deny になっていません。"
  }

  assert {
    condition     = length([for s in jsondecode(aws_iam_policy.boundary["ops-notification"].policy).Statement : s if s.Effect == "Deny"]) == 6
    error_message = "boundary の Deny の文が、apply の role の bootstrap の Deny の6文になっていません。"
  }

  # サービスの欄が大文字小文字を問わず sso に当たりうる pattern をすべて、Read・List の Action に当てる。
  assert {
    condition = alltrue(flatten([
      for p in flatten([one([for s in jsondecode(aws_iam_role_policy.this["apply"].policy).Statement : s.Action if(s.Effect == "Deny" && contains(flatten([try(s.Action, [])]), "organizations:Create*"))])]) : [
        for r in var.sso_read_actions : !can(regex("^(?i)${replace(replace(replace(p, "/([.+^$()\\[\\]{}|\\\\])/", "\\$1"), "*", ".*"), "?", ".")}$", r))
      ] if can(regex("^(?i)${replace(replace(replace(split(":", p)[0], "/([.+^$()\\[\\]{}|\\\\])/", "\\$1"), "*", ".*"), "?", ".")}$", "sso"))
    ]))
    error_message = "統制の Deny の Action が、Identity Center の Read・List の Action に当たります（決定5）。"
  }

  assert {
    condition     = length([for p in flatten([one([for s in jsondecode(aws_iam_role_policy.this["apply"].policy).Statement : s.Action if(s.Effect == "Deny" && contains(flatten([try(s.Action, [])]), "organizations:Create*"))])]) : p if can(regex("^(?i)${replace(replace(replace(split(":", p)[0], "/([.+^$()\\[\\]{}|\\\\])/", "\\$1"), "*", ".*"), "?", ".")}$", "sso"))]) > 0
    error_message = "統制の Deny が sso の Action を持たず、上の Read・List の assert が何も見ていません。"
  }

  assert {
    condition     = length(var.sso_read_actions) == 58
    error_message = "Identity Center の Read・List の Action の写しが 58 件ではありません。"
  }

  # deployment-identity/ADR-0201 決定7・21。管理アカウントの plan と apply-identity の role が共有する統制の読み取り。
  assert {
    condition     = aws_iam_policy.governance_read[0].name == "tabp-admin-ci-governance-read"
    error_message = "統制の読み取りの customer managed policy の名前が <name_prefix>-ci-governance-read になっていません。"
  }

  assert {
    condition = jsondecode(aws_iam_policy.governance_read[0].policy).Statement == [
      { Sid = "IamGetAccountPasswordPolicy", Effect = "Allow", Action = "iam:GetAccountPasswordPolicy", Resource = "*" },
      { Sid = "IamListOrganizationsFeatures", Effect = "Allow", Action = "iam:ListOrganizationsFeatures", Resource = "*" },
      { Sid = "OrganizationsDescribeCreateAccountStatus", Effect = "Allow", Action = "organizations:DescribeCreateAccountStatus", Resource = "*" },
      { Sid = "OrganizationsDescribeOrganization", Effect = "Allow", Action = "organizations:DescribeOrganization", Resource = "*" },
      {
        Sid      = "OrganizationsListAWSServiceAccessForOrganization"
        Effect   = "Allow"
        Action   = "organizations:ListAWSServiceAccessForOrganization"
        Resource = "*"
      },
      { Sid = "OrganizationsListAccounts", Effect = "Allow", Action = "organizations:ListAccounts", Resource = "*" },
      { Sid = "OrganizationsListRoots", Effect = "Allow", Action = "organizations:ListRoots", Resource = "*" },
      { Sid = "SsoListInstances", Effect = "Allow", Action = "sso:ListInstances", Resource = "*" },
      {
        Sid      = "ReadMemberAccountEmails"
        Effect   = "Allow"
        Action   = "ssm:GetParameter"
        Resource = "arn:aws:ssm:ap-northeast-1:123456789012:parameter/tabp/organization-baseline/member-account-emails"
      },
      {
        Sid      = "ReadIdentityCenterPrincipals"
        Effect   = "Allow"
        Action   = "ssm:GetParameter"
        Resource = "arn:aws:ssm:ap-northeast-1:123456789012:parameter/tabp/organization-baseline/identity-center-principals"
      },
      {
        Sid    = "ReadBreakGlassUsers"
        Effect = "Allow"
        Action = ["iam:GetUser", "iam:ListUserTags"]
        Resource = [
          "arn:aws:iam::123456789012:user/break-glass/break-glass-1",
          "arn:aws:iam::123456789012:user/break-glass/break-glass-2",
        ]
      },
      {
        Sid      = "ReadBreakGlassGroup"
        Effect   = "Allow"
        Action   = ["iam:GetGroup", "iam:GetGroupPolicy"]
        Resource = ["arn:aws:iam::123456789012:group/break-glass/break-glass"]
      },
      {
        Sid    = "ReadBreakGlassRole"
        Effect = "Allow"
        Action = [
          "iam:GetRole",
          "iam:GetRolePolicy",
          "iam:ListAttachedRolePolicies",
          "iam:ListRolePolicies",
          "iam:ListRoleTags",
        ]
        Resource = ["arn:aws:iam::123456789012:role/break-glass/tabp-break-glass"]
      },
      {
        Sid    = "ReadMemberRoleStackSets"
        Effect = "Allow"
        Action = [
          "cloudformation:DescribeStackInstance",
          "cloudformation:DescribeStackSet",
          "cloudformation:DescribeStackSetOperation",
          "cloudformation:ListStackInstances",
          "cloudformation:ListStackSetOperationResults",
        ]
        Resource = [
          "arn:aws:cloudformation:ap-northeast-1:123456789012:stackset/tabp-break-glass:*",
          "arn:aws:cloudformation:ap-northeast-1:123456789012:stackset/tabp-bootstrap-read:*",
        ]
      },
      { Sid = "RamGetResourceShareAssociations", Effect = "Allow", Action = "ram:GetResourceShareAssociations", Resource = "*" },
      { Sid = "RamGetResourceShares", Effect = "Allow", Action = "ram:GetResourceShares", Resource = "*" },
      { Sid = "SsmDescribeParameters", Effect = "Allow", Action = "ssm:DescribeParameters", Resource = "*" },
      {
        Sid      = "ReadAccountIdsParameter"
        Effect   = "Allow"
        Action   = ["ssm:GetParameter", "ssm:ListTagsForResource"]
        Resource = "arn:aws:ssm:ap-northeast-1:123456789012:parameter/tabp/organization-baseline/account-ids"
      },
      {
        Sid       = "ReadAccountIdsShare"
        Effect    = "Allow"
        Action    = "ram:ListResourceSharePermissions"
        Resource  = ["arn:aws:ram:ap-northeast-1:123456789012:resource-share/*"]
        Condition = { StringEquals = { "ram:ResourceShareName" = "tabp-account-ids" } }
      },
    ]
    error_message = "統制の読み取りの policy の文が、統制の構成物とアカウントの ID の一覧の読み取りになっていません（委任管理者の指定の読み取りは -ci-governance-read-3 に置く）。"
  }

  # 決定4。既存の OU・アカウント・policy の読み取りは、plan と apply-identity が共有する policy の完全な ARN。
  assert {
    condition = [for st in jsondecode(aws_iam_policy.governance_read_3[0].policy).Statement : st if endswith(st.Sid, "ByArn")] == [
      {
        Sid    = "ReadOrganizationalUnitsByArn"
        Effect = "Allow"
        Action = ["organizations:DescribeOrganizationalUnit", "organizations:ListAccountsForParent", "organizations:ListParents", "organizations:ListTagsForResource"]
        Resource = [
          "arn:aws:organizations::123456789012:ou/o-exampleorg/ou-ab12-npd00001",
          "arn:aws:organizations::123456789012:ou/o-exampleorg/ou-ab12-stg00001",
          "arn:aws:organizations::123456789012:ou/o-exampleorg/ou-ab12-prd00001",
          "arn:aws:organizations::123456789012:ou/o-exampleorg/ou-ab12-sbx00001",
          "arn:aws:organizations::123456789012:ou/o-exampleorg/ou-ab12-sec00001",
          "arn:aws:organizations::123456789012:ou/o-exampleorg/ou-ab12-wrk00001",
        ]
      },
      {
        Sid    = "ReadOrganizationPoliciesByArn"
        Effect = "Allow"
        Action = ["organizations:DescribePolicy", "organizations:ListTagsForResource", "organizations:ListTargetsForPolicy"]
        Resource = [
          "arn:aws:organizations::123456789012:policy/o-exampleorg/service_control_policy/p-00000001",
          "arn:aws:organizations::123456789012:policy/o-exampleorg/service_control_policy/p-00000002",
          "arn:aws:organizations::123456789012:policy/o-exampleorg/resource_control_policy/p-00000003",
          "arn:aws:organizations::123456789012:policy/o-exampleorg/service_control_policy/p-00000004",
          "arn:aws:organizations::123456789012:policy/o-exampleorg/service_control_policy/p-00000005",
          "arn:aws:organizations::123456789012:policy/o-exampleorg/service_control_policy/p-00000006",
          "arn:aws:organizations::123456789012:policy/o-exampleorg/service_control_policy/p-00000007",
          "arn:aws:organizations::123456789012:policy/o-exampleorg/service_control_policy/p-00000008",
          "arn:aws:organizations::123456789012:policy/o-exampleorg/service_control_policy/p-00000009",
          "arn:aws:organizations::123456789012:policy/o-exampleorg/service_control_policy/p-00000010",
          "arn:aws:organizations::123456789012:policy/o-exampleorg/service_control_policy/p-00000011",
          "arn:aws:organizations::123456789012:policy/o-exampleorg/service_control_policy/p-00000012",
          "arn:aws:organizations::123456789012:policy/o-exampleorg/declarative_policy_ec2/p-00000013",
          "arn:aws:organizations::123456789012:policy/o-exampleorg/guardduty_policy/p-00000014",
          "arn:aws:organizations::123456789012:policy/o-exampleorg/inspector_policy/p-00000015",
          "arn:aws:organizations::123456789012:policy/o-exampleorg/service_control_policy/p-00000016",
          "arn:aws:organizations::123456789012:policy/o-exampleorg/resource_control_policy/p-00000017",
        ]
      },
      {
        Sid    = "ReadMemberAccountsByArn"
        Effect = "Allow"
        Action = ["organizations:DescribeAccount", "organizations:ListParents", "organizations:ListTagsForResource"]
        Resource = [
          "arn:aws:organizations::123456789012:account/o-exampleorg/123456789012",
          "arn:aws:organizations::123456789012:account/o-exampleorg/333333333333",
          "arn:aws:organizations::123456789012:account/o-exampleorg/222222222222",
          "arn:aws:organizations::123456789012:account/o-exampleorg/555555555555",
          "arn:aws:organizations::123456789012:account/o-exampleorg/666666666666",
          "arn:aws:organizations::123456789012:account/o-exampleorg/111111111111",
          "arn:aws:organizations::123456789012:account/o-exampleorg/444444444444",
        ]
      },
    ]
    error_message = "既存の OU・アカウント・policy の読み取りが、organization の完全な ARN になっていません。"
  }

  # 決定7・21。委任管理者の指定の読み取りは、plan と apply-identity の role が共有する3つ目の読み取りの policy に置く。
  assert {
    condition     = aws_iam_policy.governance_read_3[0].name == "tabp-admin-ci-governance-read-3"
    error_message = "委任管理者の指定の読み取りの customer managed policy の名前が <name_prefix>-ci-governance-read-3 になっていません。"
  }

  # 組織の構成は、既存の Root・OU を完全な ARN で、作った直後の OU とアカウントだけを組織 ID と Root ID を固定した
  # pattern で与える（deployment-identity/ADR-0201 決定4・決定13 の例外表の G1〜G3）。
  assert {
    condition = jsonencode(jsondecode(aws_iam_policy.governance_5[0].policy).Statement) == jsonencode([
      { Sid = "ManagePolicyTypes", Effect = "Allow", Action = ["organizations:DisablePolicyType", "organizations:EnablePolicyType"], Resource = ["arn:aws:organizations::123456789012:root/o-exampleorg/r-ab12"] },
      { Sid = "CreateOrganizationalUnits", Effect = "Allow", Action = "organizations:CreateOrganizationalUnit", Resource = concat(["arn:aws:organizations::123456789012:root/o-exampleorg/r-ab12"], values(var.organization.organizational_unit_arns)) },
      { Sid = "UpdateOrganizationalUnits", Effect = "Allow", Action = "organizations:UpdateOrganizationalUnit", Resource = values(var.organization.organizational_unit_arns) },
      {
        Sid      = "ReadCreatedOrganizationalUnits"
        Effect   = "Allow"
        Action   = ["organizations:DescribeOrganizationalUnit", "organizations:ListAccountsForParent", "organizations:ListParents", "organizations:ListTagsForResource"]
        Resource = ["arn:aws:organizations::123456789012:ou/o-exampleorg/ou-ab12-*"]
      },
      { Sid = "MoveMemberAccountParents", Effect = "Allow", Action = "organizations:MoveAccount", Resource = concat(["arn:aws:organizations::123456789012:root/o-exampleorg/r-ab12"], values(var.organization.organizational_unit_arns)) },
      { Sid = "MoveMemberAccounts", Effect = "Allow", Action = "organizations:MoveAccount", Resource = ["arn:aws:organizations::123456789012:account/o-exampleorg/*"] },
      { Sid = "ReadCreatedMemberAccounts", Effect = "Allow", Action = ["organizations:DescribeAccount", "organizations:ListParents", "organizations:ListTagsForResource"], Resource = ["arn:aws:organizations::123456789012:account/o-exampleorg/*"] },
    ])
    error_message = "governance-5 の文が、Root の型の有効化、既存の Root・OU の下の OU の作成と更新、作った OU の読み戻し（G1）、既存の Root・OU の間のアカウントの移動、作ったアカウントの移動（G2）と読み戻し（G3）になっていません。"
  }

  # Organizations policy は、入力の型に限り tag の無い要求の作成と（決定4）、作った policy の型ごとの読み戻し（G4）と、
  # 既存の policy の更新・削除・付け外しを与える（deployment-identity/ADR-0201 決定4）。
  assert {
    condition = jsonencode(jsondecode(aws_iam_policy.governance_6[0].policy).Statement) == jsonencode([
      {
        Sid    = "ReadCreatedOrganizationPolicies"
        Effect = "Allow"
        Action = ["organizations:DescribePolicy", "organizations:ListTagsForResource"]
        Resource = [
          "arn:aws:organizations::123456789012:policy/o-exampleorg/declarative_policy_ec2/p-*",
          "arn:aws:organizations::123456789012:policy/o-exampleorg/guardduty_policy/p-*",
          "arn:aws:organizations::123456789012:policy/o-exampleorg/inspector_policy/p-*",
          "arn:aws:organizations::123456789012:policy/o-exampleorg/resource_control_policy/p-*",
          "arn:aws:organizations::123456789012:policy/o-exampleorg/service_control_policy/p-*",
        ]
      },
      {
        Sid       = "CreateOrganizationPolicies"
        Effect    = "Allow"
        Action    = "organizations:CreatePolicy"
        Resource  = ["arn:aws:organizations::123456789012:policy/o-exampleorg/*/p-*"]
        Condition = { StringEquals = { "organizations:PolicyType" = ["DECLARATIVE_POLICY_EC2", "GUARDDUTY_POLICY", "INSPECTOR_POLICY", "RESOURCE_CONTROL_POLICY", "SERVICE_CONTROL_POLICY"] }, Null = { "aws:TagKeys" = "true" } }
      },
      {
        Sid      = "ManageOrganizationPolicies"
        Effect   = "Allow"
        Action   = ["organizations:AttachPolicy", "organizations:DeletePolicy", "organizations:DetachPolicy", "organizations:UpdatePolicy"]
        Resource = values(var.organization.policy_arns)
      },
      {
        Sid      = "AttachOrganizationPolicies"
        Effect   = "Allow"
        Action   = ["organizations:AttachPolicy", "organizations:DetachPolicy"]
        Resource = concat(["arn:aws:organizations::123456789012:root/o-exampleorg/r-ab12"], values(var.organization.organizational_unit_arns), ["arn:aws:organizations::123456789012:account/o-exampleorg/123456789012"], values(var.organization.member_account_arns))
      },
    ])
    error_message = "governance-6 の文が、作った policy の型ごとの読み戻し（G4）と、入力の型に限る tag の無い作成と、既存の policy の更新・削除・付け外しと、既存の Root・OU・アカウントへの付け外しになっていません。"
  }

  # Organizations policy の作成を許す文は、apply-identity の role の policy を通して -governance-6 の1文だけ（決定4）。
  assert {
    condition = flatten([
      for k, d in merge(
        { inline = aws_iam_role_policy.apply_identity.policy },
        { for i, p in flatten([aws_iam_policy.governance, aws_iam_policy.governance_2, aws_iam_policy.governance_3, aws_iam_policy.governance_4, aws_iam_policy.governance_5, aws_iam_policy.governance_6, aws_iam_policy.governance_read, aws_iam_policy.governance_read_3, aws_iam_policy.members, [aws_iam_policy.manage]]) : p.name => p.policy },
      ) : [for st in jsondecode(d).Statement : "${k} ${st.Sid}" if st.Effect == "Allow" && contains([for a in flatten([try(st.Action, [])]) : lower(a)], "organizations:createpolicy")]
    ]) == ["tabp-admin-ci-apply-identity-governance-6 CreateOrganizationPolicies"]
    error_message = "apply-identity の role の policy を通して、organizations:CreatePolicy を許す文が、governance-6 の CreateOrganizationPolicies の1文だけではありません。"
  }

  # CI の権限の確かめが、本文が plan で決まらないときに構造を代わりに読む。
  assert {
    condition = (
      length(terraform_data.policy_structures) == 1 &&
      aws_iam_policy.governance_5[0].policy == jsonencode(terraform_data.policy_structures[0].input.governance_5) &&
      aws_iam_policy.governance_6[0].policy == jsonencode(terraform_data.policy_structures[0].input.governance_6) &&
      aws_iam_policy.governance_read_3[0].policy == jsonencode(terraform_data.policy_structures[0].input.governance_read_3) &&
      keys(terraform_data.policy_structures[0].input) == ["governance_5", "governance_6", "governance_read_3"]
    )
    error_message = "policy_structures が管理アカウントで1つではないか、governance-5・governance-6・governance-read-3 の本文が構造を jsonencode したものと違うか、構造の key がその3つではありません。"
  }

  assert {
    condition = [for st in jsondecode(aws_iam_policy.governance_read_3[0].policy).Statement : st if !endswith(st.Sid, "ByArn")] == [
      { Sid = "OrganizationsListDelegatedAdministrators", Effect = "Allow", Action = "organizations:ListDelegatedAdministrators", Resource = "*" },
      {
        Sid      = "ReadCloudTrailServiceLinkedRoles"
        Effect   = "Allow"
        Action   = "iam:GetRole"
        Resource = ["arn:aws:iam::123456789012:role/aws-service-role/cloudtrail.amazonaws.com/AWSServiceRoleForCloudTrail", "arn:aws:iam::123456789012:role/aws-service-role/context.cloudtrail.amazonaws.com/AWSServiceRoleForCloudTrailEventContext"]
      },
      { Sid = "GuarddutyListOrganizationAdminAccounts", Effect = "Allow", Action = "guardduty:ListOrganizationAdminAccounts", Resource = "*" },
      { Sid = "Inspector2ListDelegatedAdminAccounts", Effect = "Allow", Action = "inspector2:ListDelegatedAdminAccounts", Resource = "*" },
      { Sid = "ReadSecurityHubAdminAccounts", Effect = "Allow", Action = ["securityhub:ListOrganizationAdminAccounts"], Resource = "arn:aws:securityhub:*:123456789012:hub/default" },
      { Sid = "ReadGuardDutyServiceLinkedRole", Effect = "Allow", Action = "iam:GetRole", Resource = ["arn:aws:iam::123456789012:role/aws-service-role/guardduty.amazonaws.com/AWSServiceRoleForAmazonGuardDuty", "arn:aws:iam::123456789012:role/AWSServiceRoleForAmazonGuardDuty"] },
      { Sid = "Macie2ListOrganizationAdminAccounts", Effect = "Allow", Action = "macie2:ListOrganizationAdminAccounts", Resource = "*" },
      {
        Sid       = "DenyDelegatedAdminOutsideRegions"
        Effect    = "Deny"
        Action    = ["guardduty:ListOrganizationAdminAccounts", "inspector2:ListDelegatedAdminAccounts", "macie2:ListOrganizationAdminAccounts", "securityhub:ListOrganizationAdminAccounts"]
        Resource  = "*"
        Condition = { StringNotEquals = { "aws:RequestedRegion" = ["ap-northeast-1", "us-east-1"] } }
      },
    ]
    error_message = "委任管理者の指定の読み取りの policy の文が、委任管理者の一覧と CloudTrail と GuardDuty の SLR と、GuardDuty・Inspector・Security Hub・Macie の委任管理者の読み取りと、その使うリージョンの外の拒否になっていません。"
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
    error_message = "admin: role に付く managed policy のどれかが、GuardDuty の SLR の文を数える policy の集合に無く、走査から漏れます。"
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
      }) == jsonencode({ for r in keys(aws_iam_role_policy_attachments_exclusive.this) : r => lookup(tomap({
        plan           = ["ReadGuardDutyServiceLinkedRole=iam:GetRole"]
        apply_identity = ["CreateGuardDutyServiceLinkedRole=iam:CreateServiceLinkedRole", "ReadGuardDutyServiceLinkedRole=iam:GetRole"]
    }), r, []) })
    error_message = "admin: GuardDuty の SLR を名指す文が、role ごとの期待と違います。"
  }

  assert {
    condition     = aws_iam_policy.governance_2[0].name == "tabp-admin-ci-apply-identity-governance-2"
    error_message = "委任管理者の customer managed policy の名前が <name_prefix>-ci-apply-identity-governance-2 になっていません。"
  }

  assert {
    condition = jsondecode(aws_iam_policy.governance_2[0].policy).Statement == [
      {
        Sid       = "RegisterDelegatedAdministrators"
        Effect    = "Allow"
        Action    = ["organizations:DeregisterDelegatedAdministrator", "organizations:RegisterDelegatedAdministrator"]
        Resource  = ["arn:aws:organizations::123456789012:account/o-*/*"]
        Condition = { StringEquals = { "organizations:ServicePrincipal" = ["access-analyzer.amazonaws.com", "cloudtrail.amazonaws.com", "config.amazonaws.com", "guardduty.amazonaws.com", "inspector2.amazonaws.com", "securityhub.amazonaws.com"] } }
      },
      {
        Sid       = "RegisterMacieDelegatedAdministrator"
        Effect    = "Allow"
        Action    = "organizations:RegisterDelegatedAdministrator"
        Resource  = ["arn:aws:organizations::123456789012:account/o-*/*"]
        Condition = { StringEquals = { "organizations:ServicePrincipal" = "macie.amazonaws.com" } }
      },
      {
        Sid       = "EnableSecurityServiceAccess"
        Effect    = "Allow"
        Action    = "organizations:EnableAWSServiceAccess"
        Resource  = "*"
        Condition = { StringEquals = { "organizations:ServicePrincipal" = ["guardduty.amazonaws.com", "inspector2.amazonaws.com", "macie.amazonaws.com", "securityhub.amazonaws.com"] } }
      },
      { Sid = "CloudtrailRegisterOrganizationDelegatedAdmin", Effect = "Allow", Action = "cloudtrail:RegisterOrganizationDelegatedAdmin", Resource = "*" },
      { Sid = "CloudtrailDeregisterOrganizationDelegatedAdmin", Effect = "Allow", Action = "cloudtrail:DeregisterOrganizationDelegatedAdmin", Resource = "*" },
      {
        Sid      = "ReadAbsentCloudTrailServiceLinkedRoles"
        Effect   = "Allow"
        Action   = "iam:GetRole"
        Resource = ["arn:aws:iam::123456789012:role/AWSServiceRoleForCloudTrail", "arn:aws:iam::123456789012:role/AWSServiceRoleForCloudTrailEventContext"]
      },
      {
        Sid       = "CreateCloudTrailServiceLinkedRole"
        Effect    = "Allow"
        Action    = "iam:CreateServiceLinkedRole"
        Resource  = "arn:aws:iam::123456789012:role/aws-service-role/cloudtrail.amazonaws.com/AWSServiceRoleForCloudTrail"
        Condition = { StringEquals = { "iam:AWSServiceName" = "cloudtrail.amazonaws.com" } }
      },
      {
        Sid       = "CreateCloudTrailEventContextServiceLinkedRole"
        Effect    = "Allow"
        Action    = "iam:CreateServiceLinkedRole"
        Resource  = "arn:aws:iam::123456789012:role/aws-service-role/context.cloudtrail.amazonaws.com/AWSServiceRoleForCloudTrailEventContext"
        Condition = { StringEquals = { "iam:AWSServiceName" = "context.cloudtrail.amazonaws.com" } }
      },
      {
        Sid       = "CreateInspectorServiceLinkedRole"
        Effect    = "Allow"
        Action    = "iam:CreateServiceLinkedRole"
        Resource  = "arn:aws:iam::123456789012:role/aws-service-role/inspector2.amazonaws.com/AWSServiceRoleForAmazonInspector2"
        Condition = { StringEquals = { "iam:AWSServiceName" = "inspector2.amazonaws.com" } }
      },
      {
        Sid       = "CreateInspectorAgentlessServiceLinkedRole"
        Effect    = "Allow"
        Action    = "iam:CreateServiceLinkedRole"
        Resource  = "arn:aws:iam::123456789012:role/aws-service-role/agentless.inspector2.amazonaws.com/AWSServiceRoleForAmazonInspector2Agentless"
        Condition = { StringEquals = { "iam:AWSServiceName" = "agentless.inspector2.amazonaws.com" } }
      },
      {
        Sid       = "CreateInspectorAmiServiceLinkedRole"
        Effect    = "Allow"
        Action    = "iam:CreateServiceLinkedRole"
        Resource  = "arn:aws:iam::123456789012:role/aws-service-role/ami.inspector2.amazonaws.com/AWSServiceRoleForAmazonInspector2Ami"
        Condition = { StringEquals = { "iam:AWSServiceName" = "ami.inspector2.amazonaws.com" } }
      },
      {
        Sid       = "CreateGuardDutyServiceLinkedRole"
        Effect    = "Allow"
        Action    = "iam:CreateServiceLinkedRole"
        Resource  = "arn:aws:iam::123456789012:role/aws-service-role/guardduty.amazonaws.com/AWSServiceRoleForAmazonGuardDuty"
        Condition = { StringEquals = { "iam:AWSServiceName" = "guardduty.amazonaws.com" } }
      },
      { Sid = "GuarddutyDisableOrganizationAdminAccount", Effect = "Allow", Action = "guardduty:DisableOrganizationAdminAccount", Resource = "*" },
      { Sid = "GuarddutyEnableOrganizationAdminAccount", Effect = "Allow", Action = "guardduty:EnableOrganizationAdminAccount", Resource = "*" },
      { Sid = "Inspector2DisableDelegatedAdminAccount", Effect = "Allow", Action = "inspector2:DisableDelegatedAdminAccount", Resource = "*" },
      { Sid = "Inspector2EnableDelegatedAdminAccount", Effect = "Allow", Action = "inspector2:EnableDelegatedAdminAccount", Resource = "*" },
      { Sid = "Macie2DisableOrganizationAdminAccount", Effect = "Allow", Action = "macie2:DisableOrganizationAdminAccount", Resource = "*" },
      { Sid = "Macie2EnableOrganizationAdminAccount", Effect = "Allow", Action = "macie2:EnableOrganizationAdminAccount", Resource = "*" },
      { Sid = "ManageSecurityHubAdminAccounts", Effect = "Allow", Action = ["securityhub:DisableOrganizationAdminAccount", "securityhub:EnableOrganizationAdminAccount"], Resource = "arn:aws:securityhub:*:123456789012:hub/default" },
      {
        Sid       = "DenyDelegatedAdminOutsideRegions"
        Effect    = "Deny"
        Action    = ["guardduty:DisableOrganizationAdminAccount", "guardduty:EnableOrganizationAdminAccount", "guardduty:ListOrganizationAdminAccounts", "inspector2:DisableDelegatedAdminAccount", "inspector2:EnableDelegatedAdminAccount", "inspector2:ListDelegatedAdminAccounts", "macie2:DisableOrganizationAdminAccount", "macie2:EnableOrganizationAdminAccount", "macie2:ListOrganizationAdminAccounts", "securityhub:DisableOrganizationAdminAccount", "securityhub:EnableOrganizationAdminAccount", "securityhub:ListOrganizationAdminAccounts"]
        Resource  = "*"
        Condition = { StringNotEquals = { "aws:RequestedRegion" = ["ap-northeast-1", "us-east-1"] } }
      },
    ]
    error_message = "委任管理者の policy が、7つのサービスの委任管理者の指定・解除と読み取り、GuardDuty・Inspector・Security Hub・Macie の信頼アクセスの有効化、CloudTrail と Inspector と GuardDuty の SLR の作成と、リージョンごとの Action の使うリージョンの外の拒否になっていません。"
  }

  assert {
    condition     = aws_iam_policy.governance[0].name == "tabp-admin-ci-apply-identity-governance"
    error_message = "統制の customer managed policy の名前が <name_prefix>-ci-apply-identity-governance になっていません。"
  }

  assert {
    condition     = aws_iam_policy.members[0].name == "tabp-admin-ci-apply-identity-members"
    error_message = "メンバーの role の StackSet と立ち上げの引き受けの customer managed policy の名前が <name_prefix>-ci-apply-identity-members になっていません。"
  }

  assert {
    condition = jsondecode(aws_iam_policy.governance[0].policy).Statement == [
      { Sid = "IamDeleteAccountPasswordPolicy", Effect = "Allow", Action = "iam:DeleteAccountPasswordPolicy", Resource = "*" },
      {
        Sid      = "IamDisableOrganizationsRootCredentialsManagement"
        Effect   = "Allow"
        Action   = "iam:DisableOrganizationsRootCredentialsManagement"
        Resource = "*"
      },
      { Sid = "IamDisableOrganizationsRootSessions", Effect = "Allow", Action = "iam:DisableOrganizationsRootSessions", Resource = "*" },
      {
        Sid      = "IamEnableOrganizationsRootCredentialsManagement"
        Effect   = "Allow"
        Action   = "iam:EnableOrganizationsRootCredentialsManagement"
        Resource = "*"
      },
      { Sid = "IamEnableOrganizationsRootSessions", Effect = "Allow", Action = "iam:EnableOrganizationsRootSessions", Resource = "*" },
      { Sid = "IamUpdateAccountPasswordPolicy", Effect = "Allow", Action = "iam:UpdateAccountPasswordPolicy", Resource = "*" },
      { Sid = "OrganizationsCreateAccount", Effect = "Allow", Action = "organizations:CreateAccount", Resource = "*" },
      { Sid = "OrganizationsCreateOrganization", Effect = "Allow", Action = "organizations:CreateOrganization", Resource = "*" },
      {
        Sid       = "OrganizationsDisableAWSServiceAccess"
        Effect    = "Allow"
        Action    = "organizations:DisableAWSServiceAccess"
        Resource  = "*"
        Condition = { StringEquals = { "organizations:ServicePrincipal" = "iam.amazonaws.com" } }
      },
      {
        Sid       = "OrganizationsEnableAWSServiceAccess"
        Effect    = "Allow"
        Action    = "organizations:EnableAWSServiceAccess"
        Resource  = "*"
        Condition = { StringEquals = { "organizations:ServicePrincipal" = "iam.amazonaws.com" } }
      },
      {
        Sid       = "CreateOrganizationsServiceLinkedRole"
        Effect    = "Allow"
        Action    = "iam:CreateServiceLinkedRole"
        Resource  = "arn:aws:iam::123456789012:role/aws-service-role/organizations.amazonaws.com/AWSServiceRoleForOrganizations"
        Condition = { StringEquals = { "iam:AWSServiceName" = "organizations.amazonaws.com" } }
      },
      {
        Sid    = "ManageBreakGlassUsers"
        Effect = "Allow"
        Action = ["iam:CreateUser", "iam:UpdateUser"]
        Resource = [
          "arn:aws:iam::123456789012:user/break-glass/break-glass-1",
          "arn:aws:iam::123456789012:user/break-glass/break-glass-2",
        ]
      },
      {
        Sid    = "ManageBreakGlassGroup"
        Effect = "Allow"
        Action = [
          "iam:AddUserToGroup",
          "iam:CreateGroup",
          "iam:DeleteGroup",
          "iam:DeleteGroupPolicy",
          "iam:ListAttachedGroupPolicies",
          "iam:ListGroupPolicies",
          "iam:PutGroupPolicy",
          "iam:RemoveUserFromGroup",
          "iam:UpdateGroup",
        ]
        Resource = ["arn:aws:iam::123456789012:group/break-glass/break-glass"]
      },
      {
        Sid      = "ManageBreakGlassRole"
        Effect   = "Allow"
        Action   = ["iam:CreateRole", "iam:UpdateAssumeRolePolicy", "iam:UpdateRole", "iam:UpdateRoleDescription"]
        Resource = ["arn:aws:iam::123456789012:role/break-glass/tabp-break-glass"]
      },
      {
        Sid       = "AttachBreakGlassAdministratorAccess"
        Effect    = "Allow"
        Action    = ["iam:AttachRolePolicy", "iam:DetachRolePolicy"]
        Resource  = ["arn:aws:iam::123456789012:role/break-glass/tabp-break-glass"]
        Condition = { ArnEquals = { "iam:PolicyARN" = "arn:aws:iam::aws:policy/AdministratorAccess" } }
      },
      {
        Sid    = "ManageAccountIdsParameter"
        Effect = "Allow"
        Action = [
          "ssm:AddTagsToResource",
          "ssm:DeleteParameter",
          "ssm:DeleteResourcePolicy",
          "ssm:GetResourcePolicies",
          "ssm:PutParameter",
          "ssm:PutResourcePolicy",
          "ssm:RemoveTagsFromResource",
        ]
        Resource = "arn:aws:ssm:ap-northeast-1:123456789012:parameter/tabp/organization-baseline/account-ids"
      },
      {
        Sid       = "CreateAccountIdsShare"
        Effect    = "Allow"
        Action    = "ram:CreateResourceShare"
        Resource  = ["arn:aws:ram:ap-northeast-1:123456789012:resource-share/*"]
        Condition = { Bool = { "ram:RequestedAllowsExternalPrincipals" = "false" } }
      },
      {
        Sid    = "ManageAccountIdsShare"
        Effect = "Allow"
        Action = [
          "ram:AssociateResourceShare",
          "ram:DeleteResourceShare",
          "ram:DisassociateResourceShare",
          "ram:TagResource",
          "ram:UntagResource",
          "ram:UpdateResourceShare",
        ]
        Resource  = ["arn:aws:ram:ap-northeast-1:123456789012:resource-share/*"]
        Condition = { StringEquals = { "ram:ResourceShareName" = "tabp-account-ids" } }
      },
    ]
    error_message = "統制の customer managed policy の文書が、統制の構成物の作成と設定だけになっていません。"
  }

  assert {
    condition = jsondecode(aws_iam_policy.members[0].policy).Statement == [
      {
        Sid       = "CloudformationCreateStackSet"
        Effect    = "Allow"
        Action    = "cloudformation:CreateStackSet"
        Resource  = "*"
        Condition = { Null = { "aws:TagKeys" = "true" } }
      },
      {
        Sid    = "UpdateMemberRoleStackSets"
        Effect = "Allow"
        Action = "cloudformation:UpdateStackSet"
        Resource = [
          "arn:aws:cloudformation:ap-northeast-1:123456789012:stackset/tabp-break-glass:*",
          "arn:aws:cloudformation:ap-northeast-1:123456789012:stackset/tabp-bootstrap-read:*",
          "arn:aws:cloudformation::123456789012:stackset-target/tabp-break-glass:*",
          "arn:aws:cloudformation::123456789012:stackset-target/tabp-bootstrap-read:*",
        ]
      },
      { Sid = "UpdateMemberRoleStackSetType", Effect = "Allow", Action = "cloudformation:UpdateStackSet", Resource = ["arn:aws:cloudformation:*::type/resource/AWS-IAM-Role"] },
      {
        Sid    = "ManageMemberRoleStackInstances"
        Effect = "Allow"
        Action = ["cloudformation:CreateStackInstances", "cloudformation:UpdateStackInstances"]
        Resource = [
          "arn:aws:cloudformation:ap-northeast-1:123456789012:stackset/tabp-break-glass:*",
          "arn:aws:cloudformation:ap-northeast-1:123456789012:stackset/tabp-bootstrap-read:*",
          "arn:aws:cloudformation::123456789012:stackset-target/tabp-break-glass:*",
          "arn:aws:cloudformation::123456789012:stackset-target/tabp-bootstrap-read:*",
        ]
      },
      {
        Sid      = "LimitMemberRoleStackInstanceRegions"
        Effect   = "Allow"
        Action   = ["cloudformation:CreateStackInstances", "cloudformation:UpdateStackInstances"]
        Resource = ["arn:aws:cloudformation:ap-northeast-1::type/resource/AWS-IAM-Role"]
        Condition = {
          "ForAllValues:StringEquals" = { "cloudformation:TargetRegion" = "ap-northeast-1" }
          Null                        = { "cloudformation:TargetRegion" = "false" }
        }
      },
      {
        Sid      = "AssumeBootstrapAccessRoles"
        Effect   = "Allow"
        Action   = "sts:AssumeRole"
        Resource = ["arn:aws:iam::111111111111:role/OrganizationAccountAccessRole"]
      },
    ]
    error_message = "メンバーの role の StackSet と立ち上げの引き受けの customer managed policy の文書が、StackSet の作成と更新、stack instance の操作、立ち上げの中のメンバーの OrganizationAccountAccessRole の引き受けだけになっていません。"
  }

  # deployment-identity/ADR-0201 決定20 と「与えないもの」。
  assert {
    condition = alltrue(flatten([
      for d in [aws_iam_policy.workload.policy, aws_iam_policy.workload_read.policy, aws_iam_policy.workload_2.policy, aws_iam_policy.workload_read_2.policy, aws_iam_policy.workload_3.policy, aws_iam_role_policy.this["plan"].policy] : [
        for s in jsondecode(d).Statement : [
          for a in flatten([try(s.Action, [])]) : !can(regex("^((budgets|ce):(tag|untag)resource|aws-portal:.*|budgets:(createbudgetaction|executebudgetaction))$", lower(a)))
        ]
      ]
    ]))
    error_message = "workload の policy か plan の role の policy が、budgets・ce の tag の書き込み、aws-portal、予算の action のどれかを許しています。"
  }

  assert {
    condition = [
      [for s in jsondecode(aws_iam_policy.workload.policy).Statement : s.Sid if s.Resource == "*"],
      [for s in jsondecode(aws_iam_policy.workload_read.policy).Statement : s.Sid if s.Resource == "*"],
      [for s in jsondecode(aws_iam_policy.workload_2.policy).Statement : s.Sid if s.Resource == "*"],
      [for s in jsondecode(aws_iam_policy.workload_read_2.policy).Statement : s.Sid if s.Resource == "*"],
      [for s in jsondecode(aws_iam_policy.workload_3.policy).Statement : s.Sid if s.Resource == "*"],
      ] == [
      ["CreateWorkloadKeys", "CreateChatConfigurations"],
      ["DescribeChatConfigurations", "ReadAccountPublicAccessBlock", "ReadPasswordPolicy", "ReadDeliveryChannels", "ReadRetentionConfigurations", "ReadEbsEncryptionByDefault", "DescribeRegions", "ReadVpcBlockPublicAccess", "ReadDefaultVpcs", "ReadEmrBlockPublicAccess"],
      ["PutAccountPublicAccessBlock", "PutDeliveryChannels", "PutRetentionConfigurations", "EnableEbsEncryptionByDefault", "ModifyVpcBlockPublicAccess", "PutEmrBlockPublicAccess", "CreateAnomalyMonitors", "CreateAnomalySubscriptions"],
      ["DescribeLogGroups", "DescribeLogResourcePolicies"],
      ["PutLogResourcePolicies", "DeleteLogResourcePolicies"],
    ]
    error_message = "workload の policy の Resource \"*\" の文が、resource-level 権限を持たない Action の文だけになっていません。"
  }

  # deployment-identity/ADR-0201 決定13。
  assert {
    condition = one([
      for s in jsondecode(aws_iam_role_policy.this["apply"].policy).Statement : [s.Effect, s.Condition, contains(s.Action, "ce:UntagResource"), contains(s.Action, "ce:TagResource")]
      if(s.Effect == "Deny" && contains(flatten([try(s.Action, [])]), "ce:UntagResource"))
    ]) == ["Deny", { Null = { "aws:ResourceTag/tabp:bootstrap" = "false" } }, true, false]
    error_message = "apply の role に、tag tabp:bootstrap の key を持つ anomaly monitor と subscription の変更と tag の除去を拒む Deny がありません。"
  }

  # chatbot_slr_absent_outside_aws の Resource の検査が、aws では文を見つけることを確かめる。
  assert {
    condition = [for p in [
      aws_iam_role_policy.apply_identity.policy,
      aws_iam_policy.manage.policy,
      aws_iam_policy.workload_read.policy,
      ] : [for s in jsondecode(p).Statement : s.Sid if strcontains(jsonencode(s.Resource), "AWSServiceRoleForAWSChatbot")]
    ] == [["ReadChatbotServiceLinkedRole"], ["CreateChatbotServiceLinkedRole", "UpdateChatbotServiceLinkedRole"], ["ReadChatbotServiceLinkedRole"]]
    error_message = "aws の partition で、Resource が Chatbot の service-linked role の文が、apply-identity の inline policy の読み取り、manage の作成と description の更新、workload の読み取りの policy の読み取りになっていません。"
  }

  assert {
    condition     = length(aws_iam_policy.security_tooling) == 0 && length(aws_iam_policy.security_tooling_read) == 0 && length(aws_iam_policy.audit_evidence) + length(aws_iam_policy.audit_evidence_read) + length(aws_iam_policy.audit_evidence_2) + length(aws_iam_policy.audit_evidence_read_2) == 0 && keys(aws_iam_policy.boundary) == ["ops-notification"]
    error_message = "admin に、security-tooling か audit-evidence の policy か boundary が作られています。"
  }

  assert {
    condition = (
      length(aws_iam_policy.image_registry) + length(aws_iam_policy.image_registry_read) == 0 &&
      length(aws_iam_role_policy_attachment.image_registry) + length(aws_iam_role_policy_attachment.image_registry_read) + length(aws_iam_role_policy_attachment.plan_image_registry_read) == 0 &&
      !contains(keys(aws_iam_policy.boundary), "image-registry") &&
      !anytrue([for r in ["apply", "plan"] : anytrue([for a in aws_iam_role_policy_attachments_exclusive.this[r].policy_arns : strcontains(a, "image-registry")])]) &&
      !strcontains(aws_iam_role_policy.apply_identity.policy, "image-registry")
    )
    error_message = "admin に、image-registry の policy か boundary か付与が在るか、apply-identity が付けてよい policy に image-registry の policy が載っています（dev・stg・prd・sandbox にだけ置く）。"
  }

  # Logs・alarm の構成物を作らない env には、Resource "*" の Logs の共通の文のほかに Logs・alarm の Allow を置かない（決定13）。
  assert {
    condition = length(flatten([for d in [aws_iam_policy.workload_3.policy, aws_iam_policy.workload_read_2.policy] : [
      for st in jsondecode(d).Statement : st if st.Effect == "Allow" && st.Resource != "*" && anytrue([for a in flatten([try(st.Action, [])]) : startswith(lower(a), "logs:") || startswith(lower(a), "cloudwatch:")])
    ]])) == 0
    error_message = "Logs・alarm の構成物を作らない env の workload-3 か workload-read-2 に、Logs・alarm の Allow があります。"
  }
}

# 既定の値と違う鍵を、data source を合わせて与え、入力を読んだかを区別する。
run "key_arn_follows_input" {
  command = apply

  variables {
    organization = {
      id                       = "o-exampleorg"
      root_arn                 = "arn:aws-us-gov:organizations::210987654321:root/o-exampleorg/r-ab12"
      management_account_arn   = "arn:aws-us-gov:organizations::210987654321:account/o-exampleorg/210987654321"
      member_account_arns      = {}
      organizational_unit_arns = {}
      policy_arns              = {}
      policy_types             = []
    }
    state_key_arn  = "arn:aws-us-gov:kms:us-gov-west-1:210987654321:key/abcdef01-2345-6789-abcd-ef0123456789"
    output_key_arn = "arn:aws-us-gov:kms:us-gov-west-1:210987654321:key/5678abcd-2345-6789-abcd-ef0123456789"
    break_glass_arns = [
      "arn:aws-us-gov:iam::210987654321:user/break-glass/break-glass-1",
      "arn:aws-us-gov:iam::210987654321:user/break-glass/break-glass-2",
      "arn:aws-us-gov:iam::210987654321:group/break-glass/break-glass",
      "arn:aws-us-gov:iam::210987654321:role/break-glass/tabp-break-glass",
    ]
  }

  override_data {
    target = data.aws_partition.current
    values = { partition = "aws-us-gov" }
  }
  override_data {
    target = data.aws_region.current
    values = { region = "us-gov-west-1" }
  }
  override_data {
    target = data.aws_caller_identity.current
    values = { account_id = "210987654321" }
  }

  # 型の無い入力では、作成と作った policy の読み戻しの文を置かない（空の型の条件や空の Resource の文を作らない）。
  assert {
    condition = flatten([
      for d in concat(
        [aws_iam_role_policy.apply_identity.policy],
        [for p in flatten([aws_iam_policy.governance, aws_iam_policy.governance_2, aws_iam_policy.governance_3, aws_iam_policy.governance_4, aws_iam_policy.governance_5, aws_iam_policy.governance_6, aws_iam_policy.governance_read, aws_iam_policy.governance_read_3, aws_iam_policy.members, [aws_iam_policy.manage]]) : p.policy],
      ) : [for st in jsondecode(d).Statement : st.Sid if st.Effect == "Allow" && (contains([for a in flatten([try(st.Action, [])]) : lower(a)], "organizations:createpolicy") || st.Sid == "ReadCreatedOrganizationPolicies")]
    ]) == []
    error_message = "型の無い入力で、apply-identity の role の policy に、作成を許す Allow か作った policy の読み戻しの文が在ります。"
  }

  assert {
    condition = [
      one([for s in jsondecode(aws_iam_role_policy.this["plan"].policy).Statement : s.Resource if s.Sid == "ReadStateKey"]),
      one([for s in jsondecode(aws_iam_role_policy.this["apply"].policy).Statement : s.Resource[0] if(s.Effect == "Deny" && contains(flatten([try(s.Action, [])]), "kms:ScheduleKeyDeletion") && !can(s.Condition))]),
      one([for s in jsondecode(aws_iam_role_policy.apply_identity.policy).Statement : s.Resource if s.Sid == "ReadStateKey"]),
      one([for s in jsondecode(aws_iam_policy.manage.policy).Statement : s.Resource if s.Sid == "ManageStateKey"]),
      one([for s in jsondecode(aws_iam_role_policy.this["plan"].policy).Statement : s.Resource if s.Sid == "ReadOutputKey"]),
      one([for s in jsondecode(aws_iam_role_policy.this["apply"].policy).Statement : s.Resource[1] if(s.Effect == "Deny" && contains(flatten([try(s.Action, [])]), "kms:ScheduleKeyDeletion") && !can(s.Condition))]),
      one([for s in jsondecode(aws_iam_role_policy.apply_identity.policy).Statement : s.Resource if s.Sid == "ReadOutputKey"]),
      one([for s in jsondecode(aws_iam_policy.manage.policy).Statement : s.Resource if s.Sid == "ManageOutputKey"]),
      ] == [
      "arn:aws-us-gov:kms:us-gov-west-1:210987654321:key/abcdef01-2345-6789-abcd-ef0123456789",
      "arn:aws-us-gov:kms:us-gov-west-1:210987654321:key/abcdef01-2345-6789-abcd-ef0123456789",
      "arn:aws-us-gov:kms:us-gov-west-1:210987654321:key/abcdef01-2345-6789-abcd-ef0123456789",
      "arn:aws-us-gov:kms:us-gov-west-1:210987654321:key/abcdef01-2345-6789-abcd-ef0123456789",
      "arn:aws-us-gov:kms:us-gov-west-1:210987654321:key/5678abcd-2345-6789-abcd-ef0123456789",
      "arn:aws-us-gov:kms:us-gov-west-1:210987654321:key/5678abcd-2345-6789-abcd-ef0123456789",
      "arn:aws-us-gov:kms:us-gov-west-1:210987654321:key/5678abcd-2345-6789-abcd-ef0123456789",
      "arn:aws-us-gov:kms:us-gov-west-1:210987654321:key/5678abcd-2345-6789-abcd-ef0123456789",
    ]
    error_message = "plan の読み取り、apply の Deny、apply-identity の読み取りと manage の policy の管理の Resource が、入力の鍵の ARN になっていません。"
  }
}

run "key_in_other_account" {
  command = plan

  variables {
    state_key_arn = "arn:aws:kms:ap-northeast-1:210987654321:key/1234abcd-12ab-34cd-56ef-1234567890ab"
  }

  expect_failures = [aws_iam_role_policy.apply_identity]
}

run "output_key_in_other_account" {
  command = plan

  variables {
    output_key_arn = "arn:aws:kms:ap-northeast-1:210987654321:key/5678abcd-12ab-34cd-56ef-1234567890ab"
  }

  expect_failures = [aws_iam_role_policy.apply_identity]
}

run "key_in_other_region" {
  command = plan

  variables {
    state_key_arn = "arn:aws:kms:us-east-1:123456789012:key/1234abcd-12ab-34cd-56ef-1234567890ab"
  }

  expect_failures = [aws_iam_role_policy.apply_identity]
}

run "output_key_in_other_region" {
  command = plan

  variables {
    output_key_arn = "arn:aws:kms:us-east-1:123456789012:key/5678abcd-12ab-34cd-56ef-1234567890ab"
  }

  expect_failures = [aws_iam_role_policy.apply_identity]
}

# 同じアカウントの alias の ARN は鍵ではない。root の validation の内側でも、precondition が鍵の形を見る。
run "alias_arn_as_state_key" {
  command = plan

  variables {
    state_key_arn = "arn:aws:kms:ap-northeast-1:123456789012:alias/tabp-admin-tfstate"
  }

  expect_failures = [aws_iam_role_policy.apply_identity]
}

run "key_in_other_partition" {
  command = plan

  variables {
    state_key_arn = "arn:aws-cn:kms:ap-northeast-1:123456789012:key/1234abcd-12ab-34cd-56ef-1234567890ab"
  }

  expect_failures = [aws_iam_role_policy.apply_identity]
}

run "output_key_in_other_partition" {
  command = plan

  variables {
    output_key_arn = "arn:aws-cn:kms:ap-northeast-1:123456789012:key/5678abcd-12ab-34cd-56ef-1234567890ab"
  }

  expect_failures = [aws_iam_role_policy.apply_identity]
}

run "rejects_break_glass_role_name_with_underscore_in_admin" {
  command = plan

  variables {
    break_glass_arns = ["arn:aws:iam::123456789012:user/break-glass/break-glass-1", "arn:aws:iam::123456789012:group/break-glass/break-glass", "arn:aws:iam::123456789012:role/break-glass/tabp_break_glass"]
  }

  expect_failures = [aws_iam_role_policy.apply_identity]
}

run "rejects_break_glass_role_name_with_leading_digit_in_admin" {
  command = plan

  variables {
    break_glass_arns = ["arn:aws:iam::123456789012:user/break-glass/break-glass-1", "arn:aws:iam::123456789012:group/break-glass/break-glass", "arn:aws:iam::123456789012:role/break-glass/1tabp-break-glass"]
  }

  expect_failures = [aws_iam_role_policy.apply_identity]
}

# StackSet を持たない env では、role の名前を StackSet の名前として読まない。
run "accepts_break_glass_role_name_with_underscore_outside_admin" {
  command = plan

  variables {
    env                          = "dev"
    image_registry_repositories  = ["app"]
    provision_service            = true
    service                      = { github = { owner = "acme", owner_id = "182787471", repository = "service", repository_id = "1494671082" }, bucket_names = { state = "tabp-svc-dev-tfstate-123456789012-ap-northeast-1-an", plan = "tabp-svc-dev-tfplan-123456789012-ap-northeast-1-an", apply = "tabp-svc-dev-tfapply-123456789012-ap-northeast-1-an" }, key_alias_names = { state = "alias/tabp-svc-dev-tfstate", output = "alias/tabp-svc-dev-tfoutput" }, contract_version = "1", state_keys = ["service/terraform.tfstate"], registry_project = "acmesvc" }
    service_state_key_arn        = "arn:aws:kms:ap-northeast-1:123456789012:key/1234abcd-12ab-34cd-56ef-1234567890ab"
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
    name_prefix                  = "tabp-dev"
    break_glass_arns             = ["arn:aws:iam::123456789012:role/break-glass/tabp_break_glass"]
  }
}

run "accepts_single_letter_break_glass_role_name_in_admin" {
  command = plan

  variables {
    break_glass_arns = ["arn:aws:iam::123456789012:user/break-glass/break-glass-1", "arn:aws:iam::123456789012:group/break-glass/break-glass", "arn:aws:iam::123456789012:role/break-glass/a"]
  }
}

# mock の ARN は実物より短いので、入力が許す最も長い値（33文字の project と log-archive、63文字の Bucket、
# 最長の組成の break-glass）と、それに対応する長さの ARN を与えて数える。role の ARN は名前から組むので、
# partition と name_prefix から長さが決まる。partition と region は、aws_partitions の中で最も長いものを組を問わずに
# 合わせる。この組は AWS に無い。policies.tf と main.tf は partition と region を ARN の文字列に埋め込むか、aws の
# partition にだけ文を置くかなので、aws の最長の組も policy_length_aws・policy_length_outside_admin_aws で測り、
# 上限は4つの run のどれでも見る。そうでない使い方を入れたら、この2組が最長である前提は崩れる。
# aws の組の region は、既定で有効な集合の内で最も長いもの（ap-southeast-2）にする。opt-in の region では、使うリージョンが
# us-east-1 だけになり、Config と委任管理者の Deny が短くなる。
# 名前は IAM の上限（user・role 64文字、group 128文字）。組成は README の break_glass_arns の行が持つ。
# どの run も role 名が最も長くなる log-archive の name_prefix を使う。
run "policy_length" {
  command = apply
  # 前の run の state を引き継ぐと、作成済みの OIDC provider に override が効かず、mock の短い ARN で数えてしまう。
  # 以降の policy_length* の run も、同じ理由で state_key を run ごとに分ける。
  state_key = "policy_length"

  variables {
    # 組織の構成物の ARN。決定21 の入力 organization の境界の最長（policy 24・OU 6・メンバー 6、policy は ID が10文字で型の名前が最も長いもの）で長さを測る。
    organization = {
      id                       = "o-0000000001"
      root_arn                 = "arn:aws-us-gov:organizations::123456789012:root/o-0000000001/r-0001"
      management_account_arn   = "arn:aws-us-gov:organizations::123456789012:account/o-0000000001/123456789012"
      member_account_arns      = { for i, e in ["dev", "stg", "prd", "sandbox", "security", "log-archive"] : e => format("arn:aws-us-gov:organizations::123456789012:account/o-0000000001/%012d", i + 31) }
      organizational_unit_arns = { for i, n in ["Security", "Workloads", "Sandbox", "PolicyStaging", "Prod", "NonProd"] : n => format("arn:aws-us-gov:organizations::123456789012:ou/o-0000000001/ou-0001-%08d", i + 1) }
      policy_arns              = { for i in range(24) : format("p%02d", i) => format("arn:aws-us-gov:organizations::123456789012:policy/o-0000000001/resource_control_policy/p-%010d", i + 1) }
      policy_types             = ["DECLARATIVE_POLICY_EC2", "GUARDDUTY_POLICY", "INSPECTOR_POLICY", "RESOURCE_CONTROL_POLICY", "SERVICE_CONTROL_POLICY"]
    }
    log_archive_account_id = format("%012d", 21)
    env                    = "admin"
    name_prefix            = "abcdefghijklmnopqrstuvwxyz0123456-log-archive"
    bootstrap_read_role    = { name = format("b%063d", 5), path = format("/%064d/", 6) }
    # 引き受けと Identity Center の割当の Resource はアカウントごとなので、6つの env に別の ID を置く。
    bootstrap_member_account_ids       = { for i, e in ["dev", "stg", "prd", "sandbox", "security", "log-archive"] : e => format("%012d", i + 1) }
    identity_center_instance_arn       = format("arn:aws-us-gov:sso:::instance/ssoins-%016d", 7)
    identity_center_member_account_ids = { for i, e in ["dev", "stg", "prd", "sandbox", "security", "log-archive"] : e => format("%012d", i + 11) }
    state_bucket_arn                   = format("arn:aws-us-gov:s3:::%063d", 1)
    state_key_arn                      = "arn:aws-us-gov:kms:us-isof-south-1:123456789012:key/1234abcd-12ab-34cd-56ef-1234567890ab"
    output_key_arn                     = "arn:aws-us-gov:kms:us-isof-south-1:123456789012:key/5678abcd-12ab-34cd-56ef-1234567890ab"
    plan_output_bucket_arn             = format("arn:aws-us-gov:s3:::%063d", 2)
    apply_output_bucket_arn            = format("arn:aws-us-gov:s3:::%063d", 3)
    break_glass_arns = [
      format("arn:aws-us-gov:iam::123456789012:user/break-glass/%064d", 1),
      format("arn:aws-us-gov:iam::123456789012:group/break-glass/%0128d", 2),
      format("arn:aws-us-gov:iam::123456789012:group/break-glass/%0128d", 3),
      format("arn:aws-us-gov:iam::123456789012:role/break-glass/r%063d", 4),
    ]
    # report の Bucket の名前は63文字、role と alias は project が13文字のときの名前（organization-baseline の internal/ec2-report）。
    ec2_report = {
      bucket_arn     = format("arn:aws-us-gov:s3:::%063d", 4)
      role_arn       = "arn:aws-us-gov:iam::123456789012:role/ec2-report/abcdefghijklm-ec2-report"
      key_alias_name = "alias/abcdefghijklm-ec2-report"
    }
  }

  override_data {
    target = data.aws_partition.current
    values = { partition = "aws-us-gov" }
  }
  override_data {
    target = data.aws_region.current
    values = { region = "us-isof-south-1" }
  }
  override_resource {
    target = aws_iam_openid_connect_provider.github
    values = { arn = "arn:aws-us-gov:iam::123456789012:oidc-provider/token.actions.githubusercontent.com" }
  }

  assert {
    condition = (
      contains(keys(var.aws_partitions), data.aws_partition.current.partition) &&
      length(data.aws_partition.current.partition) == max([for p in keys(var.aws_partitions) : length(p)]...)
    )
    error_message = "境界の入力の partition が、aws_partitions の中で最も長いものになっていません。"
  }

  assert {
    condition = (
      contains(flatten(values(var.aws_partitions)), data.aws_region.current.region) &&
      length(data.aws_region.current.region) == max([for r in flatten(values(var.aws_partitions)) : length(r)]...)
    )
    error_message = "境界の入力の region が、aws_partitions の中で最も長いものになっていません。"
  }

  assert {
    condition = alltrue([
      for a in [var.state_bucket_arn, var.plan_output_bucket_arn, var.apply_output_bucket_arn, aws_iam_openid_connect_provider.github.arn] :
      startswith(a, "arn:${data.aws_partition.current.partition}:")
    ])
    error_message = "境界の入力の Bucket か OIDC provider の ARN が、境界の partition のものになっていません。"
  }

  assert {
    condition = alltrue([
      for a in [var.state_bucket_arn, var.plan_output_bucket_arn, var.apply_output_bucket_arn] :
      length(trimprefix(a, "arn:${data.aws_partition.current.partition}:s3:::")) == 63
    ])
    error_message = "境界の入力の長さが、Bucket 名の 63 文字になっていません。"
  }

  assert {
    condition = (
      length([for a in var.break_glass_arns : a if strcontains(a, ":group/")]) == 2 &&
      length([for a in var.break_glass_arns : a if strcontains(a, ":user/")]) == 1 &&
      length([for a in var.break_glass_arns : a if strcontains(a, ":role/")]) == 1 &&
      alltrue([for a in var.break_glass_arns : length(element(split("/", a), 2)) == (strcontains(a, ":group/") ? 128 : 64)])
    )
    error_message = "境界の入力の break-glass が、admin で最も長い組成（名前が上限の group 2つと user・role）になっていません。"
  }

  assert {
    condition = (
      length(var.bootstrap_member_account_ids) == 6 && length(var.bootstrap_read_role.name) == 64 && length(var.bootstrap_read_role.path) == 66 &&
      length(one([for s in jsondecode(aws_iam_role_policy.this["plan"].policy).Statement : s.Resource if s.Sid == "AssumeBootstrapReadRoles"])) == 6 &&
      length(one([for s in jsondecode(aws_iam_policy.members[0].policy).Statement : s.Resource if s.Sid == "AssumeBootstrapAccessRoles"])) == 6
    )
    error_message = "境界の入力の立ち上げが、6つのメンバーの env の別々のアカウントと、上限の長さの読み取りの role の名前と path になっていないか、引き受けの Resource が6つではありません。"
  }

  assert {
    condition = (
      strcontains(aws_iam_policy.members[0].policy, format("stackset-target/r%063d:*", 4)) &&
      strcontains(aws_iam_policy.governance_read[0].policy, format("stackset/r%063d:*", 4))
    )
    error_message = "長さを測る文書に、break-glass の StackSet の文が入っていません。"
  }

  assert {
    condition     = length(aws_iam_role.this["unlock_identity"].name) == 64
    error_message = "境界の入力で、最も長い role 名が IAM の上限の 64 文字になっていません。"
  }

  assert {
    condition     = alltrue(concat([for a in flatten([for s in concat(jsondecode(aws_iam_policy.manage.policy).Statement, jsondecode(aws_iam_role_policy.apply_identity.policy).Statement) : s.Condition.ArnEquals["iam:PolicyARN"] if contains(["AttachApplyWorkloadPolicy", "AttachPlanReadPolicy", "AttachApplyIdentityPolicies"], try(s.Sid, ""))]) : length(element(split("/", a), 1)) <= 128], [for p in values(aws_iam_policy.boundary) : length(p.name) <= 128]))
    error_message = "境界の入力で、CI の customer managed policy の名前が IAM の上限の 128 文字を超えています。"
  }

  assert {
    condition     = length(aws_iam_role_policy.this) == 7
    error_message = "apply-identity 以外の role の inline policy の数が7つではありません。測る policy を見直してください。"
  }

  assert {
    condition     = alltrue([for p in values(aws_iam_role_policy.this) : length(p.policy) <= 10240])
    error_message = "inline policy が 10,240 文字を超えている role があります: ${join(", ", [for k, p in aws_iam_role_policy.this : k if length(p.policy) > 10240])}"
  }

  assert {
    condition     = length(aws_iam_role_policy.apply_identity.policy) <= 10240
    error_message = "apply-identity の role の inline policy が 10,240 文字を超えています。"
  }

  assert {
    condition     = length(aws_iam_policy.boundary) == 1 && length(aws_iam_policy.workload.policy) <= 6144 && length(aws_iam_policy.workload_read.policy) <= 6144 && length(aws_iam_policy.workload_2.policy) <= 6144 && length(aws_iam_policy.workload_read_2.policy) <= 6144 && length(aws_iam_policy.workload_3.policy) <= 6144
    error_message = "apply の role の workload の policy が 6,144 文字を超えているか、boundary の数が1つではありません。測る policy を見直してください。"
  }

  assert {
    condition     = alltrue([for p in concat([aws_iam_policy.workload, aws_iam_policy.workload_2, aws_iam_policy.workload_read, aws_iam_policy.workload_read_2], aws_iam_policy.governance_3, aws_iam_policy.governance_5, aws_iam_policy.members) : length(p.policy) <= 5529])
    error_message = "apply の role の workload・workload-2・workload-read・workload-read-2 か、apply-identity の role の governance-3・governance-5・members の policy が 5,529 文字（6,144 文字の 90%）を超えています（決定21。同じ role の同じ役割の policy へ完結した文を移してください）: ${join(", ", [for p in concat([aws_iam_policy.workload, aws_iam_policy.workload_2, aws_iam_policy.workload_read, aws_iam_policy.workload_read_2], aws_iam_policy.governance_3, aws_iam_policy.governance_5, aws_iam_policy.members) : "${p.name}=${length(p.policy)}" if length(p.policy) > 5529])}"
  }

  assert {
    condition     = keys(aws_iam_policy.boundary) == ["ops-notification"] && alltrue([for p in values(aws_iam_policy.boundary) : length(p.policy) <= 5529])
    error_message = "boundary が無いか、上限の 90%（5,529 文字。deployment-identity/ADR-0201 決定21）を超えています: env=${var.env} partition=${data.aws_partition.current.partition} ${join(", ", [for k, p in aws_iam_policy.boundary : "${k}=${length(p.policy)}"])}"
  }

  assert {
    condition     = length(aws_iam_policy.governance) == 1 && length(aws_iam_policy.members) == 1 && length(aws_iam_policy.governance_read) == 1 && length(aws_iam_policy.governance_read_2) == 1 && length(aws_iam_policy.governance_read_3) == 1 && length(aws_iam_policy.governance_3) == 1 && length(aws_iam_policy.governance_4) == 1
    error_message = "admin の統制とメンバーの role と統制の読み取りの3つと Identity Center の customer managed policy の数が、それぞれ1つではありません。測る policy を見直してください。"
  }

  assert {
    condition     = alltrue([for p in concat(aws_iam_policy.governance, aws_iam_policy.members, aws_iam_policy.governance_read, aws_iam_policy.governance_read_2, aws_iam_policy.governance_read_3, aws_iam_policy.governance_3, aws_iam_policy.governance_4) : length(p.policy) <= 6144])
    error_message = "統制かメンバーの role か統制の読み取りの3つか Identity Center の customer managed policy が 6,144 文字を超えています: ${join(", ", [for p in concat(aws_iam_policy.governance, aws_iam_policy.members, aws_iam_policy.governance_read, aws_iam_policy.governance_read_2, aws_iam_policy.governance_read_3, aws_iam_policy.governance_3, aws_iam_policy.governance_4) : "${p.name}=${length(p.policy)}"])}"
  }

  # 統制の読み取りの3つの policy と、委任管理者の指定と組織の構成と Organizations policy の policy（-governance-2・-5・-6）は、入力の境界で上限の 90%（5,529 文字）に収める
  # （deployment-identity/ADR-0201 決定21）。
  assert {
    condition     = length(concat(aws_iam_policy.governance_read, aws_iam_policy.governance_read_2, aws_iam_policy.governance_read_3, aws_iam_policy.governance_2, aws_iam_policy.governance_5, aws_iam_policy.governance_6)) == 6 && alltrue([for p in concat(aws_iam_policy.governance_read, aws_iam_policy.governance_read_2, aws_iam_policy.governance_read_3, aws_iam_policy.governance_2, aws_iam_policy.governance_5, aws_iam_policy.governance_6) : length(p.policy) <= 5529])
    error_message = "統制の読み取りの policy か、委任管理者の指定・組織の構成・Organizations policy の policy が無いか、上限の 90%（5,529 文字）を超えています: ${join(", ", [for p in concat(aws_iam_policy.governance_read, aws_iam_policy.governance_read_2, aws_iam_policy.governance_read_3, aws_iam_policy.governance_2, aws_iam_policy.governance_5, aws_iam_policy.governance_6) : "${p.name}=${length(p.policy)}"])}"
  }

  assert {
    condition = alltrue([
      for m in [{
        governance            = aws_iam_policy.governance
        governance_2          = aws_iam_policy.governance_2
        governance_5          = aws_iam_policy.governance_5
        governance_6          = aws_iam_policy.governance_6
        governance_read       = aws_iam_policy.governance_read
        governance_3          = aws_iam_policy.governance_3
        governance_4          = aws_iam_policy.governance_4
        governance_read_2     = aws_iam_policy.governance_read_2
        governance_read_3     = aws_iam_policy.governance_read_3
        members               = aws_iam_policy.members
        manage                = [aws_iam_policy.manage]
        workload              = [aws_iam_policy.workload]
        workload_read         = [aws_iam_policy.workload_read]
        workload_2            = [aws_iam_policy.workload_2]
        workload_read_2       = [aws_iam_policy.workload_read_2]
        workload_3            = [aws_iam_policy.workload_3]
        security_tooling      = aws_iam_policy.security_tooling
        security_tooling_read = aws_iam_policy.security_tooling_read
        audit_evidence        = aws_iam_policy.audit_evidence
        audit_evidence_read   = aws_iam_policy.audit_evidence_read
        audit_evidence_2      = aws_iam_policy.audit_evidence_2
        audit_evidence_read_2 = aws_iam_policy.audit_evidence_read_2
        image_registry        = aws_iam_policy.image_registry
        image_registry_read   = aws_iam_policy.image_registry_read
        image_registry_roles  = values(aws_iam_policy.image_registry_roles)
        manage_2              = aws_iam_policy.manage_2
        manage_3              = aws_iam_policy.manage_3
        boundary_read         = aws_iam_policy.boundary_read
        service_read          = aws_iam_policy.service_read
        service_manage        = aws_iam_policy.service_manage
        service_boundary      = values(aws_iam_policy.service_boundary)
        boundary              = values(aws_iam_policy.boundary)
        integration_boundary  = aws_iam_policy.integration_boundary
        replica               = values(aws_iam_policy.replica)
      }] :
      length(jsondecode(file("../../../../conftest/plan/decl.json")).policy_plan.deployment_identity.customer_managed_policies) == length(toset(jsondecode(file("../../../../conftest/plan/decl.json")).policy_plan.deployment_identity.customer_managed_policies)) &&
      toset(keys(m)) == toset([for a in jsondecode(file("../../../../conftest/plan/decl.json")).policy_plan.deployment_identity.customer_managed_policies : trimprefix(a, "module.deployment_identity.module.github_oidc.aws_iam_policy.")]) &&
      alltrue([for p in flatten(values(m)) : length(p.policy) <= (endswith(p.name, "-ci-service-resource-boundary") ? 6000 : 5529)])
    ])
    error_message = "customer managed policy が決定21 の長さ（5,529 文字。払い出しの資源の role の boundary は 6,000 文字）を超えているか、長さを測る policy の集合が conftest/plan/decl.json の deployment_identity.customer_managed_policies と一致していないか、宣言に重複があります。"
  }

  assert {
    condition     = alltrue([for k, e in aws_iam_role_policy_attachments_exclusive.this : length(e.policy_arns) <= 10 if k != "integration"])
    error_message = "境界の入力で、検証の role のほかの role の managed policy の付与が 10 枚を超えています（決定21）。"
  }

  # inline policy は role ごとに 9,216 文字（10,240 文字の 90%）以下（決定21）。
  assert {
    condition     = alltrue([for x in concat([for k, x in aws_iam_role_policy.this : { name = k, length = length(x.policy) }], [{ name = "apply_identity", length = length(aws_iam_role_policy.apply_identity.policy) }], [for k, x in aws_iam_role_policy.service : { name = format("service-%s", k), length = length(x.policy) }]) : x.length <= 9216])
    error_message = "境界の入力で、role の inline policy のどれかが 9,216 文字（10,240 文字の 90%）を超えています。"
  }
  # 組織の入力が決定21 の境界の最長（RCP の24件・10文字の ID、6つの OU、12桁の6つのメンバー、5つの型、最長の ID の形）で、24件の policy の ARN が
  # 統制の読み取りの文に過不足なく並ぶこと。fixture が短くなると、長さの assert は短い文書で通る。
  assert {
    condition = (
      can(regex("^o-[0-9a-z]{10}$", var.organization.id)) && can(regex("/r-[0-9a-z]{4}$", var.organization.root_arn)) &&
      length(var.organization.organizational_unit_arns) == 6 && alltrue([for a in values(var.organization.organizational_unit_arns) : can(regex("/ou-[0-9a-z]{4}-[0-9a-z]{8}$", a))]) &&
      length(var.organization.member_account_arns) == 6 && alltrue([for a in concat([var.organization.management_account_arn], values(var.organization.member_account_arns)) : can(regex("/[0-9]{12}$", a))]) &&
      toset(var.organization.policy_types) == toset(["DECLARATIVE_POLICY_EC2", "GUARDDUTY_POLICY", "INSPECTOR_POLICY", "RESOURCE_CONTROL_POLICY", "SERVICE_CONTROL_POLICY"]) &&
      length(toset(values(var.organization.policy_arns))) == 24 && alltrue([for a in values(var.organization.policy_arns) : can(regex("/resource_control_policy/p-[0-9a-z_]{10}$", a))]) &&
      toset(flatten([for st in jsondecode(aws_iam_policy.governance_read_3[0].policy).Statement : st.Resource if try(st.Sid, "") == "ReadOrganizationPoliciesByArn"])) == toset(values(var.organization.policy_arns))
    )
    error_message = "境界の run の organization が、決定21 の境界の最長の形（RCP の24件・10文字の ID、6つの OU、6つのメンバー）でないか、policy の ARN が統制の読み取りの文書に並んでいません。"
  }
}

# 統制の読み取りの policy の長さは、break-glass の role が多い組で最も長くなる。上の2つの run は inline policy の最悪の組（group 2）。
run "policy_length_governance_read" {
  command   = apply
  state_key = "policy_length_governance_read"

  variables {
    # 組織の構成物の ARN。決定21 の入力 organization の境界の最長（policy 24・OU 6・メンバー 6、policy は ID が10文字で型の名前が最も長いもの）で長さを測る。
    organization = {
      id                       = "o-0000000001"
      root_arn                 = "arn:aws-us-gov:organizations::123456789012:root/o-0000000001/r-0001"
      management_account_arn   = "arn:aws-us-gov:organizations::123456789012:account/o-0000000001/123456789012"
      member_account_arns      = { for i, e in ["dev", "stg", "prd", "sandbox", "security", "log-archive"] : e => format("arn:aws-us-gov:organizations::123456789012:account/o-0000000001/%012d", i + 31) }
      organizational_unit_arns = { for i, n in ["Security", "Workloads", "Sandbox", "PolicyStaging", "Prod", "NonProd"] : n => format("arn:aws-us-gov:organizations::123456789012:ou/o-0000000001/ou-0001-%08d", i + 1) }
      policy_arns              = { for i in range(24) : format("p%02d", i) => format("arn:aws-us-gov:organizations::123456789012:policy/o-0000000001/resource_control_policy/p-%010d", i + 1) }
      policy_types             = ["DECLARATIVE_POLICY_EC2", "GUARDDUTY_POLICY", "INSPECTOR_POLICY", "RESOURCE_CONTROL_POLICY", "SERVICE_CONTROL_POLICY"]
    }
    log_archive_account_id = format("%012d", 21)
    env                    = "admin"
    name_prefix            = "abcdefghijklmnopqrstuvwxyz0123456-log-archive"
    bootstrap_read_role    = { name = format("b%063d", 5), path = format("/%064d/", 6) }
    # 引き受けと Identity Center の割当の Resource はアカウントごとなので、6つの env に別の ID を置く。
    bootstrap_member_account_ids       = { for i, e in ["dev", "stg", "prd", "sandbox", "security", "log-archive"] : e => format("%012d", i + 1) }
    identity_center_instance_arn       = format("arn:aws-us-gov:sso:::instance/ssoins-%016d", 7)
    identity_center_member_account_ids = { for i, e in ["dev", "stg", "prd", "sandbox", "security", "log-archive"] : e => format("%012d", i + 11) }
    state_bucket_arn                   = format("arn:aws-us-gov:s3:::%063d", 1)
    state_key_arn                      = "arn:aws-us-gov:kms:us-isof-south-1:123456789012:key/1234abcd-12ab-34cd-56ef-1234567890ab"
    output_key_arn                     = "arn:aws-us-gov:kms:us-isof-south-1:123456789012:key/5678abcd-12ab-34cd-56ef-1234567890ab"
    plan_output_bucket_arn             = format("arn:aws-us-gov:s3:::%063d", 2)
    apply_output_bucket_arn            = format("arn:aws-us-gov:s3:::%063d", 3)
    # break-glass の組のうち、統制の読み取りの policy が最も長くなる組（user 1・group 1・role 2）。role は ARN と StackSet の
    # ARN の2か所に現れるので、group を role に替えると長くなる。
    break_glass_arns = [
      format("arn:aws-us-gov:iam::123456789012:user/break-glass/%064d", 1),
      format("arn:aws-us-gov:iam::123456789012:group/break-glass/%0128d", 2),
      format("arn:aws-us-gov:iam::123456789012:role/break-glass/r%063d", 3),
      format("arn:aws-us-gov:iam::123456789012:role/break-glass/r%063d", 4),
    ]
    # report の Bucket の名前は63文字、role と alias は project が13文字のときの名前（organization-baseline の internal/ec2-report）。
    ec2_report = {
      bucket_arn     = format("arn:aws-us-gov:s3:::%063d", 4)
      role_arn       = "arn:aws-us-gov:iam::123456789012:role/ec2-report/abcdefghijklm-ec2-report"
      key_alias_name = "alias/abcdefghijklm-ec2-report"
    }
  }

  override_data {
    target = data.aws_partition.current
    values = { partition = "aws-us-gov" }
  }
  override_data {
    target = data.aws_region.current
    values = { region = "us-isof-south-1" }
  }
  override_resource {
    target = aws_iam_openid_connect_provider.github
    values = { arn = "arn:aws-us-gov:iam::123456789012:oidc-provider/token.actions.githubusercontent.com" }
  }

  assert {
    condition     = length(local.break_glass_role_arns) == 2 && length(local.break_glass_group_arns) == 1 && length(local.break_glass_user_arns) == 1
    error_message = "この run の break-glass の組が、user 1・group 1・role 2 になっていません。"
  }

  # 統制の読み取りの3つの policy と、委任管理者の指定と組織の構成と Organizations policy の policy（-governance-2・-5・-6）は、入力の境界で上限の 90%（5,529 文字）に収める
  # （deployment-identity/ADR-0201 決定21）。
  assert {
    condition     = length(concat(aws_iam_policy.governance_read, aws_iam_policy.governance_read_2, aws_iam_policy.governance_read_3, aws_iam_policy.governance_2, aws_iam_policy.governance_5, aws_iam_policy.governance_6)) == 6 && alltrue([for p in concat(aws_iam_policy.governance_read, aws_iam_policy.governance_read_2, aws_iam_policy.governance_read_3, aws_iam_policy.governance_2, aws_iam_policy.governance_5, aws_iam_policy.governance_6) : length(p.policy) <= 5529])
    error_message = "統制の読み取りの policy か、委任管理者の指定・組織の構成・Organizations policy の policy が無いか、上限の 90%（5,529 文字）を超えています: ${join(", ", [for p in concat(aws_iam_policy.governance_read, aws_iam_policy.governance_read_2, aws_iam_policy.governance_read_3, aws_iam_policy.governance_2, aws_iam_policy.governance_5, aws_iam_policy.governance_6) : "${p.name}=${length(p.policy)}"])}"
  }

  assert {
    condition     = alltrue([for p in concat(aws_iam_policy.governance, aws_iam_policy.governance_2, aws_iam_policy.governance_5, aws_iam_policy.governance_6, aws_iam_policy.members, aws_iam_policy.governance_read, aws_iam_policy.governance_read_2, aws_iam_policy.governance_read_3, aws_iam_policy.governance_3, aws_iam_policy.governance_4) : length(p.policy) <= 6144])
    error_message = "統制の customer managed policy が 6,144 文字を超えています: ${join(", ", [for p in concat(aws_iam_policy.governance, aws_iam_policy.governance_2, aws_iam_policy.governance_5, aws_iam_policy.governance_6, aws_iam_policy.members, aws_iam_policy.governance_read, aws_iam_policy.governance_read_2, aws_iam_policy.governance_read_3, aws_iam_policy.governance_3, aws_iam_policy.governance_4) : "${p.name}=${length(p.policy)}"])}"
  }
  assert {
    condition     = alltrue([for p in concat([aws_iam_policy.workload, aws_iam_policy.workload_2, aws_iam_policy.workload_read, aws_iam_policy.workload_read_2], aws_iam_policy.governance_3, aws_iam_policy.governance_5, aws_iam_policy.members) : length(p.policy) <= 5529])
    error_message = "apply の role の workload・workload-2・workload-read・workload-read-2 か、apply-identity の role の governance-3・governance-5・members の policy が 5,529 文字（6,144 文字の 90%）を超えています（決定21。同じ role の同じ役割の policy へ完結した文を移してください）: ${join(", ", [for p in concat([aws_iam_policy.workload, aws_iam_policy.workload_2, aws_iam_policy.workload_read, aws_iam_policy.workload_read_2], aws_iam_policy.governance_3, aws_iam_policy.governance_5, aws_iam_policy.members) : "${p.name}=${length(p.policy)}" if length(p.policy) > 5529])}"
  }
  # 測る policy が在り、割当先（管理アカウントを含めて7つ）と立ち上げの中のメンバー（6つ）の ARN が文に並ぶこと。どれかが欠けるか
  # 重なると、長さの assert は短い文書で通る。
  assert {
    condition = (
      length(aws_iam_policy.members) == 1 && length(aws_iam_policy.governance_3) == 1 && length(aws_iam_policy.governance_5) == 1 &&
      [for sid in ["ManageIdentityCenterAssignments", "ReadIdentityCenterAssignments"] : length(flatten([for s in jsondecode(aws_iam_policy.governance_3[0].policy).Statement : s.Resource if s.Sid == sid]))] == [7, 7] &&
      length(flatten([for s in jsondecode(aws_iam_policy.governance_read_2[0].policy).Statement : s.Resource if s.Sid == "ReadIdentityCenterAssignments"])) == 7 &&
      length(flatten([for s in jsondecode(aws_iam_policy.members[0].policy).Statement : s.Resource if s.Sid == "AssumeBootstrapAccessRoles"])) == 6
    )
    error_message = "境界の run で、members・governance-3・governance-5 のどれかが無いか、Identity Center の割当先が7つか立ち上げの中のメンバーが6つ、文に並んでいません。"
  }

  # 長さを測る policy の集合は conftest/plan/decl.json の deployment_identity.customer_managed_policies と一致し、どれも決定21 の長さに収まる。
  assert {
    condition = alltrue([
      for m in [{
        governance            = aws_iam_policy.governance
        governance_2          = aws_iam_policy.governance_2
        governance_5          = aws_iam_policy.governance_5
        governance_6          = aws_iam_policy.governance_6
        governance_read       = aws_iam_policy.governance_read
        governance_3          = aws_iam_policy.governance_3
        governance_4          = aws_iam_policy.governance_4
        governance_read_2     = aws_iam_policy.governance_read_2
        governance_read_3     = aws_iam_policy.governance_read_3
        members               = aws_iam_policy.members
        manage                = [aws_iam_policy.manage]
        workload              = [aws_iam_policy.workload]
        workload_read         = [aws_iam_policy.workload_read]
        workload_2            = [aws_iam_policy.workload_2]
        workload_read_2       = [aws_iam_policy.workload_read_2]
        workload_3            = [aws_iam_policy.workload_3]
        security_tooling      = aws_iam_policy.security_tooling
        security_tooling_read = aws_iam_policy.security_tooling_read
        audit_evidence        = aws_iam_policy.audit_evidence
        audit_evidence_read   = aws_iam_policy.audit_evidence_read
        audit_evidence_2      = aws_iam_policy.audit_evidence_2
        audit_evidence_read_2 = aws_iam_policy.audit_evidence_read_2
        image_registry        = aws_iam_policy.image_registry
        image_registry_read   = aws_iam_policy.image_registry_read
        image_registry_roles  = values(aws_iam_policy.image_registry_roles)
        manage_2              = aws_iam_policy.manage_2
        manage_3              = aws_iam_policy.manage_3
        boundary_read         = aws_iam_policy.boundary_read
        service_read          = aws_iam_policy.service_read
        service_manage        = aws_iam_policy.service_manage
        service_boundary      = values(aws_iam_policy.service_boundary)
        boundary              = values(aws_iam_policy.boundary)
        integration_boundary  = aws_iam_policy.integration_boundary
        replica               = values(aws_iam_policy.replica)
      }] :
      length(jsondecode(file("../../../../conftest/plan/decl.json")).policy_plan.deployment_identity.customer_managed_policies) == length(toset(jsondecode(file("../../../../conftest/plan/decl.json")).policy_plan.deployment_identity.customer_managed_policies)) &&
      toset(keys(m)) == toset([for a in jsondecode(file("../../../../conftest/plan/decl.json")).policy_plan.deployment_identity.customer_managed_policies : trimprefix(a, "module.deployment_identity.module.github_oidc.aws_iam_policy.")]) &&
      alltrue([for p in flatten(values(m)) : length(p.policy) <= (endswith(p.name, "-ci-service-resource-boundary") ? 6000 : 5529)])
    ])
    error_message = "customer managed policy が決定21 の長さ（5,529 文字。払い出しの資源の role の boundary は 6,000 文字）を超えているか、長さを測る policy の集合が conftest/plan/decl.json の deployment_identity.customer_managed_policies と一致していないか、宣言に重複があります。"
  }

  # inline policy は role ごとに 9,216 文字（10,240 文字の 90%）以下（決定21）。
  assert {
    condition     = alltrue([for x in concat([for k, x in aws_iam_role_policy.this : { name = k, length = length(x.policy) }], [{ name = "apply_identity", length = length(aws_iam_role_policy.apply_identity.policy) }], [for k, x in aws_iam_role_policy.service : { name = format("service-%s", k), length = length(x.policy) }]) : x.length <= 9216])
    error_message = "境界の入力で、role の inline policy のどれかが 9,216 文字（10,240 文字の 90%）を超えています。"
  }
  # 組織の入力が決定21 の境界の最長（RCP の24件・10文字の ID、6つの OU、12桁の6つのメンバー、5つの型、最長の ID の形）で、24件の policy の ARN が
  # 統制の読み取りの文に過不足なく並ぶこと。fixture が短くなると、長さの assert は短い文書で通る。
  assert {
    condition = (
      can(regex("^o-[0-9a-z]{10}$", var.organization.id)) && can(regex("/r-[0-9a-z]{4}$", var.organization.root_arn)) &&
      length(var.organization.organizational_unit_arns) == 6 && alltrue([for a in values(var.organization.organizational_unit_arns) : can(regex("/ou-[0-9a-z]{4}-[0-9a-z]{8}$", a))]) &&
      length(var.organization.member_account_arns) == 6 && alltrue([for a in concat([var.organization.management_account_arn], values(var.organization.member_account_arns)) : can(regex("/[0-9]{12}$", a))]) &&
      toset(var.organization.policy_types) == toset(["DECLARATIVE_POLICY_EC2", "GUARDDUTY_POLICY", "INSPECTOR_POLICY", "RESOURCE_CONTROL_POLICY", "SERVICE_CONTROL_POLICY"]) &&
      length(toset(values(var.organization.policy_arns))) == 24 && alltrue([for a in values(var.organization.policy_arns) : can(regex("/resource_control_policy/p-[0-9a-z_]{10}$", a))]) &&
      toset(flatten([for st in jsondecode(aws_iam_policy.governance_read_3[0].policy).Statement : st.Resource if try(st.Sid, "") == "ReadOrganizationPoliciesByArn"])) == toset(values(var.organization.policy_arns))
    )
    error_message = "境界の run の organization が、決定21 の境界の最長の形（RCP の24件・10文字の ID、6つの OU、6つのメンバー）でないか、policy の ARN が統制の読み取りの文書に並んでいません。"
  }
}

run "policy_length_governance_read_aws" {
  command   = apply
  state_key = "policy_length_governance_read_aws"

  variables {
    # 組織の構成物の ARN。決定21 の入力 organization の境界の最長（policy 24・OU 6・メンバー 6、policy は ID が10文字で型の名前が最も長いもの）で長さを測る。
    organization = {
      id                       = "o-0000000001"
      root_arn                 = "arn:aws:organizations::123456789012:root/o-0000000001/r-0001"
      management_account_arn   = "arn:aws:organizations::123456789012:account/o-0000000001/123456789012"
      member_account_arns      = { for i, e in ["dev", "stg", "prd", "sandbox", "security", "log-archive"] : e => format("arn:aws:organizations::123456789012:account/o-0000000001/%012d", i + 31) }
      organizational_unit_arns = { for i, n in ["Security", "Workloads", "Sandbox", "PolicyStaging", "Prod", "NonProd"] : n => format("arn:aws:organizations::123456789012:ou/o-0000000001/ou-0001-%08d", i + 1) }
      policy_arns              = { for i in range(24) : format("p%02d", i) => format("arn:aws:organizations::123456789012:policy/o-0000000001/resource_control_policy/p-%010d", i + 1) }
      policy_types             = ["DECLARATIVE_POLICY_EC2", "GUARDDUTY_POLICY", "INSPECTOR_POLICY", "RESOURCE_CONTROL_POLICY", "SERVICE_CONTROL_POLICY"]
    }
    log_archive_account_id = format("%012d", 21)
    env                    = "admin"
    name_prefix            = "abcdefghijklmnopqrstuvwxyz0123456-log-archive"
    bootstrap_read_role    = { name = format("b%063d", 5), path = format("/%064d/", 6) }
    # 6つの env に別の ID を置く理由は policy_length と同じ。
    bootstrap_member_account_ids       = { for i, e in ["dev", "stg", "prd", "sandbox", "security", "log-archive"] : e => format("%012d", i + 1) }
    identity_center_instance_arn       = format("arn:aws:sso:::instance/ssoins-%016d", 7)
    identity_center_member_account_ids = { for i, e in ["dev", "stg", "prd", "sandbox", "security", "log-archive"] : e => format("%012d", i + 11) }
    state_bucket_arn                   = format("arn:aws:s3:::%063d", 1)
    state_key_arn                      = "arn:aws:kms:ap-southeast-2:123456789012:key/1234abcd-12ab-34cd-56ef-1234567890ab"
    output_key_arn                     = "arn:aws:kms:ap-southeast-2:123456789012:key/5678abcd-12ab-34cd-56ef-1234567890ab"
    plan_output_bucket_arn             = format("arn:aws:s3:::%063d", 2)
    apply_output_bucket_arn            = format("arn:aws:s3:::%063d", 3)
    # break-glass の組のうち、統制の読み取りの policy が最も長くなる組（user 1・group 1・role 2）。role は ARN と StackSet の
    # ARN の2か所に現れるので、group を role に替えると長くなる。
    break_glass_arns = [
      format("arn:aws:iam::123456789012:user/break-glass/%064d", 1),
      format("arn:aws:iam::123456789012:group/break-glass/%0128d", 2),
      format("arn:aws:iam::123456789012:role/break-glass/r%063d", 3),
      format("arn:aws:iam::123456789012:role/break-glass/r%063d", 4),
    ]
    # report の Bucket の名前は63文字、role と alias は project が13文字のときの名前（organization-baseline の internal/ec2-report）。
    ec2_report = {
      bucket_arn     = format("arn:aws:s3:::%063d", 4)
      role_arn       = "arn:aws:iam::123456789012:role/ec2-report/abcdefghijklm-ec2-report"
      key_alias_name = "alias/abcdefghijklm-ec2-report"
    }
  }

  override_data {
    target = data.aws_partition.current
    values = { partition = "aws" }
  }
  override_data {
    target = data.aws_region.current
    values = { region = "ap-southeast-2" }
  }
  override_resource {
    target = aws_iam_openid_connect_provider.github
    values = { arn = "arn:aws:iam::123456789012:oidc-provider/token.actions.githubusercontent.com" }
  }

  assert {
    condition     = length(local.break_glass_role_arns) == 2 && length(local.break_glass_group_arns) == 1 && length(local.break_glass_user_arns) == 1
    error_message = "この run の break-glass の組が、user 1・group 1・role 2 になっていません。"
  }

  # 統制の読み取りの3つの policy と、委任管理者の指定と組織の構成と Organizations policy の policy（-governance-2・-5・-6）は、入力の境界で上限の 90%（5,529 文字）に収める
  # （deployment-identity/ADR-0201 決定21）。
  assert {
    condition     = length(concat(aws_iam_policy.governance_read, aws_iam_policy.governance_read_2, aws_iam_policy.governance_read_3, aws_iam_policy.governance_2, aws_iam_policy.governance_5, aws_iam_policy.governance_6)) == 6 && alltrue([for p in concat(aws_iam_policy.governance_read, aws_iam_policy.governance_read_2, aws_iam_policy.governance_read_3, aws_iam_policy.governance_2, aws_iam_policy.governance_5, aws_iam_policy.governance_6) : length(p.policy) <= 5529])
    error_message = "統制の読み取りの policy か、委任管理者の指定・組織の構成・Organizations policy の policy が無いか、上限の 90%（5,529 文字）を超えています: ${join(", ", [for p in concat(aws_iam_policy.governance_read, aws_iam_policy.governance_read_2, aws_iam_policy.governance_read_3, aws_iam_policy.governance_2, aws_iam_policy.governance_5, aws_iam_policy.governance_6) : "${p.name}=${length(p.policy)}"])}"
  }

  assert {
    condition     = alltrue([for p in concat(aws_iam_policy.governance, aws_iam_policy.governance_2, aws_iam_policy.governance_5, aws_iam_policy.governance_6, aws_iam_policy.members, aws_iam_policy.governance_read, aws_iam_policy.governance_read_2, aws_iam_policy.governance_read_3, aws_iam_policy.governance_3, aws_iam_policy.governance_4) : length(p.policy) <= 6144])
    error_message = "統制の customer managed policy が 6,144 文字を超えています: ${join(", ", [for p in concat(aws_iam_policy.governance, aws_iam_policy.governance_2, aws_iam_policy.governance_5, aws_iam_policy.governance_6, aws_iam_policy.members, aws_iam_policy.governance_read, aws_iam_policy.governance_read_2, aws_iam_policy.governance_read_3, aws_iam_policy.governance_3, aws_iam_policy.governance_4) : "${p.name}=${length(p.policy)}"])}"
  }

  assert {
    condition     = [for st in jsondecode(aws_iam_policy.governance_read_3[0].policy).Statement : length(st.Resource) if endswith(st.Sid, "ByArn")] == [6, 24, 7]
    error_message = "aws の長さの境界で、完全な ARN の読み取りの OU・policy・アカウントの件数が入力と違います。"
  }
  assert {
    condition     = alltrue([for p in concat([aws_iam_policy.workload, aws_iam_policy.workload_2, aws_iam_policy.workload_read, aws_iam_policy.workload_read_2], aws_iam_policy.governance_3, aws_iam_policy.governance_5, aws_iam_policy.members) : length(p.policy) <= 5529])
    error_message = "apply の role の workload・workload-2・workload-read・workload-read-2 か、apply-identity の role の governance-3・governance-5・members の policy が 5,529 文字（6,144 文字の 90%）を超えています（決定21。同じ role の同じ役割の policy へ完結した文を移してください）: ${join(", ", [for p in concat([aws_iam_policy.workload, aws_iam_policy.workload_2, aws_iam_policy.workload_read, aws_iam_policy.workload_read_2], aws_iam_policy.governance_3, aws_iam_policy.governance_5, aws_iam_policy.members) : "${p.name}=${length(p.policy)}" if length(p.policy) > 5529])}"
  }
  # 測る policy が在り、割当先（管理アカウントを含めて7つ）と立ち上げの中のメンバー（6つ）の ARN が文に並ぶこと。どれかが欠けるか
  # 重なると、長さの assert は短い文書で通る。
  assert {
    condition = (
      length(aws_iam_policy.members) == 1 && length(aws_iam_policy.governance_3) == 1 && length(aws_iam_policy.governance_5) == 1 &&
      [for sid in ["ManageIdentityCenterAssignments", "ReadIdentityCenterAssignments"] : length(flatten([for s in jsondecode(aws_iam_policy.governance_3[0].policy).Statement : s.Resource if s.Sid == sid]))] == [7, 7] &&
      length(flatten([for s in jsondecode(aws_iam_policy.governance_read_2[0].policy).Statement : s.Resource if s.Sid == "ReadIdentityCenterAssignments"])) == 7 &&
      length(flatten([for s in jsondecode(aws_iam_policy.members[0].policy).Statement : s.Resource if s.Sid == "AssumeBootstrapAccessRoles"])) == 6
    )
    error_message = "境界の run で、members・governance-3・governance-5 のどれかが無いか、Identity Center の割当先が7つか立ち上げの中のメンバーが6つ、文に並んでいません。"
  }

  # 長さを測る policy の集合は conftest/plan/decl.json の deployment_identity.customer_managed_policies と一致し、どれも決定21 の長さに収まる。
  assert {
    condition = alltrue([
      for m in [{
        governance            = aws_iam_policy.governance
        governance_2          = aws_iam_policy.governance_2
        governance_5          = aws_iam_policy.governance_5
        governance_6          = aws_iam_policy.governance_6
        governance_read       = aws_iam_policy.governance_read
        governance_3          = aws_iam_policy.governance_3
        governance_4          = aws_iam_policy.governance_4
        governance_read_2     = aws_iam_policy.governance_read_2
        governance_read_3     = aws_iam_policy.governance_read_3
        members               = aws_iam_policy.members
        manage                = [aws_iam_policy.manage]
        workload              = [aws_iam_policy.workload]
        workload_read         = [aws_iam_policy.workload_read]
        workload_2            = [aws_iam_policy.workload_2]
        workload_read_2       = [aws_iam_policy.workload_read_2]
        workload_3            = [aws_iam_policy.workload_3]
        security_tooling      = aws_iam_policy.security_tooling
        security_tooling_read = aws_iam_policy.security_tooling_read
        audit_evidence        = aws_iam_policy.audit_evidence
        audit_evidence_read   = aws_iam_policy.audit_evidence_read
        audit_evidence_2      = aws_iam_policy.audit_evidence_2
        audit_evidence_read_2 = aws_iam_policy.audit_evidence_read_2
        image_registry        = aws_iam_policy.image_registry
        image_registry_read   = aws_iam_policy.image_registry_read
        image_registry_roles  = values(aws_iam_policy.image_registry_roles)
        manage_2              = aws_iam_policy.manage_2
        manage_3              = aws_iam_policy.manage_3
        boundary_read         = aws_iam_policy.boundary_read
        service_read          = aws_iam_policy.service_read
        service_manage        = aws_iam_policy.service_manage
        service_boundary      = values(aws_iam_policy.service_boundary)
        boundary              = values(aws_iam_policy.boundary)
        integration_boundary  = aws_iam_policy.integration_boundary
        replica               = values(aws_iam_policy.replica)
      }] :
      length(jsondecode(file("../../../../conftest/plan/decl.json")).policy_plan.deployment_identity.customer_managed_policies) == length(toset(jsondecode(file("../../../../conftest/plan/decl.json")).policy_plan.deployment_identity.customer_managed_policies)) &&
      toset(keys(m)) == toset([for a in jsondecode(file("../../../../conftest/plan/decl.json")).policy_plan.deployment_identity.customer_managed_policies : trimprefix(a, "module.deployment_identity.module.github_oidc.aws_iam_policy.")]) &&
      alltrue([for p in flatten(values(m)) : length(p.policy) <= (endswith(p.name, "-ci-service-resource-boundary") ? 6000 : 5529)])
    ])
    error_message = "customer managed policy が決定21 の長さ（5,529 文字。払い出しの資源の role の boundary は 6,000 文字）を超えているか、長さを測る policy の集合が conftest/plan/decl.json の deployment_identity.customer_managed_policies と一致していないか、宣言に重複があります。"
  }

  # inline policy は role ごとに 9,216 文字（10,240 文字の 90%）以下（決定21）。
  assert {
    condition     = alltrue([for x in concat([for k, x in aws_iam_role_policy.this : { name = k, length = length(x.policy) }], [{ name = "apply_identity", length = length(aws_iam_role_policy.apply_identity.policy) }], [for k, x in aws_iam_role_policy.service : { name = format("service-%s", k), length = length(x.policy) }]) : x.length <= 9216])
    error_message = "境界の入力で、role の inline policy のどれかが 9,216 文字（10,240 文字の 90%）を超えています。"
  }
  # 組織の入力が決定21 の境界の最長（RCP の24件・10文字の ID、6つの OU、12桁の6つのメンバー、5つの型、最長の ID の形）で、24件の policy の ARN が
  # 統制の読み取りの文に過不足なく並ぶこと。fixture が短くなると、長さの assert は短い文書で通る。
  assert {
    condition = (
      can(regex("^o-[0-9a-z]{10}$", var.organization.id)) && can(regex("/r-[0-9a-z]{4}$", var.organization.root_arn)) &&
      length(var.organization.organizational_unit_arns) == 6 && alltrue([for a in values(var.organization.organizational_unit_arns) : can(regex("/ou-[0-9a-z]{4}-[0-9a-z]{8}$", a))]) &&
      length(var.organization.member_account_arns) == 6 && alltrue([for a in concat([var.organization.management_account_arn], values(var.organization.member_account_arns)) : can(regex("/[0-9]{12}$", a))]) &&
      toset(var.organization.policy_types) == toset(["DECLARATIVE_POLICY_EC2", "GUARDDUTY_POLICY", "INSPECTOR_POLICY", "RESOURCE_CONTROL_POLICY", "SERVICE_CONTROL_POLICY"]) &&
      length(toset(values(var.organization.policy_arns))) == 24 && alltrue([for a in values(var.organization.policy_arns) : can(regex("/resource_control_policy/p-[0-9a-z_]{10}$", a))]) &&
      toset(flatten([for st in jsondecode(aws_iam_policy.governance_read_3[0].policy).Statement : st.Resource if try(st.Sid, "") == "ReadOrganizationPoliciesByArn"])) == toset(values(var.organization.policy_arns))
    )
    error_message = "境界の run の organization が、決定21 の境界の最長の形（RCP の24件・10文字の ID、6つの OU、6つのメンバー）でないか、policy の ARN が統制の読み取りの文書に並んでいません。"
  }
}

run "policy_length_outside_admin" {
  command   = apply
  state_key = "policy_length_outside_admin"

  assert {
    condition     = contains([for st in jsondecode(aws_iam_policy.audit_evidence[0].policy).Statement : st.Sid], "PutWorkloadObjectLock") && contains([for st in jsondecode(aws_iam_policy.workload_read_2.policy).Statement : st.Sid], "DescribeOrganization") && length(aws_iam_policy.audit_evidence_read) == 1 && keys(aws_iam_policy.boundary) == ["audit-evidence-config", "audit-evidence-guardduty", "ops-notification"]
    error_message = "境界の入力の env で、audit-evidence の policy に Object Lock の文が、workload-read-2 に DescribeOrganization の文が、audit-evidence の読み取りの policy と boundary がありません。"
  }

  variables {
    # 組織の構成物の ARN。決定21 の入力 organization の境界の最長（policy 24・OU 6・メンバー 6、policy は ID が10文字で型の名前が最も長いもの）で長さを測る。
    organization = {
      id                       = "o-0000000001"
      root_arn                 = "arn:aws-us-gov:organizations::123456789012:root/o-0000000001/r-0001"
      management_account_arn   = "arn:aws-us-gov:organizations::123456789012:account/o-0000000001/123456789012"
      member_account_arns      = { for i, e in ["dev", "stg", "prd", "sandbox", "security", "log-archive"] : e => format("arn:aws-us-gov:organizations::123456789012:account/o-0000000001/%012d", i + 31) }
      organizational_unit_arns = { for i, n in ["Security", "Workloads", "Sandbox", "PolicyStaging", "Prod", "NonProd"] : n => format("arn:aws-us-gov:organizations::123456789012:ou/o-0000000001/ou-0001-%08d", i + 1) }
      policy_arns              = { for i in range(24) : format("p%02d", i) => format("arn:aws-us-gov:organizations::123456789012:policy/o-0000000001/resource_control_policy/p-%010d", i + 1) }
      policy_types             = ["DECLARATIVE_POLICY_EC2", "GUARDDUTY_POLICY", "INSPECTOR_POLICY", "RESOURCE_CONTROL_POLICY", "SERVICE_CONTROL_POLICY"]
    }
    log_archive_account_id       = format("%012d", 21)
    env                          = "log-archive"
    audit_evidence_sources       = { config_account_ids = [for i in range(16) : format("%012d", 111111111100 + i)], guardduty_finding_account_ids = [for i in range(16) : format("%012d", 222222222200 + i)] }
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
    name_prefix                  = "abcdefghijklmnopqrstuvwxyz0123456-log-archive"
    state_bucket_arn             = format("arn:aws-us-gov:s3:::%063d", 1)
    state_key_arn                = "arn:aws-us-gov:kms:us-isof-south-1:123456789012:key/1234abcd-12ab-34cd-56ef-1234567890ab"
    output_key_arn               = "arn:aws-us-gov:kms:us-isof-south-1:123456789012:key/5678abcd-12ab-34cd-56ef-1234567890ab"
    plan_output_bucket_arn       = format("arn:aws-us-gov:s3:::%063d", 2)
    apply_output_bucket_arn      = format("arn:aws-us-gov:s3:::%063d", 3)
    break_glass_arns             = [for i in range(4) : format("arn:aws-us-gov:iam::123456789012:group/break-glass/%0128d", i)]
  }

  override_data {
    target = data.aws_partition.current
    values = { partition = "aws-us-gov" }
  }
  override_data {
    target = data.aws_region.current
    values = { region = "us-isof-south-1" }
  }
  override_resource {
    target = aws_iam_openid_connect_provider.github
    values = { arn = "arn:aws-us-gov:iam::123456789012:oidc-provider/token.actions.githubusercontent.com" }
  }

  assert {
    condition = (
      contains(keys(var.aws_partitions), data.aws_partition.current.partition) &&
      length(data.aws_partition.current.partition) == max([for p in keys(var.aws_partitions) : length(p)]...)
    )
    error_message = "境界の入力の partition が、aws_partitions の中で最も長いものになっていません。"
  }

  assert {
    condition = (
      contains(flatten(values(var.aws_partitions)), data.aws_region.current.region) &&
      length(data.aws_region.current.region) == max([for r in flatten(values(var.aws_partitions)) : length(r)]...)
    )
    error_message = "境界の入力の region が、aws_partitions の中で最も長いものになっていません。"
  }

  assert {
    condition = alltrue([
      for a in [var.state_bucket_arn, var.plan_output_bucket_arn, var.apply_output_bucket_arn, aws_iam_openid_connect_provider.github.arn] :
      startswith(a, "arn:${data.aws_partition.current.partition}:")
    ])
    error_message = "境界の入力の Bucket か OIDC provider の ARN が、境界の partition のものになっていません。"
  }

  assert {
    condition = alltrue([
      for a in [var.state_bucket_arn, var.plan_output_bucket_arn, var.apply_output_bucket_arn] :
      length(trimprefix(a, "arn:${data.aws_partition.current.partition}:s3:::")) == 63
    ])
    error_message = "境界の入力の長さが、Bucket 名の 63 文字になっていません。"
  }

  assert {
    condition = (
      length(var.break_glass_arns) == 4 &&
      alltrue([for a in var.break_glass_arns : strcontains(a, ":group/") && length(element(split("/", a), 2)) == 128])
    )
    error_message = "境界の入力の break-glass が、名前が上限の group 4つになっていません。"
  }

  assert {
    condition     = length(aws_iam_role.this["unlock_identity"].name) == 64
    error_message = "境界の入力で、最も長い role 名が IAM の上限の 64 文字になっていません。"
  }

  assert {
    condition     = alltrue(concat([for a in flatten([for s in concat(jsondecode(aws_iam_policy.manage.policy).Statement, jsondecode(aws_iam_role_policy.apply_identity.policy).Statement) : s.Condition.ArnEquals["iam:PolicyARN"] if contains(["AttachApplyWorkloadPolicy", "AttachPlanReadPolicy", "AttachApplyIdentityPolicies"], try(s.Sid, ""))]) : length(element(split("/", a), 1)) <= 128], [for p in values(aws_iam_policy.boundary) : length(p.name) <= 128]))
    error_message = "境界の入力で、CI の customer managed policy の名前が IAM の上限の 128 文字を超えています。"
  }

  assert {
    condition     = length(aws_iam_role_policy.this) == 7
    error_message = "apply-identity 以外の role の inline policy の数が7つではありません。測る policy を見直してください。"
  }

  assert {
    condition     = alltrue([for p in values(aws_iam_role_policy.this) : length(p.policy) <= 10240])
    error_message = "inline policy が 10,240 文字を超えている role があります: ${join(", ", [for k, p in aws_iam_role_policy.this : k if length(p.policy) > 10240])}"
  }

  assert {
    condition     = length(aws_iam_role_policy.apply_identity.policy) <= 10240
    error_message = "apply-identity の role の inline policy が 10,240 文字を超えています。"
  }

  assert {
    condition     = length(aws_iam_policy.boundary) == 3 && length(aws_iam_policy.workload.policy) <= 6144 && length(aws_iam_policy.workload_read.policy) <= 6144 && length(aws_iam_policy.workload_2.policy) <= 6144 && length(aws_iam_policy.workload_read_2.policy) <= 6144 && length(aws_iam_policy.workload_3.policy) <= 6144
    error_message = "apply の role の workload の policy が 6,144 文字を超えているか、boundary の数が3つではありません。測る policy を見直してください。"
  }

  assert {
    condition     = alltrue([for p in concat([aws_iam_policy.workload, aws_iam_policy.workload_2, aws_iam_policy.workload_read, aws_iam_policy.workload_read_2], aws_iam_policy.governance_3, aws_iam_policy.governance_5, aws_iam_policy.members) : length(p.policy) <= 5529])
    error_message = "apply の role の workload・workload-2・workload-read・workload-read-2 か、apply-identity の role の governance-3・governance-5・members の policy が 5,529 文字（6,144 文字の 90%）を超えています（決定21。同じ role の同じ役割の policy へ完結した文を移してください）: ${join(", ", [for p in concat([aws_iam_policy.workload, aws_iam_policy.workload_2, aws_iam_policy.workload_read, aws_iam_policy.workload_read_2], aws_iam_policy.governance_3, aws_iam_policy.governance_5, aws_iam_policy.members) : "${p.name}=${length(p.policy)}" if length(p.policy) > 5529])}"
  }

  assert {
    condition     = keys(aws_iam_policy.boundary) == ["audit-evidence-config", "audit-evidence-guardduty", "ops-notification"] && alltrue([for p in values(aws_iam_policy.boundary) : length(p.policy) <= 5529])
    error_message = "boundary が無いか、上限の 90%（5,529 文字。deployment-identity/ADR-0201 決定21）を超えています: env=${var.env} partition=${data.aws_partition.current.partition} ${join(", ", [for k, p in aws_iam_policy.boundary : "${k}=${length(p.policy)}"])}"
  }

  # 公開入力の上限（各16件）の Config と GuardDuty を同時に渡しても、両 boundary は 5,529 文字以内に収まり、
  # 保管庫の複製は各 ID の完全な接頭辞だけを許す（deployment-identity/ADR-0201 決定15・21）。
  assert {
    condition     = alltrue([for k in ["audit-evidence-config", "audit-evidence-guardduty"] : length(aws_iam_policy.boundary[k].policy) <= 5529]) && [for p in [aws_iam_policy.audit_evidence_2[0], aws_iam_policy.audit_evidence_read_2[0]] : length(one(jsondecode(p.policy).Statement).Resource)] == [32, 32]
    error_message = "Config と GuardDuty が各16件のとき、audit-evidence の boundary が上限の 90%（5,529 文字）を超えているか、長さを測る alarm の専用の頁が 32 の ARN を持っていません。"
  }

  # audit-evidence の2つの boundary は共有の Deny を持たず、Allow のどの文も、apply の role の共有の Deny（Sid の無い Deny）の
  # どの文とも、Action と Resource の両方では交わらない（決定15）。Action は glob を大文字・小文字を区別せずに当て、NotAction は
  # 列挙の外の Action を重なりとみなす。Resource は一方が wildcard を持たなければ他方の glob を当て、両方が持てば最初の
  # wildcard の前までの前方一致を重なりとみなす（重なりを見落とさない側に倒す）。Condition は見ない。
  assert {
    condition = (
      [for k in ["audit-evidence-config", "audit-evidence-guardduty"] : [for st in jsondecode(aws_iam_policy.boundary[k].policy).Statement : st.Effect]] == [for k in range(2) : ["Allow", "Allow", "Allow", "Allow"]] &&
      length([for s in jsondecode(aws_iam_role_policy.this["apply"].policy).Statement : s if s.Effect == "Deny" && !contains(keys(s), "Sid")]) == 6 &&
      # 照合が空振りしないよう、Allow は具体名の Action と ARN の Resource を持ち、Deny は Action か NotAction のどちらか一方の key と
      # Resource を持ち、その要素はどれも空白の無い印字可能な ASCII の文字列である。
      alltrue(flatten([for k in ["audit-evidence-config", "audit-evidence-guardduty"] : [for a in jsondecode(aws_iam_policy.boundary[k].policy).Statement : length(flatten([try(a.Action, [])])) > 0 && length(flatten([try(a.Resource, [])])) > 0 && alltrue([for x in flatten([try(a.Action, [])]) : can(regex("^[a-z0-9-]+:[A-Za-z0-9]+$", x))]) && alltrue([for r in flatten([try(a.Resource, [])]) : can(regex("^arn:[a-z-]+:[a-z0-9-]+:", r))])]])) &&
      alltrue([for d in [for s in jsondecode(aws_iam_role_policy.this["apply"].policy).Statement : s if s.Effect == "Deny" && !contains(keys(s), "Sid")] : contains(keys(d), "Resource") && contains(keys(d), "Action") != contains(keys(d), "NotAction") && length(flatten([try(d.Resource, [])])) > 0 && length(flatten([try(d.Action, d.NotAction, [])])) > 0 && alltrue([for x in flatten([try(d.Resource, []), try(d.Action, []), try(d.NotAction, [])]) : can(regex("^[!-~]+$", x))])]) &&
      alltrue(flatten([
        for k in ["audit-evidence-config", "audit-evidence-guardduty"] : [
          for a in jsondecode(aws_iam_policy.boundary[k].policy).Statement : [
            for d in [for s in jsondecode(aws_iam_role_policy.this["apply"].policy).Statement : s if s.Effect == "Deny" && !contains(keys(s), "Sid")] : !(
              anytrue([for x in flatten([a.Action]) : length(flatten([try(d.NotAction, [])])) > 0 ? !contains([for n in flatten([try(d.NotAction, [])]) : lower(n)], lower(x)) : anytrue([for q in flatten([try(d.Action, [])]) : can(regex(join("", ["^(?i)", replace(replace(replace(q, "/([.+^$()\\[\\]{}|\\\\])/", "\\$1"), "*", ".*"), "?", "."), "$"]), x))])]) &&
              anytrue(flatten([for r in flatten([a.Resource]) : [for q in flatten([d.Resource]) : can(regex(join("", ["^", replace(replace(replace(q, "/([.+^$()\\[\\]{}|\\\\])/", "\\$1"), "*", ".*"), "?", "."), "$"]), r)) || can(regex(join("", ["^", replace(replace(replace(r, "/([.+^$()\\[\\]{}|\\\\])/", "\\$1"), "*", ".*"), "?", "."), "$"]), q)) || (can(regex("[*?]", r)) && can(regex("[*?]", q)) && (startswith(split("*", replace(r, "?", "*"))[0], split("*", replace(q, "?", "*"))[0]) || startswith(split("*", replace(q, "?", "*"))[0], split("*", replace(r, "?", "*"))[0])))]]))
            )
          ]
        ]
      ]))
    )
    error_message = "audit-evidence の boundary が Allow の4文だけでないか、apply の role の共有の Deny が6文でないか、照合する文の Action・Resource が空か wildcard を含むか、boundary の Allow のどれかが共有の Deny のどれかと Action と Resource の両方で重なりえます（決定15。重なるなら共有の Deny を boundary に戻すかを決め直す）。"
  }

  assert {
    condition = (
      one([for st in jsondecode(aws_iam_policy.boundary["audit-evidence-config"].policy).Statement : st.Resource if try(st.Sid, "") == "ReplicateToVault"]) == [for i in range(16) : join("", ["arn:aws-us-gov:s3:::abcdefghijklmnopqrstuvwxyz0123456-log-archive-audit-123456789012-us-isof-south-1-an/AWSLogs/", format("%012d", 111111111100 + i), "/Config/*"])] &&
      one([for st in jsondecode(aws_iam_policy.boundary["audit-evidence-guardduty"].policy).Statement : st.Resource if try(st.Sid, "") == "ReplicateToVault"]) == [for i in range(16) : join("", ["arn:aws-us-gov:s3:::abcdefghijklmnopqrstuvwxyz0123456-log-archive-audit-123456789012-us-isof-south-1-an/AWSLogs/", format("%012d", 222222222200 + i), "/GuardDuty/*"])]
    )
    error_message = "Config と GuardDuty が各16件のとき、boundary の ReplicateToVault の Resource が、16件の ID の保管庫の完全な ARN になっていません。"
  }

  assert {
    condition = alltrue([
      for m in [{
        governance            = aws_iam_policy.governance
        governance_2          = aws_iam_policy.governance_2
        governance_5          = aws_iam_policy.governance_5
        governance_6          = aws_iam_policy.governance_6
        governance_read       = aws_iam_policy.governance_read
        governance_3          = aws_iam_policy.governance_3
        governance_4          = aws_iam_policy.governance_4
        governance_read_2     = aws_iam_policy.governance_read_2
        governance_read_3     = aws_iam_policy.governance_read_3
        members               = aws_iam_policy.members
        manage                = [aws_iam_policy.manage]
        workload              = [aws_iam_policy.workload]
        workload_read         = [aws_iam_policy.workload_read]
        workload_2            = [aws_iam_policy.workload_2]
        workload_read_2       = [aws_iam_policy.workload_read_2]
        workload_3            = [aws_iam_policy.workload_3]
        security_tooling      = aws_iam_policy.security_tooling
        security_tooling_read = aws_iam_policy.security_tooling_read
        audit_evidence        = aws_iam_policy.audit_evidence
        audit_evidence_read   = aws_iam_policy.audit_evidence_read
        audit_evidence_2      = aws_iam_policy.audit_evidence_2
        audit_evidence_read_2 = aws_iam_policy.audit_evidence_read_2
        image_registry        = aws_iam_policy.image_registry
        image_registry_read   = aws_iam_policy.image_registry_read
        image_registry_roles  = values(aws_iam_policy.image_registry_roles)
        manage_2              = aws_iam_policy.manage_2
        manage_3              = aws_iam_policy.manage_3
        boundary_read         = aws_iam_policy.boundary_read
        service_read          = aws_iam_policy.service_read
        service_manage        = aws_iam_policy.service_manage
        service_boundary      = values(aws_iam_policy.service_boundary)
        boundary              = values(aws_iam_policy.boundary)
        integration_boundary  = aws_iam_policy.integration_boundary
        replica               = values(aws_iam_policy.replica)
      }] :
      length(jsondecode(file("../../../../conftest/plan/decl.json")).policy_plan.deployment_identity.customer_managed_policies) == length(toset(jsondecode(file("../../../../conftest/plan/decl.json")).policy_plan.deployment_identity.customer_managed_policies)) &&
      toset(keys(m)) == toset([for a in jsondecode(file("../../../../conftest/plan/decl.json")).policy_plan.deployment_identity.customer_managed_policies : trimprefix(a, "module.deployment_identity.module.github_oidc.aws_iam_policy.")]) &&
      alltrue([for p in flatten(values(m)) : length(p.policy) <= (endswith(p.name, "-ci-service-resource-boundary") ? 6000 : 5529)])
    ])
    error_message = "customer managed policy が決定21 の長さ（5,529 文字。払い出しの資源の role の boundary は 6,000 文字）を超えているか、長さを測る policy の集合が conftest/plan/decl.json の deployment_identity.customer_managed_policies と一致していないか、宣言に重複があります。"
  }

  # inline policy は role ごとに 9,216 文字（10,240 文字の 90%）以下（決定21）。
  assert {
    condition     = alltrue([for x in concat([for k, x in aws_iam_role_policy.this : { name = k, length = length(x.policy) }], [{ name = "apply_identity", length = length(aws_iam_role_policy.apply_identity.policy) }], [for k, x in aws_iam_role_policy.service : { name = format("service-%s", k), length = length(x.policy) }]) : x.length <= 9216])
    error_message = "境界の入力で、role の inline policy のどれかが 9,216 文字（10,240 文字の 90%）を超えています。"
  }
}

# 既定と違う partition とアカウントを与え、入力を読んだかを区別する。
run "policy_length_aws" {
  command   = apply
  state_key = "policy_length_aws"

  variables {
    # 組織の構成物の ARN。決定21 の入力 organization の境界の最長（policy 24・OU 6・メンバー 6、policy は ID が10文字で型の名前が最も長いもの）で長さを測る。
    organization = {
      id                       = "o-0000000001"
      root_arn                 = "arn:aws:organizations::123456789012:root/o-0000000001/r-0001"
      management_account_arn   = "arn:aws:organizations::123456789012:account/o-0000000001/123456789012"
      member_account_arns      = { for i, e in ["dev", "stg", "prd", "sandbox", "security", "log-archive"] : e => format("arn:aws:organizations::123456789012:account/o-0000000001/%012d", i + 31) }
      organizational_unit_arns = { for i, n in ["Security", "Workloads", "Sandbox", "PolicyStaging", "Prod", "NonProd"] : n => format("arn:aws:organizations::123456789012:ou/o-0000000001/ou-0001-%08d", i + 1) }
      policy_arns              = { for i in range(24) : format("p%02d", i) => format("arn:aws:organizations::123456789012:policy/o-0000000001/resource_control_policy/p-%010d", i + 1) }
      policy_types             = ["DECLARATIVE_POLICY_EC2", "GUARDDUTY_POLICY", "INSPECTOR_POLICY", "RESOURCE_CONTROL_POLICY", "SERVICE_CONTROL_POLICY"]
    }
    log_archive_account_id = format("%012d", 21)
    env                    = "admin"
    name_prefix            = "abcdefghijklmnopqrstuvwxyz0123456-log-archive"
    bootstrap_read_role    = { name = format("b%063d", 5), path = format("/%064d/", 6) }
    # 6つの env に別の ID を置く理由は policy_length と同じ。
    bootstrap_member_account_ids       = { for i, e in ["dev", "stg", "prd", "sandbox", "security", "log-archive"] : e => format("%012d", i + 1) }
    identity_center_instance_arn       = format("arn:aws:sso:::instance/ssoins-%016d", 7)
    identity_center_member_account_ids = { for i, e in ["dev", "stg", "prd", "sandbox", "security", "log-archive"] : e => format("%012d", i + 11) }
    state_bucket_arn                   = format("arn:aws:s3:::%063d", 1)
    state_key_arn                      = "arn:aws:kms:ap-southeast-2:123456789012:key/1234abcd-12ab-34cd-56ef-1234567890ab"
    output_key_arn                     = "arn:aws:kms:ap-southeast-2:123456789012:key/5678abcd-12ab-34cd-56ef-1234567890ab"
    plan_output_bucket_arn             = format("arn:aws:s3:::%063d", 2)
    apply_output_bucket_arn            = format("arn:aws:s3:::%063d", 3)
    break_glass_arns = [
      format("arn:aws:iam::123456789012:user/break-glass/%064d", 1),
      format("arn:aws:iam::123456789012:group/break-glass/%0128d", 2),
      format("arn:aws:iam::123456789012:group/break-glass/%0128d", 3),
      format("arn:aws:iam::123456789012:role/break-glass/r%063d", 4),
    ]
    # report の Bucket の名前は63文字、role と alias は project が13文字のときの名前（organization-baseline の internal/ec2-report）。
    ec2_report = {
      bucket_arn     = format("arn:aws:s3:::%063d", 4)
      role_arn       = "arn:aws:iam::123456789012:role/ec2-report/abcdefghijklm-ec2-report"
      key_alias_name = "alias/abcdefghijklm-ec2-report"
    }
  }

  override_data {
    target = data.aws_partition.current
    values = { partition = "aws" }
  }
  override_data {
    target = data.aws_region.current
    values = { region = "ap-southeast-2" }
  }
  override_resource {
    target = aws_iam_openid_connect_provider.github
    values = { arn = "arn:aws:iam::123456789012:oidc-provider/token.actions.githubusercontent.com" }
  }

  assert {
    condition = (
      data.aws_partition.current.partition == "aws"
    )
    error_message = "境界の入力の partition が aws ではありません。"
  }

  assert {
    condition = (
      contains(var.aws_partitions["aws"], data.aws_region.current.region) &&
      length(data.aws_region.current.region) == max([for r in var.aws_partitions["aws"] : length(r)]...)
    )
    error_message = "境界の入力の region が、aws の partition の中で最も長いものになっていません。"
  }

  assert {
    condition = alltrue([
      for a in [var.state_bucket_arn, var.plan_output_bucket_arn, var.apply_output_bucket_arn, aws_iam_openid_connect_provider.github.arn] :
      startswith(a, "arn:${data.aws_partition.current.partition}:")
    ])
    error_message = "境界の入力の Bucket か OIDC provider の ARN が、境界の partition のものになっていません。"
  }

  assert {
    condition = alltrue([
      for a in [var.state_bucket_arn, var.plan_output_bucket_arn, var.apply_output_bucket_arn] :
      length(trimprefix(a, "arn:${data.aws_partition.current.partition}:s3:::")) == 63
    ])
    error_message = "境界の入力の長さが、Bucket 名の 63 文字になっていません。"
  }

  assert {
    condition = (
      length([for a in var.break_glass_arns : a if strcontains(a, ":group/")]) == 2 &&
      length([for a in var.break_glass_arns : a if strcontains(a, ":user/")]) == 1 &&
      length([for a in var.break_glass_arns : a if strcontains(a, ":role/")]) == 1 &&
      alltrue([for a in var.break_glass_arns : length(element(split("/", a), 2)) == (strcontains(a, ":group/") ? 128 : 64)])
    )
    error_message = "境界の入力の break-glass が、admin で最も長い組成（名前が上限の group 2つと user・role）になっていません。"
  }

  assert {
    condition = (
      length(var.bootstrap_member_account_ids) == 6 && length(var.bootstrap_read_role.name) == 64 && length(var.bootstrap_read_role.path) == 66 &&
      length(one([for s in jsondecode(aws_iam_role_policy.this["plan"].policy).Statement : s.Resource if s.Sid == "AssumeBootstrapReadRoles"])) == 6 &&
      length(one([for s in jsondecode(aws_iam_policy.members[0].policy).Statement : s.Resource if s.Sid == "AssumeBootstrapAccessRoles"])) == 6
    )
    error_message = "境界の入力の立ち上げが、6つのメンバーの env の別々のアカウントと、上限の長さの読み取りの role の名前と path になっていないか、引き受けの Resource が6つではありません。"
  }

  assert {
    condition = (
      strcontains(aws_iam_policy.members[0].policy, format("stackset-target/r%063d:*", 4)) &&
      strcontains(aws_iam_policy.governance_read[0].policy, format("stackset/r%063d:*", 4))
    )
    error_message = "長さを測る文書に、break-glass の StackSet の文が入っていません。"
  }

  assert {
    condition     = length(aws_iam_role.this["unlock_identity"].name) == 64
    error_message = "境界の入力で、最も長い role 名が IAM の上限の 64 文字になっていません。"
  }

  assert {
    condition     = alltrue(concat([for a in flatten([for s in concat(jsondecode(aws_iam_policy.manage.policy).Statement, jsondecode(aws_iam_role_policy.apply_identity.policy).Statement) : s.Condition.ArnEquals["iam:PolicyARN"] if contains(["AttachApplyWorkloadPolicy", "AttachPlanReadPolicy", "AttachApplyIdentityPolicies"], try(s.Sid, ""))]) : length(element(split("/", a), 1)) <= 128], [for p in values(aws_iam_policy.boundary) : length(p.name) <= 128]))
    error_message = "境界の入力で、CI の customer managed policy の名前が IAM の上限の 128 文字を超えています。"
  }

  assert {
    condition     = length(aws_iam_role_policy.this) == 7
    error_message = "apply-identity 以外の role の inline policy の数が7つではありません。測る policy を見直してください。"
  }

  assert {
    condition     = alltrue([for p in values(aws_iam_role_policy.this) : length(p.policy) <= 10240])
    error_message = "inline policy が 10,240 文字を超えている role があります: ${join(", ", [for k, p in aws_iam_role_policy.this : k if length(p.policy) > 10240])}"
  }

  assert {
    condition     = length(aws_iam_role_policy.apply_identity.policy) <= 10240
    error_message = "apply-identity の role の inline policy が 10,240 文字を超えています。"
  }

  assert {
    condition     = length(aws_iam_policy.boundary) == 1 && length(aws_iam_policy.workload.policy) <= 6144 && length(aws_iam_policy.workload_read.policy) <= 6144 && length(aws_iam_policy.workload_2.policy) <= 6144 && length(aws_iam_policy.workload_read_2.policy) <= 6144 && length(aws_iam_policy.workload_3.policy) <= 6144
    error_message = "apply の role の workload の policy が 6,144 文字を超えているか、boundary の数が1つではありません。測る policy を見直してください。"
  }

  assert {
    condition     = alltrue([for p in concat([aws_iam_policy.workload, aws_iam_policy.workload_2, aws_iam_policy.workload_read, aws_iam_policy.workload_read_2], aws_iam_policy.governance_3, aws_iam_policy.governance_5, aws_iam_policy.members) : length(p.policy) <= 5529])
    error_message = "apply の role の workload・workload-2・workload-read・workload-read-2 か、apply-identity の role の governance-3・governance-5・members の policy が 5,529 文字（6,144 文字の 90%）を超えています（決定21。同じ role の同じ役割の policy へ完結した文を移してください）: ${join(", ", [for p in concat([aws_iam_policy.workload, aws_iam_policy.workload_2, aws_iam_policy.workload_read, aws_iam_policy.workload_read_2], aws_iam_policy.governance_3, aws_iam_policy.governance_5, aws_iam_policy.members) : "${p.name}=${length(p.policy)}" if length(p.policy) > 5529])}"
  }

  assert {
    condition     = keys(aws_iam_policy.boundary) == ["ops-notification"] && alltrue([for p in values(aws_iam_policy.boundary) : length(p.policy) <= 5529])
    error_message = "boundary が無いか、上限の 90%（5,529 文字。deployment-identity/ADR-0201 決定21）を超えています: env=${var.env} partition=${data.aws_partition.current.partition} ${join(", ", [for k, p in aws_iam_policy.boundary : "${k}=${length(p.policy)}"])}"
  }

  assert {
    condition     = length(aws_iam_policy.governance) == 1 && length(aws_iam_policy.members) == 1 && length(aws_iam_policy.governance_read) == 1 && length(aws_iam_policy.governance_read_2) == 1 && length(aws_iam_policy.governance_read_3) == 1 && length(aws_iam_policy.governance_3) == 1 && length(aws_iam_policy.governance_4) == 1
    error_message = "admin の統制とメンバーの role と統制の読み取りの3つと Identity Center の customer managed policy の数が、それぞれ1つではありません。測る policy を見直してください。"
  }

  assert {
    condition     = alltrue([for p in concat(aws_iam_policy.governance, aws_iam_policy.members, aws_iam_policy.governance_read, aws_iam_policy.governance_read_2, aws_iam_policy.governance_read_3, aws_iam_policy.governance_3, aws_iam_policy.governance_4) : length(p.policy) <= 6144])
    error_message = "統制かメンバーの role か統制の読み取りの3つか Identity Center の customer managed policy が 6,144 文字を超えています: ${join(", ", [for p in concat(aws_iam_policy.governance, aws_iam_policy.members, aws_iam_policy.governance_read, aws_iam_policy.governance_read_2, aws_iam_policy.governance_read_3, aws_iam_policy.governance_3, aws_iam_policy.governance_4) : "${p.name}=${length(p.policy)}"])}"
  }

  # 統制の読み取りの3つの policy と、委任管理者の指定と組織の構成と Organizations policy の policy（-governance-2・-5・-6）は、入力の境界で上限の 90%（5,529 文字）に収める
  # （deployment-identity/ADR-0201 決定21）。
  assert {
    condition     = length(concat(aws_iam_policy.governance_read, aws_iam_policy.governance_read_2, aws_iam_policy.governance_read_3, aws_iam_policy.governance_2, aws_iam_policy.governance_5, aws_iam_policy.governance_6)) == 6 && alltrue([for p in concat(aws_iam_policy.governance_read, aws_iam_policy.governance_read_2, aws_iam_policy.governance_read_3, aws_iam_policy.governance_2, aws_iam_policy.governance_5, aws_iam_policy.governance_6) : length(p.policy) <= 5529])
    error_message = "統制の読み取りの policy か、委任管理者の指定・組織の構成・Organizations policy の policy が無いか、上限の 90%（5,529 文字）を超えています: ${join(", ", [for p in concat(aws_iam_policy.governance_read, aws_iam_policy.governance_read_2, aws_iam_policy.governance_read_3, aws_iam_policy.governance_2, aws_iam_policy.governance_5, aws_iam_policy.governance_6) : "${p.name}=${length(p.policy)}"])}"
  }

  assert {
    condition     = one([for st in jsondecode(aws_iam_policy.boundary["ops-notification"].policy).Statement : st.Resource if(st.Effect == "Allow" && try(st.Action, "") == "sns:Publish")]) == ["arn:aws:sns:ap-southeast-2:123456789012:abcdefghijklmnopqrstuvwxyz0123456-log-archive-ops-notification", "arn:aws:sns:us-east-1:123456789012:abcdefghijklmnopqrstuvwxyz0123456-log-archive-ops-notification-us-east-1"]
    error_message = "aws の partition の境界の入力で、us-east-1 の ARN が足されていません。"
  }

  assert {
    condition = (
      length(one([for st in jsondecode(aws_iam_policy.workload_read.policy).Statement : st.Resource if st.Sid == "ReadWorkloadTopics"])) == 2 &&
      length(one([for st in jsondecode(aws_iam_policy.workload.policy).Statement : st.Resource if st.Sid == "ManageWorkloadSchedules"])) == 4 &&
      one([for st in jsondecode(aws_iam_policy.boundary["ops-notification"].policy).Statement : [st.Resource, st.Condition.StringEquals["kms:ViaService"]] if(st.Effect == "Allow" && can(st.Condition.StringEquals["kms:ViaService"]) && try(st.Action, null) == ["kms:Decrypt", "kms:GenerateDataKey"] && alltrue([for v in st.Condition.StringEquals["kms:ViaService"] : startswith(v, "sns.")]))]) == [
        [for r in [data.aws_region.current.region, "us-east-1"] : "arn:${data.aws_partition.current.partition}:kms:${r}:${data.aws_caller_identity.current.account_id}:key/*"],
        ["sns.${data.aws_region.current.region}.amazonaws.com", "sns.us-east-1.amazonaws.com"],
      ]
    )
    error_message = "aws の partition の境界の入力で、workload の2つの policy と boundary が2つの region の形になっていません。"
  }

  assert {
    condition = [for st in jsondecode(aws_iam_policy.workload_read_2.policy).Statement : st.Resource if contains(["ReadWorkloadBudgets", "ReadAnomalyDetection"], st.Sid)] == [
      "arn:aws:budgets::123456789012:budget/abcdefghijklmnopqrstuvwxyz0123456-log-archive-monthly-cost",
      ["arn:aws:ce::123456789012:anomalymonitor/*", "arn:aws:ce::123456789012:anomalysubscription/*"],
    ]
    error_message = "aws の partition の境界の入力で、Budgets と Cost Explorer の Resource が region を持つか、us-east-1 の分だけ増えています。"
  }

  assert {
    condition = alltrue([
      for m in [{
        governance            = aws_iam_policy.governance
        governance_2          = aws_iam_policy.governance_2
        governance_5          = aws_iam_policy.governance_5
        governance_6          = aws_iam_policy.governance_6
        governance_read       = aws_iam_policy.governance_read
        governance_3          = aws_iam_policy.governance_3
        governance_4          = aws_iam_policy.governance_4
        governance_read_2     = aws_iam_policy.governance_read_2
        governance_read_3     = aws_iam_policy.governance_read_3
        members               = aws_iam_policy.members
        manage                = [aws_iam_policy.manage]
        workload              = [aws_iam_policy.workload]
        workload_read         = [aws_iam_policy.workload_read]
        workload_2            = [aws_iam_policy.workload_2]
        workload_read_2       = [aws_iam_policy.workload_read_2]
        workload_3            = [aws_iam_policy.workload_3]
        security_tooling      = aws_iam_policy.security_tooling
        security_tooling_read = aws_iam_policy.security_tooling_read
        audit_evidence        = aws_iam_policy.audit_evidence
        audit_evidence_read   = aws_iam_policy.audit_evidence_read
        audit_evidence_2      = aws_iam_policy.audit_evidence_2
        audit_evidence_read_2 = aws_iam_policy.audit_evidence_read_2
        image_registry        = aws_iam_policy.image_registry
        image_registry_read   = aws_iam_policy.image_registry_read
        image_registry_roles  = values(aws_iam_policy.image_registry_roles)
        manage_2              = aws_iam_policy.manage_2
        manage_3              = aws_iam_policy.manage_3
        boundary_read         = aws_iam_policy.boundary_read
        service_read          = aws_iam_policy.service_read
        service_manage        = aws_iam_policy.service_manage
        service_boundary      = values(aws_iam_policy.service_boundary)
        boundary              = values(aws_iam_policy.boundary)
        integration_boundary  = aws_iam_policy.integration_boundary
        replica               = values(aws_iam_policy.replica)
      }] :
      length(jsondecode(file("../../../../conftest/plan/decl.json")).policy_plan.deployment_identity.customer_managed_policies) == length(toset(jsondecode(file("../../../../conftest/plan/decl.json")).policy_plan.deployment_identity.customer_managed_policies)) &&
      toset(keys(m)) == toset([for a in jsondecode(file("../../../../conftest/plan/decl.json")).policy_plan.deployment_identity.customer_managed_policies : trimprefix(a, "module.deployment_identity.module.github_oidc.aws_iam_policy.")]) &&
      alltrue([for p in flatten(values(m)) : length(p.policy) <= (endswith(p.name, "-ci-service-resource-boundary") ? 6000 : 5529)])
    ])
    error_message = "customer managed policy が決定21 の長さ（5,529 文字。払い出しの資源の role の boundary は 6,000 文字）を超えているか、長さを測る policy の集合が conftest/plan/decl.json の deployment_identity.customer_managed_policies と一致していないか、宣言に重複があります。"
  }

  assert {
    condition = [for p in [
      aws_iam_role_policy.apply_identity.policy,
      aws_iam_policy.manage.policy,
      aws_iam_policy.workload_read.policy,
      ] : [for s in jsondecode(p).Statement : s.Sid if contains(["ReadChatbotServiceLinkedRole", "CreateChatbotServiceLinkedRole", "UpdateChatbotServiceLinkedRole"], s.Sid)]
    ] == [["ReadChatbotServiceLinkedRole"], ["CreateChatbotServiceLinkedRole", "UpdateChatbotServiceLinkedRole"], ["ReadChatbotServiceLinkedRole"]]
    error_message = "aws の partition の境界の入力で、長さを測る plan・apply-identity の inline policy、manage、workload の読み取りの policy に、aws でだけ置く Chatbot の service-linked role の文が入っていません。"
  }

  # 委任管理者の指定のリージョンの Deny は、使うリージョン（provider の region と us-east-1）に限る（repository-wide/ADR-0209 決定4・8）。
  assert {
    condition     = [for d in [aws_iam_policy.governance_read_3[0].policy, aws_iam_policy.governance_2[0].policy, aws_iam_role_policy.this["plan"].policy] : one([for s in jsondecode(d).Statement : s.Condition.StringNotEquals["aws:RequestedRegion"] if s.Sid == "DenyDelegatedAdminOutsideRegions"])] == [["ap-southeast-2", "us-east-1"], ["ap-southeast-2", "us-east-1"], ["ap-southeast-2", "us-east-1"]]
    error_message = "-governance-read-3 と -governance-2 と plan の inline policy の委任管理者の指定のリージョンの Deny が、使うリージョン（provider の region と us-east-1）の外を拒んでいません。"
  }

  assert {
    condition     = alltrue([for k, e in aws_iam_role_policy_attachments_exclusive.this : length(e.policy_arns) <= 10 if k != "integration"])
    error_message = "境界の入力で、検証の role のほかの role の managed policy の付与が 10 枚を超えています（決定21）。"
  }

  # inline policy は role ごとに 9,216 文字（10,240 文字の 90%）以下（決定21）。
  assert {
    condition     = alltrue([for x in concat([for k, x in aws_iam_role_policy.this : { name = k, length = length(x.policy) }], [{ name = "apply_identity", length = length(aws_iam_role_policy.apply_identity.policy) }], [for k, x in aws_iam_role_policy.service : { name = format("service-%s", k), length = length(x.policy) }]) : x.length <= 9216])
    error_message = "境界の入力で、role の inline policy のどれかが 9,216 文字（10,240 文字の 90%）を超えています。"
  }
  # 組織の入力が決定21 の境界の最長（RCP の24件・10文字の ID、6つの OU、12桁の6つのメンバー、5つの型、最長の ID の形）で、24件の policy の ARN が
  # 統制の読み取りの文に過不足なく並ぶこと。fixture が短くなると、長さの assert は短い文書で通る。
  assert {
    condition = (
      can(regex("^o-[0-9a-z]{10}$", var.organization.id)) && can(regex("/r-[0-9a-z]{4}$", var.organization.root_arn)) &&
      length(var.organization.organizational_unit_arns) == 6 && alltrue([for a in values(var.organization.organizational_unit_arns) : can(regex("/ou-[0-9a-z]{4}-[0-9a-z]{8}$", a))]) &&
      length(var.organization.member_account_arns) == 6 && alltrue([for a in concat([var.organization.management_account_arn], values(var.organization.member_account_arns)) : can(regex("/[0-9]{12}$", a))]) &&
      toset(var.organization.policy_types) == toset(["DECLARATIVE_POLICY_EC2", "GUARDDUTY_POLICY", "INSPECTOR_POLICY", "RESOURCE_CONTROL_POLICY", "SERVICE_CONTROL_POLICY"]) &&
      length(toset(values(var.organization.policy_arns))) == 24 && alltrue([for a in values(var.organization.policy_arns) : can(regex("/resource_control_policy/p-[0-9a-z_]{10}$", a))]) &&
      toset(flatten([for st in jsondecode(aws_iam_policy.governance_read_3[0].policy).Statement : st.Resource if try(st.Sid, "") == "ReadOrganizationPoliciesByArn"])) == toset(values(var.organization.policy_arns))
    )
    error_message = "境界の run の organization が、決定21 の境界の最長の形（RCP の24件・10文字の ID、6つの OU、6つのメンバー）でないか、policy の ARN が統制の読み取りの文書に並んでいません。"
  }
}

run "policy_length_outside_admin_aws" {
  command   = apply
  state_key = "policy_length_outside_admin_aws"

  assert {
    condition     = contains([for st in jsondecode(aws_iam_policy.audit_evidence[0].policy).Statement : st.Sid], "PutWorkloadObjectLock") && contains([for st in jsondecode(aws_iam_policy.workload_read_2.policy).Statement : st.Sid], "DescribeOrganization") && length(aws_iam_policy.audit_evidence_read) == 1 && keys(aws_iam_policy.boundary) == ["audit-evidence-config", "audit-evidence-guardduty", "ops-notification"]
    error_message = "境界の入力の env で、audit-evidence の policy に Object Lock の文が、workload-read-2 に DescribeOrganization の文が、audit-evidence の読み取りの policy と boundary がありません。"
  }

  variables {
    log_archive_account_id       = format("%012d", 21)
    env                          = "log-archive"
    audit_evidence_sources       = { config_account_ids = [for i in range(16) : format("%012d", 111111111100 + i)], guardduty_finding_account_ids = [for i in range(16) : format("%012d", 222222222200 + i)] }
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
    name_prefix                  = "abcdefghijklmnopqrstuvwxyz0123456-log-archive"
    state_bucket_arn             = format("arn:aws:s3:::%063d", 1)
    state_key_arn                = "arn:aws:kms:ap-southeast-2:123456789012:key/1234abcd-12ab-34cd-56ef-1234567890ab"
    output_key_arn               = "arn:aws:kms:ap-southeast-2:123456789012:key/5678abcd-12ab-34cd-56ef-1234567890ab"
    plan_output_bucket_arn       = format("arn:aws:s3:::%063d", 2)
    apply_output_bucket_arn      = format("arn:aws:s3:::%063d", 3)
    break_glass_arns             = [for i in range(4) : format("arn:aws:iam::123456789012:group/break-glass/%0128d", i)]
  }

  override_data {
    target = data.aws_partition.current
    values = { partition = "aws" }
  }
  override_data {
    target = data.aws_region.current
    values = { region = "ap-southeast-2" }
  }
  override_resource {
    target = aws_iam_openid_connect_provider.github
    values = { arn = "arn:aws:iam::123456789012:oidc-provider/token.actions.githubusercontent.com" }
  }

  assert {
    condition = (
      data.aws_partition.current.partition == "aws"
    )
    error_message = "境界の入力の partition が aws ではありません。"
  }

  assert {
    condition = (
      contains(var.aws_partitions["aws"], data.aws_region.current.region) &&
      length(data.aws_region.current.region) == max([for r in var.aws_partitions["aws"] : length(r)]...)
    )
    error_message = "境界の入力の region が、aws の partition の中で最も長いものになっていません。"
  }

  assert {
    condition = alltrue([
      for a in [var.state_bucket_arn, var.plan_output_bucket_arn, var.apply_output_bucket_arn, aws_iam_openid_connect_provider.github.arn] :
      startswith(a, "arn:${data.aws_partition.current.partition}:")
    ])
    error_message = "境界の入力の Bucket か OIDC provider の ARN が、境界の partition のものになっていません。"
  }

  assert {
    condition = alltrue([
      for a in [var.state_bucket_arn, var.plan_output_bucket_arn, var.apply_output_bucket_arn] :
      length(trimprefix(a, "arn:${data.aws_partition.current.partition}:s3:::")) == 63
    ])
    error_message = "境界の入力の長さが、Bucket 名の 63 文字になっていません。"
  }

  assert {
    condition = (
      length(var.break_glass_arns) == 4 &&
      alltrue([for a in var.break_glass_arns : strcontains(a, ":group/") && length(element(split("/", a), 2)) == 128])
    )
    error_message = "境界の入力の break-glass が、名前が上限の group 4つになっていません。"
  }

  assert {
    condition     = length(aws_iam_role.this["unlock_identity"].name) == 64
    error_message = "境界の入力で、最も長い role 名が IAM の上限の 64 文字になっていません。"
  }

  assert {
    condition     = alltrue(concat([for a in flatten([for s in concat(jsondecode(aws_iam_policy.manage.policy).Statement, jsondecode(aws_iam_role_policy.apply_identity.policy).Statement) : s.Condition.ArnEquals["iam:PolicyARN"] if contains(["AttachApplyWorkloadPolicy", "AttachPlanReadPolicy", "AttachApplyIdentityPolicies"], try(s.Sid, ""))]) : length(element(split("/", a), 1)) <= 128], [for p in values(aws_iam_policy.boundary) : length(p.name) <= 128]))
    error_message = "境界の入力で、CI の customer managed policy の名前が IAM の上限の 128 文字を超えています。"
  }

  assert {
    condition     = length(aws_iam_role_policy.this) == 7
    error_message = "apply-identity 以外の role の inline policy の数が7つではありません。測る policy を見直してください。"
  }

  assert {
    condition     = alltrue([for p in values(aws_iam_role_policy.this) : length(p.policy) <= 10240])
    error_message = "inline policy が 10,240 文字を超えている role があります: ${join(", ", [for k, p in aws_iam_role_policy.this : k if length(p.policy) > 10240])}"
  }

  assert {
    condition     = length(aws_iam_role_policy.apply_identity.policy) <= 10240
    error_message = "apply-identity の role の inline policy が 10,240 文字を超えています。"
  }

  assert {
    condition     = length(aws_iam_policy.boundary) == 3 && length(aws_iam_policy.workload.policy) <= 6144 && length(aws_iam_policy.workload_read.policy) <= 6144 && length(aws_iam_policy.workload_2.policy) <= 6144 && length(aws_iam_policy.workload_read_2.policy) <= 6144 && length(aws_iam_policy.workload_3.policy) <= 6144
    error_message = "apply の role の workload の policy が 6,144 文字を超えているか、boundary の数が3つではありません。測る policy を見直してください。"
  }

  assert {
    condition     = alltrue([for p in concat([aws_iam_policy.workload, aws_iam_policy.workload_2, aws_iam_policy.workload_read, aws_iam_policy.workload_read_2], aws_iam_policy.governance_3, aws_iam_policy.governance_5, aws_iam_policy.members) : length(p.policy) <= 5529])
    error_message = "apply の role の workload・workload-2・workload-read・workload-read-2 か、apply-identity の role の governance-3・governance-5・members の policy が 5,529 文字（6,144 文字の 90%）を超えています（決定21。同じ role の同じ役割の policy へ完結した文を移してください）: ${join(", ", [for p in concat([aws_iam_policy.workload, aws_iam_policy.workload_2, aws_iam_policy.workload_read, aws_iam_policy.workload_read_2], aws_iam_policy.governance_3, aws_iam_policy.governance_5, aws_iam_policy.members) : "${p.name}=${length(p.policy)}" if length(p.policy) > 5529])}"
  }

  assert {
    condition     = keys(aws_iam_policy.boundary) == ["audit-evidence-config", "audit-evidence-guardduty", "ops-notification"] && alltrue([for p in values(aws_iam_policy.boundary) : length(p.policy) <= 5529])
    error_message = "boundary が無いか、上限の 90%（5,529 文字。deployment-identity/ADR-0201 決定21）を超えています: env=${var.env} partition=${data.aws_partition.current.partition} ${join(", ", [for k, p in aws_iam_policy.boundary : "${k}=${length(p.policy)}"])}"
  }

  assert {
    condition     = one([for st in jsondecode(aws_iam_policy.boundary["ops-notification"].policy).Statement : st.Resource if(st.Effect == "Allow" && try(st.Action, "") == "sns:Publish")]) == ["arn:aws:sns:ap-southeast-2:123456789012:abcdefghijklmnopqrstuvwxyz0123456-log-archive-ops-notification", "arn:aws:sns:us-east-1:123456789012:abcdefghijklmnopqrstuvwxyz0123456-log-archive-ops-notification-us-east-1"]
    error_message = "aws の partition の境界の入力で、us-east-1 の ARN が足されていません。"
  }

  assert {
    condition = (
      length(one([for st in jsondecode(aws_iam_policy.workload_read.policy).Statement : st.Resource if st.Sid == "ReadWorkloadTopics"])) == 2 &&
      length(one([for st in jsondecode(aws_iam_policy.workload.policy).Statement : st.Resource if st.Sid == "ManageWorkloadSchedules"])) == 4 &&
      one([for st in jsondecode(aws_iam_policy.boundary["ops-notification"].policy).Statement : [st.Resource, st.Condition.StringEquals["kms:ViaService"]] if(st.Effect == "Allow" && can(st.Condition.StringEquals["kms:ViaService"]) && try(st.Action, null) == ["kms:Decrypt", "kms:GenerateDataKey"] && alltrue([for v in st.Condition.StringEquals["kms:ViaService"] : startswith(v, "sns.")]))]) == [
        [for r in [data.aws_region.current.region, "us-east-1"] : "arn:${data.aws_partition.current.partition}:kms:${r}:${data.aws_caller_identity.current.account_id}:key/*"],
        ["sns.${data.aws_region.current.region}.amazonaws.com", "sns.us-east-1.amazonaws.com"],
      ]
    )
    error_message = "aws の partition の境界の入力で、workload の2つの policy と boundary が2つの region の形になっていません。"
  }

  # 公開入力の上限（各16件）の Config と GuardDuty を同時に渡しても、両 boundary は 5,529 文字以内に収まり、
  # 保管庫の複製は各 ID の完全な接頭辞だけを許す（deployment-identity/ADR-0201 決定15・21）。
  assert {
    condition     = alltrue([for k in ["audit-evidence-config", "audit-evidence-guardduty"] : length(aws_iam_policy.boundary[k].policy) <= 5529]) && [for p in [aws_iam_policy.audit_evidence_2[0], aws_iam_policy.audit_evidence_read_2[0]] : length(one(jsondecode(p.policy).Statement).Resource)] == [32, 32]
    error_message = "Config と GuardDuty が各16件のとき、audit-evidence の boundary が上限の 90%（5,529 文字）を超えているか、長さを測る alarm の専用の頁が 32 の ARN を持っていません。"
  }

  # audit-evidence の2つの boundary は共有の Deny を持たず、Allow のどの文も、apply の role の共有の Deny（Sid の無い Deny）の
  # どの文とも、Action と Resource の両方では交わらない（決定15）。Action は glob を大文字・小文字を区別せずに当て、NotAction は
  # 列挙の外の Action を重なりとみなす。Resource は一方が wildcard を持たなければ他方の glob を当て、両方が持てば最初の
  # wildcard の前までの前方一致を重なりとみなす（重なりを見落とさない側に倒す）。Condition は見ない。
  assert {
    condition = (
      [for k in ["audit-evidence-config", "audit-evidence-guardduty"] : [for st in jsondecode(aws_iam_policy.boundary[k].policy).Statement : st.Effect]] == [for k in range(2) : ["Allow", "Allow", "Allow", "Allow"]] &&
      length([for s in jsondecode(aws_iam_role_policy.this["apply"].policy).Statement : s if s.Effect == "Deny" && !contains(keys(s), "Sid")]) == 6 &&
      # 照合が空振りしないよう、Allow は具体名の Action と ARN の Resource を持ち、Deny は Action か NotAction のどちらか一方の key と
      # Resource を持ち、その要素はどれも空白の無い印字可能な ASCII の文字列である。
      alltrue(flatten([for k in ["audit-evidence-config", "audit-evidence-guardduty"] : [for a in jsondecode(aws_iam_policy.boundary[k].policy).Statement : length(flatten([try(a.Action, [])])) > 0 && length(flatten([try(a.Resource, [])])) > 0 && alltrue([for x in flatten([try(a.Action, [])]) : can(regex("^[a-z0-9-]+:[A-Za-z0-9]+$", x))]) && alltrue([for r in flatten([try(a.Resource, [])]) : can(regex("^arn:[a-z-]+:[a-z0-9-]+:", r))])]])) &&
      alltrue([for d in [for s in jsondecode(aws_iam_role_policy.this["apply"].policy).Statement : s if s.Effect == "Deny" && !contains(keys(s), "Sid")] : contains(keys(d), "Resource") && contains(keys(d), "Action") != contains(keys(d), "NotAction") && length(flatten([try(d.Resource, [])])) > 0 && length(flatten([try(d.Action, d.NotAction, [])])) > 0 && alltrue([for x in flatten([try(d.Resource, []), try(d.Action, []), try(d.NotAction, [])]) : can(regex("^[!-~]+$", x))])]) &&
      alltrue(flatten([
        for k in ["audit-evidence-config", "audit-evidence-guardduty"] : [
          for a in jsondecode(aws_iam_policy.boundary[k].policy).Statement : [
            for d in [for s in jsondecode(aws_iam_role_policy.this["apply"].policy).Statement : s if s.Effect == "Deny" && !contains(keys(s), "Sid")] : !(
              anytrue([for x in flatten([a.Action]) : length(flatten([try(d.NotAction, [])])) > 0 ? !contains([for n in flatten([try(d.NotAction, [])]) : lower(n)], lower(x)) : anytrue([for q in flatten([try(d.Action, [])]) : can(regex(join("", ["^(?i)", replace(replace(replace(q, "/([.+^$()\\[\\]{}|\\\\])/", "\\$1"), "*", ".*"), "?", "."), "$"]), x))])]) &&
              anytrue(flatten([for r in flatten([a.Resource]) : [for q in flatten([d.Resource]) : can(regex(join("", ["^", replace(replace(replace(q, "/([.+^$()\\[\\]{}|\\\\])/", "\\$1"), "*", ".*"), "?", "."), "$"]), r)) || can(regex(join("", ["^", replace(replace(replace(r, "/([.+^$()\\[\\]{}|\\\\])/", "\\$1"), "*", ".*"), "?", "."), "$"]), q)) || (can(regex("[*?]", r)) && can(regex("[*?]", q)) && (startswith(split("*", replace(r, "?", "*"))[0], split("*", replace(q, "?", "*"))[0]) || startswith(split("*", replace(q, "?", "*"))[0], split("*", replace(r, "?", "*"))[0])))]]))
            )
          ]
        ]
      ]))
    )
    error_message = "audit-evidence の boundary が Allow の4文だけでないか、apply の role の共有の Deny が6文でないか、照合する文の Action・Resource が空か wildcard を含むか、boundary の Allow のどれかが共有の Deny のどれかと Action と Resource の両方で重なりえます（決定15。重なるなら共有の Deny を boundary に戻すかを決め直す）。"
  }

  assert {
    condition = (
      one([for st in jsondecode(aws_iam_policy.boundary["audit-evidence-config"].policy).Statement : st.Resource if try(st.Sid, "") == "ReplicateToVault"]) == [for i in range(16) : join("", ["arn:aws:s3:::abcdefghijklmnopqrstuvwxyz0123456-log-archive-audit-123456789012-ap-southeast-2-an/AWSLogs/", format("%012d", 111111111100 + i), "/Config/*"])] &&
      one([for st in jsondecode(aws_iam_policy.boundary["audit-evidence-guardduty"].policy).Statement : st.Resource if try(st.Sid, "") == "ReplicateToVault"]) == [for i in range(16) : join("", ["arn:aws:s3:::abcdefghijklmnopqrstuvwxyz0123456-log-archive-audit-123456789012-ap-southeast-2-an/AWSLogs/", format("%012d", 222222222200 + i), "/GuardDuty/*"])]
    )
    error_message = "Config と GuardDuty が各16件のとき、boundary の ReplicateToVault の Resource が、16件の ID の保管庫の完全な ARN になっていません。"
  }

  assert {
    condition = alltrue([
      for m in [{
        governance            = aws_iam_policy.governance
        governance_2          = aws_iam_policy.governance_2
        governance_5          = aws_iam_policy.governance_5
        governance_6          = aws_iam_policy.governance_6
        governance_read       = aws_iam_policy.governance_read
        governance_3          = aws_iam_policy.governance_3
        governance_4          = aws_iam_policy.governance_4
        governance_read_2     = aws_iam_policy.governance_read_2
        governance_read_3     = aws_iam_policy.governance_read_3
        members               = aws_iam_policy.members
        manage                = [aws_iam_policy.manage]
        workload              = [aws_iam_policy.workload]
        workload_read         = [aws_iam_policy.workload_read]
        workload_2            = [aws_iam_policy.workload_2]
        workload_read_2       = [aws_iam_policy.workload_read_2]
        workload_3            = [aws_iam_policy.workload_3]
        security_tooling      = aws_iam_policy.security_tooling
        security_tooling_read = aws_iam_policy.security_tooling_read
        audit_evidence        = aws_iam_policy.audit_evidence
        audit_evidence_read   = aws_iam_policy.audit_evidence_read
        audit_evidence_2      = aws_iam_policy.audit_evidence_2
        audit_evidence_read_2 = aws_iam_policy.audit_evidence_read_2
        image_registry        = aws_iam_policy.image_registry
        image_registry_read   = aws_iam_policy.image_registry_read
        image_registry_roles  = values(aws_iam_policy.image_registry_roles)
        manage_2              = aws_iam_policy.manage_2
        manage_3              = aws_iam_policy.manage_3
        boundary_read         = aws_iam_policy.boundary_read
        service_read          = aws_iam_policy.service_read
        service_manage        = aws_iam_policy.service_manage
        service_boundary      = values(aws_iam_policy.service_boundary)
        boundary              = values(aws_iam_policy.boundary)
        integration_boundary  = aws_iam_policy.integration_boundary
        replica               = values(aws_iam_policy.replica)
      }] :
      length(jsondecode(file("../../../../conftest/plan/decl.json")).policy_plan.deployment_identity.customer_managed_policies) == length(toset(jsondecode(file("../../../../conftest/plan/decl.json")).policy_plan.deployment_identity.customer_managed_policies)) &&
      toset(keys(m)) == toset([for a in jsondecode(file("../../../../conftest/plan/decl.json")).policy_plan.deployment_identity.customer_managed_policies : trimprefix(a, "module.deployment_identity.module.github_oidc.aws_iam_policy.")]) &&
      alltrue([for p in flatten(values(m)) : length(p.policy) <= (endswith(p.name, "-ci-service-resource-boundary") ? 6000 : 5529)])
    ])
    error_message = "customer managed policy が決定21 の長さ（5,529 文字。払い出しの資源の role の boundary は 6,000 文字）を超えているか、長さを測る policy の集合が conftest/plan/decl.json の deployment_identity.customer_managed_policies と一致していないか、宣言に重複があります。"
  }

  assert {
    condition = [for p in [
      aws_iam_role_policy.apply_identity.policy,
      aws_iam_policy.manage.policy,
      aws_iam_policy.workload_read.policy,
      ] : [for s in jsondecode(p).Statement : s.Sid if contains(["ReadChatbotServiceLinkedRole", "CreateChatbotServiceLinkedRole", "UpdateChatbotServiceLinkedRole"], s.Sid)]
    ] == [["ReadChatbotServiceLinkedRole"], ["CreateChatbotServiceLinkedRole", "UpdateChatbotServiceLinkedRole"], ["ReadChatbotServiceLinkedRole"]]
    error_message = "aws の partition の境界の入力で、長さを測る plan・apply-identity の inline policy、manage、workload の読み取りの policy に、aws でだけ置く Chatbot の service-linked role の文が入っていません。"
  }

  # inline policy は role ごとに 9,216 文字（10,240 文字の 90%）以下（決定21）。
  assert {
    condition     = alltrue([for x in concat([for k, x in aws_iam_role_policy.this : { name = k, length = length(x.policy) }], [{ name = "apply_identity", length = length(aws_iam_role_policy.apply_identity.policy) }], [for k, x in aws_iam_role_policy.service : { name = format("service-%s", k), length = length(x.policy) }]) : x.length <= 9216])
    error_message = "境界の入力で、role の inline policy のどれかが 9,216 文字（10,240 文字の 90%）を超えています。"
  }
}

run "policy_length_security" {
  command   = apply
  state_key = "policy_length_security"

  # access-analyzer の Action（wildcard を含む）を許す Allow の文の全体を、どの policy に在るかを数えて比べる。
  assert {
    condition = length(sort(flatten([for d in concat(
      [for p in [aws_iam_policy.manage, aws_iam_policy.workload, aws_iam_policy.workload_2, aws_iam_policy.workload_3, aws_iam_policy.workload_read, aws_iam_policy.workload_read_2] : p.policy],
      aws_iam_policy.governance[*].policy, aws_iam_policy.governance_2[*].policy, aws_iam_policy.governance_3[*].policy, aws_iam_policy.governance_4[*].policy,
      aws_iam_policy.governance_read[*].policy, aws_iam_policy.governance_read_2[*].policy, aws_iam_policy.governance_read_3[*].policy, aws_iam_policy.members[*].policy,
      aws_iam_policy.audit_evidence[*].policy, aws_iam_policy.audit_evidence_read[*].policy, aws_iam_policy.audit_evidence_2[*].policy, aws_iam_policy.audit_evidence_read_2[*].policy, aws_iam_policy.image_registry[*].policy, aws_iam_policy.image_registry_read[*].policy, [for p in values(aws_iam_policy.image_registry_roles) : p.policy], aws_iam_policy.manage_2[*].policy, aws_iam_policy.boundary_read[*].policy, aws_iam_policy.integration_boundary[*].policy,
      aws_iam_policy.security_tooling[*].policy, aws_iam_policy.security_tooling_read[*].policy,
      [for p in values(aws_iam_policy.replica) : p.policy], [for p in values(aws_iam_policy.boundary) : p.policy],
      [for r in values(aws_iam_role_policy.this) : r.policy], [aws_iam_role_policy.apply_identity.policy],
    ) : [for st in jsondecode(d).Statement : jsonencode(st) if st.Effect == "Allow" && anytrue([for a in flatten([try(st.Action, []), try(st.NotAction, [])]) : can(regex("^(\\*|access-analyzer.*)$", lower(a)))])]]))) == 0
    error_message = "access-analyzer の Action を許す Allow の文が、期待の組（account-baseline の analyzer と、security の組織の analyzer の分）と違います。"
  }

  # 使うリージョンを持たない partition では、書き出し先の Allow と Deny を置かない。
  assert {
    condition = length(flatten([
      for d in [aws_iam_policy.security_tooling[0].policy, aws_iam_policy.security_tooling_read[0].policy, aws_iam_role_policy.this["plan"].policy, aws_iam_role_policy.this["apply"].policy] :
      [for st in jsondecode(d).Statement : st if length([for a in flatten([try(st.Action, []), try(st.NotAction, [])]) : a if startswith(a, "guardduty:")]) > 0]
    ])) == 0
    error_message = "使うリージョンを持たない partition の security の role に、GuardDuty の書き出し先の Allow か Deny があります。"
  }

  assert {
    condition     = length(aws_iam_policy.security_tooling) == 1 && length(aws_iam_policy.security_tooling_read) == 1 && keys(aws_iam_policy.boundary) == ["ops-notification", "security-tooling"] && contains([for st in jsondecode(aws_iam_policy.workload_read_2.policy).Statement : st.Sid], "DescribeOrganization")
    error_message = "境界の入力の env で、security-tooling の2つの policy と boundary か、workload-read-2 の DescribeOrganization の文がありません。"
  }

  # 文字数を測る文書が、aggregator の文を含むこと。ARN は、境界の入力の partition・region・name_prefix に従う。
  assert {
    condition = [
      [for st in jsondecode(aws_iam_policy.security_tooling[0].policy).Statement : [st.Sid, st.Effect, st.Action, st.Resource, try(st.Condition, null)] if contains(["PutConfigAggregator", "ListConfigDelegatedAdministrators", "PassConfigAggregatorRole"], st.Sid)],
      [for st in jsondecode(aws_iam_policy.security_tooling_read[0].policy).Statement : [st.Sid, st.Effect, st.Action, st.Resource, try(st.Condition, null)] if contains(["ConfigDescribeConfigurationAggregators", "ReadConfigAggregatorTags"], st.Sid)],
      [for st in jsondecode(aws_iam_policy.boundary["security-tooling"].policy).Statement : st.Action if st.Effect == "Allow" && st.Resource == "*"],
      ] == [
      [
        ["PutConfigAggregator", "Allow", "config:PutConfigurationAggregator", "arn:aws-us-gov:config:us-isof-south-1:123456789012:config-aggregator/*", { Null = { "aws:TagKeys" = "true" } }],
        ["ListConfigDelegatedAdministrators", "Allow", "organizations:ListDelegatedAdministrators", "*", null],
        ["PassConfigAggregatorRole", "Allow", "iam:PassRole", "arn:aws-us-gov:iam::123456789012:role/abcdefghijklmnopqrstuvwxyz0123456789-security-sec-config-org", { StringEquals = { "iam:PassedToService" = ["config.amazonaws.com"] } }],
      ],
      [
        ["ConfigDescribeConfigurationAggregators", "Allow", "config:DescribeConfigurationAggregators", "*", { StringEquals = { "aws:RequestedRegion" = "us-isof-south-1" } }],
        ["ReadConfigAggregatorTags", "Allow", "config:ListTagsForResource", "arn:aws-us-gov:config:us-isof-south-1:123456789012:config-aggregator/*", null],
      ],
      ["organizations:DescribeOrganization", "organizations:ListAWSServiceAccessForOrganization", "organizations:ListAccounts", "organizations:ListDelegatedAdministrators"],
    ]
    error_message = "境界の入力で、文字数を測る security-tooling の2つの policy と boundary が aggregator の文を含まないか、文の Effect・Action・Resource・条件が、入力の partition・region・name_prefix に従う形ではありません。"
  }

  variables {
    # 組織の構成物の ARN。決定21 の入力 organization の境界の最長（policy 24・OU 6・メンバー 6、policy は ID が10文字で型の名前が最も長いもの）で長さを測る。
    organization = {
      id                       = "o-0000000001"
      root_arn                 = "arn:aws-us-gov:organizations::123456789012:root/o-0000000001/r-0001"
      management_account_arn   = "arn:aws-us-gov:organizations::123456789012:account/o-0000000001/123456789012"
      member_account_arns      = { for i, e in ["dev", "stg", "prd", "sandbox", "security", "log-archive"] : e => format("arn:aws-us-gov:organizations::123456789012:account/o-0000000001/%012d", i + 31) }
      organizational_unit_arns = { for i, n in ["Security", "Workloads", "Sandbox", "PolicyStaging", "Prod", "NonProd"] : n => format("arn:aws-us-gov:organizations::123456789012:ou/o-0000000001/ou-0001-%08d", i + 1) }
      policy_arns              = { for i in range(24) : format("p%02d", i) => format("arn:aws-us-gov:organizations::123456789012:policy/o-0000000001/resource_control_policy/p-%010d", i + 1) }
      policy_types             = ["DECLARATIVE_POLICY_EC2", "GUARDDUTY_POLICY", "INSPECTOR_POLICY", "RESOURCE_CONTROL_POLICY", "SERVICE_CONTROL_POLICY"]
    }
    log_archive_account_id       = format("%012d", 21)
    env                          = "security"
    organization_id              = "o-abcdefghij"
    management_account_id        = "444444444444"
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
    name_prefix                  = "abcdefghijklmnopqrstuvwxyz0123456789-security"
    state_bucket_arn             = format("arn:aws-us-gov:s3:::%063d", 1)
    state_key_arn                = "arn:aws-us-gov:kms:us-isof-south-1:123456789012:key/1234abcd-12ab-34cd-56ef-1234567890ab"
    output_key_arn               = "arn:aws-us-gov:kms:us-isof-south-1:123456789012:key/5678abcd-12ab-34cd-56ef-1234567890ab"
    plan_output_bucket_arn       = format("arn:aws-us-gov:s3:::%063d", 2)
    apply_output_bucket_arn      = format("arn:aws-us-gov:s3:::%063d", 3)
    break_glass_arns             = [for i in range(4) : format("arn:aws-us-gov:iam::123456789012:group/break-glass/%0128d", i)]
  }

  override_data {
    target = data.aws_partition.current
    values = { partition = "aws-us-gov" }
  }
  override_data {
    target = data.aws_region.current
    values = { region = "us-isof-south-1" }
  }
  override_resource {
    target = aws_iam_openid_connect_provider.github
    values = { arn = "arn:aws-us-gov:iam::123456789012:oidc-provider/token.actions.githubusercontent.com" }
  }

  assert {
    condition = (
      contains(keys(var.aws_partitions), data.aws_partition.current.partition) &&
      length(data.aws_partition.current.partition) == max([for p in keys(var.aws_partitions) : length(p)]...)
    )
    error_message = "境界の入力の partition が、aws_partitions の中で最も長いものになっていません。"
  }

  assert {
    condition = (
      contains(flatten(values(var.aws_partitions)), data.aws_region.current.region) &&
      length(data.aws_region.current.region) == max([for r in flatten(values(var.aws_partitions)) : length(r)]...)
    )
    error_message = "境界の入力の region が、aws_partitions の中で最も長いものになっていません。"
  }

  assert {
    condition = alltrue([
      for a in [var.state_bucket_arn, var.plan_output_bucket_arn, var.apply_output_bucket_arn, aws_iam_openid_connect_provider.github.arn] :
      startswith(a, "arn:${data.aws_partition.current.partition}:")
    ])
    error_message = "境界の入力の Bucket か OIDC provider の ARN が、境界の partition のものになっていません。"
  }

  assert {
    condition = alltrue([
      for a in [var.state_bucket_arn, var.plan_output_bucket_arn, var.apply_output_bucket_arn] :
      length(trimprefix(a, "arn:${data.aws_partition.current.partition}:s3:::")) == 63
    ])
    error_message = "境界の入力の長さが、Bucket 名の 63 文字になっていません。"
  }

  assert {
    condition = (
      length(var.break_glass_arns) == 4 &&
      alltrue([for a in var.break_glass_arns : strcontains(a, ":group/") && length(element(split("/", a), 2)) == 128])
    )
    error_message = "境界の入力の break-glass が、名前が上限の group 4つになっていません。"
  }

  assert {
    condition     = length(aws_iam_role.this["unlock_identity"].name) == 64
    error_message = "境界の入力で、最も長い role 名が IAM の上限の 64 文字になっていません。"
  }

  assert {
    condition     = alltrue(concat([for a in flatten([for s in concat(jsondecode(aws_iam_policy.manage.policy).Statement, jsondecode(aws_iam_role_policy.apply_identity.policy).Statement) : s.Condition.ArnEquals["iam:PolicyARN"] if contains(["AttachApplyWorkloadPolicy", "AttachPlanReadPolicy", "AttachApplyIdentityPolicies"], try(s.Sid, ""))]) : length(element(split("/", a), 1)) <= 128], [for p in values(aws_iam_policy.boundary) : length(p.name) <= 128]))
    error_message = "境界の入力で、CI の customer managed policy の名前が IAM の上限の 128 文字を超えています。"
  }

  assert {
    condition     = length(aws_iam_role_policy.this) == 7
    error_message = "apply-identity 以外の role の inline policy の数が7つではありません。測る policy を見直してください。"
  }

  assert {
    condition     = alltrue([for p in values(aws_iam_role_policy.this) : length(p.policy) <= 10240])
    error_message = "inline policy が 10,240 文字を超えている role があります: ${join(", ", [for k, p in aws_iam_role_policy.this : k if length(p.policy) > 10240])}"
  }

  assert {
    condition     = length(aws_iam_role_policy.apply_identity.policy) <= 10240
    error_message = "apply-identity の role の inline policy が 10,240 文字を超えています。"
  }

  assert {
    condition     = length(aws_iam_policy.boundary) == 2 && length(aws_iam_policy.workload.policy) <= 6144 && length(aws_iam_policy.workload_read.policy) <= 6144 && length(aws_iam_policy.workload_2.policy) <= 6144 && length(aws_iam_policy.workload_read_2.policy) <= 6144 && length(aws_iam_policy.workload_3.policy) <= 6144
    error_message = "apply の role の workload の policy が 6,144 文字を超えているか、boundary の数が2つではありません。測る policy を見直してください。"
  }

  assert {
    condition     = alltrue([for p in concat([aws_iam_policy.workload, aws_iam_policy.workload_2, aws_iam_policy.workload_read, aws_iam_policy.workload_read_2], aws_iam_policy.governance_3, aws_iam_policy.governance_5, aws_iam_policy.members) : length(p.policy) <= 5529])
    error_message = "apply の role の workload・workload-2・workload-read・workload-read-2 か、apply-identity の role の governance-3・governance-5・members の policy が 5,529 文字（6,144 文字の 90%）を超えています（決定21。同じ role の同じ役割の policy へ完結した文を移してください）: ${join(", ", [for p in concat([aws_iam_policy.workload, aws_iam_policy.workload_2, aws_iam_policy.workload_read, aws_iam_policy.workload_read_2], aws_iam_policy.governance_3, aws_iam_policy.governance_5, aws_iam_policy.members) : "${p.name}=${length(p.policy)}" if length(p.policy) > 5529])}"
  }

  assert {
    condition     = keys(aws_iam_policy.boundary) == ["ops-notification", "security-tooling"] && alltrue([for p in values(aws_iam_policy.boundary) : length(p.policy) <= 5529])
    error_message = "boundary が無いか、上限の 90%（5,529 文字。deployment-identity/ADR-0201 決定21）を超えています: env=${var.env} partition=${data.aws_partition.current.partition} ${join(", ", [for k, p in aws_iam_policy.boundary : "${k}=${length(p.policy)}"])}"
  }

  assert {
    condition = alltrue([
      for m in [{
        governance            = aws_iam_policy.governance
        governance_2          = aws_iam_policy.governance_2
        governance_5          = aws_iam_policy.governance_5
        governance_6          = aws_iam_policy.governance_6
        governance_read       = aws_iam_policy.governance_read
        governance_3          = aws_iam_policy.governance_3
        governance_4          = aws_iam_policy.governance_4
        governance_read_2     = aws_iam_policy.governance_read_2
        governance_read_3     = aws_iam_policy.governance_read_3
        members               = aws_iam_policy.members
        manage                = [aws_iam_policy.manage]
        workload              = [aws_iam_policy.workload]
        workload_read         = [aws_iam_policy.workload_read]
        workload_2            = [aws_iam_policy.workload_2]
        workload_read_2       = [aws_iam_policy.workload_read_2]
        workload_3            = [aws_iam_policy.workload_3]
        security_tooling      = aws_iam_policy.security_tooling
        security_tooling_read = aws_iam_policy.security_tooling_read
        audit_evidence        = aws_iam_policy.audit_evidence
        audit_evidence_read   = aws_iam_policy.audit_evidence_read
        audit_evidence_2      = aws_iam_policy.audit_evidence_2
        audit_evidence_read_2 = aws_iam_policy.audit_evidence_read_2
        image_registry        = aws_iam_policy.image_registry
        image_registry_read   = aws_iam_policy.image_registry_read
        image_registry_roles  = values(aws_iam_policy.image_registry_roles)
        manage_2              = aws_iam_policy.manage_2
        manage_3              = aws_iam_policy.manage_3
        boundary_read         = aws_iam_policy.boundary_read
        service_read          = aws_iam_policy.service_read
        service_manage        = aws_iam_policy.service_manage
        service_boundary      = values(aws_iam_policy.service_boundary)
        boundary              = values(aws_iam_policy.boundary)
        integration_boundary  = aws_iam_policy.integration_boundary
        replica               = values(aws_iam_policy.replica)
      }] :
      length(jsondecode(file("../../../../conftest/plan/decl.json")).policy_plan.deployment_identity.customer_managed_policies) == length(toset(jsondecode(file("../../../../conftest/plan/decl.json")).policy_plan.deployment_identity.customer_managed_policies)) &&
      toset(keys(m)) == toset([for a in jsondecode(file("../../../../conftest/plan/decl.json")).policy_plan.deployment_identity.customer_managed_policies : trimprefix(a, "module.deployment_identity.module.github_oidc.aws_iam_policy.")]) &&
      alltrue([for p in flatten(values(m)) : length(p.policy) <= (endswith(p.name, "-ci-service-resource-boundary") ? 6000 : 5529)])
    ])
    error_message = "customer managed policy が決定21 の長さ（5,529 文字。払い出しの資源の role の boundary は 6,000 文字）を超えているか、長さを測る policy の集合が conftest/plan/decl.json の deployment_identity.customer_managed_policies と一致していないか、宣言に重複があります。"
  }

  # 使うリージョンを持たない partition では、Macie の Allow と Deny を置かない。
  assert {
    condition     = alltrue([for d in [aws_iam_policy.security_tooling[0].policy, aws_iam_policy.security_tooling_read[0].policy, aws_iam_role_policy.this["plan"].policy, aws_iam_role_policy.this["apply"].policy] : !strcontains(d, "macie2:") && !strcontains(d, "DenyMacieOutsideUsedRegions")])
    error_message = "aws-us-gov の境界の入力で、使うリージョンを持たない partition の security の role に、Macie の Allow か Deny があります。"
  }
  assert {
    condition     = alltrue([for d in [aws_iam_policy.security_tooling[0].policy, aws_iam_policy.security_tooling_read[0].policy] : !strcontains(d, "access-analyzer:") && !strcontains(d, "organization-external")])
    error_message = "aws-us-gov の境界の入力で、使うリージョンを持たない partition の security-tooling の policy に、組織の analyzer の文があります。"
  }

  # inline policy は role ごとに 9,216 文字（10,240 文字の 90%）以下（決定21）。
  assert {
    condition     = alltrue([for x in concat([for k, x in aws_iam_role_policy.this : { name = k, length = length(x.policy) }], [{ name = "apply_identity", length = length(aws_iam_role_policy.apply_identity.policy) }], [for k, x in aws_iam_role_policy.service : { name = format("service-%s", k), length = length(x.policy) }]) : x.length <= 9216])
    error_message = "境界の入力で、role の inline policy のどれかが 9,216 文字（10,240 文字の 90%）を超えています。"
  }
}

run "policy_length_security_aws" {
  command   = apply
  state_key = "policy_length_security_aws"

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
      { Sid = "CreateAnalyzers", Effect = "Allow", Action = "access-analyzer:CreateAnalyzer", Resource = "arn:aws:access-analyzer:*:123456789012:analyzer/abcdefghijklmnopqrstuvwxyz0123456789-security-external" },
      { Sid = "CreateOrganizationAnalyzers", Effect = "Allow", Action = "access-analyzer:CreateAnalyzer", Resource = ["arn:aws:access-analyzer:ap-southeast-2:123456789012:analyzer/abcdefghijklmnopqrstuvwxyz0123456789-organization-external", "arn:aws:access-analyzer:us-east-1:123456789012:analyzer/abcdefghijklmnopqrstuvwxyz0123456789-organization-external"] },
      { Sid = "ReadAnalyzers", Effect = "Allow", Action = "access-analyzer:GetAnalyzer", Resource = "arn:aws:access-analyzer:*:123456789012:analyzer/abcdefghijklmnopqrstuvwxyz0123456789-security-external" },
      { Sid = "ReadOrganizationAnalyzers", Effect = "Allow", Action = "access-analyzer:GetAnalyzer", Resource = ["arn:aws:access-analyzer:ap-southeast-2:123456789012:analyzer/abcdefghijklmnopqrstuvwxyz0123456789-organization-external", "arn:aws:access-analyzer:us-east-1:123456789012:analyzer/abcdefghijklmnopqrstuvwxyz0123456789-organization-external"] },
    ] : jsonencode(st)])
    error_message = "access-analyzer の Action を許す Allow の文が、期待の組（account-baseline の analyzer と、security の組織の analyzer の分）と違います。"
  }

  assert {
    condition     = length(aws_iam_policy.security_tooling) == 1 && length(aws_iam_policy.security_tooling_read) == 1 && keys(aws_iam_policy.boundary) == ["ops-notification", "security-tooling"] && contains([for st in jsondecode(aws_iam_policy.workload_read_2.policy).Statement : st.Sid], "DescribeOrganization")
    error_message = "境界の入力の env で、security-tooling の2つの policy と boundary か、workload-read-2 の DescribeOrganization の文がありません。"
  }

  # 文字数を測る文書が、aggregator の文を含むこと。ARN は、境界の入力の partition・region・name_prefix に従う。
  assert {
    condition = [
      [for st in jsondecode(aws_iam_policy.security_tooling[0].policy).Statement : [st.Sid, st.Effect, st.Action, st.Resource, try(st.Condition, null)] if contains(["PutConfigAggregator", "ListConfigDelegatedAdministrators", "PassConfigAggregatorRole"], st.Sid)],
      [for st in jsondecode(aws_iam_policy.security_tooling_read[0].policy).Statement : [st.Sid, st.Effect, st.Action, st.Resource, try(st.Condition, null)] if contains(["ConfigDescribeConfigurationAggregators", "ReadConfigAggregatorTags"], st.Sid)],
      [for st in jsondecode(aws_iam_policy.boundary["security-tooling"].policy).Statement : st.Action if st.Effect == "Allow" && st.Resource == "*"],
      ] == [
      [
        ["PutConfigAggregator", "Allow", "config:PutConfigurationAggregator", "arn:aws:config:ap-southeast-2:123456789012:config-aggregator/*", { Null = { "aws:TagKeys" = "true" } }],
        ["ListConfigDelegatedAdministrators", "Allow", "organizations:ListDelegatedAdministrators", "*", null],
        ["PassConfigAggregatorRole", "Allow", "iam:PassRole", "arn:aws:iam::123456789012:role/abcdefghijklmnopqrstuvwxyz0123456789-security-sec-config-org", { StringEquals = { "iam:PassedToService" = ["config.amazonaws.com"] } }],
      ],
      [
        ["ConfigDescribeConfigurationAggregators", "Allow", "config:DescribeConfigurationAggregators", "*", { StringEquals = { "aws:RequestedRegion" = "ap-southeast-2" } }],
        ["ReadConfigAggregatorTags", "Allow", "config:ListTagsForResource", "arn:aws:config:ap-southeast-2:123456789012:config-aggregator/*", null],
      ],
      ["organizations:DescribeOrganization", "organizations:ListAWSServiceAccessForOrganization", "organizations:ListAccounts", "organizations:ListDelegatedAdministrators"],
    ]
    error_message = "境界の入力で、文字数を測る security-tooling の2つの policy と boundary が aggregator の文を含まないか、文の Effect・Action・Resource・条件が、入力の partition・region・name_prefix に従う形ではありません。"
  }

  # 文字数を測る文書が、使うリージョンの数だけ ARN を持つ組織の analyzer の文を含むこと。
  assert {
    condition = [for p in [aws_iam_policy.security_tooling[0], aws_iam_policy.security_tooling_read[0]] : [for st in jsondecode(p.policy).Statement : [st.Sid, st.Effect, st.Action, st.Resource] if contains(["CreateOrganizationAnalyzers", "ReadOrganizationAnalyzers"], st.Sid)]] == [
      [["CreateOrganizationAnalyzers", "Allow", "access-analyzer:CreateAnalyzer", [for r in ["ap-southeast-2", "us-east-1"] : "arn:aws:access-analyzer:${r}:123456789012:analyzer/abcdefghijklmnopqrstuvwxyz0123456789-organization-external"]]],
      [["ReadOrganizationAnalyzers", "Allow", "access-analyzer:GetAnalyzer", [for r in ["ap-southeast-2", "us-east-1"] : "arn:aws:access-analyzer:${r}:123456789012:analyzer/abcdefghijklmnopqrstuvwxyz0123456789-organization-external"]]],
    ]
    error_message = "aws の境界の入力で、文字数を測る security-tooling の2つの policy が、使うリージョンの2つの ARN を持つ組織の analyzer の文を含んでいません。"
  }

  variables {
    organization = {
      id                       = "o-exampleorg"
      root_arn                 = "arn:aws:organizations::123456789012:root/o-exampleorg/r-ab12"
      management_account_arn   = "arn:aws:organizations::123456789012:account/o-exampleorg/123456789012"
      member_account_arns      = {}
      organizational_unit_arns = {}
      policy_arns              = {}
      policy_types             = []
    }
    log_archive_account_id       = format("%012d", 21)
    env                          = "security"
    organization_id              = "o-abcdefghij"
    management_account_id        = "444444444444"
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
    name_prefix                  = "abcdefghijklmnopqrstuvwxyz0123456789-security"
    state_bucket_arn             = format("arn:aws:s3:::%063d", 1)
    state_key_arn                = "arn:aws:kms:ap-southeast-2:123456789012:key/1234abcd-12ab-34cd-56ef-1234567890ab"
    output_key_arn               = "arn:aws:kms:ap-southeast-2:123456789012:key/5678abcd-12ab-34cd-56ef-1234567890ab"
    plan_output_bucket_arn       = format("arn:aws:s3:::%063d", 2)
    apply_output_bucket_arn      = format("arn:aws:s3:::%063d", 3)
    break_glass_arns             = [for i in range(4) : format("arn:aws:iam::123456789012:group/break-glass/%0128d", i)]
  }

  override_data {
    target = data.aws_partition.current
    values = { partition = "aws" }
  }
  override_data {
    target = data.aws_region.current
    values = { region = "ap-southeast-2" }
  }
  override_resource {
    target = aws_iam_openid_connect_provider.github
    values = { arn = "arn:aws:iam::123456789012:oidc-provider/token.actions.githubusercontent.com" }
  }

  assert {
    condition = (
      data.aws_partition.current.partition == "aws"
    )
    error_message = "境界の入力の partition が aws ではありません。"
  }

  assert {
    condition = (
      contains(var.aws_partitions["aws"], data.aws_region.current.region) &&
      length(data.aws_region.current.region) == max([for r in var.aws_partitions["aws"] : length(r)]...)
    )
    error_message = "境界の入力の region が、aws の partition の中で最も長いものになっていません。"
  }

  assert {
    condition = alltrue([
      for a in [var.state_bucket_arn, var.plan_output_bucket_arn, var.apply_output_bucket_arn, aws_iam_openid_connect_provider.github.arn] :
      startswith(a, "arn:${data.aws_partition.current.partition}:")
    ])
    error_message = "境界の入力の Bucket か OIDC provider の ARN が、境界の partition のものになっていません。"
  }

  assert {
    condition = alltrue([
      for a in [var.state_bucket_arn, var.plan_output_bucket_arn, var.apply_output_bucket_arn] :
      length(trimprefix(a, "arn:${data.aws_partition.current.partition}:s3:::")) == 63
    ])
    error_message = "境界の入力の長さが、Bucket 名の 63 文字になっていません。"
  }

  assert {
    condition = (
      length(var.break_glass_arns) == 4 &&
      alltrue([for a in var.break_glass_arns : strcontains(a, ":group/") && length(element(split("/", a), 2)) == 128])
    )
    error_message = "境界の入力の break-glass が、名前が上限の group 4つになっていません。"
  }

  assert {
    condition     = length(aws_iam_role.this["unlock_identity"].name) == 64
    error_message = "境界の入力で、最も長い role 名が IAM の上限の 64 文字になっていません。"
  }

  assert {
    condition     = alltrue(concat([for a in flatten([for s in concat(jsondecode(aws_iam_policy.manage.policy).Statement, jsondecode(aws_iam_role_policy.apply_identity.policy).Statement) : s.Condition.ArnEquals["iam:PolicyARN"] if contains(["AttachApplyWorkloadPolicy", "AttachPlanReadPolicy", "AttachApplyIdentityPolicies"], try(s.Sid, ""))]) : length(element(split("/", a), 1)) <= 128], [for p in values(aws_iam_policy.boundary) : length(p.name) <= 128]))
    error_message = "境界の入力で、CI の customer managed policy の名前が IAM の上限の 128 文字を超えています。"
  }

  assert {
    condition     = length(aws_iam_role_policy.this) == 7
    error_message = "apply-identity 以外の role の inline policy の数が7つではありません。測る policy を見直してください。"
  }

  assert {
    condition     = alltrue([for p in values(aws_iam_role_policy.this) : length(p.policy) <= 10240])
    error_message = "inline policy が 10,240 文字を超えている role があります: ${join(", ", [for k, p in aws_iam_role_policy.this : k if length(p.policy) > 10240])}"
  }

  assert {
    condition     = length(aws_iam_role_policy.apply_identity.policy) <= 10240
    error_message = "apply-identity の role の inline policy が 10,240 文字を超えています。"
  }

  assert {
    condition     = length(aws_iam_policy.boundary) == 2 && length(aws_iam_policy.workload.policy) <= 6144 && length(aws_iam_policy.workload_read.policy) <= 6144 && length(aws_iam_policy.workload_2.policy) <= 6144 && length(aws_iam_policy.workload_read_2.policy) <= 6144 && length(aws_iam_policy.workload_3.policy) <= 6144
    error_message = "apply の role の workload の policy が 6,144 文字を超えているか、boundary の数が2つではありません。測る policy を見直してください。"
  }

  assert {
    condition     = alltrue([for p in concat([aws_iam_policy.workload, aws_iam_policy.workload_2, aws_iam_policy.workload_read, aws_iam_policy.workload_read_2], aws_iam_policy.governance_3, aws_iam_policy.governance_5, aws_iam_policy.members) : length(p.policy) <= 5529])
    error_message = "apply の role の workload・workload-2・workload-read・workload-read-2 か、apply-identity の role の governance-3・governance-5・members の policy が 5,529 文字（6,144 文字の 90%）を超えています（決定21。同じ role の同じ役割の policy へ完結した文を移してください）: ${join(", ", [for p in concat([aws_iam_policy.workload, aws_iam_policy.workload_2, aws_iam_policy.workload_read, aws_iam_policy.workload_read_2], aws_iam_policy.governance_3, aws_iam_policy.governance_5, aws_iam_policy.members) : "${p.name}=${length(p.policy)}" if length(p.policy) > 5529])}"
  }

  assert {
    condition     = keys(aws_iam_policy.boundary) == ["ops-notification", "security-tooling"] && alltrue([for p in values(aws_iam_policy.boundary) : length(p.policy) <= 5529])
    error_message = "boundary が無いか、上限の 90%（5,529 文字。deployment-identity/ADR-0201 決定21）を超えています: env=${var.env} partition=${data.aws_partition.current.partition} ${join(", ", [for k, p in aws_iam_policy.boundary : "${k}=${length(p.policy)}"])}"
  }

  assert {
    condition     = one([for st in jsondecode(aws_iam_policy.boundary["ops-notification"].policy).Statement : st.Resource if(st.Effect == "Allow" && try(st.Action, "") == "sns:Publish")]) == ["arn:aws:sns:ap-southeast-2:123456789012:abcdefghijklmnopqrstuvwxyz0123456789-security-ops-notification", "arn:aws:sns:us-east-1:123456789012:abcdefghijklmnopqrstuvwxyz0123456789-security-ops-notification-us-east-1"]
    error_message = "aws の partition の境界の入力で、us-east-1 の ARN が足されていません。"
  }

  assert {
    condition = (
      length(one([for st in jsondecode(aws_iam_policy.workload_read.policy).Statement : st.Resource if st.Sid == "ReadWorkloadTopics"])) == 2 &&
      length(one([for st in jsondecode(aws_iam_policy.workload.policy).Statement : st.Resource if st.Sid == "ManageWorkloadSchedules"])) == 4 &&
      one([for st in jsondecode(aws_iam_policy.boundary["ops-notification"].policy).Statement : [st.Resource, st.Condition.StringEquals["kms:ViaService"]] if(st.Effect == "Allow" && can(st.Condition.StringEquals["kms:ViaService"]) && try(st.Action, null) == ["kms:Decrypt", "kms:GenerateDataKey"] && alltrue([for v in st.Condition.StringEquals["kms:ViaService"] : startswith(v, "sns.")]))]) == [
        [for r in [data.aws_region.current.region, "us-east-1"] : "arn:${data.aws_partition.current.partition}:kms:${r}:${data.aws_caller_identity.current.account_id}:key/*"],
        ["sns.${data.aws_region.current.region}.amazonaws.com", "sns.us-east-1.amazonaws.com"],
      ]
    )
    error_message = "aws の partition の境界の入力で、workload の2つの policy と boundary が2つの region の形になっていません。"
  }

  assert {
    condition = alltrue([
      for m in [{
        governance            = aws_iam_policy.governance
        governance_2          = aws_iam_policy.governance_2
        governance_5          = aws_iam_policy.governance_5
        governance_6          = aws_iam_policy.governance_6
        governance_read       = aws_iam_policy.governance_read
        governance_3          = aws_iam_policy.governance_3
        governance_4          = aws_iam_policy.governance_4
        governance_read_2     = aws_iam_policy.governance_read_2
        governance_read_3     = aws_iam_policy.governance_read_3
        members               = aws_iam_policy.members
        manage                = [aws_iam_policy.manage]
        workload              = [aws_iam_policy.workload]
        workload_read         = [aws_iam_policy.workload_read]
        workload_2            = [aws_iam_policy.workload_2]
        workload_read_2       = [aws_iam_policy.workload_read_2]
        workload_3            = [aws_iam_policy.workload_3]
        security_tooling      = aws_iam_policy.security_tooling
        security_tooling_read = aws_iam_policy.security_tooling_read
        audit_evidence        = aws_iam_policy.audit_evidence
        audit_evidence_read   = aws_iam_policy.audit_evidence_read
        audit_evidence_2      = aws_iam_policy.audit_evidence_2
        audit_evidence_read_2 = aws_iam_policy.audit_evidence_read_2
        image_registry        = aws_iam_policy.image_registry
        image_registry_read   = aws_iam_policy.image_registry_read
        image_registry_roles  = values(aws_iam_policy.image_registry_roles)
        manage_2              = aws_iam_policy.manage_2
        manage_3              = aws_iam_policy.manage_3
        boundary_read         = aws_iam_policy.boundary_read
        service_read          = aws_iam_policy.service_read
        service_manage        = aws_iam_policy.service_manage
        service_boundary      = values(aws_iam_policy.service_boundary)
        boundary              = values(aws_iam_policy.boundary)
        integration_boundary  = aws_iam_policy.integration_boundary
        replica               = values(aws_iam_policy.replica)
      }] :
      length(jsondecode(file("../../../../conftest/plan/decl.json")).policy_plan.deployment_identity.customer_managed_policies) == length(toset(jsondecode(file("../../../../conftest/plan/decl.json")).policy_plan.deployment_identity.customer_managed_policies)) &&
      toset(keys(m)) == toset([for a in jsondecode(file("../../../../conftest/plan/decl.json")).policy_plan.deployment_identity.customer_managed_policies : trimprefix(a, "module.deployment_identity.module.github_oidc.aws_iam_policy.")]) &&
      alltrue([for p in flatten(values(m)) : length(p.policy) <= (endswith(p.name, "-ci-service-resource-boundary") ? 6000 : 5529)])
    ])
    error_message = "customer managed policy が決定21 の長さ（5,529 文字。払い出しの資源の role の boundary は 6,000 文字）を超えているか、長さを測る policy の集合が conftest/plan/decl.json の deployment_identity.customer_managed_policies と一致していないか、宣言に重複があります。"
  }

  assert {
    condition = [for p in [
      aws_iam_role_policy.apply_identity.policy,
      aws_iam_policy.manage.policy,
      aws_iam_policy.workload_read.policy,
      ] : [for s in jsondecode(p).Statement : s.Sid if contains(["ReadChatbotServiceLinkedRole", "CreateChatbotServiceLinkedRole", "UpdateChatbotServiceLinkedRole"], s.Sid)]
    ] == [["ReadChatbotServiceLinkedRole"], ["CreateChatbotServiceLinkedRole", "UpdateChatbotServiceLinkedRole"], ["ReadChatbotServiceLinkedRole"]]
    error_message = "aws の partition の境界の入力で、長さを測る plan・apply-identity の inline policy、manage、workload の読み取りの policy に、aws でだけ置く Chatbot の service-linked role の文が入っていません。"
  }

  # 文字数を測る文書が、Macie の3つの Allow と、使うリージョン（provider の region と us-east-1）の外の Deny を含むこと。
  assert {
    condition = (
      [for pol in [aws_iam_policy.security_tooling[0], aws_iam_policy.security_tooling_read[0]] : [for st in jsondecode(pol.policy).Statement : st.Sid if length([for a in flatten([try(st.Action, []), try(st.NotAction, [])]) : a if startswith(lower(a), "macie2:")]) > 0]] == [["Macie2UpdateOrganizationConfiguration"], ["Macie2DescribeOrganizationConfiguration", "Macie2GetMacieSession"]] &&
      [for r in ["plan", "apply"] : [for st in jsondecode(aws_iam_role_policy.this[r].policy).Statement : [st.Action, st.Condition] if(st.Effect == "Deny" && contains(flatten([try(st.Action, [])]), "macie2:GetMacieSession"))]] == [
        [[["macie2:DescribeOrganizationConfiguration", "macie2:GetMacieSession"], { StringNotEquals = { "aws:RequestedRegion" = ["ap-southeast-2", "us-east-1"] } }]],
        [[["macie2:DescribeOrganizationConfiguration", "macie2:GetMacieSession", "macie2:UpdateOrganizationConfiguration"], { StringNotEquals = { "aws:RequestedRegion" = ["ap-southeast-2", "us-east-1"] } }]],
      ]
    )
    error_message = "aws の境界の入力で、文字数を測る文書が Macie の3つの Allow と、使うリージョンの2つの外の Deny を含んでいません。"
  }

  # inline policy は role ごとに 9,216 文字（10,240 文字の 90%）以下（決定21）。
  assert {
    condition     = alltrue([for x in concat([for k, x in aws_iam_role_policy.this : { name = k, length = length(x.policy) }], [{ name = "apply_identity", length = length(aws_iam_role_policy.apply_identity.policy) }], [for k, x in aws_iam_role_policy.service : { name = format("service-%s", k), length = length(x.policy) }]) : x.length <= 9216])
    error_message = "境界の入力で、role の inline policy のどれかが 9,216 文字（10,240 文字の 90%）を超えています。"
  }
}

run "policy_length_image_registry" {
  command   = apply
  state_key = "policy_length_image_registry"

  # 払い出しの token は公開入力の上限の20文字で測る（短い token では資源の role の boundary の超過を見逃す）。
  assert {
    condition     = length(var.service.registry_project) == 20
    error_message = "容量の境界の入力の service.registry_project が、上限の20文字ではありません。"
  }

  assert {
    condition     = length(aws_iam_policy.image_registry) == 1 && length(aws_iam_policy.image_registry_read) == 1 && keys(aws_iam_policy.boundary) == concat(["image-registry"], [for k in sort(var.image_registry_repositories) : "image-registry-${k}"], ["ops-notification"])
    error_message = "境界の入力の env で、image-registry の2つの policy か、払い出し専用の boundary と論理名ごとの boundary がありません。"
  }

  assert {
    condition = alltrue([
      for r in [
        jsondecode(aws_iam_policy.image_registry[0].policy).Statement[0].Resource,
        jsondecode(aws_iam_policy.image_registry_read[0].policy).Statement[0].Resource,
      ] : r == [for k in sort(var.image_registry_repositories) : "arn:aws-us-gov:ecr:us-isof-south-1:123456789012:repository/${var.name_prefix}/${k}"]
    ]) && [for st in jsondecode(aws_iam_policy.boundary["image-registry"].policy).Statement : st.Resource if contains(flatten([try(st.Action, [])]), "ecr:PutImage")] == ["arn:aws-us-gov:ecr:us-isof-south-1:123456789012:repository/${var.service.registry_project}-${var.env}/*"]
    error_message = "image-registry の repository の ARN が、provider の partition と region と name_prefix と論理名から組まれていないか、払い出し専用の boundary の push の語彙が払い出しの token の範囲だけになっていません。"
  }

  # 論理名ごとの boundary と対の文の頁と manage-2・boundary-read を、入力の境界（論理名10件、20文字）で 5,529 文字に収める（決定21）。
  assert {
    condition = (
      alltrue([for k in var.image_registry_repositories : one([for st in jsondecode(aws_iam_policy.boundary["image-registry-${k}"].policy).Statement : st.Resource if try(st.Sid, "") == "Publish"]) == "arn:aws-us-gov:ecr:us-isof-south-1:123456789012:repository/${var.name_prefix}/${k}"]) &&
      [for p in values(aws_iam_policy.image_registry_roles) : p.name] == [for n in ["", "-2"] : "${var.name_prefix}-ci-apply-image-registry-roles${n}"] &&
      [for p in values(aws_iam_policy.image_registry_roles) : length(jsondecode(p.policy).Statement)] == [8, 2] &&
      alltrue([for p in concat(values(aws_iam_policy.image_registry_roles), aws_iam_policy.manage_2, aws_iam_policy.boundary_read) : length(p.policy) <= 5529]) &&
      [for r in ["apply", "apply_identity", "plan"] : length(aws_iam_role_policy_attachments_exclusive.this[r].policy_arns)] == [9, 6, 5]
    )
    error_message = "境界の入力で、論理名ごとの boundary の push の Resource が論理名の完全な ARN でないか、対の文の頁が8件と2件の2枚でないか、頁か manage-2 か boundary-read が 5,529 文字を超えるか、apply・apply-identity・plan の role の managed policy が9枚・6枚・5枚（上限は10枚）ではありません: ${join(", ", [for p in concat(values(aws_iam_policy.image_registry_roles), aws_iam_policy.manage_2, aws_iam_policy.boundary_read) : "${p.name}=${length(p.policy)}"])}"
  }

  variables {
    # 組織の構成物の ARN。決定21 の入力 organization の境界の最長（policy 24・OU 6・メンバー 6、policy は ID が10文字で型の名前が最も長いもの）で長さを測る。
    organization = {
      id                       = "o-0000000001"
      root_arn                 = "arn:aws-us-gov:organizations::123456789012:root/o-0000000001/r-0001"
      management_account_arn   = "arn:aws-us-gov:organizations::123456789012:account/o-0000000001/123456789012"
      member_account_arns      = { for i, e in ["dev", "stg", "prd", "sandbox", "security", "log-archive"] : e => format("arn:aws-us-gov:organizations::123456789012:account/o-0000000001/%012d", i + 31) }
      organizational_unit_arns = { for i, n in ["Security", "Workloads", "Sandbox", "PolicyStaging", "Prod", "NonProd"] : n => format("arn:aws-us-gov:organizations::123456789012:ou/o-0000000001/ou-0001-%08d", i + 1) }
      policy_arns              = { for i in range(24) : format("p%02d", i) => format("arn:aws-us-gov:organizations::123456789012:policy/o-0000000001/resource_control_policy/p-%010d", i + 1) }
      policy_types             = ["DECLARATIVE_POLICY_EC2", "GUARDDUTY_POLICY", "INSPECTOR_POLICY", "RESOURCE_CONTROL_POLICY", "SERVICE_CONTROL_POLICY"]
    }
    log_archive_account_id = format("%012d", 21)
    env                    = "sandbox"
    # 論理名は20文字の上限で10件とする（境界の入力。repository の件数は入力で決まり、長さはその件数に比例する）。
    image_registry_repositories  = [for i in range(10) : format("repository-name-%04d", i)]
    provision_service            = true
    service                      = { github = { owner = "acme", owner_id = "182787471", repository = "service", repository_id = "1494671082" }, bucket_names = { state = format("%063d", 21), plan = format("%063d", 22), apply = format("%063d", 23) }, key_alias_names = { state = format("alias/%0250d", 31), output = format("alias/%0250d", 32) }, contract_version = "1", state_keys = ["service/terraform.tfstate"], registry_project = "acmesvcabcdefghijklm" }
    service_state_key_arn        = "arn:aws:kms:ap-northeast-1:123456789012:key/1234abcd-12ab-34cd-56ef-1234567890ab"
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
    name_prefix                  = "abcdefghijklmnopqrstuvwxyz01234567-sandbox"
    state_bucket_arn             = format("arn:aws-us-gov:s3:::%063d", 1)
    state_key_arn                = "arn:aws-us-gov:kms:us-isof-south-1:123456789012:key/1234abcd-12ab-34cd-56ef-1234567890ab"
    output_key_arn               = "arn:aws-us-gov:kms:us-isof-south-1:123456789012:key/5678abcd-12ab-34cd-56ef-1234567890ab"
    plan_output_bucket_arn       = format("arn:aws-us-gov:s3:::%063d", 2)
    apply_output_bucket_arn      = format("arn:aws-us-gov:s3:::%063d", 3)
    break_glass_arns             = [for i in range(4) : format("arn:aws-us-gov:iam::123456789012:group/break-glass/%0128d", i)]
  }

  override_data {
    target = data.aws_partition.current
    values = { partition = "aws-us-gov" }
  }
  override_data {
    target = data.aws_region.current
    values = { region = "us-isof-south-1" }
  }
  override_resource {
    target = aws_iam_openid_connect_provider.github
    values = { arn = "arn:aws-us-gov:iam::123456789012:oidc-provider/token.actions.githubusercontent.com" }
  }

  assert {
    condition = (
      contains(keys(var.aws_partitions), data.aws_partition.current.partition) &&
      length(data.aws_partition.current.partition) == max([for p in keys(var.aws_partitions) : length(p)]...)
    )
    error_message = "境界の入力の partition が、aws_partitions の中で最も長いものになっていません。"
  }

  assert {
    condition = (
      contains(flatten(values(var.aws_partitions)), data.aws_region.current.region) &&
      length(data.aws_region.current.region) == max([for r in flatten(values(var.aws_partitions)) : length(r)]...)
    )
    error_message = "境界の入力の region が、aws_partitions の中で最も長いものになっていません。"
  }

  assert {
    condition = alltrue([
      for a in [var.state_bucket_arn, var.plan_output_bucket_arn, var.apply_output_bucket_arn, aws_iam_openid_connect_provider.github.arn] :
      startswith(a, "arn:${data.aws_partition.current.partition}:")
    ])
    error_message = "境界の入力の Bucket か OIDC provider の ARN が、境界の partition のものになっていません。"
  }

  assert {
    condition = alltrue([
      for a in [var.state_bucket_arn, var.plan_output_bucket_arn, var.apply_output_bucket_arn] :
      length(trimprefix(a, "arn:${data.aws_partition.current.partition}:s3:::")) == 63
    ])
    error_message = "境界の入力の長さが、Bucket 名の 63 文字になっていません。"
  }

  assert {
    condition = (
      length(var.break_glass_arns) == 4 &&
      alltrue([for a in var.break_glass_arns : strcontains(a, ":group/") && length(element(split("/", a), 2)) == 128])
    )
    error_message = "境界の入力の break-glass が、名前が上限の group 4つになっていません。"
  }

  assert {
    condition     = length(aws_iam_role.this["integration_config"].name) == 64 && alltrue([for r in values(aws_iam_role.this) : length(r.name) <= 64])
    error_message = "境界の入力で、sandbox の最も長い role 名（Config の検証の role）が IAM の上限の 64 文字になっていません。"
  }

  assert {
    condition     = alltrue(concat([for a in flatten([for s in concat(jsondecode(aws_iam_policy.manage.policy).Statement, jsondecode(aws_iam_role_policy.apply_identity.policy).Statement) : s.Condition.ArnEquals["iam:PolicyARN"] if contains(["AttachApplyWorkloadPolicy", "AttachPlanReadPolicy", "AttachApplyIdentityPolicies"], try(s.Sid, ""))]) : length(element(split("/", a), 1)) <= 128], [for p in values(aws_iam_policy.boundary) : length(p.name) <= 128]))
    error_message = "境界の入力で、CI の customer managed policy の名前が IAM の上限の 128 文字を超えています。"
  }

  assert {
    condition     = length(aws_iam_role_policy.this) == 10
    error_message = "sandbox の apply-identity 以外の role（検証と掃除の role と Config の検証の role と ops-migrate の3つの role を含む）の inline policy の数が10ではありません。測る policy を見直してください。"
  }

  assert {
    condition     = alltrue([for p in values(aws_iam_role_policy.this) : length(p.policy) <= 10240])
    error_message = "inline policy が 10,240 文字を超えている role があります: ${join(", ", [for k, p in aws_iam_role_policy.this : k if length(p.policy) > 10240])}"
  }

  assert {
    condition     = length(aws_iam_role_policy.apply_identity.policy) <= 10240
    error_message = "apply-identity の role の inline policy が 10,240 文字を超えています。"
  }

  assert {
    condition     = length(aws_iam_policy.boundary) == 12 && length(aws_iam_policy.workload.policy) <= 6144 && length(aws_iam_policy.workload_read.policy) <= 6144 && length(aws_iam_policy.workload_2.policy) <= 6144 && length(aws_iam_policy.workload_read_2.policy) <= 6144 && length(aws_iam_policy.workload_3.policy) <= 6144
    error_message = "apply の role の workload の policy が 6,144 文字を超えているか、boundary の数が12（共有と ops-notification と論理名ごとの10）ではありません。測る policy を見直してください。"
  }

  assert {
    condition     = alltrue([for p in concat([aws_iam_policy.workload, aws_iam_policy.workload_2, aws_iam_policy.workload_read, aws_iam_policy.workload_read_2], aws_iam_policy.governance_3, aws_iam_policy.governance_5, aws_iam_policy.members) : length(p.policy) <= 5529])
    error_message = "apply の role の workload・workload-2・workload-read・workload-read-2 か、apply-identity の role の governance-3・governance-5・members の policy が 5,529 文字（6,144 文字の 90%）を超えています（決定21。同じ role の同じ役割の policy へ完結した文を移してください）: ${join(", ", [for p in concat([aws_iam_policy.workload, aws_iam_policy.workload_2, aws_iam_policy.workload_read, aws_iam_policy.workload_read_2], aws_iam_policy.governance_3, aws_iam_policy.governance_5, aws_iam_policy.members) : "${p.name}=${length(p.policy)}" if length(p.policy) > 5529])}"
  }

  assert {
    condition     = keys(aws_iam_policy.boundary) == concat(["image-registry"], [for k in sort(var.image_registry_repositories) : "image-registry-${k}"], ["ops-notification"]) && alltrue([for p in values(aws_iam_policy.boundary) : length(p.policy) <= 5529])
    error_message = "boundary が無いか、上限の 90%（5,529 文字。deployment-identity/ADR-0201 決定21）を超えています: env=${var.env} partition=${data.aws_partition.current.partition} ${join(", ", [for k, p in aws_iam_policy.boundary : "${k}=${length(p.policy)}"])}"
  }

  assert {
    condition = alltrue([
      for m in [{
        governance            = aws_iam_policy.governance
        governance_2          = aws_iam_policy.governance_2
        governance_5          = aws_iam_policy.governance_5
        governance_6          = aws_iam_policy.governance_6
        governance_read       = aws_iam_policy.governance_read
        governance_3          = aws_iam_policy.governance_3
        governance_4          = aws_iam_policy.governance_4
        governance_read_2     = aws_iam_policy.governance_read_2
        governance_read_3     = aws_iam_policy.governance_read_3
        members               = aws_iam_policy.members
        manage                = [aws_iam_policy.manage]
        workload              = [aws_iam_policy.workload]
        workload_read         = [aws_iam_policy.workload_read]
        workload_2            = [aws_iam_policy.workload_2]
        workload_read_2       = [aws_iam_policy.workload_read_2]
        workload_3            = [aws_iam_policy.workload_3]
        security_tooling      = aws_iam_policy.security_tooling
        security_tooling_read = aws_iam_policy.security_tooling_read
        audit_evidence        = aws_iam_policy.audit_evidence
        audit_evidence_read   = aws_iam_policy.audit_evidence_read
        audit_evidence_2      = aws_iam_policy.audit_evidence_2
        audit_evidence_read_2 = aws_iam_policy.audit_evidence_read_2
        image_registry        = aws_iam_policy.image_registry
        image_registry_read   = aws_iam_policy.image_registry_read
        image_registry_roles  = values(aws_iam_policy.image_registry_roles)
        manage_2              = aws_iam_policy.manage_2
        manage_3              = aws_iam_policy.manage_3
        boundary_read         = aws_iam_policy.boundary_read
        service_read          = aws_iam_policy.service_read
        service_manage        = aws_iam_policy.service_manage
        service_boundary      = values(aws_iam_policy.service_boundary)
        boundary              = values(aws_iam_policy.boundary)
        integration_boundary  = aws_iam_policy.integration_boundary
        replica               = values(aws_iam_policy.replica)
      }] :
      length(jsondecode(file("../../../../conftest/plan/decl.json")).policy_plan.deployment_identity.customer_managed_policies) == length(toset(jsondecode(file("../../../../conftest/plan/decl.json")).policy_plan.deployment_identity.customer_managed_policies)) &&
      toset(keys(m)) == toset([for a in jsondecode(file("../../../../conftest/plan/decl.json")).policy_plan.deployment_identity.customer_managed_policies : trimprefix(a, "module.deployment_identity.module.github_oidc.aws_iam_policy.")]) &&
      alltrue([for p in flatten(values(m)) : length(p.policy) <= (endswith(p.name, "-ci-service-resource-boundary") ? 6000 : 5529)])
    ])
    error_message = "customer managed policy が決定21 の長さ（5,529 文字。払い出しの資源の role の boundary は 6,000 文字）を超えているか、長さを測る policy の集合が conftest/plan/decl.json の deployment_identity.customer_managed_policies と一致していないか、宣言に重複があります。"
  }

  # サービス基盤の CI の role の inline policy（role ごとの inline の上限 10,240 文字）と 役割ごとの CI の boundary（それぞれ 6,144 文字）を、入力の境界で
  # 上限の 90% に収める（deployment-identity/ADR-0201 決定21、ADR-0003 決定3-5）。
  assert {
    condition     = length(aws_iam_role_policy.service) == 4 && alltrue([for p in values(aws_iam_role_policy.service) : length(p.policy) <= 9216]) && length(aws_iam_policy.service_boundary) == 4 && alltrue([for k, p in aws_iam_policy.service_boundary : length(p.policy) <= (k == "resource" ? 6000 : 5529)])
    error_message = "サービス基盤の CI の inline policy か boundary が無いか、上限の 90%（資源の boundary は 6,000 文字）を超えています: partition=${data.aws_partition.current.partition} ${join(", ", concat([for k, p in aws_iam_role_policy.service : "${k}=${length(p.policy)}"], [for k, p in aws_iam_policy.service_boundary : "${k}-boundary=${length(p.policy)}"]))}"
  }

  # 付与の文を manage の policy に移した後の、sandbox の境界の入力での余り（決定21 の見直し値）。
  assert {
    condition     = length(aws_iam_role_policy.apply_identity.policy) <= 9216 && length(aws_iam_policy.manage.policy) <= 5529
    error_message = "境界の入力で、sandbox の apply-identity の inline policy が 9,216 文字か manage の policy が 5,529 文字（決定21 の 90%）を超えています: inline=${length(aws_iam_role_policy.apply_identity.policy)} manage=${length(aws_iam_policy.manage.policy)}"
  }

  # inline policy は role ごとに 9,216 文字（10,240 文字の 90%）以下（決定21）。
  assert {
    condition     = alltrue([for x in concat([for k, x in aws_iam_role_policy.this : { name = k, length = length(x.policy) }], [{ name = "apply_identity", length = length(aws_iam_role_policy.apply_identity.policy) }], [for k, x in aws_iam_role_policy.service : { name = format("service-%s", k), length = length(x.policy) }]) : x.length <= 9216])
    error_message = "境界の入力で、role の inline policy のどれかが 9,216 文字（10,240 文字の 90%）を超えています。"
  }
}

run "policy_length_image_registry_max" {
  command   = apply
  state_key = "policy_length_image_registry_max"

  variables {
    # 組織の構成物の ARN。決定21 の入力 organization の境界の最長（policy 24・OU 6・メンバー 6、policy は ID が10文字で型の名前が最も長いもの）で長さを測る。
    organization = {
      id                       = "o-0000000001"
      root_arn                 = "arn:aws-us-gov:organizations::123456789012:root/o-0000000001/r-0001"
      management_account_arn   = "arn:aws-us-gov:organizations::123456789012:account/o-0000000001/123456789012"
      member_account_arns      = { for i, e in ["dev", "stg", "prd", "sandbox", "security", "log-archive"] : e => format("arn:aws-us-gov:organizations::123456789012:account/o-0000000001/%012d", i + 31) }
      organizational_unit_arns = { for i, n in ["Security", "Workloads", "Sandbox", "PolicyStaging", "Prod", "NonProd"] : n => format("arn:aws-us-gov:organizations::123456789012:ou/o-0000000001/ou-0001-%08d", i + 1) }
      policy_arns              = { for i in range(24) : format("p%02d", i) => format("arn:aws-us-gov:organizations::123456789012:policy/o-0000000001/resource_control_policy/p-%010d", i + 1) }
      policy_types             = ["DECLARATIVE_POLICY_EC2", "GUARDDUTY_POLICY", "INSPECTOR_POLICY", "RESOURCE_CONTROL_POLICY", "SERVICE_CONTROL_POLICY"]
    }
    log_archive_account_id = format("%012d", 21)
    env                    = "sandbox"
    # 論理名は公開入力の上限の24件・20文字とする（決定17）。
    image_registry_repositories  = [for i in range(24) : format("repository-name-%04d", i)]
    management_account_id        = format("%012d", 31)
    provision_service            = true
    service                      = { github = { owner = "acme", owner_id = "182787471", repository = "service", repository_id = "1494671082" }, bucket_names = { state = format("%063d", 21), plan = format("%063d", 22), apply = format("%063d", 23) }, key_alias_names = { state = format("alias/%0250d", 31), output = format("alias/%0250d", 32) }, contract_version = "1", state_keys = ["service/terraform.tfstate"], registry_project = "acmesvcabcdefghijklm" }
    service_state_key_arn        = "arn:aws:kms:ap-northeast-1:123456789012:key/1234abcd-12ab-34cd-56ef-1234567890ab"
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
    name_prefix                  = "abcdefghijklmnopqrstuvwxyz01234567-sandbox"
    state_bucket_arn             = format("arn:aws-us-gov:s3:::%063d", 1)
    state_key_arn                = "arn:aws-us-gov:kms:us-isof-south-1:123456789012:key/1234abcd-12ab-34cd-56ef-1234567890ab"
    output_key_arn               = "arn:aws-us-gov:kms:us-isof-south-1:123456789012:key/5678abcd-12ab-34cd-56ef-1234567890ab"
    plan_output_bucket_arn       = format("arn:aws-us-gov:s3:::%063d", 2)
    apply_output_bucket_arn      = format("arn:aws-us-gov:s3:::%063d", 3)
    break_glass_arns             = [for i in range(4) : format("arn:aws-us-gov:iam::123456789012:group/break-glass/%0128d", i)]
  }

  override_data {
    target = data.aws_partition.current
    values = { partition = "aws-us-gov" }
  }
  override_data {
    target = data.aws_region.current
    values = { region = "us-isof-south-1" }
  }
  override_resource {
    target = aws_iam_openid_connect_provider.github
    values = { arn = "arn:aws-us-gov:iam::123456789012:oidc-provider/token.actions.githubusercontent.com" }
  }

  # 論理名を公開入力の上限（24件・20文字）で、management_account_id も渡して測る（決定17・21）。測る policy と頁と boundary と、
  # 長さに効く文が在ることを先に見る。どれかが欠けると、長さの assert は短い文書で通る。
  assert {
    condition = (
      length(aws_iam_policy.image_registry) == 1 && length(aws_iam_policy.image_registry_read) == 1 && length(aws_iam_policy.manage_2) == 1 && length(aws_iam_policy.boundary_read) == 1 &&
      keys(aws_iam_policy.image_registry_roles) == ["roles", "roles-2", "roles-3"] &&
      keys(aws_iam_policy.boundary) == concat(["image-registry"], [for i in range(24) : format("image-registry-repository-name-%04d", i)], ["ops-notification"]) &&
      keys(aws_iam_policy.service_boundary) == ["backend", "plan", "resource", "unlock"] && keys(aws_iam_role_policy.service) == ["backend", "plan", "resource", "unlock"] &&
      [for st in jsondecode(aws_iam_policy.workload_read_2.policy).Statement : st if try(st.Sid, "") == "ReadAccountIdsParameterForWorkload"] == [{ Sid = "ReadAccountIdsParameterForWorkload", Effect = "Allow", Action = "ssm:GetParameter", Resource = "arn:aws-us-gov:ssm:us-isof-south-1:000000000031:parameter/abcdefghijklmnopqrstuvwxyz01234567/organization-baseline/account-ids" }]
    )
    error_message = "論理名の上限の境界の run で、image-registry の policy・頁・boundary か、払い出しの boundary と inline policy か、共有の account-ids の parameter の読みが揃っていません。"
  }

  # 論理名ごとの repository と push の role の完全な ARN が、24件すべて文に並ぶ。
  assert {
    condition = [
      one([for st in jsondecode(aws_iam_policy.image_registry[0].policy).Statement : st.Resource if st.Sid == "ManageRepositories"]),
      one([for st in jsondecode(aws_iam_policy.image_registry_read[0].policy).Statement : st.Resource if st.Sid == "ReadRepositories"]),
      one([for st in jsondecode(aws_iam_policy.workload_3.policy).Statement : st.Resource if try(st.Sid, "") == "ListImageRegistryRoleInstanceProfiles"]),
      one([for st in jsondecode(aws_iam_policy.workload_read_2.policy).Statement : st.Resource if try(st.Sid, "") == "ReadImageRegistryRoles"]),
    ] == [[for i in range(24) : format("arn:aws-us-gov:ecr:us-isof-south-1:123456789012:repository/abcdefghijklmnopqrstuvwxyz01234567-sandbox/repository-name-%04d", i)], [for i in range(24) : format("arn:aws-us-gov:ecr:us-isof-south-1:123456789012:repository/abcdefghijklmnopqrstuvwxyz01234567-sandbox/repository-name-%04d", i)], [for i in range(24) : format("arn:aws-us-gov:iam::123456789012:role/abcdefghijklmnopqrstuvwxyz01234567-sandbox-ecr-publish-repository-name-%04d", i)], [for i in range(24) : format("arn:aws-us-gov:iam::123456789012:role/abcdefghijklmnopqrstuvwxyz01234567-sandbox-ecr-publish-repository-name-%04d", i)]]
    error_message = "論理名の上限の境界で、repository の管理と読み取りか、push の role の instance profile の一覧と読み取りの Resource が、24件の完全な ARN になっていません。"
  }

  # 長さを測る policy の集合は conftest/plan/decl.json の deployment_identity.customer_managed_policies と一致し、どれも 5,529 文字
  # （6,144 文字の 90%）以下、払い出しの資源の role の boundary だけ 6,000 文字以下（決定21）。
  assert {
    condition = alltrue([for m in [{
      audit_evidence        = [for x in aws_iam_policy.audit_evidence : { name = x.name, length = length(x.policy), limit = 5529 }]
      audit_evidence_2      = [for x in aws_iam_policy.audit_evidence_2 : { name = x.name, length = length(x.policy), limit = 5529 }]
      audit_evidence_read   = [for x in aws_iam_policy.audit_evidence_read : { name = x.name, length = length(x.policy), limit = 5529 }]
      audit_evidence_read_2 = [for x in aws_iam_policy.audit_evidence_read_2 : { name = x.name, length = length(x.policy), limit = 5529 }]
      boundary              = [for k, x in aws_iam_policy.boundary : { name = x.name, length = length(x.policy), limit = 5529 }]
      boundary_read         = [for x in aws_iam_policy.boundary_read : { name = x.name, length = length(x.policy), limit = 5529 }]
      governance            = [for x in aws_iam_policy.governance : { name = x.name, length = length(x.policy), limit = 5529 }]
      governance_2          = [for x in aws_iam_policy.governance_2 : { name = x.name, length = length(x.policy), limit = 5529 }]
      governance_3          = [for x in aws_iam_policy.governance_3 : { name = x.name, length = length(x.policy), limit = 5529 }]
      governance_4          = [for x in aws_iam_policy.governance_4 : { name = x.name, length = length(x.policy), limit = 5529 }]
      governance_5          = [for x in aws_iam_policy.governance_5 : { name = x.name, length = length(x.policy), limit = 5529 }]
      governance_6          = [for x in aws_iam_policy.governance_6 : { name = x.name, length = length(x.policy), limit = 5529 }]
      governance_read       = [for x in aws_iam_policy.governance_read : { name = x.name, length = length(x.policy), limit = 5529 }]
      governance_read_2     = [for x in aws_iam_policy.governance_read_2 : { name = x.name, length = length(x.policy), limit = 5529 }]
      governance_read_3     = [for x in aws_iam_policy.governance_read_3 : { name = x.name, length = length(x.policy), limit = 5529 }]
      image_registry        = [for x in aws_iam_policy.image_registry : { name = x.name, length = length(x.policy), limit = 5529 }]
      image_registry_read   = [for x in aws_iam_policy.image_registry_read : { name = x.name, length = length(x.policy), limit = 5529 }]
      image_registry_roles  = [for k, x in aws_iam_policy.image_registry_roles : { name = x.name, length = length(x.policy), limit = 5529 }]
      integration_boundary  = [for x in aws_iam_policy.integration_boundary : { name = x.name, length = length(x.policy), limit = 5529 }]
      manage                = [{ name = aws_iam_policy.manage.name, length = length(aws_iam_policy.manage.policy), limit = 5529 }]
      manage_2              = [for x in aws_iam_policy.manage_2 : { name = x.name, length = length(x.policy), limit = 5529 }]
      manage_3              = [for x in aws_iam_policy.manage_3 : { name = x.name, length = length(x.policy), limit = 5529 }]
      members               = [for x in aws_iam_policy.members : { name = x.name, length = length(x.policy), limit = 5529 }]
      replica               = [for k, x in aws_iam_policy.replica : { name = x.name, length = length(x.policy), limit = 5529 }]
      security_tooling      = [for x in aws_iam_policy.security_tooling : { name = x.name, length = length(x.policy), limit = 5529 }]
      security_tooling_read = [for x in aws_iam_policy.security_tooling_read : { name = x.name, length = length(x.policy), limit = 5529 }]
      service_boundary      = [for k, x in aws_iam_policy.service_boundary : { name = x.name, length = length(x.policy), limit = k == "resource" ? 6000 : 5529 }]
      service_manage        = [for x in aws_iam_policy.service_manage : { name = x.name, length = length(x.policy), limit = 5529 }]
      service_read          = [for x in aws_iam_policy.service_read : { name = x.name, length = length(x.policy), limit = 5529 }]
      workload              = [{ name = aws_iam_policy.workload.name, length = length(aws_iam_policy.workload.policy), limit = 5529 }]
      workload_2            = [{ name = aws_iam_policy.workload_2.name, length = length(aws_iam_policy.workload_2.policy), limit = 5529 }]
      workload_3            = [{ name = aws_iam_policy.workload_3.name, length = length(aws_iam_policy.workload_3.policy), limit = 5529 }]
      workload_read         = [{ name = aws_iam_policy.workload_read.name, length = length(aws_iam_policy.workload_read.policy), limit = 5529 }]
      workload_read_2       = [{ name = aws_iam_policy.workload_read_2.name, length = length(aws_iam_policy.workload_read_2.policy), limit = 5529 }]
      }] :
      toset(keys(m)) == toset([for a in jsondecode(file("../../../../conftest/plan/decl.json")).policy_plan.deployment_identity.customer_managed_policies : trimprefix(a, "module.deployment_identity.module.github_oidc.aws_iam_policy.")]) && alltrue([for x in flatten(values(m)) : x.length <= x.limit])
    ])
    error_message = "論理名の上限の境界で、長さを測る policy の集合が conftest/plan/decl.json の deployment_identity.customer_managed_policies と違うか、customer managed policy が 5,529 文字（払い出しの資源の role の boundary は 6,000 文字）を超えています。"
  }

  # inline policy は role ごとに 9,216 文字（10,240 文字の 90%）以下（決定21）。
  assert {
    condition     = alltrue([for x in concat([for k, x in aws_iam_role_policy.this : { name = k, length = length(x.policy) }], [{ name = "apply_identity", length = length(aws_iam_role_policy.apply_identity.policy) }], [for k, x in aws_iam_role_policy.service : { name = format("service-%s", k), length = length(x.policy) }]) : x.length <= 9216])
    error_message = "論理名の上限の境界で、role の inline policy のどれかが 9,216 文字（10,240 文字の 90%）を超えています。"
  }

  # apply の role は頁を含めて10枚、plan の role は5枚、apply-identity の role は manage-3 を含めて6枚（決定17・21）。
  assert {
    condition     = [for k in ["apply", "plan", "apply_identity"] : length(aws_iam_role_policy_attachments_exclusive.this[k].policy_arns)] == [10, 5, 6]
    error_message = "論理名の上限の境界で、apply・plan・apply-identity の role に付く managed policy の数が 10・5・6 ではありません。"
  }
}

run "policy_length_image_registry_aws" {
  command   = apply
  state_key = "policy_length_image_registry_aws"

  # 払い出しの token は公開入力の上限の20文字で測る（短い token では資源の role の boundary の超過を見逃す）。
  assert {
    condition     = length(var.service.registry_project) == 20
    error_message = "容量の境界の入力の service.registry_project が、上限の20文字ではありません。"
  }

  assert {
    condition     = length(aws_iam_policy.image_registry) == 1 && length(aws_iam_policy.image_registry_read) == 1 && keys(aws_iam_policy.boundary) == concat(["image-registry"], [for k in sort(var.image_registry_repositories) : "image-registry-${k}"], ["ops-notification"])
    error_message = "境界の入力の env で、image-registry の2つの policy か、払い出し専用の boundary と論理名ごとの boundary がありません。"
  }

  variables {
    organization = {
      id                       = "o-exampleorg"
      root_arn                 = "arn:aws:organizations::123456789012:root/o-exampleorg/r-ab12"
      management_account_arn   = "arn:aws:organizations::123456789012:account/o-exampleorg/123456789012"
      member_account_arns      = {}
      organizational_unit_arns = {}
      policy_arns              = {}
      policy_types             = []
    }
    log_archive_account_id       = format("%012d", 21)
    env                          = "sandbox"
    image_registry_repositories  = ["app"]
    provision_service            = true
    service                      = { github = { owner = "acme", owner_id = "182787471", repository = "service", repository_id = "1494671082" }, bucket_names = { state = format("%063d", 21), plan = format("%063d", 22), apply = format("%063d", 23) }, key_alias_names = { state = format("alias/%0250d", 31), output = format("alias/%0250d", 32) }, contract_version = "1", state_keys = ["service/terraform.tfstate"], registry_project = "acmesvcabcdefghijklm" }
    service_state_key_arn        = "arn:aws:kms:ap-northeast-1:123456789012:key/1234abcd-12ab-34cd-56ef-1234567890ab"
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
    name_prefix                  = "abcdefghijklmnopqrstuvwxyz01234567-sandbox"
    state_bucket_arn             = format("arn:aws:s3:::%063d", 1)
    state_key_arn                = "arn:aws:kms:ap-southeast-2:123456789012:key/1234abcd-12ab-34cd-56ef-1234567890ab"
    output_key_arn               = "arn:aws:kms:ap-southeast-2:123456789012:key/5678abcd-12ab-34cd-56ef-1234567890ab"
    plan_output_bucket_arn       = format("arn:aws:s3:::%063d", 2)
    apply_output_bucket_arn      = format("arn:aws:s3:::%063d", 3)
    break_glass_arns             = [for i in range(4) : format("arn:aws:iam::123456789012:group/break-glass/%0128d", i)]
  }

  override_data {
    target = data.aws_partition.current
    values = { partition = "aws" }
  }
  override_data {
    target = data.aws_region.current
    values = { region = "ap-southeast-2" }
  }
  override_resource {
    target = aws_iam_openid_connect_provider.github
    values = { arn = "arn:aws:iam::123456789012:oidc-provider/token.actions.githubusercontent.com" }
  }

  assert {
    condition = (
      data.aws_partition.current.partition == "aws"
    )
    error_message = "境界の入力の partition が aws ではありません。"
  }

  assert {
    condition = (
      contains(var.aws_partitions["aws"], data.aws_region.current.region) &&
      length(data.aws_region.current.region) == max([for r in var.aws_partitions["aws"] : length(r)]...)
    )
    error_message = "境界の入力の region が、aws の partition の中で最も長いものになっていません。"
  }

  assert {
    condition = alltrue([
      for a in [var.state_bucket_arn, var.plan_output_bucket_arn, var.apply_output_bucket_arn, aws_iam_openid_connect_provider.github.arn] :
      startswith(a, "arn:${data.aws_partition.current.partition}:")
    ])
    error_message = "境界の入力の Bucket か OIDC provider の ARN が、境界の partition のものになっていません。"
  }

  assert {
    condition = alltrue([
      for a in [var.state_bucket_arn, var.plan_output_bucket_arn, var.apply_output_bucket_arn] :
      length(trimprefix(a, "arn:${data.aws_partition.current.partition}:s3:::")) == 63
    ])
    error_message = "境界の入力の長さが、Bucket 名の 63 文字になっていません。"
  }

  assert {
    condition = (
      length(var.break_glass_arns) == 4 &&
      alltrue([for a in var.break_glass_arns : strcontains(a, ":group/") && length(element(split("/", a), 2)) == 128])
    )
    error_message = "境界の入力の break-glass が、名前が上限の group 4つになっていません。"
  }

  assert {
    condition     = length(aws_iam_role.this["integration_config"].name) == 64 && alltrue([for r in values(aws_iam_role.this) : length(r.name) <= 64])
    error_message = "境界の入力で、sandbox の最も長い role 名（Config の検証の role）が IAM の上限の 64 文字になっていません。"
  }

  assert {
    condition     = alltrue(concat([for a in flatten([for s in concat(jsondecode(aws_iam_policy.manage.policy).Statement, jsondecode(aws_iam_role_policy.apply_identity.policy).Statement) : s.Condition.ArnEquals["iam:PolicyARN"] if contains(["AttachApplyWorkloadPolicy", "AttachPlanReadPolicy", "AttachApplyIdentityPolicies"], try(s.Sid, ""))]) : length(element(split("/", a), 1)) <= 128], [for p in values(aws_iam_policy.boundary) : length(p.name) <= 128]))
    error_message = "境界の入力で、CI の customer managed policy の名前が IAM の上限の 128 文字を超えています。"
  }

  assert {
    condition     = length(aws_iam_role_policy.this) == 10
    error_message = "sandbox の apply-identity 以外の role（検証と掃除の role と Config の検証の role と ops-migrate の3つの role を含む）の inline policy の数が10ではありません。測る policy を見直してください。"
  }

  assert {
    condition     = alltrue([for p in values(aws_iam_role_policy.this) : length(p.policy) <= 10240])
    error_message = "inline policy が 10,240 文字を超えている role があります: ${join(", ", [for k, p in aws_iam_role_policy.this : k if length(p.policy) > 10240])}"
  }

  assert {
    condition     = length(aws_iam_role_policy.apply_identity.policy) <= 10240
    error_message = "apply-identity の role の inline policy が 10,240 文字を超えています。"
  }

  assert {
    condition     = length(aws_iam_policy.boundary) == 3 && length(aws_iam_policy.workload.policy) <= 6144 && length(aws_iam_policy.workload_read.policy) <= 6144 && length(aws_iam_policy.workload_2.policy) <= 6144 && length(aws_iam_policy.workload_read_2.policy) <= 6144 && length(aws_iam_policy.workload_3.policy) <= 6144
    error_message = "apply の role の workload の policy が 6,144 文字を超えているか、boundary の数が3（共有と ops-notification と論理名 app）ではありません。測る policy を見直してください。"
  }

  assert {
    condition     = alltrue([for p in concat([aws_iam_policy.workload, aws_iam_policy.workload_2, aws_iam_policy.workload_read, aws_iam_policy.workload_read_2], aws_iam_policy.governance_3, aws_iam_policy.governance_5, aws_iam_policy.members) : length(p.policy) <= 5529])
    error_message = "apply の role の workload・workload-2・workload-read・workload-read-2 か、apply-identity の role の governance-3・governance-5・members の policy が 5,529 文字（6,144 文字の 90%）を超えています（決定21。同じ role の同じ役割の policy へ完結した文を移してください）: ${join(", ", [for p in concat([aws_iam_policy.workload, aws_iam_policy.workload_2, aws_iam_policy.workload_read, aws_iam_policy.workload_read_2], aws_iam_policy.governance_3, aws_iam_policy.governance_5, aws_iam_policy.members) : "${p.name}=${length(p.policy)}" if length(p.policy) > 5529])}"
  }

  assert {
    condition     = keys(aws_iam_policy.boundary) == concat(["image-registry"], [for k in sort(var.image_registry_repositories) : "image-registry-${k}"], ["ops-notification"]) && alltrue([for p in values(aws_iam_policy.boundary) : length(p.policy) <= 5529])
    error_message = "boundary が無いか、上限の 90%（5,529 文字。deployment-identity/ADR-0201 決定21）を超えています: env=${var.env} partition=${data.aws_partition.current.partition} ${join(", ", [for k, p in aws_iam_policy.boundary : "${k}=${length(p.policy)}"])}"
  }

  assert {
    condition     = one([for st in jsondecode(aws_iam_policy.boundary["ops-notification"].policy).Statement : st.Resource if(st.Effect == "Allow" && try(st.Action, "") == "sns:Publish")]) == ["arn:aws:sns:ap-southeast-2:123456789012:abcdefghijklmnopqrstuvwxyz01234567-sandbox-ops-notification", "arn:aws:sns:us-east-1:123456789012:abcdefghijklmnopqrstuvwxyz01234567-sandbox-ops-notification-us-east-1"]
    error_message = "aws の partition の境界の入力で、us-east-1 の ARN が足されていません。"
  }

  assert {
    condition = (
      length(one([for st in jsondecode(aws_iam_policy.workload_read.policy).Statement : st.Resource if st.Sid == "ReadWorkloadTopics"])) == 2 &&
      length(one([for st in jsondecode(aws_iam_policy.workload.policy).Statement : st.Resource if st.Sid == "ManageWorkloadSchedules"])) == 4 &&
      one([for st in jsondecode(aws_iam_policy.boundary["ops-notification"].policy).Statement : [st.Resource, st.Condition.StringEquals["kms:ViaService"]] if(st.Effect == "Allow" && can(st.Condition.StringEquals["kms:ViaService"]) && try(st.Action, null) == ["kms:Decrypt", "kms:GenerateDataKey"] && alltrue([for v in st.Condition.StringEquals["kms:ViaService"] : startswith(v, "sns.")]))]) == [
        [for r in [data.aws_region.current.region, "us-east-1"] : "arn:${data.aws_partition.current.partition}:kms:${r}:${data.aws_caller_identity.current.account_id}:key/*"],
        ["sns.${data.aws_region.current.region}.amazonaws.com", "sns.us-east-1.amazonaws.com"],
      ]
    )
    error_message = "aws の partition の境界の入力で、workload の2つの policy と boundary が2つの region の形になっていません。"
  }

  assert {
    condition = alltrue([
      for m in [{
        governance            = aws_iam_policy.governance
        governance_2          = aws_iam_policy.governance_2
        governance_5          = aws_iam_policy.governance_5
        governance_6          = aws_iam_policy.governance_6
        governance_read       = aws_iam_policy.governance_read
        governance_3          = aws_iam_policy.governance_3
        governance_4          = aws_iam_policy.governance_4
        governance_read_2     = aws_iam_policy.governance_read_2
        governance_read_3     = aws_iam_policy.governance_read_3
        members               = aws_iam_policy.members
        manage                = [aws_iam_policy.manage]
        workload              = [aws_iam_policy.workload]
        workload_read         = [aws_iam_policy.workload_read]
        workload_2            = [aws_iam_policy.workload_2]
        workload_read_2       = [aws_iam_policy.workload_read_2]
        workload_3            = [aws_iam_policy.workload_3]
        security_tooling      = aws_iam_policy.security_tooling
        security_tooling_read = aws_iam_policy.security_tooling_read
        audit_evidence        = aws_iam_policy.audit_evidence
        audit_evidence_read   = aws_iam_policy.audit_evidence_read
        audit_evidence_2      = aws_iam_policy.audit_evidence_2
        audit_evidence_read_2 = aws_iam_policy.audit_evidence_read_2
        image_registry        = aws_iam_policy.image_registry
        image_registry_read   = aws_iam_policy.image_registry_read
        image_registry_roles  = values(aws_iam_policy.image_registry_roles)
        manage_2              = aws_iam_policy.manage_2
        manage_3              = aws_iam_policy.manage_3
        boundary_read         = aws_iam_policy.boundary_read
        service_read          = aws_iam_policy.service_read
        service_manage        = aws_iam_policy.service_manage
        service_boundary      = values(aws_iam_policy.service_boundary)
        boundary              = values(aws_iam_policy.boundary)
        integration_boundary  = aws_iam_policy.integration_boundary
        replica               = values(aws_iam_policy.replica)
      }] :
      length(jsondecode(file("../../../../conftest/plan/decl.json")).policy_plan.deployment_identity.customer_managed_policies) == length(toset(jsondecode(file("../../../../conftest/plan/decl.json")).policy_plan.deployment_identity.customer_managed_policies)) &&
      toset(keys(m)) == toset([for a in jsondecode(file("../../../../conftest/plan/decl.json")).policy_plan.deployment_identity.customer_managed_policies : trimprefix(a, "module.deployment_identity.module.github_oidc.aws_iam_policy.")]) &&
      alltrue([for p in flatten(values(m)) : length(p.policy) <= (endswith(p.name, "-ci-service-resource-boundary") ? 6000 : 5529)])
    ])
    error_message = "customer managed policy が決定21 の長さ（5,529 文字。払い出しの資源の role の boundary は 6,000 文字）を超えているか、長さを測る policy の集合が conftest/plan/decl.json の deployment_identity.customer_managed_policies と一致していないか、宣言に重複があります。"
  }

  assert {
    condition = [for p in [
      aws_iam_role_policy.apply_identity.policy,
      aws_iam_policy.manage.policy,
      aws_iam_policy.workload_read.policy,
      ] : [for s in jsondecode(p).Statement : s.Sid if contains(["ReadChatbotServiceLinkedRole", "CreateChatbotServiceLinkedRole", "UpdateChatbotServiceLinkedRole"], s.Sid)]
    ] == [["ReadChatbotServiceLinkedRole"], ["CreateChatbotServiceLinkedRole", "UpdateChatbotServiceLinkedRole"], ["ReadChatbotServiceLinkedRole"]]
    error_message = "aws の partition の境界の入力で、長さを測る plan・apply-identity の inline policy、manage、workload の読み取りの policy に、aws でだけ置く Chatbot の service-linked role の文が入っていません。"
  }

  # サービス基盤の CI の role の inline policy（role ごとの inline の上限 10,240 文字）と 役割ごとの CI の boundary（それぞれ 6,144 文字）を、入力の境界で
  # 上限の 90% に収める（deployment-identity/ADR-0201 決定21、ADR-0003 決定3-5）。
  assert {
    condition     = length(aws_iam_role_policy.service) == 4 && alltrue([for p in values(aws_iam_role_policy.service) : length(p.policy) <= 9216]) && length(aws_iam_policy.service_boundary) == 4 && alltrue([for k, p in aws_iam_policy.service_boundary : length(p.policy) <= (k == "resource" ? 6000 : 5529)])
    error_message = "サービス基盤の CI の inline policy か boundary が無いか、上限の 90%（資源の boundary は 6,000 文字）を超えています: partition=${data.aws_partition.current.partition} ${join(", ", concat([for k, p in aws_iam_role_policy.service : "${k}=${length(p.policy)}"], [for k, p in aws_iam_policy.service_boundary : "${k}-boundary=${length(p.policy)}"]))}"
  }

  # 付与の文を manage の policy に移した後の、sandbox の境界の入力での余り（決定21 の見直し値）。
  assert {
    condition     = length(aws_iam_role_policy.apply_identity.policy) <= 9216 && length(aws_iam_policy.manage.policy) <= 5529
    error_message = "境界の入力で、sandbox の apply-identity の inline policy が 9,216 文字か manage の policy が 5,529 文字（決定21 の 90%）を超えています: inline=${length(aws_iam_role_policy.apply_identity.policy)} manage=${length(aws_iam_policy.manage.policy)}"
  }

  # inline policy は role ごとに 9,216 文字（10,240 文字の 90%）以下（決定21）。
  assert {
    condition     = alltrue([for x in concat([for k, x in aws_iam_role_policy.this : { name = k, length = length(x.policy) }], [{ name = "apply_identity", length = length(aws_iam_role_policy.apply_identity.policy) }], [for k, x in aws_iam_role_policy.service : { name = format("service-%s", k), length = length(x.policy) }]) : x.length <= 9216])
    error_message = "境界の入力で、role の inline policy のどれかが 9,216 文字（10,240 文字の 90%）を超えています。"
  }
}

run "policy_length_image_registry_aws_max" {
  command   = apply
  state_key = "policy_length_image_registry_aws_max"

  variables {
    organization = {
      id                       = "o-exampleorg"
      root_arn                 = "arn:aws:organizations::123456789012:root/o-exampleorg/r-ab12"
      management_account_arn   = "arn:aws:organizations::123456789012:account/o-exampleorg/123456789012"
      member_account_arns      = {}
      organizational_unit_arns = {}
      policy_arns              = {}
      policy_types             = []
    }
    log_archive_account_id = format("%012d", 21)
    env                    = "sandbox"
    # 論理名は公開入力の上限の24件・20文字とする（決定17）。
    image_registry_repositories  = [for i in range(24) : format("repository-name-%04d", i)]
    management_account_id        = format("%012d", 31)
    provision_service            = true
    service                      = { github = { owner = "acme", owner_id = "182787471", repository = "service", repository_id = "1494671082" }, bucket_names = { state = format("%063d", 21), plan = format("%063d", 22), apply = format("%063d", 23) }, key_alias_names = { state = format("alias/%0250d", 31), output = format("alias/%0250d", 32) }, contract_version = "1", state_keys = ["service/terraform.tfstate"], registry_project = "acmesvcabcdefghijklm" }
    service_state_key_arn        = "arn:aws:kms:ap-northeast-1:123456789012:key/1234abcd-12ab-34cd-56ef-1234567890ab"
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
    name_prefix                  = "abcdefghijklmnopqrstuvwxyz01234567-sandbox"
    state_bucket_arn             = format("arn:aws:s3:::%063d", 1)
    state_key_arn                = "arn:aws:kms:ap-southeast-2:123456789012:key/1234abcd-12ab-34cd-56ef-1234567890ab"
    output_key_arn               = "arn:aws:kms:ap-southeast-2:123456789012:key/5678abcd-12ab-34cd-56ef-1234567890ab"
    plan_output_bucket_arn       = format("arn:aws:s3:::%063d", 2)
    apply_output_bucket_arn      = format("arn:aws:s3:::%063d", 3)
    break_glass_arns             = [for i in range(4) : format("arn:aws:iam::123456789012:group/break-glass/%0128d", i)]
  }

  override_data {
    target = data.aws_partition.current
    values = { partition = "aws" }
  }
  override_data {
    target = data.aws_region.current
    values = { region = "ap-southeast-2" }
  }
  override_resource {
    target = aws_iam_openid_connect_provider.github
    values = { arn = "arn:aws:iam::123456789012:oidc-provider/token.actions.githubusercontent.com" }
  }

  # 論理名を公開入力の上限（24件・20文字）で、management_account_id も渡して測る（決定17・21）。測る policy と頁と boundary と、
  # 長さに効く文が在ることを先に見る。どれかが欠けると、長さの assert は短い文書で通る。
  assert {
    condition = (
      length(aws_iam_policy.image_registry) == 1 && length(aws_iam_policy.image_registry_read) == 1 && length(aws_iam_policy.manage_2) == 1 && length(aws_iam_policy.boundary_read) == 1 &&
      keys(aws_iam_policy.image_registry_roles) == ["roles", "roles-2", "roles-3"] &&
      keys(aws_iam_policy.boundary) == concat(["image-registry"], [for i in range(24) : format("image-registry-repository-name-%04d", i)], ["ops-notification"]) &&
      keys(aws_iam_policy.service_boundary) == ["backend", "plan", "resource", "unlock"] && keys(aws_iam_role_policy.service) == ["backend", "plan", "resource", "unlock"] &&
      [for st in jsondecode(aws_iam_policy.workload_read_2.policy).Statement : st if try(st.Sid, "") == "ReadAccountIdsParameterForWorkload"] == [{ Sid = "ReadAccountIdsParameterForWorkload", Effect = "Allow", Action = "ssm:GetParameter", Resource = "arn:aws:ssm:ap-southeast-2:000000000031:parameter/abcdefghijklmnopqrstuvwxyz01234567/organization-baseline/account-ids" }]
    )
    error_message = "論理名の上限の境界の run で、image-registry の policy・頁・boundary か、払い出しの boundary と inline policy か、共有の account-ids の parameter の読みが揃っていません。"
  }

  # 論理名ごとの repository と push の role の完全な ARN が、24件すべて文に並ぶ。
  assert {
    condition = [
      one([for st in jsondecode(aws_iam_policy.image_registry[0].policy).Statement : st.Resource if st.Sid == "ManageRepositories"]),
      one([for st in jsondecode(aws_iam_policy.image_registry_read[0].policy).Statement : st.Resource if st.Sid == "ReadRepositories"]),
      one([for st in jsondecode(aws_iam_policy.workload_3.policy).Statement : st.Resource if try(st.Sid, "") == "ListImageRegistryRoleInstanceProfiles"]),
      one([for st in jsondecode(aws_iam_policy.workload_read_2.policy).Statement : st.Resource if try(st.Sid, "") == "ReadImageRegistryRoles"]),
    ] == [[for i in range(24) : format("arn:aws:ecr:ap-southeast-2:123456789012:repository/abcdefghijklmnopqrstuvwxyz01234567-sandbox/repository-name-%04d", i)], [for i in range(24) : format("arn:aws:ecr:ap-southeast-2:123456789012:repository/abcdefghijklmnopqrstuvwxyz01234567-sandbox/repository-name-%04d", i)], [for i in range(24) : format("arn:aws:iam::123456789012:role/abcdefghijklmnopqrstuvwxyz01234567-sandbox-ecr-publish-repository-name-%04d", i)], [for i in range(24) : format("arn:aws:iam::123456789012:role/abcdefghijklmnopqrstuvwxyz01234567-sandbox-ecr-publish-repository-name-%04d", i)]]
    error_message = "論理名の上限の境界で、repository の管理と読み取りか、push の role の instance profile の一覧と読み取りの Resource が、24件の完全な ARN になっていません。"
  }

  # 長さを測る policy の集合は conftest/plan/decl.json の deployment_identity.customer_managed_policies と一致し、どれも 5,529 文字
  # （6,144 文字の 90%）以下、払い出しの資源の role の boundary だけ 6,000 文字以下（決定21）。
  assert {
    condition = alltrue([for m in [{
      audit_evidence        = [for x in aws_iam_policy.audit_evidence : { name = x.name, length = length(x.policy), limit = 5529 }]
      audit_evidence_2      = [for x in aws_iam_policy.audit_evidence_2 : { name = x.name, length = length(x.policy), limit = 5529 }]
      audit_evidence_read   = [for x in aws_iam_policy.audit_evidence_read : { name = x.name, length = length(x.policy), limit = 5529 }]
      audit_evidence_read_2 = [for x in aws_iam_policy.audit_evidence_read_2 : { name = x.name, length = length(x.policy), limit = 5529 }]
      boundary              = [for k, x in aws_iam_policy.boundary : { name = x.name, length = length(x.policy), limit = 5529 }]
      boundary_read         = [for x in aws_iam_policy.boundary_read : { name = x.name, length = length(x.policy), limit = 5529 }]
      governance            = [for x in aws_iam_policy.governance : { name = x.name, length = length(x.policy), limit = 5529 }]
      governance_2          = [for x in aws_iam_policy.governance_2 : { name = x.name, length = length(x.policy), limit = 5529 }]
      governance_3          = [for x in aws_iam_policy.governance_3 : { name = x.name, length = length(x.policy), limit = 5529 }]
      governance_4          = [for x in aws_iam_policy.governance_4 : { name = x.name, length = length(x.policy), limit = 5529 }]
      governance_5          = [for x in aws_iam_policy.governance_5 : { name = x.name, length = length(x.policy), limit = 5529 }]
      governance_6          = [for x in aws_iam_policy.governance_6 : { name = x.name, length = length(x.policy), limit = 5529 }]
      governance_read       = [for x in aws_iam_policy.governance_read : { name = x.name, length = length(x.policy), limit = 5529 }]
      governance_read_2     = [for x in aws_iam_policy.governance_read_2 : { name = x.name, length = length(x.policy), limit = 5529 }]
      governance_read_3     = [for x in aws_iam_policy.governance_read_3 : { name = x.name, length = length(x.policy), limit = 5529 }]
      image_registry        = [for x in aws_iam_policy.image_registry : { name = x.name, length = length(x.policy), limit = 5529 }]
      image_registry_read   = [for x in aws_iam_policy.image_registry_read : { name = x.name, length = length(x.policy), limit = 5529 }]
      image_registry_roles  = [for k, x in aws_iam_policy.image_registry_roles : { name = x.name, length = length(x.policy), limit = 5529 }]
      integration_boundary  = [for x in aws_iam_policy.integration_boundary : { name = x.name, length = length(x.policy), limit = 5529 }]
      manage                = [{ name = aws_iam_policy.manage.name, length = length(aws_iam_policy.manage.policy), limit = 5529 }]
      manage_2              = [for x in aws_iam_policy.manage_2 : { name = x.name, length = length(x.policy), limit = 5529 }]
      manage_3              = [for x in aws_iam_policy.manage_3 : { name = x.name, length = length(x.policy), limit = 5529 }]
      members               = [for x in aws_iam_policy.members : { name = x.name, length = length(x.policy), limit = 5529 }]
      replica               = [for k, x in aws_iam_policy.replica : { name = x.name, length = length(x.policy), limit = 5529 }]
      security_tooling      = [for x in aws_iam_policy.security_tooling : { name = x.name, length = length(x.policy), limit = 5529 }]
      security_tooling_read = [for x in aws_iam_policy.security_tooling_read : { name = x.name, length = length(x.policy), limit = 5529 }]
      service_boundary      = [for k, x in aws_iam_policy.service_boundary : { name = x.name, length = length(x.policy), limit = k == "resource" ? 6000 : 5529 }]
      service_manage        = [for x in aws_iam_policy.service_manage : { name = x.name, length = length(x.policy), limit = 5529 }]
      service_read          = [for x in aws_iam_policy.service_read : { name = x.name, length = length(x.policy), limit = 5529 }]
      workload              = [{ name = aws_iam_policy.workload.name, length = length(aws_iam_policy.workload.policy), limit = 5529 }]
      workload_2            = [{ name = aws_iam_policy.workload_2.name, length = length(aws_iam_policy.workload_2.policy), limit = 5529 }]
      workload_3            = [{ name = aws_iam_policy.workload_3.name, length = length(aws_iam_policy.workload_3.policy), limit = 5529 }]
      workload_read         = [{ name = aws_iam_policy.workload_read.name, length = length(aws_iam_policy.workload_read.policy), limit = 5529 }]
      workload_read_2       = [{ name = aws_iam_policy.workload_read_2.name, length = length(aws_iam_policy.workload_read_2.policy), limit = 5529 }]
      }] :
      toset(keys(m)) == toset([for a in jsondecode(file("../../../../conftest/plan/decl.json")).policy_plan.deployment_identity.customer_managed_policies : trimprefix(a, "module.deployment_identity.module.github_oidc.aws_iam_policy.")]) && alltrue([for x in flatten(values(m)) : x.length <= x.limit])
    ])
    error_message = "論理名の上限の境界で、長さを測る policy の集合が conftest/plan/decl.json の deployment_identity.customer_managed_policies と違うか、customer managed policy が 5,529 文字（払い出しの資源の role の boundary は 6,000 文字）を超えています。"
  }

  # inline policy は role ごとに 9,216 文字（10,240 文字の 90%）以下（決定21）。
  assert {
    condition     = alltrue([for x in concat([for k, x in aws_iam_role_policy.this : { name = k, length = length(x.policy) }], [{ name = "apply_identity", length = length(aws_iam_role_policy.apply_identity.policy) }], [for k, x in aws_iam_role_policy.service : { name = format("service-%s", k), length = length(x.policy) }]) : x.length <= 9216])
    error_message = "論理名の上限の境界で、role の inline policy のどれかが 9,216 文字（10,240 文字の 90%）を超えています。"
  }

  # apply の role は頁を含めて10枚、plan の role は5枚、apply-identity の role は manage-3 を含めて6枚（決定17・21）。
  assert {
    condition     = [for k in ["apply", "plan", "apply_identity"] : length(aws_iam_role_policy_attachments_exclusive.this[k].policy_arns)] == [10, 5, 6]
    error_message = "論理名の上限の境界で、apply・plan・apply-identity の role に付く managed policy の数が 10・5・6 ではありません。"
  }
}

run "role_arns_follow_data_sources" {
  command = apply

  variables {
    organization = {
      id                       = "o-exampleorg"
      root_arn                 = "arn:aws-us-gov:organizations::210987654321:root/o-exampleorg/r-ab12"
      management_account_arn   = "arn:aws-us-gov:organizations::210987654321:account/o-exampleorg/210987654321"
      member_account_arns      = {}
      organizational_unit_arns = {}
      policy_arns              = {}
      policy_types             = []
    }
    name_prefix            = "t4bp-dev"
    log_archive_account_id = "222222222222"
    state_key_arn          = "arn:aws-us-gov:kms:us-gov-west-1:210987654321:key/abcdef01-2345-6789-abcd-ef0123456789"
    output_key_arn         = "arn:aws-us-gov:kms:us-gov-west-1:210987654321:key/5678abcd-2345-6789-abcd-ef0123456789"
    break_glass_arns = [
      "arn:aws-us-gov:iam::210987654321:user/break-glass/break-glass-1",
      "arn:aws-us-gov:iam::210987654321:user/break-glass/break-glass-2",
      "arn:aws-us-gov:iam::210987654321:group/break-glass/break-glass",
      "arn:aws-us-gov:iam::210987654321:role/break-glass/tabp-break-glass",
    ]
  }

  override_data {
    target = data.aws_partition.current
    values = { partition = "aws-us-gov" }
  }
  override_data {
    target = data.aws_region.current
    values = { region = "us-gov-west-1" }
  }
  override_data {
    target = data.aws_caller_identity.current
    values = { account_id = "210987654321" }
  }

  assert {
    condition = one([for s in jsondecode(aws_iam_role_policy.apply_identity.policy).Statement : s.Resource if s.Sid == "ManageCiRoles"]) == [
      "arn:aws-us-gov:iam::210987654321:role/t4bp-dev-ci-apply",
      "arn:aws-us-gov:iam::210987654321:role/t4bp-dev-ci-apply-identity",
      "arn:aws-us-gov:iam::210987654321:role/t4bp-dev-ci-ops-apply",
      "arn:aws-us-gov:iam::210987654321:role/t4bp-dev-ci-ops-plan",
      "arn:aws-us-gov:iam::210987654321:role/t4bp-dev-ci-ops-verify",
      "arn:aws-us-gov:iam::210987654321:role/t4bp-dev-ci-plan",
      "arn:aws-us-gov:iam::210987654321:role/t4bp-dev-ci-unlock",
      "arn:aws-us-gov:iam::210987654321:role/t4bp-dev-ci-unlock-identity",
    ]
    error_message = "apply-identity の ManageCiRoles の Resource が、partition・アカウント・role 名から組んだ ARN になっていません。"
  }

  assert {
    condition = length(setsubtract(toset([
      "arn:aws-us-gov:iam::210987654321:role/t4bp-dev-ci-*",
      "arn:aws-us-gov:iam::210987654321:policy/t4bp-dev-ci-*",
      aws_iam_openid_connect_provider.github.arn,
    ]), toset(one([for s in jsondecode(aws_iam_role_policy.this["apply"].policy).Statement : s.Resource if s.Effect == "Deny" && try(s.Action, "") == "*" && !can(s.Condition)])))) == 0
    error_message = "apply の role の Deny の Resource が、partition・アカウント・name_prefix から組んだ CI の role と policy の pattern になっていません。"
  }

  assert {
    condition = [
      one([for s in jsondecode(aws_iam_role_policy.this["plan"].policy).Statement : s.Resource if s.Sid == "ReadCiPolicies"]),
      one([for s in jsondecode(aws_iam_role_policy.apply_identity.policy).Statement : s.Resource if s.Sid == "ManageCiPolicies"]),
      ] == [[
        "arn:aws-us-gov:iam::210987654321:policy/t4bp-dev-ci-apply-identity-governance",
        "arn:aws-us-gov:iam::210987654321:policy/t4bp-dev-ci-apply-identity-governance-2",
        "arn:aws-us-gov:iam::210987654321:policy/t4bp-dev-ci-apply-identity-governance-3",
        "arn:aws-us-gov:iam::210987654321:policy/t4bp-dev-ci-apply-identity-governance-4",
        "arn:aws-us-gov:iam::210987654321:policy/t4bp-dev-ci-apply-identity-governance-5",
        "arn:aws-us-gov:iam::210987654321:policy/t4bp-dev-ci-apply-identity-governance-6",
        "arn:aws-us-gov:iam::210987654321:policy/t4bp-dev-ci-apply-identity-manage",
        "arn:aws-us-gov:iam::210987654321:policy/t4bp-dev-ci-apply-identity-members",
        "arn:aws-us-gov:iam::210987654321:policy/t4bp-dev-ci-apply-workload",
        "arn:aws-us-gov:iam::210987654321:policy/t4bp-dev-ci-apply-workload-2",
        "arn:aws-us-gov:iam::210987654321:policy/t4bp-dev-ci-apply-workload-3",
        "arn:aws-us-gov:iam::210987654321:policy/t4bp-dev-ci-apply-workload-read",
        "arn:aws-us-gov:iam::210987654321:policy/t4bp-dev-ci-apply-workload-read-2",
        "arn:aws-us-gov:iam::210987654321:policy/t4bp-dev-ci-boundary-ops-notification",
        "arn:aws-us-gov:iam::210987654321:policy/t4bp-dev-ci-governance-read",
        "arn:aws-us-gov:iam::210987654321:policy/t4bp-dev-ci-governance-read-2",
        "arn:aws-us-gov:iam::210987654321:policy/t4bp-dev-ci-governance-read-3",
        ], [
        "arn:aws-us-gov:iam::210987654321:policy/t4bp-dev-ci-apply-identity-governance",
        "arn:aws-us-gov:iam::210987654321:policy/t4bp-dev-ci-apply-identity-governance-2",
        "arn:aws-us-gov:iam::210987654321:policy/t4bp-dev-ci-apply-identity-governance-3",
        "arn:aws-us-gov:iam::210987654321:policy/t4bp-dev-ci-apply-identity-governance-4",
        "arn:aws-us-gov:iam::210987654321:policy/t4bp-dev-ci-apply-identity-governance-5",
        "arn:aws-us-gov:iam::210987654321:policy/t4bp-dev-ci-apply-identity-governance-6",
        "arn:aws-us-gov:iam::210987654321:policy/t4bp-dev-ci-apply-identity-manage",
        "arn:aws-us-gov:iam::210987654321:policy/t4bp-dev-ci-apply-identity-members",
        "arn:aws-us-gov:iam::210987654321:policy/t4bp-dev-ci-apply-workload",
        "arn:aws-us-gov:iam::210987654321:policy/t4bp-dev-ci-apply-workload-2",
        "arn:aws-us-gov:iam::210987654321:policy/t4bp-dev-ci-apply-workload-3",
        "arn:aws-us-gov:iam::210987654321:policy/t4bp-dev-ci-apply-workload-read",
        "arn:aws-us-gov:iam::210987654321:policy/t4bp-dev-ci-apply-workload-read-2",
        "arn:aws-us-gov:iam::210987654321:policy/t4bp-dev-ci-boundary-ops-notification",
        "arn:aws-us-gov:iam::210987654321:policy/t4bp-dev-ci-governance-read",
        "arn:aws-us-gov:iam::210987654321:policy/t4bp-dev-ci-governance-read-2",
        "arn:aws-us-gov:iam::210987654321:policy/t4bp-dev-ci-governance-read-3",
    ]]
    error_message = "plan の role の CI の policy の読み取りと apply-identity の role の管理が、partition・アカウント・name_prefix から組んだ CI の policy の完全な ARN の一覧になっていません。"
  }

  assert {
    condition = [for s in jsondecode(aws_iam_policy.workload_read.policy).Statement : s.Resource if contains(["ReadWorkloadTopics", "ReadWorkloadKeys", "ReadWorkloadSchedules", "ReadWorkloadRoles", "ReadWorkloadPolicies"], s.Sid)] == [
      ["arn:aws-us-gov:sns:us-gov-west-1:210987654321:t4bp-dev-ops-notification"],
      ["arn:aws-us-gov:kms:us-gov-west-1:210987654321:key/*"],
      [
        "arn:aws-us-gov:scheduler:us-gov-west-1:210987654321:schedule-group/t4bp-dev-ops-heartbeat",
        "arn:aws-us-gov:scheduler:us-gov-west-1:210987654321:schedule/t4bp-dev-ops-heartbeat/t4bp-dev-ops-heartbeat",
      ],
      ["arn:aws-us-gov:iam::210987654321:policy/t4bp-dev-ops-chat-read"],
    ]
    error_message = "workload の読み取りの policy の Resource が、partition・リージョン・アカウント・name_prefix から組んだ pattern になっていません。"
  }

  # ops-notification の2つの role の読み取りは、plan と apply が共有する2つ目の読み取りの policy に置く（決定13・17）。
  assert {
    condition     = [for s in jsondecode(aws_iam_policy.workload_read_2.policy).Statement : s.Resource if s.Sid == "ReadWorkloadRoles"] == [["arn:aws-us-gov:iam::210987654321:role/t4bp-dev-ops-chat", "arn:aws-us-gov:iam::210987654321:role/t4bp-dev-ops-heartbeat"]]
    error_message = "workload の role の読み取りの Resource が、partition・アカウント・name_prefix から組んだ ops-notification の2つの role になっていません。"
  }

  assert {
    condition     = one([for s in jsondecode(aws_iam_policy.manage.policy).Statement : s.Condition if s.Sid == "AttachApplyWorkloadPolicy"]) == { ArnEquals = { "iam:PolicyARN" = ["arn:aws-us-gov:iam::210987654321:policy/t4bp-dev-ci-apply-workload", "arn:aws-us-gov:iam::210987654321:policy/t4bp-dev-ci-apply-workload-read", "arn:aws-us-gov:iam::210987654321:policy/t4bp-dev-ci-apply-workload-2", "arn:aws-us-gov:iam::210987654321:policy/t4bp-dev-ci-apply-workload-read-2", "arn:aws-us-gov:iam::210987654321:policy/t4bp-dev-ci-apply-workload-3"] } }
    error_message = "apply-identity が apply の role に付けてよい policy が、apply の role の workload の policy に限られていません。"
  }
  assert {
    condition = { for s in jsondecode(aws_iam_policy.workload.policy).Statement : s.Sid => s.Resource if contains(["ManageWorkloadKeys", "ManageWorkloadKeyAliases", "ManageWorkloadKeyAliasTargets", "ManageWorkloadTopics", "ManageChatConfigurations", "ManageBoundedRoles", "ManageWorkloadPolicies", "PassWorkloadRoles", "CreateChatbotServiceLinkedRole"], s.Sid) } == {
      ManageWorkloadKeys             = ["arn:aws-us-gov:kms:us-gov-west-1:210987654321:key/*"]
      ManageWorkloadKeyAliases       = ["arn:aws-us-gov:kms:us-gov-west-1:210987654321:alias/t4bp-dev-ops-notification"]
      ManageWorkloadKeyAliasTargets  = ["arn:aws-us-gov:kms:us-gov-west-1:210987654321:key/*"]
      ManageWorkloadTopics           = ["arn:aws-us-gov:sns:us-gov-west-1:210987654321:t4bp-dev-ops-notification"]
      ManageChatConfigurations       = "arn:aws-us-gov:chatbot::210987654321:chat-configuration/slack-channel/t4bp-dev-ops-chat"
      ManageBoundedRoles             = ["arn:aws-us-gov:iam::210987654321:role/t4bp-dev-ops-*"]
      ManageWorkloadPolicies         = ["arn:aws-us-gov:iam::210987654321:policy/t4bp-dev-ops-chat-read"]
      PassWorkloadRoles              = ["arn:aws-us-gov:iam::210987654321:role/t4bp-dev-ops-*"]
      CreateChatbotServiceLinkedRole = "arn:aws-us-gov:iam::210987654321:role/aws-service-role/management.chatbot.amazonaws.com/AWSServiceRoleForAWSChatbot"
    }
    error_message = "apply の role の workload の policy の Resource が、partition・リージョン・アカウント・name_prefix から組まれていません。"
  }

  assert {
    condition     = [for s in jsondecode(aws_iam_policy.workload.policy).Statement : s.Condition if s.Sid == "ManageBoundedRoles"] == [{ StringEquals = { "iam:PermissionsBoundary" = ["arn:aws-us-gov:iam::210987654321:policy/t4bp-dev-ci-boundary-ops-notification"] } }]
    error_message = "role の書き込みの boundary の条件が、partition・アカウント・name_prefix から組んだ boundary の ARN になっていません。"
  }

  assert {
    condition = { for s in jsondecode(aws_iam_policy.workload.policy).Statement : s.Sid => [s.Resource, try(s.Condition, null)] if contains(["ManageWorkloadSchedules", "ListWorkloadRoleInstanceProfiles", "AttachWorkloadPolicies", "PassWorkloadRoles", "CreateChatbotServiceLinkedRole"], s.Sid) } == {
      ManageWorkloadSchedules = [[
        "arn:aws-us-gov:scheduler:us-gov-west-1:210987654321:schedule-group/t4bp-dev-ops-heartbeat",
        "arn:aws-us-gov:scheduler:us-gov-west-1:210987654321:schedule/t4bp-dev-ops-heartbeat/t4bp-dev-ops-heartbeat",
      ], null]
      ListWorkloadRoleInstanceProfiles = [["arn:aws-us-gov:iam::210987654321:role/t4bp-dev-ops-chat", "arn:aws-us-gov:iam::210987654321:role/t4bp-dev-ops-heartbeat"], null]
      AttachWorkloadPolicies = [["arn:aws-us-gov:iam::210987654321:role/t4bp-dev-ops-*"], {
        StringEquals = { "iam:PermissionsBoundary" = ["arn:aws-us-gov:iam::210987654321:policy/t4bp-dev-ci-boundary-ops-notification"] }
        ArnLike      = { "iam:PolicyARN" = ["arn:aws-us-gov:iam::210987654321:policy/t4bp-dev-ops-*"] }
      }]
      PassWorkloadRoles              = [["arn:aws-us-gov:iam::210987654321:role/t4bp-dev-ops-*"], { StringEquals = { "iam:PassedToService" = ["chatbot.amazonaws.com", "scheduler.amazonaws.com"] } }]
      CreateChatbotServiceLinkedRole = ["arn:aws-us-gov:iam::210987654321:role/aws-service-role/management.chatbot.amazonaws.com/AWSServiceRoleForAWSChatbot", { StringEquals = { "iam:AWSServiceName" = "management.chatbot.amazonaws.com" } }]
    }
    error_message = "apply の role の workload の policy の Resource と条件が、partition・リージョン・アカウント・name_prefix から組まれていません。"
  }

  assert {
    condition     = jsonencode(tolist(aws_iam_role_policy_attachments_exclusive.this["apply"].policy_arns)) == jsonencode(["arn:aws-us-gov:iam::210987654321:policy/t4bp-dev-ci-apply-workload", "arn:aws-us-gov:iam::210987654321:policy/t4bp-dev-ci-apply-workload-2", "arn:aws-us-gov:iam::210987654321:policy/t4bp-dev-ci-apply-workload-3", "arn:aws-us-gov:iam::210987654321:policy/t4bp-dev-ci-apply-workload-read", "arn:aws-us-gov:iam::210987654321:policy/t4bp-dev-ci-apply-workload-read-2"])
    error_message = "apply の role に付く workload の policy の ARN が、partition・アカウント・name_prefix から組まれていません。"
  }

  assert {
    condition = [for s in jsondecode(aws_iam_policy.boundary["ops-notification"].policy).Statement : [s.Resource, try(s.Condition, null)] if s.Effect == "Allow" && s.Resource != "*"] == [
      [["arn:aws-us-gov:sns:us-gov-west-1:210987654321:t4bp-dev-ops-notification"], null],
      [["arn:aws-us-gov:kms:us-gov-west-1:210987654321:key/*"], { StringEquals = { "kms:ViaService" = ["sns.us-gov-west-1.amazonaws.com"] } }],
      [["arn:aws-us-gov:cloudwatch:us-gov-west-1:210987654321:alarm:*"], null],
    ]
    error_message = "boundary の Allow の Resource と kms:ViaService が、partition・リージョン・アカウント・name_prefix から組まれていません。"
  }

  assert {
    condition = [
      one([for s in jsondecode(aws_iam_policy.workload_read_2.policy).Statement : s.Resource if s.Sid == "ReadWorkloadBudgets"]),
      one([for s in jsondecode(aws_iam_policy.workload_2.policy).Statement : s.Resource if s.Sid == "ManageWorkloadBudgets"]),
    ] == [for _ in range(2) : "arn:aws-us-gov:budgets::210987654321:budget/t4bp-dev-monthly-cost"]
    error_message = "予算の読み取りと管理の Resource が、partition・アカウント・name_prefix から組まれていません。"
  }

  assert {
    condition = [
      one([for s in jsondecode(aws_iam_policy.workload_read_2.policy).Statement : s.Resource if s.Sid == "ReadAnomalyDetection"]),
      one([for s in jsondecode(aws_iam_policy.workload_2.policy).Statement : s.Resource if s.Sid == "ManageAnomalyDetection"]),
      one([for s in jsondecode(aws_iam_role_policy.this["apply"].policy).Statement : s.Resource if(s.Effect == "Deny" && contains(flatten([try(s.Action, [])]), "ce:UntagResource"))]),
    ] == [for _ in range(3) : ["arn:aws-us-gov:ce::210987654321:anomalymonitor/*", "arn:aws-us-gov:ce::210987654321:anomalysubscription/*"]]
    error_message = "anomaly monitor と subscription の読み取り・管理・Deny の Resource が、partition・アカウントから組まれていません。"
  }

  assert {
    condition     = one([for s in jsondecode(aws_iam_role_policy.this["apply"].policy).Statement : s.Condition if(s.Effect == "Deny" && contains(flatten([try(s.Action, [])]), "ce:UntagResource"))]) == { Null = { "aws:ResourceTag/t4bp:bootstrap" = "false" } }
    error_message = "apply の role の異常検知の Deny の tag の key が、name_prefix の project から組まれていません。"
  }

  assert {
    condition     = length(setsubtract(toset(["arn:aws-us-gov:iam::210987654321:group/break-glass/*", "arn:aws-us-gov:iam::210987654321:role/break-glass/*", "arn:aws-us-gov:iam::210987654321:user/break-glass/*"]), toset(one([for s in jsondecode(aws_iam_role_policy.this["apply"].policy).Statement : s.Resource if s.Effect == "Deny" && try(s.Action, "") == "*" && !can(s.Condition)])))) == 0
    error_message = "apply の role の break-glass の Deny の pattern が、partition・アカウントから組まれていません。"
  }

  # 集合を持たない partition では、リージョンごとの文も Deny も置かない（repository-wide/ADR-0209 決定4）。アカウントに1つの設定の文は残す。
  assert {
    condition = [for p in [aws_iam_policy.workload_2.policy, aws_iam_policy.workload_read.policy, aws_iam_role_policy.this["plan"].policy, aws_iam_role_policy.this["apply"].policy] : [
      for st in [for x in jsondecode(p).Statement : x if contains(keys(x), "Sid")] : st.Sid if contains(["ReadConfigRecorders", "ReadAnalyzers", "ReadSsmServiceSettings", "ReadDeliveryChannels", "ReadRetentionConfigurations", "ReadEbsEncryptionByDefault", "DescribeRegions", "ReadVpcBlockPublicAccess", "ReadDefaultVpcs", "ReadEmrBlockPublicAccess", "ManageConfigRecorders", "CreateAnalyzers", "UpdateSsmServiceSettings", "PutDeliveryChannels", "PutRetentionConfigurations", "EnableEbsEncryptionByDefault", "ModifyVpcBlockPublicAccess", "PutEmrBlockPublicAccess", "ReadRegistryScanningConfiguration", "PutRegistryScanningConfiguration", "DenyBaselineOutsideRegions", "DenyBaselineOutsideUsedRegions"], st.Sid)
    ]] == [[], [], [], []]
    error_message = "集合を持たない partition に、account-baseline のリージョンごとの文か DenyBaselineOutsideRegions があります。"
  }

  assert {
    condition = alltrue([for p in [aws_iam_role_policy.this["plan"].policy, aws_iam_role_policy.this["apply"].policy] : length([
      for st in jsondecode(p).Statement : st
      if st.Effect == "Deny" && anytrue([for op, kv in try(st.Condition, {}) : contains(keys(kv), "aws:RequestedRegion")]) && length([for a in flatten([try(st.Action, [])]) : a if startswith(a, "config:") || startswith(a, "access-analyzer:") || startswith(a, "ssm:") || startswith(a, "ec2:") || startswith(a, "elasticmapreduce:") || startswith(a, "ecr:")]) > 0
    ]) == 0])
    error_message = "集合を持たない partition の plan か apply の role に、account-baseline の Action をリージョンで拒む Deny が（Sid の有無と条件の演算子によらず）あります。"
  }

  assert {
    condition     = [for st in jsondecode(aws_iam_policy.workload_2.policy).Statement : st.Sid] == ["PutAlternateContact", "CreateConfigServiceLinkedRole", "CreateAnalyzerServiceLinkedRole", "PassConfigServiceLinkedRole", "PutAccountPublicAccessBlock", "ManageWorkloadBudgets", "CreateAnomalyMonitors", "CreateAnomalySubscriptions", "ManageAnomalyDetection"]
    error_message = "集合を持たない partition の workload-2 が、アカウントに1つの設定の文と finops の文だけになっていません。"
  }

  # log-archive の鍵の DescribeKey は、入力のアカウントと provider の partition・region の key/* と、project から組んだ alias の名前を追う。
  assert {
    condition     = jsonencode([for s in jsondecode(aws_iam_policy.workload_read_2.policy).Statement : s if s.Sid == "DescribeLogArchiveKeys"]) == jsonencode([{ Sid = "DescribeLogArchiveKeys", Effect = "Allow", Action = "kms:DescribeKey", Resource = "arn:aws-us-gov:kms:us-gov-west-1:222222222222:key/*", Condition = { StringEquals = { "kms:RequestAlias" = ["alias/t4bp-log-archive-audit", "alias/t4bp-log-archive-ops-ledger"] } } }])
    error_message = "log-archive の鍵の DescribeKey が、入力のアカウント・partition・region と project から組まれていません。"
  }
}

run "chatbot_slr_absent_outside_aws" {
  command = apply

  variables {
    organization = {
      id                       = "o-exampleorg"
      root_arn                 = "arn:aws-us-gov:organizations::210987654321:root/o-exampleorg/r-ab12"
      management_account_arn   = "arn:aws-us-gov:organizations::210987654321:account/o-exampleorg/210987654321"
      member_account_arns      = {}
      organizational_unit_arns = {}
      policy_arns              = {}
      policy_types             = []
    }
    name_prefix    = "t4bp-dev"
    state_key_arn  = "arn:aws-us-gov:kms:us-gov-west-1:210987654321:key/abcdef01-2345-6789-abcd-ef0123456789"
    output_key_arn = "arn:aws-us-gov:kms:us-gov-west-1:210987654321:key/5678abcd-2345-6789-abcd-ef0123456789"
    break_glass_arns = [
      "arn:aws-us-gov:iam::210987654321:user/break-glass/break-glass-1",
      "arn:aws-us-gov:iam::210987654321:user/break-glass/break-glass-2",
      "arn:aws-us-gov:iam::210987654321:group/break-glass/break-glass",
      "arn:aws-us-gov:iam::210987654321:role/break-glass/tabp-break-glass",
    ]
  }

  override_data {
    target = data.aws_partition.current
    values = { partition = "aws-us-gov" }
  }
  override_data {
    target = data.aws_region.current
    values = { region = "us-gov-west-1" }
  }
  override_data {
    target = data.aws_caller_identity.current
    values = { account_id = "210987654321" }
  }

  # workload の policy の CreateChatbotServiceLinkedRole は partition で分けない（deployment-identity/ADR-0201 決定3）ので、この検査の対象の外である。
  assert {
    condition = [for p in [
      aws_iam_role_policy.apply_identity.policy,
      aws_iam_policy.manage.policy,
      aws_iam_policy.workload_read.policy,
      ] : [for s in jsondecode(p).Statement : s.Sid if contains(["ReadChatbotServiceLinkedRole", "CreateChatbotServiceLinkedRole", "UpdateChatbotServiceLinkedRole"], s.Sid)]
    ] == [[], [], []]
    error_message = "aws でない partition で、apply-identity の inline policy、manage、workload の読み取りの policy に、Chatbot の service-linked role の Sid の文があります。"
  }

  assert {
    condition = [for p in [
      aws_iam_role_policy.apply_identity.policy,
      aws_iam_policy.manage.policy,
      aws_iam_policy.workload_read.policy,
      ] : [for s in jsondecode(p).Statement : s.Sid if strcontains(jsonencode(s.Resource), "AWSServiceRoleForAWSChatbot")]
    ] == [[], [], []]
    error_message = "aws でない partition で、apply-identity の inline policy、manage、workload の読み取りの policy に、Resource が Chatbot の service-linked role の文があります。"
  }
}

run "plan_output_bucket_arn_follows_input" {
  command = apply

  variables {
    plan_output_bucket_arn = "arn:aws:s3:::other-tfplan-210987654321-us-west-2-an"
  }

  assert {
    condition = [for s in jsondecode(aws_iam_role_policy.apply_identity.policy).Statement : s.Resource if s.Sid == "WriteApplyOutput"] == [
      "arn:aws:s3:::other-tfplan-210987654321-us-west-2-an/apply/*",
    ]
    error_message = "apply-identity の role の apply の出力の書き込み先が、入力の plan の出力の Bucket の apply/* になっていません。"
  }

  assert {
    condition = [for s in jsondecode(aws_iam_role_policy.this["plan"].policy).Statement : s.Resource if s.Sid == "WritePlanOutput"] == [
      ["arn:aws:s3:::other-tfplan-210987654321-us-west-2-an/pr/*", "arn:aws:s3:::other-tfplan-210987654321-us-west-2-an/branch/*"],
    ]
    error_message = "plan の role の plan の出力の書き込み先が、入力の plan の出力の Bucket の pr/* と branch/* になっていません。"
  }
}

# アカウントの ID の一覧の共有の名前は、project（name_prefix から -<env> を外した値）から組む（決定4）。
run "account_ids_share_follows_project" {
  command = apply

  variables {
    name_prefix = "t4bp-admin"
  }

  assert {
    condition = {
      for s in concat(jsondecode(aws_iam_policy.governance[0].policy).Statement, jsondecode(aws_iam_policy.governance_read[0].policy).Statement) : s.Sid => try(s.Condition, null)
      if contains(["CreateAccountIdsShare", "ManageAccountIdsShare", "ReadAccountIdsShare"], s.Sid)
      } == {
      CreateAccountIdsShare = { Bool = { "ram:RequestedAllowsExternalPrincipals" = "false" } }
      ManageAccountIdsShare = { StringEquals = { "ram:ResourceShareName" = "t4bp-account-ids" } }
      ReadAccountIdsShare   = { StringEquals = { "ram:ResourceShareName" = "t4bp-account-ids" } }
    }
    error_message = "アカウントの ID の一覧の共有の3文の条件が、入力の project の共有の名前（t4bp-account-ids）と、外部の主体を許さない作成になっていません。"
  }
}

run "apply_output_bucket_arn_follows_input" {
  command = apply

  variables {
    apply_output_bucket_arn = "arn:aws:s3:::other-tfapply-210987654321-us-west-2-an"
  }

  assert {
    condition = [
      for s in concat(jsondecode(aws_iam_role_policy.apply_identity.policy).Statement, jsondecode(aws_iam_policy.manage.policy).Statement) : s.Resource
      if contains(["CreateApplyOutputBucket", "ReadBucketConfiguration", "ConfigureBuckets"], s.Sid)
      ] == [
      [
        "arn:aws:s3:::tabp-admin-tfstate-123456789012-ap-northeast-1-an",
        "arn:aws:s3:::tabp-admin-tfplan-123456789012-ap-northeast-1-an",
        "arn:aws:s3:::other-tfapply-210987654321-us-west-2-an",
      ],
      [
        "arn:aws:s3:::tabp-admin-tfstate-123456789012-ap-northeast-1-an",
        "arn:aws:s3:::tabp-admin-tfplan-123456789012-ap-northeast-1-an",
        "arn:aws:s3:::other-tfapply-210987654321-us-west-2-an",
      ],
      "arn:aws:s3:::other-tfapply-210987654321-us-west-2-an",
    ]
    error_message = "apply-identity の role の apply の出力の Bucket の作成・読み取り・設定（inline policy と manage の policy）の Resource が、入力の ARN になっていません。"
  }

  assert {
    condition = [
      for s in jsondecode(aws_iam_role_policy.this["plan"].policy).Statement : s.Resource
      if contains(["ListBuckets", "ReadBucketConfiguration"], s.Sid)
      ] == [
      [
        "arn:aws:s3:::tabp-admin-tfstate-123456789012-ap-northeast-1-an",
        "arn:aws:s3:::tabp-admin-tfplan-123456789012-ap-northeast-1-an",
        "arn:aws:s3:::other-tfapply-210987654321-us-west-2-an",
      ],
      [
        "arn:aws:s3:::tabp-admin-tfstate-123456789012-ap-northeast-1-an",
        "arn:aws:s3:::tabp-admin-tfplan-123456789012-ap-northeast-1-an",
        "arn:aws:s3:::other-tfapply-210987654321-us-west-2-an",
      ],
    ]
    error_message = "plan の role の apply の出力の Bucket の読み取りの Resource が、入力の ARN になっていません。"
  }

  assert {
    condition = (
      [for s in jsondecode(aws_iam_role_policy.this["apply"].policy).Statement : s.Resource if s.Effect == "Allow" && try(s.Action, "") == "s3:PutObject"] == ["arn:aws:s3:::other-tfapply-210987654321-us-west-2-an/apply/*"] &&
      contains(one([for s in jsondecode(aws_iam_role_policy.this["apply"].policy).Statement : s.Resource if s.Effect == "Deny" && try(s.Action, "") == "*" && !can(s.Condition)]), "arn:aws:s3:::other-tfapply-210987654321-us-west-2-an") &&
      [for s in jsondecode(aws_iam_role_policy.this["apply"].policy).Statement : s.Resource if s.Effect == "Deny" && try(s.NotAction, null) == ["s3:PutObject"]] == ["arn:aws:s3:::other-tfapply-210987654321-us-west-2-an/*"]
    )
    error_message = "apply の role の apply の出力の書き込みと Deny の Resource が、入力の ARN になっていません。"
  }
}

# 統制の構成物は管理アカウントの identity root だけが持つ（deployment-identity/ADR-0201 決定3）。apply の role の Deny は env を問わない。
run "no_governance_in_dev" {
  command = apply

  # access-analyzer の Action（wildcard を含む）を許す Allow の文の全体を、どの policy に在るかを数えて比べる。
  assert {
    condition     = length(terraform_data.policy_structures) == 0
    error_message = "管理アカウントの外に policy_structures があります。"
  }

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
      { Sid = "CreateAnalyzers", Effect = "Allow", Action = "access-analyzer:CreateAnalyzer", Resource = "arn:aws:access-analyzer:*:123456789012:analyzer/tabp-dev-external" },
      { Sid = "ReadAnalyzers", Effect = "Allow", Action = "access-analyzer:GetAnalyzer", Resource = "arn:aws:access-analyzer:*:123456789012:analyzer/tabp-dev-external" },
    ] : jsonencode(st)])
    error_message = "access-analyzer の Action を許す Allow の文が、期待の組（account-baseline の analyzer と、security の組織の analyzer の分）と違います。"
  }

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
    error_message = "dev の apply の role か boundary の共有の Deny が、決定5 から定めた期待値（7文、Sid なし、重複なし）と一致しません。"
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
    error_message = "dev の apply の role の Sid が重複しているか、boundary の削除か lockout の迂回の Deny が期待値と違います。"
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
    condition     = [for s in jsondecode(aws_iam_role_policy.this["plan"].policy).Statement : s.Sid] == ["ListBuckets", "ReadBucketConfiguration", "ReadState", "WritePlanOutput", "ReadStateKey", "ReadOutputKey", "SimulatePolicyDocuments", "ReadGitHubProvider", "ReadCiRoles", "ListKeyAliases", "ReadCiPolicies", "DenyBaselineOutsideRegions", "DenyBaselineOutsideUsedRegions"]
    error_message = "dev の plan の role に、統制の構成物の読み取りが入っています。"
  }

  assert {
    condition = [for s in jsondecode(aws_iam_role_policy.apply_identity.policy).Statement : s.Sid] == [
      "ReadBucketConfiguration",
      "WriteIdentityState",
      "LockIdentityState",
      "ManageCiRoles",
      "ReadStateKey",
      "ReadOutputKey",
      "DenyLockoutSafetyBypass",
      "ReadGitHubProvider",
      "ListKeyAliases",
      "WriteApplyOutput",
      "ManageCiPolicies",
      "AttachApplyIdentityPolicies",
      "ReadChatbotServiceLinkedRole",
    ]
    error_message = "dev の apply-identity の role の Sid が、統制の文を含まない固定の一覧（manage の policy の付与を含む）と一致していません。"
  }

  assert {
    condition     = [for s in jsondecode(aws_iam_policy.manage.policy).Statement : s.Sid] == ["ConfigureBuckets", "CreateApplyOutputBucket", "ManageGitHubProvider", "ManageStateKey", "ManageOutputKey", "CreateChatbotServiceLinkedRole", "UpdateChatbotServiceLinkedRole", "DescribeOrganization", "DescribeOpsLedgerKey", "AttachApplyWorkloadPolicy", "AttachPlanReadPolicy"]
    error_message = "dev の apply-identity の role の manage の policy の Sid が、固定した11の一覧（払い出しの文は別の policy。記録の鍵の DescribeKey と、apply と plan の role への付与を含む）と一致しません。"
  }

  # メンバーの identity root は管理アカウントの ID を data source で読む（deployment-identity/ADR-0201 の data.aws_organizations_organization の行）。
  assert {
    condition     = [for s in jsondecode(aws_iam_policy.manage.policy).Statement : s if s.Sid == "DescribeOrganization"] == [{ Sid = "DescribeOrganization", Effect = "Allow", Action = "organizations:DescribeOrganization", Resource = "*" }]
    error_message = "dev の apply-identity の role の manage の policy に、Resource \"*\" の organizations:DescribeOrganization の文がありません。"
  }

  assert {
    condition = [for s in jsondecode(aws_iam_role_policy.this["apply"].policy).Statement : s.Sid if contains(keys(s), "Sid")] == [
      "ListStateBucket",
      "ReadStateBucketEncryption",
      "WriteWorkloadState",
      "LockWorkloadState",
      "ListKeyAliases",
      "WriteWorkloadApplyOutput",
      "DenyBoundaryRemoval",
      "DenyLockoutSafetyBypass",
      "DenyBootstrapAnomalyDetectionChange",
      "DenyBaselineOutsideRegions",
      "DenyBaselineOutsideUsedRegions",
    ] && length([for s in jsondecode(aws_iam_role_policy.this["apply"].policy).Statement : s if !contains(keys(s), "Sid")]) == 7
    error_message = "dev の apply の role の文が、統制の構成物と break-glass の変更の Deny を含む一覧になっていません。"
  }

  assert {
    condition     = !strcontains(aws_iam_role_policy.this["apply"].policy, "-ci-apply-identity-governance")
    error_message = "dev の apply の role の Deny が、統制の customer managed policy を名指しています。"
  }

  assert {
    condition     = !strcontains(aws_iam_role_policy.this["plan"].policy, "-ci-apply-identity-governance") && !strcontains(aws_iam_role_policy.apply_identity.policy, "-ci-apply-identity-governance")
    error_message = "dev の plan か apply-identity の role の policy が、統制の customer managed policy を名指しています。"
  }

  assert {
    condition = [
      one([for s in jsondecode(aws_iam_role_policy.this["plan"].policy).Statement : s.Resource if s.Sid == "ReadCiPolicies"]),
      one([for s in jsondecode(aws_iam_role_policy.apply_identity.policy).Statement : s.Resource if s.Sid == "ManageCiPolicies"]),
      one([for s in jsondecode(aws_iam_policy.manage.policy).Statement : s.Condition if s.Sid == "AttachPlanReadPolicy"]),
      ] == [[
        "arn:aws:iam::123456789012:policy/tabp-dev-ci-apply-identity-boundary-read",
        "arn:aws:iam::123456789012:policy/tabp-dev-ci-apply-identity-manage",
        "arn:aws:iam::123456789012:policy/tabp-dev-ci-apply-identity-manage-2",
        "arn:aws:iam::123456789012:policy/tabp-dev-ci-apply-identity-service",
        "arn:aws:iam::123456789012:policy/tabp-dev-ci-apply-image-registry",
        "arn:aws:iam::123456789012:policy/tabp-dev-ci-apply-image-registry-read",
        "arn:aws:iam::123456789012:policy/tabp-dev-ci-apply-image-registry-roles",
        "arn:aws:iam::123456789012:policy/tabp-dev-ci-apply-image-registry-roles-2",
        "arn:aws:iam::123456789012:policy/tabp-dev-ci-apply-image-registry-roles-3",
        "arn:aws:iam::123456789012:policy/tabp-dev-ci-apply-workload",
        "arn:aws:iam::123456789012:policy/tabp-dev-ci-apply-workload-2",
        "arn:aws:iam::123456789012:policy/tabp-dev-ci-apply-workload-3",
        "arn:aws:iam::123456789012:policy/tabp-dev-ci-apply-workload-read",
        "arn:aws:iam::123456789012:policy/tabp-dev-ci-apply-workload-read-2",
        "arn:aws:iam::123456789012:policy/tabp-dev-ci-boundary-image-registry",
        "arn:aws:iam::123456789012:policy/tabp-dev-ci-boundary-ops-notification",
        "arn:aws:iam::123456789012:policy/tabp-dev-ci-service-backend-boundary",
        "arn:aws:iam::123456789012:policy/tabp-dev-ci-service-plan-boundary",
        "arn:aws:iam::123456789012:policy/tabp-dev-ci-service-read",
        "arn:aws:iam::123456789012:policy/tabp-dev-ci-service-resource-boundary",
        "arn:aws:iam::123456789012:policy/tabp-dev-ci-service-unlock-boundary",
        ], [
        "arn:aws:iam::123456789012:policy/tabp-dev-ci-apply-identity-boundary-read",
        "arn:aws:iam::123456789012:policy/tabp-dev-ci-apply-identity-manage",
        "arn:aws:iam::123456789012:policy/tabp-dev-ci-apply-identity-manage-2",
        "arn:aws:iam::123456789012:policy/tabp-dev-ci-apply-identity-service",
        "arn:aws:iam::123456789012:policy/tabp-dev-ci-apply-image-registry",
        "arn:aws:iam::123456789012:policy/tabp-dev-ci-apply-image-registry-read",
        "arn:aws:iam::123456789012:policy/tabp-dev-ci-apply-image-registry-roles",
        "arn:aws:iam::123456789012:policy/tabp-dev-ci-apply-image-registry-roles-2",
        "arn:aws:iam::123456789012:policy/tabp-dev-ci-apply-image-registry-roles-3",
        "arn:aws:iam::123456789012:policy/tabp-dev-ci-apply-workload",
        "arn:aws:iam::123456789012:policy/tabp-dev-ci-apply-workload-2",
        "arn:aws:iam::123456789012:policy/tabp-dev-ci-apply-workload-3",
        "arn:aws:iam::123456789012:policy/tabp-dev-ci-apply-workload-read",
        "arn:aws:iam::123456789012:policy/tabp-dev-ci-apply-workload-read-2",
        "arn:aws:iam::123456789012:policy/tabp-dev-ci-boundary-image-registry",
        "arn:aws:iam::123456789012:policy/tabp-dev-ci-boundary-ops-notification",
        "arn:aws:iam::123456789012:policy/tabp-dev-ci-service-backend-boundary",
        "arn:aws:iam::123456789012:policy/tabp-dev-ci-service-plan-boundary",
        "arn:aws:iam::123456789012:policy/tabp-dev-ci-service-read",
        "arn:aws:iam::123456789012:policy/tabp-dev-ci-service-resource-boundary",
        "arn:aws:iam::123456789012:policy/tabp-dev-ci-service-unlock-boundary",
      ],
      { ArnEquals = { "iam:PolicyARN" = ["arn:aws:iam::123456789012:policy/tabp-dev-ci-apply-workload-read", "arn:aws:iam::123456789012:policy/tabp-dev-ci-apply-workload-read-2", "arn:aws:iam::123456789012:policy/tabp-dev-ci-apply-image-registry-read", "arn:aws:iam::123456789012:policy/tabp-dev-ci-service-read"] } },
    ]
    error_message = "dev の CI の policy の読み取りと管理が、その env の CI の policy の完全な ARN の一覧に、plan の role へ付けてよい policy が workload と image-registry の読み取りの policy になっていません。"
  }

  assert {
    condition     = one([for s in jsondecode(aws_iam_role_policy.apply_identity.policy).Statement : s.Condition if s.Sid == "AttachApplyIdentityPolicies"]) == { ArnEquals = { "iam:PolicyARN" = ["arn:aws:iam::123456789012:policy/tabp-dev-ci-apply-identity-manage", "arn:aws:iam::123456789012:policy/tabp-dev-ci-apply-identity-service", "arn:aws:iam::123456789012:policy/tabp-dev-ci-service-read", "arn:aws:iam::123456789012:policy/tabp-dev-ci-apply-identity-manage-2", "arn:aws:iam::123456789012:policy/tabp-dev-ci-apply-identity-boundary-read"] } }
    error_message = "dev で apply-identity が自分の role に付けてよい policy が、manage と払い出しの読み取りの policy と、image-registry の論理名ごとの boundary の書き込みと読み取りの置き場に限られていません。"
  }

  assert {
    condition     = length(setsubtract(toset(["arn:aws:iam::123456789012:group/break-glass/*", "arn:aws:iam::123456789012:role/break-glass/*", "arn:aws:iam::123456789012:user/break-glass/*"]), toset(one([for s in jsondecode(aws_iam_role_policy.this["apply"].policy).Statement : s.Resource if s.Effect == "Deny" && try(s.Action, "") == "*" && !strcontains(jsonencode(s), ":s3:::tabp-svc-") && !can(s.Condition)])))) == 0
    error_message = "dev の apply の role の break-glass の Deny が、path が /break-glass/ の user・group・role の pattern になっていません。"
  }

  assert {
    condition     = length(aws_iam_policy.governance) == 0 && length(aws_iam_policy.governance_2) == 0 && length(aws_iam_policy.members) == 0 && length(aws_iam_policy.governance_read) == 0
    error_message = "dev に、統制の customer managed policy が作られています。"
  }

  assert {
    condition     = length(aws_iam_policy.security_tooling) == 0 && length(aws_iam_policy.security_tooling_read) == 0 && length(aws_iam_policy.audit_evidence) + length(aws_iam_policy.audit_evidence_read) + length(aws_iam_policy.audit_evidence_2) + length(aws_iam_policy.audit_evidence_read_2) == 0 && keys(aws_iam_policy.boundary) == ["image-registry", "image-registry-app", "ops-notification"] && keys(output.permissions_boundary_arns) == ["image-registry", "image-registry-app", "ops-notification"]
    error_message = "dev に、security-tooling か audit-evidence の policy か boundary が作られているか、boundary が image-registry と論理名 app の image-registry-app と ops-notification の3つではありません。"
  }

  assert {
    condition     = jsonencode(tolist(aws_iam_role_policy_attachments_exclusive.this["apply_identity"].policy_arns)) == jsonencode(["arn:aws:iam::123456789012:policy/${var.name_prefix}-ci-apply-identity-boundary-read", "arn:aws:iam::123456789012:policy/${var.name_prefix}-ci-apply-identity-manage", "arn:aws:iam::123456789012:policy/${var.name_prefix}-ci-apply-identity-manage-2", "arn:aws:iam::123456789012:policy/${var.name_prefix}-ci-apply-identity-service", "arn:aws:iam::123456789012:policy/${var.name_prefix}-ci-service-read"]) && jsonencode(tolist(aws_iam_role_policy_attachments_exclusive.this["apply"].policy_arns)) == jsonencode(["arn:aws:iam::123456789012:policy/${var.name_prefix}-ci-apply-image-registry", "arn:aws:iam::123456789012:policy/${var.name_prefix}-ci-apply-image-registry-read", "arn:aws:iam::123456789012:policy/${var.name_prefix}-ci-apply-image-registry-roles", "arn:aws:iam::123456789012:policy/${var.name_prefix}-ci-apply-workload", "arn:aws:iam::123456789012:policy/${var.name_prefix}-ci-apply-workload-2", "arn:aws:iam::123456789012:policy/${var.name_prefix}-ci-apply-workload-3", "arn:aws:iam::123456789012:policy/${var.name_prefix}-ci-apply-workload-read", "arn:aws:iam::123456789012:policy/${var.name_prefix}-ci-apply-workload-read-2"])
    error_message = "dev の apply-identity の role の managed policy が manage と払い出しの読み取りの policy と manage-2 と boundary-read だけでないか、apply の role の managed policy が workload と image-registry の policy（対の文の頁を含む）だけになっていません。"
  }

  # メンバーの password policy は account-baseline が apply の role で置く（deployment-identity/ADR-0201 決定5）。
  assert {
    condition = [
      [for st in jsondecode(aws_iam_policy.workload_2.policy).Statement : [st.Action, st.Resource] if st.Sid == "UpdatePasswordPolicy"],
      contains(flatten([one([for st in jsondecode(aws_iam_role_policy.this["apply"].policy).Statement : st.Action if(st.Effect == "Deny" && contains(flatten([try(st.Action, [])]), "organizations:Create*"))])]), "iam:UpdateAccountPasswordPolicy"),
      contains(flatten([one([for st in jsondecode(aws_iam_role_policy.this["apply"].policy).Statement : st.Action if(st.Effect == "Deny" && contains(flatten([try(st.Action, [])]), "organizations:Create*"))])]), "iam:DeleteAccountPasswordPolicy"),
    ] == [[["iam:UpdateAccountPasswordPolicy", "*"]], false, true]
    error_message = "dev の apply の role が、password policy の更新を workload-2 で許し、統制の Deny で削除だけを拒む形になっていません。"
  }

  assert {
    condition = [
      jsonencode(tolist(aws_iam_role_policy_attachments_exclusive.this["plan"].policy_arns)),
      [aws_iam_role_policy_attachment.plan_workload_read.role, aws_iam_role_policy_attachment.plan_workload_read.policy_arn],
    ] == [jsonencode(["arn:aws:iam::123456789012:policy/${var.name_prefix}-ci-apply-identity-boundary-read", "arn:aws:iam::123456789012:policy/${var.name_prefix}-ci-apply-image-registry-read", "arn:aws:iam::123456789012:policy/${var.name_prefix}-ci-apply-workload-read", "arn:aws:iam::123456789012:policy/${var.name_prefix}-ci-apply-workload-read-2", "arn:aws:iam::123456789012:policy/${var.name_prefix}-ci-service-read"]), [aws_iam_role.this["plan"].name, aws_iam_policy.workload_read.arn]]
    error_message = "dev の plan の role の managed policy が、workload と image-registry の読み取りの policy と boundary-read だけになっていません。"
  }

  # メンバーには account-ids の読みを置かず、log-archive の鍵の DescribeKey は入力のアカウントの key/* に限る（deployment-identity/ADR-0201 決定17）。
  assert {
    condition = [for s in jsondecode(aws_iam_policy.workload_read_2.policy).Statement : s if contains(["ReadSecurityContactParameter", "ReadAccountIdsParameterForWorkload", "DescribeLogArchiveKeys", "DescribeOrganization"], s.Sid)] == [
      { Sid = "ReadSecurityContactParameter", Effect = "Allow", Action = "ssm:GetParameter", Resource = "arn:aws:ssm:ap-northeast-1:123456789012:parameter/tabp/account-baseline/security-contact" },
      { Sid = "DescribeLogArchiveKeys", Effect = "Allow", Action = "kms:DescribeKey", Resource = "arn:aws:kms:ap-northeast-1:333333333333:key/*", Condition = { StringEquals = { "kms:RequestAlias" = ["alias/tabp-log-archive-audit", "alias/tabp-log-archive-ops-ledger"] } } },
      { Sid = "DescribeOrganization", Effect = "Allow", Action = "organizations:DescribeOrganization", Resource = "*" },
    ]
    error_message = "dev の workload の2つ目の読み取りの policy の env の root が渡す値の読み取りが、代替の連絡先の parameter と log-archive の鍵の DescribeKey と組織の DescribeOrganization だけになっていません。"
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
    error_message = "no_governance_in_dev: role に付く managed policy のどれかが、GuardDuty の SLR の文を数える policy の集合に無く、走査から漏れます。"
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
    error_message = "no_governance_in_dev: GuardDuty の SLR を名指す文が、role ごとの期待と違います。"
  }
}

# security だけが security-tooling の policy と boundary を持ち、共有の workload の policy の文書は env で変えない
# （deployment-identity/ADR-0201 決定13・14・15・17・18）。
run "finding_notification_in_us_east_1" {
  command   = apply
  state_key = "finding_notification_in_us_east_1"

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
      { Sid = "CreateAnalyzers", Effect = "Allow", Action = "access-analyzer:CreateAnalyzer", Resource = "arn:aws:access-analyzer:*:123456789012:analyzer/tabp-security-external" },
      { Sid = "CreateOrganizationAnalyzers", Effect = "Allow", Action = "access-analyzer:CreateAnalyzer", Resource = ["arn:aws:access-analyzer:us-east-1:123456789012:analyzer/tabp-organization-external"] },
      { Sid = "ReadAnalyzers", Effect = "Allow", Action = "access-analyzer:GetAnalyzer", Resource = "arn:aws:access-analyzer:*:123456789012:analyzer/tabp-security-external" },
      { Sid = "ReadOrganizationAnalyzers", Effect = "Allow", Action = "access-analyzer:GetAnalyzer", Resource = ["arn:aws:access-analyzer:us-east-1:123456789012:analyzer/tabp-organization-external"] },
    ] : jsonencode(st)])
    error_message = "access-analyzer の Action を許す Allow の文が、期待の組（account-baseline の analyzer と、security の組織の analyzer の分）と違います。"
  }

  variables {
    name_prefix                  = "tabp-security"
    env                          = "security"
    organization_id              = "o-abcdefghij"
    management_account_id        = "444444444444"
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
    break_glass_arns             = ["arn:aws:iam::123456789012:role/break-glass/tabp-break-glass"]
    log_archive_account_id       = "333333333333"
    state_key_arn                = "arn:aws:kms:us-east-1:123456789012:key/1234abcd-12ab-34cd-56ef-1234567890ab"
    output_key_arn               = "arn:aws:kms:us-east-1:123456789012:key/5678abcd-12ab-34cd-56ef-1234567890ab"
  }
  override_data {
    target = data.aws_region.current
    values = { region = "us-east-1" }
  }

  # provider の region が us-east-1 でも、Topic と心拍の schedule は2つの名前をそれぞれ us-east-1 に組む（決定13）。
  assert {
    condition = [for s in jsondecode(aws_iam_policy.workload_read.policy).Statement : s.Resource if contains(["ReadWorkloadTopics", "ReadWorkloadSchedules"], s.Sid)] == [
      ["arn:aws:sns:us-east-1:123456789012:tabp-security-ops-notification", "arn:aws:sns:us-east-1:123456789012:tabp-security-ops-notification-us-east-1"],
      [
        "arn:aws:scheduler:us-east-1:123456789012:schedule-group/tabp-security-ops-heartbeat",
        "arn:aws:scheduler:us-east-1:123456789012:schedule/tabp-security-ops-heartbeat/tabp-security-ops-heartbeat",
        "arn:aws:scheduler:us-east-1:123456789012:schedule-group/tabp-security-ops-us-east-1",
        "arn:aws:scheduler:us-east-1:123456789012:schedule/tabp-security-ops-us-east-1/tabp-security-ops-us-east-1",
      ],
    ]
    error_message = "provider の region が us-east-1 のとき、Topic と心拍の schedule の Resource が2つの名前の us-east-1 の ARN になっていません。"
  }

  assert {
    condition = [for s in jsondecode(aws_iam_policy.workload.policy).Statement : [s.Action, s.Resource] if contains(["ManageWorkloadTopics", "ManageWorkloadSchedules"], s.Sid)] == [
      [["sns:CreateTopic", "sns:SetTopicAttributes"], ["arn:aws:sns:us-east-1:123456789012:tabp-security-ops-notification", "arn:aws:sns:us-east-1:123456789012:tabp-security-ops-notification-us-east-1"]],
      [["scheduler:CreateSchedule", "scheduler:CreateScheduleGroup", "scheduler:DeleteSchedule", "scheduler:DeleteScheduleGroup", "scheduler:UpdateSchedule"], [
        "arn:aws:scheduler:us-east-1:123456789012:schedule-group/tabp-security-ops-heartbeat",
        "arn:aws:scheduler:us-east-1:123456789012:schedule/tabp-security-ops-heartbeat/tabp-security-ops-heartbeat",
        "arn:aws:scheduler:us-east-1:123456789012:schedule-group/tabp-security-ops-us-east-1",
        "arn:aws:scheduler:us-east-1:123456789012:schedule/tabp-security-ops-us-east-1/tabp-security-ops-us-east-1",
      ]],
    ]
    error_message = "provider の region が us-east-1 のとき、Topic と心拍の schedule の管理の Action と Resource が2つの名前の us-east-1 の ARN になっていません。"
  }

  assert {
    condition = [for s in jsondecode(aws_iam_policy.workload_3.policy).Statement : s if try(s.Sid, "") == "DeleteWorkloadGroupSchedules"] == [
      { Sid = "DeleteWorkloadGroupSchedules", Effect = "Allow", Action = "scheduler:DeleteSchedule", Resource = ["arn:aws:scheduler:us-east-1:123456789012:schedule/tabp-security-ops-heartbeat/*", "arn:aws:scheduler:us-east-1:123456789012:schedule/tabp-security-ops-us-east-1/*"] },
    ] && length([for p in [aws_iam_policy.workload.policy, aws_iam_policy.workload_2.policy] : p if strcontains(p, "DeleteWorkloadGroupSchedules")]) == 0
    error_message = "provider の region が us-east-1 のとき、常駐の group の中の schedule の削除の文が、2つの group の us-east-1 の ARN の1文ではありません。"
  }

  assert {
    condition = [for p in [aws_iam_policy.security_tooling[0], aws_iam_policy.security_tooling_read[0]] : [for st in jsondecode(p.policy).Statement : [st.Sid, st.Effect, flatten([st.Action]), st.Resource, try(st.Condition, null)] if length([for a in flatten([st.Action]) : a if startswith(lower(a), "events:") || startswith(lower(a), "sqs:")]) > 0]] == [
      [
        ["ManageFindingNotificationRule", "Allow", ["events:DeleteRule", "events:PutRule", "events:RemoveTargets"], "arn:aws:events:us-east-1:123456789012:rule/tabp-security-sec-guardduty", null],
        ["PutFindingNotificationTarget", "Allow", ["events:PutTargets"], "arn:aws:events:us-east-1:123456789012:rule/tabp-security-sec-guardduty", { "ForAllValues:ArnEquals" = { "events:TargetArn" = ["arn:aws:sns:us-east-1:123456789012:tabp-security-ops-notification"] }, Null = { "events:TargetArn" = "false" } }],
        ["ManageFindingNotificationQueue", "Allow", ["sqs:CreateQueue", "sqs:DeleteQueue", "sqs:SetQueueAttributes"], "arn:aws:sqs:us-east-1:123456789012:tabp-security-sec-guardduty-dlq", null],
      ],
      [
        ["ReadFindingNotificationRule", "Allow", ["events:DescribeRule", "events:ListTagsForResource", "events:ListTargetsByRule"], "arn:aws:events:us-east-1:123456789012:rule/tabp-security-sec-guardduty", null],
        ["ReadFindingNotificationQueue", "Allow", ["sqs:GetQueueAttributes", "sqs:ListQueueTags"], "arn:aws:sqs:us-east-1:123456789012:tabp-security-sec-guardduty-dlq", null],
      ],
    ]
    error_message = "provider の region が us-east-1 のとき、events と sqs の Action を持つ文が、us-east-1 の rule・dead-letter queue・Topic を名指す5つの文のちょうどではありません。"
  }

  assert {
    condition = [for p in [aws_iam_policy.security_tooling[0], aws_iam_policy.security_tooling_read[0]] : [for st in jsondecode(p.policy).Statement : st.Sid]] == [
      ["CreateOrganizationTrail", "ManageOrganizationTrail", "OrganizationsListAccounts", "OrganizationsListAWSServiceAccessForOrganization", "ReadCloudTrailServiceLinkedRole", "ManageBoundedRoles", "PassWorkloadRoles", "ListSecurityToolingRoleInstanceProfiles", "ManageFindingNotificationRule", "PutFindingNotificationTarget", "ManageFindingNotificationQueue", "GuarddutyCreatePublishingDestination", "ManageFindingPublishingDestinations", "FindingExportDestinationLocation", "FindingExportDestinationWrite", "Macie2UpdateOrganizationConfiguration", "CreateOrganizationAnalyzers", "PutConfigAggregator", "ListConfigDelegatedAdministrators", "PassConfigAggregatorRole"],
      ["ReadSecurityToolingRoles", "ReadOrganizationTrail", "CloudtrailDescribeTrails", "ReadFindingNotificationRule", "ReadFindingNotificationQueue", "ReadFindingPublishingDestinations", "GetGuardDutyDetectors", "GuarddutyListDetectors", "Macie2DescribeOrganizationConfiguration", "Macie2GetMacieSession", "ReadOrganizationAnalyzers", "ConfigDescribeConfigurationAggregators", "ReadConfigAggregatorTags"],
    ]
    error_message = "provider の region が us-east-1 のとき、security-tooling の2つの policy の文の一覧が、provider の region が ap-northeast-1 のときと違います。"
  }

  assert {
    condition = [for r in ["plan", "apply"] : [for st in jsondecode(aws_iam_role_policy.this[r].policy).Statement : [st.Effect, st.Action, st.Resource, st.Condition] if(st.Effect == "Deny" && contains(flatten([try(st.Action, [])]), "guardduty:GetDetector"))]] == [
      [["Deny", ["guardduty:DescribePublishingDestination", "guardduty:GetDetector", "guardduty:ListDetectors"], "*", { StringNotEquals = { "aws:RequestedRegion" = ["us-east-1"] } }]],
      [["Deny", ["guardduty:CreatePublishingDestination", "guardduty:DeletePublishingDestination", "guardduty:DescribePublishingDestination", "guardduty:GetDetector", "guardduty:ListDetectors", "guardduty:UpdatePublishingDestination"], "*", { StringNotEquals = { "aws:RequestedRegion" = ["us-east-1"] } }]],
    ]
    error_message = "provider の region が us-east-1 のとき、plan と apply の role の inline policy に、GuardDuty の書き出し先の Action を us-east-1 の外で拒む Deny が1つずつありません。"
  }

  assert {
    condition = [for st in concat(jsondecode(aws_iam_policy.security_tooling[0].policy).Statement, jsondecode(aws_iam_policy.security_tooling_read[0].policy).Statement) : st if contains(["ManageOrganizationTrail", "ReadOrganizationTrail"], try(st.Sid, ""))] == [
      { Sid = "ManageOrganizationTrail", Effect = "Allow", Action = ["cloudtrail:StartLogging", "cloudtrail:UpdateTrail"], Resource = "arn:aws:cloudtrail:us-east-1:444444444444:trail/tabp-organization" },
      { Sid = "ReadOrganizationTrail", Effect = "Allow", Action = ["cloudtrail:GetTrailStatus", "cloudtrail:ListTags"], Resource = "arn:aws:cloudtrail:us-east-1:444444444444:trail/tabp-organization" },
    ]
    error_message = "us-east-1 の security の組織の trail の管理と読み取りの文が、region と管理アカウントの ID に追従していません。"
  }

  # Macie の Allow は使うリージョンの外を、plan と apply の role の inline policy の Deny で拒む（repository-wide/ADR-0209 決定4）。
  assert {
    condition = [for r in ["plan", "apply"] : [for st in jsondecode(aws_iam_role_policy.this[r].policy).Statement : [st.Effect, st.Action, st.Resource, st.Condition] if(st.Effect == "Deny" && contains(flatten([try(st.Action, [])]), "macie2:GetMacieSession"))]] == [
      [["Deny", ["macie2:DescribeOrganizationConfiguration", "macie2:GetMacieSession"], "*", { StringNotEquals = { "aws:RequestedRegion" = ["us-east-1"] } }]],
      [["Deny", ["macie2:DescribeOrganizationConfiguration", "macie2:GetMacieSession", "macie2:UpdateOrganizationConfiguration"], "*", { StringNotEquals = { "aws:RequestedRegion" = ["us-east-1"] } }]],
    ]
    error_message = "provider の region が us-east-1 のとき、plan と apply の role の inline policy に、Macie の Action を使うリージョンの外で拒む Deny が1つずつありません。"
  }

  assert {
    condition = jsonencode([for p in [aws_iam_policy.security_tooling[0], aws_iam_policy.security_tooling_read[0]] : [for st in jsondecode(p.policy).Statement : [st.Sid, st.Effect, st.Action, st.Resource, try(st.Condition, null)] if length([for a in flatten([st.Action]) : a if startswith(a, "guardduty:")]) > 0]]) == jsonencode([
      [
        ["GuarddutyCreatePublishingDestination", "Allow", "guardduty:CreatePublishingDestination", "*", { Null = { "aws:TagKeys" = "true" } }],
        ["ManageFindingPublishingDestinations", "Allow", ["guardduty:DeletePublishingDestination", "guardduty:UpdatePublishingDestination"], ["arn:aws:guardduty:us-east-1:123456789012:detector/*/publishingdestination/*"], null],
      ],
      [
        ["ReadFindingPublishingDestinations", "Allow", "guardduty:DescribePublishingDestination", ["arn:aws:guardduty:us-east-1:123456789012:detector/*/publishingdestination/*"], null],
        ["GetGuardDutyDetectors", "Allow", "guardduty:GetDetector", ["arn:aws:guardduty:us-east-1:123456789012:detector/*"], null],
        ["GuarddutyListDetectors", "Allow", "guardduty:ListDetectors", "*", null],
      ],
    ])
    error_message = "provider の region が us-east-1 のとき、GuardDuty の書き出し先の Allow の Resource が、使うリージョン（us-east-1 だけ）を列挙した ARN と * になっていません。"
  }

  assert {
    condition = [for p in [aws_iam_policy.security_tooling[0], aws_iam_policy.security_tooling_read[0]] : [for st in jsondecode(p.policy).Statement : [st.Sid, st.Effect, flatten([st.Action]), st.Resource, try(st.Condition, null)] if strcontains(st.Sid, "ConfigAggregator") || strcontains(st.Sid, "ConfigurationAggregators") || st.Sid == "ListConfigDelegatedAdministrators"]] == [
      [
        ["PutConfigAggregator", "Allow", ["config:PutConfigurationAggregator"], "arn:aws:config:us-east-1:123456789012:config-aggregator/*", { Null = { "aws:TagKeys" = "true" } }],
        ["ListConfigDelegatedAdministrators", "Allow", ["organizations:ListDelegatedAdministrators"], "*", null],
        ["PassConfigAggregatorRole", "Allow", ["iam:PassRole"], "arn:aws:iam::123456789012:role/tabp-security-sec-config-org", { StringEquals = { "iam:PassedToService" = ["config.amazonaws.com"] } }],
      ],
      [
        ["ConfigDescribeConfigurationAggregators", "Allow", ["config:DescribeConfigurationAggregators"], "*", { StringEquals = { "aws:RequestedRegion" = "us-east-1" } }],
        ["ReadConfigAggregatorTags", "Allow", ["config:ListTagsForResource"], "arn:aws:config:us-east-1:123456789012:config-aggregator/*", null],
      ],
    ]
    error_message = "provider の region が us-east-1 のとき、aggregator の4つの文の Resource と条件が、us-east-1 の aggregator と、Config が引き受ける role の1つと、us-east-1 の endpoint への一覧になっていません。"
  }

  assert {
    condition = [for st in jsondecode(aws_iam_policy.security_tooling[0].policy).Statement : [st.Sid, st.Resource] if startswith(st.Sid, "FindingExportDestination")] == [
      ["FindingExportDestinationLocation", "arn:aws:s3:::tabp-log-archive-audit-gd-333333333333-us-east-1-an"],
      ["FindingExportDestinationWrite", "arn:aws:s3:::tabp-log-archive-audit-gd-333333333333-us-east-1-an/AWSLogs/123456789012/GuardDuty/*"],
    ]
    error_message = "provider の region が us-east-1 のとき、書き出し先の Bucket の S3 の文が、us-east-1 の GuardDuty の受けの Bucket を名指していません。"
  }

  # Macie の Allow を、2つの policy の Effect・Action・Resource・Condition の完全一致で比べる。
  assert {
    condition = [for pol in [aws_iam_policy.security_tooling[0], aws_iam_policy.security_tooling_read[0]] : [for st in jsondecode(pol.policy).Statement : [st.Sid, st.Effect, flatten([st.Action]), st.Resource, try(st.Condition, null)] if length([for a in flatten([try(st.Action, []), try(st.NotAction, [])]) : a if startswith(lower(a), "macie2:")]) > 0]] == [
      [
        ["Macie2UpdateOrganizationConfiguration", "Allow", ["macie2:UpdateOrganizationConfiguration"], "*", null],
      ],
      [
        ["Macie2DescribeOrganizationConfiguration", "Allow", ["macie2:DescribeOrganizationConfiguration"], "*", null],
        ["Macie2GetMacieSession", "Allow", ["macie2:GetMacieSession"], "*", null],
      ],
    ]
    error_message = "provider の region が us-east-1 のとき、security-tooling の2つの policy の Macie の文が、組織の設定の更新と、組織の設定・session の読み取りの3つになっていません。"
  }

  # plan と apply の inline policy の Macie の文は Deny だけで、plan の role にも付く読み取りの policy は Macie の書き込みを持たない。
  assert {
    condition = (
      [for r in ["plan", "apply"] : [for st in jsondecode(aws_iam_role_policy.this[r].policy).Statement : [st.Sid, st.Effect] if length([for a in flatten([try(st.Action, []), try(st.NotAction, [])]) : a if startswith(lower(a), "macie2:")]) > 0]] == [[["DenyMacieOutsideUsedRegions", "Deny"]], [["DenyMacieOutsideUsedRegions", "Deny"]]] &&
      toset(flatten([for st in jsondecode(aws_iam_policy.security_tooling_read[0].policy).Statement : [for a in flatten([try(st.Action, []), try(st.NotAction, [])]) : a if startswith(lower(a), "macie2:")]])) == toset(["macie2:DescribeOrganizationConfiguration", "macie2:GetMacieSession"])
    )
    error_message = "provider の region が us-east-1 のとき、plan か apply の inline policy に Deny のほかの Macie の文があるか、読み取りの policy に Macie の読み取りのほかの Action があります。"
  }
  # 使うリージョンが us-east-1 だけなら、組織の analyzer の Resource も us-east-1 の ARN だけになる。
  assert {
    condition = [for pol in [aws_iam_policy.security_tooling[0], aws_iam_policy.security_tooling_read[0]] : [for st in jsondecode(pol.policy).Statement : [st.Sid, st.Effect, flatten([st.Action]), st.Resource, try(st.Condition, null)] if length([for a in flatten([try(st.Action, []), try(st.NotAction, [])]) : a if startswith(lower(a), "access-analyzer:")]) > 0]] == [
      [["CreateOrganizationAnalyzers", "Allow", ["access-analyzer:CreateAnalyzer"], ["arn:aws:access-analyzer:us-east-1:123456789012:analyzer/tabp-organization-external"], null]],
      [["ReadOrganizationAnalyzers", "Allow", ["access-analyzer:GetAnalyzer"], ["arn:aws:access-analyzer:us-east-1:123456789012:analyzer/tabp-organization-external"], null]],
    ]
    error_message = "provider の region が us-east-1 のとき、組織の analyzer の作成と読み取りの Resource が、us-east-1 の analyzer の ARN だけになっていません。"
  }

  # workload の鍵の alias 操作は、alias 側を env の usecase の公開名の完全な ARN に、鍵側を4条件に限る（deployment-identity/ADR-0201 決定13）。
  assert {
    condition = jsonencode([for s in jsondecode(aws_iam_policy.workload.policy).Statement : s if contains(["ManageWorkloadKeyAliases", "ManageWorkloadKeyAliasTargets"], s.Sid)]) == jsonencode([
      { Sid = "ManageWorkloadKeyAliases", Effect = "Allow", Action = ["kms:CreateAlias", "kms:DeleteAlias", "kms:UpdateAlias"], Resource = ["arn:aws:kms:us-east-1:123456789012:alias/tabp-security-ops-notification", "arn:aws:kms:us-east-1:123456789012:alias/tabp-security-sec-cloudtrail-logs", "arn:aws:kms:us-east-1:123456789012:alias/tabp-security-sec-guardduty-dlq", "arn:aws:kms:us-east-1:123456789012:alias/tabp-security-ops-notification-us-east-1"] },
      { Sid = "ManageWorkloadKeyAliasTargets", Effect = "Allow", Action = ["kms:CreateAlias", "kms:DeleteAlias", "kms:UpdateAlias"], Resource = ["arn:aws:kms:us-east-1:123456789012:key/*"], Condition = { Bool = { "kms:MultiRegion" = "false" }, StringEquals = { "kms:KeyOrigin" = "AWS_KMS", "kms:KeySpec" = "SYMMETRIC_DEFAULT", "kms:KeyUsage" = "ENCRYPT_DECRYPT" } } },
    ])
    error_message = "provider の region が us-east-1 の security の workload の鍵の alias 操作の2文が、alias 側の公開名の列挙と鍵側の4条件になっていません。"
  }

  assert {
    condition     = jsonencode([for s in jsondecode(aws_iam_policy.workload_read_2.policy).Statement : s if s.Sid == "DescribeLogArchiveKeys"]) == jsonencode([{ Sid = "DescribeLogArchiveKeys", Effect = "Allow", Action = "kms:DescribeKey", Resource = "arn:aws:kms:us-east-1:333333333333:key/*", Condition = { StringEquals = { "kms:RequestAlias" = ["alias/tabp-log-archive-audit", "alias/tabp-log-archive-ops-ledger"] } } }])
    error_message = "provider の region が us-east-1 の security の log-archive の鍵の DescribeKey が、入力のアカウントと provider の region の key/* と、audit-evidence と記録の鍵の公開名の kms:RequestAlias になっていません。"
  }
}
# aws-cn の security の instance。使うリージョンの集合を持たない partition では、Macie の Allow と Deny を置かない。
run "security_tooling_in_aws_cn" {
  command   = apply
  state_key = "security_tooling_in_aws_cn"

  # access-analyzer の Action（wildcard を含む）を許す Allow の文の全体を、どの policy に在るかを数えて比べる。
  assert {
    condition = length(sort(flatten([for d in concat(
      [for p in [aws_iam_policy.manage, aws_iam_policy.workload, aws_iam_policy.workload_2, aws_iam_policy.workload_3, aws_iam_policy.workload_read, aws_iam_policy.workload_read_2] : p.policy],
      aws_iam_policy.governance[*].policy, aws_iam_policy.governance_2[*].policy, aws_iam_policy.governance_3[*].policy, aws_iam_policy.governance_4[*].policy,
      aws_iam_policy.governance_read[*].policy, aws_iam_policy.governance_read_2[*].policy, aws_iam_policy.governance_read_3[*].policy, aws_iam_policy.members[*].policy,
      aws_iam_policy.audit_evidence[*].policy, aws_iam_policy.audit_evidence_read[*].policy, aws_iam_policy.audit_evidence_2[*].policy, aws_iam_policy.audit_evidence_read_2[*].policy, aws_iam_policy.image_registry[*].policy, aws_iam_policy.image_registry_read[*].policy, [for p in values(aws_iam_policy.image_registry_roles) : p.policy], aws_iam_policy.manage_2[*].policy, aws_iam_policy.boundary_read[*].policy, aws_iam_policy.integration_boundary[*].policy,
      aws_iam_policy.security_tooling[*].policy, aws_iam_policy.security_tooling_read[*].policy,
      [for p in values(aws_iam_policy.replica) : p.policy], [for p in values(aws_iam_policy.boundary) : p.policy],
      [for r in values(aws_iam_role_policy.this) : r.policy], [aws_iam_role_policy.apply_identity.policy],
    ) : [for st in jsondecode(d).Statement : jsonencode(st) if st.Effect == "Allow" && anytrue([for a in flatten([try(st.Action, []), try(st.NotAction, [])]) : can(regex("^(\\*|access-analyzer.*)$", lower(a)))])]]))) == 0
    error_message = "access-analyzer の Action を許す Allow の文が、期待の組（account-baseline の analyzer と、security の組織の analyzer の分）と違います。"
  }

  variables {
    organization = {
      id                       = "o-exampleorg"
      root_arn                 = "arn:aws-cn:organizations::123456789012:root/o-exampleorg/r-ab12"
      management_account_arn   = "arn:aws-cn:organizations::123456789012:account/o-exampleorg/123456789012"
      member_account_arns      = {}
      organizational_unit_arns = {}
      policy_arns              = {}
      policy_types             = []
    }
    name_prefix                  = "tabp-security"
    env                          = "security"
    organization_id              = "o-abcdefghij"
    management_account_id        = "444444444444"
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
    break_glass_arns             = ["arn:aws-cn:iam::123456789012:role/break-glass/tabp-break-glass"]
    log_archive_account_id       = "333333333333"
    state_bucket_arn             = "arn:aws-cn:s3:::tabp-security-tfstate-123456789012-cn-north-1-an"
    state_key_arn                = "arn:aws-cn:kms:cn-north-1:123456789012:key/1234abcd-12ab-34cd-56ef-1234567890ab"
    output_key_arn               = "arn:aws-cn:kms:cn-north-1:123456789012:key/5678abcd-12ab-34cd-56ef-1234567890ab"
    plan_output_bucket_arn       = "arn:aws-cn:s3:::tabp-security-tfplan-123456789012-cn-north-1-an"
    apply_output_bucket_arn      = "arn:aws-cn:s3:::tabp-security-tfapply-123456789012-cn-north-1-an"
  }
  override_data {
    target = data.aws_partition.current
    values = { partition = "aws-cn" }
  }
  override_data {
    target = data.aws_region.current
    values = { region = "cn-north-1" }
  }

  assert {
    condition = [for st in concat(jsondecode(aws_iam_policy.security_tooling[0].policy).Statement, jsondecode(aws_iam_policy.security_tooling_read[0].policy).Statement) : st if contains(["CreateOrganizationTrail", "ManageOrganizationTrail", "ReadOrganizationTrail"], try(st.Sid, ""))] == [
      { Sid = "CreateOrganizationTrail", Effect = "Allow", Action = "cloudtrail:CreateTrail", Resource = "arn:aws-cn:cloudtrail:cn-north-1:444444444444:trail/tabp-organization" },
      { Sid = "ManageOrganizationTrail", Effect = "Allow", Action = ["cloudtrail:StartLogging", "cloudtrail:UpdateTrail"], Resource = "arn:aws-cn:cloudtrail:cn-north-1:444444444444:trail/tabp-organization" },
      { Sid = "ReadOrganizationTrail", Effect = "Allow", Action = ["cloudtrail:GetTrailStatus", "cloudtrail:ListTags"], Resource = "arn:aws-cn:cloudtrail:cn-north-1:444444444444:trail/tabp-organization" },
    ]
    error_message = "aws-cn の security の組織の trail の3文が、partition・region・管理アカウントの ID に追従していません。"
  }
  override_resource {
    target = aws_iam_openid_connect_provider.github
    values = { arn = "arn:aws-cn:iam::123456789012:oidc-provider/token.actions.githubusercontent.com" }
  }

  # 使うリージョンを持たない partition では、Macie の Allow と Deny を置かない。
  assert {
    condition     = alltrue([for d in [aws_iam_policy.security_tooling[0].policy, aws_iam_policy.security_tooling_read[0].policy, aws_iam_role_policy.this["plan"].policy, aws_iam_role_policy.this["apply"].policy] : !strcontains(d, "macie2:") && !strcontains(d, "DenyMacieOutsideUsedRegions")])
    error_message = "aws-cn で、使うリージョンを持たない partition の security の role に、Macie の Allow か Deny があります。"
  }
  # 使うリージョンを持たない partition では、組織の analyzer の文を置かない。
  assert {
    condition     = alltrue([for d in [aws_iam_policy.security_tooling[0].policy, aws_iam_policy.security_tooling_read[0].policy] : !strcontains(d, "access-analyzer:") && !strcontains(d, "organization-external")])
    error_message = "aws-cn で、使うリージョンを持たない partition の security-tooling の policy に、組織の analyzer の文があります。"
  }

  # workload の鍵の alias 操作は、alias 側を env の usecase の公開名の完全な ARN に、鍵側を4条件に限る（deployment-identity/ADR-0201 決定13）。
  assert {
    condition = jsonencode([for s in jsondecode(aws_iam_policy.workload.policy).Statement : s if contains(["ManageWorkloadKeyAliases", "ManageWorkloadKeyAliasTargets"], s.Sid)]) == jsonencode([
      { Sid = "ManageWorkloadKeyAliases", Effect = "Allow", Action = ["kms:CreateAlias", "kms:DeleteAlias", "kms:UpdateAlias"], Resource = ["arn:aws-cn:kms:cn-north-1:123456789012:alias/tabp-security-ops-notification", "arn:aws-cn:kms:cn-north-1:123456789012:alias/tabp-security-sec-cloudtrail-logs", "arn:aws-cn:kms:cn-north-1:123456789012:alias/tabp-security-sec-guardduty-dlq"] },
      { Sid = "ManageWorkloadKeyAliasTargets", Effect = "Allow", Action = ["kms:CreateAlias", "kms:DeleteAlias", "kms:UpdateAlias"], Resource = ["arn:aws-cn:kms:cn-north-1:123456789012:key/*"], Condition = { Bool = { "kms:MultiRegion" = "false" }, StringEquals = { "kms:KeyOrigin" = "AWS_KMS", "kms:KeySpec" = "SYMMETRIC_DEFAULT", "kms:KeyUsage" = "ENCRYPT_DECRYPT" } } },
    ])
    error_message = "aws-cn の security の workload の鍵の alias 操作の2文が、alias 側の公開名の列挙と鍵側の4条件になっていません。"
  }

  assert {
    condition     = jsonencode([for s in jsondecode(aws_iam_policy.workload_read_2.policy).Statement : s if s.Sid == "DescribeLogArchiveKeys"]) == jsonencode([{ Sid = "DescribeLogArchiveKeys", Effect = "Allow", Action = "kms:DescribeKey", Resource = "arn:aws-cn:kms:cn-north-1:333333333333:key/*", Condition = { StringEquals = { "kms:RequestAlias" = ["alias/tabp-log-archive-audit", "alias/tabp-log-archive-ops-ledger"] } } }])
    error_message = "aws-cn の security の log-archive の鍵の DescribeKey が、入力のアカウントと provider の region の key/* と、audit-evidence と記録の鍵の公開名の kms:RequestAlias になっていません。"
  }
}

run "security_tooling_in_security" {
  command = apply

  # access-analyzer の Action（wildcard を含む）を許す Allow の文の全体を、どの policy に在るかを数えて比べる。
  # instance profile の一覧は apply だけに与える。plan に付く policy に置かない（決定14・17）。
  assert {
    condition = length(flatten([for d in concat([aws_iam_policy.workload_read.policy, aws_iam_policy.workload_read_2.policy, aws_iam_role_policy.this["plan"].policy], aws_iam_policy.security_tooling_read[*].policy) : [
      for st in jsondecode(d).Statement : st if st.Effect == "Allow" && contains([for a in flatten([st.Action]) : lower(a)], "iam:listinstanceprofilesforrole")
    ]])) == 0
    error_message = "security の plan の role に付く policy が、iam:ListInstanceProfilesForRole を許しています。"
  }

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
      { Sid = "CreateAnalyzers", Effect = "Allow", Action = "access-analyzer:CreateAnalyzer", Resource = "arn:aws:access-analyzer:*:123456789012:analyzer/tabp-security-external" },
      { Sid = "CreateOrganizationAnalyzers", Effect = "Allow", Action = "access-analyzer:CreateAnalyzer", Resource = ["arn:aws:access-analyzer:ap-northeast-1:123456789012:analyzer/tabp-organization-external", "arn:aws:access-analyzer:us-east-1:123456789012:analyzer/tabp-organization-external"] },
      { Sid = "ReadAnalyzers", Effect = "Allow", Action = "access-analyzer:GetAnalyzer", Resource = "arn:aws:access-analyzer:*:123456789012:analyzer/tabp-security-external" },
      { Sid = "ReadOrganizationAnalyzers", Effect = "Allow", Action = "access-analyzer:GetAnalyzer", Resource = ["arn:aws:access-analyzer:ap-northeast-1:123456789012:analyzer/tabp-organization-external", "arn:aws:access-analyzer:us-east-1:123456789012:analyzer/tabp-organization-external"] },
    ] : jsonencode(st)])
    error_message = "access-analyzer の Action を許す Allow の文が、期待の組（account-baseline の analyzer と、security の組織の analyzer の分）と違います。"
  }

  variables {
    name_prefix                  = "tabp-security"
    env                          = "security"
    organization_id              = "o-abcdefghij"
    management_account_id        = "555555555555"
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
      ] : jsonencode(st)])
    ])
    error_message = "security の apply の role か boundary の共有の Deny が、決定5 から定めた期待値（6文、Sid なし、重複なし）と一致しません。"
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
    error_message = "security の apply の role の Sid が重複しているか、boundary の削除か lockout の迂回の Deny が期待値と違います。"
  }

  assert {
    condition     = [for s in jsondecode(aws_iam_role_policy.this["plan"].policy).Statement : s.Sid] == ["ListBuckets", "ReadBucketConfiguration", "ReadState", "WritePlanOutput", "ReadStateKey", "ReadOutputKey", "SimulatePolicyDocuments", "ReadGitHubProvider", "ReadCiRoles", "ListKeyAliases", "ReadCiPolicies", "DenyBaselineOutsideRegions", "DenyBaselineOutsideUsedRegions", "DenyFindingExportOutsideUsedRegions", "DenyMacieOutsideUsedRegions"]
    error_message = "security の plan の role の inline policy が、統制の構成物の読み取りを含まない固定の一覧と一致していません。"
  }

  assert {
    condition     = length(aws_iam_policy.governance) == 0 && length(aws_iam_policy.governance_2) == 0 && length(aws_iam_policy.members) == 0 && length(aws_iam_policy.governance_read) == 0
    error_message = "security に、統制の customer managed policy が作られています。"
  }

  # apply-workload の alias 側の文は env の usecase の公開名を列挙するので、env ごとに違う。その文は上の assert が env ごとに見る。
  # CloudWatch Logs と metric alarm の文も、その env の usecase が作る構成物の名前を列挙するので env ごとに違い、別の run が見る。
  assert {
    # dev の払い出しの Bucket の Deny（払い出す env だけの1文）は、security には無い。
    condition     = { for k, d in run.no_governance_in_dev.workload_policies : k => merge(jsondecode(replace(d, "tabp-dev", "tabp-security")), { Statement = [for st in jsondecode(replace(d, "tabp-dev", "tabp-security")).Statement : st if(k != "apply-workload" || try(st.Sid, "") != "ManageWorkloadKeyAliases") && !strcontains(jsonencode(st), ":s3:::tabp-svc-") && !contains(["ReadImageRegistryRoles", "ListImageRegistryRoleInstanceProfiles", "ReadWorkloadLogGroups", "DescribeWorkloadMetricFilters", "ReadWorkloadLogDeliveries", "ReadWorkloadLogDeliveryDestinations", "ReadWorkloadLogDeliveryIds", "ReadWorkloadAlarms", "ManageWorkloadLogGroups", "ManageWorkloadMetricFilters", "ManageWorkloadLogDeliverySources", "ManageWorkloadLogDeliveryDestinations", "ManageWorkloadLogDeliveryIds", "ManageWorkloadAlarms"], try(st.Sid, ""))] }) } == { for k, d in output.workload_policies : k => merge(jsondecode(d), { Statement = [for st in jsondecode(d).Statement : st if(k != "apply-workload" || try(st.Sid, "") != "ManageWorkloadKeyAliases") && try(st.Sid, "") != "ReadAccountIdsParameterForWorkload" && !contains(["ReadWorkloadLogGroups", "DescribeWorkloadMetricFilters", "ReadWorkloadLogDeliveries", "ReadWorkloadLogDeliveryDestinations", "ReadWorkloadLogDeliveryIds", "ReadWorkloadAlarms", "ManageWorkloadLogGroups", "ManageWorkloadMetricFilters", "ManageWorkloadLogDeliverySources", "ManageWorkloadLogDeliveryDestinations", "ManageWorkloadLogDeliveryIds", "ManageWorkloadAlarms"], try(st.Sid, ""))] }) }
    error_message = "security の共有の workload の policy と ops-notification の boundary の文書が、dev のもの（management_account_id を渡さない）と、name_prefix と、apply-workload の alias 側の文と、dev の image-registry の push の role の2文と、dev の払い出しの Bucket の Deny と、共有の account-ids の parameter の読みのほかで違います。"
  }

  assert {
    condition = { for k, d in output.workload_policies : k => [for st in jsondecode(d).Statement : st if try(st.Sid, "") == "ReadAccountIdsParameterForWorkload"] if length([for st in jsondecode(d).Statement : st if try(st.Sid, "") == "ReadAccountIdsParameterForWorkload"]) > 0 } == {
      "apply-workload-read-2" = [{ Sid = "ReadAccountIdsParameterForWorkload", Effect = "Allow", Action = "ssm:GetParameter", Resource = "arn:aws:ssm:ap-northeast-1:555555555555:parameter/tabp/organization-baseline/account-ids" }]
    }
    error_message = "security の共有の workload の policy で、dev との比較から外した文が、apply-workload-read-2 の、管理アカウントの共有の account-ids の parameter の読み1つではありません。"
  }

  # security の Logs・alarm は、security-tooling の公開名の Log Group と、trail の5つの事象の alarm、GuardDuty の通知の4つの alarm の
  # provider の region の完全な ARN。配送は持たない（決定13）。
  assert {
    condition = [for st in concat(jsondecode(aws_iam_policy.workload_3.policy).Statement, jsondecode(aws_iam_policy.workload_read_2.policy).Statement) : [st.Sid, st.Action, st.Resource] if contains(["ManageWorkloadLogGroups", "ManageWorkloadMetricFilters", "ManageWorkloadAlarms", "ReadWorkloadLogGroups", "DescribeWorkloadMetricFilters", "ReadWorkloadAlarms"], st.Sid) || startswith(st.Sid, "ManageWorkloadLogDelivery") || startswith(st.Sid, "ReadWorkloadLogDelivery")] == [
      ["ManageWorkloadLogGroups", ["logs:AssociateKmsKey", "logs:CreateLogGroup", "logs:DeleteLogGroup", "logs:DeleteRetentionPolicy", "logs:DisassociateKmsKey", "logs:PutLogGroupDeletionProtection", "logs:PutRetentionPolicy"], ["arn:aws:logs:ap-northeast-1:123456789012:log-group:tabp-security-sec-cloudtrail-logs"]],
      ["ManageWorkloadMetricFilters", ["logs:DeleteMetricFilter", "logs:PutMetricFilter"], ["arn:aws:logs:ap-northeast-1:123456789012:log-group:tabp-security-sec-cloudtrail-logs"]],
      ["ManageWorkloadAlarms", ["cloudwatch:DeleteAlarms", "cloudwatch:PutMetricAlarm"], ["arn:aws:cloudwatch:ap-northeast-1:123456789012:alarm:tabp-security-sec-cloudtrail-logs-assume-root", "arn:aws:cloudwatch:ap-northeast-1:123456789012:alarm:tabp-security-sec-cloudtrail-logs-break-glass-assume-role", "arn:aws:cloudwatch:ap-northeast-1:123456789012:alarm:tabp-security-sec-cloudtrail-logs-break-glass-sign-in", "arn:aws:cloudwatch:ap-northeast-1:123456789012:alarm:tabp-security-sec-cloudtrail-logs-break-glass-switch-role", "arn:aws:cloudwatch:ap-northeast-1:123456789012:alarm:tabp-security-sec-cloudtrail-logs-root-usage", "arn:aws:cloudwatch:ap-northeast-1:123456789012:alarm:tabp-security-sec-guardduty-dlq-failed", "arn:aws:cloudwatch:ap-northeast-1:123456789012:alarm:tabp-security-sec-guardduty-dlq-sent", "arn:aws:cloudwatch:ap-northeast-1:123456789012:alarm:tabp-security-sec-guardduty-failed", "arn:aws:cloudwatch:ap-northeast-1:123456789012:alarm:tabp-security-sec-guardduty-success-rate"]],
      ["ReadWorkloadLogGroups", "logs:ListTagsForResource", ["arn:aws:logs:ap-northeast-1:123456789012:log-group:tabp-security-sec-cloudtrail-logs"]],
      ["DescribeWorkloadMetricFilters", "logs:DescribeMetricFilters", ["arn:aws:logs:ap-northeast-1:123456789012:log-group:tabp-security-sec-cloudtrail-logs"]],
      ["ReadWorkloadAlarms", ["cloudwatch:DescribeAlarms", "cloudwatch:ListTagsForResource"], ["arn:aws:cloudwatch:ap-northeast-1:123456789012:alarm:tabp-security-sec-cloudtrail-logs-assume-root", "arn:aws:cloudwatch:ap-northeast-1:123456789012:alarm:tabp-security-sec-cloudtrail-logs-break-glass-assume-role", "arn:aws:cloudwatch:ap-northeast-1:123456789012:alarm:tabp-security-sec-cloudtrail-logs-break-glass-sign-in", "arn:aws:cloudwatch:ap-northeast-1:123456789012:alarm:tabp-security-sec-cloudtrail-logs-break-glass-switch-role", "arn:aws:cloudwatch:ap-northeast-1:123456789012:alarm:tabp-security-sec-cloudtrail-logs-root-usage", "arn:aws:cloudwatch:ap-northeast-1:123456789012:alarm:tabp-security-sec-guardduty-dlq-failed", "arn:aws:cloudwatch:ap-northeast-1:123456789012:alarm:tabp-security-sec-guardduty-dlq-sent", "arn:aws:cloudwatch:ap-northeast-1:123456789012:alarm:tabp-security-sec-guardduty-failed", "arn:aws:cloudwatch:ap-northeast-1:123456789012:alarm:tabp-security-sec-guardduty-success-rate"]],
    ]
    error_message = "security の Logs・alarm の文が、security-tooling の Log Group と9つの alarm の完全な ARN と期待の Action になっていないか、配送の文があります。"
  }

  # Log Group の文の Resource は、期待の一覧によらず、末尾に `:*` を付けない `log-group:<名前>` だけである（決定13）。
  assert {
    condition     = length([for st in concat(jsondecode(aws_iam_policy.workload_3.policy).Statement, jsondecode(aws_iam_policy.workload_read_2.policy).Statement) : st if contains(["ManageWorkloadLogGroups", "ManageWorkloadMetricFilters", "ReadWorkloadLogGroups", "DescribeWorkloadMetricFilters"], st.Sid)]) == 4 && alltrue(flatten([for st in concat(jsondecode(aws_iam_policy.workload_3.policy).Statement, jsondecode(aws_iam_policy.workload_read_2.policy).Statement) : [for r in st.Resource : can(regex(":log-group:[^:*]+$", r))] if contains(["ManageWorkloadLogGroups", "ManageWorkloadMetricFilters", "ReadWorkloadLogGroups", "DescribeWorkloadMetricFilters"], st.Sid)]))
    error_message = "security の Log Group の文が4つでないか、Resource に末尾の `:*` か `*` を含む要素があります。"
  }

  # 比べる文書の集合が縮むと、上の比較は縮んだまま通る。
  assert {
    condition = output.workload_policies == {
      "apply-workload"            = aws_iam_policy.workload.policy
      "apply-workload-read"       = aws_iam_policy.workload_read.policy
      "apply-workload-2"          = aws_iam_policy.workload_2.policy
      "apply-workload-read-2"     = aws_iam_policy.workload_read_2.policy
      "apply-workload-3"          = aws_iam_policy.workload_3.policy
      "boundary-ops-notification" = aws_iam_policy.boundary["ops-notification"].policy
    } && alltrue([for k, d in run.no_governance_in_dev.workload_policies : strcontains(d, "tabp-dev") if k != "apply-workload-3"])
    error_message = "workload_policies が、env によらず付ける5つの workload の policy と ops-notification の boundary の文書を返していないか、dev の文書（Logs・alarm を持たない dev では Resource \"*\" の文だけになる workload-3 を除く）に name_prefix が現れず置換が空振りしています。"
  }

  assert {
    condition = jsondecode(aws_iam_policy.security_tooling[0].policy).Statement == [
      { Sid = "CreateOrganizationTrail", Effect = "Allow", Action = "cloudtrail:CreateTrail", Resource = "arn:aws:cloudtrail:ap-northeast-1:555555555555:trail/tabp-organization" },
      {
        Sid      = "ManageOrganizationTrail"
        Effect   = "Allow"
        Action   = ["cloudtrail:StartLogging", "cloudtrail:UpdateTrail"]
        Resource = "arn:aws:cloudtrail:ap-northeast-1:555555555555:trail/tabp-organization"
      },
      { Sid = "OrganizationsListAccounts", Effect = "Allow", Action = "organizations:ListAccounts", Resource = "*" },
      { Sid = "OrganizationsListAWSServiceAccessForOrganization", Effect = "Allow", Action = "organizations:ListAWSServiceAccessForOrganization", Resource = "*" },
      { Sid = "ReadCloudTrailServiceLinkedRole", Effect = "Allow", Action = "iam:GetRole", Resource = "arn:aws:iam::123456789012:role/aws-service-role/cloudtrail.amazonaws.com/AWSServiceRoleForCloudTrail" },
      {
        Sid    = "ManageBoundedRoles"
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
        Resource  = ["arn:aws:iam::123456789012:role/tabp-security-sec-*"]
        Condition = { StringEquals = { "iam:PermissionsBoundary" = ["arn:aws:iam::123456789012:policy/tabp-security-ci-boundary-security-tooling"] } }
      },
      {
        Sid       = "PassWorkloadRoles"
        Effect    = "Allow"
        Action    = "iam:PassRole"
        Resource  = ["arn:aws:iam::123456789012:role/tabp-security-sec-*"]
        Condition = { StringEquals = { "iam:PassedToService" = ["cloudtrail.amazonaws.com"] } }
      },
      { Sid = "ListSecurityToolingRoleInstanceProfiles", Effect = "Allow", Action = "iam:ListInstanceProfilesForRole", Resource = ["arn:aws:iam::123456789012:role/tabp-security-sec-audit-reader", "arn:aws:iam::123456789012:role/tabp-security-sec-cloudtrail-logs", "arn:aws:iam::123456789012:role/tabp-security-sec-config-org"] },
      { Sid = "ManageFindingNotificationRule", Effect = "Allow", Action = ["events:DeleteRule", "events:PutRule", "events:RemoveTargets"], Resource = "arn:aws:events:ap-northeast-1:123456789012:rule/tabp-security-sec-guardduty" },
      {
        Sid      = "PutFindingNotificationTarget"
        Effect   = "Allow"
        Action   = "events:PutTargets"
        Resource = "arn:aws:events:ap-northeast-1:123456789012:rule/tabp-security-sec-guardduty"
        Condition = {
          "ForAllValues:ArnEquals" = { "events:TargetArn" = ["arn:aws:sns:ap-northeast-1:123456789012:tabp-security-ops-notification"] }
          Null                     = { "events:TargetArn" = "false" }
        }
      },
      { Sid = "ManageFindingNotificationQueue", Effect = "Allow", Action = ["sqs:CreateQueue", "sqs:DeleteQueue", "sqs:SetQueueAttributes"], Resource = "arn:aws:sqs:ap-northeast-1:123456789012:tabp-security-sec-guardduty-dlq" },
      { Sid = "GuarddutyCreatePublishingDestination", Effect = "Allow", Action = "guardduty:CreatePublishingDestination", Resource = "*", Condition = { Null = { "aws:TagKeys" = "true" } } },
      { Sid = "ManageFindingPublishingDestinations", Effect = "Allow", Action = ["guardduty:DeletePublishingDestination", "guardduty:UpdatePublishingDestination"], Resource = ["arn:aws:guardduty:ap-northeast-1:123456789012:detector/*/publishingdestination/*", "arn:aws:guardduty:us-east-1:123456789012:detector/*/publishingdestination/*"] },
      { Sid = "FindingExportDestinationLocation", Effect = "Allow", Action = "s3:GetBucketLocation", Resource = "arn:aws:s3:::tabp-log-archive-audit-gd-333333333333-ap-northeast-1-an" },
      { Sid = "FindingExportDestinationWrite", Effect = "Allow", Action = "s3:PutObject", Resource = "arn:aws:s3:::tabp-log-archive-audit-gd-333333333333-ap-northeast-1-an/AWSLogs/123456789012/GuardDuty/*" },
      { Sid = "Macie2UpdateOrganizationConfiguration", Effect = "Allow", Action = "macie2:UpdateOrganizationConfiguration", Resource = "*" },
      { Sid = "CreateOrganizationAnalyzers", Effect = "Allow", Action = "access-analyzer:CreateAnalyzer", Resource = ["arn:aws:access-analyzer:ap-northeast-1:123456789012:analyzer/tabp-organization-external", "arn:aws:access-analyzer:us-east-1:123456789012:analyzer/tabp-organization-external"] },
      { Sid = "PutConfigAggregator", Effect = "Allow", Action = "config:PutConfigurationAggregator", Resource = "arn:aws:config:ap-northeast-1:123456789012:config-aggregator/*", Condition = { Null = { "aws:TagKeys" = "true" } } },
      { Sid = "ListConfigDelegatedAdministrators", Effect = "Allow", Action = "organizations:ListDelegatedAdministrators", Resource = "*" },
      {
        Sid       = "PassConfigAggregatorRole"
        Effect    = "Allow"
        Action    = "iam:PassRole"
        Resource  = "arn:aws:iam::123456789012:role/tabp-security-sec-config-org"
        Condition = { StringEquals = { "iam:PassedToService" = ["config.amazonaws.com"] } }
      },
    ] && aws_iam_policy.security_tooling[0].name == "tabp-security-ci-apply-security-tooling"
    error_message = "security-tooling の管理の policy が、組織の trail の作成（作成専用の文）と、管理アカウントの組織の trail の logging の開始・更新と、組織の trail を作る主体の組織と CloudTrail の SLR の読みと、security-tooling の接頭辞と boundary に限った role の書き込みと CloudTrail への PassRole と、finding の通知の rule・target・dead-letter queue の管理と、使うリージョンの finding の書き出し先の作成・更新・削除と、Macie の組織の設定の更新と、使うリージョンの組織の analyzer の作成と、aggregator の Put と、Config が引き受ける role 1つの Config への PassRole になっていません。"
  }

  assert {
    condition = jsondecode(aws_iam_policy.security_tooling_read[0].policy).Statement == [
      { Sid = "ReadSecurityToolingRoles", Effect = "Allow", Action = ["iam:GetRole", "iam:GetRolePolicy", "iam:ListAttachedRolePolicies", "iam:ListRolePolicies"], Resource = ["arn:aws:iam::123456789012:role/tabp-security-sec-audit-reader", "arn:aws:iam::123456789012:role/tabp-security-sec-cloudtrail-logs", "arn:aws:iam::123456789012:role/tabp-security-sec-config-org"] },
      { Sid = "ReadOrganizationTrail", Effect = "Allow", Action = ["cloudtrail:GetTrailStatus", "cloudtrail:ListTags"], Resource = "arn:aws:cloudtrail:ap-northeast-1:555555555555:trail/tabp-organization" },
      { Sid = "CloudtrailDescribeTrails", Effect = "Allow", Action = "cloudtrail:DescribeTrails", Resource = "*" },
      { Sid = "ReadFindingNotificationRule", Effect = "Allow", Action = ["events:DescribeRule", "events:ListTagsForResource", "events:ListTargetsByRule"], Resource = "arn:aws:events:ap-northeast-1:123456789012:rule/tabp-security-sec-guardduty" },
      { Sid = "ReadFindingNotificationQueue", Effect = "Allow", Action = ["sqs:GetQueueAttributes", "sqs:ListQueueTags"], Resource = "arn:aws:sqs:ap-northeast-1:123456789012:tabp-security-sec-guardduty-dlq" },
      { Sid = "ReadFindingPublishingDestinations", Effect = "Allow", Action = "guardduty:DescribePublishingDestination", Resource = ["arn:aws:guardduty:ap-northeast-1:123456789012:detector/*/publishingdestination/*", "arn:aws:guardduty:us-east-1:123456789012:detector/*/publishingdestination/*"] },
      { Sid = "GetGuardDutyDetectors", Effect = "Allow", Action = "guardduty:GetDetector", Resource = ["arn:aws:guardduty:ap-northeast-1:123456789012:detector/*", "arn:aws:guardduty:us-east-1:123456789012:detector/*"] },
      { Sid = "GuarddutyListDetectors", Effect = "Allow", Action = "guardduty:ListDetectors", Resource = "*" },
      { Sid = "Macie2DescribeOrganizationConfiguration", Effect = "Allow", Action = "macie2:DescribeOrganizationConfiguration", Resource = "*" },
      { Sid = "Macie2GetMacieSession", Effect = "Allow", Action = "macie2:GetMacieSession", Resource = "*" },
      { Sid = "ReadOrganizationAnalyzers", Effect = "Allow", Action = "access-analyzer:GetAnalyzer", Resource = ["arn:aws:access-analyzer:ap-northeast-1:123456789012:analyzer/tabp-organization-external", "arn:aws:access-analyzer:us-east-1:123456789012:analyzer/tabp-organization-external"] },
      { Sid = "ConfigDescribeConfigurationAggregators", Effect = "Allow", Action = "config:DescribeConfigurationAggregators", Resource = "*", Condition = { StringEquals = { "aws:RequestedRegion" = "ap-northeast-1" } } },
      { Sid = "ReadConfigAggregatorTags", Effect = "Allow", Action = "config:ListTagsForResource", Resource = "arn:aws:config:ap-northeast-1:123456789012:config-aggregator/*" },
    ] && aws_iam_policy.security_tooling_read[0].name == "tabp-security-ci-apply-security-tooling-read"
    error_message = "security-tooling の読み取りの policy が、組織の trail の状態と tag の読み取りと DescribeTrails と、finding の通知の rule と dead-letter queue の読み取りと、使うリージョンの finding の書き出し先と detector の読み取りと、Macie の組織の設定と session の読み取りと、使うリージョンの組織の analyzer の読み取りと、aggregator の一覧と tag の読み取りになっていません。"
  }

  # 書き出し先の Allow は ARN の region を `*` にするので、plan と apply の role の inline policy の Deny が使うリージョンに限る。
  assert {
    condition = [for r in ["plan", "apply"] : [for st in jsondecode(aws_iam_role_policy.this[r].policy).Statement : [st.Effect, st.Action, st.Resource, st.Condition] if(st.Effect == "Deny" && contains(flatten([try(st.Action, [])]), "guardduty:GetDetector"))]] == [
      [["Deny", ["guardduty:DescribePublishingDestination", "guardduty:GetDetector", "guardduty:ListDetectors"], "*", { StringNotEquals = { "aws:RequestedRegion" = ["ap-northeast-1", "us-east-1"] } }]],
      [["Deny", ["guardduty:CreatePublishingDestination", "guardduty:DeletePublishingDestination", "guardduty:DescribePublishingDestination", "guardduty:GetDetector", "guardduty:ListDetectors", "guardduty:UpdatePublishingDestination"], "*", { StringNotEquals = { "aws:RequestedRegion" = ["ap-northeast-1", "us-east-1"] } }]],
    ]
    error_message = "plan と apply の role の inline policy に、GuardDuty の書き出し先の Action を使うリージョンの外で拒む Deny が1つずつありません。"
  }

  # Macie の Allow は使うリージョンの外を、plan と apply の role の inline policy の Deny で拒む（repository-wide/ADR-0209 決定4）。
  assert {
    condition = [for r in ["plan", "apply"] : [for st in jsondecode(aws_iam_role_policy.this[r].policy).Statement : [st.Effect, st.Action, st.Resource, st.Condition] if(st.Effect == "Deny" && contains(flatten([try(st.Action, [])]), "macie2:GetMacieSession"))]] == [
      [["Deny", ["macie2:DescribeOrganizationConfiguration", "macie2:GetMacieSession"], "*", { StringNotEquals = { "aws:RequestedRegion" = ["ap-northeast-1", "us-east-1"] } }]],
      [["Deny", ["macie2:DescribeOrganizationConfiguration", "macie2:GetMacieSession", "macie2:UpdateOrganizationConfiguration"], "*", { StringNotEquals = { "aws:RequestedRegion" = ["ap-northeast-1", "us-east-1"] } }]],
    ]
    error_message = "plan と apply の role の inline policy に、Macie の Action を使うリージョンの外で拒む Deny が1つずつありません。"
  }

  # security の2つの boundary の Deny は、apply の role の Deny から宣言の apply_only_denies と env_only_apply_denies の security の分を
  # 除いたものと同じ文である（決定5・15、PLAN-AWP-05）。
  assert {
    condition = alltrue([for k, b in aws_iam_policy.boundary : toset([for st in jsondecode(b.policy).Statement : jsonencode(st) if st.Effect == "Deny"]) == toset(concat(
      [for st in jsondecode(aws_iam_role_policy.this["apply"].policy).Statement : jsonencode(st) if st.Effect == "Deny" && !contains(keys(st), "Sid")],
      [
        for st in [for x in jsondecode(aws_iam_role_policy.this["apply"].policy).Statement : x if contains(keys(x), "Sid")] : jsonencode(st)
        if st.Effect == "Deny" && !contains(concat(jsondecode(file("../../../../conftest/plan/decl.json")).policy_plan.deployment_identity.workload.apply_only_denies, jsondecode(file("../../../../conftest/plan/decl.json")).policy_plan.deployment_identity.workload.env_only_apply_denies["security"]), st.Sid)
      ],
    ))]) && length(aws_iam_policy.boundary) == 2
    error_message = "security の boundary の Deny が、apply の role の Deny（conftest/plan/decl.json の apply_only_denies と env_only_apply_denies の security の分を除く）と同じ文になっていません。"
  }

  # aggregator と、Config が引き受ける role を指す文は、security-tooling の2つの policy のほかに置かない。ほかの policy の
  # PassRole に当たる Allow は、渡し先を StringEquals で限り、Config へ渡すのは service-linked role の1つだけである
  # （account-baseline の recorder）。
  assert {
    condition = alltrue([
      for d in concat(
        [for p in [aws_iam_policy.manage, aws_iam_policy.workload, aws_iam_policy.workload_2, aws_iam_policy.workload_3, aws_iam_policy.workload_read, aws_iam_policy.workload_read_2] : p.policy],
        aws_iam_policy.governance[*].policy, aws_iam_policy.governance_2[*].policy, aws_iam_policy.governance_3[*].policy, aws_iam_policy.governance_4[*].policy,
        aws_iam_policy.governance_read[*].policy, aws_iam_policy.governance_read_2[*].policy, aws_iam_policy.governance_read_3[*].policy, aws_iam_policy.members[*].policy,
        aws_iam_policy.audit_evidence[*].policy, aws_iam_policy.audit_evidence_read[*].policy, aws_iam_policy.audit_evidence_2[*].policy, aws_iam_policy.audit_evidence_read_2[*].policy, aws_iam_policy.image_registry[*].policy, aws_iam_policy.image_registry_read[*].policy, [for p in values(aws_iam_policy.image_registry_roles) : p.policy], aws_iam_policy.manage_2[*].policy, aws_iam_policy.boundary_read[*].policy, aws_iam_policy.integration_boundary[*].policy,
        [for p in values(aws_iam_policy.replica) : p.policy], [for p in values(aws_iam_policy.boundary) : p.policy],
        [for r in values(aws_iam_role_policy.this) : r.policy], [aws_iam_role_policy.apply_identity.policy],
        ) : alltrue([
          for st in jsondecode(d).Statement : alltrue([for a in flatten([try(st.Action, []), try(st.NotAction, [])]) : !strcontains(lower(a), "aggregat")]) && alltrue([for r in flatten([try(st.Resource, []), try(st.NotResource, [])]) : !strcontains(lower(r), ":config-aggregator/") && !strcontains(lower(r), "-sec-config-org")]) && (
            st.Effect != "Allow" || !anytrue([for a in flatten([try(st.Action, []), try(st.NotAction, [])]) : can(regex("^(\\*|iam:(\\*|pass.*))$", lower(a)))]) || (
              keys(try(st.Condition, {})) == ["StringEquals"] && length(flatten([try(st.Condition.StringEquals["iam:PassedToService"], [])])) > 0 && (
                !contains(flatten([st.Condition.StringEquals["iam:PassedToService"]]), "config.amazonaws.com") ||
                [flatten([st.Resource]), st.Condition] == [["arn:aws:iam::123456789012:role/aws-service-role/config.amazonaws.com/AWSServiceRoleForConfig"], { StringEquals = { "iam:PassedToService" = "config.amazonaws.com" } }]
              )
            )
          )
      ])
    ])
    error_message = "security で、security-tooling の2つの policy のほかの policy に、aggregator か Config が引き受ける role を指す文が在るか、PassRole に当たる Allow が、渡し先を StringEquals で限っていないか、service-linked role のほかの role を Config へ渡します。"
  }

  # 削除と tag の書き込みと、source の状態の読み取りは与えない。sort は list を返すので、右辺の型を揃える。
  assert {
    condition = sort(distinct(flatten([for p in [aws_iam_policy.security_tooling[0], aws_iam_policy.security_tooling_read[0]] : [for st in jsondecode(p.policy).Statement : [for a in flatten([st.Action]) : a if startswith(lower(a), "config:")]]]))) == tolist([
      "config:DescribeConfigurationAggregators", "config:ListTagsForResource", "config:PutConfigurationAggregator",
    ])
    error_message = "security-tooling の2つの policy の config の Action が、aggregator の Put・一覧・tag の読み取りの3つのちょうどではありません（削除と tag の書き込みを与えない）。"
  }

  # 組織の analyzer の削除と tag の書き込みは与えない（決定18）。Action を拒む Deny を置かないので、組織の analyzer の ARN を
  # security-tooling の2つの policy のほかに置かない。
  assert {
    condition = (
      sort(distinct(flatten([for p in [aws_iam_policy.security_tooling[0], aws_iam_policy.security_tooling_read[0]] : [for st in jsondecode(p.policy).Statement : [for a in flatten([st.Action]) : a if startswith(lower(a), "access-analyzer:")]]]))) == tolist(["access-analyzer:CreateAnalyzer", "access-analyzer:GetAnalyzer"]) &&
      alltrue([
        for d in concat(
          [for p in [aws_iam_policy.manage, aws_iam_policy.workload, aws_iam_policy.workload_2, aws_iam_policy.workload_3, aws_iam_policy.workload_read, aws_iam_policy.workload_read_2] : p.policy],
          aws_iam_policy.audit_evidence[*].policy, aws_iam_policy.audit_evidence_read[*].policy, aws_iam_policy.audit_evidence_2[*].policy, aws_iam_policy.audit_evidence_read_2[*].policy, aws_iam_policy.image_registry[*].policy, aws_iam_policy.image_registry_read[*].policy, [for p in values(aws_iam_policy.image_registry_roles) : p.policy], aws_iam_policy.manage_2[*].policy, aws_iam_policy.boundary_read[*].policy, aws_iam_policy.integration_boundary[*].policy,
          [for p in values(aws_iam_policy.replica) : p.policy], [for p in values(aws_iam_policy.boundary) : p.policy],
          [for r in values(aws_iam_role_policy.this) : r.policy], [aws_iam_role_policy.apply_identity.policy],
        ) : !strcontains(d, "organization-external")
      ])
    )
    error_message = "security-tooling の2つの policy の access-analyzer の Action が、組織の analyzer の作成と読み取りの2つのちょうどではないか、組織の analyzer の ARN がほかの policy に在ります。"
  }

  # Config へ渡せる role は、名前を名指した1つだけである。接頭辞の PassRole の渡し先に Config を足さない。
  assert {
    condition = [for st in jsondecode(aws_iam_policy.security_tooling[0].policy).Statement : [st.Sid, st.Resource, st.Condition] if contains(flatten([st.Action]), "iam:PassRole")] == [
      ["PassWorkloadRoles", ["arn:aws:iam::123456789012:role/tabp-security-sec-*"], { StringEquals = { "iam:PassedToService" = ["cloudtrail.amazonaws.com"] } }],
      ["PassConfigAggregatorRole", "arn:aws:iam::123456789012:role/tabp-security-sec-config-org", { StringEquals = { "iam:PassedToService" = ["config.amazonaws.com"] } }],
    ]
    error_message = "security-tooling の管理の policy の PassRole が、接頭辞の role の CloudTrail への文と、Config が引き受ける role 1つの Config への文の2つになっていません。"
  }

  # IAM は Action の大文字と小文字を区別しないので、小文字にそろえて比べる。
  assert {
    condition = alltrue([
      for d in concat(
        [for p in [aws_iam_policy.manage, aws_iam_policy.workload, aws_iam_policy.workload_2, aws_iam_policy.workload_3, aws_iam_policy.workload_read, aws_iam_policy.workload_read_2] : p.policy],
        aws_iam_policy.governance[*].policy, aws_iam_policy.governance_2[*].policy, aws_iam_policy.governance_3[*].policy, aws_iam_policy.governance_4[*].policy,
        aws_iam_policy.governance_read[*].policy, aws_iam_policy.governance_read_2[*].policy, aws_iam_policy.governance_read_3[*].policy, aws_iam_policy.members[*].policy,
        aws_iam_policy.audit_evidence[*].policy, aws_iam_policy.audit_evidence_read[*].policy, aws_iam_policy.audit_evidence_2[*].policy, aws_iam_policy.audit_evidence_read_2[*].policy, aws_iam_policy.image_registry[*].policy, aws_iam_policy.image_registry_read[*].policy, [for p in values(aws_iam_policy.image_registry_roles) : p.policy], aws_iam_policy.manage_2[*].policy, aws_iam_policy.boundary_read[*].policy, aws_iam_policy.integration_boundary[*].policy,
        [for p in values(aws_iam_policy.replica) : p.policy], [for p in values(aws_iam_policy.boundary) : p.policy],
        [for r in values(aws_iam_role_policy.this) : r.policy], [aws_iam_role_policy.apply_identity.policy],
      ) : alltrue([for st in jsondecode(d).Statement : alltrue([for a in flatten([try(st.Action, []), try(st.NotAction, [])]) : !startswith(lower(a), "events:") && !startswith(lower(a), "sqs:")])])
    ])
    error_message = "security で、events か sqs の Action が、security-tooling の2つの policy のほかの policy に在ります。"
  }

  # sort は list を返すので、右辺の型を揃える。
  assert {
    condition = sort(distinct(flatten([for p in [aws_iam_policy.security_tooling[0], aws_iam_policy.security_tooling_read[0]] : [for st in jsondecode(p.policy).Statement : [for a in flatten([st.Action]) : a if startswith(a, "events:") || startswith(a, "sqs:")]]]))) == tolist([
      "events:DeleteRule", "events:DescribeRule", "events:ListTagsForResource", "events:ListTargetsByRule", "events:PutRule", "events:PutTargets", "events:RemoveTargets",
      "sqs:CreateQueue", "sqs:DeleteQueue", "sqs:GetQueueAttributes", "sqs:ListQueueTags", "sqs:SetQueueAttributes",
    ])
    error_message = "security-tooling の2つの policy の events と sqs の Action が、finding の通知に要る 12 のちょうどではありません（message の読み・削除・移動・送信、queue の権限と tag の書き込みなどを与えない）。"
  }

  assert {
    condition = (
      { for k, p in aws_iam_policy.boundary : k => p.name } == { "ops-notification" = "tabp-security-ci-boundary-ops-notification", "security-tooling" = "tabp-security-ci-boundary-security-tooling" } &&
      jsondecode(aws_iam_policy.boundary["security-tooling"].policy).Statement == concat(
        [
          { Sid = "WriteTrailLogs", Effect = "Allow", Action = ["logs:CreateLogStream", "logs:PutLogEvents"], Resource = ["arn:aws:logs:ap-northeast-1:123456789012:log-group:tabp-security-sec-cloudtrail-logs:log-stream:123456789012_CloudTrail_*", "arn:aws:logs:ap-northeast-1:123456789012:log-group:tabp-security-sec-cloudtrail-logs:log-stream:o-abcdefghij_*_CloudTrail_*"] },
          {
            Sid       = "UseKeysViaLogs"
            Effect    = "Allow"
            Action    = ["kms:Decrypt", "kms:DescribeKey", "kms:Encrypt", "kms:GenerateDataKey", "kms:GenerateDataKeyPair", "kms:GenerateDataKeyPairWithoutPlaintext", "kms:GenerateDataKeyWithoutPlaintext", "kms:ReEncryptFrom", "kms:ReEncryptTo"]
            Resource  = "arn:aws:kms:ap-northeast-1:123456789012:key/*"
            Condition = { StringEquals = { "kms:ViaService" = "logs.ap-northeast-1.amazonaws.com" } }
          },
          { Sid = "DescribeOrganization", Effect = "Allow", Action = "organizations:DescribeOrganization", Resource = "*" },
          { Sid = "ListAWSServiceAccessForOrganization", Effect = "Allow", Action = "organizations:ListAWSServiceAccessForOrganization", Resource = "*" },
          { Sid = "ListAccounts", Effect = "Allow", Action = "organizations:ListAccounts", Resource = "*" },
          { Sid = "ListDelegatedAdministrators", Effect = "Allow", Action = "organizations:ListDelegatedAdministrators", Resource = "*" },
          { Sid = "ReadArchiveBucket", Effect = "Allow", Action = ["s3:ListBucket", "s3:ListBucketVersions"], Resource = "arn:aws:s3:::tabp-log-archive-audit-333333333333-ap-northeast-1-an" },
          { Sid = "ReadArchiveObjects", Effect = "Allow", Action = ["s3:GetObject", "s3:GetObjectVersion"], Resource = "arn:aws:s3:::tabp-log-archive-audit-333333333333-ap-northeast-1-an/AWSLogs/*" },
          {
            Sid       = "DecryptArchiveViaS3"
            Effect    = "Allow"
            Action    = "kms:Decrypt"
            Resource  = "arn:aws:kms:ap-northeast-1:333333333333:key/*"
            Condition = { StringEquals = { "kms:ViaService" = "s3.ap-northeast-1.amazonaws.com" } }
          },
        ],
        [for st in jsondecode(aws_iam_policy.boundary["ops-notification"].policy).Statement : st if st.Effect == "Deny"],
      ) &&
      output.permissions_boundary_arns == { "ops-notification" = "arn:aws:iam::123456789012:policy/tabp-security-ci-boundary-ops-notification", "security-tooling" = "arn:aws:iam::123456789012:policy/tabp-security-ci-boundary-security-tooling" }
    )
    error_message = "security の security-tooling の boundary が、provider の region の security-tooling の Log Group への配送と、CloudWatch Logs を経た鍵の利用と、組織の4つの読み取り（Action ごとの文）と、log-archive の保管庫の読み取りと S3 を経た復号と、ops-notification と同じ Deny になっていないか、出力に2つの boundary がありません。"
  }

  assert {
    condition = [
      one([for s in jsondecode(aws_iam_policy.manage.policy).Statement : s.Condition if s.Sid == "AttachApplyWorkloadPolicy"]),
      one([for s in jsondecode(aws_iam_policy.manage.policy).Statement : s.Condition if s.Sid == "AttachPlanReadPolicy"]),
      one([for s in jsondecode(aws_iam_role_policy.apply_identity.policy).Statement : s.Condition if s.Sid == "AttachApplyIdentityPolicies"]),
      ] == [
      { ArnEquals = { "iam:PolicyARN" = [for n in ["workload", "workload-read", "workload-2", "workload-read-2", "workload-3", "security-tooling", "security-tooling-read"] : "arn:aws:iam::123456789012:policy/tabp-security-ci-apply-${n}"] } },
      { ArnEquals = { "iam:PolicyARN" = [for n in ["workload-read", "workload-read-2", "security-tooling-read"] : "arn:aws:iam::123456789012:policy/tabp-security-ci-apply-${n}"] } },
      { ArnEquals = { "iam:PolicyARN" = ["arn:aws:iam::123456789012:policy/tabp-security-ci-apply-identity-manage"] } },
    ]
    error_message = "security で apply-identity が付けてよい policy に、security-tooling の管理（apply）と読み取り（apply と plan）が足されていないか、ほかの policy が変わっています。"
  }

  assert {
    condition = [for r in ["apply_identity", "apply", "plan"] : jsonencode(tolist(aws_iam_role_policy_attachments_exclusive.this[r].policy_arns))] == [
      jsonencode(["arn:aws:iam::123456789012:policy/tabp-security-ci-apply-identity-manage"]),
      jsonencode(sort([for n in ["workload", "workload-2", "workload-3", "workload-read", "workload-read-2", "security-tooling", "security-tooling-read"] : "arn:aws:iam::123456789012:policy/tabp-security-ci-apply-${n}"])),
      jsonencode(sort([for n in ["workload-read", "workload-read-2", "security-tooling-read"] : "arn:aws:iam::123456789012:policy/tabp-security-ci-apply-${n}"])),
    ]
    error_message = "security の role の managed policy が、apply-identity は manage、apply は workload と security-tooling の管理と読み取り、plan は workload と security-tooling の読み取りになっていません。"
  }

  assert {
    condition = [
      [aws_iam_role_policy_attachment.security_tooling[0].role, aws_iam_role_policy_attachment.security_tooling[0].policy_arn],
      [aws_iam_role_policy_attachment.security_tooling_read[0].role, aws_iam_role_policy_attachment.security_tooling_read[0].policy_arn],
      [aws_iam_role_policy_attachment.plan_security_tooling_read[0].role, aws_iam_role_policy_attachment.plan_security_tooling_read[0].policy_arn],
    ] == [[aws_iam_role.this["apply"].name, aws_iam_policy.security_tooling[0].arn], [aws_iam_role.this["apply"].name, aws_iam_policy.security_tooling_read[0].arn], [aws_iam_role.this["plan"].name, aws_iam_policy.security_tooling_read[0].arn]]
    error_message = "security-tooling の管理の policy が apply の role に、読み取りの policy が apply と plan の role に付いていません。"
  }

  assert {
    condition = (
      length(aws_iam_policy.image_registry) + length(aws_iam_policy.image_registry_read) == 0 &&
      length(aws_iam_role_policy_attachment.image_registry) + length(aws_iam_role_policy_attachment.image_registry_read) + length(aws_iam_role_policy_attachment.plan_image_registry_read) == 0 &&
      !contains(keys(aws_iam_policy.boundary), "image-registry") &&
      !anytrue([for r in ["apply", "plan"] : anytrue([for a in aws_iam_role_policy_attachments_exclusive.this[r].policy_arns : strcontains(a, "image-registry")])]) &&
      !strcontains(aws_iam_role_policy.apply_identity.policy, "image-registry")
    )
    error_message = "security に、image-registry の policy か boundary か付与が在るか、apply-identity が付けてよい policy に image-registry の policy が載っています（dev・stg・prd・sandbox にだけ置く）。"
  }

  # plan と apply の inline policy の Macie の文は Deny だけで、plan の role にも付く読み取りの policy は Macie の書き込みを持たない。
  assert {
    condition = (
      [for r in ["plan", "apply"] : [for st in jsondecode(aws_iam_role_policy.this[r].policy).Statement : [st.Sid, st.Effect] if length([for a in flatten([try(st.Action, []), try(st.NotAction, [])]) : a if startswith(lower(a), "macie2:")]) > 0]] == [[["DenyMacieOutsideUsedRegions", "Deny"]], [["DenyMacieOutsideUsedRegions", "Deny"]]] &&
      toset(flatten([for st in jsondecode(aws_iam_policy.security_tooling_read[0].policy).Statement : [for a in flatten([try(st.Action, []), try(st.NotAction, [])]) : a if startswith(lower(a), "macie2:")]])) == toset(["macie2:DescribeOrganizationConfiguration", "macie2:GetMacieSession"])
    )
    error_message = "plan か apply の inline policy に Deny のほかの Macie の文があるか、読み取りの policy に Macie の読み取りのほかの Action があります。"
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
    error_message = "security_tooling_in_security: role に付く managed policy のどれかが、GuardDuty の SLR の文を数える policy の集合に無く、走査から漏れます。"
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
    error_message = "security_tooling_in_security: GuardDuty の SLR を名指す文が、role ごとの期待と違います。"
  }

  # workload の鍵の alias 操作は、alias 側を env の usecase の公開名の完全な ARN に、鍵側を4条件に限る（deployment-identity/ADR-0201 決定13）。
  assert {
    condition = jsonencode([for s in jsondecode(aws_iam_policy.workload.policy).Statement : s if contains(["ManageWorkloadKeyAliases", "ManageWorkloadKeyAliasTargets"], s.Sid)]) == jsonencode([
      { Sid = "ManageWorkloadKeyAliases", Effect = "Allow", Action = ["kms:CreateAlias", "kms:DeleteAlias", "kms:UpdateAlias"], Resource = ["arn:aws:kms:ap-northeast-1:123456789012:alias/tabp-security-ops-notification", "arn:aws:kms:ap-northeast-1:123456789012:alias/tabp-security-sec-cloudtrail-logs", "arn:aws:kms:ap-northeast-1:123456789012:alias/tabp-security-sec-guardduty-dlq", "arn:aws:kms:us-east-1:123456789012:alias/tabp-security-ops-notification-us-east-1"] },
      { Sid = "ManageWorkloadKeyAliasTargets", Effect = "Allow", Action = ["kms:CreateAlias", "kms:DeleteAlias", "kms:UpdateAlias"], Resource = ["arn:aws:kms:ap-northeast-1:123456789012:key/*", "arn:aws:kms:us-east-1:123456789012:key/*"], Condition = { Bool = { "kms:MultiRegion" = "false" }, StringEquals = { "kms:KeyOrigin" = "AWS_KMS", "kms:KeySpec" = "SYMMETRIC_DEFAULT", "kms:KeyUsage" = "ENCRYPT_DECRYPT" } } },
    ])
    error_message = "security の workload の鍵の alias 操作の2文が、alias 側の公開名の列挙と鍵側の4条件になっていません。"
  }

  assert {
    condition     = jsonencode([for s in jsondecode(aws_iam_policy.workload_read_2.policy).Statement : s if s.Sid == "DescribeLogArchiveKeys"]) == jsonencode([{ Sid = "DescribeLogArchiveKeys", Effect = "Allow", Action = "kms:DescribeKey", Resource = "arn:aws:kms:ap-northeast-1:333333333333:key/*", Condition = { StringEquals = { "kms:RequestAlias" = ["alias/tabp-log-archive-audit", "alias/tabp-log-archive-ops-ledger"] } } }])
    error_message = "security の log-archive の鍵の DescribeKey が、入力のアカウントと provider の region の key/* と、audit-evidence と記録の鍵の公開名の kms:RequestAlias になっていません。"
  }

  # 上の Statement の比較と併せて、security-tooling の2つの policy と boundary の文書の全体を期待値と照合する（トップレベルは
  # Version と Statement だけ）。
  assert {
    condition     = alltrue([for d in [aws_iam_policy.security_tooling[0].policy, aws_iam_policy.security_tooling_read[0].policy, aws_iam_policy.boundary["security-tooling"].policy] : jsonencode(sort(keys(jsondecode(d)))) == jsonencode(["Statement", "Version"]) && jsondecode(d).Version == "2012-10-17"])
    error_message = "security-tooling の policy か boundary の文書のトップレベルが、Version（2012-10-17）と Statement だけではありません。"
  }

  # CI の policy の読み取りと管理は、その env の CI の policy の完全な ARN の一覧に限る（決定7）。
  assert {
    condition = [
      one([for s in jsondecode(aws_iam_role_policy.this["plan"].policy).Statement : s.Resource if s.Sid == "ReadCiPolicies"]),
      one([for s in jsondecode(aws_iam_role_policy.apply_identity.policy).Statement : s.Resource if s.Sid == "ManageCiPolicies"]),
    ] == [for i in [1, 2] : [for n in ["apply-identity-manage", "apply-security-tooling", "apply-security-tooling-read", "apply-workload", "apply-workload-2", "apply-workload-3", "apply-workload-read", "apply-workload-read-2", "boundary-ops-notification", "boundary-security-tooling"] : "arn:aws:iam::123456789012:policy/tabp-security-ci-${n}"]]
    error_message = "security の plan の role の CI の policy の読み取りと apply-identity の role の管理が、その env の CI の policy の完全な ARN の一覧になっていません。"
  }
}


# 別の caller のアカウントでも、組織の analyzer の作成と読み取りの ARN がそのアカウントのものになる。
run "security_tooling_other_account" {
  command   = apply
  state_key = "security_tooling_other_account"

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
      { Sid = "CreateAnalyzers", Effect = "Allow", Action = "access-analyzer:CreateAnalyzer", Resource = "arn:aws:access-analyzer:*:210987654321:analyzer/tabp-security-external" },
      { Sid = "CreateOrganizationAnalyzers", Effect = "Allow", Action = "access-analyzer:CreateAnalyzer", Resource = ["arn:aws:access-analyzer:ap-northeast-1:210987654321:analyzer/tabp-organization-external", "arn:aws:access-analyzer:us-east-1:210987654321:analyzer/tabp-organization-external"] },
      { Sid = "ReadAnalyzers", Effect = "Allow", Action = "access-analyzer:GetAnalyzer", Resource = "arn:aws:access-analyzer:*:210987654321:analyzer/tabp-security-external" },
      { Sid = "ReadOrganizationAnalyzers", Effect = "Allow", Action = "access-analyzer:GetAnalyzer", Resource = ["arn:aws:access-analyzer:ap-northeast-1:210987654321:analyzer/tabp-organization-external", "arn:aws:access-analyzer:us-east-1:210987654321:analyzer/tabp-organization-external"] },
    ] : jsonencode(st)])
    error_message = "access-analyzer の Action を許す Allow の文が、期待の組（account-baseline の analyzer と、security の組織の analyzer の分）と違います。"
  }

  variables {
    organization = {
      id                       = "o-exampleorg"
      root_arn                 = "arn:aws:organizations::210987654321:root/o-exampleorg/r-ab12"
      management_account_arn   = "arn:aws:organizations::210987654321:account/o-exampleorg/210987654321"
      member_account_arns      = {}
      organizational_unit_arns = {}
      policy_arns              = {}
      policy_types             = []
    }
    name_prefix                  = "tabp-security"
    env                          = "security"
    organization_id              = "o-abcdefghij"
    management_account_id        = "444444444444"
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
    break_glass_arns             = ["arn:aws:iam::210987654321:role/break-glass/tabp-break-glass"]
    log_archive_account_id       = "333333333333"
    state_bucket_arn             = "arn:aws:s3:::tabp-security-tfstate-210987654321-ap-northeast-1-an"
    state_key_arn                = "arn:aws:kms:ap-northeast-1:210987654321:key/1234abcd-12ab-34cd-56ef-1234567890ab"
    output_key_arn               = "arn:aws:kms:ap-northeast-1:210987654321:key/5678abcd-12ab-34cd-56ef-1234567890ab"
    plan_output_bucket_arn       = "arn:aws:s3:::tabp-security-tfplan-210987654321-ap-northeast-1-an"
    apply_output_bucket_arn      = "arn:aws:s3:::tabp-security-tfapply-210987654321-ap-northeast-1-an"
  }
  override_data {
    target = data.aws_caller_identity.current
    values = { account_id = "210987654321" }
  }

  assert {
    condition = [for st in concat(jsondecode(aws_iam_policy.security_tooling[0].policy).Statement, jsondecode(aws_iam_policy.security_tooling_read[0].policy).Statement) : st if contains(["CreateOrganizationTrail", "ManageOrganizationTrail", "ReadOrganizationTrail"], try(st.Sid, ""))] == [
      { Sid = "CreateOrganizationTrail", Effect = "Allow", Action = "cloudtrail:CreateTrail", Resource = "arn:aws:cloudtrail:ap-northeast-1:444444444444:trail/tabp-organization" },
      { Sid = "ManageOrganizationTrail", Effect = "Allow", Action = ["cloudtrail:StartLogging", "cloudtrail:UpdateTrail"], Resource = "arn:aws:cloudtrail:ap-northeast-1:444444444444:trail/tabp-organization" },
      { Sid = "ReadOrganizationTrail", Effect = "Allow", Action = ["cloudtrail:GetTrailStatus", "cloudtrail:ListTags"], Resource = "arn:aws:cloudtrail:ap-northeast-1:444444444444:trail/tabp-organization" },
    ]
    error_message = "呼び出し元が別のアカウントの security の組織の trail の3文が、partition・region・管理アカウントの ID に追従していません。"
  }
  override_resource {
    target = aws_iam_openid_connect_provider.github
    values = { arn = "arn:aws:iam::210987654321:oidc-provider/token.actions.githubusercontent.com" }
  }
}
run "organization_trail_follows_project" {
  command = apply

  variables {
    name_prefix                  = "acme-security"
    env                          = "security"
    organization_id              = "o-abcdefghij"
    management_account_id        = "444444444444"
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
    break_glass_arns             = ["arn:aws:iam::123456789012:role/break-glass/acme-break-glass"]
    log_archive_account_id       = "333333333333"
    state_bucket_arn             = "arn:aws:s3:::acme-security-tfstate-123456789012-ap-northeast-1-an"
    state_key_arn                = "arn:aws:kms:ap-northeast-1:123456789012:key/1234abcd-12ab-34cd-56ef-1234567890ab"
    output_key_arn               = "arn:aws:kms:ap-northeast-1:123456789012:key/5678abcd-12ab-34cd-56ef-1234567890ab"
    plan_output_bucket_arn       = "arn:aws:s3:::acme-security-tfplan-123456789012-ap-northeast-1-an"
    apply_output_bucket_arn      = "arn:aws:s3:::acme-security-tfapply-123456789012-ap-northeast-1-an"
  }

  assert {
    condition = [for st in concat(jsondecode(aws_iam_policy.security_tooling[0].policy).Statement, jsondecode(aws_iam_policy.security_tooling_read[0].policy).Statement) : st.Resource if contains(["CreateOrganizationTrail", "ManageOrganizationTrail", "ReadOrganizationTrail"], try(st.Sid, ""))] == [
      "arn:aws:cloudtrail:ap-northeast-1:444444444444:trail/acme-organization",
      "arn:aws:cloudtrail:ap-northeast-1:444444444444:trail/acme-organization",
      "arn:aws:cloudtrail:ap-northeast-1:444444444444:trail/acme-organization",
    ]
    error_message = "組織の trail の3文の Resource が、project（name_prefix の env の前）に追従していません。"
  }
}
# log-archive のアカウントの ID が無いと保管庫の名前を組めないので、調査用の role の読み取りの上限を置かない。
run "security_tooling_without_log_archive" {
  command = apply

  variables {
    name_prefix                  = "tabp-security"
    env                          = "security"
    organization_id              = "o-abcdefghij"
    management_account_id        = "444444444444"
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
    break_glass_arns             = ["arn:aws:iam::123456789012:role/break-glass/tabp-break-glass"]
    log_archive_account_id       = null
  }

  assert {
    condition = (
      [for st in jsondecode(aws_iam_policy.boundary["security-tooling"].policy).Statement : st.Sid if st.Effect == "Allow"] == ["WriteTrailLogs", "UseKeysViaLogs", "DescribeOrganization", "ListAWSServiceAccessForOrganization", "ListAccounts", "ListDelegatedAdministrators"] &&
      [for st in jsondecode(aws_iam_policy.boundary["security-tooling"].policy).Statement : st if st.Effect == "Deny"] == [for st in jsondecode(aws_iam_policy.boundary["ops-notification"].policy).Statement : st if st.Effect == "Deny"]
    )
    error_message = "log-archive のアカウントの ID が無い security の security-tooling の boundary が、保管庫の読み取りと復号の文を持つか、Allow の並びか Deny が変わっています。"
  }
}

run "no_governance_in_log_archive" {
  command = apply

  variables {
    name_prefix                  = "tabp-log-archive"
    env                          = "log-archive"
    audit_evidence_sources       = { config_account_ids = ["111111111111", "123456789012", "222222222222", "333333333333", "444444444444", "555555555555"], guardduty_finding_account_ids = ["222222222222", "111111111111", "123456789012", "333333333333", "444444444444", "555555555555", "666666666666"] }
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
    break_glass_arns             = ["arn:aws:iam::123456789012:role/break-glass/tabp-break-glass"]
    management_account_id        = "444444444444"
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
        # boundary は、すべての Deny。audit-evidence の2つは共有の Deny を持たない（決定15）ので、下の assert が見る。
        [for k, b in aws_iam_policy.boundary : [for st in jsondecode(b.policy).Statement : jsonencode(st) if st.Effect == "Deny"] if !contains(["audit-evidence-config", "audit-evidence-guardduty"], k)],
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
      ] : jsonencode(st)])
    ])
    error_message = "log-archive の apply の role か、audit-evidence の2つを除く boundary の共有の Deny が、決定5 から定めた期待値（6文、Sid なし、重複なし）と一致しません。"
  }

  # audit-evidence の2つの boundary は Deny を持たない（決定15）。ほかの boundary は共有の Deny を持つ。
  assert {
    condition = (
      [for k in ["audit-evidence-config", "audit-evidence-guardduty"] : length([for st in jsondecode(aws_iam_policy.boundary[k].policy).Statement : st if st.Effect != "Allow"])] == [0, 0] &&
      length([for st in jsondecode(aws_iam_policy.boundary["ops-notification"].policy).Statement : st if st.Effect == "Deny"]) == 6
    )
    error_message = "log-archive の audit-evidence の boundary が Allow でない文を持つか、ops-notification の boundary が共有の Deny の6文を持っていません。"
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
    error_message = "log-archive の apply の role の Sid が重複しているか、boundary の削除か lockout の迂回の Deny が期待値と違います。"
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

  # メンバーは管理アカウントが共有する account-ids の parameter を、完全な ARN で読む（repository-wide/ADR-0605 決定5）。
  assert {
    condition = [
      [for s in jsondecode(aws_iam_policy.workload_read_2.policy).Statement : s if contains(["ReadSecurityContactParameter", "ReadAccountIdsParameterForWorkload", "DescribeLogArchiveKeys", "DescribeOrganization"], s.Sid)],
      [for s in jsondecode(aws_iam_policy.manage.policy).Statement : s if contains(["DescribeOrganization", "ReadAccountIdsParameter"], s.Sid)],
      ] == [
      [
        { Sid = "ReadSecurityContactParameter", Effect = "Allow", Action = "ssm:GetParameter", Resource = "arn:aws:ssm:ap-northeast-1:123456789012:parameter/tabp/account-baseline/security-contact" },
        { Sid = "ReadAccountIdsParameterForWorkload", Effect = "Allow", Action = "ssm:GetParameter", Resource = "arn:aws:ssm:ap-northeast-1:444444444444:parameter/tabp/organization-baseline/account-ids" },
        { Sid = "DescribeOrganization", Effect = "Allow", Action = "organizations:DescribeOrganization", Resource = "*" },
      ],
      [
        { Sid = "DescribeOrganization", Effect = "Allow", Action = "organizations:DescribeOrganization", Resource = "*" },
        { Sid = "ReadAccountIdsParameter", Effect = "Allow", Action = "ssm:GetParameter", Resource = "arn:aws:ssm:ap-northeast-1:444444444444:parameter/tabp/organization-baseline/account-ids" },
      ],
    ]
    error_message = "log-archive の workload の2つ目の読み取りと apply-identity の manage の policy に、管理アカウントの account-ids の parameter の完全な ARN の GetParameter がありません。"
  }

  assert {
    condition     = [for s in jsondecode(aws_iam_role_policy.this["plan"].policy).Statement : s.Sid] == ["ListBuckets", "ReadBucketConfiguration", "ReadState", "WritePlanOutput", "ReadStateKey", "ReadOutputKey", "SimulatePolicyDocuments", "ReadGitHubProvider", "ReadCiRoles", "ListKeyAliases", "ReadCiPolicies", "DenyBaselineOutsideRegions", "DenyBaselineOutsideUsedRegions"]
    error_message = "log-archive の plan の role に、統制の構成物の読み取りが入っています。"
  }

  assert {
    condition = [for s in jsondecode(aws_iam_role_policy.apply_identity.policy).Statement : s.Sid] == [
      "ReadBucketConfiguration",
      "WriteIdentityState",
      "LockIdentityState",
      "ManageCiRoles",
      "ReadStateKey",
      "ReadOutputKey",
      "DenyLockoutSafetyBypass",
      "ReadGitHubProvider",
      "ListKeyAliases",
      "WriteApplyOutput",
      "ManageCiPolicies",
      "AttachApplyIdentityPolicies",
      "ReadChatbotServiceLinkedRole",
    ]
    error_message = "log-archive の apply-identity の role の Sid が、統制の文を含まない固定の一覧（manage の policy の付与を含む）と一致していません。"
  }

  assert {
    condition     = [for s in jsondecode(aws_iam_policy.manage.policy).Statement : s.Sid] == ["ConfigureBuckets", "CreateApplyOutputBucket", "ManageGitHubProvider", "ManageStateKey", "ManageOutputKey", "CreateChatbotServiceLinkedRole", "UpdateChatbotServiceLinkedRole", "DescribeOrganization", "ReadAccountIdsParameter", "AttachApplyWorkloadPolicy", "AttachPlanReadPolicy"]
    error_message = "log-archive の apply-identity の role の manage の policy の Sid が、固定した9の一覧と一致しません。"
  }

  assert {
    condition = [for s in jsondecode(aws_iam_role_policy.this["apply"].policy).Statement : s.Sid if contains(keys(s), "Sid")] == [
      "ListStateBucket",
      "ReadStateBucketEncryption",
      "WriteWorkloadState",
      "LockWorkloadState",
      "ListKeyAliases",
      "WriteWorkloadApplyOutput",
      "DenyBoundaryRemoval",
      "DenyLockoutSafetyBypass",
      "DenyBootstrapAnomalyDetectionChange",
      "DenyBaselineOutsideRegions",
      "DenyBaselineOutsideUsedRegions",
    ] && length([for s in jsondecode(aws_iam_role_policy.this["apply"].policy).Statement : s if !contains(keys(s), "Sid")]) == 6
    error_message = "log-archive の apply の role の文が、統制の構成物と break-glass の変更の Deny を含む一覧になっていません。"
  }

  assert {
    condition     = !strcontains(aws_iam_role_policy.this["apply"].policy, "-ci-apply-identity-governance")
    error_message = "log-archive の apply の role の Deny が、統制の customer managed policy を名指しています。"
  }

  assert {
    condition     = !strcontains(aws_iam_role_policy.this["plan"].policy, "-ci-apply-identity-governance") && !strcontains(aws_iam_role_policy.apply_identity.policy, "-ci-apply-identity-governance")
    error_message = "log-archive の plan か apply-identity の role の policy が、統制の customer managed policy を名指しています。"
  }

  assert {
    condition = [
      one([for s in jsondecode(aws_iam_role_policy.this["plan"].policy).Statement : s.Resource if s.Sid == "ReadCiPolicies"]),
      one([for s in jsondecode(aws_iam_role_policy.apply_identity.policy).Statement : s.Resource if s.Sid == "ManageCiPolicies"]),
      one([for s in jsondecode(aws_iam_policy.manage.policy).Statement : s.Condition if s.Sid == "AttachPlanReadPolicy"]),
      ] == [[
        "arn:aws:iam::123456789012:policy/tabp-log-archive-ci-apply-audit-evidence",
        "arn:aws:iam::123456789012:policy/tabp-log-archive-ci-apply-audit-evidence-2",
        "arn:aws:iam::123456789012:policy/tabp-log-archive-ci-apply-audit-evidence-read",
        "arn:aws:iam::123456789012:policy/tabp-log-archive-ci-apply-audit-evidence-read-2",
        "arn:aws:iam::123456789012:policy/tabp-log-archive-ci-apply-identity-manage",
        "arn:aws:iam::123456789012:policy/tabp-log-archive-ci-apply-workload",
        "arn:aws:iam::123456789012:policy/tabp-log-archive-ci-apply-workload-2",
        "arn:aws:iam::123456789012:policy/tabp-log-archive-ci-apply-workload-3",
        "arn:aws:iam::123456789012:policy/tabp-log-archive-ci-apply-workload-read",
        "arn:aws:iam::123456789012:policy/tabp-log-archive-ci-apply-workload-read-2",
        "arn:aws:iam::123456789012:policy/tabp-log-archive-ci-boundary-audit-evidence-config",
        "arn:aws:iam::123456789012:policy/tabp-log-archive-ci-boundary-audit-evidence-guardduty",
        "arn:aws:iam::123456789012:policy/tabp-log-archive-ci-boundary-ops-notification",
        ], [
        "arn:aws:iam::123456789012:policy/tabp-log-archive-ci-apply-audit-evidence",
        "arn:aws:iam::123456789012:policy/tabp-log-archive-ci-apply-audit-evidence-2",
        "arn:aws:iam::123456789012:policy/tabp-log-archive-ci-apply-audit-evidence-read",
        "arn:aws:iam::123456789012:policy/tabp-log-archive-ci-apply-audit-evidence-read-2",
        "arn:aws:iam::123456789012:policy/tabp-log-archive-ci-apply-identity-manage",
        "arn:aws:iam::123456789012:policy/tabp-log-archive-ci-apply-workload",
        "arn:aws:iam::123456789012:policy/tabp-log-archive-ci-apply-workload-2",
        "arn:aws:iam::123456789012:policy/tabp-log-archive-ci-apply-workload-3",
        "arn:aws:iam::123456789012:policy/tabp-log-archive-ci-apply-workload-read",
        "arn:aws:iam::123456789012:policy/tabp-log-archive-ci-apply-workload-read-2",
        "arn:aws:iam::123456789012:policy/tabp-log-archive-ci-boundary-audit-evidence-config",
        "arn:aws:iam::123456789012:policy/tabp-log-archive-ci-boundary-audit-evidence-guardduty",
        "arn:aws:iam::123456789012:policy/tabp-log-archive-ci-boundary-ops-notification",
      ],
      { ArnEquals = { "iam:PolicyARN" = ["arn:aws:iam::123456789012:policy/tabp-log-archive-ci-apply-workload-read", "arn:aws:iam::123456789012:policy/tabp-log-archive-ci-apply-workload-read-2", "arn:aws:iam::123456789012:policy/tabp-log-archive-ci-apply-audit-evidence-read", "arn:aws:iam::123456789012:policy/tabp-log-archive-ci-apply-audit-evidence-read-2"] } },
    ]
    error_message = "log-archive の CI の policy の読み取りと管理が、その env の CI の policy の完全な ARN の一覧に、plan の role へ付けてよい policy が workload の読み取りの policy になっていません。"
  }

  assert {
    condition     = one([for s in jsondecode(aws_iam_role_policy.apply_identity.policy).Statement : s.Condition if s.Sid == "AttachApplyIdentityPolicies"]) == { ArnEquals = { "iam:PolicyARN" = ["arn:aws:iam::123456789012:policy/tabp-log-archive-ci-apply-identity-manage"] } }
    error_message = "log-archive で apply-identity が自分の role に付けてよい policy が、manage の policy に限られていません。"
  }

  assert {
    condition     = length(setsubtract(toset(["arn:aws:iam::123456789012:group/break-glass/*", "arn:aws:iam::123456789012:role/break-glass/*", "arn:aws:iam::123456789012:user/break-glass/*"]), toset(one([for s in jsondecode(aws_iam_role_policy.this["apply"].policy).Statement : s.Resource if s.Effect == "Deny" && try(s.Action, "") == "*" && !can(s.Condition)])))) == 0
    error_message = "log-archive の apply の role の break-glass の Deny が、path が /break-glass/ の user・group・role の pattern になっていません。"
  }

  assert {
    condition     = length(aws_iam_policy.governance) == 0 && length(aws_iam_policy.governance_2) == 0 && length(aws_iam_policy.members) == 0 && length(aws_iam_policy.governance_read) == 0
    error_message = "log-archive に、統制の customer managed policy が作られています。"
  }

  assert {
    condition     = length(aws_iam_policy.security_tooling) == 0 && length(aws_iam_policy.security_tooling_read) == 0 && keys(aws_iam_policy.boundary) == ["audit-evidence-config", "audit-evidence-guardduty", "ops-notification"] && keys(output.permissions_boundary_arns) == ["audit-evidence-config", "audit-evidence-guardduty", "ops-notification"]
    error_message = "log-archive に、security-tooling の policy か boundary が作られているか、audit-evidence の boundary がありません。"
  }

  assert {
    condition     = jsonencode(tolist(aws_iam_role_policy_attachments_exclusive.this["apply_identity"].policy_arns)) == jsonencode(["arn:aws:iam::123456789012:policy/${var.name_prefix}-ci-apply-identity-manage"]) && jsonencode(tolist(aws_iam_role_policy_attachments_exclusive.this["apply"].policy_arns)) == jsonencode(["arn:aws:iam::123456789012:policy/${var.name_prefix}-ci-apply-audit-evidence", "arn:aws:iam::123456789012:policy/${var.name_prefix}-ci-apply-audit-evidence-2", "arn:aws:iam::123456789012:policy/${var.name_prefix}-ci-apply-audit-evidence-read", "arn:aws:iam::123456789012:policy/${var.name_prefix}-ci-apply-audit-evidence-read-2", "arn:aws:iam::123456789012:policy/${var.name_prefix}-ci-apply-workload", "arn:aws:iam::123456789012:policy/${var.name_prefix}-ci-apply-workload-2", "arn:aws:iam::123456789012:policy/${var.name_prefix}-ci-apply-workload-3", "arn:aws:iam::123456789012:policy/${var.name_prefix}-ci-apply-workload-read", "arn:aws:iam::123456789012:policy/${var.name_prefix}-ci-apply-workload-read-2"])
    error_message = "log-archive の apply-identity の role の managed policy が manage の policy だけでないか、apply の role の managed policy が workload と audit-evidence の policy になっていません。"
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
    error_message = "no_governance_in_log_archive: role に付く managed policy のどれかが、GuardDuty の SLR の文を数える policy の集合に無く、走査から漏れます。"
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
    error_message = "no_governance_in_log_archive: GuardDuty の SLR を名指す文が、role ごとの期待と違います。"
  }
}

# log-archive だけが audit-evidence の policy と boundary を持つ（deployment-identity/ADR-0201 決定13-17、
# audit-evidence/ADR-0106 決定4・8）。
run "audit_evidence_in_log_archive" {
  command = apply
  # 前の run の state を引き継ぐと、作成済みの policy に override が効かない。
  state_key = "audit_evidence_in_log_archive"

  variables {
    name_prefix                  = "tabp-log-archive"
    env                          = "log-archive"
    audit_evidence_sources       = { config_account_ids = ["111111111111", "123456789012", "222222222222", "333333333333", "444444444444", "555555555555"], guardduty_finding_account_ids = ["222222222222", "111111111111", "123456789012", "333333333333", "444444444444", "555555555555", "666666666666"] }
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
    break_glass_arns             = ["arn:aws:iam::123456789012:role/break-glass/tabp-break-glass"]
    # ID は文字列の順、各 ID の中は -delayed・-failed の順。
    expected_guardduty_alarm_arns = [
      "arn:aws:cloudwatch:ap-northeast-1:123456789012:alarm:tabp-log-archive-audit-gd-replication-111111111111-delayed",
      "arn:aws:cloudwatch:ap-northeast-1:123456789012:alarm:tabp-log-archive-audit-gd-replication-111111111111-failed",
      "arn:aws:cloudwatch:ap-northeast-1:123456789012:alarm:tabp-log-archive-audit-gd-replication-123456789012-delayed",
      "arn:aws:cloudwatch:ap-northeast-1:123456789012:alarm:tabp-log-archive-audit-gd-replication-123456789012-failed",
      "arn:aws:cloudwatch:ap-northeast-1:123456789012:alarm:tabp-log-archive-audit-gd-replication-222222222222-delayed",
      "arn:aws:cloudwatch:ap-northeast-1:123456789012:alarm:tabp-log-archive-audit-gd-replication-222222222222-failed",
      "arn:aws:cloudwatch:ap-northeast-1:123456789012:alarm:tabp-log-archive-audit-gd-replication-333333333333-delayed",
      "arn:aws:cloudwatch:ap-northeast-1:123456789012:alarm:tabp-log-archive-audit-gd-replication-333333333333-failed",
      "arn:aws:cloudwatch:ap-northeast-1:123456789012:alarm:tabp-log-archive-audit-gd-replication-444444444444-delayed",
      "arn:aws:cloudwatch:ap-northeast-1:123456789012:alarm:tabp-log-archive-audit-gd-replication-444444444444-failed",
      "arn:aws:cloudwatch:ap-northeast-1:123456789012:alarm:tabp-log-archive-audit-gd-replication-555555555555-delayed",
      "arn:aws:cloudwatch:ap-northeast-1:123456789012:alarm:tabp-log-archive-audit-gd-replication-555555555555-failed",
      "arn:aws:cloudwatch:ap-northeast-1:123456789012:alarm:tabp-log-archive-audit-gd-replication-666666666666-delayed",
      "arn:aws:cloudwatch:ap-northeast-1:123456789012:alarm:tabp-log-archive-audit-gd-replication-666666666666-failed",
    ]
  }

  # 管理と読み取りの頁を ARN で見分けられるよう、mock の ARN を頁ごとに分ける。
  override_resource {
    target = aws_iam_policy.audit_evidence[0]
    values = { arn = "arn:aws:iam::123456789012:policy/tabp-log-archive-ci-apply-audit-evidence" }
  }

  override_resource {
    target = aws_iam_policy.audit_evidence_2[0]
    values = { arn = "arn:aws:iam::123456789012:policy/tabp-log-archive-ci-apply-audit-evidence-2" }
  }

  override_resource {
    target = aws_iam_policy.audit_evidence_read_2[0]
    values = { arn = "arn:aws:iam::123456789012:policy/tabp-log-archive-ci-apply-audit-evidence-read-2" }
  }

  override_resource {
    target = aws_iam_policy.audit_evidence_read[0]
    values = { arn = "arn:aws:iam::123456789012:policy/tabp-log-archive-ci-apply-audit-evidence-read" }
  }

  assert {
    condition = (
      aws_iam_role_policy_attachment.audit_evidence[0].policy_arn == "arn:aws:iam::123456789012:policy/tabp-log-archive-ci-apply-audit-evidence" &&
      aws_iam_role_policy_attachment.audit_evidence_read[0].policy_arn == "arn:aws:iam::123456789012:policy/tabp-log-archive-ci-apply-audit-evidence-read" &&
      aws_iam_role_policy_attachment.plan_audit_evidence_read[0].policy_arn == "arn:aws:iam::123456789012:policy/tabp-log-archive-ci-apply-audit-evidence-read" &&
      contains(aws_iam_role_policy_attachments_exclusive.this["plan"].policy_arns, "arn:aws:iam::123456789012:policy/tabp-log-archive-ci-apply-audit-evidence-read") &&
      !contains(aws_iam_role_policy_attachments_exclusive.this["plan"].policy_arns, "arn:aws:iam::123456789012:policy/tabp-log-archive-ci-apply-audit-evidence")
    )
    error_message = "audit-evidence の管理の頁が apply に、読み取りの頁が plan と apply に付いていないか、管理の頁が plan に付いています。"
  }

  assert {
    condition = jsondecode(aws_iam_policy.audit_evidence[0].policy).Statement == [
      {
        Sid       = "CreateWorkloadBuckets"
        Effect    = "Allow"
        Action    = "s3:CreateBucket"
        Resource  = ["arn:aws:s3:::tabp-log-archive-audit-123456789012-ap-northeast-1-an", "arn:aws:s3:::tabp-log-archive-audit-cfg-123456789012-ap-northeast-1-an", "arn:aws:s3:::tabp-log-archive-audit-gd-123456789012-ap-northeast-1-an"]
        Condition = { StringEquals = { "s3:x-amz-bucket-namespace" = "account-regional" } }
      },
      {
        Sid    = "ConfigureWorkloadBuckets"
        Effect = "Allow"
        Action = [
          "s3:AllowVendedLogDeliveryForResource",
          "s3:DeleteBucketPolicy",
          "s3:PutBucketOwnershipControls",
          "s3:PutBucketPolicy",
          "s3:PutBucketPublicAccessBlock",
          "s3:PutBucketVersioning",
          "s3:PutEncryptionConfiguration",
          "s3:PutLifecycleConfiguration",
          "s3:PutMetricsConfiguration",
        ]
        Resource = ["arn:aws:s3:::tabp-log-archive-audit-123456789012-ap-northeast-1-an", "arn:aws:s3:::tabp-log-archive-audit-cfg-123456789012-ap-northeast-1-an", "arn:aws:s3:::tabp-log-archive-audit-gd-123456789012-ap-northeast-1-an"]
      },
      { Sid = "PutWorkloadObjectLock", Effect = "Allow", Action = "s3:PutBucketObjectLockConfiguration", Resource = "arn:aws:s3:::tabp-log-archive-audit-123456789012-ap-northeast-1-an" },
      { Sid = "ListAuditEvidenceRoleInstanceProfiles", Effect = "Allow", Action = "iam:ListInstanceProfilesForRole", Resource = ["arn:aws:iam::123456789012:role/tabp-log-archive-audit-cfg-batch-replication", "arn:aws:iam::123456789012:role/tabp-log-archive-audit-cfg-replication", "arn:aws:iam::123456789012:role/tabp-log-archive-audit-gd-batch-replication", "arn:aws:iam::123456789012:role/tabp-log-archive-audit-gd-replication"] },
      { Sid = "PutLandingReplication", Effect = "Allow", Action = "s3:PutReplicationConfiguration", Resource = ["arn:aws:s3:::tabp-log-archive-audit-cfg-123456789012-ap-northeast-1-an", "arn:aws:s3:::tabp-log-archive-audit-gd-123456789012-ap-northeast-1-an"] },
      { Sid = "WriteGuardDutyFolders", Effect = "Allow", Action = "s3:PutObject", Resource = "arn:aws:s3:::tabp-log-archive-audit-gd-123456789012-ap-northeast-1-an/AWSLogs/*/GuardDuty/*/", Condition = { StringEquals = { "s3:ResourceAccount" = "123456789012" } } },
      {
        Sid    = "ManageConfigBoundedRoles"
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
        Resource  = ["arn:aws:iam::123456789012:role/tabp-log-archive-audit-cfg-replication", "arn:aws:iam::123456789012:role/tabp-log-archive-audit-cfg-batch-replication"]
        Condition = { StringEquals = { "iam:PermissionsBoundary" = ["arn:aws:iam::123456789012:policy/tabp-log-archive-ci-boundary-audit-evidence-config"] } }
      },
      {
        Sid    = "ManageGuardDutyBoundedRoles"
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
        Resource  = ["arn:aws:iam::123456789012:role/tabp-log-archive-audit-gd-replication", "arn:aws:iam::123456789012:role/tabp-log-archive-audit-gd-batch-replication"]
        Condition = { StringEquals = { "iam:PermissionsBoundary" = ["arn:aws:iam::123456789012:policy/tabp-log-archive-ci-boundary-audit-evidence-guardduty"] } }
      },
      {
        Sid       = "PassWorkloadRoles"
        Effect    = "Allow"
        Action    = "iam:PassRole"
        Resource  = ["arn:aws:iam::123456789012:role/tabp-log-archive-audit-cfg-replication", "arn:aws:iam::123456789012:role/tabp-log-archive-audit-gd-replication"]
        Condition = { StringEquals = { "iam:PassedToService" = ["s3.amazonaws.com"] } }
      },
    ] && aws_iam_policy.audit_evidence[0].name == "tabp-log-archive-ci-apply-audit-evidence"
    error_message = "audit-evidence の管理の policy が、3つの Bucket の作成と設定（Object Lock は保管の Bucket だけ）と、4つの role の instance profile の一覧と、2つの受けの Bucket の複製のルールの書き込みと、GuardDuty の受けの Bucket の folder の書き込みと、Config と GuardDuty の組ごとに、複製と Batch Replication の role の完全な ARN と、旧い boundary かその組の boundary に限った role の書き込みと、2つの複製の role だけの S3 への PassRole になっていません。"
  }

  # 3つの Bucket と4つの role と GuardDuty の受けの Bucket の folder の読み取りは、log-archive の plan と apply に付く audit-evidence の
  # 読み取りの policy が持つ（決定13・17）。
  assert {
    condition = aws_iam_policy.audit_evidence_read[0].name == "tabp-log-archive-ci-apply-audit-evidence-read" && jsondecode(aws_iam_policy.audit_evidence_read[0].policy).Statement == [
      {
        Sid    = "ReadWorkloadBuckets"
        Effect = "Allow"
        Action = [
          "s3:GetAccelerateConfiguration",
          "s3:GetBucketAcl",
          "s3:GetBucketCORS",
          "s3:GetBucketLogging",
          "s3:GetBucketObjectLockConfiguration",
          "s3:GetBucketOwnershipControls",
          "s3:GetBucketPolicy",
          "s3:GetBucketPublicAccessBlock",
          "s3:GetBucketRequestPayment",
          "s3:GetBucketTagging",
          "s3:GetBucketVersioning",
          "s3:GetBucketWebsite",
          "s3:GetEncryptionConfiguration",
          "s3:GetLifecycleConfiguration",
          "s3:GetMetricsConfiguration",
          "s3:GetReplicationConfiguration",
          "s3:ListBucket",
          "s3:ListTagsForResource",
        ]
        Resource = ["arn:aws:s3:::tabp-log-archive-audit-123456789012-ap-northeast-1-an", "arn:aws:s3:::tabp-log-archive-audit-cfg-123456789012-ap-northeast-1-an", "arn:aws:s3:::tabp-log-archive-audit-gd-123456789012-ap-northeast-1-an"]
      },
      { Sid = "ReadAuditEvidenceRoles", Effect = "Allow", Action = ["iam:GetRole", "iam:GetRolePolicy", "iam:ListAttachedRolePolicies", "iam:ListRolePolicies"], Resource = ["arn:aws:iam::123456789012:role/tabp-log-archive-audit-cfg-batch-replication", "arn:aws:iam::123456789012:role/tabp-log-archive-audit-cfg-replication", "arn:aws:iam::123456789012:role/tabp-log-archive-audit-gd-batch-replication", "arn:aws:iam::123456789012:role/tabp-log-archive-audit-gd-replication"] },
      { Sid = "ReadGuardDutyFolders", Effect = "Allow", Action = ["s3:GetObject", "s3:GetObjectTagging"], Resource = "arn:aws:s3:::tabp-log-archive-audit-gd-123456789012-ap-northeast-1-an/AWSLogs/*/GuardDuty/*/", Condition = { StringEquals = { "s3:ResourceAccount" = "123456789012" } } },
    ]
    error_message = "audit-evidence の読み取りの policy が、3つの Bucket と4つの role と GuardDuty の受けの Bucket の folder の読み取りになっていません。"
  }

  assert {
    condition = (
      [aws_iam_role_policy_attachment.audit_evidence_read[0].role, aws_iam_role_policy_attachment.audit_evidence_read[0].policy_arn] == [aws_iam_role.this["apply"].name, aws_iam_policy.audit_evidence_read[0].arn] &&
      [aws_iam_role_policy_attachment.plan_audit_evidence_read[0].role, aws_iam_role_policy_attachment.plan_audit_evidence_read[0].policy_arn] == [aws_iam_role.this["plan"].name, aws_iam_policy.audit_evidence_read[0].arn]
    )
    error_message = "audit-evidence の読み取りの policy が、plan と apply の role に付いていません。"
  }

  # instance profile の一覧は apply だけに与える。plan に付く policy に置かない（決定14・17）。
  assert {
    condition = length(flatten([for d in [aws_iam_policy.workload_read.policy, aws_iam_policy.workload_read_2.policy, aws_iam_policy.audit_evidence_read[0].policy, aws_iam_role_policy.this["plan"].policy] : [
      for st in jsondecode(d).Statement : st if st.Effect == "Allow" && contains([for a in flatten([st.Action]) : lower(a)], "iam:listinstanceprofilesforrole")
    ]])) == 0
    error_message = "plan の role に付く policy が、iam:ListInstanceProfilesForRole を許しています。"
  }

  assert {
    condition = (
      { for k, p in aws_iam_policy.boundary : k => p.name } == { for k in ["audit-evidence-config", "audit-evidence-guardduty", "ops-notification"] : k => "tabp-log-archive-ci-boundary-${k}" } &&
      output.permissions_boundary_arns == { for k in ["audit-evidence-config", "audit-evidence-guardduty", "ops-notification"] : k => "arn:aws:iam::123456789012:policy/tabp-log-archive-ci-boundary-${k}" }
    )
    error_message = "log-archive の boundary の名前と出力が、audit-evidence の Config 用・GuardDuty 用と ops-notification の3つになっていません（旧い audit-evidence の boundary を作らない。決定15）。"
  }

  # Config 用と GuardDuty 用の boundary は、その組の受けの Bucket と保管庫の接頭辞の3文と、S3 を経た鍵の利用だけを持ち、共有の Deny
  # を持たない（決定15）。
  assert {
    condition = (
      jsondecode(aws_iam_policy.boundary["audit-evidence-config"].policy).Statement == concat(
        [
          { Sid = "LandingBuckets", Effect = "Allow", Action = ["s3:GetReplicationConfiguration", "s3:ListBucket", "s3:PutInventoryConfiguration"], Resource = ["arn:aws:s3:::tabp-log-archive-audit-cfg-123456789012-ap-northeast-1-an"] },
          { Sid = "LandingObjects", Effect = "Allow", Action = ["s3:GetObjectLegalHold", "s3:GetObjectRetention", "s3:GetObjectVersionAcl", "s3:GetObjectVersionForReplication", "s3:GetObjectVersionTagging", "s3:InitiateReplication"], Resource = ["arn:aws:s3:::tabp-log-archive-audit-cfg-123456789012-ap-northeast-1-an/AWSLogs/*"] },
          { Sid = "ReplicateToVault", Effect = "Allow", Action = ["s3:ReplicateObject", "s3:ReplicateTags"], Resource = ["arn:aws:s3:::tabp-log-archive-audit-123456789012-ap-northeast-1-an/AWSLogs/111111111111/Config/*", "arn:aws:s3:::tabp-log-archive-audit-123456789012-ap-northeast-1-an/AWSLogs/123456789012/Config/*", "arn:aws:s3:::tabp-log-archive-audit-123456789012-ap-northeast-1-an/AWSLogs/222222222222/Config/*", "arn:aws:s3:::tabp-log-archive-audit-123456789012-ap-northeast-1-an/AWSLogs/333333333333/Config/*", "arn:aws:s3:::tabp-log-archive-audit-123456789012-ap-northeast-1-an/AWSLogs/444444444444/Config/*", "arn:aws:s3:::tabp-log-archive-audit-123456789012-ap-northeast-1-an/AWSLogs/555555555555/Config/*"] },
          {
            Sid       = "UseKeysViaS3"
            Effect    = "Allow"
            Action    = ["kms:Decrypt", "kms:Encrypt", "kms:GenerateDataKey"]
            Resource  = ["arn:aws:kms:ap-northeast-1:123456789012:key/*", "arn:aws:kms:us-east-1:123456789012:key/*"]
            Condition = { StringEquals = { "kms:ViaService" = ["s3.ap-northeast-1.amazonaws.com", "s3.us-east-1.amazonaws.com"] } }
          },
        ],
      ) &&
      jsondecode(aws_iam_policy.boundary["audit-evidence-guardduty"].policy).Statement == concat(
        [
          { Sid = "LandingBuckets", Effect = "Allow", Action = ["s3:GetReplicationConfiguration", "s3:ListBucket", "s3:PutInventoryConfiguration"], Resource = ["arn:aws:s3:::tabp-log-archive-audit-gd-123456789012-ap-northeast-1-an"] },
          { Sid = "LandingObjects", Effect = "Allow", Action = ["s3:GetObjectLegalHold", "s3:GetObjectRetention", "s3:GetObjectVersionAcl", "s3:GetObjectVersionForReplication", "s3:GetObjectVersionTagging", "s3:InitiateReplication"], Resource = ["arn:aws:s3:::tabp-log-archive-audit-gd-123456789012-ap-northeast-1-an/AWSLogs/*"] },
          { Sid = "ReplicateToVault", Effect = "Allow", Action = ["s3:ReplicateObject", "s3:ReplicateTags"], Resource = ["arn:aws:s3:::tabp-log-archive-audit-123456789012-ap-northeast-1-an/AWSLogs/111111111111/GuardDuty/*", "arn:aws:s3:::tabp-log-archive-audit-123456789012-ap-northeast-1-an/AWSLogs/123456789012/GuardDuty/*", "arn:aws:s3:::tabp-log-archive-audit-123456789012-ap-northeast-1-an/AWSLogs/222222222222/GuardDuty/*", "arn:aws:s3:::tabp-log-archive-audit-123456789012-ap-northeast-1-an/AWSLogs/333333333333/GuardDuty/*", "arn:aws:s3:::tabp-log-archive-audit-123456789012-ap-northeast-1-an/AWSLogs/444444444444/GuardDuty/*", "arn:aws:s3:::tabp-log-archive-audit-123456789012-ap-northeast-1-an/AWSLogs/555555555555/GuardDuty/*", "arn:aws:s3:::tabp-log-archive-audit-123456789012-ap-northeast-1-an/AWSLogs/666666666666/GuardDuty/*"] },
          {
            Sid       = "UseKeysViaS3"
            Effect    = "Allow"
            Action    = ["kms:Decrypt", "kms:Encrypt", "kms:GenerateDataKey"]
            Resource  = ["arn:aws:kms:ap-northeast-1:123456789012:key/*", "arn:aws:kms:us-east-1:123456789012:key/*"]
            Condition = { StringEquals = { "kms:ViaService" = ["s3.ap-northeast-1.amazonaws.com", "s3.us-east-1.amazonaws.com"] } }
          },
        ],
      )
    )
    error_message = "log-archive の Config 用か GuardDuty 用の boundary が、その組の受けの Bucket・受けの object・保管庫の接頭辞の3文と、S3 を経た鍵の利用だけになっていません。"
  }

  # 2つの boundary の Allow の照合（決定15）。許す key は期待する文の1つにだけ当たり、対象の外の Action と Resource の組（別の
  # Bucket、隣の接頭辞、区切りの直前までの key、集合の外のアカウント、別のサービス、対象外の Action）はどの文にも当たらない。
  # Resource の照合は IAM の規則で、`*` は `/` をまたぎ、`?` は1文字に当たる。正例と負例を同じ式に通す。
  assert {
    condition = alltrue(flatten([
      for k, rows in {
        "audit-evidence-config" = [
          ["s3:ListBucket", "arn:aws:s3:::tabp-log-archive-audit-cfg-123456789012-ap-northeast-1-an-x", []],
          ["s3:GetObjectVersionForReplication", "arn:aws:s3:::tabp-log-archive-audit-cfg-123456789012-ap-northeast-1-an/AWSLogs-other/x", []],
          ["s3:GetObjectVersionForReplication", "arn:aws:s3:::tabp-log-archive-audit-cfg-123456789012-ap-northeast-1-an/AWSLogs", []],
          ["s3:GetObjectVersionForReplication", "arn:aws:s3:::tabp-log-archive-audit-gd-123456789012-ap-northeast-1-an/AWSLogs/222222222222/GuardDuty/x", []],
          ["s3:ReplicateObject", "arn:aws:s3:::tabp-log-archive-audit-123456789012-ap-northeast-1-an/AWSLogs/999999999999/Config/x", []],
          ["s3:ReplicateObject", "arn:aws:s3:::tabp-log-archive-audit-123456789012-ap-northeast-1-an/AWSLogs/111111111111/Config", []],
          ["s3:ReplicateObject", "arn:aws:s3:::tabp-log-archive-audit-123456789012-ap-northeast-1-an/AWSLogs/111111111111/Config-other/x", []],
          ["s3:ReplicateObject", "arn:aws:s3:::tabp-log-archive-audit-123456789012-ap-northeast-1-an/AWSLogs/x/111111111111/Config/y", []],
          ["s3:ReplicateObject", "arn:aws:s3:::tabp-log-archive-audit-123456789012-ap-northeast-1-an/AWSLogs/222222222222/GuardDuty/x", []],
          ["s3:ReplicateObject", "arn:aws:s3:::tabp-log-archive-audit-cfg-123456789012-ap-northeast-1-an/AWSLogs/111111111111/Config/x", []],
          ["s3:InitiateReplication", "arn:aws:s3:::tabp-log-archive-audit-123456789012-ap-northeast-1-an/AWSLogs/111111111111/Config/x", []],
          ["s3:PutObject", "arn:aws:s3:::tabp-log-archive-audit-cfg-123456789012-ap-northeast-1-an/AWSLogs/x", []],
          ["s3:ListBucket", "arn:aws:s3:::tabp-log-archive-audit-cfg-123456789012-ap-northeast-1-an", ["LandingBuckets"]],
          ["s3:GetObjectVersionForReplication", "arn:aws:s3:::tabp-log-archive-audit-cfg-123456789012-ap-northeast-1-an/AWSLogs/111111111111/Config/x", ["LandingObjects"]],
          ["s3:InitiateReplication", "arn:aws:s3:::tabp-log-archive-audit-cfg-123456789012-ap-northeast-1-an/AWSLogs/", ["LandingObjects"]],
          ["s3:ReplicateObject", "arn:aws:s3:::tabp-log-archive-audit-123456789012-ap-northeast-1-an/AWSLogs/111111111111/Config/x", ["ReplicateToVault"]],
          ["s3:ReplicateObject", "arn:aws:s3:::tabp-log-archive-audit-123456789012-ap-northeast-1-an/AWSLogs/123456789012/Config/x", ["ReplicateToVault"]],
          ["s3:ReplicateObject", "arn:aws:s3:::tabp-log-archive-audit-123456789012-ap-northeast-1-an/AWSLogs/222222222222/Config/x", ["ReplicateToVault"]],
          ["s3:ReplicateObject", "arn:aws:s3:::tabp-log-archive-audit-123456789012-ap-northeast-1-an/AWSLogs/333333333333/Config/x", ["ReplicateToVault"]],
          ["s3:ReplicateObject", "arn:aws:s3:::tabp-log-archive-audit-123456789012-ap-northeast-1-an/AWSLogs/444444444444/Config/x", ["ReplicateToVault"]],
          ["s3:ReplicateObject", "arn:aws:s3:::tabp-log-archive-audit-123456789012-ap-northeast-1-an/AWSLogs/555555555555/Config/x", ["ReplicateToVault"]],
        ]
        "audit-evidence-guardduty" = [
          ["s3:ListBucket", "arn:aws:s3:::tabp-log-archive-audit-gd-123456789012-ap-northeast-1-an-x", []],
          ["s3:GetObjectVersionForReplication", "arn:aws:s3:::tabp-log-archive-audit-gd-123456789012-ap-northeast-1-an-x/AWSLogs/222222222222/GuardDuty/x", []],
          ["s3:GetObjectVersionForReplication", "arn:aws:s3:::tabp-log-archive-audit-gd-123456789012-ap-northeast-1-an/AWSLogs-other/x", []],
          ["s3:GetObjectVersionForReplication", "arn:aws:s3:::tabp-log-archive-audit-gd-123456789012-ap-northeast-1-an/AWSLogs", []],
          ["s3:GetObjectVersionForReplication", "arn:aws:s3:::tabp-log-archive-audit-cfg-123456789012-ap-northeast-1-an/AWSLogs/x", []],
          ["s3:ReplicateObject", "arn:aws:s3:::tabp-log-archive-audit-123456789012-ap-northeast-1-an/AWSLogs/222222222222/GuardDuty-other/x", []],
          ["s3:ReplicateObject", "arn:aws:s3:::tabp-log-archive-audit-123456789012-ap-northeast-1-an/AWSLogs/999999999999/GuardDuty/x", []],
          ["s3:ReplicateObject", "arn:aws:s3:::tabp-log-archive-audit-123456789012-ap-northeast-1-an/AWSLogs/111111111111/GuardDuty/x", ["ReplicateToVault"]],
          ["s3:ReplicateObject", "arn:aws:s3:::tabp-log-archive-audit-123456789012-ap-northeast-1-an/AWSLogs/222222222222/GuardDuty", []],
          ["s3:ReplicateObject", "arn:aws:s3:::tabp-log-archive-audit-123456789012-ap-northeast-1-an/AWSLogs/222222222222/CloudTrail/x", []],
          ["s3:ReplicateObject", "arn:aws:s3:::tabp-log-archive-audit-123456789012-ap-northeast-1-an/AWSLogs/x/222222222222/GuardDuty/y", []],
          ["s3:ReplicateObject", "arn:aws:s3:::tabp-log-archive-audit-gd-123456789012-ap-northeast-1-an/AWSLogs/222222222222/GuardDuty/x", []],
          ["s3:ReplicateObject", "arn:aws:s3:::tabp-log-archive-audit-123456789012-ap-northeast-1-an/AWSLogs/111111111111/Config/x", []],
          ["s3:InitiateReplication", "arn:aws:s3:::tabp-log-archive-audit-123456789012-ap-northeast-1-an/AWSLogs/222222222222/GuardDuty/x", []],
          ["s3:ListBucket", "arn:aws:s3:::tabp-log-archive-audit-gd-123456789012-ap-northeast-1-an", ["LandingBuckets"]],
          ["s3:GetObjectVersionForReplication", "arn:aws:s3:::tabp-log-archive-audit-gd-123456789012-ap-northeast-1-an/AWSLogs/666666666666/GuardDuty/ap-northeast-1/x", ["LandingObjects"]],
          ["s3:InitiateReplication", "arn:aws:s3:::tabp-log-archive-audit-gd-123456789012-ap-northeast-1-an/AWSLogs/222222222222/GuardDuty/x", ["LandingObjects"]],
          ["s3:ReplicateTags", "arn:aws:s3:::tabp-log-archive-audit-123456789012-ap-northeast-1-an/AWSLogs/111111111111/GuardDuty/x", ["ReplicateToVault"]],
          ["s3:ReplicateTags", "arn:aws:s3:::tabp-log-archive-audit-123456789012-ap-northeast-1-an/AWSLogs/123456789012/GuardDuty/x", ["ReplicateToVault"]],
          ["s3:ReplicateTags", "arn:aws:s3:::tabp-log-archive-audit-123456789012-ap-northeast-1-an/AWSLogs/222222222222/GuardDuty/x", ["ReplicateToVault"]],
          ["s3:ReplicateTags", "arn:aws:s3:::tabp-log-archive-audit-123456789012-ap-northeast-1-an/AWSLogs/333333333333/GuardDuty/x", ["ReplicateToVault"]],
          ["s3:ReplicateTags", "arn:aws:s3:::tabp-log-archive-audit-123456789012-ap-northeast-1-an/AWSLogs/444444444444/GuardDuty/x", ["ReplicateToVault"]],
          ["s3:ReplicateTags", "arn:aws:s3:::tabp-log-archive-audit-123456789012-ap-northeast-1-an/AWSLogs/555555555555/GuardDuty/x", ["ReplicateToVault"]],
          ["s3:ReplicateTags", "arn:aws:s3:::tabp-log-archive-audit-123456789012-ap-northeast-1-an/AWSLogs/666666666666/GuardDuty/x", ["ReplicateToVault"]],
        ]
        } : [
        for row in rows : [
          for st in jsondecode(aws_iam_policy.boundary[k].policy).Statement : st.Sid
          if st.Effect == "Allow" && contains(flatten([try(st.Action, [])]), row[0]) && anytrue([for r in flatten([st.Resource]) : can(regex("^${replace(replace(replace(r, "/([.+^$()\\[\\]{}|\\\\])/", "\\$1"), "*", ".*"), "?", ".")}$", row[1]))])
        ] == row[2]
      ]
    ]))
    error_message = "Config 用か GuardDuty 用の boundary で、許すべき key が期待する文の1つにだけ当たらないか、対象の外の組がどれかの Allow に当たります。"
  }

  assert {
    condition = [
      one([for s in jsondecode(aws_iam_policy.manage.policy).Statement : s.Condition if s.Sid == "AttachApplyWorkloadPolicy"]),
      one([for s in jsondecode(aws_iam_policy.manage.policy).Statement : s.Condition if s.Sid == "AttachPlanReadPolicy"]),
      ] == [
      { ArnEquals = { "iam:PolicyARN" = [for n in ["workload", "workload-read", "workload-2", "workload-read-2", "workload-3", "audit-evidence", "audit-evidence-read", "audit-evidence-2", "audit-evidence-read-2"] : "arn:aws:iam::123456789012:policy/tabp-log-archive-ci-apply-${n}"] } },
      { ArnEquals = { "iam:PolicyARN" = [for n in ["workload-read", "workload-read-2", "audit-evidence-read", "audit-evidence-read-2"] : "arn:aws:iam::123456789012:policy/tabp-log-archive-ci-apply-${n}"] } },
    ]
    error_message = "log-archive で apply-identity が付けてよい policy に、audit-evidence の管理（apply だけ）が足されていないか、ほかの policy が変わっています。"
  }

  assert {
    condition     = [aws_iam_role_policy_attachment.audit_evidence[0].role, aws_iam_role_policy_attachment.audit_evidence[0].policy_arn] == [aws_iam_role.this["apply"].name, aws_iam_policy.audit_evidence[0].arn]
    error_message = "audit-evidence の管理の policy が apply の role に付いていません。"
  }

  # GuardDuty の複製の alarm は、finding の所属アカウントの ID ごとの2つの完全な ARN を、管理と読み取りの専用の頁に置く（決定13・17）。
  assert {
    condition = [aws_iam_policy.audit_evidence_2[0].name, aws_iam_policy.audit_evidence_read_2[0].name, jsondecode(aws_iam_policy.audit_evidence_2[0].policy), jsondecode(aws_iam_policy.audit_evidence_read_2[0].policy)] == [
      "tabp-log-archive-ci-apply-audit-evidence-2",
      "tabp-log-archive-ci-apply-audit-evidence-read-2",
      { Version = "2012-10-17", Statement = [{ Sid = "ManageGuardDutyReplicationAlarmArns", Effect = "Allow", Action = ["cloudwatch:DeleteAlarms", "cloudwatch:PutMetricAlarm"], Resource = var.expected_guardduty_alarm_arns }] },
      { Version = "2012-10-17", Statement = [{ Sid = "ReadGuardDutyReplicationAlarmArns", Effect = "Allow", Action = ["cloudwatch:DescribeAlarms", "cloudwatch:ListTagsForResource"], Resource = var.expected_guardduty_alarm_arns }] },
    ]
    error_message = "log-archive の GuardDuty の複製の alarm の頁の名前か文書が、所属アカウントの ID ごとの -delayed・-failed の完全な ARN の管理と読み取りになっていません。"
  }

  assert {
    condition = [
      aws_iam_role_policy_attachment.audit_evidence_2[0].role, aws_iam_role_policy_attachment.audit_evidence_2[0].policy_arn,
      aws_iam_role_policy_attachment.audit_evidence_read_2[0].role, aws_iam_role_policy_attachment.audit_evidence_read_2[0].policy_arn,
      aws_iam_role_policy_attachment.plan_audit_evidence_read_2[0].role, aws_iam_role_policy_attachment.plan_audit_evidence_read_2[0].policy_arn,
      ] == [
      aws_iam_role.this["apply"].name, aws_iam_policy.audit_evidence_2[0].arn,
      aws_iam_role.this["apply"].name, aws_iam_policy.audit_evidence_read_2[0].arn,
      aws_iam_role.this["plan"].name, aws_iam_policy.audit_evidence_read_2[0].arn,
    ]
    error_message = "GuardDuty の複製の alarm の管理の頁が apply の role に、読み取りの頁が plan と apply の role に付いていません。"
  }

  # role ごとの managed policy の付与の総数（決定21 の上限 10 枚）。apply は workload の5枚と audit-evidence の4枚、plan は読み取りの4枚。
  assert {
    condition     = length(aws_iam_role_policy_attachments_exclusive.this["apply"].policy_arns) == 9 && length(aws_iam_role_policy_attachments_exclusive.this["plan"].policy_arns) == 4
    error_message = "log-archive の apply の role の managed policy が 9 枚か、plan の role が 4 枚になっていません: apply=${length(aws_iam_role_policy_attachments_exclusive.this["apply"].policy_arns)}、plan=${length(aws_iam_role_policy_attachments_exclusive.this["plan"].policy_arns)}"
  }

  assert {
    condition = (
      length(aws_iam_policy.image_registry) + length(aws_iam_policy.image_registry_read) == 0 &&
      length(aws_iam_role_policy_attachment.image_registry) + length(aws_iam_role_policy_attachment.image_registry_read) + length(aws_iam_role_policy_attachment.plan_image_registry_read) == 0 &&
      !contains(keys(aws_iam_policy.boundary), "image-registry") &&
      !anytrue([for r in ["apply", "plan"] : anytrue([for a in aws_iam_role_policy_attachments_exclusive.this[r].policy_arns : strcontains(a, "image-registry")])]) &&
      !strcontains(aws_iam_role_policy.apply_identity.policy, "image-registry")
    )
    error_message = "log-archive に、image-registry の policy か boundary か付与が在るか、apply-identity が付けてよい policy に image-registry の policy が載っています（dev・stg・prd・sandbox にだけ置く）。"
  }

  # workload の鍵の alias 操作は、alias 側を env の usecase の公開名の完全な ARN に、鍵側を4条件に限る（deployment-identity/ADR-0201 決定13）。
  assert {
    condition = jsonencode([for s in jsondecode(aws_iam_policy.workload.policy).Statement : s if contains(["ManageWorkloadKeyAliases", "ManageWorkloadKeyAliasTargets"], s.Sid)]) == jsonencode([
      { Sid = "ManageWorkloadKeyAliases", Effect = "Allow", Action = ["kms:CreateAlias", "kms:DeleteAlias", "kms:UpdateAlias"], Resource = ["arn:aws:kms:ap-northeast-1:123456789012:alias/tabp-log-archive-ops-notification", "arn:aws:kms:ap-northeast-1:123456789012:alias/tabp-log-archive-audit", "arn:aws:kms:ap-northeast-1:123456789012:alias/tabp-log-archive-audit-access-log", "arn:aws:kms:us-east-1:123456789012:alias/tabp-log-archive-ops-notification-us-east-1"] },
      { Sid = "ManageWorkloadKeyAliasTargets", Effect = "Allow", Action = ["kms:CreateAlias", "kms:DeleteAlias", "kms:UpdateAlias"], Resource = ["arn:aws:kms:ap-northeast-1:123456789012:key/*", "arn:aws:kms:us-east-1:123456789012:key/*"], Condition = { Bool = { "kms:MultiRegion" = "false" }, StringEquals = { "kms:KeyOrigin" = "AWS_KMS", "kms:KeySpec" = "SYMMETRIC_DEFAULT", "kms:KeyUsage" = "ENCRYPT_DECRYPT" } } },
    ])
    error_message = "log-archive の workload の鍵の alias 操作の2文が、alias 側の公開名の列挙と鍵側の4条件になっていません。"
  }

  assert {
    condition     = length([for s in jsondecode(aws_iam_policy.workload_read_2.policy).Statement : s if s.Sid == "DescribeLogArchiveKeys" || (contains([for a in flatten([try(s.Action, [])]) : lower(a)], "kms:describekey") && (try(s.NotResource, null) != null || anytrue([for r in flatten([try(s.Resource, [])]) : !strcontains(r, ":123456789012:")])))]) == 0
    error_message = "log_archive_account_id の無い log-archive に、log-archive の鍵の DescribeKey の文があります。"
  }
}

# dev・stg・prd・sandbox だけが image-registry の policy と boundary を持つ（deployment-identity/ADR-0201 決定13・15・17・18）。
# 送信元がConfig だけの入力でも、Config 用と GuardDuty 用の boundary は作り、3文は送信元のある組にだけ置く（決定15）。
run "audit_evidence_config_sources_only" {
  command = apply

  variables {
    name_prefix                  = "tabp-log-archive"
    env                          = "log-archive"
    audit_evidence_sources       = { config_account_ids = ["111111111111"], guardduty_finding_account_ids = [] }
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
    break_glass_arns             = ["arn:aws:iam::123456789012:role/break-glass/tabp-break-glass"]
  }

  assert {
    condition = (
      keys(aws_iam_policy.boundary) == ["audit-evidence-config", "audit-evidence-guardduty", "ops-notification"] &&
      jsondecode(aws_iam_policy.boundary["audit-evidence-config"].policy).Statement == concat(
        [
          { Sid = "LandingBuckets", Effect = "Allow", Action = ["s3:GetReplicationConfiguration", "s3:ListBucket", "s3:PutInventoryConfiguration"], Resource = ["arn:aws:s3:::tabp-log-archive-audit-cfg-123456789012-ap-northeast-1-an"] },
          { Sid = "LandingObjects", Effect = "Allow", Action = ["s3:GetObjectLegalHold", "s3:GetObjectRetention", "s3:GetObjectVersionAcl", "s3:GetObjectVersionForReplication", "s3:GetObjectVersionTagging", "s3:InitiateReplication"], Resource = ["arn:aws:s3:::tabp-log-archive-audit-cfg-123456789012-ap-northeast-1-an/AWSLogs/*"] },
          { Sid = "ReplicateToVault", Effect = "Allow", Action = ["s3:ReplicateObject", "s3:ReplicateTags"], Resource = ["arn:aws:s3:::tabp-log-archive-audit-123456789012-ap-northeast-1-an/AWSLogs/111111111111/Config/*"] },
          {
            Sid       = "UseKeysViaS3"
            Effect    = "Allow"
            Action    = ["kms:Decrypt", "kms:Encrypt", "kms:GenerateDataKey"]
            Resource  = ["arn:aws:kms:ap-northeast-1:123456789012:key/*", "arn:aws:kms:us-east-1:123456789012:key/*"]
            Condition = { StringEquals = { "kms:ViaService" = ["s3.ap-northeast-1.amazonaws.com", "s3.us-east-1.amazonaws.com"] } }
          },
        ],
      ) &&
      jsondecode(aws_iam_policy.boundary["audit-evidence-guardduty"].policy).Statement == concat(
        [
          {
            Sid       = "UseKeysViaS3"
            Effect    = "Allow"
            Action    = ["kms:Decrypt", "kms:Encrypt", "kms:GenerateDataKey"]
            Resource  = ["arn:aws:kms:ap-northeast-1:123456789012:key/*", "arn:aws:kms:us-east-1:123456789012:key/*"]
            Condition = { StringEquals = { "kms:ViaService" = ["s3.ap-northeast-1.amazonaws.com", "s3.us-east-1.amazonaws.com"] } }
          },
        ],
      )
    )
    error_message = "送信元の入力に対して、Config 用か GuardDuty 用の boundary の文書が、送信元のある組の3文と、S3 を経た鍵の利用だけになっていません（共有の Deny を持たない。決定15）。"
  }
}

# 送信元がGuardDuty だけの入力でも、Config 用と GuardDuty 用の boundary は作り、3文は送信元のある組にだけ置く（決定15）。
run "audit_evidence_guardduty_source_only" {
  command = apply

  variables {
    name_prefix                  = "tabp-log-archive"
    env                          = "log-archive"
    audit_evidence_sources       = { config_account_ids = [], guardduty_finding_account_ids = ["222222222222", "111111111111", "123456789012", "333333333333", "444444444444", "555555555555", "666666666666"] }
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
    break_glass_arns             = ["arn:aws:iam::123456789012:role/break-glass/tabp-break-glass"]
  }

  assert {
    condition = (
      keys(aws_iam_policy.boundary) == ["audit-evidence-config", "audit-evidence-guardduty", "ops-notification"] &&
      jsondecode(aws_iam_policy.boundary["audit-evidence-config"].policy).Statement == concat(
        [
          {
            Sid       = "UseKeysViaS3"
            Effect    = "Allow"
            Action    = ["kms:Decrypt", "kms:Encrypt", "kms:GenerateDataKey"]
            Resource  = ["arn:aws:kms:ap-northeast-1:123456789012:key/*", "arn:aws:kms:us-east-1:123456789012:key/*"]
            Condition = { StringEquals = { "kms:ViaService" = ["s3.ap-northeast-1.amazonaws.com", "s3.us-east-1.amazonaws.com"] } }
          },
        ],
      ) &&
      jsondecode(aws_iam_policy.boundary["audit-evidence-guardduty"].policy).Statement == concat(
        [
          { Sid = "LandingBuckets", Effect = "Allow", Action = ["s3:GetReplicationConfiguration", "s3:ListBucket", "s3:PutInventoryConfiguration"], Resource = ["arn:aws:s3:::tabp-log-archive-audit-gd-123456789012-ap-northeast-1-an"] },
          { Sid = "LandingObjects", Effect = "Allow", Action = ["s3:GetObjectLegalHold", "s3:GetObjectRetention", "s3:GetObjectVersionAcl", "s3:GetObjectVersionForReplication", "s3:GetObjectVersionTagging", "s3:InitiateReplication"], Resource = ["arn:aws:s3:::tabp-log-archive-audit-gd-123456789012-ap-northeast-1-an/AWSLogs/*"] },
          { Sid = "ReplicateToVault", Effect = "Allow", Action = ["s3:ReplicateObject", "s3:ReplicateTags"], Resource = ["arn:aws:s3:::tabp-log-archive-audit-123456789012-ap-northeast-1-an/AWSLogs/111111111111/GuardDuty/*", "arn:aws:s3:::tabp-log-archive-audit-123456789012-ap-northeast-1-an/AWSLogs/123456789012/GuardDuty/*", "arn:aws:s3:::tabp-log-archive-audit-123456789012-ap-northeast-1-an/AWSLogs/222222222222/GuardDuty/*", "arn:aws:s3:::tabp-log-archive-audit-123456789012-ap-northeast-1-an/AWSLogs/333333333333/GuardDuty/*", "arn:aws:s3:::tabp-log-archive-audit-123456789012-ap-northeast-1-an/AWSLogs/444444444444/GuardDuty/*", "arn:aws:s3:::tabp-log-archive-audit-123456789012-ap-northeast-1-an/AWSLogs/555555555555/GuardDuty/*", "arn:aws:s3:::tabp-log-archive-audit-123456789012-ap-northeast-1-an/AWSLogs/666666666666/GuardDuty/*"] },
          {
            Sid       = "UseKeysViaS3"
            Effect    = "Allow"
            Action    = ["kms:Decrypt", "kms:Encrypt", "kms:GenerateDataKey"]
            Resource  = ["arn:aws:kms:ap-northeast-1:123456789012:key/*", "arn:aws:kms:us-east-1:123456789012:key/*"]
            Condition = { StringEquals = { "kms:ViaService" = ["s3.ap-northeast-1.amazonaws.com", "s3.us-east-1.amazonaws.com"] } }
          },
        ],
      )
    )
    error_message = "送信元の入力に対して、Config 用か GuardDuty 用の boundary の文書が、送信元のある組の3文と、S3 を経た鍵の利用だけになっていません（共有の Deny を持たない。決定15）。"
  }
}

# 送信元が両方とも無い入力でも、Config 用と GuardDuty 用の boundary は作り、3文は送信元のある組にだけ置く（決定15）。
run "audit_evidence_without_sources" {
  command = apply

  variables {
    name_prefix                  = "tabp-log-archive"
    env                          = "log-archive"
    audit_evidence_sources       = { config_account_ids = [], guardduty_finding_account_ids = [] }
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
    break_glass_arns             = ["arn:aws:iam::123456789012:role/break-glass/tabp-break-glass"]
  }

  assert {
    condition = (
      keys(aws_iam_policy.boundary) == ["audit-evidence-config", "audit-evidence-guardduty", "ops-notification"] &&
      jsondecode(aws_iam_policy.boundary["audit-evidence-config"].policy).Statement == concat(
        [
          {
            Sid       = "UseKeysViaS3"
            Effect    = "Allow"
            Action    = ["kms:Decrypt", "kms:Encrypt", "kms:GenerateDataKey"]
            Resource  = ["arn:aws:kms:ap-northeast-1:123456789012:key/*", "arn:aws:kms:us-east-1:123456789012:key/*"]
            Condition = { StringEquals = { "kms:ViaService" = ["s3.ap-northeast-1.amazonaws.com", "s3.us-east-1.amazonaws.com"] } }
          },
        ],
      ) &&
      jsondecode(aws_iam_policy.boundary["audit-evidence-guardduty"].policy).Statement == concat(
        [
          {
            Sid       = "UseKeysViaS3"
            Effect    = "Allow"
            Action    = ["kms:Decrypt", "kms:Encrypt", "kms:GenerateDataKey"]
            Resource  = ["arn:aws:kms:ap-northeast-1:123456789012:key/*", "arn:aws:kms:us-east-1:123456789012:key/*"]
            Condition = { StringEquals = { "kms:ViaService" = ["s3.ap-northeast-1.amazonaws.com", "s3.us-east-1.amazonaws.com"] } }
          },
        ],
      )
    )
    error_message = "送信元の入力に対して、Config 用か GuardDuty 用の boundary の文書が、送信元のある組の3文と、S3 を経た鍵の利用だけになっていません（共有の Deny を持たない。決定15）。"
  }
}

# GuardDuty の finding の所属アカウントを外す途中（deployment-identity/ADR-0201 決定15、docs/setup/audit-evidence.md の 6）。
# workload root が先に外した ID（888888888888）を identity root が保持する間は、上限の16件の集合のまま boundary にその ARN が残る。
run "audit_evidence_guardduty_retiring_at_cap" {
  command = apply

  variables {
    name_prefix                  = "tabp-log-archive"
    env                          = "log-archive"
    audit_evidence_sources       = { config_account_ids = ["111111111111"], guardduty_finding_account_ids = ["100000000001", "100000000002", "100000000003", "100000000004", "100000000005", "100000000006", "100000000007", "100000000008", "111111111111", "123456789012", "222222222222", "333333333333", "444444444444", "555555555555", "777777777777", "888888888888"] }
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
    break_glass_arns             = ["arn:aws:iam::123456789012:role/break-glass/tabp-break-glass"]
  }

  assert {
    condition     = one([for st in jsondecode(aws_iam_policy.boundary["audit-evidence-guardduty"].policy).Statement : st.Resource if try(st.Sid, "") == "ReplicateToVault"]) == [for a in ["100000000001", "100000000002", "100000000003", "100000000004", "100000000005", "100000000006", "100000000007", "100000000008", "111111111111", "123456789012", "222222222222", "333333333333", "444444444444", "555555555555", "777777777777", "888888888888"] : "arn:aws:s3:::tabp-log-archive-audit-123456789012-ap-northeast-1-an/AWSLogs/${a}/GuardDuty/*"]
    error_message = "identity root が保持する退役中の ID を含む16件の集合で、GuardDuty の boundary の ReplicateToVault が、workload root の15件とその ID の完全な ARN になっていません。"
  }
}

# identity root からも外すと、その ID の ARN だけが boundary から消え、ほかの文と ARN は変わらない。
run "audit_evidence_guardduty_retired_from_identity" {
  command = apply

  variables {
    name_prefix                  = "tabp-log-archive"
    env                          = "log-archive"
    audit_evidence_sources       = { config_account_ids = ["111111111111"], guardduty_finding_account_ids = ["100000000001", "100000000002", "100000000003", "100000000004", "100000000005", "100000000006", "100000000007", "100000000008", "111111111111", "123456789012", "222222222222", "333333333333", "444444444444", "555555555555", "777777777777"] }
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
    break_glass_arns             = ["arn:aws:iam::123456789012:role/break-glass/tabp-break-glass"]
  }

  assert {
    condition = (
      strcontains(run.audit_evidence_guardduty_retiring_at_cap.boundary_policies["audit-evidence-guardduty"], ",\"arn:aws:s3:::tabp-log-archive-audit-123456789012-ap-northeast-1-an/AWSLogs/888888888888/GuardDuty/*\"") &&
      aws_iam_policy.boundary["audit-evidence-guardduty"].policy == replace(run.audit_evidence_guardduty_retiring_at_cap.boundary_policies["audit-evidence-guardduty"], ",\"arn:aws:s3:::tabp-log-archive-audit-123456789012-ap-northeast-1-an/AWSLogs/888888888888/GuardDuty/*\"", "") &&
      aws_iam_policy.boundary["audit-evidence-config"].policy == run.audit_evidence_guardduty_retiring_at_cap.boundary_policies["audit-evidence-config"]
    )
    error_message = "identity root から退役の ID を外したとき、GuardDuty の boundary からその ID の ARN だけが消える形になっていないか、Config の boundary が変わっています。"
  }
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


  # 核の CI の role の管理は、読み取りの5つの Action と書き込みの9つの Action の和を、11の role の完全な ARN に1文で持つ
  # （Resource が同じ2文をまとめた形。決定21）。plan の role は読み取りの文を別に持つ。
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

  # 付与の文は、apply-identity の role 自身への1文だけを核（inline）に置き、apply と plan の role への分は manage の policy に、
  # 検証の role への分は manage-3 に置く（決定21）。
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

run "break_glass_in_other_account" {
  command = plan

  variables {
    break_glass_arns = ["arn:aws:iam::210987654321:role/break-glass/tabp-break-glass", "arn:aws:iam::123456789012:user/break-glass/break-glass-1", "arn:aws:iam::123456789012:group/break-glass/break-glass"]
  }

  expect_failures = [aws_iam_role_policy.apply_identity]
}

run "break_glass_outside_path" {
  command = plan

  variables {
    break_glass_arns = ["arn:aws:iam::123456789012:role/tabp-break-glass", "arn:aws:iam::123456789012:user/break-glass/break-glass-1", "arn:aws:iam::123456789012:group/break-glass/break-glass"]
  }

  expect_failures = [aws_iam_role_policy.apply_identity]
}

# 種類ごとに path の内の ARN も含め、管理アカウントの precondition ではなく path の precondition で落ちることを見る。
run "break_glass_user_outside_path" {
  command = plan

  variables {
    break_glass_arns = ["arn:aws:iam::123456789012:role/break-glass/tabp-break-glass", "arn:aws:iam::123456789012:user/break-glass/break-glass-1", "arn:aws:iam::123456789012:user/break-glass-2", "arn:aws:iam::123456789012:group/break-glass/break-glass"]
  }

  expect_failures = [aws_iam_role_policy.apply_identity]
}

run "break_glass_group_outside_path" {
  command = plan

  variables {
    break_glass_arns = ["arn:aws:iam::123456789012:role/break-glass/tabp-break-glass", "arn:aws:iam::123456789012:user/break-glass/break-glass-1", "arn:aws:iam::123456789012:group/break-glass/break-glass", "arn:aws:iam::123456789012:group/break-glass"]
  }

  expect_failures = [aws_iam_role_policy.apply_identity]
}

run "break_glass_in_other_partition" {
  command = plan

  variables {
    break_glass_arns = ["arn:aws-cn:iam::123456789012:role/break-glass/tabp-break-glass", "arn:aws:iam::123456789012:user/break-glass/break-glass-1", "arn:aws:iam::123456789012:group/break-glass/break-glass"]
  }

  expect_failures = [aws_iam_role_policy.apply_identity]
}

run "admin_break_glass_without_user_and_group" {
  command = plan

  variables {
    break_glass_arns = ["arn:aws:iam::123456789012:role/break-glass/tabp-break-glass"]
  }

  expect_failures = [aws_iam_role_policy.apply_identity]
}

run "admin_break_glass_without_role" {
  command = plan

  variables {
    break_glass_arns = ["arn:aws:iam::123456789012:user/break-glass/break-glass-1", "arn:aws:iam::123456789012:group/break-glass/break-glass"]
  }

  expect_failures = [aws_iam_role_policy.apply_identity]
}

run "admin_break_glass_without_user" {
  command = plan

  variables {
    break_glass_arns = ["arn:aws:iam::123456789012:group/break-glass/break-glass", "arn:aws:iam::123456789012:role/break-glass/tabp-break-glass"]
  }

  expect_failures = [aws_iam_role_policy.apply_identity]
}

run "admin_break_glass_without_group" {
  command = plan

  variables {
    break_glass_arns = ["arn:aws:iam::123456789012:user/break-glass/break-glass-1", "arn:aws:iam::123456789012:role/break-glass/tabp-break-glass"]
  }

  expect_failures = [aws_iam_role_policy.apply_identity]
}

# 空の一覧では break-glass の Deny の Resource が空になる。root の validation の内側でも、precondition が拒む。
run "member_break_glass_empty" {
  command = plan

  variables {
    name_prefix                  = "tabp-dev"
    env                          = "dev"
    image_registry_repositories  = ["app"]
    provision_service            = true
    service                      = { github = { owner = "acme", owner_id = "182787471", repository = "service", repository_id = "1494671082" }, bucket_names = { state = "tabp-svc-dev-tfstate-123456789012-ap-northeast-1-an", plan = "tabp-svc-dev-tfplan-123456789012-ap-northeast-1-an", apply = "tabp-svc-dev-tfapply-123456789012-ap-northeast-1-an" }, key_alias_names = { state = "alias/tabp-svc-dev-tfstate", output = "alias/tabp-svc-dev-tfoutput" }, contract_version = "1", state_keys = ["service/terraform.tfstate"], registry_project = "acmesvc" }
    service_state_key_arn        = "arn:aws:kms:ap-northeast-1:123456789012:key/1234abcd-12ab-34cd-56ef-1234567890ab"
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
    break_glass_arns             = []
  }

  expect_failures = [aws_iam_role_policy.apply_identity]
}

run "admin_break_glass_empty" {
  command = plan

  variables {
    break_glass_arns = []
  }

  expect_failures = [aws_iam_role_policy.apply_identity]
}

run "governance_follows_data_sources" {
  command = apply

  variables {
    organization = {
      id                       = "o-exampleorg"
      root_arn                 = "arn:aws-us-gov:organizations::210987654321:root/o-exampleorg/r-ab12"
      management_account_arn   = "arn:aws-us-gov:organizations::210987654321:account/o-exampleorg/210987654321"
      member_account_arns      = {}
      organizational_unit_arns = {}
      policy_arns              = {}
      policy_types             = []
    }
    name_prefix = "t4bp-admin"
    break_glass_arns = [
      "arn:aws-us-gov:iam::210987654321:user/break-glass/break-glass-1",
      "arn:aws-us-gov:iam::210987654321:group/break-glass/break-glass",
      "arn:aws-us-gov:iam::210987654321:role/break-glass/t4bp-break-glass",
    ]
    state_key_arn                      = "arn:aws-us-gov:kms:us-gov-west-1:210987654321:key/abcdef01-2345-6789-abcd-ef0123456789"
    output_key_arn                     = "arn:aws-us-gov:kms:us-gov-west-1:210987654321:key/5678abcd-2345-6789-abcd-ef0123456789"
    bootstrap_read_role                = { name = "t4bp-bootstrap-read", path = "/bootstrap/" }
    bootstrap_member_account_ids       = { dev = "111111111111" }
    identity_center_instance_arn       = "arn:aws-us-gov:sso:::instance/ssoins-fedcba0987654321"
    identity_center_member_account_ids = { dev = "111111111111" }
  }

  override_data {
    target = data.aws_partition.current
    values = { partition = "aws-us-gov" }
  }
  override_data {
    target = data.aws_region.current
    values = { region = "us-gov-west-1" }
  }
  override_data {
    target = data.aws_caller_identity.current
    values = { account_id = "210987654321" }
  }

  assert {
    condition     = jsonencode(sort(tolist(aws_iam_role_policy_attachments_exclusive.this["apply_identity"].policy_arns))) == jsonencode(["arn:aws-us-gov:iam::210987654321:policy/t4bp-admin-ci-apply-identity-governance", "arn:aws-us-gov:iam::210987654321:policy/t4bp-admin-ci-apply-identity-governance-2", "arn:aws-us-gov:iam::210987654321:policy/t4bp-admin-ci-apply-identity-governance-3", "arn:aws-us-gov:iam::210987654321:policy/t4bp-admin-ci-apply-identity-governance-5", "arn:aws-us-gov:iam::210987654321:policy/t4bp-admin-ci-apply-identity-governance-6", "arn:aws-us-gov:iam::210987654321:policy/t4bp-admin-ci-apply-identity-manage", "arn:aws-us-gov:iam::210987654321:policy/t4bp-admin-ci-apply-identity-members", "arn:aws-us-gov:iam::210987654321:policy/t4bp-admin-ci-governance-read", "arn:aws-us-gov:iam::210987654321:policy/t4bp-admin-ci-governance-read-3"])
    error_message = "apply-identity の role に付く manage と統制とメンバーの role と Identity Center の policy の ARN が、partition・アカウント・name_prefix から組まれていません。"
  }

  assert {
    condition = (
      one([for s in jsondecode(aws_iam_policy.governance_read_2[0].policy).Statement : s.Resource if s.Sid == "ReadIdentityCenterAssignments"]) == [
        "arn:aws-us-gov:sso:::account/210987654321",
        "arn:aws-us-gov:sso:::account/111111111111",
      ] &&
      one([for s in jsondecode(aws_iam_policy.governance_read_2[0].policy).Statement : s.Resource if s.Sid == "ReadIdentityCenterInstance"]) == "arn:aws-us-gov:sso:::instance/ssoins-fedcba0987654321" &&
      one([for s in jsondecode(aws_iam_policy.governance_read_2[0].policy).Statement : s if s.Sid == "ReadIdentityCenterPermissionSets"]).Resource == "arn:aws-us-gov:sso:::permissionSet/ssoins-fedcba0987654321/*" &&
      one([for s in jsondecode(aws_iam_policy.governance_read_2[0].policy).Statement : s if s.Sid == "ReadIdentityCenterPermissionSets"]).Condition == { StringEquals = { "aws:ResourceTag/t4bp:permission-set-owner" = "organization-baseline" } } &&
      one([for s in jsondecode(aws_iam_policy.governance_read[0].policy).Statement : s.Resource if s.Sid == "ReadIdentityCenterPrincipals"]) == "arn:aws-us-gov:ssm:us-gov-west-1:210987654321:parameter/t4bp/organization-baseline/identity-center-principals" &&
      toset([for s in jsondecode(aws_iam_policy.members[0].policy).Statement : s.Resource if contains(["ManageIdentityCenterRoles", "AttachIdentityCenterRolePolicies"], s.Sid)]) == toset(["arn:aws-us-gov:iam::210987654321:role/aws-reserved/sso.amazonaws.com/us-gov-west-1/AWSReservedSSO_t4bp-*"]) &&
      one([for s in jsondecode(aws_iam_policy.members[0].policy).Statement : s.Resource if s.Sid == "ManageIdentityCenterSamlProvider"]) == "arn:aws-us-gov:iam::210987654321:saml-provider/AWSSSO_*_DO_NOT_DELETE" &&
      toset([for s in jsondecode(aws_iam_policy.members[0].policy).Statement : s.Condition["ForAnyValue:StringEquals"]["aws:CalledVia"] if contains(["ManageIdentityCenterRoles", "AttachIdentityCenterRolePolicies", "ManageIdentityCenterSamlProvider"], s.Sid)]) == toset([["sso.amazonaws.com"]]) &&
      length([for s in jsondecode(aws_iam_policy.members[0].policy).Statement : s if contains(["ManageIdentityCenterRoles", "AttachIdentityCenterRolePolicies", "ManageIdentityCenterSamlProvider"], s.Sid)]) == 3 &&
      one([for s in jsondecode(aws_iam_policy.members[0].policy).Statement : s.Condition.ArnEquals["iam:PolicyARN"] if s.Sid == "AttachIdentityCenterRolePolicies"]) == [
        "arn:aws-us-gov:iam::aws:policy/ReadOnlyAccess",
        "arn:aws-us-gov:iam::aws:policy/job-function/Billing",
        "arn:aws-us-gov:iam::aws:policy/AWSSupportAccess",
        "arn:aws-us-gov:iam::aws:policy/AdministratorAccess",
      ] &&
      length(setsubtract(toset(["arn:aws-us-gov:iam::210987654321:role/aws-reserved/sso.amazonaws.com/*", "arn:aws-us-gov:iam::210987654321:saml-provider/AWSSSO_*"]), toset(one([for s in jsondecode(aws_iam_role_policy.this["apply"].policy).Statement : s.Resource if s.Effect == "Deny" && try(s.Action, "") == "*" && !can(s.Condition)])))) == 0
    )
    error_message = "Identity Center の policy と Deny の Resource（アカウント・role の path・SAML provider・AWS managed policy）が、partition・region・アカウント・project から組まれていないか、role と SAML provider の3文が Identity Center を経た要求に限られていません。"
  }

  assert {
    condition     = contains(one([for s in jsondecode(aws_iam_role_policy.this["apply"].policy).Statement : s.Resource if(s.Effect == "Deny" && try(s.Action, "") == "*" && !can(s.Condition))]), "arn:aws-us-gov:iam::210987654321:policy/t4bp-admin-ci-*") && startswith(aws_iam_policy.governance[0].name, "t4bp-admin-ci-")
    error_message = "apply の role の Deny の CI の policy の pattern が、partition・アカウントから組まれていないか、統制の policy の名前を覆っていません。"
  }

  assert {
    condition = [for s in jsondecode(aws_iam_policy.governance[0].policy).Statement : [s.Resource, try(s.Condition, null)] if contains(["CreateOrganizationsServiceLinkedRole", "AttachBreakGlassAdministratorAccess"], s.Sid)] == [
      ["arn:aws-us-gov:iam::210987654321:role/aws-service-role/organizations.amazonaws.com/AWSServiceRoleForOrganizations", { StringEquals = { "iam:AWSServiceName" = "organizations.amazonaws.com" } }],
      [["arn:aws-us-gov:iam::210987654321:role/break-glass/t4bp-break-glass"], { ArnEquals = { "iam:PolicyARN" = "arn:aws-us-gov:iam::aws:policy/AdministratorAccess" } }],
    ]
    error_message = "統制の policy の Resource と条件が、partition・アカウントから組まれていません。"
  }

  assert {
    condition = (
      one([for s in jsondecode(aws_iam_policy.governance_5[0].policy).Statement : s.Resource if s.Sid == "ManagePolicyTypes"]) == ["arn:aws-us-gov:organizations::210987654321:root/o-exampleorg/r-ab12"] &&
      one([for s in jsondecode(aws_iam_policy.governance_5[0].policy).Statement : s.Resource if s.Sid == "MoveMemberAccounts"]) == ["arn:aws-us-gov:organizations::210987654321:account/o-exampleorg/*"]
    )
    error_message = "governance-5 の Root と、作ったアカウントの pattern が、partition・アカウント・入力 organization から組まれていません。"
  }

  assert {
    condition = (
      one([for s in jsondecode(aws_iam_role_policy.apply_identity.policy).Statement : s.Resource if s.Sid == "ManageCiPolicies"]) == [for n in ["apply-identity-governance", "apply-identity-governance-2", "apply-identity-governance-3", "apply-identity-governance-4", "apply-identity-governance-5", "apply-identity-governance-6", "apply-identity-manage", "apply-identity-members", "apply-workload", "apply-workload-2", "apply-workload-3", "apply-workload-read", "apply-workload-read-2", "boundary-ops-notification", "governance-read", "governance-read-2", "governance-read-3"] : "arn:aws-us-gov:iam::210987654321:policy/t4bp-admin-ci-${n}"] &&
      one([for s in jsondecode(aws_iam_role_policy.this["plan"].policy).Statement : s.Resource if s.Sid == "ReadCiPolicies"]) == one([for s in jsondecode(aws_iam_role_policy.apply_identity.policy).Statement : s.Resource if s.Sid == "ManageCiPolicies"])
    )
    error_message = "apply-identity の統制の policy の読み取りと管理の Resource が、partition・アカウント・name_prefix から組まれていません。"
  }

  assert {
    condition     = one([for s in jsondecode(aws_iam_role_policy.apply_identity.policy).Statement : s.Condition if s.Sid == "AttachApplyIdentityPolicies"]) == { ArnEquals = { "iam:PolicyARN" = ["arn:aws-us-gov:iam::210987654321:policy/t4bp-admin-ci-apply-identity-manage", "arn:aws-us-gov:iam::210987654321:policy/t4bp-admin-ci-apply-identity-governance", "arn:aws-us-gov:iam::210987654321:policy/t4bp-admin-ci-apply-identity-governance-2", "arn:aws-us-gov:iam::210987654321:policy/t4bp-admin-ci-apply-identity-governance-5", "arn:aws-us-gov:iam::210987654321:policy/t4bp-admin-ci-apply-identity-governance-6", "arn:aws-us-gov:iam::210987654321:policy/t4bp-admin-ci-apply-identity-members", "arn:aws-us-gov:iam::210987654321:policy/t4bp-admin-ci-governance-read", "arn:aws-us-gov:iam::210987654321:policy/t4bp-admin-ci-governance-read-2", "arn:aws-us-gov:iam::210987654321:policy/t4bp-admin-ci-governance-read-3", "arn:aws-us-gov:iam::210987654321:policy/t4bp-admin-ci-apply-identity-governance-3", "arn:aws-us-gov:iam::210987654321:policy/t4bp-admin-ci-apply-identity-governance-4"] } }
    error_message = "apply-identity が自分の role に付けてよい policy の ARN が、partition・アカウント・name_prefix から組んだ manage と統制とメンバーの role の policy と統制の読み取りの2つの policy と governance-3 の policy になっていません。"
  }

  assert {
    condition     = contains(one([for s in jsondecode(aws_iam_role_policy.this["apply"].policy).Statement : s.Resource if s.Effect == "Deny" && try(s.Action, "") == "*" && !can(s.Condition)]), "arn:aws-us-gov:ssm:us-gov-west-1:210987654321:parameter/t4bp/organization-baseline/identity-center-principals")
    error_message = "apply の role の、IAM Identity Center の割当の主体の parameter の Deny の Resource が、partition・region・アカウントと project から組まれていません。"
  }

  assert {
    condition     = contains(one([for s in jsondecode(aws_iam_policy.boundary["ops-notification"].policy).Statement : s.Resource if s.Effect == "Deny" && try(s.Action, "") == "*" && !can(s.Condition)]), "arn:aws-us-gov:ssm:us-gov-west-1:210987654321:parameter/t4bp/organization-baseline/identity-center-principals")
    error_message = "boundary の、IAM Identity Center の割当の主体の parameter の Deny の Resource が、partition・region・アカウントと project から組まれていません。"
  }

  assert {
    condition = [for s in jsondecode(aws_iam_policy.governance_2[0].policy).Statement : s.Sid] == [
      "RegisterDelegatedAdministrators", "EnableSecurityServiceAccess",
      "CloudtrailRegisterOrganizationDelegatedAdmin", "CloudtrailDeregisterOrganizationDelegatedAdmin", "ReadAbsentCloudTrailServiceLinkedRoles", "CreateCloudTrailServiceLinkedRole",
      "CreateCloudTrailEventContextServiceLinkedRole",
    ]
    error_message = "repository-wide/ADR-0209 の集合を持たない partition で、委任管理者の policy が GuardDuty・Inspector・Security Hub・Macie の文と、リージョンの Deny を外していません。"
  }

  assert {
    condition = [for st in jsondecode(aws_iam_policy.governance_read_3[0].policy).Statement : st if !endswith(st.Sid, "ByArn")] == [
      { Sid = "OrganizationsListDelegatedAdministrators", Effect = "Allow", Action = "organizations:ListDelegatedAdministrators", Resource = "*" },
      {
        Sid      = "ReadCloudTrailServiceLinkedRoles"
        Effect   = "Allow"
        Action   = "iam:GetRole"
        Resource = ["arn:aws-us-gov:iam::210987654321:role/aws-service-role/cloudtrail.amazonaws.com/AWSServiceRoleForCloudTrail", "arn:aws-us-gov:iam::210987654321:role/aws-service-role/context.cloudtrail.amazonaws.com/AWSServiceRoleForCloudTrailEventContext"]
      },
    ]
    error_message = "repository-wide/ADR-0209 の集合を持たない partition で、委任管理者の指定の読み取りの policy が、委任管理者の一覧と CloudTrail の SLR の読み取りだけになっていません（GuardDuty・Inspector・Security Hub・Macie の読み取りとリージョンの Deny を外す）。"
  }

  assert {
    condition = jsondecode(aws_iam_policy.governance_2[0].policy).Statement == [
      {
        Sid       = "RegisterDelegatedAdministrators"
        Effect    = "Allow"
        Action    = ["organizations:DeregisterDelegatedAdministrator", "organizations:RegisterDelegatedAdministrator"]
        Resource  = ["arn:aws-us-gov:organizations::210987654321:account/o-*/*"]
        Condition = { StringEquals = { "organizations:ServicePrincipal" = ["access-analyzer.amazonaws.com", "cloudtrail.amazonaws.com", "config.amazonaws.com", "guardduty.amazonaws.com", "inspector2.amazonaws.com", "securityhub.amazonaws.com"] } }
      },
      {
        Sid       = "EnableSecurityServiceAccess"
        Effect    = "Allow"
        Action    = "organizations:EnableAWSServiceAccess"
        Resource  = "*"
        Condition = { StringEquals = { "organizations:ServicePrincipal" = ["guardduty.amazonaws.com", "inspector2.amazonaws.com", "securityhub.amazonaws.com"] } }
      },
      { Sid = "CloudtrailRegisterOrganizationDelegatedAdmin", Effect = "Allow", Action = "cloudtrail:RegisterOrganizationDelegatedAdmin", Resource = "*" },
      { Sid = "CloudtrailDeregisterOrganizationDelegatedAdmin", Effect = "Allow", Action = "cloudtrail:DeregisterOrganizationDelegatedAdmin", Resource = "*" },
      {
        Sid      = "ReadAbsentCloudTrailServiceLinkedRoles"
        Effect   = "Allow"
        Action   = "iam:GetRole"
        Resource = ["arn:aws-us-gov:iam::210987654321:role/AWSServiceRoleForCloudTrail", "arn:aws-us-gov:iam::210987654321:role/AWSServiceRoleForCloudTrailEventContext"]
      },
      {
        Sid       = "CreateCloudTrailServiceLinkedRole"
        Effect    = "Allow"
        Action    = "iam:CreateServiceLinkedRole"
        Resource  = "arn:aws-us-gov:iam::210987654321:role/aws-service-role/cloudtrail.amazonaws.com/AWSServiceRoleForCloudTrail"
        Condition = { StringEquals = { "iam:AWSServiceName" = "cloudtrail.amazonaws.com" } }
      },
      {
        Sid       = "CreateCloudTrailEventContextServiceLinkedRole"
        Effect    = "Allow"
        Action    = "iam:CreateServiceLinkedRole"
        Resource  = "arn:aws-us-gov:iam::210987654321:role/aws-service-role/context.cloudtrail.amazonaws.com/AWSServiceRoleForCloudTrailEventContext"
        Condition = { StringEquals = { "iam:AWSServiceName" = "context.cloudtrail.amazonaws.com" } }
      },
    ]
    error_message = "repository-wide/ADR-0209 の集合を持たない partition で、委任管理者の policy が、Macie の Organizations の権限と GuardDuty・Inspector・Security Hub・Macie の文とリージョンの Deny を外した、主体の条件つきの登録と信頼アクセスと CloudTrail の文だけになっていません。"
  }

  assert {
    condition     = !strcontains(aws_iam_role_policy.this["plan"].policy, "guardduty:") && !strcontains(aws_iam_role_policy.this["plan"].policy, "inspector2:") && !strcontains(aws_iam_role_policy.this["plan"].policy, "securityhub:") && !strcontains(aws_iam_role_policy.this["plan"].policy, "macie2:") && !strcontains(aws_iam_role_policy.this["plan"].policy, "DenyDelegatedAdminOutsideRegions")
    error_message = "repository-wide/ADR-0209 の集合を持たない partition で、plan の role が GuardDuty・Inspector・Security Hub・Macie の読み取りと、リージョンの Deny を外していません。"
  }

  assert {
    condition = (
      one([for s in jsondecode(aws_iam_policy.governance_2[0].policy).Statement : [s.Resource, s.Condition] if s.Sid == "CreateCloudTrailServiceLinkedRole"]) == [
        "arn:aws-us-gov:iam::210987654321:role/aws-service-role/cloudtrail.amazonaws.com/AWSServiceRoleForCloudTrail",
        { StringEquals = { "iam:AWSServiceName" = "cloudtrail.amazonaws.com" } },
      ] &&
      one([for s in jsondecode(aws_iam_policy.governance_2[0].policy).Statement : s.Resource if s.Sid == "RegisterDelegatedAdministrators"]) == ["arn:aws-us-gov:organizations::210987654321:account/o-*/*"] &&
      one([for s in jsondecode(aws_iam_policy.governance_2[0].policy).Statement : s.Resource if s.Sid == "ReadAbsentCloudTrailServiceLinkedRoles"]) == [
        "arn:aws-us-gov:iam::210987654321:role/AWSServiceRoleForCloudTrail",
        "arn:aws-us-gov:iam::210987654321:role/AWSServiceRoleForCloudTrailEventContext",
      ]
    )
    error_message = "委任管理者の policy の Resource が、partition・アカウントから組まれていません。"
  }

  assert {
    condition = [for s in jsondecode(aws_iam_policy.members[0].policy).Statement : [s.Resource, try(s.Condition, null)] if contains(["UpdateMemberRoleStackSets", "UpdateMemberRoleStackSetType", "ManageMemberRoleStackInstances", "LimitMemberRoleStackInstanceRegions", "AssumeBootstrapAccessRoles"], s.Sid)] == [
      [[
        "arn:aws-us-gov:cloudformation:us-gov-west-1:210987654321:stackset/t4bp-break-glass:*",
        "arn:aws-us-gov:cloudformation:us-gov-west-1:210987654321:stackset/t4bp-bootstrap-read:*",
        "arn:aws-us-gov:cloudformation::210987654321:stackset-target/t4bp-break-glass:*",
        "arn:aws-us-gov:cloudformation::210987654321:stackset-target/t4bp-bootstrap-read:*",
      ], null],
      [["arn:aws-us-gov:cloudformation:*::type/resource/AWS-IAM-Role"], null],
      [[
        "arn:aws-us-gov:cloudformation:us-gov-west-1:210987654321:stackset/t4bp-break-glass:*",
        "arn:aws-us-gov:cloudformation:us-gov-west-1:210987654321:stackset/t4bp-bootstrap-read:*",
        "arn:aws-us-gov:cloudformation::210987654321:stackset-target/t4bp-break-glass:*",
        "arn:aws-us-gov:cloudformation::210987654321:stackset-target/t4bp-bootstrap-read:*",
      ], null],
      [["arn:aws-us-gov:cloudformation:us-gov-west-1::type/resource/AWS-IAM-Role"], { "ForAllValues:StringEquals" = { "cloudformation:TargetRegion" = "us-gov-west-1" }, Null = { "cloudformation:TargetRegion" = "false" } }],
      [["arn:aws-us-gov:iam::111111111111:role/OrganizationAccountAccessRole"], null],
    ]
    error_message = "メンバーの role の StackSet の書き込みと、立ち上げの中のメンバーの引き受けの Resource と条件が、partition・region・アカウントと role の名前から組まれていません（stackset-target は region を空、type はアカウントを空にし、UpdateStackSet では region を `*`、stack instance の操作では provider の region にする）。"
  }

  assert {
    condition = jsonencode([for s in jsondecode(aws_iam_policy.members[0].policy).Statement : [s.Sid, s.Effect, s.Action] if contains(["UpdateMemberRoleStackSets", "UpdateMemberRoleStackSetType", "ManageMemberRoleStackInstances", "LimitMemberRoleStackInstanceRegions"], s.Sid)]) == jsonencode([
      ["UpdateMemberRoleStackSets", "Allow", "cloudformation:UpdateStackSet"],
      ["UpdateMemberRoleStackSetType", "Allow", "cloudformation:UpdateStackSet"],
      ["ManageMemberRoleStackInstances", "Allow", ["cloudformation:CreateStackInstances", "cloudformation:UpdateStackInstances"]],
      ["LimitMemberRoleStackInstanceRegions", "Allow", ["cloudformation:CreateStackInstances", "cloudformation:UpdateStackInstances"]],
    ])
    error_message = "メンバーの role の StackSet の書き込みと stack instance の操作の4文の並び・Effect・Action が、data source を変えた入力で変わっています。"
  }

  assert {
    condition     = alltrue([for p in [aws_iam_policy.governance_read[0].policy] : one([for s in jsondecode(p).Statement : s.Resource if s.Sid == "ReadMemberRoleStackSets"]) == ["arn:aws-us-gov:cloudformation:us-gov-west-1:210987654321:stackset/t4bp-break-glass:*", "arn:aws-us-gov:cloudformation:us-gov-west-1:210987654321:stackset/t4bp-bootstrap-read:*"]])
    error_message = "plan と apply-identity が共有する統制の読み取りの policy の、メンバーの role の StackSet の読み取りの Resource が、partition・region・アカウントと role の名前から組まれていません。"
  }

  assert {
    condition     = one([for s in jsondecode(aws_iam_role_policy.this["plan"].policy).Statement : s.Resource if s.Sid == "AssumeBootstrapReadRoles"]) == ["arn:aws-us-gov:iam::111111111111:role/bootstrap/t4bp-bootstrap-read"]
    error_message = "plan の role の立ち上げの読み取りの role の引き受けの Resource が、partition と入力のアカウント・path・名前から組まれていません。"
  }

  # 使うリージョンの集合を持たない partition の admin。統制の policy は在り、GuardDuty の SLR の文は無い。
  assert {
    condition     = length(aws_iam_policy.governance_2) == 1 && length(aws_iam_policy.governance_read_3) == 1
    error_message = "governance_follows_data_sources: -governance-2 と -governance-read-3 がちょうど1つずつありません（GuardDuty の SLR の文の無さを確かめる対象が無い）。"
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
    error_message = "governance_follows_data_sources: role に付く managed policy のどれかが、GuardDuty の SLR の文を数える policy の集合に無く、走査から漏れます。"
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
    error_message = "governance_follows_data_sources: GuardDuty の SLR を名指す文が、role ごとの期待と違います。"
  }

  assert {
    condition = [for st in jsondecode(aws_iam_policy.governance_read_3[0].policy).Statement : st if endswith(st.Sid, "ByArn")] == [
      { Sid = "ReadMemberAccountsByArn", Effect = "Allow", Action = ["organizations:DescribeAccount", "organizations:ListParents", "organizations:ListTagsForResource"], Resource = ["arn:aws-us-gov:organizations::210987654321:account/o-exampleorg/210987654321"] },
    ]
    error_message = "完全な ARN の読み取りが、この run の partition とアカウントの管理アカウントの ARN だけになっていません。"
  }
}

# us-east-1 は provider の region と重ねず、aws の partition の外では足さない（repository-wide/ADR-0208 決定4・5）。
run "workload_regions_in_us_east_1" {
  command   = apply
  state_key = "workload_regions_in_us_east_1"

  variables {
    state_key_arn  = "arn:aws:kms:us-east-1:123456789012:key/1234abcd-12ab-34cd-56ef-1234567890ab"
    output_key_arn = "arn:aws:kms:us-east-1:123456789012:key/5678abcd-12ab-34cd-56ef-1234567890ab"
  }
  override_data {
    target = data.aws_region.current
    values = { region = "us-east-1" }
  }

  assert {
    condition = [for st in jsondecode(aws_iam_policy.boundary["ops-notification"].policy).Statement : [st.Resource, try(st.Condition, null)] if st.Effect == "Allow" && st.Resource != "*" && !contains(flatten([try(st.Action, [])]), "cloudwatch:DescribeAlarms")] == [
      [["arn:aws:sns:us-east-1:123456789012:tabp-admin-ops-notification", "arn:aws:sns:us-east-1:123456789012:tabp-admin-ops-notification-us-east-1"], null],
      [["arn:aws:kms:us-east-1:123456789012:key/*"], { StringEquals = { "kms:ViaService" = ["sns.us-east-1.amazonaws.com"] } }],
    ]
    error_message = "provider の region が us-east-1 のとき、boundary の Resource と kms:ViaService が us-east-1 の1つになっていません。"
  }

  # 委任管理者の指定のリージョンの Deny は、使うリージョン（us-east-1 の1つ）に限る（repository-wide/ADR-0209 決定4・8）。
  assert {
    condition     = [for d in [aws_iam_policy.governance_read_3[0].policy, aws_iam_policy.governance_2[0].policy, aws_iam_role_policy.this["plan"].policy] : one([for s in jsondecode(d).Statement : s.Condition.StringNotEquals["aws:RequestedRegion"] if s.Sid == "DenyDelegatedAdminOutsideRegions"])] == [["us-east-1"], ["us-east-1"], ["us-east-1"]]
    error_message = "-governance-read-3 と -governance-2 と plan の inline policy の委任管理者の指定のリージョンの Deny が、使うリージョン（us-east-1 の1つ）の外を拒んでいません。"
  }
}

run "workload_regions_in_aws_cn" {
  command   = apply
  state_key = "workload_regions_in_aws_cn"

  variables {
    organization = {
      id                       = "o-exampleorg"
      root_arn                 = "arn:aws-cn:organizations::123456789012:root/o-exampleorg/r-ab12"
      management_account_arn   = "arn:aws-cn:organizations::123456789012:account/o-exampleorg/123456789012"
      member_account_arns      = {}
      organizational_unit_arns = {}
      policy_arns              = {}
      policy_types             = []
    }
    state_bucket_arn        = "arn:aws-cn:s3:::tabp-admin-tfstate-123456789012-cn-north-1-an"
    state_key_arn           = "arn:aws-cn:kms:cn-north-1:123456789012:key/1234abcd-12ab-34cd-56ef-1234567890ab"
    output_key_arn          = "arn:aws-cn:kms:cn-north-1:123456789012:key/5678abcd-12ab-34cd-56ef-1234567890ab"
    plan_output_bucket_arn  = "arn:aws-cn:s3:::tabp-admin-tfplan-123456789012-cn-north-1-an"
    apply_output_bucket_arn = "arn:aws-cn:s3:::tabp-admin-tfapply-123456789012-cn-north-1-an"
    break_glass_arns        = ["arn:aws-cn:iam::123456789012:user/break-glass/break-glass-1", "arn:aws-cn:iam::123456789012:group/break-glass/break-glass", "arn:aws-cn:iam::123456789012:role/break-glass/tabp-break-glass"]
  }
  override_data {
    target = data.aws_partition.current
    values = { partition = "aws-cn" }
  }
  override_data {
    target = data.aws_region.current
    values = { region = "cn-north-1" }
  }
  override_resource {
    target = aws_iam_openid_connect_provider.github
    values = { arn = "arn:aws-cn:iam::123456789012:oidc-provider/token.actions.githubusercontent.com" }
  }

  assert {
    condition     = one([for st in jsondecode(aws_iam_policy.workload_read.policy).Statement : st.Resource if st.Sid == "ReadWorkloadTopics"]) == ["arn:aws-cn:sns:cn-north-1:123456789012:tabp-admin-ops-notification"]
    error_message = "aws の外の partition で、workload の Resource に us-east-1 が足されています。"
  }

  assert {
    condition = [for p in [aws_iam_policy.workload.policy, aws_iam_policy.workload_read.policy] : [for s in jsondecode(p).Statement : [s.Sid, s.Action, s.Resource] if contains(["ManageWorkloadTopics", "ManageWorkloadSchedules", "ReadWorkloadSchedules"], s.Sid)]] == [[
      ["ManageWorkloadTopics", ["sns:CreateTopic", "sns:SetTopicAttributes"], ["arn:aws-cn:sns:cn-north-1:123456789012:tabp-admin-ops-notification"]],
      ["ManageWorkloadSchedules", ["scheduler:CreateSchedule", "scheduler:CreateScheduleGroup", "scheduler:DeleteSchedule", "scheduler:DeleteScheduleGroup", "scheduler:UpdateSchedule"], ["arn:aws-cn:scheduler:cn-north-1:123456789012:schedule-group/tabp-admin-ops-heartbeat", "arn:aws-cn:scheduler:cn-north-1:123456789012:schedule/tabp-admin-ops-heartbeat/tabp-admin-ops-heartbeat"]],
      ], [
      ["ReadWorkloadSchedules", ["scheduler:GetSchedule", "scheduler:GetScheduleGroup", "scheduler:ListTagsForResource"], ["arn:aws-cn:scheduler:cn-north-1:123456789012:schedule-group/tabp-admin-ops-heartbeat", "arn:aws-cn:scheduler:cn-north-1:123456789012:schedule/tabp-admin-ops-heartbeat/tabp-admin-ops-heartbeat"]],
    ]]
    error_message = "aws の外の partition で、Topic と心拍の schedule の管理と読み取りの Action と Resource が provider の region の通常の名前だけになっていません。"
  }

  assert {
    condition = [for s in jsondecode(aws_iam_policy.workload_3.policy).Statement : s if try(s.Sid, "") == "DeleteWorkloadGroupSchedules"] == [
      { Sid = "DeleteWorkloadGroupSchedules", Effect = "Allow", Action = "scheduler:DeleteSchedule", Resource = ["arn:aws-cn:scheduler:cn-north-1:123456789012:schedule/tabp-admin-ops-heartbeat/*"] },
    ] && length([for p in [aws_iam_policy.workload.policy, aws_iam_policy.workload_2.policy] : p if strcontains(p, "DeleteWorkloadGroupSchedules")]) == 0
    error_message = "aws の外の partition で、常駐の group の中の schedule の削除の文が、provider の region の1本の1文ではありません。"
  }

  assert {
    condition = [for st in jsondecode(aws_iam_policy.workload_read_2.policy).Statement : st.Resource if contains(["ReadWorkloadBudgets", "ReadAnomalyDetection"], st.Sid)] == [
      "arn:aws-cn:budgets::123456789012:budget/tabp-admin-monthly-cost",
      ["arn:aws-cn:ce::123456789012:anomalymonitor/*", "arn:aws-cn:ce::123456789012:anomalysubscription/*"],
    ]
    error_message = "Budgets と Cost Explorer の Resource が、data source の partition から組まれていません。"
  }

  assert {
    condition     = [for st in jsondecode(aws_iam_policy.workload_read.policy).Statement : st.Sid if st.Sid == "ReadChatbotServiceLinkedRole"] == []
    error_message = "aws の外の partition で、workload の読み取りの policy に Chatbot の service-linked role の読み取りの文があります。"
  }

  # 使うリージョンの集合を持たない partition の admin。統制の policy は在り、GuardDuty の SLR の文は無い。
  assert {
    condition     = length(aws_iam_policy.governance_2) == 1 && length(aws_iam_policy.governance_read_3) == 1
    error_message = "workload_regions_in_aws_cn: -governance-2 と -governance-read-3 がちょうど1つずつありません（GuardDuty の SLR の文の無さを確かめる対象が無い）。"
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
    error_message = "workload_regions_in_aws_cn: role に付く managed policy のどれかが、GuardDuty の SLR の文を数える policy の集合に無く、走査から漏れます。"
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
    error_message = "workload_regions_in_aws_cn: GuardDuty の SLR を名指す文が、role ごとの期待と違います。"
  }
}

run "workload_regions_in_aws_iso_b" {
  command   = apply
  state_key = "workload_regions_in_aws_iso_b"

  variables {
    organization = {
      id                       = "o-exampleorg"
      root_arn                 = "arn:aws-iso-b:organizations::123456789012:root/o-exampleorg/r-ab12"
      management_account_arn   = "arn:aws-iso-b:organizations::123456789012:account/o-exampleorg/123456789012"
      member_account_arns      = {}
      organizational_unit_arns = {}
      policy_arns              = {}
      policy_types             = []
    }
    state_bucket_arn        = "arn:aws-iso-b:s3:::tabp-admin-tfstate-123456789012-us-isob-east-1-an"
    state_key_arn           = "arn:aws-iso-b:kms:us-isob-east-1:123456789012:key/1234abcd-12ab-34cd-56ef-1234567890ab"
    output_key_arn          = "arn:aws-iso-b:kms:us-isob-east-1:123456789012:key/5678abcd-12ab-34cd-56ef-1234567890ab"
    plan_output_bucket_arn  = "arn:aws-iso-b:s3:::tabp-admin-tfplan-123456789012-us-isob-east-1-an"
    apply_output_bucket_arn = "arn:aws-iso-b:s3:::tabp-admin-tfapply-123456789012-us-isob-east-1-an"
    break_glass_arns        = ["arn:aws-iso-b:iam::123456789012:user/break-glass/break-glass-1", "arn:aws-iso-b:iam::123456789012:group/break-glass/break-glass", "arn:aws-iso-b:iam::123456789012:role/break-glass/tabp-break-glass"]
  }
  override_data {
    target = data.aws_partition.current
    values = { partition = "aws-iso-b" }
  }
  override_data {
    target = data.aws_region.current
    values = { region = "us-isob-east-1" }
  }
  override_resource {
    target = aws_iam_openid_connect_provider.github
    values = { arn = "arn:aws-iso-b:iam::123456789012:oidc-provider/token.actions.githubusercontent.com" }
  }

  assert {
    condition     = one([for st in jsondecode(aws_iam_policy.workload_read.policy).Statement : st.Resource if st.Sid == "ReadWorkloadTopics"]) == ["arn:aws-iso-b:sns:us-isob-east-1:123456789012:tabp-admin-ops-notification"]
    error_message = "aws の外の partition で、workload の Resource に us-east-1 が足されています。"
  }

  assert {
    condition = [for st in jsondecode(aws_iam_policy.workload_read_2.policy).Statement : st.Resource if contains(["ReadWorkloadBudgets", "ReadAnomalyDetection"], st.Sid)] == [
      "arn:aws-iso-b:budgets::123456789012:budget/tabp-admin-monthly-cost",
      ["arn:aws-iso-b:ce::123456789012:anomalymonitor/*", "arn:aws-iso-b:ce::123456789012:anomalysubscription/*"],
    ]
    error_message = "Budgets と Cost Explorer の Resource が、data source の partition から組まれていません。"
  }

  assert {
    condition     = [for st in jsondecode(aws_iam_policy.workload_read.policy).Statement : st.Sid if st.Sid == "ReadChatbotServiceLinkedRole"] == []
    error_message = "aws の外の partition で、workload の読み取りの policy に Chatbot の service-linked role の読み取りの文があります。"
  }

  # 使うリージョンの集合を持たない partition の admin。統制の policy は在り、GuardDuty の SLR の文は無い。
  assert {
    condition     = length(aws_iam_policy.governance_2) == 1 && length(aws_iam_policy.governance_read_3) == 1
    error_message = "workload_regions_in_aws_iso_b: -governance-2 と -governance-read-3 がちょうど1つずつありません（GuardDuty の SLR の文の無さを確かめる対象が無い）。"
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
    error_message = "workload_regions_in_aws_iso_b: role に付く managed policy のどれかが、GuardDuty の SLR の文を数える policy の集合に無く、走査から漏れます。"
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
    error_message = "workload_regions_in_aws_iso_b: GuardDuty の SLR を名指す文が、role ごとの期待と違います。"
  }
}

run "rejects_empty_name_prefix" {
  command = plan

  variables {
    name_prefix = ""
  }

  expect_failures = [var.name_prefix]
}

run "rejects_name_prefix_without_env" {
  command = plan

  variables {
    name_prefix = "tabp"
  }

  expect_failures = [var.name_prefix]
}

run "rejects_name_prefix_with_empty_env" {
  command = plan

  variables {
    name_prefix = "tabp-"
  }

  expect_failures = [var.name_prefix]
}

run "rejects_name_prefix_with_uppercase_project" {
  command = plan

  variables {
    name_prefix = "TABP-dev"
  }

  expect_failures = [var.name_prefix]
}

run "baseline_arns_follow_data_sources" {
  command = apply

  variables {
    organization = {
      id                       = "o-exampleorg"
      root_arn                 = "arn:aws:organizations::210987654321:root/o-exampleorg/r-ab12"
      management_account_arn   = "arn:aws:organizations::210987654321:account/o-exampleorg/210987654321"
      member_account_arns      = {}
      organizational_unit_arns = {}
      policy_arns              = {}
      policy_types             = []
    }
    name_prefix    = "t4bp-dev"
    state_key_arn  = "arn:aws:kms:eu-west-1:210987654321:key/abcdef01-2345-6789-abcd-ef0123456789"
    output_key_arn = "arn:aws:kms:eu-west-1:210987654321:key/5678abcd-2345-6789-abcd-ef0123456789"
    break_glass_arns = [
      "arn:aws:iam::210987654321:user/break-glass/break-glass-1",
      "arn:aws:iam::210987654321:user/break-glass/break-glass-2",
      "arn:aws:iam::210987654321:group/break-glass/break-glass",
      "arn:aws:iam::210987654321:role/break-glass/tabp-break-glass",
    ]
  }

  override_data {
    target = data.aws_region.current
    values = { region = "eu-west-1" }
  }
  override_data {
    target = data.aws_caller_identity.current
    values = { account_id = "210987654321" }
  }

  # account-baseline の構成物の ARN（deployment-identity/ADR-0201 決定13）。region は `*` で、集合は Deny が持つ。
  assert {
    condition = { for st in concat(jsondecode(aws_iam_policy.workload_2.policy).Statement, jsondecode(aws_iam_policy.workload_read.policy).Statement) : st.Sid => st.Resource if contains(["PutAlternateContact", "CreateConfigServiceLinkedRole", "CreateAnalyzerServiceLinkedRole", "ManageConfigRecorders", "CreateAnalyzers", "UpdateSsmServiceSettings", "ReadConfigRecorders", "ReadAnalyzers"], st.Sid) } == {
      PutAlternateContact             = "arn:aws:account::210987654321:account"
      CreateConfigServiceLinkedRole   = "arn:aws:iam::210987654321:role/aws-service-role/config.amazonaws.com/AWSServiceRoleForConfig"
      CreateAnalyzerServiceLinkedRole = "arn:aws:iam::210987654321:role/aws-service-role/access-analyzer.amazonaws.com/AWSServiceRoleForAccessAnalyzer"
      ManageConfigRecorders           = "arn:aws:config:*:210987654321:configuration-recorder/t4bp-dev/*"
      CreateAnalyzers                 = "arn:aws:access-analyzer:*:210987654321:analyzer/t4bp-dev-external"
      UpdateSsmServiceSettings        = ["arn:aws:ssm:*:210987654321:servicesetting/ssm/documents/console/public-sharing-permission", "arn:aws:ssm:*:210987654321:servicesetting/ssm/automation/customer-script-log-destination"]
      ReadConfigRecorders             = "arn:aws:config:*:210987654321:configuration-recorder/t4bp-dev/*"
      ReadAnalyzers                   = "arn:aws:access-analyzer:*:210987654321:analyzer/t4bp-dev-external"
    }
    error_message = "account-baseline の構成物の Resource が、partition・アカウント・name_prefix から組まれていないか、region が * ではありません。"
  }

  # repository-wide/ADR-0301 決定11 の但し書き。
  assert {
    condition = [for role in ["plan", "apply"] : toset(flatten([for st in [for x in jsondecode(aws_iam_role_policy.this[role].policy).Statement : x if contains(keys(x), "Sid")] : st.Action if contains(["DenyBaselineOutsideRegions", "DenyBaselineOutsideUsedRegions"], st.Sid)]))] == [
      toset(flatten([for st in jsondecode(aws_iam_policy.workload_read.policy).Statement : st.Action if contains(["ReadConfigRecorders", "ReadAnalyzers", "ReadSsmServiceSettings", "ReadDeliveryChannels", "ReadRetentionConfigurations", "ReadEbsEncryptionByDefault", "DescribeRegions", "ReadVpcBlockPublicAccess", "ReadDefaultVpcs", "ReadEmrBlockPublicAccess", "ReadRegistryScanningConfiguration"], st.Sid)])),
      toset(flatten([for st in concat(jsondecode(aws_iam_policy.workload_read.policy).Statement, jsondecode(aws_iam_policy.workload_2.policy).Statement) : st.Action if contains(["ReadConfigRecorders", "ReadAnalyzers", "ReadSsmServiceSettings", "ReadDeliveryChannels", "ReadRetentionConfigurations", "ReadEbsEncryptionByDefault", "DescribeRegions", "ReadVpcBlockPublicAccess", "ReadDefaultVpcs", "ReadEmrBlockPublicAccess", "ReadRegistryScanningConfiguration", "ManageConfigRecorders", "CreateAnalyzers", "UpdateSsmServiceSettings", "PutDeliveryChannels", "PutRetentionConfigurations", "EnableEbsEncryptionByDefault", "ModifyVpcBlockPublicAccess", "PutEmrBlockPublicAccess", "PutRegistryScanningConfiguration"], st.Sid)])),
    ]
    error_message = "DenyBaselineOutsideRegions と DenyBaselineOutsideUsedRegions の Action を合わせたものが、plan と apply の role のリージョンごとの account-baseline の Allow の Action と一致しません。"
  }

  assert {
    condition = [for role in ["plan", "apply"] : jsonencode({ for st in [for x in jsondecode(aws_iam_role_policy.this[role].policy).Statement : x if contains(keys(x), "Sid")] : st.Sid => [
      distinct([for a in st.Action : startswith(a, "config:") || startswith(a, "ecr:")]), st.Condition.StringNotEquals["aws:RequestedRegion"]
      ] if contains(["DenyBaselineOutsideRegions", "DenyBaselineOutsideUsedRegions"], st.Sid) })] == [for role in ["plan", "apply"] : jsonencode({
      DenyBaselineOutsideUsedRegions = [[true], ["eu-west-1", "us-east-1"]]
      DenyBaselineOutsideRegions = [[false], [
        "ap-northeast-1", "ap-northeast-2", "ap-northeast-3", "ap-south-1", "ap-southeast-1", "ap-southeast-2", "ca-central-1", "eu-central-1",
        "eu-north-1", "eu-west-1", "eu-west-2", "eu-west-3", "sa-east-1", "us-east-1", "us-east-2", "us-west-1", "us-west-2",
      ]]
    })]
    error_message = "plan か apply の role で、Config と registry のスキャンの設定の Action の Deny が使うリージョン（eu-west-1 と us-east-1）の外を、ほかの Action の Deny が集合の外を拒む形になっていません。"
  }

  # workload-2 の account-baseline の文のうち、アカウントに1つの設定の文の外に足した文は、Deny に入らなければ落ちる。finops の文は global の Action なので除く。
  assert {
    condition = length(setsubtract(
      toset(flatten([for st in jsondecode(aws_iam_policy.workload_2.policy).Statement : st.Action if !contains(["PutAlternateContact", "CreateConfigServiceLinkedRole", "CreateAnalyzerServiceLinkedRole", "PassConfigServiceLinkedRole", "PutAccountPublicAccessBlock", "UpdatePasswordPolicy", "ManageWorkloadBudgets", "CreateAnomalyMonitors", "CreateAnomalySubscriptions", "ManageAnomalyDetection"], st.Sid)])),
      toset(flatten([for st in [for x in jsondecode(aws_iam_role_policy.this["apply"].policy).Statement : x if contains(keys(x), "Sid")] : st.Action if contains(["DenyBaselineOutsideRegions", "DenyBaselineOutsideUsedRegions"], st.Sid)])),
    )) == 0
    error_message = "workload-2 のリージョンごとの文の Action に、DenyBaselineOutsideRegions にも DenyBaselineOutsideUsedRegions にも無いものがあります。"
  }
}

run "baseline_partition_unsupported_member" {
  command = apply

  variables {
    organization = {
      id                       = "o-exampleorg"
      root_arn                 = "arn:aws-us-gov:organizations::210987654321:root/o-exampleorg/r-ab12"
      management_account_arn   = "arn:aws-us-gov:organizations::210987654321:account/o-exampleorg/210987654321"
      member_account_arns      = {}
      organizational_unit_arns = {}
      policy_arns              = {}
      policy_types             = []
    }
    name_prefix                  = "t4bp-dev"
    env                          = "dev"
    image_registry_repositories  = ["app"]
    provision_service            = true
    service                      = { github = { owner = "acme", owner_id = "182787471", repository = "service", repository_id = "1494671082" }, bucket_names = { state = "tabp-svc-dev-tfstate-123456789012-ap-northeast-1-an", plan = "tabp-svc-dev-tfplan-123456789012-ap-northeast-1-an", apply = "tabp-svc-dev-tfapply-123456789012-ap-northeast-1-an" }, key_alias_names = { state = "alias/tabp-svc-dev-tfstate", output = "alias/tabp-svc-dev-tfoutput" }, contract_version = "1", state_keys = ["service/terraform.tfstate"], registry_project = "acmesvc" }
    service_state_key_arn        = "arn:aws:kms:ap-northeast-1:123456789012:key/1234abcd-12ab-34cd-56ef-1234567890ab"
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
    state_key_arn                = "arn:aws-us-gov:kms:us-gov-west-1:210987654321:key/abcdef01-2345-6789-abcd-ef0123456789"
    output_key_arn               = "arn:aws-us-gov:kms:us-gov-west-1:210987654321:key/5678abcd-2345-6789-abcd-ef0123456789"
    break_glass_arns = [
      "arn:aws-us-gov:iam::210987654321:user/break-glass/break-glass-1",
      "arn:aws-us-gov:iam::210987654321:user/break-glass/break-glass-2",
      "arn:aws-us-gov:iam::210987654321:group/break-glass/break-glass",
      "arn:aws-us-gov:iam::210987654321:role/break-glass/tabp-break-glass",
    ]
  }

  override_data {
    target = data.aws_partition.current
    values = { partition = "aws-us-gov" }
  }
  override_data {
    target = data.aws_region.current
    values = { region = "us-gov-west-1" }
  }
  override_data {
    target = data.aws_caller_identity.current
    values = { account_id = "210987654321" }
  }

  assert {
    condition     = [for st in jsondecode(aws_iam_policy.workload_2.policy).Statement : st.Sid] == ["PutAlternateContact", "CreateConfigServiceLinkedRole", "CreateAnalyzerServiceLinkedRole", "PassConfigServiceLinkedRole", "PutAccountPublicAccessBlock", "UpdatePasswordPolicy", "ManageWorkloadBudgets", "CreateAnomalyMonitors", "CreateAnomalySubscriptions", "ManageAnomalyDetection"]
    error_message = "集合を持たない partition のメンバーの workload-2 が、アカウントに1つの設定の文（password policy の更新を含む）と finops の文だけになっていません。"
  }

  assert {
    condition = alltrue([for p in concat(
      [aws_iam_policy.workload_read.policy, aws_iam_policy.workload_2.policy],
      [for r in values(aws_iam_role_policy.this) : r.policy],
    ) : !strcontains(p, "RegistryScanningConfiguration")])
    error_message = "集合を持たない partition のメンバーに、registry のスキャンの設定の Action があります（リージョンの Deny が無いので置かない）。"
  }
}

# registry のスキャンの設定の権限は account-baseline の分として扱う（deployment-identity/ADR-0201 決定13、image-registry/ADR-0301 決定1）。
run "registry_scanning_in_member" {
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
    condition = [for p in [aws_iam_policy.workload_read.policy, aws_iam_policy.workload_2.policy] : [
      for st in jsondecode(p).Statement : st if anytrue([for a in flatten([st.Action]) : strcontains(a, "RegistryScanningConfiguration")])
      ]] == [
      [{ Sid = "ReadRegistryScanningConfiguration", Effect = "Allow", Action = "ecr:GetRegistryScanningConfiguration", Resource = "*" }],
      [{ Sid = "PutRegistryScanningConfiguration", Effect = "Allow", Action = "ecr:PutRegistryScanningConfiguration", Resource = "*" }],
    ]
    error_message = "メンバーで、registry のスキャンの設定の読み取りが -workload-read に、書き込みが -workload-2 に、Resource \"*\" の1つの文としてありません。"
  }

  assert {
    condition = [for role in ["plan", "apply"] : jsonencode({
      for st in [for x in jsondecode(aws_iam_role_policy.this[role].policy).Statement : x if contains(keys(x), "Sid")] : st.Sid => sort([for a in st.Action : a if startswith(a, "ecr:")])
      if contains(["DenyBaselineOutsideRegions", "DenyBaselineOutsideUsedRegions"], st.Sid)
      })] == [
      jsonencode({ DenyBaselineOutsideRegions = [], DenyBaselineOutsideUsedRegions = ["ecr:GetRegistryScanningConfiguration"] }),
      jsonencode({ DenyBaselineOutsideRegions = [], DenyBaselineOutsideUsedRegions = ["ecr:GetRegistryScanningConfiguration", "ecr:PutRegistryScanningConfiguration"] }),
    ]
    error_message = "registry のスキャンの設定の Action が、plan の role では読み取りだけ、apply の role では読み書きとして、使うリージョンの外を拒む Deny にだけ入っていません。"
  }

  assert {
    condition = [for role in ["plan", "apply"] : [
      for st in jsondecode(aws_iam_role_policy.this[role].policy).Statement : [st.Effect, st.Resource, st.Condition]
      if st.Effect == "Deny" && anytrue([for a in flatten([try(st.Action, [])]) : startswith(a, "ecr:")])
      ]] == [for role in ["plan", "apply"] : [
      ["Deny", "*", { StringNotEquals = { "aws:RequestedRegion" = ["ap-northeast-1", "us-east-1"] } }],
    ]]
    error_message = "メンバーの plan か apply の role で、registry のスキャンの設定の Action を拒む Deny が1つではないか、使うリージョン（ap-northeast-1 と us-east-1）の外を拒む形になっていません。"
  }

  assert {
    condition     = alltrue([for p in concat(aws_iam_policy.image_registry[*].policy, aws_iam_policy.image_registry_read[*].policy) : !strcontains(p, "RegistryScanningConfiguration")]) && length(aws_iam_policy.image_registry) == 1
    error_message = "image-registry の policy に、registry のスキャンの設定の Action があります。"
  }
}

# 管理アカウントを外すのは Inspector の範囲に合わせるため（security-tooling/ADR-0401 決定6）。
run "registry_scanning_not_in_admin" {
  command = apply

  assert {
    condition = alltrue([for p in concat(
      [aws_iam_policy.workload_read.policy, aws_iam_policy.workload_2.policy],
      [for r in values(aws_iam_role_policy.this) : r.policy],
    ) : !strcontains(p, "RegistryScanningConfiguration")])
    error_message = "管理アカウントに、registry のスキャンの設定の Action があります。"
  }

  assert {
    condition = [for role in ["plan", "apply"] : length([
      for st in [for x in jsondecode(aws_iam_role_policy.this[role].policy).Statement : x if contains(keys(x), "Sid")] : st if st.Sid == "DenyBaselineOutsideUsedRegions" && alltrue([for a in st.Action : startswith(a, "config:")]) && length(st.Action) > 0
    ])] == [1, 1]
    error_message = "管理アカウントの plan か apply の role で、Config の Action を使うリージョンの外で拒む Deny が無くなっています。"
  }
}

# 立ち上げの読み取りの role を配る StackSet は管理アカウントにだけ在り、メンバーの引き受けも管理アカウントの CI だけが行う。
run "rejects_admin_without_bootstrap_read_role" {
  command = plan

  variables {
    bootstrap_read_role = null
  }

  expect_failures = [aws_iam_role_policy.apply_identity]
}

run "rejects_bootstrap_read_role_outside_admin" {
  command = plan

  variables {
    name_prefix                  = "tabp-dev"
    env                          = "dev"
    image_registry_repositories  = ["app"]
    provision_service            = true
    service                      = { github = { owner = "acme", owner_id = "182787471", repository = "service", repository_id = "1494671082" }, bucket_names = { state = "tabp-svc-dev-tfstate-123456789012-ap-northeast-1-an", plan = "tabp-svc-dev-tfplan-123456789012-ap-northeast-1-an", apply = "tabp-svc-dev-tfapply-123456789012-ap-northeast-1-an" }, key_alias_names = { state = "alias/tabp-svc-dev-tfstate", output = "alias/tabp-svc-dev-tfoutput" }, contract_version = "1", state_keys = ["service/terraform.tfstate"], registry_project = "acmesvc" }
    service_state_key_arn        = "arn:aws:kms:ap-northeast-1:123456789012:key/1234abcd-12ab-34cd-56ef-1234567890ab"
    bootstrap_member_account_ids = {}
  }

  expect_failures = [aws_iam_role_policy.apply_identity]
}

run "rejects_bootstrap_accounts_outside_admin" {
  command = plan

  variables {
    name_prefix                 = "tabp-dev"
    env                         = "dev"
    image_registry_repositories = ["app"]
    provision_service           = true
    service                     = { github = { owner = "acme", owner_id = "182787471", repository = "service", repository_id = "1494671082" }, bucket_names = { state = "tabp-svc-dev-tfstate-123456789012-ap-northeast-1-an", plan = "tabp-svc-dev-tfplan-123456789012-ap-northeast-1-an", apply = "tabp-svc-dev-tfapply-123456789012-ap-northeast-1-an" }, key_alias_names = { state = "alias/tabp-svc-dev-tfstate", output = "alias/tabp-svc-dev-tfoutput" }, contract_version = "1", state_keys = ["service/terraform.tfstate"], registry_project = "acmesvc" }
    service_state_key_arn       = "arn:aws:kms:ap-northeast-1:123456789012:key/1234abcd-12ab-34cd-56ef-1234567890ab"
    bootstrap_read_role         = null
  }

  expect_failures = [aws_iam_role_policy.apply_identity]
}

run "no_bootstrap_assume_without_accounts" {
  command = plan

  variables {
    bootstrap_member_account_ids = {}
  }

  assert {
    condition = alltrue([
      for p in [aws_iam_role_policy.this["plan"].policy, aws_iam_role_policy.apply_identity.policy, aws_iam_policy.members[0].policy, aws_iam_policy.governance[0].policy, aws_iam_policy.governance_read[0].policy, aws_iam_policy.manage.policy] :
      !strcontains(p, "sts:AssumeRole\"")
    ])
    error_message = "立ち上げの中のアカウントが無いのに、CI の role の権限に sts:AssumeRole があります。"
  }

  assert {
    condition     = one([for s in jsondecode(aws_iam_policy.governance_read[0].policy).Statement : s.Resource if s.Sid == "ReadMemberRoleStackSets"]) == ["arn:aws:cloudformation:ap-northeast-1:123456789012:stackset/tabp-break-glass:*", "arn:aws:cloudformation:ap-northeast-1:123456789012:stackset/tabp-bootstrap-read:*"]
    error_message = "立ち上げの中のアカウントが無くても、plan の role は立ち上げの読み取りの StackSet を読めなければなりません。"
  }
}

# 同じ ID が2つの env に在っても、引き受けの Resource は1つにする。
run "bootstrap_assume_per_account" {
  command = plan

  variables {
    bootstrap_member_account_ids = { dev = "111111111111", stg = "111111111111" }
  }

  assert {
    condition     = one([for s in jsondecode(aws_iam_role_policy.this["plan"].policy).Statement : s.Resource if s.Sid == "AssumeBootstrapReadRoles"]) == ["arn:aws:iam::111111111111:role/bootstrap/tabp-bootstrap-read"]
    error_message = "plan の role の引き受けの Resource が、アカウントごとの読み取りの role の ARN 1つずつになっていません。"
  }

  assert {
    condition     = one([for s in jsondecode(aws_iam_policy.members[0].policy).Statement : s.Resource if s.Sid == "AssumeBootstrapAccessRoles"]) == ["arn:aws:iam::111111111111:role/OrganizationAccountAccessRole"]
    error_message = "apply-identity の引き受けの Resource が、アカウントごとの OrganizationAccountAccessRole の ARN 1つずつになっていません。"
  }
}

# 内部の module は名前を検証しない。StackSet の名前の precondition が、root の validation が緩んだときの守りになる。
run "rejects_bootstrap_read_role_name_with_underscore_in_admin" {
  command = plan

  variables {
    bootstrap_read_role = { name = "tabp_bootstrap_read", path = "/bootstrap/" }
  }

  expect_failures = [aws_iam_role_policy.apply_identity]
}

# deployment-identity/ADR-0201 決定21。Identity Center の2つの policy は、管理アカウントで付与の条件に常に登録し、
# インスタンスを受けないときは作らず、排他の attachment にも載せない。
run "identity_center_policies_registered_without_instance" {
  command = apply

  assert {
    condition = (
      length(aws_iam_policy.governance_3) + length(aws_iam_policy.governance_read_2) + length(aws_iam_role_policy_attachment.governance_3) + length(aws_iam_role_policy_attachment.plan_governance_read_2) == 0 &&
      contains(one([for s in jsondecode(aws_iam_role_policy.apply_identity.policy).Statement : s.Condition.ArnEquals["iam:PolicyARN"] if s.Sid == "AttachApplyIdentityPolicies"]), "arn:aws:iam::123456789012:policy/tabp-admin-ci-apply-identity-governance-3") &&
      contains(one([for s in jsondecode(aws_iam_role_policy.apply_identity.policy).Statement : s.Condition.ArnEquals["iam:PolicyARN"] if s.Sid == "AttachApplyIdentityPolicies"]), "arn:aws:iam::123456789012:policy/tabp-admin-ci-governance-read-2") &&
      contains(one([for s in jsondecode(aws_iam_policy.manage.policy).Statement : s.Condition.ArnEquals["iam:PolicyARN"] if s.Sid == "AttachPlanReadPolicy"]), "arn:aws:iam::123456789012:policy/tabp-admin-ci-governance-read-2")
    )
    error_message = "Identity Center のインスタンスを受けないのに governance-3 か governance-read-2 を作っているか、付与の条件に登録していません。"
  }

  assert {
    condition     = length([for s in jsondecode(aws_iam_policy.members[0].policy).Statement : s if contains(["ManageIdentityCenterRoles", "AttachIdentityCenterRolePolicies", "ManageIdentityCenterSamlProvider", "IamListRoles", "IamListPolicies"], s.Sid) || anytrue([for a in flatten([s.Action]) : startswith(a, "iam:")])]) == 0
    error_message = "Identity Center のインスタンスを受けないのに、members に Identity Center の role への IAM の書き込みがあります。"
  }

  # 付与の条件は Identity Center の入力によらず同じ ARN の集合を持つ（決定7・21）。
  assert {
    condition = [for sid in ["AttachPlanReadPolicy", "AttachApplyIdentityPolicies"] : one([for s in concat(jsondecode(aws_iam_policy.manage.policy).Statement, jsondecode(aws_iam_role_policy.apply_identity.policy).Statement) : s.Condition.ArnEquals["iam:PolicyARN"] if s.Sid == sid])] == [
      ["arn:aws:iam::123456789012:policy/tabp-admin-ci-apply-workload-read", "arn:aws:iam::123456789012:policy/tabp-admin-ci-apply-workload-read-2", "arn:aws:iam::123456789012:policy/tabp-admin-ci-governance-read", "arn:aws:iam::123456789012:policy/tabp-admin-ci-governance-read-2", "arn:aws:iam::123456789012:policy/tabp-admin-ci-governance-read-3"],
      ["arn:aws:iam::123456789012:policy/tabp-admin-ci-apply-identity-manage", "arn:aws:iam::123456789012:policy/tabp-admin-ci-apply-identity-governance", "arn:aws:iam::123456789012:policy/tabp-admin-ci-apply-identity-governance-2", "arn:aws:iam::123456789012:policy/tabp-admin-ci-apply-identity-governance-5", "arn:aws:iam::123456789012:policy/tabp-admin-ci-apply-identity-governance-6", "arn:aws:iam::123456789012:policy/tabp-admin-ci-apply-identity-members", "arn:aws:iam::123456789012:policy/tabp-admin-ci-governance-read", "arn:aws:iam::123456789012:policy/tabp-admin-ci-governance-read-2", "arn:aws:iam::123456789012:policy/tabp-admin-ci-governance-read-3", "arn:aws:iam::123456789012:policy/tabp-admin-ci-apply-identity-governance-3", "arn:aws:iam::123456789012:policy/tabp-admin-ci-apply-identity-governance-4"],
    ]
    error_message = "plan と apply-identity の role への付与の条件の ARN が、Identity Center の入力によらない統制の読み取りの3つと統制・Identity Center・account status report の policy の集合になっていません。"
  }

  assert {
    condition = (
      length(aws_iam_policy.governance_read_3) == 1 &&
      [for a in [aws_iam_role_policy_attachment.governance_read_3[0], aws_iam_role_policy_attachment.plan_governance_read_3[0]] : a.role] == [aws_iam_role.apply_identity.name, aws_iam_role.this["plan"].name] &&
      alltrue([for k in ["apply_identity", "plan"] : contains(tolist(aws_iam_role_policy_attachments_exclusive.this[k].policy_arns), "arn:aws:iam::123456789012:policy/tabp-admin-ci-governance-read-3")])
    )
    error_message = "Identity Center のインスタンスを受けないとき、委任管理者の指定の読み取りの policy が無いか、plan と apply-identity の role に付いていません。"
  }

  assert {
    condition = alltrue([for k in ["apply_identity", "plan"] : alltrue([
      for a in tolist(aws_iam_role_policy_attachments_exclusive.this[k].policy_arns) :
      !contains(["arn:aws:iam::123456789012:policy/tabp-admin-ci-apply-identity-governance-3", "arn:aws:iam::123456789012:policy/tabp-admin-ci-governance-read-2"], a)
    ])])
    error_message = "作らない governance-3 か governance-read-2 の policy が、排他の attachment に載っています。"
  }

  assert {
    condition     = !strcontains(aws_iam_policy.governance_read[0].policy, "sso:Describe")
    error_message = "Identity Center の permission set の読み取りが、1つ目の統制の読み取りの policy にあります。"
  }
}

# deployment-identity/ADR-0201 決定3・4・7・21 と表。Identity Center のインスタンスを受けると、plan の role には読み取りを
# governance-read-2 で、apply-identity の role には書き込みと同じ読み取りを governance-3 で付ける。
run "identity_center_policies" {
  command = apply

  variables {
    identity_center_instance_arn = "arn:aws:sso:::instance/ssoins-1234567890abcdef"
    # キーの順（log-archive, sandbox, security）と値の順が食い違い、管理アカウントと同じ ID を含む。
    identity_center_member_account_ids = { security = "111111111111", "log-archive" = "333333333333", sandbox = "123456789012" }
  }

  # 委任管理者の指定の読み取りの policy は、Identity Center の入力によらず同じ文を持つ（決定7・21）。
  assert {
    condition = [for st in jsondecode(aws_iam_policy.governance_read_3[0].policy).Statement : st if !endswith(st.Sid, "ByArn")] == [
      { Sid = "OrganizationsListDelegatedAdministrators", Effect = "Allow", Action = "organizations:ListDelegatedAdministrators", Resource = "*" },
      {
        Sid      = "ReadCloudTrailServiceLinkedRoles"
        Effect   = "Allow"
        Action   = "iam:GetRole"
        Resource = ["arn:aws:iam::123456789012:role/aws-service-role/cloudtrail.amazonaws.com/AWSServiceRoleForCloudTrail", "arn:aws:iam::123456789012:role/aws-service-role/context.cloudtrail.amazonaws.com/AWSServiceRoleForCloudTrailEventContext"]
      },
      { Sid = "GuarddutyListOrganizationAdminAccounts", Effect = "Allow", Action = "guardduty:ListOrganizationAdminAccounts", Resource = "*" },
      { Sid = "Inspector2ListDelegatedAdminAccounts", Effect = "Allow", Action = "inspector2:ListDelegatedAdminAccounts", Resource = "*" },
      { Sid = "ReadSecurityHubAdminAccounts", Effect = "Allow", Action = ["securityhub:ListOrganizationAdminAccounts"], Resource = "arn:aws:securityhub:*:123456789012:hub/default" },
      { Sid = "ReadGuardDutyServiceLinkedRole", Effect = "Allow", Action = "iam:GetRole", Resource = ["arn:aws:iam::123456789012:role/aws-service-role/guardduty.amazonaws.com/AWSServiceRoleForAmazonGuardDuty", "arn:aws:iam::123456789012:role/AWSServiceRoleForAmazonGuardDuty"] },
      { Sid = "Macie2ListOrganizationAdminAccounts", Effect = "Allow", Action = "macie2:ListOrganizationAdminAccounts", Resource = "*" },
      {
        Sid       = "DenyDelegatedAdminOutsideRegions"
        Effect    = "Deny"
        Action    = ["guardduty:ListOrganizationAdminAccounts", "inspector2:ListDelegatedAdminAccounts", "macie2:ListOrganizationAdminAccounts", "securityhub:ListOrganizationAdminAccounts"]
        Resource  = "*"
        Condition = { StringNotEquals = { "aws:RequestedRegion" = ["ap-northeast-1", "us-east-1"] } }
      },
    ]
    error_message = "Identity Center のインスタンスを受けたとき、委任管理者の指定の読み取りの policy の文が、委任管理者の一覧と CloudTrail と GuardDuty の SLR と、GuardDuty・Inspector・Security Hub・Macie の委任管理者の読み取りと、その使うリージョンの外の拒否になっていません。"
  }

  # 付与の条件は Identity Center の入力によらず同じ ARN の集合を持つ（決定7・21）。
  assert {
    condition = [for sid in ["AttachPlanReadPolicy", "AttachApplyIdentityPolicies"] : one([for s in concat(jsondecode(aws_iam_policy.manage.policy).Statement, jsondecode(aws_iam_role_policy.apply_identity.policy).Statement) : s.Condition.ArnEquals["iam:PolicyARN"] if s.Sid == sid])] == [
      ["arn:aws:iam::123456789012:policy/tabp-admin-ci-apply-workload-read", "arn:aws:iam::123456789012:policy/tabp-admin-ci-apply-workload-read-2", "arn:aws:iam::123456789012:policy/tabp-admin-ci-governance-read", "arn:aws:iam::123456789012:policy/tabp-admin-ci-governance-read-2", "arn:aws:iam::123456789012:policy/tabp-admin-ci-governance-read-3"],
      ["arn:aws:iam::123456789012:policy/tabp-admin-ci-apply-identity-manage", "arn:aws:iam::123456789012:policy/tabp-admin-ci-apply-identity-governance", "arn:aws:iam::123456789012:policy/tabp-admin-ci-apply-identity-governance-2", "arn:aws:iam::123456789012:policy/tabp-admin-ci-apply-identity-governance-5", "arn:aws:iam::123456789012:policy/tabp-admin-ci-apply-identity-governance-6", "arn:aws:iam::123456789012:policy/tabp-admin-ci-apply-identity-members", "arn:aws:iam::123456789012:policy/tabp-admin-ci-governance-read", "arn:aws:iam::123456789012:policy/tabp-admin-ci-governance-read-2", "arn:aws:iam::123456789012:policy/tabp-admin-ci-governance-read-3", "arn:aws:iam::123456789012:policy/tabp-admin-ci-apply-identity-governance-3", "arn:aws:iam::123456789012:policy/tabp-admin-ci-apply-identity-governance-4"],
    ]
    error_message = "plan と apply-identity の role への付与の条件の ARN が、Identity Center の入力によらない統制の読み取りの3つと統制・Identity Center・account status report の policy の集合になっていません。"
  }

  assert {
    condition = jsondecode(aws_iam_policy.governance_read_2[0].policy) == {
      Version = "2012-10-17"
      Statement = [
        {
          Sid      = "ReadIdentityCenterInstance"
          Effect   = "Allow"
          Action   = ["sso:DescribePermissionSet", "sso:GetInlinePolicyForPermissionSet", "sso:ListAccountAssignments", "sso:ListManagedPoliciesInPermissionSet", "sso:ListTagsForResource"]
          Resource = "arn:aws:sso:::instance/ssoins-1234567890abcdef"
        },
        {
          Sid       = "ReadIdentityCenterPermissionSets"
          Effect    = "Allow"
          Action    = ["sso:DescribePermissionSet", "sso:GetInlinePolicyForPermissionSet", "sso:ListAccountAssignments", "sso:ListManagedPoliciesInPermissionSet", "sso:ListTagsForResource"]
          Resource  = "arn:aws:sso:::permissionSet/ssoins-1234567890abcdef/*"
          Condition = { StringEquals = { "aws:ResourceTag/tabp:permission-set-owner" = "organization-baseline" } }
        },
        {
          Sid      = "ReadIdentityCenterAssignments"
          Effect   = "Allow"
          Action   = "sso:ListAccountAssignments"
          Resource = ["arn:aws:sso:::account/123456789012", "arn:aws:sso:::account/111111111111", "arn:aws:sso:::account/333333333333"]
        },
      ]
    }
    error_message = "Identity Center の読み取りの policy が、インスタンス・所有の tag を持つ permission set・アカウントの読み取りになっていません。"
  }

  assert {
    condition = jsondecode(aws_iam_policy.governance_3[0].policy) == {
      Version = "2012-10-17"
      Statement = [
        {
          Sid    = "ManageIdentityCenterInstance"
          Effect = "Allow"
          Action = [
            "sso:AttachManagedPolicyToPermissionSet",
            "sso:CreateAccountAssignment",
            "sso:CreatePermissionSet",
            "sso:DeleteAccountAssignment",
            "sso:DeleteInlinePolicyFromPermissionSet",
            "sso:DetachManagedPolicyFromPermissionSet",
            "sso:ProvisionPermissionSet",
            "sso:PutInlinePolicyToPermissionSet",
            "sso:UpdatePermissionSet",
          ]
          Resource = "arn:aws:sso:::instance/ssoins-1234567890abcdef"
        },
        {
          Sid      = "TagIdentityCenterInstance"
          Effect   = "Allow"
          Action   = "sso:TagResource"
          Resource = "arn:aws:sso:::instance/ssoins-1234567890abcdef"
          Condition = {
            StringEquals                = { "aws:RequestTag/tabp:permission-set-owner" = "organization-baseline" }
            "ForAllValues:StringEquals" = { "aws:TagKeys" = ["tabp:permission-set-owner"] }
          }
        },
        {
          Sid      = "CreateIdentityCenterPermissionSets"
          Effect   = "Allow"
          Action   = "sso:CreatePermissionSet"
          Resource = "arn:aws:sso:::permissionSet/ssoins-1234567890abcdef/*"
          Condition = {
            StringEquals                = { "aws:RequestTag/tabp:permission-set-owner" = "organization-baseline" }
            "ForAllValues:StringEquals" = { "aws:TagKeys" = ["tabp:permission-set-owner"] }
          }
        },
        {
          Sid      = "TagIdentityCenterPermissionSets"
          Effect   = "Allow"
          Action   = "sso:TagResource"
          Resource = "arn:aws:sso:::permissionSet/ssoins-1234567890abcdef/*"
          Condition = {
            StringEquals = {
              "aws:RequestTag/tabp:permission-set-owner"  = "organization-baseline"
              "aws:ResourceTag/tabp:permission-set-owner" = "organization-baseline"
            }
            "ForAllValues:StringEquals" = { "aws:TagKeys" = ["tabp:permission-set-owner"] }
          }
        },
        {
          Sid    = "ManageIdentityCenterPermissionSets"
          Effect = "Allow"
          Action = [
            "sso:AttachManagedPolicyToPermissionSet",
            "sso:CreateAccountAssignment",
            "sso:DeleteAccountAssignment",
            "sso:DeleteInlinePolicyFromPermissionSet",
            "sso:DetachManagedPolicyFromPermissionSet",
            "sso:ProvisionPermissionSet",
            "sso:PutInlinePolicyToPermissionSet",
            "sso:UpdatePermissionSet",
          ]
          Resource  = "arn:aws:sso:::permissionSet/ssoins-1234567890abcdef/*"
          Condition = { StringEquals = { "aws:ResourceTag/tabp:permission-set-owner" = "organization-baseline" } }
        },
        {
          Sid      = "ManageIdentityCenterAssignments"
          Effect   = "Allow"
          Action   = ["sso:CreateAccountAssignment", "sso:DeleteAccountAssignment", "sso:ProvisionPermissionSet"]
          Resource = ["arn:aws:sso:::account/123456789012", "arn:aws:sso:::account/111111111111", "arn:aws:sso:::account/333333333333"]
        },
        {
          Sid      = "ReadIdentityCenterOperationStatus"
          Effect   = "Allow"
          Action   = ["sso:DescribeAccountAssignmentCreationStatus", "sso:DescribeAccountAssignmentDeletionStatus", "sso:DescribePermissionSetProvisioningStatus"]
          Resource = "arn:aws:sso:::instance/ssoins-1234567890abcdef"
        },
        { Sid = "SsoPutPermissionsPolicy", Effect = "Allow", Action = "sso:PutPermissionsPolicy", Resource = "*" },
        {
          Sid      = "ReadIdentityCenterInstance"
          Effect   = "Allow"
          Action   = ["sso:DescribePermissionSet", "sso:GetInlinePolicyForPermissionSet", "sso:ListAccountAssignments", "sso:ListManagedPoliciesInPermissionSet", "sso:ListTagsForResource"]
          Resource = "arn:aws:sso:::instance/ssoins-1234567890abcdef"
        },
        {
          Sid       = "ReadIdentityCenterPermissionSets"
          Effect    = "Allow"
          Action    = ["sso:DescribePermissionSet", "sso:GetInlinePolicyForPermissionSet", "sso:ListAccountAssignments", "sso:ListManagedPoliciesInPermissionSet", "sso:ListTagsForResource"]
          Resource  = "arn:aws:sso:::permissionSet/ssoins-1234567890abcdef/*"
          Condition = { StringEquals = { "aws:ResourceTag/tabp:permission-set-owner" = "organization-baseline" } }
        },
        {
          Sid      = "ReadIdentityCenterAssignments"
          Effect   = "Allow"
          Action   = "sso:ListAccountAssignments"
          Resource = ["arn:aws:sso:::account/123456789012", "arn:aws:sso:::account/111111111111", "arn:aws:sso:::account/333333333333"]
        },
      ]
    }
    error_message = "governance-3 の文書が、インスタンス・所有の tag を持つ permission set・アカウントの作成と設定と読み取りになっていません。"
  }

  assert {
    condition = [for s in jsondecode(aws_iam_policy.members[0].policy).Statement : s if contains(["ManageIdentityCenterRoles", "AttachIdentityCenterRolePolicies", "ManageIdentityCenterSamlProvider", "IamListRoles", "IamListPolicies"], s.Sid)] == [
      {
        Sid    = "ManageIdentityCenterRoles"
        Effect = "Allow"
        Action = [
          "iam:CreateRole",
          "iam:DeleteRole",
          "iam:DeleteRolePolicy",
          "iam:GetRole",
          "iam:ListAttachedRolePolicies",
          "iam:ListRolePolicies",
          "iam:PutRolePolicy",
          "iam:UpdateRole",
          "iam:UpdateRoleDescription",
        ]
        Resource  = "arn:aws:iam::123456789012:role/aws-reserved/sso.amazonaws.com/ap-northeast-1/AWSReservedSSO_tabp-*"
        Condition = { "ForAnyValue:StringEquals" = { "aws:CalledVia" = ["sso.amazonaws.com"] } }
      },
      {
        Sid      = "AttachIdentityCenterRolePolicies"
        Effect   = "Allow"
        Action   = ["iam:AttachRolePolicy", "iam:DetachRolePolicy"]
        Resource = "arn:aws:iam::123456789012:role/aws-reserved/sso.amazonaws.com/ap-northeast-1/AWSReservedSSO_tabp-*"
        Condition = {
          "ForAnyValue:StringEquals" = { "aws:CalledVia" = ["sso.amazonaws.com"] }
          ArnEquals = { "iam:PolicyARN" = [
            "arn:aws:iam::aws:policy/ReadOnlyAccess",
            "arn:aws:iam::aws:policy/job-function/Billing",
            "arn:aws:iam::aws:policy/AWSSupportAccess",
            "arn:aws:iam::aws:policy/AdministratorAccess",
          ] }
        }
      },
      {
        Sid       = "ManageIdentityCenterSamlProvider"
        Effect    = "Allow"
        Action    = ["iam:CreateSAMLProvider", "iam:GetSAMLProvider", "iam:UpdateSAMLProvider"]
        Resource  = "arn:aws:iam::123456789012:saml-provider/AWSSSO_*_DO_NOT_DELETE"
        Condition = { "ForAnyValue:StringEquals" = { "aws:CalledVia" = ["sso.amazonaws.com"] } }
      },
      { Sid = "IamListRoles", Effect = "Allow", Action = "iam:ListRoles", Resource = "*" },
      { Sid = "IamListPolicies", Effect = "Allow", Action = "iam:ListPolicies", Resource = "*" },
    ]
    error_message = "members の、管理アカウントの Identity Center の role と SAML provider への IAM の書き込みが、決めた5文になっていません。"
  }

  # 決定21 で文を同じ role の同じ役割の policy へ移しても、governance-3 と members を合わせた文の集合は変えない。
  assert {
    condition     = sort(concat([for s in jsondecode(aws_iam_policy.governance_3[0].policy).Statement : s.Sid], [for s in jsondecode(aws_iam_policy.members[0].policy).Statement : s.Sid])) == tolist(["AssumeBootstrapAccessRoles", "AttachIdentityCenterRolePolicies", "CloudformationCreateStackSet", "CreateIdentityCenterPermissionSets", "IamListPolicies", "IamListRoles", "LimitMemberRoleStackInstanceRegions", "ManageIdentityCenterAssignments", "ManageIdentityCenterInstance", "ManageIdentityCenterPermissionSets", "ManageIdentityCenterRoles", "ManageIdentityCenterSamlProvider", "ManageMemberRoleStackInstances", "ReadIdentityCenterAssignments", "ReadIdentityCenterInstance", "ReadIdentityCenterOperationStatus", "ReadIdentityCenterPermissionSets", "SsoPutPermissionsPolicy", "TagIdentityCenterInstance", "TagIdentityCenterPermissionSets", "UpdateMemberRoleStackSetType", "UpdateMemberRoleStackSets"])
    error_message = "governance-3 と members を合わせた文の Sid が、決めた集合（重複なし）になっていません。"
  }

  assert {
    condition     = [for s in jsondecode(aws_iam_policy.governance_3[0].policy).Statement : s if contains(["ReadIdentityCenterInstance", "ReadIdentityCenterPermissionSets", "ReadIdentityCenterAssignments"], s.Sid)] == jsondecode(aws_iam_policy.governance_read_2[0].policy).Statement
    error_message = "apply-identity の governance-3 の Identity Center の読み取りが、plan の role の governance-read-2 と同じ文になっていません。"
  }

  assert {
    condition = (
      aws_iam_policy.governance_3[0].name == "tabp-admin-ci-apply-identity-governance-3" &&
      aws_iam_policy.governance_read_2[0].name == "tabp-admin-ci-governance-read-2" &&
      [for a in [aws_iam_role_policy_attachment.governance_3[0], aws_iam_role_policy_attachment.plan_governance_read_2[0]] : a.role] == [aws_iam_role.apply_identity.name, aws_iam_role.this["plan"].name]
    )
    error_message = "governance-3 と governance-read-2 の名前か、付ける role が違います。"
  }

  assert {
    condition = (
      aws_iam_role_policy_attachments_exclusive.this["apply_identity"].policy_arns == toset([
        "arn:aws:iam::123456789012:policy/tabp-admin-ci-apply-identity-manage",
        "arn:aws:iam::123456789012:policy/tabp-admin-ci-apply-identity-governance",
        "arn:aws:iam::123456789012:policy/tabp-admin-ci-apply-identity-governance-2",
        "arn:aws:iam::123456789012:policy/tabp-admin-ci-apply-identity-governance-5",
        "arn:aws:iam::123456789012:policy/tabp-admin-ci-apply-identity-governance-6",
        "arn:aws:iam::123456789012:policy/tabp-admin-ci-apply-identity-members",
        "arn:aws:iam::123456789012:policy/tabp-admin-ci-governance-read",
        "arn:aws:iam::123456789012:policy/tabp-admin-ci-governance-read-3",
        "arn:aws:iam::123456789012:policy/tabp-admin-ci-apply-identity-governance-3",
      ]) &&
      aws_iam_role_policy_attachments_exclusive.this["plan"].policy_arns == toset([
        "arn:aws:iam::123456789012:policy/tabp-admin-ci-apply-workload-read", "arn:aws:iam::123456789012:policy/tabp-admin-ci-apply-workload-read-2",
        "arn:aws:iam::123456789012:policy/tabp-admin-ci-governance-read",
        "arn:aws:iam::123456789012:policy/tabp-admin-ci-governance-read-2",
        "arn:aws:iam::123456789012:policy/tabp-admin-ci-governance-read-3",
      ])
    )
    error_message = "governance-3 が apply-identity の、governance-read-2 が plan の role の排他の attachment に載っていないか、governance-read-2 が apply-identity に載っています。"
  }

  # Identity Center の入力によらず、-governance-2 は GuardDuty の SLR の作成の文をちょうど1つ持つ（deployment-identity/ADR-0201 決定7）。
  assert {
    condition = jsonencode([
      for st in jsondecode(aws_iam_policy.governance_2[0].policy).Statement : st
      if anytrue([for x in flatten([try(st.Resource, [])]) : strcontains(x, "AWSServiceRoleForAmazonGuardDuty")])
      ]) == jsonencode([{
        Sid       = "CreateGuardDutyServiceLinkedRole"
        Effect    = "Allow"
        Action    = "iam:CreateServiceLinkedRole"
        Resource  = "arn:aws:iam::123456789012:role/aws-service-role/guardduty.amazonaws.com/AWSServiceRoleForAmazonGuardDuty"
        Condition = { StringEquals = { "iam:AWSServiceName" = "guardduty.amazonaws.com" } }
    }])
    error_message = "Identity Center のインスタンスを受けたとき、-governance-2 の GuardDuty の SLR の文が、作成の文ちょうど1つになっていません。"
  }

  assert {
    condition     = [for st in jsondecode(aws_iam_policy.governance_read_3[0].policy).Statement : st.Sid if endswith(st.Sid, "ByArn")] == ["ReadOrganizationalUnitsByArn", "ReadOrganizationPoliciesByArn", "ReadMemberAccountsByArn"]
    error_message = "Identity Center があるとき、完全な ARN の読み取りの文が欠けています。"
  }
}

# 管理アカウントへの割当の role の path は、identity source が us-east-1 のとき region を持たない（IAM Identity Center User Guide）。
run "identity_center_role_path_in_us_east_1" {
  command = apply

  variables {
    identity_center_instance_arn = "arn:aws:sso:::instance/ssoins-1234567890abcdef"
    state_key_arn                = "arn:aws:kms:us-east-1:123456789012:key/1234abcd-12ab-34cd-56ef-1234567890ab"
    output_key_arn               = "arn:aws:kms:us-east-1:123456789012:key/5678abcd-12ab-34cd-56ef-1234567890ab"
  }

  override_data {
    target = data.aws_region.current
    values = { region = "us-east-1" }
  }

  assert {
    condition = (
      toset([for s in jsondecode(aws_iam_policy.members[0].policy).Statement : s.Resource if contains(["ManageIdentityCenterRoles", "AttachIdentityCenterRolePolicies"], s.Sid)]) ==
      toset(["arn:aws:iam::123456789012:role/aws-reserved/sso.amazonaws.com/AWSReservedSSO_tabp-*"]) &&
      toset([for s in jsondecode(aws_iam_policy.members[0].policy).Statement : s.Condition["ForAnyValue:StringEquals"]["aws:CalledVia"] if contains(["ManageIdentityCenterRoles", "AttachIdentityCenterRolePolicies", "ManageIdentityCenterSamlProvider"], s.Sid)]) == toset([["sso.amazonaws.com"]]) &&
      length([for s in jsondecode(aws_iam_policy.members[0].policy).Statement : s if contains(["ManageIdentityCenterRoles", "AttachIdentityCenterRolePolicies", "ManageIdentityCenterSamlProvider"], s.Sid)]) == 3 &&
      one([for s in jsondecode(aws_iam_policy.governance_read_2[0].policy).Statement : s.Resource if s.Sid == "ReadIdentityCenterAssignments"]) == ["arn:aws:sso:::account/123456789012"]
    )
    error_message = "us-east-1 の Identity Center の role の Resource が region の無い path になっていないか、role と SAML provider の3文が Identity Center を経た要求に限られていないか、メンバーを渡さないときの割当の Resource が管理アカウントだけになっていません。"
  }
}

run "identity_center_read_output_null_without_instance" {
  command = plan

  assert {
    condition     = output.governance_read_2_policy == null
    error_message = "Identity Center のインスタンスを受けないのに、governance_read_2_policy が null ではありません。"
  }
}

run "rejects_identity_center_permission_set_arn" {
  command = plan

  variables {
    identity_center_instance_arn = "arn:aws:sso:::permissionSet/ssoins-1234567890abcdef/ps-1234567890abcdef"
  }

  expect_failures = [aws_iam_role_policy.apply_identity]
}

run "rejects_identity_center_outside_admin" {
  command = plan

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
    identity_center_instance_arn = "arn:aws:sso:::instance/ssoins-1234567890abcdef"
  }

  expect_failures = [aws_iam_role_policy.apply_identity]
}

run "rejects_identity_center_member_accounts_without_instance" {
  command = plan

  variables {
    identity_center_member_account_ids = { security = "222222222222" }
  }

  expect_failures = [aws_iam_role_policy.apply_identity]
}

run "rejects_identity_center_in_other_partition" {
  command = plan

  variables {
    identity_center_instance_arn = "arn:aws-cn:sso:::instance/ssoins-1234567890abcdef"
  }

  expect_failures = [aws_iam_role_policy.apply_identity]
}

# deployment-identity/ADR-0201 決定21。
run "sso_list_instances_in_governance_read" {
  command = apply

  assert {
    condition     = [for s in jsondecode(aws_iam_policy.governance_read[0].policy).Statement : s if contains(flatten([s.Action]), "sso:ListInstances")] == [{ Sid = "SsoListInstances", Effect = "Allow", Action = "sso:ListInstances", Resource = "*" }]
    error_message = "統制の読み取りの policy の sso:ListInstances が、Resource \"*\" の1つの文になっていません。"
  }

  assert {
    condition     = !strcontains(aws_iam_role_policy.this["plan"].policy, "sso:ListInstances") && !strcontains(aws_iam_role_policy.apply_identity.policy, "sso:ListInstances")
    error_message = "sso:ListInstances が、plan か apply-identity の role の inline policy にあります。"
  }
}

# deployment-identity/ADR-0201 決定5・15。
run "identity_center_principals_deny_in_admin" {
  command = apply

  assert {
    condition = [
      for p in [aws_iam_role_policy.this["apply"].policy, aws_iam_policy.boundary["ops-notification"].policy] :
      contains(one([for s in jsondecode(p).Statement : s.Resource if s.Effect == "Deny" && try(s.Action, "") == "*" && !can(s.Condition)]), "arn:aws:ssm:ap-northeast-1:123456789012:parameter/tabp/organization-baseline/identity-center-principals")
    ] == [true, true]
    error_message = "管理アカウントの apply の role と boundary に、IAM Identity Center の割当の主体の parameter のすべての Action を拒む文がありません。"
  }
}

run "identity_center_absent_outside_admin" {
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
  }

  assert {
    condition = alltrue(flatten([
      for p in concat(
        [aws_iam_role_policy.apply_identity.policy, aws_iam_policy.manage.policy, aws_iam_policy.workload.policy, aws_iam_policy.workload_read.policy, aws_iam_policy.workload_2.policy],
        [for r in values(aws_iam_role_policy.this) : r.policy],
        [for b in values(aws_iam_policy.boundary) : b.policy],
        ) : [
        !strcontains(p, "sso:ListInstances"),
        !strcontains(p, "-ci-apply-identity-governance-3"),
        !strcontains(p, "-ci-apply-identity-governance-4"),
        !strcontains(p, "identity-center-principals"),
        !strcontains(p, "-ci-governance-read-2"),
        !strcontains(p, "-ci-governance-read-3"),
        !strcontains(p, "aws-reserved/sso.amazonaws.com"),
      ]
    ]))
    error_message = "管理アカウントの外の CI の policy に、sso:ListInstances か Identity Center の policy の登録か、割当の主体の parameter か Identity Center の role の Deny があります。"
  }

  assert {
    condition     = length(aws_iam_policy.governance) + length(aws_iam_policy.governance_2) + length(aws_iam_policy.governance_read) + length(aws_iam_policy.governance_read_2) + length(aws_iam_policy.governance_read_3) + length(aws_iam_policy.governance_3) + length(aws_iam_policy.governance_4) + length(aws_iam_policy.members) == 0 && length(aws_iam_role_policy.this) > 0 && length(aws_iam_policy.boundary) > 0
    error_message = "管理アカウントの外に統制の policy があるか、上の検査が見る policy が無くなっています。"
  }
}

# account alias は sandbox だけに置く（account-baseline/ADR-0104）。管理の2つは apply の role の workload-2 に、一覧の読み取りは
# plan と apply の読み取りに、Resource "*" の別の文で置く（決定1）。
run "account_alias_permissions_in_sandbox" {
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
    condition = [for st in jsondecode(aws_iam_policy.workload_2.policy).Statement : [st.Action, st.Resource] if contains(["CreateAccountAlias", "DeleteAccountAlias"], st.Sid)] == [
      ["iam:CreateAccountAlias", "*"],
      ["iam:DeleteAccountAlias", "*"],
    ]
    error_message = "sandbox の apply の role に、account alias の作成と削除が Resource \"*\" の別の文で在りません。"
  }

  assert {
    condition = alltrue([
      for d in [aws_iam_policy.workload_read.policy] :
      anytrue([for st in jsondecode(d).Statement : st.Effect == "Allow" && st.Action == "iam:ListAccountAliases" && st.Resource == "*"])
    ])
    error_message = "sandbox の workload の読み取り（plan と apply の role に付く）に、account alias の一覧の読み取りがありません。"
  }

  # sandbox の workload root は Config を構成しないので、常駐の recorder の Allow を置かない（決定13、例外表の C3）。Action の
  # wildcard と大小文字の違いも、IAM と同じく照らす。
  assert {
    condition = length(flatten([
      for d in [aws_iam_policy.workload.policy, aws_iam_policy.workload_2.policy, aws_iam_policy.workload_3.policy, aws_iam_policy.workload_read.policy, aws_iam_policy.workload_read_2.policy, aws_iam_role_policy.this["plan"].policy, aws_iam_role_policy.this["apply"].policy] : [
        for st in jsondecode(d).Statement : st if st.Effect == "Allow" && anytrue([
          for a in flatten([try(st.Action, [])]) : anytrue([
            for t in ["config:putconfigurationrecorder", "config:startconfigurationrecorder", "config:describeconfigurationrecorders", "config:describeconfigurationrecorderstatus"] :
            can(regex("^${replace(replace(replace(lower(a), ".", "\\."), "*", ".*"), "?", ".")}$", t))
          ])
        ])
      ]
    ])) == 0
    error_message = "sandbox の apply と plan の role の workload の頁か inline policy に、Config の recorder の Allow があります。"
  }
}

run "no_account_alias_permissions_in_admin" {
  command = plan

  assert {
    condition = !anytrue([
      for d in concat(values(output.workload_policies), [for p in aws_iam_role_policy.this : p.policy]) :
      anytrue([for st in jsondecode(d).Statement : st.Effect == "Allow" && length(setintersection(toset(flatten([st.Action])), toset(["iam:CreateAccountAlias", "iam:DeleteAccountAlias", "iam:ListAccountAliases"]))) > 0])
    ])
    error_message = "sandbox の外の role（workload の policy と inline policy）に、account alias の権限があります。"
  }
}

run "no_account_alias_permissions_in_dev" {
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

  assert {
    condition = !anytrue([
      for d in concat(values(output.workload_policies), [for p in aws_iam_role_policy.this : p.policy]) :
      anytrue([for st in jsondecode(d).Statement : st.Effect == "Allow" && length(setintersection(toset(flatten([st.Action])), toset(["iam:CreateAccountAlias", "iam:DeleteAccountAlias", "iam:ListAccountAliases"]))) > 0])
    ])
    error_message = "sandbox の外の role（workload の policy と inline policy）に、account alias の権限があります。"
  }
}

# EC2 の account status report の Bucket と role（organization-baseline/ADR-0102。deployment-identity/ADR-0201 決定3-5）。
run "ec2_report_in_admin" {
  command = apply

  variables {
    ec2_report = {
      bucket_arn     = "arn:aws:s3:::tabp-ec2-report-123456789012-ap-northeast-1-an"
      role_arn       = "arn:aws:iam::123456789012:role/ec2-report/tabp-ec2-report"
      key_alias_name = "alias/tabp-ec2-report"
    }
  }

  # mock は policy の ARN を同じ値にするので、付与が governance-4 を指すことを見分けられる値にする。
  override_resource {
    target = aws_iam_policy.governance_4[0]
    values = { arn = "arn:aws:iam::123456789012:policy/tabp-admin-ci-apply-identity-governance-4" }
  }

  assert {
    condition     = aws_iam_role_policy_attachment.governance_4[0].policy_arn == "arn:aws:iam::123456789012:policy/tabp-admin-ci-apply-identity-governance-4"
    error_message = "統制の4つ目の付与が、統制の4つ目の policy を指していません。"
  }

  assert {
    condition = jsondecode(aws_iam_policy.governance_4[0].policy).Statement == [
      { Sid = "CreateEc2ReportBucket", Effect = "Allow", Action = "s3:CreateBucket", Resource = "arn:aws:s3:::tabp-ec2-report-123456789012-ap-northeast-1-an" },
      {
        Sid    = "ManageEc2ReportBucket"
        Effect = "Allow"
        Action = [
          "s3:DeleteBucketPolicy",
          "s3:PutBucketOwnershipControls",
          "s3:PutBucketPolicy",
          "s3:PutBucketPublicAccessBlock",
          "s3:PutBucketVersioning",
          "s3:PutEncryptionConfiguration",
          "s3:PutLifecycleConfiguration",
        ]
        Resource = "arn:aws:s3:::tabp-ec2-report-123456789012-ap-northeast-1-an"
      },
      {
        Sid    = "ManageEc2ReportRole"
        Effect = "Allow"
        Action = [
          "iam:CreateRole",
          "iam:DeleteRolePolicy",
          "iam:DetachRolePolicy",
          "iam:PutRolePolicy",
          "iam:UpdateAssumeRolePolicy",
          "iam:UpdateRole",
          "iam:UpdateRoleDescription",
        ]
        Resource = "arn:aws:iam::123456789012:role/ec2-report/tabp-ec2-report"
      },
      {
        Sid      = "CreateEc2ReportKey"
        Effect   = "Allow"
        Action   = "kms:CreateKey"
        Resource = "*"
        Condition = {
          StringEquals         = { "kms:KeySpec" = "SYMMETRIC_DEFAULT", "kms:KeyUsage" = "ENCRYPT_DECRYPT" }
          StringEqualsIfExists = { "kms:KeyOrigin" = "AWS_KMS" }
          BoolIfExists         = { "kms:MultiRegion" = "false" }
        }
      },
      {
        Sid      = "SetUpEc2ReportKey"
        Effect   = "Allow"
        Action   = ["kms:DescribeKey", "kms:GetKeyPolicy", "kms:GetKeyRotationStatus", "kms:ListResourceTags", "kms:CreateAlias", "kms:EnableKeyRotation", "kms:PutKeyPolicy"]
        Resource = "arn:aws:kms:ap-northeast-1:123456789012:key/*"
        Condition = {
          StringEquals = { "kms:KeySpec" = "SYMMETRIC_DEFAULT", "kms:KeyUsage" = "ENCRYPT_DECRYPT", "kms:KeyOrigin" = "AWS_KMS" }
          Bool         = { "kms:MultiRegion" = "false" }
        }
      },
      { Sid = "CreateEc2ReportKeyAlias", Effect = "Allow", Action = "kms:CreateAlias", Resource = "arn:aws:kms:ap-northeast-1:123456789012:alias/tabp-ec2-report" },
    ]
    error_message = "統制の4つ目の policy が、report の Bucket・鍵・role の作成と設定と alias の作成の文だけになっていません。削除は与えません。"
  }

  assert {
    condition = (
      contains(aws_iam_role_policy_attachments_exclusive.this["apply_identity"].policy_arns, "arn:aws:iam::123456789012:policy/tabp-admin-ci-apply-identity-governance-4")
      && aws_iam_role_policy_attachment.governance_4[0].role == aws_iam_role.apply_identity.name
      && aws_iam_policy.governance_4[0].name == "tabp-admin-ci-apply-identity-governance-4"
    )
    error_message = "統制の4つ目の policy が apply-identity の role に付いていないか、排他の一覧に載っていません。"
  }

  assert {
    condition = [for s in jsondecode(aws_iam_policy.governance_read[0].policy).Statement : s if startswith(s.Sid, "ReadEc2Report")] == [
      {
        Sid      = "ReadEc2ReportBucket"
        Effect   = "Allow"
        Action   = concat(["s3:ListBucket"], local.bucket_read_actions)
        Resource = "arn:aws:s3:::tabp-ec2-report-123456789012-ap-northeast-1-an"
      },
      {
        Sid      = "ReadEc2ReportRole"
        Effect   = "Allow"
        Action   = ["iam:GetRole", "iam:GetRolePolicy", "iam:ListAttachedRolePolicies", "iam:ListRolePolicies", "iam:ListRoleTags"]
        Resource = "arn:aws:iam::123456789012:role/ec2-report/tabp-ec2-report"
      },
    ]
    error_message = "統制の読み取りの policy が、report の Bucket と role の読み取りの文を持っていません。"
  }

  # apply の role と boundary に同じ文で置き、bootstrap の Deny の最後に並べる（deployment-identity/ADR-0201 決定5）。
  assert {
    condition = [
      for p in [aws_iam_role_policy.this["apply"].policy, aws_iam_policy.boundary["ops-notification"].policy] :
      slice(one([for s in jsondecode(p).Statement : s.Resource if s.Effect == "Deny" && try(s.Action, "") == "*" && !can(s.Condition)]), length(one([for s in jsondecode(p).Statement : s.Resource if s.Effect == "Deny" && try(s.Action, "") == "*" && !can(s.Condition)])) - 3, length(one([for s in jsondecode(p).Statement : s.Resource if s.Effect == "Deny" && try(s.Action, "") == "*" && !can(s.Condition)])))
    ] == [for i in range(2) : ["arn:aws:iam::123456789012:role/ec2-report/tabp-ec2-report", "arn:aws:s3:::tabp-ec2-report-123456789012-ap-northeast-1-an", "arn:aws:s3:::tabp-ec2-report-123456789012-ap-northeast-1-an/*"]]
    error_message = "管理アカウントの apply の role と boundary に、report の role・Bucket・object のすべての Action を拒む文がありません。"
  }

  assert {
    condition     = length([for s in jsondecode(aws_iam_policy.boundary["ops-notification"].policy).Statement : s if s.Effect == "Deny"]) == 6
    error_message = "boundary の Deny の文が、report の Resource を足しても6文になっていません。"
  }

  assert {
    condition     = output.ec2_report_manage_role_arn == "arn:aws:iam::123456789012:role/tabp-admin-ci-apply-identity"
    error_message = "ec2_report_manage_role_arn が apply-identity の role の ARN を返していません。"
  }

  assert {
    condition     = alltrue([for b in values(aws_iam_policy.boundary) : contains(one([for s in jsondecode(b.policy).Statement : s.Resource if s.Effect == "Deny" && try(s.Action, "") == "*" && !can(s.Condition)]), "arn:aws:iam::123456789012:role/ec2-report/tabp-ec2-report")])
    error_message = "report の Deny が、boundary のどれかにありません。"
  }

  assert {
    condition     = alltrue([for p in [aws_iam_role_policy.apply_identity.policy, aws_iam_role_policy.this["plan"].policy] : length([for s in jsondecode(p).Statement : s if s.Effect == "Deny" && strcontains(jsonencode(s.Resource), "ec2-report")]) == 0])
    error_message = "report の Deny が、apply-identity か plan の role の inline policy に在ります。"
  }

  # 鍵の削除は IAM では与えない（deployment-identity/ADR-0201 決定3）。wildcard の Action も、kms:ScheduleKeyDeletion に当たれば落とす。
  assert {
    condition = alltrue([
      for p in concat(
        [aws_iam_role_policy.apply_identity.policy, aws_iam_policy.manage.policy],
        [for g in concat(aws_iam_policy.governance, aws_iam_policy.governance_2, aws_iam_policy.governance_5, aws_iam_policy.governance_6, aws_iam_policy.governance_read, aws_iam_policy.governance_3, aws_iam_policy.governance_4, aws_iam_policy.members) : g.policy],
      ) : alltrue([for st in jsondecode(p).Statement : st.Effect != "Allow" || alltrue([for a in flatten([lookup(st, "Action", [])]) : can(regex("^${replace(replace(lower(a), "*", ".*"), "?", ".")}$", "kms:schedulekeydeletion")) == false])])
    ])
    error_message = "apply-identity の role に付く policy のどれかが kms:ScheduleKeyDeletion を許しています。"
  }

  # NotAction の Allow は、Action の検査をすり抜けて kms:ScheduleKeyDeletion を許しうる。
  assert {
    condition = alltrue([
      for p in concat(
        [aws_iam_role_policy.apply_identity.policy, aws_iam_policy.manage.policy],
        [for g in concat(aws_iam_policy.governance, aws_iam_policy.governance_2, aws_iam_policy.governance_5, aws_iam_policy.governance_6, aws_iam_policy.governance_read, aws_iam_policy.governance_3, aws_iam_policy.governance_4, aws_iam_policy.members) : g.policy],
      ) : alltrue([for st in jsondecode(p).Statement : st.Effect != "Allow" || lookup(st, "NotAction", null) == null])
    ])
    error_message = "apply-identity の role に付く policy に、NotAction で書いた Allow の文があります。"
  }
}

run "ec2_report_absent_without_input" {
  command = apply

  assert {
    condition = alltrue([
      for p in concat(
        [aws_iam_role_policy.apply_identity.policy, aws_iam_policy.manage.policy],
        [for r in values(aws_iam_role_policy.this) : r.policy],
        [for b in values(aws_iam_policy.boundary) : b.policy],
        [for g in concat(aws_iam_policy.governance, aws_iam_policy.governance_read) : g.policy],
      ) : !strcontains(p, "Ec2Report") && !strcontains(p, "ec2-report")
    ])
    error_message = "ec2_report を渡さないのに、report の Bucket・role・鍵の権限か Deny があります。"
  }

  assert {
    condition     = output.ec2_report_manage_role_arn == null && length(aws_iam_policy.governance_4) == 0
    error_message = "ec2_report を渡さないのに、ec2_report_manage_role_arn が null ではないか、統制の4つ目の policy があります。"
  }

  assert {
    condition     = !contains(aws_iam_role_policy_attachments_exclusive.this["apply_identity"].policy_arns, "arn:aws:iam::123456789012:policy/tabp-admin-ci-apply-identity-governance-4")
    error_message = "ec2_report を渡さないのに、apply-identity の排他の一覧に統制の4つ目の policy が載っています。"
  }

  # 入力を後から渡す変更が、inline policy を書き換えずに policy を作って付けられる（決定7）。
  assert {
    condition     = strcontains(aws_iam_role_policy.apply_identity.policy, "tabp-admin-ci-apply-identity-governance-4")
    error_message = "管理アカウントの apply-identity の付与の条件に、統制の4つ目の policy が入力によらず載っていません。"
  }
}

run "rejects_ec2_report_outside_admin" {
  command = plan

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
    ec2_report = {
      bucket_arn     = "arn:aws:s3:::tabp-ec2-report-123456789012-ap-northeast-1-an"
      role_arn       = "arn:aws:iam::123456789012:role/ec2-report/tabp-ec2-report"
      key_alias_name = "alias/tabp-ec2-report"
    }
  }

  expect_failures = [aws_iam_role_policy.apply_identity]
}

run "rejects_ec2_report_in_other_account" {
  command = plan

  variables {
    ec2_report = {
      bucket_arn     = "arn:aws:s3:::tabp-ec2-report-123456789012-ap-northeast-1-an"
      role_arn       = "arn:aws:iam::210987654321:role/ec2-report/tabp-ec2-report"
      key_alias_name = "alias/tabp-ec2-report"
    }
  }

  expect_failures = [aws_iam_role_policy.apply_identity]
}

run "rejects_ec2_report_role_in_other_partition" {
  command = plan

  variables {
    ec2_report = {
      bucket_arn     = "arn:aws:s3:::tabp-ec2-report-123456789012-ap-northeast-1-an"
      role_arn       = "arn:aws-us-gov:iam::123456789012:role/ec2-report/tabp-ec2-report"
      key_alias_name = "alias/tabp-ec2-report"
    }
  }

  expect_failures = [aws_iam_role_policy.apply_identity]
}

run "rejects_ec2_report_bucket_in_other_partition" {
  command = plan

  variables {
    ec2_report = {
      bucket_arn     = "arn:aws-us-gov:s3:::tabp-ec2-report-123456789012-ap-northeast-1-an"
      role_arn       = "arn:aws:iam::123456789012:role/ec2-report/tabp-ec2-report"
      key_alias_name = "alias/tabp-ec2-report"
    }
  }

  expect_failures = [aws_iam_role_policy.apply_identity]
}

# IAM Identity Center の policy（governance-3）も付く管理アカウントでも、鍵の削除を許さない。
run "ec2_report_with_identity_center" {
  command = apply

  variables {
    identity_center_instance_arn = "arn:aws:sso:::instance/ssoins-0123456789abcdef"
    ec2_report = {
      bucket_arn     = "arn:aws:s3:::tabp-ec2-report-123456789012-ap-northeast-1-an"
      role_arn       = "arn:aws:iam::123456789012:role/ec2-report/tabp-ec2-report"
      key_alias_name = "alias/tabp-ec2-report"
    }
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
    condition     = length(aws_iam_policy.governance_3) == 1 && length(aws_iam_policy.governance_4) == 1
    error_message = "Identity Center と report の policy の両方がありません。"
  }

  # 鍵の削除は IAM では与えない（deployment-identity/ADR-0201 決定3）。wildcard の Action も、kms:ScheduleKeyDeletion に当たれば落とす。
  assert {
    condition = alltrue([
      for p in concat(
        [aws_iam_role_policy.apply_identity.policy, aws_iam_policy.manage.policy],
        [for g in concat(aws_iam_policy.governance, aws_iam_policy.governance_2, aws_iam_policy.governance_5, aws_iam_policy.governance_6, aws_iam_policy.governance_read, aws_iam_policy.governance_3, aws_iam_policy.governance_4, aws_iam_policy.members) : g.policy],
      ) : alltrue([for st in jsondecode(p).Statement : st.Effect != "Allow" || alltrue([for a in flatten([lookup(st, "Action", [])]) : can(regex("^${replace(replace(lower(a), "*", ".*"), "?", ".")}$", "kms:schedulekeydeletion")) == false])])
    ])
    error_message = "apply-identity の role に付く policy のどれかが kms:ScheduleKeyDeletion を許しています。"
  }

  # NotAction の Allow は、Action の検査をすり抜けて kms:ScheduleKeyDeletion を許しうる。
  assert {
    condition = alltrue([
      for p in concat(
        [aws_iam_role_policy.apply_identity.policy, aws_iam_policy.manage.policy],
        [for g in concat(aws_iam_policy.governance, aws_iam_policy.governance_2, aws_iam_policy.governance_5, aws_iam_policy.governance_6, aws_iam_policy.governance_read, aws_iam_policy.governance_3, aws_iam_policy.governance_4, aws_iam_policy.members) : g.policy],
      ) : alltrue([for st in jsondecode(p).Statement : st.Effect != "Allow" || lookup(st, "NotAction", null) == null])
    ])
    error_message = "apply-identity の role に付く policy に、NotAction で書いた Allow の文があります。"
  }
}

# log-archive の Bucket と folder の名前の region は、provider の region に従う（決定13）。
run "audit_evidence_buckets_follow_region" {
  command   = apply
  state_key = "audit_evidence_buckets_follow_region"

  variables {
    state_key_arn                = "arn:aws:kms:eu-west-1:123456789012:key/1234abcd-12ab-34cd-56ef-1234567890ab"
    output_key_arn               = "arn:aws:kms:eu-west-1:123456789012:key/5678abcd-12ab-34cd-56ef-1234567890ab"
    name_prefix                  = "tabp-log-archive"
    env                          = "log-archive"
    audit_evidence_sources       = { config_account_ids = ["111111111111", "123456789012", "222222222222", "333333333333", "444444444444", "555555555555"], guardduty_finding_account_ids = ["222222222222", "111111111111", "123456789012", "333333333333", "444444444444", "555555555555", "666666666666"] }
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
    break_glass_arns             = ["arn:aws:iam::123456789012:role/break-glass/tabp-break-glass"]
  }

  override_data {
    target = data.aws_region.current
    values = { region = "eu-west-1" }
  }

  assert {
    condition = [
      for st in concat(jsondecode(aws_iam_policy.audit_evidence[0].policy).Statement, jsondecode(aws_iam_policy.audit_evidence_read[0].policy).Statement) : [st.Sid, st.Resource]
      if contains(["CreateWorkloadBuckets", "ConfigureWorkloadBuckets", "PutWorkloadObjectLock", "PutLandingReplication", "WriteGuardDutyFolders", "ReadWorkloadBuckets", "ReadGuardDutyFolders"], st.Sid)
      ] == [
      ["CreateWorkloadBuckets", ["arn:aws:s3:::tabp-log-archive-audit-123456789012-eu-west-1-an", "arn:aws:s3:::tabp-log-archive-audit-cfg-123456789012-eu-west-1-an", "arn:aws:s3:::tabp-log-archive-audit-gd-123456789012-eu-west-1-an"]],
      ["ConfigureWorkloadBuckets", ["arn:aws:s3:::tabp-log-archive-audit-123456789012-eu-west-1-an", "arn:aws:s3:::tabp-log-archive-audit-cfg-123456789012-eu-west-1-an", "arn:aws:s3:::tabp-log-archive-audit-gd-123456789012-eu-west-1-an"]],
      ["PutWorkloadObjectLock", "arn:aws:s3:::tabp-log-archive-audit-123456789012-eu-west-1-an"],
      ["PutLandingReplication", ["arn:aws:s3:::tabp-log-archive-audit-cfg-123456789012-eu-west-1-an", "arn:aws:s3:::tabp-log-archive-audit-gd-123456789012-eu-west-1-an"]],
      ["WriteGuardDutyFolders", "arn:aws:s3:::tabp-log-archive-audit-gd-123456789012-eu-west-1-an/AWSLogs/*/GuardDuty/*/"],
      ["ReadWorkloadBuckets", ["arn:aws:s3:::tabp-log-archive-audit-123456789012-eu-west-1-an", "arn:aws:s3:::tabp-log-archive-audit-cfg-123456789012-eu-west-1-an", "arn:aws:s3:::tabp-log-archive-audit-gd-123456789012-eu-west-1-an"]],
      ["ReadGuardDutyFolders", "arn:aws:s3:::tabp-log-archive-audit-gd-123456789012-eu-west-1-an/AWSLogs/*/GuardDuty/*/"],
    ]
    error_message = "log-archive の Bucket と GuardDuty の folder の名前の region が、provider の region に従っていません。"
  }
}

run "rejects_security_without_management_account_id" {
  command = plan

  variables {
    name_prefix                  = "tabp-security"
    env                          = "security"
    organization_id              = "o-abcdefghij"
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
    break_glass_arns             = ["arn:aws:iam::123456789012:role/break-glass/tabp-break-glass"]
    log_archive_account_id       = "333333333333"
  }

  expect_failures = [var.management_account_id]
}

# 送信元の集合が上限を超える文書を生むと、boundary の作成の前の precondition が止める（deployment-identity/ADR-0201 決定21）。
run "rejects_boundary_over_policy_size" {
  command = plan

  variables {
    name_prefix                  = "tabp-log-archive"
    env                          = "log-archive"
    audit_evidence_sources       = { config_account_ids = [for i in range(60) : format("%012d", 100000000000 + i)], guardduty_finding_account_ids = [] }
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
    break_glass_arns             = ["arn:aws:iam::123456789012:role/break-glass/tabp-break-glass"]
  }

  expect_failures = [aws_iam_policy.boundary["audit-evidence-config"]]
}

# audit-evidence の2つの boundary は共有の Deny を持たないので、その受けの Bucket か保管庫と同じ名前の state・plan の出力・apply の
# 出力の Bucket は、boundary の作成の前の precondition が止める（deployment-identity/ADR-0201 決定15）。
run "rejects_audit_evidence_bucket_as_state_bucket" {
  command = plan

  variables {
    name_prefix                  = "tabp-log-archive"
    env                          = "log-archive"
    audit_evidence_sources       = { config_account_ids = ["111111111111"], guardduty_finding_account_ids = ["222222222222"] }
    state_bucket_arn             = "arn:aws:s3:::tabp-log-archive-audit-123456789012-ap-northeast-1-an"
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
    break_glass_arns             = ["arn:aws:iam::123456789012:role/break-glass/tabp-break-glass"]
  }

  expect_failures = [aws_iam_policy.boundary["audit-evidence-config"], aws_iam_policy.boundary["audit-evidence-guardduty"]]
}

run "rejects_audit_evidence_bucket_as_plan_output_bucket" {
  command = plan

  variables {
    name_prefix                  = "tabp-log-archive"
    env                          = "log-archive"
    audit_evidence_sources       = { config_account_ids = ["111111111111"], guardduty_finding_account_ids = ["222222222222"] }
    plan_output_bucket_arn       = "arn:aws:s3:::tabp-log-archive-audit-cfg-123456789012-ap-northeast-1-an"
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
    break_glass_arns             = ["arn:aws:iam::123456789012:role/break-glass/tabp-break-glass"]
  }

  expect_failures = [aws_iam_policy.boundary["audit-evidence-config"], aws_iam_policy.boundary["audit-evidence-guardduty"]]
}

run "rejects_audit_evidence_bucket_as_apply_output_bucket" {
  command = plan

  variables {
    name_prefix                  = "tabp-log-archive"
    env                          = "log-archive"
    audit_evidence_sources       = { config_account_ids = ["111111111111"], guardduty_finding_account_ids = ["222222222222"] }
    apply_output_bucket_arn      = "arn:aws:s3:::tabp-log-archive-audit-gd-123456789012-ap-northeast-1-an"
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
    break_glass_arns             = ["arn:aws:iam::123456789012:role/break-glass/tabp-break-glass"]
  }

  expect_failures = [aws_iam_policy.boundary["audit-evidence-config"], aws_iam_policy.boundary["audit-evidence-guardduty"]]
}

# 決定4。OU・policy の ARN が無ければ、その読み取りの文を置かない。アカウントの文は管理アカウントだけを置く。
run "organization_read_without_ous_and_policies" {
  command = plan

  variables {
    organization = {
      id                       = "o-exampleorg"
      root_arn                 = "arn:aws:organizations::123456789012:root/o-exampleorg/r-ab12"
      management_account_arn   = "arn:aws:organizations::123456789012:account/o-exampleorg/123456789012"
      member_account_arns      = {}
      organizational_unit_arns = {}
      policy_arns              = {}
      policy_types             = []
    }
  }

  assert {
    condition = [for st in jsondecode(aws_iam_policy.governance_read_3[0].policy).Statement : st if endswith(st.Sid, "ByArn")] == [
      {
        Sid      = "ReadMemberAccountsByArn"
        Effect   = "Allow"
        Action   = ["organizations:DescribeAccount", "organizations:ListParents", "organizations:ListTagsForResource"]
        Resource = ["arn:aws:organizations::123456789012:account/o-exampleorg/123456789012"]
      },
    ]
    error_message = "OU・policy の ARN が無いのに、その読み取りの文があるか、アカウントの文が管理アカウントだけではありません。"
  }
}

# 入力の ARN が、この role の partition の管理アカウントのものでなければ、本文を書かない。
run "rejects_organization_of_other_account" {
  command = plan

  variables {
    organization = {
      id                       = "o-exampleorg"
      root_arn                 = "arn:aws:organizations::210987654321:root/o-exampleorg/r-ab12"
      management_account_arn   = "arn:aws:organizations::210987654321:account/o-exampleorg/210987654321"
      member_account_arns      = {}
      organizational_unit_arns = {}
      policy_arns              = {}
      policy_types             = []
    }
  }

  expect_failures = [aws_iam_policy.governance_read_3, aws_iam_policy.governance_5]
}
# 作った直後の pattern は組織 ID から組むので、別の組織の ARN が混ざった入力を拒む。
run "rejects_organization_arn_of_other_organization" {
  command = plan

  variables {
    organization = {
      id                       = "o-exampleorg"
      root_arn                 = "arn:aws:organizations::123456789012:root/o-exampleorg/r-ab12"
      management_account_arn   = "arn:aws:organizations::123456789012:account/o-exampleorg/123456789012"
      member_account_arns      = {}
      organizational_unit_arns = { Security = "arn:aws:organizations::123456789012:ou/o-otherorg2/ou-ab12-sec00001" }
      policy_arns              = {}
      policy_types             = []
    }
  }

  expect_failures = [aws_iam_policy.governance_5]
}


# 本文が customer managed policy の上限を超える入力では、本文を書かない。
run "rejects_organization_over_policy_size" {
  command = plan

  variables {
    organization = {
      id                       = "o-exampleorg"
      root_arn                 = "arn:aws:organizations::123456789012:root/o-exampleorg/r-ab12"
      management_account_arn   = "arn:aws:organizations::123456789012:account/o-exampleorg/123456789012"
      member_account_arns      = {}
      organizational_unit_arns = {}
      policy_arns              = { for i in range(100) : format("p%03d", i) => format("arn:aws:organizations::123456789012:policy/o-exampleorg/service_control_policy/p-%08d", i) }
      policy_types             = ["SERVICE_CONTROL_POLICY"]
    }
  }

  expect_failures = [aws_iam_policy.governance_read_3, aws_iam_policy.governance_6]
}

# 入力の ARN の partition が role と違えば、アカウントが同じでも本文を書かない。
run "rejects_organization_of_other_partition" {
  command = plan

  variables {
    organization = {
      id                       = "o-exampleorg"
      root_arn                 = "arn:aws-us-gov:organizations::123456789012:root/o-exampleorg/r-ab12"
      management_account_arn   = "arn:aws-us-gov:organizations::123456789012:account/o-exampleorg/123456789012"
      member_account_arns      = {}
      organizational_unit_arns = {}
      policy_arns              = {}
      policy_types             = []
    }
  }

  expect_failures = [aws_iam_policy.governance_read_3, aws_iam_policy.governance_5]
}

# 決定4。種類ごとに、空の種類の文だけを省く。
run "organization_read_without_ous" {
  command = plan

  variables {
    organization = {
      id                       = "o-exampleorg"
      root_arn                 = "arn:aws:organizations::123456789012:root/o-exampleorg/r-ab12"
      management_account_arn   = "arn:aws:organizations::123456789012:account/o-exampleorg/123456789012"
      member_account_arns      = { dev = "arn:aws:organizations::123456789012:account/o-exampleorg/111111111111" }
      organizational_unit_arns = {}
      policy_arns              = { p = "arn:aws:organizations::123456789012:policy/o-exampleorg/service_control_policy/p-11111111" }
      policy_types             = ["SERVICE_CONTROL_POLICY"]
    }
  }

  assert {
    condition     = [for st in jsondecode(aws_iam_policy.governance_read_3[0].policy).Statement : st.Sid if endswith(st.Sid, "ByArn")] == ["ReadOrganizationPoliciesByArn", "ReadMemberAccountsByArn"]
    error_message = "OU が空のとき、OU の読み取りの文だけが省かれていません。"
  }

  # 作成の文の型は、入力の型の集合そのもの（全5つの型を出し続けない）。
  assert {
    condition     = [for st in jsondecode(aws_iam_policy.governance_6[0].policy).Statement : st.Condition if st.Sid == "CreateOrganizationPolicies"] == [{ StringEquals = { "organizations:PolicyType" = ["SERVICE_CONTROL_POLICY"] }, Null = { "aws:TagKeys" = "true" } }]
    error_message = "型を1つだけ渡したとき、作成の文の条件が、その型と tag の無さに限るものではありません。"
  }
}

run "organization_read_without_policies" {
  command = plan

  variables {
    organization = {
      id                       = "o-exampleorg"
      root_arn                 = "arn:aws:organizations::123456789012:root/o-exampleorg/r-ab12"
      management_account_arn   = "arn:aws:organizations::123456789012:account/o-exampleorg/123456789012"
      member_account_arns      = { dev = "arn:aws:organizations::123456789012:account/o-exampleorg/111111111111" }
      organizational_unit_arns = { NonProd = "arn:aws:organizations::123456789012:ou/o-exampleorg/ou-ab12-11111111" }
      policy_arns              = {}
      policy_types             = []
    }
  }

  assert {
    condition = {
      for st in jsondecode(aws_iam_policy.governance_read_3[0].policy).Statement : st.Sid => st.Resource if endswith(st.Sid, "ByArn")
      } == {
      ReadOrganizationalUnitsByArn = ["arn:aws:organizations::123456789012:ou/o-exampleorg/ou-ab12-11111111"]
      ReadMemberAccountsByArn      = ["arn:aws:organizations::123456789012:account/o-exampleorg/123456789012", "arn:aws:organizations::123456789012:account/o-exampleorg/111111111111"]
    }
    error_message = "policy が空のとき、policy の読み取りの文だけが省かれていないか、OU とアカウントの Resource が欠けています。"
  }
}

run "organization_read_without_members" {
  command = plan

  variables {
    organization = {
      id                       = "o-exampleorg"
      root_arn                 = "arn:aws:organizations::123456789012:root/o-exampleorg/r-ab12"
      management_account_arn   = "arn:aws:organizations::123456789012:account/o-exampleorg/123456789012"
      member_account_arns      = {}
      organizational_unit_arns = { NonProd = "arn:aws:organizations::123456789012:ou/o-exampleorg/ou-ab12-11111111" }
      policy_arns              = { p = "arn:aws:organizations::123456789012:policy/o-exampleorg/service_control_policy/p-11111111" }
      policy_types             = ["SERVICE_CONTROL_POLICY"]
    }
  }

  assert {
    condition = {
      for st in jsondecode(aws_iam_policy.governance_read_3[0].policy).Statement : st.Sid => st.Resource if endswith(st.Sid, "ByArn")
      } == {
      ReadOrganizationalUnitsByArn  = ["arn:aws:organizations::123456789012:ou/o-exampleorg/ou-ab12-11111111"]
      ReadOrganizationPoliciesByArn = ["arn:aws:organizations::123456789012:policy/o-exampleorg/service_control_policy/p-11111111"]
      ReadMemberAccountsByArn       = ["arn:aws:organizations::123456789012:account/o-exampleorg/123456789012"]
    }
    error_message = "メンバーが空のとき、アカウントの文が管理アカウントだけではないか、ほかの文が欠けています。"
  }
}

# repository の論理名が無いと image-registry の管理と読み取りの policy は作らないが、CI の policy の一覧には env で決まる名前を
# 載せる（決定7）。入力を空にした昇格で、消す policy の読み取りと削除を一覧から先に外さない。
run "ci_policies_keep_image_registry_names_without_repositories" {
  command = apply

  variables {
    name_prefix                  = "tabp-stg"
    env                          = "stg"
    image_registry_repositories  = []
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
    log_archive_account_id       = "222222222222"
  }

  assert {
    condition     = length(aws_iam_policy.image_registry) == 0 && length(aws_iam_policy.image_registry_read) == 0
    error_message = "repository の論理名が無いのに、image-registry の管理か読み取りの policy を作っています。"
  }

  assert {
    condition = jsonencode([
      one([for s in jsondecode(aws_iam_role_policy.this["plan"].policy).Statement : s.Resource if s.Sid == "ReadCiPolicies"]),
      one([for s in jsondecode(aws_iam_role_policy.apply_identity.policy).Statement : s.Resource if s.Sid == "ManageCiPolicies"]),
      ]) == jsonencode([for i in [1, 2] : [for n in [
        "apply-identity-boundary-read",
        "apply-identity-manage",
        "apply-identity-manage-2",
        "apply-image-registry",
        "apply-image-registry-read",
        "apply-image-registry-roles",
        "apply-image-registry-roles-2",
        "apply-image-registry-roles-3",
        "apply-workload",
        "apply-workload-2",
        "apply-workload-3",
        "apply-workload-read",
        "apply-workload-read-2",
        "boundary-ops-notification",
    ] : "arn:${data.aws_partition.current.partition}:iam::${data.aws_caller_identity.current.account_id}:policy/tabp-stg-ci-${n}"]])
    error_message = "repository の論理名が無く払い出しの無い stg の CI の policy の一覧が、image-registry の名前を含む env で決まる一覧になっていないか、払い出し専用の boundary の名前を含みます。"
  }
}
