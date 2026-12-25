# ADR-0001: Place CI roles that can change IAM in the management account

- Status: Accepted
- Date: 2026-10-25
- Scope: deployment-identity
- Related: repository-wide/ADR-0207, repository-wide/ADR-0602, repository-wide/ADR-0604, repository-wide/ADR-0301, state-backend/ADR-0001

## Context

Bootstrap starts from the management account and places the OIDC provider and the CI roles in that account (repository-wide/ADR-0602 (bootstrap-and-ci-authentication) decisions 1, 4 and 13). The management account's identity root is applied with the apply-identity role (repository-wide/ADR-0604 (state-split-by-apply-role) decision 3). The apply-identity role therefore can change IAM roles and policies inside the management account.

The AWS Organizations best practices recommend using the management account only for tasks that require the management account, and placing resources in other accounts. SCPs do not affect principals in the management account. state-backend/ADR-0001 (management-account-placement) recorded the placement of the state Bucket, but nothing records the CI roles. This ADR records a placement that departs from this recommendation (repository-wide/ADR-0207 (default-value-policy) decision 11).

## Decision

1. Place the OIDC provider and the CI roles in the management account. A CI role is a role that a CI entry kind takes. The canonical set is the register of CI entry kinds (`scripts/lib/cientry`). The roles this use case creates (`local.roles` of `internal/github-oidc`) and the role column of the role table in the README match the register exactly, with nothing missing or extra (the `lib/cientry` tests check this). When a kind in the register limits its target envs, the role of that kind is created only in those envs, and the match is checked per env against the set of kinds whose targets include that env. The README role table holds each role's name, GitHub environment and when it is used.
2. CI role permissions are limited to what the management account's bootstrap artifacts and state need (deployment-identity/ADR-0201 (enumerated-permissions)). Permissions for the management account's workload use cases are added to the apply role by the change that adds that use case. The three roles for ops-migrate (ops-plan, ops-apply and ops-verify; repository-wide/ADR-0606 decision 12) hold, in every account, only the write and read of their own env's records in the log-archive record Bucket (`ops-ledger`), the read of typed operations, and the read of CloudTrail for reconciliation. They hold no permission to write the resources of Terraform declarations (deployment-identity/ADR-0201 decision 24).

## Alternatives considered

### Option A: Place the CI roles in a delegated administrator account

Changes to the management account are made cross-account from a CI role in another account. A write path into the management account becomes permanent, and it adds one explicit use case under repository-wide/ADR-0301 (least-privilege-policy) decision 18. In phase 0 no account exists other than the management account, so this option is not feasible.

### Option B: Make every change to the management account a human's local apply

Do not place CI roles in the management account. The exception of repository-wide/ADR-0602 decision 9 becomes permanent instead of covering only the first run and recovery, and the path of repository-wide/ADR-0601 (change-delivery-path) does not hold in the management account.

### Evaluation

| Axis | Option A | Option B | Adopted |
| --- | --- | --- | --- |
| Security | Medium (a permanent cross-account write path) | Low (a human's strong credentials are permanent) | Medium (SCPs do not apply) |
| Testability | Low (needs two accounts) | Low (plan does not run in CI) | Medium |
| Contract Clarity | Medium | Low | High (the role boundary matches the account boundary) |
| Maintainability | Low | Low | High |
| Scope Control | Low (not feasible in phase 0) | Medium | High |

The axes are defined in repository-wide/ADR-0101 (architecture-principles).

## What is deliberately given up

Restricting the management account's CI roles from outside with SCPs.

## Guarantee scope

- Guaranteed: the management account's CI roles have trust conditions shaped so that only jobs in this repository's declared environments can assume them (deployment-identity/ADR-0101 (trust-by-immutable-environment-subject); that ADR holds the limits of the verification)
- Not guaranteed: that the apply-identity role does not apply a change that widens its own or other CI roles' permissions. What stops that is Pull Request review and Policy Tests (not wired)

## Verification

- Unit Test: `internal/github-oidc/tests/permissions.tftest.hcl` pins the CI roles' policy documents by exact match
- The placement (decision 1) follows the identity root shape of repository-wide/ADR-0604 decisions 3 and 5

## Consequences

The management account's apply-identity role can change IAM outside SCPs. Pull Request review checks the scope of that permission.

## Conditions for revisiting

- When an account is set up to which Organizations or Identity Center administration is delegated
- When state-backend/ADR-0001 is revisited
