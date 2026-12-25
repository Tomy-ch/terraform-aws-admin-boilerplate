# ADR-0103: Deliver the S3 server access logs of the record Bucket to CloudWatch Logs

- Status: Accepted
- Date: 2026-12-15
- Scope: ops-ledger
- Related: repository-wide/ADR-0207 (default-value-policy), repository-wide/ADR-0501 (development-tooling-composition), audit-evidence/ADR-0104 (server-access-logs-to-cloudwatch)

## Context

Security Hub S3.9 requires S3 server access logs for general purpose Buckets. The log destination Bucket must be in the same region and must not have a default retention (Object Lock) (the Security Hub controls for S3). The S3 User Guide recommends CloudTrail for recording Bucket and object operations, and notes in comparison that server access logs also keep requests that failed authentication ("Logging options for Amazon S3"). audit-evidence delivers the vault's access logs to CloudWatch Logs (audit-evidence/ADR-0104 (server-access-logs-to-cloudwatch)).

## Decision

1. Deliver the S3 server access logs of the record Bucket with `modules/vended-log-group` to a CloudWatch Logs Log Group in the same account. The server access logs of the local-path record Bucket (ops-ledger/ADR-0001 decision 1) also go to the same Log Group and delivery destination. Hold one delivery source per Bucket, and list only those two in `aws:SourceArn` of the receiving side's resource policy.
2. Encrypt the Log Group with a dedicated key, accept the retention days through the input `access_log_retention_days`, and apply deletion protection in log-archive.
3. Record not having access logs to S3 as a deviation from the official recommendation (repository-wide/ADR-0207 (default-value-policy) decision 11).
   - Recommendation departed from: Security Hub S3.9
   - Reason: an Object Lock Bucket cannot be the destination, and adding a Bucket without Object Lock for the destination requires handling that Bucket's own logs and retention. Align with the same delivery as audit-evidence
   - Impact: S3.9 lists this Bucket as a finding
   - Alternative: add a destination S3 Bucket (not adopted, for the reason above)
   - Conditions for revisiting: when S3.9 accepts delivery to CloudWatch Logs, or when the organization decides to hold one destination Bucket for S3
<!-- sonarcloud:replace-begin -->
4. For the same reason, suppress Checkov CKV_AWS_18 and KICS f861041c, limited to the record Bucket in `internal/ledger-bucket/main.tf` (repository-wide/ADR-0501 (development-tooling-composition) decision 13). The condition for withdrawal is when each tool accepts delivery to CloudWatch Logs. Also suppress SonarCloud S6258 with `s6258opsledger` in `sonar-project.properties`, limited to `internal/ledger-bucket/**`. The condition for withdrawal is when this ADR changes.
<!-- sonarcloud:replace-with -->
<!-- = 4. For the same reason, suppress Checkov CKV_AWS_18 and KICS f861041c, limited to the record Bucket in `internal/ledger-bucket/main.tf` (repository-wide/ADR-0501 (development-tooling-composition) decision 13). The condition for withdrawal is when each tool accepts delivery to CloudWatch Logs. -->
<!-- sonarcloud:replace-end -->

## Alternatives considered

### Option A: Add a destination Bucket for S3

No suppression is needed, but the destination Bucket's logs, retention and key must be decided separately. The form diverges from audit-evidence. Not adopted.

### Option B: Keep the record Bucket's operations with CloudTrail data events

This is the S3 User Guide's recommendation, but it costs money, and repository-wide/ADR-0606 (out-of-band-aws-operations) excluded reconciliation of record Puts. Not adopted.

### Evaluation

| Axis | Option A | Option B | Adopted |
| --- | --- | --- | --- |
| Security | Medium | High | Medium |
| Testability | Medium | Medium | High |
| Contract Clarity | Medium | Medium | High |
| Maintainability | Low | Medium | High (the same form as audit-evidence) |
| Scope Control | Low | Medium | High |

For the definitions of the axes, see repository-wide/ADR-0101 (architecture-principles).

## What is deliberately given up

- Server access logs to S3 (passing Security Hub S3.9)

## Guarantee scope

- Guaranteed: the record Bucket's access logs are configured to be delivered to the Log Group
- Not guaranteed: that the delivery actually arrives

## Verification

- Unit Test (`internal/ledger-bucket/tests/bucket.tftest.hcl`): the delivery source's log type, and the delivery's source and destination
- Unit Test (`tests/ledger.tftest.hcl`): the Log Group name, and that the delivery destination of the record Bucket is that Log Group's delivery destination. That separate sources and deliveries from the ARNs of the two Buckets point to the same destination, and that the receiving side's `aws:SourceArn` is only those two
- Security: the suppression of SonarCloud S6258 is held by `s6258opsledger` in `sonar-project.properties` <!-- sonarcloud:line -->
<!-- sonarcloud:replace-begin -->
- That the Checkov and KICS suppressions are limited to the line in `internal/ledger-bucket/main.tf`, that the SonarCloud suppression is limited to `internal/ledger-bucket/**`, and that they have a reason and a condition for withdrawal has no machine check (review checks it)
<!-- sonarcloud:replace-with -->
<!-- = - That the Checkov and KICS suppressions are limited to the line in `internal/ledger-bucket/main.tf` and have a reason and a condition for withdrawal has no machine check (review checks it) -->
<!-- sonarcloud:replace-end -->

## Consequences

- Two Security Hub S3.9 findings remain (the record Buckets of the CI path and the local path).

## Conditions for revisiting

- The conditions for revisiting of decision 3
