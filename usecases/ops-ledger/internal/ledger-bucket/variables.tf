variable "name" {
  description = "Bucket 名の前半。module が `-<account_id>-<region>-an` を付けて完全な名前にする。"
  type        = string

  validation {
    condition     = can(regex("^[a-z0-9]([a-z0-9-]*[a-z0-9])?$", var.name))
    error_message = "name は英小文字・数字・ハイフンだけで、先頭と末尾は英小文字か数字にしてください。"
  }
}

variable "kms_key_arn" {
  description = "既定の暗号化に使い、Bucket Policy が書き込みの鍵として名指す KMS の鍵の ARN。"
  type        = string
  nullable    = false

  validation {
    condition     = can(regex("^arn:aws[a-z-]*:kms:[a-z0-9-]+:[0-9]{12}:key/[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$", var.kms_key_arn))
    error_message = "kms_key_arn は KMS の鍵の ARN（arn:<partition>:kms:<region>:<account>:key/<key-id>）にしてください。alias の ARN と多リージョンの鍵は受けません。"
  }
}

variable "retention" {
  description = "Object Lock の既定の保持。mode は COMPLIANCE か GOVERNANCE、days は各版をロックする日数。"
  type = object({
    mode = string
    days = number
  })
  nullable = false

  validation {
    condition     = contains(["COMPLIANCE", "GOVERNANCE"], var.retention.mode)
    error_message = "retention.mode は COMPLIANCE か GOVERNANCE にしてください。"
  }

  # S3 の保持の上限は 100 年（Amazon S3 User Guide「Object Lock considerations」）。
  validation {
    condition     = var.retention.days >= 1 && var.retention.days <= 36500 && floor(var.retention.days) == var.retention.days
    error_message = "retention.days は1以上 36500 以下の整数にしてください。"
  }
}

variable "force_destroy" {
  description = "destroy のとき、保持中の版を含む object を消してから Bucket を消すか。"
  type        = bool
  nullable    = false
}

variable "writers" {
  description = "記録を書く主体。形と意味は usecase の入力 writers と同じ。"
  type = map(object({
    plan  = optional(set(string), [])
    apply = optional(set(string), [])
  }))
  nullable = false
}

variable "readers" {
  description = "記録を読む主体。形と意味は usecase の入力 readers と同じ。"
  type        = map(set(string))
  nullable    = false
}

variable "access_log_source_name" {
  description = "S3 のサーバーアクセスログの delivery source の名前。受け口の Log Group の resource policy が同じ名前を名指す。"
  type        = string
  nullable    = false

  validation {
    condition     = can(regex("^[A-Za-z0-9_-]{1,60}$", var.access_log_source_name))
    error_message = "access_log_source_name は英数字・_・- だけで 1-60 文字にしてください。"
  }
}

variable "access_log_destination_arn" {
  description = "サーバーアクセスログの配送の宛先（delivery destination）の ARN。"
  type        = string
  nullable    = false

  validation {
    condition     = can(regex("^arn:aws[a-z-]*:logs:[a-z0-9-]+:[0-9]{12}:delivery-destination:[A-Za-z0-9_-]{1,60}$", var.access_log_destination_arn))
    error_message = "access_log_destination_arn は CloudWatch Logs の delivery destination の ARN にしてください。"
  }
}

variable "excluded_principals" {
  description = "この Bucket の書き手と読み手に置かない role の ARN（もう一方の経路の記録の書き手と読み手）。入力の precondition が、writers・readers との重なりを拒む。"
  type        = set(string)
  default     = []
  nullable    = false
}
