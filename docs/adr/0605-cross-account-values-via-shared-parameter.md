# ADR-0605: Define how identifiers cross accounts and how handed-over values pass between repositories in one account

- Status: Accepted
- Date: 2026-11-27
- Scope: repository-wide
- Related: ADR-0102, ADR-0301, ADR-0401, ADR-0402, ADR-0602, ADR-0604

## Context

ADR-0102 decision 16 passes identifiers across roots through remote state or an SSM Parameter, and delegates which one to use and the receiving side's permissions to ADR-0301. ADR-0604 splits state per apply role, and only that account's CI role can read the state Bucket and key.

A member account's root needs identifiers from outside its own account.

- The organization ID and the management account ID. Example: the conditions of the Bucket Policy and Key Policy that receive the delivery of the organization trail
- The IDs of other member accounts. Example: the source account of Config delivery, and the name of the log-archive account's Bucket and the ARN of its key alias

The canonical list of account IDs is the output of `organization-baseline` in the management account's identity root. Account IDs are not written in the repository (the bootstrap procedure masks the account IDs in its records).

The following facts hold.

- Organizations DescribeOrganization can also be called from a member account. It returns the organization ID and ARN and the management account ID (AWS Organizations API Reference). The account list (ListAccounts) can be called only from the management account or a delegated administrator
- A Systems Manager advanced-tier parameter can be shared with an organization or OU through AWS RAM. The share's destination receives a read-only permission and cannot change the value. The organization can be a destination only after sharing with the organization is enabled in RAM (Systems Manager User Guide "Working with shared parameters")

In the dev, stg and prd accounts, after this repository's identity root hands over a Bucket, key and roles, the service platform repository also applies with them (ADR-0604 (state-split-by-apply-role) decision 14). The service platform repository's CI needs those identifiers for authentication and backend initialization. Values needed before authentication cannot be read from AWS.

## Decision

1. A member account's root reads the organization ID and ARN and the management account ID in its own account from a data source (DescribeOrganization). It does not copy the values.
2. When a member account's root needs another account's ID, it reads, by ARN through a data source, a parameter held by the management account's identity root. The parameter is limited to the following shape.
   - `organization-baseline` holds it, and its value is a JSON object from member account env to ID. It is built from the canonical output, and no human writes the value
   - It is an advanced-tier String. The value is not secret, so it is not a SecureString, which would require sharing a key
   - It is shared through AWS RAM with the organization as destination. The share does not allow principals outside the organization (`allow_external_principals = false`). The permission is left to the read-only default
3. A member account's CI role is not given read access to the management account's state (ADR-0301 decision 18, ADR-0604).
4. Enabling RAM sharing with the organization is not held in Terraform; it is a human procedure. It is handled the same way as enabling the organization's trusted access on the service side (the `aws_service_access_principals` row of ADR-0601). The entry point for the procedure is placed as a pair with the entry point for checking it (ADR-0702).
5. The receiving side's CI plan and apply roles are given only `ssm:GetParameter`, limited to the ARN of the shared parameter. The sending side's public contract fixes the parameter name, and the receiving side builds the ARN from the management account ID (decision 1) and that name.

### Between repositories in the same account

