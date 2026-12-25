# ADR-0303: Place one IAM Access Analyzer organization external access analyzer in each region in use of the delegated administrator security account

- Status: Accepted
- Date: 2026-12-12
- Scope: security-tooling
- Related: repository-wide/ADR-0201, repository-wide/ADR-0204, repository-wide/ADR-0207, repository-wide/ADR-0208, repository-wide/ADR-0209, repository-wide/ADR-0401, account-baseline/ADR-0101, account-baseline/ADR-0201, deployment-identity/ADR-0201, organization-baseline/ADR-0101, security-tooling/ADR-0001, security-tooling/ADR-0201

## Context

An IAM Access Analyzer external access analyzer turns into findings the access that a resource's resource-based policy allows to principals outside the zone of trust. The zone of trust is an account or an organization. `account-baseline` places, in every region of the set of repository-wide/ADR-0209 decision 2 in each account, an analyzer whose zone of trust is the account (account-baseline/ADR-0101). Its findings exist only inside that account, and sharing with another account inside the organization also becomes a finding. This repository has no means to query, in one place across the organization, exposure and sharing outside the organization.

The IAM User Guide says that an analyzer whose zone of trust is the organization is created by the management account or by the IAM Access Analyzer delegated administrator ("The delegated administrator has permissions to create and manage analyzers within the organization."). The delegated administrator is designated as the security account (`access-analyzer.amazonaws.com`; organization-baseline). When the delegated administrator leaves the organization or its designation is removed, its organization analyzers become disabled and their findings can no longer be read ("All analyzers in the account with the organization as the zone of trust move to a disabled state. The existing findings for these analyzers are also no longer accessible."). When an organization analyzer is created, IAM Access Analyzer creates the service-linked role `AWSServiceRoleForAccessAnalyzer` in each account of the organization ("a service-linked role named `AWSServiceRoleForAccessAnalyzer` is created in each account of your organization.").

IAM Access Analyzer is a regional service, and an external access analyzer sees only the resources in the region where it is placed. The IAM User Guide "What is IAM Access Analyzer?" says "To monitor all resources in your AWS environment, you must create an external access analyzer to enable IAM Access Analyzer in each Region where you're using supported AWS resources." `CreateAnalyzer` in the IAM Access Analyzer API Reference allows up to five analyzers per organization per region.

The pricing page describes the external access analyzer as "An external access analyzer creates public and cross-account access findings for AWS resources." "This is provided at no additional charge." It says that for the internal access analyzer "you pay per resource monitored per Region per month", and for the unused access analyzer "you pay per IAM role or IAM user per month".

In member accounts, `DenyUnusedRegions` restricts requests outside the regions in use. This statement excludes from its deny the `NotAction` operations (`kms:*` and so on), that member's CI plan and apply roles, that member's break-glass role during bootstrap, and `sts:AssumeRoot` privileged sessions. This statement alone does not determine the effective permissions for creating or sharing outside the regions, or for viewing findings.

`aws_accessanalyzer_analyzer` in AWS Provider 6.73.0 calls `CreateAnalyzer` on create and `GetAnalyzer` on read, and also takes tags from the `GetAnalyzer` response. Update covers only tags, and delete calls `DeleteAnalyzer`. `analyzer_name` and `type` are replacement arguments.

This ADR decides where and of what kind to place the organization analyzers.

## Decision

1. Place one external access analyzer whose zone of trust is the organization (`type` is `ORGANIZATION`) in each of the regions in use (the set of repository-wide/ADR-0209 decision 8) of the security account (decision 1 of the same). The name is `<project>-organization-external` in every region. Because analyzer names start with a letter, limit the first character of `project` to a lowercase letter, as in account-baseline. Do not write configuration, archive rules or tags (repository-wide/ADR-0204 (no-generic-escape-hatch) decision 5).
2. The set of regions to place them in is the set for the provider's partition in `used_by_partition` of `modules/default-regions`. In a partition with no set, stop the plan (repository-wide/ADR-0209 decision 3).
3. Give the security CI apply role creation (`access-analyzer:CreateAnalyzer`), and give the plan and apply roles reading (`access-analyzer:GetAnalyzer`). The Resource is limited to the ARNs of the analyzers of this name in the regions in use. The account-baseline analyzers use the same Actions in every region of the set, so do not place a Deny that denies the Actions (repository-wide/ADR-0209 decision 4). Do not give the Actions for deletion, tag writes or archive rules (deployment-identity/ADR-0201 (enumerated-permissions) decisions 13 and 18). The statements for the organization analyzer give `CreateAnalyzer` to apply and `GetAnalyzer` to plan and apply. For this purpose, do not add Organizations reads or `iam:CreateServiceLinkedRole`.
4. Keep the analyzer as a type protected from replacement and deletion (`aws_accessanalyzer_analyzer` in `plan.stateful_protection`). When it is deleted, a human deletes it.
5. The owner's read entry point `make setup-security-tooling-access-analyzer-check` checks the analyzer's state per region in use. It does not read outside the regions in use.

