# ADR-0001: Hold organization detection in the security account as delegated administrator, and start as experimental

- Status: Accepted
- Date: 2026-11-27
- Scope: security-tooling
- Related: repository-wide/ADR-0102, repository-wide/ADR-0206, repository-wide/ADR-0207, repository-wide/ADR-0301, repository-wide/ADR-0604, security-tooling/ADR-0101, security-tooling/ADR-0102

## Context

AWS SRA requires the organization's CloudTrail to be managed from the CloudTrail delegated administrator account ("SHOULD be managed from a CloudTrail delegated administrator account"). This repository holds organization detection in the security account as delegated administrator, does the daily work of examining detections in the security account, and keeps it out of the management account (repository-wide/ADR-0604 (state-split-by-apply-role) decision 1).

The owner of an organization trail is the management account, even when the delegated administrator creates it (AWS CloudTrail User Guide "Organization trails and event data stores only exist in the management account"). The CloudWatch Logs Log Group and the role CloudTrail assumes when the trail is created are limited to those in the account that makes the create call (the same Guide "Both the CloudWatch Logs log group and log role must exist in the calling account").

SCPs do not apply to the management account. The security account is in the Security OU and can be protected by SCPs.

## Decision

1. Only the workload root of the security account (`env/security/`) calls `security-tooling`. The roots of the management account and the other member accounts do not call it.
2. The organization trail is created from the security account, the CloudTrail delegated administrator. The Log Group and the role CloudTrail assumes are also placed in the security account (security-tooling/ADR-0101).
3. Notification of events in the management account (break-glass, root and `sts:AssumeRoot`) is also held in the security account (security-tooling/ADR-0102).
4. `organization-baseline` holds the delegated administrator designation, and CloudTrail trusted access is enabled by a human procedure (organization-baseline/ADR-0001 decision 5). This use case holds neither.
5. This use case starts as experimental (repository-wide/ADR-0102 (use-case-centric-scope) decisions 19-22). Only backward compatibility of the public contract is exempted.
6. The condition for promotion to stable is that all of the following hold.
   - CI applies to the security account, and the following CI plan shows no changes
   - The organization trail is in the logging state, and events reach both the `audit-evidence` Bucket and the Log Group
   - The alarms of security-tooling/ADR-0102 reach Slack through `set-alarm-state`
   - In the monthly break-glass test (`docs/setup/organization-baseline.md` 3.6), the sign-in and role assumption alarms fire
   - A GuardDuty sample finding reaches Slack from the provider's region (security-tooling/ADR-0103 (guardduty-finding-notification))
7. If the wiring to the security account is not in place by the time the v1.0.0 release is cut, this use case is deleted.

## Alternatives considered

### Option A: The workload root of the management account (`env/admin/`) creates the organization trail

It departs from the SRA delegated administrator shape. The Log Group and alarms go into the management account and cannot be protected by SCPs. The management events of every account in the organization go into a Log Group in the management account, which contradicts repository-wide/ADR-0604 (state-split-by-apply-role) decision 1 (the daily work of examining detections is done in the security account and kept out of the management account). It can be placed without waiting for the security account's wiring.

### Option B: Make the trail and notification a separate use case in the management account

The rest of this use case (GuardDuty and others) is placed in the security account, so splitting is the only way to avoid calling the same use case from two accounts in different shapes. It satisfies repository-wide/ADR-0102 decision 3 (one use case is one architecture), but like Option A it departs from SRA, and it rewrites the placement of decisions 1-3 (trail, Log Group and notification placed in the security account).

### Evaluation

| Criterion | Option A | Option B | Adopted |
| --- | --- | --- | --- |
| Security | Low (the Log Group and alarms cannot be protected by SCPs) | Low (same as left) | High |
| Testability | Medium | Medium | Medium (real delivery comes after the security and log-archive wiring) |
| Contract Clarity | Medium | Low (organization detection is split across two use cases) | High |
| Maintainability | Medium | Low | High |
| Scope Control | Low (daily investigation enters the management account) | Medium | High |

The criteria are defined in repository-wide/ADR-0101 (architecture-principles).

## What is deliberately given up

Placing the organization trail and notification without waiting for the security account's wiring. Until the wiring, there is neither an audit record beyond 90 days nor the notification of repository-wide/ADR-0301 decision 19.

## Guarantee scope

- Guaranteed: the only root that calls `security-tooling` is the workload root of the security account (`env/security/`) (Static Analysis. The `conftest/hcl/root` rule that a usecase is called only by the workload roots of the envs it declares)
- Not guaranteed: that the AWS Provider's `aws_cloudtrail` can read an organization trail created from the delegated administrator account right after creation (hashicorp/terraform-provider-aws#51505. The first apply fails with the trail created, and the failure table in the `security-tooling` README holds the procedure to remove it from state and import it again)

## Verification

- The promotion conditions (decision 6) are confirmed by observation in the real environment. No test looks at them
- The caller of decision 1 is checked by the `conftest/hcl/root` rule (`make root-check`)

## Consequences

Placing the trail first requires the following.

- The `state-backend`, `deployment-identity` and workload root of the security and log-archive accounts, and their CI path
- `audit-evidence` in log-archive, and `ops-notification` in security and log-archive
- The delegated administrator designation and CloudTrail trusted access

## Conditions for revisiting

- When the conditions of decision 6 are met (promote to stable)
- When the deadline of decision 7 is reached
- When it turns out that Terraform cannot handle an organization trail from the delegated administrator account (Guarantee scope)
