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
  replica_prefixes        = { state-backend = "itsb", audit-evidence = "itae", account-baseline = "itab", private-aws-access = "itpa", image-registry = "itir", ops-notification = "iton", ops-ledger = "itol", security-tooling = "itst" }
  name_prefix             = "tabp-dev"
  env                     = "dev"
  github                  = { owner = "octo-org", owner_id = "123456", repository = "octo-repo", repository_id = "456789" }
  state_bucket_arn        = "arn:aws:s3:::tabp-dev-tfstate-123456789012-ap-northeast-1-an"
  state_key_arn           = "arn:aws:kms:ap-northeast-1:123456789012:key/1234abcd-12ab-34cd-56ef-1234567890ab"
  output_key_arn          = "arn:aws:kms:ap-northeast-1:123456789012:key/5678abcd-12ab-34cd-56ef-1234567890ab"
  plan_output_bucket_arn  = "arn:aws:s3:::tabp-dev-tfplan-123456789012-ap-northeast-1-an"
  apply_output_bucket_arn = "arn:aws:s3:::tabp-dev-tfapply-123456789012-ap-northeast-1-an"
  break_glass_arns        = ["arn:aws:iam::123456789012:role/break-glass/tabp-break-glass"]
  provision_service       = false
  log_archive_account_id  = "333333333333"
  ops_ledger_key_arn      = "arn:aws:kms:ap-northeast-1:333333333333:key/9999abcd-12ab-34cd-56ef-1234567890ab"

  # repository-wide/ADR-0209 の aws の集合。ops-migrate の role の region の Deny が許すリージョン。
  aws_default_regions = [
    "ap-northeast-1", "ap-northeast-2", "ap-northeast-3", "ap-south-1", "ap-southeast-1", "ap-southeast-2",
    "ca-central-1", "eu-central-1", "eu-north-1", "eu-west-1", "eu-west-2", "eu-west-3", "sa-east-1",
    "us-east-1", "us-east-2", "us-west-1", "us-west-2",
  ]
  ledger_bucket = "arn:aws:s3:::tabp-log-archive-ops-ledger-333333333333-ap-northeast-1-an"
  ledger_key    = "arn:aws:kms:ap-northeast-1:333333333333:key/9999abcd-12ab-34cd-56ef-1234567890ab"
  target_reads = [
    {
      Sid       = "ReadTargetKeys"
      Effect    = "Allow"
      Action    = "kms:DescribeKey"
      Resource  = ["arn:aws:kms:ap-northeast-1:123456789012:key/*", "arn:aws:kms:us-east-1:123456789012:key/*"]
      Condition = { StringEquals = { "kms:KeySpec" = "SYMMETRIC_DEFAULT", "kms:KeyUsage" = "ENCRYPT_DECRYPT", "kms:KeyOrigin" = "AWS_KMS" }, Bool = { "kms:MultiRegion" = "false" } }
    },
    { Sid = "ReadTargetTopics", Effect = "Allow", Action = "sns:GetTopicAttributes", Resource = ["arn:aws:sns:ap-northeast-1:123456789012:tabp-dev-*", "arn:aws:sns:us-east-1:123456789012:tabp-dev-*"] },
  ]
}

