provider "aws" {
  region = "ap-northeast-1"
}

module "deployment_identity" {
  source = "../"

  provision_service = false

  project = "tabp"
  env     = "admin"
  github = {
    owner               = "Tomy-ch"
    owner_id            = "182787471"
    repository          = "terraform-aws-admin-boilerplate"
    repository_id       = "1370808564"
    previous_repository = "terraform-aws-boilerplate"
  }
  state_bucket_arn        = "arn:aws:s3:::tabp-admin-tfstate-123456789012-ap-northeast-1-an"
  state_key_arn           = "arn:aws:kms:ap-northeast-1:123456789012:key/1234abcd-12ab-34cd-56ef-1234567890ab"
  output_key_arn          = "arn:aws:kms:ap-northeast-1:123456789012:key/5678abcd-12ab-34cd-56ef-1234567890ab"
  plan_output_bucket_arn  = "arn:aws:s3:::tabp-admin-tfplan-123456789012-ap-northeast-1-an"
  apply_output_bucket_arn = "arn:aws:s3:::tabp-admin-tfapply-123456789012-ap-northeast-1-an"
  break_glass_arns        = ["arn:aws:iam::123456789012:user/break-glass/break-glass-1", "arn:aws:iam::123456789012:user/break-glass/break-glass-2", "arn:aws:iam::123456789012:group/break-glass/break-glass", "arn:aws:iam::123456789012:role/break-glass/tabp-break-glass"]

  bootstrap_read_role          = { name = "tabp-bootstrap-read", path = "/bootstrap/" }
  bootstrap_member_account_ids = { security = "111111111111" }

  identity_center_instance_arn       = "arn:aws:sso:::instance/ssoins-0000000000000000"
  identity_center_member_account_ids = { security = "111111111111" }

  ec2_report = {
    bucket_arn     = "arn:aws:s3:::tabp-ec2-report-123456789012-ap-northeast-1-an"
    role_arn       = "arn:aws:iam::123456789012:role/ec2-report/tabp-ec2-report"
    key_alias_name = "alias/tabp-ec2-report"
  }

  organization = {
    id                       = "o-exampleorg"
    root_arn                 = "arn:aws:organizations::123456789012:root/o-exampleorg/r-ab12"
    management_account_arn   = "arn:aws:organizations::123456789012:account/o-exampleorg/123456789012"
    member_account_arns      = { security = "arn:aws:organizations::123456789012:account/o-exampleorg/111111111111" }
    organizational_unit_arns = { Security = "arn:aws:organizations::123456789012:ou/o-exampleorg/ou-ab12-11111111" }
    policy_arns              = { deny-leave-and-close = "arn:aws:organizations::123456789012:policy/o-exampleorg/service_control_policy/p-11111111" }
    policy_types             = ["SERVICE_CONTROL_POLICY", "RESOURCE_CONTROL_POLICY"]
  }
}

provider "aws" {
  alias  = "security"
  region = "ap-northeast-1"
}

module "deployment_identity_security" {
  source = "../"

  provision_service = false
  providers = {
    aws = aws.security
  }

  project         = "tabp"
  env             = "security"
  organization_id = "o-abcdefghij"
  github = {
    owner               = "Tomy-ch"
    owner_id            = "182787471"
    repository          = "terraform-aws-admin-boilerplate"
    repository_id       = "1370808564"
    previous_repository = "terraform-aws-boilerplate"
  }
  state_bucket_arn        = "arn:aws:s3:::tabp-security-tfstate-111111111111-ap-northeast-1-an"
  state_key_arn           = "arn:aws:kms:ap-northeast-1:111111111111:key/1234abcd-12ab-34cd-56ef-1234567890ab"
  output_key_arn          = "arn:aws:kms:ap-northeast-1:111111111111:key/5678abcd-12ab-34cd-56ef-1234567890ab"
  plan_output_bucket_arn  = "arn:aws:s3:::tabp-security-tfplan-111111111111-ap-northeast-1-an"
  apply_output_bucket_arn = "arn:aws:s3:::tabp-security-tfapply-111111111111-ap-northeast-1-an"
  break_glass_arns        = ["arn:aws:iam::111111111111:role/break-glass/tabp-break-glass"]
  management_account_id   = "123456789012"
}

provider "aws" {
  alias  = "log_archive"
  region = "ap-northeast-1"
}

module "deployment_identity_log_archive" {
  source = "../"

  provision_service = false
  providers = {
    aws = aws.log_archive
  }

