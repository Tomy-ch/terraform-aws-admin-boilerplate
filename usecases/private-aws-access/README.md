# private-aws-access

A use case that holds, in the VPC of each environment account (dev, stg, prd), VPC Endpoints to AWS services together with their Security Groups, endpoint policies and alarms. It does not hold the VPC; it receives the outputs of `network-foundation` as inputs ([private-aws-access/ADR-0001](docs/adr/0001-endpoints-in-each-environment-vpc.md)). It is **experimental**; decisions 6 and 7 of the same ADR own the conditions for promotion and removal.

## Problem solved

The VPC of `network-foundation` has no route out of the VPC. A workload in the VPC needs VPC Endpoints to pull images from ECR, write logs to CloudWatch Logs, and read secrets from Secrets Manager. An endpoint without an endpoint policy passes every operation from every principal, so a principal that obtains credentials inside the VPC can write data out to resources in another account. An interface endpoint with private DNS cannot exist twice for the same service in one VPC, so it must have exactly one owner. This use case holds the endpoints as that single owner and limits which consumers may reach them and which operations they pass.

## Execution form and network boundary

- Nothing runs on AWS. Terraform creates the resources
- **Do not add external egress.** It holds no NAT Gateway, Internet Gateway or route. The only things it adds are endpoints to AWS services
- Only 443/tcp from the Security Groups of the consumers passed in `ingress_from` reaches the interface endpoints. A rule opens only to the endpoints of the capabilities that consumer uses ([private-aws-access/ADR-0101](docs/adr/0101-endpoints-derived-from-consumer-capabilities.md) decision 4)
- An endpoint passes only the Actions of a capability, and only for requests from principals of this account to resources of this account ([private-aws-access/ADR-0201](docs/adr/0201-endpoint-policy-boundary.md))
- The S3 gateway endpoint passes only reads of the ECR layer Bucket. A gateway endpoint has no Security Group, so the egress rules of the consumer's Security Group decide which consumers can reach S3

## Public contract

| Input | Type | Meaning |
| --- | --- | --- |
| `project` | `string` | The prefix of resource names. Lowercase letters and digits, 42 characters or fewer. It does not contain a cloud-kind name (`cloud_words` of `modules/project-token`) even as a substring ([ADR-0210](../../docs/adr/0210-project-token-names-role-not-cloud.md)) |
| `env` | `string` | `dev` / `stg` / `prd` |
| `vpc_id` | `string` | The ID of the VPC that holds the endpoints. `vpc_id` of `network-foundation` |
| `subnet_ids` | `list(string)` | The IDs of the subnets that hold the ENIs of the interface endpoints. `private_subnet_ids` of `network-foundation`. 2 to 4 entries, no duplicates |
| `route_table_ids` | `list(string)` | The IDs of the Route Tables that carry the route of the S3 gateway endpoint. Pass `private_route_table_ids` of `network-foundation` without omission. 1 or more entries, no duplicates |
| `ingress_from` | `map(object({ security_group_id = string, uses = set(string) }))` | The consumers that may reach the endpoints. The key is the consumer name (starts with a lowercase letter; lowercase letters, digits and underscores, 32 characters or fewer). `security_group_id` is a separate Security Group per consumer; `uses` is the capabilities that consumer uses (one or more from the vocabulary below). `{}` if there is no consumer |
| `notify_topic_arn` | `string` | The ARN of the SNS Topic that the endpoint alarms notify. A standard Topic in the same account and region as the endpoints (`topic_arn` of `ops-notification`) |

No input has a default value. `uses` must be a value known at plan time. Otherwise the set of endpoints cannot be decided at plan, and plan fails. `security_group_id` may remain unknown until apply.

| Capability (`uses` vocabulary) | Consumer action | Endpoints created |
| --- | --- | --- |
| `image_pull` | Pull images from ECR in the same account | Interface `ecr.api` and `ecr.dkr`, S3 gateway |
| `log_write` | Write logs to streams of its own Log Group | Interface `logs` |
| `secret_read` | Read secrets from Secrets Manager in the same account | Interface `secretsmanager` |

Endpoints are created only for the capabilities some consumer uses. It does not accept service names, enable booleans, CIDRs, endpoint policy statements, organization IDs, a private DNS toggle or tags.