6. Decisions 1-5 apply between accounts. Decisions 6-9 apply between two repositories that apply to the same account. The sending side is that env's identity root, and the receiving side is the service platform repository. The receiving side's CI role is not given read access to this repository's state (decision 3, ADR-0604 (state-split-by-apply-role) decision 16).
7. A human runs the sending side's setting entry point. From the sending side's output (or the decision 8 parameter built from it), the entry point sets the target account ID, the ARN of the CI role assumed from that environment, the name of the handed-over state Bucket, the ARN of the state key, and the version of the handover contract into the secrets of the receiving side's corresponding protected environment. In the plan and lock-release environments, `AWS_ROLE_ARN` holds the ARN of each role. In the apply environment, `AWS_ROLE_ARN` holds the ARN of the backend role, and `AWS_RESOURCE_ROLE_ARN` holds the ARN of the resource role. Humans do not copy real values by hand. The checking entry point confirms that the names of the secrets the sending side manages are all present in each environment, and that an update corresponding to this write can be confirmed for each item. It does not judge from names and update records that the values match. This repository's CI is not given credentials that write the receiving repository's settings.
8. The sending side places versioned JSON built from its output in a standard-tier String parameter with a fixed name in the same account. The value contains the OIDC provider ARN, the ARN of the push role's boundary, the identifier of the Bucket that holds outputs, the target account ID, the role ARNs for the four roles (plan, apply backend, apply resource, lock release), the name of the handed-over state Bucket, the ARN of the state key, and the version of the handover contract. It further contains the image-registry `project` token assigned to the service platform repository for new creation, and, derived from that token and the target env according to image-registry's public contract, the repository name prefix (including the trailing `/`), the push role name prefix (including the trailing `-ecr-publish-`), and the full alias name used when creating a new shared key. It further contains the key and value of the common ownership tag attached to the creation requests when creating a new shared key and when creating a repository with the prefix assigned for new creation. The key is `<sending side's project token>:registry-owner`, and the value is the image-registry project token assigned to the service platform repository; the sending side uses the same pair in the permission conditions and in the parameter. These names are built from the same values the sending side uses to build the targets of the permissions for new creation. Resources carried over in a migration are identified according to deployment-identity/ADR-0003 decision 7. Items in common with decision 7 are built from the same output. Real values are not written in tracked files of the public repository or in published run records. No RAM share is created. In the receiving side's CI, only the plan role and the apply backend role are given `ssm:GetParameter`, limited to this parameter's ARN.
9. The receiving side's CI authenticates from the protected environment for each of plan, apply and lock release. The environment each role trusts follows ADR-0602 (bootstrap-and-ci-authentication) decision 21. The checks after authentication and the use of credentials are as follows.
   - Before initializing the backend, plan compares the account ID that STS returns with `AWS_ACCOUNT_ID`. It reads the fixed-name parameter of decision 8 and compares `AWS_ACCOUNT_ID`, `AWS_ROLE_ARN`, `TF_STATE_BUCKET`, `TF_STATE_KEY_ARN` and `SERVICE_CONTRACT_VERSION` with, respectively, the parameter's account ID, plan role ARN, state Bucket name, state key ARN and contract version. It also confirms that the receiving side can handle the contract version. If a required value cannot be obtained, if there is a mismatch, or if the version cannot be handled, it does not initialize the backend and does not proceed to plan.
   - The apply job directly assumes, from the same protected apply environment, the backend role in `AWS_ROLE_ARN` and the resource role in `AWS_RESOURCE_ROLE_ARN`, each separately. Before initializing the backend, it queries STS with each of the credentials used for the backend and for the provider, compares each response's account ID with `AWS_ACCOUNT_ID`, and checks by partition, account ID and role name that each response's assumed-role principal is a session of the IAM role in the corresponding secret. The two assumed roles are different roles. With the backend credentials it reads the fixed-name parameter of decision 8, compares `AWS_ACCOUNT_ID`, `AWS_ROLE_ARN`, `AWS_RESOURCE_ROLE_ARN`, `TF_STATE_BUCKET`, `TF_STATE_KEY_ARN` and `SERVICE_CONTRACT_VERSION` with, in order, the parameter's account ID, backend role ARN, resource role ARN, state Bucket name, state key ARN and contract version, and confirms that the receiving side can handle that version. If any assumption fails or obtaining a value required for the checks fails, if there is a mismatch, or if the version cannot be handled, it proceeds neither to backend initialization nor to apply. After the checks, it uses the backend credentials for backend initialization, state and lock operations during apply, and writing the apply output, and specifies the resource credentials for the provider that handles service resources. It keeps this mapping throughout the same apply run.
   - Before backend initialization and before listing, reading or deleting lock objects, lock release compares the account ID that STS returns with `AWS_ACCOUNT_ID`. If it cannot be obtained or does not match, it does not proceed to these operations. This role does not read the parameter. It does not check that the role ARN, state Bucket name, state key ARN or contract version match the sending side's output. The scope of permitted operations is defined by deployment-identity/ADR-0003 (service-ci-roles) decisions 3 and 5 and state-backend/ADR-0002 (service-state-backend) decision 4.

### Key ARNs across accounts

10. The log-archive key ARN is not placed in the parameter. The receiving side reads it by passing to `data.aws_kms_key` the fixed alias ARN built from the log-archive account's ID (decision 2) and the sending side's public name. The audit-evidence vault key (audit-evidence/ADR-0201 decision 5, deployment-identity/ADR-0201 decision 17) and the ops-migrate record key (deployment-identity/ADR-0201 decision 24) use this path. The reason is that a key ARN is a value AWS returns on the receiving side's read, and a copy is corrected only after the sending side's apply (the same reason as Option D). The read permission is `kms:DescribeKey`, which the sending side's Key Policy allows to the receiving account with `kms:RequestAlias` limited to the alias, and `kms:DescribeKey` of the same shape on the receiving side's CI role. The management account's identity root reads the log-archive account ID used to build the alias ARN of the ops-migrate record key through a data source, from the account ID list parameter that organization-baseline in the same root writes (the value from the previous apply). This lets it read the key even in a plan with pending organization changes. The read is placed only in stage 2 (deployment-identity/ADR-0201 decision 24), and stage 1 does not require the parameter to exist. The ID read is used only to find the key; the check of the record Bucket, the encryption context and the returned key ARN uses the ID from organization-baseline's output. If the two differ, it stops before writing the inline policy that names the record key (if both are decided at plan time, it stops at plan).

