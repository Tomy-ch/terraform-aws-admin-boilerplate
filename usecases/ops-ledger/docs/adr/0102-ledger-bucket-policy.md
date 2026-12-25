# ADR-0102: The Bucket Policy holds only Deny statements with no principal exception and Allow statements for each env's writers and readers

- Status: Accepted
- Date: 2026-12-15
- Scope: ops-ledger
- Related: repository-wide/ADR-0606 (out-of-band-aws-operations), repository-wide/ADR-0301 (least-privilege-policy), audit-evidence/ADR-0102 (archive-bucket-policy), ops-ledger/ADR-0101 (object-lock-retention)

## Context

The writers of the records are each env's ops-migrate plan and apply roles (repository-wide/ADR-0606 (out-of-band-aws-operations) decision 12), and the break-glass role of the local path (decision 19 of the same). A writer writes only its own env's records, with a conditional write that fails if the key exists (decision 16 of the same). S3 can enforce conditional writes with the Bucket Policy condition key `s3:if-none-match` (Amazon S3 User Guide "Enforce conditional writes"). A write by a principal of another account requires permission from both the Bucket Policy and the principal's IAM policy.

## Decision

Read decisions 1, 2, 4 and 5 for the writers of each Bucket (the input `writers` for the CI record Bucket, and the input `local_writers` for the local-path record Bucket).

