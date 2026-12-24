# ADR-0106: Give the state Bucket and the two output Buckets no AWS Backup backups

- Status: Accepted
- Date: 2026-12-22
- Scope: state-backend
- Related: repository-wide/ADR-0207, state-backend/ADR-0101, state-backend/ADR-0102, state-backend/ADR-0103, state-backend/ADR-0104, state-backend/ADR-0201

## Context

The Backend best practices of AWS Prescriptive Guidance recommend backups by AWS Backup for the state Bucket, together with versioning. AWS Backup is not made an independent use case, and is handled inside the use cases that use it (repository-wide/ADR-0102 (use-case-centric-scope) decision 1).

AWS Backup's S3 backup assumes the Bucket's versioning, and continuous backup requires the Bucket's notifications to EventBridge. Continuous backup can restore to any point in time up to 35 days, and periodic backup can take a long retention period. A backup holds only objects, not the Bucket Policy or the Bucket's settings. For SSE-KMS objects, AWS Backup decrypts with the original key and re-encrypts with the vault's key (AWS Backup Developer Guide "Amazon S3 backups"). With Vault Lock in compliance mode, no principal, root included, can delete the vault's backups during the retention period. That lock cannot be undone (same guide, "AWS Backup Vault Lock").

The recovery points of the state Bucket are carried by versioning (state-backend/ADR-0102 (no-mfa-delete-or-object-lock) decision 3), the lifecycle that keeps overwritten versions for the retention period (state-backend/ADR-0103 (expire-noncurrent-state-versions)), and the deny that limits writes of state and the lock file per apply role (state-backend/ADR-0104 (state-object-write-deny)). state-backend/ADR-0102 deliberately gives up protecting state versions from principals that have write permission. The objects of the plan and apply output Buckets disappear after the retention period (state-backend/ADR-0201 (plan-output-bucket)).

## Decision

1. Place no AWS Backup backup plan, vault or selection for the state Bucket, the plan output Bucket or the apply output Bucket.
2. Record decision 1 as a deviation from the official recommendation (repository-wide/ADR-0207 (default-value-policy) decision 11). What departs is the backup of the state Bucket by AWS Backup in the Backend best practices of AWS Prescriptive Guidance.

## Alternatives considered

### Option A1: Place continuous backup in the same account

Place a vault, the vault's key, a backup plan, a selection and an AWS Backup service role inside state-backend, and take 35-day continuous backups. The recoverable range overlaps the versions that versioning and the lifecycle of state-backend/ADR-0103 keep. The principals that can delete state versions (the management account's administrators and break-glass) can also delete the recovery points in the vault in the same account. The AWS Backup role is added to the state key's Key Policy, so the set of principals allowed cryptographic operations on the key widens.

### Option A2: Add Vault Lock in compliance mode to Option A1

It stops deletion of recovery points by administrators and root during the retention period. The lock cannot be undone, and a wrong retention period cannot be fixed either. The vaults and recovery points made to confirm the restore procedure also cannot be deleted during the retention period.

### Option A3: Add copies to a vault in another account (log-archive) to Option A2

State can be restored even from a compromise of the management account. A vault, the vault's key and the permissions to receive copies are placed in log-archive, and wiring for cross-account copies is added. This is a DR judgment of holding a copy in another place, and this use case does not include DR in its scope (unsupported in the README: cross-Region replication of the state Bucket).

### Evaluation

| Axis | Option A1 | Option A2 | Option A3 | Adopted |
| --- | --- | --- | --- | --- |
| Security | Medium (the key's principals widen) | Medium | High | Medium |
| Testability | Low (confirming a restore needs the live environment) | Low (the vault for confirmation cannot be deleted) | Low | High |
| Contract Clarity | Medium | Medium | Medium | High |
| Maintainability | Low | Low (the lock cannot be fixed) | Low | High |
| Scope Control | Medium | Medium | Low (extends to DR) | High |

For the definitions of the axes, see repository-wide/ADR-0101 (architecture-principles).

## What is deliberately given up

Holding an independent copy of state and outputs outside versioning and the lifecycle. Restoring state from deletion of state versions by the management account's administrators, by root, or through a compromise of the account.

## Guarantee scope

- Guaranteed: nothing. This ADR decides to have no backup
- Not guaranteed: recovery of versions past the retention period, of versions deleted by a principal that can delete versions, and of state lost together with the Bucket

## Verification

- The modules that hold the three Buckets (`modules/s3`, `internal/plan-output`, `internal/service-backend`) have no AWS Backup resources. No check looks at this (a change that adds a backup comes with a revision of this ADR)

## Consequences

Recovery of state is limited to the range of versioning and the retention period. When the retention period has passed or an administrator has deleted versions, the state is rebuilt by taking it in (import).

## Conditions for revisiting

- When an organization Backup policy or cross-account backup is introduced (when the premise of Option A3 changes)
- When an accident of state loss or version deletion occurs
- When DR is brought into the scope of v1.0
- When recovery of state from administrators, root or a compromise of the account becomes a requirement
