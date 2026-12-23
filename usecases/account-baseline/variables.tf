variable "project" {
  description = "AWS 資源の名前の先頭に置くプロジェクトの token。Access Analyzer の analyzer は `<project>-<env>-external`、Config の recorder と delivery channel は `<project>-<env>` になる。"
  type        = string
  nullable    = false

  # ハイフンを許すと `<project>-<env>` の境目を名前から読めなくなる。analyzer の名前は英字で始まらなければならない。
  validation {
    condition     = can(regex("^[a-z][a-z0-9]*$", var.project))
    error_message = "project は英小文字で始まる、英小文字と数字だけの文字列にしてください。"
  }

  # 最も長い名前 `<project>-log-archive-external`（project と21文字）を、analyzer の名前の上限の255文字に収める。
  validation {
    condition     = length(var.project) <= 234
    error_message = "project は234文字以内にしてください。"
  }

  # repository-wide/ADR-0210 決定5。
  validation {
    condition     = alltrue([for w in module.project_token.cloud_words : contains([false], strcontains(var.project, w))])
    error_message = "project にクラウドの種類の名前（aws・gcp・azure など。一覧は modules/project-token の cloud_words）を含めないでください。"
  }
}

variable "env" {
  description = "account-baseline を置くアカウントの env の token。管理アカウントは `admin`。`admin` では IAM の password policy を置かない。"
  type        = string
  nullable    = false

  validation {
    condition     = contains(["admin", "security", "log-archive", "dev", "stg", "prd"], var.env)
    error_message = "env は admin / security / log-archive / dev / stg / prd のいずれかにしてください。"
  }
}

variable "config_delivery" {
  description = "AWS Config の配信先。ログ保管のアカウントの audit-evidence の Config の受けの Bucket の名前（`config_bucket_name`）と、証跡の鍵の ARN。"
  type = object({
    bucket_name = string
    kms_key_arn = string
  })

  # nullable = false の拒否は terraform test の expect_failures で名指せないので、null を validation で落とす。
  validation {
    condition     = var.config_delivery != null
    error_message = "config_delivery は null にできません。"
  }

  validation {
    condition     = var.config_delivery == null || can(regex("^[a-z0-9][a-z0-9.-]{1,61}[a-z0-9]$", var.config_delivery.bucket_name))
    error_message = "config_delivery.bucket_name は S3 の Bucket の名前にしてください。"
  }

  validation {
    condition     = var.config_delivery == null || can(regex("^arn:aws[a-z-]*:kms:[a-z0-9-]+:[0-9]{12}:key/[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$", var.config_delivery.kms_key_arn))
    error_message = "config_delivery.kms_key_arn は KMS の鍵の ARN（arn:<partition>:kms:<region>:<account>:key/<id>）にしてください。alias は受けません。"
  }
}

variable "config_history_retention_days" {
  description = "AWS Config の構成の履歴を保持する日数。"
  type        = number

  validation {
    condition     = var.config_history_retention_days != null
    error_message = "config_history_retention_days は null にできません。"
  }

  validation {
    condition     = var.config_history_retention_days == null || var.config_history_retention_days >= 30 && var.config_history_retention_days <= 2557 && floor(var.config_history_retention_days) == var.config_history_retention_days
    error_message = "config_history_retention_days は 30 以上 2557 以下の整数にしてください。"
  }
}

variable "security_contact" {
  description = "セキュリティの代替の連絡先（Security Hub の Account.1）。個人の情報を含むので sensitive にする。"
  type = object({
    name          = string
    title         = string
    email_address = string
    phone_number  = string
  })
  nullable  = false
  sensitive = true

  # 長さと文字の形は PutAlternateContact の API の制約に合わせる。
  validation {
    condition     = length(trimspace(var.security_contact.name)) > 0 && length(var.security_contact.name) <= 64
    error_message = "security_contact.name は1文字以上64文字以内にしてください。"
  }

  validation {
    condition     = length(trimspace(var.security_contact.title)) > 0 && length(var.security_contact.title) <= 50
    error_message = "security_contact.title は1文字以上50文字以内にしてください。"
  }

  validation {
    condition     = length(var.security_contact.email_address) <= 254 && can(regex("^[A-Za-z0-9_+=.#|!&-]+@[A-Za-z0-9_.-]+\\.[A-Za-z0-9_]+$", var.security_contact.email_address))
    error_message = "security_contact.email_address は254文字以内のメールアドレスにしてください。"
  }

  validation {
    condition     = can(regex("^[+][0-9][0-9 ()-]{3,23}$", var.security_contact.phone_number))
    error_message = "security_contact.phone_number は + と数字で始まる国際形式の電話番号（25文字以内）にしてください。"
  }
}