## Out of scope

- The organization internal access analyzer (`ORGANIZATION_INTERNAL_ACCESS`) and the organization unused access analyzer (`ORGANIZATION_UNUSED_ACCESS`). Both are charged (pricing page). A change that places them comes with a cost estimate and a revision of this ADR
- Organization analyzers outside the regions in use. External access to resources in those regions is outside the monitoring of this organization analyzer.
- Archive rules, finding notifications, finding export and analyzer tags
- The placement and scope of the `account-baseline` account analyzers (account-baseline/ADR-0101 owns them)

## Alternatives considered

### Option A: Place organization analyzers in the set of decision 2 (all regions enabled by default)

This has the same scope as the account analyzers, and applies the IAM User Guide's "each Region where you're using supported AWS resources" to unused regions as well. In this option, organization analyzers are also placed in regions where the SCP restricts requests, and the supported resources of those regions are added to the analysis. The Resource of the CI role widens to the 17 regions of the set.

### Option B: Do not place an organization analyzer

Only the account analyzers are used, and exposure and sharing outside the organization are queried per account. Sharing inside the organization also becomes a finding, and distinguishing it from sharing outside the organization requires reading per account.

### Option C: Place it in the management account

The IAM User Guide says it can also be created in the management account. security-tooling/ADR-0001 decides that organization detection is held with the security delegated administrator.

### Evaluation

| Aspect | Adopted option | Option A | Option B | Option C |
| --- | --- | --- | --- | --- |
| Security | Exposure and sharing outside the organization in the regions in use are queried in one place | Supported resources outside the regions in use are also included in the analysis with the organization as the zone of trust. | Exposure and sharing outside the organization are queried per account | Detection components increase in the management account |
| Cost | None (pricing page) | None | None | None |
| Testability | Unit Test, Policy Test, the entry point's Go tests | Same | No check is added | Checks are needed in the management account's root |
| Scope Control | `security-tooling` and the security CI role | The CI role's Resource widens to 17 regions | None | Contradicts security-tooling/ADR-0001 |

## What is deliberately given up

- External access findings for resources outside the regions in use
- Deletion and replacement of the organization analyzers by the security CI
- Internal access and unused access analysis

## Guarantee scope

