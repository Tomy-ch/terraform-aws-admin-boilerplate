terraform {
  required_version = ">= 1.15.0, < 2.0.0"

  required_providers {
    aws = {
      source  = "hashicorp/aws"
      version = ">= 6.68.0, < 7.0.0"

      # permission set だけを作る provider。所有の tag を既定の tag に持つ（organization-baseline/ADR-0204 決定1）。
      configuration_aliases = [aws.permission_set_owner]
    }
  }
}
