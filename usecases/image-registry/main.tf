locals {
  name_prefix = "${var.project}-${var.env}"

  repositories = { for k, v in var.repositories : k => merge(v, { name_prefix = local.name_prefix, name = k }) }
  # ほかの token の分は "<token>/<論理名>" のキーで区別する（論理名は / を含めない）。
  project_repositories = merge([for t, rs in var.project_repositories : { for k, v in rs : "${t}/${k}" => merge(v, { name_prefix = "${t}-${var.env}", name = k }) }]...)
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

# project の repository は aws.repository、ほかの token の repository は aws.project_repository で作る（決定4）。所有の tag の対を
# 足すかは呼び手が別名ごとに決めるので、2つの呼び出しに分ける。
module "repository" {
  source   = "./internal/repository"
  for_each = local.repositories
  providers = {
    aws            = aws
    aws.repository = aws.repository
  }

  name                     = "${each.value.name_prefix}/${each.value.name}"
  publisher_role_name      = "${each.value.name_prefix}-ecr-publish-${each.value.name}"
  kms_key_arn              = module.kms.key_arn
  retained_images          = each.value.retained_images
  publisher                = each.value.publisher
  github_oidc_provider_arn = var.github_oidc_provider_arn
  permissions_boundary_arn = var.permissions_boundary_arn
}

module "project_repository" {
  source   = "./internal/repository"
  for_each = local.project_repositories
  providers = {
    aws            = aws
    aws.repository = aws.project_repository
  }

  name                     = "${each.value.name_prefix}/${each.value.name}"
  publisher_role_name      = "${each.value.name_prefix}-ecr-publish-${each.value.name}"
  kms_key_arn              = module.kms.key_arn
  retained_images          = each.value.retained_images
  publisher                = each.value.publisher
  github_oidc_provider_arn = var.github_oidc_provider_arn
  permissions_boundary_arn = var.permissions_boundary_arn
}
