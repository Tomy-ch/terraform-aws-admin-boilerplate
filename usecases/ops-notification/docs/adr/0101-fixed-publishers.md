# ADR-0101: Fix the Topic's publishers to budgets, cloudwatch, costalerts and events (cloudwatch for the us-east-1 Topic), and do not make them an input

- Status: Accepted
- Date: 2026-11-19
- Scope: ops-notification
- Related: repository-wide/ADR-0201, repository-wide/ADR-0207, repository-wide/ADR-0301, ops-notification/ADR-0001

## Context

`publishers` of `modules/sns` and `users.services.sns` of `modules/kms` receive the AWS services that publish to the Topic and the key. To publish to an encrypted Topic, both the Topic Policy and the Key Policy must allow the publisher. If one of them is missing, the notification is silently rejected.

An alarm is held by the module of the resource that emits the metric (repository-wide/ADR-0102 (use-case-centric-scope) decision 23). That the Topic and the key accept publish from CloudWatch is held by this use case. Modules that hold alarms appear in any use case, and the Topic side does not know that a publisher has been added. The `aws:SourceAccount` condition is not evaluated until after plan, so the side holding the alarm also has no means to confirm at plan "whether the Topic accepts me".

The publishers in use are CloudWatch (alarms), EventBridge (rules such as GuardDuty detections), and Budgets and Cost Anomaly Detection (`finops`). Cost Anomaly Detection sends as `costalerts.amazonaws.com` through an SNS subscription (AWS Cost Management User Guide "Creating an Amazon SNS topic for anomaly notifications").

## Decision

1. Fix the publishers to the four `budgets`, `cloudwatch`, `costalerts` and `events`, and do not make them an input of the public contract. Fix the publishers of the us-east-1 Topic (ops-notification/ADR-0001 decision 1) to `cloudwatch` only. This is because the reason to place this Topic is alarms on metrics emitted only in us-east-1. Budgets and Cost Anomaly Detection can send to the Topic in the provider's region, and no publisher sends from an EventBridge rule in us-east-1.
2. Pass the same fixed set to `publishers` of `modules/sns` and to `users.services.sns[*].publishers` of `modules/kms` (for the us-east-1 Topic and key, pass the `cloudwatch` set to the documents of the same form in `internal/`).
3. Even in an account with no publisher, the Topic in the provider's region allows the same four. The us-east-1 Topic allows `cloudwatch` in the accounts that place it (ops-notification/ADR-0001 decision 1). The only widening is that four services in the same account can send to the Topic (a fixed value of `aws:SourceAccount`; EventBridge names the Topic in the encryption context).
4. The match of the publishers between the Topic Policy and the Key Policy is seen by the Policy Test (`PLAN-NOTIFY-01` and `02`).

## Alternatives considered

### Option A: Make `publishers` an input, and let the env add publishers

If a change that adds a module holding an alarm forgets to update the env's `publishers`, the alarm fires but the notification is silently rejected by the Topic Policy and the Key Policy. This has the same shape as the worst failure of this use case, and there is no means to detect it at plan.

### Option B: Add `cloudwatch` only in accounts where a module holding an alarm appears

For the same reason as Option A, a change that forgets to add it cannot be detected.

### Option C: Allow the four on the us-east-1 Topic as well

It aligns with the Topic in the provider's region, but adds three permissions with no one to send.

## What is deliberately given up

- Not holding unused permissions in accounts with no publisher

## Guarantee scope

The fixed set is seen by `tests/composition.tftest.hcl`, and that the publishers of the Topic Policy and the Key Policy match the declared set is seen by the Policy Test. That the four paths actually deliver without being rejected is not guaranteed. A human confirms it by the arrival after apply (the "Verification" of the README, repository-wide/ADR-0401 (testing-policy) decision 12).

## Verification

`tests/composition.tftest.hcl`, `plan.ops_notification` (`PLAN-NOTIFY-01` and `02`).

## Consequences

Adding a publisher requires a change to this use case and to the vocabulary of `modules/sns` and `modules/kms`.

## Conditions for revisiting

- When a publisher other than the four is needed that sends to the Topic from a service in the same account
- When EventBridge sending turns out to be rejected by the encryption context condition (move to a form in which the publisher's use case holds a role)
- When a publisher that sends from an EventBridge rule in us-east-1 is needed (add `events` to the us-east-1 Topic)
