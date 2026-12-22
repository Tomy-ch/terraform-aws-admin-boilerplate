# kics-scan disable=e592a0c5-5bdb-414c-9066-5dba7cdea370,e38a8e0a-b88b-4902-b3fe-b0fcb17d5c10
# e592a0c5（IAM Access Analyzer）: KICS はファイルごとに analyzer の宣言を求める。analyzer はアカウント単位の統制で account-baseline が持つ（usecases/account-baseline/README.md）。撤回: KICS がファイルの外の宣言を数えるようになったとき。
# e38a8e0a（tag）: tag は共通の単一入力でだけ付ける（ADR-0204 決定5）。この module はその入力を持たない。撤回: 共通の tag 入力を配線したとき。

# 複製の metrics は複製が無い間は出ないので、欠落を前の状態のまま読む（Amazon S3 User Guide「Metrics and dimensions」）。OK の意味は audit-evidence/ADR-0106 決定7。
locals {
  replication_alarms = {
    failed = {
      description = "${local.writer_label} の受けの Bucket から保管庫への複製に失敗した版があります。"
      metric      = "OperationsFailedReplication"
      statistic   = "Sum"
      threshold   = 1
      comparison  = "GreaterThanOrEqualToThreshold"
    }
    delayed = {
      description = "${local.writer_label} の受けの Bucket から保管庫への複製が1時間を超えて滞っています。"
      metric      = "ReplicationLatency"
      statistic   = "Maximum"
      threshold   = 3600
      comparison  = "GreaterThanThreshold"
    }
  }
}

# 複製の metrics は規則ごとに出るので、規則ごとに置く。GuardDuty の規則は finding のアカウントごと（audit-evidence/ADR-0106 決定3・7）。
locals {
  rule_alarms = merge([for r in local.replication_rules : {
    for kind, a in local.replication_alarms : (local.guardduty == null ? kind : "${trimprefix(r.id, "guardduty-to-vault-")}-${kind}") => merge(a, { rule_id = r.id })
  }]...)
}

resource "aws_cloudwatch_metric_alarm" "replication" {
  for_each = local.rule_alarms

  alarm_name          = "${var.name}-replication-${each.key}"
  alarm_description   = each.value.description
  namespace           = "AWS/S3"
  metric_name         = each.value.metric
  statistic           = each.value.statistic
  period              = 300
  evaluation_periods  = 1
  threshold           = each.value.threshold
  comparison_operator = each.value.comparison
  treat_missing_data  = "ignore"
  actions_enabled     = true

  dimensions = {
    SourceBucket      = aws_s3_bucket.this.id
    DestinationBucket = var.vault_bucket_name
    RuleId            = each.value.rule_id
  }

  alarm_actions             = [var.notify_topic_arn]
  ok_actions                = [var.notify_topic_arn]
  insufficient_data_actions = [var.notify_topic_arn]

  lifecycle {
    precondition {
      condition     = startswith(var.notify_topic_arn, "arn:${local.partition}:sns:${local.region}:${local.account}:")
      error_message = "notify_topic_arn が、Bucket と同じ partition・リージョン・アカウントの Topic ではありません。"
    }
  }
}
