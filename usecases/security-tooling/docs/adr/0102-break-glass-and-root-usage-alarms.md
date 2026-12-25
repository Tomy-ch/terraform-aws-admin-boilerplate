# ADR-0102: Notify break-glass, root and `sts:AssumeRoot` usage with metric filters and alarms on the organization trail's Log Group

- Status: Accepted
- Date: 2026-11-27
- Scope: security-tooling
- Related: repository-wide/ADR-0207, repository-wide/ADR-0301, ops-notification/ADR-0001, ops-notification/ADR-0101, organization-baseline/ADR-0201, security-tooling/ADR-0001, security-tooling/ADR-0101

## Context

repository-wide/ADR-0301 decision 19 decides that sign-in of the break-glass IAM user and assumption of the break-glass role, and use of the management account's root and calls to `sts:AssumeRoot`, are always notified to the `ops-notification` Topic.

These events do not appear in a single region.

- IAM and STS events are recorded in us-east-1.
- An IAM user's `ConsoleLogin` is recorded in the region of the sign-in endpoint (AWS CloudTrail User Guide).
- The root's `ConsoleLogin` is recorded in one of us-east-1, us-east-2 and us-west-2 (the same).
- `sts:AssumeRoot` can be called only on a regional STS endpoint (AWS STS API Reference).

In the management account's event history, the break-glass user's `ConsoleLogin`, `AssumeRole` and `SwitchRole` appeared in ap-southeast-2, and the root's `ConsoleLogin` appeared in us-east-1, us-east-2 and us-west-2 (2026-11-27).

Amazon EventBridge delivers CloudTrail events to the bus of each region. Without a trail, it does not deliver them (Amazon EventBridge User Guide).

The multi-region organization trail of security-tooling/ADR-0101 gathers the events of every region into one Log Group.

## Decision

1. Place metric filters on the organization trail's Log Group (security-tooling/ADR-0101 decision 5), and place alarms on those metrics. The alarms send to the `ops-notification` Topic in the security account. The sender is `cloudwatch`, which is among the fixed senders of `ops-notification` (ops-notification/ADR-0101).
2. The metric filters match the following five events.
   - Root usage
   - The break-glass user's `ConsoleLogin`
   - The break-glass role's `AssumeRole`
   - Console `SwitchRole` to the break-glass role
   - `AssumeRoot`

   The break-glass user and role are identified by the path `/break-glass/` (organization-baseline/ADR-0201). The root usage filter matches the string of Security Hub CloudWatch.1.
3. Each alarm uses a sum of 1 or more, a period of 1 minute and 1 evaluation. `treat_missing_data` is `notBreaching`, and the three actions contain only the Topic (repository-wide/ADR-0102 (use-case-centric-scope) decision 24).
4. "The `ops-notification` Topic" in repository-wide/ADR-0301 decision 19 is read as the `ops-notification` Topic in the security account. The alarms and the Topic are in the same security account, so notification does not cross accounts (ops-notification/ADR-0001).
5. The metric filters and alarms of Security Hub CloudWatch.2 through CloudWatch.14 (the CIS monitoring items) are not placed here. The record of this departure is held by the "Departures from official recommendations" section below (repository-wide/ADR-0207 decision 11).

## Departures from official recommendations

- Official recommendation departed from: Security Hub CloudWatch.2 through CloudWatch.14 (the monitoring items of CIS AWS Foundations Benchmark v1.2.0 and v1.4.0: monitoring of unauthorized API calls, sign-in without MFA, and changes to IAM, CloudTrail, Config, Security Groups, Network ACLs, route tables, VPCs and others)
- Reason for departing: repository-wide/ADR-0301 decision 19 mandates notification only for the events of decision 2. GuardDuty finding notification (security-tooling/ADR-0103 (guardduty-finding-notification)) carries threat detection and does not replace the monitoring of configuration changes these items watch. These items are decided together with which standards to enable in Security Hub and how to notify their findings
- Use case constraint: each item's filter string and the volume of notifications can overlap with other paths of organization detection. Placing them before the overlap is decided notifies the same event twice
- Impact: for security, these changes are not notified by alarm. Availability and cost are not affected
- Alternative: place all CIS items at once in this ADR
- Condition for revisiting: when the standards to enable in Security Hub and the notification of their findings are decided