# provider の ARN が plan では決まらないため、信頼条件は mock の apply で確かめる。
run "ops_roles_trust_and_attachments" {
  command = apply

  assert {
    condition = { for k in ["ops_plan", "ops_apply", "ops_verify"] : k => [aws_iam_role.this[k].name, aws_iam_role.this[k].max_session_duration, jsondecode(aws_iam_role.this[k].assume_role_policy)] } == { for k, e in { ops_plan = "ops-plan", ops_apply = "ops-apply", ops_verify = "ops-verify" } : k => [
      "tabp-dev-ci-${e}",
      3600,
      {
        Version = "2012-10-17"
        Statement = [{
          Effect    = "Allow"
          Principal = { Federated = aws_iam_openid_connect_provider.github.arn }
          Action    = "sts:AssumeRoleWithWebIdentity"
          Condition = {
            StringEquals = {
              "token.actions.githubusercontent.com:aud"                 = "sts.amazonaws.com"
              "token.actions.githubusercontent.com:sub"                 = "repo:octo-org@123456/octo-repo@456789:environment:dev-${e}"
              "token.actions.githubusercontent.com:repository_id"       = "456789"
              "token.actions.githubusercontent.com:repository_owner_id" = "123456"
            }
          }
        }]
      },
    ] }
    error_message = "ops-migrate の role の名前・セッションの上限・信頼条件が、tabp-dev-ci-ops-{plan,apply,verify} と environment dev-ops-{plan,apply,verify} の1文になっていません。"
  }

  assert {
    condition     = [for k in ["ops_plan", "ops_apply", "ops_verify"] : length(aws_iam_role_policy_attachments_exclusive.this[k].policy_arns)] == [0, 0, 0] && [for k in ["ops_plan", "ops_apply", "ops_verify"] : aws_iam_role_policies_exclusive.this[k].policy_names] == [toset(["ops_plan"]), toset(["ops_apply"]), toset(["ops_verify"])]
    error_message = "ops-migrate の role に managed policy が付くか、inline policy がその role の1つだけではありません。"
  }
  # 文書が正しくても、別の役割の role に付けば権限が入れ替わる。
  assert {
    condition     = { for k in ["ops_plan", "ops_apply", "ops_verify"] : k => [aws_iam_role_policy.this[k].name, aws_iam_role_policy.this[k].role] } == { for k, e in { ops_plan = "ops-plan", ops_apply = "ops-apply", ops_verify = "ops-verify" } : k => [k, "tabp-dev-ci-${e}"] }
    error_message = "ops-migrate の inline policy の名前か付与先の role が、同じ役割の ops_{plan,apply,verify} と tabp-dev-ci-ops-{plan,apply,verify} になっていません。"
  }
}

