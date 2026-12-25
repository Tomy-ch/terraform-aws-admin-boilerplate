# ADR-0201: Do not let anyone outside the CI apply role stop the account-level safe-side settings, and let no one enable opt-in regions

- Status: Accepted
- Date: 2026-11-24
- Scope: account-baseline
- Related: repository-wide/ADR-0101, account-baseline/ADR-0101, organization-baseline/ADR-0101

## Context

The settings that this use case places can be placed only once per account or per region, and any principal with permissions inside a member can stop them. Until an apply after the stop restores them, Security Hub's EC2.7, IAM.28, Config.1, S3.1, EC2.172, SSM.6, SSM.7, EMR.2, ECR.1 and Inspector.2 stay failed. Well-Architected FND01-BP01 and FND02-BP01 recommend denying the stopping of detection and governance with SCPs.

`organization-baseline` owns where SCPs are attached (organization-baseline/ADR-0101 (organizational-units-and-policies) decision 5). The owner of the protected setting decides what to deny. `security-tooling` holds the organization trail, GuardDuty, Inspector, Security Hub and Config aggregation (security-tooling/ADR-0201 (detection-stop-denied-by-scp)), and `audit-evidence` holds the audit log vault and key. What this use case decides is the share for its own settings.

account-baseline/ADR-0101 (default-regions-per-partition) decision 4 decided to deny enabling opt-in regions by SCP in order to close the set of regions.

SCPs do not apply to the management account. The only SCPs that make the break-glass role an exception are `deny-state-write` and the denial of requests outside the used regions in member accounts still being bootstrapped (organization-baseline/ADR-0101 (organizational-units-and-policies) decision 9).

## Decision

1. The Actions that stop or change this use case's settings are denied by the SCP `deny-baseline-stop` of `organization-baseline`. The denied Actions and the settings they protect are as follows.

   | Action | Protected setting |
   | --- | --- |
   | `config:StopConfigurationRecorder`, `config:DeleteConfigurationRecorder`, `config:PutConfigurationRecorder` | The Config recorder (stopping, deletion, changes of recording scope and role) |
   | `config:DeleteDeliveryChannel`, `config:PutDeliveryChannel` | The Config delivery channel (deletion, change of delivery destination) |
   | `config:DeleteRetentionConfiguration`, `config:PutRetentionConfiguration` | The retention days of Config configuration history |
   | `access-analyzer:DeleteAnalyzer` | The external access analyzer |
   | `access-analyzer:CreateArchiveRule`, `access-analyzer:UpdateArchiveRule` | The analyzer's findings (hiding findings with an archive rule) |
   | `ec2:DisableEbsEncryptionByDefault` | EBS default encryption |
   | `ec2:ModifyVpcBlockPublicAccessOptions`, `ec2:CreateVpcBlockPublicAccessExclusion`, `ec2:ModifyVpcBlockPublicAccessExclusion` | VPC Block Public Access (change of direction, and creation and change of exclusions) |
   | `s3:PutAccountPublicAccessBlock` | The account's S3 Public Access Block |
   | `elasticmapreduce:PutBlockPublicAccessConfiguration` | EMR block public access |
   | `ssm:UpdateServiceSetting`, `ssm:ResetServiceSetting` | Public sharing of SSM documents and the log destination of Automation |
   | `iam:CreateAccountAlias`, `iam:DeleteAccountAlias` | The account alias (creation and deletion) |
   | `ecr:PutRegistryScanningConfiguration` | The ECR registry scanning configuration (change to BASIC, changes of rules and filter, deletion. account-baseline/ADR-0104) |