- Guaranteed (guarantees on the reference and env plans and on the entry point's Go tests)
  - That there is exactly one analyzer in each region in use, its type is `ORGANIZATION`, its name is `<project>-organization-external`, and it writes no configuration or tags (Unit Test)
  - That the Resource of the security CI role's creation and read is only the ARNs of the analyzers of this name in the regions in use, and that the role holds no deletion or tag writes (deployment-identity Unit Test). That the regions named by the CI role's Allows are limited to the regions in use (`PLAN-REGION-08`). `PLAN-REGION-09`: in a plan that has the target security policies, it reads `project` from the management policy name, and the partition and account from the ARN of the workload policy. If it cannot read them, it reports a violation. In a supported partition, for each target creation and read policy, it checks that there is exactly one Allow statement with the declared Sid, that its Action is the one prescribed, that it has no Condition, and that its Resource matches, without duplicates, the ARNs for all regions in use of that partition, account and name. In the readable policies of the checked roles, it also examines other Allows that can match an analyzer of the same name, taking wildcards in Action and Resource and policy variables into account, and reports a statement that includes anything outside the target ARNs as a violation. In an unsupported partition, it reports as a violation an Allow with a declared Sid of the target policies, or an Allow that matches creating or reading an analyzer of the same name. `PLAN-REGION-10`: it checks the shape of the `deployment_identity.organization_analyzer` declaration. `name_suffix` and `policy_suffix` are `^-[a-z0-9-]+$`, the keys of `statements` are the two `security_tooling` and `security_tooling_read`, and each value holds only the strings `sid` and `action`. A missing key, a wrong type or an extra key is a violation.
  - That a plan that deletes or replaces the analyzer fails on `PLAN-STATE-01`
  - That the entry point does not read outside the regions in use, does not write, and reports zero, two or more, a different type, a state other than `ACTIVE`, and an unreadable list as `❌` (the Go tests of `scripts/aws/setup`)
- Not guaranteed
  - The security apply role has, for other components, the conditional SLR creation above and Allows for the Organizations `ListAccounts`, `ListAWSServiceAccessForOrganization`, `ListDelegatedAdministrators` and `DescribeOrganization`. If creation succeeds in the first apply, what is confirmed is only that it could be created under the SLR, delegation settings and effective permissions at that time. Success alone does not identify the individual permissions used, or whether `CreateAnalyzer` alone suffices
  - That the service-linked role is created in each account of the organization and the analyzer becomes `ACTIVE` (only the state at the time the entry point is run is known)
  - That external access to resources in each account of the organization actually becomes findings
  - External access to resources outside the regions in use. This includes sharing by requests excluded from the deny of `DenyUnusedRegions`.
  - That findings are made known to humans. No notification is placed
  - That an SCP protects the analyzer in the security account. `deny-baseline-stop` denies `DeleteAnalyzer` outside the CI apply role, but does not protect against misuse of the CI apply role or against principals SCPs do not apply to

## Verification

| Decision | Unit Test (`terraform test`, mock plan) | Policy Test | Outside the plan |
| --- | --- | --- | --- |
| 1 | `internal/access-analyzer/tests/`: one per region, `ORGANIZATION` with the same name, no configuration or tags, the boundaries of the naming rule. `tests/access_analyzer.tftest.hcl`: exactly one in each region in use, named `<project>-organization-external` | — | That it is actually `ACTIVE` is checked by the entry point (decision 5) |
| 2 | `tests/access_analyzer.tftest.hcl`: the set when the provider's region is Tokyo, us-east-1 or eu-west-1, and that the plan stops in a partition with no set | — | — |
| 3 | deployment-identity `permissions*.tftest.hcl`: exact match of the security creation and read statements (the ARNs of the regions in use), the ARNs when the provider's region is us-east-1, no statements in a partition with no regions in use or in a non-security env, and no deletion or tag writes | `PLAN-REGION-08`: the regions named by the CI role's Allows are limited to the regions in use. `PLAN-REGION-09`: in a plan that has the target security policies, it reads `project` from the management policy name, and the partition and account from the ARN of the workload policy. If it cannot read them, it reports a violation. In a supported partition, for each target creation and read policy, it checks that there is exactly one Allow statement with the declared Sid, that its Action is the one prescribed, that it has no Condition, and that its Resource matches, without duplicates, the ARNs for all regions in use of that partition, account and name. In the readable policies of the checked roles, it also examines other Allows that can match an analyzer of the same name, taking wildcards in Action and Resource and policy variables into account, and reports a statement that includes anything outside the target ARNs as a violation. In an unsupported partition, it reports as a violation an Allow with a declared Sid of the target policies, or an Allow that matches creating or reading an analyzer of the same name. `PLAN-REGION-10`: it checks the shape of the `deployment_identity.organization_analyzer` declaration. `name_suffix` and `policy_suffix` are `^-[a-z0-9-]+$`, the keys of `statements` are the two `security_tooling` and `security_tooling_read`, and each value holds only the strings `sid` and `action`. A missing key, a wrong type or an extra key is a violation. | The actual creation is the first apply |
| 4 | — | The declaration of the protected type in `plan.stateful_protection` | — |
| 5 | — | — | The Go tests of `scripts/aws/setup` (the judgment, not reading outside the regions in use, not writing, stopping on a malformed declaration) |

- Integration Test and E2E Test do not run against the real environment (repository-wide/ADR-0401 (testing-policy) decision 5). Record the observations that remain besides plan, promotion apply and drift, and the failure modes they do not see, in the format of decision 12 of the same. **The remaining observations are no substitute for Integration Test**

    | Failure mode | Remaining observation |
    | --- | --- |
    | It cannot be created from the delegated administrator's CI role | The first apply to security (CloudTrail event history) |
    | The analyzer becomes `DISABLED` or `FAILED` | The entry point `make setup-security-tooling-access-analyzer-check` (only the state at the time it is run) |
    | Drift after creation | Scheduled drift detection of the env root |

## Consequences

- The security CI plan and apply roles hold reading of the organization analyzers in the regions in use, and the apply role holds creation (deployment-identity/ADR-0201 decision 13)
- To delete or rename an organization analyzer, a human deletes it with a security principal. While `deny-baseline-stop` is attached to the Security OU, revise the SCP statement first

## Conditions for revisiting

- When the first apply fails for lack of Organizations reads or service-linked role creation (confirm in CloudTrail, then add that Action)
- When internal access or unused access analysis is needed (estimate the cost)
- When the regions in use are expanded
- When finding notification or export is needed
- When common tag input is wired
