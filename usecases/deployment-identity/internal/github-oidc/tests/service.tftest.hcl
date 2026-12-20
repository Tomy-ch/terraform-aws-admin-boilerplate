# サービス基盤のリポジトリへの払い出しの権限（deployment-identity/ADR-0003、state-backend/ADR-0002、deployment-identity/ADR-0201 決定3）。
mock_provider "aws" {
  mock_resource "aws_iam_policy" {
    defaults = { arn = "arn:aws:iam::111111111111:policy/mock" }
  }
  mock_data "aws_caller_identity" {
    defaults = { account_id = "111111111111" }
  }
  mock_data "aws_region" {
    defaults = { region = "ap-northeast-1" }
  }
  mock_data "aws_partition" {
    defaults = { partition = "aws" }
  }
}

override_resource {
  target = aws_iam_policy.service_boundary["plan"]
  values = { arn = "arn:aws:iam::111111111111:policy/tabp-dev-ci-service-plan-boundary" }
}

override_resource {
  target = aws_iam_policy.service_boundary["backend"]
  values = { arn = "arn:aws:iam::111111111111:policy/tabp-dev-ci-service-backend-boundary" }
}

override_resource {
  target = aws_iam_policy.service_boundary["resource"]
  values = { arn = "arn:aws:iam::111111111111:policy/tabp-dev-ci-service-resource-boundary" }
}

override_resource {
  target = aws_iam_policy.service_boundary["unlock"]
  values = { arn = "arn:aws:iam::111111111111:policy/tabp-dev-ci-service-unlock-boundary" }
}

override_resource {
  target          = aws_iam_role_policy_attachment.service_manage[0]
  override_during = plan
  values          = { id = "tabp-dev-ci-apply-identity-20261214000000000000000001" }
}

variables {
  name_prefix                  = "tabp-dev"
  env                          = "dev"
  image_registry_repositories  = ["app"]
  github                       = { owner = "octo-org", owner_id = "123456", repository = "octo-repo", repository_id = "456789" }
  state_bucket_arn             = "arn:aws:s3:::tabp-dev-tfstate-111111111111-ap-northeast-1-an"
  state_key_arn                = "arn:aws:kms:ap-northeast-1:111111111111:key/1234abcd-12ab-34cd-56ef-1234567890ab"
  output_key_arn               = "arn:aws:kms:ap-northeast-1:111111111111:key/5678abcd-12ab-34cd-56ef-1234567890ab"
  plan_output_bucket_arn       = "arn:aws:s3:::tabp-dev-tfplan-111111111111-ap-northeast-1-an"
  apply_output_bucket_arn      = "arn:aws:s3:::tabp-dev-tfapply-111111111111-ap-northeast-1-an"
  bootstrap_read_role          = null
  bootstrap_member_account_ids = {}
  break_glass_arns             = ["arn:aws:iam::111111111111:role/break-glass/tabp-break-glass"]
  management_account_id        = "222222222222"
  log_archive_account_id       = "333333333333"

  service_key_conditions = {
    StringEquals = { "kms:KeySpec" = "SYMMETRIC_DEFAULT", "kms:KeyUsage" = "ENCRYPT_DECRYPT", "kms:KeyOrigin" = "AWS_KMS" }
    Bool         = { "kms:MultiRegion" = "false" }
  }
  provision_service     = true
  service               = { github = { owner = "acme", owner_id = "182787471", repository = "service", repository_id = "1494671082" }, bucket_names = { state = "tabp-svc-dev-tfstate-111111111111-ap-northeast-1-an", plan = "tabp-svc-dev-tfplan-111111111111-ap-northeast-1-an", apply = "tabp-svc-dev-tfapply-111111111111-ap-northeast-1-an" }, key_alias_names = { state = "alias/tabp-svc-dev-tfstate", output = "alias/tabp-svc-dev-tfoutput" }, contract_version = "2", state_keys = ["service/terraform.tfstate"], registry_project = "acmesvc" }
  service_state_key_arn = "arn:aws:kms:ap-northeast-1:111111111111:key/9999abcd-12ab-34cd-56ef-1234567890ab"
}

