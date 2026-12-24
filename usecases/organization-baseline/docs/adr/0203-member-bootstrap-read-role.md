# ADR-0203: Use a read role distributed by a StackSet for the plan of member account bootstrap

- Status: Accepted
- Date: 2026-11-25
- Scope: organization-baseline
- Related: repository-wide/ADR-0207, repository-wide/ADR-0301, repository-wide/ADR-0602, repository-wide/ADR-0604, organization-baseline/ADR-0001, organization-baseline/ADR-0101, organization-baseline/ADR-0202, deployment-identity/ADR-0201

## Context

repository-wide/ADR-0604 decision 6 decides the following for the bootstrap of a member account. The apply of the management account's identity root is done by the apply-identity role assuming that account's `OrganizationAccountAccessRole`. The plan is done by the plan role assuming a bootstrap read role placed only in that account. The read role is distributed from the management account as a governance component (repository-wide/ADR-0602 decision 1). The plan role is not allowed to assume `OrganizationAccountAccessRole` because the job that runs Pull Request code would become the member's administrator during the bootstrap (repository-wide/ADR-0602 decision 13).

This ADR decides how this use case distributes that read role, what it allows, and how it is closed outside the bootstrap.

Creating the read role on the member side with Terraform first does not work. The plan of the Pull Request that creates that role itself needs a provider that reaches the member. The management account's identity root holds a provider that reaches a member only during that account's bootstrap (repository-wide/ADR-0604 decision 6). The read role is needed before that provider, so it is placed by a StackSet in the management account (organization-baseline/ADR-0202).

## Decision

