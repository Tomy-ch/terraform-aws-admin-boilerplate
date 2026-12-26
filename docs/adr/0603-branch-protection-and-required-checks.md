# ADR-0603: Manage branch patterns and protection settings in a single declaration, and set the criteria for required checks

- Status: Accepted
- Date: 2026-10-21
- Scope: repository-wide
- Related: ADR-0601, ADR-0602, ADR-0302, ADR-0702, ADR-0503, ADR-0103, ADR-0606

This ADR supersedes an earlier ADR that managed protection settings by reconciling the declaration with the actual state.

0021 decided how protection settings are managed and the criteria for required checks, but it did not decide **where the patterns of protected targets live**.
Another ADR held those patterns, but that ADR prescribed the format of commit messages in detail,
and **most of that prescription broke nothing when it was not followed**. This ADR drops the format prescription as a whole,
and gathers what remains (a single declaration of branch patterns, and the restriction of the merge method) here.

## Context

Branch patterns —— the protected branches, the shape of release lines, the prefixes of branch names —— are values that several places
read.

- The declaration of protection settings (which refs to protect)
- The tools that resolve the change path (where to branch from)
- The trigger conditions of CI (which pushes it runs on)
- The norms for the actors doing the work (where they must not commit)

**When the same pattern is written directly in several places, a state arises where only one of them was updated.** And this
drift shows up as a hole in protection. There is a measured case.

> The protection settings protect `hotfix/**/*`, but the local stop condition does not look at `hotfix`.
> And while a hotfix is in operation, that branch becomes the default branch, so **the local check does not stop in the very situation
> where it is easiest to step on.**

The cause was that the same pattern was written separately in the declaration and in the local judgment. Fixing one leaves
the other silently stale, and it cannot be detected until both are run.

Protection settings themselves have a separate problem. Protection settings are state the hosting service holds,
not a file in the repository. Placing a declaration does not by itself guarantee that it matches the actual state.
If it is applied only once at initialization and left alone afterwards, it **drifts without warning** in any of the following cases.

- A setting was removed from the admin console
- The declaration was changed but the apply was forgotten
- The apply partly failed

A declaration in this state answers "what it intends to enforce", not "what it enforces".
Readers read the former as the latter.

Required status checks have two pitfalls as a mechanism.

1. When a `paths:` or `branches:` filter is placed on a `pull_request` trigger, **not a single** run starts for an excluded Pull Request.
   A context that was not reported is not interpreted as "not applicable"; the check keeps waiting for the report.
   That Pull Request **never becomes mergeable**.
2. Without criteria for what goes into required, events the change did not bring in (known vulnerabilities, inherited state) turn
   red, and the Pull Request is held hostage.

This repository also has its own circumstances. Under ADR-0601 decision 4, a merge into a deployment branch
starts apply, and a commit merged into a release line is carried there as is, so
**the set of required checks is in effect the deployment gate**. Choosing what is required is a heavier judgment
than in an ordinary repository.

## Decision

### A single declaration of branch patterns

1. **A single declaration holds** the protected branches, the shape of release lines, the prefixes of branch names, the deployment branch for each env (ADR-0601 decision 4),
   and the lines from which it receives changes.
2. The readers of this declaration are the following. None of them holds the patterns itself.

   - The declaration of protection settings (the target of decision 4's apply; including the target of each ruleset, and the
     list of contexts it requires)
   - The tools that resolve the change path
   - Those trigger conditions of CI that can be generated
   - The documents that state the norms for the actors doing the work

3. Places that can be generated are generated. Places that cannot be generated read the declaration at run time. **Do not write the same pattern
   directly in two places.**

### The declaration and the actual state of protection settings

4. Protection settings are placed in the repository as a declaration, and applied from the declaration. In addition, **the repository holds a check that reconciles
   the actual state with the declaration** (ADR-0702 decisions 10-12). Protection settings include the branch protection rules and the deployment environments
   (name, deployment branch policy, whether administrators may bypass protection, and the approvers of decision 49). The pattern of an environment's
   deployment branch policy is generated from the declaration of decision 1 (decision 3).
5. The apply is not one-way. Do not adopt the form that applies once at initialization and never reconciles afterwards.
6. The actual state is obtained by means reachable with ordinary read permission, and the reconciliation check does not require administrator credentials.
7. The declaration holds **the values actually applied**. Do not adopt the form that declares "the value it should be" while only the actual state has a different value.
   The reason is that the reconciliation of decision 4 would lose its meaning. The requirement on the number of approvers (decision 21) is excepted. The approver symbol of decision 49 is resolved
   by both apply and reconciliation to the same owner's ID, so it counts as writing the value actually applied.
8. When a declared value is a temporary relaxation, the `README.md` in the same place as the declaration holds that fact, the reason and the condition for restoring it.
   The declaration file itself holds only values.

### The criteria for required

9. The criterion for putting a check into required status checks is the following.

   > That its red is **a fact about the change itself**, not about its surroundings.

10. Concretely, the targets are lint findings, failed tests, generated artifacts that drifted from their declaration, and drift between the declaration and the actual state.

11. Checks that report inherited state are not put into required. **Do not hold a Pull Request hostage over findings the change did not
    bring in.** When a report of known vulnerabilities falls under this, the blocking judgment is placed at a different trigger.

### Handling of `terraform plan`

12. The success of `terraform plan` is included in required. In a line's ruleset, the gate (decision 17) looks at the plan of each env that has that line as
    `from`. In the ruleset of a deployment branch that has an env, the plan of that env is required directly.
13. **Decision 12 is not derived from the criterion of decision 9.** The plan depends on state on the AWS side, and is not reproduced
    by a checkout alone. Admitting that it does not meet the criterion, it is placed as an exception for the following reason.

    > Under ADR-0601 decision 4, a merge into a deployment branch starts apply. Merging a change whose plan does not succeed
    > there is equivalent to **starting an apply without knowing what will be applied**.
    > A merge into a release line does not start apply, but that commit is applied as is on promotion. A plan against a release
    > line is the diff against that env's current state (the tree of the deployment branch), and
    > includes changes not yet promoted in the diff.

14. The cost of decision 12 is accepted. Changes in state on the AWS side, failure to obtain credentials, and an unreachable provider registry
    make a Pull Request unmergeable even when the change has no error. ADR-0601 decision 9 prescribes the order of
    execution, and does not cancel this cost.
15. When the cause of a red plan lies outside the change, it is not resolved by removing the plan from required. Remove the cause, or
    reshape the change so that the plan succeeds. If this situation becomes permanent, it is a condition for revisiting this ADR.

### Trigger filters

16. Do not place `paths:` on the Pull Request trigger of a workflow that reports a context a ruleset requires directly.
    `branches:` may be placed only as a list generated from the declaration of decision 1 that is the same set as the targets of the rulesets that
    require that context (decision 3). The workflows of the checks the gate (decision 17) waits for, other than the plan checks, start themselves on `pull_request`, with `branches:`,
    `paths:` and `types:` and a `concurrency` generated from the declaration of the mapping between checks and paths. The title of those workflows' runs (`run-name`) is generated as well, and carries the number
    and the base of the Pull Request.
