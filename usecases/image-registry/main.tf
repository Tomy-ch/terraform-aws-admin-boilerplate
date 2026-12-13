locals {
  name_prefix = "${var.project}-${var.env}"

  # project の分は論理名を、ほかの project の token の分は "<token>/<論理名>" をキーにする。キーに / を含むのは後者だけである。
  repositories = merge(
    { for k, v in var.repositories : k => merge(v, { name_prefix = local.name_prefix, name = k }) },
    merge([for t, rs in var.project_repositories : { for k, v in rs : "${t}/${k}" => merge(v, { name_prefix = "${t}-${var.env}", name = k }) }]...),
  )
}

module "kms" {
  source = "../../modules/kms"
  providers = {
    aws = aws.shared_key
  }

  name = "${local.name_prefix}-ecr"
  users = {
    roles = [{ arn = var.registry_manager_role_arn, via = "ecr", access = "grant" }]
  }
}

module "repository" {
  source   = "./internal/repository"
  for_each = local.repositories

  name                     = "${each.value.name_prefix}/${each.value.name}"
  publisher_role_name      = "${each.value.name_prefix}-ecr-publish-${each.value.name}"
  kms_key_arn              = module.kms.key_arn
  retained_images          = each.value.retained_images
  publisher                = each.value.publisher
  github_oidc_provider_arn = var.github_oidc_provider_arn
  permissions_boundary_arn = var.permissions_boundary_arn
}
