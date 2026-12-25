# ADR-0601: Limit the change path to Git, and apply through CI/CD after merge

- Status: Accepted
- Date: 2026-10-21
- Scope: repository-wide
- Related: ADR-0102, ADR-0103, ADR-0202, ADR-0301, ADR-0401, ADR-0402, ADR-0501, ADR-0602, ADR-0603, ADR-0604, ADR-0606

## Context

Terraform lets anyone, running it from anywhere, rewrite the same state. If the execution path is not decided, the following happens.

- An apply from a local machine and an apply from CI conflict
- The commit that corresponds to the applied configuration cannot be identified
- Configuration that has not been reviewed exists in the real environment
- Git, the state and AWS disagree with one another, and which of them is right cannot be determined

ADR-0401 defined the verification layers, but did not decide when verification runs, or what must pass before a change reaches the real environment. ADR-0202 guarantees the stability of the public contract, but that guarantee assumes that "the applied configuration matches the configuration in Git". If the assumption does not hold, the contract's guarantee means nothing for the real environment.

Changes outside Git, made through the AWS Console or by external systems, cannot be prevented by the repository's design. Only whether they can be detected is a subject of the design.

The version of the application's artifact (the container image) is changed by a different party from the one that changes the infrastructure configuration, and at a different frequency. The CI of the consuming repository (the triggering side) builds the artifact, runs one-off tasks such as migrations, confirms that they succeeded, and then updates the Service. In ECS, running a one-off task with a new image requires a Task definition revision that points to that image. A RunTask override cannot change a container's image (`ContainerOverride` in the AWS API Reference). If the choice of version were also put on the Git path, the triggering side could not run the one-off task and the Service update in succession from one trigger.

## Decision

### Desired State

1. The authoritative state of the infrastructure is the resources, and their attributes, that the Terraform code in the Git repository declares. However, the choice of the version of the running application's artifact is excluded, as external state that the triggering side owns. The excluded attributes are limited to the list in decision 20. In addition, the first registration of an existing organization account as a member from the Amazon Macie delegated administrator, in the regions in use, is outside the declarations (decision 11).
2. The basic flow is as follows.

   ```text
   Pull Request（リリース線へ）
       ↓
   Static Analysis / Security / Unit / Contract / Policy
       ↓
   terraform plan
       ↓
   Review
       ↓
   Merge（リリース線）
       ↓
   Pull Request（リリース線からデプロイブランチへ）
       ↓
   同じ検証と terraform plan、Review
       ↓
   Merge（デプロイブランチ）
       ↓
   terraform apply
   ```

3. A Pull Request runs only up to `terraform plan`.

### Who executes

4. For each env, one protected branch with a fixed name is placed as that env's deployment branch. After a merge into the deployment branch, CI/CD applies to that env. The release line and the hotfix line are lines that collect changes, and do not apply to an env that has a deployment branch. A deployment branch receives changes only through the merge of a Pull Request that carries a commit reachable from the default branch, while one of the lines the declaration names for that branch is the default branch (ADR-0603 decision 31). Which deployment branch is placed for which env is held by the single declaration of branch patterns (ADR-0603 decision 1).

    The check that applies unreleased changes to a real environment before production is done by prd's admission requiring a successful apply of develop or staging (ADR-0603 decision 43).
5. People do not apply directly from a local environment to the production environment.
6. The Terraform code to be applied must match the merged commit. Do not create a path in which the commit the plan was taken from differs from the commit that is applied.
7. Applying to production-equivalent environments may use a mechanism that requires approval (environment protection and the like).

### Relation to verification

8. The layers run on a Pull Request follow ADR-0401 decision 8. This ADR adds `terraform plan` and Infracost (ADR-0501 decision 24) to them.
9. Verification that needs AWS credentials is not run before verification that does not. Do not adopt an order in which a failure to obtain credentials drags down the layers of ADR-0401 decision 6 with it. A job that runs `terraform` with AWS credentials (including `terraform plan`) depends on the success of the code-execution detection of ADR-0103.
10. Do not merge a Pull Request whose verification failed. A merge into a deployment branch starts an apply, so whether to merge it is the same as whether to apply to the real environment. A commit merged into the release line enters the deployment branch as is on promotion (decision 4), so the same verification is imposed on merges into the release line. A promotion Pull Request carries only commits that have a success of the line verification (ADR-0603 decision 37), and does not rerun the code checks. A promotion Pull Request is merged after confirming that the plan lines of its CI and the list of resources that change match the expectation written in its body. When it contains a change not in the expectation (including a destroy) or a change that cannot be undone, a person stops it before the merge. A promotion to the deployment branch whose env is admin additionally goes through the admission of ADR-0603 decisions 40 and 41.

