# Policy Test の入力を作る（make tf-policy）。GuardDuty の書き手の配線と ops-migrate の記録の Bucket を見る package だけが読む（conftest/plan/README.md の「入力」）。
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
  mock_data "aws_organizations_organization" {
    defaults = { id = "o-abcdefghij", master_account_id = "222222222222" }
  }
  mock_data "aws_ssm_parameter" {
    defaults = { insecure_value = "{\"log-archive\":\"123456789012\",\"security\":\"333333333333\",\"dev\":\"444444444444\",\"stg\":\"555555555555\",\"prd\":\"666666666666\"}" }
  }
  mock_data "aws_iam_role" {
    defaults = {
      path = "/aws-service-role/management.chatbot.amazonaws.com/"
      arn  = "arn:aws:iam::123456789012:role/aws-service-role/management.chatbot.amazonaws.com/AWSServiceRoleForAWSChatbot"
    }
  }
}

override_data {
  target = data.aws_ssm_parameter.security_contact
  values = { value = "{}" }
}

override_module {
  target = module.account_baseline
}

# 受けの Bucket の Bucket Policy が参照する ARN を plan で決める。
override_resource {
  target          = module.audit_evidence.module.guardduty_landing[0].aws_s3_bucket.this
  override_during = plan
  values = {
    id  = "tabp-log-archive-audit-gd-123456789012-ap-northeast-1-an"
    arn = "arn:aws:s3:::tabp-log-archive-audit-gd-123456789012-ap-northeast-1-an"
  }
}

override_resource {
  target          = module.audit_evidence.module.archive_key.aws_kms_key.this
  override_during = plan
  values          = { arn = "arn:aws:kms:ap-northeast-1:123456789012:key/1234abcd-12ab-34cd-56ef-1234567890ab" }
}

override_resource {
  target          = module.ops_ledger.module.ledger_key.aws_kms_key.this
  override_during = plan
  values          = { arn = "arn:aws:kms:ap-northeast-1:123456789012:key/9999abcd-12ab-34cd-56ef-1234567890ab" }
}

# 2つの記録の Bucket に別々の正規の ID を plan で与え、Object Lock の設定の bucket を実際の参照から決める（PLAN-OPL-01）。
override_resource {
  target          = module.ops_ledger.module.ledger.aws_s3_bucket.this
  override_during = plan
  values = {
    id  = "tabp-log-archive-ops-ledger-123456789012-ap-northeast-1-an"
    arn = "arn:aws:s3:::tabp-log-archive-ops-ledger-123456789012-ap-northeast-1-an"
  }
}

override_resource {
  target          = module.ops_ledger.module.local_ledger[0].aws_s3_bucket.this
  override_during = plan
  values = {
    id  = "tabp-log-archive-ops-local-123456789012-ap-northeast-1-an"
    arn = "arn:aws:s3:::tabp-log-archive-ops-local-123456789012-ap-northeast-1-an"
  }
}

override_resource {
  target          = module.ops_ledger.module.local_ledger_key[0].aws_kms_key.this
  override_during = plan
  values          = { arn = "arn:aws:kms:ap-northeast-1:123456789012:key/8888abcd-12ab-34cd-56ef-1234567890ab" }
}

run "policy_input" {
  command = plan
}
