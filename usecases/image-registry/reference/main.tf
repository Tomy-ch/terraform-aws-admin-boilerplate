provider "aws" {
  region = "ap-northeast-1"
}

data "aws_caller_identity" "current" {}

data "aws_partition" "current" {}

# 渡す ARN は、deployment-identity の公開の名前の規則に合わせる（ADR-0102 決定16）。
locals {
  account_arn = "arn:${data.aws_partition.current.partition}:iam::${data.aws_caller_identity.current.account_id}"
}

module "image_registry" {
  source = "../"
  # 所有の tag を払い出された受け側は、shared_key に、所有の tag の対を既定の tag に足した provider を渡す（image-registry/ADR-0201 決定4）。
  providers = {
    aws            = aws
    aws.shared_key = aws
  }

  project                   = "tabp"
  env                       = "dev"
  github_oidc_provider_arn  = "${local.account_arn}:oidc-provider/token.actions.githubusercontent.com"
  registry_manager_role_arn = "${local.account_arn}:role/tabp-dev-ci-apply"
  permissions_boundary_arn  = "${local.account_arn}:policy/tabp-dev-ci-boundary-image-registry"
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
  project_repositories = {
    svc = {
      api = {
        retained_images = 30
        publisher = {
          owner         = "example"
          owner_id      = "1000001"
          repository    = "service-boilerplate"
          repository_id = "2000002"
          environment   = "dev-publish"
        }
      }
    }
  }
}
