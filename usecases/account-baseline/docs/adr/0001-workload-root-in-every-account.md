# ADR-0001: Call from the workload root of every account, hold only the safe-side settings that can be placed only once per account or region, and start as experimental

- Status: Accepted
- Date: 2026-11-24
- Scope: account-baseline
- Related: repository-wide/ADR-0102, repository-wide/ADR-0204, repository-wide/ADR-0604, account-baseline/ADR-0101, account-baseline/ADR-0102, account-baseline/ADR-0103, account-baseline/ADR-0104, security-tooling/ADR-0401

## Context

Security Hub's AWS Foundational Security Best Practices (FSBP) and the CIS AWS Foundations Benchmark contain controls that evaluate per account or per account x region rather than per resource (S3.1, EC2.7, IAM.28, Config.1, Account.1, IAM.7, 15, 16, EC2.172, SSM.6, SSM.7, EMR.2). The corresponding settings can be placed only once per account or per region. When two use cases declare the same setting, they overwrite each other and a diff keeps appearing.

AWS SRA requires placing Config and Access Analyzer in every account during account onboarding and baselining. It requires enabling EBS default encryption in "every account and Region". On the other hand, it shows the organization trail, GuardDuty's organization settings, Config aggregation, the organization analyzer, Inspector and Security Hub in a form held from the delegated administrator (the security account).

There are six accounts: management, security, log-archive, dev, stg and prd (repository-wide/ADR-0604 (state-split-by-apply-role) decision 1). One env has two roots, the identity root and the workload root. The identity root calls only the use cases that hold bootstrap and governance components (repository-wide/ADR-0604 (state-split-by-apply-role) decisions 3 and 4).

## Decision

1. This use case is called from every workload root of the six accounts. It is not called from an identity root. `env` accepts only the tokens of the six envs.
2. It holds only the safe-side settings that can be placed only once per account or per region.
   - Once per account: S3 Public Access Block (4 items), the security alternate contact, the IAM password policy
   - Per region: EBS default encryption, the external access analyzer (type `ACCOUNT`), AWS Config recording, VPC Block Public Access (`block-bidirectional`), `Disable` for public sharing of SSM documents, `CloudWatch` as the log destination of SSM Automation, EMR block public access (permitting only 22)
   - Per region (only the regions in use): the ECR registry scanning configuration (account-baseline/ADR-0104)
3. It does not hold organization-side detection (the organization trail, GuardDuty, Config aggregation, the organization analyzer, Inspector, Security Hub, detection notifications). The owner of detection settings, findings and notifications is `security-tooling`. The Organizations policies that distribute the enabling and disabling of detection to accounts and regions are held by `organization-baseline`, and `security-tooling` decides their content. It does not hold the enabling of Inspector. It holds only the ECR registry scanning configuration (frequency and filter) of member accounts. Frequency and filter can be changed only on the ECR side, and enabling Inspector does not fix them (account-baseline/ADR-0104).
4. Differences by env are derived from the `env` token. Feature flags are not placed in the inputs (repository-wide/ADR-0204 (no-generic-escape-hatch)).
   - `admin`: does not place the IAM password policy. The management account's password policy is held by the break-glass of `organization-baseline`. Does not place the ECR registry scanning configuration. The management account is outside Inspector's scope (security-tooling/ADR-0401 decision 6)
5. It has no outputs. There is no consumer. It holds no resource that emits a metric worth notifying, so it does not accept the notification Topic (repository-wide/ADR-0102 (use-case-centric-scope) decision 25).
6. This use case starts as experimental (repository-wide/ADR-0102 (use-case-centric-scope) decisions 19-22). Only the backward compatibility of the public contract is exempted.
7. The condition for promotion to stable is that it is called from the workload roots of the six accounts, each promotion apply succeeds, and drift detection shows no difference (repository-wide/ADR-0401 (testing-policy) decision 5).
8. When the condition of decision 7 is not met by the time the v1.0.0 version is cut, this use case is deleted.

## Alternatives considered

### Option A: Also hold organization-side detection, and compose it only when `env` is `security` or `admin`

The meaning of the public contract splits into two architectures by env (repository-wide/ADR-0102 (use-case-centric-scope) decision 3). The organization-side inputs (the trail key, the Topic, the data events targets) are used only in security and admin. It creates the delivery role to CloudWatch Logs, so a permissions boundary is also needed.

### Option B: Place a trail and a GuardDuty detector in each account

It contradicts the form of one organization trail and the delegated administrator's auto-enable (SRA). It also does not fit `writers.cloudtrail_organization_trail` of `audit-evidence`.

### Option C: Create a general module per setting

There is one consumer, so it does not meet the condition for a general module (repository-wide/ADR-0102 (use-case-centric-scope) decision 15).

### Evaluation

| Axis | Option A | Option B | Option C | Adopted |
| --- | --- | --- | --- | --- |
| Security | Medium | Low (the recorded side can stop it) | Medium | Medium |
| Testability | Low (a different composition per env) | Medium | Medium | High |
| Contract Clarity | Low | Medium | Medium | High |
| Maintainability | Low | Low | Low (modules increase) | High |
| Scope Control | Low | Low | Medium | High |

For the definitions of the axes, see repository-wide/ADR-0101 (architecture-principles).

## What is deliberately given up

- Placing account settings and organization detection at once in one use case
- Letting the user choose, independently of env, whether Config or the password policy exists

## Guarantee scope

- Guaranteed: the plan fails if `env` is outside the six tokens. `admin` does not place the password policy, and the other envs place it. Every env places Config. If another use case, env or general module declares a once-per-account-or-region type that account-baseline holds, the layer check fails. If the password policy values differ from the break-glass of `organization-baseline` among the reference plans, the Policy Test fails
- Not guaranteed: that this use case is actually called from the workload roots of the six accounts (the placement of the calling roots decides it)

## Verification

- Contract Test: `unknown_env` in `tests/validation.tftest.hcl` confirms that other `env` values are rejected. `workload_account` and `management_account_has_no_password_policy` in `tests/contract.tftest.hcl` confirm the counts of the composition per env
- Static Analysis (`make layer-check`): `LY401` fails a once-per-account-or-region type declared outside its owner (the password policy also allows `organization-baseline`).
- Static Analysis (`make root-check`): `RT106` in `conftest/hcl/root` confirms that every workload root calls `account-baseline` exactly once, without `count` or `for_each` (decision 1). `RT101` confirms that no identity root calls it
- Policy Test (`make tf-policy`): `PLAN-ACB-06` fails when the password policy values (`account_baseline.password_policy_keys` in `conftest/plan/decl.json`) differ among the reference plans. It also fails when the counterpart (the password policy of the use case that `singletons` in the layer declaration `conftest/hcl/layer/decl.json` names as the owner of the password policy) is not in the input, and when not a single value can be read from the declared attributes
- The promotion condition (decision 7) is confirmed by observing the live environment. No test looks at it

## Consequences

It needs the workload root of each account and the permissions of its apply role. The owner of the management account's password policy remains `organization-baseline`.

The member apply roles can write the password policy. The governance Deny of deployment-identity/ADR-0201 (enumerated-permissions) decision 5 denies updating the password policy only in the management account.

## Conditions for revisiting

- When the condition of decision 7 is met (promote to stable)
- When the deadline of decision 8 is reached
- When moving the once-per-account-or-region safe-side settings to a form placed by the organization's declarative policies
