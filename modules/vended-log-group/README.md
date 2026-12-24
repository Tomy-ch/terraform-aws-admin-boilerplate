# vended-log-group

A general module that creates the receiving end for logs that AWS services write through CloudWatch Logs V2 permissions delivery (delivery source, delivery destination, delivery) (ADR-0102 decisions 12 and 15). One call creates one Log Group, a resource policy that allows the delivery service to write to it, and a delivery destination that targets it. Use it for Log Groups that a sending service writes to through V2 permissions delivery to CloudWatch Logs, such as S3 server access logs, CloudFront standard logs (v2), and ALB / NLB access logs. For a Log Group whose writer is an IAM principal, use [`modules/log-group`](../log-group/README.md).

## What it owns

| resource | Value |
| --- | --- |
| `aws_cloudwatch_log_group` | The same declaration as `modules/log-group` (class `STANDARD`; retention days, key, and deletion protection from inputs; `skip_destroy = false`) |
| `aws_cloudwatch_log_resource_policy` | A policy attached only to this Log Group (`resource_arn`). The single statement below |
| `aws_cloudwatch_log_delivery_destination` | The destination is this Log Group. Created after the resource policy |

| Input | Meaning |
| --- | --- |
| `name` | The name of the Log Group and the delivery destination. 1-60 characters of alphanumerics, `-`, and `_` only (the delivery destination name constraint, `PutDeliveryDestination`). Because `/` is not allowed, a naming convention that separates with `/` does not hold in this module. The delivery destination name is unique within the account (`PutDeliveryDestination`). The calling usecase passes the same value to `users.services.logs` of `modules/kms` |
| `delivery_sources` | The names of the delivery sources allowed to deliver to this Log Group. One or more, 1-60 characters of alphanumerics, `-`, and `_` only (`PutDeliverySource`), no duplicates. Pass the same values as the delivery sources that the sending module places |
| `retention_days`, `kms_key_arn`, `deletion_protection` | Same as `modules/log-group` |

| Output | Consumer |
| --- | --- |
| `log_group_name`, `log_group_arn` | The same values as `modules/log-group`. However, `log_group_arn` and the Resource of the resource policy statement are built from the partition, region, account, and `name` rather than from the resource's `arn`, so the value is known even in a create plan. The resource policy's `resource_arn` references the parent Log Group's `arn` (ADR-0102 decision 18), so it is unknown in a create plan; `plan.log_group` in `conftest/plan` builds the ARN from that reference, the Log Group name, and data read before the plan, and checks it |
| `delivery_destination_arn` | The destination of the `aws_cloudwatch_log_delivery` that the sending module places. It is known only after the resource policy, so a delivery that names it is also created after the resource policy |
| `resource_policy` | The Log Group's resource policy document (JSON). The calling usecase's Unit Test checks the wiring of the accepted delivery sources (`aws:SourceArn`) |

The README of `modules/log-group` owns the lower bound of retention days and the handling of deletion protection.

### Resource policy document

The document is built with `jsonencode` so that tests can verify its content under mocks.

| Sid | Principal | Action | Resource | Condition |
| --- | --- | --- | --- | --- |
| `AWSLogDeliveryWrite` | `delivery.logs.amazonaws.com` | `logs:CreateLogStream`, `logs:PutLogEvents` | `log-stream:*` of this Log Group | `aws:SourceAccount` is the same account; `aws:SourceArn` is the ARN of a delivery source named in `delivery_sources`, in the same account and region |

`aws:SourceArn` is narrowed down to the delivery source name because otherwise a principal that can create deliveries in the same account could write to this Log Group just by creating its own delivery source and a separate delivery destination pointing at this Log Group. `PutDeliveryDestination` accepts the destination ARN as input, and the documentation does not describe any verification of destination ownership. A resource policy applies only to the service principal, so the only thing that stops this is narrowing `aws:SourceArn`. This departs from the example in the CloudWatch Logs documentation (`:*`), and "Deviations from official recommendations" owns that record.

If the Log Group has no resource policy, AWS automatically creates a policy when the principal creating the delivery has the permission. That policy is outside Terraform's management. Creating the delivery destination after the resource policy and exposing its ARN as an output ensures that the sending side's delivery is always created after the resource policy.

## Why there are two modules

This module does not call `modules/log-group`; it holds the same Log Group declaration itself. The resource policy is an attachment that takes the Log Group as its parent, and it is placed in the same module as its parent (ADR-0102 decision 18). Calling `modules/log-group` would put the parent in a different module. Conversely, giving `modules/log-group` a resource policy would attach an unneeded Allow to Log Groups whose writer is an IAM principal, and toggling its presence by input would be the switch that decision 15 refers to. The duplicated declaration is a duplication that ADR-0205 decision 11 permits, and the `tests/` of both modules check from the same viewpoint that the values are the same.

## What it does not own

| Not owned | Where it goes |
| --- | --- |
| Delivery source and delivery | Placed in the module that owns the sending resource (a Bucket, etc.). A delivery source takes the sending resource as its parent (ADR-0102 decision 18) |
| V1 permissions delivery (AWS WAF) | Does not use a delivery destination, and the resource policy has a different shape (account-wide). Revisit when a usecase that needs it starts |
| Route 53 public DNS query logs | Does not use a delivery destination; uses an account-wide resource policy in us-east-1 (`route53.amazonaws.com`). `internal/query-log` of `dns-zone` owns it |
| Destinations other than CloudWatch Logs, such as S3 or Firehose | A different kind of destination. Revisit when a usecase that needs it starts |
| Delivery from another account (`PutDeliveryDestinationPolicy`) | Out of scope (ADR-0301 decision 18) |
| `output_format` of the delivery destination | Not set. The accepted formats are determined by the sending side's log type, and AWS's S3 example also omits it. A general module does not know the sending side's log type |
| Each item of "What it does not own" in `modules/log-group` | Same destination |

