mock_provider "aws" {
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
  provision_service                       = false
  state_noncurrent_version_retention_days = 90
  output_reader_permission_set_name       = "tabp-terraform-plan"
  ci_role_arns = {
    plan            = "arn:aws:iam::123456789012:role/tabp-admin-ci-plan"
    apply           = "arn:aws:iam::123456789012:role/tabp-admin-ci-apply"
    apply_identity  = "arn:aws:iam::123456789012:role/tabp-admin-ci-apply-identity"
    unlock_identity = "arn:aws:iam::123456789012:role/tabp-admin-ci-unlock-identity"
    unlock          = "arn:aws:iam::123456789012:role/tabp-admin-ci-unlock"
  }
}

run "name_follows_project_env" {
  command = plan

  variables {
    project = "tabp"
    env     = "admin"
  }

  assert {
    condition     = output.bucket_name == "tabp-admin-tfstate-123456789012-ap-northeast-1-an"
    error_message = "Bucket 名の前半が <project>-<env>-tfstate になっていません。"
  }
}

# 超えたときに落とすのは modules/s3 の precondition で、expect_failures は子 module の resource を指せない。
run "project_at_limit_with_log_archive" {
  command = plan

  variables {
    project = "abcdefghijkl"
    env     = "log-archive"
  }

  assert {
    condition     = length(output.bucket_name) == 63
    error_message = "project が12文字で env が log-archive のとき、plan が通っていません。"
  }
}

run "env_security" {
  command = plan

  variables {
    project = "tabp"
    env     = "security"
  }

  assert {
    condition     = startswith(output.bucket_name, "tabp-security-tfstate-")
    error_message = "env が security の Bucket 名になっていません。"
  }
}

run "env_dev" {
  command = plan

  variables {
    project           = "tabp"
    env               = "dev"
    provision_service = true
    service           = { role_arns = { plan = "arn:aws:iam::123456789012:role/tabp-dev-ci-service-plan", backend = "arn:aws:iam::123456789012:role/tabp-dev-ci-service-backend", unlock = "arn:aws:iam::123456789012:role/tabp-dev-ci-service-unlock" }, state_keys = ["service/terraform.tfstate"], break_glass_role_arn = "arn:aws:iam::123456789012:role/break-glass/tabp-break-glass", provisioning_grant = "tabp-ci-apply-identity-20261214000000000000000001" }
  }

  assert {
    condition     = output.bucket_name == "tabp-dev-tfstate-123456789012-ap-northeast-1-an"
    error_message = "env = dev から Bucket 名が組まれていません。"
  }
}

run "env_stg" {
  command = plan

  variables {
    project           = "tabp"
    env               = "stg"
    provision_service = true
    service           = { role_arns = { plan = "arn:aws:iam::123456789012:role/tabp-stg-ci-service-plan", backend = "arn:aws:iam::123456789012:role/tabp-stg-ci-service-backend", unlock = "arn:aws:iam::123456789012:role/tabp-stg-ci-service-unlock" }, state_keys = ["service/terraform.tfstate"], break_glass_role_arn = "arn:aws:iam::123456789012:role/break-glass/tabp-break-glass", provisioning_grant = "tabp-ci-apply-identity-20261214000000000000000001" }
  }

  assert {
    condition     = output.bucket_name == "tabp-stg-tfstate-123456789012-ap-northeast-1-an"
    error_message = "env = stg から Bucket 名が組まれていません。"
  }
}

run "env_prd" {
  command = plan

  variables {
    project           = "tabp"
    env               = "prd"
    provision_service = true
    service           = { role_arns = { plan = "arn:aws:iam::123456789012:role/tabp-prd-ci-service-plan", backend = "arn:aws:iam::123456789012:role/tabp-prd-ci-service-backend", unlock = "arn:aws:iam::123456789012:role/tabp-prd-ci-service-unlock" }, state_keys = ["service/terraform.tfstate"], break_glass_role_arn = "arn:aws:iam::123456789012:role/break-glass/tabp-break-glass", provisioning_grant = "tabp-ci-apply-identity-20261214000000000000000001" }
  }

  assert {
    condition     = output.bucket_name == "tabp-prd-tfstate-123456789012-ap-northeast-1-an"
    error_message = "env = prd から Bucket 名が組まれていません。"
  }
}

run "project_digits" {
  command = plan

  variables {
    project = "t4bp2"
    env     = "admin"
  }

  assert {
    condition     = output.bucket_name == "t4bp2-admin-tfstate-123456789012-ap-northeast-1-an"
    error_message = "数字を含む project が受け入れられていません。"
  }
}

run "project_hyphen" {
  command = plan

  variables {
    project = "tabp-x"
    env     = "admin"
  }

  expect_failures = [var.project]
}

