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
    defaults = { insecure_value = "{\"log-archive\":\"111111111111\",\"security\":\"333333333333\",\"dev\":\"111111111111\",\"stg\":\"222222222222\",\"prd\":\"111111111111\",\"sandbox\":\"777777777777\"}" }
  }
  mock_data "aws_iam_role" {
    defaults = {
      path = "/aws-service-role/management.chatbot.amazonaws.com/"
      arn  = "arn:aws:iam::123456789012:role/aws-service-role/management.chatbot.amazonaws.com/AWSServiceRoleForAWSChatbot"
    }
  }
}

# account-baseline の配線は account_baseline_wiring.tftest.hcl が見る。
override_data {
  target = data.aws_ssm_parameter.security_contact
  values = { value = "{}" }
}

override_module {
  target = module.account_baseline
}

run "boundary_arn_follows_the_naming_rule" {
  command = plan

  assert {
    condition     = output.ops_notification_permissions_boundary_arn == "arn:aws:iam::123456789012:policy/tabp-log-archive-ci-boundary-ops-notification"
    error_message = "permissions boundary の ARN が <project>-<env>-ci-boundary-ops-notification の規則と違います。"
  }
}

run "audit_evidence_writers" {
  command = plan

  assert {
    condition = { for k, v in local.audit_evidence_writers : k => v if k != "guardduty" } == {
      cloudtrail_organization_trail = {
        trail_name         = "tabp-organization"
        owner_account_id   = "222222222222"
        creator_account_id = "333333333333"
        organization_id    = "o-abcdefghij"
        region             = "ap-northeast-1"
      }
      config_source_accounts = ["222222222222", "333333333333", "111111111111", "111111111111", "222222222222", "111111111111"]
    }
    error_message = "audit-evidence の書き手が、組織の trail の名前 tabp-organization と、組織の読み取りから得た管理アカウント・組織・リージョンと、共有のアカウントの ID の一覧の security（trail を作るアカウント）と、Config を配信する管理・security・log-archive・dev・stg・prd のアカウントになっていません。"
  }

  # detector の ID は値で持つので、リージョンの集合を使うリージョン（provider のリージョンと us-east-1。modules/default-regions の
  # used_by_partition）と固定する（security の書き出しの集合）。
  assert {
    condition = local.audit_evidence_writers.guardduty.account_id == "333333333333" && sort(keys(local.audit_evidence_writers.guardduty.detectors)) == tolist([
      "ap-northeast-1", "us-east-1",
    ])
    error_message = "audit-evidence の GuardDuty の書き手が、共有のアカウントの ID の一覧の security と、使うリージョン（ap-northeast-1 と us-east-1）の detector になっていません。"
  }

  # mock のアカウントの ID は env の間で重なるので、どの env を配信元にしたかは env の並びで固定する。
  assert {
    condition     = local.config_source_envs == ["admin", "security", "log-archive", "dev", "stg", "prd"]
    error_message = "Config の配信元の env が、account-baseline を配線した管理・security・log-archive・dev・stg・prd になっていません。"
  }

  assert {
    condition     = data.aws_ssm_parameter.account_ids.name == "arn:aws:ssm:ap-northeast-1:222222222222:parameter/tabp/organization-baseline/account-ids"
    error_message = "アカウントの ID の一覧の parameter を、管理アカウントの完全な ARN で読んでいません。"
  }

  assert {
    condition     = module.audit_evidence.kms_alias_name == "alias/tabp-log-archive-audit"
    error_message = "audit-evidence が log-archive の env で呼ばれていません。"
  }

  assert {
    condition     = local.account_ids["security"] == "333333333333"
    error_message = "証跡の読み手のアカウント（audit_reader_account_id に渡す値）が、共有のアカウントの ID の一覧の security ではありません。"
  }
}

# GuardDuty の finding のアカウントは、共有のアカウントの ID の一覧の値と管理アカウントから、この root の guardduty_retired_envs の
# env を除いたもの（security-tooling/ADR-0402 決定5。Config と違い sandbox を含む）。ID が重ならない一覧で、期待を mock の env と ID の
# 対応から組み、どの値も落とさず、外す env の値だけを除くことを見る。
run "guardduty_finding_accounts_are_shared_accounts_without_retired" {
  command = plan

  override_data {
    target = data.aws_ssm_parameter.account_ids
    values = { insecure_value = "{\"log-archive\":\"111111111111\",\"security\":\"333333333333\",\"dev\":\"444444444444\",\"stg\":\"555555555555\",\"prd\":\"666666666666\",\"sandbox\":\"777777777777\"}" }
  }

  assert {
    condition = local.audit_evidence_writers.guardduty.finding_account_ids == toset([
      for e, id in { admin = "222222222222", "log-archive" = "111111111111", security = "333333333333", dev = "444444444444", stg = "555555555555", prd = "666666666666", sandbox = "777777777777" } : id if !contains(local.guardduty_retired_envs, e)
    ])
    error_message = "GuardDuty の finding のアカウントが、共有のアカウントの ID の一覧の値（sandbox を含む）と管理アカウントから、guardduty_retired_envs の env を除いたものになっていません。"
  }

  # 外す env が無いときは、すべての値と管理アカウントになる。
  assert {
    condition     = length(local.guardduty_retired_envs) > 0 || local.audit_evidence_writers.guardduty.finding_account_ids == toset(["111111111111", "222222222222", "333333333333", "444444444444", "555555555555", "666666666666", "777777777777"])
    error_message = "外す env の無い workload root の GuardDuty の finding のアカウントが、共有のアカウントの ID の一覧のすべての値と管理アカウントになっていません。"
  }
}

