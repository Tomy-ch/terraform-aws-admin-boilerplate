# network-foundation

A use case that holds one set of VPC, subnets, Route Tables and VPC Flow Logs in each environment account (dev, stg, prd). Other use cases that place resources inside the VPC receive this use case's outputs as inputs ([network-foundation/ADR-0001](docs/adr/0001-one-vpc-per-environment-account.md)).

## Problem solved

Use cases that place resources inside a VPC (VPC Endpoint, ECS, RDS and so on) assume the same VPC and subnets. The rules of the VPC's default Security Group, the routes of the main Route Table, and Flow Logs exist once per VPC. With two owners they overwrite each other; with no owner they stay at the AWS defaults. This use case holds the VPC and its default resources as the single owner and hands them to other use cases by identifier.

## Execution form and network boundary

- No processing runs on AWS. Terraform creates the resources
- **It has no external egress.** It holds no Internet Gateway, NAT Gateway, egress-only Internet Gateway or VPC peering, and no Route Table has a route outside local ([network-foundation/ADR-0102](docs/adr/0102-routes-owned-by-network-foundation.md)). The guarantee covers only the routing layer. It does not block outbound reach through DNS via Route 53 Resolver ("What it does not guarantee")
- Subnets assign neither public IPs nor IPv6 automatically
- The default Security Group has no rules. Permission for traffic inside the VPC is held by the Security Group of the module on the protected side

## Public contract

| Input | Type | Meaning |
| --- | --- | --- |
| `project` | `string` | Prefix of resource names. Lowercase letters and digits, 42 characters or fewer. It does not contain a cloud-kind name (`cloud_words` of `modules/project-token`), not even as a substring ([ADR-0210](../../docs/adr/0210-project-token-names-role-not-cloud.md)) |
| `env` | `string` | `dev` / `stg` / `prd` |
| `cidr` | `string` | IPv4 CIDR of the VPC. A `/16` to `/24` within the RFC 1918 ranges, with a zero host part, not overlapping 172.17.0.0/16 |
| `availability_zone_ids` | `list(string)` | IDs of the AZs that hold subnets (e.g. `apne1-az1`). 2 to 4, no duplicates. Position determines the subnet CIDR, so append new ones at the end and do not remove one from the middle |
| `flow_logs_retention_days` | `number` | Days to retain Flow Logs. A value of 365 or more that CloudWatch Logs accepts. The lower bound is the same as `modules/log-group` (the default parameter of AWS Security Hub CloudWatch.16) |
| `flow_logs_deletion_protection` | `bool` | Whether to refuse deletion of the Flow Logs Log Group. `false` in environments that are destroyed |

No input has a default. Each is an environment value or a user requirement.

| Output | Type | Consumer |
| --- | --- | --- |
| `vpc_id` | `string` | Use cases that place Security Groups or VPC Endpoints in the VPC |
| `private_subnet_ids` | `list(string)` | Use cases that place workloads (interface endpoints of `private-aws-access`, ECS, internal ALB). In the order of `availability_zone_ids` |
| `isolated_subnet_ids` | `list(string)` | Data-tier use cases (subnet groups of RDS, Aurora, ElastiCache, OpenSearch). No route outward even in environments with external egress enabled. Same order |
| `private_route_table_ids` | `list(string)` | Use cases that place associations for gateway VPC Endpoints (S3, DynamoDB) (`private-aws-access`). Same order |
| `flow_logs_log_group_arn` | `string` | Location of logs. ARN of the VPC Flow Logs Log Group (without the trailing `:*`) |

It does not receive a destination for infrastructure alarms. It holds no resource that emits a metric worth notifying ([network-foundation/ADR-0202](docs/adr/0202-no-alarm-topic.md)).

## What it owns

| Component | Contents |
| --- | --- |
| `modules/kms` | Key that encrypts the Flow Logs Log Group (alias `<project>-<env>-network-flow-logs`) |
| `modules/log-group` | Flow Logs Log Group (`/<project>/<env>/network-foundation/vpc-flow-logs`) |
| `modules/vpc` | VPC, lockdown of the default Security Group and main Route Table, Flow Logs (`ALL`) and its delivery role (`<project>-<env>-vpc-flow-logs`) |
| `internal/subnet-tiers` | Subnets and Route Tables (with empty routes) per tier (`private` and `isolated`) per AZ, and an explicit association per subnet ([network-foundation/ADR-0101](docs/adr/0101-two-tiers-and-fixed-cidr-slots.md)) |

