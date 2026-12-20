variable "project" {
  description = "AWS 資源の名前の先頭に置くプロジェクトの token。role 名は `<project>-<env>-ci-<役割>` になる。"
  type        = string

  # ハイフンを許すと `<project>-<env>` の境目を名前から読めなくなる。
  validation {
    condition     = can(regex("^[a-z0-9]+$", var.project))
    error_message = "project は英小文字と数字だけにしてください。"
  }

  # 最も長い role 名 `<project>-log-archive-ci-unlock-identity` を IAM の上限の64文字に収める。
  validation {
    condition     = length(var.project) <= 33
    error_message = "project は33文字以内にしてください。"
  }
}

variable "env" {
  description = "role を置くアカウントの env の token。管理アカウントは `admin`、統制のメンバーアカウントは `security` と `log-archive`。GitHub の environment 名は `<env>-<役割>` になる。役割はこのユースケースの README の role の表が持つ。"
  type        = string

  validation {
    condition     = contains(["dev", "stg", "prd", "admin", "security", "log-archive"], var.env)
    error_message = "env は dev / stg / prd / admin / security / log-archive のいずれかにしてください。"
  }
}

variable "github" {
  description = "role を assume してよい GitHub のリポジトリ。所有者とリポジトリの名前と、変わらない数値の ID（`gh api repos/<owner>/<repo> --jq '.owner.id, .id'`）を受ける。`previous_repository` は、同じリポジトリの改名の前の名前で、改名の間だけ渡す（deployment-identity/ADR-0101 決定8）。既定は `null`。"
  type = object({
    owner               = string
    owner_id            = string
    repository          = string
    repository_id       = string
    previous_repository = optional(string)
  })

  # 信頼条件の sub に `*` `?` `:` が入らないよう、GitHub が名前に許す文字に限る。
  validation {
    condition     = length(var.github.owner) <= 39 && can(regex("^[A-Za-z0-9]([A-Za-z0-9-]*[A-Za-z0-9])?$", var.github.owner))
    error_message = "github.owner は英数字とハイフンだけの39文字以内で、先頭と末尾を英数字にしてください。"
  }

  validation {
    condition     = length(var.github.repository) <= 100 && can(regex("^[A-Za-z0-9._-]+$", var.github.repository))
    error_message = "github.repository は英数字・ピリオド・アンダースコア・ハイフンだけの100文字以内にしてください。"
  }

  validation {
    condition     = var.github.previous_repository == null ? true : length(var.github.previous_repository) <= 100 && can(regex("^[A-Za-z0-9._-]+$", var.github.previous_repository)) && var.github.previous_repository != var.github.repository
    error_message = "github.previous_repository は英数字・ピリオド・アンダースコア・ハイフンだけの100文字以内で、github.repository と異なる名前にしてください。"
  }

  validation {
    condition     = can(regex("^[1-9][0-9]*$", var.github.owner_id)) && can(regex("^[1-9][0-9]*$", var.github.repository_id))
    error_message = "github.owner_id と github.repository_id は、0 で始まらない数字の文字列にしてください。"
  }
}

variable "state_bucket_arn" {
  description = "このアカウントの state Bucket の ARN（`state-backend` の `bucket_arn`）。CI の role の S3 の Action をこの Bucket と state の key に絞る。"
  type        = string

  validation {
    condition     = can(regex("^arn:aws[a-z-]*:s3:::[a-z0-9][a-z0-9.-]*[a-z0-9]$", var.state_bucket_arn))
    error_message = "state_bucket_arn は S3 Bucket の ARN（arn:<partition>:s3:::<bucket>）にしてください。"
  }
}

variable "state_key_arn" {
  description = "このアカウントの state の鍵の ARN（`state-backend` の `state_key_arn`）。plan と apply-identity の role の鍵の Action と、apply の role の鍵の Deny をこの鍵に絞る。"
  type        = string

  # state と出力の鍵は、生成元の modules/kms が作る単一リージョンの鍵に限る。多リージョンの鍵（mrk-）は受けない。
  validation {
    condition     = can(regex("^arn:aws[a-z-]*:kms:[a-z0-9-]+:[0-9]{12}:key/[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$", var.state_key_arn))
    error_message = "state_key_arn は KMS の鍵の ARN（arn:<partition>:kms:<region>:<account>:key/<key-id>）にしてください。alias の ARN と多リージョンの鍵は受けません。"
  }
}

