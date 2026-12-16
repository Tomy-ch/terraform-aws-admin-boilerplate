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
