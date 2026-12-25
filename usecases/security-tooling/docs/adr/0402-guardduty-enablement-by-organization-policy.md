# ADR-0402: Enable GuardDuty and its protection plans in the regions in use of every account in the organization through the Organizations GuardDuty policy

- Status: Accepted
- Date: 2026-12-11
- Scope: security-tooling
- Related: repository-wide/ADR-0102, repository-wide/ADR-0207, repository-wide/ADR-0209, repository-wide/ADR-0401, organization-baseline/ADR-0101, account-baseline/ADR-0101, account-baseline/ADR-0201, security-tooling/ADR-0001, security-tooling/ADR-0103, security-tooling/ADR-0201

## Context

The GuardDuty delegated administrator is set to the security account in the regions in use (the set in repository-wide/ADR-0209 decision 8) (security-tooling/ADR-0001 (security-account-delegated-admin), repository-wide/ADR-0209 (default-regions-for-regional-controls)). Detection and recording that cost money are placed in the regions in use (repository-wide/ADR-0209 decision 1). In member accounts, an SCP denies requests outside the set of regions in use (organization-baseline/ADR-0101 decision 12). There is not yet a decision that enables GuardDuty in the other accounts.

There are two mechanisms that enable GuardDuty in the organization's accounts. One is the delegated administrator's auto-enable configuration (per Region). The other is the Organizations GuardDuty policy (policy type `GUARDDUTY_POLICY`). The GuardDuty User Guide says "After the GUARDDUTY_POLICY policy type is enabled, the Regional GuardDuty auto-enablement settings no longer apply, whether or not a policy is attached." The two cannot be used at the same time.

The Amazon GuardDuty section of the AWS Security Reference Architecture checklist lists "For multi-Region enablement, you SHOULD use AWS Organization Declarative policies for enablement", "GuardDuty detector MUST be automatically enabled for all new member accounts using organization auto-enable feature", "GuardDuty detector MUST be enabled for all Regions." and "GuardDuty detector MUST be enabled for all member accounts and the management account." side by side.

A policy can be attached to the Root, an OU or an individual account (Organizations User Guide "Amazon GuardDuty policies"). For the management account, the GuardDuty User Guide "Considerations and limitations" says "A policy can enable GuardDuty in the management account only if the service-linked role already exists there." Detaching a policy leaves GuardDuty enabled (same source, "Detaching a policy does not disable GuardDuty.").

A policy document writes `enabled` or `disabled` for each protection plan, in a per-Region block or in the `default` block. `default` applies to every Region where GuardDuty exists and to future Regions (Organizations User Guide "Policies only apply to Regions where Amazon GuardDuty and its respective feature is available. New Regions are automatically included when using the default block in a policy."). The pages read contain no sentence saying what `default` does in a Region not enabled in the account (a Region not opted into).

This ADR decides which mechanism enables which protection plans in which Regions and accounts. organization-baseline/ADR-0101 decision 14 owns how the policy type is enabled, how the policy is created and how its attachment targets are held.

## Decision

1. Hold the enablement of GuardDuty itself and its protection plans in the Organizations GuardDuty policy. Do not use the delegated administrator's auto-enable configuration. `organization-baseline` owns enabling the policy type, creating the policy and attaching it (organization-baseline/ADR-0101 decision 14). This ADR decides the policy's content and the scope it enables.
2. Enable every protection plan the policy can express, and do not make them inputs.

   | Policy key | Additional configuration |
   | --- | --- |
   | `foundational` | — |
   | `s3_data_events` | — |
   | `eks_audit_logs` | — |
   | `ebs_malware_protection` | — |
   | `rds_login_events` | — |
   | `lambda_network_logs` | — |
   | `ai_protection` | — |
   | `runtime_monitoring` | `eks_addon_management`, `ec2_agent_management`, `ecs_fargate_agent_management` |

   In the organization used to develop this repository, all keys in the table are stopped ("How this repository operates (departures from official recommendations)"). <!-- sample:line -->

3. Write the Regions as per-Region blocks for the regions in use (the set in repository-wide/ADR-0209 decision 8). A per-Region block does not inherit `default`, so every block writes everything in the table of decision 2. Do not place a `default` block. `default` would apply to Regions outside the set and to future Regions.
4. Write only `enabled` under `@@assign` as values. Do not write a single `disabled` (`disabled` stops what is enabled in the accounts it covers). Do not place a restriction on child policy operators (`@@operators_allowed_for_child_policies`). A principal that can create and attach a child policy can also change the parent policy, and Policy Test keeps attachments matching the declaration.
   In the organization used to develop this repository, write only `disabled` under `@@assign` as values, and do not write a single `enabled` ("How this repository operates (departures from official recommendations)"). Not placing an operator restriction does not change. <!-- sample:line -->
