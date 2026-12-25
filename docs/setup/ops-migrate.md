# ops-migrate runbook

## 1. Overview

Make AWS writes outside the Terraform declarations ([ADR-0606](../adr/0606-out-of-band-aws-operations.md)) startable through the CI path (`ops-migrate-<env>.yaml`), and in dev run a real request from the first plan through verification. The workflow's shape and the handling of re-runs are owned by "ops-migrate jobs" in [`.github/workflows/README.md`](../../.github/workflows/README.md#ops-migrate-jobs).

There is one workflow for each of the six envs: dev, admin, security, log-archive, stg, and prd. In dev, the merge into the deploy branch `develop` is the approval, and dev has no environment approval and no `approve` rows (ADR-0606 decision 12). The other five envs receive the apply approval and the re-confirmation of `approve` rows (3.7).

| Performed by | Responsibility |
| --- | --- |
| Owner | Apply and reconcile environments, place secrets, start workflows, and approve in envs that have approvers |
| A person with the log-archive read-only profile | Start the entry point that reads the ledger Bucket and key values and places them in secrets |
| A person with the management account profile | Place `AWS_ACCOUNT_ID` in the ops environments |

Agents start neither the entry points of this runbook nor the workflows (Trip-wire 8 in [AGENTS.md](../../AGENTS.md)).

Prerequisites:

- [`ops-ledger.md`](ops-ledger.md) is done through 3.3 (stage 2). The ledger Bucket and key exist in log-archive, and the IAM policy of each env's ops-migrate role names the key's full ARN
- The local `gh` is authenticated as an administrator of the target repository (it writes environments and secrets)
- The local terminal has the `<project>-read-only` profile of the log-archive account and the management account profile

## 2. State after setup

- The GitHub environments `<env>-ops-plan`, `-ops-apply`, and `-ops-verify` exist in all six envs, and `-ops-approve` exists in the five envs other than dev. In the envs other than dev, the approver of `-ops-apply` and `-ops-approve` is the single repository owner, and `dev-ops-apply` has no approver. `make repo-settings-drift` reports zero drift outside the exception of ADR-0603 decision 7 (the approver count requirement)
- The ops environments of all six envs have the secrets `AWS_ACCOUNT_ID` and `OPS_LEDGER_BUCKET` (plan, apply, verification) and `OPS_LEDGER_KEY_ARN` (verification). `-ops-approve` holds no secrets
- In dev, plan, apply, and verify of the acceptance migration file have passed, and the properties in 3.4 have been confirmed
- In each env with approvers, the acceptance of that env's first start (3.8) has passed. stg comes before prd

## 3. Procedure

### 3.1 Apply and reconcile the environments

Do this before merging the change that adds approval environments and approvers, in a working tree that has checked out that change's head. If you do it after the merge, the workflow exists first, and an environment without approvers can be used. Do 3.2 in the same working tree.

Until the merge, do not run `make setup-environments-apply` from any other checkout (a version that does not declare approvers). An environment whose declaration has no approvers is overwritten with an empty approver list.

1. Apply the environments

   ```sh
   make setup-environments-apply
   ```

   The approver symbol `repository-owner` is resolved to the repository owner's ID. If the owner is not a personal account, the run stops.

2. Reconcile. Confirm there is zero drift outside "ADR-0603 決定7 の例外（承認者数の要件）に当たるずれ" in the output, and no rows for the ops environments at all. Otherwise, do not merge

   ```sh
   make repo-settings-drift
   ```

   In a repository that lowers only the actual required approval count ("Lowering only the actual required approval count" in [`.github/settings/README.md`](../../.github/settings/README.md)), the exception also counts as drift and the run ends in failure, so judge by the drift outside the exception, not by the exit code.

A change that moves an env to the form where the merge into the deploy branch is the approval (removing the `<env>-ops-apply` approver and `<env>-ops-approve` from the declaration) goes in the reverse order.

1. Finish verification (verify) of that env's in-progress migrations first. Verification stops if the digest of the control file in the manifest differs from the digest of `ops/control.json` in the checkout. Merge the cleanup change that removes the rules for the migration after verification
2. Merge that change and promote it to that env's deploy branch. Make sure the workflow without the approve job is on the deploy branch first. If you delete the environment first, the previous workflow can reference it
3. After 2, remove the `<env>-ops-apply` approver with `make setup-environments-apply`
4. `make setup-environments-apply` does not delete environments removed from the declaration. Delete `<env>-ops-approve` from Environments in the repository settings
5. With `make repo-settings-drift`, using the same judgment as in step 2 above, confirm zero drift outside the exception and no rows for the ops environments at all

