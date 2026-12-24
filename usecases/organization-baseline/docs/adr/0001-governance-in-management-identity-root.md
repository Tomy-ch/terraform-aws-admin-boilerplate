# ADR-0001: Place governance in the management account's identity root, and do not delegate Identity Center or centralized root management

- Status: Accepted
- Date: 2026-11-19
- Scope: organization-baseline
- Related: repository-wide/ADR-0207, repository-wide/ADR-0301, repository-wide/ADR-0602, repository-wide/ADR-0604, organization-baseline/ADR-0101, organization-baseline/ADR-0201

## Context

`organization-baseline` holds the AWS Organizations organization, its OUs and member accounts, the SCPs, RCPs and declarative policies, centralized management of root credentials, break-glass, and the IAM Identity Center permission sets and assignments. These are the mechanisms that bind CI, human access and permissions at the organization level. They are governance components under repository-wide/ADR-0602 (bootstrap-and-ci-authentication) decision 1. The management account's identity root holds the governance components, and the apply-identity role applies them (decision 13 of the same, repository-wide/ADR-0604 (state-split-by-apply-role) decision 3).

The AWS Security Reference Architecture (SRA) recommends delegating Identity Center administration to a Shared Services account and centralized root credential management to a Security Tooling account, and not doing day-to-day administration in the management account. The SRA checklist recommends a corporate IdP as the identity source and a multi-Region configuration for Identity Center. This ADR records the configuration that departs from these (repository-wide/ADR-0207 (default-value-policy) decision 11).

## Decision

1. Only the management account's identity root (`env/admin/identity/`) calls `organization-baseline`. Workload roots and member account roots do not call it.
2. Do not delegate IAM Identity Center administration. Change permission sets and assignments only through Pull Requests and CI (the apply-identity role).
3. Do not delegate centralized management of root credentials (`RootCredentialsManagement` and `RootSessions`). The only principal that can call `sts:AssumeRoot` is the management account's break-glass role (organization-baseline/ADR-0201).
4. Place Identity Center in the same region as this use case's provider (`ap-northeast-1`), single-Region, with an AWS owned key. Enabling it and choosing the identity source are human procedures, and the use case reads the instance with a data source.
5. Enable the organization's trusted access on the side of each service. This use case does not write `aws_service_access_principals` and ignores changes to it. It holds only the IAM trusted access, which centralized root credential management requires, with `aws_organizations_aws_service_access`.

## Alternatives considered

### Option A: Delegate Identity Center administration to a Shared Services account (the SRA form)

The delegate becomes an account that can grant permissions to every member account, and the governance components split across two accounts. A Shared Services account has to be newly created.

### Option B: Delegate Identity Center administration and centralized root management to the security account

The security account carries day-to-day work investigating detections. Placing paths that reach every account there (permission grants and `sts:AssumeRoot`) means that a compromise of an account with day-to-day traffic spreads damage to the whole organization. This is the same reason break-glass was not placed in the security account (repository-wide/ADR-0301 (least-privilege-policy) Option F).

### Option C: Make Identity Center multi-Region

The management account needs a multi-Region customer managed key, and an error in its Key Policy creates a failure where nobody can get into Identity Center itself. Break-glass (IAM, independent of region) covers an outage of the primary region. Adding replica regions and switching keys can be done later.

### Option D: Hold the trusted access list in Terraform

`aws_service_access_principals` is authoritative. When a principal not in the list is enabled on the service side, the next apply removes it, and that service stops working in the organization. The AWS Organizations User Guide strongly recommends enabling trusted access on the side of the trusted service.

### Evaluation

| Axis | Option A | Option B | Option C | Option D | Adopted |
| --- | --- | --- | --- | --- | --- |
| Security | Medium (governance splits across two accounts) | Low (paths to every account in an account with day-to-day work) | Medium (a key error locks everyone out) | Medium | Medium (anyone who reaches the management account can change governance; the canonical source of changes is CI) |
| Testability | Low (more accounts) | Medium | Medium | High | High |
| Contract Clarity | Medium | Medium | Medium | Medium | High (the governance components sit in one root) |
| Maintainability | Low | Medium | Low | Low (enabling a service conflicts with apply) | High |
| Scope Control | Low (creates a Shared Services account) | Medium | Medium | Medium | High |

See repository-wide/ADR-0101 (architecture-principles) for the definitions of the axes.

## What is deliberately given up

- Administering Identity Center without people entering the management account (the purpose of the SRA delegation)
- Staying in through Identity Center during an outage of the primary region without relying on break-glass
- Seeing trusted access drift in plan (except IAM)

## Guarantee scope

- Guaranteed: Terraform does not write the trusted access list (decision 5)
- Not guaranteed: no root other than the management account's identity root calls this use case (decision 1). No check looks at this
- Not guaranteed: a person with `organization_admin` in the management account does not change Identity Center without going through CI. SCPs do not apply to the management account
- Not guaranteed: decision 3's "the only principal that can call `sts:AssumeRoot` is the break-glass role" holds against a person with `organization_admin` (`AdministratorAccess`) in the management account. The restriction is kept by the CI roles' permissions and by the inline Deny on the `organization_admin` permission set (organization-baseline/ADR-0204). A person with `AdministratorAccess` can get past it by creating a new IAM principal and granting it permission, and SCPs do not apply to the management account. The Deny stops mistakes and is not a boundary

## Verification

- Decision 5: `inline_arguments` in `conftest/plan/decl.json` rejects a change that writes `aws_service_access_principals` of `aws_organizations_organization` (`PLAN-STATE-08` in `plan.stateful_protection`)

## Consequences

The management account's `organization_admin` and the break-glass role can change Identity Center and centralized root management. Limit who can reach them to Identity Center USER assignments (assignments to the management account are USER only), and keep the canonical source of changes in CI.

## Conditions for revisiting

- When an identity owner separate from the organization administrator appears
- When it is decided to create a Shared Services account (changing the delegate later requires a migration, so decide it together at that time)
- When a second or further person does day-to-day work and needs to continue during an outage of the primary region without relying on break-glass
- When AWS managed applications connected to Identity Center start being used (support for customer managed keys becomes a condition)
- When the identity source becomes an external IdP (with multi-Region, whether the IdP can hold multiple ACS URLs matters)