run "service_in_dev" {
  command = apply

  # 共有の読み取り policy の期待値は、Bucket・role・parameter の名前から独立に組む。
  assert {
    condition = jsondecode(aws_iam_policy.service_read[0].policy).Statement == [
      { Sid = "ReadServiceBuckets", Effect = "Allow", Action = concat(["s3:ListBucket"], [
        "s3:GetAccelerateConfiguration", "s3:GetBucketAcl", "s3:GetBucketCORS", "s3:GetBucketLogging", "s3:GetBucketObjectLockConfiguration",
        "s3:GetBucketOwnershipControls", "s3:GetBucketPolicy", "s3:GetBucketPublicAccessBlock", "s3:GetBucketRequestPayment", "s3:GetBucketTagging",
        "s3:GetBucketVersioning", "s3:GetBucketWebsite", "s3:GetEncryptionConfiguration", "s3:GetLifecycleConfiguration", "s3:GetReplicationConfiguration",
        "s3:ListTagsForResource",
      ]), Resource = [for n in ["tfstate", "tfplan", "tfapply"] : "arn:aws:s3:::tabp-svc-dev-${n}-111111111111-ap-northeast-1-an"] },
      { Sid = "ReadServiceRoles", Effect = "Allow", Action = ["iam:GetRole", "iam:GetRolePolicy", "iam:ListAttachedRolePolicies", "iam:ListRolePolicies", "iam:ListRoleTags"], Resource = [for r in ["plan", "backend", "resource", "unlock"] : "arn:aws:iam::111111111111:role/tabp-dev-ci-service-${r}"] },
      { Sid = "ReadServiceContract", Effect = "Allow", Action = ["ssm:GetParameter", "ssm:ListTagsForResource"], Resource = "arn:aws:ssm:ap-northeast-1:111111111111:parameter/tabp/deployment-identity/service-contract" },
      { Sid = "DescribeServiceContract", Effect = "Allow", Action = "ssm:DescribeParameters", Resource = "*", Condition = { StringEquals = { "aws:RequestedRegion" = "ap-northeast-1" } } },
    ]
    error_message = "dev の払い出しの読み取りの policy が、固定した4つの文と一致しません。"
  }

  # 払い出し用の管理文に boundary の解除を含めない。
  assert {
    condition = jsondecode(aws_iam_policy.service_manage[0].policy).Statement == [
      { Sid = "CreateServiceBuckets", Effect = "Allow", Action = "s3:CreateBucket", Resource = [for n in ["tfstate", "tfplan", "tfapply"] : "arn:aws:s3:::tabp-svc-dev-${n}-111111111111-ap-northeast-1-an"] },
      {
        Sid    = "ConfigureServiceBuckets"
        Effect = "Allow"
        Action = [
          "s3:DeleteBucketPolicy", "s3:PutBucketOwnershipControls", "s3:PutBucketPolicy", "s3:PutBucketPublicAccessBlock", "s3:PutBucketVersioning",
          "s3:PutEncryptionConfiguration", "s3:PutLifecycleConfiguration",
        ]
        Resource = [for n in ["tfstate", "tfplan", "tfapply"] : "arn:aws:s3:::tabp-svc-dev-${n}-111111111111-ap-northeast-1-an"]
      },
      {
        Sid      = "CreateServiceKeys"
        Effect   = "Allow"
        Action   = "kms:CreateKey"
        Resource = "*"
        Condition = {
          StringEquals         = { "aws:RequestedRegion" = "ap-northeast-1", "kms:KeySpec" = "SYMMETRIC_DEFAULT", "kms:KeyUsage" = "ENCRYPT_DECRYPT" }
          StringEqualsIfExists = { "kms:KeyOrigin" = "AWS_KMS" }
          BoolIfExists         = { "kms:MultiRegion" = "false" }
        }
      },
      { Sid = "CreateServiceKeyAliases", Effect = "Allow", Action = "kms:CreateAlias", Resource = [for n in ["tfstate", "tfoutput"] : "arn:aws:kms:ap-northeast-1:111111111111:alias/tabp-svc-dev-${n}"] },
      {
        Sid       = "CreateServicePlanRole"
        Effect    = "Allow"
        Action    = ["iam:CreateRole", "iam:PutRolePermissionsBoundary"]
        Resource  = "arn:aws:iam::111111111111:role/tabp-dev-ci-service-plan"
        Condition = { StringEquals = { "iam:PermissionsBoundary" = "arn:aws:iam::111111111111:policy/tabp-dev-ci-service-plan-boundary" } }
      },
      {
        Sid       = "CreateServiceBackendRole"
        Effect    = "Allow"
        Action    = ["iam:CreateRole", "iam:PutRolePermissionsBoundary"]
        Resource  = "arn:aws:iam::111111111111:role/tabp-dev-ci-service-backend"
        Condition = { StringEquals = { "iam:PermissionsBoundary" = "arn:aws:iam::111111111111:policy/tabp-dev-ci-service-backend-boundary" } }
      },
      {
        Sid       = "CreateServiceResourceRole"
        Effect    = "Allow"
        Action    = ["iam:CreateRole", "iam:PutRolePermissionsBoundary"]
        Resource  = "arn:aws:iam::111111111111:role/tabp-dev-ci-service-resource"
        Condition = { StringEquals = { "iam:PermissionsBoundary" = "arn:aws:iam::111111111111:policy/tabp-dev-ci-service-resource-boundary" } }
      },
      {
        Sid       = "CreateServiceUnlockRole"
        Effect    = "Allow"
        Action    = ["iam:CreateRole", "iam:PutRolePermissionsBoundary"]
        Resource  = "arn:aws:iam::111111111111:role/tabp-dev-ci-service-unlock"
        Condition = { StringEquals = { "iam:PermissionsBoundary" = "arn:aws:iam::111111111111:policy/tabp-dev-ci-service-unlock-boundary" } }
      },
      {
        Sid      = "ManageServiceRoles"
        Effect   = "Allow"
        Action   = ["iam:DeleteRole", "iam:DeleteRolePolicy", "iam:ListInstanceProfilesForRole", "iam:PutRolePolicy", "iam:UpdateAssumeRolePolicy", "iam:UpdateRole", "iam:UpdateRoleDescription"]
        Resource = [for r in ["plan", "backend", "resource", "unlock"] : "arn:aws:iam::111111111111:role/tabp-dev-ci-service-${r}"]
      },
      { Sid = "WriteServiceContract", Effect = "Allow", Action = "ssm:PutParameter", Resource = "arn:aws:ssm:ap-northeast-1:111111111111:parameter/tabp/deployment-identity/service-contract" },
    ]
    error_message = "dev の apply-identity の manage の policy の払い出しの文が、固定した10の文と一致しません。"
  }

  # 迂回の負例: 各 role の inline policy と、実際に付く managed policy のすべての Allow のうち、Resource が払い出しの Bucket・object
  # （S3 は Bucket の部分と、object の代表の key の両方で照らす）・role・parameter・alias の具体的な ARN に IAM の wildcard（`*` と `?` のほかは字義どおり）として当たる文を、role・policy・Sid の組で固定する。
  # 払い出しの文が別の role や policy に写されても、別の Sid で同じ対象を許しても落ちる。Resource が "*" の文は下の別の検査が見る。
  assert {
    condition = sort(flatten([for r, a in aws_iam_role_policy_attachments_exclusive.this : [for d in concat([{ name = "inline", doc = r == "apply_identity" ? aws_iam_role_policy.apply_identity.policy : aws_iam_role_policy.this[r].policy }], [for p in flatten([[aws_iam_policy.manage], [aws_iam_policy.workload], [aws_iam_policy.workload_read], [aws_iam_policy.workload_2], [aws_iam_policy.workload_read_2], [aws_iam_policy.workload_3], aws_iam_policy.image_registry, aws_iam_policy.image_registry_read, values(aws_iam_policy.image_registry_roles), aws_iam_policy.manage_2, aws_iam_policy.boundary_read, aws_iam_policy.service_read, aws_iam_policy.service_manage]) : { name = p.name, doc = p.policy } if contains([for arn in a.policy_arns : regex("[^/]+$", arn)], p.name)]) : [for st in jsondecode(d.doc).Statement : "${r}|${d.name}|${lookup(st, "Sid", "(Sid なし)")}" if st.Effect == "Allow" && anytrue([for pat in [for x in flatten([try(st.Resource, [])]) : x if x != "*"] : startswith(pat, "arn:aws:s3:::") ? (anytrue([for t in [for n in ["tfstate", "tfplan", "tfapply"] : "arn:aws:s3:::tabp-svc-dev-${n}-111111111111-ap-northeast-1-an"] : can(regex(format("^%s$", join("", [for c in split("", regex("^[^/]*", pat)) : c == "*" ? ".*" : (c == "?" ? "." : (contains([".", "+", "(", ")", "[", "]", "{", "}", "^", "$", "|", "\\"], c) ? "\\${c}" : c))])), t))]) || anytrue([for t in flatten([for n in ["tfstate", "tfplan", "tfapply"] : [for k in ["x/terraform.tfstate", "x/terraform.tfstate.tflock", "apply/x", "pr/x"] : "arn:aws:s3:::tabp-svc-dev-${n}-111111111111-ap-northeast-1-an/${k}"]]) : can(regex(format("^%s$", join("", [for c in split("", pat) : c == "*" ? ".*" : (c == "?" ? "." : (contains([".", "+", "(", ")", "[", "]", "{", "}", "^", "$", "|", "\\"], c) ? "\\${c}" : c))])), t))])) : anytrue([for t in concat([for x in ["plan", "backend", "resource", "unlock"] : "arn:aws:iam::111111111111:role/tabp-dev-ci-service-${x}"], ["arn:aws:ssm:ap-northeast-1:111111111111:parameter/tabp/deployment-identity/service-contract"], [for n in ["tfstate", "tfoutput"] : "arn:aws:kms:ap-northeast-1:111111111111:alias/tabp-svc-dev-${n}"]) : can(regex(format("^%s$", join("", [for c in split("", pat) : c == "*" ? ".*" : (c == "?" ? "." : (contains([".", "+", "(", ")", "[", "]", "{", "}", "^", "$", "|", "\\"], c) ? "\\${c}" : c))])), t))])])]]])) == sort([
      "apply_identity|tabp-dev-ci-apply-identity-service|ConfigureServiceBuckets",
      "apply_identity|tabp-dev-ci-apply-identity-service|CreateServiceBuckets",
      "apply_identity|tabp-dev-ci-apply-identity-service|CreateServiceKeyAliases",
      "apply_identity|tabp-dev-ci-apply-identity-service|CreateServiceBackendRole",
      "apply_identity|tabp-dev-ci-apply-identity-service|CreateServiceResourceRole",
      "apply_identity|tabp-dev-ci-apply-identity-service|CreateServicePlanRole",
      "apply_identity|tabp-dev-ci-apply-identity-service|CreateServiceUnlockRole",
      "apply_identity|tabp-dev-ci-apply-identity-service|ManageServiceRoles",
      "apply_identity|tabp-dev-ci-apply-identity-service|WriteServiceContract",
      "apply_identity|tabp-dev-ci-service-read|ReadServiceBuckets",
      "apply_identity|tabp-dev-ci-service-read|ReadServiceContract",
      "apply_identity|tabp-dev-ci-service-read|ReadServiceRoles",
      "plan|tabp-dev-ci-service-read|ReadServiceBuckets",
      "plan|tabp-dev-ci-service-read|ReadServiceContract",
      "plan|tabp-dev-ci-service-read|ReadServiceRoles",
    ])
    error_message = "dev で、払い出しの構成物に当たる Allow の role・policy・Sid の組が、固定した一覧と一致しません。"
  }

  # plan と apply-identity の role で、Resource が "*" の Allow のうち、Action（IAM の wildcard を含む）が KMS か SSM に当たる文は、
  # 既存の alias の一覧（ListKeyAliases）と、払い出しの2つの文だけ（region の条件は上の完全一致が見る）。
  assert {
    condition = sort(flatten([for r, a in aws_iam_role_policy_attachments_exclusive.this : [for d in concat([{ name = "inline", doc = r == "apply_identity" ? aws_iam_role_policy.apply_identity.policy : aws_iam_role_policy.this[r].policy }], [for p in flatten([[aws_iam_policy.manage], [aws_iam_policy.workload], [aws_iam_policy.workload_read], [aws_iam_policy.workload_2], [aws_iam_policy.workload_read_2], [aws_iam_policy.workload_3], aws_iam_policy.image_registry, aws_iam_policy.image_registry_read, values(aws_iam_policy.image_registry_roles), aws_iam_policy.manage_2, aws_iam_policy.boundary_read, aws_iam_policy.service_read, aws_iam_policy.service_manage]) : { name = p.name, doc = p.policy } if contains([for arn in a.policy_arns : regex("[^/]+$", arn)], p.name)]) : [for st in jsondecode(d.doc).Statement : "${r}|${d.name}|${lookup(st, "Sid", "(Sid なし)")}" if st.Effect == "Allow" && flatten([st.Resource]) == ["*"] && anytrue([for x in flatten([st.Action]) : anytrue([for t in ["kms:createkey", "kms:putkeypolicy", "kms:createalias", "kms:decrypt", "ssm:describeparameters", "ssm:getparameter"] : can(regex(format("^%s$", join("", [for c in split("", lower(x)) : c == "*" ? ".*" : (c == "?" ? "." : (contains([".", "+", "(", ")", "[", "]", "{", "}", "^", "$", "|", "\\"], c) ? "\\${c}" : c))])), t))]) || startswith(lower(x), "kms:") || startswith(lower(x), "ssm:")])]] if contains(["plan", "apply_identity"], r)])) == sort([
      "apply_identity|inline|ListKeyAliases",
      "apply_identity|tabp-dev-ci-apply-identity-service|CreateServiceKeys",
      "apply_identity|tabp-dev-ci-service-read|DescribeServiceContract",
      "plan|inline|ListKeyAliases",
      "plan|tabp-dev-ci-service-read|DescribeServiceContract",
    ]) && alltrue([for d in [aws_iam_role_policy.apply_identity.policy, aws_iam_role_policy.this["plan"].policy] : [for st in [for x in jsondecode(d).Statement : x if contains(keys(x), "Sid")] : st.Action if st.Sid == "ListKeyAliases"] == ["kms:ListAliases"]])
    error_message = "dev の plan か apply-identity の role で、Resource が \"*\" の KMS か SSM の Allow が、alias の一覧と払い出しの2つの文のほかにあります。"
  }

  # plan と apply-identity の鍵を名指す Allow は、文の所在と内容を固定する。払い出す鍵の管理と読み取りは鍵の Key Policy が許す（state-backend/ADR-0002 決定7）。
  assert {
    condition = sort(flatten([for r, a in aws_iam_role_policy_attachments_exclusive.this : [for d in concat([{ name = "inline", doc = r == "apply_identity" ? aws_iam_role_policy.apply_identity.policy : aws_iam_role_policy.this[r].policy }], [for p in flatten([[aws_iam_policy.manage], [aws_iam_policy.workload], [aws_iam_policy.workload_read], [aws_iam_policy.workload_2], [aws_iam_policy.workload_read_2], [aws_iam_policy.workload_3], aws_iam_policy.image_registry, aws_iam_policy.image_registry_read, values(aws_iam_policy.image_registry_roles), aws_iam_policy.manage_2, aws_iam_policy.boundary_read, aws_iam_policy.service_read, aws_iam_policy.service_manage]) : { name = p.name, doc = p.policy } if contains([for arn in a.policy_arns : regex("[^/]+$", arn)], p.name)]) : [for st in jsondecode(d.doc).Statement : "${r}|${d.name}|${lookup(st, "Sid", "(Sid なし)")}" if st.Effect == "Allow" && anytrue([for x in flatten([st.Action]) : startswith(lower(x), "kms:")]) && flatten([st.Resource]) != ["*"]]] if contains(["plan", "apply_identity"], r)])) == sort([
      "apply_identity|inline|ReadOutputKey",
      "apply_identity|inline|ReadStateKey",
      "apply_identity|tabp-dev-ci-apply-identity-service|CreateServiceKeyAliases",
      "apply_identity|tabp-dev-ci-apply-identity-manage|DescribeOpsLedgerKey",
      "apply_identity|tabp-dev-ci-apply-identity-manage|ManageOutputKey",
      "apply_identity|tabp-dev-ci-apply-identity-manage|ManageStateKey",
      "plan|inline|ReadOutputKey",
      "plan|inline|ReadStateKey",
      "plan|tabp-dev-ci-apply-workload-read|ReadWorkloadKeys",
      "plan|tabp-dev-ci-apply-workload-read-2|DescribeLogArchiveKeys",
    ])
    error_message = "dev で、鍵を名指す Allow の role・policy・Sid の組が、固定した一覧と一致しません。"
  }

  assert {
    condition = [
      [for st in [for x in jsondecode(aws_iam_policy.manage.policy).Statement : x if contains(keys(x), "Sid")] : [st.Action, st.Resource] if contains(["ManageStateKey", "ManageOutputKey"], st.Sid)],
      [for st in [for x in jsondecode(aws_iam_role_policy.this["plan"].policy).Statement : x if contains(keys(x), "Sid")] : [st.Action, st.Resource] if contains(["ReadStateKey", "ReadOutputKey"], st.Sid)],
      [for st in [for x in jsondecode(aws_iam_role_policy.apply_identity.policy).Statement : x if contains(keys(x), "Sid")] : [st.Action, st.Resource] if contains(["ReadStateKey", "ReadOutputKey"], st.Sid)],
      one([for st in [for x in jsondecode(aws_iam_policy.workload_read.policy).Statement : x if contains(keys(x), "Sid")] : [st.Action, st.Resource, st.Condition] if st.Sid == "ReadWorkloadKeys"]),
      one([for st in [for x in jsondecode(aws_iam_policy.workload_read_2.policy).Statement : x if contains(keys(x), "Sid")] : [st.Action, st.Resource] if st.Sid == "DescribeLogArchiveKeys"]),
      ] == [
      [[["kms:EnableKeyRotation", "kms:PutKeyPolicy"], "arn:aws:kms:ap-northeast-1:111111111111:key/1234abcd-12ab-34cd-56ef-1234567890ab"], [["kms:EnableKeyRotation", "kms:PutKeyPolicy"], "arn:aws:kms:ap-northeast-1:111111111111:key/5678abcd-12ab-34cd-56ef-1234567890ab"]],
      [[["kms:DescribeKey", "kms:GetKeyPolicy", "kms:GetKeyRotationStatus", "kms:ListResourceTags"], "arn:aws:kms:ap-northeast-1:111111111111:key/1234abcd-12ab-34cd-56ef-1234567890ab"], [["kms:DescribeKey", "kms:GetKeyPolicy", "kms:GetKeyRotationStatus", "kms:ListResourceTags"], "arn:aws:kms:ap-northeast-1:111111111111:key/5678abcd-12ab-34cd-56ef-1234567890ab"]],
      [[["kms:DescribeKey", "kms:GetKeyPolicy", "kms:GetKeyRotationStatus", "kms:ListResourceTags"], "arn:aws:kms:ap-northeast-1:111111111111:key/1234abcd-12ab-34cd-56ef-1234567890ab"], [["kms:DescribeKey", "kms:GetKeyPolicy", "kms:GetKeyRotationStatus", "kms:ListResourceTags"], "arn:aws:kms:ap-northeast-1:111111111111:key/5678abcd-12ab-34cd-56ef-1234567890ab"]],
      [["kms:DescribeKey", "kms:GetKeyPolicy", "kms:GetKeyRotationStatus", "kms:ListResourceTags"], ["arn:aws:kms:ap-northeast-1:111111111111:key/*", "arn:aws:kms:us-east-1:111111111111:key/*"], var.service_key_conditions],
      ["kms:DescribeKey", "arn:aws:kms:ap-northeast-1:333333333333:key/*"],
    ]
    error_message = "dev の、この変更の前から在る鍵の文（state の鍵と出力の鍵の管理と、plan と apply-identity の読み取り、workload の鍵の読み取り、log-archive の鍵の参照）の中身が変わっています。"
  }

  # 走査の候補の policy が、各 role に実際に付く managed policy をすべて覆う（候補に無い policy が黙って走査から落ちない）。
  assert {
    condition     = alltrue([for r, a in aws_iam_role_policy_attachments_exclusive.this : toset([for arn in a.policy_arns : regex("[^/]+$", arn)]) == toset([for p in flatten([[aws_iam_policy.manage], [aws_iam_policy.workload], [aws_iam_policy.workload_read], [aws_iam_policy.workload_2], [aws_iam_policy.workload_read_2], [aws_iam_policy.workload_3], aws_iam_policy.image_registry, aws_iam_policy.image_registry_read, values(aws_iam_policy.image_registry_roles), aws_iam_policy.manage_2, aws_iam_policy.boundary_read, aws_iam_policy.service_read, aws_iam_policy.service_manage]) : p.name if contains([for arn in a.policy_arns : regex("[^/]+$", arn)], p.name)])])
    error_message = "dev で、role に付く managed policy のどれかが、払い出しの検査の走査の候補にありません。"
  }

  # 本リポジトリの apply の role（workload）は、払い出しの構成物を名指す Allow を持たない（repository-wide/ADR-0604 決定16）。
  # role と boundary の名前は決定5 の Deny の pattern（`<project>-<env>-ci-*`）に入る。
  assert {
    condition     = alltrue([for d in concat([aws_iam_role_policy.this["apply"].policy], [for p in [aws_iam_policy.workload, aws_iam_policy.workload_2, aws_iam_policy.workload_3, aws_iam_policy.workload_read, aws_iam_policy.workload_read_2] : p.policy]) : alltrue([for st in jsondecode(d).Statement : st.Effect != "Allow" || !strcontains(jsonencode(st), "tabp-svc-") && !strcontains(jsonencode(st), "service-contract")])]) && anytrue([for st in jsondecode(aws_iam_role_policy.this["apply"].policy).Statement : st.Effect == "Deny" && flatten([st.Action]) == ["*"] && contains(flatten([st.Resource]), "arn:aws:iam::111111111111:role/tabp-dev-ci-*")])
    error_message = "dev の apply の role が払い出しの構成物を名指すか、CI の名前の role の pattern（`role/tabp-dev-ci-*`）を拒む Deny がありません。"
  }

  # tabp-svc- を含む文を、3つの Bucket・object・契約の parameter を拒む1文に固定する。払い出しの鍵は作成時の Key Policy で守る。
  assert {
    condition = alltrue([for d in concat([aws_iam_role_policy.this["apply"].policy], [for p in values(aws_iam_policy.boundary) : p.policy]) :
      [for st in jsondecode(d).Statement : st if strcontains(jsonencode(st), "tabp-svc-")] == [{
        Effect = "Deny"
        Action = "*"
        Resource = concat(flatten([for k in ["tfstate", "tfplan", "tfapply"] : [
          "arn:aws:s3:::tabp-svc-dev-${k}-111111111111-ap-northeast-1-an",
          "arn:aws:s3:::tabp-svc-dev-${k}-111111111111-ap-northeast-1-an/*",
        ]]), ["arn:aws:ssm:ap-northeast-1:111111111111:parameter/tabp/deployment-identity/service-contract"])
      }]
    ])
    error_message = "dev の apply の role か usecase の boundary が、払い出しの構成物を、3つの Bucket とその object の Deny の1文のほかで名指しています。"
  }

  assert {
    condition = [
      [aws_iam_role_policy_attachment.service_read[0].role, aws_iam_role_policy_attachment.service_read[0].policy_arn],
      [aws_iam_role_policy_attachment.plan_service_read[0].role, aws_iam_role_policy_attachment.plan_service_read[0].policy_arn],
      contains(tolist(aws_iam_role_policy_attachments_exclusive.this["apply_identity"].policy_arns), "arn:aws:iam::111111111111:policy/tabp-dev-ci-service-read"),
      contains(tolist(aws_iam_role_policy_attachments_exclusive.this["plan"].policy_arns), "arn:aws:iam::111111111111:policy/tabp-dev-ci-service-read"),
      contains(tolist(aws_iam_role_policy_attachments_exclusive.this["apply"].policy_arns), "arn:aws:iam::111111111111:policy/tabp-dev-ci-service-read"),
    ] == [[aws_iam_role.apply_identity.name, aws_iam_policy.service_read[0].arn], [aws_iam_role.this["plan"].name, aws_iam_policy.service_read[0].arn], true, true, false]
    error_message = "払い出しの読み取りの policy が、plan と apply-identity の role だけに付いていません。"
  }
}

