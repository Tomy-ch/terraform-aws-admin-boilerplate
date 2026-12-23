# import block の取り込み先と id は見ない（usecases/state-backend/README.md「検証方法」の段2 の突合）。
# mock の provider からは import できないので、取り込み先をすべて override する。
mock_provider "aws" {
  mock_data "aws_ssm_parameter" {
    defaults = { value = "{\"security\":\"security@example.com\",\"log-archive\":\"log-archive@example.com\",\"dev\":\"dev@example.com\",\"stg\":\"stg@example.com\",\"prd\":\"prd@example.com\"}" }
  }
  mock_data "aws_caller_identity" {
    defaults = { account_id = "123456789012", arn = "arn:aws:sts::123456789012:assumed-role/tabp-admin-ci-plan/session" }
  }
  mock_data "aws_region" {
    defaults = { region = "ap-northeast-1" }
  }
  mock_data "aws_partition" {
    defaults = { partition = "aws" }
  }
  # 子の OU の parent_id の検査を通す形にする。
  mock_resource "aws_organizations_organization" {
    defaults = {
      id                 = "o-exampleorg"
      master_account_id  = "123456789012"
      master_account_arn = "arn:aws:organizations::123456789012:account/o-exampleorg/123456789012"
      roots              = [{ id = "r-exam", arn = "arn:aws:organizations::123456789012:root/o-exampleorg/r-exam", name = "Root", policy_types = [] }]
    }
  }
  # deployment-identity の入力 organization の validation を通すため、ARN を形のある値にする。
  mock_resource "aws_organizations_organizational_unit" {
    defaults = { id = "ou-exam-abcdefgh", arn = "arn:aws:organizations::123456789012:ou/o-exampleorg/ou-exam-abcdefgh" }
  }
  mock_resource "aws_organizations_account" {
    defaults = { arn = "arn:aws:organizations::123456789012:account/o-exampleorg/111111111111" }
  }
  mock_resource "aws_organizations_policy" {
    defaults = { id = "p-abcdefgh", arn = "arn:aws:organizations::123456789012:policy/o-exampleorg/service_control_policy/p-abcdefgh" }
  }
}

mock_provider "aws" {
  alias = "permission_set_owner"

  mock_data "aws_ssm_parameter" {
    defaults = { value = "{\"security\":\"security@example.com\",\"log-archive\":\"log-archive@example.com\",\"dev\":\"dev@example.com\",\"stg\":\"stg@example.com\",\"prd\":\"prd@example.com\"}" }
  }
  mock_data "aws_caller_identity" {
    defaults = { account_id = "123456789012", arn = "arn:aws:sts::123456789012:assumed-role/tabp-admin-ci-plan/session" }
  }
  mock_data "aws_region" {
    defaults = { region = "ap-northeast-1" }
  }
  mock_data "aws_partition" {
    defaults = { partition = "aws" }
  }
  # 子の OU の parent_id の検査を通す形にする。
  mock_resource "aws_organizations_organization" {
    defaults = {
      id                 = "o-exampleorg"
      master_account_id  = "123456789012"
      master_account_arn = "arn:aws:organizations::123456789012:account/o-exampleorg/123456789012"
      roots              = [{ id = "r-exam", arn = "arn:aws:organizations::123456789012:root/o-exampleorg/r-exam", name = "Root", policy_types = [] }]
    }
  }
  # deployment-identity の入力 organization の validation を通すため、ARN を形のある値にする。
  mock_resource "aws_organizations_organizational_unit" {
    defaults = { id = "ou-exam-abcdefgh", arn = "arn:aws:organizations::123456789012:ou/o-exampleorg/ou-exam-abcdefgh" }
  }
  mock_resource "aws_organizations_account" {
    defaults = { arn = "arn:aws:organizations::123456789012:account/o-exampleorg/111111111111" }
  }
  mock_resource "aws_organizations_policy" {
    defaults = { id = "p-abcdefgh", arn = "arn:aws:organizations::123456789012:policy/o-exampleorg/service_control_policy/p-abcdefgh" }
  }
}

