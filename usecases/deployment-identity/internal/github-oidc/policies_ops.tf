# ops-migrate の3つの role（deployment-identity/ADR-0201 決定27、repository-wide/ADR-0606 決定12・17）。列挙は Provider では
# なく、ops-migrate が送る API から導く。記録は log-archive の ops-ledger の Bucket に置き、各 role は自分の env の key の
# 接頭辞（`<env>/`）の下だけを扱う。権限の全体を inline policy に置き、managed policy を付けない（決定21）。
locals {
  # 記録を置くアカウント。log-archive では自分のアカウント、ほかの env では入力で、null なら記録の文を置かない。
  ops_ledger_account_id = local.object_lock_configurable ? data.aws_caller_identity.current.account_id : var.log_archive_account_id
  ops_ledger_bucket_arn = one([for id in compact([local.ops_ledger_account_id]) : "arn:${data.aws_partition.current.partition}:s3:::${local.project}-log-archive-ops-ledger-${id}-${data.aws_region.current.region}-an"])
  ops_ledger_alias_name = "alias/${local.project}-log-archive-ops-ledger"
  ops_records_arn       = "${coalesce(local.ops_ledger_bucket_arn, "-")}/${var.env}/*"
  ops_manifest_arn      = "${coalesce(local.ops_ledger_bucket_arn, "-")}/${var.env}/*/manifest.json"
  # log-archive の role は Key Policy が名指すので、IAM の鍵の文を置かない（repository-wide/ADR-0301 決定12）。
  ops_ledger_key = !local.object_lock_configurable && var.ops_ledger_key_arn != null

  # S3 を経た、自分の env の接頭辞の object の暗号化に限る。Bucket Key を使わないので、暗号化コンテキストは object の ARN。
  ops_ledger_key_condition = {
    for k, arn in { plan = local.ops_manifest_arn, apply = local.ops_records_arn } : k => {
      StringEquals       = { "kms:ViaService" = "s3.${data.aws_region.current.region}.amazonaws.com" }
      StringLike         = { "kms:EncryptionContext:aws:s3:arn" = arn }
    }
  }

  # 型付きの操作の読み取りの対象（ADR-0606 決定3）。宣言の外の資源なので名前で限れず、workload の構成物を置く region の、鍵は
  # workload の鍵の属性の条件の key/*、Topic は env の接頭辞の pattern に限る（Topic の型は tag のほかの条件キーを持たない。例外表の OM1）。
  ops_read_statements = [
    { Sid = "ReadTargetKeys", Effect = "Allow", Action = "kms:DescribeKey", Resource = local.workload_key_arns, Condition = local.workload_key_conditions },
    { Sid = "ReadTargetTopics", Effect = "Allow", Action = "sns:GetTopicAttributes", Resource = [for x in local.workload_arn_suffixes : "arn:${data.aws_partition.current.partition}:sns:${x}:${var.name_prefix}-*"] },
  ]
  ops_list_records_statement = {
    Sid       = "ListRecordVersions"
    Effect    = "Allow"
    Action    = "s3:ListBucketVersions"
    Resource  = coalesce(local.ops_ledger_bucket_arn, "-")
    Condition = { StringLike = { "s3:prefix" = "${var.env}/*" } }
  }

  ops_allow_statements = {
    ops_plan = concat(
      [for s in [{ Sid = "WriteManifest", Effect = "Allow", Action = "s3:PutObject", Resource = local.ops_manifest_arn }] : s if local.ops_ledger_bucket_arn != null],
      [for s in [{ Sid = "UseLedgerKey", Effect = "Allow", Action = "kms:GenerateDataKey", Resource = var.ops_ledger_key_arn, Condition = local.ops_ledger_key_condition.plan }] : s if local.ops_ledger_key],
      local.ops_read_statements,
    )
    ops_apply = concat(
      [for s in [
        { Sid = "WriteRecords", Effect = "Allow", Action = "s3:PutObject", Resource = local.ops_records_arn },
        { Sid = "ReadRecords", Effect = "Allow", Action = "s3:GetObjectVersion", Resource = local.ops_records_arn },
        local.ops_list_records_statement,
      ] : s if local.ops_ledger_bucket_arn != null],
      [for s in [{ Sid = "UseLedgerKey", Effect = "Allow", Action = ["kms:Decrypt", "kms:GenerateDataKey"], Resource = var.ops_ledger_key_arn, Condition = local.ops_ledger_key_condition.apply }] : s if local.ops_ledger_key],
      local.ops_read_statements,
    )
    ops_verify = concat(
      [for s in [
        { Sid = "ReadRecords", Effect = "Allow", Action = "s3:GetObjectVersion", Resource = local.ops_records_arn },
        local.ops_list_records_statement,
      ] : s if local.ops_ledger_bucket_arn != null],
      [for s in [{ Sid = "DecryptLedger", Effect = "Allow", Action = "kms:Decrypt", Resource = var.ops_ledger_key_arn, Condition = local.ops_ledger_key_condition.apply }] : s if local.ops_ledger_key],
      # LookupEvents は resource-level 権限を持たない（Service Authorization Reference）。
      [{ Sid = "LookupTrailEvents", Effect = "Allow", Action = "cloudtrail:LookupEvents", Resource = "*" }],
    )
  }

  # manifest のリージョンの集合（照合で CloudTrail を引くリージョン）に置けるのは、repository-wide/ADR-0209 の集合に限る。集合を
  # 持たない partition では provider の region に限る。その外の要求を、Allow の Action のすべてについて拒む。
  ops_regions = local.baseline_supported ? local.baseline_regions : [data.aws_region.current.region]
  ops_statements = { for k, allow in local.ops_allow_statements : k => concat(allow, [{
    Sid       = "DenyOpsOutsideRegions"
    Effect    = "Deny"
    Action    = sort(distinct(flatten([for s in allow : s.Action])))
    Resource  = "*"
    Condition = { StringNotEquals = { "aws:RequestedRegion" = local.ops_regions } }
  }]) }

  # identity root の plan と refresh が、記録の鍵の ARN を alias の ARN から引く（決定27）。log-archive の鍵の ID は入力に
  # 持たないので、要求の alias の名前で限る（決定17 の DescribeLogArchiveKeys と同じ形）。
  ops_ledger_describe_statements = [for id in compact([var.log_archive_account_id]) : {
    Sid       = "DescribeOpsLedgerKey"
    Effect    = "Allow"
    Action    = "kms:DescribeKey"
    Resource  = "arn:${data.aws_partition.current.partition}:kms:${data.aws_region.current.region}:${id}:key/*"
    Condition = { StringEquals = { "kms:RequestAlias" = local.ops_ledger_alias_name } }
  } if !local.object_lock_configurable]

  # log-archive の apply の role が ops-ledger（記録の Bucket・2本の鍵の alias・アクセスログ）を作り設定する（決定17・27）。鍵の作成と
  # Key Policy と rotation は workload の鍵の文が、Log Group と配送は storage の文が、名前の一覧で持つ。Bucket の削除と、保持を
  # 外す s3:BypassGovernanceRetention は与えない。
  ops_ledger_name       = "${var.name_prefix}-ops-ledger"
  ops_ledger_access_log = "${local.ops_ledger_name}-access-log"
  ops_ledger_manage_statements = [for st in [
    {
      Sid       = "CreateOpsLedgerBucket"
      Effect    = "Allow"
      Action    = "s3:CreateBucket"
      Resource  = local.ops_ledger_bucket_arn
      Condition = { StringEquals = { "s3:x-amz-bucket-namespace" = "account-regional" } }
    },
    # Object Lock を有効にした CreateBucket は s3:PutBucketObjectLockConfiguration も要する。s3:AllowVendedLogDeliveryForResource は、
    # Bucket を配送元にする logs:PutDeliverySource が要する。
    { Sid = "ConfigureOpsLedgerBucket", Effect = "Allow", Action = sort(concat(local.bucket_configure_actions, ["s3:AllowVendedLogDeliveryForResource", "s3:PutBucketObjectLockConfiguration", "s3:PutLifecycleConfiguration"])), Resource = local.ops_ledger_bucket_arn },
    {
      Sid      = "ManageOpsLedgerKeyAliases"
      Effect   = "Allow"
      Action   = ["kms:CreateAlias", "kms:DeleteAlias", "kms:UpdateAlias"]
      Resource = [for n in [local.ops_ledger_name, local.ops_ledger_access_log] : "arn:${data.aws_partition.current.partition}:kms:${local.regional_arn_suffix}:alias/${n}"]
    },
  ] : st if local.object_lock_configurable]
  ops_ledger_read_statements = [for st in [
    { Sid = "ReadOpsLedgerBucket", Effect = "Allow", Action = sort(concat(local.bucket_read_actions, ["s3:ListBucket"])), Resource = local.ops_ledger_bucket_arn },
  ] : st if local.object_lock_configurable]
}