run "ops_policies_with_ledger_key" {
  command = plan

  assert {
    condition = jsondecode(aws_iam_role_policy.this["ops_plan"].policy).Statement == concat([
      { Sid = "WriteManifest", Effect = "Allow", Action = "s3:PutObject", Resource = "${var.ledger_bucket}/dev/$${aws:userid}/manifest.json" },
      {
        Sid       = "UseLedgerKey"
        Effect    = "Allow"
        Action    = "kms:GenerateDataKey"
        Resource  = var.ledger_key
        Condition = { StringEquals = { "kms:ViaService" = "s3.ap-northeast-1.amazonaws.com" }, StringLike = { "kms:EncryptionContext:aws:s3:arn" = "${var.ledger_bucket}/dev/*/manifest.json" } }
      },
      ], var.target_reads, [{
        Sid       = "DenyOpsOutsideRegions"
        Effect    = "Deny"
        Action    = ["kms:DescribeKey", "kms:GenerateDataKey", "s3:PutObject", "sns:GetTopicAttributes"]
        Resource  = "*"
        Condition = { StringNotEquals = { "aws:RequestedRegion" = var.aws_default_regions } }
    }])
    error_message = "ops-plan の role の文が、manifest の書き込み・その暗号化のデータ鍵の生成・読み取りの2文・region の Deny になっていません。"
  }

  assert {
    condition = jsondecode(aws_iam_role_policy.this["ops_apply"].policy).Statement == concat([
      { Sid = "WriteRecords", Effect = "Allow", Action = "s3:PutObject", Resource = "${var.ledger_bucket}/dev/*" },
      { Sid = "ReadRecords", Effect = "Allow", Action = "s3:GetObjectVersion", Resource = "${var.ledger_bucket}/dev/*" },
      { Sid = "ListRecordVersions", Effect = "Allow", Action = "s3:ListBucketVersions", Resource = var.ledger_bucket, Condition = { StringLike = { "s3:prefix" = "dev/*" } } },
      {
        Sid       = "UseLedgerKey"
        Effect    = "Allow"
        Action    = ["kms:Decrypt", "kms:GenerateDataKey"]
        Resource  = var.ledger_key
        Condition = { StringEquals = { "kms:ViaService" = "s3.ap-northeast-1.amazonaws.com" }, StringLike = { "kms:EncryptionContext:aws:s3:arn" = "${var.ledger_bucket}/dev/*" } }
      },
      ], var.target_reads, [{
        Sid       = "DenyOpsOutsideRegions"
        Effect    = "Deny"
        Action    = ["kms:Decrypt", "kms:DescribeKey", "kms:GenerateDataKey", "s3:GetObjectVersion", "s3:ListBucketVersions", "s3:PutObject", "sns:GetTopicAttributes"]
        Resource  = "*"
        Condition = { StringNotEquals = { "aws:RequestedRegion" = var.aws_default_regions } }
    }])
    error_message = "ops-apply の role の文が、自分の env の記録の書き込みと版での読み取りと一覧・記録の鍵の生成と復号・読み取りの2文・region の Deny になっていません。"
  }

  assert {
    condition = jsondecode(aws_iam_role_policy.this["ops_verify"].policy).Statement == [
      { Sid = "ReadRecords", Effect = "Allow", Action = "s3:GetObjectVersion", Resource = "${var.ledger_bucket}/dev/*" },
      { Sid = "ListRecordVersions", Effect = "Allow", Action = "s3:ListBucketVersions", Resource = var.ledger_bucket, Condition = { StringLike = { "s3:prefix" = "dev/*" } } },
      {
        Sid       = "DecryptLedger"
        Effect    = "Allow"
        Action    = "kms:Decrypt"
        Resource  = var.ledger_key
        Condition = { StringEquals = { "kms:ViaService" = "s3.ap-northeast-1.amazonaws.com" }, StringLike = { "kms:EncryptionContext:aws:s3:arn" = "${var.ledger_bucket}/dev/*" } }
      },
      { Sid = "LookupTrailEvents", Effect = "Allow", Action = "cloudtrail:LookupEvents", Resource = "*" },
      {
        Sid       = "DenyOpsOutsideRegions"
        Effect    = "Deny"
        Action    = ["cloudtrail:LookupEvents", "kms:Decrypt", "s3:GetObjectVersion", "s3:ListBucketVersions"]
        Resource  = "*"
        Condition = { StringNotEquals = { "aws:RequestedRegion" = var.aws_default_regions } }
      },
    ]
    error_message = "ops-verify の role の文が、自分の env の記録の版での読み取りと一覧・記録の鍵の復号・LookupEvents・region の Deny になっていません。"
  }

  # identity root が記録の鍵を alias から解決するための `DescribeKey`（決定27）。
  assert {
    condition = [for s in jsondecode(aws_iam_policy.manage.policy).Statement : s if s.Sid == "DescribeOpsLedgerKey"] == [{
      Sid       = "DescribeOpsLedgerKey"
      Effect    = "Allow"
      Action    = "kms:DescribeKey"
      Resource  = "arn:aws:kms:ap-northeast-1:333333333333:key/*"
      Condition = { StringEquals = { "kms:RequestAlias" = "alias/tabp-log-archive-ops-ledger" } }
      }] && [for s in jsondecode(aws_iam_policy.workload_read_2.policy).Statement : s.Condition if s.Sid == "DescribeLogArchiveKeys"] == [
      { StringEquals = { "kms:RequestAlias" = ["alias/tabp-log-archive-audit", "alias/tabp-log-archive-ops-ledger"] } },
    ]
    error_message = "apply-identity の manage か plan の workload-read-2 に、記録の鍵の alias に限った log-archive の鍵の DescribeKey がありません。"
  }

  assert {
    condition = alltrue([for k in ["ops_plan", "ops_apply", "ops_verify"] : alltrue([
      for st in jsondecode(aws_iam_role_policy.this[k].policy).Statement : st.Effect == "Deny" || alltrue([
        for a in flatten([st.Action]) : contains(["s3:PutObject", "s3:GetObjectVersion", "s3:ListBucketVersions", "kms:GenerateDataKey", "kms:Decrypt", "kms:DescribeKey", "sns:GetTopicAttributes", "cloudtrail:LookupEvents"], a)
      ])
    ])])
    error_message = "ops-migrate の role に、記録の読み書き・記録の鍵の生成と復号・読み取りの2つ・LookupEvents のほかの Action があります。"
  }
}

