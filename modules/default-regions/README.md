# default-regions

A general module that outputs, per partition, the set of Regions AWS enables by default (those that are not opt-in) (ADR-0102 decision 12, [ADR-0209](../../docs/adr/0209-default-regions-for-regional-controls.md)). It has no resources and no provider. The use cases that place safe-side per-Region settings, and the permissions of the CI role that applies them, read the same set. It also outputs the set of used Regions (the caller's provider Region and us-east-1).

## What it owns

| Output | Value | Consumers |
| --- | --- | --- |
| `by_partition` | A set of default-enabled Regions keyed by partition. It holds only the 17 of `aws` | `account-baseline` (`for_each` and `region = each.key` of the per-Region settings outside Config recording), `deployment-identity` (the `aws:RequestedRegion` Deny and the `ec2:Region` condition of the CI role), `organization-baseline` (the check of the supported partition), `audit-evidence` (the check that the GuardDuty export Region is not opt-in) |
| `used_by_partition` | A set of used Regions (the input `home_region` and us-east-1) keyed by partition. It holds only `aws` | `organization-baseline` (`aws:RequestedRegion` of `DenyUnusedRegions` in `deny-enable-region`, the Deny of `organization_admin`, the delegated administrator designation), `account-baseline` (Config recording), `security-tooling` (`for_each` of the GuardDuty finding export destinations) |

The only input is `home_region` (required. The caller's provider Region. Pass the value of `data.aws_region`). The set itself is not an input. `make egress-check` resolves the `data.aws_region.<name>.region` passed to `home_region` as the region of the root's aws provider.

Default-enabled Regions are those launched before March 20, 2019, and they cannot be disabled (AWS Account Management Reference Guide "Enable or disable AWS Regions in your account"). The set neither grows nor shrinks, so it is held as a literal.

## What it does not own

- Sets for partitions other than `aws`. No key is placed, so a reading use case stops the plan or places no statement (ADR-0209 decisions 2 and 4)
- Opt-in Regions (what ADR-0209 deliberately discards)
- User input. The set is not an input (ADR-0204 decision 2, ADR-0208 decision 3). `home_region` is not user input; it is the caller's provider Region

## Copies

Copies for tools that do not read Terraform are limited to the following three (ADR-0209 decision 6).

- `default_regions.aws` in `conftest/plan/decl.json`: `PLAN-ACB-01` fails when it drifts from the Regions of the account-baseline reference plan, and `PLAN-REGION-02` fails when it drifts from the CI role's Deny (Actions outside the services limited to used Regions)
- `organization_baseline.unused_regions.used_regions` in `conftest/plan/decl.json`: a copy of the used Regions (`used_by_partition`). It fails when it drifts from the Regions of the SCP and the Inspector policy (`PLAN-ORG-*`), the Regions of the Config types in account-baseline (`PLAN-ACB-01`), or the part of the CI role's Deny covering Actions of services limited to used Regions (`PLAN-REGION-02`)
- `region_set` in `.github/egress.toml`: the change that declares a job running a root placed on the set adds it. `make egress-check` fails when the placed region and the destination region drift

## What it does not guarantee

- That the set matches the AWS definition. `tests/contract.tftest.hcl` checks exact equality with the 17 Regions written in the test, so the test does not fail when the AWS definition changes
- That a use case is refused when it writes the same set as a literal without calling this module. Only review checks this

## Versions

- Terraform is `>= 1.6.0, < 2.0.0`. It has no provider. The lower bound is required by `expect_failures`, which the tests use (`terraform test` from 1.6.0)

## Official implementation reference (ADR-0206 decisions 7 and 8)

Reference date: 2026-11-25

- Primary source consulted: AWS Account Management Reference Guide "Enable or disable AWS Regions in your account" (the table of the 17 default-enabled Regions and the table of opt-in Regions)
- Registry modules holding a set of Regions with AWS / HashiCorp as publisher were not searched for. The set is a copy of the AWS definition and has no mechanism
- AWS Provider v6.70.0: this module has no provider, and no findings were taken from the Provider documentation. It is the version with which the use cases that use the set (`account-baseline`, `deployment-identity`) use the `for_each` and `region` arguments

Adopted findings:

- The set is the default-enabled Regions launched before March 20, 2019. They cannot be disabled, so they are enabled in every account (same guide)
- The set neither grows nor shrinks, so it is held as a literal

Findings not adopted and reasons:

- Reading enabled Regions with `data.aws_regions`: the result changes with the account state and calls an API at plan time. The CI role's permissions and the egress destinations cannot be enumerated with a fixed set ([ADR-0209](../../docs/adr/0209-default-regions-for-regional-controls.md) decision 3)
- Building the set from the SSM public parameter (`/aws/service/global-infrastructure/regions`): it also includes opt-in Regions and calls an API at plan time. Not adopted for the same reason
