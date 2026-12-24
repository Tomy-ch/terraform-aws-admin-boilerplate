# ADR-0101: Send budget and anomaly notifications only to one Topic in the same account, and do not use budgets as a stopping mechanism

- Status: Accepted
- Date: 2026-11-19
- Scope: finops
- Related: repository-wide/ADR-0204, repository-wide/ADR-0207, repository-wide/ADR-0402, finops/ADR-0001

## Context

Each account's `ops-notification` holds the notification Topic, and the liveness of the notification path is watched by a daily heartbeat to the Topic. The destination of a Budgets notification is email or an SNS Topic, and the destination of a Cost Anomaly Detection subscription is email or an SNS Topic; over SNS, only immediate notifications (`IMMEDIATE`) can be received. A subscription can hold one Topic.

Budgets has a delay of a few hours to a day in reflecting billing data. A budget action attaches IAM or SCP policies and stops EC2 or RDS when the budget is exceeded.

The AWS documentation shows no recommended values for the budget notification thresholds or for the Cost Anomaly Detection notification threshold. The console's budget template says it notifies "when exceeded, or when forecasted to exceed", but shows no values.

## Decision

1. Send budget and anomaly notifications only to the one Topic of `ops-notification` in the same account. Have no email destination.
2. Set the frequency of the Cost Anomaly Detection subscription to `IMMEDIATE`.
3. Have no budget actions. Budgets are used to detect leftover resources, and are not made a mechanism that stops things.
4. Fix the budget notifications to three: when actual spend exceeds 85% of the budget, when actual spend exceeds 100%, and when the forecast exceeds 100%.
5. Send an anomaly notification when the impact amount is at least the input amount and also at least 40% of the expected value. The 40% is fixed.
6. The values of decisions 4 and 5 are independent judgments, because there is no clear official recommendation (repository-wide/ADR-0207 (default-value-policy) decision 3 item 6 and decision 4). The values are chosen as follows.
   - Actual 85%: notifies once before the overrun, and places a step at which action can be taken in the remaining days of the month
   - Actual 100%: the overrun itself
   - Forecast 100%: notifies of an expected overrun without waiting for the end of the month. The forecast needs about five weeks of usage data, so in a new account only the two actual-spend notifications work
   - Anomaly 40%: with an amount threshold alone, small fluctuations relative to the expected value also become notifications in accounts with large costs. To drop overshoots below 40% of the expected value as daily fluctuation, the percentage is layered with AND

## Alternatives considered

### Option A: Receive the email destination as input

The destination goes outside the monitoring of the notification path's liveness, and a personal address enters state. The daily and weekly summaries of Cost Anomaly Detection can be received only by email.

### Option B: Receive the notification thresholds and expression as input

The list of budget notifications and the anomaly threshold expression (`threshold_expression`) are Provider and API representations (repository-wide/ADR-0204 (no-generic-escape-hatch)). It would make users choose how to configure them (repository-wide/ADR-0207 (default-value-policy) decisions 7 and 9).

### Option C: Stop with budget actions

A role with permission to stop is needed, and because of the reflection delay, the point at which things stop lags the budget overrun by a day.

### Evaluation

| Axis | Option A | Option B | Option C | Adopted |
| --- | --- | --- | --- | --- |
| Security | Low (the destination enters state) | Medium | Low (permission to stop) | High |
| Testability | Medium | Low | Low | High |
| Contract Clarity | Medium | Low | Medium | High |
| Maintainability | Medium | Low | Low | High |
| Scope Control | Low (a path outside liveness monitoring) | Low | Low | High |

For the definitions of the axes, see repository-wide/ADR-0101 (architecture-principles).

## What is deliberately given up

- Daily and weekly summaries of anomalies
- Users choosing the thresholds and the list of notifications
- Stopping automatically on a budget overrun

## Guarantee scope

- Guaranteed: the destination of the budget notifications and the anomaly subscription is the same single Topic, with no email. The subscription frequency is `IMMEDIATE`. The input plan has no creation or update of budget actions. The values of decisions 4 and 5. The Topic is in the same partition and account as the budget (the resource precondition fails it in the plan)
- Not guaranteed: watching the prevention of cross-account sending with the Policy Test. The Policy input does not have the caller's account, so only the precondition and the Unit Test watch it. Notifications reaching the Topic (`ops-notification` holds the Topic policy and the key policy; AWS shows no example key policy statement for Budgets to send to an encrypted Topic). The time from a budget overrun to the notification

## Verification

- Unit Test: `internal/budget/tests/budget.tftest.hcl` confirms the derivation of the three budget notification thresholds and the destination, and `internal/cost-anomaly/tests/anomaly.tftest.hcl` confirms the derivation of the subscription's destination and threshold, by exact match on mock plans. Both `tests/` confirm that the precondition fails a Topic in another partition or account
- Policy Test (`make tf-policy`): `PLAN-FINOPS-01` fails creation and update of budget actions, `PLAN-FINOPS-02` fails budgets without notifications and the number of email destinations and Topics in notifications, `PLAN-FINOPS-03` fails the subscription's destination and frequency, and `PLAN-FINOPS-05` fails a mismatch between the Topics of the budget and the subscription, and input in which a budget and a subscription do not come one each per use case instance. 02 and 03 also fail values not determined in the plan. `PLAN-FINOPS-00` fails if budgets and subscriptions are absent from the input

## Consequences

The Topic policy and key policy of `ops-notification` need to allow sending by `budgets.amazonaws.com` and `costalerts.amazonaws.com`.

## Conditions for revisiting

- When AWS shows recommended values for the budget notification thresholds or the anomaly notification threshold
- When Cost Anomaly Detection can send summaries over SNS
- When the need to stop on a budget overrun appears as a use case requirement
