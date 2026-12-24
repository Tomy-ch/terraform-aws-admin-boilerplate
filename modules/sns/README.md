# sns

A general module that holds an encrypted SNS Topic and its Topic Policy (ADR-0102 decisions 12 and 15). One call creates one Topic and one Topic Policy document. Only AWS services in the same account and roles in the same account granted `sns:Publish` through IAM can publish to the Topic, and it has no opening for publishing from other accounts.

## What it owns

| resource | Value |
| --- | --- |
| `aws_sns_topic` | A standard Topic (not FIFO), encryption with a customer managed key, signature v2 (SHA256), `tracing_config = "PassThrough"`. It has no inline `policy`, `delivery_policy`, `display_name`, delivery status logging role or tags |
| `aws_sns_topic_policy` | The document below |

| Input | Meaning |
| --- | --- |
| `name` | The Topic name. 1-256 characters of alphanumerics, `_` and `-` only (FIFO `.fifo` is not accepted). The calling usecase builds the first half `<project>-<env>-<purpose>`, and the usecase's tests pin its shape |
| `kms_key_arn` | The ARN of the key used for encryption. It accepts only a key ARN, and does not accept alias ARNs, `alias/aws/sns` or multi-Region keys. Only a key in the same partition, Region and account as the Topic is accepted (it fails at plan if the key ARN is known at plan, otherwise at apply) |
| `publishers` | AWS services in the same account that publish to the Topic. Chosen from `budgets`, `cloudwatch`, `costalerts` and `events`. Empty is accepted (a Topic that only roles publish to) |
| `publisher_name_prefix` | The name prefix of senders (CloudWatch alarms, EventBridge rules, Budgets budgets) allowed to notify the Topic (the calling usecase passes `<project>-`). 63 characters or fewer of alphanumerics, `_` and `-` only, ending with `-` (leaving at least one character besides the prefix within the rule name limit of 64 characters). It is required when `publishers` includes any of `budgets`, `cloudwatch` or `events`, and is not passed when it does not (precondition). `costalerts` is not limited by name. The Policy Test requires the value to be the first element of the Topic name (`<project>`) followed by `-` |

| Output | Consumer |
| --- | --- |
| `topic_arn` | Senders (alarm notification targets, EventBridge rule and Scheduler targets, Budgets and Cost Anomaly Detection notification targets), subscribers, and the Resource of `sns:Publish` in role IAM. It is built from the partition, Region, account and `name`, so its value is known even in the creation plan (`conftest/plan` can read the destination in the creation plan). It is resolved after the Topic Policy is replaced (`depends_on`), so that senders do not use the Topic while it has the default Topic Policy |

`modules/kms` holds the key's Key Policy. The calling usecase passes the same `name` and `publishers` to `users.services.sns` of `modules/kms`, and the publishing roles to `users.roles[*]` (`via = "sns"`, with `name` in `topics`). The key permissions required for Topic encryption are needed by the publishing side (service principals and roles), not by SNS, which encrypts the Topic (Amazon SNS Developer Guide "Managing Amazon SNS encryption keys and costs").

### Topic Policy document

The document is built with `jsonencode` so that tests can check its contents under mocks. `Resource` is the Topic ARN the module builds from `name`, and is known at plan. No statement is emitted for a service not in `publishers`.

| Sid | Effect | Principal | Action | Condition |
| --- | --- | --- | --- | --- |
| `DenyInsecureTransport` | Deny | `"*"` | `sns:Publish` | `Bool aws:SecureTransport = "false"` |
| `DenyBudgetsPublishFromOtherBudgets` (when `budgets` is included) | Deny | `budgets.amazonaws.com` | `sns:Publish` | `ArnNotLike aws:SourceArn = arn:<partition>:budgets::<account>:budget/<publisher_name_prefix>*` (the same account as the Topic. Budget ARNs have no Region) |
| `DenyCloudWatchPublishFromOtherAlarms` (when `cloudwatch` is included) | Deny | `cloudwatch.amazonaws.com` | `sns:Publish` | `ArnNotLike aws:SourceArn = arn:<partition>:cloudwatch:<region>:<account>:alarm:<publisher_name_prefix>*` (the same Region and account as the Topic) |
| `DenyEventsPublishFromOtherRules` (when `events` is included) | Deny | `events.amazonaws.com` | `sns:Publish` | `ArnNotLike aws:SourceArn = arn:<partition>:events:<region>:<account>:rule/<publisher_name_prefix>*` (the same Region and account as the Topic) |
| `AllowBudgetsPublish` | Allow | `budgets.amazonaws.com` | `sns:Publish` | `StringEquals aws:SourceAccount` set to the Topic's account |
| `AllowCloudWatchPublish` | Allow | `cloudwatch.amazonaws.com` | Same as above | Same as above |
| `AllowCostAlertsPublish` | Allow | `costalerts.amazonaws.com` (Cost Anomaly Detection) | Same as above | Same as above |
| `AllowEventsPublish` | Allow | `events.amazonaws.com` | Same as above | Same as above |

