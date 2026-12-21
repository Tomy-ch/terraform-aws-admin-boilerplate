mock_provider "aws" {
  # attachment の policy_arn は ARN の形を検証するので、mock の policy の ARN を ARN の形にする。
  mock_resource "aws_iam_policy" {
    defaults = { arn = "arn:aws:iam::123456789012:policy/mock" }
  }
  mock_data "aws_caller_identity" {
    defaults = { account_id = "123456789012" }
  }
  mock_data "aws_region" {
    defaults = { region = "ap-northeast-1" }
  }
  mock_data "aws_partition" {
    defaults = { partition = "aws" }
  }
}

variables {
  name_prefix                  = "tabp-admin"
  env                          = "admin"
  github                       = { owner = "octo-org", owner_id = "123456", repository = "octo-repo", repository_id = "456789" }
  state_bucket_arn             = "arn:aws:s3:::tabp-admin-tfstate-123456789012-ap-northeast-1-an"
  state_key_arn                = "arn:aws:kms:ap-northeast-1:123456789012:key/1234abcd-12ab-34cd-56ef-1234567890ab"
  output_key_arn               = "arn:aws:kms:ap-northeast-1:123456789012:key/5678abcd-12ab-34cd-56ef-1234567890ab"
  plan_output_bucket_arn       = "arn:aws:s3:::tabp-admin-tfplan-123456789012-ap-northeast-1-an"
  apply_output_bucket_arn      = "arn:aws:s3:::tabp-admin-tfapply-123456789012-ap-northeast-1-an"
  break_glass_arns             = ["arn:aws:iam::123456789012:user/break-glass/break-glass-1", "arn:aws:iam::123456789012:user/break-glass/break-glass-2", "arn:aws:iam::123456789012:group/break-glass/break-glass", "arn:aws:iam::123456789012:role/break-glass/tabp-break-glass"]
  bootstrap_read_role          = { name = "tabp-bootstrap-read", path = "/bootstrap/" }
  bootstrap_member_account_ids = { dev = "111111111111" }
  # 組織の構成物の ARN（organization-baseline の出力）。policy の長さを実際の件数で測るため、OU・アカウント・policy をそろえる。
  organization = {
    id                     = "o-exampleorg"
    root_arn               = "arn:aws:organizations::123456789012:root/o-exampleorg/r-ab12"
    management_account_arn = "arn:aws:organizations::123456789012:account/o-exampleorg/123456789012"
    member_account_arns = {
      "security"    = "arn:aws:organizations::123456789012:account/o-exampleorg/111111111111"
      "log-archive" = "arn:aws:organizations::123456789012:account/o-exampleorg/222222222222"
      "dev"         = "arn:aws:organizations::123456789012:account/o-exampleorg/333333333333"
      "stg"         = "arn:aws:organizations::123456789012:account/o-exampleorg/444444444444"
      "prd"         = "arn:aws:organizations::123456789012:account/o-exampleorg/555555555555"
    }
    organizational_unit_arns = {
      "Security"  = "arn:aws:organizations::123456789012:ou/o-exampleorg/ou-ab12-sec00001"
      "Workloads" = "arn:aws:organizations::123456789012:ou/o-exampleorg/ou-ab12-wrk00001"
      "Prod"      = "arn:aws:organizations::123456789012:ou/o-exampleorg/ou-ab12-prd00001"
      "NonProd"   = "arn:aws:organizations::123456789012:ou/o-exampleorg/ou-ab12-npd00001"
    }
    policy_arns = {
      "data-perimeter-org-principals"  = "arn:aws:organizations::123456789012:policy/o-exampleorg/service_control_policy/p-00000001"
      "data-perimeter-prod-principals" = "arn:aws:organizations::123456789012:policy/o-exampleorg/service_control_policy/p-00000002"
      "data-perimeter-prod-resources"  = "arn:aws:organizations::123456789012:policy/o-exampleorg/resource_control_policy/p-00000003"
      "deny-baseline-stop"             = "arn:aws:organizations::123456789012:policy/o-exampleorg/service_control_policy/p-00000004"
      "deny-bootstrap-role"            = "arn:aws:organizations::123456789012:policy/o-exampleorg/service_control_policy/p-00000005"
      "deny-detection-stop"            = "arn:aws:organizations::123456789012:policy/o-exampleorg/service_control_policy/p-00000006"
      "deny-enable-region"             = "arn:aws:organizations::123456789012:policy/o-exampleorg/service_control_policy/p-00000007"
      "deny-iam-user"                  = "arn:aws:organizations::123456789012:policy/o-exampleorg/service_control_policy/p-00000009"
      "deny-leave-and-close"           = "arn:aws:organizations::123456789012:policy/o-exampleorg/service_control_policy/p-00000010"
      "deny-root-user"                 = "arn:aws:organizations::123456789012:policy/o-exampleorg/service_control_policy/p-00000011"
      "deny-state-write"               = "arn:aws:organizations::123456789012:policy/o-exampleorg/service_control_policy/p-00000012"
      "ec2-defaults"                   = "arn:aws:organizations::123456789012:policy/o-exampleorg/declarative_policy_ec2/p-00000013"
      "guardduty-enablement"           = "arn:aws:organizations::123456789012:policy/o-exampleorg/guardduty_policy/p-00000014"
      "inspector-scans"                = "arn:aws:organizations::123456789012:policy/o-exampleorg/inspector_policy/p-00000015"
      "protect-governance-roles"       = "arn:aws:organizations::123456789012:policy/o-exampleorg/service_control_policy/p-00000016"
      "protect-log-vault"              = "arn:aws:organizations::123456789012:policy/o-exampleorg/resource_control_policy/p-00000017"
    }
    policy_types = ["DECLARATIVE_POLICY_EC2", "GUARDDUTY_POLICY", "INSPECTOR_POLICY", "RESOURCE_CONTROL_POLICY", "SERVICE_CONTROL_POLICY"]
  }
  # policy_length の境界が選ぶ partition と region の候補。provider が partition を解決する一覧（aws-sdk-go-base の
  # endpoints）の写しである。module は宣言しない。上流とのずれは `make partitions-drift` が報告する。
  aws_partitions = {
    "aws" = [
      "af-south-1", "ap-east-1", "ap-east-2", "ap-northeast-1", "ap-northeast-2", "ap-northeast-3", "ap-south-1",
      "ap-south-2", "ap-southeast-1", "ap-southeast-2", "ap-southeast-3", "ap-southeast-4", "ap-southeast-5",
      "ap-southeast-6", "ap-southeast-7", "ca-central-1", "ca-west-1", "eu-central-1", "eu-central-2", "eu-north-1",
      "eu-south-1", "eu-south-2", "eu-west-1", "eu-west-2", "eu-west-3", "il-central-1", "me-central-1", "me-south-1",
      "mx-central-1", "sa-east-1", "us-east-1", "us-east-2", "us-west-1", "us-west-2",
    ]
    "aws-cn"     = ["cn-north-1", "cn-northwest-1"]
    "aws-eusc"   = ["eusc-de-east-1"]
    "aws-iso"    = ["us-iso-east-1", "us-iso-west-1"]
    "aws-iso-b"  = ["us-isob-east-1", "us-isob-west-1"]
    "aws-iso-e"  = ["eu-isoe-west-1"]
    "aws-iso-f"  = ["us-isof-east-1", "us-isof-south-1"]
    "aws-us-gov" = ["us-gov-east-1", "us-gov-west-1"]
  }
  provision_service = false
}

# mock の ARN は実物より短いので、入力が許す最も長い値（33文字の project と log-archive、63文字の Bucket、
# 最長の組成の break-glass）と、それに対応する長さの ARN を与えて数える。role の ARN は名前から組むので、
# partition と name_prefix から長さが決まる。partition と region は、aws_partitions の中で最も長いものを組を問わずに
# 合わせる。この組は AWS に無い。policies.tf と main.tf は partition と region を ARN の文字列に埋め込むか、aws の
# partition にだけ文を置くかなので、aws の最長の組も policy_length_aws・policy_length_outside_admin_aws で測り、
# 上限は4つの run のどれでも見る。そうでない使い方を入れたら、この2組が最長である前提は崩れる。
# aws の組の region は、既定で有効な集合の内で最も長いもの（ap-southeast-2）にする。opt-in の region では、使うリージョンが
# us-east-1 だけになり、Config と委任管理者の Deny が短くなる。
# 名前は IAM の上限（user・role 64文字、group 128文字）。組成は README の break_glass_arns の行が持つ。
# どの run も role 名が最も長くなる log-archive の name_prefix を使う。
run "policy_length" {
  command = apply
  # 前の run の state を引き継ぐと、作成済みの OIDC provider に override が効かず、mock の短い ARN で数えてしまう。
  # 以降の policy_length* の run も、同じ理由で state_key を run ごとに分ける。
  state_key = "policy_length"

  variables {
    # 組織の構成物の ARN。決定21 の入力 organization の境界の最長（policy 24・OU 4・メンバー 5、policy は ID が10文字で型の名前が最も長いもの）で長さを測る。
    organization = {
      id                       = "o-0000000001"
      root_arn                 = "arn:aws-us-gov:organizations::123456789012:root/o-0000000001/r-0001"
      management_account_arn   = "arn:aws-us-gov:organizations::123456789012:account/o-0000000001/123456789012"
      member_account_arns      = { for i, e in ["dev", "stg", "prd", "security", "log-archive"] : e => format("arn:aws-us-gov:organizations::123456789012:account/o-0000000001/%012d", i + 31) }
      organizational_unit_arns = { for i, n in ["Security", "Workloads", "Prod", "NonProd"] : n => format("arn:aws-us-gov:organizations::123456789012:ou/o-0000000001/ou-0001-%08d", i + 1) }
      policy_arns              = { for i in range(24) : format("p%02d", i) => format("arn:aws-us-gov:organizations::123456789012:policy/o-0000000001/resource_control_policy/p-%010d", i + 1) }
      policy_types             = ["DECLARATIVE_POLICY_EC2", "GUARDDUTY_POLICY", "INSPECTOR_POLICY", "RESOURCE_CONTROL_POLICY", "SERVICE_CONTROL_POLICY"]
    }
    log_archive_account_id = format("%012d", 21)
    env                    = "admin"
    name_prefix            = "abcdefghijklmnopqrstuvwxyz0123456-log-archive"
    bootstrap_read_role    = { name = format("b%063d", 5), path = format("/%064d/", 6) }
    # 引き受けと Identity Center の割当の Resource はアカウントごとなので、5つの env に別の ID を置く。
    bootstrap_member_account_ids       = { for i, e in ["dev", "stg", "prd", "security", "log-archive"] : e => format("%012d", i + 1) }
    identity_center_instance_arn       = format("arn:aws-us-gov:sso:::instance/ssoins-%016d", 7)
    identity_center_member_account_ids = { for i, e in ["dev", "stg", "prd", "security", "log-archive"] : e => format("%012d", i + 11) }
    state_bucket_arn                   = format("arn:aws-us-gov:s3:::%063d", 1)
    state_key_arn                      = "arn:aws-us-gov:kms:us-isof-south-1:123456789012:key/1234abcd-12ab-34cd-56ef-1234567890ab"
    output_key_arn                     = "arn:aws-us-gov:kms:us-isof-south-1:123456789012:key/5678abcd-12ab-34cd-56ef-1234567890ab"
    plan_output_bucket_arn             = format("arn:aws-us-gov:s3:::%063d", 2)
    apply_output_bucket_arn            = format("arn:aws-us-gov:s3:::%063d", 3)
    break_glass_arns = [
      format("arn:aws-us-gov:iam::123456789012:user/break-glass/%064d", 1),
      format("arn:aws-us-gov:iam::123456789012:group/break-glass/%0128d", 2),
      format("arn:aws-us-gov:iam::123456789012:group/break-glass/%0128d", 3),
      format("arn:aws-us-gov:iam::123456789012:role/break-glass/r%063d", 4),
    ]
    # report の Bucket の名前は63文字、role と alias は project が13文字のときの名前（organization-baseline の internal/ec2-report）。
    ec2_report = {
      bucket_arn     = format("arn:aws-us-gov:s3:::%063d", 4)
      role_arn       = "arn:aws-us-gov:iam::123456789012:role/ec2-report/abcdefghijklm-ec2-report"
      key_alias_name = "alias/abcdefghijklm-ec2-report"
    }
  }

  override_data {
    target = data.aws_partition.current
    values = { partition = "aws-us-gov" }
  }
  override_data {
    target = data.aws_region.current
    values = { region = "us-isof-south-1" }
  }
  override_resource {
    target = aws_iam_openid_connect_provider.github
    values = { arn = "arn:aws-us-gov:iam::123456789012:oidc-provider/token.actions.githubusercontent.com" }
  }

  assert {
    condition = (
      contains(keys(var.aws_partitions), data.aws_partition.current.partition) &&
      length(data.aws_partition.current.partition) == max([for p in keys(var.aws_partitions) : length(p)]...)
    )
    error_message = "境界の入力の partition が、aws_partitions の中で最も長いものになっていません。"
  }

  assert {
    condition = (
      contains(flatten(values(var.aws_partitions)), data.aws_region.current.region) &&
      length(data.aws_region.current.region) == max([for r in flatten(values(var.aws_partitions)) : length(r)]...)
    )
    error_message = "境界の入力の region が、aws_partitions の中で最も長いものになっていません。"
  }

  assert {
    condition = alltrue([
      for a in [var.state_bucket_arn, var.plan_output_bucket_arn, var.apply_output_bucket_arn, aws_iam_openid_connect_provider.github.arn] :
      startswith(a, "arn:${data.aws_partition.current.partition}:")
    ])
    error_message = "境界の入力の Bucket か OIDC provider の ARN が、境界の partition のものになっていません。"
  }

  assert {
    condition = alltrue([
      for a in [var.state_bucket_arn, var.plan_output_bucket_arn, var.apply_output_bucket_arn] :
      length(trimprefix(a, "arn:${data.aws_partition.current.partition}:s3:::")) == 63
    ])
    error_message = "境界の入力の長さが、Bucket 名の 63 文字になっていません。"
  }

  assert {
    condition = (
      length([for a in var.break_glass_arns : a if strcontains(a, ":group/")]) == 2 &&
      length([for a in var.break_glass_arns : a if strcontains(a, ":user/")]) == 1 &&
      length([for a in var.break_glass_arns : a if strcontains(a, ":role/")]) == 1 &&
      alltrue([for a in var.break_glass_arns : length(element(split("/", a), 2)) == (strcontains(a, ":group/") ? 128 : 64)])
    )
    error_message = "境界の入力の break-glass が、admin で最も長い組成（名前が上限の group 2つと user・role）になっていません。"
  }

  assert {
    condition = (
      length(var.bootstrap_member_account_ids) == 5 && length(var.bootstrap_read_role.name) == 64 && length(var.bootstrap_read_role.path) == 66 &&
      length(one([for s in jsondecode(aws_iam_role_policy.this["plan"].policy).Statement : s.Resource if s.Sid == "AssumeBootstrapReadRoles"])) == 5 &&
      length(one([for s in jsondecode(aws_iam_policy.members[0].policy).Statement : s.Resource if s.Sid == "AssumeBootstrapAccessRoles"])) == 5
    )
    error_message = "境界の入力の立ち上げが、5つのメンバーの env の別々のアカウントと、上限の長さの読み取りの role の名前と path になっていないか、引き受けの Resource が5つではありません。"
  }

  assert {
    condition = (
      strcontains(aws_iam_policy.members[0].policy, format("stackset-target/r%063d:*", 4)) &&
      strcontains(aws_iam_policy.governance_read[0].policy, format("stackset/r%063d:*", 4))
    )
    error_message = "長さを測る文書に、break-glass の StackSet の文が入っていません。"
  }

  assert {
    condition     = length(aws_iam_role.this["unlock_identity"].name) == 64
    error_message = "境界の入力で、最も長い role 名が IAM の上限の 64 文字になっていません。"
  }

  assert {
    condition     = alltrue(concat([for a in flatten([for s in concat(jsondecode(aws_iam_policy.manage.policy).Statement, jsondecode(aws_iam_role_policy.apply_identity.policy).Statement) : s.Condition.ArnEquals["iam:PolicyARN"] if contains(["AttachApplyWorkloadPolicy", "AttachPlanReadPolicy", "AttachApplyIdentityPolicies"], try(s.Sid, ""))]) : length(element(split("/", a), 1)) <= 128], [for p in values(aws_iam_policy.boundary) : length(p.name) <= 128]))
    error_message = "境界の入力で、CI の customer managed policy の名前が IAM の上限の 128 文字を超えています。"
  }

  assert {
    condition     = length(aws_iam_role_policy.this) == 7
    error_message = "apply-identity 以外の role の inline policy の数が7つではありません。測る policy を見直してください。"
  }

  assert {
    condition     = alltrue([for p in values(aws_iam_role_policy.this) : length(p.policy) <= 10240])
    error_message = "inline policy が 10,240 文字を超えている role があります: ${join(", ", [for k, p in aws_iam_role_policy.this : k if length(p.policy) > 10240])}"
  }

  assert {
    condition     = length(aws_iam_role_policy.apply_identity.policy) <= 10240
    error_message = "apply-identity の role の inline policy が 10,240 文字を超えています。"
  }

  assert {
    condition     = length(aws_iam_policy.boundary) == 1 && length(aws_iam_policy.workload.policy) <= 6144 && length(aws_iam_policy.workload_read.policy) <= 6144 && length(aws_iam_policy.workload_2.policy) <= 6144 && length(aws_iam_policy.workload_read_2.policy) <= 6144 && length(aws_iam_policy.workload_3.policy) <= 6144
    error_message = "apply の role の workload の policy が 6,144 文字を超えているか、boundary の数が1つではありません。測る policy を見直してください。"
  }

  assert {
    condition     = alltrue([for p in concat([aws_iam_policy.workload, aws_iam_policy.workload_2, aws_iam_policy.workload_read, aws_iam_policy.workload_read_2], aws_iam_policy.governance_3, aws_iam_policy.governance_5, aws_iam_policy.members) : length(p.policy) <= 5529])
    error_message = "apply の role の workload・workload-2・workload-read・workload-read-2 か、apply-identity の role の governance-3・governance-5・members の policy が 5,529 文字（6,144 文字の 90%）を超えています（決定21。同じ role の同じ役割の policy へ完結した文を移してください）: ${join(", ", [for p in concat([aws_iam_policy.workload, aws_iam_policy.workload_2, aws_iam_policy.workload_read, aws_iam_policy.workload_read_2], aws_iam_policy.governance_3, aws_iam_policy.governance_5, aws_iam_policy.members) : "${p.name}=${length(p.policy)}" if length(p.policy) > 5529])}"
  }

  assert {
    condition     = keys(aws_iam_policy.boundary) == ["ops-notification"] && alltrue([for p in values(aws_iam_policy.boundary) : length(p.policy) <= 5529])
    error_message = "boundary が無いか、上限の 90%（5,529 文字。deployment-identity/ADR-0201 決定21）を超えています: env=${var.env} partition=${data.aws_partition.current.partition} ${join(", ", [for k, p in aws_iam_policy.boundary : "${k}=${length(p.policy)}"])}"
  }

  assert {
    condition     = length(aws_iam_policy.governance) == 1 && length(aws_iam_policy.members) == 1 && length(aws_iam_policy.governance_read) == 1 && length(aws_iam_policy.governance_read_2) == 1 && length(aws_iam_policy.governance_read_3) == 1 && length(aws_iam_policy.governance_3) == 1 && length(aws_iam_policy.governance_4) == 1
    error_message = "admin の統制とメンバーの role と統制の読み取りの3つと Identity Center の customer managed policy の数が、それぞれ1つではありません。測る policy を見直してください。"
  }

  assert {
    condition     = alltrue([for p in concat(aws_iam_policy.governance, aws_iam_policy.members, aws_iam_policy.governance_read, aws_iam_policy.governance_read_2, aws_iam_policy.governance_read_3, aws_iam_policy.governance_3, aws_iam_policy.governance_4) : length(p.policy) <= 6144])
    error_message = "統制かメンバーの role か統制の読み取りの3つか Identity Center の customer managed policy が 6,144 文字を超えています: ${join(", ", [for p in concat(aws_iam_policy.governance, aws_iam_policy.members, aws_iam_policy.governance_read, aws_iam_policy.governance_read_2, aws_iam_policy.governance_read_3, aws_iam_policy.governance_3, aws_iam_policy.governance_4) : "${p.name}=${length(p.policy)}"])}"
  }

  # 統制の読み取りの3つの policy と、委任管理者の指定と組織の構成と Organizations policy の policy（-governance-2・-5・-6）は、入力の境界で上限の 90%（5,529 文字）に収める
  # （deployment-identity/ADR-0201 決定21）。
  assert {
    condition     = length(concat(aws_iam_policy.governance_read, aws_iam_policy.governance_read_2, aws_iam_policy.governance_read_3, aws_iam_policy.governance_2, aws_iam_policy.governance_5, aws_iam_policy.governance_6)) == 6 && alltrue([for p in concat(aws_iam_policy.governance_read, aws_iam_policy.governance_read_2, aws_iam_policy.governance_read_3, aws_iam_policy.governance_2, aws_iam_policy.governance_5, aws_iam_policy.governance_6) : length(p.policy) <= 5529])
    error_message = "統制の読み取りの policy か、委任管理者の指定・組織の構成・Organizations policy の policy が無いか、上限の 90%（5,529 文字）を超えています: ${join(", ", [for p in concat(aws_iam_policy.governance_read, aws_iam_policy.governance_read_2, aws_iam_policy.governance_read_3, aws_iam_policy.governance_2, aws_iam_policy.governance_5, aws_iam_policy.governance_6) : "${p.name}=${length(p.policy)}"])}"
  }

  assert {
    condition = alltrue([
      for m in [{
        governance            = aws_iam_policy.governance
        governance_2          = aws_iam_policy.governance_2
        governance_5          = aws_iam_policy.governance_5
        governance_6          = aws_iam_policy.governance_6
        governance_read       = aws_iam_policy.governance_read
        governance_3          = aws_iam_policy.governance_3
        governance_4          = aws_iam_policy.governance_4
        governance_read_2     = aws_iam_policy.governance_read_2
        governance_read_3     = aws_iam_policy.governance_read_3
        members               = aws_iam_policy.members
        manage                = [aws_iam_policy.manage]
        workload              = [aws_iam_policy.workload]
        workload_read         = [aws_iam_policy.workload_read]
        workload_2            = [aws_iam_policy.workload_2]
        workload_read_2       = [aws_iam_policy.workload_read_2]
        workload_3            = [aws_iam_policy.workload_3]
        security_tooling      = aws_iam_policy.security_tooling
        security_tooling_read = aws_iam_policy.security_tooling_read
        audit_evidence        = aws_iam_policy.audit_evidence
        audit_evidence_read   = aws_iam_policy.audit_evidence_read
        audit_evidence_2      = aws_iam_policy.audit_evidence_2
        audit_evidence_read_2 = aws_iam_policy.audit_evidence_read_2
        image_registry        = aws_iam_policy.image_registry
        image_registry_read   = aws_iam_policy.image_registry_read
        image_registry_roles  = values(aws_iam_policy.image_registry_roles)
        manage_2              = aws_iam_policy.manage_2
        boundary_read         = aws_iam_policy.boundary_read
        service_read          = aws_iam_policy.service_read
        service_manage        = aws_iam_policy.service_manage
        service_boundary      = values(aws_iam_policy.service_boundary)
        boundary              = values(aws_iam_policy.boundary)
      }] :
      length(jsondecode(file("../../../../conftest/plan/decl.json")).policy_plan.deployment_identity.customer_managed_policies) == length(toset(jsondecode(file("../../../../conftest/plan/decl.json")).policy_plan.deployment_identity.customer_managed_policies)) &&
      toset(keys(m)) == toset([for a in jsondecode(file("../../../../conftest/plan/decl.json")).policy_plan.deployment_identity.customer_managed_policies : trimprefix(a, "module.deployment_identity.module.github_oidc.aws_iam_policy.")]) &&
      alltrue([for p in flatten(values(m)) : length(p.policy) <= (endswith(p.name, "-ci-service-resource-boundary") ? 6000 : 5529)])
    ])
    error_message = "customer managed policy が決定21 の長さ（5,529 文字。払い出しの資源の role の boundary は 6,000 文字）を超えているか、長さを測る policy の集合が conftest/plan/decl.json の deployment_identity.customer_managed_policies と一致していないか、宣言に重複があります。"
  }

  assert {
    condition     = alltrue([for k, e in aws_iam_role_policy_attachments_exclusive.this : length(e.policy_arns) <= 10])
    error_message = "境界の入力で、role の managed policy の付与が 10 枚を超えています（決定21）。"
  }

  # inline policy は role ごとに 9,216 文字（10,240 文字の 90%）以下（決定21）。
  assert {
    condition     = alltrue([for x in concat([for k, x in aws_iam_role_policy.this : { name = k, length = length(x.policy) }], [{ name = "apply_identity", length = length(aws_iam_role_policy.apply_identity.policy) }], [for k, x in aws_iam_role_policy.service : { name = format("service-%s", k), length = length(x.policy) }]) : x.length <= 9216])
    error_message = "境界の入力で、role の inline policy のどれかが 9,216 文字（10,240 文字の 90%）を超えています。"
  }
  # 組織の入力が決定21 の境界の最長（RCP の24件・10文字の ID、4つの OU、12桁の5つのメンバー、5つの型、最長の ID の形）で、24件の policy の ARN が
  # 統制の読み取りの文に過不足なく並ぶこと。fixture が短くなると、長さの assert は短い文書で通る。
  assert {
    condition = (
      can(regex("^o-[0-9a-z]{10}$", var.organization.id)) && can(regex("/r-[0-9a-z]{4}$", var.organization.root_arn)) &&
      length(var.organization.organizational_unit_arns) == 4 && alltrue([for a in values(var.organization.organizational_unit_arns) : can(regex("/ou-[0-9a-z]{4}-[0-9a-z]{8}$", a))]) &&
      length(var.organization.member_account_arns) == 5 && alltrue([for a in concat([var.organization.management_account_arn], values(var.organization.member_account_arns)) : can(regex("/[0-9]{12}$", a))]) &&
      toset(var.organization.policy_types) == toset(["DECLARATIVE_POLICY_EC2", "GUARDDUTY_POLICY", "INSPECTOR_POLICY", "RESOURCE_CONTROL_POLICY", "SERVICE_CONTROL_POLICY"]) &&
      length(toset(values(var.organization.policy_arns))) == 24 && alltrue([for a in values(var.organization.policy_arns) : can(regex("/resource_control_policy/p-[0-9a-z_]{10}$", a))]) &&
      toset(flatten([for st in jsondecode(aws_iam_policy.governance_read_3[0].policy).Statement : st.Resource if try(st.Sid, "") == "ReadOrganizationPoliciesByArn"])) == toset(values(var.organization.policy_arns))
    )
    error_message = "境界の run の organization が、決定21 の境界の最長の形（RCP の24件・10文字の ID、4つの OU、5つのメンバー）でないか、policy の ARN が統制の読み取りの文書に並んでいません。"
  }
}

