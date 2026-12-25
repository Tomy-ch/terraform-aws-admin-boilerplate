# ADR-0001: Place budget and anomaly detection in every account, and split the monitor dimension between the management account and member accounts

- Status: Accepted
- Date: 2026-11-19
- Scope: finops
- Related: repository-wide/ADR-0102, repository-wide/ADR-0202, repository-wide/ADR-0204, repository-wide/ADR-0206, repository-wide/ADR-0207, finops/ADR-0101

## Context

There are six accounts: management, security, log-archive, dev, stg and prd. Each account's `ops-notification` holds the notification Topic, and notifications are not sent across accounts. AWS Budgets cannot notify a Topic in another account.

AWS Well-Architected COST02-BP05 recommends placing, per account, a budget that watches the whole account's spend, and COST01-BP05 recommends placing AWS Budgets in every account of a workload. The Cost Anomaly Detection User Guide recommends covering the organization's main dimension with an AWS managed monitor and having an AWS services monitor alongside it. A monitor that watches per member account (`LINKED_ACCOUNT`) can be created only in the management account. AWS managed monitors are limited to two in the management account (of which one AWS services monitor) and one in a member account.

The management account has the AWS services monitor and the email subscription from the time Cost Explorer was enabled, and `make setup-bootstrap-check-account` confirms their existence and tags. The AWS Organizations best practices recommend limiting what is placed in the management account to what only the management account can do.

## Decision

1. Place `finops` in all six accounts. Budget and anomaly notifications are sent to that account's Topic.
2. A budget watches the whole of that account's cost. The management account's budget watches the whole of the organization's cost. Budgets are not narrowed by cost filters.
3. Place one AWS managed monitor. The dimension is per member account (`LINKED_ACCOUNT`) in the management account (`env = "admin"`), and per AWS service (`SERVICE`) in the other accounts. The dimension is derived from `env` and is not an input.
4. `finops` does not handle the AWS services monitor that exists in the management account as a bootstrap prerequisite, or its email subscription. It does not take them in and does not recreate them.
5. Do not adopt holding budgets per workload cut by tags (the second half of COST01-BP05). It departs from the official recommendation, so it is recorded in "Deviation from the official recommendation" below (repository-wide/ADR-0207 (default-value-policy) decision 11).

## Alternatives considered

### Option A: Gather into the management account

Place the management account's budgets per member account with a `LinkedAccount` filter. They cannot notify the member accounts' Topics (Budgets does not accept cross-account SNS), and account ID input is needed. The "budget per account" of COST02-BP05 is placed outside that account.

### Option B: Place only in member accounts

The organization-wide budget and per-member-account anomaly detection (which can be created only in the management account) are lost.

### Option C: `finops` holds the management account's AWS services monitor

Either a person deletes the automatically created monitor and then `finops` creates it, or it is taken in with import. Detection stops between the deletion and the apply, and the bootstrap procedure and `make setup-bootstrap-check-account` (`scripts/aws/bootstrap-check`) need rewriting. Import is outside the range of repository-wide/ADR-0202 (internal-topology-as-implementation-detail) decision 7.

### Evaluation

| Axis | Option A | Option B | Option C | Adopted |
| --- | --- | --- | --- | --- |
| Security | Medium | Medium | Medium | Medium |
| Testability | Low (sets of account IDs are needed) | High | Low (a procedure is needed) | High |
| Contract Clarity | Low (account ID input) | High | Medium | High |
| Maintainability | Low | High | Low | High |
| Scope Control | Low (cross-account notification is needed) | Medium (does not watch the whole organization) | Low | High |

For the definitions of the axes, see repository-wide/ADR-0101 (architecture-principles).

## What is deliberately given up

- Receiving the management account's own per-service anomalies on the Topic. The management account's AWS services monitor has only the email subscription
- Holding budgets per workload cut by tags (decision 5)

## Guarantee scope

- Guaranteed: the monitor dimension for `env = "admin"` is `LINKED_ACCOUNT`, and `SERVICE` for the other `env` values. Budgets have no filter
- Not guaranteed: the management account's budget and the `LINKED_ACCOUNT` monitor include the management account's own cost. When a member account has a manually created AWS services monitor, the apply does not fail on the quota

## Verification

- Unit Test: `tests/contract.tftest.hcl` confirms with a mock plan the monitor dimension and name per `env`, and `internal/cost-anomaly/tests/anomaly.tftest.hcl` confirms with a mock plan the dimension per `scope` and that it is an AWS managed monitor
- Policy Test (`make tf-policy`): `PLAN-FINOPS-04` fails input in which a budget's `cost_filter` or `filter_expression` is non-empty or not determined in the plan
- Static Analysis (`make root-check`): `RT106` of `conftest/hcl/root` confirms that every workload root calls `finops` exactly once, without `count` or `for_each` (decision 1)

## Consequences

The management account's workload root and the CI roles need Budgets and Cost Explorer permissions. Both slots of the management account's managed monitors are filled.

## Deviation from the official recommendation

- Recommendation departed from: the second half (budgets per workload) of AWS Well-Architected COST01-BP05 "Set a budget for the overall account spend, and a budget for the workload by using tags"
- Reason: cutting budgets per workload means passing tag names and values to the budget filters (`cost_filter`, `filter_expression`) in the Provider and API representation as they are (repository-wide/ADR-0204 (no-generic-escape-hatch)). The operation that activates tags as cost allocation tags is also outside this use case
- Use case constraint: one account holds only one env (repository-wide/ADR-0604 (state-split-by-apply-role) decision 1). The budget for the whole account's cost becomes that env's budget
- Impact: for cost, the budget does not detect overruns per part within one account. The `SERVICE` monitor watches per-service anomalies. There is no impact on security or availability
- Alternatives: the option of receiving tag names and values as typed inputs and building the filters. It would assume the activation of cost allocation tags, and is not adopted
- Conditions for revisiting: when a configuration that places several workloads in one account is made supported. When the tag conventions are decided as typed inputs

## Conditions for revisiting

- When AWS allows additional AWS managed monitors other than `LINKED_ACCOUNT` in member accounts
- When AWS allows a customer managed form of the AWS services monitor
- When the management account's AWS services monitor is removed from the bootstrap artifacts
