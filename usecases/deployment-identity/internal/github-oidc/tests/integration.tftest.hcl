# 検証の role と、それが作る複製の role の全拒否の boundary（deployment-identity/ADR-0201 決定23、ADR-0001 決定1）。
mock_provider "aws" {
  # attachment の policy_arn は ARN の形を検証するので、mock の policy の ARN を ARN の形にする。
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
  replica_prefixes             = { state-backend = "itsb", audit-evidence = "itae", account-baseline = "itab", private-aws-access = "itpa", image-registry = "itir", ops-notification = "iton", ops-ledger = "itol", security-tooling = "itst" }
  name_prefix                  = "tabp-sandbox"
  env                          = "sandbox"
  image_registry_repositories  = ["app"]
  github                       = { owner = "octo-org", owner_id = "123456", repository = "octo-repo", repository_id = "456789" }
  state_bucket_arn             = "arn:aws:s3:::tabp-sandbox-tfstate-111111111111-ap-northeast-1-an"
  state_key_arn                = "arn:aws:kms:ap-northeast-1:111111111111:key/1234abcd-12ab-34cd-56ef-1234567890ab"
  output_key_arn               = "arn:aws:kms:ap-northeast-1:111111111111:key/5678abcd-12ab-34cd-56ef-1234567890ab"
  plan_output_bucket_arn       = "arn:aws:s3:::tabp-sandbox-tfplan-111111111111-ap-northeast-1-an"
  apply_output_bucket_arn      = "arn:aws:s3:::tabp-sandbox-tfapply-111111111111-ap-northeast-1-an"
  bootstrap_read_role          = null
  bootstrap_member_account_ids = {}
  break_glass_arns             = ["arn:aws:iam::111111111111:role/break-glass/tabp-break-glass"]
  provision_service            = true
  service                      = { github = { owner = "acme", owner_id = "182787471", repository = "service", repository_id = "1494671082" }, bucket_names = { state = "tabp-svc-sandbox-tfstate-111111111111-ap-northeast-1-an", plan = "tabp-svc-sandbox-tfplan-111111111111-ap-northeast-1-an", apply = "tabp-svc-sandbox-tfapply-111111111111-ap-northeast-1-an" }, key_alias_names = { state = "alias/tabp-svc-sandbox-tfstate", output = "alias/tabp-svc-sandbox-tfoutput" }, contract_version = "1", state_keys = ["service/terraform.tfstate"], registry_project = "acmesvc" }
  service_state_key_arn        = "arn:aws:kms:ap-northeast-1:111111111111:key/1234abcd-12ab-34cd-56ef-1234567890ab"
}