# 統制の読み取りの policy の長さは、break-glass の role が多い組で最も長くなる。上の2つの run は inline policy の最悪の組（group 2）。
run "policy_length_governance_read" {
  command   = apply
  state_key = "policy_length_governance_read"

  variables {
    # 組織の構成物の ARN。決定21 の入力 organization の境界の最長（policy 24・OU 4・メンバー 5、policy は ID が10文字で型の名前が最も長いもの）で長さを測る。
    organization = {
      id                       = "o-0000000001"
      root_arn                 = "arn:aws-us-gov:organizations::123456789012:root/o-0000000001/r-0001"
      management_account_arn   = "arn:aws-us-gov:organizations::123456789012:account/o-0000000001/123456789012"
      member_account_arns      = { for i, e in ["dev", "stg", "prd", "security", "log-archive"] : e => format("arn:aws-us-gov:organizations::123456789012:account/o-0000000001/%012d", i + 31) }
      organizational_unit_arns = { for i, n in ["Security", "Workloads", "Prod", "NonProd"] : n => format("arn:aws-us-gov:organizations::123456789012:ou/o-0000000001/ou-0001-%08d", i + 1) }
      policy_arns              = { for i in range(24) : format("p%02d", i) => format("arn:aws-us-gov:organizations::123456789012:policy/o-0000000001/resource_control_policy/p-%010d", i + 1) }
      policy_types             = ["DECLARATIVE_POLICY_EC2", "GUARDDUTY_POLICY", "INSPECTOR_POLICY", "RESOURCE_CONTROL_POLICY", "SERVICE_CONTROL_POLICY"]
    }
    log_archive_account_id = format("%012d", 21)
    env                    = "admin"
    name_prefix            = "abcdefghijklmnopqrstuvwxyz0123456-log-archive"
    bootstrap_read_role    = { name = format("b%063d", 5), path = format("/%064d/", 6) }
    # 引き受けと Identity Center の割当の Resource はアカウントごとなので、5つの env に別の ID を置く。
    bootstrap_member_account_ids       = { for i, e in ["dev", "stg", "prd", "security", "log-archive"] : e => format("%012d", i + 1) }
    identity_center_instance_arn       = format("arn:aws-us-gov:sso:::instance/ssoins-%016d", 7)
    identity_center_member_account_ids = { for i, e in ["dev", "stg", "prd", "security", "log-archive"] : e => format("%012d", i + 11) }
    state_bucket_arn                   = format("arn:aws-us-gov:s3:::%063d", 1)
    state_key_arn                      = "arn:aws-us-gov:kms:us-isof-south-1:123456789012:key/1234abcd-12ab-34cd-56ef-1234567890ab"
    output_key_arn                     = "arn:aws-us-gov:kms:us-isof-south-1:123456789012:key/5678abcd-12ab-34cd-56ef-1234567890ab"
    plan_output_bucket_arn             = format("arn:aws-us-gov:s3:::%063d", 2)
    apply_output_bucket_arn            = format("arn:aws-us-gov:s3:::%063d", 3)
    # break-glass の組のうち、統制の読み取りの policy が最も長くなる組（user 1・group 1・role 2）。role は ARN と StackSet の
    # ARN の2か所に現れるので、group を role に替えると長くなる。
    break_glass_arns = [
      format("arn:aws-us-gov:iam::123456789012:user/break-glass/%064d", 1),
      format("arn:aws-us-gov:iam::123456789012:group/break-glass/%0128d", 2),
      format("arn:aws-us-gov:iam::123456789012:role/break-glass/r%063d", 3),
      format("arn:aws-us-gov:iam::123456789012:role/break-glass/r%063d", 4),
    ]
    # report の Bucket の名前は63文字、role と alias は project が13文字のときの名前（organization-baseline の internal/ec2-report）。
    ec2_report = {
      bucket_arn     = format("arn:aws-us-gov:s3:::%063d", 4)
      role_arn       = "arn:aws-us-gov:iam::123456789012:role/ec2-report/abcdefghijklm-ec2-report"
      key_alias_name = "alias/abcdefghijklm-ec2-report"
    }
  }

  override_data {
    target = data.aws_partition.current
    values = { partition = "aws-us-gov" }
  }
  override_data {
    target = data.aws_region.current
    values = { region = "us-isof-south-1" }
  }
  override_resource {
    target = aws_iam_openid_connect_provider.github
    values = { arn = "arn:aws-us-gov:iam::123456789012:oidc-provider/token.actions.githubusercontent.com" }
  }

  assert {
    condition     = length(local.break_glass_role_arns) == 2 && length(local.break_glass_group_arns) == 1 && length(local.break_glass_user_arns) == 1
    error_message = "この run の break-glass の組が、user 1・group 1・role 2 になっていません。"
  }

  # 統制の読み取りの3つの policy と、委任管理者の指定と組織の構成と Organizations policy の policy（-governance-2・-5・-6）は、入力の境界で上限の 90%（5,529 文字）に収める
  # （deployment-identity/ADR-0201 決定21）。
  assert {
    condition     = length(concat(aws_iam_policy.governance_read, aws_iam_policy.governance_read_2, aws_iam_policy.governance_read_3, aws_iam_policy.governance_2, aws_iam_policy.governance_5, aws_iam_policy.governance_6)) == 6 && alltrue([for p in concat(aws_iam_policy.governance_read, aws_iam_policy.governance_read_2, aws_iam_policy.governance_read_3, aws_iam_policy.governance_2, aws_iam_policy.governance_5, aws_iam_policy.governance_6) : length(p.policy) <= 5529])
    error_message = "統制の読み取りの policy か、委任管理者の指定・組織の構成・Organizations policy の policy が無いか、上限の 90%（5,529 文字）を超えています: ${join(", ", [for p in concat(aws_iam_policy.governance_read, aws_iam_policy.governance_read_2, aws_iam_policy.governance_read_3, aws_iam_policy.governance_2, aws_iam_policy.governance_5, aws_iam_policy.governance_6) : "${p.name}=${length(p.policy)}"])}"
  }

  assert {
    condition     = alltrue([for p in concat(aws_iam_policy.governance, aws_iam_policy.governance_2, aws_iam_policy.governance_5, aws_iam_policy.governance_6, aws_iam_policy.members, aws_iam_policy.governance_read, aws_iam_policy.governance_read_2, aws_iam_policy.governance_read_3, aws_iam_policy.governance_3, aws_iam_policy.governance_4) : length(p.policy) <= 6144])
    error_message = "統制の customer managed policy が 6,144 文字を超えています: ${join(", ", [for p in concat(aws_iam_policy.governance, aws_iam_policy.governance_2, aws_iam_policy.governance_5, aws_iam_policy.governance_6, aws_iam_policy.members, aws_iam_policy.governance_read, aws_iam_policy.governance_read_2, aws_iam_policy.governance_read_3, aws_iam_policy.governance_3, aws_iam_policy.governance_4) : "${p.name}=${length(p.policy)}"])}"
  }
  assert {
    condition     = alltrue([for p in concat([aws_iam_policy.workload, aws_iam_policy.workload_2, aws_iam_policy.workload_read, aws_iam_policy.workload_read_2], aws_iam_policy.governance_3, aws_iam_policy.governance_5, aws_iam_policy.members) : length(p.policy) <= 5529])
    error_message = "apply の role の workload・workload-2・workload-read・workload-read-2 か、apply-identity の role の governance-3・governance-5・members の policy が 5,529 文字（6,144 文字の 90%）を超えています（決定21。同じ role の同じ役割の policy へ完結した文を移してください）: ${join(", ", [for p in concat([aws_iam_policy.workload, aws_iam_policy.workload_2, aws_iam_policy.workload_read, aws_iam_policy.workload_read_2], aws_iam_policy.governance_3, aws_iam_policy.governance_5, aws_iam_policy.members) : "${p.name}=${length(p.policy)}" if length(p.policy) > 5529])}"
  }
  # 測る policy が在り、割当先（管理アカウントを含めて6つ）と立ち上げの中のメンバー（5つ）の ARN が文に並ぶこと。どれかが欠けるか
  # 重なると、長さの assert は短い文書で通る。
  assert {
    condition = (
      length(aws_iam_policy.members) == 1 && length(aws_iam_policy.governance_3) == 1 && length(aws_iam_policy.governance_5) == 1 &&
      [for sid in ["ManageIdentityCenterAssignments", "ReadIdentityCenterAssignments"] : length(flatten([for s in jsondecode(aws_iam_policy.governance_3[0].policy).Statement : s.Resource if s.Sid == sid]))] == [6, 6] &&
      length(flatten([for s in jsondecode(aws_iam_policy.governance_read_2[0].policy).Statement : s.Resource if s.Sid == "ReadIdentityCenterAssignments"])) == 6 &&
      length(flatten([for s in jsondecode(aws_iam_policy.members[0].policy).Statement : s.Resource if s.Sid == "AssumeBootstrapAccessRoles"])) == 5
    )
    error_message = "境界の run で、members・governance-3・governance-5 のどれかが無いか、Identity Center の割当先が6つか立ち上げの中のメンバーが5つ、文に並んでいません。"
  }

  # 長さを測る policy の集合は conftest/plan/decl.json の deployment_identity.customer_managed_policies と一致し、どれも決定21 の長さに収まる。
  assert {
    condition = alltrue([
      for m in [{
        governance            = aws_iam_policy.governance
        governance_2          = aws_iam_policy.governance_2
        governance_5          = aws_iam_policy.governance_5
        governance_6          = aws_iam_policy.governance_6
        governance_read       = aws_iam_policy.governance_read
        governance_3          = aws_iam_policy.governance_3
        governance_4          = aws_iam_policy.governance_4
        governance_read_2     = aws_iam_policy.governance_read_2
        governance_read_3     = aws_iam_policy.governance_read_3
        members               = aws_iam_policy.members
        manage                = [aws_iam_policy.manage]
        workload              = [aws_iam_policy.workload]
        workload_read         = [aws_iam_policy.workload_read]
        workload_2            = [aws_iam_policy.workload_2]
        workload_read_2       = [aws_iam_policy.workload_read_2]
        workload_3            = [aws_iam_policy.workload_3]
        security_tooling      = aws_iam_policy.security_tooling
        security_tooling_read = aws_iam_policy.security_tooling_read
        audit_evidence        = aws_iam_policy.audit_evidence
        audit_evidence_read   = aws_iam_policy.audit_evidence_read
        audit_evidence_2      = aws_iam_policy.audit_evidence_2
        audit_evidence_read_2 = aws_iam_policy.audit_evidence_read_2
        image_registry        = aws_iam_policy.image_registry
        image_registry_read   = aws_iam_policy.image_registry_read
        image_registry_roles  = values(aws_iam_policy.image_registry_roles)
        manage_2              = aws_iam_policy.manage_2
        boundary_read         = aws_iam_policy.boundary_read
        service_read          = aws_iam_policy.service_read
        service_manage        = aws_iam_policy.service_manage
        service_boundary      = values(aws_iam_policy.service_boundary)
        boundary              = values(aws_iam_policy.boundary)
      }] :
      length(jsondecode(file("../../../../conftest/plan/decl.json")).policy_plan.deployment_identity.customer_managed_policies) == length(toset(jsondecode(file("../../../../conftest/plan/decl.json")).policy_plan.deployment_identity.customer_managed_policies)) &&
      toset(keys(m)) == toset([for a in jsondecode(file("../../../../conftest/plan/decl.json")).policy_plan.deployment_identity.customer_managed_policies : trimprefix(a, "module.deployment_identity.module.github_oidc.aws_iam_policy.")]) &&
      alltrue([for p in flatten(values(m)) : length(p.policy) <= (endswith(p.name, "-ci-service-resource-boundary") ? 6000 : 5529)])
    ])
    error_message = "customer managed policy が決定21 の長さ（5,529 文字。払い出しの資源の role の boundary は 6,000 文字）を超えているか、長さを測る policy の集合が conftest/plan/decl.json の deployment_identity.customer_managed_policies と一致していないか、宣言に重複があります。"
  }

  # inline policy は role ごとに 9,216 文字（10,240 文字の 90%）以下（決定21）。
  assert {
    condition     = alltrue([for x in concat([for k, x in aws_iam_role_policy.this : { name = k, length = length(x.policy) }], [{ name = "apply_identity", length = length(aws_iam_role_policy.apply_identity.policy) }], [for k, x in aws_iam_role_policy.service : { name = format("service-%s", k), length = length(x.policy) }]) : x.length <= 9216])
    error_message = "境界の入力で、role の inline policy のどれかが 9,216 文字（10,240 文字の 90%）を超えています。"
  }
  # 組織の入力が決定21 の境界の最長（RCP の24件・10文字の ID、4つの OU、12桁の5つのメンバー、5つの型、最長の ID の形）で、24件の policy の ARN が
  # 統制の読み取りの文に過不足なく並ぶこと。fixture が短くなると、長さの assert は短い文書で通る。
  assert {
    condition = (
      can(regex("^o-[0-9a-z]{10}$", var.organization.id)) && can(regex("/r-[0-9a-z]{4}$", var.organization.root_arn)) &&
      length(var.organization.organizational_unit_arns) == 4 && alltrue([for a in values(var.organization.organizational_unit_arns) : can(regex("/ou-[0-9a-z]{4}-[0-9a-z]{8}$", a))]) &&
      length(var.organization.member_account_arns) == 5 && alltrue([for a in concat([var.organization.management_account_arn], values(var.organization.member_account_arns)) : can(regex("/[0-9]{12}$", a))]) &&
      toset(var.organization.policy_types) == toset(["DECLARATIVE_POLICY_EC2", "GUARDDUTY_POLICY", "INSPECTOR_POLICY", "RESOURCE_CONTROL_POLICY", "SERVICE_CONTROL_POLICY"]) &&
      length(toset(values(var.organization.policy_arns))) == 24 && alltrue([for a in values(var.organization.policy_arns) : can(regex("/resource_control_policy/p-[0-9a-z_]{10}$", a))]) &&
      toset(flatten([for st in jsondecode(aws_iam_policy.governance_read_3[0].policy).Statement : st.Resource if try(st.Sid, "") == "ReadOrganizationPoliciesByArn"])) == toset(values(var.organization.policy_arns))
    )
    error_message = "境界の run の organization が、決定21 の境界の最長の形（RCP の24件・10文字の ID、4つの OU、5つのメンバー）でないか、policy の ARN が統制の読み取りの文書に並んでいません。"
  }
}

run "policy_length_governance_read_aws" {
  command   = apply
  state_key = "policy_length_governance_read_aws"

  variables {
    # 組織の構成物の ARN。決定21 の入力 organization の境界の最長（policy 24・OU 4・メンバー 5、policy は ID が10文字で型の名前が最も長いもの）で長さを測る。
    organization = {
      id                       = "o-0000000001"
      root_arn                 = "arn:aws:organizations::123456789012:root/o-0000000001/r-0001"
      management_account_arn   = "arn:aws:organizations::123456789012:account/o-0000000001/123456789012"
      member_account_arns      = { for i, e in ["dev", "stg", "prd", "security", "log-archive"] : e => format("arn:aws:organizations::123456789012:account/o-0000000001/%012d", i + 31) }
      organizational_unit_arns = { for i, n in ["Security", "Workloads", "Prod", "NonProd"] : n => format("arn:aws:organizations::123456789012:ou/o-0000000001/ou-0001-%08d", i + 1) }
      policy_arns              = { for i in range(24) : format("p%02d", i) => format("arn:aws:organizations::123456789012:policy/o-0000000001/resource_control_policy/p-%010d", i + 1) }
      policy_types             = ["DECLARATIVE_POLICY_EC2", "GUARDDUTY_POLICY", "INSPECTOR_POLICY", "RESOURCE_CONTROL_POLICY", "SERVICE_CONTROL_POLICY"]
    }
    log_archive_account_id = format("%012d", 21)
    env                    = "admin"
    name_prefix            = "abcdefghijklmnopqrstuvwxyz0123456-log-archive"
    bootstrap_read_role    = { name = format("b%063d", 5), path = format("/%064d/", 6) }
    # 5つの env に別の ID を置く理由は policy_length と同じ。
    bootstrap_member_account_ids       = { for i, e in ["dev", "stg", "prd", "security", "log-archive"] : e => format("%012d", i + 1) }
    identity_center_instance_arn       = format("arn:aws:sso:::instance/ssoins-%016d", 7)
    identity_center_member_account_ids = { for i, e in ["dev", "stg", "prd", "security", "log-archive"] : e => format("%012d", i + 11) }
    state_bucket_arn                   = format("arn:aws:s3:::%063d", 1)
    state_key_arn                      = "arn:aws:kms:ap-southeast-2:123456789012:key/1234abcd-12ab-34cd-56ef-1234567890ab"
    output_key_arn                     = "arn:aws:kms:ap-southeast-2:123456789012:key/5678abcd-12ab-34cd-56ef-1234567890ab"
    plan_output_bucket_arn             = format("arn:aws:s3:::%063d", 2)
    apply_output_bucket_arn            = format("arn:aws:s3:::%063d", 3)
    # break-glass の組のうち、統制の読み取りの policy が最も長くなる組（user 1・group 1・role 2）。role は ARN と StackSet の
    # ARN の2か所に現れるので、group を role に替えると長くなる。
    break_glass_arns = [
      format("arn:aws:iam::123456789012:user/break-glass/%064d", 1),
      format("arn:aws:iam::123456789012:group/break-glass/%0128d", 2),
      format("arn:aws:iam::123456789012:role/break-glass/r%063d", 3),
      format("arn:aws:iam::123456789012:role/break-glass/r%063d", 4),
    ]
    # report の Bucket の名前は63文字、role と alias は project が13文字のときの名前（organization-baseline の internal/ec2-report）。
    ec2_report = {
      bucket_arn     = format("arn:aws:s3:::%063d", 4)
      role_arn       = "arn:aws:iam::123456789012:role/ec2-report/abcdefghijklm-ec2-report"
      key_alias_name = "alias/abcdefghijklm-ec2-report"
    }
  }

  override_data {
    target = data.aws_partition.current
    values = { partition = "aws" }
  }
  override_data {
    target = data.aws_region.current
    values = { region = "ap-southeast-2" }
  }
  override_resource {
    target = aws_iam_openid_connect_provider.github
    values = { arn = "arn:aws:iam::123456789012:oidc-provider/token.actions.githubusercontent.com" }
  }

  assert {
    condition     = length(local.break_glass_role_arns) == 2 && length(local.break_glass_group_arns) == 1 && length(local.break_glass_user_arns) == 1
    error_message = "この run の break-glass の組が、user 1・group 1・role 2 になっていません。"
  }

  # 統制の読み取りの3つの policy と、委任管理者の指定と組織の構成と Organizations policy の policy（-governance-2・-5・-6）は、入力の境界で上限の 90%（5,529 文字）に収める
  # （deployment-identity/ADR-0201 決定21）。
  assert {
    condition     = length(concat(aws_iam_policy.governance_read, aws_iam_policy.governance_read_2, aws_iam_policy.governance_read_3, aws_iam_policy.governance_2, aws_iam_policy.governance_5, aws_iam_policy.governance_6)) == 6 && alltrue([for p in concat(aws_iam_policy.governance_read, aws_iam_policy.governance_read_2, aws_iam_policy.governance_read_3, aws_iam_policy.governance_2, aws_iam_policy.governance_5, aws_iam_policy.governance_6) : length(p.policy) <= 5529])
    error_message = "統制の読み取りの policy か、委任管理者の指定・組織の構成・Organizations policy の policy が無いか、上限の 90%（5,529 文字）を超えています: ${join(", ", [for p in concat(aws_iam_policy.governance_read, aws_iam_policy.governance_read_2, aws_iam_policy.governance_read_3, aws_iam_policy.governance_2, aws_iam_policy.governance_5, aws_iam_policy.governance_6) : "${p.name}=${length(p.policy)}"])}"
  }

  assert {
    condition     = alltrue([for p in concat(aws_iam_policy.governance, aws_iam_policy.governance_2, aws_iam_policy.governance_5, aws_iam_policy.governance_6, aws_iam_policy.members, aws_iam_policy.governance_read, aws_iam_policy.governance_read_2, aws_iam_policy.governance_read_3, aws_iam_policy.governance_3, aws_iam_policy.governance_4) : length(p.policy) <= 6144])
    error_message = "統制の customer managed policy が 6,144 文字を超えています: ${join(", ", [for p in concat(aws_iam_policy.governance, aws_iam_policy.governance_2, aws_iam_policy.governance_5, aws_iam_policy.governance_6, aws_iam_policy.members, aws_iam_policy.governance_read, aws_iam_policy.governance_read_2, aws_iam_policy.governance_read_3, aws_iam_policy.governance_3, aws_iam_policy.governance_4) : "${p.name}=${length(p.policy)}"])}"
  }

  assert {
    condition     = [for st in jsondecode(aws_iam_policy.governance_read_3[0].policy).Statement : length(st.Resource) if endswith(st.Sid, "ByArn")] == [4, 24, 6]
    error_message = "aws の長さの境界で、完全な ARN の読み取りの OU・policy・アカウントの件数が入力と違います。"
  }
  assert {
    condition     = alltrue([for p in concat([aws_iam_policy.workload, aws_iam_policy.workload_2, aws_iam_policy.workload_read, aws_iam_policy.workload_read_2], aws_iam_policy.governance_3, aws_iam_policy.governance_5, aws_iam_policy.members) : length(p.policy) <= 5529])
    error_message = "apply の role の workload・workload-2・workload-read・workload-read-2 か、apply-identity の role の governance-3・governance-5・members の policy が 5,529 文字（6,144 文字の 90%）を超えています（決定21。同じ role の同じ役割の policy へ完結した文を移してください）: ${join(", ", [for p in concat([aws_iam_policy.workload, aws_iam_policy.workload_2, aws_iam_policy.workload_read, aws_iam_policy.workload_read_2], aws_iam_policy.governance_3, aws_iam_policy.governance_5, aws_iam_policy.members) : "${p.name}=${length(p.policy)}" if length(p.policy) > 5529])}"
  }
  # 測る policy が在り、割当先（管理アカウントを含めて6つ）と立ち上げの中のメンバー（5つ）の ARN が文に並ぶこと。どれかが欠けるか
  # 重なると、長さの assert は短い文書で通る。
  assert {
    condition = (
      length(aws_iam_policy.members) == 1 && length(aws_iam_policy.governance_3) == 1 && length(aws_iam_policy.governance_5) == 1 &&
      [for sid in ["ManageIdentityCenterAssignments", "ReadIdentityCenterAssignments"] : length(flatten([for s in jsondecode(aws_iam_policy.governance_3[0].policy).Statement : s.Resource if s.Sid == sid]))] == [6, 6] &&
      length(flatten([for s in jsondecode(aws_iam_policy.governance_read_2[0].policy).Statement : s.Resource if s.Sid == "ReadIdentityCenterAssignments"])) == 6 &&
      length(flatten([for s in jsondecode(aws_iam_policy.members[0].policy).Statement : s.Resource if s.Sid == "AssumeBootstrapAccessRoles"])) == 5
    )
    error_message = "境界の run で、members・governance-3・governance-5 のどれかが無いか、Identity Center の割当先が6つか立ち上げの中のメンバーが5つ、文に並んでいません。"
  }

  # 長さを測る policy の集合は conftest/plan/decl.json の deployment_identity.customer_managed_policies と一致し、どれも決定21 の長さに収まる。
  assert {
    condition = alltrue([
      for m in [{
        governance            = aws_iam_policy.governance
        governance_2          = aws_iam_policy.governance_2
        governance_5          = aws_iam_policy.governance_5
        governance_6          = aws_iam_policy.governance_6
        governance_read       = aws_iam_policy.governance_read
        governance_3          = aws_iam_policy.governance_3
        governance_4          = aws_iam_policy.governance_4
        governance_read_2     = aws_iam_policy.governance_read_2
        governance_read_3     = aws_iam_policy.governance_read_3
        members               = aws_iam_policy.members
        manage                = [aws_iam_policy.manage]
        workload              = [aws_iam_policy.workload]
        workload_read         = [aws_iam_policy.workload_read]
        workload_2            = [aws_iam_policy.workload_2]
        workload_read_2       = [aws_iam_policy.workload_read_2]
        workload_3            = [aws_iam_policy.workload_3]
        security_tooling      = aws_iam_policy.security_tooling
        security_tooling_read = aws_iam_policy.security_tooling_read
        audit_evidence        = aws_iam_policy.audit_evidence
        audit_evidence_read   = aws_iam_policy.audit_evidence_read
        audit_evidence_2      = aws_iam_policy.audit_evidence_2
        audit_evidence_read_2 = aws_iam_policy.audit_evidence_read_2
        image_registry        = aws_iam_policy.image_registry
        image_registry_read   = aws_iam_policy.image_registry_read
        image_registry_roles  = values(aws_iam_policy.image_registry_roles)
        manage_2              = aws_iam_policy.manage_2
        boundary_read         = aws_iam_policy.boundary_read
        service_read          = aws_iam_policy.service_read
        service_manage        = aws_iam_policy.service_manage
        service_boundary      = values(aws_iam_policy.service_boundary)
        boundary              = values(aws_iam_policy.boundary)
      }] :
      length(jsondecode(file("../../../../conftest/plan/decl.json")).policy_plan.deployment_identity.customer_managed_policies) == length(toset(jsondecode(file("../../../../conftest/plan/decl.json")).policy_plan.deployment_identity.customer_managed_policies)) &&
      toset(keys(m)) == toset([for a in jsondecode(file("../../../../conftest/plan/decl.json")).policy_plan.deployment_identity.customer_managed_policies : trimprefix(a, "module.deployment_identity.module.github_oidc.aws_iam_policy.")]) &&
      alltrue([for p in flatten(values(m)) : length(p.policy) <= (endswith(p.name, "-ci-service-resource-boundary") ? 6000 : 5529)])
    ])
    error_message = "customer managed policy が決定21 の長さ（5,529 文字。払い出しの資源の role の boundary は 6,000 文字）を超えているか、長さを測る policy の集合が conftest/plan/decl.json の deployment_identity.customer_managed_policies と一致していないか、宣言に重複があります。"
  }

  # inline policy は role ごとに 9,216 文字（10,240 文字の 90%）以下（決定21）。
  assert {
    condition     = alltrue([for x in concat([for k, x in aws_iam_role_policy.this : { name = k, length = length(x.policy) }], [{ name = "apply_identity", length = length(aws_iam_role_policy.apply_identity.policy) }], [for k, x in aws_iam_role_policy.service : { name = format("service-%s", k), length = length(x.policy) }]) : x.length <= 9216])
    error_message = "境界の入力で、role の inline policy のどれかが 9,216 文字（10,240 文字の 90%）を超えています。"
  }
  # 組織の入力が決定21 の境界の最長（RCP の24件・10文字の ID、4つの OU、12桁の5つのメンバー、5つの型、最長の ID の形）で、24件の policy の ARN が
  # 統制の読み取りの文に過不足なく並ぶこと。fixture が短くなると、長さの assert は短い文書で通る。
  assert {
    condition = (
      can(regex("^o-[0-9a-z]{10}$", var.organization.id)) && can(regex("/r-[0-9a-z]{4}$", var.organization.root_arn)) &&
      length(var.organization.organizational_unit_arns) == 4 && alltrue([for a in values(var.organization.organizational_unit_arns) : can(regex("/ou-[0-9a-z]{4}-[0-9a-z]{8}$", a))]) &&
      length(var.organization.member_account_arns) == 5 && alltrue([for a in concat([var.organization.management_account_arn], values(var.organization.member_account_arns)) : can(regex("/[0-9]{12}$", a))]) &&
      toset(var.organization.policy_types) == toset(["DECLARATIVE_POLICY_EC2", "GUARDDUTY_POLICY", "INSPECTOR_POLICY", "RESOURCE_CONTROL_POLICY", "SERVICE_CONTROL_POLICY"]) &&
      length(toset(values(var.organization.policy_arns))) == 24 && alltrue([for a in values(var.organization.policy_arns) : can(regex("/resource_control_policy/p-[0-9a-z_]{10}$", a))]) &&
      toset(flatten([for st in jsondecode(aws_iam_policy.governance_read_3[0].policy).Statement : st.Resource if try(st.Sid, "") == "ReadOrganizationPoliciesByArn"])) == toset(values(var.organization.policy_arns))
    )
    error_message = "境界の run の organization が、決定21 の境界の最長の形（RCP の24件・10文字の ID、4つの OU、5つのメンバー）でないか、policy の ARN が統制の読み取りの文書に並んでいません。"
  }
}

