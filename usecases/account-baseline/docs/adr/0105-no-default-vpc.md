# ADR-0105: Delete the default VPC in every region enabled by default in the six accounts, and stop the plan if one exists

- Status: Accepted
- Date: 2026-12-14
- Scope: account-baseline
- Related: repository-wide/ADR-0206, repository-wide/ADR-0209, repository-wide/ADR-0401, repository-wide/ADR-0601, repository-wide/ADR-0702, account-baseline/ADR-0101, account-baseline/ADR-0201, organization-baseline/ADR-0101, deployment-identity/ADR-0201

## Context

AWS creates a default VPC in each region of an account. The default VPC has an Internet Gateway and default subnets that automatically assign public IPs, and a launch that does not specify a subnet is placed there. The default VPC exists once per account x region. Its owner is this use case, which holds the account-level safe-side settings (the owner's decision, 2026-12-14).

AWS Control Tower deletes the default VPC in the governed regions for accounts created with Account Factory and for the landing zone's management account (Control Tower User Guide). Among Security Hub's EC2 controls, none checks that there is no default VPC. EC2.9 (public IPv4 of instances) and EC2.15 (automatic public IP assignment of subnets) name the default VPC and the default subnets as a cause.

In member accounts, the SCP denies requests outside the regions in use. The exceptions are the CI plan and apply roles and the break-glass role of a member account that is being bootstrapped (organization-baseline/ADR-0101 (organizational-units-and-policies) decisions 9 and 12).
SCPs do not apply to the management account.

## Decision

1. There is no default VPC in any region of the set of repository-wide/ADR-0209 (default-regions-for-regional-controls) decision 2 in the six accounts. The targets are the pairs of the six accounts, including the management account, and the 17 regions of the set.
2. An existing default VPC is deleted once by the owner through the write entry point of repository-wide/ADR-0702 (repository-operations-substrate) decision 27 (an exception to repository-wide/ADR-0601 (change-delivery-path) decision 11). In a member account, it is deleted during bootstrap with that account's break-glass role (organization-baseline/ADR-0101 decision 9). The change that closes bootstrap does not pass the release line gate if any of the 17 regions of that account's set has a default VPC or cannot be read (repository-wide/ADR-0604 (state-split-by-apply-role) decision 6). The entry point counts, per pair, ENIs, instances, VPC endpoints, NAT gateways, peering, non-default subnets, non-default security groups and non-main route tables. It does not write to a pair where any of them exists or where the reads are incomplete. It deletes only the default subnets, the Internet Gateway and the default VPC. Right before writing, it re-reads the dependencies, and at the end it reads back and confirms zero.
3. `internal/regional-controls` reads the default VPC per region of the set, and a postcondition that passes only on zero stops the plan. A read failure or denial also stops the plan.
4. Creating a default VPC or default subnet (`ec2:CreateDefaultVpc`, `ec2:CreateDefaultSubnet`) is denied by a statement of `deny-baseline-stop` that has no principal exception (account-baseline/ADR-0201 (baseline-settings-changed-only-by-ci-apply)). In the management account, there is only the finding of a reappearance by the plan check of decision 3.
5. The CI plan and apply roles are given only the reads of decision 3 and are not given permission to delete the default VPC (deployment-identity/ADR-0201 (enumerated-permissions) decision 13).

## Alternatives considered

### Option A: Import `aws_default_vpc` with `force_destroy = true`, and delete it by removing the declaration in the next change

Import and deletion would each be promoted to all targets separately, and a temporary delete permission would be distributed to the CI role and then withdrawn. A reappearance after the declaration is removed needs a separate check.

### Option B: Declare `aws_default_vpc` permanently

Once the import passes and the diff disappears, it accepts that a default VPC exists.

### Option C: Hold only the denial of creation

Existing default VPCs remain.

### Evaluation

| Axis | Option A | Option B | Option C | Adopted |
| --- | --- | --- | --- | --- |
| Security | Medium (temporary delete permission for CI) | Low (accepts existence) | Low (existing ones remain) | High |
| Testability | Medium | Medium | High | High (plan check) |
| Contract Clarity | Medium | Low | Medium | High |
| Maintainability | Low (two promotions) | Medium | High | Medium (one-time entry point) |
| Scope Control | Medium | Medium | High | High |

For the definitions of the axes, see repository-wide/ADR-0101 (architecture-principles).

## What is deliberately given up

- Launches that do not specify a subnet, and the default behavior of services that presuppose the default VPC
- The IDs of the deleted default VPCs and subnets (recreating them does not bring back the same IDs)

## Guarantee scope

- Guaranteed: in the real plans of the 17 regions of the six accounts, the plan fails if a default VPC exists. In a member account, while a default VPC remains in any of the 17 regions, the change that closes bootstrap does not pass the release line gate. In the five member accounts, the SCP denies creating a default VPC and default subnet for every principal, including the CI apply role (up to the form of the statement)
- Not guaranteed: stopping root, break-glass or the CI role from recreating the default VPC in the management account. The delay of detection until the next plan. Migrating launch configurations that implicitly use default subnets. The actual denial by the SCP (EC2 create Actions are not invoked, because an SCP denial cannot be determined from the response. Once a means to determine it is confirmed, it counts as a measurement). The recovery path when a remaining default VPC is noticed after bootstrap is closed (returning to `bootstrapping` also removes the SCP that governs the use of `OrganizationAccountAccessRole`, so it is not made a normal recovery)

## Verification

- Unit Test: `internal/regional-controls/tests/` confirms that the plan passes if there are zero default VPCs in all 17 mock regions, and that it fails on the postcondition if there is one in one region
- Policy Test: confirms that `deny-baseline-stop` has a Deny of `ec2:CreateDefaultVpc` and `ec2:CreateDefaultSubnet` with no principal exception, and that the CI plan and apply roles' reads of the default VPC are limited to the 17 regions and have no delete Action (`PLAN-ORG-*`, `PLAN-REGION-*`)
- Real plan: the CI plans of the six workload roots evaluate the check of decision 3 and pass
- First deletion: the entry point counts dependencies per pair, outputs the pairs it does not write to, reads back the deleted pairs and records zero (`docs/setup/account-baseline.md`). In members, it is done within the bootstrap procedure (`docs/setup/member-bootstrap.md`)
- Unit Test (`scripts/aws/tf-local`): when the management account's identity root has a `removed` block that releases the member, the plan entry point of the member's identity root fails on a default VPC in any of the 17 regions, on a region it cannot read, and on fewer than 17 regions read

## Consequences

- If the default VPC is recreated in one region or the read permission is missing, the plan of that account's workload root stops
- The CI plan and apply roles gain reads of the default VPC in 17 regions
- The owner gains a one-time write. In members, it is run during bootstrap with that account's break-glass role (organization-baseline/ADR-0101 decision 9)
- The member account bootstrap procedure gains the deletion of the default VPC, and the plan entry point of the closing change reads the default VPC of 17 regions

## Conditions for revisiting

- When Security Hub or AWS SRA recommends keeping the default VPC, or places a control that checks the absence of the default VPC
- When AWS releases an Organizations policy that stops the creation of default VPCs (such as an attribute of a declarative policy)
- When users need to use a service that presupposes the default VPC

## Official implementation reference

- Adopted findings: AWS Control Tower's Account Factory and landing zone delete the default VPC in the governed regions of new accounts and of the management account (Control Tower User Guide, 2026-12-14)
- Adopted findings: AWS Control Tower's region deny control (GRREGIONDENY) excludes the execution role for account provisioning and re-applying governance (`AWSControlTowerExecution`) from the region deny (Control Tower Controls Reference, 2026-12-22). The form of excluding the provisioning principal from the deny only during provisioning is adopted. The order between the principal that deletes the default VPC and the region deny control is not in the documentation (Control Tower User Guide "Overview of AWS Control Tower and VPCs", "How AWS Control Tower works with roles", 2026-12-22)
- Security Hub's EC2 controls do not check whether a default VPC exists (EC2.9 and EC2.15 only name it as a cause)
