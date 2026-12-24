# ADR-0201: Make the notification destination a Chatbot Slack channel, and narrow the guardrail and the channel role with the same read policy

- Status: Accepted
- Date: 2026-11-19
- Scope: ops-notification
- Related: repository-wide/ADR-0102, repository-wide/ADR-0204, repository-wide/ADR-0207, repository-wide/ADR-0301, repository-wide/ADR-0602, repository-wide/ADR-0604, ops-notification/ADR-0001, ops-notification/ADR-0102, deployment-identity/ADR-0002

## Context

Amazon Q Developer in chat applications (formerly AWS Chatbot; Chatbot below) subscribes to a Topic and renders notifications in a Slack channel. A channel configuration holds the channel role that Chatbot assumes, and the guardrail that sets its upper bound. If the guardrail is omitted, the AWS managed `AdministratorAccess` applies (`aws_chatbot_slack_channel_configuration` of the AWS Provider, `CreateSlackChannelConfiguration` of the Chatbot API Reference).

The Chatbot documentation shows `AWS-Chatbot-NotificationsOnly-Policy` (which allows `cloudwatch:Describe*`, `cloudwatch:Get*` and `cloudwatch:List*` on Resource `"*"`) as the minimal policy that only renders notifications (Administrator Guide "IAM policies"). In the Service Authorization Reference as of 2026-11-19, these three partial wildcards match about 60 Actions. Besides reading alarms and metrics, they include reads that reach data, such as `GetSpaceCredentials`, `GetRecords` (retrieval of logs and traces) and `GetTelemetryQueryResults`.

repository-wide/ADR-0301 (least-privilege-policy) decision 7 says that the Action set of a vocabulary (such as `read`) is defined in the use case's ADR and fixed by the Policy Test. Decision 8 prohibits only `service:*` and `*` in Allow, and does not prohibit partial wildcards.

The Chatbot API exists only in us-east-2, us-west-2, eu-west-1 and ap-southeast-1, and AWS Provider v6.70.0 routes the client of any other region to us-west-2 (`internal/service/chatbot/service_package.go`).

## Decision