### When the account ID list parameter disappears

11. Only when the decision 2 parameter itself has disappeared and the management account's identity root state still holds the parameter (confirmed by the latest apply at the head of the management account's deployment branch having succeeded for both the identity root and the workload root), a human re-places only the parameter, once, with the write entry point (ADR-0702 (repository-operations-substrate) decisions 26 and 27). The reason is that the plans of roots that read the parameter fail, and the apply of the management account's identity root that would recreate the parameter cannot be reached either, because the plans that are required checks of Pull Requests and promotion fail on the same read. This is an exception to decision 2 (the value is built from the canonical output) and to ADR-0601 (change-delivery-path) decision 13 (resolving drift goes through Git), limited to the following.
    - Only this parameter is written. The RAM share and association and other resources are not written. If the parameter exists, it is not written.
    - The value is built in the same shape as decision 2, for each member account env that organization-baseline declares, from the ID of the account when exactly one account directly under the declared OU is ACTIVE and named `<project>-<env>`. If even one env cannot be determined, nothing is written. The name, type, tier and description are the same as the declaration.
    - After re-placing, the promotion apply to the management account's deployment branch aligns the parameter's value and share with the declaration. Merge only after confirming in the promotion Pull Request's plan that the parameter is not recreated.
    - The parameter has `prevent_destroy`, which stops Terraform from planning deletion or recreation of the parameter while the declaration remains. This avoids creating a path where a failure in the middle of apply drops the parameter from state.

## Alternatives considered

### Option A: Pass GitHub environment secrets as `TF_VAR_*`

A human copies the values per environment, and the CI workflow passes them. The human procedure grows with each account, and plan cannot confirm that the copied values match the canonical. A local plan also needs the same values.

### Option B: Read the management account's state with `terraform_remote_state`

The receiving side's CI role needs read access to the management account's state Bucket and key. The whole state (including attributes of the governance components) becomes readable by a role in another account (ADR-0301 decision 18, ADR-0604).

### Option C: Write account IDs in the env's `.tf`

This violates the masking of account IDs. Matching the canonical cannot be confirmed either.

### Option D: Also place the organization ID and the management account ID in the shared parameter

There is one path, but it becomes a copy of values AWS returns in the receiving account (decision 1). A copy is corrected only after the sending side's apply.

### Evaluation

| Axis | Option A | Option B | Option C | Option D | Adopted |
| --- | --- | --- | --- | --- | --- |
| Security | Medium (copies of secrets) | Low (the whole state is readable) | Low (IDs remain in the repository) | High | High |
| Testability | Low (the match cannot be confirmed) | Medium | Low | High | High (Unit Tests fix the values built from the canonical output) |
| Contract Clarity | Low | Low (depends on the internals of state) | Medium | Medium (two paths for the same value) | High |
| Maintainability | Low (a human procedure per account) | Medium | Low | High | High |
| Scope Control | Medium | Low | Medium | High | High |

For the definitions of the evaluation axes, see repository-wide/ADR-0101.

## What is deliberately given up

