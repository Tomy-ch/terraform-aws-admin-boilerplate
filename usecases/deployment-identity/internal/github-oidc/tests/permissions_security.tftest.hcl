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
      # sample:replace-begin
      ["CreateOrganizationTrail", "ManageOrganizationTrail", "OrganizationsListAccounts", "OrganizationsListAWSServiceAccessForOrganization", "ReadCloudTrailServiceLinkedRole", "ManageBoundedRoles", "PassWorkloadRoles", "ListSecurityToolingRoleInstanceProfiles", "ManageFindingNotificationRule", "PutFindingNotificationTarget", "ManageFindingNotificationQueue", "GuarddutyCreatePublishingDestination", "ManageFindingPublishingDestinations", "FindingExportDestinationLocation", "FindingExportDestinationWrite", "Macie2UpdateOrganizationConfiguration", "CreateOrganizationAnalyzers", "ManageSecurityHubStandards", "PutConfigAggregator", "ListConfigDelegatedAdministrators", "PassConfigAggregatorRole"],
      # sample:replace-with
      # = ["CreateOrganizationTrail", "ManageOrganizationTrail", "OrganizationsListAccounts", "OrganizationsListAWSServiceAccessForOrganization", "ReadCloudTrailServiceLinkedRole", "ManageBoundedRoles", "PassWorkloadRoles", "ListSecurityToolingRoleInstanceProfiles", "ManageFindingNotificationRule", "PutFindingNotificationTarget", "ManageFindingNotificationQueue", "GuarddutyCreatePublishingDestination", "ManageFindingPublishingDestinations", "FindingExportDestinationLocation", "FindingExportDestinationWrite", "Macie2UpdateOrganizationConfiguration", "CreateOrganizationAnalyzers", "PutConfigAggregator", "ListConfigDelegatedAdministrators", "PassConfigAggregatorRole"],
      # sample:replace-end
      # sample:replace-begin
      ["ReadSecurityToolingRoles", "ReadOrganizationTrail", "CloudtrailDescribeTrails", "ReadFindingNotificationRule", "ReadFindingNotificationQueue", "ReadFindingPublishingDestinations", "GetGuardDutyDetectors", "GuarddutyListDetectors", "Macie2DescribeOrganizationConfiguration", "Macie2GetMacieSession", "ReadOrganizationAnalyzers", "ReadSecurityHubStandards", "ConfigDescribeConfigurationAggregators", "ReadConfigAggregatorTags"],
      # sample:replace-with
      # = ["ReadSecurityToolingRoles", "ReadOrganizationTrail", "CloudtrailDescribeTrails", "ReadFindingNotificationRule", "ReadFindingNotificationQueue", "ReadFindingPublishingDestinations", "GetGuardDutyDetectors", "GuarddutyListDetectors", "Macie2DescribeOrganizationConfiguration", "Macie2GetMacieSession", "ReadOrganizationAnalyzers", "ConfigDescribeConfigurationAggregators", "ReadConfigAggregatorTags"],
      # sample:replace-end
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
  # sample:begin

  # 使うリージョンが us-east-1 だけのとき、Security Hub CSPM の標準の購読の Allow の hub と、plan と apply の Deny のリージョンが us-east-1 だけになる。
  assert {
    condition = [for p in [aws_iam_policy.security_tooling[0], aws_iam_policy.security_tooling_read[0]] : [for st in jsondecode(p.policy).Statement : [st.Sid, st.Resource] if strcontains(jsonencode(st), "securityhub:")]] == [
      [["ManageSecurityHubStandards", ["arn:aws:securityhub:us-east-1:123456789012:hub/default"]]],
      [["ReadSecurityHubStandards", ["arn:aws:securityhub:us-east-1:123456789012:hub/default"]]],
      ] && jsonencode([for r in ["plan", "apply"] : [for st in jsondecode(aws_iam_role_policy.this[r].policy).Statement : st if strcontains(jsonencode(st), "securityhub:")]]) == jsonencode([
        [{ Action = ["securityhub:GetEnabledStandards"], Condition = { StringNotEquals = { "aws:RequestedRegion" = ["us-east-1"] } }, Effect = "Deny", Resource = "*", Sid = "DenySecurityHubOutsideUsedRegions" }],
        [{ Action = ["securityhub:BatchDisableStandards", "securityhub:BatchEnableStandards", "securityhub:GetEnabledStandards"], Condition = { StringNotEquals = { "aws:RequestedRegion" = ["us-east-1"] } }, Effect = "Deny", Resource = "*", Sid = "DenySecurityHubOutsideUsedRegions" }],
    ])
    error_message = "provider の region が us-east-1 のとき、Security Hub CSPM の標準の購読の Allow の hub と、plan と apply の Deny のリージョンが us-east-1 だけになっていません。"
  }
  # sample:end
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
  # sample:begin
  # 使うリージョンを持たない partition では、Security Hub CSPM の標準の購読の文と Deny を置かない。
  assert {
    condition     = alltrue([for d in [aws_iam_policy.security_tooling[0].policy, aws_iam_policy.security_tooling_read[0].policy, aws_iam_role_policy.this["plan"].policy, aws_iam_role_policy.this["apply"].policy] : !strcontains(d, "securityhub:") && !strcontains(d, "DenySecurityHubOutsideUsedRegions")])
    error_message = "aws-cn で、使うリージョンを持たない partition の policy に、Security Hub CSPM の標準の購読の文か Deny があります。"
  }
  # sample:end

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
            # sample:replace-begin
            if st.Effect == "Deny" && !contains(concat(jsondecode(file("../../../../conftest/plan/decl.json")).policy_plan.deployment_identity.workload.apply_only_denies, lookup(jsondecode(file("../../../../conftest/plan/decl.json")).policy_plan.deployment_identity.workload.env_only_apply_denies, var.env, []), var.env == "security" ? ["DenySecurityHubOutsideUsedRegions"] : []), st.Sid)
            # sample:replace-with
            # = if st.Effect == "Deny" && !contains(concat(jsondecode(file("../../../../conftest/plan/decl.json")).policy_plan.deployment_identity.workload.apply_only_denies, lookup(jsondecode(file("../../../../conftest/plan/decl.json")).policy_plan.deployment_identity.workload.env_only_apply_denies, var.env, [])), st.Sid)
            # sample:replace-end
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
    # sample:replace-begin
    condition = [for s in jsondecode(aws_iam_role_policy.this["plan"].policy).Statement : s.Sid] == ["ListBuckets", "ReadBucketConfiguration", "ReadState", "WritePlanOutput", "ReadStateKey", "ReadOutputKey", "SimulatePolicyDocuments", "ReadGitHubProvider", "ReadCiRoles", "ListKeyAliases", "ReadCiPolicies", "DenyBaselineOutsideRegions", "DenyBaselineOutsideUsedRegions", "DenyFindingExportOutsideUsedRegions", "DenyMacieOutsideUsedRegions", "DenySecurityHubOutsideUsedRegions"]
    # sample:replace-with
    # = condition     = [for s in jsondecode(aws_iam_role_policy.this["plan"].policy).Statement : s.Sid] == ["ListBuckets", "ReadBucketConfiguration", "ReadState", "WritePlanOutput", "ReadStateKey", "ReadOutputKey", "SimulatePolicyDocuments", "ReadGitHubProvider", "ReadCiRoles", "ListKeyAliases", "ReadCiPolicies", "DenyBaselineOutsideRegions", "DenyBaselineOutsideUsedRegions", "DenyFindingExportOutsideUsedRegions", "DenyMacieOutsideUsedRegions"]
    # sample:replace-end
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
      # sample:begin
      { Sid = "ManageSecurityHubStandards", Effect = "Allow", Action = ["securityhub:BatchDisableStandards", "securityhub:BatchEnableStandards"], Resource = ["arn:aws:securityhub:ap-northeast-1:123456789012:hub/default", "arn:aws:securityhub:us-east-1:123456789012:hub/default"] },
      # sample:end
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
      # sample:begin
      { Sid = "ReadSecurityHubStandards", Effect = "Allow", Action = "securityhub:GetEnabledStandards", Resource = ["arn:aws:securityhub:ap-northeast-1:123456789012:hub/default", "arn:aws:securityhub:us-east-1:123456789012:hub/default"] },
      # sample:end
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
        # sample:replace-begin
        if st.Effect == "Deny" && !contains(concat(jsondecode(file("../../../../conftest/plan/decl.json")).policy_plan.deployment_identity.workload.apply_only_denies, jsondecode(file("../../../../conftest/plan/decl.json")).policy_plan.deployment_identity.workload.env_only_apply_denies["security"], ["DenySecurityHubOutsideUsedRegions"]), st.Sid)
        # sample:replace-with
        # = if st.Effect == "Deny" && !contains(concat(jsondecode(file("../../../../conftest/plan/decl.json")).policy_plan.deployment_identity.workload.apply_only_denies, jsondecode(file("../../../../conftest/plan/decl.json")).policy_plan.deployment_identity.workload.env_only_apply_denies["security"]), st.Sid)
        # sample:replace-end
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
  # sample:begin

  # Security Hub CSPM の標準の購読の Action は、plan と apply の role の inline policy の Deny で、使うリージョンの外を拒む（repository-wide/ADR-0209 決定4）。
  assert {
    condition = [for r in ["plan", "apply"] : [for st in jsondecode(aws_iam_role_policy.this[r].policy).Statement : [st.Sid, st.Effect, st.Action, st.Resource, st.Condition] if strcontains(jsonencode(st), "securityhub:")]] == [
      [["DenySecurityHubOutsideUsedRegions", "Deny", ["securityhub:GetEnabledStandards"], "*", { StringNotEquals = { "aws:RequestedRegion" = ["ap-northeast-1", "us-east-1"] } }]],
      [["DenySecurityHubOutsideUsedRegions", "Deny", ["securityhub:BatchDisableStandards", "securityhub:BatchEnableStandards", "securityhub:GetEnabledStandards"], "*", { StringNotEquals = { "aws:RequestedRegion" = ["ap-northeast-1", "us-east-1"] } }]],
    ]
    error_message = "security の plan と apply の role の inline policy の Security Hub CSPM の文が、使うリージョンの外を拒む Deny の1つずつになっていません。"
  }
  # sample:end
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
  # sample:begin

  # 別の caller のアカウントでも、Security Hub CSPM の標準の購読の Allow の hub の ARN がそのアカウントのものになる。
  assert {
    condition = [for p in [aws_iam_policy.security_tooling[0], aws_iam_policy.security_tooling_read[0]] : [for st in jsondecode(p.policy).Statement : [st.Sid, st.Resource] if strcontains(jsonencode(st), "securityhub:")]] == [
      [["ManageSecurityHubStandards", ["arn:aws:securityhub:ap-northeast-1:210987654321:hub/default", "arn:aws:securityhub:us-east-1:210987654321:hub/default"]]],
      [["ReadSecurityHubStandards", ["arn:aws:securityhub:ap-northeast-1:210987654321:hub/default", "arn:aws:securityhub:us-east-1:210987654321:hub/default"]]],
    ]
    error_message = "caller のアカウントが 210987654321 のとき、Security Hub CSPM の標準の購読の Allow の hub の ARN が、そのアカウントの使うリージョンの hub になっていません。"
  }
  # sample:end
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