# 段1では記録の書き込みが `AccessDenied` で止まる。
run "ops_policies_without_ledger_key" {
  command = plan

  variables {
    ops_ledger_key_arn = null
  }

  assert {
    condition = { for k in ["ops_plan", "ops_apply", "ops_verify"] : k => jsondecode(aws_iam_role_policy.this[k].policy).Statement } == {
      ops_plan = concat([
        { Sid = "WriteManifest", Effect = "Allow", Action = "s3:PutObject", Resource = "${var.ledger_bucket}/dev/$${aws:userid}/manifest.json" },
        ], var.target_reads, [{
          Sid       = "DenyOpsOutsideRegions", Effect = "Deny", Action = ["kms:DescribeKey", "s3:PutObject", "sns:GetTopicAttributes"], Resource = "*"
          Condition = { StringNotEquals = { "aws:RequestedRegion" = var.aws_default_regions } }
      }])
      ops_apply = concat([
        { Sid = "WriteRecords", Effect = "Allow", Action = "s3:PutObject", Resource = "${var.ledger_bucket}/dev/*" },
        { Sid = "ReadRecords", Effect = "Allow", Action = "s3:GetObjectVersion", Resource = "${var.ledger_bucket}/dev/*" },
        { Sid = "ListRecordVersions", Effect = "Allow", Action = "s3:ListBucketVersions", Resource = var.ledger_bucket, Condition = { StringLike = { "s3:prefix" = "dev/*" } } },
        ], var.target_reads, [{
          Sid       = "DenyOpsOutsideRegions", Effect = "Deny", Action = ["kms:DescribeKey", "s3:GetObjectVersion", "s3:ListBucketVersions", "s3:PutObject", "sns:GetTopicAttributes"], Resource = "*"
          Condition = { StringNotEquals = { "aws:RequestedRegion" = var.aws_default_regions } }
      }])
      ops_verify = [
        { Sid = "ReadRecords", Effect = "Allow", Action = "s3:GetObjectVersion", Resource = "${var.ledger_bucket}/dev/*" },
        { Sid = "ListRecordVersions", Effect = "Allow", Action = "s3:ListBucketVersions", Resource = var.ledger_bucket, Condition = { StringLike = { "s3:prefix" = "dev/*" } } },
        { Sid = "LookupTrailEvents", Effect = "Allow", Action = "cloudtrail:LookupEvents", Resource = "*" },
        {
          Sid       = "DenyOpsOutsideRegions", Effect = "Deny", Action = ["cloudtrail:LookupEvents", "s3:GetObjectVersion", "s3:ListBucketVersions"], Resource = "*"
          Condition = { StringNotEquals = { "aws:RequestedRegion" = var.aws_default_regions } }
        },
      ]
    }
    error_message = "段1 の ops-migrate の role の文が、段2 の文から記録の鍵の文を除き、region の Deny の Action をそれに合わせたものになっていません。"
  }

  assert {
    condition     = length([for s in jsondecode(aws_iam_policy.manage.policy).Statement : s if s.Sid == "DescribeOpsLedgerKey"]) == 1
    error_message = "段1 の apply-identity に、記録の鍵の DescribeKey がありません。段2 の data source の読みより前に要ります。"
  }
}

# 移行が消す Topic は、ops-apply の role だけに、自分のアカウントの provider の region の完全な ARN で置く（決定27 の書き込みの操作）。
run "ops_apply_deletes_migration_topics" {
  command = plan

  variables {
    ops_topic_deletions = ["tabp-dev-ops-accept", "tabp-dev-ops_b"]
  }

  assert {
    condition = [for s in jsondecode(aws_iam_role_policy.this["ops_apply"].policy).Statement : s if s.Sid == "DeleteMigrationTopics"] == [{
      Sid      = "DeleteMigrationTopics"
      Effect   = "Allow"
      Action   = "sns:DeleteTopic"
      Resource = ["arn:aws:sns:ap-northeast-1:123456789012:tabp-dev-ops-accept", "arn:aws:sns:ap-northeast-1:123456789012:tabp-dev-ops_b"]
    }]
    error_message = "ops-apply の role に、渡した Topic の完全な ARN だけへの sns:DeleteTopic の文がありません。"
  }

  assert {
    condition     = contains(one([for s in jsondecode(aws_iam_role_policy.this["ops_apply"].policy).Statement : s.Action if s.Sid == "DenyOpsOutsideRegions"]), "sns:DeleteTopic")
    error_message = "ops-apply の role の region の Deny が、sns:DeleteTopic を拒みません。"
  }

  assert {
    condition     = alltrue([for k in ["ops_plan", "ops_verify"] : !strcontains(aws_iam_role_policy.this[k].policy, "sns:DeleteTopic")])
    error_message = "ops-plan か ops-verify に sns:DeleteTopic があります。書き込みの操作は ops-apply だけに置きます。"
  }
}

