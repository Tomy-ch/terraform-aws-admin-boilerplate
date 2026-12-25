# ADR-0401: Distribute Inspector scan type enablement through an Organizations policy, and leave scan settings and findings to the delegated administrator

- Status: Accepted
- Date: 2026-12-09
- Scope: security-tooling
- Related: repository-wide/ADR-0102, repository-wide/ADR-0207, repository-wide/ADR-0209, repository-wide/ADR-0401, repository-wide/ADR-0701, organization-baseline/ADR-0101, security-tooling/ADR-0001, security-tooling/ADR-0201, image-registry/ADR-0301

## Context

There are two ways to enable Amazon Inspector across an organization. One is the AWS Organizations Amazon Inspector policy (it distributes the enablement of each scan type through policies attached to the Root, OUs and accounts). The other is the organization configuration in the delegated administrator account (associating members, and auto-enabling new accounts). The Amazon Inspector User Guide "Managing multiple accounts in Amazon Inspector with AWS Organizations" says "These approaches can be used together." and describes the split as "When organization policies are in place, they control resource type enablement (which scan types are enabled), while delegated administrators retain control over scan configuration settings such as scan modes and deep inspection paths."

Within the scope a policy is attached to, "the policy automatically enables Amazon Inspector for all member accounts within that scope", and "Accounts that join the organization—or move into an OU with an attached Amazon Inspector policy—automatically inherit the policy and have Amazon Inspector enabled and linked to the Amazon Inspector delegated administrator." (AWS Organizations User Guide "Amazon Inspector policies"). Neither the delegated administrator nor a member can change a scan type the policy holds: "API requests to enable or disable policy-managed scan types will fail" (Amazon Inspector User Guide "Understanding the delegated administrator account and member account in Amazon Inspector").

