# organization-baseline runbook

## 1. Overview

Place the AWS Organizations organization and OUs, SCPs, RCPs and declarative policies, centralized root credential management, break-glass, and the IAM Identity Center permission sets and assignments in the management account ([`usecases/organization-baseline/README.md`](../../usecases/organization-baseline/README.md)). Stage 4 of the bootstrap creates the resources by applying the management account's identity root ([ADR-0602](../adr/0602-bootstrap-and-ci-authentication.md) decision 1). The CI apply-identity role applies every later change. Humans perform the enablement and credential setup that Terraform does not own, and the post-apply checks.

| Performed by | Responsibility |
| --- | --- |
| Repository administrator | Promotion Pull Requests |
| A person holding the management account's administrator credentials (the `organization_admin` permission set, or a substitute). Until the `organization_admin` assignment exists, the break-glass role (with 3.4 done and a 3.6 test within the last 45 days), or root if that is unavailable | Work after enabling Identity Center, break-glass credential setup, post-apply checks, checking that the periodic test has not been forgotten |
| A person holding the break-glass credentials | Periodic test |

Start from 3.2 after stage 5 of [`bootstrap.md`](bootstrap.md) has finished.

Run checks and procedures with `make setup-organization-baseline-<entry> PROFILE=<management-account-profile>` (see `make help` for the entries). For 3.15, `ec2-report`, `-check` and `-cancel` take the account status report role's profile as `PROFILE`. `ec2-impact` and `ec2-defaults-check` take the target member account's `<project>-read-only` permission set profile as `PROFILE` and the management account's `<project>-read-only` permission set profile as `ORG_PROFILE`. For 3.16, `inspector-status` and `inspector-check` take the security account's `<project>-read-only` profile as `PROFILE` and the management account's profile as `ORG_PROFILE`; `inspector-member-status` takes the target member account's `<project>-read-only` profile as `PROFILE`. `inspector-status` and `inspector-member-status` are observations that emit no verdict symbols. For 3.17, `guardduty-check` takes the management account's profile as `PROFILE`, and `guardduty-member-check` takes the target account's (a member or the management account) `<project>-read-only` profile as `PROFILE`. Checks only read, emit `✅` or `❌` per item, and exit non-zero if any `❌` appears. Writing entries show the current state and the diff, take the project name as input before writing, and verify again afterwards.

Look up member account IDs with `make setup-organization-baseline-member-accounts-check PROFILE=<management-account-profile> IDS=1`. This output does not mask account IDs, so do not paste it into Pull Requests or records.

## 2. State after setup

- The management account is the organization's management account, and the Security and Workloads (Prod and NonProd) OUs exist
- Root carries only the denial of leaving the organization and of closing accounts. `deny-bootstrap-role` is attached directly to member accounts that have finished bootstrap. Only the GuardDuty enablement policy is attached directly to the management account. Every other policy, except `deny-detection-stop` which only has its body placed, is attached to its targets (`local.policy_targets` in `usecases/organization-baseline/internal/organization/policies.tf`; [organization-baseline/ADR-0101](../../usecases/organization-baseline/docs/adr/0101-organizational-units-and-policies.md) decisions 4-7)
- The Inspector enablement policy (`inspector-scans`, type `INSPECTOR_POLICY`) is attached to Security and Workloads. For the declared members placed under the target OUs (security, log-archive, dev, stg, prd), Inspector's EC2, ECR and Lambda standard scans are enabled in the declared Regions, and Lambda code scans are enabled in the declared Regions where they are offered (3.16)
- The GuardDuty enablement policy (`guardduty-enablement`, type `GUARDDUTY_POLICY`) is attached to Security and Workloads and directly to the management account. The GuardDuty service-linked role exists in the management account. GuardDuty in the declared members placed under the target OUs (security, log-archive, dev, stg, prd) and in the management account enables the declared protection plans and Runtime Monitoring agent management in each Region in use (3.17)
- Centralized root credential management is enabled, and member accounts created from now on have no root credentials
- The management account has two break-glass IAM users, each with a password and FIDO MFA (a security key or a passkey) set
- The management account's password policy requires 14 or more characters, prohibits reuse of 24 generations, and requires all four character types
- The member accounts security and log-archive are in the Security OU, dev and stg are in the NonProd OU, and prd is in the Prod OU, and each has the break-glass role placed by a StackSet
- The IAM Identity Center permission sets (`<project>-read-only`, `-terraform-plan`, `-billing`, `-support`, `-organization-admin`, `-audit-reader`) exist and are assigned to users for the management account and to groups for member accounts. `audit_reader` is assigned only to the security account. `organization_admin` sessions are denied `sts:AssumeRoot` and writes to the bootstrap artifacts
- RAM sharing with the organization is enabled, and the account ID list parameter (`/<project>/organization-baseline/account-ids`) is shared read-only with the organization

## 3. Procedure

### Management account credentials

For `PROFILE=<management-account-profile>` and `--profile <management-account-profile>` in this runbook, pass the following according to the period and the operation. Like break-glass, root is not used for the work in this runbook.

