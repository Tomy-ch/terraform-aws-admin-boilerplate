# kics-scan disable=7ebc9038-0bde-479a-acc4-6ed7b6758899,e592a0c5-5bdb-414c-9066-5dba7cdea370,e39f87f5-0abf-488b-864c-63ee1f588140
# 7ebc9038（鍵の inline の policy）: Key Policy は aws_kms_key_policy が持つ。inline と併用すると互いに上書きする（AWS Provider の aws_kms_key の NOTE）。撤回: KICS が aws_kms_key_policy の文書を見るようになったとき。
# e592a0c5（IAM Access Analyzer）: KICS はファイルごとに analyzer の宣言を求める。analyzer はアカウント単位の統制で account-baseline が持ち、この fixture は作らない。撤回: KICS がファイルの外の宣言を数えるようになったとき。
# e39f87f5（S3 の通知）: SNS の Topic を持つファイルに aws_s3_bucket_notification が無いことを落とす。この Topic は S3 のイベントの送り先ではない。撤回: KICS がこの query を通知の送り先を持つ Bucket に限ったとき。

# fixture は usecase の root を呼べず（root は us-west-2 に Chatbot の構成を作り、検証の role の要求は使うリージョンの外の拒否に
# 当たる）、internal も呼べない（ADR-0102 決定12）。本体の module と同じ名前・設定・接続を、ここで直に組む。Chatbot の構成は作らない。
# 本体との照合は tests/ が持つ。
locals {
  account   = data.aws_caller_identity.current.account_id
  region    = data.aws_region.current.region
  partition = data.aws_partition.current.partition
  east      = "us-east-1"

  # 名前は usecases/ops-notification/main.tf の local（env は sandbox）と同じ。
  name_prefix    = "${var.project}-sandbox"
  topic_name     = "${local.name_prefix}-ops-notification"
  east_topic     = "${local.topic_name}-us-east-1"
  heartbeat_name = "${local.name_prefix}-ops-heartbeat"
  east_heartbeat = "${local.name_prefix}-ops-us-east-1"
  chat_name      = "${local.name_prefix}-ops-chat"

  topic_arn          = "arn:${local.partition}:sns:${local.region}:${local.account}:${local.topic_name}"
  east_topic_arn     = "arn:${local.partition}:sns:${local.east}:${local.account}:${local.east_topic}"
  heartbeat_role_arn = "arn:${local.partition}:iam::${local.account}:role/${local.heartbeat_name}"
  publisher_prefix   = "${var.project}-"

  # 鍵の管理文の正本は modules/kms/policy.tf の AccountKeyAdministration。
  key_administration = {
    Sid       = "AccountKeyAdministration"
    Effect    = "Allow"
    Principal = { AWS = "arn:${local.partition}:iam::${local.account}:root" }
    Action = [
      "kms:CancelKeyDeletion", "kms:CreateAlias", "kms:DeleteAlias", "kms:DescribeKey", "kms:DisableKey", "kms:DisableKeyRotation",
      "kms:EnableKey", "kms:EnableKeyRotation", "kms:GetKeyPolicy", "kms:GetKeyRotationStatus", "kms:ListGrants", "kms:ListKeyPolicies",
      "kms:ListResourceTags", "kms:PutKeyPolicy", "kms:RevokeGrant", "kms:RotateKeyOnDemand", "kms:ScheduleKeyDeletion",
      "kms:TagResource", "kms:UntagResource", "kms:UpdateAlias", "kms:UpdateKeyDescription",
    ]
    Resource = "*"
  }

  # modules/kms との照合は tests/policies.tftest.hcl の home_key_policy_matches_modules_kms。
  home_key_policy = jsonencode({
    Version = "2012-10-17"
    Statement = concat(
      [local.key_administration],
      [{
        Sid       = "RolesViaSns0"
        Effect    = "Allow"
        Principal = { AWS = [local.heartbeat_role_arn] }
        Action    = ["kms:Decrypt", "kms:GenerateDataKey*"]
        Resource  = "*"
        Condition = { StringEquals = {
          "kms:ViaService"                         = "sns.${local.region}.amazonaws.com"
          "kms:EncryptionContext:aws:sns:topicArn" = [local.topic_arn]
        } }
      }],
      [for p in ["budgets", "cloudwatch", "costalerts"] : {
        Sid       = { budgets = "SnsPublisherBudgets", cloudwatch = "SnsPublisherCloudWatch", costalerts = "SnsPublisherCostAlerts" }[p]
        Effect    = "Allow"
        Principal = { Service = "${p}.amazonaws.com" }
        Action    = ["kms:Decrypt", "kms:GenerateDataKey*"]
        Resource  = "*"
        Condition = { StringEquals = { "aws:SourceAccount" = local.account } }
      }],
      [{
        Sid       = "SnsPublisherEvents"
        Effect    = "Allow"
        Principal = { Service = "events.amazonaws.com" }
        Action    = ["kms:Decrypt", "kms:GenerateDataKey*"]
        Resource  = "*"
        Condition = { StringEquals = { "kms:EncryptionContext:aws:sns:topicArn" = [local.topic_arn] } }
      }],
    )
  })

  # modules/sns との照合は tests/policies.tftest.hcl の home_topic_policy_matches_modules_sns。
  home_topic_policy = jsonencode({
    Version = "2012-10-17"
    Statement = concat(
      [{
        Sid       = "DenyInsecureTransport"
        Effect    = "Deny"
        Principal = "*"
        Action    = "sns:Publish"
        Resource  = local.topic_arn
        Condition = { Bool = { "aws:SecureTransport" = "false" } }
      }],
      [for p, d in {
        budgets    = { sid = "DenyBudgetsPublishFromOtherBudgets", head = "arn:${local.partition}:budgets::${local.account}:budget/" }
        cloudwatch = { sid = "DenyCloudWatchPublishFromOtherAlarms", head = "arn:${local.partition}:cloudwatch:${local.region}:${local.account}:alarm:" }
        events     = { sid = "DenyEventsPublishFromOtherRules", head = "arn:${local.partition}:events:${local.region}:${local.account}:rule/" }
        } : {
        Sid       = d.sid
        Effect    = "Deny"
        Principal = { Service = "${p}.amazonaws.com" }
        Action    = "sns:Publish"
        Resource  = local.topic_arn
        Condition = { ArnNotLike = { "aws:SourceArn" = "${d.head}${local.publisher_prefix}*" } }
      }],
      [for p in ["budgets", "cloudwatch", "costalerts", "events"] : {
        Sid       = { budgets = "AllowBudgetsPublish", cloudwatch = "AllowCloudWatchPublish", costalerts = "AllowCostAlertsPublish", events = "AllowEventsPublish" }[p]
        Effect    = "Allow"
        Principal = { Service = "${p}.amazonaws.com" }
        Action    = "sns:Publish"
        Resource  = local.topic_arn
        Condition = { StringEquals = { "aws:SourceAccount" = local.account } }
      }],
    )
  })

  # internal/us-east-1-topic との照合は tests/policies.tftest.hcl の east_policies_match_us_east_1_topic。
  east_key_policy = jsonencode({
    Version = "2012-10-17"
    Statement = [
      local.key_administration,
      {
        Sid       = "RolesViaSns0"
        Effect    = "Allow"
        Principal = { AWS = [local.heartbeat_role_arn] }
        Action    = ["kms:Decrypt", "kms:GenerateDataKey*"]
        Resource  = "*"
        Condition = { StringEquals = {
          "kms:ViaService"                         = "sns.${local.east}.amazonaws.com"
          "kms:EncryptionContext:aws:sns:topicArn" = [local.east_topic_arn]
        } }
      },
      {
        Sid       = "SnsPublisherCloudWatch"
        Effect    = "Allow"
        Principal = { Service = "cloudwatch.amazonaws.com" }
        Action    = ["kms:Decrypt", "kms:GenerateDataKey*"]
        Resource  = "*"
        Condition = { StringEquals = { "aws:SourceAccount" = local.account } }
      },
    ]
  })

  east_topic_policy = jsonencode({
    Version = "2012-10-17"
    Statement = [
      {
        Sid       = "DenyInsecureTransport"
        Effect    = "Deny"
        Principal = "*"
        Action    = "sns:Publish"
        Resource  = local.east_topic_arn
        Condition = { Bool = { "aws:SecureTransport" = "false" } }
      },
      {
        Sid       = "DenyCloudWatchPublishFromOtherAlarms"
        Effect    = "Deny"
        Principal = { Service = "cloudwatch.amazonaws.com" }
        Action    = "sns:Publish"
        Resource  = local.east_topic_arn
        Condition = { ArnNotLike = { "aws:SourceArn" = "arn:${local.partition}:cloudwatch:${local.east}:${local.account}:alarm:${local.publisher_prefix}*" } }
      },
      {
        Sid       = "AllowCloudWatchPublish"
        Effect    = "Allow"
        Principal = { Service = "cloudwatch.amazonaws.com" }
        Action    = "sns:Publish"
        Resource  = local.east_topic_arn
        Condition = { StringEquals = { "aws:SourceAccount" = local.account } }
      },
    ]
  })

  # 心拍の本文の正本は internal/heartbeat/main.tf の local.messages。
  messages = { for k, r in { home = local.region, east = local.east } : k => replace(replace(jsonencode({
    version = "1.0"
    source  = "custom"
    content = {
      textType    = "client-markdown"
      title       = "ops-notification の心拍（${r}。警報ではありません）"
      description = "通知経路が働いていることを示す毎日の心拍です。対応は要りません。\nenv: sandbox / region: ${r} / 予定時刻: <aws.scheduler.scheduled-time>"
    }
  }), "\\u003c", "<"), "\\u003e", ">") }

  # 読み取りの policy の正本は internal/chat-slack/policy.tf の local.read_policy。
  chat_read_policy = jsonencode({
    Version = "2012-10-17"
    Statement = [
      {
        Sid      = "ReadAlarms"
        Effect   = "Allow"
        Action   = ["cloudwatch:DescribeAlarmHistory", "cloudwatch:DescribeAlarms", "cloudwatch:ListTagsForResource"]
        Resource = [for r in distinct([local.region, local.east]) : "arn:${local.partition}:cloudwatch:${r}:${local.account}:alarm:*"]
      },
      {
        Sid      = "ReadMetrics"
        Effect   = "Allow"
        Action   = ["cloudwatch:DescribeAlarmsForMetric", "cloudwatch:GetMetricData", "cloudwatch:GetMetricStatistics", "cloudwatch:GetMetricWidgetImage", "cloudwatch:ListMetrics"]
        Resource = "*"
      },
    ]
  })
}

