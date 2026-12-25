# log-group

A general module that creates a CloudWatch Logs Log Group in a form that always has a retention period and key encryption (ADR-0102 decision 12 and 15). One call creates one Log Group. Use it for a Log Group whose writer is an IAM principal (ECS awslogs, CloudTrail, VPC Flow Logs, and so on). For a Log Group that an AWS service writes through CloudWatch Logs V2 permissions delivery, use [`modules/vended-log-group`](../vended-log-group/README.md).

## What it owns

| resource | Value |
| --- | --- |
| `aws_cloudwatch_log_group` | class `STANDARD`; retention period, key and deletion protection come from inputs; `skip_destroy = false`. It has no tags |

| Input | Meaning |
| --- | --- |
| `name` | The Log Group name. Only alphanumerics and `.` `-` `_` `/` `#`, 1-512 characters, and it does not start with `aws/` (CloudWatch Logs `CreateLogGroup`). The key's Key Policy names the Log Group by name, so the calling usecase passes the same value to `users.services.logs` of `modules/kms` |
| `retention_days` | The number of days to keep logs. Limited to values of 365 or more that CloudWatch Logs accepts (365, 400, 545, 731, 1096, 1827, 2192, 2557, 2922, 3288, 3653). It does not accept `0` (never expire) |
| `kms_key_arn` | The ARN of the key used to encrypt logs. It accepts only a key in the same partition, region and account as the Log Group (rejected at plan). It does not accept an alias ARN or a multi-Region key |
| `deletion_protection` | Whether to refuse deletion of the Log Group. It has no default value |

| Output | Consumer |
| --- | --- |
| `log_group_name` | Settings that point to a Log Group by name, such as ECS `awslogs-group` |
| `log_group_arn` | The usecase output contract "log location", and the Resource of the writer's IAM. It is the form without the `:*` the API appends; for Actions on log streams, append `<arn>:log-stream:*` |

The retention period is limited to 365 or more to match the default parameter of AWS Security Hub CloudWatch.16 (`minRetentionTime` 365) and Checkov CKV_AWS_338. The CloudWatch.16 value is a parameter the user can change, and it is not the only recommended value. The lower bound does not fix the retention period; it narrows the allowed set, and which value of 365 or more to choose remains the user's requirement (ADR-0207 decision 8 and 13). A usecase that needs retention shorter than 365 days is outside this module's responsibility ("What it does not own").

