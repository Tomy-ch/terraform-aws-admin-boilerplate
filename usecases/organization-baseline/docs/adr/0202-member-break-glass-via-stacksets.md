# ADR-0202: Distribute the member accounts' break-glass role with a service-managed StackSet

- Status: Accepted
- Date: 2026-11-20
- Scope: organization-baseline
- Related: repository-wide/ADR-0207, repository-wide/ADR-0301, repository-wide/ADR-0602, organization-baseline/ADR-0001, organization-baseline/ADR-0101, organization-baseline/ADR-0201, deployment-identity/ADR-0201

## Context

repository-wide/ADR-0301 (least-privilege-policy) decision 19 decides to place a break-glass role in every account and to limit its trust condition to the management account's break-glass users and MFA. organization-baseline/ADR-0201 decided the management account side, and left how the role is placed in member accounts to the change that distributes it.

Member accounts are created after this use case creates the organization. The management account's identity root holds a provider that reaches a member account only during that account's bootstrap (repository-wide/ADR-0604 decision 6). The break-glass role is needed in every member account outside the bootstrap too.

Well-Architected (the 2026-11-16 edition) FND05-BP02 recommends distributing the member accounts' break-glass role with CloudFormation StackSets and refusing changes to that role with an SCP. Security Hub FSBP CloudFormation.4 requires that a stack has a service role attached, and always marks stacks created by a service-managed StackSet as FAILED (the original text of the control's documentation).

A service-managed StackSet can be created only after trusted access to the organization is activated on the CloudFormation side. In member accounts, a service-linked role (`AWSServiceRoleForCloudFormationStackSetsOrgMember`) and a service role that runs the template (`stacksets-exec-*`) are created. The service-linked role is not subject to SCPs, and `stacksets-exec-*` is subject to SCPs (the CloudFormation User Guide, "Activate trusted access with AWS Organizations").

## Decision

1. Distribute the member accounts' break-glass role with a CloudFormation StackSet in the management account (permission model `SERVICE_MANAGED`). Enable automatic deployment so the role is placed in newly created accounts too. When an account leaves the organization, do not retain the stack. Enable managed execution, so that when automatic deployment and an update operation overlap, the later operation waits instead of failing.
2. The target of the stack instances is the organization's Root, and the region is only the provider's region. StackSets does not place a stack in the management account. organization-baseline/ADR-0201 decision 4 holds the management account's role.
3. The StackSet's name is the same as the break-glass role's name. `deployment-identity` builds this name from the role ARN in `break_glass_arns` and limits the Resource of the apply-identity role's permissions with it (deployment-identity/ADR-0201 decisions 3 and 4).
4. The template holds exactly one `AWS::IAM::Role`. Its name, path, session length, trust condition and managed policy (`AdministratorAccess` only) are the same as those of the management account's break-glass role. The trust condition is limited to the ARNs of the management account's break-glass users (built from path and name) and `aws:MultiFactorAuthPresent`. It holds no inline policy and no tags.
5. The `protect-governance-roles` SCP makes the `stacksets-exec-*` role an exception by `aws:PrincipalArn`. Without the exception, the StackSet cannot create the role in members. Only the StackSets execution role is excepted, and changes to the break-glass role are refused to every other principal. The exception matches by role name, so the same SCP refuses the creation and modification of `stacksets-exec-*` roles to every principal. The role is created by the service-linked role, which is not subject to SCPs.
6. Put `prevent_destroy` on the StackSet and the stack instances, and list them in `stateful_protection.protected_types`. Do not give the CI apply-identity role permission to delete them (deployment-identity/ADR-0201).
7. A human activates trusted access to the organization (`ActivateOrganizationsAccess`) in the console. It is not activated with the Organizations API; it is activated on the CloudFormation side (organization-baseline/ADR-0001 decision 5). `docs/setup/organization-baseline.md` holds the procedure. In a new management account where the creation of the organization and the creation of the StackSet are in the same apply, that apply stops at the creation of the StackSet. After the human activates trusted access, the apply is rerun.
8. Deviate from FSBP CloudFormation.4 (the record of repository-wide/ADR-0207 decision 11).
   - Recommendation departed from: FSBP CloudFormation.4 (a stack has a service role attached)
   - Reason: stacks created by a service-managed StackSet cannot hold a service role. The control's documentation states that such stacks are always FAILED
   - Use case constraint: the management account's identity root holds a provider that reaches a member account only during that account's bootstrap (repository-wide/ADR-0604 decision 6). The break-glass role is needed in every member account outside the bootstrap too, so it is placed by a StackSet in the management account
   - Impact: for security, the break-glass stack becomes CloudFormation.4 FAILED in every member account (this use case does not suppress it in Security Hub. The change that owns the suppression of findings decides it). The stack's permissions are held by the StackSets execution role, not by a CloudFormation service role. There is no impact on availability or cost
   - Alternative: create the role with providers outside the management account (an alias per member). The reason it is not taken is in "Alternatives considered"
   - Conditions for revisiting: when service-managed StackSets stacks become able to hold a service role. When it is decided that this root holds providers reaching member accounts outside the bootstrap too

## Why native integration cannot solve it

