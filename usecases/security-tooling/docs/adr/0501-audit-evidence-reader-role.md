# ADR-0501: Read the evidence vault read-only from a single investigation role in the security account

- Status: Accepted
- Date: 2026-12-11
- Scope: security-tooling
- Related: repository-wide/ADR-0207, repository-wide/ADR-0301, audit-evidence/ADR-0102, audit-evidence/ADR-0201, deployment-identity/ADR-0201, organization-baseline/ADR-0204, security-tooling/ADR-0001

## Context

Access to the audit log vault in the log archive account is limited to writes and to reads from security's investigation role (read only, and recorded) (repository-wide/ADR-0604 (state-split-by-apply-role) decision 1). The Security Tooling account page of AWS SRA says "Security Tooling account access SHOULD default to read-only/audit roles.", and the Log Archive account page says "You MUST define and enforce which principals can access operational log data in the Log Archive account."

For a principal in another account to read an S3 object, both the Bucket side and the principal's account side must allow it (Amazon S3 User Guide "How Amazon S3 authorizes a request for an object operation": "If the requester is an IAM principal, the principal must have permission from the parent AWS account to which it belongs."). The same holds for keys (AWS KMS Developer Guide "Allowing users in other accounts to use a KMS key": "Neither the key policy nor the IAM policy alone is sufficient—you must change both."). The vault does not use S3 Bucket Keys, so the encryption context of decryption through S3 is the object's ARN (audit-evidence's `internal/archive-bucket`).

The ARN of an IAM Identity Center permission set role changes its suffix when the assignment is recreated (IAM Identity Center User Guide "Referencing permission sets in resource policies": "The suffix change in the new name and ARN for the role will cause any policies that reference the original name and ARN to be out-of-date").

The organization trail records only management events, and KMS events are management events (CloudTrail User Guide "Logging management events": "Because AWS KMS events are treated as management events, and there can be a high volume of them,"). Reading an S3 object is a data event, which is not recorded by default (same source, "Logging data events": "By default, trails and event data stores do not log data events.").

## Decision

1. This use case creates one investigation role, `<project>-security-sec-audit-reader`. Its inline policy holds only these three statements: `s3:ListBucket` and `s3:ListBucketVersions` on the vault Bucket, `s3:GetObject` and `s3:GetObjectVersion` under the vault's `AWSLogs/`, and `kms:Decrypt` on the evidence key (with the condition `kms:ViaService` limited to S3 in the key's Region and `kms:EncryptionContext:aws:s3:arn` limited to under the vault's `AWSLogs/`). The Bucket name and key ARN come from the input `archive` (an output of audit-evidence). The decryption statement is a copy of the statement in audit-evidence's evidence key Key Policy that names this role (the proviso in repository-wide/ADR-0301 decision 12). The permissions boundary is the security-tooling boundary (deployment-identity/ADR-0201 decision 15), and no managed policy is attached.
2. The trust uses the security account's root as Principal, and limits `aws:PrincipalArn` with `ArnLike` to the role pattern of the permission set in the input `audit_reader_permission_set_name` (`arn:<partition>:iam::<security-account>:role/aws-reserved/sso.amazonaws.com/<region>/AWSReservedSSO_<name>_*`; if the identity source is us-east-1, there is no region segment). The IAM Identity Center region is treated as the same as the provider's region. The pattern is subject to repository-wide/ADR-0301 decision 11, and its record is as follows.
   - ARN to cover: the role ARN when that permission set is assigned to the security account
   - What the pattern matches beyond the ARN to cover: the ARN, after the assignment is recreated, of the role of the same-named permission set in the security account
   - Reason for not enumerating: the suffix changes when the assignment is recreated, and an exact-match ARN loses its reader on recreation
3. The role's name is a public contract. audit-evidence builds the ARN from the security account's ID and this name, and names it by exact match in the vault's Bucket Policy and the evidence key's Key Policy. Changing it makes the reader match no one. If `audit_reader_permission_set_name` is null, the role is not created.
4. Rely on `kms:Decrypt` in the organization trail (a management event) and on the vault's server access logs for the record of reads. Do not add S3 data events.

## Alternatives considered

### Option A: Name security's permission set by pattern in the vault's Bucket Policy and Key Policy

There is no assume step. However, two log-archive policies would name a pattern of a permission set role in another account, and the record under decision 11 would be needed on the log-archive side. The permission set would also need IAM `kms:Decrypt`, putting an inline cryptographic operation into the closed list of IAM Identity Center permission sets.

### Option B: Have the log-archive permission set read it

Reading happens inside log-archive, so neither the Bucket Policy nor repository-wide/ADR-0301 decision 12 changes. However, it contradicts "reads from the security account's investigation role" in repository-wide/ADR-0604 (state-split-by-apply-role) decision 1, and fixes the evidence readers to the set of people assigned that permission set in log-archive.

### Evaluation

| Criterion | Option A | Option B | Adopted option |
| --- | --- | --- | --- |
| Security | Medium (log-archive names a pattern) | Medium (readers cannot be narrowed separately) | High |
| Testability | Medium | High | High |
| Contract Clarity | Medium | Medium | High |
| Maintainability | Medium | High | Medium |
| Scope Control | Medium | Low (contradicts repository-wide/ADR-0604 decision 1) | High |

See repository-wide/ADR-0101 (architecture-principles) for the definitions of the criteria.

## What is deliberately given up

Reading retention and legal hold (`s3:GetObjectRetention`, `s3:GetObjectLegalHold`). They are not needed to read a version's content. A per-object record of reads through S3 data events.

## Guarantee scope

- Guaranteed: the investigation role's inline policy is exactly the three statements of decision 1, the trust is one statement of the shape in decision 2, and no managed policy or inline policy outside the declaration is attached (Unit Test, `PLAN-SECTOOL-16`). The key in the decryption statement belongs to an account other than the role's (`PLAN-SECTOOL-16`), and matches the declared exclusion shape of `PLAN-IAM-04`
- Not guaranteed: that a human can assume this role (the inline policy of organization-baseline's permission set owns this). That the vault's Bucket Policy and Key Policy name this role (audit-evidence owns this). That it can actually read in AWS

## Verification

- Unit Test: `internal/audit-reader/tests/audit-reader.tftest.hcl` checks the values of the role, the trust, the inline policy and the exclusive list, and `tests/audit_reader.tftest.hcl` checks the name and that nothing is created when `audit_reader_permission_set_name` is null
- Policy Test: `PLAN-SECTOOL-16` (the declaration's shape and existence; the shapes of the role, trust, inline policy and exclusive list; that the decryption key belongs to an account other than the role's; that the `cross_account_key_readers` declaration names this statement), `PLAN-IAM-04` (the declared exclusion shape)
- That it can actually read in AWS is checked by a human through audit-evidence's reader check entry point. No test looks at it

## Consequences

In the security account, a principal that can change which principals may assume this role (the security CI apply role) can change who can read the evidence. If the security account is taken over, the evidence can be read. Rewrites and deletions are denied by the Deny in the vault's Bucket Policy and by Object Lock.

## Conditions for revisiting

- When it is decided to read in the form of a subscriber, such as Security Lake
- When an organization is accepted whose IAM Identity Center region differs from the provider's region