run "policy_length_outside_admin" {
  command   = apply
  state_key = "policy_length_outside_admin"

  assert {
    condition     = contains([for st in jsondecode(aws_iam_policy.audit_evidence[0].policy).Statement : st.Sid], "PutWorkloadObjectLock") && contains([for st in jsondecode(aws_iam_policy.workload_read_2.policy).Statement : st.Sid], "DescribeOrganization") && length(aws_iam_policy.audit_evidence_read) == 1 && keys(aws_iam_policy.boundary) == ["audit-evidence-config", "audit-evidence-guardduty", "ops-notification"]
    error_message = "境界の入力の env で、audit-evidence の policy に Object Lock の文が、workload-read-2 に DescribeOrganization の文が、audit-evidence の読み取りの policy と boundary がありません。"
  }

  variables {
    # 組織の構成物の ARN。決定21 の入力 organization の境界の最長（policy 24・OU 4・メンバー 5、policy は ID が10文字で型の名前が最も長いもの）で長さを測る。
    organization = {
      id                       = "o-0000000001"
      root_arn                 = "arn:aws-us-gov:organizations::123456789012:root/o-0000000001/r-0001"
      management_account_arn   = "arn:aws-us-gov:organizations::123456789012:account/o-0000000001/123456789012"
      member_account_arns      = { for i, e in ["dev", "stg", "prd", "security", "log-archive"] : e => format("arn:aws-us-gov:organizations::123456789012:account/o-0000000001/%012d", i + 31) }
      organizational_unit_arns = { for i, n in ["Security", "Workloads", "Prod", "NonProd"] : n => format("arn:aws-us-gov:organizations::123456789012:ou/o-0000000001/ou-0001-%08d", i + 1) }
      policy_arns              = { for i in range(24) : format("p%02d", i) => format("arn:aws-us-gov:organizations::123456789012:policy/o-0000000001/resource_control_policy/p-%010d", i + 1) }
      policy_types             = ["DECLARATIVE_POLICY_EC2", "GUARDDUTY_POLICY", "INSPECTOR_POLICY", "RESOURCE_CONTROL_POLICY", "SERVICE_CONTROL_POLICY"]
    }
    log_archive_account_id       = format("%012d", 21)
    env                          = "log-archive"
    audit_evidence_sources       = { config_account_ids = [for i in range(16) : format("%012d", 111111111100 + i)], guardduty_finding_account_ids = [for i in range(16) : format("%012d", 222222222200 + i)] }
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
    name_prefix                  = "abcdefghijklmnopqrstuvwxyz0123456-log-archive"
    state_bucket_arn             = format("arn:aws-us-gov:s3:::%063d", 1)
    state_key_arn                = "arn:aws-us-gov:kms:us-isof-south-1:123456789012:key/1234abcd-12ab-34cd-56ef-1234567890ab"
    output_key_arn               = "arn:aws-us-gov:kms:us-isof-south-1:123456789012:key/5678abcd-12ab-34cd-56ef-1234567890ab"
    plan_output_bucket_arn       = format("arn:aws-us-gov:s3:::%063d", 2)
    apply_output_bucket_arn      = format("arn:aws-us-gov:s3:::%063d", 3)
    break_glass_arns             = [for i in range(4) : format("arn:aws-us-gov:iam::123456789012:group/break-glass/%0128d", i)]
  }

  override_data {
    target = data.aws_partition.current
    values = { partition = "aws-us-gov" }
  }
  override_data {
    target = data.aws_region.current
    values = { region = "us-isof-south-1" }
  }
  override_resource {
    target = aws_iam_openid_connect_provider.github
    values = { arn = "arn:aws-us-gov:iam::123456789012:oidc-provider/token.actions.githubusercontent.com" }
  }

  assert {
    condition = (
      contains(keys(var.aws_partitions), data.aws_partition.current.partition) &&
      length(data.aws_partition.current.partition) == max([for p in keys(var.aws_partitions) : length(p)]...)
    )
    error_message = "境界の入力の partition が、aws_partitions の中で最も長いものになっていません。"
  }

  assert {
    condition = (
      contains(flatten(values(var.aws_partitions)), data.aws_region.current.region) &&
      length(data.aws_region.current.region) == max([for r in flatten(values(var.aws_partitions)) : length(r)]...)
    )
    error_message = "境界の入力の region が、aws_partitions の中で最も長いものになっていません。"
  }

  assert {
    condition = alltrue([
      for a in [var.state_bucket_arn, var.plan_output_bucket_arn, var.apply_output_bucket_arn, aws_iam_openid_connect_provider.github.arn] :
      startswith(a, "arn:${data.aws_partition.current.partition}:")
    ])
    error_message = "境界の入力の Bucket か OIDC provider の ARN が、境界の partition のものになっていません。"
  }

  assert {
    condition = alltrue([
      for a in [var.state_bucket_arn, var.plan_output_bucket_arn, var.apply_output_bucket_arn] :
      length(trimprefix(a, "arn:${data.aws_partition.current.partition}:s3:::")) == 63
    ])
    error_message = "境界の入力の長さが、Bucket 名の 63 文字になっていません。"
  }

  assert {
    condition = (
      length(var.break_glass_arns) == 4 &&
      alltrue([for a in var.break_glass_arns : strcontains(a, ":group/") && length(element(split("/", a), 2)) == 128])
    )
    error_message = "境界の入力の break-glass が、名前が上限の group 4つになっていません。"
  }

  assert {
    condition     = length(aws_iam_role.this["unlock_identity"].name) == 64
    error_message = "境界の入力で、最も長い role 名が IAM の上限の 64 文字になっていません。"
  }

  assert {
    condition     = alltrue(concat([for a in flatten([for s in concat(jsondecode(aws_iam_policy.manage.policy).Statement, jsondecode(aws_iam_role_policy.apply_identity.policy).Statement) : s.Condition.ArnEquals["iam:PolicyARN"] if contains(["AttachApplyWorkloadPolicy", "AttachPlanReadPolicy", "AttachApplyIdentityPolicies"], try(s.Sid, ""))]) : length(element(split("/", a), 1)) <= 128], [for p in values(aws_iam_policy.boundary) : length(p.name) <= 128]))
    error_message = "境界の入力で、CI の customer managed policy の名前が IAM の上限の 128 文字を超えています。"
  }

  assert {
    condition     = length(aws_iam_role_policy.this) == 7
    error_message = "apply-identity 以外の role の inline policy の数が7つではありません。測る policy を見直してください。"
  }

  assert {
    condition     = alltrue([for p in values(aws_iam_role_policy.this) : length(p.policy) <= 10240])
    error_message = "inline policy が 10,240 文字を超えている role があります: ${join(", ", [for k, p in aws_iam_role_policy.this : k if length(p.policy) > 10240])}"
  }

  assert {
    condition     = length(aws_iam_role_policy.apply_identity.policy) <= 10240
    error_message = "apply-identity の role の inline policy が 10,240 文字を超えています。"
  }

  assert {
    condition     = length(aws_iam_policy.boundary) == 3 && length(aws_iam_policy.workload.policy) <= 6144 && length(aws_iam_policy.workload_read.policy) <= 6144 && length(aws_iam_policy.workload_2.policy) <= 6144 && length(aws_iam_policy.workload_read_2.policy) <= 6144 && length(aws_iam_policy.workload_3.policy) <= 6144
    error_message = "apply の role の workload の policy が 6,144 文字を超えているか、boundary の数が3つではありません。測る policy を見直してください。"
  }

  assert {
    condition     = alltrue([for p in concat([aws_iam_policy.workload, aws_iam_policy.workload_2, aws_iam_policy.workload_read, aws_iam_policy.workload_read_2], aws_iam_policy.governance_3, aws_iam_policy.governance_5, aws_iam_policy.members) : length(p.policy) <= 5529])
    error_message = "apply の role の workload・workload-2・workload-read・workload-read-2 か、apply-identity の role の governance-3・governance-5・members の policy が 5,529 文字（6,144 文字の 90%）を超えています（決定21。同じ role の同じ役割の policy へ完結した文を移してください）: ${join(", ", [for p in concat([aws_iam_policy.workload, aws_iam_policy.workload_2, aws_iam_policy.workload_read, aws_iam_policy.workload_read_2], aws_iam_policy.governance_3, aws_iam_policy.governance_5, aws_iam_policy.members) : "${p.name}=${length(p.policy)}" if length(p.policy) > 5529])}"
  }

  assert {
    condition     = keys(aws_iam_policy.boundary) == ["audit-evidence-config", "audit-evidence-guardduty", "ops-notification"] && alltrue([for p in values(aws_iam_policy.boundary) : length(p.policy) <= 5529])
    error_message = "boundary が無いか、上限の 90%（5,529 文字。deployment-identity/ADR-0201 決定21）を超えています: env=${var.env} partition=${data.aws_partition.current.partition} ${join(", ", [for k, p in aws_iam_policy.boundary : "${k}=${length(p.policy)}"])}"
  }

  # 公開入力の上限（各16件）の Config と GuardDuty を同時に渡しても、両 boundary は 5,529 文字以内に収まり、
  # 保管庫の複製は各 ID の完全な接頭辞だけを許す（deployment-identity/ADR-0201 決定15・21）。
  assert {
    condition     = alltrue([for k in ["audit-evidence-config", "audit-evidence-guardduty"] : length(aws_iam_policy.boundary[k].policy) <= 5529]) && [for p in [aws_iam_policy.audit_evidence_2[0], aws_iam_policy.audit_evidence_read_2[0]] : length(one(jsondecode(p.policy).Statement).Resource)] == [32, 32]
    error_message = "Config と GuardDuty が各16件のとき、audit-evidence の boundary が上限の 90%（5,529 文字）を超えているか、長さを測る alarm の専用の頁が 32 の ARN を持っていません。"
  }

  # audit-evidence の2つの boundary は共有の Deny を持たず、Allow のどの文も、apply の role の共有の Deny（Sid の無い Deny）の
  # どの文とも、Action と Resource の両方では交わらない（決定15）。Action は glob を大文字・小文字を区別せずに当て、NotAction は
  # 列挙の外の Action を重なりとみなす。Resource は一方が wildcard を持たなければ他方の glob を当て、両方が持てば最初の
  # wildcard の前までの前方一致を重なりとみなす（重なりを見落とさない側に倒す）。Condition は見ない。
  assert {
    condition = (
      [for k in ["audit-evidence-config", "audit-evidence-guardduty"] : [for st in jsondecode(aws_iam_policy.boundary[k].policy).Statement : st.Effect]] == [for k in range(2) : ["Allow", "Allow", "Allow", "Allow"]] &&
      length([for s in jsondecode(aws_iam_role_policy.this["apply"].policy).Statement : s if s.Effect == "Deny" && !contains(keys(s), "Sid")]) == 6 &&
      # 照合が空振りしないよう、Allow は具体名の Action と ARN の Resource を持ち、Deny は Action か NotAction のどちらか一方の key と
      # Resource を持ち、その要素はどれも空白の無い印字可能な ASCII の文字列である。
      alltrue(flatten([for k in ["audit-evidence-config", "audit-evidence-guardduty"] : [for a in jsondecode(aws_iam_policy.boundary[k].policy).Statement : length(flatten([try(a.Action, [])])) > 0 && length(flatten([try(a.Resource, [])])) > 0 && alltrue([for x in flatten([try(a.Action, [])]) : can(regex("^[a-z0-9-]+:[A-Za-z0-9]+$", x))]) && alltrue([for r in flatten([try(a.Resource, [])]) : can(regex("^arn:[a-z-]+:[a-z0-9-]+:", r))])]])) &&
      alltrue([for d in [for s in jsondecode(aws_iam_role_policy.this["apply"].policy).Statement : s if s.Effect == "Deny" && !contains(keys(s), "Sid")] : contains(keys(d), "Resource") && contains(keys(d), "Action") != contains(keys(d), "NotAction") && length(flatten([try(d.Resource, [])])) > 0 && length(flatten([try(d.Action, d.NotAction, [])])) > 0 && alltrue([for x in flatten([try(d.Resource, []), try(d.Action, []), try(d.NotAction, [])]) : can(regex("^[!-~]+$", x))])]) &&
      alltrue(flatten([
        for k in ["audit-evidence-config", "audit-evidence-guardduty"] : [
          for a in jsondecode(aws_iam_policy.boundary[k].policy).Statement : [
            for d in [for s in jsondecode(aws_iam_role_policy.this["apply"].policy).Statement : s if s.Effect == "Deny" && !contains(keys(s), "Sid")] : !(
              anytrue([for x in flatten([a.Action]) : length(flatten([try(d.NotAction, [])])) > 0 ? !contains([for n in flatten([try(d.NotAction, [])]) : lower(n)], lower(x)) : anytrue([for q in flatten([try(d.Action, [])]) : can(regex(join("", ["^(?i)", replace(replace(replace(q, "/([.+^$()\\[\\]{}|\\\\])/", "\\$1"), "*", ".*"), "?", "."), "$"]), x))])]) &&
              anytrue(flatten([for r in flatten([a.Resource]) : [for q in flatten([d.Resource]) : can(regex(join("", ["^", replace(replace(replace(q, "/([.+^$()\\[\\]{}|\\\\])/", "\\$1"), "*", ".*"), "?", "."), "$"]), r)) || can(regex(join("", ["^", replace(replace(replace(r, "/([.+^$()\\[\\]{}|\\\\])/", "\\$1"), "*", ".*"), "?", "."), "$"]), q)) || (can(regex("[*?]", r)) && can(regex("[*?]", q)) && (startswith(split("*", replace(r, "?", "*"))[0], split("*", replace(q, "?", "*"))[0]) || startswith(split("*", replace(q, "?", "*"))[0], split("*", replace(r, "?", "*"))[0])))]]))
            )
          ]
        ]
      ]))
    )
    error_message = "audit-evidence の boundary が Allow の4文だけでないか、apply の role の共有の Deny が6文でないか、照合する文の Action・Resource が空か wildcard を含むか、boundary の Allow のどれかが共有の Deny のどれかと Action と Resource の両方で重なりえます（決定15。重なるなら共有の Deny を boundary に戻すかを決め直す）。"
  }

  assert {
    condition = (
      one([for st in jsondecode(aws_iam_policy.boundary["audit-evidence-config"].policy).Statement : st.Resource if try(st.Sid, "") == "ReplicateToVault"]) == [for i in range(16) : join("", ["arn:aws-us-gov:s3:::abcdefghijklmnopqrstuvwxyz0123456-log-archive-audit-123456789012-us-isof-south-1-an/AWSLogs/", format("%012d", 111111111100 + i), "/Config/*"])] &&
      one([for st in jsondecode(aws_iam_policy.boundary["audit-evidence-guardduty"].policy).Statement : st.Resource if try(st.Sid, "") == "ReplicateToVault"]) == [for i in range(16) : join("", ["arn:aws-us-gov:s3:::abcdefghijklmnopqrstuvwxyz0123456-log-archive-audit-123456789012-us-isof-south-1-an/AWSLogs/", format("%012d", 222222222200 + i), "/GuardDuty/*"])]
    )
    error_message = "Config と GuardDuty が各16件のとき、boundary の ReplicateToVault の Resource が、16件の ID の保管庫の完全な ARN になっていません。"
  }

  assert {
    condition = alltrue([
      for m in [{
        governance            = aws_iam_policy.governance
        governance_2          = aws_iam_policy.governance_2
        governance_5          = aws_iam_policy.governance_5
        governance_6          = aws_iam_policy.governance_6
        governance_read       = aws_iam_policy.governance_read
        governance_3          = aws_iam_policy.governance_3
        governance_4          = aws_iam_policy.governance_4
        governance_read_2     = aws_iam_policy.governance_read_2
        governance_read_3     = aws_iam_policy.governance_read_3
        members               = aws_iam_policy.members
        manage                = [aws_iam_policy.manage]
        workload              = [aws_iam_policy.workload]
        workload_read         = [aws_iam_policy.workload_read]
        workload_2            = [aws_iam_policy.workload_2]
        workload_read_2       = [aws_iam_policy.workload_read_2]
        workload_3            = [aws_iam_policy.workload_3]
        security_tooling      = aws_iam_policy.security_tooling
        security_tooling_read = aws_iam_policy.security_tooling_read
        audit_evidence        = aws_iam_policy.audit_evidence
        audit_evidence_read   = aws_iam_policy.audit_evidence_read
        audit_evidence_2      = aws_iam_policy.audit_evidence_2
        audit_evidence_read_2 = aws_iam_policy.audit_evidence_read_2
        image_registry        = aws_iam_policy.image_registry
        image_registry_read   = aws_iam_policy.image_registry_read
        image_registry_roles  = values(aws_iam_policy.image_registry_roles)
        manage_2              = aws_iam_policy.manage_2
        boundary_read         = aws_iam_policy.boundary_read
        service_read          = aws_iam_policy.service_read
        service_manage        = aws_iam_policy.service_manage
        service_boundary      = values(aws_iam_policy.service_boundary)
        boundary              = values(aws_iam_policy.boundary)
      }] :
      length(jsondecode(file("../../../../conftest/plan/decl.json")).policy_plan.deployment_identity.customer_managed_policies) == length(toset(jsondecode(file("../../../../conftest/plan/decl.json")).policy_plan.deployment_identity.customer_managed_policies)) &&
      toset(keys(m)) == toset([for a in jsondecode(file("../../../../conftest/plan/decl.json")).policy_plan.deployment_identity.customer_managed_policies : trimprefix(a, "module.deployment_identity.module.github_oidc.aws_iam_policy.")]) &&
      alltrue([for p in flatten(values(m)) : length(p.policy) <= (endswith(p.name, "-ci-service-resource-boundary") ? 6000 : 5529)])
    ])
    error_message = "customer managed policy が決定21 の長さ（5,529 文字。払い出しの資源の role の boundary は 6,000 文字）を超えているか、長さを測る policy の集合が conftest/plan/decl.json の deployment_identity.customer_managed_policies と一致していないか、宣言に重複があります。"
  }

  # inline policy は role ごとに 9,216 文字（10,240 文字の 90%）以下（決定21）。
  assert {
    condition     = alltrue([for x in concat([for k, x in aws_iam_role_policy.this : { name = k, length = length(x.policy) }], [{ name = "apply_identity", length = length(aws_iam_role_policy.apply_identity.policy) }], [for k, x in aws_iam_role_policy.service : { name = format("service-%s", k), length = length(x.policy) }]) : x.length <= 9216])
    error_message = "境界の入力で、role の inline policy のどれかが 9,216 文字（10,240 文字の 90%）を超えています。"
  }
}

# 既定と違う partition とアカウントを与え、入力を読んだかを区別する。
run "policy_length_aws" {
  command   = apply
  state_key = "policy_length_aws"

  variables {
    # 組織の構成物の ARN。決定21 の入力 organization の境界の最長（policy 24・OU 4・メンバー 5、policy は ID が10文字で型の名前が最も長いもの）で長さを測る。
    organization = {
      id                       = "o-0000000001"
      root_arn                 = "arn:aws:organizations::123456789012:root/o-0000000001/r-0001"
      management_account_arn   = "arn:aws:organizations::123456789012:account/o-0000000001/123456789012"
      member_account_arns      = { for i, e in ["dev", "stg", "prd", "security", "log-archive"] : e => format("arn:aws:organizations::123456789012:account/o-0000000001/%012d", i + 31) }
      organizational_unit_arns = { for i, n in ["Security", "Workloads", "Prod", "NonProd"] : n => format("arn:aws:organizations::123456789012:ou/o-0000000001/ou-0001-%08d", i + 1) }
      policy_arns              = { for i in range(24) : format("p%02d", i) => format("arn:aws:organizations::123456789012:policy/o-0000000001/resource_control_policy/p-%010d", i + 1) }
      policy_types             = ["DECLARATIVE_POLICY_EC2", "GUARDDUTY_POLICY", "INSPECTOR_POLICY", "RESOURCE_CONTROL_POLICY", "SERVICE_CONTROL_POLICY"]
    }
    log_archive_account_id = format("%012d", 21)
    env                    = "admin"
    name_prefix            = "abcdefghijklmnopqrstuvwxyz0123456-log-archive"
    bootstrap_read_role    = { name = format("b%063d", 5), path = format("/%064d/", 6) }
    # 5つの env に別の ID を置く理由は policy_length と同じ。
    bootstrap_member_account_ids       = { for i, e in ["dev", "stg", "prd", "security", "log-archive"] : e => format("%012d", i + 1) }
    identity_center_instance_arn       = format("arn:aws:sso:::instance/ssoins-%016d", 7)
    identity_center_member_account_ids = { for i, e in ["dev", "stg", "prd", "security", "log-archive"] : e => format("%012d", i + 11) }
    state_bucket_arn                   = format("arn:aws:s3:::%063d", 1)
    state_key_arn                      = "arn:aws:kms:ap-southeast-2:123456789012:key/1234abcd-12ab-34cd-56ef-1234567890ab"
    output_key_arn                     = "arn:aws:kms:ap-southeast-2:123456789012:key/5678abcd-12ab-34cd-56ef-1234567890ab"
    plan_output_bucket_arn             = format("arn:aws:s3:::%063d", 2)
    apply_output_bucket_arn            = format("arn:aws:s3:::%063d", 3)
    break_glass_arns = [
      format("arn:aws:iam::123456789012:user/break-glass/%064d", 1),
      format("arn:aws:iam::123456789012:group/break-glass/%0128d", 2),
      format("arn:aws:iam::123456789012:group/break-glass/%0128d", 3),
      format("arn:aws:iam::123456789012:role/break-glass/r%063d", 4),
    ]
    # report の Bucket の名前は63文字、role と alias は project が13文字のときの名前（organization-baseline の internal/ec2-report）。
    ec2_report = {
      bucket_arn     = format("arn:aws:s3:::%063d", 4)
      role_arn       = "arn:aws:iam::123456789012:role/ec2-report/abcdefghijklm-ec2-report"
      key_alias_name = "alias/abcdefghijklm-ec2-report"
    }
  }

  override_data {
    target = data.aws_partition.current
    values = { partition = "aws" }
  }
  override_data {
    target = data.aws_region.current
    values = { region = "ap-southeast-2" }
  }
  override_resource {
    target = aws_iam_openid_connect_provider.github
    values = { arn = "arn:aws:iam::123456789012:oidc-provider/token.actions.githubusercontent.com" }
  }

  assert {
    condition = (
      data.aws_partition.current.partition == "aws"
    )
    error_message = "境界の入力の partition が aws ではありません。"
  }

  assert {
    condition = (
      contains(var.aws_partitions["aws"], data.aws_region.current.region) &&
      length(data.aws_region.current.region) == max([for r in var.aws_partitions["aws"] : length(r)]...)
    )
    error_message = "境界の入力の region が、aws の partition の中で最も長いものになっていません。"
  }

  assert {
    condition = alltrue([
      for a in [var.state_bucket_arn, var.plan_output_bucket_arn, var.apply_output_bucket_arn, aws_iam_openid_connect_provider.github.arn] :
      startswith(a, "arn:${data.aws_partition.current.partition}:")
    ])
    error_message = "境界の入力の Bucket か OIDC provider の ARN が、境界の partition のものになっていません。"
  }

  assert {
    condition = alltrue([
      for a in [var.state_bucket_arn, var.plan_output_bucket_arn, var.apply_output_bucket_arn] :
      length(trimprefix(a, "arn:${data.aws_partition.current.partition}:s3:::")) == 63
    ])
    error_message = "境界の入力の長さが、Bucket 名の 63 文字になっていません。"
  }

  assert {
    condition = (
      length([for a in var.break_glass_arns : a if strcontains(a, ":group/")]) == 2 &&
      length([for a in var.break_glass_arns : a if strcontains(a, ":user/")]) == 1 &&
      length([for a in var.break_glass_arns : a if strcontains(a, ":role/")]) == 1 &&
      alltrue([for a in var.break_glass_arns : length(element(split("/", a), 2)) == (strcontains(a, ":group/") ? 128 : 64)])
    )
    error_message = "境界の入力の break-glass が、admin で最も長い組成（名前が上限の group 2つと user・role）になっていません。"
  }

  assert {
    condition = (
      length(var.bootstrap_member_account_ids) == 5 && length(var.bootstrap_read_role.name) == 64 && length(var.bootstrap_read_role.path) == 66 &&
      length(one([for s in jsondecode(aws_iam_role_policy.this["plan"].policy).Statement : s.Resource if s.Sid == "AssumeBootstrapReadRoles"])) == 5 &&
      length(one([for s in jsondecode(aws_iam_policy.members[0].policy).Statement : s.Resource if s.Sid == "AssumeBootstrapAccessRoles"])) == 5
    )
    error_message = "境界の入力の立ち上げが、5つのメンバーの env の別々のアカウントと、上限の長さの読み取りの role の名前と path になっていないか、引き受けの Resource が5つではありません。"
  }

  assert {
    condition = (
      strcontains(aws_iam_policy.members[0].policy, format("stackset-target/r%063d:*", 4)) &&
      strcontains(aws_iam_policy.governance_read[0].policy, format("stackset/r%063d:*", 4))
    )
    error_message = "長さを測る文書に、break-glass の StackSet の文が入っていません。"
  }

  assert {
    condition     = length(aws_iam_role.this["unlock_identity"].name) == 64
    error_message = "境界の入力で、最も長い role 名が IAM の上限の 64 文字になっていません。"
  }

  assert {
    condition     = alltrue(concat([for a in flatten([for s in concat(jsondecode(aws_iam_policy.manage.policy).Statement, jsondecode(aws_iam_role_policy.apply_identity.policy).Statement) : s.Condition.ArnEquals["iam:PolicyARN"] if contains(["AttachApplyWorkloadPolicy", "AttachPlanReadPolicy", "AttachApplyIdentityPolicies"], try(s.Sid, ""))]) : length(element(split("/", a), 1)) <= 128], [for p in values(aws_iam_policy.boundary) : length(p.name) <= 128]))
    error_message = "境界の入力で、CI の customer managed policy の名前が IAM の上限の 128 文字を超えています。"
  }

  assert {
    condition     = length(aws_iam_role_policy.this) == 7
    error_message = "apply-identity 以外の role の inline policy の数が7つではありません。測る policy を見直してください。"
  }

  assert {
    condition     = alltrue([for p in values(aws_iam_role_policy.this) : length(p.policy) <= 10240])
    error_message = "inline policy が 10,240 文字を超えている role があります: ${join(", ", [for k, p in aws_iam_role_policy.this : k if length(p.policy) > 10240])}"
  }

  assert {
    condition     = length(aws_iam_role_policy.apply_identity.policy) <= 10240
    error_message = "apply-identity の role の inline policy が 10,240 文字を超えています。"
  }

  assert {
    condition     = length(aws_iam_policy.boundary) == 1 && length(aws_iam_policy.workload.policy) <= 6144 && length(aws_iam_policy.workload_read.policy) <= 6144 && length(aws_iam_policy.workload_2.policy) <= 6144 && length(aws_iam_policy.workload_read_2.policy) <= 6144 && length(aws_iam_policy.workload_3.policy) <= 6144
    error_message = "apply の role の workload の policy が 6,144 文字を超えているか、boundary の数が1つではありません。測る policy を見直してください。"
  }

  assert {
    condition     = alltrue([for p in concat([aws_iam_policy.workload, aws_iam_policy.workload_2, aws_iam_policy.workload_read, aws_iam_policy.workload_read_2], aws_iam_policy.governance_3, aws_iam_policy.governance_5, aws_iam_policy.members) : length(p.policy) <= 5529])
    error_message = "apply の role の workload・workload-2・workload-read・workload-read-2 か、apply-identity の role の governance-3・governance-5・members の policy が 5,529 文字（6,144 文字の 90%）を超えています（決定21。同じ role の同じ役割の policy へ完結した文を移してください）: ${join(", ", [for p in concat([aws_iam_policy.workload, aws_iam_policy.workload_2, aws_iam_policy.workload_read, aws_iam_policy.workload_read_2], aws_iam_policy.governance_3, aws_iam_policy.governance_5, aws_iam_policy.members) : "${p.name}=${length(p.policy)}" if length(p.policy) > 5529])}"
  }

  assert {
    condition     = keys(aws_iam_policy.boundary) == ["ops-notification"] && alltrue([for p in values(aws_iam_policy.boundary) : length(p.policy) <= 5529])
    error_message = "boundary が無いか、上限の 90%（5,529 文字。deployment-identity/ADR-0201 決定21）を超えています: env=${var.env} partition=${data.aws_partition.current.partition} ${join(", ", [for k, p in aws_iam_policy.boundary : "${k}=${length(p.policy)}"])}"
  }

  assert {
    condition     = length(aws_iam_policy.governance) == 1 && length(aws_iam_policy.members) == 1 && length(aws_iam_policy.governance_read) == 1 && length(aws_iam_policy.governance_read_2) == 1 && length(aws_iam_policy.governance_read_3) == 1 && length(aws_iam_policy.governance_3) == 1 && length(aws_iam_policy.governance_4) == 1
    error_message = "admin の統制とメンバーの role と統制の読み取りの3つと Identity Center の customer managed policy の数が、それぞれ1つではありません。測る policy を見直してください。"
  }

  assert {
    condition     = alltrue([for p in concat(aws_iam_policy.governance, aws_iam_policy.members, aws_iam_policy.governance_read, aws_iam_policy.governance_read_2, aws_iam_policy.governance_read_3, aws_iam_policy.governance_3, aws_iam_policy.governance_4) : length(p.policy) <= 6144])
    error_message = "統制かメンバーの role か統制の読み取りの3つか Identity Center の customer managed policy が 6,144 文字を超えています: ${join(", ", [for p in concat(aws_iam_policy.governance, aws_iam_policy.members, aws_iam_policy.governance_read, aws_iam_policy.governance_read_2, aws_iam_policy.governance_read_3, aws_iam_policy.governance_3, aws_iam_policy.governance_4) : "${p.name}=${length(p.policy)}"])}"
  }

  # 統制の読み取りの3つの policy と、委任管理者の指定と組織の構成と Organizations policy の policy（-governance-2・-5・-6）は、入力の境界で上限の 90%（5,529 文字）に収める
  # （deployment-identity/ADR-0201 決定21）。
  assert {
    condition     = length(concat(aws_iam_policy.governance_read, aws_iam_policy.governance_read_2, aws_iam_policy.governance_read_3, aws_iam_policy.governance_2, aws_iam_policy.governance_5, aws_iam_policy.governance_6)) == 6 && alltrue([for p in concat(aws_iam_policy.governance_read, aws_iam_policy.governance_read_2, aws_iam_policy.governance_read_3, aws_iam_policy.governance_2, aws_iam_policy.governance_5, aws_iam_policy.governance_6) : length(p.policy) <= 5529])
    error_message = "統制の読み取りの policy か、委任管理者の指定・組織の構成・Organizations policy の policy が無いか、上限の 90%（5,529 文字）を超えています: ${join(", ", [for p in concat(aws_iam_policy.governance_read, aws_iam_policy.governance_read_2, aws_iam_policy.governance_read_3, aws_iam_policy.governance_2, aws_iam_policy.governance_5, aws_iam_policy.governance_6) : "${p.name}=${length(p.policy)}"])}"
  }

  assert {
    condition     = one([for st in jsondecode(aws_iam_policy.boundary["ops-notification"].policy).Statement : st.Resource if(st.Effect == "Allow" && try(st.Action, "") == "sns:Publish")]) == ["arn:aws:sns:ap-southeast-2:123456789012:abcdefghijklmnopqrstuvwxyz0123456-log-archive-ops-notification", "arn:aws:sns:us-east-1:123456789012:abcdefghijklmnopqrstuvwxyz0123456-log-archive-ops-notification-us-east-1"]
    error_message = "aws の partition の境界の入力で、us-east-1 の ARN が足されていません。"
  }

  assert {
    condition = (
      length(one([for st in jsondecode(aws_iam_policy.workload_read.policy).Statement : st.Resource if st.Sid == "ReadWorkloadTopics"])) == 2 &&
      length(one([for st in jsondecode(aws_iam_policy.workload.policy).Statement : st.Resource if st.Sid == "ManageWorkloadSchedules"])) == 4 &&
      one([for st in jsondecode(aws_iam_policy.boundary["ops-notification"].policy).Statement : [st.Resource, st.Condition.StringEquals["kms:ViaService"]] if(st.Effect == "Allow" && can(st.Condition.StringEquals["kms:ViaService"]) && try(st.Action, null) == ["kms:Decrypt", "kms:GenerateDataKey"] && alltrue([for v in st.Condition.StringEquals["kms:ViaService"] : startswith(v, "sns.")]))]) == [
        [for r in [data.aws_region.current.region, "us-east-1"] : "arn:${data.aws_partition.current.partition}:kms:${r}:${data.aws_caller_identity.current.account_id}:key/*"],
        ["sns.${data.aws_region.current.region}.amazonaws.com", "sns.us-east-1.amazonaws.com"],
      ]
    )
    error_message = "aws の partition の境界の入力で、workload の2つの policy と boundary が2つの region の形になっていません。"
  }

  assert {
    condition = [for st in jsondecode(aws_iam_policy.workload_read_2.policy).Statement : st.Resource if contains(["ReadWorkloadBudgets", "ReadAnomalyDetection"], st.Sid)] == [
      "arn:aws:budgets::123456789012:budget/abcdefghijklmnopqrstuvwxyz0123456-log-archive-monthly-cost",
      ["arn:aws:ce::123456789012:anomalymonitor/*", "arn:aws:ce::123456789012:anomalysubscription/*"],
    ]
    error_message = "aws の partition の境界の入力で、Budgets と Cost Explorer の Resource が region を持つか、us-east-1 の分だけ増えています。"
  }

  assert {
    condition = alltrue([
      for m in [{
        governance            = aws_iam_policy.governance
        governance_2          = aws_iam_policy.governance_2
        governance_5          = aws_iam_policy.governance_5
        governance_6          = aws_iam_policy.governance_6
        governance_read       = aws_iam_policy.governance_read
        governance_3          = aws_iam_policy.governance_3
        governance_4          = aws_iam_policy.governance_4
        governance_read_2     = aws_iam_policy.governance_read_2
        governance_read_3     = aws_iam_policy.governance_read_3
        members               = aws_iam_policy.members
        manage                = [aws_iam_policy.manage]
        workload              = [aws_iam_policy.workload]
        workload_read         = [aws_iam_policy.workload_read]
        workload_2            = [aws_iam_policy.workload_2]
        workload_read_2       = [aws_iam_policy.workload_read_2]
        workload_3            = [aws_iam_policy.workload_3]
        security_tooling      = aws_iam_policy.security_tooling
        security_tooling_read = aws_iam_policy.security_tooling_read
        audit_evidence        = aws_iam_policy.audit_evidence
        audit_evidence_read   = aws_iam_policy.audit_evidence_read
        audit_evidence_2      = aws_iam_policy.audit_evidence_2
        audit_evidence_read_2 = aws_iam_policy.audit_evidence_read_2
        image_registry        = aws_iam_policy.image_registry
        image_registry_read   = aws_iam_policy.image_registry_read
        image_registry_roles  = values(aws_iam_policy.image_registry_roles)
        manage_2              = aws_iam_policy.manage_2
        boundary_read         = aws_iam_policy.boundary_read
        service_read          = aws_iam_policy.service_read
        service_manage        = aws_iam_policy.service_manage
        service_boundary      = values(aws_iam_policy.service_boundary)
        boundary              = values(aws_iam_policy.boundary)
      }] :
      length(jsondecode(file("../../../../conftest/plan/decl.json")).policy_plan.deployment_identity.customer_managed_policies) == length(toset(jsondecode(file("../../../../conftest/plan/decl.json")).policy_plan.deployment_identity.customer_managed_policies)) &&
      toset(keys(m)) == toset([for a in jsondecode(file("../../../../conftest/plan/decl.json")).policy_plan.deployment_identity.customer_managed_policies : trimprefix(a, "module.deployment_identity.module.github_oidc.aws_iam_policy.")]) &&
      alltrue([for p in flatten(values(m)) : length(p.policy) <= (endswith(p.name, "-ci-service-resource-boundary") ? 6000 : 5529)])
    ])
    error_message = "customer managed policy が決定21 の長さ（5,529 文字。払い出しの資源の role の boundary は 6,000 文字）を超えているか、長さを測る policy の集合が conftest/plan/decl.json の deployment_identity.customer_managed_policies と一致していないか、宣言に重複があります。"
  }

  assert {
    condition = [for p in [
      aws_iam_role_policy.apply_identity.policy,
      aws_iam_policy.manage.policy,
      aws_iam_policy.workload_read.policy,
      ] : [for s in jsondecode(p).Statement : s.Sid if contains(["ReadChatbotServiceLinkedRole", "CreateChatbotServiceLinkedRole", "UpdateChatbotServiceLinkedRole"], s.Sid)]
    ] == [["ReadChatbotServiceLinkedRole"], ["CreateChatbotServiceLinkedRole", "UpdateChatbotServiceLinkedRole"], ["ReadChatbotServiceLinkedRole"]]
    error_message = "aws の partition の境界の入力で、長さを測る plan・apply-identity の inline policy、manage、workload の読み取りの policy に、aws でだけ置く Chatbot の service-linked role の文が入っていません。"
  }

  # 委任管理者の指定のリージョンの Deny は、使うリージョン（provider の region と us-east-1）に限る（repository-wide/ADR-0209 決定4・8）。
  assert {
    condition     = [for d in [aws_iam_policy.governance_read_3[0].policy, aws_iam_policy.governance_2[0].policy, aws_iam_role_policy.this["plan"].policy] : one([for s in jsondecode(d).Statement : s.Condition.StringNotEquals["aws:RequestedRegion"] if s.Sid == "DenyDelegatedAdminOutsideRegions"])] == [["ap-southeast-2", "us-east-1"], ["ap-southeast-2", "us-east-1"], ["ap-southeast-2", "us-east-1"]]
    error_message = "-governance-read-3 と -governance-2 と plan の inline policy の委任管理者の指定のリージョンの Deny が、使うリージョン（provider の region と us-east-1）の外を拒んでいません。"
  }

  assert {
    condition     = alltrue([for k, e in aws_iam_role_policy_attachments_exclusive.this : length(e.policy_arns) <= 10])
    error_message = "境界の入力で、role の managed policy の付与が 10 枚を超えています（決定21）。"
  }

  # inline policy は role ごとに 9,216 文字（10,240 文字の 90%）以下（決定21）。
  assert {
    condition     = alltrue([for x in concat([for k, x in aws_iam_role_policy.this : { name = k, length = length(x.policy) }], [{ name = "apply_identity", length = length(aws_iam_role_policy.apply_identity.policy) }], [for k, x in aws_iam_role_policy.service : { name = format("service-%s", k), length = length(x.policy) }]) : x.length <= 9216])
    error_message = "境界の入力で、role の inline policy のどれかが 9,216 文字（10,240 文字の 90%）を超えています。"
  }
  # 組織の入力が決定21 の境界の最長（RCP の24件・10文字の ID、4つの OU、12桁の5つのメンバー、5つの型、最長の ID の形）で、24件の policy の ARN が
  # 統制の読み取りの文に過不足なく並ぶこと。fixture が短くなると、長さの assert は短い文書で通る。
  assert {
    condition = (
      can(regex("^o-[0-9a-z]{10}$", var.organization.id)) && can(regex("/r-[0-9a-z]{4}$", var.organization.root_arn)) &&
      length(var.organization.organizational_unit_arns) == 4 && alltrue([for a in values(var.organization.organizational_unit_arns) : can(regex("/ou-[0-9a-z]{4}-[0-9a-z]{8}$", a))]) &&
      length(var.organization.member_account_arns) == 5 && alltrue([for a in concat([var.organization.management_account_arn], values(var.organization.member_account_arns)) : can(regex("/[0-9]{12}$", a))]) &&
      toset(var.organization.policy_types) == toset(["DECLARATIVE_POLICY_EC2", "GUARDDUTY_POLICY", "INSPECTOR_POLICY", "RESOURCE_CONTROL_POLICY", "SERVICE_CONTROL_POLICY"]) &&
      length(toset(values(var.organization.policy_arns))) == 24 && alltrue([for a in values(var.organization.policy_arns) : can(regex("/resource_control_policy/p-[0-9a-z_]{10}$", a))]) &&
      toset(flatten([for st in jsondecode(aws_iam_policy.governance_read_3[0].policy).Statement : st.Resource if try(st.Sid, "") == "ReadOrganizationPoliciesByArn"])) == toset(values(var.organization.policy_arns))
    )
    error_message = "境界の run の organization が、決定21 の境界の最長の形（RCP の24件・10文字の ID、4つの OU、5つのメンバー）でないか、policy の ARN が統制の読み取りの文書に並んでいません。"
  }
}

