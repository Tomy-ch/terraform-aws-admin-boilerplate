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
  mock_resource "aws_kms_key" {
    defaults = { arn = "arn:aws:kms:ap-northeast-1:123456789012:key/00000000-0000-0000-0000-000000000000" }
  }
  mock_resource "aws_ecr_repository" {
    defaults = { repository_url = "default-provider.example" }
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
  mock_resource "aws_kms_key" {
    defaults = { arn = "arn:aws:kms:ap-northeast-1:123456789012:key/11111111-1111-1111-1111-111111111111" }
  }
  mock_resource "aws_ecr_repository" {
    defaults = { repository_url = "shared-key-provider.example" }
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

run "names_follow_project_env" {
  command = plan

  assert {
    condition     = module.repository["api"].repository.arn == "arn:aws:ecr:ap-northeast-1:123456789012:repository/tabp-dev/api"
    error_message = "repository の名前が <project>-<env>/<論理名> になっていません。"
  }

  assert {
    condition     = output.publisher_role_arns["api"] == "arn:aws:iam::123456789012:role/tabp-dev-ecr-publish-api"
    error_message = "push の role の名前が <project>-<env>-ecr-publish-<論理名> になっていません。"
  }

  assert {
    condition     = module.kms.alias_name == "alias/tabp-dev-ecr"
    error_message = "鍵の alias が alias/<project>-<env>-ecr になっていません。"
  }
}

# role の名前の上限（64 文字）に当たるのは project と論理名の長さの和で、上限の組み合わせでも収まる。
run "longest_names_fit" {
  command = plan

  variables {
    project = "abcdefghijklmnopqrst"
    env     = "sandbox"
    repository_permissions_boundary_arns = {
      abcdefghijklmnopqrst = "arn:aws:iam::123456789012:policy/abcdefghijklmnopqrst-sandbox-ci-boundary-image-registry-abcdefghijklmnopqrst"
    }
    repositories = {
      abcdefghijklmnopqrst = {
        retained_images = 2
        publisher = {
          owner         = "example"
          owner_id      = "1000001"
          repository    = "go-boilerplate"
          repository_id = "2000001"
          environment   = "sandbox-publish"
        }
      }
    }
  }

  assert {
    condition     = length(output.publisher_role_arns["abcdefghijklmnopqrst"]) > 0
    error_message = "上限の長さの project と論理名で plan が通りません。"
  }
}

# 鍵は provider の別名 shared_key だけで作る（image-registry/ADR-0201 決定4）。mock の鍵の ID は provider ごとに違い、shared_key の側は 1 が並ぶ。
run "key_uses_shared_key_provider" {
  # 鍵の ARN は apply で決まる。provider は mock なので、実資源は作らない。
  command = apply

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
    condition     = module.kms.key_arn == "arn:aws:kms:ap-northeast-1:123456789012:key/11111111-1111-1111-1111-111111111111"
    error_message = "鍵が provider の別名 shared_key で作られていません。"
  }

  assert {
    condition     = module.repository["api"].kms_key_arn == module.kms.key_arn && module.project_repository["svc/api"].kms_key_arn == module.kms.key_arn
    error_message = "project の repository とほかの token の repository が、同じ1本の鍵で暗号化されていません。"
  }

  assert {
    condition     = output.repositories["api"].url == "repository-provider.example" && output.project_repositories["svc"]["api"].url == "project-repository-provider.example"
    error_message = "repository 本体が、project の分は aws.repository、ほかの token の分は aws.project_repository で作られていません。"
  }
}

# ほかの project の token の repository は token から名前を導き、鍵と alias は project から導く1本のままにする（決定2・5）。
run "project_repositories_names" {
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
    condition     = output.project_repositories["svc"]["api"].arn == "arn:aws:ecr:ap-northeast-1:123456789012:repository/svc-dev/api"
    error_message = "ほかの project の token の repository の名前が <token>-<env>/<論理名> になっていません。"
  }

  assert {
    condition     = output.project_publisher_role_arns["svc"]["api"] == "arn:aws:iam::123456789012:role/svc-dev-ecr-publish-api"
    error_message = "ほかの project の token の push の role の名前が <token>-<env>-ecr-publish-<論理名> になっていません。"
  }

  assert {
    condition     = output.repositories["api"].arn == "arn:aws:ecr:ap-northeast-1:123456789012:repository/tabp-dev/api" && output.publisher_role_arns["api"] == "arn:aws:iam::123456789012:role/tabp-dev-ecr-publish-api"
    error_message = "project_repositories を渡すと、project の repository か push の role の名前が変わります。"
  }

  assert {
    condition     = module.kms.alias_name == "alias/tabp-dev-ecr"
    error_message = "project_repositories を渡すと、鍵の alias が project から導かれなくなります。"
  }

  assert {
    condition     = toset(keys(module.repository)) == toset(["api"]) && toset(keys(module.project_repository)) == toset(["svc/api"])
    error_message = "repository の instance のキーが、project の分の論理名と、ほかの token の分の <token>/<論理名> になっていません。"
  }
}

run "longest_project_repository_names_fit" {
  command = plan

  variables {
    env = "sandbox"
    project_repositories = {
      abcdefghijklmnopqrst = {
        abcdefghijklmnopqrst = {
          retained_images = 2
          publisher = {
            owner         = "example"
            owner_id      = "1000001"
            repository    = "go-boilerplate"
            repository_id = "2000001"
            environment   = "sandbox-publish"
          }
        }
      }
    }
  }

  assert {
    condition     = output.project_publisher_role_arns["abcdefghijklmnopqrst"]["abcdefghijklmnopqrst"] == "arn:aws:iam::123456789012:role/abcdefghijklmnopqrst-sandbox-ecr-publish-abcdefghijklmnopqrst"
    error_message = "上限の長さの token と論理名で、push の role の名前が <token>-<env>-ecr-publish-<論理名> になっていません。"
  }
}