The prerequisite is "You must enable trusted access for AWS Organizations, have a delegated administrator for Amazon Inspector registered, and have service-linked roles available in all accounts." (AWS Organizations User Guide "Amazon Inspector policies"). The Inspector delegated administrator is set to the security account in the regions in use (the provider's Region and us-east-1) (security-tooling/ADR-0001 (security-account-delegated-admin), repository-wide/ADR-0209 (default-regions-for-regional-controls) decisions 1 and 8).

Inspector offers Lambda code scanning only in a limited set of Regions. The "Lambda code scanning Regions" table in the Amazon Inspector User Guide "Regions and endpoints" lists 10 Regions, and 7 of the 17 Regions in repository-wide/ADR-0209 are missing from it (checked on: 2026-12-09). The regions in use change with the provider's Region, so when the provider's Region is one of these 7, Lambda code scanning cannot be placed in that Region.

`image-registry` relies on Inspector's ECR scanning for registry scanning (image-registry/ADR-0301 (registry-scanning-owned-by-account-baseline)).

## Decision

1. Distribute the enablement and disablement of Inspector scan types through the AWS Organizations Amazon Inspector policy. `organization-baseline` owns enabling the policy type, the document's shape and the attachment targets (organization-baseline/ADR-0101 (organizational-units-and-policies) decision 13). This ADR decides which scan types and Regions are enabled.
2. Enable the following scan types and Regions. This decision is the only place that enumerates the scan types and Regions (repository-wide/ADR-0701 (documentation-ownership-and-language) decision 1).

   | Scan type (policy key) | Regions to enable |
   | --- | --- |
   | EC2 (`ec2_scanning`) | All regions in use under repository-wide/ADR-0209 decision 8 |
   | ECR (`ecr_scanning`) | Same as above |
   | Lambda standard (`lambda_standard_scanning`) | Same as above |
   | Lambda code (`lambda_standard_scanning.lambda_code_scanning`) | The regions in use where Lambda code scanning is offered (Regions where it is offered: ap-northeast-1, ap-southeast-1, ap-southeast-2, eu-central-1, eu-north-1, eu-west-1, eu-west-2, us-east-1, us-east-2, us-west-2) |

   Code Security (`code_repository_scanning`) and AMI (`ami_scanning`) are not written in the policy. They are fixed neither as enabled nor as disabled. No Regions to disable are written for any scan type.
   In the organization used to develop this repository, all scan types in the table above are stopped except during the monthly inspection. The table's "Regions to enable" are written as Regions to disable, and the Regions to enable are left empty ("How this repository operates (departures from official recommendations)"). <!-- sample:line -->
3. Leave the scan settings (scan mode, deep inspection paths, the ECR rescan duration) and suppression filters at their defaults. This use case places no Inspector resources. It also does not place the delegated administrator's organization configuration (auto-enabling new accounts), member associations, or per-account enablement.
4. Findings gather in the Inspector of the security account, which is the delegated administrator. No finding notification is placed.
5. security-tooling/ADR-0201 (detection-stop-denied-by-scp) owns the denial of operations that stop scanning and operations that hide findings.
6. The management account is out of scope.

## Departures from official recommendations

The record under repository-wide/ADR-0207 (default-value-policy) decision 11. The reference is the Amazon Inspector row of the AWS Security Reference Architecture checklist (checked on: 2026-12-09).

- Official recommendations departed from
  - "Amazon Inspector code security scanning SHOULD be enabled." Not written in the policy (decision 2)
  - Of "Amazon Inspector Lambda code scanning SHOULD be enabled.", the part for a region in use that is one of the 7 Regions Inspector does not offer it in (us-west-1, ca-central-1, sa-east-1, eu-west-3, ap-northeast-2, ap-northeast-3, ap-south-1). The record as an exception to the policy of placing controls in all regions in use (repository-wide/ADR-0209 decisions 1 and 7) is held under organization-baseline/ADR-0101 decision 13
- Reasons for departing
  - For Code Security, this repository has not confirmed what is scanned and what is charged. This repository has no connection to the code repositories that would be scanned
  - Lambda code scanning is not offered in 7 Regions
- Use-case constraint: `organization-baseline` fixes the policy's Regions to the regions in use under repository-wide/ADR-0209 decision 8, and gives users no way to add or remove scan types or Regions (organization-baseline/ADR-0101 decision 2)
- Consequences
  - security: There is no scanning of code repositories (SAST, IaC, SCA). In regions in use where it is not offered, Inspector does not scan Lambda function code (Lambda standard checks dependency packages in all regions in use)
  - availability: No effect
  - cost: No charges arise for Code Security or for Lambda code scanning in Regions where it is not offered
- Alternatives: Options C and D in "Alternatives considered"
- Conditions for revisiting: the "Conditions for revisiting" section at the end

Items in the same row that are not departed from: "Amazon Inspector MUST be enabled for all member accounts." (the attachment targets cover all members), "Amazon Inspector MUST be automatically enabled for any new member account." (met by attaching to OUs; the effect on newly joined accounts is not observed; this is within the guarantee scope of organization-baseline/ADR-0101), "The Amazon Inspector delegated administrator MUST be set to the Security Tooling account.", "Amazon Inspector EC2 vulnerability scanning SHOULD be enabled.", "Amazon Inspector ECR image vulnerability scanning SHOULD be enabled.", "Amazon Inspector Lambda function and layers vulnerability scanning SHOULD be enabled." (all three are enabled in all regions in use, decision 2; the departure in repository-wide/ADR-0209 owns not enabling them outside the regions in use). This row speaks of member accounts, so leaving the management account out of scope (decision 6) is not a departure.

<!-- sample:begin -->
## How this repository operates (departures from official recommendations)

This section applies only to the organization used to develop this repository. On the direction of enablement and disablement in decision 2, this section takes precedence over decision 2.

1. During the monthly inspection, enable as decision 2 says.
2. Outside the inspection, for each scan type in the table of decision 2, write the table's "Regions to enable" as Regions to disable (`disable_in_regions`), and leave the Regions to enable (`enable_in_regions`) empty. For Lambda code, do not write Regions where it is not offered.
3. Switch only by changing the policy's content. Do not change the attachment targets or the number of policies (organization-baseline/ADR-0101 decision 13). For scan types the policy holds, there is no path to stop individual accounts through the Inspector API (Context).
4. The change that stops and the change that restores are each one Pull Request that changes the organization-baseline and account-baseline switches together. Apply the CI apply of the management account's identity root first, and the applies of the workload roots of the five accounts after it (account-baseline/ADR-0104 "How this repository operates").

The record under repository-wide/ADR-0207 decision 11.

- Official recommendations departed from: of the "not departed from" items above, "Amazon Inspector MUST be enabled for all member accounts.", "Amazon Inspector MUST be automatically enabled for any new member account.", the SHOULD statements for EC2, ECR and Lambda function and layers vulnerability scanning, and the SHOULD for Lambda code scanning (in Regions where it is offered). Outside the inspection, none of them are met
- Reasons for departing: This organization is for development and verification, and does not pay the cost of keeping Inspector enabled at all times. Scan results are read at the monthly inspection
- Use-case constraint: Neither the delegated administrator nor members can stop a scan type the policy holds through the Inspector API (Context). The only path to stop it is the policy's content
- Consequences
  - security: Outside the inspection, there is no vulnerability scanning of EC2, ECR or Lambda. Registry scanning for `image-registry` (image-registry/ADR-0301) also stops
  - availability: No effect
  - cost: Charges for the scan types the policy holds, for accounts under the attachment targets, in the regions in use, are limited to the inspection. This switch does not stop charges for Code Security, AMI, the management account (decision 6) or outside the regions in use
  - While stopped, Inspector changes the ECR registry scanning configuration to `BASIC`. account-baseline declares `BASIC` while stopped (account-baseline/ADR-0104 "How this repository operates"). Whether Inspector returns it to `ENHANCED` after restoring is not guaranteed
  - The first apply of a new member account's workload root is done during the inspection (the premise of account-baseline/ADR-0104 decision 4 does not hold while stopped)
- Alternatives
  - Keep it enabled at all times: the cost is paid at all times
  - Detach the policy: detaching does not stop Inspector (an enablement policy only distributes a state, and the state remains after detaching). A change to the attachment targets comes with a read-back check after attaching (organization-baseline/ADR-0101 decision 4)
- Conditions for revisiting
  - When the monthly inspection is discontinued
  - When it is decided to pay the cost of keeping Inspector enabled at all times

Guaranteed: the policy document exactly matches either the inspection shape (as in decision 2) or the stopped shape, with no mixing of scan types and Regions (organization-baseline's Unit Test and Policy Test `PLAN-ORG-13`).

Not guaranteed: that the stopped-shape policy actually stops scanning in the accounts within the attached scope. That scanning resumes after restoring. That scanning finishes within the inspection.
<!-- sample:end -->

## Alternatives considered

### Option A: Enable through the delegated administrator's organization configuration alone

The security account's CI places the organization configuration (auto-enablement) and member associations. The security CI apply role needs permission to enable Inspector, and that permission overlaps with the operations the SCP in security-tooling/ADR-0201 denies. Members and the delegated administrator can stop scan types later.

### Option B: Place both the policy and the delegated administrator's organization configuration

Scan types the policy holds cannot be changed from the delegated administrator's side (Context). The same scan type would be written in two places, and one of them would have no effect.

### Option C: Also enable Code Security and AMI through the policy

This enables them in all members without confirming what is scanned and what is charged.

### Option D: Place Lambda code scanning in no Region

This removes the only scan type placed in just part of the set, but gives up detection in the regions in use where it is offered.

### Evaluation

- Only the policy can fix enablement in a form that members and the delegated administrator cannot change
- The scan settings stay at their defaults, so nothing needs to be placed on the delegated administrator's side. Options A and B add resources and permissions to place
- Option C spreads an unconfirmed cost to every account. Option D gives up detection in the Regions where it is offered

## What is deliberately given up

- A way to change the scan settings and suppression filters from their defaults
- Code Security and AMI scans
- Inspector in the management account
- Notification of Inspector findings

## Guarantee scope

- Guaranteed: the scan types and Regions in the policy document match decision 2 (`organization-baseline`'s Unit Test and Policy Test; the verification of organization-baseline/ADR-0101)
  - In the organization used to develop this repository, outside the inspection, the document matches the stopped shape in "How this repository operates (departures from official recommendations)" instead of decision 2 <!-- sample:line -->
- Not guaranteed: that the policy actually enables Inspector in the accounts and Regions within the attached scope. The time until it is enabled. A human performs the check after attaching
- Not guaranteed: that findings gather in the security account (this depends on the AWS service's behavior; the check entry point does not read the aggregation of findings)
- Not guaranteed: Lambda code scanning in Regions where it is not offered. Inspector in the management account
- Not guaranteed: that this use case holds no Inspector resources (no check looks at decision 3)
- Not guaranteed: that Code Security and AMI scans are disabled. The policy does not hold these two, and each account's current state remains

## Verification

- Document shape: `organization-baseline`'s Unit Test (an exact match of the policy document) and Policy Test (`plan.organization_baseline_scp`)
- Real environment: after attaching, a human runs `make setup-organization-baseline-inspector-check` to see the effective policy of the accounts in scope and the state of each scan type read through the Inspector API (the verification of organization-baseline/ADR-0101)
  - In the organization used to develop this repository, the entry point checks the effective policy and state against the declared shape (inspection or stopped) <!-- sample:line -->

## Consequences

- No Inspector permissions are added to the security CI role. The security root has no diff
- In the accounts in scope, Inspector charges arise according to the number of resources scanned
- Enabling Inspector's ECR scanning rewrites the registry scanning configuration to ENHANCED (the Context of image-registry/ADR-0301). When the owner of that configuration (`account-baseline`) wires it, it takes in the configuration Inspector placed first
- Members and the delegated administrator cannot stop scan types the policy holds through the Inspector API (Context)

## Conditions for revisiting

- When it is decided to change the scan settings from their defaults (resources and permissions are placed in this use case)
- When Inspector offers Lambda code scanning in the 7 Regions where it is not offered
- When it is decided to connect code repositories to Inspector (Code Security)
- When an organization Security Hub is placed (the per-Region handling of Inspector controls)
- When workloads are placed in the management account
- When the Inspector policy comes to hold scan settings too
