mock_provider "aws" {
  # attachment の policy_arn は ARN の形を検証するので、mock の policy の ARN を ARN の形にする。
  mock_resource "aws_iam_policy" {
    defaults = { arn = "arn:aws:iam::123456789012:policy/mock" }
  }
  # state_key_arn の precondition は、鍵の ARN を data source の partition・region・account と比べる。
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

mock_provider "aws" {
  alias = "security"

  # 値を与える理由は、上の無名の mock_provider "aws" と同じ。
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

mock_provider "aws" {
  alias = "log_archive"

  # 値を与える理由は、上の無名の mock_provider "aws" と同じ。
  mock_resource "aws_iam_policy" {
    defaults = { arn = "arn:aws:iam::222222222222:policy/mock" }
  }
  mock_data "aws_caller_identity" {
    defaults = { account_id = "222222222222" }
  }
  mock_data "aws_region" {
    defaults = { region = "ap-northeast-1" }
  }
  mock_data "aws_partition" {
    defaults = { partition = "aws" }
  }
}

mock_provider "aws" {
  alias = "sandbox"

  # 値を与える理由は、上の無名の mock_provider "aws" と同じ。
  mock_resource "aws_iam_policy" {
    defaults = { arn = "arn:aws:iam::333333333333:policy/mock" }
  }
  mock_data "aws_caller_identity" {
    defaults = { account_id = "333333333333" }
  }
  mock_data "aws_region" {
    defaults = { region = "ap-northeast-1" }
  }
  mock_data "aws_partition" {
    defaults = { partition = "aws" }
  }
}

mock_provider "aws" {
  alias = "dev"

  # 値を与える理由は、上の無名の mock_provider "aws" と同じ。
  mock_resource "aws_iam_policy" {
    defaults = { arn = "arn:aws:iam::444444444444:policy/mock" }
  }
  mock_data "aws_caller_identity" {
    defaults = { account_id = "444444444444" }
  }
  mock_data "aws_region" {
    defaults = { region = "ap-northeast-1" }
  }
  mock_data "aws_partition" {
    defaults = { partition = "aws" }
  }
}

mock_provider "aws" {
  alias = "stg"

  # 値を与える理由は、上の無名の mock_provider "aws" と同じ。
  mock_resource "aws_iam_policy" {
    defaults = { arn = "arn:aws:iam::555555555555:policy/mock" }
  }
  mock_data "aws_caller_identity" {
    defaults = { account_id = "555555555555" }
  }
  mock_data "aws_region" {
    defaults = { region = "ap-northeast-1" }
  }
  mock_data "aws_partition" {
    defaults = { partition = "aws" }
  }
}

mock_provider "aws" {
  alias = "prd"

  # 値を与える理由は、上の無名の mock_provider "aws" と同じ。
  mock_resource "aws_iam_policy" {
    defaults = { arn = "arn:aws:iam::666666666666:policy/mock" }
  }
  mock_data "aws_caller_identity" {
    defaults = { account_id = "666666666666" }
  }
  mock_data "aws_region" {
    defaults = { region = "ap-northeast-1" }
  }
  mock_data "aws_partition" {
    defaults = { partition = "aws" }
  }
}

# role の ARN は plan では決まらないので、mock の apply で見る。
run "reference_roles" {
  command = apply

  assert {
    condition = length(toset([
      module.deployment_identity.plan_role_arn,
      module.deployment_identity.apply_role_arn,
      module.deployment_identity.apply_identity_role_arn,
      module.deployment_identity.unlock_identity_role_arn,
      module.deployment_identity.unlock_role_arn,
    ])) == 5
    error_message = "reference の値から5つの role が組まれていません。"
  }
  # dev・stg・prd・sandbox だけが、サービス基盤の CI の3つの role と引き渡しの値を持つ（deployment-identity/ADR-0003 決定9）。
  assert {
    condition = {
      sandbox                      = module.deployment_identity_sandbox.service_role_arns
      dev                          = module.deployment_identity_dev.service_role_arns
      stg                          = module.deployment_identity_stg.service_role_arns
      prd                          = module.deployment_identity_prd.service_role_arns
      } == { for e, a in { sandbox = "333333333333", dev = "444444444444", stg = "555555555555", prd = "666666666666" } : e => {
        for k in ["plan", "apply", "unlock"] : k => "arn:aws:iam::${a}:role/tabp-${e}-ci-service-${k}"
    } }
    error_message = "払い出しの4つの env の instance に、サービス基盤の CI の3つの role がそろっていません。"
  }

  assert {
    condition = alltrue([for o in [
      module.deployment_identity.service_role_arns, module.deployment_identity.service_handoff,
      module.deployment_identity_security.service_role_arns, module.deployment_identity_security.service_handoff,
      module.deployment_identity_log_archive.service_role_arns, module.deployment_identity_log_archive.service_handoff,
    ] : o == null]) && alltrue([for o in [module.deployment_identity_sandbox.service_handoff, module.deployment_identity_dev.service_handoff, module.deployment_identity_stg.service_handoff, module.deployment_identity_prd.service_handoff] : o != null])
    error_message = "管理・security・log-archive の instance にサービス基盤の CI の role か引き渡しの値があるか、払い出しの4つの env の instance に引き渡しの値がありません。"
  }
}
