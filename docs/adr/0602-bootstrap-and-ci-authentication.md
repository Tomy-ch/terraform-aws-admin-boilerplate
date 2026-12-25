# ADR-0602: Bootstrap with the CLI and import, and authenticate CI with OIDC

- Status: Accepted
- Date: 2026-10-21
- Scope: repository-wide
- Related: ADR-0102, ADR-0202, ADR-0301, ADR-0501, ADR-0601, ADR-0402, ADR-0603, ADR-0604, ADR-0605, ADR-0606

## Context

ADR-0601 (Limit the change path to Git, and apply through CI/CD after merge) limited the change path to Git and placed apply in CI/CD after merge. But this path itself assumes the following two things.

- A backend that stores Terraform state exists
- CI has the permissions to operate AWS

Both are things this repository creates, and before they are created the path does not hold. For the state backend there is a pure cycle: without a backend, state cannot be stored, and without state, the backend cannot be created with Terraform.

For the CI permissions, the cycle is of a different nature. Once a backend exists, they can be created with Terraform from a human's local permissions. So there is no reason they must be created with the CLI.

On the other hand, the CI trust condition is the single most dangerous object in this configuration. If the limitation by GitHub Actions OIDC claims is wrong, the role can be assumed from outside this repository too. An error of this shape appears as breadth of trust, not breadth of permission, so minimizing permissions does not prevent it. Therefore it matters more than for any other configuration that this configuration **has passed its checks before it exists**.

Also, if a configuration created with the AWS CLI stays outside Terraform management as is, ADR-0601 decision 1 (Git is the Desired State) does not hold for that configuration. The state backend and the CI permissions are not configurations that may be excluded from drift detection.

### Triggers, recovery, and the reach of the backing

Three points, the shape of the trust condition, the trigger of the exception, and the backing by permissions, are each incompatible in their naive form with another decision or premise.