### Drift

11. Drift Detection is not used as a substitute for the deployment mechanism. Normal changes are reflected only through the Git → CI/CD → AWS path. The only exceptions are: the triggering side changing the attributes in the list of decision 20; the first registration of an existing organization account as a member from the Amazon Macie delegated administrator, in the regions in use (repository-wide/ADR-0209 decision 8); the owner deleting, once, through the write entry point of ADR-0702 decision 27, the default VPCs of an existing account in the regions of the set of repository-wide/ADR-0209, limited to account-region pairs with no dependencies (account-baseline/ADR-0105 decision 2); and writes, through the mechanism of ADR-0606, to resources that are in no root's declarations and to resources removed from state, limited to the rows of an approved manifest (ADR-0606 holds that path, its record and its reconciliation). The Macie registration is done by the owner through the write entry point of ADR-0702 decision 27, only for pairs not yet registered, and only when that registration cannot be held as a Terraform declaration. Suspending, disassociating or deleting a member is not included in this exception. Deleting a default VPC does not include re-creating it or deleting other resources.
12. Drift Detection is used to detect the following about resources that are in the declarations or in the state.

    - Manual changes from the AWS Console
    - Changes by external systems
    - Attributes changed on the AWS side
    - Changes outside Terraform's management that appear in an attribute of a managed resource, or in a resource that exclusively holds a list
    - Deletion of a managed resource outside Terraform

    Detection is done by a plan against the tree at the head of the env's deployment branch, and both the difference from the declarations and the difference from the previous state count as drift. A change in an attribute in the list of decision 20 is a legitimate change by the triggering side, and is not a detection target. Only the pairs of resource type and attribute in the list are excluded; other attributes of the same resource are not excluded. The content that the attribute points to is not excluded. Content is detected per decision 23. A role's (`aws_iam_role`) `inline_policy` and `managed_policy_arns` are Terraform's own copies of the inline policies (`aws_iam_role_policy`) and attachments (`aws_iam_role_policy_attachment`) in the same module. When the refreshed value exactly matches the set of those resources refreshed in the same plan, every inline policy name and attachment ARN in the previous state's value is in that set, and there is only one role with that name in the same module, the difference from the previous state is staleness of the copy and is not a detection target. A bucket's (`aws_s3_bucket`) `policy` and `server_side_encryption_configuration` are Terraform's own copies of the bucket policy (`aws_s3_bucket_policy`) and the encryption configuration (`aws_s3_bucket_server_side_encryption_configuration`) in the same module. When the changed attributes are limited to these two, the refreshed values match the values of those resources with the same bucket name refreshed in the same plan, the plans of those resources show no change (as declared), and the same module has exactly one bucket with that bucket name and one of each of those resources, the difference from the previous state is staleness of the copy and is not a detection target. Changes in reality are detected as differences on the side of those resources and of the resources that exclusively hold lists. The drift-detection plan does not read the results of the `check` blocks of decision 23. The Macie member registration of decision 11 is in neither the declarations nor the state, so it is not a target of drift detection. The owner confirms that state through the read entry point of ADR-0702 decision 26.

13. Resolving drift also goes through Git. Either aligning Git with reality or returning reality to Git's declarations is submitted as a Pull Request. Do not apply directly where the drift was detected to silence the difference.
14. Drift is not repaired automatically. Detection is a notification, and is not a condition that starts an apply.

### Matters this ADR does not decide

15. The choice of state backend is outside the scope of this ADR and is decided in a separate ADR. The unit of state split is decided by ADR-0604. How environments (dev / stg / prd and so on) are represented is decided by ADR-0102 decisions 11-12.
16. The only assumption this ADR makes is that apply runs under mutual exclusion (a lock). If a backend that does not meet this assumption is adopted, the guarantee of decision 6 does not hold.

### Apply failure