1. The Bucket Policy holds the following Deny statements, with no principal exception.
   - Requests that are not TLS
   - `s3:PutObject` without `s3:if-none-match`
   - `s3:PutObject` by a principal that is not a role in the input `writers`
   - Deletion of objects and versions
   - Changes to retention and legal hold, and bypassing governance retention
   - Specifying a legal hold on a write. Specifying, on a write, a retention whose mode differs from the default or whose remaining days differ from the default days (whether a write that omits the header carries the condition key with the default retention's values is not documented officially, so the rejection is by value, not by the presence of the key)
   - SSE-KMS writes that do not name the record key, and writes that are not SSE-KMS (if the header is omitted, the Bucket's default encryption encrypts with the record key. If `aws:kms` is specified and the key is omitted, the object is encrypted with the AWS managed key)
   - Replication writes
2. For each env in the input `writers`, a Deny rejects that env's roles writing outside the key prefix `<env>/`. The limit is a Deny, not an Allow, so that it also applies to roles in the same account.
3. The input `writers` accepts the plan role and the apply role separately for each env (repository-wide/ADR-0606 (out-of-band-aws-operations) decision 12).
   - The plan role is allowed `s3:PutObject` only to its own session's manifest (`<env>/${aws:userid}/manifest.json`). The `aws:userid` of an assumed-role session is `<role ID>:<session name>` (Principal key values in IAM User Guide "IAM policy elements: Variables and tags"), and the session name is the ops-migrate run ID (ops-migrate sets the session name to the run ID, and apply and reconciliation rebuild the key from the manifest's AssumedRoleId and check it; repository-wide/ADR-0606 decision 12). The manifest key becomes `<env>/<plan role ID>:<run ID>/manifest.json`; plan builds and outputs that key, and apply and reconciliation read it by the passed key and version ID. The policy variable goes in the Resource of the Allow, and does not go in the NotResource of a Deny (substitution in NotResource is not documented officially). Writes outside it are rejected by a Deny without variables (outside `<env>/*/manifest.json`). The Allow of the principal's IAM policy uses the same Resource (deployment-identity/ADR-0201 decision 24). A plan role of another account needs both Allows, and a plan role of the same account passes with either Allow, so both are limited to the same Resource.
   - The apply role (the CI apply role) is allowed `s3:PutObject` under `<env>/`. The apply role is also allowed only listing versions (`s3:ListBucketVersions`) and reading with a version ID (`s3:GetObjectVersion`) under its own env's `<env>/`. The reason is that apply, before writing, reads by version ID the attempt records with the same run ID as the approved manifest (repository-wide/ADR-0606 decisions 12 and 14). This decision grants this read to the apply role directly, without going through the input `readers`.
   - For each env in the input `readers`, that env's roles are allowed only listing versions (`s3:ListBucketVersions`) and reading with a version ID (`s3:GetObjectVersion`) under `<env>/`.
   - Do not place one role in both plan and apply, in two envs, or in two or more of `writers`, `readers` and `local_writers`.
4. The only writers are the ops-migrate roles. AWS services and human principals are not allowed to write.
5. `writers` and `readers` accept only exact IAM role ARNs (a path is allowed), and do not accept wildcards, root or users.
6. The control that keeps anything outside the log-archive CI apply role from changing the settings of the Bucket, the key and the delivery (the same form as audit-evidence/ADR-0105 (vault-config-changed-only-by-ci-apply)) is held by ops-ledger/ADR-0105 (ledger-config-changed-only-by-ci-apply).
7. The Bucket Policy of the local-path (repository-wide/ADR-0606 decision 19) record Bucket (ops-ledger/ADR-0001 decisions 1 and 3) has the same form as decisions 1, 2, 4 and 5, and treats each env's break-glass role in the input `local_writers` the same as the apply role of decision 3 (writes under `<env>/`, and listing versions and reading with a version ID). It has no plan writer and no reader. The Principal of the Allows names only the roles of `writers` and `readers` in the CI record Bucket, and only the roles of `local_writers` in the local-path record Bucket.

## Alternatives considered

### Option A: Limit the writers with role tags and policy variables instead of a Deny per env

If the key prefix is built with `${aws:PrincipalTag/...}`, the number of statements does not depend on the number of envs. However, a principal that can change the tags can change the range it can write to. Not adopted.

### Option B: Keep conditional writes only by the writers' promise

A bug in a writer could overwrite an existing key. Reject it by permission. Not adopted.

### Option C: The apply job assumes the reader role separately

One job has only one environment (deployment-identity/ADR-0101 decision 3), and splitting out a read job loses the integrity of the values passed by artifact. Not adopted.

### Option D: Impose the plan role's limit to the run ID with a session policy

A session policy is only something the caller imposes on itself; it cannot be enforced, and it is not visible to the Policy Test. The adopted form limits with `${aws:userid}` in the Allow of the Bucket Policy.

### Evaluation

| Axis | Option A | Option B | Option C | Option D | Adopted |
| --- | --- | --- | --- | --- | --- |
| Security | Medium | Low | Medium (loses the integrity of passed values) | Low (cannot be enforced) | High |
| Testability | Medium | Low | Medium | Low (not visible to the Policy Test) | High |
| Contract Clarity | Medium | Medium | Medium | Medium | High |
| Maintainability | High | High | Medium (more jobs) | High | Medium (statements per env) |
| Scope Control | Medium | Medium | High | High | High |

For the definitions of the axes, see repository-wide/ADR-0101 (architecture-principles).

## What is deliberately given up

- Rewriting and deleting records
- Writers other than ops-migrate

## Guarantee scope

- Guaranteed: the statements of the Bucket Policy have the form and order of decisions 1-3. The write Allow of the plan role names only its own session's manifest key. The apply role has listing and reading of its own env's records. The Bucket Policy of the local-path record Bucket has the form of decision 7 and names only the roles of `local_writers` in its Allows. The Allows of the CI record Bucket do not name the break-glass role
- Not guaranteed: that operations that change the settings of the Bucket and the key are rejected (decision 6). That the writers' IAM policies match the permissions of this Bucket Policy (`deployment-identity`, which holds the writer roles, checks this). That in actual AWS, writes by non-writer principals, writes by the plan writer outside its manifest, replication writes, and requests by writers and readers of another account are rejected or pass as expected. That in actual AWS, requests that are not TLS, puts without `If-None-Match`, a second conditional put to the same key, keys outside the env prefix, encryption other than the record key (AES256, `aws:kms` with the key omitted, the access log key), changes to retention and legal hold, version deletions, and puts that specify a retention shorter or longer than the default or a legal hold are rejected, and a conditional put with the record key passes (the Unit Test and the Policy Test check only the shape of the document). Which statement decided a rejection. That in actual requests, a write to a key containing `:` passes and `${aws:userid}` is substituted in a request by a plan role of another account (to be confirmed at the first start of ops-plan in dev). That recreating the plan role changes the role ID and so changes the form of the manifest key (manifests under the previous key remain, and reads look them up by the passed key and version ID, so nothing breaks). That in actual AWS a write that specifies a retention of a mode different from the default is rejected. That a retention differing from the default by less than one day is rejected (how the remaining days are counted is not documented officially). That a write that explicitly specifies a retention with the same mode and days as the default passes (the record writers do not specify a retention). That a write that specifies a retention expiry carries the remaining-days condition key (if it does not, the rejection of short and long retentions does not take effect. Whether a put-object that specifies a retention is also authorized as `s3:PutObjectRetention` is not documented officially)

## Verification

- Unit Test (`statements` in `internal/ledger-bucket/tests/policy.tftest.hcl`): exact match of the Bucket Policy statements. `lock_on_write_follows_retention` checks that the rejection of retention on writes compares against the input default mode and days
- Policy Test (`PLAN-OPL-04` in `plan.env_ops_ledger`): in the mock plan of the log-archive workload root, the Allow that names plan roles allows only that env's plan role only `s3:PutObject` to `<env>/${aws:userid}/manifest.json`. `PLAN-OPL-00` to `05` are applied the same way to the local-path record Bucket, and only the break-glass role has `s3:PutObject` to `<env>/*` and listing and reading of versions
- Contract Test (`tests/validation.tftest.hcl`): the accepted and rejected forms of `writers` and `readers`

## Consequences

- Adding an env adds 4 Bucket Policy statements (the Deny of the writer range and the write Allow, for the plan and apply writers), plus 2 for listing and reading if a reader or an apply writer exists.
- The Bucket Policy of the local-path record Bucket has, per env, the Deny of the writer range, the write Allow, and the Allow for listing and reading. The length test checks that both Buckets are within the limit.

## Conditions for revisiting

- When the writers' envs increase and the Bucket Policy approaches its length limit