# Identity Center のインスタンスと主体の ID は、人が有効にして置くもので、mock の provider は持たない。
override_data {
  target = module.organization_baseline.module.access[0].data.aws_ssoadmin_instances.this
  values = { arns = ["arn:aws:sso:::instance/ssoins-0000000000000000"], identity_store_ids = ["d-0000000000"] }
}

override_data {
  target = module.organization_baseline.module.access[0].data.aws_ssm_parameter.principals
  values = { value = "{\"users\":{\"owner\":\"00000000-0000-0000-0000-000000000001\"},\"groups\":{\"operators\":\"00000000-0000-0000-0000-000000000002\",\"auditors\":\"00000000-0000-0000-0000-000000000003\"}}" }
}

# state の鍵の Key Policy の precondition（同じアカウントの role）を plan で評価させるため、role の ARN を既知の値にする。
override_resource {
  target          = module.deployment_identity.module.github_oidc.aws_iam_role.this["plan"]
  override_during = plan
  values          = { arn = "arn:aws:iam::123456789012:role/tabp-admin-ci-plan" }
}

override_resource {
  target          = module.deployment_identity.module.github_oidc.aws_iam_role.apply_identity
  override_during = plan
  values          = { arn = "arn:aws:iam::123456789012:role/tabp-admin-ci-apply-identity" }
}

override_resource {
  target          = module.deployment_identity.module.github_oidc.aws_iam_role.this["unlock_identity"]
  override_during = plan
  values          = { arn = "arn:aws:iam::123456789012:role/tabp-admin-ci-unlock-identity" }
}

# state Bucket は import の取り込み先なので override で与える。出力の Bucket は、deployment_identity の
# plan_output_bucket_arn の validation を通すため、ARN だけ形のある値にする。
override_resource {
  target = module.state_backend.module.s3.aws_s3_bucket.this
  values = { arn = "arn:aws:s3:::tabp-admin-tfstate-123456789012-ap-northeast-1-an" }
}

override_resource {
  target = module.state_backend.module.plan_output.aws_s3_bucket.this
  values = { arn = "arn:aws:s3:::tabp-admin-tfplan-123456789012-ap-northeast-1-an" }
}

override_resource {
  target = module.state_backend.module.s3.aws_s3_bucket_public_access_block.this
}

override_resource {
  target = module.state_backend.module.s3.aws_s3_bucket_ownership_controls.this
}

override_resource {
  target = module.state_backend.module.s3.aws_s3_bucket_versioning.this
}

# 段2 の記録の鍵の読み（repository-wide/ADR-0605 決定10）。鍵を探す ID はアカウントの ID の一覧の parameter から読み、
# 返った鍵は organization_baseline の log-archive のアカウントの有効な鍵にする。
override_data {
  target          = data.aws_ssm_parameter.account_ids[0]
  override_during = plan
  values          = { insecure_value = "{\"log-archive\":\"111111111111\"}" }
}

override_data {
  target          = module.deployment_identity.data.aws_kms_key.ops_ledger[0]
  override_during = plan
  values          = { arn = "arn:aws:kms:ap-northeast-1:111111111111:key/abcdef01-2345-6789-abcd-ef0123456789", aws_account_id = "111111111111", enabled = true, key_state = "Enabled" }
}

run "admin_state_bucket_name" {
  command = plan

  assert {
    condition     = local.state_bucket_name == "tabp-admin-tfstate-123456789012-ap-northeast-1-an"
    error_message = "管理アカウントの state Bucket の名前が tabp-admin-tfstate-<account_id>-<region>-an になっていません。"
  }

  # CI の plan が init の後に読む output（.makefiles/terraform/operation/ci.mk）。
  assert {
    condition     = output.plan_output_bucket_name == "tabp-admin-tfplan-123456789012-ap-northeast-1-an"
    error_message = "output plan_output_bucket_name が管理アカウントの plan の出力の Bucket の名前を返していません。"
  }

  # 人が report の profile の role_arn に写す output（docs/setup/organization-baseline.md 3.15）。
  assert {
    condition     = output.ec2_report_role_arn == "arn:aws:iam::123456789012:role/ec2-report/tabp-ec2-report"
    error_message = "output ec2_report_role_arn が report を始める role の ARN を返していません。"
  }
}

