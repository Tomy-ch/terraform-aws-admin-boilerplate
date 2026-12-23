# Policy Test の入力を作る（make tf-policy）。github-oidc の policy の文書を数える package が読む（conftest/plan/README.md の「入力」）。
# mock の provider からは import できないので、取り込み先をすべて override する。
mock_provider "aws" {
  # policy の文書が参照する ARN を plan で既知にする（conftest/plan/README.md の「入力」）。
  override_during = plan

  mock_data "aws_ssm_parameter" {
    defaults = { value = "{\"security\":\"security@example.com\",\"log-archive\":\"log-archive@example.com\",\"dev\":\"dev@example.com\",\"stg\":\"stg@example.com\",\"prd\":\"prd@example.com\"}" }
  }
  mock_data "aws_caller_identity" {
    defaults = { account_id = "123456789012", arn = "arn:aws:sts::123456789012:assumed-role/tabp-admin-ci-plan/session" }
  }
  mock_data "aws_region" {
    defaults = { region = "ap-northeast-1" }
  }
  mock_data "aws_partition" {
    defaults = { partition = "aws" }
  }
  # 子の OU の parent_id の検査を通す形にする。
  mock_resource "aws_organizations_organization" {
    defaults = {
      id                 = "o-exampleorg"
      arn                = "arn:aws:organizations::123456789012:organization/o-exampleorg"
      master_account_id  = "123456789012"
      master_account_arn = "arn:aws:organizations::123456789012:account/o-exampleorg/123456789012"
      roots              = [{ id = "r-exam", arn = "arn:aws:organizations::123456789012:root/o-exampleorg/r-exam", name = "Root", policy_types = [] }]
    }
  }
  # deployment-identity の入力 organization の validation を通すため、ARN を形のある値にする。
  mock_resource "aws_organizations_organizational_unit" {
    defaults = { id = "ou-exam-abcdefgh", arn = "arn:aws:organizations::123456789012:ou/o-exampleorg/ou-exam-abcdefgh" }
  }
  mock_resource "aws_organizations_account" {
    defaults = { id = "111111111111", arn = "arn:aws:organizations::123456789012:account/o-exampleorg/111111111111" }
  }
  mock_resource "aws_organizations_policy" {
    defaults = { id = "p-abcdefgh", arn = "arn:aws:organizations::123456789012:policy/o-exampleorg/service_control_policy/p-abcdefgh" }
  }
  mock_resource "aws_iam_user" {
    defaults = { arn = "arn:aws:iam::123456789012:user/break-glass/tabp-break-glass" }
  }
  mock_resource "aws_iam_group" {
    defaults = { arn = "arn:aws:iam::123456789012:group/break-glass/tabp-break-glass" }
  }
  mock_resource "aws_iam_role" {
    defaults = { arn = "arn:aws:iam::123456789012:role/tabp-admin-mock" }
  }
  mock_resource "aws_iam_service_linked_role" {
    defaults = { arn = "arn:aws:iam::123456789012:role/aws-service-role/mock.amazonaws.com/AWSServiceRoleForMock" }
  }
  mock_resource "aws_cloudformation_stack_set" {
    defaults = { arn = "arn:aws:cloudformation:ap-northeast-1:123456789012:stackset/tabp-mock:11111111-2222-3333-4444-555555555555" }
  }
  mock_resource "aws_s3_bucket" {
    defaults = { arn = "arn:aws:s3:::tabp-admin-mock-123456789012-ap-northeast-1-an" }
  }
  mock_resource "aws_kms_key" {
    defaults = { arn = "arn:aws:kms:ap-northeast-1:123456789012:key/1234abcd-12ab-34cd-56ef-1234567890ab" }
  }
  mock_resource "aws_kms_alias" {
    defaults = { arn = "arn:aws:kms:ap-northeast-1:123456789012:alias/tabp-admin-mock" }
  }
  mock_resource "aws_ssm_parameter" {
    defaults = { arn = "arn:aws:ssm:ap-northeast-1:123456789012:parameter/tabp/organization-baseline/account-ids" }
  }
  mock_resource "aws_ram_resource_share" {
    defaults = { arn = "arn:aws:ram:ap-northeast-1:123456789012:resource-share/11111111-2222-3333-4444-555555555555" }
  }
  mock_resource "aws_iam_policy" {
    defaults = { arn = "arn:aws:iam::123456789012:policy/tabp-admin-mock" }
  }
  mock_resource "aws_iam_openid_connect_provider" {
    defaults = { arn = "arn:aws:iam::123456789012:oidc-provider/token.actions.githubusercontent.com" }
  }
  mock_resource "aws_organizations_delegated_administrator" {
    defaults = { arn = "arn:aws:organizations::123456789012:account/o-exampleorg/111111111111" }
  }
  mock_resource "aws_cloudtrail_organization_delegated_admin_account" {
    defaults = { arn = "arn:aws:organizations::123456789012:account/o-exampleorg/111111111111" }
  }
  mock_resource "aws_ssoadmin_permission_set" {
    defaults = { arn = "arn:aws:sso:::permissionSet/ssoins-0000000000000000/ps-0000000000000000" }
  }
}

