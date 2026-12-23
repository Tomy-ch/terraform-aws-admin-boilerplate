mock_provider "aws" {
  mock_data "aws_caller_identity" {
    defaults = { account_id = "123456789012" }
  }
  mock_data "aws_region" {
    defaults = { region = "ap-northeast-1" }
  }
  mock_data "aws_partition" {
    defaults = { partition = "aws" }
  }
  mock_resource "aws_kms_key" {
    defaults = { arn = "arn:aws:kms:ap-northeast-1:123456789012:key/1234abcd-12ab-34cd-56ef-1234567890ab" }
  }
}

variables {
  project = "tabp"
  env     = "dev"
  ci_role_arns = {
    plan           = "arn:aws:iam::123456789012:role/tabp-dev-ci-plan"
    apply_identity = "arn:aws:iam::123456789012:role/tabp-dev-ci-apply-identity"
  }
  service_role_arns = {
    plan    = "arn:aws:iam::123456789012:role/tabp-dev-ci-service-plan"
    backend = "arn:aws:iam::123456789012:role/tabp-dev-ci-service-backend"
    unlock  = "arn:aws:iam::123456789012:role/tabp-dev-ci-service-unlock"
  }
  repository_ci_role_arns = [
    "arn:aws:iam::123456789012:role/tabp-dev-ci-plan",
    "arn:aws:iam::123456789012:role/tabp-dev-ci-apply",
    "arn:aws:iam::123456789012:role/tabp-dev-ci-apply-identity",
    "arn:aws:iam::123456789012:role/tabp-dev-ci-unlock-identity",
    "arn:aws:iam::123456789012:role/tabp-dev-ci-unlock",
  ]
  state_keys                              = ["service/terraform.tfstate", "image-registry/terraform.tfstate"]
  break_glass_role_arn                    = "arn:aws:iam::123456789012:role/break-glass/tabp-break-glass"
  provisioning_grant                      = "tabp-ci-apply-identity-20261214000000000000000001"
  output_reader_permission_set_name       = "tabp-terraform-plan"
  state_noncurrent_version_retention_days = 90
  plan_output_retention_days              = 30
}

run "names" {
  command = plan

  assert {
    condition = output.bucket_names == {
      state = "tabp-svc-dev-tfstate-123456789012-ap-northeast-1-an"
      plan  = "tabp-svc-dev-tfplan-123456789012-ap-northeast-1-an"
      apply = "tabp-svc-dev-tfapply-123456789012-ap-northeast-1-an"
    }
    error_message = "払い出す Bucket の名前が <project>-svc-<env>-<種類>-<account>-<region>-an になっていません。"
  }

  assert {
    condition     = output.key_alias_names == { state = "alias/tabp-svc-dev-tfstate" }
    error_message = "払い出す鍵の alias が alias/<project>-svc-<env>-tfstate の1つになっていません。"
  }

  assert {
    condition     = aws_kms_alias.state.name == output.key_alias_names.state
    error_message = "alias の resource と出力の名前が食い違っています。"
  }
}

run "keys" {
  command = plan

  assert {
    condition = alltrue([for k in [aws_kms_key.state] :
      k.key_usage == "ENCRYPT_DECRYPT" && k.customer_master_key_spec == "SYMMETRIC_DEFAULT" && k.multi_region == false && k.is_enabled == true &&
      k.enable_key_rotation == true && k.rotation_period_in_days == 365 && k.deletion_window_in_days == 30 && k.bypass_policy_lockout_safety_check == false
    ])
    error_message = "払い出す鍵が、有効な単一リージョンの対称鍵・自動回転365日・削除待機30日・lockout safety check を迂回しない設定になっていません（state-backend/ADR-0002 決定7）。"
  }
}