variable "output_key_arn" {
  description = "このアカウントの plan と apply の出力の鍵の ARN（`state-backend` の `output_key_arn`）。plan と apply-identity の role の鍵の Action と、apply の role の鍵の Deny をこの鍵に絞る。"
  type        = string

  # 多リージョンの鍵を受けない理由は variable.state_key_arn を参照。
  validation {
    condition     = can(regex("^arn:aws[a-z-]*:kms:[a-z0-9-]+:[0-9]{12}:key/[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$", var.output_key_arn))
    error_message = "output_key_arn は KMS の鍵の ARN（arn:<partition>:kms:<region>:<account>:key/<key-id>）にしてください。alias の ARN と多リージョンの鍵は受けません。"
  }
}

variable "plan_output_bucket_arn" {
  description = "このアカウントの plan の出力の Bucket の ARN（`state-backend` の `plan_output_bucket_arn`）。plan の role の書き込みと、Bucket の設定の Action をこの Bucket に絞る。"
  type        = string

  validation {
    condition     = can(regex("^arn:aws[a-z-]*:s3:::[a-z0-9][a-z0-9.-]*-[0-9]{12}-[a-z0-9-]+-an$", var.plan_output_bucket_arn))
    error_message = "plan_output_bucket_arn は account-regional の S3 Bucket の ARN（arn:<partition>:s3:::<bucket>-<account>-<region>-an）にしてください。"
  }
}

variable "apply_output_bucket_arn" {
  description = "このアカウントの workload root の apply の出力の Bucket の ARN（`state-backend` の `apply_output_bucket_arn`）。apply-identity の role の作成と設定の Action と、plan の role の読み取りと、apply の role の書き込みをこの Bucket に絞る。"
  type        = string

  validation {
    condition     = can(regex("^arn:aws[a-z-]*:s3:::[a-z0-9][a-z0-9.-]*-[0-9]{12}-[a-z0-9-]+-an$", var.apply_output_bucket_arn))
    error_message = "apply_output_bucket_arn は account-regional の S3 Bucket の ARN（arn:<partition>:s3:::<bucket>-<account>-<region>-an）にしてください。"
  }
}

variable "break_glass_arns" {
  description = "このアカウントの break-glass の IAM user・group・role の ARN（`organization-baseline` の `break_glass_arns`）。apply の role はこれらへのすべての Action を拒む。管理アカウント（`admin`）では、apply-identity の role の break-glass の作成と設定、plan の role の読み取りの Resource にもなる。"
  type        = list(string)

  validation {
    condition     = length(var.break_glass_arns) > 0 && length(var.break_glass_arns) <= 4 && alltrue([for a in var.break_glass_arns : can(regex("^arn:aws[a-z-]*:iam::[0-9]{12}:((user|role)/break-glass/[A-Za-z0-9+=,.@_-]{1,64}|group/break-glass/[A-Za-z0-9+=,.@_-]{1,128})$", a))])
    error_message = "break_glass_arns は、path が /break-glass/ の IAM user・group・role の ARN（名前は IAM の上限の長さまで）の、1つ以上4つ以下の一覧にしてください。"
  }
}

variable "bootstrap_read_role" {
  description = "メンバーアカウントの立ち上げの plan に使う読み取りの role の名前と path（`organization-baseline` の `bootstrap_read_role`）。管理アカウント（`admin`）でだけ渡す。apply-identity の role の、その role を配る StackSet の作成と更新、plan の role のその StackSet の読み取りと、その role の引き受けの Resource になる。"
  type = object({
    name = string
    path = string
  })
  default = null

  # 名前は StackSet の名前にもなるので、IAM と StackSet の両方が許す名前に限る。
  validation {
    condition     = var.bootstrap_read_role == null || (can(regex("^[A-Za-z][-A-Za-z0-9]{0,63}$", var.bootstrap_read_role.name)) && can(regex("^/[A-Za-z0-9+=,.@_-]{1,64}/$", var.bootstrap_read_role.path)))
    error_message = "bootstrap_read_role の name は英字で始まり英数字とハイフンだけの64文字以内に、path は / で挟んだ64文字以内の1段の path にしてください。"
  }
}

