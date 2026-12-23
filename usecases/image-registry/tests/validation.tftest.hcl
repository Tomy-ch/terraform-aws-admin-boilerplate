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

run "rejects_admin_env" {
  command = plan

  variables {
    env = "admin"
  }

  expect_failures = [var.env]
}

run "rejects_sandbox_env" {
  command = plan

  variables {
    env = "sandbox"
  }

  expect_failures = [var.env]
}

run "rejects_uppercase_project" {
  command = plan

  variables {
    project = "Tabp"
  }

  expect_failures = [var.project]
}

run "rejects_project_with_cloud_word" {
  command = plan

  variables {
    project = "tabpaws"
  }

  expect_failures = [var.project]
}

run "rejects_empty_repositories" {
  command = plan

  variables {
    repositories                         = {}
    repository_permissions_boundary_arns = {}
  }

  expect_failures = [var.repositories]
}

run "rejects_repository_key_with_slash" {
  command = plan

  variables {
    repository_permissions_boundary_arns = {
      "a/b" = "arn:aws:iam::123456789012:policy/tabp-dev-ci-boundary-image-registry-a"
    }
    repositories = {
      "a/b" = {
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

  expect_failures = [var.repositories]
}

run "rejects_provider_of_other_issuer" {
  command = plan

  variables {
    github_oidc_provider_arn = "arn:aws:iam::123456789012:oidc-provider/example.com"
  }

  expect_failures = [var.github_oidc_provider_arn]
}

run "rejects_manager_user_arn" {
  command = plan

  variables {
    registry_manager_role_arn = "arn:aws:iam::123456789012:user/admin"
  }

  expect_failures = [var.registry_manager_role_arn]
}

run "rejects_aws_managed_boundary" {
  command = plan

  variables {
    permissions_boundary_arn = "arn:aws:iam::aws:policy/ReadOnlyAccess"
  }

  expect_failures = [var.permissions_boundary_arn]
}

run "rejects_role_arn_as_boundary" {
  command = plan

  variables {
    permissions_boundary_arn = "arn:aws:iam::123456789012:role/tabp-dev-ci-apply"
  }

  expect_failures = [var.permissions_boundary_arn]
}

run "rejects_aws_managed_repository_boundary" {
  command = plan

  variables {
    repository_permissions_boundary_arns = {
      api = "arn:aws:iam::aws:policy/ReadOnlyAccess"
    }
  }

  expect_failures = [var.repository_permissions_boundary_arns]
}

run "rejects_role_arn_as_repository_boundary" {
  command = plan

  variables {
    repository_permissions_boundary_arns = {
      api = "arn:aws:iam::123456789012:role/tabp-dev-ci-apply"
    }
  }

  expect_failures = [var.repository_permissions_boundary_arns]
}

# 論理名の boundary の過不足は、repositories を読む2つの output の precondition が落とす。
run "rejects_repository_boundary_missing_name" {
  command = plan

  variables {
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
      web = {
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

  expect_failures = [output.repositories, output.publisher_role_arns]
}

run "rejects_repository_boundary_extra_name" {
  command = plan

  variables {
    repository_permissions_boundary_arns = {
      api = "arn:aws:iam::123456789012:policy/tabp-dev-ci-boundary-image-registry-api"
      web = "arn:aws:iam::123456789012:policy/tabp-dev-ci-boundary-image-registry-web"
    }
  }

  expect_failures = [output.repositories, output.publisher_role_arns]
}

run "rejects_project_repositories_uppercase_token" {
  command = plan

  variables {
    project_repositories = {
      Svc = {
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

  expect_failures = [var.project_repositories]
}

run "accepts_project_repositories_token_of_20" {
  command = plan

  variables {
    project_repositories = {
      abcdefghijklmnopqrst = {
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

}

run "rejects_project_repositories_token_of_21" {
  command = plan

  variables {
    project_repositories = {
      abcdefghijklmnopqrstu = {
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

  expect_failures = [var.project_repositories]
}

run "rejects_project_repositories_cloud_word" {
  command = plan

  variables {
    project_repositories = {
      acmeaws = {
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

  expect_failures = [var.project_repositories]
}

run "rejects_project_repositories_token_equal_to_project" {
  command = plan

  variables {
    project_repositories = {
      tabp = {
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

  expect_failures = [var.project_repositories]
}

run "rejects_project_repositories_empty_token" {
  command = plan

  variables {
    project_repositories = {
      svc = {}
    }
  }

  expect_failures = [var.project_repositories]
}

run "rejects_project_repositories_name_with_slash" {
  command = plan

  variables {
    project_repositories = {
      svc = {
        "a/b" = {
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

  expect_failures = [var.project_repositories]
}

run "rejects_project_repositories_name_of_21" {
  command = plan

  variables {
    project_repositories = {
      svc = {
        abcdefghijklmnopqrstu = {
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

  expect_failures = [var.project_repositories]
}