# 管理と回復の文。暗号操作を名指した相手だけに許し、アカウントへの委任は break-glass に限った回復の1文。
run "key_policies_common" {
  command = plan

  assert {
    condition = alltrue([for doc in [jsondecode(output.state_key_policy)] :
      [for s in doc.Statement : s if s.Sid == "BreakGlassKeyRecovery"] == [{
        Sid       = "BreakGlassKeyRecovery"
        Effect    = "Allow"
        Principal = { AWS = "arn:aws:iam::123456789012:root" }
        Action    = ["kms:DescribeKey", "kms:GetKeyPolicy", "kms:PutKeyPolicy"]
        Resource  = "*"
        Condition = { ArnEquals = { "aws:PrincipalArn" = "arn:aws:iam::123456789012:role/break-glass/tabp-break-glass" } }
      }]
    ])
    error_message = "回復の委任が、break-glass の role に限った DescribeKey・GetKeyPolicy・PutKeyPolicy の1文になっていません。"
  }

  assert {
    condition = alltrue([for doc in [jsondecode(output.state_key_policy)] :
      length([for s in doc.Statement : s if try(s.Principal.AWS, null) == "arn:aws:iam::123456789012:root"]) == 1
    ])
    error_message = "アカウントへの委任が回復の1文のほかにもあります。"
  }

  assert {
    condition = alltrue([for doc in [jsondecode(output.state_key_policy)] :
      [for s in doc.Statement : { p = s.Principal.AWS, a = s.Action } if contains(["ApplyIdentityKeyAdministration", "PlanRoleRead"], s.Sid)] == [
        { p = ["arn:aws:iam::123456789012:role/tabp-dev-ci-apply-identity"], a = ["kms:CreateAlias", "kms:DescribeKey", "kms:EnableKeyRotation", "kms:GetKeyPolicy", "kms:GetKeyRotationStatus", "kms:ListResourceTags", "kms:PutKeyPolicy"] },
        { p = ["arn:aws:iam::123456789012:role/tabp-dev-ci-plan"], a = ["kms:DescribeKey", "kms:GetKeyPolicy", "kms:GetKeyRotationStatus", "kms:ListResourceTags"] },
      ]
    ])
    error_message = "本リポジトリの apply-identity と plan の role の文が、決定7 の管理と読み取りの組になっていません。"
  }

  assert {
    condition = alltrue([for doc in [jsondecode(output.state_key_policy)] :
      length([for s in doc.Statement : s if anytrue([for a in flatten([s.Action]) : contains(["kms:Decrypt", "kms:GenerateDataKey"], a)]) && anytrue([for p in flatten([try(s.Principal.AWS, [])]) : contains(["arn:aws:iam::123456789012:role/tabp-dev-ci-plan", "arn:aws:iam::123456789012:role/tabp-dev-ci-apply-identity"], p)])]) == 0
    ])
    error_message = "本リポジトリの CI の role に、払い出す鍵の暗号操作を許しています（state-backend/ADR-0002 決定4）。"
  }

  assert {
    condition     = alltrue([for doc in [jsondecode(output.state_key_policy)] : length([for s in doc.Statement : s if contains(flatten([s.Action]), "kms:ScheduleKeyDeletion")]) == 0])
    error_message = "払い出す鍵の Key Policy が鍵の削除を許しています。"
  }
}