run "service_follows_region_and_partition" {
  command = plan

  variables {
    name_prefix                 = "acme-stg"
    env                         = "stg"
    image_registry_repositories = ["app"]
    provision_service           = true
    service                     = { github = { owner = "acme", owner_id = "182787471", repository = "service", repository_id = "1494671082" }, bucket_names = { state = "acme-svc-stg-tfstate-111111111111-us-gov-west-1-an", plan = "acme-svc-stg-tfplan-111111111111-us-gov-west-1-an", apply = "acme-svc-stg-tfapply-111111111111-us-gov-west-1-an" }, key_alias_names = { state = "alias/acme-svc-stg-tfstate", output = "alias/acme-svc-stg-tfoutput" }, contract_version = "2", state_keys = ["service/terraform.tfstate"], registry_project = "acmesvc" }
    service_state_key_arn       = "arn:aws:kms:ap-northeast-1:111111111111:key/1234abcd-12ab-34cd-56ef-1234567890ab"
    state_bucket_arn            = "arn:aws-us-gov:s3:::acme-stg-tfstate-111111111111-us-gov-west-1-an"
    state_key_arn               = "arn:aws-us-gov:kms:us-gov-west-1:111111111111:key/1234abcd-12ab-34cd-56ef-1234567890ab"
    output_key_arn              = "arn:aws-us-gov:kms:us-gov-west-1:111111111111:key/5678abcd-12ab-34cd-56ef-1234567890ab"
    plan_output_bucket_arn      = "arn:aws-us-gov:s3:::acme-stg-tfplan-111111111111-us-gov-west-1-an"
    apply_output_bucket_arn     = "arn:aws-us-gov:s3:::acme-stg-tfapply-111111111111-us-gov-west-1-an"
    break_glass_arns            = ["arn:aws-us-gov:iam::111111111111:role/break-glass/acme-break-glass"]
  }

  override_data {
    target = data.aws_region.current
    values = { region = "us-gov-west-1" }
  }
  override_data {
    target = data.aws_partition.current
    values = { partition = "aws-us-gov" }
  }

  assert {
    condition = [
      one([for s in [for x in jsondecode(aws_iam_policy.service_read[0].policy).Statement : x if contains(keys(x), "Sid")] : s.Resource if s.Sid == "ReadServiceBuckets"]),
      one([for s in [for x in jsondecode(aws_iam_policy.service_read[0].policy).Statement : x if contains(keys(x), "Sid")] : s.Resource if s.Sid == "ReadServiceContract"]),
      one([for s in [for x in jsondecode(aws_iam_policy.service_manage[0].policy).Statement : x if contains(keys(x), "Sid")] : s.Resource if s.Sid == "CreateServiceKeyAliases"]),
      one([for s in [for x in jsondecode(aws_iam_policy.service_manage[0].policy).Statement : x if contains(keys(x), "Sid")] : s.Condition if s.Sid == "CreateServiceResourceRole"]),
      one([for s in [for x in jsondecode(aws_iam_policy.service_manage[0].policy).Statement : x if contains(keys(x), "Sid")] : s.Condition.StringEquals["aws:RequestedRegion"] if s.Sid == "CreateServiceKeys"]),
      one([for s in [for x in jsondecode(aws_iam_policy.service_read[0].policy).Statement : x if contains(keys(x), "Sid")] : s.Condition if s.Sid == "DescribeServiceContract"]),
      ] == [
      [for n in ["tfstate", "tfplan", "tfapply"] : "arn:aws-us-gov:s3:::acme-svc-stg-${n}-111111111111-us-gov-west-1-an"],
      "arn:aws-us-gov:ssm:us-gov-west-1:111111111111:parameter/acme/deployment-identity/service-contract",
      [for n in ["tfstate", "tfoutput"] : "arn:aws-us-gov:kms:us-gov-west-1:111111111111:alias/acme-svc-stg-${n}"],
      { StringEquals = { "iam:PermissionsBoundary" = "arn:aws-us-gov:iam::111111111111:policy/acme-stg-ci-service-resource-boundary" } },
      "us-gov-west-1",
      { StringEquals = { "aws:RequestedRegion" = "us-gov-west-1" } },
    ]
    error_message = "払い出しの ARN が、project・env・region・partition に追随していません。"
  }

  assert {
    condition = jsondecode(aws_iam_policy.service_read[0].policy).Statement == [
      { Sid = "ReadServiceBuckets", Effect = "Allow", Action = concat(["s3:ListBucket"], [
        "s3:GetAccelerateConfiguration", "s3:GetBucketAcl", "s3:GetBucketCORS", "s3:GetBucketLogging", "s3:GetBucketObjectLockConfiguration",
        "s3:GetBucketOwnershipControls", "s3:GetBucketPolicy", "s3:GetBucketPublicAccessBlock", "s3:GetBucketRequestPayment", "s3:GetBucketTagging",
        "s3:GetBucketVersioning", "s3:GetBucketWebsite", "s3:GetEncryptionConfiguration", "s3:GetLifecycleConfiguration", "s3:GetReplicationConfiguration",
        "s3:ListTagsForResource",
      ]), Resource = [for n in ["tfstate", "tfplan", "tfapply"] : "arn:aws-us-gov:s3:::acme-svc-stg-${n}-111111111111-us-gov-west-1-an"] },
      { Sid = "ReadServiceRoles", Effect = "Allow", Action = ["iam:GetRole", "iam:GetRolePolicy", "iam:ListAttachedRolePolicies", "iam:ListRolePolicies", "iam:ListRoleTags"], Resource = [for r in ["plan", "backend", "resource", "unlock"] : "arn:aws-us-gov:iam::111111111111:role/acme-stg-ci-service-${r}"] },
      { Sid = "ReadServiceContract", Effect = "Allow", Action = ["ssm:GetParameter", "ssm:ListTagsForResource"], Resource = "arn:aws-us-gov:ssm:us-gov-west-1:111111111111:parameter/acme/deployment-identity/service-contract" },
      { Sid = "DescribeServiceContract", Effect = "Allow", Action = "ssm:DescribeParameters", Resource = "*", Condition = { StringEquals = { "aws:RequestedRegion" = "us-gov-west-1" } } },
      ] && jsondecode(aws_iam_policy.service_manage[0].policy).Statement == [
      { Sid = "CreateServiceBuckets", Effect = "Allow", Action = "s3:CreateBucket", Resource = [for n in ["tfstate", "tfplan", "tfapply"] : "arn:aws-us-gov:s3:::acme-svc-stg-${n}-111111111111-us-gov-west-1-an"] },
      {
        Sid      = "ConfigureServiceBuckets"
        Effect   = "Allow"
        Action   = ["s3:DeleteBucketPolicy", "s3:PutBucketOwnershipControls", "s3:PutBucketPolicy", "s3:PutBucketPublicAccessBlock", "s3:PutBucketVersioning", "s3:PutEncryptionConfiguration", "s3:PutLifecycleConfiguration"]
        Resource = [for n in ["tfstate", "tfplan", "tfapply"] : "arn:aws-us-gov:s3:::acme-svc-stg-${n}-111111111111-us-gov-west-1-an"]
      },
      {
        Sid      = "CreateServiceKeys"
        Effect   = "Allow"
        Action   = "kms:CreateKey"
        Resource = "*"
        Condition = {
          StringEquals         = { "aws:RequestedRegion" = "us-gov-west-1", "kms:KeySpec" = "SYMMETRIC_DEFAULT", "kms:KeyUsage" = "ENCRYPT_DECRYPT" }
          StringEqualsIfExists = { "kms:KeyOrigin" = "AWS_KMS" }
          BoolIfExists         = { "kms:MultiRegion" = "false" }
        }
      },
      { Sid = "CreateServiceKeyAliases", Effect = "Allow", Action = "kms:CreateAlias", Resource = [for n in ["tfstate", "tfoutput"] : "arn:aws-us-gov:kms:us-gov-west-1:111111111111:alias/acme-svc-stg-${n}"] },
      {
        Sid       = "CreateServicePlanRole"
        Effect    = "Allow"
        Action    = ["iam:CreateRole", "iam:PutRolePermissionsBoundary"]
        Resource  = "arn:aws-us-gov:iam::111111111111:role/acme-stg-ci-service-plan"
        Condition = { StringEquals = { "iam:PermissionsBoundary" = "arn:aws-us-gov:iam::111111111111:policy/acme-stg-ci-service-plan-boundary" } }
      },
      {
        Sid       = "CreateServiceBackendRole"
        Effect    = "Allow"
        Action    = ["iam:CreateRole", "iam:PutRolePermissionsBoundary"]
        Resource  = "arn:aws-us-gov:iam::111111111111:role/acme-stg-ci-service-backend"
        Condition = { StringEquals = { "iam:PermissionsBoundary" = "arn:aws-us-gov:iam::111111111111:policy/acme-stg-ci-service-backend-boundary" } }
      },
      {
        Sid       = "CreateServiceResourceRole"
        Effect    = "Allow"
        Action    = ["iam:CreateRole", "iam:PutRolePermissionsBoundary"]
        Resource  = "arn:aws-us-gov:iam::111111111111:role/acme-stg-ci-service-resource"
        Condition = { StringEquals = { "iam:PermissionsBoundary" = "arn:aws-us-gov:iam::111111111111:policy/acme-stg-ci-service-resource-boundary" } }
      },
      {
        Sid       = "CreateServiceUnlockRole"
        Effect    = "Allow"
        Action    = ["iam:CreateRole", "iam:PutRolePermissionsBoundary"]
        Resource  = "arn:aws-us-gov:iam::111111111111:role/acme-stg-ci-service-unlock"
        Condition = { StringEquals = { "iam:PermissionsBoundary" = "arn:aws-us-gov:iam::111111111111:policy/acme-stg-ci-service-unlock-boundary" } }
      },
      {
        Sid      = "ManageServiceRoles"
        Effect   = "Allow"
        Action   = ["iam:DeleteRole", "iam:DeleteRolePolicy", "iam:ListInstanceProfilesForRole", "iam:PutRolePolicy", "iam:UpdateAssumeRolePolicy", "iam:UpdateRole", "iam:UpdateRoleDescription"]
        Resource = [for r in ["plan", "backend", "resource", "unlock"] : "arn:aws-us-gov:iam::111111111111:role/acme-stg-ci-service-${r}"]
      },
      { Sid = "WriteServiceContract", Effect = "Allow", Action = "ssm:PutParameter", Resource = "arn:aws-us-gov:ssm:us-gov-west-1:111111111111:parameter/acme/deployment-identity/service-contract" },
    ]
    error_message = "stg の払い出しの読み取りの4文か、払い出しの管理の policy の10文が、固定した文と一致しません。"
  }

  assert {
    condition     = alltrue([for st in jsondecode(aws_iam_policy.manage.policy).Statement : !strcontains(jsonencode(st), "-svc-") && !strcontains(try(st.Sid, "") == "AttachPlanReadPolicy" ? jsonencode(merge(st, { Condition = merge(st.Condition, { ArnEquals = merge(st.Condition.ArnEquals, { "iam:PolicyARN" = [for a in st.Condition.ArnEquals["iam:PolicyARN"] : a if a != "arn:${data.aws_partition.current.partition}:iam::${data.aws_caller_identity.current.account_id}:policy/${var.name_prefix}-ci-service-read"] }) }) })) : jsonencode(st), "-ci-service-") && !strcontains(jsonencode(st), "service-contract") if !contains(["CreateServiceBuckets", "ConfigureServiceBuckets", "CreateServiceKeys", "CreateServiceKeyAliases", "CreateServicePlanRole", "CreateServiceBackendRole", "CreateServiceResourceRole", "CreateServiceUnlockRole", "ManageServiceRoles", "WriteServiceContract"], lookup(st, "Sid", "(Sid なし)"))])
    error_message = "manage の policy の払い出しの文の外の文が、払い出しの構成物を名指しています（plan の role への付与の条件が名指す service-read の policy だけを除く）。"
  }
}

