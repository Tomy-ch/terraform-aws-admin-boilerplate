# 公開 output の名前と、それが返す値の配線を固定する（ADR-0202 決定4）。
mock_provider "aws" {
  # attachment の policy_arn は ARN の形を検証するので、mock の policy の ARN を ARN の形にする。
  mock_resource "aws_iam_policy" {
    defaults = { arn = "arn:aws:iam::123456789012:policy/mock" }
  }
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

variables {
  project                      = "tabp"
  env                          = "admin"
  github                       = { owner = "octo-org", owner_id = "123456", repository = "octo-repo", repository_id = "456789" }
  state_bucket_arn             = "arn:aws:s3:::tabp-admin-tfstate-123456789012-ap-northeast-1-an"
  state_key_arn                = "arn:aws:kms:ap-northeast-1:123456789012:key/1234abcd-12ab-34cd-56ef-1234567890ab"
  output_key_arn               = "arn:aws:kms:ap-northeast-1:123456789012:key/5678abcd-12ab-34cd-56ef-1234567890ab"
  plan_output_bucket_arn       = "arn:aws:s3:::tabp-admin-tfplan-123456789012-ap-northeast-1-an"
  apply_output_bucket_arn      = "arn:aws:s3:::tabp-admin-tfapply-123456789012-ap-northeast-1-an"
  break_glass_arns             = ["arn:aws:iam::123456789012:user/break-glass/break-glass-1", "arn:aws:iam::123456789012:user/break-glass/break-glass-2", "arn:aws:iam::123456789012:group/break-glass/break-glass", "arn:aws:iam::123456789012:role/break-glass/tabp-break-glass"]
  bootstrap_read_role          = { name = "tabp-bootstrap-read", path = "/bootstrap/" }
  bootstrap_member_account_ids = { dev = "111111111111" }
  provision_service            = false
  organization = {
    id                       = "o-exampleorg"
    root_arn                 = "arn:aws:organizations::123456789012:root/o-exampleorg/r-ab12"
    management_account_arn   = "arn:aws:organizations::123456789012:account/o-exampleorg/123456789012"
    member_account_arns      = { dev = "arn:aws:organizations::123456789012:account/o-exampleorg/111111111111" }
    organizational_unit_arns = { NonProd = "arn:aws:organizations::123456789012:ou/o-exampleorg/ou-ab12-11111111" }
    policy_arns              = { deny-leave-and-close = "arn:aws:organizations::123456789012:policy/o-exampleorg/service_control_policy/p-11111111" }
    policy_types             = ["SERVICE_CONTROL_POLICY"]
  }
}

run "outputs" {
  command = apply

  assert {
    condition = [output.plan_role_arn, output.apply_role_arn, output.apply_identity_role_arn, output.unlock_identity_role_arn, output.unlock_role_arn] == [
      module.github_oidc.role_arns["plan"],
      module.github_oidc.role_arns["apply"],
      module.github_oidc.role_arns["apply_identity"],
      module.github_oidc.role_arns["unlock_identity"],
      module.github_oidc.role_arns["unlock"],
    ]
    error_message = "plan_role_arn / apply_role_arn / apply_identity_role_arn / unlock_identity_role_arn / unlock_role_arn が、それぞれの役割の role の ARN を返していません。"
  }

  assert {
    condition     = length(toset([output.plan_role_arn, output.apply_role_arn, output.apply_identity_role_arn, output.unlock_identity_role_arn, output.unlock_role_arn])) == 5
    error_message = "5つの role の ARN が互いに異なっていません。"
  }

  # ops-migrate の role の ARN は、名前の契約 `<project>-<env>-ci-ops-{plan,apply,verify}` で、log-archive の ops-ledger の書き手と
  # 読み手が受ける（deployment-identity/ADR-0201 決定27）。
  assert {
    condition = output.ops_role_arns == {
      plan   = "arn:aws:iam::123456789012:role/tabp-admin-ci-ops-plan"
      apply  = "arn:aws:iam::123456789012:role/tabp-admin-ci-ops-apply"
      verify = "arn:aws:iam::123456789012:role/tabp-admin-ci-ops-verify"
      } && output.ops_role_arns == {
      plan   = module.github_oidc.role_arns["ops_plan"]
      apply  = module.github_oidc.role_arns["ops_apply"]
      verify = module.github_oidc.role_arns["ops_verify"]
    }
    error_message = "ops_role_arns が、plan・apply・verify の ops-migrate の role の ARN を返していません。"
  }

  assert {
    condition     = output.github_oidc_provider_arn == module.github_oidc.oidc_provider_arn
    error_message = "github_oidc_provider_arn が OIDC provider の ARN を返していません。"
  }

  assert {
    condition     = output.permissions_boundary_arns == module.github_oidc.permissions_boundary_arns && output.permissions_boundary_arns == { "ops-notification" = "arn:aws:iam::123456789012:policy/tabp-admin-ci-boundary-ops-notification" }
    error_message = "permissions_boundary_arns が、role を作る usecase ごとの boundary の ARN（usecase の名前を key にした map）を返していません。"
  }

  # env の root が名前から組む ARN と比べるので、key（usecase の名前）と ARN の形を固定する。
  assert {
    condition = keys(output.permissions_boundary_arns) == ["ops-notification"] && alltrue([
      for k, v in output.permissions_boundary_arns : can(regex("^arn:aws:iam::123456789012:policy/${var.project}-${var.env}-ci-boundary-${k}$", v))
    ])
    error_message = "permissions_boundary_arns の key が usecase の名前（ops-notification）でないか、値が arn:<partition>:iam::<account>:policy/<project>-<env>-ci-boundary-<usecase> の形ではありません。"
  }

  assert {
    condition = [for sid in ["ReadBreakGlassUsers", "ReadBreakGlassGroup", "ReadBreakGlassRole"] : one([for s in jsondecode(module.github_oidc.governance_read_policy).Statement : s.Resource if s.Sid == sid])] == [
      ["arn:aws:iam::123456789012:user/break-glass/break-glass-1", "arn:aws:iam::123456789012:user/break-glass/break-glass-2"],
      ["arn:aws:iam::123456789012:group/break-glass/break-glass"],
      ["arn:aws:iam::123456789012:role/break-glass/tabp-break-glass"],
    ]
    error_message = "break_glass_arns が内部の module の権限へ渡っていません。"
  }

  assert {
    condition = [
      one([for s in jsondecode(module.github_oidc.role_policies["plan"]).Statement : s.Resource if s.Sid == "AssumeBootstrapReadRoles"]),
      one([for s in jsondecode(module.github_oidc.governance_read_policy).Statement : s.Resource if s.Sid == "ReadMemberRoleStackSets"]),
      ] == [
      ["arn:aws:iam::111111111111:role/bootstrap/tabp-bootstrap-read"],
      ["arn:aws:cloudformation:ap-northeast-1:123456789012:stackset/tabp-break-glass:*", "arn:aws:cloudformation:ap-northeast-1:123456789012:stackset/tabp-bootstrap-read:*"],
    ]
    error_message = "bootstrap_read_role と bootstrap_member_account_ids が内部の module の権限へ渡っていません。"
  }
}

run "identity_center_wiring" {
  command = apply

  variables {
    identity_center_instance_arn       = "arn:aws:sso:::instance/ssoins-1234567890abcdef"
    identity_center_member_account_ids = { security = "222222222222" }
  }

  assert {
    condition = one([for s in jsondecode(module.github_oidc.governance_read_2_policy).Statement : s.Resource if s.Sid == "ReadIdentityCenterInstance"]) == "arn:aws:sso:::instance/ssoins-1234567890abcdef" && one([for s in jsondecode(module.github_oidc.governance_read_2_policy).Statement : s.Resource if s.Sid == "ReadIdentityCenterAssignments"]) == [
      "arn:aws:sso:::account/123456789012",
      "arn:aws:sso:::account/222222222222",
    ]
    error_message = "identity_center_instance_arn と identity_center_member_account_ids が内部の module の権限へ渡っていません。"
  }

  assert {
    condition     = output.identity_center_read_policy == module.github_oidc.governance_read_2_policy && output.identity_center_read_policy != null
    error_message = "identity_center_read_policy が、Identity Center の読み取りの policy の文書を返していません。"
  }

  assert {
    condition     = output.identity_center_manage_role_arn == "arn:aws:iam::123456789012:role/tabp-admin-ci-apply-identity" && output.identity_center_manage_role_arn == output.apply_identity_role_arn
    error_message = "identity_center_manage_role_arn が、apply-identity の role の ARN を返していません。"
  }

  assert {
    condition     = output.identity_center_owner_tag == { "tabp:permission-set-owner" = "organization-baseline" }
    error_message = "identity_center_owner_tag が、1件の map（tabp:permission-set-owner = organization-baseline）になっていません。"
  }
}

run "ec2_report_wiring" {
  command = apply

  variables {
    ec2_report = {
      bucket_arn     = "arn:aws:s3:::tabp-ec2-report-123456789012-ap-northeast-1-an"
      role_arn       = "arn:aws:iam::123456789012:role/ec2-report/tabp-ec2-report"
      key_alias_name = "alias/tabp-ec2-report"
    }
  }

  assert {
    condition     = length(setsubtract(toset(["arn:aws:iam::123456789012:role/ec2-report/tabp-ec2-report", "arn:aws:s3:::tabp-ec2-report-123456789012-ap-northeast-1-an", "arn:aws:s3:::tabp-ec2-report-123456789012-ap-northeast-1-an/*"]), toset(one([for s in jsondecode(module.github_oidc.role_policies["apply"]).Statement : s.Resource if s.Effect == "Deny" && try(s.Action, "") == "*" && !can(s.Condition) && contains(flatten([s.Resource]), "arn:aws:iam::123456789012:role/break-glass/*")])))) == 0
    error_message = "ec2_report が内部の module の apply の role の Deny へ渡っていません。"
  }

  assert {
    condition     = output.ec2_report_manage_role_arn == "arn:aws:iam::123456789012:role/tabp-admin-ci-apply-identity" && output.ec2_report_manage_role_arn == output.apply_identity_role_arn
    error_message = "ec2_report_manage_role_arn が、apply-identity の role の ARN を返していません。"
  }
}

run "organization_wiring" {
  command = apply

  assert {
    condition = {
      for st in jsondecode(module.github_oidc.governance_read_3_policy).Statement : st.Sid => st.Resource
      if endswith(st.Sid, "ByArn")
      } == {
      ReadOrganizationalUnitsByArn  = ["arn:aws:organizations::123456789012:ou/o-exampleorg/ou-ab12-11111111"]
      ReadMemberAccountsByArn       = ["arn:aws:organizations::123456789012:account/o-exampleorg/123456789012", "arn:aws:organizations::123456789012:account/o-exampleorg/111111111111"]
      ReadOrganizationPoliciesByArn = ["arn:aws:organizations::123456789012:policy/o-exampleorg/service_control_policy/p-11111111"]
    }
    error_message = "organization の OU・管理アカウントとメンバー・policy の ARN が、内部の module の read-3 へ渡っていません。"
  }

  assert {
    condition     = output.organization_policy_attach_role_arn == "arn:aws:iam::123456789012:role/tabp-admin-ci-apply-identity" && output.organization_policy_attach_role_arn == output.apply_identity_role_arn
    error_message = "organization_policy_attach_role_arn が、apply-identity の role の ARN を返していません。"
  }
}

run "organization_policy_attach_role_arn_null_outside_admin" {
  command = plan

  variables {
    env                          = "dev"
    image_registry_repositories  = ["app"]
    organization                 = null
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
  }

  assert {
    condition     = output.organization_policy_attach_role_arn == null
    error_message = "organization が null なのに、organization_policy_attach_role_arn が null ではありません。"
  }
}

run "ec2_report_manage_role_arn_null_without_input" {
  command = plan

  assert {
    condition     = output.ec2_report_manage_role_arn == null
    error_message = "ec2_report が null なのに、ec2_report_manage_role_arn が null ではありません。"
  }
}

run "identity_center_read_policy_null_without_instance" {
  command = plan

  assert {
    condition     = output.identity_center_read_policy == null
    error_message = "identity_center_instance_arn が null なのに、identity_center_read_policy が null ではありません。"
  }

  assert {
    condition     = output.identity_center_manage_role_arn == null
    error_message = "identity_center_instance_arn が null なのに、identity_center_manage_role_arn が null ではありません。"
  }
}

# 取り違えが見えるよう、上の admin とは別の値を渡す。
run "wiring" {
  command = apply

  variables {
    project                      = "t4bp"
    env                          = "dev"
    image_registry_repositories  = ["app"]
    organization                 = null
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
    state_bucket_arn             = "arn:aws:s3:::t4bp-dev-tfstate-123456789012-ap-northeast-1-an"
    state_key_arn                = "arn:aws:kms:ap-northeast-1:123456789012:key/abcdef01-2345-6789-abcd-ef0123456789"
    output_key_arn               = "arn:aws:kms:ap-northeast-1:123456789012:key/5678abcd-2345-6789-abcd-ef0123456789"
    plan_output_bucket_arn       = "arn:aws:s3:::t4bp-dev-tfplan-123456789012-ap-northeast-1-an"
    apply_output_bucket_arn      = "arn:aws:s3:::t4bp-dev-tfapply-123456789012-ap-northeast-1-an"
    break_glass_arns             = ["arn:aws:iam::123456789012:role/break-glass/t4bp-break-glass"]
  }

  assert {
    condition = module.github_oidc.roles == {
      plan            = { name = "t4bp-dev-ci-plan", environment = "dev-plan" }
      apply           = { name = "t4bp-dev-ci-apply", environment = "dev-apply" }
      apply_identity  = { name = "t4bp-dev-ci-apply-identity", environment = "dev-apply-identity" }
      unlock_identity = { name = "t4bp-dev-ci-unlock-identity", environment = "dev-unlock-identity" }
      unlock          = { name = "t4bp-dev-ci-unlock", environment = "dev-unlock" }
      ops_plan        = { name = "t4bp-dev-ci-ops-plan", environment = "dev-ops-plan" }
      ops_apply       = { name = "t4bp-dev-ci-ops-apply", environment = "dev-ops-apply" }
      ops_verify      = { name = "t4bp-dev-ci-ops-verify", environment = "dev-ops-verify" }
    }
    error_message = "role と environment の名前が、project と env から組まれていません。"
  }

  assert {
    condition     = output.permissions_boundary_arns == { "image-registry-app" = "arn:aws:iam::123456789012:policy/t4bp-dev-ci-boundary-image-registry-app", "ops-notification" = "arn:aws:iam::123456789012:policy/t4bp-dev-ci-boundary-ops-notification" }
    error_message = "permissions_boundary_arns の boundary の名前が、project と env から組まれていません。"
  }

  # run "outputs" と同じ理由で、key と ARN の形を固定する。
  assert {
    condition = keys(output.permissions_boundary_arns) == ["image-registry-app", "ops-notification"] && alltrue([
      for k, v in output.permissions_boundary_arns : can(regex("^arn:aws:iam::123456789012:policy/${var.project}-${var.env}-ci-boundary-${k}$", v))
    ])
    error_message = "permissions_boundary_arns の key が usecase の名前（dev では image-registry と ops-notification と、論理名 app の image-registry-app）でないか、値が arn:<partition>:iam::<account>:policy/<project>-<env>-ci-boundary-<usecase> の形ではありません。"
  }

  assert {
    condition = one([for s in jsondecode(module.github_oidc.role_policies["plan"]).Statement : s.Resource if s.Sid == "ListBuckets"]) == [
      "arn:aws:s3:::t4bp-dev-tfstate-123456789012-ap-northeast-1-an",
      "arn:aws:s3:::t4bp-dev-tfplan-123456789012-ap-northeast-1-an",
      "arn:aws:s3:::t4bp-dev-tfapply-123456789012-ap-northeast-1-an",
    ]
    error_message = "state_bucket_arn・plan_output_bucket_arn・apply_output_bucket_arn が内部の module の権限へ渡っていません。"
  }

  assert {
    condition     = one([for s in jsondecode(module.github_oidc.role_policies["plan"]).Statement : s.Resource if s.Sid == "ReadStateKey"]) == "arn:aws:kms:ap-northeast-1:123456789012:key/abcdef01-2345-6789-abcd-ef0123456789"
    error_message = "state_key_arn が内部の module の権限へ渡っていません。"
  }

  # 2つの鍵に別の ARN を渡し、出力の鍵の文が state の鍵でなく出力の鍵を指すことを見る。
  assert {
    condition = alltrue([
      for k in ["plan", "apply_identity"] : one([for s in jsondecode(module.github_oidc.role_policies[k]).Statement : s.Resource if s.Sid == "ReadOutputKey"]) == "arn:aws:kms:ap-northeast-1:123456789012:key/5678abcd-2345-6789-abcd-ef0123456789"
    ])
    error_message = "output_key_arn が、plan と apply-identity の role の出力の鍵の読み取りへ渡っていません。"
  }

  assert {
    condition     = one([for s in jsondecode(module.github_oidc.role_policies["apply"]).Statement : s.Resource if s.Effect == "Deny" && contains(flatten([try(s.Action, [])]), "kms:ScheduleKeyDeletion") && !can(s.Condition)]) == [var.state_key_arn, "arn:aws:kms:ap-northeast-1:123456789012:key/5678abcd-2345-6789-abcd-ef0123456789"]
    error_message = "output_key_arn が、apply の role の出力の鍵の変更の Deny へ渡っていません。"
  }

  assert {
    condition     = length(setsubtract(toset(["arn:aws:iam::123456789012:group/break-glass/*", "arn:aws:iam::123456789012:role/break-glass/*", "arn:aws:iam::123456789012:user/break-glass/*"]), toset(one([for s in jsondecode(module.github_oidc.role_policies["apply"]).Statement : s.Resource if s.Effect == "Deny" && try(s.Action, "") == "*" && !can(s.Condition) && contains(flatten([s.Resource]), "arn:aws:iam::123456789012:role/break-glass/*")])))) == 0
    error_message = "apply の role の break-glass の Deny が、path が /break-glass/ の user・group・role の pattern になっていません。"
  }

  assert {
    condition     = one([for s in jsondecode(module.github_oidc.role_policies["apply"]).Statement : s.Resource if s.Effect == "Allow" && try(s.Action, "") == "s3:PutObject"]) == "arn:aws:s3:::t4bp-dev-tfapply-123456789012-ap-northeast-1-an/apply/*"
    error_message = "apply の role の apply の出力の書き込みが、apply_output_bucket_arn の Bucket の apply/ の下の object だけになっていません。"
  }

  assert {
    condition     = !strcontains(module.github_oidc.workload_3_policy, "s3:PutBucketObjectLockConfiguration") && module.github_oidc.audit_evidence_policy == null
    error_message = "env が dev の apply の role に、Object Lock の既定の保持の書き込みか audit-evidence の管理の policy が渡っています。"
  }
}

# env は内部の module の Object Lock の既定の保持の書き込みの有無へ渡る（deployment-identity/ADR-0201 決定13）。
run "object_lock_wiring" {
  command = apply

  variables {
    env                          = "log-archive"
    audit_evidence_sources       = { config_account_ids = ["111111111111", "123456789012", "222222222222", "333333333333", "444444444444", "555555555555"], guardduty_finding_account_ids = ["222222222222", "111111111111", "123456789012", "333333333333", "444444444444", "555555555555", "666666666666"] }
    organization                 = null
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
    state_bucket_arn             = "arn:aws:s3:::tabp-log-archive-tfstate-111111111111-ap-northeast-1-an"
    state_key_arn                = "arn:aws:kms:ap-northeast-1:111111111111:key/abcdef01-2345-6789-abcd-ef0123456789"
    output_key_arn               = "arn:aws:kms:ap-northeast-1:111111111111:key/5678abcd-2345-6789-abcd-ef0123456789"
    plan_output_bucket_arn       = "arn:aws:s3:::tabp-log-archive-tfplan-111111111111-ap-northeast-1-an"
    apply_output_bucket_arn      = "arn:aws:s3:::tabp-log-archive-tfapply-111111111111-ap-northeast-1-an"
    break_glass_arns             = ["arn:aws:iam::111111111111:role/break-glass/tabp-break-glass"]
  }

  override_data {
    target = module.github_oidc.data.aws_caller_identity.current
    values = { account_id = "111111111111" }
  }

  assert {
    condition     = one([for s in jsondecode(module.github_oidc.audit_evidence_policy).Statement : s.Resource if s.Sid == "PutWorkloadObjectLock"]) == "arn:aws:s3:::tabp-log-archive-audit-111111111111-ap-northeast-1-an" && [for s in jsondecode(module.github_oidc.workload_3_policy).Statement : s.Resource if contains(flatten([s.Action]), "s3:PutBucketObjectLockConfiguration")] == ["arn:aws:s3:::tabp-log-archive-ops-ledger-111111111111-ap-northeast-1-an"]
    error_message = "env が log-archive の apply の role に、Object Lock の既定の保持の書き込みが、audit-evidence の保管庫（audit-evidence の policy）と ops-ledger の記録の Bucket（workload-3）に渡っていません。"
  }
}

run "log_archive_wiring" {
  command = apply

  variables {
    log_archive_account_id = "333333333333"
  }

  assert {
    condition     = one([for s in jsondecode(module.github_oidc.workload_read_2_policy).Statement : s.Resource if s.Sid == "DescribeLogArchiveKeys"]) == "arn:aws:kms:ap-northeast-1:333333333333:key/*"
    error_message = "log_archive_account_id が、内部の module の log-archive の鍵の DescribeKey へ渡っていません。"
  }
}

# env が security のときだけ、security-tooling の boundary が permissions_boundary_arns に加わる（deployment-identity/ADR-0201 決定15）。
run "management_account_id_wiring" {
  command = apply

  variables {
    env                          = "log-archive"
    audit_evidence_sources       = { config_account_ids = ["111111111111", "123456789012", "222222222222", "333333333333", "444444444444", "555555555555"], guardduty_finding_account_ids = ["222222222222", "111111111111", "123456789012", "333333333333", "444444444444", "555555555555", "666666666666"] }
    organization                 = null
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
    state_bucket_arn             = "arn:aws:s3:::tabp-log-archive-tfstate-111111111111-ap-northeast-1-an"
    state_key_arn                = "arn:aws:kms:ap-northeast-1:111111111111:key/abcdef01-2345-6789-abcd-ef0123456789"
    output_key_arn               = "arn:aws:kms:ap-northeast-1:111111111111:key/5678abcd-2345-6789-abcd-ef0123456789"
    plan_output_bucket_arn       = "arn:aws:s3:::tabp-log-archive-tfplan-111111111111-ap-northeast-1-an"
    apply_output_bucket_arn      = "arn:aws:s3:::tabp-log-archive-tfapply-111111111111-ap-northeast-1-an"
    break_glass_arns             = ["arn:aws:iam::111111111111:role/break-glass/tabp-break-glass"]
    management_account_id        = "444444444444"
  }

  override_data {
    target = module.github_oidc.data.aws_caller_identity.current
    values = { account_id = "111111111111" }
  }

  assert {
    condition     = one([for s in jsondecode(module.github_oidc.workload_read_2_policy).Statement : s.Resource if s.Sid == "ReadAccountIdsParameterForWorkload"]) == "arn:aws:ssm:ap-northeast-1:444444444444:parameter/tabp/organization-baseline/account-ids"
    error_message = "management_account_id が、内部の module の共有の account-ids の parameter の GetParameter へ渡っていません。"
  }
}

run "security_tooling_boundary_wiring" {
  command = apply

  variables {
    env                          = "security"
    organization_id              = "o-contract0123"
    organization                 = null
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
    state_bucket_arn             = "arn:aws:s3:::tabp-security-tfstate-111111111111-ap-northeast-1-an"
    state_key_arn                = "arn:aws:kms:ap-northeast-1:111111111111:key/abcdef01-2345-6789-abcd-ef0123456789"
    output_key_arn               = "arn:aws:kms:ap-northeast-1:111111111111:key/5678abcd-2345-6789-abcd-ef0123456789"
    plan_output_bucket_arn       = "arn:aws:s3:::tabp-security-tfplan-111111111111-ap-northeast-1-an"
    apply_output_bucket_arn      = "arn:aws:s3:::tabp-security-tfapply-111111111111-ap-northeast-1-an"
    break_glass_arns             = ["arn:aws:iam::111111111111:role/break-glass/tabp-break-glass"]
    management_account_id        = "444444444444"
  }

  override_data {
    target = module.github_oidc.data.aws_caller_identity.current
    values = { account_id = "111111111111" }
  }

  assert {
    condition = output.permissions_boundary_arns == module.github_oidc.permissions_boundary_arns && output.permissions_boundary_arns == {
      "ops-notification" = "arn:aws:iam::111111111111:policy/tabp-security-ci-boundary-ops-notification"
      "security-tooling" = "arn:aws:iam::111111111111:policy/tabp-security-ci-boundary-security-tooling"
    }
    error_message = "env が security の permissions_boundary_arns が、ops-notification と security-tooling の boundary の ARN を返していません。"
  }

  # 公開入力 organization_id は、security-tooling の boundary の、組織の trail の log stream の接頭辞に届く（deployment-identity/ADR-0201 決定15）。
  assert {
    condition = one([for s in jsondecode(module.github_oidc.boundary_policies["security-tooling"]).Statement : s.Resource if try(s.Sid, "") == "WriteTrailLogs"]) == [
      "arn:aws:logs:ap-northeast-1:111111111111:log-group:tabp-security-sec-cloudtrail-logs:log-stream:111111111111_CloudTrail_*",
      "arn:aws:logs:ap-northeast-1:111111111111:log-group:tabp-security-sec-cloudtrail-logs:log-stream:o-contract0123_*_CloudTrail_*",
    ]
    error_message = "organization_id が、security-tooling の boundary の WriteTrailLogs の、組織の trail の log stream に届いていません。"
  }
}

# env が log-archive のときだけ、audit-evidence の boundary が permissions_boundary_arns に加わる（deployment-identity/ADR-0201 決定15）。
run "audit_evidence_boundary_wiring" {
  command = apply

  variables {
    env                          = "log-archive"
    audit_evidence_sources       = { config_account_ids = ["111111111111", "123456789012", "222222222222", "333333333333", "444444444444", "555555555555"], guardduty_finding_account_ids = ["222222222222", "111111111111", "123456789012", "333333333333", "444444444444", "555555555555", "666666666666"] }
    organization                 = null
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
    state_bucket_arn             = "arn:aws:s3:::tabp-log-archive-tfstate-111111111111-ap-northeast-1-an"
    state_key_arn                = "arn:aws:kms:ap-northeast-1:111111111111:key/abcdef01-2345-6789-abcd-ef0123456789"
    output_key_arn               = "arn:aws:kms:ap-northeast-1:111111111111:key/5678abcd-2345-6789-abcd-ef0123456789"
    plan_output_bucket_arn       = "arn:aws:s3:::tabp-log-archive-tfplan-111111111111-ap-northeast-1-an"
    apply_output_bucket_arn      = "arn:aws:s3:::tabp-log-archive-tfapply-111111111111-ap-northeast-1-an"
    break_glass_arns             = ["arn:aws:iam::111111111111:role/break-glass/tabp-break-glass"]
  }

  override_data {
    target = module.github_oidc.data.aws_caller_identity.current
    values = { account_id = "111111111111" }
  }

  assert {
    condition     = output.permissions_boundary_arns == module.github_oidc.permissions_boundary_arns && output.permissions_boundary_arns == { for k in ["audit-evidence-config", "audit-evidence-guardduty", "ops-notification"] : k => "arn:aws:iam::111111111111:policy/tabp-log-archive-ci-boundary-${k}" }
    error_message = "env が log-archive の permissions_boundary_arns が、ops-notification と、audit-evidence の Config 用・GuardDuty 用の boundary の ARN を、その key で返していません（旧い audit-evidence の key を返さない）（deployment-identity/ADR-0201 決定15）。"
  }
}

# 各集合は独立に16件まで受け付け、両方が上限でも同じ boundary の ARN を返す（deployment-identity/ADR-0201 決定15・21）。
run "audit_evidence_boundary_wiring_at_cap" {
  command = apply

  variables {
    env                          = "log-archive"
    audit_evidence_sources       = { config_account_ids = ["100000000001", "100000000002", "100000000003", "100000000004", "100000000005", "100000000006", "100000000007", "100000000008", "111111111111", "123456789012", "222222222222", "333333333333", "444444444444", "555555555555", "666666666666", "777777777777"], guardduty_finding_account_ids = ["100000000001", "100000000002", "100000000003", "100000000004", "100000000005", "100000000006", "100000000007", "100000000008", "222222222222", "111111111111", "123456789012", "333333333333", "444444444444", "555555555555", "666666666666", "888888888888"] }
    organization                 = null
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
    state_bucket_arn             = "arn:aws:s3:::tabp-log-archive-tfstate-111111111111-ap-northeast-1-an"
    state_key_arn                = "arn:aws:kms:ap-northeast-1:111111111111:key/abcdef01-2345-6789-abcd-ef0123456789"
    output_key_arn               = "arn:aws:kms:ap-northeast-1:111111111111:key/5678abcd-2345-6789-abcd-ef0123456789"
    plan_output_bucket_arn       = "arn:aws:s3:::tabp-log-archive-tfplan-111111111111-ap-northeast-1-an"
    apply_output_bucket_arn      = "arn:aws:s3:::tabp-log-archive-tfapply-111111111111-ap-northeast-1-an"
    break_glass_arns             = ["arn:aws:iam::111111111111:role/break-glass/tabp-break-glass"]
  }

  override_data {
    target = module.github_oidc.data.aws_caller_identity.current
    values = { account_id = "111111111111" }
  }

  assert {
    condition     = output.permissions_boundary_arns == { for k in ["audit-evidence-config", "audit-evidence-guardduty", "ops-notification"] : k => "arn:aws:iam::111111111111:policy/tabp-log-archive-ci-boundary-${k}" }
    error_message = "Config と GuardDuty がそれぞれ16件のとき、permissions_boundary_arns が audit-evidence の2つの boundary の ARN を返していません。"
  }

  # Config だけの ID（777777777777）と GuardDuty だけの ID（888888888888）で、2つの集合を取り違えずに渡すことを見る。
  assert {
    condition = (
      one([for s in jsondecode(module.github_oidc.boundary_policies["audit-evidence-config"]).Statement : s.Resource if try(s.Sid, "") == "ReplicateToVault"]) == [for a in ["100000000001", "100000000002", "100000000003", "100000000004", "100000000005", "100000000006", "100000000007", "100000000008", "111111111111", "123456789012", "222222222222", "333333333333", "444444444444", "555555555555", "666666666666", "777777777777"] : "arn:aws:s3:::tabp-log-archive-audit-111111111111-ap-northeast-1-an/AWSLogs/${a}/Config/*"] &&
      one([for s in jsondecode(module.github_oidc.boundary_policies["audit-evidence-guardduty"]).Statement : s.Resource if try(s.Sid, "") == "ReplicateToVault"]) == [for a in ["100000000001", "100000000002", "100000000003", "100000000004", "100000000005", "100000000006", "100000000007", "100000000008", "111111111111", "123456789012", "222222222222", "333333333333", "444444444444", "555555555555", "666666666666", "888888888888"] : "arn:aws:s3:::tabp-log-archive-audit-111111111111-ap-northeast-1-an/AWSLogs/${a}/GuardDuty/*"]
    )
    error_message = "Config と GuardDuty がそれぞれ16件のとき、各 boundary の ReplicateToVault の Resource が、その集合の16件の ID の保管庫の完全な ARN になっていません。"
  }
}

run "no_audit_evidence_boundary_in_sandbox" {
  command = apply

  variables {
    env                          = "sandbox"
    image_registry_repositories  = ["app"]
    organization                 = null
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
    state_bucket_arn             = "arn:aws:s3:::tabp-sandbox-tfstate-111111111111-ap-northeast-1-an"
    state_key_arn                = "arn:aws:kms:ap-northeast-1:111111111111:key/abcdef01-2345-6789-abcd-ef0123456789"
    output_key_arn               = "arn:aws:kms:ap-northeast-1:111111111111:key/5678abcd-2345-6789-abcd-ef0123456789"
    plan_output_bucket_arn       = "arn:aws:s3:::tabp-sandbox-tfplan-111111111111-ap-northeast-1-an"
    apply_output_bucket_arn      = "arn:aws:s3:::tabp-sandbox-tfapply-111111111111-ap-northeast-1-an"
    break_glass_arns             = ["arn:aws:iam::111111111111:role/break-glass/tabp-break-glass"]
  }

  override_data {
    target = module.github_oidc.data.aws_caller_identity.current
    values = { account_id = "111111111111" }
  }

  assert {
    condition = output.permissions_boundary_arns == {
      "image-registry-app" = "arn:aws:iam::111111111111:policy/tabp-sandbox-ci-boundary-image-registry-app"
      "ops-notification"   = "arn:aws:iam::111111111111:policy/tabp-sandbox-ci-boundary-ops-notification"
    }
    error_message = "env が sandbox の permissions_boundary_arns が、image-registry の論理名 app と ops-notification の boundary の ARN だけを返していません（払い出しの無い env は払い出し専用の image-registry の boundary を持たない。audit-evidence の boundary は log-archive にだけ置く）。"
  }
}

run "image_registry_boundary_in_stg" {
  command = apply

  variables {
    env                          = "stg"
    image_registry_repositories  = ["app"]
    organization                 = null
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
    state_bucket_arn             = "arn:aws:s3:::tabp-stg-tfstate-111111111111-ap-northeast-1-an"
    state_key_arn                = "arn:aws:kms:ap-northeast-1:111111111111:key/abcdef01-2345-6789-abcd-ef0123456789"
    output_key_arn               = "arn:aws:kms:ap-northeast-1:111111111111:key/5678abcd-2345-6789-abcd-ef0123456789"
    plan_output_bucket_arn       = "arn:aws:s3:::tabp-stg-tfplan-111111111111-ap-northeast-1-an"
    apply_output_bucket_arn      = "arn:aws:s3:::tabp-stg-tfapply-111111111111-ap-northeast-1-an"
    break_glass_arns             = ["arn:aws:iam::111111111111:role/break-glass/tabp-break-glass"]
  }

  override_data {
    target = module.github_oidc.data.aws_caller_identity.current
    values = { account_id = "111111111111" }
  }

  assert {
    condition = output.permissions_boundary_arns == {
      "image-registry-app" = "arn:aws:iam::111111111111:policy/tabp-stg-ci-boundary-image-registry-app"
      "ops-notification"   = "arn:aws:iam::111111111111:policy/tabp-stg-ci-boundary-ops-notification"
    }
    error_message = "env が stg の permissions_boundary_arns が、image-registry の論理名 app と ops-notification の boundary の ARN だけを返していません（払い出しの無い env は払い出し専用の image-registry の boundary を持たない）。"
  }
}

run "image_registry_boundary_in_prd" {
  command = apply

  variables {
    env                          = "prd"
    image_registry_repositories  = ["app"]
    organization                 = null
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
    state_bucket_arn             = "arn:aws:s3:::tabp-prd-tfstate-111111111111-ap-northeast-1-an"
    state_key_arn                = "arn:aws:kms:ap-northeast-1:111111111111:key/abcdef01-2345-6789-abcd-ef0123456789"
    output_key_arn               = "arn:aws:kms:ap-northeast-1:111111111111:key/5678abcd-2345-6789-abcd-ef0123456789"
    plan_output_bucket_arn       = "arn:aws:s3:::tabp-prd-tfplan-111111111111-ap-northeast-1-an"
    apply_output_bucket_arn      = "arn:aws:s3:::tabp-prd-tfapply-111111111111-ap-northeast-1-an"
    break_glass_arns             = ["arn:aws:iam::111111111111:role/break-glass/tabp-break-glass"]
  }

  override_data {
    target = module.github_oidc.data.aws_caller_identity.current
    values = { account_id = "111111111111" }
  }

  assert {
    condition = output.permissions_boundary_arns == {
      "image-registry-app" = "arn:aws:iam::111111111111:policy/tabp-prd-ci-boundary-image-registry-app"
      "ops-notification"   = "arn:aws:iam::111111111111:policy/tabp-prd-ci-boundary-ops-notification"
    }
    error_message = "env が prd の permissions_boundary_arns が、image-registry の論理名 app と ops-notification の boundary の ARN だけを返していません（払い出しの無い env は払い出し専用の image-registry の boundary を持たない）。"
  }
}

# 公開入力の previous_repository が内部 module へ届き、各 role の sub が新旧2つの名前になる（deployment-identity/ADR-0101 決定8）。
run "previous_repository_reaches_trust" {
  command = apply

  variables {
    github = { owner = "octo-org", owner_id = "123456", repository = "octo-repo", repository_id = "456789", previous_repository = "old.repo_1" }
  }

  assert {
    condition = { for k, p in module.github_oidc.trust_policies : k => jsondecode(p).Statement[0].Condition.StringEquals["token.actions.githubusercontent.com:sub"] } == { for k, r in module.github_oidc.roles : k => [
      "repo:octo-org@123456/octo-repo@456789:environment:${r.environment}",
      "repo:octo-org@123456/old.repo_1@456789:environment:${r.environment}",
    ] }
    error_message = "公開入力の previous_repository が、各 role の sub の2つ目の値に届いていません。"
  }
}