# 語ごとの網羅はここだけに置く。ほかの usecase は aws の1件だけを持ち、validation の形は LY601 が固定する（repository-wide/ADR-0210 決定5）。
run "project_cloud_word_aws" {
  command = plan

  variables {
    project = "tabpawsx"
    env     = "admin"
  }

  expect_failures = [var.project]
}

run "project_cloud_word_amazon" {
  command = plan

  variables {
    project = "tabpamazonx"
    env     = "admin"
  }

  expect_failures = [var.project]
}

run "project_cloud_word_gcp" {
  command = plan

  variables {
    project = "tabpgcpx"
    env     = "admin"
  }

  expect_failures = [var.project]
}

run "project_cloud_word_google" {
  command = plan

  variables {
    project = "tabpgooglex"
    env     = "admin"
  }

  expect_failures = [var.project]
}

run "project_cloud_word_azure" {
  command = plan

  variables {
    project = "tabpazurex"
    env     = "admin"
  }

  expect_failures = [var.project]
}

run "project_cloud_word_microsoft" {
  command = plan

  variables {
    project = "tabpmicrosoftx"
    env     = "admin"
  }

  expect_failures = [var.project]
}

run "project_cloud_word_oracle" {
  command = plan

  variables {
    project = "tabporaclex"
    env     = "admin"
  }

  expect_failures = [var.project]
}

run "project_cloud_word_alibaba" {
  command = plan

  variables {
    project = "tabpalibabax"
    env     = "admin"
  }

  expect_failures = [var.project]
}

run "project_cloud_word_aliyun" {
  command = plan

  variables {
    project = "tabpaliyunx"
    env     = "admin"
  }

  expect_failures = [var.project]
}

run "project_cloud_word_alicloud" {
  command = plan

  variables {
    project = "tabpalicloudx"
    env     = "admin"
  }

  expect_failures = [var.project]
}

run "project_cloud_word_ibm" {
  command = plan

  variables {
    project = "tabpibmx"
    env     = "admin"
  }

  expect_failures = [var.project]
}

run "project_cloud_word_tencent" {
  command = plan

  variables {
    project = "tabptencentx"
    env     = "admin"
  }

  expect_failures = [var.project]
}

run "project_cloud_word_huawei" {
  command = plan

  variables {
    project = "tabphuaweix"
    env     = "admin"
  }

  expect_failures = [var.project]
}

# oci を語に置かないので、social は通る（repository-wide/ADR-0210 決定2）。
run "project_social" {
  command = plan

  variables {
    project = "social"
    env     = "admin"
  }

  assert {
    condition     = output.bucket_name == "social-admin-tfstate-123456789012-ap-northeast-1-an"
    error_message = "クラウドの種類の語を含まない project が通りません。"
  }
}

run "project_uppercase" {
  command = plan

  variables {
    project = "Tabp"
    env     = "admin"
  }

  expect_failures = [var.project]
}

run "project_empty" {
  command = plan

  variables {
    project = ""
    env     = "admin"
  }

  expect_failures = [var.project]
}

run "env_unknown" {
  command = plan

  variables {
    project = "tabp"
    env     = "mgmt"
  }

  expect_failures = [var.env]
}

run "env_sandbox" {
  command = plan

  variables {
    project = "tabp"
    env     = "sandbox"
  }

  expect_failures = [var.env]
}

run "env_uppercase" {
  command = plan

  variables {
    project = "tabp"
    env     = "Dev"
  }

  expect_failures = [var.env]
}

run "env_suffix" {
  command = plan

  variables {
    project = "tabp"
    env     = "devx"
  }

  expect_failures = [var.env]
}

run "output_reader_permission_set_name_rejects_wildcard" {
  command = plan

  variables {
    project                           = "tabp"
    env                               = "admin"
    output_reader_permission_set_name = "tabp-*"
  }

  expect_failures = [var.output_reader_permission_set_name]
}

run "output_reader_permission_set_name_rejects_too_long" {
  command = plan

  variables {
    project                           = "tabp"
    env                               = "admin"
    output_reader_permission_set_name = "a234567890123456789012345678901234"
  }

  expect_failures = [var.output_reader_permission_set_name]
}

run "output_key_name_follows_project_env" {
  command = plan

  variables {
    project           = "tabp"
    env               = "dev"
    provision_service = true
    service           = { role_arns = { plan = "arn:aws:iam::123456789012:role/tabp-dev-ci-service-plan", backend = "arn:aws:iam::123456789012:role/tabp-dev-ci-service-backend", unlock = "arn:aws:iam::123456789012:role/tabp-dev-ci-service-unlock" }, state_keys = ["service/terraform.tfstate"], break_glass_role_arn = "arn:aws:iam::123456789012:role/break-glass/tabp-break-glass", provisioning_grant = "tabp-ci-apply-identity-20261214000000000000000001" }
  }

  assert {
    condition     = module.output_kms.alias_name == "alias/tabp-dev-tfoutput"
    error_message = "出力の鍵の alias が alias/<project>-<env>-tfoutput になっていません。"
  }
}
