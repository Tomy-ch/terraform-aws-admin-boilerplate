# ADR-0404: Do not hold Security Hub CSPM standards and organization configuration in Terraform; hold only the delegated administrator designation

- Status: Accepted
- Date: 2026-12-19
- Scope: security-tooling
- Related: repository-wide/ADR-0204, repository-wide/ADR-0206, repository-wide/ADR-0207, repository-wide/ADR-0209, repository-wide/ADR-0601, organization-baseline/ADR-0101, security-tooling/ADR-0001, security-tooling/ADR-0201, security-tooling/ADR-0301

## Context

`organization-baseline` sets security as the Security Hub CSPM delegated administrator in each region in use (security-tooling/ADR-0001 (security-account-delegated-admin)). This designation enables Security Hub CSPM in the security account in that Region (Security Hub User Guide "Designating a delegated administrator").

The Security Hub User Guide recommends the Security Hub CSPM declarative policy for organization management, and calls central configuration legacy. The two are mutually exclusive (same source, "Central configuration"). The Security Tooling account section of AWS SRA says "You MUST use the Security Hub CSPM central configuration feature from the delegated administrator account", and makes per-account, per-Region configuration a MUST when central configuration is not used. When the two disagree, the User Guide is followed under repository-wide/ADR-0207 (default-value-policy) decision 3.

Security Hub CSPM is charged by the number of security checks, finding ingestions and rule evaluations. Security checks require AWS Config, whose configuration items are charged separately. The free trial is 30 days, and is given per pair of enabled account and Region. During the trial, an estimate of the monthly cost of continued use is shown (the AWS Security Hub CSPM pricing page). The console's Usage shows the number of security checks and findings, and the remaining free trial, for that account and Region only (Security Hub User Guide "Free trial"). The amount depends on the number of resources and the number of accounts and Regions enabled, and differs for each organization that uses this repository.

security-tooling/ADR-0301 (no-organization-config-rules) does not distribute the rules in the standards (kind A) as Config organization rules. Their evaluation is limited to where a Security Hub CSPM standard is enabled (decision 2 of the same).

The statement `DenySecurityHubChange` of the SCP `deny-detection-stop` (security-tooling/ADR-0201 (detection-stop-denied-by-scp)) denies, in the accounts of the OUs it is attached to, enabling Security Hub CSPM (`EnableSecurityHub`), stopping standards (`BatchDisableStandards`), changing controls, and changing and removing the organization configuration and configuration policies, except for the security CI apply role. It also denies enabling standards (`BatchEnableStandards`), adding members (`CreateMembers`; in organization accounts, other than the management account, in which Security Hub CSPM is disabled, this enables Security Hub CSPM and the default standards), and enabling finding ingestion for a product (`EnableImportFindingsForProduct`). It does not deny creating and associating configuration policies. SCPs do not apply to the management account (decision 4 of the same).

## Decision

1. Do not hold Security Hub CSPM standards, controls, the organization configuration (auto-enablement in new accounts), central configuration's configuration policies, the Organizations Security Hub CSPM policy, or Region aggregation in Terraform.
2. Keep the delegated administrator designation held by `organization-baseline`. Do not import into Terraform the Security Hub CSPM hub that the designation enabled in the security account.
3. A change that adds organization configuration to Terraform revises this ADR.

## Alternatives considered

### Option A: Distribute the Security Hub CSPM declarative policy from `organization-baseline`

This is the method the Security Hub User Guide recommends. This repository would fix the standards to enable and their scope before users make their cost decision.

### Option B: Configure standards in the organization's accounts and the regions in use through central configuration

This follows the AWS SRA MUST. Like Option A, it fixes the cost. It relies on a method the User Guide calls legacy; the two are mutually exclusive, and moving to Option A requires stopping central configuration (User Guide).

### Option C: Also remove the delegated administrator designation

The security hub would not be enabled either. Users would lose the organization entry point for enabling it. It also departs from the decision to gather detection delegated administrators in security (security-tooling/ADR-0001).

### Evaluation

| Aspect | Adopted option | Option A | Option B | Option C |
| --- | --- | --- | --- | --- |
| Match with official recommendations | Departs | Matches (User Guide) | Matches (SRA) | Departs |
| Users can decide the cost | Yes | No | No | Yes |
| Entry point for enabling | Designation exists | — | — | None |