run "service_in_prd" {
  command = plan

  variables {
    name_prefix                 = "tabp-prd"
    env                         = "prd"
    image_registry_repositories = ["app"]
    provision_service           = true
    service                     = { github = { owner = "acme", owner_id = "182787471", repository = "service", repository_id = "1494671082" }, bucket_names = { state = "tabp-svc-prd-tfstate-111111111111-ap-northeast-1-an", plan = "tabp-svc-prd-tfplan-111111111111-ap-northeast-1-an", apply = "tabp-svc-prd-tfapply-111111111111-ap-northeast-1-an" }, key_alias_names = { state = "alias/tabp-svc-prd-tfstate", output = "alias/tabp-svc-prd-tfoutput" }, contract_version = "2", state_keys = ["service/terraform.tfstate"], registry_project = "acmesvc" }
    service_state_key_arn       = "arn:aws:kms:ap-northeast-1:111111111111:key/1234abcd-12ab-34cd-56ef-1234567890ab"
    state_bucket_arn            = "arn:aws:s3:::tabp-prd-tfstate-111111111111-ap-northeast-1-an"
    plan_output_bucket_arn      = "arn:aws:s3:::tabp-prd-tfplan-111111111111-ap-northeast-1-an"
    apply_output_bucket_arn     = "arn:aws:s3:::tabp-prd-tfapply-111111111111-ap-northeast-1-an"
  }

  assert {
    condition = jsondecode(aws_iam_policy.service_read[0].policy).Statement == [
      { Sid = "ReadServiceBuckets", Effect = "Allow", Action = concat(["s3:ListBucket"], [
        "s3:GetAccelerateConfiguration", "s3:GetBucketAcl", "s3:GetBucketCORS", "s3:GetBucketLogging", "s3:GetBucketObjectLockConfiguration",
        "s3:GetBucketOwnershipControls", "s3:GetBucketPolicy", "s3:GetBucketPublicAccessBlock", "s3:GetBucketRequestPayment", "s3:GetBucketTagging",
        "s3:GetBucketVersioning", "s3:GetBucketWebsite", "s3:GetEncryptionConfiguration", "s3:GetLifecycleConfiguration", "s3:GetReplicationConfiguration",
        "s3:ListTagsForResource",
      ]), Resource = [for n in ["tfstate", "tfplan", "tfapply"] : "arn:aws:s3:::tabp-svc-prd-${n}-111111111111-ap-northeast-1-an"] },
      { Sid = "ReadServiceRoles", Effect = "Allow", Action = ["iam:GetRole", "iam:GetRolePolicy", "iam:ListAttachedRolePolicies", "iam:ListRolePolicies", "iam:ListRoleTags"], Resource = [for r in ["plan", "backend", "resource", "unlock"] : "arn:aws:iam::111111111111:role/tabp-prd-ci-service-${r}"] },
      { Sid = "ReadServiceContract", Effect = "Allow", Action = ["ssm:GetParameter", "ssm:ListTagsForResource"], Resource = "arn:aws:ssm:ap-northeast-1:111111111111:parameter/tabp/deployment-identity/service-contract" },
      { Sid = "DescribeServiceContract", Effect = "Allow", Action = "ssm:DescribeParameters", Resource = "*", Condition = { StringEquals = { "aws:RequestedRegion" = "ap-northeast-1" } } },
      ] && jsondecode(aws_iam_policy.service_manage[0].policy).Statement == [
      { Sid = "CreateServiceBuckets", Effect = "Allow", Action = "s3:CreateBucket", Resource = [for n in ["tfstate", "tfplan", "tfapply"] : "arn:aws:s3:::tabp-svc-prd-${n}-111111111111-ap-northeast-1-an"] },
      {
        Sid      = "ConfigureServiceBuckets"
        Effect   = "Allow"
        Action   = ["s3:DeleteBucketPolicy", "s3:PutBucketOwnershipControls", "s3:PutBucketPolicy", "s3:PutBucketPublicAccessBlock", "s3:PutBucketVersioning", "s3:PutEncryptionConfiguration", "s3:PutLifecycleConfiguration"]
        Resource = [for n in ["tfstate", "tfplan", "tfapply"] : "arn:aws:s3:::tabp-svc-prd-${n}-111111111111-ap-northeast-1-an"]
      },
      {
        Sid      = "CreateServiceKeys"
        Effect   = "Allow"
        Action   = "kms:CreateKey"
        Resource = "*"
        Condition = {
          StringEquals         = { "aws:RequestedRegion" = "ap-northeast-1", "kms:KeySpec" = "SYMMETRIC_DEFAULT", "kms:KeyUsage" = "ENCRYPT_DECRYPT" }
          StringEqualsIfExists = { "kms:KeyOrigin" = "AWS_KMS" }
          BoolIfExists         = { "kms:MultiRegion" = "false" }
        }
      },
      { Sid = "CreateServiceKeyAliases", Effect = "Allow", Action = "kms:CreateAlias", Resource = [for n in ["tfstate", "tfoutput"] : "arn:aws:kms:ap-northeast-1:111111111111:alias/tabp-svc-prd-${n}"] },
      {
        Sid       = "CreateServicePlanRole"
        Effect    = "Allow"
        Action    = ["iam:CreateRole", "iam:PutRolePermissionsBoundary"]
        Resource  = "arn:aws:iam::111111111111:role/tabp-prd-ci-service-plan"
        Condition = { StringEquals = { "iam:PermissionsBoundary" = "arn:aws:iam::111111111111:policy/tabp-prd-ci-service-plan-boundary" } }
      },
      {
        Sid       = "CreateServiceBackendRole"
        Effect    = "Allow"
        Action    = ["iam:CreateRole", "iam:PutRolePermissionsBoundary"]
        Resource  = "arn:aws:iam::111111111111:role/tabp-prd-ci-service-backend"
        Condition = { StringEquals = { "iam:PermissionsBoundary" = "arn:aws:iam::111111111111:policy/tabp-prd-ci-service-backend-boundary" } }
      },
      {
        Sid       = "CreateServiceResourceRole"
        Effect    = "Allow"
        Action    = ["iam:CreateRole", "iam:PutRolePermissionsBoundary"]
        Resource  = "arn:aws:iam::111111111111:role/tabp-prd-ci-service-resource"
        Condition = { StringEquals = { "iam:PermissionsBoundary" = "arn:aws:iam::111111111111:policy/tabp-prd-ci-service-resource-boundary" } }
      },
      {
        Sid       = "CreateServiceUnlockRole"
        Effect    = "Allow"
        Action    = ["iam:CreateRole", "iam:PutRolePermissionsBoundary"]
        Resource  = "arn:aws:iam::111111111111:role/tabp-prd-ci-service-unlock"
        Condition = { StringEquals = { "iam:PermissionsBoundary" = "arn:aws:iam::111111111111:policy/tabp-prd-ci-service-unlock-boundary" } }
      },
      {
        Sid      = "ManageServiceRoles"
        Effect   = "Allow"
        Action   = ["iam:DeleteRole", "iam:DeleteRolePolicy", "iam:ListInstanceProfilesForRole", "iam:PutRolePolicy", "iam:UpdateAssumeRolePolicy", "iam:UpdateRole", "iam:UpdateRoleDescription"]
        Resource = [for r in ["plan", "backend", "resource", "unlock"] : "arn:aws:iam::111111111111:role/tabp-prd-ci-service-${r}"]
      },
      { Sid = "WriteServiceContract", Effect = "Allow", Action = "ssm:PutParameter", Resource = "arn:aws:ssm:ap-northeast-1:111111111111:parameter/tabp/deployment-identity/service-contract" },
    ]
    error_message = "prd の払い出しの読み取りの4文か、払い出しの管理の policy の10文が、固定した文と一致しません。"
  }

  assert {
    condition     = alltrue([for st in jsondecode(aws_iam_policy.manage.policy).Statement : !strcontains(jsonencode(st), "-svc-") && !strcontains(try(st.Sid, "") == "AttachPlanReadPolicy" ? jsonencode(merge(st, { Condition = merge(st.Condition, { ArnEquals = merge(st.Condition.ArnEquals, { "iam:PolicyARN" = [for a in st.Condition.ArnEquals["iam:PolicyARN"] : a if a != "arn:${data.aws_partition.current.partition}:iam::${data.aws_caller_identity.current.account_id}:policy/${var.name_prefix}-ci-service-read"] }) }) })) : jsonencode(st), "-ci-service-") && !strcontains(jsonencode(st), "service-contract") if !contains(["CreateServiceBuckets", "ConfigureServiceBuckets", "CreateServiceKeys", "CreateServiceKeyAliases", "CreateServicePlanRole", "CreateServiceBackendRole", "CreateServiceResourceRole", "CreateServiceUnlockRole", "ManageServiceRoles", "WriteServiceContract"], lookup(st, "Sid", "(Sid なし)"))])
    error_message = "manage の policy の払い出しの文の外の文が、払い出しの構成物を名指しています（plan の role への付与の条件が名指す service-read の policy だけを除く）。"
  }
}

run "no_service_in_security" {
  command = plan

  variables {
    name_prefix                 = "tabp-security"
    env                         = "security"
    image_registry_repositories = []
    provision_service           = false
    service                     = null
    organization_id             = "o-abcdefghij"
    state_bucket_arn            = "arn:aws:s3:::tabp-security-tfstate-111111111111-ap-northeast-1-an"
    plan_output_bucket_arn      = "arn:aws:s3:::tabp-security-tfplan-111111111111-ap-northeast-1-an"
    apply_output_bucket_arn     = "arn:aws:s3:::tabp-security-tfapply-111111111111-ap-northeast-1-an"
  }

  assert {
    condition     = length(aws_iam_policy.service_read) == 0 && length(aws_iam_role_policy_attachment.service_read) == 0 && length(aws_iam_role_policy_attachment.plan_service_read) == 0
    error_message = "security に、払い出しの読み取りの policy か、その付与があります。"
  }

  assert {
    condition = alltrue([
      for d in concat([aws_iam_policy.manage.policy, aws_iam_role_policy.apply_identity.policy], [for r in values(aws_iam_role_policy.this) : r.policy], aws_iam_policy.security_tooling[*].policy, aws_iam_policy.security_tooling_read[*].policy) :
      !strcontains(d, "tabp-svc-") && !strcontains(d, "-ci-service-") && !strcontains(d, "service-contract")
    ])
    error_message = "security の policy に、払い出しの構成物を名指す文があります。"
  }
}

run "no_service_in_log_archive" {
  command = plan

  variables {
    name_prefix                 = "tabp-log-archive"
    env                         = "log-archive"
    image_registry_repositories = []
    provision_service           = false
    service                     = null
    state_bucket_arn            = "arn:aws:s3:::tabp-log-archive-tfstate-111111111111-ap-northeast-1-an"
    plan_output_bucket_arn      = "arn:aws:s3:::tabp-log-archive-tfplan-111111111111-ap-northeast-1-an"
    apply_output_bucket_arn     = "arn:aws:s3:::tabp-log-archive-tfapply-111111111111-ap-northeast-1-an"
  }

  assert {
    condition = length(aws_iam_policy.service_read) == 0 && alltrue([
      for d in concat([aws_iam_policy.manage.policy, aws_iam_role_policy.apply_identity.policy], [for r in values(aws_iam_role_policy.this) : r.policy]) :
      !strcontains(d, "tabp-svc-") && !strcontains(d, "-ci-service-") && !strcontains(d, "service-contract")
    ])
    error_message = "log-archive に、払い出しの読み取りの policy か、払い出しの構成物を名指す文があります。"
  }
}

