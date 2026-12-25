# ADR-0001: Place one public zone in each environment's account, with prd as the apex

- Status: Accepted
- Date: 2026-11-20
- Scope: dns-zone
- Related: repository-wide/ADR-0102, repository-wide/ADR-0301, repository-wide/ADR-0401, repository-wide/ADR-0604, dns-zone/ADR-0101

## Context

Each account has its own state and apply path, and use cases are called per environment from that account's root (repository-wide/ADR-0604 (state-split-by-apply-role)). The Route 53 Hosted Zone is shared by the use cases that have a public surface, so it is placed before them, regardless of whether an application exists. If the zone name is received as input per environment, the child zone's name and the name of the delegation NS the parent writes can disagree.

## Decision

1. The workload root of each environment's account (dev, stg, prd) calls this use case once and holds one public zone.
2. The zone name is derived from the inputs `apex_domain` and `env`. prd uses `apex_domain`; the others use `<env>.<apex_domain>`. Do not take the zone name as input.
3. The prd zone delegates to the dev and stg zones (dns-zone/ADR-0101).

## Alternatives considered

### Option A: Receive the zone name with the input `zone_name`

The child zone's name and the assembly of the prd delegation NS name become separate values, and a disagreement does not show in the plan.

### Option B: Split the prd parent zone into a separate use case

The parent and child zones get two different owners, and `force_destroy` and the replacement protection are held twice. The content of the parent zone (the delegation) can be generalized into this use case's contract (repository-wide/ADR-0102 (use-case-centric-scope) decision 5, item 1).

### Option C: Hold every environment's zone in one root

One apply role writes to several accounts (repository-wide/ADR-0301 (least-privilege-policy) decision 18 does not allow this by default).

## What is deliberately given up

- Letting the user change the number and names of environments (limited to the three values of `env`).

## Guarantee scope

- `tests/composition.tftest.hcl` and `tests/contract.tftest.hcl` check the derivation of the zone name with a mock plan.
- That creating the zone succeeds on real AWS is confirmed when an env's workload root calls this use case, by the deployment branch apply of dev and stg, which are applied before prd. Creating the delegation is confirmed by the prd apply after their outputs are copied (repository-wide/ADR-0401 (testing-policy) decision 5).
- Not guaranteed: that destroy succeeds on real AWS, and that no resource other than the keys pending deletion (the us-east-1 query log key and the DNSSEC key) remains after destroy (repository-wide/ADR-0401 (testing-policy) decision 12).

## Verification

- `tests/composition.tftest.hcl`, `tests/contract.tftest.hcl`, `tests/validation.tftest.hcl`

## Consequences

- A use case that writes records receives `zone_id` and `zone_name` per environment.

## Conditions for revisiting

- When the set of environments changes.