2. The exception of `deny-baseline-stop` is the CI apply role (`<project>-<env>-ci-apply`) of each member env (security, log-archive, dev, stg, prd), named with the env fixed. That role applies this use case, and it is also the path that restores the settings. The Actions of decision 1 are denied by one statement that has this exception.
3. The break-glass role is not made an exception of `deny-baseline-stop`. This aligns with the decision that limits the SCPs that make break-glass an exception to `deny-state-write` and the bootstrap-time denial of requests outside the used regions (organization-baseline/ADR-0101 (organizational-units-and-policies) decision 9) and with `PLAN-ORG-05`, which protects it. Recovery when a setting breaks is done through the CI apply path. When the CI path is unusable, break-glass fixes the state and the CI path, and then the CI apply restores the setting.
4. Enabling opt-in regions (`account:EnableRegion`) is denied without exception by the SCP `deny-enable-region` of `organization-baseline`. When using an opt-in region, the statement of this SCP is revised in the same change that changes the set of account-baseline/ADR-0101 (default-regions-per-partition). If it were also opened to the CI apply role, a region would become enabled before the set changes, and the detection of account-baseline/ADR-0101 (default-regions-per-partition) decision 3 would stop that account's plan.
5. Both SCPs are attached to Security and Workloads, following organization-baseline/ADR-0101 (organizational-units-and-policies) decision 4.
6. SCPs do not apply to the management account. Neither SCP can deny stopping the management account's settings or enabling opt-in regions there. Only the plan detection of account-baseline/ADR-0101 (default-regions-per-partition) decision 3 sees opt-in regions, after the fact.
7. Creating a default VPC or default subnet (`ec2:CreateDefaultVpc`, `ec2:CreateDefaultSubnet`) is denied by a separate statement (Resource `"*"`) of `deny-baseline-stop` that has no principal exception (account-baseline/ADR-0105 (no-default-vpc) decision 4). The CI apply role exception of decision 2 is not placed on this statement. This is because this use case does not create a default VPC, and recreating one is not a setting that even the CI apply path restores. In the management account, it cannot be denied, as decision 6 states.

## Alternatives considered

### Option A: Also make the break-glass role an exception

Even when the CI path is unusable, break-glass could fix the settings. However, break-glass has `AdministratorAccess`, and making it an exception adds one more principal that can stop the settings. It would change the decision that limits the SCPs that make break-glass an exception to `deny-state-write` and the bootstrap-time denial of requests outside the used regions, and `PLAN-ORG-05`.

### Option B: Place a CI apply role exception on `deny-enable-region`

A change that adds a region would not need to rewrite the SCP. However, if the apply role enables a region outside the set, the detection of account-baseline/ADR-0101 (default-regions-per-partition) decision 3 stops that account's plan, and the order of changing the set and enabling is not kept.

### Option C: Split the SCPs by the content of the setting (one each for Config, the analyzer, EBS and so on)

The exception is the same CI apply role for every setting (decision 2), so splitting the SCPs only increases the documents to read. It also reaches the limit on the number of SCPs that can be attached directly per target (10, per the AWS Organizations quota documentation) sooner.

### Evaluation

| Axis | Option A | Option B | Option C | Adopted |
| --- | --- | --- | --- | --- |
| Security | Medium (more principals can stop it) | Medium | High | High |
| Testability | Medium | Medium | Medium | High (`PLAN-ORG-05`, `PLAN-ORG-09`) |
| Contract Clarity | Low (two exception rules) | Low | Medium | High |
| Maintainability | Medium | High | Low (the per-target limit) | Medium (adding a region also changes the SCP) |
| Scope Control | Medium | Low | Medium | High |

For the definitions of the axes, see repository-wide/ADR-0101 (architecture-principles).

## What is deliberately given up

- Fixing this use case's settings with break-glass without going through the CI path
- Enabling opt-in regions in members

## Guarantee scope

