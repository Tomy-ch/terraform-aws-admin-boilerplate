# ops-ledger runbook

## 1. Overview

Place the ops-migrate record Bucket and key ([`usecases/ops-ledger/README.md`](../../usecases/ops-ledger/README.md)) in the log-archive account, and bring each env's ops-migrate roles to a state where they can read and write records ([ADR-0606](../adr/0606-out-of-band-aws-operations.md) decisions 12 and 16). The log-archive workload root (`env/log-archive`) creates the record Bucket. Each env's identity root (deployment-identity) creates that env's ops-migrate roles ([deployment-identity/ADR-0201](../../usecases/deployment-identity/docs/adr/0201-enumerated-permissions.md) decision 24).

The key's Key Policy names the ops-migrate roles, and the IAM policies of the roles in the envs other than log-archive name the key's full ARN. The apply is therefore split into the following order.

| Stage | What to apply | What becomes ready |
| --- | --- | --- |
| identity stage 1 | The identity roots of the six envs (`ops_ledger_key_lookup = false`) | The three ops-migrate roles. No statement for the key |
| Record Bucket | The log-archive workload root (CI promotion apply) | The record Bucket, key, alias, and access logs. The Key Policy names each env's roles |
| Local-path record Bucket | The log-archive workload root (CI promotion apply) | The record Bucket for the local path (ADR-0606 decision 19) (`<project>-log-archive-ops-local`), key, alias, and access log delivery source. The Key Policy and Bucket Policy name only each env's break-glass role |
| identity stage 2 | The identity roots of admin, security, dev, stg, and prd (`ops_ledger_key_lookup = true`) | Each role's IAM policy names the key's full ARN looked up from the alias. The CI entry registry starts confirming the denial of assume for the three ops kinds |
| First plan | Dispatching ops-plan in dev | Plan writes pass with real requests (3.5) |

The repository's declaration is stage 2 (`ops_ledger_key_lookup` in the identity roots of admin, security, dev, stg, and prd is `true`, and the three ops kinds in the CI entry registry are `DeniedAlways`). When applying to a set of accounts that does not have the record Bucket yet, revert to the stage 1 declaration (`false` and `DeniedAfterStage2`), apply identity stage 1, and return to stage 2 in 3.3. Planning with the stage 2 declaration in an account without the record key fails with the same data source error as 2 of 3.3.

What a human does is the apply of each stage and one confirmation before switching to stage 2. An agent dispatches neither the apply of any stage nor the entry points of this runbook (trip-wire 8 of [AGENTS.md](../../AGENTS.md)).

| Performed by | Responsibility |
| --- | --- |
| The owner | The apply of each stage (CI promotion apply) |
| A person who holds a read profile for log-archive | The confirmation before switching to stage 2 |
| The repository administrator | The Pull Request that switches to stage 2 |

Prerequisites:

- The identity roots of the six envs (admin, security, log-archive, dev, stg, prd) must be applied in a form that has the ops-migrate roles (stage 1). The GitHub environments (`<env>-ops-plan`, `-ops-apply`, `-ops-verify`) are created by `make setup-environments-apply` before the roles
- The local terminal must have a profile for the log-archive account with the IAM Identity Center `<project>-read-only` permission set (the same profile as the prerequisites of [`audit-evidence.md`](audit-evidence.md))
- The make entry points of this runbook are read-only. They read the region from the provider region of the log-archive workload root

## 2. State after setup