run "ops_apply_without_migration_topics" {
  command = plan

  assert {
    condition     = alltrue([for k in ["ops_plan", "ops_apply", "ops_verify"] : !strcontains(aws_iam_role_policy.this[k].policy, "sns:DeleteTopic")])
    error_message = "ops_topic_deletions が空なのに、ops-migrate の role に sns:DeleteTopic があります。"
  }
}

run "rejects_migration_topic_with_wildcard" {
  command = plan

  variables {
    ops_topic_deletions = ["tabp-dev-*"]
  }

  expect_failures = [var.ops_topic_deletions]
}

run "rejects_migration_topic_as_arn" {
  command = plan

  variables {
    ops_topic_deletions = ["arn:aws:sns:ap-northeast-1:123456789012:tabp-dev-ops-accept"]
  }

  expect_failures = [var.ops_topic_deletions]
}

run "rejects_migration_topic_of_other_env" {
  command = plan

  variables {
    ops_topic_deletions = ["tabp-stg-ops-accept"]
  }

  expect_failures = [aws_iam_role_policy.this]
}

run "rejects_migration_topic_without_suffix" {
  command = plan

  variables {
    ops_topic_deletions = ["tabp-dev-"]
  }

  expect_failures = [aws_iam_role_policy.this]
}

run "rejects_migration_topic_under_managed_topic" {
  command = plan

  variables {
    ops_topic_deletions = ["tabp-dev-ops-notification-us-east-1"]
  }

  expect_failures = [aws_iam_role_policy.this]
}

run "rejects_migration_topic_prefixing_managed_topic" {
  command = plan

  variables {
    ops_topic_deletions = ["tabp-dev-ops"]
  }

  expect_failures = [aws_iam_role_policy.this]
}

run "rejects_migration_topic_extending_managed_topic" {
  command = plan

  variables {
    ops_topic_deletions = ["tabp-dev-ops-notificationx"]
  }

  expect_failures = [aws_iam_role_policy.this]
}

run "accepts_migration_topic_near_managed_topic" {
  command = plan

  variables {
    ops_topic_deletions = ["tabp-dev-ops-notif-x"]
  }

  assert {
    condition     = one([for s in jsondecode(aws_iam_role_policy.this["ops_apply"].policy).Statement : s.Resource if s.Sid == "DeleteMigrationTopics"]) == ["arn:aws:sns:ap-northeast-1:123456789012:tabp-dev-ops-notif-x"]
    error_message = "Terraform が置く Topic と前方一致しない名前が、Topic の削除の文に入りません。"
  }
}

run "rejects_duplicate_migration_topics" {
  command = plan

  variables {
    ops_topic_deletions = ["tabp-dev-ops-accept", "tabp-dev-ops-accept"]
  }

  expect_failures = [var.ops_topic_deletions]
}

run "accepts_10_migration_topics_of_256_chars" {
  command = plan

  variables {
    ops_topic_deletions = [for i in range(10) : format("tabp-dev-%0247d", i)]
  }

  assert {
    condition     = length(one([for s in jsondecode(aws_iam_role_policy.this["ops_apply"].policy).Statement : s.Resource if s.Sid == "DeleteMigrationTopics"])) == 10
    error_message = "256文字の名前の10件の Topic が、ops-apply の Topic の削除の文に入りません。"
  }
}

run "rejects_too_many_migration_topics" {
  command = plan

  variables {
    ops_topic_deletions = [for i in range(11) : "tabp-dev-ops-${i}"]
  }

  expect_failures = [var.ops_topic_deletions]
}

run "rejects_too_long_migration_topic" {
  command = plan

  variables {
    ops_topic_deletions = ["tabp-dev-${join("", [for i in range(248) : "a"])}"]
  }

  expect_failures = [var.ops_topic_deletions]
}