5. The accounts to enable are every account under the OUs (Security and Workloads) and the management account. Attach the policy directly to the management account. organization-baseline/ADR-0101 decision 14 owns the service-linked role the management account needs and the order of attachment.
6. Do not hold the detector as a Terraform resource. The detector exists as the result of the policy enabling it. Do not decide `finding_publishing_frequency` or tags.
7. Do not hold a standing path for a human to directly repair a disabled or deleted detector. The SCP `deny-detection-stop` denies the Actions that change the detector and the organization configuration, except for the security CI apply (security-tooling/ADR-0201 (detection-stop-denied-by-scp)). Do not add an exception for recovery to that SCP. To repair, promote a change to the enablement policy or to the CI role's permissions and processing.

## Out of scope

- `RDS_DATA_RISK`. It cannot be written in the policy document, and can be enabled only through the delegated administrator's organization configuration
- `AI_ANALYST`. It is a detector-level feature with no key in the policy. It appears only on detectors in some Regions (read on 2026-12-09)
- Malware Protection for S3. It is per-Bucket protection, and can be distributed neither through the policy nor through the organization configuration

## Departures from official recommendations

The record under repository-wide/ADR-0207 (default-value-policy) decision 11.

- Official recommendation departed from: the AWS Security Reference Architecture checklist's "GuardDuty detector MUST be automatically enabled for all new member accounts using organization auto-enable feature"
- Reason for departing: The same checklist makes an Organizations policy a SHOULD for enablement across multiple Regions, and the GuardDuty User Guide says that enabling the policy type makes the auto-enable configuration no longer apply. The two mechanisms cannot be used at the same time. The outcome that new accounts are enabled automatically is met by the policy attached to the OUs
- Use-case constraint: one document is held instead of one auto-enable configuration per region in use
- Consequences
  - security: A new account inherits the policy once it enters an OU. An account placed directly under the Root is not covered (accounts this repository creates move into an OU as part of their creation). `RDS_DATA_RISK` is not enabled
  - availability: It is not in the workload path. The effect of automatic agent management (the additional configuration of `runtime_monitoring`) placing agents on workload resources has not been confirmed. Once the policy type is enabled, the auto-enable configuration no longer applies (before enabling, the value was unset in every Region; read on 2026-12-09)
  - cost: The difference between the mechanisms has not been confirmed. Pricing is charged on the volume analyzed (Amazon GuardDuty pricing "GuardDuty prices are based on the volume of service logs, events, workloads, or data analyzed."). Foundational detection is the number of CloudTrail management events and the volume of VPC Flow Logs and DNS logs. `s3_data_events` and `eks_audit_logs` are the number of events and logs. `runtime_monitoring` and `rds_login_events` are the number of vCPUs protected. `ebs_malware_protection` is the volume of EBS scanned. For `lambda_network_logs` and `ai_protection`, the page's examples count by the volume of logs and events (no sentence names the billing unit). In accounts and Regions with no workload, the volume comes from CloudTrail management events (which Region's detector counts events of global services has not been confirmed). The page has no sentence saying an account with no resources and no activity incurs no charge. Each new account and Region has a 30-day free period per protection plan (same source). The amount has not been estimated
- Alternatives: Option A in "Alternatives considered"
- Conditions for revisiting: the "Conditions for revisiting" section at the end

- Official recommendations departed from: the AWS Security Reference Architecture checklist's "GuardDuty detector MUST be enabled for all Regions.", AWS Security Hub GuardDuty.1's "It is highly recommended that you enable GuardDuty in all supported AWS Regions. Doing so allows GuardDuty to generate findings about unauthorized or unusual activity, even in Regions that you do not actively use.", and the Organizations User Guide best practice "Rely on the `default` block to cover future Regions automatically"
- Reason for departing: The reason for the recommendation is to see unauthorized activity in unused Regions. This repository denies that activity itself. Requests outside the set of regions in use are denied by an SCP in member accounts (organization-baseline/ADR-0101 decision 12) and by a Deny in the permission set in the management account. On top of that, it does not pay for detection outside the set (repository-wide/ADR-0209)
- Use-case constraint: the regions in use are only the set in repository-wide/ADR-0209 decision 8
- Consequences
  - security: Activity outside the set of Regions by the SCP's exempt principals (the CI roles, the break-glass role), service-linked roles, and the management account's break-glass and root is not detected. There are no findings in Regions outside the set
  - availability: Unchanged
  - cost: No per-account detection charges arise in Regions outside the set. The amount has not been estimated
