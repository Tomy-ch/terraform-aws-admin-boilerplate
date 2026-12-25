# ADR-0604: Split state per applying role, with two roots per env: identity and workload

- Status: Accepted
- Date: 2026-10-22
- Scope: repository-wide
- Related: ADR-0102, ADR-0205, ADR-0301, ADR-0401, ADR-0402, ADR-0601, ADR-0602, ADR-0605

## Context

Terraform connects resources and module outputs only within one root. Passing values across roots goes through remote state or SSM Parameter, and the dependency order is held by the apply procedure, not by Terraform. ADR-0102 decision 16 makes the main form of passing between usecases "the env passes the sender's output to the receiver's `variable`", and places the cross-root form as its substitute.

On the other hand, one apply runs with the one role that CI assumed (ADR-0602 decision 12). ADR-0602 decision 13 splits each account's roles into plan / apply / apply-identity and the unlock role, and lets only apply-identity change the bootstrap components (decision 1 of the same). If the bootstrap components sit in the same root as other usecases, the applies of the other usecases run with a role that can rewrite IAM and the state backend.

The benefit of splitting state finely is to narrow the blast radius of a mistaken apply and of state corruption. But as long as the set of roles is fixed per account, splitting does not narrow the scope on IAM. The plan role reads all state (ADR-0602 decision 13), so splitting does not narrow the readers of secret values in state either. The costs of splitting are cross-root passing, apply order, and the combinations when a run fails midway.

Each account has its own state Bucket. The management account's Bucket holds the management account's state.

## Decision

### Envs and accounts

1. Envs and accounts correspond one to one, and there are six accounts: management (`admin`), security (`security`), log archive (`log-archive`), and each environment (`dev`, `stg`, `prd`). The security account is the delegated administrator for the organization's detection; the daily work of investigating detections is done here, and does not enter the management account. The log archive account stores the organization's audit logs in a form that cannot be altered. That audit log vault has no inbound or outbound access other than incoming writes, and reads by the security account's investigation role (reads only, and recorded). A configuration that puts several envs in one account and a configuration that puts an env in a standalone account outside Organizations are not supported, and their roots and keys are not defined. The former relies on naming and tagging conventions for the environment boundary, and account-level controls such as SCP, IAM Access Analyzer, GuardDuty and the S3 Public Access Block are shared between envs or do not take effect (FND01-BP01 of the AWS Well-Architected Framework requires separating environments by account). In the latter, the controls that presuppose an organization, OUs and SCPs, and cross-account processing, do not hold.

### The unit of a root

