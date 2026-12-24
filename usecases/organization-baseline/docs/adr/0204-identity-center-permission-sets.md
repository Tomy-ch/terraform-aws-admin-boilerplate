# ADR-0204: Hold IAM Identity Center permission sets as a closed list, and assign them by USER to the management account and by GROUP to members

- Status: Accepted
- Date: 2026-11-27
- Scope: organization-baseline
- Related: repository-wide/ADR-0207, repository-wide/ADR-0209, repository-wide/ADR-0301, repository-wide/ADR-0602, repository-wide/ADR-0604, organization-baseline/ADR-0001, organization-baseline/ADR-0101, organization-baseline/ADR-0201, deployment-identity/ADR-0201, security-tooling/ADR-0501

## Context

The normal human access path is IAM Identity Center (repository-wide/ADR-0301 (least-privilege-policy) decision 19). organization-baseline/ADR-0001 decided not to delegate the administration of Identity Center, to change permission sets and assignments only through Pull Requests and the management account's CI, and to make enabling the instance and choosing the identity source a human procedure.

repository-wide/ADR-0301 decision 10 allows attaching AWS managed policies to permission sets only for those on the closed list of a design record. Decision 19 of the same requires that the principals allowed `sts:AssumeRoot` in the management account be limited to the break-glass role and the `AdministratorAccess` permission set that refuses `sts:AssumeRoot` with an unconditional Deny. SCPs do not take effect in the management account, so this limit is applied on the IAM side.

This ADR decides which permission sets are held under which names, to whom and how they are assigned, and how the stages before Identity Center is enabled (bootstrap stages 1-5) pass. It has the following failure modes.

- A permission set's name is ForceNew in the Provider. Re-creating it re-creates the IAM roles of all assignments, and the suffix of the role ARNs changes (IAM Identity Center User Guide, "Referencing permission sets in resource policies")
- A mistake by a person holding `organization_admin` (`AdministratorAccess`) can rewrite the CI roles, the state Bucket Policy and the Key Policy of the state key
- Writing the IDs of assignment principals in the repository puts them in the public repository and in the CI logs
- A data source that reads the Identity Center instance fails the plan while no instance exists

## Decision

1. The permission sets are the six in the following closed list. Each permission set has only the one AWS managed policy in the table, attached only with `aws_ssoadmin_managed_policy_attachments_exclusive`. Customer managed policies, permissions boundaries and per-policy attachment resources are not used. Inline policies are placed only for the Deny of `organization_admin` (decision 3) and the `sts:AssumeRole` of `audit_reader` (decision 12). This table is the closed list of repository-wide/ADR-0301 decision 10.

   | Key | AWS managed policy | Assigned to | Session |
   | --- | --- | --- | --- |
   | `read_only` | `ReadOnlyAccess` | All accounts | 8 hours |
   | `terraform_plan` | `ReadOnlyAccess` | Accounts that hold a Terraform root | 1 hour |
   | `billing` | `job-function/Billing` | All accounts | 1 hour |
   | `support` | `AWSSupportAccess` | All accounts | 1 hour |
   | `organization_admin` | `AdministratorAccess` | The management account only | 1 hour |
   | `audit_reader` | `ReadOnlyAccess` | The security account only | 1 hour |

   Do not write relay state or description. Attach only the common single tag input and the ownership tag of deployment-identity/ADR-0201 decision 3 (key `<project>:permission-set-owner`, value `organization-baseline`) (repository-wide/ADR-0204 decision 5). The ownership tag is attached only to permission sets, with the provider alias `aws.permission_set_owner` that this use case puts in its public contract. The management account's CI can manage only permission sets that carry this tag.