run "state_key_policy" {
  command = plan

  assert {
    condition = { for s in jsondecode(output.state_key_policy).Statement : s.Sid => s if startswith(s.Sid, "Service") } == {
      ServicePlanViaS3Read = {
        Sid       = "ServicePlanViaS3Read"
        Effect    = "Allow"
        Principal = { AWS = ["arn:aws:iam::123456789012:role/tabp-dev-ci-service-plan"] }
        Action    = "kms:Decrypt"
        Resource  = "*"
        Condition = { StringEquals = {
          "kms:ViaService" = "s3.ap-northeast-1.amazonaws.com"
          "kms:EncryptionContext:aws:s3:arn" = [
            "arn:aws:s3:::tabp-svc-dev-tfstate-123456789012-ap-northeast-1-an/image-registry/terraform.tfstate",
            "arn:aws:s3:::tabp-svc-dev-tfstate-123456789012-ap-northeast-1-an/service/terraform.tfstate",
          ]
        } }
      }
      ServiceBackendViaS3ReadWrite = {
        Sid       = "ServiceBackendViaS3ReadWrite"
        Effect    = "Allow"
        Principal = { AWS = ["arn:aws:iam::123456789012:role/tabp-dev-ci-service-backend"] }
        Action    = ["kms:Decrypt", "kms:GenerateDataKey"]
        Resource  = "*"
        Condition = {
          StringEquals = { "kms:ViaService" = "s3.ap-northeast-1.amazonaws.com" }
          StringLike = { "kms:EncryptionContext:aws:s3:arn" = [
            "arn:aws:s3:::tabp-svc-dev-tfstate-123456789012-ap-northeast-1-an/image-registry/terraform.tfstate",
            "arn:aws:s3:::tabp-svc-dev-tfstate-123456789012-ap-northeast-1-an/image-registry/terraform.tfstate.tflock",
            "arn:aws:s3:::tabp-svc-dev-tfstate-123456789012-ap-northeast-1-an/service/terraform.tfstate",
            "arn:aws:s3:::tabp-svc-dev-tfstate-123456789012-ap-northeast-1-an/service/terraform.tfstate.tflock",
          ] }
        }
      }
      ServiceUnlockViaS3Read = {
        Sid       = "ServiceUnlockViaS3Read"
        Effect    = "Allow"
        Principal = { AWS = ["arn:aws:iam::123456789012:role/tabp-dev-ci-service-unlock"] }
        Action    = "kms:Decrypt"
        Resource  = "*"
        Condition = { StringEquals = {
          "kms:ViaService" = "s3.ap-northeast-1.amazonaws.com"
          "kms:EncryptionContext:aws:s3:arn" = [
            "arn:aws:s3:::tabp-svc-dev-tfstate-123456789012-ap-northeast-1-an/image-registry/terraform.tfstate.tflock",
            "arn:aws:s3:::tabp-svc-dev-tfstate-123456789012-ap-northeast-1-an/service/terraform.tfstate.tflock",
          ]
        } }
      }
      ServicePlanOutputViaS3ReadWrite = {
        Sid       = "ServicePlanOutputViaS3ReadWrite"
        Effect    = "Allow"
        Principal = { AWS = ["arn:aws:iam::123456789012:role/tabp-dev-ci-service-plan"] }
        Action    = ["kms:Decrypt", "kms:GenerateDataKey"]
        Resource  = "*"
        Condition = {
          StringEquals = { "kms:ViaService" = "s3.ap-northeast-1.amazonaws.com" }
          StringLike = { "kms:EncryptionContext:aws:s3:arn" = [
            "arn:aws:s3:::tabp-svc-dev-tfplan-123456789012-ap-northeast-1-an/branch/*",
            "arn:aws:s3:::tabp-svc-dev-tfplan-123456789012-ap-northeast-1-an/pr/*",
          ] }
        }
      }
      ServiceBackendOutputViaS3ReadWrite = {
        Sid       = "ServiceBackendOutputViaS3ReadWrite"
        Effect    = "Allow"
        Principal = { AWS = ["arn:aws:iam::123456789012:role/tabp-dev-ci-service-backend"] }
        Action    = ["kms:Decrypt", "kms:GenerateDataKey"]
        Resource  = "*"
        Condition = {
          StringEquals = { "kms:ViaService" = "s3.ap-northeast-1.amazonaws.com" }
          StringLike   = { "kms:EncryptionContext:aws:s3:arn" = ["arn:aws:s3:::tabp-svc-dev-tfapply-123456789012-ap-northeast-1-an/apply/*"] }
        }
      }
    }
    error_message = "state の鍵のサービス基盤の role の文が、plan は state の復号と plan の出力の pr/・branch/ の復号と生成、apply は state と lock の復号と生成と apply の出力の apply/ の復号と生成、unlock は lock の復号だけで、state と出力が別の文になっていません（state-backend/ADR-0002 決定7）。"
  }

  assert {
    condition     = sort([for s in jsondecode(output.state_key_policy).Statement : s.Sid]) == sort(["ApplyIdentityKeyAdministration", "PlanRoleRead", "BreakGlassKeyRecovery", "ServicePlanViaS3Read", "ServiceBackendViaS3ReadWrite", "ServiceUnlockViaS3Read", "ServicePlanOutputViaS3ReadWrite", "ServiceBackendOutputViaS3ReadWrite", "PermissionSetsViaS3Read0"])
    error_message = "state の鍵の Key Policy の文の集合が想定と違います。"
  }
}

# 人の読み手の文と、lock の解除の role が出力に触れないこと。
run "state_key_policy_output_readers" {
  command = plan

  assert {
    condition = [for s in jsondecode(output.state_key_policy).Statement : s if s.Sid == "PermissionSetsViaS3Read0"] == [{
      Sid       = "PermissionSetsViaS3Read0"
      Effect    = "Allow"
      Principal = { AWS = "*" }
      Action    = "kms:Decrypt"
      Resource  = "*"
      Condition = {
        StringEquals = { "kms:CallerAccount" = "123456789012", "kms:ViaService" = "s3.ap-northeast-1.amazonaws.com" }
        ArnLike      = { "aws:PrincipalArn" = "arn:aws:iam::123456789012:role/aws-reserved/sso.amazonaws.com/ap-northeast-1/AWSReservedSSO_tabp-terraform-plan_*" }
        StringLike = { "kms:EncryptionContext:aws:s3:arn" = [
          "arn:aws:s3:::tabp-svc-dev-tfplan-123456789012-ap-northeast-1-an/*",
          "arn:aws:s3:::tabp-svc-dev-tfapply-123456789012-ap-northeast-1-an/*",
        ] }
      }
    }]
    error_message = "人の読み手の文が、permission set の role に限った、2つの出力の Bucket の object の復号だけの1文になっていません（state-backend/ADR-0201 決定10）。"
  }

  assert {
    condition     = [for s in jsondecode(output.state_key_policy).Statement : s.Sid if contains(flatten([try(s.Principal.AWS, [])]), "arn:aws:iam::123456789012:role/tabp-dev-ci-service-unlock")] == ["ServiceUnlockViaS3Read"]
    error_message = "lock の解除の role に、lock の復号の文のほかの文があります。"
  }
}

