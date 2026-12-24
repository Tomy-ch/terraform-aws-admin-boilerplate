# ADR-0301: Notify the same account's notification Topic when writes to the archive Bucket stop for one hour

- Status: Accepted
- Date: 2026-11-19
- Scope: audit-evidence
- Related: repository-wide/ADR-0207, audit-evidence/ADR-0103

## Context

Operations such as stopping the trail, rejecting delivery with the Bucket Policy, or stopping the key do not delete evidence already written, but they keep later evidence from being recorded. A metric alarm for notification is owned by the module that owns the resource emitting that metric, and sends to the same account's notification Topic (repository-wide/ADR-0102 (use-case-centric-scope) decisions 23 and 24). The organization trail delivers every few minutes.

S3 request metrics emit no metric during periods without requests.

## Decision

1. Place in `internal/archive-bucket` request metrics that count under `AWSLogs/` of the Bucket, and an alarm that fires when the 1-hour sum of `PutRequests` is less than 1.
2. Read a missing metric as a stall (`treat_missing_data = "breaching"`).
3. Put only the Topic of the input `notify_topic_arn` in the three actions (alarm, OK, insufficient data), and enable `actions_enabled`. The Topic is limited to the same account and region as the Bucket.

## Alternatives considered

### Option A: Have no alarm, and do not receive a Topic

No one notices an evidence stall. It falls outside the rule that a use case owning a resource that emits a metric worth notifying receives a Topic (repository-wide/ADR-0102 (use-case-centric-scope) decision 25).

### Option B: Place stall detection on the organization trail side

What can observe the stall is the Bucket that receives the writes, and this use case owns the resource that emits the metric.

### Evaluation

| Axis | Option A | Option B | Adopted |
| --- | --- | --- | --- |
| Security | Low | Medium | High |
| Testability | High | Medium | High |
| Contract Clarity | Medium | Low | High |
| Maintainability | High | Medium | Medium (the cost of request metrics) |
| Scope Control | High | Low | High |

For the definitions of the axes, see repository-wide/ADR-0101 (architecture-principles).

## What is deliberately given up

Detecting a stall of the trail alone. While Config is writing, the alarm does not fire even if the trail stops.

## Guarantee scope

- Guaranteed: the alarm's metric, period, threshold and `treat_missing_data` are as in decisions 1 and 2, and the three actions point only to the input Topic
- Not guaranteed: that the alarm fires on an actual stall

## Verification

- Unit Test: `internal/archive-bucket/tests/alarm.tftest.hcl` confirms the alarm's values with a mock apply
- Policy Test: `PLAN-ALARM-01` (the three actions point only to the same single SNS Topic; the basis is repository-wide/ADR-0102 (use-case-centric-scope) decision 24, and it applies to every metric alarm), `PLAN-AUDIT-00` (the alarm is in the input)
- Security: Checkov CKV_AWS_319 checks `actions_enabled`

## Consequences

The monthly cost of request metrics and the alarm is incurred.

## Conditions for revisiting

- When a requirement arises to detect a stall of the trail alone
- When a metric split by prefix per writer is needed