17. Whether the checks of a Pull Request pass is decided by one gate. The gate reads a single declaration of the mapping between checks and paths from the commit of the Pull Request's
    base and from the tree of the merge result, and decides once, when it starts, the set of checks that must run on that Pull Request. A check that must run by either declaration is a check that must run,
    and a check that either declaration counts in pass or fail is counted in pass or fail. A check absent from the declaration of the merge result's tree is not waited for when it has the mark of decision 18.
    **Only the declaration holds the condition for whether a check runs.** The trigger conditions of each check's workflow are generated from the declaration, and a check
    does not skip a job by its own trigger condition. The one exception is a job that inspects nothing and only writes the check's result to the Pull Request; it runs only on the Pull Request event, and its result does not change the run's conclusion. The gate receives the result of each check that must run as the conclusion of the run that the Pull Request event started
    for that check's workflow file against the commit of the Pull Request's head (the latest attempt of the newest run). Only a run whose title shows a Pull Request number and a base that match the number
    of the Pull Request being judged and its current base is counted, and, when the base has changed, only if the run was created after the last change of the base.
    Manual and automatic changes of the base are treated alike, and their times are read from the history of the Pull Request. Any other run is treated as not yet created. It does not read commit statuses or check runs.
    The gate succeeds only when all the checks that must run succeed and the head and the base of the Pull Request have not changed since the gate started. A base that was changed and then changed back counts as changed. Until 2 minutes after the gate starts, it does not decide pass or fail from the conclusions of runs. A check whose required is false is not counted in the gate's pass or fail, and appears only in the table of the judgment.

    A check that inspects the tree after the samples are removed is marked in the declaration, and is selected not by path but by
    whether the change concerns the removal. A change that meets any of the following concerns the removal.

    - A changed line is inside a removal region, or within 3 lines of a region marker (checked against both the base and the head versions)
    - A region marker line is added or deleted
    - A file declared as the removal tool, a declaration the removal rewrites, or a path to be removed is changed
    - An added line contains the name of something to be removed

    The checks selected by whether the change concerns the removal are started together by one workflow, which judges by the same rule inside it and calls them only when
    the change concerns the removal. The plan checks are called together by one workflow after it waits for the detection of in-infrastructure code (ADR-0601 decision 9).
    The gate receives the checks one workflow calls together through that workflow's run.

    A change to a file whose regions cannot be interpreted is treated as concerning the removal. When the diff cannot be taken, the set
    of checks that must run is treated as undeterminable (decision 18). The checks skipped for a change that does not concern the removal
    are run by the line verification (decision 37).
18. The gate treats each of the following as a failure.

    - the run of a check that must run is not created within 5 minutes of the gate starting (the check is named)
    - the conclusion of the run of a check that must run is not success (including skipped, cancelled and failure)
    - a run of a declared check that must not run exists, and its conclusion is not success
    - a check present in the base's declaration is absent from the declaration of the merge result's tree, and the base's declaration does not hold, for that check, the mark that it may be removed and the reason. When the mark exists, the removed check is named in a warning
    - failing to determine the set of checks that must run
    - the change of the base that started the gate does not appear in the history of the Pull Request within 5 minutes of the gate starting
    - the runs of the checks that must run are not all completed within 60 minutes of starting (the checks not created and not completed are named)

    When the head of the Pull Request changes, the gate's run for the earlier head is cancelled, and the gate for the new head reports. When the gate's run cannot start
    (an error in the definition and so on), the gate is not reported, and merge stops. The absence of a report is treated not as a pass but as
    not reported. What gets fixed is the gate's definition; it is not resolved by removing the gate from required (decision 15).

### Consistency checks

19. The repository holds a mechanism that takes the ruleset declaration and the declaration of the mapping between checks and paths as input, and checks the following (ADR-0702).

    - For each context required directly, exactly one job that reports it exists, and it is not a job inside a reusable
      workflow
    - The Pull Request trigger of that workflow follows decision 16
    - The trigger conditions and the run title of each declared check's workflow match those generated from the declaration, and no workflow file is held by two checks.
      No workflow absent from the declaration starts on a Pull Request into the gate's target branches
    - The jobs of the gate and the line verification hold only the steps that query the runs
    - The set of checks the line verification (decision 37) receives matches the declaration in both directions
    - The workflows whose results the line verification receives (for checks started together, the grouping workflow) start on pushes to the lines without being narrowed by path, and the check workflows do not skip jobs by their own conditions (except the job that only writes the result to the Pull Request, decision 17)
    - The name of the line verification's context is not present in workflows that start on other events (decision 38)

20. The checks of decision 19, the gate and the line verification take the declarations themselves as input. None of them holds its own list
    (ADR-0702 decision 12).

### Approval requirements

21. For the requirement on the number of approvers, declare 1 or more as the value of the distributed reference implementation. Do not lower the declared value on the grounds that no human can satisfy it.
22. Under a single-maintainer setup, setting the number of approvers to 1 or more means one cannot approve one's own Pull Request, so Pull Requests to
    protected branches become permanently unmergeable. **Do not use a bypass list to resolve this.**
    A bypass circumvents all rules of that protection setting, so required status checks are disabled too, and ADR-0601
    decision 10 (whether to merge into a deployment branch = whether to apply to the real environment) no longer holds. Bypass here means the bypass actors listed in the branch
    protection rules. An environment's administrator bypass of protection is a declared value of decision 4, and
    ADR-0602 (Bootstrap with the CLI and import, and authenticate CI with OIDC) decision 14 disables it.
23. Regardless of the value of the number of approvers, the following are not relaxed. Each works independently of the number of approvers.

    - Resolution of all threads
    - Restriction of the merge method
    - Prohibition of non-fast-forward updates
    - Prohibition of deletion
    - Required status checks

    Regardless of the value of the number of approvers, the requirement for review by a code owner is not removed from the declaration. Whether this requirement
    stops merge is not independent of the number of approvers, and this ADR does not guarantee it.

### Merge method

24. The merge method of Pull Requests is limited to merge commits. Squash and rebase merge are not allowed.
25. The reason for decision 24 is to keep the conventions in one place. If squash were allowed, the subject after merging would be
    generated from the Pull Request's title, so **the checks imposed on commits would also have to be imposed on Pull Request
    titles**. The same convention would split into two targets.

### Prohibition of history rewriting

26. The prohibitions of force push, rebase merge and history rewriting are **placed as a server-side declaration**. They are not stopped by a local
    mechanism. Local blocking has means of circumvention, so it leaves a hole where "only those who circumvent it get through".
27. That the norms for the actors doing the work impose the same prohibitions does not duplicate decision 26. The former is a norm for actors;
    the latter is enforcement regardless of actor. Do not omit one on the grounds of the other.

### What this ADR does not decide

28. **This ADR does not decide the format of commit messages.** What the machine checks is limited to the set of words that denote the kind of commit,
    and that the word and the summary are not empty. Those values, and why the check is limited to that range, are held by the check's configuration file
    itself.
29. The reason for decision 28 is that when a machine imposes style, length and structure, it tips toward mass-producing **messages that satisfy the convention
    but do not communicate**. A prescription that breaks nothing when not followed is not placed as a decision.

### Who applies protection settings

