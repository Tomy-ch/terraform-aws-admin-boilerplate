# Member account bootstrap runbook

## 1. Overview

This runbook places the prerequisites of each member account's identity root (`state-backend` and `deployment-identity`) in the member accounts (security and log-archive in the first wave, dev, stg and prd in the second wave). The management account's identity root (`env/admin/identity`) creates the resources through a provider for each account under bootstrap, and the CI apply-identity role applies them on promotion to admin ([organization-baseline/ADR-0203](../../usecases/organization-baseline/docs/adr/0203-member-bootstrap-read-role.md), [deployment-identity/ADR-0201](../../usecases/deployment-identity/docs/adr/0201-enumerated-permissions.md) decision 22).

Only while an account is under bootstrap does `env/admin/identity/providers.tf` hold that account's provider and the mechanism that selects the role to assume. While no account is under bootstrap, neither the provider nor the mechanism exists. The change that bootstraps a new account restores them under the following rules.

- The member provider assumes `OrganizationAccountAccessRole` only when the issuer of the calling session (`issuer_arn` of `aws_iam_session_context`) exactly matches the ARN of the apply-identity role. Every other session (including a role with a similar name, a role with a different path, and a principal with no issuer) assumes the bootstrap read role (`/bootstrap/<project>-bootstrap-read`). `tests/bootstrap-providers.tftest.hcl` pins this branching
- The assumed session is named `tabp-<env>-bootstrap-<apply|plan>`. In CloudTrail, this name tells whether an operation in the member came from the CI apply or the CI plan
- The accounts under bootstrap are exactly those in `bootstrapping` in `env/admin/identity/main.tf`. For an account removed from it, the assumption disappears from both the SCP (`deny-bootstrap-role`) and the IAM Allow in the management account
- The member account's identity root (`env/<env>/identity`) takes over the resources created by the bootstrap through `import` blocks. On the promotion merge to the env's deploy branch (`<branch>`), that root's apply job (`terraform-apply-<env>.yaml`) applies the import
- While the bootstrap module is in `env/admin/identity`, stages 2-4 of a new repository's bootstrap cannot run ([ADR-0602](../adr/0602-bootstrap-and-ci-authentication.md) decision 8, 2-5 of [`bootstrap.md`](bootstrap.md)). `make setup-bootstrap-check-account` fails the tree in that state

| Performed by | Responsibility |
| --- | --- |
| Repository administrator | Applying environments, deploy branches and protection settings; the promotion Pull Requests |
| A person holding the management account administrator credentials (the `organization_admin` permission set or an equivalent) | Setting the environment secret `AWS_ACCOUNT_ID` |
| A person who can switch to the member account's break-glass role (`/break-glass/<project>-break-glass`) | Deleting the default VPC (step 6 of 3.3) and the manual write operations for the workload root (3.5) |

Perform this after creating the accounts in 3.8 of [`organization-baseline.md`](organization-baseline.md) and finishing the break-glass role check in 3.5.

## 2. State after setup

- Each member account has a state Bucket, a state key, a Bucket for plan and apply output, a GitHub OIDC provider, and the five CI roles
- The environments `<env>-plan`, `<env>-apply`, `<env>-apply-identity`, `<env>-unlock-identity` and `<env>-unlock` exist, and each has the secret `AWS_ACCOUNT_ID` (the ID of that member account)
- The env's deploy branch `<branch>` exists and a ruleset protects it. The Pull Request that adds a deploy branch to `.github/settings/branches.json` also adds its ruleset, `.github/settings/rulesets/<branch>.json` ("rulesets/" in [`.github/settings/README.md`](../../.github/settings/README.md)). `<branch>` is the name `.github/settings/branches.json` maps to the env: the same as the env for security and log-archive, and `develop`, `staging` and `production` for dev, stg and prd
- Each member account's workload root (`env/<env>`) places `ops-notification`, and notifications reach the same Slack channel as the management account

## 3. Procedure

### 3.1 Before merging the bootstrap Pull Request

The Pull Request that adds the member's `state-backend` and `deployment-identity` to `env/admin/identity` and adds the environments and deploy branches to `.github/settings/` also adds, under `admin-identity` in `state_backend.instances` of `conftest/plan/decl.json`, the prefixes of that account's two modules and `creating` (with a reason). In the creation plan the key ARN is not yet known, and `plan.state_backend_write_deny` cannot read the state Bucket's Bucket Policy or the CI roles' IAM, so `creating` suspends only that judgment while it is set ([`conftest/plan/README.md`](../../conftest/plan/README.md)).

