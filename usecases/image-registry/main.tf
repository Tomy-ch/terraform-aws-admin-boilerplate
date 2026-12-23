locals {
  name_prefix = "${var.project}-${var.env}"

  # boundary の無い論理名は作らない。過不足は output の precondition が落とす。
  repositories = {
    for k, v in var.repositories : k => merge(v, { name_prefix = local.name_prefix, name = k, permissions_boundary_arn = var.repository_permissions_boundary_arns[k] })
    if contains(keys(var.repository_permissions_boundary_arns), k)
  }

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

# 呼び手が別名ごとに所有の tag の対を付け分けられるよう、module の呼び出しを分ける（image-registry/ADR-0201 決定4）。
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
  permissions_boundary_arn = each.value.permissions_boundary_arn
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

# repository-wide/ADR-0210 決定2。
module "project_token" {
  source = "../../modules/project-token"
}
