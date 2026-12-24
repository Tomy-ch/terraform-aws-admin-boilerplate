# ops-ledger

A use case that stores the per-row records of AWS writes made outside Terraform ([ADR-0606](../../docs/adr/0606-out-of-band-aws-operations.md)) in a form that cannot be rewritten or deleted. In the log archive (log-archive) account, it owns one pair of an S3 Bucket with Object Lock and a key that encrypts the records per path (the CI path, and the local path when `local_writers` is passed), and one receiving end for the S3 server access logs of the two Buckets ([ops-ledger/ADR-0001](docs/adr/0001-log-archive-placement.md)).

## Problem solved

It keeps the approvals, attempts, and per-row intents and results of ops-migrate, for the retention period, in a place where the Bucket Policy and Object Lock refuse both deletion and rewriting (ADR-0606 decisions 14 and 16). The writers are the ops-migrate roles of each env. The apply role can write under its own env's key prefix (`<env>/`), and the plan role can write only its own session's manifest (`<env>/<role の ID>:<実行 ID>/manifest.json`, limited by `${aws:userid}` in the Resource of the Bucket Policy's Allow), both with conditional writes (`If-None-Match`) ([ops-ledger/ADR-0102](docs/adr/0102-ledger-bucket-policy.md)). The apply role reads the approved manifest and the attempt records by version ID before writing, so it also has listing, reading, and decryption of its own env's records. Only requests that omit the encryption header or that use SSE-KMS naming the record key are accepted. Records are assumed to be small (a few KB each), and writers write with a single PutObject. The plan writer's key permission is only data key generation, so multipart writes are not possible. A single PutObject requires only data key generation ([ops-ledger/ADR-0201](docs/adr/0201-ledger-key.md)). An SCP prevents the Bucket, key, and delivery configuration from being changed by anyone other than the log-archive CI apply role ([ops-ledger/ADR-0105](docs/adr/0105-ledger-config-changed-only-by-ci-apply.md)).

## Execution form and network boundary

- No process runs on AWS. The writers are the CI ops-migrate roles of each account (the CI record Bucket) and local break-glass runs passed in `local_writers` (the local-path record Bucket); in both cases only the ADR-0606 paths write. The CI roles cannot write to the local-path record Bucket or use its key, and the break-glass roles cannot write to the CI record Bucket or use its key (ADR-0606 decision 19)
- There is no outbound egress. The Bucket enables all four Public Access Block settings and disables ACLs (`BucketOwnerEnforced`)
- Non-TLS requests and writes without `If-None-Match` are refused by a Deny in the Bucket Policy
- Server access logs are sent to a Log Group in the same account through CloudWatch Logs delivery ([ops-ledger/ADR-0103](docs/adr/0103-server-access-logs-to-cloudwatch.md))

## Public contract

| Input | Type | Meaning |
| --- | --- | --- |
| `project` | `string` (lowercase letters and digits) | The project token placed at the start of names. It does not contain a cloud-kind name (`cloud_words` of `modules/project-token`) even as a substring ([ADR-0210](../../docs/adr/0210-project-token-names-role-not-cloud.md)) |
| `env` | `log-archive` | The env token of the account where it is placed. Retention is applied in COMPLIANCE mode ([ops-ledger/ADR-0101](docs/adr/0101-object-lock-retention.md)) |
| `retention_days` | `number` (an integer from 365 to 3653, no default) | The number of days each version of a record is locked. Nobody can shorten it. Lifecycle does not expire the current version (noncurrent versions are removed by lifecycle after retention) |
| `access_log_retention_days` | `number` (365, 400, 545, 731, 1096, 1827, 2192, 2557, 2922, 3288, 3653) | Retention days of the Log Group for server access logs |
| `writers` | `map(object({ plan = optional(set(string), []), apply = optional(set(string), []) }))` (the key is an env name of lowercase letters, digits, and hyphens starting with a lowercase letter. The values are IAM role ARNs (a path is allowed). One or more envs, and one or more roles in total for each env. A role appears in only one place. No default) | The roles that write records. A `plan` role can write only its own session's manifest in that env (`<env>/${aws:userid}/manifest.json`, where `aws:userid` is `<role の ID>:<実行 ID>`). An `apply` role (the CI apply role) can write under that env's key prefix `<env>/`, list the versions under the same prefix (`s3:ListBucketVersions`), read with a version ID (`s3:GetObjectVersion`), and decrypt ([ops-ledger/ADR-0102](docs/adr/0102-ledger-bucket-policy.md), [0201](docs/adr/0201-ledger-key.md)) |
| `readers` | `map(set(string))` (the key is an env name of lowercase letters, digits, and hyphens starting with a lowercase letter. The values are IAM role ARNs (a path is allowed). One or more roles for each env. Empty by default. Not shared with writers) | The roles that read records. Each role can read only under that env's key prefix, through version listing and reads with a version ID (`s3:GetObject` without naming a version and `s3:ListBucket` are not allowed). Roles in the same account as the record Bucket are also accepted ([ops-ledger/ADR-0201](docs/adr/0201-ledger-key.md)) |
| `local_writers` | `map(set(string))` (the key is an env name of lowercase letters, digits, and hyphens starting with a lowercase letter. The values are IAM role ARNs (a path is allowed). One or more roles for each env. A role appears in only one place and is not shared with `writers` or `readers`. Empty by default) | The roles that write records for the local path (ADR-0606 decision 19) (the break-glass role of each env). If non-empty, it creates a Bucket (`<project>-<env>-ops-local-<account>-<region>-an`) and a key (alias `<project>-<env>-ops-local`) separate from the CI records, and allows each role only the same shape as `apply` in `writers` (conditional writes under `<env>/` of that Bucket, version listing and reads with a version ID, and data key generation and decryption through S3 with that key). `kms:DescribeKey` for the root of another account is not allowed. If empty, the local-path Bucket and key are not created ([ops-ledger/ADR-0102](docs/adr/0102-ledger-bucket-policy.md) decision 7, [0201](docs/adr/0201-ledger-key.md) decision 2) |

| Output | Meaning |
| --- | --- |
| `bucket_name` | The name of the record Bucket (`<project>-<env>-ops-ledger-<account>-<region>-an`). Known after the Bucket Policy |
| `bucket_arn` | The ARN of the record Bucket |
| `kms_key_arn` | The ARN of the record key. The IAM policies of writers and readers in other accounts also need the same permissions as the Key Policy ([ops-ledger/ADR-0201](docs/adr/0201-ledger-key.md)) |
| `local_bucket_name` | The name of the local-path record Bucket (`<project>-<env>-ops-local-<account>-<region>-an`). Known after the Bucket Policy. `null` if `local_writers` is empty |
| `local_bucket_arn` | The ARN of the local-path record Bucket. `null` if `local_writers` is empty |
| `local_kms_key_arn` | The ARN of the local-path record key. The local path is received as a pair with the Bucket. `null` if `local_writers` is empty |

## supported / unsupported

supported:

- Storage of ops-migrate per-row records (key prefix per env; separate Buckets and keys for the CI path and the local path)
- COMPLIANCE retention in log-archive
- Delivery of the Bucket's S3 server access logs to CloudWatch Logs

unsupported:

| Request | Reason |
| --- | --- |
| Placing it in an account other than log-archive, or placing Buckets beyond one per path | [ops-ledger/ADR-0001](docs/adr/0001-log-archive-placement.md) |
| Writers other than ops-migrate (AWS services, direct writes by people) | [ops-ledger/ADR-0102](docs/adr/0102-ledger-bucket-policy.md) |
| A writer specifying, per object, retention with a mode or number of days different from the default, or a legal hold | The Bucket Policy refuses it (same as above) |
| Cross-region replication, MFA delete, event notification | [ops-ledger/ADR-0104](docs/adr/0104-deviations-replication-mfa-delete-notifications.md) |
| Storage class transitions | Records are small, and there is no single recommendation for cost optimization |
| Reconciling record Puts against CloudTrail data events | Out of scope of ADR-0606 decision 17 |

## Owners

| resource | Owner |
| --- | --- |
| The record Bucket and its attachments, Bucket Policy, lifecycle, delivery source and delivery, input preconditions | [`internal/ledger-bucket`](internal/ledger-bucket/) (Object Lock is not in `modules/s3`, so the whole Bucket is placed here). Called twice, for the CI path and the local path |
| The two record keys and the access log key | Calls [`modules/kms`](../../modules/kms/README.md) three times |
| The access log Log Group, resource policy, and delivery destination (shared by the two Buckets) | [`modules/vended-log-group`](../../modules/vended-log-group/README.md) |
| The writer and reader roles and their IAM policies | Outside this use case (`deployment-identity`, ADR-0606 decision 12) |

## Dependent use cases and decision Issues

- Writers and readers: the ops-migrate roles (#1909, `deployment-identity`). Pass the role ARNs to `writers` and `readers`. The local-path writers are the break-glass roles of each env (`organization-baseline`), passed to `local_writers`. The Key Policy requires principals to exist and be visible, so call it after the roles are created
- Account: the log-archive account. The log-archive workload root (`env/log-archive/`) calls it. The apply order (stage 1 of the identity root, this use case, and the stage 2 key statements) is in the [ops-ledger runbook](../../docs/setup/ops-ledger.md)
- Governance: the SCP `protect-log-vault` of `organization-baseline`. Only the CI apply role is exempted. Between creating the local-path record components and the SCP naming them, they are outside the protection ([ops-ledger/ADR-0105](docs/adr/0105-ledger-config-changed-only-by-ci-apply.md))

## Operations

- The key of a plan writer's manifest contains the plan role's ID (`<env>/<role の ID>:<実行 ID>/manifest.json`). Recreating the role changes the role ID, and subsequent plan manifests are placed under the new key. Manifests under the previous key remain for the retention period. Apply reads with the key and version ID passed at launch, and reconciliation reads the single version of the key passed at launch. Both rebuild the key from the plan session's AssumedRoleId and run ID recorded in the manifest and compare it with the passed key, so recreation does not break reading past records ([ops-ledger/ADR-0102](docs/adr/0102-ledger-bucket-policy.md) decision 3)

## Verification

- Unit Test (`tests/ledger.tftest.hcl`): the Bucket name, the default retention (COMPLIANCE with the input days) and not having `force_destroy`, the wiring of the record key and the access log delivery, how key users are split (plan writers, apply writers, and readers, in the same account and other accounts), and DescribeKey through the alias for the accounts of writers and readers in other accounts. The wiring of the local-path record Bucket and key (the Allow and key users are only the `local_writers` roles, and the CI record Bucket and key do not name the break-glass roles), that the access logs of the two Buckets point from separate delivery sources to the same delivery destination, that nothing is created when `local_writers` is empty, and the length of both Bucket Policies and the Key Policy across six envs
- Unit Test (`internal/ledger-bucket/tests/`): the Bucket namespace and Object Lock, versioning, public access blocking, SSE-KMS (without Bucket Key), lifecycle days, access log delivery, exact match of the Bucket Policy statements, accepting same-account readers and rejecting readers that are also writers, and module input checks
- Contract Test (`tests/validation.tftest.hcl`): the input shapes accepted and refused. Rejecting role overlap across paths is checked by the preconditions of both Bucket modules (`internal/ledger-bucket/tests/policy.tftest.hcl`) and by the parent passing the other path's roles to that module (`tests/ledger.tftest.hcl`)
- reference (`reference/`): the plan and the Policy Test input
- Policy Test (`make tf-policy`): on the reference plan, that the key's statements for writers and readers in other accounts are limited to the fixed-shape statements of the declared Key Policy (`PLAN-KMS-03`), the prefix statement for same-account readers (`PLAN-KMS-12`), and the DescribeKey statement through the alias (`PLAN-KMS-13`). On the mock plan of the log-archive workload root, that the default retention is COMPLIANCE with the configured days, that writes without `If-None-Match` and deletions are refused, and that the plan writers' Allow covers only their own session's manifest. The same rules are applied to the local-path record Bucket and key, and the Allow and the key's cryptographic operations are only for the break-glass roles (`PLAN-OPL-*` of `plan.env_ops_ledger`, ADR-0606 decisions 16 and 19)
- Real-environment tests (Integration / E2E): none ([ADR-0401](../../docs/adr/0401-testing-policy.md)). "What it does not guarantee" owns the failure modes that mocks cannot detect

## What it does not guarantee

- That the writers' IAM policies match the permissions of the Key Policy and the Bucket Policy (`deployment-identity`, which owns the writer roles, checks this)
- There is no test that verifies the following on real AWS. The exact match of the Bucket Policy in the Unit Test checks the statement shapes
  - That creating an Object Lock Bucket succeeds in the account regional namespace
  - That the Object Lock default retention and the default encryption (the record key, no Bucket Key) can be read back as the actual Bucket's configuration
  - That non-TLS requests are refused
  - That writes without `If-None-Match` are refused, and that a conditional write to an existing key returns 412
  - That a write omitting the encryption header uses the record key through the Bucket's default encryption and gets the default retention, and that a single `PutObject` by a writer without `kms:Decrypt` succeeds
  - That writes to keys outside the writer's env prefix and writes with encryption other than the record key (AES256, `aws:kms` with the key omitted, the access log key) are refused
  - That changes to retention and legal hold, version deletion, and writes specifying retention with a non-default mode or days, or a legal hold, are refused
  - That writes by principals that are not writers, writes outside a plan writer's manifest, and replication writes are refused
  - That writers and readers in other accounts can write and read through the Bucket Policy and the Key Policy
  - That server access logs arrive in the Log Group
  - That lifecycle expiration does not hit the Bucket Policy's Deny, and that noncurrent versions and delete markers are removed after retention
- That writes specifying retention that differs from the default by less than one day are refused. How the remaining days are counted is not officially documented
- That writes explicitly specifying retention with the same mode and days as the default succeed. Record writers do not specify retention
- That writes specifying a retention deadline carry the remaining-days condition key. Without it, the refusal of shorter and longer retention does not take effect. Whether a put-object that specifies retention is also authorized for `s3:PutObjectRetention` is not officially documented
- Whether refusing deletion with a specified version ID requires a Deny on `s3:DeleteObject` in addition to `s3:DeleteObjectVersion` ([ops-ledger/ADR-0101](docs/adr/0101-object-lock-retention.md) decision 5). The Bucket Policy refuses both
- The range that governance of the Bucket, key, and delivery configuration does not reach (principals of the management account, root sessions from `sts:AssumeRoot`, etc.). What [ops-ledger/ADR-0105](docs/adr/0105-ledger-config-changed-only-by-ci-apply.md) does not guarantee
- That, on real requests, writes to keys containing `:` succeed, and that `${aws:userid}` in the Bucket Policy is substituted for requests by a plan role in another account. The plan writers (the ci-ops-plan role of each env) can be assumed only through GitHub OIDC, so this cannot be verified through the owner's local entry point. Verify it on the first launch of ops-plan in dev, and do not enable the ops-plan workflow until then ([ops-ledger runbook](../../docs/setup/ops-ledger.md))

## Official implementation reference ([ADR-0206](../../docs/adr/0206-official-implementations-as-reference.md) decisions 7 and 8)

Reference date: 2026-12-15 (2026-12-16 for `aws:userid` and the SSE-KMS PutObject permissions)

AWS Provider v6.73.0

- Primary sources consulted: in the Amazon S3 User Guide, [Locking objects with Object Lock](https://docs.aws.amazon.com/AmazonS3/latest/userguide/object-lock.html), [Prevent object overwrites with conditional writes](https://docs.aws.amazon.com/AmazonS3/latest/userguide/conditional-writes.html), [Enforce conditional writes](https://docs.aws.amazon.com/AmazonS3/latest/userguide/conditional-writes-enforce.html), [Logging options for Amazon S3](https://docs.aws.amazon.com/AmazonS3/latest/userguide/logging-with-S3.html), and [Security best practices](https://docs.aws.amazon.com/AmazonS3/latest/userguide/security-best-practices.html); Security Hub [S3 controls](https://docs.aws.amazon.com/securityhub/latest/userguide/s3-controls.html); AWS KMS [PutKeyPolicy](https://docs.aws.amazon.com/kms/latest/APIReference/API_PutKeyPolicy.html); in the Amazon S3 User Guide, [Using server-side encryption with AWS KMS keys (SSE-KMS)](https://docs.aws.amazon.com/AmazonS3/latest/userguide/UsingKMSEncryption.html); in the IAM User Guide, [IAM policy elements: Variables and tags](https://docs.aws.amazon.com/IAM/latest/UserGuide/reference_policies_variables.html)

Adopted findings:

- Default retention in COMPLIANCE mode (Security Hub S3.15). Versioning (a prerequisite of Object Lock, S3.14)
- SSE-KMS with a customer managed key (S3.17)
- Enforcing conditional writes with `s3:if-none-match` in the Bucket Policy (S3 User Guide "Enforce conditional writes")
- Requiring TLS in the Bucket Policy (S3.5), Public Access Block, and disabling ACLs
- Lifecycle (S3.10, S3.13). Remove noncurrent versions and expired delete markers, and do not expire the current version ([ops-ledger/ADR-0101](docs/adr/0101-object-lock-retention.md))
- Key Policy principals must exist and be visible (PutKeyPolicy). Name a writer role only after that role exists
- A single SSE-KMS PutObject requires only `kms:GenerateDataKey`, and multipart also requires `kms:Decrypt` (S3 User Guide "Using server-side encryption with AWS KMS keys")
- The `aws:userid` of an assumed-role session is `<role の ID>:<session の名前>`, and a policy variable can be placed in the resource part of the ARN in a resource policy's Resource (IAM User Guide "IAM policy elements: Variables and tags"). This is used to limit the key of a plan writer's manifest

Findings not adopted and reasons:

- Cross-region replication (S3.7), MFA delete (S3.20), event notification (S3.11): [ops-ledger/ADR-0104](docs/adr/0104-deviations-replication-mfa-delete-notifications.md)
- Server access logs delivered to S3 (S3.9): [ops-ledger/ADR-0103](docs/adr/0103-server-access-logs-to-cloudwatch.md)
- Bucket Key: per-object records would no longer remain in the KMS CloudTrail ([ops-ledger/ADR-0201](docs/adr/0201-ledger-key.md))
- Using CloudTrail data events to record object and bucket operations (an S3 User Guide recommendation): it incurs cost, and ADR-0606 places reconciliation of record Puts out of scope

## Deviations from official recommendations ([ADR-0207](../../docs/adr/0207-default-value-policy.md) decision 11)

| Deviation | Record |
| --- | --- |
| Does not have server access logs delivered to S3 (S3.9) | [ops-ledger/ADR-0103](docs/adr/0103-server-access-logs-to-cloudwatch.md) |
| Does not have cross-region replication, MFA delete, or event notification (S3.7, S3.20, S3.11) | [ops-ledger/ADR-0104](docs/adr/0104-deviations-replication-mfa-delete-notifications.md) |