2. A permission set's name is `<project>-<the key with _ replaced by ->`. To fit the longest, `<project>-organization-admin`, within Identity Center's limit of 32 characters, `project` is limited to 13 characters. This limit applies even while `identity_center` is null. The reason is that `project` is in the names of all resources and cannot be changed later when Identity Center is enabled.
3. Attach a Deny-only inline policy to the `organization_admin` permission set. It refuses `sts:AssumeRoot` (Resource `"*"`, no condition) and writes to the bootstrap components. The bootstrap components are the management account's CI roles and policies (`<project>-admin-ci-*`), the GitHub OIDC provider, the three Buckets for state, plan outputs and apply outputs and their objects, and the state key and the output key. Each Deny on the components puts only the read verbs (`Get*`, `List*`, `Describe*`) in `NotAction` per target. This lets reads through and also refuses new write Actions by default. The break-glass users, group and role are not refused. The reason is that the break-glass credentials are set up (docs/setup/organization-baseline.md 3.4) with `organization_admin`. Requests outside the regions in use (repository-wide/ADR-0209) are also refused. SCPs do not take effect in the management account, so this is written as one statement (Sid `DenyUnusedRegions`) with the same `NotAction` and region condition (`StringNotEquals aws:RequestedRegion`) as the members' SCP (organization-baseline/ADR-0101 decision 12), and it holds no SCP exception conditions (`ArnNotLike`, `Null`). This statement is the only Deny that holds a condition, and the only Deny whose `NotAction` goes beyond the read verbs. Denies are added only to `organization_admin`, and not to `read_only`, `terraform_plan`, `billing`, `support` and `audit_reader`, which create no resources (writes by `billing` and `support` are to global services in that `NotAction`). This Deny stops mistakes, and is not a boundary (Guarantee scope).

   The Deny on the CI roles and policies is written with the pattern `<project>-admin-ci-*` instead of enumerating ARNs (the proviso of repository-wide/ADR-0301 decision 11). Its record is as follows.
   - Check that the ARNs to cover fall within the pattern: `plan.organization_baseline_access` (`PLAN-IDC-03`) checks that each `<kind>/<path><name>` of the IAM roles, customer managed policies and OIDC provider under the declaration `deployment_identity.module` in the deployment-identity reference plan matches one of the ARNs the Deny names
   - What the pattern matches beyond the ARNs to cover: all IAM roles and customer managed policies in the management account whose names start with `<project>-admin-ci-` and whose path is `/`. Even a principal that deployment-identity does not create cannot be written from `organization_admin` if it has such a name
   - Reason for not enumerating: deployment-identity holds the CI roles and policies, and each addition would require fixing this ADR's Deny in the same change. A gap in the enumeration becomes a hole in the Deny, while an excess of the pattern only refuses extra writes
