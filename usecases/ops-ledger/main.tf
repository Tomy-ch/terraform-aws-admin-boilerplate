data "aws_caller_identity" "current" {}

locals {
  name            = "${var.project}-${var.env}-ops-ledger"
  access_log_name = "${local.name}-access-log"
  account         = data.aws_caller_identity.current.account_id

  # 保持の使い分けの根拠は ops-ledger/ADR-0101。
  retention = { mode = "COMPLIANCE", days = var.retention_days }

  writer_pairs = module.ledger.principals.writers
  reader_pairs = module.ledger.principals.readers

  # 手元の経路の記録は、CI の記録と別の Bucket と鍵に置く（repository-wide/ADR-0606 決定16・19、ops-ledger/ADR-0001 決定1・3）。
  local_name            = "${var.project}-${var.env}-ops-local"
  local_access_log_name = "${local.local_name}-access-log"
  # 2つの Bucket のアクセスログは、同じ Log Group と delivery destination へ送る（ops-ledger/ADR-0103 決定1）。
  access_log_sources = concat([local.access_log_name], length(var.local_writers) > 0 ? [local.local_access_log_name] : [])
  # 1つの role を2つの経路に置かない。両方の Bucket の module が、自分の入力の precondition で、鍵と Bucket Policy の書き込みより前に拒む（ops-ledger/ADR-0102 決定3、ADR-0201 決定4）。
  ci_principal_arns  = toset(flatten(concat([for _, w in var.writers : concat(tolist(w.plan), tolist(w.apply))], [for _, arns in var.readers : tolist(arns)])))
  local_writer_arns  = toset(flatten([for _, arns in var.local_writers : tolist(arns)]))
  local_writer_pairs = flatten([for e in sort(keys(var.local_writers)) : [for a in sort(var.local_writers[e]) : { env = e, arn = a }]])
}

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
  # 別のアカウントの書き手と読み手が、identity root で記録の鍵の ARN を alias から引く（deployment-identity/ADR-0201 決定24）。
  describe_key_accounts = toset([for p in concat(local.writer_pairs, local.reader_pairs) : split(":", p.arn)[4] if split(":", p.arn)[4] != local.account])
}

# 手元の経路の記録の鍵は、break-glass の role に apply の書き手と同じ形を許す。鍵の ARN は出力から受けるので、DescribeKey を許さない（ops-ledger/ADR-0201 決定2）。
module "local_ledger_key" {
  count  = length(var.local_writers) > 0 ? 1 : 0
  source = "../../modules/kms"

  name         = local.local_name
  create_after = module.local_ledger[0].inputs_id
  users = {
    roles                    = [for p in local.local_writer_pairs : { arn = p.arn, via = "s3", access = "read-write", object_prefixes = ["${module.local_ledger[0].bucket_arn}/${p.env}/"] } if split(":", p.arn)[4] == local.account]
    cross_account_s3_writers = [for p in local.local_writer_pairs : { arn = p.arn, object_prefixes = ["${module.local_ledger[0].bucket_arn}/${p.env}/"] } if split(":", p.arn)[4] != local.account]
    cross_account_s3_readers = [for p in local.local_writer_pairs : { arn = p.arn, object_prefixes = ["${module.local_ledger[0].bucket_arn}/${p.env}/"] } if split(":", p.arn)[4] != local.account]
  }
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
  deletion_protection = true
  delivery_sources    = local.access_log_sources
}

module "ledger" {
  source = "./internal/ledger-bucket"

  name                       = local.name
  kms_key_arn                = module.ledger_key.key_arn
  retention                  = local.retention
  force_destroy              = false
  writers                    = var.writers
  readers                    = var.readers
  access_log_source_name     = local.access_log_name
  access_log_destination_arn = module.access_log.delivery_destination_arn
  excluded_principals        = local.local_writer_arns
}

module "local_ledger" {
  count  = length(var.local_writers) > 0 ? 1 : 0
  source = "./internal/ledger-bucket"

  name          = local.local_name
  kms_key_arn   = module.local_ledger_key[0].key_arn
  retention     = local.retention
  force_destroy = false
  # break-glass の role は、CI の apply の role と同じ書き手の形を持つ（ops-ledger/ADR-0102 決定7）。
  writers                    = { for e, arns in var.local_writers : e => { apply = arns } }
  readers                    = {}
  access_log_source_name     = local.local_access_log_name
  access_log_destination_arn = module.access_log.delivery_destination_arn
  excluded_principals        = local.ci_principal_arns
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

# repository-wide/ADR-0210 決定2。
module "project_token" {
  source = "../../modules/project-token"
}
