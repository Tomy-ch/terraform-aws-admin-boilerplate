# ADR-0101: Fix internally the OU tree and the content and attachment targets of SCPs, RCPs, declarative policies and enablement policies

- Status: Accepted
- Date: 2026-11-19
- Scope: organization-baseline
- Related: repository-wide/ADR-0204, repository-wide/ADR-0207, repository-wide/ADR-0209, repository-wide/ADR-0301, repository-wide/ADR-0402, repository-wide/ADR-0602, repository-wide/ADR-0702, organization-baseline/ADR-0001, organization-baseline/ADR-0201, organization-baseline/ADR-0202, organization-baseline/ADR-0204, account-baseline/ADR-0201, security-tooling/ADR-0401, security-tooling/ADR-0402

## Context

An OU is the unit to which SCPs, RCPs and declarative policies are attached, and OUs are divided by which prohibitions apply to which accounts. The AWS whitepaper "Organizing Your AWS Environment Using Multiple Accounts" lists OUs such as Security, Infrastructure, Workloads (Prod and NonProd), Sandbox, Policy Staging and Suspended, and says to create only the ones needed. The SRA checklist makes the Infrastructure OU a MUST. Well-Architected (the 2026-11-16 edition) FND02-BP06 recommends building a data perimeter with SCPs and RCPs, and FND02-BP01 and FND01-BP01 recommend binding member roots and the stopping of detection with SCPs.

SCPs and RCPs do not apply to the management account. SCPs also apply to member roots, and do not apply to service-linked roles. A policy attached to the root applies to every account, so AWS recommends testing a new policy on a small scope before attaching it to the root.

## Decision