# log-archive は記録の Bucket と鍵を持つ。鍵は Key Policy が role を名指すので、IAM の鍵の文を置かない（repository-wide/ADR-0301 決定12）。
run "ops_policies_in_log_archive" {
  command = plan

  variables {
    name_prefix             = "tabp-log-archive"
    env                     = "log-archive"
    log_archive_account_id  = null
    ops_ledger_key_arn      = null
    audit_evidence_sources  = { config_account_ids = ["111111111111"], guardduty_finding_account_ids = ["111111111111"] }
    state_bucket_arn        = "arn:aws:s3:::tabp-log-archive-tfstate-123456789012-ap-northeast-1-an"
    plan_output_bucket_arn  = "arn:aws:s3:::tabp-log-archive-tfplan-123456789012-ap-northeast-1-an"
    apply_output_bucket_arn = "arn:aws:s3:::tabp-log-archive-tfapply-123456789012-ap-northeast-1-an"
  }

  assert {
    condition = alltrue([for k in ["ops_plan", "ops_apply", "ops_verify"] : alltrue([
      for st in jsondecode(aws_iam_role_policy.this[k].policy).Statement : !anytrue([for a in flatten([st.Action]) : contains(["kms:GenerateDataKey", "kms:Decrypt"], a)])
    ])])
    error_message = "log-archive の ops-migrate の role に、IAM の記録の鍵の文があります。"
  }

  assert {
    condition     = one([for st in jsondecode(aws_iam_role_policy.this["ops_apply"].policy).Statement : st.Resource if st.Sid == "WriteRecords"]) == "arn:aws:s3:::tabp-log-archive-ops-ledger-123456789012-ap-northeast-1-an/log-archive/*"
    error_message = "log-archive の ops-apply の role の記録の Bucket が、自分のアカウントの Bucket の log-archive の接頭辞になっていません。"
  }

  assert {
    condition     = !strcontains(aws_iam_policy.manage.policy, "DescribeOpsLedgerKey")
    error_message = "log-archive の apply-identity に、記録の鍵の DescribeKey があります（log-archive の identity root は記録の鍵を引きません）。"
  }
}

# 管理アカウントの初回ブートストラップでは、記録先アカウント ID を渡さない（決定27）。
run "ops_policies_without_log_archive" {
  command = plan

  variables {
    log_archive_account_id = null
    ops_ledger_key_arn     = null
  }

  assert {
    condition = { for k in ["ops_plan", "ops_apply", "ops_verify"] : k => jsondecode(aws_iam_role_policy.this[k].policy).Statement } == {
      ops_plan = concat(var.target_reads, [{
        Sid       = "DenyOpsOutsideRegions", Effect = "Deny", Action = ["kms:DescribeKey", "sns:GetTopicAttributes"], Resource = "*"
        Condition = { StringNotEquals = { "aws:RequestedRegion" = var.aws_default_regions } }
      }])
      ops_apply = concat(var.target_reads, [{
        Sid       = "DenyOpsOutsideRegions", Effect = "Deny", Action = ["kms:DescribeKey", "sns:GetTopicAttributes"], Resource = "*"
        Condition = { StringNotEquals = { "aws:RequestedRegion" = var.aws_default_regions } }
      }])
      ops_verify = [
        { Sid = "LookupTrailEvents", Effect = "Allow", Action = "cloudtrail:LookupEvents", Resource = "*" },
        {
          Sid       = "DenyOpsOutsideRegions", Effect = "Deny", Action = ["cloudtrail:LookupEvents"], Resource = "*"
          Condition = { StringNotEquals = { "aws:RequestedRegion" = var.aws_default_regions } }
        },
      ]
    }
    error_message = "log_archive_account_id が null のとき、ops-migrate の role に記録の文があるか、読み取りか region の Deny が欠けています。"
  }

  assert {
    condition     = !strcontains(aws_iam_policy.manage.policy, "DescribeOpsLedgerKey") && !strcontains(aws_iam_policy.workload_read_2.policy, "DescribeLogArchiveKeys")
    error_message = "log_archive_account_id が null のとき、記録の鍵の DescribeKey があります。"
  }
}

