# kics-scan disable=e592a0c5-5bdb-414c-9066-5dba7cdea370
# e592a0c5（IAM Access Analyzer）: KICS はファイルごとに analyzer の宣言を求める。analyzer はアカウント単位の統制で account-baseline が持つ（usecases/account-baseline/README.md）。撤回: KICS がファイルの外の宣言を数えるようになったとき。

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
