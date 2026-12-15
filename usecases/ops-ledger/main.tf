# kics-scan disable=f861041c-8c9f-4156-acfc-5e6e524f5884,e38a8e0a-b88b-4902-b3fe-b0fcb17d5c10,e592a0c5-5bdb-414c-9066-5dba7cdea370
# f861041c（アクセスログ）: S3 サーバーアクセスログは CloudWatch Logs へ配送する（usecases/ops-ledger/docs/adr/0103-server-access-logs-to-cloudwatch.md）。撤回: KICS が CloudWatch Logs への配送を認めたとき。
# e38a8e0a（tag）: tag は共通の単一入力でだけ付ける（ADR-0204 決定5）。この usecase はその入力を持たない。撤回: 共通の tag 入力を配線したとき。
# e592a0c5（IAM Access Analyzer）: KICS はファイルごとに analyzer の宣言を求める。analyzer はアカウント単位の統制で account-baseline が持つ（docs/v1.0-plan/scope.md 第7節）。撤回: KICS がファイルの外の宣言を数えるようになったとき。

data "aws_caller_identity" "current" {}
data "aws_partition" "current" {}
data "aws_region" "current" {}

locals {
  name            = "${var.project}-${var.env}-ops-ledger"
  access_log_name = "${local.name}-access-log"
  bucket_name     = "${local.name}-${data.aws_caller_identity.current.account_id}-${data.aws_region.current.region}-an"
  # aws_s3_bucket.this.arn は作成の plan で決まらない。S3 の ARN は region とアカウントを持たないので名前から組める。
  bucket_arn = "arn:${data.aws_partition.current.partition}:s3:::${local.bucket_name}"
  account    = data.aws_caller_identity.current.account_id

  # 保持の使い分けの根拠は ops-ledger/ADR-0101。
  retention = var.env == "sandbox" ? { mode = "GOVERNANCE", days = 1 } : { mode = "COMPLIANCE", days = var.retention_days }

  # 書き手と読み手は、記録の key の `<env>/` の下に限る（repository-wide/ADR-0606 決定16、ops-ledger/ADR-0102）。
  writer_pairs = flatten([for e in sort(keys(var.writers)) : [for a in sort(setunion(var.writers[e].plan, var.writers[e].apply)) : { env = e, arn = a }]])
  reader_pairs = flatten([for e in sort(keys(var.readers)) : [for a in sort(var.readers[e]) : { env = e, arn = a }]])
}

# 入力の組の検査。鍵と Bucket Policy の書き込みより前に落とす（ARN が apply で決まるときも、鍵に許可が付く前に止める）。
resource "terraform_data" "inputs" {
  lifecycle {
    # 鍵は、同じアカウントの role に接頭辞の下の復号だけを許す形を持たない（modules/kms の users.roles の read は object を名指す）。
    # 読めない読み手を Bucket Policy だけに置かない。
    precondition {
      condition     = alltrue([for p in local.reader_pairs : split(":", p.arn)[4] != local.account])
      error_message = "readers に、記録の Bucket と同じアカウントの role は渡せません。"
    }
    # 書き手に復号を許さない（ops-ledger/ADR-0201）。読み手と兼ねると、鍵と Bucket Policy の読み取りが書き手に付く。
    precondition {
      condition     = length(setintersection(toset([for p in local.writer_pairs : p.arn]), toset([for p in local.reader_pairs : p.arn]))) == 0
      error_message = "同じ role を writers と readers の両方に渡さないでください。"
    }
  }
}

module "ledger_key" {
  source = "../../modules/kms"

  name = local.name
  users = {
    # 同じアカウントの書き手は、その env の接頭辞の下の object のデータ鍵の生成だけ（復号を許さない）。
    roles = [for p in local.writer_pairs : { arn = p.arn, via = "s3", access = "write", object_prefixes = ["${local.bucket_arn}/${p.env}/"] } if split(":", p.arn)[4] == local.account]
    # 別のアカウントの書き手は、その env の接頭辞の下の object のデータ鍵の生成だけ（modules/kms の cross_account_s3_writers）。
    cross_account_s3_writers = [for p in local.writer_pairs : { arn = p.arn, object_prefixes = ["${local.bucket_arn}/${p.env}/"] } if split(":", p.arn)[4] != local.account]
    # 別のアカウントの読み手は、その env の接頭辞の下の object の S3 を経た復号だけ。
    cross_account_s3_readers = [for p in local.reader_pairs : { arn = p.arn, object_prefixes = ["${local.bucket_arn}/${p.env}/"] } if split(":", p.arn)[4] != local.account]
  }

  depends_on = [terraform_data.inputs]
}

# CloudWatch Logs は Log Group ごとに別の鍵を勧める（CloudWatch Logs User Guide「Encrypt log data using AWS KMS」）。
module "access_log_key" {
  source = "../../modules/kms"

  name  = local.access_log_name
  users = { services = { logs = [local.access_log_name] } }
}

