# fixture の写しを、本体の module が同じ入力から組むものと比べる。ARN は mock の値を runs で揃え、Topic・schedule group は
# region ごとに違う値にして取り違えを拾う。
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
  mock_data "aws_iam_role" {
    defaults = {
      path = "/aws-service-role/management.chatbot.amazonaws.com/"
      arn  = "arn:aws:iam::123456789012:role/aws-service-role/management.chatbot.amazonaws.com/AWSServiceRoleForAWSChatbot"
    }
  }
  # 心拍の role は runs で上書きし、channel role と違う ARN にする（Key Policy の principal の取り違えを拾う）。
  mock_resource "aws_iam_role" {
    defaults = { arn = "arn:aws:iam::123456789012:role/itonab-sandbox-ops-chat" }
  }
  mock_resource "aws_iam_policy" {
    defaults = { arn = "arn:aws:iam::123456789012:policy/itonab-sandbox-ops-chat-read" }
  }
  mock_resource "aws_kms_key" {
    defaults = {
      arn    = "arn:aws:kms:ap-northeast-1:123456789012:key/1234abcd-12ab-34cd-56ef-1234567890ab"
      key_id = "1234abcd-12ab-34cd-56ef-1234567890ab"
    }
  }
}

variables {
  project                  = "itonab"
  permissions_boundary_arn = "arn:aws:iam::123456789012:policy/tabp-sandbox-ci-integration-boundary"

  topic_arn      = "arn:aws:sns:ap-northeast-1:123456789012:itonab-sandbox-ops-notification"
  east_topic_arn = "arn:aws:sns:us-east-1:123456789012:itonab-sandbox-ops-notification-us-east-1"
  group_arn      = "arn:aws:scheduler:ap-northeast-1:123456789012:schedule-group/itonab-sandbox-ops-heartbeat"
  east_group_arn = "arn:aws:scheduler:us-east-1:123456789012:schedule-group/itonab-sandbox-ops-us-east-1"
  heartbeat_arn  = "arn:aws:iam::123456789012:role/itonab-sandbox-ops-heartbeat"

  # 本体の module に渡す入力。root の値と同じことは run "root_composes_like_the_fixture" が見る。
  publishers = ["budgets", "cloudwatch", "costalerts", "events"]
}

run "fixture" {
  command = apply

  override_resource {
    target = aws_iam_role.heartbeat
    values = { arn = "arn:aws:iam::123456789012:role/itonab-sandbox-ops-heartbeat" }
  }

  override_resource {
    target = aws_sns_topic.home
    values = { arn = "arn:aws:sns:ap-northeast-1:123456789012:itonab-sandbox-ops-notification" }
  }

  override_resource {
    target = aws_sns_topic.east
    values = { arn = "arn:aws:sns:us-east-1:123456789012:itonab-sandbox-ops-notification-us-east-1" }
  }

  override_resource {
    target = aws_scheduler_schedule_group.home
    values = { arn = "arn:aws:scheduler:ap-northeast-1:123456789012:schedule-group/itonab-sandbox-ops-heartbeat" }
  }

  override_resource {
    target = aws_scheduler_schedule_group.east
    values = { arn = "arn:aws:scheduler:us-east-1:123456789012:schedule-group/itonab-sandbox-ops-us-east-1" }
  }
}

# root と同じ users（心拍の role の SNS 経由と、4つの送り手）を modules/kms に渡す（usecases/ops-notification/main.tf の local.key_users）。
run "home_key_matches_modules_kms" {
  command = apply

  module {
    source = "../../../../../modules/kms"
  }

  variables {
    name = trimprefix(run.fixture.alias_name, "alias/")
    users = {
      roles    = [{ arn = var.heartbeat_arn, via = "sns", access = "read-write", topics = [run.fixture.topic_name] }]
      services = { sns = [{ topic = run.fixture.topic_name, publishers = var.publishers }] }
    }
  }

  assert {
    condition     = jsondecode(output.key_policy) == jsondecode(run.fixture.copied_policies.home_key)
    error_message = "fixture の provider の region の鍵の Key Policy が、modules/kms に root と同じ users を渡したときの文書と違います。"
  }

  assert {
    condition = {
      key_usage     = aws_kms_key.this.key_usage, spec = aws_kms_key.this.customer_master_key_spec, multi_region = aws_kms_key.this.multi_region,
      enabled       = aws_kms_key.this.is_enabled, rotation = aws_kms_key.this.enable_key_rotation, rotation_days = aws_kms_key.this.rotation_period_in_days,
      deletion_days = aws_kms_key.this.deletion_window_in_days, bypass = aws_kms_key.this.bypass_policy_lockout_safety_check
    } == run.fixture.copied_settings.home_key
    error_message = "fixture の provider の region の鍵の設定が、modules/kms の鍵と違います。"
  }
}