30. Protection settings are applied from the declaration by a person who holds administrator credentials. Do not place credentials that can write protection settings
    in CI. An actor that can write protection settings can remove the protection itself, so the mechanism protecting those credentials cannot be stronger
    than the protection. Placing them in CI would hand them to the actors that can merge into protected branches. A forgotten apply after
    merge is caught by the administrator running the reconciliation of decision 4 locally after the apply. Do not have CI run the reconciliation on a schedule.
    The one who protects protection settings is the person who holds administrator credentials; reinforcement by CI only blurs where that responsibility lies,
    and it has no authority to fix the drift.

### The path into deployment branches

31. A Pull Request into a deployment branch (ADR-0601 decision 4) is limited to one that meets all of the following. The default branch is
    one of the lines the declaration names for that deployment branch. The head commit is reachable from the default branch.
    The tree of the merge result matches the head's tree. The head commit has a run of the line verification (decision 37) started by a push to that line,
    whose latest attempt succeeded and whose line verification job succeeded —— this is confirmed not by the name of a check but by
    the triggering event, branch, workflow file and attempt that GitHub attaches to the run, and by the job's conclusion.
    As a result, the tree of a deployment branch always matches the tree of a commit that was reviewed on that line and passed the line verification.
    It is not limited by the head's branch name —— a branch matching a protection pattern can be newly created with write permission, but only administrators
    can change the default branch. Rulesets have no rule that limits a Pull Request's head, so this is checked
    by a check the deployment branch's ruleset requires directly. No deployment branch without an env is placed
    (decision 36). The check runs with the declaration and code of the base's commit. Required checks are matched only by name and
    reporter, and can be satisfied if the workflow in the head's tree runs a job of the same name, so the procedure that merges a promotion
    performs the same confirmation before the merge, and after the merge confirms whether a check with a required name has come from a file other than the expected workflow file,
    and if it has, notifies and stops the next promotion.
32. **The check of decision 31 is not derived from the criterion of decision 9.** The name and reachability of the default branch depend on the
    current state of the default branch, and the match of trees depends on the current tree of the deployment branch; both are state outside the change. Admitting that it does not meet the criterion,
    it is placed as an exception on the grounds that a merge into a deployment branch starts apply, and nothing besides this check stops the apply of commits that skipped review and of trees
    that diverged from the release line. Only the ruleset of a deployment branch that has an env requires this check, so
    the hostage-taking of decision 11 is limited to Pull Requests against deployment branches. When the cause of red lies in state,
    do not remove the check from required; fix the state (the same as decision 15).
33. A Pull Request into the deployment branch whose env is prd goes through the admission of decision 43. Every Pull Request into a deployment branch that has an env goes through the admission of decision 46.

### Reporters of required checks

