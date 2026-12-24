# s3

A general module that holds an S3 Bucket and its invariants (ADR-0102 decisions 12 and 15). It holds only mechanisms that hold in the same shape for every usecase, and does not carry per-usecase differences as input switches.

## What it owns

| resource | Value |
| --- | --- |
| `aws_s3_bucket` | The name is `<name>-<account_id>-<region>-an`, `bucket_namespace = "account-regional"`, `force_destroy = false`. It fails at plan when the full name exceeds 63 characters |
| `aws_s3_bucket_public_access_block` | All four settings `true` |
| `aws_s3_bucket_ownership_controls` | `BucketOwnerEnforced` (disables ACLs) |
| `aws_s3_bucket_versioning` | `Enabled` |
| `aws_s3_bucket_lifecycle_configuration` | One rule for the whole Bucket (empty filter). It deletes overwritten versions after `noncurrent_version_retention_days` days, removes expired delete markers, and aborts incomplete multipart uploads after 1 day. It does not expire current versions and does not transition storage classes (`usecases/state-backend/docs/adr/0103-expire-noncurrent-state-versions.md`) |
| `aws_s3_bucket_server_side_encryption_configuration` | `aws:kms` (SSE-KMS) naming the `kms_key_arn` key, `bucket_key_enabled = false`, `blocked_encryption_types = ["SSE-C"]`. It fails at plan unless the key is in the same partition, region and account as the Bucket |
| `aws_s3_bucket_policy` | A Deny-only document. (1) Denies requests not over TLS (`aws:SecureTransport` is `false`) for every operation on the Bucket and its objects. (2) Denies object writes (`s3:PutObject`, `s3:DeleteObject`, `s3:DeleteObjectVersion`, `s3:ReplicateObject`, `s3:ReplicateDelete`) to principals other than those of `object_writers` and `bootstrap_executor`. (3) Denies each principal writes outside its `keys`, operations outside its `access`, `s3:DeleteObjectVersion`, and writes by replication. (4) Denies `s3:PutObject` whose encryption method header is not `aws:kms`, whose key ID header is not `kms_key_arn`, or whose method is `aws:kms` with no key ID header. The Resource of (2)-(4) is only the object ARN and does not include Bucket configuration Actions. Principals are written as exact ARNs with `ArnNotEquals` and `ArnEquals` on `aws:PrincipalArn`, and condition keys are compared only after `Null` confirms they are present (`usecases/state-backend/docs/adr/0104-state-object-write-deny.md`) |

`kms_key_arn` accepts only a KMS key ARN (`key/<key-id>`), rejects alias ARNs and multi-Region keys, and has no default. Multi-Region keys (`mrk-`) are rejected because `modules/kms` does not create multi-Region keys. S3 does not validate the key in the Bucket encryption configuration, so a precondition checks that the key is in the same place. The reason for not using Bucket Keys is held by `usecases/state-backend/docs/adr/0101-sse-kms-with-state-key.md`.

`object_writers` is a map of roles allowed to write. It requires one or more entries and has no default. The key goes into a Sid, so it is limited to alphanumerics starting with a lowercase letter. `role_arn` is a role ARN (rejecting user, assumed-role, root and wildcards) and each must be distinct. `keys` is one or more keys without wildcards. `access` is `write` (`s3:PutObject` and `s3:DeleteObject`) or `delete` (`s3:DeleteObject` only). `bootstrap_executor` is an IAM user allowed to write only during bootstrap (a name without a path, and `keys`), and defaults to `null`. The module builds its ARN from the account and partition. That user enters with `access = write` and is also exempt from the denial on the encryption method header. Neither accepts AWS Action strings or policy statements (ADR-0204 decisions 1 and 2).

`noncurrent_version_retention_days` accepts an integer of 1 or more and has no default. A consumer that expires current versions does not use this module and places its Bucket in `internal/` (`usecases/state-backend/docs/adr/0201-plan-output-bucket.md`).

