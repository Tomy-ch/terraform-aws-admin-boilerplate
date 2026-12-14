provider "aws" {
  region = "ap-northeast-1"
}

# IAM Identity Center の permission set だけを作る provider。所有の tag は deployment-identity が決めて払い出す
# （deployment-identity/ADR-0201 決定3、organization-baseline/ADR-0204 決定1）。
provider "aws" {
  alias  = "permission_set_owner"
  region = "ap-northeast-1"

  default_tags {
    tags = { (module.deployment_identity.identity_center_owner_tag.key) = module.deployment_identity.identity_center_owner_tag.value }
  }
}
