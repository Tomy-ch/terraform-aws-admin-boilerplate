output "repositories" {
  description = "論理名ごとの repository の ARN と URL。URL は発火側の push の宛先と Compute のユースケースの image の入力に、ARN は pull の権限の Resource に使う。"
  value       = { for k in keys(var.repositories) : k => module.repository[k].repository }

  # validation が他の変数を参照できるのは Terraform 1.9 からで、下限の 1.7 では precondition に置く。
  precondition {
    condition     = keys(var.repository_permissions_boundary_arns) == keys(var.repositories)
    error_message = "repository_permissions_boundary_arns のキーを、repositories のキー（論理名）と同じ集合にしてください。"
  }
}

output "publisher_role_arns" {
  description = "論理名ごとの、発火側が assume する push の role の ARN。"
  value       = { for k in keys(var.repositories) : k => module.repository[k].publisher_role_arn }

  precondition {
    condition     = keys(var.repository_permissions_boundary_arns) == keys(var.repositories)
    error_message = "repository_permissions_boundary_arns のキーを、repositories のキー（論理名）と同じ集合にしてください。"
  }
}

output "project_repositories" {
  description = "ほかの project の token ごと、論理名ごとの repository の ARN と URL（入力 project_repositories の分）。"
  value       = { for t, rs in var.project_repositories : t => { for k in keys(rs) : k => module.project_repository["${t}/${k}"].repository } }
}

output "project_publisher_role_arns" {
  description = "ほかの project の token ごと、論理名ごとの、発火側が assume する push の role の ARN（入力 project_repositories の分）。"
  value       = { for t, rs in var.project_repositories : t => { for k in keys(rs) : k => module.project_repository["${t}/${k}"].publisher_role_arn } }
}