mock_provider "aws" {
  alias = "permission_set_owner"

  # policy の文書が参照する ARN を plan で既知にする（conftest/plan/README.md の「入力」）。
  override_during = plan

  mock_data "aws_ssm_parameter" {
    defaults = { value = "{\"security\":\"security@example.com\",\"log-archive\":\"log-archive@example.com\",\"dev\":\"dev@example.com\",\"stg\":\"stg@example.com\",\"prd\":\"prd@example.com\"}" }
  }
  mock_data "aws_caller_identity" {
    defaults = { account_id = "123456789012", arn = "arn:aws:sts::123456789012:assumed-role/tabp-admin-ci-plan/session" }
  }
  mock_data "aws_region" {
    defaults = { region = "ap-northeast-1" }
  }
  mock_data "aws_partition" {
    defaults = { partition = "aws" }
  }
  # 子の OU の parent_id の検査を通す形にする。
  mock_resource "aws_organizations_organization" {
    defaults = {
      id                 = "o-exampleorg"
      arn                = "arn:aws:organizations::123456789012:organization/o-exampleorg"
      master_account_id  = "123456789012"
      master_account_arn = "arn:aws:organizations::123456789012:account/o-exampleorg/123456789012"
      roots              = [{ id = "r-exam", arn = "arn:aws:organizations::123456789012:root/o-exampleorg/r-exam", name = "Root", policy_types = [] }]
    }
  }
  # deployment-identity の入力 organization の validation を通すため、ARN を形のある値にする。
  mock_resource "aws_organizations_organizational_unit" {
    defaults = { id = "ou-exam-abcdefgh", arn = "arn:aws:organizations::123456789012:ou/o-exampleorg/ou-exam-abcdefgh" }
  }
  mock_resource "aws_organizations_account" {
    defaults = { id = "111111111111", arn = "arn:aws:organizations::123456789012:account/o-exampleorg/111111111111" }
  }
  mock_resource "aws_organizations_policy" {
    defaults = { id = "p-abcdefgh", arn = "arn:aws:organizations::123456789012:policy/o-exampleorg/service_control_policy/p-abcdefgh" }
  }
  mock_resource "aws_iam_user" {
    defaults = { arn = "arn:aws:iam::123456789012:user/break-glass/tabp-break-glass" }
  }
  mock_resource "aws_iam_group" {
    defaults = { arn = "arn:aws:iam::123456789012:group/break-glass/tabp-break-glass" }
  }
  mock_resource "aws_iam_role" {
    defaults = { arn = "arn:aws:iam::123456789012:role/tabp-admin-mock" }
  }
  mock_resource "aws_iam_service_linked_role" {
    defaults = { arn = "arn:aws:iam::123456789012:role/aws-service-role/mock.amazonaws.com/AWSServiceRoleForMock" }
  }
  mock_resource "aws_cloudformation_stack_set" {
    defaults = { arn = "arn:aws:cloudformation:ap-northeast-1:123456789012:stackset/tabp-mock:11111111-2222-3333-4444-555555555555" }
  }
  mock_resource "aws_s3_bucket" {
    defaults = { arn = "arn:aws:s3:::tabp-admin-mock-123456789012-ap-northeast-1-an" }
  }
  mock_resource "aws_kms_key" {
    defaults = { arn = "arn:aws:kms:ap-northeast-1:123456789012:key/1234abcd-12ab-34cd-56ef-1234567890ab" }
  }
  mock_resource "aws_kms_alias" {
    defaults = { arn = "arn:aws:kms:ap-northeast-1:123456789012:alias/tabp-admin-mock" }
  }
  mock_resource "aws_ssm_parameter" {
    defaults = { arn = "arn:aws:ssm:ap-northeast-1:123456789012:parameter/tabp/organization-baseline/account-ids" }
  }
  mock_resource "aws_ram_resource_share" {
    defaults = { arn = "arn:aws:ram:ap-northeast-1:123456789012:resource-share/11111111-2222-3333-4444-555555555555" }
  }
  mock_resource "aws_iam_policy" {
    defaults = { arn = "arn:aws:iam::123456789012:policy/tabp-admin-mock" }
  }
  mock_resource "aws_iam_openid_connect_provider" {
    defaults = { arn = "arn:aws:iam::123456789012:oidc-provider/token.actions.githubusercontent.com" }
  }
  mock_resource "aws_organizations_delegated_administrator" {
    defaults = { arn = "arn:aws:organizations::123456789012:account/o-exampleorg/111111111111" }
  }
  mock_resource "aws_cloudtrail_organization_delegated_admin_account" {
    defaults = { arn = "arn:aws:organizations::123456789012:account/o-exampleorg/111111111111" }
  }
  mock_resource "aws_ssoadmin_permission_set" {
    defaults = { arn = "arn:aws:sso:::permissionSet/ssoins-0000000000000000/ps-0000000000000000" }
  }
}