2. One env has two roots: the identity root and the workload root. No other root is placed in an env.
3. The identity root calls only the usecases that hold the bootstrap components and the governance components (ADR-0602 decision 1), and is applied with the apply-identity role. Only the management account's identity root calls the usecase that holds the governance components (`organization-baseline`). The identity root also holds the account prerequisite components (ADR-0602 decision 1), and places them in the usecase that holds the bootstrap components. This is because creating them in the same apply as the workload root usecases that presuppose them does not work. A workload root usecase that presupposes those components does not create them and does not receive their identifiers as inputs; it reads their existence in the plan by the name AWS decides, and fails in the plan if they are absent. This falls under the exception in ADR-0102 decision 16 for components whose names AWS decides.
4. The workload root calls every usecase other than those the identity root calls, and is applied with the apply role. Passing between the identity root and the workload root is cross-root passing (ADR-0102 decision 16).
5. The workload root is the `*.tf` directly under `env/<env>/`, and the identity root is the `*.tf` directly under `env/<env>/identity/`. Each root has its own provider dependency lock (`.terraform.lock.hcl`) (ADR-0205 decision 9).
6. Only while a member account is being brought up, the management account's identity root also calls that member account's bootstrap components and account prerequisite components. That state is placed in the management account's Bucket. After the bring-up, the member account's identity root imports them with `import` blocks, and the management account's identity root relinquishes them with `removed` blocks (`destroy = false`). The import is reconciled in the plan before state is written (ADR-0602 decisions 6 and 8). A change that adds to the management account's identity root a `removed` block relinquishing a member account's bootstrap components does not pass the release line gate unless that member's identity root CI plan shows no changes and the existence of the imported components. While the member account's identity root exists, the plan entry point of the management account's identity root requires that every resource of that member's bootstrap components held in the management account's state is written as an import target of the member identity root's `import` blocks. The plan entry point and the apply entry point of the management account's identity root fail on a plan that includes the deletion (including replacement) of a resource of a member account's bootstrap components held in the management account's state, or a move to a module with a different name by a `moved` block. Relinquishing is removal from management by a `removed` block (`destroy = false`), not deletion. When the state of a member account's identity root does not hold its bootstrap components, the plan and apply entry points of that root fail on a plan that includes a creation or a deletion. When the management account's identity root has a `removed` block relinquishing that member, the plan entry point of the member account's identity root reads the default VPC in every region of that account's set from repository-wide/ADR-0209 decision 2, and fails if even one exists or if any region cannot be read (account-baseline/ADR-0105 decision 2). This path is the cross-account access of ADR-0602 decision 9, and follows ADR-0301 decision 18. The apply of the management account's identity root changes a member account's bootstrap components with the apply-identity role assuming that account's `OrganizationAccountAccessRole`. The plan reads them with the plan role assuming a read-only bring-up role placed only in that account. The read-only role is distributed from the management account as a governance component, limits its trust condition to the management account's plan role, and has no mutating permissions. The plan role is not allowed to assume `OrganizationAccountAccessRole` (ADR-0602 decision 13). Assuming either role is allowed by IAM only for accounts being brought up, and is denied by SCP in member accounts not being brought up.

### State and lock

7. Each root's state is placed in that account's state Bucket under one key fixed per root. The identity root uses `identity/terraform.tfstate`, and the workload root uses `workload/terraform.tfstate`. CLI workspaces are not used. The backend is configured to encrypt state (`encrypt = true`), and the key setting (`kms_key_id`) is not written in source but passed at init.
8. The lock is taken with the lock file (`<key>.tflock`) that the S3 backend places next to the state key. The plan role writes neither to state nor to the lock file (ADR-0602 decision 13). Therefore the plan runs without taking the lock. The apply takes the lock (ADR-0601 decision 16). Only the unlock role (ADR-0602 decision 13) removes from CI a lock file left behind when an apply stopped midway. Only a lock that has remained past the run-time limit of the apply job may be removed, and it is removed on the condition that it is the same version as the one read. Running the unlock does not make an apply run wait and does not cancel it. It removes only locks taken by a CI runner in an apply job, a lock-leaving job, or a state reimport job (ADR-0602 decision 13).

   The unlock role's permissions are not used until a failure that leaves a lock occurs. So that they can be evaluated once on the real thing before a failure, each root has one lock-leaving job. The lock-leaving job uses the same role, environment and concurrency group as that root's apply job, and takes that root's lock. It ends without changing state or AWS resources, without applying, and without releasing the lock. It is started only by manual dispatch (ADR-0602 decision 14).

### Separation of writes

9. Each apply role can write only to the key and lock file of the root it applies. The unlock role can only remove the lock file of the corresponding root. Writes to any other key and lock file are denied by the state Bucket's bucket policy. The deny is written by role ARN.
10. The apply role and the unlock role have no effective permission to change the settings of the state Bucket or of the key used to encrypt state. The targets are the bucket policy, versioning, encryption, lifecycle, deletion of object versions, and the key's key policy. Only the apply-identity role can change these. The apply role also has no effective permission to change the governance components (ADR-0602 decision 1).

### Protection of stateful resources