## Alternatives considered

### Option A: Place an Amazon EventBridge rule in every region and forward to the home region's bus

It sends one message per event, and the body can carry the principal's name, the source IP and the time.

However, it requires the following.

- Forwarding rules (the number of regions enabled by default minus home) and the home rule
- A forwarding role, and a target role that sends to the Topic
- The `ENABLED_WITH_ALL_CLOUDTRAIL_MANAGEMENT_EVENTS` state on the rules that catch `sts:AssumeRole` (on both the forwarding and the receiving side)

There are further costs.

- A change to the inputs adding the target role to the users of the `ops-notification` key is required (the conditions for revisiting of ops-notification/ADR-0101).
- The rules can only be placed on the bus of the management account where the events arrive, which contradicts security-tooling/ADR-0001 decision 1.
- When an opt-in region is enabled in the management account, that region has no rule.

### Option B: Place both Option A and the adopted option

It loses the advantages of the adopted option (no per-region rules and roles, and no change to the `ops-notification` contract).

### Evaluation

| Criterion | Option A | Option B | Adopted |
| --- | --- | --- | --- |
| Security | Medium (opt-in regions are missed) | High | High |
| Testability | Low (can be confirmed only by actual use) | Low | High (can be confirmed through to Slack with `set-alarm-state`) |
| Contract Clarity | Low (the `ops-notification` contract changes) | Low | High |
| Maintainability | Low (per-region rules) | Low | High |
| Scope Control | Low | Low | High |

The criteria are defined in repository-wide/ADR-0101 (architecture-principles).

## What is deliberately given up

- One message per event. Repeated use while the alarm is in ALARM does not add notifications.
- The principal's name, the source IP and the switched-to account in the body. The notification goes only as far as the event type, and the recipient reads the details in CloudTrail.
- Speed. Delivery from CloudTrail to CloudWatch Logs is delayed by about 5 minutes on average, with no guarantee. The alarm's evaluation period adds to this.

## Guarantee scope

- Guaranteed: the metric filters for the five events of decision 2, and the alarms watching their metrics, are on the organization trail's Log Group. The three actions of each alarm point only to the `ops-notification` Topic in the same account and region
- Not guaranteed: that the filters match actual events. The field names are absent from the AWS documentation or have no example, and were taken from events in the management account's event history. If the shape of CloudTrail events changes, the filters silently stop matching. A failed sign-in of the break-glass user (which has no `userIdentity.arn`)

## Verification

- The change that places the filters and alarms adds a Unit Test. It pins the filter strings and the alarms' threshold, period, `treat_missing_data` and three actions
- The Policy Test (`PLAN-SECTOOL-07`) checks that the declared filters and alarms exist, that the filters are placed on the organization trail's Log Group, that the alarms watch their metrics, that no two declared events point to the same filter or alarm, and that the Log Group has no filter outside the declaration (a filter whose Log Group is not fixed at plan is also rejected as outside the declaration); `PLAN-ALARM-01` checks that the three actions point only to the same Topic
- A human confirms delivery to Slack with `set-alarm-state`, and that the filters match the events in the monthly break-glass test (`docs/setup/organization-baseline.md` 3.6)

## Consequences

"Notification arrives" in `docs/setup/organization-baseline.md` 3.6 becomes confirmed in the Slack channel of the security account.

## Conditions for revisiting

- When carrying the principal, the source IP and the time in each notification becomes a requirement (Option A)
- When a delay shorter than 5 minutes becomes a requirement
- When the standards to enable in Security Hub and the notification of their findings are decided (decision 5)