- Alternatives: Option B in "Alternatives considered"
- Conditions for revisiting: the "Conditions for revisiting" section at the end

<!-- sample:begin -->
## How this repository operates (departures from official recommendations)

This section applies only to the organization used to develop this repository. On the direction of enablement in decisions 2, 4 and 5, this section takes precedence.

1. The policy document writes, in each Region block of decision 3, every key and additional configuration in the table of decision 2 as `disabled` under `@@assign`. Do not place a `default` block or an operator restriction (decisions 3 and 4).
2. Do not change the attachment targets or the number of policies (decision 5, organization-baseline/ADR-0101 decision 14).
3. This shape continues until compute resources (ECS or Lambda) are placed in prd. The change that adds compute resources to prd decides the shape that enables prd, and revises this section.

The record under repository-wide/ADR-0207 decision 11.

- Official recommendations departed from: the AWS Security Reference Architecture checklist's "GuardDuty detector MUST be enabled for all member accounts and the management account." and "GuardDuty detector MUST be automatically enabled for all new member accounts using organization auto-enable feature" (the latter is the one the departure record above says is met by the policy attached to the OUs)
- Reason for departing: This organization is for development and verification, and places no compute resources to protect. It does not pay the cost of keeping GuardDuty enabled at all times
- Use-case constraint: Neither the delegated administrator nor members can change the settings the policy holds through the GuardDuty API (the considerations for GuardDuty policies in the GuardDuty User Guide). The SCP that denies operations stopping detection (security-tooling/ADR-0201) has no attachment target in this organization (organization-baseline/ADR-0101 decision 4). The only path to stop it is the policy's content
- Consequences
  - security: There is no GuardDuty detection in any account of the organization or in the regions in use. No findings reach finding notification (security-tooling/ADR-0103) or export (security-tooling/ADR-0104) either
  - availability: No effect
  - cost: GuardDuty charges go away
  - After the policy stops it, the detector remains as `DISABLED` with the same ID (read on 2026-12-21). The "How this repository operates" section of security-tooling/ADR-0104 owns how the export destination is handled while stopped
  - The "How this repository operates" section of security-tooling/ADR-0104 owns how finding export and receipt are handled while stopped and when restoring, and the order of applies
- Alternatives
  - Keep it enabled at all times: the cost is paid at all times
  - Detach the policy: detaching does not stop GuardDuty (Context)
  - Have a child policy stop it through an operator restriction: not taken, for the reason in decision 4
- Conditions for revisiting
  - When compute resources are placed in prd
  - When it is decided to pay the cost of keeping GuardDuty enabled at all times

