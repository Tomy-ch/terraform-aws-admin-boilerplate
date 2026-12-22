# kics-scan disable=e592a0c5-5bdb-414c-9066-5dba7cdea370,4bc4dd4c-7d8d-405e-a0fb-57fa4c31b4d9
# e592a0c5（IAM Access Analyzer）: KICS はファイルごとに analyzer の宣言を求める。analyzer はアカウント単位の統制で account-baseline が持つ（usecases/account-baseline/README.md）。撤回: KICS がファイルの外の宣言を数えるようになったとき。
# 4bc4dd4c（HTTP の要求を受ける）: 書き手と読み手の文を env ごとに組むので、Statement を concat で書き、KICS が TLS の Deny を読めない。Deny の在ることは tests/policy.tftest.hcl の statements の run が見る。撤回: KICS が concat を評価するようになったとき。

locals {
  objects     = "${local.bucket_arn}/*"
  writer_arns = sort(distinct([for p in local.writer_pairs : p.arn]))
  sid_of      = { for e in keys(var.writers) : e => join("", [for w in split("-", e) : title(w)]) }

  # ops-ledger/ADR-0102。拒否はすべての主体に掛かり、許可の文より先に評価の結果を決める。
  deny_statements = [
    {
      Sid       = "DenyInsecureTransport"
      Effect    = "Deny"
      Principal = "*"
      Action    = "s3:*"
      Resource  = [local.bucket_arn, local.objects]
      Condition = { Bool = { "aws:SecureTransport" = "false" } }
    },
    # 記録は書き直さない。key が在れば 412 で失敗する条件付きの書き込みだけを受ける（repository-wide/ADR-0606 決定16）。
    {
      Sid       = "DenyUnconditionalPut"
      Effect    = "Deny"
      Principal = "*"
      Action    = "s3:PutObject"
      Resource  = local.objects
      Condition = { Null = { "s3:if-none-match" = "true" } }
    },
    {
      Sid       = "DenyObjectWriteByNonWriter"
      Effect    = "Deny"
      Principal = "*"
      Action    = "s3:PutObject"
      Resource  = local.objects
      Condition = { ArnNotEquals = { "aws:PrincipalArn" = local.writer_arns } }
    },
    {
      Sid       = "DenyObjectDeletion"
      Effect    = "Deny"
      Principal = "*"
      Action    = ["s3:DeleteObject", "s3:DeleteObjectVersion"]
      Resource  = local.objects
    },
    {
      Sid       = "DenyRetentionAndHold"
      Effect    = "Deny"
      Principal = "*"
      Action    = ["s3:PutObjectRetention", "s3:PutObjectLegalHold", "s3:BypassGovernanceRetention"]
      Resource  = local.objects
    },
    # header を省いた書き込みが既定の保持の値で条件キーを持つかは公式に記載が無いので、キーの有無でなく値で拒む（ops-ledger/ADR-0102 決定1）。
    # 否定の演算子は条件キーが無い要求で真になるので、Null で値が在ることを確かめてから比べる。
    {
      Sid       = "DenyOtherLockModeOnWrite"
      Effect    = "Deny"
      Principal = "*"
      Action    = "s3:PutObject"
      Resource  = local.objects
      Condition = {
        Null            = { "s3:object-lock-mode" = "false" }
        StringNotEquals = { "s3:object-lock-mode" = var.retention.mode }
      }
    },
    {
      Sid       = "DenyShortRetentionOnWrite"
      Effect    = "Deny"
      Principal = "*"
      Action    = "s3:PutObject"
      Resource  = local.objects
      Condition = { NumericLessThan = { "s3:object-lock-remaining-retention-days" = tostring(var.retention.days) } }
    },
    # COMPLIANCE の版は期限まで誰も消せないので、既定より長い保持は取り消せない保管になる。
    {
      Sid       = "DenyLongRetentionOnWrite"
      Effect    = "Deny"
      Principal = "*"
      Action    = "s3:PutObject"
      Resource  = local.objects
      Condition = { NumericGreaterThan = { "s3:object-lock-remaining-retention-days" = tostring(var.retention.days) } }
    },
    {
      Sid       = "DenyLegalHoldOnWrite"
      Effect    = "Deny"
      Principal = "*"
      Action    = "s3:PutObject"
      Resource  = local.objects
      Condition = { Null = { "s3:object-lock-legal-hold" = "false" } }
    },
    # ヘッダーを省くと Bucket の既定の暗号化が記録の鍵を使う。否定の演算子は条件キーが無い要求でも真になるので、Null を併せてヘッダーの省略を許す。
    {
      Sid       = "DenyObjectEncryptionOtherThanKms"
      Effect    = "Deny"
      Principal = "*"
      Action    = "s3:PutObject"
      Resource  = local.objects
      Condition = {
        Null            = { "s3:x-amz-server-side-encryption" = "false" }
        StringNotEquals = { "s3:x-amz-server-side-encryption" = "aws:kms" }
      }
    },
    {
      Sid       = "DenyObjectEncryptionWithOtherKey"
      Effect    = "Deny"
      Principal = "*"
      Action    = "s3:PutObject"
      Resource  = local.objects
      Condition = {
        Null            = { "s3:x-amz-server-side-encryption-aws-kms-key-id" = "false" }
        StringNotEquals = { "s3:x-amz-server-side-encryption-aws-kms-key-id" = var.kms_key_arn }
      }
    },
    # aws:kms を指定して鍵を省くと、S3 は AWS managed key（aws/s3）で暗号化する。
    {
      Sid       = "DenyObjectEncryptionWithManagedKey"
      Effect    = "Deny"
      Principal = "*"
      Action    = "s3:PutObject"
      Resource  = local.objects
      Condition = {
        StringEquals = { "s3:x-amz-server-side-encryption" = "aws:kms" }
        Null         = { "s3:x-amz-server-side-encryption-aws-kms-key-id" = "true" }
      }
    },
    # 記録の書き手は ops-migrate の role に限る。
    {
      Sid       = "DenyReplication"
      Effect    = "Deny"
      Principal = "*"
      Action    = ["s3:ReplicateDelete", "s3:ReplicateObject", "s3:ReplicateTags"]
      Resource  = local.objects
    },
  ]

  # 同じアカウントの書き手が IAM policy で許されていても範囲を強制するため、明示の Deny で限る（repository-wide/ADR-0606 決定12）。
  writer_scope_statements = flatten([for e in sort(keys(var.writers)) : concat(
    [{
      Sid         = "DenyWriteOutsideEnv${local.sid_of[e]}"
      Effect      = "Deny"
      Principal   = "*"
      Action      = "s3:PutObject"
      NotResource = "${local.bucket_arn}/${e}/*"
      Condition   = { ArnEquals = { "aws:PrincipalArn" = sort(setunion(var.writers[e].plan, var.writers[e].apply)) } }
    }],
    [for arns in [sort(var.writers[e].plan)] : {
      Sid         = "DenyPlanWriteOutsideManifest${local.sid_of[e]}"
      Effect      = "Deny"
      Principal   = "*"
      Action      = "s3:PutObject"
      NotResource = "${local.bucket_arn}/${e}/*/manifest.json"
      Condition   = { ArnEquals = { "aws:PrincipalArn" = arns } }
    } if length(arns) > 0],
  )])

  # 別のアカウントの主体の書き込みと読み取りは、Bucket Policy と主体の IAM policy の両方の許可を要る。plan の書き込みは、
  # 自分の session の manifest（aws:userid は `<role の ID>:<session の名前>`、session の名前は実行 ID）に限る
  # （ops-ledger/ADR-0102 決定3）。
  writer_statements = flatten([for e in sort(keys(var.writers)) : concat(
    [for arns in [sort(var.writers[e].plan)] : { Sid = "AllowPlanWrite${local.sid_of[e]}", Effect = "Allow", Principal = { AWS = arns }, Action = "s3:PutObject", Resource = "${local.bucket_arn}/${e}/$${aws:userid}/manifest.json" } if length(arns) > 0],
    [for arns in [sort(var.writers[e].apply)] : { Sid = "AllowApplyWrite${local.sid_of[e]}", Effect = "Allow", Principal = { AWS = arns }, Action = "s3:PutObject", Resource = "${local.bucket_arn}/${e}/*" } if length(arns) > 0],
  )])

  # apply の書き手は、書く前に自分の env の記録を版 ID で読む（ops-ledger/ADR-0102 決定3）。
  readers_of = { for e in setunion(keys(var.readers), [for e, w in var.writers : e if length(w.apply) > 0]) : e => sort(setunion(lookup(var.readers, e, []), try(var.writers[e].apply, []))) }

  reader_statements = flatten([for e in sort(keys(local.readers_of)) : [
    { Sid = "AllowList${join("", [for w in split("-", e) : title(w)])}", Effect = "Allow", Principal = { AWS = local.readers_of[e] }, Action = "s3:ListBucketVersions", Resource = local.bucket_arn, Condition = { StringLike = { "s3:prefix" = ["${e}/*"] } } },
    { Sid = "AllowRead${join("", [for w in split("-", e) : title(w)])}", Effect = "Allow", Principal = { AWS = local.readers_of[e] }, Action = "s3:GetObjectVersion", Resource = "${local.bucket_arn}/${e}/*" },
  ]])
}

resource "aws_s3_bucket_policy" "this" {
  bucket = aws_s3_bucket.this.id

  policy = jsonencode({
    Version   = "2012-10-17"
    Statement = concat(local.deny_statements, local.writer_scope_statements, local.writer_statements, local.reader_statements)
  })

  # 同じ Bucket への PutBucketPolicy と PutPublicAccessBlock は、並行すると OperationAborted になりうる。
  # Bucket Policy を適用する前に、既定の暗号化で記録の鍵を使うようにする。
  depends_on = [terraform_data.inputs, aws_s3_bucket_public_access_block.this, aws_s3_bucket_ownership_controls.this, aws_s3_bucket_object_lock_configuration.this, aws_s3_bucket_server_side_encryption_configuration.this]
}