Before that Pull Request is merged, the repository administrator does the following. `<env>` is each env being bootstrapped. `repo-settings-check` counts envs from the calls to `deployment-identity` under `env/`, so the `env` declarations of the environments and deploy branches go into this Pull Request, which adds the member modules.

1. Create the declared environments with `make setup-environments-apply`
2. Check whether the deploy branch exists with `make deploy-branch-exists DEPLOY_ENV=<env>`. If it does not, create it with `make setup-deploy-branch-create DEPLOY_ENV=<env>` (this fails if it exists). The `release_base` branch (`production`) has an env, so initialization does not create it, and `make tag-*` and `make branch-*` fail until it is created here
3. Put the deploy branch under ruleset protection with `make setup-branch-protection-apply`. If you lowered the actual required approval count by hand, lower it again after applying ("Lowering only the actual required approval count" in [`.github/settings/README.md`](../../.github/settings/README.md))
4. With the management account credentials, place the secret `AWS_ACCOUNT_ID` in each environment. The value is the ID of the organization's `<project>-<env>` account. It is read from the organization's account list and passed to gh on standard input, so it appears neither on screen nor in arguments. Existing secrets are not overwritten; add `REPLACE=1` only when replacing one

   ```bash
   make setup-organization-baseline-member-env-secrets PROFILE=<管理アカウントの profile> ENVIRONMENTS=<env>-plan,<env>-apply,<env>-apply-identity,<env>-unlock-identity,<env>-unlock REPO=<owner>/<リポジトリ>
   ```

5. Confirm with `make repo-settings-drift` that the declaration and the actual state differ in nothing but the approver-count exception (same section), and write its output in the Pull Request

### 3.2 After promotion to admin

1. Confirm that the promotion's apply job succeeded
2. Confirm with `make setup-organization-baseline-stack-instances-check PROFILE=<management-account-profile>` that the stack instances of the bootstrap read StackSet are `CURRENT` in the accounts under bootstrap
3. Immediately create a Pull Request that removes that account's `creating` from `state_backend.instances`. If the apply fails partway and leaves a mix of accounts whose keys were created and accounts whose keys were not, first remove `creating` only for the accounts whose keys were created, then reapply the rest (if `creating` remains on a created key, the reapply plan also fails for the reason below). If `creating` remains on a key whose creation finished, `plan-admin-identity` fails with `PLAN-SBW-11` on every Pull Request. Confirm that the CI `plan-admin-identity` of that Pull Request shows no changes and passes all of `plan.state_backend_write_deny`, and write this in the Pull Request
4. If the promotion's apply fails after creating the key and the key remains tainted in the management account's state, the next `plan-admin-identity` shows a replacement of the key and fails with `PLAN-STATE-01`. Do not add a declaration that allows the replacement (`stateful_protection.allow`). Recover in the following order ([ADR-0602](../adr/0602-bootstrap-and-ci-authentication.md) decision 13, the failure modes in [`usecases/state-backend/README.md`](../../usecases/state-backend/README.md))
   1. From the management account's deploy branch, start the untaint entry point with `gh workflow run terraform-reimport-admin-identity.yaml --ref admin`. The entry point assumes that account's `OrganizationAccountAccessRole`, confirms that the same key exists, is enabled, and has no scheduled deletion, and then removes the taint from the state key. If it cannot confirm this, or if there is a taint not declared as a recovery target, it stops without changing anything. If it stops, do not rerun it; record the output and the run in the Pull Request and hand back to the owner
   2. Remove that account's `creating` with a Pull Request of the same form as 3. An untainted key is not recreated, so while `creating` remains the plan fails with `PLAN-SBW-11`. Do not apply the "shows no changes" of 3 to this Pull Request's `plan-admin-identity`. Confirm that the key replacement is gone, that the changes are only the remaining creations such as that account's key alias and Key Policy, and that it passes all of `plan.state_backend_write_deny`, and write this in the Pull Request. If that Pull Request's `plan-admin-identity` shows the creation of that account's state Bucket or a role (the apply also failed partway on a resource before the key), removing `creating` fails with `PLAN-SBW-00` because the Bucket or role ARN cannot be read, and keeping it fails with `PLAN-SBW-11`. In that case, do not proceed; record the plan lines and the run in the Pull Request and hand back to the owner
   3. Promote that Pull Request and confirm that the promotion's apply creates the rest (alias, Key Policy and so on)
   4. This has not been verified by causing a taint in a real environment. That `OrganizationAccountAccessRole` can read the key depends on the default Key Policy right after creation