variable "bootstrap_member_account_ids" {
  description = "立ち上げの中のメンバーアカウントの、env から ID への対応（`organization-baseline` の `bootstrapping_account_ids`）。管理アカウント（`admin`）でだけ渡す。apply-identity の role はそのアカウントの `OrganizationAccountAccessRole` を、plan の role はそのアカウントの `bootstrap_read_role` を引き受けられる。"
  type        = map(string)
  default     = {}
  nullable    = false

  validation {
    condition     = alltrue([for k, v in var.bootstrap_member_account_ids : contains(["dev", "stg", "prd", "security", "log-archive"], k) && can(regex("^[0-9]{12}$", v))])
    error_message = "bootstrap_member_account_ids は、メンバーの env（dev / stg / prd / security / log-archive）から12桁のアカウント ID への対応にしてください。"
  }
}

variable "identity_center_instance_arn" {
  description = "IAM Identity Center のインスタンスの ARN（`organization-baseline` の `identity_center_instance_arn`）。管理アカウント（`admin`）でだけ渡す。`null` なら Identity Center の権限を置かない。渡すと、plan と apply-identity の role に permission set・付与・割当の読み取りを、apply-identity の role にその作成と設定と、管理アカウントの Identity Center の role への書き込みを許す。"
  type        = string
  default     = null

  validation {
    condition     = var.identity_center_instance_arn == null || can(regex("^arn:aws[a-z-]*:sso:::instance/(sso)?ins-[a-zA-Z0-9.-]{16}$", var.identity_center_instance_arn))
    error_message = "identity_center_instance_arn は IAM Identity Center のインスタンスの ARN（arn:<partition>:sso:::instance/ssoins-<16文字>）にしてください。"
  }
}

variable "ec2_report" {
  description = "EC2 の account status report の Bucket と role の ARN と、鍵の alias の名前（`organization-baseline` の `ec2_report`）。管理アカウント（`admin`）でだけ渡す。`null` なら report の権限を置かない。渡すと、apply-identity の role に Bucket・鍵・role の作成と設定と鍵の alias の作成を、plan と apply-identity の role に Bucket と role の読み取りを許し、apply の role と permissions boundary に Bucket・object・role へのすべての Action を拒ませる。"
  type = object({
    bucket_arn     = string
    role_arn       = string
    key_alias_name = string
  })
  default = null

  validation {
    condition = var.ec2_report == null || (
      can(regex("^arn:aws[a-z-]*:s3:::[a-z0-9][a-z0-9.-]{1,61}[a-z0-9]$", try(var.ec2_report.bucket_arn, "")))
      && can(regex("^arn:aws[a-z-]*:iam::[0-9]{12}:role/[A-Za-z0-9+=,.@_/-]+$", try(var.ec2_report.role_arn, "")))
      && can(regex("^alias/[A-Za-z0-9/_-]+$", try(var.ec2_report.key_alias_name, "")))
    )
    error_message = "ec2_report は、S3 Bucket の ARN（arn:<partition>:s3:::<bucket>）、wildcard を含まない IAM role の ARN、alias/ で始まる鍵の alias の名前にしてください。"
  }
}

variable "identity_center_member_account_ids" {
  description = "メンバーアカウントの env から ID への対応（`organization-baseline` の `account_ids`）。`identity_center_instance_arn` を渡すときだけ空でない値を渡せる。Identity Center の割当の Resource を、管理アカウントとこのアカウントに限る。"
  type        = map(string)
  default     = {}
  nullable    = false

  validation {
    condition     = alltrue([for k, v in var.identity_center_member_account_ids : contains(["dev", "stg", "prd", "security", "log-archive"], k) && can(regex("^[0-9]{12}$", v))])
    error_message = "identity_center_member_account_ids は、メンバーの env（dev / stg / prd / security / log-archive）から12桁のアカウント ID への対応にしてください。"
  }
}

