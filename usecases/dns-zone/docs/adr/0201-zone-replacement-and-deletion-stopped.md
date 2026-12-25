# ADR-0201: Stop zone replacement and deletion, and fix force_destroy and accelerated recovery to false

- Status: Accepted
- Date: 2026-11-20
- Scope: dns-zone
- Related: repository-wide/ADR-0207, repository-wide/ADR-0402, dns-zone/ADR-0101, dns-zone/ADR-0302

## Context

If the zone is destroyed or recreated, the parent's delegation NS is left dangling or disagrees with the recreated zone's name servers (dangling delegation). Route 53 protects only one scenario: creating a zone with the same name after a zone is deleted (Route 53 Developer Guide "Protecting against dangling delegation records"). The Provider's `force_destroy` deletes records, including those outside Terraform's management. A zone with accelerated recovery enabled cannot be deleted until it is disabled, and enabling it takes time (same, "Accelerated recovery").

## Decision

1. Fix the zone's `force_destroy` to `false`, and do not make it an input. In the plan JSON, distinguish an explicit `false` from an unwritten value (`null`), and PLAN-DNS-01 checks the explicit value (repository-wide/ADR-0207 (default-value-policy) decisions 5 and 6).
2. Put the zone, the KSK and the DNSSEC signing into the protection types of `plan.stateful_protection`. Replacement, deletion and removal from management fail in the plan unless the root has an allow declaration (address and reason). A deletion that breaks the DNSSEC disabling order (remove the DS first) also stops (dns-zone/ADR-0302).
3. When a replacement is let through with an allow declaration, write the re-copy of the parent's delegation in the same change as the reason (dns-zone/ADR-0101).
4. Fix accelerated recovery to `false`. It is an availability requirement, not a Security Hub control (repository-wide/ADR-0207 decision 8).

## Alternatives considered

### Option A: Make `force_destroy` an input

If it is switched by input for destroy, it can be set to true in prd too. A zone that holds only NS and SOA can be destroyed while the value stays false.

### Option B: Put replacement detection in a Policy dedicated to dns-zone

`plan.stateful_protection` holds the rules that stop replacement, deletion and removal from management, and the shape of the allow declaration. Do not hold the same rule twice.

### Option C: Allow enabling accelerated recovery by input

There is no requirement, and the interaction between the time enabling takes and the Provider's timeout cannot be confirmed.

## What is deliberately given up

- Deleting, through this use case's destroy, a zone in which records of other use cases remain (it stops with `HostedZoneNotEmpty`).
- Changing the zone during a us-east-1 outage.

## Guarantee scope

- `conftest/plan/stateful_protection_test.rego` checks that replacement and deletion of the zone, the KSK and the DNSSEC signing stop.
- `internal/zone/tests/` and PLAN-DNS-01 check the values of `force_destroy` and accelerated recovery.
- The Policy applies up to the reference plan, and its application to the env plan is decided by the wiring into env (#814).

## Verification

- `conftest/plan/stateful_protection.rego` and `dns_zone.rego`, and the tests of each
- `internal/zone/tests/attributes.tftest.hcl`

## Consequences

- A change of the zone name (a change of `apex_domain` or `env`) requires an allow declaration.

## Conditions for revisiting

- When the availability of changes to the prd zone becomes a requirement (add accelerated recovery as a typed bool).