| Period | Read (`-check` entries and read-only `aws`) | Write (other `setup-` entries and writing `aws`) |
| --- | --- | --- |
| Bootstrap stages 1-5 (while the temporary IAM user exists) | The temporary IAM user's profile (2-0b of the [bootstrap runbook](bootstrap.md#2-0b-create-the-profile-for-aws-login)) | Same |
| After deleting the temporary IAM user, before the promotion in step 7 of 3.3 | The break-glass role profile (a profile with the profile signed in by `aws login` as the break-glass user as `source_profile` and the management account's break-glass role as `role_arn`). This is a use of break-glass, so write the date and purpose in a Pull Request (separate from the record of the monthly test in 3.6) | Same |
| After the promotion in step 7 of 3.3 | The `<project>-read-only` permission set profile (3.12) | The temporary `organization_admin` profile (below) |

#### Temporary organization_admin profile

Do not make `organization_admin` an everyday profile ([organization-baseline/ADR-0204](../../usecases/organization-baseline/docs/adr/0204-identity-center-permission-sets.md) decision 7). For each writing task, place a temporary profile from the AWS access portal's short-term credentials, and delete it when done.

- Do not create an `organization_admin` profile with `aws configure sso`. It would use the same SSO session as the `<project>-read-only` profile, so the daily `aws sso login` alone would also yield `organization_admin` credentials. The only exception is the denial check in step 9 of 3.12. There, place `<project>-org-admin-temp-sso` from [Temporary SSO profile](#temporary-sso-profile), and delete it when the check is done. Do not use it for writing tasks
- In a shell where the portal's environment variables are pasted, the `make` `setup-` entries do not run. The entries strip credential environment variables and use only the profile given by `PROFILE=`

1. In the AWS access portal, open "Access keys" for `<project>-organization-admin` in the management account, and copy the section in the form to paste into `~/.aws/credentials` (Option 2)
2. Paste it into `~/.aws/credentials`, and replace the leading `[...]` line with `[<project>-org-admin-temp]`. Use exactly this fixed name, so that step 5 finds a forgotten deletion
3. Pass `PROFILE=<project>-org-admin-temp` to the entries. In steps that run `aws` directly, add `--profile <project>-org-admin-temp`. The credentials expire with the permission set's session duration; when they expire, redo steps 1 and 2
4. When done, delete the `[<project>-org-admin-temp]` section from `~/.aws/credentials`. Also delete any section whose name you forgot to replace, or a previous section left over from a redo (named with the portal default `[<account-id>_<permission-set>]`). Pasted credentials remain usable until the session duration passes even after you sign out of the portal, so deleting the section is the essence of the cleanup
5. Confirm that `aws configure list-profiles | grep -E '^[0-9]{12}_|org-admin-temp'` prints nothing

#### Account status report role profile

The entries in 3.15 run with a profile switched from the temporary `organization_admin` profile to the role that starts the report (`<project>-ec2-report`; only the management account's `organization_admin` permission set role assumes it). Place the following profile in `~/.aws/config` once. The role ARN is the `ec2_report_role_arn` output of `env/admin/identity` ([organization-baseline/ADR-0102](../../usecases/organization-baseline/docs/adr/0102-ec2-account-status-report.md)).

- Profile name: `<project>-ec2-report`
- `role_arn`: `arn:aws:iam::<management-account-id>:role/ec2-report/<project>-ec2-report`
- `source_profile`: `<project>-org-admin-temp`
- `region`: the region of the identity root's provider

Assuming the role is chaining, so the session does not exceed one hour, and once the original `<project>-org-admin-temp` credentials expire the role cannot be assumed again. When they expire, paste `<project>-org-admin-temp` again with steps 1 and 2 above. The cleanup is the same as steps 4 and 5 above; this profile's section may remain (it holds no credentials).

### 3.1 Before stage 4: confirm that no organization exists

This use case creates the organization. A management account that already has an organization is unsupported. `make setup-bootstrap-verify PROFILE=tabp-bootstrap STAGE=before-apply` in stages 2 and 4 of `bootstrap.md` confirms that the organization and the break-glass IAM users, group and role do not exist yet.

The stage 4 apply also creates the member accounts. Perform steps 1-3 of 3.8 before stage 4. Without the parameter, the stage 4 plan fails.

### 3.2 After stage 5: check the organization and policies

With `make setup-organization-baseline-organization-check PROFILE=<management-account-profile>`, confirm that the organization's feature set (`FeatureSet`), the policy types enabled in Root, the OUs directly under Root, and the IAM organization features (centralized root credential management) match the declaration in `usecases/organization-baseline`.

Confirm that the next CI plan shows no changes.

Confirm that fine-grained Billing actions are enabled in the organization ([deployment-identity/ADR-0201](../../usecases/deployment-identity/docs/adr/0201-enumerated-permissions.md) decision 20). This organization was created in stage 4, so according to the AWS documentation they should be enabled ([Migrating access control for AWS Billing](https://docs.aws.amazon.com/awsaccountbilling/latest/aboutv2/migrate-granularaccess-whatis.html)). Enter **Bulk Policy Migrator** in the search at the top of the console, and check that the **Migrate accounts** tab of **Manage new IAM actions** shows no accounts left to migrate ([Confirming your migration](https://docs.aws.amazon.com/awsaccountbilling/latest/aboutv2/migrate-granularaccess-console.html#migrate-console-complete)). If any remain, stop before placing finops, and raise a review of decision 20 of ADR-0201.

### 3.3 Enable Identity Center

Perform steps 1-3 in the console. The organization instance cannot be created through the API (CreateInstance is denied in the management account). The AWS documentation also describes the identity source and MFA settings only as console operations.

1. In the management account's console, set the Region to `ap-northeast-1` and enable IAM Identity Center. Make it an organization instance, and leave the key as the AWS owned key
   - For "Instance settings", choose "Single Region". Do not choose "Multi-Region" or "Custom" ([organization-baseline/ADR-0001](../../usecases/organization-baseline/docs/adr/0001-governance-in-management-identity-root.md) decision 4; multi-Region requires a customer managed key)
   - With `make setup-organization-baseline-identity-center-check PROFILE=<management-account-profile>`, confirm that exactly one instance of the organization's management account exists and is `ACTIVE`
2. Choose the identity source. Connecting an external IdP over SAML 2.0 and sending users and groups over SCIM is recommended (AWS Well-Architected FND02-BP03, SRA). Without an IdP, use the Identity Center directory
   - Choose it under "Settings" -> the "Identity source" tab -> "Actions" -> "Change identity source", and enter `ACCEPT` on the confirmation screen. Immediately after enablement, the identity source is "Identity Center directory"
   - When the current value is something other than "Identity Center directory" (an organization that previously connected an external identity provider or Active Directory) and you return to the directory, choose "Identity Center directory" with the same operation. "Change your identity source" and "Considerations for changing your identity source" in the IAM Identity Center User Guide state the following
     - Users, groups, memberships and assignments remain. The same documentation, however, also warns that depending on the configuration, assignments and the permission sets' IAM roles can be deleted. Read the explanation on the confirmation screen before entering `ACCEPT`
     - When returning from an external identity provider, users who had no password in Identity Center cannot sign in until an administrator forces a password reset
     - When returning from Active Directory, the `d-xxxxxxxxxx.awsapps.com/start` URL and its aliases stop working. MFA settings remain
   - If you have an IdP managed as an organization (Google Workspace with your own domain, Microsoft Entra ID, Okta, and so on), choose "External identity provider". A personal Gmail or Microsoft account does not act as a SAML IdP
   - Do not choose "Active Directory": it requires AWS Managed Microsoft AD or AD Connector and always costs money
   - "Customize AWS access portal URL" in the same menu is optional. The subdomain cannot be changed once decided
3. Require MFA for every sign-in. Phishing-resistant methods (FIDO2, passkey) are recommended. With an external IdP, enforce it on the IdP side
   - Choose under "Settings" -> the "Authentication" tab -> "Configure" in "Multi-factor authentication"
   - Prompt users for MFA: "Every time they sign in (always-on)"
   - Users can authenticate with these MFA types: "Security keys and built-in authenticators". While you have neither a security key nor a passkey, you may also allow "Authenticator apps"
   - If a user does not yet have a registered MFA device: "Require them to register an MFA device at sign in"
4. Create, in the console, the users for the people who enter the management account. A user created through the API (`identitystore create-user`) receives no invitation email and needs a separate procedure to set a password, so create it with "Add user" in the console
   - Create each user only once per person across the organization. Permission set assignments decide which accounts a user enters, so do not add an environment suffix (`-admin`, `-dev`, and so on) to user names
   - In "Add user", enter only the username, email address, first name, last name and display name. Leave the optional "Contact methods", "Job-related information", "Address", "Preferences" and "Additional attributes" (as labeled in the Japanese console) empty. Additional attributes are for ABAC, which separates permissions by attribute, and this configuration does not use it. The contacts of CIS AWS Foundations Benchmark 1.1 and 1.2 are the AWS account's alternate contacts, registered in 2-1 of [`bootstrap.md`](bootstrap.md#2-1-register-the-contacts)
   - From the invitation email, register a password and MFA in the AWS access portal, and confirm that you can sign in. While no account is assigned, the portal shows nothing
   - With `make setup-organization-baseline-identity-center-user-check PROFILE=<management-account-profile> IDC_USER=<user-name>`, confirm that the user exists (the entry in step 6 looks up the ID from the name). The same output confirms that no user name ends with an environment suffix (`-admin` and the member accounts' envs)
5. Create the group for the people who enter member accounts and the group for the people who read the evidence vault with "Create group" in the console, and add the users from step 4. Do not add an environment suffix to group names either. The entry in step 6 looks up the group IDs from the names
6. Place the parameter of assignment principals. Do not write the IDs in the repository, Pull Requests or issues
   - Give labels to users and groups. A label is the identifier by which `identity_center` in `env/admin/identity/main.tf` names users and groups. It starts with a lowercase letter, consists only of lowercase letters, digits and hyphens, and is at most 32 characters. It appears in resource addresses and in public CI logs, so do not use people's names or emails ([organization-baseline/ADR-0204](../../usecases/organization-baseline/docs/adr/0204-identity-center-permission-sets.md) decision 8). Do not give the same label to both a user and a group
   - `identity_center` in `locals` of `env/admin/identity/main.tf` is written with `owner` as the label of the user who enters the management account, `operators` as the label of the group that enters member accounts, and `auditors` as the label of the group that reads the evidence vault in the security account (permission set `audit_reader`; [organization-baseline/ADR-0204](../../usecases/organization-baseline/docs/adr/0204-identity-center-permission-sets.md) decision 12). To use other labels, fix the labels in `env/admin/identity/main.tf` in the same Pull Request as step 7
   - Place it with the following entry. It looks up IDs from user names and group names, shows the difference from the current value, takes the project name as input before placing it again, and reads it back to confirm. Labels and names can be listed separated by `,`. A name containing `,` cannot be passed. Labels absent from the input are removed from the parameter. When adding users or groups, or changing labels, pass all labels and place it again with the same entry. If the shape is wrong, or a label named by an assignment is missing, the next plan fails. A Pull Request that adds an assignment label in an environment where `identity_center` is already set places it again with this entry, with the new label added to all labels, before its plan

     ```bash
     make setup-organization-baseline-identity-center-principals PROFILE=<管理アカウントの profile> IDC_USERS=owner=<user 名> IDC_GROUPS=operators=<group 名>,auditors=<group 名>
     ```

     This output does not mask IDs, so do not paste it into Pull Requests or issues

7. Open a Pull Request that sets `identity_center_enabled` in `locals` of `env/admin/identity/main.tf`, which was set to `false` before the first plan of stage 2 of the [bootstrap runbook](bootstrap.md#stage-2-reconcile-with-a-plan), back to `true`. Write assignments by label, with users for the management account and groups for member accounts. While `identity_center` is null, no permission sets are created. At least one `organization_admin` assignment is required. The promotion apply gives the CI apply-identity role Identity Center write permissions before creating the permission sets ([organization-baseline/ADR-0204](../../usecases/organization-baseline/docs/adr/0204-identity-center-permission-sets.md) decision 11). If `sso:CreatePermissionSet` is denied because of IAM propagation delay, rerun the failed job. If the read-back right after creation is denied and a permission set remains tainted, the next plan stops on `prevent_destroy`. In that case, start the entry that removes the taint from the management account's deployment branch with `gh workflow run terraform-reimport-admin-identity.yaml --ref admin`. The entry confirms that the same permission set exists and can be read by its ownership tag before removing the taint from state, and stops without changing anything if there is a taint outside the declaration or it cannot confirm that ([ADR-0602](../adr/0602-bootstrap-and-ci-authentication.md) decision 13). If it succeeds, rerun the failed job. If the entry stops, the just-created permission set has neither assignments nor provisioning, so with the credentials of a person who can delete permission sets, delete from the IAM Identity Center console the permission set that the plan shows being replaced, and rerun the failed job. For assignments to the management account, Identity Center creates roles in the management account's IAM with the CI apply-identity role's permissions, and creates the SAML provider (`AWSSSO_<ID>_DO_NOT_DELETE`) if it does not exist. These IAM permissions are limited to requests made through Identity Center (`sso.amazonaws.com` in `aws:CalledVia`) ([deployment-identity/ADR-0201](../../usecases/deployment-identity/docs/adr/0201-enumerated-permissions.md) decisions 3 and 4). If an assignment (`aws_ssoadmin_account_assignment`) fails in the promotion apply, check the denied action and target from the failure reason in the failed step's output. If it is a denial of `iam:CreateSAMLProvider` or `iam:UpdateSAMLProvider`, do not rerun; open an issue (whether these two requests match this condition is placed under "what is not guaranteed" in the guarantee scope of the same ADR). After the promotion, perform 3.10

### 3.4 Set up break-glass credentials

Perform this with the management account's administrator credentials. Finish it before the change that creates member accounts. If the break-glass users (the users declared in `usecases/organization-baseline`) have not been created by an apply, the writing entry stops without writing, and the check entry emits `❌`.

1. With `make setup-organization-baseline-break-glass-login PROFILE=<management-account-profile>`, set a console password for each user without one. Enter the password twice through hidden input; it stays out of arguments and shell history. If it does not satisfy the password policy, AWS rejects it (do not create access keys; the group's policy denies them)
2. Register phishing-resistant MFA (FIDO) for each. Do not use TOTP (virtual MFA in authenticator apps, or hardware TOTP devices)
   - In the console, go to IAM -> "Users" -> the break-glass user -> "Security credentials" -> "Assign MFA device", choose "Passkey or security key" as the type, and register it. The AWS API cannot register FIDO devices, so do this in the console
   - A FIDO security key (a physical key) is strongly recommended. It can be stored in a different place from the password
   - As the next best option, you may use a passkey stored only on that device. Do not use passkeys synced through the cloud: the sync account becomes a path to the break-glass credentials
3. With `make setup-organization-baseline-break-glass-check PROFILE=<management-account-profile>`, confirm that the users under `/break-glass/` match the declared users, that each has only a password and FIDO MFA with no TOTP and no access keys, and that the password policy has the declared values, and write the output in the Pull Request
4. Store the passwords and the MFA devices in separate secure places
5. Perform the test in 3.6 once

### 3.5 Enable trusted access for StackSets

In a management account newly using this repository, creating the organization and creating the StackSets fall into the same apply. That apply stops at creating the StackSets because trusted access is missing (the organization and the other resources are created, and the StackSets do not remain in state). When it stops, enable trusted access with the following steps and redo the same apply (step 7 of stage 4 of the [bootstrap runbook](bootstrap.md)).

Perform this before merging the change that distributes the break-glass role to member accounts (the change that creates CloudFormation StackSets). It may come after the change that adds StackSets permissions to `deployment-identity` has been promoted. A StackSet cannot be created without trusted access to the organization.

1. Run `make setup-organization-baseline-stacksets-access PROFILE=<management-account-profile>`. It shows the current state and the diff, takes the project name as input before enabling, and verifies again. If already enabled, it does nothing
2. Write the output of `make setup-organization-baseline-stacksets-access-check PROFILE=<management-account-profile>` in the Pull Request (trusted access is `ENABLED`, and `AWSServiceRoleForCloudFormationStackSetsOrgAdmin` exists)

After the change that creates member accounts has been promoted, confirm the following.

1. With `make setup-organization-baseline-stack-instances-check PROFILE=<management-account-profile>`, confirm that every stack instance of the project's StackSets is `CURRENT`
2. In the test of 3.6, confirm that you can also switch to the member accounts' break-glass roles, and write the result in the Pull Request

The stage 4 apply of a new management account creates the StackSets and stack instances. A management account that already has an organization is unsupported ([`usecases/organization-baseline/README.md`](../../usecases/organization-baseline/README.md)), and deployment to members added later is done by automatic deployment, not by Terraform creation. When the stage 4 apply stops at creating them, follow the stage 4 failure table of the [bootstrap runbook](bootstrap.md#stage-4-apply-failed). If the creation API is denied and nothing remains in state, fix the cause and redo. If the operation fails and leaves something tainted, the stage 4 performer fixes the cause, removes the taint, sends a StackSet update with the same template to redistribute, and then redoes stage 4 ("Failure handling" in [organization-baseline/ADR-0202](../../usecases/organization-baseline/docs/adr/0202-member-break-glass-via-stacksets.md)).

CI applies after stage 5 do not create these, so a creation failure does not leave them tainted. If a StackSet or stack instance remains tainted after stage 5, do not rerun. Record in a Pull Request the failure reason left in "Operations" of the failed StackSet (`<project>-break-glass` or `<project>-bootstrap-read`) under CloudFormation "StackSets", together with the run, and return it to the owners. Do not add a declaration that allows replacement (StackSets and stack instances have `prevent_destroy`).

Which regions the stack instance operation statements (`ManageMemberRoleStackInstances`, `LimitMemberRoleStackInstanceRegions`) of the management account's apply-identity role let through in actual requests is confirmed by the owner running `make setup-organization-baseline-stack-instance-region-probe PROFILE=<that-profile>` with the temporary `organization_admin` profile ([deployment-identity/ADR-0201](../../usecases/deployment-identity/docs/adr/0201-enumerated-permissions.md) decision 4, the authorization measurement of decision 27 of ADR-0702). The entry stops if the credentials are not the `organization_admin` permission set role. After reading the prerequisites, it shows what it will create and which requests it will send, takes the project name as input, then creates four roles whose names start with `g559p` (a control with no permissions, an allowing control, a control that restricts only by condition regardless of the type's region, and a copy of the production statement) and one StackSet, sends `UpdateStackInstances` pointing at a nonexistent OU with three variants of regions, deletes what it created, and reads back. Verdicts appear on the lines under the `# 判定:` heading, and the cleanup appears on the final `# 片付け:` line. Passing lines include the AWS failure reason text, so read them to confirm that the failure is a validation failure after authorization. If the `# 片付け:` line prints the names of leftovers, or names of resources whose creation is unknown, read the role and StackSet with those names using the same profile, and delete them if they exist. If the leftovers could not be read back, read the roles and StackSets starting with the name that line prints (different per run) before deleting them

### 3.6 Test break-glass (monthly)

Perform this at intervals shorter than 45 days, and once more after creating the Identity Center `organization_admin` assignment. The CIS AWS Foundations Benchmark requires disabling credentials unused for 45 days. Check that the test has not been forgotten with `make setup-organization-baseline-break-glass-usage-check PROFILE=<management-account-profile>`. It emits `❌` if the break-glass users' last sign-in or the last assumption of the management account's break-glass role was 45 or more days ago, or if there is no record (the same boundary as Security Hub IAM.22). It does not look at the member accounts' roles.

1. Sign in to the console as a break-glass user, using MFA
2. Confirm that you can switch to the management account's break-glass role (`/break-glass/<project>-break-glass`). If member accounts exist, also switch to the role with the same name in the security account (step 4 uses that role). The steps for switching to the roles of other member accounts are the same
3. Confirm that the ALARM of the sign-in and role switch alarms (`<project>-security-sec-cloudtrail-logs-break-glass-sign-in`, `-break-glass-switch-role`) arrives in the `ops-notification` Slack channel of the security account, followed by OK a few minutes later. Because of the delivery delay from CloudTrail to CloudWatch Logs, arrival takes about 5 to 10 minutes. When you assume the role through the CLI, `-break-glass-assume-role` fires. Notifications carry only the event type, so read who used it in which account in CloudTrail (the security account's Log Group `<project>-security-sec-cloudtrail-logs`). If nothing arrives, write it in the record of step 5
4. With the profile of the security account's break-glass role, create one GuardDuty sample finding, and confirm that one finding notification arrives in the same channel as step 3 (3.2 of [`security-tooling.md`](security-tooling.md)). The profile has the same form as step 4 of 3.10, with the break-glass user's profile as `source_profile` and the security account's break-glass role as `role_arn`. The entry stops without creating anything unless the credentials' account is the ACTIVE security account, asks for the project name, and creates findings naming exactly one type. Do not use "Generate sample findings" in the console (it creates every type, and all of them are notified). If nothing arrives, read the rule, dead-letter queue and alarm with `make setup-security-tooling-notification-check PROFILE=<security-profile>`, and write it in the record of step 5

   ```sh
   make setup-security-tooling-sample-findings PROFILE=<security の break-glass の role の profile>
   ```

   In the organization used to develop this repository, skip this step while the enablement policy stops GuardDuty (3.2 of [security-tooling.md](security-tooling.md)). <!-- sample:line -->

5. Record the date and result of the test together with the output of `make setup-organization-baseline-break-glass-usage-check PROFILE=<management-account-profile>`

### 3.7 Add a policy, or change its targets or statements

Do not test before attaching in a real environment. Do not confirm the denial itself in a real environment either ([organization-baseline/ADR-0101](../../usecases/organization-baseline/docs/adr/0101-organizational-units-and-policies.md) decisions 4 and 11).

1. In the Pull Request, confirm the document and targets with Unit Tests, Policy Tests (`make tf-policy`) and the plan of the management account's identity root
2. Confirm that the CI plans and applies of each env under the targets, run after the promotion apply, succeed, and write the confirmed runs in the Pull Request. Until such runs exist after an apply that changed targets or statements, the confirmation is not done. If they do not pass, promote a change that detaches it. A successful apply with no diff is not evidence that the exception path passed
3. For declarative policies, view the impact with an account status report before attaching (3.15; EC2 trusted access from 3.9 is a prerequisite). For enablement policies, confirm with 3.16 and 3.17 after attaching
4. Do not mix a change of RCP targets into the same promotion as other changes. Confirm by reading right after attaching, and if it does not pass, promote a change that detaches it

After a change to the statements or targets of `protect-log-vault`, once the delivery-gap alarm's evaluation period (one hour) has passed since the promotion apply, pass that apply's time in UTC as `SINCE` and perform the post-writer check in section 3 of the [audit-evidence runbook](audit-evidence.md). A `❌` that only shows that no Config object or replica exists yet since that time is not grounds for detaching; wait and run it again (section 3 of the same; Config history arrives every six hours). If another line shows `❌` or the alarm fires, promote a change that detaches `protect-log-vault` ([organization-baseline/ADR-0101](../../usecases/organization-baseline/docs/adr/0101-organizational-units-and-policies.md) decision 11).

### 3.8 Create member accounts

A change that creates member accounts (a change that adds a row to the mapping table in the [organization-baseline README](../../usecases/organization-baseline/README.md)) cannot be undone. Perform steps 1-3 before merging that change.

1. Prepare an email for each account, and confirm that it can receive mail (that it reaches a group inbox). Use an email not used by any other AWS account
2. With `make setup-organization-baseline-account-quota-check PROFILE=<management-account-profile>`, confirm that the AWS Organizations account quota is at least the total of the existing accounts and the accounts to create
3. Place the email parameter with `make setup-organization-baseline-member-emails PROFILE=<management-account-profile>`. It takes the env list from the mapping table, prompts for an email per env, checks the format, duplicates between envs and duplicates with other accounts in the organization, then takes the project name as input and places it. Afterwards, write the output of `make setup-organization-baseline-member-emails-check PROFILE=<management-account-profile>` in the Pull Request
4. After promoting the change, confirm the following and write it in the Pull Request
   1. With `make setup-organization-baseline-member-accounts-check PROFILE=<management-account-profile>`, the created accounts exist directly under the OUs in the mapping table as `ACTIVE`, and the per-env IDs in the account ID parameter shared with the organization point at those accounts. If the parameter has an env not in the mapping table, or cannot be read, it shows `❌`. IDs are printed only with `IDS=1`
   2. The two items of "After the change that creates member accounts has been promoted" in 3.5 (stack instances are `CURRENT`, switching to the break-glass role)
   3. The next CI plan shows no changes

When the apply fails midway through creation and the account exists but is not in state (the plan tries to create the account, and the apply fails on a duplicate email), import it instead of recreating it.

1. With `make setup-organization-baseline-member-accounts-check PROFILE=<management-account-profile> IDS=1`, confirm the account's ID (this output does not mask account IDs, so do not paste it into Pull Requests). The account is neither in state nor in the parameter, so the parameter line shows `❌` until the import is promoted. Use the ID line
2. Create a Pull Request that adds an `import` block (`to = module.organization_baseline.module.organization.aws_organizations_account.this["<env>"]`, `id = "<account-id>"`) to `env/admin/identity`. In the CI plan, confirm that the account is import 1 with no recreation or change, and that the other diffs are only that env's share that the failed apply could not create (the update of the parameter that adds that env (`module.organization_baseline.module.account_ids.aws_ssm_parameter.this`), the creation of policy attachments to that env, and so on), then promote it. Public logs mask the attachment keys, so confirm that the other diffs belong to that env by opening the full plan with "Read the full plan and apply" in 3.12 and comparing it against the targets of the failed apply
3. After importing, create a Pull Request that deletes the `import` block

To change an email, run `make setup-organization-baseline-member-email-update PROFILE=<management-account-profile> MEMBER_ENV=<env>`. It changes it on the AWS side first (enter the confirmation code sent to the new email), then aligns the parameter to the same value. If you change only the parameter, the plan demands recreation and stops on `prevent_destroy`. `make setup-organization-baseline-member-emails` rejects input that changes the email of an existing account.

Create accounts without putting them in `bootstrapping` in `env/admin/identity/main.tf`. If the creating change puts them in, the CI plan role's policy includes assumption into accounts whose IDs are not yet decided, the document is not determined in the creation plan, and the Policy Test fails. Created accounts carry `deny-bootstrap-role` from creation, and `OrganizationAccountAccessRole` and the bootstrap read role cannot be used.

Open an account for bootstrap by adding it to `bootstrapping` in a separate Pull Request after creation. The [member account bootstrap runbook](member-bootstrap.md) owns the bootstrap and the procedure that closes it.

### 3.9 Enable trusted access for services

The CloudTrail, AWS Config and IAM Access Analyzer share is required before merging the change that designates the security account as the delegated administrator for the security services, and the EC2 share is required before creating the account status report for the EC2 declarative policy. Perform it all at once, before whichever comes first. In a newly used management account, perform it together with 3.5 after the stage 4 apply creates the organization ([ADR-0602](../adr/0602-bootstrap-and-ci-authentication.md) decision 1). Registering delegated administrators for CloudTrail, AWS Config and IAM Access Analyzer is denied unless trusted access is enabled (Organizations `SERVICE_ACCESS_NOT_ENABLED`). For GuardDuty, Inspector, Security Hub and Amazon Macie, the designation API enables trusted access, so this step does not cover them. The Amazon Macie designation also enables Macie itself in each Region of the security account (the page on designating the organization's delegated administrator in the Amazon Macie User Guide). EC2 trusted access is required to create the account status report ([organization-baseline/ADR-0101](../../usecases/organization-baseline/docs/adr/0101-organizational-units-and-policies.md) decision 7) viewed before attaching the EC2 declarative policy (`ec2-defaults`) (Amazon EC2 API Reference "StartDeclarativePoliciesReport"). Enabling a policy type (`enabled_policy_types` of the tree) does not include trusted access (getting started with EC2 declarative policies in the AWS Organizations User Guide).

1. Run `make setup-organization-baseline-service-access PROFILE=<management-account-profile>`. It shows as a diff which of the CloudTrail, AWS Config, IAM Access Analyzer and EC2 trusted accesses are disabled, takes the project name as input before enabling them, and verifies again. If all are already enabled, it does nothing
2. Write the output of `make setup-organization-baseline-service-access-check PROFILE=<management-account-profile>` in the Pull Request (the four trusted accesses are enabled)

After the designation change has been promoted, write the output of `make setup-organization-baseline-delegated-admin-check PROFILE=<management-account-profile>` in the Pull Request (for each service principal, the delegated administrator is only the security account).

Before the change that distributes Amazon Inspector through an Organizations policy, write the output of `make setup-organization-baseline-inspector-preflight-check PROFILE=<management-account-profile>` in the Pull Request. It confirms that trusted access for `inspector2.amazonaws.com` is enabled, that the delegated administrator is only the security account both in Organizations and in Inspector in each declared Region, and that `AWSServiceRoleForAmazonInspector2` exists in the management account. It prints, without judging, whether the organization has a resource-based policy and the state of `INSPECTOR_POLICY` in Root.

### 3.10 Test the break-glass CLI path

Confirm that the break-glass role can be assumed through the AWS CLI from the break-glass user's `aws login` session (`aws login` in [ADR-0301](../adr/0301-least-privilege-policy.md) decision 19). Perform this once after the change that adds the group's `aws login` permissions has been promoted, and record the result in a Pull Request or issue. This test is a use of break-glass and may double as the monthly test of 3.6.

1. Sign in to the console beforehand as the break-glass user, using FIDO
2. Run `aws login --profile <break-glass-user-profile> --region <management-account-provider-region>`, and choose the break-glass user's session in the browser. If it is AccessDenied, record the CloudTrail errorMessage and stop
3. Confirm that `aws sts assume-role --profile <break-glass-user-profile> --role-arn <management-account-break-glass-role-arn> --role-session-name <project>-breakglass-mfa-check --duration-seconds 900 --query AssumedRoleUser.Arn` returns an assumed-role ARN. The role's trust condition requires MFA, so on success the session carries the MFA marker. To keep credentials off the screen, print only the ARN with `--query`
4. Place a profile with `role_arn` and `source_profile` (the break-glass user's profile), and check whether `aws sts get-caller-identity --profile <that-profile>` returns an assumed-role ARN. If it fails, try a profile with `credential_process = aws configure export-credentials --profile <break-glass-user-profile> --format process` instead of `source_profile`
5. Run `aws logout --profile <break-glass-user-profile>`
6. In CloudTrail Event history, read `userIdentity.sessionContext.attributes.mfaAuthenticated` of the AssumeRole events from 3 and 4, and attach it to the record

### 3.11 Enable RAM sharing with the organization

Perform this once before promoting the change that shares the account ID list with the organization (the change that adds `account_ids_parameter_arn` to `organization-baseline`). In a newly used management account, perform it together with 3.5 after the stage 4 apply creates the organization (step 7 of stage 4 of the [bootstrap runbook](bootstrap.md)). Unless RAM sharing with the organization is enabled, the organization cannot be a sharing destination ([repository-wide/ADR-0605](../adr/0605-cross-account-values-via-shared-parameter.md)).

1. Run `make setup-organization-baseline-ram-sharing PROFILE=<management-account-profile>`. It shows the current state and the diff, takes the project name as input before enabling, and verifies again. If already enabled, it does nothing
2. Write the output of `make setup-organization-baseline-ram-sharing-check PROFILE=<management-account-profile>` in the Pull Request (trusted access for `ram.amazonaws.com` is enabled, and `AWSServiceRoleForResourceAccessManager` exists)

### 3.12 After promotion: enter through Identity Center

Perform this after the change in step 7 of 3.3 has been promoted, and write the result in the Pull Request. Do not write account IDs, user IDs, group IDs or the AWS access portal URL.

Make the everyday entry as follows ([organization-baseline/ADR-0204](../../usecases/organization-baseline/docs/adr/0204-identity-center-permission-sets.md) decision 7).

- Create the everyday profile on your local terminal with the `<project>-read-only` permission set
- Do not make `<project>-organization-admin` an everyday profile. Enter from the AWS access portal only for tasks that need it, and sign out when done
- Do not place a `<project>-terraform-plan` profile on your everyday terminal. Only when reading the full plan and apply output, place the [Temporary SSO profile](#temporary-sso-profile) below, and delete it when you finish reading
- Do not use the management account's root for everyday work. Use the `make setup-aws-login` profile (`tabp-bootstrap`) and the stage 2-4 entries that use it by default (`make setup-bootstrap-admin-identity-init`, `make setup-bootstrap-admin-identity-plan`) only for bootstrap. To read a plan in everyday work, read the full CI plan with "Read the full plan and apply" below

Create the everyday profile as follows. Take the values from the AWS access portal settings ("AWS access portal URL" under "Settings", and the Identity Center region).

1. Run `aws configure sso --profile <project>-read-only`, and enter `<project>` as the SSO session name, `<start-url>` as the start URL, and the Identity Center region as the region. After authorizing in the browser, choose the management account (`<account-id>`) as the account and `<project>-read-only` as the role
2. From the next day on, sign in again with `make setup-sso-login PROFILE=<project>-read-only`
3. Pass this profile to `PROFILE=` of `make setup-bootstrap-verify` and `make ci-trail`

What to confirm:

1. In the AWS access portal, confirm that `<project>-organization-admin`, `<project>-read-only` and so on are visible for the management account and that you can enter them
2. Confirm that, in an `organization_admin` session ([Temporary organization_admin profile](#temporary-organization_admin-profile)), `aws sts assume-root --target-principal <member-account-id> --task-policy-arn arn=arn:aws:iam::aws:policy/root-task/IAMAuditRootUserCredentials` is denied with `explicit deny in an identity-based policy`
3. Confirm that, in an `organization_admin` session, `aws s3api get-bucket-policy` on the state Bucket and `aws kms describe-key` on the state key pass (reads are not denied)
4. Confirm that you can enter member accounts with `<project>-read-only` of the group assignment
5. Confirm that `make setup-organization-baseline-identity-center-check PROFILE=<project>-read-only` emits only `✅`
6. Confirm that the next CI plan shows no changes
7. Perform the test in 3.6 once
8. Confirm that `make setup-bootstrap-verify PROFILE=<project>-read-only STAGE=iam-users` prints `NG 0 件` ([bootstrap runbook](bootstrap.md#delete-the-temporary-iam-user); if you created a provisional IAM user to read CloudTrail, delete it first)
9. For each account, confirm that the following entry emits only `✅`. First, place that account's `<project>-terraform-plan-temp` with the [Temporary SSO profile](#temporary-sso-profile) below. For the management account, also place `<project>-org-admin-temp-sso` with the same section, and append it to `DENY_PROFILES` after a comma

   ```sh
   # メンバーアカウント
   make setup-organization-baseline-output-read-check PROFILE=<project>-terraform-plan-temp DENY_PROFILES=<そのアカウントの read-only の profile> MEMBER_ENV=<env>
   # 管理アカウント
   make setup-organization-baseline-output-read-check PROFILE=<project>-terraform-plan-temp DENY_PROFILES=<project>-read-only,<project>-org-admin-temp-sso MEMBER_ENV=admin
   ```

   Make `PROFILE` and every `DENY_PROFILES` entry a profile of a role in the `MEMBER_ENV` account. The everyday profile above (`<project>-read-only`) belongs to the management account, so for a member account pass a profile created with that account's `<project>-read-only` (the same profile as step 3 of 3.15. If there is none, create it with the same `aws configure sso --profile <name>` as the everyday profile, choosing that member account as the account and `<project>-read-only` as the role)

   - For each place where that account's CI entries put the full output (`pr/` for plan, `branch/` for drift, `apply/` for apply; for each of the identity root and the workload root), the entry picks the latest full output
   - That the `<project>-terraform-plan` role can retrieve the full output and that it is encrypted with the state key. That reading the same full output with the `DENY_PROFILES` roles results in `AccessDenied`. That reading the identity root's state in the state Bucket with the `<project>-terraform-plan` role results in `AccessDenied`
   - When `PROFILE` is not the `<project>-terraform-plan` role, or when `DENY_PROFILES` lacks the `<project>-read-only` role (and, for the management account, the `<project>-organization-admin` role), it ends without reading S3
   - If the `object が在る` line is `❌`, wait for that entry's run and redo. If the `取り出せる` line is `✅` and only the `暗号化され` line is `❌`, treat that line as an item that failed the check (besides the key, an empty full output or a missing SHA-256 also yields `❌`)
   - If the last line is `❌ 確認に通らない項目があります`, the check is finished, and the `❌` lines above are the items that failed. If the last line is any other `❌` diagnosis (an aws failure, an unreadable response, a failure reading the declaration), it stopped there, and the check is not finished even if `✅` lines appeared earlier (check the credentials' expiry, the profile name and the network, then redo)

   The entry only reads and does not write the full output to a local file. The entry assembles the Bucket name, account ID and key, and does not print them. The entry checks only that the latest full output can be retrieved and that access is denied; it does not check that the retrieved content is the full output of the run the log names. It confirms the credentials' account only by the existence of the Bucket name (which contains the env and the account). When done, delete `<project>-terraform-plan-temp` as in steps 3 and 4 of [Temporary SSO profile](#temporary-sso-profile). For the management account, also delete `<project>-org-admin-temp-sso`. Write only the env names and pass/fail in the Pull Request

#### Read the full plan and apply

Read the full CI plan and apply output with the `<project>-terraform-plan` permission set role, which the state key's Key Policy names as the reader ([state-backend/ADR-0201](../../usecases/state-backend/docs/adr/0201-plan-output-bucket.md) decision 10). The Key Policy names it by the role name pattern (`AWSReservedSSO_<project>-terraform-plan_*`), so if you create and assign another permission set whose name starts with `<project>-terraform-plan_`, that role can also read (the proviso of decision 10 of the same). Do not make `<project>-terraform-plan` an everyday profile ([organization-baseline/ADR-0204](../../usecases/organization-baseline/docs/adr/0204-identity-center-permission-sets.md) decision 7).

This is the procedure for a person to read the full output of a specific run (diagnosing a failure, rereading a plan diff). Confirming what can and cannot be read is done by the entry in step 9 above.

1. In the log of the run to read, find the line `全文: key=<key> sha256=<値>`. The Bucket is the plan output Bucket (`<project>-<env>-tfplan-<account-id>-<region>-an`) for plan jobs (keys under `pr/`, `branch/` and `apply/`), and the apply output Bucket (`<project>-<env>-tfapply-<account-id>-<region>-an`) for workload root apply jobs
2. Place that account's `<project>-terraform-plan-temp` with steps 1 and 2 of [Temporary SSO profile](#temporary-sso-profile) below
3. Read it with `aws s3api get-object --bucket <bucket> --key <key> --expected-bucket-owner <account-id> --profile <project>-terraform-plan-temp tmp/full-output.txt`
4. Confirm that `openssl dgst -sha256 -binary tmp/full-output.txt | base64` equals the `sha256=` value in the log
5. When you finish reading, delete `tmp/full-output.txt`, and delete `<project>-terraform-plan-temp` as in steps 3 and 4 of [Temporary SSO profile](#temporary-sso-profile) below

The state key decryption this permission set is allowed is limited to objects in the two output Buckets. The state and lock files in the state Bucket cannot be read with this profile either, as long as they are encrypted with the state key.

#### Temporary SSO profile

Place the temporary profiles used in the check of step 9 and in "Read the full plan and apply" in `~/.aws/config`, from the same SSO session (`<project>`) as the everyday profile. If left in place, the daily `aws sso login` alone yields that role's credentials, so delete the whole section when done ([organization-baseline/ADR-0204](../../usecases/organization-baseline/docs/adr/0204-identity-center-permission-sets.md) decision 7).

| Profile name | Role | Where used |
| --- | --- | --- |
| `<project>-terraform-plan-temp` | `<project>-terraform-plan` | `PROFILE` in step 9, "Read the full plan and apply" |
| `<project>-org-admin-temp-sso` | `<project>-organization-admin` | Only `DENY_PROFILES` in step 9 for the management account |

The `make` entries run with `AWS_CONFIG_FILE` and `AWS_SHARED_CREDENTIALS_FILE` removed, so the profiles cannot be placed in a separate config file. Type the steps below in a shell with those two environment variables removed (otherwise `aws configure set` and the checks look at a different file from the entries).

1. Confirm that no section with the same name exists in `~/.aws/config` or `~/.aws/credentials`. If one exists, it is left over from a previous cleanup; delete it first
2. On a terminal that has run `aws sso login`, type the following for each name and role. `<account-id>` is the value of `aws configure get sso_account_id --profile <that-profile>` for that account's `<project>-read-only` profile. For the management account's `<project>-org-admin-temp-sso`, put the management account in `<account-id>`

   ```sh
   aws configure set sso_session <project> --profile <名前>
   aws configure set sso_account_id <アカウントID> --profile <名前>
   aws configure set sso_role_name <role> --profile <名前>
   aws configure set region <identity root の provider の region> --profile <名前>
   ```

   When moving to another account, retype only `sso_account_id`
3. When done, delete the `[profile <name>]` section from `~/.aws/config` (`aws` has no command to delete a section). Role credentials obtained from SSO remain in `~/.aws/cli/cache` and are usable until the permission set's session duration passes, so delete every file in `~/.aws/cli/cache` as well (other profiles' credentials are fetched again on the next call)
4. Confirm that `aws configure list-profiles | grep -E '^[0-9]{12}_|terraform-plan-temp|org-admin-temp'` prints nothing. If a section with the portal's default name (`<account-id>_<permission-set>`) appears, it is left over from a previous copy of Access keys; delete it

#### Retire the old output keys

Perform this after the apply of the change that moves the two output Buckets onto the state key and removes the old output keys from Terraform state has finished in the six identity roots (admin, security, log-archive, dev, stg, prd). The old output keys are the six `alias/<project>-<env>-tfoutput` keys of this repository and the three provisioning `alias/<project>-svc-<env>-tfoutput` keys (dev, stg, prd). The CI role cannot schedule key deletion, so schedule it with the break-glass role ([state-backend/ADR-0002](../../usecases/state-backend/docs/adr/0002-service-state-backend.md) decision 7, [deployment-identity/ADR-0201](../../usecases/deployment-identity/docs/adr/0201-enumerated-permissions.md) decision 18).

The two entries go through the accounts of the six envs in one run. `PROFILES` and `READ_PROFILES` are sequences of `<env>=<profile>` separated by spaces, passing each of the six envs exactly once. A missing or extra entry stops before anything is sent to any account. The region is read from each env's identity root provider.

- Create the read profiles with each account's `<project>-read-only` permission set role (the same way as the everyday profile above). The entry confirms that the credentials are a permission set role session, that the permission set is `<project>-read-only`, and that the account is that env's account according to the account ID list shared by the organization
- The break-glass profile is the profile following the naming convention of 3.10 and 3.14 (`<project>-<env>-breakglass`). The entry confirms that the credentials are a session of the `<project>-break-glass` role in the same account

1. Version reconciliation (read-only). Confirm that no version encrypted with an old key remains in the output Buckets

   ```sh
   make setup-state-backend-output-key-versions PROFILES="admin=<read-only の profile> security=<read-only の profile> log-archive=<read-only の profile> dev=<read-only の profile> stg=<read-only の profile> prd=<read-only の profile>" REQUIRE_SWITCHED=1
   ```

   - It reads the default key of the 18 output Buckets (12 for this repository's plan and apply, 6 for provisioning) and the keys of all versions (`SSEKMSKeyId` of `head-object` per version). Delete markers are only counted
   - For this repository's Buckets, the default key is the state key, and there are zero versions with the old key or with a key that is neither the state key nor the old key. Versions with the state key may exist
   - For the provisioning Buckets, there are zero versions and zero delete markers. The default key is the provisioning state key with `REQUIRE_SWITCHED=1` (the verdict before scheduling), and otherwise the provisioning old output key (the verdict before merging the change)
   - A read failure (including `AccessDenied`), a listing whose pages do not end, or a version without `SSEKMSKeyId` stops it without reporting the count so far as zero
2. Retirement preview (no writes). Set `APPLY=` explicitly, and do not carry `APPLY=1` from the parent environment into this call

   ```sh
   make setup-state-backend-output-key-retire PROFILES="admin=<break-glass の profile> security=<break-glass の profile> log-archive=<break-glass の profile> dev=<break-glass の profile> stg=<break-glass の profile> prd=<break-glass の profile>" READ_PROFILES="admin=<read-only の profile> security=<read-only の profile> log-archive=<read-only の profile> dev=<read-only の profile> stg=<read-only の profile> prd=<read-only の profile>" EVIDENCE=tmp/owner/b3-retire/apply-evidence.json APPLY=
   ```

   Before writing to any env, the entry confirms the following for all six envs by reading only, and exits non-zero if any one is missing.

   - The shape and completeness of the `EVIDENCE` record (the table below)
   - The default version of the customer managed policy `<project>-<env>-ci-apply-identity-manage` has no `ManageOutputKey` statement (failing to read the policy or version is not read as "no statement")
   - The nine keys can be read by ID, and their state is `Enabled` or `PendingDeletion`. `NotFound`, `Disabled` and others stop it
   - The nine IDs are distinct from each other and do not overlap the targets of each account's `alias/<project>-<env>-tfstate` (and, for provisioning envs, also `alias/<project>-svc-<env>-tfstate`). If a `-tfoutput` alias exists, its target is the same as the ID being retired
   - The same verdict as `REQUIRE_SWITCHED=1` in step 1
   - The Key Policy of each provisioning key in `Enabled` has a shape that allows proceeding, compared against the backup below

   It prints the nine target keys and what it will write to each. If all nine are `PendingDeletion` and have no alias, it writes nothing and exits 0
3. Writing. Run it after checking the output of step 2

   ```sh
   make setup-state-backend-output-key-retire PROFILES="admin=<break-glass の profile> security=<break-glass の profile> log-archive=<break-glass の profile> dev=<break-glass の profile> stg=<break-glass の profile> prd=<break-glass の profile>" READ_PROFILES="admin=<read-only の profile> security=<read-only の profile> log-archive=<read-only の profile> dev=<read-only の profile> stg=<read-only の profile> prd=<read-only の profile>" EVIDENCE=tmp/owner/b3-retire/apply-evidence.json APPLY=1
   ```

   - The entry redoes the checks of step 2 and asks you to type the project name before the first write. If you refuse, or it is not a terminal, it exits non-zero without writing the backup or to AWS
   - For this repository's six keys, if `Enabled`, it schedules deletion with a 30-day waiting period by key ID, and then deletes the alias if one exists
   - For the three provisioning keys, if `Enabled`, it saves the current Key Policy to `tmp/owner/b3-retire/<env>-svc-tfoutput-<key-id>-key-policy.json` only the first time (it does not replace an existing backup, and does not write if `tmp`, `tmp/owner` or `tmp/owner/b3-retire` is a symlink), then adds one statement with Sid `BreakGlassKeyRetire` (allowing the break-glass role only `kms:ScheduleKeyDeletion` and `kms:DeleteAlias`), reads it back, schedules deletion, and deletes the alias if one exists. If the current Key Policy is the backup with that same statement added, it skips the put and proceeds from scheduling
   - For keys in `PendingDeletion`, it does not repeat the Key Policy rewrite and scheduling; if an alias remains, it deletes only the alias. Right before deleting an alias, it rereads the alias target and deletes it only when the target is the same as the ID being retired
   - At the end it reads the nine keys back by key ID, and exits 0 only when all are `PendingDeletion` with a scheduled deletion date and no alias
   - If it stops midway, retype the same command. The entry reads the state by key ID and skips keys already done

`EVIDENCE` is a JSON array holding rows for the six identity roots. Each row has the following fields. The entry only checks the shape and completeness of the record; it does not check that the record is factual (that the run exists and succeeded), and it does not start `gh`. The record it reads is printed in the output of steps 2 and 3, so compare it by eye.

| Field | Value |
| --- | --- |
| `root` | One of `admin-identity`, `security-identity`, `log-archive-identity`, `dev-identity`, `stg-identity`, `prd-identity`. No overlap across the six rows |
| `pr1_revision` | The merge commit (40 characters) of the change that removed the old keys from state. Same in all six rows |
| `apply_run`, `apply_attempt`, `apply_result` | The run, attempt and result of that root's deployment apply. The result is `success` |
| `pr1_plan_run`, `pr1_plan_attempt`, `pr1_plan_result`, `pr1_plan_forgets` | That root's plan run and attempt for the Pull Request of the change above, the reconciliation result, and the number of forgets. The result is `pass`; the count is `3` for admin, security and log-archive and `5` for dev, stg and prd |
| `pr2_revision` | The head commit (40 characters) of the later cleanup change. Same in all six rows |
| `pr2_plan_run`, `pr2_plan_attempt`, `pr2_plan_changes` | That root's plan run and attempt for the cleanup change, and the number of changes to the old keys' addresses. The count is `0` |

Set `pr1_plan_result` to `pass` only when every `forget` line in that plan's list of changing resources exactly matches that root's addresses below, each has `forget` as its only operation, there are zero deletes, replacements and unexpected creates, and no resource holding a Deny on the old keys (the apply role's inline policy and each boundary) appears in the list. Do not decide by the count alone.

- All six roots: `module.state_backend.module.output_kms.aws_kms_key.this`, `module.state_backend.module.output_kms.aws_kms_key_policy.this`, `module.state_backend.module.output_kms.aws_kms_alias.this`
- Additionally for dev, stg and prd: `module.state_backend.module.service_backend[0].aws_kms_key.output`, `module.state_backend.module.service_backend[0].aws_kms_alias.output`

### 3.13 When an Identity Center user loses MFA

If only one Identity Center user enters the management account and that user loses the MFA device, nobody can enter with `organization_admin`.

1. Enter the console with the break-glass role (steps 1 and 2 of 3.6)
2. Under IAM Identity Center "Users" -> that user -> "MFA devices", delete the lost device
3. The user registers an MFA device again at the next sign-in ("Require them to register an MFA device at sign in" in step 3 of 3.3)
4. Record the use of break-glass, and keep it together with the output of step 5 of 3.6

### 3.14 Recover when no CI role can complete the apply that fixes the bootstrap artifacts

When no CI role of that account can complete the apply that fixes the bootstrap artifacts (the CI roles' trust conditions and policies, the state Bucket's Bucket Policy, the state key's Key Policy, and so on), the owner uses the break-glass role to write back only the broken artifacts, through the AWS API, to the declared values of the commit containing the fix (the second trigger of [ADR-0602](../adr/0602-bootstrap-and-ci-authentication.md) decision 9). Do not apply with Terraform. The break-glass role cannot write to state and cannot read state encrypted with the state key (decision 11 of the same). Do not touch the state or lock files, and do not widen the writers or users of the Bucket Policy and Key Policy. Do not change the governance artifacts or the account prerequisite artifacts (decision 1 of the same). This procedure has no make entry, and agents do not perform it (trip-wire 8 in [AGENTS.md](../../AGENTS.md)).

1. Confirm the trigger. Confirm that no CI role of that account can complete the apply that fixes the bootstrap artifacts. If assuming the CI role itself was denied, no session is issued, so `make ci-trail` cannot find it. Look up the failed `AssumeRoleWithWebIdentity` at the time of the failed run in that account's CloudTrail event history. If a call after assumption was denied, look it up with `make ci-trail PROFILE=<read-only-principal-profile-of-that-account> RUN=<run-id> ATTEMPT=<n>` ([bootstrap runbook](bootstrap.md#look-up-denials-in-cloudtrail))
2. Open a Pull Request that fixes the broken artifacts in the declaration. Make the required checks other than plan succeed on that commit, and obtain approval if the protection settings require approvers
3. Before writing, record in the Pull Request the addresses of the artifacts to write back and which declaration of that commit the values were derived from (the reference root or use case file, and the resource in it) (decision 10 of the same). Do not write the values themselves (ARNs, account IDs, full policies) (decision 13 of the same)
4. As in steps 1-2 of 3.10, run `aws login` as the break-glass user, and use a profile in the form of step 4 that assumes that account's break-glass role (`arn:aws:iam::<account-id>:role/break-glass/<project>-break-glass`). Set `role_session_name` to `<project>-<env>-recovery` to distinguish the recovery calls in CloudTrail
5. Apply the declared values through the AWS API only to the artifacts recorded in 3 (for example, `aws iam update-assume-role-policy` for a CI role's trust conditions, `aws s3api put-bucket-policy` for a Bucket Policy, `aws kms put-key-policy` for a Key Policy). Do not copy the values into conversations, issues or Pull Requests
6. Leave the execution record (performer, date and time, target account, applied commit) in the Pull Request body (decision 10 of the same)
7. Run `aws logout --profile <break-glass-user-profile>`
8. Rerun the CI plan on the Pull Request head, confirm that it shows No changes, and then merge. If changes remain, check whether the remaining artifacts are bootstrap artifacts still blocking the CI apply. If so, add them to 3 and redo from 4. If not (including diffs in governance artifacts or account prerequisite artifacts), do not write them back; record it in the Pull Request and stop
9. Carry the applied commit to the deployment branch with the usual promotion, and confirm that the promotion's CI apply is No changes. For the management account, also confirm that `make setup-bootstrap-verify PROFILE=<read-only-principal-profile> STAGE=stage4` prints `NG 0 件`
10. Record the date, account and purpose of use, and keep it together with the output of step 5 of 3.6. The break-glass user's sign-in and role assumption are notified to the security Slack channel (step 3 of 3.6)

### 3.15 View the account status report before attaching the EC2 declarative policy

Perform this for each expansion target before a change that expands the targets of `ec2-defaults` (the EC2 declarative policy) ([organization-baseline/ADR-0101](../../usecases/organization-baseline/docs/adr/0101-organizational-units-and-policies.md) decision 7). In the bootstrap of a new organization, `ec2-defaults` is attached by the same change in which the stage 4 apply creates the target accounts, so perform this after attaching (decision 7 of the same; the created accounts have no resources). Only one report runs at a time in an organization and it can take several hours, so with multiple expansion targets, perform them one at a time in order. The prerequisites are that trusted access for `ec2.amazonaws.com` is enabled in 3.9, and that the `env/admin/identity` apply has finished creating the report Bucket, key and role ([organization-baseline/ADR-0102](../../usecases/organization-baseline/docs/adr/0102-ec2-account-status-report.md)). Use the profile from "Account status report role profile" above.

1. Start the report. The target is exactly one of a member account env (`MEMBER_ENV`) or the name of an OU directly under Root (`OU`). The entry confirms that the credentials are a session of the management account's report role, that trusted access for `ec2.amazonaws.com` is enabled, and that no report is running in the organization, shows the target and the destination Bucket, and starts after taking the project name as input. It prints the `ReportId` of the started report

   ```sh
   make setup-organization-baseline-ec2-report PROFILE=<project>-ec2-report MEMBER_ENV=<env>
   make setup-organization-baseline-ec2-report PROFILE=<project>-ec2-report OU=<Root の直下の OU 名>
   ```

2. Pass the same target as 1 and the `ReportId` that 1 printed, wait for completion, and reconcile the summary against `ec2-defaults`. While the report is `running`, the entry rereads every 60 seconds, and stops with `❌` if it is still `running` after about 24 hours (the product of the number of rereads and the interval) (stop it with `-cancel` and start over). If the credentials expire it stops with `❌`, so paste `<project>-org-admin-temp` again and retype the same command. The report progresses on the AWS side and does not start over when you retype

   ```sh
   make setup-organization-baseline-ec2-report-check PROFILE=<project>-ec2-report MEMBER_ENV=<env> REPORT_ID=<1 が出した ReportId>
   ```

   The header shows the report ID, start and end times, status, and the names and most frequent values of all attributes in the summary; `✅` or `❌` appears on the following lines.

   - The report status is `complete`, and the destination Bucket and target match 1
   - The number of target accounts matches 1 for an account, or the number of ACTIVE accounts under the OU (including nested OUs) for an OU, and there is no account whose attributes could not be obtained
   - The Bucket has the report's CSV (a non-empty object whose last key segment starts with `ec2_<target-id>_<ReportId>_` and ends with `.csv`)
   - For each item on which `ec2-defaults` imposes a value (excluding items whose value imposes nothing for that item: `no_preference` for `http_tokens` and `http_tokens_enforced`, and `-1` for `http_put_response_hop_limit`), the summary has exactly one attribute for that item, its most frequent value can be read as a JSON object, it has that item's key, and the key's value equals the value corresponding to the `ec2-defaults` value, type included
   - For each of the same items, the number of accounts matching the attribute's most frequent value (`NumberOfMatchedAccounts`) equals the report's number of accounts, the number of accounts with a different value (`NumberOfUnmatchedAccounts`) is 0, there is at least one per-region summary, each has a region name, its number of matching accounts equals the report's number of accounts, and its number of accounts with a different value is 0 (`❌` if a count is missing)

   The summary's `AttributeName` is the name of a top-level attribute of the policy (`serial_console_access`, `instance_metadata_defaults`, and so on), and the most frequent value is a JSON object keyed by the fields of the response of the EC2 API that reads the setting (`GetSerialConsoleAccessStatus`, `GetImageBlockPublicAccessState`, `GetSnapshotBlockPublicAccessState`, `AccountLevel` of `GetInstanceMetadataDefaults`), under the PascalCase names the CLI prints (`HttpTokens`, `HttpPutResponseHopLimit`, `HttpTokensEnforced`, and so on; `InstanceMetadataDefaultsResponse` and others in the EC2 API Reference). The entry's table holds, for each policy item (`<attribute>.<item>`), that key and the JSON value corresponding to the policy value (for example, `disabled` of `serial_console_access.status` is `false` of `SerialConsoleAccessEnabled`, and `2` of `instance_metadata_defaults.http_put_response_hop_limit` is the number `2` of `HttpPutResponseHopLimit`). A missing key means the account has no default, and attaching places that value, so it is treated as changing and marked `❌`. Only for `instance_metadata_defaults.http_tokens_enforced` (`HttpTokensEnforced`), however, a missing key in the summary is not marked `❌`; the entry prints a 「判定しない（report の要約が … を返さない）」 line instead. In a report measured after attaching `ec2-defaults`, reading the account setting directly showed the imposed value (`enabled`), yet the summary's `instance_metadata_defaults` had only `HttpTokens` and `HttpPutResponseHopLimit`. The official documentation does not state which keys the summary returns. If the key exists, it is judged like the other items. Numbers are compared as written; `2.0` and `2e0` are not treated as equal to `2`. Matching is counted per summary attribute, so if some account differs only in items of the same attribute on which `ec2-defaults` imposes no value, the items of that attribute are all marked `❌`. This mapping, and the reading that the values match when `NumberOfMatchedAccounts` equals the report's number of accounts, are hypotheses built from measurement and the API Reference; the official documentation does not state them.

   Attributes on which `ec2-defaults` imposes no value (including attributes all of whose items have values that impose nothing) are printed as 「判定しない」 and not marked `❌`. If the value of a table item is neither in the table's mapping nor a value that imposes nothing for that item (for example, `no_preference` for `serial_console_access.status` or `http_put_response_hop_limit`), the entry stops before calling AWS. When an expected attribute is 「要約に見つからない」, or a key is missing while the target account is known to have a default, open a Pull Request that fixes the table in `scripts/aws/setup` with the names and values shown in the header, before expanding the targets. The 「判定しない」 line for `http_tokens_enforced` above is an exception already in the table and does not fall under this.

3. Handle the `❌` lines of 2 as follows
   - A `❌` on the status, number of accounts, accounts not obtained, or CSV line means the report cannot be used for judgment. Fix the cause and redo from 1. When the CSV is missing, candidate causes are the Bucket Policy's writer and TLS Deny, or the naming in the Key Policy. The organization trail does not record S3 data events, so denied requests leave no record. Return the isolation to the owner's judgment (do not make a change that weakens a Deny on the spot). The Bucket Policy denies writes that have an encryption header other than `aws:kms`, writes whose key specification (`x-amz-server-side-encryption-aws-kms-key-id`) is not the report key's ARN, and writes that name `aws:kms` without specifying a key (writes without the header pass). The documentation does not state the header form that report writes send, so if the CSV is missing on the first run, confirm whether the form of the key specification is the cause: with the report role's profile, a write of the same form (for example, `aws s3api put-object --bucket <bucket> --key probe.txt --body <non-empty-file> --server-side-encryption aws:kms --ssekms-key-id <key-alias-or-id>`) is denied, and passes when given the key's ARN. The written object cannot be deleted; the lifecycle removes it after 30 days
   - A `❌` for an attribute 「要約に見つからない」 or 「要約に2つ以上在る」, or a most frequent value that 「JSON の object として読めない」, means the summary cannot be used for judgment. Treat it as unknown whether attaching changes anything, check the raw shape of the summary shown in the header, and either fix the table or return the response shape to the owner's judgment. Do not expand the targets
   - A `❌` on a line where the most frequent value differs from the `ec2-defaults` value, or on a line where the key is missing, shows that attaching changes that item; a `❌` on a matching line shows that the accounts are not aligned. A 「判定しない（report の要約が … を返さない）」 line shows that the item's current value cannot be read from the summary, so treat it the same as `❌`, and read the resources that attaching would break with the following entry. For each account targeted by the report, read with the following entry whether there are resources that a change would break. Pass the member account's `<project>-read-only` permission set profile as `PROFILE` (enter from the AWS access portal; create it the same way as the log-archive profile in the prerequisites of the [audit-evidence runbook](audit-evidence.md), choosing that member account as the account), and the management account's `<project>-read-only` permission set profile as `ORG_PROFILE` (`ORG_PROFILE` is used only to read the organization). With `ORG_PROFILE`, the entry looks up the ACTIVE `<project>-<MEMBER_ENV>` in the organization and takes its ID. If the account of the `PROFILE` credentials (`sts get-caller-identity`) is not that ID, or the credentials' account name is not `<project>-<MEMBER_ENV>` or is not ACTIVE, it stops without reading any Region or resource. A name alone cannot distinguish an account with the same name in another organization. It does not print the ID even with `IDS=1`, only whether it matched. It only reads and does not change the AWS state

     ```sh
     make setup-organization-baseline-ec2-impact PROFILE=<そのアカウントの read-only の profile> ORG_PROFILE=<管理アカウントの read-only の profile> MEMBER_ENV=<env>
     ```

     Among the Regions available to the account (those not requiring opt-in and those opted in), in the Regions in use (the provider's region and us-east-1), the entry reads the following for each value that `ec2-defaults` imposes. It does not read the items on which no value is imposed. Instances and launch templates are read including managed resources hidden from listings by default. If no Region in use is among the available Regions, it shows `❌`; if a read is denied or a response cannot be read, it stops with an error without narrowing the scope. It does not read outside the Regions in use, and prints them by name, because in members the SCP (`deny-enable-region`) denies human requests outside the Regions in use. Resources in those Regions that attaching would break are undetermined and are not included in the `✅` verdict (the report summary of step 2 looks only at values, not resources). Whether to expand the targets while undetermined Regions remain is the owner's judgment. IDs are printed only with `IDS=1`; otherwise per-Region counts are printed

     | Item and value | What is read | `❌` | Note (not `❌`) |
     | --- | --- | --- | --- |
     | `block_all_sharing` of `snapshot_block_public_access` | Your own public snapshots | One or more (attaching makes them private) | — |
     | `block_new_sharing` of `snapshot_block_public_access` | Same | — | Count (existing ones stay public) |
     | `block_new_sharing` of `image_block_public_access` | Your own public AMIs | — | Count (existing ones stay public) |
     | `enabled` of `http_tokens_enforced` | Default and latest versions of launch templates, versions an Auto Scaling group names by number (the group's launch template, and the launch templates of MixedInstancesPolicy and their overrides), and Auto Scaling launch configurations | One or more versions with `HttpTokens` set to `optional`, and launch configurations with `HttpTokens` set to `optional` or unspecified (Auto Scaling makes it `optional` when unspecified) (attaching makes launches with them fail). When `required` is not imposed on `http_tokens`, versions without `HttpTokens` specified as well (they can become `optional` following the account or AMI default, and launches can fail) | When `required` is imposed on `http_tokens`, the count of versions without `HttpTokens` specified (they become `required` following the account default) |
     | `required` of `http_tokens` | Running, pending, stopped and stopping instances with `HttpTokens` set to `optional`, and for running and pending ones the hourly sums of CloudWatch `MetadataNoToken` (AWS/EC2, per instance) over the last 35 days | One or more instances with a sum greater than 0 (they use IMDSv1; instances newly launched with the same settings, such as Auto Scaling replacements, can no longer use IMDSv1), and one or more instances with a sum of 0 launched after the start of the last 35 days (not fully observed, so whether they use IMDSv1 cannot be judged; includes those whose launch time was renewed by stop and start) | Count of instances with a sum of 0 launched before the start of the last 35 days, and of stopped or stopping instances |

     35 days is one month plus a margin, so that a monthly job using IMDSv1 is caught. CloudWatch keeps one-hour-granularity values for 455 days, so this whole period can be read. The period ends at the time the entry was run rounded up to the top of the UTC hour, starts 35 days before that, and both ends are printed on the output lines. `http_put_response_hop_limit` (it only changes the default and does not change explicit settings) and `serial_console_access` (it is the account setting itself, and its use cannot be read from resources) are not read.

     If the `serial_console_access` line in 2 is `❌` (attaching makes the serial console unusable), confirm with the owner before expanding the targets whether that account's recovery procedure relies on the serial console, and write the answer in the Pull Request.

     What the entry cannot read:

     - Whether a stopped instance uses IMDSv1 the next time it is started
     - Launches whose launch request itself explicitly sets `HttpTokens` to `optional` (including those that use a launch template and override that value in `RunInstances`). The entry does not read them. For the last 90 days, you can look them up per Region in CloudTrail Event history with the same `PROFILE` (filter Event name to `RunInstances` in the console's Event history, or `aws cloudtrail lookup-events --lookup-attributes AttributeKey=EventName,AttributeValue=RunInstances --region <region> --profile <PROFILE>`). Look at `metadataOptions` in `requestParameters`

     If there is a `❌`, fix that resource before expanding the targets, or return the fact that attaching would break it to the owner's judgment. Confirm per-account values by reading the CSV in the Bucket. Even when the most frequent value is `{}` (no default), if some accounts do not match, read them in the CSV, because the values of a minority of accounts do not appear in the summary
4. Write the output of 2 (the header and the `✅`/`❌` lines), the output of `ec2-impact` in 3 (with IDs masked), and the per-attribute handling confirmed in 3 in the Pull Request that expands the targets. The report CSV disappears after 30 days
5. After attaching (after the apply of the change that expands the targets), confirm the imposed values and the managing entity for each member account in the expanded targets. The profiles and `MEMBER_ENV` are the same as `ec2-impact` in 3, and the way the credentials' account is confirmed is the same. It only reads and does not change the AWS state

   ```sh
   make setup-organization-baseline-ec2-defaults-check PROFILE=<そのアカウントの read-only の profile> ORG_PROFILE=<管理アカウントの read-only の profile> MEMBER_ENV=<env>
   ```

   In the Regions in use among the Regions available to the account, for each item on which `ec2-defaults` imposes a value (as in 2, excluding items whose value imposes nothing), the entry reads the account setting with the EC2 API (`GetSerialConsoleAccessStatus`, `GetImageBlockPublicAccessState`, `GetSnapshotBlockPublicAccessState`, `AccountLevel` of `GetInstanceMetadataDefaults`) and prints one line per Region and item. Each line has the read value, the expected value and `ManagedBy`. Items on which no value is imposed are not judged and are printed under the heading 「判定しない項目」. Finally it prints the number of judged pairs (the number of Regions times the number of imposed items) and the number of `❌`. It does not read outside the Regions in use, and prints them by name (the same as step 3). The values in those Regions are covered by the per-Region summary of `ec2-report-check` in the management account.

   - `✅`: the value equals the value corresponding to the `ec2-defaults` value, type included, and `ManagedBy` is `declarative-policy`. `ManagedBy` shows only the kind of managing entity, not which policy
   - An item `❌`: the value differs, or `ManagedBy` is `account`. Values that represent having no account default (`no-preference` for `HttpTokens` and `HttpTokensEnforced`, `-1` for `HttpPutResponseHopLimit`) also fall here. The entry also judges the remaining items and Regions, and prints up to the `# 判定した組: …、❌ N` line (followed by one `❌` line saying that some items failed the check). It shows that the setting is not managed with the value a declarative policy imposed, so check the targets ([organization-baseline/ADR-0101](../../usecases/organization-baseline/docs/adr/0101-organizational-units-and-policies.md) decision 7) and the apply result. The time from attaching to taking effect has not been confirmed, so right after an apply, wait and retype
   - Stops without judging: any of the following, stopping at the first one: the `ec2-defaults` declaration in `policies.tf` cannot be read, its shape does not match the entry's mapping, or it imposes no value on any item; the credentials' account is not the `MEMBER_ENV` account; no Region is available; Region names are duplicated; a read was denied; the response lacks the value field or `ManagedBy` (`AccountLevel` for IMDS), or it is `null` or of the wrong type; or the value or `ManagedBy` is a value the entry does not know. It prints exactly one final line starting with `❌` that states the reason (the operation, or the Region and item), and does not print the `# 判定した組` line. This line is not an item verdict, and the `✅` and `❌` lines printed up to that point are not used as results, because the rest was not judged

   Distinguish an item `❌` from stopping without judging by the output, not the exit code. If the entry exits non-zero, `make` exits with the same exit code in both cases. If the `# 判定した組` line exists, it is an item `❌`; if not, it stopped without judging.

   The response field names (the keys in the table of 2 and `ManagedBy`, `AccountLevel` for IMDS) and the values of `ManagedBy` (`account`, `declarative-policy`) rest on the hypothesis that the response elements in the EC2 API Reference are read under the PascalCase names the CLI prints, and have not yet been compared against responses in a real environment. The values representing no default are request values of `ModifyInstanceMetadataDefaults`, and whether the `GetInstanceMetadataDefaults` response returns those values has not been compared either. When `AccountLevel` before the policy takes effect lacks the field of an imposed item entirely, the entry does not mark an item `❌` but stops without judging. If the field name on the stopped line does not match the actual response, open a Pull Request that fixes the mapping in `scripts/aws/setup`. Write the output (which holds no IDs) in the Pull Request that expanded the targets
6. After expanding the targets, check that the CI applies of the accounts in the expanded targets, run after the apply that changed the targets, did not fail because of changes to the settings `ec2-defaults` imposes. A successful apply with no changes shows nothing. Check the imposed values with the entry in 5. If there is a failed run, write it in the Pull Request that expanded the targets, and promote a change that removes the targets

To stop a running report, use the stopping entry after the confirmation input. A stopped report shows `❌` in 2.

```sh
make setup-organization-baseline-ec2-report-cancel PROFILE=<project>-ec2-report
```

### 3.16 Confirm after attaching the Inspector enablement policy

The Inspector enablement policy (`inspector-scans`) is a policy that distributes the enabled state of a service. After attaching it to its targets, confirm by reading the effective policies of the accounts in scope and the state on the service side ([organization-baseline/ADR-0101](../../usecases/organization-baseline/docs/adr/0101-organizational-units-and-policies.md) decisions 4 and 13). What is confirmed is the state at that time, not that the policy changed the state. Every entry only reads and does not change the AWS state.

Perform 1 and 2 below before a change that attaches the policy to an existing organization. When building a new organization from scratch, the organization, members, delegated administrator designation and attachment are created by the same apply in stage 4 of the bootstrap, so 1 and 2 cannot be inserted. Start from 4 after the `<project>-read-only` permission set profiles of security and of the members under the targets become usable in 3.12. Count the waiting limit of 5 from the time those profiles become usable. What 6 records is only the output of 4, the time it first became `✅`, and the registry scanning settings after attaching. With no baseline observation, "pairs enabled before" and "pairs that became enabled" are not separated, and the registry scanning settings are not compared before and after.

1. Before promoting the attaching change, confirm that `inspector-preflight-check` from 3.9 is `✅`. If the trusted access, delegated administrator, or management account service-linked role lines are not `✅`, do not promote
2. Before promoting the attaching change, observe the baseline. No verdict symbols are printed. Paste the output into the Pull Request of the attaching change

   ```sh
   make setup-organization-baseline-inspector-status PROFILE=<security の read-only の profile> ORG_PROFILE=<管理アカウントの profile>
   make setup-organization-baseline-inspector-member-status PROFILE=<対象のメンバーの read-only の profile> MEMBER_ENV=<env>
   ```

   Run `inspector-member-status` for each declared member placed under the targets

   - `inspector-status` prints the state of `INSPECTOR_POLICY` in Root, whether each account has an effective policy if the type is enabled, the per-Region automatic enablement settings read from the delegated administrator, and the state per association and scan type. When the state could not be read per account, it prints 「状態を読めない」 and does not read it as disabled. If automatic enablement has a `true`, ask the owner who set it
   - `inspector-member-status` prints whether `AWSServiceRoleForAmazonInspector2` exists, the type of registry scanning setting per Region, and the frequency and filter per rule. It stops on a response missing a rule's frequency, filter value or type. If the credentials are not the ACTIVE `MEMBER_ENV` account, it stops without reading anything
   - Do not stop even if some members are already enabled. Record them as pairs enabled before. Pairs whose state could not be read count neither as "enabled before" nor as "became enabled"
3. Promote the attaching change. If the admin identity apply fails on permissions, stop and check the denied operation in CloudTrail. Record the time the apply ended
4. Confirm after attaching. If `❌`, wait and retype

   ```sh
   make setup-organization-baseline-inspector-check PROFILE=<security の read-only の profile> ORG_PROFILE=<管理アカウントの profile>
   make setup-organization-baseline-inspector-member-status PROFILE=<対象のメンバーの read-only の profile> MEMBER_ENV=<env>
   ```

   - If the target line is `❌`, `inspector-check` ends without judging the lines for covered accounts, placement, effective policy, association and state
   - If `inspector-check` cannot read the declaration (`inspector_scan_types`, `inspector_code_unavailable_regions` and `policy_targets` in `policies.tf`, and the set of Regions of the delegated administrator designation) as literals, it stops without calling AWS at all. If there are no members placed under the targets, it stops with zero targets
   - Conditions for `✅`: the lines that `INSPECTOR_POLICY` is ENABLED in Root; the policy targets match the declaration by OU ID and type; the accounts the policy covers match the declared members; each member in scope is directly under the declared OU; the effective policies of the accounts in scope match the declaration; the ordinary members in scope are associated with the delegated administrator in all declared Regions (the delegated administrator itself is checked by the delegated administrator designation being itself in all Regions); accounts outside the scope and the management account have no effective Inspector policy; plus four lines per control (EC2 for Inspector.1, ECR for Inspector.2, Lambda standard for Inspector.4, Lambda code for Inspector.3). The four lines become `✅` when every account in scope is ENABLED in all declared Regions (for Lambda code, minus the Regions where it is not offered). The control names refer to the state that the Security Hub control looks at. The entry does not read Security Hub findings
   - In the organization used to develop this repository, `inspector-check` also reads `inspector_on` (a bool literal) in `policies.tf`. While it is `false`, the conditions for `✅` are that the effective policies of the accounts in scope have the stopping shape (the enabled Regions are empty and the disabled Regions match the declared Regions) and that the four lines per control are `DISABLED` in all declared Regions ("How this repository operates (departures from official recommendations)" in [security-tooling/ADR-0401](../../usecases/security-tooling/docs/adr/0401-inspector-scan-types-by-organizations-policy.md)) <!-- sample:line -->
   - In the organization used to develop this repository, a Pull Request that stops or restores Inspector changes `inspector_on` in organization-baseline and account-baseline together, and after the management account's identity root apply, applies the workload roots of the five accounts ("このリポジトリの運用" in [account-baseline/ADR-0104](../../usecases/account-baseline/docs/adr/0104-registry-scanning-in-member-used-regions.md)) <!-- sample:line -->
   - If an ordinary member in scope is not associated with the delegated administrator, or the delegated administrator's own designation in scope is not as declared, that line becomes `❌`, and it ends without reading the scan type states (the state of an unassociated member cannot be read from the delegated administrator). This can also happen during propagation right after attaching, so wait and retype
   - Printed without judging: the state in Regions where Lambda code is not offered (a record of the Region exception; "公式推奨からの逸脱" in [organization-baseline/ADR-0101](../../usecases/organization-baseline/docs/adr/0101-organizational-units-and-policies.md)), and the state of accounts outside the scope
   - Stops without judging: the state field of an account in scope is missing, has an unknown value, or has a per-account failure; the response lacks a requested account; an ancestor chain does not reach Root; a read was denied. An effective policy is read as "none" only when the failure's error code is `EffectivePolicyNotFoundException`, or when the content of a successful response is `{}` with no keys (the shape returned for accounts the policy does not apply to). For other failures, and for content that is an empty string or another unreadable shape that is not `{}`, it stops, printing by name the account where it stopped
5. The waiting limit is **24 hours** from the end of the attaching change's apply. This number has no basis. The AWS documentation does not state how long enablement takes. When this organization expanded the targets of the Inspector policy, the first run, about 2.5 hours after the end of the apply, was all `✅` (it was not run earlier). That is a single observation and is not the basis for the limit. The limit was set as a round length that allows one retry the next day. If it does not become `✅` after the limit, hold the next change that changes the targets, and split where to investigate by the `❌` line. For the Root type, target, covered account or placement lines, read the management account's Organizations settings and CloudTrail; for the association, delegated administrator designation or scan type lines, read the Inspector and IAM service-linked role operations in the CloudTrail of the account and Region shown on the line. Do not detach. Detaching does not revert the enabled state, and after detaching the policy no longer manages the state
6. What to write in the Pull Request that changes the targets: the outputs of 2 and 4 (without dropping lines; no IDs are printed), the time the apply ended and the time `inspector-check` first became `✅`, the "pairs that changed from disabled to enabled" and "pairs enabled before" side by side with the baseline, and the registry scanning settings before and after

Do not test that members and the delegated administrator are denied operations that stop the scan types the policy holds. If not denied, it is a request that actually stops them, and it cannot be made into a form that changes nothing ([ADR-0702](../adr/0702-repository-operations-substrate.md) decision 27). The SCP `deny-detection-stop` that denies stopping operations ([security-tooling/ADR-0201](../../usecases/security-tooling/docs/adr/0201-detection-stop-denied-by-scp.md)) has no targets. Whether the policy can enable the service under this SCP after it is attached is seen in `inspector-check` at the first point when both apply to the same account.

### 3.17 Confirm after attaching the GuardDuty enablement policy

The GuardDuty enablement policy (`guardduty-enablement`), like the Inspector policy, is a policy that distributes the enabled state of a service. After attaching it to its targets (the Security and Workloads OUs, and the management account to which it is attached directly), confirm by reading the effective policies and the detector state ([organization-baseline/ADR-0101](../../usecases/organization-baseline/docs/adr/0101-organizational-units-and-policies.md) decisions 4 and 14, [security-tooling/ADR-0402](../../usecases/security-tooling/docs/adr/0402-guardduty-enablement-by-organization-policy.md)). Before attaching to the management account, the same apply places the GuardDuty service-linked role in the management account. Every entry only reads and does not change the AWS state. Once the type is enabled in the organization, the delegated administrator's per-Region automatic enablement settings no longer apply (even before the policy is attached).

There are two paths.

- A change that changes the targets in an existing organization: start from 1
- Building a new organization from scratch: the organization, members, delegated administrator designation, management account service-linked role and all attachments are created by the same apply in stage 4 of the bootstrap, so 1 cannot be inserted. Start from 3 after the target accounts' read-only profiles become usable (for members, after 3.12). Count the waiting limit of 4 from the time that account's profile becomes usable; what 5 records is only the output of 3 and the time each account first became `✅`

The accounts to confirm are the declared members placed under the target OUs (security, log-archive, dev, stg, prd) and the management account.

1. Before promoting the attaching change, observe the baseline. On the organization side, `guardduty-check` ends at the Root line if `GUARDDUTY_POLICY` is not enabled in Root, and stops with a zero-count error if there is no policy. When attaching for the first time, record that output as is as the baseline. When the type is enabled and the policy exists, check for missing targets on the target line (targets not yet attached become `❌`). Record the result of `guardduty-member-check` on the account side as the pre-promotion baseline, whether `✅` or `❌` (in an account where GuardDuty is already enabled, it can be `✅` before attaching). Paste the output into the Pull Request of the attaching change

   ```sh
   make setup-organization-baseline-guardduty-check PROFILE=<管理アカウントの profile>
   make setup-organization-baseline-guardduty-member-check PROFILE=<対象のアカウントの read-only の profile> MEMBER_ENV=<env。管理アカウントは admin>
   ```

2. Promote the attaching change. If the admin identity apply fails, stop and check the denied operation (`CreatePolicy`, `AttachPolicy`, `CreateServiceLinkedRole`, `GetRole`) in CloudTrail. If `CreatePolicy` is denied, the likely reason is that only the delegated administrator can create the policy; stop and return it (the guarantee scope of security-tooling/ADR-0402). Record the time the apply ended. In the admin identity plan after the apply, confirm that the GuardDuty service-linked role has no diff. If a diff appears, read it attribute by attribute. The CI role does not have update, tag or delete permissions for that role
3. After attaching, retype the entries of 1 for each target account. If `❌`, wait and retype
   - `guardduty-check` stops without judging anything if the credentials are not the organization's management account. If the target line is `❌`, it ends without judging the covered account and effective policy lines. If it cannot read the declaration (`guardduty_features`, `guardduty_runtime_agents` and `policy_targets` in `policies.tf`, and the set of Regions of the delegated administrator designation) as literals, it stops without calling AWS at all. The direct attachment to the management account is always added to the declared targets (organization-baseline/ADR-0101 decision 14)
   - Conditions for `✅` of `guardduty-check`: `GUARDDUTY_POLICY` is ENABLED in Root; the policy targets match the declared OUs by ID and type (ORGANIZATIONAL_UNIT) and the management account by ID and type (ACCOUNT); the accounts covered by the OU targets match the declared members; each member in scope is directly under the declared OU; the effective policies of the members in scope and the management account have only the blocks of the Regions in use, and every block has all the declared protection plans and agent management as `enabled`; members outside the scope have no effective GuardDuty policy
   - `guardduty-member-check` stops without reading GuardDuty if, for a member, the credentials' account ID differs from the `MEMBER_ENV` ID in the account ID parameter shared with the organization; or, with `MEMBER_ENV=admin`, the credentials' account is not the organization's management account, that management account has no account ID parameter shared with the organization, or that parameter does not have all the declared members' envs; or the account is not ACTIVE. `guardduty-check` also maps accounts to envs by ID in the same parameter, not by name. It reads only the Regions in use and does not read other Regions (human principals in members have requests outside the Regions in use denied by the SCP; in the management account, it reads only the declared Regions)
   - Conditions for `✅` of `guardduty-member-check`: in each Region in use, exactly one detector exists and is ENABLED; the foundational detections (`CLOUD_TRAIL`, `DNS_LOGS`, `FLOW_LOGS`), the declared protection plans and Runtime Monitoring agent management are ENABLED; `AWSServiceRoleForAmazonGuardDuty` exists (the role's path is not checked). Like the member check, the `MEMBER_ENV=admin` check does not distinguish the management account of another organization that has a parameter with the same project name and structure. The mapping between the policy's protection plan keys and the feature names the detector returns is not written in the AWS documentation. The entry holds a name mapping table; if it is off, that protection plan's line becomes `❌` and the read name is printed. In that case, add a change that fixes the mapping table
   - In the organization used to develop this repository, `guardduty-check` and `guardduty-member-check` also read `guardduty_on` (a bool literal) in `policies.tf`. While it is `false`, the conditions for `✅` are that the protection plans and agent management in every block of the effective policies are `disabled`, and that in each Region in use of the target account exactly one detector exists with state `DISABLED` ("How this repository operates (departures from official recommendations)" in [security-tooling/ADR-0402](../../usecases/security-tooling/docs/adr/0402-guardduty-enablement-by-organization-policy.md)) <!-- sample:line -->
   - Printed without judging: `ManagedBy` per feature, and features not in the declaration (`AI_ANALYST` and so on)
4. The waiting limit is **24 hours** from the end of the attaching change's apply (the same reasoning as 5 of 3.16; this organization has no measured value for GuardDuty). On the new-organization path, count per account as described in the paths above. If any account and Region does not become `✅` after the limit, write it down, hold the next change that changes the targets, and read the GuardDuty and IAM service-linked role operations in that account's CloudTrail. Do not detach. Even if detached, GuardDuty remains enabled (GuardDuty User Guide)
5. What to write in the Pull Request that changes the targets: the outputs of 1 and 3 (without dropping lines), the time the apply ended, and the time each account first became `✅`

### 3.18 Move permission sets without the ownership tag under CI management

The management account's CI can read and write only permission sets that have the ownership tag (the key and value of the deployment-identity output `identity_center_owner_tag`) (deployment-identity/ADR-0201 decision 3, organization-baseline/ADR-0204 decisions 1 and 11). organization-baseline adds this tag at creation, so newly created permission sets need no human procedure. Permission sets created before the ownership tag condition do not have the tag, so a human adds the tag before the change that restricts CI permissions by the ownership tag is applied to the management account.

Follow this order. An apply of a configuration without the tag declaration tries to remove a human-added tag as a tag not in the declaration (`sso:UntagResource`; CI is not given it, so the apply fails). Between adding the tag and the arrival of the configuration with that declaration, do not insert an apply of the management account's identity root.

1. Merge the change that introduces the ownership tag condition and the tag declaration into the release line. Do not promote to the management account yet
2. With break-glass, confirm that each of the six permission sets of organization-baseline/ADR-0204 decision 1 exists exactly once per name and has no tag with a different value on the ownership key, then add the ownership tag to the six and read it back. If even one deviates, stop without adding
3. Right after step 2, promote the management account's identity root. Do not insert any other promotion of the management account in between. In the promotion plan, confirm that the six permission sets show no diff. If a diff appears, stop without applying

If you promote before step 2, the promotion plan (readable with the CI permissions before the change) shows a diff adding the ownership tag to the six permission sets, and the apply fails because the tagging is denied. Subsequent plans fail because CI cannot read the permission sets without the tag. Recover by performing step 2 with break-glass; do not loosen the CI condition.

### 3.19 When the account ID list parameter disappears

If the account ID list parameter (`/<project>/organization-baseline/account-ids`) created by the management account's identity root disappears, the plans of the roots that read it fail with `ParameterNotFound`. The readers are the management account's workload root (by name) and identity root (during stage 2 of ops-migrate), and the identity roots and workload roots of security, log-archive, dev, stg and prd (by shared ARN). The management account's identity root apply that would recreate the parameter does not get there either, because its Pull Request and promotion plans fail on the same read. Therefore, a human places only the parameter again with an entry, and the subsequent promotion apply aligns it with the declaration ([repository-wide/ADR-0605](../adr/0605-cross-account-values-via-shared-parameter.md) decision 11). The parameter has `prevent_destroy`, so Terraform does not delete the parameter while the declaration remains.

0. Confirm that the latest apply runs at the head of the management account's deployment branch (`admin`) succeeded for both the identity root and the workload root. If they failed, stop: the parameter may have been removed from state, and this procedure cannot restore it
1. Check out the commit of the apply confirmed in step 0 into a clean working tree, and run `make setup-organization-baseline-account-ids-restore PROFILE=<management-account-profile>` there (the entry reads the envs and OUs from the organization-baseline declaration in the working tree, so align the declaration with the applied version). It assembles the value only when exactly one ACTIVE `<project>-<env>` account exists per env directly under the declared OU, shows the value to place, takes the project name as input before placing it, and reads it back to confirm it matches the declaration. If the parameter exists as declared, it does nothing. If it exists and differs from the declaration, it stops without overwriting
2. Open the promotion Pull Request to the management account (if the release line has no commit ahead of `admin`, put one documentation change that selects no plan into the release line). Before merging, confirm the following in the management account's identity root plan of the promotion Pull Request. If any fails, do not merge
   - The parameter is a no-op or an update back to the declaration (stop on create or replacement)
   - The actions on the RAM share (share, parameter association, organization principal) are no-ops or recreation of the lost association
   - The ops-migrate stage 2 checks (reading the record key's alias, the key's postcondition, the precondition of the ops role's inline policy) pass. If the plan cannot determine them, wait until apply (troubleshooting in the [ops-ledger runbook](ops-ledger.md))

   After merging, confirm that the identity root and workload root applies succeeded
3. With `make setup-organization-baseline-member-accounts-check PROFILE=<management-account-profile>`, confirm that the envs, IDs and OUs match the value of the shared parameter
4. Confirm that the ten plans in total for the identity roots and workload roots of security, log-archive, dev, stg and prd (of the next Pull Request or promotion) do not fail on reading the shared parameter. Do not count plans skipped because they were not selected