variable "organization" {
  description = "組織 ID と、Root・管理アカウント・メンバーアカウント・OU・policy の ARN と、policy の型の集合（`organization-baseline` の `organization`）。管理アカウント（`admin`）では必須で、ほかでは渡さない。既存の OU・アカウント・Organizations policy の読み取りを、これらの完全な ARN で与える。"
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

  validation {
    condition     = (var.env == "admin") == (var.organization != null)
    error_message = "organization は管理アカウント（env が admin）でだけ、必ず渡してください。"
  }

  validation {
    # 欠けた集合や崩れた ARN で式が失敗しても、拒否として扱う。
    condition = var.organization == null || try(
      can(regex("^o-[a-z0-9]{10}$", var.organization.id))
      && can(regex("^arn:aws[a-z-]*:organizations::[0-9]{12}:root/${var.organization.id}/r-[0-9a-z]{4}$", var.organization.root_arn))
      && can(regex("^arn:aws[a-z-]*:organizations::([0-9]{12}):account/${var.organization.id}/([0-9]{12})$", var.organization.management_account_arn))
      && alltrue([for a in values(var.organization.member_account_arns) : can(regex("^arn:aws[a-z-]*:organizations::[0-9]{12}:account/${var.organization.id}/[0-9]{12}$", a))])
      && alltrue([for a in values(var.organization.organizational_unit_arns) : can(regex("^arn:aws[a-z-]*:organizations::[0-9]{12}:ou/${var.organization.id}/ou-[0-9a-z]{4}-[0-9a-z]{8}$", a))])
      && alltrue([for a in values(var.organization.policy_arns) : can(regex("^arn:aws[a-z-]*:organizations::[0-9]{12}:policy/${var.organization.id}/(service_control_policy|resource_control_policy|declarative_policy_ec2|guardduty_policy|inspector_policy)/p-[0-9a-z_]{8,10}$", a))])
      && alltrue([for t in var.organization.policy_types : contains(["SERVICE_CONTROL_POLICY", "RESOURCE_CONTROL_POLICY", "DECLARATIVE_POLICY_EC2", "GUARDDUTY_POLICY", "INSPECTOR_POLICY"], t)]),
      false,
    )
    error_message = "organization の ARN は、それぞれ同じ組織 ID の Organizations の root・account・ou・policy の ARN にし、ID は決定21 の境界の形（組織 ID は o- と10文字、Root ID は r- と4文字、OU ID は ou- と4文字・8文字、policy ID は p- と8〜10文字）に、policy の型は organization-baseline が使う5つ（SCP・RCP・EC2 の declarative policy・GuardDuty と Inspector の policy）にしてください（deployment-identity/ADR-0201 決定21）。"
  }

  validation {
    condition = var.organization == null || try(
      alltrue([for k in keys(var.organization.organizational_unit_arns) : contains(["Security", "Workloads", "Prod", "NonProd"], k)])
      && alltrue([for k in keys(var.organization.member_account_arns) : contains(["dev", "stg", "prd", "security", "log-archive"], k)])
      && length(var.organization.policy_arns) <= 24,
      false,
    )
    error_message = "organization の OU は organization-baseline の4つ（Security・Workloads・Prod・NonProd）、メンバーは5つの env、policy は24件までにしてください（deployment-identity/ADR-0201 決定21 の境界）。"
  }

  validation {
    condition = var.organization == null || try(length(distinct([
      for a in concat(
        [var.organization.root_arn, var.organization.management_account_arn],
        values(var.organization.member_account_arns), values(var.organization.organizational_unit_arns), values(var.organization.policy_arns),
      ) : regex("^(arn:[^:]+:organizations::[0-9]{12}):", a)[0]
    ])) == 1, false)
    error_message = "organization の ARN は、すべて同じ partition と管理アカウントのものにしてください。"
  }

  validation {
    condition     = var.organization == null || try(regex("^arn:[^:]+:organizations::([0-9]{12}):account/[^/]+/([0-9]{12})$", var.organization.management_account_arn)[0] == regex("^arn:[^:]+:organizations::([0-9]{12}):account/[^/]+/([0-9]{12})$", var.organization.management_account_arn)[1], false)
    error_message = "organization の management_account_arn の末尾は、ARN の管理アカウントの ID にしてください。"
  }
}

variable "management_account_id" {
  description = "管理アカウントの ID。メンバーアカウント（env が `admin` でない）の identity root が、組織の data source（DescribeOrganization）で読んで渡す。workload の plan と apply の role と apply-identity の role に、管理アカウントが RAM で共有するアカウントの ID の一覧の parameter の、完全な ARN の `ssm:GetParameter` を与える（repository-wide/ADR-0605 決定5）。null なら与えない。管理アカウントでは渡さない。 env が `security` のときは必ず渡す。security の apply の role の組織の trail の StartLogging・UpdateTrail・GetTrailStatus・ListTags の Resource を、この ID の完全な ARN にする（CreateTrail と DescribeTrails は別の文。deployment-identity/ADR-0201 決定13）。"
  type        = string
  default     = null

  validation {
    condition     = var.management_account_id == null || can(regex("^[0-9]{12}$", var.management_account_id))
    error_message = "management_account_id は12桁のアカウント ID にしてください。"
  }

  validation {
    condition     = var.env != "admin" || var.management_account_id == null
    error_message = "management_account_id は管理アカウント（env が admin）では渡さないでください。"
  }

  validation {
    condition     = var.env != "security" || var.management_account_id != null
    error_message = "management_account_id は、env が security のとき必ず渡してください（組織の trail の ARN を組む）。"
  }
}