run "no_service_in_admin" {
  command = plan

  variables {
    name_prefix                  = "tabp-admin"
    env                          = "admin"
    image_registry_repositories  = []
    provision_service            = false
    service                      = null
    state_bucket_arn             = "arn:aws:s3:::tabp-admin-tfstate-111111111111-ap-northeast-1-an"
    plan_output_bucket_arn       = "arn:aws:s3:::tabp-admin-tfplan-111111111111-ap-northeast-1-an"
    apply_output_bucket_arn      = "arn:aws:s3:::tabp-admin-tfapply-111111111111-ap-northeast-1-an"
    break_glass_arns             = ["arn:aws:iam::111111111111:user/break-glass/break-glass-1", "arn:aws:iam::111111111111:group/break-glass/break-glass", "arn:aws:iam::111111111111:role/break-glass/tabp-break-glass"]
    bootstrap_read_role          = { name = "tabp-bootstrap-read", path = "/bootstrap/" }
    bootstrap_member_account_ids = { dev = "444444444444" }
    management_account_id        = null
    log_archive_account_id       = null
  }

  assert {
    condition = length(aws_iam_policy.service_read) == 0 && alltrue([
      for d in concat([aws_iam_policy.manage.policy, aws_iam_role_policy.apply_identity.policy], [for r in values(aws_iam_role_policy.this) : r.policy], aws_iam_policy.governance[*].policy, aws_iam_policy.governance_2[*].policy, aws_iam_policy.governance_read[*].policy, aws_iam_policy.members[*].policy) :
      !strcontains(d, "tabp-svc-") && !strcontains(d, "-ci-service-") && !strcontains(d, "service-contract")
    ])
    error_message = "admin に、払い出しの読み取りの policy か、払い出しの構成物を名指す文があります。"
  }
}

run "no_service_when_not_provisioned_in_dev" {
  command = plan

  variables {
    provision_service = false
    service           = null
  }

  assert {
    condition     = length(aws_iam_policy.service_read) == 0 && length(aws_iam_role_policy_attachment.service_read) == 0 && length(aws_iam_role_policy_attachment.plan_service_read) == 0
    error_message = "provision_service が false の dev で、払い出しの読み取りの policy かその付与が置かれています。"
  }

  assert {
    condition     = length(aws_iam_policy.service_manage) == 0 && length(aws_iam_role_policy_attachment.service_manage) == 0 && length([for st in [for x in jsondecode(aws_iam_policy.manage.policy).Statement : x if contains(keys(x), "Sid")] : st if contains(["CreateServiceBuckets", "ConfigureServiceBuckets", "CreateServiceKeys", "CreateServiceKeyAliases", "CreateServicePlanRole", "CreateServiceBackendRole", "CreateServiceResourceRole", "CreateServiceUnlockRole", "ManageServiceRoles", "WriteServiceContract"], st.Sid)]) == 0
    error_message = "provision_service が false の dev で、apply-identity の manage に払い出しの文があります。"
  }

  assert {
    condition     = length(aws_iam_role.service) == 0 && length(aws_iam_role_policy.service) == 0 && length(aws_iam_policy.service_boundary) == 0 && length(aws_ssm_parameter.service_contract) == 0 && output.service_handoff == null
    error_message = "provision_service が false の dev で、サービス基盤の CI の role・boundary・契約の parameter か引き渡しの値があります。"
  }

  assert {
    condition     = !strcontains(aws_iam_role_policy.this["apply"].policy, "-svc-")
    error_message = "provision_service が false の dev で、apply の role に払い出しの Bucket の Deny があります。"
  }
}