# Identity Center のインスタンスと主体の ID は、人が有効にして置くもので、mock の provider は持たない。
override_data {
  target          = module.organization_baseline.module.access[0].data.aws_ssoadmin_instances.this
  override_during = plan
  values          = { arns = ["arn:aws:sso:::instance/ssoins-0000000000000000"], identity_store_ids = ["d-0000000000"] }
}

override_data {
  target          = module.organization_baseline.module.access[0].data.aws_ssm_parameter.principals
  override_during = plan
  values          = { value = "{\"users\":{\"owner\":\"00000000-0000-0000-0000-000000000001\"},\"groups\":{\"operators\":\"00000000-0000-0000-0000-000000000002\",\"auditors\":\"00000000-0000-0000-0000-000000000003\"}}" }
}

# state の鍵の Key Policy の precondition（同じアカウントの role）を plan で評価させるため、role の ARN を既知の値にする。
override_resource {
  target          = module.deployment_identity.module.github_oidc.aws_iam_role.this["plan"]
  override_during = plan
  values          = { arn = "arn:aws:iam::123456789012:role/tabp-admin-ci-plan" }
}

override_resource {
  target          = module.deployment_identity.module.github_oidc.aws_iam_role.apply_identity
  override_during = plan
  values          = { arn = "arn:aws:iam::123456789012:role/tabp-admin-ci-apply-identity" }
}

override_resource {
  target          = module.deployment_identity.module.github_oidc.aws_iam_role.this["unlock_identity"]
  override_during = plan
  values          = { arn = "arn:aws:iam::123456789012:role/tabp-admin-ci-unlock-identity" }
}

override_resource {
  target          = module.deployment_identity.module.github_oidc.aws_iam_role.this["ops_plan"]
  override_during = plan
  values          = { arn = "arn:aws:iam::123456789012:role/tabp-admin-ci-ops-plan" }
}

