# ADR-0105: Give the state Bucket and the two output Buckets no S3 server access logs

- Status: Accepted
- Date: 2026-11-14
- Scope: state-backend
- Related: repository-wide/ADR-0207, repository-wide/ADR-0501, repository-wide/ADR-0602, deployment-identity/ADR-0201, state-backend/ADR-0104, state-backend/ADR-0201

## Context

Security Hub S3.9 (S3 general purpose buckets should have server access logging enabled) recommends enabling S3 server access logs on general purpose Buckets. S3 server access logs are delivered to CloudWatch Logs, not to S3 (repository-wide/ADR-0102 (use-case-centric-scope) decision 26).

The principals that can change the settings and objects of the state Bucket and the two output Buckets are CI's apply-identity role and the management account's root. The apply-identity role can change the permissions of the CI roles, including itself (deployment-identity/ADR-0201 (enumerated-permissions) decision 6). The delivery components (the delivery source, the delivery destination, the delivery, and the Log Group with its retention period) are placed in the same account. These principals can stop the delivery, delete the Log Group, or shorten the retention period before altering a Bucket.

## Decision

1. Give the state Bucket and the two output Buckets no S3 server access logs. Place neither `aws_s3_bucket_logging` nor the components for delivery to CloudWatch Logs.
2. The reason is that the record does not work against the principals it should record. The principals that can alter the three Buckets can stop the record with the same permissions. So the record is not a means of noticing their alterations.
3. Adopt behavioral detection (Amazon GuardDuty) as the way to notice alterations. The detection is placed outside this use case and introduced in phase 1 (#256).
4. CloudTrail holds the record of API calls. The organization trail (`security-tooling`) records management events, and `audit-evidence` stores them. Object reads and writes (data events) are recorded by the change that adds a selector to the organization trail (security-tooling/ADR-0101 decision 2).
<!-- sonarcloud:replace-begin -->
5. Record decision 1 as a deviation from the official recommendation (repository-wide/ADR-0207 (default-value-policy) decision 11). Suppress Checkov CKV_AWS_18 and KICS f861041c in `modules/s3/main.tf` and `internal/plan-output/main.tf`, and SonarCloud S6258 in `sonar-project.properties` limited to the same two paths (repository-wide/ADR-0501 (development-tooling-composition) decision 13). This ADR is the canonical source of the reason for each suppression. The use-case constraint that is the reason for departing is that the principals that can alter the three Buckets can also stop the delivery components placed in the same account (Context).
<!-- sonarcloud:replace-with -->
<!-- = 5. Record decision 1 as a deviation from the official recommendation (repository-wide/ADR-0207 (default-value-policy) decision 11). Suppress Checkov CKV_AWS_18 and KICS f861041c in `modules/s3/main.tf` and `internal/plan-output/main.tf` (repository-wide/ADR-0501 (development-tooling-composition) decision 13). This ADR is the canonical source of the reason for each suppression. The use-case constraint that is the reason for departing is that the principals that can alter the three Buckets can also stop the delivery components placed in the same account (Context). -->
<!-- sonarcloud:replace-end -->

## Alternatives considered

### Option A: Deliver to a Log Group in the same account (CloudWatch Logs vended logs)

The principals of decision 2 can stop the delivery and the Log Group. The key that encrypts the Log Group and its Key Policy, the delivery permissions, and Denies for the apply role are added.

### Option B: Deliver to a log destination Bucket in the same account (`aws_s3_bucket_logging`)

As with Option A, the principals of decision 2 can stop it. The log destination Bucket cannot use SSE-KMS (Amazon S3 User Guide "Enabling Amazon S3 server access logging").

### Option C: Deliver to a tamper-proof store in another account

Records that have arrived are protected from alteration. Even so, the delivery settings are in the account of the three Buckets, and the principals of decision 2 can stop them. The store depends on `audit-evidence` (phase 1), and the bootstrap components of phase 0 would wait for a phase 1 use case.

### Option D: This use case has a trail for the data events of the three Buckets

It would hold one more copy of the same record as the organization trail. The principals of decision 2 can also stop the trail.

### Evaluation

| Axis | Option A | Option B | Option C | Option D | Adopted |
| --- | --- | --- | --- | --- | --- |
| Security | Medium (the altering principal can stop it) | Medium (same as left) | Medium (records that arrived are protected, but it can be stopped) | Medium (same as left) | Medium (alterations cannot be noticed until detection is introduced) |
| Testability | Low (arrival of deliveries is visible only in the live environment) | Low | Low | Low | High |
| Contract Clarity | Medium (the ARNs of the Log Group and delivery enter the public contract) | Medium | Low (dependency on phase 1) | Medium | High |
| Maintainability | Low (a key, delivery permissions and Denies are added) | Medium | Low | Medium | High |
| Scope Control | Medium | Medium | Low | Low (overlaps the organization trail) | High |

For the definitions of the axes, see repository-wide/ADR-0101 (architecture-principles).

## What is deliberately given up

- The record of the requests to the three Buckets that CloudTrail does not record (requests that failed authentication, and transitions, expirations and restores by lifecycle)
- The record of object reads and writes in the three Buckets until the organization trail's data events and `audit-evidence` are introduced

## Guarantee scope

- Guaranteed: nothing. This ADR decides to have no record
- Not guaranteed: until phase 1's GuardDuty is introduced, there is no mechanism that immediately reports alterations of the three Buckets and the bootstrap components. Which alterations GuardDuty detects after it is introduced (not confirmed in this ADR; the detection use case decides). The record of object reads and writes until the organization trail's data events and `audit-evidence` are introduced

## Verification

<!-- sonarcloud:replace-begin -->
- `modules/s3` and `internal/plan-output` have no `aws_s3_bucket_logging` and no CloudWatch Logs delivery resources. The suppressions of decision 5 stop the detections of Checkov, KICS and SonarCloud, so those tools do not see this. If a delivery resource is added to a bootstrap module, `PLAN-APPLY-02` of the Policy Test (`make tf-policy`) fails by requiring a classification of the type in `conftest/plan/decl.json`
<!-- sonarcloud:replace-with -->
<!-- = - `modules/s3` and `internal/plan-output` have no `aws_s3_bucket_logging` and no CloudWatch Logs delivery resources. The suppressions of decision 5 stop the detections of Checkov and KICS, so those tools do not see this. If a delivery resource is added to a bootstrap module, `PLAN-APPLY-02` of the Policy Test (`make tf-policy`) fails by requiring a classification of the type in `conftest/plan/decl.json` -->
<!-- sonarcloud:replace-end -->
<!-- sonarcloud:replace-begin -->
- Security: `make checkov` does not report CKV_AWS_18, and `make kics` does not report f861041c, on paths other than the two paths of decision 5. The `#checkov:skip` and `kics-scan disable` in each file, and `sonar-project.properties`, hold the suppression declarations
<!-- sonarcloud:replace-with -->
<!-- = - Security: `make checkov` does not report CKV_AWS_18, and `make kics` does not report f861041c, on paths other than the two paths of decision 5. The `#checkov:skip` and `kics-scan disable` in each file hold the suppression declarations -->
<!-- sonarcloud:replace-end -->

## Consequences

`deployment-identity` limits the permissions of the CI roles to what the stage 4 components need (deployment-identity/ADR-0201 decision 3). The CloudWatch Logs and vended logs permissions are not included in that. In an account with Security Hub S3.9 enabled, the three Buckets fail. The use case that holds Security Hub decides how to handle that result. There is no impact on availability. For cost, there is no charge for the delivery and the Log Group.

## Conditions for revisiting

- When an audit or regulatory requirement demands the record of the requests to the three Buckets that CloudTrail does not record
- When it is decided not to introduce detection of alterations (#256), or decided not to include the management account in the target of detection
- When the delivery settings can be placed in a form that the principals that can alter the three Buckets cannot stop (when the premise of Option C changes)
