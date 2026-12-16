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
}

override_resource {
  target = aws_s3_bucket.this
  values = {
    id  = "tabp-log-archive-ops-ledger-123456789012-ap-northeast-1-an"
    arn = "arn:aws:s3:::tabp-log-archive-ops-ledger-123456789012-ap-northeast-1-an"
  }
}

variables {
  name          = "tabp-log-archive-ops-ledger"
  kms_key_arn   = "arn:aws:kms:ap-northeast-1:123456789012:key/1234abcd-12ab-34cd-56ef-1234567890ab"
  retention     = { mode = "COMPLIANCE", days = 731 }
  force_destroy = false
  writers = {
    dev           = { plan = ["arn:aws:iam::222222222222:role/tabp-dev-ci-ops-plan"], apply = ["arn:aws:iam::222222222222:role/tabp-dev-ci-ops"] }
    "log-archive" = { apply = ["arn:aws:iam::123456789012:role/tabp-log-archive-ci-ops", "arn:aws:iam::123456789012:role/break-glass/tabp-break-glass"] }
  }
  readers = {
    dev = ["arn:aws:iam::222222222222:role/tabp-dev-ci-ops-verify"]
  }
  access_log_source_name     = "tabp-log-archive-ops-ledger-access-log"
  access_log_destination_arn = "arn:aws:logs:ap-northeast-1:123456789012:delivery-destination:tabp-log-archive-ops-ledger-access-log"
}

run "rejects_upper_case_name" {
  command = plan
  variables {
    name = "Tabp-ops-ledger"
  }
  expect_failures = [var.name]
}

run "rejects_name_ending_with_hyphen" {
  command = plan
  variables {
    name = "tabp-ops-ledger-"
  }
  expect_failures = [var.name]
}

run "rejects_alias_as_key" {
  command = plan
  variables {
    kms_key_arn = "arn:aws:kms:ap-northeast-1:123456789012:alias/tabp-log-archive-ops-ledger"
  }
  expect_failures = [var.kms_key_arn]
}

run "rejects_lower_case_mode" {
  command = plan
  variables {
    retention = { mode = "compliance", days = 365 }
  }
  expect_failures = [var.retention]
}

run "rejects_zero_days" {
  command = plan
  variables {
    retention = { mode = "GOVERNANCE", days = 0 }
  }
  expect_failures = [var.retention]
}

run "rejects_fractional_days" {
  command = plan
  variables {
    retention = { mode = "COMPLIANCE", days = 365.5 }
  }
  expect_failures = [var.retention]
}

run "rejects_days_over_100_years" {
  command = plan
  variables {
    retention = { mode = "COMPLIANCE", days = 36501 }
  }
  expect_failures = [var.retention]
}

run "accepts_days_at_100_years" {
  command = plan
  variables {
    retention = { mode = "COMPLIANCE", days = 36500 }
  }
}

run "rejects_source_name_with_slash" {
  command = plan
  variables {
    access_log_source_name = "tabp/access-log"
  }
  expect_failures = [var.access_log_source_name]
}

run "rejects_log_group_as_destination" {
  command = plan
  variables {
    access_log_destination_arn = "arn:aws:logs:ap-northeast-1:123456789012:log-group:tabp-log-archive-ops-ledger-access-log"
  }
  expect_failures = [var.access_log_destination_arn]
}
