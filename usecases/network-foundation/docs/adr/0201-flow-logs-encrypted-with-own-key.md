# ADR-0201: Encrypt Flow Logs with this use case's key, and make only the delivery role's DescribeLogGroups Resource "*"

- Status: Accepted
- Date: 2026-11-19
- Scope: network-foundation
- Related: repository-wide/ADR-0207, repository-wide/ADR-0301, repository-wide/ADR-0402

## Context

`modules/vpc` holds the VPC-level Flow Logs (`ALL`) and their delivery role, and receives the ARN of the destination Log Group as an input. `modules/log-group` makes encryption with a key mandatory. The delivery role's permission policy makes only `logs:DescribeLogGroups`, which has no resource-level permissions, Resource `"*"` (Amazon CloudWatch Logs in the Service Authorization Reference). The Policy `plan.iam_action_wildcard` does not allow an Allow on Resource `"*"` other than for the declared Actions (PLAN-IAM-03).

## Decision

1. This use case holds one key for the Flow Logs Log Group (`modules/kms`, alias `<project>-<env>-network-flow-logs`). The key's Key Policy allows the CloudWatch Logs service to encrypt only this Log Group, through the encryption context.
2. The composition order is `modules/kms` -> `modules/log-group` -> `modules/vpc`. The ARN of the Log Group is passed to `modules/vpc` as a resource reference, so that destroy goes Flow Logs first, then the Log Group.
3. Put `logs:DescribeLogGroups` in `resource_wildcard_actions` of `conftest/plan/decl.json`. The basis is the Service Authorization Reference in the Context (repository-wide/ADR-0301 (least-privilege-policy) decision 9).
4. The field set of the Flow Logs `log_format` is an independent judgment fixed by `modules/vpc` (priority 6 of repository-wide/ADR-0207 (default-value-policy) decision 3), and this use case inherits it as the first caller. The use of each field is held by `modules/vpc/README.md`. The reason is to determine, in after-the-fact investigation, the original source and destination of traffic that crossed an intermediate ENI such as a NAT Gateway, connection attempts (SYN), and the direction and path of traffic.
5. That the rules of the default Security Group are empty, that Flow Logs are `ALL` and destined for CloudWatch Logs, the Condition of the delivery role's trust, and that the Flow Logs Log Group is encrypted with this use case's key, are fixed by Policy (PLAN-NET-01 to 03 and 05 of `plan.network_foundation`). Checkov and Trivy do not see the rules of the default Security Group (confirmed by mutation).

## Alternatives considered

### Option A: Receive another use case's key

No use case holds an account-level log key. Receiving one would make the path that passes the Log Group's name to the Key Policy cross use cases.

### Option B: Default encryption with a key held by AWS

It violates the invariant of `modules/log-group`.

### Option C: Make `log_format` the AWS default (v2)

The original source and destination of traffic through a NAT Gateway are unknown.

## What is deliberately given up

- A configuration that does not split keys per Log Group (this use case has one Log Group)
- After destroy, the key remains during the deletion grace

## Guarantee scope

- The key's alias and the Log Group's name are seen by `tests/composition.tftest.hcl`, and that the Log Group's ARN is passed to the output is seen by `tests/contract.tftest.hcl`. That the Log Group is encrypted with this key is seen by PLAN-NET-05.
- The shape of the key's Key Policy is seen by `plan.kms_key_policy`, and the range of the delivery role's Resource `"*"` is seen by `plan.iam_action_wildcard`.
- That Flow Logs arrive with a delivery role that does not hold `logs:CreateLogGroup` has not been confirmed (a deviation of `modules/vpc`).

## Verification

- `conftest/plan/network_foundation_test.rego`, `tests/composition.tftest.hcl` and `tests/contract.tftest.hcl`

## Consequences

- There is one key per environment, and the key is charged.

## Conditions for revisiting

- When a use case that holds an account-level log key exists.
- When `logs:DescribeLogGroups` gains resource-level permissions.