run "service_ci_roles" {
  command = plan

  # 付与の識別子を出力し、state-backend が鍵と Bucket の作成をその後に置けるようにする（state-backend/ADR-0002 決定6）。
  assert {
    condition     = output.service_provisioning_grant == aws_iam_role_policy_attachment.service_manage[0].id && output.service_provisioning_grant == "tabp-dev-ci-apply-identity-20261214000000000000000001"
    error_message = "払い出しの管理の policy の付与の識別子が出力されていません。"
  }

  assert {
    condition = { for k, r in aws_iam_role.service : k => [r.name, r.permissions_boundary, r.max_session_duration] } == {
      for k in ["plan", "backend", "resource", "unlock"] : k => ["tabp-dev-ci-service-${k}", "arn:aws:iam::111111111111:policy/tabp-dev-ci-service-${k}-boundary", 3600]
    }
    error_message = "4つの role の名前・boundary・セッションの上限が期待と違います。"
  }

  assert {
    condition     = length(aws_iam_role.service) == 4 && length(aws_iam_role_policy.service) == 4 && length(aws_iam_policy.service_boundary) == 4 && length(aws_ssm_parameter.service_contract) == 1 && length(aws_iam_policy.service_manage) == 1 && length(aws_iam_role_policy_attachments_exclusive.this["apply_identity"].policy_arns) <= 10
    error_message = "サービス基盤の CI の role・inline policy・boundary が4つずつと、契約の parameter と払い出しの管理の policy が1つずつ、そろっていないか、apply-identity の managed policy が10枚を超えます。"
  }

  # boundary の期待は inline から組むため、inline の権限は独立した期待値で固定する（deployment-identity/ADR-0003 決定3）。
  assert {
    condition = jsondecode(aws_iam_role_policy.service["plan"].policy).Statement == [
      { Sid = "ListServiceState", Effect = "Allow", Action = "s3:ListBucket", Resource = "arn:aws:s3:::tabp-svc-dev-tfstate-111111111111-ap-northeast-1-an" },
      { Sid = "ReadServiceState", Effect = "Allow", Action = "s3:GetObject", Resource = ["arn:aws:s3:::tabp-svc-dev-tfstate-111111111111-ap-northeast-1-an/service/terraform.tfstate"] },
      { Sid = "WriteServicePlanOutput", Effect = "Allow", Action = "s3:PutObject", Resource = ["arn:aws:s3:::tabp-svc-dev-tfplan-111111111111-ap-northeast-1-an/branch/*", "arn:aws:s3:::tabp-svc-dev-tfplan-111111111111-ap-northeast-1-an/pr/*"] },
      { Sid = "ReadServiceContractParameter", Effect = "Allow", Action = "ssm:GetParameter", Resource = "arn:aws:ssm:ap-northeast-1:111111111111:parameter/tabp/deployment-identity/service-contract" },
      { Sid = "ReadServiceRegistryKey", Effect = "Allow", Action = ["kms:DescribeKey", "kms:GetKeyPolicy", "kms:GetKeyRotationStatus", "kms:ListResourceTags"], Resource = "arn:aws:kms:ap-northeast-1:111111111111:key/*", Condition = { StringEquals = { "kms:KeySpec" = "SYMMETRIC_DEFAULT", "kms:KeyUsage" = "ENCRYPT_DECRYPT", "kms:KeyOrigin" = "AWS_KMS", "aws:ResourceTag/tabp:registry-owner" = "acmesvc" }, Bool = { "kms:MultiRegion" = "false" } } },
      { Sid = "ListServiceRegistryAliases", Effect = "Allow", Action = "kms:ListAliases", Resource = "*" },
      { Sid = "ReadServiceRepositories", Effect = "Allow", Action = ["ecr:DescribeRepositories", "ecr:GetLifecyclePolicy", "ecr:GetRepositoryPolicy", "ecr:ListTagsForResource"], Resource = "arn:aws:ecr:ap-northeast-1:111111111111:repository/acmesvc-dev/*", Condition = { StringEquals = { "ecr:ResourceTag/tabp:registry-owner" = "acmesvc" } } },
      { Sid = "GetServicePushRoles", Effect = "Allow", Action = "iam:GetRole", Resource = "arn:aws:iam::111111111111:role/acmesvc-dev-ecr-publish-*", Condition = { StringEqualsIfExists = { "iam:PermissionsBoundary" = "arn:aws:iam::111111111111:policy/tabp-dev-ci-boundary-image-registry" } } },
      { Sid = "ReadServicePushRoles", Effect = "Allow", Action = ["iam:GetRolePolicy", "iam:ListAttachedRolePolicies", "iam:ListRolePolicies"], Resource = "arn:aws:iam::111111111111:role/acmesvc-dev-ecr-publish-*" },
    ]
    error_message = "plan の role の inline policy が期待と違います。"
  }

  assert {
    condition = jsondecode(aws_iam_role_policy.service["backend"].policy).Statement == [
      { Sid = "ListServiceState", Effect = "Allow", Action = "s3:ListBucket", Resource = "arn:aws:s3:::tabp-svc-dev-tfstate-111111111111-ap-northeast-1-an" },
      { Sid = "WriteServiceState", Effect = "Allow", Action = ["s3:GetObject", "s3:PutObject"], Resource = ["arn:aws:s3:::tabp-svc-dev-tfstate-111111111111-ap-northeast-1-an/service/terraform.tfstate", "arn:aws:s3:::tabp-svc-dev-tfstate-111111111111-ap-northeast-1-an/service/terraform.tfstate.tflock"] },
      { Sid = "DeleteServiceLock", Effect = "Allow", Action = "s3:DeleteObject", Resource = ["arn:aws:s3:::tabp-svc-dev-tfstate-111111111111-ap-northeast-1-an/service/terraform.tfstate.tflock"] },
      { Sid = "WriteServiceApplyOutput", Effect = "Allow", Action = "s3:PutObject", Resource = "arn:aws:s3:::tabp-svc-dev-tfapply-111111111111-ap-northeast-1-an/apply/*" },
      { Sid = "ReadServiceContractParameter", Effect = "Allow", Action = "ssm:GetParameter", Resource = "arn:aws:ssm:ap-northeast-1:111111111111:parameter/tabp/deployment-identity/service-contract" },
    ]
    error_message = "backend の role の inline policy が期待と違います。"
  }

  # 資源の role は、新規の範囲の image-registry の読み取りと管理だけを持ち、払い出した state・lock・出力と契約の parameter を持たない
  # （deployment-identity/ADR-0003 決定3・4・7）。
  assert {
    condition = jsondecode(aws_iam_role_policy.service["resource"].policy).Statement == [
      { Sid = "ReadServiceRegistryKey", Effect = "Allow", Action = ["kms:DescribeKey", "kms:GetKeyPolicy", "kms:GetKeyRotationStatus", "kms:ListResourceTags"], Resource = "arn:aws:kms:ap-northeast-1:111111111111:key/*", Condition = { StringEquals = { "kms:KeySpec" = "SYMMETRIC_DEFAULT", "kms:KeyUsage" = "ENCRYPT_DECRYPT", "kms:KeyOrigin" = "AWS_KMS", "aws:ResourceTag/tabp:registry-owner" = "acmesvc" }, Bool = { "kms:MultiRegion" = "false" } } },
      { Sid = "ListServiceRegistryAliases", Effect = "Allow", Action = "kms:ListAliases", Resource = "*" },
      { Sid = "ReadServiceRepositories", Effect = "Allow", Action = ["ecr:DescribeRepositories", "ecr:GetLifecyclePolicy", "ecr:GetRepositoryPolicy", "ecr:ListTagsForResource"], Resource = "arn:aws:ecr:ap-northeast-1:111111111111:repository/acmesvc-dev/*", Condition = { StringEquals = { "ecr:ResourceTag/tabp:registry-owner" = "acmesvc" } } },
      { Sid = "GetServicePushRoles", Effect = "Allow", Action = "iam:GetRole", Resource = "arn:aws:iam::111111111111:role/acmesvc-dev-ecr-publish-*", Condition = { StringEqualsIfExists = { "iam:PermissionsBoundary" = "arn:aws:iam::111111111111:policy/tabp-dev-ci-boundary-image-registry" } } },
      { Sid = "ReadServicePushRoles", Effect = "Allow", Action = ["iam:GetRolePolicy", "iam:ListAttachedRolePolicies", "iam:ListRolePolicies"], Resource = "arn:aws:iam::111111111111:role/acmesvc-dev-ecr-publish-*" },
      { Sid = "CreateServiceRepositories", Effect = "Allow", Action = "ecr:CreateRepository", Resource = "arn:aws:ecr:ap-northeast-1:111111111111:repository/acmesvc-dev/*", Condition = { StringEquals = { "aws:RequestTag/tabp:registry-owner" = "acmesvc" } } },
      { Sid = "TagServiceRepositories", Effect = "Allow", Action = "ecr:TagResource", Resource = "arn:aws:ecr:ap-northeast-1:111111111111:repository/acmesvc-dev/*", Condition = { StringEquals = { "aws:RequestTag/tabp:registry-owner" = "acmesvc", "ecr:ResourceTag/tabp:registry-owner" = "acmesvc" } } },
      {
        Sid       = "ManageServiceRepositories"
        Effect    = "Allow"
        Action    = ["ecr:DeleteLifecyclePolicy", "ecr:DeleteRepositoryPolicy", "ecr:PutImageScanningConfiguration", "ecr:PutImageTagMutability", "ecr:PutLifecyclePolicy", "ecr:SetRepositoryPolicy"]
        Resource  = "arn:aws:ecr:ap-northeast-1:111111111111:repository/acmesvc-dev/*"
        Condition = { StringEquals = { "ecr:ResourceTag/tabp:registry-owner" = "acmesvc" } }
      },
      {
        Sid       = "ManageServicePushRoles"
        Effect    = "Allow"
        Action    = ["iam:CreateRole", "iam:DeleteRole", "iam:DeleteRolePolicy", "iam:DetachRolePolicy", "iam:PutRolePermissionsBoundary", "iam:PutRolePolicy", "iam:UpdateAssumeRolePolicy", "iam:UpdateRole", "iam:UpdateRoleDescription"]
        Resource  = "arn:aws:iam::111111111111:role/acmesvc-dev-ecr-publish-*"
        Condition = { StringEquals = { "iam:PermissionsBoundary" = "arn:aws:iam::111111111111:policy/tabp-dev-ci-boundary-image-registry" } }
      },
      { Sid = "ListServicePushRoleInstanceProfiles", Effect = "Allow", Action = "iam:ListInstanceProfilesForRole", Resource = "arn:aws:iam::111111111111:role/acmesvc-dev-ecr-publish-*" },
      {
        Sid      = "CreateServiceRegistryKey"
        Effect   = "Allow"
        Action   = "kms:CreateKey"
        Resource = "*"
        Condition = {
          StringEquals         = { "kms:KeySpec" = "SYMMETRIC_DEFAULT", "kms:KeyUsage" = "ENCRYPT_DECRYPT", "aws:RequestedRegion" = "ap-northeast-1", "aws:RequestTag/tabp:registry-owner" = "acmesvc" }
          StringEqualsIfExists = { "kms:KeyOrigin" = "AWS_KMS" }
          BoolIfExists         = { "kms:MultiRegion" = "false" }
        }
      },
      {
        Sid       = "TagServiceRegistryKey"
        Effect    = "Allow"
        Action    = "kms:TagResource"
        Resource  = "arn:aws:kms:ap-northeast-1:111111111111:key/*"
        Condition = { StringEquals = { "kms:KeySpec" = "SYMMETRIC_DEFAULT", "kms:KeyUsage" = "ENCRYPT_DECRYPT", "kms:KeyOrigin" = "AWS_KMS", "aws:ResourceTag/tabp:registry-owner" = "acmesvc", "aws:RequestTag/tabp:registry-owner" = "acmesvc" }, Bool = { "kms:MultiRegion" = "false" } }
      },
      { Sid = "ManageServiceRegistryKey", Effect = "Allow", Action = ["kms:CreateAlias", "kms:EnableKeyRotation", "kms:PutKeyPolicy"], Resource = "arn:aws:kms:ap-northeast-1:111111111111:key/*", Condition = { StringEquals = { "kms:KeySpec" = "SYMMETRIC_DEFAULT", "kms:KeyUsage" = "ENCRYPT_DECRYPT", "kms:KeyOrigin" = "AWS_KMS", "aws:ResourceTag/tabp:registry-owner" = "acmesvc" }, Bool = { "kms:MultiRegion" = "false" } } },
      { Sid = "CreateServiceRegistryAlias", Effect = "Allow", Action = "kms:CreateAlias", Resource = "arn:aws:kms:ap-northeast-1:111111111111:alias/acmesvc-dev-ecr" },
      { Sid = "DenyServiceRegistryKeyLockoutBypass", Effect = "Deny", Action = ["kms:CreateKey", "kms:PutKeyPolicy"], Resource = "*", Condition = { Bool = { "kms:BypassPolicyLockoutSafetyCheck" = "true" } } },
    ]
    error_message = "資源の role の inline policy が期待と違います。"
  }

  # 信頼条件は immutable 形式の sub と ID の完全一致で、ワイルドカードを含まない（deployment-identity/ADR-0101 決定2、ADR-0003 決定2）。
  assert {
    condition = { for k, r in aws_iam_role.service : k => jsondecode(r.assume_role_policy).Statement } == {
      for k in ["plan", "backend", "resource", "unlock"] : k => [{
        Effect    = "Allow"
        Principal = { Federated = aws_iam_openid_connect_provider.github.arn }
        Action    = "sts:AssumeRoleWithWebIdentity"
        Condition = {
          StringEquals = {
            "token.actions.githubusercontent.com:aud"                 = "sts.amazonaws.com"
            "token.actions.githubusercontent.com:sub"                 = "repo:acme@182787471/service@1494671082:environment:dev-service-${ { plan = "plan", backend = "apply", resource = "apply", unlock = "unlock" }[k]}"
            "token.actions.githubusercontent.com:repository_id"       = "1494671082"
            "token.actions.githubusercontent.com:repository_owner_id" = "182787471"
          }
        }
      }]
    }
    error_message = "サービス基盤の CI の role の信頼条件が期待と違います。"
  }

  # plan の role が許す変更系は、払い出した plan の出力の Bucket の中の object への s3:PutObject だけ（ADR-0003 決定3）。
  assert {
    condition = [for st in jsondecode(aws_iam_role_policy.service["plan"].policy).Statement : [st.Action, st.Resource] if st.Sid == "WriteServicePlanOutput"] == [
      ["s3:PutObject", ["arn:aws:s3:::tabp-svc-dev-tfplan-111111111111-ap-northeast-1-an/branch/*", "arn:aws:s3:::tabp-svc-dev-tfplan-111111111111-ap-northeast-1-an/pr/*"]],
    ]
    error_message = "plan の role の書き込みが、払い出した plan の出力の Bucket の object に限られていません。"
  }

  # lock の解除は、契約の lock の object の key に完全一致する ListBucket と、その object の読み取りと削除だけ（ADR-0003 決定3）。
  assert {
    condition = jsondecode(aws_iam_role_policy.service["unlock"].policy).Statement == [
      {
        Sid       = "ListServiceLock"
        Effect    = "Allow"
        Action    = "s3:ListBucket"
        Resource  = "arn:aws:s3:::tabp-svc-dev-tfstate-111111111111-ap-northeast-1-an"
        Condition = { StringEquals = { "s3:prefix" = ["service/terraform.tfstate.tflock"] } }
      },
      { Sid = "UnlockServiceState", Effect = "Allow", Action = ["s3:DeleteObject", "s3:GetObject"], Resource = ["arn:aws:s3:::tabp-svc-dev-tfstate-111111111111-ap-northeast-1-an/service/terraform.tfstate.tflock"] },
    ]
    error_message = "lock の解除の role の権限が、契約の lock の object に限られていません。"
  }

  # 4つの role に役割ごとの boundary を1つずつ付ける（deployment-identity/ADR-0003 決定5）。
  assert {
    condition = { for k, r in aws_iam_role.service : k => r.permissions_boundary } == { for k in ["plan", "backend", "resource", "unlock"] : k => "arn:aws:iam::111111111111:policy/tabp-dev-ci-service-${k}-boundary" } && {
    for k, b in aws_iam_policy.service_boundary : k => b.name } == { for k in ["plan", "backend", "resource", "unlock"] : k => "tabp-dev-ci-service-${k}-boundary" }
    error_message = "サービス基盤の CI の role に、その役割の boundary が付いていません。"
  }

  assert {
    condition = alltrue([for _, b in aws_iam_policy.service_boundary : alltrue([for a in [
      "arn:aws:s3:::tabp-dev-tfstate-111111111111-ap-northeast-1-an*", "arn:aws:s3:::tabp-dev-tfplan-111111111111-ap-northeast-1-an*",
      "arn:aws:s3:::tabp-dev-tfapply-111111111111-ap-northeast-1-an*",
      "arn:aws:kms:ap-northeast-1:111111111111:key/1234abcd-12ab-34cd-56ef-1234567890ab", "arn:aws:kms:ap-northeast-1:111111111111:key/5678abcd-12ab-34cd-56ef-1234567890ab",
      "arn:aws:iam::111111111111:role/tabp-dev-ci-*", "arn:aws:iam::111111111111:policy/tabp-dev-ci-*", "arn:aws:iam::111111111111:role/break-glass/*",
      ] : contains(one([for st in jsondecode(b.policy).Statement : st.Resource if st.Effect == "Deny" && st.Action == "*"]), a)
    ]) && length(setsubtract(["iam:DeleteRolePermissionsBoundary", "organizations:*", "sts:AssumeRoot"], flatten([for st in jsondecode(b.policy).Statement : st.Action if st.Effect == "Deny" && st.Resource == "*" && !can(st.Condition)]))) == 0])
    error_message = "boundary が本リポジトリの state と CI の構成物か、boundary の解除を拒んでいません。"
  }

  # boundary の Sid は IAM の形（英数字だけ）で、文書の中で重ならない。Sid を持つのは、Condition の無い Allow で Resource に接頭辞の
  # pattern を持つ文だけである。条件の無い Deny の S3 の Resource は、identity の3つの Bucket と object を覆う X* の3件だけで、
  # Bucket と object を分けた件もほかの Bucket も持たない。
  assert {
    condition = alltrue(flatten([for k, b in aws_iam_policy.service_boundary : [
      alltrue([for st in jsondecode(b.policy).Statement : can(regex("^[A-Za-z0-9]+$", st.Sid)) if lookup(st, "Sid", null) != null]),
      length([for st in jsondecode(b.policy).Statement : st.Sid if lookup(st, "Sid", null) != null]) == length(distinct([for st in jsondecode(b.policy).Statement : st.Sid if lookup(st, "Sid", null) != null])),
      alltrue([for st in jsondecode(b.policy).Statement : (lookup(st, "Sid", null) != null) == (st.Effect == "Allow" && lookup(st, "Condition", null) == null && anytrue([for r in flatten([st.Resource]) : r != "*" && strcontains(r, "*")]))]),
      toset([for r in one([for st in jsondecode(b.policy).Statement : st.Resource if st.Effect == "Deny" && st.Action == "*" && lookup(st, "Condition", null) == null]) : r if startswith(r, "arn:aws:s3:::")]) == toset([for n in ["tfstate", "tfplan", "tfapply"] : "arn:aws:s3:::tabp-dev-${n}-111111111111-ap-northeast-1-an*"]),
    ]]))
    error_message = "boundary の Sid が英数字だけでないか、文書の中で重なるか、Sid の有無が Condition の無い接頭辞の Allow と一致しないか、条件の無い Deny の S3 の Resource が identity の3つの Bucket の X* の3件ではありません。"
  }

  # 各 boundary の Allow は、その role の inline の Allow を Effect・Resource・Condition の同じ組でまとめたもの（Condition の無い接頭辞の
  # 組の Sid は、まとめた文の Sid のうち辞書順で最初のもの。1つだけの Action は文字列）と、Key Policy がその role に許す object と同じ object の S3 経由の暗号操作だけ。ほかの role の権限を含まない。
  assert {
    condition = { for k, b in aws_iam_policy.service_boundary : k => sort([for st in jsondecode(b.policy).Statement : jsonencode(st) if st.Effect == "Allow"]) } == { for k, rp in aws_iam_role_policy.service : k => sort(concat(
      [for g, sts in { for st in jsondecode(rp.policy).Statement : jsonencode({ Effect = st.Effect, Resource = st.Resource, Condition = lookup(st, "Condition", null) }) => { sid = st.Sid, actions = flatten([st.Action]) }... if st.Effect == "Allow" } :
      jsonencode(merge({ for kk, v in jsondecode(g) : kk => v if v != null }, jsondecode(g).Condition == null && anytrue([for r in flatten([jsondecode(g).Resource]) : r != "*" && strcontains(r, "*")]) ? { Sid = sort([for x in sts : x.sid])[0] } : {}, { Action = jsondecode(length(distinct(flatten([for x in sts : x.actions]))) == 1 ? jsonencode(one(distinct(flatten([for x in sts : x.actions])))) : jsonencode(sort(distinct(flatten([for x in sts : x.actions]))))) }))],
      [for c in {
        plan     = [[["kms:Decrypt"], ["arn:aws:s3:::tabp-svc-dev-tfstate-111111111111-ap-northeast-1-an/service/terraform.tfstate"]], [["kms:Decrypt", "kms:GenerateDataKey"], ["arn:aws:s3:::tabp-svc-dev-tfplan-111111111111-ap-northeast-1-an/branch/*", "arn:aws:s3:::tabp-svc-dev-tfplan-111111111111-ap-northeast-1-an/pr/*"]]]
        backend  = [[["kms:Decrypt", "kms:GenerateDataKey"], ["arn:aws:s3:::tabp-svc-dev-tfapply-111111111111-ap-northeast-1-an/apply/*", "arn:aws:s3:::tabp-svc-dev-tfstate-111111111111-ap-northeast-1-an/service/terraform.tfstate", "arn:aws:s3:::tabp-svc-dev-tfstate-111111111111-ap-northeast-1-an/service/terraform.tfstate.tflock"]]]
        unlock   = [[["kms:Decrypt"], ["arn:aws:s3:::tabp-svc-dev-tfstate-111111111111-ap-northeast-1-an/service/terraform.tfstate.tflock"]]]
        resource = []
        }[k] : jsonencode({
          Effect   = "Allow"
          Action   = c[0]
          Resource = "arn:aws:kms:ap-northeast-1:111111111111:key/*"
          Condition = {
            StringEquals = { "kms:ViaService" = "s3.ap-northeast-1.amazonaws.com" }
            StringLike   = { "kms:EncryptionContext:aws:s3:arn" = c[1] }
          }
      })],
      k == "resource" ? [
        jsonencode({ Effect = "Allow", Action = "kms:DescribeKey", Resource = "arn:aws:kms:ap-northeast-1:111111111111:key/*", Condition = { StringEquals = { "kms:ViaService" = "ecr.ap-northeast-1.amazonaws.com", "aws:ResourceTag/tabp:registry-owner" = "acmesvc" } } }),
        jsonencode({ Effect = "Allow", Action = "kms:CreateGrant", Resource = "arn:aws:kms:ap-northeast-1:111111111111:key/*", Condition = { StringEquals = { "kms:ViaService" = "ecr.ap-northeast-1.amazonaws.com", "aws:ResourceTag/tabp:registry-owner" = "acmesvc" }, Bool = { "kms:GrantIsForAWSResource" = "true" } } }),
      ] : [],
    )) }
    error_message = "役割ごとの boundary の Allow が、その role の inline の Allow と暗号操作の上限と一致しません。"
  }

  assert {
    condition     = !strcontains(aws_iam_policy.service_boundary["plan"].policy, "ecr:CreateRepository") && !strcontains(aws_iam_policy.service_boundary["unlock"].policy, "s3:PutObject")
    error_message = "plan か lock の解除の boundary に、apply の role の書き込みが含まれています。"
  }

  assert {
    condition = jsondecode(aws_ssm_parameter.service_contract[0].value) == {
      account_id             = "111111111111"
      role_arns              = { for k in ["plan", "backend", "resource", "unlock"] : k => "arn:aws:iam::111111111111:role/tabp-dev-ci-service-${k}" }
      state_bucket           = "tabp-svc-dev-tfstate-111111111111-ap-northeast-1-an"
      state_key_arn          = "arn:aws:kms:ap-northeast-1:111111111111:key/9999abcd-12ab-34cd-56ef-1234567890ab"
      contract_version       = "2"
      oidc_provider_arn      = aws_iam_openid_connect_provider.github.arn
      push_role_boundary_arn = "arn:aws:iam::111111111111:policy/tabp-dev-ci-boundary-image-registry"
      output_buckets         = { plan = "tabp-svc-dev-tfplan-111111111111-ap-northeast-1-an", apply = "tabp-svc-dev-tfapply-111111111111-ap-northeast-1-an" }
      image_registry = {
        project           = "acmesvc"
        repository_prefix = "acmesvc-dev/"
        push_role_prefix  = "acmesvc-dev-ecr-publish-"
        key_alias_name    = "alias/acmesvc-dev-ecr"
        owner_tag         = { key = "tabp:registry-owner", value = "acmesvc" }
      }
    }
    error_message = "契約の parameter の値が期待と違います。"
  }

  assert {
    condition     = { for k, v in jsondecode(aws_ssm_parameter.service_contract[0].value) : k => v if contains(["account_id", "role_arns", "state_bucket", "state_key_arn", "contract_version"], k) } == output.service_handoff
    error_message = "契約の parameter の共通の5項目が、引き渡しの出力と違います。"
  }

  assert {
    condition = output.service_handoff == {
      account_id       = "111111111111"
      role_arns        = { for k in ["plan", "backend", "resource", "unlock"] : k => "arn:aws:iam::111111111111:role/tabp-dev-ci-service-${k}" }
      state_bucket     = "tabp-svc-dev-tfstate-111111111111-ap-northeast-1-an"
      state_key_arn    = "arn:aws:kms:ap-northeast-1:111111111111:key/9999abcd-12ab-34cd-56ef-1234567890ab"
      contract_version = "2"
    }
    error_message = "引き渡しの値が期待と違います。"
  }

  assert {
    condition     = aws_ssm_parameter.service_contract[0].name == "/tabp/deployment-identity/service-contract" && aws_ssm_parameter.service_contract[0].type == "String" && aws_ssm_parameter.service_contract[0].tier == "Standard"
    error_message = "契約の parameter の名前・型・tier が期待と違います。"
  }
}