run "policy_length_outside_admin_aws" {
  command   = apply
  state_key = "policy_length_outside_admin_aws"

  assert {
    condition     = contains([for st in jsondecode(aws_iam_policy.audit_evidence[0].policy).Statement : st.Sid], "PutWorkloadObjectLock") && contains([for st in jsondecode(aws_iam_policy.workload_read_2.policy).Statement : st.Sid], "DescribeOrganization") && length(aws_iam_policy.audit_evidence_read) == 1 && keys(aws_iam_policy.boundary) == ["audit-evidence-config", "audit-evidence-guardduty", "ops-notification"]
    error_message = "境界の入力の env で、audit-evidence の policy に Object Lock の文が、workload-read-2 に DescribeOrganization の文が、audit-evidence の読み取りの policy と boundary がありません。"
  }

  variables {
    log_archive_account_id       = format("%012d", 21)
    env                          = "log-archive"
    audit_evidence_sources       = { config_account_ids = [for i in range(16) : format("%012d", 111111111100 + i)], guardduty_finding_account_ids = [for i in range(16) : format("%012d", 222222222200 + i)] }
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
    name_prefix                  = "abcdefghijklmnopqrstuvwxyz0123456-log-archive"
    state_bucket_arn             = format("arn:aws:s3:::%063d", 1)
    state_key_arn                = "arn:aws:kms:ap-southeast-2:123456789012:key/1234abcd-12ab-34cd-56ef-1234567890ab"
    output_key_arn               = "arn:aws:kms:ap-southeast-2:123456789012:key/5678abcd-12ab-34cd-56ef-1234567890ab"
    plan_output_bucket_arn       = format("arn:aws:s3:::%063d", 2)
    apply_output_bucket_arn      = format("arn:aws:s3:::%063d", 3)
    break_glass_arns             = [for i in range(4) : format("arn:aws:iam::123456789012:group/break-glass/%0128d", i)]
  }

  override_data {
    target = data.aws_partition.current
    values = { partition = "aws" }
  }
  override_data {
    target = data.aws_region.current
    values = { region = "ap-southeast-2" }
  }
  override_resource {
    target = aws_iam_openid_connect_provider.github
    values = { arn = "arn:aws:iam::123456789012:oidc-provider/token.actions.githubusercontent.com" }
  }

  assert {
    condition = (
      data.aws_partition.current.partition == "aws"
    )
    error_message = "境界の入力の partition が aws ではありません。"
  }

  assert {
    condition = (
      contains(var.aws_partitions["aws"], data.aws_region.current.region) &&
      length(data.aws_region.current.region) == max([for r in var.aws_partitions["aws"] : length(r)]...)
    )
    error_message = "境界の入力の region が、aws の partition の中で最も長いものになっていません。"
  }

  assert {
    condition = alltrue([
      for a in [var.state_bucket_arn, var.plan_output_bucket_arn, var.apply_output_bucket_arn, aws_iam_openid_connect_provider.github.arn] :
      startswith(a, "arn:${data.aws_partition.current.partition}:")
    ])
    error_message = "境界の入力の Bucket か OIDC provider の ARN が、境界の partition のものになっていません。"
  }

  assert {
    condition = alltrue([
      for a in [var.state_bucket_arn, var.plan_output_bucket_arn, var.apply_output_bucket_arn] :
      length(trimprefix(a, "arn:${data.aws_partition.current.partition}:s3:::")) == 63
    ])
    error_message = "境界の入力の長さが、Bucket 名の 63 文字になっていません。"
  }

  assert {
    condition = (
      length(var.break_glass_arns) == 4 &&
      alltrue([for a in var.break_glass_arns : strcontains(a, ":group/") && length(element(split("/", a), 2)) == 128])
    )
    error_message = "境界の入力の break-glass が、名前が上限の group 4つになっていません。"
  }

  assert {
    condition     = length(aws_iam_role.this["unlock_identity"].name) == 64
    error_message = "境界の入力で、最も長い role 名が IAM の上限の 64 文字になっていません。"
  }

  assert {
    condition     = alltrue(concat([for a in flatten([for s in concat(jsondecode(aws_iam_policy.manage.policy).Statement, jsondecode(aws_iam_role_policy.apply_identity.policy).Statement) : s.Condition.ArnEquals["iam:PolicyARN"] if contains(["AttachApplyWorkloadPolicy", "AttachPlanReadPolicy", "AttachApplyIdentityPolicies"], try(s.Sid, ""))]) : length(element(split("/", a), 1)) <= 128], [for p in values(aws_iam_policy.boundary) : length(p.name) <= 128]))
    error_message = "境界の入力で、CI の customer managed policy の名前が IAM の上限の 128 文字を超えています。"
  }

  assert {
    condition     = length(aws_iam_role_policy.this) == 7
    error_message = "apply-identity 以外の role の inline policy の数が7つではありません。測る policy を見直してください。"
  }

  assert {
    condition     = alltrue([for p in values(aws_iam_role_policy.this) : length(p.policy) <= 10240])
    error_message = "inline policy が 10,240 文字を超えている role があります: ${join(", ", [for k, p in aws_iam_role_policy.this : k if length(p.policy) > 10240])}"
  }

  assert {
    condition     = length(aws_iam_role_policy.apply_identity.policy) <= 10240
    error_message = "apply-identity の role の inline policy が 10,240 文字を超えています。"
  }

  assert {
    condition     = length(aws_iam_policy.boundary) == 3 && length(aws_iam_policy.workload.policy) <= 6144 && length(aws_iam_policy.workload_read.policy) <= 6144 && length(aws_iam_policy.workload_2.policy) <= 6144 && length(aws_iam_policy.workload_read_2.policy) <= 6144 && length(aws_iam_policy.workload_3.policy) <= 6144
    error_message = "apply の role の workload の policy が 6,144 文字を超えているか、boundary の数が3つではありません。測る policy を見直してください。"
  }

  assert {
    condition     = alltrue([for p in concat([aws_iam_policy.workload, aws_iam_policy.workload_2, aws_iam_policy.workload_read, aws_iam_policy.workload_read_2], aws_iam_policy.governance_3, aws_iam_policy.governance_5, aws_iam_policy.members) : length(p.policy) <= 5529])
    error_message = "apply の role の workload・workload-2・workload-read・workload-read-2 か、apply-identity の role の governance-3・governance-5・members の policy が 5,529 文字（6,144 文字の 90%）を超えています（決定21。同じ role の同じ役割の policy へ完結した文を移してください）: ${join(", ", [for p in concat([aws_iam_policy.workload, aws_iam_policy.workload_2, aws_iam_policy.workload_read, aws_iam_policy.workload_read_2], aws_iam_policy.governance_3, aws_iam_policy.governance_5, aws_iam_policy.members) : "${p.name}=${length(p.policy)}" if length(p.policy) > 5529])}"
  }

  assert {
    condition     = keys(aws_iam_policy.boundary) == ["audit-evidence-config", "audit-evidence-guardduty", "ops-notification"] && alltrue([for p in values(aws_iam_policy.boundary) : length(p.policy) <= 5529])
    error_message = "boundary が無いか、上限の 90%（5,529 文字。deployment-identity/ADR-0201 決定21）を超えています: env=${var.env} partition=${data.aws_partition.current.partition} ${join(", ", [for k, p in aws_iam_policy.boundary : "${k}=${length(p.policy)}"])}"
  }

  assert {
    condition     = one([for st in jsondecode(aws_iam_policy.boundary["ops-notification"].policy).Statement : st.Resource if(st.Effect == "Allow" && try(st.Action, "") == "sns:Publish")]) == ["arn:aws:sns:ap-southeast-2:123456789012:abcdefghijklmnopqrstuvwxyz0123456-log-archive-ops-notification", "arn:aws:sns:us-east-1:123456789012:abcdefghijklmnopqrstuvwxyz0123456-log-archive-ops-notification-us-east-1"]
    error_message = "aws の partition の境界の入力で、us-east-1 の ARN が足されていません。"
  }

  assert {
    condition = (
      length(one([for st in jsondecode(aws_iam_policy.workload_read.policy).Statement : st.Resource if st.Sid == "ReadWorkloadTopics"])) == 2 &&
      length(one([for st in jsondecode(aws_iam_policy.workload.policy).Statement : st.Resource if st.Sid == "ManageWorkloadSchedules"])) == 4 &&
      one([for st in jsondecode(aws_iam_policy.boundary["ops-notification"].policy).Statement : [st.Resource, st.Condition.StringEquals["kms:ViaService"]] if(st.Effect == "Allow" && can(st.Condition.StringEquals["kms:ViaService"]) && try(st.Action, null) == ["kms:Decrypt", "kms:GenerateDataKey"] && alltrue([for v in st.Condition.StringEquals["kms:ViaService"] : startswith(v, "sns.")]))]) == [
        [for r in [data.aws_region.current.region, "us-east-1"] : "arn:${data.aws_partition.current.partition}:kms:${r}:${data.aws_caller_identity.current.account_id}:key/*"],
        ["sns.${data.aws_region.current.region}.amazonaws.com", "sns.us-east-1.amazonaws.com"],
      ]
    )
    error_message = "aws の partition の境界の入力で、workload の2つの policy と boundary が2つの region の形になっていません。"
  }

  # 公開入力の上限（各16件）の Config と GuardDuty を同時に渡しても、両 boundary は 5,529 文字以内に収まり、
  # 保管庫の複製は各 ID の完全な接頭辞だけを許す（deployment-identity/ADR-0201 決定15・21）。
  assert {
    condition     = alltrue([for k in ["audit-evidence-config", "audit-evidence-guardduty"] : length(aws_iam_policy.boundary[k].policy) <= 5529]) && [for p in [aws_iam_policy.audit_evidence_2[0], aws_iam_policy.audit_evidence_read_2[0]] : length(one(jsondecode(p.policy).Statement).Resource)] == [32, 32]
    error_message = "Config と GuardDuty が各16件のとき、audit-evidence の boundary が上限の 90%（5,529 文字）を超えているか、長さを測る alarm の専用の頁が 32 の ARN を持っていません。"
  }

  # audit-evidence の2つの boundary は共有の Deny を持たず、Allow のどの文も、apply の role の共有の Deny（Sid の無い Deny）の
  # どの文とも、Action と Resource の両方では交わらない（決定15）。Action は glob を大文字・小文字を区別せずに当て、NotAction は
  # 列挙の外の Action を重なりとみなす。Resource は一方が wildcard を持たなければ他方の glob を当て、両方が持てば最初の
  # wildcard の前までの前方一致を重なりとみなす（重なりを見落とさない側に倒す）。Condition は見ない。
  assert {
    condition = (
      [for k in ["audit-evidence-config", "audit-evidence-guardduty"] : [for st in jsondecode(aws_iam_policy.boundary[k].policy).Statement : st.Effect]] == [for k in range(2) : ["Allow", "Allow", "Allow", "Allow"]] &&
      length([for s in jsondecode(aws_iam_role_policy.this["apply"].policy).Statement : s if s.Effect == "Deny" && !contains(keys(s), "Sid")]) == 6 &&
      # 照合が空振りしないよう、Allow は具体名の Action と ARN の Resource を持ち、Deny は Action か NotAction のどちらか一方の key と
      # Resource を持ち、その要素はどれも空白の無い印字可能な ASCII の文字列である。
      alltrue(flatten([for k in ["audit-evidence-config", "audit-evidence-guardduty"] : [for a in jsondecode(aws_iam_policy.boundary[k].policy).Statement : length(flatten([try(a.Action, [])])) > 0 && length(flatten([try(a.Resource, [])])) > 0 && alltrue([for x in flatten([try(a.Action, [])]) : can(regex("^[a-z0-9-]+:[A-Za-z0-9]+$", x))]) && alltrue([for r in flatten([try(a.Resource, [])]) : can(regex("^arn:[a-z-]+:[a-z0-9-]+:", r))])]])) &&
      alltrue([for d in [for s in jsondecode(aws_iam_role_policy.this["apply"].policy).Statement : s if s.Effect == "Deny" && !contains(keys(s), "Sid")] : contains(keys(d), "Resource") && contains(keys(d), "Action") != contains(keys(d), "NotAction") && length(flatten([try(d.Resource, [])])) > 0 && length(flatten([try(d.Action, d.NotAction, [])])) > 0 && alltrue([for x in flatten([try(d.Resource, []), try(d.Action, []), try(d.NotAction, [])]) : can(regex("^[!-~]+$", x))])]) &&
      alltrue(flatten([
        for k in ["audit-evidence-config", "audit-evidence-guardduty"] : [
          for a in jsondecode(aws_iam_policy.boundary[k].policy).Statement : [
            for d in [for s in jsondecode(aws_iam_role_policy.this["apply"].policy).Statement : s if s.Effect == "Deny" && !contains(keys(s), "Sid")] : !(
              anytrue([for x in flatten([a.Action]) : length(flatten([try(d.NotAction, [])])) > 0 ? !contains([for n in flatten([try(d.NotAction, [])]) : lower(n)], lower(x)) : anytrue([for q in flatten([try(d.Action, [])]) : can(regex(join("", ["^(?i)", replace(replace(replace(q, "/([.+^$()\\[\\]{}|\\\\])/", "\\$1"), "*", ".*"), "?", "."), "$"]), x))])]) &&
              anytrue(flatten([for r in flatten([a.Resource]) : [for q in flatten([d.Resource]) : can(regex(join("", ["^", replace(replace(replace(q, "/([.+^$()\\[\\]{}|\\\\])/", "\\$1"), "*", ".*"), "?", "."), "$"]), r)) || can(regex(join("", ["^", replace(replace(replace(r, "/([.+^$()\\[\\]{}|\\\\])/", "\\$1"), "*", ".*"), "?", "."), "$"]), q)) || (can(regex("[*?]", r)) && can(regex("[*?]", q)) && (startswith(split("*", replace(r, "?", "*"))[0], split("*", replace(q, "?", "*"))[0]) || startswith(split("*", replace(q, "?", "*"))[0], split("*", replace(r, "?", "*"))[0])))]]))
            )
          ]
        ]
      ]))
    )
    error_message = "audit-evidence の boundary が Allow の4文だけでないか、apply の role の共有の Deny が6文でないか、照合する文の Action・Resource が空か wildcard を含むか、boundary の Allow のどれかが共有の Deny のどれかと Action と Resource の両方で重なりえます（決定15。重なるなら共有の Deny を boundary に戻すかを決め直す）。"
  }

  assert {
    condition = (
      one([for st in jsondecode(aws_iam_policy.boundary["audit-evidence-config"].policy).Statement : st.Resource if try(st.Sid, "") == "ReplicateToVault"]) == [for i in range(16) : join("", ["arn:aws:s3:::abcdefghijklmnopqrstuvwxyz0123456-log-archive-audit-123456789012-ap-southeast-2-an/AWSLogs/", format("%012d", 111111111100 + i), "/Config/*"])] &&
      one([for st in jsondecode(aws_iam_policy.boundary["audit-evidence-guardduty"].policy).Statement : st.Resource if try(st.Sid, "") == "ReplicateToVault"]) == [for i in range(16) : join("", ["arn:aws:s3:::abcdefghijklmnopqrstuvwxyz0123456-log-archive-audit-123456789012-ap-southeast-2-an/AWSLogs/", format("%012d", 222222222200 + i), "/GuardDuty/*"])]
    )
    error_message = "Config と GuardDuty が各16件のとき、boundary の ReplicateToVault の Resource が、16件の ID の保管庫の完全な ARN になっていません。"
  }

  assert {
    condition = alltrue([
      for m in [{
        governance            = aws_iam_policy.governance
        governance_2          = aws_iam_policy.governance_2
        governance_5          = aws_iam_policy.governance_5
        governance_6          = aws_iam_policy.governance_6
        governance_read       = aws_iam_policy.governance_read
        governance_3          = aws_iam_policy.governance_3
        governance_4          = aws_iam_policy.governance_4
        governance_read_2     = aws_iam_policy.governance_read_2
        governance_read_3     = aws_iam_policy.governance_read_3
        members               = aws_iam_policy.members
        manage                = [aws_iam_policy.manage]
        workload              = [aws_iam_policy.workload]
        workload_read         = [aws_iam_policy.workload_read]
        workload_2            = [aws_iam_policy.workload_2]
        workload_read_2       = [aws_iam_policy.workload_read_2]
        workload_3            = [aws_iam_policy.workload_3]
        security_tooling      = aws_iam_policy.security_tooling
        security_tooling_read = aws_iam_policy.security_tooling_read
        audit_evidence        = aws_iam_policy.audit_evidence
        audit_evidence_read   = aws_iam_policy.audit_evidence_read
        audit_evidence_2      = aws_iam_policy.audit_evidence_2
        audit_evidence_read_2 = aws_iam_policy.audit_evidence_read_2
        image_registry        = aws_iam_policy.image_registry
        image_registry_read   = aws_iam_policy.image_registry_read
        image_registry_roles  = values(aws_iam_policy.image_registry_roles)
        manage_2              = aws_iam_policy.manage_2
        boundary_read         = aws_iam_policy.boundary_read
        service_read          = aws_iam_policy.service_read
        service_manage        = aws_iam_policy.service_manage
        service_boundary      = values(aws_iam_policy.service_boundary)
        boundary              = values(aws_iam_policy.boundary)
      }] :
      length(jsondecode(file("../../../../conftest/plan/decl.json")).policy_plan.deployment_identity.customer_managed_policies) == length(toset(jsondecode(file("../../../../conftest/plan/decl.json")).policy_plan.deployment_identity.customer_managed_policies)) &&
      toset(keys(m)) == toset([for a in jsondecode(file("../../../../conftest/plan/decl.json")).policy_plan.deployment_identity.customer_managed_policies : trimprefix(a, "module.deployment_identity.module.github_oidc.aws_iam_policy.")]) &&
      alltrue([for p in flatten(values(m)) : length(p.policy) <= (endswith(p.name, "-ci-service-resource-boundary") ? 6000 : 5529)])
    ])
    error_message = "customer managed policy が決定21 の長さ（5,529 文字。払い出しの資源の role の boundary は 6,000 文字）を超えているか、長さを測る policy の集合が conftest/plan/decl.json の deployment_identity.customer_managed_policies と一致していないか、宣言に重複があります。"
  }

  assert {
    condition = [for p in [
      aws_iam_role_policy.apply_identity.policy,
      aws_iam_policy.manage.policy,
      aws_iam_policy.workload_read.policy,
      ] : [for s in jsondecode(p).Statement : s.Sid if contains(["ReadChatbotServiceLinkedRole", "CreateChatbotServiceLinkedRole", "UpdateChatbotServiceLinkedRole"], s.Sid)]
    ] == [["ReadChatbotServiceLinkedRole"], ["CreateChatbotServiceLinkedRole", "UpdateChatbotServiceLinkedRole"], ["ReadChatbotServiceLinkedRole"]]
    error_message = "aws の partition の境界の入力で、長さを測る plan・apply-identity の inline policy、manage、workload の読み取りの policy に、aws でだけ置く Chatbot の service-linked role の文が入っていません。"
  }

  # inline policy は role ごとに 9,216 文字（10,240 文字の 90%）以下（決定21）。
  assert {
    condition     = alltrue([for x in concat([for k, x in aws_iam_role_policy.this : { name = k, length = length(x.policy) }], [{ name = "apply_identity", length = length(aws_iam_role_policy.apply_identity.policy) }], [for k, x in aws_iam_role_policy.service : { name = format("service-%s", k), length = length(x.policy) }]) : x.length <= 9216])
    error_message = "境界の入力で、role の inline policy のどれかが 9,216 文字（10,240 文字の 90%）を超えています。"
  }
}