# provider の ARN は plan では決まらないので、mock の apply で確かめる。
run "integration_role_in_sandbox" {
  command = apply

  assert {
    condition     = aws_iam_role.this["integration"].name == "tabp-sandbox-ci-integration" && aws_iam_role.this["integration"].max_session_duration == 3600 && aws_iam_role.this["integration"].permissions_boundary == null
    error_message = "sandbox の検証の role が、名前 tabp-sandbox-ci-integration・セッションの上限1時間・boundary なしで作られていません。"
  }

  assert {
    condition = jsondecode(aws_iam_role.this["integration"].assume_role_policy) == {
      Version = "2012-10-17"
      Statement = [
        {
          Effect    = "Allow"
          Principal = { Federated = aws_iam_openid_connect_provider.github.arn }
          Action    = "sts:AssumeRoleWithWebIdentity"
          Condition = {
            StringEquals = {
              "token.actions.githubusercontent.com:aud"                 = "sts.amazonaws.com"
              "token.actions.githubusercontent.com:sub"                 = "repo:octo-org@123456/octo-repo@456789:environment:sandbox-integration"
              "token.actions.githubusercontent.com:repository_id"       = "456789"
              "token.actions.githubusercontent.com:repository_owner_id" = "123456"
            }
          }
        },
      ]
    }
    error_message = "検証の role の信頼条件が、environment sandbox-integration と、リポジトリと所有者の ID に完全一致で限られた1文になっていません。"
  }

  assert {
    condition     = output.roles.integration == { name = "tabp-sandbox-ci-integration", environment = "sandbox-integration" } && output.role_arns.integration == "arn:aws:iam::111111111111:role/tabp-sandbox-ci-integration"
    error_message = "検証の role の名前・environment・ARN が output に出ていません。"
  }

  assert {
    condition = jsonencode([
      aws_iam_role_policy.this["integration"].name,
      aws_iam_role_policies_exclusive.this["integration"].role_name,
      sort(tolist(aws_iam_role_policies_exclusive.this["integration"].policy_names)),
      aws_iam_role_policy_attachments_exclusive.this["integration"].role_name,
      sort(tolist(aws_iam_role_policy_attachments_exclusive.this["integration"].policy_arns)),
    ]) == jsonencode(["integration", "tabp-sandbox-ci-integration", ["integration"], "tabp-sandbox-ci-integration", [for n in ["audit-evidence", "audit-evidence-2", "audit-evidence-3", "audit-evidence-4", "image-registry", "ops-ledger", "ops-ledger-2", "ops-notification", "ops-notification-2", "ops-notification-3", "private-aws-access", "private-aws-access-2", "security-tooling", "security-tooling-2", "state-backend"] : "arn:aws:iam::111111111111:policy/tabp-sandbox-ci-integration-${n}"]])
    error_message = "検証の role が、inline policy の integration と、usecase ごとの customer managed policy だけを持つ排他になっていません。"
  }

  assert {
    condition = jsondecode(aws_iam_role_policy.this["integration"].policy) == {
      Version = "2012-10-17"
      Statement = [
        { Sid = "ListAllMyBuckets", Effect = "Allow", Action = "s3:ListAllMyBuckets", Resource = "*" },
        { Sid = "DenyResidentBuckets", Effect = "Deny", Action = "*", Resource = ["arn:aws:s3:::tabp-*", "arn:aws:s3:::tabp-*/*"] },
        {
          Sid      = "CreateReplicaKeys"
          Effect   = "Allow"
          Action   = "kms:CreateKey"
          Resource = "*"
          Condition = {
            StringEquals         = { "kms:KeySpec" = "SYMMETRIC_DEFAULT", "kms:KeyUsage" = "ENCRYPT_DECRYPT" }
            StringEqualsIfExists = { "kms:KeyOrigin" = "AWS_KMS" }
            BoolIfExists         = { "kms:MultiRegion" = "false" }
          }
        },
        { Sid = "ReadKeys", Effect = "Allow", Action = ["kms:DescribeKey", "kms:ListResourceTags"], Resource = "arn:aws:kms:ap-northeast-1:111111111111:key/*" },
        { Sid = "ReadEastKeys", Effect = "Allow", Action = ["kms:DescribeKey", "kms:ListResourceTags"], Resource = "arn:aws:kms:us-east-1:111111111111:key/*" },
        { Sid = "ListKeys", Effect = "Allow", Action = "kms:ListKeys", Resource = "*" },
        { Sid = "ListKeyAliases", Effect = "Allow", Action = "kms:ListAliases", Resource = "*" },
        {
          Sid       = "DenyResidentKeyChange"
          Effect    = "Deny"
          Action    = ["kms:CreateAlias", "kms:DeleteAlias", "kms:EnableKeyRotation", "kms:PutKeyPolicy", "kms:ScheduleKeyDeletion", "kms:TagResource", "kms:UntagResource"]
          Resource  = "arn:aws:kms:*:111111111111:key/*"
          Condition = { "ForAnyValue:StringLike" = { "kms:ResourceAliases" = "alias/tabp-*" } }
        },
        { Sid = "DenyResidentAliasChange", Effect = "Deny", Action = ["kms:CreateAlias", "kms:DeleteAlias", "kms:UpdateAlias"], Resource = "arn:aws:kms:*:111111111111:alias/tabp-*" },
        { Sid = "DenyLockoutSafetyBypass", Effect = "Deny", Action = ["kms:CreateKey", "kms:PutKeyPolicy"], Resource = "*", Condition = { Bool = { "kms:BypassPolicyLockoutSafetyCheck" = "true" } } },
        { Sid = "DenyKeyCreateOutsideRegion", Effect = "Deny", Action = "kms:CreateKey", Resource = "*", Condition = { StringNotEquals = { "aws:RequestedRegion" = ["ap-northeast-1", "us-east-1"] } } },
        { Sid = "IamListRoles", Effect = "Allow", Action = "iam:ListRoles", Resource = "*" },
        { Sid = "DenyResidentIam", Effect = "Deny", Action = "*", Resource = ["arn:aws:iam::111111111111:role/tabp-*", "arn:aws:iam::111111111111:policy/tabp-*"] },
        { Sid = "DenyPathIam", Effect = "Deny", NotAction = "iam:GetRole", Resource = ["arn:aws:iam::111111111111:role/*/*", "arn:aws:iam::111111111111:policy/*/*"] },
        {
          Sid      = "DenyResidentLogs"
          Effect   = "Deny"
          Action   = "*"
          Resource = ["arn:aws:logs:*:111111111111:log-group:tabp-*", "arn:aws:logs:*:111111111111:delivery-source:tabp-*", "arn:aws:logs:*:111111111111:delivery-destination:tabp-*"]
        },
        { Sid = "DenyResidentAlarms", Effect = "Deny", Action = "*", Resource = "arn:aws:cloudwatch:*:111111111111:alarm:tabp-*" },
        { Sid = "DenyResidentTrails", Effect = "Deny", Action = "*", Resource = "arn:aws:cloudtrail:*:111111111111:trail/tabp-*" },
        { Sid = "DenyResidentTopics", Effect = "Deny", Action = "*", Resource = "arn:aws:sns:*:111111111111:tabp-*" },
        {
          Sid    = "DenyForeignEc2Change"
          Effect = "Deny"
          Action = [
            "ec2:AssociateRouteTable", "ec2:AuthorizeSecurityGroupIngress", "ec2:DeleteRouteTable", "ec2:DeleteSecurityGroup", "ec2:DeleteSubnet", "ec2:DeleteVpc",
            "ec2:DeleteVpcEndpoints", "ec2:DisassociateRouteTable", "ec2:ModifyVpcAttribute", "ec2:ModifyVpcEndpoint", "ec2:RevokeSecurityGroupEgress", "ec2:RevokeSecurityGroupIngress",
          ]
          Resource  = [for t in ["vpc", "subnet", "route-table", "security-group", "vpc-endpoint"] : "arn:aws:ec2:*:111111111111:${t}/*"]
          Condition = { StringNotEquals = { "aws:ResourceTag/tabp:usecase" = "private-aws-access" } }
        },
        { Sid = "DenyResidentRepositories", Effect = "Deny", NotAction = "ecr:DescribeRepositories", Resource = "arn:aws:ecr:*:111111111111:repository/tabp-*" },
        { Sid = "DenyResidentSchedules", Effect = "Deny", Action = "*", Resource = ["arn:aws:scheduler:*:111111111111:schedule-group/tabp-*", "arn:aws:scheduler:*:111111111111:schedule/tabp-*", "arn:aws:scheduler:*:111111111111:schedule/*/tabp-*"] },
        { Sid = "DenyResidentChatConfigurations", Effect = "Deny", Action = "*", Resource = "arn:aws:chatbot:*:111111111111:chat-configuration/slack-channel/tabp-*" },
        { Sid = "DenyResidentEventRules", Effect = "Deny", Action = "*", Resource = "arn:aws:events:*:111111111111:rule/tabp-*" },
        { Sid = "DenyResidentQueues", Effect = "Deny", Action = "*", Resource = "arn:aws:sqs:*:111111111111:tabp-*" },
        { Sid = "DenyCustomBusRules", Effect = "Deny", Action = "*", Resource = "arn:aws:events:*:111111111111:rule/*/*" },
      ]
    }
    error_message = "検証の role の inline policy が、決定23 の文の並びになっていません。"
  }

  # state-backend の複製の Allow は、検証の role の usecase ごとの customer managed policy に置く（決定21）。
  assert {
    condition = jsondecode(aws_iam_policy.replica["integration-state-backend"].policy) == {
      Version = "2012-10-17"
      Statement = [
        {
          Sid       = "CreateReplicaBuckets"
          Effect    = "Allow"
          Action    = "s3:CreateBucket"
          Resource  = ["arn:aws:s3:::itsb*-sandbox-tfstate-111111111111-ap-northeast-1-an", "arn:aws:s3:::itsb*-sandbox-tfplan-111111111111-ap-northeast-1-an", "arn:aws:s3:::itsb*-sandbox-tfapply-111111111111-ap-northeast-1-an"]
          Condition = { StringEquals = { "s3:x-amz-bucket-namespace" = "account-regional" } }
        },
        {
          Sid      = "ManageReplicaBuckets"
          Effect   = "Allow"
          Action   = ["s3:DeleteBucket", "s3:DeleteBucketPolicy", "s3:GetAccelerateConfiguration", "s3:GetBucketAcl", "s3:GetBucketCORS", "s3:GetBucketLogging", "s3:GetBucketObjectLockConfiguration", "s3:GetBucketOwnershipControls", "s3:GetBucketPolicy", "s3:GetBucketPublicAccessBlock", "s3:GetBucketRequestPayment", "s3:GetBucketTagging", "s3:GetBucketVersioning", "s3:GetBucketWebsite", "s3:GetEncryptionConfiguration", "s3:GetLifecycleConfiguration", "s3:GetReplicationConfiguration", "s3:ListBucket", "s3:ListBucketMultipartUploads", "s3:ListBucketVersions", "s3:ListTagsForResource", "s3:PutBucketOwnershipControls", "s3:PutBucketPolicy", "s3:PutBucketPublicAccessBlock", "s3:PutBucketTagging", "s3:PutBucketVersioning", "s3:PutEncryptionConfiguration", "s3:PutLifecycleConfiguration"]
          Resource = ["arn:aws:s3:::itsb*-sandbox-tfstate-111111111111-ap-northeast-1-an", "arn:aws:s3:::itsb*-sandbox-tfplan-111111111111-ap-northeast-1-an", "arn:aws:s3:::itsb*-sandbox-tfapply-111111111111-ap-northeast-1-an"]
        },
        {
          Sid       = "ManageReplicaObjects"
          Effect    = "Allow"
          Action    = ["s3:AbortMultipartUpload", "s3:DeleteObject", "s3:DeleteObjectVersion", "s3:GetObject", "s3:GetObjectVersion", "s3:ListMultipartUploadParts", "s3:PutObject"]
          Resource  = ["arn:aws:s3:::itsb*-sandbox-tfstate-111111111111-ap-northeast-1-an/*", "arn:aws:s3:::itsb*-sandbox-tfplan-111111111111-ap-northeast-1-an/*", "arn:aws:s3:::itsb*-sandbox-tfapply-111111111111-ap-northeast-1-an/*"]
          Condition = { StringEquals = { "s3:ResourceAccount" = "111111111111" } }
        },
        {
          Sid      = "ManageReplicaKeyAliases"
          Effect   = "Allow"
          Action   = ["kms:CreateAlias", "kms:DeleteAlias"]
          Resource = ["arn:aws:kms:ap-northeast-1:111111111111:alias/itsb*-sandbox-tfstate", "arn:aws:kms:ap-northeast-1:111111111111:alias/itsb*-sandbox-tfoutput"]
        },
        {
          Sid      = "ManageReplicaKeys"
          Effect   = "Allow"
          Action   = ["kms:CreateAlias", "kms:DeleteAlias", "kms:EnableKeyRotation", "kms:GetKeyPolicy", "kms:GetKeyRotationStatus", "kms:PutKeyPolicy", "kms:ScheduleKeyDeletion"]
          Resource = "arn:aws:kms:ap-northeast-1:111111111111:key/*"
          Condition = {
            StringEquals = { "kms:KeySpec" = "SYMMETRIC_DEFAULT", "kms:KeyUsage" = "ENCRYPT_DECRYPT", "kms:KeyOrigin" = "AWS_KMS", "aws:ResourceTag/tabp:usecase" = "state-backend" }
            Bool         = { "kms:MultiRegion" = "false" }
            StringLike   = { "aws:ResourceTag/tabp:run" = "itsb*" }
          }
        },
        {
          Sid      = "TagReplicaKeys"
          Effect   = "Allow"
          Action   = "kms:TagResource"
          Resource = "arn:aws:kms:ap-northeast-1:111111111111:key/*"
          Condition = {
            StringEquals                = { "kms:KeySpec" = "SYMMETRIC_DEFAULT", "kms:KeyUsage" = "ENCRYPT_DECRYPT", "kms:KeyOrigin" = "AWS_KMS", "aws:RequestTag/tabp:usecase" = "state-backend", "aws:ResourceTag/tabp:usecase" = "state-backend" }
            Bool                        = { "kms:MultiRegion" = "false" }
            StringLike                  = { "aws:RequestTag/tabp:run" = "itsb*", "aws:ResourceTag/tabp:run" = "itsb*" }
            "ForAllValues:StringEquals" = { "aws:TagKeys" = ["tabp:run", "tabp:usecase"] }
          }
        },
        {
          Sid      = "UntagReplicaKeys"
          Effect   = "Allow"
          Action   = "kms:UntagResource"
          Resource = "arn:aws:kms:ap-northeast-1:111111111111:key/*"
          Condition = {
            StringEquals                = { "kms:KeySpec" = "SYMMETRIC_DEFAULT", "kms:KeyUsage" = "ENCRYPT_DECRYPT", "kms:KeyOrigin" = "AWS_KMS", "aws:ResourceTag/tabp:usecase" = "state-backend" }
            Bool                        = { "kms:MultiRegion" = "false" }
            StringLike                  = { "aws:ResourceTag/tabp:run" = "itsb*" }
            "ForAllValues:StringEquals" = { "aws:TagKeys" = ["tabp:replica-test-probe"] }
            Null                        = { "aws:TagKeys" = "false" }
          }
        },
        {
          Sid       = "CreateReplicaRoles"
          Effect    = "Allow"
          Action    = "iam:CreateRole"
          Resource  = "arn:aws:iam::111111111111:role/itsb*-sandbox-ci-*"
          Condition = { StringEquals = { "iam:PermissionsBoundary" = "arn:aws:iam::111111111111:policy/tabp-sandbox-ci-integration-boundary" } }
        },
        {
          Sid       = "ManageReplicaRoles"
          Effect    = "Allow"
          Action    = "iam:DeleteRole"
          Resource  = "arn:aws:iam::111111111111:role/itsb*-sandbox-ci-*"
          Condition = { StringLike = { "aws:ResourceTag/tabp:run" = "itsb*" }, StringEquals = { "aws:ResourceTag/tabp:usecase" = "state-backend" } }
        },
        {
          Sid       = "ReadReplicaRoles"
          Effect    = "Allow"
          Action    = ["iam:GetRole", "iam:GetRolePolicy", "iam:ListAttachedRolePolicies", "iam:ListInstanceProfilesForRole", "iam:ListRolePolicies", "iam:ListRoleTags"]
          Resource  = "arn:aws:iam::111111111111:role/itsb*-sandbox-ci-*"
          Condition = { StringLikeIfExists = { "aws:ResourceTag/tabp:run" = "itsb*" }, StringEqualsIfExists = { "aws:ResourceTag/tabp:usecase" = "state-backend" } }
        },
        {
          Sid      = "TagReplicaRoles"
          Effect   = "Allow"
          Action   = "iam:TagRole"
          Resource = "arn:aws:iam::111111111111:role/itsb*-sandbox-ci-*"
          Condition = {
            StringLike                  = { "aws:RequestTag/tabp:run" = "itsb*", "aws:ResourceTag/tabp:run" = "itsb*" }
            StringEquals                = { "aws:RequestTag/tabp:usecase" = "state-backend", "aws:ResourceTag/tabp:usecase" = "state-backend" }
            "ForAllValues:StringEquals" = { "aws:TagKeys" = ["tabp:run", "tabp:usecase"] }
          }
        },
      ]
    }
    error_message = "検証の role の state-backend の customer managed policy が、決定23 の state-backend の文の並びになっていません。"
  }

  # 常駐の名前（tabp-）は Deny で守り、Allow は複製の名前（itsb）か、resource 型を持たない Action の "*" か、provider の
  # region の鍵の pattern にだけ届く。us-east-1 の鍵の pattern に届くのは、us-east-1 の鍵の読み取り（ReadEastKeys）だけ。
  assert {
    condition = alltrue(flatten([
      for st in concat(jsondecode(aws_iam_role_policy.this["integration"].policy).Statement, jsondecode(aws_iam_policy.replica["integration-state-backend"].policy).Statement) : [
        for r in flatten([st.Resource]) : (
          !strcontains(r, ":::tabp-") && !strcontains(r, ":role/tabp-") && !strcontains(r, ":policy/tabp-") && !strcontains(r, ":alias/tabp-") &&
          (r == "*" || r == "arn:aws:kms:ap-northeast-1:111111111111:key/*" || can(regex("^arn:aws:(s3:::|iam::111111111111:role/|kms:ap-northeast-1:111111111111:alias/)itsb\\*-sandbox-", r)))
        )
      ] if st.Effect == "Allow" && st.Sid != "ReadEastKeys"
    ]))
    error_message = "検証の role の Allow の Resource（ReadEastKeys を除く）が、複製の名前と provider の region の鍵の pattern と \"*\" の外に届いています。"
  }

  assert {
    condition = alltrue(flatten([
      for st in concat(jsondecode(aws_iam_role_policy.this["integration"].policy).Statement, jsondecode(aws_iam_policy.replica["integration-state-backend"].policy).Statement) : [
        for a in flatten([st.Action]) : !contains(["iam:passrole", "iam:putrolepolicy", "iam:attachrolepolicy", "iam:putrolepermissionsboundary", "iam:deleterolepermissionsboundary", "kms:updatealias", "kms:decrypt", "kms:generatedatakey"], lower(a))
      ] if st.Effect == "Allow"
    ]))
    error_message = "検証の role が、role への権限の付与・boundary の付け外し・PassRole・alias の付け替え・暗号操作のどれかを許しています。"
  }

  # 検証の driver が複製へ送る aws の要求（scripts/replica-test と scripts/replica-probe-state-backend の argv）の Action。常駐への否定の
  # 確かめの要求（get-bucket-tagging・get-role・常駐の鍵への untag-resource）は Deny が拒むので、ここに入れない。
  assert {
    condition = alltrue([
      for a in [
        "s3:PutObject", "s3:GetObject", "s3:GetObjectVersion", "s3:ListBucket", "s3:ListBucketVersions", "s3:ListBucketMultipartUploads",
        "s3:AbortMultipartUpload", "s3:DeleteObject", "s3:DeleteObjectVersion", "s3:ListAllMyBuckets",
        "kms:DescribeKey", "kms:ListResourceTags", "kms:ListKeys", "kms:ListAliases", "kms:UntagResource",
        "iam:ListRoles",
      ] : anytrue([for st in concat(jsondecode(aws_iam_role_policy.this["integration"].policy).Statement, jsondecode(aws_iam_policy.replica["integration-state-backend"].policy).Statement) : contains([for x in flatten([st.Action]) : lower(x)], lower(a)) if st.Effect == "Allow"])
    ])
    error_message = "検証の role の Allow が、検証の driver が複製へ送る要求の Action のどれかを持っていません。"
  }

  # S3・IAM と D2 の Deny は条件なし、D1 は kms:ResourceAliases の条件だけ。
  assert {
    condition = {
      for st in concat(jsondecode(aws_iam_role_policy.this["integration"].policy).Statement, jsondecode(aws_iam_policy.replica["integration-state-backend"].policy).Statement) : st.Sid => try(st.Condition, null) if st.Effect == "Deny"
      } == {
      DenyResidentBuckets            = null
      DenyResidentKeyChange          = { "ForAnyValue:StringLike" = { "kms:ResourceAliases" = "alias/tabp-*" } }
      DenyResidentAliasChange        = null
      DenyLockoutSafetyBypass        = { Bool = { "kms:BypassPolicyLockoutSafetyCheck" = "true" } }
      DenyKeyCreateOutsideRegion     = { StringNotEquals = { "aws:RequestedRegion" = ["ap-northeast-1", "us-east-1"] } }
      DenyResidentIam                = null
      DenyPathIam                    = null
      DenyResidentLogs               = null
      DenyResidentAlarms             = null
      DenyResidentTrails             = null
      DenyResidentTopics             = null
      DenyForeignEc2Change           = { StringNotEquals = { "aws:ResourceTag/tabp:usecase" = "private-aws-access" } }
      DenyResidentRepositories       = null
      DenyResidentSchedules          = null
      DenyResidentChatConfigurations = null
      DenyResidentEventRules         = null
      DenyResidentQueues             = null
      DenyCustomBusRules             = null
    }
    error_message = "検証の role の Deny の条件が、鍵の作成は region の StringNotEquals、S3・IAM・Logs・alarm・trail・Topic・repository・schedule・Slack の channel の構成・EventBridge の rule・SQS の queue・常駐の alias は条件なし、常駐の鍵は kms:ResourceAliases の ForAnyValue:StringLike、EC2 の変更は usecase の tag の値の StringNotEquals になっていません。"
  }

  assert {
    condition = (
      aws_iam_policy.integration_boundary[0].name == "tabp-sandbox-ci-integration-boundary" &&
      jsondecode(aws_iam_policy.integration_boundary[0].policy) == {
        Version   = "2012-10-17"
        Statement = [{ Sid = "DenyAll", Effect = "Deny", Action = "*", Resource = "*" }]
      }
    )
    error_message = "複製の role の boundary が、tabp-sandbox-ci-integration-boundary の全拒否の1文になっていません。"
  }

  # apply-identity は CI の role と CI の policy の名前の pattern で、検証の role と boundary を作り管理する（決定4・7・23）。
  assert {
    condition = one([
      for st in jsondecode(aws_iam_role_policy.apply_identity.policy).Statement : contains(st.Resource, "arn:aws:iam::111111111111:role/tabp-sandbox-ci-integration") && length(setsubtract(["iam:CreateRole", "iam:GetRole", "iam:GetRolePolicy", "iam:PutRolePolicy"], st.Action)) == 0 if st.Sid == "ManageCiRoles"
    ])
    error_message = "apply-identity の role が、検証の role を作り読む権限を持っていません。"
  }

  # 検証の role と掃除の role の頁の管理は manage-3 にだけ在り、核の CI の policy の管理と合わせると plan の role の読み取りと同じ集合に
  # なる（決定21。移す前の核の Resource と同じ集合）。
  assert {
    condition = jsonencode([
      sort(one([for st in jsondecode(aws_iam_role_policy.this["plan"].policy).Statement : st.Resource if try(st.Sid, "") == "ReadCiPolicies"])),
      sort(one([for st in jsondecode(aws_iam_role_policy.apply_identity.policy).Statement : st.Resource if try(st.Sid, "") == "ManageCiPolicies"])),
      sort(one([for st in jsondecode(aws_iam_policy.manage_3[0].policy).Statement : st.Resource if try(st.Sid, "") == "ManageReplicaPolicies"])),
      ]) == jsonencode([
      [for n in [
        "apply-identity-boundary-read",
        "apply-identity-manage",
        "apply-identity-manage-2",
        "apply-identity-manage-3",
        "apply-identity-service",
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
        "boundary-image-registry",
        "boundary-ops-notification",
        "integration-audit-evidence",
        "integration-audit-evidence-2",
        "integration-audit-evidence-3",
        "integration-audit-evidence-4",
        "integration-boundary",
        "integration-image-registry",
        "integration-ops-ledger",
        "integration-ops-ledger-2",
        "integration-ops-notification",
        "integration-ops-notification-2",
        "integration-ops-notification-3",
        "integration-private-aws-access",
        "integration-private-aws-access-2",
        "integration-security-tooling",
        "integration-security-tooling-2",
        "integration-state-backend",
        "service-backend-boundary",
        "service-plan-boundary",
        "service-read",
        "service-resource-boundary",
        "service-unlock-boundary",
      ] : "arn:aws:iam::111111111111:policy/tabp-sandbox-ci-${n}"],
      [for n in [
        "apply-identity-boundary-read",
        "apply-identity-manage",
        "apply-identity-manage-2",
        "apply-identity-manage-3",
        "apply-identity-service",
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
        "boundary-image-registry",
        "boundary-ops-notification",
        "integration-boundary",
        "service-backend-boundary",
        "service-plan-boundary",
        "service-read",
        "service-resource-boundary",
        "service-unlock-boundary",
      ] : "arn:aws:iam::111111111111:policy/tabp-sandbox-ci-${n}"],
      [for n in [
        "integration-audit-evidence",
        "integration-audit-evidence-2",
        "integration-audit-evidence-3",
        "integration-audit-evidence-4",
        "integration-image-registry",
        "integration-ops-ledger",
        "integration-ops-ledger-2",
        "integration-ops-notification",
        "integration-ops-notification-2",
        "integration-ops-notification-3",
        "integration-private-aws-access",
        "integration-private-aws-access-2",
        "integration-security-tooling",
        "integration-security-tooling-2",
        "integration-state-backend",
      ] : "arn:aws:iam::111111111111:policy/tabp-sandbox-ci-${n}"],
    ])
    error_message = "sandbox の plan の role の CI の policy の読み取り、apply-identity の role の核の管理、manage-3 の頁の管理が、それぞれ CI の policy の全体、頁を除いた集合、検証の role の頁の集合になっていません。"
  }

  # 書き込みは0、読み取りが同じ接頭辞の policy へ広がる（決定21・決定13 の R7）。核と manage-3 の書き込みを、Resource で絞らずに
  # 全 Allow の文から別々に取り出し、核は頁でない CI の policy、manage-3 は頁だけへの5つの書き込みにちょうど一致させる。2つの和は、
  # plan の role が読む CI の policy の全体への書き込み（移す前の核の書き込み）と同じ集合である。
  assert {
    condition = (
      toset(flatten([
        for st in jsondecode(aws_iam_role_policy.apply_identity.policy).Statement : [
          for pair in setproduct(flatten([st.Action]), flatten([st.Resource])) : join(" ", pair) if contains(["iam:CreatePolicy", "iam:CreatePolicyVersion", "iam:DeletePolicy", "iam:DeletePolicyVersion", "iam:SetDefaultPolicyVersion"], pair[0])
        ] if st.Effect == "Allow"
      ])) ==
      toset([for pair in setproduct(["iam:CreatePolicy", "iam:CreatePolicyVersion", "iam:DeletePolicy", "iam:DeletePolicyVersion", "iam:SetDefaultPolicyVersion"], [for a in one([for st in jsondecode(aws_iam_role_policy.this["plan"].policy).Statement : st.Resource if try(st.Sid, "") == "ReadCiPolicies"]) : a if !(can(regex(":policy/tabp-sandbox-ci-(integration|cleanup)-", a)) && !endswith(a, "-ci-integration-boundary"))]) : join(" ", pair)]) &&
      toset(flatten([
        for st in jsondecode(aws_iam_policy.manage_3[0].policy).Statement : [
          for pair in setproduct(flatten([st.Action]), flatten([st.Resource])) : join(" ", pair) if contains(["iam:CreatePolicy", "iam:CreatePolicyVersion", "iam:DeletePolicy", "iam:DeletePolicyVersion", "iam:SetDefaultPolicyVersion"], pair[0])
        ] if st.Effect == "Allow"
      ])) ==
      toset([for pair in setproduct(["iam:CreatePolicy", "iam:CreatePolicyVersion", "iam:DeletePolicy", "iam:DeletePolicyVersion", "iam:SetDefaultPolicyVersion"], [for a in one([for st in jsondecode(aws_iam_role_policy.this["plan"].policy).Statement : st.Resource if try(st.Sid, "") == "ReadCiPolicies"]) : a if can(regex(":policy/tabp-sandbox-ci-(integration|cleanup)-", a)) && !endswith(a, "-ci-integration-boundary")]) : join(" ", pair)]) &&
      length([for a in one([for st in jsondecode(aws_iam_role_policy.this["plan"].policy).Statement : st.Resource if try(st.Sid, "") == "ReadCiPolicies"]) : a if can(regex(":policy/tabp-sandbox-ci-(integration|cleanup)-", a)) && !endswith(a, "-ci-integration-boundary")]) == 15 &&
      !strcontains(aws_iam_policy.manage.policy, "-ci-integration-audit-evidence")
    )
    error_message = "核の書き込みが頁でない CI の policy への5つの書き込みと、manage-3 の書き込みが頁への5つの書き込みと、それぞれちょうど同じではないか、頁の ARN が manage に残っています。"
  }

  # 頁の読み取りは、核の1文が検証の role の頁の名前の接頭辞で与える。掃除の role は頁を持たないので、その接頭辞は無い。
  assert {
    condition = [for st in jsondecode(aws_iam_role_policy.apply_identity.policy).Statement : st if try(st.Sid, "") == "ReadReplicaPolicies"] == [{
      Sid      = "ReadReplicaPolicies"
      Effect   = "Allow"
      Action   = ["iam:GetPolicy", "iam:GetPolicyVersion", "iam:ListPolicyTags", "iam:ListPolicyVersions"]
      Resource = ["arn:aws:iam::111111111111:policy/tabp-sandbox-ci-integration-*"]
    }]
    error_message = "apply-identity の role の核の頁の読み取りが、検証の role の頁の名前の接頭辞への4つの読み取りの1文ではありません。"
  }

  # apply の role の CI の名前の Deny が、検証の role と boundary を守る（決定5・23）。
  assert {
    condition     = length(setsubtract(toset(["arn:aws:iam::111111111111:role/tabp-sandbox-ci-*", "arn:aws:iam::111111111111:policy/tabp-sandbox-ci-*", aws_iam_openid_connect_provider.github.arn]), toset(one([for st in jsondecode(aws_iam_role_policy.this["apply"].policy).Statement : st.Resource if st.Effect == "Deny" && try(st.Action, "") == "*" && !can(st.Condition) && !strcontains(jsonencode(st), ":s3:::tabp-svc-")])))) == 0
    error_message = "apply の role の Deny が、検証の role と boundary を覆う CI の名前の pattern を持っていません。"
  }
}

