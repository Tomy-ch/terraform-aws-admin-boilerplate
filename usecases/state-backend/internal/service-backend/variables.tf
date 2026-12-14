variable "project" {
  description = "名前の接頭辞に使う project の名前（英小文字と数字）。"
  type        = string
  nullable    = false

  validation {
    condition     = can(regex("^[a-z0-9]+$", var.project))
    error_message = "project は英小文字と数字だけにしてください。"
  }
}

variable "env" {
  description = "払い出す env。dev・stg・prd・sandbox のどれか（state-backend/ADR-0002 決定1）。"
  type        = string
  nullable    = false

  validation {
    condition     = contains(["dev", "stg", "prd", "sandbox"], var.env)
    error_message = "env は dev・stg・prd・sandbox のどれかにしてください。"
  }
}

variable "ci_role_arns" {
  description = "本リポジトリの CI の role の ARN。plan は鍵を読み、apply_identity は鍵を読み、Key Policy と回転と鍵の側の alias を設定する（state-backend/ADR-0002 決定7）。払い出した Bucket の object と鍵の暗号操作は許さない（同 決定4）。"
  type = object({
    plan           = string
    apply_identity = string
  })
  nullable = false

  validation {
    condition     = alltrue([for arn in values(var.ci_role_arns) : can(regex("^arn:aws[a-z-]*:iam::[0-9]{12}:role/[A-Za-z0-9+=,.@_/-]+$", arn))])
    error_message = "ci_role_arns の値は IAM role の ARN にしてください。"
  }
}

variable "service_role_arns" {
  description = "サービス基盤のリポジトリの CI の role の ARN。plan は契約の state を読み、plan の出力の Bucket の pr/ と branch/ に書く。backend（apply の backend の role）は契約の state と lock を読み書きし、apply の出力の Bucket の apply/ に書く。unlock は契約の lock を消す（state-backend/ADR-0002 決定4・7）。"
  type = object({
    plan    = string
    backend = string
    unlock  = string
  })
  nullable = false

  validation {
    condition     = alltrue([for arn in values(var.service_role_arns) : can(regex("^arn:aws[a-z-]*:iam::[0-9]{12}:role/[A-Za-z0-9+=,.@_/-]+$", arn))])
    error_message = "service_role_arns の値は IAM role の ARN にしてください。"
  }

  validation {
    condition     = length(distinct(values(var.service_role_arns))) == 3
    error_message = "service_role_arns の3つの role（plan・backend・unlock）は別々にしてください。"
  }

}

variable "repository_ci_role_arns" {
  description = "本リポジトリの CI のすべての role の ARN。service_role_arns と交わらないことを確かめるためだけに使う（state-backend/ADR-0002 決定4。取り違えると、Key Policy がその role に払い出した鍵の暗号操作を許す）。"
  type        = set(string)
  nullable    = false
}

variable "state_keys" {
  description = "払い出しの契約の state の object の key。lock の object の key は、それぞれに `.tflock` を付けたもの（state-backend/ADR-0002 決定4）。"
  type        = set(string)
  nullable    = false

  validation {
    condition     = length(var.state_keys) >= 1
    error_message = "state_keys に1つ以上の key を渡してください。"
  }

  validation {
    condition     = alltrue([for k in var.state_keys : can(regex("^([A-Za-z0-9_.-]+/)*[A-Za-z0-9_.-]+\\.tfstate$", k))])
    error_message = "state_keys の key は / で始めず、ワイルドカードと IAM の policy 変数の文字を含めず、空の区切り（//）を作らず、.tfstate で終わる形にしてください。"
  }
}

variable "break_glass_role_arn" {
  description = "Key Policy の回復に使う、同じアカウントの break-glass の role の ARN。鍵のアカウントへの委任をこの role に限り、kms:DescribeKey・kms:GetKeyPolicy・kms:PutKeyPolicy だけを許す（state-backend/ADR-0002 決定7）。払い出した object の読み書きと鍵の暗号操作は許さない。"
  type        = string
  nullable    = false

  validation {
    condition     = can(regex("^arn:aws[a-z-]*:iam::[0-9]{12}:role/[A-Za-z0-9+=,.@_/-]+$", var.break_glass_role_arn))
    error_message = "break_glass_role_arn は IAM role の ARN にしてください。"
  }
}

variable "output_reader_permission_set_name" {
  description = "plan と apply の出力を読む人の permission set の名前（state-backend/ADR-0201 決定10）。両方の出力の Bucket の object の復号だけを許す。"
  type        = string
  nullable    = false

  validation {
    condition     = can(regex("^[A-Za-z0-9+=,.@_-]{1,32}$", var.output_reader_permission_set_name))
    error_message = "output_reader_permission_set_name は permission set の名前（英数字と +=,.@_- の 1-32 文字）にしてください。"
  }
}

variable "state_noncurrent_version_retention_days" {
  description = "state の上書きされた版を消すまでの日数（state-backend/ADR-0103）。"
  type        = number
  nullable    = false
}

variable "plan_output_retention_days" {
  description = "plan と apply の出力を残す日数（state-backend/ADR-0201）。"
  type        = number
  nullable    = false
}

variable "provisioning_grant" {
  description = "apply-identity の role に払い出しの管理の policy を付けた付与の識別子。鍵と Bucket の作成の権限はこの付与で効くので、2本の鍵と3つの Bucket の作成をその後に置く（state-backend/ADR-0002 決定6）。"
  type        = string
  nullable    = false
}
