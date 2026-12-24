# Architecture Decision Records (state-backend)

Design decisions that apply only to the `state-backend` use case. [`docs/adr/`](../../../../docs/adr/README.md) holds the repository-wide ADRs, and placement and numbering follow [ADR-0001](../../../../docs/adr/0001-adr-process-and-placement.md).

## Index

### 00 Placement

| ID | Title | Status |
| --- | --- | --- |
| [0001](0001-management-account-placement.md) | Place the management account's own state Bucket in the management account | Accepted |
| [0002](0002-service-state-backend.md) | Provision the service platform repository's state and output Buckets and key with a dedicated internal module | Accepted |

### 01 State protection

| ID | Title | Status |
| --- | --- | --- |
| [0101](0101-sse-kms-with-state-key.md) | Encrypt the state Bucket with SSE-KMS under the state key, and have the backend name the key's ARN | Accepted |
| [0102](0102-no-mfa-delete-or-object-lock.md) | Do not apply MFA delete or Object Lock to the state Bucket | Accepted |
| [0103](0103-expire-noncurrent-state-versions.md) | Expire overwritten versions in the state Bucket after the retention period | Accepted |
| [0104](0104-state-object-write-deny.md) | Limit object writes to the state Bucket, with the Bucket Policy, to combinations of CI role, object key and operation | Accepted |
| [0105](0105-no-server-access-logs.md) | Give the state Bucket and the two output Buckets no S3 server access logs | Accepted |
| [0106](0106-no-aws-backup.md) | Give the state Bucket and the two output Buckets no AWS Backup backups | Accepted |

### 02 Plan output

| ID | Title | Status |
| --- | --- | --- |
| [0201](0201-plan-output-bucket.md) | Place CI's plan and apply output in dedicated Buckets where it expires after the retention period | Accepted |