# --- provider の region の鍵と Topic（modules/kms・modules/sns の引数と同じ） ---

resource "aws_kms_key" "home" {
  key_usage                          = "ENCRYPT_DECRYPT"
  customer_master_key_spec           = "SYMMETRIC_DEFAULT"
  multi_region                       = false
  is_enabled                         = true
  enable_key_rotation                = true
  rotation_period_in_days            = 365
  deletion_window_in_days            = 30
  bypass_policy_lockout_safety_check = false
}

resource "aws_kms_alias" "home" {
  name          = "alias/${local.topic_name}"
  target_key_id = aws_kms_key.home.key_id
}

# Key Policy が名指す心拍の role は、Key Policy より前に在る必要がある（本体は module.heartbeat の role_arn 出力を待つ）。
resource "aws_kms_key_policy" "home" {
  key_id                             = aws_kms_key.home.id
  policy                             = local.home_key_policy
  bypass_policy_lockout_safety_check = false

  depends_on = [aws_kms_alias.home, aws_iam_role.heartbeat]
}

resource "aws_sns_topic" "home" {
  name              = local.topic_name
  kms_master_key_id = aws_kms_key.home.arn
  fifo_topic        = false
  signature_version = 2
  tracing_config    = "PassThrough"

  depends_on = [aws_kms_key_policy.home]
}

