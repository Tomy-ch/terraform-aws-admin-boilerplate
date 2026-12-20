# root が組んだ ARN は、同じテストで送り側の output と照らす
# （ADR-0102 決定16 のただし書き）。deployment-identity の入力は identity root（env/dev/identity）と同じ project と env にする。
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
    defaults = { id = "o-abcdefghij", master_account_id = "222222222222" }
  }
  mock_data "aws_ssm_parameter" {
    defaults = { insecure_value = "{\"log-archive\":\"222222222222\",\"dev\":\"111111111111\"}" }
  }
  mock_data "aws_kms_key" {
    defaults = { arn = "arn:aws:kms:ap-northeast-1:222222222222:key/abcdef01-2345-6789-abcd-ef0123456789" }
  }
  mock_data "aws_iam_role" {
    defaults = {
      path = "/aws-service-role/management.chatbot.amazonaws.com/"
      arn  = "arn:aws:iam::111111111111:role/aws-service-role/management.chatbot.amazonaws.com/AWSServiceRoleForAWSChatbot"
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

run "sender" {
  command = plan

  module {
    source = "../../usecases/deployment-identity"
  }

  variables {
    provision_service = true
    service = {
      github           = { owner = "Tomy-ch", owner_id = "182787471", repository = "terraform-aws-service-boilerplate", repository_id = "1494671082" }
      bucket_names     = { state = "tabp-svc-dev-tfstate-111111111111-ap-northeast-1-an", plan = "tabp-svc-dev-tfplan-111111111111-ap-northeast-1-an", apply = "tabp-svc-dev-tfapply-111111111111-ap-northeast-1-an" }
      key_alias_names  = { state = "alias/tabp-svc-dev-tfstate", output = "alias/tabp-svc-dev-tfoutput" }
      contract_version = "3"
      state_keys       = ["service/terraform.tfstate"]
      registry_project = "tasbp"
      # 引継ぎは identity root と同じ論理名にする（deployment-identity/ADR-0003 決定7）。
      transfer = { key_id = "7e7e7e7e-12ab-34cd-56ef-1234567890ab", repositories = ["app"] }
    }
    service_state_key_arn = "arn:aws:kms:ap-northeast-1:111111111111:key/9999abcd-12ab-34cd-56ef-1234567890ab"
    project               = "tabp"
    env                   = "dev"
    github = {
      owner         = "Tomy-ch"
      owner_id      = "182787471"
      repository    = "terraform-aws-boilerplate"
      repository_id = "1370808564"
    }
    state_bucket_arn        = "arn:aws:s3:::tabp-dev-tfstate-111111111111-ap-northeast-1-an"
    state_key_arn           = "arn:aws:kms:ap-northeast-1:111111111111:key/1234abcd-12ab-34cd-56ef-1234567890ab"
    output_key_arn          = "arn:aws:kms:ap-northeast-1:111111111111:key/5678abcd-12ab-34cd-56ef-1234567890ab"
    plan_output_bucket_arn  = "arn:aws:s3:::tabp-dev-tfplan-111111111111-ap-northeast-1-an"
    apply_output_bucket_arn = "arn:aws:s3:::tabp-dev-tfapply-111111111111-ap-northeast-1-an"
    break_glass_arns        = ["arn:aws:iam::111111111111:role/break-glass/tabp-break-glass"]
    # 論理名ごとの boundary は、この root の local.image_registry_repositories と同じ字面から作る。
    image_registry_repositories = ["app"]
  }
}

run "receiver_matches_the_sender" {
  command = plan

  assert {
    condition     = output.ops_notification_permissions_boundary_arn == run.sender.permissions_boundary_arns["ops-notification"]
    error_message = "root が組んだ permissions boundary の ARN が、deployment-identity の permissions_boundary_arns[\"ops-notification\"] と一致しません。"
  }

  assert {
    condition     = output.image_registry_permissions_boundary_arn == run.sender.permissions_boundary_arns["image-registry"]
    error_message = "root が組んだ permissions boundary の ARN が、deployment-identity の permissions_boundary_arns[\"image-registry\"] と一致しません。"
  }

  assert {
    condition     = output.image_registry_permissions_boundary_arns == { for k in local.image_registry_repositories : k => contains(local.image_registry_transferred_repositories, k) ? run.sender.permissions_boundary_arns["image-registry"] : run.sender.permissions_boundary_arns["image-registry-${k}"] }
    error_message = "root が組んだ論理名ごとの permissions boundary の ARN が、引き継ぐ論理名では deployment-identity の permissions_boundary_arns[\"image-registry\"] と、ほかでは permissions_boundary_arns[\"image-registry-<論理名>\"] と一致しません。"
  }

  assert {
    condition     = output.image_registry_manager_role_arn == run.sender.service_role_arns["resource"]
    error_message = "root が組んだ image-registry の鍵の ECR 経由の grant を許す role の ARN が、deployment-identity の service_role_arns[\"resource\"]（サービス基盤の資源の role）と一致しません。"
  }

  assert {
    condition     = output.github_oidc_provider_arn == run.sender.github_oidc_provider_arn
    error_message = "root が組んだ OIDC provider の ARN が、deployment-identity の github_oidc_provider_arn と一致しません。"
  }
}
