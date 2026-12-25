# ADR-0104: Give the record Bucket no cross-region replication, MFA delete or event notification

- Status: Accepted
- Date: 2026-12-15
- Scope: ops-ledger
- Related: repository-wide/ADR-0207 (default-value-policy), repository-wide/ADR-0501 (development-tooling-composition), audit-evidence/ADR-0103 (deviations-replication-mfa-delete-notifications)

## Context

Of the official recommendations, this use case does not adopt the following three.

- Security Hub S3.7 (cross-region replication)
- Security Hub S3.20 (MFA delete)
- Security Hub S3.11 (event notification)

audit-evidence records that it does not adopt the same three for the vault (audit-evidence/ADR-0103 (deviations-replication-mfa-delete-notifications)).

## Decision

1. Do not have cross-region replication (recorded per repository-wide/ADR-0207 (default-value-policy) decision 11).
   - Reason: the records are the audit trail of ops-migrate operations, and ops-migrate reconciles them against CloudTrail on the AWS side. While a regional outage makes the records unreadable, it is enough to stop reconciliation and wait. The replica would also need Object Lock, a key and a Bucket Policy, and there would be two record destinations
   - Impact: during a regional outage, records cannot be written, and ops-migrate apply cannot record its intent, so it does not send the request to AWS (repository-wide/ADR-0606 (out-of-band-aws-operations) decision 14)
   - Alternative: replication to another region (not adopted, for the reason above)
   - Conditions for revisiting: when the availability requirement for the records no longer allows stopping ops-migrate
2. Do not have MFA delete (decision 11 of the same).
   - Reason: the Bucket Policy rejects version deletion for all principals, and COMPLIANCE protects versions under retention. MFA delete can be set only by a root operation, and cannot be declared in Terraform
   - Impact: the S3.20 finding remains
   - Alternative: set MFA delete with root (not adopted; it becomes state outside the declaration)
   - Conditions for revisiting: when MFA delete can be held in a declaration
3. Do not have event notification (decision 11 of the same).
   - Reason: there is no recipient to notify of record writes. ops-migrate's reconciliation and published summary hold the results of ops-migrate
   - Impact: the S3.11 finding remains
   - Alternative: notify writes to a Topic (not adopted; there is no recipient)
   - Conditions for revisiting: when processing triggered by record writes is added
4. For the same reasons, suppress Checkov CKV_AWS_144 (replication) and CKV2_AWS_62 (event notification), limited to the record Bucket in `internal/ledger-bucket/main.tf` (repository-wide/ADR-0501 (development-tooling-composition) decision 13). The condition for withdrawal is when this ADR changes.

## Alternatives considered

See "Alternative" in each item of decisions 1-3.

### Evaluation

| Axis | Have replication, MFA delete and notification | Adopted |
| --- | --- | --- |
| Security | Medium (state outside the declaration) | High |
| Testability | Low | High |
| Contract Clarity | Medium | High |
| Maintainability | Low (two record destinations) | High |
| Scope Control | Low | High |

For the definitions of the axes, see repository-wide/ADR-0101 (architecture-principles).

## What is deliberately given up

- Records during a regional outage
- The double protection of MFA delete

## Guarantee scope

- Guaranteed: nothing is guaranteed by a machine check (review checks that this use case does not write replication rules or notification resources)
- Not guaranteed: writes during a regional outage. That other principals do not add replication rules or notifications

## Verification

- No machine check (this use case does not write replication rules or notification resources; review checks it). Rejecting other principals adding them is outside this decision (the control of ops-ledger/ADR-0102 (ledger-bucket-policy) decision 6)
- That the suppressions are limited to the line in `internal/ledger-bucket/main.tf` and have a reason and a condition for withdrawal has no machine check (review checks it)

## Consequences

- The Security Hub S3.7, S3.11 and S3.20 findings remain.

## Conditions for revisiting

- The conditions for revisiting in each item of decisions 1-3
