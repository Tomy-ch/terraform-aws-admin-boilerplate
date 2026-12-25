# ADR-0201: This use case holds the record key, and allows the plan writer only data key generation, the apply writer generation and decryption, and the reader only decryption

- Status: Accepted
- Date: 2026-12-15
- Scope: ops-ledger
- Related: repository-wide/ADR-0301 (least-privilege-policy), repository-wide/ADR-0606 (out-of-band-aws-operations), ops-ledger/ADR-0102 (ledger-bucket-policy)

## Context

The records are encrypted with a customer managed key (Security Hub S3.17). Most writers are roles in accounts other than log-archive, and KMS requires, for a principal of another account, permission from both the Key Policy and the IAM policy of the principal's account (the proviso of repository-wide/ADR-0301 (least-privilege-policy) decision 12). KMS requires the principals in a Key Policy to exist and be visible (AWS KMS API Reference "PutKeyPolicy"). `modules/kms` allows a role of another account decryption via S3 (`cross_account_s3_readers`) and data key generation via S3 (`cross_account_s3_writers`), and a role of the same account only data key generation via S3 (`access = "write"`), generation and decryption (`access = "read-write"`), or only decryption (`access = "read"`). In both cases it allows these only for objects under a prefix. The identity root of another account looks up the record key ARN from the alias ARN with DescribeKey (deployment-identity/ADR-0201 decision 24; `describe_key_accounts` of `modules/kms`). With a Bucket Key, the encryption context becomes the Bucket ARN, and KMS's CloudTrail keeps no per-object record.

## Decision

1. This use case holds the record key with `modules/kms`. The key of the access log Log Group is held separately. The local-path record Bucket (ops-ledger/ADR-0001 decision 1) has a separate key (alias `<project>-<env>-ops-local`); that Bucket's default encryption is SSE-KMS with that key, without a Bucket Key (the same as decision 3).
2. Build the key users from the writers and readers of that key's Bucket, as follows. The CI record key is built from the inputs `writers` and `readers`, and the local-path record key from the input `local_writers`; the roles of `local_writers` get the same form as the apply writer (data key generation and decryption via S3, under that env's key prefix; use the form in the items below for the same account or another account). The CI record key does not name the break-glass role, and the local-path record key does not name the CI roles. The local-path record key does not allow `kms:DescribeKey` to the root of another account (the local path receives the key ARN from an output).
   - Writer in the same account as log-archive: data key generation via S3 (`via = "s3"` and `access = "write"` in `users.roles`), under that env's key prefix. The apply writer is also allowed decryption via S3 under the same prefix (`access = "read-write"`; ops-ledger/ADR-0102 (ledger-bucket-policy) decision 3). The plan writer is not allowed decryption
   - Writer in another account: data key generation via S3 (`cross_account_s3_writers`), under that env's key prefix. The apply writer is also allowed decryption via S3 under the same prefix (`cross_account_s3_readers`). The plan writer is not allowed decryption
   - Reader in the same account as log-archive: only decryption via S3 (`via = "s3"`, `access = "read"` and `object_prefixes` in `users.roles`), under that env's key prefix
   - Reader in another account: only decryption via S3 (`cross_account_s3_readers`), under that env's key prefix
   - The roots of the writers' and readers' accounts other than log-archive are allowed only `kms:DescribeKey` that points at the record key's alias (`describe_key_accounts`; condition `kms:RequestAlias`). No cryptographic operations are allowed
3. The Bucket's default encryption is SSE-KMS with this key, without a Bucket Key.
4. Name the writer and reader roles after they exist. Do not place the same role in both `writers` and `readers` (the plan writer would get decryption). Decision 2 grants the apply writer's decryption directly, without going through `readers`. The check of this input fails before the key is written.
5. A writer writes with a single PutObject. The only KMS Action that a single SSE-KMS PutObject needs is data key generation (Amazon S3 User Guide "[Using server-side encryption with AWS KMS keys (SSE-KMS)](https://docs.aws.amazon.com/AmazonS3/latest/userguide/UsingKMSEncryption.html)"). A multipart write also needs decryption, so the plan writer cannot do it. An env calls this use case only after each env's identity root has created the ops-migrate roles (stage 1). Stage 2, in which the identity root of another account places the record key statements, comes after the apply of this use case (deployment-identity/ADR-0201 decision 24).

## Alternatives considered

### Option A: Use a Bucket Key

KMS requests decrease, but KMS's CloudTrail keeps no per-object record. An audit evidence Bucket would lose that record. Not adopted.

### Option B: Also allow the plan writer decryption

plan only writes the manifest and does not read records. Adding decryption would let a plan session read the records of other run IDs. Not adopted.

### Evaluation

| Axis | Option A | Option B | Adopted |
| --- | --- | --- | --- |
| Security | Medium | Low | High |
| Testability | High | High | High |
| Contract Clarity | High | Medium | High |
| Maintainability | High | High | High |
| Scope Control | High | Medium | High |

For the definitions of the axes, see repository-wide/ADR-0101 (architecture-principles).

## What is deliberately given up

- The reduction of KMS requests by a Bucket Key

## Guarantee scope

- Guaranteed: the key users are split as in decision 2. The users of the local-path record key are only the roles of `local_writers`. The Bucket's default encryption is SSE-KMS with this key, without a Bucket Key
- Not guaranteed: that the writers' and readers' IAM policies have the same permissions as the Key Policy (`deployment-identity`, which holds the writer roles, checks this). That in actual requests a single PutObject passes with only the data key generation permission (this relies on the official documentation, and is to be confirmed at the first start of ops-plan in dev)

## Verification

- Unit Test (`key_users` in `tests/ledger.tftest.hcl`): how the key user statements are split. The key user statements of the local-path record key (the same test and `PLAN-OPL-05`)
- Policy Test (`PLAN-KMS-03`, `12`, `13`): the statements for writers and readers of other accounts are limited to the fixed form of the declared Key Policy. The prefix statements for readers of the same account are limited to the fixed form of the declared Key Policy (`kms_key_policy.prefix_readers`). The DescribeKey-through-alias statements are limited to the fixed form of the declared Key Policy (`kms_key_policy.cross_account_describers`)
- Unit Test of `modules/kms`: the form of the `cross_account_s3_writers` statement, and that it rejects roles of the same account. The form of the prefix statement for `access = "read"`
- Unit Test (`internal/ledger-bucket/tests/policy.tftest.hcl`): accepts readers of the same account, and rejects a reader that is also a writer

## Consequences

- The IAM policies of the writer roles need encryption permission for this key (the proviso of repository-wide/ADR-0301 (least-privilege-policy) decision 12).

## Conditions for revisiting

- When the cost of KMS requests becomes a problem (re-compare Option A)