run "ops_policies_in_us_east_1" {
  command = plan

  variables {
    state_key_arn      = "arn:aws:kms:us-east-1:123456789012:key/1234abcd-12ab-34cd-56ef-1234567890ab"
    output_key_arn     = "arn:aws:kms:us-east-1:123456789012:key/5678abcd-12ab-34cd-56ef-1234567890ab"
    ops_ledger_key_arn = "arn:aws:kms:us-east-1:333333333333:key/9999abcd-12ab-34cd-56ef-1234567890ab"
  }

  override_data {
    target = data.aws_region.current
    values = { region = "us-east-1" }
  }

  assert {
    condition = (
      one([for st in jsondecode(aws_iam_role_policy.this["ops_apply"].policy).Statement : st.Condition.StringEquals["kms:ViaService"] if st.Sid == "UseLedgerKey"]) == "s3.us-east-1.amazonaws.com" &&
      one([for st in jsondecode(aws_iam_role_policy.this["ops_apply"].policy).Statement : st.Resource if st.Sid == "WriteRecords"]) == "arn:aws:s3:::tabp-log-archive-ops-ledger-333333333333-us-east-1-an/dev/*" &&
      one([for st in jsondecode(aws_iam_role_policy.this["ops_plan"].policy).Statement : st.Resource if st.Sid == "ReadTargetKeys"]) == ["arn:aws:kms:us-east-1:123456789012:key/*"] &&
      one([for st in jsondecode(aws_iam_role_policy.this["ops_verify"].policy).Statement : st.Condition.StringNotEquals["aws:RequestedRegion"] if st.Sid == "DenyOpsOutsideRegions"]) == var.aws_default_regions
    )
    error_message = "us-east-1 の provider で、記録の鍵の ViaService・記録の Bucket・読み取りの region・region の Deny の集合が us-east-1 の1つから組まれていません。"
  }
}

run "ops_policies_in_aws_cn" {
  command = plan

  variables {
    state_bucket_arn        = "arn:aws-cn:s3:::tabp-dev-tfstate-123456789012-cn-north-1-an"
    state_key_arn           = "arn:aws-cn:kms:cn-north-1:123456789012:key/1234abcd-12ab-34cd-56ef-1234567890ab"
    output_key_arn          = "arn:aws-cn:kms:cn-north-1:123456789012:key/5678abcd-12ab-34cd-56ef-1234567890ab"
    plan_output_bucket_arn  = "arn:aws-cn:s3:::tabp-dev-tfplan-123456789012-cn-north-1-an"
    apply_output_bucket_arn = "arn:aws-cn:s3:::tabp-dev-tfapply-123456789012-cn-north-1-an"
    break_glass_arns        = ["arn:aws-cn:iam::123456789012:role/break-glass/tabp-break-glass"]
    ops_ledger_key_arn      = "arn:aws-cn:kms:cn-north-1:333333333333:key/9999abcd-12ab-34cd-56ef-1234567890ab"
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
    condition = (
      alltrue([for k in ["ops_plan", "ops_apply", "ops_verify"] : one([for st in jsondecode(aws_iam_role_policy.this[k].policy).Statement : st.Condition.StringNotEquals["aws:RequestedRegion"] if st.Sid == "DenyOpsOutsideRegions"]) == ["cn-north-1"]]) &&
      one([for st in jsondecode(aws_iam_role_policy.this["ops_plan"].policy).Statement : st.Resource if st.Sid == "ReadTargetTopics"]) == ["arn:aws-cn:sns:cn-north-1:123456789012:tabp-dev-*"] &&
      one([for st in jsondecode(aws_iam_role_policy.this["ops_verify"].policy).Statement : st.Resource if st.Sid == "ReadRecords"]) == "arn:aws-cn:s3:::tabp-log-archive-ops-ledger-333333333333-cn-north-1-an/dev/*"
    )
    error_message = "aws-cn の provider で、region の Deny が provider の region だけを許していないか、ARN が aws-cn の partition で組まれていません。"
  }
}

run "rejects_ledger_key_of_other_account" {
  command = plan

  variables {
    ops_ledger_key_arn = "arn:aws:kms:ap-northeast-1:444444444444:key/9999abcd-12ab-34cd-56ef-1234567890ab"
  }

  expect_failures = [aws_iam_role_policy.this]
}

run "rejects_ledger_key_of_other_region" {
  command = plan

  variables {
    ops_ledger_key_arn = "arn:aws:kms:us-west-2:333333333333:key/9999abcd-12ab-34cd-56ef-1234567890ab"
  }

  expect_failures = [aws_iam_role_policy.this]
}

run "rejects_ledger_key_alias" {
  command = plan

  variables {
    ops_ledger_key_arn = "arn:aws:kms:ap-northeast-1:333333333333:alias/tabp-log-archive-ops-ledger"
  }

  expect_failures = [aws_iam_role_policy.this]
}