# 鍵の ARN は plan では決まらないので、mock の apply で読む。
run "bucket_keys" {
  command = apply

  assert {
    condition     = module.s3.kms_key_arn == aws_kms_key.state.arn && module.plan_output.kms_key_arn == aws_kms_key.state.arn && module.apply_output.kms_key_arn == aws_kms_key.state.arn
    error_message = "払い出す3つの Bucket の暗号化が、同じ state の鍵を使っていません。"
  }
}

run "state_bucket_writers" {
  command = plan

  assert {
    condition = output.state_object_writers == {
      serviceBackend = {
        principal_arn = "arn:aws:iam::123456789012:role/tabp-dev-ci-service-backend"
        keys          = toset(["image-registry/terraform.tfstate", "image-registry/terraform.tfstate.tflock", "service/terraform.tfstate", "service/terraform.tfstate.tflock"])
        access        = "write"
      }
      serviceUnlock = {
        principal_arn = "arn:aws:iam::123456789012:role/tabp-dev-ci-service-unlock"
        keys          = toset(["image-registry/terraform.tfstate.tflock", "service/terraform.tfstate.tflock"])
        access        = "delete"
      }
    }
    error_message = "state Bucket の書き手が、apply は契約の state と lock の write、unlock は lock の delete だけになっていません（state-backend/ADR-0002 決定4）。"
  }

  assert {
    condition     = module.plan_output.writers == toset([{ role_arn = "arn:aws:iam::123456789012:role/tabp-dev-ci-service-plan", key_prefix = "pr/" }, { role_arn = "arn:aws:iam::123456789012:role/tabp-dev-ci-service-plan", key_prefix = "branch/" }])
    error_message = "plan の出力の Bucket の書き手が、サービスの plan の role の pr/・branch/ だけになっていません。"
  }

  assert {
    condition     = module.apply_output.writers == toset([{ role_arn = "arn:aws:iam::123456789012:role/tabp-dev-ci-service-backend", key_prefix = "apply/" }])
    error_message = "apply の出力の Bucket の書き手が、サービスの apply の role の apply/ だけになっていません。"
  }
}

# 払い出しの3つの Bucket の暗号化と保持日数（state-backend/ADR-0002 決定3・6）。2本の鍵を別の ARN にして、取り違えを落とす。
# 版の保持は modules/s3 と internal/plan-output が固定の値で持ち、それぞれのテストが見る。
run "bucket_settings" {
  command = plan

  override_resource {
    target          = aws_kms_key.state
    override_during = plan
    values          = { arn = "arn:aws:kms:ap-northeast-1:123456789012:key/1111aaaa-12ab-34cd-56ef-1234567890ab" }
  }

  override_resource {
    target          = aws_kms_key.output
    override_during = plan
    values          = { arn = "arn:aws:kms:ap-northeast-1:123456789012:key/2222bbbb-12ab-34cd-56ef-1234567890ab" }
  }

  assert {
    condition = (
      module.s3.kms_key_arn == "arn:aws:kms:ap-northeast-1:123456789012:key/1111aaaa-12ab-34cd-56ef-1234567890ab" &&
      module.plan_output.kms_key_arn == "arn:aws:kms:ap-northeast-1:123456789012:key/2222bbbb-12ab-34cd-56ef-1234567890ab" &&
      module.apply_output.kms_key_arn == "arn:aws:kms:ap-northeast-1:123456789012:key/2222bbbb-12ab-34cd-56ef-1234567890ab"
    )
    error_message = "state Bucket が state の鍵で、出力の2つの Bucket が出力の鍵で暗号化されていません。"
  }

  assert {
    condition     = module.s3.noncurrent_version_retention_days == 90 && module.plan_output.retention_days == { current = 30, noncurrent = 30 } && module.apply_output.retention_days == { current = 30, noncurrent = 30 }
    error_message = "state の古い版の保持日数か、出力の保持日数が、入力の値になっていません。"
  }
}

