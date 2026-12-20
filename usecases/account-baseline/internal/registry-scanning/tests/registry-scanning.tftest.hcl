mock_provider "aws" {}

variables {
  regions = ["ap-northeast-1", "us-east-1"]
}

run "enhanced_continuous_for_all_repositories_per_region" {
  command = plan

  assert {
    condition     = toset(keys(aws_ecr_registry_scanning_configuration.this)) == var.regions && alltrue([for k, c in aws_ecr_registry_scanning_configuration.this : c.region == k])
    error_message = "registry のスキャンの設定が、渡したリージョンのそれぞれにちょうど1つ置かれていません。"
  }

  assert {
    condition = jsonencode(output.configurations) == jsonencode({
      for r in ["ap-northeast-1", "us-east-1"] : r => {
        # sample:replace-begin
        scan_type = can(regex("(?m)^[ \\t]*inspector_on[ \\t]*=[ \\t]*true[ \\t]*(#.*|//.*)?$", replace(file("main.tf"), "/(?ms)^\\s*/\\*.*?\\*//", ""))) ? "ENHANCED" : "BASIC"
        rules     = [{ scan_frequency = "CONTINUOUS_SCAN", filters = [{ filter = "*", filter_type = "WILDCARD" }] }]
        # sample:replace-with
        # = scan_type = "ENHANCED"
        # = rules     = [{ scan_frequency = "CONTINUOUS_SCAN", filters = [{ filter = "*", filter_type = "WILDCARD" }] }]
        # sample:replace-end
      }
    })
    # sample:replace-begin
    error_message = "registry のスキャンの設定が、切り替え inspector_on の値の scan_type（true なら ENHANCED、false なら BASIC）・継続スキャン・filter * の規則1つになっていません（account-baseline/ADR-0104 決定1 と「このリポジトリの運用」）。"
    # sample:replace-with
    # = error_message = "registry のスキャンの設定が、ENHANCED・継続スキャン・filter * の規則1つになっていません（account-baseline/ADR-0104 決定1）。"
    # sample:replace-end
  }
}

# sample:begin
# このリポジトリの開発に使う組織では、registry の切り替えは organization-baseline の Inspector の切り替えと同じ値で、どちらもちょうど1つの
# literal の代入である（account-baseline/ADR-0104 の「このリポジトリの運用」）。値はテストから読めないので、代入の行の字面から読む。
run "inspector_switch_follows_organization_baseline" {
  command = plan

  assert {
    condition     = alltrue([for c in aws_ecr_registry_scanning_configuration.this : c.scan_type == (can(regex("(?m)^[ \\t]*inspector_on[ \\t]*=[ \\t]*true[ \\t]*(#.*|//.*)?$", replace(file("../../../organization-baseline/internal/organization/policies.tf"), "/(?ms)^\\s*/\\*.*?\\*//", ""))) ? "ENHANCED" : "BASIC")]) && length(regexall("(?m)^[ \\t]*inspector_on[ \\t]*=[ \\t]*(true|false)[ \\t]*(#.*|//.*)?$", replace(file("main.tf"), "/(?ms)^\\s*/\\*.*?\\*//", ""))) == 1 && length(regexall("(?m)^[ \\t]*inspector_on[ \\t]*=[ \\t]*(true|false)[ \\t]*(#.*|//.*)?$", replace(file("../../../organization-baseline/internal/organization/policies.tf"), "/(?ms)^\\s*/\\*.*?\\*//", ""))) == 1 && can(regex("(?m)^[ \\t]*inspector_on[ \\t]*=[ \\t]*true[ \\t]*(#.*|//.*)?$", replace(file("main.tf"), "/(?ms)^\\s*/\\*.*?\\*//", ""))) == can(regex("(?m)^[ \\t]*inspector_on[ \\t]*=[ \\t]*true[ \\t]*(#.*|//.*)?$", replace(file("../../../organization-baseline/internal/organization/policies.tf"), "/(?ms)^\\s*/\\*.*?\\*//", "")))
    error_message = "registry の inspector_on と organization-baseline の inspector_on が、どちらもちょうど1つの bool の literal の代入でないか、値が違います。点検の PR は両方を一緒に変えます。"
  }
}
# sample:end

# home が us-east-1 なら、使うリージョンは1つになる（modules/default-regions）。
run "single_region" {
  command = plan

  variables {
    regions = ["us-east-1"]
  }

  assert {
    condition     = keys(aws_ecr_registry_scanning_configuration.this) == ["us-east-1"] && aws_ecr_registry_scanning_configuration.this["us-east-1"].region == "us-east-1"
    error_message = "リージョンが1つの集合で、そのリージョンにちょうど1つ置かれていません。"
  }
}

run "empty_regions" {
  command = plan

  variables {
    regions = []
  }

  expect_failures = [var.regions]
}