# 鍵の Allow は provider の region の鍵と alias に届く。us-east-1 の鍵に届くのは、us-east-1 の鍵の読み取り（ReadEastKeys）だけ
# （決定13 の R1）。
run "integration_keys_follow_region" {
  command = plan

  override_data {
    target = data.aws_region.current
    values = { region = "eu-west-1" }
  }

  variables {
    state_key_arn  = "arn:aws:kms:eu-west-1:111111111111:key/1234abcd-12ab-34cd-56ef-1234567890ab"
    output_key_arn = "arn:aws:kms:eu-west-1:111111111111:key/5678abcd-12ab-34cd-56ef-1234567890ab"
  }

  assert {
    condition = alltrue(flatten([
      for st in concat([for x in jsondecode(aws_iam_role_policy.this["integration"].policy).Statement : x if x.Sid != "ReadEastKeys"], jsondecode(aws_iam_policy.replica["integration-state-backend"].policy).Statement) : [
        for r in flatten([st.Resource]) : !startswith(r, "arn:aws:kms:") || startswith(r, "arn:aws:kms:eu-west-1:111111111111:") if st.Effect == "Allow"
      ]
    ]))
    error_message = "検証の role の KMS の Allow（ReadEastKeys を除く）が、provider の region の外の鍵か alias に届いています。"
  }

  assert {
    condition     = [for st in jsondecode(aws_iam_role_policy.this["integration"].policy).Statement : st if st.Sid == "ReadEastKeys"] == [{ Sid = "ReadEastKeys", Effect = "Allow", Action = ["kms:DescribeKey", "kms:ListResourceTags"], Resource = "arn:aws:kms:us-east-1:111111111111:key/*" }]
    error_message = "検証の role の us-east-1 の鍵の読み取りが、us-east-1 の key/* の組ではありません。"
  }

  assert {
    condition     = one([for st in concat(jsondecode(aws_iam_role_policy.this["integration"].policy).Statement, jsondecode(aws_iam_policy.replica["integration-state-backend"].policy).Statement) : st.Resource if st.Sid == "CreateReplicaBuckets"]) == ["arn:aws:s3:::itsb*-sandbox-tfstate-111111111111-eu-west-1-an", "arn:aws:s3:::itsb*-sandbox-tfplan-111111111111-eu-west-1-an", "arn:aws:s3:::itsb*-sandbox-tfapply-111111111111-eu-west-1-an"]
    error_message = "複製の Bucket の名前が、provider の region から組まれていません。"
  }
}