  project                = "tabp"
  env                    = "log-archive"
  audit_evidence_sources = { config_account_ids = ["111111111111", "123456789012", "222222222222", "333333333333", "444444444444", "555555555555"], guardduty_finding_account_ids = ["222222222222", "111111111111", "123456789012", "333333333333", "444444444444", "555555555555", "666666666666"] }
  github = {
    owner               = "Tomy-ch"
    owner_id            = "182787471"
    repository          = "terraform-aws-admin-boilerplate"
    repository_id       = "1370808564"
    previous_repository = "terraform-aws-boilerplate"
  }
  state_bucket_arn        = "arn:aws:s3:::tabp-log-archive-tfstate-222222222222-ap-northeast-1-an"
  state_key_arn           = "arn:aws:kms:ap-northeast-1:222222222222:key/1234abcd-12ab-34cd-56ef-1234567890ab"
  output_key_arn          = "arn:aws:kms:ap-northeast-1:222222222222:key/5678abcd-12ab-34cd-56ef-1234567890ab"
  plan_output_bucket_arn  = "arn:aws:s3:::tabp-log-archive-tfplan-222222222222-ap-northeast-1-an"
  apply_output_bucket_arn = "arn:aws:s3:::tabp-log-archive-tfapply-222222222222-ap-northeast-1-an"
  break_glass_arns        = ["arn:aws:iam::222222222222:role/break-glass/tabp-break-glass"]
  management_account_id   = "123456789012"
}

# 検証の role と掃除の role は sandbox にだけ在る（deployment-identity/ADR-0201 決定23・24）。Policy Test の
# plan.deployment_identity_integration_role と plan.deployment_identity_cleanup_role が見る。
provider "aws" {
  alias  = "sandbox"
  region = "ap-northeast-1"
}

module "deployment_identity_sandbox" {
  source = "../"

  provision_service     = true
  service               = { github = { owner = "acme", owner_id = "182787471", repository = "service", repository_id = "1494671082" }, bucket_names = { state = "tabp-svc-sandbox-tfstate-333333333333-ap-northeast-1-an", plan = "tabp-svc-sandbox-tfplan-333333333333-ap-northeast-1-an", apply = "tabp-svc-sandbox-tfapply-333333333333-ap-northeast-1-an" }, key_alias_names = { state = "alias/tabp-svc-sandbox-tfstate", output = "alias/tabp-svc-sandbox-tfoutput" }, contract_version = "2", state_keys = ["service/terraform.tfstate"], registry_project = "acmesvc" }
  service_state_key_arn = "arn:aws:kms:ap-northeast-1:333333333333:key/aaaa1111-12ab-34cd-56ef-1234567890ab"
  providers = {
    aws = aws.sandbox
  }

  project                     = "tabp"
  env                         = "sandbox"
  image_registry_repositories = ["app"]
  github = {
    owner               = "Tomy-ch"
    owner_id            = "182787471"
    repository          = "terraform-aws-admin-boilerplate"
    repository_id       = "1370808564"
    previous_repository = "terraform-aws-boilerplate"
  }
  state_bucket_arn        = "arn:aws:s3:::tabp-sandbox-tfstate-333333333333-ap-northeast-1-an"
  state_key_arn           = "arn:aws:kms:ap-northeast-1:333333333333:key/1234abcd-12ab-34cd-56ef-1234567890ab"
  output_key_arn          = "arn:aws:kms:ap-northeast-1:333333333333:key/5678abcd-12ab-34cd-56ef-1234567890ab"
  plan_output_bucket_arn  = "arn:aws:s3:::tabp-sandbox-tfplan-333333333333-ap-northeast-1-an"
  apply_output_bucket_arn = "arn:aws:s3:::tabp-sandbox-tfapply-333333333333-ap-northeast-1-an"
  break_glass_arns        = ["arn:aws:iam::333333333333:role/break-glass/tabp-break-glass"]
  management_account_id   = "123456789012"
}

provider "aws" {
  alias  = "dev"
  region = "ap-northeast-1"
}

module "deployment_identity_dev" {
  source = "../"

  provision_service     = true
  service               = { github = { owner = "acme", owner_id = "182787471", repository = "service", repository_id = "1494671082" }, bucket_names = { state = "tabp-svc-dev-tfstate-444444444444-ap-northeast-1-an", plan = "tabp-svc-dev-tfplan-444444444444-ap-northeast-1-an", apply = "tabp-svc-dev-tfapply-444444444444-ap-northeast-1-an" }, key_alias_names = { state = "alias/tabp-svc-dev-tfstate", output = "alias/tabp-svc-dev-tfoutput" }, contract_version = "2", state_keys = ["service/terraform.tfstate"], registry_project = "acmesvc" }
  service_state_key_arn = "arn:aws:kms:ap-northeast-1:444444444444:key/aaaa1111-12ab-34cd-56ef-1234567890ab"
  providers = {
    aws = aws.dev
  }

  project                     = "tabp"
  env                         = "dev"
  image_registry_repositories = ["app"]
  # Policy Test の PLAN-OPS-08 が、移行の Topic の削除の文を plan で検査する（deployment-identity/ADR-0201 決定27）。
  ops_topic_deletions = ["tabp-dev-ops-accept"]
  github = {
    owner               = "Tomy-ch"
    owner_id            = "182787471"
    repository          = "terraform-aws-admin-boilerplate"
    repository_id       = "1370808564"
    previous_repository = "terraform-aws-boilerplate"
  }
  state_bucket_arn        = "arn:aws:s3:::tabp-dev-tfstate-444444444444-ap-northeast-1-an"
  state_key_arn           = "arn:aws:kms:ap-northeast-1:444444444444:key/1234abcd-12ab-34cd-56ef-1234567890ab"
  output_key_arn          = "arn:aws:kms:ap-northeast-1:444444444444:key/5678abcd-12ab-34cd-56ef-1234567890ab"
  plan_output_bucket_arn  = "arn:aws:s3:::tabp-dev-tfplan-444444444444-ap-northeast-1-an"
  apply_output_bucket_arn = "arn:aws:s3:::tabp-dev-tfapply-444444444444-ap-northeast-1-an"
  break_glass_arns        = ["arn:aws:iam::444444444444:role/break-glass/tabp-break-glass"]
  management_account_id   = "123456789012"
  log_archive_account_id  = "222222222222"
}

