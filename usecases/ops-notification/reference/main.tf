provider "aws" {
  region = "ap-northeast-1"
}

module "ops_notification" {
  source = "../"

  project = "tabp"
  env     = "sandbox"
  # Policy Test が置く形と置かない形の両方を見る（ops-notification/ADR-0001 保証範囲）。
  notify_global_metric_alarms = true
  chat = {
    slack = { team_id = "T07EA123LEP", channel_id = "C07EZ1ABC23" }
  }
  permissions_boundary_arn = "arn:aws:iam::123456789012:policy/tabp-sandbox-ci-boundary-ops-notification"
}

# us-east-1 にしか出ない metric の alarm を持たないアカウントの形。名前が重ならないよう env を変える。
module "ops_notification_without_global_alarms" {
  source = "../"

  project                     = "tabp"
  env                         = "dev"
  notify_global_metric_alarms = false
  chat = {
    slack = { team_id = "T07EA123LEP", channel_id = "C07EZ1ABC23" }
  }
  permissions_boundary_arn = "arn:aws:iam::123456789012:policy/tabp-dev-ci-boundary-ops-notification"
}
