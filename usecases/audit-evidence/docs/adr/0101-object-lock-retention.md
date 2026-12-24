# ADR-0101: Lock every version of the evidence with the Object Lock default retention, and expire it after the same number of days

- Status: Accepted
- Date: 2026-11-19
- Scope: audit-evidence
- Related: repository-wide/ADR-0207, repository-wide/ADR-0604, audit-evidence/ADR-0001, audit-evidence/ADR-0102, audit-evidence/ADR-0106

## Context

S3 Object Lock forbids overwriting and deleting an object version during the retention period. Under COMPLIANCE, no one, root included, can shorten the period. Under GOVERNANCE, a principal with `s3:BypassGovernanceRetention` can lift it (Amazon S3 User Guide "Locking objects with Object Lock"). CloudTrail does not specify retention on the objects it delivers, and Config history arrives through replication without retention (audit-evidence/ADR-0106). So without a Bucket default retention, delivered evidence can be deleted right away. Object Lock can be enabled only when the Bucket is created, and cannot be turned off after it is enabled.

## Decision

1. Create the Bucket with Object Lock enabled, and set versioning to `Enabled`.
2. Always set the Bucket default retention. The mode is `COMPLIANCE`. Do not make the mode an input. Place the archive Bucket Policy after the default retention configuration, and take the Bucket name output from the value of the Bucket Policy. This keeps the writers that receive that value in the same apply (including the replication rules of the landing Buckets) from starting to write to the vault before the default retention exists.
3. Receive the number of retention days through the input `retention_days`, limited to an integer from 365 to 3653. The lower bound prevents the mistake of keeping audit evidence for a short time. The upper bound prevents the mistake of applying an irreversible long retention through a typo.
4. The lifecycle expires the current version after the same number of days as the retention, removes overwritten versions after 1 day, and removes delete markers without versions and incomplete multipart uploads. A version under retention does not disappear through the lifecycle either, so expiration takes effect only on versions whose retention has ended.

## Alternatives considered

### Option A: Make the mode an input

In production storage, where SRA and Security Hub S3.15 require COMPLIANCE, an opening to choose GOVERNANCE remains. Under GOVERNANCE, a principal with the bypass permission becomes the de facto party able to alter the evidence.

### Option B: Make retention and expiration separate inputs

There is no requirement of "short retention, long storage". If expiration is shorter than retention, the current version is hidden by a delete marker while still under retention.

### Option C: Have no expiration

Storage costs remain without limit, and the configuration falls outside Security Hub S3.10 and S3.13.

### Evaluation

| Axis | Option A | Option B | Option C | Adopted |
| --- | --- | --- | --- | --- |
| Security | Medium | High | High | High |
| Testability | High | Medium | High | High |
| Contract Clarity | Low (an opening that can be confused) | Low | High | High |
| Maintainability | Medium | Low | Low (costs remain) | High |
| Scope Control | Medium | Low | Medium | High |

For the definitions of the axes, see repository-wide/ADR-0101 (architecture-principles).

## What is deliberately given up

Storing longer than the retention, and moving to a cheaper storage class partway through storage.

## Guarantee scope

- Guaranteed: the default retention is COMPLIANCE mode for `retention_days` days. The Bucket does not have `force_destroy`. The number of days for expiring the current version matches the number of retention days. A value outside the range of `retention_days` fails at plan
- Not guaranteed: that delivered objects actually carry the default retention. Whether changing `object_lock_enabled` after the Bucket is created causes a replacement

## Verification

- Unit Test: `tests/derivation.tftest.hcl` confirms the values of the mode, the days and `force_destroy`. `internal/archive-bucket/tests/bucket.tftest.hcl` and `lifecycle.tftest.hcl` confirm the values of the default retention and the lifecycle. `tests/validation.tftest.hcl` confirms the range of the days
- Policy Test: `PLAN-AUDIT-01` (a default retention exists and matches the expiration days), `PLAN-AUDIT-04` (Object Lock is enabled). `PLAN-STATE` rejects a shortening of the retention days in the CI plan, as a shortening of the lifecycle that holds the same number of days
- Static Analysis (`make resource-order-check`): the archive Bucket Policy resource has the default retention configuration resource in `depends_on` (decision 2; the declaration is `conftest/hcl/resource_order/decl.json`). It does not check that the Bucket name output passes through the value of the Bucket Policy, nor the actual creation order in AWS
- The retention of delivered objects is confirmed in the live environment by calling `GetObjectRetention`. No test checks it

## Consequences

Shortening `retention_days` does not shorten the retention of objects already written. The log-archive Bucket cannot be destroyed while objects under retention remain.

## Conditions for revisiting

- When a requirement arises to separate retention and storage
- When the organization uses the `mode` parameter of Security Hub S3.15