run "policy_length_security" {
  command   = apply
  state_key = "policy_length_security"

  # access-analyzer の Action（wildcard を含む）を許す Allow の文の全体を、どの policy に在るかを数えて比べる。
  assert {
    condition = length(sort(flatten([for d in concat(
      [for p in [aws_iam_policy.manage, aws_iam_policy.workload, aws_iam_policy.workload_2, aws_iam_policy.workload_3, aws_iam_policy.workload_read, aws_iam_policy.workload_read_2] : p.policy],
      aws_iam_policy.governance[*].policy, aws_iam_policy.governance_2[*].policy, aws_iam_policy.governance_3[*].policy, aws_iam_policy.governance_4[*].policy,
      aws_iam_policy.governance_read[*].policy, aws_iam_policy.governance_read_2[*].policy, aws_iam_policy.governance_read_3[*].policy, aws_iam_policy.members[*].policy,
      aws_iam_policy.audit_evidence[*].policy, aws_iam_policy.audit_evidence_read[*].policy, aws_iam_policy.audit_evidence_2[*].policy, aws_iam_policy.audit_evidence_read_2[*].policy, aws_iam_policy.image_registry[*].policy, aws_iam_policy.image_registry_read[*].policy, [for p in values(aws_iam_policy.image_registry_roles) : p.policy], aws_iam_policy.manage_2[*].policy, aws_iam_policy.boundary_read[*].policy,
      aws_iam_policy.security_tooling[*].policy, aws_iam_policy.security_tooling_read[*].policy,
      [for p in values(aws_iam_policy.boundary) : p.policy],
      [for r in values(aws_iam_role_policy.this) : r.policy], [aws_iam_role_policy.apply_identity.policy],
    ) : [for st in jsondecode(d).Statement : jsonencode(st) if st.Effect == "Allow" && anytrue([for a in flatten([try(st.Action, []), try(st.NotAction, [])]) : can(regex("^(\\*|access-analyzer.*)$", lower(a)))])]]))) == 0
    error_message = "access-analyzer の Action を許す Allow の文が、期待の組（account-baseline の analyzer と、security の組織の analyzer の分）と違います。"
  }

  # 使うリージョンを持たない partition では、書き出し先の Allow と Deny を置かない。
  assert {
    condition = length(flatten([
      for d in [aws_iam_policy.security_tooling[0].policy, aws_iam_policy.security_tooling_read[0].policy, aws_iam_role_policy.this["plan"].policy, aws_iam_role_policy.this["apply"].policy] :
      [for st in jsondecode(d).Statement : st if length([for a in flatten([try(st.Action, []), try(st.NotAction, [])]) : a if startswith(a, "guardduty:")]) > 0]
    ])) == 0
    error_message = "使うリージョンを持たない partition の security の role に、GuardDuty の書き出し先の Allow か Deny があります。"
  }

  assert {
    condition     = length(aws_iam_policy.security_tooling) == 1 && length(aws_iam_policy.security_tooling_read) == 1 && keys(aws_iam_policy.boundary) == ["ops-notification", "security-tooling"] && contains([for st in jsondecode(aws_iam_policy.workload_read_2.policy).Statement : st.Sid], "DescribeOrganization")
    error_message = "境界の入力の env で、security-tooling の2つの policy と boundary か、workload-read-2 の DescribeOrganization の文がありません。"
  }

  # 文字数を測る文書が、aggregator の文を含むこと。ARN は、境界の入力の partition・region・name_prefix に従う。
  assert {
    condition = [
      [for st in jsondecode(aws_iam_policy.security_tooling[0].policy).Statement : [st.Sid, st.Effect, st.Action, st.Resource, try(st.Condition, null)] if contains(["PutConfigAggregator", "ListConfigDelegatedAdministrators", "PassConfigAggregatorRole"], st.Sid)],
      [for st in jsondecode(aws_iam_policy.security_tooling_read[0].policy).Statement : [st.Sid, st.Effect, st.Action, st.Resource, try(st.Condition, null)] if contains(["ConfigDescribeConfigurationAggregators", "ReadConfigAggregatorTags"], st.Sid)],
      [for st in jsondecode(aws_iam_policy.boundary["security-tooling"].policy).Statement : st.Action if st.Effect == "Allow" && st.Resource == "*"],
      ] == [
      [
        ["PutConfigAggregator", "Allow", "config:PutConfigurationAggregator", "arn:aws-us-gov:config:us-isof-south-1:123456789012:config-aggregator/*", { Null = { "aws:TagKeys" = "true" } }],
        ["ListConfigDelegatedAdministrators", "Allow", "organizations:ListDelegatedAdministrators", "*", null],
        ["PassConfigAggregatorRole", "Allow", "iam:PassRole", "arn:aws-us-gov:iam::123456789012:role/abcdefghijklmnopqrstuvwxyz0123456789-security-sec-config-org", { StringEquals = { "iam:PassedToService" = ["config.amazonaws.com"] } }],
      ],
      [
        ["ConfigDescribeConfigurationAggregators", "Allow", "config:DescribeConfigurationAggregators", "*", { StringEquals = { "aws:RequestedRegion" = "us-isof-south-1" } }],
        ["ReadConfigAggregatorTags", "Allow", "config:ListTagsForResource", "arn:aws-us-gov:config:us-isof-south-1:123456789012:config-aggregator/*", null],
      ],
      ["organizations:DescribeOrganization", "organizations:ListAWSServiceAccessForOrganization", "organizations:ListAccounts", "organizations:ListDelegatedAdministrators"],
    ]
    error_message = "境界の入力で、文字数を測る security-tooling の2つの policy と boundary が aggregator の文を含まないか、文の Effect・Action・Resource・条件が、入力の partition・region・name_prefix に従う形ではありません。"
  }

  variables {
    # 組織の構成物の ARN。決定21 の入力 organization の境界の最長（policy 24・OU 4・メンバー 5、policy は ID が10文字で型の名前が最も長いもの）で長さを測る。
    organization = {
      id                       = "o-0000000001"
      root_arn                 = "arn:aws-us-gov:organizations::123456789012:root/o-0000000001/r-0001"
      management_account_arn   = "arn:aws-us-gov:organizations::123456789012:account/o-0000000001/123456789012"
      member_account_arns      = { for i, e in ["dev", "stg", "prd", "security", "log-archive"] : e => format("arn:aws-us-gov:organizations::123456789012:account/o-0000000001/%012d", i + 31) }
      organizational_unit_arns = { for i, n in ["Security", "Workloads", "Prod", "NonProd"] : n => format("arn:aws-us-gov:organizations::123456789012:ou/o-0000000001/ou-0001-%08d", i + 1) }
      policy_arns              = { for i in range(24) : format("p%02d", i) => format("arn:aws-us-gov:organizations::123456789012:policy/o-0000000001/resource_control_policy/p-%010d", i + 1) }
      policy_types             = ["DECLARATIVE_POLICY_EC2", "GUARDDUTY_POLICY", "INSPECTOR_POLICY", "RESOURCE_CONTROL_POLICY", "SERVICE_CONTROL_POLICY"]
    }
    log_archive_account_id       = format("%012d", 21)
    env                          = "security"
    organization_id              = "o-abcdefghij"
    management_account_id        = "444444444444"
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
    name_prefix                  = "abcdefghijklmnopqrstuvwxyz0123456789-security"
    state_bucket_arn             = format("arn:aws-us-gov:s3:::%063d", 1)
    state_key_arn                = "arn:aws-us-gov:kms:us-isof-south-1:123456789012:key/1234abcd-12ab-34cd-56ef-1234567890ab"
    output_key_arn               = "arn:aws-us-gov:kms:us-isof-south-1:123456789012:key/5678abcd-12ab-34cd-56ef-1234567890ab"
    plan_output_bucket_arn       = format("arn:aws-us-gov:s3:::%063d", 2)
    apply_output_bucket_arn      = format("arn:aws-us-gov:s3:::%063d", 3)
    break_glass_arns             = [for i in range(4) : format("arn:aws-us-gov:iam::123456789012:group/break-glass/%0128d", i)]
  }

  override_data {
    target = data.aws_partition.current
    values = { partition = "aws-us-gov" }
  }
  override_data {
    target = data.aws_region.current
    values = { region = "us-isof-south-1" }
  }
  override_resource {
    target = aws_iam_openid_connect_provider.github
    values = { arn = "arn:aws-us-gov:iam::123456789012:oidc-provider/token.actions.githubusercontent.com" }
  }

  assert {
    condition = (
      contains(keys(var.aws_partitions), data.aws_partition.current.partition) &&
      length(data.aws_partition.current.partition) == max([for p in keys(var.aws_partitions) : length(p)]...)
    )
    error_message = "境界の入力の partition が、aws_partitions の中で最も長いものになっていません。"
  }

  assert {
    condition = (
      contains(flatten(values(var.aws_partitions)), data.aws_region.current.region) &&
      length(data.aws_region.current.region) == max([for r in flatten(values(var.aws_partitions)) : length(r)]...)
    )
    error_message = "境界の入力の region が、aws_partitions の中で最も長いものになっていません。"
  }

  assert {
    condition = alltrue([
      for a in [var.state_bucket_arn, var.plan_output_bucket_arn, var.apply_output_bucket_arn, aws_iam_openid_connect_provider.github.arn] :
      startswith(a, "arn:${data.aws_partition.current.partition}:")
    ])
    error_message = "境界の入力の Bucket か OIDC provider の ARN が、境界の partition のものになっていません。"
  }

  assert {
    condition = alltrue([
      for a in [var.state_bucket_arn, var.plan_output_bucket_arn, var.apply_output_bucket_arn] :
      length(trimprefix(a, "arn:${data.aws_partition.current.partition}:s3:::")) == 63
    ])
    error_message = "境界の入力の長さが、Bucket 名の 63 文字になっていません。"
  }

  assert {
    condition = (
      length(var.break_glass_arns) == 4 &&
      alltrue([for a in var.break_glass_arns : strcontains(a, ":group/") && length(element(split("/", a), 2)) == 128])
    )
    error_message = "境界の入力の break-glass が、名前が上限の group 4つになっていません。"
  }

  assert {
    condition     = length(aws_iam_role.this["unlock_identity"].name) == 64
    error_message = "境界の入力で、最も長い role 名が IAM の上限の 64 文字になっていません。"
  }

  assert {
    condition     = alltrue(concat([for a in flatten([for s in concat(jsondecode(aws_iam_policy.manage.policy).Statement, jsondecode(aws_iam_role_policy.apply_identity.policy).Statement) : s.Condition.ArnEquals["iam:PolicyARN"] if contains(["AttachApplyWorkloadPolicy", "AttachPlanReadPolicy", "AttachApplyIdentityPolicies"], try(s.Sid, ""))]) : length(element(split("/", a), 1)) <= 128], [for p in values(aws_iam_policy.boundary) : length(p.name) <= 128]))
    error_message = "境界の入力で、CI の customer managed policy の名前が IAM の上限の 128 文字を超えています。"
  }

  assert {
    condition     = length(aws_iam_role_policy.this) == 7
    error_message = "apply-identity 以外の role の inline policy の数が7つではありません。測る policy を見直してください。"
  }

  assert {
    condition     = alltrue([for p in values(aws_iam_role_policy.this) : length(p.policy) <= 10240])
    error_message = "inline policy が 10,240 文字を超えている role があります: ${join(", ", [for k, p in aws_iam_role_policy.this : k if length(p.policy) > 10240])}"
  }

  assert {
    condition     = length(aws_iam_role_policy.apply_identity.policy) <= 10240
    error_message = "apply-identity の role の inline policy が 10,240 文字を超えています。"
  }

  assert {
    condition     = length(aws_iam_policy.boundary) == 2 && length(aws_iam_policy.workload.policy) <= 6144 && length(aws_iam_policy.workload_read.policy) <= 6144 && length(aws_iam_policy.workload_2.policy) <= 6144 && length(aws_iam_policy.workload_read_2.policy) <= 6144 && length(aws_iam_policy.workload_3.policy) <= 6144
    error_message = "apply の role の workload の policy が 6,144 文字を超えているか、boundary の数が2つではありません。測る policy を見直してください。"
  }

  assert {
    condition     = alltrue([for p in concat([aws_iam_policy.workload, aws_iam_policy.workload_2, aws_iam_policy.workload_read, aws_iam_policy.workload_read_2], aws_iam_policy.governance_3, aws_iam_policy.governance_5, aws_iam_policy.members) : length(p.policy) <= 5529])
    error_message = "apply の role の workload・workload-2・workload-read・workload-read-2 か、apply-identity の role の governance-3・governance-5・members の policy が 5,529 文字（6,144 文字の 90%）を超えています（決定21。同じ role の同じ役割の policy へ完結した文を移してください）: ${join(", ", [for p in concat([aws_iam_policy.workload, aws_iam_policy.workload_2, aws_iam_policy.workload_read, aws_iam_policy.workload_read_2], aws_iam_policy.governance_3, aws_iam_policy.governance_5, aws_iam_policy.members) : "${p.name}=${length(p.policy)}" if length(p.policy) > 5529])}"
  }

  assert {
    condition     = keys(aws_iam_policy.boundary) == ["ops-notification", "security-tooling"] && alltrue([for p in values(aws_iam_policy.boundary) : length(p.policy) <= 5529])
    error_message = "boundary が無いか、上限の 90%（5,529 文字。deployment-identity/ADR-0201 決定21）を超えています: env=${var.env} partition=${data.aws_partition.current.partition} ${join(", ", [for k, p in aws_iam_policy.boundary : "${k}=${length(p.policy)}"])}"
  }

  assert {
    condition = alltrue([
      for m in [{
        governance            = aws_iam_policy.governance
        governance_2          = aws_iam_policy.governance_2
        governance_5          = aws_iam_policy.governance_5
        governance_6          = aws_iam_policy.governance_6
        governance_read       = aws_iam_policy.governance_read
        governance_3          = aws_iam_policy.governance_3
        governance_4          = aws_iam_policy.governance_4
        governance_read_2     = aws_iam_policy.governance_read_2
        governance_read_3     = aws_iam_policy.governance_read_3
        members               = aws_iam_policy.members
        manage                = [aws_iam_policy.manage]
        workload              = [aws_iam_policy.workload]
        workload_read         = [aws_iam_policy.workload_read]
        workload_2            = [aws_iam_policy.workload_2]
        workload_read_2       = [aws_iam_policy.workload_read_2]
        workload_3            = [aws_iam_policy.workload_3]
        security_tooling      = aws_iam_policy.security_tooling
        security_tooling_read = aws_iam_policy.security_tooling_read
        audit_evidence        = aws_iam_policy.audit_evidence
        audit_evidence_read   = aws_iam_policy.audit_evidence_read
        audit_evidence_2      = aws_iam_policy.audit_evidence_2
        audit_evidence_read_2 = aws_iam_policy.audit_evidence_read_2
        image_registry        = aws_iam_policy.image_registry
        image_registry_read   = aws_iam_policy.image_registry_read
        image_registry_roles  = values(aws_iam_policy.image_registry_roles)
        manage_2              = aws_iam_policy.manage_2
        boundary_read         = aws_iam_policy.boundary_read
        service_read          = aws_iam_policy.service_read
        service_manage        = aws_iam_policy.service_manage
        service_boundary      = values(aws_iam_policy.service_boundary)
        boundary              = values(aws_iam_policy.boundary)
      }] :
      length(jsondecode(file("../../../../conftest/plan/decl.json")).policy_plan.deployment_identity.customer_managed_policies) == length(toset(jsondecode(file("../../../../conftest/plan/decl.json")).policy_plan.deployment_identity.customer_managed_policies)) &&
      toset(keys(m)) == toset([for a in jsondecode(file("../../../../conftest/plan/decl.json")).policy_plan.deployment_identity.customer_managed_policies : trimprefix(a, "module.deployment_identity.module.github_oidc.aws_iam_policy.")]) &&
      alltrue([for p in flatten(values(m)) : length(p.policy) <= (endswith(p.name, "-ci-service-resource-boundary") ? 6000 : 5529)])
    ])
    error_message = "customer managed policy が決定21 の長さ（5,529 文字。払い出しの資源の role の boundary は 6,000 文字）を超えているか、長さを測る policy の集合が conftest/plan/decl.json の deployment_identity.customer_managed_policies と一致していないか、宣言に重複があります。"
  }

  # 使うリージョンを持たない partition では、Macie の Allow と Deny を置かない。
  assert {
    condition     = alltrue([for d in [aws_iam_policy.security_tooling[0].policy, aws_iam_policy.security_tooling_read[0].policy, aws_iam_role_policy.this["plan"].policy, aws_iam_role_policy.this["apply"].policy] : !strcontains(d, "macie2:") && !strcontains(d, "DenyMacieOutsideUsedRegions")])
    error_message = "aws-us-gov の境界の入力で、使うリージョンを持たない partition の security の role に、Macie の Allow か Deny があります。"
  }
  assert {
    condition     = alltrue([for d in [aws_iam_policy.security_tooling[0].policy, aws_iam_policy.security_tooling_read[0].policy] : !strcontains(d, "access-analyzer:") && !strcontains(d, "organization-external")])
    error_message = "aws-us-gov の境界の入力で、使うリージョンを持たない partition の security-tooling の policy に、組織の analyzer の文があります。"
  }

  # inline policy は role ごとに 9,216 文字（10,240 文字の 90%）以下（決定21）。
  assert {
    condition     = alltrue([for x in concat([for k, x in aws_iam_role_policy.this : { name = k, length = length(x.policy) }], [{ name = "apply_identity", length = length(aws_iam_role_policy.apply_identity.policy) }], [for k, x in aws_iam_role_policy.service : { name = format("service-%s", k), length = length(x.policy) }]) : x.length <= 9216])
    error_message = "境界の入力で、role の inline policy のどれかが 9,216 文字（10,240 文字の 90%）を超えています。"
  }
}