### 3.3 Importing into the member account's identity root

Confirm that the CI `plan-<env>-identity` of the Pull Request that adds `env/<env>/identity` shows only imports. Add and destroy are 0, and update is exactly one, the state key (`module.state_backend.module.kms.aws_kms_key.this`)
That update only writes to state the attributes that import does not read back (`deletion_window_in_days` and `bypass_policy_lockout_safety_check`) and calls no API (an expectation checked against the AWS Provider source). If any other update appears, do not merge; investigate the cause. Write the counts and addresses in the Pull Request (for how to read them, see "昇格の Pull Request の plan を読む" in the [bootstrap runbook](bootstrap.md#read-the-plan-of-a-promotion-pull-request)). If there is even one add, do not merge. In particular, a missing key import creates a new key. The CI stage `ci-bootstrap-close` stops the following mechanically ([ADR-0604](../adr/0604-state-split-by-apply-role.md) decision 6). The management account's `plan-admin-identity` fails if a member resource in the management account's state is not written in an `import` block of `env/<env>/identity` (at the granularity of a resource block; a missing subset of the instances of a `for_each` import is not checked). The member identity root's plan and apply entry points fail on a plan that contains a creation or deletion while the state holds none of the resources (before the import). If the import apply fails partway and the state holds some of the resources, this does not stop the creation of the rest. This count check exists to read the content of the updates those checks do not inspect.

`env/log-archive/identity/imports.tf` has no `import` blocks for the audit-evidence read policy of `deployment-identity` (`<project>-log-archive-ci-apply-audit-evidence-read`) or for its two attachments to the apply and plan roles. In the already handed-over log-archive, the normal apply of the log-archive identity root creates these three. When a new repository bootstraps log-archive, the management account's bootstrap creates these three, so add the following three `import` blocks in the import Pull Request (build the IDs the same way as `local.policy_arns` and `local.attachments` in `imports.tf`).

- `to = module.deployment_identity.module.github_oidc.aws_iam_policy.audit_evidence_read[0]`. `id` is the policy ARN `arn:<partition>:iam::<log-archive-account-id>:policy/<project>-log-archive-ci-apply-audit-evidence-read`
- `to = module.deployment_identity.module.github_oidc.aws_iam_role_policy_attachment.audit_evidence_read[0]`. `id` is `<project>-log-archive-ci-apply/<policy-arn-above>`
- `to = module.deployment_identity.module.github_oidc.aws_iam_role_policy_attachment.plan_audit_evidence_read[0]`. `id` is `<project>-log-archive-ci-plan/<policy-arn-above>`

`imports.tf` also has no `import` blocks for the two policies of the replication alarm of the GuardDuty receiving Bucket (`<project>-log-archive-ci-apply-audit-evidence-2` and `<project>-log-archive-ci-apply-audit-evidence-read-2`) or for their three attachments. These five are created only when the input `audit_evidence_sources.guardduty_finding_account_ids` is not empty. If these five exist in the state of the management account's plan, add the following five `import` blocks in the same import Pull Request as well (build the IDs the same way as above). If they do not exist, do not add them.

- `to = module.deployment_identity.module.github_oidc.aws_iam_policy.audit_evidence_2[0]`. `id` is the policy ARN `arn:<partition>:iam::<log-archive-account-id>:policy/<project>-log-archive-ci-apply-audit-evidence-2`
- `to = module.deployment_identity.module.github_oidc.aws_iam_policy.audit_evidence_read_2[0]`. `id` is the policy ARN `arn:<partition>:iam::<log-archive-account-id>:policy/<project>-log-archive-ci-apply-audit-evidence-read-2`
- `to = module.deployment_identity.module.github_oidc.aws_iam_role_policy_attachment.audit_evidence_2[0]`. `id` is `<project>-log-archive-ci-apply/<audit-evidence-2-policy-arn>`
- `to = module.deployment_identity.module.github_oidc.aws_iam_role_policy_attachment.audit_evidence_read_2[0]`. `id` is `<project>-log-archive-ci-apply/<audit-evidence-read-2-policy-arn>`
- `to = module.deployment_identity.module.github_oidc.aws_iam_role_policy_attachment.plan_audit_evidence_read_2[0]`. `id` is `<project>-log-archive-ci-plan/<audit-evidence-read-2-policy-arn>`

Before the management account lets go of them with a `removed` block (`destroy = false`), cross-check that the above three (plus the five, if present) exist in the state of the management account's plan and that the member's import plan shows the same number of imports, and write this in the Pull Request. If any are missing, the management account check of `ci-bootstrap-close` and the check of the member's pre-import plan (which fails a plan containing creations) stop it.

After that Pull Request is merged, do the following. `<env>` is each env being bootstrapped.

1. The repository administrator adds `plan-<env>-identity` to the `<branch>` ruleset with `make setup-branch-protection-apply`. If you lowered the actual required approval count by hand, lower it again after applying ("Lowering only the actual required approval count" in [`.github/settings/README.md`](../../.github/settings/README.md))
2. Confirm with `make repo-settings-drift` that the declaration and the actual state differ in nothing but the approver-count exception (same section), and write its output in the promotion Pull Request
3. In the promotion Pull Request from release to `<branch>`, confirm that `plan-<env>-identity` shows the same counts as above, then merge. After the merge, confirm that the `apply-<env>-identity` job succeeded
4. Confirm that the CI `plan-<env>-identity` of the next Pull Request shows no changes, and write this in the Pull Request. The CI of the Pull Request that closes the bootstrap requires the same (3.4)
5. Try the lock release once. Follow the same order as step 6 of stage 5 of the [bootstrap runbook](bootstrap.md#prepare-and-try-lock-release), reading `admin` as `<env>`, the workflows as `terraform-lock-hold-<env>.yaml`, `terraform-unlock-<env>.yaml` and `terraform-apply-<env>.yaml`, and the jobs as `hold-<env>-identity` and `unlock-<env>-identity`. Write the run URLs in the Pull Request that closes the bootstrap
   1. Confirm with `gh run list --workflow terraform-apply-<env>.yaml --branch <branch> --limit 5` that no apply run is running or waiting
   2. Confirm that the run of `gh workflow run terraform-lock-hold-<env>.yaml --ref <branch>` is green and that the log of `hold-<env>-identity` shows the lock ID and the line `Terraform Unlock が消せるのは <時刻> より後`
   3. Wait until that time has passed. If you start without waiting, `Terraform Unlock` treats the lock as too new and fails without removing it
   4. Confirm that the run of `gh workflow run terraform-unlock-<env>.yaml --ref <branch>` is green and that the log of `unlock-<env>-identity` shows the same lock ID as 2. Do not perform 3 of step 6 of stage 5 (viewing the lock file with the temporary IAM user); confirm that the lock was removed by this ID match
   5. Rerun the latest apply run of `<branch>` with "Re-run all jobs", and confirm that it is green and the plan summary is `No changes.`. If any run failed on the lock during 3, rerun it as well
6. Delete that account's default VPC. Perform the procedure of 3.6 of [`account-baseline.md`](account-baseline.md) with the profile of that account's break-glass role. The denial of requests outside the used Regions (`deny-enable-region`) exempts only the break-glass role of an account under bootstrap ([organization-baseline/ADR-0101](../../usecases/organization-baseline/docs/adr/0101-organizational-units-and-policies.md) decision 9), so do this before closing the bootstrap.
   Write the output of 4 of 3.6 (every Region "無い") in the Pull Request that closes the bootstrap, with the account ID masked

From the import apply until the bootstrap is closed, both the management account's state and the member account's state hold the same resources. If a Pull Request that changes `usecases/state-backend`, `usecases/deployment-identity`, `modules/s3` or `modules/kms` is merged into release during this period, the apply of whichever side is promoted first applies it, and the other side's plan and drift show differences. During this period, do not merge Pull Requests that change them. If one was merged, promote to both admin and the member before closing.

### 3.4 Closing the bootstrap

Perform this after 5 (the lock release trial) and 6 (the default VPC deletion) of 3.3. The CI of this Pull Request requires the results of 4 (the member identity root's plan shows no changes) and 6 of 3.3 ([ADR-0604](../adr/0604-state-split-by-apply-role.md) decision 6).

- When the management account's identity root has a `removed` block, the stage `ci-bootstrap-close` of the member identity root's plan entry point requires that the member's plan shows no changes and holds the imported resources of `module.state_backend` and `module.deployment_identity` (called without an index). If this is not met, the release line gate fails at `call-terraform-plan-<env>`
- The stage `ci-bootstrap-close-vpc` of the same entry point, when there is a `removed` block that lets go of that member, counts the default VPCs in every Region enabled by default (`modules/default-regions`) with the member's CI plan role. If even one exists, or if any Region cannot be read, the same gate fails. The log shows only Regions and counts. If it fails, do not merge this Pull Request; redo 6 of 3.3. Even if you notice a remainder after closing the bootstrap, do not put the account back into `bootstrapping` (doing so reopens control of `OrganizationAccountAccessRole` as well).
- The same stage of the management account's plan entry point requires that the plan of the member of the env being released is counted by the gate. That is: for a Pull Request to the release line that changes the file of the `removed` block, the gate runs (`.github/settings/checks.json` and `.github/settings/branches.json`) a required check whose `plan_env` is that env, and `.makefiles/terraform/operation/ci.mk` has `ci-plan-<env>-identity`
- The same stage of the management account's plan entry point, with or without a `removed` block, fails a plan that contains even one deletion or replacement of a member resource (under `module.<use-case>_<env>`) or a move out of that module with a `moved` block (including between member modules). Letting go is an exclusion from management (forget) by a `removed` block, not a deletion. If a module that 1 below should replace with a `removed` block merely disappears, its resources appear in the plan as deletions. The management account's apply entry point (`ci-apply-admin-identity`) also applies the same deletion and move judgment to the plan right before applying (only the plan entry point checks the import and the ordering)
- The `from` of the `removed` block is a single module `module.<use-case>_<env>` (`-` becomes `_`), and `destroy` is `false`. Any other form of `removed` block in the management account's identity root fails, because the stage cannot read it
- While the `removed` block exists (from the merge of this Pull Request until the merge of the cleanup in 3), a Pull Request that produces a difference in that member's identity root and a promotion Pull Request to that member also fail at the same stage. If release has identity root changes not yet promoted to that member, promote them first and then close. If you get stuck after closing, revert this Pull Request if it has not been promoted to admin yet, or merge the cleanup of 3 first if it has been applied

1. In a single Pull Request, change all of the following in `env/admin/identity` at once. Removing the account from `bootstrapping` alone leaves the provider and modules unable to read the removed account's ID, and the identity root's plan fails
   - Remove that account's env from `bootstrapping`
   - Replace that account's `module.state_backend_<env>` and `module.deployment_identity_<env>` with `removed` blocks (`destroy = false`)
   - Remove `assume_role` from that account's provider and keep only the alias. Excluding a resource from management with `removed` also needs the original provider configuration recorded in state. The exclusion calls no member API, so no assumption is needed
   - If no account remains under bootstrap, the bootstrap provider mechanism (`bootstrap_role_arns` and `bootstrap_session_names` in `env/admin/identity/providers.tf`, and `member_break_glass_arns` in `main.tf`) has no remaining user. On these three, which TFLint reports as unused, add a suppression of the unused detection, with the reason and a note that the cleanup in 3 removes them. `tests/bootstrap-providers.tftest.hcl` overrides the organization-baseline outputs to place an account under bootstrap, and keeps checking the branching
   - Delete that account's element from `admin-identity` in `state_backend.instances` of `conftest/plan/decl.json`. If the array becomes empty, delete the whole `admin-identity` key; if `instances` becomes empty, delete the whole `instances`
   - Add the addresses of the resources of protected types made `removed`, with a reason, to `admin-identity` in `stateful_protection.allow` of `conftest/plan/decl.json` (for the shape, see the `stateful_protection` row of [`conftest/plan/README.md`](../../conftest/plan/README.md)). Without the allow declaration, the Policy Test (`plan.stateful_protection`) fails the exclusion from management. A change after closing finishes removes that entry
   - Delete that account's line from `docs/setup/scripts/check-plan-bootstrapping.expected`. If no account remains under bootstrap, delete the whole file. Add to [`scripts/check-plan.expected`](scripts/check-plan.expected) the attachment of `deny-bootstrap-role` to that account (`aws_organizations_policy_attachment.this["deny-bootstrap-role/<env>"]`)
2. Confirm that the CI `plan-admin-identity` of that Pull Request shows no deletion of that account's resources, and write this in the Pull Request (if a deletion or replacement appears, the stage above fails it)
3. After that Pull Request is promoted to admin and applied, immediately create a Pull Request that removes the `removed` blocks, that account's provider and the TFLint suppressions, and the `admin-identity` entries in `stateful_protection.allow`. When the last account is closed, also remove the bootstrap provider mechanism (the locals `bootstrap_session_kind`, `bootstrap_role`, `bootstrap_role_arns` and `bootstrap_session_names` in `providers.tf`, the data sources they read, `aws_caller_identity`, `aws_partition` and `aws_iam_session_context`, and `member_break_glass_arns` in `main.tf`) and `tests/bootstrap-providers.tftest.hcl`. The change that bootstraps a new member account restores the mechanism and the test ([organization-baseline/ADR-0203](../../usecases/organization-baseline/docs/adr/0203-member-bootstrap-read-role.md), [deployment-identity/ADR-0201](../../usecases/deployment-identity/docs/adr/0201-enumerated-permissions.md) decision 22). Once the apply completes the exclusion from management, the addresses in the allow declaration disappear from state, and `plan-admin-identity` fails with `PLAN-STATE-11` on every Pull Request. Confirm that the CI `plan-admin-identity` of that Pull Request shows no changes, and write this in the Pull Request
4. After the apply of the promotion of the Pull Request of 1 to admin, confirm that the API is denied even when assuming `OrganizationAccountAccessRole` in the removed account, and write this in the Pull Request. The break-glass user cannot assume `OrganizationAccountAccessRole` directly, because its group policy allows only assuming the break-glass role. Therefore go through the management account's break-glass role (`/break-glass/<project>-break-glass`, which has AdministratorAccess). Check the account ID by the method in 1 of the [organization-baseline runbook](organization-baseline.md)
   1. Sign in to the console of the management account as the break-glass user, using MFA. With "Switch role", switch to `break-glass/<project>-break-glass` in the management account
   2. Open CloudShell in that session and assume the removed account's `OrganizationAccountAccessRole`. The assumption is a call on the management account side, so no SCP applies and it succeeds

      ```sh
      eval "$(aws sts assume-role --role-arn arn:aws:iam::<アカウントの ID>:role/OrganizationAccountAccessRole --role-session-name bootstrap-close-check --query 'Credentials.[AccessKeyId,SecretAccessKey,SessionToken]' --output text | awk '{print "export AWS_ACCESS_KEY_ID="$1" AWS_SECRET_ACCESS_KEY="$2" AWS_SESSION_TOKEN="$3}')"
      ```

   3. Confirm that `aws sts get-caller-identity --query Arn --output text` returns `assumed-role/OrganizationAccountAccessRole/bootstrap-close-check`. An SCP cannot deny `GetCallerIdentity`, so this confirms the assumption
   4. Confirm that `aws iam list-account-aliases` is denied with `AccessDenied` and that the message contains `with an explicit deny in a service control policy`. The denial comes from `deny-bootstrap-role`
   5. Clear the credentials with `unset AWS_ACCESS_KEY_ID AWS_SECRET_ACCESS_KEY AWS_SESSION_TOKEN`. In the Pull Request, write the one line of the message from 4, with the account ID masked

### 3.5 The workload root path

The member account's workload root (`env/<env>`) calls `ops-notification`. `chat.slack` points to the same workspace and channel as `env/admin/main.tf`, and notifications reach the same channel as the management account. Preparing the channel and noting its ID (3.1 and 3.3 of [`ops-notification.md`](ops-notification.md)) are already done in the management account, so do not perform them. `<env>` is each of `security`, `log-archive`, `dev`, `stg` and `prd`, and `<branch>` is that env's deploy branch (`.github/settings/branches.json`; `develop`, `staging` and `production` for dev, stg and prd). Promote dev, stg and prd one at a time in the order dev -> stg -> prd, and open the next env's promotion only after confirming steps 7-9 of the previous env. The procedure keeps this order; no check enforces it.

The assignments to a member account have no write permission, so manual write operations in that account are performed with that account's break-glass role. Switch to the break-glass role with steps 1 and 2 of 3.6 of [`organization-baseline.md`](organization-baseline.md) (the CLI profile is in 3.10 of the same). Each time you use it, record the date, the account and the purpose, and keep the record together with the output of step 5 of 3.6 of the same. Use the break-glass role only for the following.

- Authorizing the Slack workspace for Chatbot (step 1 below; once per account)
- Re-creating subscriptions (`make setup-ops-notification-resubscribe`; step 8 below)
- Placing the account-baseline alternate contact parameters (3.2 of [`account-baseline.md`](account-baseline.md); once per account before merging the change in which the workload root calls account-baseline, and whenever the contacts change)
- Manually deleting keys and Topics. The CI apply role has no permission to delete them, and `plan.stateful_protection` also fails a deletion plan. To remove one, delete it only after a Pull Request that adds the address and a reason to `stateful_protection.allow` in `conftest/plan/decl.json` (a key goes through scheduled deletion and waits 30 days)

Before merging the Pull Request that adds the workload root into release, do the following.

1. With that member account's break-glass role, authorize the Slack workspace for Chatbot (3.2 of [`ops-notification.md`](ops-notification.md)). Choose the same workspace as the management account. Record the use
2. Check the workspace and the Chatbot service-linked role. The team ID that workspace-check outputs must equal `team_id` of `chat.slack` in `env/<env>/main.tf`. The two entry points read the region from the provider of `env/<env>`, so run them in a tree that has `env/<env>` (the branch of the Pull Request that adds the workload root). `ops-notification` reads the Chatbot service-linked role through a data source, so finish steps 1 and 2 before that Pull Request's CI plan (without the role, the `<env>-workload` plan fails)

   ```sh
   make setup-ops-notification-workspace-check PROFILE=<そのアカウントの profile> ENV=<env>
   make setup-ops-notification-chatbot-role-check PROFILE=<そのアカウントの profile> ENV=<env>
   ```

   The two entry points only read, so pass as `PROFILE` the `read_only` profile of the assignment to that account. The Chatbot API is in the `NotAction` of the denial of requests outside the used Regions (3.2 of [`ops-notification.md`](ops-notification.md)).

After that Pull Request is merged into release, the repository administrator does the following.

3. Confirm that the secret `AWS_ACCOUNT_ID` exists in `<env>-apply` and `<env>-unlock`. If not, place it with the entry point of step 4 of 3.1 (existing secrets are not overwritten)

   ```bash
   make setup-organization-baseline-member-env-secrets PROFILE=<管理アカウントの profile> ENVIRONMENTS=<env>-apply,<env>-unlock REPO=<owner>/<リポジトリ>
   ```

4. Add `plan-<env>-workload` to the `<branch>` ruleset with `make setup-branch-protection-apply`. Do this before the promotion Pull Request to `<branch>`. A promotion opened before applying can be merged even if `plan-<env>-workload` is red, and that merge starts the apply. No check enforces this order, so once the promotion Pull Request is open, confirm that `plan-<env>-workload` is in the list of `gh pr checks <number> --required`, and write that output in the Pull Request
5. Confirm with `make repo-settings-drift` that the declaration and the actual state do not differ, and write its output in the promotion Pull Request

On promotion to `<branch>`, do the following.

6. Confirm that `plan-<env>-workload` of the promotion Pull Request shows only the creation of `ops-notification`, then merge
7. After the merge, confirm that `apply-<env>-identity` and `apply-<env>-workload` succeeded in this order
8. Check the subscriptions of the two Topics (step 1 of 3.4 of [`ops-notification.md`](ops-notification.md)). If a Topic has no subscription, re-create it with the break-glass role's profile and record the use

   ```sh
   make setup-ops-notification-subscriptions-check PROFILE=<そのアカウントの profile> ENV=<env>
   make setup-ops-notification-resubscribe PROFILE=<break-glass の role の profile> ENV=<env>
   ```

9. At the next 9:00 (Asia/Tokyo), confirm that two heartbeats from that account reach the channel, and write the result in the Pull Request. They are distinguished from the management account's heartbeats by `env:` in the body
10. Try the lock release once. After the run of `gh workflow run terraform-lock-hold-<env>.yaml --ref <branch>` finishes, run `gh workflow run terraform-unlock-<env>.yaml --ref <branch>`, and confirm that `hold-<env>-workload` and `unlock-<env>-workload` succeed and that the next apply run succeeds with no changes
11. In the next drift run, confirm that `drift-<env>-workload` finishes with no drift
