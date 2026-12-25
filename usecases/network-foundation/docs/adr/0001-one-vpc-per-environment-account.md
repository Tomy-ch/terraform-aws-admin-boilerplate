# ADR-0001: Place one VPC in each environment account

- Status: Accepted
- Date: 2026-11-19
- Scope: network-foundation
- Related: repository-wide/ADR-0102, repository-wide/ADR-0301, repository-wide/ADR-0401, repository-wide/ADR-0604

## Context

The VPC is the prerequisite of every use case that places resources inside a VPC, such as ECS, RDS and VPC Endpoints. It is already decided that the use cases holding the shared foundation are split per resource, placed in each environment account, and that no account is set up for the shared foundation (#94).

## Decision

1. This use case places one VPC in each of the dev, stg and prd accounts. It does not place one in the management, security or log-archive accounts (the input `env` accepts only `dev`, `stg` and `prd`).
2. Other use cases receive this use case's outputs (the IDs of the VPC and subnets, the IDs of the Route Tables, the location of the logs) as inputs. They do not depend on the internal addresses of other use cases (repository-wide/ADR-0102 (use-case-centric-scope) decision 16).

## Alternatives considered

### Option A: Place the VPC in an account for the shared foundation, and share it with each environment

It was not adopted by the judgment of the owner of the shared foundation (#94). Under a policy of three environments and no cross-account design (repository-wide/ADR-0301 (least-privilege-policy) decision 18), the benefit of sharing is small, and RAM sharing and cross-account permissions increase.

## What is deliberately given up

- A configuration that places two or more VPCs in one account
- VPC peering, and connecting VPCs across accounts (unsupported in the README)

## Guarantee scope

- That `env` is one of dev, stg and prd is seen by validation.
- Which account is applied to is decided by the env root and the apply path. This use case does not see it.
- Not guaranteed: that destroy succeeds on real AWS. That after destroy no resource remains other than the key that encrypts the Flow Logs Log Group (which remains for the 30-day deletion grace) (repository-wide/ADR-0401 (testing-policy) decision 12).

## Verification

- `tests/validation.tftest.hcl` fixes the allowed values of `env`.

## Consequences

- Each environment gains one Flow Logs key.

## Conditions for revisiting

- When it is decided to set up an account for the shared foundation.
- When a use case appears that needs multiple VPCs in one account.