# 常駐の名前の接頭辞は、name_prefix の最初の - の前（project）から組む。
run "integration_resident_prefix_follows_project" {
  command = plan

  variables {
    name_prefix = "t4bp-sandbox"
  }

  assert {
    condition = {
      for st in concat(jsondecode(aws_iam_role_policy.this["integration"].policy).Statement, jsondecode(aws_iam_policy.replica["integration-state-backend"].policy).Statement) : st.Sid => st.Resource if contains(["DenyResidentBuckets", "DenyResidentAliasChange", "DenyResidentIam"], st.Sid)
      } == {
      DenyResidentBuckets     = ["arn:aws:s3:::t4bp-*", "arn:aws:s3:::t4bp-*/*"]
      DenyResidentAliasChange = "arn:aws:kms:*:111111111111:alias/t4bp-*"
      DenyResidentIam         = ["arn:aws:iam::111111111111:role/t4bp-*", "arn:aws:iam::111111111111:policy/t4bp-*"]
    }
    error_message = "常駐の名前の Deny が、project から組まれていません。"
  }

  assert {
    condition     = aws_iam_role.this["integration"].name == "t4bp-sandbox-ci-integration" && aws_iam_policy.integration_boundary[0].name == "t4bp-sandbox-ci-integration-boundary"
    error_message = "検証の role と boundary の名前が name_prefix から組まれていません。"
  }
}