1. Fix the OU tree internally. Place Security and Workloads directly under Root, and Prod and NonProd under Workloads. Do not put the management account in an OU.
2. Generate the content and attachment targets of policies internally, and do not take them as inputs (repository-wide/ADR-0204 (no-generic-escape-hatch) decision 1, repository-wide/ADR-0301 decision 6). Do not touch `FullAWSAccess` and `RCPFullAWSAccess` (the deny-list approach).
3. The only policy attached to Root is the denial of leaving the organization and closing accounts (`deny-leave-and-close`). It is the same statement as the default control that AWS does not attach to an organization created through the API.
4. Confirm a new policy's document and attachment targets with Unit Tests, Policy Tests and plan, and attach it directly to its targets. Do not keep an OU and accounts for testing the effect in a live environment before attaching (a deviation from the official recommendation). After attaching, confirm that paths that must not stop do not stop, by the success of each env's CI plan and apply that ran after the apply that changed the targets or statements. Do not confirm the denial itself (decision 11). For enablement policies (decisions 13 and 14), after attaching, confirm by reading that the effective policy of the accounts in scope and the state on the service side match the declaration. What is confirmed is the state at that time, not that the policy changed the state. Confirm an RCP by reading right after attaching it, and do not mix a change that changes its attachment targets into the same promotion as other changes. If mixed, access stopped by the RCP cannot be told apart from access broken by the other changes. Place only the body of `deny-detection-stop` and attach it nowhere. Attaching it is a separate change that has a procedure to confirm that the exception for the security CI apply works (security-tooling/ADR-0201 (detection-stop-denied-by-scp) decision 7).
5. The SCPs and their attachment targets are as follows.

   | policy | What it denies | Attachment target |
   | --- | --- | --- |
   | `deny-leave-and-close` | Leaving the organization, closing an account | Root |
   | `deny-bootstrap-role` | Every request by `OrganizationAccountAccessRole` and the bootstrap read role (organization-baseline/ADR-0203) | Each member account that is not bootstrapping |
   | `deny-state-write` | Writing objects in a member's state Bucket. Excludes the CI apply-family and lock-release roles and the break-glass role (repository-wide/ADR-0602 decision 11) | Security, Workloads |
   | `protect-governance-roles` | Changes to the break-glass role and the bootstrap read role (organization-baseline/ADR-0203). Excludes the StackSets execution role (`stacksets-exec-*`) (organization-baseline/ADR-0202). Writes to IAM Identity Center roles (path `/aws-reserved/sso.amazonaws.com/`) and SAML providers (`saml-provider/AWSSSO_*`). No exceptions | Security, Workloads |
   | `deny-root-user` | Root requests without `aws:AssumedRoot` | Security, Workloads |
   | `deny-iam-user` | Creating IAM users and long-term credentials | Security, Workloads |
   | `deny-detection-stop` | Operations that stop or hide the organization's detection (stopping, deleting or changing the organization trail; changing the Log Group, key, alarm or role for its delivery to CloudWatch Logs; enabling or disabling GuardDuty, Inspector, Macie or Security Hub, or enabling or disabling Config aggregation, removing members, changing organization settings or suppression rules; changing the GuardDuty notification rule, the alarm that watches the notification path, or the dead-letter queue and its key). Excludes the security CI apply role (stopping and deleting the trail are not excluded; the dead-letter queue statement also excludes root sessions from `sts:AssumeRoot`) | None (decision 4) |
   | `deny-baseline-stop` | Stopping and changing account-baseline's per-account safe-side settings (stopping and deleting the Config recorder and delivery channel, deleting the Access Analyzer analyzer, disabling EBS default encryption, changing the account's Public Access Block, VPC Block Public Access, EMR block public access, SSM settings or account alias). Excludes each account's CI apply role (account-baseline/ADR-0201 decision 2) | Security, Workloads |
   | `protect-log-vault` | Changes to log-archive's evidence vault (audit-evidence): its Bucket, key and alias, CloudWatch Logs delivery and Log Group, alarm, and replication role; and changes to the ops-migrate records (ops-ledger): its Bucket, key and alias, and CloudWatch Logs delivery and Log Group. Excludes the log-archive CI apply role (the vault Bucket's inventory configuration also excludes the Batch Replication role). audit-evidence/ADR-0105 and ops-ledger/ADR-0105 hold the content | Security |
   | `deny-enable-region` | Enabling opt-in regions (account:EnableRegion), and requests outside the used regions (repository-wide/ADR-0209). The latter excludes the `NotAction` Actions of decision 12 (the AWS example list and `chatbot:*`), the CI plan and apply roles of member envs (limited by that env's account ID), the break-glass role of a member account that is bootstrapping (limited by that account's ID; decision 9), and privileged sessions from `sts:AssumeRoot` | Security, Workloads |
   | `data-perimeter-prod-resources` | Operations on resources in the Prod OU (including role assumption) | NonProd |

   The statements on IAM Identity Center roles and SAML providers exist because the state key's Key Policy names the readers of outputs by the name pattern of permission set roles (state-backend/ADR-0201 decision 10). They keep member principals from creating or rewriting roles that match that pattern and the SAML providers those roles' trust points to. In members, Identity Center places these with a service-linked role, which SCPs do not affect. The Actions are limited to the same write verbs as the other statements (`iam:Attach*`, `Create*`, `Delete*`, `Detach*`, `PassRole`, `Put*`, `Tag*`, `Untag*`, `Update*`), not `*`. This is because `*` includes even the assumption Actions that have the role's ARN as Resource.

   `account-baseline` decides the content of the denial of stopping per-account safe-side settings and of the denial of enabling opt-in regions (Security, Workloads). repository-wide/ADR-0209 decides the set of used regions and that requests outside it are denied, and this use case decides the shape of the statement. `security-tooling` decides the content of the denial of operations that stop or enable the organization's detection (the organization trail and its delivery to CloudWatch Logs, GuardDuty and its notifications, Inspector, Security Hub, Config aggregation) (`deny-detection-stop`). `audit-evidence` decides the content of the denial that protects the audit log vault and its key (Security). This use case attaches them.

6. The RCPs and their attachment targets are as follows. Both target S3, KMS and Secrets Manager resources and role assumption (`sts:AssumeRole`), and exclude AWS service principals (`aws:PrincipalIsAWSService`). They do not target Web Identity and SAML assumption. GitHub OIDC and Identity Center access use them.

   | policy | What it denies | Attachment target |
   | --- | --- | --- |
   | `data-perimeter-org-principals` | Principals outside the organization | Security, Workloads |
   | `data-perimeter-prod-principals` | Principals outside the Prod OU. Only role assumption is open to principals of the management account | Prod |