17. In an apply of an identity root, when the creation or update of an inline policy of the role performing the apply itself, a new attachment of a managed policy to that role, or an update to the body of a customer managed policy attached to that role added a permission to that role, CI may redo the run from the plan, once only, in the same attempt of the same job. Every error of the first apply must be a denial whose reason is the absence of an Allow in an identity-based policy, and for each denied operation, confirm from the records of the first plan and apply that the corresponding permission change completed before that operation started. For the denied Action, the target resource and the request values used in the permission's conditions, confirm that the permission from that change did not exist before the change and exists after it. When the ARN is not determined in the first plan because a managed policy is created and attached, identify the same policy instance and ARN from the configuration's references and the completion record of the creation, and confirm the completion of that attachment. After waiting, confirm that the same commit of decision 6 is at the head of the target line for the same root of the same env, and take the plan again from the current state. In the new plan's state, reconfirm the body that grounded the permission and its application to that role, and apply to the new plan the checks that the entry point requires. The writes of the new plan are limited to a subset of the same creations or updates of the same resource instances that were in the first plan and did not complete in the first apply. Confirm that the write targets and the change contents fall within the first scope, that values decided in the first run are kept, and that write inputs undetermined in the first run can be matched against the first run's references. Drift in the new plan is allowed only when it is a write that has exactly one completion record of the same operation in the first apply, copied into a computed attribute of another resource, or a difference in how empty tags are represented (null and an empty map) on a resource whose creation completed in the first apply. The copy targets are limited to the following. The creation or update of an inline policy and the creation of a managed policy attachment are copied into the role they are attached to (the pair of inline policy name and body, the ARN of the attached managed policy). The creation of a managed policy attachment is also copied into the resource that exclusively holds that role's list (the ARN of the attached managed policy) and into that managed policy (the attachment count). The creation or update of a Key Policy is copied into that key (the body of the Key Policy). Confirm that the copied value matches the after-change value in the first plan. That value is the name and body of the inline policy, the ARN of the attachment (when not determined in the first plan, the one determined from the configuration's references and the completion record of the creation, which must be the same in the new plan's state), or the body of the Key Policy. Confirm that a list does not lose elements. For the list of a resource that exclusively holds a list, also confirm that it grows by one or more. Confirm that the attachment count, for a managed policy whose creation completed in the first apply, goes from 0 to the number of roles the completed attachments are attached to. If there is any other drift, an output change, a provider action, an import, a move, a forget, a deletion or a replacement, do not perform the redo apply. Each apply runs under the mutual exclusion of decision 16. When the conditions cannot be confirmed, or when the redo fails, the job fails.

    When an apply after a merge into a deployment branch fails after the commit's declarations have been evaluated against AWS, whether to revert is decided by the result after the preceding determination and the redo have finished. Recovery from that state is done through the Git path. CI does not re-apply the commit of the last successful apply (decision 6). CI prepares only a revert branch that returns the declarations to the commit of the last successful apply; opening and merging the Pull Request is done by a person (decision 10). The revert branch is cut from the release-line commit that the merge of the failed apply carried, and targets the release line. Do not revert on the deployment branch. Reverting only there would mean the next merge carried from the release line does not carry the reverted change again, and the two trees diverge. A revert merged into the release line is carried to the deployment branch through the path of decision 4. When a code fix is carried to admin through this path while the preceding apply is still failed, the admission of that recovery promotion requires the owner's approval of ADR-0603 decision 41.
18. The credential for writing to the repository that CI holds to prepare a revert branch is limited to `contents: write` of the `GITHUB_TOKEN`, valid only for that run. The job that holds it makes no determinations, introduces no tools, and only reverts and pushes a fixed commit. Whether to revert and the scope of the revert are decided by a job that holds only read permission.
19. An apply failure does not stop subsequent applies until the revert is merged. An apply always applies the whole tree at the head of the deployment branch, so if a subsequent apply succeeds, the real environment matches Git. A subsequent apply happens only through a merge into that branch, so when it needs to be stopped, a person stops merges into it. However, on the deployment branch whose env is admin, after the apply of the head fails, the admission of new promotions fails until the latest attempt for the same head succeeds. The only exception is the one recovery promotion that the owner named under ADR-0603 decision 41. The owner starts the approval workflow; agents do not start it.

### State the triggering side owns

