# ADR-0201: This use case owns the evidence key, and lets the trail, Config and GuardDuty of accounts other than the key's account encrypt with it in a typed way

- Status: Accepted
- Date: 2026-11-19
- Scope: audit-evidence
- Related: repository-wide/ADR-0301, repository-wide/ADR-0402, audit-evidence/ADR-0102, audit-evidence/ADR-0106

## Context

The management account owns the organization trail, Config runs in each account, and the detector of the delegated administrator account exports GuardDuty findings. All of them encrypt evidence with a key in the log-archive account (Security Hub CloudTrail.2 and S3.17, AWS SRA "All security log S3 buckets SHOULD use SSE-KMS with customer managed keys", [AWS SRA best practices checklist](https://docs.aws.amazon.com/prescriptive-guidance/latest/security-reference-architecture/checklist.html) "GuardDuty findings MUST be exported to a central S3 bucket in the Log Archive account for retention and encrypted with a customer managed KMS key."). If the recorded side holds the key, it can stop the key and make the records unreadable.

The CloudTrail key statement limits `kms:GenerateDataKey*` with `aws:SourceArn` and `kms:EncryptionContext:aws:cloudtrail:arn`, and limits `kms:DescribeKey` with `aws:SourceArn`. For an organization trail, `aws:SourceAccount` points to the management account and does not limit the trail (CloudTrail User Guide "Configure AWS KMS key policies for CloudTrail"). The Config key statement limits with `aws:SourceAccount` (AWS Config Developer Guide "Permissions for the KMS Key"). The GuardDuty key statement limits `kms:GenerateDataKey` with `aws:SourceAccount` and an `aws:SourceArn` of the detector ARN. The key and the Bucket are placed in the same region, and findings from any region can be exported with the same key and Bucket (GuardDuty User Guide "Exporting generated findings to Amazon S3").

`PLAN-KMS-05` of `conftest/plan` rejects a service principal request source that points outside the key's account. repository-wide/ADR-0301 (least-privilege-policy) decision 18 allows cross-account permissions when they are designed as an explicit use case and their conditions are received through a typed contract. Decision 3 applies this to this use case.

CloudWatch Logs recommends a separate key per Log Group (CloudWatch Logs User Guide "Encrypt log data using AWS KMS").

The AWS KMS API Reference for DescribeKey says "To specify a KMS key in a different AWS account, you must use the key ARN or alias ARN."

## Decision

1. This use case owns the evidence key with `modules/kms`. The CloudTrail, Config and GuardDuty statements of the Key Policy are built by `users.services.cloudtrail` (the trail ARN), `users.services.config` (account IDs) and `users.services.guardduty` (detector ARNs) of `modules/kms`. The statement for the Config replication role (audit-evidence/ADR-0106 decision 4) is built by `users.roles` with `via = "s3-replication"`, which limits `kms:ViaService` to S3. Decryption with `kms:Decrypt` limits the encryption context `kms:EncryptionContext:aws:s3:arn` to under `AWSLogs/` of the landing Bucket, and encryption with `kms:Encrypt` and `kms:GenerateDataKey` limits it to under `AWSLogs/<Config account>/Config/` of the vault. The set of Actions follows Amazon S3 User Guide "Troubleshooting replication". The statement for the GuardDuty replication role is also built with `users.roles` and `via = "s3-replication"`. `kms:Encrypt` and `kms:GenerateDataKey` to the vault are limited to when the encryption context `kms:EncryptionContext:aws:s3:arn` matches a vault object ARN under `AWSLogs/<account>/GuardDuty/` of one of the accounts in `writers.guardduty.finding_account_ids` (audit-evidence/ADR-0106 decisions 3 and 4).
2. The CloudTrail encryption context condition is an exact match of the trail ARN. It is narrower than the example in the CloudTrail documentation (an account-level wildcard).
3. Declare, in `kms_key_policy.cross_account_sources` of `conftest/plan/decl.json`, the address of the Key Policy that accepts request sources from accounts other than the key's account, and the services it accepts. `PLAN-KMS-05` accepts fixed values (repository-wide/ADR-0402 decision 20), either an account ID or a same-partition ARN with an account field, only in statements of the declared Key Policy whose principals are only the declared services.
4. Encrypt the access log Log Group with a key separate from the evidence key.
5. In the Key Policy of the evidence key, place a statement that allows only `kms:DescribeKey` to the root ARNs of each account in `writers.config_source_accounts` and of the account that creates the organization trail (`writers.cloudtrail_organization_trail.creator_account_id`), with the condition `kms:RequestAlias` limited by `StringEquals` to the key's alias name (`alias/<project>-<env>-audit`). The key's own account is excluded. This is because the root of a Config source account looks up the key ARN passed to the delivery channel's `s3_kms_key_arn`, and the root of the account that creates the trail looks up the key ARN passed to the trail's `kms_key_id`, from the fixed alias ARN (`arn:<partition>:kms:<region>:<log-archive account>:alias/<project>-<env>-audit`). DescribeKey only returns key metadata, and includes no cryptographic operations or grants (outside the scope of repository-wide/ADR-0301 decision 12). Which principals in the other account it is allowed to is decided by that account's IAM. The statement is built by the input `describe_key_accounts` of `modules/kms`. Declare this Key Policy's address in `kms_key_policy.cross_account_describers` of `conftest/plan/decl.json`. `PLAN-KMS-*` excludes from the count of delegations to accounts the roots of statements in the declared Key Policy whose Principal is only roots of other accounts and that allow only `kms:DescribeKey` with only the `kms:RequestAlias` condition. A statement not of that shape fails at `PLAN-KMS-13`. The alias name is part of the public contract, and changing it makes the roots of the Config source accounts and of the account that creates the organization trail unable to look up the key. The key's own account is held by the AccountKeyAdministration root delegation, so it is excluded from this statement.

6. In the Key Policy of the evidence key, place a statement that allows only `kms:Decrypt` to the investigation role (`<project>-security-sec-audit-reader`; security-tooling/ADR-0501) in the account of the input `audit_reader_account_id`, with the condition `kms:ViaService` limited to S3 and `kms:EncryptionContext:aws:s3:arn` limited to under `AWSLogs/` of the vault. The statement is built by `users.cross_account_s3_readers` of `modules/kms`. That role's IAM policy holds the same Action and conditions (the proviso of repository-wide/ADR-0301 decision 12). Declare this Key Policy's address in `kms_key_policy.cross_account_readers` of `conftest/plan/decl.json`. `PLAN-KMS-03` accepts principals of accounts outside the delegation only in statements of the declared Key Policy shaped to allow only `kms:Decrypt` via S3 to one role in another account. `PLAN-KMS-12` accepts, in the encryption context of that statement, a pattern of a non-empty prefix of the vault.

## Alternatives considered

### Option A: Use SSE-S3

It needs neither key statements nor Policy exceptions, but it falls outside CloudTrail.2, S3.17 and SRA, and readers cannot be narrowed by key permissions.

### Option B: Relax `PLAN-KMS-05` for all keys

Even undeclared keys could open cryptographic operations to services in other accounts.

### Option C: Place the key in `internal/`

The README of `modules/kms` plans the CloudTrail statement for this use case and for the consumers of account-baseline. The key declaration would be in two places.

### Evaluation

| Axis | Option A | Option B | Option C | Adopted |
| --- | --- | --- | --- | --- |
| Security | Low | Low | High | High |
| Testability | High | High | Medium | High |
| Contract Clarity | High | Low | Medium | High |
| Maintainability | High | Medium | Low | Medium |
| Scope Control | Medium | Low | Medium | High |

For the definitions of the axes, see repository-wide/ADR-0101 (architecture-principles).

## What is deliberately given up

Limiting, by Policy, which outside accounts may be accepted. The accepted accounts are input values, and `PLAN-KMS-05` looks only at the shape of the values.

## Guarantee scope

- Guaranteed: the CloudTrail, Config and GuardDuty statements of the evidence key's Key Policy have only the input trail, accounts and detectors as request sources. Cryptographic operations by principals of accounts other than the key's account are limited to `kms:Decrypt` via S3 by one investigation role in the declared Key Policy, and that role matches the role to which the vault's Bucket Policy allows reads (`PLAN-KMS-03`, `PLAN-KMS-12`, `PLAN-AUDIT-05`). Undeclared Key Policies, and statements that list undeclared services, do not accept accounts other than the key's account. The trail and GuardDuty detectors named by the Bucket Policy and the Key Policy match. The accounts allowed DescribeKey match the union of `config_source_accounts` and `cloudtrail_organization_trail.creator_account_id`, minus the key's account (Unit Test). They include every Config account other than the key's account, plus at most one other account outside the key's account (`PLAN-AUDIT-05`)
- Not guaranteed: that organization trail delivery passes with the exact-match encryption context. Preventing deletion and disabling of the key (the organization SCP holds this)

## Verification

- Unit Test: `cloudtrail_service`, `config_service` and `guardduty_service` in `modules/kms/tests/policy.tftest.hcl` confirm an exact match of the documents, and `validation.tftest.hcl` confirms the shape of the values
- Policy Test: `test_pass_declared_cross_account_sources`, `test_violation_cross_account_sources_not_declared`, `test_violation_declared_cross_account_sources_not_typed` and `test_violation_declared_cross_account_mixed_principal` of `PLAN-KMS-05`; `PLAN-AUDIT-05` (the match of the trail, the Config accounts and the GuardDuty detectors; the accounts allowed DescribeKey include every Config account other than the key's account, plus at most one other account outside the key's account)
- Policy Test: `PLAN-KMS-03` (the `cross_account_readers` declaration and the shape of the reader statement), `PLAN-KMS-12` (the object prefix of the reader statement)
- Policy Test: `PLAN-KMS-13` (the shape of the DescribeKey statement for outside accounts in the declared Key Policy), `PLAN-AUDIT-05` (the match of the trail, the Config accounts and the GuardDuty detectors; the accounts allowed DescribeKey include every Config account other than the key's account, plus at most one other account outside the key's account)
- That delivery passes is confirmed in the live environment. No test checks it

## Consequences

The exception principal of SCP `protect-log-vault` (audit-evidence/ADR-0105), and any principal with key management permissions before the key has its alias, can stop the key and make the evidence unreadable.

## Conditions for revisiting

- When delivery fails with the exact-match encryption context (go back to the shape of the documentation example, and revisit the value shape of `PLAN-KMS-05`)
- When Config sources come to accept the key ARN by alias (remove the statement of decision 5)
- When a second use case appears that shares the declaration style of decision 3 (revisit promotion to root; repository-wide/ADR-0001 (adr-process-and-placement) decision 20)