7. Fix with the EC2 declarative policy (`ec2-defaults`): serial console disabled, denial of new public sharing of AMIs (`block_new_sharing`), denial of public EBS snapshots (`block_all_sharing`), and enforcement of IMDSv2 (`http_tokens = required`, hop limit 2, `http_tokens_enforced = enabled`). Do not attach VPC Block Public Access, allowed AMIs, VPC encryption controls or cost allocation. The attachment targets are Security and Workloads, and before attaching, a person checks the impact with the account status report. However, accounts created when standing up a new organization have no resources, so take the report after attaching, and then use it for the check before a change that changes the values or attachment targets of `ec2-defaults`. It may be attached to its targets in stages.
8. Write `deny-root-user` in the form that the IAM condition keys documentation shows (`ArnLike aws:PrincipalArn = arn:aws:iam::*:root` and `Null aws:AssumedRoot = true`). A privileged session from `sts:AssumeRoot` is the recovery path when break-glass cannot be used (repository-wide/ADR-0301 decision 19), and no SCP denies the Actions of its task policies (S3UnlockBucketPolicy and SQSUnlockQueuePolicy) to root sessions.
9. The break-glass role is an exception to SCPs only for `deny-state-write` and for the denial, in a member account that is bootstrapping, of requests outside the used regions of decision 12 (repository-wide/ADR-0301 decision 19). An account that is bootstrapping is an account in `bootstrapping`, which the management account's identity root passes to organization-baseline. The latter exists because the bootstrapping procedure's deletion of the default VPC (account-baseline/ADR-0105 decision 2) writes outside that account's used regions. The exception is limited by both the name and that account's ID, and it goes away with the change that closes bootstrapping (removing the account from `bootstrapping`).
10. The exceptions of `deny-state-write` name the CI apply-family and lock-release roles of each member env (security, log-archive, dev, stg, prd) with the env fixed. Do not make a role whose name matches only in part an exception. The state of the bootstrapping components is kept in the management account's state Bucket (repository-wide/ADR-0604 decision 6), and the first writer of objects in a member's state Bucket is the apply-identity role of the adoption CI. What `OrganizationAccountAccessRole` creates during bootstrapping is the Bucket and its configuration. Writing its objects is denied by `DenyObjectWriteByOthers` in the state Bucket's Bucket Policy (`modules/s3`), and `plan.state_backend_write_deny` checks that shape. Therefore `deny-state-write` is attached to its targets without waiting for bootstrapping, and applies to a created account from the time that account is placed in a target OU.
11. Do not test in a live environment that SCPs and RCPs actually deny requests. Do not place an entry point that sends requests to be denied. The only principal that could test is the break-glass role of the account of the env being protected, and if the request were not denied, it would actually change detection or safe-side settings in that account. Unit Tests and Policy Tests check the shape of the documents. That paths that must not stop do not stop is checked, as in decision 4, by the success of each env's CI plan and apply. The success of an apply with no diff is not taken as evidence that an exception path was used.
12. Write the denial of requests outside the used regions in the form of the AWS example SCP ("Deny access to AWS based on the requested AWS Region" in aws-samples/service-control-policy-examples). `Effect` is Deny, `NotAction` is the example list plus `chatbot:*`, `Resource` is `"*"`, and the conditions are `StringNotEquals aws:RequestedRegion` (the used regions) and `ArnNotLike aws:PrincipalArn` (the exceptions), plus `Null aws:AssumedRoot = "true"` for decision 8. The exceptions are the CI plan and apply roles of member envs, which read and write the controls of every region enabled by default, and the break-glass role of a member account that is bootstrapping (decision 9). Both are limited by both the name and that account's ID. The break-glass role of an account that is not bootstrapping is not an exception.
    `chatbot:*` is Amazon Q Developer in chat applications (formerly AWS Chatbot), the notification destination (ops-notification). Chatbot is a global service, and its documentation (Administrator Guide "Getting started") asks that a policy denying access to regions allow access to the global Chatbot. The AWS Control Tower region deny control (GRREGIONDENY) also has `chatbot:*` in `NotAction`. The example's README says to replace the list with the global services the organization uses. Authorizing a Slack workspace can only be done in the console, and a human principal needs to reach the Chatbot API outside the used regions. Whether a Chatbot Action can be called is decided by the IAM Allow.