It is solved by a native integration, and holds no code. AWS StackSets distributes the role to members, and the template is a declaration of logical resources that only declares one `AWS::IAM::Role` (repository-wide/ADR-0103 decision 4). `aws_cloudformation_stack_set` is a type that can embed Lambda code in its template, so by type classification it counts as in-infrastructure code (decision 9 of the same) and is on the allow list. `PLAN-BG-05` checks that the template holds no code.

## Inputs and outputs

- Inputs: the break-glass role's name and path, the ARNs of the management account's break-glass users (built from path and name), the partition
- Outputs: one IAM role in each member account

## Failure handling

When the creation or update of a stack instance fails, the Terraform apply stops on the failure of the StackSet operation (the AWS Provider's `aws_cloudformation_stack_instances` waits for the operation to complete). When the creation API is refused, the resource does not enter the state. When the API succeeds and the operation fails, the resource stays in the state as tainted, and the next plan demands re-creation and stops on `prevent_destroy`. The StackSet and the stack instances are created by the stage 4 apply of a new management account. A management account that already has an organization is unsupported, and automatic deployment handles deployment to accounts added later. Therefore, the apply that can leave a tainted resource is that apply. The stage 4 operator can write to the state until the first change of stage 5 (state-backend/ADR-0104 decision 7). After fixing the cause, remove the taint, redistribute to the failed accounts by sending a StackSet update with the same template, and redo stage 4. CI applies after stage 5 do not create these, so a creation failure does not leave a tainted resource. If a tainted resource remains, the human does not rerun; they record the reason for the failure and return it to the owner. When the request is refused because of IAM propagation delay, rerun the failed job. When it is refused for lack of permissions, promote the change that fixes the permissions, and create the resource in the same apply. `docs/setup/organization-baseline.md` holds the procedure.

## Why business requirement changes do not require modification

The content is only the emergency access path for when Identity Center cannot be used (repository-wide/ADR-0301 decision 19), and holds neither business data nor business decisions.

## Alternatives considered

### Option A: Create the role with a provider alias per member

The management account's identity root holds, per member, a provider that assumes `OrganizationAccountAccessRole`. Each time an account is added, a provider and a module call are added. The `deny-bootstrap-role` SCP refuses `OrganizationAccountAccessRole` after the bootstrap, so changes after the bootstrap do not go through. This shape does not deviate from CloudFormation.4.

### Option B: A human creates the role in the account bootstrap procedure

Human procedures increase, and the role's content leaves the declaration. Drift of the content cannot be checked with Policy.

### Evaluation

| Axis | Option A | Option B | Adopted |
| --- | --- | --- | --- |
| Security | Medium (the management account's CI keeps using the members' bootstrap role) | Low (outside the declaration) | Medium (a StackSet update reaches every member. The not-guaranteed item of deployment-identity/ADR-0201) |
| Testability | Medium | Low | High (the template is checked by Unit Test and Policy Test) |
| Contract Clarity | Medium | Low | High |
| Maintainability | Low (a provider per account) | Low | High (placed automatically in new accounts) |
| Scope Control | Medium | Low | High |

For the definitions of the axes, see repository-wide/ADR-0101 (architecture-principles).

## What is deliberately given up

- Seeing drift of the member accounts' break-glass role in the Terraform plan. It is within the range of StackSets drift detection, and `protect-governance-roles` refuses the change itself
- Conforming to FSBP CloudFormation.4 (decision 8)

## Guarantee scope

- Guaranteed: the StackSet is service-managed with automatic deployment, and the template holds only one role, identical to the management account's break-glass role (Unit Test and `PLAN-BG-05` of `plan.organization_baseline_break_glass`). `protect-governance-roles` excepts only `stacksets-exec-*`, and refuses the creation and modification of roles with that name to every principal (`PLAN-ORG-06`)
- Not guaranteed: that the stack instance actually becomes `CURRENT` in every member account (a human check; the runbook holds it). That the role has not been changed after it was created in a member (this relies on `protect-governance-roles` and StackSets drift detection). That the path by which StackSets creates and changes the `stacksets-exec-*` role is the service-linked role, which is not subject to SCPs (this relies on the AWS documentation. After a member account is created, a human confirms it by the stack instance becoming `CURRENT`)

## Verification

- Unit Test: `internal/break-glass/tests/break-glass.tftest.hcl` pins the StackSet's settings and template, the target of the stack instances, and that the member role is the same as the management account's role. `internal/organization/tests/organization.tftest.hcl` pins the exception of `protect-governance-roles`
- Policy Test: `conftest/plan/organization_baseline_break_glass.rego` (`PLAN-BG-05`), `conftest/plan/organization_baseline_scp.rego` (`PLAN-ORG-06`)
- Live environment: after a member account is created, a human confirms the state of the stack instance and that the member's break-glass role can be assumed. `docs/setup/organization-baseline.md` holds the procedure

## Consequences

One StackSet is added to the management account, and one stack is placed per member account. The management account's CI apply-identity role holds the permission to create and update this StackSet (deployment-identity/ADR-0201).

## Conditions for revisiting

- Any of the conditions for revisiting of decision 8
- When it is decided to create a dedicated emergency account (the same as the conditions for revisiting of organization-baseline/ADR-0201)