# sandbox のほかの env は、検証の role と boundary を作らず、apply-identity にも検証の role の権限を足さない。
run "no_integration_outside_sandbox" {
  command = plan

  variables {
    name_prefix                 = "tabp-dev"
    env                         = "dev"
    image_registry_repositories = ["app"]
    provision_service           = true
    service                     = { github = { owner = "acme", owner_id = "182787471", repository = "service", repository_id = "1494671082" }, bucket_names = { state = "tabp-svc-dev-tfstate-111111111111-ap-northeast-1-an", plan = "tabp-svc-dev-tfplan-111111111111-ap-northeast-1-an", apply = "tabp-svc-dev-tfapply-111111111111-ap-northeast-1-an" }, key_alias_names = { state = "alias/tabp-svc-dev-tfstate", output = "alias/tabp-svc-dev-tfoutput" }, contract_version = "1", state_keys = ["service/terraform.tfstate"], registry_project = "acmesvc" }
    service_state_key_arn       = "arn:aws:kms:ap-northeast-1:111111111111:key/1234abcd-12ab-34cd-56ef-1234567890ab"
    state_bucket_arn            = "arn:aws:s3:::tabp-dev-tfstate-111111111111-ap-northeast-1-an"
    state_key_arn               = "arn:aws:kms:ap-northeast-1:111111111111:key/1234abcd-12ab-34cd-56ef-1234567890ab"
    output_key_arn              = "arn:aws:kms:ap-northeast-1:111111111111:key/5678abcd-12ab-34cd-56ef-1234567890ab"
    plan_output_bucket_arn      = "arn:aws:s3:::tabp-dev-tfplan-111111111111-ap-northeast-1-an"
    apply_output_bucket_arn     = "arn:aws:s3:::tabp-dev-tfapply-111111111111-ap-northeast-1-an"
  }

  # 頁を持たない env では、核の CI の policy の管理は plan の role の読み取りと同じ集合のままで、manage-3 も無い（決定21）。
  assert {
    condition = (length(aws_iam_policy.manage_3) == 0 && length(local.replica_page_arns) == 0 && !strcontains(aws_iam_role_policy.apply_identity.policy, "ReadReplicaPolicies") &&
      one([for st in jsondecode(aws_iam_role_policy.apply_identity.policy).Statement : st.Action if try(st.Sid, "") == "ManageCiPolicies"]) == ["iam:GetPolicy", "iam:GetPolicyVersion", "iam:ListPolicyTags", "iam:ListPolicyVersions", "iam:CreatePolicy", "iam:CreatePolicyVersion", "iam:DeletePolicy", "iam:DeletePolicyVersion", "iam:SetDefaultPolicyVersion"] && (
        sort(one([for st in jsondecode(aws_iam_role_policy.apply_identity.policy).Statement : st.Resource if try(st.Sid, "") == "ManageCiPolicies"])) ==
        sort(one([for st in jsondecode(aws_iam_role_policy.this["plan"].policy).Statement : st.Resource if try(st.Sid, "") == "ReadCiPolicies"]))
    ))
    error_message = "dev で、manage-3 か検証の role の頁か頁の読み取りが在るか、核の CI の policy の管理が4つの読み取りと5つの書き込みでないか、plan の role の読み取りと違う集合です。"
  }

  assert {
    condition     = keys(aws_iam_role.this) == ["apply", "ops_apply", "ops_plan", "ops_verify", "plan", "unlock", "unlock_identity"] && keys(aws_iam_role_policy.this) == ["apply", "ops_apply", "ops_plan", "ops_verify", "plan", "unlock", "unlock_identity"] && length(aws_iam_policy.integration_boundary) == 0 && length(aws_iam_policy.manage_3) == 0
    error_message = "dev に、検証の role か boundary か、検証の role への付与の置き場（manage-3）が在ります。"
  }

  assert {
    condition     = keys(aws_iam_role_policies_exclusive.this) == ["apply", "apply_identity", "ops_apply", "ops_plan", "ops_verify", "plan", "unlock", "unlock_identity"] && keys(aws_iam_role_policy_attachments_exclusive.this) == ["apply", "apply_identity", "ops_apply", "ops_plan", "ops_verify", "plan", "unlock", "unlock_identity"] && keys(output.roles) == ["apply", "apply_identity", "ops_apply", "ops_plan", "ops_verify", "plan", "unlock", "unlock_identity"]
    error_message = "dev の排他の resource か output が、検証の role を含んでいます。"
  }

  assert {
    condition     = !strcontains(aws_iam_role_policy.apply_identity.policy, "ci-integration")
    error_message = "dev の apply-identity の role が、検証の role の権限を持っています。"
  }
}

run "no_integration_in_admin" {
  command = plan

  variables {
    name_prefix                  = "tabp-admin"
    env                          = "admin"
    image_registry_repositories  = []
    provision_service            = false
    service                      = null
    state_bucket_arn             = "arn:aws:s3:::tabp-admin-tfstate-111111111111-ap-northeast-1-an"
    state_key_arn                = "arn:aws:kms:ap-northeast-1:111111111111:key/1234abcd-12ab-34cd-56ef-1234567890ab"
    output_key_arn               = "arn:aws:kms:ap-northeast-1:111111111111:key/5678abcd-12ab-34cd-56ef-1234567890ab"
    plan_output_bucket_arn       = "arn:aws:s3:::tabp-admin-tfplan-111111111111-ap-northeast-1-an"
    apply_output_bucket_arn      = "arn:aws:s3:::tabp-admin-tfapply-111111111111-ap-northeast-1-an"
    bootstrap_read_role          = { name = "tabp-bootstrap-read", path = "/bootstrap/" }
    bootstrap_member_account_ids = { dev = "222222222222" }
    break_glass_arns             = ["arn:aws:iam::111111111111:user/break-glass/break-glass-1", "arn:aws:iam::111111111111:group/break-glass/break-glass", "arn:aws:iam::111111111111:role/break-glass/tabp-break-glass"]
  }

  assert {
    condition     = !contains(keys(aws_iam_role.this), "integration") && length(aws_iam_policy.integration_boundary) == 0 && !contains(keys(aws_iam_role_policies_exclusive.this), "integration")
    error_message = "admin に、検証の role か boundary が在ります。"
  }
}

