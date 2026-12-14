terraform {
  required_version = ">= 1.7.0, < 2.0.0"

  required_providers {
    aws = {
      source  = "hashicorp/aws"
      version = ">= 6.68.0, < 7.0.0"

      # repository 本体だけを作る provider。呼び手が所有の tag の対を既定の tag に足すことがある（image-registry/ADR-0201 決定4）。
      configuration_aliases = [aws.repository]
    }
  }
}