1. The destination is a Chatbot Slack channel, and one configuration is placed per account (`internal/chat-slack`). Its only user is this use case, so it is not made a general module (repository-wide/ADR-0102 (use-case-centric-scope) decisions 12 and 15). One configuration subscribes to the Topic in the provider's region and, in the accounts that place it, the us-east-1 Topic (ops-notification/ADR-0001 decision 1). The Chatbot documentation says that one configuration can combine Topics in multiple regions.
2. Define the Action set of `read` as the following eight. It is limited to the reads that Chatbot needs to render the alarms and metrics attached to a notification.

   | Action | Resource |
   | --- | --- |
   | `cloudwatch:DescribeAlarms`, `cloudwatch:DescribeAlarmHistory`, `cloudwatch:ListTagsForResource` | `arn:<partition>:cloudwatch:<region>:<account>:alarm:*` (`<region>` is the provider's region and, in the accounts that place the us-east-1 Topic, us-east-1. These have resource-level permissions) |
   | `cloudwatch:DescribeAlarmsForMetric`, `cloudwatch:GetMetricData`, `cloudwatch:GetMetricStatistics`, `cloudwatch:GetMetricWidgetImage`, `cloudwatch:ListMetrics` | `"*"` (the Service Authorization Reference says these have no resource-level permissions. `dataset` of `GetMetricData` and `ListMetrics` is an optional resource type, and does not apply to reading metrics) |

   The five on Resource `"*"` are placed in `resource_wildcard_actions` of `conftest/plan/decl.json`, and split into a separate statement (repository-wide/ADR-0301 decision 9).
3. Make this set one customer managed policy, and place it on both the guardrail and the channel role. The policy attached to the channel role and the guardrail is that same single one only. Set `user_authorization_required = true`. Do not use AWS managed policies (repository-wide/ADR-0301 decision 10).
4. Decision 2 is a deviation from the official recommendation (the table below; repository-wide/ADR-0207 decision 11).
5. The channel role's trust is a single statement that limits `sts:AssumeRole` by `chatbot.amazonaws.com` with `aws:SourceAccount` (`StringEquals`, a fixed value of the own account). The Chatbot documentation has no trust example, and shows neither the principal nor a confused deputy condition (there is no confused deputy page). The principal follows Chatbot's convention, and the condition follows IAM's general guidance (cross-service confused deputy prevention). `aws:SourceArn` is not set, because no primary source shows the shape of the ARN that Chatbot passes. That Chatbot can assume the role with this trust is confirmed by the heartbeat reaching Slack after apply.
6. Set the configuration's `region` explicitly to `us-west-2`. This is to make the declaration match the region the Provider routes to, and it is not a recommendation of AWS documentation. This destination is listed in the egress declaration. The configuration subscribes from us-west-2 to the Topic in the provider's region and, in the accounts that place it, the us-east-1 Topic.
7. Set `logging_level = "NONE"`. Logs go to a Log Group outside Terraform's management.
8. Teams is not held yet. It is a different resource type (`aws_chatbot_teams_channel_configuration`), and there is no tenant to confirm delivery (repository-wide/ADR-0401 (testing-policy) decision 3). The input `chat` is shaped so that `teams` can be added later.
9. This use case does not create Chatbot's service-linked role (`AWSServiceRoleForAWSChatbot`). The identity root creates it first as a prerequisite component of the account (repository-wide/ADR-0602 decision 1, repository-wide/ADR-0604 decision 3, deployment-identity/ADR-0002). `internal/chat-slack` reads that role by name through a data source (`aws_iam_role`), confirms in a postcondition that its path is `/aws-service-role/management.chatbot.amazonaws.com/`, and references that data from the precondition of the Chatbot configuration, which places the read before the creation of the configuration. If the role does not exist, the read of the data source fails plan with a provider failure (`NoSuchEntity`). The message of a data source failure cannot be changed, so the repair procedure is held by "What to look at when plan fails" in the README. `data "aws_iam_roles"` (which returns empty with path_prefix even when the role does not exist) is not adopted. This is because it would grant `iam:ListRoles` on Resource `"*"` to the plan and apply roles.

### Deviation from the official recommendation (repository-wide/ADR-0207 decision 11)

| Target | Reason | Impact (security / availability / cost) | Alternative | Conditions for revisiting |
| --- | --- | --- | --- | --- |
| Do not use `cloudwatch:Describe*`, `Get*` and `List*` of the official `AWS-Chatbot-NotificationsOnly-Policy`; limit to the eight of decision 2 | Besides reading alarms and metrics, the partial wildcards match reads that reach data, such as logs, traces and space credentials. Do not mix data reads into the path that renders notifications. The constraint of this use case is that the channel role and the guardrail apply to operations of users outside AWS (Slack), and that what Chatbot renders is only notifications of infrastructure alarms and metrics | Security: the range that Slack users and Chatbot can read narrows to alarms and metrics. Availability: if Chatbot needs Actions outside the eight for rendering, those parts are not rendered (confirmed by the rendering of notifications after apply). Cost: unchanged | Use the full set (about 60) obtained by expanding the official policy into an enumeration with the Service Authorization Reference | When the rendering of a notification is missing parts. When the official policy changes. On a major update of the AWS Provider (repository-wide/ADR-0206 (official-implementations-as-reference) decision 12) |

## Alternatives considered

### Option A: Enumerate the full set of the official policy

The range equals the official one and there is no deviation, but reads that reach data enter `read`.

### Option B: `CloudWatchReadOnlyAccess` or `ReadOnlyAccess` (AWS managed)

It silently widens when AWS adds Actions. It does not fall under the exception of repository-wide/ADR-0301 decision 10.

### Option C: An email subscription

Nothing arrives while confirmation is pending. Terraform cannot destroy a pending subscription and leaves it behind. It can be unsubscribed without authentication from the link in the mail. The destination remains in state as PII. None of these has a means to check delivery. It is judged out of scope (unsupported in the README).

## What is deliberately given up

- Write operations from chat
- Chatbot reading alarms outside the provider's region and us-east-1 (the alarm Resource is limited to the two regions)

## Guarantee scope

The policy document, the match between the guardrail and the channel role, and `user_authorization_required` are seen by the Unit Test (`internal/chat-slack/tests/`) and the Policy Test (`PLAN-NOTIFY-06` and `07`). That eight Actions suffice for rendering is not guaranteed (confirmed by the rendering of notifications after apply). The path of the service-linked role is seen at plan by the postcondition of the data source, and the account, the partition and the `aws-service-role/` path are seen at plan by the precondition of the Chatbot configuration (`internal/chat-slack/tests/` sees that each fails on a separate instance). That plan fails when the role does not exist depends on the failure of the provider's data source read (`NoSuchEntity`), and is not confirmed by the mock Unit Test. That Chatbot creates the subscription even when the role exists is not guaranteed.

## Verification

`internal/chat-slack/tests/` (including the postcondition on the service-linked role's path and the preconditions on the account and the partition), `plan.ops_notification`, `plan.iam_action_wildcard` (`PLAN-IAM-03` and `06`).

## Consequences

If the eight Actions do not suffice for the parts of a notification that Chatbot renders (such as metric images), a change to this ADR that adds to the set is needed.

## Conditions for revisiting

- The conditions for revisiting of the deviation in decision 2
- When Chatbot documents the trust principal or a confused deputy condition
- When a second use case needs a Chatbot configuration (move to a general module)
- When a means exists to confirm delivery on a Teams tenant
- When AWS shows that creating the service-linked role at the same time as the Chatbot configuration does not leave the subscription missing