# 検証の role の inline policy と boundary が、入力の境界（33文字の project、最も長い partition と region）でも IAM の上限に
# 収まる。検証の role は sandbox にだけ在るので、ほかの policy_length の run は測らない。
run "policy_length_sandbox" {
  command = apply

  variables {
    name_prefix             = "abcdefghijklmnopqrstuvwxyz0123456-sandbox"
    state_bucket_arn        = format("arn:aws-us-gov:s3:::%063d", 1)
    state_key_arn           = "arn:aws-us-gov:kms:us-isof-south-1:123456789012:key/1234abcd-12ab-34cd-56ef-1234567890ab"
    output_key_arn          = "arn:aws-us-gov:kms:us-isof-south-1:123456789012:key/5678abcd-12ab-34cd-56ef-1234567890ab"
    plan_output_bucket_arn  = format("arn:aws-us-gov:s3:::%063d", 2)
    apply_output_bucket_arn = format("arn:aws-us-gov:s3:::%063d", 3)
    break_glass_arns        = [for i in range(4) : format("arn:aws-us-gov:iam::123456789012:group/break-glass/%0128d", i)]
    log_archive_account_id  = "210987654321"
    ops_ledger_key_arn      = "arn:aws-us-gov:kms:us-isof-south-1:210987654321:key/1234abcd-12ab-34cd-56ef-1234567890ab"
  }

  override_data {
    target = data.aws_caller_identity.current
    values = { account_id = "123456789012" }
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
    condition     = length(aws_iam_role.this["integration"].name) <= 64 && length(aws_iam_policy.integration_boundary[0].name) <= 128
    error_message = "境界の入力で、検証の role か boundary の名前が IAM の上限を超えています。"
  }

  assert {
    condition     = length(aws_iam_role_policy.this["integration"].policy) <= 10240
    error_message = "境界の入力で、検証の role の inline policy が 10,240 文字を超えています。"
  }

  assert {
    condition     = !strcontains(aws_iam_role_policy.this["integration"].policy, "ReadEastKeys")
    error_message = "aws の partition の外の instance で、検証の role が us-east-1 の鍵の読み取りを持っています。"
  }

  assert {
    condition     = length(aws_iam_role_policy.apply_identity.policy) <= 10240
    error_message = "境界の入力で、sandbox の apply-identity の role の inline policy が 10,240 文字を超えています。"
  }

  assert {
    condition     = length(aws_iam_policy.integration_boundary[0].policy) <= 6144
    error_message = "境界の入力で、複製の role の boundary が 6,144 文字を超えています。"
  }

  assert {
    condition     = length(aws_iam_role_policy.apply_identity.policy) <= 9216 && length(aws_iam_role_policy.this["plan"].policy) <= 9216 && length(aws_iam_policy.manage.policy) <= 5529 && length(aws_iam_policy.manage_3[0].policy) <= 5529 && strcontains(aws_iam_policy.manage.policy, "DescribeOpsLedgerKey") && strcontains(aws_iam_role_policy.apply_identity.policy, "-ci-ops-verify")
    error_message = "境界の入力で、sandbox の apply-identity か plan の inline policy が 9,216 文字か、manage か manage-3 の policy が 5,529 文字（決定21 の 90%）を超えるか、測る文書に記録の鍵の DescribeKey か ops-migrate の role がありません: inline=${length(aws_iam_role_policy.apply_identity.policy)} plan=${length(aws_iam_role_policy.this["plan"].policy)} manage=${length(aws_iam_policy.manage.policy)} manage-3=${length(aws_iam_policy.manage_3[0].policy)}"
  }
}

# 決定13 の R1: 鍵の metadata と tag を条件なしで読む Allow は、検証の role では inline と全頁を通じて provider の region と
# us-east-1 の key/* の2文だけ、掃除の role と Config の検証の role では provider の region の1文だけ。
run "unconditioned_key_reads_are_the_r1_sets" {
  command = plan

  variables {
    # IAM の Action の wildcard を、大小文字を問わず、2つの Action に当てる。
    key_read_actions = ["kms:describekey", "kms:listresourcetags"]
  }

  assert {
    condition     = length([for k in keys(aws_iam_policy.replica) : k if startswith(k, "integration-")]) == length(local.replica_policy_arns.integration) && length(local.replica_policy_arns.integration) > 0
    error_message = "R1 の走査が、検証の role の頁のすべてを見ていません。"
  }

  assert {
    condition = flatten([
      for d in concat([aws_iam_role_policy.this["integration"].policy], [for k, p in aws_iam_policy.replica : p.policy if startswith(k, "integration-")]) : [
        for st in jsondecode(d).Statement : jsonencode(st)
        if st.Effect == "Allow" && length(try(st.Condition, {})) == 0 && (can(st.NotAction) || anytrue([
          for a in flatten([try(st.Action, [])]) : anytrue([for t in var.key_read_actions : can(regex("^${replace(replace(replace(lower(a), ".", "\\."), "*", ".*"), "?", ".")}$", t))])
        ]))
      ]
      ]) == [
      jsonencode({ Sid = "ReadKeys", Effect = "Allow", Action = ["kms:DescribeKey", "kms:ListResourceTags"], Resource = "arn:aws:kms:ap-northeast-1:111111111111:key/*" }),
      jsonencode({ Sid = "ReadEastKeys", Effect = "Allow", Action = ["kms:DescribeKey", "kms:ListResourceTags"], Resource = "arn:aws:kms:us-east-1:111111111111:key/*" }),
    ]
    error_message = "検証の role の、鍵の metadata か tag を条件なしで読む Allow（wildcard と NotAction を含む）が、provider の region と us-east-1 の key/* の2文ではありません。"
  }

  assert {
    condition = alltrue([for k in ["cleanup", "integration_config"] : [
      for st in jsondecode(aws_iam_role_policy.this[k].policy).Statement : jsonencode(st)
      if st.Effect == "Allow" && length(try(st.Condition, {})) == 0 && (can(st.NotAction) || anytrue([
        for a in flatten([try(st.Action, [])]) : anytrue([for t in var.key_read_actions : can(regex("^${replace(replace(replace(lower(a), ".", "\\."), "*", ".*"), "?", ".")}$", t))])
      ]))
    ] == [jsonencode({ Sid = "ReadKeys", Effect = "Allow", Action = ["kms:DescribeKey", "kms:ListResourceTags"], Resource = "arn:aws:kms:ap-northeast-1:111111111111:key/*" })]])
    error_message = "掃除の role か Config の検証の role の、鍵の metadata か tag を条件なしで読む Allow が、provider の region の key/* の ReadKeys の1文ではありません（us-east-1 の組は検証の role だけが持つ）。"
  }
}

# aws の partition の境界の入力（33文字の project、長い region）で、us-east-1 の鍵の読み取りを含む inline policy が上限に収まる。
run "policy_length_sandbox_aws" {
  command = apply

  variables {
    name_prefix             = "abcdefghijklmnopqrstuvwxyz0123456-sandbox"
    state_bucket_arn        = format("arn:aws:s3:::%063d", 1)
    state_key_arn           = "arn:aws:kms:ap-southeast-7:123456789012:key/1234abcd-12ab-34cd-56ef-1234567890ab"
    output_key_arn          = "arn:aws:kms:ap-southeast-7:123456789012:key/5678abcd-12ab-34cd-56ef-1234567890ab"
    plan_output_bucket_arn  = format("arn:aws:s3:::%063d", 2)
    apply_output_bucket_arn = format("arn:aws:s3:::%063d", 3)
    break_glass_arns        = [for i in range(4) : format("arn:aws:iam::123456789012:group/break-glass/%0128d", i)]
    log_archive_account_id  = "210987654321"
    ops_ledger_key_arn      = "arn:aws:kms:ap-southeast-7:210987654321:key/1234abcd-12ab-34cd-56ef-1234567890ab"
  }

  override_data {
    target = data.aws_caller_identity.current
    values = { account_id = "123456789012" }
  }
  override_data {
    target = data.aws_region.current
    values = { region = "ap-southeast-7" }
  }
  override_resource {
    target = aws_iam_openid_connect_provider.github
    values = { arn = "arn:aws:iam::123456789012:oidc-provider/token.actions.githubusercontent.com" }
  }

  assert {
    condition     = strcontains(aws_iam_role_policy.this["integration"].policy, "\"ReadEastKeys\"") && length(aws_iam_role_policy.this["integration"].policy) <= 10240
    error_message = "aws の partition の境界の入力で、検証の role の inline policy が us-east-1 の鍵の読み取りを持たないか、10,240 文字を超えています。"
  }

  assert {
    condition     = length(aws_iam_role_policy.apply_identity.policy) <= 9216 && length(aws_iam_role_policy.this["plan"].policy) <= 9216 && length(aws_iam_policy.manage.policy) <= 5529 && length(aws_iam_policy.manage_3[0].policy) <= 5529 && strcontains(aws_iam_policy.manage.policy, "DescribeOpsLedgerKey") && strcontains(aws_iam_role_policy.apply_identity.policy, "-ci-ops-verify")
    error_message = "境界の入力で、sandbox の apply-identity か plan の inline policy が 9,216 文字か、manage か manage-3 の policy が 5,529 文字（決定21 の 90%）を超えるか、測る文書に記録の鍵の DescribeKey か ops-migrate の role がありません: inline=${length(aws_iam_role_policy.apply_identity.policy)} plan=${length(aws_iam_role_policy.this["plan"].policy)} manage=${length(aws_iam_policy.manage.policy)} manage-3=${length(aws_iam_policy.manage_3[0].policy)}"
  }

  # ops-migrate の3つの role の inline policy は、region の Deny が既定の17リージョンを持ち、読み取りが us-east-1 も名指す aws の段2 で
  # 最も長い（決定21）。
  assert {
    condition     = alltrue([for k in ["ops_plan", "ops_apply", "ops_verify"] : length(aws_iam_role.this[k].name) <= 64 && length(aws_iam_role_policy.this[k].policy) <= 9216 && strcontains(aws_iam_role_policy.this[k].policy, var.ops_ledger_key_arn)]) && strcontains(aws_iam_role_policy.this["ops_apply"].policy, ":us-east-1:")
    error_message = "aws の partition の境界の入力で、ops-migrate の role の名前が 64 文字か、inline policy が 9,216 文字（決定21 の 90%）を超えるか、記録の鍵の文か us-east-1 の読み取りがありません: ${join(", ", [for k in ["ops_plan", "ops_apply", "ops_verify"] : "${k}=${length(aws_iam_role_policy.this[k].policy)}"])}"
  }
}