| Output | Type | Used by |
| --- | --- | --- |
| `endpoint_security_group_ids` | `map(string)` | The destination of the egress rules of the consumer's Security Group. The keys are the capabilities some consumer uses |
| `s3_prefix_list_id` | `string` | The destination of the egress rules of the Security Group of a consumer that uses `image_pull`. `null` if no consumer uses `image_pull` |

There is no output for log locations. This use case holds no Log Group. Traffic through the endpoint ENIs is recorded in the VPC Flow Logs of `network-foundation` (its output `flow_logs_log_group_arn`). Of the API calls through the endpoints, management events are recorded in the organization trail (`security-tooling`). Data events (such as S3 object reads) are not recorded, because the organization trail does not record them.

## What it owns

| Component | Contents |
| --- | --- |
| `internal/interface-endpoints` | A Security Group per capability (`<project>-<env>-vpce-<capability>`) and its ingress rules, the interface endpoints and endpoint policies, and a `PacketsDropped` alarm per endpoint (`<project>-<env>-vpce-<service>-packets-dropped`. [private-aws-access/ADR-0202](docs/adr/0202-endpoint-alarm.md)) |
| `internal/gateway-endpoint` | The S3 gateway endpoint and its endpoint policy, and the associations to Route Tables |

## What it does not own yet

These are not out of scope; they are added when a consumer starts. The change that adds one adds the capability to the vocabulary and adds that capability's service and Actions to the ADR and to the Policy declaration.

