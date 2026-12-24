# ADR-0001: Place one record Bucket per path in the log-archive account

- Status: Accepted
- Date: 2026-12-15
- Scope: ops-ledger
- Related: repository-wide/ADR-0606 (out-of-band-aws-operations), audit-evidence/ADR-0001 (log-archive-placement)

## Context

repository-wide/ADR-0606 (out-of-band-aws-operations) decision 16 decided that the ops-migrate records go in a dedicated evidence Bucket in the log-archive account, and that this use case holds that Bucket. The records must be in a place where the principals that perform the recorded operations (each env's CI roles and break-glass) cannot delete them. The log-archive account holds the organization's evidence vault (audit-evidence), and is treated as a place where principals of other accounts cannot change the settings.

## Decision

1. Place one record Bucket per path in the provider region of the log-archive account (the CI path and the local path; repository-wide/ADR-0606 decision 16). Both separate each env's records by the key prefix `<env>/`.
2. The input `env` accepts only `log-archive`.
3. The Bucket name is `<project>-<env>-ops-ledger-<account>-<region>-an`, created in the account regional namespace. The name of the local-path record Bucket is `<project>-<env>-ops-local-<account>-<region>-an`.
4. env/log-archive calls this use case only after the writer roles exist (ADR-0201 (ledger-key) decision 4).

## Alternatives considered

### Option A: Place a Bucket per env (per account)

If the records are in the same account as the recorded principals, that account's break-glass role (`AdministratorAccess`) can rewrite the Bucket Policy and the key and stop later records. COMPLIANCE protects versions already written, but does not protect records not yet written. Not adopted.

### Option B: Place the records in the audit-evidence vault

The vault's only writers are AWS services, and human and CI principals do not write objects (audit-evidence/ADR-0102 (archive-bucket-policy)). This option breaks that invariant. Not adopted.

### Evaluation

| Axis | Option A | Option B | Adopted |
| --- | --- | --- | --- |
| Security | Low (the recorded principals can change the record destination) | Medium (the vault's writer invariant breaks) | High |
| Testability | Medium | Medium | High |
| Contract Clarity | Medium | Low | High |
| Maintainability | Low (as many Buckets as envs) | Medium | High |
| Scope Control | Medium | Low | High |

For the definitions of the axes, see repository-wide/ADR-0101 (architecture-principles).

## What is deliberately given up

- An independent record destination per account
- Recording while the log-archive account is unavailable (the local-path records of repository-wide/ADR-0606 (out-of-band-aws-operations) also go to the local-path record Bucket in log-archive)

## Guarantee scope

- Guaranteed: the input `env` is log-archive, and the Bucket names have the two forms of decision 3
- Not guaranteed: the account the Buckets are actually placed in (the calling root and its credentials decide it). That env/log-archive calls this use case (after the writer roles of decision 4 exist)

## Verification

- Contract Test (`tests/validation.tftest.hcl`): rejects an `env` other than log-archive
- Unit Test (`tests/ledger.tftest.hcl`): the Bucket names
- Unit Test (`internal/ledger-bucket/tests/bucket.tftest.hcl`): the Bucket namespace

## Consequences

- The log-archive account gains 2 Buckets, 3 keys and a Log Group (after the change that calls this use case from the env).

## Conditions for revisiting

- When a requirement arises to place the records in several regions
- When the role of the log-archive account changes
