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