20. The attributes excluded from the Desired State are limited to the following list. Do not put attributes not in the list into `lifecycle.ignore_changes`. Do not use `all`, which stands for all attributes. Adding to or changing the list is a change to this ADR.

    | resource type | Attribute | Operation the triggering side performs |
    | --- | --- | --- |
    | `aws_ecs_service` | `task_definition` | Registering a Task definition revision with the artifact version replaced, and updating the Service |
    | `aws_organizations_organization` | `aws_service_access_principals` | Enabling trusted access to the organization on each service's side (a person. organization-baseline/ADR-0001) |

    The operation in the `aws_organizations_organization` row is performed by a person, and decisions 21-23 do not apply to it. Terraform does not declare the list of enabled services.

21. The content that an excluded attribute points to is declared by Terraform. The revision that the triggering side registers is the revision Terraform last registered, with only the artifact version (the container image digest) replaced. A use-case that uses the list of decision 20 passes the identifier of the base revision to the triggering side as an output, and holds in its README, as a public contract, the path by which a change in Terraform's declarations reaches the running Service (the triggering side's next update).
22. The triggering side's credentials are limited to what the operations of decision 20, pushing the artifact, and reading scan results before deployment require. The Roles that can be passed to the Task definition are limited to the use-case's Task Role and Execution Role, and the pass target is limited to ECS tasks. Updating a Service is limited to the use-case's Service.
23. The difference between the content of a revision the triggering side registered and Terraform's declarations does not appear in the plan. It is detected after the fact by the use-case's `check` block and by Security Hub's ECS controls evaluated through AWS Config. In an environment where Config is not kept running, only the `check` block remains.

### Accepting promotions to the management account

24. A normal promotion to the management account is accepted only when, for the preceding identity apply that promotion-lock designated, `plan-admin-identity`, for which item 5 of deployment-identity/ADR-0201 decision 23 and the permission check of the candidate's own plan are required, succeeded. A failure, non-execution or interruption of the reconciliation right after the preceding apply is neither a reason to change the target nor a reason to exempt item 5. A recovery promotion that the owner releases, once only, after the preceding apply fails follows item 6 of deployment-identity/ADR-0201 decision 23. Mutual exclusion and the reconciliation right before merge are owned by the decision of promotion-lock. Deferral by structure is enabled only after these acceptance conditions are enforced by machine.

### What triggers a release

25. A Release tag fixes the head commit of the base branch (`release_base` in the declaration of ADR-0603 decision 1), and is created only after confirming, for that commit, the results of running the required checks declared for each management-side use case without narrowing them by changed paths. The required checks, and the target units within those checks, are held by a single declaration per use case. The tool that builds the record matches the actual results per target unit, belonging to the run and attempt of the fixed commit, against the declaration. The tag is created only when each use case has at least one required check, and the execution and success of every declared target unit have been confirmed. If the declaration has zero targets, or if there is even one result that is missing, duplicated or unreadable, or one that was not run, skipped, interrupted or failed, report the reason and stop before creating the tag (repository-wide/ADR-0702 (repository-operations-substrate) decisions 13-16). The Release carries, as a machine-readable asset, the fixed commit, the run identifier, and the mapping of use cases to required checks and results, and its body shows a pass/fail table built from the same record. Checks that run only on Pull Requests (plan) are replaced by the results of the run of the scheduled plan of the tree at the head of the deployment branch (decision 12). A root is satisfied only when the tree of the commit that each root actually planned in the same attempt of that run matches the tree of the fixed commit, and the verdict is that there is no difference.

## Alternatives considered

### Option A: Allow apply from a local machine

Emergency changes reach the environment fast and do not depend on CI wiring. However, the commit that corresponds to the applied configuration cannot be identified, and unreviewed configuration can exist in the real environment. The guarantee of the public contract in ADR-0202 stops meaning anything for the real environment.

### Option B: Apply on the Pull Request, and treat merge as an after-the-fact formality

The result in the real environment can be checked before merge. However, configuration that does not exist in main is applied to the real environment, and the premise that Git is the Desired State breaks. What remains in the real environment when the Pull Request is closed cannot be defined.

### Option C: Repair drift automatically when detected

Divergence between Git and reality converges automatically. However, it overwrites without determining the cause of the drift (an intentional emergency response, a legitimate change by an external system, or an attack), and can roll back changes made during incident response. Because detection and application are not separated, Drift Detection becomes a deployment mechanism.

### Option D: After an apply failure, CI re-applies the last successful commit

The real environment can be brought back toward the previous state quickly. However, the applied commit no longer matches the head of the deployment branch, which violates decision 6 and the rejection of old commits (ADR-0602 decision 14). Terraform has no means of undoing a partially applied change, so an apply of the previous commit can fail for the same reason.

