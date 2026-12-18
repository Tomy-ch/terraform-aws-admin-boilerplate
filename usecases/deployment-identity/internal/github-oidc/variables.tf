variable "name_prefix" {
  description = "role の名前の前半。role 名は `<name_prefix>-ci-<役割>` になる。"
  type        = string

  # 最初の `-` の前を project として tag の key `<project>:bootstrap` を組む。
  validation {
    condition     = can(regex("^[a-z0-9]+-.+$", var.name_prefix))
    error_message = "name_prefix は `<project>-<env>` の形（project は英小文字と数字だけ、env は空でない）にしてください。"
  }
}

variable "env" {
  description = "GitHub の environment 名の前半。environment 名は `<env>-<役割>` になる。"
  type        = string
}

variable "github" {
  description = "role を assume してよい GitHub のリポジトリの名前と、変わらない数値の ID。previous_repository は改名の前の名前で、null でなければ sub に並べる。"
  type = object({
    owner               = string
    owner_id            = string
    repository          = string
    repository_id       = string
    previous_repository = optional(string)
  })
}

variable "state_bucket_arn" {
  description = "state Bucket の ARN。S3 の Action の Resource をこの Bucket と、その state の key に絞る。"
  type        = string
}

variable "state_key_arn" {
  description = "state の鍵の ARN。plan と apply-identity の鍵の Action と、apply の role の鍵の Deny の Resource をこの鍵に絞る。"
  type        = string
}

variable "output_key_arn" {
  description = "plan と apply の出力の鍵の ARN。plan と apply-identity の鍵の Action と、apply の role の鍵の Deny の Resource をこの鍵に絞る。"
  type        = string
}

variable "plan_output_bucket_arn" {
  description = "plan の出力の Bucket の ARN。plan の role の書き込みと、Bucket の設定の Resource をこの Bucket に絞る。"
  type        = string
}

variable "apply_output_bucket_arn" {
  description = "workload root の apply の出力の Bucket の ARN。apply-identity の作成と設定、plan の読み取り、apply の書き込みの Resource をこの Bucket に絞る。"
  type        = string
}

variable "break_glass_arns" {
  description = "break-glass の IAM user・group・role の ARN。apply の role の Deny と、管理アカウントの plan と apply-identity の role の読み取りの Resource に使う。"
  type        = list(string)
}

variable "bootstrap_read_role" {
  description = "メンバーの立ち上げの読み取りの role の名前と path。管理アカウントでだけ渡す。"
  type = object({
    name = string
    path = string
  })
  default = null
}

variable "bootstrap_member_account_ids" {
  description = "立ち上げの中のメンバーアカウントの、env から ID への対応。管理アカウントでだけ空でない。"
  type        = map(string)
  default     = {}
  nullable    = false
}

variable "identity_center_instance_arn" {
  description = "IAM Identity Center のインスタンスの ARN。管理アカウントでだけ渡す。null なら Identity Center の権限を置かない。"
  type        = string
  default     = null
}

variable "identity_center_member_account_ids" {
  description = "Identity Center の割当の Resource に加えるメンバーアカウントの、env から ID への対応。identity_center_instance_arn を渡すときだけ空でない。"
  type        = map(string)
  default     = {}
  nullable    = false
}

variable "ec2_report" {
  description = "EC2 の account status report の Bucket と role の ARN と、鍵の alias の名前。管理アカウントでだけ渡す。null なら report の権限と Deny を置かない。"
  type = object({
    bucket_arn     = string
    role_arn       = string
    key_alias_name = string
  })
  default = null
}

variable "organization" {
  description = "組織 ID と、Root・管理アカウント・メンバーアカウント・OU・policy の ARN と、policy の型の集合。管理アカウントでだけ渡す。"
  type = object({
    id                       = string
    root_arn                 = string
    management_account_arn   = string
    member_account_arns      = map(string)
    organizational_unit_arns = map(string)
    policy_arns              = map(string)
    policy_types             = set(string)
  })
  default = null
}

variable "management_account_id" {
  description = "管理アカウントの ID。メンバーアカウントで、共有のアカウントの ID の一覧の parameter を完全な ARN で読む。null なら読みを与えない。env が security のときは、組織の trail の ARN を組むので必ず渡す。"
  type        = string
  default     = null

  validation {
    condition     = var.env != "security" || var.management_account_id != null
    error_message = "management_account_id は、env が security のとき必ず渡してください（組織の trail の ARN を組む）。"
  }
}

variable "organization_id" {
  description = "組織の ID。env が security のとき、security-tooling の boundary の、組織の trail の log stream の接頭辞に使う。"
  type        = string
  default     = null

  validation {
    condition     = var.env != "security" || var.organization_id != null
    error_message = "organization_id は、env が security のとき必ず渡してください（組織の trail の log stream を限る）。"
  }
}

variable "log_archive_account_id" {
  description = "log-archive のアカウントの ID。null なら、その鍵の DescribeKey と、security の GuardDuty の finding の書き出し先（log-archive の GuardDuty の受けの Bucket）の S3 の権限を与えない。"
  type        = string
  default     = null
}

variable "ops_ledger_key_arn" {
  description = "ops-migrate の記録の鍵（log-archive の ops-ledger）の完全な ARN。log-archive のほかの env の identity root が alias の ARN から引いて渡す（deployment-identity/ADR-0201 決定27）。null なら ops-migrate の role に鍵の文を置かない。log-archive では渡さない。"
  type        = string
  default     = null
}

