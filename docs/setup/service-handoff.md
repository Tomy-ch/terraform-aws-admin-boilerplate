# Runbook for the handoff to the service platform

## 1. Overview

Place the values that the dev, stg and prd identity roots provisioned as secrets in the protected environments of the service platform repository (repository-wide/ADR-0605 decision 7). The entry point reads the values from that env's provisioning contract parameter (`/<project>/deployment-identity/service-contract`; decision 8 of the same). A human does not copy the values.

| Performed by | Responsibility |
| --- | --- |
| A person with a read profile for that env's account and gh credentials that can write the receiving repository's environment secrets | Setting and confirming |

The prerequisites are as follows.

- The provisioning of that env's identity root has been applied and the contract parameter exists. If that apply failed while creating the key, perform 3.3
- The receiving repository has the environments `<env>-service-plan`, `<env>-service-apply` and `<env>-service-unlock`. Creating the environments belongs to the bootstrap of the receiving repository
- `gh` is authenticated to the receiving repository. The environment variables `GH_REPO` and `GH_HOST` are not set (if they are, the entry point does not write)

The entry point reads the region from the provider region of the identity root of `ENV` (`env/<ENV>/identity`).

## 2. State after setup

- Each of the three receiving environments has the following secrets (five for plan and unlock, six for apply with `AWS_RESOURCE_ROLE_ARN` added), and they have been updated by this write

  | secret | Value |
  | --- | --- |
  | `AWS_ACCOUNT_ID` | The ID of the target account |
  | `AWS_ROLE_ARN` | For plan and unlock, the ARN of the CI role for that role; for apply, the ARN of the backend role |
  | `AWS_RESOURCE_ROLE_ARN` | Placed only for apply. The ARN of the resource role (resource) |
  | `TF_STATE_BUCKET` | The name of the provisioned state Bucket |
  | `TF_STATE_KEY_ARN` | The ARN of the state key |
  | `SERVICE_CONTRACT_VERSION` | The version of the provisioning contract |

- Other secrets the receiving side placed are unchanged

## 3. Procedure

### 3.1 Place the secrets

1. Run the following entry point

   ```sh
   make setup-service-handoff-set PROFILE=<その env のアカウントの profile> ENV=<env> REPO=<owner>/<受け側のリポジトリ>
   ```

   - The entry point reads the contract parameter of the credentials' account and checks the shape of the values and their mutual consistency: the account ID has 12 digits; the ARNs of the four roles (plan, backend, resource, unlock) are IAM roles in the same account and partition, with names ending in `-<env>-ci-service-<role>` respectively; the key ARN is a KMS key in the same account; the Bucket name is the name of that env's provisioned state Bucket (same account and region as the key, at most 63 characters); and the version is a positive integer. If the parameter's account differs from the credentials' account, it stops without writing
   - Before writing, it prints the destination repository, environments and secret names, and the last four digits of the account ID, and asks for the project name to be typed
   - It places the 16 secrets one at a time, and after each one re-reads that the update time advanced and prints `✅` or `❌`. If one fails, it still tries the rest and fails with the number that failed. It prints only the environment and secret names and the result, not the values or the gh output
   - Only when all 16 have been confirmed does it print, at the end, the confirmation baseline time. This is the earliest of the GitHub-side update times of the placed secrets and does not depend on the local clock. It is used in 3.2. If even one fails, it does not print the baseline time; fix the cause and redo 3.1

### 3.2 Confirm the secrets were placed

1. Run the following entry point. Pass the baseline time printed by 3.1 as `SINCE` (required)

   ```sh
   make setup-service-handoff-check PROFILE=<その env のアカウントの profile> ENV=<env> REPO=<owner>/<受け側のリポジトリ> SINCE=<3.1 が出した基準の時刻>
   ```

   - It confirms that each of the three environments has the managed secrets (six for apply, five for the others) and that all were updated at or after `SINCE`
   - Secret values cannot be read from GitHub, so it does not confirm that the values match. The receiving CI reconciles them after authentication (repository-wide/ADR-0605 decision 9). The scope of the reconciliation belongs to decision 9 of the same

### 3.3 When the provisioning apply fails while creating the key

In the promotion that adds provisioning, attaching the provisioning management policy (`<project>-<env>-ci-apply-identity-service`) to the apply-identity role and creating the provisioned key go into the same apply of the same identity root. Key creation is placed after the attachment (state-backend/ADR-0002 decision 6), but if it proceeds to key creation before the attached policy is reflected in IAM evaluation, that apply can fail with `AccessDenied` on key creation.

1. In the diagnostic lines of the failed step, confirm that the denied Action is `kms:CreateKey` and that the principal is that env's apply-identity role. If the diagnostic lines are not enough, look it up with `make ci-trail PROFILE=<read-only-principal-profile-of-that-env-account> RUN=<run-id> ATTEMPT=<n>` ([bootstrap runbook](bootstrap.md#look-up-denials-in-cloudtrail))
2. Read the time the attachment succeeded. `ci-trail` prints only failed calls, so look up the successful attachment in event history

   ```sh
   aws cloudtrail lookup-events --profile <その env のアカウントの読み取り専用の主体の profile> --region us-east-1 --lookup-attributes AttributeKey=EventName,AttributeValue=AttachRolePolicy --start-time <失敗した apply の job の開始の時刻>
   ```

   Look for the attachment of `<project>-<env>-ci-apply-identity-service` to the apply-identity role in a session of the same run whose `CloudTrailEvent` has no `errorCode`. If none is found, go to step 4
3. If the denial came right after that attachment, a propagation delay is likely. Re-run the failed run once with "Re-run failed jobs". When it turns green, delete the prepared revert branch (handled the same as the `AccessDenied` row of [bootstrap runbook](bootstrap.md#stage-5-ci-apply-failed))
4. If the denial did not come right after the attachment, or the re-run also failed with the same denial, read the denied Action, principal and reason, and decide whether to promote a change that fixes the permissions or to use the notified revert

A failure after the key has been created, where the next plan shows a replacement of the provisioned key, is not covered by this section.
