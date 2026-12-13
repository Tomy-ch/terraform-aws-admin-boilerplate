# Policy Test の入力を作る（make tf-policy）。Bucket の ARN を与える理由は conftest/plan/README.md の「入力」。
mock_provider "aws" {
  override_during = plan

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

mock_provider "aws" {
  alias           = "security"
  override_during = plan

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

mock_provider "aws" {
  alias           = "log_archive"
  override_during = plan

  mock_data "aws_caller_identity" {
    defaults = { account_id = "222222222222" }
  }
  mock_data "aws_region" {
    defaults = { region = "ap-northeast-1" }
  }
  mock_data "aws_partition" {
    defaults = { partition = "aws" }
  }
}

mock_provider "aws" {
  alias           = "sandbox"
  override_during = plan

  mock_data "aws_caller_identity" {
    defaults = { account_id = "333333333333" }
  }
  mock_data "aws_region" {
    defaults = { region = "ap-northeast-1" }
  }
  mock_data "aws_partition" {
    defaults = { partition = "aws" }
  }
}

mock_provider "aws" {
  alias           = "dev"
  override_during = plan

  mock_data "aws_caller_identity" {
    defaults = { account_id = "444444444444" }
  }
  mock_data "aws_region" {
    defaults = { region = "ap-northeast-1" }
  }
  mock_data "aws_partition" {
    defaults = { partition = "aws" }
  }
}

mock_provider "aws" {
  alias           = "stg"
  override_during = plan

  mock_data "aws_caller_identity" {
    defaults = { account_id = "555555555555" }
  }
  mock_data "aws_region" {
    defaults = { region = "ap-northeast-1" }
  }
  mock_data "aws_partition" {
    defaults = { partition = "aws" }
  }
}

mock_provider "aws" {
  alias           = "prd"
  override_during = plan

  mock_data "aws_caller_identity" {
    defaults = { account_id = "666666666666" }
  }
  mock_data "aws_region" {
    defaults = { region = "ap-northeast-1" }
  }
  mock_data "aws_partition" {
    defaults = { partition = "aws" }
  }
}

override_resource {
  target          = module.state_backend.module.s3.aws_s3_bucket.this
  override_during = plan
  values = {
    arn                 = "arn:aws:s3:::tabp-admin-tfstate-123456789012-ap-northeast-1-an"
    acceleration_status = null
    acl                 = null
    policy              = null
    request_payer       = null
  }
}

override_resource {
  target          = module.state_backend.module.plan_output.aws_s3_bucket.this
  override_during = plan
  values = {
    arn                 = "arn:aws:s3:::tabp-admin-tfplan-123456789012-ap-northeast-1-an"
    acceleration_status = null
    acl                 = null
    policy              = null
    request_payer       = null
  }
}

override_resource {
  target          = module.state_backend.module.apply_output.aws_s3_bucket.this
  override_during = plan
  values = {
    arn                 = "arn:aws:s3:::tabp-admin-tfapply-123456789012-ap-northeast-1-an"
    acceleration_status = null
    acl                 = null
    policy              = null
    request_payer       = null
  }
}

# state Bucket の Bucket Policy は state の鍵の ARN を条件の値に持つので、鍵の ARN を与えないと文書が plan で決まらない。
override_resource {
  target          = module.state_backend.module.kms.aws_kms_key.this
  override_during = plan
  values = {
    arn    = "arn:aws:kms:ap-northeast-1:123456789012:key/1234abcd-12ab-34cd-56ef-1234567890ab"
    policy = null
  }
}

override_resource {
  target          = module.state_backend.module.output_kms.aws_kms_key.this
  override_during = plan
  values = {
    arn    = "arn:aws:kms:ap-northeast-1:123456789012:key/5678abcd-12ab-34cd-56ef-1234567890ab"
    policy = null
  }
}

override_resource {
  target          = module.state_backend_security.module.s3.aws_s3_bucket.this
  override_during = plan
  values = {
    arn                 = "arn:aws:s3:::tabp-security-tfstate-111111111111-ap-northeast-1-an"
    acceleration_status = null
    acl                 = null
    policy              = null
    request_payer       = null
  }
}

override_resource {
  target          = module.state_backend_security.module.plan_output.aws_s3_bucket.this
  override_during = plan
  values = {
    arn                 = "arn:aws:s3:::tabp-security-tfplan-111111111111-ap-northeast-1-an"
    acceleration_status = null
    acl                 = null
    policy              = null
    request_payer       = null
  }
}

override_resource {
  target          = module.state_backend_security.module.apply_output.aws_s3_bucket.this
  override_during = plan
  values = {
    arn                 = "arn:aws:s3:::tabp-security-tfapply-111111111111-ap-northeast-1-an"
    acceleration_status = null
    acl                 = null
    policy              = null
    request_payer       = null
  }
}

override_resource {
  target          = module.state_backend_security.module.kms.aws_kms_key.this
  override_during = plan
  values = {
    arn    = "arn:aws:kms:ap-northeast-1:111111111111:key/1234abcd-12ab-34cd-56ef-1234567890ab"
    policy = null
  }
}

override_resource {
  target          = module.state_backend_security.module.output_kms.aws_kms_key.this
  override_during = plan
  values = {
    arn    = "arn:aws:kms:ap-northeast-1:111111111111:key/5678abcd-12ab-34cd-56ef-1234567890ab"
    policy = null
  }
}

override_resource {
  target          = module.state_backend_log_archive.module.s3.aws_s3_bucket.this
  override_during = plan
  values = {
    arn                 = "arn:aws:s3:::tabp-log-archive-tfstate-222222222222-ap-northeast-1-an"
    acceleration_status = null
    acl                 = null
    policy              = null
    request_payer       = null
  }
}

override_resource {
  target          = module.state_backend_log_archive.module.plan_output.aws_s3_bucket.this
  override_during = plan
  values = {
    arn                 = "arn:aws:s3:::tabp-log-archive-tfplan-222222222222-ap-northeast-1-an"
    acceleration_status = null
    acl                 = null
    policy              = null
    request_payer       = null
  }
}

override_resource {
  target          = module.state_backend_log_archive.module.apply_output.aws_s3_bucket.this
  override_during = plan
  values = {
    arn                 = "arn:aws:s3:::tabp-log-archive-tfapply-222222222222-ap-northeast-1-an"
    acceleration_status = null
    acl                 = null
    policy              = null
    request_payer       = null
  }
}

override_resource {
  target          = module.state_backend_log_archive.module.kms.aws_kms_key.this
  override_during = plan
  values = {
    arn    = "arn:aws:kms:ap-northeast-1:222222222222:key/1234abcd-12ab-34cd-56ef-1234567890ab"
    policy = null
  }
}

override_resource {
  target          = module.state_backend_log_archive.module.output_kms.aws_kms_key.this
  override_during = plan
  values = {
    arn    = "arn:aws:kms:ap-northeast-1:222222222222:key/5678abcd-12ab-34cd-56ef-1234567890ab"
    policy = null
  }
}

override_resource {
  target          = module.state_backend_sandbox.module.s3.aws_s3_bucket.this
  override_during = plan
  values = {
    arn                 = "arn:aws:s3:::tabp-sandbox-tfstate-333333333333-ap-northeast-1-an"
    acceleration_status = null
    acl                 = null
    policy              = null
    request_payer       = null
  }
}

override_resource {
  target          = module.state_backend_sandbox.module.plan_output.aws_s3_bucket.this
  override_during = plan
  values = {
    arn                 = "arn:aws:s3:::tabp-sandbox-tfplan-333333333333-ap-northeast-1-an"
    acceleration_status = null
    acl                 = null
    policy              = null
    request_payer       = null
  }
}

override_resource {
  target          = module.state_backend_sandbox.module.apply_output.aws_s3_bucket.this
  override_during = plan
  values = {
    arn                 = "arn:aws:s3:::tabp-sandbox-tfapply-333333333333-ap-northeast-1-an"
    acceleration_status = null
    acl                 = null
    policy              = null
    request_payer       = null
  }
}

override_resource {
  target          = module.state_backend_sandbox.module.kms.aws_kms_key.this
  override_during = plan
  values = {
    arn    = "arn:aws:kms:ap-northeast-1:333333333333:key/1234abcd-12ab-34cd-56ef-1234567890ab"
    policy = null
  }
}

override_resource {
  target          = module.state_backend_sandbox.module.output_kms.aws_kms_key.this
  override_during = plan
  values = {
    arn    = "arn:aws:kms:ap-northeast-1:333333333333:key/5678abcd-12ab-34cd-56ef-1234567890ab"
    policy = null
  }
}

override_resource {
  target          = module.state_backend_dev.module.s3.aws_s3_bucket.this
  override_during = plan
  values = {
    arn                 = "arn:aws:s3:::tabp-dev-tfstate-444444444444-ap-northeast-1-an"
    acceleration_status = null
    acl                 = null
    policy              = null
    request_payer       = null
  }
}

override_resource {
  target          = module.state_backend_dev.module.plan_output.aws_s3_bucket.this
  override_during = plan
  values = {
    arn                 = "arn:aws:s3:::tabp-dev-tfplan-444444444444-ap-northeast-1-an"
    acceleration_status = null
    acl                 = null
    policy              = null
    request_payer       = null
  }
}

override_resource {
  target          = module.state_backend_dev.module.apply_output.aws_s3_bucket.this
  override_during = plan
  values = {
    arn                 = "arn:aws:s3:::tabp-dev-tfapply-444444444444-ap-northeast-1-an"
    acceleration_status = null
    acl                 = null
    policy              = null
    request_payer       = null
  }
}

override_resource {
  target          = module.state_backend_dev.module.kms.aws_kms_key.this
  override_during = plan
  values = {
    arn    = "arn:aws:kms:ap-northeast-1:444444444444:key/1234abcd-12ab-34cd-56ef-1234567890ab"
    policy = null
  }
}

override_resource {
  target          = module.state_backend_dev.module.output_kms.aws_kms_key.this
  override_during = plan
  values = {
    arn    = "arn:aws:kms:ap-northeast-1:444444444444:key/5678abcd-12ab-34cd-56ef-1234567890ab"
    policy = null
  }
}

override_resource {
  target          = module.state_backend_stg.module.s3.aws_s3_bucket.this
  override_during = plan
  values = {
    arn                 = "arn:aws:s3:::tabp-stg-tfstate-555555555555-ap-northeast-1-an"
    acceleration_status = null
    acl                 = null
    policy              = null
    request_payer       = null
  }
}

override_resource {
  target          = module.state_backend_stg.module.plan_output.aws_s3_bucket.this
  override_during = plan
  values = {
    arn                 = "arn:aws:s3:::tabp-stg-tfplan-555555555555-ap-northeast-1-an"
    acceleration_status = null
    acl                 = null
    policy              = null
    request_payer       = null
  }
}

override_resource {
  target          = module.state_backend_stg.module.apply_output.aws_s3_bucket.this
  override_during = plan
  values = {
    arn                 = "arn:aws:s3:::tabp-stg-tfapply-555555555555-ap-northeast-1-an"
    acceleration_status = null
    acl                 = null
    policy              = null
    request_payer       = null
  }
}

override_resource {
  target          = module.state_backend_stg.module.kms.aws_kms_key.this
  override_during = plan
  values = {
    arn    = "arn:aws:kms:ap-northeast-1:555555555555:key/1234abcd-12ab-34cd-56ef-1234567890ab"
    policy = null
  }
}

override_resource {
  target          = module.state_backend_stg.module.output_kms.aws_kms_key.this
  override_during = plan
  values = {
    arn    = "arn:aws:kms:ap-northeast-1:555555555555:key/5678abcd-12ab-34cd-56ef-1234567890ab"
    policy = null
  }
}

override_resource {
  target          = module.state_backend_prd.module.s3.aws_s3_bucket.this
  override_during = plan
  values = {
    arn                 = "arn:aws:s3:::tabp-prd-tfstate-666666666666-ap-northeast-1-an"
    acceleration_status = null
    acl                 = null
    policy              = null
    request_payer       = null
  }
}

override_resource {
  target          = module.state_backend_prd.module.plan_output.aws_s3_bucket.this
  override_during = plan
  values = {
    arn                 = "arn:aws:s3:::tabp-prd-tfplan-666666666666-ap-northeast-1-an"
    acceleration_status = null
    acl                 = null
    policy              = null
    request_payer       = null
  }
}

override_resource {
  target          = module.state_backend_prd.module.apply_output.aws_s3_bucket.this
  override_during = plan
  values = {
    arn                 = "arn:aws:s3:::tabp-prd-tfapply-666666666666-ap-northeast-1-an"
    acceleration_status = null
    acl                 = null
    policy              = null
    request_payer       = null
  }
}

override_resource {
  target          = module.state_backend_prd.module.kms.aws_kms_key.this
  override_during = plan
  values = {
    arn    = "arn:aws:kms:ap-northeast-1:666666666666:key/1234abcd-12ab-34cd-56ef-1234567890ab"
    policy = null
  }
}

override_resource {
  target          = module.state_backend_prd.module.output_kms.aws_kms_key.this
  override_during = plan
  values = {
    arn    = "arn:aws:kms:ap-northeast-1:666666666666:key/5678abcd-12ab-34cd-56ef-1234567890ab"
    policy = null
  }
}

override_resource {
  target          = module.state_backend_sandbox.module.service_backend[0].module.s3.aws_s3_bucket.this
  override_during = plan
  values = {
    arn                 = "arn:aws:s3:::tabp-svc-sandbox-tfstate-333333333333-ap-northeast-1-an"
    acceleration_status = null
    acl                 = null
    policy              = null
    request_payer       = null
  }
}

override_resource {
  target          = module.state_backend_sandbox.module.service_backend[0].module.plan_output.aws_s3_bucket.this
  override_during = plan
  values = {
    arn                 = "arn:aws:s3:::tabp-svc-sandbox-tfplan-333333333333-ap-northeast-1-an"
    acceleration_status = null
    acl                 = null
    policy              = null
    request_payer       = null
  }
}

override_resource {
  target          = module.state_backend_sandbox.module.service_backend[0].module.apply_output.aws_s3_bucket.this
  override_during = plan
  values = {
    arn                 = "arn:aws:s3:::tabp-svc-sandbox-tfapply-333333333333-ap-northeast-1-an"
    acceleration_status = null
    acl                 = null
    policy              = null
    request_payer       = null
  }
}

# 払い出す鍵の policy は宣言の文書のまま plan で決まるので、ARN だけを与える。
override_resource {
  target          = module.state_backend_sandbox.module.service_backend[0].aws_kms_key.state
  override_during = plan
  values = {
    arn = "arn:aws:kms:ap-northeast-1:333333333333:key/aaaa1111-12ab-34cd-56ef-1234567890ab"
  }
}

# 払い出す鍵の policy は宣言の文書のまま plan で決まるので、ARN だけを与える。
override_resource {
  target          = module.state_backend_sandbox.module.service_backend[0].aws_kms_key.output
  override_during = plan
  values = {
    arn = "arn:aws:kms:ap-northeast-1:333333333333:key/bbbb1111-12ab-34cd-56ef-1234567890ab"
  }
}

override_resource {
  target          = module.state_backend_dev.module.service_backend[0].module.s3.aws_s3_bucket.this
  override_during = plan
  values = {
    arn                 = "arn:aws:s3:::tabp-svc-dev-tfstate-444444444444-ap-northeast-1-an"
    acceleration_status = null
    acl                 = null
    policy              = null
    request_payer       = null
  }
}

override_resource {
  target          = module.state_backend_dev.module.service_backend[0].module.plan_output.aws_s3_bucket.this
  override_during = plan
  values = {
    arn                 = "arn:aws:s3:::tabp-svc-dev-tfplan-444444444444-ap-northeast-1-an"
    acceleration_status = null
    acl                 = null
    policy              = null
    request_payer       = null
  }
}

override_resource {
  target          = module.state_backend_dev.module.service_backend[0].module.apply_output.aws_s3_bucket.this
  override_during = plan
  values = {
    arn                 = "arn:aws:s3:::tabp-svc-dev-tfapply-444444444444-ap-northeast-1-an"
    acceleration_status = null
    acl                 = null
    policy              = null
    request_payer       = null
  }
}

# 払い出す鍵の policy は宣言の文書のまま plan で決まるので、ARN だけを与える。
override_resource {
  target          = module.state_backend_dev.module.service_backend[0].aws_kms_key.state
  override_during = plan
  values = {
    arn = "arn:aws:kms:ap-northeast-1:444444444444:key/aaaa2222-12ab-34cd-56ef-1234567890ab"
  }
}

# 払い出す鍵の policy は宣言の文書のまま plan で決まるので、ARN だけを与える。
override_resource {
  target          = module.state_backend_dev.module.service_backend[0].aws_kms_key.output
  override_during = plan
  values = {
    arn = "arn:aws:kms:ap-northeast-1:444444444444:key/bbbb2222-12ab-34cd-56ef-1234567890ab"
  }
}

run "policy_input" {
  command = plan

  # 払い出す鍵と Bucket の検査（plan.kms_key_policy の 16、plan.service_backend）が何も見ずに通らないよう、dev と sandbox の
  # instance が払い出すことを固定する。
  assert {
    condition     = module.state_backend_dev.service_bucket_names != null && module.state_backend_sandbox.service_bucket_names != null
    error_message = "reference の dev か sandbox の instance が払い出していません（provision_service = true を外すと、払い出しの検査が入力を失います）。"
  }
}