variable "organization_id" {
  description = "組織の ID（`o-` で始まる）。env が `security` のときだけ、必ず渡す。security の identity root が、組織の data source（DescribeOrganization）で読んで渡す。security-tooling の boundary の、組織の trail の CloudWatch Logs への配送の log stream を、組織の trail の stream 名の接頭辞 `<組織の ID>_` に限る（deployment-identity/ADR-0201 決定15）。"
  type        = string
  default     = null

  validation {
    condition     = var.organization_id == null || can(regex("^o-[a-z0-9]{10,32}$", var.organization_id))
    error_message = "organization_id は組織の ID（o- と10-32文字の英小文字か数字）にしてください。"
  }

  validation {
    condition     = (var.env == "security") == (var.organization_id != null)
    error_message = "organization_id は、env が security のときだけ、必ず渡してください。"
  }
}

variable "log_archive_account_id" {
  description = "log-archive のアカウントの ID（`organization-baseline` の `account_ids` の `log-archive`）。workload の plan と apply の role に、そのアカウントの鍵の `kms:DescribeKey` を与える。account-baseline が Config の配信先の鍵の ARN を、security では security-tooling が組織の trail の配信先の鍵の ARN を、alias の ARN から引くためである。null なら与えない。"
  type        = string
  default     = null

  validation {
    condition     = var.log_archive_account_id == null || can(regex("^[0-9]{12}$", var.log_archive_account_id))
    error_message = "log_archive_account_id は12桁のアカウント ID にしてください。"
  }
}

variable "ops_ledger_key_lookup" {
  description = "ops-migrate の role の段（deployment-identity/ADR-0201 決定24）。true（段2）なら、log-archive の記録の鍵の alias の ARN（`arn:<partition>:kms:<region>:<ops_ledger_key_account_id>:alias/<project>-log-archive-ops-ledger`）から記録の鍵を引き、ops-migrate の role に、その鍵の完全な ARN を名指す鍵の文を置く。false（段1）なら鍵を引かず、鍵の文を置かない（log-archive の外の env では、記録の鍵の暗号化を伴う書き込みと読み取りが拒まれる）。true は、env が log-archive でなく、ops_ledger_key_account_id を渡すときに限る（log-archive の role は記録の鍵の Key Policy が名指す）。"
  type        = bool
  default     = false
  nullable    = false

  validation {
    # log_archive_account_id を参照しない。管理アカウントでは組織の変更が残る plan で、鍵の読みが apply へ延びる（決定24）。
    condition     = !var.ops_ledger_key_lookup || (var.env != "log-archive" && var.ops_ledger_key_account_id != null)
    error_message = "ops_ledger_key_lookup を true にできるのは、env が log-archive でなく、ops_ledger_key_account_id を渡すときだけです。log-archive の role は記録の鍵の Key Policy が名指します。"
  }
}

variable "ops_ledger_key_account_id" {
  description = "段2（ops_ledger_key_lookup が true）で記録の鍵の alias の ARN を組む、log-archive のアカウントの ID（deployment-identity/ADR-0201 決定24、repository-wide/ADR-0605 決定10）。鍵を探すことにだけ使い、返った鍵の ARN のアカウントは log_archive_account_id と照らす。メンバーアカウントの identity root は log_archive_account_id と同じ値を、管理アカウントの identity root はアカウントの ID の一覧の parameter から読んだ値を渡す。段1 では null でよい。"
  type        = string
  default     = null

  validation {
    condition     = var.ops_ledger_key_account_id == null || can(regex("^[0-9]{12}$", var.ops_ledger_key_account_id))
    error_message = "ops_ledger_key_account_id は12桁のアカウント ID にしてください。"
  }
}

