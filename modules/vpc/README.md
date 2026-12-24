# vpc

A general module that creates one VPC in a shape that always carries the per-VPC invariants (ADR-0102 decisions 12 and 15). One call creates the VPC, the lockdown of its default Security Group and main Route Table, and per-VPC Flow Logs with their delivery role. It does not have subnets, Route Tables, routes, Internet Gateways or NAT Gateways. Those go in the `internal/` of the usecase that owns the VPC (`network-foundation`).

## What it owns

| resource | Value |
| --- | --- |
| `aws_vpc` | The IPv4 CIDR comes from the input. DNS resolution and hostnames are enabled, it has no IPv6 CIDR, and tenancy is `default`. It has no tags |
| `aws_default_security_group` | Brings this VPC's default Security Group under management and empties its ingress and egress rules (Security Hub EC2.2) |
| `aws_default_route_table` | Brings this VPC's main Route Table under management and empties its routes and route propagation |
| `aws_flow_log` | Per VPC. `traffic_type = "ALL"`, the destination is the input CloudWatch Logs Log Group, the aggregation interval is 600 seconds, and `log_format` is the fixed field set below (Security Hub EC2.6) |
| `aws_iam_role`, `aws_iam_role_policy`, `aws_iam_role_policies_exclusive`, `aws_iam_role_policy_attachments_exclusive` | The Flow Logs delivery role (`<name>-vpc-flow-logs`). It carries only the documents below, and the exclusive resources strip out-of-band policies |