run "admin_state_key_alias_name" {
  command = plan

  assert {
    condition     = module.state_backend.state_key_alias_name == "alias/tabp-admin-tfstate"
    error_message = "管理アカウントの state の鍵の alias が alias/tabp-admin-tfstate になっていません。"
  }
}

run "admin_break_glass_arns" {
  command = plan

  assert {
    condition = module.organization_baseline.break_glass_arns == [
      "arn:aws:iam::123456789012:user/break-glass/break-glass-1",
      "arn:aws:iam::123456789012:user/break-glass/break-glass-2",
      "arn:aws:iam::123456789012:group/break-glass/break-glass",
      "arn:aws:iam::123456789012:role/break-glass/tabp-break-glass",
    ]
    error_message = "管理アカウントの break-glass の ARN が、path と名前から組んだ値になっていません。"
  }
}

run "admin_identity_center" {
  command = plan

  assert {
    condition     = local.identity_center_enabled && module.organization_baseline.identity_center_instance_arn == "arn:aws:sso:::instance/ssoins-0000000000000000"
    error_message = "管理アカウントの identity root が、Identity Center の permission set と割当を組んでいません。"
  }

  assert {
    condition     = length(local.identity_center.management_assignments) == 5 && length(local.identity_center.member_assignments) == 21
    error_message = "管理アカウントの割当は permission set 5つ、メンバー5つへの割当は organization_admin の外の4つずつと、security への audit_reader の1つです。"
  }

  assert {
    condition = (
      toset([for a in local.identity_center.member_assignments : a.account if a.group == "operators"]) == toset(["security", "log-archive", "dev", "stg", "prd"]) &&
      toset([for a in local.identity_center.member_assignments : a.permission_set if a.group == "operators"]) == toset(["read_only", "terraform_plan", "billing", "support"]) &&
      toset([for a in local.identity_center.member_assignments : a.group]) == toset(["operators", "auditors"])
    )
    error_message = "メンバーへの割当が、5つのメンバーアカウントへ organization_admin の外の4つを operators の group で割り当てていません。"
  }

  assert {
    condition     = [for a in local.identity_center.member_assignments : a if a.group == "auditors"] == [{ account = "security", permission_set = "audit_reader", group = "auditors" }]
    error_message = "auditors の group の割当が、security への audit_reader の1つだけではありません。"
  }


  assert {
    condition     = keys(module.organization_baseline.bootstrapping_account_ids) == []
    error_message = "管理アカウントの identity root が、立ち上げにアカウントを入れています（5つのメンバーアカウントはすべて閉じたまま）。"
  }

  # organization-baseline のインスタンスと、割当を置くメンバーアカウントだけが、deployment-identity の Identity Center の権限へ届くこと。
  assert {
    condition = one([for s in jsondecode(module.deployment_identity.identity_center_read_policy).Statement : s.Resource if s.Sid == "ReadIdentityCenterInstance"]) == "arn:aws:sso:::instance/ssoins-0000000000000000" && one([for s in jsondecode(module.deployment_identity.identity_center_read_policy).Statement : s.Resource if s.Sid == "ReadIdentityCenterPermissionSets"]) == "arn:aws:sso:::permissionSet/ssoins-0000000000000000/*" && one([for s in jsondecode(module.deployment_identity.identity_center_read_policy).Statement : s.Resource if s.Sid == "ReadIdentityCenterAssignments"]) == [
      "arn:aws:sso:::account/123456789012",
      "arn:aws:sso:::account/111111111111",
      "arn:aws:sso:::account/222222222222",
      "arn:aws:sso:::account/333333333333",
      "arn:aws:sso:::account/444444444444",
    ]
    error_message = "organization-baseline の Identity Center のインスタンスとメンバーアカウントが、deployment-identity の Identity Center の権限の Resource へ渡っていません。"
  }

  # permission set の provider の別名の既定の tag は、deployment-identity が払い出す所有の tag である（deployment-identity/ADR-0201 決定3）。
  assert {
    condition     = module.deployment_identity.identity_center_owner_tag == { "tabp:permission-set-owner" = "organization-baseline" }
    error_message = "deployment-identity が払い出す permission set の所有の tag が、tabp:permission-set-owner = organization-baseline ではありません。"
  }

  # 記録の鍵は、この run の log-archive のアカウントの鍵にする。
  override_data {
    target          = data.aws_ssm_parameter.account_ids[0]
    override_during = plan
    values          = { insecure_value = "{\"log-archive\":\"444444444444\"}" }
  }
  override_data {
    target          = module.deployment_identity.data.aws_kms_key.ops_ledger[0]
    override_during = plan
    values          = { arn = "arn:aws:kms:ap-northeast-1:444444444444:key/abcdef01-2345-6789-abcd-ef0123456789", aws_account_id = "444444444444", enabled = true, key_state = "Enabled" }
  }

  # メンバーアカウントの ID は作るまで決まらないので、plan で決まる値にする。
  override_resource {
    target          = module.organization_baseline.module.organization.aws_organizations_account.this["security"]
    override_during = plan
    values          = { id = "333333333333", arn = "arn:aws:organizations::123456789012:account/o-exampleorg/333333333333" }
  }
  override_resource {
    target          = module.organization_baseline.module.organization.aws_organizations_account.this["log-archive"]
    override_during = plan
    values          = { id = "444444444444", arn = "arn:aws:organizations::123456789012:account/o-exampleorg/444444444444" }
  }
  override_resource {
    target          = module.organization_baseline.module.organization.aws_organizations_account.this["dev"]
    override_during = plan
    values          = { id = "111111111111", arn = "arn:aws:organizations::123456789012:account/o-exampleorg/111111111111" }
  }
  override_resource {
    target          = module.organization_baseline.module.organization.aws_organizations_account.this["stg"]
    override_during = plan
    values          = { id = "111111111111", arn = "arn:aws:organizations::123456789012:account/o-exampleorg/111111111111" }
  }
  override_resource {
    target          = module.organization_baseline.module.organization.aws_organizations_account.this["prd"]
    override_during = plan
    values          = { id = "222222222222", arn = "arn:aws:organizations::123456789012:account/o-exampleorg/222222222222" }
  }
}