override_resource {
  target          = module.deployment_identity.module.github_oidc.aws_iam_role.this["ops_apply"]
  override_during = plan
  values          = { arn = "arn:aws:iam::123456789012:role/tabp-admin-ci-ops-apply" }
}

override_resource {
  target          = module.deployment_identity.module.github_oidc.aws_iam_role.this["ops_verify"]
  override_during = plan
  values          = { arn = "arn:aws:iam::123456789012:role/tabp-admin-ci-ops-verify" }
}

# state Bucket は import の取り込み先なので override で与える。出力の Bucket は、deployment_identity の
# plan_output_bucket_arn の validation を通すため、ARN だけ形のある値にする。
override_resource {
  target          = module.state_backend.module.s3.aws_s3_bucket.this
  override_during = plan
  values          = { arn = "arn:aws:s3:::tabp-admin-tfstate-123456789012-ap-northeast-1-an" }
}

override_resource {
  target          = module.state_backend.module.plan_output.aws_s3_bucket.this
  override_during = plan
  values          = { arn = "arn:aws:s3:::tabp-admin-tfplan-123456789012-ap-northeast-1-an" }
}

override_resource {
  target          = module.state_backend.module.s3.aws_s3_bucket_public_access_block.this
  override_during = plan
}

override_resource {
  target          = module.state_backend.module.s3.aws_s3_bucket_ownership_controls.this
  override_during = plan
}

override_resource {
  target          = module.state_backend.module.s3.aws_s3_bucket_versioning.this
  override_during = plan
}

# 段2 の記録の鍵の読み（repository-wide/ADR-0605 決定10）。鍵を探す ID はアカウントの ID の一覧の parameter から読み、
# 返った鍵は organization_baseline の log-archive のアカウントの有効な鍵にする。
override_data {
  target          = data.aws_ssm_parameter.account_ids[0]
  override_during = plan
  values          = { insecure_value = "{\"log-archive\":\"111111111111\"}" }
}

override_data {
  target          = module.deployment_identity.data.aws_kms_key.ops_ledger[0]
  override_during = plan
  values          = { arn = "arn:aws:kms:ap-northeast-1:111111111111:key/abcdef01-2345-6789-abcd-ef0123456789", aws_account_id = "111111111111", enabled = true, key_state = "Enabled" }
}

run "policy_input" {
  command = plan

  # 段1 では parameter を読まない（新しい組織の初回の apply の前には無い）。
  assert {
    condition     = length(data.aws_ssm_parameter.account_ids) == (local.ops_ledger_key_lookup ? 1 : 0)
    error_message = "アカウントの ID の一覧の parameter の読みが、ops-migrate の段（local.ops_ledger_key_lookup）に結び付いていません。"
  }
}

override_resource {
  target          = module.deployment_identity.module.github_oidc.aws_iam_policy.governance_read
  override_during = plan
  values          = { arn = "arn:aws:iam::123456789012:policy/tabp-admin-ci-governance-read" }
}

override_resource {
  target          = module.deployment_identity.module.github_oidc.aws_iam_policy.governance_read_2
  override_during = plan
  values          = { arn = "arn:aws:iam::123456789012:policy/tabp-admin-ci-governance-read-2" }
}

override_resource {
  target          = module.deployment_identity.module.github_oidc.aws_iam_policy.governance_read_3
  override_during = plan
  values          = { arn = "arn:aws:iam::123456789012:policy/tabp-admin-ci-governance-read-3" }
}

override_resource {
  target          = module.deployment_identity.module.github_oidc.aws_iam_policy.workload_read
  override_during = plan
  values          = { arn = "arn:aws:iam::123456789012:policy/tabp-admin-ci-apply-workload-read" }
}

override_resource {
  target          = module.deployment_identity.module.github_oidc.aws_iam_policy.workload_read_2
  override_during = plan
  values          = { arn = "arn:aws:iam::123456789012:policy/tabp-admin-ci-apply-workload-read-2" }
}
