# ADR-0202: Place a PacketsDropped alarm on each interface endpoint

- Status: Accepted
- Date: 2026-12-08
- Scope: private-aws-access
- Related: repository-wide/ADR-0207, private-aws-access/ADR-0101

## Context

There is a rule that the notification target for infrastructure alarms (the SNS Topic ARN that `ops-notification` outputs) is included in each use case's input contract (repository-wide/ADR-0102 (use-case-centric-scope) decision 25). In a VPC with no route out of the VPC, the endpoints are the only path to AWS services.

An interface endpoint emits metrics into the CloudWatch namespace `AWS/PrivateLinkEndpoints`. `PacketsDropped` is the number of packets the endpoint dropped, and the AWS documentation says an increase in it can indicate a fault in the endpoint or the endpoint service. The metric is reported only for the minutes in which the endpoint received traffic. Gateway endpoints emit no metrics. Denials by the endpoint policy and Security Groups appear in no metric.

AWS has no official recommended value for the alarm threshold.

## Decision

1. Receive the notification target Topic ARN with the input `notify_topic_arn`. Confirm with a plan `precondition` that the Topic is in the same partition, region and account as the endpoint.
2. Place one `PacketsDropped` alarm per interface endpoint. The dimensions are the combination of `Endpoint Type`, `Service Name`, `VPC Endpoint Id` and `VPC Id` that points to that endpoint.
3. The alarm fires when the 5-minute sum exceeds 0 three times in a row. This value is this repository's judgment (repository-wide/ADR-0207 (default-value-policy) decision 4). It does not fire on a single drop, and treats drops that last 15 minutes as a fault.
4. While there is no metric, treat it as not exceeding the threshold (`notBreaching`). On an endpoint with no traffic, the absence of the metric is normal.
5. Send the three actions (alarm, OK, insufficient data) to the same Topic.
6. Do not place alarms on gateway endpoints.

## Alternatives considered

### Option A: Do not receive a notification target, and hold no alarms

Endpoint faults could be known only through errors on the consumer side. The reason for exemption from the notification target rule (holding no resource that emits metrics worth notifying) does not apply to interface endpoints.

### Option B: Fire on a loss of traffic (`ActiveConnections` is 0)

It cannot distinguish periods when consumers are not running from faults.

### Option C: Fire on a single drop

`PacketsDropped` can also count drops that are not faults. An alarm that keeps firing stops being read.

## What is deliberately given up

- Detecting a loss of traffic
- Detecting denials by the endpoint policy and Security Groups (they do not appear in metrics)
- Detecting faults of gateway endpoints

## Guarantee scope

- Unit Tests and Policies (`PLAN-PAA-08`, `plan.metric_alarm_actions`) check that there is one alarm per interface endpoint, that it fires when the `PacketsDropped` sum exceeds 0, that its actions are enabled, and that the three actions point to the same Topic. Only the Unit Tests check the evaluation period and count.
- Unit Tests check, by matching the resource reference, that the alarm's dimensions point to that endpoint's own ID. The endpoint ID is not decided until creation, so the Policy checks only up to the set of dimension keys. That the created alarm's dimensions match the created endpoint's ID is not confirmed on real AWS (repository-wide/ADR-0401 (testing-policy) decision 12).
- That the threshold catches real faults is not guaranteed. It is corrected through observation.

## Verification

- `internal/interface-endpoints/tests/alarm.tftest.hcl`.
- `conftest/plan/private_aws_access.rego`.

## Consequences

- env passes the `topic_arn` of `ops-notification` to this use case.
- In an env with no consumer, there are no endpoints, so there are no alarms either.

## Conditions for revisiting

- When the normal value of `PacketsDropped` becomes known through observation (fix the threshold of decision 3).
- When AWS adds a metric that indicates endpoint denials or loss of traffic.
- When AWS publishes recommended values for alarms on this metric.
