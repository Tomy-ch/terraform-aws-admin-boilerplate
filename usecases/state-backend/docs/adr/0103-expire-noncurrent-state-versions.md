# ADR-0103: Expire overwritten versions in the state Bucket after the retention period

- Status: Accepted
- Date: 2026-11-08
- Scope: state-backend
- Related: repository-wide/ADR-0102, repository-wide/ADR-0207, repository-wide/ADR-0604, state-backend/ADR-0102

## Context

The state Bucket has versioning (state-backend/ADR-0102 (no-mfa-delete-or-object-lock)). Overwriting state, and the lock file (`<key>.tflock`) that the S3 backend deletes every time it releases the lock, leave overwritten versions and delete markers. Without a lifecycle, both accumulate without limit. Security Hub S3.10 requires a lifecycle on Buckets with versioning.

Overwritten versions are recovery points for restoring broken state. How many days to keep them depends on the frequency of applies and the number of days until broken state is noticed, and it differs per user. AWS and HashiCorp recommend versioning for the state Bucket, but they have no recommended value for the retention period of overwritten versions.

## Decision

1. The lifecycle of the state Bucket applies to the whole Bucket (an empty filter; it includes the identity and workload state and lock files). It expires overwritten versions after the retention period, removes expired delete markers, and aborts incomplete multipart uploads after 1 day.
2. It has no rule that expires current versions and no rule that transitions storage classes.
3. The retention period is the public input `state_noncurrent_version_retention_days` (an integer of 1 or more), and no default is set.
4. Versions are not kept by a number of versions to keep (`newer_noncurrent_versions`).
5. Place the rules in `modules/s3`, without switching the presence of resources or blocks by input (repository-wide/ADR-0102 (use-case-centric-scope) decision 15).
6. The 1 day for aborting incomplete multipart uploads is an independent judgment, not a value of the official recommendation (repository-wide/ADR-0207 (default-value-policy) decision 4). The S3 backend places large state with multipart, an incomplete upload arises only from a failure, and no principal resumes it.
7. Declare a change that shortens the retention period, and a change that adds a rule expiring current versions, as changes to irreversible attributes under repository-wide/ADR-0604 (state-split-by-apply-role) decision 12. Unless the address and reason are added to the per-root declaration that allows shortening, CI's plan and apply fail. Make the lifecycle type a target of protection (decision 11 of the same).

## Alternatives considered

### Option A: Have no lifecycle

Overwritten versions and the lock file's delete markers accumulate without limit. Even after state is rewritten with SSE-KMS at bootstrap stage 5, the SSE-S3 versions written before the switch do not disappear. It does not satisfy Security Hub S3.10.

### Option B: Set a default for the retention period

Deleted versions do not come back. With a default, the recovery points of a user who only upgraded the version start to disappear after a number of days they did not choose. Every finite value deletes recovery points, so the only safe default is "do not delete", and that means switching the presence of the rule's block by input (decision 5).

### Option C: Also keep by number of versions (`newer_noncurrent_versions`)

For an object key with few applies, the previous version remains even after the days pass, which is favorable for recovery. On the other hand, for an object key with fewer versions than that number, the SSE-S3 versions and delete markers do not disappear even after the days pass. The number of versions also becomes a value of independent judgment.

### Option D: Split the rules per object key prefix

It means copying the placement of state object keys (repository-wide/ADR-0604 (state-split-by-apply-role)) into the lifecycle, and a change that adds an object key would also need to change the lifecycle.

### Evaluation

| Axis | Option A | Option B | Option C | Option D | Adopted |
| --- | --- | --- | --- | --- | --- |
| Security | Low (versions with the old encryption remain) | Medium | Medium (some object keys keep versions indefinitely) | Medium | High |
| Testability | High | High | Medium | Medium | High |
| Contract Clarity | High | Low (deleted after days not chosen) | Low (a combination of two values) | Low | High |
| Maintainability | Low (versions accumulate) | Medium | Medium | Low (duplicates the object key placement) | High |
| Scope Control | Medium | Medium | Medium | Low | High |

For the definitions of the axes, see repository-wide/ADR-0101 (architecture-principles).

## What is deliberately given up

Restoring state to a version past the retention period.

## Guarantee scope

- Guaranteed: the state Bucket has rules that do not expire current versions, expire overwritten versions after `state_noncurrent_version_retention_days` days, remove expired delete markers, and abort incomplete multipart uploads after 1 day (as a declaration). A change that shortens the retention period and a change that adds expiration of current versions do not reach CI's apply without the allowing declaration
- Not guaranteed: the lifecycle deletes versions exactly on the days (S3 performs expiration asynchronously). Preventing an allowed shortening, or the creation of a lifecycle, from deleting versions that are past the days at that time

## Verification

- Unit Test: `modules/s3/tests/lifecycle.tftest.hcl` confirms with a mock plan the value of each element of the rules, that the filter does not narrow by tag, that current versions are not expired by date, that versions are not kept by number, and the input checks. A mock apply confirms that current versions are not expired by days, that the filter does not narrow by prefix and size, and that the rules attach to the state Bucket. No check looks at the absence of a default or the rejection of null
- Contract Test: `usecases/state-backend/tests/contract.tftest.hcl` confirms the checks of the public input and that the value reaches the rules
- Policy Test: `plan.stateful_protection` fails a shortening of the days and an earlier expiration date (`PLAN-STATE-04`), an unused allowance of shortening (`05`), and days not determined in the plan (`06`). It also fails a shortening paired with removal from management and creation at another address. It also fails a second lifecycle on the same Bucket (`07`) and an inline lifecycle_rule (`08`). The Rego tests (`conftest/plan/stateful_protection_test.rego`) and `make tf-policy` pin it
- Security: `make checkov` does not report CKV2_AWS_61 and CKV_AWS_300 in `modules/s3`

## Consequences

A change that shortens the retention period deletes versions past the days, through merge and CI's apply (the apply-identity role), only when the same change includes the declaration that allows the shortening. The lifecycles of the two output Buckets have the same type, so a change that shortens `plan_output_retention_days` also needs the allowance. The apply role cannot change the settings of the state Bucket (repository-wide/ADR-0604 decision 10). Expiration by lifecycle is performed by S3, and a Deny on objects in the Bucket Policy does not stop it. It is controlled by limiting the principals that can change the lifecycle.

## Conditions for revisiting

- When the recovery requirement is expressed by a number of versions rather than days
- When Object Lock is applied to the state Bucket (the Conditions for revisiting of state-backend/ADR-0102)