When crossing a version that changes the record format, the previous version's binary cannot read the new version's approval records (it rejects unknown fields). Start verification with a binary of the same version as apply or later, from the same `ops/control.json` tree as that migration's plan.

### 3.2 Place the secrets

1. Place the env's account ID in the env's ops environments. For each env, run the following with `<env>` replaced by dev, admin, security, log-archive, stg, or prd. The admin environment receives the ID of the credentials organization's management account

   ```sh
   make setup-organization-baseline-member-env-secrets PROFILE=<管理アカウントの profile> ENVIRONMENTS=<env>-ops-plan,<env>-ops-apply,<env>-ops-verify REPO=<owner>/<リポジトリ>
   ```

2. Place the ledger Bucket name and the key ARN. With log-archive credentials, the entry point reads the Bucket name from the naming rule and the key ARN from the Enabled key the alias points to, and passes the values to `gh secret set` on standard input without putting them in output or arguments. The Bucket goes in all three environments; the key ARN goes only in the verification environment

   ```sh
   make setup-ops-ledger-env-secrets PROFILE=<log-archive の read-only の profile> ENVIRONMENTS=<env>-ops-plan,<env>-ops-apply,<env>-ops-verify REPO=<owner>/<リポジトリ>
   ```

   Existing secrets are not written. To place them again, add `REPLACE=1`. If the alias does not exist, the key is not Enabled, or the key does not belong to the credentials' account, it stops without writing anything.

### 3.3 Merge and promote

1. Merge the change and promote it to the env's deploy branch
2. The env's ops environments allow only that env's deploy branch. Start from that branch

### 3.4 Run dev from the first plan through verification

The acceptance migration file (JSON under `ops/`, excluding the control file `ops/control.json`) must satisfy the following.

