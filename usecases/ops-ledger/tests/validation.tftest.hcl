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

variables {
  project                   = "tabp"
  env                       = "log-archive"
  retention_days            = 365
  access_log_retention_days = 365
  writers                   = { dev = { apply = ["arn:aws:iam::222222222222:role/tabp-dev-ci-ops"] } }
}

run "rejects_env_outside_log_archive" {
  command = plan
  variables {
    env = "dev"
  }
  expect_failures = [var.env]
}

run "rejects_env_sandbox" {
  command = plan
  variables {
    env = "sandbox"
  }
  expect_failures = [var.env]
}

run "rejects_retention_below_365" {
  command = plan
  variables {
    retention_days = 364
  }
  expect_failures = [var.retention_days]
}

run "rejects_retention_above_3653" {
  command = plan
  variables {
    retention_days = 3654
  }
  expect_failures = [var.retention_days]
}

run "rejects_empty_writers" {
  command = plan
  variables {
    writers = {}
  }
  expect_failures = [var.writers]
}

run "rejects_env_with_no_writer" {
  command = plan
  variables {
    writers = { dev = {} }
  }
  expect_failures = [var.writers]
}

run "rejects_writer_that_is_not_a_role" {
  command = plan
  variables {
    writers = { dev = { apply = ["arn:aws:iam::222222222222:root"] } }
  }
  expect_failures = [var.writers]
}

run "rejects_writer_with_wildcard" {
  command = plan
  variables {
    writers = { dev = { apply = ["arn:aws:iam::222222222222:role/tabp-dev-ci-*"] } }
  }
  expect_failures = [var.writers]
}

run "rejects_writer_env_with_upper_case" {
  command = plan
  variables {
    writers = { Dev = { apply = ["arn:aws:iam::222222222222:role/tabp-dev-ci-ops"] } }
  }
  expect_failures = [var.writers]
}

run "rejects_reader_env_with_upper_case" {
  command = plan
  variables {
    readers = { Dev = ["arn:aws:iam::222222222222:role/tabp-dev-ops-reader"] }
  }
  expect_failures = [var.readers]
}

run "rejects_reader_env_with_no_role" {
  command = plan
  variables {
    readers = { dev = [] }
  }
  expect_failures = [var.readers]
}

run "rejects_reader_that_is_not_a_role" {
  command = plan
  variables {
    readers = { dev = ["arn:aws:iam::222222222222:user/u"] }
  }
  expect_failures = [var.readers]
}

run "rejects_project_with_hyphen" {
  command = plan
  variables {
    project = "ta-bp"
  }
  expect_failures = [var.project]
}

run "rejects_project_with_cloud_word" {
  command = plan
  variables {
    project = "tabpaws"
  }
  expect_failures = [var.project]
}


run "accepts_role_with_path" {
  command = plan
  variables {
    writers = { dev = { apply = ["arn:aws:iam::222222222222:role/break-glass/tabp-break-glass"] } }
  }
}

run "rejects_same_role_as_plan_and_apply" {
  command = plan
  variables {
    writers = { dev = { plan = ["arn:aws:iam::222222222222:role/r"], apply = ["arn:aws:iam::222222222222:role/r"] } }
  }
  expect_failures = [var.writers]
}

run "rejects_same_role_in_two_envs" {
  command = plan
  variables {
    writers = { dev = { apply = ["arn:aws:iam::222222222222:role/r"] }, stg = { apply = ["arn:aws:iam::222222222222:role/r"] } }
  }
  expect_failures = [var.writers]
}

run "accepts_reader_in_ledger_account" {
  command = plan
  variables {
    readers = { "log-archive" = ["arn:aws:iam::123456789012:role/tabp-log-archive-ci-ops-verify"] }
  }
}

run "accepts_local_writers_with_path" {
  command = plan
  variables {
    local_writers = { dev = ["arn:aws:iam::222222222222:role/break-glass/tabp-break-glass"], "log-archive" = ["arn:aws:iam::123456789012:role/break-glass/tabp-break-glass"] }
  }
}

run "rejects_local_writer_env_with_upper_case" {
  command = plan
  variables {
    local_writers = { Dev = ["arn:aws:iam::222222222222:role/break-glass/tabp-break-glass"] }
  }
  expect_failures = [var.local_writers]
}

run "rejects_local_writer_env_with_no_role" {
  command = plan
  variables {
    local_writers = { dev = [] }
  }
  expect_failures = [var.local_writers]
}

run "rejects_local_writer_that_is_not_a_role" {
  command = plan
  variables {
    local_writers = { dev = ["arn:aws:iam::222222222222:root"] }
  }
  expect_failures = [var.local_writers]
}

run "rejects_local_writer_with_wildcard" {
  command = plan
  variables {
    local_writers = { dev = ["arn:aws:iam::222222222222:role/break-glass/*"] }
  }
  expect_failures = [var.local_writers]
}

run "rejects_same_local_writer_in_two_envs" {
  command = plan
  variables {
    local_writers = { dev = ["arn:aws:iam::222222222222:role/break-glass/tabp-break-glass"], stg = ["arn:aws:iam::222222222222:role/break-glass/tabp-break-glass"] }
  }
  expect_failures = [var.local_writers]
}