variable "ops_topic_deletions" {
  description = "ops-migrate の移行が消す SNS Topic の名前（deployment-identity/ADR-0201 決定24 の書き込みの操作）。ops-apply の role に、自分のアカウントの provider の region のこれらの Topic の完全な ARN への `sns:DeleteTopic` を置く。空なら置かない。名前は `<project>-<env>-` で始め、Terraform が置く Topic の名前とどちら向きにも前方一致させず、英数字と `-`・`_` だけの256文字以下で、10件以下にする。"
  type        = list(string)
  default     = []
  nullable    = false

  validation {
    condition     = length(var.ops_topic_deletions) <= 10 && length(distinct(var.ops_topic_deletions)) == length(var.ops_topic_deletions) && alltrue([for n in var.ops_topic_deletions : can(regex("^[A-Za-z0-9_-]{1,256}$", n)) && startswith(n, "${var.project}-${var.env}-") && length(n) > length("${var.project}-${var.env}-") && !startswith(n, "${var.project}-${var.env}-ops-notification") && !startswith("${var.project}-${var.env}-ops-notification", n)])
    error_message = "ops_topic_deletions は10件以下の重複の無い Topic の名前にし、それぞれ `<project>-<env>-` で始めてその後ろを空にせず、Terraform が置く Topic（`<project>-<env>-ops-notification` ほか）の名前とどちら向きにも前方一致させず、英数字と `-`・`_` だけの256文字以下にしてください。"
  }
}

variable "provision_service" {
  description = "サービス基盤のリポジトリへの払い出しの CI の4つの role・役割ごとの boundary・契約の parameter と、払い出しを作り設定する apply-identity の role の権限を置くか（deployment-identity/ADR-0003 決定8）。true は env が dev・stg・prd のどれかで、service を渡すときに限る。同じ identity root の state-backend の provision_service と同じ値を渡す。"
  type        = bool
  nullable    = false

  validation {
    condition     = !var.provision_service || contains(["dev", "stg", "prd"], var.env)
    error_message = "provision_service を true にできるのは、env が dev・stg・prd のときだけです。"
  }
}