resource "aws_sns_topic_policy" "home" {
  arn    = aws_sns_topic.home.arn
  policy = local.home_topic_policy
}

# --- us-east-1 の鍵と Topic（internal/us-east-1-topic の引数と同じ） ---

resource "aws_kms_key" "east" {
  region                             = "us-east-1"
  key_usage                          = "ENCRYPT_DECRYPT"
  customer_master_key_spec           = "SYMMETRIC_DEFAULT"
  multi_region                       = false
  is_enabled                         = true
  enable_key_rotation                = true
  rotation_period_in_days            = 365
  deletion_window_in_days            = 30
  bypass_policy_lockout_safety_check = false
}

resource "aws_kms_alias" "east" {
  region        = "us-east-1"
  name          = "alias/${local.east_topic}"
  target_key_id = aws_kms_key.east.key_id
}

resource "aws_kms_key_policy" "east" {
  region                             = "us-east-1"
  key_id                             = aws_kms_key.east.id
  policy                             = local.east_key_policy
  bypass_policy_lockout_safety_check = false

  depends_on = [aws_kms_alias.east, aws_iam_role.heartbeat]
}

resource "aws_sns_topic" "east" {
  region            = "us-east-1"
  name              = local.east_topic
  kms_master_key_id = aws_kms_key.east.arn
  fifo_topic        = false
  signature_version = 2
  tracing_config    = "PassThrough"

  depends_on = [aws_kms_key_policy.east]
}

resource "aws_sns_topic_policy" "east" {
  region = "us-east-1"
  arn    = aws_sns_topic.east.arn
  policy = local.east_topic_policy
}

# --- 心拍（internal/heartbeat の引数と同じ） ---

resource "aws_scheduler_schedule_group" "home" {
  name = local.heartbeat_name
}

resource "aws_scheduler_schedule_group" "east" {
  region = "us-east-1"
  name   = local.east_heartbeat
}

