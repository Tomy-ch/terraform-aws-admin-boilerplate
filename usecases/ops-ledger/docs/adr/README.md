# Architecture Decision Records (ops-ledger)

Design decisions that apply only to the `ops-ledger` use case. The repository-wide ADRs live in [`docs/adr/`](../../../../docs/adr/README.md), and placement and numbering follow [ADR-0001](../../../../docs/adr/0001-adr-process-and-placement.md).

## Index

### 00 Placement

| ID | Title | Status |
| --- | --- | --- |
| [0001](0001-log-archive-placement.md) | Place one record Bucket per path in the log-archive account | Accepted |

### 01 Protection of storage

| ID | Title | Status |
| --- | --- | --- |
| [0101](0101-object-lock-retention.md) | Lock each version of a record with the Object Lock default retention, and do not expire the current version | Accepted |
| [0102](0102-ledger-bucket-policy.md) | The Bucket Policy holds only Deny statements with no principal exception and Allow statements for each env's writers and readers | Accepted |
| [0103](0103-server-access-logs-to-cloudwatch.md) | Deliver the S3 server access logs of the record Bucket to CloudWatch Logs | Accepted |
| [0104](0104-deviations-replication-mfa-delete-notifications.md) | Give the record Bucket no cross-region replication, MFA delete or event notification | Accepted |
| [0105](0105-ledger-config-changed-only-by-ci-apply.md) | Do not let anyone outside the log-archive CI apply role change the record Bucket, keys or delivery | Accepted |

### 02 Key

| ID | Title | Status |
| --- | --- | --- |
| [0201](0201-ledger-key.md) | This use case holds the record key, and allows the plan writer only data key generation, the apply writer generation and decryption, and the reader only decryption | Accepted |