Guaranteed: the policy document holds every key and additional configuration in the table of decision 2 as `disabled`, holds only Region blocks that match the set of regions in use with nothing missing or extra, and holds no `default`, no `enabled` and no operator restriction (`organization-baseline`'s Unit Test and Contract Test check it against the switch; Policy Test `PLAN-ORG-14` rejects a mix of `enabled` and `disabled`).

Not guaranteed: that the stopped-shape policy actually stops GuardDuty in the accounts within the attached scope. That the detector's ID after stopping is the same as before stopping.
<!-- sample:end -->

## Alternatives considered

### Option A: Enable through the delegated administrator's auto-enable configuration

This follows the letter of the SRA MUST. The configuration is per Region, and the security workload root holds one per region in use. Protection plans are also held in the organization configuration. Only the SCP keeps members from changing the configuration. It does not use the mechanism the SRA makes a SHOULD for multiple Regions. Not taken.

### Option B: Write a single `default` block

This follows the letter of the SRA, GuardDuty.1 and the Organizations User Guide best practice, and also applies to Regions outside the set and to future Regions. Outside the set, it also detects activity by the SCP's exempt principals and by the management account's break-glass and root. It does not fit the design that limits costly detection to the set of regions in use (repository-wide/ADR-0209), and it pays detection charges in Regions outside the set with no resources, once per account. Not taken.

### Option C: Leave the management account out of scope

The policy is attached only to the OUs. The management account is not in an OU, so it is not enabled. This departs from the SRA's "MUST be enabled for all member accounts and the management account". GuardDuty's foundational detection watches CloudTrail management events, and the management account holds Organizations operations and the break-glass principals. No reason for departing can be written, so it was not taken.

### Option D: Add an exception for recovery to the SCP

A human could recreate the detector directly. This loosens the SCP and opens a hole in the statement that denies operations stopping detection. Not taken.

## Guarantee scope

- Guaranteed
  - The policy document holds every key in the table of decision 2 as `enabled`, holds only Region blocks that match the set of regions in use with nothing missing or extra, and holds no `default`, no `disabled` and no operator restriction (`organization-baseline`'s Unit Test and Policy Test; the latter runs on the reference plan)
    - In the organization used to develop this repository, it holds them as `disabled` instead of `enabled` ("How this repository operates (departures from official recommendations)") <!-- sample:line -->
- Not guaranteed
  - **That a principal in the management account can create the policy.** The GuardDuty User Guide "How organization policies work" says "Only the delegated administrator account can create and manage GuardDuty policies.", while the Organizations User Guide says "The management account or delegated administrator can perform these steps" and "Assign a delegated administrator (optional) for GuardDuty." The two statements disagree. The first apply will tell
  - That the policy actually enables GuardDuty and its protection plans in the accounts within the attached scope. The time to take effect. That it applies to the delegated administrator itself (security)
  - That it is enabled in the management account (this depends on the service-linked role existing; within the guarantee scope of organization-baseline/ADR-0101 decision 14)
  - That the policy restores a disabled or deleted detector
  - That enablement by the policy goes through in accounts with the SCP `deny-detection-stop` attached. The pages read contain no sentence on the principal that performs enablement by the policy and its relation to the SCP. It has not been observed in the real environment
  - That activity outside the set of regions in use is detected (the second item in "Departures from official recommendations")
  - That the protection plans of decision 2 are offered in every Region in the set of regions in use
  - That, in an environment applied for the first time, notification (security-tooling/ADR-0103 (guardduty-finding-notification)) exists before enablement. That findings from before notification is placed are notified later
  - Which operations GuardDuty turns into findings (the mapping of finding types to operations)
  - The detector's `finding_publishing_frequency` and tags
  - That protection plans can scan resources under customer managed keys or RCPs
  - That the additional configuration of `runtime_monitoring` places agents on workload resources (EKS clusters, ECS tasks, EC2 instances), the permissions and paths those agents need, and the amount of resources the agents use. There is nothing to check until a use case with workloads is placed. That the endpoints and Security Groups that automatic agent management creates in a VPC do not block destroying the VPCs of `network-foundation` and `private-aws-access`. The change that adds a use case placing compute resources checks this

## Verification

- Decisions 2, 3 and 4: `organization-baseline`'s Unit Test (`terraform test`, mock plan) and Policy Test (reference plan) check the shape of the policy document
- Decision 5: the check under organization-baseline/ADR-0101 decision 14 checks the attachment targets
- The effect in the real environment is checked by a read after attaching. What is checked is the state, not that the policy changed the state
- Real environment (human; read only): `make setup-organization-baseline-guardduty-check` (type, policy, attachment targets, covered accounts and effective policy; management account credentials) and `make setup-organization-baseline-guardduty-member-check` (with the target account's own credentials: the detector, protection plans, agent management and service-linked role in the regions in use). The pages read do not state the mapping between policy keys and the feature names the detector returns. The entry point holds the mapping as a list of names, and on a mismatch prints the names it read and shows ❌
- Failures mock cannot detect: the policy does not enable, the effect is delayed, a protection plan is not offered in a Region, the management account has no role. Only the real-environment entry points see any of them

## Conditions for revisiting

- When the GuardDuty policy becomes able to express `RDS_DATA_RISK`
- When `AI_ANALYST` becomes generally available and can be distributed through the policy or the organization configuration
- When AWS documents which principals can create the policy, the scope the policy applies to (the management account and the delegated administrator), and its remediation behavior
- When Security Hub is placed (the handling of GuardDuty controls)
- When an opt-in Region is used
- When the set of regions in use changes (repository-wide/ADR-0209)