module "access_log" {
  source = "../../modules/vended-log-group"

  name                = local.access_log_name
  retention_days      = var.access_log_retention_days
  kms_key_arn         = module.access_log_key.key_arn
  deletion_protection = var.env != "sandbox"
  delivery_sources    = [local.access_log_name]
}

# 版管理は aws_s3_bucket_versioning.this が有効にする。このルールは非推奨の inline の versioning しか認めない。撤回: ルールが分離した resource を認めたとき。
# nosemgrep: terraform.aws.best-practice.aws-s3-bucket-versioning-not-enabled
resource "aws_s3_bucket" "this" {
  #checkov:skip=CKV_AWS_18:S3 サーバーアクセスログは CloudWatch Logs へ配送する（usecases/ops-ledger/docs/adr/0103-server-access-logs-to-cloudwatch.md）。撤回: Checkov が CloudWatch Logs への配送を認めたとき
  #checkov:skip=CKV2_AWS_62:event notification を持たない（usecases/ops-ledger/docs/adr/0104-deviations-replication-mfa-delete-notifications.md）。撤回: 同 ADR が変わったとき
  #checkov:skip=CKV_AWS_144:リージョン間の複製を持たない（usecases/ops-ledger/docs/adr/0104-deviations-replication-mfa-delete-notifications.md）。撤回: 同 ADR が変わったとき
  bucket           = local.bucket_name
  bucket_namespace = "account-regional"
  # Object Lock は有効にした後は止められない（Amazon S3 User Guide「Object Lock considerations」）。
  object_lock_enabled = true
  force_destroy       = var.env == "sandbox"

  lifecycle {
    # variable の validation が他の object を参照できるのは Terraform 1.9 からで、下限の 1.7.0（versions.tf）では書けない。
    precondition {
      condition     = length(local.bucket_name) <= 63
      error_message = "Bucket の完全な名前（${local.bucket_name}）が63文字を超えます。project を短くしてください。"
    }
  }
}

resource "aws_s3_bucket_public_access_block" "this" {
  bucket = aws_s3_bucket.this.id

  block_public_acls       = true
  block_public_policy     = true
  ignore_public_acls      = true
  restrict_public_buckets = true
}

resource "aws_s3_bucket_ownership_controls" "this" {
  bucket = aws_s3_bucket.this.id

  rule {
    object_ownership = "BucketOwnerEnforced"
  }
}

resource "aws_s3_bucket_versioning" "this" {
  bucket = aws_s3_bucket.this.id

  versioning_configuration {
    status = "Enabled"
  }
}

# 既定の保持は必須。書き手は保持を指定しない（ops-ledger/ADR-0101）。
resource "aws_s3_bucket_object_lock_configuration" "this" {
  bucket = aws_s3_bucket.this.id

  rule {
    default_retention {
      mode = local.retention.mode
      days = local.retention.days
    }
  }

  depends_on = [aws_s3_bucket_versioning.this]
}

resource "aws_s3_bucket_server_side_encryption_configuration" "this" {
  bucket = aws_s3_bucket.this.id

  rule {
    apply_server_side_encryption_by_default {
      sse_algorithm     = "aws:kms"
      kms_master_key_id = module.ledger_key.key_arn
    }
    # Bucket Key を使うと暗号化コンテキストが Bucket の ARN になり、KMS の CloudTrail に object ごとの記録が残らない。
    bucket_key_enabled       = false
    blocked_encryption_types = ["SSE-C"]
  }
}

resource "aws_s3_bucket_lifecycle_configuration" "this" {
  bucket = aws_s3_bucket.this.id

  # 現在の版は失効させない。保持の日数を縮めたとき、保持の中の key に lifecycle が delete marker を置くと、同じ key への
  # If-None-Match の書き込みがまた通る（ops-ledger/ADR-0101）。
  rule {
    id     = "expire-noncurrent"
    status = "Enabled"

    filter {}

    noncurrent_version_expiration {
      noncurrent_days = 1
    }

    abort_incomplete_multipart_upload {
      days_after_initiation = 1
    }
  }

  # expired_object_delete_marker は days と同じ expiration に書けない。
  rule {
    id     = "expire-delete-markers"
    status = "Enabled"

    filter {}

    expiration {
      expired_object_delete_marker = true
    }
  }

  depends_on = [aws_s3_bucket_versioning.this]
}

# Object Lock の Bucket はサーバーアクセスログの宛先にできない（Amazon S3 User Guide「Object Lock considerations」）。CloudWatch Logs へ配送する（ops-ledger/ADR-0103）。
resource "aws_cloudwatch_log_delivery_source" "access_log" {
  name         = local.access_log_name
  log_type     = "S3_SERVER_ACCESS_LOGS"
  resource_arn = aws_s3_bucket.this.arn
}

resource "aws_cloudwatch_log_delivery" "access_log" {
  delivery_source_name     = aws_cloudwatch_log_delivery_source.access_log.name
  delivery_destination_arn = module.access_log.delivery_destination_arn
}
