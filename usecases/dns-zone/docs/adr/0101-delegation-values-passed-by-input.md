# ADR-0101: Receive the delegation NS and DS values as input, and let only the prd apply write them

- Status: Accepted
- Date: 2026-11-20
- Scope: dns-zone
- Related: repository-wide/ADR-0102, repository-wide/ADR-0204, repository-wide/ADR-0207, repository-wide/ADR-0301, dns-zone/ADR-0001, dns-zone/ADR-0201, dns-zone/ADR-0302

## Context

The dev and stg zones are in other accounts, and their name servers and DS are decided after the zone is created. The delegation NS and DS in the prd zone must be copies of those values. If the parent's NS disagrees with the child zone, or points to a name that has no child zone, the result is a dangling delegation (Route 53 Developer Guide "Protecting against dangling delegation records"). Reading another account's state, or holding providers for two accounts in one root, would pass the values automatically, but then one apply writes to two accounts (repository-wide/ADR-0301 (least-privilege-policy) decision 18).

## Decision

1. The input `delegations` takes `dev` or `stg` as each key, and as each value `name_servers` (four Route 53 name servers) and an optional `ds_record` (`<key tag> 13 2 <digest>`). If a zone other than prd receives a non-empty value, the plan fails.
2. A human copies the values, the outputs `name_servers` and `ds_record` of the apply in the child zone's account, into the values of the prd env. docs/setup/dns-zone.md holds the procedure.
3. The order is the child zone's apply, then copying the outputs, then the prd apply. Do not write the NS to the parent before the child zone is created. Add the DS after the child zone's signing becomes active.
4. The TTL of the delegation NS is 3600 seconds, and the TTL of the DS is 300 seconds. The DS stops name resolution on a mismatch, so it starts short (Route 53 Developer Guide "Enabling DNSSEC signing"). The NS uses the lower bound of the range Route 53 recommends (same, "Best practices for Amazon Route 53 DNS"). The choice of values is this repository's own judgment (priority 6 in repository-wide/ADR-0207 (default-value-policy) decision 3), and this ADR is the record of the reason.
5. State `allow_overwrite = false` explicitly, and do not silently take over an existing record.

## Alternatives considered

### Option A: Read another account's state, or read the child account with a provider alias

One root holds permissions that reach two accounts (repository-wide/ADR-0301 decision 18).

### Option B: Fix the name servers with a reusable delegation set

The name servers do not change even if the zone is recreated, and no re-copy is needed. The core of AWS's recommendation is to match the parent's NS to the zone's name servers, and stopping replacement itself opens no dangling window (dns-zone/ADR-0201). A dangling state also arises while the delegation set has no zone.

### Option C: Receive the name servers and DS as arbitrary records in the AWS representation

The record input becomes a pass-through of the Provider representation (repository-wide/ADR-0204 (no-generic-escape-hatch) decision 2).

## What is deliberately given up

- The parent's delegation automatically following a change in the child zone's name servers.
- Grandchild delegations, and delegations from zones other than the apex.

## Guarantee scope

- `tests/validation.tftest.hcl` checks the shape of the input (the key, the form and number of name servers, the DS algorithm and digest type).
- `internal/zone/tests/` checks the name, type, TTL and value of the delegation NS and DS, and `tests/composition.tftest.hcl` checks that environments other than prd cannot hold a delegation. PLAN-DNS-00 and 05 check that this use case holds no record other than NS and DS, and the count of delegation records in the reference.
- That the copied values match the child zone's actual values is not checked (they are another account's values and do not appear in the plan).

## Verification

- `tests/validation.tftest.hcl`, `internal/zone/tests/attributes.tftest.hcl` and `validation.tftest.hcl`, `conftest/plan/dns_zone.rego`

## Consequences

- When a replacement of a child zone is let through with an allow declaration, remove that child from the prd `delegations` and apply before the replacement is applied, and re-copy the outputs after the new zone is applied (docs/setup/dns-zone.md).

## Conditions for revisiting

- When a repository-wide mechanism is adopted that safely passes the child zone's values across accounts (such as sharing an organization parameter).
- When letting replacements through with an allow declaration becomes frequent (Option B).
