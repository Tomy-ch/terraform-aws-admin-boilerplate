# 名前の規則から組む3つの ARN の送り側との照合は boundary_match.tftest.hcl、実 plan での主体の照合は plan.image_registry が持つ。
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

run "wires_image_registry" {
  command = plan

  # identity root は同じ字面の local から apply の role の権限を組む（conftest/hcl/root の RT301）。repository のキーがこの local
  # と同じ集合であることを見る（deployment-identity/ADR-0201 決定13）。
  assert {
    condition     = toset(keys(module.image_registry.repositories)) == toset(local.image_registry_repositories)
    error_message = "image-registry の repository のキーが、local.image_registry_repositories と同じ集合になっていません。"
  }

  assert {
    condition     = keys(module.image_registry.repositories) == ["app"] && module.image_registry.repositories["app"].arn == "arn:aws:ecr:ap-northeast-1:111111111111:repository/tabp-dev/app"
    error_message = "image-registry の repository が tabp-dev/app の1つになっていません。"
  }

  assert {
    condition     = module.image_registry.publisher_role_arns == { app = "arn:aws:iam::111111111111:role/tabp-dev-ecr-publish-app" }
    error_message = "image-registry の push の role が tabp-dev-ecr-publish-app の1つになっていません。"
  }

  assert {
    condition     = output.image_registry_permissions_boundary_arns == { app = "arn:aws:iam::111111111111:policy/tabp-dev-ci-boundary-image-registry" }
    error_message = "引き継ぐ論理名 app の push の role の permissions boundary が、共有の tabp-dev-ci-boundary-image-registry になっていません。"
  }

  assert {
    condition     = output.image_registry_permissions_boundary_arn == "arn:aws:iam::111111111111:policy/tabp-dev-ci-boundary-image-registry"
    error_message = "image-registry の permissions_boundary_arn に渡す boundary が tabp-dev-ci-boundary-image-registry になっていません。"
  }

  # app は引き継ぐ論理名なので、鍵の ECR 経由の grant はサービス基盤の資源の role に許す（deployment-identity/ADR-0003 決定7）。
  assert {
    condition     = output.image_registry_manager_role_arn == "arn:aws:iam::111111111111:role/tabp-dev-ci-service-resource"
    error_message = "image-registry の鍵の ECR 経由の grant を許す role が、サービス基盤の資源の role tabp-dev-ci-service-resource になっていません。"
  }
}

run "forwards_image_registry_outputs" {
  command = plan

  override_module {
    target = module.image_registry
    outputs = {
      repositories = {
        app   = { arn = "arn:aws:ecr:ap-northeast-1:999999999999:repository/forwarded", url = "999999999999.dkr.ecr.ap-northeast-1.amazonaws.com/forwarded" }
        other = { arn = "arn:aws:ecr:ap-northeast-1:999999999999:repository/other", url = "999999999999.dkr.ecr.ap-northeast-1.amazonaws.com/other" }
      }
      publisher_role_arns = { app = "arn:aws:iam::999999999999:role/forwarded", other = "arn:aws:iam::999999999999:role/other" }
    }
  }

  assert {
    condition = jsonencode(output.image_registry_repositories) == jsonencode({
      app   = { arn = "arn:aws:ecr:ap-northeast-1:999999999999:repository/forwarded", url = "999999999999.dkr.ecr.ap-northeast-1.amazonaws.com/forwarded" }
      other = { arn = "arn:aws:ecr:ap-northeast-1:999999999999:repository/other", url = "999999999999.dkr.ecr.ap-northeast-1.amazonaws.com/other" }
    })
    error_message = "image_registry_repositories が module の repositories をそのまま渡していません。"
  }

  assert {
    condition     = jsonencode(output.image_registry_publisher_role_arns) == jsonencode({ app = "arn:aws:iam::999999999999:role/forwarded", other = "arn:aws:iam::999999999999:role/other" })
    error_message = "image_registry_publisher_role_arns が module の publisher_role_arns をそのまま渡していません。"
  }
}