# identity_center を null にした採用者（docs/setup/bootstrap.md 段3）の形。organization-baseline の出力だけを差し替え、
# Identity Center のインスタンスが無くメンバーアカウントが在るとき、deployment-identity の precondition を通ることを見る。
run "without_identity_center" {
  command = plan

  override_module {
    target = module.organization_baseline
    outputs = {
      break_glass_arns             = ["arn:aws:iam::123456789012:user/break-glass/break-glass-1", "arn:aws:iam::123456789012:user/break-glass/break-glass-2", "arn:aws:iam::123456789012:group/break-glass/break-glass", "arn:aws:iam::123456789012:role/break-glass/tabp-break-glass"]
      account_ids                  = { security = "111111111111", "log-archive" = "222222222222", dev = "111111111111", stg = "111111111111", prd = "222222222222" }
      account_ids_parameter_arn    = "arn:aws:ssm:ap-northeast-1:123456789012:parameter/tabp/organization-baseline/account-ids"
      bootstrapping_account_ids    = {}
      bootstrap_read_role          = { name = "tabp-bootstrap-read", path = "/bootstrap/" }
      member_break_glass_role      = { name = "tabp-break-glass", path = "/break-glass/" }
      identity_center_instance_arn = null
      organization = {
        id                       = "o-exampleorg"
        root_arn                 = "arn:aws:organizations::123456789012:root/o-exampleorg/r-ab12"
        management_account_arn   = "arn:aws:organizations::123456789012:account/o-exampleorg/123456789012"
        member_account_arns      = {}
        organizational_unit_arns = {}
        policy_arns              = {}
        policy_types             = []
      }
      ec2_report = {
        bucket_name    = "tabp-ec2-report-123456789012-ap-northeast-1-an"
        bucket_arn     = "arn:aws:s3:::tabp-ec2-report-123456789012-ap-northeast-1-an"
        role_arn       = "arn:aws:iam::123456789012:role/ec2-report/tabp-ec2-report"
        key_alias_name = "alias/tabp-ec2-report"
      }
    }
  }

  # 記録の鍵は、この run の log-archive のアカウントの鍵にする。
  override_data {
    target          = data.aws_ssm_parameter.account_ids[0]
    override_during = plan
    values          = { insecure_value = "{\"log-archive\":\"222222222222\"}" }
  }
  override_data {
    target          = module.deployment_identity.data.aws_kms_key.ops_ledger[0]
    override_during = plan
    values          = { arn = "arn:aws:kms:ap-northeast-1:222222222222:key/abcdef01-2345-6789-abcd-ef0123456789", aws_account_id = "222222222222", enabled = true, key_state = "Enabled" }
  }

  assert {
    condition     = module.deployment_identity.identity_center_read_policy == null
    error_message = "Identity Center のインスタンスが無いのに、deployment-identity が Identity Center の読み取りの policy を作っています。"
  }
}

