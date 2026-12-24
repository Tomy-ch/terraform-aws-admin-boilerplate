# ADR-0201: Let the endpoint policy pass only the capabilities' Actions, limited to this account's principals and resources

- Status: Accepted
- Date: 2026-12-08
- Scope: private-aws-access
- Related: repository-wide/ADR-0301, repository-wide/ADR-0402, private-aws-access/ADR-0101

## Context

A VPC Endpoint's endpoint policy grants no permissions. It sets the upper bound of which requests passing through that endpoint are let through. An endpoint with no endpoint policy, and an endpoint of a service that cannot have an endpoint policy, pass every operation for every principal. A principal that obtains credentials inside the VPC can export data through that endpoint to another account's resources.

A gateway endpoint's policy accepts only `"*"` as `Principal`. `{"AWS": "<account ID>"}` refers only to that account's root user. Condition keys are used to limit principals.

ECR delivers image layers from an S3 Bucket in an AWS-owned account (`prod-<region>-starport-layer-bucket`). This Bucket is not a resource of this account.

`aws_vpc_endpoint_policy` reverts the endpoint policy to the default allow-all on destroy and with an empty policy.

## Decision

1. Attach an endpoint policy to every endpoint. Do not receive policy statements or conditions as input.
2. An interface endpoint's policy enumerates and passes only the Actions of the capabilities (private-aws-access/ADR-0101 decision 2) the service belongs to. Do not use Action wildcards (repository-wide/ADR-0301 (least-privilege-policy) decision 8 is applied to endpoint policies too).

    | Capability | Service | Actions passed |
    | --- | --- | --- |
    | `image_pull` | `ecr.api`, `ecr.dkr` | `ecr:GetAuthorizationToken`, `ecr:BatchCheckLayerAvailability`, `ecr:GetDownloadUrlForLayer`, `ecr:BatchGetImage` |
    | `log_write` | `logs` | `logs:CreateLogStream`, `logs:PutLogEvents` |
    | `secret_read` | `secretsmanager` | `secretsmanager:GetSecretValue` |

    Attach the same policy to the two ECR endpoints.

3. Every statement sets `Principal` to `"*"`, and limits principals and resources with condition keys. An Allow statement limits both `aws:PrincipalAccount` and `aws:ResourceAccount` to this account's ID with `StringEquals`. Do not use a condition on only one of them, `...IfExists`, `StringLike`, `NotAction`, `NotResource` or `NotPrincipal`.
4. The S3 gateway endpoint's policy passes only `s3:GetObject` on objects in the ECR layer Bucket, without conditions. The Bucket is in an AWS-owned account, so the conditions of decision 3 are not attached. Requests to other Buckets are not passed.
5. Write the endpoint policy in the `policy` of `aws_vpc_endpoint`, and do not place `aws_vpc_endpoint_policy`. The policy is attached in the same request that creates the endpoint, and destroying a policy resource does not revert it to allow-all.
6. The unit of the boundary is the account. Do not receive the organization ID as input. Resources of other accounts in the organization cannot be reached through the endpoint (repository-wide/ADR-0301 decision 18).
7. A statement without the resource-side condition (`aws:ResourceAccount`) is written only for Actions for which dropping it has been confirmed in the live environment, and only after adding that Action to the Policy's declaration (`principal_only_actions`). Do not add an Action merely because a request was denied. When no statement uses a declared Action any more, remove it from the declaration.

## Alternatives considered

### Option A: Set `Action` to `"*"`, and limit only with the principal and resource conditions

This is the shape of AWS's data perimeter examples. The Action set does not need maintenance. In exchange, a principal inside the VPC can pass any operation of that service through the endpoint within this account. The operations the endpoint passes cannot be limited to what the capabilities need.

### Option B: Make the boundary the organization

Reads and writes to resources of other accounts in the organization pass by default.

### Option C: Write role ARNs in `Principal`

This cannot be written for the gateway type. For the interface type too, the endpoint policy would change each time a consumer role is added, and consumer role names would become this use case's input.

### Option D: Make the S3 gateway endpoint allow-all

This is the shape the ECR documentation shows as a setup procedure. A principal inside the VPC can export to a Bucket in any account.

## What is deliberately given up

- Using this account's own Buckets from inside the VPC. When a consumer that uses them appears, add a capability to the vocabulary
- Reach through the endpoint to ECR, Secrets Manager and Log Groups of other accounts in the organization
- Calling Actions not in the vocabulary through the endpoint (`logs:CreateLogGroup`, `secretsmanager:DescribeSecret` and so on)

## Guarantee scope

- Unit Tests pin the set of statements per endpoint by exact match.
- Policies (`PLAN-PAA-01`, `02`, `03`, `07`) check that, in the reference configuration, every Allow statement has the shape of decision 3 or decision 4, that `Principal` is `"*"`, and that the set of Actions the endpoint passes matches the declaration. Condition values are compared with the declared account ID. `PLAN-IAM-01` checks Action wildcards. `PLAN-PAA-00` checks that no Action that no statement uses remains in `principal_only_actions`.
- It is not guaranteed that the policy stored on a created endpoint is exactly one statement that follows decisions 2-4. What the Unit Tests and the Policies check is the statements Terraform passes, and the statements AWS stored are not confirmed (repository-wide/ADR-0401 (testing-policy) decision 12).
- **It is not guaranteed that a capability's operations actually pass under the conditions of decision 3.** In particular, whether a request for `ecr:GetAuthorizationToken`, which has no resource, satisfies the `aws:ResourceAccount` condition has not been confirmed from the AWS documentation. None of the plan, the promotion apply or drift checks that this condition works as intended on the AWS side (repository-wide/ADR-0401 (testing-policy) decisions 5 and 12).
- It is not guaranteed that reading an encrypted secret succeeds without a KMS endpoint. None of the plan, the promotion apply or drift checks it (repository-wide/ADR-0401 decisions 5 and 12).

## Verification

- `internal/interface-endpoints/tests/policy.tftest.hcl`, `internal/gateway-endpoint/tests/policy.tftest.hcl`.
- `conftest/plan/private_aws_access.rego` and `conftest/plan/iam_action_wildcard.rego`.
- The success of allowed operations and the denial of operations outside the vocabulary, from a client inside the VPC, are not confirmed (the fourth and fifth items of the guarantee scope).

## Consequences

- If an Action a consumer role holds in its identity-based policy is outside the vocabulary, requests through the endpoint are denied. A change adding it to the vocabulary is needed.
- A change to an endpoint policy takes a few minutes to take effect.

## Conditions for revisiting

- When a confirmation from a client inside the VPC shows that the conditions of decision 3 deny a capability's operations (fix the declaration and the statements following decision 7).
- When a requirement appears to reach resources of other accounts in the organization from inside the VPC (decision 6).
- When AWS changes a service that cannot have an endpoint policy into a service of the vocabulary.
