# ADR-0001: Place the notification Topic in each account's workload root, place the us-east-1 Topic only in accounts that hold us-east-1 alarms, and do not send across accounts

- Status: Accepted
- Date: 2026-11-19
- Scope: ops-notification
- Related: repository-wide/ADR-0604, repository-wide/ADR-0102, repository-wide/ADR-0208, ops-notification/ADR-0101, ops-notification/ADR-0102, ops-notification/ADR-0201

## Context

Notifications of infrastructure alarms and detections originate in the same account as their publishers (CloudWatch alarms, EventBridge rules, Budgets, Cost Anomaly Detection). Gathering the notification Topics into one account means allowing publish from other accounts in the Topic Policy and the Key Policy. When a publisher's account is taken over, it can then send forged notifications to the aggregation point.

State is split into roots per applying role (repository-wide/ADR-0604 (state-split-by-apply-role) decisions 2-5). This use case is not a bootstrap component, so it is placed in the workload root, not the identity root.

Some AWS services emit metrics only in us-east-1 (Route 53 DNSSEC, CloudFront). The Topic that is the notification destination of those alarms is placed in the same region as the alarm. AWS documentation does not state that a CloudWatch alarm can take a Topic in another region as its action (repository-wide/ADR-0208 (us-east-1-resources-by-region-argument)).

## Decision

1. Place one Topic in the provider's region per account. That account's workload root calls this use case. The us-east-1 Topic is the notification destination of alarms on metrics emitted only in us-east-1. Place one only in the accounts that hold such an alarm. Whether to place it is received through the input `notify_global_metric_alarms` (a required bool). The value of the input is determined by the use cases the root calls. The list of use cases that hold alarms on metrics emitted only in us-east-1 sits in the root-check declaration, and `RT107` checks that only the workload roots that call those use cases pass `true` as a literal. When it is not placed, the output `us_east_1_topic_arn` is `null`, and the input of a use case that takes it as a notification destination (`nullable = false`) fails at plan. The us-east-1 Topic and key are placed with the resource's `region = "us-east-1"`, and the same values as `modules/sns` and `modules/kms` are copied into `internal/` (repository-wide/ADR-0208 decisions 1 and 2). us-east-1 is a region of the aws partition, so this use case does not work outside the aws partition (the same holds for the region of the Chatbot configuration; ops-notification/ADR-0201 (chat-destination-read-only) decision 6).
2. Only AWS services in the same account (ops-notification/ADR-0101 (fixed-publishers)) and roles in the same account that are granted `sns:Publish` in IAM (the heartbeat role) can publish to the Topic. There is no entry for publish from other accounts.
3. The destination (a Chatbot Slack channel) is configured per account. Each of the six accounts needs a Slack workspace authorization.
4. The management account (`env = "admin"`) also holds, like the other accounts, the Topic, key, heartbeat and Chatbot configuration in the provider's region, and the us-east-1 Topic and key under the condition of decision 1. The AWS Organizations User Guide "Best practices for the management account" recommends limiting what is placed in the management account to what can only be done in the management account. This deviates from that recommendation. The Topic is the destination of publishers in the same account (decisions 1 and 2), and it is created and destroyed in the same account as those publishers. Placing the destination of the management account's publishers (the heartbeat, and notifications of components that can only be placed in the management account) in another account requires the cross-account publish that decision 2 rejects. SCPs do not apply to the management account, so the protection of the Topic, key and role is held by the Topic Policy, the Key Policy, the permissions boundary, and the enumeration of the applying role's permissions.

## Alternatives considered

### Option A: Gather the Topics into the security account and send from each account

The Topic Policy and the Key Policy allow publishers in other accounts. Principals in the publisher's account become able to send to the aggregation point. `aws:SourceAccount` only names the publisher's account, so it cannot reject forged notifications from a taken-over account.

### Option B: Place them only in the management account

Notifications from publishers outside the management account require cross-account sending. It has the same problem as Option A.

### Option C: Place no us-east-1 Topic, and send from us-east-1 alarms to the Topic in the provider's region

It depends on behavior that AWS documentation does not state. There is also no means to confirm delivery.

### Option D: Place the us-east-1 Topic only when the provider's region is not us-east-1

The reason to place it is alarms on metrics emitted only in us-east-1, not the provider's region. Even when the provider's region is us-east-1, the Topic is not needed if no such alarm exists. If one exists, a Topic that limits publishers to `cloudwatch` is needed separately from the Topic in the provider's region (ops-notification/ADR-0101 decision 1).

### Option E: Always place the us-east-1 Topic in every account, regardless of input

The structure is uniform, and the tests and the Policy declarations take a single form. Accounts that hold no alarm on metrics emitted only in us-east-1 still hold the Topic, key, heartbeat and subscription, and keep paying for the key (one key, 1 USD per month; the AWS KMS pricing page). This option is not adopted, and the cost of the tests and the Policy declarations taking two forms (placed and not placed) is accepted.

## What is deliberately given up

- Aggregating notifications, and delivering across accounts to one channel
- Noticing from outside when notifications are stopped in a taken-over account (the heartbeat of ops-notification/ADR-0102 (daily-heartbeat) is a form in which a human notices that it does not arrive)
- Uniformity of structure. The tests and the Policy declarations take two forms depending on whether the us-east-1 Topic exists

## Guarantee scope

That the Topic Policy does not allow principals in other accounts, nor publishers whose `aws:SourceAccount` is not the own account, is seen by the Policy Test (`PLAN-SNS-02` and `04`) on the reference plan.

That the us-east-1 Topic, key and heartbeat schedule all exist only when `notify_global_metric_alarms` is true, and none of them exists when it is false, is seen by the Policy Test (`PLAN-NOTIFY-00`) through two calls, true and false, in the reference plan. That they are in us-east-1 when they exist, and that the Topic Policy and the Key Policy have the same form as the first ones, is seen by the Unit Test (`internal/us-east-1-topic/tests/`) and the Policy Test (`PLAN-NOTIFY-*`, `PLAN-SNS-*`, `plan.kms_key_policy`). That it stops outside the aws partition is seen by the Unit Test.

## Verification

- Policy Test: the Rego tests of `conftest/plan/sns_topic_policy.rego`, and `plan.sns_topic_policy`, which `make tf-policy` applies to the reference plan
- Static Analysis (`make root-check`): `RT106` of `conftest/hcl/root` confirms that every workload root calls `ops-notification` exactly once, without `count` or `for_each` (decisions 1 and 4)
- Static Analysis (`make root-check`): `RT107` of `conftest/hcl/root` confirms that only the workload roots that call use cases holding alarms on metrics emitted only in us-east-1 pass `notify_global_metric_alarms = true` as a literal (decision 1)

## Consequences

The apply of each account's workload root creates the Topic, key, heartbeat and Chatbot configuration. The env wiring is held by the workload root of `env/<env>/`.

## Conditions for revisiting

- When a mechanism outside the organization that watches the liveness of notifications (obp) is in operation
- When AWS provides a condition that can name the publisher's principal for cross-account sending
- When notifications from the management account's publishers can be received in another account without cross-account publish (decision 4)
- When AWS documents that a CloudWatch alarm can take a Topic in another region as its action (remove the us-east-1 Topic)