# 63文字ちょうどは、Bucket を作る module の名前の定義を通っても plan が通る。64文字で落とすのは modules/s3 と internal/plan-output の
# precondition で、expect_failures は子 module の resource を指せないので、それぞれの module の name_too_long が持つ。
run "name_at_limit_dev" {
  command = plan

  variables {
    project = "abcdefghijklmnop"
  }

  assert {
    condition     = length(output.bucket_names.state) == 63 && length(output.bucket_names.apply) == 63
    error_message = "project が16文字で env が dev のとき、plan が通っていません。"
  }
}

run "state_keys_rejects_wildcard" {
  command = plan

  variables {
    state_keys = ["service/*.tfstate"]
  }

  expect_failures = [var.state_keys]
}

run "state_keys_rejects_leading_slash" {
  command = plan

  variables {
    state_keys = ["/service/terraform.tfstate"]
  }

  expect_failures = [var.state_keys]
}

run "state_keys_rejects_non_state" {
  command = plan

  variables {
    state_keys = ["service/terraform.tfstate.tflock"]
  }

  expect_failures = [var.state_keys]
}

run "state_keys_rejects_empty" {
  command = plan

  variables {
    state_keys = []
  }

  expect_failures = [var.state_keys]
}

run "service_role_arns_distinct" {
  command = plan

  variables {
    service_role_arns = {
      plan    = "arn:aws:iam::123456789012:role/tabp-dev-ci-service-plan"
      backend = "arn:aws:iam::123456789012:role/tabp-dev-ci-service-plan"
      unlock  = "arn:aws:iam::123456789012:role/tabp-dev-ci-service-unlock"
    }
  }

  expect_failures = [var.service_role_arns]
}

run "env_admin_rejected" {
  command = plan

  variables {
    env = "admin"
  }

  expect_failures = [var.env]
}

run "env_sandbox_rejected" {
  command = plan

  variables {
    env = "sandbox"
  }

  expect_failures = [var.env]
}

run "break_glass_role_arn_rejects_user" {
  command = plan

  variables {
    break_glass_role_arn = "arn:aws:iam::123456789012:user/tabp-break-glass"
  }

  expect_failures = [var.break_glass_role_arn]
}

# 本リポジトリの CI の5つの role のどれも、払い出しの role に取り違えられない（plan・apply-identity の外の3つも）。
run "service_role_arns_not_unlock_role" {
  command = plan

  variables {
    service_role_arns = {
      plan    = "arn:aws:iam::123456789012:role/tabp-dev-ci-unlock"
      backend = "arn:aws:iam::123456789012:role/tabp-dev-ci-service-backend"
      unlock  = "arn:aws:iam::123456789012:role/tabp-dev-ci-service-unlock"
    }
  }

  expect_failures = [aws_kms_key.state]
}

run "service_role_arns_not_plan_role" {
  command = plan

  variables {
    service_role_arns = {
      plan    = "arn:aws:iam::123456789012:role/tabp-dev-ci-service-plan"
      backend = "arn:aws:iam::123456789012:role/tabp-dev-ci-service-backend"
      unlock  = "arn:aws:iam::123456789012:role/tabp-dev-ci-plan"
    }
  }

  expect_failures = [aws_kms_key.state]
}

run "break_glass_role_in_other_account" {
  command = plan

  variables {
    break_glass_role_arn = "arn:aws:iam::222222222222:role/break-glass/tabp-break-glass"
  }

  expect_failures = [aws_kms_key.state]
}

run "service_role_arns_rejects_user" {
  command = plan

  variables {
    service_role_arns = {
      plan    = "arn:aws:iam::123456789012:user/tabp-dev-ci-service-plan"
      backend = "arn:aws:iam::123456789012:role/tabp-dev-ci-service-backend"
      unlock  = "arn:aws:iam::123456789012:role/tabp-dev-ci-service-unlock"
    }
  }

  expect_failures = [var.service_role_arns]
}

run "break_glass_role_in_other_partition" {
  command = plan

  variables {
    break_glass_role_arn = "arn:aws-cn:iam::123456789012:role/break-glass/tabp-break-glass"
  }

  expect_failures = [aws_kms_key.state]
}