## What it does not guarantee

- Each item of "What it does not guarantee" in `modules/log-group` (the key's Key Policy, symmetric key, `kms:DescribeKey`, key disablement, shortening retention days, rejecting `0`, `null`)
- `tests/` checks the resource policy document and the delivery destination's target with a mock apply. This belongs to the Unit Test (ADR-0501 decision 9)
- `tests/contract.tftest.hcl` checks the output names and meanings, and that `log_group_arn` is known at plan time
- `depends_on` owns the ordering in which the resource policy is created after the Log Group and the delivery destination after the resource policy. The ordering does not appear in a mock plan or apply, so no test checks it
- No test verifies that AWS does not automatically create a resource policy, that AWS does not add statements to the Terraform policy, or that not setting `output_format` does not cause a perpetual diff on read-back. Verify it by the plan after the first consumer's CI apply showing `No changes.`, and by `aws logs describe-resource-policies --resource-arn <Log Group の ARN> --policy-scope RESOURCE` returning one entry
- That `aws:SourceArn` carries the delivery source's ARN. The AWS documentation states this only for the S3 and X-Ray destinations. If it is wrong, delivery does not arrive, but this is not visible from `No changes.` in the plan after apply or from the count of resource policies. Verify it by events arriving in the Log Group after the first consumer's delivery is created
- Validation does not check an upper bound on the number of `delivery_sources`. Apply fails when the policy document length limit is hit (5120 characters in the Provider documentation, 51,200 bytes per AWS)
- `plan.log_group` in `conftest/plan` (`PLAN-LOGS-02`, `03`) checks the principal, Condition, Action, and Resource of the resource policy statement on the plan of the reference root. `CI_POLICY_NAMESPACES` decides whether it is applied to the real plan in CI
- Of the four Security tools, three KICS findings (retention days, IAM Access Analyzer, tag) are suppressed. The reasons and withdrawal conditions are held at the top of `main.tf` and `policy.tf`

## Versions

Same as `modules/log-group`. In this module, the version that introduced `resource_arn` on `aws_cloudwatch_log_resource_policy` sets the lower bound.

## Official implementation reference (ADR-0206 decisions 7 and 8)

Reference date: 2026-11-13

- No Registry module published by AWS / HashiCorp for the receiving end of V2 permissions delivery was found
- Primary sources consulted: the AWS Provider v6.70.0 documentation for `aws_cloudwatch_log_resource_policy` and `aws_cloudwatch_log_delivery_destination`; in the Amazon CloudWatch Logs User Guide, [Logs sent to CloudWatch Logs](https://docs.aws.amazon.com/AmazonCloudWatch/latest/logs/AWS-logs-infrastructure-V2-CloudWatchLogs.html) and [Supported log destinations and permissions](https://docs.aws.amazon.com/AmazonCloudWatch/latest/logs/AWS-logs-destinations-table.html), [Logs sent to Amazon S3](https://docs.aws.amazon.com/AmazonCloudWatch/latest/logs/AWS-logs-infrastructure-V2-S3.html) (examples of the bucket policy and the KMS key policy) and [Logs sent to X-Ray](https://docs.aws.amazon.com/AmazonCloudWatch/latest/logs/AWS-logs-infrastructure-V2-XRayTraces.html); in the API Reference, [PutDeliveryDestination](https://docs.aws.amazon.com/AmazonCloudWatchLogs/latest/APIReference/API_PutDeliveryDestination.html) and [PutDeliverySource](https://docs.aws.amazon.com/AmazonCloudWatchLogs/latest/APIReference/API_PutDeliverySource.html); in the Amazon S3 User Guide, [Delivering server access logs to CloudWatch Logs](https://docs.aws.amazon.com/AmazonS3/latest/userguide/sal-cw-enabling.html)

Adopted findings:

- The shape of the resource policy statement (principal, Action, Resource, and the `aws:SourceAccount` and `aws:SourceArn` conditions) follows the example in the CloudWatch Logs documentation. Only the value of `aws:SourceArn` is the delivery source's ARN, following the documentation for the S3 and X-Ray destinations and the KMS key policy example for the S3 destination
- The policy is attached per Log Group with `resource_arn`. Account-wide policies are limited to 10 per region and are shared by all Log Groups
- Multiple delivery sources can share one delivery destination (`PutDeliveryDestination`, the S3 documentation)

Findings not adopted and reasons:

- Bundling policies by the `/aws/vendedlogs/*` prefix: not needed, because Terraform owns a policy per Log Group
- Leaving the resource policy to automatic creation by AWS: the policy would be placed outside Terraform's management

## Deviations from official recommendations (ADR-0207 decision 11)

Every use case that uses this module inherits the following deviation.

| Target | Reason | Origin | Impact (security / availability / cost) | Alternative | Review condition |
| --- | --- | --- | --- | --- | --- |
| Set `aws:SourceArn` in the resource policy to the ARNs of the delivery sources named in `delivery_sources`, rather than `arn:<partition>:logs:<region>:<account>:*` from the example in the CloudWatch Logs destination documentation | Blocks a principal that can create deliveries in the same account from writing to this Log Group from its own delivery source (ADR-0301 decisions 2 and 9) | Not a constraint of a use case but an invariant of this module | Security: blocks writes from delivery sources in the same account that are not named. Availability: if the value carried in `aws:SourceArn` is not the delivery source's ARN, delivery does not arrive ("What it does not guarantee"). Cost: unchanged | The documentation example's `:*` | When the first consumer's delivery does not arrive with the named delivery source's ARN. When AWS documents the value of `aws:SourceArn` for the CloudWatch Logs destination |