# 複製の名前の形と鍵の tag の条件は、入力の接頭辞から組む。字面の itsb を持つ文が残ると、接頭辞を変えた usecase の複製に届かない。
run "replica_prefix_follows_input" {
  command = plan

  variables {
    replica_prefixes = { state-backend = "itzz", audit-evidence = "itae", account-baseline = "itab", private-aws-access = "itpa", image-registry = "itir", ops-notification = "iton", ops-ledger = "itol", security-tooling = "itst" }
  }

  override_data {
    target = data.aws_caller_identity.current
    values = { account_id = "111111111111" }
  }

  assert {
    condition = alltrue(flatten([
      for doc in [jsonencode({ Statement = concat(jsondecode(aws_iam_role_policy.this["integration"].policy).Statement, jsondecode(aws_iam_policy.replica["integration-state-backend"].policy).Statement) }), aws_iam_role_policy.this["cleanup"].policy] : [
        for st in jsondecode(doc).Statement : [
          for r in flatten([st.Resource]) : !strcontains(r, "itsb")
        ]
      ]
    ]))
    error_message = "接頭辞の入力を変えても、検証の role か掃除の role の文の Resource に itsb が残っています。"
  }

  assert {
    condition = length(flatten([
      for doc in [jsonencode({ Statement = concat(jsondecode(aws_iam_role_policy.this["integration"].policy).Statement, jsondecode(aws_iam_policy.replica["integration-state-backend"].policy).Statement) }), aws_iam_role_policy.this["cleanup"].policy] : [
        for st in jsondecode(doc).Statement : [
          for r in flatten([st.Resource]) : r if strcontains(r, "itzz*-sandbox-")
        ] if st.Effect == "Allow"
      ]
    ])) == 28
    error_message = "検証の role と掃除の role の Allow の、複製の名前の Resource（Bucket・object・alias・role）が、入力の接頭辞で 28 件（検証の role 15、掃除の role 13）になっていません。"
  }

  assert {
    condition = alltrue([
      for doc in [jsonencode({ Statement = concat(jsondecode(aws_iam_role_policy.this["integration"].policy).Statement, jsondecode(aws_iam_policy.replica["integration-state-backend"].policy).Statement) }), aws_iam_role_policy.this["cleanup"].policy] : toset(flatten([
        for st in jsondecode(doc).Statement : [
          for r in flatten([st.Resource]) : r if strcontains(r, "itzz")
        ] if st.Effect == "Allow"
        ])) == toset(concat(
        [for n in ["tfstate", "tfplan", "tfapply"] : "arn:aws:s3:::itzz*-sandbox-${n}-111111111111-ap-northeast-1-an"],
        [for n in ["tfstate", "tfplan", "tfapply"] : "arn:aws:s3:::itzz*-sandbox-${n}-111111111111-ap-northeast-1-an/*"],
        [for n in ["tfstate", "tfoutput"] : "arn:aws:kms:ap-northeast-1:111111111111:alias/itzz*-sandbox-${n}"],
        ["arn:aws:iam::111111111111:role/itzz*-sandbox-ci-*"],
      ))
    ])
    error_message = "検証の role か掃除の role の Allow の、入力の接頭辞を持つ Resource が、複製の3つの Bucket・その object・2つの alias・role の9つの ARN とちょうど同じではありません。"
  }

  assert {
    condition = [
      for st in jsondecode(aws_iam_role_policy.this["cleanup"].policy).Statement : st.Condition if contains(["ScheduleReplicaKeyDeletion", "DeleteReplicaAliasesOfKeys"], st.Sid)
    ] == [for _ in range(2) : { StringLike = { "aws:ResourceTag/tabp:run" = "itzz*" }, StringEquals = { "aws:ResourceTag/tabp:usecase" = "state-backend" } }]
    error_message = "掃除の role の鍵の2文の run の tag の条件が、入力の接頭辞になっていません。"
  }

  assert {
    condition = [
      for doc in [jsonencode({ Statement = concat(jsondecode(aws_iam_role_policy.this["integration"].policy).Statement, jsondecode(aws_iam_policy.replica["integration-state-backend"].policy).Statement) }), aws_iam_role_policy.this["cleanup"].policy] : {
        for st in jsondecode(doc).Statement : st.Sid => [st.Action, st.Resource, st.Condition] if contains(["ManageReplicaRoles", "RemoveReplicaRoles", "ReadReplicaRoles", "TagReplicaRoles"], st.Sid)
      }
      ] == [
      {
        ManageReplicaRoles = ["iam:DeleteRole", "arn:aws:iam::111111111111:role/itzz*-sandbox-ci-*", { StringLike = { "aws:ResourceTag/tabp:run" = "itzz*" }, StringEquals = { "aws:ResourceTag/tabp:usecase" = "state-backend" } }]
        ReadReplicaRoles   = [["iam:GetRole", "iam:GetRolePolicy", "iam:ListAttachedRolePolicies", "iam:ListInstanceProfilesForRole", "iam:ListRolePolicies", "iam:ListRoleTags"], "arn:aws:iam::111111111111:role/itzz*-sandbox-ci-*", { StringLikeIfExists = { "aws:ResourceTag/tabp:run" = "itzz*" }, StringEqualsIfExists = { "aws:ResourceTag/tabp:usecase" = "state-backend" } }]
        TagReplicaRoles = ["iam:TagRole", "arn:aws:iam::111111111111:role/itzz*-sandbox-ci-*", {
          StringLike                  = { "aws:RequestTag/tabp:run" = "itzz*", "aws:ResourceTag/tabp:run" = "itzz*" }
          StringEquals                = { "aws:RequestTag/tabp:usecase" = "state-backend", "aws:ResourceTag/tabp:usecase" = "state-backend" }
          "ForAllValues:StringEquals" = { "aws:TagKeys" = ["tabp:run", "tabp:usecase"] }
        }]
      },
      {
        RemoveReplicaRoles = ["iam:DeleteRole", "arn:aws:iam::111111111111:role/itzz*-sandbox-ci-*", { StringLike = { "aws:ResourceTag/tabp:run" = "itzz*" }, StringEquals = { "aws:ResourceTag/tabp:usecase" = "state-backend" } }]
        ReadReplicaRoles   = ["iam:GetRole", "arn:aws:iam::111111111111:role/itzz*-sandbox-ci-*", { StringLikeIfExists = { "aws:ResourceTag/tabp:run" = "itzz*" }, StringEqualsIfExists = { "aws:ResourceTag/tabp:usecase" = "state-backend" } }]
      },
    ]
    error_message = "検証の role と掃除の role の複製の role の文の Action・Resource・tag の条件の組が、入力の接頭辞の決定23・24 の形（削除は資源の tag の対、読み取りは IfExists、TagRole は要求の tag の対と IfExists）になっていません。"
  }
}

run "rejects_overlapping_replica_prefixes" {
  command = plan

  variables {
    replica_prefixes = { state-backend = "itsb", audit-evidence = "itae", other = "itsbx", account-baseline = "itab", private-aws-access = "itpa", image-registry = "itir", ops-notification = "iton", ops-ledger = "itol", security-tooling = "itst" }
  }

  expect_failures = [var.replica_prefixes]
}

