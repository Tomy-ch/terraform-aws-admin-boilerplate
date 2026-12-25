# ADR-0201: Hold break-glass as IAM users and a role in the management account

- Status: Accepted
- Date: 2026-11-19
- Scope: organization-baseline
- Related: repository-wide/ADR-0207, repository-wide/ADR-0301, repository-wide/ADR-0602, organization-baseline/ADR-0001, organization-baseline/ADR-0101

## Context

repository-wide/ADR-0301 (least-privilege-policy) decision 19 decides that this use case provides, in the management account, the emergency access path for when IAM Identity Center cannot be used. The shape is two IAM users in the management account (console only, no access keys, phishing-resistant FIDO MFA) and a break-glass role in every account (trust condition: the break-glass users and MFA; permission: `AdministratorAccess`).

The AWS whitepaper "Organizing Your AWS Environment Using Multiple Accounts" recommends using IAM users in the management account for break-glass. Well-Architected (the 2026-11-16 edition) FND05-BP02 recommends a dedicated emergency account that is not used in normal operation. The SRA checklist makes not using IAM users a MUST, with break-glass as the exception. Security Hub IAM.2 requires that no policy is attached directly to an IAM user. IAM.7, IAM.15 and IAM.16 require an account password policy. In the IAM User Guide's example policy for users who manage their own MFA, removing one's own MFA is limited to sessions authenticated with MFA. The IAM User Guide recommends using phishing-resistant MFA such as passkeys and security keys whenever possible ("We recommend that you use phishing-resistant MFA such as passkeys and security keys whenever possible"). For physical devices, it recommends security keys instead of hardware TOTP devices ("we recommend that you use security keys as an alternative to hardware TOTP devices"). Security Hub IAM.6 requires hardware MFA only for root. IAM.5 and IAM.19 for IAM users do not ask about the MFA type.

This ADR decides the management account side (users, group, role, password policy). organization-baseline/ADR-0202 decides how the break-glass role is placed in member accounts.

## Decision

1. Place the IAM users `break-glass-1` and `break-glass-2` in the management account with path `/break-glass/`. Terraform does not create the passwords and MFA (FIDO; repository-wide/ADR-0301 decision 19). A human sets and stores them. The two are peer users in the same group with the same permissions, and each is the spare for the other when one becomes unusable (including when its MFA is lost). When one user's MFA is lost, sign in with the other, assume the management account's break-glass role, and remove that MFA (repository-wide/ADR-0301 decision 19).
2. Grant permissions through an inline policy of the IAM group `break-glass`, and do not attach policies directly to users. Grant only assuming each account's break-glass role (with MFA required), managing one's own password and MFA, and reading the password policy. Removing one's own MFA (`iam:DeactivateMFADevice`) is limited to sessions authenticated with MFA. Creating long-term credentials such as access keys is refused with a Deny.
   For the `aws login` of repository-wide/ADR-0301 decision 19, additionally grant `signin:AuthorizeOAuth2Access` and `signin:CreateOAuth2Token`, limited to `oauth2/public-client/localhost` in the region of the management account's provider, and limit the grants of `signin:CreateOAuth2Token` to authorization code and refresh token.
3. The Resource for assuming the role is the ARN of the break-glass role with the account as a wildcard. Member account IDs are not fixed until the accounts are created (repository-wide/ADR-0301 decision 11). Reading the password policy (`iam:GetAccountPasswordPolicy`) has no resource-level permissions, so it is granted with Resource `"*"` (decision 9 of the same).
4. Place the management account's break-glass role `<project>-break-glass` with path `/break-glass/`, and limit its trust condition to the ARNs of the break-glass users and `aws:MultiFactorAuthPresent`. Attach only `AdministratorAccess`, and set the session to one hour.
5. Hold the IAM password policy of the management account. Require at least 14 characters, prohibit reuse of the last 24 generations, require uppercase letters, lowercase letters, digits and symbols, and expire passwords after 90 days. A user whose password has expired can change it themselves (`hard_expiry` is not enabled). The break-glass users are tested at intervals shorter than 45 days, so the password is changed in that test. Do not hold the password policy of member accounts. In members, an SCP refuses the creation of IAM users (organization-baseline/ADR-0101).

## Alternatives considered

### Option A: Place IAM users in a dedicated emergency account (Well-Architected FND05-BP02)

One more account is added, and that account gains a new path reaching all accounts. The management account already holds permissions reaching every account in the organization, so placing the users there does not widen the reachable range (repository-wide/ADR-0301 decision 19).

### Option B: Attach policies directly to the break-glass users

This becomes a Security Hub IAM.2 finding.

### Option C: Put no expiry in the password policy

The default rules of Trivy, Checkov and KICS report an expiry longer than 90 days as a finding. Even with an expiry, the test interval (shorter than 45 days) is shorter, so the operation does not change.

### Evaluation

| Axis | Option A | Option B | Option C | Adopted |
| --- | --- | --- | --- | --- |
| Security | Medium (a path to all accounts is added) | Medium | Medium | Medium (CI runs in the management account in normal operation too) |
| Testability | Low | High | High | High |
| Contract Clarity | Medium | Medium | Medium | High |
| Maintainability | Low | Medium | Medium (needs suppression of findings) | High |
| Scope Control | Low | High | High | High |

For the definitions of the axes, see repository-wide/ADR-0101 (architecture-principles).

## What is deliberately given up

- A dedicated emergency account that is not used (dormant) in normal operation
- An organization with no IAM users at all
- A user who lost their MFA removing that MFA themselves. The other break-glass user or `organization_admin` removes it

## Guarantee scope

- Guaranteed: there are exactly two break-glass users, and Terraform creates no long-term credentials; the group's Allow is limited to decision 2 (removing MFA only in an MFA session); the role's trust condition is limited to the break-glass users and MFA; the only role with `AdministratorAccess` attached is the break-glass role (`plan.organization_baseline_break_glass`)
- Guaranteed: for the `aws login` of repository-wide/ADR-0301 decision 19, the group's `signin:` Allow is limited to the Resource `oauth2/public-client/localhost` and the two Actions, and the token grants are limited to authorization code and refresh token (`plan.organization_baseline_break_glass`)
- Not guaranteed: that FIDO MFA is registered for the users (a human procedure. `make setup-organization-baseline-break-glass-check` checks that only FIDO devices are present, and Security Hub IAM.5 and IAM.19 check that MFA exists. IAM.5 and IAM.19 do not ask about the type). Which kind of FIDO it is (the API cannot tell them apart)

## Verification

- Unit Test: `internal/break-glass/tests/break-glass.tftest.hcl` pins the users, the group and its membership, the group's policy, the role's trust condition, the managed policy attachment and its exclusivity, and the password policy
- Policy Test: `conftest/plan/organization_baseline_break_glass.rego` (`PLAN-BG-*`)
- Live environment: at intervals shorter than 45 days (monthly), a human signs in with a break-glass user and assumes the management account's break-glass role using MFA. In that test, the human confirms that notifications of the sign-in and of the role switch (the assume, for the CLI) arrive in the Slack channel of the security account (security-tooling/ADR-0102). The README holds the procedure. `make setup-organization-baseline-break-glass-check` confirms that the break-glass users' MFA is FIDO devices only

## Consequences

The management account holds two IAM users. The CIS AWS Foundations Benchmark requires disabling credentials unused for 45 days, so if the users are left untested, the break-glass users' passwords become that finding.

## Conditions for revisiting

- When it is decided to create a dedicated emergency account
- When a second or further person holds the break-glass credentials (an operation where different people hold the password and the MFA)