11. When the plan of the identity root or the workload root includes the deletion, replacement, or removal from management (`destroy = false` of a `removed` block) of a resource of a type declared as protected, a Policy Test fails. That Policy Test holds the declaration of the target types (ADR-0402). It always includes the state Bucket's type. This Policy Test is applied both to the Pull Request's plan and to the plan the apply job applies. The apply job does not apply if it fails.
12. An intended deletion, replacement, or removal from management is made explicit by adding the target address and the reason to an allow declaration. Each root has its own allow declaration. An entry in the allow declaration that matches no deletion, replacement or removal from management in that root's plan fails the Policy Test. For each protected type, the Policy Test may declare attribute changes that are as irreversible as deletion (example: shortening the number of days before versions are deleted). Such a change is also made explicit by adding the target address and the reason to the per-root allow declaration, and an entry that matches no change fails the Policy Test. Which attribute changes to declare, and why, is held by the ADR of the use case that has that type.
13. A change that writes an argument declared by ADR-0402 decision 17 fails the Policy Test of decision 11, regardless of the allow declaration. A writing change is the following.
    - Creation and replacement: the value determined in the plan is not the value when the argument is not written
    - Update: the value determined in the plan differs from the value before the change, or the value is not determined in the plan

    From the declaration of ADR-0402 decision 17, derive the arguments that are not written for that target. To a document change of a parent declared as exclusively owned, apply the change protection of the stateful resource itself and the Policy Test of the document.

### The boundary with the service platform repository

14. Each identity root of dev, stg and prd hands over, for the service platform repository (a repository separate from this one that holds the service resources of those accounts), one state Bucket, one plan output Bucket and one apply output Bucket, and one state encryption key that the three Buckets share. The two roots and fixed keys of this repository (the management platform repository) follow decisions 2-13. The root composition and the state split of the service platform repository are decided by the service platform repository.
15. The handed-over Buckets and key are held by the identity root as bootstrap components (ADR-0602 (bootstrap-and-ci-authentication) decision 1), and are applied with the apply-identity role. The service platform repository's state and plan and apply outputs are placed in the handed-over Buckets and key, and do not use this repository's state Bucket and state key (decision 7) or the plan and apply output Buckets (ADR-0602 (bootstrap-and-ci-authentication) decision 13).
16. The boundary attached to the four CI roles of the service platform repository (ADR-0602 (bootstrap-and-ci-authentication) decision 20) explicitly denies operations that target this repository's state Bucket, plan output Bucket, apply output Bucket and their objects, and the ARNs of the state key and the output key. The Key Policy of this repository's keys does not allow cryptographic operations to the service platform repository's CI. In the other direction, this repository's CI roles are not given read or write of the handed-over Buckets' objects or decryption with the handed-over key. Within CI, the apply-identity role of this repository manages the settings of the handed-over Buckets and key.

## Alternatives considered

### Option A: Split by lifecycle

Split the workload root into foundation / network / data / app and so on. The data side can be taken out of the same apply as app. But passing across layers becomes remote state or SSM, and the main form of ADR-0102 decision 16 can no longer be used at layer boundaries. Each new usecase needs a decision on which layer it goes into. Protection of the data side can also be obtained with decisions 11-12.

### Option B: Split roots per usecase

The blast radius of a mistaken apply and of state corruption is the narrowest. But all passing between usecases crosses roots, and the apply order has to be built from the dependencies between usecases. The form of ADR-0102 decision 12, where the env combines usecases, moves from Terraform to the apply procedure.

### Option C: Split by mechanism

Split into roots such as DNS / CDN / Server. One usecase has several mechanisms, so this does not hold as long as the env calls only usecases (ADR-0102 decision 11). Making it hold means rebuilding usecases per mechanism, which becomes the per-service form ADR-0102 did not adopt. Circular passing between mechanisms also arises, as with a certificate and an alias record.

### Option D: Make the env one root

Passing and order are the simplest. But the bootstrap components are then applied with the apply role. Either the apply role is given permission to rewrite IAM and the state backend, or the workload is applied with the apply-identity role, and the point of ADR-0602 decision 13 splitting the roles disappears.

### Option E: Put a third root holding only the governance components in the management account

