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

mock_provider "aws" {
  alias = "shared_key"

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

mock_provider "aws" {
  alias = "repository"

  mock_resource "aws_ecr_repository" {
    defaults = { repository_url = "repository-provider.example" }
  }
}

mock_provider "aws" {
  alias = "project_repository"

  mock_resource "aws_ecr_repository" {
    defaults = { repository_url = "project-repository-provider.example" }
  }
}

variables {
  project                   = "tabp"
  env                       = "dev"
  github_oidc_provider_arn  = "arn:aws:iam::123456789012:oidc-provider/token.actions.githubusercontent.com"
  registry_manager_role_arn = "arn:aws:iam::123456789012:role/tabp-dev-ci-apply"
  permissions_boundary_arn  = "arn:aws:iam::123456789012:policy/tabp-dev-ci-boundary-image-registry"
  repository_permissions_boundary_arns = {
    api = "arn:aws:iam::123456789012:policy/tabp-dev-ci-boundary-image-registry-api"
  }
  repositories = {
    api = {
      retained_images = 30
      publisher = {
        owner         = "example"
        owner_id      = "1000001"
        repository    = "go-boilerplate"
        repository_id = "2000001"
        environment   = "dev-publish"
      }
    }
  }
}

run "outputs_shape" {
  command = plan

  assert {
    condition     = keys(output.repositories) == ["api"] && keys(output.repositories["api"]) == ["arn", "url"]
    error_message = "repositories の出力が、論理名ごとの arn と url になっていません。"
  }

  assert {
    condition     = keys(output.publisher_role_arns) == ["api"]
    error_message = "publisher_role_arns の出力のキーが入力の論理名になっていません。"
  }

  assert {
    condition     = output.project_repositories == {} && output.project_publisher_role_arns == {}
    error_message = "project_repositories を省いたときに、project_repositories と project_publisher_role_arns の出力が空になっていません。"
  }
}

run "project_repositories_shape" {
  command = plan

  variables {
    project_repositories = {
      svc = {
        api = {
          retained_images = 30
          publisher = {
            owner         = "example"
            owner_id      = "1000001"
            repository    = "go-boilerplate"
            repository_id = "2000001"
            environment   = "dev-publish"
          }
        }
      }
    }
  }

  assert {
    condition     = keys(output.repositories) == ["api"] && keys(output.publisher_role_arns) == ["api"]
    error_message = "project_repositories を渡すと、project の分の repositories か publisher_role_arns の出力が変わります。"
  }

  assert {
    condition     = keys(output.project_repositories) == ["svc"] && keys(output.project_repositories["svc"]) == ["api"] && keys(output.project_repositories["svc"]["api"]) == ["arn", "url"]
    error_message = "project_repositories の出力が、token と論理名ごとの arn と url になっていません。"
  }

  assert {
    condition     = keys(output.project_publisher_role_arns) == ["svc"] && keys(output.project_publisher_role_arns["svc"]) == ["api"]
    error_message = "project_publisher_role_arns の出力のキーが、入力の token と論理名になっていません。"
  }
}
