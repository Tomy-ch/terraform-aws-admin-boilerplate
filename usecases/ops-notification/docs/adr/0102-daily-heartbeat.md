# ADR-0102: A human watches the liveness of the notification path through a daily heartbeat at 09:00 (Asia/Tokyo)

- Status: Accepted
- Date: 2026-11-19
- Scope: ops-notification
- Related: repository-wide/ADR-0207, repository-wide/ADR-0301, ops-notification/ADR-0001, ops-notification/ADR-0201

## Context

Infrastructure alarms send not a single message in normal times, so a broken path (Topic, key, Chatbot configuration, Slack authorization) goes unnoticed. An alarm that sends to the same Topic cannot report a failure of that path. There is no mechanism that watches liveness from outside the account (#97).

EventBridge Scheduler can call SNS Publish as a templated target, and passes the scheduled time (`<aws.scheduler.scheduled-time>`) substituted into the body (EventBridge Scheduler User Guide "Templated targets", "Context attributes"). The `aws:SourceArn` in the execution role's trust must be the ARN of the schedule group (the same, "Confused deputy prevention"). Amazon Q Developer in chat applications renders JSON that has `version`, `source` and `content.description` as a custom notification (its Administrator Guide, "Custom notifications"). The documentation does not state that Scheduler can send to a Topic in another region.

## Decision

1. For each Topic, place a dedicated schedule group, and a schedule at 09:00 (`Asia/Tokyo`) every day with `flexible_time_window` OFF. In the accounts that place the us-east-1 Topic (ops-notification/ADR-0001 decision 1), place that schedule group and schedule with the resource's `region = "us-east-1"`, and end their names with `-us-east-1`. The target is the Topic, and the body is custom notification JSON (the title shows that it is not an alert, and the description carries the env, region and scheduled time; the region distinguishes which Topic the heartbeat passed through; it carries no account ID and no ARN). Scheduler substitutes `<aws.scheduler.scheduled-time>` inside the raw input, so revert the escaping into which `jsonencode` turned `<` `>`, and place the token as is in the raw input.
2. Use one execution role, and limit its trust to `scheduler.amazonaws.com` with `aws:SourceAccount` and with `aws:SourceArn` (`StringEquals`) of the ARNs of the placed schedule groups (one or two). Splitting the role per region makes the name exceed IAM's 64-character limit, and requires a contract change that shortens the length limit of `project`. The only permission is `sns:Publish` on the placed Topics (one or two). The key's cryptographic operations are allowed by the Key Policy of the Topic's key, limited to via SNS (repository-wide/ADR-0301 (least-privilege-policy) decision 12). The role ARN that the Key Policy names is built from the name, not from the attribute of the role resource. The attribute is not determined at plan until creation, and the Policy Test cannot read a Key Policy with an undetermined Principal. Because the ARN can be built from the name, dependency resolution through resource references suffices, and no prefix pattern is needed (repository-wide/ADR-0301 decision 11). `depends_on` on the output orders creation after the role.
3. Set retry explicitly to 185 attempts and 3600 seconds. A heartbeat delayed by a day cannot be distinguished from the next day's heartbeat. Do not place a DLQ.
4. It is a form in which a human notices. The person watching the channel notices that the morning heartbeat has not arrived, and confirms the cause by the procedure in the README. Do not place automated detection.
5. The time and the timezone are an independent judgment (repository-wide/ADR-0207 (default-value-policy) decisions 3 and 4; there is no official recommended value). 09:00 `Asia/Tokyo` is adopted as a time aligned with the start of the working day, at which "it has not arrived" can be noticed. It is not an input.
6. Do not put a stop control (an input of `state = "DISABLED"`) in the contract. To stop it, change it through the Git path.
7. Do not use a customer managed key for the encryption of the schedule. Keep the AWS owned key (do not set `kms_key_arn`). SEC08-BP02 "Enforce encryption at rest" of the AWS Well-Architected Framework (latest edition, updated 2026-11-16) maps keys to data classification, calls using one key regardless of classification an anti-pattern, and says to choose a customer managed key when a classification requires owning its own decryption policy. The heartbeat body is a fixed text with no sensitive values, and a CMK only adds users (Scheduler and the principal that creates the schedule) to the Key Policy without adding protection. Suppress Checkov's CKV_AWS_297 on `aws_scheduler_schedule.this` in `internal/heartbeat/main.tf` (repository-wide/ADR-0501 (development-tooling-composition) decision 13), and make this decision the canonical source of that reason. It is withdrawn when the body holds sensitive values.

## Alternatives considered

### Option A: A fixed time in UTC

It includes no user's circumstances, but it does not match the start of the working day in Japan, and noticing is delayed.

### Option B: An hourly heartbeat

Noise increases, and alerts get buried. Once a day suffices to confirm liveness.

### Option C: An SQS DLQ

It has no reader. A failure is noticed by the heartbeat not arriving. The Scheduler documentation does not state a DLQ as a recommendation.

### Option D: An alarm that reports Scheduler failures

It passes through the same path, so it cannot report a failure of the path.

## What is deliberately given up

- Automated detection of the heartbeat's absence
- Users choosing a time other than 09:00 or a timezone other than the fixed one
- The morning heartbeat being a single message (in an account that holds the us-east-1 Topic, two messages arrive from two Topics)

## Guarantee scope

The fixed values, body, and trust and permission documents of the two schedules are seen by the Unit Test (`internal/heartbeat/tests/`), and the shape of the trust and the permissions is seen by the Policy Test (`PLAN-NOTIFY-04` and `05`). That the heartbeat actually reaches Slack, and that it stops arriving on a broken path, are the design intent, and are confirmed only by the arrival after the apply of the management account.

## Verification

"Failures the heartbeat sees" under "Verification" in the README, and the procedure a human confirms.

## Consequences

The Scheduler schedule creates nothing outside Terraform. If the templated target substitution in the heartbeat body does not work with SNS, change the body to a fixed string.

## Conditions for revisiting

- When the heartbeat body holds sensitive values (decision 7)
- When a mechanism that watches liveness from outside the account (obp) is in operation
- When the start of the working day in operation, or the timezone of the people watching notifications, changes
- When `<aws.scheduler.scheduled-time>` turns out not to be substituted in an SNS templated target