run "home_topic_matches_modules_sns" {
  command = apply

  module {
    source = "../../../../../modules/sns"
  }

  override_resource {
    target = aws_sns_topic.this
    values = { arn = "arn:aws:sns:ap-northeast-1:123456789012:itonab-sandbox-ops-notification" }
  }

  variables {
    name                  = run.fixture.topic_name
    kms_key_arn           = run.fixture.key_arn
    publishers            = var.publishers
    publisher_name_prefix = "${var.project}-"
  }

  assert {
    condition     = jsondecode(aws_sns_topic_policy.this.policy) == jsondecode(run.fixture.copied_policies.home_topic)
    error_message = "fixture の Topic Policy が、modules/sns に root と同じ送り手と送り手の名前の接頭辞 <project>- を渡したときの文書と違います。"
  }

  assert {
    condition = {
      fifo = aws_sns_topic.this.fifo_topic, signature_version = aws_sns_topic.this.signature_version, tracing = aws_sns_topic.this.tracing_config
    } == run.fixture.copied_topics.home
    error_message = "fixture の Topic の設定が、modules/sns の Topic と違います。"
  }
}

run "east_matches_us_east_1_topic" {
  command = apply

  module {
    source = "../../../../../usecases/ops-notification/internal/us-east-1-topic"
  }

  override_resource {
    target = aws_sns_topic.this
    values = { arn = "arn:aws:sns:us-east-1:123456789012:itonab-sandbox-ops-notification-us-east-1" }
  }

  variables {
    name               = run.fixture.east_topic_name
    heartbeat_role_arn = var.heartbeat_arn
    alarm_name_prefix  = "${var.project}-"
  }

  assert {
    condition     = jsondecode(output.key_policy) == jsondecode(run.fixture.copied_policies.east_key)
    error_message = "fixture の us-east-1 の鍵の Key Policy が、internal/us-east-1-topic に root と同じ入力を渡したときの文書と違います。"
  }

  assert {
    condition     = jsondecode(output.topic_policy) == jsondecode(run.fixture.copied_policies.east_topic)
    error_message = "fixture の us-east-1 の Topic Policy が、internal/us-east-1-topic の文書と違います。"
  }

  assert {
    condition = {
      key_usage     = aws_kms_key.this.key_usage, spec = aws_kms_key.this.customer_master_key_spec, multi_region = aws_kms_key.this.multi_region,
      enabled       = aws_kms_key.this.is_enabled, rotation = aws_kms_key.this.enable_key_rotation, rotation_days = aws_kms_key.this.rotation_period_in_days,
      deletion_days = aws_kms_key.this.deletion_window_in_days, bypass = aws_kms_key.this.bypass_policy_lockout_safety_check
    } == run.fixture.copied_settings.east_key
    error_message = "fixture の us-east-1 の鍵の設定が、internal/us-east-1-topic の鍵と違います。"
  }

  assert {
    condition = {
      fifo = aws_sns_topic.this.fifo_topic, signature_version = aws_sns_topic.this.signature_version, tracing = aws_sns_topic.this.tracing_config
    } == run.fixture.copied_topics.east
    error_message = "fixture の us-east-1 の Topic の設定が、internal/us-east-1-topic の Topic と違います。"
  }
}

run "heartbeat_matches_internal_heartbeat" {
  command = apply

  module {
    source = "../../../../../usecases/ops-notification/internal/heartbeat"
  }

  override_resource {
    target = aws_iam_role.this
    values = { arn = "arn:aws:iam::123456789012:role/itonab-sandbox-ops-heartbeat" }
  }

  override_resource {
    target = aws_scheduler_schedule_group.this
    values = { arn = "arn:aws:scheduler:ap-northeast-1:123456789012:schedule-group/itonab-sandbox-ops-heartbeat" }
  }

  override_resource {
    target = aws_scheduler_schedule_group.us_east_1
    values = { arn = "arn:aws:scheduler:us-east-1:123456789012:schedule-group/itonab-sandbox-ops-us-east-1" }
  }

  variables {
    name                     = run.fixture.heartbeat_role_name
    us_east_1_name           = run.fixture.east_group_name
    env                      = "sandbox"
    topic_arn                = var.topic_arn
    us_east_1_topic_arn      = var.east_topic_arn
    permissions_boundary_arn = var.permissions_boundary_arn
  }

  assert {
    condition     = jsondecode(aws_iam_role.this.assume_role_policy) == jsondecode(run.fixture.copied_policies.heartbeat_tp)
    error_message = "fixture の心拍の role の信頼が、internal/heartbeat の文書と違います。"
  }

  assert {
    condition     = jsondecode(aws_iam_role_policy.this.policy) == jsondecode(run.fixture.copied_policies.heartbeat)
    error_message = "fixture の心拍の role の inline の policy が、internal/heartbeat の文書と違います。"
  }

  assert {
    condition = { for k, v in { home = aws_scheduler_schedule.this, east = aws_scheduler_schedule.us_east_1[0] } : k => {
      expression = v.schedule_expression, timezone = v.schedule_expression_timezone, state = v.state, after = v.action_after_completion,
      window     = one(v.flexible_time_window).mode, input = one(v.target).input,
      retry      = { age = one(one(v.target).retry_policy).maximum_event_age_in_seconds, attempts = one(one(v.target).retry_policy).maximum_retry_attempts }
    } } == run.fixture.copied_schedules
    error_message = "fixture の2つの schedule の設定か本文が、internal/heartbeat の schedule と違います。"
  }

  assert {
    condition     = aws_iam_role.this.max_session_duration == run.fixture.copied_roles.heartbeat
    error_message = "fixture の心拍の role の上限が、internal/heartbeat の role と違います。"
  }
}