The governance can be separated from the workload too, while the identity root stays limited to the bootstrap components. But one more set of a root and the role and environment that apply it is added. The apply-identity role can already rebuild the CI roles, so splitting the governance into another role gains almost no separation of reachable scope.

### Evaluation

| Axis | Option A: lifecycle | Option B: usecase | Option C: mechanism | Option D: one per env | Adopted: identity and workload |
| --- | --- | --- | --- | --- | --- |
| Security | Medium (no more roles) | Medium (no more roles) | Medium | Low (the role separation disappears) | High |
| Testability | Medium (cross-layer passing needs verification) | Low (many order combinations) | Low | High | High |
| Contract Clarity | Medium | Low (all passing crosses roots) | Low (usecases are split) | High | High |
| Maintainability | Medium (layer assignment is needed) | Low | Low | High | High |
| Scope Control | Medium | Medium | Low | High | High |

See ADR-0101 for the definitions of the axes.

## What is deliberately given up

- Confining a mistaken apply and state corruption to a scope narrower than the env's workload
- Limiting the plan and apply of the management account's identity root to the bootstrap components
- Applying changes within the workload in parallel
- Separating the service platform repository's state as keys inside this repository's state Bucket (decisions 14-15)

## Guarantee scope

- Guaranteed:
  - A session of the apply role as an IAM principal is not allowed any of the following: in requests targeting the ARNs of the identity root's state, lock file and state Bucket, any Action other than reads; the deletion of versions of any object in the state Bucket; and, in requests targeting the ARN of the state key, the Actions its Key Policy delegates to the account (derived from the precedence of explicit Deny and from the deny that the Policy Test of the use case owning how the apply role's permissions are granted sees in the reference plan. The premises and exclusions are in ADR-0602's guarantee scope)
  - The deletion, replacement, or removal from management of a resource of a type declared as protected, and a declared irreversible attribute change, do not proceed to an apply that goes through a plan without an allow declaration
  - A writing change of decision 13 does not proceed to an apply that goes through a plan (decision 13)
  - The deletion and replacement of a resource of a member account's bootstrap components, regardless of type, do not pass either the Pull Request plan entry point or the apply entry point of the management account's identity root (decision 6. This depends on the module name having the form `<use-case>_<env>`)
- Not guaranteed:
  - Writes to the state Bucket and deletion of the bucket policy by the management account's root (ADR-0602 decision 11)
  - Rewriting the identity root's state, and changing the settings of the state Bucket and the state key, by principals the apply role creates or passes that do not carry the same deny as the apply role (service-linked roles and the like). Changes by requests that do not go through the state Bucket's ARN (S3 access points and the like) (ADR-0602's guarantee scope. The form that limits roles the apply role creates with the same deny is decided by the use case owning how the apply role's permissions are granted)
  - Localizing the impact of a mistaken apply within the workload root
  - Plan time and apply lock waits when the workload root grows large
  - Deletion and replacement of resources of undeclared types. Deletion by operations that do not go through a plan (`terraform destroy` and the like)
  - Checking a lifecycle against the existing lifecycle of the same Bucket when creating a lifecycle whose target Bucket is not determined in the plan
  - Writing to a declared argument the same value as the one read back from the real resource (no diff appears), and writing a value not determined in the plan at creation or replacement. The latter cannot be distinguished, because an unwritten argument is also not determined in the plan at creation, and after apply it remains as the former. If an argument a module writes is not the unwritten value in the reference plan, the Policy Test of ADR-0402 decision 18 fails it
  - Among components that exist only in the management account's identity root state and not in the member account's identity root configuration, missing instances of those written in import blocks at the unit of a resource block, and those from before the member account's identity root was added. Once relinquished, neither state holds them (a component that is in the member's configuration but missed by the import shows up in the plan as a creation, so the check stops it)
  - The hand-over and deny of decisions 14-16 (Verification). The check looks at the policy, target ARNs and role attachments in the reference plan, and does not guarantee that the service platform repository's CI roles cannot reach this repository's state by paths other than the boundary's deny
  - The root composition, state split, lock and protection of stateful resources of the service platform repository (decision 14. The service platform repository holds them)

