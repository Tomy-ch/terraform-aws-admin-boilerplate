# ADR-0001: Place repositories in the workload root of each environment account, and do not push or pull across accounts

- Status: Accepted
- Date: 2026-12-24
- Scope: image-registry
- Related: repository-wide/ADR-0301, repository-wide/ADR-0604

## Context

It is decided that use cases with a shared foundation are split per resource and placed in each environment account, and that no account for the shared foundation is created (#94). The beginning of the README and the input `env` state the location of this use case. The judgment that chose it and the options discarded are not recorded.

State splits the root per applying role (repository-wide/ADR-0604 (state-split-by-apply-role) decisions 2-5). This use case is not a bootstrap component, so it goes in the workload root, not the identity root.

## Decision

1. Call it from the workload root of the dev, stg and prd accounts. Do not place it in the management, security or log-archive accounts (the input `env` accepts only `dev`, `stg` and `prd`).
2. Each account's repository exists only for the triggering side that pushes to that account and for the pull by that account's Compute. It has no push or pull from another account and no replication between accounts (unsupported in the README). When the same image is used in several environments, the triggering side pushes it per environment.

## Alternatives considered

### Option A: Place repositories in an account for the shared foundation, and pull from each environment account

Not adopted by the judgment of the shared foundation's owner (#94). The repository policy would allow pull by another account. That would create an exception to the policy of not allowing cross-account access by default (repository-wide/ADR-0301 (least-privilege-policy) decision 18), where there are only three environments and the benefit of sharing is small.

### Option B: Place them in the management account

The management account holds no workloads. As in Option A, it requires cross-account pull from each environment account.

## What is deliberately given up

- Pulling an image in one environment's repository directly from another environment's account. Push it per environment that uses it
- Pull and push from another account, and replication between accounts (unsupported in the README)

## Guarantee scope

- Validation checks that `env` is one of dev, stg and prd.
- Which account is applied to is decided by the env root and the apply path. This use case does not check it.
- No check directly verifies that there is no replication between accounts. It relies on the enumeration of the apply role's permissions (deployment-identity/ADR-0201 (enumerated-permissions) decision 13) containing no ECR replication operation.

## Verification

- `tests/validation.tftest.hcl` pins that passing `admin` or `sandbox` as `env` fails.
- Policy Test: `PLAN-ECR-07` checks in the reference plan that the repository policy has no statements other than Deny (it allows no pull or push by another account).

## Consequences

- Each environment adds one set of a repository and an encryption key.
- The triggering side assumes the push role per environment and pushes.

## Conditions for revisiting

- When it is decided to create an account for the shared foundation.
- When a requirement appears to pull the images of one repository from the accounts of several environments.
