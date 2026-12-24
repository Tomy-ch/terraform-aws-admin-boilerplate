# ADR-0001: Hold VPC Endpoints to AWS services in each environment's VPC, and start as experimental

- Status: Accepted
- Date: 2026-12-08
- Scope: private-aws-access
- Related: repository-wide/ADR-0102, repository-wide/ADR-0204, private-aws-access/ADR-0101, private-aws-access/ADR-0201

## Context

`network-foundation` holds the VPC of each environment's account, and no Route Table has a route out of the VPC. For a workload in the VPC to call an AWS service API (ECR, CloudWatch Logs, Secrets Manager and so on), it needs a VPC Endpoint. A VPC Endpoint belongs to a VPC, and an interface endpoint with private DNS for a given service must have exactly one owner in a VPC.

No consumer (such as a use case that places ECS) uses this use case's outputs yet. The shapes of the input `ingress_from` and the two outputs have not been confirmed by connecting them to a real consumer's module. Traffic from inside the VPC through an endpoint has not been passed even once yet.

## Decision

1. In each environment's account that has a VPC (dev, stg, prd), only this use case holds the interface and gateway VPC Endpoints to AWS services, their Security Groups and ingress rules, the endpoint policies, and the endpoint alarms.
2. Do not hold the VPC, subnets or Route Tables. Receive the outputs of `network-foundation` (`vpc_id`, `private_subnet_ids`, `private_route_table_ids`) as input from env (repository-wide/ADR-0102 (use-case-centric-scope) decision 16). Do not look up the VPC with a data source.
3. A consumer that uses an endpoint does not create the endpoint. The consumer passes its own Security Group ID and the capabilities it uses to `ingress_from`, and uses this use case's outputs (the Security Group ID per capability, and the S3 prefix list ID) as the destinations of its own Security Group's egress rules.
4. The consumer's module holds the consumer's Security Group and its egress rules. This use case does not hold them.
5. Do not attach tags. Do not create a per-module tag input until a common tag input is wired (repository-wide/ADR-0204 (no-generic-escape-hatch) decision 5).
6. Start as experimental (repository-wide/ADR-0102 decision 19). The condition for promotion to stable is meeting all of the following.

    - Creation succeeds in the deployment branch apply of an env that calls this use case, and drift detection after that shows no difference
    - In the plan of an env that calls this use case, a Policy Test (`PLAN-PAA-06`) checks that the ingress rules are only 443/tcp from references to the declared consumers' Security Groups, and that the pairs of protected Security Group and source exactly match the declared set of consumers
    - The first consumer's module can use `ingress_from` and the two outputs without changing their shapes

7. Judge the conditions of decision 6 at the earlier of two points: the change that adds the first consumer use case, and the cut of the v1.0.0 release. If they cannot be met, fix the public contract or delete this use case. If it continues after a fix, append the next judgment point to this decision. Do not continue as experimental without a judgment point. Both promotion and deletion pass human judgment.

## Alternatives considered

### Option A: A consumer use case holds its own endpoints

When two consumers need an endpoint for the same service, the owner is not decided. Only one endpoint with private DNS can be placed in a VPC, so the apply of the consumer that comes later fails.

### Option B: `network-foundation` also holds the endpoints

Which services are reached privately is decided by the workloads on the VPC. If the VPC owner holds the endpoint set and the endpoint policies, the VPC use case changes each time a workload is added.

### Option C: Place a general module `modules/vpc-endpoint`

The endpoint set, the split of Security Groups per capability, and the shape of the endpoint policies are this use case's design, not a mechanism that holds in the same shape in every use case (repository-wide/ADR-0102 decision 15).

### Option D: Start as stable

A contract with no consumer would become subject to the backward-compatibility guarantee.

## What is deliberately given up

- The backward-compatibility guarantee of the contract (while experimental)
- A configuration that shares endpoints across environments (no account for shared infrastructure is placed)

## Guarantee scope

- The layer check confirms that the use case's top level holds no resource and no provider.
- A Policy (`PLAN-PAA-04`) checks in the reference plan that no resource of a type outside the declaration exists under this use case.
- Experimental removes only the backward-compatibility guarantee of the public contract. It does not remove typed inputs, least privilege, Static Analysis, Contract Test, Policy Test or Unit Test (repository-wide/ADR-0102 decisions 20 and 21).
- Not guaranteed: that a capability's operations from an allowed Security Group actually succeed through the endpoint, and that a Security Group that is not allowed actually cannot reach it (reachability in the live environment; repository-wide/ADR-0401 (testing-policy) decisions 5 and 12). `PLAN-PAA-06` checks the shape and pairs of the rules, but none of the plan, the promotion apply or drift checks that the rules work as intended on the AWS side

## Verification

- `tests/contract.tftest.hcl`, `tests/validation.tftest.hcl`, `tests/composition.tftest.hcl`, and the tests of the two modules in `internal/`.
- The first condition of decision 6 is checked by the deployment branch apply and drift detection (repository-wide/ADR-0601 (change-delivery-path) decision 12) after the change that calls this use case from env. The second condition is checked by a Policy Test (`PLAN-PAA-06`) applied to the plan of an env that calls this use case. At present `PLAN-PAA-06` applies only to the reference plan and not to env plans (`scripts/terraform/tf-policy` applies only the `plan.env_` namespace to an env's mock plan). The change that adds the first env calling this use case wires the same check onto that env's mock plan and the consumer declarations. No check covers the third condition yet. It is confirmed by the change that adds the first consumer use case that places a workload in the VPC.

## Consequences

- If this use case's vocabulary lacks a capability that a use case placing a workload in the VPC needs, that use case puts a change adding it to the vocabulary into this use case.
- env passes the outputs of `network-foundation`, the consumers' Security Group IDs, and the ARN of the `ops-notification` Topic to this use case.

## Conditions for revisiting

- When the conditions of decision 6 are met (promote to stable).
- When the conditions cannot be met at the point of decision 7.
- When a common tag input is wired (decision 5).
