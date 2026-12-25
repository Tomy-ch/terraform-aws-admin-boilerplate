# ADR-0103: Send GuardDuty findings to the `ops-notification` Topic from the single provider region

- Status: Accepted
- Date: 2026-12-08
- Scope: security-tooling
- Related: repository-wide/ADR-0102, repository-wide/ADR-0207, repository-wide/ADR-0209, repository-wide/ADR-0301, repository-wide/ADR-0401, ops-notification/ADR-0101, organization-baseline/ADR-0202, organization-baseline/ADR-0204, security-tooling/ADR-0001, security-tooling/ADR-0102, security-tooling/ADR-0201, deployment-identity/ADR-0201

## Context

GuardDuty findings arise per region. The default event bus of EventBridge in the delegated administrator account also receives the finding events of member accounts in that region (GuardDuty User Guide "Processing GuardDuty findings with Amazon EventBridge"). Findings remain in GuardDuty for 90 days (the same).

GuardDuty User Guide "Getting started with GuardDuty" includes setting up finding notification in its procedure and states "any of the configuration procedures you follow on this page must be repeated in each Region that you want to monitor with GuardDuty". The GuardDuty delegated administrator is designated as the security account in the regions in use (the provider's region and us-east-1) (repository-wide/ADR-0209 (default-regions-for-regional-controls)). This ADR does not decide the enablement of GuardDuty itself.

Placing the notification path per region has constraints. A CloudWatch alarm cannot watch a metric in another region. An EventBridge dead-letter queue is limited to a standard queue in the same region as the rule (EventBridge User Guide "Using dead-letter queues to process undelivered events"). Placing notification in regions other than the provider's region requires cross-region forwarding or a per-region Topic, and either one brings, per region, a mechanism that reports failure of the path itself.

The region where this repository places business workloads is the provider's region. us-east-1 holds the `ops-notification` notification Topic and others, but no env places business workloads in us-east-1.

SCP `deny-detection-stop` has statements that deny the Actions that change the notification rule, alarms and dead-letter queue, and their key and alias, to everyone except the security CI apply (the dead-letter queue statement also excludes the root session of `sts:AssumeRoot`) (security-tooling/ADR-0201 (detection-stop-denied-by-scp)).

This ADR decides which regions' findings are notified, by which path, and how failure of the path is known.

## Decision

1. Place one rule on the default event bus of the provider's region. Do not place one in other regions. The event pattern is all GuardDuty findings (`source` is `aws.guardduty`, `detail-type` is `GuardDuty Finding`); it does not filter by severity, and severity is not an input either. If it filtered, findings of the filtered-out severities would not be notified by this path (own judgment. repository-wide/ADR-0207 (default-value-policy) decisions 3 and 4).
2. The rule's target is one `ops-notification` Topic in the same region, and the event is sent unmodified (no input transformer). The sender is the EventBridge service principal, with no role (ops-notification/ADR-0101 (fixed-publishers)). Retry is set by stating the default values explicitly (maximum event age 86,400 seconds, maximum retries 185).
3. Place a dead-letter queue on the target. It is a standard queue named `<project>-security-sec-guardduty-dlq`. The queue policy's Allow is a single EventBridge `sqs:SendMessage` whose source is this rule's ARN, and it Denies non-TLS requests. The retention period is 14 days (the maximum). With no depth alarm, keeping messages long does not add false alarms, and the retention gives a human time to read them even across a long holiday (own judgment).
4. Encrypt the dead-letter queue with a customer managed key. The key is created with `modules/kms`, and its alias is `alias/<project>-security-sec-guardduty-dlq`. The queue refers to the key by the alias name (the key ARN is not fixed at the create plan, so the Policy Test cannot check it by value. Repointing the alias is denied by SCP `deny-detection-stop` to everyone except the security CI apply). The Key Policy holds only the delegation of administration to the account and the following statements.
   - `kms:Decrypt` and `kms:GenerateDataKey` to EventBridge. There are two statements: one conditions on the requesting account (`aws:SourceAccount`) being this account, and the other on the source (`aws:SourceArn`) being the ARN of this rule or the dead-letter queue. Matching either one passes. Which key EventBridge carries is not settled by the official documentation
   - When the input `dlq_reader_permission_set_name` is passed, `kms:Decrypt` via SQS to the role of that IAM Identity Center permission set. Cryptographic operations are not granted by IAM policy (repository-wide/ADR-0301 (least-privilege-policy) decision 12). If it is not passed, this configuration grants no human the permission to decrypt
5. Monitor delivery per rule. Place the following four alarms on metrics of namespace `AWS/Events` with dimension `RuleName`. The period is 300 seconds, evaluation is 1 time, missing data is `notBreaching`, and the ALARM, OK and INSUFFICIENT_DATA actions are the same Topic (the values are own judgment).
   - `-failed`: the sum of `FailedInvocations` is 1 or more
   - `-dlq-sent`: the sum of `InvocationsSentToDlq` is 1 or more. Entry into the dead-letter queue is reported by this, not by queue depth. Messages that entered are not deleted, so a depth alarm would keep firing on the first message and not report the second
   - `-dlq-failed`: the sum of `InvocationsFailedToBeSentToDlq` is 1 or more
   - `-success-rate`: the proportion of delivery attempts that succeeded (`100 * SuccessfulInvocationAttempts / InvocationAttempts`, both sums) is below 100. It also catches a failure that later succeeded on retry, as long as the points of that period can be compared
6. Place an entry point for a human to read the dead-letter queue's messages (`make setup-security-tooling-dlq-read`). The entry point calls only `sqs:ReceiveMessage` and does not delete. **There is no redrive path.** Both redrive methods the official pages list delete the messages. SCP `deny-detection-stop` has a statement that denies the Actions that delete, purge and move messages, and the CI role is not granted those Actions either (deployment-identity/ADR-0201 (enumerated-permissions) decision 13). After the path is fixed, read the missed period from the message times, and look at that period's findings in GuardDuty.
7. That the path reaches Slack is confirmed by a human, who sends a sample finding from the security break-glass role (`make setup-security-tooling-sample-findings`). The principal this procedure uses is the security break-glass role. The managed policies of the Identity Center permission sets assigned to security are `ReadOnlyAccess`, `Billing` and `AWSSupportAccess` (organization-baseline/ADR-0204 (identity-center-permission-sets) decision 1), and the break-glass role has `AdministratorAccess` (organization-baseline/ADR-0202 (member-break-glass-via-stacksets) decision 4). This confirmation is combined with the monthly break-glass test (`docs/setup/organization-baseline.md` 3.6). The member switched to in the test is security, and the entry point is run with that role's profile. While there is no GuardDuty detector, the confirmation cannot be done. The CI role is not granted `guardduty:CreateSampleFindings`.
   In the organization used to develop this repository, this confirmation is not done while the enablement policy stops GuardDuty ("How this repository operates (departures from official recommendations)" of security-tooling/ADR-0402). At the first monthly test after it is re-enabled, delivery is confirmed again. <!-- sample:line -->
8. Names are placed within the names and prefixes of the table of security-tooling/ADR-0201 (detection-stop-denied-by-scp) decision 1.

## Departures from official recommendations

The record of repository-wide/ADR-0207 (default-value-policy) decision 11.

- Official recommendation departed from: GuardDuty User Guide "Getting started with GuardDuty" includes setting up finding notification in its procedure and says the procedures on that page are repeated in each monitored region. Notification is placed only in the provider's region. The departure covers us-east-1, the region in use where the delegated administrator is designated that is not the provider's region (if the provider's region is us-east-1, no region departs)
- Reason for departing: us-east-1 is included among the regions in use because requests to global services go there; it is not a region where this repository places business workloads. Costly detection is placed in the regions in use (repository-wide/ADR-0209 (default-regions-for-regional-controls) decision 1). The notification path was judged separately, by whether it is needed. GuardDuty is not enabled outside the regions in use (decisions 1 and 9 of the same)
- Use case constraint: placing the notification path in other regions requires cross-region forwarding or a per-region Topic, and either one brings a mechanism that reports failure of the path itself (Context). The us-east-1 Topic does not have EventBridge as a sender (ops-notification/ADR-0101 (fixed-publishers) decision 1)
- Impact
  - security: when the provider's region is not us-east-1, findings raised in us-east-1 are not notified. They remain for 90 days in GuardDuty in us-east-1 of the delegated administrator account, and are known only when a human opens that region
  - availability: when the provider's region is not us-east-1, notification is not available in us-east-1. Both the provider region's notification and the alarm notification depend on the same single Topic
  - cost: when the provider's region is not us-east-1, the us-east-1 rule, queue, key and alarms, and the forwarding or Topic, are saved (the amount has not been confirmed)
- Alternatives: Options A, B and C in "Alternatives considered"
- Conditions for revisiting: the "Conditions for revisiting" section at the end

## Alternatives considered

Three options were compared for the range of regions where notification is placed. Encryption of the dead-letter queue is a choice independent of the range, so it is written separately below.

### Option A: Forward from us-east-1 among the regions in use to the provider region's bus

Place a rule and a forwarding role in each region. A mechanism that reports a broken forward is required. An alarm cannot watch a metric in another region, so either place an alarm and a notification destination per region, or count a heartbeat in the provider's region.

### Option B: Place a Topic in each region in use

Place the `ops-notification` Topic and key in the regions in use, and have each region's rule send to that Topic. Whether a Chatbot configuration is needed per region has not been confirmed.

### Option C: Place it in us-east-1 too

It brings a change that adds EventBridge to the senders of the `ops-notification` us-east-1 Topic (a change to ops-notification/ADR-0101 (fixed-publishers)), and a set of rule, queue, key and alarms in us-east-1. That findings originating from global services are generated in us-east-1 has not been confirmed.

### Evaluation

| Criterion | Adopted | Option A | Option B | Option C |
| --- | --- | --- | --- | --- |
| Security | Findings outside the provider's region are not notified | Notifies all regions. The forwarding role (IAM) is added | Notifies all regions | Findings outside the provider's region and us-east-1 are not notified |
| Testability | One set pinned by the mock plan | Needs a means to confirm forwarding and detection of its breakage across regions | Pin that the sets in the regions in use have the same shape | Two sets. The us-east-1 set becomes a separate module |
| Contract Clarity | Inputs are the Topic and the reader's permission set | Same. A boundary for the forwarding role is needed | The `ops-notification` public contract changes | The `ops-notification` public contract changes |
| Scope Control | security-tooling, the permissions of the security CI role (in place) and the Policy Test exceptions (in place) | In addition, the forwarding role, the CI role's IAM write permissions and boundary | Extends to `ops-notification` | Extends to `ops-notification` and the CI role's permissions for us-east-1 |
| Relation to official recommendations | Departs outside the provider's region | Follows | Follows | Departs outside the provider's region and us-east-1 |

### Encryption of the dead-letter queue

The form that uses the SQS managed key needs no key resource, and a human needs no key permission to read. Decryption cannot be restricted separately from the IAM permission to read the queue. No statement has been found that EventBridge can write to a queue with an SQS managed key. The customer managed key was adopted.

## What is deliberately given up

- Notification of findings in us-east-1 (when it is not the provider's region)
- Cross-region forwarding, the forwarding role and a heartbeat of the path
- Redrive of the dead-letter queue's messages
- Repeated confirmation by CI that delivery works (delivery is checked by the human monthly confirmation (decision 7))

## Guarantee scope

- Guaranteed (guarantees on the reference and env plans. Unit Test and Policy Test)
  - There is one each of rule, target and dead-letter queue, the rule is on the default event bus, and the event pattern has the shape of decision 1
  - The target points to one Topic in the same region and account, has no role and no input transformer, and its dead-letter queue is this queue's ARN
  - The queue is standard, its retention period is 14 days, and it refers to the key by the alias name. The queue policy's Allow is the one of decision 3, and it has the Deny for non-TLS requests
  - The Key Policy's statements are as in decision 4, and the reader's statement exists only when the input is passed
  - There are four alarms, and their metric, expression, threshold, period, evaluation, missing data and actions are as in decision 5
  - Names fall within the names and prefixes of the table of security-tooling/ADR-0201 (detection-stop-denied-by-scp) decision 1 (the Unit Test pins the names. The names on the SCP side are checked by organization-baseline's `PLAN-ORG-12`. The correspondence between the two is a match of the name strings)
- Not guaranteed
  - That GuardDuty is enabled. This ADR does not decide enablement, and without a detector no event matches the rule
  - Notification of findings in regions other than the provider's region (departure from official recommendations). That findings originating from global services are generated in the provider's region
  - **That EventBridge can write to a dead-letter queue with a customer managed key.** That EventBridge carries, in that request, values matching the Key Policy conditions has not been confirmed. If they do not match, events that failed delivery do not remain in the queue. The report depends on the `-dlq-failed` alarm, and that alarm depends on the next two items. A case where the event does not remain and no human is told is possible. There is no means to confirm it
  - The spelling of the names of the two dead-letter queue metrics. The official pages disagree between `Dlq` and `DLQ`. If it is wrong, that alarm stays in missing data and does not fire. The real name is unknown until an event is sent to the dead-letter queue
  - That alarm notifications reach a human. The alarms send to the same Topic as the findings. When the Topic, its key or the subscription breaks, the alarms lose the same path
  - Delivery after the Topic accepts a publish (the Chatbot subscription, rendering, Slack). Failures in this section do not remain in the dead-letter queue and do not appear in the delivery alarms either
  - That the SCP denies requests to the dead-letter queue, key and alias in the real environment ("Not guaranteed" of security-tooling/ADR-0201 (detection-stop-denied-by-scp)). That the queue cannot be written by a path other than the queue policy's Allow (an IAM Allow in the same account)
  - That notifications from the period when the path was broken are re-sent after it is fixed
  - That the dead-letter queue's messages remain until the retention period expires (the CI apply role can delete the queue. The root session of `sts:AssumeRoot` is an SCP exception). That a human reads them within the retention period
  - That the role of the reader's permission set can read messages in the real environment (only the human confirmation checks this). The reader's pattern also matches the role of another permission set whose name starts with `<name>_` (the README of `modules/kms`)
  - That a notification arrives exactly once. The speed of notification of subsequent occurrences. Findings auto-archived by suppression rules (which do not appear in EventBridge). That findings of member accounts are notified (the human confirmation uses security's own sample finding)
  - That `-success-rate` always fires in a period that had a failure, and does not fire in a period with no findings
  - That, in a new environment, notification is placed before detection is enabled
  - That creation and destruction of the path go through the real Provider and AWS API. The creation order first appears in the apply to security, and destruction is not tried. Resources left after destruction (repository-wide/ADR-0401 (testing-policy) decision 12)
  - That the wiring AWS holds for the created rule, target, queue and alarms matches the declaration. Change after creation is checked by the env root's periodic drift detection

## Verification

- Checks per decision

  | Decision | Unit Test (`terraform test`, mock plan) | Policy Test (reference plan) | Outside the plan |
  | --- | --- | --- | --- |
  | 1 | There is one rule, it has no event bus argument (default), and the event pattern exactly matches the JSON of decision 1 | `PLAN-SECTOOL-09`: the declared rule name, the default event bus, `ENABLED`, no schedule expression and no role, the event pattern | Not placing it in other regions is fixed by the module having no `region` argument (no check) |
  | 2 | There is one target, its `arn` is the input Topic, it has no `role_arn`, `input`, `input_path` or `input_transformer`, and the two retry values are those of decision 2 | `PLAN-SECTOOL-10`: the rule's target is only the declared one, its `arn` matches the ARN of the `<project>-security-ops-notification` Topic built from values outside the notification module, it has no role and no event modification, and retry is the values of decision 2. That the Topic is in the same partition, region and account is also checked by a precondition | Actual delivery is the human confirmation (decision 7) |
  | 3 | The queue is standard and its retention period is 1,209,600 seconds. The queue policy document exactly matches one Allow (principal, Action, Resource, the source rule's ARN) and one Deny (non-TLS requests) | `PLAN-SECTOOL-10` and `11`: the target's dead-letter queue is the one queue ARN built from the name. The queue type, retention period and visibility timeout. The shape of the queue policy's Allow and Deny, and that the queue policy is attached to that queue (at the create plan, checked via the `configuration` reference). That the queue does not hold the policy and redrive settings as arguments is checked by the layer check (`conftest/hcl/layer`) | Actual writability is not checked |
  | 4 | The queue's key argument is the alias name. Besides the delegation of administration, the Key Policy document exactly matches the two EventBridge statements (decision 4) and the reader's statement (when the input is passed). When the input is not passed, there is no reader's statement | `PLAN-SECTOOL-11`: the queue's key argument and the key's alias name. `PLAN-SECTOOL-14`: besides the one delegation to the account with no cryptographic operations, the Key Policy holds only three statements: the statement for the declared reader permission set and the two EventBridge statements (also checked on the real plan. A plan where the root forgot to pass the reader's name fails). `PLAN-KMS-*`: the shape of the Key Policy's statements (the reader's statement is accepted by `PLAN-KMS-01` only for this key of the declared root). Checked only on the reference plan that passes the input | Actual decryption is the human confirmation (`dlq-read`) |
  | 5 | There are four alarms, and their names, namespace, metric names, dimension, statistic, period, number of evaluations, comparison and threshold, missing data treatment, the `-success-rate` expression and the three actions match exactly | `PLAN-SECTOOL-12`: the names, metrics, dimension, statistic, period, threshold, comparison, missing data treatment, expression and three actions (one Topic) of the four alarms. `PLAN-ALARM-01` (each of the three actions has one entry, with the same ARN) | That the metric names match the real ones is not checked |
  | 6 | — | — | That the entry point calls only `sqs:ReceiveMessage` is checked by the entry point's Go test (the list of writes per entry point). That the CI role has no Action to read, delete or move messages is checked by deployment-identity's Unit Test |
  | 7 | — | — | Human confirmation. That the CI role does not have `guardduty:CreateSampleFindings` is checked by deployment-identity's Unit Test (no Actions besides events and sqs. The list of GuardDuty Actions is pinned by a separate statement) |
  | 8 | Exact match of names | Exact match of names in `PLAN-SECTOOL-09`-`12`, and `PLAN-SECTOOL-13` (the rules, targets, queues, queue policies, queue redrive settings and alarms under the declared module are the same set as the declaration) | The names in the SCP statements are checked by organization-baseline's check |
  | Public input | Contract Test (type, default and validation of `dlq_reader_permission_set_name`) | — | — |

- The Policy Test runs on the reference plan and the real plan of the security workload (`plan.kms_key_policy` only on the reference plan). The expected partition, region, account and project are taken from values outside the notification module (the inline policy of the role CloudTrail assumes, and the name of the trail's Log Group)
- That the target is created after the queue policy is checked by the `depends_on` declaration (`conftest/hcl/resource_order`). That the queue is created after the key alias and Key Policy depends on the queue's precondition referring to the key ARN, and there is no check. The creation and destruction order in real AWS is not checked
- Real environment (human): after placing the path and at the monthly break-glass test, read the components with `make setup-security-tooling-notification-check`, send a sample finding with `make setup-security-tooling-sample-findings`, and see that it reaches Slack. Run `make setup-security-tooling-dlq-read` with the reader's role, and see that it can read and that messages are not deleted (when there are messages). Write the result in the Pull Request or the test record. The three entry points are added by a separate change that lands at the same time as the notification path
- Integration Test and E2E Test are not run in the real environment (repository-wide/ADR-0401 (testing-policy) decision 5). The observations that remain besides plan, the promotion apply and drift, and the failure modes they do not see, are recorded in the format of decision 12 of the same. **The remaining observations do not replace an Integration Test** (a human looks at one message on the success path once a month)

  | Failure mode | Remaining observation |
  | --- | --- |
  | Errors in the combination of Provider and AWS API (creation order, destruction order) | The creation order first appears in the apply to security. Nothing checks the destruction order (security's real resources are not destroyed) |
  | Drift after creation | The env root's periodic drift detection |
  | Failed destruction and leftovers | Nothing checks it (security's real resources are not destroyed) |
  | That EventBridge can publish to the Topic | Human confirmation (monthly) |
  | That EventBridge can write to a dead-letter queue with a customer managed key | Nothing checks it (a sample finding goes only through the success path. `dlq-read` confirms the reader when a message already exists) |
  | That findings of member accounts are notified | Nothing checks it (the human confirmation uses security's own sample finding) |
  | That a later change broke the path | Breakage of the wiring's shape, beyond what the mock test and Policy Test check, is not seen until the apply to security after the change and drift detection. Breakage of delivery is seen only by the human confirmation (monthly) and the delivery alarms in between. A finding not arriving cannot be distinguished from there being no finding |

## Consequences

- The security CI role has the permissions for the rule, target and dead-letter queue (deployment-identity/ADR-0201 (enumerated-permissions) decision 13)
- Finding notifications carry the account ID and resource ARNs to Slack, if Chatbot's rendering includes them
- "Generate sample findings" in the GuardDuty console creates sample findings of every type. The event pattern does not filter, so all of them match the rule. The runbook says to use the entry point instead of pressing it in the console
- security-tooling gains one public input (`dlq_reader_permission_set_name`)
- The monthly break-glass test procedure needs a step that sends a sample finding with the profile of the security break-glass role. The current 3.6 is a procedure that switches, in the console, to the management account and to the role of one of the members. There is no precedent for using a member's break-glass role from the CLI

## Conditions for revisiting

- When an env that places business workloads in us-east-1 appears
- When a usecase that places business workloads outside the provider's region appears
- When Security Hub cross-region aggregation is adopted
- When the organization restricts the regions in use by SCP
- When it turns out that findings were raised in a region other than the provider's region
- When it turns out that an event matching only the rule can be produced without stimulating the resident detector and real notification (move the delivery confirmation to CI)
- When it turns out that writing to the dead-letter queue or publishing to the Topic failed in the real environment
- When AWS documents the source key EventBridge carries when writing to the dead-letter queue
- When notifications bury other alerts
- When a consumer that processes findings automatically is placed