variable "ops_topic_deletions" {
  description = "ops-migrate の移行が消す SNS Topic の名前（deployment-identity/ADR-0201 決定27 の書き込みの操作）。ops-apply の role に、自分のアカウントの provider の region のこれらの Topic の完全な ARN への `sns:DeleteTopic` を置く。空なら置かない。名前は `<name_prefix>-` で始め、英数字と `-`・`_` だけにする。"
  type        = list(string)
  default     = []
  nullable    = false

  validation {
    condition     = length(var.ops_topic_deletions) <= 10 && length(distinct(var.ops_topic_deletions)) == length(var.ops_topic_deletions) && alltrue([for n in var.ops_topic_deletions : can(regex("^[A-Za-z0-9_-]{1,256}$", n)) && startswith(n, "${var.name_prefix}-") && length(n) > length(var.name_prefix) + 1])
    error_message = "ops_topic_deletions は10件以下の重複の無い Topic の名前にし、それぞれ `<name_prefix>-` で始めてその後ろを空にせず、英数字と `-`・`_` だけの256文字以下にしてください。"
  }
}

variable "replica_prefixes" {
  description = "実環境テストの複製を作る usecase と、その複製の名前の接頭辞の対応（deployment-identity/ADR-0201 決定23）。検証の role と掃除の role と Config の検証の role（同 決定25）の Allow の Resource と、掃除の role の鍵の tag の条件を、この接頭辞から組む。"
  type        = map(string)
  nullable    = false

  validation {
    condition     = length(var.replica_prefixes) > 0 && alltrue([for u, p in var.replica_prefixes : can(regex("^[a-z][a-z0-9-]{0,63}$", u)) && can(regex("^[a-z]{2,8}$", p))])
    error_message = "replica_prefixes は空にせず、key は usecase の名前、値は英小文字2〜8文字の接頭辞にしてください。"
  }

  validation {
    condition     = alltrue([for u in ["state-backend", "audit-evidence", "account-baseline", "private-aws-access", "image-registry", "ops-notification", "ops-ledger", "security-tooling"] : contains(keys(var.replica_prefixes), u)])
    error_message = "replica_prefixes は、state-backend と audit-evidence と account-baseline と private-aws-access と image-registry と ops-notification と ops-ledger と security-tooling の接頭辞を持たせてください。検証の role と掃除の role と Config の検証の role の文は、その複製の名前から組みます。"
  }

  # 同じ接頭辞と、片方が他方の前方一致になる接頭辞は、usecase の名前の空間を重ねる。
  validation {
    condition     = alltrue([for ka, a in var.replica_prefixes : alltrue([for kb, b in var.replica_prefixes : ka == kb || !startswith(a, b)])])
    error_message = "replica_prefixes の接頭辞は、互いの前方一致にしないでください（同じ値も受けません）。"
  }
}

variable "provision_service" {
  description = "サービス基盤のリポジトリへの払い出しの CI の role・boundary・契約の parameter と、払い出しを作り設定する apply-identity の role の権限を置くか（deployment-identity/ADR-0003 決定8）。"
  type        = bool
  nullable    = false
}

variable "service" {
  description = "払い出しの入力（deployment-identity/ADR-0003）。github はサービス基盤のリポジトリと所有者の名前と ID、bucket_names と key_alias_names は state-backend が払い出した Bucket と鍵の alias の名前、contract_version は払い出しの契約の版、state_keys は払い出しの契約の state の object の key（lock の key はそれぞれに `.tflock` を付けたもの）、registry_project はサービス基盤のリポジトリが新しく作る image-registry の project の token。provision_service が true のときだけ渡す。"
  type = object({
    github = object({
      owner         = string
      owner_id      = string
      repository    = string
      repository_id = string
    })
    bucket_names = object({
      state = string
      plan  = string
      apply = string
    })
    key_alias_names = object({
      state  = string
      output = string
    })
    contract_version = string
    state_keys       = set(string)
    registry_project = string
  })
  default = null
}

variable "service_state_key_arn" {
  description = "払い出した state の鍵の ARN（契約の parameter と引き渡しの値に載せる）。鍵の Key Policy が CI の role を名指すので、role・boundary・inline policy はこの入力を参照しない。provision_service が true のときだけ渡す。"
  type        = string
  default     = null
}

variable "audit_evidence_sources" {
  description = "log-archive の audit-evidence の保管庫へ複製する送信元。config_account_ids は AWS Config が配信するアカウントの ID、guardduty_finding_account_ids は GuardDuty が書き出す finding の所属アカウントの ID の集合（委任管理者を含む）。audit-evidence の Config 用と GuardDuty 用の boundary の、受けの Bucket と保管庫の複製の Resource をこの値から組む。env が log-archive のときは必須で、ほかの env では渡さない。"
  type = object({
    config_account_ids            = set(string)
    guardduty_finding_account_ids = set(string)
  })
  default = null
}

variable "image_registry_repositories" {
  description = "image-registry の repository の論理名の集合。repository と push の role の完全な ARN をこの値から組む。env が dev・stg・prd・sandbox のときだけ渡す（空でよい）。"
  type        = set(string)
  default     = []
  nullable    = false

  validation {
    condition     = contains(["dev", "stg", "prd", "sandbox"], var.env) || length(var.image_registry_repositories) == 0
    error_message = "image_registry_repositories は、env が dev・stg・prd・sandbox のときだけ渡してください。"
  }
}
