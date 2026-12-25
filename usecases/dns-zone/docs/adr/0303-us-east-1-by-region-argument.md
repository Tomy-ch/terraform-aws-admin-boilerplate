# ADR-0303: Place us-east-1 resources with the resource's region argument, not a provider alias

- Status: Accepted
- Date: 2026-11-20
- Scope: dns-zone
- Related: repository-wide/ADR-0102, repository-wide/ADR-0205, repository-wide/ADR-0208, repository-wide/ADR-0402, repository-wide/ADR-0501, dns-zone/ADR-0301, dns-zone/ADR-0302

## Context

The query log's Log Group and key, the resource policy, the DNSSEC key and the DNSSEC alarms are placed in us-east-1. repository-wide/ADR-0208 (us-east-1-resources-by-region-argument) decides how resources that can only live in us-east-1 are placed. Route 53 resources have no region (they are global).

## Decision

1. Place us-east-1 resources with each resource's `region = "us-east-1"` (a literal), following repository-wide/ADR-0208 decision 1. This use case has no `provider` block and no `configuration_aliases`.
2. `internal/query-log` holds the query log's key (including the Key Policy and alias) and the Log Group itself, following repository-wide/ADR-0208 decision 2, and does not call `modules/kms` or `modules/log-group`.
3. `internal/query-log` holds the same values as `modules/kms` and `modules/log-group` (symmetric key, automatic rotation every 365 days, 30-day deletion grace, a Key Policy whose management delegation excludes cryptographic operations, class `STANDARD`, `skip_destroy = false`). The duplication is the duplication repository-wide/ADR-0205 (module-dependency-policy) decision 11 allows. PLAN-DNS-02 checks the lower bound of retention days, encryption with a key and the region, and `plan.kms_key_policy` checks the Key Policy, with the same checks as the general modules.

## Alternatives considered

A provider alias and a `region` input on the general modules are rejected by Options A and B of repository-wide/ADR-0208.

## What is deliberately given up

- The query log's key and Log Group automatically following changes to `modules/kms` and `modules/log-group` (a missed follow-up is detected only within the range the Policy above rejects).

## Guarantee scope

- `internal/*/tests/` checks each resource's region and the values of the query log's key, Key Policy and Log Group. PLAN-DNS-02, 03 and 04 check that the Log Group, its key, the resource policy, the DNSSEC key and the alarms are in us-east-1.
- That real AWS accepts the `region` argument is not confirmed. It is confirmed when an env's workload root calls this use case, by the deployment branch apply of dev and stg, which are applied before prd (repository-wide/ADR-0401 (testing-policy) decision 5).

## Verification

- `internal/*/tests/`, `conftest/plan/dns_zone.rego`, `conftest/plan/kms_key_policy.rego`, `make egress-check`

## Consequences

- The CI apply role's permissions and the runner's egress destinations must also be enumerated for us-east-1 (#814).

## Conditions for revisiting

- The conditions for revisiting of repository-wide/ADR-0208