### Option E: CI goes as far as creating the revert Pull Request

One human step fewer. However, the setting that lets GitHub Actions create Pull Requests also lets it approve them, and a long-lived credential (a fine-grained PAT) violates ADR-0602's "CI does not hold long-lived credentials". Both create a state in which CI can satisfy the required number of approvers.

### Option F: Apply on merge into the release line

No deployment branch is needed. However, collecting changes and applying them to the real environment cannot be separated, and the only way to stop is to move the default branch. The release line changes its name with each version, so the apply environment cannot be narrowed to a fixed name, and a new branch matching the protection pattern reaches the apply environments.

### Option G: Merge feature branches directly into the deployment branch

Changes can be applied without waiting for the release line. However, the same change is merged separately into the release line and the deployment branch, and the two trees diverge. Which tree is the Desired State (decision 1) can no longer be decided. Merging directly from the hotfix line is the same.

### Option H: Put the artifact version in Git as an env value, and let the CI apply reflect it

Decisions 1 and 11 are kept without exceptions. There is always exactly one commit that corresponds to the running version, and the plan and the Policy Test apply to the Task definition actually deployed. However, to run one-off tasks such as migrations before the Service update, the one-off task's version and the Service's version must be separate values, and each env must go through the change path twice (merge into the release line and the deployment branch, and apply). The triggering side cannot run the one-off task and the Service update in succession from one trigger.

### Option I: The triggering side writes the version to an SSM Parameter, Terraform reads it, and CI applies

No `ignore_changes` is needed, and the Service is always changed by Terraform. However, Git does not hold the version (decision 1), and the value read at plan time can change before apply (decision 6). Ordering the one-off task needs two applies as in Option H, and the triggering side also needs credentials to start the apply workflow. It combines the drawbacks of Option H and of this decision.

### Evaluation

| Axis | Option A: local apply | Option B: apply before merge | Option C: automatic repair | Adopted: apply after merge |
| --- | --- | --- | --- | --- |
| Security | Low (unreviewed configuration gets through) | Medium | Low (overwriting without determination) | High |
| Testability | Low (passing verification is not a precondition) | Medium | Medium | High (merge is the same as passing verification) |
| Contract Clarity | Low (the applied commit is undefined) | Low (Git stops being authoritative) | Medium | High |
| Scope Control | Low | Medium | Low (Drift becomes deployment) | High |
| Reproducibility | Low | Medium | Medium | High |
| Immediacy of reflection | High | High | High | Low (intentional) |

## What is deliberately given up

- Applying immediately from a local machine in an emergency
- Checking the result of applying to the real environment before merge
- Manual changes made on the AWS side staying as they are
- Automatic convergence of drift
- A merge into the release line reaching the real environment as is. What applies is the merge of the Pull Request from the release line into the deployment branch
- Applying a hotfix without going through the release line. During a hotfix (while the default branch is not the release line), promotion to deployment branches is not possible
- Applying to one env from multiple branches
- Git knowing the version of the running application's artifact. The record of versions is held by the triggering side's pipeline and the ECS Service's history
- A change to the Task definition reaching the running Service at the time of Terraform's apply. It reaches it at the time of the triggering side's next update (decision 21)

## Guarantee scope

- Guaranteed: except for the attributes in the list of decision 20, the configuration applied to the real environment corresponds to a commit on the deployment branch, and its tree matches the tree of a commit reviewed on the release line (limited to merges that passed the check of ADR-0603 decision 31). What is applied is configuration that passed verification
- Not guaranteed: that changes outside Git do not occur (only detection is guaranteed). That reality matches Git between detection and resolution
- Not guaranteed: that reality matches Git between an apply failure and the merge of the revert, or until a subsequent apply succeeds. That the apply of the revert succeeds
- Not guaranteed: that resources created outside Terraform and in neither the declarations nor the state (including missed imports) are detected as drift. The plan does not handle them
- Not guaranteed: that the scheduled drift run runs. GitHub's schedule is delayed, dropped, and disabled after 60 days of inactivity in public repositories. Failures and cancellations are notified
- Not guaranteed: that the running Task definition revision is a revision Terraform registered. That the content of a revision the triggering side registered matches Terraform's declarations (only detection after the fact. decision 23)
- Not guaranteed: that a change in Terraform's declarations reaches the running Service before the triggering side's next update (decision 21)
- Not guaranteed: that, in a use-case that uses the list of decision 20, after Terraform changes the Task definition, the change reaches the running tasks through the triggering side's update (decision 21). Verification does not include checking this in a real environment. The Contract Test checks only that the identifier of the revision the triggering side uses as its base is output
- Not guaranteed: that the Release record shows a successful apply of the fixed commit's tree to the real environment. A clean drift result shows only that there was no difference at plan time. The drift plan does not apply Policy, so the Policy result relies on the record of the Policy check of the line verification (a mock plan) (decision 25)