## Verification

- The set of accounts in decision 1 and the role of each account are not judged by machine. Changes that add an account or change a role are seen in review
- Static Analysis (`make root-check`): checks the following two (decisions 3 and 4)
  - `env/<env>/identity/` calls no usecase other than those holding the bootstrap components or the governance components. No identity root other than the management account's calls the usecase holding the governance components
  - Directly under `env/<env>/` does not call those usecases
- Static Analysis (`make root-check`): each root's backend key is the value of decision 7, and the configuration uses the lock file (decisions 7 and 8)
- Unit Test (`scripts/aws/tf-local`): the plan entry point does not take the lock, and the apply entry point and the lock-leaving entry point take it. The lock-leaving entry point does not apply (decision 8)
- Unit Test (`scripts/aws/tf-local`): the age threshold of the locks the unlock removes exceeds the apply job's `timeout-minutes`. The removal is conditioned on the ETag of the version read. It does not remove locks taken by anything other than a CI runner (decision 8)
- Static Analysis (`make oidc-job-lint`): the unlock job has a concurrency group different from the apply job of the same root, and does not cancel running runs (decision 8)
- Static Analysis (`make oidc-job-lint`): directories under `env/` that have `*.tf` (excluding under `.terraform`) exist only in the layout of decision 5, and each such root has one or more jobs that plan it, exactly one apply job, one unlock job and one lock-leaving job, and at most one state reimport job (ADR-0602 decision 13) (decisions 2-5 and 8)
- Static Analysis (`make oidc-job-lint`): the lock-leaving job has the same role, environment and concurrency group as the apply job of the same root, does not cancel running runs, is started only by manual dispatch without inputs, and runs terraform only through the lock-leaving entry point (decision 8)
- Static Analysis (`make oidc-job-lint`): the state reimport job has the same role, environment and concurrency group as the apply job of the same root, does not cancel running runs, is started only by manual dispatch without inputs, and runs terraform only through the reimport entry point (ADR-0602 decision 13)
- Static Analysis (`make oidc-job-lint`): the role taken by the apply, unlock, lock-leaving and state reimport jobs corresponds to the root of the entry point they run (`apply-identity` and `unlock-identity` for the identity root, `apply` and `unlock` for the workload root) (decisions 3, 4 and 8)
- Static Analysis: the apply job applies the Policy Test of decisions 11-13 to the plan it applies, and makes its success a condition of apply (decision 11)
- Policy Test (`plan.state_backend_write_deny`): the state Bucket's bucket policy denies, for each apply role's ARN, writes to the key and lock file of the other root, and denies, for the unlock role's ARN, writes other than deletion of the corresponding root's lock file (decision 9)
- Policy Test (the Policy Test of the use case owning how the permissions of the apply role and the unlock role are granted): in the reference plan, the apply role is denied without conditions each of the following: any Action other than reads on the ARNs of the state Bucket and the identity root's state and lock file; `s3:DeleteObjectVersion` on every object in the state Bucket; and the Actions the state key's Key Policy delegates to the account. The unlock role's Allow is limited to listing, reading and deleting the corresponding root's lock file (decision 10)
- Policy Test: the plans of the identity root and the workload root do not include a deletion, replacement, or removal from management of a resource of a target type, or a declared irreversible attribute change, that is not in the allow declaration. Each root's allow declaration has no entry that matches nothing in that root's plan. They do not include a writing change of decision 13 (decisions 11-13). It is verified with both violating and non-violating inputs (ADR-0402)
- Policy Test (the Policy Test of the use case holding the account prerequisite components. The shape of the check is held by that use case's ADR): in the reference plan, the declared prerequisite components exist only under the identity root's bootstrap usecase, and not under a workload root usecase (decision 3)
- Unit Test (the workload root usecase that reads the prerequisite components): the postcondition of the prerequisite components' data source fails the plan with a different real resource (decision 3)
- Unit Test (`scripts/lib/bootstrapclose`, `scripts/aws/tf-local`): when the management account's identity root has a `removed` block relinquishing that member's bootstrap components, the plan entry point of the member account's identity root fails on a plan that includes changes, a plan that does not hold the imported module's resources, a `removed` block that is not `destroy = false`, failure to read the management account's identity root, and a count of `removed` blocks that differs from an independently counted number. The plan entry point of the management account's identity root fails when the plan of the member of the env named by a `removed` block is not counted toward the gate. The plan entry point of the management account's identity root fails when the member's identity root exists and some bootstrap resource of that member in the management account's state has no `import` block. The plan entry point and the apply entry point of the management account's identity root fail on a plan that includes the deletion or replacement of a resource of a module whose name starts with `<use-case>_`, or a move to a module with a different name (decision 6)
- Unit Test (`scripts/aws/tf-local`): when the state of a member account's identity root does not hold the bootstrap components, the plan and apply entry points fail on a plan that includes a creation or a deletion, and do not apply (decision 6)
- Unit Test (`scripts/aws/tf-local`): when the management account's identity root has a `removed` block relinquishing that member, the plan entry point of the member account's identity root fails on a default VPC in any region of the set, a region that cannot be read, or too few regions read, and does not read EC2 if there is no relinquishing `removed` block (decision 6)

- Policy Test (the Policy Test of the use case holding the hand-over): in the reference plan, the boundary attached to each of the four CI roles of the service platform repository denies operations that target this repository's three Buckets and their objects and the ARNs of the two keys, and each of the four roles has its boundary attached. This repository's CI roles' permissions have no read or write of the handed-over Buckets' objects and no decryption with the handed-over key, and this repository's CI roles are not among the grantees of cryptographic operations in the handed-over state key's Key Policy. The Key Policy of this repository's state key does not allow cryptographic operations to the service platform repository's CI roles (decision 16)
- Policy Test (`PLAN-APPLY-03` in `plan.deployment_identity_apply_role`, `PLAN-ROLE-07` in `plan.deployment_identity_plan_role`, `PLAN-AIO-07` in `plan.deployment_identity_apply_identity_output`): the absence, in the item above, of read or write of the handed-over Buckets' objects in this repository's CI roles' permissions is checked for the apply role, the plan role and the apply-identity role respectively (decision 16)
- Unit Test (the use case holding the hand-over): only the identity roots of dev, stg and prd hold the hand-over resources, and the identity roots of management, security and log-archive do not. The six identity roots call the same usecase, so the presence of the resources is checked per root (decisions 14-15)
- Real-environment acceptance (dev. Not wired): with the actual roles of the service platform repository, reading this repository's state and changing the governance components are denied (decision 16)

## Consequences

- The state Bucket's bucket policy holds the write denies per each of the two keys and lock files, and the deny that allows the unlock role only the deletion of lock files.
- The plan and apply of the workload root target the env's entire workload. Even when a change is confined to one usecase, it locks the env's entire workload.
- The plan does not take the lock, so when it runs in parallel with an apply, it may read state in the middle of the apply. The apply takes the lock and runs on the merged commit (ADR-0601 decisions 6 and 16), so the result of a plan that does not take the lock does not decide the content of the apply.
- Starting the lock-leaving job stops that root's apply until the lock is released (the unlock can remove it only after the apply job's run-time limit has passed). It can be started by principals that can manually dispatch the workflow on that env's deployment branch.
- To intentionally delete a stateful resource, pass a change that adds the address and reason to the allow declaration. Remove that entry in a change after the deletion is done.

## Conditions for revisiting

- When the workload root's plan time or apply lock waits come to obstruct the change delivery path
- When an accident with a stateful resource occurs that decisions 11-13 cannot prevent
- When it is decided to split the apply role per usecase or per layer
- When it is decided to support a configuration that puts several envs in one account
- When distribution and promotion of only the management platform are dropped from the requirements, and it is decided that the same principal approves and applies changes in both repositories (revisit whether to merge into one repository)