resource "aws_iam_role" "heartbeat" {
  name                 = local.heartbeat_name
  max_session_duration = 3600
  permissions_boundary = var.permissions_boundary_arn
  assume_role_policy = jsonencode({
    Version = "2012-10-17"
    Statement = [{
      Effect    = "Allow"
      Principal = { Service = "scheduler.amazonaws.com" }
      Action    = "sts:AssumeRole"
      Condition = { StringEquals = {
        "aws:SourceAccount" = local.account
        "aws:SourceArn"     = [aws_scheduler_schedule_group.home.arn, aws_scheduler_schedule_group.east.arn]
      } }
    }]
  })
}

resource "aws_iam_role_policy" "heartbeat" {
  name = "publish"
  role = aws_iam_role.heartbeat.name
  policy = jsonencode({
    Version = "2012-10-17"
    Statement = [{
      Effect   = "Allow"
      Action   = "sns:Publish"
      Resource = [aws_sns_topic.home.arn, aws_sns_topic.east.arn]
    }]
  })

  # 本体は Topic の ARN の出力が Topic Policy を待ち、その ARN を受けた心拍の資源が後に作られる。schedule はこの policy を待つ。
  depends_on = [aws_sns_topic_policy.home, aws_sns_topic_policy.east]
}

resource "aws_iam_role_policies_exclusive" "heartbeat" {
  role_name    = aws_iam_role.heartbeat.name
  policy_names = [aws_iam_role_policy.heartbeat.name]
}

resource "aws_iam_role_policy_attachments_exclusive" "heartbeat" {
  role_name   = aws_iam_role.heartbeat.name
  policy_arns = []
}

resource "aws_scheduler_schedule" "home" {
  #checkov:skip=CKV_AWS_297:本文は機微な値を持たない固定の文で、CMK は守りを足さない（usecases/ops-notification/docs/adr/0102-daily-heartbeat.md 決定7）。撤回: 本文が機微な値を持つとき
  name                         = local.heartbeat_name
  group_name                   = aws_scheduler_schedule_group.home.name
  schedule_expression          = "cron(0 9 * * ? *)"
  schedule_expression_timezone = "Asia/Tokyo"
  state                        = "ENABLED"
  action_after_completion      = "NONE"

  flexible_time_window {
    mode = "OFF"
  }

  target {
    arn      = aws_sns_topic.home.arn
    role_arn = aws_iam_role.heartbeat.arn
    input    = local.messages.home

    retry_policy {
      maximum_event_age_in_seconds = 3600
      maximum_retry_attempts       = 185
    }
  }

  depends_on = [aws_iam_role_policy.heartbeat]
}

resource "aws_scheduler_schedule" "east" {
  #checkov:skip=CKV_AWS_297:本文は機微な値を持たない固定の文で、CMK は守りを足さない（usecases/ops-notification/docs/adr/0102-daily-heartbeat.md 決定7）。撤回: 本文が機微な値を持つとき
  region                       = "us-east-1"
  name                         = local.east_heartbeat
  group_name                   = aws_scheduler_schedule_group.east.name
  schedule_expression          = "cron(0 9 * * ? *)"
  schedule_expression_timezone = "Asia/Tokyo"
  state                        = "ENABLED"
  action_after_completion      = "NONE"

  flexible_time_window {
    mode = "OFF"
  }

  target {
    arn      = aws_sns_topic.east.arn
    role_arn = aws_iam_role.heartbeat.arn
    input    = local.messages.east

    retry_policy {
      maximum_event_age_in_seconds = 3600
      maximum_retry_attempts       = 185
    }
  }

  depends_on = [aws_iam_role_policy.heartbeat]
}

# --- channel role と読み取りの policy（internal/chat-slack の IAM の部分と同じ） ---

resource "aws_iam_policy" "chat_read" {
  name   = "${local.chat_name}-read"
  path   = "/"
  policy = local.chat_read_policy
}

resource "aws_iam_role" "chat" {
  name                 = local.chat_name
  max_session_duration = 3600
  permissions_boundary = var.permissions_boundary_arn
  assume_role_policy = jsonencode({
    Version = "2012-10-17"
    Statement = [{
      Effect    = "Allow"
      Principal = { Service = "chatbot.amazonaws.com" }
      Action    = "sts:AssumeRole"
      Condition = { StringEquals = { "aws:SourceAccount" = local.account } }
    }]
  })
}

resource "aws_iam_role_policies_exclusive" "chat" {
  role_name    = aws_iam_role.chat.name
  policy_names = []
}

resource "aws_iam_role_policy_attachment" "chat_read" {
  role       = aws_iam_role.chat.name
  policy_arn = aws_iam_policy.chat_read.arn
}

resource "aws_iam_role_policy_attachments_exclusive" "chat" {
  role_name   = aws_iam_role.chat.name
  policy_arns = [aws_iam_role_policy_attachment.chat_read.policy_arn]
}
