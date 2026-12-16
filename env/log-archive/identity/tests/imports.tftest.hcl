# mock の provider からは import できないので、import の取り込み先を override する。ID は locals の値で見る。
mock_provider "aws" {
  mock_data "aws_caller_identity" {
    defaults = { account_id = "111111111111" }
  }
  mock_data "aws_region" {
    defaults = { region = "ap-northeast-1" }
  }
  mock_data "aws_partition" {
    defaults = { partition = "aws" }
  }
  mock_data "aws_organizations_organization" {
    defaults = { master_account_id = "999999999999" }
  }
  # sandbox も載る共有の ID の一覧。Config の送信元に sandbox が入らないことを見る。
  mock_data "aws_ssm_parameter" {
    defaults = { insecure_value = "{\"security\":\"222222222222\",\"log-archive\":\"111111111111\",\"dev\":\"444444444444\",\"stg\":\"555555555555\",\"prd\":\"666666666666\",\"sandbox\":\"777777777777\"}" }
  }
  mock_data "aws_kms_alias" {
    defaults = { target_key_id = "1234abcd-12ab-34cd-56ef-1234567890ab" }
  }
  # attachment の policy_arn は ARN の形を検証するので、mock の policy の ARN を ARN の形にする。
  mock_resource "aws_iam_policy" {
    defaults = { arn = "arn:aws:iam::111111111111:policy/mock" }
  }
}

# state の鍵の Key Policy の precondition（同じアカウントの role）を plan で評価させるため、role の ARN を既知の値にする。
override_resource {
  target          = module.deployment_identity.module.github_oidc.aws_iam_role.this
  override_during = plan
  values          = { arn = "arn:aws:iam::111111111111:role/tabp-log-archive-ci-plan" }
}

override_resource {
  target          = module.deployment_identity.module.github_oidc.aws_iam_role.apply_identity
  override_during = plan
  values          = { arn = "arn:aws:iam::111111111111:role/tabp-log-archive-ci-apply-identity" }
}

override_resource {
  target = module.state_backend.module.s3.aws_s3_bucket.this
  values = { arn = "arn:aws:s3:::tabp-log-archive-tfstate-111111111111-ap-northeast-1-an" }
}

override_resource {
  target = module.state_backend.module.plan_output.aws_s3_bucket.this
  values = { arn = "arn:aws:s3:::tabp-log-archive-tfplan-111111111111-ap-northeast-1-an" }
}