| Not yet held | Change that adds it |
| --- | --- |
| The Session Manager capability (`ssm`, `ssmmessages`, `ec2messages`) | `operator-access` (#28) |
| The capability to call the EC2 API from inside the VPC (`ec2`) | A use case that places EC2 or EKS in the VPC |
| The capability to use its own Bucket from inside the VPC (a statement in the S3 gateway endpoint policy) | The first use case that uses S3 from inside the VPC |
| A DynamoDB gateway endpoint | The first use case that uses DynamoDB from inside the VPC |
| The capability to read Parameter Store values as secrets, and the capability to call KMS directly from inside the VPC | The first use case that uses it |
| Endpoints for `sts`, `sqs`, `sns`, `events`, `scheduler`, `monitoring`, `xray` | The first use case that calls it from inside the VPC |
| An output of the endpoint IDs | The first use case that adopts a design limiting a consumer resource's policy with `aws:SourceVpce` |
| Endpoints to PrivateLink services offered by another account in the same organization | The owner is not decided. Decide it when the first use case that needs it appears |
| Wiring into env | The change in which the dev, stg and prd workload roots call `network-foundation` and the first consumer |

## supported / unsupported

| Category | Item |
| --- | --- |
| supported | The configuration that places, in the private tier of the `network-foundation` VPC, interface endpoints derived from the capability vocabulary and an S3 gateway endpoint |
| unsupported | Inputs with which env selects the set of endpoints (service names, enable booleans). The set is derived from the capabilities consumers use ([private-aws-access/ADR-0101](docs/adr/0101-endpoints-derived-from-consumer-capabilities.md) decision 1) |
| unsupported | Permitting reach to the endpoints by CIDR or prefix list, and specifying endpoint policy statements or conditions |
| unsupported | Reaching, through the endpoints, resources (ECR, Secrets Manager, Log Group) of another account in the same organization ([private-aws-access/ADR-0201](docs/adr/0201-endpoint-policy-boundary.md) decision 6) |
| unsupported | Interface endpoints for S3 and DynamoDB, and configurations that resolve and use the endpoint names from on-premises or another VPC |
| unsupported | Reaching services in another region through the endpoints. The gateway endpoint reaches only S3 in the same region |
| unsupported | ECR pull through cache. The first pull needs a route out of the VPC |
| unsupported | IPv6 and dualstack endpoints (`network-foundation` is IPv4 only) |
| unsupported | Gateway Load Balancer, Resource and Service Network endpoints |
| unsupported | Endpoints to PrivateLink services outside the account structure (outside the organization) |

## Owners

| Resource | Owner |
| --- | --- |
| Interface and gateway VPC Endpoints to AWS services, their Security Groups and ingress rules, endpoint policies, the gateway endpoint's Route Table associations, the endpoint alarms | This use case |
| VPC, subnets, Route Tables, routes, the default Security Group, VPC Flow Logs | `network-foundation` |
| The consumer's Security Group and its egress rules (443 to the endpoint Security Groups, 443 to the S3 prefix list) | The consumer's module |
| NAT Gateway, Network Firewall and its endpoints, DNS Firewall | `controlled-external-egress` (#27) |
| Endpoints and ENIs that AWS services create themselves (such as GuardDuty Runtime Monitoring) | No use case holds them |
| The Topic the alarms notify | `ops-notification` |

## Dependent use cases and decision Issues

- Dependent use cases: `network-foundation` (`vpc_id`, `private_subnet_ids`, `private_route_table_ids`), `ops-notification` (`topic_arn`). For both, env passes the outputs to the inputs inside the same workload root ([ADR-0604](../../docs/adr/0604-state-split-by-apply-role.md))
- Decisions: #94 (owner of shared foundations), #83 (state split)

## Verification

| Layer | Tool | What it checks |
| --- | --- | --- |
| Unit | `internal/interface-endpoints/tests/`, `internal/gateway-endpoint/tests/`, `tests/composition.tftest.hcl` | Exact match of the set of endpoints, Security Groups and rules derived from consumers and capabilities; exact match of the endpoint policy statements; private DNS; the shape of the alarms; rejection of services that cannot carry an endpoint policy and of a Topic in another account; names |
| Contract | `tests/contract.tftest.hcl`, `tests/validation.tftest.hcl` | Output wiring, types and keys; boundaries of the allowed input values |
| Policy | `conftest/plan/private_aws_access.rego` (input is the plan of `reference/tests/policy-input.tftest.hcl`) | That the endpoints, Security Groups, rules and alarms of the reference configuration match the declaration in both directions; that the conditions of the Allow statements point at the declared account; that no type outside the declaration exists |
| Integration / E2E | Not held ([ADR-0401](../../docs/adr/0401-testing-policy.md)) | "What it does not guarantee" below |

## What it does not guarantee

- No env root calls this use case yet
- The following have no test that checks them on real AWS
  - Creation and destruction, and that no resource remains after destruction
  - Reading back the endpoint state, private DNS and associations, and that the stored endpoint policy matches the declaration
  - That the alarm dimension points at the endpoint ID
  - That plan right after apply shows no diff
  - That associations changed out of band (adding a Security Group, adding and removing subnets and Route Tables) appear in plan and are reverted by apply
- That plan passes while the consumer's Security Group ID remains unknown until apply. No test checks it
- **That the capability operations (pull, writing logs, reading secrets) actually pass under the endpoint policy conditions.** Whether a request for `ecr:GetAuthorizationToken`, which has no resource, satisfies the `aws:ResourceAccount` condition has not been confirmed from AWS documentation. The same applies to reading an encrypted secret passing without a KMS endpoint
- That only the permitted Security Groups reach the endpoints and nothing else does (not confirmed with real traffic)
- That rules added out of band to an endpoint Security Group appear in the diff of the next plan. The Security Group does not hold rules inline, so the Provider does not show added rules as a diff
- That `subnet_ids` are subnets of the same VPC, one per AZ, in the private tier. That `route_table_ids` are all the Route Tables of the private tier. Input validation checks only count and duplicates. If some Route Table is omitted, subnets using it cannot fetch layers
- That stg and prd have endpoints for the same capabilities. The set is derived from the consumers env passes
- Notification of endpoint failures in the form of traffic interruption or denial by endpoint policy or Security Group. The alarm watches only dropped packets
- Whether private DNS collides with the endpoint that GuardDuty Runtime Monitoring creates in the same VPC, and destroying a VPC in which that endpoint exists
- Policy applies only to the reference plan. Whether to apply it to the env plan is decided by the change that wires env
- `terraform test` cannot reference resources of child modules from assertions, so the tests directly under this use case check only the outputs of child modules. The child modules' tests and Policy check the resource contents

## Official implementation reference ([ADR-0206](../../docs/adr/0206-official-implementations-as-reference.md) decisions 7 and 8)

Reference date: 2026-12-08

- The EC2 controls of AWS Security Hub (EC2.10, EC2.55, EC2.56, EC2.57, EC2.58, EC2.60)
- "Control access to VPC endpoints using endpoint policies", "Gateway endpoints for Amazon S3" and "CloudWatch metrics for AWS PrivateLink" in the AWS PrivateLink Guide
- "Amazon ECR interface VPC endpoints" in the Amazon ECR User Guide, "Amazon ECS task execution IAM role" in the Amazon ECS Developer Guide, and `AmazonECSTaskExecutionRolePolicy` in the AWS Managed Policy Reference
- "AWS global condition context keys" in the IAM User Guide
- The AWS Provider v6.73.0 documentation of `aws_vpc_endpoint`, `aws_vpc_endpoint_policy`, the three association types, `aws_vpc_security_group_ingress_rule` and `aws_vpc_endpoint_service`, and `vpc_endpoint.go`, `vpc_endpoint_policy.go` and `vpc_route_table.go` under `internal/service/ec2/`
- `vpc_endpoint_policies/` of aws-samples `data-perimeter-policy-examples` (not used as a sole basis)

The endpoint implementations of Terraform Registry modules published by AWS were not referenced.

Adopted findings:

- Always attach an endpoint policy. The default policy allows everything (PrivateLink Guide)
- Set `Principal` of the gateway endpoint to `"*"` and limit principals with condition keys (PrivateLink Guide)
- Limit both the principal side and the resource side with conditions (data perimeter examples, IAM User Guide)
- Attach the same policy to both ECR endpoints. Enable private DNS on `ecr.dkr` (ECR User Guide)
- Make the S3 gateway endpoint policy a single statement of `s3:GetObject` on the ECR layer Bucket ("Minimum Amazon S3 Bucket Permissions for Amazon ECR" in the ECR User Guide)
- Align the capability Actions with the Actions the Fargate task execution role needs (`AmazonECSTaskExecutionRolePolicy`, ECS Developer Guide)
- Hold S3 as a gateway endpoint (PrivateLink Guide. Reaching it from inside the VPC incurs no additional charge)

Findings not adopted and reasons:

- "The endpoint Security Group allows 443 from the private subnet CIDR" in the ECR and ECS documentation: referencing Security Groups narrows the source to the permitted consumers instead of the whole subnet ([ADR-0301](../../docs/adr/0301-least-privilege-policy.md) decision 14)
- "The S3 gateway endpoint may allow everything" in the ECR documentation: [private-aws-access/ADR-0201](docs/adr/0201-endpoint-policy-boundary.md) option D
- `"*"` in `Action` and organization-level conditions in the data perimeter examples: options A and B of the same
- The statements in the data perimeter examples for AWS service principals (`aws:PrincipalIsAWSService`) and the list of AWS-owned Buckets: no consumer makes the calls that need them from inside the VPC
- `aws_vpc_endpoint_policy` and the three association types: [private-aws-access/ADR-0101](docs/adr/0101-endpoints-derived-from-consumer-capabilities.md) option D, [ADR-0201](docs/adr/0201-endpoint-policy-boundary.md) decision 5
- EC2.10, EC2.57, EC2.58 and EC2.60 of Security Hub: the deviation below

## Deviations from official recommendations ([ADR-0207](../../docs/adr/0207-default-value-policy.md) decision 11)

It does not follow EC2.10, EC2.57, EC2.58 and EC2.60 of AWS Security Hub. In a VPC with no consumer that uses `image_pull`, it does not follow EC2.55 and EC2.56 either. It does not place an endpoint that no consumer calls from inside the VPC merely to satisfy a control. [private-aws-access/ADR-0101](docs/adr/0101-endpoints-derived-from-consumer-capabilities.md) decision 8 owns the record.

The alarm threshold is this repository's judgment, because AWS has no recommended value ([private-aws-access/ADR-0202](docs/adr/0202-endpoint-alarm.md) decision 3).

## Versions

- Each `versions.tf` declares the lower bound of AWS Provider, derived from the arguments and behavior that the root, internal and reference each use (ADR-0205 decision 7). The canonical source under `providers/` owns the version used for tests and the reference lock
- Terraform is `>= 1.9.0, < 2.0.0`. The lower bound is required because variable validation reads other objects (the output of `modules/project-token` read by the `project` validation) (from 1.9.0)
