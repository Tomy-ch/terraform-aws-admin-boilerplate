# kics-scan disable=f861041c-8c9f-4156-acfc-5e6e524f5884,e38a8e0a-b88b-4902-b3fe-b0fcb17d5c10,e592a0c5-5bdb-414c-9066-5dba7cdea370
# f861041c（アクセスログ）: S3 サーバーアクセスログは CloudWatch Logs へ配送する（usecases/ops-ledger/docs/adr/0103-server-access-logs-to-cloudwatch.md）。撤回: KICS が CloudWatch Logs への配送を認めたとき。
# e38a8e0a（tag）: tag は共通の単一入力でだけ付ける（ADR-0204 決定5）。この module はその入力を持たない。撤回: 共通の tag 入力を配線したとき。
# e592a0c5（IAM Access Analyzer）: KICS はファイルごとに analyzer の宣言を求める。analyzer はアカウント単位の統制で account-baseline が持つ（usecases/account-baseline/README.md）。撤回: KICS がファイルの外の宣言を数えるようになったとき。

data "aws_caller_identity" "current" {}
data "aws_partition" "current" {}
data "aws_region" "current" {}

locals {
  bucket_name = "${var.name}-${data.aws_caller_identity.current.account_id}-${data.aws_region.current.region}-an"
  # aws_s3_bucket.this.arn は作成の plan で決まらない。S3 の ARN は region とアカウントを持たないので名前から組める。
  bucket_arn = "arn:${data.aws_partition.current.partition}:s3:::${local.bucket_name}"

  writer_pairs = flatten([for e in sort(keys(var.writers)) : [for a in sort(setunion(var.writers[e].plan, var.writers[e].apply)) : { env = e, arn = a, role = contains(var.writers[e].plan, a) ? "plan" : "apply" }]])
  reader_pairs = flatten([for e in sort(keys(var.readers)) : [for a in sort(var.readers[e]) : { env = e, arn = a }]])
}

# ARN が apply で決まる場合も、Key Policy と Bucket Policy を書き込む前に precondition を評価する。鍵は output の inputs_id を経て待つ。
resource "terraform_data" "inputs" {
  lifecycle {
    # plan の書き手に復号を許さない（ops-ledger/ADR-0201 決定4）。読み手と兼ねると、鍵と Bucket Policy の読み取りが plan の書き手に付く。
    precondition {
      condition     = length(setintersection(toset([for p in local.writer_pairs : p.arn]), toset([for p in local.reader_pairs : p.arn]))) == 0
      error_message = "同じ role を writers と readers の両方に渡さないでください。"
    }

    # CI の経路の role と手元の経路の role を兼ねると、経路の分離が消える（repository-wide/ADR-0606 決定19）。
    precondition {
      condition     = length(setintersection(toset(concat([for p in local.writer_pairs : p.arn], [for p in local.reader_pairs : p.arn])), var.excluded_principals)) == 0
      error_message = "同じ role を、CI の経路の記録と手元の経路の記録の両方の書き手か読み手に渡さないでください。"
    }
  }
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
  force_destroy       = var.force_destroy

  lifecycle {
    # variable の validation が他の object を参照できるのは Terraform 1.9 からで、下限の 1.7.0（versions.tf）では書けない。
    precondition {
      condition     = length(local.bucket_name) <= 63
      error_message = "Bucket の完全な名前（${local.bucket_name}）が63文字を超えます。name を短くしてください。"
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
      mode = var.retention.mode
      days = var.retention.days
    }
  }

  depends_on = [aws_s3_bucket_versioning.this]
}
