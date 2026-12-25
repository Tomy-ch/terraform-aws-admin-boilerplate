# ADR-0103: Give the archive Bucket no cross-region replication, no MFA delete and no event notification

- Status: Accepted
- Date: 2026-11-19
- Scope: audit-evidence
- Related: repository-wide/ADR-0207, repository-wide/ADR-0501, audit-evidence/ADR-0101, audit-evidence/ADR-0301, audit-evidence/ADR-0106

## Context

This use case does not adopt the following three official recommendations.

- AWS SRA "Log storage SHOULD be replicated and archived" and Security Hub S3.7 (cross-region replication)
- Security Hub S3.20 and CIS AWS Foundations Benchmark 2.1.2 (MFA delete)
- Security Hub S3.11 (event notification)

This use case does not include DR (cross-region replication) in its scope. Only the Bucket owner (root) can enable MFA delete, and it cannot be combined with a lifecycle configuration (the Security Hub S3.20 documentation).

## Decision

1. Do not hold cross-region replication from the vault. Suppress Checkov CKV_AWS_144 only in `internal/archive-bucket/main.tf`. Same-region replication from the landing Buckets (Config and GuardDuty) to the vault (audit-evidence/ADR-0106) is not DR but the writers' delivery path, and is not the subject of this decision.
2. Do not hold MFA delete. The Bucket Policy Deny (audit-evidence/ADR-0102) and Object Lock COMPLIANCE (audit-evidence/ADR-0101) prevent version deletion.
3. Do not hold event notification on the vault or the landing Buckets (Config and GuardDuty). The request metrics alarm (audit-evidence/ADR-0301) handles delivery stalls, the replication metrics alarm (audit-evidence/ADR-0106 decision 7) handles replication failures, and the Bucket Policy Deny and the organization SCP reject alterations. Suppress Checkov CKV2_AWS_62 only in `internal/archive-bucket/main.tf` and `internal/landing/main.tf`.
4. Record the three as deviations from the official recommendation (repository-wide/ADR-0207 (default-value-policy) decision 11). The suppressions follow repository-wide/ADR-0501 (development-tooling-composition) decision 13.

## Alternatives considered

### Option A: Place an Object Lock Bucket and key in another region and replicate

This change brings DR into the scope of this use case. The Bucket, key, replication role and permissions double.

### Option B: Enable MFA delete with root

It is not on the Terraform path, and cannot be combined with the lifecycle.

### Option C: Enable notification to EventBridge

There is no receiver for the notification. The alarm handles stall detection.

### Evaluation

| Axis | Option A | Option B | Option C | Adopted |
| --- | --- | --- | --- | --- |
| Security | High | Medium | Medium | Medium |
| Testability | Low | Low (root is needed) | Medium | High |
| Contract Clarity | Medium | Low | Medium | High |
| Maintainability | Low | Low | Medium | High |
| Scope Control | Low (out of scope) | Low | Medium | High |

For the definitions of the axes, see repository-wide/ADR-0101 (architecture-principles).

## What is deliberately given up

Being able to read the evidence during a regional outage.

## Guarantee scope

- Guaranteed: the suppression of decision 1 exists only in `internal/archive-bucket/main.tf`, and the suppression of decision 3 exists only in `internal/archive-bucket/main.tf` and `internal/landing/main.tf`
- Not guaranteed: being able to read the evidence after a regional outage

## Verification

- Security: `make checkov` does not report CKV_AWS_144 on paths other than `internal/archive-bucket/main.tf`, or CKV2_AWS_62 on paths other than `internal/archive-bucket/main.tf` and `internal/landing/main.tf`. The `checkov:skip` in each file holds the suppression declaration

## Consequences

When Security Hub is enabled, the S3.7 and S3.11 findings remain. Having no MFA delete falls outside evaluation in Security Hub S3.20 because the Bucket has a lifecycle, but it remains out of compliance with CIS 2.1.2.

## Conditions for revisiting

- When DR enters the v1.0 scope (decision 1)
- When AWS provides a means to enable MFA delete without using root (decision 2)
- When a consumer appears that processes on the arrival of evidence (decision 3)
