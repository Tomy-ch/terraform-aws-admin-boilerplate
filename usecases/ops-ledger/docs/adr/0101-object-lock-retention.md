# ADR-0101: Lock each version of a record with the Object Lock default retention, and do not expire the current version

- Status: Accepted
- Date: 2026-12-15
- Scope: ops-ledger
- Related: repository-wide/ADR-0606 (out-of-band-aws-operations), audit-evidence/ADR-0101 (object-lock-retention), ops-ledger/ADR-0001 (log-archive-placement)

## Context

The ops-migrate records require that, once written, no one can rewrite or delete them (repository-wide/ADR-0606 (out-of-band-aws-operations) decision 16). With S3 Object Lock COMPLIANCE, no one, root included, can shorten the retention period or change the mode. GOVERNANCE can be lifted by a principal that has `s3:BypassGovernanceRetention` (Amazon S3 User Guide "Locking objects with Object Lock"). Object Lock presupposes versioning. The writers do not specify a retention per object, so without a default retention on the Bucket, a written record can be deleted at once.

## Decision

1. Enable Object Lock when the Bucket is created, and enable versioning.
2. The default retention is COMPLIANCE for the number of days in the input `retention_days`.
3. `retention_days` is an integer from 365 to 3653 inclusive. The log-archive value starts at 365, the same as the audit-evidence vault. A COMPLIANCE retention can be extended but not shortened, so start from the short side.
4. The lifecycle does not expire the current version. It only expires noncurrent versions after 1 day and removes expired delete markers. The reason is this: if, after the retention days are shortened, the lifecycle placed a delete marker on a key still under retention, a conditional write to the same key would pass again, which is the same as rewriting the record. The records are small, and the storage cost is small (estimate: one object is a few KB even for a manifest, and an intent or a result is around 1 KB; one migration is twice the number of lines plus a few objects. At 10 migrations a month with 10 lines each, this is a few thousand objects and a few MB a year. This is a guess; measure the actual count from the listing of the record Bucket).
5. To delete records past the retention days, a change that removes the Bucket Policy's denial of version deletion (`s3:DeleteObjectVersion`) goes in through Git, and a human deletes only the versions past retention, naming each version ID. Do not remove the denial of deletion without a version ID (if a delete marker can be placed on a key under retention, the same key can be written again). Whether a deletion that names a version ID also needs the `s3:DeleteObject` permission is stated inconsistently between the Amazon S3 User Guide and the API Reference. If it does, replace the denial of `s3:DeleteObject` with one limited to requests without the condition key `s3:versionid`. Confirm the procedure with actual requests at the time of deletion. Do not delete with the lifecycle.

## Alternatives considered

### Option A: Use GOVERNANCE

A principal that has `s3:BypassGovernanceRetention` (break-glass) can delete records. This does not fit the goal that the recorded principals cannot delete them. Not adopted.

### Option B: Start with a long retention (for example 2557 days)

COMPLIANCE cannot be shortened, so the cost of an unneeded length cannot be reversed later. Extend it when it becomes necessary. Not adopted.

### Evaluation

| Axis | Option A | Option B | Adopted |
| --- | --- | --- | --- |
| Security | Low | High | High |
| Testability | High | High | High |
| Contract Clarity | Medium | High | High |
| Maintainability | Medium | Low (irreversible cost) | High |
| Scope Control | Medium | Medium | High |

For the definitions of the axes, see repository-wide/ADR-0101 (architecture-principles).

## What is deliberately given up

- Deleting a mistakenly written record within the retention period
- A retention shorter than 365 days
- Deleting records automatically after retention

## Guarantee scope

- Guaranteed: the default retention is COMPLIANCE for the input number of days, and the lifecycle does not expire the current version. The Bucket does not have `force_destroy`
- Not guaranteed: that in actual AWS the Bucket's default retention applies to written versions. That changes to legal hold on a written version, extensions of retention, deletions that do not specify a version, version deletions, version deletions with bypass, and deletions of versions under COMPLIANCE retention are rejected. That the lifecycle removes noncurrent versions and delete markers after retention. The answer to the question of decision 5 (whether a deletion that names a version ID also needs the `s3:DeleteObject` permission)

## Verification

- Unit Test (`tests/ledger.tftest.hcl`): the default retention and `force_destroy`
- Unit Test (`internal/ledger-bucket/tests/bucket.tftest.hcl`): versioning, and that the lifecycle has no expiration of the current version
- Contract Test (`tests/validation.tftest.hcl`): the range of `retention_days`

## Consequences

- Once placed in log-archive, the retention days cannot be shortened, and the Bucket cannot be deleted during retention.

## Conditions for revisiting

- When a requirement arises to keep records longer than 365 days (extend `retention_days`)
