# ADR-0208: Place resources that can only live in us-east-1 with the resource's region argument

- Status: Accepted
- Date: 2026-11-20
- Scope: repository-wide
- Related: ADR-0001, ADR-0102, ADR-0204, ADR-0205, ADR-0501

## Context

Some AWS services keep resources or metrics only in us-east-1. These include the query log of a Route 53 public Hosted Zone, the DNSSEC keys and the DNSSEC metrics, and the CloudFront metrics and the ACM certificates attached to CloudFront. The alarms on those metrics and the Topics they notify are also placed in the same region as the alarm. AWS documentation does not state that a CloudWatch alarm can take an SNS Topic in another region as its action.

An env root passes the provider in a single region. When a use case or module requires a us-east-1 provider through `configuration_aliases`, `terraform validate` in that directory fails because the provider is not passed. The destinations the CI runner may reach are derived by `make egress-check` from the `region` of the blocks it traces from the root, and it fails any `region` that is not a region-shaped literal. Only `region = each.key` is read as the set of the block's `for_each` that the check can resolve in a closed form (a `local` that reaches a literal, the caller's `var`, or a module's `output`; the list of forms is the `egress/` row of `scripts/README.md`), and it means each of those regions. A scalar `region` is limited to a literal, per decision 1. AWS Provider v6 has a `region` argument on many resources, and the region appears as a value in the plan JSON. Not adding a `region` input to general modules applies to every use case that places resources in us-east-1, so this is placed repository-wide (ADR-0001 decision 20).

## Decision

1. Resources that can only live in us-east-1, and the notification targets of the alarms on those resources' metrics, are placed by writing `region = "us-east-1"` as a literal on the use case's resource. It does not go through a variable, a local or `configuration_aliases`.
2. Do not add a `region` input to general modules (`modules/`). A use case that needs a resource placed in us-east-1 to hold the same values as a general module holds that resource in its own `internal/`. This duplication is the duplication of ADR-0205 decision 11, and the Policy Test applies to those resources the same checks it applies to the general module. No check compares their values with the general module's values themselves.
3. us-east-1 is not an input the use case receives from its users. Making the region an input makes the meaning of the received value depend on the AWS representation (ADR-0204 decision 2).
4. A use case that places resources in us-east-1 enumerates the permissions of the CI role for two regions: the provider's region and us-east-1. Permissions for resources placed in the set of ADR-0209 follow decision 4 of the same ADR. For the runner's egress destinations, it declares what `make egress-check` derives from the `region` literal and from the `for_each` set (decision 5 of the same ADR).
5. us-east-1 is a region of the aws partition. In partitions other than aws, do not add us-east-1 to the permissions of the CI role.

## Alternatives considered

### Option A: Receive a us-east-1 provider through `configuration_aliases`

The required gate `terraform validate` fails in the use case directory. The resource's region cannot be read as a value from the plan JSON, so the Policy Test cannot check that it is us-east-1.

### Option B: Add an optional `region` input to general modules

The invariant stays in one place, but `region = var.region` is not a literal, so `make egress-check` fails in every root that calls the module. This becomes possible if the egress check learns to resolve module variables from the caller's values.

### Option C: Place the alarm in the provider's region and notify a Topic in the provider's region

A metric emitted only in us-east-1 is not visible to an alarm in any other region.

## What is deliberately given up

- Resources placed in us-east-1 following changes to the general module automatically. A missed follow-up is detected only within the range that the same Policy Test as the general module fails.

## Guarantee scope

- That the CI role's permissions extend to the provider's region and us-east-1, and do not extend to us-east-1 in partitions other than aws, is checked by the Unit Test of the use case that holds the CI role.
- The region of the resources and the shape of the documents of a use case that places resources in us-east-1 are checked by that use case's Unit Test and Policy Test. That the attribute values match the general module is kept by both Unit Tests pinning the same values. If one side's value changes and the other side is not changed with it, no check fails.
- That the real AWS accepts the `region` argument is first seen by the apply on promotion to a deployment branch of a use case that places resources in us-east-1 (ADR-0401 decision 5). The mock Unit Test checks only the argument's value.

## Verification

- The Unit Test of the use case that holds the CI role, the `internal/*/tests/` and the `conftest/plan/` Policy of a use case that places resources in us-east-1, and `make egress-check`

## Consequences

- A use case that places resources in us-east-1 copies the general module's values into `internal/`.
- The permissions of the CI apply and plan roles include us-east-1. Permissions for resources placed in the set of ADR-0209 extend to that set. The runner's egress destinations for us-east-1 are held only by jobs that run a root placing resources in us-east-1 (`make egress-check` requires, per root, only the destinations of the regions it places resources in).

## Conditions for revisiting

- When `terraform validate` can validate a directory that has `configuration_aliases` on its own.
- When the egress check resolves module variables passed to a scalar `region` from the caller's values (it resolves the `for_each` set, but does not resolve a scalar `region`, to uphold decision 1).
- When AWS documents that a CloudWatch alarm can take a Topic in another region as its action.
