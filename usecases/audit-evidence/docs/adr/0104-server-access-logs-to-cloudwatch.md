# ADR-0104: Deliver the S3 server access logs of the archive Bucket to CloudWatch Logs

- Status: Accepted
- Date: 2026-11-19
- Scope: audit-evidence
- Related: repository-wide/ADR-0207, audit-evidence/ADR-0103, audit-evidence/ADR-0106

## Context

A Bucket with Object Lock enabled cannot be the destination of S3 server access logs, and the destination Bucket is limited to SSE-S3 (Amazon S3 User Guide "Object Lock considerations", "Enabling Amazon S3 server access logging"). S3 server access logs are delivered not to S3 but to CloudWatch Logs (repository-wide/ADR-0102 (use-case-centric-scope) decision 26). S3 can send `S3_SERVER_ACCESS_LOGS` through CloudWatch Logs delivery (delivery source, delivery destination, delivery) (CloudWatch Logs API Reference "PutDeliverySource").

Security Hub S3.9 and CloudTrail.7 (CIS v3.0.0 3.4) look at server access logs sent to S3.

## Decision

1. Deliver the server access logs of the archive Bucket and the landing Buckets (Config and GuardDuty; audit-evidence/ADR-0106) to the same Log Group of `modules/vended-log-group`. Place the delivery source and delivery in the same internal module as each Bucket (`internal/archive-bucket`, `internal/landing`).
2. Receive the retention days of the Log Group through the input `access_log_retention_days`, and encrypt the Log Group with a dedicated key (audit-evidence/ADR-0201). In log-archive, apply deletion protection to the Log Group.
<!-- sonarcloud:replace-begin -->
3. Record having no logs sent to S3 as a deviation from the official recommendation (repository-wide/ADR-0207 (default-value-policy) decision 11). Suppress Checkov CKV_AWS_18 and KICS f861041c only in `internal/archive-bucket/main.tf` and `internal/landing/main.tf`, and suppress SonarCloud S6258 in `sonar-project.properties` only for `internal/archive-bucket/**` and `internal/landing/**`.
<!-- sonarcloud:replace-with -->
<!-- = 3. Record having no logs sent to S3 as a deviation from the official recommendation (repository-wide/ADR-0207 (default-value-policy) decision 11). Suppress Checkov CKV_AWS_18 and KICS f861041c only in `internal/archive-bucket/main.tf` and `internal/landing/main.tf`. -->
<!-- sonarcloud:replace-end -->

## Alternatives considered

### Option A: Place a separate SSE-S3 Bucket for logs

It adds one more Bucket that cannot use SSE-KMS. A location for the logs of the log Bucket itself is needed again.

### Option B: Have no server access logs

The records of reads from the evidence Bucket and of denied requests are lost.

### Evaluation

| Axis | Option A | Option B | Adopted |
| --- | --- | --- | --- |
| Security | Medium (SSE-S3) | Low | High |
| Testability | Medium | High | Medium (delivery arrival is in the live environment) |
| Contract Clarity | Medium | High | High |
| Maintainability | Low | High | Medium |
| Scope Control | Low | High | High |

For the definitions of the axes, see repository-wide/ADR-0101 (architecture-principles).

## What is deliberately given up

Making the Security Hub S3.9 and CloudTrail.7 evaluations PASSED.

## Guarantee scope

- Guaranteed: the delivery sources point to the archive Bucket and the landing Buckets (Config and GuardDuty) respectively, the log type is `S3_SERVER_ACCESS_LOGS`, and the delivery delivers to the destination given as input
- Not guaranteed: that logs arrive at the Log Group (delivery is best-effort and can take several hours to arrive). That a use case test confirms the deletion protection of the log-archive Log Group (a test cannot reference the attributes of a nested module)

## Verification

- Unit Test: `internal/archive-bucket/tests/access-log.tftest.hcl` confirms the values of the delivery source and delivery with a mock apply
<!-- sonarcloud:replace-begin -->
- Security: `make checkov kics` does not report CKV_AWS_18 or f861041c on paths other than `internal/archive-bucket/main.tf` and `internal/landing/main.tf`. `s6258auditevidence` and `s6258landing` in `sonar-project.properties` hold the suppression of SonarCloud S6258
<!-- sonarcloud:replace-with -->
<!-- = - Security: `make checkov kics` does not report CKV_AWS_18 or f861041c on paths other than `internal/archive-bucket/main.tf` and `internal/landing/main.tf` -->
<!-- sonarcloud:replace-end -->
- Log arrival is confirmed in the live environment. No test checks it

## Consequences

When Security Hub is enabled, the S3.9 and CloudTrail.7 findings can remain as FAILED.

## Conditions for revisiting

- When Security Hub and Checkov / KICS accept delivery to CloudWatch Logs as S3 logging
