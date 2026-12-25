# ADR-0002: Create the service-linked roles that workload root use cases presuppose in the identity root first

- Status: Accepted
- Date: 2026-11-25
- Scope: deployment-identity
- Related: repository-wide/ADR-0602, repository-wide/ADR-0604, repository-wide/ADR-0102, repository-wide/ADR-0204, repository-wide/ADR-0301, deployment-identity/ADR-0201, ops-notification/ADR-0201, account-baseline/ADR-0103

## Context

AWS creates Chatbot's service-linked role `AWSServiceRoleForAWSChatbot` (trusted entity `management.chatbot.amazonaws.com`) when the first Chatbot configuration is created (Chatbot Administrator Guide, "Service-linked role for performing operations on Amazon SNS topics and CloudWatch Logs"). In the management account, the apply role created this role and the Chatbot configuration one second apart. The configuration creation returned success, but the subscription to the Topic in the provider's region was not created (#472).

repository-wide/ADR-0602 decision 1 defines this kind of artifact as an account prerequisite artifact, and places it in the use case whose bootstrap artifacts the identity root holds (repository-wide/ADR-0604 decision 3). Each account's identity root calls this use case. A service-linked role that a use case creates in the same apply to pass its ARN to its own resource (the Config SLR of account-baseline/ADR-0103) is not such an artifact.

## Decision

1. This use case's `internal/service-linked-roles` holds Chatbot's service-linked role with `aws_iam_service_linked_role`. The apply-identity role creates it in the identity root apply, and in a new account the stage 4 apply creates it (repository-wide/ADR-0602 decisions 1 and 9). It is created only when the partition is `aws`. Chatbot's service-linked role is not available in AWS GovCloud (US) (the table on the same Administrator Guide page).
2. Do not take the set of services as input. This use case holds it as a fixed set (repository-wide/ADR-0204). When a workload root use case newly presupposes a service-linked role, add it to this decision and to `deployment_identity.apply_role.bootstrap.prerequisite_services` in `conftest/plan/decl.json`. A service whose creation stays with the apply role is also added separately to `deployment_identity.workload.service_linked_roles` (deployment-identity/ADR-0201 decision 14).
3. `description` is the same literal as the value AWS sets at creation. Do not attach tags. It carries `prevent_destroy`, and its type is a protection target of `plan.stateful_protection`. No role is granted the permission to delete it (deployment-identity/ADR-0201 decision 3). Only the apply-identity role is granted the permission to update the description, and the next apply returns a description a human changed in the console to the declared value. When it is removed from the use case, it is released with a `removed` block (`destroy = false`) and an allow declaration of `plan.stateful_protection` in that root.
4. A service-linked role that exists in an account before the identity root apply is brought in with an `import` block in that account's identity root, and is reconciled in plan before state is written (repository-wide/ADR-0602 decision 6). After the import apply, remove that `import` block. A newly set-up account has no entity to import, and if the block stays, the stage 2 plan fails.
5. deployment-identity/ADR-0201 decision 14 holds the reason for keeping `iam:CreateServiceLinkedRole` on the apply role and the condition for withdrawing it.
6. The service-linked roles of the declared services are placed only under this use case (`deployment-identity`, called by the identity root), and not under workload root use cases. A Policy Test (`plan.deployment_identity_apply_role`) checks this in every reference plan. While the apply role keeps Create, the creation permission alone cannot stop a workload root use case from creating them.

## Alternatives considered

### Option A: Call a new use case (for example `account-prerequisites`) from the identity root

A use case with one resource results. It requires adding a use case (repository-wide/ADR-0102 decisions 5 and 7) and adding a use case category to root-check. When the prerequisite service-linked roles increase, this option becomes the natural one (conditions for revisiting).

### Option B: Place it in account-baseline

It is a workload root use case, so in a new account it runs in the same apply as ops-notification, and the race of #472 remains. account-baseline/ADR-0103 decision 3 also says it does not hold it.

### Option C: ops-notification creates it itself

This is the race of #472 itself.

### Option D: A human creates it with the CLI

Artifacts that Terraform can create are not created with the CLI (repository-wide/ADR-0602 decision 5).

## Guarantee scope

- Guaranteed: the identity root plan in the aws partition has exactly one of this role, and in a partition other than aws it has none (Unit Test). Deleting, replacing or removing this role from management does not proceed to apply without an allow declaration (`plan.stateful_protection`). The service-linked roles of the declared services are absent from the reference plans of workload root use cases (Policy Test)
- Not guaranteed: detection of a role a human created before the identity root apply (the apply fails on the duplicate name). That a workload root use case's apply runs after the identity root apply (the workload root use case's data source fails it in plan). The plans of env roots (`make tf-policy` reads only reference plans)

## Verification

- Unit Test: `internal/service-linked-roles/tests/`
- Policy Test (`make tf-policy`): `plan.stateful_protection` (protection of the type), `plan.deployment_identity_apply_role` (the `service_linked` category of `PLAN-APPLY-02`, and the placement of decision 6)

## Conditions for revisiting

- When workload root use cases presuppose two or more service-linked roles (Option A)
- When AWS shows that creating the service-linked role at the same time as creating the Chatbot configuration does not lose the subscription
