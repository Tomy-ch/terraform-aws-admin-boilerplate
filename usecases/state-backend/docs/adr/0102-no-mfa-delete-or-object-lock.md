# ADR-0102: Do not apply MFA delete or Object Lock to the state Bucket

- Status: Accepted
- Date: 2026-10-25
- Scope: state-backend
- Related: repository-wide/ADR-0207, repository-wide/ADR-0604, repository-wide/ADR-0602, state-backend/ADR-0103

## Context

S3 has MFA delete, which requires MFA for deleting versions and suspending versioning, and Object Lock, which forbids overwriting and deleting objects for a period. Security Hub S3.20 recommends MFA delete.

Only the Bucket owner (root) can enable MFA delete, and it cannot be used together with a lifecycle configuration. Bootstrap does not use root (`docs/setup/bootstrap.md`), and the state Bucket has a lifecycle (state-backend/ADR-0103 (expire-noncurrent-state-versions)). Object Lock interferes with the S3 backend placing and removing the lock file (`<key>.tflock`), and with destroying the Bucket.

## Decision

1. Do not enable MFA delete on the state Bucket.
2. Do not enable Object Lock on the state Bucket.
3. Resistance to overwriting and deleting state is carried by versioning (`Enabled`), the lifecycle that keeps overwritten versions for the retention period (state-backend/ADR-0103), and the deny that enters at bootstrap stage 4 and removes the bootstrap executor's exception at the first change of stage 5 (limiting writes of state and the lock file per apply role; repository-wide/ADR-0604 (state-split-by-apply-role) decisions 9 and 10, state-backend/ADR-0104 (state-object-write-deny)).
4. Record decisions 1 and 2 as deviations from the official recommendation (repository-wide/ADR-0207 (default-value-policy) decision 11). For decision 1, suppress KICS c5b31ab9 (MFA delete) limited to `modules/s3/main.tf` (repository-wide/ADR-0501 (development-tooling-composition) decision 13).

## Alternatives considered

### Option A: Enable MFA delete

It needs an operation as root, and it is not compatible with the policy of limiting the bootstrap executor to a temporary IAM user. It cannot be used together with a lifecycle.

### Option B: Apply Object Lock (governance)

Deleting the lock file hits the retention period. During the retention period, the Bucket cannot be destroyed.

### Evaluation

| Axis | Option A | Option B | Adopted |
| --- | --- | --- | --- |
| Security | High | High | Medium |
| Testability | Low (root is needed) | Low (cannot be destroyed) | High |
| Contract Clarity | Medium | Low | High |
| Maintainability | Low (mutually exclusive with lifecycle) | Low | High |
| Scope Control | Low | Low | High |

For the definitions of the axes, see repository-wide/ADR-0101 (architecture-principles).

## What is deliberately given up

Protecting state versions even from principals that have write permission.

## Guarantee scope

- Guaranteed: the versioning of the state Bucket is `Enabled`, and old versions of overwritten state remain for the retention period (state-backend/ADR-0103)
- Not guaranteed: limiting writes to the apply roles before bootstrap stage 5. Preventing deletion of versions by principals that have write permission. Old versions remaining after the retention period

## Verification

- Unit Test: `bucket_attributes` in `modules/s3/tests/naming.tftest.hcl` confirms with a mock plan that versioning is `Enabled`
- Policy Test: `plan.state_backend_bucket` (`PLAN-SBB-*`) confirms, for each state Bucket (including provisioned state Buckets), that `object_lock_enabled` is determined as `false` in the plan, that the same plan has no `aws_s3_bucket_object_lock_configuration` that points at that Bucket or whose target is not determined in the plan, and that the Bucket's `aws_s3_bucket_versioning` has no `mfa`, `mfa_delete` is not determined as `Enabled`, and `status` is `Enabled`. It applies to the reference plan, the mock plans of the envs' identity roots, and CI's plans and apply plans
- Security: `make kics` does not report c5b31ab9 on paths other than `modules/s3/main.tf`. The `kics-scan disable` at the top of that file holds the suppression declaration

## Consequences

Until the stage 4 apply, there is no declaration that denies writes to the state Bucket. During that time, any IAM principal with S3 write permission in the management account can overwrite the state. From stage 4 until the first change of stage 5, the bootstrap executor can also write to the identity root's state.

## Conditions for revisiting

- When AWS provides a means of enabling MFA delete without using root
- When the S3 backend can handle the lock file in a Bucket with Object Lock
