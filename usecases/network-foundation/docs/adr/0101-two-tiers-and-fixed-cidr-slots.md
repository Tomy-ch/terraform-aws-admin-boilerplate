# ADR-0101: Split subnets into two tiers, private and isolated, and allocate CIDRs in fixed slots

- Status: Accepted
- Date: 2026-11-19
- Scope: network-foundation
- Related: repository-wide/ADR-0101, repository-wide/ADR-0102, repository-wide/ADR-0202, repository-wide/ADR-0204, repository-wide/ADR-0207, repository-wide/ADR-0301, network-foundation/ADR-0102

## Context

Changing a subnet's CIDR replaces the subnet, and the resources that hold ENIs inside it are also recreated (repository-wide/ADR-0202 (internal-topology-as-implementation-detail) decision 8). An allocation in which existing CIDRs do not move when tiers or AZs are added later must be decided first. Even in an environment with external egress enabled, the data tier is required to have no route out of the VPC (repository-wide/ADR-0301 (least-privilege-policy) decision 16).

## Decision

1. There are two tiers, `private` (workload) and `isolated` (the data tier). Neither has a route out of the VPC. Even in an environment with external egress enabled, `isolated` has no route out of the VPC.
2. Split the VPC's CIDR into 16 (`cidrsubnet(cidr, 4, n)`), and make each group of four a slot. Assign slot 0 to `private` and slot 1 to `isolated`, and leave slot 2 (public entry) and slot 3 (external egress) free for later tiers. The position inside each slot is determined by the position in `availability_zone_ids`.
3. AZs are received by AZ ID, not by AZ name. The mapping between AZ names and physical zones differs per account, and an ID points to the same zone across accounts. There are 2 to 4 of them.
4. Removing or reordering an element in the middle of `availability_zone_ids` replaces the subnets after it. When adding an AZ, add it at the end.
5. The VPC's CIDR is `/16` to `/24`. At `/24`, the subnets become `/28` (the AWS minimum).
6. Place one Route Table per pair of tier and AZ. External egress routes point to per-AZ devices, so splitting later means reassigning associations.
7. The set of tiers and the allocation are an independent judgment (priority 6 of repository-wide/ADR-0207 (default-value-policy) decision 3), and the record of the reason is this ADR (decision 4 of the same).

## Alternatives considered

### Option A: Receive the number of AZs, and pick usable AZs from the front (`az_count` of `aws-ia/vpc`)

When AWS adds an AZ, the selected AZs shift, and the subnets are replaced.

### Option B: Receive the tiers and the subnet CIDRs as inputs (`subnets` of `aws-ia/vpc`)

The subnet configuration becomes a pass-through of the Provider's representation (repository-wide/ADR-0101 (architecture-principles) decision 9, repository-wide/ADR-0204 (no-generic-escape-hatch) decision 2).

### Option C: Use a single tier

When external egress is enabled, the data tier would have to be moved off the subnet that has a route (a replacement).

### Option D: Place a custom Network ACL on the isolated tier

A tier with no route does not get added blocking. A Network ACL is stateless, and every time a consumer adds traffic to a gateway-type VPC Endpoint, a rule change is needed.

## What is deliberately given up

- Half of the VPC (slots 2 and 3) is unused in an environment with no public entry and no external egress.
- Configurations with one AZ or with five or more AZs, free specification of tiers and CIDRs, and custom Network ACLs (unsupported in the README).

## Guarantee scope

- The CIDR allocation, that existing CIDRs do not move when an AZ is added at the end, and that there is one Route Table per pair of tier and AZ with empty routes, are seen by `internal/subnet-tiers/tests/` on a mock plan.
- There is no check that stops removal or reordering of AZs in the middle.

## Verification

- `internal/subnet-tiers/tests/layout.tftest.hcl` and `routing.tftest.hcl`
- `tests/validation.tftest.hcl` fixes the allowed values of `cidr` and `availability_zone_ids`.

## Consequences

- Later tiers (public entry, external egress) are cut out of slots 2 and 3, so they can be added without moving existing subnets.

## Conditions for revisiting

- When the external egress tier needs two or more subnets per AZ and does not fit in slot 3 (#27).
- When a check that stops removal of AZs in the middle (detection of replacement by Policy) is added (#813).