13. Enable Inspector scans with the Amazon Inspector enablement policy (`inspector-scans`). security-tooling/ADR-0401 decides the scan types to enable and the regions per scan type, and this ADR does not restate them. The regions are limited to within the used regions of repository-wide/ADR-0209 decision 8. `disable_in_regions` is empty, and `ALL_SUPPORTED` and the child policy operator restriction (`@@operators_allowed_for_child_policies`) are not used. The attachment targets are Security and Workloads. Attach it after designating the Inspector delegated administrator. Do not attach it to the management account.
    In the organization used to develop this repository, except during the monthly inspection, `enable_in_regions` is empty and the regions that security-tooling/ADR-0401 enables are written in `disable_in_regions` (the "This repository's operation (deviation from the official recommendation)" section of security-tooling/ADR-0401). The attachment targets and not using `ALL_SUPPORTED` and the operator restriction do not change. <!-- sample:line -->
14. Enable GuardDuty and protection plans with the Amazon GuardDuty enablement policy (`guardduty-enablement`). security-tooling/ADR-0402 decides the protection plans and regions to enable, and this ADR does not restate them. The regions are limited to within the used regions of repository-wide/ADR-0209 decision 8, written as one block per region, with no `default` block. `disabled` and the child policy operator restriction (`@@operators_allowed_for_child_policies`) are not used. The attachment targets are Security and Workloads. Attach it directly to the management account, and before attaching, place the GuardDuty service-linked role in the management account in the same root (without the role, the policy does not enable GuardDuty in the management account). Attach it after designating the GuardDuty delegated administrator.
    In the organization used to develop this repository, only `disabled` is used as the value, and `enabled` is not used (the "This repository's operation (deviation from the official recommendation)" section of security-tooling/ADR-0402). The attachment targets and not using the `default` block and the operator restriction do not change. <!-- sample:line -->

## Deviation from the official recommendation

The record under repository-wide/ADR-0207 (default-value-policy) decision 11.

- Recommendation departed from: the condition shape of the AWS example SCP "Deny access to AWS based on the requested AWS Region"
- Reason: the example's conditions also deny privileged sessions from `sts:AssumeRoot`, and deny the recovery Actions (decision 8) outside the used regions. Adding `Null aws:AssumedRoot = "true"` excludes them
- Use case constraint: no SCP denies recovery Actions to root sessions (decision 8)
- Impact
  - security: root sessions can call, even outside the used regions, only the Actions that the task policy allows
  - availability: unchanged
  - cost: unchanged
- Alternative: keep the example's conditions (breaks decision 8)
- Conditions for revisiting: when AWS documents that AssumeRoot sessions are treated separately in SCP evaluation

The following is the record of the scope for testing before attaching a new policy (decisions 4 and 11).