# bootstrap-check plan -mock が、この run の plan を check-plan.expected と突き合わせる（make check-plan-expected）。
# 判定はそのツールが持つので、ここでは assert を置かない。
run "check_plan" {
  command = plan
}

# 払い出しは dev・stg・prd の identity root だけが持つ（deployment-identity/ADR-0003 決定1・6・8、state-backend/ADR-0002
# 決定10）。払い出しの boundary と契約の parameter の有無は、env の plan に掛ける Policy（PLAN-CMP-02 と parameter の型の envs）が見る。
run "no_service_provisioning" {
  command = plan

  assert {
    condition = (
      module.deployment_identity.service_role_arns == null && module.deployment_identity.service_handoff == null &&
      module.deployment_identity.service_provisioning_grant == null && module.state_backend.service_bucket_names == null &&
      module.state_backend.service_key_alias_names == null && module.state_backend.service_state_key_arn == null
    )
    error_message = "admin の identity root に、払い出しの構成物があります。"
  }
}

# ops-migrate の3つの role（deployment-identity/ADR-0201 決定24）。段の local と登録簿の一致は scripts/lib/cientry の
# TestCheckOpsStage が、記録の鍵の読みと検査は deployment-identity のテストが、段の両方の値で見る。
run "ops_roles" {
  command = plan

  assert {
    condition = module.deployment_identity.ops_role_arns == {
      plan   = "arn:aws:iam::123456789012:role/tabp-admin-ci-ops-plan"
      apply  = "arn:aws:iam::123456789012:role/tabp-admin-ci-ops-apply"
      verify = "arn:aws:iam::123456789012:role/tabp-admin-ci-ops-verify"
    }
    error_message = "ops-migrate の role の ARN が、tabp-admin-ci-ops-{plan,apply,verify} になっていません。"
  }
}

# 退役中の旧の出力の鍵の ARN は、state の鍵の ARN の頭に literal の鍵 ID を継いで組む（deployment-identity/ADR-0201 決定4）。
run "retiring_output_key_arn" {
  command = plan

  override_resource {
    target          = module.state_backend.module.kms.aws_kms_key.this
    override_during = plan
    values          = { arn = "arn:aws:kms:ap-northeast-1:123456789012:key/1234abcd-12ab-34cd-56ef-1234567890ab" }
  }

  assert {
    condition     = local.retiring_output_key_arn == "arn:aws:kms:ap-northeast-1:123456789012:key/d716ef1e-23b1-4e55-8472-4cd63e061eba"
    error_message = "退役中の旧の出力の鍵の ARN が、state の鍵と同じ partition・リージョン・アカウントの、literal の鍵 ID の ARN になっていません。"
  }
}