- Guaranteed: `deny-baseline-stop` denies the Actions of decision 1, and the only exception is the CI apply role of the member envs. `deny-enable-region` denies `account:EnableRegion` without conditions
- Not guaranteed: preventing the stopping of settings and the enabling of opt-in regions in the management account. SCPs do not apply to the management account
- Not guaranteed: preventing principals able to rewrite the CI apply role (the member's apply-identity role, the break-glass role) from stopping settings by way of that role
- Not guaranteed: preventing a principal in a member that can create roles or rewrite trust from creating a role named `<project>-<env>-ci-apply` and entering the exception. The exception matches by name, regardless of the pair of account and env
- Not guaranteed: denying changes to the alternate contact and the password policy. They are not included in the Actions of decision 1
- Not guaranteed: that the SCP actually denies requests. It is not tried in the live environment (organization-baseline/ADR-0101 (organizational-units-and-policies) decision 11)

## Verification

- Unit Test: `baseline_scps` in `usecases/organization-baseline/internal/organization/tests/organization.tftest.hcl` pins the two statements of `deny-baseline-stop` (the statement for the Actions of decision 1 and the statement for creating a default VPC) and the `DenyEnableRegion` statement of `deny-enable-region`
- Policy Test (`make tf-policy`): `PLAN-ORG-09` checks that `deny-baseline-stop` has only two statements, the statement for the Actions of decision 1 and the statement for creating a default VPC, that the keys of each statement have the fixed form, and that it denies all the Actions of decision 1 on Resource `*`. It checks that the exception of the decision 1 statement is only `aws:PrincipalArn` with `ArnNotLike` and matches the CI apply roles of the member envs. It checks that `deny-enable-region` denies without conditions. `PLAN-ORG-05` checks that `deny-state-write` makes the break-glass role's any-account ARN an exception, and that no other SCP places a value that could match that ARN in the exceptions of a negated `aws:PrincipalArn` condition, other than the `deny-enable-region` exceptions pinned to the account IDs of envs still being bootstrapped. The break-glass role exceptions pinned to the account IDs of envs still being bootstrapped are checked by `PLAN-ORG-15`, as exceptions of the `deny-enable-region` denial of requests outside the used regions. `PLAN-ORG-01` checks the attachment targets
- Live environment: the denial is not confirmed. The Unit Test and the Policy Test check the CI apply role exception in the document. If the exception is missing, a member's CI apply that later calls an Action of decision 1 is denied, and the failure of that run reveals it

## Unconfirmed

The following could not be fully confirmed in the official AWS documentation. They are not confirmed in the live environment either.

- The permission needed for the operation that deletes the account's Public Access Block (`DeletePublicAccessBlock`). That `s3:PutAccountPublicAccessBlock` is needed was confirmed in the documentation only for the setting operation (`PutPublicAccessBlock`). If the delete operation needs a different Action, decision 1 does not deny deletion
- The principal that writes the ECR registry scanning configuration when Inspector is enabled. The SCP page of the Organizations User Guide says "SCPs do not affect any service-linked role.", so if the writer is Inspector's service-linked role (`AWSServiceRoleForAmazonInspector2`), `deny-baseline-stop` does not block enabling. It has not been confirmed that the permission policy of that role contains `ecr:PutRegistryScanningConfiguration`, because the page for Inspector's service-linked role does not show the policy. If the writer is the principal that called the enabling, an enabling after `deny-baseline-stop` takes effect (a new member, redoing Inspector's enabling) cannot write ENHANCED. The owner's read (`make setup-organization-baseline-inspector-member-status`) shows only the configuration after enabling and whether the service-linked role exists; it does not show the writer (account-baseline/ADR-0104)

Confirmed: the config, access-analyzer, ec2 (`DisableEbsEncryptionByDefault`, `CreateVpcBlockPublicAccessExclusion`; `ModifyVpcBlockPublicAccessOptions` and `ModifyVpcBlockPublicAccessExclusion` from the VPC IAM policy examples), elasticmapreduce, ssm and account Actions were confirmed in the Service Authorization Reference and the documentation of each API.

## Consequences

- A change that adds a setting to this use case adds the Actions that stop that setting to `deny-baseline-stop`, and revises the lists of `PLAN-ORG-09` and `baseline_scps` in the same change
- A change that renames the member CI apply role also revises the exception of `deny-baseline-stop`
- A change that makes the EBS default encryption key a CMK adds `ec2:ModifyEbsDefaultKmsKeyId` and `ec2:ResetEbsDefaultKmsKeyId` to decision 1

## Conditions for revisiting

- When a user who uses opt-in regions appears (at the same time as the revisiting of account-baseline/ADR-0101 (default-regions-per-partition))
- When the decision on the SCPs that make break-glass an exception (organization-baseline/ADR-0101 (organizational-units-and-policies) decision 9) changes
- When an unconfirmed Action name turns out to differ in the documentation
- When the number of SCPs per attachment target approaches the limit