- Recommendation departed from: testing a new policy on a few accounts placed in a testing OU (Policy Staging) before widening it (the Policy Staging OU of the whitepaper in Context, and AWS's recommendation to test on a small scope)
- Reason: there are no testing accounts. The only accounts that could serve as the test vessel are the accounts of the envs being protected, and if a request were not denied, it would actually change detection or safe-side settings there
- Use case constraint: policies are generated internally (decision 2), and Unit Tests and Policy Tests fix the documents and attachment targets. A path that stopped after attaching shows up as a failure of each env's CI plan and apply
- Impact
  - security: when a statement error fails to deny a request that should be denied, it goes unnoticed even after attaching (not guaranteed)
  - availability: a wrong SCP can stop the legitimate paths of every account under its targets. If they stop, the CI failure makes it noticed, and a change that removes it is promoted
  - cost: there is no cost of testing accounts
- Alternatives
  - Move the dev account into a testing OU and test: during that time, dev's apply and the ops-migrate acceptance stop, and requests that stop detection are sent in dev
  - Keep a dedicated testing account: the cost and operation of the account and of the CI paths in it increase
- Conditions for revisiting: when it is decided to keep a dedicated testing account

The `NotAction` list is the example list plus `chatbot:*`, and includes `config:*`, `kms:*` and `sts:*`. The original does not give the reason the example excludes them. Adding `chatbot:*` is the replacement the example's README asks for, and it follows what the Chatbot documentation asks and the list of the Control Tower control, so it is not recorded as a deviation from the official recommendation (decision 12).

Decision 13 can have scan types written to only part of the used regions. repository-wide/ADR-0209 (default-regions-for-regional-controls) decision 7 asks this use case's ADR for a record in the form of repository-wide/ADR-0207 (default-value-policy) decision 11. The record of the part that departs from the AWS official recommendation (the Lambda code scanning row of the AWS Security Reference Architecture checklist) is held by the "Deviation from the official recommendation" section of security-tooling/ADR-0401.

- Recommendation departed from: the rule of repository-wide/ADR-0209 decision 1 (place costly detection in all of the used regions). `inspector-scans` writes Lambda code scanning only to those used regions where Inspector offers it. This applies when the provider's region is a region without that offering. security-tooling/ADR-0401 decision 2 holds which regions those are
- Reason: Inspector does not offer Lambda code scanning in regions without that offering (Context of security-tooling/ADR-0401)
- Use case constraint: this use case fixes the policy's regions to the used regions and has no way for users to add or remove regions (decision 2). The AWS documentation does not describe the behavior when a region without the offering is written in the policy, and it is not tested in a live environment (it would be a test in the breaking direction). Other than writing only to regions with the offering, there is no form that places it in all of the used regions
- Impact
  - security: in regions without the offering, Inspector does not scan the code of Lambda functions (dependency packages are checked by Lambda standard scanning in all of the used regions)
  - availability: no impact
  - cost: no charges arise for the regions without the offering
- Alternatives
  - Also write the regions without the offering in the list: the behavior is not documented, and it is not tested
  - Write Lambda code scanning to no region: the scan type written to only part of the set disappears, but detection in the regions with the offering is given up (Option D of security-tooling/ADR-0401)
  - A control that denies use of Lambda in regions without the offering: outside the scope of this repository
- Conditions for revisiting: when Inspector offers Lambda code scanning in the regions without the offering (the "Conditions for revisiting" section at the end)

## Alternatives considered

### Option A: Create an Infrastructure OU (the SRA checklist form)

There is no dedicated account to hold shared networking or ECR, so the OU would be empty. OUs can be added later and accounts moved.

### Option B: Also use an allow-list SCP (remove `FullAWSAccess` and enumerate the services used)

Every time a use case is added, the services used have to be added to the SCP, and forgetting one stops CI and human work. Enumerating what is denied with a deny-list lets Policy Tests see what is denied.

### Option C: Attach policies to Root so they apply to every account

Attaching to Root means an error stops every account in the organization. The denials applied to Security and to Workloads cannot be separated.

### Option D: Fix VPC Block Public Access with a declarative policy

There are use cases that need an internet gateway (a public ALB and so on), so an exclusion design is needed first.

### Evaluation

| Axis | Option A | Option B | Option C | Option D | Adopted |
| --- | --- | --- | --- | --- | --- |
| Security | Same | High | Medium (applied to everything untested) | High | High |
| Testability | Same | Low (what is denied is not enumerated) | Low | Medium | Medium (Policy Tests; not tested in a live environment) |
| Contract Clarity | Low (an empty OU) | Low | Medium | Medium | High |
| Maintainability | Medium | Low (the SCP changes for each use case) | Medium | Low (managing exclusions) | High |
| Scope Control | Low | Low | Medium | Low | High |

See repository-wide/ADR-0101 (architecture-principles) for the definitions of the axes.

## What is deliberately given up

- A way for users to add or remove SCPs, RCPs, declarative policies and enablement policies
- Denying unused services wholesale with SCPs
- Denying principals outside Prod the assumption of roles from the management account

## Guarantee scope

- Guaranteed: the shape of the policy documents, and that in the reference plan the attachment targets to Root, each OU and the management account match the declaration (`plan.organization_baseline_scp`)
- Guaranteed: no SCP denies the `sts:AssumeRoot` recovery Actions to root sessions (same)
- Not guaranteed: SCPs and RCPs actually deny requests. They are not tested in a live environment, and only the shape of the documents and attachment targets is checked (decision 11)
- Not guaranteed: operations by principals of the management account. SCPs and RCPs do not apply to the management account
- Not guaranteed: operations by service-linked roles. SCPs and RCPs do not apply to service-linked roles
- Not guaranteed: preventing the CI plan and apply roles, service-linked roles and principals of the management account from acting outside the used regions. Preventing the `NotAction` Actions of decision 12 (global services, and `config:*`, `kms:*`, `chatbot:*` and so on) from being called outside the used regions
- Not guaranteed: a principal in a member that can change the CI roles (the member's apply-identity role, the break-glass role) rewriting a CI role and writing to state
- Guaranteed: the scan types and regions in the `inspector-scans` document match the declaration, the policy type is among the types enabled in the organization, and no Inspector-type policy absent from the declaration is in the plan (`plan.organization_baseline_scp`). The use case's root passes the used regions from `used_by_partition` of `default-regions` (Contract Test)
  - In the organization used to develop this repository, it matches exactly one of the declared forms (during inspection or while stopped), with no mix of scan types and regions (`PLAN-ORG-13`) <!-- sample:line -->
- Guaranteed: the `guardduty-enablement` document holds the declared protection plans and agent management, for each used-region block, all as `enabled` under `@@assign`, and has no `default` block, and no GuardDuty-type policy absent from the declaration is in the plan (`plan.organization_baseline_scp`). The use case's root passes the used regions from `used_by_partition` of `default-regions` (Contract Test)
  - In the organization used to develop this repository, while the switch is in the stopped form, it holds `disabled` instead of `enabled` (Unit Tests and Contract Tests check against the switch `guardduty_on`). A form that mixes `enabled` and `disabled` is rejected (`PLAN-ORG-14`) <!-- sample:line -->
- Not guaranteed: the causation that the enablement policy changed the state. In accounts that were enabled before attaching, the confirmation only sees that the state matches. The confirmation after attaching does not observe the effect on accounts that newly join the organization or move into an OU
- Not guaranteed: the members' service-linked roles (a precondition for the enablement policy to take effect)
- Not guaranteed: the denial of operations that stop or hide the organization's detection. `deny-detection-stop` has no attachment target (decision 4)
- Not guaranteed: after `deny-detection-stop` is attached, the enablement policy can enable the services. The AWS documentation does not describe the principal that performs enablement through the policy
- Not guaranteed: when standing up a new organization from scratch, AWS accepts enabling the type before trusted access and the designation of the delegated administrator
- Not guaranteed: Inspector in the management account. This policy is attached to OUs, and the management account is not in an OU
- Not guaranteed: GuardDuty finds the role when the policy is attached right after the role is placed in the management account (IAM propagation delay)
- Not guaranteed: members and the delegated administrator are denied operations that stop the scan types the policy holds (AWS specification; it is a request that stops things if not denied, so it is not tested in a live environment). The behavior when the type is disabled and when the policy is removed

## Verification

- Unit Test: `internal/organization/tests/organization.tftest.hcl` fixes the OU tree, the list and kinds of policies, the documents, the attachment targets and the document sizes
- Policy Test: `conftest/plan/organization_baseline_scp.rego` (`PLAN-ORG-*`) checks the documents and attachment targets with paths and IDs built from the organization, Root and OU values of the mock plan. It is not applied to real plans
- Policy Test: `PLAN-ORG-09` checks that `deny-baseline-stop` denies, on Resource `*`, every Action that stops or changes account-baseline's settings, with the only exception being the CI apply roles of member envs, and that `deny-enable-region` denies `account:EnableRegion` unconditionally. The canonical list of denied Actions is account-baseline/ADR-0201 (baseline-settings-changed-only-by-ci-apply), and Unit Tests fix the same list
- Policy Test: `PLAN-ORG-12` checks that `deny-detection-stop` denies every pair of Action and Resource of security-tooling/ADR-0201 (detection-stop-denied-by-scp) decision 1, that the only exceptions are the ARN of the security account's CI apply role and the root sessions in the dead-letter queue statement, and that the statements for stopping and deleting the trail have no conditions. The canonical list of denied Actions is security-tooling/ADR-0201 (detection-stop-denied-by-scp), and Unit Tests fix the same list
- Policy Test: `PLAN-ORG-04` allows `NotAction` only in statements whose whole shape a dedicated rule closes (the denial of requests outside the used regions; the `NotAction` statement of `deny-enable-region`), and checks that such a statement is a Deny on Resource `"*"` with no `Action` and no `NotResource`. It reads the denied scope as the Actions not in the list, and the same rule also checks that recovery Actions are not denied to root sessions
- Policy Test: `PLAN-ORG-15` checks that there is exactly one statement denying requests outside the used regions (the `NotAction` statement of `deny-enable-region`), that the statements of `deny-enable-region` are only that one and the denial of enabling opt-in regions, that its keys are only Sid, Effect, NotAction, Resource and Condition, that `NotAction` matches the declaration (the AWS example list and `chatbot:*`) down to the count, and that the conditions are only the three: used regions, exceptions and `Null aws:AssumedRoot`. The exceptions match, with no duplicates, the union of the 10 CI roles (built from the declared account IDs and the project in the policy name) and the break-glass role of each bootstrapping env (built from the declared account ID and the path and name of the break-glass role in the plan). The bootstrapping envs are the declared member envs that have no attachment of `deny-bootstrap-role` in the plan
- Policy Test: `PLAN-ORG-00` and `PLAN-ORG-01` accept an empty list of attachment targets only for `deny-detection-stop`, and check that no attachment in the plan targets it
- Live environment: after an apply that changed attachment targets or statements, check that paths that must not stop do not stop, by the success of each env's CI plan and apply. Do not confirm the denial itself (decision 11)
- Enablement policies: Unit Tests (exact match of the document and the attachment targets), Contract Tests (a run that replaces the set of regions), `plan.organization_baseline_scp` (`PLAN-ORG-13` and `PLAN-ORG-14`), `conftest/hcl/resource_order` (the attachment has an explicit dependency on the delegated administrator designation, and the attachment of the GuardDuty policy to the management account also has an explicit dependency on the GuardDuty service-linked role). In the live environment, for Inspector, `make setup-organization-baseline-inspector-check` checks the effective policy of the accounts in scope and the per-scan-type state read through the Inspector API, separately for each scan type. For GuardDuty, `make setup-organization-baseline-guardduty-check` checks the attachment targets (including the direct attachment to the management account), the accounts covered and the effective policy (including the management account), and `make setup-organization-baseline-guardduty-member-check` checks the detector and protection plans of each target account itself (including the management account). When the scope is empty, they do not end in success. The runbook holds the upper limit on how long to wait after attaching until the confirmation passes
  - In the organization used to develop this repository, the three entry points check the effective policy and state according to the declared form (for Inspector, during inspection or while stopped; for GuardDuty, the stopped form) <!-- sample:line -->

## Consequences

A change that adds a policy or changes attachment targets or statements is a change to this use case. A change that changes the attachment targets of an RCP is not mixed into the same promotion as other changes (decision 4).

## Conditions for revisiting

- When it is decided to create shared networking or ECR accounts (Infrastructure OU)
- When an operation for closing accounts starts (Suspended OU)
- When the set of used regions changes (repository-wide/ADR-0209)
- When the prohibitions to apply to dev and to stg diverge
- When a use case with a public path designs an exclusion for VPC Block Public Access
- When AWS changes what SCP and RCP evaluation covers (the management account, service-linked roles, AssumeRoot sessions)
- When it is decided to keep a dedicated testing account (decisions 4 and 11)
- When Inspector offers Lambda code scanning in the regions without the offering
- When AWS publishes the quota for Inspector policies