- Member accounts being able to read a new account's ID before the management account's apply. The management account's apply writes the parameter.
- Holding RAM sharing with the organization in Terraform.
- The cost of placing one parameter in the advanced tier (each parameter has a monthly charge, and the receiving side's API calls are also billed).
- Between repositories in the same account, checking the receiving environment's values against the canonical on AWS before authentication. Decision 9 defines per role the items checked after authentication and the operations that stop. The checks do not confirm that the sending side's output itself represents the intended handover destination.

## Guarantee scope

- Guaranteed
  - The share does not allow principals outside the organization
  - The parameter's value is built from the canonical output, excluding a value re-placed under decision 11 until a later apply of the management account's identity root rewrites it
- Not guaranteed
  - That RAM sharing with the organization is enabled. The human procedure and its checking entry point look at it
  - That the value the receiving side read matches the current value in the management account's state. The management account's apply writes the parameter, so the value before that apply may be read
  - That a value re-placed under decision 11 matches the account IDs in the management account's state. A mismatch in the log-archive ID is stopped by the check of decision 10. A mismatch for another env remains until a later apply of the management account's identity root rewrites it with the declared value, and if a member account's root applies in the meantime, it uses the re-placed value
  - Recovery when the parameter drops out of the management account's identity root state. The decision 11 entry point does not restore it
  - The match of the decisions 6-9 handed-over values, read permissions and the real values of the receiving environment with the sending side's output. The handover checks and the receiving side's CI checks are not wired. What the checking entry point of decision 7 looks at is limited to the placement and update of the items. What the checks of decision 9 confirm is limited to the receiving side's settings matching the per-role values published by the decision 8 parameter. That the parameter's value matches the sending side's output is held by the sending side's Unit Test (Verification). Even after decision 9 is wired, lock release checks only the account ID. Because the permissions limit the operation targets, it is not guaranteed that a wrong setting is always detected before a lock change.

## Verification

- Policy Test: `plan.ram_resource_share` (`PLAN-RAM-01`) checks that `allow_external_principals` of every share in the input is decided as `false` in the plan
- Unit Test: `organization-baseline`'s `internal/account-ids` fixes the parameter's name, type, tier and value, and the share and its destination. `deployment-identity`'s Unit Test fixes the management account CI role's permissions on the parameter and the share
- Human procedure: enabling and checking RAM sharing with the organization (`docs/setup/organization-baseline.md` 3.11)
- Unit Test: the decision 11 write entry point (`scripts/aws/setup`) is checked to not write when the parameter exists and differs from the declaration, when an env's account cannot be determined (absent, outside the declared OU, not ACTIVE, two with the same name), or when the confirmation input differs; to succeed without writing when it exists and equals the declaration; and to confirm the shape of the value. The same test reads the declaration of `organization-baseline`'s `internal/account-ids` and confirms that the entry point's name, type, tier and description equal the declaration, and that the parameter has `prevent_destroy`
- Human procedure: before decision 11, confirm the success of the latest apply at the head of the management account's deployment branch. After decision 11, confirm in the plan of the management account's identity root in the promotion Pull Request that the parameter is not recreated (no-op, or an update back to the declaration) and the RAM share's actions, and confirm the success of apply and that the plans of member accounts' identity roots and workload roots can read the shared parameter (`docs/setup/organization-baseline.md`)
- The Unit Test (`deployment-identity`; not wired) confirms the decision 8 parameter's name, type and tier, all JSON items and the mapping of the four per-role ARNs, the contract version, and the match of each item in common with the public outputs passed to decision 7. This match holds "the parameter's value matches the sending side's output", which the checks of decision 9 assume. It confirms that the Resource of `ssm:GetParameter` given to the receiving side's plan role and apply backend role is limited to that ARN, and that the apply resource role and the lock-release role do not have that permission. The permission scope of lock operations is handled by the Policy Tests of deployment-identity/ADR-0003 (service-ci-roles) and state-backend/ADR-0002 (service-state-backend).
- The receiving side's CI checks (held by the service platform repository; not wired) confirm, for each of plan and apply, that it proceeds to initialization with corresponding values, and does not proceed to backend initialization when the compared items of decision 9 are made to differ one at a time, when a required value cannot be obtained, or when the values match but the contract version cannot be handled. For apply, they also confirm that it does not proceed to backend initialization when the two credentials are the same role, when they are swapped, or when either STS principal is not the role in the corresponding secret. For lock release, they confirm that failure to obtain or a mismatch of the STS account ID proceeds neither to backend initialization nor to listing, reading or deleting locks.
- The human procedure (not wired) covers the setting entry point passing the sending side's output (or the decision 8 parameter built from it) to the secrets for the corresponding environment and role (the ARNs of two roles for the apply environment), and the checking entry point confirming the placement of each item and the update corresponding to this write. Run records do not show real values.

## Consequences

- The management account's CI plan and apply-identity roles gain read and write on the parameter and the share.
- In a newly used management account, the stage 4 apply stops at creating the share's destination. As with StackSets trusted access, it is redone after the human procedure.
- A member account's root reads the data sources of decisions 1 and 2 in its own env's wiring.

## Conditions for revisiting

- When identifiers other than account IDs need to be distributed across accounts (whether to put them on the same path or split parameters)
- When a permission shape that lets Terraform hold RAM sharing with the organization is adopted as a governance component
- When the number of receiving sides grows and the advanced-tier cost can no longer be ignored
