# bootstrap runbook

## 1. Overview

Create, in the management account, the place for the Terraform state (`state-backend`) and the role CI uses to enter AWS (`deployment-identity`). CI cannot create these itself, so a human creates them once, at the very start. The same apply also creates the governance components the management account's identity root owns (the organization, OUs, SCPs, and so on of `organization-baseline`, plus break-glass) ([ADR-0602](../adr/0602-bootstrap-and-ci-authentication.md) decision 1). The identity root also creates the Chatbot service-linked role (`AWSServiceRoleForAWSChatbot`) in the same apply (stage 4) ([deployment-identity/ADR-0002](../../usecases/deployment-identity/docs/adr/0002-account-prerequisite-service-linked-roles.md) decision 1). The [organization-baseline runbook](organization-baseline.md) owns the setup that follows.

| Performed by | Responsibility |
| --- | --- |
| Root owner | Part of the account preparation, and the final deletion of the temporary IAM user |
| Temporary IAM user | All other AWS-side work (used only during bootstrap, deleted at the end) |
| Repository administrator | GitHub environments and secrets |

Do this right after creating the management account. [ADR-0602](../adr/0602-bootstrap-and-ci-authentication.md) defines the order of the stages and the exceptions.

> **Caution**: After stage 5, the temporary IAM user cannot read the state. Do not use this procedure for recovery from a failure. When an apply that fixes the bootstrap components can no longer be completed with the CI role, 3.14 of the [organization-baseline runbook](organization-baseline.md) owns the recovery ([ADR-0602](../adr/0602-bootstrap-and-ci-authentication.md) decision 9).

## 2. State after setup

- CI applies changes to the identity root when they are merged into the release line and promoted to the deploy branch `admin`. Humans do not apply
- The state is stored encrypted in the state Bucket (`tabp-admin-tfstate-<account-id>-ap-northeast-1-an`), and only CI can write to it
- CI holds no access keys and enters AWS through GitHub OIDC
- A leftover lock is released with the GitHub Actions `Terraform Unlock`
- The account is on the Paid plan, and contacts, Cost Explorer, and Cost Anomaly Detection are set up
- The existing Cost Anomaly Detection AWS services monitor and its email subscription carry the tag `tabp:bootstrap` (`make setup-bootstrap-check-account` checks this). The inline policy of the CI apply role places a Deny that refuses changing or deleting the monitor and subscription carrying this tag ([deployment-identity/ADR-0201](../../usecases/deployment-identity/docs/adr/0201-enumerated-permissions.md) decision 13)
- Root has two or more MFA devices and no access keys. The only IAM users are the two break-glass users

## 3. What to do

The completion condition is the state the work achieves. The check commands (`make bootstrap-check-*` and `make setup-bootstrap-verify`) all only read and change nothing.