override_resource {
  target = module.state_backend.module.apply_output.aws_s3_bucket.this
  values = { arn = "arn:aws:s3:::tabp-log-archive-tfapply-111111111111-ap-northeast-1-an" }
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

override_resource {
  target = module.state_backend.module.s3.aws_s3_bucket_lifecycle_configuration.this
}

override_resource {
  target = module.state_backend.module.s3.aws_s3_bucket_server_side_encryption_configuration.this
}

override_resource {
  target = module.state_backend.module.s3.aws_s3_bucket_policy.this
}

override_resource {
  target = module.state_backend.module.plan_output.aws_s3_bucket_public_access_block.this
}

override_resource {
  target = module.state_backend.module.plan_output.aws_s3_bucket_ownership_controls.this
}

override_resource {
  target = module.state_backend.module.plan_output.aws_s3_bucket_versioning.this
}

override_resource {
  target = module.state_backend.module.plan_output.aws_s3_bucket_lifecycle_configuration.this
}

override_resource {
  target = module.state_backend.module.plan_output.aws_s3_bucket_server_side_encryption_configuration.this
}

override_resource {
  target = module.state_backend.module.plan_output.aws_s3_bucket_policy.this
}

override_resource {
  target = module.state_backend.module.apply_output.aws_s3_bucket_public_access_block.this
}

override_resource {
  target = module.state_backend.module.apply_output.aws_s3_bucket_ownership_controls.this
}

override_resource {
  target = module.state_backend.module.apply_output.aws_s3_bucket_versioning.this
}

override_resource {
  target = module.state_backend.module.apply_output.aws_s3_bucket_lifecycle_configuration.this
}

override_resource {
  target = module.state_backend.module.apply_output.aws_s3_bucket_server_side_encryption_configuration.this
}

override_resource {
  target = module.state_backend.module.apply_output.aws_s3_bucket_policy.this
}

override_resource {
  target = module.state_backend.module.kms.aws_kms_key.this
  values = { arn = "arn:aws:kms:ap-northeast-1:111111111111:key/1234abcd-12ab-34cd-56ef-1234567890ab" }
}

override_resource {
  target = module.state_backend.module.kms.aws_kms_alias.this
}

override_resource {
  target = module.state_backend.module.kms.aws_kms_key_policy.this
}

# 出力の鍵の ID は、出力の鍵の alias の data source から取る。state の鍵と別の値にする。
override_data {
  target = data.aws_kms_alias.output
  values = { target_key_id = "5678abcd-12ab-34cd-56ef-1234567890ab" }
}

# CI の role の policy が出力の鍵の ARN を持つので、ARN を既知の値にする。
override_resource {
  target          = module.state_backend.module.output_kms.aws_kms_key.this
  override_during = plan
  values          = { arn = "arn:aws:kms:ap-northeast-1:111111111111:key/5678abcd-12ab-34cd-56ef-1234567890ab" }
}

override_resource {
  target = module.state_backend.module.output_kms.aws_kms_alias.this
}

override_resource {
  target = module.state_backend.module.output_kms.aws_kms_key_policy.this
}

override_resource {
  target = module.deployment_identity.module.github_oidc.aws_iam_openid_connect_provider.github
}

override_resource {
  target = module.deployment_identity.module.github_oidc.aws_iam_role_policy.apply_identity
}

override_resource {
  target = module.deployment_identity.module.github_oidc.aws_iam_role_policy.this
}

override_resource {
  target = module.deployment_identity.module.github_oidc.aws_iam_role_policies_exclusive.this
}

override_resource {
  target = module.deployment_identity.module.github_oidc.aws_iam_policy.manage
  values = { arn = "arn:aws:iam::111111111111:policy/mock" }
}

override_resource {
  target = module.deployment_identity.module.github_oidc.aws_iam_policy.workload
  values = { arn = "arn:aws:iam::111111111111:policy/mock" }
}

override_resource {
  target = module.deployment_identity.module.github_oidc.aws_iam_policy.workload_read
  values = { arn = "arn:aws:iam::111111111111:policy/mock" }
}

override_resource {
  target = module.deployment_identity.module.github_oidc.aws_iam_policy.workload_2
  values = { arn = "arn:aws:iam::111111111111:policy/mock" }
}

override_resource {
  target = module.deployment_identity.module.github_oidc.aws_iam_policy.workload_read_2
  values = { arn = "arn:aws:iam::111111111111:policy/mock" }
}

override_resource {
  target = module.deployment_identity.module.github_oidc.aws_iam_policy.workload_3
  values = { arn = "arn:aws:iam::111111111111:policy/mock" }
}

override_resource {
  target = module.deployment_identity.module.github_oidc.aws_iam_policy.audit_evidence
  values = { arn = "arn:aws:iam::111111111111:policy/mock" }
}

override_resource {
  target = module.deployment_identity.module.github_oidc.aws_iam_policy.boundary
  values = { arn = "arn:aws:iam::111111111111:policy/mock" }
}

override_resource {
  target = module.deployment_identity.module.github_oidc.aws_iam_role_policy_attachment.manage
}

override_resource {
  target = module.deployment_identity.module.github_oidc.aws_iam_role_policy_attachment.workload
}

override_resource {
  target = module.deployment_identity.module.github_oidc.aws_iam_role_policy_attachment.workload_read
}

override_resource {
  target = module.deployment_identity.module.github_oidc.aws_iam_role_policy_attachment.workload_2
}

override_resource {
  target = module.deployment_identity.module.github_oidc.aws_iam_role_policy_attachment.plan_workload_read
}

override_resource {
  target = module.deployment_identity.module.github_oidc.aws_iam_role_policy_attachment.workload_read_2
}

override_resource {
  target = module.deployment_identity.module.github_oidc.aws_iam_role_policy_attachment.workload_3
}

override_resource {
  target = module.deployment_identity.module.github_oidc.aws_iam_role_policy_attachment.plan_workload_read_2
}

override_resource {
  target = module.deployment_identity.module.github_oidc.aws_iam_role_policy_attachment.audit_evidence
}

override_resource {
  target = module.deployment_identity.module.github_oidc.aws_iam_role_policy_attachments_exclusive.this
}

override_resource {
  target = module.deployment_identity.module.service_linked_roles.aws_iam_service_linked_role.chatbot
}

run "bucket_names" {
  command = plan

  assert {
    condition = local.bucket_names == {
      s3           = "tabp-log-archive-tfstate-111111111111-ap-northeast-1-an"
      plan_output  = "tabp-log-archive-tfplan-111111111111-ap-northeast-1-an"
      apply_output = "tabp-log-archive-tfapply-111111111111-ap-northeast-1-an"
    }
    error_message = "取り込む3つの Bucket の名前が、usecase の命名と一致しません。"
  }

  assert {
    condition     = module.state_backend.state_key_alias_name == "alias/tabp-log-archive-tfstate"
    error_message = "state の鍵の alias が alias/tabp-log-archive-tfstate になっていません。"
  }
}

run "iam_import_ids" {
  command = plan

  assert {
    condition = local.role_names == {
      plan            = "tabp-log-archive-ci-plan"
      apply           = "tabp-log-archive-ci-apply"
      apply_identity  = "tabp-log-archive-ci-apply-identity"
      unlock_identity = "tabp-log-archive-ci-unlock-identity"
      unlock          = "tabp-log-archive-ci-unlock"
    }
    error_message = "取り込む role の名前が、deployment-identity の命名と一致しません。"
  }

  assert {
    condition = local.attachments == {
      manage               = "tabp-log-archive-ci-apply-identity/arn:aws:iam::111111111111:policy/tabp-log-archive-ci-apply-identity-manage"
      workload             = "tabp-log-archive-ci-apply/arn:aws:iam::111111111111:policy/tabp-log-archive-ci-apply-workload"
      workload_read        = "tabp-log-archive-ci-apply/arn:aws:iam::111111111111:policy/tabp-log-archive-ci-apply-workload-read"
      workload_2           = "tabp-log-archive-ci-apply/arn:aws:iam::111111111111:policy/tabp-log-archive-ci-apply-workload-2"
      workload_read_2      = "tabp-log-archive-ci-apply/arn:aws:iam::111111111111:policy/tabp-log-archive-ci-apply-workload-read-2"
      workload_3           = "tabp-log-archive-ci-apply/arn:aws:iam::111111111111:policy/tabp-log-archive-ci-apply-workload-3"
      plan_workload_read   = "tabp-log-archive-ci-plan/arn:aws:iam::111111111111:policy/tabp-log-archive-ci-apply-workload-read"
      plan_workload_read_2 = "tabp-log-archive-ci-plan/arn:aws:iam::111111111111:policy/tabp-log-archive-ci-apply-workload-read-2"
      audit_evidence       = "tabp-log-archive-ci-apply/arn:aws:iam::111111111111:policy/tabp-log-archive-ci-apply-audit-evidence"
    }
    error_message = "取り込む attachment の ID（role の名前と policy の ARN）が、deployment-identity の付け方と一致しません。"
  }

  assert {
    condition = local.boundary_policy_arns == {
      "ops-notification" = "arn:aws:iam::111111111111:policy/tabp-log-archive-ci-boundary-ops-notification"
    }
    error_message = "取り込む boundary の policy の ARN が、deployment-identity の命名と一致しません。"
  }

  assert {
    condition     = length(local.chatbot_slr) == 1 && lookup(local.chatbot_slr, "arn:aws:iam::111111111111:role/aws-service-role/management.chatbot.amazonaws.com/AWSServiceRoleForAWSChatbot", null) == 0
    error_message = "取り込む Chatbot の service-linked role が、aws の partition で1つになっていません。"
  }
}

run "state_key_id_from_alias" {
  command = plan

  assert {
    condition     = data.aws_kms_alias.state.name == "alias/tabp-log-archive-tfstate" && data.aws_kms_alias.state.target_key_id == "1234abcd-12ab-34cd-56ef-1234567890ab"
    error_message = "鍵の ID を、state の鍵の alias の data source から取っていません。"
  }
}

run "output_key_id_from_alias" {
  command = plan

  assert {
    condition     = data.aws_kms_alias.output.name == "alias/tabp-log-archive-tfoutput" && data.aws_kms_alias.output.target_key_id == "5678abcd-12ab-34cd-56ef-1234567890ab"
    error_message = "出力の鍵の ID を、出力の鍵の alias の data source から取っていません。"
  }
}

run "break_glass_arn" {
  command = plan

  assert {
    condition     = local.break_glass_arn == "arn:aws:iam::111111111111:role/break-glass/tabp-break-glass"
    error_message = "break-glass の role の ARN が、organization-baseline の member_break_glass_role と同じ path と名前になっていません。"
  }
}

# audit-evidence の boundary の送信元（deployment-identity/ADR-0201 決定15）。共有の ID の一覧と管理アカウントの ID から、Config は
# sandbox を除く6つの env を、GuardDuty の finding の所属アカウントは sandbox を含む全部から、この root の guardduty_retired_envs の env を
# 除いて引く（期待は mock の env と ID の対応から組む）。
run "audit_evidence_sources_from_shared_ids" {
  command = plan

  assert {
    condition = local.audit_evidence_sources == {
      config_account_ids = toset(["999999999999", "222222222222", "111111111111", "444444444444", "555555555555", "666666666666"])
      guardduty_finding_account_ids = toset([
        for e, id in { admin = "999999999999", security = "222222222222", "log-archive" = "111111111111", dev = "444444444444", stg = "555555555555", prd = "666666666666", sandbox = "777777777777" } : id if !contains(local.guardduty_retired_envs, e)
      ])
    }
    error_message = "audit-evidence の boundary の送信元が、Config は管理アカウントと共有の ID の一覧の sandbox を除く6つの env、GuardDuty は sandbox を含む全部から guardduty_retired_envs の env を除いたものになっていません。"
  }

  # module の呼び出しは、送信元の local をそのまま渡す（terraform test は子 module の resource を読めないので、渡し方を字面で見る）。
  assert {
    condition     = length(local.config_source_envs) > 0 && length(regexall("(?m)^\\s*audit_evidence_sources\\s*=\\s*local\\.audit_evidence_sources\\s*$", file("main.tf"))) == 1
    error_message = "env/log-archive/identity/main.tf の deployment_identity の呼び出しが、audit_evidence_sources に local.audit_evidence_sources をそのまま渡していません。"
  }

  # Config の送信元の env の一覧は workload root と同じ字面にし、conftest/hcl/root の RT301 が一致を見る。その宣言が、この root と
  # workload root の config_source_envs を名指していること（Rego のテストは実際の宣言を読まない）。
  assert {
    condition     = length(local.config_source_envs) > 0 && contains(jsondecode(file("../../../conftest/hcl/root/decl.json")).root_decl.shared_locals, { dirs = ["env/log-archive", "env/log-archive/identity"], names = { config_source_envs = "env_list" } })
    error_message = "conftest/hcl/root/decl.json の shared_locals が、log-archive の2つの root の config_source_envs（env_list）を名指していません。"
  }
}

# GuardDuty の finding の所属アカウントの集合は、deployment-identity が複製の alarm の権限と boundary を組み、workload root が
# audit-evidence の複製の rule と alarm を組む。どちらの root も、同じ共有の ID の一覧と管理アカウントの ID の対応から、自分の
# guardduty_retired_envs の env を除いて引くことを、両方の root の字面で見る（terraform test は別の root の値を読めない）。
# 2つの退役の一覧の形と包含と、共有の一覧の data source の lifecycle の postcondition の形（block の数と、for の中を含む condition の
# 式の木と参照）は、conftest/hcl/root の RT303 が構文で見る。
run "guardduty_finding_accounts_match_workload_root" {
  command = plan

  # 字面はコメント（/* */・#・//）を除いてから見る。
  assert {
    condition = alltrue([
      for f in [for raw in [file("main.tf"), file("../main.tf")] : replace(replace(raw, "/(?s)/\\*.*?\\*//", ""), "/(?m)(#|//).*$/", "")] : (
        length(regexall("(?m)^\\s*account_ids\\s*=\\s*merge\\(jsondecode\\(data\\.aws_ssm_parameter\\.account_ids\\.insecure_value\\), \\{ admin = data\\.aws_organizations_organization\\.this\\.master_account_id \\}\\)\\s*$", f)) == 1 &&
        length(regexall("(?m)^\\s*guardduty_finding_account_ids\\s*=\\s*toset\\(\\[for e, id in local\\.account_ids : id if !contains\\(local\\.guardduty_retired_envs, e\\)\\]\\)\\s*$", f)) == 1 &&
        length(regexall("organization-baseline/account-ids\"", f)) == 1
      )
    ]) && length(regexall("(?m)^\\s*finding_account_ids\\s*=\\s*local\\.guardduty_finding_account_ids\\s*$", replace(replace(file("../main.tf"), "/(?s)/\\*.*?\\*//", ""), "/(?m)(#|//).*$/", ""))) == 1 && local.guardduty_finding_account_ids == toset([for e, id in local.account_ids : id if !contains(local.guardduty_retired_envs, e)])
    error_message = "log-archive の identity root と workload root が、GuardDuty の finding の所属アカウントの集合を、同じ共有の ID の一覧から自分の guardduty_retired_envs を除く式で引いていないか、workload root が audit-evidence にその local を渡していません。"
  }

  # 共有の一覧は、管理アカウント（mock の 999999999999）の parameter を完全な ARN で読む。workload root の同じ照合は
  # env/log-archive/tests/wiring.tftest.hcl が持つ。
  assert {
    condition     = data.aws_ssm_parameter.account_ids.name == "arn:aws:ssm:ap-northeast-1:999999999999:parameter/tabp/organization-baseline/account-ids"
    error_message = "identity root が、アカウントの ID の一覧の parameter を、管理アカウントの完全な ARN で読んでいません。"
  }

  # 退役の一覧が空のとき、集合は共有の一覧のすべての値と管理アカウントになる（mock の sandbox を含む）。
  assert {
    condition     = length(local.guardduty_retired_envs) > 0 || local.guardduty_finding_account_ids == toset(["999999999999", "222222222222", "111111111111", "444444444444", "555555555555", "666666666666", "777777777777"])
    error_message = "退役の env の無い identity root の GuardDuty の finding の所属アカウントが、共有の一覧のすべての値と管理アカウントになっていません。"
  }

  # 2つの退役の一覧を RT303 が見ること。その宣言が、この root と workload root の guardduty_retired_envs を名指していること
  # （Rego のテストは実際の宣言を読まない）。
  assert {
    condition     = length(local.guardduty_retired_envs) >= 0 && jsondecode(file("../../../conftest/hcl/root/decl.json")).root_decl.retired_envs == { superset = "env/log-archive", subset = "env/log-archive/identity", name = "guardduty_retired_envs", protected_envs = ["security"], source = { type = "aws_ssm_parameter", name = "account_ids", attribute = "insecure_value" } }
    error_message = "conftest/hcl/root/decl.json の retired_envs が、log-archive の workload root を上位、identity root を部分集合とする guardduty_retired_envs と、外せない委任管理者の security と、共有の一覧の data source（data.aws_ssm_parameter.account_ids の insecure_value）を名指していません。"
  }
}

# 退役の中間状態（deployment-identity/ADR-0201 決定15、docs/setup/audit-evidence.md の 6）。共有の一覧に、workload root だけが
# guardduty_retired_envs に足した env（legacy）を置く。identity root は自分の退役の一覧の env だけを除くので、legacy の ID を保持し、
# workload root と同じ一覧から引く集合（legacy も除く）との差はその ID だけになる。workload root の値はこの root のテストから
# 読めないので、両 root が同じ式で引くことは guardduty_finding_accounts_match_workload_root が、退役の一覧の包含は
# conftest/hcl/root の RT303 が見る。9件になる入力の拒否は、子 module の variable を expect_failures に置けないので、
# usecases/deployment-identity/tests/validation.tftest.hcl が見る。
run "guardduty_retiring_account_at_cap" {
  command = plan

  override_data {
    target = data.aws_ssm_parameter.account_ids
    values = { insecure_value = "{\"security\":\"222222222222\",\"log-archive\":\"111111111111\",\"dev\":\"444444444444\",\"stg\":\"555555555555\",\"prd\":\"666666666666\",\"sandbox\":\"777777777777\",\"legacy\":\"888888888888\"}" }
  }

  # identity root の集合は、共有の一覧と管理アカウントから自分の退役の一覧の env を除いたもので、legacy の ID を含む。
  assert {
    condition = local.guardduty_finding_account_ids == toset([
      for e, id in { admin = "999999999999", security = "222222222222", "log-archive" = "111111111111", dev = "444444444444", stg = "555555555555", prd = "666666666666", sandbox = "777777777777", legacy = "888888888888" } : id if !contains(local.guardduty_retired_envs, e)
    ]) && contains(local.guardduty_finding_account_ids, "888888888888") && contains(local.guardduty_finding_account_ids, "222222222222")
    error_message = "identity root の GuardDuty の集合が、共有の一覧と管理アカウントから自分の guardduty_retired_envs を除いたものでないか、workload root だけが外した env の ID か委任管理者の ID を含んでいません。"
  }

  # 同じ一覧から legacy も除いた集合（workload root が引く集合）との差は、legacy の ID だけである。退役の一覧が空なら、
  # identity root の集合は上限の8件で、deployment-identity の validation を通って plan が成功する。
  assert {
    condition = (
      setsubtract(local.guardduty_finding_account_ids, toset([for e, id in local.account_ids : id if !contains(concat(local.guardduty_retired_envs, ["legacy"]), e)])) == toset(["888888888888"]) &&
      length(local.guardduty_finding_account_ids) == 8 - length(local.guardduty_retired_envs)
    )
    error_message = "identity root の集合と、同じ一覧から legacy も除いた集合の差が legacy の ID だけになっていないか、件数が退役の一覧を除いた8件になっていません。"
  }
}

# 払い出しは dev・stg・prd・sandbox の identity root だけが持つ（deployment-identity/ADR-0003 決定1・6・8、state-backend/ADR-0002
# 決定10）。払い出しの boundary と契約の parameter の有無は、env の plan に掛ける Policy（PLAN-CMP-02 と parameter の型の envs）が見る。
run "no_service_provisioning" {
  command = plan

  assert {
    condition = (
      module.deployment_identity.service_role_arns == null && module.deployment_identity.service_handoff == null &&
      module.deployment_identity.service_provisioning_grant == null && module.state_backend.service_bucket_names == null &&
      module.state_backend.service_key_alias_names == null && module.state_backend.service_state_key_arn == null &&
      module.state_backend.service_output_key_arn == null
    )
    error_message = "log-archive の identity root に、払い出しの構成物があります。"
  }
}

# log-archive の ops-migrate の role は、記録の鍵の Key Policy が名指すので、identity root は記録の鍵を引かない（deployment-identity/ADR-0201 決定27）。
run "ops_roles" {
  command = plan

  assert {
    condition = module.deployment_identity.ops_role_arns == {
      plan   = "arn:aws:iam::111111111111:role/tabp-log-archive-ci-ops-plan"
      apply  = "arn:aws:iam::111111111111:role/tabp-log-archive-ci-ops-apply"
      verify = "arn:aws:iam::111111111111:role/tabp-log-archive-ci-ops-verify"
    }
    error_message = "ops-migrate の role の ARN が、tabp-log-archive-ci-ops-{plan,apply,verify} になっていません。"
  }
}
