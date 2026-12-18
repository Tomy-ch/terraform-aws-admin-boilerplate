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
  mock_data "aws_ssm_parameter" {
    defaults = { insecure_value = "{\"log-archive\":\"222222222222\",\"sandbox\":\"111111111111\"}" }
  }
  mock_data "aws_kms_alias" {
    defaults = { target_key_id = "1234abcd-12ab-34cd-56ef-1234567890ab" }
  }
  # 段2 の記録の鍵の読み（deployment-identity の postcondition）を通すため、log-archive のアカウントの有効な鍵にする。
  mock_data "aws_kms_key" {
    defaults = { arn = "arn:aws:kms:ap-northeast-1:222222222222:key/abcdef01-2345-6789-abcd-ef0123456789", aws_account_id = "222222222222", enabled = true, key_state = "Enabled" }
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
  values          = { arn = "arn:aws:iam::111111111111:role/tabp-sandbox-ci-plan" }
}

override_resource {
  target          = module.deployment_identity.module.github_oidc.aws_iam_role.apply_identity
  override_during = plan
  values          = { arn = "arn:aws:iam::111111111111:role/tabp-sandbox-ci-apply-identity" }
}

override_resource {
  target = module.state_backend.module.s3.aws_s3_bucket.this
  values = { arn = "arn:aws:s3:::tabp-sandbox-tfstate-111111111111-ap-northeast-1-an" }
}

override_resource {
  target = module.state_backend.module.plan_output.aws_s3_bucket.this
  values = { arn = "arn:aws:s3:::tabp-sandbox-tfplan-111111111111-ap-northeast-1-an" }
}

override_resource {
  target = module.state_backend.module.apply_output.aws_s3_bucket.this
  values = { arn = "arn:aws:s3:::tabp-sandbox-tfapply-111111111111-ap-northeast-1-an" }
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
  target = module.deployment_identity.module.github_oidc.aws_iam_role_policy_attachments_exclusive.this
}

override_resource {
  target = module.deployment_identity.module.service_linked_roles.aws_iam_service_linked_role.chatbot
}

run "bucket_names" {
  command = plan

  assert {
    condition = local.bucket_names == {
      s3           = "tabp-sandbox-tfstate-111111111111-ap-northeast-1-an"
      plan_output  = "tabp-sandbox-tfplan-111111111111-ap-northeast-1-an"
      apply_output = "tabp-sandbox-tfapply-111111111111-ap-northeast-1-an"
    }
    error_message = "取り込む3つの Bucket の名前が、usecase の命名と一致しません。"
  }

  assert {
    condition     = module.state_backend.state_key_alias_name == "alias/tabp-sandbox-tfstate"
    error_message = "state の鍵の alias が alias/tabp-sandbox-tfstate になっていません。"
  }
}