`create_after` is an identifier after which the Bucket is created, and defaults to `null`. When omitted, no dependency is added. When passed, the Bucket is created after the objects the passed expression references. Only the Bucket resource references it, in `depends_on`; the value is not read and not passed to AWS. The Bucket name and the plans of other resources that reference the Bucket do not change (unlike a module-level `depends_on`, it does not delay reads of the module's data sources). `conftest/hcl/resource_order` checks that the ordering is in `depends_on`.

`name` accepts only lowercase letters, digits and hyphens, and rejects prefixes reserved by S3. This module does not check whether the first half follows `<project>-<env>-...`. The calling usecase builds the first half, and the usecase's tests pin its shape.

| Output | Consumer |
| --- | --- |
| `bucket_name` | `state-backend` (the backend configuration, and the id of the `import` block in stage 2 of the env's identity root) |
| `bucket_arn` | `deployment-identity` via `state-backend` (narrowing the Resource in the CI role's IAM to the state Bucket). It is built from the name, so it is known even in the plan that creates the Bucket |
| `noncurrent_version_retention_days` | The Contract Test of `state-backend` (the public input reaches the rule's day count) |
| `kms_key_arn` | The Contract Test of `state-backend` (default encryption names the state key) |
| `object_writers` | The Contract Test of `state-backend` (`ci_role_arns` and `bootstrap_executor_user_name` reach the write exceptions) |

`bucket_name` returns the name the module built, not a Bucket attribute. It does not reference the Bucket, so that it can be used as the id of an `import` block (referencing it would create a cycle with the import target). `tests/naming.tftest.hcl` checks that the value matches the Bucket name.

The Bucket Policy is built with `jsonencode` so that tests can check the document's contents under mocks (under `mock_provider`, the `json` of `aws_iam_policy_document` becomes a meaningless string). A Bucket can hold only one Policy, so the TLS denial and the write denial are in the same document.

The configuration the stage 1 CLI creates is `import`ed in stage 2, and the plan is confirmed to show no changes to it (ADR-0602 decision 8). What the CLI does not create in stage 1 (decision 5 of the same) appears as additions in the stage 2 plan.

The stage 1 CLI must create the Bucket with the same name as this module (`-<account_id>-<region>-an`) and in the same namespace. Stage 1 of [`docs/setup/bootstrap.md`](../../docs/setup/bootstrap.md) holds that procedure.

Attachments needed by only one usecase (Object Lock, CORS, notifications and so on) are not added to this module. That usecase places the whole Bucket in its `internal/` (ADR-0102 decisions 15 and 18).

## What it does not guarantee

- Of the four Security tools (ADR-0501 decision 6), Trivy, Checkov and KICS fail a value with Public Access Block removed, and only Checkov (CKV2_AWS_65) fails an ownership value that enables ACLs. No fixed Semgrep rule matches this module's values. For checks of the TLS requirement, only KICS 4bc4dd4c was confirmed (Trivy, Checkov and Semgrep were not confirmed). 4bc4dd4c cannot read this module's Bucket Policy, which builds Statements with `concat`, so it is suppressed in `policy.tf`, and for the same reason KICS checks on the Bucket Policy's Allow do not work either. Policy Test `PLAN-SBW-08` checks that the state Bucket's Bucket Policy has the TLS denial, and `PLAN-SBW-09` checks that it has no statement other than Deny, on the reference plan
- Checks for access logs, notifications, cross-Region replication, MFA delete, IAM Access Analyzer and tags, the Semgrep false positive on versioning, and the KICS TLS check (KICS cannot read the Deny because Statements are built with `concat`) are suppressed. The reasons and withdrawal conditions are held at each suppression site (the top of `main.tf` / `policy.tf` / `encryption.tf` and `aws_s3_bucket.this`)
- `tests/naming.tftest.hcl` checks the values of `bucket_namespace`, `force_destroy`, `object_lock_enabled`, ownership, versioning (including not passing `mfa`) and encryption with mock plan. `tests/encryption.tftest.hcl` checks the validation and precondition of `kms_key_arn`. `tests/policy.tftest.hcl` checks the Bucket Policy document as an exact match with mock apply, and `tests/writers.tftest.hcl` checks the input validation of `object_writers` and `bootstrap_executor`. `tests/lifecycle.tftest.hcl` checks the lifecycle rule and input validation. The `days` of current-version expiration, the filter's `prefix` and the Bucket it attaches to are not known at plan, so they are checked with mock apply. All of these pin values derived from the module's declaration and belong to Unit Test (ADR-0501 decision 9)
- No test checks that the real S3 API rejects requests not over TLS, writes by principals not in the exceptions, and encryption other than the state key (E2E. ADR-0401 decision 4)
- Writes by AWS service principals. Requests without `aws:PrincipalArn` hit the write denial. Revisit when a usecase with a service principal that needs to write uses this module
- Object operations outside the Actions of (2)-(4) (`s3:PutObjectAcl`, `s3:PutObjectTagging`, `s3:DeleteObjectTagging`, `s3:AbortMultipartUpload`). ACLs are disabled, and the others do not change object contents
- Whether, and in what form, S3 fills the encryption condition keys on multipart part upload and completion requests. If it fills them in key ID form, (4) rejects multipart writes
- That lifecycle actually deletes versions on schedule (S3 performs expiration asynchronously)
- That `noncurrent_version_retention_days` and `kms_key_arn` have no default and do not accept null (`nullable = false`). Every test passes a value, and a run that passes null cannot be accepted by `expect_failures`, so removing either does not fail. Only review checks it
- Creating lifecycle after versioning (`depends_on`). Creation order does not appear under mocks, and no test checks it

## Versions

- `versions.tf` declares the AWS Provider lower bound derived from the arguments and behavior this module uses (ADR-0205 decision 7). The lower bound is set by the release in which `aws_s3_bucket` began delegating the deprecated nested attributes it does not write to dedicated resources (a release later than the one that added `bucket_namespace`). The canonical in `providers/` holds the version used for tests
- Terraform is `>= 1.11.0, < 2.0.0`. The lower bound is the requirement of `override_during`, which the tests use (since 1.11.0)

## Official implementation reference (ADR-0206 decisions 7 and 8)

Reference date: 2026-10-25 (the lifecycle item on 2026-11-08, the SSE-KMS and Bucket Key items on 2026-11-12, the write denial item on 2026-11-13. The `aws_s3_bucket_policy` documentation of AWS Provider 6.70.0)

- No S3 Registry module published by AWS / HashiCorp was found (the results of `https://registry.terraform.io/v1/modules/search?q=s3&provider=aws` contain no namespace `aws-ia`, `hashicorp` or `aws`)
- Primary sources referenced: the schema and documentation of AWS Provider 6.68.0; the Amazon S3 User Guide ([account regional namespace](https://docs.aws.amazon.com/AmazonS3/latest/userguide/gpbucketnamespaces.html), [SSE-C default](https://docs.aws.amazon.com/AmazonS3/latest/userguide/default-s3-c-encryption-setting-faq.html), [Bucket naming rules](https://docs.aws.amazon.com/AmazonS3/latest/userguide/bucketnamingrules.html), [security best practices](https://docs.aws.amazon.com/AmazonS3/latest/userguide/security-best-practices.html), [Bucket Policy examples](https://docs.aws.amazon.com/AmazonS3/latest/userguide/example-bucket-policies.html), [Bucket Policy examples using condition keys](https://docs.aws.amazon.com/AmazonS3/latest/userguide/amazon-s3-policy-keys.html)); AWS Security Hub [S3.5 and S3.10](https://docs.aws.amazon.com/securityhub/latest/userguide/s3-controls.html); [S3 Lifecycle configuration examples](https://docs.aws.amazon.com/AmazonS3/latest/userguide/lifecycle-configuration-examples.html); the `aws_s3_bucket_lifecycle_configuration` documentation of AWS Provider 6.70.0. For the SSE-KMS and Bucket Key items: the Amazon S3 User Guide ([Using SSE-KMS](https://docs.aws.amazon.com/AmazonS3/latest/userguide/UsingKMSEncryption.html), [Specifying SSE-KMS](https://docs.aws.amazon.com/AmazonS3/latest/userguide/specifying-kms-encryption.html), [Setting default encryption](https://docs.aws.amazon.com/AmazonS3/latest/userguide/bucket-encryption.html), [S3 Bucket Keys](https://docs.aws.amazon.com/AmazonS3/latest/userguide/bucket-key.html)), [PutBucketEncryption](https://docs.aws.amazon.com/AmazonS3/latest/API/API_PutBucketEncryption.html) in the Amazon S3 API Reference, and the `aws_s3_bucket_server_side_encryption_configuration` documentation of AWS Provider 6.70.0

For the write denial item: the IAM User Guide ([NotPrincipal](https://docs.aws.amazon.com/IAM/latest/UserGuide/reference_policies_elements_notprincipal.html), [Condition operators](https://docs.aws.amazon.com/IAM/latest/UserGuide/reference_policies_elements_condition_operators.html), [Global condition context keys](https://docs.aws.amazon.com/IAM/latest/UserGuide/reference_policies_condition-keys.html)), the Amazon S3 User Guide (Requiring server-side encryption in [Using SSE-KMS](https://docs.aws.amazon.com/AmazonS3/latest/userguide/UsingKMSEncryption.html), [Specifying SSE-KMS](https://docs.aws.amazon.com/AmazonS3/latest/userguide/specifying-kms-encryption.html), [Multipart upload overview](https://docs.aws.amazon.com/AmazonS3/latest/userguide/mpuoverview.html)), and the KMS Developer Guide ([AWS KMS keys](https://docs.aws.amazon.com/kms/latest/developerguide/concepts.html))

Adopted findings:

- The account regional namespace (AWS treats it as a security best practice). Other accounts cannot take the same name
- Explicitly block SSE-C with `blocked_encryption_types` (do not rely on the AWS default. ADR-0207 decision 5)
- SSE-KMS with a customer managed key, naming the key by ARN ([default encryption with SSE-KMS](https://docs.aws.amazon.com/AmazonS3/latest/userguide/bucket-encryption.html) recommends an ARN rather than an alias)
- Do not use inline `versioning` / `acl` / `policy` and the like; write them as separate resources (the Provider marks them deprecated)
- Write the TLS requirement as a Deny that rejects requests with `aws:SecureTransport` `false` with `Principal = "*"` (the same shape as the remediation example of Security Hub S3.5 and the HTTPS-only example in the S3 User Guide)
- Write the write exceptions as a Deny with `Principal = "*"` and `ArnNotEquals` on `aws:PrincipalArn`, not with `NotPrincipal` (IAM User Guide "NotPrincipal" does not recommend `NotPrincipal` for new resource-based policies and shows this shape instead)
- For a condition requiring a specific key, write the key ARN in `s3:x-amz-server-side-encryption-aws-kms-key-id` (Requiring server-side encryption in S3 User Guide "Using SSE-KMS"). Negated operators evaluate true for requests without the condition key, so `Null` is added alongside so that requests without the header (multipart part uploads) are not rejected
- Put lifecycle on a Bucket with versioning (Security Hub S3.10). Write expiration of overwritten versions and removal of expired delete markers in one rule (the same shape as Example 7 of the S3 Lifecycle configuration examples). Create the lifecycle resource after the versioning resource (the `depends_on` example in the Provider documentation)

Findings not adopted and reasons:

- Writing the write exceptions with `NotPrincipal`: the IAM User Guide does not recommend it for new resource-based policies (option B of `usecases/state-backend/docs/adr/0104-state-object-write-deny.md`)
- Also rejecting requests without the key ID header (not adding `Null`): it can reject multipart part uploads (option D of the same)

- The global namespace with a hard-to-guess name: the problem that others can re-take a deleted name remains
- MFA delete: only root can enable it, and it cannot be used together with lifecycle ([MFA delete](https://docs.aws.amazon.com/AmazonS3/latest/userguide/MultiFactorAuthenticationDelete.html). Recorded in `usecases/state-backend/docs/adr/0102-no-mfa-delete-or-object-lock.md`)
- Cross-Region replication ("Consider S3 Cross-Region Replication" in security best practices): outside the responsibility of the current consumer `state-backend` (unsupported in `usecases/state-backend/README.md`). Checkov CKV_AWS_144 is suppressed on this judgment. Revisit when a usecase that needs replication uses this module
- `aws_iam_policy_document`: the document cannot be checked under mocks
- S3 Bucket Key ([S3 Bucket Keys](https://docs.aws.amazon.com/AmazonS3/latest/userguide/bucket-key.html)): the documentation describes reductions in cost and in KMS requests and does not make it a recommendation. When enabled, decryption can continue during the bucket-level key's validity period without evaluating the Key Policy, and the encryption context becomes the Bucket ARN (recorded in decision 6 of `usecases/state-backend/docs/adr/0101-sse-kms-with-state-key.md`)
- Requiring a minimum TLS version with `s3:TlsVersion`: AWS announced it would end acceptance of TLS 1.0 / 1.1 at AWS service API endpoints in 2024-02, and no value above 1.2 is uniquely determined by official recommendations
- `depends_on` between the Policy and the Public Access Block: a Deny-only Policy is not public, and no primary source confirms a basis requiring an order
- Adding `aws:PrincipalIsAWSService = "false"` to the Deny, as the condition key example (Example 6) recommends: `aws:SecureTransport` is absent on requests an AWS service makes on your behalf, so without it the Deny can block service principal reads and writes. Adding it narrows the Deny. The current consumer (`state-backend`) has no service principal reads or writes, so the Security Hub S3.5 shape is used. Revisit when a usecase in which a service principal reads or writes uses this module

## Deviations from official recommendations (ADR-0207 decision 11)

Every use case that uses this module inherits the following deviations.

| Target | Reason | Impact on other usecases that use this module | Review condition |
| --- | --- | --- | --- |
| No MFA delete (KICS c5b31ab9) | `usecases/state-backend/docs/adr/0102-no-mfa-delete-or-object-lock.md` | Buckets of this module do not have MFA delete | When that ADR changes. Review the `kics-scan disable` at the top of `main.tf` at the same time |
| No S3 server access logs (Checkov CKV_AWS_18, KICS f861041c) | `usecases/state-backend/docs/adr/0105-no-server-access-logs.md` | Buckets of this module have no per-request records. A usecase that needs them first lands a change adding delivery to this module | When that ADR changes. Review the `kics-scan disable` and `#checkov:skip=CKV_AWS_18` in `main.tf` at the same time |
| No S3 server access logs (SonarCloud S6258) | `usecases/state-backend/docs/adr/0105-no-server-access-logs.md` | Same as above | When that ADR changes. Review S6258 in `sonar-project.properties` at the same time <!-- sonarcloud:line --> |
| No cross-Region replication (Checkov CKV_AWS_144) | Unsupported in `usecases/state-backend/README.md` | Preparation for Regional failure is held by the usecase that uses this module | When a usecase that needs replication uses this module. Review `#checkov:skip=CKV_AWS_144` in `main.tf` at the same time |
