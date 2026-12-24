# ADR-0001: Place one organization evidence vault in the log-archive account, and start as experimental

- Status: Accepted
- Date: 2026-11-19
- Scope: audit-evidence
- Related: repository-wide/ADR-0102, repository-wide/ADR-0206, audit-evidence/ADR-0101

## Context

Audit evidence must be placed where the recorded principals cannot delete it or make it unreadable. AWS SRA requires collecting the organization's evidence in a dedicated Log Archive account and making that storage immutable ("Log storage in the Log Archive account MUST be immutable"). This repository uses the log storage (log-archive) account for storing the organization's audit logs (repository-wide/ADR-0604 (state-split-by-apply-role) decision 1).

The writers are the organization trail (owned by the management account) and AWS Config in each account. The shape of the writers still moves (GuardDuty finding export may be added).

## Decision

1. Place exactly one pair of archive Bucket and key in the log-archive account. `env` accepts only `log-archive`.
2. Do not hold a configuration placed in other accounts (admin, security, dev, stg, prd).
3. This use case starts as experimental (repository-wide/ADR-0102 (use-case-centric-scope) decisions 19-22). Only backward compatibility of the public contract is exempted.
4. The condition for promotion to stable is meeting all of the following.
   - CI applies to the log-archive account, and the CI plan after that shows no changes
   - The organization trail and Config deliveries arrive, and the delivered objects are confirmed to carry the default retention
   - The delivery stall alarm reaches the OK state
5. If the wiring to the log-archive account is not in place by the time the v1.0.0 release is cut, delete this use case.

## Alternatives considered

### Option A: Place an archive Bucket in each account

The administrator of a recorded account can stop the key and make their own records unreadable. They can also stop later deliveries.

### Option B: Place it in the management account

The principal who performed the operations holds the records of the management account's own operations, which are the records most worth keeping.

### Evaluation

| Axis | Option A | Option B | Adopted |
| --- | --- | --- | --- |
| Security | Low (the recorded side holds the key) | Low (same as left) | High |
| Testability | Medium | Medium | Medium (real delivery comes after the log-archive wiring) |
| Contract Clarity | Low (the contract scatters per account) | Medium | High |
| Maintainability | Low | Medium | High |
| Scope Control | Low | Medium | High |

For the definitions of the axes, see repository-wide/ADR-0101 (architecture-principles).

## What is deliberately given up

Holding an independent vault per account. Losing the log-archive account loses all storage of the organization's evidence.

## Guarantee scope

- Guaranteed: plan fails when `env` is a value other than `log-archive`
- Not guaranteed: that this use case is actually placed in the log-archive account (the placement of the calling root decides it)

## Verification

- Unit Test: `rejects_other_env` in `tests/validation.tftest.hcl` confirms that other `env` values are rejected
- The promotion condition (decision 4) is confirmed by observing the live environment. No test checks it

## Consequences

The workload root of the log-archive account (`env/log-archive`) calls this use case. The evidence writers (the organization trail and Config in each account) write from outside this account, through the permissions of the Bucket Policy and the Key Policy.

## Conditions for revisiting

- When the conditions of decision 4 are met (promote to stable)
- When the deadline of decision 5 is reached
- When a requirement arises to split the organization into multiple vaults (per region, per regulatory division)