# 本リポジトリから引き継ぐ資源（deployment-identity/ADR-0003 決定4・5・7・8、ADR-0201 決定14・15、repository-wide/ADR-0605 決定8）。
# 引き継いだ env では、資源の role に共有鍵の新設を与えず、引き継ぐ資源の完全な ARN だけに読み取りと設定を与える。
run "service_transfer" {
  command = apply

  variables {
    service = { github = { owner = "acme", owner_id = "182787471", repository = "service", repository_id = "1494671082" }, bucket_names = { state = "tabp-svc-dev-tfstate-111111111111-ap-northeast-1-an", plan = "tabp-svc-dev-tfplan-111111111111-ap-northeast-1-an", apply = "tabp-svc-dev-tfapply-111111111111-ap-northeast-1-an" }, key_alias_names = { state = "alias/tabp-svc-dev-tfstate", output = "alias/tabp-svc-dev-tfoutput" }, contract_version = "3", state_keys = ["service/terraform.tfstate"], registry_project = "acmesvc", transfer = { key_id = "7e7e7e7e-12ab-34cd-56ef-1234567890ab", repositories = ["app"] } }
  }

  assert {
    condition = [for st in jsondecode(aws_iam_role_policy.service["resource"].policy).Statement : st.Sid] == [
      "ListServiceRegistryAliases", "ReadServiceRepositories", "GetServicePushRoles", "ReadServicePushRoles", "CreateServiceRepositories", "TagServiceRepositories",
      "ManageServiceRepositories", "ManageServicePushRoles", "ListServicePushRoleInstanceProfiles", "DenyServiceRegistryKeyLockoutBypass",
      "ReadTransferredRepositories", "ReadTransferredKey", "ReadTransferredPushRoles", "ManageTransferredRepositories", "ManageTransferredKey", "ManageTransferredPushRoles",
    ]
    error_message = "引き継いだ env の資源の role に、共有鍵と alias の新設の文が残るか、引き継ぐ資源の文がそろっていません。"
  }

  assert {
    condition = [for st in jsondecode(aws_iam_role_policy.service["resource"].policy).Statement : st if startswith(st.Sid, "ReadTransferred") || startswith(st.Sid, "ManageTransferred")] == [
      { Sid = "ReadTransferredRepositories", Effect = "Allow", Action = ["ecr:DescribeRepositories", "ecr:GetLifecyclePolicy", "ecr:GetRepositoryPolicy", "ecr:ListTagsForResource"], Resource = ["arn:aws:ecr:ap-northeast-1:111111111111:repository/tabp-dev/app"] },
      { Sid = "ReadTransferredKey", Effect = "Allow", Action = ["kms:DescribeKey", "kms:GetKeyPolicy", "kms:GetKeyRotationStatus", "kms:ListResourceTags"], Resource = "arn:aws:kms:ap-northeast-1:111111111111:key/7e7e7e7e-12ab-34cd-56ef-1234567890ab" },
      { Sid = "ReadTransferredPushRoles", Effect = "Allow", Action = ["iam:GetRole", "iam:GetRolePolicy", "iam:ListAttachedRolePolicies", "iam:ListRolePolicies"], Resource = ["arn:aws:iam::111111111111:role/tabp-dev-ecr-publish-app"] },
      { Sid = "ManageTransferredRepositories", Effect = "Allow", Action = ["ecr:DeleteLifecyclePolicy", "ecr:DeleteRepositoryPolicy", "ecr:PutImageScanningConfiguration", "ecr:PutImageTagMutability", "ecr:PutLifecyclePolicy", "ecr:SetRepositoryPolicy"], Resource = ["arn:aws:ecr:ap-northeast-1:111111111111:repository/tabp-dev/app"] },
      { Sid = "ManageTransferredKey", Effect = "Allow", Action = ["kms:EnableKeyRotation", "kms:PutKeyPolicy"], Resource = "arn:aws:kms:ap-northeast-1:111111111111:key/7e7e7e7e-12ab-34cd-56ef-1234567890ab" },
      { Sid = "ManageTransferredPushRoles", Effect = "Allow", Action = ["iam:DeleteRolePolicy", "iam:PutRolePermissionsBoundary", "iam:PutRolePolicy", "iam:UpdateAssumeRolePolicy", "iam:UpdateRole", "iam:UpdateRoleDescription"], Resource = ["arn:aws:iam::111111111111:role/tabp-dev-ecr-publish-app"], Condition = { StringEquals = { "iam:PermissionsBoundary" = "arn:aws:iam::111111111111:policy/tabp-dev-ci-boundary-image-registry" } } },
    ]
    error_message = "引き継ぐ資源の資源の role の文が、完全な ARN への決定4 の Action と条件の組と一致しません。"
  }

  # plan の role は、所有の対を持つ鍵の読み取りと alias の一覧を残し、引き継ぐ資源には読み取りだけを持つ。
  assert {
    condition = (
      [for st in jsondecode(aws_iam_role_policy.service["plan"].policy).Statement : st.Sid if contains(["ReadServiceRegistryKey", "ListServiceRegistryAliases"], st.Sid)] == ["ReadServiceRegistryKey", "ListServiceRegistryAliases"] &&
      [for st in jsondecode(aws_iam_role_policy.service["plan"].policy).Statement : st.Sid if strcontains(st.Sid, "Transferred")] == ["ReadTransferredRepositories", "ReadTransferredKey", "ReadTransferredPushRoles"]
    )
    error_message = "引き継いだ env の plan の role が、所有の対を持つ鍵の読み取りと alias の一覧と、引き継ぐ資源の読み取りだけを持つ形ではありません。"
  }

  # 資源の role の boundary の ECR 経由の鍵の上限は、引き継いだ鍵の2文だけで、所有の対の鍵への上限と新設の Action は無い。
  assert {
    condition = (
      [for st in jsondecode(aws_iam_policy.service_boundary["resource"].policy).Statement : st if st.Effect == "Allow" && can(st.Condition.StringEquals["kms:ViaService"]) && startswith(try(st.Condition.StringEquals["kms:ViaService"], ""), "ecr.")] == [
        { Effect = "Allow", Action = "kms:DescribeKey", Resource = "arn:aws:kms:ap-northeast-1:111111111111:key/7e7e7e7e-12ab-34cd-56ef-1234567890ab", Condition = { StringEquals = { "kms:ViaService" = "ecr.ap-northeast-1.amazonaws.com" } } },
        { Effect = "Allow", Action = "kms:CreateGrant", Resource = "arn:aws:kms:ap-northeast-1:111111111111:key/7e7e7e7e-12ab-34cd-56ef-1234567890ab", Condition = { Bool = { "kms:GrantIsForAWSResource" = "true" }, StringEquals = { "kms:ViaService" = "ecr.ap-northeast-1.amazonaws.com" } } },
      ] &&
      length([for st in jsondecode(aws_iam_policy.service_boundary["resource"].policy).Statement : st if st.Effect == "Allow" && length(setintersection(toset(flatten([st.Action])), toset(["kms:CreateKey", "kms:TagResource", "kms:CreateAlias"]))) > 0]) == 0 &&
      length([for st in jsondecode(aws_iam_policy.service_boundary["resource"].policy).Statement : st if st.Effect == "Allow" && contains(flatten([st.Resource]), "arn:aws:kms:ap-northeast-1:111111111111:key/*")]) == 0
    )
    error_message = "引き継いだ env の資源の role の boundary に、所有の対の鍵への上限か新設の Action が残るか、引き継いだ鍵の ECR 経由の2文がありません。"
  }

  # 役割ごとの boundary の Deny は、引き継ぐ鍵・repository・push の role を名指さない（名指すと Allow の上限が効かなくなる）。
  assert {
    condition = alltrue(flatten([for _, b in aws_iam_policy.service_boundary : [
      for st in jsondecode(b.policy).Statement : length(setintersection(toset(flatten([try(st.Resource, [])])), toset([
        "arn:aws:kms:ap-northeast-1:111111111111:key/7e7e7e7e-12ab-34cd-56ef-1234567890ab",
        "arn:aws:ecr:ap-northeast-1:111111111111:repository/tabp-dev/app",
        "arn:aws:iam::111111111111:role/tabp-dev-ecr-publish-app",
      ]))) == 0 if st.Effect == "Deny"
    ]]))
    error_message = "役割ごとの boundary の Deny が、引き継ぐ鍵・repository・push の role を名指しています。"
  }

  # 引継ぎは Deny を変えない。資源の role の boundary の Deny は、引継ぎの有無によらない lockout の検査の迂回の Deny と、plan の role の
  # boundary と共有の Deny の全文だけ。
  assert {
    condition = jsonencode([for st in jsondecode(aws_iam_policy.service_boundary["resource"].policy).Statement : st if st.Effect == "Deny"]) == jsonencode(concat(
      [{ Action = ["kms:CreateKey", "kms:PutKeyPolicy"], Condition = { Bool = { "kms:BypassPolicyLockoutSafetyCheck" = "true" } }, Effect = "Deny", Resource = "*" }],
      [for st in jsondecode(aws_iam_policy.service_boundary["plan"].policy).Statement : st if st.Effect == "Deny"],
    ))
    error_message = "引き継いだ env の資源の role の boundary の Deny が、plan の role の boundary の Deny と違います。"
  }

  # 共有の push の role 専用の boundary は、引き継いだ repository への push を、引き継いだ push の role との組に限って許す（決定15）。
  assert {
    condition = [for st in jsondecode(aws_iam_policy.boundary["image-registry"].policy).Statement : st if try(st.Sid, "") == "PublishTransferred0"] == [{
      Sid       = "PublishTransferred0"
      Effect    = "Allow"
      Action    = ["ecr:BatchCheckLayerAvailability", "ecr:BatchGetImage", "ecr:CompleteLayerUpload", "ecr:DescribeImageScanFindings", "ecr:DescribeImages", "ecr:InitiateLayerUpload", "ecr:PutImage", "ecr:UploadLayerPart"]
      Resource  = "arn:aws:ecr:ap-northeast-1:111111111111:repository/tabp-dev/app"
      Condition = { ArnEquals = { "aws:PrincipalArn" = "arn:aws:iam::111111111111:role/tabp-dev-ecr-publish-app" } }
    }]
    error_message = "共有の push の role 専用の boundary の引継ぎの文が、引き継いだ repository と push の role の組と一致しません。"
  }

  # 付け替えの間、apply の role は引き継ぐ論理名の push の role に共有の boundary を付けられる（決定14）。対の文の直後に置く。
  assert {
    condition = jsondecode(aws_iam_policy.image_registry_roles["roles"].policy).Statement[1] == {
      Effect    = "Allow"
      Action    = "iam:PutRolePermissionsBoundary"
      Resource  = "arn:aws:iam::111111111111:role/tabp-dev-ecr-publish-app"
      Condition = { StringEquals = { "iam:PermissionsBoundary" = "arn:aws:iam::111111111111:policy/tabp-dev-ci-boundary-image-registry" } }
    } && length(jsondecode(aws_iam_policy.image_registry_roles["roles"].policy).Statement) == 2
    error_message = "対の文の頁に、引き継ぐ論理名の push の role を共有の boundary へ付け替える文が対の文の直後に1つだけありません。"
  }

  # apply-identity の role は、identity root の data source が引き継ぐ鍵の ID を alias から読むための DescribeKey を、その alias が指す鍵に
  # 限って持つ（deployment-identity/ADR-0201 決定13 の例外表の TK1）。
  assert {
    condition = [for st in jsondecode(aws_iam_role_policy.apply_identity.policy).Statement : st if try(st.Sid, "") == "ReadTransferredKeyByAlias"] == [{
      Sid       = "ReadTransferredKeyByAlias"
      Effect    = "Allow"
      Action    = "kms:DescribeKey"
      Resource  = "arn:aws:kms:ap-northeast-1:111111111111:key/*"
      Condition = { "ForAnyValue:StringEquals" = { "kms:ResourceAliases" = "alias/tabp-dev-ecr" } }
    }]
    error_message = "引き継いだ env の apply-identity の role に、alias/tabp-dev-ecr に限った DescribeKey の文がちょうど1つありません。"
  }

  # 新設を許す共有鍵の alias は無いので、契約の key_alias_name は項目を残して null（repository-wide/ADR-0605 決定8）。
  assert {
    condition = (
      contains(keys(jsondecode(aws_ssm_parameter.service_contract[0].value).image_registry), "key_alias_name") &&
      jsondecode(aws_ssm_parameter.service_contract[0].value).image_registry.key_alias_name == null &&
      jsondecode(aws_ssm_parameter.service_contract[0].value).contract_version == "3"
    )
    error_message = "引き継いだ env の契約の parameter の image_registry.key_alias_name が null でないか、版が 3 ではありません。"
  }
}