# plan の Policy Test（PLAN-AUDIT-07）は、期待の finding のアカウントから外す env を、この root の local ではなく宣言
# audit_evidence_guardduty_findings.shared.retired_envs から読む。宣言の値がこの root の退役の一覧と同じであること。
run "guardduty_retired_envs_match_plan_policy_decl" {
  command = plan

  assert {
    condition     = jsondecode(file("../../conftest/plan/decl.json")).policy_plan.audit_evidence_guardduty_findings.shared.retired_envs == { "log-archive-workload" = local.guardduty_retired_envs }
    error_message = "conftest/plan/decl.json の audit_evidence_guardduty_findings.shared.retired_envs が、log-archive の workload root の guardduty_retired_envs と同じではありません。"
  }
}

# writers.guardduty が audit-evidence に渡ると、GuardDuty の受けの Bucket が置かれる（渡らなければ count が 0 で、名前は null）。
# 名前は Bucket の ID から決まり plan では未知なので、Bucket の ID と ARN を plan で既知にする。
run "guardduty_writer_reaches_audit_evidence" {
  command = plan

  override_resource {
    target          = module.audit_evidence.module.guardduty_landing[0].aws_s3_bucket.this
    override_during = plan
    values          = { arn = "arn:aws:s3:::tabp-log-archive-audit-gd-123456789012-ap-northeast-1-an" }
  }

  assert {
    condition     = module.audit_evidence.guardduty_bucket_name != null
    error_message = "writers.guardduty を渡す構成で、module.audit_evidence.guardduty_bucket_name が null です。"
  }
}

# 使える ID が2つしかなく、既定の mock では env の間で ID が重なる。dev・stg・prd を1つずつ、ほかの
# メンバーと違う ID にして、その env の ID がその env の位置に入ることを固定する。
run "config_source_dev_takes_its_own_id" {
  command = plan

  override_data {
    target = data.aws_ssm_parameter.account_ids
    values = { insecure_value = "{\"log-archive\":\"111111111111\",\"security\":\"111111111111\",\"dev\":\"222222222222\",\"stg\":\"111111111111\",\"prd\":\"111111111111\",\"sandbox\":\"777777777777\"}" }
  }

  assert {
    condition     = local.audit_evidence_writers.config_source_accounts == ["222222222222", "111111111111", "111111111111", "222222222222", "111111111111", "111111111111"]
    error_message = "dev の配信元の ID が、共有のアカウントの ID の一覧の dev の値になっていません。"
  }
}

run "config_source_stg_takes_its_own_id" {
  command = plan

  override_data {
    target = data.aws_ssm_parameter.account_ids
    values = { insecure_value = "{\"log-archive\":\"111111111111\",\"security\":\"111111111111\",\"dev\":\"111111111111\",\"stg\":\"222222222222\",\"prd\":\"111111111111\",\"sandbox\":\"777777777777\"}" }
  }

  assert {
    condition     = local.audit_evidence_writers.config_source_accounts == ["222222222222", "111111111111", "111111111111", "111111111111", "222222222222", "111111111111"]
    error_message = "stg の配信元の ID が、共有のアカウントの ID の一覧の stg の値になっていません。"
  }
}

run "config_source_prd_takes_its_own_id" {
  command = plan

  override_data {
    target = data.aws_ssm_parameter.account_ids
    values = { insecure_value = "{\"log-archive\":\"111111111111\",\"security\":\"111111111111\",\"dev\":\"111111111111\",\"stg\":\"111111111111\",\"prd\":\"222222222222\",\"sandbox\":\"777777777777\"}" }
  }

  assert {
    condition     = local.audit_evidence_writers.config_source_accounts == ["222222222222", "111111111111", "111111111111", "111111111111", "111111111111", "222222222222"]
    error_message = "prd の配信元の ID が、共有のアカウントの ID の一覧の prd の値になっていません。"
  }
}