run "iam_import_ids" {
  command = plan

  assert {
    condition = local.role_names == {
      plan            = "tabp-sandbox-ci-plan"
      apply           = "tabp-sandbox-ci-apply"
      apply_identity  = "tabp-sandbox-ci-apply-identity"
      unlock_identity = "tabp-sandbox-ci-unlock-identity"
      unlock          = "tabp-sandbox-ci-unlock"
    }
    error_message = "取り込む role の名前が、deployment-identity の命名と一致しません。"
  }

  # 名前の IAM role（apply_identity を除く4つ）を取り込む for_each の鍵。
  assert {
    condition     = keys(local.ci_role_names) == ["apply", "plan", "unlock", "unlock_identity"]
    error_message = "for_each で取り込む role が、apply_identity を除く4つになっていません。"
  }

  assert {
    condition = local.attachments == {
      manage               = "tabp-sandbox-ci-apply-identity/arn:aws:iam::111111111111:policy/tabp-sandbox-ci-apply-identity-manage"
      workload             = "tabp-sandbox-ci-apply/arn:aws:iam::111111111111:policy/tabp-sandbox-ci-apply-workload"
      workload_read        = "tabp-sandbox-ci-apply/arn:aws:iam::111111111111:policy/tabp-sandbox-ci-apply-workload-read"
      workload_2           = "tabp-sandbox-ci-apply/arn:aws:iam::111111111111:policy/tabp-sandbox-ci-apply-workload-2"
      workload_read_2      = "tabp-sandbox-ci-apply/arn:aws:iam::111111111111:policy/tabp-sandbox-ci-apply-workload-read-2"
      workload_3           = "tabp-sandbox-ci-apply/arn:aws:iam::111111111111:policy/tabp-sandbox-ci-apply-workload-3"
      plan_workload_read   = "tabp-sandbox-ci-plan/arn:aws:iam::111111111111:policy/tabp-sandbox-ci-apply-workload-read"
      plan_workload_read_2 = "tabp-sandbox-ci-plan/arn:aws:iam::111111111111:policy/tabp-sandbox-ci-apply-workload-read-2"
    }
    error_message = "取り込む attachment の ID（role の名前と policy の ARN）が、deployment-identity の付け方と一致しません。"
  }

  assert {
    condition = local.boundary_policy_arns == {
      "ops-notification" = "arn:aws:iam::111111111111:policy/tabp-sandbox-ci-boundary-ops-notification"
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
    condition     = data.aws_kms_alias.state.name == "alias/tabp-sandbox-tfstate" && data.aws_kms_alias.state.target_key_id == "1234abcd-12ab-34cd-56ef-1234567890ab"
    error_message = "鍵の ID を、state の鍵の alias の data source から取っていません。"
  }
}

run "output_key_id_from_alias" {
  command = plan

  assert {
    condition     = data.aws_kms_alias.output.name == "alias/tabp-sandbox-tfoutput" && data.aws_kms_alias.output.target_key_id == "5678abcd-12ab-34cd-56ef-1234567890ab"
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

# 払い出しは dev・stg・prd・sandbox の identity root だけが持つ（deployment-identity/ADR-0003 決定1・6・8・9、state-backend/ADR-0002
# 決定10）。role と鍵の ARN が plan で未確定でも、role の組と名前は provision_service と入力だけで決まる。払い出しの boundary と
# 契約の parameter の有無は、env の plan に掛ける Policy（PLAN-CMP-02 と parameter の型の envs）が見る。
run "service_provisioning_counts" {
  command = plan

  assert {
    condition = (
      jsonencode(sort(keys(module.deployment_identity.service_role_arns))) == jsonencode(["backend", "plan", "resource", "unlock"]) &&
      jsonencode(module.state_backend.service_bucket_names) == jsonencode({ state = "tabp-svc-sandbox-tfstate-111111111111-ap-northeast-1-an", plan = "tabp-svc-sandbox-tfplan-111111111111-ap-northeast-1-an", apply = "tabp-svc-sandbox-tfapply-111111111111-ap-northeast-1-an" }) &&
      jsonencode(module.state_backend.service_key_alias_names) == jsonencode({ state = "alias/tabp-svc-sandbox-tfstate", output = "alias/tabp-svc-sandbox-tfoutput" })
    )
    error_message = "sandbox の identity root に、払い出しの4つの role か、払い出しの Bucket と鍵の alias の名前がありません。"
  }
}

# 引き渡しの値（契約の parameter と共通の5項目。repository-wide/ADR-0605 決定7・8）と付与の識別子。role と鍵の ARN を既知にして読む。
run "service_handoff_value" {
  command = plan

  override_resource {
    target          = module.deployment_identity.module.github_oidc.aws_iam_role.service["plan"]
    override_during = plan
    values          = { arn = "arn:aws:iam::111111111111:role/tabp-sandbox-ci-service-plan" }
  }

  override_resource {
    target          = module.deployment_identity.module.github_oidc.aws_iam_role.service["backend"]
    override_during = plan
    values          = { arn = "arn:aws:iam::111111111111:role/tabp-sandbox-ci-service-backend" }
  }

  override_resource {
    target          = module.deployment_identity.module.github_oidc.aws_iam_role.service["resource"]
    override_during = plan
    values          = { arn = "arn:aws:iam::111111111111:role/tabp-sandbox-ci-service-resource" }
  }

  override_resource {
    target          = module.deployment_identity.module.github_oidc.aws_iam_role.service["unlock"]
    override_during = plan
    values          = { arn = "arn:aws:iam::111111111111:role/tabp-sandbox-ci-service-unlock" }
  }

  override_resource {
    target          = module.state_backend.module.service_backend[0].aws_kms_key.state
    override_during = plan
    values          = { arn = "arn:aws:kms:ap-northeast-1:111111111111:key/9999abcd-12ab-34cd-56ef-1234567890ab" }
  }

  override_resource {
    target          = module.deployment_identity.module.github_oidc.aws_iam_role_policy_attachment.service_manage[0]
    override_during = plan
    values          = { id = "tabp-sandbox-ci-apply-identity-20261214000000000000000001" }
  }

  assert {
    condition = jsonencode(module.deployment_identity.service_handoff) == jsonencode({
      account_id       = "111111111111"
      role_arns        = { for r in ["plan", "backend", "resource", "unlock"] : r => "arn:aws:iam::111111111111:role/tabp-sandbox-ci-service-${r}" }
      state_bucket     = "tabp-svc-sandbox-tfstate-111111111111-ap-northeast-1-an"
      state_key_arn    = "arn:aws:kms:ap-northeast-1:111111111111:key/9999abcd-12ab-34cd-56ef-1234567890ab"
      contract_version = "2"
    })
    error_message = "sandbox の引き渡しの値が期待と違います。"
  }

  assert {
    condition     = module.deployment_identity.service_provisioning_grant == "tabp-sandbox-ci-apply-identity-20261214000000000000000001" && module.state_backend.service_state_key_arn == module.deployment_identity.service_handoff.state_key_arn
    error_message = "sandbox の付与の識別子か、state-backend と deployment-identity の state の鍵の ARN が期待と違います。"
  }
}

# image-registry の論理名は workload root と同じ字面の local から渡す（deployment-identity/ADR-0201 決定13）。字面の一致（RT301）と、
# local をそのまま module の引数に渡すこと（RT302）を見る宣言が、この root を名指していることを見る。
run "image_registry_repositories_declared" {
  command = plan

  assert {
    condition = (
      local.image_registry_repositories != null &&
      anytrue([for g in jsondecode(file("../../../conftest/hcl/root/decl.json")).root_decl.shared_locals : contains(g.dirs, "env/sandbox") && contains(g.dirs, "env/sandbox/identity") && try(g.names.image_registry_repositories, "") == "name_list"]) &&
      anytrue([for g in jsondecode(file("../../../conftest/hcl/root/decl.json")).root_decl.local_arguments : contains(g.dirs, "env/sandbox/identity") && g.module == "deployment_identity" && g.argument == "image_registry_repositories" && g.local == "image_registry_repositories"])
    )
    error_message = "conftest/hcl/root/decl.json が、sandbox の2つの root の image_registry_repositories（name_list）と、identity root の deployment_identity への受け渡しを名指していません。"
  }
}

# ops-migrate の3つの role（deployment-identity/ADR-0201 決定27）。段の local と登録簿の一致は scripts/lib/cientry の
# TestCheckOpsStage が、記録の鍵の読みと検査は deployment-identity のテストが、段の両方の値で見る。
run "ops_roles" {
  command = plan

  assert {
    condition = module.deployment_identity.ops_role_arns == {
      plan   = "arn:aws:iam::111111111111:role/tabp-sandbox-ci-ops-plan"
      apply  = "arn:aws:iam::111111111111:role/tabp-sandbox-ci-ops-apply"
      verify = "arn:aws:iam::111111111111:role/tabp-sandbox-ci-ops-verify"
    }
    error_message = "ops-migrate の role の ARN が、tabp-sandbox-ci-ops-{plan,apply,verify} になっていません。"
  }
}
