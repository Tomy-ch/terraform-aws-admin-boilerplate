# ADR-0104: Place the ECR registry scanning configuration in the regions in use outside the management account, with ENHANCED, continuous scanning and all repositories

- Status: Accepted
- Date: 2026-12-10
- Scope: account-baseline
- Related: repository-wide/ADR-0207, repository-wide/ADR-0209, repository-wide/ADR-0401, account-baseline/ADR-0001, account-baseline/ADR-0101, account-baseline/ADR-0201, security-tooling/ADR-0401, image-registry/ADR-0301, deployment-identity/ADR-0201

## Context

The ECR registry scanning configuration exists once per account x region. Its owner is account-baseline (image-registry/ADR-0301 decision 1).

Inspector's ECR scanning is enabled by the Inspector policy of Organizations in the regions in use of the member accounts outside the management account (security-tooling/ADR-0401). The Amazon Inspector User Guide writes that enabling means "you change the scanning configuration setting for your private registry from basic scanning to enhanced scanning". About frequency and filter it writes "the configuration settings for basic scanning versus continuous scanning can only be modified in Amazon ECR". Which rules enabling writes is not in the official documentation. The ECR User Guide describes an ENHANCED configuration given no rules as "continuous scanning for all repositories". A repository that matches no filter is not scanned.

In two regions of a member account, after enabling, there was one rule of ENHANCED, continuous scanning and filter `*` (a read on 2026-12-10).

The Provider's `aws_ecr_registry_scanning_configuration` PUTs the configuration on create and update, and PUTs BASIC with no rules on delete.

## Decision

1. The ECR registry scanning configuration is `scan_type = "ENHANCED"` with one rule. It is `scan_frequency = "CONTINUOUS_SCAN"`, and the filter is `*` (WILDCARD).
   In the organization used to develop this repository, `scan_type` is `BASIC` while Inspector is stopped ("This repository's operation"). The rule does not change. <!-- sample:line -->
2. It is placed in the regions in use (`used_by_partition` of `modules/default-regions`) of the five accounts outside the management account. This is the same as the scope in which Inspector is enabled.
3. The existing configuration is not imported. The first apply PUTs the declared values. The values before the PUT do not appear in the plan, so right before promotion the owner reads the current values of the five accounts (`make setup-organization-baseline-inspector-member-status`). If an account differs from the declaration, promotion stops. Aligning a differing value to the declared value is a change, not an import, and gets separate approval.
4. It does not hold the enabling of Inspector (account-baseline/ADR-0001 decision 3). In a new member account, the workload root is applied after Inspector's ECR scanning has been enabled.
5. Changes to this configuration are limited to the CI apply role (`deny-baseline-stop` of account-baseline/ADR-0201).

## Alternatives considered

### Option A: Take over the existing configuration with an `import` block in the env root

The previous values appear in the plan. However, `import` in an env root is limited to stage 2 of bootstrap and to transfers of ownership between accounts (repository-wide/ADR-0202 decision 7), and that would need revising. The form of an import ID with a region has not been confirmed. A tool that mechanically judges that there is only an import and no change is also needed. The finished tree would be the same declaration as this decision.

### Option B: Place in the 17 regions enabled by default of the six accounts

Inspector is not enabled in the management account or outside the regions in use. The behavior when ENHANCED is PUT there is not in the official documentation. It does not fit the decision to place costly detection in the regions in use (repository-wide/ADR-0209 decisions 1 and 8) or the decision to exclude the management account from Inspector's scope (security-tooling/ADR-0401 decision 6).

### Option C: Hold no configuration, and leave it to the enabling of Inspector and the ECR default

Frequency and filter are not declared. Neither a change that narrows the filter nor a change back to BASIC appears in the plan.

### Option D: Hold no configuration, and deny `ecr:PutRegistryScanningConfiguration` by SCP without exception

It freezes without declaring the values. Drifted values cannot be fixed even by CI. If the writer of Inspector's enabling is subject to the SCP, enabling also stops (not confirmed).

### Alternatives for the values

- Make the filter `<project>-<env>/*`: the owner is at the account level, and `*`, the same as the ECR default, does not collide with the value Inspector writes
- Also place a `SCAN_ON_PUSH` rule: if it matches the same repository, continuous scanning wins (ECR User Guide), so it is not needed

### Evaluation

| Axis | Option A | Option B | Option C | Option D | Adopted |
| --- | --- | --- | --- | --- | --- |
| Security | High | Medium (behavior outside the scope is unknown) | Low | Medium | High |
| Testability | Medium (needs a tool to judge the import) | Medium | Low | Low | High |
| Contract Clarity | Medium | Low | Low | Low | High |
| Maintainability | Low (import leftovers) | Medium | High | Medium | High |
| Scope Control | Low (widens a repository-wide ADR) | Low | High | Medium | High |

