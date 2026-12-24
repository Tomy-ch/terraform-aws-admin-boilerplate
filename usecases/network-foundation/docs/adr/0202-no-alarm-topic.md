# ADR-0202: Do not accept the notification destination of infrastructure alarms

- Status: Accepted
- Date: 2026-11-19
- Scope: network-foundation
- Related: repository-wide/ADR-0101

## Context

There is a rule that the notification destination of infrastructure alarms (the ARN of the SNS Topic that `ops-notification` outputs) is included in each use case's input contract. A CloudWatch metric alarm is held by the module that holds the resource emitting that metric. Of this use case's resources (VPC, subnets, Route Tables, the default Security Group, Flow Logs, the delivery role, the key, the Log Group), only the Log Group emits CloudWatch metrics. Its ingestion metric normally stops in a VPC with no ENIs (right after applying only this use case). Failures of Flow Logs delivery do not become metrics.

## Decision

1. Do not take the ARN of the notification destination Topic of infrastructure alarms as an input. Hold no alarms.
2. Do not place unused inputs. Do not add a setting for the sole reason of "just in case" (item 17 of repository-wide/ADR-0101 (architecture-principles) decision 8).
3. Add this use case to the exclusions of the notification destination rule. The reason is "it holds no resource that emits a metric worth notifying".

## Alternatives considered

### Option A: Receive the input but do not use it

It becomes an unused input. Wiring that does nothing remains on the env side that passes the value.

### Option B: Place an alarm on the stop of the Log Group's ingestion

It keeps firing in an environment where the stop is normal. Tilting it to the non-firing side detects nothing. The alarm would be placed in `modules/log-group`, and either every caller gains a Topic input, or an input switches whether the alarm exists.

## What is deliberately given up

- Notification of anomalies in the VPC foundation (this use case has no target metric)

## Guarantee scope

- That the inputs contain no Topic ARN is held by `variables.tf`.

## Verification

- `tests/contract.tftest.hcl` fixes the public outputs. The list of inputs is held by the public contract in the README.

## Consequences

- Even after `ops-notification` is implemented, the env wiring of this use case needs no Topic ARN.

## Conditions for revisiting

- When the state of a VPC or subnet comes to be emitted as a CloudWatch metric (for example, a subnet's free IPs).
- When failures of Flow Logs delivery become metrics.