# 引き継ぐ論理名だけを identity root の論理名から外し、別の論理名を残すと、残る論理名の対の文の頁は従来のまま、付け替えの文だけが消え、
# 共有の boundary の引継ぎの組は同じ repository と push の role のまま残る（deployment-identity/ADR-0201 決定14・15）。
run "service_transfer_after_logical_name_removed" {
  command = apply

  variables {
    image_registry_repositories = ["web"]
    service                     = { github = { owner = "acme", owner_id = "182787471", repository = "service", repository_id = "1494671082" }, bucket_names = { state = "tabp-svc-dev-tfstate-111111111111-ap-northeast-1-an", plan = "tabp-svc-dev-tfplan-111111111111-ap-northeast-1-an", apply = "tabp-svc-dev-tfapply-111111111111-ap-northeast-1-an" }, key_alias_names = { state = "alias/tabp-svc-dev-tfstate", output = "alias/tabp-svc-dev-tfoutput" }, contract_version = "3", state_keys = ["service/terraform.tfstate"], registry_project = "acmesvc", transfer = { key_id = "7e7e7e7e-12ab-34cd-56ef-1234567890ab", repositories = ["app"] } }
  }

  assert {
    condition = (
      keys(aws_iam_policy.image_registry_roles) == ["roles"] &&
      [for st in jsondecode(aws_iam_policy.image_registry_roles["roles"].policy).Statement : [st.Resource, st.Condition]] == [["arn:aws:iam::111111111111:role/tabp-dev-ecr-publish-web", { StringEquals = { "iam:PermissionsBoundary" = "arn:aws:iam::111111111111:policy/tabp-dev-ci-boundary-image-registry-web" } }]]
    )
    error_message = "残る論理名の対の文の頁が、その論理名の対の文1つだけになっていません（付け替えの文が残っています）。"
  }

  assert {
    condition = [for st in jsondecode(aws_iam_policy.boundary["image-registry"].policy).Statement : [st.Resource, st.Condition] if try(st.Sid, "") == "PublishTransferred0"] == [
      ["arn:aws:ecr:ap-northeast-1:111111111111:repository/tabp-dev/app", { ArnEquals = { "aws:PrincipalArn" = "arn:aws:iam::111111111111:role/tabp-dev-ecr-publish-app" } }],
    ]
    error_message = "論理名を外した後の共有の boundary の引継ぎの組が、app の repository と push の role のままではありません。"
  }
}

# 引継ぎの無い env の apply-identity の role は、alias から鍵を読む DescribeKey を持たない。
run "no_transfer_key_by_alias" {
  command = plan

  assert {
    condition     = length([for st in jsondecode(aws_iam_role_policy.apply_identity.policy).Statement : st if try(st.Sid, "") == "ReadTransferredKeyByAlias"]) == 0
    error_message = "引継ぎの無い env の apply-identity の role に、alias から鍵を読む DescribeKey の文があります。"
  }
}

# 契約の state の key が2つなら、両方の state の object と lock の object が役割ごとの権限と暗号操作の上限に入る。
run "service_two_state_keys" {
  command = plan

  variables {
    service = { github = { owner = "acme", owner_id = "182787471", repository = "service", repository_id = "1494671082" }, bucket_names = { state = "tabp-svc-dev-tfstate-111111111111-ap-northeast-1-an", plan = "tabp-svc-dev-tfplan-111111111111-ap-northeast-1-an", apply = "tabp-svc-dev-tfapply-111111111111-ap-northeast-1-an" }, key_alias_names = { state = "alias/tabp-svc-dev-tfstate", output = "alias/tabp-svc-dev-tfoutput" }, contract_version = "2", state_keys = ["a/terraform.tfstate", "b/terraform.tfstate"], registry_project = "acmesvc" }
  }

  assert {
    condition = [for st in jsondecode(aws_iam_role_policy.service["unlock"].policy).Statement : st.Resource if st.Sid == "UnlockServiceState"] == [["arn:aws:s3:::tabp-svc-dev-tfstate-111111111111-ap-northeast-1-an/a/terraform.tfstate.tflock", "arn:aws:s3:::tabp-svc-dev-tfstate-111111111111-ap-northeast-1-an/b/terraform.tfstate.tflock"]] && [
      for st in jsondecode(aws_iam_policy.service_boundary["backend"].policy).Statement : st.Condition.StringLike["kms:EncryptionContext:aws:s3:arn"] if st.Effect == "Allow" && contains(flatten([st.Action]), "kms:Decrypt")
    ] == [["arn:aws:s3:::tabp-svc-dev-tfapply-111111111111-ap-northeast-1-an/apply/*", "arn:aws:s3:::tabp-svc-dev-tfstate-111111111111-ap-northeast-1-an/a/terraform.tfstate", "arn:aws:s3:::tabp-svc-dev-tfstate-111111111111-ap-northeast-1-an/a/terraform.tfstate.tflock", "arn:aws:s3:::tabp-svc-dev-tfstate-111111111111-ap-northeast-1-an/b/terraform.tfstate", "arn:aws:s3:::tabp-svc-dev-tfstate-111111111111-ap-northeast-1-an/b/terraform.tfstate.tflock"]]
    error_message = "2つの state の key の object と lock の object が、unlock の権限か apply の暗号操作の上限に入っていません。"
  }
}

# 役割ごとの boundary の統制の変更の Deny（サービスの単位の wildcard）は、本リポジトリの apply の role の統制の変更の Deny の列挙を
# すべて包み、どの boundary の Allow の Action にも当たらない（deployment-identity/ADR-0003 決定5）。
run "service_governance_deny" {
  command = plan

  assert {
    condition = alltrue(flatten([for _, b in aws_iam_policy.service_boundary : [
      for d in [for st in jsondecode(b.policy).Statement : st if st.Effect == "Deny" && contains(flatten([st.Action]), "sts:AssumeRoot")] : [
        for orig in one([for st in jsondecode(aws_iam_role_policy.this["apply"].policy).Statement : flatten([st.Action]) if st.Effect == "Deny" && contains(flatten([try(st.Action, [])]), "sts:AssumeRoot")]) :
        anytrue([for pat in flatten([d.Action]) : can(regex("^${replace(replace(pat, ".", "\\."), "*", ".*")}$", orig))])
      ]
    ]]))
    error_message = "サービス基盤の CI の boundary の統制の変更の Deny が、本リポジトリの apply の role の統制の変更の Deny の列挙を包んでいません。"
  }

  assert {
    condition = alltrue(flatten([for _, b in aws_iam_policy.service_boundary : [
      for a in flatten([for st in jsondecode(b.policy).Statement : flatten([st.Action]) if st.Effect == "Allow"]) : [
        for pat in one([for st in jsondecode(b.policy).Statement : flatten([st.Action]) if st.Effect == "Deny" && contains(flatten([st.Action]), "sts:AssumeRoot")]) :
        !can(regex("^${replace(replace(pat, ".", "\\."), "*", ".*")}$", a))
      ]
    ]]))
    error_message = "サービス基盤の CI の boundary の統制の変更の Deny が、その boundary の Allow の Action に当たります。"
  }

  assert {
    condition = length([for _, b in aws_iam_policy.service_boundary : b if length([
      for st in jsondecode(b.policy).Statement : st if st.Effect == "Deny" && contains(flatten([st.Action]), "sts:AssumeRoot") && st.Resource == "*" && !contains(keys(st), "Condition")
    ]) == 1]) == 4
    error_message = "役割ごとの boundary に、統制の変更の Deny（Resource が * で条件の無い文）がちょうど1つずつありません。"
  }
}

run "service_registry_project_same_as_project" {
  command = plan

  variables {
    service = { github = { owner = "acme", owner_id = "182787471", repository = "service", repository_id = "1494671082" }, bucket_names = { state = "tabp-svc-dev-tfstate-111111111111-ap-northeast-1-an", plan = "tabp-svc-dev-tfplan-111111111111-ap-northeast-1-an", apply = "tabp-svc-dev-tfapply-111111111111-ap-northeast-1-an" }, key_alias_names = { state = "alias/tabp-svc-dev-tfstate", output = "alias/tabp-svc-dev-tfoutput" }, contract_version = "2", state_keys = ["service/terraform.tfstate"], registry_project = "tabp" }
  }

  expect_failures = [aws_ssm_parameter.service_contract]
}

