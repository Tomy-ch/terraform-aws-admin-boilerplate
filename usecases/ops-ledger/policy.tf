# kics-scan disable=e592a0c5-5bdb-414c-9066-5dba7cdea370,4bc4dd4c-7d8d-405e-a0fb-57fa4c31b4d9
# e592a0c5（IAM Access Analyzer）: KICS はファイルごとに analyzer の宣言を求める。analyzer はアカウント単位の統制で account-baseline が持つ（docs/v1.0-plan/scope.md 第7節）。撤回: KICS がファイルの外の宣言を数えるようになったとき。
# 4bc4dd4c（HTTP の要求を受ける）: 書き手と読み手の文を env ごとに組むので、Statement を concat で書き、KICS が TLS の Deny を読めない。Deny の在ることは tests/ledger.tftest.hcl の bucket_policy の run が見る。撤回: KICS が concat を評価するようになったとき。

locals {
  objects     = "${local.bucket_arn}/*"
  writer_arns = sort(distinct([for p in local.writer_pairs : p.arn]))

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
    # 保持は既定の保持だけにする。書き手が保持を指定することと、後から変えることを拒む。
    {
      Sid       = "DenyRetentionAndHold"
      Effect    = "Deny"
      Principal = "*"
      Action    = ["s3:PutObjectRetention", "s3:PutObjectLegalHold", "s3:BypassGovernanceRetention"]
      Resource  = local.objects
    },
    {
      Sid       = "DenyRetentionOnWrite"
      Effect    = "Deny"
      Principal = "*"
      Action    = "s3:PutObject"
      Resource  = local.objects
      Condition = { Null = { "s3:object-lock-mode" = "false" } }
    },
    {
      Sid       = "DenyLegalHoldOnWrite"
      Effect    = "Deny"
      Principal = "*"
      Action    = "s3:PutObject"
      Resource  = local.objects
      Condition = { Null = { "s3:object-lock-legal-hold" = "false" } }
    },
    # 複製の書き込みを受けない。記録の書き手は ops-migrate の role だけである。
    {
      Sid       = "DenyReplication"
      Effect    = "Deny"
      Principal = "*"
      Action    = ["s3:ReplicateDelete", "s3:ReplicateObject", "s3:ReplicateTags"]
      Resource  = local.objects
    },
  ]

  # 書き手は、自分の env の接頭辞の外に書けない。同じアカウントの書き手にも効かせるため、Deny で限る。
  writer_scope_statements = [for e in sort(keys(var.writers)) : {
    Sid         = "DenyWriteOutsideEnv${join("", [for w in split("-", e) : title(w)])}"
    Effect      = "Deny"
    Principal   = "*"
    Action      = "s3:PutObject"
    NotResource = "${local.bucket_arn}/${e}/*"
    Condition   = { ArnEquals = { "aws:PrincipalArn" = sort(var.writers[e]) } }
  }]

  # 別のアカウントの主体の書き込みと読み取りは、Bucket Policy と主体の IAM policy の両方の許可を要る。
  writer_statements = [for e in sort(keys(var.writers)) : {
    Sid       = "AllowWrite${join("", [for w in split("-", e) : title(w)])}"
    Effect    = "Allow"
    Principal = { AWS = sort(var.writers[e]) }
    Action    = "s3:PutObject"
    Resource  = "${local.bucket_arn}/${e}/*"
  }]

  reader_statements = flatten([for e in sort(keys(var.readers)) : [
    { Sid = "AllowList${join("", [for w in split("-", e) : title(w)])}", Effect = "Allow", Principal = { AWS = sort(var.readers[e]) }, Action = ["s3:ListBucket", "s3:ListBucketVersions"], Resource = local.bucket_arn, Condition = { StringLike = { "s3:prefix" = ["${e}/*"] } } },
    { Sid = "AllowRead${join("", [for w in split("-", e) : title(w)])}", Effect = "Allow", Principal = { AWS = sort(var.readers[e]) }, Action = ["s3:GetObject", "s3:GetObjectVersion"], Resource = "${local.bucket_arn}/${e}/*" },
  ]])
}

resource "aws_s3_bucket_policy" "this" {
  bucket = aws_s3_bucket.this.id

  policy = jsonencode({
    Version   = "2012-10-17"
    Statement = concat(local.deny_statements, local.writer_scope_statements, local.writer_statements, local.reader_statements)
  })

  # 同じ Bucket への PutBucketPolicy と PutPublicAccessBlock の並行は OperationAborted で落ちうる。既定の保持の後に置く。
  lifecycle {
    # 鍵は、同じアカウントの role に接頭辞の下の復号だけを許す形を持たない（modules/kms の users.roles の read は object を名指す）。
    # 読めない読み手を Bucket Policy だけに置かない。
    precondition {
      condition     = alltrue([for p in local.reader_pairs : split(":", p.arn)[4] != local.account])
      error_message = "readers に、記録の Bucket と同じアカウントの role は渡せません。"
    }
  }

  depends_on = [aws_s3_bucket_public_access_block.this, aws_s3_bucket_ownership_controls.this, aws_s3_bucket_object_lock_configuration.this]
}