run "rejects_ledger_key_without_log_archive" {
  command = plan

  variables {
    log_archive_account_id = null
  }

  expect_failures = [aws_iam_role_policy.this]
}

run "rejects_ledger_key_in_log_archive" {
  command = plan

  variables {
    name_prefix            = "tabp-log-archive"
    env                    = "log-archive"
    audit_evidence_sources = { config_account_ids = ["111111111111"], guardduty_finding_account_ids = ["111111111111"] }
    log_archive_account_id = null
    ops_ledger_key_arn     = "arn:aws:kms:ap-northeast-1:123456789012:key/9999abcd-12ab-34cd-56ef-1234567890ab"
  }

  expect_failures = [aws_iam_role_policy.this]
}

run "rejects_ledger_key_in_log_archive_with_matching_account" {
  command = plan

  variables {
    name_prefix            = "tabp-log-archive"
    env                    = "log-archive"
    audit_evidence_sources = { config_account_ids = ["111111111111"], guardduty_finding_account_ids = ["111111111111"] }
    log_archive_account_id = "333333333333"
    ops_ledger_key_arn     = "arn:aws:kms:ap-northeast-1:333333333333:key/9999abcd-12ab-34cd-56ef-1234567890ab"
  }

  expect_failures = [aws_iam_role_policy.this]
}

# project、partition、リージョンの長さが境界になる入力を組み合わせ、記録鍵を使う段2で測る。
run "ops_policy_length" {
  command = apply

  variables {
    name_prefix             = "abcdefghijklmnopqrstuvwxyz0123456-sandbox"
    env                     = "sandbox"
    state_bucket_arn        = format("arn:aws-us-gov:s3:::%063d", 1)
    state_key_arn           = "arn:aws-us-gov:kms:us-isof-south-1:123456789012:key/1234abcd-12ab-34cd-56ef-1234567890ab"
    output_key_arn          = "arn:aws-us-gov:kms:us-isof-south-1:123456789012:key/5678abcd-12ab-34cd-56ef-1234567890ab"
    plan_output_bucket_arn  = format("arn:aws-us-gov:s3:::%063d", 2)
    apply_output_bucket_arn = format("arn:aws-us-gov:s3:::%063d", 3)
    break_glass_arns        = [for i in range(4) : format("arn:aws-us-gov:iam::123456789012:group/break-glass/%0128d", i)]
    log_archive_account_id  = "210987654321"
    ops_ledger_key_arn      = "arn:aws-us-gov:kms:us-isof-south-1:210987654321:key/1234abcd-12ab-34cd-56ef-1234567890ab"
    # 名前は `<name_prefix>-` と合わせて256文字で、10件。
    ops_topic_deletions = [for i in range(10) : format("abcdefghijklmnopqrstuvwxyz0123456-sandbox-%0214d", i)]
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
    condition     = alltrue([for k in ["ops_plan", "ops_apply", "ops_verify"] : length(aws_iam_role.this[k].name) <= 64 && length(aws_iam_role_policy.this[k].policy) <= 9216 && strcontains(aws_iam_role_policy.this[k].policy, var.ops_ledger_key_arn)]) && strcontains(aws_iam_role_policy.this["ops_apply"].policy, "DeleteMigrationTopics")
    error_message = "境界の入力で、ops-migrate の role の名前が 64 文字か、inline policy が 9,216 文字（決定21 の 90%）を超えるか、記録の鍵の文か Topic の削除の文がありません: ${join(", ", [for k in ["ops_plan", "ops_apply", "ops_verify"] : "${k}=${length(aws_iam_role_policy.this[k].policy)}"])}"
  }
  # 削除の文の ARN も、上書きした partition・region と自分のアカウントから組む（aws と provider の region に固定しない）。
  assert {
    condition     = [for st in jsondecode(aws_iam_role_policy.this["ops_apply"].policy).Statement : st.Resource if try(st.Sid, "") == "DeleteMigrationTopics"] == [[for n in var.ops_topic_deletions : "arn:aws-us-gov:sns:us-isof-south-1:123456789012:${n}"]]
    error_message = "境界の入力で、Topic の削除の文の Resource が、上書きした partition・region・アカウントと入力の名前から組んだ10件の完全な ARN ではありません。"
  }
}