run "rejects_equal_replica_prefixes" {
  command = plan

  variables {
    replica_prefixes = { state-backend = "itsb", audit-evidence = "itae", other = "itsb", account-baseline = "itab", private-aws-access = "itpa", image-registry = "itir", ops-notification = "iton", ops-ledger = "itol", security-tooling = "itst" }
  }

  expect_failures = [var.replica_prefixes]
}

run "rejects_malformed_replica_prefix" {
  command = plan

  variables {
    replica_prefixes = { state-backend = "itsb1", audit-evidence = "itae", account-baseline = "itab", private-aws-access = "itpa", image-registry = "itir", ops-notification = "iton", ops-ledger = "itol", security-tooling = "itst" }
  }

  expect_failures = [var.replica_prefixes]
}

run "rejects_one_letter_replica_prefix" {
  command = plan

  variables {
    replica_prefixes = { state-backend = "i", audit-evidence = "aeit", account-baseline = "itab", private-aws-access = "pait", image-registry = "zzir", ops-notification = "iton", ops-ledger = "olit", security-tooling = "stit" }
  }

  expect_failures = [var.replica_prefixes]
}

run "rejects_nine_letter_replica_prefix" {
  command = plan

  variables {
    replica_prefixes = { state-backend = "itsbitsbx", audit-evidence = "itae", account-baseline = "itab", private-aws-access = "itpa", image-registry = "itir", ops-notification = "iton", ops-ledger = "itol", security-tooling = "itst" }
  }

  expect_failures = [var.replica_prefixes]
}

run "rejects_uppercase_replica_prefix" {
  command = plan

  variables {
    replica_prefixes = { state-backend = "ITSB", audit-evidence = "itae", account-baseline = "itab", private-aws-access = "itpa", image-registry = "itir", ops-notification = "iton", ops-ledger = "itol", security-tooling = "itst" }
  }

  expect_failures = [var.replica_prefixes]
}

run "rejects_malformed_replica_usecase" {
  command = plan

  variables {
    replica_prefixes = { state-backend = "itsb", audit-evidence = "itae", "Other" = "itzz", account-baseline = "itab", private-aws-access = "itpa", image-registry = "itir", ops-notification = "iton", ops-ledger = "itol", security-tooling = "itst" }
  }

  expect_failures = [var.replica_prefixes]
}

run "rejects_replica_prefixes_without_state_backend" {
  command = plan

  variables {
    replica_prefixes = { audit-evidence = "itae", other = "itzz", account-baseline = "itab", private-aws-access = "itpa", image-registry = "itir", ops-notification = "iton", ops-ledger = "itol", security-tooling = "itst" }
  }

  expect_failures = [var.replica_prefixes]
}

run "rejects_replica_prefixes_without_audit_evidence" {
  command = plan

  variables {
    replica_prefixes = { state-backend = "itsb", other = "itzz", account-baseline = "itab", private-aws-access = "itpa", image-registry = "itir", ops-notification = "iton", ops-ledger = "itol", security-tooling = "itst" }
  }

  expect_failures = [var.replica_prefixes]
}

run "rejects_replica_prefixes_without_account_baseline" {
  command = plan

  variables {
    replica_prefixes = { state-backend = "itsb", audit-evidence = "itae", other = "itzz", private-aws-access = "itpa", image-registry = "itir", ops-notification = "iton", ops-ledger = "itol", security-tooling = "itst" }
  }

  expect_failures = [var.replica_prefixes]
}

run "rejects_replica_prefixes_without_ops_notification" {
  command = plan

  variables {
    replica_prefixes = { state-backend = "itsb", audit-evidence = "itae", other = "itzz", account-baseline = "itab", private-aws-access = "itpa", image-registry = "itir", ops-ledger = "itol", security-tooling = "itst" }
  }

  expect_failures = [var.replica_prefixes]
}

run "rejects_replica_prefixes_without_private_aws_access" {
  command = plan

  variables {
    replica_prefixes = { state-backend = "itsb", audit-evidence = "itae", account-baseline = "itab", other = "itzz", image-registry = "itir", ops-notification = "iton", ops-ledger = "itol", security-tooling = "itst" }
  }

  expect_failures = [var.replica_prefixes]
}

run "rejects_replica_prefixes_without_image_registry" {
  command = plan

  variables {
    replica_prefixes = { state-backend = "itsb", audit-evidence = "itae", other = "itzz", account-baseline = "itab", private-aws-access = "itpa", ops-notification = "iton", ops-ledger = "itol", security-tooling = "itst" }
  }

  expect_failures = [var.replica_prefixes]
}

run "rejects_replica_prefixes_without_security_tooling" {
  command = plan

  variables {
    replica_prefixes = { state-backend = "itsb", audit-evidence = "itae", other = "itzz", account-baseline = "itab", private-aws-access = "itpa", image-registry = "itir", ops-notification = "iton", ops-ledger = "itol" }
  }

  expect_failures = [var.replica_prefixes]
}

run "rejects_replica_prefixes_without_ops_ledger" {
  command = plan

  variables {
    replica_prefixes = { state-backend = "itsb", audit-evidence = "itae", other = "itzz", account-baseline = "itab", private-aws-access = "itpa", image-registry = "itir", ops-notification = "iton", security-tooling = "itst" }
  }

  expect_failures = [var.replica_prefixes]
}

run "accepts_two_letter_replica_prefix" {
  command = plan

  variables {
    replica_prefixes = { state-backend = "it", audit-evidence = "aeit", account-baseline = "abit", private-aws-access = "pait", image-registry = "irit", ops-notification = "onit", ops-ledger = "olit", security-tooling = "st" }
  }

  override_data {
    target = data.aws_caller_identity.current
    values = { account_id = "111111111111" }
  }

  assert {
    condition     = contains(flatten([for st in jsondecode(aws_iam_role_policy.this["cleanup"].policy).Statement : st.Resource if st.Sid == "RemoveReplicaRoles"]), "arn:aws:iam::111111111111:role/it*-sandbox-ci-*")
    error_message = "2文字の接頭辞で、掃除の role の複製の role の Resource を組めていません。"
  }

  assert {
    condition = { for st in jsondecode(aws_iam_policy.replica["integration-security-tooling"].policy).Statement : st.Sid => [st.Resource, try(st.Condition["ForAllValues:ArnLike"]["events:TargetArn"], null), try(st.Condition["ForAllValues:StringLike"]["cloudwatch:AlarmActions"], null), try(st.Condition.StringLike["aws:RequestTag/tabp:run"], null)] if contains(["CreateFindingReplicaRule", "PutFindingReplicaTarget", "CreateFindingReplicaAlarms"], st.Sid) } == {
      CreateFindingReplicaRule   = ["arn:aws:events:ap-northeast-1:111111111111:rule/st*-security-sec-guardduty", null, null, "st*"]
      PutFindingReplicaTarget    = ["arn:aws:events:ap-northeast-1:111111111111:rule/st*-security-sec-guardduty", ["arn:aws:sns:ap-northeast-1:111111111111:st*-security-ops-notification"], null, null]
      CreateFindingReplicaAlarms = [[for n in ["failed", "dlq-sent", "dlq-failed", "success-rate"] : "arn:aws:cloudwatch:ap-northeast-1:111111111111:alarm:st*-security-sec-guardduty-${n}"], null, "arn:aws:sns:ap-northeast-1:111111111111:st*-security-ops-notification", "st*"]
    }
    error_message = "2文字の接頭辞（security-tooling の st）で、security-tooling の頁の rule の Resource・target の宛先・alarm の通知先・要求の tag の値が、その接頭辞から組まれていません。"
  }
}

run "accepts_eight_letter_replica_prefix" {
  command = plan

  variables {
    replica_prefixes = { state-backend = "itsbitsb", audit-evidence = "itae", account-baseline = "itab", private-aws-access = "itpa", image-registry = "itir", ops-notification = "iton", ops-ledger = "itol", security-tooling = "itst" }
  }

  override_data {
    target = data.aws_caller_identity.current
    values = { account_id = "111111111111" }
  }

  assert {
    condition     = contains(flatten([for st in jsondecode(aws_iam_role_policy.this["cleanup"].policy).Statement : st.Resource if st.Sid == "RemoveReplicaRoles"]), "arn:aws:iam::111111111111:role/itsbitsb*-sandbox-ci-*")
    error_message = "8文字の接頭辞で、掃除の role の複製の role の Resource を組めていません。"
  }
}

run "rejects_replica_prefix_without_statements" {
  command = plan

  variables {
    replica_prefixes = { state-backend = "itsb", audit-evidence = "itae", other = "itzz", account-baseline = "itab", private-aws-access = "itpa", image-registry = "itir", ops-notification = "iton", ops-ledger = "itol", security-tooling = "itst" }
  }

  expect_failures = [aws_iam_role_policy.this]
}

run "rejects_missing_replica_prefix" {
  command = plan

  variables {
    replica_prefixes = {}
  }

  expect_failures = [var.replica_prefixes]
}
