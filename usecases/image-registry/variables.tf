variable "project" {
  description = "名前の先頭の token。repository・role・鍵の alias の名前に入る。"
  type        = string

  validation {
    condition     = length(var.project) <= 20 && can(regex("^[a-z0-9]+$", var.project))
    error_message = "project は小文字と数字だけの20文字以内にしてください。"
  }

  # repository-wide/ADR-0210 決定5。
  validation {
    condition     = alltrue([for w in module.project_token.cloud_words : contains([false], strcontains(var.project, w))])
    error_message = "project にクラウドの種類の名前（aws・gcp・azure など。一覧は modules/project-token の cloud_words）を含めないでください。"
  }
}

variable "env" {
  description = "このアカウントの環境の役割（dev / stg / prd）。名前の2つ目の token になる。"
  type        = string

  # 管理アカウントにワークロードを置かない（usecases/image-registry/README.md の入力 env）。
  validation {
    condition     = contains(["dev", "stg", "prd"], var.env)
    error_message = "env は dev・stg・prd のどれかにしてください。"
  }
}

variable "repositories" {
  description = "作る repository。キーは論理名で、repository は `<project>-<env>/<論理名>` になる。retained_images はタグ付きのイメージを残す件数、publisher はその repository へ push してよい GitHub のリポジトリ（所有者・名前・変わらない数値の ID）と environment。"
  type = map(object({
    retained_images = number
    publisher = object({
      owner         = string
      owner_id      = string
      repository    = string
      repository_id = string
      environment   = string
    })
  }))
  nullable = false

  validation {
    condition     = length(var.repositories) > 0
    error_message = "repositories に1件以上渡してください。"
  }

  validation {
    condition     = alltrue([for k, _ in var.repositories : length(k) <= 20 && can(regex("^[a-z0-9]+(-[a-z0-9]+)*$", k))])
    error_message = "repositories のキーは小文字・数字・ハイフンだけの20文字以内で、先頭と末尾を小文字か数字にしてください。"
  }
}

variable "project_repositories" {
  description = "共有鍵で暗号化する、ほかの project の token の repository。外のキーは token、内のキーは論理名、値は repositories と同じ形。repository は `<token>-<env>/<論理名>`、push の role は `<token>-<env>-ecr-publish-<論理名>` になる。鍵と alias は project から導く1本で、ここの repository もそれを使う。"
  type = map(map(object({
    retained_images = number
    publisher = object({
      owner         = string
      owner_id      = string
      repository    = string
      repository_id = string
      environment   = string
    })
  })))
  default  = {}
  nullable = false

  validation {
    condition     = alltrue([for t, _ in var.project_repositories : length(t) <= 20 && can(regex("^[a-z0-9]+$", t))])
    error_message = "project_repositories のキー（token）は、project と同じく小文字と数字だけの20文字以内にしてください。"
  }

  # repository-wide/ADR-0210 決定4。
  validation {
    condition     = alltrue([for t, _ in var.project_repositories : alltrue([for w in module.project_token.cloud_words : contains([false], strcontains(t, w))])])
    error_message = "project_repositories のキー（token）にクラウドの種類の名前（aws・gcp・azure など。一覧は modules/project-token の cloud_words）を含めないでください。"
  }

  validation {
    condition     = !contains(keys(var.project_repositories), var.project)
    error_message = "project_repositories のキー（token）に project と同じ値を使わないでください。project の repository は repositories に渡してください。"
  }

  validation {
    condition     = alltrue([for _, rs in var.project_repositories : length(rs) > 0])
    error_message = "project_repositories の token ごとに、repository を1件以上渡してください。"
  }

  validation {
    condition     = alltrue(flatten([for _, rs in var.project_repositories : [for k, _ in rs : length(k) <= 20 && can(regex("^[a-z0-9]+(-[a-z0-9]+)*$", k))]]))
    error_message = "project_repositories の論理名は、repositories と同じく小文字・数字・ハイフンだけの20文字以内で、先頭と末尾を小文字か数字にしてください。"
  }
}

variable "github_oidc_provider_arn" {
  description = "このアカウントの GitHub Actions の OIDC provider の ARN（`deployment-identity` の `github_oidc_provider_arn`）。push の role の信頼条件の Principal になる。"
  type        = string

  validation {
    condition     = can(regex("^arn:aws[a-z-]*:iam::[0-9]{12}:oidc-provider/token\\.actions\\.githubusercontent\\.com$", var.github_oidc_provider_arn))
    error_message = "github_oidc_provider_arn は GitHub Actions の OIDC provider の ARN にしてください。"
  }
}

variable "registry_manager_role_arn" {
  description = "このユースケースを apply する role の ARN（workload root の apply の role）。repository の暗号化の鍵に、ECR 経由の grant の作成をこの role に限って許す。"
  type        = string

  validation {
    condition     = can(regex("^arn:aws[a-z-]*:iam::[0-9]{12}:role/[A-Za-z0-9+=,.@_/-]+$", var.registry_manager_role_arn))
    error_message = "registry_manager_role_arn は IAM role の ARN にしてください。"
  }
}

variable "permissions_boundary_arn" {
  description = "project_repositories の push の role に付ける permissions boundary の customer managed policy の ARN（`deployment-identity` の `permissions_boundary_arns` の `image-registry`。払い出しの token の repository と push の role だけを許す）。このアカウントの policy にする。"
  type        = string
  nullable    = false

  validation {
    condition     = can(regex("^arn:aws[a-z-]*:iam::[0-9]{12}:policy/[A-Za-z0-9+=,.@_/-]+$", var.permissions_boundary_arn))
    error_message = "permissions_boundary_arn は customer managed policy の ARN（arn:<partition>:iam::<account>:policy/<name>）にしてください。AWS managed policy は受けません。"
  }
}

variable "repository_permissions_boundary_arns" {
  description = "repositories の論理名ごとの、push の role に付ける permissions boundary の customer managed policy の ARN（`deployment-identity` の `permissions_boundary_arns` の `image-registry-<論理名>`）。キーは repositories のキーと同じ集合にする。このアカウントの policy にする。"
  type        = map(string)
  nullable    = false

  validation {
    condition     = alltrue([for _, v in var.repository_permissions_boundary_arns : can(regex("^arn:aws[a-z-]*:iam::[0-9]{12}:policy/[A-Za-z0-9+=,.@_/-]+$", v))])
    error_message = "repository_permissions_boundary_arns の値は customer managed policy の ARN（arn:<partition>:iam::<account>:policy/<name>）にしてください。AWS managed policy は受けません。"
  }
}
