# ADR-0101: Place per-region settings in the set of repository-wide/ADR-0209, and stop the plan when an enabled region is outside the set

- Status: Accepted
- Date: 2026-11-24
- Scope: account-baseline
- Related: repository-wide/ADR-0204, repository-wide/ADR-0207, repository-wide/ADR-0208, repository-wide/ADR-0209, account-baseline/ADR-0001, account-baseline/ADR-0102, account-baseline/ADR-0104

## Context

repository-wide/ADR-0209 (default-regions-for-regional-controls) owns the set in which per-region settings are placed, how they are placed (`for_each` and `region = each.key`), and the CI path. Decisions 1 and 2 are the application of repository-wide/ADR-0209 decisions 2 and 3 to account-baseline. The decisions specific to account-baseline are decision 3 onward.

EC2.7, IAM.28, Config.1, EC2.172, SSM.6, SSM.7 and EMR.2 evaluate per region. AWS SRA requires enabling Config in "each member account and AWS Region that contains the resources". Regions added after the default regions are opt-in. Enabling one widens the regions usable in the account beyond the set.

## Decision

1. Per-region settings are placed in every region of the set of repository-wide/ADR-0209 (default-regions-for-regional-controls) (the output of `modules/default-regions`), with `for_each` and the resource's `region = each.key`. The provider stays single.
2. In a partition for which `modules/default-regions` has no key, a postcondition of `data.aws_partition` stops the plan.
3. If the regions enabled in the account include one outside the set, a precondition of a per-region setting resource that reads `data.aws_regions` (without arguments) stops the plan. The settings cannot be placed in an account where an opt-in region is enabled.
4. Enabling opt-in regions is denied by an SCP attached to the member OUs. `organization-baseline` owns where SCPs are attached. SCPs do not apply to the management account, so for opt-in regions in the management account there is only the after-the-fact detection of decision 3.
5. The internal modules group the per-region settings placed in every region into `internal/regional-controls` and the once-per-account settings into `internal/account-controls`. The module boundary separates the place that receives the set and expands it with `for_each` from the place that does not receive the set. Config recording is placed in the regions in use, so it is separated into `internal/config-recorder` (account-baseline/ADR-0102 (config-recorder-in-every-account) decision 1). The ECR registry scanning configuration also changes presence by `env` and is placed in the regions in use, so it is separated into `internal/registry-scanning` (account-baseline/ADR-0104).

## Alternatives considered

### Option A: Place only in the provider's region

EC2.7, IAM.28, Config.1 and others fail in the other regions. The failure would be recorded as a deviation under repository-wide/ADR-0207 (default-value-policy) decision 11. It loses encryption, external access and configuration history for resources created in unused regions.

### Option B: Use the names from `data.aws_regions` in `for_each`

Not adopted, for the same reason as Option B of repository-wide/ADR-0209 (default-regions-for-regional-controls). The set is not decided at plan, and opt-in regions are added silently.

### Option C: Receive as input the set of regions that the organization's SCP allows

It holds no SCP that narrows regions by an allow list (the SCPs of `organization-baseline` are deny lists). The default regions cannot be disabled, so narrowing the set does not change the fact that resources can be created there.

### Evaluation

| Axis | Option A | Option B | Option C | Adopted |
| --- | --- | --- | --- | --- |
| Security | Low | Medium (the set changes silently) | Medium | High |
| Testability | High | Low (the set is not decided at plan) | Medium | High |
| Contract Clarity | High | Medium | Low (takes an AWS representation as input) | High |
| Maintainability | High | Low | Medium | Medium (17 times the instances) |
| Scope Control | Medium | Low | Low | High |

For the definitions of the axes, see repository-wide/ADR-0101 (architecture-principles).

## What is deliberately given up

- Using opt-in regions
- Using it in partitions other than aws

## Guarantee scope

- Guaranteed: in the reference plan, the per-region settings exist in exactly the regions of the declared set, with none missing and none extra (account-baseline/ADR-0102 owns the regions of Config recording). The plan fails if the partition is not `aws`. The plan fails if the regions enabled in the account include one outside the set
- Not guaranteed: denying the enabling of opt-in regions in the management account. The detection of decision 3 is a Terraform evaluation, not a Policy of the CI gate, and it does not work on a path that does not run that plan. The apply role's permissions and the egress for every region of the set are owned by repository-wide/ADR-0209 decisions 4 and 5

## Verification

- Unit Test: `workload_account` in `tests/contract.tftest.hcl` confirms that the aws set (17, not including the opt-in `af-south-1`) arrives, and `unsupported_partition` confirms that the plan fails in a partition other than aws. `opt_in_region_enabled` in `internal/regional-controls/tests/` confirms that the plan fails with an enabled region outside the set, and `empty_regions` confirms that an empty set is rejected
- Policy Test (`make tf-policy`): `PLAN-ACB-01` checks, for each use case instance in the reference plan of account-baseline, that the per-region types and each of the two SSM settings exist in exactly the regions of `default_regions.aws` in `conftest/plan/decl.json`, with none missing and none extra (for the Config types, see the Verification of account-baseline/ADR-0102). It also fails a change whose region is not decided at plan

## Consequences

- The per-region instances grow by the number of regions in the set, and the apply role's permissions and the CI egress are also needed for the regions of the set
- The source of truth for the aws set of 17 is `modules/default-regions`, and the following catch drift in the copies
  - `default_regions.aws` in `conftest/plan/decl.json`: if it drifts from the module, the regions placed in the reference plan and the declaration differ, and `PLAN-ACB-01` of `make tf-policy` fails
  - `workload_account` in `tests/contract.tftest.hcl` (count 17, including `ap-northeast-1` and not including `af-south-1`): if the count or these two elements change, `make tf-test` fails. Swapping other regions without changing the count does not fail this test; `PLAN-ACB-01` fails it

## Conditions for revisiting

- When a user who uses opt-in regions appears
- When a user who uses it in a partition other than aws appears