Subnet CIDRs are carved, by tier and AZ position, from slots of four each out of the VPC divided into 16. Slot 0 is `private`, slot 1 is `isolated`, and slots 2 and 3 are reserved for the public ingress tier and the external egress tier.

## What it does not own yet

These are not out of scope. They are added when a consumer starts.

| Not yet held | Change that adds it |
| --- | --- |
| External egress tier, Internet Gateway, external egress routes | `controlled-external-egress` (#27). This use case receives the device identifiers as inputs and writes routes into its own Route Tables. NAT Gateway, EIP and Network Firewall are held by `controlled-external-egress` |
| Public ingress tier | `public-api-alb` |

## supported / unsupported

| Category | Item |
| --- | --- |
| supported | One VPC per environment account, 2 to 4 AZs, IPv4 only |
| unsupported | IPv6 (`modules/vpc`) |
| unsupported | Transit Gateway, Site-to-Site VPN, Direct Connect, and connections to accounts outside the organization |
| unsupported | VPC peering (including within the same account). There is one VPC per environment, so there is no VPC to connect to ([network-foundation/ADR-0001](docs/adr/0001-one-vpc-per-environment-account.md)). Cross-account connections are not allowed by default ([ADR-0301](../../docs/adr/0301-least-privilege-policy.md) decision 18) |
| unsupported | CIDR allocation from IPAM and additional IPv4 CIDRs. The input would become an AWS representation |
| unsupported | Configurations with one AZ or with five or more AZs |
| unsupported | Free addition of tiers, specifying subnet CIDRs, and custom Network ACLs ([network-foundation/ADR-0101](docs/adr/0101-two-tiers-and-fixed-cidr-slots.md)) |
| unsupported | Configurations where another use case writes routes directly into this use case's Route Tables ([network-foundation/ADR-0102](docs/adr/0102-routes-owned-by-network-foundation.md)) |

## Owners

| Resource | Owner |
| --- | --- |
| VPC, default Security Group, main Route Table, Flow Logs and delivery role, Flow Logs Log Group and key | This use case |
| Subnets, Route Tables, routes, Route Table associations, Internet Gateway | This use case |
| NAT Gateway, EIP, Network Firewall, DNS Firewall | `controlled-external-egress` (#27) |
| VPC Endpoints and their Security Groups, Route Table associations of gateway endpoints | `private-aws-access` (#26) |
| Security Groups and rules of resources inside the VPC | The module of the protected use case |

## Dependent use cases and decision Issues

- Dependent use cases: none (only each environment account, that account's state backend, and the apply path)
- Decisions: #94 (owner of shared infrastructure), #111 (`modules/vpc`)

## Verification

| Layer | Tool | What it checks |
| --- | --- | --- |
| Unit | `internal/subnet-tiers/tests/`, `tests/composition.tftest.hcl` | CIDR allocation, existing CIDRs not moving when an AZ is appended, subnet attributes, empty Route Table routes, associations, names |
| Contract | `tests/contract.tftest.hcl`, `tests/validation.tftest.hcl` | Output wiring and types, accepted input values |
| Policy | `conftest/plan/network_foundation.rego` (input is the plan of `reference/tests/policy-input.tftest.hcl`) | Empty default Security Group rules, Flow Logs `ALL`, delivery role trust, empty Route Table routes and route propagation, no types outside the declaration under the use case, Flow Logs Log Group encrypted with this use case's key |
| Integration / E2E | Not held ([ADR-0401](../../docs/adr/0401-testing-policy.md)) | Each item of "What it does not guarantee" below |

## What it does not guarantee

- Creation and destruction on real AWS. At the time of this change, no env root calls this use case (the dev, stg and prd workload roots exist but do not call it. Wiring is #813)
- That Flow Logs reach the Log Group with a delivery role that lacks `logs:CreateLogGroup` (a deviation of `modules/vpc`)
- That routes and default Security Group rules added out of band appear in the diff of the next plan
- That AZ IDs are accepted by the real API (the Provider's `aws_subnet` documentation states that `availability_zone_id` is unavailable in some regions)
- That destroy does not stall. VPC Endpoints created by GuardDuty Runtime Monitoring and consumers' ENIs can stall VPC destroy
- Blocking outbound reach through DNS via Route 53 Resolver (#27)
- That `flow_logs_retention_days` and `flow_logs_deletion_protection` reach the Log Group, and that the Flow Logs destination is this use case's Log Group. `terraform test` cannot reference a child module's resources from an assert, so this use case's tests look only at the child modules' outputs. Policy (PLAN-NET-05) checks that the Log Group is encrypted with this use case's key
- Policy applies only to the reference plan. Whether to apply it to the env plan is decided when wiring into env (#813)
- That removing or reordering an entry in the middle of `availability_zone_ids` replaces subnets. No check stops it (#813)

## Official implementation reference ([ADR-0206](../../docs/adr/0206-official-implementations-as-reference.md) decision 7, 8)

Reference date: 2026-11-19

- `main.tf` of `aws-ia/vpc/aws` v4.9.0 (latest on the Terraform Registry), published by AWS
- The documentation of `aws_route_table`, `aws_route`, `aws_route_table_association` and `aws_subnet` in AWS Provider v6.73.0, and `internal/service/ec2/vpc_route_table.go`
- AWS Security Hub EC2 controls (EC2.2, EC2.6, EC2.10, EC2.15, EC2.16, EC2.21, EC2.172)

Adopted findings:

- Hold a private Route Table per AZ (`aws-ia/vpc`)
- Associate subnets with Route Tables explicitly and do not use the main Route Table (`aws-ia/vpc`, `modules/vpc`)
- Do not assign public IPs to subnets automatically (EC2.15)
- Empty the rules of the default Security Group (EC2.2) and enable Flow Logs in every VPC (EC2.6)

Findings not adopted and reasons:

- Individual `aws_route` resources of `aws-ia/vpc`: out-of-band routes do not appear in the plan ([network-foundation/ADR-0102](docs/adr/0102-routes-owned-by-network-foundation.md))
- Automatic public IP assignment on public subnets of `aws-ia/vpc`: EC2.15
- `az_count` of `aws-ia/vpc` and the configuration that toggles tiers, NAT, TGW and IPv6 by input: [network-foundation/ADR-0101](docs/adr/0101-two-tiers-and-fixed-cidr-slots.md)
- EC2.10 (EC2 interface endpoint): held by `private-aws-access`. While no consumer calls the EC2 API from inside the VPC, the endpoint is not placed, and this is recorded as a deviation ([private-aws-access/ADR-0101](../private-aws-access/docs/adr/0101-endpoints-derived-from-consumer-capabilities.md) decision 8)
- EC2.172 (VPC Block Public Access): an account- and region-level setting that does not take a VPC as parent. `account-baseline` holds it in the form that blocks both directions (`block-bidirectional`). This use case holds no Internet Gateway, so it is compatible with this setting
- EC2.16 and EC2.21 (Network ACL): no custom Network ACL is created. The default Network ACL is outside the scope of EC2.21

## Deviations from official recommendations ([ADR-0207](../../docs/adr/0207-default-value-policy.md) decision 11)

This use case has no deviation of its own. It inherits the deviation of `modules/vpc` (the delivery role is not given `logs:CreateLogGroup`). The record is held by "Deviations from official recommendations" in [`modules/vpc/README.md`](../../modules/vpc/README.md).

## Versions

- The AWS Provider lower bound is declared by each `versions.tf` as the version derived from the arguments and behavior that the body, internal and reference each use (ADR-0205 decision 7). The version used for tests and the reference lock are held by the canonical in `providers/`
- Terraform is `>= 1.9.0, < 2.0.0`. The lower bound is required because a variable's validation reads another object (the output of `modules/project-token` that the validation of `project` reads) (from 1.9.0)