run "policy_length_security_aws" {
  command   = apply
  state_key = "policy_length_security_aws"

  # access-analyzer の Action（wildcard を含む）を許す Allow の文の全体を、どの policy に在るかを数えて比べる。
  assert {
    condition = sort(flatten([for d in concat(
      [for p in [aws_iam_policy.manage, aws_iam_policy.workload, aws_iam_policy.workload_2, aws_iam_policy.workload_3, aws_iam_policy.workload_read, aws_iam_policy.workload_read_2] : p.policy],
      aws_iam_policy.governance[*].policy, aws_iam_policy.governance_2[*].policy, aws_iam_policy.governance_3[*].policy, aws_iam_policy.governance_4[*].policy,
      aws_iam_policy.governance_read[*].policy, aws_iam_policy.governance_read_2[*].policy, aws_iam_policy.governance_read_3[*].policy, aws_iam_policy.members[*].policy,
      aws_iam_policy.audit_evidence[*].policy, aws_iam_policy.audit_evidence_read[*].policy, aws_iam_policy.audit_evidence_2[*].policy, aws_iam_policy.audit_evidence_read_2[*].policy, aws_iam_policy.image_registry[*].policy, aws_iam_policy.image_registry_read[*].policy, [for p in values(aws_iam_policy.image_registry_roles) : p.policy], aws_iam_policy.manage_2[*].policy, aws_iam_policy.boundary_read[*].policy,
      aws_iam_policy.security_tooling[*].policy, aws_iam_policy.security_tooling_read[*].policy,
      [for p in values(aws_iam_policy.boundary) : p.policy],
      [for r in values(aws_iam_role_policy.this) : r.policy], [aws_iam_role_policy.apply_identity.policy],
      ) : [for st in jsondecode(d).Statement : jsonencode(st) if st.Effect == "Allow" && anytrue([for a in flatten([try(st.Action, []), try(st.NotAction, [])]) : can(regex("^(\\*|access-analyzer.*)$", lower(a)))])]])) == sort([for st in [
      { Sid = "CreateAnalyzers", Effect = "Allow", Action = "access-analyzer:CreateAnalyzer", Resource = "arn:aws:access-analyzer:*:123456789012:analyzer/abcdefghijklmnopqrstuvwxyz0123456789-security-external" },
      { Sid = "CreateOrganizationAnalyzers", Effect = "Allow", Action = "access-analyzer:CreateAnalyzer", Resource = ["arn:aws:access-analyzer:ap-southeast-2:123456789012:analyzer/abcdefghijklmnopqrstuvwxyz0123456789-organization-external", "arn:aws:access-analyzer:us-east-1:123456789012:analyzer/abcdefghijklmnopqrstuvwxyz0123456789-organization-external"] },
      { Sid = "ReadAnalyzers", Effect = "Allow", Action = "access-analyzer:GetAnalyzer", Resource = "arn:aws:access-analyzer:*:123456789012:analyzer/abcdefghijklmnopqrstuvwxyz0123456789-security-external" },
      { Sid = "ReadOrganizationAnalyzers", Effect = "Allow", Action = "access-analyzer:GetAnalyzer", Resource = ["arn:aws:access-analyzer:ap-southeast-2:123456789012:analyzer/abcdefghijklmnopqrstuvwxyz0123456789-organization-external", "arn:aws:access-analyzer:us-east-1:123456789012:analyzer/abcdefghijklmnopqrstuvwxyz0123456789-organization-external"] },
    ] : jsonencode(st)])
    error_message = "access-analyzer の Action を許す Allow の文が、期待の組（account-baseline の analyzer と、security の組織の analyzer の分）と違います。"
  }

  assert {
    condition     = length(aws_iam_policy.security_tooling) == 1 && length(aws_iam_policy.security_tooling_read) == 1 && keys(aws_iam_policy.boundary) == ["ops-notification", "security-tooling"] && contains([for st in jsondecode(aws_iam_policy.workload_read_2.policy).Statement : st.Sid], "DescribeOrganization")
    error_message = "境界の入力の env で、security-tooling の2つの policy と boundary か、workload-read-2 の DescribeOrganization の文がありません。"
  }

  # 文字数を測る文書が、aggregator の文を含むこと。ARN は、境界の入力の partition・region・name_prefix に従う。
  assert {
    condition = [
      [for st in jsondecode(aws_iam_policy.security_tooling[0].policy).Statement : [st.Sid, st.Effect, st.Action, st.Resource, try(st.Condition, null)] if contains(["PutConfigAggregator", "ListConfigDelegatedAdministrators", "PassConfigAggregatorRole"], st.Sid)],
      [for st in jsondecode(aws_iam_policy.security_tooling_read[0].policy).Statement : [st.Sid, st.Effect, st.Action, st.Resource, try(st.Condition, null)] if contains(["ConfigDescribeConfigurationAggregators", "ReadConfigAggregatorTags"], st.Sid)],
      [for st in jsondecode(aws_iam_policy.boundary["security-tooling"].policy).Statement : st.Action if st.Effect == "Allow" && st.Resource == "*"],
      ] == [
      [
        ["PutConfigAggregator", "Allow", "config:PutConfigurationAggregator", "arn:aws:config:ap-southeast-2:123456789012:config-aggregator/*", { Null = { "aws:TagKeys" = "true" } }],
        ["ListConfigDelegatedAdministrators", "Allow", "organizations:ListDelegatedAdministrators", "*", null],
        ["PassConfigAggregatorRole", "Allow", "iam:PassRole", "arn:aws:iam::123456789012:role/abcdefghijklmnopqrstuvwxyz0123456789-security-sec-config-org", { StringEquals = { "iam:PassedToService" = ["config.amazonaws.com"] } }],
      ],
      [
        ["ConfigDescribeConfigurationAggregators", "Allow", "config:DescribeConfigurationAggregators", "*", { StringEquals = { "aws:RequestedRegion" = "ap-southeast-2" } }],
        ["ReadConfigAggregatorTags", "Allow", "config:ListTagsForResource", "arn:aws:config:ap-southeast-2:123456789012:config-aggregator/*", null],
      ],
      ["organizations:DescribeOrganization", "organizations:ListAWSServiceAccessForOrganization", "organizations:ListAccounts", "organizations:ListDelegatedAdministrators"],
    ]
    error_message = "境界の入力で、文字数を測る security-tooling の2つの policy と boundary が aggregator の文を含まないか、文の Effect・Action・Resource・条件が、入力の partition・region・name_prefix に従う形ではありません。"
  }

  # 文字数を測る文書が、使うリージョンの数だけ ARN を持つ組織の analyzer の文を含むこと。
  assert {
    condition = [for p in [aws_iam_policy.security_tooling[0], aws_iam_policy.security_tooling_read[0]] : [for st in jsondecode(p.policy).Statement : [st.Sid, st.Effect, st.Action, st.Resource] if contains(["CreateOrganizationAnalyzers", "ReadOrganizationAnalyzers"], st.Sid)]] == [
      [["CreateOrganizationAnalyzers", "Allow", "access-analyzer:CreateAnalyzer", [for r in ["ap-southeast-2", "us-east-1"] : "arn:aws:access-analyzer:${r}:123456789012:analyzer/abcdefghijklmnopqrstuvwxyz0123456789-organization-external"]]],
      [["ReadOrganizationAnalyzers", "Allow", "access-analyzer:GetAnalyzer", [for r in ["ap-southeast-2", "us-east-1"] : "arn:aws:access-analyzer:${r}:123456789012:analyzer/abcdefghijklmnopqrstuvwxyz0123456789-organization-external"]]],
    ]
    error_message = "aws の境界の入力で、文字数を測る security-tooling の2つの policy が、使うリージョンの2つの ARN を持つ組織の analyzer の文を含んでいません。"
  }

  variables {
    organization = {
      id                       = "o-exampleorg"
      root_arn                 = "arn:aws:organizations::123456789012:root/o-exampleorg/r-ab12"
      management_account_arn   = "arn:aws:organizations::123456789012:account/o-exampleorg/123456789012"
      member_account_arns      = {}
      organizational_unit_arns = {}
      policy_arns              = {}
      policy_types             = []
    }
    log_archive_account_id       = format("%012d", 21)
    env                          = "security"
    organization_id              = "o-abcdefghij"
    management_account_id        = "444444444444"
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
    name_prefix                  = "abcdefghijklmnopqrstuvwxyz0123456789-security"
    state_bucket_arn             = format("arn:aws:s3:::%063d", 1)
    state_key_arn                = "arn:aws:kms:ap-southeast-2:123456789012:key/1234abcd-12ab-34cd-56ef-1234567890ab"
    output_key_arn               = "arn:aws:kms:ap-southeast-2:123456789012:key/5678abcd-12ab-34cd-56ef-1234567890ab"
    plan_output_bucket_arn       = format("arn:aws:s3:::%063d", 2)
    apply_output_bucket_arn      = format("arn:aws:s3:::%063d", 3)
    break_glass_arns             = [for i in range(4) : format("arn:aws:iam::123456789012:group/break-glass/%0128d", i)]
  }

  override_data {
    target = data.aws_partition.current
    values = { partition = "aws" }
  }
  override_data {
    target = data.aws_region.current
    values = { region = "ap-southeast-2" }
  }
  override_resource {
    target = aws_iam_openid_connect_provider.github
    values = { arn = "arn:aws:iam::123456789012:oidc-provider/token.actions.githubusercontent.com" }
  }

  assert {
    condition = (
      data.aws_partition.current.partition == "aws"
    )
    error_message = "境界の入力の partition が aws ではありません。"
  }

  assert {
    condition = (
      contains(var.aws_partitions["aws"], data.aws_region.current.region) &&
      length(data.aws_region.current.region) == max([for r in var.aws_partitions["aws"] : length(r)]...)
    )
    error_message = "境界の入力の region が、aws の partition の中で最も長いものになっていません。"
  }

  assert {
    condition = alltrue([
      for a in [var.state_bucket_arn, var.plan_output_bucket_arn, var.apply_output_bucket_arn, aws_iam_openid_connect_provider.github.arn] :
      startswith(a, "arn:${data.aws_partition.current.partition}:")
    ])
    error_message = "境界の入力の Bucket か OIDC provider の ARN が、境界の partition のものになっていません。"
  }

  assert {
    condition = alltrue([
      for a in [var.state_bucket_arn, var.plan_output_bucket_arn, var.apply_output_bucket_arn] :
      length(trimprefix(a, "arn:${data.aws_partition.current.partition}:s3:::")) == 63
    ])
    error_message = "境界の入力の長さが、Bucket 名の 63 文字になっていません。"
  }

  assert {
    condition = (
      length(var.break_glass_arns) == 4 &&
      alltrue([for a in var.break_glass_arns : strcontains(a, ":group/") && length(element(split("/", a), 2)) == 128])
    )
    error_message = "境界の入力の break-glass が、名前が上限の group 4つになっていません。"
  }

  assert {
    condition     = length(aws_iam_role.this["unlock_identity"].name) == 64
    error_message = "境界の入力で、最も長い role 名が IAM の上限の 64 文字になっていません。"
  }

  assert {
    condition     = alltrue(concat([for a in flatten([for s in concat(jsondecode(aws_iam_policy.manage.policy).Statement, jsondecode(aws_iam_role_policy.apply_identity.policy).Statement) : s.Condition.ArnEquals["iam:PolicyARN"] if contains(["AttachApplyWorkloadPolicy", "AttachPlanReadPolicy", "AttachApplyIdentityPolicies"], try(s.Sid, ""))]) : length(element(split("/", a), 1)) <= 128], [for p in values(aws_iam_policy.boundary) : length(p.name) <= 128]))
    error_message = "境界の入力で、CI の customer managed policy の名前が IAM の上限の 128 文字を超えています。"
  }

  assert {
    condition     = length(aws_iam_role_policy.this) == 7
    error_message = "apply-identity 以外の role の inline policy の数が7つではありません。測る policy を見直してください。"
  }

  assert {
    condition     = alltrue([for p in values(aws_iam_role_policy.this) : length(p.policy) <= 10240])
    error_message = "inline policy が 10,240 文字を超えている role があります: ${join(", ", [for k, p in aws_iam_role_policy.this : k if length(p.policy) > 10240])}"
  }

  assert {
    condition     = length(aws_iam_role_policy.apply_identity.policy) <= 10240
    error_message = "apply-identity の role の inline policy が 10,240 文字を超えています。"
  }

  assert {
    condition     = length(aws_iam_policy.boundary) == 2 && length(aws_iam_policy.workload.policy) <= 6144 && length(aws_iam_policy.workload_read.policy) <= 6144 && length(aws_iam_policy.workload_2.policy) <= 6144 && length(aws_iam_policy.workload_read_2.policy) <= 6144 && length(aws_iam_policy.workload_3.policy) <= 6144
    error_message = "apply の role の workload の policy が 6,144 文字を超えているか、boundary の数が2つではありません。測る policy を見直してください。"
  }

  assert {
    condition     = alltrue([for p in concat([aws_iam_policy.workload, aws_iam_policy.workload_2, aws_iam_policy.workload_read, aws_iam_policy.workload_read_2], aws_iam_policy.governance_3, aws_iam_policy.governance_5, aws_iam_policy.members) : length(p.policy) <= 5529])
    error_message = "apply の role の workload・workload-2・workload-read・workload-read-2 か、apply-identity の role の governance-3・governance-5・members の policy が 5,529 文字（6,144 文字の 90%）を超えています（決定21。同じ role の同じ役割の policy へ完結した文を移してください）: ${join(", ", [for p in concat([aws_iam_policy.workload, aws_iam_policy.workload_2, aws_iam_policy.workload_read, aws_iam_policy.workload_read_2], aws_iam_policy.governance_3, aws_iam_policy.governance_5, aws_iam_policy.members) : "${p.name}=${length(p.policy)}" if length(p.policy) > 5529])}"
  }

  assert {
    condition     = keys(aws_iam_policy.boundary) == ["ops-notification", "security-tooling"] && alltrue([for p in values(aws_iam_policy.boundary) : length(p.policy) <= 5529])
    error_message = "boundary が無いか、上限の 90%（5,529 文字。deployment-identity/ADR-0201 決定21）を超えています: env=${var.env} partition=${data.aws_partition.current.partition} ${join(", ", [for k, p in aws_iam_policy.boundary : "${k}=${length(p.policy)}"])}"
  }

  assert {
    condition     = one([for st in jsondecode(aws_iam_policy.boundary["ops-notification"].policy).Statement : st.Resource if(st.Effect == "Allow" && try(st.Action, "") == "sns:Publish")]) == ["arn:aws:sns:ap-southeast-2:123456789012:abcdefghijklmnopqrstuvwxyz0123456789-security-ops-notification", "arn:aws:sns:us-east-1:123456789012:abcdefghijklmnopqrstuvwxyz0123456789-security-ops-notification-us-east-1"]
    error_message = "aws の partition の境界の入力で、us-east-1 の ARN が足されていません。"
  }

  assert {
    condition = (
      length(one([for st in jsondecode(aws_iam_policy.workload_read.policy).Statement : st.Resource if st.Sid == "ReadWorkloadTopics"])) == 2 &&
      length(one([for st in jsondecode(aws_iam_policy.workload.policy).Statement : st.Resource if st.Sid == "ManageWorkloadSchedules"])) == 4 &&
      one([for st in jsondecode(aws_iam_policy.boundary["ops-notification"].policy).Statement : [st.Resource, st.Condition.StringEquals["kms:ViaService"]] if(st.Effect == "Allow" && can(st.Condition.StringEquals["kms:ViaService"]) && try(st.Action, null) == ["kms:Decrypt", "kms:GenerateDataKey"] && alltrue([for v in st.Condition.StringEquals["kms:ViaService"] : startswith(v, "sns.")]))]) == [
        [for r in [data.aws_region.current.region, "us-east-1"] : "arn:${data.aws_partition.current.partition}:kms:${r}:${data.aws_caller_identity.current.account_id}:key/*"],
        ["sns.${data.aws_region.current.region}.amazonaws.com", "sns.us-east-1.amazonaws.com"],
      ]
    )
    error_message = "aws の partition の境界の入力で、workload の2つの policy と boundary が2つの region の形になっていません。"
  }

  assert {
    condition = alltrue([
      for m in [{
        governance            = aws_iam_policy.governance
        governance_2          = aws_iam_policy.governance_2
        governance_5          = aws_iam_policy.governance_5
        governance_6          = aws_iam_policy.governance_6
        governance_read       = aws_iam_policy.governance_read
        governance_3          = aws_iam_policy.governance_3
        governance_4          = aws_iam_policy.governance_4
        governance_read_2     = aws_iam_policy.governance_read_2
        governance_read_3     = aws_iam_policy.governance_read_3
        members               = aws_iam_policy.members
        manage                = [aws_iam_policy.manage]
        workload              = [aws_iam_policy.workload]
        workload_read         = [aws_iam_policy.workload_read]
        workload_2            = [aws_iam_policy.workload_2]
        workload_read_2       = [aws_iam_policy.workload_read_2]
        workload_3            = [aws_iam_policy.workload_3]
        security_tooling      = aws_iam_policy.security_tooling
        security_tooling_read = aws_iam_policy.security_tooling_read
        audit_evidence        = aws_iam_policy.audit_evidence
        audit_evidence_read   = aws_iam_policy.audit_evidence_read
        audit_evidence_2      = aws_iam_policy.audit_evidence_2
        audit_evidence_read_2 = aws_iam_policy.audit_evidence_read_2
        image_registry        = aws_iam_policy.image_registry
        image_registry_read   = aws_iam_policy.image_registry_read
        image_registry_roles  = values(aws_iam_policy.image_registry_roles)
        manage_2              = aws_iam_policy.manage_2
        boundary_read         = aws_iam_policy.boundary_read
        service_read          = aws_iam_policy.service_read
        service_manage        = aws_iam_policy.service_manage
        service_boundary      = values(aws_iam_policy.service_boundary)
        boundary              = values(aws_iam_policy.boundary)
      }] :
      length(jsondecode(file("../../../../conftest/plan/decl.json")).policy_plan.deployment_identity.customer_managed_policies) == length(toset(jsondecode(file("../../../../conftest/plan/decl.json")).policy_plan.deployment_identity.customer_managed_policies)) &&
      toset(keys(m)) == toset([for a in jsondecode(file("../../../../conftest/plan/decl.json")).policy_plan.deployment_identity.customer_managed_policies : trimprefix(a, "module.deployment_identity.module.github_oidc.aws_iam_policy.")]) &&
      alltrue([for p in flatten(values(m)) : length(p.policy) <= (endswith(p.name, "-ci-service-resource-boundary") ? 6000 : 5529)])
    ])
    error_message = "customer managed policy が決定21 の長さ（5,529 文字。払い出しの資源の role の boundary は 6,000 文字）を超えているか、長さを測る policy の集合が conftest/plan/decl.json の deployment_identity.customer_managed_policies と一致していないか、宣言に重複があります。"
  }

  assert {
    condition = [for p in [
      aws_iam_role_policy.apply_identity.policy,
      aws_iam_policy.manage.policy,
      aws_iam_policy.workload_read.policy,
      ] : [for s in jsondecode(p).Statement : s.Sid if contains(["ReadChatbotServiceLinkedRole", "CreateChatbotServiceLinkedRole", "UpdateChatbotServiceLinkedRole"], s.Sid)]
    ] == [["ReadChatbotServiceLinkedRole"], ["CreateChatbotServiceLinkedRole", "UpdateChatbotServiceLinkedRole"], ["ReadChatbotServiceLinkedRole"]]
    error_message = "aws の partition の境界の入力で、長さを測る plan・apply-identity の inline policy、manage、workload の読み取りの policy に、aws でだけ置く Chatbot の service-linked role の文が入っていません。"
  }

  # 文字数を測る文書が、Macie の3つの Allow と、使うリージョン（provider の region と us-east-1）の外の Deny を含むこと。
  assert {
    condition = (
      [for pol in [aws_iam_policy.security_tooling[0], aws_iam_policy.security_tooling_read[0]] : [for st in jsondecode(pol.policy).Statement : st.Sid if length([for a in flatten([try(st.Action, []), try(st.NotAction, [])]) : a if startswith(lower(a), "macie2:")]) > 0]] == [["Macie2UpdateOrganizationConfiguration"], ["Macie2DescribeOrganizationConfiguration", "Macie2GetMacieSession"]] &&
      [for r in ["plan", "apply"] : [for st in jsondecode(aws_iam_role_policy.this[r].policy).Statement : [st.Action, st.Condition] if(st.Effect == "Deny" && contains(flatten([try(st.Action, [])]), "macie2:GetMacieSession"))]] == [
        [[["macie2:DescribeOrganizationConfiguration", "macie2:GetMacieSession"], { StringNotEquals = { "aws:RequestedRegion" = ["ap-southeast-2", "us-east-1"] } }]],
        [[["macie2:DescribeOrganizationConfiguration", "macie2:GetMacieSession", "macie2:UpdateOrganizationConfiguration"], { StringNotEquals = { "aws:RequestedRegion" = ["ap-southeast-2", "us-east-1"] } }]],
      ]
    )
    error_message = "aws の境界の入力で、文字数を測る文書が Macie の3つの Allow と、使うリージョンの2つの外の Deny を含んでいません。"
  }

  # inline policy は role ごとに 9,216 文字（10,240 文字の 90%）以下（決定21）。
  assert {
    condition     = alltrue([for x in concat([for k, x in aws_iam_role_policy.this : { name = k, length = length(x.policy) }], [{ name = "apply_identity", length = length(aws_iam_role_policy.apply_identity.policy) }], [for k, x in aws_iam_role_policy.service : { name = format("service-%s", k), length = length(x.policy) }]) : x.length <= 9216])
    error_message = "境界の入力で、role の inline policy のどれかが 9,216 文字（10,240 文字の 90%）を超えています。"
  }
}

run "policy_length_image_registry" {
  command   = apply
  state_key = "policy_length_image_registry"

  # 払い出しの token は公開入力の上限の20文字で測る（短い token では資源の role の boundary の超過を見逃す）。
  assert {
    condition     = length(var.service.registry_project) == 20
    error_message = "容量の境界の入力の service.registry_project が、上限の20文字ではありません。"
  }

  assert {
    condition     = length(aws_iam_policy.image_registry) == 1 && length(aws_iam_policy.image_registry_read) == 1 && keys(aws_iam_policy.boundary) == concat(["image-registry"], [for k in sort(var.image_registry_repositories) : "image-registry-${k}"], ["ops-notification"])
    error_message = "境界の入力の env で、image-registry の2つの policy か、払い出し専用の boundary と論理名ごとの boundary がありません。"
  }

  assert {
    condition = alltrue([
      for r in [
        jsondecode(aws_iam_policy.image_registry[0].policy).Statement[0].Resource,
        jsondecode(aws_iam_policy.image_registry_read[0].policy).Statement[0].Resource,
      ] : r == [for k in sort(var.image_registry_repositories) : "arn:aws-us-gov:ecr:us-isof-south-1:123456789012:repository/${var.name_prefix}/${k}"]
    ]) && [for st in jsondecode(aws_iam_policy.boundary["image-registry"].policy).Statement : st.Resource if contains(flatten([try(st.Action, [])]), "ecr:PutImage")] == ["arn:aws-us-gov:ecr:us-isof-south-1:123456789012:repository/${var.service.registry_project}-${var.env}/*"]
    error_message = "image-registry の repository の ARN が、provider の partition と region と name_prefix と論理名から組まれていないか、払い出し専用の boundary の push の語彙が払い出しの token の範囲だけになっていません。"
  }

  # 論理名ごとの boundary と対の文の頁と manage-2・boundary-read を、入力の境界（論理名10件、20文字）で 5,529 文字に収める（決定21）。
  assert {
    condition = (
      alltrue([for k in var.image_registry_repositories : one([for st in jsondecode(aws_iam_policy.boundary["image-registry-${k}"].policy).Statement : st.Resource if try(st.Sid, "") == "Publish"]) == "arn:aws-us-gov:ecr:us-isof-south-1:123456789012:repository/${var.name_prefix}/${k}"]) &&
      [for p in values(aws_iam_policy.image_registry_roles) : p.name] == [for n in ["", "-2"] : "${var.name_prefix}-ci-apply-image-registry-roles${n}"] &&
      [for p in values(aws_iam_policy.image_registry_roles) : length(jsondecode(p.policy).Statement)] == [8, 2] &&
      alltrue([for p in concat(values(aws_iam_policy.image_registry_roles), aws_iam_policy.manage_2, aws_iam_policy.boundary_read) : length(p.policy) <= 5529]) &&
      [for r in ["apply", "apply_identity", "plan"] : length(aws_iam_role_policy_attachments_exclusive.this[r].policy_arns)] == [9, 5, 5]
    )
    error_message = "境界の入力で、論理名ごとの boundary の push の Resource が論理名の完全な ARN でないか、対の文の頁が8件と2件の2枚でないか、頁か manage-2 か boundary-read が 5,529 文字を超えるか、apply・apply-identity・plan の role の managed policy が9枚・5枚・5枚（上限は10枚）ではありません: ${join(", ", [for p in concat(values(aws_iam_policy.image_registry_roles), aws_iam_policy.manage_2, aws_iam_policy.boundary_read) : "${p.name}=${length(p.policy)}"])}"
  }

  variables {
    # 組織の構成物の ARN。決定21 の入力 organization の境界の最長（policy 24・OU 4・メンバー 5、policy は ID が10文字で型の名前が最も長いもの）で長さを測る。
    organization = {
      id                       = "o-0000000001"
      root_arn                 = "arn:aws-us-gov:organizations::123456789012:root/o-0000000001/r-0001"
      management_account_arn   = "arn:aws-us-gov:organizations::123456789012:account/o-0000000001/123456789012"
      member_account_arns      = { for i, e in ["dev", "stg", "prd", "security", "log-archive"] : e => format("arn:aws-us-gov:organizations::123456789012:account/o-0000000001/%012d", i + 31) }
      organizational_unit_arns = { for i, n in ["Security", "Workloads", "Prod", "NonProd"] : n => format("arn:aws-us-gov:organizations::123456789012:ou/o-0000000001/ou-0001-%08d", i + 1) }
      policy_arns              = { for i in range(24) : format("p%02d", i) => format("arn:aws-us-gov:organizations::123456789012:policy/o-0000000001/resource_control_policy/p-%010d", i + 1) }
      policy_types             = ["DECLARATIVE_POLICY_EC2", "GUARDDUTY_POLICY", "INSPECTOR_POLICY", "RESOURCE_CONTROL_POLICY", "SERVICE_CONTROL_POLICY"]
    }
    log_archive_account_id = format("%012d", 21)
    env                    = "dev"
    # 論理名は20文字の上限で10件とする（境界の入力。repository の件数は入力で決まり、長さはその件数に比例する）。
    image_registry_repositories  = [for i in range(10) : format("repository-name-%04d", i)]
    provision_service            = true
    service                      = { github = { owner = "acme", owner_id = "182787471", repository = "service", repository_id = "1494671082" }, bucket_names = { state = format("%063d", 21), plan = format("%063d", 22), apply = format("%063d", 23) }, key_alias_names = { state = format("alias/%0250d", 31), output = format("alias/%0250d", 32) }, contract_version = "1", state_keys = ["service/terraform.tfstate"], registry_project = "acmesvcabcdefghijklm" }
    service_state_key_arn        = "arn:aws:kms:ap-northeast-1:123456789012:key/1234abcd-12ab-34cd-56ef-1234567890ab"
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
    name_prefix                  = "abcdefghijklmnopqrstuvwxyz0123456789ab-dev"
    state_bucket_arn             = format("arn:aws-us-gov:s3:::%063d", 1)
    state_key_arn                = "arn:aws-us-gov:kms:us-isof-south-1:123456789012:key/1234abcd-12ab-34cd-56ef-1234567890ab"
    output_key_arn               = "arn:aws-us-gov:kms:us-isof-south-1:123456789012:key/5678abcd-12ab-34cd-56ef-1234567890ab"
    plan_output_bucket_arn       = format("arn:aws-us-gov:s3:::%063d", 2)
    apply_output_bucket_arn      = format("arn:aws-us-gov:s3:::%063d", 3)
    break_glass_arns             = [for i in range(4) : format("arn:aws-us-gov:iam::123456789012:group/break-glass/%0128d", i)]
  }

  override_data {
    target = data.aws_partition.current
    values = { partition = "aws-us-gov" }
  }
  override_data {
    target = data.aws_region.current
    values = { region = "us-isof-south-1" }
  }
  override_resource {
    target = aws_iam_openid_connect_provider.github
    values = { arn = "arn:aws-us-gov:iam::123456789012:oidc-provider/token.actions.githubusercontent.com" }
  }

  assert {
    condition = (
      contains(keys(var.aws_partitions), data.aws_partition.current.partition) &&
      length(data.aws_partition.current.partition) == max([for p in keys(var.aws_partitions) : length(p)]...)
    )
    error_message = "境界の入力の partition が、aws_partitions の中で最も長いものになっていません。"
  }

  assert {
    condition = (
      contains(flatten(values(var.aws_partitions)), data.aws_region.current.region) &&
      length(data.aws_region.current.region) == max([for r in flatten(values(var.aws_partitions)) : length(r)]...)
    )
    error_message = "境界の入力の region が、aws_partitions の中で最も長いものになっていません。"
  }

  assert {
    condition = alltrue([
      for a in [var.state_bucket_arn, var.plan_output_bucket_arn, var.apply_output_bucket_arn, aws_iam_openid_connect_provider.github.arn] :
      startswith(a, "arn:${data.aws_partition.current.partition}:")
    ])
    error_message = "境界の入力の Bucket か OIDC provider の ARN が、境界の partition のものになっていません。"
  }

  assert {
    condition = alltrue([
      for a in [var.state_bucket_arn, var.plan_output_bucket_arn, var.apply_output_bucket_arn] :
      length(trimprefix(a, "arn:${data.aws_partition.current.partition}:s3:::")) == 63
    ])
    error_message = "境界の入力の長さが、Bucket 名の 63 文字になっていません。"
  }

  assert {
    condition = (
      length(var.break_glass_arns) == 4 &&
      alltrue([for a in var.break_glass_arns : strcontains(a, ":group/") && length(element(split("/", a), 2)) == 128])
    )
    error_message = "境界の入力の break-glass が、名前が上限の group 4つになっていません。"
  }

  assert {
    condition     = alltrue([for r in concat(values(aws_iam_role.this), values(aws_iam_role.service)) : length(r.name) <= 64])
    error_message = "境界の入力で、IAM の上限の 64 文字を超える role 名があります。"
  }

  assert {
    condition     = alltrue(concat([for a in flatten([for s in concat(jsondecode(aws_iam_policy.manage.policy).Statement, jsondecode(aws_iam_role_policy.apply_identity.policy).Statement) : s.Condition.ArnEquals["iam:PolicyARN"] if contains(["AttachApplyWorkloadPolicy", "AttachPlanReadPolicy", "AttachApplyIdentityPolicies"], try(s.Sid, ""))]) : length(element(split("/", a), 1)) <= 128], [for p in values(aws_iam_policy.boundary) : length(p.name) <= 128]))
    error_message = "境界の入力で、CI の customer managed policy の名前が IAM の上限の 128 文字を超えています。"
  }

  assert {
    condition     = length(aws_iam_role_policy.this) == 7
    error_message = "dev の apply-identity 以外の role（ops-migrate の3つの role を含む）の inline policy の数が7ではありません。測る policy を見直してください。"
  }

  assert {
    condition     = alltrue([for p in values(aws_iam_role_policy.this) : length(p.policy) <= 10240])
    error_message = "inline policy が 10,240 文字を超えている role があります: ${join(", ", [for k, p in aws_iam_role_policy.this : k if length(p.policy) > 10240])}"
  }

  assert {
    condition     = length(aws_iam_role_policy.apply_identity.policy) <= 10240
    error_message = "apply-identity の role の inline policy が 10,240 文字を超えています。"
  }

  assert {
    condition     = length(aws_iam_policy.boundary) == 12 && length(aws_iam_policy.workload.policy) <= 6144 && length(aws_iam_policy.workload_read.policy) <= 6144 && length(aws_iam_policy.workload_2.policy) <= 6144 && length(aws_iam_policy.workload_read_2.policy) <= 6144 && length(aws_iam_policy.workload_3.policy) <= 6144
    error_message = "apply の role の workload の policy が 6,144 文字を超えているか、boundary の数が12（共有と ops-notification と論理名ごとの10）ではありません。測る policy を見直してください。"
  }

  assert {
    condition     = alltrue([for p in concat([aws_iam_policy.workload, aws_iam_policy.workload_2, aws_iam_policy.workload_read, aws_iam_policy.workload_read_2], aws_iam_policy.governance_3, aws_iam_policy.governance_5, aws_iam_policy.members) : length(p.policy) <= 5529])
    error_message = "apply の role の workload・workload-2・workload-read・workload-read-2 か、apply-identity の role の governance-3・governance-5・members の policy が 5,529 文字（6,144 文字の 90%）を超えています（決定21。同じ role の同じ役割の policy へ完結した文を移してください）: ${join(", ", [for p in concat([aws_iam_policy.workload, aws_iam_policy.workload_2, aws_iam_policy.workload_read, aws_iam_policy.workload_read_2], aws_iam_policy.governance_3, aws_iam_policy.governance_5, aws_iam_policy.members) : "${p.name}=${length(p.policy)}" if length(p.policy) > 5529])}"
  }

  assert {
    condition     = keys(aws_iam_policy.boundary) == concat(["image-registry"], [for k in sort(var.image_registry_repositories) : "image-registry-${k}"], ["ops-notification"]) && alltrue([for p in values(aws_iam_policy.boundary) : length(p.policy) <= 5529])
    error_message = "boundary が無いか、上限の 90%（5,529 文字。deployment-identity/ADR-0201 決定21）を超えています: env=${var.env} partition=${data.aws_partition.current.partition} ${join(", ", [for k, p in aws_iam_policy.boundary : "${k}=${length(p.policy)}"])}"
  }

  assert {
    condition = alltrue([
      for m in [{
        governance            = aws_iam_policy.governance
        governance_2          = aws_iam_policy.governance_2
        governance_5          = aws_iam_policy.governance_5
        governance_6          = aws_iam_policy.governance_6
        governance_read       = aws_iam_policy.governance_read
        governance_3          = aws_iam_policy.governance_3
        governance_4          = aws_iam_policy.governance_4
        governance_read_2     = aws_iam_policy.governance_read_2
        governance_read_3     = aws_iam_policy.governance_read_3
        members               = aws_iam_policy.members
        manage                = [aws_iam_policy.manage]
        workload              = [aws_iam_policy.workload]
        workload_read         = [aws_iam_policy.workload_read]
        workload_2            = [aws_iam_policy.workload_2]
        workload_read_2       = [aws_iam_policy.workload_read_2]
        workload_3            = [aws_iam_policy.workload_3]
        security_tooling      = aws_iam_policy.security_tooling
        security_tooling_read = aws_iam_policy.security_tooling_read
        audit_evidence        = aws_iam_policy.audit_evidence
        audit_evidence_read   = aws_iam_policy.audit_evidence_read
        audit_evidence_2      = aws_iam_policy.audit_evidence_2
        audit_evidence_read_2 = aws_iam_policy.audit_evidence_read_2
        image_registry        = aws_iam_policy.image_registry
        image_registry_read   = aws_iam_policy.image_registry_read
        image_registry_roles  = values(aws_iam_policy.image_registry_roles)
        manage_2              = aws_iam_policy.manage_2
        boundary_read         = aws_iam_policy.boundary_read
        service_read          = aws_iam_policy.service_read
        service_manage        = aws_iam_policy.service_manage
        service_boundary      = values(aws_iam_policy.service_boundary)
        boundary              = values(aws_iam_policy.boundary)
      }] :
      length(jsondecode(file("../../../../conftest/plan/decl.json")).policy_plan.deployment_identity.customer_managed_policies) == length(toset(jsondecode(file("../../../../conftest/plan/decl.json")).policy_plan.deployment_identity.customer_managed_policies)) &&
      toset(keys(m)) == toset([for a in jsondecode(file("../../../../conftest/plan/decl.json")).policy_plan.deployment_identity.customer_managed_policies : trimprefix(a, "module.deployment_identity.module.github_oidc.aws_iam_policy.")]) &&
      alltrue([for p in flatten(values(m)) : length(p.policy) <= (endswith(p.name, "-ci-service-resource-boundary") ? 6000 : 5529)])
    ])
    error_message = "customer managed policy が決定21 の長さ（5,529 文字。払い出しの資源の role の boundary は 6,000 文字）を超えているか、長さを測る policy の集合が conftest/plan/decl.json の deployment_identity.customer_managed_policies と一致していないか、宣言に重複があります。"
  }

  # サービス基盤の CI の role の inline policy（role ごとの inline の上限 10,240 文字）と 役割ごとの CI の boundary（それぞれ 6,144 文字）を、入力の境界で
  # 上限の 90% に収める（deployment-identity/ADR-0201 決定21、ADR-0003 決定3-5）。
  assert {
    condition     = length(aws_iam_role_policy.service) == 4 && alltrue([for p in values(aws_iam_role_policy.service) : length(p.policy) <= 9216]) && length(aws_iam_policy.service_boundary) == 4 && alltrue([for k, p in aws_iam_policy.service_boundary : length(p.policy) <= (k == "resource" ? 6000 : 5529)])
    error_message = "サービス基盤の CI の inline policy か boundary が無いか、上限の 90%（資源の boundary は 6,000 文字）を超えています: partition=${data.aws_partition.current.partition} ${join(", ", concat([for k, p in aws_iam_role_policy.service : "${k}=${length(p.policy)}"], [for k, p in aws_iam_policy.service_boundary : "${k}-boundary=${length(p.policy)}"]))}"
  }

  # 付与の文を manage の policy に移した後の、dev の境界の入力での余り（決定21 の見直し値）。
  assert {
    condition     = length(aws_iam_role_policy.apply_identity.policy) <= 9216 && length(aws_iam_policy.manage.policy) <= 5529
    error_message = "境界の入力で、dev の apply-identity の inline policy が 9,216 文字か manage の policy が 5,529 文字（決定21 の 90%）を超えています: inline=${length(aws_iam_role_policy.apply_identity.policy)} manage=${length(aws_iam_policy.manage.policy)}"
  }

  # inline policy は role ごとに 9,216 文字（10,240 文字の 90%）以下（決定21）。
  assert {
    condition     = alltrue([for x in concat([for k, x in aws_iam_role_policy.this : { name = k, length = length(x.policy) }], [{ name = "apply_identity", length = length(aws_iam_role_policy.apply_identity.policy) }], [for k, x in aws_iam_role_policy.service : { name = format("service-%s", k), length = length(x.policy) }]) : x.length <= 9216])
    error_message = "境界の入力で、role の inline policy のどれかが 9,216 文字（10,240 文字の 90%）を超えています。"
  }
}