To turn a Log Group whose deletion protection was once set to `true` back to `false`, set the input to `false`. The Provider does not remove the protection when the argument is removed (the Provider's `aws_cloudwatch_log_group` documentation). This module always passes the value, so a change to the input reaches the resource as is.

## What it does not own

| Not owned | Where it goes |
| --- | --- |
| Retention shorter than 365 days | Out of scope (ADR-0102 decision 5 and 7). A usecase that needs it places the whole Log Group in `internal/` as a deviation and carries the ADR-0207 decision 11 record |
| `aws_cloudwatch_log_subscription_filter` | This general module does not own subscriptions. A usecase that needs a subscription places both the Log Group and the Subscription Filter in `internal/` (ADR-0102 decision 15 and 18) |
| `aws_cloudwatch_log_metric_filter`, `aws_cloudwatch_log_index_policy`, `aws_cloudwatch_log_stream` | A usecase that needs them places them in `internal/` together with the Log Group (ADR-0102 decision 15 and 18) |
| `aws_cloudwatch_log_data_protection_policy` | What counts as sensitive differs per usecase; if a general module owned it, it would become an input switch or an input that takes identifiers in the AWS representation (ADR-0102 decision 15, ADR-0204 decision 2). A usecase that needs it places it in `internal/` together with the Log Group |
| `aws_cloudwatch_log_resource_policy` | A Log Group that an AWS service writes uses `modules/vended-log-group`. An account-level policy (`policy_name`) is not placed (it is a shared resource limited to 10 per region and has no parent) |
| Classes other than `STANDARD` (`INFREQUENT_ACCESS`, `DELIVERY`, `ESSENTIALS`) | Some features such as Subscription Filters are unavailable, or retention is fixed at 1 or 2 days. The class cannot be changed after creation |
| A Log Group in another region | It is created in the region of the calling provider. It has no `region` input (`make egress-check` requires a block's `region` to be a literal). The Route 53 public DNS query log (us-east-1) is owned by `internal/query-log` of `dns-zone` |
| Preventing a service from implicitly creating a Log Group (ECS `awslogs-create-group` and so on) | An invariant of the writer's module (ECS, IAM role) |

## What it does not guarantee

- That the key's Key Policy allows this Log Group to the CloudWatch Logs service with the encryption context. This module cannot check it. The match between `name` and `users.services.logs` is checked by the calling usecase's tests
- That the key is a symmetric key (it cannot be determined from the ARN)
- That the principal calling `CreateLogGroup` needs `kms:DescribeKey` on the key (CloudWatch Logs encryption documentation). It is a concern of the calling principal's IAM
- That disabling or deleting the key makes CloudWatch Logs unable to read logs encrypted with that key
- That shortening the retention period deletes old logs. No check stops this
- Values derived from inputs (class, `skip_destroy`, retention period, key, deletion protection, validation and precondition) are checked by `tests/` with mock plan and apply. They belong to the Unit Test (ADR-0501 decision 9)
- Rejecting a retention period of `0` (never expire) is done by validation, `tests/`, and `plan.log_group` (`PLAN-LOGS-01`) of `conftest/plan` applied to the plan of the reference root. The Security tools do not check `0`, because KICS ef0b316a is suppressed (Checkov CKV_AWS_66 and CKV_AWS_338 pass `0`). Whether it is applied to the real CI plan is decided by `CI_POLICY_NAMESPACES`
- A run that passes `null` cannot be accepted by `expect_failures`, so removing `nullable = false` does not make tests fail
- No test confirms creation, read-back and destruction in real AWS. They are confirmed by the first consumer's CI apply and the subsequent CI plan showing `No changes.`
- Of the four Security tools, three KICS findings (retention period, IAM Access Analyzer, tags) are suppressed. The reasons and withdrawal conditions are held at the top of `main.tf`

## Versions

- `versions.tf` declares the lower bound of the AWS Provider derived from the arguments and behavior this module uses (ADR-0205 decision 7). The version that introduced `deletion_protection_enabled` of `aws_cloudwatch_log_group` sets the lower bound. The version used for tests is held by the canonical source in `providers/`
- Terraform is `>= 1.7.0, < 2.0.0`. The lower bound is the requirement of `mock_provider`, which the tests use

## Official implementation reference (ADR-0206 decisions 7 and 8)

Reference date: 2026-11-13

- No Log Group Registry module with HashiCorp as publisher was found (results such as `https://registry.terraform.io/v1/modules/search?q=cloudwatch&provider=aws` have no namespace `hashicorp`). As one with AWS as publisher, `aws-ia/cloudwatch-log-group` v1.0.1 was read
- Primary sources consulted: the `aws_cloudwatch_log_group` documentation of AWS Provider v6.70.0, [CreateLogGroup](https://docs.aws.amazon.com/AmazonCloudWatchLogs/latest/APIReference/API_CreateLogGroup.html) in the Amazon CloudWatch Logs API Reference, [Encrypt log data using AWS KMS](https://docs.aws.amazon.com/AmazonCloudWatch/latest/logs/encrypt-log-data-kms.html) in the Amazon CloudWatch Logs User Guide, and [CloudWatch.16](https://docs.aws.amazon.com/securityhub/latest/userguide/cloudwatch-controls.html) of AWS Security Hub

Adopted findings:

- Make the key a required input with no default value (`aws-ia/cloudwatch-log-group`)
- Place the key in the same region as the Log Group (the CloudWatch Logs service principal operates in the same region as the key)
- State the class explicitly. Even when it equals the API default, it cannot be changed after creation, so the value stays in the declaration (ADR-0207 decision 5)

Findings not adopted and reasons:

- The default retention `0` (never expire) of `aws-ia/cloudwatch-log-group`: it violates the rule to state the retention period explicitly and not choose never-expire ([ADR-0207](../../docs/adr/0207-default-value-policy.md) decision 18)
- `name_prefix` of the same module: the Provider appends a random suffix, so it cannot match the name passed to the Key Policy
- The IAM role of the same module and its policy with Resource `"*"` including `logs:CreateLogGroup`: it violates least privilege and allows implicit creation of the Log Group (ADR-0301 decision 8 and 9)
- The string input for the Service principal and the `tags` map input of the same module: they become inputs that take the AWS representation as is (ADR-0204 decision 2 and 5)
- CloudWatch Logs' "a separate key per Log Group": the consumer decides the unit of keys. This module does not decide the unit

## Deviations from official recommendations (ADR-0207 decision 11)

None.