34. The actor that reports a required context is limited to GitHub Actions (the ruleset's `integration_id`). If a context is matched only by
    name, an actor with write permission can post a status of the same name through the commit status API and
    satisfy required. Since a merge into a deployment branch starts apply (ADR-0601 decision 4), spoofing a required
    check circumvents the deployment controls. The same applies to the contexts of the gate (decision 17) and the line verification (decision 37). `integration_id` does not
    distinguish the reporting workflow, so it does not prevent a Pull Request in the same repository from reporting a context of the same name
    in its own job.

### A ruleset per kind of protected target, and the line verification

35. Declare one ruleset per kind of protected target, and do not layer them in the declaration. Each line prefix is one kind, and each deployment branch is one kind.

    - Every ruleset holds by itself all the rules its target needs: the rules of decisions 21–26 and the required status checks. That another ruleset holds a rule is no reason to omit it. Rules and values on which this ADR and the declared path of changes do not depend may differ per kind.
    - The ruleset of each line prefix requires the gate. Creating a branch does not require the gate (`do_not_enforce_on_create`). The release and hotfix procedure (scripts/release/release) cuts a line from the tip of the declared base point, and that commit has no gate. Updates after creation go through the gate. At creation, the gate can be satisfied by a report of a context of the same name as in decision 34, so it does not guard by limiting the creating actor or the source of creation. Decision 31 guards the path into deployment branches.
    - The ruleset of each deployment branch directly requires `deploy-source-check-<destination>` (decision 31) for that destination, the plan of that destination's env, and the line verification. The admission for the prd destination (decisions 43 and 44) and the admission of egress allowances for each destination (decisions 46 and 48) run inside `deploy-source-check-<destination>`, and do not add contexts. `<destination>` is the env name the declaration of decision 1 maps to that deployment branch. Each context of the source check and the plan reports only the check result of its corresponding destination. These are required at the creation of the branch too, and following the tip of the destination (strict) is not required (Option I).

    The target of every ruleset and the list of contexts it requires are generated: the target from the declaration of decision 1, the contexts from that declaration, the declaration of the checks (decision 17), and the names of the gate, the source check and the line verification. The check of the declaration fails when a protected target has no ruleset, when two rulesets have the same target, and when any one ruleset lacks a rule it must hold. When rulesets are split or replaced, old and new overlap in the actual state for that time only. Delete the old ones after confirming that the new ones exist as declared; the means of deletion refuses when it cannot confirm this.
36. Every deployment branch has an env. The check of decision 31 is done by a check that the ruleset of a deployment branch that has an env requires,
    so a deployment branch without an env has no place to impose it. The check of the declaration (decision 1) fails
    a deployment branch without an env.
37. On each push to a line, all checks determined by the tree alone run against that commit's tree without being narrowed by path or by whether the change
    concerns the removal (decision 17), and are reported in one context (the line verification). Each check's workflow starts itself on the push to the line, and the line
    verification's job receives the conclusions of the runs of the checks that the push of that commit started, querying them in the same form as the gate. When a later push comes to the
    same line, the runs of the earlier push of each check and of the line verification are cancelled. As a result, the checks
    the gate skipped have also run for commits that enter a deployment branch. A commit that did not become the tip of the line
    and a commit whose run was cancelled have no success of a run on a push to the line, so even when reachable they do not enter a deployment
    branch (decision 31 confirms success by the run, not by the name).
38. Only a line verification context from a run started by a push to the line's ref counts as success. That name is not placed on a job in a workflow
    that starts on other events. The reason is that the check of a skipped job is counted as success for the same commit.
    The name alone cannot distinguish the triggering event, so the check of a Pull Request into a deployment branch
    confirms by the run's triggering event and workflow file, not by the name (decision 31).
39. **Decision 37 is not derived from the criterion of decision 9.** The line verification reports facts not about the change of a Pull Request but about
    the merged tree. Admitting that it does not meet the criterion, it is placed as an exception on the grounds that, when a promotion Pull Request does not re-run
    the checks, there is no other place to confirm that the tree entering a deployment branch passed all checks. The hostage-taking is limited to Pull Requests
    against deployment branches. When the line verification turns red for reasons outside the change, promotion
    stops. This cost is accepted; when the cause of red lies outside the change, do not remove it from required; fix the cause (the same as decision 15).

### Serializing promotion to admin

40. A Pull Request into the deployment branch whose env is admin is admitted in the job of decision 31's check (`deploy-source-check-admin`).
    The admission confirms the following with the code of the Pull Request's base commit, and succeeds only when all are met.

    - The base at start matches the tip of admin, and is still the same when the tip is re-read at the end of the judgment.
    - The latest attempt of the apply run started by the push to that tip has completed, and the apply jobs of the identity root and the workload root
      both succeeded. In a recovery that carries a code fix, the approval of decision 41 may replace this success.
    - The only open Pull Request with admin as its destination is the target one, it is not a draft, and its current head matches the head being
      judged.

    When the responses cannot be read in full, or a value cannot be identified, it fails. The admission records the Pull Request, the head, the base, the apply run and
    attempt, and whether it is a normal admission or a recovery admission. The admin plan job starts after the admission succeeds.

    The merge script that promotes to admin checks this record against the current responses right before requesting the merge. It confirms that the target Pull Request and
    head, the tip of admin, the apply run and its latest attempt and their status match the admission record, that no admin apply is incomplete,
    and that the only open Pull Request with admin as its destination is the target one. For a recovery admission, it also checks the approval of decision 41.
    On a mismatch or when the judgment cannot be made, it does not request the merge, does not use that plan, and starts over from a new admission.
41. After an apply to the tip of admin fails, a new admission is done only after the latest attempt of the apply of the same tip meets the success condition of decision 40.
    Only for a recovery promotion that carries a code fix may the owner approve that one by name. The owner starts the approval workflow and
    specifies five things: the failed base, the failed apply run and attempt, and the recovery Pull Request and its head.

    The recovery admission passes only when those five match and it confirms exactly one successful approval run whose starter is the sole owner in CODEOWNERS.
    The approval is valid only for the one named recovery promotion, and does not carry over to another attempt, Pull Request or head.
    No release by base alone is provided. The admission record keeps the fact that it is a recovery. Even where a check can be deferred on the condition of a preceding apply's success,
    the recovery admission does not meet that condition.
42. The admissions of decisions 40 and 41 are exceptions to the required criterion of decision 9. The tip of admin, the apply attempts, the open Pull Requests and
    the approval records are state outside the change, but the result of the preceding apply must be judged before the next admin plan. The admission is placed in
    the existing required job of decision 31, and does not add required contexts. When the admission fails because of state, that state is resolved
    (decision 15). The check right before merge is done by the merge script of decision 40.

### Order of promotion to production

43. A Pull Request into the deployment branch whose env is prd is admitted in the job of decision 31's check (`deploy-source-check-prd`). The declaration of decision 1 names the develop and staging deployment branches as the predecessors of the prd deployment branch. The admission succeeds only when, with the code and declaration of the Pull Request's base commit, it confirms all of the following for at least one of the predecessors.

    - The tip commit of that predecessor is a merge commit with two parents, its second parent is the Pull Request's head commit, and the tip's tree matches the head's tree.
    - There is exactly one apply run started by the push to that tip, its latest attempt has completed, and the apply jobs of the identity root and the workload root in the same attempt each succeeded once.
    - Right before returning the admission, the tip of that predecessor and the latest attempt of the apply run are still the same when re-read.

    Apply runs of other commits are not counted. When a predecessor's responses cannot be read in full, or a value cannot be identified, that predecessor does not hold. When no predecessor holds, it fails. The admission records the predecessor that held, its tip, and the apply run and attempt.
44. **Decision 43 is not derived from the criterion of decision 9.** The tip of a predecessor and the result of its apply are state outside the change. It is placed as an exception on the grounds that there is no other place to confirm that the tree entering prd was first applied, from a tree of the same repository, to both roots of the predecessor env itself. The admission is placed in the existing required job of decision 31, and does not add required contexts. The hostage-taking is limited to Pull Requests against prd. When the cause of red lies outside the change, do not remove it from required; fix the cause (the same as decisions 15 and 32).
45. When no predecessor's apply succeeds, fix it on the predecessor side. A transient failure of the same head retries the predecessor's apply; when a code fix is needed, the fixed head is promoted to the predecessor, and the Pull Request against prd is also updated to that head and the admission is taken again. No approval that removes decision 43, and no approval that substitutes for the predecessor's success, is provided. The approval of decision 41 exists to break the cycle where an admin failure blocks the promotion that fixes admin; the prd admission has no cycle where a predecessor's failure blocks the predecessor's fix.

### Egress allowances in the promotion admission

46. A Pull Request into a deployment branch that has an env goes through the admission of egress allowances in the job of decision 31's check (`deploy-source-check-<destination>`). The admission succeeds only when, with the code of the Pull Request's base commit, taking the tree of the tip commit of that deployment branch at the time of judgment as the baseline tree and the tree of the Pull Request's head commit as the candidate tree, it confirms all of the following.

    - The tree of the merge of the baseline tip and the head matches the candidate tree without conflict.
    - For each of the identity root and the workload root of the destination's env, the domains of the destinations allowed by every job that runs that root's Terraform in the candidate tree pass the destinations the baseline tree needs for that root. The needed destinations are expanded from the baseline tree's own egress declaration, Terraform configuration and region.
    - A root for which it could confirm that there is exactly one apply run started by the push to that tip, its latest attempt has completed, and exactly one apply job of that root in the same attempt succeeded, gets only the above. A root for which there is exactly one run and, in addition, either its latest attempt has not completed or the same completed attempt has exactly one apply job of that root that did not succeed, additionally gets the condition that the candidate tree does not reduce the domains of the destinations allowed by the job that runs that root's Terraform in the baseline tree. Admission under this additional condition is limited to when the baseline tree's `deploy-source-check-<destination>` is in a form that starts this admission. For a baseline tree that is not, it admits only when the success of both roots could be confirmed.
    - At the time of judgment, the only open Pull Request with that deployment branch as its destination, drafts included, is the target one, and its current head matches the head being judged.
    - After reading the open Pull Requests and right before returning the admission, the tip, the latest attempt of the apply run, and the job results read are still the same when re-read.

    The apply job used as evidence of success is the single job that, in the baseline tree's declaration, runs the apply entry point of that root. In the candidate tree too, it confirms that this resolves to exactly one job per root. The candidate tree and the baseline tree are read as data, and the code of those trees is not run. It fails when the responses cannot be read in full, when there is no apply run or two or more, when the completed attempt has no apply job of that root, when a tree or declaration cannot be read, or when the roots, the jobs that run a root, or the destinations a root needs number zero. The admission records the Pull Request, the head, the baseline tip, the apply run and attempt, the number of open Pull Requests with the same destination, whether the baseline tree is in a form that starts the admission, and the state of the evidence and the conditions imposed for each root.

    That the actual allowances of the candidate's workflows match the candidate's declaration is not confirmed in this admission; it relies on the line verification (decision 37) imposed on the same head.

    No redo right before merge is placed. What connects the admission's success to the tip at the time of merge is the one-Pull-Request condition above. A deployment branch receives changes only through Pull Request merges (ADR-0601 decision 4), and that merge requires the success of `deploy-source-check-<destination>`, which the destination's ruleset requires (decision 35). While another Pull Request with the same destination is open, no admission succeeds. When, after an admission succeeded, a Pull Request with the same destination is created, reopened, or has its base changed, the admission of that Pull Request is redone and fails. A Pull Request that failed because it observed contention is closed and reopened after the others close, to take the admission and the plan again.
47. In decision 46, the only grounds for not imposing the additional condition on a root is the success of that root's apply job from a push to the tip of the destination env itself. Neither the predecessor success of decision 43 nor the recovery approval of decision 41 substitutes for this evidence. A predecessor's success is a fact about another root and state, and a recovery approval permits carrying a fix after a failure and does not show that the apply of a deletion finished. The admin admission of decisions 40 and 41 and the prd admission of decisions 43 to 45 are imposed on top of decision 46. While the apply does not succeed, promote the fix while keeping the destinations allowed by the jobs that run that root, and carry the change that removes the allowance in a promotion after the success is confirmed. No approval that removes decision 46 is provided.
48. **Decision 46 is not derived from the criterion of decision 9.** The tip of a deployment branch, the result of its apply, and the open Pull Requests with the same destination are state outside the change. The apply of a deletion is expected to call the destinations of the resource types that remain in state, and the line's tree alone cannot confirm whether the apply of a deletion finished in that root of the destination env. It is placed as an exception on the grounds that nothing besides this admission stops a promotion that narrows a job's allowances before the success of that root's apply is confirmed. The admission is placed in the existing required job of decision 31, and does not add required contexts. The hostage-taking is limited to Pull Requests against deployment branches that have an env. While two or more Pull Requests with the same destination are open, every admission that observed the contention fails. When the cause of red lies outside the change, do not remove it from required; fix the cause (the same as decisions 15 and 32).

### Environment approvers

49. Environment approvers are declared only on the environment `<env>-ops-apply` for applying AWS writes outside Terraform (ADR-0606) and
    the environment `<env>-ops-approve` for reconfirming `approve` rows, and are not placed on other environments. However,
    for an env whose approval is the merge into the deployment branch (ADR-0606 decision 12; the registry of CI entry points holds this), no approvers are placed on `<env>-ops-apply`, and
    `<env>-ops-approve` is not declared. The declaration holds not a personal ID but one element, the symbol `repository-owner`. Apply and reconciliation resolve that symbol to the ID of the repository's owner,
    and fail if the owner is not a personal account. The reason is that the owner's ID is a fact of the repository that uses the declaration, and cannot be written in the
    distributed declaration.

    The apply sets that one person as the approver, with prevention of self-review and administrator bypass disabled. In operation by a single owner, enabling prevention of
    self-review means nobody can approve (ADR-0606 decisions 12 and 15). Reconciliation checks that the set of approver IDs is exactly the one owner
    and that prevention of self-review is disabled, and checks that environments other than the approver environments have no approvers.
    If the actual state cannot be read, it counts as drift.

    An approval environment has no role, and the kind of its deployment branch policy is the same as its paired `<env>-ops-apply`.
    When an approval environment is declared, its paired apply environment is declared too. When the apply environment of an env with approvers
    is declared, its paired approval environment is declared too.

### Compatibility of the promotion admission on lines

50. A Pull Request into a line (decision 1) gets a compatibility check of the promotion admission, and it is required. This check examines the tree of that Pull Request's merge result with the code of the tip, at the time of judgment, of each deployment branch that has an env, and succeeds only when it confirms all of the following.

    - The targets are all the deployment branches that have an env in the declaration of decision 1 of the Pull Request's base commit. That set matches the declaration of the merge result's tree.
    - The admission of decision 46 in each tip's code reads both trees in full, taking that tip's tree as the baseline tree and the merge result's tree as the candidate tree, with the same extraction and reading as the admission.
    - The shapes of the workflows, jobs, artifacts, run-names and triggering events that the admissions in each tip's code (decisions 31, 40, 43 and 46) look for on GitHub, and the keys of the admission outputs that later steps use, are present in the workflows of the merge result's tree.
    - The make entry points called by the steps of the job that checks out the base's commit and runs the admission are present in that tip's Makefile.

    The admission's reading and the list of names the admission looks for are taken from each deployment branch's tip code, and the Pull Request side's code is not used. It fails in the following cases.

    - When there are zero targets
    - When the number of targets read in full does not match the number in the declaration
    - When the tip's code cannot be built
    - When the tip's code has no entry point for reading

    A success is a fact about each tip at the time of that run.
51. **Decision 50 is not derived from the criterion of decision 9.**
    - The tip of a deployment branch is state outside the change. A tip may also roll back the admission's code with a revert.
    - When a shape of declaration the admission does not know enters a line, promotions carrying that change stop in every env, and after the merge it can be undone only by a revert.
    - It is placed as an exception on the grounds that there is no other place to stop this before the merge.

    This check is not called from the line verification of decision 37. The reason is not to stop promotion with a red on a push to a line. The hostage-taking is limited to Pull Requests into a line. When the cause of red lies outside the change, do not remove it from required; fix the cause (the same as decisions 15 and 32).
52. A change that adds a shape of declaration the admission's code reads goes in in the following order.

    1. Put in only the change to the admission's code, and promote it to each deployment branch that has an env.
    2. After that, add the shape of declaration.

    Exclusions that the test of the mapping between the registry and entry points needs in between are removed by the change that adds the shape of declaration. Decision 50 fails a change made in the reverse order.

## Alternatives considered

### Option A: Write the patterns directly in each place

The text is short, and readers do not have the effort of resolving the declaration. But a state where only one side was updated cannot be detected
until both are run. When this happens to the patterns of protected targets, a **ref believed to be protected is
not protected**.

### Option B: Manage protection settings in the hosting service's admin console

Changes to settings take effect immediately, and drift between the declaration and the actual state cannot arise in principle. But the only way to know the current settings is
the admin console, and neither the change history nor reviews remain. State that decides the deployment gate would be placed outside ADR-0601 decision 1 (Git is the source of truth).

### Option C: Prescribe even the format of commit messages

The writing is uniform, and the history looks consistent. But what becomes uniform is the form, not the content. Imposing length or style
lets through summaries that dropped information to fit the limit, and empty summaries that only polished the style.
**The check itself hides the gap between passing the check and achieving the goal.**

### Option D: CI applies protection settings with a GitHub App

Merge becomes apply, and no human procedure remains. But credentials that can remove protection are placed in CI. Workflows merged into protected
branches reach that key, and the actors that reach it can remove protection. Confirming the App's permissions and
installation target before writing does not work against an actor that uses the key directly.

### Option E: A workflow_run gate attaches a status to the head

The check of a job started by workflow_run is not counted in the required judgment (GitHub's documentation states this). Whether a status attached through the API
is counted is not in the documentation. `integration_id` does not distinguish workflows, so even if the gate's definition is on the default branch,
it does not prevent spoofing.

### Option F: The gate calls the checks as reusable workflows

One run holds every check's jobs (55 of them), a single check cannot be re-run or cancelled on its own, and the wiring and the network of reconciliation checks that keep
the calls in step with the declaration are heavy. The adopted form has each check's workflow start itself and the gate query the runs. It answers the objections to a gate that
waits for the checks as follows. Spoofing: the gate judges only by workflow runs, and a workflow run is created only when GitHub Actions starts that workflow file (it reads no
commit statuses or check runs). The path judgment: the checks' `paths:` are generated from the declaration, and a check that does not start is named and failed after 5
minutes (a drift fails closed). Runner occupation and slow checks: the 60-minute timeout and the naming of the checks not created and not completed handle them, and the
cost (the gate's wait) is accepted.

### Option G: Only split rulesets by role

The form that fills reports by skipping on path remains.

### Option H: Only the gate, with no line verification

If a promotion Pull Request does not re-run the checks, nobody confirms that the tree entering a deployment branch passed all checks.

### Option I: Make the destination's ruleset strict

The destination's tip is the merge commit of the previous promotion, and the head of the next line does not have it as an ancestor. Merging the base into the head fails the
reachability of decision 31. On the ordinary path, the next promotion does not pass to a destination that was promoted once.

### Option J: Redo the admission with a merge queue

GitHub's documentation limits merge queues to repositories owned by an Organization. Even if it could be used, every required context would have to be reported again on
the merge queue event, and the line verification (decision 38) and the admissions of decisions 40 and 43 would be rebuilt.

### Option K: On a push to the destination, retake the admission of open Pull Requests with the same destination

Until a retake run is created from the push, the earlier success is counted, and if the workflow does not start, it remains. CI needs permission to re-run or to write
statuses.

### Option L: Layer a common ruleset and a line ruleset over the targets

The shared rules are written once, and the number of rulesets is small. But relaxing a rule for one kind of branch alone requires first taking it out of the common ruleset, and what one branch is subject to is known only by reading several rulesets together.

### Evaluation

| Axis | Option A: directly in each place | Option B: admin console | Option C: prescribe format | Option D: CI applies with an App | Option E: workflow_run gate | Option F: gate calls reusable workflows | Option G: only split rulesets | Option H: no line verification | Option L: layered rulesets | Adopted |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| Security | Low (holes in protection arise) | Low (no history and no review) | Medium | Low (a key that can remove protection is placed in CI) | Medium | High | High | Low | High | High |
| Testability | Low (drift cannot be detected) | Low (nothing to check) | Medium (only the form can be checked) | High | Low (not reported cannot be told from delayed) | High | High | High | High | High |
| Contract Clarity | Medium | Low | Low (passing the check diverges from the goal) | High | Medium | High | Medium | Medium | Medium (several rulesets must be read together) | High |
| Scope Control | High | High | Low (rules keep growing) | Medium (managing the App and key is added) | Medium | Low (the calls and their reconciliation keep growing with the checks) | High | High | Medium (a change to the common rules reaches every protected target) | High |
| Cognitive Load | Low | Low | High (more attention to form) | Medium | Medium | High (one run of 55 jobs) | Low | Low | Medium | Low |

## What is deliberately given up

- Readers of the patterns getting values without resolving the declaration
- Being able to merge while the AWS side has an outage
- A state where Pull Requests are never blocked for reasons unrelated to the change
- The operation of changing protection settings in the admin console with immediate effect
- A uniform look of commit messages
- A merge of the declaration becoming the apply of protection settings as is
- Each check being visible on the ruleset as an individual required context (reading the gate's declaration shows it)
- Re-running all checks in a promotion Pull Request (replaced by the line verification)
- The gate not occupying a runner while it waits
- A re-run of a check's run changing the gate's judgment without re-running the gate
- Writing a rule shared by all protected targets in one place (decision 35; the check of the declaration catches an omission)

## Guarantee scope

- Guaranteed: for CI trigger conditions and expressions that compare refs, the branch patterns have a single source.
  The declared protection settings match the actual state at the time the reconciliation check is run. A context a ruleset requires directly
  is always reported on the Pull Requests targeted by that ruleset. When the gate succeeds, all the checks the declaration said must run
  succeeded in the newest runs that the Pull Request's events started against its head. A commit entering a deployment branch that has an env carries a success of the line verification.
  For what was merged, what gets applied was confirmed as a plan
- Guaranteed (the admin admission): the admin admission succeeds only when the conditions of decisions 40 and 41 could be confirmed in the responses read.
  The merge script checks the admission record against re-fetched responses right before requesting the merge, and on a mismatch or when the judgment cannot be made, it does not
  request the merge. This check right before merge covers only merges that go through that script
- Guaranteed (the prd admission): it admits only when it could confirm, in the responses read in the admission, that develop or staging has the head entering prd as the second parent of its tip merge commit, and that both roots succeeded in the latest attempt of the apply on the push to that tip.
- Guaranteed (the admission of egress allowances): when the admission succeeds, for the tip's tree and the head's tree that the admission read, the domains of the destinations allowed by the jobs that run that root's Terraform pass the destinations that tip's tree needs for that root. When the success of that root could not be confirmed in that tip's apply, the domains of the destinations allowed by that tip tree's jobs have not been reduced. It admits only when this could be confirmed in the responses and trees read in the admission. The admission succeeds only when the list of open Pull Requests with the same destination, read after the judgment, is the one target, and the tip and the apply evidence re-read after that have not changed.
- Not guaranteed: drift that arises while the reconciliation check is not run. That a successful plan means a successful apply. That a line is created from the tip of the declared base point (there is no rule limiting the source of creation; decision 31 guards the path into deployment branches).
- Not guaranteed (the approvers of decision 49): repositories owned by an Organization are not supported. The approver symbol is resolved to the owner's user ID, and if the owner is not a User, apply and reconciliation stop, naming the reason. The approver declaration is extended when a user who needs it appears.
  That the content of a commit message correctly explains the change. That the declaration and the actual state drift between merge and the administrator's apply
  (decision 30). That the deployment branch or the default branch advances after the check, and the merge result differs from the
  checked tree (decision 31; required checks do not require updating the base). That a Pull Request rewrites the definition of a check's job
  (decision 31; the check's code and declaration are those of the base's commit, but the job definition is from the Pull Request
  side). Comparing ref values moved to `env:`, or variables inside a shell, with strings outside the declaration.
  That norms and explanatory documents hold branch names (the fourth reader of decision 2 is not checked).
  That the actual number of approvers matches the declaration (decisions 7 and 21). That the declaration of the mapping between checks and paths covers the actual inputs of the checks.
  That the rule for whether a change concerns the removal catches every change that alters the result on the tree after the removal (in either case,
  if it does not, the gate skips them, and the line verification runs them on the line's push). That the declaration's classification of "checks determined by the tree alone" is
  correct. That a Pull Request in the same repository reports a context of the same name as the gate or the line verification in its own job
  (decision 34). The required judgment when the same commit has several gate checks of the same name (cancellation and re-run). That the gate's judgment code
  (scripts/release/ci-gate) is also from the Pull Request side. That a Pull Request rewrites the title of the runs of a check's workflow
  (as in decision 31, the definition is from the Pull Request side).
  That GitHub's `paths:` judgment matches the declaration's paths judgment (if they differ, the check is failed after 5 minutes as not started).
  That a check matching only files beyond the first 3,000 of the diff starts, since GitHub's `paths` evaluation looks at only the first 3,000 files of the diff (the gate fails it as not started, which falls on the side where merge is impossible).
  That a change to the branch declaration that narrows the targets so that a line no longer carries any plan passes the gate (the gate fails it because the workflow that calls the plans together, which the base's declaration has it wait for, does not start).
  That the queries fit within the API rate limit (beyond it, the gate waits, and fails on the timeout)
- Not guaranteed (the admin admission): even for admin, the check of decision 40 does not check the tip of the default branch or the tree of the completed
  merge. A manual merge into admin is covered by the required admission, but a merge from GitHub's UI or from a command that does not call the check is not
  covered by the check right before merge. The several responses the admission and the check right before merge read do not necessarily represent the state at the same point in time. It does not guarantee detecting
  every state transition between queries, including a manual re-run of an old run, nor that an apply re-run or another merge does not cut in between the check and
  the completion of the merge. What the recovery approval checks is the recorded starter. It does not guarantee distinguishing the owner in person from an
  agent using the same credentials. The approval workflow is started by the owner (ADR-0601 decision 19)
- Not guaranteed (the prd admission): that after the admission, the predecessor's tip moves, or the predecessor's apply run is re-run and fails. That an apply that passed on the predecessor passes on prd (env/dev and env/stg are separate roots and state from env/prd, and prd-specific inputs, permissions and AWS state are not examined). That for a merge that does not go through the merge script, the admission is re-read right before the merge.
- Not guaranteed (the admission of egress allowances): that right after a Pull Request with the same destination is created, reopened, or has its base changed, and before that admission's run is created, a merge completes on an earlier admission success for the same head (whether GitHub counts the earlier success in that interval is not in the documentation, and has not been confirmed in practice either). That two Pull Requests with the same destination created almost at the same time do not read each other because of a delay in reading GitHub's list. That the admission workflow does not start on those events. That between the admission and the merge, the apply run is re-run and its result changes (no redo right before merge is placed). That the deletion finished in real AWS (what is examined is the conclusion of the apply job). Allowances other than destination domains (loopback IPs, DNS policy). Calls that do not go through types (the backend, credential exchange), and the destinations of jobs that run Terraform without going through the `ci.mk` entry points. That state or real resources changed outside Terraform. Allowances narrowed before the baseline tree came to start this admission, other than those that do not surface because the tip's apply succeeded. That the candidate's generator and the base's reader produce different allowances from the same declaration. That a Pull Request rewrites the definition of a check's job (the same as decision 31). How an apply of a deletion whose destinations are blocked actually fails.

## Verification

- Static Analysis (make repo-settings-check): the lists of `branches` /
  `branches-ignore` in the trigger conditions of workflows and composite actions are generated from the declaration of decision 1. Expressions (`${{ }}` and the values of `if:`) do not compare
  values that hold a branch name or ref (values under `github` and `inputs`, and values derived from them by functions or operators; the rule that tells them apart is held by the
  check of make repo-settings-check) with strings not generated from the declaration. Anything that cannot be read as an expression
  does not pass
- Unit Test: the tools that read the declaration at run time (base-branch / release / repo-setup) follow inputs in which the declared branch names
  were changed
- Reconciliation check: no difference exists between the declaration and the actual state (decision 4)
- Consistency check (make required-check-lint): each item of decision 19. Counts are matched in both directions (decisions 16-20 and 38)
- Unit Test (scripts/release/ci-gate): the gate fails on each input of decision 18. Including when the declaration has zero entries or cannot be read, and when the set of
  checks that must run cannot be determined
- Unit Test (scripts/release/ci-gate and the judgment of whether a change concerns the removal): for each of the four ways of matching in decision 17,
  confirm a change that concerns the removal and one that does not. Confirm the distance from a marker with the boundary pair of 3 and 4 lines.
  Confirm that a change whose regions cannot be interpreted concerns the removal, and that the gate fails when the diff cannot be taken.
- Unit Test (the queries of scripts/release/ci-gate): confirm an expected set of zero checks, a run not created within 5 minutes, a conclusion that is not success, the 60-minute timeout,
  a conclusion that is not success on a check that must not run, a run whose title shows a different Pull Request number or base and a run whose title cannot be read (neither is counted), a run created before or at the time of the last change of the base (not counted), the presence and absence of the mark that a check may be removed,
  the 2-minute boundary, a change of the head or the base right before passing (including a base changed and changed back), the wait until the change of the base appears in the history and its 5-minute boundary, several runs and attempts of the same workflow (the latest attempt of the newest run is used), and the wait on the rate limit.
  The runs API and the clock are replaced
- Static Analysis (make check-triggers-check): the trigger conditions and the run title of each check's workflow match those generated from the declaration
- Static Analysis (make repo-settings-check): the target of each ruleset is generated from the declaration. For each line prefix and each deployment branch
  there is exactly one ruleset, and the targets of all rulesets together are the whole set of protected targets. The contexts each ruleset
  requires are the generated list. Every ruleset holds the rules of decisions 21–26 and the required status checks, writes an empty exclusion
  list, and, on whether they apply at creation, holds the value decision 35 sets for its kind
- Unit Test (scripts/repo/repo-settings): the deletion of a ruleset absent from the declaration sends no request when a declared ruleset is
  missing or duplicated, differs in anything but the number of approvers, or its bypass list cannot be read (decision 35)
- Reconciliation check: for each ruleset, there is no difference between the declaration and the actual state. No ruleset absent from the declaration exists
- Static Analysis: no bypass list exists in the declaration (decision 22)
- Static Analysis: in the environment declaration, administrator bypass of protection is disabled (decisions 4 and 22)
- Static Analysis (make repo-settings-check): approvers exist only on `<env>-ops-apply` and `<env>-ops-approve` of envs with approvers, as one element, the symbol `repository-owner`;
  `<env>-ops-apply` of an env whose approval is the merge into the deployment branch has no approvers, and has no `<env>-ops-approve` declaration;
  the paired apply environment of an approval environment is in the declaration, and the kind of deployment branch policy is the same (decision 49)
- Reconciliation check (make repo-settings-drift): the set of approver IDs is exactly the one owner, and prevention of self-review is disabled. Other environments have
  no approvers. It fails if the owner is not a personal account (decision 49; the Unit Test is scripts/repo/repo-settings)
- Static Analysis: each setting decision 23 lists, and the requirement for review by a code owner, exist in every ruleset of the declaration, and the declared number of approvers is 1 or more (decision 21)
- The required check `deploy-source-check-<destination>` for each destination, using the declaration and code of that destination's base commit, checks that the default branch is one of the declared lines, that the head is reachable from the default branch, and that the tree of the merge result matches the head's tree (decisions 31 and 35).
- A Unit Test (`scripts/repo/repo-settings`) confirms that line verification runs of the head commit whose triggering event is not push, whose branch is not a line, whose workflow file differs, whose attempt is not the latest, whose conclusion is not success, whose line verification job was skipped or failed, or with zero runs, are none counted as success and fail, and that a page that cannot be read in full fails. It confirms that the confirmation after a promotion merge fails when a check with a required name comes from a file other than the expected workflow file. It confirms that the check of the declaration fails a deployment branch without an env (decisions 31 and 36).
- A Unit Test (`scripts/release/promotion-order`) confirms, per predecessor, the second parent of the tip merge commit and the match of trees, exactly one apply run, completion of the latest attempt, and one success each of the jobs of both roots, and confirms that it succeeds when one predecessor holds and fails when none holds or the responses cannot be read in full. It includes runs of other commits, incomplete attempts, missing and duplicate jobs, zero and two or more runs, pages that cannot be read in full, the tip moving and re-runs during the judgment, a tip whose tree matches but which is not the second parent, and the cases where one predecessor cannot be read and the other holds and does not hold (decision 43).
- `make repo-settings-check` confirms that only the prd deployment branch names predecessors, and that what it names are the develop and staging deployment branches (decision 43).
- `make required-check-lint` confirms that the job of `deploy-source-check-prd` has `actions: read`, and starts the admission entry point unconditionally after the check of decision 31 (decision 43).
- The consistency check between the declaration and workflows confirms that each destination's ruleset directly requires that destination's source check and plan, and that each context is reported only by the job of the corresponding destination. `make repo-settings-check` confirms that each required context has the GitHub Actions `integration_id` (decisions 34 and 35).
- The Go tests of `scripts/release/promotion-lock` use fake GitHub REST responses to confirm the normal and recovery admissions, and the success and
  failure of the check right before merge. They cover the tip updating during the judgment, a retry of the apply of the same commit, a stale success left after cancellation, an incomplete apply, a change of the target
  Pull Request or head, and a mismatch of the five items of the approval, a start by someone other than the owner, and duplicate approvals. They confirm that responses with unfetched pages, a count
  mismatch, a missing required field, or a next page pointing to another query fail as undeterminable (decisions 40 and 41)
- `make oidc-job-lint` checks the dependency by which the admin plan job waits for the admission to succeed. Go tests confirm that the entry point of the check right before merge
  (`merge-check` of `scripts/release/promotion-lock`) returns exit code 1 on a mismatch, 2 when undeterminable, and 0
  only on success. Through make's `promotion-lock-merge-check`, every failure becomes make
  exit code 2. That the merge script stops the merge on that exit code is not checked in this repository. What tests with fake responses can confirm is limited to the judgment and the control flow. For GitHub's real responses, that the approval run's
  `display_title` matches the expanded `run-name`, and that `triggering_actor` represents the starter being judged, have not been confirmed
  (decisions 40 and 41)
- The required `plan-admin-identity` decides the required stages from the PR's promotion path. On a promotion to the management account, it fails if it cannot receive the lock. A normal promotion requires the evaluation of all rows of the preceding version and the permission check of the candidate; a recovery promotion requires checking a valid release and the permission check of the candidate without deferral. `ci-finish` checks that the required stages of each path succeeded, and treats a stage that did not run as a failure. `oidc-job-lint` detects a missing workflow step that hands over the lock. The run-time values and the success of the stages are checked by `plan-admin-identity`.
- A Unit Test (`scripts/release/promotion-egress`) confirms that a candidate that removes the last allowance for a needed destination in the same change as the module, a candidate that removes an allowance after the tip's apply failed, was skipped, or succeeded for only one root, and a candidate that keeps the type but removes only the region (both the block's region and the provider's region) fail, and that a candidate that removes an unneeded allowance after that root's success succeeds. It includes the chain from a successful starting point through a failure in the first stage, a failure of a fix that keeps the allowance, a rejection of the second stage, and a success of the second stage after that root's success. It includes that zero and two or more apply runs, pages that cannot be read in full, duplicate and missing jobs, drift of the tip and base from before the judgment, the tip moving and re-runs during the judgment, unreadable trees and declarations, zero roots, jobs, types or destinations, a candidate where the apply job does not resolve, and a non-success on a baseline tree not in a form that starts the admission, fail. It includes that even with records of both a prd predecessor's success and an admin recovery approval, the condition is not relaxed without the destination root's success. It includes that the cases where another open Pull Request with the same destination (drafts included) exists, where the target is not in the list, where the target's current head differs, and where the list has a next page fail, and that the tip moving after the list is read fails on the re-read (decisions 46 and 47).
- `make required-check-lint` confirms that, for each deployment branch that has an env, the job of `deploy-source-check-<destination>` has `actions: read` and `pull-requests: read`, and starts this admission's entry point unconditionally after the check of decision 31 and the admissions of decisions 40 and 43. `make oidc-job-lint` confirms that the `run:` of the admission job the admin plan job waits for is limited to the entry points of decisions 31, 40 and 46 (decision 46).
- The Unit Tests of `scripts/release/promotion-egress`, `scripts/release/promotion-order` and `scripts/release/promotion-lock` confirm the following (decision 50).
  - The admission's reading entry point goes through the same extraction and reading as the admission, and fails on the following.
    - A CI entry point of a kind absent from the registry
    - A `ci-` target not named as a non-entry point
    - A mismatch between the archive and the tree
    - A SHA that is not a commit
  - The contract of the names the admission looks for and the output keys matches how the admission's implementation looks for them.
- The Unit Test of `scripts/repo/repo-settings` confirms that the contract of the line verification's workflow, triggering event and job that the source check (decision 31) looks for matches how the source check's implementation looks for them (decision 50).
- The Unit Test of the compatibility check confirms that the following fail.
  - Zero targets
  - A mismatch in the declared set
  - A tip that cannot be built
  - A tip without the entry point
  - Jobs, artifacts, run-names and output keys absent from the merge result's tree, triggering events the workflows of the merge result's tree do not have, and make entry points absent from that tip's Makefile
- `make required-check-lint` confirms that the compatibility check is called from the gate of Pull Requests into a line, and not from the line verification (decisions 50 and 51).

## Consequences

- Changes to protection settings are made as changes to the declaration and their apply. A change in the admin console appears as a difference the next time the reconciliation check is run.
- There can be periods when Pull Requests cannot be merged because of circumstances on the AWS side (decision 14).
- The format of commit messages is held by the check's configuration file, and ADRs are not involved.
- A Pull Request that changes the declaration leaves a procedure for the administrator to apply it after the merge (decision 30).
- Each merge into a line makes the line verification run all checks once.
- A promotion Pull Request cannot be merged until the line verification finishes.
- Ruleset applies become several, and apply and reconciliation are done per ruleset.
- When the gate's definition breaks, merge stops for every Pull Request (decision 18).
- Promotion to prd waits for the completion of the apply of develop or staging.
- A promotion that removes the last allowance for a needed destination does not pass the admission until the tip's tree the admission read no longer needs that destination, and the success of that tip's apply of that root can be confirmed.
- A change that alters how egress declarations are written and what they mean, the shape of workflow jobs, or the shape of CI entry points is used only after its readers are first promoted to each deployment branch. A change made in the reverse order is failed by the compatibility check at the stage of the Pull Request into the line (decisions 50 and 52).
- The result of the compatibility check of a Pull Request into a line can change when the tip of a deployment branch moves. If a tip rolls back the admission's code after a green, the promotion admission stops it (decisions 31 and 46).
- In an env whose tip, not in a form that starts the admission, has a failed apply, the change that adds the admission itself cannot be promoted. Make the apply succeed first.
- While two or more Pull Requests with the same deployment branch as their destination are open, none passes the admission. Decide the one to keep, close the others, then reopen that one to take the admission and the plan again.

## Conditions for revisiting

- When red plans come to occur permanently for reasons outside the change (decision 15)
- When the number of maintainers changes and the requirement on the number of approvers is revisited
- When the hosting service changes how contexts that were not reported are handled
- When the readers of branch patterns increase and a single declaration can no longer express them
- When it is documented that workflow_run jobs or statuses attached through the API are counted in the required judgment
- When merge queues or the `workflows` rule become available in this repository
- When a means of `integration_id` that can distinguish the reporting workflow becomes available
- When the number of plans the gate of the lines waits for increases and the wait becomes long
- When the configurations of both develop and staging diverge from prd, and the success of a predecessor's apply no longer indicates the prospects of prd's apply (decision 43)
- When apply comes to leave each root's success as a record the admission can read (how decision 46 reads the evidence)
