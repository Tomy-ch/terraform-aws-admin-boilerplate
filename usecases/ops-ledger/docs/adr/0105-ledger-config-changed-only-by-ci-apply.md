# ADR-0105: Do not let anyone outside the log-archive CI apply role change the record Bucket, keys or delivery

- Status: Accepted
- Date: 2026-12-16
- Scope: ops-ledger
- Related: ops-ledger/ADR-0102 (ledger-bucket-policy), ops-ledger/ADR-0201 (ledger-key), audit-evidence/ADR-0105 (vault-config-changed-only-by-ci-apply), organization-baseline/ADR-0101 (organizational-units-and-policies), repository-wide/ADR-0606 (out-of-band-aws-operations)

## Context

The record Bucket Policy rejects deleting and overwriting objects and changing retention. It does not reject rewriting and deleting the Bucket Policy itself, changing the Object Lock default retention, encryption or lifecycle, disabling the key and rewriting the Key Policy, or deleting the delivery of server access logs (ops-ledger/ADR-0102 (ledger-bucket-policy) decision 6). A principal with S3, KMS and CloudWatch Logs administrative permissions in the log-archive account can change these and so move records not yet written outside the protection, or stop record writes. COMPLIANCE retention protects versions already written (ops-ledger/ADR-0101 (object-lock-retention)).

`organization-baseline` holds the attachment targets of SCPs, and the owner of the protected settings decides what to deny (organization-baseline/ADR-0101 (organizational-units-and-policies) decision 5). The evidence vault is in the same log-archive account and has the SCP `protect-log-vault` with the same exception (the log-archive CI apply role) (audit-evidence/ADR-0105 (vault-config-changed-only-by-ci-apply)).

When this use case is called in log-archive, the names of the CI-path record components start with `<project>-log-archive-ops-ledger` (the Bucket, the aliases of the two keys, the access log Log Group, the delivery source and the delivery destination). The names of the local-path record components (the Bucket, the key alias, the delivery source) start with `<project>-log-archive-ops-local`, and the Log Group and the delivery destination are shared with the CI path. The key ARNs are not known until creation. There are no alarms and no roles.

The names of the record components start with `<project>-log-archive-ops-ledger`, and writes to the resource policy of their access log Log Group are denied outside the log-archive CI apply role by `DenyVaultLogResourcePolicyChange`, which is shared with the vault.

## Decision

1. Deny the Actions that change the record components in the same statements of the SCP `protect-log-vault` as the vault. In the Resource and the alias condition of each statement, place the record values alongside the vault values. `<l>` is `<project>-log-archive-ops-ledger`, and `<m>` is the local-path record's `<project>-log-archive-ops-local`.

   | Target | Action | Resource |
   | --- | --- | --- |
   | Bucket | Same as the Bucket row of audit-evidence/ADR-0105 decision 1 | `arn:aws:s3:::<l>-*`, `arn:aws:s3:::<m>-*` |
   | Key | Same as the key row of audit-evidence/ADR-0105 decision 1 | `arn:aws:kms:*:*:key/*` (add `alias/<l>*` and `alias/<m>*` to `kms:ResourceAliases` in the `ForAnyValue:StringLike` condition) |
   | Alias | Same as the alias row of audit-evidence/ADR-0105 decision 1 | `arn:aws:kms:*:*:alias/<l>*`, `arn:aws:kms:*:*:alias/<m>*` |
   | Delivery and Log Group | Same as the delivery and Log Group row of audit-evidence/ADR-0105 decision 1 | `delivery-destination:<l>*`, `delivery-source:<l>*`, `delivery-source:<m>*`, `log-group:<l>*` (each after `arn:aws:logs:*:*:`. The two Buckets share the delivery destination and the Log Group. `delivery:*` and the CloudWatch Logs resource policy statement are shared with the vault) |

   Do not create a new SCP. The exception, the attachment target and the denied Actions are the same as the vault's, and splitting the statements would hold the same list of Actions in two places.
2. The only exception is the log-archive CI apply role, and the account of its ARN is limited to the ID of the log-archive account (a role of the same name in another account of the Security OU is not in the exception). The statements are shared with the vault, so the vault's exception is limited the same way. As with the vault, the Bucket statement limits `aws:AssumedRoot` in `Null` to `true`, which makes the root session of `sts:AssumeRoot` an exception (the recovery path; organization-baseline/ADR-0101 decision 8, audit-evidence/ADR-0105 decision 6).
3. Do not make the break-glass role an exception (organization-baseline/ADR-0101 (organizational-units-and-policies) decision 9, `PLAN-ORG-05`). When the record components break, recovery goes through the CI apply path, as in audit-evidence/ADR-0105 decision 3.
4. Only the log-archive CI apply role creates and changes the record components. A local apply (the break-glass role) is stopped by the existing `DenyVaultLogResourcePolicyChange`. For that reason, the record Bucket is created by the CI promotion apply.
5. A key ARN cannot be built from a name, so limit to the three record keys (the CI record key, the local-path record key, the access log key) with `kms:ResourceAliases`. The same SCP denies creating, re-pointing and deleting aliases, so a principal outside the exception cannot remove an alias from a key to escape the condition (the same as audit-evidence/ADR-0105 decision 4).

