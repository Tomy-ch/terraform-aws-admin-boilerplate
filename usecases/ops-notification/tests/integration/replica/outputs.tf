output "region" {
  description = "複製を置いた provider の region。"
  value       = data.aws_region.current.region
}

output "topic_name" {
  description = "複製の Topic の名前。"
  value       = aws_sns_topic.home.name
}

output "east_topic_name" {
  description = "複製の us-east-1 の Topic の名前。"
  value       = aws_sns_topic.east.name
}

output "key_arn" {
  description = "複製の Topic を暗号化する鍵の ARN。"
  value       = aws_kms_key.home.arn
}

output "key_id" {
  description = "複製の Topic を暗号化する鍵の ID。"
  value       = aws_kms_key.home.key_id
}

output "east_key_arn" {
  description = "複製の us-east-1 の Topic を暗号化する鍵の ARN。"
  value       = aws_kms_key.east.arn
}

output "east_key_id" {
  description = "複製の us-east-1 の Topic を暗号化する鍵の ID。"
  value       = aws_kms_key.east.key_id
}

output "alias_name" {
  description = "複製の Topic の鍵の alias の名前。"
  value       = aws_kms_alias.home.name
}

output "east_alias_name" {
  description = "複製の us-east-1 の Topic の鍵の alias の名前。"
  value       = aws_kms_alias.east.name
}

output "heartbeat_role_name" {
  description = "複製の心拍の role の名前。"
  value       = aws_iam_role.heartbeat.name
}

output "chat_role_name" {
  description = "複製の channel role の名前。"
  value       = aws_iam_role.chat.name
}

output "chat_policy_name" {
  description = "複製の読み取りの policy の名前。"
  value       = aws_iam_policy.chat_read.name
}

output "group_name" {
  description = "複製の心拍の schedule group の名前。"
  value       = aws_scheduler_schedule_group.home.name
}

output "east_group_name" {
  description = "複製の us-east-1 の心拍の schedule group の名前。"
  value       = aws_scheduler_schedule_group.east.name
}

output "schedule_name" {
  description = "複製の心拍の schedule の名前。"
  value       = aws_scheduler_schedule.home.name
}

output "east_schedule_name" {
  description = "複製の us-east-1 の心拍の schedule の名前。"
  value       = aws_scheduler_schedule.east.name
}

# 正本との照合専用。期待残存の宣言には登録しない。
output "copied_policies" {
  description = "本体の module から写した文書（JSON の文字列）。key は文書の持ち主と種類。"
  value = {
    home_key     = aws_kms_key_policy.home.policy
    home_topic   = aws_sns_topic_policy.home.policy
    east_key     = aws_kms_key_policy.east.policy
    east_topic   = aws_sns_topic_policy.east.policy
    heartbeat    = aws_iam_role_policy.heartbeat.policy
    heartbeat_tp = aws_iam_role.heartbeat.assume_role_policy
    chat_tp      = aws_iam_role.chat.assume_role_policy
    chat_read    = aws_iam_policy.chat_read.policy
  }
}

# 正本との照合専用。期待残存の宣言には登録しない。認可の要求を変える設定（鍵の仕様と rotation、Topic の設定、schedule の設定と本文、
# role の上限）。
output "copied_settings" {
  description = "本体の module から写した設定。key は持ち主。"
  value = {
    for k, v in {
      home_key = aws_kms_key.home, east_key = aws_kms_key.east
      } : k => {
      key_usage = v.key_usage, spec = v.customer_master_key_spec, multi_region = v.multi_region, enabled = v.is_enabled,
      rotation  = v.enable_key_rotation, rotation_days = v.rotation_period_in_days, deletion_days = v.deletion_window_in_days,
      bypass    = v.bypass_policy_lockout_safety_check
    }
  }
}

output "copied_topics" {
  description = "本体の module から写した Topic の設定。key は持ち主。"
  value = {
    for k, v in { home = aws_sns_topic.home, east = aws_sns_topic.east } : k => {
      fifo             = v.fifo_topic, signature_version = v.signature_version, tracing = v.tracing_config
    }
  }
}

output "copied_schedules" {
  description = "本体の module から写した schedule の設定と本文。key は持ち主。"
  value = {
    for k, v in { home = aws_scheduler_schedule.home, east = aws_scheduler_schedule.east } : k => {
      expression       = v.schedule_expression, timezone = v.schedule_expression_timezone, state = v.state, after = v.action_after_completion,
      window           = one(v.flexible_time_window).mode, input = one(v.target).input,
      retry            = { age = one(one(v.target).retry_policy).maximum_event_age_in_seconds, attempts = one(one(v.target).retry_policy).maximum_retry_attempts }
    }
  }
}

output "copied_roles" {
  description = "本体の module から写した role の上限。key は持ち主。"
  value       = { heartbeat = aws_iam_role.heartbeat.max_session_duration, chat = aws_iam_role.chat.max_session_duration }
}