`sns:Publish` for IAM roles is not written in the Topic Policy. IAM principals in the same account can publish with the identity policy's permission alone. The Allows in the Topic Policy are for service principals only.

## What it does not own yet

Everything else is added in the same shape (an input value or attribute, and its statement) when the consumer that uses it starts.

| What to add | Consumer that adds it |
| --- | --- |
| Subscriptions to SQS and their DLQ (`redrive_policy`) | realtime-delivery ([Tomy-ch/terraform-aws-service-boilerplate#47](https://github.com/Tomy-ch/terraform-aws-service-boilerplate/issues/47)), email-delivery ([Tomy-ch/terraform-aws-service-boilerplate#48](https://github.com/Tomy-ch/terraform-aws-service-boilerplate/issues/48)) |
| Publishing from SES configuration sets | email-delivery ([Tomy-ch/terraform-aws-service-boilerplate#48](https://github.com/Tomy-ch/terraform-aws-service-boilerplate/issues/48)) |
| Sending to `sms-voice` and platform applications | sms-push-delivery ([Tomy-ch/terraform-aws-service-boilerplate#50](https://github.com/Tomy-ch/terraform-aws-service-boilerplate/issues/50)) |
| email and https subscriptions | The consumer that needs them. Unconfirmed subscriptions remain in AWS on destroy (the NOTE of `aws_sns_topic_subscription` in the AWS Provider), and there is no means to check delivery and continued subscription |
| Delivery status logging (`*_failure_feedback_role_arn` and its role) | The consumer that needs it. The daily heartbeat of ops-notification checks the liveness of the path |
| Topics in another region such as us-east-1 | The consumer that needs a Topic in that region holds it in `internal/`. This module creates the Topic in the region of the provider it is called with, and has no `region` input ([ADR-0208](../../docs/adr/0208-us-east-1-resources-by-region-argument.md) decision 2). `ops-notification` holds the us-east-1 notification Topic |

## What it does not own

- message data protection policy (`aws_sns_topic_data_protection_policy`): it is not offered to new customers from 2026-04-30 (Amazon SNS "message data protection availability change"). Keeping sensitive values out of notification bodies is the sender's responsibility
- Publishing from other accounts: a Topic is placed in each account, and nothing is sent across accounts
- FIFO Topics

## What it does not guarantee

- `tests/` checks values derived from inputs (the Topic's fixed values, the Topic Policy document, validations and preconditions, outputs) with mock plan and apply. They belong to Unit Test (ADR-0501 decision 9). Not writing the inline `policy` of `aws_sns_topic` is not checked by tests, because its value is not known in the mock plan
- `plan.sns_topic_policy` (`PLAN-SNS-*`) of `conftest/plan` checks the security invariants of the Topic Policy document on the plan of the `ops-notification` reference root: the TLS Deny, that Allow Principals are service principals, that Allow Actions are only `sns:Publish`, that conditions are fixed values of the own account, that there is one Topic Policy per Topic, and that when CloudWatch, EventBridge or Budgets is allowed, there is exactly one Deny for that sender principal rejecting alarms, rules and budgets outside the prefix formed by the first element of the Topic name (project) followed by `-` (`PLAN-SNS-06`). `plan.input` (`PLAN-INPUT-09`) checks that the inline `policy` is not written, and `plan.stateful_protection` checks that deleting and replacing the Topic is rejected
- That the Topic Policy and the key's Key Policy name the same senders is outside the module boundary (the calling usecase passes the same values to both). For `ops-notification`, `plan.ops_notification` (`PLAN-NOTIFY-01`) checks it
- `plan.metric_alarm_actions` (`PLAN-ALARM-02`) checks that the names of alarms notifying the Topic start with the Deny prefix, on the real plans of the workload roots that apply that namespace (security, log-archive), for alarms whose Topic Policy is in the same plan. It fails when the destination Topic is in the same plan (identified by name in a creation plan) but the CloudWatch Deny prefix cannot be read from its Topic Policy. It does not check alarms of other roots or alarms whose Topic is held in another root
- `plan.sns_sender_names` (`PLAN-SNSNAME-01`, `02`) checks that the names of budgets notifying the Topic and the names of rules of EventBridge targets that have the Topic as destination start with the respective sender's Deny prefix, on the CI real plans of every workload root, for budgets and targets whose Topic Policy is in the same plan. It compares only against the Topic Policy in the same plan file, and fails when the destination Topic is in the same plan but that sender's Deny prefix cannot be read from its Topic Policy. It does not check senders whose Topic is held in another root. The `*` in the Deny's `rule/<prefix>*` spans `/`, so the Topic Policy alone cannot limit names of rules on another event bus (`rule/<bus>/<name>`). `PLAN-SNSNAME-02` limits targets in the same plan to the default bus
- When `aws_sns_topic_policy` is destroyed, the Provider writes back the default Topic Policy (a document that allows `SNS:Publish`, `SNS:Subscribe`, `SNS:SetTopicAttributes` and others with `Principal {"AWS":"*"}` and `AWS:SourceOwner`) (`internal/service/sns/topic_policy.go` of the AWS Provider). Between Topic creation and Topic Policy replacement, the Topic also has the default Topic Policy. No test checks that the `depends_on` of `topic_arn` makes senders be created after the replacement, because order does not appear in mock plan and apply
- The following have not been confirmed against real AWS
  - That publishing from CloudWatch, EventBridge, Budgets, Cost Anomaly Detection and EventBridge Scheduler roles is not rejected by the Topic Policy and the key's Key Policy
  - That publishing not over TLS is rejected
  - That Security Hub SNS.4 judges this Topic Policy as not allowing public access. Conditions with only fixed values are considered non-public (AWS Config `sns-topic-no-public-access`), but the treatment of `Principal "*"` in a Deny could not be fully determined from the documentation
- The CloudWatch Deny looks only at the alarm name. A principal that can create an alarm whose name starts with the prefix can notify the Topic. Alarms with non-ASCII names are a case in which the official documentation says to limit with `aws:SourceAccount` alone without `aws:SourceArn`, and they can be rejected by this Deny (Preventing confused deputy security issues in Amazon CloudWatch User Guide "Notifying users on alarm changes")
- That CloudWatch puts the alarm ARN in publish requests as `aws:SourceArn` rests only on the wording of the documentation ("The value of aws:SourceArn must be the ARN of the alarm that is sending notifications.") and has not been confirmed against real AWS. If it is absent, the negated operator evaluates true and the Deny rejects even notifications from legitimate alarms
- Neither documentation shows that Budgets and EventBridge put `aws:SourceArn` in publish requests, or its form (`arn:<partition>:budgets::<account>:budget/<name>` and `arn:<partition>:events:<region>:<account>:rule/<name>`), and there is no check confirming it against real AWS, including when sending to an encrypted Topic (Key Policy in the modules/kms shape). If it is absent, the negated operator evaluates true and the Deny rejects even legitimate notifications
- The Deny looks only at budget and rule names. A principal that can create a budget or rule whose name starts with the prefix can notify the Topic
- That Security Hub SNS.4 judges a Topic Policy with the CloudWatch Deny (a wildcard in `ArnNotLike`) as not allowing public access. SNS.4 says it "doesn't evaluate policy conditions that use wildcard characters or variables", and the Allow conditions remain fixed values, but the treatment of the Deny could not be fully determined from the documentation. After promotion to security, confirm it by reading the SNS.4 finding for security's ops-notification Topic
- Service principal values in partitions other than `aws` have not been confirmed
- The findings of the four Security tools, and the reasons and withdrawal conditions of their suppressions, are held at the top of `main.tf` and `policy.tf`

## Versions

- `versions.tf` declares the AWS Provider lower bound derived from the arguments and behavior this module uses (ADR-0205 decision 7). Every argument and behavior used exists since the first 6.x release. The canonical in `providers/` holds the version used for tests
- Terraform is `>= 1.7.0, < 2.0.0`. The lower bound is the requirement of `mock_provider`, which the tests use

## Official implementation reference (ADR-0206 decisions 7 and 8)

Reference date: 2026-11-19, AWS Provider v6.70.0

- No SNS Registry module published by AWS / HashiCorp was found (the results of `https://registry.terraform.io/v1/modules/search?q=sns&provider=aws&limit=50` contain no namespace `aws-ia`, `hashicorp`, `aws` or `aws-samples`)
- Primary sources referenced: the documentation of `aws_sns_topic`, `aws_sns_topic_policy` and `aws_sns_topic_subscription` and `internal/service/sns/topic_policy.go` in AWS Provider v6.70.0; the Amazon SNS Developer Guide ([Managing Amazon SNS encryption keys and costs](https://docs.aws.amazon.com/sns/latest/dg/sns-key-management.html), [Setting up Amazon SNS topic encryption](https://docs.aws.amazon.com/sns/latest/dg/sns-enable-encryption-for-topic.html), [Amazon SNS security best practices](https://docs.aws.amazon.com/sns/latest/dg/sns-security-best-practices.html), [Verifying the signatures of Amazon SNS messages](https://docs.aws.amazon.com/sns/latest/dg/sns-verify-signature-of-message.html), [Amazon SNS message data protection availability change](https://docs.aws.amazon.com/sns/latest/dg/sns-message-data-protection-availability-change.html)); the Amazon CloudWatch User Guide ([Notifying users on alarm changes](https://docs.aws.amazon.com/AmazonCloudWatch/latest/monitoring/Notify_Users_Alarm_Changes.html)); the Amazon EventBridge User Guide ([Using resource-based policies](https://docs.aws.amazon.com/eventbridge/latest/userguide/eb-use-resource-based.html)); AWS Cost Management ([Creating an Amazon SNS topic for budget notifications](https://docs.aws.amazon.com/cost-management/latest/userguide/budgets-sns-policy.html), [Creating an Amazon SNS topic for anomaly notifications](https://docs.aws.amazon.com/cost-management/latest/userguide/ad-SNS.html)); AWS Security Hub ([controls for Amazon SNS](https://docs.aws.amazon.com/securityhub/latest/userguide/sns-controls.html)); AWS Config ([sns-topic-no-public-access](https://docs.aws.amazon.com/config/latest/developerguide/sns-topic-no-public-access.html))

Security Hub controls compared against:

| Control | How this module treats it |
| --- | --- |
| SNS.4 (AWS Foundational Security Best Practices. The Topic Policy does not allow public access) | Emit no Allow with `Principal "*"`, and make Allow conditions fixed values only |
| SNS.1 (encryption at rest with KMS. An AWS managed key also satisfies it) | A customer managed key is required. This is stronger than the control |
| SNS.3 (tags) | It has no tags. Tags are attached only through the common single input (ADR-0204 decision 5). SNS.3 is not part of the AWS Foundational Security Best Practices standard. The SNS items of the CIS AWS Foundations Benchmark have not been confirmed |

Adopted findings:

- Encrypt Topics that AWS services publish to with a customer managed key, and allow `kms:GenerateDataKey*` and `kms:Decrypt` to the publishing side (the key side is `modules/kms`)
- A Deny rejecting publishing not over TLS (the same shape as the example in Amazon SNS security best practices)
- Signature v2 (SHA256). The API default is v1 (SHA1)
- Place no Allow with `Principal "*"`. Limit service principal permissions with `aws:SourceAccount` (do not use `aws:SourceOwner`)
- Hold the Topic Policy in `aws_sns_topic_policy`, and do not use it together with the inline `policy`
- Limit CloudWatch, EventBridge and Budgets senders to alarms, rules and budgets whose names start with `publisher_name_prefix`. The limitation is held not in the Allow but in a Deny with `ArnNotLike aws:SourceArn` ("Deviations from official recommendations" below)
- Limit Cost Anomaly Detection (`costalerts.amazonaws.com`) with `aws:SourceAccount` alone, as in the example in the AWS Cost Management User Guide. An `aws:SourceArn` limiting to a specific subscription is not placed, because the Topic side does not know the sender's subscription

Findings not adopted and reasons:

- The `ArnLike aws:SourceArn` wildcard in the CloudWatch and Budgets examples: "Deviations from official recommendations" below
- The Allow without a condition in the EventBridge example: "Deviations from official recommendations" below
- `alias/aws/sns` (AWS managed key): its Key Policy cannot be changed, and key permissions cannot be granted to AWS service publishers
- `aws_iam_policy_document`: the document cannot be checked under mocks
- Widening the TLS Deny to `sns:*`: the official example uses `sns:Publish`, and no primary source supports widening it

## Deviations from official recommendations (ADR-0207 decision 11)

Every use case that uses this module inherits the following deviations.

| Target | Reason | Origin | Impact (security / availability / cost) | Alternative | Review condition |
| --- | --- | --- | --- | --- | --- |
| The CloudWatch Allow does not place the example's `ArnLike aws:SourceArn` (`arn:<partition>:cloudwatch:<region>:<account>:alarm:*`) and allows with only the fixed value of `aws:SourceAccount`. The alarm name limitation is held in a Deny with `ArnNotLike aws:SourceArn` (`…:alarm:<publisher_name_prefix>*`) | The example's wildcard ARN limits only the same range as `aws:SourceAccount` (all alarms in the account). The Security Hub SNS.4 rule (AWS Config `sns-topic-no-public-access`) considers a policy that allows with fixed values only as non-public, and does not consider conditions containing wildcards so. Limiting by name rejects forged notifications from alarms outside the prefix, but placing it in the Allow condition keeps SNS.4 from PASSED, so it is placed in a Deny (#956) | A judgment of this module, not a use case constraint. `modules/kms/README.md` holds the same judgment on the key side | Security becomes stronger than the example (it rejects alarms outside the prefix). For availability, if CloudWatch does not put `aws:SourceArn`, the Deny rejects even legitimate notifications ("What it does not guarantee" above). Cost does not change | Place `ArnLike aws:SourceArn` in the Allow as in the example (SNS.4 does not become PASSED). Place no Deny (forged notifications from alarms outside the prefix cannot be rejected) | When it turns out in a real environment that CloudWatch notifications are rejected by `aws:SourceArn`. When SNS.4 marks a Topic Policy with the Deny as FAILED. When AWS revises the example or the SNS.4 rule. On an AWS Provider major update (ADR-0206 decision 12) |
| The Budgets Allow does not place the example's `ArnLike aws:SourceArn` (`arn:<partition>:budgets::<account>:*`) and limits with only the fixed value of `aws:SourceAccount`. The budget name limitation is held in a Deny with `ArnNotLike aws:SourceArn` (`…:budget/<publisher_name_prefix>*`) | The wildcard ARN limits only the same range as `aws:SourceAccount` (all budgets in the account). SNS.4 does not consider an Allow with conditions containing wildcards as non-public. The documentation does not show an ARN form containing the budget name. The value actually present has not been confirmed against real AWS ("What it does not guarantee" above) | A judgment of this module, not a use case constraint. `modules/kms/README.md` holds the same judgment on the key side | Security becomes stronger than the example (it rejects budgets outside the prefix). For availability, if Budgets does not put `aws:SourceArn`, the Deny rejects even legitimate notifications ("What it does not guarantee" above). Cost does not change | Add `ArnLike aws:SourceArn` as in the example (SNS.4 does not become PASSED). Place no Deny (notifications from budgets outside the prefix cannot be rejected) | When it turns out in a real environment that Budgets notifications are rejected by `aws:SourceArn`. When AWS revises the example or the SNS.4 rule. On an AWS Provider major update (ADR-0206 decision 12) |
| The EventBridge Allow places a fixed-value `aws:SourceAccount` condition absent from the example, and the rule name limitation is held in a Deny with `ArnNotLike aws:SourceArn` (`…:rule/<publisher_name_prefix>*`) | The example's Allow without a condition does not limit the origin of service principal requests. The Security Hub SNS.4 rule (AWS Config `sns-topic-no-public-access`) can consider a service principal Allow without a condition as public. Limiting by rule name rejects notifications from rules outside the prefix. The value actually present has not been confirmed against real AWS ("What it does not guarantee" above) | A judgment of this module, not a use case constraint | Security becomes stronger, limiting the origin to rules inside the prefix in the own account. For availability, EventBridge sends are rejected if they do not carry `aws:SourceAccount` or `aws:SourceArn` ("What it does not guarantee" above). Cost does not change | Make it an Allow without a condition as in the example. Place no Deny (notifications from rules outside the prefix cannot be rejected) | When it turns out in a real environment that EventBridge sends are rejected by `aws:SourceAccount` or `aws:SourceArn`. When AWS revises the example. On an AWS Provider major update (ADR-0206 decision 12) |
