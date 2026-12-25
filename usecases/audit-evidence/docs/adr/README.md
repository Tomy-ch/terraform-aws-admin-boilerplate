# Architecture Decision Records (audit-evidence)

Design decisions that apply only to the `audit-evidence` use case. Repository-wide ADRs live in [`docs/adr/`](../../../../docs/adr/README.md), and placement and numbering follow [ADR-0001](../../../../docs/adr/0001-adr-process-and-placement.md).

## Index

### 00 Placement

| ID | Title | Status |
| --- | --- | --- |
| [0001](0001-log-archive-placement.md) | Place one organization evidence vault in the log-archive account, and start as experimental | Accepted |

### 01 Protection of storage

| ID | Title | Status |
| --- | --- | --- |
| [0101](0101-object-lock-retention.md) | Lock every version of the evidence with the Object Lock default retention, and expire it after the same number of days | Accepted |
| [0102](0102-archive-bucket-policy.md) | The archive Bucket Policy holds only Deny without principal exceptions and Allow for typed writer services and the one investigation role | Accepted |
| [0103](0103-deviations-replication-mfa-delete-notifications.md) | Give the archive Bucket no cross-region replication, no MFA delete and no event notification | Accepted |
| [0104](0104-server-access-logs-to-cloudwatch.md) | Deliver the S3 server access logs of the archive Bucket to CloudWatch Logs | Accepted |
| [0105](0105-vault-config-changed-only-by-ci-apply.md) | Let nothing outside the log-archive CI apply role change the vault's Bucket, keys, log delivery or alarms | Accepted |
| [0106](0106-config-landing-bucket-and-replication.md) | Receive Config delivery and GuardDuty finding export in a landing Bucket per writer, and carry them to the vault with same-region replication | Accepted |

### 02 Keys

| ID | Title | Status |
| --- | --- | --- |
| [0201](0201-archive-key-cross-account-services.md) | This use case owns the evidence key, and lets the trail, Config and GuardDuty of accounts other than the key's account encrypt with it in a typed way | Accepted |

### 03 Monitoring

| ID | Title | Status |
| --- | --- | --- |
| [0301](0301-delivery-stall-alarm.md) | Notify the same account's notification Topic when writes to the archive Bucket stop for one hour | Accepted |