## Verification

- Static Analysis: the triggers of the workflow that performs apply are limited to a push to the deployment branch and a manual dispatch that takes no ref or commit as input (ADR-0602 decision 14). The push branches match those generated from the declaration (make repo-settings-check)
- Consistency check (the required `deploy-source-check-<destination>` per destination, ADR-0603 decision 35): for a Pull Request into a deployment branch, the default branch is a line in the declaration, the head is reachable from the default branch, and the tree of the merge result matches the tree of the head (decision 4, ADR-0603 decision 31)
- Operations substrate (make repo-settings-check): in the declaration, each env that has a deployment branch has exactly one deployment branch, and the lines a deployment branch receives are lines in the declaration (decision 4)
- Static Analysis confirms that workflows triggered by Pull Requests do not include apply.
- Static Analysis: the execution order of verification jobs satisfies decision 9
- Static Analysis (make oidc-job-lint): for each root that has a plan job, there is exactly one drift job, it is started only by a schedule and a manual dispatch with no inputs, it checks out the head commit of the env's deployment branch before obtaining credentials, and it leaves its result in a GitHub issue and a notification (the existence of the report job and of the failure and drift notification jobs, and the shape of `if:`)
- Static Analysis: jobs that hold the credential for writing to the repository (`contents: write`) are limited to the shape of decision 18 (`make contents-write-lint`)
- Static Analysis (HCL): `lifecycle.ignore_changes` appears only for the pairs of resource type and attribute in the list of decision 20, and does not contain `all`
- Policy Test: the Resource of the triggering role's `iam:PassRole` is limited to the use-case's Task Role and Execution Role, and to ECS tasks by the `iam:PassedToService` condition. The Resource of `ecs:UpdateService` is limited to that Service (decision 22)
- Contract Test: a use-case that uses the list of decision 20 outputs the identifier of the revision the triggering side uses as its base (decision 21)
- Unit Test (scripts/aws/tf-local, scripts/lib/ownedattrs): the excluded pairs are read from the table of decision 20, and attributes outside the table and other attributes of the same resource are not excluded
- Unit Test (scripts/aws/tf-local): drift in which only a role's `inline_policy` and `managed_policy_arns` changed is excluded only when it exactly matches the set of inline policies and attachments of the same module refreshed in the same plan. It is not excluded when a child resource is not in the state, the body differs (bodies are compared by value, regardless of whitespace, key order or how numbers are written), elements are missing or extra, an inline policy name or attachment ARN exists only in the previous value, other attributes are mixed in, there is a role with the same name in the same module, or a child cannot be read. Drift on the side of the child resources and the resources that exclusively hold lists remains (decision 12)
- Unit Test (scripts/aws/tf-local): drift in which only a bucket's `policy` and `server_side_encryption_configuration` changed is excluded only when it matches by value the bucket policy and encryption configuration with the same bucket name in the same module refreshed in the same plan, and their plans show no change. It is not excluded when a sibling resource is not in the state, the values differ (policy is compared by value regardless of whitespace, key order or how numbers are written), a sibling's plan has a change, other attributes are mixed in, the same bucket name is duplicated in the same module, a sibling cannot be read, or the copy is empty. Drift on the side of the sibling resources remains (decision 12)
- Unit Test (scripts/aws/tf-local) confirms, for the creation or update of the role's own inline policy, a new attachment of a managed policy to itself, and an update to the body of a customer managed policy attached to itself, the addition of the permission corresponding to each denial, and the order from the completion of the permission change to the start of the denied operation. It includes the creation and attachment of a policy whose ARN is undetermined in the first run, `iam:AttachRolePolicy` conditioned on `iam:PolicyARN`, `iam:CreateRole` conditioned on the per-role `iam:PermissionsBoundary`, and `iam:CreatePolicy` without conditions. It confirms that the run does not proceed to waiting in any of the following cases: a different role, policy or instance, a creation without an attachment, an update that does not change the body, a different target or condition value, an Allow that already existed, a request that cannot be evaluated, an explicit Deny, a mix of other kinds of errors, a missing or duplicated diagnostic or completion record, or an operation that started earlier in parallel.
- Unit Test (scripts/aws/tf-local) confirms that the new plan is applied only when the first permission change remains in the state of the re-plan and the writes are a subset of the creations and updates that did not complete in the first run. It includes changes that were not started after the denial, an empty remainder, and an ARN determined to match the first run's references and completion record. It confirms that the run does not proceed to apply on the reappearance of a completed change; a change in write target, operation or known value; an increase in the attributes an update rewrites; an undetermined value that cannot be matched; drift that the first apply's writes cannot explain (a role with no write, a change in another attribute, a difference in body, the ARN of an attachment that did not complete, a loss of elements, a list that does not grow, an attachment count that does not start at 0 or does not match the completed attachments, the attachment count of a managed policy that was not created, the Key Policy of a different key and a Key Policy that did not complete, a tag change on a resource that was not created and tags with values, an unreadable shape); an output change; a provider action; or an import, move, forget, deletion or replacement. It confirms that when there is only explainable drift, including copies into a role and managed policy whose creation completed and the representation of empty tags, the attachment ARN of a resource that exclusively holds a list, where the operation on that resource was not started, and the copy of a key's Key Policy, the run proceeds to the subset matching; that the reason for unexplainable drift includes the address (with the key masked) and the names of the changed top-level attributes without their values; and that a write that only started is not used as the basis of an explanation.
- Unit Test (scripts/aws/tf-local) confirms that the redo of decision 17 is limited to identity roots at the apply entry point, and runs once in the same attempt of the same job only when the same commit is still at the head after waiting and all checks of the new plan pass within the deadline. It includes workload roots, a change of head, an expired deadline, a missing check, and a second failure. It confirms that the first and final results remain in the record, and that finish writes `failure` in the outputs of the apply job from the final result. The start of the workload reads the success of the identity root's apply job that the Static Analysis above confirms, and the revert determination on the deployment branch reads its outputs.
- Unit Test (scripts/release/release): it stops without creating a tag in every case of zero declared targets; a missing, duplicated or unreadable result; one not run, skipped, interrupted or failed; a run different from the fixed commit; a drift record whose planned tree differs from the fixed commit's tree; or a drift record that is not clean. Only when every target unit succeeded does it create the tag on the fixed commit and attach the record as an asset (decision 25)