run "chat_iam_matches_internal_chat_slack" {
  command = plan

  module {
    source = "../../../../../usecases/ops-notification/internal/chat-slack"
  }

  variables {
    name                     = run.fixture.chat_role_name
    slack                    = { team_id = "T07EA123LEP", channel_id = "C07EZ1ABC23" }
    topic_arn                = var.topic_arn
    us_east_1                = { topic_arn = var.east_topic_arn }
    permissions_boundary_arn = var.permissions_boundary_arn
  }

  assert {
    condition     = aws_iam_policy.read.name == run.fixture.chat_policy_name && jsondecode(aws_iam_policy.read.policy) == jsondecode(run.fixture.copied_policies.chat_read)
    error_message = "fixture の読み取りの policy の名前か文書が、internal/chat-slack の policy と違います。"
  }

  assert {
    condition     = jsondecode(aws_iam_role.this.assume_role_policy) == jsondecode(run.fixture.copied_policies.chat_tp)
    error_message = "fixture の channel role の信頼が、internal/chat-slack の文書と違います。"
  }

  assert {
    condition     = aws_iam_role.this.max_session_duration == run.fixture.copied_roles.chat
    error_message = "fixture の channel role の上限が、internal/chat-slack の role と違います。"
  }
}

# 上の runs が本体の module に渡した名前と入力が、root の組み立て（usecases/ops-notification/main.tf）と同じこと。root の
# Key Policy と us-east-1 の文書も、fixture の写しと比べる。
run "root_composes_like_the_fixture" {
  command = plan

  module {
    source = "../../.."
  }

  variables {
    env                         = "sandbox"
    chat                        = { slack = { team_id = "T07EA123LEP", channel_id = "C07EZ1ABC23" } }
    notify_global_metric_alarms = true
  }

  assert {
    condition = [local.topic_name, local.us_east_1_topic_name, local.heartbeat_args.name, local.heartbeat_args.us_east_1_name, local.chat_args.name] == [
      run.fixture.topic_name, run.fixture.east_topic_name, run.fixture.heartbeat_role_name, run.fixture.east_group_name, run.fixture.chat_role_name,
    ]
    error_message = "root の Topic・心拍・channel role の名前が、fixture の名前と違います。"
  }

  assert {
    condition     = local.sns_args.publishers == toset(var.publishers) && local.sns_args.publisher_name_prefix == "${var.project}-" && local.sns_args.name == run.fixture.topic_name
    error_message = "root の送り手か送り手の名前の接頭辞が、上の runs が本体の module に渡した値と違います。"
  }

  assert {
    condition = local.key_users == {
      roles    = [{ arn = var.heartbeat_arn, via = "sns", access = "read-write", topics = [run.fixture.topic_name] }]
      services = { sns = [{ topic = run.fixture.topic_name, publishers = toset(var.publishers) }] }
    }
    error_message = "root の鍵の利用者が、上の run が modules/kms に渡した値と違います。"
  }

  # modules/sns は Topic Policy を出力しないので、root が渡す値（上の assert）と、それを渡した modules/sns の文書（run
  # "home_topic_matches_modules_sns"）で照らす。
  assert {
    condition     = jsondecode(module.kms.key_policy) == jsondecode(run.fixture.copied_policies.home_key)
    error_message = "root の provider の region の Key Policy が、fixture の写しと違います。"
  }

  assert {
    condition     = jsondecode(module.us_east_1_alarm_topic[0].key_policy) == jsondecode(run.fixture.copied_policies.east_key) && jsondecode(module.us_east_1_alarm_topic[0].topic_policy) == jsondecode(run.fixture.copied_policies.east_topic)
    error_message = "root の us-east-1 の Key Policy か Topic Policy が、fixture の写しと違います。"
  }
}