| Work | Content | Performer | Completion condition |
| --- | --- | --- | --- |
| [Preparation](#preparation) | Gather MFA devices and so on | Human | All 5 items are in hand |
| [Account preparation](#account-preparation) (1-0 to 2-4) | Initial account settings, temporary IAM user, `aws login`, contacts, Cost Explorer, tag on the existing anomaly detection | root, temporary IAM user | `make setup-bootstrap-check-account` reports `NG 0 件`, and the [3 visual checks](#2-3-check-the-account-preparation) hold |
| [Stage 1](#stage-1-create-the-state-bucket) | Create the state Bucket with the CLI | Temporary IAM user | `make setup-bootstrap-verify PROFILE=tabp-bootstrap STAGE=stage1` reports `NG 0 件` |
| [Stage 2](#stage-2-reconcile-with-a-plan) | Import into Terraform and compare the plan with the expected values | Temporary IAM user | `make bootstrap-check-plan` reports `不足 0 件、余剰 0 件`, and `make setup-bootstrap-verify PROFILE=tabp-bootstrap STAGE=before-apply` reports `NG 0 件` |
| [Stage 3](#stage-3-prepare-the-input-values) | Enter your repository's values and open a Pull Request | Temporary IAM user | `sub` is in the immutable form, and `make bootstrap-check-plan` matches on the Pull Request's commit |
| [Stage 4](#stage-4-apply-from-local) | Apply the Pull Request's commit from local, then merge | Temporary IAM user, administrator | The plan shows `No changes.`, `stage4` and `permissions` of `make setup-bootstrap-verify` report `NG 0 件`, the CI plan shows no changes, and the record is in the Pull Request |
| [Stage 5](#stage-5-move-to-ci-apply) | Have CI apply all later changes | Administrator, CI | All of the [stage 5 success conditions](#stage-5-success-conditions) hold |
| [Deletion](#delete-the-temporary-iam-user) | Delete the temporary IAM user | root | The Credential report's IAM users are only the two break-glass users, and root has no access keys and MFA enabled. The deletion record is written in the issue |

- Work from top to bottom. Do not move to the next work until the previous work's completion condition holds
- The result of 2-2, and 2-4, become available on the next day or later. You may proceed to stage 1 while waiting. Finish 2-4 before the apply that places finops in the management account's workload root
- Do not delete the temporary IAM user until stage 5 succeeds
- After stage 5, do 3.2 onward of the [organization-baseline runbook](organization-baseline.md)
- The [member account bootstrap runbook](member-bootstrap.md) places `state-backend` and `deployment-identity` for member accounts

## 4. Procedure

Console labels follow the English UI.

### Preparation

- [ ] Two MFA devices (for example, two security keys, or one security key plus an authenticator app). If root and the temporary IAM user use different MFA, add those as well
- [ ] Root's email address and password (password manager)
- [ ] A strong generated password for the temporary IAM user
- [ ] AWS CLI 2.32.0 or later (`aws --version`). The repository's `make setup-host-tools-install` installs AWS CLI and Terraform when they are absent, verifying them against the checksums in `mise.lock` (it does not re-verify an already installed version. On an Intel Mac nothing is installed, because `mise.lock` has no entry for it. [README](../../README.md) "Usage")
- [ ] A phone number you can keep receiving on (registered as the primary contact)

### Account preparation

Do 1-0 through 1-5 in a row as root, and 2-0a onward as the temporary IAM user. The final step 2-3 checks all the settings at once. Do 1-0 through 1-5 in the console. Root has no access keys (removed in 1-4), so root's credentials cannot be used from the CLI.

#### 1-0. Move to the Paid Plan (root)

Not needed if you chose the Paid plan at creation.

1. In the [AWS console](https://console.aws.amazon.com/), choose "Root user" and sign in as root
2. Open [Upgrade plan](https://console.aws.amazon.com/billing/home?#/freetier/upgrade) and press "Upgrade account"

#### 1-1. Register two or more MFA devices for root (root)

1. Account name at the top right → "Security credentials" → "Assign MFA device", and register the first device
2. Register the second device the same way (if asked to re-authenticate, authenticate with the first device)

#### 1-2. Enable IAM access to Billing (root)

1. Account name at the top right → open "Account" ([Billing Account page](https://console.aws.amazon.com/billing/home#/account))
2. "IAM user and role access to Billing information" → "Edit" → check "Activate IAM Access" → "Update"

#### 1-3. Create the temporary IAM user (root)

| Item | Setting |
| --- | --- |
| User name | A name that shows it is temporary (note it down; stage 3 uses it) |
| path | Do not specify |
| Policies (attached directly) | Only the two: AdministratorAccess and SignInLocalDevelopmentAccess |
| Console access | Enabled (Custom password) |
| MFA | Register |
| Access keys | Do not create |

Attaching AWS managed policies to this user is outside the scope of [ADR-0301](../adr/0301-least-privilege-policy.md) decisions 8 and 10, and the user is deleted after bootstrap.

1. IAM console → "Users" → "Create user"
2. Enter the user name, choose "Provide user access to the AWS Management Console" → "I want to create an IAM user" → "Custom password", and enter the password
3. Under "Attach policies directly", check the two from the table above and press "Create user"
4. Note down the displayed sign-in URL
5. Register MFA on the user's "Security credentials" tab (the user may also register it themselves in 2-0a)

#### 1-4. Delete root's access keys (root)

Account name at the top right → if "Access keys" under "Security credentials" has a key, delete it with "Actions" → "Deactivate" → "Delete".

#### 1-5. Sign out of root (root)

Account name at the top right → "Sign out". Store root's password and MFA devices in separate places.

#### 2-0a. First sign-in

Sign in as the temporary IAM user from the URL noted in 1-3. If MFA is not registered, register it with "Security credentials" → "Assign MFA device", and sign in again with MFA.

#### 2-0b. Create the profile for aws login

| Target | Required version |
| --- | --- |
| AWS CLI | 2.32.0 or later |
| Terraform | 1.15.0 or later |

Terraform 1.15.0 is the version whose S3 backend can read `aws login` credentials. The lower bound `>= 1.15.0` of `required_version` in the env identity roots and workload roots carries this condition as a precondition for running the roots ([ADR-0205](../adr/0205-module-dependency-policy.md) decision 8).

1. Confirm with `aws --version` and `terraform version` that the table above is satisfied
2. Confirm with `env | grep AWS_` that `AWS_ACCESS_KEY_ID` and `AWS_SECRET_ACCESS_KEY` are not set (if set, they take precedence over `AWS_PROFILE`)
3. Run `make setup-aws-login` and enter `ap-northeast-1` as the region
4. In the browser, choose the temporary IAM user's session. **Do not choose the root session**

It is done when the following block exists in `~/.aws/config`. When the credentials expire (at most 12 hours), run `make setup-aws-login` again.

```ini
[profile tabp-bootstrap]
login_session = arn:aws:iam::<アカウントID>:user/<一時IAMユーザー名>
region = ap-northeast-1
```

Run Terraform through a `make` target or exactly as the commands in this document. Both remove the environment variables that change the credentials or terraform's behavior (the canonical list is `env-unset` in `scripts/aws/tf-local`), and keep the CLI configuration unread with `TF_CLI_CONFIG_FILE=/dev/null` (this prevents `dev_overrides` from swapping providers without verifying the lock's hashes). When typing AWS CLI directly, add `AWS_PROFILE=tabp-bootstrap`.

#### 2-0c. At the end of each day's work

```bash
aws logout --profile tabp-bootstrap
```

#### 2-1. Register the contacts

Use `make setup-bootstrap-contacts` to enter and place the following. It writes only what differs from the current contacts, writes only after receiving the project name as input, and reads back to confirm. The entered values are not put on arguments; they are passed to aws through a temporary file only the owner can read.

- Primary contact: name, address, phone number (used for identity verification when root's MFA is lost, so get the phone number right. Start with `+` and the country code, with no spaces)
- Alternate contacts: the three kinds Billing / Operations / Security. From the second one on, leaving the name empty makes it the same as the previous one

#### 2-2. Enable Cost Explorer

Billing and Cost Management console → "Cost Explorer" → press "Launch Cost Explorer". Cost Explorer cannot be enabled through the API (AWS documentation), so do it in the console.

#### 2-3. Check the account preparation

1. Run the following

   ```bash
   make setup-bootstrap-check-account
   ```

   For an NG annotated with `呼び出しが失敗`, look at the attached error and check the credentials (`make setup-aws-login`). For any other NG, redo the corresponding work (the number at the start of the line). If the 2-2 line is NG, run it again the next day. The 2-4 line stays NG until you do 2-4. If every line other than 2-4 is ok, proceed to 2-4.

2. Check in the console the following 3 points the command cannot see
   - Root's "Security credentials" MFA list has two or more devices (1-1)
   - The temporary IAM user can open the Billing and Cost Management screens (1-2)
   - From the next day on, Cost Explorer shows the current month's data, and the Cost Anomaly Detection notification email is the intended address (2-2)

#### 2-4. Tag the existing anomaly detection

Add the tag `tabp:bootstrap` to the AWS services monitor AWS created in 2-2 and to its email subscription. The inline policy of the CI apply role places a Deny that refuses changing or deleting the monitor and subscription carrying this tag ([deployment-identity/ADR-0201](../../usecases/deployment-identity/docs/adr/0201-enumerated-permissions.md) decision 13). Do this after the 2-2 line of `make setup-bootstrap-check-account` in 2-3 becomes ok.

1. Add the tag with `make setup-bootstrap-anomaly-tag`. Unless there is exactly one monitor and exactly one subscription, it stops without writing. The tag key is built from the project value

2. Check

   ```bash
   make setup-bootstrap-check-account
   ```

   It is done when the last line is `NG 0 件`

#### 2-5. Place the member account emails

The stage 4 apply also creates the member accounts (security, log-archive, dev, stg, prd). While `env/admin/identity` calls the module of a member account under bootstrap ([member account bootstrap runbook](member-bootstrap.md)), stages 2-4 of a new account cannot be done. This is because it reads the ID of an account that has no provider yet ([ADR-0602](../adr/0602-bootstrap-and-ci-authentication.md) decision 8). The last check line of `make setup-bootstrap-check-account` (`段2-4 の前提 …`) confirms the tree is not in that period. The stage 2 plan reads those emails from a management account parameter, so it fails if the parameter is absent. Do steps 1-3 of the [organization-baseline runbook](organization-baseline.md#38-create-member-accounts).

### Stage 1. Create the state Bucket

Run the following in bash (if you use fish or another shell, start `bash` first).

> **Important**: Do not add tags. Do not set encryption, Bucket Policy, or lifecycle with the CLI either (Terraform creates them in stage 4).

1. Prepare the variables. Stages 2 through 5 also use this block. Run it again whenever you reopen the shell

   ```bash
   export AWS_PROFILE=tabp-bootstrap
   REGION=ap-northeast-1
   ACCOUNT_ID=$(aws sts get-caller-identity --region "$REGION" --query Account --output text)
   if [[ $ACCOUNT_ID =~ ^[0-9]{12}$ ]]; then BUCKET="tabp-admin-tfstate-${ACCOUNT_ID}-${REGION}-an"; echo "$BUCKET"; else unset BUCKET; echo "ACCOUNT_ID が12桁ではありません: '$ACCOUNT_ID'" >&2; fi
   unset_env=$(env | grep -oE '^((AWS_|TF_CLI_ARGS|TF_VAR_|TF_LOG)[A-Za-z0-9_]*|TF_WORKSPACE|TF_DATA_DIR|TF_CLI_CONFIG_FILE|TF_REATTACH_PROVIDERS|ACTIONS_ID_TOKEN_REQUEST_URL|ACTIONS_ID_TOKEN_REQUEST_TOKEN)=' | sed 's/=$//; s/^/-u /')
   ```

   Move on when the Bucket name is displayed. If an error appears, redo `make setup-aws-login` and run this block again.

2. Create the Bucket, and set the Public Access Block and versioning

   ```bash
   aws s3api create-bucket --bucket "$BUCKET" --region "$REGION" \
     --bucket-namespace account-regional \
     --create-bucket-configuration "LocationConstraint=${REGION}" \
     --object-ownership BucketOwnerEnforced
   aws s3api put-public-access-block --bucket "$BUCKET" --expected-bucket-owner "$ACCOUNT_ID" \
     --public-access-block-configuration BlockPublicAcls=true,IgnorePublicAcls=true,BlockPublicPolicy=true,RestrictPublicBuckets=true
   aws s3api put-bucket-versioning --bucket "$BUCKET" --expected-bucket-owner "$ACCOUNT_ID" \
     --versioning-configuration Status=Enabled
   ```

3. Check

   ```bash
   make setup-bootstrap-verify PROFILE=tabp-bootstrap STAGE=stage1
   ```

   It is done when the last line is `NG 0 件`. If there is an NG, go to [Troubleshooting](#ng-in-stage-1).

### Stage 2. Reconcile with a plan

> **Important**: Do not apply in stage 2.

Before the first plan, set `identity_center_enabled` in the `locals` of `env/admin/identity/main.tf` to `false` (the `identity_center` of `module "organization_baseline"` becomes `null`) and commit it. At the same time, return the ops-migrate role to the stage 1 declaration (set `ops_ledger_key_lookup` of the identity roots other than log-archive to `false`, and set the three ops kinds in the CI entry registry to `DeniedAfterStage2`. The log-archive ledger key does not exist yet, so with the stage 2 declaration it fails on reading the ledger key. Return to stage 2 with 3.3 of the [ops-ledger runbook](ops-ledger.md)). Do not change any other line. While `identity_center` is null, the values passed are also null. Include this commit in the stage 3 Pull Request. IAM Identity Center can only be enabled after the organization exists, and with `identity_center` present the plan of stages 2-4 fails because it cannot read the Identity Center instance. Enable Identity Center after stage 5 with 3.3 of the [organization-baseline runbook](organization-baseline.md#33-enable-identity-center), and revert in its step 7.

1. Run init. Add `TF_LOCAL_MISSING_STATE_KEY=sse-s3` to the `make` of stages 2 through 4

   ```bash
   TF_LOCAL_MISSING_STATE_KEY=sse-s3 make setup-bootstrap-admin-identity-init
   ```

2. Save the plan, compare it with the expected values, and delete the plan file. Do this in the shell where you ran the block of [stage 1, step 1](#stage-1-create-the-state-bucket)

   ```bash
   : "${unset_env:?段1 の手順1 のブロックを先に実行する}" &&
     rm -f tmp/plan/admin-identity.tfplan &&
     (umask 077 && mkdir -p tmp/plan && env $unset_env AWS_PROFILE=tabp-bootstrap TF_CLI_CONFIG_FILE=/dev/null AWS_EC2_METADATA_DISABLED=true CHECKPOINT_DISABLE=1 \
       terraform -chdir=env/admin/identity plan -lock=false -input=false -out="$PWD/tmp/plan/admin-identity.tfplan") &&
     make bootstrap-check-plan PLAN=tmp/plan/admin-identity.tfplan
   rm -f tmp/plan/admin-identity.tfplan
   ```

   Move on when the last line is `# 結果: 不足 0 件、余剰 0 件` and the `# commit:` line does not contain `未コミットの変更あり`. The expected values are in [`check-plan.expected`](scripts/check-plan.expected). If there is an NG line, go to [Troubleshooting](#stage-2-plan-does-not-match).

   > **Important**: The first time you use `make bootstrap-check-plan` on a real plan, also compare by eye the lists of imports and additions in the plan output (what `terraform plan` displayed) against `check-plan.expected`. If the two verdicts disagree, stop and record it in the Pull Request.

3. Confirm that what stage 4 creates does not exist yet

   ```bash
   make setup-bootstrap-verify PROFILE=tabp-bootstrap STAGE=before-apply
   ```

   It is done when the last line is `NG 0 件` and the exit code is 0. If there is an NG, **do not proceed to stage 3 until you confirm who placed it and why**.

4. Put the output of `make bootstrap-check-plan` in the Pull Request (account IDs are masked. However, lines of `terraform show`'s own errors are not masked, so check before pasting)

### Stage 3. Prepare the input values

Edit `env/<env>/identity/main.tf`.

1. Set the four `github` values to your repository's. Get the IDs with the following

   ```bash
   gh api repos/<owner>/<repo> --jq '.owner.id, .id'
   ```

2. Check the form of the OIDC `sub`

   ```bash
   gh api repos/<owner>/<repo>/actions/oidc/customization/sub
   ```

   `use_immutable_subject` must be `true`, and `sub_claim_prefix` must be `repo:<owner>@<owner_id>/<repo>@<repo_id>`. If it is `false`, **do not proceed** (unsupported in [`usecases/deployment-identity/README.md`](../../usecases/deployment-identity/README.md)).

3. Set `bootstrap_executor_user_name` in the `locals` of `env/admin/identity/main.tf` to `"<temporary-iam-user-name>"`. The same value is passed to `module "state_backend"` and `module "organization_baseline"`. Return it to `null` in the first stage 5 change ([state-backend/ADR-0104](../../usecases/state-backend/docs/adr/0104-state-object-write-deny.md) decision 7, [organization-baseline/ADR-0102](../../usecases/organization-baseline/docs/adr/0102-ec2-account-status-report.md) decision 3)

4. Of the conditional expected-value files, delete those whose condition does not hold. `make check-plan-expected` reads every one present, added to [`scripts/check-plan.expected`](scripts/check-plan.expected)
   - If the input `identity_center` of `module "organization_baseline"` is `null`, [`scripts/check-plan-identity-center.expected`](scripts/check-plan-identity-center.expected)

5. Commit this change, open a Pull Request, and redo steps 1 and 2 of stage 2 on that commit. It is done when `make bootstrap-check-plan` matches and the `# commit:` line shows that commit

### Stage 4. Apply from local

Stage 4 is the exception of ADR-0602 decisions 9 and 10. Apply from the commit of the stage 3 Pull Request, and leave the record in the Pull Request. Run the following in the same bash as stage 1.

#### Pre-apply preparation

**What the administrator does beforehand**: On a local checkout of the default branch, do the following in order.

- Confirm that the default branch is a release line (starting with `release/`). `make setup-repo` has created the first release line and made it the default. `admin` is created from the head of the default branch, and while the default branch is not a release line, promotion to `admin` is impossible

  ```bash
  gh repo view --json defaultBranchRef --jq .defaultBranchRef.name
  ```

- Apply the environments from the declaration. The apply and lock-release environments allow only the deploy branch `admin`. Do this before creating `admin` next

  ```bash
  make setup-environments-apply
  ```

- Create the deploy branch `admin` from the head of the default branch. It fails if it already exists. While `admin` does not exist, whoever creates a branch of that name reaches the apply environments, so create it before the stage 4 apply

  ```bash
  make setup-deploy-branch-create DEPLOY_ENV=admin
  ```

  The creating push starts `terraform-apply.yaml`. That run fails at the `Refuse stale commits` step of `apply-admin-identity` because the secret is absent (the apply secrets are placed in stage 5, and the CI role does not exist until the stage 4 apply). This red is expected. **Do not re-run this run**. A re-run tries to apply the commit at creation time. The first apply of `admin` is done by the run of merging the first Pull Request from the release line to `admin` in stage 5

- Place the secret `AWS_ACCOUNT_ID` (value: the management account ID) in `admin-plan`. With the temporary IAM user's credentials (`make setup-aws-login`), it reads the management account ID and passes it to gh's standard input. The value appears neither on screen nor in arguments. `REPO` is this repository where the secret goes (`<owner>/<repo>`), and it is shown as the destination before confirmation. It does not write a secret that already exists; add `REPLACE=1` only to re-place it

  ```bash
  make setup-bootstrap-env-secrets ENVIRONMENTS=admin-plan REPO=<owner>/<リポジトリ>
  ```

1. Check out the Pull Request's head. Confirm `git status` is empty, and note down `git rev-parse HEAD`

2. Run the block of [stage 1, step 1](#stage-1-create-the-state-bucket)

3. Confirm that what will be created does not exist yet and that the deploy branch `admin` exists

   ```bash
   make setup-bootstrap-verify PROFILE=tabp-bootstrap STAGE=before-apply
   make deploy-branch-exists DEPLOY_ENV=admin
   ```

   Move on when `setup-bootstrap-verify` reports `NG 0 件` with exit code 0 and `deploy-branch-exists` exits 0. If `setup-bootstrap-verify` has an NG, **stop** and confirm who created it and why. Do not take it in with `import`. However, as in the Chatbot and GuardDuty service-linked role rows of [Troubleshooting](#troubleshooting), after stacking the commit that imports a role whose retrieval succeeded and whose expected ARN and path you confirmed, only the NG of that row whose current reason is `エラーが返らなかった` may remain. For any other reason (`NoSuchEntity ではないエラー` and so on), stop. For the GuardDuty role, additionally confirm in the stage 2 plan that it is an import only with 0 updates before proceeding. If `deploy-branch-exists` fails, do not apply; return to creating `admin` in [Pre-apply preparation](#pre-apply-preparation).

#### Plan and approval

4. Run init, save the plan, and compare it with the expected values

   ```bash
   : "${unset_env:?段1 の手順1 のブロックを先に実行する}" &&
     rm -f tmp/plan/admin-identity.tfplan &&
     env $unset_env AWS_PROFILE=tabp-bootstrap TF_CLI_CONFIG_FILE=/dev/null AWS_EC2_METADATA_DISABLED=true CHECKPOINT_DISABLE=1 \
       terraform -chdir=env/admin/identity init -input=false -lockfile=readonly -backend-config="bucket=${BUCKET}" &&
     (umask 077 && mkdir -p tmp/plan && env $unset_env AWS_PROFILE=tabp-bootstrap TF_CLI_CONFIG_FILE=/dev/null AWS_EC2_METADATA_DISABLED=true CHECKPOINT_DISABLE=1 \
       terraform -chdir=env/admin/identity plan -lock=false -input=false -out="$PWD/tmp/plan/admin-identity.tfplan") &&
     make bootstrap-check-plan PLAN=tmp/plan/admin-identity.tfplan
   ```

   If it reports `不足 0 件、余剰 0 件`, the `# commit:` line shows the commit noted in step 1, and there is no `未コミットの変更あり`, put that output in the Pull Request and move on (ADR-0602 decision 10). If any of these differs, do not apply; delete the plan file with `rm -f tmp/plan/admin-identity.tfplan` and fix the cause.

5. Confirm that all of the following hold. If not, **do not apply**, and delete the plan file with `rm -f tmp/plan/admin-identity.tfplan`
   - On the commit of step 1, the required checks other than plan have succeeded
   - If the protection settings require approvers, approval has been obtained

#### Apply and verification

6. Right before the apply, check once more

   ```bash
   make setup-bootstrap-verify PROFILE=tabp-bootstrap STAGE=before-apply
   ```

   Move on on `NG 0 件` with exit code 0. If there is an NG, stop (if in the middle of a retry, go to [Troubleshooting](#stage-4-apply-failed)). Only the NGs of the Chatbot and GuardDuty service-linked role rows with a stacked import commit, whose current reason is `エラーが返らなかった`, may remain. For any other reason, stop. In that case, for each such role, check separately by whether its address is in the state before moving on (regardless of whether the stage 4 apply failed before or after the import). Check whether it is in the state by typing `terraform -chdir=env/admin/identity state show '<address>'` with the same environment settings as step 4 (`env $unset_env AWS_PROFILE=tabp-bootstrap TF_CLI_CONFIG_FILE=/dev/null AWS_EC2_METADATA_DISABLED=true CHECKPOINT_DISABLE=1`). If it is not in the state, the role must be `import` only in this stage's plan, with 0 updates for the GuardDuty role. If it is in the state, the `arn` and `path` of `state show` must be the expected ARN and path, and this stage's plan must have no change to the role.

7. Apply, and delete the plan file. Do not add `-lock=false` to the apply (it takes the lock. ADR-0604 decision 8)

   ```bash
   env $unset_env AWS_PROFILE=tabp-bootstrap TF_CLI_CONFIG_FILE=/dev/null AWS_EC2_METADATA_DISABLED=true CHECKPOINT_DISABLE=1 \
     terraform -chdir=env/admin/identity apply -input=false "$PWD/tmp/plan/admin-identity.tfplan"
   rm -f "$PWD/tmp/plan/admin-identity.tfplan"
   ```

   If it fails, go to [Troubleshooting](#stage-4-apply-failed).

   This apply stops at creating the StackSet (`aws_cloudformation_stack_set`) and at sharing the list of account IDs with the organization (`aws_ram_principal_association`). Trusted access for the organization and RAM sharing with the organization cannot be enabled until the organization exists, and without them the StackSet cannot be created and the organization cannot be a sharing destination. The organization and the other resources are created, and the StackSet and the sharing destination are not left in the state. For the same reason, the delegated administrator registrations of CloudTrail, AWS Config, and IAM Access Analyzer also fail for lack of trusted access. When it stops, enable trusted access with 3.5 and 3.9 and RAM sharing with the organization with 3.11 of the [organization-baseline runbook](organization-baseline.md), and redo from step 4 following [Troubleshooting](#stage-4-apply-failed).

8. Check what was created. The first line deletes only the saved copy of the backend configuration (the state is not deleted). Do not add `TF_LOCAL_MISSING_STATE_KEY`

   ```bash
   rm -f env/admin/identity/.terraform/terraform.tfstate
   make setup-bootstrap-admin-identity-plan
   make setup-bootstrap-verify PROFILE=tabp-bootstrap STAGE=stage4 BOOTSTRAP_EXECUTOR=<一時 IAM user の名前>
   ```

   If you left `bootstrap_executor_user_name` as `null` in stage 3, run the third line without `BOOTSTRAP_EXECUTOR=`.

   Move on when the plan shows `No changes.` and `make setup-bootstrap-verify PROFILE=tabp-bootstrap STAGE=stage4` reports `NG 0 件` with exit code 0. If either differs, record the output in the Pull Request and **stop**.

9. Check the role's permissions

   ```bash
   make setup-bootstrap-verify PROFILE=tabp-bootstrap STAGE=permissions
   ```

   Move on on `NG 0 件` with exit code 0. When a result line carries `（確かめていない区分 k）`, run it again after the apply that creates and attaches the policy the output's note names. If there is an NG, record the output in the Pull Request and **stop**. The permissions checked are in [deployment-identity/ADR-0201](../../usecases/deployment-identity/docs/adr/0201-enumerated-permissions.md), and what this check cannot detect is in [`usecases/deployment-identity/README.md`](../../usecases/deployment-identity/README.md).

#### Record and merge

10. Write the execution record in the Pull Request body: executor (the temporary IAM user), date and time, target account, applied commit, and the output of steps 8 and 9. Mask the account ID

11. Merge after the Pull Request's CI plan (for a Pull Request to the release line, `admin-identity` of `terraform-plan.yaml`, which the gate calls through `call-terraform-plan-admin`) shows no changes. If it does not show no changes, do not merge

### Stage 5. Move to CI apply

Changes after stage 4 are applied by CI (`apply-admin-identity` of `terraform-apply.yaml`) when merged into the release line and when the Pull Request from the release line to the deploy branch `admin` (promotion) is merged. Merging into the release line alone does not apply. **Humans do not apply.** The job rules are in "Apply job" of [`.github/workflows/README.md`](../../.github/workflows/README.md#apply-job). Use the temporary IAM user's commands after running the block of [stage 1, step 1](#stage-1-create-the-state-bucket).

Stage 5 consists of three phases.

| Phase | Steps | Completion condition |
| --- | --- | --- |
| [Enable CI apply](#enable-ci-apply) | 1, 2 | The run of merging the first Pull Request from the release line to `admin` is green, and `apply-admin-identity` reports `No changes.` |
| [Apply the stage 5 changes](#apply-the-stage-5-changes) | 3, 4 | The re-run after each change reports `No changes.` |
| [Prepare and try lock release](#prepare-and-try-lock-release) | 5, 6 | `Terraform Unlock` releases the lock `Terraform Lock Hold` left, and the following apply run is green with `No changes.` |

> **Important**: Promote to `admin` the change that denies the temporary IAM user's writes (the change that returns the stage 3 `bootstrap_executor_user_name` to `null`, which removes the state Bucket write exception and the naming of the administrator of the EC2 account status report key. In an account that did not set it, the change that adds the write denial) only after finishing steps 5 and 6.

#### Enable CI apply

1. The administrator, on a local checkout of the default branch, does the following in order
   1. Re-apply the environments from the declaration. If they were applied in [Pre-apply preparation](#pre-apply-preparation) of stage 4 and the declaration has changed since, this aligns the actual state to the declaration

      ```bash
      make setup-environments-apply
      ```

   2. Place the secrets (value: the management account ID). `admin-apply` and `admin-unlock` are read by the workload root's apply and lock-release jobs

      ```bash
      make setup-bootstrap-env-secrets ENVIRONMENTS=admin-apply-identity,admin-apply,admin-unlock REPO=<owner>/<リポジトリ>
      ```

   3. Authorize the Slack workspace in the management account, and have the change that writes the team ID and channel ID into `env/admin/main.tf` merged into the release line beforehand. This is because the first run applies the workload root. The procedure is in [`ops-notification.md`](ops-notification.md)

2. Open the first Pull Request from the release line to `admin`, and merge it after the required checks, including `deploy-source-check-admin`, plan, and `line-gate`, turn green (the same operation as item 2 of step 3 in [Apply the stage 5 changes](#apply-the-stage-5-changes)). Treat the run of that merge as the first run of `admin`, and confirm all of the following. The run of the push that created `admin` in the stage 4 preparation (the one that failed for lack of the secret) does not count. Leave the run URL in the issue (do not include the account ID)
   - `apply-infra-code-gate`, `apply-resource-order-check`, `apply-layer-check`, `apply-root-check`, `apply-admin-identity`, and `apply-admin-workload` are green
   - The plan summary in the log of `apply-admin-identity` is `No changes.`. `apply-admin-workload` creates the workload root's resources
   - There are no Policy violations
   - The `OIDC の sub` line ends with `:environment:admin-apply-identity` for `apply-admin-identity` and with `:environment:admin-apply` for `apply-admin-workload`

#### Apply the stage 5 changes

The targets are the changes in the stage 5 row of [`usecases/state-backend/README.md`](../../usecases/state-backend/README.md).

3. Apply the changes one at a time. For each one, do the following
   1. Merge the change's Pull Request into the release line
   2. Open a Pull Request from the release line to `admin`. Merge it after the required checks, including `deploy-source-check-admin`, plan, and `line-gate`, turn green, and wait for the CI apply of `admin` to turn green

      ```bash
      gh pr create --base admin --head release/vX.Y.Z --fill
      ```

   3. Before the next promotion, "Re-run all jobs" on that `admin` apply run in the Actions screen
   4. Confirm that the plan summary in the re-run's log is `No changes.`, and record the run URL in the Pull Request

   If it is not `No changes.`, record the summary and the run URL in the Pull Request and **stop**.

   > **Important**: Do not promote the next change before confirming `No changes.` in item 4.

4. In a change that adds permissions, add the added Actions and their expected verdicts to `permissionSections` of `scripts/aws/bootstrap-check` in the same change. For an Action with a Condition, give the condition keys in the `simCtx` context. Give condition keys that take a list (type `ArrayOfString` in the Service Authorization Reference) as `stringList` with `ctxList`. CI's `plan-admin-identity` evaluates the Pull Request's plan documents with the same table, while here the attached policies are evaluated. Run it after the apply

   ```bash
   make setup-bootstrap-verify PROFILE=tabp-bootstrap STAGE=permissions
   ```

   Confirm `NG 0 件` with exit code 0, and record the output in the Pull Request.

   In a change that alters the Bucket Policy of the two output Buckets ([state-backend/ADR-0201](../../usecases/state-backend/docs/adr/0201-plan-output-bucket.md) decision 8), **before** merging the Pull Request to `admin`, run `make tf-policy` on that commit, then evaluate the reference plan documents with the real account's role. If a wrong document is applied, the plan job cannot place the full text, and the promotion that fixes it cannot be merged either. After the apply, run it without passing `POLICY_SOURCE` to evaluate the document attached to the Bucket

   ```bash
   make setup-bootstrap-verify PROFILE=tabp-bootstrap STAGE=output-policy POLICY_SOURCE=reference
   ```

   The reference plan is read from where `make tf-policy` places its output. If its `plans.txt` has no state-backend plan (`make tf-policy` was not run, or the state-backend plan failed), it reports NG without evaluating.

   Confirm `NG 0 件` with exit code 0, and record the output in the Pull Request. If not, do not merge.

#### Read the plan of a promotion Pull Request

Read the plan counts and the changing resources of a promotion Pull Request through the following entry point. `<PR>` is the Pull Request number, and `<check>` is the name of the job that runs the plan itself (`run-plan-admin-identity`, `run-plan-<env>-workload`, and so on). The required `plan-<env>-<root>` only judges the success of the main job and does not carry the plan lines ("plan の job" of `.github/workflows/README.md`). From the main job's log, it prints the `変わる resource（<件数> 件）:` line, the lines of addresses and operations (`create`, `update`, `replace`, and so on), and the `Plan: <n> to import, <n> to add, <n> to change, <n> to destroy.` line. With no changes, it prints the two lines `変わる resource はありません` and `No changes.`. If the lines are not found, it ends in failure.

```bash
make pr-plan PR=<PR> CHECK=<check>
```

#### Prepare and try lock release

5. **Before merging** the Pull Request that adds the lock-release workflow (`terraform-unlock.yaml`), the administrator runs the following on a local checkout of that branch

   ```bash
   make setup-environments-apply
   make setup-bootstrap-env-secrets ENVIRONMENTS=admin-unlock-identity REPO=<owner>/<リポジトリ>
   ```

   You may confirm with `make repo-settings-drift` that the declaration and the actual state match.

6. Leave one lock each on the identity root and the workload root with `Terraform Lock Hold`, and release them with `Terraform Unlock`. Cancelling an apply run in the Actions screen leaves no lock (terraform releases the lock on the cancellation signal before stopping)
   1. Confirm that no `Terraform Apply` run is running or waiting on `admin`. A waiting apply run is replaced by the next start, does not run, and sends no notification

      ```bash
      gh run list --workflow terraform-apply.yaml --branch admin --limit 5
      ```

   2. Start `Terraform Lock Hold` from `admin`, and confirm all of the following

      ```bash
      gh workflow run terraform-lock-hold.yaml --ref admin
      ```

      - The run is green
      - The logs of `hold-admin-identity` and `hold-admin-workload` show the lock ID, `Operation=OperationTypePlan`, the version ID, and the line `Terraform Unlock が消せるのは <時刻> より後`
      - The `OIDC の sub` line ends with `:environment:admin-apply-identity` for `hold-admin-identity` and with `:environment:admin-apply` for `hold-admin-workload`
   3. Confirm with the temporary IAM user that the lock files exist

      ```bash
      aws s3api list-objects-v2 --bucket "$BUCKET" --expected-bucket-owner "$ACCOUNT_ID" --prefix identity/terraform.tfstate.tflock
      aws s3api list-objects-v2 --bucket "$BUCKET" --expected-bucket-owner "$ACCOUNT_ID" --prefix workload/terraform.tfstate.tflock
      ```

   4. Wait until the later of the times in the logs of item 2 has passed. If an `admin` apply starts in the meantime, it fails on acquiring the lock and a notification arrives
   5. Start `Terraform Unlock` from `admin`, and confirm all of the following

      ```bash
      gh workflow run terraform-unlock.yaml --ref admin
      ```

      - The run is green
      - The logs of `unlock-admin-identity` and `unlock-admin-workload` show the same lock ID as item 2, the elapsed minutes, the version ID of the deleted lock, and the version ID of the delete marker
      - The `OIDC の sub` line ends with `:environment:admin-unlock-identity` for `unlock-admin-identity` and with `:environment:admin-unlock` for `unlock-admin-workload`
      - The command of item 3 returns no lock file
   6. Re-run the latest `admin` apply run with "Re-run all jobs", and confirm it is green with the plan summary `No changes.`. If a run failed on the lock during item 4, re-run it as well. Confirm that the apply of the head commit of `admin` is green
   7. Record the results and the run URLs in the Pull Request (do not include the account ID)

   If item 2 fails with `lock が残りませんでした` or `lock を取った後の行を出さずに終わりました`, confirm with item 3 that there is no lock, then start item 2 again. If item 2 fails at a step after taking the lock, check with item 3 whether a lock exists, and if it does, proceed to item 4. If item 5 fails, [delete the lock file with the temporary IAM user](#delete-the-lock-file-with-the-temporary-iam-user), record it in the Pull Request, and **stop**.

#### Stage 5 success conditions

Stage 5 succeeds when all of the following hold. If any does not hold, record the output in the Pull Request and **stop**.

| # | State achieved | How to check |
| --- | --- | --- |
| 1 | All stage 5 changes are applied, and the plan after each shows no changes | Step 3 |
| 2 | Before the writes were denied, `Terraform Unlock` could release a lock | Step 6 |
| 3 | The three Buckets and the state are encrypted with the state key, and no IAM user is in the Bucket Policy exceptions | After the apply of the stage 5 changes, `make setup-bootstrap-verify PROFILE=tabp-bootstrap STAGE=stage5` reports `NG 0 件` with exit code 0 |
| 4 | The temporary IAM user's writes are refused by the Bucket Policy | The command below |
| 5 | Under the write denial, `Terraform Unlock` can read the state with no lock | The check below |

Condition 4: After the write denial, run the following as the temporary IAM user (the key does not exist, so nothing is deleted). `AccessDenied` must be returned, with a message ending in `with an explicit deny in a resource-based policy`. Do not substitute `put-object`.

```sh
aws s3api delete-object --bucket "$BUCKET" --expected-bucket-owner "$ACCOUNT_ID" --key "verify/$(date -u +%Y%m%dT%H%M%SZ)"
```

Condition 5: After the write denial, start `Terraform Unlock` from `admin` (`gh workflow run terraform-unlock.yaml --ref admin`). It must be green, the log must show `✅ lock はありません`, and the `OIDC の sub` line must end with `:environment:admin-unlock-identity`. Record the run URL in the Pull Request (do not include the account ID).

### Delete the temporary IAM user

> **Caution**: Do not delete it until stage 5 succeeds. Until it is deleted, the temporary IAM user can remove the Bucket Policy's write denial. This deletion brings about the state in which the bootstrap executor retains no write permission (ADR-0602 decision 11).

Do not have the temporary IAM user delete itself. If it stops midway, no principal remains that can continue.

1. Run `aws logout --all` locally
2. Delete the `[profile tabp-bootstrap]` block from `~/.aws/config`
3. Sign in **as root**, and "Delete" the temporary IAM user in IAM console → "Users"
4. Get the IAM console → "Credential report"
5. Sign out of root

It is done when the Credential report's IAM users are only the two break-glass users (`break-glass-1` and `break-glass-2`), the root row has no access keys and MFA enabled, and `~/.aws/credentials` has no access key for this account. From now on, do not use the management account's root as the everyday local entry point. 3.12 of the [organization-baseline runbook](organization-baseline.md) owns the everyday entry point.

After enabling IAM Identity Center ([organization-baseline.md](organization-baseline.md) 3.12), also confirm the same state with `make setup-bootstrap-verify PROFILE=<project>-read-only STAGE=iam-users`. It reports `NG 0 件` when the caller is neither an IAM user nor root, the only IAM users are the two break-glass users, neither root nor any user has access keys, and there is no unassigned virtual MFA. The deletion does not wait for this check.

Record the deletion in the issue tracking the bootstrap. The deletion has no Pull Request, so the record goes in the issue. The date, time, and executor of the deletion remain in the management account's CloudTrail Event history, but Event history becomes unreadable after 90 days. Therefore, write it right after the deletion, and add the output of `make setup-bootstrap-verify` after checking.

- Executor (root)
- Date and time
- Target account (write "management account". Do not write the account ID, ARN, or email address)
- Summary of the Credential report (that the two break-glass users exist, the count of other IAM users, whether root has access keys, and that MFA is enabled). User names may contain email addresses, so for users other than the two declared ones write only the count
- Output of `make setup-bootstrap-verify PROFILE=<project>-read-only STAGE=iam-users`

## Troubleshooting

| Symptom | Action |
| --- | --- |
| `ACCOUNT_ID が12桁ではありません`, `アカウント ID が12桁ではありません`, `一時 IAM user の資格情報ではありません`, `AWS_PROFILE が空です` | Redo `make setup-aws-login` and run from a `make` target. Add `PROFILE=` to `make setup-bootstrap-verify`, `make ci-trail`, and `make setup-sso-login` (they have no default profile) |
| `環境に profile を迂回する資格情報の指定が在ります` | Remove the named environment variable, or run from `make setup-bootstrap-check-account` or `make setup-bootstrap-verify` (make removes it) |
| An NG of `make setup-bootstrap-verify` carries a reason such as `（呼び出しが失敗: …）`, `（応答を読めない）`, or `（state の鍵の ARN を読めない）` | The check could not read its precondition. Look at the reason's error, check the credentials and the order of the stages, and redo. An NG with no reason means the expectation and the real environment differ |
| `make setup-bootstrap-check-account` has an NG | On the `段2-4 の前提` line, if the reason is `bootstrapping に立ち上げの中のアカウントが` or `provider … が module の出力`, the tree the repository was cut from is a tree in the middle of a member account bootstrap. Cut again from a tree after the bootstrap was closed ([ADR-0602](../adr/0602-bootstrap-and-ci-authentication.md) decision 8). If it is `bootstrapping が、リストの直書きではない`, read the value of that expression. If it is an empty set, write `[]` literally. If it is a set with elements, it is a tree in the middle of a bootstrap, so cut again as above. If it is not a set, the expression is wrong, so fix it. If it is `module が1つではない（0 個`, the `organization-baseline` call is missing, or its `source` does not point to `../../../usecases/organization-baseline`. If there are two or more, keep only one of the modules the reason lists. For any other reason (unreadable, unreadable as HCL, a file of a form not read, a local of the same name, a source that passes outside the tree), fix the file the reason names. If `呼び出しが失敗` is attached, look at that error and check the credentials. Otherwise, redo the work with the number at the start of the line. If only 2-2, run it again the next day. If only 2-4, do 2-4 |
| In 2-4, the ARNs are not displayed one each, or the 2-4 line of `make setup-bootstrap-check-account` carries `1つではない` | There is no AWS services monitor, there is a monitor of another SERVICE, or the same monitor has another subscription. Stop without deciding which monitor and subscription to tag, and record the lists of "Cost monitors" and "Alert subscriptions" in the console's Cost Anomaly Detection in the Pull Request |
| `make setup-bootstrap-verify PROFILE=tabp-bootstrap STAGE=stage1` of stage 1 has an NG, or the Bucket name or namespace was wrong | [NG in stage 1](#ng-in-stage-1) |
| Terraform cannot read the `aws login` credentials | [Cannot read aws login credentials](#cannot-read-aws-login-credentials) |
| `make bootstrap-check-plan` has an NG | [Stage 2 plan does not match](#stage-2-plan-does-not-match) |
| `make bootstrap-check-plan` ends with `検証できません` | Look at the reason shown. If init has not been done, redo from step 1 of stage 2; if the plan failed, fix the cause and redo step 2 of stage 2 |
| `Chatbot の service-linked role がまだ無い` of `make setup-bootstrap-verify PROFILE=tabp-bootstrap STAGE=before-apply` is NG | Chatbot was used before stage 4, and AWS has created the role. As is, the stage 4 apply fails on the duplicate name. Do not delete the role; stack on the Pull Request a commit that adds an `import` block to `env/admin/identity/imports.tf` (`to` is `module.deployment_identity.module.service_linked_roles.aws_iam_service_linked_role.chatbot[0]`, `id` is `arn:aws:iam::<account-id>:role/aws-service-role/management.chatbot.amazonaws.com/AWSServiceRoleForAWSChatbot`) and changes the line of the same address in [`scripts/check-plan.expected`](scripts/check-plan.expected) from `add` to `import`, then redo from stage 2. Only the NG of this row may remain. After the stage 4 apply, merge in a separate Pull Request the change that reverts the `import` block and the expected-value line ([deployment-identity/ADR-0002](../../usecases/deployment-identity/docs/adr/0002-account-prerequisite-service-linked-roles.md) decision 4) |
| `GuardDuty の service-linked role が無い` of `make setup-bootstrap-verify PROFILE=tabp-bootstrap STAGE=before-apply` is NG, with the reason `NoSuchEntity ではないエラー` | Whether the role exists could not be read. Do not read it as existing, and do not import it. If the reason's error code is `AccessDenied`, check and fix the `iam:GetRole` permission of the stage 4 executor's profile. For another code (`Throttling` and so on), fix according to the displayed cause. When the reason is only `NoSuchEntity ではないエラー` with no code (standard error is not displayed), type `aws iam get-role --role-name AWSServiceRoleForAmazonGuardDuty --profile tabp-bootstrap` again with the same profile as stage 4, check its standard error, and fix that cause. Then type `STAGE=before-apply` again |
| `GuardDuty の service-linked role が無い` of `make setup-bootstrap-verify PROFILE=tabp-bootstrap STAGE=before-apply` is NG, with the reason `エラーが返らなかった` | GuardDuty was enabled in the management account before stage 4, and AWS has created the role. As is, the stage 4 apply fails on the duplicate name. Do not delete the role. First confirm that `aws iam get-role --role-name AWSServiceRoleForAmazonGuardDuty --profile tabp-bootstrap` succeeds, that `Role.Path` is `/aws-service-role/guardduty.amazonaws.com/`, and that `Role.Arn` is the management account's `role/aws-service-role/guardduty.amazonaws.com/AWSServiceRoleForAmazonGuardDuty`. If not, do not import it, and confirm who created it and why. Once confirmed, place `data "aws_partition" "current" {}` and `data "aws_caller_identity" "current" {}` in `env/admin/identity` (the same form as `env/dev/identity/providers.tf`), add an `import` block to `env/admin/identity/imports.tf` (`to` is `module.organization_baseline.module.organization.aws_iam_service_linked_role.guardduty`, `id` is `"arn:${data.aws_partition.current.partition}:iam::${data.aws_caller_identity.current.account_id}:role/aws-service-role/guardduty.amazonaws.com/AWSServiceRoleForAmazonGuardDuty"`. Do not write the account ID), add an override for the import target to `env/admin/identity/tests/imports.tftest.hcl`, and stack on the Pull Request a commit that changes the line of the same address in [`scripts/check-plan.expected`](scripts/check-plan.expected) from `add` to `import`, then redo from stage 2. Confirm in the stage 2 plan that the role is an import only with 0 updates. If an update appears, go to the row below and do not proceed to stage 4. For `STAGE=before-apply` in stages 2 and 4, only the NG of this row may remain. After the stage 4 apply, merge in a separate Pull Request the change that reverts the data sources, the `import` block, the override, and the expected-value line ([organization-baseline/ADR-0101](../../usecases/organization-baseline/docs/adr/0101-organizational-units-and-policies.md) decision 14) |
| In the import plan of the row above, an update (description or tag) appears for the GuardDuty service-linked role | Read loads the existing role's description and tags into the state, and the declaration writes neither. The CI role has no update or tag permission on that role. Do not add a description or tags to the declaration to match (the Unit Test of `internal/organization` pins that it has no tags). Stop without applying, record the differing attributes and values, and the owner decides whether to return the existing role's values to the declaration's form or to make a change that alters the declaration (with an ADR). After returning them, take the stage 2 plan again, and proceed to stage 4 only once it is an import only with 0 updates |
| In stage 2 or 4, "段1 の手順1 のブロックを先に実行する" appears about `unset_env` | Run the block of stage 1, step 1, and redo in the same shell |
| The stage 4 apply failed, or a lock remained | [Stage 4 apply failed](#stage-4-apply-failed) |
| The stage 5 CI apply failed | [Stage 5 CI apply failed](#stage-5-ci-apply-failed) |
| A lock remained in stage 5 | [Lock left in stage 5](#lock-left-in-stage-5) |
| In step 3 of stage 5, the re-run does not report `No changes.` | Record the summary and the run URL in the Pull Request and stop. The re-run has already applied the difference |
| The re-run of step 3 of stage 5 failed because of an old commit | Substitute it by having the CI plan of the next promotion Pull Request show only that change |
| `deploy-source-check-admin` failed on a promotion Pull Request to `admin` | [Stage 5 CI apply failed](#stage-5-ci-apply-failed) |
| `deploy-source-check-<env>` failed with `No rule to make target 'deploy-source-check'` | This job judges with the code of the base commit, so the base does not have this check yet. It happens only on the Pull Request that brings in the change adding the check. If the ruleset's required checks do not include this context, the merge is not blocked, and you may merge. If the required checks include this context, or it appeared even though the base has `make deploy-source-check`, stop |

### NG in stage 1

- NG for Public Access Block, ownership, or versioning: redo `put-public-access-block` and `put-bucket-versioning` of stage 1, step 2. Do not proceed to stage 2 until everything is `ok`
- NG on the encryption lines (`AES256` and the refusal of `SSE-C`): **do not proceed to stage 2; record the output in the Pull Request and stop** (the review conditions of [state-backend/ADR-0101](../../usecases/state-backend/docs/adr/0101-sse-kms-with-state-key.md))
- Wrong name or namespace: while it is empty, delete it with `aws s3api delete-bucket --bucket "$BUCKET"`, and redo stage 1

### Cannot read aws login credentials

Create another profile with the following, and point `AWS_PROFILE` to it. Add `TF_LOCAL_PROFILE=<other-profile>` to `make` (such as `make setup-bootstrap-admin-identity-init` in step 1 of stage 2. `make` variables can be overridden on the command line). For blocks in this document that say `AWS_PROFILE=tabp-bootstrap`, replace `tabp-bootstrap` with the other profile's name when running them.

```ini
credential_process = aws configure export-credentials --profile tabp-bootstrap --format process
```

### Stage 2 plan does not match

`make bootstrap-check-plan` shows what is in the expected values but not in the plan as `不足`, and what is in the plan but not in the expected values (including `change` and `destroy` of imported resources) as `余剰`.

- See which is wrong: the Terraform declaration or the stage 1 Bucket
- Even when fixing the declaration, **do not weaken safe-side values to remove the difference** (ADR-0501 decision 14)
- If stage 1 is wrong, delete the Bucket and redo from stage 1
- CI's `make check-plan-expected` checks with a mock plan that the expected values match the identity root's import and addition addresses. If this check passes on that commit and it still does not match, the cause is on the real AWS side (the stage 1 Bucket) or a difference between the mock and the real provider. Stop and record it in the Pull Request

### Stage 4 apply failed

| Symptom | Action |
| --- | --- |
| A lock remained | Confirm no other apply is running, and release it with `terraform force-unlock <ID>` |
| `MalformedPolicyDocumentException` | Redo from step 4 without changing the commit |
| `EntityAlreadyExists` | Return to step 3 |
| Creating the StackSet failed for lack of trusted access for the organization | Do 3.5 of the [organization-baseline runbook](organization-baseline.md), and redo from step 4 without changing the commit |
| A delegated administrator registration failed with `SERVICE_ACCESS_NOT_ENABLED` | Do 3.9 of the [organization-baseline runbook](organization-baseline.md), and redo from step 4 without changing the commit |
| Creating the sharing destination (`aws_ram_principal_association`) failed because RAM sharing with the organization is disabled | Do 3.11 of the [organization-baseline runbook](organization-baseline.md), and redo from step 4 without changing the commit |
| Within creating the organization, enabling a policy type (`INSPECTOR_POLICY`, `GUARDDUTY_POLICY`) failed | Stop without redoing, record the full error text and the organization lines of `terraform state list` in the Pull Request, and hand it back to the owner. The organization resource is created without trusted access and delegated administrator designation for Inspector and GuardDuty before enabling the types. Whether AWS refuses enabling in that order is not confirmed (the guarantee scope of [organization-baseline/ADR-0101](../../usecases/organization-baseline/docs/adr/0101-organizational-units-and-policies.md)). Redoing on the same commit fails at the same place, and there is no resume procedure yet |
| Any other error | Add a commit that fixes the cause to the same Pull Request, and redo from step 4. Take the record again too |
| In step 6 of a retry, `before-apply` returns NG (Bucket Policy, lifecycle, state key alias, organization, break-glass user, group, role, and so on) | Check with `terraform state list` whether it is in the state as something the previous apply created. If it is, treat it as confirmed by the plan difference in step 4. If not, stop until you confirm who placed it and why |
| In step 4 of a retry, `make bootstrap-check-plan` shows as surplus a `destroy` of a StackSet or stack instance (`aws_cloudformation_stack_set.this` or `aws_cloudformation_stack_instances.this` under `module.organization_baseline.module.break_glass.` or `module.organization_baseline.module.bootstrap_access.`) (the previous apply stopped on a failed StackSet operation, and the resource remained tainted in the state) | In CloudFormation "StackSets", look at the failure reason left in the "Operations" of that StackSet (`<project>-break-glass` or `<project>-bootstrap-read`), and fix the cause. With the same environment settings as step 4, type `terraform -chdir=env/admin/identity show "$PWD/tmp/plan/admin-identity.tfplan"`, and confirm that the reason for replacement is taint (`is tainted, so must be replaced`). If the reason differs, stop without untainting. Once confirmed, delete the plan file with `rm -f tmp/plan/admin-identity.tfplan`, and with the same environment settings as step 4 type `env $unset_env AWS_PROFILE=tabp-bootstrap TF_CLI_CONFIG_FILE=/dev/null AWS_EC2_METADATA_DISABLED=true CHECKPOINT_DISABLE=1 terraform -chdir=env/admin/identity untaint '<address>'`. The stage 4 executor can write to the state ([state-backend/ADR-0104](../../usecases/state-backend/docs/adr/0104-state-object-write-deny.md) decision 7). Next, in the CloudFormation console's "Edit StackSet details", send an update of that StackSet without changing the template or parameters, and redeploy to the failed accounts (the deployment target is the organization Root, and the update reaches every stack instance). After the update operation succeeds and `make setup-organization-baseline-stack-instances-check PROFILE=tabp-bootstrap` shows every stack instance as `CURRENT`, redo from step 4 ("Failure handling" of [organization-baseline/ADR-0202](../../usecases/organization-baseline/docs/adr/0202-member-break-glass-via-stacksets.md)). If the operation keeps failing, or a `change` of that resource appears in the surplus, stop without proceeding and hand it back to the owner. This has not been confirmed by causing a failure in a real environment |

In step 4 of a retry, what the previous apply created is in the state, so `make bootstrap-check-plan` shows shortages. Run it with `PARTIAL=-partial` added to `make bootstrap-check-plan PLAN=tmp/plan/admin-identity.tfplan` in the step 4 block. What has been applied is shown as `済み`, and you may move on when the last line is `余剰 0 件`. If there is surplus, stop.

### Stage 5 CI apply failed

A failure arrives as a critical deploy notification (`notify.yaml`). Read the cause from the log of the failed step of the run and from the diagnostic lines of the job summary (AWS service, operation, error code, denied Action, and the file and line of a failed condition) (humans cannot read the state. The full text of plan and apply output can be read with the `<project>-terraform-plan` permission set. "Read the full plan and apply" of [organization-baseline.md](organization-baseline.md) 3.12).

| Symptom | Action |
| --- | --- |
| The denial step failed for lack of a secret | Place the secret, and re-run with "Re-run failed jobs". Do not re-run the run of the push that created `admin` in [Pre-apply preparation](#pre-apply-preparation) of stage 4 |
| The first apply of `admin` failed | There is no successful apply, so no revert branch is prepared. Merge a change that fixes the cause into the release line and promote it. To revert, merge a Pull Request that does `git revert -m 1 <failed-admin-merge>` on top of the head of the release line, then promote |
| `deploy-source-check-<env>` failed on a promotion Pull Request | Look at the reason in the log. If the default branch is not a release line (during a hotfix, or before cutting the first release line), promote after the default branch returns to a release line. If it is unreachable or the trees do not match, follow "Apply job" of [`.github/workflows/README.md`](../../.github/workflows/README.md#apply-job) |
| It failed with `AccessDenied`, and the same apply changes the apply-identity permissions | If, with `make ci-trail PROFILE=<read-only-principal-profile> RUN=<run ID> ATTEMPT=<n>` ("Look up denials in CloudTrail" below), the time of the denial is right after a successful permission update (`PutRolePolicy`, `CreatePolicyVersion`, `AttachRolePolicy`) of the same apply, it is IAM propagation delay. Run it again with "Re-run failed jobs", and when it turns green, delete the prepared revert branch. If the re-run also fails with the same `AccessDenied`, permissions are missing. Promote a change that fixes them |
| The apply of the change that adds the write denial, or of the change that removes the stage 3 value, failed | Do the diagnosis below |

Diagnosis: read the following as the temporary IAM user.

```bash
aws s3api get-bucket-policy --bucket "$BUCKET" --expected-bucket-owner "$ACCOUNT_ID"
aws s3api list-objects-v2 --bucket "$BUCKET" --expected-bucket-owner "$ACCOUNT_ID" --prefix identity/terraform.tfstate.tflock
```

- Compare the first with the declaration (`modules/s3/policy.tf` and `usecases/state-backend/main.tf`), and see from the second whether a lock remains
- If the Bucket Policy exceptions disagree with the CI role or the state key's ARN, record it in the Pull Request and **stop**. Recover with 3.14 of the [organization-baseline runbook](organization-baseline.md) (ADR-0602 decision 9)

#### Look up denials in CloudTrail

When the log and the job summary's diagnostic lines are not enough, run `make ci-trail PROFILE=<read-only-principal-profile> RUN=<run ID> ATTEMPT=<n>`. Take the run ID and attempt from the failed run's URL (`/actions/runs/<run ID>/attempts/<n>`). It looks up the calls of that run's CI role session that AWS denied or that failed, across the root's region, us-east-1, and the region set of ADR-0209, and prints them one by one (`scripts/release/ci-trail`). Calls of a role CI assumed into a member are looked up with `MEMBER_PROFILE=<member-profile>`, only in the regions used (the root's region and us-east-1). In a member, an SCP (`deny-enable-region`) refuses human requests outside the regions used. Therefore the entry point names the regions where it did not look up the member key, and the regions outside the used regions where it could not look up the session key (when `PROFILE` is a member's profile). Failures of the exception CI role in such a region cannot be read with this procedure. By default it searches events from 24 hours ago. For an earlier run, extend the search period with `SINCE=<duration>` (Go duration form. Example: `72h`). CloudTrail event history cannot look up events older than 90 days.

| Failure type | Means |
| --- | --- |
| IAM denial (`AccessDenied`) | The diagnostic line (denied Action and kind of reason). If not enough, `make ci-trail` |
| API errors without an IAM denial (`BadRequestException`, `InvalidRequest`, and so on) | The diagnostic line goes only as far as the error code, and the cause is in AWS's message. Read the full text ("Read the full plan and apply" of [organization-baseline.md](organization-baseline.md)). The errorMessage of `RAW=1` of `make ci-trail` can be empty |
| aws failure in the identity root plan's evaluation of the CI role documents (the `ci-permissions` step) | The diagnostic field (the error code and operation that could be read, and the number of masked fields). The aws error text is at the end of the full text when stderr was not empty and could be added to the full text |
| Permission propagation delay | Compare the denial time of `make ci-trail` with the time of the successful permission update of the same apply |
| Failure of a configuration condition, Terraform error | The file and line of the diagnostic line |
| Wait timeout, failure inside StackSets | The classification of the diagnostic line. For StackSets, the operations in the console's "StackSets" |
| init and prepare failure, timeout, failure writing to the full-text location | The diagnostic line of the log. No full text remains |

The principal that looks them up is a principal that only reads CloudTrail. `make ci-trail` refuses root credentials and takes the principal's profile through `PROFILE=`. After the IAM Identity Center permission sets are wired, pass the profile of the `<project>-read-only` permission set ([organization-baseline.md](organization-baseline.md) 3.12). Until they are wired, create one IAM user in the management account, attach an inline policy allowing only `cloudtrail:LookupEvents` (Resource `"*"`), and place its access key locally with `aws configure --profile <profile>`. After the permission sets are wired and you confirm that `make ci-trail` can look up with the `<project>-read-only` profile, delete that IAM user in the following order. For the deleting calls, pass the temporary profile of `<project>-organization-admin` ([organization-baseline.md](organization-baseline.md#temporary-organization_admin-profile)) with `--profile <temporary-profile>`. The user cannot be deleted while an access key or inline policy remains (`DeleteConflict`).

1. Delete the keys returned by `aws iam list-access-keys --profile <temporary-profile> --user-name <user>` one by one with `aws iam delete-access-key --profile <temporary-profile> --user-name <user> --access-key-id <key-id>`
2. Delete the inline policies returned by `aws iam list-user-policies --profile <temporary-profile> --user-name <user>` one by one with `aws iam delete-user-policy --profile <temporary-profile> --user-name <user> --policy-name <policy-name>`
3. Delete the user with `aws iam delete-user --profile <temporary-profile> --user-name <user>`. If refused with `DeleteConflict`, delete what remains as the error names it, and redo
4. From the local `~/.aws/credentials`, delete the section of the deleted user's profile (`[<profile>]`) and the section of the temporary profile. If `~/.aws/config` has a `[profile <profile>]` section, delete it too. If you create an SSO profile with the same name, delete them before that. Which is used when profiles of the same name hold different credentials in the two files is not confirmed. Confirm that `aws configure list-profiles` does not list the name twice
5. Confirm that `make setup-bootstrap-verify PROFILE=<project>-read-only STAGE=iam-users` reports `NG 0 件`

Only the default output (lines of only the fields that fit the allowed grammar. [ADR-0602](../adr/0602-bootstrap-and-ci-authentication.md) decision 13) may be copied. `RAW=1` prints errorMessage as is, so read it only on a human's terminal; agents do not use it, and it is not copied into conversations, issues, or Pull Requests. Not guaranteed: reflection into event history can be delayed, and events older than 90 days cannot be looked up. The member path has not been confirmed with the real API until a principal that can look up members is wired through IAM Identity Center. Calls of roles assumed further from a member's role are not followed.

### Lock left in stage 5

| What left the lock | Action |
| --- | --- |
| CI apply | Start `Terraform Unlock` from `admin` (`gh workflow run terraform-unlock.yaml --ref admin`), and re-run the failed apply run with "Re-run failed jobs". It fails on a lock that is too new, so wait and start it again ("Unlock job" of [`.github/workflows/README.md`](../../.github/workflows/README.md#unlock-job)) |
| `Terraform Lock Hold` | After the time in the run log's `Terraform Unlock が消せるのは <時刻> より後` has passed, start `Terraform Unlock` from `admin` (`gh workflow run terraform-unlock.yaml --ref admin`) |
| A human's local apply | The person who ran it releases it with `terraform force-unlock <ID>` |
| `Terraform Unlock` does not release it | Before the temporary IAM user's writes are denied, [delete the lock file with the temporary IAM user](#delete-the-lock-file-with-the-temporary-iam-user). After the denial, humans cannot delete it |

### Delete the lock file with the temporary IAM user

Only before the temporary IAM user's writes are denied.

> **Important**: Confirm in the Actions screen that no apply run is running before deleting.

```bash
aws s3api delete-object --bucket "$BUCKET" --expected-bucket-owner "$ACCOUNT_ID" --key identity/terraform.tfstate.tflock
```

## Maintaining this document

- A change that alters the work or numbers of the account preparation (1-0 to 2-4) updates `accountChecks` of `scripts/aws/bootstrap-check` in the same change. If they drift, the check passes by checking the old procedure, or the number at the start of a line disagrees with the procedure
- A change that adds or removes an identity root resource updates [`scripts/check-plan.expected`](scripts/check-plan.expected) in the same change. Conditional resources that do not appear in the real plan of stages 2-4 go in per-condition files that only the mock comparison reads (the module of a member account under bootstrap goes in `scripts/check-plan-bootstrapping.expected`. While no account is under bootstrap, the file does not exist either. The IAM Identity Center permission sets and assignments, and the CI policies they need, go in [`scripts/check-plan-identity-center.expected`](scripts/check-plan-identity-center.expected)). When adding a condition, add `check-plan-<condition>.expected`, and write the condition for deleting it in step 4 of stage 3. CI's `make check-plan-expected` fails on drift and shows the missing and surplus lines as `NG`
- A change that renames or adds the names of IAM users, groups, roles, or policies the identity root creates updates `beforeApplySteps` of `scripts/aws/bootstrap-check` in the same change. If the names drift, that check passes by checking something that does not exist
- A change that adds apply-identity permissions updates `permissionSections` of `scripts/aws/bootstrap-check` in the same change (step 4 of stage 5). The table is also used by CI's `plan-admin-identity` to evaluate the plan documents
- A change that alters `users` of the state key's Key Policy updates `keyPolicy` of `scripts/aws/bootstrap-check` and its statement count in the same change
- A change that alters the Bucket Policy of the two output Buckets updates the expectations of `outputPolicyRows` of `scripts/aws/bootstrap-check` in the same change

## References

- [Tasks that require root user credentials (IAM User Guide)](https://docs.aws.amazon.com/IAM/latest/UserGuide/id_root-user.html#root-user-tasks)
- [Multi-factor authentication for AWS account root user (IAM User Guide)](https://docs.aws.amazon.com/IAM/latest/UserGuide/enable-mfa-for-root.html)
- [AWS Multi-factor authentication in IAM (IAM User Guide)](https://docs.aws.amazon.com/IAM/latest/UserGuide/id_credentials_mfa.html)
- [Choosing a plan (AWS Billing)](https://docs.aws.amazon.com/awsaccountbilling/latest/aboutv2/free-tier-plans.html)
- [Overview of managing access permissions (AWS Billing)](https://docs.aws.amazon.com/awsaccountbilling/latest/aboutv2/control-access-billing.html)
- [Getting set up with Billing](https://docs.aws.amazon.com/awsaccountbilling/latest/aboutv2/billing-getting-started.html)
- [SignInLocalDevelopmentAccess (AWS managed policy)](https://docs.aws.amazon.com/aws-managed-policy/latest/reference/SignInLocalDevelopmentAccess.html)
- [Login for AWS local development using console credentials (AWS CLI)](https://docs.aws.amazon.com/cli/latest/userguide/cli-configure-sign-in.html)
- [Enabling Cost Explorer](https://docs.aws.amazon.com/cost-management/latest/userguide/ce-enable.html)
