# Policy Test の入力を作る（make tf-policy）。GuardDuty の書き出し先の配線を見る package だけが読む（conftest/plan/README.md の「入力」）。
mock_provider "aws" {
  mock_data "aws_caller_identity" {
    defaults = { account_id = "333333333333" }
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
    defaults = { insecure_value = "{\"log-archive\":\"123456789012\",\"security\":\"333333333333\"}" }
  }
  mock_data "aws_kms_key" {
    defaults = { arn = "arn:aws:kms:ap-northeast-1:123456789012:key/abcdef01-2345-6789-abcd-ef0123456789" }
  }
  mock_data "aws_iam_role" {
    defaults = {
      path = "/aws-service-role/management.chatbot.amazonaws.com/"
      arn  = "arn:aws:iam::333333333333:role/aws-service-role/management.chatbot.amazonaws.com/AWSServiceRoleForAWSChatbot"
    }
  }
}

# mock の provider からは import できないので、imports.tf の取り込み先を override する。取り込む値は trail の設定から組まれるので、
# 設定が参照する Log Group と role の ARN を plan で既知にする。
override_resource {
  target          = module.security_tooling.module.cloudtrail_logs.aws_iam_role.this
  override_during = plan
  values          = { arn = "arn:aws:iam::333333333333:role/tabp-security-sec-cloudtrail-logs" }
}

override_resource {
  target          = module.security_tooling.module.config_aggregator.aws_iam_role.this
  override_during = plan
  values          = { arn = "arn:aws:iam::333333333333:role/tabp-security-sec-config-org" }
}

override_resource {
  target          = module.security_tooling.module.log_group.aws_cloudwatch_log_group.this
  override_during = plan
  values          = { arn = "arn:aws:logs:ap-northeast-1:333333333333:log-group:tabp-security-sec-cloudtrail-logs" }
}

override_resource {
  target = module.security_tooling.module.organization_trail.aws_cloudtrail.this
}

override_resource {
  target = module.security_tooling.module.macie.aws_macie2_account.this
}

# account-baseline の配線は account_baseline_wiring.tftest.hcl が見る。
override_data {
  target = data.aws_ssm_parameter.security_contact
  values = { value = "{}" }
}

override_module {
  target = module.account_baseline
}

# security の ops-notification の Topic の ARN を作成の plan で決める。security-tooling の alarm と、GuardDuty の finding の通知の
# target の precondition が、渡された Topic が同じリージョンとアカウントであることをこの値で見る（us-east-1 の Topic を渡すと落ちる）。
override_resource {
  target          = module.ops_notification.module.sns.aws_sns_topic.this
  override_during = plan
  values          = { arn = "arn:aws:sns:ap-northeast-1:333333333333:tabp-security-ops-notification" }
}

override_resource {
  target          = module.ops_notification.module.us_east_1_alarm_topic.aws_sns_topic.this
  override_during = plan
  values          = { arn = "arn:aws:sns:us-east-1:333333333333:tabp-security-ops-notification-us-east-1" }
}

run "policy_input" {
  command = plan
}