run "policy_length_image_registry_max" {
  command   = apply
  state_key = "policy_length_image_registry_max"

  variables {
    # 組織の構成物の ARN。決定21 の入力 organization の境界の最長（policy 24・OU 4・メンバー 5、policy は ID が10文字で型の名前が最も長いもの）で長さを測る。
    organization = {
      id                       = "o-0000000001"
      root_arn                 = "arn:aws-us-gov:organizations::123456789012:root/o-0000000001/r-0001"
      management_account_arn   = "arn:aws-us-gov:organizations::123456789012:account/o-0000000001/123456789012"
      member_account_arns      = { for i, e in ["dev", "stg", "prd", "security", "log-archive"] : e => format("arn:aws-us-gov:organizations::123456789012:account/o-0000000001/%012d", i + 31) }
      organizational_unit_arns = { for i, n in ["Security", "Workloads", "Prod", "NonProd"] : n => format("arn:aws-us-gov:organizations::123456789012:ou/o-0000000001/ou-0001-%08d", i + 1) }
      policy_arns              = { for i in range(24) : format("p%02d", i) => format("arn:aws-us-gov:organizations::123456789012:policy/o-0000000001/resource_control_policy/p-%010d", i + 1) }
      policy_types             = ["DECLARATIVE_POLICY_EC2", "GUARDDUTY_POLICY", "INSPECTOR_POLICY", "RESOURCE_CONTROL_POLICY", "SERVICE_CONTROL_POLICY"]
    }
    log_archive_account_id = format("%012d", 21)
    env                    = "dev"
    # 論理名は公開入力の上限の24件・20文字とする（決定17）。
    image_registry_repositories  = [for i in range(24) : format("repository-name-%04d", i)]
    management_account_id        = format("%012d", 31)
    provision_service            = true
    service                      = { github = { owner = "acme", owner_id = "182787471", repository = "service", repository_id = "1494671082" }, bucket_names = { state = format("%063d", 21), plan = format("%063d", 22), apply = format("%063d", 23) }, key_alias_names = { state = format("alias/%0250d", 31), output = format("alias/%0250d", 32) }, contract_version = "1", state_keys = ["service/terraform.tfstate"], registry_project = "acmesvcabcdefghijklm" }
    service_state_key_arn        = "arn:aws:kms:ap-northeast-1:123456789012:key/1234abcd-12ab-34cd-56ef-1234567890ab"
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
    name_prefix                  = "abcdefghijklmnopqrstuvwxyz0123456789ab-dev"
    state_bucket_arn             = format("arn:aws-us-gov:s3:::%063d", 1)
    state_key_arn                = "arn:aws-us-gov:kms:us-isof-south-1:123456789012:key/1234abcd-12ab-34cd-56ef-1234567890ab"
    output_key_arn               = "arn:aws-us-gov:kms:us-isof-south-1:123456789012:key/5678abcd-12ab-34cd-56ef-1234567890ab"
    plan_output_bucket_arn       = format("arn:aws-us-gov:s3:::%063d", 2)
    apply_output_bucket_arn      = format("arn:aws-us-gov:s3:::%063d", 3)
    break_glass_arns             = [for i in range(4) : format("arn:aws-us-gov:iam::123456789012:group/break-glass/%0128d", i)]
  }

  override_data {
    target = data.aws_partition.current
    values = { partition = "aws-us-gov" }
  }
  override_data {
    target = data.aws_region.current
    values = { region = "us-isof-south-1" }
  }
  override_resource {
    target = aws_iam_openid_connect_provider.github
    values = { arn = "arn:aws-us-gov:iam::123456789012:oidc-provider/token.actions.githubusercontent.com" }
  }

  # 論理名を公開入力の上限（24件・20文字）で、management_account_id も渡して測る（決定17・21）。測る policy と頁と boundary と、
  # 長さに効く文が在ることを先に見る。どれかが欠けると、長さの assert は短い文書で通る。
  assert {
    condition = (
      length(aws_iam_policy.image_registry) == 1 && length(aws_iam_policy.image_registry_read) == 1 && length(aws_iam_policy.manage_2) == 1 && length(aws_iam_policy.boundary_read) == 1 &&
      keys(aws_iam_policy.image_registry_roles) == ["roles", "roles-2", "roles-3"] &&
      keys(aws_iam_policy.boundary) == concat(["image-registry"], [for i in range(24) : format("image-registry-repository-name-%04d", i)], ["ops-notification"]) &&
      keys(aws_iam_policy.service_boundary) == ["backend", "plan", "resource", "unlock"] && keys(aws_iam_role_policy.service) == ["backend", "plan", "resource", "unlock"] &&
      [for st in jsondecode(aws_iam_policy.workload_read_2.policy).Statement : st if try(st.Sid, "") == "ReadAccountIdsParameterForWorkload"] == [{ Sid = "ReadAccountIdsParameterForWorkload", Effect = "Allow", Action = "ssm:GetParameter", Resource = "arn:aws-us-gov:ssm:us-isof-south-1:000000000031:parameter/abcdefghijklmnopqrstuvwxyz0123456789ab/organization-baseline/account-ids" }]
    )
    error_message = "論理名の上限の境界の run で、image-registry の policy・頁・boundary か、払い出しの boundary と inline policy か、共有の account-ids の parameter の読みが揃っていません。"
  }

  # 論理名ごとの repository と push の role の完全な ARN が、24件すべて文に並ぶ。
  assert {
    condition = [
      one([for st in jsondecode(aws_iam_policy.image_registry[0].policy).Statement : st.Resource if st.Sid == "ManageRepositories"]),
      one([for st in jsondecode(aws_iam_policy.image_registry_read[0].policy).Statement : st.Resource if st.Sid == "ReadRepositories"]),
      one([for st in jsondecode(aws_iam_policy.workload_3.policy).Statement : st.Resource if try(st.Sid, "") == "ListImageRegistryRoleInstanceProfiles"]),
      one([for st in jsondecode(aws_iam_policy.workload_read_2.policy).Statement : st.Resource if try(st.Sid, "") == "ReadImageRegistryRoles"]),
    ] == [[for i in range(24) : format("arn:aws-us-gov:ecr:us-isof-south-1:123456789012:repository/abcdefghijklmnopqrstuvwxyz0123456789ab-dev/repository-name-%04d", i)], [for i in range(24) : format("arn:aws-us-gov:ecr:us-isof-south-1:123456789012:repository/abcdefghijklmnopqrstuvwxyz0123456789ab-dev/repository-name-%04d", i)], [for i in range(24) : format("arn:aws-us-gov:iam::123456789012:role/abcdefghijklmnopqrstuvwxyz0123456789ab-dev-ecr-publish-repository-name-%04d", i)], [for i in range(24) : format("arn:aws-us-gov:iam::123456789012:role/abcdefghijklmnopqrstuvwxyz0123456789ab-dev-ecr-publish-repository-name-%04d", i)]]
    error_message = "論理名の上限の境界で、repository の管理と読み取りか、push の role の instance profile の一覧と読み取りの Resource が、24件の完全な ARN になっていません。"
  }

  # 長さを測る policy の集合は conftest/plan/decl.json の deployment_identity.customer_managed_policies と一致し、どれも 5,529 文字
  # （6,144 文字の 90%）以下、払い出しの資源の role の boundary だけ 6,000 文字以下（決定21）。
  assert {
    condition = alltrue([for m in [{
      audit_evidence        = [for x in aws_iam_policy.audit_evidence : { name = x.name, length = length(x.policy), limit = 5529 }]
      audit_evidence_2      = [for x in aws_iam_policy.audit_evidence_2 : { name = x.name, length = length(x.policy), limit = 5529 }]
      audit_evidence_read   = [for x in aws_iam_policy.audit_evidence_read : { name = x.name, length = length(x.policy), limit = 5529 }]
      audit_evidence_read_2 = [for x in aws_iam_policy.audit_evidence_read_2 : { name = x.name, length = length(x.policy), limit = 5529 }]
      boundary              = [for k, x in aws_iam_policy.boundary : { name = x.name, length = length(x.policy), limit = 5529 }]
      boundary_read         = [for x in aws_iam_policy.boundary_read : { name = x.name, length = length(x.policy), limit = 5529 }]
      governance            = [for x in aws_iam_policy.governance : { name = x.name, length = length(x.policy), limit = 5529 }]
      governance_2          = [for x in aws_iam_policy.governance_2 : { name = x.name, length = length(x.policy), limit = 5529 }]
      governance_3          = [for x in aws_iam_policy.governance_3 : { name = x.name, length = length(x.policy), limit = 5529 }]
      governance_4          = [for x in aws_iam_policy.governance_4 : { name = x.name, length = length(x.policy), limit = 5529 }]
      governance_5          = [for x in aws_iam_policy.governance_5 : { name = x.name, length = length(x.policy), limit = 5529 }]
      governance_6          = [for x in aws_iam_policy.governance_6 : { name = x.name, length = length(x.policy), limit = 5529 }]
      governance_read       = [for x in aws_iam_policy.governance_read : { name = x.name, length = length(x.policy), limit = 5529 }]
      governance_read_2     = [for x in aws_iam_policy.governance_read_2 : { name = x.name, length = length(x.policy), limit = 5529 }]
      governance_read_3     = [for x in aws_iam_policy.governance_read_3 : { name = x.name, length = length(x.policy), limit = 5529 }]
      image_registry        = [for x in aws_iam_policy.image_registry : { name = x.name, length = length(x.policy), limit = 5529 }]
      image_registry_read   = [for x in aws_iam_policy.image_registry_read : { name = x.name, length = length(x.policy), limit = 5529 }]
      image_registry_roles  = [for k, x in aws_iam_policy.image_registry_roles : { name = x.name, length = length(x.policy), limit = 5529 }]
      manage                = [{ name = aws_iam_policy.manage.name, length = length(aws_iam_policy.manage.policy), limit = 5529 }]
      manage_2              = [for x in aws_iam_policy.manage_2 : { name = x.name, length = length(x.policy), limit = 5529 }]
      members               = [for x in aws_iam_policy.members : { name = x.name, length = length(x.policy), limit = 5529 }]
      security_tooling      = [for x in aws_iam_policy.security_tooling : { name = x.name, length = length(x.policy), limit = 5529 }]
      security_tooling_read = [for x in aws_iam_policy.security_tooling_read : { name = x.name, length = length(x.policy), limit = 5529 }]
      service_boundary      = [for k, x in aws_iam_policy.service_boundary : { name = x.name, length = length(x.policy), limit = k == "resource" ? 6000 : 5529 }]
      service_manage        = [for x in aws_iam_policy.service_manage : { name = x.name, length = length(x.policy), limit = 5529 }]
      service_read          = [for x in aws_iam_policy.service_read : { name = x.name, length = length(x.policy), limit = 5529 }]
      workload              = [{ name = aws_iam_policy.workload.name, length = length(aws_iam_policy.workload.policy), limit = 5529 }]
      workload_2            = [{ name = aws_iam_policy.workload_2.name, length = length(aws_iam_policy.workload_2.policy), limit = 5529 }]
      workload_3            = [{ name = aws_iam_policy.workload_3.name, length = length(aws_iam_policy.workload_3.policy), limit = 5529 }]
      workload_read         = [{ name = aws_iam_policy.workload_read.name, length = length(aws_iam_policy.workload_read.policy), limit = 5529 }]
      workload_read_2       = [{ name = aws_iam_policy.workload_read_2.name, length = length(aws_iam_policy.workload_read_2.policy), limit = 5529 }]
      }] :
      toset(keys(m)) == toset([for a in jsondecode(file("../../../../conftest/plan/decl.json")).policy_plan.deployment_identity.customer_managed_policies : trimprefix(a, "module.deployment_identity.module.github_oidc.aws_iam_policy.")]) && alltrue([for x in flatten(values(m)) : x.length <= x.limit])
    ])
    error_message = "論理名の上限の境界で、長さを測る policy の集合が conftest/plan/decl.json の deployment_identity.customer_managed_policies と違うか、customer managed policy が 5,529 文字（払い出しの資源の role の boundary は 6,000 文字）を超えています。"
  }

  # inline policy は role ごとに 9,216 文字（10,240 文字の 90%）以下（決定21）。
  assert {
    condition     = alltrue([for x in concat([for k, x in aws_iam_role_policy.this : { name = k, length = length(x.policy) }], [{ name = "apply_identity", length = length(aws_iam_role_policy.apply_identity.policy) }], [for k, x in aws_iam_role_policy.service : { name = format("service-%s", k), length = length(x.policy) }]) : x.length <= 9216])
    error_message = "論理名の上限の境界で、role の inline policy のどれかが 9,216 文字（10,240 文字の 90%）を超えています。"
  }

  assert {
    condition     = [for k in ["apply", "plan", "apply_identity"] : length(aws_iam_role_policy_attachments_exclusive.this[k].policy_arns)] == [10, 5, 5]
    error_message = "論理名の上限の境界で、apply・plan・apply-identity の role に付く managed policy の数が 10・5・5 ではありません。"
  }
}

# 引き継ぐ資源（deployment-identity/ADR-0003 決定4・7）を入力の上限（論理名1件・20文字）で足し、論理名の上限の入力と重ねて測る。
run "policy_length_service_transfer" {
  command   = apply
  state_key = "policy_length_service_transfer"

  variables {
    # 組織の構成物の ARN。決定21 の入力 organization の境界の最長（policy 24・OU 4・メンバー 5、policy は ID が10文字で型の名前が最も長いもの）で長さを測る。
    organization = {
      id                       = "o-0000000001"
      root_arn                 = "arn:aws-us-gov:organizations::123456789012:root/o-0000000001/r-0001"
      management_account_arn   = "arn:aws-us-gov:organizations::123456789012:account/o-0000000001/123456789012"
      member_account_arns      = { for i, e in ["dev", "stg", "prd", "security", "log-archive"] : e => format("arn:aws-us-gov:organizations::123456789012:account/o-0000000001/%012d", i + 31) }
      organizational_unit_arns = { for i, n in ["Security", "Workloads", "Prod", "NonProd"] : n => format("arn:aws-us-gov:organizations::123456789012:ou/o-0000000001/ou-0001-%08d", i + 1) }
      policy_arns              = { for i in range(24) : format("p%02d", i) => format("arn:aws-us-gov:organizations::123456789012:policy/o-0000000001/resource_control_policy/p-%010d", i + 1) }
      policy_types             = ["DECLARATIVE_POLICY_EC2", "GUARDDUTY_POLICY", "INSPECTOR_POLICY", "RESOURCE_CONTROL_POLICY", "SERVICE_CONTROL_POLICY"]
    }
    log_archive_account_id = format("%012d", 21)
    env                    = "dev"
    # 論理名は公開入力の上限の24件・20文字とする（決定17）。
    image_registry_repositories  = [for i in range(24) : format("repository-name-%04d", i)]
    management_account_id        = format("%012d", 31)
    provision_service            = true
    service                      = { github = { owner = "acme", owner_id = "182787471", repository = "service", repository_id = "1494671082" }, bucket_names = { state = format("%063d", 21), plan = format("%063d", 22), apply = format("%063d", 23) }, key_alias_names = { state = format("alias/%0250d", 31), output = format("alias/%0250d", 32) }, contract_version = "3", state_keys = ["service/terraform.tfstate"], registry_project = "acmesvcabcdefghijklm", transfer = { key_id = "7e7e7e7e-12ab-34cd-56ef-1234567890ab", repositories = ["repository-name-0000"] } }
    service_state_key_arn        = "arn:aws:kms:ap-northeast-1:123456789012:key/1234abcd-12ab-34cd-56ef-1234567890ab"
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
    name_prefix                  = "abcdefghijklmnopqrstuvwxyz0123456789ab-dev"
    state_bucket_arn             = format("arn:aws-us-gov:s3:::%063d", 1)
    state_key_arn                = "arn:aws-us-gov:kms:us-isof-south-1:123456789012:key/1234abcd-12ab-34cd-56ef-1234567890ab"
    output_key_arn               = "arn:aws-us-gov:kms:us-isof-south-1:123456789012:key/5678abcd-12ab-34cd-56ef-1234567890ab"
    plan_output_bucket_arn       = format("arn:aws-us-gov:s3:::%063d", 2)
    apply_output_bucket_arn      = format("arn:aws-us-gov:s3:::%063d", 3)
    break_glass_arns             = [for i in range(4) : format("arn:aws-us-gov:iam::123456789012:group/break-glass/%0128d", i)]
  }

  override_data {
    target = data.aws_partition.current
    values = { partition = "aws-us-gov" }
  }
  override_data {
    target = data.aws_region.current
    values = { region = "us-isof-south-1" }
  }
  override_resource {
    target = aws_iam_openid_connect_provider.github
    values = { arn = "arn:aws-us-gov:iam::123456789012:oidc-provider/token.actions.githubusercontent.com" }
  }

  # 論理名を公開入力の上限（24件・20文字）で、management_account_id も渡して測る（決定17・21）。測る policy と頁と boundary と、
  # 長さに効く文が在ることを先に見る。どれかが欠けると、長さの assert は短い文書で通る。
  assert {
    condition = (
      length(aws_iam_policy.image_registry) == 1 && length(aws_iam_policy.image_registry_read) == 1 && length(aws_iam_policy.manage_2) == 1 && length(aws_iam_policy.boundary_read) == 1 &&
      keys(aws_iam_policy.image_registry_roles) == ["roles", "roles-2", "roles-3"] &&
      keys(aws_iam_policy.boundary) == concat(["image-registry"], [for i in range(24) : format("image-registry-repository-name-%04d", i)], ["ops-notification"]) &&
      keys(aws_iam_policy.service_boundary) == ["backend", "plan", "resource", "unlock"] && keys(aws_iam_role_policy.service) == ["backend", "plan", "resource", "unlock"] &&
      [for st in jsondecode(aws_iam_policy.workload_read_2.policy).Statement : st if try(st.Sid, "") == "ReadAccountIdsParameterForWorkload"] == [{ Sid = "ReadAccountIdsParameterForWorkload", Effect = "Allow", Action = "ssm:GetParameter", Resource = "arn:aws-us-gov:ssm:us-isof-south-1:000000000031:parameter/abcdefghijklmnopqrstuvwxyz0123456789ab/organization-baseline/account-ids" }]
    )
    error_message = "論理名の上限の境界の run で、image-registry の policy・頁・boundary か、払い出しの boundary と inline policy か、共有の account-ids の parameter の読みが揃っていません。"
  }

  # 長さに効く引継ぎの文が在ることを先に見る（付け替えの文、共有の boundary の組、資源の role の boundary の鍵の2文）。
  assert {
    condition = (
      length([for st in jsondecode(aws_iam_policy.image_registry_roles["roles"].policy).Statement : st if st.Action == "iam:PutRolePermissionsBoundary"]) == 1 &&
      length([for st in jsondecode(aws_iam_policy.boundary["image-registry"].policy).Statement : st if startswith(try(st.Sid, ""), "PublishTransferred")]) == 1 &&
      length([for st in jsondecode(aws_iam_policy.service_boundary["resource"].policy).Statement : st if try(st.Resource, "") == "arn:aws-us-gov:kms:us-isof-south-1:123456789012:key/7e7e7e7e-12ab-34cd-56ef-1234567890ab" && try(st.Condition.StringEquals["kms:ViaService"], "") != ""]) == 2
    )
    error_message = "引継ぎの境界の run で、付け替えの文か、共有の boundary の引継ぎの組か、資源の role の boundary の引き継いだ鍵の ECR 経由の文が揃っていません。"
  }

  # 引継ぎの repository・鍵・push の role の管理の文が、資源の role の inline policy と boundary に在ることを先に見る（欠けると短い文書で通る）。
  assert {
    condition = alltrue([for doc in [aws_iam_role_policy.service["resource"].policy, aws_iam_policy.service_boundary["resource"].policy] : alltrue([
      length([for st in jsondecode(doc).Statement : st if st.Effect == "Allow" && flatten([st.Resource]) == ["arn:aws-us-gov:ecr:us-isof-south-1:123456789012:repository/${var.name_prefix}/repository-name-0000"] && contains(flatten([st.Action]), "ecr:SetRepositoryPolicy")]) == 1,
      length([for st in jsondecode(doc).Statement : st if st.Effect == "Allow" && flatten([st.Resource]) == ["arn:aws-us-gov:kms:us-isof-south-1:123456789012:key/7e7e7e7e-12ab-34cd-56ef-1234567890ab"] && contains(flatten([st.Action]), "kms:PutKeyPolicy")]) == 1,
      length([for st in jsondecode(doc).Statement : st if st.Effect == "Allow" && flatten([st.Resource]) == ["arn:aws-us-gov:iam::123456789012:role/${var.name_prefix}-ecr-publish-repository-name-0000"] && contains(flatten([st.Action]), "iam:PutRolePolicy") && try(st.Condition.StringEquals["iam:PermissionsBoundary"], "") == "arn:aws-us-gov:iam::123456789012:policy/${var.name_prefix}-ci-boundary-image-registry"]) == 1,
    ])])
    error_message = "引継ぎの境界の run で、資源の role の inline policy か boundary に、引継ぎの repository・鍵・push の role の管理の文がそろっていません。"
  }

  # 論理名ごとの repository と push の role の完全な ARN が、24件すべて文に並ぶ。
  assert {
    condition = [
      one([for st in jsondecode(aws_iam_policy.image_registry[0].policy).Statement : st.Resource if st.Sid == "ManageRepositories"]),
      one([for st in jsondecode(aws_iam_policy.image_registry_read[0].policy).Statement : st.Resource if st.Sid == "ReadRepositories"]),
      one([for st in jsondecode(aws_iam_policy.workload_3.policy).Statement : st.Resource if try(st.Sid, "") == "ListImageRegistryRoleInstanceProfiles"]),
      one([for st in jsondecode(aws_iam_policy.workload_read_2.policy).Statement : st.Resource if try(st.Sid, "") == "ReadImageRegistryRoles"]),
    ] == [[for i in range(24) : format("arn:aws-us-gov:ecr:us-isof-south-1:123456789012:repository/abcdefghijklmnopqrstuvwxyz0123456789ab-dev/repository-name-%04d", i)], [for i in range(24) : format("arn:aws-us-gov:ecr:us-isof-south-1:123456789012:repository/abcdefghijklmnopqrstuvwxyz0123456789ab-dev/repository-name-%04d", i)], [for i in range(24) : format("arn:aws-us-gov:iam::123456789012:role/abcdefghijklmnopqrstuvwxyz0123456789ab-dev-ecr-publish-repository-name-%04d", i)], [for i in range(24) : format("arn:aws-us-gov:iam::123456789012:role/abcdefghijklmnopqrstuvwxyz0123456789ab-dev-ecr-publish-repository-name-%04d", i)]]
    error_message = "論理名の上限の境界で、repository の管理と読み取りか、push の role の instance profile の一覧と読み取りの Resource が、24件の完全な ARN になっていません。"
  }

  # 長さを測る policy の集合は conftest/plan/decl.json の deployment_identity.customer_managed_policies と一致し、どれも 5,529 文字
  # （6,144 文字の 90%）以下、払い出しの資源の role の boundary だけ 6,000 文字以下（決定21）。
  assert {
    condition = alltrue([for m in [{
      audit_evidence        = [for x in aws_iam_policy.audit_evidence : { name = x.name, length = length(x.policy), limit = 5529 }]
      audit_evidence_2      = [for x in aws_iam_policy.audit_evidence_2 : { name = x.name, length = length(x.policy), limit = 5529 }]
      audit_evidence_read   = [for x in aws_iam_policy.audit_evidence_read : { name = x.name, length = length(x.policy), limit = 5529 }]
      audit_evidence_read_2 = [for x in aws_iam_policy.audit_evidence_read_2 : { name = x.name, length = length(x.policy), limit = 5529 }]
      boundary              = [for k, x in aws_iam_policy.boundary : { name = x.name, length = length(x.policy), limit = 5529 }]
      boundary_read         = [for x in aws_iam_policy.boundary_read : { name = x.name, length = length(x.policy), limit = 5529 }]
      governance            = [for x in aws_iam_policy.governance : { name = x.name, length = length(x.policy), limit = 5529 }]
      governance_2          = [for x in aws_iam_policy.governance_2 : { name = x.name, length = length(x.policy), limit = 5529 }]
      governance_3          = [for x in aws_iam_policy.governance_3 : { name = x.name, length = length(x.policy), limit = 5529 }]
      governance_4          = [for x in aws_iam_policy.governance_4 : { name = x.name, length = length(x.policy), limit = 5529 }]
      governance_5          = [for x in aws_iam_policy.governance_5 : { name = x.name, length = length(x.policy), limit = 5529 }]
      governance_6          = [for x in aws_iam_policy.governance_6 : { name = x.name, length = length(x.policy), limit = 5529 }]
      governance_read       = [for x in aws_iam_policy.governance_read : { name = x.name, length = length(x.policy), limit = 5529 }]
      governance_read_2     = [for x in aws_iam_policy.governance_read_2 : { name = x.name, length = length(x.policy), limit = 5529 }]
      governance_read_3     = [for x in aws_iam_policy.governance_read_3 : { name = x.name, length = length(x.policy), limit = 5529 }]
      image_registry        = [for x in aws_iam_policy.image_registry : { name = x.name, length = length(x.policy), limit = 5529 }]
      image_registry_read   = [for x in aws_iam_policy.image_registry_read : { name = x.name, length = length(x.policy), limit = 5529 }]
      image_registry_roles  = [for k, x in aws_iam_policy.image_registry_roles : { name = x.name, length = length(x.policy), limit = 5529 }]
      manage                = [{ name = aws_iam_policy.manage.name, length = length(aws_iam_policy.manage.policy), limit = 5529 }]
      manage_2              = [for x in aws_iam_policy.manage_2 : { name = x.name, length = length(x.policy), limit = 5529 }]
      members               = [for x in aws_iam_policy.members : { name = x.name, length = length(x.policy), limit = 5529 }]
      security_tooling      = [for x in aws_iam_policy.security_tooling : { name = x.name, length = length(x.policy), limit = 5529 }]
      security_tooling_read = [for x in aws_iam_policy.security_tooling_read : { name = x.name, length = length(x.policy), limit = 5529 }]
      service_boundary      = [for k, x in aws_iam_policy.service_boundary : { name = x.name, length = length(x.policy), limit = k == "resource" ? 6000 : 5529 }]
      service_manage        = [for x in aws_iam_policy.service_manage : { name = x.name, length = length(x.policy), limit = 5529 }]
      service_read          = [for x in aws_iam_policy.service_read : { name = x.name, length = length(x.policy), limit = 5529 }]
      workload              = [{ name = aws_iam_policy.workload.name, length = length(aws_iam_policy.workload.policy), limit = 5529 }]
      workload_2            = [{ name = aws_iam_policy.workload_2.name, length = length(aws_iam_policy.workload_2.policy), limit = 5529 }]
      workload_3            = [{ name = aws_iam_policy.workload_3.name, length = length(aws_iam_policy.workload_3.policy), limit = 5529 }]
      workload_read         = [{ name = aws_iam_policy.workload_read.name, length = length(aws_iam_policy.workload_read.policy), limit = 5529 }]
      workload_read_2       = [{ name = aws_iam_policy.workload_read_2.name, length = length(aws_iam_policy.workload_read_2.policy), limit = 5529 }]
      }] :
      toset(keys(m)) == toset([for a in jsondecode(file("../../../../conftest/plan/decl.json")).policy_plan.deployment_identity.customer_managed_policies : trimprefix(a, "module.deployment_identity.module.github_oidc.aws_iam_policy.")]) && alltrue([for x in flatten(values(m)) : x.length <= x.limit])
    ])
    error_message = "論理名の上限の境界で、長さを測る policy の集合が conftest/plan/decl.json の deployment_identity.customer_managed_policies と違うか、customer managed policy が 5,529 文字（払い出しの資源の role の boundary は 6,000 文字）を超えています。"
  }

  # inline policy は role ごとに 9,216 文字（10,240 文字の 90%）以下（決定21）。
  assert {
    condition     = alltrue([for x in concat([for k, x in aws_iam_role_policy.this : { name = k, length = length(x.policy) }], [{ name = "apply_identity", length = length(aws_iam_role_policy.apply_identity.policy) }], [for k, x in aws_iam_role_policy.service : { name = format("service-%s", k), length = length(x.policy) }]) : x.length <= 9216])
    error_message = "論理名の上限の境界で、role の inline policy のどれかが 9,216 文字（10,240 文字の 90%）を超えています。"
  }

  assert {
    condition     = [for k in ["apply", "plan", "apply_identity"] : length(aws_iam_role_policy_attachments_exclusive.this[k].policy_arns)] == [10, 5, 5]
    error_message = "論理名の上限の境界で、apply・plan・apply-identity の role に付く managed policy の数が 10・5・5 ではありません。"
  }
}