## Consequences

- The shortest time to reflect a change becomes the time including review and merge.
- Practices that change the real environment first and copy to Git afterwards are detected as drift and handled as Pull Requests.
- A separate ADR that decides the state backend is required (decision 15).
- Each application to the real environment needs a Pull Request from the release line into the deployment branch. Recovery from an apply failure becomes two merges: a revert into the release line and its promotion.
- Updating the version of the application's artifact does not require a Pull Request. In exchange, the triggering side's credentials become credentials that decide the code running in production. Decision 22 limits their scope.
- When the denial of decision 17 is hit, the identity root's apply job holds the workflow's mutual exclusion during the wait and the re-plan. Meanwhile, subsequent runs that take the same mutual exclusion wait. IAM may still deny the request after the wait. Even then, changes that succeeded in the first run remain in the real environment, and on the deployment branch, whether to revert is determined after the final failure.

## Conditions for revisiting

- When the time verification takes exceeds what incident response can tolerate
- When the number of environments grows and a single apply path can no longer express it
- When the state backend decision moves in a direction that cannot meet the assumption of decision 16 (mutual exclusion)
- When GitHub gives `GITHUB_TOKEN` a permission that allows only creating Pull Requests and not approving them (revisit "a person opens it" in decision 17)
- When a need arises to apply to a deployment branch during a hotfix (decision 4. During a hotfix, the default branch is not the release line)
- When the path of decision 21 (a change in Terraform's declarations reaches the running Service at the triggering side's next update) turns out not to hold. Reconsider Option H
- When RunTask becomes able to override a container's image (Context. The reason for the triggering side to register a revision disappears)
- When the AWS Provider becomes able to read back an organization member's Macie registration and hold it without proposing a replacement (remove the Macie exception of decision 11 and move it into the declarations)
