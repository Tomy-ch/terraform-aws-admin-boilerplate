# ADR-0102: Only this use case holds the Route Table routes, inline and exclusively

- Status: Accepted
- Date: 2026-11-19
- Scope: network-foundation
- Related: repository-wide/ADR-0102, repository-wide/ADR-0201, repository-wide/ADR-0204, repository-wide/ADR-0301, repository-wide/ADR-0402, network-foundation/ADR-0101

## Context

`aws_route` and `aws_route_table_association` are attachments placed in the same module as the parent Route Table (`conftest/hcl/layer/decl.json`, LY301). The external egress devices (NAT Gateway, Network Firewall) are held by `controlled-external-egress` (#27), but only the owner of the Route Table can write routes. Only one Internet Gateway attaches to a VPC, and both external egress and the public entry (`public-api-alb`) use it. The Provider's `aws_route_table` ignores existing routes when the inline `route` is omitted, and manages routes exclusively when an empty list is written. Routes of gateway-type VPC Endpoints are excluded from the read (`internal/service/ec2/vpc_route_table.go` of AWS Provider v6.73.0).

## Decision

1. Subnets, Route Tables, routes, Route Table associations and the Internet Gateway are held by this use case. The NAT Gateway, EIPs and Network Firewall are held by `controlled-external-egress`.
2. Route Table routes are held in the inline `route`, and by default, with no external egress, it is an empty list. Route propagation (`propagating_vgws`) is also an empty list. Do not use `aws_route`. Routes added out of band appear as a diff in the next plan.
3. External egress routes are written by this use case into its own Route Tables, receiving the identifiers of the `controlled-external-egress` devices as inputs. Enabling is not made a bool input. The name and shape of the input are decided in the design of `controlled-external-egress`. This ADR does not decide the shape.
4. Associations of gateway-type VPC Endpoints are placed by the endpoint's owner (`private-aws-access`), receiving the `private_route_table_ids` output. They do not conflict with the inline `route = []` (Context).
5. That the routes and route propagation of the Route Tables (the subnets' Route Tables and the main Route Table) are empty, and that no resource outside the declared types (`allowed_types` of `conftest/plan/decl.json`) exists under this use case's module, are fixed by Policy (PLAN-NET-04 of `plan.network_foundation`) (repository-wide/ADR-0402 (policy-test-scope-and-verification) decision 4). The types that create routes are not listed in a prohibition list. The allowed types are listed instead, so Internet Gateways, NAT Gateways, VPN Gateways, Transit Gateway attachments, VPC Endpoints and peering fail without the type names being known.

## Alternatives considered

### Option A: `controlled-external-egress` holds the egress subnets, Route Tables and Internet Gateway

The constraint of one Internet Gateway per VPC makes it incompatible with the public entry. The CIDRs of the egress subnets are decided outside this use case's allocation, and overlaps are not known until apply.

### Option B: This use case also holds the NAT Gateway and EIPs, and `controlled-external-egress` is narrowed to the Network Firewall

The NAT Gateway is a device only for external egress, and there is no reason to place it in the owner of environments with no external egress.

### Option C: Create the external egress input and the egress tier in this use case first

The shape of the routes (whether the Network Firewall sits between the Internet Gateway and the NAT Gateway, or between the NAT Gateway and the workload) depends on the design of `controlled-external-egress`. Do not create an input while the judgment is pending (repository-wide/ADR-0204 (no-generic-escape-hatch) decision 4).

### Option D: Use `aws_route`, and do not write the inline `route`

Routes added out of band do not appear in plan.

## What is deliberately given up

- A configuration in which other use cases write routes directly into the Route Tables
- Blocking exfiltration through DNS (Route 53 Resolver DNS Firewall and query logging). Only the guarantee at the routing layer is held. DNS is handled in the design of `controlled-external-egress` (#27)

## Guarantee scope

- The absence of routes to the outside and the emptiness of the Route Table routes are seen by Policy (PLAN-NET-04) with the reference plan as input, and by `internal/subnet-tiers/tests/routing.tftest.hcl`.
- That routes added out of band actually appear as a plan diff is derived from the Provider's source, and has not been confirmed on real AWS.

## Verification

- `conftest/plan/network_foundation_test.rego` fixes the violations and non-violations of PLAN-NET-04.

## Consequences

- A change that enables `controlled-external-egress` comes with adding inputs, routes and the Internet Gateway to this use case, and revises `allowed_types` and PLAN-NET-04 to "the private Route Tables hold routes to the devices only when external egress is enabled".

## Conditions for revisiting

- When the design of `controlled-external-egress` finds a reason why this use case cannot be the owner of the routes.
- When the kinds of routes that the Provider excludes from reading the inline `route` change.