For the definitions of the axes, see repository-wide/ADR-0101 (architecture-principles).

## What is deliberately given up

- Seeing the values before the first apply in the plan (replaced by the owner's read)
- The registry scanning configuration of the management account and outside the regions in use

## Guarantee scope

- Guaranteed: in the plans of the reference and of the workload roots of the five accounts, exactly one of this configuration exists in each region in use, and the values are as in decision 1. The plan's Policy stops a change to BASIC, a missing rule, a change of frequency or filter, and deletion and replacement. Drift between the declaration and the actual values appears in the plan
  - In the organization used to develop this repository, while Inspector is stopped, it is `BASIC` instead of `ENHANCED` ("This repository's operation") <!-- sample:line -->
- Not guaranteed: that repositories are actually scanned continuously. That the CI apply role can pass a PUT that changes the values (what the first apply shows is only that a PUT of the same values passes). Values that changed between the owner's read and the PUT (the first apply silently aligns them to the declared values). The values after Inspector is disabled and re-enabled. Whether a member principal can narrow the filter under the organization's policy. That the writer of Inspector's enabling is not subject to the SCP

## Verification

- Unit Test: `internal/registry-scanning/tests/` confirms one per region, the values, and the rejection of an empty set. `tests/contract.tftest.hcl` confirms the count per env (0 for admin, the number of regions in use for the others) and that the set follows a non-default home region
- Policy Test (`make tf-policy`): `PLAN-RSC-*` checks, in the plans of the reference and of the workload roots of the five accounts, that exactly one exists in each region in use (it fails on zero, missing or extra), and checks the values. It fails if an attribute it checks is absent or unknown. `PLAN-STATE-*` stops deletion and replacement. `PLAN-ORG-09` checks that `ecr:PutRegistryScanningConfiguration` is among the Actions that `deny-baseline-stop` denies
- drift 0: the plan run after the first apply of each account has no diff for this configuration. The periodic plan (`terraform-drift.yaml`) checks it

## Consequences

- The apply roles of the workload roots of the five accounts need read and write of this configuration (deployment-identity/ADR-0201 decision 13)
- The ECR API destinations of the regions in use are added to the CI egress class `aws-baseline`. Destinations are per class, so they also open to the management account's workload job
- Deleting the configuration returns it to BASIC with the same `ecr:PutRegistryScanningConfiguration`. With the apply role's permissions, creation and deletion cannot be separated

<!-- sample:begin -->
## This repository's operation

This section applies only to the organization used to develop this repository. While "This repository's operation (deviation from the official recommendation)" of security-tooling/ADR-0401 stops Inspector, Inspector changes the ECR registry scanning configuration to `BASIC` and keeps the rule (`CONTINUOUS_SCAN`, `*`, `WILDCARD`) (a read on 2026-12-20, in every region in use of the five accounts). With the declaration of decision 1 as is, a change from `BASIC` to `ENHANCED` appears in the plan of each account.

1. While `inspector_on` (a bool literal) in `internal/registry-scanning/main.tf` is `false`, `scan_type = "BASIC"` is declared. The rule stays as in decision 1. The value is the same as `inspector_on` of organization-baseline.
2. When stopping, apply the management account's identity root (the Inspector policy) first and the workload roots of the five accounts after. The later apply does not PUT, because the value Inspector wrote matches the declaration.
3. When restoring, also apply the management account's identity root first and the workload roots of the five accounts after. In an account where Inspector did not restore `ENHANCED`, the later apply PUTs `ENHANCED`.
4. The first apply of the workload root of a new member account is done during an inspection (the same section of security-tooling/ADR-0401).

Guaranteed: `scan_type` matches the value of `inspector_on`, and `inspector_on` of account-baseline and of organization-baseline have the same value (`internal/registry-scanning/tests/`). `PLAN-RSC-02` accepts the same `scan_type` (`ENHANCED` or `BASIC`) in every region in use, together with the rule of decision 1.

Not guaranteed: that the ECR API accepts the pair of `BASIC` and `CONTINUOUS_SCAN` in a PUT (RegistryScanningRule in the ECR API Reference gives `SCAN_ON_PUSH` as the frequency for `BASIC`. The current value was written by Inspector, and no PUT happens while it matches the declaration). That an apply passes when the order prescribed for stopping or for restoring is reversed. That Inspector restores `ENHANCED` after restoring.
<!-- sample:end -->

## Conditions for revisiting

- When the rule values that Inspector's enabling writes appear in the official documentation (the read of decision 3 becomes unnecessary, or the values change)
- When Inspector's scope (accounts or regions) changes
- When ECR abolishes per-repository scanning configuration (together with the revisiting of image-registry/ADR-0301)