| Input | Meaning |
| --- | --- |
| `name` | The first half of resource names. 1-50 characters of lowercase alphanumerics and `-` (a length at which the delivery role's name fits the IAM limit of 64 characters) |
| `cidr` | The VPC's IPv4 CIDR. From `/16` to `/28`, inside the RFC 1918 ranges, and not overlapping `172.17.0.0/16` (VPC CIDR blocks in the Amazon VPC User Guide). The size is an env value |
| `flow_logs_log_group_arn` | The ARN of the Log Group that is the Flow Logs destination. Pass the `log_group_arn` output of `modules/log-group` as a resource reference. Only one in the same partition, Region and account as the VPC is accepted (it fails at plan) |

| Output | Consumer |
| --- | --- |
| `vpc_id` | Modules that place subnets, Route Tables, Security Groups and VPC Endpoints |
| `vpc_cidr` | Modules that carve subnet CIDRs. CIDR allowances that cannot be written as Security Group references (ADR-0301 decision 14) |

The IDs of the default Security Group and the main Route Table are not output. Neither must be used, and without outputting them there is no path to reference them from outside the module.

`conftest/hcl/layer/decl.json` classifies the default Security Group and the main Route Table as attachments whose parent is `aws_vpc`. The layer check (LY301) prevents placing them in any module other than the one holding `aws_vpc`. `aws_main_route_table_association` has the same classification, so the main Route Table cannot be replaced from outside this module.

The Flow Logs destination takes the output of `modules/log-group` rather than a literal ARN because the resource-reference dependency makes destroy run in the order Flow Logs, then Log Group.

### Delivery role documents

The documents are built with `jsonencode` so that tests can check their contents under mocks.

trust policy:

| Sid | Principal | Action | Condition |
| --- | --- | --- | --- |
| `AllowVpcFlowLogsOfThisAccount` | `vpc-flow-logs.amazonaws.com` | `sts:AssumeRole` | `aws:SourceAccount` is the same account, and `aws:SourceArn` is `vpc-flow-log/*` in the same partition, Region and account |

`aws:SourceArn` is not narrowed to the flow log ID because the ID is decided after the role, and the role and the flow log would form a cycle (ADR-0301 decision 11). IAM role for publishing flow logs in the Amazon VPC User Guide permits `*` when the ID is unknown. As a result, other flow logs in the same account and Region can also assume this role, and what they can write to is limited to the input Log Group.

permission policy:

| Sid | Action | Resource |
| --- | --- | --- |
| `WriteLogEvents` | `logs:CreateLogStream`, `logs:PutLogEvents` | `log-stream:*` of the input Log Group |
| `DescribeLogStreams` | `logs:DescribeLogStreams` | The input Log Group |
| `DescribeLogGroups` | `logs:DescribeLogGroups` | `*` (it has no resource-level permissions. Service Authorization Reference) |

It does not have `logs:CreateLogGroup`. Terraform creates the Log Group first, and no path is left for the service to implicitly create a Log Group without retention or a key ("What it does not have" of `modules/log-group`). This is a deviation from the example in the AWS documentation, and its record is held by "Deviations from official recommendations".

### `log_format`

A fixed field set: the 14 fields of the AWS default (v2) plus the following. The order follows the table in Flow log records of the Amazon VPC User Guide. No official recommendation defines a field set, so this falls under priority 6 (own judgment) of ADR-0207 decision 3. The record of reasons required by decision 4 is held by the design record of the first usecase that calls this module.

| Field | Purpose |
| --- | --- |
| `vpc-id`, `subnet-id`, `instance-id`, `type` | Where the recorded traffic is |
| `tcp-flags` | Distinguishing connection attempts (SYN) from late packets after a connection closed |
| `pkt-srcaddr`, `pkt-dstaddr` | The original source and destination of traffic that crossed an intermediate ENI such as a NAT Gateway |
| `region`, `az-id` | Where the record is |
| `pkt-src-aws-service`, `pkt-dst-aws-service`, `flow-direction`, `traffic-path` | Traffic with AWS services, and the direction and path of traffic |
| `reject-reason` | The reason for a rejection (distinguishing rejections by VPC Block Public Access) |
| `interface-type` | Distinguishing ENIs such as NAT Gateways and VPC Endpoints |

The ECS fields (v7) are not included because they require `ecs:ListClusters` on the principal that creates the Flow Logs. The tag fields (v11) are not included because they create a service-linked role and an EventBridge managed rule in the account. Log volume is about twice the v2 default. Flow Logs settings cannot be changed after creation, so changing the field set replaces the Flow Logs.

## What it does not own

| Not included | Where it goes |
| --- | --- |
| Subnets, Route Tables, routes, Route Table associations | The `internal/` of the usecase that owns the VPC. The set of tiers and whether there is external egress vary by environment, and would become a switch that changes the presence of resources by input (ADR-0102 decision 15). Routes go in the same module as the Route Table (decision 18 of the same) |
| Internet Gateway, NAT Gateway, Elastic IP | Same as above. The default has no external egress, and each usecase has only the range it needs (ADR-0301 decision 16) |
| `aws_main_route_table_association` | The main Route Table is not replaced. The Provider forbids using it together with `aws_default_route_table`. Subnets are explicitly associated with custom Route Tables |
| Network ACL (including management of the default NACL) | Managing the default NACL with no rules stops all traffic, and writing rules makes it the same as the AWS default. NACLs for tiers that need subnet-layer blocking go in the `internal/` of the usecase that owns the VPC |
| IPv6 (`aws_vpc_ipv6_cidr_block_association`, `aws_egress_only_internet_gateway`, and so on) | Out of responsibility (ADR-0102 decisions 5 and 7). IPv6 addresses are public by default, and a check extending the egress invariant to IPv6 would be needed |
| CIDR allocation from IPAM | The input would become an AWS representation. Revisit when starting a usecase that needs it |
| Additional IPv4 CIDRs | Same as above |
| DNS Firewall, Resolver query logs, VPC Block Public Access exclusions | Associations whose parent is the VPC, with no owner decided |
| `aws_security_group` and rules | An input of the protected side's module (ADR-0102 decision 18) |
| VPC Endpoint | `private-aws-access` |
| Log Group and key | The calling usecase creates them with `modules/kms` and `modules/log-group` and passes the ARN. The calling usecase decides the unit of the key |
| Destinations in another account (`deliver_cross_account_role`) and S3 or Firehose destinations | Other accounts are out of responsibility (ADR-0301 decision 18). The destination is limited to CloudWatch Logs |
| tag | Attached only through the common single input (ADR-0204 decision 5). This module does not have that input |

## What it does not guarantee

- Values derived from inputs and fixed values (the VPC attributes, the emptiness of the default Security Group and the main Route Table, the Flow Logs attributes, the delivery role documents, validations and preconditions) are checked by `tests/` with mock plan and apply. They belong to Unit Test (ADR-0501 decision 9). The emptiness of rules and routes is checked at plan, so removing the empty list from the declaration makes the value unknown and fails the test
- Not having IPv6, Internet Gateway or NAT Gateway resources rests only on their absence from the declaration. No check stops them. The layer check stops unclassified types (LY303), but once a type is classified it does not stop its addition to this module
- Only `tests/` checks that the default Security Group has no rules. For a mutation that added egress to `0.0.0.0/0` on the default Security Group, Checkov and Trivy reported no findings. KICS 9a4ef195 flags declaring rules but is suppressed. For Flow Logs presence, a mutation that removed `aws_flow_log` was confirmed to fail Checkov CKV2_AWS_11 and Trivy AWS-0178. Neither has a Policy check, and those are added in the same change as the first reference root that includes this module
- No Policy check covers the Condition of the delivery role's trust policy. Same as above
- No test confirms that delivery works without `logs:CreateLogGroup` and with `DescribeLogStreams` whose Resource is narrowed to the Log Group. This is confirmed after the first consumer's apply by Flow Logs records arriving at the Log Group
- `depends_on` holds the order of creating Flow Logs after the delivery policy and deleting them first. Mock plan and apply do not show order, so no test checks it
- That the next plan shows a diff when rules are added to the default Security Group out of band or routes are added to the main Route Table. This is derived from the Provider source (empty lists in attribute-as-blocks) and has not been confirmed against real AWS
- That VPC destroy does not get stuck on a VPC Endpoint created by GuardDuty (the Provider's `aws_vpc` documentation lists cases where deletion requires arbitrary permissions)
- Passing a resource reference to `flow_logs_log_group_arn` is checked by the calling usecase's tests
- Of the four Security tools, four KICS findings (default Security Group rules, Network Firewall, IAM Access Analyzer, tags) are suppressed. The reasons and withdrawal conditions are held at the top of each file

## Versions

- `versions.tf` declares the AWS Provider lower bound derived from the arguments and behavior this module uses (ADR-0205 decision 7). Every argument and behavior used exists since the first 6.x release. The default Security Group's `ingress` and `egress` and the main Route Table's `route` are attribute-as-blocks: omitting them ignores existing rules and routes, and an empty list deletes them all (the documentation and source among the primary sources below). The canonical in `providers/` holds the version used for tests
- Terraform is `>= 1.7.0, < 2.0.0`. The lower bound is the requirement of `mock_provider`, which the tests use

## Official implementation reference (ADR-0206 decisions 7 and 8)

Reference date: 2026-11-19

- Read `main.tf`, `variables.tf` and `modules/flow_logs/main.tf` of `aws-ia/vpc/aws` v4.9.0 (latest on the Terraform Registry), published by AWS
- Primary sources referenced: the documentation of `aws_vpc`, `aws_default_security_group`, `aws_default_route_table`, `aws_flow_log`, `aws_iam_role_policies_exclusive` and `aws_iam_role_policy_attachments_exclusive` in AWS Provider v6.73.0; VPC CIDR blocks, Default security groups, Subnet route tables, IAM role for publishing flow logs, Flow log records and Flow logs limitations in the Amazon VPC User Guide; Amazon CloudWatch Logs in the Service Authorization Reference; EC2.2, EC2.6, EC2.15 and EC2.172 in AWS Security Hub; SEC05-BP01 in AWS Well-Architected

Adopted findings:

- Enable DNS resolution and hostnames (`aws-ia/vpc`. A prerequisite for private DNS of interface VPC Endpoints)
- Set the Flow Logs `traffic_type` to `ALL` (the `aws-ia/vpc` default. It includes the REJECT required by EC2.6 and also serves after-the-fact investigation of allowed traffic)
- Set the aggregation interval to 600 seconds, the AWS and Provider default
- Put `aws:SourceAccount` and `aws:SourceArn` in the delivery role's trust policy (IAM role for publishing flow logs)
- Empty the default Security Group's rules (EC2.2). Leave the main Route Table without routes, and explicitly associate subnets with custom Route Tables (Subnet route tables)

Findings not adopted and reasons:

- Flow Logs disabled by default in `aws-ia/vpc`: it violates EC2.6
- The `aws-ia/vpc` delivery role's trust policy without a Condition, and permissions with Resource `*`: they violate least privilege (ADR-0301 decisions 8, 9 and 11)
- `aws-ia/vpc` not managing the default Security Group and the main Route Table: EC2.2 and Subnet route tables above
- Automatic public IP assignment on public subnets in `aws-ia/vpc`: EC2.15. This module does not have subnets
- The `aws-ia/vpc` structure that switches tiers, NAT, IPv6, Transit Gateway and so on by input: ADR-0102 decision 15, ADR-0101 decision 9
- VPC Block Public Access (EC2.172): an account- and Region-level setting whose parent is not the VPC. Outside the scope of this module

## Deviations from official recommendations (ADR-0207 decision 11)

Every use case that uses this module inherits the following deviation.

| Target | Reason | Origin | Impact (security / availability / cost) | Alternative | Review condition |
| --- | --- | --- | --- | --- | --- |
| The delivery role is not given `logs:CreateLogGroup`. IAM role for publishing flow logs in the Amazon VPC User Guide lists five Actions, including this one, as the permissions the role must have at least | No path is left for the service to create a Log Group without retention or a key when the Log Group disappears (ADR-0301 decisions 2 and 9, "What it does not have" of `modules/log-group`) | An invariant of this module, not a use case constraint | For security, it blocks implicit creation of a Log Group without the retention and encryption invariants. For availability, if delivery requires `logs:CreateLogGroup`, Flow Logs do not arrive ("What it does not guarantee"). Cost does not change | Have all five Actions and narrow the Resource of `logs:CreateLogGroup` to the input Log Group | When Flow Logs records do not arrive at the Log Group after the first consumer's apply |