1. Distribute the read role `<project>-bootstrap-read` (path `/bootstrap/`), used for the plan of member account bootstrap, to every member account with a CloudFormation StackSet in the management account (permission model `SERVICE_MANAGED`). Enable automatic deployment, and do not retain the stack when an account leaves the organization. Enable managed execution. The target of the stack instances is the organization's Root, and the region is only the provider's region. The StackSet's name is the same as the role's name.
2. Do not co-locate it with the break-glass StackSet (organization-baseline/ADR-0202). The reason is that the role's lifetime and its treatment outside the bootstrap (decision 5) differ.
3. The trust condition sets the Principal to the management account's root, and limits `aws:PrincipalArn` to the ARN of the management account's plan role with `ArnEquals`. Do not write the role ARN directly in the Principal. The reason is that when the role is re-created, the unique ID IAM stored drifts and the trust breaks. The plan role's ARN is received through the typed input `bootstrap_read_principal_arn` (repository-wide/ADR-0301 decision 18).
4. The permissions enumerate, in one inline policy, only the S3, KMS and IAM read Actions needed for the refresh of the member's `state-backend` and `deployment-identity`, and the read Actions for the provisioning contract parameter defined below (repository-wide/ADR-0301 decision 8). Do not grant state objects (`s3:GetObject`), cryptographic operations on keys, or reading secret values. The Resource is limited to components of the account where the role is placed. The scope and its grounds, including the treatment of Actions without resource-level permissions, are defined below (repository-wide/ADR-0301 decisions 9 and 11).

   - S3 Buckets use the prefix pattern `<project>-*-{tfstate,tfplan,tfapply}-<アカウント ID>-*`. The env token sits in the middle of the Bucket name, and one template is distributed to every member, so the env cannot be named. The pattern is limited by the leading project token and the ID of the account where the role is placed.
   - KMS keys use `key/*`. The key ID is not fixed until the key is created, and the template cannot reference it. Only reading the key's settings (`DescribeKey`, `GetKeyPolicy`, `GetKeyRotationStatus`, `ListResourceTags`) is granted, with no cryptographic operations.
   - `kms:ListAliases` has no resource-level permissions, so its Resource is `"*"` (Service Authorization Reference).
   - The IAM CI roles and policies use the prefix pattern `<project>-*-ci-*`. As with S3, the reason is that the env cannot be named. The OIDC provider uses a fixed ARN.
   - The Chatbot service-linked role, an account-prerequisite component that `deployment-identity` creates, uses a fixed ARN (`role/aws-service-role/management.chatbot.amazonaws.com/AWSServiceRoleForAWSChatbot`) (deployment-identity/ADR-0002). Only `iam:GetRole` is granted.
   - For the provisioning contract (repository-wide/ADR-0605 decision 8, deployment-identity/ADR-0003 decision 6), grant `ssm:GetParameter` and `ssm:ListTagsForResource`, limited to the full ARN of `parameter/<project>/deployment-identity/service-contract` in the partition, region and account where the role is placed. Put `ssm:DescribeParameters` in a separate statement with Resource `"*"`, and limit `aws:RequestedRegion` with `StringEquals` to the region of the provider that places the contract.

   Of the management account's plan role's reads, the role holds all of them except the Actions that apply only to management account components (the organization, the break-glass users and group, StackSets, the management account's SSM parameters, the password policy, and the IAM Identity Center instance, permission sets and assignments) and the Actions that apply only to state objects and plan outputs. The excluded Actions are declared, each paired with its reason, in `organization_baseline.bootstrap_read.management_only_actions` of `conftest/plan/decl.json`. Of the Actions also used for management account parameters, those needed for the member's provisioning contract are not excluded, and are granted within the scope above.

   In addition, for each ARN of a component of the member's `state-backend` and `deployment-identity`, allow on that ARN the reads that the member's `deployment-identity` plan role (its inline policy and the customer managed policies attached to it) allows with the Resource limited to that ARN, other than the excluded Actions. The needed reads are not enumerated separately per type; they are derived from the plan role's documents.
5. Close the role outside the bootstrap. `deny-bootstrap-role` refuses the use of both `OrganizationAccountAccessRole` and this role. `protect-governance-roles` refuses changes to this role by any principal other than the StackSets execution role (`stacksets-exec-*`) (the same exception as organization-baseline/ADR-0202 decision 5). This use case holds only the refusal on the member side. On the management account side, `deployment-identity` decides which accounts the assumption of this role is allowed for (deployment-identity/ADR-0201 decision 22).
6. Put `prevent_destroy` on the StackSet and the stack instances, and list them in `stateful_protection.protected_types`.
7. Deviate from FSBP CloudFormation.4 (the record of repository-wide/ADR-0207 decision 11).
   - Recommendation departed from: FSBP CloudFormation.4 (a stack has a service role attached)
   - Reason: stacks created by a service-managed StackSet cannot hold a service role (the same as organization-baseline/ADR-0202 decision 8)
   - Use case constraint: the management account's identity root holds a provider that reaches a member account only during that account's bootstrap (repository-wide/ADR-0604 decision 6). The read role is needed before that provider, so it is placed by a StackSet in the management account
   - Impact: for security, this stack also becomes CloudFormation.4 FAILED in every member account. This use case does not suppress it. There is no impact on availability or cost
   - Alternative: create the role with a provider alias per member. It cannot resolve the bootstrap cycle (Context)
   - Conditions for revisiting: when service-managed StackSets stacks become able to hold a service role. When it is decided that this root holds providers reaching member accounts outside the bootstrap too

## Why native integration cannot solve it

It is solved by a native integration, and holds no code. AWS StackSets distributes the role to members, and the template only declares one `AWS::IAM::Role` (repository-wide/ADR-0103 decision 4).

## Inputs and outputs

- Inputs: the role's name and path, the project token, the ARN of the management account role allowed to assume it, the ID of the organization's Root
- Outputs: one IAM role in each member account

## Failure handling

The same as "Failure handling" of organization-baseline/ADR-0202. `docs/setup/organization-baseline.md` holds the procedure. When read Actions are missing, the bootstrap plan fails with `AccessDenied`. It does not extend to writes.

## Why business requirement changes do not require modification

The content is only reading the member's bootstrap components, and holds neither business data nor business decisions.

## Alternatives considered

### Option A: Allow the plan role to assume `OrganizationAccountAccessRole`

The job that runs Pull Request code becomes the member's administrator during the bootstrap. It weakens repository-wide/ADR-0602 decision 13.

### Option B: Require SourceIdentity in the trust condition of `OrganizationAccountAccessRole`, and refuse writes with the member's SCP

A change to the trust condition cannot be planned unless the plan of that change itself can assume the role. To cut the cycle, a human must rewrite the trust condition by hand in each member, which is a direct change outside the change path.

### Option C: Create the member's read role with Terraform first

The plan of the Pull Request that creates it needs a provider that reaches the member. The cycle only shifts by one step.

### Evaluation

| Axis | Option A | Option B | Option C | Adopted |
| --- | --- | --- | --- | --- |
| Security | Low (the plan becomes an administrator) | Medium | Medium | High (read only. Outside the bootstrap, the SCP closes it) |
| Testability | Medium | Low (manual work in between) | Low (does not work) | High (the template is checked by Unit Test and Policy Test) |
| Contract Clarity | Medium | Low | Low | High |
| Maintainability | Medium | Low | Low | Medium (when the plan role's reads increase, this increases too. Policy Test reports it) |
| Scope Control | Medium | Low | Low | High |

For the definitions of the axes, see repository-wide/ADR-0101 (architecture-principles).

## What is deliberately given up

- The bootstrap plan reading state objects. During the bootstrap, the state of the member's components is in the management account's state Bucket
- Conforming to FSBP CloudFormation.4 (decision 7)

## Guarantee scope

- Guaranteed: the StackSet is service-managed, deploys automatically and places stacks at the Root. The template holds only one role with one inline policy. The trust condition is limited to the management account's root and the ARN of the management account's plan role. The inline policy holds only the Allows for S3, KMS and IAM read Actions without wildcards, for `ssm:GetParameter` and `ssm:ListTagsForResource` on the full ARN of the provisioning contract parameter, and for `ssm:DescribeParameters` with `aws:RequestedRegion` limited. The Resource is limited to the account where the role is placed (except `kms:ListAliases` and `ssm:DescribeParameters`), and state objects and cryptographic operations on keys are not included. Of the management account's plan role's reads, the role holds all of them other than those excluded by the declaration. For each ARN of a component (a resource whose class in `deployment_identity.apply_role.bootstrap` is `target`, `key` or `service_linked`) of the member-shaped instance placed in the reference plan (env `security`), this role allows on that ARN, in the stack instance's region and that instance's account, the reads that the instance's plan role allows with the Resource limited to that ARN, other than those excluded by the declaration. `deny-bootstrap-role` refuses the use of this role, and `protect-governance-roles` refuses changes to this role (Unit Test and `PLAN-BR-*` of `plan.organization_baseline_bootstrap_read`)
- Not guaranteed: that the bootstrap plan actually passes without `AccessDenied` with the enumerated reads (confirmed by the CI plan of the first bootstrap). That the stack instance becomes `CURRENT` in every member (a human check; the runbook holds it). That this role holds the reads the member's plan role itself lacks (they surface only in a plan after the resource has entered the state) and the reads allowed with Resource `"*"`. That the Resource patterns match components that do not appear in the reference member instance and components with the name of an env other than `security` (the patterns put `*` at the env position, and Unit Test pins the template's statements)

## Verification

- Unit Test: `internal/bootstrap-access/tests/bootstrap-access.tftest.hcl` pins the StackSet's settings, the template, the trust condition and the read-only inline policy. `internal/organization/tests/organization.tftest.hcl` pins the statements of `deny-bootstrap-role` and `protect-governance-roles`
- Policy Test: `conftest/plan/organization_baseline_bootstrap_read.rego` (`PLAN-BR-*`). The coverage of component ARNs (`PLAN-BR-07`) is checked on the member-shaped instances placed in the references of `state-backend` and `deployment-identity`
- Live environment: the first CI plan of the bootstrap passes without `AccessDenied`. A human confirms the state of the stack instances. `docs/setup/organization-baseline.md` holds the procedure

## Consequences

One StackSet is added to the management account, and one stack is placed per member account. The management account's CI apply-identity role needs the permission to create and update this StackSet, and the plan role needs the permission to read it and to assume this role. Those are permissions of `deployment-identity`, and deployment-identity/ADR-0201 decisions 7 and 22 decide them.

## Conditions for revisiting

- Any of the conditions for revisiting of decision 7
- When it is decided to perform member bootstrap outside the management account's identity root
