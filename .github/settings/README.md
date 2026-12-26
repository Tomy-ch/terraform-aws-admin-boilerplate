# Repository settings

This directory stores repository-level GitHub settings as JSON (branch patterns, branch rulesets, the checks the Pull Request gate calls, the required checks per usecase, deployment environments, Private Vulnerability Reporting, and label definitions). It exists so that a repository derived from this boilerplate is configured reproducibly instead of by clicking through the Web UI.

## Reconciling declaration and actual state

The protection settings —— `rulesets/`, `environments.json`, `private-vulnerability-reporting.json` —— are applied from the declaration and reconciled against the actual state (ADR-0603 decisions 4-6). `scripts/repo/repo-settings` owns the judgement.

| Operation | make | What it rewrites | Who |
| --- | --- | --- | --- |
| Generate | `repo-settings-apply` | The generated region of the ruleset declarations ("rulesets/"), `on.push.branches` of the apply workflow, and the lines carrying the marker `# branch-set: <set>` | Anyone |
| Declaration consistency | `repo-settings-check` | Nothing | CI (required) |
| Reconcile | `repo-settings-drift` | Nothing (GET only) | A person, locally (anyone) |
| Apply | `setup-branch-protection-apply` / `setup-environments-apply` / `setup-vulnerability-reporting-apply` | GitHub rulesets / environments / Private Vulnerability Reporting | A person holding administrator credentials |
| Create a deploy branch | `setup-deploy-branch-create DEPLOY_ENV=<env>` | A GitHub branch (creates the env's deploy branch from the head of the default branch; fails if it exists) | A person holding administrator credentials (once, in step 4 of [`docs/setup/bootstrap.md`](../../docs/setup/bootstrap.md)) |
| Confirm a deploy branch | `deploy-branch-exists DEPLOY_ENV=<env>` | Nothing (GET only; fails if the env's deploy branch does not exist) | A person, locally (before the apply in step 4 of [`docs/setup/bootstrap.md`](../../docs/setup/bootstrap.md)) |

- An administrator applies a Pull Request that changes the declaration after it is merged. The exception is renaming a required context of the lines ("Renaming a required context of the lines"). CI does not write protection settings (ADR-0603 decision 30). `make setup-repo` also calls the apply.
- A person runs the reconciliation locally. A person guards the protection settings with administrator credentials, and a scheduled CI run does not watch them a second time. Run `make repo-settings-drift` after an apply and whenever you suspect a setting changed in the admin UI; it fails on drift. The fix is a Pull Request that moves the declaration to the actual state, or re-applying the declaration (ADR-0601 decision 13).
- Rulesets are matched to the actual state by name. For each declared ruleset, `make setup-branch-protection-apply` builds and sends a POST if it does not exist and a PUT if it drifted. It does not delete a ruleset whose name is not in the declaration; it only prints the name. `make repo-settings-drift` reports it as drift, and a person deletes it or adds it to the declaration. If two rulesets with the same name exist in the actual state, both reconciliation and apply fail (apply sends nothing).
- Delete an undeclared ruleset with `make setup-ruleset-delete-undeclared RULESET=<name>`. Use the name of the undeclared ruleset that `make repo-settings-drift` printed. The entry point deletes nothing and fails for a name in the declaration, and when zero or two or more rulesets match the name, and when it cannot confirm that every declared ruleset exists as declared (a lower required approval count does not stop it). Run it with administrator credentials, and after the deletion confirm with `make repo-settings-drift` that the name is no longer reported.
- The apply does not delete undeclared environments. Deleting one loses its secrets with it; the reconciliation reports it, and a person deletes it or adds it to the declaration.
- **Reconciliation with read permission does not look at a ruleset's `bypass_actors`.** GitHub returns this value only to callers with write permission on the ruleset (ADR-0603 decision 6). Without that permission, the reconciliation prints "not applicable" and does not count it as compared. That `bypass_actors` is empty is checked on the declaration side by `repo-settings-check`, and on the actual side when an administrator runs `make repo-settings-drift` with their own credentials.

## branches.json

The single declaration of branch patterns (ADR-0603 decision 1). `deploy` lists the deploy branches (branches protected by a fixed name), and `lines` holds, per role, the branch lines expressed by a prefix (ending in `/`). The protected set is the union of the two. `revert` is the prefix (ending in `/`) of the revert branches that undo a failed apply, and is not protected. If it is missing or overlaps a `lines` prefix, `repo-settings-check` fails ("Reverting a failed apply" in [`.github/workflows/README.md`](../workflows/README.md)).

| Key | Meaning |
| --- | --- |
| `lines.release` | The release line prefix. The line that `make base-branch` picks the latest of, and that `make tag-*` (after the tag) and `make branch-*` cut |
| `lines.hotfix` | The hotfix line prefix. The line that `make hotfix-patch` cuts |
| `line_version` | The shape of the version that follows the prefix in a line name. Only `v<major>.<minor>.<patch>` is accepted, and tag versions have the same shape |

There are two roles, `release` and `hotfix`. Neither can be omitted, and they cannot share a prefix.

A **deploy branch** is a fixed-name protected branch, one per env; a merge into it triggers the apply to that env (ADR-0601 decision 4). The release line (`release/*`) and the hotfix line (`hotfix/*`) are lines that collect changes, and do not apply to an env that has a deploy branch. Each element of `deploy` has this shape.

```json
{ "branch": "admin", "env": "admin", "from": ["release/"] }
```

| Key | Meaning |
| --- | --- |
| `branch` | The deploy branch name. It is included in the protected set |
| `env` | The branch's env. One of the envs of `deployment-identity`, and it requires an environment declaration for that env (checked by `repo-settings-check`). A merge into the branch applies only when the env's root (`env/<env>/`) and an apply job exist |
| `from` | The list of line prefixes the deploy branch receives changes from. Each element is one of `lines`, without duplicates. Only an element with `env` has it, and when it does, at least one entry is required |
| `release_base` | The marker for the branch that is the base for tagging and cutting new lines. Place exactly one in the declaration. If it has `env`, initialization does not create it (the initial default branch is the first release line), and `make tag-*` and `make branch-*` fail until `make setup-deploy-branch-create` creates it |

- A Pull Request into a deploy branch can be merged only when the default branch is one of the lines in its `from`, the head commit is reachable from the default branch, and the tree of the merge result equals the head tree (ADR-0603 decision 31). The required `deploy-source-check-<env>` checks this ("Apply job" in [`.github/workflows/README.md`](../workflows/README.md)).
- The elements with `env` correspond exactly to the `env` values that the roots under `env/` pass to `deployment-identity`. `repo-settings-check` checks that each `env` has one deploy branch and that every element with `env` names an `env` of `deployment-identity`. An env without a deploy branch fails.
- `repo-settings-check` fails on: a duplicate `branch`, a duplicate `env`, a `from` that is not in `lines` or is duplicated, an empty `from` on an element with `env`, a `from` on an element without `env`, a missing `lines` role or overlapping prefixes between roles, a `line_version` that is not `v<major>.<minor>.<patch>`, and zero or two or more `release_base`.

The readers are as follows. All go through the same reader (`scripts/lib/branchdecl`).

- Generated from here: the include and the required contexts of the ruleset declarations ("rulesets/"), the environments' deployment branch policies, and the workflow triggers. The `on.push.branches` of an apply workflow (one whose job `environment:` is `<env>-<role>` for a role of a kind triggered by `push`; a job that leaves the lock that runs `make ci-hold-*` is triggered only by `workflow_dispatch` even with the same environment, so it is not counted) is the single deploy branch of that env, and the other workflows generate the lines carrying the marker `# branch-set: <set>` (the list of sets is in "Trigger policy" in [`.github/workflows/README.md`](../workflows/README.md)). `make repo-settings-apply` rewrites them, and `repo-settings-check` fails on drift
- Read at run time: `scripts/release/ci-gate` (gate and line verification: whether the base is a line or a deploy branch, and the `from` of the deploy branch of the `plan_env` env; on a Pull Request it reads from the trees of the base commit and of the merge result), `source` (`deploy-source-check`) and `deploy-branch`, `create-deploy-branch`, `deploy-branch-exists` (`make setup-deploy-branch-create`, `make deploy-branch-exists`) of `scripts/repo/repo-settings`, `scripts/aws/apply-revert` (the `revert` prefix and the deploy branches' `from`), `scripts/release/base-branch` (`lines.release` and `line_version`), `scripts/release/release` (`release_base`, the line role prefixes and `line_version`), `scripts/repo/repo-setup` (the deploy branches without `env`, the `lines.release` prefix, the line prefixes)

## environments.json

The declaration of deployment environments. The declaration is the full set of actual environments, and the reconciliation reports an actual environment that is not declared —— a workflow that references a nonexistent environment makes GitHub create an environment of that name without protection.

| Key | Meaning |
| --- | --- |
| `name` | The environment name. `<env>-<role>` (role is a role in the registry of `scripts/lib/cientry`) is a copy of the name that the trust condition of a `usecases/deployment-identity` role names. `repo-settings-check` checks that, for each `env` the roots under `env/` pass to `deployment-identity`, the names of the roles of the kinds targeting that `env` (only that env, if the kind restricts its target envs) are all present, and that no `<env>-<role>` name exists that matches no `env` or names a role not created for that `env` (the proviso of ADR-0501 decision 5, deployment-identity/ADR-0001 decision 1). The exact match between the registry roles and the roles `deployment-identity` creates is checked by the tests of `lib/cientry` |
| `deploy_from` | `protected` (protected branches only), `protected-and-pull-requests` (the same plus the Pull Request ref `refs/pull/*/merge`), `deploy-branch` (only the single deploy branch of the named env; usable only for `deployment-identity`'s `<env>-<role>` names), `any` (no deployment branch policy) |
| `can_admins_bypass` | Administrator bypass of protection. Only `false` is accepted (ADR-0602 decision 14) |
| `reviewers` | Reviewers (ADR-0603 decision 49). Only the one-element list `["repository-owner"]` of the symbol `"repository-owner"` is accepted. Required on the ops-migrate apply environment `<env>-ops-apply` and the approval environment `<env>-ops-approve` of an env that has reviewers; other environments cannot have it, including as an empty list. For an env whose approval is the merge into the deploy branch (`OpsMergeApproved` of `scripts/lib/cientry`; dev today), `<env>-ops-apply` cannot have it, and that env's `<env>-ops-approve` cannot be declared (ADR-0606 decision 12) |

- Patterns are not written in this file. They are expanded from `branches.json` each time according to the kind of `deploy_from`. The `*` in an environment pattern does not match `/`, so `lines` allows only one level (`release/*`). This is narrower than the set the rulesets protect, so the allow side falls toward the narrower one.
- The role in the name suffix determines `deploy_from`. A name for a role of a kind triggered by `pull_request` in the registry accepts only `protected-and-pull-requests`, and names for other roles accept only `deploy-branch`; `repo-settings-check` checks this (ADR-0602 decision 14). An environment of a kind not triggered by `pull_request` cannot be used from a new branch that matches a protected pattern.
- For a workflow that references a new environment, create that environment from the declaration with `make setup-environments-apply` and place the required secrets before merging. If you merge first, the workflow that runs makes GitHub create an unprotected environment. Step 5 of [`docs/setup/bootstrap.md`](../../docs/setup/bootstrap.md) owns the procedure.
  - A change that adds a role whose trust condition is an environment follows the same procedure before the role is created, even if it does not yet add a workflow that references that environment. A role's trust condition is restricted by the environment name, and the branch restriction is held by the environment (ADR-0602 decision 14); if the role exists without the environment, a branch that writes that name into a workflow makes GitHub create an unprotected environment and can assume the role.
- The approval environment `<env>-ops-approve` has no registry role and is determined by its paired `<env>-ops-apply`. Its `deploy_from` accepts only the same value as the pair, and its pattern is expanded from the pair's env. `repo-settings-check` fails on declaring only one of the two. However, `<env>-ops-apply` of an env whose approval is the merge into the deploy branch has no pair. The job of an ops-migrate approval-only run uses it (ADR-0606).
- Only environments that declare `reviewers` have reviewers.
  - The apply (`make setup-environments-apply`) reads `owner` of `GET /repos/{owner}/{repo}`, and fails without sending anything if its `type` is not `User`. If it is `User`, it resolves the symbol to its `id` and sends `reviewers` as `[{"type": "User", "id": <id>}]` and `prevent_self_review` as `false`. The owner is the only reviewer, so if the owner could not approve a run they started, nobody could approve it.
  - The reconciliation (`make repo-settings-drift`) reads `reviewers[].type`, `reviewers[].reviewer.id` and `prevent_self_review` of `required_reviewers` in `protection_rules`, and requires that the reviewers are exactly the owner (`User`), one entry, and that `prevent_self_review` is `false`. It fails if it cannot read the owner.
  - Other environments have no reviewers, no environment has a wait timer, and the reconciliation requires that neither exists in the actual state. This is a choice not to use the mechanism ADR-0601 decision 7 makes optional, except for ops-migrate approval.
  - Other environments have no reviewers because a single maintainer is the only person who can approve. <!-- sample:line -->
- `copilot` is the environment the Copilot coding agent creates. It is included in the declaration with administrator bypass disabled.
- `can_admins_bypass` is a value not documented in GitHub's REST documentation. The apply sends it, and the reconciliation looks at the value in the response. If the reconciliation still reports "bypass enabled" after the apply, clear "Allow administrators to bypass configured protection rules" in the environment's settings screen.

## rulesets/

The declarations of branch rulesets. Place one file per kind of protected target —— each line role and each deploy branch —— and have each file hold every rule its target needs (ADR-0603 decision 35). No target is covered by two rulesets, so changing one kind does not move another. The file name without `.json` is the ruleset's `name`, and the reconciliation matches rulesets to the actual state by this name.

| File | Target (include) | Required contexts | `do_not_enforce_on_create` |
| --- | --- | --- | --- |
| `<line role>.json` (`release.json`, `hotfix.json`) | The line of that role (`<prefix>**/*`) | `ci-gate` | `true` |
| `<branch>.json`, one per deploy branch | That deploy branch | In order: `deploy-source-check-<env>`, the `contexts` of the checks in `checks.json` that have that env as `plan_env`, `line-gate` | `false` |

A person writes the files. `make repo-settings-apply` generates only two regions, the include and the list of required contexts (with their `integration_id`), from `branches.json` and `checks.json`; editing these regions by hand makes `repo-settings-check` fail. `repo-settings-check` also fails on the following.

- A line role or a deploy branch in `branches.json` has no file. The generator does not create one: copy a file of the same kind (line or deploy branch), change `name` to the file name, and run `make repo-settings-apply`
- `name` differs from the file name, or one of `deletion`, `non_fast_forward`, `pull_request` and `required_status_checks` is missing. Having `code_quality` is not required —— it is not among the rules ADR-0603 decision 23 says not to relax, and if the underlying feature is not enabled it blocks the merge of every Pull Request (see "`code_quality` needs the underlying feature to report first" below), so a person decides whether to put it in the declaration
- Two rulesets have the same target, or the targets of all rulesets together do not equal the full protected set
- `do_not_enforce_on_create` is missing or is not the value in the table, or the ruleset of a deploy branch does not state `strict_required_status_checks_policy` as `false`
- `rulesets/` contains a `.json` other than the declared rulesets (it is neither applied nor reconciled, and reads as if a protection that should be gone were still declared)
- `plan_env` in `checks.json` names an env that has no deploy branch with `env` (that plan is required nowhere)
- A key contains anything other than lowercase letters, digits and `_`, or is duplicated (the value checked and the value sent to GitHub could differ)
- Missing declared content of the rules below (required approval count, bypass enumeration, `enforcement`, `target`, an explicitly empty `exclude`, `integration_id`)

The declared content of each rule is as follows.

| Rule | Declared content |
| --- | --- |
| `deletion` | The target branch cannot be deleted. |
| `non_fast_forward` | Force-pushes to the target branch are rejected. |
| `pull_request` | Changes to the target branch go through a PR only. One approval, dismiss existing approvals on push, no re-approval required after the last push, all review threads resolved, CODEOWNERS review, an additional approval for unattributed changes, merge method limited to merge commit (squash and rebase merge excluded; ADR-0603 decision 24). |
| `code_quality` | Blocks on GitHub's code quality rule at `errors` severity. |
| `required_status_checks` | Merge only after all declared checks succeed. Each context has `integration_id` (GitHub Actions), and a status of the same name reported by anything other than Actions cannot satisfy it (ADR-0603 decision 34). `repo-settings-check` fails on a missing one. |

### Applying `pull_request` to a single-maintainer repository

On GitHub you cannot approve your own PR. With `required_approving_review_count: 1` and an empty `bypass_actors`, a repository whose only participant is its owner has no human who can satisfy this rule, and every PR into a protected branch becomes permanently unmergeable. Even so, the declared value is not lowered (ADR-0603 decision 21). Nor is this solved by listing the maintainer in `bypass_actors` (decision 22 of the same).

### Lowering only the actual required approval count

In a repository with nobody able to approve, a person lowers only the actual required approval count by hand. A required approval count lower than the declaration is the exception of ADR-0603 decision 7, and `make repo-settings-drift` reports it separately from other drift (`splitApprovalCount` of `scripts/repo/repo-settings`). The declared value stays at 1 or more (decision 21), and `bypass_actors` is not used (decision 22). The actual 0 is a relaxation until someone who can approve joins. When they join, skip step 1, restore the declared value with `make setup-branch-protection-apply`, and confirm that `make repo-settings-drift` reports no exception.

`make setup-branch-protection-apply` restores a ruleset whose required approval count is lower than the declaration to the declared value. Therefore, do the following after every apply.

1. In the applied tree, send every ruleset with the approval count set to 0, with administrator credentials. The declaration files do not change. The command sends to the repository `gh` resolves for the clone; if you passed another one to the apply with `REPO_SETTINGS_REPO` or `GITHUB_REPOSITORY` (`REPO_SETTINGS_REPO` wins when both are set), replace `{owner}/{repo}` with it, and pass it to step 2 as well. Confirm that the output has one line per file in `rulesets/` and that every line ends in 0

   ```sh
   ls .github/settings/rulesets/*.json | xargs -n1 sh -c 'n=$(basename "$1" .json) &&
     id=$(gh api "repos/{owner}/{repo}/rulesets?includes_parents=false&per_page=100" \
       --jq "[.[] | select(.name == \"$n\") | .id] | if length == 1 then .[0] else error(\"not exactly one: $n\") end") &&
     jq "(.rules[] | select(.type == \"pull_request\") | .parameters.required_approving_review_count) = 0" "$1" |
     gh api -X PUT "repos/{owner}/{repo}/rulesets/$id" --input - \
       --jq "[.name, (.rules[] | select(.type == \"pull_request\") | .parameters.required_approving_review_count)] | @tsv"' sh
   ```

   In the GitHub screen, the same value is "Required approvals" under "Require a pull request before merging" of each ruleset
2. Run `make repo-settings-drift` and confirm that all drift sits under `ADR-0603 決定7 の例外（承認者数の要件）に当たるずれ` (drift under the exception of ADR-0603 decision 7, the required approval count). The reconciliation counts this exception as drift too and ends in failure, so judge by zero drift outside the exception, not by the exit code

### Renaming a required context of the lines

A Pull Request that renames the job behind the required context of the line rulesets (`release.json`, `hotfix.json`) reports only the new name, while the actual ruleset still requires the old one, so it cannot be merged first and applied afterwards. A person applies the declaration just before the merge.

1. Get the Pull Request to where the new context and every other check succeed, and stop other merges into the lines
2. In the tree of that Pull Request, replace only the line rulesets with administrator credentials. Do not use `make setup-branch-protection-apply`: it also sends every other ruleset the Pull Request changes, and restores a lowered approval count ("Lowering only the actual required approval count"). If the actual required approval count is not lowered, replace the `jq` line of the command with `cat "$1" |`, which sends each file as declared. The repository it sends to is decided as in that section; replace `{owner}/{repo}` and pass the same repository to step 3 in the same case

   ```sh
   ls .github/settings/rulesets/release.json .github/settings/rulesets/hotfix.json | xargs -n1 sh -c 'n=$(basename "$1" .json) &&
     id=$(gh api "repos/{owner}/{repo}/rulesets?includes_parents=false&per_page=100" \
       --jq "[.[] | select(.name == \"$n\") | .id] | if length == 1 then .[0] else error(\"not exactly one: $n\") end") &&
     jq "(.rules[] | select(.type == \"pull_request\") | .parameters.required_approving_review_count) = 0" "$1" |
     gh api -X PUT "repos/{owner}/{repo}/rulesets/$id" --input - \
       --jq "[.name, (.rules[] | select(.type == \"pull_request\") | .parameters.required_approving_review_count)] | @tsv"' sh
   ```

3. If only one of the two succeeds, run step 2 again. Confirm with `make repo-settings-drift` in the tree of that Pull Request that neither line ruleset has drift outside the approval count exception, then merge the Pull Request immediately, and run `make repo-settings-drift` in the merged tree
4. Bring the rename into every other line that still takes Pull Requests, with one Pull Request per line. Each line ruleset covers all lines of its role at once, and a line without the rename keeps reporting the old name, so nothing else can be merged into it. A new line is cut from the release_base deploy branch, so promote the rename before cutting one
5. Merge the line into each open Pull Request that targets it, and push. Promotion Pull Requests need nothing: their rulesets do not require this context. A rerun alone can keep using the workflow of the old merge result, which reports the old name

Each request replaces the whole list of required checks of one ruleset, so there is no moment without a required check. If the Pull Request cannot be merged after step 2, run step 2 again in the tree of the line to return to the old name.

### `code_quality` needs the underlying feature to report first

GitHub's guidance is to confirm, **before** declaring a Code Quality threshold in a ruleset, that the Code Quality workflow runs and reports results to PRs. Declaring it without that confirmation can make this rule block the merge of every PR. Enabling the feature is a repository-level operation outside this directory, so do not assume it is harmless when the feature is disabled; confirm before applying.

### A required status check needs a reporting path on the PRs its ruleset targets

A context made required is limited to one whose red is a fact about the change itself
(ADR-0603 decisions 9-11). Checks that report inherited state are not included. Fetching a tool at a pinned version
(including the TFLint ruleset and the providers pinned by the canonical in `providers/`) can go red on an outage at the source, but
a rerun clears it and it does not change the verdict. The exceptions are the "Exception" rows of the next table, and all of them limit the ruleset carrying the required check to
that of a deploy branch.

| ruleset | Required context | Exception |
| --- | --- | --- |
| Each line (`release`, `hotfix`) | `ci-gate`. The gate calls the checks in `checks.json` and judges ("Pull Request gate" in [`.github/workflows/README.md`](../workflows/README.md)) | None |
| Each deploy branch (`<branch>`) | `deploy-source-check-<env>` (`<env>` is that deploy branch's `env`) | ADR-0603 decision 32. It depends on the default branch's name and reachability and on the current tree of the deploy branch, and can go red even when the change has no error. The check code and declaration used are those of the Pull Request's base commit. `deploy-source-check-<env>` is reported only on Pull Requests to that destination, so a result for another destination on the same head commit does not satisfy that destination's required check. The shared `deploy-source-check` that does not distinguish destinations is not made required ("Path to deploy branches" in [`.github/workflows/README.md`](../workflows/README.md)) |
| Each deploy branch (`<branch>`) | The plan verdicts per root of that env (`plan-<env>-identity`, `plan-<env>-workload`) | ADR-0603 decisions 12-14. They depend on AWS state and on obtaining credentials, and can go red even when the change has no error. On fork and Dependabot Pull Requests they fail at the refusal step, so those cannot be merged |
| Each deploy branch (`<branch>`) | `line-gate` | ADR-0603 decision 39. The result of running, on each push to a line, every check decided by the tree alone on that commit's tree; if it goes red for a reason outside the change, promotion stops |

`checks.json` holds the list of checks the gate calls. Grouped, they are as follows.

| Group | Checks (`name` in `checks.json`) |
| --- | --- |
| Check configuration and definitions | `repo-lint` (parts: `actions-lint`, `docker-lint`, `egress-check`, `pin-actions-check`, `pin-images-check`, `pin-runners-check`, `repo-settings-check`, `md-lint`, `hygiene`, `tidy-check`), `commitlint`, `zizmor` |
| Drift between declaration and implementation | `tool-cooldown`, `go-cooldown`, `aws-cli-signature`, `versions-check` |
| Sample removal | `sample-remove-check`, and `sample-remove-scan`, `sample-remove-tree`, `removed-tree-verify` (`select` is `removal`) <!-- remover:line --> |
| Code and configuration | `secret-scan`, `go-lint`, `go-test`, `terraform-gates`, `checkov`, `kics`, `semgrep`, `trivy-config` |
| plan (the exception of ADR-0603 decisions 12-14) | `terraform-plan-admin` |
| Not counted toward the verdict (`required` is `false`) | `govulncheck`, `trivy-fs`, `trivy-secret`, `trivy-release-gate` |
| Not counted toward the verdict (requires GitHub Code Security) | `dependency-review` <!-- github-code-security:line --> |
| Not counted toward the verdict (requires SonarCloud) | `sonarcloud` <!-- sonarcloud:line --> |

**When you add a context to a ruleset, confirm that the job reporting it always reports on the Pull Requests that ruleset targets.**
GitHub does not read a missing check as "not applicable"; it keeps waiting, and that pull request never
becomes mergeable. `make required-check-lint` checks that invariant —— for details see
"Reporting of directly required contexts" in [`.github/workflows/README.md`](../workflows/README.md).
To add a check to the gate, add it to `checks.json`, not to a ruleset.

## checks.json

<!-- remover:replace-begin -->
The single declaration of the checks the Pull Request gate and line verification wait for, and their paths (ADR-0603 decisions 17, 19 and 20). The reader is
`scripts/lib/checksdecl`, through which `scripts/release/ci-gate` (the verdict of the gate and line verification), `scripts/repo/repo-settings` (generating
the required contexts in `rulesets/`), `scripts/workflow/required-check-lint` (matching against the gate and line verification workflows), and `scripts/release/sample-remove`
read it. The gate and line verification read the declaration from the trees of the base commit and of the merge result on a Pull Request, and from the tree of the pushed commit
in line verification.
<!-- remover:replace-with -->
<!-- = The single declaration of the checks the Pull Request gate and line verification wait for, and their paths (ADR-0603 decisions 17, 19 and 20). The reader is -->
<!-- = `scripts/lib/checksdecl`, through which `scripts/release/ci-gate` (the verdict of the gate and line verification), `scripts/repo/repo-settings` (generating -->
<!-- = the required contexts in `rulesets/`), and `scripts/workflow/required-check-lint` (matching against the gate and line verification workflows) -->
<!-- = read it. The gate and line verification read the declaration from the trees of the base commit and of the merge result on a Pull Request, and from the tree of the pushed commit -->
<!-- = in line verification. -->
<!-- remover:replace-end -->

| Key | Meaning |
| --- | --- |
| `name` | The check name. Lowercase letters, digits and hyphens, without duplicates. A workflow that calls the check (manual verification and the grouping workflows) does so as job `call-<name>` |
| `workflow` | The file name (`.yaml`) under `.github/workflows/` of the check's workflow. If manual verification or a grouping workflow calls it, it must be triggerable by `workflow_call` |
| `paths` | The list of paths that make it run if any changed file (from the merge-base of base and head to head; a rename is split into a deletion and an addition) matches. An empty array always runs. A sequence of `/`-separated segments; a segment accepts only the `path.Match` form or `**` as the whole segment (zero or more segments). Negation, braces, and a leading or trailing `/` are not accepted |
| `scope` | One of `tree` (a check decided by the tree alone), `change` (a check decided by the range of the change), `pr` (a check whose result varies with state outside the change, such as the head of a deploy branch, run only on Pull Requests; ADR-0603 decisions 50 and 51). Line verification waits only for the checks with `tree` and `required` `true` |
| `required` | If `true`, it counts toward the gate's verdict. A `false` check also runs and appears in the verdict table, but does not count toward the verdict. It cannot be omitted |
| `plan_env` | The env a plan check plans. A check with it runs only on Pull Requests whose base is a line in the `from` of that env's deploy branch, and does not run in line verification |
| `contexts` | Only a check with `plan_env` has it, with one or more entries. The contexts that the ruleset of that env's deploy branch (`rulesets/<branch>.json`) makes directly required; the verdict job of the same name in `deploy-gate-<env>.yaml` reports them |
| `bases` | The roles of the Pull Request base on which the check runs (`line`, `deploy`). If omitted, it runs on both |
| `select` | Accepts only `removal`. A check that has it runs not by `paths` but by whether the change concerns the removal of the samples (ADR-0603 decision 17). It is limited to checks whose `paths` is empty, that have no `parts` or `plan_env`, and whose `scope` is `tree` and `required` is `true`. The input to the judgment is [`removal-scope.json`](#removal-scopejson) <!-- remover:line --> |
| `removable` | The reason the check may be removed from the declaration, as one non-empty line. If omitted, a Pull Request that removes the check fails the gate. The gate reads the mark in the base commit's declaration, so adding the mark and removing the check take separate Pull Requests (ADR-0603 decision 18) |
| `parts` | The list of groups of steps (parts) within one job that run only when their own inputs change. Each part has `name` (not overlapping the check name or other parts' names) and `paths` (same meaning as the check's `paths`). The `paths` of a check that has parts is the union of the parts' `paths` (empty if any part is empty). A check with `plan_env` cannot have it. How they are selected is in "Pull Request gate" in [`.github/workflows/README.md`](../workflows/README.md) |

- An unknown key, a missing key, a duplicate name, a malformed value, or an unparsable path is an error in every reader. Skipping it would make the check judged as "should not run", and the gate would silently narrow its range. A declaration with zero checks fails with exit code 2 in `ci-gate` and `required-check-lint`, distinguished from a pass.
- No check verifies that `paths` covers the check's actual inputs (what ADR-0603 does not guarantee). The `scripts/lib` part of `terraform-gates`, however, is derived from the tools' imports and written by `make check-paths-apply`, and `make check-paths-lint` confirms they match. If it does not, the gate skips the check on the Pull Request, and if `scope` is `tree`, line verification runs it on the push to the line.

<!-- remover:begin -->
## removal-scope.json

The scope the gate uses to select the checks whose `select` in `checks.json` is `removal` (the checks that inspect the tree after the samples are removed).
`make sample-remove-paths-apply` writes it from the manifest of `scripts/release/sample-remove` and the imports of the removal tool,
and `make sample-remove-check` confirms that the text matches. Do not edit it by hand. The reader is `scripts/lib/removaltouch`,
and `scripts/release/ci-gate` reads the declaration of the base commit (the declaration in the pull request's tree only when the base `checks.json` has no `select` check).

| Key | Meaning |
| --- | --- |
| `namespaces` | The namespaces of the removal markers |
| `terms` | The names of what is removed (the domain names, the paths to delete, the names of the checks to drop) |
| `paths` | The files whose change concerns the removal (the paths to delete, the removal tool and the `scripts/lib` packages it imports, the declarations the removal rewrites) |

The gate treats a change as concerning the removal when a changed file meets any of the following (ADR-0603 decision 17).

- A changed line is inside a region of a `namespaces` marker, or within 3 lines of a marker (checked against both the merge-base and the head versions)
- A marker line is added or deleted
- It matches `paths`
- An added line contains one of the `terms`, ignoring case and the difference between hyphens and underscores

A change to a file whose markers cannot be interpreted, or whose line diff cannot be taken, is treated as concerning the removal. When the diff cannot be read, the gate fails.
The checks skipped for a change that does not concern the removal are run by the line verification on the push to the line.

<!-- remover:end -->
## release-checks.json

The declaration of the required checks per management-side usecase. The reader is `scripts/lib/releasecheckdecl`, through which `scripts/workflow/release-checks-lint` (matching against the tree) reads it. It sorts each usecase, check and Policy package into either in scope, or out of scope with a reason.

| Key | Meaning |
| --- | --- |
| `common_checks` | The checks (`name` in `checks.json`) that apply to every in-scope usecase. The result is one unit for the whole repository, not a result per usecase. Only checks that line verification runs (`scope` is `tree`, `required`, and no `plan_env`) can be placed here. It cannot be empty |
| `other_checks` | Among the checks line verification runs, those that do not inspect a usecase's Terraform, with their reasons |
| `common_packages` | The Policy packages that apply to all resources in the input regardless of usecase. The result is one unit per input, and is not read as evidence that a particular usecase's plan was checked. Which inputs (reference, an env's mock, CI's plan) each package applies to is held per package by [`conftest/plan/README.md`](../../conftest/plan/README.md) |
| `usecases` | For each in-scope usecase (a directory name under `usecases/`), the Policy packages that look at that usecase's components by declared address or by type (`packages`; cannot be empty) |
| `excluded_usecases` | The out-of-scope usecases and their reasons |
| `excluded_packages` | The out-of-scope packages and their reasons |

- An unknown key, a missing key (write `[]` or `{}` when empty), overlapping keys within the same object, an empty name or reason, a duplicate, or placing one name on both sides is an error in the reader.
- `make release-checks-lint` (called by `make actions-lint`) fails on the following.
  - A directory under `usecases/`, a check that line verification runs, or a package that has rules in `conftest/plan`, that is on neither side
  - Something in the declaration that is not in the tree
  - An in-scope usecase that no env root names as a module source
  - When the scan saw nothing (no directory under `usecases/`, no usecase call in the envs), it fails with exit code 2, distinguished from a violation.
- A plan check (a check with `plan_env`) cannot be placed, because it does not run in line verification.

## private-vulnerability-reporting.json

The declaration of whether to enable Private Vulnerability Reporting. It is the feature [`SECURITY.md`](../../SECURITY.md) presents as the route for reporting vulnerabilities, and as one of the protection settings it is applied from the declaration and reconciled.

| Key | Meaning |
| --- | --- |
| `enabled` | `true` to enable. Either `true` or `false`; `repo-settings-check` fails on omission and on `null` |

- GitHub offers this feature only to public repositories. A non-public repository declares `false` and replaces the reporting destination in `SECURITY.md`. If it stays `true`, the apply fails without sending anything, and the reconciliation reports drift.
- In a non-public repository that declares `false`, the reconciliation does not read the actual state of this feature and prints "not applicable".
- When the reconciliation cannot read the actual state of this feature, it outputs the ruleset and environment results and then fails. What it could not read is not counted as not applicable.

## labels.json

The label definitions (`name` / `description` / `color`) that `make setup-labels-create` creates. `make setup-repo` runs `make setup-labels-delete-all` first, so this file is not an addition to the labels GitHub creates by default but the intended label set itself. The labels Dependabot attaches to Pull Requests are named in `labels:` of each ecosystem in `.github/dependabot.yml`, and are also listed in this file. `make repo-settings-check` checks that the named labels are in this file (case-insensitive). The shape of the declaration (not zero entries, a non-empty `name`, `color` as six hex digits without `#`, names not duplicated case-insensitively) is checked with the same check by `make repo-settings-check`, and by `make setup-labels-delete-all` and `make setup-labels-create` before they write to GitHub. A label that omits `description` also rewrites the existing label's description to empty.