## Alternatives considered

### Option A: Create a new SCP `protect-ops-ledger`

The ownership boundary splits along SCP units. However, the list of Actions and the exception would be held twice, alongside the vault's SCP. It also moves one step closer to the limit on the number of SCPs per attachment target.

### Option B: Rely only on the self-defense of the Bucket Policy and the Key Policy

The Bucket Policy cannot reject `s3:PutBucketPolicy` by a principal with administrative permissions on the Bucket (rewriting the Bucket Policy can remove the rejection itself).

### Option C: Also make the break-glass role an exception

Not adopted, for the same reason as Option A of audit-evidence/ADR-0105. The apply-order constraint of decision 4 is solved by ordering, without adding an exception.

### Evaluation

| Axis | Option A | Option B | Option C | Adopted |
| --- | --- | --- | --- | --- |
| Security | High | Low (administrative permissions can remove it) | Medium (more principals can change it) | High |
| Testability | High | Medium | Medium | High (`PLAN-ORG-11`) |
| Contract Clarity | High | Medium | Low (two exception rules) | Medium (the owner of the content is split across two ADRs) |
| Maintainability | Low (the list of Actions held twice) | High | Medium | High |
| Scope Control | Medium | High | Medium | High |

For the definitions of the axes, see repository-wide/ADR-0101 (architecture-principles).

## What is deliberately given up

- Fixing the settings of the record components with break-glass without going through the CI path
- Applying the SCP extension before creating the record components

## Guarantee scope

- Guaranteed: `protect-log-vault` denies the Actions of decision 1 for the Resources and aliases of decision 1, and the only exceptions are the log-archive CI apply role and, in the Bucket statement, the root session (`PLAN-ORG-11`)
- Not guaranteed: operations by principals of the management account. SCPs do not apply to the management account
- Not guaranteed: that, between creating the local-path record components and adding `<m>` to the SCP, principals outside the exception cannot change them. The local path is put into use after the SCP (docs/setup/ops-migrate.md)
- Not guaranteed: key operations by principals outside the exception while a key has no record alias, and until a change of alias reaches the key's authorization (the same nature as the "not guaranteed" of audit-evidence/ADR-0105)
- Not guaranteed: denying the inventory configuration of the record Bucket (`s3:PutInventoryConfiguration`). Inventory only outputs a list of objects to another Bucket, and does not change the records' content, retention or writes
- Not guaranteed: lifting the record Bucket's Bucket Policy and changing settings by the root session of `sts:AssumeRoot`. As with the vault, the Bucket statement makes the root session an exception (the recovery path; organization-baseline/ADR-0101 decision 8)
- Not guaranteed: that the SCP actually denies requests. The record statements are the vault statements with Resources added, and they are not tried in the live environment. `PLAN-ORG-11` and the Unit Test check only that the documents match (the "not guaranteed" of organization-baseline/ADR-0101)

## Verification

- Unit Test: `vault_scp` in `usecases/organization-baseline/internal/organization/tests/organization.tftest.hcl` pins that the record values are in the Resource and the alias condition of the Bucket, key, alias, and delivery and Log Group statements of `protect-log-vault`, and `vault_scp_project` pins that the record values are built from project
- Policy Test (`make tf-policy`): `PLAN-ORG-11` checks that a Deny statement denies the Actions of decision 1 for the record Bucket, alias, Log Group, delivery source and delivery destination (the `ledger-*` kinds) and for the local-path record Bucket, alias and delivery source (`<m>`); that the statement denying the key Actions has the record aliases in its condition; that the only exception is the log-archive CI apply role; and that the project of the record Resources is the same as the project of that role. `PLAN-ORG-05` checks that break-glass is not an exception
- Decisions 2 and 4: `vault_scp` and `vault_scp_project` check that the exception is built with the ID of the log-archive account, and `PLAN-ORG-11` checks that the exception's ARN is a role of that account and that the key statement's conditions are only the two, the exception and the alias.

## Consequences

- A change that adds a component to this use case adds the Actions and Resources that change it to `protect-log-vault`, and revises `PLAN-ORG-11` and `vault_scp` in the same change
- A change to the leading part of the component names (`<project>-<env>-ops-ledger`) also revises the Resource and the alias condition of `protect-log-vault`
- The SCP document gets longer. If it approaches the per-attachment-target SCP document length limit, the conditions for revisiting apply

## Conditions for revisiting

- When the document length of `protect-log-vault` approaches the SCP document length limit (split into Option A)
- When the decision on which SCPs make break-glass an exception (organization-baseline/ADR-0101 decision 9) changes