- It has at least one write row. The owner decides its contents and the corresponding dev-only `allow` rule in `ops/control.json`. A migration file does not accept zero rows, and rows are limited to write operations, so acceptance cannot pass with reads alone. The dev plan stops at a row that matches an `approve` rule. To pass in dev an operation that matches an `approve` not limited by env, split it into two rules: `allow` limited to dev and `approve` limited to the envs with approvers (`ops-migrate check` rejects an `allow` and an `approve` whose envs overlap)
- Row operations are limited to those in ops-migrate's table of typed operations (`scripts/aws/ops-migrate/op.go`)
- The permission for that write (the Action and target in the inline policy of dev's ops-apply role) does not exist at this stage. As in [deployment-identity/ADR-0201](../../usecases/deployment-identity/docs/adr/0201-enumerated-permissions.md) decision 24, the change that adds the migration file also adds the permission. The acceptance Pull Request carries the migration file, the `ops/control.json` rules, and that permission together

Example (uses only types in the table; this repository's form of acceptance):

1. The owner first creates, outside ops-migrate (with the break-glass role or similar), a disposable SNS Topic `<project>-dev-ops-accept` in dev's home region. Its name must not overlap any name Terraform owns. It must not prefix-match any use case's name prefix (for example `<project>-dev-ops-notification`) in either direction. The delete permission is limited to the Topic's full ARN, so the permission does not widen, but this prevents deleting a Terraform resource through a mistaken name. No date is attached so that, when apply or verify fails and the Topic is recreated, no Pull Request changing the permission and the rules is needed
2. The acceptance migration file (`ops/0001-ops-accept-delete-topic.json`) has one row: `sns delete-topic --topic-arn arn:aws:sns:<region>:${account_id}:<project>-dev-ops-accept`. The plan replaces `${account_id}` with the account of the plan session, so no account ID is written in the repository
3. The acceptance Pull Request adds the following together
   - The Topic's name in `ops_topic_deletions`, an input of deployment-identity in dev's identity root. dev's ops-apply role receives `sns:DeleteTopic` on that Topic's full ARN
   - The `allow` rule in `ops/control.json` that matches that row (`phase` is `apply`, `env` is `dev`, `expires` is the acceptance window)
   - A rule that allows `sns get-topic-attributes` on the same Topic with `phase` `apply`. apply re-reads its preconditions right before the write, and that read is checked in the `apply` phase. A rule without `phase` applies only to `plan`

If apply or verify fails and the Topic remains, the owner either deletes it with the break-glass role, or recreates it with the same name and starts again with the same migration file. The owner decides which.

After acceptance, remove the delete permission with a Pull Request that empties `ops_topic_deletions` again and removes the two acceptance rules from `ops/control.json`. Once a rule passes `expires`, `make ops-migrate-check` fails, so remove them before then.

1. Start plan

   ```sh
   gh workflow run ops-migrate-dev.yaml --ref develop -f mode=plan -f migration=ops/<移行のファイル> -f regions=<region>[,<region>...]
   ```

   Note the `manifest_key=`, `manifest_digest=`, `manifest_version_id=`, and `execution_id=` lines in the job log. In dev, `approve_line_digests=` is empty.

2. Start apply. dev does not wait for environment approval. apply checks its own run title and the OIDC token's `environment`, `ref`, `sha`, and `actor`, and records them

   ```sh
   gh workflow run ops-migrate-dev.yaml --ref develop -f mode=apply -f execution_id=<execution_id> -f manifest_key=<manifest_key> -f digest=<manifest_digest> -f version_id=<manifest_version_id>
   ```

   A re-run of the apply run is refused. If it stops midway, start a new run with the same inputs.

3. At least 15 minutes after apply ends, start verification. If it fails while waiting for verification, start it again with the same inputs

   ```sh
   gh workflow run ops-migrate-dev.yaml --ref <同じブランチ> -f mode=verify -f execution_id=<execution_id> -f manifest_key=<manifest_key>
   ```

4. With this run, confirm the following four properties. If any does not hold, do not start in other envs

   - plan could write to a manifest key containing `:` (`<env>/<plan-role-id>:<execution-id>/manifest.json`) (3.5 of [`ops-ledger.md`](ops-ledger.md))
   - On a request from another account's plan role, `${aws:userid}` in the ledger Bucket's Bucket Policy was replaced with that session's value (same as above)
   - The verification result leaves no KMS events of the ledger key as findings. Events that S3 called have `userIdentity.invokedBy` of `s3.amazonaws.com`, and carry the key ARN and encryption context
   - apply passed with the same binary digest as plan (if the digest differs, apply stops with a verification error)

### 3.5 The local path (break-glass role)

The owner performs from the local machine only work that matches the triggers of ADR-0606 decision 19. Records go in the local-path ledger Bucket and key, separate from the CI path (ADR-0606 decision 16). There are three triggers: work where a request from a CI-purpose role is denied by an SCP (`scp-denied`), work while no CI role of that account can be assumed (`ci-unreachable`), and the dev adoption test (`adoption-test`, dev only). Agents do not start this entry point (decision 20).

- The entry points are `make ops-migrate-local-plan`, `ops-migrate-local-apply`, and `ops-migrate-local-verify`, started on the host. Each one, with the break-glass IAM user's profile (`PROFILE`), assumes `role/break-glass/tabp-break-glass` of that env's account via `sts assume-role` (the session name is the execution ID), writes the credentials to a 0600 file in `tmp/ops-local/<execution-id>/`, and then starts `scripts/aws/ops-migrate` with `-local`. Credentials are obtained again for each stage and attempt
- At the start of each stage, ops-migrate sends `sts get-caller-identity` once with those credentials and confirms the principal is the execution ID's session of that env's break-glass role. Verification excludes exactly one such request per session
- If standard input is not a terminal, neither plan nor apply writes. Confirmation details and typing prompts go to standard error. apply displays the trigger, the basis, and each row's argv, and requires typing the first 12 characters of the manifest digest and the project name. Right before an `approve` row, it also displays that row's argv and digest and requires typing
- Before first use, confirm that the local-path ledger Bucket and key have been applied in this order: log-archive's identity root (the apply role's permissions), log-archive's workload root (creating the Bucket and key), and the management account's identity root (adding `<project>-log-archive-ops-local` to the SCP `protect-log-vault`). Also confirm the SCP, key alias, Bucket Policy, and Key Policy by reading them (this closes the unprotected period before the SCP in ops-ledger/ADR-0105)
- Assuming the break-glass role is notified (ADR-0301 decision 19). Before starting, decide the time when the notification will arrive
- Values: `ENV`, `ACCOUNT` (that env's account ID), `EXECUTION_ID` (lowercase letters, digits, hyphens), `LEDGER_BUCKET` and `LEDGER_KEY_ARN` (the local-path ledger Bucket `<project>-log-archive-ops-local-<account-id>-<region>-an` and its key ARN; not the CI ledger Bucket and key; take them as a pair from `local_bucket_name` and `local_kms_key_arn` of the output `ops_ledger` of log-archive's workload root), `REGION`, `REGIONS` (the regions whose CloudTrail verification queries), `REPO`, `MIGRATION`, `TRIGGER`, `TRIGGER_BASIS` (the basis of the trigger: the CloudTrail event ID of the SCP denial, the record that the CI role cannot be assumed, or the record of creating the adoption test's disposable resources)

1. Plan. Note `manifest_key`, `digest`, and `version_id` in the output

   ```sh
   make ops-migrate-local-plan PROFILE=<break-glass の user の profile> ENV=<env> ACCOUNT=<ID> EXECUTION_ID=<実行 ID> LEDGER_BUCKET=<Bucket> REGION=<region> REGIONS=<region,...> REPO=<owner>/<repo> MIGRATION=ops/<移行のファイル> TRIGGER=<契機> TRIGGER_BASIS='<根拠>'
   ```

2. Apply. Before typing, confirm the displayed basis of the trigger

   ```sh
   make ops-migrate-local-apply PROFILE=<…> ENV=<env> ACCOUNT=<ID> EXECUTION_ID=<実行 ID> LEDGER_BUCKET=<Bucket> REGION=<region> REPO=<owner>/<repo> MANIFEST_KEY=<…> DIGEST=<…> VERSION_ID=<…>
   ```

3. At least 15 minutes after apply ends, verify

   ```sh
   make ops-migrate-local-verify PROFILE=<…> ENV=<env> ACCOUNT=<ID> EXECUTION_ID=<実行 ID> LEDGER_BUCKET=<Bucket> REGION=<region> MANIFEST_KEY=<…> LEDGER_KEY_ARN=<鍵の ARN>
   ```

### 3.6 Adoption test (dev, local path)

Perform the adoption test in "検証方法" of ADR-0606 in dev, with the `adoption-test` trigger of the local path. It confirms three things: resuming a run stopped right after acceptance does not send twice, the unresolved row can be identified, and verification lists requests that did not go through the mechanism.

1. The owner creates two disposable SNS Topics in dev with the break-glass role, with names that do not overlap Terraform's names
2. Merge a change that adds the migration file (two `sns delete-topic` rows for those two Topics; write the ARNs with `${account_id}` as in the example in 3.4) and the `ops/control.json` rules (an `allow` that permits `sns delete-topic` on the two Topics with `phase` `apply`, `env` `dev`, and `expires` set to the test window, and a rule that permits `sns get-topic-attributes` on the same Topics with `phase` `apply`). The local path's principal is the break-glass role, so do not add permissions to dev's ops-apply role (`ops_topic_deletions`)
3. Start step 1 of 3.5 with `TRIGGER=adoption-test`. Write the time the Topics were created and their ARNs in `TRIGGER_BASIS`
4. Start step 2 of 3.5 with `STOP_AFTER_ACCEPT=1` added. Right after the deletion in row 1 is accepted, it stops without recording the result (ops-migrate's exit code is 3; make ends in failure). Only when it stops does it print the path of the credentials file
5. Within that credentials window (one hour until expiry), send one read that does not go through the mechanism

   ```sh
   make ops-migrate-local-outside-request CREDENTIALS=<4 で出た path> REGION=<region>
   ```

6. Wait for the credentials from 4 to expire (one hour), then start step 2 of 3.5 without `STOP_AFTER_ACCEPT`. Confirm from the output and the record (attempt 2's `line-1/resolution.json` and `line-2/result.json`, and the absence of attempt 1's `end.json`) that it resolves row 1 by an after-the-fact read without sending it, and sends only row 2
7. Wait at least 15 minutes and start step 3 of 3.5. Verification ends in failure with findings. The output is counts per state, so check that the counts are exactly one "承認行の無い要求" and one "要求 ID の欠け" for the stopped row (the stopped row has no result in attempt 1 and remains separate from attempt 2's resolution record). To confirm that the finding events are the read in 5 and the deletion in 4, query CloudTrail event history with attempt 1's access key and window (from attempt 1's start record until the credentials expire), and compare event ID by event ID
8. Delete the credentials file left from 4 (`tmp/ops-local/<execution-id>/apply.*`), and merge a change that removes the rules and the migration file from 2

### 3.7 Start in envs with approvers

`<env>-ops-apply` and `<env>-ops-approve` of admin, security, log-archive, stg, and prd wait for the owner's approval. Start from that env's deploy branch.

1. Start plan. Note the `manifest_key=`, `manifest_digest=`, `manifest_version_id=`, `execution_id=`, and `approve_line_digests=` lines in the job log

   ```sh
   gh workflow run ops-migrate-<env>.yaml --ref <デプロイブランチ> -f mode=plan -f migration=ops/<移行のファイル> -f regions=<region>[,<region>...]
   ```

2. If `approve_line_digests=` is not empty, start a run that re-confirms the approve rows. Before approving `<env>-ops-approve`, read, at the commit the plan ran on, the operations and targets of the rows in the migration file passed to plan that match `approve` rules in `ops/control.json`. The plan job log prints only service names and operation names, so which rows to re-confirm cannot be determined from the log. When the run ends in success, note that run's ID. Pass `approve_line_digests` exactly as plan output it, separated by single spaces. If the run title does not exactly match the set of row digests, apply stops

   ```sh
   gh workflow run ops-migrate-<env>.yaml --ref <デプロイブランチ> -f mode=approve -f execution_id=<execution_id> -f digest=<manifest_digest> -f version_id=<manifest_version_id> -f approve_line_digests="<approve_line_digests>"
   ```

3. Start apply and approve it with the `<env>-ops-apply` approval. If there are no approve rows, do not pass `approve_run_id`

   ```sh
   gh workflow run ops-migrate-<env>.yaml --ref <デプロイブランチ> -f mode=apply -f execution_id=<execution_id> -f manifest_key=<manifest_key> -f digest=<manifest_digest> -f version_id=<manifest_version_id> -f approve_run_id=<approve の run の ID>
   ```

4. At least 15 minutes after apply ends, start verification (read `ops-migrate-dev.yaml` in step 3 of 3.4 as `ops-migrate-<env>.yaml`)

### 3.8 Acceptance of the first start in envs with approvers

Confirm the path of an env with approvers (apply approval, re-confirmation of `approve` rows, reading the approval with a `GITHUB_TOKEN` of `actions: read`) at the first start after adding that env's workflow, with a migration file that has an `approve` row. Confirm in stg before prd ("検証方法" of ADR-0606).

The migration file has the same shape as the example in 3.4, with dev read as the env, and has one `sns delete-topic` row for the disposable SNS Topic `<project>-<env>-ops-accept`. The difference is that the `action` of the `ops/control.json` rule matching that row is `approve` (`env` is that env, `phase` is `apply`, `expires` is the acceptance window). The acceptance Pull Request adds together `ops_topic_deletions` in that env's identity root, the migration file, the `approve` rule, and a rule that permits `sns get-topic-attributes` on the same Topic with `phase` `apply`. Start in the order of 3.7, with the approve run in between. After acceptance, as in 3.4, open a Pull Request that removes the permission and the two rules.

## 4. Troubleshooting

| Symptom | Action |
| --- | --- |
| `make setup-environments-apply` stops because the owner is not a personal account | The approver symbol resolves only a personal owner (ADR-0603 decision 49). It cannot be used in an organization-owned repository |
| A job does not start because of environment protection | The branch it was started from is not that env's deploy branch. Start again from that branch |
| The dev plan stops at a row matching an `approve` rule | dev has no `approve` rows. To pass that operation in dev, split it into two rules: `allow` limited to dev and `approve` limited to the envs with approvers (3.4) |
| The dev apply stops on an OIDC claim (`environment`, `ref`, `sha`, `actor`) | It was not started from `develop` in the `dev-ops-apply` job. Start again with `--ref develop` |
| apply stops with "apply の run の再実行は受けません" | It was re-run. Dispatch a new run with the same inputs |
| verify fails while waiting for verification | It is waiting for CloudTrail delivery. Wait and start again with the same inputs |
| apply or verify fails because `OPS_LEDGER_*` or `AWS_ACCOUNT_ID` is empty | Redo 3.2 |
| A local apply or verify stops on the same access key as the previous stage | The credentials were reused. Start the entry point again and proceed with new credentials |
| A local plan or apply stops because standard input is not a terminal | Remove pipes and redirects and start from a terminal |
| A local apply does not accept `-stop-after-accept` | The manifest is not for the adoption test trigger (dev's `adoption-test`). It cannot be used with other triggers |
