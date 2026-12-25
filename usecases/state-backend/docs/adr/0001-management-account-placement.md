# ADR-0001: Place the management account's own state Bucket in the management account

- Status: Accepted
- Date: 2026-10-25
- Scope: state-backend
- Related: repository-wide/ADR-0207, repository-wide/ADR-0601, repository-wide/ADR-0602, repository-wide/ADR-0604, repository-wide/ADR-0301

## Context

A state Bucket is placed per env, in that env's account (repository-wide/ADR-0604 (state-split-by-apply-role) decision 7). The management account also has state: `state-backend`, `deployment-identity` and `organization-baseline`, and the bootstrap components held while a member account is being brought up (decision 6 of the same).

The AWS Organizations best practices recommend placing resources outside the management account, and placing in the management account only what must be in the management account. SCPs and RCPs do not apply to the management account's principals and resources. This ADR records a placement that departs from this recommendation (repository-wide/ADR-0207 (default-value-policy) decision 11).

## Decision

1. Place the management account's own state in the management account's state Bucket. Do not move it to another account.
2. That Bucket holds only the state of the management account's identity root and workload root, and the state of the bootstrap components that the management account's identity root holds while a member account is being brought up (repository-wide/ADR-0604 (state-split-by-apply-role) decision 6). It does not hold the permanent state of member accounts.

## Alternatives considered

### Option A: Consolidate into a delegated administrator account

Place the management account's state in another account. Cross-account writes to the management account become permanent, and this adds one explicit use case to repository-wide/ADR-0301 (least-privilege-policy) decision 18. At phase 0, no account exists other than the management account.

### Evaluation

| Axis | Option A | Adopted |
| --- | --- | --- |
| Security | Medium (a cross-account write path is permanent) | Medium (SCPs / RCPs do not apply) |
| Testability | Low (two accounts are needed) | Medium |
| Contract Clarity | Medium | High (the state boundary matches the account boundary) |
| Maintainability | Low | High |
| Scope Control | Low (does not hold at phase 0) | High |

For the definitions of the axes, see repository-wide/ADR-0101 (architecture-principles).

## What is deliberately given up

Protecting the management account's state Bucket from outside with SCPs and RCPs.

## Guarantee scope

- Guaranteed: the management account's state has no write path from principals outside the management account
- Not guaranteed: preventing the management account's root from deleting the bucket policy (unsupported in `README.md`)

## Verification

- Unit Test: `env/admin/identity/tests/imports.tftest.hcl` confirms with a mock plan that the name of the management account's identity root's state Bucket is `tabp-admin-tfstate-<account_id>-<region>-an`
- The location (decision 1) follows the shape of roots and object keys of repository-wide/ADR-0604 (state-split-by-apply-role) decisions 5 and 7, and the Verification of that ADR covers it

## Consequences

The defense of the management account's state Bucket is limited to the bucket policy, the key policy, CloudTrail and the sealing of root. The bucket policy enters at stages 3-4 (requiring TLS and denying writes; the stage 4 executor stays in the exception until the first change of stage 5). The key policy enters at stage 4. The default encryption enters at stage 4. The state key starts to protect the state from the first CI apply that rewrites the state at stage 5 ("What each stage has" in `README.md`). `audit-evidence` holds the CloudTrail data events.

## Conditions for revisiting

- When an account is set up to which the administration of Organizations or Identity Center is delegated
- When CI/CD execution moves onto AWS
