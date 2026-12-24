# ADR-0103: This use case holds only the service-linked role that AWS Config recording needs

- Status: Accepted
- Date: 2026-11-24
- Scope: account-baseline
- Related: repository-wide/ADR-0301, account-baseline/ADR-0102

## Context

Among the settings that account-baseline places, the AWS Config recorder needs the ARN of the role it uses in `role_arn`. Config.1 checks that the role is the service-linked role (`AWSServiceRoleForConfig`). The other settings (the Access Analyzer analyzer, and the account settings of EBS, S3, VPC, SSM and EMR) do not take a role ARN as an argument.

A service-linked role exists once per account, and the first apply of other use cases presupposes some of them (the AWS Chatbot SLR). #472 decided that the owner of the Chatbot SLR is the identity root (`deployment-identity`).

## Decision

1. The only SLRs that account-baseline creates are those whose ARN it passes to an argument of an account-baseline resource. The Config SLR (`config.amazonaws.com`) is one.
2. SLRs whose ARN is not passed to an argument are not created by Terraform.
3. account-baseline does not hold SLRs that other use cases presuppose. `deployment-identity` holds the Chatbot SLR.
4. The type of the SLRs it holds (`aws_iam_service_linked_role`) is included in the types whose deletion and replacement the Policy Test stops (`stateful_protection.protected_types` in `conftest/plan/decl.json`).

## Alternatives considered

### Option A: account-baseline holds the SLRs of every service it uses

Even if an SLR whose ARN is not referenced is declared, no resource uses it. An SLR that the service created can collide with the declaration.

### Option B: Pass a custom IAM role to the Config recorder

It fails the SLR check of Config.1. Creating a role needs a permissions boundary. Passing the Config permissions with an AWS managed policy needs the exception record of repository-wide/ADR-0301 (least-privilege-policy) decision 10, and not passing them needs maintenance of a customer managed policy.

### Option C: account-baseline also holds the Chatbot SLR

Rejected in issue #472. It is created in the identity root before the first apply of `ops-notification`, which presupposes the Chatbot SLR.

### Evaluation

| Axis | Option A | Option B | Option C | Adopted |
| --- | --- | --- | --- | --- |
| Security | Medium | Medium | Medium | Medium |
| Testability | Medium | Medium | Medium | High |
| Contract Clarity | Medium | Low | Medium | High |
| Maintainability | Low (unused declarations) | Low (holds a role) | Medium | High |
| Scope Control | Low | Medium | Low (holds another use case's premise) | High |

For the definitions of the axes, see repository-wide/ADR-0101 (architecture-principles).

## What is deliberately given up

Tracking SLRs that services create in the Terraform state.

## Guarantee scope

- Guaranteed: the service name of the Config SLR is `config.amazonaws.com`. In the reference plan, the recorder's `role_arn` has the form of the Config SLR's ARN. `aws_iam_service_linked_role` is in `stateful_protection.protected_types`
- Not guaranteed: that creating the SLR succeeds in an account where the Config SLR already exists. That services create the SLRs whose ARN is not passed to an argument. Stopping the deletion and replacement of the SLR. The deletion and replacement of the SLR are seen only by the CI plan and apply of the `env` roots that call account-baseline and by the owner's local plan (`plan.stateful_protection`). The reference plan holds only creation, so it does not see them. The mock SLR ARN is handwritten, and no layer checks that it matches the form of the real provider's value

## Verification

- Unit Test: `recorder_per_region` in `internal/config-recorder/tests/` confirms the SLR's service name
- Policy Test (`make tf-policy`): `PLAN-ACB-02` checks the form of the recorder's `role_arn` in the reference plan. `conftest/plan/stateful_protection_test.rego` fails when the SLR type is removed from the declared `protected_types`. `PLAN-STATE-*` checks the deletion and replacement of the SLR in the CI's real plan (`plan.stateful_protection`)

## Consequences

In an account where the Config SLR already exists (for example, when Config was enabled by hand in the management account), confirm whether it exists before the apply.

## Conditions for revisiting

- When an account-baseline resource comes to need the ARN of another SLR as an argument
- When Config.1 stops checking the SLR