## Departures from official recommendations

The record under repository-wide/ADR-0207 (default-value-policy) decision 11.

- Official recommendations departed from: the Security Hub User Guide's management of the organization through the Security Hub CSPM declarative policy. AWS SRA's "You MUST use the Security Hub CSPM central configuration feature from the delegated administrator account", and the MUST to configure per account and Region when central configuration is not used
- Reason for departing: The cost of keeping standards enabled at all times depends on the number of resources and of accounts and Regions, and differs for each user. This repository cannot decide to bear that cost on users' behalf
- Use-case constraint: Which method holds organization configuration is decided together with its location (the management account's `organization-baseline`, or the delegated administrator security) and that path's CI role and SCP exception (security-tooling/ADR-0201 decisions 2 and 4). Holding the configuration fixes the method and scope, deciding them before users make their cost decision
- Consequences: the "Consequences" section below
- Alternatives: Options A and B in "Alternatives considered"
- Conditions for revisiting: the section at the end

<!-- sample:begin -->
## How this repository operates (departures from official recommendations)

This section applies only to the organization used to develop this repository. For the standards part of decision 1, this section takes precedence over decision 1.

1. In each region in use (repository-wide/ADR-0209 (default-regions-for-regional-controls) decision 8) of the security account, an internal module of this use case holds the subscriptions to AWS Foundational Security Best Practices v1.0.0 and CIS AWS Foundations Benchmark v1.2.0 as Terraform resources.
2. The subscriptions are placed only during the monthly inspection. At other times, no subscription is placed. The change that places them and the change that removes them are each one Pull Request, applied by the CI apply of the security workload root.
3. Whether to place or remove is held as a fixed value inside the use case, and is not an input of this use case (repository-wide/ADR-0204 (no-generic-escape-hatch)).
4. The destroy that removes the subscriptions calls `BatchDisableStandards`. The caller is the security CI apply role, which is the exception to `DenySecurityHubChange` (security-tooling/ADR-0201 decision 2). The SCP does not change.
5. deployment-identity/ADR-0201 (enumerated-permissions) decision 13 owns the CI role's permissions, and repository-wide/ADR-0209 decision 4 owns the Deny on Regions outside those in use.
6. The hub, controls, the organization configuration and member accounts' standards are not held, as decision 1 says. Only the security account's resources are evaluated at the inspection.

The record under repository-wide/ADR-0207 decision 11.

- Recommendation departed from: keeping standards enabled continuously after resources are placed, which this use case's README recommends to users
- Reason for departing: This organization is for development and verification, and does not pay the cost of keeping standards enabled at all times. Evaluation results are read at the monthly inspection
- Use-case constraint: The only principal that can stop standards in the security account is the security CI apply role, the exception to `DenySecurityHubChange`. To have a path to stop them without changing the SCP, the standards subscriptions are held as Terraform resources and removed by destroy
- Consequences
  - security: Outside the inspection, the security account's controls are not evaluated. Evaluation of kind A (security-tooling/ADR-0301 decision 2) also does not take place outside the inspection. The after-the-fact detection through Security Hub's ECS controls in repository-wide/ADR-0601 (change-delivery-path) decision 23 does not hold in this organization. Only the security account subscribes to standards, and only during the inspection, so controls in the accounts that place ECS resources are not evaluated. Only the `check` block remains for after-the-fact detection. A change that adds a use case using the list in decision 20 checks after-the-fact detection in this organization on this premise
  - availability: No effect
  - cost: Security check charges are limited to the period the subscriptions are placed. Standards enabled outside Terraform are not stopped by this value (they are not in state)
- Alternatives
  - Place the subscriptions at all times: the cost is paid at all times
  - Add a human-path exception to the SCP, and have a human stop and restore standards in the console: this opens a hole in the denial of operations that stop detection (not taken, for the same reason as security-tooling/ADR-0201 Option D)
  - Stop them outside Terraform with the exception role's credentials at each inspection: this uses the exception role outside the CI apply (repository-wide/ADR-0601)
- Conditions for revisiting
  - When the monthly inspection is discontinued
  - When it is decided to pay the cost of keeping standards enabled at all times
  - When organization configuration is added to Terraform (decision 3)
  - When a use case using the list in decision 20 (repository-wide/ADR-0601) is added

Guaranteed: with the place value, the internal module holds two standards subscriptions per region in use, and with the remove value it holds no subscription (the internal module's and this use case's Unit Test; mock).

Not guaranteed: that the change removing the subscriptions lands after the inspection (it is an operation, and there is no check). That the standards actually stopped after removal (a human checks by reading `get-enabled-standards`). That all of security's resources finish evaluation during the inspection.
<!-- sample:end -->

## What is deliberately given up

- The organization's accounts being evaluated by standard controls before users decide
- Seeing the state of standards and controls in the plan

## Guarantee scope

- Guaranteed: the Organizations policy types include no Security Hub CSPM policy (Verification below)
- Not guaranteed: that the Terraform declaration has no Security Hub CSPM resource other than the delegated administrator designation (as Verification below says, no check looks at this)
- Not guaranteed: which standards and controls are enabled in which accounts and Regions of the organization, that findings are made known to people, or the amount of the cost

## Verification

- The Organizations Security Hub CSPM policy is rejected by Policy Test `PLAN-ORG-00` (which limits policy types to SCP, RCP, the EC2 declarative policy, the Inspector policy and the GuardDuty policy) and by organization-baseline's Unit Test, which exactly matches the policy types enabled in the organization. A change that adds a type comes with a change to this ADR
<!-- sample:replace-begin -->
- No check rejects Security Hub CSPM resources across the whole tree. The HCL rule `IC010` rejects types not in the classification declaration (`conftest/hcl/infra_code/decl.json`). The classification declaration holds `aws_securityhub_organization_admin_account` and `aws_securityhub_standards_subscription` as Security Hub types. A change that adds a standards subscription is not rejected by `IC010`. No check looks at whether a subscription is absent from the declaration
<!-- sample:replace-with -->
<!-- = - No check rejects Security Hub CSPM resources across the whole tree. The HCL rule `IC010` rejects types not in the classification declaration (`conftest/hcl/infra_code/decl.json`). The classification declaration holds only `aws_securityhub_organization_admin_account` as a Security Hub type, so a change that adds a standards subscription is rejected by `IC010` and comes with a change to the classification declaration -->
<!-- sample:replace-end -->
- The standards and controls enabled in the real environment are not checked

## Consequences

- security: Until users enable standards, evaluation of kind A (security-tooling/ADR-0301 decision 2) does not take place in accounts and Regions where no standard is enabled. The after-the-fact detection through Security Hub's ECS controls in repository-wide/ADR-0601 (change-delivery-path) decision 23 also holds only where a standard is enabled. Even after enabling, the state of standards and controls does not appear in the plan
- availability: No effect
- cost: This repository does not enable the organization's standards. Security Hub CSPM in the security account remains as the delegated administrator designation enabled it. The standards enabled there are read with `get-enabled-standards`, and the number of security checks and the remaining free trial in the console's Usage, per account and Region
- In the accounts of OUs with `DenySecurityHubChange` (security-tooling/ADR-0201) attached, stopping standards, changing controls, and changing and removing the organization configuration and configuration policies are denied except for the security CI apply role. An operation where a human stops standards in the console does not hold there. A change that adds configuration to Terraform checks that path's role and SCP exception according to its location
- This does not meet the condition for revisiting in security-tooling/ADR-0301, "when it is decided not to place Security Hub CSPM". This ADR leaves whether to place it to users
- The Consequences section of security-tooling/ADR-0201 presumes central configuration or a declarative policy as Security Hub's method. This ADR, which does not decide the method, does not meet ADR-0201's condition for revisiting, "when the method of configuring Security Hub is decided". The change that decides the method (decision 3) revisits ADR-0201
- The handling of Config.1 in repository-wide/ADR-0209 (placing Config in the Regions where Security Hub is used) does not change

## Conditions for revisiting

- When users decide to enable standards in the organization (adopting Option A or Option B)
- When AWS SRA describes the declarative policy, or the User Guide retires central configuration
- When the Security Hub statement in security-tooling/ADR-0201 is revised to add a human-path exception
