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
}

# 2つの region の取り違えを拾うため、鍵・Topic・schedule group・role ごとに違う値を与える。
override_resource {
  target = aws_kms_key.home
  values = {
    arn    = "arn:aws:kms:ap-northeast-1:123456789012:key/11111111-1111-4111-8111-111111111111"
    key_id = "11111111-1111-4111-8111-111111111111"
    id     = "11111111-1111-4111-8111-111111111111"
  }
}

override_resource {
  target = aws_kms_key.east
  values = {
    arn    = "arn:aws:kms:us-east-1:123456789012:key/22222222-2222-4222-8222-222222222222"
    key_id = "22222222-2222-4222-8222-222222222222"
    id     = "22222222-2222-4222-8222-222222222222"
  }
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

override_resource {
  target = aws_iam_role.heartbeat
  values = { arn = "arn:aws:iam::123456789012:role/itonab-sandbox-ops-heartbeat" }
}

override_resource {
  target = aws_iam_role.chat
  values = { arn = "arn:aws:iam::123456789012:role/itonab-sandbox-ops-chat" }
}

override_resource {
  target = aws_iam_policy.chat_read
  values = { arn = "arn:aws:iam::123456789012:policy/itonab-sandbox-ops-chat-read" }
}

variables {
  project                  = "itonab"
  permissions_boundary_arn = "arn:aws:iam::123456789012:policy/tabp-sandbox-ci-integration-boundary"
}

run "names_follow_the_usecase" {
  command = plan

  assert {
    condition = [output.topic_name, output.east_topic_name, output.alias_name, output.east_alias_name] == [
      "itonab-sandbox-ops-notification", "itonab-sandbox-ops-notification-us-east-1",
      "alias/itonab-sandbox-ops-notification", "alias/itonab-sandbox-ops-notification-us-east-1",
    ]
    error_message = "Topic と alias の名前が、ユースケースの付ける名前（<project>-sandbox-ops-notification と -us-east-1）と違います。"
  }

  assert {
    condition = [output.heartbeat_role_name, output.chat_role_name, output.chat_policy_name, output.group_name, output.east_group_name, output.schedule_name, output.east_schedule_name] == [
      "itonab-sandbox-ops-heartbeat", "itonab-sandbox-ops-chat", "itonab-sandbox-ops-chat-read",
      "itonab-sandbox-ops-heartbeat", "itonab-sandbox-ops-us-east-1", "itonab-sandbox-ops-heartbeat", "itonab-sandbox-ops-us-east-1",
    ]
    error_message = "role・policy・schedule group・schedule の名前が、ユースケースの付ける名前と違います。"
  }
}

run "places_the_east_resources_in_us_east_1" {
  command = plan

  assert {
    condition = [
      aws_kms_key.east.region, aws_kms_alias.east.region, aws_kms_key_policy.east.region, aws_sns_topic.east.region, aws_sns_topic_policy.east.region,
      aws_scheduler_schedule_group.east.region, aws_scheduler_schedule.east.region,
    ] == ["us-east-1", "us-east-1", "us-east-1", "us-east-1", "us-east-1", "us-east-1", "us-east-1"]
    error_message = "us-east-1 の鍵・alias・Key Policy・Topic・Topic Policy・schedule group・schedule が、region 引数で us-east-1 に置かれていません。"
  }
}

# 認可の要求を変える接続（鍵と alias と Key Policy、Topic の鍵、schedule の group と宛先と role、role の boundary、policy の付け先）。
run "wires_like_the_usecase" {
  command = apply

  assert {
    condition = [aws_kms_alias.home.target_key_id, aws_kms_key_policy.home.key_id, aws_kms_alias.east.target_key_id, aws_kms_key_policy.east.key_id] == [
      "11111111-1111-4111-8111-111111111111", "11111111-1111-4111-8111-111111111111", "22222222-2222-4222-8222-222222222222", "22222222-2222-4222-8222-222222222222",
    ]
    error_message = "alias と Key Policy が、それぞれ同じ region の鍵に付いていません。"
  }

  assert {
    condition     = [aws_sns_topic_policy.home.arn, aws_sns_topic_policy.east.arn] == [aws_sns_topic.home.arn, aws_sns_topic.east.arn]
    error_message = "2つの Topic Policy が、それぞれ同じ region の Topic に付いていません。"
  }

  assert {
    condition = alltrue([for k, d in { "ap-northeast-1" = aws_kms_key_policy.home.policy, "us-east-1" = aws_kms_key_policy.east.policy } : distinct(flatten([
      for st in jsondecode(d).Statement : st.Principal.AWS if st.Effect == "Allow" && contains(flatten([try(st.Condition.StringEquals["kms:ViaService"], [])]), "sns.${k}.amazonaws.com")
    ])) == tolist([aws_iam_role.heartbeat.arn])])
    error_message = "2つの Key Policy の SNS 経由の文の principal が、心拍の role だけではありません。"
  }

  assert {
    condition     = [aws_sns_topic.home.kms_master_key_id, aws_sns_topic.east.kms_master_key_id] == [aws_kms_key.home.arn, aws_kms_key.east.arn]
    error_message = "2つの Topic が、それぞれ同じ region の鍵で暗号化されていません。"
  }

  assert {
    condition = [
      aws_scheduler_schedule.home.group_name, one(aws_scheduler_schedule.home.target).arn, one(aws_scheduler_schedule.home.target).role_arn,
      aws_scheduler_schedule.east.group_name, one(aws_scheduler_schedule.east.target).arn, one(aws_scheduler_schedule.east.target).role_arn,
      ] == [
      "itonab-sandbox-ops-heartbeat", aws_sns_topic.home.arn, aws_iam_role.heartbeat.arn,
      "itonab-sandbox-ops-us-east-1", aws_sns_topic.east.arn, aws_iam_role.heartbeat.arn,
    ]
    error_message = "2つの schedule が、同じ region の schedule group と Topic と心拍の role を指していません。"
  }

  assert {
    condition     = [aws_iam_role.heartbeat.permissions_boundary, aws_iam_role.chat.permissions_boundary] == [var.permissions_boundary_arn, var.permissions_boundary_arn]
    error_message = "2つの role が、検証の role の boundary を持っていません。"
  }

  assert {
    condition = [aws_iam_role_policy_attachment.chat_read.role, aws_iam_role_policy_attachment.chat_read.policy_arn, aws_iam_role_policy_attachments_exclusive.chat.role_name] == [
      "itonab-sandbox-ops-chat", aws_iam_policy.chat_read.arn, "itonab-sandbox-ops-chat",
    ] && aws_iam_role_policy_attachments_exclusive.chat.policy_arns == toset([aws_iam_policy.chat_read.arn]) && length(aws_iam_role_policies_exclusive.chat.policy_names) == 0
    error_message = "channel role に、読み取りの policy だけが付いていないか、inline の policy を持ちます。"
  }

  assert {
    condition     = aws_iam_role_policies_exclusive.heartbeat.policy_names == toset(["publish"]) && length(aws_iam_role_policy_attachments_exclusive.heartbeat.policy_arns) == 0
    error_message = "心拍の role が、inline の publish だけを持つ形ではありません。"
  }
}

# 宣言とのずれを拾うため実物を読む（ADR-0702 決定17 の但し書き）。鍵の ARN は作成後に決まるので mock の apply を使う。
run "outputs_match_the_declaration" {
  command = apply

  variables {
    declaration = jsondecode(file("../../../../../scripts/replica-test/expected/ops-notification.json")).kinds
    residue     = jsondecode(file("../../../../../scripts/replica-test/expected/ops-notification.json")).residue
  }

  assert {
    condition = { for kind in ["sns-topic", "iam-role", "iam-policy", "scheduler-schedule-group", "scheduler-schedule"] : kind => { for n in var.declaration[kind].names : n.output => {
      name = "itonab-${n.name}", region = try(n.region, "") } } } == {
      sns-topic = {
        topic_name      = { name = output.topic_name, region = "" }
        east_topic_name = { name = output.east_topic_name, region = "us-east-1" }
      }
      iam-role = {
        heartbeat_role_name = { name = output.heartbeat_role_name, region = "" }
        chat_role_name      = { name = output.chat_role_name, region = "" }
      }
      iam-policy = { chat_policy_name = { name = output.chat_policy_name, region = "" } }
      scheduler-schedule-group = {
        group_name      = { name = output.group_name, region = "" }
        east_group_name = { name = output.east_group_name, region = "us-east-1" }
      }
      scheduler-schedule = {
        schedule_name      = { name = output.schedule_name, region = "" }
        east_schedule_name = { name = output.east_schedule_name, region = "us-east-1" }
      }
    }
    error_message = "期待残存の宣言の名前と region が、種類ごとに、同じ名前を返す output と、その資源の置き場に結び付いていません。"
  }

  assert {
    condition = { for n in var.declaration["kms-alias"].names : n.output => { name = "alias/itonab-${n.name}", region = try(n.region, "") } } == {
      alias_name      = { name = output.alias_name, region = "" }
      east_alias_name = { name = output.east_alias_name, region = "us-east-1" }
    }
    error_message = "期待残存の宣言の alias の名前と region が、alias の名前の output と置き場に結び付いていません。"
  }

  assert {
    condition = var.declaration["kms-key"].keys == [
      { arn_output = "key_arn", id_output = "key_id" }, { arn_output = "east_key_arn", id_output = "east_key_id", region = "us-east-1" },
      ] && [output.key_arn, output.key_id, output.east_key_arn, output.east_key_id, output.region] == [
      "arn:aws:kms:ap-northeast-1:123456789012:key/11111111-1111-4111-8111-111111111111", "11111111-1111-4111-8111-111111111111",
      "arn:aws:kms:us-east-1:123456789012:key/22222222-2222-4222-8222-222222222222", "22222222-2222-4222-8222-222222222222", "ap-northeast-1",
    ]
    error_message = "鍵の ARN と ID と region の output が、宣言の keys の順の鍵と provider の region になっていません。"
  }

  assert {
    condition     = [for r in var.residue : r.deletion_after_days if r.kind == "kms-key"] == [aws_kms_key.home.deletion_window_in_days] && aws_kms_key.east.deletion_window_in_days == aws_kms_key.home.deletion_window_in_days
    error_message = "2つの鍵の削除の猶予が、期待残存の宣言の鍵の deletion_after_days と違います。"
  }
}

# project の長さの範囲が、実物の期待残存の宣言の project_max_length と同じこと。
run "accepts_the_longest_project_of_the_declaration" {
  command = plan

  variables {
    project     = "iton123456789012"
    declaration = jsondecode(file("../../../../../scripts/replica-test/expected/ops-notification.json"))
  }

  assert {
    condition     = var.declaration.name_prefix == "iton" && var.declaration.project_max_length == length(var.project)
    error_message = "受ける最も長い project（接頭辞 iton と12文字）が、期待残存の宣言の接頭辞と project_max_length と違います。"
  }

  assert {
    condition     = max([for n in [output.heartbeat_role_name, output.chat_policy_name, output.group_name, output.east_group_name, output.schedule_name, output.east_schedule_name] : length(n)]...) <= 64
    error_message = "最も長い project で、role・policy・schedule group・schedule の名前が64文字を超えます。"
  }
}

run "rejects_a_project_longer_than_the_declaration" {
  command = plan

  variables {
    project = "iton1234567890123"
  }

  expect_failures = [var.project]
}

run "rejects_a_run_id_of_one_character" {
  command = plan

  variables {
    project = "itona"
  }

  expect_failures = [var.project]
}

run "rejects_a_project_outside_the_prefix" {
  command = plan

  variables {
    project = "itirab"
  }

  expect_failures = [var.project]
}

run "rejects_a_boundary_that_is_not_a_customer_managed_policy" {
  command = plan

  variables {
    permissions_boundary_arn = "arn:aws:iam::aws:policy/ReadOnlyAccess"
  }

  expect_failures = [var.permissions_boundary_arn]
}

# fixture は層の宣言の fixture_internals を持たず、module を呼ばない（ADR-0102 決定12）。
run "layer_declaration_gives_no_internals" {
  command = plan

  variables {
    layer = jsondecode(file("../../../../../conftest/hcl/layer/decl.json")).layer_decl
  }

  assert {
    condition     = !contains(keys(var.layer.fixture_internals), "ops-notification")
    error_message = "層の宣言の fixture_internals が ops-notification を名指しています。fixture が本体の internal を呼べるなら、この fixture の写しをやめて呼ぶ形へ直してください。"
  }
}
