# permission set をどちらの provider が作ったかを、provider ごとの mock の値で見分ける。ほかの test file の permission set の ARN の
# override を持たない。
mock_provider "aws" {
  mock_data "aws_ssoadmin_instances" {
    defaults = { arns = ["arn:aws:sso:::instance/ssoins-0000000000000000"], identity_store_ids = ["d-0000000000"] }
  }
  mock_data "aws_ssm_parameter" {
    defaults = { value = "{\"users\":{\"owner\":\"00000000-0000-0000-0000-000000000001\"},\"groups\":{\"operators\":\"0000000000-00000000-0000-0000-0000-000000000002\"}}" }
  }
  mock_resource "aws_ssoadmin_permission_set" {
    defaults = { arn = "arn:aws:sso:::permissionSet/ssoins-0000000000000000/ps-00000000000000d0", created_date = "default-provider" }
  }
}

mock_provider "aws" {
  alias = "permission_set_owner"

  mock_resource "aws_ssoadmin_permission_set" {
    defaults = { arn = "arn:aws:sso:::permissionSet/ssoins-0000000000000000/ps-00000000000000a0", created_date = "permission-set-owner-provider" }
  }


  mock_data "aws_ssoadmin_instances" {
    defaults = { arns = ["arn:aws:sso:::instance/ssoins-0000000000000000"], identity_store_ids = ["d-0000000000"] }
  }
  mock_data "aws_ssm_parameter" {
    defaults = { value = "{\"users\":{\"owner\":\"00000000-0000-0000-0000-000000000001\"},\"groups\":{\"operators\":\"0000000000-00000000-0000-0000-0000-000000000002\"}}" }
  }
}

variables {
  project               = "tabp"
  partition             = "aws"
  management_account_id = "111111111111"
  manage_role_arn       = "arn:aws:iam::111111111111:role/tabp-admin-ci-apply-identity"
  member_account_ids    = { security = "222222222222", "log-archive" = "333333333333" }
  management_assignments = [
    { permission_set = "organization_admin", user = "owner" },
    { permission_set = "read_only", user = "owner" },
  ]
  member_assignments = [
    { account = "security", permission_set = "read_only", group = "operators" },
    { account = "log-archive", permission_set = "support", group = "operators" },
  ]
  bootstrap_bucket_arns = [
    "arn:aws:s3:::tabp-admin-tfstate-111111111111-ap-northeast-1-an",
    "arn:aws:s3:::tabp-admin-tfplan-111111111111-ap-northeast-1-an",
    "arn:aws:s3:::tabp-admin-tfapply-111111111111-ap-northeast-1-an",
  ]
  state_key_arn  = "arn:aws:kms:ap-northeast-1:111111111111:key/00000000-0000-0000-0000-000000000000"
  output_key_arn = "arn:aws:kms:ap-northeast-1:111111111111:key/5678abcd-0000-0000-0000-000000000000"
  used_regions   = ["us-east-1", "eu-west-1"]
}

# permission set だけを、所有の tag を既定の tag に持つ provider の別名で作る（organization-baseline/ADR-0204 決定1）。
run "permission_sets_use_owner_provider" {
  command = apply

  assert {
    condition     = length(aws_ssoadmin_permission_set.this) == 6 && alltrue([for p in aws_ssoadmin_permission_set.this : p.created_date == "permission-set-owner-provider"])
    error_message = "permission set が provider の別名 permission_set_owner で作られていません。"
  }
}