- The log-archive account has the record Bucket (`<project>-log-archive-ops-ledger-<account-id>-<region>-an`), and its Object Lock default retention is COMPLIANCE for the number of days in `retention_days` of `module "ops_ledger"` in `env/log-archive/main.tf`
- The record key alias (`alias/<project>-log-archive-ops-ledger`) points to an Enabled key, and its Key Policy allows only `kms:DescribeKey` targeting that alias to the account roots of the envs other than log-archive among the record writer and reader envs (local `ops_envs` in `env/log-archive/main.tf`)
- The identity roots of admin, security, dev, stg, and prd are applied with `ops_ledger_key_lookup = true`, and the ops-migrate roles' IAM policies name the record key's full ARN
- `protect-log-vault` denies changes to the record Bucket, key, alias, and delivery outside the CI apply role of the log-archive account (the management account's identity root applies it; independent of the stage)
- The log-archive account has the local-path record Bucket (`<project>-log-archive-ops-local-<account-id>-<region>-an`) and key (alias `alias/<project>-log-archive-ops-local`), and `protect-log-vault` also denies changes to that Bucket, key, alias, and delivery source

## 3. Procedure

### 3.1 Create the record Bucket in the log-archive workload root

1. Confirm that the stage 1 identity root apply has finished in all six envs, and that each account has the roles `<project>-<env>-ci-ops-plan`, `-ci-ops-apply`, and `-ci-ops-verify`. If any is missing, the next apply fails to write the Key Policy or Bucket Policy because a named principal does not exist. In that case, apply the missing identity root, then rerun the next apply
2. Apply the log-archive workload root with the CI promotion apply. The CI apply role is an exception to `protect-log-vault`

Note: a local apply (break-glass role) cannot create the records. The existing `DenyVaultLogResourcePolicyChange` of `protect-log-vault` denies writing the resource policy of the access log Log Group.

### 3.2 Before switching to stage 2, confirm the record key and Bucket

1. The following entry point prints every item as `✅` or `❌`. If even one is NG, it ends NG

   ```sh
   make setup-ops-ledger-stage2-check PROFILE=<log-archive の read-only の profile>
   ```

   - The record key alias points to an Enabled key in this account. If the alias does not exist, it reports NG without reading the Key Policy
   - The `CrossAccountDescribeKey` statement of the key's Key Policy Allows only `kms:DescribeKey` targeting the alias to exactly the set of account roots of the envs other than log-archive in local `ops_envs` of `env/log-archive/main.tf` (from which the `writers` and `readers` of `module "ops_ledger"` are built). Accounts are looked up from the management account and the list of account IDs the management account shares with the organization. An env in the list but not in `ops_envs` (such as an account before closing) is not named
   - The record Bucket's Object Lock is enabled, and its default retention is COMPLIANCE for the number of days in `retention_days` of `module "ops_ledger"`

   The entry point first confirms that the credentials' account is log-archive in the shared list of account IDs. If not, it stops without printing items. The output is only the items and the number of env accounts; it does not print account IDs.

2. If the heading line (`# log-archive の ops-ledger（identity root の段2 の前の確認）`) and the item lines do not appear, and the entry point ends after printing only one diagnostic line starting with `❌`, nothing has been confirmed. If `module "ops_ledger"` does not exist, if `project`, `retention_days`, or local `ops_envs` is not a literal, or if `writers` and `readers` are not built from local `ops_envs`, it stops with a declaration-shape error. If an env in `ops_envs` is not in the shared list of account IDs, it stops with a prerequisite error. If aws failed, check the credential expiry and the read permissions (`kms:DescribeKey`, `kms:GetKeyPolicy`, `s3:GetBucketObjectLockConfiguration`, `ssm:GetParameter`, `organizations:DescribeOrganization`), then redo 1

3. If NG, do not switch to stage 2. If the alias or retention line is NG, the apply of 3.1 has not finished. If the Key Policy line is NG, the writer and reader envs in `env/log-archive/main.tf` disagree with the shared list of account IDs. Determine which is correct, and redo 1 after the corrected apply

### 3.3 Switch to stage 2

1. When starting from the stage 1 declaration, return the following two to stage 2 in one Pull Request (this repository's declaration is already stage 2)
   - Set `local.ops_ledger_key_lookup` to `true` in the identity roots of admin, security, dev, stg, and prd (`env/<env>/identity/main.tf`). The log-archive identity root does not have this local (the key's Key Policy names the log-archive roles)
   - Change `AssumeDeniedFrom` of the three ops kinds (`opsplan`, `opsapply`, `opsverify`) in the CI entry registry (`scripts/lib/cientry/cientry.go`) from `DeniedAfterStage2` to `DeniedAlways`. `TestCheckOpsStage` checks that the roots' stage matches the registry, so a Pull Request that changes only one fails go test
2. After the stage 2 declaration is merged, apply the identity roots of admin, security, dev, stg, and prd through CI promotion
   - The plan fails with a data source error if the alias does not exist or `kms:DescribeKey` is denied. If the returned key is not an Enabled key in the log-archive account, it fails at a postcondition. In either case, redo 3.2

### 3.4 Scope of protection

The part of `protect-log-vault` that protects the records ([ops-ledger/ADR-0105](../../usecases/ops-ledger/docs/adr/0105-ledger-config-changed-only-by-ci-apply.md)) does not deny the following.

- Removing the record Bucket's Bucket Policy and changing its settings by a root session of `sts:AssumeRoot`. The Bucket statement exempts root sessions, as for the vault (the recovery path; organization-baseline/ADR-0101 decision 8)
- Operations by principals of the management account (SCPs do not apply to the management account)

### 3.5 What is not confirmed

Writes by the plan role (`<project>-<env>-ci-ops-plan`) leave two properties that cannot be confirmed with an entry point the owner can run.

- `s3:PutObject` to a key containing `:` (`<env>/<plan-role-id>:<run-id>/manifest.json`) passes
- In a request from the plan role of another account, `${aws:userid}` in the Resource of the Bucket Policy is replaced with that session's value

The only plan writers to the record Bucket are each env's ci-ops-plan role. That role trusts only GitHub OIDC, and only jobs in the `<env>-ops-plan` environment can assume it. The break-glass role and the read-only profile are not writers, so `DenyObjectWriteByNonWriter` in the Bucket Policy denies their writes. Therefore a single entry point run by a human cannot confirm these two with real requests.

The two are confirmed by the first ops-plan dispatch in dev after stage 2 (3.4 of [`ops-migrate.md`](ops-migrate.md)). Until then, do not add ops-migrate workflows for envs other than dev (only the dev workflow exists).

## 4. Troubleshooting

| Symptom | Action |
| --- | --- |
| The apply of 3.1 fails writing the Key Policy or Bucket Policy with an invalid policy principal | One of the named ops-migrate roles does not exist. Confirm that the identity roots of the six envs are applied at stage 1, apply the missing root, then redo 3.1 |
| Applying 3.1 with a local apply fails with AccessDenied | `protect-log-vault` does not exempt the break-glass role. Create the record Bucket with the log-archive CI promotion apply |
| The plan of 3.3 fails with AccessDenied or NotFound for `kms:DescribeKey` | Redo 3.2. If 3.2 passes, confirm that the `DescribeOpsLedgerKey` statement of that env's identity root plan role and apply-identity role was put in by the stage 1 apply |
| The stage 2 plan of the management account's identity root fails with `ParameterNotFound` for the `/<project>/organization-baseline/account-ids` parameter | At stage 2, this root reads the ID of the log-archive account, used to build the ARN of the record key alias, from the account ID list parameter that this root creates. Without the parameter, the plans of the admin workload root and of the member accounts' identity roots and workload roots also fail reading the same parameter. Re-place the parameter with 3.19 of the [organization-baseline runbook](organization-baseline.md), and align it with the declaration through the promotion apply |
| The stage 2 plan of the management account's identity root fails at the precondition of the ops roles' inline policy (`ops_ledger_key_arn は、…`) | log-archive in the account ID list parameter differs from log-archive in the organization-baseline output. The parameter holds the value of the previous apply, so as described at the top, revert the repository's declaration to stage 1 (change `ops_ledger_key_lookup` of all identity roots and the registry in one Pull Request; reverting only admin makes `TestCheckOpsStage` fail), apply the admin identity root to rewrite the parameter, then return to stage 2 in 3.3 |