run "policy_length_image_registry_aws" {
  command   = apply
  state_key = "policy_length_image_registry_aws"

  # 払い出しの token は公開入力の上限の20文字で測る（短い token では資源の role の boundary の超過を見逃す）。
  assert {
    condition     = length(var.service.registry_project) == 20
    error_message = "容量の境界の入力の service.registry_project が、上限の20文字ではありません。"
  }

  assert {
    condition     = length(aws_iam_policy.image_registry) == 1 && length(aws_iam_policy.image_registry_read) == 1 && keys(aws_iam_policy.boundary) == concat(["image-registry"], [for k in sort(var.image_registry_repositories) : "image-registry-${k}"], ["ops-notification"])
    error_message = "境界の入力の env で、image-registry の2つの policy か、払い出し専用の boundary と論理名ごとの boundary がありません。"
  }

  variables {
    organization = {
      id                       = "o-exampleorg"
      root_arn                 = "arn:aws:organizations::123456789012:root/o-exampleorg/r-ab12"
      management_account_arn   = "arn:aws:organizations::123456789012:account/o-exampleorg/123456789012"
      member_account_arns      = {}
      organizational_unit_arns = {}
      policy_arns              = {}
      policy_types             = []
    }
    log_archive_account_id       = format("%012d", 21)
    env                          = "dev"
    image_registry_repositories  = ["app"]
    provision_service            = true
    service                      = { github = { owner = "acme", owner_id = "182787471", repository = "service", repository_id = "1494671082" }, bucket_names = { state = format("%063d", 21), plan = format("%063d", 22), apply = format("%063d", 23) }, key_alias_names = { state = format("alias/%0250d", 31), output = format("alias/%0250d", 32) }, contract_version = "1", state_keys = ["service/terraform.tfstate"], registry_project = "acmesvcabcdefghijklm" }
    service_state_key_arn        = "arn:aws:kms:ap-northeast-1:123456789012:key/1234abcd-12ab-34cd-56ef-1234567890ab"
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
    name_prefix                  = "abcdefghijklmnopqrstuvwxyz0123456789ab-dev"
    state_bucket_arn             = format("arn:aws:s3:::%063d", 1)
    state_key_arn                = "arn:aws:kms:ap-southeast-2:123456789012:key/1234abcd-12ab-34cd-56ef-1234567890ab"
    output_key_arn               = "arn:aws:kms:ap-southeast-2:123456789012:key/5678abcd-12ab-34cd-56ef-1234567890ab"
    plan_output_bucket_arn       = format("arn:aws:s3:::%063d", 2)
    apply_output_bucket_arn      = format("arn:aws:s3:::%063d", 3)
    break_glass_arns             = [for i in range(4) : format("arn:aws:iam::123456789012:group/break-glass/%0128d", i)]
  }

  override_data {
    target = data.aws_partition.current
    values = { partition = "aws" }
  }
  override_data {
    target = data.aws_region.current
    values = { region = "ap-southeast-2" }
  }
  override_resource {
    target = aws_iam_openid_connect_provider.github
    values = { arn = "arn:aws:iam::123456789012:oidc-provider/token.actions.githubusercontent.com" }
  }

  assert {
    condition = (
      data.aws_partition.current.partition == "aws"
    )
    error_message = "境界の入力の partition が aws ではありません。"
  }

  assert {
    condition = (
      contains(var.aws_partitions["aws"], data.aws_region.current.region) &&
      length(data.aws_region.current.region) == max([for r in var.aws_partitions["aws"] : length(r)]...)
    )
    error_message = "境界の入力の region が、aws の partition の中で最も長いものになっていません。"
  }

  assert {
    condition = alltrue([
      for a in [var.state_bucket_arn, var.plan_output_bucket_arn, var.apply_output_bucket_arn, aws_iam_openid_connect_provider.github.arn] :
      startswith(a, "arn:${data.aws_partition.current.partition}:")
    ])
    error_message = "境界の入力の Bucket か OIDC provider の ARN が、境界の partition のものになっていません。"
  }

  assert {
    condition = alltrue([
      for a in [var.state_bucket_arn, var.plan_output_bucket_arn, var.apply_output_bucket_arn] :
      length(trimprefix(a, "arn:${data.aws_partition.current.partition}:s3:::")) == 63
    ])
    error_message = "境界の入力の長さが、Bucket 名の 63 文字になっていません。"
  }

  assert {
    condition = (
      length(var.break_glass_arns) == 4 &&
      alltrue([for a in var.break_glass_arns : strcontains(a, ":group/") && length(element(split("/", a), 2)) == 128])
    )
    error_message = "境界の入力の break-glass が、名前が上限の group 4つになっていません。"
  }

  assert {
    condition     = alltrue([for r in concat(values(aws_iam_role.this), values(aws_iam_role.service)) : length(r.name) <= 64])
    error_message = "境界の入力で、IAM の上限の 64 文字を超える role 名があります。"
  }

  assert {
    condition     = alltrue(concat([for a in flatten([for s in concat(jsondecode(aws_iam_policy.manage.policy).Statement, jsondecode(aws_iam_role_policy.apply_identity.policy).Statement) : s.Condition.ArnEquals["iam:PolicyARN"] if contains(["AttachApplyWorkloadPolicy", "AttachPlanReadPolicy", "AttachApplyIdentityPolicies"], try(s.Sid, ""))]) : length(element(split("/", a), 1)) <= 128], [for p in values(aws_iam_policy.boundary) : length(p.name) <= 128]))
    error_message = "境界の入力で、CI の customer managed policy の名前が IAM の上限の 128 文字を超えています。"
  }

  assert {
    condition     = length(aws_iam_role_policy.this) == 7
    error_message = "dev の apply-identity 以外の role（ops-migrate の3つの role を含む）の inline policy の数が7ではありません。測る policy を見直してください。"
  }

  assert {
    condition     = alltrue([for p in values(aws_iam_role_policy.this) : length(p.policy) <= 10240])
    error_message = "inline policy が 10,240 文字を超えている role があります: ${join(", ", [for k, p in aws_iam_role_policy.this : k if length(p.policy) > 10240])}"
  }

  assert {
    condition     = length(aws_iam_role_policy.apply_identity.policy) <= 10240
    error_message = "apply-identity の role の inline policy が 10,240 文字を超えています。"
  }

  assert {
    condition     = length(aws_iam_policy.boundary) == 3 && length(aws_iam_policy.workload.policy) <= 6144 && length(aws_iam_policy.workload_read.policy) <= 6144 && length(aws_iam_policy.workload_2.policy) <= 6144 && length(aws_iam_policy.workload_read_2.policy) <= 6144 && length(aws_iam_policy.workload_3.policy) <= 6144
    error_message = "apply の role の workload の policy が 6,144 文字を超えているか、boundary の数が3（共有と ops-notification と論理名 app）ではありません。測る policy を見直してください。"
  }

  assert {
    condition     = alltrue([for p in concat([aws_iam_policy.workload, aws_iam_policy.workload_2, aws_iam_policy.workload_read, aws_iam_policy.workload_read_2], aws_iam_policy.governance_3, aws_iam_policy.governance_5, aws_iam_policy.members) : length(p.policy) <= 5529])
    error_message = "apply の role の workload・workload-2・workload-read・workload-read-2 か、apply-identity の role の governance-3・governance-5・members の policy が 5,529 文字（6,144 文字の 90%）を超えています（決定21。同じ role の同じ役割の policy へ完結した文を移してください）: ${join(", ", [for p in concat([aws_iam_policy.workload, aws_iam_policy.workload_2, aws_iam_policy.workload_read, aws_iam_policy.workload_read_2], aws_iam_policy.governance_3, aws_iam_policy.governance_5, aws_iam_policy.members) : "${p.name}=${length(p.policy)}" if length(p.policy) > 5529])}"
  }

  assert {
    condition     = keys(aws_iam_policy.boundary) == concat(["image-registry"], [for k in sort(var.image_registry_repositories) : "image-registry-${k}"], ["ops-notification"]) && alltrue([for p in values(aws_iam_policy.boundary) : length(p.policy) <= 5529])
    error_message = "boundary が無いか、上限の 90%（5,529 文字。deployment-identity/ADR-0201 決定21）を超えています: env=${var.env} partition=${data.aws_partition.current.partition} ${join(", ", [for k, p in aws_iam_policy.boundary : "${k}=${length(p.policy)}"])}"
  }

  assert {
    condition     = one([for st in jsondecode(aws_iam_policy.boundary["ops-notification"].policy).Statement : st.Resource if(st.Effect == "Allow" && try(st.Action, "") == "sns:Publish")]) == ["arn:aws:sns:ap-southeast-2:123456789012:abcdefghijklmnopqrstuvwxyz0123456789ab-dev-ops-notification", "arn:aws:sns:us-east-1:123456789012:abcdefghijklmnopqrstuvwxyz0123456789ab-dev-ops-notification-us-east-1"]
    error_message = "aws の partition の境界の入力で、us-east-1 の ARN が足されていません。"
  }

  assert {
    condition = (
      length(one([for st in jsondecode(aws_iam_policy.workload_read.policy).Statement : st.Resource if st.Sid == "ReadWorkloadTopics"])) == 2 &&
      length(one([for st in jsondecode(aws_iam_policy.workload.policy).Statement : st.Resource if st.Sid == "ManageWorkloadSchedules"])) == 4 &&
      one([for st in jsondecode(aws_iam_policy.boundary["ops-notification"].policy).Statement : [st.Resource, st.Condition.StringEquals["kms:ViaService"]] if(st.Effect == "Allow" && can(st.Condition.StringEquals["kms:ViaService"]) && try(st.Action, null) == ["kms:Decrypt", "kms:GenerateDataKey"] && alltrue([for v in st.Condition.StringEquals["kms:ViaService"] : startswith(v, "sns.")]))]) == [
        [for r in [data.aws_region.current.region, "us-east-1"] : "arn:${data.aws_partition.current.partition}:kms:${r}:${data.aws_caller_identity.current.account_id}:key/*"],
        ["sns.${data.aws_region.current.region}.amazonaws.com", "sns.us-east-1.amazonaws.com"],
      ]
    )
    error_message = "aws の partition の境界の入力で、workload の2つの policy と boundary が2つの region の形になっていません。"
  }

  assert {
    condition = alltrue([
      for m in [{
        governance            = aws_iam_policy.governance
        governance_2          = aws_iam_policy.governance_2
        governance_5          = aws_iam_policy.governance_5
        governance_6          = aws_iam_policy.governance_6
        governance_read       = aws_iam_policy.governance_read
        governance_3          = aws_iam_policy.governance_3
        governance_4          = aws_iam_policy.governance_4
        governance_read_2     = aws_iam_policy.governance_read_2
        governance_read_3     = aws_iam_policy.governance_read_3
        members               = aws_iam_policy.members
        manage                = [aws_iam_policy.manage]
        workload              = [aws_iam_policy.workload]
        workload_read         = [aws_iam_policy.workload_read]
        workload_2            = [aws_iam_policy.workload_2]
        workload_read_2       = [aws_iam_policy.workload_read_2]
        workload_3            = [aws_iam_policy.workload_3]
        security_tooling      = aws_iam_policy.security_tooling
        security_tooling_read = aws_iam_policy.security_tooling_read
        audit_evidence        = aws_iam_policy.audit_evidence
        audit_evidence_read   = aws_iam_policy.audit_evidence_read
        audit_evidence_2      = aws_iam_policy.audit_evidence_2
        audit_evidence_read_2 = aws_iam_policy.audit_evidence_read_2
        image_registry        = aws_iam_policy.image_registry
        image_registry_read   = aws_iam_policy.image_registry_read
        image_registry_roles  = values(aws_iam_policy.image_registry_roles)
        manage_2              = aws_iam_policy.manage_2
        boundary_read         = aws_iam_policy.boundary_read
        service_read          = aws_iam_policy.service_read
        service_manage        = aws_iam_policy.service_manage
        service_boundary      = values(aws_iam_policy.service_boundary)
        boundary              = values(aws_iam_policy.boundary)
      }] :
      length(jsondecode(file("../../../../conftest/plan/decl.json")).policy_plan.deployment_identity.customer_managed_policies) == length(toset(jsondecode(file("../../../../conftest/plan/decl.json")).policy_plan.deployment_identity.customer_managed_policies)) &&
      toset(keys(m)) == toset([for a in jsondecode(file("../../../../conftest/plan/decl.json")).policy_plan.deployment_identity.customer_managed_policies : trimprefix(a, "module.deployment_identity.module.github_oidc.aws_iam_policy.")]) &&
      alltrue([for p in flatten(values(m)) : length(p.policy) <= (endswith(p.name, "-ci-service-resource-boundary") ? 6000 : 5529)])
    ])
    error_message = "customer managed policy が決定21 の長さ（5,529 文字。払い出しの資源の role の boundary は 6,000 文字）を超えているか、長さを測る policy の集合が conftest/plan/decl.json の deployment_identity.customer_managed_policies と一致していないか、宣言に重複があります。"
  }

  assert {
    condition = [for p in [
      aws_iam_role_policy.apply_identity.policy,
      aws_iam_policy.manage.policy,
      aws_iam_policy.workload_read.policy,
      ] : [for s in jsondecode(p).Statement : s.Sid if contains(["ReadChatbotServiceLinkedRole", "CreateChatbotServiceLinkedRole", "UpdateChatbotServiceLinkedRole"], s.Sid)]
    ] == [["ReadChatbotServiceLinkedRole"], ["CreateChatbotServiceLinkedRole", "UpdateChatbotServiceLinkedRole"], ["ReadChatbotServiceLinkedRole"]]
    error_message = "aws の partition の境界の入力で、長さを測る plan・apply-identity の inline policy、manage、workload の読み取りの policy に、aws でだけ置く Chatbot の service-linked role の文が入っていません。"
  }

  # サービス基盤の CI の role の inline policy（role ごとの inline の上限 10,240 文字）と 役割ごとの CI の boundary（それぞれ 6,144 文字）を、入力の境界で
  # 上限の 90% に収める（deployment-identity/ADR-0201 決定21、ADR-0003 決定3-5）。
  assert {
    condition     = length(aws_iam_role_policy.service) == 4 && alltrue([for p in values(aws_iam_role_policy.service) : length(p.policy) <= 9216]) && length(aws_iam_policy.service_boundary) == 4 && alltrue([for k, p in aws_iam_policy.service_boundary : length(p.policy) <= (k == "resource" ? 6000 : 5529)])
    error_message = "サービス基盤の CI の inline policy か boundary が無いか、上限の 90%（資源の boundary は 6,000 文字）を超えています: partition=${data.aws_partition.current.partition} ${join(", ", concat([for k, p in aws_iam_role_policy.service : "${k}=${length(p.policy)}"], [for k, p in aws_iam_policy.service_boundary : "${k}-boundary=${length(p.policy)}"]))}"
  }

  # 付与の文を manage の policy に移した後の、dev の境界の入力での余り（決定21 の見直し値）。
  assert {
    condition     = length(aws_iam_role_policy.apply_identity.policy) <= 9216 && length(aws_iam_policy.manage.policy) <= 5529
    error_message = "境界の入力で、dev の apply-identity の inline policy が 9,216 文字か manage の policy が 5,529 文字（決定21 の 90%）を超えています: inline=${length(aws_iam_role_policy.apply_identity.policy)} manage=${length(aws_iam_policy.manage.policy)}"
  }

  # inline policy は role ごとに 9,216 文字（10,240 文字の 90%）以下（決定21）。
  assert {
    condition     = alltrue([for x in concat([for k, x in aws_iam_role_policy.this : { name = k, length = length(x.policy) }], [{ name = "apply_identity", length = length(aws_iam_role_policy.apply_identity.policy) }], [for k, x in aws_iam_role_policy.service : { name = format("service-%s", k), length = length(x.policy) }]) : x.length <= 9216])
    error_message = "境界の入力で、role の inline policy のどれかが 9,216 文字（10,240 文字の 90%）を超えています。"
  }
}

run "policy_length_image_registry_aws_max" {
  command   = apply
  state_key = "policy_length_image_registry_aws_max"

  variables {
    organization = {
      id                       = "o-exampleorg"
      root_arn                 = "arn:aws:organizations::123456789012:root/o-exampleorg/r-ab12"
      management_account_arn   = "arn:aws:organizations::123456789012:account/o-exampleorg/123456789012"
      member_account_arns      = {}
      organizational_unit_arns = {}
      policy_arns              = {}
      policy_types             = []
    }
    log_archive_account_id = format("%012d", 21)
    env                    = "dev"
    # 論理名は公開入力の上限の24件・20文字とする（決定17）。
    image_registry_repositories  = [for i in range(24) : format("repository-name-%04d", i)]
    management_account_id        = format("%012d", 31)
    provision_service            = true
    service                      = { github = { owner = "acme", owner_id = "182787471", repository = "service", repository_id = "1494671082" }, bucket_names = { state = format("%063d", 21), plan = format("%063d", 22), apply = format("%063d", 23) }, key_alias_names = { state = format("alias/%0250d", 31), output = format("alias/%0250d", 32) }, contract_version = "1", state_keys = ["service/terraform.tfstate"], registry_project = "acmesvcabcdefghijklm" }
    service_state_key_arn        = "arn:aws:kms:ap-northeast-1:123456789012:key/1234abcd-12ab-34cd-56ef-1234567890ab"
    bootstrap_read_role          = null
    bootstrap_member_account_ids = {}
    name_prefix                  = "abcdefghijklmnopqrstuvwxyz0123456789ab-dev"
    state_bucket_arn             = format("arn:aws:s3:::%063d", 1)
    state_key_arn                = "arn:aws:kms:ap-southeast-2:123456789012:key/1234abcd-12ab-34cd-56ef-1234567890ab"
    output_key_arn               = "arn:aws:kms:ap-southeast-2:123456789012:key/5678abcd-12ab-34cd-56ef-1234567890ab"
    plan_output_bucket_arn       = format("arn:aws:s3:::%063d", 2)
    apply_output_bucket_arn      = format("arn:aws:s3:::%063d", 3)
    break_glass_arns             = [for i in range(4) : format("arn:aws:iam::123456789012:group/break-glass/%0128d", i)]
  }

  override_data {
    target = data.aws_partition.current
    values = { partition = "aws" }
  }
  override_data {
    target = data.aws_region.current
    values = { region = "ap-southeast-2" }
  }
  override_resource {
    target = aws_iam_openid_connect_provider.github
    values = { arn = "arn:aws:iam::123456789012:oidc-provider/token.actions.githubusercontent.com" }
  }

  # 論理名を公開入力の上限（24件・20文字）で、management_account_id も渡して測る（決定17・21）。測る policy と頁と boundary と、
  # 長さに効く文が在ることを先に見る。どれかが欠けると、長さの assert は短い文書で通る。
  assert {
    condition = (
      length(aws_iam_policy.image_registry) == 1 && length(aws_iam_policy.image_registry_read) == 1 && length(aws_iam_policy.manage_2) == 1 && length(aws_iam_policy.boundary_read) == 1 &&
      keys(aws_iam_policy.image_registry_roles) == ["roles", "roles-2", "roles-3"] &&
      keys(aws_iam_policy.boundary) == concat(["image-registry"], [for i in range(24) : format("image-registry-repository-name-%04d", i)], ["ops-notification"]) &&
      keys(aws_iam_policy.service_boundary) == ["backend", "plan", "resource", "unlock"] && keys(aws_iam_role_policy.service) == ["backend", "plan", "resource", "unlock"] &&
      [for st in jsondecode(aws_iam_policy.workload_read_2.policy).Statement : st if try(st.Sid, "") == "ReadAccountIdsParameterForWorkload"] == [{ Sid = "ReadAccountIdsParameterForWorkload", Effect = "Allow", Action = "ssm:GetParameter", Resource = "arn:aws:ssm:ap-southeast-2:000000000031:parameter/abcdefghijklmnopqrstuvwxyz0123456789ab/organization-baseline/account-ids" }]
    )
    error_message = "論理名の上限の境界の run で、image-registry の policy・頁・boundary か、払い出しの boundary と inline policy か、共有の account-ids の parameter の読みが揃っていません。"
  }

  # 論理名ごとの repository と push の role の完全な ARN が、24件すべて文に並ぶ。
  assert {
    condition = [
      one([for st in jsondecode(aws_iam_policy.image_registry[0].policy).Statement : st.Resource if st.Sid == "ManageRepositories"]),
      one([for st in jsondecode(aws_iam_policy.image_registry_read[0].policy).Statement : st.Resource if st.Sid == "ReadRepositories"]),
      one([for st in jsondecode(aws_iam_policy.workload_3.policy).Statement : st.Resource if try(st.Sid, "") == "ListImageRegistryRoleInstanceProfiles"]),
      one([for st in jsondecode(aws_iam_policy.workload_read_2.policy).Statement : st.Resource if try(st.Sid, "") == "ReadImageRegistryRoles"]),
    ] == [[for i in range(24) : format("arn:aws:ecr:ap-southeast-2:123456789012:repository/abcdefghijklmnopqrstuvwxyz0123456789ab-dev/repository-name-%04d", i)], [for i in range(24) : format("arn:aws:ecr:ap-southeast-2:123456789012:repository/abcdefghijklmnopqrstuvwxyz0123456789ab-dev/repository-name-%04d", i)], [for i in range(24) : format("arn:aws:iam::123456789012:role/abcdefghijklmnopqrstuvwxyz0123456789ab-dev-ecr-publish-repository-name-%04d", i)], [for i in range(24) : format("arn:aws:iam::123456789012:role/abcdefghijklmnopqrstuvwxyz0123456789ab-dev-ecr-publish-repository-name-%04d", i)]]
    error_message = "論理名の上限の境界で、repository の管理と読み取りか、push の role の instance profile の一覧と読み取りの Resource が、24件の完全な ARN になっていません。"
  }

  # 長さを測る policy の集合は conftest/plan/decl.json の deployment_identity.customer_managed_policies と一致し、どれも 5,529 文字
  # （6,144 文字の 90%）以下、払い出しの資源の role の boundary だけ 6,000 文字以下（決定21）。
  assert {
    condition = alltrue([for m in [{
      audit_evidence        = [for x in aws_iam_policy.audit_evidence : { name = x.name, length = length(x.policy), limit = 5529 }]
      audit_evidence_2      = [for x in aws_iam_policy.audit_evidence_2 : { name = x.name, length = length(x.policy), limit = 5529 }]
      audit_evidence_read   = [for x in aws_iam_policy.audit_evidence_read : { name = x.name, length = length(x.policy), limit = 5529 }]
      audit_evidence_read_2 = [for x in aws_iam_policy.audit_evidence_read_2 : { name = x.name, length = length(x.policy), limit = 5529 }]
      boundary              = [for k, x in aws_iam_policy.boundary : { name = x.name, length = length(x.policy), limit = 5529 }]
      boundary_read         = [for x in aws_iam_policy.boundary_read : { name = x.name, length = length(x.policy), limit = 5529 }]
      governance            = [for x in aws_iam_policy.governance : { name = x.name, length = length(x.policy), limit = 5529 }]
      governance_2          = [for x in aws_iam_policy.governance_2 : { name = x.name, length = length(x.policy), limit = 5529 }]
      governance_3          = [for x in aws_iam_policy.governance_3 : { name = x.name, length = length(x.policy), limit = 5529 }]
      governance_4          = [for x in aws_iam_policy.governance_4 : { name = x.name, length = length(x.policy), limit = 5529 }]
      governance_5          = [for x in aws_iam_policy.governance_5 : { name = x.name, length = length(x.policy), limit = 5529 }]
      governance_6          = [for x in aws_iam_policy.governance_6 : { name = x.name, length = length(x.policy), limit = 5529 }]
      governance_read       = [for x in aws_iam_policy.governance_read : { name = x.name, length = length(x.policy), limit = 5529 }]
      governance_read_2     = [for x in aws_iam_policy.governance_read_2 : { name = x.name, length = length(x.policy), limit = 5529 }]
      governance_read_3     = [for x in aws_iam_policy.governance_read_3 : { name = x.name, length = length(x.policy), limit = 5529 }]
      image_registry        = [for x in aws_iam_policy.image_registry : { name = x.name, length = length(x.policy), limit = 5529 }]
      image_registry_read   = [for x in aws_iam_policy.image_registry_read : { name = x.name, length = length(x.policy), limit = 5529 }]
      image_registry_roles  = [for k, x in aws_iam_policy.image_registry_roles : { name = x.name, length = length(x.policy), limit = 5529 }]
      manage                = [{ name = aws_iam_policy.manage.name, length = length(aws_iam_policy.manage.policy), limit = 5529 }]
      manage_2              = [for x in aws_iam_policy.manage_2 : { name = x.name, length = length(x.policy), limit = 5529 }]
      members               = [for x in aws_iam_policy.members : { name = x.name, length = length(x.policy), limit = 5529 }]
      security_tooling      = [for x in aws_iam_policy.security_tooling : { name = x.name, length = length(x.policy), limit = 5529 }]
      security_tooling_read = [for x in aws_iam_policy.security_tooling_read : { name = x.name, length = length(x.policy), limit = 5529 }]
      service_boundary      = [for k, x in aws_iam_policy.service_boundary : { name = x.name, length = length(x.policy), limit = k == "resource" ? 6000 : 5529 }]
      service_manage        = [for x in aws_iam_policy.service_manage : { name = x.name, length = length(x.policy), limit = 5529 }]
      service_read          = [for x in aws_iam_policy.service_read : { name = x.name, length = length(x.policy), limit = 5529 }]
      workload              = [{ name = aws_iam_policy.workload.name, length = length(aws_iam_policy.workload.policy), limit = 5529 }]
      workload_2            = [{ name = aws_iam_policy.workload_2.name, length = length(aws_iam_policy.workload_2.policy), limit = 5529 }]
      workload_3            = [{ name = aws_iam_policy.workload_3.name, length = length(aws_iam_policy.workload_3.policy), limit = 5529 }]
      workload_read         = [{ name = aws_iam_policy.workload_read.name, length = length(aws_iam_policy.workload_read.policy), limit = 5529 }]
      workload_read_2       = [{ name = aws_iam_policy.workload_read_2.name, length = length(aws_iam_policy.workload_read_2.policy), limit = 5529 }]
      }] :
      toset(keys(m)) == toset([for a in jsondecode(file("../../../../conftest/plan/decl.json")).policy_plan.deployment_identity.customer_managed_policies : trimprefix(a, "module.deployment_identity.module.github_oidc.aws_iam_policy.")]) && alltrue([for x in flatten(values(m)) : x.length <= x.limit])
    ])
    error_message = "論理名の上限の境界で、長さを測る policy の集合が conftest/plan/decl.json の deployment_identity.customer_managed_policies と違うか、customer managed policy が 5,529 文字（払い出しの資源の role の boundary は 6,000 文字）を超えています。"
  }

  # inline policy は role ごとに 9,216 文字（10,240 文字の 90%）以下（決定21）。
  assert {
    condition     = alltrue([for x in concat([for k, x in aws_iam_role_policy.this : { name = k, length = length(x.policy) }], [{ name = "apply_identity", length = length(aws_iam_role_policy.apply_identity.policy) }], [for k, x in aws_iam_role_policy.service : { name = format("service-%s", k), length = length(x.policy) }]) : x.length <= 9216])
    error_message = "論理名の上限の境界で、role の inline policy のどれかが 9,216 文字（10,240 文字の 90%）を超えています。"
  }

  assert {
    condition     = [for k in ["apply", "plan", "apply_identity"] : length(aws_iam_role_policy_attachments_exclusive.this[k].policy_arns)] == [10, 5, 5]
    error_message = "論理名の上限の境界で、apply・plan・apply-identity の role に付く managed policy の数が 10・5・5 ではありません。"
  }
}
