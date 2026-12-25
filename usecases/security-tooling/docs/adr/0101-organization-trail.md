# ADR-0101: Place the organization trail to record management event reads and writes in all regions and send them to audit-evidence and CloudWatch Logs

- Status: Accepted
- Date: 2026-11-27
- Scope: security-tooling
- Related: repository-wide/ADR-0206, repository-wide/ADR-0207, audit-evidence/ADR-0001, audit-evidence/ADR-0102, audit-evidence/ADR-0201, security-tooling/ADR-0001, security-tooling/ADR-0102

## Context

An organization trail delivers the events of the management account and every member account to the same S3 Bucket, CloudWatch Logs and Amazon EventBridge (AWS CloudTrail User Guide "An organization trail is a configuration that enables delivery of CloudTrail events in the management account and all member accounts ... to the same Amazon S3 bucket, CloudWatch Logs, and Amazon EventBridge"). A multi-region trail gathers the events of every region into one destination.

`audit-evidence` holds, in the log-archive account, the Object Lock Bucket and key that receive the organization trail's delivery. The Bucket Policy and Key Policy can be built from the trail's name, the ID of the owning management account, the organization ID and the region before the trail exists (audit-evidence/ADR-0102 and 0201).

Security Hub CloudTrail.1 (a multi-region trail that records management event reads and writes), CloudTrail.2 (encryption at rest), CloudTrail.4 (log file validation) and CloudTrail.5 (integration with CloudWatch Logs) apply to this trail.

## Decision

1. Place one organization trail, multi-region. Its home region is the provider's region.
2. Record only management event reads and writes. For data events, the change that decides which ones are needed adds the selector.
3. Enable log file validation.
4. The destination is the `audit-evidence` Bucket in the log-archive account. Always set `kms_key_id` to the `audit-evidence` key. The trail's name is a fixed name equal to the value passed to `writers.cloudtrail_organization_trail.trail_name` of `audit-evidence`.
5. Send to CloudWatch Logs. The Log Group is placed in the security account, retained for 365 days or more, and encrypted with this use case's customer managed key. The IAM permissions of the role CloudTrail assumes are only `logs:CreateLogStream` and `logs:PutLogEvents` on that Log Group. Cryptographic operations on that Log Group's key are allowed by the key's Key Policy, which names the role and limits the condition `kms:ViaService` to `logs.<region>.amazonaws.com` and `kms:EncryptionContext:aws:logs:arn` to that Log Group. The Actions enumerate the set in the example of "Permissions for reading and writing encrypted log data" in the CloudWatch Logs User Guide. CloudWatch Logs requires this permission of a principal that calls `PutLogEvents` on a Log Group encrypted with a customer managed key. The role example in the CloudTrail User Guide does not mention it.

## Alternatives considered

### Option A: Place a management-account-only trail first

It can be placed without waiting for the security and log-archive wiring. A management account trail can later be changed into an organization trail (AWS CloudTrail User Guide). However, the Log Group and role are limited to those in the calling account, so moving to the security account requires recreation. If the storage Bucket is placed in the management account, it has no Object Lock, and the recorded principal can delete it.

### Option B: Record data events from the start

The volume and cost of the records are unknown until the trail is placed. Adding them later only adds a selector and involves no recreation.

### Option C: Do not send to CloudWatch Logs

It departs from CloudTrail.5, and the notification path of security-tooling/ADR-0102 disappears. No ingestion cost is incurred.

### Evaluation

| Criterion | Option A | Option B | Option C | Adopted |
| --- | --- | --- | --- | --- |
| Security | Low (the recorded side can delete it) | High | Medium (no notification path) | High |
| Testability | Medium | Medium | Medium | Medium (real delivery comes after the wiring) |
| Contract Clarity | Low (the location changes later) | High | High | High |
| Maintainability | Low (recreation required) | Medium (cost is unpredictable) | High | High |
| Scope Control | Medium | Low | High | High |

The criteria are defined in repository-wide/ADR-0101 (architecture-principles).

## What is deliberately given up

Recording data events. S3 object reads and writes and Lambda invocations are not recorded until a selector is added.

## Guarantee scope

- Guaranteed: the organization trail's arguments (decisions 1-4), the Log Group's retention, encryption and deletion protection, and the IAM permissions of the role CloudTrail assumes (decision 5) are values fixed at plan (Unit Test and Policy Test `plan.security_tooling`)
- Not guaranteed: the CloudWatch Logs ingestion cost. The volume is confirmed with the Log Group's `IncomingBytes` after the trail is placed. That the trail actually reaches its destinations (observation in the real environment. security-tooling/ADR-0001 decision 6)

## Verification

- Decisions 1-5 are pinned by the Unit Test (`usecases/security-tooling/tests/`) and Policy Test (`plan.security_tooling`, `plan.workload_role_boundary`, `plan.kms_key_policy`)
- Delivery is confirmed in the real environment as a promotion condition of security-tooling/ADR-0001 decision 6

## Consequences

`audit-evidence` receives this trail's name, the management account ID, the organization ID and the region through `writers`. Before placing the trail, apply `audit-evidence` in the log-archive account.

## Conditions for revisiting

- When the targets for recording data events are decided (decision 2)
- When it turns out that the Log Group's ingestion cost does not match the value of detection (decision 5)