variable "service" {
  description = "払い出しの入力（deployment-identity/ADR-0003）。github はサービス基盤のリポジトリと所有者の名前と ID（ワイルドカードを含めない）、bucket_names と key_alias_names は state-backend の出力 service_bucket_names・service_key_alias_names、contract_version は払い出しの契約の版（transfer を渡さないとき 2、渡すとき 3）、registry_project はサービス基盤のリポジトリが新しく作る image-registry の project の token（所有者が割り当てる。英小文字と数字の1〜20文字で、本リポジトリの project と異なる。deployment-identity/ADR-0003 決定7）、state_keys は払い出しの契約の state の object の key（state-backend の service.state_keys と同じ値）、transfer は本リポジトリからサービス基盤のリポジトリへ引き継ぐ既存の資源（省略できる。key_id は引き継ぐ共有鍵の ID、repositories は引き継ぐ repository の論理名。deployment-identity/ADR-0003 決定7・8）。provision_service が true なら必ず渡し、false なら渡さない。"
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
    transfer = optional(object({
      key_id       = string
      repositories = set(string)
    }))
  })
  default = null

  validation {
    condition     = (var.service != null) == var.provision_service
    error_message = "service は provision_service が true のときだけ、必ず渡してください。"
  }

  validation {
    condition = var.service == null ? true : (
      can(regex("^[A-Za-z0-9-]+$", var.service.github.owner)) && can(regex("^[0-9]+$", var.service.github.owner_id)) &&
      can(regex("^[A-Za-z0-9_.-]+$", var.service.github.repository)) && can(regex("^[0-9]+$", var.service.github.repository_id))
    )
    error_message = "service.github の owner と repository は名前（ワイルドカードを含めない）、owner_id と repository_id は数字にしてください。"
  }

  validation {
    condition     = var.service == null ? true : can(regex("^[a-z0-9]{1,20}$", var.service.registry_project))
    error_message = "service.registry_project は英小文字と数字の1〜20文字にしてください（image-registry の project の形）。"
  }
  # 権限と boundary はこの token から範囲を組むので、本リポジトリの範囲に重ならないことを、資源を作る前に見る。
  validation {
    condition     = var.service == null ? true : var.service.registry_project != var.project
    error_message = "service.registry_project は、project と同じにしないでください。"
  }

  validation {
    condition     = var.service == null ? true : can(regex("^[1-9][0-9]*$", var.service.contract_version))
    error_message = "service.contract_version は正の整数の文字列にしてください。"
  }

  # 名前と key は IAM の Resource へそのまま展開するので、ワイルドカードと policy 変数の文字を受けない。
  validation {
    condition = var.service == null ? true : alltrue(concat(
      [for n in values(var.service.bucket_names) : can(regex("^[a-z0-9][a-z0-9.-]{1,61}[a-z0-9]$", n))],
      [for n in values(var.service.key_alias_names) : can(regex("^alias/[A-Za-z0-9/_-]+$", n)) && !startswith(n, "alias/aws/")],
    ))
    error_message = "service.bucket_names は S3 の Bucket の名前、service.key_alias_names は alias/ で始まる名前（alias/aws/ を除く）にし、ワイルドカードを含めないでください。"
  }

  validation {
    condition     = var.service == null ? true : length(var.service.state_keys) >= 1 && alltrue([for k in var.service.state_keys : can(regex("^([A-Za-z0-9_.-]+/)*[A-Za-z0-9_.-]+\\.tfstate$", k))])
    error_message = "service.state_keys に1つ以上の key を渡し、key は / で始めず、ワイルドカードと IAM の policy 変数の文字を含めず、空の区切り（//）を作らず、.tfstate で終わる形にしてください。"
  }

  # 鍵の ID と論理名は IAM の Resource へそのまま展開するので、ワイルドカードを含む値を受けない（deployment-identity/ADR-0003 決定7）。
  validation {
    condition     = try(var.service.transfer, null) == null ? true : can(regex("^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$", var.service.transfer.key_id))
    error_message = "service.transfer.key_id は、単一リージョンの KMS の鍵の ID（小文字の UUID。alias・ARN・mrk- の鍵を除く）にしてください。"
  }

  validation {
    condition     = try(var.service.transfer, null) == null ? true : var.service.transfer.repositories != null && length(var.service.transfer.repositories) >= 1 && alltrue([for k in var.service.transfer.repositories : length(k) <= 20 && can(regex("^[a-z0-9]+(-[a-z0-9]+)*$", k))])
    error_message = "service.transfer.repositories に1件以上の論理名を渡し、論理名は image-registry の repositories のキーと同じく小文字・数字・ハイフンだけの20文字以内で、先頭と末尾を小文字か数字にしてください。"
  }

  # 版 "2" は引継ぎの無い払い出し、版 "3" はその env の引継ぎの権限を払い出した版（deployment-identity/ADR-0003 決定4、repository-wide/ADR-0605
  # 決定8）。transfer の有無と版を両向きに対にする。
  validation {
    condition     = var.service == null ? true : var.service.contract_version == (try(var.service.transfer, null) == null ? "2" : "3")
    error_message = "service.contract_version は、service.transfer を渡さないときは 2、渡すときは 3 にしてください。"
  }

  validation {
    condition     = try(var.service.transfer.repositories, null) == null ? true : length(var.service.transfer.repositories) == 1
    error_message = "service.transfer.repositories の論理名は1件にしてください。引き継ぐ論理名ごとに組の文が伸び、入力の境界で、資源の role の boundary を 6,000 文字以下に、共有の push の role 専用の boundary を 5,529 文字以下に収められるのは1件までです（deployment-identity/ADR-0003 決定5、ADR-0201 決定21）。"
  }
}

variable "service_state_key_arn" {
  description = "払い出した state の鍵の ARN（state-backend の出力 service_state_key_arn）。契約の parameter と引き渡しの値にだけ載せ、role・boundary・inline policy は参照しない（鍵の Key Policy がそれらの role を名指すため、参照すると依存が循環する）。provision_service が true なら必ず渡し、false なら渡さない。"
  type        = string
  default     = null

  validation {
    condition     = (var.service_state_key_arn != null) == var.provision_service
    error_message = "service_state_key_arn は provision_service が true のときだけ、必ず渡してください。"
  }

  validation {
    condition     = var.service_state_key_arn == null ? true : can(regex("^arn:aws[a-z-]*:kms:[a-z0-9-]+:[0-9]{12}:key/[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$", var.service_state_key_arn))
    error_message = "service_state_key_arn は、単一リージョンの KMS の鍵の ARN（alias と mrk- の鍵を除く）にしてください。"
  }
}

