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