4. Assign by USER to the management account and by GROUP to member accounts. Assign `organization_admin` only to USERs in the management account. For the management account, adopt "Assign users only (not groups) to permission sets in the management account" of the IAM Identity Center User Guide, and adopt "Assign permission sets to groups rather than individual users" of Well-Architected FND02-BP03 only for members. The reason is to prevent the people who enter the management account from being increased by a change of group membership (outside Terraform).
5. The input `identity_center` is null before Identity Center is enabled (bootstrap stages 1-5), and while it is null, permission sets, attachments, assignments and the instance data source are not created. The reason is that the organization's instance can be enabled only after the organization exists, and the data source's count check would fail the stage 4 plan. When it is not null, a postcondition of the data source confirms that exactly one instance exists in the provider's region.
6. Put `prevent_destroy` on the permission sets, and list them in `stateful_protection.protected_types` of `conftest/plan/decl.json`. Do not give the management account's CI role permission to delete permission sets (deployment-identity/ADR-0201). Assignments are not made a protected type. Instead, an input check enforces that `identity_center.management_assignments` holds one or more `organization_admin` assignments. The reason is that a declaration of a protection permit is then not needed each time people change, and a plan that removes the last administrator's assignment fails before the plan.
7. Use the `read_only` permission set as the daily entry point on a person's own machine. `organization_admin` is not made the daily entry point. `terraform_plan` is the reader of plan and apply outputs (state-backend/ADR-0201 decision 10), so it is not kept on the daily terminal. Create a temporary profile only when reading the full text, and remove it after reading. docs/setup/organization-baseline.md 3.12 holds the procedure. A change that renames `terraform_plan` fixes, in the same change, the name the identity root passes to the `state-backend` input `output_reader_permission_set_name` and the name the security workload root passes to the `security-tooling` input `dlq_reader_permission_set_name`. If they are not fixed, the reader matches no one.
8. Assignment principals are written in inputs and resource addresses by a label a human assigns (a short identifier starting with a lowercase letter; a person's name and email are not used). Identity Store user IDs and group IDs are read from the management account's SSM String parameter `/<project>/organization-baseline/identity-center-principals` (a JSON object; for each of `users` and `groups`, from label to ID). This is the same path as the parameter of member account emails. Postconditions of the data source confirm the parameter's shape, the shape of each ID in `users` and `groups` (the shape the Provider imposes on `principal_id`), that no label is in both `users` and `groups`, and that the labels assignments name exist. If the same label were allowed in both, an error in one ID would be hidden by the other. Users and groups are not held in Terraform (`aws_identitystore_*` is not used).
9. Create assignments after the inline policy and the exclusive attachment of the managed policy (`depends_on`). The reason is to never have a moment where the IAM role that an `organization_admin` assignment creates lacks the `sts:AssumeRoot` Deny.
10. Deviate from "Dedicated permission sets for the management account" of the IAM Identity Center User Guide (the record of repository-wide/ADR-0207 (default-value-policy) decision 11).
    - Recommendation departed from: create permission sets dedicated to the management account, separate from the member accounts' permission sets
    - Reason: the User Guide's reason is that a delegated administrator cannot change the management account's permission sets. This configuration does not delegate the administration of Identity Center (organization-baseline/ADR-0001 decision 2), so only the management account's CI can change the management account's permission sets, and that reason does not apply
    - Impact: a change to a permission set reaches all accounts it is assigned to at once
    - Alternative: add four for the management account (`read_only` and so on), making nine
    - Conditions for revisiting: when the administration of Identity Center is delegated (the same as the conditions for revisiting of organization-baseline/ADR-0001)
11. The creation of permission sets references the input `identity_center_manage_role_arn` (the deployment-identity output `identity_center_manage_role_arn`), and happens after its value is determined. That output is determined after the policy holding IAM Identity Center writes and reads (`-governance-3` of deployment-identity/ADR-0201 decision 7) is attached to the management account's CI apply-identity role. A change that moves `identity_center` from null puts that attachment and the creation of permission sets in one apply, so without this ordering the creation runs before the attachment and is refused. Existing permission sets without the ownership tag cannot be managed by CI. So before the change that limits CI's permissions by the ownership tag is applied to the management account, a human attaches the ownership tag to those permission sets. docs/setup/organization-baseline.md holds the procedure. When `identity_center` is not null, this input cannot be null.

12. Attach to the `audit_reader` permission set an inline policy that allows only `sts:AssumeRole` on the security account's investigation role (`<project>-security-sec-audit-reader`; security-tooling/ADR-0501), with the Resource an exact match of that role's ARN and no condition. `ReadOnlyAccess` does not include `sts:AssumeRole`. The role's ARN is built from the `security` ID in the member account mapping and the role name in security-tooling's public contract. This role is the only principal that can read the vault's evidence, and the assignments of this permission set decide who can assume it. `audit_reader` is assigned only by GROUP to the security account, and an input check enforces it. A change that renames the permission set fixes, in the same change, the name the security workload root passes to the `security-tooling` input `audit_reader_permission_set_name`. If it is not fixed, the role's trust matches no one.

## Alternatives considered

### Option A: Hold users and groups in Terraform

They are held with `aws_identitystore_user` and `aws_identitystore_group`. User names and emails appear in the repository, and the CI role needs identitystore writes. When moving to an external IdP, SCIM and Terraform write over each other in the same directory.

### Option B: Hold permission sets dedicated to the management account

The alternative of decision 10. In a configuration that does not delegate, nothing is gained, and the types of permission sets and assignments increase.

### Option C: Limit the Deny of `organization_admin` to `sts:AssumeRoot` only

It does not stop mistaken rewrites of the bootstrap components. A mistaken change to the CI role's trust condition or the state Key Policy stops the CI path itself.

### Option D: Make assignments a protected type

A declaration of a protection permit is needed each time people change. Re-creating an assignment re-creates the role, but as long as the permission set's name does not change, the role's name and ARN shape are kept.

### Option E: Attach managed policies with per-attachment resources

`aws_ssoadmin_managed_policy_attachment` does not remove out-of-band attachments. Permission sets do not disappear because of `prevent_destroy`, so there is no need to protect the attachments by destroy ordering either.

### Evaluation

| Axis | Option A | Option B | Option C | Option D | Option E | Adopted |
| --- | --- | --- | --- | --- | --- | --- |
| Security | Medium (IDs and names appear) | Medium | Low (components can be changed by mistake) | Medium | Low (out-of-band attachments remain) | Medium (the Deny prevents mistakes and is not a boundary) |
| Testability | Medium | Medium | High | Medium | Medium | High (Unit Test and `PLAN-IDC-*`) |
| Contract Clarity | Low | Medium | Medium | Medium | Medium | High (a closed list and labels) |
| Maintainability | Low (writes over the IdP) | Low | High | Low (a declaration per change of people) | Medium | High |
| Scope Control | Low | Low | High | Medium | Medium | High |

For the definitions of the axes, see repository-wide/ADR-0101 (architecture-principles).

## What is deliberately given up

- Users changing the list and content of permission sets through inputs
- Entering the management account by group
- Permission sets dedicated to the management account (decision 10)
- Fixing the bootstrap components with `organization_admin`. They are fixed by the CI path or the break-glass role (repository-wide/ADR-0602 decision 9)

## Guarantee scope

- Guaranteed: the permission sets are the six of decision 1, with names and sessions as in decisions 1 and 2, and each permission set has only the AWS managed policy of decision 1 attached exclusively, with no other attachment resources. Inline policies exist only on the permission set that attaches `AdministratorAccess` and on `audit_reader`. The inline policy of the permission set that attaches `AdministratorAccess` is Deny only, and holds the `sts:AssumeRoot` Deny with Resource `"*"` and no condition, the Deny on writes to the components of decision 3, and exactly one Deny on requests outside the regions in use (Sid `DenyUnusedRegions`). The Denies other than that statement hold no condition, and their `NotAction` is only the read verbs. The Deny on requests outside the regions in use is a Deny with Resource `"*"` whose keys are only Sid, Effect, NotAction, Resource and Condition. Its `NotAction` matches the declaration (the list of organization-baseline/ADR-0101 decision 12; the same declaration as the members' SCP) down to the count, and its condition is only that `aws:RequestedRegion` is outside the declared regions in use. The Deny on writes to the components has a shape with neither a condition nor `Action`, and there is no Deny of any other shape that names the components. The management account's CI roles, policies and OIDC provider fall within the Deny's ARNs (the pattern check of decision 3). The assignments of the permission set that attaches `AdministratorAccess` are only USERs in the management account, and there is at least one. The assignments to the management account are only USERs, and the assignments to member accounts are only GROUPs. The inline policy of `audit_reader` is exactly one Allow statement for `sts:AssumeRole` without conditions, whose Resource is the single `arn:<partition>:iam::<account-of-that-permission-set-assignment>:role/<project>-security-sec-audit-reader`, and that permission set's assignments are only GROUPs to one member account. The judgment is made by the attached policy, not by the permission set's key (Unit Test and `PLAN-IDC-*` of `plan.organization_baseline_access`)
- Not guaranteed: that the inline Deny of `organization_admin` stops a person holding `AdministratorAccess`. That person can get past it by creating a new IAM principal and granting it permissions, and SCPs do not take effect in the management account. For the same reason, it is also not guaranteed that the break-glass role remains the only principal that can call `sts:AssumeRoot` in the management account (the guarantee scope of organization-baseline/ADR-0001)
- Not guaranteed: stopping the management account's break-glass, root and CI roles from operating outside the regions in use (outside the permission sets). That the Deny of `organization_admin` refuses, outside the regions in use, the Actions in the `NotAction` of ADR-0101 decision 12 (global services, `config:*`, `kms:*`, `chatbot:*` and others). That the copy of the regions in use (`decl.json`) matches the regions of the live environment's providers (Policy Test compares it only with the reference plan)
- Not guaranteed: that `PLAN-IDC-*` applies to the env's real plan. It applies only up to the shape of the documents in the reference mock plan. In the real plan, `plan.stateful_protection` fails the deletion, replacement and removal from management of permission sets
- Not guaranteed: stopping a person holding `organization_admin` from changing the users, groups and membership of the Identity Center directory, and the default settings of identity source, MFA and sessions (outside Terraform; drift is not seen in the plan). That MFA is "every sign-in" (the Provider has no resource for it; a human procedure)
- Not guaranteed: the counterparts of assignments. The parameter `/<project>/organization-baseline/identity-center-principals` holds the mapping from labels to IDs, so a principal that can write it decides to whom `organization_admin` is assigned. The management account's CI role has no Allow for writing this parameter, and the apply role and the permissions boundary refuse writing it with a Deny (deployment-identity/ADR-0201). The remaining writers are the management account's administrators (`organization_admin` and the break-glass role). The management account's apply-identity role can also write it if it rewrites the versions of the policies attached to itself (deployment-identity/ADR-0201 decision 6). That change is stopped only by the review of the release line and promotion Pull Requests. Postconditions confirm the parameter's shape and that the labels exist, but do not confirm that an ID points to the right person
- Not guaranteed: hiding principal IDs from the plan and the state. The IDs enter the plan JSON and the state in plain text. Both are placed only in encrypted Buckets. Only labels appear in the repository, resource addresses and public logs

## Verification

- Unit Test: `internal/access/tests/access.tftest.hcl` pins the list, names and sessions of permission sets, the exclusive attachments, the exact match of the inline policy statements and their length at the input boundary, and the kinds and targets of assignments. It also pins that the plan fails when the number of instances is not one, when the parameter's shape differs, when `users` and `groups` have the same label, when a label is missing, for an account not in the mapping, and when the assignments to the management account are empty. It also pins the exact match of the `audit_reader` inline policy statement, and that the plan fails for an assignment outside security. `tests/validation.tftest.hcl` pins the input checks (decisions 1, 2, 4, 6 and 8), and `tests/contract.tftest.hcl` pins the output `identity_center_instance_arn`
- Policy Test: `conftest/plan/organization_baseline_access.rego` (`PLAN-IDC-*`). `PLAN-IDC-05` checks the shape of the Deny on requests outside the regions in use, and `PLAN-IDC-06` checks the shape of the `audit_reader` inline policy and its assignment targets. The protection of decision 6 is `plan.stateful_protection`
- Decision 9: `conftest/hcl/resource_order/decl.json` checks the `depends_on` of assignments in the HCL source (`make resource-order-check`)
- Decision 7: there is no mechanical check. The text of the runbook (docs/setup/organization-baseline.md 3.12) keeps it
- Live environment: after promotion, a human confirms that they can enter from the AWS access portal, that `sts:AssumeRoot` from `organization_admin` is refused, and that the next CI plan shows no changes. docs/setup/organization-baseline.md holds the procedure

## Consequences

The management account's CI apply-identity role needs the permission to create and update permission sets, attachments, inline policies and assignments, and the permission to write to the IAM roles that Identity Center creates with the caller's credentials for assignments to the management account. The plan role needs the permission to read them and to read the parameter. Those are permissions of `deployment-identity`, and deployment-identity/ADR-0201 decides them.

After enabling Identity Center, a human creates users and groups in the directory, places the label-ID pairs in the parameter, and then opens the Pull Request that sets `identity_center`.

## Conditions for revisiting

- The conditions for revisiting of decision 10
- When two or more people enter the management account and assigning by group becomes necessary
- When there is a request to add to the list of permission sets (a change to the list is a change to this ADR)
- When the Provider gains a resource that holds Identity Center configuration (such as MFA)