variable "audit_evidence_sources" {
  description = "log-archive の audit-evidence の保管庫へ複製する送信元（deployment-identity/ADR-0201 決定15）。`config_account_ids` は AWS Config が配信するアカウントの ID の集合（空でよい）、`guardduty_finding_account_ids` は GuardDuty が書き出す finding の所属アカウントの ID の集合（空でよい。構成するときは委任管理者を含み、平常時は audit-evidence の `writers.guardduty.finding_account_ids` と同じ集合、finding のアカウントを外す途中はその集合を含む集合）。2つの集合はそれぞれ独立に0件以上16件以下とし、GuardDuty は委任管理者も1件に数える。退役中は identity root が渡す集合（workload root が先に外した ID を含む）で数える。この上限は、最も長い入力でも、2つの boundary と、GuardDuty の alarm の ARN を列挙する `-ci-apply-audit-evidence-2`・`-ci-apply-audit-evidence-read-2` を 5,529 文字以下に収めるためのもの（16件で最も長い `-read-2` は 5,000 文字、18件で 5,529 文字を超える。deployment-identity/ADR-0201 決定21）。audit-evidence の Config 用と GuardDuty 用の boundary の、受けの Bucket と保管庫の複製の Resource をこの値から組む。env が `log-archive` のときは必須で、ほかの env では渡さない。"
  type = object({
    config_account_ids            = set(string)
    guardduty_finding_account_ids = set(string)
  })
  default = null

  validation {
    condition     = (var.env == "log-archive") == (var.audit_evidence_sources != null)
    error_message = "audit_evidence_sources は、env が log-archive のときは渡し、ほかの env では渡さないでください。"
  }

  validation {
    condition     = var.audit_evidence_sources == null || try(var.audit_evidence_sources.config_account_ids != null && alltrue([for a in var.audit_evidence_sources.config_account_ids : can(regex("^[0-9]{12}$", a))]), false)
    error_message = "audit_evidence_sources.config_account_ids は、12桁のアカウント ID の集合（空でよい）にしてください。null は渡せません。"
  }

  validation {
    condition     = var.audit_evidence_sources == null || try(var.audit_evidence_sources.guardduty_finding_account_ids != null && alltrue([for a in var.audit_evidence_sources.guardduty_finding_account_ids : can(regex("^[0-9]{12}$", a))]), false)
    error_message = "audit_evidence_sources.guardduty_finding_account_ids は、12桁のアカウント ID の集合（空でよい）にしてください。null は渡せません。"
  }

  validation {
    condition     = var.audit_evidence_sources == null || try(length(var.audit_evidence_sources.config_account_ids) <= 16, true)
    error_message = "audit_evidence_sources.config_account_ids は16件以下にしてください。最も長い入力でも、Config 用の boundary と audit-evidence の policy を 5,529 文字以下に収めるための上限です（deployment-identity/ADR-0201 決定21）。"
  }

  validation {
    condition     = var.audit_evidence_sources == null || try(length(var.audit_evidence_sources.guardduty_finding_account_ids) <= 16, true)
    error_message = "audit_evidence_sources.guardduty_finding_account_ids は委任管理者と、identity root が外していない退役中の ID を含めて16件以下にしてください。最も長い入力でも、GuardDuty 用の boundary と、alarm の ARN を列挙する -ci-apply-audit-evidence-2・-read-2 を 5,529 文字以下に収めるための上限です（deployment-identity/ADR-0201 決定21）。"
  }
}

variable "image_registry_repositories" {
  description = "image-registry の repository の論理名の集合（deployment-identity/ADR-0201 決定13）。同じ env の workload root が image-registry の `repositories` に渡すキーと同じ集合で、repository `<project>-<env>/<論理名>` と push の role `<project>-<env>-ecr-publish-<論理名>` の完全な ARN をこの値から組む。env が dev・stg・prd のときだけ渡す（空でよい）。空のときは image-registry の管理と読み取りの policy を作らない。"
  type        = set(string)
  default     = []
  nullable    = false

  validation {
    condition     = contains(["dev", "stg", "prd"], var.env) || length(var.image_registry_repositories) == 0
    error_message = "image_registry_repositories は、env が dev・stg・prd のときだけ渡してください。"
  }

  validation {
    condition     = alltrue([for k in var.image_registry_repositories : length(k) <= 20 && can(regex("^[a-z0-9]+(-[a-z0-9]+)*$", k))])
    error_message = "image_registry_repositories の論理名は、image-registry の repositories のキーと同じく小文字・数字・ハイフンだけの20文字以内で、先頭と末尾を小文字か数字にしてください。"
  }

  validation {
    condition     = length(var.image_registry_repositories) <= 24
    error_message = "image_registry_repositories の論理名は24件以下にしてください。push の role の書き込みの対の文は8件ずつ3枚の頁に置き、apply の role の managed policy は10枚までなので、25件以上は置けません（deployment-identity/ADR-0201 決定17・21）。"
  }
}