provider "aws" {
  alias  = "stg"
  region = "ap-northeast-1"
}

module "deployment_identity_stg" {
  source = "../"

  provision_service     = true
  service               = { github = { owner = "acme", owner_id = "182787471", repository = "service", repository_id = "1494671082" }, bucket_names = { state = "tabp-svc-stg-tfstate-555555555555-ap-northeast-1-an", plan = "tabp-svc-stg-tfplan-555555555555-ap-northeast-1-an", apply = "tabp-svc-stg-tfapply-555555555555-ap-northeast-1-an" }, key_alias_names = { state = "alias/tabp-svc-stg-tfstate", output = "alias/tabp-svc-stg-tfoutput" }, contract_version = "2", state_keys = ["service/terraform.tfstate"], registry_project = "acmesvc" }
  service_state_key_arn = "arn:aws:kms:ap-northeast-1:555555555555:key/aaaa1111-12ab-34cd-56ef-1234567890ab"
  providers = {
    aws = aws.stg
  }

  project                     = "tabp"
  env                         = "stg"
  image_registry_repositories = ["app"]
  github = {
    owner               = "Tomy-ch"
    owner_id            = "182787471"
    repository          = "terraform-aws-admin-boilerplate"
    repository_id       = "1370808564"
    previous_repository = "terraform-aws-boilerplate"
  }
  state_bucket_arn        = "arn:aws:s3:::tabp-stg-tfstate-555555555555-ap-northeast-1-an"
  state_key_arn           = "arn:aws:kms:ap-northeast-1:555555555555:key/1234abcd-12ab-34cd-56ef-1234567890ab"
  output_key_arn          = "arn:aws:kms:ap-northeast-1:555555555555:key/5678abcd-12ab-34cd-56ef-1234567890ab"
  plan_output_bucket_arn  = "arn:aws:s3:::tabp-stg-tfplan-555555555555-ap-northeast-1-an"
  apply_output_bucket_arn = "arn:aws:s3:::tabp-stg-tfapply-555555555555-ap-northeast-1-an"
  break_glass_arns        = ["arn:aws:iam::555555555555:role/break-glass/tabp-break-glass"]
  management_account_id   = "123456789012"
}

provider "aws" {
  alias  = "prd"
  region = "ap-northeast-1"
}

module "deployment_identity_prd" {
  source = "../"

  provision_service     = true
  service               = { github = { owner = "acme", owner_id = "182787471", repository = "service", repository_id = "1494671082" }, bucket_names = { state = "tabp-svc-prd-tfstate-666666666666-ap-northeast-1-an", plan = "tabp-svc-prd-tfplan-666666666666-ap-northeast-1-an", apply = "tabp-svc-prd-tfapply-666666666666-ap-northeast-1-an" }, key_alias_names = { state = "alias/tabp-svc-prd-tfstate", output = "alias/tabp-svc-prd-tfoutput" }, contract_version = "2", state_keys = ["service/terraform.tfstate"], registry_project = "acmesvc" }
  service_state_key_arn = "arn:aws:kms:ap-northeast-1:666666666666:key/aaaa1111-12ab-34cd-56ef-1234567890ab"
  providers = {
    aws = aws.prd
  }

  project                     = "tabp"
  env                         = "prd"
  image_registry_repositories = ["app"]
  github = {
    owner               = "Tomy-ch"
    owner_id            = "182787471"
    repository          = "terraform-aws-admin-boilerplate"
    repository_id       = "1370808564"
    previous_repository = "terraform-aws-boilerplate"
  }
  state_bucket_arn        = "arn:aws:s3:::tabp-prd-tfstate-666666666666-ap-northeast-1-an"
  state_key_arn           = "arn:aws:kms:ap-northeast-1:666666666666:key/1234abcd-12ab-34cd-56ef-1234567890ab"
  output_key_arn          = "arn:aws:kms:ap-northeast-1:666666666666:key/5678abcd-12ab-34cd-56ef-1234567890ab"
  plan_output_bucket_arn  = "arn:aws:s3:::tabp-prd-tfplan-666666666666-ap-northeast-1-an"
  apply_output_bucket_arn = "arn:aws:s3:::tabp-prd-tfapply-666666666666-ap-northeast-1-an"
  break_glass_arns        = ["arn:aws:iam::666666666666:role/break-glass/tabp-break-glass"]
  management_account_id   = "123456789012"
}
