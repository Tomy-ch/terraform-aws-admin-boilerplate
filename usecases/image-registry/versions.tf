terraform {
  required_version = ">= 1.7.0, < 2.0.0"

  required_providers {
    aws = {
      source  = "hashicorp/aws"
      version = ">= 6.68.0, < 7.0.0"

      # 共有鍵（鍵・Key Policy・alias）と、project と project_repositories の repository 本体を作る provider
      # （image-registry/ADR-0201 決定4）。
      configuration_aliases = [aws.shared_key, aws.repository, aws.project_repository]
    }
  }
}
