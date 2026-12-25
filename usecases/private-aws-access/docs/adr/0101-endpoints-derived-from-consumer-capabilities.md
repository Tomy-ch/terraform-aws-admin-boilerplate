# ADR-0101: Derive the endpoint set from the capabilities consumers use

- Status: Accepted
- Date: 2026-12-08
- Scope: private-aws-access
- Related: repository-wide/ADR-0102, repository-wide/ADR-0201, repository-wide/ADR-0204, repository-wide/ADR-0207, repository-wide/ADR-0301, private-aws-access/ADR-0001, private-aws-access/ADR-0201

## Context

An interface endpoint has an ENI per service and per AZ, and is billed by the hour. Which services need endpoints is decided by what the workloads on the VPC do.

The AWS Foundational Security Best Practices of AWS Security Hub have controls that require an interface endpoint to exist per VPC (EC2.10 = EC2, EC2.55 = ECR API, EC2.56 = Docker Registry, EC2.57 = Systems Manager, EC2.58 = Incident Manager Contacts, EC2.60 = Incident Manager). These controls check only whether an endpoint exists. They do not check the endpoint policy, Security Groups or private DNS.

`aws_vpc_endpoint` can write the associations with Security Groups, subnets and Route Tables, and the endpoint policy, either in its own arguments or in separate resources (the three association types and `aws_vpc_endpoint_policy`). The Provider reconciles the whole set of associations written in the endpoint's arguments on every read.

## Decision

1. Do not create an input that selects the endpoint set. Do not receive service names or enablement booleans. The set is derived from the union of the `uses` (the capabilities that consumer uses) of each consumer in the input `ingress_from`. Do not create endpoints or Security Groups for capabilities no consumer uses.
2. Capabilities are a closed vocabulary, each named by the consumer's action. A capability determines the set of interface services it needs and the set of Actions the endpoint policy passes.

    | Capability | Consumer's action | Interface services | Gateway |
    | --- | --- | --- | --- |
    | `image_pull` | Pull images from ECR in the same account | `ecr.api`, `ecr.dkr` | S3 |
    | `log_write` | Write logs to streams of its own Log Group | `logs` | None |
    | `secret_read` | Read Secrets Manager secrets in the same account | `secretsmanager` | None |

    One capability can bundle two or more endpoints. One service can belong to two or more capabilities. In that case, that service's endpoint attaches the Security Groups of all the capabilities it belongs to, and passes the union of their Actions.

3. Place the S3 gateway endpoint only when a consumer uses `image_pull`. ECR delivers image layers from S3.
4. Create one Security Group per capability, and attach it only to that capability's endpoints. The ingress rules are only 443/tcp from the Security Groups of the consumers that list that capability in `uses` (repository-wide/ADR-0301 (least-privilege-policy) decision 14). Hold no CIDR or prefix list rules. Hold no egress rules.
5. Hold `security_group_ids`, `subnet_ids` and `route_table_ids` of `aws_vpc_endpoint` exclusively in the endpoint's arguments. Do not place the three association types (the proviso of repository-wide/ADR-0102 (use-case-centric-scope) decision 18). An association added out of band shows up as a plan diff. Do not create an interval in which the VPC's default Security Group is attached right after creation.
6. Interface endpoints state `private_dns_enabled = true` explicitly. The Provider's default is `false`, and `ecr.dkr` requires private DNS. Do not make it an input.
7. Do not put a service that cannot have an endpoint policy into the vocabulary. Confirm with a plan `precondition` that the endpoint service can have an endpoint policy.
8. Do not follow the following AWS Security Hub controls (repository-wide/ADR-0207 (default-value-policy) decision 11).

    | Item | Content |
    | --- | --- |
    | Recommendation deviated from | EC2.10, EC2.57, EC2.58, EC2.60 (place interface endpoints for EC2, Systems Manager, Incident Manager Contacts and Incident Manager per VPC). In a VPC with no consumer using `image_pull`, EC2.55 and EC2.56 (ECR API and Docker Registry) are not followed either |
    | Reason for the deviation | No consumer calls those services' APIs from inside the VPC. The controls check only whether an endpoint exists, so an endpoint with an endpoint policy that denies everything and a Security Group with no rules also satisfies them. Such an endpoint only adds a path nobody can pass and an ENI, and does not deliver the purpose of the control (private reach to the API) |
    | Use-case constraint | Make the existence of an endpoint coincide with the existence of a consumer that reaches it (decision 1) |
    | Security impact | None. A service with no endpoint cannot be reached unless there is a route out of the VPC. In an environment with Security Hub enabled, findings for these controls can appear per VPC |
    | Availability impact | None |
    | Cost impact | No hourly billing for unused interface endpoints |
    | Alternative | Option C (below) |

## Alternatives considered

### Option A: Make the endpoint set a fixed enumeration inside this use case

It can guarantee that the same endpoints exist in every environment. In exchange, it places endpoints with nobody to reach them in VPCs that have no consumer. A change that adds a consumer changes this use case's vocabulary under either option.

### Option B: Receive a set of service names, or a list of enablement booleans, as input

The meaning of the input values becomes the AWS API representation (repository-wide/ADR-0204 (no-generic-escape-hatch) decision 2). The existence of an endpoint and the existence of a consumer allowed to reach it become separate inputs.

### Option C: Place endpoints only to satisfy the controls, with a policy that denies everything

It satisfies only the wording of the check. It adds unused paths and billing.

### Option D: Write the associations with the three association types

`aws_vpc_endpoint_security_group_association` takes the form of re-attaching after creating with the default Security Group. An association added out of band does not show up as a plan diff.

## What is deliberately given up

- The same endpoint set existing regardless of environment. Differences in the set arise only from differences in the consumers env passes
- Satisfying the Security Hub controls of decision 8

## Guarantee scope

- Unit Tests pin, by exact set match, that the sets of endpoints, Security Groups and rules are as derived from `ingress_from`.
- Policies (`PLAN-PAA-00`, `05`, `06`) reconcile in both directions that, in the reference configuration, the endpoint set, the endpoint-to-Security Group mapping and the rule sources match the declaration.
- A Policy (`PLAN-PAA-04`) and the layer check (`LY307`) confirm that no association types and no egress rules exist under this use case.
- Passing the same consumers to stg and prd is not guaranteed. Changes to the env wiring check it.
- It is not guaranteed that associations changed out of band (adding a Security Group, adding and removing subnets and Route Tables) show up as a plan diff, and that applying that plan restores the declaration. This depends on the Provider's read-back, the mock tests do not check it, and it is not confirmed on real AWS either (repository-wide/ADR-0401 (testing-policy) decision 12).

## Verification

- `internal/interface-endpoints/tests/endpoints.tftest.hcl` and `security_groups.tftest.hcl`, `internal/gateway-endpoint/tests/endpoint.tftest.hcl`, `tests/composition.tftest.hcl`.
- `conftest/plan/private_aws_access.rego`.

## Consequences

- Wiring into an env with no consumer creates nothing.
- `uses` must be a value decided at plan time. The consumers' Security Group IDs may remain undecided until apply.
- A workload that calls the API of a service not in the vocabulary from inside the VPC cannot reach that API until a change adding it to the vocabulary lands.

## Conditions for revisiting

- When a consumer appears that calls a service of the controls in decision 8 from inside the VPC (add a capability to the vocabulary, and remove that row from decision 8).
- When the Security Hub standard adds a control that requires per-VPC endpoints, or changes what such a control checks.
- When a requirement appears to keep endpoints permanently in an env that has no consumer (revisit Option A).
- When the capabilities become mostly restatements of service names (reorganize the vocabulary into units of consumer actions).
