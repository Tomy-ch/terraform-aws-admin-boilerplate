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
  mock_resource "aws_ecr_repository" {
    defaults = { repository_url = "default-provider.example", registry_id = "111111111111" }
  }
  mock_resource "aws_ecr_lifecycle_policy" {
    defaults = { registry_id = "111111111111" }
  }
  mock_resource "aws_ecr_repository_policy" {
    defaults = { registry_id = "111111111111" }
  }
  mock_resource "aws_iam_role" {
    defaults = { unique_id = "AROADEFAULTPROVIDER" }
  }
  mock_resource "aws_iam_role_policy" {
    defaults = { id = "default-provider:publish" }
  }
}

mock_provider "aws" {
  alias = "repository"

  mock_resource "aws_ecr_repository" {
    defaults = { repository_url = "repository-provider.example", registry_id = "222222222222" }
  }
  mock_resource "aws_ecr_lifecycle_policy" {
    defaults = { registry_id = "222222222222" }
  }
  mock_resource "aws_ecr_repository_policy" {
    defaults = { registry_id = "222222222222" }
  }
  mock_resource "aws_iam_role" {
    defaults = { unique_id = "AROAREPOSITORYPROVIDER" }
  }
  mock_resource "aws_iam_role_policy" {
    defaults = { id = "repository-provider:publish" }
  }
}

variables {
  name                     = "tabp-dev/api"
  publisher_role_name      = "tabp-dev-ecr-publish-api"
  kms_key_arn              = "arn:aws:kms:ap-northeast-1:123456789012:key/1234abcd-12ab-34cd-56ef-1234567890ab"
  retained_images          = 30
  github_oidc_provider_arn = "arn:aws:iam::123456789012:oidc-provider/token.actions.githubusercontent.com"
  permissions_boundary_arn = "arn:aws:iam::123456789012:policy/tabp-dev-ci-boundary-image-registry"
  publisher = {
    owner         = "example"
    owner_id      = "1000001"
    repository    = "go-boilerplate"
    repository_id = "2000001"
    environment   = "dev-publish"
  }
}

run "lifecycle_keeps_retained_tagged_images" {
  command = plan

  assert {
    condition = jsondecode(aws_ecr_lifecycle_policy.this.policy) == {
      rules = [{
        rulePriority = 1
        description  = "keep the newest tagged images"
        selection = {
          tagStatus      = "tagged"
          tagPatternList = ["*"]
          countType      = "imageCountMoreThan"
          countNumber    = 30
        }
        action = { type = "expire" }
      }]
    }
    error_message = "lifecycle の規則が、タグ付きのイメージを retained_images 件残す1つの規則になっていません。"
  }
}

run "repository_policy_names_this_repository_and_publisher" {
  command = plan

  assert {
    condition = jsondecode(aws_ecr_repository_policy.this.policy) == {
      Version = "2012-10-17"
      Statement = [
        {
          Sid       = "DenyWriteExceptPublisher"
          Effect    = "Deny"
          Principal = { AWS = "arn:aws:iam::123456789012:root" }
          Action    = ["ecr:CompleteLayerUpload", "ecr:InitiateLayerUpload", "ecr:PutImage", "ecr:UploadLayerPart"]
          Condition = { ArnNotEquals = { "aws:PrincipalArn" = "arn:aws:iam::123456789012:role/tabp-dev-ecr-publish-api" } }
        },
        {
          Sid       = "DenyImageDeletion"
          Effect    = "Deny"
          Principal = { AWS = "arn:aws:iam::123456789012:root" }
          Action    = "ecr:BatchDeleteImage"
        },
      ]
    }
    error_message = "repository policy が、Resource を持たない2つの Deny で、push の role の ARN を名指していません。"
  }
}

run "publisher_trust_is_immutable_environment_sub" {
  command = plan

  assert {
    condition = jsondecode(aws_iam_role.publisher.assume_role_policy).Statement[0].Condition.StringEquals == {
      "token.actions.githubusercontent.com:aud"                 = "sts.amazonaws.com"
      "token.actions.githubusercontent.com:sub"                 = "repo:example@1000001/go-boilerplate@2000001:environment:dev-publish"
      "token.actions.githubusercontent.com:repository_id"       = "2000001"
      "token.actions.githubusercontent.com:repository_owner_id" = "1000001"
    }
    error_message = "push の role の信頼条件が、入力の publisher の immutable 形式の sub と ID になっていません。"
  }

  assert {
    condition     = jsondecode(aws_iam_role.publisher.assume_role_policy).Statement[0].Principal == { Federated = var.github_oidc_provider_arn }
    error_message = "push の role の信頼条件の Principal が入力の OIDC provider ではありません。"
  }
}

run "publisher_has_permissions_boundary" {
  command = plan

  variables {
    permissions_boundary_arn = "arn:aws:iam::123456789012:policy/tabp-dev-ci-boundary-other"
  }

  assert {
    condition     = aws_iam_role.publisher.permissions_boundary == "arn:aws:iam::123456789012:policy/tabp-dev-ci-boundary-other"
    error_message = "push の role に、入力の permissions boundary が付いていません。"
  }
}

run "publisher_policy_targets_this_repository" {
  command = plan

  assert {
    condition     = jsondecode(aws_iam_role_policy.publisher.policy).Statement[0].Resource == "arn:aws:ecr:ap-northeast-1:123456789012:repository/tabp-dev/api"
    error_message = "push の role の Publish の文の Resource が、この repository の ARN ではありません。"
  }
}

run "lifecycle_follows_retained_images" {
  command = plan

  variables {
    retained_images = 2
  }

  assert {
    condition     = jsondecode(aws_ecr_lifecycle_policy.this.policy).rules[0].selection.countNumber == 2
    error_message = "lifecycle の countNumber が retained_images に従っていません。"
  }
}

# repository 本体だけを別名 aws.repository で作り、lifecycle・policy と push の role は通常の provider で作る
# （image-registry/ADR-0201 決定4）。mock の値は provider ごとに違う。
run "provider_assignment" {
  command = apply

  assert {
    condition     = aws_ecr_repository.this.repository_url == "repository-provider.example"
    error_message = "repository 本体が別名 aws.repository で作られていません。"
  }

  assert {
    condition = (
      aws_ecr_lifecycle_policy.this.registry_id == "111111111111" &&
      aws_ecr_repository_policy.this.registry_id == "111111111111" &&
      aws_iam_role.publisher.unique_id == "AROADEFAULTPROVIDER" &&
      aws_iam_role_policy.publisher.id == "default-provider:publish"
    )
    error_message = "repository の lifecycle・policy か push の role とその inline policy が、通常の provider で作られていません。"
  }

  # 排他の2つの resource は computed な値を持たず、mock の値で provider を見分けられないので、別名を使う定義が repository 本体の1つ
  # だけであることを構成の本文で見る。
  assert {
    condition     = length(aws_iam_role_policies_exclusive.publisher.policy_names) == 1 && length(regexall("provider\\s*=", join("\n", [for f in fileset(".", "*.tf") : file(f)]))) == 1 && length(regexall("resource \"aws_ecr_repository\" \"this\" \\{\\s*provider\\s*=\\s*aws\\.repository", join("\n", [for f in fileset(".", "*.tf") : file(f)]))) == 1
    error_message = "この module で provider を名指す定義が、aws.repository を使う repository 本体の1つだけではありません。"
  }
}