- **The form that limits the trust condition by ref and event (plan by pull_request, apply by the deployment branch's ref) splits the shape of the trust condition per role and copies branch names into a declaration on the AWS side.**
  A scheduled plan (drift detection) has no `pull_request` trigger, so the plan role needs a third form.
  The single declaration of branch patterns (ADR-0603 decision 1) holds the deployment branch names, and copying them into the trust condition
  puts the declaration in two places (decision 3 of the same).
- **The form that limits the exception to a single first time has no path to recover from an error in the trust condition.** CI role changes go through
  the ADR-0601 path (the "thereafter" of decision 9). Once a wrong trust condition is merged, no CI role can be assumed from then on,
  and the ADR-0601 path itself is lost. Recovering from this state is not the first-time trigger.
- **The backing by permissions does not reach every principal.** A denial by a bucket policy or a key policy
  works on IAM principals, but SCPs do not apply to the root of the AWS Organizations management account,
  and root can delete a bucket policy. Unless the reach of the backing is written as a decision, the principals outside the guarantee are not visible.
- **In a public repository, plan output goes to a place anyone can read.** GitHub Actions run logs are public, and
  any logged-in user can download artifacts. The full text of `terraform plan` can carry account IDs, ARNs, resource
  configuration and secret values. Writing the full text to a private location needs a principal that writes it. The plan job runs the Pull Request's
  code, so handing the full text to another job sends that handover through a public path again.

## Decision

### Targets

1. Bootstrap is defined as "the configuration needed until CI can run Terraform", and its targets are limited to the following three.

   - The Terraform state backend
   - The OIDC provider and IAM roles for operating AWS from GitHub Actions
   - The location for plan and apply output (decision 13)

   Separately from bootstrap, **governance components** are defined as "the mechanisms that bind CI's and humans' reach and permissions as an organization", and their targets are limited to the following. Governance components exist only in the management account.

   - The AWS Organizations organization, OUs, member accounts and their placement into OUs
   - AWS Organizations policies (SCPs, RCPs, declarative policies, service enablement policies) and their attachments
   - Centralized management of root credentials
   - The break-glass IAM users and roles (ADR-0301 decision 19)
   - IAM Identity Center permission sets and their assignments
   - While a member account is being brought up, the allows and denies of assuming `OrganizationAccountAccessRole` and the read role for bring-up (ADR-0604 decision 6)
   - The delegated administrator designation of the security services (GuardDuty, CloudTrail, AWS Config, IAM Access Analyzer, Amazon Inspector, Security Hub, Amazon Macie), and the trusted access it assumes

   Governance components are not bootstrap components, because they are not needed until CI can run Terraform. However, the management account's identity root also holds governance components (ADR-0604 decision 3). Therefore, only in the step 4 apply when the CI execution base is first prepared in the management account (the first trigger of decision 9), the governance components that root declares are also created. The recovery trigger (the second of decision 9) does not change governance components. Any other change to governance components always goes through the ADR-0601 path.

   Besides bootstrap and governance, **account prerequisite components** are defined as "a component, one per account, whose existence a workload root's use-case assumes, and which does not work if created in the same apply as that use-case", and their targets are limited to service-linked roles whose names AWS decides. A service-linked role that a use-case creates in the same apply to pass its ARN to the arguments of its own resources is not one. The ADR of the use-case that holds it lists which service-linked roles are. Prerequisite components are neither bootstrap components nor governance components, because they are not needed until CI can run Terraform. However, the identity root also holds prerequisite components (ADR-0604 decision 3). Therefore, only in the step 4 apply when the CI execution base is first prepared in that account (the first trigger of decision 9), the prerequisite components that root declares are also created. If they were excluded from step 4, CI's plan against the head of a Pull Request after step 4 would show the addition of prerequisite components, and the merge condition of decision 10 would not hold. The recovery trigger (the second of decision 9) does not change prerequisite components. Any other change to prerequisite components always goes through the ADR-0601 path.

2. Bootstrap components are also placed under `usecases/` as use-cases (ADR-0102). Being bootstrap does not exempt them from any of typed contracts (ADR-0203), the ban on Generic Escape Hatches (ADR-0204), least privilege (ADR-0301) or testing (ADR-0401).
3. Being in the bootstrap layer means only that the trigger of application differs. The public contract and test requirements are the same as for other use cases.

### Order

4. Bring up in the following order.

   1. Create the state backend itself with the AWS CLI
   2. Write Terraform that represents the same configuration, and take it in with an `import` block. Fix the Terraform side until `terraform plan` shows no changes to the imported resources
   3. Write the use-case for the OIDC provider and IAM roles
   4. Apply with a human's local permissions (the exception of decisions 9 and 10)
   5. Thereafter, CI assumes the role with OIDC and runs

5. Step 1 is the CLI because Terraform cannot store state while no state backend exists. **Do not create with the CLI any component for which this reason does not hold.** The OIDC provider and IAM roles can be created with Terraform after step 2 completes, so they are not targets of the CLI.
6. Step 2 does not use the `terraform import` command. It uses an `import` block and reconciles with plan before writing state. It does not take the path of discovering a mismatch between config and the real thing in a plan after state is written.
7. The CLI procedure and the `import` block are provided in the same change. Do not change only one of them.
8. The completion condition of step 2 is "`terraform plan` shows neither changes nor destruction for the imported resources, and its additions are limited to components the CLI does not create in step 1 (decision 5)". Meeting this condition counts as the match between the entity the CLI created and the Terraform declaration. A new repository runs steps 2-4 on a tree in which the management account's identity root holds no member account being brought up (a tree not in bring-up, per ADR-0604 decision 6). In a tree in bring-up, the target a member provider assumes depends on the ID of the account the step 4 apply creates.

### Exception to ADR-0601 decisions 2-6

9. The local apply of step 4 and the human write of the recovery trigger are exceptions to ADR-0601 decisions 2-6. What they depart from is
   the order of applying after Review and Merge (decision 2), not applying at the time of the Pull Request (decision 3), CI/CD applying after merge into
   the deployment branch (decision 4), humans not applying directly from a local environment to production (decision 5), and the apply
   target matching the merged commit (decision 6). The scope of the exception is limited to the following.

   - Target: the bootstrap components that decision 1 of this ADR defines. Only for the first trigger in the management account, it includes the governance components that the proviso of decision 1 defines. In any account, only for the first trigger, it includes the account prerequisite components that decision 1 defines
   - Trigger: one of the following
     - When the CI execution base is first prepared in that AWS account, once only. **If the bootstrap components of that account can be created
       from the CI of another account that already has a CI execution base, this trigger does not apply.**
       That path is cross-account access, and it is designed as an explicit use case per ADR-0301 decision 18
     - When recovering from a state in which no CI role of that AWS account can complete an apply that fixes the bootstrap components
   - Method: the first trigger is done by the local apply of step 4. For the second trigger, do not run apply. With the ADR-0301 decision 19
     break-glass role, write back through the AWS API only the bootstrap components that block CI's apply, to the values of the declaration in the commit that contains the fix.
     Do not write to state or lock files, and do not widen the denial of decision 11 or the users in the state key's Key Policy
   - Thereafter: changes to the same configuration go through the ADR-0601 path

   Recovery does not write to state because decision 11 limits writes to state and cryptographic operations with the state key to the CI roles.
   The break-glass role is neither of these, and cannot read state. The break-glass role can rewrite the CI roles'
   trust conditions, policies and the bucket policy through IAM, and the Key Policy through the delegation of key management, so it can return broken components
   to the declared values. CI's plan before merge under decision 10 confirms that the written-back configuration matches the declaration. The recovery procedure
   is held by the procedure document in `docs/setup/`, and it has no entry point.

10. The exceptional apply and write are done from a commit on the Pull Request's branch, and that Pull Request is merged afterwards.
    For either trigger, before that, CI's plan does not satisfy the required check (ADR-0603 decisions 12 and 14), so the merge cannot come first.
    The conditions are the following.

    - For the first trigger, before the apply, record the result of a local plan against that commit in the Pull Request.
      For the second trigger, before the write, record the addresses of the components to write back, and which declaration of that commit each value
      was derived from. In both cases, the required checks other than plan have succeeded on that commit, and if the protection settings require an approver,
      that approval has been obtained
    - Leave the record of running the exception (who ran it, when, the target account, the commit applied) in the body of that Pull Request.
      A run without a record is not allowed
    - Before merge, CI's plan against the Pull Request's head shows no changes. Commits added after the apply or the write
      are judged by this condition too. This plan carries the match between the configuration applied and the configuration merged
11. After bootstrap completes, writes to the state backend are limited to the CI roles. The bootstrap runner's write permission is not left. ADR-0601 decision 5 is backed by permissions, not by procedure.

    The reach of the backing is limited to the following.

    - For IAM principals, the state Bucket's bucket policy denies object writes by anyone other than CI's apply-family roles and the unlock role, and limits those roles' writes to the keys and operations of ADR-0604 decision 9. The state key's key policy allows generating and decrypting the keys of the state and lock file objects only to the CI roles (output objects are decision 13), and has no deny statements. The bucket policy denies `s3:PutObject` with any key other than the state key
    - In AWS Organizations member accounts, SCPs and centralized management of root credentials additionally deny, root included. These are governance components (decision 1), and the apply role cannot change them (decision 13)
    - **The management account's root is outside the guarantee of this decision.** SCPs do not apply to it, and it can delete
      resource-based policies. This judgment is recorded in the unsupported list of the use-case concerned

### CI authentication

12. CI authenticates to AWS by assuming a role through OIDC. Long-term access keys are not held as CI secrets.
13. The role that runs plan and the role that runs apply are separate. The plan role is not given mutating permissions. However, it is given only
    `s3:PutObject` to the Bucket that holds plan output. It is also given `sts:AssumeRole` to the read role, without mutating permissions,
    of a member account being brought up (ADR-0604 decision 6). This Bucket is separate from the state Bucket, the plan role is not given
    permission to delete objects, and versioning is enabled. The full text of plan output is not put in public logs, Pull Request
    comments or artifacts. When the full text, or values derived from the output of tools CI starts, are put on a public surface (run logs, job summaries,
    job outputs, and the notifications and Pull Requests that read them), only values that match the allow grammar are put out, and values that do not match are
    masked and their count is put out. The allow grammar consists only of the closed vocabularies AWS and Terraform define, or of forms that accept no attribute values,
    identifiers or free text, and it also applies to the keys of resource addresses. The canonical of the grammar is the declaration in `scripts/lib/publicdiag`, and
    this decision does not list the words. The full text of apply output is treated the same, and the apply-identity role writes it to a key in the same Bucket that the plan role
    cannot write. The apply-identity role is not given permission to delete objects in that Bucket. The full text of a workload root's apply output
    is written by the apply role to an apply output Bucket separate from the plan output Bucket. The apply role cannot write to the plan output Bucket. No principal can delete
    objects in the apply output Bucket (the management account's root is treated per decision 11). The plan role has read and decryption
    of state, because plan needs them. The two Buckets for plan and apply output are encrypted with the same state key as the state Bucket.
    The state key's Key Policy allows the writer roles to generate and decrypt the keys of the objects each writes, and allows the role of the IAM Identity
    Center permission set `terraform_plan` (organization-baseline/ADR-0204) only to decrypt objects in the two Buckets
    (state-backend/ADR-0201 decisions 9 and 10). The statement for human readers is limited by the encryption context `aws:s3:arn` to objects in the two output Buckets, and cryptographic operations on state and lock file objects are allowed only to the CI roles.
    Therefore a principal that can assume the plan role can read state. How secrets placed in state are handled is decided by the ADR of the use-case
    concerned.

    The role that runs apply is further split in two: the apply-identity role, which changes bootstrap components, governance components and account prerequisite components
    (decision 1), and the apply role, which changes everything else. The apply role is not given
    permission to change bootstrap components or governance components. For account prerequisite components, the apply
    role is not given permission to change them other than creating them. Whether to keep the create permission is decided by the ADR of the use-case that holds the component,
    together with the reason and the conditions for withdrawal. The apply-identity role holds governance components because they are mechanisms that bind CI and humans,
    including the apply role, and the bound side must not be able to remove them. The apply-identity role
    can already rebuild the CI roles, so adding permissions for governance components does not increase its reach.
    AWS holds the permissions policy of a prerequisite component (a service-linked role), and users cannot rewrite it, so
    the apply-identity role creating one does not increase its reach.
    The apply-identity role follows every condition this ADR imposes on the apply role (decisions 14-16),
    and has an environment separate from the apply role's.

    To remove a lock left in state when an apply stops midway, a unlock role is placed separately from the apply-family roles.
    The unlock role holds only listing, reading and deleting the corresponding root's lock file, and decrypting that
    lock file. It is not given permission to change the state key, the settings of the state backend and keys, or bootstrap components.
    The unlock role follows the conditions this ADR imposes on the apply role (decisions 14-16), and has an environment
    separate from the apply-family roles'.

    The apply-family roles are used, besides apply, only for the job that leaves a lock (ADR-0604 decision 8) and the job that re-imports state.
    The job that leaves a lock does not apply, and does not change state or AWS resources. It exists to evaluate the unlock role's permissions on the real thing
    before a failure that leaves a lock.

    The job that re-imports state re-imports, within state and without changing AWS resources, a resource that was created on the AWS side as declared but that the provider
    marked as a failed creation and tainted. It is placed only for types where the taint's replace, on the delete side, also removes settings outside the declaration.
    Which types are targets is written by the use-case that holds the type in the failure-mode table of its README, together with the cause and the conditions for withdrawal.
    The job handles only the tainted instances of target types in that root's state, and changes state only after confirming by reads that the AWS-side settings are
    as declared. If it cannot confirm, it does not change state. This job does not apply and
    does not change AWS resources. The diff remaining after the re-import is applied through the normal apply path.
    In the identity root, among resources that CI's apply left tainted in state when it failed after creating them, and whose replacement hits a protection,
    only the addresses that the README of the use-case holding them declared as recovery targets, together with the cause and the conditions for withdrawal, may have their taint
    removed within state without changing AWS resources. The job removes the taint only after confirming by reads that the same entity recorded in state exists in AWS and
    has finished creation, and if it cannot confirm, it does not change state. The remaining diff is applied through the normal apply path.

    For AWS writes outside Terraform (ADR-0606), each env has the three ops-migrate roles (plan, apply, verify),
    placed separately from the roles that run Terraform. The plan role holds only reads and writing its own session's manifest to the
    record Bucket; the apply role holds only the declared typed operations and reading and writing records; the verify role holds only reads, CloudTrail
    LookupEvents and reading records. No role has permission to change the state Bucket, the plan and apply output Buckets, the record destination,
    its key, the trail, or the role's own permissions. Only ops-migrate assumes these roles, with the run ID as the session name,
    and the credential retrieval at Terraform's CI entry point (`ci-aws-credentials`) refuses these three roles. The three roles follow
    the conditions this ADR imposes on the apply role (decisions 14-16) except the trigger conditions, and each has an
    environment separate from the others and from other roles. The listing of permissions is held by deployment-identity/ADR-0201 decision 24 (decision 16).
14. Each role's trust condition is limited by the **environment** among the GitHub Actions OIDC claims. Limitation by ref and
    event (a `sub` in the `ref:` / `pull_request` form) is not used. The ref limitation is carried by the environment's
    deployment branch policy, and the event limitation by the workflow's trigger conditions.

    - The trust condition limits `aud`, and the repository and environment name that `sub` contains, by exact match with this repository's fixed values.
      It also limits by the claims that represent the immutable identifiers (IDs) of the repository and the owner. The
      claims and AWS condition keys used are confirmed in primary sources before implementation and recorded in the ADR of the use-case concerned (ADR-0501 decision 21)
    - Each role has its own environment. The plan role's environment allows protected branches and Pull Requests, and
      the environments of the apply role and the unlock role allow only that env's deployment branch (ADR-0601 decision 4).
      How the deployment branch policy treats Pull Request refs is confirmed in primary sources
      before implementation and recorded in the ADR of the use-case concerned. The environments of the three ops-migrate roles (`<env>-ops-plan`,
      `<env>-ops-apply`, `<env>-ops-verify`) and the re-confirmation environment that holds no credentials (`<env>-ops-approve`; only in envs that have approvers; ADR-0606 decision 12)
      allow only that env's deployment branch.
    - For Pull Requests from forks, the plan job fails before assuming the role.
      It is not skipped (by ADR-0603 decision 17, a skip counts as success). This limitation does not rely on the deployment branch
      policy; it is done by the job's condition
    - The environment declaration (name, deployment branch policy, whether administrators may bypass protection) is placed in the repository as part of
      the protection settings declaration (ADR-0603 decision 4), and is subject to application and reconciliation (decisions 4-7 of the same)
    - The deployment branch policy patterns are generated from the single declaration of branch patterns (ADR-0603 decision 1).
      Patterns are not written directly in the environment declaration (decision 3 of the same)
    - Administrators' bypass of environment protection is disabled. This is a setting separate from the bypass of branch protection rules
      that ADR-0603 decision 22 forbids
    - The trigger conditions of a job that assumes the apply role are limited to a push to the deployment branch and a manual run. The trigger condition of a job that assumes the lock
      release role is a manual run only. The trigger condition of the job that leaves a lock (ADR-0604 decision 8) and the job that re-imports state (decision 13) is a manual run only. No manual run takes a ref or commit
      as input, and each targets only the latest commit of the branch it was started from, because an environment does not distinguish events started
      from the same ref. The trigger condition of a job that assumes the three ops-migrate roles is a manual run only. That manual
      run takes inputs such as the manifest key, digest and version ID. The inputs do not choose a ref or commit, and the mechanism of the latest
      commit of the branch it was started from checks the input values against the manifest in the record Bucket and the approval (ADR-0606 decision 12).

15. Wildcards are not used in trust conditions. This ban is implemented as an invariant of the use-case's Policy Test (ADR-0402 decision 6).
16. How the apply role's permissions are given (enumerating Actions or a permissions boundary) is decided by the ADR of the use-case concerned. ADR-0301 decision 8 (the ban on Action wildcards) also applies to this role, so a solution by `*` is not taken.

### What this ADR does not decide

17. The state locking method is out of scope for this ADR, and ADR-0604 decides it. ADR-0601 decision 16 requires only that mutual exclusion holds.
18. The unit of state splitting is out of scope for this ADR, and ADR-0604 decides it. How environments are expressed is decided by ADR-0102 decisions 11-12.

### Authentication of the triggering side

19. Except for the service platform's CI roles that decisions 20-21 define, decisions 12 and 15 also apply to roles with which the CI of a repository outside this repository (the triggering side) operates AWS, and their trust condition is limited in the form of the first item of decision 14 (exact match of `aud`, the repository and environment name that `sub` contains, and the immutable IDs of the repository and the owner). The repository, owner, IDs and environment name used for the limitation are received as typed inputs by the use-case that holds the role, and values containing wildcards are not accepted. A triggering role that publishes images and the like is not a bootstrap component (decision 1); it is held by the workload root use-case that owns the resources being published to. The CI roles that plan and apply the root of the service platform repository follow decision 20. The triggering side's environment declaration and protection are held by the triggering repository; this repository does not declare or reconcile them (the second and later items of decision 14 do not apply).

### Authentication of the service platform's CI

20. The env's identity root hands over the roles with which the CI of the service platform repository (ADR-0604 (state-split-by-apply-role) decision 14) plans and applies that repository's root and removes locks. The roles are four: the plan role, two apply roles (the backend role, which handles the handed-over state, lock and apply output, and the resource role, which changes service resources), and the unlock role. The four roles use the existing GitHub Actions OIDC provider. The plan role and the unlock role are each bound to a separate environment, and the two apply roles are bound to the same apply environment. Decisions 12, 15 and 16 also apply to these roles. The plan role is not given mutating permissions, and its writes are limited to `s3:PutObject` to the handed-over plan output Bucket. The backend role is not given changes to service resources, and the resource role is not given reading and writing of the handed-over state, lock and output objects, or the cryptographic operations on them. Decision 13 applies to the cryptographic operations on output and the restriction on publishing the full text.
21. The trust condition of the four roles limits `aud`, the immutable-form `sub`, and the repository and owner IDs by exact match with `StringEquals`. The repository and owner names and IDs are received as typed inputs by the use-case that holds the roles, and values containing wildcards are not accepted. Environment names are built fixed from the role (plan, apply, lock release) and are not inputs. The two apply roles trust the same apply environment, and the limitation of permissions is placed per credential. The environment declaration and protection, and their reconciliation, are held by the service platform repository; this repository does not declare or reconcile them (the second and later items of decision 14 are not applied on this repository's side).
22. The boundaries attached to the four roles, and the per-purpose boundaries for roles the service platform repository creates, are held by the env's identity root. The service platform's resource role can create and change only IAM roles that have the designated purpose's boundary attached, and cannot remove the boundary, swap it for another purpose's boundary, or change the boundary policy itself. The other three roles are not given creating or changing IAM roles. The boundaries of the four roles place a denial, including reads and decryption, on this repository's state and plan and apply output, and place a denial of changes on bootstrap components, governance components, account prerequisite components (decision 1) and this repository's CI roles. Legitimate data operations on the handed-over backend follow decision 20.

## Alternatives considered

### Option A: Keep bootstrap components outside Terraform management

The procedure is the simplest, and no cycle arises. But ADR-0601 decision 1 does not hold for the state backend and the CI permissions, and they fall outside drift detection. The most powerful configuration becomes the only unchecked configuration.

### Option B: Create the OIDC provider and IAM roles with the CLI too, and import them

The bootstrap means is unified on the CLI. But the trust condition JSON never passes a check before it exists. Checking the JSON the CLI feeds in with Conftest is possible, but that JSON's structure differs from plan output, so one invariant would have two Policies. This creates inside Policy the duplication of checks that ADR-0402 decision 3 avoids with the Security tools.

### Option C: Hold long-term access keys as CI secrets

The wiring is simple, and no OIDC provider has to be created. But a credential without an expiry stays in the repository settings. On leak, the impact reaches every operation regardless of trigger or ref.

### Option D: Limit the trust condition by ref and event

There is no need for an environment declaration on the GitHub side. But the deployment branch names are copied into the trust condition, so
the branch pattern declaration is also placed on the AWS side, and one side can change without the other (ADR-0603 decision 3). A scheduled plan has no
`pull_request` trigger, so assuming the plan role needs a third form of trust condition.
Being unable to distinguish events is the same as in the adopted option, and both make up for it with the workflow's trigger conditions (decision 14).

### Option E: Do not include recovery in the exception

The exception stays a single time. But once a wrong trust condition is merged, no means of returning to the ADR-0601 path
exists within the scope of the exception. Recovery is done outside the scope, as an operation without the recording duty (decision 10).

### Option F: Have a separate job that does not run the Pull Request's code write the plan output

The plan role needs no mutating permissions at all. But the full plan text has to be handed between jobs, and
in a public repository any logged-in user can download artifacts. The aim of not publishing the full text breaks down in the handover
path.

### Option G: Widen the definition of bootstrap to include governance components (against decisions 1 and 13)

One area is enough. But governance components get the same treatment as bootstrap components, and spread into the exception for every local apply, the recovery trigger included. Governance components are not needed before CI starts running, so apart from what root creates together the first time, there is no reason to cover them with the exception.

### Option H: Keep the definition, and only remove changes to governance components from the apply role's effective permissions (against decision 13)

No change to the definition is needed. But no role is left to apply governance components, and the judgment of giving the permission to some role remains after all.

### Option I: Treat the management account's governance as outside the guarantee, and record it as is (against decisions 11 and 13)

No change is needed. But the denial of state writes in member accounts (decision 11) depends on the code of the management account's workload root and the judgment of the apply role. The apply role could remove the mechanisms that bind CI, itself included.

### Option J: Exclude account prerequisite components from step 4, and have only CI's apply-identity create them (against decisions 1 and 9)

The targets of the decision 9 exception stay bootstrap and governance components. But applying only part of the identity root in step 4 needs `-target`, or a per-account input switched after step 4 (a provisional configuration point that defers a judgment; ADR-0204 decision 4), or a third root (which ADR-0604 decision 2 does not allow). Whichever is taken, CI's plan against the head of a Pull Request after step 4 shows the addition of prerequisite components, and the merge condition of decision 10 does not hold.

### Option K: Do recovery with the same local apply as step 4

The first time and recovery follow the same procedure. But under decision 11, human principals cannot write to state, and cannot read state encrypted
with the state key. Applying would require either always placing the break-glass role in the declaration as a state writer and key user (permanently widening to humans the writes decision 11
limits to the CI roles), or opening the bucket policy and Key Policy by hand at each recovery. Even if opened by hand,
after the identity root's apply returns those two to their declared form, the remaining state writes are denied, and state can be lost.

### Evaluation

| Axis | Option A: outside management | Option B: all CLI + import | Option C: long-term keys | Option D: limit by ref | Option E: recovery not in the exception | Option F: separate job writes | Option K: recovery by local apply too | Adopted |
| --- | --- | --- | --- | --- | --- | --- | --- | --- |
| Security | Low (the strongest configuration is unchecked) | Medium (the trust condition exists unchecked) | Low (credentials without expiry) | Medium (branch names are also copied to the AWS side, and one side can change without the other) | Low (the ADR-0601 path is lost) | Low (the full text is published in the handover) | Low (humans become state writers, or the denial is lifted by hand) | High |
| Testability | Low | Medium (Policies are duplicated) | Medium | Medium (expected values are needed per trust condition form) | Medium | Medium | Medium | High |
| Contract Clarity | Low | Medium | Medium | Medium (the declaration is in two places) | Medium | Medium | Medium | High |
| Scope Control | Medium | Medium | High | Medium | High | Medium | Medium | Medium (more declarations on the GitHub side) |
| Reproducibility | Low (procedure only) | Medium | Medium | Medium | Low (operations outside the scope) | Medium | Low (state writes can be denied midway through apply) | High (reconciliation by plan) |
| Simplicity of the procedure | High | Medium | High | Medium | High | Medium | Medium | Low (deliberate) |

## What is deliberately given up

- Completing bootstrap with a single means
- Never running anything locally by a human
- Completing CI credentials in the settings screen alone
- The local apply exception ending once per account
- Doing recovery with a Terraform apply. Recovery writes back the declared values through the AWS API, and CI's plan confirms the match with the declaration
- Never creating governance components locally. The management account's first step 4 creates the organization, SCPs and break-glass that the identity root declares with a temporary IAM user (decision 1)
- Being able to read the trust condition from the AWS-side declaration alone. The limitation of triggers is read together with the GitHub environment declaration
- The plan role having no writes at all. It holds only `s3:PutObject` to the plan output location
- Being able to read the full plan and apply text on the Pull Request screen or in run logs. Only the principals whose decryption of output objects the state key's Key Policy allows (CI's writer roles and the role of the `terraform_plan` permission set) read the full text, after AWS authentication (decision 13)
- Never putting values derived from the full text on a public surface. Values that match the allow grammar are put out (decision 13). This is a judgment that leans toward the public side and weakens the safe side; what is not put out is attribute values, identifiers and free text
- Keeping the full plan and apply text in one Bucket. The plan output Bucket is a bootstrap component (decision 1), and the apply role cannot write to it, so the full text of a workload root's apply is kept separately in the apply output Bucket (decision 13)
- Watching the environment protection of the service platform repository through this repository's declaration and reconciliation (decision 21)

## Guarantee scope

- Guaranteed: bootstrap components are under Terraform management, and later changes ride the ADR-0601 path. CI holds no long-term credentials. The apply role's session is not allowed: Actions other than reads in requests that target the ARNs of the bootstrap components (decision 1) excluding the state key, the output key and their aliases; deletion of the versions of all objects in the state Bucket; and the Actions the Key Policy delegates to the account in requests that target the ARNs of the state key and the output key. This is derived from AWS's evaluation rule that an explicit Deny beats an Allow in any other policy, and from the denials seen by the Policy Test of the use-case that holds how the apply role's permissions are given (decision 16). What the Policy Test sees is the use-case's reference plan, not the role the env's root creates. Only jobs of this repository in a declared environment can assume a CI role. That environment's deployment branch policy matches the declaration (as long as the reconciliation check passes). The unlock role's permissions are limited to listing, reading and deleting the corresponding root's lock file, and decrypting that lock file
- Guaranteed: the apply role's session is not allowed Actions that change governance components (decision 1). The Policy Test of the use-case that holds how the apply role's permissions are given sees this on the reference plan
- Not guaranteed: the reproducibility of the step 1 CLI run itself. This is confirmed after the fact by reconciliation with the step 2 plan. A principal that can open a Pull Request against the same repository rewriting the workflow and assuming the plan role (that role has no mutating permissions besides writing to the plan output location, but it can read state; decision 13). That principal writing fake output to the plan output location (versioning keeps the version before the overwrite, and deletion is not possible; decision 13). Writes to the state backend and deletion of resource-based policies by the management account's root (decision 11), and changes to the other bootstrap components. The denials by SCPs and centralized management of root credentials in member accounts working outside the use-case that holds them (decision 11). Issuing and managing the human credentials used for the recovery trigger (decision 9). The values written back by recovery matching the declaration until CI's plan before merge (decision 10). The triggering side's environment being protected. Who sets the environment's deployment branch policy and approvals in the triggering repository is outside this repository (decision 19). Changes to bootstrap components by another principal that the apply role creates or passes (a role it creates, a role passed to a service, an S3 Batch Operations job, and so on). Changes by requests that do not go through the ARNs of bootstrap components (S3 access points and so on). Changes by Actions that can be given only with Resource "*" (the account's Public Access Block settings and so on). Permissions while the apply role's policy is removed or added out of band. AWS adding mutating Actions under the names of read verbs. The env's root passing values that differ from the reference. The Policy Test's declarations (the list of use-cases that hold bootstrap components, and the classification of their resource types) being correct (this relies on review of changes to the declarations; it includes that creating, deleting and re-pointing an alias requires permissions on the key's ARN). Finishing placing the full apply text when the apply job is cut off (decision 13). The apply-identity role erasing the full apply text by changing the plan output Bucket's settings (lifecycle, versioning, Bucket Policy) or its own permissions (decision 13; such changes go through Pull Request review). Values that match the allow grammar containing no words that are sensitive to the recipient (the grammar limits the shape of values, not their meaning; decision 13). The shape of the output text of AWS, Terraform, the provider and the aws CLI staying the shape the canonical of the grammar assumes (if the shape changes, that value is counted in the masked count). Humans or agents staying at the granularity of the allow grammar when they copy values they read locally to a public surface (the procedure document holds the rule, and there is no check)

- Not guaranteed: the trust conditions, boundaries and handover of decisions 20-22. Their checks are not wired, and the change that places the handover writes them (Verification). The environment protection and deployment branch policy of the service platform repository (decision 21; the service platform repository holds them)

## Verification

- Static Analysis: CI workflows do not reference long-term access keys (decision 12)
- Static Analysis: the job that runs plan and the job that runs apply assume different roles (decision 13)
- Static Analysis: the job that runs plan does not upload artifacts and does not comment the full plan text on the Pull Request (decision 13)
- Unit Test (`scripts/lib/publicdiag` and `scripts/aws/tf-local`): each line put on a public surface matches the allow grammar from line start to line end, for both synthetic inputs and adversarial inputs built randomly from a fixed seed, and contains no 12-digit number and no `@`. The number of error lines in the full text equals the sum of the diagnostic lines put out and the error lines that could not be read as JSON, and if they do not match, that fact is put on the public surface (decision 13)
- Policy Test: the plan role's non-read Actions are limited to `s3:PutObject` to the plan output location and `sts:AssumeRole` to the read-only role of a member account being bootstrapped (decision 13)
- Static Analysis: a job that assumes a role declares `environment` (decision 14)
- Static Analysis: the job that runs plan and the job that runs apply declare different `environment`s (decision 14)
- Static Analysis: a job that assumes the apply-identity role declares a role and `environment` different from a job that assumes the apply role (decisions 13-14)
- Static Analysis (`make oidc-job-lint`): a job that assumes the unlock role declares a role and `environment` different from the apply-family jobs, and its only trigger is a manual run without inputs (decisions 13-14)
- Policy Test: the unlock role's Allow is limited to listing, reading and deleting the corresponding root's lock file, and the Key Policy allows its decryption only for the same lock file object (decision 13)
- Policy Test (the Policy Test of the use-case that holds how the apply-identity role's permissions are given; that use-case's ADR holds the shape of the check): the apply-identity role's Allow that reaches objects in the plan output location is only `s3:PutObject` to keys the plan role cannot write (decision 13)
- Policy Test (the Policy Test of the use-case that holds how the apply role's permissions are given; that use-case's ADR holds the shape of the check): on the reference plan, the apply role is denied without conditions Actions other than reads per resource ARN of the bootstrap components (decision 1) excluding the state key, the output key and their aliases, deletion of the versions of all objects in the state Bucket, and the Actions the Key Policies of the state key and the output key delegate to the account. All resources under the use-cases that hold bootstrap components are classified in the declaration (decision 13)
- Static Analysis: the trigger conditions of a job that assumes the apply role are limited to a push to the deployment branch and a manual run, and the manual run takes no ref or commit as input. The only trigger of the job that leaves a lock and the job that re-imports state is a manual run without inputs (decisions 13-14)
- Unit Test (`scripts/aws/tf-local`): the state re-import entry point handles only the tainted instances of target types, does not change state if the AWS-side settings are not as declared, and does not apply (decision 13)
- Unit Test (`scripts/aws/tf-local`): the identity root's taint removal entry point refuses addresses outside those declared as recovery targets, does not change state unless it can confirm that the same entity recorded in state exists in AWS and has finished creation, and does not apply (decision 13)
- Static Analysis: a job that assumes the plan role has a condition that fails before the assume for Pull Requests from forks (decision 14)
- Policy Test: no wildcard exists in trust conditions (decision 15, ADR-0402)
- Policy Test: the trust condition's `sub` is in environment form, and contains neither the ref form nor the event form (decision 14)
- Policy Test: the trust condition limits `aud`, the repository, the environment name, and the repository and owner IDs by exact match (decision 14)
- operations substrate (`make repo-settings-check`, ADR-0501 decision 5): the environment name exists in the environment declaration (decision 14)
- Policy Test (`plan.state_backend_write_deny`): the state Bucket's bucket policy denies object writes by principals other than CI's apply-family roles and the unlock role, with exact match of the role ARNs as the exception, and denies `s3:PutObject` with any key other than the state key. The state key's key policy allows key generation only to the CI roles, and has no deny statements (decision 11). The statement with Principal `*` in that key policy is a single statement that only decrypts, limited to the name pattern of the role of the `terraform_plan` permission set (`PLAN-KMS-01` and `PLAN-KMS-15` of `plan.kms_key_policy`; decision 13) (the removal of the bootstrap runner's exception is seen by the success condition of step 5 of `docs/setup/bootstrap.md`; the Policy Test does not take the env's root as input)
- Reconciliation: the environment declaration matches the actual state on GitHub, the deployment branch policy patterns match those generated from the single declaration of branch patterns, and the apply-family and lock release environments allow only that env's deployment branch (decision 14, ADR-0603 decisions 4-7)
- Policy Test (the Policy Test of the use-case that holds how the apply role's permissions are given): on the reference plan, the apply role is denied without conditions changes to governance components (the Organizations organization, OUs, accounts, policies and their attachments, centralized management of root credentials, the break-glass IAM users and roles, Identity Center permission sets and assignments) (decision 13)
- Contract Test: the schema of the bootstrap use-cases' public variables / outputs
- Policy Test (the Policy Test of the use-case that holds the triggering role): the triggering role's trust condition has the form of the first item of decision 14 with exact match, and contains no wildcard (decision 19)
- Policy Test (the Policy Test of `deployment-identity`; not wired): the trust conditions of the four roles of decision 20 use the exact match of decision 21 and contain no wildcard; only the backend role and the resource role trust the same apply environment, and the other roles each trust a separate environment; each of the four roles has its role boundary attached; the Allow and Deny of the boundaries; and only the resource role can create and change IAM roles under the condition of the per-purpose boundary ARN (decisions 20-22)
- operations substrate (`make check-plan-expected`): the expected values of steps 2-4 (`docs/setup/scripts/check-plan.expected`) combined with the per-condition expected values (those `docs/setup/scripts/check-plan-*.expected` that exist: the one for member accounts being brought up and the one for IAM Identity Center) match the management account's identity root's mock plan in the set of import and addition addresses (decisions 1 and 8). Reconciliation with the real plan is held by the step 2 procedure, which reads only `check-plan.expected`
- operations substrate (`make setup-bootstrap-check-account`): the tree of the management account's identity root holds no member account being brought up (`bootstrapping` of `organization-baseline` is empty, and no provider references a module output) (decision 8)
- Procedure: the completion condition of step 2 (decision 8) is itself the verification. Do not proceed to step 3 unless the plan meets the condition of decision 8

The judgment of the decision 9 trigger, the limitation of the recovery trigger's writes to bootstrap components without touching governance components or account prerequisite components (decision 1), and the existence of the pre-apply conditions and the record of decision 10 cannot be judged by machine. They are handled in review of the Pull Request that contains the exception's commit. The pre-merge condition of decision 10 is carried by the plan of the required check (ADR-0603 decision 12). Of decision 11, the content of the SCPs and centralized management of root credentials in member accounts is seen by the Policy Test of `organization-baseline`. What this ADR sees is that the apply role cannot change them.

## Consequences

- Bootstrap is implemented as two use-cases, and bears the same test requirements as other use cases.
- ADR-0601 decisions 2-6 have one exception with a limited scope and triggers. Its triggers are two, the first time and recovery: the first time is done by a local apply, and recovery by writing back the declared values with the break-glass role.
- In an account where bootstrap components can be created from another account's CI, the first-time exception is not used. The cross-account path for that is designed as an explicit use case (ADR-0301 decision 18).
- Environments are added to the protection settings declaration, and the scope of ADR-0603's application and reconciliation widens.
- The management account's identity root holds the whole organization (OUs, accounts, SCPs, Identity Center). Its plan and apply target the organization's governance in addition to bootstrap components.
- The management account's first step 4 apply also creates governance components (the organization, SCPs, break-glass) with a temporary IAM user. After step 4, two break-glass IAM users remain in the account.
- Permissions to change governance components are added to the apply-identity role. How they are given is held by the `deployment-identity` ADR.
- The design of the apply role's permissions (decision 16) becomes the biggest design problem of the use-case concerned. Under ADR-0301 decision 8, a solution by wildcard cannot be taken.
- Workload root use-cases hold roles that trust repositories outside this repository. The apply role creates those roles (decision 19).
- The dev, stg and prd identity roots hold four roles that trust the service platform repository, the boundary of each, and the per-purpose boundaries (decisions 20-22).

## Conditions for revisiting

- When new AWS accounts are prepared more often, and the procedure of steps 1-4 becomes an operational obstacle
- When Terraform provides a mechanism that can handle creating the state backend itself
- When a CI other than GitHub Actions is adopted (the shape of the claims in decision 14 changes)
- When GitHub abolishes or changes the environment-form `sub`
- When a run of the exception by the recovery trigger (decision 9) is observed. It indicates a lack of checks that stop errors in the trust condition before merge
- When account prerequisite components need a kind that is not a service-linked role (the limitation of the targets of decision 1)
- When IAM Identity Center changes the path or name shape of permission set roles (`/aws-reserved/sso.amazonaws.com/<region>/AWSReservedSSO_<name>_<suffix>`). Revisit how readers of output are named (decision 13)
