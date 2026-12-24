# ops-notification

A use case that holds, in one account, one encrypted SNS Topic in the provider's region that receives foundation notifications, plus one in us-east-1 in an account that places alarms on metrics published only in us-east-1; one Slack channel configuration of Amazon Q Developer in chat applications (formerly AWS Chatbot; hereafter Chatbot) that subscribes to them; and one daily heartbeat (EventBridge Scheduler) that shows the notification path is alive. It is a resident layer called from each account's workload root ([ops-notification/ADR-0001](docs/adr/0001-topic-per-account-in-workload-root.md)).

## Problem solved

Foundation alarms and detections (CloudWatch alarms, EventBridge rules, Budgets, Cost Anomaly Detection) are sent to a notification destination in the same account, and they mean nothing unless they reach a place where people read them. The notification destination does not cross accounts (#97). Foundation alarms send not a single message in normal times, so a broken path goes unnoticed. This use case holds the notification Topic and its destination, and shows people through a daily heartbeat that the path works.

## Execution form and network boundary

- The only processing that runs on AWS is the Scheduler schedule (publishing to the Topic) and Chatbot (subscribing to the Topic and delivering to Slack). It holds no code
- The Topic is placed in the provider's region, and its Topic Policy Deny rejects publishes not over TLS and publishes from CloudWatch alarms whose names do not start with `<project>-`. The key is a customer managed key (`modules/kms`)
- As the notification destination for alarms on metrics published only in us-east-1 (Route 53 DNSSEC, CloudFront), a Topic and key of the same shape are placed in us-east-1, only in the accounts that place such alarms (input `notify_global_metric_alarms`). The transition in which an account that placed them stops placing them (true to false) does not pass through CI apply. A plan set to false fails on deleting the key, Key Policy and Topic, and the apply role cannot delete the key and Topic ([deployment-identity/ADR-0201](../deployment-identity/docs/adr/0201-enumerated-permissions.md) decision 18). The env workload roots of this repository do not set it to true (step 4 of the [setup guide](../../docs/setup/ops-notification.md)). They are placed with the resource's `region = "us-east-1"`, without adding a provider ([ops-notification/ADR-0001](docs/adr/0001-topic-per-account-in-workload-root.md) decision 1, [repository-wide/ADR-0208](../../docs/adr/0208-us-east-1-resources-by-region-argument.md))
- The Chatbot configuration is placed in us-west-2 (the region of the Chatbot API. [ops-notification/ADR-0201](docs/adr/0201-chat-destination-read-only.md) decision 6). Notifications leave AWS (to Slack), so the heartbeat body does not carry account IDs or ARNs
- Only four services of the same account and the heartbeat role can publish to the Topic in the provider's region, and only CloudWatch of the same account and the heartbeat role can publish to the Topic in us-east-1

## Public contract

| Input | Type | Meaning |
| --- | --- | --- |
| `project` | `string` (lowercase letters and digits, 37 characters or fewer) | The leading token of names. The longest name is the role name `<project>-log-archive-ops-heartbeat` (63 characters). It does not contain a cloud-kind name (`cloud_words` of `modules/project-token`) even as a substring ([ADR-0210](../../docs/adr/0210-project-token-names-role-not-cloud.md)) |
| `env` | `admin` / `security` / `log-archive` / `dev` / `stg` / `prd` | The env token of the account that holds the Topic (the same token as `state-backend` and `deployment-identity`) |
| `chat` | `object({ slack = object({ team_id = string, channel_id = string }) })` | The ID of the Slack workspace (authorized in Chatbot) and the ID of the channel that receive notifications. It takes IDs, not names (the shape of `SlackTeamId` and `SlackChannelId` in the Chatbot API Reference) |
| `notify_global_metric_alarms` | `bool` | Whether the same account places alarms on metrics published only in us-east-1. Only when true, the Topic, key and heartbeat in us-east-1 are placed and Chatbot subscribes to that Topic. The value follows from the usecases the root calls; `RT107` of root-check checks that only a workload root that calls a usecase in the declaration `global_metric_alarms` (`dns-zone`) passes true ([ops-notification/ADR-0001](docs/adr/0001-topic-per-account-in-workload-root.md) decision 1) |
| `permissions_boundary_arn` | `string` (ARN of a customer managed policy in the same account) | The permissions boundary attached to every IAM role this use case creates (heartbeat, channel). `deployment-identity` holds the policy. This input is not a setting that passes IAM expressions through; it is an identifier that names "the upper bound of the permissions of the roles it creates". Validation limits the value to the ARN of a customer managed policy in the same account, and it does not accept policy contents (it is not a Generic Escape Hatch under [ADR-0204](../../docs/adr/0204-no-generic-escape-hatch.md) decision 2) |

All five are required inputs with no default value.

| Output | Used by |
| --- | --- |
| `topic_arn` | Use cases that hold senders in the same account (modules holding alarms; in `security-tooling`, the alarms on break-glass, root and `sts:AssumeRoot` use and the rule notifying GuardDuty findings; Budgets and Cost Anomaly Detection in `finops`). The env root passes it |
| `us_east_1_topic_arn` | Use cases that hold CloudWatch alarms on metrics published only in us-east-1 (such as Route 53 DNSSEC alarms). The only sender is CloudWatch. null in accounts where `notify_global_metric_alarms` is false. The env root passes it |

- Log location: this use case holds no logs. Chatbot's `logging_level` is `NONE`, and it holds no SNS delivery status logging either. CloudTrail holds the records of API calls
- Notification Topic ARN for foundation alarms: not accepted. This use case itself holds that Topic ([ADR-0102](../../docs/adr/0102-use-case-centric-scope.md) decision 25)

## What it owns

| Component | Location | Values |
| --- | --- | --- |
| Key (CMK, Key Policy, alias `alias/<project>-<env>-ops-notification`) | `modules/kms` | Allows cryptographic operations to the heartbeat role (`via = "sns"`) and to the service principals of the four senders |
| Topic `<project>-<env>-ops-notification` and Topic Policy | `modules/sns` | Senders are fixed to `budgets`, `cloudwatch`, `costalerts`, `events` ([ops-notification/ADR-0101](docs/adr/0101-fixed-publishers.md)) |
| The us-east-1 key (alias `alias/<project>-<env>-ops-notification-us-east-1`), Topic `<project>-<env>-ops-notification-us-east-1` and Topic Policy | `internal/us-east-1-topic` | The same values as `modules/kms` and `modules/sns`. The only sender is `cloudwatch` ([ops-notification/ADR-0101](docs/adr/0101-fixed-publishers.md)). It exists for alarms on metrics AWS fixed to us-east-1, and is placed only in accounts where `notify_global_metric_alarms` is true |
| Heartbeat (schedule group and schedule `<project>-<env>-ops-heartbeat` in the provider's region and `<project>-<env>-ops-us-east-1` in us-east-1, role `<project>-<env>-ops-heartbeat`) | `internal/heartbeat` | Daily at 09:00 (`Asia/Tokyo`), one message to each placed Topic (one or two). The region in the body shows which. The us-east-1 schedule group and schedule are placed only in accounts that place the us-east-1 Topic. The role has only `sns:Publish` on the placed Topics ([ops-notification/ADR-0102](docs/adr/0102-daily-heartbeat.md)) |
| Chatbot Slack channel configuration and channel role (both named `<project>-<env>-ops-chat`), read policy `<project>-<env>-ops-chat-read` | `internal/chat-slack` | Subscribes to the placed Topics (the provider's region, and us-east-1 in accounts that place it). The same read policy for the guardrail and the channel role ([ops-notification/ADR-0201](docs/adr/0201-chat-destination-read-only.md)) |

The same values are passed to `name` and `publishers` of `modules/sns` and to `topic` and `publishers` of `users.services.sns` of `modules/kms` (`local.publishers` in `main.tf`). A Policy Test (`PLAN-NOTIFY-01`) checks that the two match. The documentation of `internal/us-east-1-topic` owns the senders of the us-east-1 Topic and key, and the same rule checks that they match `us_east_1.publishers` in the declaration.

## What people do first

- Authorize the Slack workspace in that account's Chatbot console, and write the team ID and channel ID into the env values. Authorization is OAuth and cannot be done by command. It is needed in each of the six accounts. The user decides the owner of the workspace and the channel that watches notifications. The procedure is [`docs/setup/ops-notification.md`](../../docs/setup/ops-notification.md)
- If apply runs before authorization, creating the Chatbot configuration is expected to fail (not confirmed)
- Apply the identity root of the same account first. `deployment-identity` in the identity root creates Chatbot's service-linked role (`AWSServiceRoleForAWSChatbot`); this use case does not create it and reads it by name. If it is absent, plan fails ([ops-notification/ADR-0201](docs/adr/0201-chat-destination-read-only.md) decision 9)

## supported / unsupported

supported:

- The configuration that places, in one account, one Topic in the provider's region, plus one Topic in us-east-1 in an account that places alarms on metrics published only in us-east-1, one Slack channel configuration and one heartbeat set, and delivers to Slack the notifications of the four senders in the same account and the notifications of CloudWatch alarms in us-east-1

unsupported:

- Email subscriptions. While pending confirmation they do not deliver; Terraform cannot destroy a pending subscription and leaves it in AWS (the NOTE of `aws_sns_topic_subscription` in AWS Provider); anyone can unsubscribe without authentication from the link in the email and the subscription silently stops; and the address remains in state and plan as PII. None of these has a means to check delivery ([ADR-0401](../../docs/adr/0401-testing-policy.md) decision 3). Review condition: when SNS can configure authenticated unsubscription of email subscriptions through the API
- Sending or aggregating notifications across accounts ([ops-notification/ADR-0001](docs/adr/0001-topic-per-account-in-workload-root.md))
- Noticing from outside that notifications were stopped in a compromised account (a weakness #97 accepted)
- Automatic detection of a missing heartbeat. Review condition: when a mechanism outside the account (obp) is in operation
- Liveness of the application alert path (Grafana Alerting). obp holds it
- Write operations from chat ([ops-notification/ADR-0201](docs/adr/0201-chat-destination-read-only.md))
- This use case creating Chatbot's service-linked role. The identity root creates it first ([ops-notification/ADR-0201](docs/adr/0201-chat-destination-read-only.md) decision 9, [deployment-identity/ADR-0002](../deployment-identity/docs/adr/0002-account-prerequisite-service-linked-roles.md))
- Chatbot reading alarms outside the provider's region and us-east-1 (`PLAN-NOTIFY-07`, `internal/chat-slack/tests/`)
- Partitions other than aws. us-east-1 is a region of the aws partition, and the Chatbot configuration is also placed in us-west-2 ([ops-notification/ADR-0001](docs/adr/0001-topic-per-account-in-workload-root.md) decision 1). The precondition of the configuration in `internal/chat-slack` (and, when the us-east-1 Topic is placed, the precondition of `internal/us-east-1-topic`) stops it at plan
- Senders other than CloudWatch to the us-east-1 Topic ([ops-notification/ADR-0101](docs/adr/0101-fixed-publishers.md))
- Metric alarms and composite alarms. The module that holds the resource emitting a metric holds the notification metric alarm ([ADR-0102](../../docs/adr/0102-use-case-centric-scope.md) decision 23)

Not yet held (candidates for generalization into the contract):

| To add | Reason |
| --- | --- |
| Microsoft Teams channel (`chat.teams`) | It is a different resource type, and there is no tenant to confirm delivery. `chat` is shaped so it can be added as an optional attribute |
| Additional senders | When a sender in the same account other than the four is needed ([ops-notification/ADR-0101](docs/adr/0101-fixed-publishers.md)) |

## Owners

- This use case owns the Topic, key, heartbeat and Chatbot configuration
- Authorization of the Slack workspace is outside Terraform management; the user holds it
- `deployment-identity` holds the permissions boundary policy
- `deployment-identity` holds Chatbot's service-linked role. This use case does not accept its identifier and reads it by name with a data source (`aws_iam_role`)

## Dependent use cases and decision Issues

- Use cases: it receives the ARN of the permissions boundary of `deployment-identity`. `deployment-identity` holds the permissions for the workload root's apply role to create this use case's resources and roles ([deployment-identity/ADR-0201](../deployment-identity/docs/adr/0201-enumerated-permissions.md) decisions 13-17). `deployment-identity` creates Chatbot's service-linked role first in the identity root, and this use case assumes it exists ([deployment-identity/ADR-0002](../deployment-identity/docs/adr/0002-account-prerequisite-service-linked-roles.md))
- Decision Issues: #97 (a Topic and heartbeat per account), #109 (holding no alarms), #110 (the SNS statements of `modules/sns` and `modules/kms`), #256 (Chatbot as the destination), #254 (scope of the roles it creates; permissions boundary)
- Env wiring: called by each workload root (`env/<env>/`) of the management account, security, log-archive, dev, stg and prd

## Verification

- Unit Test (mock plan and apply): `tests/validation.tftest.hcl` checks input validation; `tests/contract.tftest.hcl` checks the wiring of `topic_arn` and `us_east_1_topic_arn` (that when `notify_global_metric_alarms` is false it is null and the us-east-1 module is not placed) and that `topic_arn` is known at plan; `tests/composition.tftest.hcl` checks name composition, the fixed senders and the key users; `tests/us-east-1-provider.tftest.hcl` checks that names do not collide when the provider's region is us-east-1; `internal/us-east-1-topic/tests/` checks the region, values and documents of the us-east-1 Topic and key, and that it stops outside the aws partition; `internal/heartbeat/tests/` checks the fixed values and body of the two schedules, the trust and permissions of the role, and that only the single set in the provider's region remains when the us-east-1 Topic is not placed; `internal/chat-slack/tests/` checks the Chatbot configuration, the read policy and the channel role (including the subscription and alarm-read scope when the us-east-1 Topic is not placed), the postcondition on the service-linked role's path, and that the preconditions on account, partition and the `aws-service-role/` path fail plan for a different entity; `reference/tests/plan.tftest.hcl` checks the reference values. `env/admin/tests/`, `env/security/tests/` and `env/log-archive/tests/` check the permissions boundary ARN each account's workload root passes. `modules/sns/tests/` and `modules/kms/tests/` check the Topic and key documents
- Policy Test (`make tf-policy`): against the plan of `reference/tests/policy-input.tftest.hcl` (the reference holds two calls, `module.ops_notification` that places the us-east-1 Topic and `module.ops_notification_without_global_alarms` that does not, and `plan.ops_notification` applies to both), it confirms the shape of the Topic Policy (`plan.sns_topic_policy`: the TLS Deny; Allow is only `sns:Publish` for service principals with only the own-account `aws:SourceAccount` as condition; one Topic Policy per Topic; and, where CloudWatch, EventBridge or Budgets is allowed, a per-sender Deny rejecting alarms, rules and budgets outside `<project>-` (`PLAN-SNS-06`)), the composition invariants (`plan.ops_notification`: the senders of the Topic Policy and the Key Policy match; the EventBridge statement names the Topic; the roles that publish via IAM match the via-SNS roles of the Key Policy; the trust of the two roles; the heartbeat's permissions and target; the guardrail and channel role policies match; the Action set of `read`; the exclusivity of the channel role's managed policies and the pairing of attachments (`plan.iam_role_attachment_pairing`); that the roles it creates have the permissions boundary; the region of the us-east-1 components), the shape of the Key Policy (`plan.kms_key_policy`, checking the SNS statements with input derived from the plan), and Actions on Resource `"*"` (`plan.iam_action_wildcard`). Deletion and replacement of the Topic and key, and inline `policy` on `aws_sns_topic` and `aws_kms_key`, are checked by `plan.input` (`PLAN-INPUT-09`) on the reference plan and by `plan.stateful_protection` on CI plan and apply
- Static Analysis: `make layer-check`, `make infra-code-gate`, `make resource-order-check`
- Real-environment tests (Integration / E2E): not held ([ADR-0401](../../docs/adr/0401-testing-policy.md)). The real AWS behaviors that no test checks are in "What it does not guarantee" below

### Failures the heartbeat detects (design intent)

The design intent is that the heartbeat stops reaching Slack in the following failures. This has not been confirmed by injecting failures.

| Failure | How it shows in the heartbeat |
| --- | --- |
| Deleting the Topic, disabling the key or scheduling its deletion, the heartbeat role's statement missing from the Key Policy | Publish fails and nothing arrives |
| Deleting the Chatbot configuration, unsubscribing, revoking Slack authorization, deleting the channel | Not delivered, nothing arrives |
| Disabling the schedule, the heartbeat role losing permissions | Not published, nothing arrives |
| The same failures of the us-east-1 Topic, key, Key Policy or schedule, and unsubscribing Chatbot from the us-east-1 Topic | Only the us-east-1 heartbeat (body region `us-east-1`) does not arrive |

Failures the heartbeat does not detect: breakage of only the paths of the four services (each sender's statements in the Topic Policy and Key Policy), Chatbot being unable to render alarms or GuardDuty events, and the TLS Deny missing from the Topic Policy. Policy Tests check the declaration for these. The periodic plan of `terraform-drift.yaml` (each account's workload root) checks runtime changes.

### What to check when the heartbeat does not arrive

The procedure corresponding to OPS10-BP02 "Have a process per alert" of the AWS Well-Architected Framework (2024-06-27 edition). The person who watches the notification channel checks in the following order.

Use the region in the body of the missing heartbeat to tell which Topic it is. For the heartbeat of the provider's region, check schedule `<project>-<env>-ops-heartbeat` and the Topic and key in the provider's region; for the us-east-1 heartbeat, check the us-east-1 schedule `<project>-<env>-ops-us-east-1` and the us-east-1 Topic and key.

1. Whether the Scheduler schedule is `ENABLED` and whether `TargetErrorCount` and `InvocationDroppedCount` of CloudWatch `AWS/Scheduler` have not increased
2. `NumberOfMessagesPublished` and `NumberOfNotificationsFailed` of the Topic
3. Whether the Topic has the Chatbot subscription (endpoint `https://global.sns-api.chatbot.amazonaws.com`). If `NumberOfMessagesPublished` increases and neither `NumberOfNotificationsDelivered` nor `NumberOfNotificationsFailed` increases, there is no subscription. Reattach it with 3.4 of [`docs/setup/ops-notification.md`](../../docs/setup/ops-notification.md)
4. The Chatbot configuration and the authorization of the Slack workspace
5. The key state and `RolesViaSns0` in the Key Policy

### What to check when plan fails

When plan fails on reading Chatbot's service-linked role ([ops-notification/ADR-0201](docs/adr/0201-chat-destination-read-only.md) decision 9). The message of a data source read failure cannot be changed, so the procedure lives here.

1. `reading IAM Role (AWSServiceRoleForAWSChatbot)` failed with `NoSuchEntity`: the account's identity root has not been applied yet. Apply the identity root of the same account (the CI apply-identity job; for a new account, step 4 of bootstrap) and rerun the workload root plan. A destroy plan stops with the same message
2. The path postcondition failed: a role named `AWSServiceRoleForAWSChatbot` exists that is not a service-linked role. Delete that role and apply the identity root
3. The precondition of the Chatbot configuration (account and partition of the service-linked role) failed: the ARN the data source returned is not a role of the provider's account and partition. Check the provider settings (the role to assume and the region)

Do not create the role with the CLI or console. The identity root apply would fail on the duplicate name. If you have created it, take it in with an `import` block in the identity root ([deployment-identity/ADR-0002](../deployment-identity/docs/adr/0002-account-prerequisite-service-linked-roles.md) decision 4).

## Official implementation reference ([ADR-0206](../../docs/adr/0206-official-implementations-as-reference.md) decisions 7 and 8)

Reference date: 2026-11-19, AWS Provider v6.70.0 documentation. The us-east-1 Topic was confirmed on 2026-11-21 with the AWS Provider v6.73.0 documentation (the us-east-1 item below)

- No Registry module for Chatbot or Scheduler published by AWS / HashiCorp was found (the results of `https://registry.terraform.io/v1/modules/search?q=chatbot&provider=aws&limit=50` and `q=scheduler` contain none of the namespaces `aws-ia`, `hashicorp`, `aws`, `aws-samples`). For SNS and KMS, see the READMEs of `modules/sns` and `modules/kms`
- Primary sources referenced:
  - The AWS Provider v6.73.0 documentation of `aws_iam_role`, `aws_iam_policy`, `aws_iam_role_policy_attachment` and `aws_iam_role_policy_attachments_exclusive`, `internal/service/iam/role.go`, `policy.go` and `role_policy_attachments_exclusive.go`, and DeletePolicy in the IAM API Reference (2026-11-20). Managed policies are attached with one `aws_iam_role_policy_attachment` per policy, with `aws_iam_role_policy_attachments_exclusive` carrying the same ARNs alongside (the shape in the `aws_iam_role` documentation). This is because the exclusive resource does not detach policies on destroy, and deleting an `aws_iam_policy` fails while it is still attached ([ADR-0301](../../docs/adr/0301-least-privilege-policy.md) decision 21). `force_detach_policies` is not adopted (it affects only role deletion, not policy deletion or replacement)
  - The AWS Provider v6.70.0 documentation of `aws_scheduler_schedule`, `aws_scheduler_schedule_group`, `aws_chatbot_slack_channel_configuration`, `aws_iam_role`, `aws_iam_policy`, `aws_iam_role_policy`, `aws_iam_role_policies_exclusive` and `aws_iam_role_policy_attachments_exclusive`, and `internal/service/chatbot/service_package.go` and `internal/service/iam/role_policy_attachments_exclusive.go`
  - EventBridge Scheduler User Guide ([Confused deputy prevention](https://docs.aws.amazon.com/scheduler/latest/UserGuide/cross-service-confused-deputy-prevention.html), [Templated targets](https://docs.aws.amazon.com/scheduler/latest/UserGuide/managing-targets-templated.html), [Context attributes](https://docs.aws.amazon.com/scheduler/latest/UserGuide/managing-schedule-context-attributes.html))
  - Amazon Q Developer in chat applications Administrator Guide ([IAM policies](https://docs.aws.amazon.com/chatbot/latest/adminguide/chatbot-iam-policies.html), [Understanding permissions](https://docs.aws.amazon.com/chatbot/latest/adminguide/understanding-permissions.html), [Custom notifications](https://docs.aws.amazon.com/chatbot/latest/adminguide/custom-notifs.html), [Getting started](https://docs.aws.amazon.com/chatbot/latest/adminguide/getting-started.html)) and API Reference ([CreateSlackChannelConfiguration](https://docs.aws.amazon.com/chatbot/latest/APIReference/API_CreateSlackChannelConfiguration.html))
  - AWS Cost Management User Guide ([Creating an Amazon SNS topic for anomaly notifications](https://docs.aws.amazon.com/cost-management/latest/userguide/ad-SNS.html)). `SNS:Publish` for `costalerts.amazonaws.com` in the Topic Policy, and `kms:GenerateDataKey*` and `kms:Decrypt` in the Key Policy. `aws:SourceAccount` is shown as an optional variant
  - Service Authorization Reference ([Amazon CloudWatch](https://docs.aws.amazon.com/service-authorization/latest/reference/list_amazoncloudwatch.html), [Amazon EventBridge Scheduler](https://docs.aws.amazon.com/service-authorization/latest/reference/list_amazoneventbridgescheduler.html))
  - AWS Well-Architected Framework ([SEC08-BP02](https://docs.aws.amazon.com/wellarchitected/latest/framework/sec08-bp02.html) "Enforce encryption at rest" of the latest edition; OPS08-BP04 "Create actionable alerts", OPS10-BP02 "Have a process per alert" and SEC10-BP07 "Run simulations" of the [2024-06-27 edition](https://docs.aws.amazon.com/wellarchitected/2024-06-27/framework/). The latest edition, updated 2026-11-16, renumbers them; alerts are OPS06-BP01 and simulations are SEC10-BP04)
  - The [list of controls](https://docs.aws.amazon.com/securityhub/latest/userguide/securityhub-controls-reference.html) of AWS Security Hub
  - us-east-1 Topic (2026-11-21): CloudWatch [PutMetricAlarm](https://docs.aws.amazon.com/AmazonCloudWatch/latest/APIReference/API_PutMetricAlarm.html) and [Alarm actions](https://docs.aws.amazon.com/AmazonCloudWatch/latest/monitoring/alarm-actions.html) (they say neither that a Topic in a region other than the alarm's can be an action nor that it cannot), Route 53 [Monitoring hosted zones using Amazon CloudWatch](https://docs.aws.amazon.com/Route53/latest/DeveloperGuide/monitoring-hosted-zones-with-cloudwatch.html) (metrics of hosted zones, including DNSSEC, are in us-east-1), CloudFront [Monitor CloudFront metrics with Amazon CloudWatch](https://docs.aws.amazon.com/AmazonCloudFront/latest/DeveloperGuide/monitoring-using-cloudwatch.html), Chatbot [Regions and quotas](https://docs.aws.amazon.com/chatbot/latest/adminguide/chatbot-regions.html) (one configuration can combine Topics in multiple regions), EventBridge Scheduler [Templated targets](https://docs.aws.amazon.com/scheduler/latest/UserGuide/managing-targets-templated.html) (delivery to SNS in another region is not described), and the AWS Provider v6.73.0 enhanced region support guide and the documentation of `aws_chatbot_slack_channel_configuration` and `aws_cloudwatch_metric_alarm`. The region of the metrics of WAF (CloudFront web ACLs) and of ACM certificates for CloudFront could not be read from explicit text, so they are treated only as candidates that can take the same shape. Registry modules for Chatbot or Scheduler published by AWS / HashiCorp still do not exist, unchanged since the v6.70.0 reference date

Security Hub controls checked against:

| Control | Treatment |
| --- | --- |
| SNS.1 (encryption at rest with KMS) | Followed (`modules/sns`) |
| SNS.4 (Topic Policy does not allow public access) | Followed (`modules/sns`). No check confirms the actual evaluation |
| SNS.3 (tags) | Not followed. Inherits the record of `modules/sns` |
| KMS.3, KMS.4, KMS.5 | Followed (`modules/kms`) |
| KMS.1, KMS.2 (IAM policies do not allow decryption on all keys) | Followed. KMS is not granted through IAM |
| IAM.1, IAM.21 (no full admin; service wildcards in customer managed policies) | Followed. The Chatbot policy enumerates Actions and does not omit the guardrail |
| Scheduler, Chatbot | Not in the list of controls |

Adopted findings:

- Put `aws:SourceAccount` and `aws:SourceArn` of the schedule group ARN with `StringEquals` in the trust of the Scheduler execution role (the Confused deputy prevention example)
- Make the heartbeat body a Chatbot custom notification and show in the title that it is not an alert (Well-Architected 2024-06-27 edition OPS08-BP04)
- Always place the Chatbot guardrail
- Make the notification destination of alarms on metrics published only in us-east-1 a Topic in the same region as the alarm, and subscribe to the Topics of the two regions with one Chatbot configuration (Route 53, CloudFront and Chatbot documentation)

Findings not adopted and reasons:

- The permission example in the Scheduler documentation (`sns:Publish` on Resource `"*"`): limited to the Topic ARN ([ADR-0301](../../docs/adr/0301-least-privilege-policy.md) decision 9)
- Scheduler DLQ: there is no reader, and a failure is noticed through the missing heartbeat
- Sending directly from a us-east-1 alarm to the Topic in the provider's region, forwarding to another region with EventBridge, and sending from Scheduler to a Topic in another region: they are not in the documentation, or they result in a shape where the alarm action does not have a Topic ([ops-notification/ADR-0001](docs/adr/0001-topic-per-account-in-workload-root.md) option C)
- Checkov CKV_AWS_297 (customer managed key for Scheduler): the body is a fixed text with no sensitive values, and against Well-Architected (latest edition) SEC08-BP02 a CMK adds no protection. It is suppressed in `internal/heartbeat/main.tf`, and the canonical reason is [ops-notification/ADR-0102](docs/adr/0102-daily-heartbeat.md) decision 7
- The partial wildcards of Chatbot's `AWS-Chatbot-NotificationsOnly-Policy`, `CloudWatchReadOnlyAccess` and `ReadOnlyAccess`: [ops-notification/ADR-0201](docs/adr/0201-chat-destination-read-only.md)
- Chatbot logs (`ERROR` and `INFO` of `logging_level`): they create a Log Group outside management
- SNS delivery status logging: it adds a logging role and a Log Group, and the heartbeat checks the liveness of the path (the same judgment as "Not yet held" of `modules/sns`)
- Exercising the paths the heartbeat does not test (the four services) with simulated events (Well-Architected 2024-06-27 edition SEC10-BP07): no real-environment tests are held ([ADR-0401](../../docs/adr/0401-testing-policy.md)). Those paths are in "What it does not guarantee" below

## Deviations from official recommendations ([ADR-0207](../../docs/adr/0207-default-value-policy.md) decision 11)

| Deviation | Record |
| --- | --- |
| Limit Chatbot's read policy to eight Actions instead of the partial wildcards of the official Notifications only policy | [ops-notification/ADR-0201](docs/adr/0201-chat-destination-read-only.md) decision 4 |
| AWS Organizations: limit what is placed in the management account to what can only be done in the management account. The management account also holds the two Topics, keys, heartbeat and Chatbot configuration | [ops-notification/ADR-0001](docs/adr/0001-topic-per-account-in-workload-root.md) decision 4 |
| Do not put an `aws:SourceArn` wildcard on the CloudWatch and Budgets Allow; put `aws:SourceAccount` on the EventBridge Allow | Inherits "Deviations from official recommendations" of [`modules/sns/README.md`](../../modules/sns/README.md) |
| Delegate key administration as 21 Actions, do not put `aws:SourceArn` on the CloudWatch and Budgets statements, put an encryption context on the EventBridge statement | Inherits "Deviations from official recommendations" of [`modules/kms/README.md`](../../modules/kms/README.md). The us-east-1 key and Topic (`internal/us-east-1-topic`) hold the same values |

## What it does not guarantee

- That the eight Actions of `read` suffice for the operations Chatbot needs to render notifications. This was confirmed once in the real management account, when heartbeats of the two regions reached Slack (2026-11-25). No check keeps confirming it
- The following have no test that checks them on real AWS
  - Creation and destruction, and what remains after destruction (keys in the deletion waiting period, and the Slack workspace authorization outside Terraform management)
  - That publishes from the four services and the heartbeat role are not rejected by the Topic Policy or Key Policy. In particular, EventBridge is limited by an encryption context in the Key Policy and by a Deny on `aws:SourceAccount` and on `aws:SourceArn` of the rule name in the Topic Policy. Neither has an example in primary sources
  - That publishes from us-east-1 alarms and the heartbeat are not rejected by the us-east-1 Topic Policy or Key Policy
  - How the CloudWatch Deny on the two Topics and the EventBridge and Budgets Deny on the notification Topic take effect (#956). That, when a sender does not carry `aws:SourceArn`, it also rejects notifications of alarms, rules and budgets whose names start with `<project>-`. That it actually rejects notifications from senders whose names do not start with `<project>-`
  - That publishes not over TLS are rejected
  - That `<aws.scheduler.scheduled-time>` is substituted in the SNS templated target
  - That Chatbot can subscribe to an encrypted Topic in another region (the us-west-2 configuration subscribes to both the provider's region and us-east-1)
  - Creating, updating and deleting the Chatbot configuration, PassRole to Chatbot, failure to destroy the Chatbot configuration, and the SNS subscriptions it leaves
  - The evaluation of Security Hub SNS.4
- That Chatbot creates the subscriptions to the two Topics when creating the configuration while Chatbot's service-linked role exists. The data source postcondition checks the path at plan
- That plan fails when the role is absent. It depends on the provider's data source read failure (`NoSuchEntity`) and is not confirmed in mock Unit Tests
- The trust of Chatbot's channel role (limiting `chatbot.amazonaws.com` by `aws:SourceAccount`) has no example in the Chatbot documentation (there is no confused deputy page either). The principal follows Chatbot practice and the condition follows general IAM guidance. That Chatbot can assume the role with this trust was confirmed once in the real management account, when the heartbeat reached Slack (2026-11-25). No check keeps confirming it
- The match between the roles that can publish to the Topic via IAM and the via-SNS roles of the Key Policy (`PLAN-NOTIFY-03`) counts only inline policies (`aws_iam_role_policy`). It does not count `sns:Publish` in attached managed policies
- That when the heartbeat role is recreated with the same name, the Key Policies of the keys of the two Topics are not rewritten and KMS keeps naming the old role. `PLAN-KMS-10` of `plan.kms_key_policy` checks only the Key Policy of keys in the declared state
- `POLICY_NAMESPACES_<ENV>_WORKLOAD` in `.makefiles/terraform/operation/ci.mk` lists the packages applied to the real CI plan (plan and apply) of a workload root. In every workload root, `plan.workload_role_boundary` checks the boundary of this usecase's roles, and in log-archive, dev, stg and prd, `plan.kms_key_policy` checks the Key Policy of this usecase's key in the provider's region (`workload_roots` of `conftest/plan/decl.json`). In every workload root, `plan.stateful_protection`, `plan.s3_bucket_namespace`, and `plan.sns_sender_names`, which checks that the names of budgets and EventBridge rules notifying the Topic start with the prefix of the Topic Policy Deny, apply. In admin, the only packages that apply to this usecase are these three and `plan.workload_role_boundary`. The shape of the Topic Policy (`plan.sns_topic_policy`), the composition invariants (`plan.ops_notification`) and Actions on Resource `"*"` (`plan.iam_action_wildcard`) are checked only on mock plans, and the shape of the Key Policy (`plan.kms_key_policy`) is also checked only on mock plans outside the roots declared in `workload_roots`. This is because the Topic and role ARNs are unknown in a create plan, `plan.iam_action_wildcard` needs the identity root's declaration as input, and `plan.kms_key_policy` requires the Key Policy of keys in state for roots not declared in `workload_roots`. On the real CI plan, the protection is held by the permissions boundary and the enumeration of the apply role's permissions
- The correspondence between the `env` value and the account where the Topic actually exists. The env root decides it
- The layer check, code-execution detection and creation-order check look only at the shape of the HCL source
- Suppressions of the Security tools: KICS e592a0c5 (IAM Access Analyzer) and e38a8e0a (tags) are suppressed at the top of `internal/heartbeat/main.tf` and `internal/chat-slack/main.tf`, and Checkov CKV_AWS_297 on `aws_scheduler_schedule.this`. Each line holds the reason and the withdrawal condition

## Versions

- Each `versions.tf` declares the lower bound of AWS Provider, derived from the arguments and behavior that the root, internal and reference each use (ADR-0205 decision 7). The canonical source under `providers/` owns the version used for tests and the reference lock
- Terraform is `>= 1.11.0, < 2.0.0`. The lower bound is the declaration of the called `internal/heartbeat` (required by `override_during` in tests; from 1.11.0). Terraform requires that the `required_version` of called modules is also satisfied. The reference declaration is also `>= 1.11.0`, required by `override_during` in tests
