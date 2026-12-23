variable "project" {
  description = "AWS 資源の名前の先頭に置くプロジェクトの token。Bucket 名は `<project>-<env>-ops-ledger-<account_id>-<region>-an` になり、63文字までなので、log-archive の ap-northeast-1 では project は9字まで。"
  type        = string

  # ハイフンを許すと `<project>-<env>` の境目を名前から読めなくなる。
  validation {
    condition     = can(regex("^[a-z0-9]+$", var.project))
    error_message = "project は英小文字と数字だけにしてください。"
  }

  # repository-wide/ADR-0210 決定5。
  validation {
    condition     = alltrue([for w in module.project_token.cloud_words : contains([false], strcontains(var.project, w))])
    error_message = "project にクラウドの種類の名前（aws・gcp・azure など。一覧は modules/project-token の cloud_words）を含めないでください。"
  }
}

variable "env" {
  description = "置くアカウントの env の token。記録を保管するログ保管のアカウントの `log-archive` だけを受ける。保持は COMPLIANCE で掛ける（ops-ledger/ADR-0101）。"
  type        = string

  validation {
    condition     = var.env == "log-archive"
    error_message = "env は log-archive にしてください。"
  }
}

variable "retention_days" {
  description = "記録の各版を Object Lock でロックする日数。取り消せない（COMPLIANCE）。lifecycle は現在の版を失効させない（ops-ledger/ADR-0101）。"
  type        = number
  nullable    = false

  validation {
    condition     = var.retention_days >= 365 && var.retention_days <= 3653 && floor(var.retention_days) == var.retention_days
    error_message = "retention_days は 365 以上 3653 以下の整数にしてください。"
  }
}

variable "access_log_retention_days" {
  description = "S3 のサーバーアクセスログの Log Group の保持日数。"
  type        = number
  nullable    = false

  validation {
    condition     = contains([365, 400, 545, 731, 1096, 1827, 2192, 2557, 2922, 3288, 3653], var.access_log_retention_days)
    error_message = "access_log_retention_days は 365, 400, 545, 731, 1096, 1827, 2192, 2557, 2922, 3288, 3653 のいずれかにしてください。"
  }
}

variable "writers" {
  description = "記録を書く主体。key は記録を書く env の名前で、値はその env の ops-migrate の role の ARN の組。plan は自分の session の manifest（`<env>/<role の ID>:<session の名前>/manifest.json`。Bucket Policy の Resource の `$${aws:userid}` で限る）だけを、apply（CI の apply の role）は `<env>/` の下を、条件付きの書き込み（If-None-Match）で書ける。apply は、自分の env の `<env>/` の下の版の一覧（`s3:ListBucketVersions`）と版 ID を添えた読み取り（`s3:GetObjectVersion`）と、その復号も持つ（repository-wide/ADR-0606 決定12・14・16、ops-ledger/ADR-0102 決定3）。手元の経路の break-glass の role は local_writers に渡す。"
  type = map(object({
    plan  = optional(set(string), [])
    apply = optional(set(string), [])
  }))
  nullable = false

  validation {
    condition     = length(var.writers) > 0 && alltrue([for e, w in var.writers : can(regex("^[a-z][a-z0-9-]*$", e)) && length(w.plan) + length(w.apply) > 0])
    error_message = "writers は1つ以上の env を持ち、各 env の plan と apply に合わせて1つ以上の role の ARN を持たせてください。env の名前は英小文字で始まる英小文字・数字・ハイフンにしてください。"
  }

  validation {
    condition     = alltrue(flatten([for _, w in var.writers : [for a in setunion(w.plan, w.apply) : can(regex("^arn:aws[a-z-]*:iam::[0-9]{12}:role/([A-Za-z0-9+=,.@_-]+/)*[A-Za-z0-9+=,.@_-]+$", a))]]))
    error_message = "writers の値は IAM role の ARN にしてください（path を持ってよい）。user・root・ワイルドカードは受けません。"
  }

  # 1つの role を plan と apply の両方に置くと、manifest だけに限る範囲が消える。env をまたいで置くと、範囲の Deny が互いを拒む。
  validation {
    condition     = length(flatten([for _, w in var.writers : concat(tolist(w.plan), tolist(w.apply))])) == length(distinct(flatten([for _, w in var.writers : concat(tolist(w.plan), tolist(w.apply))])))
    error_message = "writers の同じ role を、plan と apply の両方か、2つの env に置かないでください。"
  }
}

variable "readers" {
  description = "記録を読む主体。key は読める env の名前で、値はその env の記録の key `<env>/` の下を、版の一覧（`s3:ListBucketVersions`）と版 ID を添えた読み取り（`s3:GetObjectVersion`）だけで読める role の ARN（照合の role）。記録の Bucket と同じアカウントの role も受ける。書き手と兼ねない（apply の書き手の読み取りは writers が与える）。"
  type        = map(set(string))
  default     = {}
  nullable    = false

  validation {
    condition     = alltrue([for e, arns in var.readers : can(regex("^[a-z][a-z0-9-]*$", e)) && length(arns) > 0])
    error_message = "readers の各 env に1つ以上の role の ARN を持たせてください。env の名前は英小文字で始まる英小文字・数字・ハイフンにしてください。"
  }

  validation {
    condition     = alltrue(flatten([for _, arns in var.readers : [for a in arns : can(regex("^arn:aws[a-z-]*:iam::[0-9]{12}:role/([A-Za-z0-9+=,.@_-]+/)*[A-Za-z0-9+=,.@_-]+$", a))]]))
    error_message = "readers の値は IAM role の ARN にしてください（path を持ってよい）。user・root・ワイルドカードは受けません。"
  }
}

variable "local_writers" {
  description = "手元の経路（repository-wide/ADR-0606 決定19）の記録を書く主体。key は記録を書く env の名前で、値はその env のアカウントの break-glass の role の ARN。空でなければ、CI の記録と別の Bucket（`<project>-<env>-ops-local-<account_id>-<region>-an`）と鍵（alias `<project>-<env>-ops-local`）を作り、各 role に、その Bucket の `<env>/` の下への条件付きの書き込み（If-None-Match）と、同じ接頭辞の下の版の一覧と版 ID を添えた読み取りと、その鍵の S3 を経たデータ鍵の生成と復号を許す（writers の apply と同じ形。ops-ledger/ADR-0102 決定7、ADR-0201 決定2）。writers・readers の role と兼ねない。空なら、手元の経路の Bucket と鍵を作らない。"
  type        = map(set(string))
  default     = {}
  nullable    = false

  validation {
    condition     = alltrue([for e, arns in var.local_writers : can(regex("^[a-z][a-z0-9-]*$", e)) && length(arns) > 0])
    error_message = "local_writers の各 env に1つ以上の role の ARN を持たせてください。env の名前は英小文字で始まる英小文字・数字・ハイフンにしてください。"
  }

  validation {
    condition     = alltrue(flatten([for _, arns in var.local_writers : [for a in arns : can(regex("^arn:aws[a-z-]*:iam::[0-9]{12}:role/([A-Za-z0-9+=,.@_-]+/)*[A-Za-z0-9+=,.@_-]+$", a))]]))
    error_message = "local_writers の値は IAM role の ARN にしてください（path を持ってよい）。user・root・ワイルドカードは受けません。"
  }

  # env をまたいで置くと、範囲の Deny が互いを拒む。
  validation {
    condition     = length(flatten([for _, arns in var.local_writers : tolist(arns)])) == length(distinct(flatten([for _, arns in var.local_writers : tolist(arns)])))
    error_message = "local_writers の同じ role を、2つの env に置かないでください。"
  }
}
