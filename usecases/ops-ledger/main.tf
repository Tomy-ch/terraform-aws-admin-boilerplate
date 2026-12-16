data "aws_caller_identity" "current" {}

locals {
  name            = "${var.project}-${var.env}-ops-ledger"
  access_log_name = "${local.name}-access-log"
  account         = data.aws_caller_identity.current.account_id

  # 保持の使い分けの根拠は ops-ledger/ADR-0101。
  retention = var.env == "sandbox" ? { mode = "GOVERNANCE", days = 1 } : { mode = "COMPLIANCE", days = var.retention_days }

  writer_pairs = module.ledger.principals.writers
  reader_pairs = module.ledger.principals.readers
}

# plan の書き手はデータ鍵の生成だけ、apply の書き手は生成と復号、読み手は復号だけを、自分の env の接頭辞の下に持つ
# （ops-ledger/ADR-0201 決定2）。
module "ledger_key" {
  source = "../../modules/kms"

  name         = local.name
  create_after = module.ledger.inputs_id
  users = {
    roles = concat(
      [for p in local.writer_pairs : { arn = p.arn, via = "s3", access = p.role == "apply" ? "read-write" : "write", object_prefixes = ["${module.ledger.bucket_arn}/${p.env}/"] } if split(":", p.arn)[4] == local.account],
      [for p in local.reader_pairs : { arn = p.arn, via = "s3", access = "read", object_prefixes = ["${module.ledger.bucket_arn}/${p.env}/"] } if split(":", p.arn)[4] == local.account],
    )
    cross_account_s3_writers = [for p in local.writer_pairs : { arn = p.arn, object_prefixes = ["${module.ledger.bucket_arn}/${p.env}/"] } if split(":", p.arn)[4] != local.account]
    cross_account_s3_readers = [for p in concat([for w in local.writer_pairs : w if w.role == "apply"], local.reader_pairs) : { arn = p.arn, object_prefixes = ["${module.ledger.bucket_arn}/${p.env}/"] } if split(":", p.arn)[4] != local.account]
  }
  # 別のアカウントの書き手と読み手が、identity root で記録の鍵の ARN を alias から引く（deployment-identity/ADR-0201 決定27）。
  describe_key_accounts = toset([for p in concat(local.writer_pairs, local.reader_pairs) : split(":", p.arn)[4] if split(":", p.arn)[4] != local.account])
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

module "ledger" {
  source = "./internal/ledger-bucket"

  name                       = local.name
  kms_key_arn                = module.ledger_key.key_arn
  retention                  = local.retention
  force_destroy              = var.env == "sandbox"
  writers                    = var.writers
  readers                    = var.readers
  access_log_source_name     = local.access_log_name
  access_log_destination_arn = module.access_log.delivery_destination_arn
}

moved {
  from = terraform_data.inputs
  to   = module.ledger.terraform_data.inputs
}

moved {
  from = aws_s3_bucket.this
  to   = module.ledger.aws_s3_bucket.this
}

moved {
  from = aws_s3_bucket_public_access_block.this
  to   = module.ledger.aws_s3_bucket_public_access_block.this
}

moved {
  from = aws_s3_bucket_ownership_controls.this
  to   = module.ledger.aws_s3_bucket_ownership_controls.this
}

moved {
  from = aws_s3_bucket_versioning.this
  to   = module.ledger.aws_s3_bucket_versioning.this
}

moved {
  from = aws_s3_bucket_object_lock_configuration.this
  to   = module.ledger.aws_s3_bucket_object_lock_configuration.this
}

moved {
  from = aws_s3_bucket_server_side_encryption_configuration.this
  to   = module.ledger.aws_s3_bucket_server_side_encryption_configuration.this
}

moved {
  from = aws_s3_bucket_lifecycle_configuration.this
  to   = module.ledger.aws_s3_bucket_lifecycle_configuration.this
}

moved {
  from = aws_s3_bucket_policy.this
  to   = module.ledger.aws_s3_bucket_policy.this
}

moved {
  from = aws_cloudwatch_log_delivery_source.access_log
  to   = module.ledger.aws_cloudwatch_log_delivery_source.access_log
}

moved {
  from = aws_cloudwatch_log_delivery.access_log
  to   = module.ledger.aws_cloudwatch_log_delivery.access_log
}
